// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/mxl.py
//
// Package mxl – табличный документ 1С из макетов: разбор табличного макета выгрузки (Templates/<Имя>/Ext/Template.xml,
// пространство имён http://v8.1c.ru/8.2/data/spreadsheet) и сборка документа так, как её делает платформа:
// ПолучитьОбласть → Параметры → Вывести / Присоединить, группы строк, разделители страниц, оформление областей. Выход –
// данные узла редактора sheet (как у результата отчёта на СКД, dcsresult). Только механизмы платформы: имена областей,
// параметров и макетов задаёт код конфигурации (его исполняет formcode), модель их не знает.
//
// Макет: <format> нумеруются с 1, <font> и <line> – с 0; <columns> – наборы колонок (без <id> – основной); <rowsItem> –
// строка или диапазон index..indexTo (одни данные на весь диапазон); <merge> – объединение; <namedItem> – именованные
// области (Rows, Columns, Rectangle; координаты бывают перевёрнуты). Оформление ячейки – формат колонки, поверх –
// строки, поверх – ячейки.
//
// Калибровка по кадрам 1С: граница колонки px = сумма ширин в единицах × 7/8; высота строки px = единицы / 3, 0 или
// нет – по содержимому (AutoH).
package mxl

import (
	"math"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	S    = "{http://v8.1c.ru/8.2/data/spreadsheet}"
	V8   = "{http://v8.1c.ru/8.1/data/core}"
	Pad  = 2 // поле текста ячейки слева, px
	Snap = 1 // границы колонок разных наборов ближе этого – одна граница листа, px
	// MaxRows, MaxCols – лист в узле редактора: больше – обрезается (заметка).
	MaxRows, MaxCols = 400, 160
)

var (
	// WUnit – px на единицу ширины колонки; HUnit – px на единицу высоты строки (четверть пункта). Переменные: Python
	// считает 7 / 8 и 1 / 3 в double.
	WUnit = 7.0 / 8
	HUnit = 1.0 / 3
	// DefaultW – ширина колонки без формата, единицы (int Python).
	DefaultW = Width{V: 72, Int: true}
	// autoHPt – кегль → высота строки, px.
	autoHPt = [][2]int64{{0, 13}, {8, 15}, {10, 17}, {14, 25}, {16, 29}, {18, 33}, {36, 69}}
)

// Width – ширина колонки в единицах: float из формата или int DefaultW (так в Python: в данных видно 72 и 72.0).
type Width struct {
	V   float64
	Int bool
}

// Canon – int или float.
func (w Width) Canon() any {
	if w.Int {
		return int64(w.V)
	}
	return w.V
}

// Font – шрифт макета.
type Font struct {
	Face                            string
	Pt                              float64
	Bold, Italic, Underline, Strike bool
	Ref                             string
}

// Canon – ключи в порядке Python.
func (f Font) Canon() any {
	return canon.O("face", f.Face, "pt", f.Pt, "bold", f.Bold, "italic", f.Italic, "underline", f.Underline,
		"strike", f.Strike, "ref", f.Ref)
}

// LineDef – линия макета: толщина и вид.
type LineDef struct {
	Width int
	Style string
}

// Canon – {"width", "style"}.
func (l LineDef) Canon() any { return canon.O("width", l.Width, "style", l.Style) }

// Format – формат макета: {тег: текст} в порядке XML.
type Format = *py.Dict[string, string]

// TCell – ячейка макета: формат (nil – нет), текст (nil – None) и параметр (nil – нет).
type TCell struct {
	F           *int
	Text, Param *string
}

// Canon – {"f", "text", "param"}.
func (c *TCell) Canon() any {
	return canon.O("f", optInt(c.F), "text", optStr(c.Text), "param", optStr(c.Param))
}

// TRow – строка макета: формат (высота), набор колонок, ячейки по колонкам (в порядке XML).
type TRow struct {
	Fmt   *int
	Set   string
	Cells *py.Dict[int, *TCell]
}

