// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/compiler.py
//
// FormSpec → узлы редактора форм 1Yes (ReactFlow JSON вкладки «Формы» требования). FormSpec – компактное описание
// формы в терминах управляемой формы 1С (его пишет модель или formxml из Form.xml), координаты считает компилятор –
// как платформа 1С сама раскладывает управляемую форму. Описание FormSpec и контракт редактора – docstring Python.
package forms

import (
	"crypto/rand"
	"fmt"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	cH          = 32 // высота строки элемента (поле, кнопка, ссылка)
	cGapY       = 6
	cGapX       = 24
	cPad        = 16 // внутренний отступ формы, страницы, группы
	cTitleH     = 52 // шапка формы: контент с y≈50
	cNavH       = 48 // панель навигации (options формы): +16 отступ, +32 высота
	cTabHead    = 40 // шапка вкладок
	cGroupHead  = 40 // заголовок группы
	cLabelGap   = 6
	cHL         = 4  // поле подсвечивающей группы
	cCalIcon    = 22 // значок календаря редактора в поле даты
	cHintW      = 16 // «?» подсказки справа от поля (ToolTipRepresentation=Button)
	cTipH       = 20 // строка расширенной подсказки под полем (ToolTipRepresentation=ShowBottom)
	cTopLabelH  = 20 // заголовок над полем (TitleLocation=Top)
	cTextPad    = 8  // запас к ширине надписи: при недоборе в пару пикселей редактор переносит строку
	cTumblerPad = 26 // кнопка тумблера: поля слева и справа и рамка
	// Highlight – цвет подсвечивающей группы (палитра редактора NodeAttributes/Colors)
	Highlight = "#FFF9C7"
)

// widthByType – ширина поля по типу (календарь: дата + иконки).
var widthByType = map[string]int{"date": 132, "datetime": 178, "number": 130}

// ICONS – индексы спрайта редактора (packages/ui/src/assets/sprite_x1.png, шаг 36px).
var ICONS = py.NewDict[string, int]()

func init() {
	for _, kv := range []struct {
		k string
		v int
	}{{"more", 0}, {"print", 85}, {"approve", 110}, {"reject", 54}, {"delegate", 76}, {"help", 14}, {"save", 27},
		{"post", 90}, {"delete", 61}, {"based", 68}, {"add", 3}, {"edit", 75}, {"find", 15}, {"close", 11},
		{"checkall", 96}, {"uncheckall", 95}, {"up", 32}, {"down", 33}, {"attach", 89}, {"copy", 64}, {"findnext", 16},
		{"expand", 37}, {"collapse", 38}, {"send", 88}, {"filter", 20}, {"picture", 2}, {"preview", 86}} {
		ICONS.Set(kv.k, kv.v)
	}
}

// KINDS – ведущие ключи элементов FormSpec.
var KINDS = []string{"field", "check", "radio", "memo", "label", "link", "row", "col", "group", "pages", "table",
	"buttons", "image"}

// NewID – new_id: uuid4 строкой; стенд и тесты подменяют счётчиком.
var NewID = func() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// KindOf – kind_of: ведущий ключ элемента; нет – ValueError.
func KindOf(item D) string {
	for _, k := range KINDS {
		if item.Has(k) {
			return k
		}
	}
	py.Throw("ValueError", "неизвестный элемент FormSpec: "+pyRepr(item))
	return ""
}

// ---------- значения элемента ----------

// sadd – a + b для строк: не строка – TypeError, как у Python.
func sadd(a any, b string) string {
	s, ok := a.(string)
	if !ok {
		py.Throw("TypeError", fmt.Sprintf("unsupported operand type(s) for +: '%s' and 'str'", typeName(a)))
	}
	return s + b
}

func tw(v any) N { return I(textWAny(v) + cTextPad) }

// rawTW – metrics.text_w без запаса.
func rawTW(v any) N { return I(textWAny(v)) }

// gn – item.get(k, dflt) числом.
func gn(d D, k string, dflt int) N {
	v, ok := d.Get(k)
	if !ok {
		return I(dflt)
	}
	return num(v)
}

// gt – bool(item.get(k)).
func gt(d D, k string) bool {
	v, _ := d.Get(k)
	return truthy(v)
}

// on – опциональное число (None – ok=false).
type on struct {
	N
	ok bool
}

func some(n N) on { return on{n, true} }

var none = on{}

// orN – (v or dflt) для опционального числа.
func (o on) orN(d N) N {
	if o.ok && o.V != 0 {
		return o.N
	}
	return d
}

// ---------- контекст ----------

type rect4 [4]N

type kv2 struct {
	k string
	v any
}

// Ctx – куда складывать узлы: родитель, вкладка, скрытость, «запертость» (дети transparent); trace – словарь сверки
// с эталоном (compile_form), off – угол родителя от угла формы, path – имена элементов Form.xml, внутри которых
// кладутся узлы.
type Ctx struct {
	out            *[]any
	parent         any // id родителя или None
	tab            any // id вкладки или None
	hidden, locked bool
	trace          D
	off            [2]N
	path           []string
}

func (c *Ctx) sub(node D, tab any, hidden, locked bool) *Ctx {
	pos := idx(node, "position").(D)
	return &Ctx{c.out, idx(node, "id"), tab, hidden, locked, c.trace,
		[2]N{c.off[0].Add(num(idx(pos, "x"))), c.off[1].Add(num(idx(pos, "y")))}, c.path}
}

func (c *Ctx) within(name any) *Ctx {
	if c.trace == nil || !truthy(name) {
		return c
	}
	p := append(append([]string{}, c.path...), pyStr(name))
	return &Ctx{c.out, c.parent, c.tab, c.hidden, c.locked, c.trace, c.off, p}
}

func r1(n N) any { return round1(n).Any() }

// mark – сверка: где элемент с именем из Form.xml – прямоугольник от угла формы; more – части и признаки.
func (c *Ctx) mark(item D, x, y, w, h N, more ...kv2) {
	if c.trace == nil || !gt(item, "name") {
		return
	}
	ox, oy := c.off[0], c.off[1]
	kind := "page"
	if !item.Has("_page") {
		kind = KindOf(item)
	}
	rec := newD("kind", kind, "rect", newL(r1(x.Add(ox)), r1(y.Add(oy)), r1(w), r1(h)), "hidden", c.hidden)
	for _, m := range more {
		switch v := m.v.(type) {
		case rect4:
			rec.Set(m.k, newL(r1(v[0].Add(ox)), r1(v[1].Add(oy)), r1(v[2]), r1(v[3])))
		case []colMark:
			l := newL()
			for _, cm := range v {
				l.Append(newL(cm.t, r1(cm.x.Add(ox)), r1(cm.w)))
			}
			rec.Set(m.k, l)
		default:
			rec.Set(m.k, m.v)
		}
	}
	idx(c.trace, "items").(D).Set(pyStr(idx(item, "name")), rec)
}

type colMark struct {
	t    any
	x, w N
}

// add – узел редактора; w, h – nil: без размера.
func (c *Ctx) add(typ string, x, y N, w, h *N, data D, item D) D {
	dd := newD("type", typ)
	for k, v := range data.All() {
		dd.Set(k, v)
	}
	if truthy(c.tab) {
		dd.Set("tabId", c.tab)
	}
	if item != nil {
		desc := describe(item)
		if desc != "" && (dd.Has("description") || gt(item, "disabled") || gt(item, "readonly")) {
			dd.Set("description", desc)
		}
	}
	node := newD("id", NewID(), "type", typ, "position", newD("x", r1(x), "y", r1(y)), "parentId", c.parent,
		"extent", "parent", "data", dd)
	if w != nil {
		node.Set("width", r1(*w))
	}
	if h != nil {
		node.Set("height", r1(*h))
	}
	if c.hidden {
		node.Set("hidden", true)
	}
	if c.locked {
		node.Set("draggable", false)
	}
	*c.out = append(*c.out, node)
	if c.trace != nil {
		ox, oy := c.off[0], c.off[1]
		path := newL()
		for _, p := range c.path {
			path.Append(p)
		}
		wz, hz := I(0), I(0)
		if w != nil && w.V != 0 {
			wz = *w
		}
		if h != nil && h.V != 0 {
			hz = *h
		}
		idx(c.trace, "nodes").(L).Append(newD("id", idx(node, "id"), "path", path, "type", typ, "hidden", c.hidden,
			"rect", newL(r1(x.Add(ox)), r1(y.Add(oy)), r1(wz), r1(hz))))
	}
	return node
}

