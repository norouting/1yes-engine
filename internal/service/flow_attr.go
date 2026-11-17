// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_attr.py
//
// Лента реквизита 1Yes.Flow: как появился объект – случаи (плашки), что 1С делает с реквизитом в выбранном случае –
// шаги со значением и деревом логики, при «Записать» и «Провести» – где его читают, дальше – кто читает его по коду.
// Поиск по коду – viz.FindAttr (кеш на коммит графа и подпись кода), сценарий – flowLayer (кеш на диске), лента –
// viz.Ribbon. Случаи: create, copy, basis:<Тип.Имя>, input – сценарием; processing:... – сама обработка на данных
// примера (proc_run); остальные – по коду. Чего в базе нет, подставлено – auto: поле, которое заполняет пользователь,
// в примере заполнено.
package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

const (
	faProcPresses = 3 // PROC_PRESSES: сколько раз аналитик жмёт команду формы обработки, пока она не создаст объект
	faProcV       = 5 // PROC_V: формат прогона обработки в кеше
)

var faBOM = string(rune(0xfeff))

var (
	reFaProc    = pyre.MustCompile(`(Обработка|Отчет)\.([\wЁё]+)\.Форма\.([\wЁё]+)\.([\wЁё]+)`, 0)
	reFaAtMod   = pyre.MustCompile(`([^.]+)\.([^.]+)\.(МодульОбъекта|МодульМенеджера)\.(.+)`, 0)
	reFaAtComm  = pyre.MustCompile(`([^.]+)\.([^.]+)`, 0)
	reFaKeyVal  = pyre.MustCompile(`([\wЁё]+)\.([\wЁё]+)(?:\s*=\s*"([^"]*)")?`, 0)
	reFaAggNest = pyre.MustCompile(`(минимум|максимум|сумма) \(\1 \((.*)\)\)`, 0)
	reFaAggMin  = pyre.MustCompile(`^минимум \((.*)\)$`, 0)
	reFaAggMax  = pyre.MustCompile(`^максимум \((.*)\)$`, 0)
	reFaReads   = pyre.MustCompile(`[\wЁё]+\.([\wЁё]+)`, 0)
	reFaPath2   = pyre.MustCompile(`([\wЁё]+)\.([\wЁё]+)`, 0)
	reFaIns     = pyre.MustCompile(`(?i)(?:Вставить|Insert)\(\s*\"[^\"]*\"\s*,\s*(.+)\)$`, 0)
	reFaEqTail  = pyre.MustCompile(`=\s*(.+)$`, 0)
	reFaDate    = pyre.MustCompile(`\d\d\.\d\d\.\d{4}`, 0)
	reFaLit     = pyre.MustCompile(`(?i)\s*(?:"|НСтр\(|NStr\()`, 0)
	reFaNo      = pyre.MustCompile(`№\d+`, 0)
	reFaWord    = pyre.MustCompile(`[\wЁё]+`, 0)
	reFaCfgRef  = pyre.MustCompile(`cfg:(\w+)Ref\.(\w+)`, 0)
	reFaSelect  = pyre.MustCompile(`(?is)^.*\b(?:ВЫБРАТЬ|SELECT)(?:\s+(?:РАЗЛИЧНЫЕ|DISTINCT))?`+
		`(?:\s+(?:ПЕРВЫЕ|TOP)\s+\d+)?\s+`, 0)
	reFaEnumVal = pyre.MustCompile(`(?i)(?:ЗНАЧЕНИЕ|VALUE)\(\s*(?:Перечисление|Enum)\.(\w+)\.(\w+)\s*\)`, 0)
)

// ---------- значения Python ----------

// faTry – try: f() except Exception: true – исключение (любое: так ловит Python).
func faTry(f func()) (failed bool) {
	defer func() {
		if r := recover(); r != nil {
			failed = true
		}
	}()
	f()
	return false
}

// faCut2 – a, b = s.split(".", 1): точки нет – ValueError.
func faCut2(s string) (string, string) {
	a, b, ok := strings.Cut(s, ".")
	if !ok {
		py.Throw("ValueError", "not enough values to unpack (expected 2, got 1)")
	}
	return a, b
}

// faUnpack – распаковка s.split(sep) в n частей: частей не n – ValueError.
func faUnpack(s, sep string, n int) []string {
	parts := strings.Split(s, sep)
	if len(parts) < n {
		py.Throw("ValueError", "not enough values to unpack (expected "+itoa(n)+", got "+itoa(len(parts))+")")
	}
	if len(parts) > n {
		py.Throw("ValueError", "too many values to unpack (expected "+itoa(n)+")")
	}
	return parts
}

// faTuple – распаковка элемента списка в n значений.
func faTuple(v any, n int) []any {
	xs := viz.Items(v)
	if len(xs) < n {
		py.Throw("ValueError", "not enough values to unpack (expected "+itoa(n)+", got "+itoa(len(xs))+")")
	}
	if len(xs) > n {
		py.Throw("ValueError", "too many values to unpack (expected "+itoa(n)+")")
	}
	return xs
}

// faAt – xs[i] списка: отрицательный – с конца, вне – IndexError.
func faAt(xs []any, i int64) any {
	if i < 0 {
		i += int64(len(xs))
	}
	if i < 0 || i >= int64(len(xs)) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[i]
}

// faInt – isinstance(v, int): целое (булево у Python – тоже int).
func faInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// faSet – d[k] = v у словаря JSON на месте (у canon.Obj – только существующий ключ).
func faSet(d any, k string, v any) {
	switch x := d.(type) {
	case viz.D:
		x.Set(k, v)
		return
	case canon.Obj:
		for i := range x {
			if x[i].K == k {
				x[i].V = v
				return
			}
		}
	}
	py.Throw("TypeError", "'"+canonType(d)+"' object does not support item assignment")
}

// faD – словарь JSON (d.items()): не словарь – AttributeError.
func faD(v any) viz.D {
	switch x := v.(type) {
	case viz.D:
		return x
	case canon.Obj:
		return viz.CopyD(x)
	}
	py.Throw("AttributeError", "'"+canonType(v)+"' object has no attribute 'items'")
	return nil
}

// faIn – x in c: в списке – элемент, в строке – подстрока, в словаре – ключ.
func faIn(c any, x string) bool {
	switch y := c.(type) {
	case string:
		return strings.Contains(y, x)
	case viz.D:
		return y.Has(x)
	case canon.Obj:
		_, ok := y.Get(x)
		return ok
	}
	for _, e := range viz.Items(c) {
		if viz.PyEq(e, x) {
			return true
		}
	}
	return false
}

// faOneOf – v in (строки...).
func faOneOf(v any, xs ...string) bool {
	for _, x := range xs {
		if viz.PyEq(v, x) {
			return true
		}
	}
	return false
}

// faUnknown – v in (None, "неизвестно", "?").
func faUnknown(v any) bool { return v == nil || faOneOf(v, "неизвестно", "?") }

// faUniq – list(dict.fromkeys(xs)).
func faUniq(xs []any) []any {
	seen := map[string]bool{}
	out := []any{}
	for _, x := range xs {
		k := keyOf(x)
		if !seen[k] {
			seen[k] = true
			out = append(out, x)
		}
	}
	return out
}

func faJoin(xs []any, sep string) string {
	ss := make([]string, len(xs))
	for i, x := range xs {
		ss[i] = viz.PyStr(x)
	}
	return strings.Join(ss, sep)
}

// faStrs – типы реквизита (types or []): None – пропуск.
func faStrs(v any) []string {
	var out []string
	for _, x := range viz.Items(v) {
		if x != nil {
			out = append(out, viz.PyStr(x))
		}
	}
	return out
}

// faTitleOr – v or dflt строкой.
func faTitleOr(v any, dflt string) string {
	if viz.Truthy(v) {
		return viz.PyStr(v)
	}
	return dflt
}

// faRu – RU_TYPES.get(t, t): вид по-английски.
func faRu(t string) string {
	if x, ok := source.RuTypes.Get(t); ok {
		return x
	}
	return t
}

// faNodeTitle – next((x.get("title") for x in schema["nodes"] if x["id"] == id), None).
func faNodeTitle(schema, id any) any {
	for _, n := range viz.Items(mustGet(schema, "nodes")) {
		if viz.PyEq(mustGet(n, "id"), id) {
			return viz.Get(n, "title")
		}
	}
	return nil
}

func faHasNode(schema any, id string) bool {
	for _, n := range viz.Items(mustGet(schema, "nodes")) {
		if viz.PyEq(mustGet(n, "id"), id) {
			return true
		}
	}
	return false
}

// faCaseHit – случай или пункт меню случая с id kase | nil.
func faCaseHit(st any, kase string) any {
	for _, c := range viz.Items(mustGet(st, "cases")) {
		if viz.PyEq(mustGet(c, "id"), kase) {
			return c
		}
		for _, x := range viz.Items(viz.Get(c, "menu")) {
			if viz.PyEq(mustGet(x, "id"), kase) {
				return x
			}
		}
	}
	return nil
}

func faLast(s, sep string) string { return s[strings.LastIndex(s, sep)+len(sep):] }

// ---------- static, how ----------

var (
	faStaticMu sync.Mutex
	faStatic   = map[[3]string]viz.D{} // _STATIC: поиск не ответил – результат только в памяти процесса
)