// Canon – {"fmt", "set", "cells": [[колонка, ячейка]]}.
func (r *TRow) Canon() any {
	cells := []any{}
	for c, x := range r.Cells.All() {
		cells = append(cells, []any{c, x})
	}
	return canon.O("fmt", optInt(r.Fmt), "set", r.Set, "cells", cells)
}

// Named – именованная область макета.
type Named struct {
	Name, Type     string
	R0, R1, C0, C1 int
	Set            string
}

// Canon – ключи в порядке Python.
func (n *Named) Canon() any {
	return canon.O("name", n.Name, "type", n.Type, "r0", n.R0, "r1", n.R1, "c0", n.C0, "c1", n.C1, "set", n.Set)
}

// Template – табличный макет: шрифты, линии, форматы, наборы колонок, строки с ячейками, объединения, именованные
// области. Неизменяем после разбора – значение исполнителя (ПолучитьМакет).
type Template struct {
	Name     string
	Fonts    []Font
	Lines    []LineDef
	Formats  []Format // [0] – пустой: форматы нумеруются с 1
	DefaultW Width
	Sets     *py.Dict[string, []Width]
	ColFmt   *py.Dict[string, *py.Dict[int, *int]]
	Rows     *py.Dict[int, *TRow] // строки диапазона index..indexTo – одни данные
	Merges   [][4]int             // строка, колонка, ещё строк, ещё колонок
	Areas    *py.Dict[string, *Named]
	Height   int
}

// IsMxlTemplate – признак макета для base (base.Template).
func (*Template) IsMxlTemplate() {}

func optInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func optStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func ip(n int) *int { return &n }

func sp(s string) *string { return &s }

var noFmt = py.NewDict[string, string]()

// num – _num(x): float(x); ok = false – не число (TypeError у None, ValueError у строки).
func num(s string, has bool) (f float64, ok bool) {
	if !has {
		return 0, false
	}
	if e := py.Catch(func() { f = py.ParseFloat(s) }); e != nil {
		return 0, false
	}
	return f, true
}

// toInt – int(x) числа Python в int Go (за int64 – OverflowError: таких макетов нет).
func toInt(v any) int {
	if x, ok := py.ToInt(v).(int64); ok {
		return int(x)
	}
	py.Throw("OverflowError", "Python int too large to convert to C ssize_t")
	return 0
}

// intNum – int(_num(x, def)).
func intNum(s string, has bool, def int) int {
	if f, ok := num(s, has); ok {
		return toInt(f)
	}
	return def
}

// atoi – int(s) строки (ValueError с текстом Python).
func atoi(s string) int {
	n, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	return toInt(py.NormBig(n))
}

// pyIndex – индекс списка Python (отрицательный – с конца); ok = false – IndexError.
func pyIndex(i, n int) (int, bool) {
	if i < 0 {
		i += n
	}
	return i, i >= 0 && i < n
}

// fmtAt – formats[i] (IndexError – пустой).
func (t *Template) fmtAt(i int) Format {
	if j, ok := pyIndex(i, len(t.Formats)); ok {
		return t.Formats[j]
	}
	return noFmt
}

// fmtOf – fmt(i): номер формата nil – пустой.
func (t *Template) fmtOf(i *int) Format {
	if i == nil {
		return noFmt
	}
	return t.fmtAt(*i)
}

// fmtText – fmt(i) у текста XML: нет, пусто, не число, вне – пустой.
func (t *Template) fmtText(s string, has bool) Format {
	if !has || py.Strip(s) == "" {
		return noFmt
	}
	n, err := py.ParseInt(s)
	if err != nil || !n.IsInt64() {
		return noFmt
	}
	return t.fmtAt(int(n.Int64()))
}

// ru – _ru: многоязычная строка → текст ru, иначе первый; нет элемента – nil.
func ru(el *etree.Element) *string {
	if el == nil {
		return nil
	}
	items := el.FindAll(V8 + "item")
	if len(items) == 0 {
		return sp(el.Text)
	}
	for _, it := range items {
		if lang, _ := it.FindText(V8 + "lang"); lang == "ru" {
			c, _ := it.FindText(V8 + "content")
			return sp(c)
		}
	}
	c, _ := items[0].FindText(V8 + "content")
	return sp(c)
}