func pn(n N) *N { return &n }

// describe – описание узла: недоступность поля и note – трассировка к требованию.
func describe(item D) string {
	state := ""
	if gt(item, "disabled") {
		state = "Недоступно"
	} else if gt(item, "readonly") {
		state = "Только просмотр"
	}
	var parts []string
	for _, x := range []any{state, get(item, "note")} {
		if truthy(x) {
			parts = append(parts, pyStr(x))
		}
	}
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "; "
		}
		out += p
	}
	return out
}

// ---------- измерение ----------

// capOf – _cap: подпись элемента, если она выводится ("" – нет).
func capOf(item D, k string) any {
	if gt(item, "nolabel") {
		return ""
	}
	v, _ := item.Get(k)
	if !truthy(v) {
		return ""
	}
	return v
}

func capS(item D, k string) string {
	v := capOf(item, k)
	if s, ok := v.(string); ok {
		return s
	}
	return sadd(v, "")
}

func memoLabelH(item D) N {
	c := capOf(item, "memo")
	if !truthy(c) || gt(item, "title_left") {
		return I(0)
	}
	s := capS(item, "memo")
	n := countSub(s, "\n")
	if n == 0 {
		return I(22)
	}
	return I(16*(n+1) + 8)
}

func countSub(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); {
		if s[i:i+len(sub)] == sub {
			n++
			i += len(sub)
		} else {
			i++
		}
	}
	return n
}

// fw – _fw: ширина поля ввода в редакторе; ok=false – поле тянется.
func fw(item D) on {
	t := getOr(item, "type", "string")
	if gt(item, "plain") && gt(item, "width") {
		return some(nmax(num(idx(item, "width")), tw(pyStr(or(get(item, "value"), "")))))
	}
	if gt(item, "width") {
		add := 0
		if t == "date" || t == "datetime" {
			add = cCalIcon
		}
		return some(num(idx(item, "width")).AddI(add))
	}
	if gt(item, "plain") {
		return none
	}
	if ts, ok := t.(string); ok {
		if v, ok := widthByType[ts]; ok {
			return some(I(v))
		}
	}
	return none
}

func labelWidth(list []any) N {
	m := I(0)
	first := true
	for _, x := range list {
		i := x.(D)
		k := KindOf(i)
		if (k == "field" && !gt(i, "title_top") || k == "memo" && gt(i, "title_left")) && truthy(capOf(i, k)) {
			v := tw(capS(i, k) + ":")
			if first || v.Gt(m) {
				m = v
			}
			first = false
		}
	}
	return m
}

func colsOf(item D) []D {
	var out []D
	for _, c := range items(idx(item, "columns")) {
		if d, ok := c.(D); ok {
			out = append(out, d)
		} else {
			out = append(out, newD("title", c))
		}
	}
	return out
}

func labelH(text any) N {
	return nmax(I(cH), I(16*(countSub(pyStr(text), "\n")+1)+8))
}

func colOf(xs any) D { return newD("col", xs) }

func itemsOf(d D, k string) any { return getOr(d, k, newL()) }

// height – высота элемента шириной w.
func height(item D, w N) N {
	k := KindOf(item)
	if k == "field" && (gt(item, "title_top") && truthy(capOf(item, "field")) || pyEq(get(item, "tip_pos"), "bottom")) {
		h := I(cH)
		if gt(item, "title_top") && truthy(capOf(item, "field")) {
			h = h.AddI(cTopLabelH)
		}
		if gt(item, "tip") && pyEq(get(item, "tip_pos"), "bottom") {
			h = h.AddI(cTipH)
		}
		return h
	}
	switch k {
	case "field", "check", "link", "buttons":
		return I(cH)
	case "label":
		return labelH(idx(item, "label")).Add(gn(item, "grow", 0))
	case "radio":
		return I(cH)
	case "memo":
		return memoLabelH(item).Add(I(22).Mul(gn(item, "lines", 2))).AddI(10).Add(gn(item, "grow", 0))
	case "col":
		xs := items(idx(item, "col"))
		var s pysum
		for _, i := range xs {
			s.add(height(i.(D), w))
		}
		return s.val().AddI(cGapY * max(0, len(xs)-1))
	case "row":
		if stacks(item, w) {
			return height(colOf(idx(item, "row")), w)
		}
		ws, _ := rowLayout(item, w)
		xs := items(idx(item, "row"))
		m, first := I(0), true
		for j := 0; j < len(xs) && j < len(ws); j++ {
			v := height(xs[j].(D), ws[j])
			if first || v.Gt(m) {
				m = v
			}
			first = false
		}
		return m
	case "group":
		if gt(item, "collapsed") {
			return I(cGroupHead)
		}
		return I(cGroupHead).Add(height(colOf(itemsOf(item, "items")), w.SubI(2*cPad))).AddI(cPad)
	case "pages":
		pages := asL(idx(item, "pages"))
		if gt(item, "switch") {
			p := pages.At(gn(item, "active", 0).Int()).(D)
			return height(colOf(itemsOf(p, "items")), w)
		}
		m, first := I(0), true
		for _, p := range *pages {
			v := height(colOf(itemsOf(p.(D), "items")), w.SubI(2*cPad))
			if first || v.Gt(m) {
				m = v
			}
			first = false
		}
		if first {
			py.Throw("ValueError", "max() iterable argument is empty")
		}
		return I(cTabHead).Add(m).AddI(cPad)
	case "table":
		tb := 0
		if gt(item, "toolbar") {
			tb = cH + cGapY
		}
		grp := 0
		for _, c := range colsOf(item) {
			if gt(c, "group") {
				grp = 24
				break
			}
		}
		body := nmax(I(pyLen(getOr(item, "rows", newL()))), gn(item, "visible_rows", 3), I(1))
		return I(tb + grp).Add(I(32).Mul(body.AddI(1))).AddI(6)
	case "image":
		return gn(item, "height", 200)
	}
	py.Throw("ValueError", k)
	return N{}
}

func radioW(item D) N {
	opts := items(getOr(item, "options", newL()))
	var s pysum
	pad := 30
	if gt(item, "tumbler") {
		pad = cTumblerPad
	}
	for _, o := range opts {
		s.add(tw(o).AddI(pad))
	}
	return s.val()
}

func hintW(item D) int {
	if gt(item, "hint") {
		return cHintW
	}
	return 0
}

// intrinsic – естественная ширина элемента; ok=false – тянется.
func intrinsic(item D) on {
	k := KindOf(item)
	switch {
	case k == "label" || k == "link":
		if gt(item, "stretch") {
			return none
		}
		return some(tw(idx(item, k)))
	case k == "check":
		c := I(0)
		if truthy(capOf(item, "check")) {
			c = tw(capOf(item, "check"))
		}
		return some(c.AddI(26))
	case k == "radio":
		lab := I(0)
		if truthy(capOf(item, "radio")) {
			lab = tw(capS(item, "radio") + ":").AddI(cLabelGap)
		}
		return some(lab.Add(radioW(item)))
	case k == "buttons":
		if gt(item, "bar") && !gt(item, "natural") {
			return none
		}
		var s pysum
		for _, b := range items(idx(item, "buttons")) {
			s.add(buttonW(b.(D)).AddI(2))
		}
		return some(s.val())
	case k == "field":
		f := fw(item)
		if f.ok && f.V != 0 && gt(item, "title_top") {
			a := I(0)
			if truthy(capOf(item, "field")) {
				a = tw(capS(item, "field") + ":")
			}
			return some(nmax(a, f.N.AddI(hintW(item)).Add(tipW(item))))
		}
		if f.ok && f.V != 0 {
			lab := I(0)
			if truthy(capOf(item, "field")) {
				lab = tw(capS(item, "field") + ":").AddI(cLabelGap)
			}
			return some(lab.Add(f.N).AddI(hintW(item)).Add(tipW(item)))
		}
	}
	if (k == "col" || k == "row" || k == "group") && gt(item, "stretch") {
		return none
	}
	if k == "image" {
		v := get(item, "width")
		if v == nil {
			return none
		}
		return some(num(v))
	}
	if k == "memo" && gt(item, "width") {
		lab := I(0)
		if gt(item, "title_left") && truthy(capOf(item, "memo")) {
			lab = tw(capS(item, "memo") + ":").AddI(cLabelGap)
		}
		return some(lab.Add(num(idx(item, "width"))))
	}
	if k == "col" {
		xs := items(idx(item, "col"))
		lw := labelWidth(xs)
		var ws []N
		for _, i := range xs {
			v := inCol(i.(D), lw)
			if !v.ok {
				return none
			}
			ws = append(ws, v.N)
		}
		if len(ws) == 0 {
			return none
		}
		return some(nmax(ws[0], ws[1:]...))
	}
	if k == "row" && !gt(item, "weights") {
		xs := items(idx(item, "row"))
		var ws []N
		missing := false
		for _, i := range xs {
			v := intrinsic(i.(D))
			if !v.ok {
				missing = true
			}
			ws = append(ws, v.N)
		}
		if len(ws) == 0 || missing {
			return none
		}
		return some(nsum(ws).AddI(12 * (len(ws) - 1)))
	}
	if k == "group" && !gt(item, "collapsed") {
		inner := intrinsic(colOf(itemsOf(item, "items")))
		if !inner.ok {
			return none
		}
		return some(inner.AddI(2 * cPad))
	}
	if k == "pages" && gt(item, "switch") && truthy(idx(item, "pages")) {
		p := asL(idx(item, "pages")).At(gn(item, "active", 0).Int()).(D)
		return intrinsic(colOf(itemsOf(p, "items")))
	}
	return none
}

