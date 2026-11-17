// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/attrlane.py
//
// Лента реквизита 1Yes.Flow – из поиска по коду (FindAttr) и слоёв логики сценария случая (LogicBuild): шаги, где 1С
// ставит значение и где читает его при «Записать» и «Провести», кто читает дальше, что в случае можно задать; «как
// читает» – вход модели и проверка ответа (вызов – service/flow_attr). Вход – значения JSON (D или canon.Obj).
package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- лента реквизита ----------

const laFan = 6 // читателей в веере ленты – не больше, остальные – числом (полный список – в панели)

var laEmpty = []string{"", "не заполнено", "пустая ссылка", "пусто", "неопределено"}

// laGen – _GEN: вид основания в родительном падеже.
var laGen = map[string]string{"Документ": "документа", "Справочник": "справочника", "БизнесПроцесс": "бизнес-процесса",
	"Задача": "задачи"}

var (
	reLaField = pyre.MustCompile(`«([^»]+)»\s+\S+\s+«([^»]+)»`, 0)
	reLaID    = pyre.MustCompile(`\s*\[?([ro]\d+)`, 0)
	reLaWord  = pyre.MustCompile(`[\wЁё]+`, 0)
	reLaBad   = pyre.MustCompile(`(?i)\b(сейчас|при некоторых данных|пример\w*|программ\w*|процедур\w*|функци\w*|фрагмент\w*)\b`, 0)
)

var laBranches = []string{"yes", "no"}

// laColEvents – _COL_EVENTS: события объекта, где читают колонку табличной части: фаза ленты, событие узла, метка
// точки входа writers, заголовок.
var laColEvents = [][4]string{{"write", "BeforeWrite", "перед записью", "Перед записью"},
	{"write", "OnWrite", "при записи", "При записи"},
	{"post", "FillCheckProcessing", "проверка заполнения", "Обработка проверки заполнения"},
	{"post", "Posting", "проведение", "Обработка проведения"}}

// laEffects – (f.get(b) or {}).get("effects") or ().
func laEffects(f any, b string) []any {
	return jlist(orList(jget(orDict(jget(f, b)), "effects")))
}

// laDirect – _direct: развилка сама про реквизит – условие его читает или ход ветки его ставит.
func laDirect(f any, aid string) bool {
	if pyIn(aid, orList(jget(f, "reads"))) {
		return true
	}
	for _, b := range laBranches {
		for _, e := range laEffects(f, b) {
			if isStr(jget(e, "node"), aid) || pyIn(aid, orList(jget(e, "from"))) {
				return true
			}
		}
	}
	return false
}

// laRelated – _related: развилка про реквизит – сама или он среди узлов её ветки.
func laRelated(f any, aid string) bool {
	if laDirect(f, aid) {
		return true
	}
	for _, b := range laBranches {
		if pyIn(aid, orList(jget(orDict(jget(f, b)), "nodes"))) {
			return true
		}
	}
	return false
}

// laHas – _has: часть условия про реквизит.
func laHas(c any, aid string) bool {
	if pyIn("op", c) {
		for _, x := range jlist(must(c, "items")) {
			if laHas(x, aid) {
				return true
			}
		}
		return false
	}
	return isStr(jget(c, "id"), aid)
}

// laAttrFirst – _attr_first: условие из частей – часть про реквизит ленты первой.
func laAttrFirst(expr any, aid string) any {
	if !isDict(expr) || !pyIn("op", expr) {
		return expr
	}
	rank := func(c any) int {
		if !pyIn("op", c) {
			if isStr(jget(c, "id"), aid) {
				rel := jget(c, "rel")
				if !isStr(rel, "пусто") && !isStr(rel, "заполнено") {
					return 0
				}
				return 1
			}
			return 2
		}
		if laHas(c, aid) {
			return 1
		}
		return 2
	}
	items := slicesClone(jlist(must(expr, "items")))
	ranks := make([]int, len(items))
	for i, c := range items {
		ranks[i] = rank(c)
	}
	idx := make([]int, len(items))
	for i := range idx {
		idx[i] = i
	}
	stableSortBy(idx, func(i int) int { return ranks[i] })
	sorted := make([]any, len(items))
	for i, k := range idx {
		sorted[i] = items[k]
	}
	out := copyD(expr)
	out.Set("items", sorted)
	return out
}

// stableSortBy – sorted(key=...) по целому ключу: порядок равных – как был.
func stableSortBy(idx []int, key func(int) int) {
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && key(idx[j]) < key(idx[j-1]); j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
}

