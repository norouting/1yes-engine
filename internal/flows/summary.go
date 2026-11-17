// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/summary.py
//
// Сводка журнала этапов сценария для sdd-агента: JOURNAL.md (около 4 тыс. токенов – карта для чтения кода) и
// JOURNAL.json (по файлу исходников – процедуры с диапазонами и статусом, решения со строкой, итогом, входами и их
// основанием). Детерминированно, без LLM. Свой код – модули объекта сценария и его формы, прикладной – прочие вне
// библиотек, библиотека – модуль подсистемы с корнем вне командного интерфейса.
package flows

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// входы решений, которые решают данные задачи; режим, сеанс, хранилища, запросы – служебные
var business = []string{"attr", "fattr", "param", "fo", "const", "right"}

var kindTitle = map[string]string{"attr": "", "fattr": "форма.", "param": "параметр ", "fo": "ФО ",
	"const": "константа ", "right": "право "}

var shown = map[string]bool{"Сообщить": true, "СообщениеПользователю": true, "ПоказатьПредупреждение": true,
	"Предупреждение": true, "ПоказатьВопрос": true, "ПоказатьОповещениеПользователя": true,
	"проверка заполнения": true}

const notModelled = "отмена проведения, методы модулей наборов записей, события записи чужих объектов, строки движений из " +
	"запросов, подписки на события удаления и копирования, регламентные задания, обмен, копирование, ввод " +
	"на основании, команды формы, транзакции и блокировки, РЛС"

var regShort = map[string]string{"РегистрНакопления": "РН", "РегистрСведений": "РС", "РегистрБухгалтерии": "РБ",
	"РегистрРасчета": "РР", "AccumulationRegister": "РН", "InformationRegister": "РС", "AccountingRegister": "РБ",
	"CalculationRegister": "РР"}

// regRu – REG_RU (engine/core/rt/posting.py): вид регистра → как его пишут в коде.
var regRu = map[string]string{"AccumulationRegister": "РегистрНакопления", "InformationRegister": "РегистрСведений",
	"AccountingRegister": "РегистрБухгалтерии", "CalculationRegister": "РегистрРасчета"}

var (
	rhsRe   = pyre.MustCompile(`^[^\W\d][\w.]*\s*=\s*(.+?);?\s*$`, 0)
	foNote  = pyre.MustCompile(`(от \d{4}-\d\d-\d\d) \(.*\)$`, 0)
	spaceRe = pyre.MustCompile(`\s+`, 0)
	digits  = pyre.MustCompile(`\d*`, 0)
)

var basisMark = map[string]string{"сценарий": "!", "умолчание": "*", "допущение": "~", "снимок": "=", "неизвестно": "°"}

const condLen = 90 // знаков текста условия у первого места входа

var vShort = map[string]string{"Истина": "И", "Ложь": "Л", "неизвестно": "?"}

// Budget – знаков JOURNAL.md: около 4 тыс. токенов (1,65 знака на токен у путей, 2,3 – у текста).
const Budget = 7600

// XrefBudget – знаков раздела «Кто ещё» сверх Budget: свой предел, остальные разделы он не урезает.
const XrefBudget = 2400

type limitSet map[string]int

var limitsDefault = limitSet{"stage_own": 6, "stage_app": 3, "subs": 6, "inputs": 22, "places": 3, "msgs": 16,
	"assign": 24, "moves": 12, "fields": 8, "reads": 12, "notrun": 10, "xref": 16, "xplaces": 4}

// урезание по кругу от наименее ценного раздела; пол – меньше него раздел не урезается (своё неисполненное – не ниже
// 3: по нему агенту отвечать только «предположительно»)
var floors = []struct {
	k string
	n int
}{{"reads", 2}, {"notrun", 3}, {"stage_app", 1}, {"subs", 2}, {"fields", 3}, {"assign", 6}, {"places", 1},
	{"moves", 6}, {"inputs", 8}, {"stage_own", 2}, {"msgs", 8}}

// hkey – ключ значения как у dict Python: числа и bool – по значению (1 == 1.0 == True), строки, None.
func hkey(v any) string {
	switch x := v.(type) {
	case nil:
		return "N"
	case string:
		return "s" + x
	}
	if n, ok := pnum(v); ok {
		if f, isF := n.(float64); isF {
			if !py.IsInteger(f) {
				return "n" + py.FloatRepr(f)
			}
			n = py.FloorToInt(f)
		}
		return "n" + canon.PyStr(n)
	}
	return "j" + string(canon.Encode(v))
}

// vcount – Counter значений любого вида (ключ – hkey, значение – первое вставленное).
type vcount struct {
	c    *counter[string]
	vals map[string]any
}

func newVcount() *vcount { return &vcount{c: newCounter[string](), vals: map[string]any{}} }

func (v *vcount) add(x any) {
	k := hkey(x)
	if _, ok := v.vals[k]; !ok {
		v.vals[k] = x
	}
	v.c.add(k, 1)
}

func (v *vcount) mostCommon() []any {
	var out []any
	for _, k := range v.c.mostCommon() {
		out = append(out, v.vals[k])
	}
	return out
}

func plen(lines []string) int {
	n := 0
	for _, x := range lines {
		n += py.Len(x) + 1
	}
	return n
}

// Legend – легенда адресов JOURNAL.md.
func (b *Brief) Legend() string {
	d, _ := sourceDir(b.Run.Type)
	own := b.Repo.Root + "/" + d + "/" + b.Run.Name
	return "Адреса: Д = " + own + "; ФМ = Д/Forms/" + pstr(b.Run.Form) + "/Ext/Form/Module.bsl; МО, ММ = " +
		"Д/Ext/ObjectModule.bsl, ManagerModule.bsl; Лок = " +
		b.Repo.Root + "/CommonModules/" + b.Run.Name + "Локализация/Ext/Module.bsl; " +
		"Имя – " + b.Repo.Root + "/CommonModules/Имя/Ext/Module.bsl; Вид.Имя.ММ – " +
		b.Repo.Root + "/<Вид>/Имя/Ext/ManagerModule.bsl; [расширение Имя] – " + b.Repo.ExtRoot + "/Имя/…. " +
		"Процедура:N – строка объявления или события."
}

func basisAt(e TEvent, k int) any {
	bs := list(get(e.D, "basis"))
	if len(bs) == 0 {
		return nil
	}
	if k >= len(bs) {
		indexErr()
	}
	return bs[k]
}

type inputKey struct{ kind, name string }

type inputUse struct {
	e     TEvent
	basis any
}

type placeKey struct{ proc, line int }