// faSig – _sig: подпись кода поиска по коду (у Go – подпись бинарника, как у сценария): правка поиска сбрасывает кеш.
func faSig() string {
	s := scenarioSig()
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// attrStatic – static: кто ставит и кто читает реквизит (viz.FindAttr) – кеш на диске на коммит графа и подпись кода
// поиска; поиск по коду не ответил (заметка «не ответил») – результат только в памяти процесса: неполный на диск не
// кладём.
func attrStatic(repo *source.Repo, ref, attr string) viz.D {
	schema, err := viz.Build(repo, ref)
	throw(err)
	t, name := faCut2(viz.PyStr(mustGet(schema, "root")))
	rel := "_viz/attr_" + faSig() + "_" + t + "." + name + "." + attr + ".json"
	p := filepath.Join(repo.Cache, filepath.FromSlash(rel))
	if fileExists(p) {
		data, err := os.ReadFile(p)
		if err != nil {
			py.Throw("OSError", err.Error())
		}
		v, err := canon.ParsePy(string(data))
		if err != nil {
			py.Throw("JSONDecodeError", err.Error())
		}
		return faD(viz.FromJSON(v))
	}
	key := [3]string{repo.Name, repo.Sha, rel}
	faStaticMu.Lock()
	got, ok := faStatic[key]
	faStaticMu.Unlock()
	if ok {
		return got
	}
	out, err := viz.FindAttr(repo, t, name, attr)
	throw(err)
	for _, n := range viz.Items(viz.Get(out, "notes")) {
		if strings.Contains(viz.PyStr(n), "не ответил") {
			faStaticMu.Lock()
			faStatic[key] = out
			faStaticMu.Unlock()
			return out
		}
	}
	write := source.WriteAtomic // запись файла кеша: стенд и тесты подставляют свою (Repo.Write)
	if repo.Write != nil {
		write = repo.Write
	}
	if err := write(p, canon.PyDumps(viz.ToObj(out), false)); err != nil {
		throw(err)
	}
	return out
}

// ResetCaches – для стенда: слои логики и ленты «Сформировать» (_LAYERS) и найденное поиском по коду в памяти
// процесса (_STATIC) – с нуля.
func ResetCaches() {
	layersMu.Lock()
	layers = map[layerKey]layerHit{}
	layersMu.Unlock()
	faStaticMu.Lock()
	faStatic = map[[3]string]viz.D{}
	faStaticMu.Unlock()
	composeMu.Lock()
	composeLayers = map[composeKey]viz.D{}
	composeFoRead = map[composeKey][]string{}
	composeMu.Unlock()
}

// attrHow – how: «как читает» у читателей и в событиях записи самого объекта – модель (config.FlowModel) по фрагментам
// кода, кеш ответа на диске коммита на вход и промпт; нет ключа или модель не ответила – без фраз (заметка). schema –
// граф документа: синонимы его реквизитов (как на форме).
func (s *Server) attrHow(repo *source.Repo, st viz.D, schema any) (viz.D, string) {
	names := py.NewDict[string, string]()
	if viz.Truthy(schema) {
		for _, n := range viz.Items(viz.Get(schema, "nodes")) {
			id := viz.PyStr(mustGet(n, "id"))
			if strings.Contains(id, ".Attribute.") {
				if k := faLast(id, "."); !names.Has(k) {
					names.Set(k, viz.PyStr(vOrStr(viz.Get(n, "title"))))
				}
			}
		}
	}
	system, user, ids := viz.ExplainAttrInput(st, names)
	if ids.Len() == 0 {
		return vd(), ""
	}
	sig := pySig([]any{int64(viz.ExplainAttrVersion), config.FlowModel, config.FlowEffort, system, user}, false, 16)
	raw, err := s.vizCached(repo, "_viz/attr_how_"+sig+".json", func() (any, error) {
		return s.llm().Call(system, user, viz.ExplainAttrSchema, config.FlowModel, config.FlowEffort, "1Yes flow")
	})
	var le *LlmError
	if errors.As(err, &le) {
		return vd(), "как читают – без пояснений: " + le.Msg
	}
	throw(err)
	return viz.ExplainAttrCheck(mustGet(raw, "answer"), ids), ""
}

// ---------- случай → сценарий ----------

// faPlan – plan: случай ленты → как исполнить сценарий: (make, values, assume); ok = false – случай не исполняется
// (общее «На основании» без вида, обработки). values «Скопировать» – значения исходного, «Ввод в поле» – что ввёл
// аналитик (последним: поля условий пользователь выбрал до него); assume – реквизиты основания.
func faPlan(st any, kase string, values []any, assume canon.Obj) (any, []any, canon.Obj, bool) {
	switch {
	case kase == "create":
		return nil, values, assume, true
	case kase == "copy":
		obj := canon.Obj{}
		for _, nv := range values {
			p := faTuple(nv, 2)
			obj = setObj(obj, viz.PyStr(p[0]), viz.ToObj(p[1]))
		}
		return canon.O("copy", canon.O("values", obj)), nil, assume, true
	case kase == "input":
		name := py.Lower(viz.PyStr(mustGet(mustGet(st, "attr"), "name")))
		var other, own []any
		for _, nv := range values {
			p := faTuple(nv, 2)
			if py.Lower(viz.PyStr(p[0])) != name {
				other = append(other, []any{p[0], p[1]})
			}
		}
		for _, nv := range values {
			p := faTuple(nv, 2)
			if py.Lower(viz.PyStr(p[0])) == name {
				own = append(own, []any{p[0], p[1]})
			}
		}
		vals := append(other, own...)
		if len(vals) == 0 {
			vals = nil
		}
		return nil, vals, assume, true
	case strings.HasPrefix(kase, "basis:"):
		if hit := faCaseHit(st, kase); hit != nil {
			_, typ, _ := strings.Cut(kase, ":")
			b := canon.O("type", typ)
			if k := viz.Get(hit, "key"); viz.Truthy(k) {
				b = append(b, canon.KV{K: "key", V: viz.ToObj(mustGet(hit, "key"))})
			}
			return canon.O("basis", b), values, assume, true
		}
	}
	return nil, nil, nil, false
}

// faProcItem – proc_item: пункт меню «Обработкой» случая kase → {object «Обработка.Имя», form, press – процедура
// команды, с которой начинается цепочка, title} | nil: цепочка начинается не командой формы – случай не исполняется.
func faProcItem(st any, kase string) viz.D {
	var hit any
	for _, c := range viz.Items(mustGet(st, "cases")) {
		for _, m := range viz.Items(viz.Get(c, "menu")) {
			if viz.PyEq(mustGet(m, "id"), kase) {
				hit = m
				break
			}
		}
		if hit != nil {
			break
		}
	}
	chain := viz.Items(viz.Get(orD(hit), "chain"))
	if len(chain) == 0 {
		return nil
	}
	m := reFaProc.FullMatch(viz.PyStr(chain[0]))
	if m == nil {
		return nil
	}
	out := vd("object", m.Group(1)+"."+m.Group(2), "form", m.Group(3), "press", m.Group(4), "title", mustGet(hit, "title"))
	if b := viz.Get(hit, "background"); viz.Truthy(b) {
		out.Set("background", b)
	}
	return out
}

// faProcRun – proc_run: обработка на данных примера (её форма открыта в базе мастера, аналитик отмечает строки и жмёт
// команду press, пока она не создаст объект target) → нажатия, созданные объекты, присваивания реквизитов в модулях
// target, запросы формы и модулей обработки. records – записи базы примера ({«Вид.Объект»: [запись]}, «Константы.Имя» –
// константы базы), edits – правки аналитика в таблицах формы. Кеш на диске – на коммит, подпись кода сценария, дату
// сеанса, записи и правки.
func (s *Server) faProcRun(repo *source.Repo, item viz.D, target, sdate string, records, edits any) viz.D {
	runItem := vd()
	for k, v := range item.All() {
		if k != "background" { // пометка шага, на прогон не влияет
			runItem.Set(k, v)
		}
	}
	var recs any
	if viz.Truthy(records) {
		recs = records
	}
	parts := []any{viz.ToObj(runItem), target, sdate, int64(faProcPresses), int64(faProcV), recs}
	if viz.Truthy(edits) {
		parts = append(parts, edits)
	}
	sig := pySig(parts, true, 10)
	raw, err := s.vizCached(repo, "_viz/proc_"+scenarioSig()+"_"+sig+".json", func() (any, error) {
		var out viz.D
		if e := base.CatchAny(func() { out = faProcRunNow(repo, item, target, sdate, records, edits) }); e != nil {
			return nil, e
		}
		return viz.ToObj(out), nil
	})
	throw(err)
	return faD(viz.FromJSON(raw))
}

// faProcRunNow – _proc_run: прогон обработки (forms.LogicRun) и выборка того, что нужно ленте.
func faProcRunNow(repo *source.Repo, item viz.D, target, sdate string, records, edits any) viz.D {
	// «Константы.Имя» среди записей примера – константы базы; остальное – наборы записей
	consts, sets := canon.Obj{}, canon.Obj{}
	if viz.Truthy(records) {
		for k, v := range faD(records).All() {
			if low := py.Lower(k); strings.HasPrefix(low, "константы.") || strings.HasPrefix(low, "constants.") {
				consts = setObj(consts, k, viz.ToObj(v))
			} else {
				sets = setObj(sets, k, viz.ToObj(v))
			}
		}
	}
	steps := vd("press", mustGet(item, "press"), "times", int64(faProcPresses), "tick", true, "until", target)
	if viz.Truthy(edits) {
		steps.Set("edits", edits)
	}
	f := vd("base", mustGet(item, "object"), "form", mustGet(item, "form"), "sample", true, "session_date", sdate,
		"steps", steps)
	if len(consts) > 0 {
		f.Set("data", consts)
	}
	if len(sets) > 0 {
		f.Set("sample_records", sets)
	}
	ff, _ := forms.FromJSON(viz.ToObj(f)).(forms.D)
	var j, r forms.D
	if e := base.CatchAny(func() { _, j, r = forms.LogicRun(repo.Name, ff, nil) }); e != nil {
		// форма обработки не исполнилась: случай – по коду, причина в заметке
		t, msg := errText(e)
		return vd("error", t+": "+py.Slice(msg, 0, 300))
	}
	jv := func(k string) any { return viz.FromJSON(forms.Canon(forms.Get(j, k))) }
	rv := func(k string) any { return viz.FromJSON(forms.Canon(forms.Get(r, k))) }
	procs, mods, cols := viz.Items(jv("procs")), viz.Items(jv("modules")), orD(jv("calls"))
	pcol, parent := viz.Items(viz.Get(cols, "proc")), viz.Items(viz.Get(cols, "parent"))
	texts := viz.Items(jv("texts"))
	where := func(call int64) (any, any) {
		pi, _ := faInt(faAt(pcol, call))
		p := viz.Items(faAt(procs, pi))
		var m []any
		if i, ok := faInt(faAt(p, 0)); ok {
			m = viz.Items(faAt(mods, i))
		} else {
			m = []any{faAt(p, 0), ""}
		}
		return faAt(m, 0), faAt(p, 1)
	}
	chain := func(call any) []any {
		out := []any{}
		for call != nil && len(out) < 40 {
			c, _ := faInt(call)
			if c < 0 {
				break
			}
			_, proc := where(c)
			out = append(out, proc)
			if c < int64(len(parent)) {
				call = parent[c]
			} else {
				call = nil
			}
		}
		return out
	}
	setsOut, queries := []any{}, []any{}
	own := py.Lower(viz.PyStr(mustGet(item, "object"))) + "."
	for _, e := range viz.Items(jv("events")) {
		ev := viz.Items(e)
		e0, ok := faInt(faAt(ev, 0))
		if !ok || e0 < 0 || e0 >= int64(len(pcol)) {
			continue
		}
		d, isD := faAt(ev, 5).(viz.D)
		if !isD {
			d = vd()
		}
		kind := faAt(ev, 2)
		if viz.PyEq(kind, "attr") && viz.PyEq(viz.Get(d, "of"), "объект") {
			mod, proc := where(e0)
			if strings.HasPrefix(py.Lower(viz.PyStr(mod)), py.Lower(target)+".") {
				setsOut = append(setsOut, vd("call", faAt(ev, 0), "module", mod, "proc", proc, "line", faAt(ev, 3),
					"name", vOrStr(viz.Get(d, "name")), "value", viz.Get(d, "v"), "chain", chain(faAt(ev, 0))))
			}
		} else if ti, ok := faInt(viz.Get(d, "text")); viz.PyEq(kind, "query") && ok && ti < int64(len(texts)) {
			mod, proc := where(e0)
			if low := py.Lower(viz.PyStr(mod)); strings.HasPrefix(low, own) || strings.HasPrefix(low, "модуль формы") {
				queries = append(queries, vd("call", faAt(ev, 0), "module", mod, "proc", proc, "line", faAt(ev, 3),
					"text", faAt(texts, ti), "tables", vOrList(viz.Get(d, "tables"))))
			}
		}
	}
	// журнал нажатий – только путь к объекту target: присваивания его реквизитам, ЗаполнитьЗначенияСвойств в его модуле
	// объекта и структуры, из которых он копировал
	tmod := py.Lower(target) + ".модульобъекта."
	_, tn := faCut2(target)
	tname := py.Lower(tn)
	pressed := viz.Items(rv("pressed"))
	for _, p := range pressed {
		fills := viz.Items(viz.Get(p, "fills"))
		mine := []any{}
		for _, x := range fills {
			if viz.PyEq(mustGet(x, "dst"), "obj") && strings.HasPrefix(py.Lower(viz.PyStr(mustGet(x, "at"))), tmod) {
				mine = append(mine, x)
			}
		}
		into := map[string]bool{}
		for _, x := range mine {
			if u := viz.Get(x, "src_uid"); u != nil {
				into[keyOf(u)] = true
			}
		}
		ps, ins := []any{}, []any{}
		for _, x := range viz.Items(viz.Get(p, "sets")) {
			if py.Lower(viz.PyStr(vOrStr(viz.Get(x, "type")))) == tname {
				ps = append(ps, x)
			}
		}
		for _, x := range viz.Items(viz.Get(p, "inserts")) {
			if into[keyOf(mustGet(x, "uid"))] {
				ins = append(ins, x)
			}
		}
		fl := append([]any{}, mine...)
		for _, x := range fills {
			if u := viz.Get(x, "dst_uid"); u != nil && into[keyOf(u)] {
				fl = append(fl, x)
			}
		}
		pd := faD(p)
		pd.Set("sets", ps)
		pd.Set("inserts", ins)
		pd.Set("fills", fl)
	}
	return vd("pressed", pressed, "created", viz.Items(rv("created")), "sets", setsOut, "queries", queries,
		"notes", append([]any{}, viz.Items(rv("sample_notes"))...))
}

// ---------- код и форма обработки ----------

// faCode – _proc_code: место {module, proc, line, code}, строки модуля, текст оператора без «;» и комментариев.
type faCode struct {
	place viz.D
	lines []string
	text  string
}

// faProcCode – _proc_code: оператор в месте журнала нажатий: at – «Процедура» модуля формы обработки item,
// «Вид.Имя.МодульОбъекта.Процедура» (модуль менеджера – так же) или «Модуль.Процедура» общего модуля, line – первая
// строка оператора; ok = false – модуль не прочитан.
func faProcCode(repo *source.Repo, item viz.D, at, line any) (faCode, bool) {
	atS := viz.PyStr(vOrStr(at))
	var texts []source.Module
	var module string
	var proc any
	if faTry(func() {
		if m := reFaAtMod.FullMatch(atS); m != nil {
			t, name, mod := m.Group(1), m.Group(2), m.Group(3)
			proc = m.Group(4)
			kind := "manager"
			if mod == "МодульОбъекта" {
				kind = "object"
			}
			ts, err := repo.ModuleTexts(kind, faRu(t), name)
			throw(err)
			texts, module = ts, t+"."+name+"."+mod
			return
		}
		if c := reFaAtComm.FullMatch(atS); c != nil {
			ts, err := repo.ModuleTexts("common", "", c.Group(1))
			throw(err)
			if len(ts) > 0 { // общий модуль: «Модуль.Процедура»
				texts, module, proc = ts, c.Group(1), c.Group(2)
				return
			}
		}
		t, name := faCut2(viz.PyStr(mustGet(item, "object")))
		ts, err := repo.FormModules(faRu(t), name, viz.PyStr(mustGet(item, "form")))
		throw(err)
		texts = ts
		module, proc = viz.PyStr(mustGet(item, "object"))+".Форма."+viz.PyStr(mustGet(item, "form")), at
	}) {
		return faCode{}, false
	}
	text := ""
	if len(texts) > 0 {
		text = texts[0].Text
	}
	lines := strings.Split(strings.TrimLeft(text, faBOM), "\n")
	n, ok := faInt(line)
	if !ok || n <= 0 || n > int64(len(lines)) {
		return faCode{}, false
	}
	// до «;» вне строки (НСтр("ru = '...';|en = '...'") – «;» внутри строки), без комментариев
	var parts []string
	inStr, done := false, false
	for i := n; i <= int64(len(lines)) && !done; i++ {
		text := lines[i-1]
		var cur strings.Builder
		for j := 0; j < len(text); j++ {
			ch := text[j]
			if ch == '"' {
				inStr = !inStr
			} else if !inStr && strings.HasPrefix(text[j:], "//") {
				break
			} else if !inStr && ch == ';' {
				done = true
				break
			}
			cur.WriteByte(ch)
		}
		parts = append(parts, py.Strip(cur.String()))
	}
	var said []string
	for _, x := range parts {
		if x != "" {
			said = append(said, x)
		}
	}
	return faCode{vd("module", module, "proc", proc, "line", line, "code", py.Strip(lines[n-1])), lines,
		strings.Join(said, " ")}, true
}

// faFormRoot – ET.fromstring(Form.xml формы обработки) | nil: форма не прочитана.
func faFormRoot(repo *source.Repo, item viz.D, form string) *etree.Element {
	var root *etree.Element
	if faTry(func() {
		t, name := faCut2(viz.PyStr(mustGet(item, "object")))
		xml, _, ok, err := repo.FormXML(faRu(t), name, form)
		throw(err)
		if ok && xml != "" {
			r, err := etree.FromText(xml)
			if err != nil {
				py.Throw("ParseError", err.Error())
			}
			root = r
		}
	}) {
		return nil
	}
	return root
}

// faChild – next((c for c in el if c.tag.endswith(suffix)), None).
func faChild(el *etree.Element, suffix string) *etree.Element {
	if el == nil {
		return nil
	}
	for _, c := range el.Children {
		if strings.HasSuffix(c.Tag, suffix) {
			return c
		}
	}
	return nil
}

// faDesc – next((x for x in el.iter() if x.tag.endswith(suffix)), None).
func faDesc(el *etree.Element, suffix string) *etree.Element {
	if el == nil {
		return nil
	}
	for x := range el.Iter("") {
		if strings.HasSuffix(x.Tag, suffix) {
			return x
		}
	}
	return nil
}

func faParents(root *etree.Element) map[*etree.Element]*etree.Element {
	out := map[*etree.Element]*etree.Element{}
	for p := range root.Iter("") {
		for _, c := range p.Children {
			out[c] = p
		}
	}
	return out
}

// faRuText – текст первого v8:content элемента ("" – нет или пусто).
func faRuText(el *etree.Element) string {
	if x := faDesc(el, "}content"); x != nil && x.Text != "" {
		return py.Strip(x.Text)
	}
	return ""
}

// faFormTitles – _form_titles: подписи элементов формы обработки по пути к данным: {путь в нижнем регистре: заголовок}.
func faFormTitles(repo *source.Repo, item viz.D) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	root := faFormRoot(repo, item, viz.PyStr(mustGet(item, "form")))
	if root == nil {
		return out
	}
	for el := range root.Iter("") {
		dp, title := faChild(el, "}DataPath"), faChild(el, "}Title")
		if dp == nil || title == nil || py.Strip(dp.Text) == "" {
			continue
		}
		if ru := faRuText(title); ru != "" {
			out.SetDefault(py.Lower(py.Strip(dp.Text)), ru)
		}
	}
	return out
}