// laKey – ключ словаря Python по id развилки (None – отдельно).
func laKey(v any) string {
	if v == nil {
		return "\x00none"
	}
	return dictKey(v)
}

// laOnly – _only: развилки шага про реквизит и их родители; у родителя, который сам не про реквизит, – без его ходов.
func laOnly(forks []any, aid string) []any {
	by := map[string]any{}
	for _, f := range forks {
		by[laKey(must(f, "id"))] = f
	}
	parent := func(f any) any {
		p, ok := by[laKey(jget(orDict(jget(f, "parent")), "fork"))]
		if !ok {
			return nil
		}
		return p
	}
	direct := map[string]bool{}
	for _, f := range forks {
		if laDirect(f, aid) {
			direct[laKey(must(f, "id"))] = true
		}
	}
	below := map[string]bool{} // развилки, под которыми есть своя
	for _, f := range forks {
		if direct[laKey(must(f, "id"))] {
			up := parent(f)
			for truthy(up) && !below[laKey(must(up, "id"))] {
				below[laKey(must(up, "id"))] = true
				up = parent(up)
			}
		}
	}
	own := map[string]bool{}
	for k := range direct {
		own[k] = true
	}
	for _, f := range forks {
		if k := laKey(must(f, "id")); !below[k] && laRelated(f, aid) {
			own[k] = true
		}
	}
	keep := map[string]bool{}
	for _, f := range forks {
		if own[laKey(must(f, "id"))] {
			for x := f; truthy(x) && !keep[laKey(must(x, "id"))]; x = parent(x) {
				keep[laKey(must(x, "id"))] = true
			}
		}
	}
	out := []any{}
	for _, f := range forks {
		k := laKey(must(f, "id"))
		if !keep[k] {
			continue
		}
		if !own[k] {
			g := copyD(f)
			for _, b := range laBranches {
				if br := jget(f, b); isDict(br) {
					nb := copyD(br)
					nb.Set("effects", []any{})
					g.Set(b, nb)
				}
			}
			f = g
		} else if e := jget(f, "expr"); truthy(e) {
			g := copyD(f)
			g.Set("expr", laAttrFirst(e, aid))
			f = g
		}
		out = append(out, f)
	}
	return out
}

// EmptyText – empty_text: значение словами – пустое («не заполнено», «пустая ссылка»).
func EmptyText(v any) bool {
	if v == nil {
		return true
	}
	s := py.Lower(py.Strip(pyStr(v)))
	for _, x := range laEmpty {
		if s == x {
			return true
		}
	}
	return false
}