// build – строки сводки при заданных пределах числа строк по разделам.
func (b *Brief) build(limits limitSet) []string {
	t, c, spec := b.T, b.T.Calls, b.Run.Spec
	stages, events := t.Stages, t.Events
	data, _ := get(spec, "data").(canon.Obj)
	dropped := newCounter[string]()
	var out []string

	// --- шапка
	how := newCounter[string]()
	for _, e := range events {
		if e.Kind == "decision" && e.Call >= 0 && b.Layer[e.Call] != LIB {
			how.add(gets(e.D, "how"), 1)
		}
	}
	runN := 0
	for _, s := range b.Status {
		if s == "" {
			runN++
		}
	}
	acts := []string{"открыть"}
	if ch := list(get(spec, "change")); len(ch) > 0 {
		var xs []string
		for _, x := range ch {
			kv := list(x)
			xs = append(xs, pstr(kv[0])+" = "+pstr(kv[1]))
		}
		acts = append(acts, "изменить "+strings.Join(xs, ", "))
	}
	if truthy(get(spec, "post")) {
		acts = append(acts, "провести")
	} else if truthy(get(spec, "write")) {
		acts = append(acts, "записать")
	}
	state := "новый"
	if truthy(get(spec, "existing")) {
		state = "записанный"
	}
	out = append(out, "# Сценарий: "+pstr(mustGet(spec, "base"))+" – "+state+", "+strings.Join(acts, ", "))
	out = append(out, b.Repo.Name+" · коммит графа "+py.Slice(b.Repo.Sha, 0, 8)+" · вызовов "+strconv.Itoa(b.N)+
		", исполнено "+strconv.Itoa(runN*100/max(b.N, 1))+"%")
	var as []string
	for _, kv := range data {
		as = append(as, kv.K+" = "+pstr(kv.V))
	}
	assumed := strings.Join(as, "; ")
	if assumed == "" {
		assumed = "нет"
	}
	out = append(out, "Данные сценария (!): "+assumed+". Остальные данные неизвестны – исполнитель шёл по обеим "+
		"веткам (?).")
	var hs []string
	for _, k := range how.mostCommon() {
		if k != "" {
			hs = append(hs, k+" "+strconv.Itoa(how.get(k)))
		}
	}
	out = append(out, "Основания решений своего и прикладного кода: "+strings.Join(hs, ", ")+". "+
		"* – умолчание исполнителя, не база клиента (опция не задана – включена, право – есть); "+
		"~ – допущение профиля конфигурации; = – снимок инфобазы; ° – основания нет (значение – вывод "+
		"исполнителя без данных, например «заполнено»). Решение на * или ~ верно, только если у клиента так "+
		"же.")
	// пояснение профиля – в продукте; здесь – только откуда значения опций
	for _, n := range b.Run.FoNotes {
		out = append(out, foNote.Sub(`\1`, n, 0)+".")
	}
	out = append(out, "Не моделируется: "+notModelled+". Молчание журнала об этом ≠ «в конфигурации нет».")
	out = append(out, "Журнал – карта для чтения кода, не доказательство: [[src]] ставь по прочитанному коду. "+
		"И/Л/? – итог условия в сценарии; ? после адреса – при некоторых данных (не всеми путями).")
	out = append(out, b.Legend())

	// --- 1. ход: обработчики этапов и свои и прикладные процедуры с фактами
	facts := map[int]int{}
	for _, e := range events {
		call := e.Call
		if call < 0 || b.Anchor[call] < 0 {
			continue
		}
		a := b.Anchor[call]
		if e.Kind == "decision" && b.Layer[call] != LIB && slices.ContainsFunc(list(get(e.D, "in")), func(i any) bool {
			return slices.Contains(business, pstr(list(i)[0]))
		}) {
			facts[c.Proc[a]]++
		} else if e.Kind == "attr" || e.Kind == "row" || e.Kind == "message" && shown[gets(e.D, "how")] ||
			e.Kind == "raise" && truthy(get(e.D, "text")) {
			facts[c.Proc[a]]++
		}
	}
	out = append(out, "", "## 1. Ход: этапы → обработчики, затем процедуры с фактами (число фактов)")
	type sp struct{ s, p int }
	byStage := map[int][]int{}
	entries := map[int]map[int]bool{}
	maybeAll := map[sp]bool{}
	heads := map[int]int{} // первый вызов этапа: у подписки – её обработчик
	for i := 0; i < b.N; i++ {
		s := c.Stage[i]
		if _, ok := heads[s]; !ok && (c.Parent[i] < 0 || c.Stage[c.Parent[i]] != s) {
			heads[s] = i
		}
		if b.Status[i] != "" || b.Layer[i] == LIB {
			continue
		}
		p := c.Proc[i]
		prev, seen := maybeAll[sp{s, p}]
		if !seen {
			byStage[s] = append(byStage[s], p)
			prev = true
		}
		maybeAll[sp{s, p}] = prev && c.Maybe[i] != 0
		par := c.Parent[i]
		if b.Layer[i] == OWN && (par < 0 || c.Parent[par] < 0 &&
			strings.HasPrefix(t.Procs[c.Proc[par]].Name, "Подключаемый_")) {
			if entries[s] == nil {
				entries[s] = map[int]bool{}
			}
			entries[s][p] = true // обработчик этапа; у «Подключаемый_...» – и то, что он зовёт первым уровнем
		}
	}
	ref := func(s, p int) string {
		r := b.ProcRef(p, false)
		if maybeAll[sp{s, p}] {
			r += "?"
		}
		if facts[p] != 0 {
			r += " (" + strconv.Itoa(facts[p]) + ")"
		}
		return r
	}
	// подписки события – одной строкой: обработчики своих и прикладных; служебные (обработчик в библиотеке) – числом
	libSubs := newCounter[string]()
	var subsEvent string
	var subsRefs []string
	subsOn := false
	all := append(slices.Clone(stages), canon.O("name", "", "kind", ""))
	for s, st := range all {
		sub := pstr(mustGet(st, "kind")) == "подписка"
		name := pstr(mustGet(st, "name"))
		event, rest, hasSub := strings.Cut(name, ": подписка ")
		if subsOn && (!sub || subsEvent != event) {
			refs := head(subsRefs, limits["subs"])
			more := len(subsRefs) - len(refs)
			dropped.add("ход", more)
			if more != 0 {
				refs = append(slices.Clone(refs), "ещё "+strconv.Itoa(more))
			}
			out = append(out, "- "+subsEvent+": подписки – "+strings.Join(refs, "; "))
			subsOn, subsRefs = false, nil
		}
		i, hasHead := heads[s]
		if sub && hasHead && b.Layer[i] == LIB && b.Status[i] == "" {
			libSubs.add(event, 1)
			continue
		}
		if sub {
			if !subsOn {
				subsOn, subsEvent, subsRefs = true, event, nil
			}
			if !hasHead {
				if !hasSub {
					indexErr()
				}
				subsRefs = append(subsRefs, rest+" не исполнена")
			} else {
				r := ref(s, c.Proc[i])
				if b.Status[i] != "" {
					r += " не исполнена (" + b.Status[i] + ")"
				}
				subsRefs = append(subsRefs, r)
			}
			continue
		}
		procs := byStage[s]
		if len(procs) == 0 {
			continue
		}
		var own, entry, ownF, appF []int
		for _, p := range procs {
			if b.ML[t.Procs[p].Mod] == OWN {
				own = append(own, p)
			}
		}
		for _, p := range own {
			if entries[s][p] {
				entry = append(entry, p)
			} else if facts[p] != 0 {
				ownF = append(ownF, p)
			}
		}
		for _, p := range procs {
			if !slices.Contains(own, p) && facts[p] != 0 {
				appF = append(appF, p)
			}
		}
		byFacts := func(a, z int) int { return facts[z] - facts[a] }
		slices.SortStableFunc(ownF, byFacts)
		slices.SortStableFunc(appF, byFacts)
		shownOwn, shownApp := head(ownF, limits["stage_own"]), head(appF, limits["stage_app"])
		var refs []string
		for _, p := range append(append(slices.Clone(entry), shownOwn...), shownApp...) {
			refs = append(refs, ref(s, p))
		}
		moreOwn := len(own) - len(entry) - len(shownOwn)
		moreApp := len(procs) - len(own) - len(shownApp)
		dropped.add("ход", len(ownF)-len(shownOwn)+len(appF)-len(shownApp))
		if moreOwn != 0 {
			refs = append(refs, "ещё своих "+strconv.Itoa(moreOwn))
		}
		if moreApp != 0 {
			refs = append(refs, "ещё прикладных "+strconv.Itoa(moreApp))
		}
		out = append(out, "- "+name+" ("+pstr(mustGet(st, "kind"))+"): "+strings.Join(refs, "; "))
	}
	if len(libSubs.keys) > 0 {
		var xs []string
		for _, k := range libSubs.keys {
			xs = append(xs, k+" "+strconv.Itoa(libSubs.get(k)))
		}
		out = append(out, "- Служебные подписки (обработчик в библиотеке) исполнены, в ход не выведены: "+
			strings.Join(xs, ", "))
	}

	// --- 2. от чего зависит: решения своего и прикладного кода по входам
	groups := py.NewDict[inputKey, []inputUse]()
	for _, e := range events {
		if e.Kind != "decision" || e.Call < 0 || b.Layer[e.Call] == LIB {
			continue
		}
		for k, inp := range list(get(e.D, "in")) {
			x := list(inp)
			if slices.Contains(business, pstr(x[0])) {
				key := inputKey{pstr(x[0]), pstr(x[2])}
				g, _ := groups.Get(key)
				groups.Set(key, append(g, inputUse{e, basisAt(e, k)}))
			}
		}
	}
	dataL := map[string]bool{}
	for _, kv := range data {
		dataL[py.Lower(kv.K)] = true
	}
	out = append(out, "", "## 2. От чего зависит: входы решений (свой и прикладной код)",
		"вход = значение и основание | решений/мест | места (развилки «?» первыми)")
	items := slices.Clone(groups.Keys())
	rank := func(k inputKey) [3]int {
		es, _ := groups.Get(k)
		first := 1
		if dataL[py.Lower(k.name)] {
			first = 0
		}
		pl := map[placeKey]bool{}
		for _, u := range es {
			pl[placeKey{c.Proc[u.e.Call], u.e.Line}] = true
		}
		return [3]int{first, -len(pl), -len(es)}
	}
	slices.SortStableFunc(items, func(a, z inputKey) int {
		ra, rz := rank(a), rank(z)
		for i := range ra {
			if ra[i] != rz[i] {
				return ra[i] - rz[i]
			}
		}
		return 0
	})
	for _, key := range head(items, limits["inputs"]) {
		es, _ := groups.Get(key)
		vals := newVcount()
		for _, u := range es {
			for _, i := range list(mustGet(u.e.D, "in")) {
				x := list(i)
				if pstr(x[0]) == key.kind && pyEq(x[2], key.name) {
					vals.add(x[3])
				}
			}
		}
		mc := vals.mostCommon()
		uniq := py.NewDict[string, string]()
		for i := len(mc) - 1; i >= 0; i-- {
			s := pstr(mc[i])
			uniq.Set(py.Lower(s), s)
		}
		basis := newCounter[string]()
		for _, u := range es {
			if truthy(u.basis) {
				basis.add(pstr(u.basis), 1)
			}
		}
		onlyUnknown := uniq.Len() == 1 && uniq.Has("неизвестно")
		mark := ""
		for _, bs := range basis.mostCommon() {
			if !(bs == "неизвестно" && onlyUnknown) {
				mark += basisMark[bs]
			}
		}
		places := py.NewDict[placeKey, []TEvent]()
		for _, u := range es {
			k := placeKey{c.Proc[u.e.Call], u.e.Line}
			pe, _ := places.Get(k)
			places.Set(k, append(pe, u.e))
		}
		ordered := slices.Clone(places.Keys())
		slices.SortStableFunc(ordered, func(a, z placeKey) int {
			ea, _ := places.Get(a)
			ez, _ := places.Get(z)
			ka := [4]int{b2i(!pyEq(get(ea[0].D, "v"), "неизвестно")), b2i(b.Layer[ea[0].Call] != OWN), a.proc, a.line}
			kz := [4]int{b2i(!pyEq(get(ez[0].D, "v"), "неизвестно")), b2i(b.Layer[ez[0].Call] != OWN), z.proc, z.line}
			for i := range ka {
				if ka[i] != kz[i] {
					return ka[i] - kz[i]
				}
			}
			return 0
		})
		shownP := head(ordered, limits["places"])
		var refs []string
		for _, pk := range shownP {
			pes, _ := places.Get(pk)
			marks := map[string]bool{}
			for _, e := range pes {
				m, ok := vShort[pstr(get(e.D, "v"))]
				if !ok {
					m = "?"
				}
				marks[m] = true
			}
			ms := make([]string, 0, len(marks))
			for m := range marks {
				ms = append(ms, m)
			}
			slices.Sort(ms)
			refs = append(refs, b.At(pes[0].Call, pk.line)+" "+strings.Join(ms, "/"))
		}
		cond := ""
		if len(shownP) > 0 {
			pes, _ := places.Get(shownP[0])
			src, _ := get(pes[0].D, "src").(string)
			cond = spaceRe.Sub(" ", src, 0)
		}
		if cond != "" && len(refs) > 0 { // условие первого места – дословно: агенту не открывать файл ради цитаты
			refs[0] += " «" + py.Slice(cond, 0, condLen)
			if py.Len(cond) > condLen {
				refs[0] += "..."
			}
			refs[0] += "»"
		}
		tailS := ""
		if len(ordered) > len(shownP) {
			tailS = "; ещё " + strconv.Itoa(len(ordered)-len(shownP))
		}
		label := key.name
		if key.kind == "right" && strings.HasPrefix(label, "ПравоДоступа(") {
			label = strings.TrimRight(strings.TrimPrefix(label, "ПравоДоступа("), ")")
		}
		title, ok := kindTitle[key.kind]
		if !ok {
			title = key.kind + " "
		}
		out = append(out, "- "+title+label+" = "+strings.Join(head(uniq.Values(), 3), " / ")+mark+" | "+
			strconv.Itoa(len(es))+"/"+strconv.Itoa(places.Len())+" | "+strings.Join(refs, "; ")+tailS)
	}
	dropped.add("входы", max(0, len(items)-limits["inputs"]))

	// --- 3. что может отменить запись
	out = append(out, "", "## 3. Что может отменить запись или остановить путь")
	var writes []TEvent
	for _, e := range events {
		if e.Kind == "write" {
			writes = append(writes, e)
		}
	}
	for _, e := range writes {
		w := get(e.D, "written")
		why := ""
		if x := get(e.D, "why"); truthy(x) {
			why = pstr(x)
		}
		const sepW = "Отказ решают неизвестные данные: "
		if hd, rest, ok := strings.Cut(why, sepW); ok { // подписки – числом, этапы – как есть
			items := strings.Split(rest, ", ")
			var keep []string
			nSub := 0
			for _, x := range items {
				if strings.HasSuffix(x, "(подписка)") {
					nSub++
				} else {
					keep = append(keep, x)
				}
			}
			if nSub != 0 {
				keep = append(keep, "подписки ("+strconv.Itoa(nSub)+")")
			}
			why = hd + sepW + strings.Join(keep, ", ")
		}
		res := "неизвестен"
		if truthy(w) {
			res = "записан"
		} else if w == false {
			res = "не записан"
		}
		line := "- Итог записи: " + res
		if why != "" {
			line += " – " + why
		}
		out = append(out, py.Slice(line, 0, 260))
	}
	msgs := py.NewDict[string, []string]()
	for _, e := range events {
		var label string
		switch {
		case e.Kind == "message" && shown[gets(e.D, "how")]:
			text, fld := get(e.D, "text"), get(e.D, "field")
			if truthy(text) {
				label = "«" + py.Slice(pstr(text), 0, 80) + "»"
			} else {
				label = "текст из данных"
			}
			if truthy(fld) {
				label += " [" + pstr(fld) + "]"
			}
		case e.Kind == "raise" && truthy(get(e.D, "text")) && e.Call >= 0 && b.Layer[e.Call] == OWN:
			label = "исключение «" + py.Slice(pstr(get(e.D, "text")), 0, 80) + "»"
		case e.Kind == "cancel":
			label = "Отказ открытия (" + pstr(get(e.D, "how")) + ")"
		default:
			continue
		}
		_, where := b.Site(e.Call, e.Line)
		if e.Maybe != 0 {
			where += "?"
		}
		m, _ := msgs.Get(label)
		msgs.Set(label, append(m, where))
	}
	ranked := slices.Clone(msgs.Keys())
	slices.SortStableFunc(ranked, func(a, z string) int {
		ma, _ := msgs.Get(a)
		mz, _ := msgs.Get(z)
		ta, tz := b2i(strings.HasPrefix(a, "текст из данных")), b2i(strings.HasPrefix(z, "текст из данных"))
		if ta != tz {
			return ta - tz
		}
		return len(mz) - len(ma)
	})
	for _, label := range head(ranked, limits["msgs"]) {
		ws, _ := msgs.Get(label)
		u := uniq(ws)
		line := "- " + label + " ← " + strings.Join(head(u, 2), ", ")
		if len(u) > 2 {
			line += " и ещё " + strconv.Itoa(len(u)-2)
		}
		out = append(out, line)
	}
	dropped.add("сообщения", max(0, len(ranked)-limits["msgs"]))
	var outc []string
	for _, st := range stages {
		if o := get(st, "outcome"); truthy(o) {
			outc = append(outc, pstr(mustGet(st, "name"))+" ("+pstr(mustGet(st, "kind"))+"): Отказ "+
				pstr(get(o, "Отказ")))
		}
	}
	allUnknown := true
	for _, x := range outc {
		allUnknown = allUnknown && strings.HasSuffix(x, "неизвестно")
	}
	if len(outc) > 0 && !(len(writes) > 0 && allUnknown) {
		out = append(out, "- Отказ по этапам: "+strings.Join(outc, "; "))
	}

	// --- 4. что код ставит в объект: место – процедура своего или прикладного кода, библиотека – строкой вызова
	out = append(out, "", "## 4. Что код ставит в объект")
	type aKey struct {
		s    int
		proc string
	}
	type aItem struct{ name, v string }
	type aRec struct {
		lines []string
		items []aItem
	}
	assigned := py.NewDict[aKey, *aRec]()
	for _, e := range events {
		var item aItem
		q := ""
		if e.Maybe != 0 {
			q = "?"
		}
		switch {
		case e.Kind == "attr" && gets(e.D, "of") == "объект":
			item = aItem{pstr(mustGet(e.D, "name")), pstr(get(e.D, "v")) + q}
		case e.Kind == "row" && !pyEq(get(e.D, "how"), "="):
			item = aItem{"ТЧ " + pstr(get(e.D, "tab")), pstr(get(e.D, "how")) + q}
		default:
			continue
		}
		_, site := b.Site(e.Call, e.Line)
		proc, line, _ := strings.Cut(site, ":")
		rec, ok := assigned.Get(aKey{e.Stage, proc})
		if !ok {
			rec = &aRec{}
			assigned.Set(aKey{e.Stage, proc}, rec)
		}
		line = strings.ReplaceAll(line, " → библ.", "(библ.)")
		if !slices.Contains(rec.lines, line) {
			rec.lines = append(rec.lines, line)
		}
		if !slices.Contains(rec.items, item) {
			rec.items = append(rec.items, item)
		}
	}
	items4 := slices.Clone(assigned.Keys())
	slices.SortStableFunc(items4, func(a, z aKey) int { return a.s - z.s })
	keep := make([]int, len(items4))
	for i := range keep {
		keep[i] = i
	}
	notOwnProc := func(k int) int {
		h, _, _ := strings.Cut(items4[k].proc, ".")
		return b2i(!slices.Contains([]string{"ФМ", "МО", "ММ", "Лок"}, h))
	}
	slices.SortStableFunc(keep, func(a, z int) int {
		if x, y := notOwnProc(a), notOwnProc(z); x != y {
			return x - y
		}
		ra, _ := assigned.Get(items4[a])
		rz, _ := assigned.Get(items4[z])
		return len(rz.items) - len(ra.items)
	})
	keep = head(keep, limits["assign"])
	slices.Sort(keep)
	for _, k := range keep {
		key := items4[k]
		rec, _ := assigned.Get(key)
		byV := py.NewDict[string, []string]()
		for _, it := range rec.items {
			ns, _ := byV.Get(it.v)
			byV.Set(it.v, append(ns, it.name))
		}
		var vals []string
		for v, ns := range byV.All() {
			s := strings.Join(head(ns, 5), ", ")
			if len(ns) > 5 {
				s += " и ещё " + strconv.Itoa(len(ns)-5)
			}
			vals = append(vals, s+" = "+v)
		}
		at := key.proc
		if slices.ContainsFunc(rec.lines, func(l string) bool { return l != "" }) {
			at = key.proc + ":" + strings.Join(head(rec.lines, 4), ",")
		}
		sname := "-"
		if key.s >= 0 {
			sname = pstr(mustGet(stages[key.s], "name"))
		}
		line := "- " + sname + ", " + at + ": " + strings.Join(head(vals, 4), "; ")
		if len(vals) > 4 {
			line += "; ещё " + strconv.Itoa(len(vals)-4)
		}
		out = append(out, line)
	}
	dropped.add("заполнение", max(0, len(items4)-limits["assign"]))

	// --- 5. движения
	out = append(out, b.moves(limits, dropped)...)

	// --- 6. кто ещё пишет и читает (статика)
	out = append(out, b.crossSection(limits, dropped)...)

	// --- 7. чтение из базы
	out = append(out, "", "## 7. Что читается из базы (свой и прикладной код; номер – текст запроса в JOURNAL.json)")
	reads := py.NewDict[string, []string]()
	unknownQ, libQ := 0, 0
	for _, e := range events {
		if e.Kind != "query" || e.Call < 0 {
			continue
		}
		if b.Layer[e.Call] == LIB {
			libQ++
			continue
		}
		a, where := b.Site(e.Call, e.Line)
		var tables []string
		for _, x := range list(get(e.D, "tables")) {
			tables = append(tables, pstr(x))
		}
		if a < 0 {
			continue
		}
		if get(e.D, "text") == nil && len(tables) == 0 {
			unknownQ++
			continue
		}
		key := strings.Join(tables, ", ")
		if key == "" {
			key = "?"
		}
		r, _ := reads.Get(key)
		reads.Set(key, append(r, where+"#"+pstr(get(e.D, "text"))))
	}
	items5 := slices.Clone(reads.Keys())
	slices.SortStableFunc(items5, func(a, z string) int {
		ra, _ := reads.Get(a)
		rz, _ := reads.Get(z)
		return len(rz) - len(ra)
	})
	for _, key := range head(items5, limits["reads"]) {
		ws, _ := reads.Get(key)
		u := uniq(ws)
		line := "- " + key + " ← " + u[0]
		if len(u) > 1 {
			line += " и ещё " + strconv.Itoa(len(u)-1)
		}
		out = append(out, line)
	}
	dropped.add("чтение", max(0, len(items5)-limits["reads"]))
	out = append(out, "- текст неизвестен (собран из данных): "+strconv.Itoa(unknownQ)+"; запросов библиотек свёрнуто: "+
		strconv.Itoa(libQ))

	// --- 8. не исполнено: корни неисполненных поддеревьев своего и прикладного кода
	out = append(out, "", "## 8. Не исполнено (ответ по этим местам – только «предположительно»)")
	roots := py.NewDict[int, []int]()
	for i := 0; i < b.N; i++ {
		par := c.Parent[i]
		if b.Status[i] == "" || par >= 0 && b.Status[par] != "" || b.Layer[i] == LIB {
			continue
		}
		r, _ := roots.Get(c.Proc[i])
		roots.Set(c.Proc[i], append(r, i))
	}
	items6 := slices.Clone(roots.Keys())
	slices.SortStableFunc(items6, func(a, z int) int {
		ra, _ := roots.Get(a)
		rz, _ := roots.Get(z)
		if x, y := b2i(b.Layer[ra[0]] != OWN), b2i(b.Layer[rz[0]] != OWN); x != y {
			return x - y
		}
		return len(rz) - len(ra)
	})
	for _, p := range head(items6, limits["notrun"]) {
		calls, _ := roots.Get(p)
		reasons := newCounter[string]()
		for _, i := range calls {
			reasons.add(b.Status[i], 1)
		}
		par := c.Parent[calls[0]]
		frm := "платформа"
		if par >= 0 {
			_, frm = b.Site(par, c.Line[calls[0]])
		}
		var rs []string
		for _, k := range reasons.keys {
			rs = append(rs, k+" "+strconv.Itoa(reasons.get(k)))
		}
		out = append(out, "- "+b.ProcRef(p, true)+" – "+strings.Join(rs, ", ")+" ← "+frm)
	}
	dropped.add("не исполнено", max(0, len(items6)-limits["notrun"]))
	fr := newVcount()
	for _, e := range events {
		if e.Kind == "frontier" {
			fr.add(get(e.D, "why"))
		}
	}
	libNot := newCounter[string]()
	ownNot := 0
	for i := 0; i < b.N; i++ {
		if b.Status[i] != "" && b.Layer[i] == LIB {
			libNot.add(b.Status[i], 1)
		}
		if b.Status[i] != "" && b.Layer[i] == OWN {
			ownNot++
		}
	}
	out = append(out, "- своих вызовов не исполнено: "+strconv.Itoa(ownNot))
	line := "- библиотеки: не исполнено " + strconv.Itoa(libNot.sum()) + " вызовов"
	if len(libNot.keys) > 0 {
		var xs []string
		for _, k := range libNot.mostCommon() {
			xs = append(xs, k+" "+strconv.Itoa(libNot.get(k)))
		}
		line += " (" + strings.Join(xs, ", ") + ")"
	}
	if len(fr.c.keys) > 0 {
		var xs []string
		for _, k := range fr.c.keys {
			xs = append(xs, pstr(fr.vals[k])+" ×"+strconv.Itoa(fr.c.get(k)))
		}
		line += "; граница: " + strings.Join(xs, ", ")
	}
	out = append(out, line)

	// --- свёрнуто
	raiseSilent, raiseApp, jr, libCalls, libDec := 0, 0, 0, 0, 0
	for _, e := range events {
		switch {
		case e.Kind == "raise" && !truthy(get(e.D, "text")):
			raiseSilent++
		case e.Kind == "raise" && e.Call >= 0 && b.Layer[e.Call] != OWN:
			raiseApp++
		case e.Kind == "message" && pyEq(get(e.D, "how"), "ЗаписьЖурналаРегистрации"):
			jr++
		case e.Kind == "decision" && e.Call >= 0 && b.Layer[e.Call] == LIB:
			libDec++
		}
	}
	for _, x := range b.Layer {
		if x == LIB {
			libCalls++
		}
	}
	var dr []string
	for _, k := range dropped.keys {
		if v := dropped.get(k); v != 0 {
			dr = append(dr, k+" "+strconv.Itoa(v))
		}
	}
	drs := strings.Join(dr, ", ")
	if drs == "" {
		drs = "нет"
	}
	out = append(out, "", "Свёрнуто: библиотечных вызовов "+strconv.Itoa(libCalls)+" ("+
		strconv.Itoa(libCalls*100/max(b.N, 1))+"%), их решений "+strconv.Itoa(libDec)+"; исключений без текста "+
		strconv.Itoa(raiseSilent)+" и с текстом вне своего кода "+strconv.Itoa(raiseApp)+
		" (проверки параметров и встраивания); записей журнала регистрации "+strconv.Itoa(jr)+
		"; отброшено строк по пределу: "+drs+".")
	return out
}