// inCol – _in_col: ширина элемента в вертикальной группе с колонкой заголовков lw.
func inCol(item D, lw N) on {
	k := KindOf(item)
	if k == "field" && truthy(capOf(item, "field")) && lw.V != 0 && !gt(item, "title_top") {
		f := fw(item)
		if f.ok && f.V != 0 {
			return some(lw.AddI(cLabelGap).Add(f.N).AddI(hintW(item)).Add(tipW(item)))
		}
		return none
	}
	if k == "check" && lw.V != 0 {
		return some(lw.AddI(cLabelGap).Add(intrinsic(item).N))
	}
	if k == "memo" && gt(item, "title_left") && truthy(capOf(item, "memo")) && lw.V != 0 {
		if gt(item, "width") {
			return some(lw.AddI(cLabelGap).Add(num(idx(item, "width"))))
		}
		return none
	}
	return intrinsic(item)
}

// basis – базовая ширина тянущегося элемента; ok=false – неизвестна.
func basis(item D) on {
	k := KindOf(item)
	if v := intrinsic(item); v.ok {
		return v
	}
	if k == "label" || k == "link" {
		return some(tw(idx(item, k)))
	}
	if (k == "field" || k == "memo") && gt(item, "basis") {
		c := capOf(item, k)
		left := truthy(c) && (k == "field" && !gt(item, "title_top") || k == "memo" && gt(item, "title_left"))
		v := I(0)
		if left {
			v = tw(capS(item, k) + ":").AddI(cLabelGap)
		}
		v = v.Add(num(idx(item, "basis"))).AddI(hintW(item))
		if k == "field" {
			v = v.Add(tipW(item))
		}
		return some(v)
	}
	if k == "col" {
		xs := items(idx(item, "col"))
		lw := labelWidth(xs)
		var ws []N
		missing := false
		for _, i := range xs {
			v := basisInCol(i.(D), lw)
			if !v.ok {
				missing = true
			}
			ws = append(ws, v.N)
		}
		if len(ws) == 0 || missing {
			return none
		}
		return some(nmax(ws[0], ws[1:]...))
	}
	if k == "row" && !gt(item, "weights") {
		xs := items(idx(item, "row"))
		var ws []N
		missing := false
		for _, i := range xs {
			v := basis(i.(D))
			if !v.ok {
				missing = true
			}
			ws = append(ws, v.N)
		}
		if len(ws) == 0 || missing {
			return none
		}
		return some(nsum(ws).Add(rowGap(item).MulI(len(ws) - 1)))
	}
	if k == "group" && !gt(item, "collapsed") {
		inner := basis(colOf(itemsOf(item, "items")))
		if !inner.ok {
			return none
		}
		return some(inner.AddI(2 * cPad))
	}
	if k == "pages" && truthy(idx(item, "pages")) {
		pages := asL(idx(item, "pages"))
		if gt(item, "switch") {
			p := pages.At(gn(item, "active", 0).Int()).(D)
			return basis(colOf(itemsOf(p, "items")))
		}
		var ws []N
		missing := false
		for _, p := range *pages {
			v := basis(colOf(itemsOf(p.(D), "items")))
			if !v.ok {
				missing = true
			}
			ws = append(ws, v.N)
		}
		if missing {
			return none
		}
		return some(nmax(ws[0], ws[1:]...).AddI(2 * cPad))
	}
	return none
}

func basisInCol(item D, lw N) on {
	k := KindOf(item)
	if (k == "field" || k == "memo") && gt(item, "basis") && lw.V != 0 && truthy(capOf(item, k)) &&
		(k == "field" && !gt(item, "title_top") || k == "memo" && gt(item, "title_left")) {
		return some(lw.AddI(cLabelGap).Add(basis(with(item, "nolabel", true)).N))
	}
	if v := inCol(item, lw); v.ok {
		return v
	}
	return basis(item)
}

// tipW – место под расширенную подсказку справа от поля.
func tipW(item D) N {
	if gt(item, "tip") && !pyEq(get(item, "tip_pos"), "bottom") {
		return tw(idx(item, "tip")).AddI(cLabelGap)
	}
	return I(0)
}

// minWidth – минимальная ширина, при которой элемент ещё читается.
func minWidth(item D) N {
	k := KindOf(item)
	switch {
	case k == "field":
		lab := I(0)
		if truthy(capOf(item, "field")) {
			lab = tw(capS(item, "field") + ":").AddI(cLabelGap)
		}
		if gt(item, "title_top") {
			return nmax(lab.SubI(cLabelGap), nmin(I(140), fw(item).orN(I(140))))
		}
		return lab.Add(nmin(I(140), fw(item).orN(I(140)))).AddI(hintW(item))
	case k == "buttons" && gt(item, "bar"):
		var s pysum
		for _, b := range items(idx(item, "buttons")) {
			s.add(buttonW(b.(D)).AddI(2))
		}
		return nmin(s.val(), I(160))
	case (k == "label" || k == "link") && gt(item, "stretch"):
		if truthy(idx(item, k)) {
			return tw(idx(item, k))
		}
		return I(0)
	case k == "check" || k == "radio" || k == "label" || k == "link" || k == "buttons":
		v := intrinsic(item)
		if !v.ok {
			py.Throw("TypeError", "'>' not supported between instances of 'NoneType' and 'int'")
		}
		return v.N
	case k == "memo":
		return I(220)
	case k == "table":
		return nmin(I(55*pyLen(idx(item, "columns"))+4), I(2*55+4))
	case k == "image":
		return gn(item, "width", 0).orZeroTo(200)
	case k == "col":
		m, first := I(0), true
		for _, i := range items(idx(item, "col")) {
			v := minWidth(i.(D))
			if first || v.Gt(m) {
				m = v
			}
			first = false
		}
		return m
	case k == "row":
		xs := items(idx(item, "row"))
		mins := make([]N, len(xs))
		for j, i := range xs {
			mins[j] = minWidth(i.(D))
		}
		if gt(item, "weights") {
			return nsum(mins).AddI(cGapX * max(0, len(mins)-1))
		}
		if pyEq(get(item, "wrap"), false) && isBoolFalse(get(item, "wrap")) {
			return nsum(mins).Add(rowGap(item).MulI(max(0, len(mins)-1)))
		}
		if len(mins) == 0 {
			return I(0)
		}
		return nmax(mins[0], mins[1:]...)
	case k == "group":
		return minWidth(colOf(itemsOf(item, "items"))).AddI(2 * cPad)
	case k == "pages":
		m, first := I(0), true
		for _, p := range items(idx(item, "pages")) {
			v := minWidth(colOf(itemsOf(p.(D), "items")))
			if first || v.Gt(m) {
				m = v
			}
			first = false
		}
		if gt(item, "switch") {
			return m
		}
		return m.AddI(2 * cPad)
	}
	return I(0)
}

// orZeroTo – (v or d): ноль – d.
func (a N) orZeroTo(d int) N {
	if a.V == 0 {
		return I(d)
	}
	return a
}

func isBoolFalse(v any) bool {
	b, ok := v.(bool)
	return ok && !b
}

func rowGap(item D) N {
	for _, i := range items(idx(item, "row")) {
		if !intrinsic(i.(D)).ok {
			return I(cGapX)
		}
	}
	return I(12)
}