// Clearing – clearing: ветка развилки, которая очищает реквизит aid → "yes" | "no" | "" (нет такой или очищают обе).
func Clearing(f any, aid string) string {
	var hits []string
	for _, b := range laBranches {
		for _, e := range laEffects(f, b) {
			if isStr(jget(e, "kind"), "fill") && isStr(jget(e, "node"), aid) && isStr(jget(e, "how"), "пусто") {
				hits = append(hits, b)
				break
			}
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// lowerFirst – s[:1].lower() + s[1:].
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return py.Lower(string(r[0])) + string(r[1:])
}

// laWhen – _when: условие, при котором выполняется ветка b развилки f, словами.
func laWhen(f any, b string) string {
	x := orDict(jget(f, "expr"))
	yes := b == "yes"
	k := jget(x, "k")
	if (isStr(k, "attr") || isStr(k, "opt")) && truthy(jget(x, "f")) {
		fx := pyStr(must(x, "f"))
		name := "опция «" + fx + "»"
		if isStr(must(x, "k"), "attr") {
			name = lowerFirst(fx)
		}
		rel := jget(x, "rel")
		not := func(c bool) string {
			if c == yes {
				return ""
			}
			return "не "
		}
		if (isStr(rel, "=") || isStr(rel, "≠")) && truthy(jget(x, "v")) {
			var vs []string
			for _, v := range jlist(must(x, "v")) {
				vs = append(vs, pyStr(v))
			}
			return name + " " + not(isStr(rel, "=")) + strings.Join(vs, " или ")
		}
		if isStr(rel, "да") || isStr(rel, "нет") {
			if isStr(must(x, "k"), "opt") {
				return not(isStr(rel, "да")) + name
			}
			yn := "нет"
			if isStr(rel, "да") == yes {
				yn = "да"
			}
			return "«" + fx + "» – " + yn
		}
		if isStr(rel, "пусто") || isStr(rel, "заполнено") {
			w := "заполнен"
			if isStr(rel, "пусто") == yes {
				w = "не заполнен"
			}
			return name + " " + w
		}
	}
	text := orEmpty(jget(f, "full"))
	if !truthy(text) {
		text = orEmpty(jget(f, "text"))
	}
	if yes {
		return pyStr(text)
	}
	return "не выполнено «" + pyStr(text) + "»"
}

// laClears – _clears: шаг очищает реквизит при условии – словами (фраза, условие, выполнилась ли очистка); ok=false –
// None.
func laClears(forks []any, aid string) (say, when string, done, ok bool) {
	for _, f := range forks {
		if b := Clearing(f, aid); b != "" {
			when := laWhen(f, b)
			want := "нет"
			if b == "yes" {
				want = "да"
			}
			return "Очищает, если " + when, when, isStr(jget(f, "result"), want), true
		}
	}
	return "", "", false, false
}

// laTakenFill – _taken_fill: ход ветки, которая выполнилась и ставит реквизит (не очищает), и условие ветки словами.
func laTakenFill(forks []any, aid string) (e any, when string, ok bool) {
	for _, f := range forks {
		b := ""
		if r := jget(f, "result"); isStr(r, "да") {
			b = "yes"
		} else if isStr(r, "нет") {
			b = "no"
		}
		if b == "" {
			continue
		}
		var hit any
		for _, x := range laEffects(f, b) {
			if isStr(jget(x, "kind"), "fill") && isStr(jget(x, "node"), aid) && !isStr(jget(x, "how"), "пусто") {
				hit = x
				break
			}
		}
		if truthy(hit) {
			w := jget(f, "fact")
			s := ""
			if truthy(w) {
				s = pyStr(w)
			} else {
				s = laWhen(f, b)
			}
			return hit, lowerFirst(s), true
		}
	}
	return nil, "", false
}

// laOwnID – _own_id: событие записи самого объекта, где читают значение, – ключ фразы модели.
func laOwnID(a any) string {
	return "own:" + pyStr(must(a, "module")) + ":" + pyStr(must(a, "proc"))
}

// fillsFrom – e["from"].rsplit("#fills", 1)[0].
func fillsFrom(v any) string {
	s := pyStr(v)
	if i := strings.LastIndex(s, "#fills"); i >= 0 {
		return s[:i]
	}
	return s
}

// RibbonIn – необязательные аргументы ribbon (nil – None).
type RibbonIn struct {
	Write, Post         any
	Case                string
	How, Entered, Given any
	Keep                any
	Computed            bool
	Proc                any
}

// Ribbon – ribbon: лента реквизита для случая in.Case (static – FindAttr, Write и Post – слои логики сценария
// случая: Write – с шагами открытия) → {version, attr, case, cases, steps, value?, ask?, readers, more, all, notes}.
func Ribbon(schema, static any, in RibbonIn) D {
	kase := in.Case
	root := pyStr(must(schema, "root"))
	name := pyStr(must(must(static, "attr"), "name"))
	table := jget(must(static, "attr"), "table") // колонка табличной части (FindAttr – findColumn)
	aid := root + ".Attribute." + name
	if truthy(table) {
		aid = root + ".TabularSection." + pyStr(table) + ".Attribute." + name
	}
	cases := must(static, "cases")
	var cur any
	for _, c := range jlist(cases) {
		if isStr(must(c, "id"), kase) {
			cur = c
			break
		}
		hit := false
		for _, m := range jlist(orList(jget(c, "menu"))) {
			if isStr(must(m, "id"), kase) {
				hit = true
				break
			}
		}
		if hit {
			cur = c
			break
		}
	}
	steps := []any{}
	var value any
	notes := slicesClone(jlist(orList(jget(static, "notes"))))
	own := map[string][]any{} // чтения в событиях записи самого объекта (по коду) – к шагу события
	for _, r := range jlist(must(static, "readers")) {
		if truthy(must(r, "own")) {
			for _, a := range jlist(must(r, "at")) {
				if ev := stageEvent[pyStr(must(a, "proc"))]; ev != "" {
					k := root + "#event." + ev
					own[k] = append(own[k], a)
				}
			}
		}
	}
	how := orDict(in.How)
	curGet := func(k string) any {
		if cur == nil {
			return nil
		}
		return jget(cur, k)
	}
	if truthy(in.Write) || in.Proc != nil {
		write := in.Write
		if in.Proc != nil {
			// случай «Обработкой»: откуда значение – шаги обработки на ленте и «Обработка заполнения» созданного объекта
			steps = slicesClone(jlist(must(in.Proc, "steps")))
			value = jget(in.Proc, "value")
		} else {
			// где ставят: шаги открытия, которые значение поставили или проверяют условием; очистка в событиях записи
			// – не «где ставят»: шаг – в «Записать»
			later := map[string]bool{}
			for _, s := range jlist(orList(jget(orDict(jget(write, "diagram")), "steps"))) {
				later[laKey(must(s, "id"))] = true
			}
			var fill any
			for _, e := range jlist(must(write, "edges")) {
				if isStr(must(e, "kind"), "fills") && isStr(must(e, "to"), aid) &&
					!(EmptyText(jget(e, "label")) && later[fillsFrom(must(e, "from"))]) {
					fill = e
					break
				}
			}
			var eidFill any
			if fill != nil {
				eidFill = fillsFrom(must(fill, "from"))
			}
			nodes := map[string]any{}
			for _, n := range append(slicesClone(jlist(must(schema, "nodes"))), jlist(must(write, "nodes"))...) {
				nodes[laKey(must(n, "id"))] = n
			}
			opened := jlist(orList(jget(orDict(jget(write, "open")), "steps")))
			made := jget(orDict(jget(write, "made")), name)
			// откуда значение узлом схемы: у ввода на основании – документ основания, у ввода пользователя – форма
			bt, bn := "", ""
			if strings.HasPrefix(kase, "basis:") {
				_, rest, _ := strings.Cut(kase, ":")
				bt, bn, _ = strings.Cut(rest, ".")
			}
			var src any
			if bn != "" {
				en, ok := source.RuTypes.Get(bt)
				if !ok {
					en = bt
				}
				if _, ok := nodes[en+"."+bn]; ok {
					src = en + "." + bn
				}
			}
			if in.Entered != nil {
				// ввёл пользователь: шаг – «При изменении» его поля, значение – введённое
				el := jget(in.Entered, "element")
				first := name
				if truthy(el) {
					first = pyStr(el)
				}
				ends := []string{": " + py.Lower(first)}
				if name != first {
					ends = append(ends, ": "+py.Lower(name))
				}
				var chg any
				for _, s := range opened {
					id := py.Lower(pyStr(must(s, "id")))
					for _, e := range ends {
						if strings.HasSuffix(id, e) {
							chg = s
							break
						}
					}
					if chg != nil {
						break
					}
				}
				if chg != nil {
					eidFill = must(chg, "id")
					fill = newD("label", must(in.Entered, "value"), "how", jget(in.Entered, "how"))
					src = jget(in.Entered, "from")
					c := copyD(chg)
					c.Set("title", "Ввод в поле")
					c.Set("of", "форма")
					opened = []any{c}
				}
			} else if eidFill == nil && made != nil {
				// ввод на основании, копия: заполнение ставит значение, журнал этого не пишет – шаг заполнения
				var fstep any
				for _, s := range opened {
					id := pyStr(must(s, "id"))
					if strings.HasSuffix(id, "#event.Filling") || strings.HasSuffix(id, "#event.OnCopy") {
						fstep = s
						break
					}
				}
				if fstep != nil {
					eidFill = must(fstep, "id")
				} else {
					eidFill = root + "#case." + kase
				}
				fill = newD("label", made)
				if fstep == nil {
					title := curGet("title")
					if !truthy(title) {
						title = kase
					}
					opened = append([]any{newD("id", eidFill, "title", title, "of", "объект", "state", "on",
						"does", newD(), "forks", []any{})}, opened...)
				}
			}
			if truthy(eidFill) {
				has := false
				for _, s := range opened {
					if pyEq(must(s, "id"), eidFill) {
						has = true
						break
					}
				}
				if !has {
					title := jget(orDict(nodes[laKey(eidFill)]), "title")
					if !truthy(title) {
						title = eidFill
					}
					opened = append([]any{newD("id", eidFill, "title", title, "of", "объект", "state", "on",
						"does", newD(), "forks", []any{})}, opened...)
				}
			}
			for _, st := range opened {
				stForks := jlist(orList(jget(st, "forks")))
				forks := laOnly(stForks, aid)
				isFill := pyEq(must(st, "id"), eidFill)
				if !isFill && len(forks) == 0 {
					continue
				}
				item := copyD(st)
				item.Set("phase", "set")
				item.Set("forks", forks)
				if isFill {
					value = jget(fill, "label")
					how_ := jget(fill, "how")
					field := ""
					if truthy(made) && in.Entered == nil && (!pyEq(made, value) || !truthy(how_)) {
						// после заполнения в поле другое: значение – что стало, чем – колонка запроса словами
						value = made
						var words any
						for _, w := range jlist(orList(curGet("where"))) {
							if truthy(jget(w, "words")) {
								words = must(w, "words")
								break
							}
						}
						m := reLaField.FullMatch(strOr(words))
						if m != nil {
							field = "«" + m.Group(1) + "»"
							g, ok := laGen[bt]
							if !ok {
								g = "документа"
							}
							how_ = "из реквизита " + field + " " + g + " «" + m.Group(2) + "»"
						} else if truthy(words) {
							how_ = words
						} else if kase == "copy" {
							how_ = "как у исходного"
						} else {
							how_ = nil
						}
					}
					// чем – по ходу ветки, которая выполнилась: что поставлено и при каком условии
					var taken any
					takenWhen := ""
					hasTaken := false
					if in.Entered == nil {
						taken, takenWhen, hasTaken = laTakenFill(stForks, aid)
					}
					if hasTaken && !truthy(how_) {
						how_ = "если " + takenWhen
					}
					fd := newD("value", value)
					if truthy(how_) {
						fd.Set("how", how_)
					}
					if hasTaken && truthy(jget(taken, "how")) {
						fd.Set("when", takenWhen)
						fd.Set("set", must(taken, "how"))
					}
					if isStr(jget(fill, "state"), "maybe") {
						fd.Set("maybe", true)
					}
					// основание поле не перенесло (пусто) – и откуда не говорим
					if truthy(src) && !EmptyText(value) {
						fd.Set("from", src)
					}
					if field != "" && truthy(src) && !EmptyText(value) {
						fd.Set("field", field)
					}
					item.Set("fill", fd)
				}
				hasSet := false
				for _, x := range steps {
					if isStr(must(x, "phase"), "set") {
						hasSet = true
						break
					}
				}
				if !hasSet {
					item.Set("where", orList(curGet("where")))
				}
				steps = append(steps, item)
			}
		}
		seen := map[string]bool{}
		for _, pl := range []struct {
			phase string
			layer any
		}{{"write", write}, {"post", in.Post}} {
			layer := orDict(pl.layer)
			// шаг записи или проведения, который сам ставит значение (fill – что стало и чем)
			sets := map[string]any{}
			for _, e := range jlist(orList(jget(layer, "edges"))) {
				if isStr(must(e, "kind"), "fills") && isStr(must(e, "to"), aid) {
					sets[fillsFrom(must(e, "from"))] = e
				}
			}
			for _, st := range jlist(orList(jget(orDict(jget(layer, "diagram")), "steps"))) {
				sid := laKey(must(st, "id"))
				if seen[sid] {
					continue
				}
				forks := laOnly(jlist(orList(jget(st, "forks"))), aid)
				reads := own[pyStr(must(st, "id"))]
				put := sets[pyStr(must(st, "id"))]
				if len(forks) == 0 && len(reads) == 0 && !truthy(put) {
					continue
				}
				seen[sid] = true
				// что 1С делает со значением в этом событии – словами модели; шаг, который только очищает, –
				// «Очищает, если ...»
				var say any
				for _, a := range reads {
					if v := jget(how, laOwnID(a)); truthy(v) {
						say = v
						break
					}
				}
				clrSay, clrWhen, _, clr := laClears(forks, aid)
				if clr && !truthy(say) {
					say = newD("text", clrSay)
				}
				var putHow any
				if truthy(put) {
					putHow = jget(put, "how")
				}
				if truthy(put) && clr && EmptyText(jget(put, "label")) {
					putHow = clrWhen
				}
				item := copyD(st)
				item.Set("phase", pl.phase)
				item.Set("forks", forks)
				if len(reads) > 0 {
					item.Set("reads", slicesClone(reads))
				}
				if truthy(say) {
					item.Set("say", say)
				}
				if truthy(put) {
					fd := newD("value", jget(put, "label"))
					if truthy(putHow) {
						fd.Set("how", putHow)
					}
					item.Set("fill", fd)
				}
				steps = append(steps, item)
			}
		}
	} else if truthy(cur) {
		var sub any
		for _, m := range jlist(orList(jget(cur, "menu"))) {
			if isStr(must(m, "id"), kase) {
				sub = m
				break
			}
		}
		title, where := must(cur, "title"), jget(cur, "where")
		if sub != nil {
			title = must(sub, "title")
			if w := jget(sub, "where"); truthy(w) {
				where = w
			}
		}
		steps = append(steps, newD("id", root+"#case."+kase, "title", title, "of", "объект",
			"state", "maybe", "phase", "set", "forks", []any{}, "where", orList(where)))
		notes = append(notes, "этот случай ещё не исполняется: показано место в коде")
	}
	readers := jlist(must(static, "readers"))
	mine := map[int]bool{} // читатели, которые стали шагом события колонки (по месту в списке)
	if truthy(table) {
		// колонка: «Записать» и «Провести» – свои события объекта, которые её читают (по коду: модуль объекта и
		// процедуры менеджера, до которых доходит событие), – шагом события с местами чтения; в веер они не идут
		kind, oname, _ := strings.Cut(root, ".")
		for _, ce := range laColEvents {
			phase, ev, label, ttl := ce[0], ce[1], ce[2], ce[3]
			var rs []int
			for i, r := range readers {
				if !isStr(must(r, "type"), kind) || !isStr(must(r, "name"), oname) {
					continue
				}
				hit := slices.ContainsFunc(jlist(orList(jget(r, "events"))), func(x any) bool { return pyEq(x, label) })
				if !hit && truthy(must(r, "own")) {
					hit = slices.ContainsFunc(jlist(must(r, "at")), func(a any) bool {
						return stageEvent[pyStr(must(a, "proc"))] == ev
					})
				}
				if hit {
					rs = append(rs, i)
				}
			}
			if len(rs) == 0 {
				continue
			}
			var say any
			for _, i := range rs {
				mine[i] = true
			}
			for _, i := range rs {
				if got := jget(how, ReaderID(readers[i])); truthy(got) {
					say = got
					break
				}
			}
			reads := []any{}
			for _, i := range rs {
				reads = append(reads, jlist(must(readers[i], "at"))...)
			}
			d := newD("id", root+"#event."+ev, "title", ttl, "of", "объект", "state", "on", "phase", phase,
				"forks", []any{}, "reads", reads[:min(len(reads), 8)])
			if say != nil {
				d.Set("say", say)
			}
			steps = append(steps, d)
		}
	}
	fan := []any{}
	for i, r := range readers {
		if truthy(must(r, "own")) || mine[i] {
			continue
		}
		id := ReaderID(r)
		d := copyD(r)
		d.Set("id", id)
		for _, kv := range dictItems(orDict(jget(how, id))) {
			d.Set(kv.K, kv.V)
		}
		fan = append(fan, d)
	}
	given := orDict(in.Given)
	vals := map[string]any{}
	for _, nv := range jlist(orList(jget(given, "values"))) {
		p := jlist(nv)
		if len(p) != 2 {
			py.Throw("ValueError", "not enough values to unpack (expected 2, got "+itoa(len(p))+")")
		}
		vals[py.Lower(pyStr(p[0]))] = p[1]
	}
	valOf := func(k string) any {
		if v, ok := vals[py.Lower(k)]; ok {
			return v
		}
		return ""
	}
	assumed := orDict(jget(given, "assume"))
	title := pyStr(must(must(static, "attr"), "title"))
	ask := []any{}
	askHas := func(f func(a any) bool) bool {
		for _, a := range ask {
			if f(a) {
				return true
			}
		}
		return false
	}
	if truthy(table) {
		// колонка: что задать в случае – позже (значения по строкам даёт исполнение обработки)
	} else if kase == "copy" || kase == "input" || kase == "create" && !in.Computed {
		t := title
		switch kase {
		case "copy":
			t = "«" + title + "» у исходного"
		case "input":
			t = "Что ввели в «" + title + "»"
		}
		ask = append(ask, newD("id", "values:"+name, "kind", "values", "name", name, "title", t, "value", valOf(name)))
	} else if strings.HasPrefix(kase, "basis:") {
		for _, w := range jlist(orList(curGet("where"))) {
			key := jget(w, "key")
			if truthy(key) && !askHas(func(a any) bool { return pyEq(must(a, "name"), must(w, "key")) }) {
				k := pyStr(must(w, "key"))
				t := jget(w, "words")
				if !truthy(t) {
					t = must(w, "key")
				}
				ask = append(ask, newD("id", "assume:"+k, "kind", "assume", "name", must(w, "key"), "title", t,
					"value", jgetOr(assumed, k, "")))
			}
		}
	}
	// поля условий, при которых 1С значение не очищает: поменял – видно, что 1С значение сотрёт
	titles := map[string]any{}
	for _, n := range jlist(must(schema, "nodes")) {
		titles[laKey(must(n, "id"))] = jget(n, "title")
	}
	for _, x := range jlist(orList(in.Keep)) {
		p := jlist(x)
		if len(p) != 3 {
			py.Throw("ValueError", "not enough values to unpack (expected 3, got "+itoa(len(p))+")")
		}
		n := pyStr(p[0])
		if askHas(func(a any) bool { return py.Lower(pyStr(must(a, "name"))) == py.Lower(n) }) {
			continue
		}
		t := titles[laKey(p[2])]
		if !truthy(t) {
			t = n
		}
		tt := pyStr(t)
		if kase == "copy" {
			tt = "«" + tt + "» у исходного"
		}
		ask = append(ask, newD("id", "values:"+n, "kind", "values", "name", n, "title", tt, "value", valOf(n)))
	}
	oattr := newD("id", aid, "name", name, "title", must(must(static, "attr"), "title"))
	if truthy(table) {
		oattr.Set("table", table)
		oattr.Set("table_title", jget(must(static, "attr"), "table_title"))
	}
	out := newD("version", int64(AttrsVersion), "attr", oattr, "case", kase, "cases", cases, "steps", steps)
	if truthy(value) {
		out.Set("value", value)
	}
	if len(ask) > 0 {
		out.Set("ask", ask)
	}
	out.Set("readers", fan[:min(len(fan), laFan)])
	out.Set("more", int64(max(0, len(fan)-laFan)))
	out.Set("all", fan)
	out.Set("notes", notes)
	return out
}

// ---------- «как читает» словами модели (вызов – service/flow_attr) ----------

// ExplainAttrVersion – EXPLAIN_VERSION.
const ExplainAttrVersion = 3

const laExplainReaders = 12 // читателей во входе модели – не больше (веер и панель)

// ExplainAttrSchema – EXPLAIN_SCHEMA: ответ модели «как читает».
var ExplainAttrSchema = canon.O("type", "object", "additionalProperties", false, "required", []any{"items"},
	"properties", canon.O("items", canon.O("type", "array", "items", canon.O(
		"type", "object", "additionalProperties", false, "required", []any{"id", "text", "when"},
		"properties", canon.O("id", canon.O("type", "string"), "text", canon.O("type", "string"),
			"when", canon.O("type", "string"))))))

// ExplainAttrSystem – EXPLAIN_SYSTEM.
const ExplainAttrSystem = "Ты объясняешь аналитику 1С, что конфигурация делает со значением реквизита документа.\n" +
	"Аналитик знает 1С (реквизит, регистр, проведение, обработка), код не читает.\n" +
	"\n" +
	"На входе: документ и реквизит, затем места, где его значение читают: у каждого – id, объект, процедура, кто его\n" +
	"запускает и фрагмент кода (номер строки и текст). [rN] – чужой код (другие объекты, общие модули); [oN] – события\n" +
	"самого документа при записи и проведении (перед записью, проверка заполнения, проведение).\n" +
	"\n" +
	"Для каждого id в квадратных скобках – ровно один ответ с тем же id (r1, r2, \u2026, o1, o2, \u2026), даже если мест у него\n" +
	"несколько:\n" +
	"- text – одна короткая фраза (до 12 слов), что 1С делает с этим значением здесь, словами аналитика: «этапы начинаются\n" +
	"  не раньше этой даты», «спецификация строки – версия, которая действует на эту дату», «материалы нужны к этой дате,\n" +
	"  если этап не запланирован»; у [oN] – что проверяет или куда кладёт: «если позже «Желаемой даты выпуска» в строках,\n" +
	"  1С не запишет заказ», «запоминает прежнее значение, чтобы заметить, что его поменяли». Без кода, имён процедур и\n" +
	"  переменных, без слов о том, как это найдено;\n" +
	"- when – условие, при котором так, если фрагмент его показывает (функциональная опция, константа, вид операции):\n" +
	"  «при методике «Планирование с учетом ресурсных ограничений»»; нет условия или его не видно – пустая строка.\n" +
	"\n" +
	"Называй вещи полностью: «регистр сведений «Структура заказа»», «реквизит «Желаемая дата выпуска»». Не пиши «сейчас»,\n" +
	"«при некоторых данных», «пример», «программа». Не додумывай: если по фрагменту не понять, что делается со значением,\n" +
	"text – «читает значение» и что видно (куда кладёт, с чем сравнивает)."

// laSnip – a.get("snip") or [[a["line"], a["code"]]].
func laSnip(a any) [][2]any {
	var out [][2]any
	s := jget(a, "snip")
	if !truthy(s) {
		return [][2]any{{must(a, "line"), must(a, "code")}}
	}
	for _, x := range jlist(s) {
		p := jlist(x)
		if len(p) != 2 {
			py.Throw("ValueError", "not enough values to unpack (expected 2, got "+itoa(len(p))+")")
		}
		out = append(out, [2]any{p[0], p[1]})
	}
	return out
}

// ExplainAttrInput – explain_input: вход модели «как читает» → system, user, ids (rN | oN → id читателя | ключ
// события). names – {имя реквизита: как на форме} самого объекта.
func ExplainAttrInput(static any, names *py.Dict[string, string]) (string, string, *py.Dict[string, string]) {
	attr := must(static, "attr")
	var items []any
	for _, r := range jlist(must(static, "readers")) {
		if !truthy(must(r, "own")) {
			items = append(items, r)
		}
	}
	items = items[:min(len(items), laExplainReaders)]
	ids := py.NewDict[string, string]()
	parts := []string{"Реквизит «" + pyStr(must(attr, "title")) + "» (" + pyStr(must(attr, "name")) + ")."}
	place := func(a any) {
		s := "  " + pyStr(must(a, "module")) + ", процедура " + pyStr(must(a, "proc"))
		if v := jget(a, "via"); truthy(v) {
			s += ", через " + pyStr(v)
		}
		parts = append(parts, s)
		for _, kt := range laSnip(a) {
			parts = append(parts, "    "+pyStr(kt[0])+": "+pyStr(kt[1]))
		}
	}
	for i, r := range items {
		rid := "r" + itoa(i+1)
		ids.Set(rid, ReaderID(r))
		s := "\n[" + rid + "] " + pyStr(must(r, "title")) + " – " + pyStr(must(r, "type")) + "." + pyStr(must(r, "name"))
		if e := jget(r, "entries"); truthy(e) {
			es := jlist(e)
			var xs []string
			for _, x := range es[:min(len(es), 3)] {
				xs = append(xs, pyStr(x))
			}
			s += "; запускают: " + strings.Join(xs, "; ")
		}
		parts = append(parts, s)
		at := jlist(must(r, "at"))
		for _, a := range at[:min(len(at), 2)] {
			place(a)
		}
	}
	var ownKeys []string
	own := map[string][]any{}
	for _, r := range jlist(must(static, "readers")) {
		if !truthy(must(r, "own")) {
			continue
		}
		for _, a := range jlist(must(r, "at")) {
			if stageEvent[pyStr(must(a, "proc"))] != "" {
				k := laOwnID(a)
				if _, ok := own[k]; !ok {
					ownKeys = append(ownKeys, k)
				}
				own[k] = append(own[k], a)
			}
		}
	}
	seen := map[string]bool{}
	for i, key := range ownKeys[:min(len(ownKeys), laExplainReaders)] {
		places := own[key]
		oid := "o" + itoa(i+1)
		ids.Set(oid, key)
		parts = append(parts, "\n["+oid+"] событие «"+pyStr(must(places[0], "proc"))+"» самого документа")
		for _, a := range places[:min(len(places), 3)] {
			place(a)
			for _, kt := range laSnip(a) {
				for _, w := range reLaWord.FindAll(pyStr(kt[1])) {
					seen[w] = true
				}
			}
		}
	}
	var known []string
	if names != nil {
		for n, t := range names.All() {
			if seen[n] && t != "" && t != n {
				known = append(known, n+" – «"+t+"»")
			}
		}
	}
	if len(known) > 0 {
		parts = append(parts, "\nРеквизиты документа в этих местах – как они названы на форме: "+strings.Join(known, "; "))
	}
	return ExplainAttrSystem, strings.Join(parts, "\n"), ids
}

// ExplainAttrCheck – explain_check: ответ модели → {id читателя: {text, when?}}: чужие id и пустое – прочь,
// служебные слова – фраза не берётся.
func ExplainAttrCheck(answer any, ids *py.Dict[string, string]) D {
	out := newD()
	for _, x := range jlist(orList(jget(orDict(answer), "items"))) {
		rid := ""
		if m := reLaID.Match(strOr(jget(x, "id"))); m != nil {
			rid, _ = ids.Get(m.Group(1))
		}
		if out.Has(rid) {
			continue
		}
		text := strings.TrimRight(py.Strip(strOr(jget(x, "text"))), ".")
		if rid == "" || text == "" || reLaBad.Search(text) != nil {
			continue
		}
		when := strings.TrimRight(py.Strip(strOr(jget(x, "when"))), ".")
		d := newD("text", text)
		if when != "" && reLaBad.Search(when) == nil {
			d.Set("when", when)
		}
		out.Set(rid, d)
	}
	return out
}