func b2i(x bool) int {
	if x {
		return 1
	}
	return 0
}

// mustGet – d[k]: нет ключа – KeyError, как у Python.
func mustGet(d any, k string) any {
	o, _ := d.(canon.Obj)
	v, ok := o.Get(k)
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(k)})
	}
	return v
}

func sourceDir(t string) (string, bool) {
	return source.TypeDirs.Get(t)
}

// moreU – more раздела «Движения»: без повторов, первые k и «и ещё N».
func moreU(xs []string, k int) string {
	return joinMore(uniq(xs), k)
}

type moveEv struct {
	d          canon.Obj
	mb         int
	proc, line string
}

type moveW struct {
	write any
	mb    int
	rows  any
}

type regMoves struct {
	write []moveW
	ev    []moveEv
	indep any
}

func (r *regMoves) status() string {
	if len(r.write) > 0 {
		sure := true
		rows := map[string]bool{}
		for _, w := range r.write {
			sure = sure && w.mb == 0 && pyEq(w.write, "Истина")
			rows[pstr(w.rows)] = true
		}
		s := "пишет?"
		if sure {
			s = "пишет"
		}
		if len(rows) == 1 && rows["0"] {
			s += " (0 строк – прежние движения стираются)"
		}
		return s
	}
	for _, e := range r.ev {
		if pyEq(get(e.d, "op"), "Записать") {
			return "пишет код (Записать)"
		}
	}
	return "не пишет"
}

