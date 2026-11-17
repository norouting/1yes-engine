// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/compare.py, engine/reference/shotmerge.py (_under)
//
// Сверка формы «как есть» с эталоном form-shot по слоям: видимость, тексты, раскладка. Эталон – документ режима после
// shotmerge (структура из клиента тестирования и места на кадрах из UI Automation); наша форма – «как есть» с входами
// эталона, места наших элементов по именам отдаёт компилятор (CompileForm с trace). Сопоставление – по имени элемента
// из Form.xml, колонки таблиц – по заголовку, кнопки панели – по тексту. Раскладка – по структуре и долям ширины, не
// по пикселям. Строка расхождения: {"layer", "kind", "name", "title", "c1", "ours", "note", "frame"}.
package forms

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// CompareLayers – LAYERS: слои сверки по порядку.
var CompareLayers = []string{"видимость", "тексты", "раскладка"}

const (
	cmpTolX     = 0.08 // положение и ширина элемента: доля ширины содержимого формы
	cmpTolLabel = 0.05 // колонка подписей: доля ширины содержимого формы
	cmpTolCol   = 0.08 // ширина колонки таблицы: доля ширины таблицы
	cmpGap      = 64   // между формами холста сверки
)

var (
	cmpLeafNodes = []string{"text", "input", "checkbox", "radio", "segmentTabs", "comment", "link", "table", "image",
		"primaryAction", "secondaryAction"}
	// порядок видов расхождений в таблице: сначала худшее
	cmpKinds = map[string][]string{
		"видимость": {"ложное скрытие", "лишнее", "у нас свёрнуто", "у нас не текущая страница", "не рисуем",
			"только в 1С", "только у нас", "не вычислено"},
		"тексты": {"заголовок формы", "подпись", "надпись", "страница", "группа", "колонка", "кнопка", "порядок кнопок",
			"кнопки таблицы", "значение", "подсказка «?»"},
		"раскладка": {"ряд", "порядок", "положение", "ширина", "колонка подписей", "подпись сверху", "группа", "свёрнута",
			"закладки", "текущая страница", "колонки таблицы", "высота таблицы"},
	}
	cmpBarViews = []string{"Командная панель"}

	reCmpDocField = pyre.MustCompile(`<[^<>]+>`, 0)
	reCmpInside   = pyre.MustCompile(`внутри скрытого «(.+)»`, 0)
	reCmpVSpace   = pyre.MustCompile(`[\s  ]+`, 0)
	reCmpVEmpty   = pyre.MustCompile(`[\s.:]*`, 0)
	reCmpMoved    = pyre.MustCompile(`в «Еще»: (.+)$`, 0)
)

func cmpRow(layer, kind string, name, title, c1, ours, note, frame any) D {
	return newD("layer", layer, "kind", kind, "name", or(name, ""), "title", or(title, ""), "c1", c1, "ours", ours,
		"note", note, "frame", frame)
}

func cmpN(s any) string { return ShotNorm(s) }

func cmpPct(v float64) string { return strconv.Itoa(int(math.RoundToEven(100*v))) + "%" }

// cmpAt – r[i] прямоугольника: не список – TypeError, как у Python.
func cmpAt(r any, i int) any {
	switch r.(type) {
	case L, []any, Tuple:
		return at(r, i)
	}
	py.Throw("TypeError", "'"+typeName(r)+"' object is not subscriptable")
	return nil
}

// cf – r[i] числом.
func cf(r any, i int) float64 { return num(cmpAt(r, i)).V }

// cmpUnion – _union: охват прямоугольников с площадью; нет таких – nil.
func cmpUnion(rects []any) any {
	var rs []any
	for _, r := range rects {
		if truthy(r) && cf(r, 2) > 0 && cf(r, 3) > 0 {
			rs = append(rs, r)
		}
	}
	if len(rs) == 0 {
		return nil
	}
	x0, y0 := num(cmpAt(rs[0], 0)), num(cmpAt(rs[0], 1))
	x1 := num(cmpAt(rs[0], 0)).Add(num(cmpAt(rs[0], 2)))
	y1 := num(cmpAt(rs[0], 1)).Add(num(cmpAt(rs[0], 3)))
	for _, r := range rs[1:] {
		if v := num(cmpAt(r, 0)); v.V < x0.V {
			x0 = v
		}
		if v := num(cmpAt(r, 1)); v.V < y0.V {
			y0 = v
		}
		if v := num(cmpAt(r, 0)).Add(num(cmpAt(r, 2))); v.V > x1.V {
			x1 = v
		}
		if v := num(cmpAt(r, 1)).Add(num(cmpAt(r, 3))); v.V > y1.V {
			y1 = v
		}
	}
	return newL(x0.Any(), y0.Any(), x1.Sub(x0).Any(), y1.Sub(y0).Any())
}

// dHas – k in d для ключа любого вида (ключи наших словарей – строки).
func dHas(d D, k any) bool {
	s, ok := k.(string)
	return ok && d != nil && d.Has(s)
}

// dAt – d.get(k) для ключа любого вида.
func dAt(d D, k any) any {
	s, ok := k.(string)
	if !ok || d == nil {
		return nil
	}
	v, _ := d.Get(s)
	return v
}

// ---------- наша форма ----------

// OursItems – ours_items: наши элементы по именам: {"kind", "item", "parent" (имя ближайшего именованного предка),
// "why" – почему не нарисован при открытии: page – не текущая страница без закладок, folded – в свёрнутой группе;
// None – нарисован}.
func OursItems(spec D) D {
	out := newD()
	var walk func(lst, parent, why any)
	walk = func(lst, parent, why any) {
		for _, x := range sgIter(lst) {
			it := asD(x)
			k := KindOf(it)
			name := get(it, "name")
			if truthy(name) {
				out.Set(sgKey(name), newD("kind", k, "item", it, "parent", parent, "why", why))
			}
			own := or(name, parent)
			switch k {
			case "pages":
				for i, p := range sgIter(idx(it, "pages")) {
					pw := why
					if !truthy(pw) {
						pw = nil
						if truthy(get(it, "switch")) && !pyEq(i, getOr(it, "active", 0)) {
							pw = "page"
						}
					}
					if truthy(get(p, "name")) {
						out.Set(sgKey(idx(p, "name")), newD("kind", "page", "item", p, "parent", own, "why", pw,
							"index", i, "of", it))
					}
					walk(getOr(p, "items", newL()), or(get(p, "name"), own), pw)
				}
			case "group":
				w := why
				if !truthy(w) {
					w = nil
					if truthy(get(it, "collapsed")) {
						w = "folded"
					}
				}
				walk(getOr(it, "items", newL()), own, w)
			default:
				for _, key := range []string{"row", "col"} {
					if it.Has(key) {
						walk(idx(it, key), own, why)
					}
				}
			}
		}
	}
	walk(getOr(spec, "body", newL()), nil, nil)
	walk(getOr(spec, "footer", newL()), nil, nil)
	return out
}

// cmpLabel – _our_label: (подпись, показана ли) нашего поля; ok=false – у элемента нет подписи.
func cmpLabel(o any) (any, bool, bool) {
	it, k := asD(idx(o, "item")), idx(o, "kind")
	switch {
	case strIn(k, []string{"field", "check", "radio", "memo"}):
		return or(get(it, k.(string)), ""), !truthy(get(it, "nolabel")), true
	case pyEq(k, "row"):
		row := getOr(it, "row", newL())
		if len(sgIter(row)) == 2 && has(at(idx(it, "row"), 0), "label") && has(at(idx(it, "row"), 1), "link") {
			return idx(at(idx(it, "row"), 0), "label"), true, true
		}
	case pyEq(k, "link"):
		return "", false, true
	}
	return nil, false, false
}

