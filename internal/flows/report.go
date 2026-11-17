// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/report.py
//
// Отчёт агенту о правке: только то, что правка поменяла, – одним списком по изменению, а не по прогону. Источники –
// разница сценария формы (Compare), разница карт до и после правки (CompareMaps) и контексты записи вне формы
// (impact). Одно изменение из всех прогонов – один пункт: было → стало, где видно и кто читает изменённое поле.
package flows

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var repOrder = []string{"сбой", "запись", "отказ", "исключение", "движение", "чужая запись", "реквизит", "строки",
	"сообщение", "действие", "форма"} // «действие» – только base.Ext (rt/ext_actions.go)

var repOutcome = map[string]bool{"сбой": true, "запись": true, "отказ": true, "исключение": true} // исход записи

const (
	repItems  = 40  // пунктов изменений – дальше числом
	repShort  = 6   // меток сценария и переворотов в строке пункта
	repWhere  = 3   // контекстов вне формы у пункта (на значение)
	repSites  = 2   // мест кода у контекста вне формы
	repRead   = 4   // мест чтения у пункта
	repValues = 4   // разных «было → стало» у пункта
	repError  = 200 // знаков текста сбоя
	repData   = 4   // имён данных в подписи контекста вне формы
	repLib    = 12  // строк раздела «в библиотеке при некоторых данных»
)

const repTask = "Каждое изменение – либо то, что требует задача, либо побочное: побочное исправь или объясни, почему так и " +
	"надо."

const repLegend = "Где видно: сценарий формы – запись из формы с данными сценария; «при X» – тот же сценарий, вход X другой; " +
	"«вне формы» – код конфигурации пишет объект без формы (обмен, регламентные задания, обработки), в скобках – " +
	"место в коде (у отказа и сбоя записи – сначала в транзакции); «вне формы при X» – там же, вход X и " +
	"реквизиты, которые правка прочитала при X в сценарии формы (данные – в JSON). Кто читает – где код читает " +
	"изменённое поле, наружу – значение уходит во внешнюю систему; роль поля у места (по тексту): отбор и " +
	"условие – поиск, отбор и ветвление по прежнему значению, первыми; порядок, вывод."

// where – где видно изменение: ("form",), ("ctx", номер контекста impact), ("flip", метка).
type where struct {
	kind  string
	i     int
	label string
}

func (w where) key() string {
	return w.kind + "\x00" + strconv.Itoa(w.i) + "\x00" + w.label
}

// obs – изменение поведения из одного прогона (observations): {**изменение, "obj", "where"}.
type obs struct {
	kind  string
	key   []any
	a, b  any
	at    string
	old   bool
	obj   string
	where where

	extOnly bool // (base.Ext) исключение в процедуре только одной стороны – ext_raise_rename.go
	extWhen bool // (base.Ext) различие только в условиях веток – ext_when.go
}

func obsOf(c any, obj string, w where) *obs {
	return &obs{kind: pstr(mustGet(c, "kind")), key: list(mustGet(c, "key")), a: mustGet(c, "a"), b: mustGet(c, "b"),
		at: pstr(mustGet(c, "at")), old: truthy(get(c, "old")), obj: obj, where: w, extOnly: truthy(get(c, extOnlyKey)),
		extWhen: truthy(get(c, extWhenItem))}
}

// fullKey – _full(x): (вид, ключ строками).
func fullKey(kind any, key []any) string {
	ks := make([]any, len(key))
	for i, k := range key {
		ks[i] = pstr(k)
	}
	return string(canon.Encode([]any{kind, ks}))
}

func fullOf(x any) string { return fullKey(mustGet(x, "kind"), list(mustGet(x, "key"))) }

// sideFlip – переворот одной стороны разницы карт: опора (after) и факты его разницы по _full.
type sideFlip struct {
	after any
	facts map[string]any
}