var fmtKeys = map[string]bool{"font": true, "width": true, "height": true, "horizontalAlignment": true,
	"verticalAlignment": true, "textPlacement": true, "fillType": true, "border": true, "leftBorder": true,
	"topBorder": true, "rightBorder": true, "bottomBorder": true, "borderColor": true, "textColor": true,
	"backColor": true, "indent": true, "autoIndent": true, "hyperLink": true, "bySelectedColumns": true,
	"detailsUse": true}

func parseFormat(el *etree.Element) Format {
	out := py.NewDict[string, string]()
	for _, k := range el.Children {
		tag, ok := etree.Local(k.Tag)
		if !ok {
			py.Throw("IndexError", "list index out of range")
		}
		if tag == "format" {
			s := ""
			if r := ru(k); r != nil {
				s = *r
			}
			out.Set("format", s)
		} else if fmtKeys[tag] {
			out.Set(tag, py.Strip(k.Text))
		}
	}
	return out
}

var (
	colorNS = map[string]string{"http://v8.1c.ru/8.1/data/ui/colors/web": "web",
		"http://v8.1c.ru/8.1/data/ui/colors/windows": "win", "http://v8.1c.ru/8.1/data/ui/style": "style"}
	colorRe = pyre.MustCompile(`<(\w+) xmlns:(\w+)="([^"]+)">([^<]*)</\1>`, 0)
)

// prefixColors – _prefix_colors: цвет с пространством имён на самом элементе («<backColor xmlns:d3p1=".../web">
// d3p1:Gainsboro</backColor>») → «web:Gainsboro»: ElementTree объявления пространств имён теряет.
func prefixColors(text string) string {
	out, _ := colorRe.SubFunc(text, func(m *pyre.Match) string {
		kind, ok := colorNS[m.Group(3)]
		if !ok {
			return m.Group(0)
		}
		val := m.Group(4)
		if strings.HasPrefix(val, m.Group(2)+":") {
			_, val, _ = strings.Cut(val, ":")
		}
		return "<" + m.Group(1) + ">" + kind + ":" + val + "</" + m.Group(1) + ">"
	}, 0)
	return out
}

func repeatW(w Width, n int) []Width {
	out := make([]Width, 0, max(n, 0))
	for range n {
		out = append(out, w)
	}
	return out
}