// cmpValue – _our_value: что показывает наш элемент (текст, подсказка ли); ok=false – ничего.
func cmpValue(o any) (any, bool, bool) {
	it, k := asD(idx(o, "item")), idx(o, "kind")
	if pyEq(k, "memo") && reCmpDocField.FullMatch(pyStr(or(get(it, "value"), ""))) != nil {
		return nil, false, false // поле документа (табличный, HTML ...): у нас рамка с видом документа
	}
	switch {
	case strIn(k, []string{"field", "memo"}):
		v := pyStr(or(get(it, "value"), ""))
		if v == "" && truthy(get(it, "placeholder")) {
			return idx(it, "placeholder"), true, true
		}
		return v, false, true
	case pyEq(k, "check"):
		if truthy(get(it, "value")) {
			return "Да", false, true
		}
		return "Нет", false, true
	case pyEq(k, "radio"):
		v := getOr(it, "value", 0)
		opts := or(get(it, "options"), newL())
		if isInt(v) {
			if n := num(v).V; n >= 0 && int(n) < len(sgIter(opts)) {
				return at(opts, int(n)), false, true
			}
		}
		return "", false, true
	case pyEq(k, "row") && truthy(get(it, "row")):
		all := true
		for _, x := range sgIter(idx(it, "row")) {
			if !has(x, "label") && !has(x, "link") {
				all = false
				break
			}
		}
		if all {
			var ps []string
			for _, x := range sgIter(idx(it, "row")) {
				ps = append(ps, sgRe2(or(or(get(x, "label"), get(x, "link")), ""), len(ps)))
			}
			return strings.Join(ps, " "), false, true
		}
	}
	switch {
	case pyEq(k, "link"):
		return idx(it, "link"), false, true
	case pyEq(k, "label"):
		return idx(it, "label"), false, true
	}
	return nil, false, false
}

// sgRe2 – элемент i для str.join: не строка – TypeError, как у Python.
func sgRe2(v any, i int) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "sequence item "+strconv.Itoa(i)+": expected str instance, "+typeName(v)+" found")
	}
	return s
}

// joinStr – sep.join(xs) строк.
func joinStr(sep string, xs []any) string {
	ps := make([]string, len(xs))
	for i, x := range xs {
		ps[i] = sgRe2(x, i)
	}
	return strings.Join(ps, sep)
}

// cmpExtents – _extents: охват каждого нашего элемента – объединение нарисованных узлов внутри него.
func cmpExtents(trace D) map[string]any {
	ext := map[string][]any{}
	var order []string
	for _, n := range sgIter(getOr(trace, "nodes", newL())) {
		if !strIn(idx(n, "type"), cmpLeafNodes) {
			continue
		}
		for _, name := range sgIter(idx(n, "path")) {
			s := sgKey(name)
			if _, ok := ext[s]; !ok {
				order = append(order, s)
			}
			ext[s] = append(ext[s], idx(n, "rect"))
		}
	}
	out := map[string]any{}
	for _, k := range order {
		out[k] = cmpUnion(ext[k])
	}
	return out
}

// XMLNames – xml_names: имена элементов формы в Form.xml (дерево элементов и командная панель формы).
func XMLNames(texts ...string) map[string]bool {
	names := map[string]bool{}
	for _, text := range texts {
		if text == "" {
			continue
		}
		root := parseXML(text)
		for _, sec := range []string{"ChildItems", "AutoCommandBar"} {
			s := root.Find(F + sec)
			if s == nil {
				continue
			}
			for el := range s.Iter("") {
				if n, _ := el.Get("name"); n != "" && ltag(el) != "Event" {
					names[n] = true
				}
			}
		}
	}
	return names
}

// ---------- эталон ----------

// cmpRef – Ref: эталон режима – плоский список элементов (shotmerge._flatten), индекс по имени, кадры, геометрия
// содержимого.
type cmpRef struct {
	doc    D
	mode   string
	flat   []*shotRec
	by     map[string]int
	frames []any
	size   any
	x0, cw float64
}

func newCmpRef(doc D, mode string) *cmpRef {
	r := &cmpRef{doc: doc, mode: mode, flat: shotFlatten(or(get(doc, "items"), newL())), by: map[string]int{}}
	for k, rec := range r.flat {
		if n := get(rec.el, "name"); truthy(n) {
			if s, ok := n.(string); ok {
				r.by[s] = k
			}
		}
	}
	sizes := newD()
	for _, f := range sgIter(or(get(doc, "frames"), newL())) {
		if truthy(get(f, "size")) {
			r.frames = append(r.frames, idx(f, "frame"))
		}
	}
	for _, f := range sgIter(or(get(doc, "frames"), newL())) {
		if truthy(get(f, "size")) {
			sizes.Set(sgKey(idx(f, "frame")), idx(f, "size"))
		}
	}
	r.size = dAt(sizes, mode)
	if !truthy(r.size) {
		r.size = newL(0, 0)
		if sizes.Len() > 0 {
			r.size, _ = sizes.Get(sizes.Keys()[0])
		}
	}
	var xs, ys []float64
	for _, rec := range r.flat {
		ui := or(get(rec.el, "ui"), newD())
		for _, rc := range []any{get(ui, "rect"), get(ui, "label")} {
			if truthy(rc) && truthy(get(rec.el, "shown")) && truthy(get(ui, "frame")) {
				xs = append(xs, cf(rc, 0))
				ys = append(ys, cf(rc, 1))
			}
		}
	}
	if len(xs) > 0 {
		r.x0 = slices.Min(xs)
	}
	r.cw = math.Max(1, cf(r.size, 0)-2*r.x0)
	return r
}

func (r *cmpRef) el(name any) D {
	s, ok := name.(string)
	if !ok {
		return nil
	}
	if k, ok := r.by[s]; ok {
		return r.flat[k].el
	}
	return nil
}

func (r *cmpRef) has(name any) bool {
	s, ok := name.(string)
	if !ok {
		return false
	}
	_, ok = r.by[s]
	return ok
}

func (r *cmpRef) ext(el D) any {
	ui := or(get(el, "ui"), newD())
	return cmpUnion([]any{get(ui, "rect"), get(ui, "label")})
}

// shotUnder – shotmerge._under: элемент j – потомок k.
func shotUnder(flat []*shotRec, j, k int) bool {
	for p := flat[j].parent; p >= 0; p = flat[p].parent {
		if p == k {
			return true
		}
	}
	return false
}

func (r *cmpRef) under(j, k int) bool { return shotUnder(r.flat, j, k) }

// hiddenTop – ближайший предок (или сам), скрытый в 1С своей видимостью (why=visible); -1 – нет.
func (r *cmpRef) hiddenTop(k int) int {
	for k >= 0 {
		if pyEq(get(r.flat[k].el, "why"), "visible") {
			return k
		}
		k = r.flat[k].parent
	}
	return -1
}

// ---------- слой «видимость» ----------

// cmpState – _our_state: shown | page | folded | hidden | absent (в Form.xml есть, прототип не рисует) | code (нет в
// Form.xml).
func cmpState(name any, ours, hidden D, names map[string]bool) string {
	if o := dAt(ours, name); truthy(o) {
		return pyStr(or(idx(o, "why"), "shown"))
	}
	if dHas(hidden, name) {
		return "hidden"
	}
	if s, ok := name.(string); ok && names[s] {
		return "absent"
	}
	return "code"
}

// cmpTruth – _ref_truth: нарисован ли элемент в 1С (1, 0; -1 – неизвестно) и как сказать. Нет в структуре –
// решает ближайший наш предок, который есть в эталоне.
func cmpTruth(ref *cmpRef, ours D, name any) (int, string) {
	if el := ref.el(name); el != nil {
		if truthy(get(el, "shown")) {
			return 1, "нарисован"
		}
		return 0, "не нарисован (" + pyStr(get(el, "why")) + ")"
	}
	p := get(or(dAt(ours, name), newD()), "parent")
	for p != nil && !ref.has(p) {
		p = get(or(dAt(ours, p), newD()), "parent")
	}
	if p != nil && !truthy(get(ref.el(p), "shown")) {
		return 0, "не нарисован (внутри скрытого «" + pyStr(p) + "»)"
	}
	return -1, "нет в структуре"
}

func incN(d D, k any) {
	row := asD(dAt(d, k))
	row.Set("_n", jint(idx(row, "_n"))+1)
}