// observations – изменения поведения из всех прогонов: сценарий формы, контексты impact, перевороты разницы карт.
func observations(base string, d canon.Obj, m canon.Obj) []*obs {
	var out []*obs
	for _, c := range list(mustGet(d, "changes")) {
		if !truthy(mustGet(c, "service")) {
			out = append(out, obsOf(c, base, where{kind: "form"}))
		}
	}
	for i, c := range list(get(get(d, "impact"), "contexts")) {
		obj := pstr(mustGet(mustGet(c, "spec"), "base"))
		for _, x := range list(mustGet(c, "changes")) {
			out = append(out, obsOf(x, obj, where{kind: "ctx", i: i}))
		}
		out = append(out, repErr(list(mustGet(c, "error")), obj, where{kind: "ctx", i: i})...)
	}
	for i, f := range list(get(d, "ext_forms")) { // (base.Ext) формы, из которых вызывается правка, ext_reach.go
		obj, label := pstr(mustGet(f, "base")), pstr(mustGet(f, "label"))
		for _, x := range list(mustGet(f, "changes")) {
			if !truthy(mustGet(x, "service")) {
				out = append(out, obsOf(x, obj, where{kind: "ext", i: i, label: label}))
			}
		}
		if e := list(mustGet(f, "error")); e[0] == nil || e[1] == nil { // не исполнилась с обеих сторон – в «Не проверено»
			out = append(out, repErr(e, obj, where{kind: "ext", i: i, label: label})...)
		}
	}
	if len(m) == 0 {
		return out
	}
	form := map[string][2]any{}
	for _, c := range append(slices.Clone(list(mustGet(d, "changes"))), list(get(d, "cascade"))...) {
		form[fullOf(c)] = [2]any{mustGet(c, "a"), mustGet(c, "b")}
	}
	var sides []*py.Dict[string, sideFlip]
	for _, mp := range list(mustGet(m, "maps")) {
		side := py.NewDict[string, sideFlip]()
		for _, f := range list(mustGet(mp, "flips")) {
			facts := map[string]any{}
			for _, part := range []string{"changes", "cascade"} {
				for _, e := range list(get(f, part)) {
					facts[fullOf(e)] = e
				}
			}
			side.Set(pstr(mustGet(f, "label")), sideFlip{get(f, "after"), facts})
		}
		sides = append(sides, side)
	}
	for _, c := range list(mustGet(m, "changed")) {
		label := pstr(mustGet(c, "label"))
		for _, x := range repFlip(c, sides, form) {
			x.obj, x.where = base, where{kind: "flip", label: label}
			out = append(out, x)
		}
		out = append(out, repErr(list(mustGet(c, "error")), base, where{kind: "flip", label: label})...)
	}
	return out
}

// repFlip – _flip(c, sides, form): переворот в разнице карт → что правка поменяла при этом входе: значение у переворота
// до правки → после (факта в разнице нет – значение опоры, и так до базового прогона), кроме следствий отмены записи.
func repFlip(c any, sides []*py.Dict[string, sideFlip], form map[string][2]any) []*obs {
	nw := list(mustGet(c, "new"))
	own := py.NewDict[string, any]()
	for _, x := range append(slices.Clone(nw), list(mustGet(c, "gone"))...) {
		if !truthy(get(x, "cascade")) {
			if k := fullOf(x); !own.Has(k) {
				own.Set(k, x)
			}
		}
	}
	type val struct {
		x    any
		a, b any
	}
	vals := py.NewDict[string, val]()
	label := pstr(mustGet(c, "label"))
	for k, x := range own.All() {
		a, b := repValue(sides[0], label, k), repValue(sides[1], label, k)
		if a == nil || b == nil {
			base := repBase(sides, k, form)
			if a == nil {
				a = base[0]
			}
			if b == nil {
				b = base[1]
			}
		}
		if !pyEq(a, b) {
			vals.Set(k, val{x, a, b})
		}
	}
	off := [2]map[string]bool{{}, {}}
	for _, v := range vals.All() {
		key := list(mustGet(v.x, "key"))
		if !pyEq(mustGet(v.x, "kind"), "запись") || len(key) != 2 {
			continue
		}
		for i, s := range []any{v.a, v.b} {
			if strings.HasPrefix(pstr(s), "не записан") {
				off[i][pstr(key[0])] = true
			}
		}
	}
	var out []*obs
	for _, v := range vals.All() {
		var stages map[string]bool
		switch {
		case pyEq(v.b, "нет"):
			stages = minus(off[1], off[0])
		case pyEq(v.a, "нет"):
			stages = minus(off[0], off[1])
		}
		kind := pstr(mustGet(v.x, "kind"))
		if len(stages) > 0 {
			if kind == "движение" {
				continue
			}
			key := list(mustGet(v.x, "key"))
			if len(key) == 0 {
				panic(&py.Exc{Type: "IndexError", Msg: "tuple index out of range"})
			}
			if stages[pstr(key[0])] {
				continue
			}
		}
		x := obsOf(v.x, "", where{})
		x.a, x.b = v.a, v.b
		x.old = true
		for _, n := range nw {
			if pyEq(n, v.x) {
				x.old = false
				break
			}
		}
		out = append(out, x)
	}
	return out
}

// repValue – _value(side, label, k): значение факта k у переворота одной стороны – из его разницы, иначе у опоры; nil –
// как у базового.
func repValue(side *py.Dict[string, sideFlip], label any, k string) any {
	for label != nil {
		s, ok := side.Get(pstr(label))
		if !ok {
			return nil
		}
		if f, ok := s.facts[k]; ok {
			return mustGet(f, "b")
		}
		label = s.after
	}
	return nil
}