// stacks – горизонтальная группа, которой не хватает ширины, раскладывается столбиком.
func stacks(item D, w N) bool {
	if gt(item, "weights") {
		return false
	}
	xs := items(idx(item, "row"))
	var s pysum
	for _, i := range xs {
		s.add(minWidth(i.(D)))
	}
	return s.val().Add(rowGap(item).MulI(len(xs) - 1)).Gt(w)
}

// rowLayout – ширины детей горизонтальной группы и зазор.
func rowLayout(item D, w N) ([]N, N) {
	xs := items(idx(item, "row"))
	n := len(xs)
	if gt(item, "weights") {
		wts := items(idx(item, "weights"))
		free := w.Sub(I(cGapX * (n - 1)))
		var sw pysum
		for _, x := range wts {
			sw.add(num(x))
		}
		out := make([]N, len(wts))
		for i, x := range wts {
			out[i] = free.Mul(num(x)).Div(sw.val())
		}
		return out, I(cGapX)
	}
	intr := make([]on, n)
	var flex []int
	for i, x := range xs {
		intr[i] = intrinsic(x.(D))
		if !intr[i].ok {
			flex = append(flex, i)
		}
	}
	gap := I(12)
	if len(flex) > 0 {
		gap = I(cGapX)
	}
	sumIntr := func() N {
		var s pysum
		for _, v := range intr {
			if v.ok {
				s.add(v.N)
			}
		}
		return s.val()
	}
	free := w.Sub(gap.MulI(n - 1)).Sub(sumIntr())
	mw := func(i int) N { return minWidth(xs[i].(D)) }
	if len(flex) > 0 {
		var needS pysum
		for _, i := range flex {
			needS.add(nmax(I(80), mw(i)))
		}
		need := needS.val()
		spare := py.NewDict[int, N]()
		for i, v := range intr {
			if v.ok && v.N.Gt(mw(i)) {
				spare.Set(i, v.N.Sub(mw(i)))
			}
		}
		if free.Lt(need) && spare.Len() > 0 {
			var ss pysum
			for _, v := range spare.All() {
				ss.add(v)
			}
			cut := nmin(ss.val(), need.Sub(free))
			for i, v := range intr {
				if s, ok := spare.Get(i); ok {
					var ss2 pysum
					for _, x := range spare.All() {
						ss2.add(x)
					}
					intr[i] = some(v.N.Sub(s.Mul(cut).Div(ss2.val())))
				}
			}
			free = w.Sub(gap.MulI(n - 1)).Sub(sumIntr())
		}
		mins := py.NewDict[int, N]()
		for _, i := range flex {
			mins.Set(i, mw(i))
		}
		sumMins := func() N {
			var s pysum
			for _, v := range mins.All() {
				s.add(v)
			}
			return s.val()
		}
		bases := make([]on, len(flex))
		allB := true
		for j, i := range flex {
			bases[j] = basis(xs[i].(D))
			if !bases[j].ok || bases[j].V == 0 {
				allB = false
			}
		}
		if len(flex) > 1 && allB && free.Ge(sumMins()) {
			bd := py.NewDict[int, N]()
			for j, i := range flex {
				bd.Set(i, bases[j].N)
			}
			share := proportional(free, bd, mins)
			out := make([]N, n)
			for i, v := range intr {
				if v.ok {
					out[i] = v.N
				} else {
					out[i], _ = share.Get(i)
				}
			}
			return out, gap
		}
		if isBoolFalse(get(item, "wrap")) && free.Ge(sumMins()) {
			anyLow := false
			for _, i := range flex {
				m, _ := mins.Get(i)
				if free.Div(I(len(flex))).Lt(m) {
					anyLow = true
					break
				}
			}
			if anyLow {
				extra := free.Sub(sumMins()).Div(I(len(flex)))
				out := make([]N, n)
				for i, v := range intr {
					if v.ok {
						out[i] = v.N
					} else {
						m, _ := mins.Get(i)
						out[i] = m.Add(extra)
					}
				}
				return out, gap
			}
		}
		out := make([]N, n)
		for i, v := range intr {
			if v.ok {
				out[i] = v.N
			} else {
				out[i] = nmax(I(80), free.Div(I(len(flex))))
			}
		}
		return out, gap
	}
	out := make([]N, n)
	for i, v := range intr {
		out[i] = v.N
	}
	if free.Lt(I(0)) {
		room := py.NewDict[int, N]()
		for i, v := range out {
			if v.Gt(mw(i)) {
				room.Set(i, v.Sub(mw(i)))
			}
		}
		if room.Len() > 0 {
			sr := func() N {
				var s pysum
				for _, v := range room.All() {
					s.add(v)
				}
				return s.val()
			}
			cut := nmin(free.Neg(), sr())
			res := make([]N, n)
			for i, v := range out {
				if r, ok := room.Get(i); ok {
					res[i] = v.Sub(r.Mul(cut).Div(sr()))
				} else {
					res[i] = v
				}
			}
			return res, gap
		}
	}
	return out, gap
}

// proportional – free, поделённое пропорционально bases; кому доля меньше его минимума, тот получает минимум,
// остальные делят остаток – так же, пропорционально.
func proportional(free N, bases, mins *py.Dict[int, N]) *py.Dict[int, N] {
	left := bases.Copy()
	fixed := py.NewDict[int, N]()
	for left.Len() > 0 {
		rest := free
		var sf pysum
		for _, v := range fixed.All() {
			sf.add(v)
		}
		rest = free.Sub(sf.val())
		share := py.NewDict[int, N]()
		for i, b := range left.All() {
			var sl pysum
			for _, v := range left.All() {
				sl.add(v)
			}
			share.Set(i, rest.Mul(b).Div(sl.val()))
		}
		var low []int
		for _, i := range left.Keys() {
			s, _ := share.Get(i)
			m, _ := mins.Get(i)
			if s.Lt(nmax(I(80), m)) {
				low = append(low, i)
			}
		}
		if len(low) == 0 {
			out := fixed.Copy()
			for i, v := range share.All() {
				out.Set(i, v)
			}
			return out
		}
		for _, i := range low {
			m, _ := mins.Get(i)
			fixed.Set(i, nmax(I(80), m))
			left.Delete(i)
		}
	}
	return fixed
}

// vgrows – тянется ли элемент по высоте.
func vgrows(item D) bool {
	k := KindOf(item)
	switch k {
	case "memo", "label":
		return gt(item, "vstretch")
	case "col", "row":
		for _, i := range items(idx(item, k)) {
			if vgrows(i.(D)) {
				return true
			}
		}
		return false
	case "group":
		if gt(item, "collapsed") {
			return false
		}
		for _, i := range items(itemsOf(item, "items")) {
			if vgrows(i.(D)) {
				return true
			}
		}
		return false
	case "pages":
		if !truthy(idx(item, "pages")) {
			return false
		}
		pages := items(idx(item, "pages"))
		if gt(item, "switch") {
			pages = []any{asL(idx(item, "pages")).At(gn(item, "active", 0).Int())}
		}
		for _, p := range pages {
			for _, i := range items(itemsOf(p.(D), "items")) {
				if vgrows(i.(D)) {
					return true
				}
			}
		}
	}
	return false
}

// fill – элемент шириной w, растянутый по высоте до target.
func fill(item D, w, target N) D {
	extra := target.Sub(height(item, w))
	if extra.Le(I(0)) || !vgrows(item) {
		return item
	}
	k := KindOf(item)
	switch {
	case k == "memo" || k == "label":
		return with(item, "grow", gn(item, "grow", 0).Add(extra))
	case k == "col":
		xs := items(idx(item, "col"))
		var gi []int
		for i, it := range xs {
			if vgrows(it.(D)) {
				gi = append(gi, i)
			}
		}
		out := newL()
		for i, it := range xs {
			if containsInt(gi, i) {
				out.Append(fill(it.(D), w, height(it.(D), w).Add(extra.Div(I(len(gi))))))
			} else {
				out.Append(it)
			}
		}
		return with(item, "col", out)
	case k == "row" && stacks(item, w):
		return with(item, "row", idx(fill(colOf(idx(item, "row")), w, target), "col"))
	case k == "row":
		ws, _ := rowLayout(item, w)
		out := newL()
		xs := items(idx(item, "row"))
		for j := 0; j < len(xs) && j < len(ws); j++ {
			out.Append(fill(xs[j].(D), ws[j], target))
		}
		return with(item, "row", out)
	case k == "group":
		return with(item, "items", idx(fill(colOf(idx(item, "items")), w.SubI(2*cPad),
			target.SubI(cGroupHead).SubI(cPad)), "col"))
	case k == "pages" && gt(item, "switch"):
		a := gn(item, "active", 0).Int()
		out := newL()
		for i, p := range items(idx(item, "pages")) {
			if i == a {
				pd := p.(D)
				out.Append(with(pd, "items", idx(fill(colOf(itemsOf(pd, "items")), w, target), "col")))
			} else {
				out.Append(p)
			}
		}
		return with(item, "pages", out)
	case k == "pages":
		out := newL()
		for _, p := range items(idx(item, "pages")) {
			pd := p.(D)
			out.Append(with(pd, "items", idx(fill(colOf(itemsOf(pd, "items")), w.SubI(2*cPad),
				target.SubI(cTabHead).SubI(cPad)), "col")))
		}
		return with(item, "pages", out)
	}
	return item
}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ---------- раскладка ----------