func cmpVisibility(ref *cmpRef, ours, hidden D, unknown any, names map[string]bool) []D {
	var rows []D
	falseHide, extra := newD(), newD() // имя → строка: вложенные – к верхнему
	nested := map[string]int{}
	unk := map[string]bool{}
	for _, u := range sgIter(or(unknown, newL())) {
		unk[sgKey(u)] = true
	}
	inUnk := func(n any) bool { s, ok := n.(string); return ok && unk[s] }
	for k, r := range ref.flat {
		el := r.el
		name := get(el, "name")
		if !truthy(name) || r.bar || r.menu || strIn(get(el, "view"), cmpBarViews) || truthy(get(el, "column")) ||
			inUnk(name) {
			continue
		}
		st := cmpState(name, ours, hidden, names)
		title := get(el, "title")
		if pyEq(title, name) {
			title = ""
		}
		note := ""
		if truthy(get(el, "shown")) {
			switch st {
			case "hidden":
				why := sgRe(dAt(hidden, name))
				if m := reCmpInside.Match(why); m != nil && falseHide.Has(m.Group(1)) {
					incN(falseHide, m.Group(1))
					continue
				}
				row := cmpRow("видимость", "ложное скрытие", name, title, "нарисован", "скрыт: "+why, note, "")
				row.Set("_n", 0)
				falseHide.Set(sgKey(name), row)
			case "page", "folded":
				kind, ours1 := "у нас свёрнуто", "в свёрнутой группе"
				if st == "page" {
					kind, ours1 = "у нас не текущая страница", "не текущая страница без закладок"
				}
				rows = append(rows, cmpRow("видимость", kind, name, title, "нарисован", ours1, note, ""))
			case "absent":
				if pyEq(get(el, "kind"), "decoration") && !truthy(title) {
					continue // пустая надпись: не видна и в 1С
				}
				if pyEq(get(el, "kind"), "button") || strIn(get(el, "view"), []string{"Подменю", "Группа кнопок",
					"Группа колонок"}) {
					continue // кнопки – слой «тексты», по тексту; группа колонок – колонки сверяются сами
				}
				rows = append(rows, cmpRow("видимость", "не рисуем", name, title,
					"нарисован ("+pyStr(or(get(el, "view"), get(el, "kind")))+")", "в прототипе нет такого элемента", note,
					""))
			case "code":
				rows = append(rows, cmpRow("видимость", "только в 1С", name, title,
					"нарисован ("+pyStr(or(get(el, "view"), get(el, "kind")))+")", "нет в Form.xml – добавлен кодом", note,
					""))
			}
		} else if strIn(get(el, "why"), []string{"visible", "parent"}) && st == "shown" {
			top := ref.hiddenTop(k)
			var tname any
			if top >= 0 {
				tname = idx(ref.flat[top].el, "name")
			}
			if top >= 0 && top != k && dHas(extra, tname) {
				incN(extra, tname)
				continue
			}
			c1 := "скрыт"
			if pyEq(get(el, "why"), "parent") && truthy(tname) {
				c1 += " (внутри скрытого «" + pyStr(tname) + "»)"
			}
			row := cmpRow("видимость", "лишнее", name, title, c1, "нарисован", note, "")
			row.Set("_n", 0)
			extra.Set(sgKey(name), row)
		}
	}
	// наши нарисованные элементы, которых клиент тестирования не видел: дети скрытого в 1С не обходятся
	for _, name := range ours.Keys() {
		o, _ := ours.Get(name)
		if ref.has(name) || truthy(idx(o, "why")) || unk[name] {
			continue
		}
		p := idx(o, "parent")
		var top any
		for p != nil {
			if ref.has(p) {
				top = p
				break
			}
			p = get(or(dAt(ours, p), newD()), "parent")
		}
		if top != nil && !truthy(get(ref.el(top), "shown")) {
			t := top
			if ht := ref.hiddenTop(ref.by[top.(string)]); ht >= 0 {
				t = idx(ref.flat[ht].el, "name")
			}
			if dHas(extra, t) {
				incN(extra, t)
				continue
			}
			if inUnk(t) { // внутри группы, видимость которой не вычислена: счётчиком у её строки
				nested[t.(string)]++
				continue
			}
			if !dHas(ours, t) {
				row := cmpRow("видимость", "лишнее", name, cmpOurTitle(o), "внутри скрытого «"+pyStr(t)+"»", "нарисован",
					"", "")
				row.Set("_n", 0)
				extra.Set(name, row)
				continue
			}
		}
		rows = append(rows, cmpRow("видимость", "только у нас", name, cmpOurTitle(o), "нет элемента в структуре",
			"нарисован ("+pyStr(idx(o, "kind"))+")", "", ""))
	}
	var out []D
	for _, d := range []D{falseHide, extra} {
		for _, k := range d.Keys() {
			v, _ := d.Get(k)
			row := asD(v)
			n := jint(idx(row, "_n"))
			row.Delete("_n")
			if n != 0 {
				note := pyStr(idx(row, "note"))
				if truthy(idx(row, "note")) {
					note += "; "
				} else {
					note = ""
				}
				row.Set("note", note+"вложенных: "+strconv.Itoa(n))
			}
			out = append(out, row)
		}
	}
	ks := make([]string, 0, len(unk))
	for k := range unk {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, name := range ks {
		el := ref.el(name)
		st := cmpState(name, ours, hidden, names)
		truth, c1 := cmpTruth(ref, ours, name)
		if truth < 0 && st != "shown" {
			continue
		}
		oursTxt := st
		switch st {
		case "shown":
			oursTxt = "нарисован (как в Form.xml)"
		case "hidden":
			oursTxt = "скрыт (как в Form.xml)"
		}
		same := truth >= 0 && (st == "shown") == (truth == 1)
		var title any = ""
		if truthy(el) {
			title = getOr(el, "title", "")
		}
		note := ""
		if same {
			note = "совпало"
		} else if n, ok := nested[name]; ok {
			note = "вложенных: " + strconv.Itoa(n)
		}
		out = append(out, cmpRow("видимость", "не вычислено", name, title, c1, oursTxt, note, ""))
	}
	return append(out, rows...)
}

func cmpOurTitle(o any) any {
	if lab, _, ok := cmpLabel(o); ok {
		return strings.TrimRight(sgStr(lab, "rstrip"), ":")
	}
	it := asD(idx(o, "item"))
	return or(or(or(or(or(get(it, "title"), get(it, "group")), get(it, "label")), get(it, "link")), get(it, "table")), "")
}

func cmpColumns(ref *cmpRef, ours, hidden D) []D {
	var rows []D
	for k, r := range ref.flat {
		el := r.el
		if !pyEq(get(el, "kind"), "table") || !truthy(get(el, "shown")) {
			continue
		}
		o := dAt(ours, idx(el, "name"))
		isTab := truthy(o) && pyEq(idx(o, "kind"), "table")
		var ourCols []any
		if isTab {
			for _, c := range sgIter(or(get(asD(idx(o, "item")), "columns"), newL())) {
				ourCols = append(ourCols, idx(c, "title"))
			}
		}
		mine := map[string]bool{}
		for _, c := range ourCols {
			mine[cmpN(c)] = true
		}
		seen := map[string]bool{}
		type lostCol struct{ name, t any }
		var lost []lostCol // колонки 1С, которым нет пары по заголовку
		for j := k + 1; j < len(ref.flat); j++ {
			c := ref.flat[j].el
			if !truthy(get(c, "column")) || ref.flat[j].parent != k && !ref.under(j, k) {
				continue
			}
			t := or(get(c, "title"), "")
			ui := or(get(el, "ui"), newD())
			drawn := truthy(or(get(el, "row"), get(ui, "columns")))
			if truthy(get(c, "shown")) {
				cn := idx(c, "name")
				if dHas(hidden, cn) && strings.Contains(sgRe(dAt(hidden, cn)), "UserVisible") && !drawn {
					continue // строк нет: нарисована ли колонка, по кадру не видно, а ТекущаяВидимость врёт
				}
				if dHas(hidden, cn) {
					rows = append(rows, cmpRow("видимость", "ложное скрытие", cn, t, "колонка видна",
						"скрыта: "+sgRe(dAt(hidden, cn)), "таблица "+pyStr(idx(el, "name")), ""))
				} else if truthy(o) && !mine[cmpN(t)] {
					lost = append(lost, lostCol{cn, t})
				} else {
					seen[cmpN(t)] = true
				}
			} else if mine[cmpN(t)] && strIn(get(c, "why"), []string{"visible", "parent"}) {
				rows = append(rows, cmpRow("видимость", "лишнее", idx(c, "name"), t, "колонка скрыта", "колонка видна",
					"таблица "+pyStr(idx(el, "name")), ""))
				seen[cmpN(t)] = true
			}
		}
		if isTab {
			known := map[string]bool{}
			for j := range ref.flat {
				if ref.under(j, k) {
					known[cmpN(get(ref.flat[j].el, "title"))] = true
				}
			}
			var extraCols []any
			for _, c := range ourCols {
				if !seen[cmpN(c)] && !known[cmpN(c)] {
					extraCols = append(extraCols, c)
				}
			}
			// колонки 1С без пары по заголовку и наши лишние – по порядку одна и та же колонка с другим заголовком
			tab := "таблица " + pyStr(idx(el, "name"))
			for i := 0; i < len(lost) && i < len(extraCols); i++ {
				rows = append(rows, cmpRow("тексты", "колонка", lost[i].name, lost[i].t, "«"+pyStr(lost[i].t)+"»",
					"«"+pyStr(extraCols[i])+"»", tab, ""))
			}
			for i := len(extraCols); i < len(lost); i++ {
				rows = append(rows, cmpRow("тексты", "колонка", lost[i].name, lost[i].t, "«"+pyStr(lost[i].t)+"»",
					"нет колонки с таким заголовком", tab, ""))
			}
			for i := len(lost); i < len(extraCols); i++ {
				rows = append(rows, cmpRow("видимость", "только у нас", "", extraCols[i], "нет колонки", "колонка видна",
					tab, ""))
			}
		}
	}
	return rows
}

// ---------- слой «тексты» ----------

// cmpDrawnTitle – _drawn_title: нарисован ли заголовок группы в 1С – в UI Automation есть такой текст, не
// сопоставленный элементам.
func cmpDrawnTitle(ref *cmpRef, title any) bool {
	t := cmpN(title)
	if t == "" {
		return false
	}
	for _, e := range sgIter(or(get(ref.doc, "extra"), newL())) {
		if strIn(idx(e, "type"), []string{"Text", "Hyperlink"}) && cmpN(idx(e, "name")) == t {
			return true
		}
	}
	return false
}

// cmpRefText – _ref_text: что показывает элемент 1С: отметка флажка, иначе отображаемый текст.
func cmpRefText(el D) any {
	ui := or(get(el, "ui"), newD())
	if pyEq(get(el, "view"), "Поле флажка") && has(ui, "checked") {
		if truthy(idx(ui, "checked")) {
			return "Да"
		}
		return "Нет"
	}
	if pyEq(get(el, "kind"), "decoration") {
		return or(get(el, "title"), "")
	}
	if t := get(el, "text"); t != nil {
		return t
	}
	return ""
}

func cmpVNorm(s any) string {
	v := py.Lower(py.Strip(reCmpVSpace.Sub(" ", pyStr(or(s, "")), 0)))
	if reCmpVEmpty.FullMatch(v) != nil { // пустая маска даты «  .  .    » – пусто
		return ""
	}
	return v
}

func cmpTexts(ref *cmpRef, ours, spec, trace D, names map[string]bool) []D {
	var rows []D
	t1, to := or(get(ref.doc, "title"), ""), or(get(spec, "title"), "")
	if cmpVNorm(t1) != cmpVNorm(to) {
		rows = append(rows, cmpRow("тексты", "заголовок формы", "", "", t1, to, "", ""))
	}
	for _, r := range ref.flat {
		el := r.el
		name := get(el, "name")
		var o any
		if truthy(name) {
			o = dAt(ours, name)
		}
		if !truthy(o) || truthy(idx(o, "why")) || !truthy(get(el, "shown")) || r.bar || r.menu ||
			truthy(get(el, "column")) {
			continue
		}
		kind, view := get(el, "kind"), get(el, "view")
		title := get(el, "title")
		if pyEq(title, name) {
			title = ""
		}
		frame := getOr(or(get(el, "ui"), newD()), "frame", "")
		switch {
		case pyEq(kind, "field"):
			if lab, shown, ok := cmpLabel(o); ok {
				shown1 := !isFalse(get(el, "title_shown"))
				c1 := "не показана"
				if shown1 {
					c1 = "«" + pyStr(get(el, "title")) + "»"
				}
				oc := "не показана"
				labOn := shown && truthy(lab)
				if labOn {
					oc = "«" + strings.TrimRight(sgStr(lab, "rstrip"), ":") + "»"
				}
				if shown1 != labOn || shown1 && cmpN(get(el, "title")) != cmpN(lab) {
					rows = append(rows, cmpRow("тексты", "подпись", name, title, c1, oc, "", frame))
				}
			}
			if val, hint, ok := cmpValue(o); ok {
				v1 := cmpRefText(el)
				if hint {
					// подсказку в пустом поле UI Automation не отдаёт: сверять можно, только если в 1С поле не пусто
					if cmpVNorm(v1) != "" {
						rows = append(rows, cmpRow("тексты", "значение", name, title, v1,
							"пусто, подсказка «"+pyStr(val)+"»", "", frame))
					}
				} else if cmpVNorm(v1) != cmpVNorm(val) {
					note := ""
					if pyEq(val, ellipsis) {
						note = "у нас значение неизвестно"
					}
					rows = append(rows, cmpRow("тексты", "значение", name, title, or(v1, "пусто"), or(val, "пусто"),
						note, frame))
				}
			}
		case pyEq(kind, "decoration") && !pyEq(view, "Картинка"):
			// у декорации без заголовка клиент тестирования отдаёт её имя
			if val, _, ok := cmpValue(o); ok && cmpVNorm(val) != cmpVNorm(title) {
				rows = append(rows, cmpRow("тексты", "надпись", name, "", title, val, "", frame))
			}
		case pyEq(view, "Страница") && pyEq(idx(o, "kind"), "page"):
			it := asD(idx(o, "item"))
			if ShotPageKey(get(el, "title")) != ShotPageKey(get(it, "title")) {
				rows = append(rows, cmpRow("тексты", "страница", name, title, or(get(el, "title"), ""),
					or(get(it, "title"), ""), "", ""))
			}
		case pyEq(view, "Обычная группа"):
			// у нас заголовок – у группы с рамкой (group) или надписью первой строкой у группы без рамки
			it := asD(idx(o, "item"))
			var oursTitle any
			if pyEq(idx(o, "kind"), "group") {
				oursTitle = get(it, "group")
			} else if pyEq(idx(o, "kind"), "col") && truthy(idx(it, "col")) && truthy(get(at(idx(it, "col"), 0),
				"group_title")) {
				oursTitle = idx(at(idx(it, "col"), 0), "label")
			}
			drawn := cmpDrawnTitle(ref, get(el, "title"))
			if truthy(oursTitle) != drawn || truthy(oursTitle) && cmpN(oursTitle) != cmpN(get(el, "title")) {
				c1, oc := "без заголовка", "без заголовка"
				if drawn {
					c1 = "заголовок «" + pyStr(get(el, "title")) + "»"
				}
				if truthy(oursTitle) {
					oc = "заголовок «" + pyStr(oursTitle) + "»"
				}
				rows = append(rows, cmpRow("тексты", "группа", name, title, c1, oc, "", ""))
			}
		}
	}
	rows = append(rows, cmpCommandBar(ref, trace, names)...)
	rows = append(rows, cmpTableBars(ref, trace)...)
	return append(rows, cmpHintMarks(ref, ours)...)
}

func cmpButtonLabel(title any) string {
	t := cmpN(title)
	if t == "справка" || t == "?" {
		return "?"
	}
	return t
}

// xt – пара (x, текст) кнопки для sorted Python: по x, при равных – по тексту.
type xt struct {
	x float64
	t any
}

func sortXT(xs []xt) []any {
	sort.SliceStable(xs, func(i, j int) bool {
		if xs[i].x != xs[j].x {
			return xs[i].x < xs[j].x
		}
		return pyStr(xs[i].t) < pyStr(xs[j].t)
	})
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x.t
	}
	return out
}