// faFormPageTitle – _form_page_title: заголовок страницы (группы) формы обработки, на которой таблица с путём к данным
// path, – как её видит пользователь; "" – нет.
func faFormPageTitle(repo *source.Repo, item viz.D, path string) string {
	root := faFormRoot(repo, item, viz.PyStr(mustGet(item, "form")))
	if root == nil {
		return ""
	}
	parent := faParents(root)
	var tbl *etree.Element
	for el := range root.Iter("") {
		if !strings.HasSuffix(el.Tag, "}Table") {
			continue
		}
		for _, c := range el.Children {
			if strings.HasSuffix(c.Tag, "}DataPath") && py.Lower(py.Strip(c.Text)) == py.Lower(path) {
				tbl = el
				break
			}
		}
		if tbl != nil {
			break
		}
	}
	var el *etree.Element
	if tbl != nil {
		el = parent[tbl]
	}
	for el != nil {
		if strings.HasSuffix(el.Tag, "}Page") || strings.HasSuffix(el.Tag, "}UsualGroup") {
			if ru := faRuText(faChild(el, "}Title")); ru != "" {
				return ru
			}
		}
		el = parent[el]
	}
	return ""
}

// faSetting – _setting: флаг-параметр запроса обработки → настройка, как её видит пользователь: в процедуре at модуля
// формы обработки `Запрос.УстановитьПараметр("Параметр", Переменная)`, переменная – `Реквизит.Ключ = "Значение"` (или
// сам `Реквизит.Ключ`); ключ – путь данных поля одной из форм обработки → {title, value, form, choices} | nil.
func faSetting(repo *source.Repo, item viz.D, at any, param string) viz.D {
	t, name := faCut2(viz.PyStr(mustGet(item, "object")))
	atS := viz.PyStr(vOrStr(at))
	if !viz.Truthy(at) || strings.Contains(atS, ".") {
		return nil
	}
	var texts []source.Module
	if faTry(func() {
		ts, err := repo.FormModules(faRu(t), name, viz.PyStr(mustGet(item, "form")))
		throw(err)
		texts = ts
	}) {
		return nil
	}
	text := ""
	if len(texts) > 0 {
		text = texts[0].Text
	}
	body := ""
	if m := pyre.Cached(`(?is)(?:Процедура|Функция)\s+`+pyre.Escape(atS)+`\s*\((.*?)(?:КонецПроцедуры|КонецФункции)`, 0).
		Search(text); m != nil {
		body = m.Group(1)
	}
	m := pyre.Cached(`(?i)\.УстановитьПараметр\(\s*"`+pyre.Escape(param)+`"\s*,\s*([\wЁё.]+)\s*\)`, 0).Search(body)
	if m == nil {
		return nil
	}
	expr := m.Group(1)
	if !strings.Contains(expr, ".") {
		got := pyre.Cached(`(?im)^\s*`+pyre.Escape(expr)+`\s*=\s*([^;]+);`, 0).FindIter(body)
		if len(got) == 0 {
			return nil
		}
		expr = py.Strip(got[len(got)-1].Group(1))
	}
	m = reFaKeyVal.FullMatch(expr)
	if m == nil {
		return nil
	}
	key := m.Group(2)
	val, hasVal := m.GroupOK(3)
	var md *meta.Meta
	faTry(func() {
		k := "Report"
		if t == "Обработка" {
			k = "DataProcessor"
		}
		md = dcs.MetaReader(repo).Of(k, name)
	})
	if md == nil {
		return nil
	}
	for _, form := range md.Forms {
		root := faFormRoot(repo, item, form)
		if root == nil {
			continue
		}
		parent := faParents(root)
		var field *etree.Element
		for el := range root.Iter("") {
			for _, c := range el.Children {
				if strings.HasSuffix(c.Tag, "}DataPath") && py.Lower(faLast(py.Strip(c.Text), ".")) == py.Lower(key) {
					field = el
					break
				}
			}
			if field != nil {
				break
			}
		}
		if field == nil {
			continue
		}
		title := ""
		for el := field; el != nil && title == ""; el = parent[el] {
			title = faRuText(faChild(el, "}Title"))
		}
		shown, choices := "", []any{}
		for v := range field.Iter("") {
			// список выбора поля: значение и его представление
			if !strings.HasSuffix(v.Tag, "}Value") || py.Strip(v.Text) == "" {
				continue
			}
			pres := ""
			if p := parent[v]; p != nil {
				pres = faRuText(faChild(p, "}Presentation"))
			}
			if pres != "" {
				choices = append(choices, pres)
				if hasVal && py.Strip(v.Text) == val {
					shown = pres
				}
			}
		}
		ftitle := faRuText(faChild(root, "}Title"))
		if ftitle == "" {
			ftitle = source.Humanize(form)
		}
		if title == "" {
			title = source.Humanize(key)
		}
		var value any
		if shown != "" {
			value = shown
		} else if hasVal && val != "" {
			value = source.Humanize(val)
		}
		return vd("title", title, "value", value, "form", ftitle, "choices", choices)
	}
	return nil
}

// faProcForks – _proc_forks: строки «Логики» шага (flowLines) → (развилки шага, строки): развилка – развилкой ленты
// (условие, result, yes / no – ходы ветки; развилка в ветке – своя развилка с parent); at – порядок исполнения.
func faProcForks(lines []any, sid string) ([]any, []any) {
	forks := []any{}
	eff := func(x any, at int) viz.D {
		d := vd("kind", "line", "text", mustGet(x, "text"), "at", int64(at))
		if v := viz.Get(x, "note"); viz.Truthy(v) {
			d.Set("note", v)
		}
		if v := viz.Get(x, "from"); viz.Truthy(v) {
			d.Set("from", []any{v})
		}
		if v := viz.Get(x, "code"); viz.Truthy(v) {
			d.Set("how", v)
			d.Set("howCode", true)
		}
		if v := viz.Get(x, "objs"); viz.Truthy(v) {
			d.Set("objs", v)
		}
		return d
	}
	var conv func(x, parent any, at int) viz.D
	conv = func(x, parent any, at int) viz.D {
		fid := sid + "#fork." + itoa(len(forks))
		res := viz.Get(x, "result")
		if !viz.Truthy(res) {
			res = "?"
		}
		f := vd("id", fid, "text", mustGet(x, "text"), "result", res, "one", true, "at", int64(at))
		if viz.Truthy(parent) {
			f.Set("parent", parent)
		}
		// пояснение под условием – note: fact у развилки ленты – утверждение вместо условия
		if fact, note := viz.Get(x, "fact"), viz.Get(x, "note"); viz.Truthy(fact) || viz.Truthy(note) {
			if viz.Truthy(fact) {
				f.Set("note", fact)
			} else {
				f.Set("note", note)
			}
		}
		if v := viz.Get(x, "objs"); viz.Truthy(v) {
			f.Set("objs", v)
		}
		forks = append(forks, f)
		for _, b := range []string{"yes", "no"} {
			effects := []any{}
			bl := viz.Items(viz.Get(x, b))
			for k, y := range bl {
				if viz.PyEq(viz.Get(y, "kind"), "fork") {
					conv(y, vd("fork", fid, "branch", b), k)
				} else {
					effects = append(effects, eff(y, k))
				}
			}
			f.Set(b, vd("effects", effects, "code", []any{}, "empty", len(bl) == 0))
		}
		return f
	}
	out := []any{}
	for i, x := range lines {
		if viz.PyEq(viz.Get(x, "kind"), "fork") {
			conv(x, nil, i)
		} else {
			out = append(out, with(x, "at", int64(i)))
		}
	}
	return forks, out
}

// faAggWords – _agg_words: вложенный тот же агрегат – один («минимум (минимум (X))» – «минимум (X)»); у дат минимум и
// максимум – «самая ранняя» и «самая поздняя».
func faAggWords(text string, dates bool) string {
	if text == "" {
		return text
	}
	for {
		prev := text
		text = reFaAggNest.Sub(`\1 (\2)`, text, 0)
		if text == prev {
			break
		}
	}
	if dates {
		text = reFaAggMin.Sub(`самая ранняя \1`, text, 0)
		text = reFaAggMax.Sub(`самая поздняя \1`, text, 0)
	}
	return text
}

// faCount – _count: число со словом в нужной форме: 1 строка, 2 строки, 5 строк; 1 документ, 2 документа.
func faCount(n int64, word string) string {
	ws := map[string][3]string{"строка": {"строка", "строки", "строк"},
		"документ": {"документ", "документа", "документов"}}[word]
	m10, m100 := pyMod(n, 10), pyMod(n, 100)
	k := 2
	if m10 == 1 && m100 != 11 {
		k = 0
	} else if 2 <= m10 && m10 <= 4 && !(12 <= m100 && m100 <= 14) {
		k = 1
	}
	return strconv.FormatInt(n, 10) + " " + ws[k]
}

// ---------- шаги «Обработкой» ----------