// repBase – _base(sides, k, form): значение факта k у базового прогона до и после правки.
func repBase(sides []*py.Dict[string, sideFlip], k string, form map[string][2]any) [2]any {
	if v, ok := form[k]; ok {
		return v
	}
	for _, first := range []bool{true, false} {
		for _, side := range sides {
			for _, s := range side.All() {
				f, ok := s.facts[k]
				if !ok {
					continue
				}
				var cond bool
				if first {
					cond = !truthy(s.after)
				} else {
					other, ok := side.Get(pstr(s.after))
					_, has := other.facts[k]
					cond = s.after == nil || !ok || !has
				}
				if cond {
					a := mustGet(f, "a")
					return [2]any{a, a}
				}
			}
		}
	}
	return [2]any{nil, nil}
}

// repErr – _error(error, obj, where): сбой прогона изменением.
func repErr(e []any, obj string, w where) []*obs {
	if pyEq(e[0], e[1]) {
		return nil
	}
	return []*obs{{kind: "сбой", key: []any{}, a: repCut(e[0]), b: repCut(e[1]), at: "", obj: obj, where: w}}
}

func repCut(v any) string {
	if !truthy(v) {
		return "нет"
	}
	s := pstr(v)
	if py.Len(s) <= repError {
		return s
	}
	return py.Slice(s, 0, repError) + "..."
}

// itemKey – ключ пункта: (объект в нижнем регистре, вид, ключ без этапа строками).
type itemKey struct {
	obj, kind string
	key       []string
}

func (k itemKey) enc() string {
	return string(canon.Encode([]any{k.obj, k.kind, strs(k.key)}))
}

// normKey – _norm(x): ключ изменения без этапа.
func normKey(x *obs) (string, []string) {
	key := x.key
	if Staged[x.kind] && len(key) > 0 {
		key = key[1:]
	}
	out := make([]string, len(key))
	for i, k := range key {
		out[i] = pstr(k)
	}
	return x.kind, out
}

func repStages(kind string, xs []*obs) []string {
	var out []string
	if !Staged[kind] {
		return nil
	}
	for _, x := range xs {
		if len(x.key) > 0 {
			out = append(out, pstr(x.key[0]))
		}
	}
	return uniq(out)
}

func repLibOf(x *obs) bool {
	return (strings.HasSuffix(pstr(x.a), "?") || strings.HasSuffix(pstr(x.b), "?")) &&
		(x.at == "библиотека" || strings.HasSuffix(x.at, "→ библ."))
}

// repItemsT – пункты: ключ → изменения в порядке появления.
type repItemsT struct {
	keys []itemKey
	xs   map[string][]*obs
}

func (it *repItemsT) of(k itemKey) []*obs { return it.xs[k.enc()] }