// place – разместить элемент в (x, y) шириной w; lw – ширина колонки подписей. → высота.
func place(item D, ctx *Ctx, x, y, w, lw N) N {
	k := KindOf(item)
	h := height(item, w)
	if ch := get(item, "change"); (pyEq(ch, "new") || pyEq(ch, "changed")) && !ctx.locked {
		g := ctx.add("transparent", x.SubI(cHL), y.SubI(cHL), pn(w.AddI(2*cHL)), pn(h.AddI(2*cHL)),
			newD("background", Highlight), nil)
		place(with(item, "change", nil), ctx.sub(g, nil, ctx.hidden, true), I(cHL), I(cHL), w, lw)
		return h
	}
	ctx = ctx.within(get(item, "name"))
	switch {
	case k == "field":
		placeField(item, ctx, x, y, w, lw)
	case k == "check":
		c := capOf(item, "check")
		cx := x
		if lw.V != 0 {
			cx = x.Add(lw.AddI(cLabelGap))
		}
		cwText := I(0)
		if truthy(c) {
			cwText = tw(c)
		}
		cw := nmax(I(26), nmin(w.Sub(cx.Sub(x)), cwText.AddI(26)))
		ctx.add("checkbox", cx, y, pn(cw), pn(I(cH)), newD("text", c, "checked", gt(item, "value")), item)
		ctx.mark(item, cx, y, cw, I(cH))
	case k == "radio":
		cx := x
		if truthy(capOf(item, "radio")) {
			lab := capS(item, "radio") + ":"
			ctx.add("text", cx, y, pn(tw(lab)), pn(I(cH)), textData(lab), nil)
			cx = cx.Add(tw(lab).AddI(cLabelGap))
		}
		opts := items(getOr(item, "options", newL()))
		rw := nmin(w.Sub(cx.Sub(x)), radioW(item))
		options := newL()
		val := getOr(item, "value", 0)
		for i, o := range opts {
			options.Append(newD("id", NewID(), "title", o, "isActive", pyEq(i, val)))
		}
		if gt(item, "tumbler") {
			ctx.add("segmentTabs", cx, y, pn(rw), pn(I(cH)), newD("options", options), item)
		} else {
			ctx.add("radio", cx, y, pn(rw), pn(I(cH)), newD("text", "", "checked", true, "options", options), item)
		}
		more := []kv2{{"input", rect4{cx, y, rw, I(cH)}}}
		if cx.Gt(x) {
			more = append(more, kv2{"label", rect4{x, y, cx.Sub(x).SubI(cLabelGap), I(cH)}})
		}
		ctx.mark(item, x, y, cx.Add(rw).Sub(x), I(cH), more...)
	case k == "memo" && gt(item, "title_left") && truthy(capOf(item, "memo")):
		lab := sadd(idx(item, "memo"), ":")
		if lw.V == 0 {
			lw = tw(lab)
		}
		ctx.add("text", x, y, pn(lw), pn(I(cH)), textData(lab), nil)
		fx := x.Add(lw).AddI(cLabelGap)
		mw := nmax(I(40), nmin(orNum(get(item, "width"), 1000000), w.Sub(fx.Sub(x))))
		ctx.add("comment", fx, y, pn(mw), pn(h), newD("text", pyStr(getOr(item, "value", ""))), item)
		ctx.mark(item, x, y, fx.Add(mw).Sub(x), h, kv2{"input", rect4{fx, y, mw, h}}, kv2{"label", rect4{x, y, lw, I(cH)}})
	case k == "memo":
		top := memoLabelH(item)
		if top.V != 0 {
			lab := sadd(idx(item, "memo"), ":")
			d := textData(lab)
			d.Set("textValign", "top")
			ctx.add("text", x, y, pn(nmin(w, tw(lab))), pn(top), d, nil)
		}
		mw := nmax(I(40), nmin(orNum(get(item, "width"), 1000000), w))
		if get(item, "sheet") != nil || pyEq(get(item, "doc"), "spreadsheet") && gt(item, "status") {
			ctx.add("sheet", x, y.Add(top), pn(mw), pn(h.Sub(top)), sheetData(item), item)
		} else {
			ctx.add("comment", x, y.Add(top), pn(mw), pn(h.Sub(top)),
				newD("text", pyStr(or(get(item, "status"), getOr(item, "value", "")))), item)
		}
		more := []kv2{{"input", rect4{x, y.Add(top), mw, h.Sub(top)}}}
		if top.V != 0 {
			more = append(more, kv2{"label", rect4{x, y, nmin(w, tw(sadd(idx(item, "memo"), ":"))), top}})
		}
		ctx.mark(item, x, y, mw, h, more...)
	case k == "label":
		if truthy(idx(item, "label")) {
			ctx.add("text", x, y, pn(nmin(w, tw(idx(item, "label")))), pn(h), textData(idx(item, "label")), item)
		}
		ctx.mark(item, x, y, nmin(w, tw(idx(item, "label"))), h)
	case k == "link":
		ctx.add("link", x, y, pn(nmin(w, tw(idx(item, "link")))), pn(I(cH)), newD("text", idx(item, "link")), nil)
		ctx.mark(item, x, y, nmin(w, tw(idx(item, "link"))), I(cH))
	case k == "buttons":
		btns := asL(idx(item, "buttons"))
		if gt(item, "bar") {
			margin := 8
			if gt(item, "natural") {
				margin = 0
			}
			btns = fitBar(btns, w, margin)
		}
		placeButtons(btns, ctx, x, y, w, "body")
	case k == "col":
		ctx.mark(item, x, y, w, h)
		xs := items(idx(item, "col"))
		lw2 := labelWidth(xs)
		cy := y
		for _, ii := range xs {
			i := ii.(D)
			var iw on
			if gt(item, "align") || gt(i, "hpos") {
				iw = inCol(i, lw2)
			}
			if iw.ok && iw.Lt(w) {
				f := Fl(0.5)
				if pyEq(get(i, "hpos"), "right") || pyEq(get(item, "align"), "right") {
					f = I(1)
				}
				dx := w.Sub(iw.N).Mul(f)
				cy = cy.Add(place(i, ctx, x.Add(dx), cy, iw.N, lw2).AddI(cGapY))
			} else {
				cy = cy.Add(place(i, ctx, x, cy, w, lw2).AddI(cGapY))
			}
		}
	case k == "row" && stacks(item, w):
		ctx.mark(item, x, y, w, h, kv2{"stacked", true})
		place(colOf(idx(item, "row")), ctx, x, y, w, I(0))
	case k == "row":
		ctx.mark(item, x, y, w, h)
		cx := x
		ws, gap := rowLayout(item, w)
		rest := w.Sub(nsum(ws)).Sub(gap.MulI(len(ws) - 1))
		if gt(item, "align") && rest.Gt(I(0)) {
			f := Fl(0.5)
			if pyEq(idx(item, "align"), "right") {
				f = I(1)
			}
			cx = cx.Add(rest.Mul(f))
			rest = I(0)
		}
		xs := items(idx(item, "row"))
		right := -1
		for j, i := range xs {
			if pyEq(get(i.(D), "hpos"), "right") {
				right = j
				break
			}
		}
		for j := 0; j < len(xs) && j < len(ws); j++ {
			if j == right && rest.Gt(I(0)) {
				cx = cx.Add(rest)
			}
			cw := ws[j]
			place(fill(xs[j].(D), cw, h), ctx, cx, y, cw, I(0))
			cx = cx.Add(cw.Add(gap))
		}
	case k == "group":
		g := ctx.add("group", x, y, pn(w), pn(h), newD("text", idx(item, "group"), "collapsed", gt(item, "collapsed"),
			"isVisibleOptions", true), nil)
		ctx.mark(item, x, y, w, h)
		if !gt(item, "collapsed") {
			place(colOf(itemsOf(item, "items")), ctx.sub(g, nil, ctx.hidden, false), I(cPad), I(cGroupHead),
				w.SubI(2*cPad), I(0))
		}
	case k == "pages" && gt(item, "switch"):
		ctx.mark(item, x, y, w, h, kv2{"switch", true})
		cur := asL(idx(item, "pages")).At(gn(item, "active", 0).Int()).(D)
		ctx.mark(newD("name", get(cur, "name"), "_page", get(cur, "title")), x, y, w, h,
			kv2{"title", get(cur, "title")}, kv2{"active", true})
		place(colOf(itemsOf(cur, "items")), ctx.within(get(cur, "name")), x, y, w, I(0))
	case k == "pages":
		pages := items(idx(item, "pages"))
		active := getOr(item, "active", 0)
		opts := newL()
		for i, p := range pages {
			opts.Append(newD("id", NewID(), "title", idx(p.(D), "title"), "isActive", pyEq(i, active)))
		}
		t := ctx.add("tabs", x, y, pn(w), pn(h), newD("options", opts), nil)
		ctx.mark(item, x, y, w, h)
		for i, pp := range pages {
			p := pp.(D)
			oid := idx((*opts)[i].(D), "id")
			inner := ctx.sub(t, oid, ctx.hidden || !pyEq(i, active), false)
			inner.mark(newD("name", get(p, "name"), "_page", idx(p, "title")), I(0), I(0), w, h,
				kv2{"title", idx(p, "title")}, kv2{"active", pyEq(i, active)}, kv2{"index", i})
			place(colOf(itemsOf(p, "items")), inner.within(get(p, "name")), I(cPad), I(cTabHead), w.SubI(2*cPad), I(0))
		}
	case k == "table":
		placeTable(item, ctx, x, y, w)
	case k == "image":
		if v := get(item, "width"); truthy(v) {
			w = nmin(w, num(v))
		}
		data := newD()
		if gt(item, "image") {
			data = newD("src", idx(item, "image"))
		}
		ctx.add("image", x, y, pn(w), pn(h), data, nil)
		ctx.mark(item, x, y, w, h)
	}
	return h
}