// faProcSteps – proc_steps: шаги ленты «Откуда значение» случая «Обработкой» по прогону faProcRun → (шаги, значение,
// заметки). От реквизита созданного объекта – к колонке таблицы формы обработки: присваивание реквизита в «Обработке
// заполнения» объекта читает колонку строки, её дала колонка, которую обработка переименовала, а та – колонка таблицы
// формы, в которую строки положил запрос нажатия; колонка запроса – до поля таблицы конфигурации (querylin). Не прошли
// путь – шаги без колонки (неизвестно лучше неверного). steps = nil – шагов нет.
func faProcSteps(repo *source.Repo, schema, st any, item, run viz.D) ([]any, any, []any) {
	root := viz.PyStr(mustGet(schema, "root"))
	kind, oname := faCut2(root)
	target := viz.RuOf(kind) + "." + oname
	attr := mustGet(st, "attr")
	name := viz.PyStr(mustGet(attr, "name"))
	low, title := py.Lower(name), viz.PyStr(mustGet(attr, "title"))
	notes := []any{}
	if e := viz.Get(run, "error"); viz.Truthy(e) {
		return nil, nil, []any{"обработка не исполнилась: " + viz.PyStr(e)}
	}
	itemTitle := viz.PyStr(mustGet(item, "title"))
	var created []any
	for _, c := range viz.Items(viz.Get(run, "created")) {
		if py.Lower(viz.PyStr(mustGet(c, "type"))) == py.Lower(target) {
			created = append(created, c)
		}
	}
	if len(created) == 0 {
		return nil, nil, []any{"обработка «" + itemTitle + "» на этих данных не создала «" +
			faTitleOr(viz.Get(schema, "title"), oname) + "»"}
	}
	values := make([]any, 0, len(created))
	for _, c := range created {
		var v any
		for k, x := range faD(mustGet(c, "values")).All() {
			if py.Lower(k) == low {
				v = x
				break
			}
		}
		values = append(values, v)
	}
	pressed := viz.Items(viz.Get(run, "pressed"))
	var p2 any
	for _, p := range pressed {
		if intVal(mustGet(p, "created")) > intVal(mustGet(p, "created_before")) {
			p2 = p
			break
		}
	}
	p2d := orD(p2)
	var last any
	if p2 != nil {
		for _, sx := range viz.Items(viz.Get(run, "sets")) {
			if py.Lower(viz.PyStr(mustGet(sx, "name"))) != low {
				continue
			}
			c := intVal(mustGet(sx, "call"))
			if !(intVal(mustGet(p2, "call")) <= c && c < intVal(mustGet(p2, "call_end"))) {
				continue
			}
			for _, x := range viz.Items(mustGet(sx, "chain")) {
				if l := py.Lower(viz.PyStr(x)); l == "обработказаполнения" || l == "fillingprocessing" {
					last = sx
					break
				}
			}
		}
	}
	code := "" // None – "": пустая строка у Python тоже ложь
	var place viz.D
	if last != nil {
		mod := viz.PyStr(mustGet(last, "module"))
		var lines []string
		if faTry(func() {
			texts, err := repo.ModuleTexts("object", kind, oname)
			throw(err)
			if len(texts) > 0 {
				lines = strings.Split(strings.TrimLeft(texts[0].Text, faBOM), "\n")
			}
		}) { // модуль не прочитан: без кода
			lines = nil
		}
		if ln := intVal(mustGet(last, "line")); 0 < ln && ln <= int64(len(lines)) {
			code = py.Strip(lines[ln-1])
		}
		pm := mod
		if strings.Count(mod, ".") != 2 {
			pm = target + ".МодульОбъекта"
		}
		place = vd("module", pm, "proc", mustGet(last, "proc"), "line", mustGet(last, "line"), "code", code)
	}
	// колонка строки, которую читает присваивание, – и та, что обработка переименовала в неё
	reads := map[string]bool{}
	if code != "" {
		rhs := code
		if i := strings.Index(code, "="); i >= 0 {
			rhs = code[i+1:]
		}
		for _, m := range reFaReads.FindIter(rhs) {
			reads[py.Lower(m.Group(1))] = true
		}
	}
	var renames []any
	ridx := map[string]int{}
	for _, r := range viz.Items(viz.Get(p2d, "renames")) {
		k := keyOf([]any{mustGet(r, "from"), mustGet(r, "to"), mustGet(r, "at"), mustGet(r, "line")})
		if i, ok := ridx[k]; ok {
			renames[i] = r
		} else {
			ridx[k] = len(renames)
			renames = append(renames, r)
		}
	}
	var ren any
	for _, r := range renames {
		if reads[py.Lower(viz.PyStr(mustGet(r, "to")))] {
			ren = r
			break
		}
	}
	if ren == nil {
		for _, r := range renames {
			if py.Lower(viz.PyStr(mustGet(r, "to"))) == low {
				ren = r
				break
			}
		}
	}
	col0 := ""
	if ren != nil {
		col0 = viz.PyStr(mustGet(ren, "from"))
	}
	ftitles := faFormTitles(repo, item)
	obj := viz.PyStr(mustGet(item, "object"))
	formMod := obj + ".Форма." + viz.PyStr(mustGet(item, "form")) // место шагов обработки – её форма
	metaOf := dcs.MetaReader(repo)
	var pmeta *meta.Meta
	faTry(func() { // метаданные обработки не прочитаны: подписи формы и имена словами
		k := "Report"
		if strings.HasPrefix(obj, "Обработка.") {
			k = "DataProcessor"
		}
		_, n := faCut2(obj)
		pmeta = metaOf.Of(k, n)
	})
	// colName – подпись колонки таблицы формы: заголовок элемента, синоним колонки табличной части, имя словами
	colName := func(path, c string) string {
		got := ""
		if path != "" {
			got, _ = ftitles.Get(py.Lower(path + "." + c))
		} else {
			suf := py.Lower("." + c)
			for k, t := range ftitles.All() {
				if strings.HasSuffix(k, suf) {
					got = t
					break
				}
			}
		}
		if got != "" {
			return got
		}
		if pmeta != nil && pmeta.TS != nil {
			for n, ts := range pmeta.TS.All() {
				if path != "" && py.Lower(n) != py.Lower(faLast(path, ".")) || ts == nil || ts.Cols == nil {
					continue
				}
				for cn, x := range ts.Cols.All() {
					if py.Lower(cn) == py.Lower(c) && x != nil && x.Synonym != "" {
						return x.Synonym
					}
				}
			}
		}
		return source.Humanize(c)
	}
	// shownV – значение из журнала нажатий – как на карточке: строка без кавычек, неизвестное словом
	shownV := func(v any) any {
		if faUnknown(v) {
			return "неизвестно"
		}
		if s, ok := v.(string); ok && strings.HasPrefix(s, "«") && strings.HasSuffix(s, "»") && len(s) >= len("«»") {
			return s[len("«") : len(s)-len("»")]
		}
		return v
	}
	// sourceOf – откуда выражение берёт значение: колонка строки – ("col", имя), поле формы обработки – ("field",
	// заголовок); иначе "".
	sourceOf := func(expr string) (string, string) {
		m := reFaPath2.FullMatch(py.Strip(expr))
		if m == nil {
			return "", ""
		}
		if t, ok := ftitles.Get(py.Lower(m.Group(0))); ok {
			return "field", t
		}
		return "col", m.Group(2)
	}
	// путь реквизита в нажатии, которое создало документы: присваивание обработкой реквизиту созданного документа и
	// данные заполнения – структура, которую «Обработка заполнения» копирует в объект (ЗаполнитьЗначенияСвойств)
	tmod := py.Lower(target + ".МодульОбъекта.")
	var direct, vias []any
	for _, x := range viz.Items(viz.Get(p2d, "sets")) {
		if py.Lower(viz.PyStr(mustGet(x, "name"))) == low {
			direct = append(direct, x)
		}
	}
	for _, x := range viz.Items(viz.Get(p2d, "fills")) {
		if viz.PyEq(mustGet(x, "dst"), "obj") && strings.HasPrefix(py.Lower(viz.PyStr(mustGet(x, "at"))), tmod) &&
			faIn(mustGet(x, "names"), low) {
			vias = append(vias, x)
		}
	}
	var via any
	if len(vias) > 0 {
		via = vias[0]
	}
	// putIn – что обработка положила в данные заполнения под ключ реквизита: Вставить / поле – ("ins", запись),
	// строка таблицы – ("row", запись ЗаполнитьЗначенияСвойств)
	putIn := func(v any) (string, any) {
		su := viz.Get(v, "src_uid")
		if su == nil {
			return "", nil
		}
		ins := viz.Items(viz.Get(p2, "inserts"))
		for i := len(ins) - 1; i >= 0; i-- {
			x := ins[i]
			if viz.PyEq(mustGet(x, "uid"), mustGet(v, "src_uid")) && py.Lower(viz.PyStr(mustGet(x, "key"))) == low &&
				intVal(mustGet(x, "call")) <= intVal(mustGet(v, "call")) {
				return "ins", x
			}
		}
		fl := viz.Items(viz.Get(p2, "fills"))
		for i := len(fl) - 1; i >= 0; i-- {
			x := fl[i]
			if viz.PyEq(viz.Get(x, "dst_uid"), mustGet(v, "src_uid")) && viz.PyEq(mustGet(x, "src"), "p:vtrow") &&
				faIn(mustGet(x, "names"), low) {
				return "row", x
			}
		}
		return "", nil
	}
	dataKind, dataRec := "", any(nil)
	if via != nil {
		dataKind, dataRec = putIn(via)
	}
	var dataAt, setAt viz.D
	dataExpr, setExpr := "", ""
	var setLines []string
	if dataKind != "" {
		if got, ok := faProcCode(repo, item, mustGet(dataRec, "at"), mustGet(dataRec, "line")); ok {
			dataAt = got.place
			if dataKind == "ins" {
				m := reFaIns.Search(got.text)
				if m == nil {
					m = reFaEqTail.Search(got.text)
				}
				if m != nil {
					dataExpr = py.Strip(m.Group(1))
				}
			}
		}
	}
	if len(direct) > 0 {
		if got, ok := faProcCode(repo, item, mustGet(direct[0], "at"), mustGet(direct[0], "line")); ok &&
			strings.Contains(got.text, "=") {
			_, after, _ := strings.Cut(got.text, "=")
			setAt, setLines, setExpr = got.place, got.lines, py.Strip(after)
		}
	}
	var srcKind, srcVal string
	switch {
	case dataKind == "ins":
		srcKind, srcVal = sourceOf(dataExpr)
	case dataKind != "":
		srcKind, srcVal = "col", name
	default:
		srcKind, srcVal = sourceOf(setExpr)
	}
	if col0 == "" && srcKind == "col" {
		col0 = srcVal
	}
	var p1, tab any
	if col0 != "" {
		lc := py.Lower(col0)
		for _, p := range pressed {
			for _, t := range viz.Items(viz.Get(p, "tables")) {
				if !viz.Truthy(mustGet(t, "rows")) {
					continue
				}
				hit := false
				for c, v := range faD(mustGet(t, "cols")).All() {
					if py.Lower(c) != lc {
						continue
					}
					for _, x := range viz.Items(v) {
						if !faOneOf(x, "", "пустая дата", "?") {
							hit = true
							break
						}
					}
					if hit {
						break
					}
				}
				if hit {
					tab = t
					break
				}
			}
			if tab != nil {
				p1 = p
				break
			}
		}
	}
	tabPath, colTitle := "", source.Humanize(col0)
	if tab != nil {
		tabPath = viz.PyStr(mustGet(tab, "path"))
		colTitle = colName(tabPath, col0)
	}
	steps := []any{}
	pressTitle := source.Humanize(viz.PyStr(mustGet(item, "press")))
	titles := dcsfield.NewTitles(metaOf)
	// о каких объектах строка «Логики» – значками узлов: обработка, документ, его реквизит; hint – что за объект
	pkind, pname := faCut2(obj)
	docT := faTitleOr(faNodeTitle(schema, root), source.Humanize(oname))
	pid := "DataProcessor"
	if pkind == "Отчет" {
		pid = "Report"
	}
	oProc := vd("id", pid+"."+pname, "kind", "processor", "title", mustGet(item, "title"),
		"hint", "Обработка «"+itemTitle+"»: по кнопке «"+pressTitle+"» создаёт документы «"+docT+"»")
	oDoc := vd("id", root, "kind", "document", "title", docT,
		"hint", "Документ «"+docT+"» – его создаёт обработка «"+itemTitle+"»")
	var aid any
	want := py.Lower(root + ".Attribute." + name)
	for _, x := range viz.Items(mustGet(schema, "nodes")) {
		if py.Lower(viz.PyStr(mustGet(x, "id"))) == want {
			aid = mustGet(x, "id")
			break
		}
	}
	if !viz.Truthy(aid) {
		aid = root + ".Attribute." + name
	}
	oAttr := vd("id", aid, "kind", "attribute", "title", title, "hint", "Реквизит «"+title+"» документа «"+docT+"»")
	// Свернуть, по которому строки делятся на документы: в той же процедуре до места, где обработка ставит реквизит,
	// один раз за нажатие и строк не меньше, чем документов
	var anchor any
	switch {
	case ren != nil:
		anchor = ren
	case dataRec != nil:
		anchor = dataRec
	case len(direct) > 0:
		anchor = direct[0]
	}
	gs := viz.Items(viz.Get(p2d, "groups"))
	cnt := map[string]int{}
	for _, g := range gs {
		cnt[keyOf([]any{mustGet(g, "at"), mustGet(g, "line")})]++
	}
	var grp any
	for i := len(gs) - 1; i >= 0; i-- {
		g := gs[i]
		if anchor != nil && viz.PyEq(mustGet(g, "at"), mustGet(anchor, "at")) &&
			intVal(mustGet(g, "line")) < intVal(mustGet(anchor, "line")) &&
			cnt[keyOf([]any{mustGet(g, "at"), mustGet(g, "line")})] == 1 &&
			intVal(mustGet(g, "rows")) >= int64(len(created)) {
			grp = g
			break
		}
	}
	empty := []string{"", "пустая дата", "пустая ссылка", "?", "Неопределено"}
	// дерево формы (предпросмотр): строки верхнего уровня – свои, подчинённые – их состав; шаг – по верхним
	var top []int
	hasTop := false
	if tab != nil && viz.Truthy(viz.Get(tab, "levels")) {
		hasTop, top = true, []int{}
		for i, lv := range viz.Items(viz.Get(tab, "levels")) {
			if viz.PyEq(lv, int64(0)) {
				top = append(top, i)
			}
		}
	}
	if p1 != nil && tab != nil {
		cols := faD(mustGet(tab, "cols"))
		colOf := func(c string) ([]any, bool) {
			for k, v := range cols.All() {
				if py.Lower(k) == py.Lower(c) {
					return viz.Items(v), true
				}
			}
			return nil, false
		}
		cv, _ := colOf(col0)
		colvals := append([]any{}, cv...)
		if hasTop {
			sel := []any{}
			for _, i := range top {
				if i < len(colvals) {
					sel = append(sel, colvals[i])
				}
			}
			colvals = sel
		}
		// правки аналитика перед следующим нажатием: строка верхнего уровня – новое значение
		p1n := intVal(mustGet(p1, "n"))
		var nxt any
		for _, p := range pressed {
			if viz.PyEq(mustGet(p, "n"), p1n+1) {
				nxt = p
				break
			}
		}
		var mine []any
		for _, x := range viz.Items(viz.Get(orD(nxt), "edited")) {
			if py.Lower(viz.PyStr(mustGet(x, "path"))) == py.Lower(tabPath+"."+col0) {
				mine = append(mine, x)
			}
		}
		var edited []any
		for _, x := range mine {
			r, ok := faInt(viz.Get(x, "row"))
			if !viz.Truthy(viz.Get(x, "why")) && ok && 0 <= r && r < int64(len(colvals)) {
				colvals[r] = viz.PyStr(mustGet(x, "value"))
				edited = append(edited, r)
			}
		}
		dates := true
		for _, x := range colvals {
			if viz.Truthy(x) && reFaDate.FullMatch(viz.PyStr(x)) == nil {
				dates = false
				break
			}
		}
		lines := []any{}
		srcTitle, srcGen := "", ""
		where := []any{}
		// колонке таблицы формы код присвоил колонку другой таблицы – «Логика» по пути той колонки до таблицы базы,
		// место – само присваивание
		var cell any
		for _, x := range viz.Items(viz.Get(p1, "cols")) {
			if py.Lower(viz.PyStr(mustGet(x, "table"))) == py.Lower(tabPath) &&
				py.Lower(viz.PyStr(mustGet(x, "col"))) == py.Lower(col0) {
				cell = x
				break
			}
		}
		if cell != nil {
			lines = flowLines(cell, colTitle, titles, oProc, func(par string, node any) viz.D {
				return faSetting(repo, item, viz.Get(node, "at"), par)
			})
			if got, ok := faProcCode(repo, item, mustGet(cell, "at"), mustGet(cell, "line")); ok {
				where = []any{with(got.place, "how", "set")}
			}
		} else {
			var qs []any
			c0, c1 := intVal(mustGet(p1, "call")), intVal(mustGet(p1, "call_end"))
			for _, q := range viz.Items(viz.Get(run, "queries")) {
				if c := intVal(mustGet(q, "call")); c0 <= c && c < c1 {
					qs = append(qs, q)
				}
			}
			for i := len(qs) - 1; i >= 0; i-- {
				q := qs[i]
				lin := querylin.New(viz.PyStr(mustGet(q, "text")))
				got := lin.Column(col0, nil)
				if len(got.Exprs) == 0 {
					continue
				}
				var s0 *querylin.Source
				for _, s := range got.Sources {
					if len(s.Fields) > 0 {
						s0 = s
						break
					}
				}
				if s0 != nil {
					srcTitle = titles.Table(s0.Kind, s0.Name)
					srcID := s0.Kind + "." + s0.Name
					gen := flGen[s0.Kind]
					srcGen = strings.Split(gen, " ")[0]
					okind := "catalog"
					if strings.HasSuffix(s0.Kind, "Register") {
						okind = "register"
					} else if s0.Kind == "Document" {
						okind = "document"
					}
					var fromSub any = gen
					if gen != "" {
						fromSub = flSub[s0.Kind]
					}
					lines = append(lines, vd("text", strings.ReplaceAll("Берёт строки из "+gen+" «"+srcTitle+"»", "из  ", "из "),
						"objs", []any{vd("id", srcID, "kind", okind, "title", srcTitle)},
						"note", faCount(intVal(mustGet(tab, "rows")), "строка"), "from", srcID, "from_title", srcTitle,
						"from_kind", s0.Kind, "from_sub", fromSub))
				}
				w, ok := lin.Words(col0, func(t querylin.Table, p []string) string { return titles.Field(t.Kind, t.Name, p) },
					nil)
				if ok {
					w = faAggWords(w, dates)
				}
				if ok && w != "" {
					lines = append(lines, vd("text", "«"+colTitle+"» строки – "+w, "objs", []any{oProc}))
				} else {
					lines = append(lines, vd("text", "«"+colTitle+"» строки –", "code", querylin.Text(got.Exprs[0], nil),
						"objs", []any{oProc}))
				}
				qm := mustGet(q, "module")
				if viz.PyEq(qm, "модуль формы") {
					qm = formMod
				}
				where = []any{vd("module", qm, "proc", mustGet(q, "proc"), "line", mustGet(q, "line"), "how", "query")}
				break
			}
		}
		nRows := intVal(mustGet(tab, "rows"))
		if hasTop {
			nRows = int64(len(top))
		}
		// одинаковые – один раз; не все строки прочитаны – «и ещё» по числу строк
		uniq := faUniq(colvals)
		shown := uniq[:min(3, len(uniq))]
		more := int64(len(uniq) - len(shown))
		if int64(len(colvals)) < nRows {
			more = nRows - int64(len(colvals)) + int64(len(uniq)-len(shown))
		}
		// все значения – таблицей в панели шага: колонки, по которым обработка делит строки на документы (не пустые,
		// до двух), и сама колонка
		var keys []string
		for _, c := range viz.Items(viz.Get(orD(grp), "by")) {
			cs := viz.PyStr(c)
			v, _ := colOf(cs)
			if slices.ContainsFunc(v, func(x any) bool { return !faOneOf(x, empty...) }) {
				keys = append(keys, cs)
			}
		}
		keys = keys[:min(2, len(keys))]
		if hasTop && len(keys) == 0 {
			// строка дерева – колонками, которые форма показывает (элементы таблицы), до двух; нет – первой колонкой
			var other []string
			for _, k := range cols.Keys() {
				if py.Lower(k) != py.Lower(col0) {
					other = append(other, k)
				}
			}
			for _, c := range other {
				if ftitles.Has(py.Lower(tabPath + "." + c)) {
					keys = append(keys, c)
				}
			}
			keys = keys[:min(2, len(keys))]
			if len(keys) == 0 {
				keys = other[:min(1, len(other))]
			}
		}
		var colsL [][]any
		for _, c := range keys {
			v, _ := colOf(c)
			sel := []any{}
			for i, x := range v {
				if !hasTop || slices.Contains(top, i) {
					sel = append(sel, x)
				}
			}
			colsL = append(colsL, sel)
		}
		colsL = append(colsL, colvals)
		// что это за таблица – словами пользователя 1С: таблица формы обработки, страница, на которой её видно
		note := "Таблица обработки «" + itemTitle + "»"
		if pt := faFormPageTitle(repo, item, tabPath); pt != "" {
			note += " на странице «" + pt + "»"
		}
		note += " – такой её видит пользователь после «" + pressTitle + "». Значение – колонка «" + colTitle + "»"
		if srcTitle != "" {
			note += ", строки – из «" + srcTitle + "»"
		}
		tcols := []any{}
		for _, c := range keys {
			tcols = append(tcols, colName(tabPath, c))
		}
		tcols = append(tcols, colTitle)
		nz := len(colsL[0])
		for _, c := range colsL {
			nz = min(nz, len(c))
		}
		rows := []any{}
		for i := 0; i < nz; i++ {
			r := []any{}
			for _, c := range colsL {
				r = append(r, shownV(c[i]))
			}
			rows = append(rows, r)
		}
		table := vd("note", note, "cols", tcols, "rows", rows, "more", max(0, nRows-int64(len(colvals))))
		if len(edited) > 0 {
			table.Set("edited", edited)
		}
		// что поправил аналитик – строкой «Логики»: какой строке и что поставил; не поправлено – почему (как в 1С)
		if len(edited) > 0 {
			var said []string
			for _, e := range edited {
				i := e.(int64)
				who := "строка " + strconv.FormatInt(i+1, 10)
				if len(keys) > 0 {
					who = viz.PyStr(shownV(faAt(colsL[0], i)))
				}
				said = append(said, who+" – "+viz.PyStr(colvals[i]))
			}
			lines = append(lines, vd("text", "«"+colTitle+"» поправил аналитик", "note", strings.Join(said, "; "),
				"objs", []any{oProc}))
		}
		for _, x := range mine {
			if why := viz.Get(x, "why"); viz.Truthy(why) {
				lines = append(lines, vd("text", "«"+colTitle+"» не поправить: "+viz.PyStr(why), "objs", []any{oProc}))
			}
		}
		// колонку можно править (её элемент открыт) – аналитик правит её здесь же, как пользователь перед «Далее»
		can := false
		for _, c := range viz.Items(viz.Get(tab, "edit")) {
			if py.Lower(viz.PyStr(c)) == py.Lower(col0) {
				can = true
				break
			}
		}
		if can && len(mine) == 0 {
			lines = append(lines, vd("text", "«"+colTitle+"» пользователь может поправить в таблице перед «"+pressTitle+"»",
				"objs", []any{oProc}))
		}
		sid := root + "#proc." + viz.PyStr(mustGet(p1, "n"))
		forks, lines := faProcForks(lines, sid)
		ttl := "Таблица обработки"
		if srcGen != "" {
			ttl = "Строки из " + srcGen
		}
		step := vd("id", sid, "title", ttl, "of", "обработка", "press", pressTitle,
			"after", vd("press", mustGet(item, "press"), "times", mustGet(p1, "n")),
			"state", "on", "phase", "set", "forks", forks, "lines", lines, "where", where, "table", table)
		if can {
			k := "text"
			if dates {
				k = "date"
			}
			step.Set("edit", vd("table", mustGet(tab, "path"), "col", col0, "before", p1n+1, "kind", k))
		}
		fv := faJoin(shown, " · ")
		if more > 0 {
			fv += " и ещё " + strconv.FormatInt(more, 10)
		}
		fh := "колонка «" + colTitle + "» таблицы, строк: " + strconv.FormatInt(nRows, 10)
		if len(edited) > 0 {
			fh += ", поправил аналитик"
		}
		step.Set("fill", vd("value", fv, "how", fh))
		steps = append(steps, step)
	}
	if p2 != nil {
		// «Логика» шага – что обработка делает по порядку и чем это кончилось на этих данных: какие строки берёт, как
		// делит на документы, что из строк переходит в документ, что с документом делает
		lines := []any{}
		n := int64(len(created))
		path := tabPath
		tname := py.Lower(faLast(path, "."))
		var flt any
		if tab != nil {
			for _, f := range viz.Items(viz.Get(p2, "filters")) {
				if py.Lower(viz.PyStr(mustGet(f, "table"))) == tname {
					flt = f
					break
				}
			}
		}
		if viz.Truthy(flt) {
			ticked := false
			for _, x := range viz.Items(viz.Get(p2, "ticked")) {
				if strings.HasPrefix(py.Lower(viz.PyStr(mustGet(x, "path"))), py.Lower(path+".")) {
					ticked = true
					break
				}
			}
			by := faD(mustGet(flt, "by"))
			var what string
			if by.Len() == 1 && viz.PyEq(by.Values()[0], "Истина") {
				// отбор по флажку – «отмеченные строки» (флажок отмечает пользователь в форме)
				what = "отмеченные строки («" + colName(path, by.Keys()[0]) + "»)"
			} else {
				yes := map[string]string{"Истина": "да", "Ложь": "нет"}
				var ps []string
				for c, v := range by.All() {
					vs := viz.PyStr(v)
					if y, ok := yes[vs]; ok {
						if _, isS := v.(string); isS {
							vs = y
						}
					}
					ps = append(ps, "«"+colName(path, c)+"» – "+vs)
				}
				what = "строки, где " + strings.Join(ps, ", ")
			}
			note := viz.PyStr(mustGet(flt, "rows")) + " из " + viz.PyStr(mustGet(flt, "of"))
			if ticked {
				note += " – флажки ставит пользователь"
			}
			lines = append(lines, vd("text", "Берёт "+what, "objs", []any{oProc}, "note", note))
		}
		if grp != nil {
			var bs []string
			for _, c := range viz.Items(mustGet(grp, "by")) {
				bs = append(bs, "«"+colName(path, viz.PyStr(c))+"»")
			}
			lines = append(lines, vd("text", "Строки с одинаковыми "+strings.Join(bs, ", ")+" – в один документ",
				"objs", []any{oProc, oDoc},
				"note", faCount(intVal(mustGet(grp, "rows")), "строка")+" → "+faCount(n, "документ")))
		}
		attrT := map[string]any{}
		for _, x := range viz.Items(mustGet(schema, "nodes")) {
			if id := viz.PyStr(mustGet(x, "id")); strings.HasPrefix(id, root+".Attribute.") {
				attrT[py.Lower(faLast(id, "."))] = viz.Get(x, "title")
			}
		}
		type pair struct{ a, b string }
		var pairs []pair
		seen := map[pair]bool{}
		for _, r := range renames {
			p := pair{viz.PyStr(mustGet(r, "from")), viz.PyStr(mustGet(r, "to"))}
			if !seen[p] {
				seen[p] = true
				pairs = append(pairs, p)
			}
		}
		if ren == nil && srcKind == "col" && (dataKind != "" || len(direct) > 0) {
			pairs = append([]pair{{srcVal, name}}, pairs...) // колонка строки – в данные заполнения или прямо в реквизит
		}
		slices.SortStableFunc(pairs, func(x, y pair) int { // реквизит ленты – первым
			bx, by := py.Lower(x.b) != low, py.Lower(y.b) != low
			switch {
			case bx == by:
				return 0
			case !bx:
				return -1
			}
			return 1
		})
		if len(pairs) > 0 {
			// чьё что – полностью: колонка таблицы обработки → реквизит документа; у первой пары – с местом
			var said []string
			for i, p := range pairs {
				at := faTitleOr(attrT[py.Lower(p.b)], source.Humanize(p.b))
				if i == 0 {
					said = append(said, "колонка «"+colName(path, p.a)+"» таблицы обработки → реквизит «"+at+"» документа «"+
						docT+"»")
				} else {
					said = append(said, "«"+colName(path, p.a)+"» → «"+at+"»")
				}
			}
			lines = append(lines, vd("text", "Переносит колонки строк в реквизиты документа", "note",
				strings.Join(said, "; "), "objs", []any{oProc, oAttr, oDoc}))
		}
		after := len(direct) > 0 && viz.Get(direct[0], "made") != nil // ставит, когда документ уже заполнен
		howOf := func() any {
			if setLines == nil {
				return nil
			}
			h, err := viz.HowOf(schema, setLines, int(intVal(mustGet(direct[0], "line"))), name, setExpr, "write")
			throw(err)
			return h
		}
		if srcKind == "field" {
			lines = append(lines, vd("text", "«"+title+"» – из поля «"+srcVal+"» формы обработки", "objs", []any{oProc, oAttr}))
		} else if len(direct) > 0 && via == nil {
			words := howOf()
			// строка («...», НСтр) – значение на карточке, кода не нужно
			lit := reFaLit.Match(setExpr) != nil
			t := "Ставит «" + title + "»"
			if after {
				t += " после заполнения"
			}
			d := vd("text", t, "objs", []any{oAttr})
			if viz.Truthy(words) {
				d.Set("note", words)
			} else if setExpr != "" && !lit {
				d.Set("code", setExpr)
			}
			lines = append(lines, d)
		}
		written := false
		for _, c := range created {
			if viz.PyEq(viz.Get(c, "step"), "записан") {
				written = true
			}
		}
		// как заполняет реквизит – следующий шаг ленты («Обработка заполнения»): ссылкой на него (step)
		t := "Заполняет каждый документ"
		if written {
			t = "Заполняет и записывает каждый документ"
		}
		d := vd("objs", []any{oDoc}, "text", t)
		if last != nil || via != nil {
			note := "Каждый документ заполняется по своим строкам: «" + title +
				"» ставит его «Обработка заполнения» (следующий шаг)"
			if written {
				note += ", затем документ записывается"
			}
			d.Set("note", note)
			d.Set("step", root+"#event.Filling")
		}
		lines = append(lines, d)
		// значение, которое даёт обработка: прямое присваивание и данные заполнения – в момент, когда она его ставит
		var pvals []any
		switch {
		case len(direct) > 0 && via == nil:
			for _, x := range direct {
				pvals = append(pvals, shownV(mustGet(x, "v")))
			}
		case dataKind == "ins":
			for _, v := range vias {
				if k, r := putIn(v); k == "ins" {
					pvals = append(pvals, shownV(mustGet(r, "v")))
				}
			}
		default:
			pvals = values
		}
		// одинаковые – один раз
		var cand []any
		for _, v := range pvals {
			if !faUnknown(v) && !viz.EmptyText(v) {
				cand = append(cand, v)
			}
		}
		uq := faUniq(cand)
		sh := uq[:min(3, len(uq))]
		var pval string
		switch {
		case len(sh) > 0:
			pval = faJoin(sh, " · ")
			if len(uq) > len(sh) {
				pval += " и ещё " + itoa(len(uq)-len(sh))
			}
		case !slices.ContainsFunc(pvals, func(v any) bool { return !faUnknown(v) }):
			pval = "неизвестно"
		default:
			pval = "не заполнено"
		}
		setsNone := last == nil && ren == nil && len(direct) == 0 && via == nil
		var phow string
		switch {
		case ren != nil || srcKind == "col":
			// одинаковые подписи – откуда, без повтора
			if py.Lower(colTitle) == py.Lower(title) {
				phow = "из колонки «" + colTitle + "» таблицы обработки"
			} else {
				phow = "«" + colTitle + "» → «" + title + "»"
			}
		case srcKind != "":
			phow = "из поля «" + srcVal + "» формы обработки"
		case len(direct) > 0 && via == nil:
			phow = faTitleOr(howOf(), "в «"+title+"»")
		default:
			phow = "в «" + title + "»"
		}
		if after {
			phow = "после заполнения: " + phow
		}
		dnote := "«" + title + "» созданных документов"
		if ren != nil {
			dnote += " – «" + colTitle + "» их строк"
		}
		drows := []any{}
		for i, v := range values {
			cell := v
			if viz.EmptyText(v) || faOneOf(v, empty...) {
				cell = "не заполнено"
			}
			drows = append(drows, []any{docT + " " + itoa(i+1), cell})
		}
		ttl := "Создаёт документ"
		if n > 1 {
			ttl = "Создаёт документы"
		}
		step := vd("id", root+"#proc."+viz.PyStr(mustGet(p2, "n")), "title", ttl, "of", "обработка", "press", pressTitle)
		// документы создаёт фоновое задание обработки (меню: цепочка через ФоновыеЗадания)
		if b := viz.Get(item, "background"); viz.Truthy(b) {
			step.Set("background", b)
		}
		step.Set("after", vd("press", mustGet(item, "press"), "times", mustGet(p2, "n")))
		step.Set("state", "on")
		step.Set("phase", "set")
		step.Set("forks", []any{})
		step.Set("lines", lines)
		step.Set("table", vd("note", dnote, "cols", []any{"Документ", title}, "rows", drows))
		switch {
		case ren != nil:
			step.Set("where", []any{vd("module", formMod, "proc", mustGet(ren, "at"), "line", mustGet(ren, "line"),
				"how", "set")})
		case dataAt != nil:
			step.Set("where", []any{with(dataAt, "how", "set")})
		case setAt != nil:
			step.Set("where", []any{with(setAt, "how", "set")})
		default:
			step.Set("where", []any{})
		}
		docs := ""
		if n > 1 {
			docs = ", документов: " + strconv.FormatInt(n, 10)
		}
		if setsNone {
			step.Set("fill", vd("value", "не заполнено", "how", "«"+title+"» обработка не ставит"+docs))
		} else {
			step.Set("fill", vd("value", pval, "how", phow+docs))
		}
		steps = append(steps, step)
	}
	var value any
	if len(values) > 0 && !(values[0] == nil || viz.PyEq(values[0], "?")) {
		value = values[0]
	}
	if value != nil && viz.EmptyText(value) || faOneOf(value, "Неопределено", "пустая дата", "пустая ссылка") {
		value = "не заполнено"
	}
	fv := value
	if !viz.Truthy(fv) {
		fv = "неизвестно"
	}
	fill := vd("value", fv)
	flines := []any{}
	var viaAt viz.D
	if via != nil {
		if got, ok := faProcCode(repo, item, mustGet(via, "at"), mustGet(via, "line")); ok {
			viaAt = got.place
		}
	}
	// своё присваивание раньше в той же процедуре, а данные обработки (ЗаполнитьЗначенияСвойств) – после: итог – то,
	// что передала обработка
	over := last != nil && via != nil &&
		py.Lower(viz.PyStr(mustGet(place, "module"))+"."+viz.PyStr(mustGet(last, "proc"))) ==
			py.Lower(viz.PyStr(vOrStr(viz.Get(via, "at")))) &&
		intVal(mustGet(via, "line")) > intVal(mustGet(last, "line"))
	switch {
	case over:
		how0, _, err := viz.HowAt(repo, schema, place, name, "write")
		throw(err)
		t := "Сначала ставит «" + title + "»"
		if viz.Truthy(how0) {
			t += " – " + viz.PyStr(how0)
		}
		d := vd("text", t, "objs", []any{oAttr})
		if !viz.Truthy(how0) && code != "" {
			d.Set("code", code)
		}
		flines = append(flines, d)
		flines = append(flines, vd("text", "Затем берёт «"+title+"» из того, что передала обработка", "objs",
			[]any{oProc, oAttr}))
		fill.Set("how", "как передала обработка")
		last = nil
	case last == nil && via != nil:
		fill.Set("how", "как передала обработка")
	case last == nil && len(direct) > 0:
		if viz.Get(direct[0], "made") != nil {
			fill = vd("value", "не заполнено", "how", "не ставит")
		} else {
			fill = with(fill, "how", "не меняет")
		}
	}
	if last != nil && via != nil && intVal(mustGet(via, "call")) <= intVal(mustGet(last, "call")) {
		// сначала – то, что передала обработка (ЗаполнитьЗначенияСвойств), потом своё присваивание
		flines = append(flines, vd("text", "Берёт «"+title+"» из того, что передала обработка", "objs",
			[]any{oProc, oAttr}))
	}
	if last != nil {
		how, expr, err := viz.HowAt(repo, schema, place, name, "write")
		throw(err)
		// накопление по строкам «Имя = Мин(Имя, Строка.Колонка)» в цикле – самое раннее (наименьшее) из строк
		acc := pyre.Cached(`(?i)(Мин|Min|Макс|Max)\(\s*`+pyre.Escape(name)+`\s*,\s*[\wЁё]+\.[\wЁё]+\s*\)`, 0).
			FullMatch(viz.PyStr(vOrStr(expr)))
		if !viz.Truthy(how) && acc != nil {
			l := py.Lower(acc.Group(1))
			least := l == "мин" || l == "min"
			dated := reFaDate.FullMatch(viz.PyStr(vOrStr(value))) != nil
			switch {
			case dated && least:
				how = "самая ранняя дата из строк"
			case dated:
				how = "самая поздняя дата из строк"
			case least:
				how = "наименьшее значение из строк"
			default:
				how = "наибольшее значение из строк"
			}
		}
		if viz.Truthy(how) {
			fill.Set("how", how)
		} else if viz.Truthy(expr) {
			fill.Set("code", expr)
		}
	}
	fs := vd("id", root+"#event.Filling", "title", "Обработка заполнения", "of", "объект", "state", "on", "phase", "set",
		"forks", []any{}, "fill", fill)
	if len(flines) > 0 {
		fs.Set("lines", flines)
	}
	switch {
	case last != nil:
		fs.Set("where", []any{with(place, "how", "set")})
	case viaAt != nil:
		fs.Set("where", []any{with(viaAt, "how", "set")})
	default:
		fs.Set("where", []any{})
	}
	steps = append(steps, fs)
	if p1 == nil && col0 != "" {
		notes = append(notes, "от реквизита к колонке таблицы формы обработки не прошли – шаги обработки без колонки")
	}
	return steps, value, notes
}