// ReportMarkdown – markdown(title, base, d, touched, m): отчёт агенту. d – разница сценария формы (Compare) и
// d["impact"], touched – правка и что исполнил сценарий формы, m – разница карт (check) или nil.
func ReportMarkdown(title, base string, d canon.Obj, touched *Touched, m canon.Obj) string {
	imp, _ := get(d, "impact").(canon.Obj)
	ctxs := list(get(imp, "contexts"))
	items := &repItemsT{xs: map[string][]*obs{}}
	// (base.Ext) исключение в переименованной процедуре – не изменение (ext_raise_rename.go); итог вызова процедуры
	// правки – когда больше ничего не видно (ext_callout.go)
	for _, x := range extObsCallOut(extRenamedObs(observations(base, d, m)), touched) {
		kind, key := normKey(x)
		k := itemKey{py.Lower(x.obj), kind, key}
		e := k.enc()
		if _, ok := items.xs[e]; !ok {
			items.keys = append(items.keys, k)
		}
		items.xs[e] = append(items.xs[e], x)
	}
	// пункты, которые различаются только последним элементом ключа и видны с теми же значениями в тех же прогонах, –
	// один пункт со списком
	merged := py.NewDict[string, []itemKey]()
	for _, k := range items.keys {
		sig := "k" + k.enc()
		if len(k.key) > 0 {
			xs := items.of(k)
			var vs []string
			for _, x := range xs {
				vs = append(vs, string(canon.Encode([]any{x.a, x.b, x.where.key()})))
			}
			slices.Sort(vs)
			sig = "s" + string(canon.Encode([]any{k.obj, k.kind, strs(k.key[:len(k.key)-1]),
				strs(repStages(k.kind, xs)), strs(slices.Compact(vs))}))
			if extFormMerge(k) { // (base.Ext) элементы формы с тем же изменением – одним пунктом, ext_report.go
				sig = extFormSig(k, repStages(k.kind, xs), slices.Compact(vs))
			} else if extMoveMerge(k) { // (base.Ext) операции и поля регистра – одним пунктом, ext_report.go
				sig = extMoveSig(k, repStages(k.kind, xs), slices.Compact(vs), xs)
			}
		}
		ks, _ := merged.Get(sig)
		merged.Set(sig, append(ks, k))
	}
	groups := merged.Values()
	orderOf := func(kind string) int {
		i := slices.Index(repOrder, kind)
		if i < 0 {
			panic(&py.Exc{Type: "ValueError", Msg: "tuple.index(x): x not in tuple"})
		}
		return i
	}
	slices.SortStableFunc(groups, func(a, b []itemKey) int {
		if c := orderOf(a[0].kind) - orderOf(b[0].kind); c != 0 {
			return c
		}
		if c := len(items.of(b[0])) - len(items.of(a[0])); c != 0 {
			return c
		}
		if c := strings.Compare(a[0].obj, b[0].obj); c != 0 {
			return c
		}
		if c := strings.Compare(a[0].kind, b[0].kind); c != 0 {
			return c
		}
		return slices.Compare(a[0].key, b[0].key)
	})
	var lib, main [][]itemKey
	for _, ks := range groups {
		all := true
		for _, k := range ks {
			for _, x := range items.of(k) {
				all = all && repLibOf(x) && !extLibOwn(x, touched) && !extLibObjAttr(x) // (base.Ext) ext_report.go
			}
		}
		if all {
			lib = append(lib, ks)
		} else {
			main = append(main, ks)
		}
	}
	out := []string{"# " + title, "", repCoverage(touched, ctxs, m), ""}
	if len(main) > 0 {
		out = append(out, "## Что правка меняет – "+strconv.Itoa(len(main)), repTask, repLegend)
		// (base.Ext) ext_reach.go, ext_basis.go, ext_formwit.go
		for _, k := range []string{"variant", "basis", "form", "direct", "witness"} {
			if slices.ContainsFunc(list(get(d, "ext_forms")), func(f any) bool { // пояснение – если есть его пункты
				e := list(mustGet(f, "error"))
				return pyEq(get(f, "kind"), k) && (len(list(mustGet(f, "changes"))) > 0 || (e[0] == nil) != (e[1] == nil))
			}) {
				out = append(out, map[string]string{"variant": ExtVariantNote, "basis": ExtBasisNote,
					"form": ExtReachNote, "direct": ExtDirectNote, "witness": ExtFormWitNote}[k])
			}
		}
		seen := map[string]int{} // одни и те же места у нескольких пунктов – один раз
		for i, ks := range head(main, repItems) {
			n := i + 1
			hd, wh, read := repItem(n, ks, items, ctxs, imp)
			first := n
			if len(wh) > 0 {
				k := string(canon.Encode(strs(wh)))
				if f, ok := seen[k]; ok {
					first = f
				} else {
					seen[k] = n
				}
			}
			out = append(out, hd)
			if first == n {
				out = append(out, wh...)
			} else {
				out = append(out, "   - где – как в пункте "+strconv.Itoa(first))
			}
			out = append(out, read...)
		}
		if tail := extTail(main, items); tail != nil { // (base.Ext) хвост – строкой пункта, ext_report.go
			out = append(out, tail...)
		} else if len(main) > repItems {
			out = append(out, "Ещё изменений "+strconv.Itoa(len(main)-repItems)+" – в данных проверки.")
		}
	} else if len(lib) == 0 {
		out = append(out, "Поведение не изменилось ни в одном прогоне.")
	} else {
		out = append(out, "Поведение своего кода не изменилось ни в одном прогоне.")
	}
	if len(lib) > 0 {
		out = append(out, "", "## В библиотеке при некоторых данных – "+strconv.Itoa(len(lib)),
			"Исключения и действия кода библиотеки, которые после правки случаются или нет только при некоторых "+
				"данных (исполнитель их не вычислил), – скорее путь исполнителя, чем поведение; где – в данных "+
				"проверки.")
		for _, ks := range head(lib, repLib) {
			out = append(out, "- "+repHead(ks, items))
		}
		if len(lib) > repLib {
			out = append(out, "- ещё "+strconv.Itoa(len(lib)-repLib))
		}
	}
	if dead := list(get(imp, "dead")); len(dead) > 0 { // (base.Ext) ext_dead.go
		out = append(out, "", "## Новая процедура без вызова – "+strconv.Itoa(len(dead)), ExtDeadNote)
		for _, x := range dead {
			out = append(out, "- "+pstr(x))
		}
	}
	if cs := list(get(imp, "const")); len(cs) > 0 { // (base.Ext) ext_const.go
		out = append(out, "", "## Условие с постоянным результатом – "+strconv.Itoa(len(cs)), ExtConstNote)
		for _, x := range cs {
			out = append(out, "- "+pstr(x))
		}
	}
	out = append(out, repPaths(ctxs)...)
	out = append(out, extFormPaths(d, touched)...) // (base.Ext) ext_formpath.go
	out = append(out, repWitness(imp, touched, m)...)
	if len(ctxs) > 0 { // места вне формы без изменений – к сверке по коду
		shown := map[string]int{}
		bases := map[string]bool{}
		for _, c := range ctxs {
			if ImpChanged(c) {
				for _, s := range list(mustGet(c, "sites")) {
					shown[ImpSiteKey(s)] = 0
				}
			}
			bases[string(canon.Encode(mustGet(mustGet(c, "spec"), "base")))] = true
		}
		out = append(out, ImpUnchanged(ctxs, ImpRootsOf(get(imp, "roots")), shown, len(bases) > 1)...)
	}
	out = append(out, repUnchecked(d, touched, imp, m)...)
	var same []string
	form := false
	for _, ks := range items.keys {
		for _, x := range items.of(ks) {
			form = form || x.where.kind == "form"
		}
	}
	if !form {
		same = append(same, "сценарий формы")
	}
	if len(m) > 0 && truthy(mustGet(m, "same")) {
		same = append(same, "переворотов "+pstr(mustGet(m, "same")))
	}
	if len(same) > 0 {
		out = append(out, "", "Без изменений: "+strings.Join(same, ", ")+".")
	}
	return strings.Join(out, "\n") + "\n"
}