// sortByX – sorted(..., key=lambda b: b["rect"][0]).
func sortByX(bs []any) []any {
	keys := make([]float64, len(bs))
	for i, b := range bs {
		keys[i] = cf(idx(b, "rect"), 0)
	}
	ix := make([]int, len(bs))
	for i := range ix {
		ix[i] = i
	}
	sort.SliceStable(ix, func(a, b int) bool { return keys[ix[a]] < keys[ix[b]] })
	out := make([]any, len(bs))
	for i, k := range ix {
		out[i] = bs[k]
	}
	return out
}

func inStrs(xs []string, s string) bool { return slices.Contains(xs, s) }

// cmpCommandBar – _command_bar: командная панель формы – что на панели и в каком порядке, что в «Еще».
func cmpCommandBar(ref *cmpRef, trace D, names map[string]bool) []D {
	var rows []D
	bar := -1
	for k, r := range ref.flat {
		if r.parent < 0 && pyEq(get(r.el, "view"), "Командная панель") {
			bar = k
			break
		}
	}
	var on1x []xt
	var more1, hid1 []any
	code := map[string]bool{}
	if bar >= 0 {
		for j := bar + 1; j < len(ref.flat); j++ {
			if !ref.under(j, bar) {
				continue
			}
			el, r := ref.flat[j].el, ref.flat[j]
			if !pyEq(get(el, "kind"), "button") && !pyEq(get(el, "view"), "Подменю") {
				continue
			}
			ui := or(get(el, "ui"), newD())
			if r.menu && !truthy(get(ui, "on_bar")) {
				continue
			}
			t := or(get(el, "title"), get(el, "name"))
			if n, ok := get(el, "name").(string); !ok || !names[n] {
				code[cmpButtonLabel(t)] = true
			}
			if truthy(get(el, "shown")) && truthy(get(ui, "on_bar")) {
				on1x = append(on1x, xt{cf(idx(ui, "rect"), 0), t})
			} else if pyEq(get(el, "why"), "more") {
				more1 = append(more1, t)
			} else if strIn(get(el, "why"), []string{"visible", "parent"}) {
				hid1 = append(hid1, t)
			}
		}
		brect := get(or(get(ref.flat[bar].el, "ui"), newD()), "rect")
		for _, e := range sgIter(or(get(ref.doc, "extra"), newL())) {
			if pyEq(idx(e, "type"), "Button") && cmpN(idx(e, "name")) == "еще" && pyEq(idx(e, "frame"), ref.mode) &&
				truthy(brect) && math.Abs(cf(idx(e, "rect"), 1)-cf(brect, 1)) < 12 {
				on1x = append(on1x, xt{cf(idx(e, "rect"), 0), "Еще"})
			}
		}
	}
	on1 := sortXT(on1x)
	var obs []any
	for _, b := range sgIter(getOr(trace, "buttons", newL())) {
		if pyEq(idx(b, "where"), "form") && !truthy(idx(b, "hidden")) {
			obs = append(obs, b)
		}
	}
	ob := sortByX(obs)
	var ono []any
	for _, b := range ob {
		if pyEq(get(b, "icon"), "help") {
			ono = append(ono, "?")
		} else {
			ono = append(ono, or(idx(b, "text"), idx(b, "note")))
		}
	}
	var moved []any
	for _, b := range ob {
		if m := reCmpMoved.Search(sgRe(or(get(b, "note"), ""))); m != nil {
			moved = nil
			for _, x := range strings.Split(m.Group(1), ",") {
				moved = append(moved, py.Strip(x))
			}
		}
	}
	labels := func(ts []any) []string {
		out := make([]string, len(ts))
		for i, t := range ts {
			out[i] = cmpButtonLabel(t)
		}
		return out
	}
	k1, ko := labels(on1), labels(ono)
	km, kmo, kh := labels(more1), labels(moved), labels(hid1)
	for i, t := range on1 {
		k := k1[i]
		if inStrs(ko, k) {
			continue
		}
		ours := "нет"
		if inStrs(kmo, k) {
			ours = "в «Еще» (не влезла)"
		}
		note := ""
		if code[k] {
			note = "нет в Form.xml – добавлена кодом или автозаполнением"
		}
		rows = append(rows, cmpRow("тексты", "кнопка", "", t, "на панели", ours, note, ""))
	}
	for i, t := range ono {
		k := ko[i]
		if inStrs(k1, k) {
			continue
		}
		c1 := "нет"
		if inStrs(km, k) {
			c1 = "в «Еще»"
		} else if inStrs(kh, k) {
			c1 = "скрыта"
		}
		rows = append(rows, cmpRow("тексты", "кнопка", "", t, c1, "на панели", "", ""))
	}
	var common1, commono []string
	for _, k := range k1 {
		if inStrs(ko, k) {
			common1 = append(common1, k)
		}
	}
	for _, k := range ko {
		if inStrs(k1, k) {
			commono = append(commono, k)
		}
	}
	if !slices.Equal(common1, commono) {
		rows = append(rows, cmpRow("тексты", "порядок кнопок", "", "", joinStr(" | ", on1), joinStr(" | ", ono), "", ""))
	}
	return rows
}

