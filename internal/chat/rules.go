// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/flows"
)

// Правила объекта – карта переворотов (flows.Build), разложенная по фактам, а не по переворотам: у каждого факта
// поведения (проверка заполнения, сообщение, значение реквизита, свойство формы, действие со строками, движение) –
// значение в базовом сценарии и при каких входах оно другое. Аналитик спрашивает «когда / от чего зависит / чем
// отличается», а карта по переворотам отвечает «что будет, если X»: условие для одного поля модель собирала по десяткам
// разделов, обрезанных до 16 строк, и чаще писала «не проверено».
//
// Базовый сценарий – свой, не от модели: новый объект, обязательные ссылки и строка каждой обязательной табличной части
// заполнены. Так правила одного объекта на одном коммите графа одни и те же и считаются один раз (кеш на диске): полная
// карта на документе ERP – минуты.

const rulesFlips = 400 // переворотов первого шага: все кандидаты, а не первые 12 (статусы, строки, значения перечислений)

const rulesBudget = 30000 // знаков ответа rules (около 12 тыс. токенов)

// rulesKinds – виды фактов в правилах по порядку; процедуры и исключения – не поведение для аналитика (исключение в
// карте – чаще граница исполнителя, чем ошибка 1С).
var rulesKinds = []struct{ kind, title string }{
	{"запись", "Итог записи и проверка заполнения"},
	{"отказ", "Отказ в обработчиках (Отказ = Истина)"},
	{"сообщение", "Сообщения пользователю"},
	{"реквизит", "Что код ставит в реквизиты"},
	{"строки", "Действия со строками табличных частей"},
	{"форма", "Форма: видимость, доступность, заголовки, выбор"},
	{"движение", "Движения"},
	{"чужая запись", "Запись других объектов"},
}

// rulesTopics – раздел правил по вопросу.
var rulesTopics = map[string][]string{
	"checks":    {"запись", "отказ", "сообщение"},
	"values":    {"реквизит", "строки"},
	"form":      {"форма"},
	"movements": {"движение", "чужая запись"},
}

// rulesStable – виды, у которых в правилах перечислены и факты базового сценария, которых не меняет ни один вход
// («проверяется всегда»); у формы их сотни – только изменения.
var rulesStable = map[string]bool{"запись": true, "отказ": true, "сообщение": true, "реквизит": true, "строки": true}

// ruleAlt – другое значение факта и входы, при которых оно.
type ruleAlt struct {
	value string
	conds []string
}

type ruleFact struct {
	kind, label, base string
	alts              []*ruleAlt
}

// ruleCond – условие переворота: after – вход первого шага («при X: Y»), own – свой вход.
type ruleCond struct{ after, own string }