// repHit – _hit: процедуры правки, которые исполнил хоть один прогон.
func repHit(touched *Touched, ctxs []any, m canon.Obj) map[Proc]bool {
	hit := map[Proc]bool{}
	for p := range touched.Ran {
		hit[p] = true
	}
	add := func(h any) {
		x := list(h)
		hit[Proc{pstr(x[0]), pstr(x[1])}] = true
	}
	for _, c := range ctxs {
		for _, h := range list(mustGet(c, "hit")) {
			add(h)
		}
	}
	for _, kv := range objOf(get(m, "hit")) {
		for _, h := range list(kv.V) {
			add(h)
		}
	}
	return hit
}

// repCoverage – _coverage: где исполнилась правка – изменённые процедуры и прогоны, которые их исполнили.
func repCoverage(touched *Touched, ctxs []any, m canon.Obj) string {
	var names []Proc
	for p, ns := range touched.Edited.All() {
		for _, n := range ns {
			names = append(names, Proc{p, n})
		}
	}
	hit := repHit(touched, ctxs, m)
	inRan := map[Proc]bool{}
	nHit := 0
	for _, x := range names {
		if touched.Ran[x] {
			inRan[x] = true
		}
		if hit[x] {
			nHit++
		}
	}
	parts := []string{"сценарий формы – " + strconv.Itoa(len(inRan))}
	if len(m) > 0 {
		parts = append(parts, "прогонов карты – "+strconv.Itoa(len(objOf(mustGet(m, "hit"))))+" из "+
			pstr(mustGet(m, "runs")))
	}
	var own, over []any
	for _, c := range ctxs {
		if truthy(get(c, "over")) {
			over = append(over, c)
		} else {
			own = append(own, c)
		}
	}
	for _, x := range []struct {
		name string
		cs   []any
	}{{"контекстов вне формы", own}, {"при переворотах", over}} {
		if len(x.cs) == 0 {
			continue
		}
		n := 0
		for _, c := range x.cs {
			if truthy(mustGet(c, "hit")) {
				n++
			}
		}
		parts = append(parts, x.name+" – "+strconv.Itoa(n)+" из "+strconv.Itoa(len(x.cs)))
	}
	rest := false
	for _, c := range ctxs {
		rest = rest || !truthy(mustGet(c, "hit"))
	}
	if len(m) > 0 && len(objOf(mustGet(m, "hit"))) < toInt(mustGet(m, "runs")) {
		rest = true
	}
	out := "Изменённых процедур " + strconv.Itoa(len(names)) + ", исполнены " + strconv.Itoa(nHit) + ": " +
		strings.Join(parts, ", ") + "."
	if rest {
		out += " Остальные прогоны до изменённых процедур не доходят."
	}
	return out
}

// repHead – _head(ks, items): заголовок пункта – объект, вид, ключ (у склеенных – последние элементы списком), этапы,
// «было → стало» (одно у всех прогонов), адреса, «только вне формы».
func repHead(ks []itemKey, items *repItemsT) string {
	var xs []*obs
	for _, k := range ks {
		xs = append(xs, items.of(k)...)
	}
	kind, key := ks[0].kind, ks[0].key
	if len(ks) > 1 && extFormMerge(ks[0]) { // (base.Ext) ext_report.go
		key = extFormKey(ks)
	} else if len(ks) > 1 && extMoveMerge(ks[0]) {
		key = extMoveKey(ks, items)
	} else if len(ks) > 1 {
		var lasts []string
		for _, k := range ks {
			lasts = append(lasts, k.key[len(k.key)-1])
		}
		key = append(slices.Clone(key[:len(key)-1]), strings.Join(lasts, ", "))
	}
	stages := repStages(kind, xs)
	var ats []string
	for _, x := range xs {
		if x.at == "" {
			continue
		}
		if x.old || pyEq(x.b, "нет") {
			ats = append(ats, "до: "+x.at)
		} else {
			ats = append(ats, x.at)
		}
	}
	ats = uniq(ats)
	values := map[string]bool{}
	for _, x := range items.of(ks[0]) {
		values[string(canon.Encode([]any{x.a, x.b}))] = true
	}
	var parts []string
	for _, s := range key {
		if s != "" {
			parts = append(parts, s)
		}
	}
	hd := strings.TrimRightFunc(xs[0].obj+": "+kind+" "+strings.Join(parts, " · "), py.IsSpace)
	if len(stages) > 0 {
		hd += " (" + strings.Join(stages, ", ") + ")"
	}
	if v, mixed := extMoveValue(ks, items); len(ks) > 1 && extMoveMerge(ks[0]) && mixed { // (base.Ext) ext_report.go
		hd += ": " + v
	} else if len(values) == 1 {
		hd += ": " + pstr(xs[0].a) + " → " + pstr(xs[0].b)
	}
	if len(ats) > 0 {
		hd += " (" + strings.Join(head(ats, 2), "; ")
		if len(ats) > 2 {
			hd += "; ещё " + strconv.Itoa(len(ats)-2)
		}
		hd += ")"
	}
	onlyCtx := true
	for _, x := range xs {
		onlyCtx = onlyCtx && x.where.kind == "ctx"
	}
	if onlyCtx {
		hd += " – только вне формы"
	}
	return hd
}