// cmpTableBars – _table_bars: командные панели таблиц – кнопки на панели в 1С и у нас.
func cmpTableBars(ref *cmpRef, trace D) []D {
	var rows []D
	for k, r := range ref.flat {
		el := r.el
		if !pyEq(get(el, "kind"), "table") || !truthy(get(el, "shown")) {
			continue
		}
		var on1x []xt
		for j := k + 1; j < len(ref.flat); j++ {
			b := ref.flat[j].el
			if ref.under(j, k) && ref.flat[j].bar && (pyEq(get(b, "kind"), "button") || pyEq(get(b, "view"), "Подменю")) &&
				truthy(get(b, "shown")) && truthy(get(or(get(b, "ui"), newD()), "on_bar")) {
				on1x = append(on1x, xt{cf(idx(idx(b, "ui"), "rect"), 0), or(get(b, "title"), idx(b, "name"))})
			}
		}
		// «Еще» таблицы у 1С – не элемент формы (в extra), сравниваются кнопки на панели
		var ono []any
		for _, b := range sortByX(sgIter(getOr(trace, "buttons", newL()))) {
			if pyEq(idx(b, "where"), idx(el, "name")) && !(truthy(idx(b, "menu")) && truthy(idx(b, "right")) &&
				pyEq(idx(b, "text"), "Еще")) {
				ono = append(ono, or(idx(b, "text"), idx(b, "note")))
			}
		}
		on1 := sortXT(on1x)
		n1, no := make([]string, len(on1)), make([]string, len(ono))
		for i, t := range on1 {
			n1[i] = cmpN(t)
		}
		for i, t := range ono {
			no[i] = cmpN(t)
		}
		if !slices.Equal(n1, no) {
			c1, oc := joinStr(" | ", on1), joinStr(" | ", ono)
			if c1 == "" {
				c1 = "панели нет"
			}
			if oc == "" {
				oc = "панели нет"
			}
			rows = append(rows, cmpRow("тексты", "кнопки таблицы", idx(el, "name"), or(get(el, "title"), ""), c1, oc,
				"", ""))
		}
	}
	return rows
}

// unpack4 – x, y, w, h прямоугольника (распаковка x, y, w, h = r: не 4 – ValueError).
func unpack4(r any) (float64, float64, float64, float64) {
	xs := sgIter(r)
	if len(xs) != 4 {
		if len(xs) > 4 {
			py.Throw("ValueError", "too many values to unpack (expected 4)")
		}
		py.Throw("ValueError", "not enough values to unpack (expected 4, got "+strconv.Itoa(len(xs))+")")
	}
	return num(xs[0]).V, num(xs[1]).V, num(xs[2]).V, num(xs[3]).V
}