func regTitle(reg string) string {
	kind, name, _ := strings.Cut(reg, ".")
	s, ok := regShort[kind]
	if !ok {
		s = kind
	}
	return s + " " + name
}

// moves – раздел «Движения»: по регистру – пишет ли (платформа после ОбработкаПроведения или код), где поставлен
// Записывать, где добавляются записи и какие поля из какого выражения кода; регистры движений документа, которых код
// не касался. Независимые наборы библиотек (служебные регистры) – числом. Чужие объекты, которые пишет свой и
// прикладной код (fwrite), – одной строкой.
func (b *Brief) moves(limits limitSet, dropped *counter[string]) []string {
	events, spec := b.T.Events, b.Run.Spec
	out := []string{"", "## 5. Движения: что документ пишет в регистры (РН, РС, РБ, РР – регистр накопления, сведений, " +
		"бухгалтерии, расчёта; поле ← выражение кода; строк в базе обычно не знаем)"}
	var fw []string
	for _, e := range events {
		if e.Kind == "fwrite" && e.Call >= 0 && b.Layer[e.Call] != LIB {
			d := e.D
			s := pstr(mustGet(d, "what"))
			if truthy(get(d, "new")) {
				s += " (новый)"
			}
			s += " " + pstr(mustGet(d, "op"))
			if e.Maybe != 0 {
				s += "?"
			}
			_, site := b.Site(e.Call, e.Line)
			s += " " + site
			if f := get(d, "fields"); truthy(f) {
				s += ": " + strings.Join(keysOf(f), ", ")
			}
			fw = append(fw, s)
		}
	}
	fw = uniq(fw)
	k := limits["places"] + 1
	var foreign []string
	if len(fw) > 0 {
		line := "- чужие объекты, которые пишет код (" + strconv.Itoa(len(fw)) + "): " + strings.Join(head(fw, k), "; ")
		if len(fw) > k {
			line += " и ещё " + strconv.Itoa(len(fw)-k)
		}
		foreign = []string{line}
	}
	regs := py.NewDict[string, *regMoves]()
	libSets := map[string]bool{}
	for _, e := range events {
		if e.Kind != "move" {
			continue
		}
		d := e.D
		reg := pstr(mustGet(d, "reg"))
		if truthy(get(d, "indep")) && e.Call >= 0 && b.Layer[e.Call] == LIB {
			libSets[reg] = true
			continue
		}
		r, ok := regs.Get(reg)
		if !ok {
			r = &regMoves{indep: get(d, "indep")}
			regs.Set(reg, r)
		}
		if pyEq(mustGet(d, "op"), "запись") {
			r.write = append(r.write, moveW{get(d, "write"), e.Maybe, get(d, "rows")})
			continue
		}
		site := "платформа"
		if e.Call >= 0 {
			_, site = b.Site(e.Call, e.Line)
		}
		proc, line, _ := strings.Cut(site, ":")
		r.ev = append(r.ev, moveEv{d, e.Maybe, proc, line})
	}
	if regs.Len() == 0 && !truthy(get(spec, "post")) {
		return append(append(out, "- сценарий без «Провести»: проведение не исполнялось"), foreign...)
	}
	var items []string
	for k, r := range regs.All() {
		if !truthy(r.indep) {
			items = append(items, k)
		}
	}
	slices.SortStableFunc(items, func(a, z string) int {
		ra, _ := regs.Get(a)
		rz, _ := regs.Get(z)
		if x, y := b2i(ra.status() == "не пишет"), b2i(rz.status() == "не пишет"); x != y {
			return x - y
		}
		return strings.Compare(a, z)
	})
	sortedRegs := slices.Clone(regs.Keys())
	slices.Sort(sortedRegs)
	var indep []string
	for _, k := range sortedRegs {
		r, _ := regs.Get(k)
		if !truthy(r.indep) || r.status() == "не пишет" {
			continue
		}
		at, found, allMb := "", false, true
		for _, e := range r.ev {
			if pyEq(get(e.d, "op"), "Записать") {
				if !found {
					at, found = e.proc+":"+e.line, true
				}
				allMb = allMb && e.mb != 0
			}
		}
		if !found {
			panic(&py.Exc{Type: "StopIteration"})
		}
		s := regTitle(k) + " " + at
		if allMb {
			s += "?"
		}
		indep = append(indep, s)
	}
	for _, reg := range head(items, limits["moves"]) {
		r, _ := regs.Get(reg)
		base := ""
		if len(r.ev) > 0 {
			cnt := newCounter[string]()
			for _, e := range r.ev {
				cnt.add(e.proc, 1)
			}
			base = cnt.mostCommon()[0]
		}
		at := func(proc, line string) string {
			if proc == base {
				return ":" + line
			}
			return proc + ":" + line
		}
		q := func(mb int) string {
			if mb != 0 {
				return "?"
			}
			return ""
		}
		parts := []string{r.status()}
		if base != "" {
			parts = append(parts, "в "+base)
		}
		var flag, add, ops []string
		for _, e := range r.ev {
			op := pstr(mustGet(e.d, "op"))
			switch op {
			case "Записывать":
				flag = append(flag, pstr(get(e.d, "v"))+q(e.mb)+" "+at(e.proc, e.line))
			case "Добавить":
				s := at(e.proc, e.line) + q(e.mb)
				if kd := get(e.d, "kind"); truthy(kd) {
					s += " (" + pstr(kd) + ")"
				}
				add = append(add, s)
			}
			if op != "Записывать" && op != "Добавить" && op != "поле" {
				ops = append(ops, op+q(e.mb)+" "+at(e.proc, e.line))
			}
		}
		if len(flag) > 0 {
			parts = append(parts, "Записывать = "+moreU(flag, 2))
		}
		if len(add) > 0 {
			parts = append(parts, "Добавить "+moreU(add, 2))
		}
		if len(ops) > 0 {
			parts = append(parts, moreU(ops, 3))
		}
		fields := py.NewDict[string, string]()
		lines := py.NewDict[string, []int]()
		for _, e := range r.ev {
			if pstr(mustGet(e.d, "op")) != "поле" {
				continue
			}
			col := pstr(mustGet(e.d, "col"))
			if fields.Has(py.Lower(col)) {
				continue
			}
			src, _ := get(e.d, "src").(string)
			var rhs string
			if m := rhsRe.Match(src); m != nil {
				rhs = m.Group(1)
			} else {
				v, ok := get(e.d, "v").(string)
				if !ok {
					panic(&py.Exc{Type: "TypeError", Msg: "object of type 'NoneType' has no len()"})
				}
				rhs = v
			}
			if py.Len(rhs) > 40 {
				rhs = py.Slice(rhs, 0, 40) + "..."
			}
			fields.Set(py.Lower(col), col+" ← "+rhs)
			n := 0
			if g := digits.Match(e.line).Group(0); g != "" {
				n, _ = strconv.Atoi(g)
			}
			ls, _ := lines.Get(e.proc)
			lines.Set(e.proc, append(ls, n))
		}
		if fields.Len() > 0 {
			var ws []string
			for p, x := range lines.All() {
				lo, hi := slices.Min(x), slices.Max(x)
				w := ""
				if p != base {
					w = p
				}
				w += ":" + strconv.Itoa(lo)
				if hi > lo {
					w += "–" + strconv.Itoa(hi)
				}
				ws = append(ws, w)
			}
			vals := fields.Values()
			s := "поля " + strings.Join(ws, "; ") + ": " + strings.Join(head(vals, limits["fields"]), ", ")
			if len(vals) > limits["fields"] {
				s += " и ещё " + strconv.Itoa(len(vals)-limits["fields"])
			}
			parts = append(parts, s)
			dropped.add("поля движений", max(0, len(vals)-limits["fields"]))
		}
		out = append(out, "- "+regTitle(reg)+": "+strings.Join(parts, "; "))
	}
	dropped.add("движения", max(0, len(items)-limits["moves"]))
	if len(indep) > 0 {
		out = append(out, "- независимые наборы, которые пишет код ("+strconv.Itoa(len(indep))+"): "+
			moreU(indep, limits["moves"]))
	}
	var silent []string
	for _, x := range b.Run.Registers {
		kind, name, _ := strings.Cut(x, ".")
		ru, ok := regRu[kind]
		if !ok {
			ru = kind
		}
		if !regs.Has(ru + "." + name) {
			silent = append(silent, regShort[kind]+" "+name)
		}
	}
	if len(silent) > 0 {
		out = append(out, "- регистры движений документа, которых код не касался ("+strconv.Itoa(len(silent))+"): "+
			moreU(silent, limits["moves"]))
	}
	if len(libSets) > 0 {
		out = append(out, "- служебные наборы библиотек (независимые, в ход не выведены): "+strconv.Itoa(len(libSets)))
	}
	return append(out, foreign...)
}