// repShortW – _short(w): где видно коротко.
func repShortW(w where) string {
	if w.kind == "form" {
		return "сценарий формы"
	}
	if w.kind == "ext" { // (base.Ext) форма, которую исполнитель открыл сам, ext_reach.go
		return w.label
	}
	return repShortLabel(w.label)
}

func repShortLabel(l string) string {
	if strings.HasPrefix(l, "при ") {
		return l
	}
	return "при " + l
}

// repItem – _item(n, ks, items, ctxs, imp): заголовок, где видно (по значениям «было → стало»), кто читает.
func repItem(n int, ks []itemKey, items *repItemsT, ctxs []any, imp canon.Obj) (string, []string, []string) {
	xs := items.of(ks[0])
	type valWs struct {
		a, b any
		ws   []where
	}
	values := py.NewDict[string, *valWs]()
	for _, x := range xs {
		k := string(canon.Encode([]any{x.a, x.b}))
		v, ok := values.Get(k)
		if !ok {
			v = &valWs{a: x.a, b: x.b}
			values.Set(k, v)
		}
		v.ws = append(v.ws, x.where)
	}
	one := values.Len() == 1
	var out []string
	for _, v := range head(values.Values(), repValues) {
		pre := ""
		if !one {
			pre = pstr(v.a) + " → " + pstr(v.b) + ": "
		}
		var short []string
		for _, w := range v.ws {
			if w.kind != "ctx" {
				short = append(short, repShortW(w))
			}
		}
		if short = uniq(short); len(short) > 0 {
			line := "   - " + pre + strings.Join(head(short, repShort), "; ")
			if len(short) > repShort {
				line += "; ещё " + strconv.Itoa(len(short)-repShort)
			}
			out = append(out, line)
		}
		// одно место при разных входах – одной строкой; у исхода записи места в транзакции – первыми
		same := py.NewDict[int, []any]()
		seenI := map[int]bool{}
		for _, w := range v.ws {
			if w.kind != "ctx" || seenI[w.i] {
				continue
			}
			seenI[w.i] = true
			of := w.i
			if x := get(ctxs[w.i], "of"); x != nil {
				of = toInt(x)
			}
			cs, _ := same.Get(of)
			same.Set(of, append(cs, ctxs[w.i]))
		}
		ctx := same.Values()
		notTx := func(cs []any) bool {
			if !repOutcome[ks[0].kind] {
				return false
			}
			for _, s := range list(mustGet(cs[0], "sites")) {
				if truthy(get(s, "tx")) {
					return false
				}
			}
			return true
		}
		slices.SortStableFunc(ctx, func(a, b []any) int { return b2i(notTx(a)) - b2i(notTx(b)) })
		for _, cs := range head(ctx, repWhere) {
			out = append(out, "   - "+pre+repContext(cs, imp))
		}
		if len(ctx) > repWhere {
			out = append(out, "   - "+pre+"ещё мест вне формы "+strconv.Itoa(len(ctx)-repWhere))
		}
	}
	if values.Len() > repValues {
		out = append(out, "   - ещё значений "+strconv.Itoa(values.Len()-repValues))
	}
	keys := make([]itemKey, len(ks))
	copy(keys, ks)
	read := repReaders(xs[0].obj, keys, list(get(imp, "readers")))
	var rd []string
	if read != "" {
		rd = []string{"   - " + read}
	}
	return strconv.Itoa(n) + ". " + repHead(ks, items), out, rd
}

var repDataRe = pyre.MustCompile(`данные ([^→]+?)(?= →|$)`, 0)

// repLabel – _label(label): подпись контекста без объекта; список данных – первые repData имён.
func repLabel(label string) string {
	_, after, _ := strings.Cut(label, ": ")
	s, _ := repDataRe.SubFunc(after, func(m *pyre.Match) string {
		var names []string
		for _, x := range strings.Split(m.Group(1), ", ") {
			names = append(names, py.Strip(x))
		}
		return "данные " + joinMore(names, repData)
	}, 0)
	return s
}