// cmpHintMarks – _hint_marks: «?» подсказки – платформа рисует его рядом с элементом (в UI Automation – кнопка без
// имени 9×13); у нас – у поля с hint (ToolTipRepresentation=Button).
func cmpHintMarks(ref *cmpRef, ours D) []D {
	var rows []D
	extras := sgIter(or(get(ref.doc, "extra"), newL()))
	for _, e := range extras {
		if !pyEq(idx(e, "type"), "Button") || truthy(idx(e, "name")) || cf(idx(e, "rect"), 2) > 14 ||
			cf(idx(e, "rect"), 3) > 18 {
			continue
		}
		x, y, _, h := unpack4(idx(e, "rect"))
		var bestD float64
		var bestEl D
		found := false
		for _, r := range ref.flat {
			el := r.el
			ui := or(get(el, "ui"), newD())
			// «?» – у поля, надписи, флажка; не у группы или командной панели, которые его охватывают
			if !truthy(get(el, "shown")) || !pyEq(get(ui, "frame"), idx(e, "frame")) || pyEq(get(el, "kind"), "group") {
				continue
			}
			for _, rc := range []any{get(ui, "rect"), get(ui, "label")} {
				if !truthy(rc) || cf(rc, 0) > x || cf(rc, 1) > y+h || cf(rc, 1)+cf(rc, 3) < y {
					continue
				}
				d := x - (cf(rc, 0) + cf(rc, 2))
				if d >= -2 && (!found || d < bestD) {
					bestD, bestEl, found = d, el, true
				}
			}
		}
		// ближе – несопоставленное поле кадра (Edit без подписи): «?» у него; у нас – у поля с hint, которое в кадре
		// нарисовано, но не сопоставлено
		var anon []float64
		for _, a := range extras {
			ax, ay, aw, ah := unpack4(idx(a, "rect"))
			if strIn(idx(a, "type"), []string{"Edit", "ComboBox"}) && pyEq(idx(a, "frame"), idx(e, "frame")) && ax <= x &&
				ay <= y+h && ay+ah >= y && x-(ax+aw) >= -2 {
				anon = append(anon, x-(ax+aw))
			}
		}
		if len(anon) > 0 && (!found || slices.Min(anon) < bestD) {
			skip := false
			for _, r := range ref.flat {
				o := dAt(ours, get(r.el, "name"))
				if truthy(o) && truthy(get(asD(idx(o, "item")), "hint")) && !truthy(idx(o, "why")) &&
					truthy(get(r.el, "shown")) && !truthy(get(or(get(r.el, "ui"), newD()), "rect")) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			found = false
		}
		var el D
		if found {
			el = bestEl
		}
		var o any
		if truthy(el) {
			o = dAt(ours, idx(el, "name"))
		}
		if truthy(o) && !truthy(idx(o, "why")) && truthy(get(asD(idx(o, "item")), "hint")) {
			continue
		}
		var name, title any = "", ""
		var c1 string
		if truthy(el) {
			name, title = idx(el, "name"), getOr(el, "title", "")
			w := "элемента"
			if truthy(get(or(get(el, "ui"), newD()), "label")) {
				w = "подписи"
			}
			c1 = "«?» у " + w
		} else {
			if el != nil {
				title = getOr(el, "title", "")
			}
			r := sgIter(idx(e, "rect"))
			c1 = "«?» в " + pyStr(r[0]) + "," + pyStr(r[1])
		}
		rows = append(rows, cmpRow("тексты", "подсказка «?»", name, title, c1, "нет", "", idx(e, "frame")))
	}
	return rows
}

// ---------- слой «раскладка» ----------

// cmpSameRow – _same_row: стоят в одном ряду – по вертикали перекрываются больше чем на половину меньшего, по
// горизонтали – нет.
func cmpSameRow(a, b any) bool {
	ov := math.Min(cf(a, 1)+cf(a, 3), cf(b, 1)+cf(b, 3)) - math.Max(cf(a, 1), cf(b, 1))
	if ov <= 0.5*math.Min(cf(a, 3), cf(b, 3)) {
		return false
	}
	return cf(a, 0)+cf(a, 2) <= cf(b, 0)+3 || cf(b, 0)+cf(b, 2) <= cf(a, 0)+3
}

type nameRect struct {
	n string
	r any
}

// cmpReading – _reading: порядок чтения – ряды сверху вниз, в ряду слева направо.
func cmpReading(xs []nameRect) []string {
	type keyed struct {
		x    nameRect
		k, l float64
	}
	ks := make([]keyed, len(xs))
	for i, x := range xs {
		ks[i] = keyed{x, cf(x.r, 1), cf(x.r, 0)}
	}
	sort.SliceStable(ks, func(i, j int) bool {
		if ks[i].k != ks[j].k {
			return ks[i].k < ks[j].k
		}
		return ks[i].l < ks[j].l
	})
	rest := make([]nameRect, len(ks))
	for i, k := range ks {
		rest[i] = k.x
	}
	var out []string
	eq := func(a, b nameRect) bool { return a.n == b.n && pyEq(a.r, b.r) }
	for len(rest) > 0 {
		head := rest[0]
		row := []nameRect{head}
		for _, x := range rest[1:] {
			if cmpSameRow(head.r, x.r) {
				row = append(row, x)
			}
		}
		byX := slices.Clone(row)
		sort.SliceStable(byX, func(i, j int) bool { return cf(byX[i].r, 0) < cf(byX[j].r, 0) })
		for _, x := range byX {
			out = append(out, x.n)
		}
		var next []nameRect
		for _, x := range rest {
			if !slices.ContainsFunc(row, func(y nameRect) bool { return eq(x, y) }) {
				next = append(next, x)
			}
		}
		rest = next
	}
	return out
}

func cmpLCS(a, b []string) map[string]bool {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	out := map[string]bool{}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out[a[i]] = true
			i, j = i+1, j+1
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

func cmpLayout(ref *cmpRef, ours, trace D) []D {
	var rows []D
	extO := cmpExtents(trace)
	x0o := num(idx(trace, "pad")).V
	cwo := num(idx(trace, "width")).Sub(num(idx(trace, "pad")).MulI(2)).V
	items := asD(getOr(trace, "items", newD()))
	type leaf struct {
		n      string
		r1, ro any
	}
	leaves := map[string][]leaf{} // кадр → [(имя, rect 1С, rect наш)]
	var frames []string
	for _, r := range ref.flat {
		el := r.el
		name := get(el, "name")
		ui := or(get(el, "ui"), newD())
		if !truthy(get(el, "shown")) || r.bar || r.menu || r.table || truthy(get(el, "column")) || !truthy(get(ui, "frame")) {
			continue
		}
		if !strIn(get(el, "kind"), []string{"field", "decoration", "table"}) {
			continue
		}
		o := dAt(ours, name)
		s, _ := name.(string)
		if !truthy(o) || truthy(idx(o, "why")) || !truthy(extO[s]) {
			continue
		}
		f := sgKey(idx(ui, "frame"))
		if _, ok := leaves[f]; !ok {
			frames = append(frames, f)
		}
		leaves[f] = append(leaves[f], leaf{s, ref.ext(el), extO[s]})
	}
	for _, frame := range frames {
		lst := leaves[frame]
		// ряды: пары, стоящие рядом в 1С и у нас
		for i := range lst {
			for j := i + 1; j < len(lst); j++ {
				a, b := lst[i], lst[j]
				s1, so := cmpSameRow(a.r1, b.r1), cmpSameRow(a.ro, b.ro)
				if s1 != so {
					c1, oc := "в разных рядах", "в разных рядах"
					if s1 {
						c1 = "в одном ряду"
					}
					if so {
						oc = "в одном ряду"
					}
					rows = append(rows, cmpRow("раскладка", "ряд", a.n+" | "+b.n, "", c1, oc, "", frame))
				}
			}
		}
		x1, xo := make([]nameRect, len(lst)), make([]nameRect, len(lst))
		for i, l := range lst {
			x1[i], xo[i] = nameRect{l.n, l.r1}, nameRect{l.n, l.ro}
		}
		o1, oo := cmpReading(x1), cmpReading(xo)
		keep := cmpLCS(o1, oo)
		for _, n := range o1 {
			if keep[n] {
				continue
			}
			p1, po := slices.Index(o1, n), slices.Index(oo, n)
			c1, oc := "первым", "первым"
			if p1 != 0 {
				c1 = "после «" + o1[pyI(p1-1, len(o1))] + "»"
			}
			if po != 0 {
				oc = "после «" + oo[pyI(po-1, len(oo))] + "»"
			}
			rows = append(rows, cmpRow("раскладка", "порядок", n, "", c1, oc, "", frame))
		}
		for _, l := range lst {
			fx1, fxo := (cf(l.r1, 0)-ref.x0)/ref.cw, (cf(l.ro, 0)-x0o)/cwo
			fw1, fwo := cf(l.r1, 2)/ref.cw, cf(l.ro, 2)/cwo
			if math.Abs(fx1-fxo) > cmpTolX {
				rows = append(rows, cmpRow("раскладка", "положение", l.n, "", "слева "+cmpPct(fx1), "слева "+cmpPct(fxo),
					"", frame))
			}
			if math.Abs(fw1-fwo) > cmpTolX {
				rows = append(rows, cmpRow("раскладка", "ширина", l.n, "", cmpPct(fw1), cmpPct(fwo), "", frame))
			}
			el, it := ref.el(l.n), or(dAt(items, l.n), newD())
			ui := or(get(el, "ui"), newD())
			if truthy(get(ui, "label")) && truthy(get(it, "label")) && truthy(get(it, "input")) {
				lab, rc, il, in := idx(ui, "label"), idx(ui, "rect"), idx(it, "label"), idx(it, "input")
				l1 := (cf(rc, 0) - cf(lab, 0)) / ref.cw
				lo := (cf(in, 0) - cf(il, 0)) / cwo
				top1 := cf(lab, 1)+cf(lab, 3) <= cf(rc, 1)+2
				topo := cf(il, 1)+cf(il, 3) <= cf(in, 1)+2
				side := func(top bool) string {
					if top {
						return "сверху"
					}
					return "слева"
				}
				if top1 != topo {
					rows = append(rows, cmpRow("раскладка", "подпись сверху", l.n, "", side(top1), side(topo), "", frame))
				} else if !top1 && math.Abs(l1-lo) > cmpTolLabel {
					rows = append(rows, cmpRow("раскладка", "колонка подписей", l.n, "", "поле с "+cmpPct(l1),
						"поле с "+cmpPct(lo), "от начала подписи, доля ширины формы", frame))
				}
			}
		}
	}
	// группы: охват показанных элементов
	for _, r := range ref.flat {
		el := r.el
		name := get(el, "name")
		if !pyEq(get(el, "view"), "Обычная группа") || !truthy(get(el, "shown")) || r.bar {
			continue
		}
		o := dAt(ours, name)
		s, _ := name.(string)
		r1, ro := get(or(get(el, "ui"), newD()), "rect"), extO[s]
		if !truthy(o) || truthy(idx(o, "why")) || !truthy(r1) || !truthy(ro) {
			continue
		}
		fx1, fxo, fw1, fwo := (cf(r1, 0)-ref.x0)/ref.cw, (cf(ro, 0)-x0o)/cwo, cf(r1, 2)/ref.cw, cf(ro, 2)/cwo
		if math.Abs(fx1-fxo) > cmpTolX || math.Abs(fw1-fwo) > cmpTolX {
			rows = append(rows, cmpRow("раскладка", "группа", name, "", "слева "+cmpPct(fx1)+", ширина "+cmpPct(fw1),
				"слева "+cmpPct(fxo)+", ширина "+cmpPct(fwo), "", ""))
		}
		it := asD(idx(o, "item"))
		if get(el, "opened") != nil && pyEq(idx(o, "kind"), "group") && truthy(get(it, "collapsed")) != isFalse(get(el, "opened")) {
			c1, oc := "развёрнута", "развёрнута"
			if isFalse(get(el, "opened")) {
				c1 = "свёрнута"
			}
			if truthy(get(it, "collapsed")) {
				oc = "свёрнута"
			}
			rows = append(rows, cmpRow("раскладка", "свёрнута", name, or(get(el, "title"), ""), c1, oc, "", ""))
		}
	}
	rows = append(rows, cmpTabs(ref, ours)...)
	return append(rows, cmpTableLayout(ref, ours, items)...)
}

func cmpTabs(ref *cmpRef, ours D) []D {
	var rows []D
	for k, r := range ref.flat {
		el := r.el
		if !pyEq(get(el, "view"), "Страницы") || !truthy(get(el, "shown")) {
			continue
		}
		o := dAt(ours, idx(el, "name"))
		if !truthy(o) || !pyEq(idx(o, "kind"), "pages") {
			continue
		}
		var pages []D
		for j := k + 1; j < len(ref.flat); j++ {
			if ref.flat[j].parent == k {
				pages = append(pages, ref.flat[j].el)
			}
		}
		var tx []xt
		for _, p := range pages {
			if pyEq(get(or(get(p, "ui"), newD()), "type"), "TabItem") {
				tx = append(tx, xt{cf(idx(idx(p, "ui"), "rect"), 0), idx(p, "name")})
			}
		}
		sort.SliceStable(tx, func(i, j int) bool { return tx[i].x < tx[j].x })
		tabs1 := make([]any, len(tx))
		for i, t := range tx {
			tabs1[i] = t.t
		}
		it := asD(idx(o, "item"))
		var tabso []any
		if !truthy(get(it, "switch")) {
			for _, p := range sgIter(idx(it, "pages")) {
				tabso = append(tabso, get(p, "name"))
			}
		}
		inAny := func(xs []any, v any) bool { return slices.ContainsFunc(xs, func(y any) bool { return pyEq(y, v) }) }
		if (len(tabs1) > 0) != (len(tabso) > 0) {
			c1, oc := "без закладок", "без закладок"
			if len(tabs1) > 0 {
				c1 = "закладки: " + joinStr(", ", tabs1)
			}
			if len(tabso) > 0 {
				oc = "закладки: " + joinStr(", ", tabso)
			}
			rows = append(rows, cmpRow("раскладка", "закладки", idx(el, "name"), "", c1, oc, "", ""))
		} else {
			var a, b []any
			for _, n := range tabs1 {
				if inAny(tabso, n) {
					a = append(a, n)
				}
			}
			for _, n := range tabso {
				if inAny(tabs1, n) {
					b = append(b, n)
				}
			}
			if !slices.EqualFunc(a, b, pyEq) {
				// состав страниц – слой «видимость», здесь только порядок общих
				rows = append(rows, cmpRow("раскладка", "закладки", idx(el, "name"), "порядок", joinStr(", ", tabs1),
					joinStr(", ", tabso), "", ""))
			}
		}
		cur1 := get(el, "page")
		pgs := sgIter(idx(it, "pages"))
		var curo any
		if len(pgs) > 0 {
			curo = get(at(idx(it, "pages"), jint(getOr(it, "active", 0))), "name")
		}
		if truthy(cur1) && truthy(curo) && !pyEq(cur1, curo) {
			rows = append(rows, cmpRow("раскладка", "текущая страница", idx(el, "name"), "", cur1, curo, "", ""))
		}
	}
	return rows
}

func cmpTableLayout(ref *cmpRef, ours, items D) []D {
	var rows []D
	for _, r := range ref.flat {
		el := r.el
		if !pyEq(get(el, "kind"), "table") || !truthy(get(el, "shown")) {
			continue
		}
		ui, it := or(get(el, "ui"), newD()), or(dAt(items, idx(el, "name")), newD())
		if !truthy(get(ui, "rect")) || !truthy(it) {
			continue
		}
		cols1 := sgIter(or(get(ui, "columns"), newL()))
		colso := sgIter(or(get(it, "columns"), newL()))
		tw1, two := cf(idx(ui, "rect"), 2), cf(or(get(it, "grid"), idx(it, "rect")), 2)
		col3 := func(c any) (any, float64, float64) {
			xs := sgIter(c)
			if len(xs) != 3 {
				if len(xs) > 3 {
					py.Throw("ValueError", "too many values to unpack (expected 3)")
				}
				py.Throw("ValueError", "not enough values to unpack (expected 3, got "+strconv.Itoa(len(xs))+")")
			}
			return xs[0], num(xs[1]).V, num(xs[2]).V
		}
		if len(cols1) > 0 {
			mo := map[string]float64{}
			for _, c := range colso {
				t, _, w := col3(c)
				mo[cmpN(t)] = w
			}
			var order1, ordero []string
			set1 := map[string]bool{}
			for _, c := range cols1 {
				t, _, _ := col3(c)
				if _, ok := mo[cmpN(t)]; ok {
					order1 = append(order1, cmpN(t))
					set1[cmpN(t)] = true
				}
			}
			for _, c := range colso {
				t, _, _ := col3(c)
				if set1[cmpN(t)] {
					ordero = append(ordero, cmpN(t))
				}
			}
			if !slices.Equal(order1, ordero) {
				t1, to := make([]any, len(cols1)), make([]any, len(colso))
				for i, c := range cols1 {
					t1[i], _, _ = col3(c)
				}
				for i, c := range colso {
					to[i], _, _ = col3(c)
				}
				rows = append(rows, cmpRow("раскладка", "колонки таблицы", idx(el, "name"), "порядок", joinStr(", ", t1),
					joinStr(", ", to), "", ""))
			}
			for _, c := range cols1 {
				t, _, w := col3(c)
				if wo, ok := mo[cmpN(t)]; ok && math.Abs(w/tw1-wo/two) > cmpTolCol {
					rows = append(rows, cmpRow("раскладка", "колонки таблицы", idx(el, "name"), t, cmpPct(w/tw1),
						cmpPct(wo/two), "доля ширины таблицы", ""))
				}
			}
		}
		// высота – сколько строк помещается: у 1С по ячейкам (шапка – до первой строки), у нас – строк в таблице
		g := or(get(ui, "grid"), newD())
		if truthy(get(g, "row_h")) && truthy(get(it, "rows")) {
			n1 := truncInt(num(cmpAt(idx(ui, "rect"), 3)).Sub(num(idx(g, "head_h"))).FloorDiv(num(idx(g, "row_h"))))
			if math.Abs(float64(n1)-num(idx(it, "rows")).V) >= 2 {
				rows = append(rows, cmpRow("раскладка", "высота таблицы", idx(el, "name"), "",
					"~"+strconv.Itoa(n1)+" строк", pyStr(idx(it, "rows"))+" строк", "", ""))
			}
		}
	}
	return rows
}

// ---------- всё вместе ----------

// Compare – compare: → (строки расхождений, trace нашей формы, сводка). hints – как у Python (не используется).
func Compare(refDoc D, mode string, spec D, hints any, inputs D, names map[string]bool) (L, D, D) {
	ref := newCmpRef(refDoc, mode)
	trace := newD()
	CompileForm(spec, [2]any{0, 0}, trace)
	ours := OursItems(spec)
	hidden := newD()
	for _, h := range sgIter(getOr(spec, "auto_hidden", newL())) {
		hidden.Set(sgKey(idx(h, "name")), idx(h, "why"))
	}
	rows := cmpVisibility(ref, ours, hidden, get(inputs, "unknown"), names)
	rows = append(rows, cmpColumns(ref, ours, hidden)...)
	rows = append(rows, cmpTexts(ref, ours, spec, trace, names)...)
	rows = append(rows, cmpLayout(ref, ours, trace)...)
	rank := func(r D) (int, int) {
		layer, kind := pyStr(idx(r, "layer")), pyStr(idx(r, "kind"))
		li := slices.Index(CompareLayers, layer)
		if li < 0 {
			py.Throw("ValueError", py.ReprStr(layer)+" is not in tuple")
		}
		if ki := slices.Index(cmpKinds[layer], kind); ki >= 0 {
			return li, ki
		}
		return li, 99
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a1, a2 := rank(rows[i])
		b1, b2 := rank(rows[j])
		if a1 != b1 {
			return a1 < b1
		}
		return a2 < b2
	})
	summary := newD()
	out := newL()
	for _, r := range rows {
		out.Append(r)
		if pyEq(idx(r, "kind"), "не вычислено") && pyEq(idx(r, "note"), "совпало") {
			continue
		}
		s := setdefaultD(summary, pyStr(idx(r, "layer")))
		k := pyStr(idx(r, "kind"))
		s.Set(k, jint(getOr(s, k, 0))+1)
	}
	return out, trace, summary
}

// ---------- холст сверки ----------

// cmpActivate – _activate: сделать страницу page текущей (и её родительские страницы) → нашлась ли.
func cmpActivate(lst any, page string) bool {
	for _, x := range sgIter(lst) {
		it := asD(x)
		switch KindOf(it) {
		case "pages":
			for i, p := range sgIter(idx(it, "pages")) {
				if pyEq(get(p, "name"), page) || cmpActivate(getOr(p, "items", newL()), page) {
					it.Set("active", i)
					return true
				}
			}
		case "group":
			if cmpActivate(getOr(it, "items", newL()), page) {
				return true
			}
		default:
			for _, key := range []string{"row", "col"} {
				if it.Has(key) && cmpActivate(idx(it, key), page) {
					return true
				}
			}
		}
	}
	return false
}

// CompareCanvas – canvas: холст сверки – форма, как открылась, и по форме на каждый кадр вкладки (своя текущая
// страница) – друг под другом, над каждой – надпись с кадром. → (узлы, [(кадр, id формы, заметка)]).
func CompareCanvas(spec D, frames []any, mode string) (L, L) {
	nodes, forms := newL(), newL()
	y := I(0)
	for _, fr := range frames {
		frame := sgStr(fr, "startswith")
		v, note := asD(deepcopy(spec)), ""
		if frame != mode {
			page := py.Slice(frame, py.Len(mode)+1, py.Len(frame))
			if !cmpActivate(getOr(v, "body", newL()), page) {
				note = "страницы " + page + " у нас нет – показана форма, как открылась"
			}
		}
		label := "кадр " + frame
		if note != "" {
			label += ": " + note
		}
		nodes.Append(newD("id", NewID(), "type", "text", "position", newD("x", 0, "y", y.Any()),
			"width", max(300, 7*py.Len(label)), "height", 24, "data", newD("type", "text", "text", label,
				"textAlign", "left", "textValign", "middle", "description", "")))
		part := CompileForm(v, [2]any{0, y.AddI(32).Any()}, nil)
		nodes.Append(*part...)
		forms.Append(newL(frame, idx(at(part, 0), "id"), note))
		y = y.AddI(32).Add(num(idx(at(part, 0), "height"))).AddI(cmpGap)
	}
	return nodes, forms
}

// CompareTSV – tsv: таблица расхождений слоя.
func CompareTSV(rows L) string {
	esc := func(s any) string {
		return strings.ReplaceAll(strings.ReplaceAll(pyStr(or(s, "")), "\t", " "), "\n", " ")
	}
	lines := []string{strings.Join([]string{"вид", "элемент", "заголовок", "1С", "у нас", "примечание", "кадр"}, "\t")}
	for _, r := range *rows {
		var ps []string
		for _, k := range []string{"kind", "name", "title", "c1", "ours", "note", "frame"} {
			ps = append(ps, esc(idx(r, k)))
		}
		lines = append(lines, strings.Join(ps, "\t"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func cmpLayerRows(rows L, layer string) []any {
	var lr []any
	for _, r := range *rows {
		if pyEq(idx(r, "layer"), layer) && !(pyEq(idx(r, "kind"), "не вычислено") && pyEq(idx(r, "note"), "совпало")) {
			lr = append(lr, r)
		}
	}
	return lr
}

// CompareMarkdown – markdown: сводка сверки – по слоям таблицы расхождений.
func CompareMarkdown(rows L, summary D, head string) string {
	out := []string{"# " + head, ""}
	for _, layer := range CompareLayers {
		lr := cmpLayerRows(rows, layer)
		counts := or(dAt(summary, layer), newD())
		var cs []string
		for _, k := range asD(counts).Keys() {
			n, _ := asD(counts).Get(k)
			cs = append(cs, k+" – "+pyStr(n))
		}
		c := strings.Join(cs, ", ")
		if c == "" {
			c = "расхождений нет"
		}
		out = append(out, "## "+capitalize(layer)+": "+c, "")
		if len(lr) > 0 {
			out = append(out, "| вид | элемент | 1С | у нас | примечание |", "|---|---|---|---|---|")
			for _, r := range lr {
				who := pyStr(idx(r, "name"))
				if t := idx(r, "title"); truthy(t) && !pyEq(t, idx(r, "name")) {
					who += " «" + pyStr(t) + "»"
				}
				var nf []string
				for _, x := range []any{idx(r, "note"), idx(r, "frame")} {
					if truthy(x) {
						nf = append(nf, sgRe2(x, len(nf)))
					}
				}
				var cells []string
				for _, x := range []any{idx(r, "kind"), py.Strip(who), idx(r, "c1"), idx(r, "ours"), strings.Join(nf, "; ")} {
					cells = append(cells, strings.ReplaceAll(pyStr(x), "|", "\\|"))
				}
				out = append(out, "| "+strings.Join(cells, " | ")+" |")
			}
			out = append(out, "")
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// padR – f"{s:<n}": дополнить пробелами до n символов.
func padR(s string, n int) string {
	if k := py.Len(s); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

// CompareReportLines – report_lines: таблица расхождений для терминала – по слоям, внутри – по видам; limit 0 – все.
func CompareReportLines(rows L, summary D, limit int) []string {
	var out []string
	for _, layer := range CompareLayers {
		lr := cmpLayerRows(rows, layer)
		counts := asD(or(dAt(summary, layer), newD()))
		c := "расхождений нет"
		if counts.Len() > 0 {
			var cs []string
			for _, k := range counts.Keys() {
				n, _ := counts.Get(k)
				cs = append(cs, k+" "+pyStr(n))
			}
			c = strings.Join(cs, ", ")
		}
		out = append(out, "── "+layer+": "+c)
		show := lr
		if limit > 0 && len(lr) > limit {
			show = lr[:limit]
		}
		for _, r := range show {
			who := ""
			if truthy(idx(r, "name")) {
				who = pyStr(idx(r, "name"))
				if t := idx(r, "title"); truthy(t) && !pyEq(t, idx(r, "name")) {
					who += " «" + pyStr(t) + "»"
				}
			} else if truthy(idx(r, "title")) {
				who = "«" + pyStr(idx(r, "title")) + "»"
			}
			line := "  " + padR(pyStr(idx(r, "kind")), 18) + " " + padR(py.Slice(who, 0, 60), 60) + "  1С: " +
				pyStr(idx(r, "c1")) + "  |  у нас: " + pyStr(idx(r, "ours"))
			if truthy(idx(r, "note")) {
				line += "  (" + pyStr(idx(r, "note")) + ")"
			}
			if truthy(idx(r, "frame")) {
				line += "  [" + pyStr(idx(r, "frame")) + "]"
			}
			out = append(out, line)
		}
		if limit > 0 && len(lr) > limit {
			out = append(out, "  "+ellipsis+" ещё "+strconv.Itoa(len(lr)-limit))
		}
	}
	return out
}

// RefFrames – Ref(doc, mode).frames: кадры эталона с размером.
func RefFrames(doc D, mode string) []any { return newCmpRef(doc, mode).frames }