// keysOf – ключи словаря (", ".join(dict)); список – его элементы строками.
func keysOf(v any) []string {
	var out []string
	switch x := v.(type) {
	case canon.Obj:
		for _, kv := range x {
			out = append(out, kv.K)
		}
	default:
		for _, e := range list(v) {
			out = append(out, pstr(e))
		}
	}
	return out
}

// crossSection – раздел «Кто ещё» (свой предел знаков – XrefBudget): по регистру – у каких документов он ещё в
// движениях, кто ещё пишет набор, где регистр читают и зовут процедуры его модуля менеджера; по реквизиту – где
// ставят и читают вне объекта; кто ещё вызывает прикладные процедуры, которые свой код вызвал напрямую; кто создаёт
// объект. Места – по объекту метаданных (первое место и «+N» в том же), прикладные раньше библиотек. При урезании
// строк остаются права ролей, регистры, которые код сценария пишет сам, затем реквизиты, процедуры, прочие регистры.
func (b *Brief) crossSection(limits limitSet, dropped *counter[string]) []string {
	x := b.Xref
	if x == nil {
		return nil
	}
	title := "## 6. Кто ещё пишет и читает (статика по исходникам, не этот прогон; Вид Имя.МО/ММ/МН/Ф.Форма:N; " +
		"буквальный поиск: имя, собранное строкой, не находится)"
	if x.Err != nil {
		return []string{"", title, "- справочник не собран: " + py.Slice(*x.Err, 0, 200)}
	}
	k := limits["xplaces"]
	objs := func(places []Place) []string {
		by := py.NewDict[string, []Place]()
		for _, pl := range places {
			ps, _ := by.Get(pl.Obj)
			by.Set(pl.Obj, append(ps, pl))
		}
		order := slices.Clone(by.Values())
		slices.SortStableFunc(order, func(a, z []Place) int {
			if x, y := b2i(b.IsLib(a[0].Obj)), b2i(b.IsLib(z[0].Obj)); x != y {
				return x - y
			}
			if len(a) != len(z) {
				return len(z) - len(a)
			}
			return strings.Compare(a[0].Label, z[0].Label)
		})
		var out []string
		for _, ps := range order {
			s := ps[0].Label
			if ps[0].Kind != "" && ps[0].Kind != "запрос" {
				s += " (" + ps[0].Kind + ")"
			}
			if len(ps) > 1 {
				s += " +" + strconv.Itoa(len(ps)-1)
			}
			out = append(out, s)
		}
		return out
	}
	where := func(title string, places []Place) []string {
		if len(places) == 0 {
			return nil
		}
		items := objs(places)
		return []string{title + " – " + strconv.Itoa(len(places)) + " в " + strconv.Itoa(len(items)) + ": " +
			joinMore(items, k)}
	}
	touched := map[string]bool{}
	for _, e := range b.T.Events {
		if e.Kind == "move" && !pyEq(mustGet(e.D, "op"), "запись") && (e.Call < 0 || b.Layer[e.Call] != LIB) {
			touched[pstr(mustGet(e.D, "reg"))] = true
		}
	}
	var regsT, regsF []string // регистры, которые код сценария пишет сам, и остальные
	rs := slices.Clone(x.Registers)
	slices.SortStableFunc(rs, func(a, z XReg) int { return strings.Compare(a.Reg, z.Reg) })
	for _, r := range rs {
		kind, name, _ := strings.Cut(r.Reg, ".")
		first := map[string]string{}
		for _, pl := range r.Write {
			if _, ok := first[pl.Obj]; !ok {
				first[pl.Obj] = strings.TrimPrefix(pl.Label, "Док ")
			}
		}
		var docs []string
		for _, m := range r.Moves {
			d, ok := first[m]
			if !ok {
				_, d, _ = strings.Cut(m, ".")
			}
			docs = append(docs, d)
		}
		var parts []string
		if len(docs) > 0 {
			parts = append(parts, "в движениях ещё у "+strconv.Itoa(len(docs))+": "+joinMore(docs, 2*k))
		}
		var others []Place
		for _, pl := range r.Write {
			if !slices.Contains(r.Moves, pl.Obj) {
				others = append(others, pl)
			}
		}
		parts = append(parts, where("пишут ещё", others)...)
		parts = append(parts, where("читают", r.Read)...)
		parts = append(parts, where("зовут модуль менеджера", r.Calls)...)
		s, ok := regShort[kind]
		if !ok {
			s = kind
		}
		body := strings.Join(parts, "; ")
		if body == "" {
			body = "вне документа не упоминается"
		}
		line := "- " + s + " " + name + ": " + body
		if r.Capped {
			line += "; выдача урезана – имя частое"
		}
		if touched[r.Reg] {
			regsT = append(regsT, line)
		} else {
			regsF = append(regsF, line)
		}
	}
	var attrs []string
	for _, a := range x.Attrs {
		if a.Capped {
			attrs = append(attrs, "- реквизит "+a.Name+": имя частое – больше "+strconv.Itoa(Fetch)+
				" мест, по тексту не отличить")
			continue
		}
		parts := append(append(append(where("ставят", a.Set), where("читают", a.Read)...),
			where("в запросах", a.Query)...), where("в формах", a.Forms)...)
		body := strings.Join(parts, "; ")
		if body == "" {
			body = "вне объекта не упоминается"
		}
		attrs = append(attrs, "- реквизит "+a.Name+": "+body)
	}
	var calls []string
	for _, f := range x.Calls {
		body := strings.Join(where("зовут ещё", f.Places), "; ")
		if body == "" {
			body = "больше никто (по полному имени)"
		}
		line := "- " + f.Proc + "(): " + body
		if f.Capped {
			line += "; выдача урезана"
		}
		calls = append(calls, line)
	}
	var create []string
	if len(x.Create) > 0 {
		create = []string{"- " + pstr(mustGet(b.Run.Spec, "base")) + ": " + where("создают", x.Create)[0]}
	}
	rights := b.rightsLine(&x.Rights, k)
	// при урезании остаются: права (одна строка), регистры, которые пишет сценарий, реквизиты, вызванные процедуры,
	// прочие регистры
	var lines []string
	for _, part := range [][]string{rights, regsT, attrs, calls, regsF, create} {
		lines = append(lines, part...)
	}
	dropped.add("кто ещё", max(0, len(lines)-limits["xref"]))
	return append([]string{"", title}, head(lines, limits["xref"])...)
}