// ---------- подстановка значений ----------

func faIsDate(types []string) bool {
	return slices.ContainsFunc(types, func(t string) bool { return t == "xs:dateTime" || t == "xs:date" })
}

// faKind – _kind: вид поля по типам (formcode.Engine.input_type).
func faKind(types []string) any {
	k, _ := rt.InputType(types).Get("kind")
	return k
}

// faChoices – choices: варианты значения поля по типу – как список выбора мастера форм: ссылка – «Пусто»,
// предопределённые элементы, затем элементы примера «<Объект> 1–3» (заполненная ссылка с этим представлением);
// перечисление – «Пусто» и значения; булево – «Да» / «Нет» → [(значение как данные сценария, как показать)] | nil.
func faChoices(repo *source.Repo, types []string) [][2]string {
	t := rt.InputType(types)
	kind, _ := t.Get("kind")
	if ref, _ := t.Get("ref"); viz.PyEq(kind, "ref") && viz.Truthy(ref) {
		out := [][2]string{}
		for _, c := range forms.RefChoices(repo, t) {
			v, d := c[0], c[1]
			switch {
			case v == "":
				out = append(out, [2]string{"", d})
			case reFaNo.FullMatch(v) != nil:
				out = append(out, [2]string{"заполнено: " + d, d})
			default:
				out = append(out, [2]string{viz.PyStr(ref) + "." + v, d})
			}
		}
		return out
	}
	if enum, _ := t.Get("enum"); viz.PyEq(kind, "enum") && viz.Truthy(enum) {
		out := [][2]string{{"", "Пусто"}}
		for _, ns := range forms.EnumValuesOf(repo, viz.PyStr(enum)) {
			s := ns[1]
			if s == "" {
				s = source.Humanize(ns[0])
			}
			out = append(out, [2]string{ns[0], s})
		}
		return out
	}
	if viz.PyEq(kind, "bool") {
		return [][2]string{{"да", "Да"}, {"нет", "Нет"}}
	}
	return nil
}