func textData(s any) D {
	return newD("text", s, "textAlign", "left", "textValign", "middle", "description", "")
}

// sheetData – данные узла sheet: лист результата или вывода по макету целиком; без результата – пустой лист с
// надписью состояния.
func sheetData(item D) D {
	sheet := asD(get(item, "sheet"))
	if !truthy(get(item, "sheet")) {
		sheet = newD("columns", newL(), "rows", newL(), "cells", newL())
	}
	nrow := pyLen(idx(sheet, "rows"))
	data := newD("columns", idx(sheet, "columns"), "rows", idx(sheet, "rows"), "styles", or(get(sheet, "styles"), newL()),
		"cells", idx(sheet, "cells"), "outline", or(get(sheet, "outline"), newL()))
	breaks := newL()
	for _, b := range items(or(get(sheet, "breaks"), newL())) {
		if num(b).Lt(I(nrow - 1)) {
			breaks.Append(b)
		}
	}
	if breaks.Len() > 0 {
		data.Set("breaks", breaks)
	}
	if gt(sheet, "fix") {
		data.Set("fix", idx(sheet, "fix"))
	}
	if gt(item, "status") && get(item, "sheet") == nil {
		data.Set("state", idx(item, "status"))
		if gt(item, "sheet_why") {
			data.Set("why", idx(item, "sheet_why"))
		}
	}
	return data
}

var reDateVal = pyre.MustCompile(`\d\d\.\d\d\.\d{4}`, 0)