// rightsLine – права ролей на объект сценария строкой: добавление, изменение, проведение – роли; RLS – роли и права;
// роли со всеми правами на новые объекты; привилегированный режим проведения.
func (b *Brief) rightsLine(r *XRights, k int) []string {
	var parts []string
	for right, title := range Rights.All() {
		var names []string
		for _, x := range r.Roles {
			if v, ok := x.Rights.Get(right); ok && v[0] {
				names = append(names, x.Role)
			}
		}
		if len(names) > 0 {
			parts = append(parts, title+" – "+strconv.Itoa(len(names))+": "+joinMore(names, k))
		}
	}
	var rls []string
	for _, x := range r.Roles {
		var ns []string
		for n, v := range x.Rights.All() {
			if v[1] {
				ns = append(ns, n)
			}
		}
		if len(ns) > 0 {
			rls = append(rls, x.Role+":"+pstr(x.Line)+" ("+strings.Join(ns, ", ")+")")
		}
	}
	if len(rls) > 0 {
		parts = append(parts, "ограничение записей (RLS) – "+strconv.Itoa(len(rls))+": "+joinMore(rls, k))
	}
	if len(r.NewObjects) > 0 {
		parts = append(parts, "все права на новые объекты – "+strings.Join(r.NewObjects, ", "))
	}
	if len(r.Privileged) > 0 {
		var ps []string
		for _, x := range r.Privileged {
			ps = append(ps, map[string]string{"Post": "проведение", "Unpost": "отмена"}[x])
		}
		parts = append(parts, strings.Join(ps, " и ")+" – в привилегированном режиме")
	}
	if len(parts) == 0 {
		return nil
	}
	return []string{"- права (" + b.Repo.Root + "/Roles/<Роль>/Ext/Rights.xml:N): " + strings.Join(parts, "; ")}
}