// newTemplate – Template(text, name): ошибки разбора – паникой (*etree.ParseError, *py.Exc).
func newTemplate(text, name string) *Template {
	root, err := etree.FromString([]byte(prefixColors(text)))
	if err != nil {
		panic(err)
	}
	t := &Template{Name: name, Fonts: []Font{}, Lines: []LineDef{}, Sets: py.NewDict[string, []Width](),
		ColFmt: py.NewDict[string, *py.Dict[int, *int]](), Rows: py.NewDict[int, *TRow](), Merges: [][4]int{},
		Areas: py.NewDict[string, *Named]()}
	for _, f := range root.FindAll(S + "font") {
		face, _ := f.Get("faceName")
		if face == "" {
			face = "Arial"
		}
		h, has := f.Get("height")
		pt, ok := num(h, has)
		if !ok {
			pt = 8
		}
		attr := func(n string) string { v, _ := f.Get(n); return v }
		t.Fonts = append(t.Fonts, Font{Face: face, Pt: pt, Bold: attr("bold") == "true", Italic: attr("italic") == "true",
			Underline: attr("underline") == "true", Strike: attr("strikeout") == "true", Ref: attr("ref")})
	}
	for _, ln := range root.FindAll(S + "line") {
		w, has := ln.Get("width")
		style := "Solid"
		if st := ln.Find("{*}style"); st != nil {
			style = st.Text
			if style == "" {
				style = "Solid"
			}
			style = py.Strip(style)
		}
		t.Lines = append(t.Lines, LineDef{Width: intNum(w, has, 1), Style: style})
	}
	t.Formats = []Format{noFmt}
	for _, f := range root.FindAll(S + "format") {
		t.Formats = append(t.Formats, parseFormat(f))
	}
	dfi, dfiOK := root.FindText(S + "defaultFormatIndex")
	t.DefaultW = DefaultW
	if w, ok := t.fmtText(dfi, dfiOK).Get("width"); ok {
		if f, ok := num(w, true); ok && f != 0 {
			t.DefaultW = Width{V: f}
		}
	}
	for _, cs := range root.FindAll(S + "columns") {
		id, _ := cs.FindText(S + "id")
		key := py.Strip(id)
		size := intNum2(cs, S+"size", 0)
		widths, fmts := repeatW(t.DefaultW, size), py.NewDict[int, *int]()
		for _, ci := range cs.FindAll(S + "columnsItem") {
			i := intNum2(ci, S+"index", 0)
			fi, fiOK := ci.FindText(S + "column/" + S + "formatIndex")
			if i >= len(widths) {
				widths = append(widths, repeatW(t.DefaultW, i+1-len(widths))...)
			}
			j, ok := pyIndex(i, len(widths))
			if !ok {
				py.Throw("IndexError", "list assignment index out of range")
			}
			widths[j] = t.DefaultW
			if w, has := t.fmtText(fi, fiOK).Get("width"); has {
				if f, ok := num(w, true); ok && f != 0 {
					widths[j] = Width{V: f}
				}
			}
			if fi != "" && py.IsDigitStr(fi) {
				fmts.Set(i, ip(atoi(fi)))
			} else {
				fmts.Set(i, nil)
			}
		}
		t.Sets.Set(key, widths)
		t.ColFmt.Set(key, fmts)
	}
	t.Sets.SetDefault("", []Width{})
	t.ColFmt.SetDefault("", py.NewDict[int, *int]())
	for _, ri := range root.FindAll(S + "rowsItem") {
		a := intNum2(ri, S+"index", 0)
		b := intNum2(ri, S+"indexTo", a)
		var data *TRow
		if row := ri.Find(S + "row"); row != nil {
			data = parseRow(row)
		} else {
			data = &TRow{Cells: py.NewDict[int, *TCell]()}
		}
		for i := a; i <= b; i++ {
			t.Rows.Set(i, data)
		}
	}
	for _, m := range root.FindAll(S + "merge") {
		t.Merges = append(t.Merges, [4]int{intNum2(m, S+"r", 0), intNum2(m, S+"c", 0), intNum2(m, S+"h", 0),
			intNum2(m, S+"w", 0)})
	}
	for _, ni := range root.FindAll(S + "namedItem") {
		a := ni.Find(S + "area")
		name, _ := ni.FindText(S + "name")
		if a == nil || name == "" {
			continue
		}
		r0, r1 := intNum2(a, S+"beginRow", -1), intNum2(a, S+"endRow", -1)
		c0, c1 := intNum2(a, S+"beginColumn", -1), intNum2(a, S+"endColumn", -1)
		typ, _ := a.FindText(S + "type")
		if typ == "" {
			typ = "Rectangle"
		}
		set, _ := a.FindText(S + "columnsID")
		t.Areas.Set(py.Lower(name), &Named{Name: name, Type: typ, R0: min(r0, r1), R1: max(r0, r1), C0: min(c0, c1),
			C1: max(c0, c1), Set: py.Strip(set)})
	}
	h := 0
	if t.Rows.Len() > 0 {
		h = maxKey(t.Rows) + 1
	}
	t.Height = intNum2(root, S+"height", h)
	return t
}

// intNum2 – int(_num(el.findtext(path), def)).
func intNum2(el *etree.Element, path string, def int) int {
	s, has := el.FindText(path)
	return intNum(s, has, def)
}

func maxKey[V any](d *py.Dict[int, V]) int {
	m := math.MinInt
	for _, k := range d.Keys() {
		m = max(m, k)
	}
	return m
}