func faChoiceList(ch [][2]string) []any {
	out := make([]any, len(ch))
	for i, c := range ch {
		out[i] = []any{c[0], c[1]}
	}
	return out
}

// faExample – example: значение примера по типу, когда в базе его нет: дата – начало месяца даты сеанса, ссылка и
// перечисление – первый непустой из списка выбора → (значение, как показать); ok = false – не подставляем.
func faExample(repo *source.Repo, types []string, sdate string) (string, string, bool) {
	if faIsDate(types) {
		ymd := faUnpack(sdate, "-", 3)
		s := "01." + ymd[1] + "." + ymd[0]
		return s, s, true
	}
	if k := faKind(types); !viz.PyEq(k, "ref") && !viz.PyEq(k, "enum") {
		return "", "", false
	}
	for _, c := range faChoices(repo, types) {
		if c[0] != "" {
			return c[0], c[1], true
		}
	}
	return "", "", false
}

// faAgainst – _against: значение поля, при котором простое условие x (rel, v – значения словами) даёт truth →
// значение как данные сценария; ok = false – не подобрать.
func faAgainst(repo *source.Repo, types []string, x any, truth bool) (string, bool) {
	rel := viz.Get(x, "rel")
	var vals []string
	for _, v := range viz.Items(viz.Get(x, "v")) {
		vals = append(vals, strings.Trim(viz.PyStr(v), "«»"))
	}
	if faOneOf(rel, "да", "нет") {
		if viz.PyEq(rel, "да") == truth {
			return "да", true
		}
		return "нет", true
	}
	var ch [][2]string
	for _, c := range faChoices(repo, types) {
		if c[0] != "" {
			ch = append(ch, c)
		}
	}
	if len(ch) == 0 {
		return "", false
	}
	if faOneOf(rel, "=", "≠") && len(vals) > 0 {
		var hit [][2]string
		for _, c := range ch {
			if slices.Contains(vals, c[1]) || slices.Contains(vals, c[0]) {
				hit = append(hit, c)
			}
		}
		if viz.PyEq(rel, "=") == truth {
			if len(hit) > 0 {
				return hit[0][0], true
			}
			return "", false
		}
		for _, c := range ch {
			if !slices.Contains(hit, c) {
				return c[0], true
			}
		}
		return "", false
	}
	if faOneOf(rel, "пусто", "заполнено") {
		if viz.PyEq(rel, "пусто") == truth {
			return "", true
		}
		return ch[0][0], true
	}
	return "", false
}