// Markdown – JOURNAL.md: раздел «Кто ещё» – не длиннее XrefBudget (сначала меньше мест в строке, затем строк),
// остальное – не длиннее budget: разделы урезаются по кругу от наименее ценного, не ниже пола.
func (b *Brief) Markdown(budget int) string {
	limits := limitSet{}
	for k, v := range limitsDefault {
		limits[k] = v
	}
	for plen(b.crossSection(limits, newCounter[string]())) > XrefBudget && limits["xref"] > 1 {
		if limits["xplaces"] > 2 {
			limits["xplaces"]--
		} else {
			limits["xref"]--
		}
	}
	budget += plen(b.crossSection(limits, newCounter[string]()))
	text, step := b.build(limits), 0
	for plen(text) > budget && step < 200 {
		f := floors[step%len(floors)]
		if limits[f.k] > f.n {
			limits[f.k]--
			text = b.build(limits)
		}
		step++
	}
	return strings.Join(text, "\n") + "\n"
}

// ---------- JOURNAL.json ----------

type machineProc struct {
	rng    [2]int
	run    int
	maybe  int
	notRun *py.Dict[string, int]
	layer  string
}

type machineFile struct {
	procs     *py.Dict[string, *machineProc]
	decisions []any
	lines     map[int]bool
}