// repContext – _context(cs, imp): контекст вне формы строкой – при каких входах переворотов, подпись, места.
func repContext(cs []any, imp canon.Obj) string {
	c := cs[0]
	roots := objOf(get(imp, "roots"))
	var overs []string
	own := false
	for _, x := range cs {
		if o := get(x, "over"); truthy(o) {
			overs = append(overs, repShortLabel(pstr(o)))
		} else {
			own = true
		}
	}
	overs = uniq(overs)
	when := strings.Join(head(overs, repShort), "; ")
	if len(overs) > repShort {
		when += "; ещё " + strconv.Itoa(len(overs)-repShort)
	}
	if own {
		when += " и на своих данных"
	}
	sites := list(mustGet(c, "sites"))
	var places []string
	for _, s := range head(sites, repSites) {
		var rs []string
		if v, ok := roots.Get(pstr(mustGet(s, "file")) + "#" + pstr(mustGet(s, "proc"))); ok {
			for _, r := range list(v) {
				rs = append(rs, pstr(r))
			}
		}
		places = append(places, ImpPlace(s, rs))
	}
	out := "вне формы"
	if len(overs) > 0 {
		out += " " + when
	}
	out += ": " + repLabel(pstr(mustGet(c, "label"))) + " – " + strings.Join(places, "; ")
	if len(sites) > repSites {
		out += "; ещё мест " + strconv.Itoa(len(sites)-repSites)
	}
	return out
}

// repReaders – _readers(obj, keys, readers): кто читает изменённые поля пункта – места по группам, наружу – первым,
// до repRead мест, остальное – числом.
func repReaders(obj string, keys []itemKey, readers []any) string {
	want := map[string]bool{}
	for _, k := range keys {
		var ent, field string
		key := k.key
		switch {
		case k.kind == "реквизит" && len(key) > 1 && key[0] == "объект":
			ent, field = obj, key[1]
		case k.kind == "строки" && len(key) > 0:
			ent, field = obj, key[0]
		case k.kind == "движение" && len(key) > 2 && key[2] != "":
			ent, field = key[0], key[2]
		default:
			continue
		}
		want[py.Lower(ent+"."+field)] = true
		want[py.Lower(ent+" (весь объект)")] = true
	}
	var places []any
	total := 0
	for _, r := range readers {
		if want[py.Lower(pstr(mustGet(r, "field")))] {
			places = append(places, list(mustGet(r, "places"))...)
			total += toInt(mustGet(r, "total"))
		}
	}
	if len(places) == 0 {
		return ""
	}
	var parts []string
	left := repRead
	for _, g := range ImpGroups {
		var ps []any
		for _, p := range places {
			if pyEq(mustGet(p, "group"), g) {
				ps = append(ps, p)
			}
		}
		if len(ps) == 0 {
			continue
		}
		shown := head(ps, left)
		left = max(0, left-len(ps))
		part := g + " " + strconv.Itoa(len(ps))
		if len(shown) > 0 {
			var rs []string
			for _, p := range shown {
				rs = append(rs, repReader(p))
			}
			part += " – " + strings.Join(rs, "; ")
			if len(ps) > len(shown) {
				part += "; ещё " + strconv.Itoa(len(ps)-len(shown))
			}
		}
		parts = append(parts, part)
	}
	out := "кто читает (мест " + strconv.Itoa(total)
	if total > len(places) {
		out += ", разобраны " + strconv.Itoa(len(places))
	}
	if roles := ImpRoleCounts(places); roles != "" {
		out += ": " + roles
	}
	return out + ", прочитать руками): " + strings.Join(parts, " · ")
}

func repReader(p any) string {
	if s := pstr(mustGet(p, "proc")); strings.HasPrefix(s, "в составе плана обмена") {
		return s
	}
	return ImpReader(p)
}

// repPaths – _paths(ctxs): путь кода, который правка поменяла вне формы без факта поведения; текст запроса – всегда.
func repPaths(ctxs []any) []string {
	got := py.NewDict[string, []string]()
	for _, c := range ctxs {
		for _, x := range list(get(c, "path")) {
			if truthy(mustGet(c, "changes")) && !pyEq(get(x, "kind"), "запрос") {
				continue
			}
			label := pstr(mustGet(c, "label"))
			if o := get(c, "over"); truthy(o) {
				label = repShortLabel(pstr(o)) + ": " + label
			}
			t := pstr(mustGet(x, "text"))
			ls, _ := got.Get(t)
			got.Set(t, append(ls, label))
		}
	}
	if got.Len() == 0 {
		return nil
	}
	out := []string{"", "## Путь кода изменился вне формы – " + strconv.Itoa(got.Len()),
		"Поведение здесь исполнитель не видит (запись другого объекта, свой набор записей) – прочитать руками."}
	i := 0
	for text, labels := range got.All() {
		if i == repItems {
			break
		}
		i++
		line := "- " + text + " – " + labels[0]
		if len(labels) > 1 {
			line += "; ещё контекстов " + strconv.Itoa(len(labels)-1)
		}
		out = append(out, line)
	}
	if got.Len() > repItems {
		out = append(out, "- ещё "+strconv.Itoa(got.Len()-repItems))
	}
	return out
}