func parseRow(row *etree.Element) *TRow {
	out := &TRow{Cells: py.NewDict[int, *TCell]()}
	if f, _ := row.FindText(S + "formatIndex"); py.IsDigitStr(f) {
		out.Fmt = ip(atoi(f))
	}
	set, _ := row.FindText(S + "columnsID")
	out.Set = py.Strip(set)
	col := -1
	for _, c := range row.FindAll(S + "c") {
		if i, _ := c.FindText(S + "i"); i != "" && py.IsDigitStr(strings.TrimLeft(py.Strip(i), "-")) {
			col = atoi(i)
		} else {
			col++
		}
		inner := c.Find(S + "c")
		if inner == nil {
			continue
		}
		cell := &TCell{}
		if f, _ := inner.FindText(S + "f"); f != "" && py.IsDigitStr(f) {
			cell.F = ip(atoi(f))
		}
		cell.Text = ru(inner.Find(S + "tl"))
		if p, _ := inner.FindText(S + "parameter"); py.Strip(p) != "" {
			cell.Param = sp(py.Strip(p))
		}
		out.Cells.Set(col, cell)
	}
	return out
}

// ---------- области ----------

// Widths – widths(набор): ширины колонок набора (нет или пуст – основного).
func (t *Template) Widths(key string) []Width {
	if w, _ := t.Sets.Get(key); len(w) > 0 {
		return w
	}
	w, _ := t.Sets.Get("")
	return w
}

// Area – область макета (Template.area): строки r0..r1, колонки c0..c1 (nil – все колонки строки), набор колонок
// (nil – свой у строки).
type Area struct {
	R0, R1 int
	C0, C1 *int
	Set    *string
}

// Canon – [r0, r1, c0, c1, set] (кортеж снимка).
func (a *Area) Canon() any { return []any{a.R0, a.R1, optInt(a.C0), optInt(a.C1), optStr(a.Set)} }

// Area – area(spec): область по имени («Имя», «Строки|Колонки» – пересечение) или R1C1 («R2C1:R3C4», «R2», «R2:R3»);
// nil – области нет.
func (t *Template) Area(spec string) *Area {
	parts := strings.Split(spec, "|")
	for i := range parts {
		parts[i] = py.Strip(parts[i])
	}
	if len(parts) == 2 {
		a, b := t.one(parts[0]), t.one(parts[1])
		if a == nil || b == nil {
			return nil
		}
		r0, r1 := max(a.R0, b.R0), min(a.R1, b.R1)
		var c0, c1 *int
		var cs *string
		switch {
		case a.C0 == nil:
			c0, c1, cs = b.C0, b.C1, b.Set
		case b.C0 == nil:
			c0, c1, cs = a.C0, a.C1, a.Set
		default:
			c0, c1 = ip(max(*a.C0, *b.C0)), ip(min(*a.C1, *b.C1))
			cs = b.Set
			if cs == nil || *cs == "" {
				cs = a.Set
			}
		}
		if r1 < r0 || c0 != nil && *c1 < *c0 {
			return nil
		}
		return &Area{R0: r0, R1: r1, C0: c0, C1: c1, Set: cs}
	}
	return t.one(parts[0])
}

// last – max(height - 1, max(rows) или 0): последняя строка макета.
func (t *Template) last() int {
	m := 0
	if t.Rows.Len() > 0 {
		m = maxKey(t.Rows)
	}
	return max(t.Height-1, m)
}

func (t *Template) one(name string) *Area {
	n, ok := t.Areas.Get(py.Lower(name))
	if !ok {
		return R1C1(name)
	}
	switch n.Type {
	case "Rows":
		return &Area{R0: n.R0, R1: n.R1}
	case "Columns":
		return &Area{R0: 0, R1: t.last(), C0: ip(n.C0), C1: ip(n.C1), Set: sp(n.Set)}
	}
	a := &Area{R0: n.R0, R1: n.R1, C0: ip(n.C0), C1: ip(n.C1)}
	if n.Set != "" {
		a.Set = sp(n.Set)
	}
	return a
}

var (
	r1c1Re  = pyre.MustCompile(`\s*R(\d+)(?:C(\d+))?(?::R(\d+)(?:C(\d+))?)?\s*`, pyre.I)
	paramRe = pyre.MustCompile(`\[([^\[\]]+)\]`, 0)
)