// faKeepValues – keep_values: развилки шагов открытия и записи, где 1С очищает реквизит, с простым условием по
// реквизиту самого объекта → [[поле, значение, при котором очистки нет, узел поля]]. Условие сложнее – не подбираем.
func faKeepValues(repo *source.Repo, root, aid string, layer any) []any {
	types := viz.NewTypes(repo)
	kind, name := faCut2(root)
	out := []any{}
	ss := append(append([]any{}, viz.Items(viz.Get(orD(viz.Get(layer, "open")), "steps"))...),
		viz.Items(viz.Get(orD(viz.Get(layer, "diagram")), "steps"))...)
	for _, s := range ss {
		for _, f := range viz.Items(viz.Get(s, "forks")) {
			b := viz.Clearing(f, aid)
			x := orD(viz.Get(f, "expr"))
			if b == "" || !viz.PyEq(viz.Get(x, "k"), "attr") || !viz.Truthy(viz.Get(x, "n")) ||
				viz.PyEq(viz.Get(x, "id"), aid) ||
				!strings.HasPrefix(viz.PyStr(vOrStr(viz.Get(x, "id"))), root+".Attribute.") {
				continue
			}
			xn := viz.PyStr(mustGet(x, "n"))
			v, ok := faAgainst(repo, types.Field(kind, name, "", xn), x, b == "no")
			if ok && !slices.ContainsFunc(out, func(o any) bool { return py.Lower(viz.PyStr(o.([]any)[0])) == py.Lower(xn) }) {
				out = append(out, []any{mustGet(x, "n"), v, mustGet(x, "id")})
			}
		}
	}
	return out
}

// faProbe – probe: «Создать» без значений аналитика – слой «Записать» с открытием → {"self": 1С ставит реквизит при
// создании сама (связь «Заполняет» с непустым значением), "keep": faKeepValues}.
func (s *Server) faProbe(repo *source.Repo, ref string, st any, fo canon.Obj, sdate string) viz.D {
	schema, err := viz.Build(repo, ref)
	throw(err)
	root := viz.PyStr(mustGet(schema, "root"))
	aid := root + ".Attribute." + viz.PyStr(mustGet(mustGet(st, "attr"), "name"))
	w := s.flowLayer(repo, ref, "write", flowSet{fo: fo}, sdate, true, nil)
	own := false
	for _, e := range viz.Items(mustGet(w, "edges")) {
		if viz.PyEq(mustGet(e, "kind"), "fills") && viz.PyEq(mustGet(e, "to"), aid) && !viz.EmptyText(viz.Get(e, "label")) {
			own = true
			break
		}
	}
	return vd("self", own, "keep", faKeepValues(repo, root, aid, w))
}

// faAuto – auto: чего в базе нет, подставляем сами, как данные примера мастера форм: сам реквизит (у «Создать» –
// если 1С при создании его не ставит сама, у копии – значение у исходного, у «Ввод в поле» – что ввели), у ввода на
// основании – реквизиты основания, которые читает заполнение, поля условий, при которых 1С значение сохраняет, –
// первыми. Заданное аналитиком не трогаем → (values, assume, {id ask: подставлено}).
func faAuto(repo *source.Repo, st any, kase string, values []any, assume canon.Obj, sdate string,
	probe viz.D) ([]any, canon.Obj, *py.Dict[string, any]) {
	ymd := faUnpack(sdate, "-", 3)
	attr := mustGet(st, "attr")
	name, types := viz.PyStr(mustGet(attr, "name")), faStrs(viz.Get(attr, "types"))
	got := py.NewDict[string, any]()
	vals := append([]any{}, values...)
	as := append(canon.Obj{}, assume...)
	has := func(n string) bool {
		for _, nv := range vals {
			if py.Lower(viz.PyStr(faTuple(nv, 2)[0])) == py.Lower(n) {
				return true
			}
		}
		return false
	}
	var keep, self any
	if probe != nil {
		keep, self = viz.Get(probe, "keep"), viz.Get(probe, "self")
	}
	front := []any{}
	for _, x := range viz.Items(keep) {
		t := faTuple(x, 3)
		n := viz.PyStr(t[0])
		if !has(n) {
			front = append(front, []any{t[0], t[1]})
			got.Set("values:"+n, t[1])
		}
	}
	if (kase == "create" || kase == "copy" || kase == "input") && !has(name) && !(kase == "create" && viz.Truthy(self)) {
		ex, ok := "", false
		if kase == "input" && faIsDate(types) {
			ex, ok = ymd[2]+"."+ymd[1]+"."+ymd[0], true
		} else {
			ex, _, ok = faExample(repo, types, sdate)
		}
		if ok {
			vals = append(vals, []any{name, ex})
			got.Set("values:"+name, ex)
		}
	}
	vals = append(front, vals...)
	if strings.HasPrefix(kase, "basis:") {
		hit := faCaseHit(st, kase)
		ft := viz.NewTypes(repo)
		for _, w := range viz.Items(viz.Get(orD(hit), "where")) {
			key := viz.Get(w, "key")
			ks := viz.PyStr(key)
			if !viz.Truthy(key) || hasKey(as, ks) || strings.Count(ks, ".") != 2 {
				continue
			}
			k := strings.Split(ks, ".")
			ts := ft.Field(faRu(k[0]), k[1], "", k[2])
			if ev, ed, ok := faExample(repo, ts, sdate); ok {
				// допущение – как данные сценария: предопределённый – заполненной ссылкой с его представлением
				v := ev
				if viz.PyEq(faKind(ts), "ref") && !strings.HasPrefix(ev, "заполнено:") {
					v = "заполнено: " + ed
				}
				as = setObj(as, ks, v)
				got.Set("assume:"+ks, v)
			}
		}
	}
	if len(vals) == 0 {
		vals = nil
	}
	if len(as) == 0 {
		as = nil
	}
	return vals, as, got
}

// faShown – _shown: значение как данные сценария → как показать: по списку выбора, «заполнено: X» – X.
func faShown(ch [][2]string, v any) string {
	for _, c := range ch {
		if viz.PyEq(c[0], v) {
			return c[1]
		}
	}
	s := viz.PyStr(v)
	if strings.HasPrefix(py.Lower(s), "заполнено:") {
		_, after, _ := strings.Cut(s, ":")
		return py.Strip(after)
	}
	return s
}

// ---------- лента ----------