// repWitness – _witness(imp, touched, m): перебор значений правки; у находки – сколько прогонов исполнили её
// процедуру.
func repWitness(imp canon.Obj, touched *Touched, m canon.Obj) []string {
	hits := map[Proc]int{}
	for p := range touched.Ran {
		hits[p]++
	}
	add := func(h any) {
		x := list(h)
		hits[Proc{pstr(x[0]), pstr(x[1])}]++
	}
	for _, c := range list(get(imp, "contexts")) {
		for _, h := range list(mustGet(c, "hit")) {
			add(h)
		}
	}
	for _, kv := range objOf(get(m, "hit")) {
		for _, h := range list(kv.V) {
			add(h)
		}
	}
	lines := ImpWitnessLines(list(get(imp, "witness")), hits)
	if len(lines) == 0 {
		return nil
	}
	return append([]string{"", "## Перебор значений правки – " + strconv.Itoa(len(lines)), ImpWitnessNote}, lines...)
}

// repUnchecked – _unchecked: не проверено – правка без прогонов, места без типа и удаление, контексты сверх предела,
// бюджет исполнителя в сценарии формы, перевороты только с одной стороны правки.
func repUnchecked(d canon.Obj, touched *Touched, imp canon.Obj, m canon.Obj) []string {
	hit := repHit(touched, list(get(imp, "contexts")), m)
	roots := map[string][]string{}
	for _, u := range list(get(imp, "unreached")) {
		var rs []string
		for _, r := range list(mustGet(u, "roots")) {
			rs = append(rs, pstr(r))
		}
		roots[pstr(mustGet(u, "proc"))] = rs
	}
	var out []string
	for p, ns := range touched.Edited.All() {
		for _, n := range ns {
			if hit[Proc{p, n}] {
				continue
			}
			s := ImpShort(p, nil) + "." + n
			line := "- правку " + s + " не исполнил ни один прогон"
			if rs := roots[s]; len(rs) > 0 {
				line += "; вызывают: " + strings.Join(head(rs, 4), ", ")
			}
			out = append(out, line)
		}
	}
	if len(imp) > 0 {
		for _, x := range ImpUnchecked(imp) {
			out = append(out, "- "+x)
		}
	}
	if c := get(imp, "capped"); truthy(c) {
		out = append(out, "- контексты вне формы сверх предела не исполнены: "+pstr(c))
	}
	for _, f := range list(get(d, "ext_forms")) { // (base.Ext) форма, которая не исполнилась, ext_reach.go
		if e := list(mustGet(f, "error")); e[0] != nil && e[1] != nil && !pyEq(get(f, "kind"), "variant") &&
			!pyEq(get(f, "kind"), "basis") {
			out = append(out, "- "+pstr(mustGet(f, "label"))+" не исполнилась: "+repCut(e[1]))
		}
	}
	for _, x := range list(get(d, "ext_pp")) { // (base.Ext) правка под #Если другого контекста – ext_pp_hidden.go
		out = append(out, "- правку "+ImpShort(pstr(mustGet(x, "path")), nil)+"."+pstr(mustGet(x, "proc"))+
			" исполнитель не исполняет: она под «"+pstr(mustGet(x, "dir"))+"», а исполняется код сервера и тонкого "+
			"клиента")
	}
	if nz := list(get(d, "noise")); len(nz) > 0 {
		out = append(out, "- сценарий формы: процедур вне бюджета исполнителя в одном из прогонов "+
			strconv.Itoa(len(nz))+" – что они меняют, не видно")
	}
	for _, x := range [][2]string{{"only_b", "только после"}, {"only_a", "только до"}} {
		if len(m) == 0 {
			break
		}
		xs := list(mustGet(m, x[0]))
		if len(xs) == 0 {
			continue
		}
		var parts []string
		for _, lk := range head(xs, repShort) {
			y := list(lk)
			if truthy(y[1]) {
				parts = append(parts, pstr(y[0])+" (изменений "+pstr(y[1])+")")
			} else {
				parts = append(parts, pstr(y[0]))
			}
		}
		line := "- перевороты " + x[1] + " правки – сравнить не с чем: " + strings.Join(parts, "; ")
		if len(xs) > repShort {
			line += "; ещё " + strconv.Itoa(len(xs)-repShort)
		}
		out = append(out, line)
	}
	if len(imp) > 0 {
		for _, x := range ImpBlind {
			out = append(out, "- "+x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return append([]string{"", "## Не проверено – " + strconv.Itoa(len(out))}, out...)
}