func placeField(item D, ctx *Ctx, x, y, w, lw N) {
	lab := ""
	if truthy(capOf(item, "field")) {
		lab = capS(item, "field") + ":"
	}
	if lab != "" && gt(item, "title_top") {
		twl := nmin(w, tw(lab))
		ctx.add("text", x, y, pn(twl), pn(I(cTopLabelH)), textData(lab), nil)
		placeField(with(item, "nolabel", true), ctx, x, y.AddI(cTopLabelH), w, I(0))
		var rec D
		if ctx.trace != nil {
			rec = asD(get(getOr(ctx.trace, "items", newD()), pyStr(get(item, "name"))))
			if !gt(item, "name") {
				rec = asD(get(getOr(ctx.trace, "items", newD()), "\x00none"))
			}
		}
		if truthy(rec) {
			in := items(idx(rec, "input"))
			ix, iy, iw, ih := num(in[0]), num(in[1]), num(in[2]), num(in[3])
			ctx.mark(item, x, y, nmax(twl, ix.Sub(ctx.off[0]).Add(iw).Sub(x)), I(cTopLabelH+cH),
				kv2{"input", rect4{ix.Sub(ctx.off[0]), iy.Sub(ctx.off[1]), iw, ih}},
				kv2{"label", rect4{x, y, twl, I(cTopLabelH)}})
		}
		return
	}
	if lw.V == 0 {
		lw = I(0)
		if lab != "" {
			lw = tw(lab)
		}
	}
	if lab != "" {
		ctx.add("text", x, y, pn(lw), pn(I(cH)), textData(lab), nil)
	}
	t := getOr(item, "type", "string")
	fx := x
	if lab != "" {
		fx = x.Add(lw.AddI(cLabelGap))
	}
	var labMore []kv2
	if lab != "" {
		labMore = []kv2{{"label", rect4{x, y, lw, I(cH)}}}
	}
	if gt(item, "plain") {
		f := nmax(I(20), nmin(fw(item).orN(I(1000000)), w.Sub(fx.Sub(x))))
		val := pyStr(getOr(item, "value", ""))
		if pyEq(idx(item, "plain"), "link") {
			ctx.add("link", fx, y, pn(f), pn(I(cH)), newD("text", val), item)
		} else {
			ctx.add("text", fx, y, pn(f), pn(I(cH)), textData(val), item)
		}
		tipNode(item, ctx, fx, y, f, w.Sub(fx.Sub(x)))
		ctx.mark(item, x, y, fx.Add(f).Sub(x), I(cH), append([]kv2{{"input", rect4{fx, y, f, I(cH)}}}, labMore...)...)
		return
	}
	hint := I(hintW(item))
	f := nmax(I(40), nmin(fw(item).orN(I(1000000)), w.Sub(fx.Sub(x)).Sub(hint)))
	val := pyStr(getOr(item, "value", ""))
	btns := get(item, "field_buttons")
	if btns == nil {
		l := newL()
		if t == "ref" || t == "enum" {
			l.Append("list")
		}
		if t == "ref" {
			l.Append("open")
		}
		btns = l
	}
	inB := func(s string) bool { return has(btns, s) }
	calendar := (t == "date" || t == "datetime") && !gt(item, "readonly")
	content := "default"
	switch {
	case calendar:
		content = "calendar"
	case inB("list"):
		content = "list"
	case inB("choice"):
		content = "select"
	}
	icons := newL()
	for _, b := range []string{"clear", "open", "spin"} {
		if inB(b) {
			if b == "spin" {
				icons.Append("step")
			} else {
				icons.Append(b)
			}
		}
	}
	data := newD("text", val, "placeholder", getOr(item, "placeholder", ""), "description", "", "contentType", content,
		"actions", newD("icons", icons, "required", gt(item, "required")))
	if calendar {
		d, tm := val, ""
		if reDateVal.Match(val) != nil {
			if i := indexByte(val, ' '); i >= 0 {
				d, tm = val[:i], val[i+1:]
			} else {
				d, tm = val, ""
			}
		}
		if t != "datetime" {
			tm = ""
		}
		data.Set("dates", newD("date", d, "time", tm))
	}
	ctx.add("input", fx, y, pn(f), pn(I(cH)), data, item)
	if hint.V != 0 {
		ctx.add("link", fx.Add(f).AddI(4), y, pn(I(cHintW-4)), pn(I(cH)), newD("text", "?"), nil)
	}
	tipNode(item, ctx, fx, y, f.Add(hint), w.Sub(fx.Sub(x)))
	ctx.mark(item, x, y, fx.Add(f).Add(hint).Sub(x), I(cH), append([]kv2{{"input", rect4{fx, y, f, I(cH)}}}, labMore...)...)
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func tipNode(item D, ctx *Ctx, fx, y, used, avail N) {
	if !gt(item, "tip") {
		return
	}
	tip := idx(item, "tip")
	if pyEq(get(item, "tip_pos"), "bottom") {
		ctx.add("text", fx, y.AddI(cH), pn(nmax(I(40), nmin(avail, tw(tip)))), pn(I(cTipH)), textData(tip), nil)
	} else {
		ctx.add("text", fx.Add(used).AddI(cLabelGap), y, pn(nmax(I(40), nmin(avail.Sub(used).SubI(cLabelGap), tw(tip)))),
			pn(I(cH)), textData(tip), nil)
	}
}

// pyLen – len(v).
func pyLen(v any) int {
	switch x := v.(type) {
	case string:
		return plen(x)
	case L:
		return x.Len()
	case []any:
		return len(x)
	case Tuple:
		return len(x)
	case D:
		return x.Len()
	case nil:
		py.Throw("TypeError", "object of type 'NoneType' has no len()")
	}
	py.Throw("TypeError", "object of type '"+typeName(v)+"' has no len()")
	return 0
}

// pyIndex – v[i] у списка или строки.
func pyIndex(v any, i int) any {
	switch x := v.(type) {
	case string:
		rs := []rune(x)
		if i < 0 {
			i += len(rs)
		}
		if i < 0 || i >= len(rs) {
			py.Throw("IndexError", "string index out of range")
		}
		return string(rs[i])
	case Tuple:
		if i < 0 {
			i += len(x)
		}
		if i < 0 || i >= len(x) {
			py.Throw("IndexError", "tuple index out of range")
		}
		return x[i]
	}
	xs := items(v)
	if xs == nil {
		if _, ok := v.(L); !ok {
			py.Throw("TypeError", "'"+typeName(v)+"' object is not subscriptable")
		}
	}
	if i < 0 {
		i += len(xs)
	}
	if i < 0 || i >= len(xs) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[i]
}

// pySlice – v[:n] у списка (новый список).
func pySliceL(v any, a, b int) L {
	xs := items(v)
	n := len(xs)
	a, b = clampSlice(a, n), clampSlice(b, n)
	if b < a {
		b = a
	}
	return newL(append([]any{}, xs[a:b]...)...)
}

func clampSlice(i, n int) int {
	if i < 0 {
		i += n
		if i < 0 {
			i = 0
		}
	}
	if i > n {
		i = n
	}
	return i
}

func placeTable(item D, ctx *Ctx, x, y, w N) {
	ty := y
	if gt(item, "toolbar") {
		where := or(or(get(item, "name"), get(item, "table")), "")
		placeButtons(fitBar(asL(idx(item, "toolbar")), w, 8), ctx, x, y, w, pyStr(where))
		ty = ty.AddI(cH + cGapY)
	}
	cols := colsOf(item)
	dataRows := items(getOr(item, "rows", newL()))
	fit := max(2, truncInt(w.SubI(4).FloorDiv(I(55))))
	if len(cols) > fit {
		sep := ""
		if gt(item, "note") {
			sep = "; "
		}
		item = with(item, "note", sadd(getOr(item, "note", ""), "")+sep+fmt.Sprintf("показаны %d из %d колонок", fit-1, len(cols)))
		cols = append(append([]D{}, cols[:fit-1]...), newD("title", "\u2026"))
		nr := make([]any, len(dataRows))
		for i, r := range dataRows {
			l := pySliceL(r, 0, fit-1)
			l.Append("\u2026")
			nr[i] = l
		}
		dataRows = nr
	}
	inner := w.SubI(4)
	want := make([]N, len(cols))
	for i, c := range cols {
		if v := get(c, "width"); truthy(v) {
			want[i] = num(v)
			continue
		}
		m, first := I(0), true
		for _, r := range dataRows {
			if i < pyLen(r) {
				v := tw(pyStr(pyIndex(r, i))).AddI(12)
				if first || v.Gt(m) {
					m = v
				}
				first = false
			}
		}
		want[i] = nmax(I(55), tw(idx(c, "title")).AddI(16), nmin(I(260), m))
	}
	var flex []int
	var heldS pysum
	for i, c := range cols {
		if !gt(c, "fixed") {
			flex = append(flex, i)
		} else {
			heldS.add(want[i])
		}
	}
	held := heldS.val()
	var widths []N
	if len(flex) > 0 && len(flex) < len(cols) && inner.Sub(held).Ge(I(55*len(flex))) {
		fw := make([]N, len(flex))
		for j, i := range flex {
			fw[j] = want[i]
		}
		part := fitWidths(fw, inner.Sub(held), 55)
		widths = make([]N, len(cols))
		p := 0
		for i, c := range cols {
			if !gt(c, "fixed") {
				widths[i] = part[p]
				p++
			} else {
				widths[i] = want[i]
			}
		}
	} else {
		widths = fitWidths(want, inner, 55)
	}
	groups := make([]any, len(cols))
	anyG := false
	for i, c := range cols {
		groups[i] = or(get(c, "group"), "")
		anyG = anyG || truthy(groups[i])
	}
	if anyG {
		cx, i := x.AddI(2), 0
		for i < len(cols) {
			j := i
			for j+1 < len(cols) && pyEq(groups[j+1], groups[i]) {
				j++
			}
			span := nsum(widths[i : j+1])
			if truthy(groups[i]) {
				d := textData(groups[i])
				d.Set("textAlign", "center")
				ctx.add("text", cx, ty, pn(span), pn(I(24)), d, nil)
			}
			cx = cx.Add(span)
			i = j + 1
		}
		ty = ty.AddI(24)
	}
	body := nmax(I(pyLen(getOr(item, "rows", newL()))), gn(item, "visible_rows", 3), I(1)).Int()
	head := newL()
	for i, c := range cols {
		if i >= len(widths) {
			break
		}
		pre := ""
		if pyEq(get(c, "change"), "new") {
			pre = "+ "
		}
		head.Append(newD("id", NewID(), "value", pre+sadd(idx(c, "title"), ""), "width", roundInt(widths[i])))
	}
	rows := newL(head)
	for ci := range cols {
		col := newL()
		for r := 0; r < body; r++ {
			v := ""
			if r < len(dataRows) && ci < pyLen(dataRows[r]) {
				v = pyStr(pyIndex(dataRows[r], ci))
			}
			col.Append(newD("id", NewID(), "value", v))
		}
		rows.Append(col)
	}
	ctx.add("table", x, ty, pn(w), nil, newD("rows", rows), item)
	if ctx.trace != nil {
		h := height(item, w)
		nodes := asL(idx(ctx.trace, "nodes"))
		rect := asL(idx(nodes.At(-1).(D), "rect"))
		(*rect)[3] = r1(y.Add(h).Sub(ty))
		var cm []colMark
		for i, c := range cols {
			if i >= len(widths) {
				break
			}
			cm = append(cm, colMark{idx(c, "title"), x.AddI(2).Add(nsum(widths[:i])), widths[i]})
		}
		ctx.mark(item, x, y, w, h, kv2{"grid", rect4{x, ty, w, y.Add(h).Sub(ty)}}, kv2{"columns", cm}, kv2{"rows", body})
	}
}

// fitWidths – пропорционально подогнать ширины под total, не опуская ни одну ниже minimum.
func fitWidths(want []N, total N, minimum int) []N {
	mn := I(minimum)
	fixed := make([]bool, len(want))
	widths := append([]N{}, want...)
	for range want {
		free := total
		s := I(0)
		for _, f := range fixed {
			if f {
				s = s.Add(mn)
			}
		}
		free = total.Sub(s)
		var poolS pysum
		for i, v := range want {
			if !fixed[i] {
				poolS.add(v)
			}
		}
		pool := poolS.val()
		if pool.Le(I(0)) {
			break
		}
		k := free.Div(pool)
		for i, v := range want {
			if fixed[i] {
				widths[i] = mn
			} else {
				widths[i] = v.Mul(k)
			}
		}
		var low []int
		for i, v := range widths {
			if !fixed[i] && v.Lt(mn) {
				low = append(low, i)
			}
		}
		if len(low) == 0 {
			break
		}
		for _, i := range low {
			fixed[i] = true
		}
	}
	for i, v := range widths {
		widths[i] = nmax(mn, v)
	}
	if len(widths) == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	widths[len(widths)-1] = widths[len(widths)-1].Add(total.Sub(nsum(widths)))
	return widths
}

// buttonW – _button_w: ширина кнопки.
func buttonW(b D) N {
	label := getOr(b, "button", "")
	w := I(22)
	if truthy(label) {
		w = rawTW(label).AddI(28)
	}
	if get(b, "icon") != nil {
		w = w.AddI(22)
	}
	if gt(b, "menu") {
		w = w.AddI(24)
	}
	return w
}

// placeButtons – кнопки в ряд: левые по порядку, right – от правого края.
func placeButtons(btns L, ctx *Ctx, x, y, w N, where string) {
	cx, rx := x, x.Add(w)
	for _, bb := range *btns {
		b := bb.(D)
		bw := buttonW(b)
		icons := newD()
		if ic := get(b, "icon"); ic != nil {
			if s, ok := ic.(string); ok {
				v, ok := ICONS.Get(s)
				if !ok {
					v = 85
				}
				icons.Set("left", v)
			} else {
				icons.Set("left", truncInt(num(ic)))
			}
		}
		if gt(b, "menu") {
			v, _ := ICONS.Get("more")
			icons.Set("right1", v)
		}
		data := newD("text", getOr(b, "button", ""), "description", getOr(b, "note", ""))
		if icons.Len() > 0 {
			data.Set("icons", icons)
		}
		var bx N
		if gt(b, "right") {
			rx = rx.Sub(bw)
			bx = rx
		} else {
			bx = cx
			cx = cx.Add(bw).AddI(2)
		}
		typ := "secondaryAction"
		if gt(b, "primary") {
			typ = "primaryAction"
		}
		if ch := get(b, "change"); (pyEq(ch, "new") || pyEq(ch, "changed")) && !ctx.locked {
			g := ctx.add("transparent", bx.SubI(cHL), y.SubI(cHL), pn(bw.AddI(2*cHL)), pn(I(cH+2*cHL)),
				newD("background", Highlight), nil)
			ctx.sub(g, nil, ctx.hidden, true).add(typ, I(cHL), I(cHL), pn(bw), pn(I(cH)), data, nil)
		} else {
			ctx.add(typ, bx, y, pn(bw), pn(I(cH)), data, nil)
		}
		if ctx.trace != nil {
			idx(ctx.trace, "buttons").(L).Append(newD("text", getOr(b, "button", ""), "note", getOr(b, "note", ""),
				"where", where, "rect", newL(r1(bx.Add(ctx.off[0])), r1(y.Add(ctx.off[1])), r1(bw), cH),
				"right", gt(b, "right"), "menu", gt(b, "menu"), "primary", gt(b, "primary"), "icon", get(b, "icon"),
				"hidden", ctx.hidden))
		}
	}
}

// fitBar – командная панель как в 1С: что не влезает, уходит в «Еще» – с конца; основная кнопка и помеченные
// изменением остаются.
func fitBar(btns L, w N, margin int) L {
	var right, left []D
	for _, b := range *btns {
		if gt(b.(D), "right") {
			right = append(right, b.(D))
		} else {
			left = append(left, b.(D))
		}
	}
	var sr pysum
	for _, b := range right {
		sr.add(buttonW(b).AddI(2))
	}
	avail := w.Sub(sr.val()).SubI(margin)
	var totalS pysum
	for _, b := range left {
		totalS.add(buttonW(b).AddI(2))
	}
	total := totalS.val()
	hasMore := func() bool {
		for _, b := range right {
			if pyEq(get(b, "button"), "Еще") {
				return true
			}
		}
		return false
	}
	if total.Gt(avail) && !hasMore() {
		avail = avail.Sub(buttonW(newD("button", "Еще", "menu", true)).AddI(2))
	}
	moved := map[int]bool{}
	for i := len(left) - 1; i >= 0; i-- {
		if total.Le(avail) {
			break
		}
		if gt(left[i], "primary") || gt(left[i], "change") {
			continue
		}
		moved[i] = true
		total = total.Sub(buttonW(left[i]).AddI(2))
	}
	if len(moved) == 0 {
		return btns
	}
	names := ""
	first := true
	for i, b := range left {
		if moved[i] {
			if !first {
				names += ", "
			}
			first = false
			names += pyStr(or(or(get(b, "button"), get(b, "note")), "\u2026"))
		}
	}
	if !hasMore() {
		right = append(append([]D{}, right...), newD("button", "Еще", "menu", true, "right", true))
	}
	moreNote := func(note string) string {
		if hasPrefix(note, "в «Еще»: ") {
			return note + ", " + names
		}
		pre := ""
		if note != "" {
			pre = note + "; "
		}
		return pre + "в «Еще»: " + names
	}
	out := newL()
	for i, b := range left {
		if !moved[i] {
			out.Append(b)
		}
	}
	for _, b := range right {
		if pyEq(get(b, "button"), "Еще") {
			out.Append(with(b, "note", moreNote(sadd(or(get(b, "note"), ""), ""))))
		} else {
			out.Append(b)
		}
	}
	return out
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

// grow – тело формы с высотой окна: тянущиеся по высоте забирают свободную высоту.
func grow(spec D, y, w N) L {
	body := orLGet(spec, "body")
	var stretch []int
	for i, it := range *body {
		if vgrows(it.(D)) {
			stretch = append(stretch, i)
		}
	}
	if !gt(spec, "height") || len(stretch) == 0 {
		return body
	}
	footer := I(0)
	if gt(spec, "footer") {
		footer = height(colOf(idx(spec, "footer")), w).AddI(cGapY)
	}
	free := num(idx(spec, "height")).Sub(y.Add(height(colOf(body), w)).AddI(2 * cGapY).Add(footer).AddI(cPad))
	if free.Le(I(0)) {
		return body
	}
	out := newL()
	for i, it := range *body {
		if containsInt(stretch, i) {
			out.Append(fill(it.(D), w, height(it.(D), w).Add(free.Div(I(len(stretch))))))
		} else {
			out.Append(it)
		}
	}
	return out
}

// orLGet – spec.get(k, []) списком.
func orLGet(d D, k string) L {
	v, ok := d.Get(k)
	if !ok {
		return newL()
	}
	if l, ok := v.(L); ok {
		return l
	}
	return lOf(items(v))
}

// CompileForm – compile_form: одна форма → узлы, форма первой, дальше её поддерево в порядке создания. trace – словарь
// для сверки с эталоном (места элементов по именам и кнопки, от угла формы); nil – без сверки.
func CompileForm(spec D, origin [2]any, trace D) L {
	W := gn(spec, "width", 1160)
	formID := NewID()
	innerW := W.SubI(2 * cPad)
	nav := orL(get(spec, "navigation"))
	y := I(cTitleH)
	if nav.Len() > 0 {
		y = y.AddI(cNavH)
	}
	tmp := []any{}
	if trace != nil {
		trace.Set("items", newD())
		trace.Set("nodes", newL())
		trace.Set("buttons", newL())
		trace.Set("width", W.Any())
		trace.Set("top", y.Any())
		trace.Set("pad", cPad)
	}
	ctx := &Ctx{out: &tmp, parent: formID, trace: trace}
	if gt(spec, "commands") {
		placeButtons(fitBar(asL(idx(spec, "commands")), innerW, 8), ctx, I(cPad), y, innerW, "form")
		y = y.AddI(cH + 2*cGapY)
	}
	body := grow(spec, y, innerW)
	y = y.Add(place(colOf(body), ctx, I(cPad), y, innerW, I(0)).AddI(2 * cGapY))
	if gt(spec, "footer") {
		y = y.Add(place(colOf(idx(spec, "footer")), ctx, I(cPad), y, innerW, I(0)).AddI(cGapY))
	}
	Hf := nmax(y.AddI(cPad), gn(spec, "min_height", 250))
	opts := newL()
	for i, t := range *nav {
		opts.Append(newD("id", NewID(), "title", t, "isActive", i == 0))
	}
	form := newD("id", formID, "type", "form", "position", newD("x", origin[0], "y", origin[1]),
		"width", W.Any(), "height", Hf.Any(), "style", newD("backgroundColor", "transparent"),
		"data", newD("type", "form", "text", getOr(spec, "title", "Форма"), "description", getOr(spec, "note", ""),
			"isVisibleOptions", nav.Len() > 0, "options", opts))
	return newL(append([]any{form}, tmp...)...)
}

// orNum – (v or d) числом: пусто, None или ноль – d.
func orNum(v any, d int) N {
	if truthy(v) {
		return num(v)
	}
	return I(d)
}