// Machine – JOURNAL.json по файлу исходников: процедуры (диапазон, исполнена / сколько раз «может быть» / почему нет,
// слой), решения (строка, итог, «может быть», входы с основанием, основание решения), строки событий и вызовов;
// тексты запросов. Значение – канонического вида (canon.PyDumps – как json.dumps Python).
func (b *Brief) Machine() canon.Obj {
	t, c := b.T, b.T.Calls
	files := py.NewDict[string, *machineFile]()
	file := func(path string) *machineFile {
		f, ok := files.Get(path)
		if !ok {
			f = &machineFile{procs: py.NewDict[string, *machineProc](), lines: map[int]bool{}}
			files.Set(path, f)
		}
		return f
	}
	for i := 0; i < b.N; i++ {
		p := c.Proc[i]
		a, e := b.ProcRange(p)
		f := file(b.mustPath(p))
		rec, ok := f.procs.Get(t.Procs[p].Name)
		if !ok {
			rec = &machineProc{rng: [2]int{a, e}, notRun: py.NewDict[string, int](), layer: b.Layer[i]}
			f.procs.Set(t.Procs[p].Name, rec)
		}
		if b.Status[i] != "" {
			n, _ := rec.notRun.Get(b.Status[i])
			rec.notRun.Set(b.Status[i], n+1)
			continue
		}
		rec.run++
		rec.maybe += c.Maybe[i]
		if par := c.Parent[i]; par >= 0 {
			file(b.mustPath(c.Proc[par])).lines[c.Line[i]] = true
		}
	}
	moves := []any{}
	for _, e := range t.Events {
		if e.Kind == "move" && e.Call < 0 {
			moves = append(moves, with(canon.O("file", nil, "line", 0, "maybe", e.Maybe), flat(e.D)...))
		}
		if e.Call < 0 {
			continue
		}
		path := b.mustPath(c.Proc[e.Call])
		f := file(path)
		f.lines[e.Line] = true
		if e.Kind == "move" {
			moves = append(moves, with(canon.O("file", path, "line", e.Line, "maybe", e.Maybe), flat(e.D)...))
		}
		if e.Kind == "decision" {
			ins := list(get(e.D, "in"))
			bs := list(get(e.D, "basis"))
			if len(bs) == 0 {
				bs = make([]any, 99)
			}
			in := []any{}
			for k := 0; k < min(len(ins), len(bs)); k++ {
				x := list(ins[k])
				in = append(in, []any{x[0], x[2], x[3], bs[k]})
			}
			f.decisions = append(f.decisions, canon.O("line", e.Line, "v", get(e.D, "v"), "maybe", e.Maybe,
				"how", get(e.D, "how"), "cond", get(e.D, "src"), "in", in))
		}
	}
	spec := b.Run.Spec
	sc := canon.Obj{}
	for _, k := range []string{"base", "existing", "data", "change", "write", "post"} {
		sc = append(sc, canon.KV{K: k, V: get(spec, k)})
	}
	keys := slices.Clone(files.Keys())
	slices.Sort(keys)
	fo := canon.Obj{}
	for _, k := range keys {
		f, _ := files.Get(k)
		procs := canon.Obj{}
		for n, r := range f.procs.All() {
			nr := canon.Obj{}
			for s, v := range r.notRun.All() {
				nr = append(nr, canon.KV{K: s, V: v})
			}
			procs = append(procs, canon.KV{K: n, V: canon.O("range", []any{r.rng[0], r.rng[1]}, "run", r.run,
				"maybe", r.maybe, "not_run", nr, "layer", r.layer)})
		}
		lines := make([]int, 0, len(f.lines))
		for l := range f.lines {
			lines = append(lines, l)
		}
		slices.Sort(lines)
		ls := make([]any, len(lines))
		for i, l := range lines {
			ls[i] = l
		}
		dec := f.decisions
		if dec == nil {
			dec = []any{}
		}
		fo = append(fo, canon.KV{K: k, V: canon.O("procs", procs, "decisions", dec, "lines", ls)})
	}
	texts := t.Texts
	if !truthy(texts) {
		texts = []any{}
	}
	var xr any
	if b.Xref != nil {
		xr = b.Xref.Canon()
	}
	return canon.O("scenario", sc, "repo", b.Repo.Name, "graph", b.Repo.Sha, "files", fo, "moves", moves,
		"texts", texts, "xref", xr)
}

// flat – пары словаря для with.
func flat(o canon.Obj) []any {
	out := make([]any, 0, 2*len(o))
	for _, kv := range o {
		out = append(out, kv.K, kv.V)
	}
	return out
}