// R1C1 – _r1c1: «R2C1:R3C4», «R2C1», «R2», «R2:R5» (с 1) → область; nil – не R1C1.
func R1C1(s string) *Area {
	m := r1c1Re.FullMatch(s)
	if m == nil {
		return nil
	}
	r0 := atoi(m.Group(1)) - 1
	r1 := r0
	if g, ok := m.GroupOK(3); ok {
		r1 = atoi(g) - 1
	}
	a := &Area{R0: min(r0, r1), R1: max(r0, r1)}
	if g, ok := m.GroupOK(2); ok {
		c0 := atoi(g) - 1
		c1 := c0
		if g4, ok := m.GroupOK(4); ok {
			c1 = atoi(g4) - 1
		}
		a.C0, a.C1 = ip(min(c0, c1)), ip(max(c0, c1))
	}
	return a
}

// c1Of – a["c1"] при заданном c0: None – TypeError выражения Python op.
func c1Of(a *Area, op string) int {
	if a.C1 == nil {
		cmpOrOp(op)
	}
	return *a.C1
}

func cmpOrOp(op string) {
	if op == "<=" {
		py.Throw("TypeError", "'<=' not supported between instances of 'int' and 'NoneType'")
	}
	py.Throw("TypeError", "unsupported operand type(s) for "+op+": 'NoneType' and 'int'")
}

// Params – params(spec): имена параметров области по имени или R1C1 (nil – нет такой области – пусто).
func (t *Template) Params(spec string) []string { return t.ParamsOf(t.Area(spec)) }

// ParamsOf – params(область): имена параметров области (ячейки с заполнением «Параметр» и [Имя] в тексте шаблона) по
// порядку.
func (t *Template) ParamsOf(a *Area) []string {
	out := py.NewDict[string, string]()
	if a == nil {
		return []string{}
	}
	for r := a.R0; r <= a.R1; r++ {
		row, ok := t.Rows.Get(r)
		if !ok {
			continue
		}
		for col, cell := range row.Cells.All() {
			if a.C0 != nil && !(*a.C0 <= col && col <= c1Of(a, "<=")) {
				continue
			}
			if cell.Param != nil {
				out.SetDefault(py.Lower(*cell.Param), *cell.Param)
			}
			if fill, _ := t.StyleKeys(row, col, cell).Get("fillType"); fill == "Template" && cell.Text != nil &&
				*cell.Text != "" {
				for _, g := range paramRe.FindAllGroups(*cell.Text) {
					out.SetDefault(py.Lower(py.Strip(g[0])), py.Strip(g[0]))
				}
			}
		}
	}
	return out.Values()
}

// NamedIn – именованная область в координатах области.
type NamedIn struct {
	Name           string
	R0, R1, C0, C1 int
}

// Canon – ключи в порядке Python.
func (n *NamedIn) Canon() any {
	return canon.O("name", n.Name, "r0", n.R0, "r1", n.R1, "c0", n.C0, "c1", n.C1)
}

// NamesIn – names_in: именованные области (Rectangle) внутри области a → {имя в нижнем регистре: область в её
// координатах}.
func (t *Template) NamesIn(a *Area) *py.Dict[string, *NamedIn] {
	out := py.NewDict[string, *NamedIn]()
	for key, n := range t.Areas.All() {
		if n.Type != "Rectangle" {
			continue
		}
		if !(a.R0 <= n.R0 && n.R1 <= a.R1) {
			continue
		}
		if a.C0 != nil && !(*a.C0 <= n.C0 && n.C1 <= c1Of(a, "<=")) {
			continue
		}
		dc := 0
		if a.C0 != nil {
			dc = *a.C0
		}
		out.Set(key, &NamedIn{Name: n.Name, R0: n.R0 - a.R0, R1: n.R1 - a.R0, C0: n.C0 - dc, C1: n.C1 - dc})
	}
	return out
}