func (c ruleCond) String() string {
	if c.after == "" {
		return c.own
	}
	return c.after + " и " + c.own
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func listOf(v any) []any {
	xs, _ := v.([]any)
	return xs
}

func field(o any, k string) any {
	if obj, ok := o.(canon.Obj); ok {
		v, _ := obj.Get(k)
		return v
	}
	return nil
}

// factLabel – ключ факта текстом: этап, предмет, поле; переводы строк сообщений – пробелом.
func factLabel(key []any) string {
	var parts []string
	for _, k := range key {
		if s := strings.Join(strings.Fields(str(k)), " "); s != "" {
			parts = append(parts, cut(s, 240))
		}
	}
	return strings.Join(parts, " · ")
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// groupConds – «изменить X = v» при том же «X = v» не нужно (то же значение до открытия); значения одного входа –
// одним условием: «X = a, b».
func groupConds(conds []string) []string {
	has := map[string]bool{}
	for _, c := range conds {
		has[c] = true
	}
	var names []string
	vals := map[string][]string{}
	for _, c := range conds {
		if rest, ok := strings.CutPrefix(c, "изменить "); ok && has[rest] {
			continue
		}
		name, v, ok := strings.Cut(c, " = ")
		if !ok || strings.Contains(v, " и ") || strings.Contains(name, " и ") {
			name, v = c, ""
		}
		if _, seen := vals[name]; !seen {
			names = append(names, name)
		}
		if v != "" {
			vals[name] = append(vals[name], v)
		} else if vals[name] == nil {
			vals[name] = []string{}
		}
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if vs := vals[n]; len(vs) > 0 {
			out = append(out, n+" = "+strings.Join(vs, ", "))
		} else {
			out = append(out, n)
		}
	}
	return out
}

// RulesText – правила по карте m и фактам базового сценария base (вид, ключ..., значение); topic – раздел ("" – все).
func RulesText(m canon.Obj, base [][]any, topic string, budget int) string {
	kinds := map[string]bool{}
	for _, k := range rulesKinds {
		if ks, ok := rulesTopics[topic]; !ok || slices.Contains(ks, k.kind) {
			kinds[k.kind] = true
		}
	}
	facts := map[string]*ruleFact{}
	var order []string
	get := func(kind string, key []any, a string) *ruleFact {
		label := factLabel(key)
		id := kind + "\x00" + label
		f, ok := facts[id]
		if !ok {
			f = &ruleFact{kind: kind, label: label, base: a}
			facts[id] = f
			order = append(order, id)
		}
		return f
	}
	baseOf := map[string]string{}
	for _, b := range base {
		baseOf[str(b[0])+"\x00"+factLabel(b[1:len(b)-1])] = str(b[len(b)-1])
	}
	writeOnly := map[string]int{} // переворот «записать без проведения»: что пропадает, по видам
	flips, second := 0, 0
	type entry struct {
		f    *ruleFact
		b    string
		cond ruleCond
	}
	var entries []entry
	for _, fl := range listOf(field(m, "flips")) {
		label, after := str(field(fl, "label")), str(field(fl, "after"))
		in := listOf(field(fl, "input"))
		cond := ruleCond{own: label}
		if after != "" {
			cond = ruleCond{after: after, own: strings.TrimPrefix(label, "при "+after+": ")}
			second++
		} else {
			flips++
		}
		// записанный объект: данные – из базы, их нет, и всё, что от них зависит, «меняется»; правило «для записанного
		// документа проверяется договор» было бы ложным
		if after == "Объект = записанный" || after == "" && len(in) == 2 && str(in[0]) == "mode" &&
			str(in[1]) == "Объект" {
			continue
		}
		write := after == "" && len(in) == 2 && str(in[0]) == "mode" && str(in[1]) == "Действие"
		for _, c := range listOf(field(fl, "changes")) {
			kind := str(field(c, "kind"))
			if !kinds[kind] || field(c, "service") == true {
				continue
			}
			if write {
				if str(field(c, "b")) == "нет" {
					writeOnly[kind]++
				}
				continue
			}
			key := listOf(field(c, "key"))
			f := get(kind, key, str(field(c, "a")))
			if after == "" {
				f.base = str(field(c, "a"))
			}
			entries = append(entries, entry{f, str(field(c, "b")), cond})
		}
	}
	for _, f := range facts { // факта нет среди фактов базового прогона – базово его нет
		if b, ok := baseOf[f.kind+"\x00"+f.label]; ok {
			f.base = b
		} else if len(base) > 0 {
			f.base = "нет"
		}
	}
	// условия по значению факта: второй шаг «X и Y» не нужен, если то же даёт Y сам по себе, а при двух и больше разных X
	// с тем же Y и тем же значением X ни при чём – остаётся Y
	type fv struct {
		f *ruleFact
		b string
	}
	byVal := map[fv][]ruleCond{}
	var valOrder []fv
	for _, e := range entries {
		k := fv{e.f, e.b}
		if _, ok := byVal[k]; !ok {
			valOrder = append(valOrder, k)
		}
		byVal[k] = append(byVal[k], e.cond)
	}
	for _, k := range valOrder {
		conds := byVal[k]
		single, afters := map[string]bool{}, map[string]map[string]bool{}
		for _, c := range conds {
			if c.after == "" {
				single[c.own] = true
			} else {
				if afters[c.own] == nil {
					afters[c.own] = map[string]bool{}
				}
				afters[c.own][c.after] = true
			}
		}
		var out []string
		seen := map[string]bool{}
		add := func(s string) {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		for _, c := range conds {
			switch {
			case c.after == "":
				add(c.own)
			case single[c.own]:
			case len(afters[c.own]) > 1:
				add(c.own)
			default:
				add(c.String())
			}
		}
		k.f.alts = append(k.f.alts, &ruleAlt{value: k.b, conds: groupConds(out)})
	}
	// факты базового сценария, которых не меняет ни один вход
	stable := map[string][]string{}
	for _, b := range base {
		kind := str(b[0])
		if !kinds[kind] || !rulesStable[kind] {
			continue
		}
		label := factLabel(b[1 : len(b)-1])
		if _, ok := facts[kind+"\x00"+label]; ok {
			continue
		}
		stable[kind] = append(stable[kind], label+": "+cut(strings.Join(strings.Fields(str(b[len(b)-1])), " "), 160))
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Перевёрнуто входов: %d (и %d пар «при X: Y»). Строка: факт: базово – значение в базовом "+
		"сценарии; дальше – другое значение и входы, при которых оно («;» – или, «и» – оба входа вместе). «нет» – факта "+
		"нет; «?» – при некоторых данных базы (зависит от данных, которых нет); «да» у проверки заполнения – поле "+
		"проверяется.\n", flips, second)
	if len(writeOnly) > 0 {
		var parts []string
		for _, k := range rulesKinds {
			if n := writeOnly[k.kind]; n > 0 {
				parts = append(parts, fmt.Sprintf("%s – %d", k.kind, n))
			}
		}
		fmt.Fprintf(&sb, "При записи без проведения пропадает (проверки и сообщения проведения): %s.\n",
			strings.Join(parts, ", "))
	}
	left, size := 0, utf8.RuneCountInString(sb.String())
	put := func(s string) bool {
		n := utf8.RuneCountInString(s)
		if size+n > budget {
			return false
		}
		size += n
		sb.WriteString(s)
		return true
	}
	for _, k := range rulesKinds {
		if !kinds[k.kind] {
			continue
		}
		var lines []string
		for _, id := range order {
			f := facts[id]
			if f.kind != k.kind || len(f.alts) == 0 {
				continue
			}
			var alts []string
			for _, a := range f.alts {
				alts = append(alts, cut(strings.Join(strings.Fields(a.value), " "), 160)+" при "+
					strings.Join(a.conds, "; "))
			}
			lines = append(lines, "- "+f.label+": базово "+cut(strings.Join(strings.Fields(f.base), " "), 160)+"; "+
				strings.Join(alts, " | "))
		}
		slices.Sort(lines)
		st := stable[k.kind]
		slices.Sort(st)
		if len(lines) == 0 && len(st) == 0 {
			continue
		}
		if !put(fmt.Sprintf("\n## %s\n", k.title)) {
			left += len(lines) + len(st)
			continue
		}
		for _, l := range lines {
			if !put(l + "\n") {
				left++
			}
		}
		if len(st) > 0 && !put("Не меняется ни от одного входа (базово): "+strings.Join(st, "; ")+"\n") {
			left += len(st)
		}
	}
	if left > 0 {
		fmt.Fprintf(&sb, "\nНе показано по пределу: %d строк – спроси rules с разделом (topic).\n", left)
	}
	return sb.String()
}

// baseData – данные базового сценария правил: обязательные ссылки – «заполнено», обязательные числа – 1; у
// обязательной табличной части и у части с обязательными колонками – строка с ними же.
func baseData(m *meta.Meta) canon.Obj {
	val := func(a *meta.Attr) any {
		if !a.Required || len(a.Types) == 0 {
			return nil
		}
		switch t := a.Types[0]; {
		case strings.HasPrefix(t, "cfg:EnumRef."):
			return nil // перечисление ставит код заполнения
		case strings.HasPrefix(t, "cfg:"):
			return flows.Filled
		case t == "xs:decimal":
			return 1
		}
		return nil
	}
	data := canon.Obj{}
	for n, a := range m.Attrs.All() {
		if v := val(a); v != nil {
			data = append(data, canon.KV{K: n, V: v})
		}
	}
	for n, ts := range m.TS.All() {
		row := canon.Obj{}
		for c, a := range ts.Cols.All() {
			if v := val(a); v != nil {
				row = append(row, canon.KV{K: c, V: v})
			}
		}
		if len(row) > 0 || ts.Required {
			data = append(data, canon.KV{K: n, V: []any{row}})
		}
	}
	return data
}

// rulesMap – карта и факты базового сценария: из кеша процесса, с диска или построением; построение одного ключа
// одно на процесс (одновременные вопросы ждут его).
type rulesMap struct {
	Map  canon.Obj
	Base [][]any
	Took float64
}

var rulesCache = struct {
	sync.Mutex
	done map[string]*rulesMap
	busy map[string]chan struct{}
}{done: map[string]*rulesMap{}, busy: map[string]chan struct{}{}}

func rulesKey(repo, sha string, spec canon.Obj) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d\x00", repo, sha, rulesFlips)
	h.Write(canon.Encode(spec))
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func (e *Env) rules(spec canon.Obj) (*rulesMap, error) {
	key := rulesKey(e.Repo.Name, e.Repo.Sha, spec)
	path := filepath.Join(config.Home, "chat-rules", key+".json")
	for {
		rulesCache.Lock()
		if r, ok := rulesCache.done[key]; ok {
			rulesCache.Unlock()
			return r, nil
		}
		if ch, ok := rulesCache.busy[key]; ok {
			rulesCache.Unlock()
			<-ch
			continue
		}
		ch := make(chan struct{})
		rulesCache.busy[key] = ch
		rulesCache.Unlock()
		r, err := e.loadOrBuild(spec, path)
		rulesCache.Lock()
		delete(rulesCache.busy, key)
		if err == nil {
			rulesCache.done[key] = r
		}
		rulesCache.Unlock()
		close(ch)
		return r, err
	}
}

func (e *Env) loadOrBuild(spec canon.Obj, path string) (*rulesMap, error) {
	if b, err := os.ReadFile(path); err == nil {
		v, err := canon.Parse(b)
		if err == nil {
			r := &rulesMap{Map: objOrNil(field(v, "map"))}
			for _, x := range listOf(field(v, "base")) {
				r.Base = append(r.Base, listOf(x))
			}
			if t, ok := field(v, "took").(float64); ok {
				r.Took = t
			}
			return r, nil
		}
		log.Printf("chat: кеш правил %s не разобран: %v", path, err)
	}
	t0 := time.Now()
	runner := flows.NewRunner(e.Repo)
	m, err := flows.Build(runner, spec, flows.BuildOpts{Limit: rulesFlips, Procs: e.Procs, Second: true})
	if err != nil {
		return nil, err
	}
	run, err := runner.Run(spec)
	if err != nil {
		return nil, err
	}
	brief, err := flows.NewBrief(run, nil)
	if err != nil {
		return nil, err
	}
	fs := flows.FactsOf(brief) // ключи – как у разницы переворотов с базовым (DiffFacts)
	r := &rulesMap{Map: m, Took: time.Since(t0).Seconds()}
	for i := range fs.Len() {
		key, f := fs.At(i)
		if f.Service {
			continue
		}
		v := str(f.V)
		if !f.Sure {
			v += "?"
		}
		r.Base = append(r.Base, append(slices.Clone(key), v))
	}
	b, err := json.Marshal(map[string]any{"took": r.Took})
	if err == nil {
		// карта – canon (порядок ключей), остальное – обычный JSON
		out := append([]byte(`{"map":`), canon.PyDumps(m, false)...)
		out = append(out, `,"base":`...)
		rows := make([]any, len(r.Base))
		for i, b := range r.Base {
			rows[i] = b
		}
		out = append(out, canon.PyDumps(rows, false)...)
		out = append(out, ',')
		out = append(out, b[1:]...)
		if err := os.MkdirAll(filepath.Dir(path), 0o770); err == nil {
			tmp := path + ".tmp"
			if err := os.WriteFile(tmp, out, 0o660); err == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	log.Printf("chat: правила %s за %.0f с", path, r.Took)
	return r, nil
}

func objOrNil(v any) canon.Obj {
	o, _ := v.(canon.Obj)
	return o
}