// attrView – view: лента реквизита для случая kase → viz.Ribbon; set случая (values, assume), заданный аналитиком, – в
// ответе; чего в базе нет, подставлено (faAuto) – в ask с пометкой auto; у значений ask – варианты (faChoices);
// records – записи базы примера для случая «Обработкой», edits – правки аналитика в таблице формы обработки.
func (s *Server) attrView(repo *source.Repo, ref, attr, kase string, set flowSet, sdate string, records,
	edits any) viz.D {
	if ts, _ := viz.SplitAttr(attr); ts != "" {
		return s.attrViewColumn(repo, ref, attr, kase, sdate, records, edits)
	}
	schema, err := viz.Build(repo, ref)
	throw(err)
	st := attrStatic(repo, ref, attr)
	sd := sdate
	if sd == "" {
		sd = s.sessionDate()
	}
	name, types := viz.PyStr(mustGet(mustGet(st, "attr"), "name")), faStrs(viz.Get(mustGet(st, "attr"), "types"))
	var w, p any
	given := vd("values", vOrList(set.values), "assume", orD(set.assume))
	var pr viz.D
	if _, _, _, ok := faPlan(st, kase, nil, nil); ok {
		pr = s.faProbe(repo, ref, st, set.fo, sdate)
	}
	values, assume, got := faAuto(repo, st, kase, set.values, set.assume, sd, pr)
	mk, vals, ass, planned := faPlan(st, kase, values, assume)
	if planned {
		w = s.flowLayer(repo, ref, "write", flowSet{values: vals, fo: set.fo, assume: ass}, sdate, true, mk)
		p = s.flowLayer(repo, ref, "post", flowSet{values: vals, fo: set.fo, assume: ass}, sdate, false, mk)
	}
	root := viz.PyStr(mustGet(schema, "root"))
	kind, oname := faCut2(root)
	var proc any
	pnotes := []any{}
	var item viz.D
	if strings.HasPrefix(kase, "processing:") {
		item = faProcItem(st, kase)
	}
	if item != nil {
		// обработка исполняется сама на данных примера; записать и провести – созданный ею объект с её значением
		run := s.faProcRun(repo, item, viz.RuOf(kind)+"."+oname, sd, records, edits)
		psteps, pvalue, pn := faProcSteps(repo, schema, st, item, run)
		pnotes = pn
		if len(psteps) > 0 {
			proc = vd("steps", psteps, "value", pvalue)
			var pv []any
			if viz.Truthy(pvalue) {
				pv = []any{[]any{name, pvalue}}
			}
			w = s.flowLayer(repo, ref, "write", flowSet{values: pv, fo: set.fo, assume: assume}, sdate, true, nil)
			p = s.flowLayer(repo, ref, "post", flowSet{values: pv, fo: set.fo, assume: assume}, sdate, false, nil)
		}
	}
	said, note := s.attrHow(repo, st, schema)
	mine := faChoices(repo, types)
	var entered any
	if (kase == "create" || kase == "input") && planned {
		var v any
		for _, nv := range vals {
			kv := faTuple(nv, 2)
			if py.Lower(viz.PyStr(kv[0])) == py.Lower(name) {
				v = kv[1]
				break
			}
		}
		if v != nil {
			// откуда значение: ввёл пользователь в поле формы (шаг – его «При изменении»)
			var inp any = canon.Obj{}
			for _, c := range viz.Items(mustGet(st, "cases")) {
				if viz.PyEq(mustGet(c, "id"), "input") {
					inp = orD(c)
					break
				}
			}
			fid := root + ".Form." + viz.PyStr(viz.Get(inp, "form"))
			form := faTitleOr(faNodeTitle(schema, fid), source.Humanize(viz.PyStr(vOrStr(viz.Get(inp, "form")))))
			value, how := "не заполнено", "пользователь оставил пустым"
			if !viz.PyEq(v, "") {
				value, how = faShown(mine, v), "вводит пользователь"
				if form != "" {
					how = "вводит пользователь в форме «" + form + "»"
				}
			}
			el := viz.Get(inp, "element")
			if !viz.Truthy(el) {
				el = name
			}
			e := vd("value", value, "how", how, "element", el)
			if faHasNode(schema, fid) {
				e.Set("from", fid)
			}
			entered = e
		}
	}
	in := viz.RibbonIn{Write: w, Post: p, Case: kase, How: said, Entered: entered,
		Given: vd("values", vOrList(values), "assume", orD(assume)), Proc: proc}
	if pr != nil {
		in.Keep = viz.Get(pr, "keep")
		in.Computed = kase == "create" && viz.Truthy(viz.Get(pr, "self"))
	}
	out := viz.Ribbon(schema, st, in)
	out.Set("notes", append(append([]any{}, viz.Items(mustGet(out, "notes"))...), pnotes...))
	// значение перечисления – синонимом, как в поле
	syn := map[string]string{}
	for _, c := range mine {
		if c[0] != "" && !strings.HasPrefix(c[0], "заполнено:") {
			syn[c[0]] = c[1]
		}
	}
	for _, s_ := range viz.Items(mustGet(out, "steps")) {
		if f := viz.Get(s_, "fill"); viz.Truthy(f) {
			if v, ok := viz.Get(f, "value").(string); ok {
				if d, ok := syn[v]; ok {
					faSet(f, "value", d)
				}
			}
		}
	}
	if v, ok := viz.Get(out, "value").(string); ok {
		if d, ok := syn[v]; ok {
			out.Set("value", d)
		}
	}
	faHowFromCode(repo, schema, st, kase, out)
	ft := viz.NewTypes(repo)
	for _, a := range viz.Items(viz.Get(out, "ask")) {
		ad := faD(a)
		if got.Has(viz.PyStr(mustGet(a, "id"))) {
			ad.Set("auto", true)
		}
		var ch [][2]string
		if viz.PyEq(mustGet(a, "kind"), "values") {
			if an := viz.PyStr(mustGet(a, "name")); py.Lower(an) == py.Lower(name) {
				ch = mine
			} else {
				ch = faChoices(repo, ft.Field(kind, oname, "", an))
			}
		} else {
			kof := faUnpack(viz.PyStr(mustGet(a, "name")), ".", 3)
			ts := ft.Field(faRu(kof[0]), kof[1], "", kof[2])
			ch = faChoices(repo, ts)
			if len(ch) > 0 && viz.PyEq(faKind(ts), "ref") { // допущение – заполненной ссылкой с представлением
				for i, c := range ch {
					if c[0] != "" && !strings.HasPrefix(c[0], "заполнено:") {
						ch[i][0] = "заполнено: " + c[1]
					}
				}
			}
		}
		if len(ch) > 0 {
			ad.Set("choices", faChoiceList(ch))
		}
	}
	if note != "" {
		out.Set("notes", append(viz.Items(mustGet(out, "notes")), note))
	}
	if gv, ga := viz.Get(given, "values"), viz.Get(given, "assume"); viz.Truthy(gv) || viz.Truthy(ga) {
		sv := vd()
		if viz.Truthy(gv) {
			sv.Set("values", gv)
		}
		if viz.Truthy(ga) {
			sv.Set("assume", ga)
		}
		out.Set("set", sv)
	}
	if viz.Truthy(edits) && item != nil {
		// правки аналитика в таблице обработки – в ответе: страница показывает, что поправлено, и правит дальше от них
		cur := viz.Get(out, "set")
		if cur == nil {
			cur = vd()
			out.Set("set", cur)
		}
		faD(cur).Set("edits", edits)
	}
	return out
}

// faHowFromCode – _how_from_code: «Чем» у шага «откуда значение», которого слой не прочёл, – по местам случая, где
// 1С ставит значение (присваивание – viz.HowAt, колонка запроса – faColHow): одно и то же словами – словами; не
// прочесть, место одно – выражение кодом (fill.code); мест несколько с разным – не называем.
func faHowFromCode(repo *source.Repo, schema, st any, kase string, out viz.D) {
	cur := faCaseHit(st, kase)
	var places []any
	for _, w := range viz.Items(viz.Get(orD(cur), "where")) {
		if faOneOf(viz.Get(w, "how"), "set", "col") {
			places = append(places, w)
		}
	}
	var step any
	for _, s_ := range viz.Items(mustGet(out, "steps")) {
		if viz.PyEq(viz.Get(s_, "phase"), "set") && viz.Truthy(viz.Get(s_, "fill")) {
			step = s_
			break
		}
	}
	if step == nil {
		return
	}
	fill := faD(mustGet(step, "fill"))
	basis := ""
	if strings.HasPrefix(kase, "basis:") {
		_, basis, _ = strings.Cut(kase, ":")
	}
	if basis != "" && len(places) == 0 {
		// у вида основания своих мест нет (пункт меню) – присваивание в ветке «Обработки заполнения» по его типу
		_, bn, ok := strings.Cut(basis, ".")
		if !ok {
			py.Throw("IndexError", "list index out of range")
		}
		mark := `"ДокументСсылка.` + bn + `"`
		var all []any
		for _, c := range viz.Items(mustGet(st, "cases")) {
			for _, w := range viz.Items(viz.Get(c, "where")) {
				if !viz.PyEq(viz.Get(w, "how"), "set") {
					continue
				}
				for _, kt := range viz.Items(viz.Get(w, "snip")) {
					p := faTuple(kt, 2)
					if intVal(p[0]) < intVal(mustGet(w, "line")) && strings.Contains(viz.PyStr(p[1]), mark) {
						all = append(all, w)
						break
					}
				}
			}
		}
		at := map[string]int{}
		for _, w := range all {
			k := keyOf([]any{mustGet(w, "module"), mustGet(w, "line")})
			if i, ok := at[k]; ok {
				places[i] = w
			} else {
				at[k] = len(places)
				places = append(places, w)
			}
		}
	}
	name := viz.PyStr(mustGet(mustGet(st, "attr"), "name"))
	if basis != "" && viz.Truthy(viz.Get(fill, "from")) {
		faBasisPath(repo, schema, basis, places, name, fill)
	}
	if viz.Truthy(viz.Get(fill, "how")) || len(places) == 0 || len(places) > 4 {
		return
	}
	type hx struct{ how, expr any }
	var got []hx
	for _, w := range places {
		if viz.PyEq(viz.Get(w, "how"), "col") {
			h, e := faColHow(repo, w, name)
			got = append(got, hx{h, e})
		} else {
			h, e, err := viz.HowAt(repo, schema, w, name, "write")
			throw(err)
			got = append(got, hx{h, e})
		}
	}
	words := map[string]any{}
	for _, g := range got {
		words[keyOf(g.how)] = g.how
	}
	if _, none := words[keyOf(nil)]; len(words) == 1 && !none {
		how := got[0].how
		if viz.PyEq(how, "«"+viz.PyStr(viz.Get(fill, "value"))+"»") {
			// постоянное значение – оно и есть значение: чем – в панели (set), на карточке – когда так
			src := faNodeTitle(schema, viz.Get(fill, "from"))
			fill.Set("set", how)
			if viz.Truthy(src) && strings.HasPrefix(kase, "basis:") {
				how = "всегда при вводе из «" + viz.PyStr(src) + "»"
			} else {
				how = "постоянное значение"
			}
		}
		fill.Set("how", how)
	} else if len(got) == 1 && viz.Truthy(got[0].expr) {
		fill.Set("code", got[0].expr)
	}
}

// faBasisPath – _basis_path: колонка запроса основания – путь через ссылку («Этап.Распоряжение.ХозяйственнаяОперация»):
// реквизит основания – путём по синонимам метаданных («Заказ» → «Операция»), field и how – им.
func faBasisPath(repo *source.Repo, schema any, basis string, places []any, name string, fill viz.D) {
	for _, w := range places {
		if !viz.PyEq(viz.Get(w, "how"), "col") {
			continue
		}
		_, expr := faColHow(repo, w, name)
		segs := strings.Split(viz.PyStr(vOrStr(expr)), ".")
		if len(segs) < 3 || slices.ContainsFunc(segs, func(x string) bool { return reFaWord.FullMatch(x) == nil }) {
			continue
		}
		k, o := faCut2(basis)
		var kind, obj any = faRu(k), o
		var titles []string
		for _, seg := range segs[1:] {
			ks, kok := kind.(string)
			os_, ook := obj.(string)
			if !kok || !ook { // вид не прочитан (None): как нашёл поиск
				return
			}
			m, err := viz.LoadMeta(repo, ks, os_)
			if err != nil || m == nil || m.Attrs == nil { // метаданные не прочитаны: как нашёл поиск
				return
			}
			var a *meta.Attr
			for n, x := range m.Attrs.All() {
				if py.Lower(n) == py.Lower(seg) {
					a = x
					break
				}
			}
			if a == nil {
				return
			}
			t := a.Synonym
			if t == "" {
				t = seg
			}
			titles = append(titles, t)
			t0 := ""
			if len(a.Types) > 0 {
				t0 = a.Types[0]
			}
			if mm := reFaCfgRef.Match(t0); mm != nil {
				kind, obj = mm.Group(1), mm.Group(2)
			} else {
				kind, obj = nil, nil
			}
		}
		src := faNodeTitle(schema, mustGet(fill, "from"))
		if !viz.Truthy(src) {
			src = obj
		}
		var ts []string
		for _, t := range titles {
			ts = append(ts, "«"+t+"»")
		}
		field := strings.Join(ts, " → ")
		fill.Set("field", field)
		gen := "документа"
		if b, _, _ := strings.Cut(basis, "."); b == "Справочник" {
			gen = "справочника"
		}
		fill.Set("how", "из реквизита "+field+" "+gen+" «"+viz.PyStr(src)+"»") // реквизит – первым и явно
		return
	}
}

// faColHow – _col_how: колонка запроса «... КАК <name>» (место how col: ЗаполнитьЗначенияСвойств из выборки) – чем
// словами: значение перечисления «ЗНАЧЕНИЕ(Перечисление.Вид.Значение)» – синонимом в кавычках; другое – (nil,
// выражение кодом).
func faColHow(repo *source.Repo, place any, name string) (any, any) {
	parts := strings.Split(viz.PyStr(vOrStr(viz.Get(place, "module"))), ".")
	if len(parts) != 3 || parts[2] != "МодульОбъекта" && parts[2] != "МодульМенеджера" {
		return nil, nil
	}
	var texts []source.Module
	if faTry(func() { // модуль не прочитан: не называем
		kind := "manager"
		if parts[2] == "МодульОбъекта" {
			kind = "object"
		}
		ts, err := repo.ModuleTexts(kind, faRu(parts[0]), parts[1])
		throw(err)
		texts = ts
	}) {
		return nil, nil
	}
	re := pyre.Cached(`(?is)(?:^|,)\s*([^,]+?)\s+(?:КАК|AS)\s+`+pyre.Escape(name)+`\b`, 0)
	for _, t := range texts {
		lines := strings.Split(strings.TrimLeft(t.Text, faBOM), "\n")
		i := intVal(viz.Get(place, "line")) - 1
		var m *pyre.Match
		if 0 <= i && i < int64(len(lines)) {
			if _, _, lit, ok := viz.Literal(lines, int(i)); ok {
				m = re.Search(lit)
			}
		}
		if m == nil {
			continue
		}
		expr := strings.Join(strings.FieldsFunc(m.Group(1), py.IsSpace), " ")
		expr = reFaSelect.Sub("", expr, 0)
		if e := reFaEnumVal.FullMatch(expr); e != nil {
			syn := ""
			if faTry(func() {
				for _, nv := range forms.EnumValuesOf(repo, e.Group(1)) {
					if py.Lower(nv[0]) == py.Lower(e.Group(2)) {
						syn = nv[1]
						break
					}
				}
			}) { // значения перечисления не прочитаны: кодом
				syn = ""
			}
			if syn != "" {
				return "«" + syn + "»", expr
			}
		}
		return nil, expr
	}
	return nil, nil
}

// faJSONArg – json.loads(arg or "null").
func faJSONArg(text string) any {
	if text == "" {
		return nil
	}
	v, err := canon.ParsePy(text)
	if err != nil {
		py.Throw("JSONDecodeError", err.Error())
	}
	return v
}