// StyleKeys – style_keys: ключи формата ячейки: формат колонки, поверх – строки, поверх – ячейки (ширина и высота – не
// оформление).
func (t *Template) StyleKeys(row *TRow, col int, cell *TCell) Format {
	out := py.NewDict[string, string]()
	var cf *int
	if fs, ok := t.ColFmt.Get(row.Set); ok {
		cf, _ = fs.Get(col)
	}
	var cellF *int
	if cell != nil {
		cellF = cell.F
	}
	for _, f := range []Format{t.fmtOf(cf), t.fmtOf(row.Fmt), t.fmtOf(cellF)} {
		for k, v := range f.All() {
			if k != "width" && k != "height" {
				out.Set(k, v)
			}
		}
	}
	return out
}

// RowHeight – row_height: высота строки из формата, px; nil – по содержимому (0 или нет).
func (t *Template) RowHeight(row *TRow) *int {
	h := 0.0
	if row != nil {
		if s, has := t.fmtOf(row.Fmt).Get("height"); has {
			h, _ = num(s, true)
		}
	}
	if h != 0 && h > 0 {
		return ip(toInt(math.RoundToEven(h * HUnit)))
	}
	return nil
}

// ---------- разбор с кешем ----------

var (
	cacheMu sync.Mutex
	cache   = map[[2]string]*Template{}
	order   [][2]string
)

const cacheSize = 256

// Parse – parse: табличный макет из текста Template.xml (кеш по тексту) → *Template; nil – не табличный документ или
// не разобран (ParseError, ValueError). Другие исключения Python – паникой *py.Exc.
func Parse(text, name string) *Template {
	if text == "" || !strings.Contains(head(text, 2000), "v8.1c.ru/8.2/data/spreadsheet") {
		return nil
	}
	key := [2]string{text, name}
	cacheMu.Lock()
	t, ok := cache[key]
	cacheMu.Unlock()
	if ok {
		return t
	}
	t = parseNoCache(text, name)
	cacheMu.Lock()
	if _, ok := cache[key]; !ok {
		cache[key] = t
		order = append(order, key)
		if len(order) > cacheSize {
			delete(cache, order[0])
			order = order[1:]
		}
	}
	cacheMu.Unlock()
	return t
}

func parseNoCache(text, name string) (t *Template) {
	defer func() {
		if x := recover(); x != nil {
			switch e := x.(type) {
			case *etree.ParseError:
				t = nil
				return
			case *py.Exc:
				if e.Type == "ValueError" {
					t = nil
					return
				}
			}
			panic(x)
		}
	}()
	return newTemplate(text, name)
}

// head – text[:n] в символах.
func head(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// Canon – разобранный макет: name, fonts, lines, formats, default_w, sets и colfmt ([[набор, ...]]), rows
// ([[строка, данные]]), merges, areas ([[имя, область]]), height.
func (t *Template) Canon() any {
	fonts := make([]any, len(t.Fonts))
	for i, f := range t.Fonts {
		fonts[i] = f
	}
	lines := make([]any, len(t.Lines))
	for i, l := range t.Lines {
		lines[i] = l
	}
	formats := make([]any, len(t.Formats))
	for i, f := range t.Formats {
		o := canon.Obj{}
		for k, v := range f.All() {
			o = append(o, canon.KV{K: k, V: v})
		}
		formats[i] = o
	}
	sets := []any{}
	for k, ws := range t.Sets.All() {
		xs := make([]any, len(ws))
		for i, w := range ws {
			xs[i] = w
		}
		sets = append(sets, []any{k, xs})
	}
	colfmt := []any{}
	for k, fs := range t.ColFmt.All() {
		xs := []any{}
		for i, f := range fs.All() {
			xs = append(xs, []any{i, optInt(f)})
		}
		colfmt = append(colfmt, []any{k, xs})
	}
	rows := []any{}
	for i, r := range t.Rows.All() {
		rows = append(rows, []any{i, r})
	}
	merges := make([]any, len(t.Merges))
	for i, m := range t.Merges {
		merges[i] = []any{m[0], m[1], m[2], m[3]}
	}
	areas := []any{}
	for k, n := range t.Areas.All() {
		areas = append(areas, []any{k, n})
	}
	return canon.O("name", t.Name, "fonts", fonts, "lines", lines, "formats", formats, "default_w", t.DefaultW,
		"sets", sets, "colfmt", colfmt, "rows", rows, "merges", merges, "areas", areas, "height", t.Height)
}
