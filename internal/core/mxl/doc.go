// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/mxl.py
package mxl

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- документ: строки, объединения, группы, разделители ----------

// St – оформление ячейки: {ключ: значение} в порядке присваивания (dict Python): face, pt, bold, italic, underline,
// halign, valign, place, color, bg, fmt, fill, indent, bc, рамки bl/bt/br/bb – base.Tuple{толщина, вид, nil} или nil, и
// что присвоил код (снимок исполнителя).
type St = *py.Dict[string, base.Value]

// Cell – ячейка блока или документа: текст, оформление, есть ли примерное (Sample), число ли (Num – «Авто» вправо),
// значение ли (Value: параметр, шаблон, текст от кода), номер вывода области в журнале ячеек (Tag, nil – нет) и
// параметры области в ячейке (TP).
type Cell struct {
	Text               string
	St                 St
	Sample, Num, Value bool
	Tag                base.Value
	TP                 []string
}

// Canon – [text, st, sample, num, value, tag, tp] (то, что читает следующий шаг через get).
func (c *Cell) Canon() any {
	tp := []string{}
	if c.TP != nil {
		tp = c.TP
	}
	return []any{c.Text, stCanon(c.St), c.Sample, c.Num, c.Value, valCanon(c.Tag), tp}
}

// Row – строка блока или документа: высота px (nil – по содержимому), ширины колонок в единицах, ячейки по колонкам.
type Row struct {
	H      *int
	Widths []Width
	Cells  *py.Dict[int, *Cell]
}

// Canon – {"h", "widths", "cells": [[колонка, ячейка]]}.
func (r *Row) Canon() any {
	ws := make([]any, len(r.Widths))
	for i, w := range r.Widths {
		ws[i] = w
	}
	cells := []any{}
	for c, x := range r.Cells.All() {
		cells = append(cells, []any{c, x})
	}
	return canon.O("h", optInt(r.H), "widths", ws, "cells", cells)
}

// Block – область для Doc.Put / Join: строки, объединения внутри (строка, колонка, ещё строк, ещё колонок), ширина в
// колонках; у собранного документа – ещё разделители и группы строк.
type Block struct {
	Rows   []*Row
	Merges [][4]int
	Width  int
	Breaks []int
	Groups [][3]int
}

// Canon – {"rows", "merges", "width", "breaks", "groups"}.
func (b *Block) Canon() any {
	rows := make([]any, len(b.Rows))
	for i, r := range b.Rows {
		rows[i] = r
	}
	return canon.O("rows", rows, "merges", quads(b.Merges), "width", b.Width, "breaks", ints(b.Breaks),
		"groups", triples(b.Groups))
}

// Doc – собранный табличный документ: строки (свои ширины колонок, высота, ячейки), объединения (в колонках строки),
// группы строк, разделители страниц.
type Doc struct {
	Rows   []*Row
	Merges [][4]int
	Breaks map[int]bool // после строки – горизонтальный разделитель страниц
	Levels []int        // уровень группировки строки (Вывести(Область, Уровень), НачатьГруппуСтрок)
	Open   []int        // начатые группы строк: первая строка
	Groups [][3]int     // с, по, уровень
	Last   *[3]int      // последняя выведенная область: верхняя строка, строк, правая колонка + 1
	Notes  []string
	Depth  int
}

// NewDoc – Doc().
func NewDoc() *Doc {
	return &Doc{Rows: []*Row{}, Merges: [][4]int{}, Breaks: map[int]bool{}, Levels: []int{}, Open: []int{},
		Groups: [][3]int{}, Notes: []string{}}
}

// Canon – строки, объединения, разделители, уровни, группы, заметки.
func (d *Doc) Canon() any {
	rows := make([]any, len(d.Rows))
	for i, r := range d.Rows {
		rows[i] = r
	}
	return canon.O("rows", rows, "merges", quads(d.Merges), "breaks", ints(sortedKeys(d.Breaks)), "levels",
		ints(d.Levels), "groups", triples(d.Groups), "notes", d.Notes)
}

func (d *Doc) newRow(h *int, widths []Width) {
	d.Rows = append(d.Rows, &Row{H: h, Widths: append([]Width{}, widths...), Cells: py.NewDict[int, *Cell]()})
	d.Levels = append(d.Levels, d.Depth)
}

func copyCells(cs *py.Dict[int, *Cell], shift int, into *py.Dict[int, *Cell]) {
	for c, x := range cs.All() {
		cp := *x // dict(x): оформление – общее, как у Python
		into.Set(c+shift, &cp)
	}
}

// Put – Вывести: строки области под документом, с первой колонки; level – уровень группировки строк.
func (d *Doc) Put(b *Block, level int) {
	top := len(d.Rows)
	for _, br := range b.Rows {
		d.newRow(br.H, br.Widths)
		copyCells(br.Cells, 0, d.Rows[len(d.Rows)-1].Cells)
		if level != 0 {
			d.Levels[len(d.Levels)-1] += level
		}
	}
	for _, m := range b.Merges {
		d.Merges = append(d.Merges, [4]int{m[0] + top, m[1], m[2], m[3]})
	}
	for _, r := range b.Breaks {
		d.Breaks[r+top] = true
	}
	for _, g := range b.Groups {
		d.Groups = append(d.Groups, [3]int{g[0] + top, g[1] + top, g[2] + d.Depth})
	}
	d.Last = &[3]int{top, len(b.Rows), b.Width}
}

// Join – Присоединить: справа от последней выведенной области, с её верхней строки.
func (d *Doc) Join(b *Block) {
	if d.Last == nil {
		d.Put(b, 0)
		return
	}
	top, right := d.Last[0], d.Last[2]
	for i, br := range b.Rows {
		r := top + i
		for r >= len(d.Rows) {
			d.newRow(nil, nil)
		}
		row := d.Rows[r]
		w := row.Widths
		if len(w) < right {
			w = append(append([]Width{}, w...), repeatW(DefaultW, right-len(w))...)
		}
		row.Widths = append(append([]Width{}, pySlice(w, 0, right)...), br.Widths...)
		var drop []int
		for _, c := range row.Cells.Keys() {
			if c >= right {
				drop = append(drop, c)
			}
		}
		for _, c := range drop {
			row.Cells.Delete(c)
		}
		copyCells(br.Cells, right, row.Cells)
		if br.H != nil {
			h := 0
			if row.H != nil {
				h = *row.H
			}
			row.H = ip(max(h, *br.H))
		}
	}
	for _, m := range b.Merges {
		d.Merges = append(d.Merges, [4]int{m[0] + top, m[1] + right, m[2], m[3]})
	}
	d.Last = &[3]int{top, max(len(b.Rows), d.Last[1]), right + b.Width}
}

// PageBreak – ВывестиГоризонтальныйРазделительСтраниц.
func (d *Doc) PageBreak() {
	if len(d.Rows) > 0 {
		d.Breaks[len(d.Rows)-1] = true
	}
}

// StartGroup – НачатьГруппуСтрок.
func (d *Doc) StartGroup() {
	d.Open = append(d.Open, len(d.Rows))
	d.Depth++
}

// EndGroup – ЗакончитьГруппуСтрок.
func (d *Doc) EndGroup() {
	if len(d.Open) == 0 {
		return
	}
	a := d.Open[len(d.Open)-1]
	d.Open = d.Open[:len(d.Open)-1]
	d.Depth--
	if len(d.Rows) > a {
		d.Groups = append(d.Groups, [3]int{a, len(d.Rows) - 1, d.Depth + 1})
	}
}

// Clear – Очистить: документ заново (и заметки).
func (d *Doc) Clear() { *d = *NewDoc() }

// AsBlock – as_block: собранный документ как область для вывода в другой документ (Вывести(ТабличныйДокумент));
// начатые и не законченные группы строк – до конца документа.
func (d *Doc) AsBlock() *Block {
	rows := make([]*Row, len(d.Rows))
	width := 0
	for i, r := range d.Rows {
		rows[i] = &Row{H: r.H, Widths: r.Widths, Cells: r.Cells}
		width = max(width, len(r.Widths))
	}
	groups := append([][3]int{}, d.Groups...)
	for i, a := range d.Open {
		if len(d.Rows) > a {
			groups = append(groups, [3]int{a, len(d.Rows) - 1, i + 1})
		}
	}
	return &Block{Rows: rows, Merges: append([][4]int{}, d.Merges...), Breaks: sortedKeys(d.Breaks), Groups: groups,
		Width: width}
}

// ---------- область макета → блок для вывода ----------

func newSt() St { return py.NewDict[string, base.Value]() }

func stGet(st St, k string) base.Value {
	v, _ := st.Get(k)
	return v
}

// stStr – st.get(k), если это строка; иначе "".
func stStr(st St, k string) string {
	s, _ := stGet(st, k).(string)
	return s
}

// cellStyle – _style: ключи формата ячейки → оформление: шрифт, цвета, выравнивание, размещение, рамки, формат значения.
func cellStyle(t *Template, keys Format) St {
	st := newSt()
	if f, _ := keys.Get("font"); py.IsDigitStr(f) {
		if i := atoi(f); i < len(t.Fonts) {
			font := t.Fonts[i]
			st.Set("face", font.Face)
			st.Set("pt", font.Pt)
			st.Set("bold", font.Bold)
			st.Set("italic", font.Italic)
			st.Set("underline", font.Underline)
		}
	}
	for _, kn := range [][2]string{{"horizontalAlignment", "halign"}, {"verticalAlignment", "valign"},
		{"textPlacement", "place"}, {"textColor", "color"}, {"backColor", "bg"}, {"format", "fmt"},
		{"fillType", "fill"}, {"indent", "indent"}} {
		if v, _ := keys.Get(kn[0]); v != "" {
			st.Set(kn[1], v)
		}
	}
	if v, _ := keys.Get("borderColor"); v != "" {
		st.Set("bc", v) // цвет рамок ячейки – и тех, что код задаст потом (Новый Линия)
	}
	for _, side := range [][2]string{{"l", "leftBorder"}, {"t", "topBorder"}, {"r", "rightBorder"},
		{"b", "bottomBorder"}} {
		idx, _ := keys.Get(side[1])
		if idx == "" {
			idx, _ = keys.Get("border")
		}
		if py.IsDigitStr(idx) {
			if i := atoi(idx); i < len(t.Lines) {
				if ln := t.Lines[i]; ln.Style != "None" {
					st.Set("b"+side[0], base.Tuple{int64(ln.Width), ln.Style, nil})
				}
			}
		}
	}
	return st
}

// visible – _visible: у ячейки есть фон или рамка.
func visible(st St) bool {
	if truthy(stGet(st, "bg")) {
		return true
	}
	for _, s := range []string{"bl", "bt", "br", "bb"} {
		if truthy(stGet(st, s)) {
			return true
		}
	}
	return false
}

// pySlice – xs[a:b] Python (отрицательные – с конца).
func pySlice[T any](xs []T, a, b int) []T {
	n := len(xs)
	norm := func(i int) int {
		if i < 0 {
			i += n
		}
		return min(max(i, 0), n)
	}
	a, b = norm(a), norm(b)
	if a >= b {
		return []T{}
	}
	return xs[a:b]
}

// MakeBlock – block: область a макета с параметрами params ({имя в нижнем регистре: значение-снимок}) и оформлением
// fmtOps (операции над областью) → блок для Doc.Put / Join. tag – номер вывода области в журнале ячеек (rt/trace.Cells),
// nil – не ведётся: его получают ячейки со значением параметра.
func MakeBlock(t *Template, a *Area, params map[string]base.Value, fmtOps []base.Value, sampleN int,
	tag base.Value) *Block {
	b := &Block{Rows: []*Row{}, Merges: [][4]int{}}
	c0 := a.C0
	off := 0
	if c0 != nil {
		off = *c0
	}
	for r := a.R0; r <= a.R1; r++ {
		row, ok := t.Rows.Get(r)
		if !ok {
			row = &TRow{Cells: py.NewDict[int, *TCell]()}
		}
		key := row.Set
		if a.Set != nil && c0 != nil {
			key = *a.Set
		}
		widths := t.Widths(key)
		if c0 != nil {
			c1 := c1Of(a, "+")
			ext := append(append([]Width{}, widths...), repeatW(t.DefaultW, c1+1-len(widths))...)
			widths = pySlice(ext, *c0, c1+1)
		}
		cells := py.NewDict[int, *Cell]()
		for col, cell := range row.Cells.All() {
			if c0 != nil && !(*c0 <= col && col <= c1Of(a, "<=")) {
				continue
			}
			st := cellStyle(t, t.StyleKeys(row, col, cell))
			text, sample, isNum := cellText(cell, st, params, sampleN)
			fill := stStr(st, "fill")
			if fill == "" {
				fill = "Text"
			}
			value := fill != "Text" && (cell.Param != nil || cell.Text != nil && strings.Contains(*cell.Text, "["))
			c := &Cell{Text: text, St: st, Sample: sample, Num: isNum, Value: value}
			if value && tag != nil {
				c.Tag, c.TP = tag, cellParams(cell, st)
			}
			cells.Set(col-off, c)
		}
		b.Rows = append(b.Rows, &Row{H: t.RowHeight(row), Widths: widths, Cells: cells})
	}
	for _, m := range t.Merges {
		r, c, h, w := m[0], m[1], m[2], m[3]
		if !(a.R0 <= r && r <= a.R1) {
			continue
		}
		if c0 != nil && !(*c0 <= c && c <= c1Of(a, "<=")) {
			continue
		}
		ww := w
		if c0 != nil {
			ww = min(w, c1Of(a, "-")-c)
		}
		b.Merges = append(b.Merges, [4]int{r - a.R0, c - off, min(h, a.R1-r), ww})
	}
	if c0 != nil {
		b.Width = c1Of(a, "-") - *c0 + 1
	} else {
		for _, r := range b.Rows {
			m := 0
			for k, x := range r.Cells.All() {
				if x.Text != "" || visible(x.St) {
					m = max(m, k+1)
				}
			}
			b.Width = max(b.Width, m)
		}
	}
	for _, op := range fmtOps {
		applyFmt(b.Rows, &b.Merges, op)
	}
	return b
}

// cellParams – _cell_params: параметры, значения которых показывает ячейка: «Параметр» – свой, «Шаблон» – все [Имя].
func cellParams(cell *TCell, st St) []string {
	if f := stStr(st, "fill"); f == "Parameter" {
		if cell.Param != nil {
			return []string{*cell.Param}
		}
		return []string{}
	}
	out := []string{}
	if cell.Text != nil {
		for _, g := range paramRe.FindAllGroups(*cell.Text) {
			out = append(out, py.Strip(g[0]))
		}
	}
	return out
}

// cellText – cell_text: текст ячейки макета: «Текст» – её текст; «Параметр» – значение параметра по формату ячейки;
// «Шаблон» – текст с [Параметр]. Параметру не присвоено – пусто; присвоено неизвестное – примерное. → текст, есть ли
// примерное, число ли.
func cellText(cell *TCell, st St, params map[string]base.Value, n int) (string, bool, bool) {
	fill := stStr(st, "fill")
	if fill == "" {
		fill = "Text"
	}
	if fill == "Parameter" && cell.Param != nil {
		f := ""
		if v, ok := st.Get("fmt"); ok {
			f, _ = v.(string)
		}
		return paramText(*cell.Param, f, params, n)
	}
	if fill == "Template" && cell.Text != nil && *cell.Text != "" {
		sample := false
		out, _ := paramRe.SubFunc(*cell.Text, func(m *pyre.Match) string {
			t, s, _ := paramText(py.Strip(m.Group(1)), "", params, n)
			sample = sample || s
			return t
		}, 0)
		return out, sample, false
	}
	if cell.Text != nil {
		return *cell.Text, false, false
	}
	return "", false, false
}

var numTextRe = pyre.MustCompile("-?[\\d\\s ]+(,\\d+)?", 0)

func paramText(name, f string, params map[string]base.Value, n int) (string, bool, bool) {
	var v base.Value
	if len(params) > 0 {
		v = params[py.Lower(name)]
	}
	if _, ok := v.(*Unknown); ok {
		text := SampleText(name, f, n)
		return text, true, numTextRe.FullMatch(text) != nil
	}
	return ValueText(v, f), false, isNum(v)
}

// ---------- оформление области ----------

// FmtProps – свойство ОбластиЯчеекТабличногоДокумента, которое код присвоил, → ключ оформления ячейки.
var FmtProps = map[string]string{
	"цветтекста": "color", "textcolor": "color", "цветфона": "bg", "backcolor": "bg", "текст": "text", "text": "text",
	"горизонтальноеположение": "halign", "horizontalalign": "halign", "вертикальноеположение": "valign",
	"verticalalign": "valign", "размещениетекста": "place", "textplacement": "place", "формат": "fmt", "format": "fmt",
	"шрифт": "font", "font": "font", "границаслева": "bl", "leftborder": "bl", "границасверху": "bt", "topborder": "bt",
	"границасправа": "br", "rightborder": "br", "границаснизу": "bb", "bottomborder": "bb", "цветрамки": "bc",
	"bordercolor": "bc", "отступ": "indent", "indent": "indent", "высотастроки": "rowh", "rowheight": "rowh",
	"ширинаколонки": "colw", "columnwidth": "colw",
}

// align – значения выравнивания и размещения (имя значения системного перечисления в нижнем регистре).
var align = map[string]string{
	"лево": "Left", "left": "Left", "право": "Right", "right": "Right", "центр": "Center", "center": "Center",
	"авто": "Auto", "auto": "Auto", "поширине": "Justify", "justify": "Justify", "верх": "Top", "top": "Top",
	"низ": "Bottom", "bottom": "Bottom", "перенос": "Wrap", "wrap": "Wrap", "обрезать": "Cut", "cut": "Cut",
}

// Rect – прямоугольник (r0, c0, r1, c1) с 0: граница nil – до края.
type Rect [4]*int

// rectOf – кортеж снимка (r0, c0, r1, c1) → Rect.
func rectOf(v base.Value) Rect {
	t, ok := v.(base.Tuple)
	if !ok || len(t) != 4 {
		py.Throw("ValueError", "прямоугольник области – не кортеж из 4")
	}
	var r Rect
	for i, x := range t {
		if x != nil {
			r[i] = ip(intArg(x))
		}
	}
	return r
}

// intArg – целое Python (bool – 0 / 1, с источником – как без) → int.
func intArg(v base.Value) int {
	switch x := base.Plain(v).(type) {
	case bool:
		if x {
			return 1
		}
		return 0
	case int64:
		return int(x)
	case *big.Int:
		return toInt(x)
	}
	py.Throw("TypeError", "'"+pyTypeName(v)+"' object cannot be interpreted as an integer")
	return 0
}

func pyTypeName(v base.Value) string {
	switch base.Plain(v).(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case string:
		return "str"
	case int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case base.Tuple:
		return "tuple"
	case []base.Value:
		return "list"
	case []base.NV:
		return "dict"
	}
	return "object"
}

// rectCells – _rect_cells: ячейки строк в прямоугольнике (новые – пустые): граница nil – до края.
func rectCells(rows []*Row, rect Rect, f func(r, c int, cell *Cell)) {
	r0, r1 := 0, len(rows)-1
	if rect[0] != nil {
		r0 = max(0, *rect[0])
	}
	if rect[2] != nil {
		r1 = min(len(rows)-1, *rect[2])
	}
	for r := r0; r <= r1; r++ {
		row := rows[r]
		mc := -1
		for _, c := range row.Cells.Keys() {
			mc = max(mc, c)
		}
		last := max(len(row.Widths), mc+1) - 1
		c0, c1 := 0, last
		if rect[1] != nil {
			c0 = *rect[1]
		}
		if rect[3] != nil {
			c1 = *rect[3]
		}
		for c := c0; c <= c1; c++ {
			cell := row.Cells.SetDefault(c, &Cell{St: newSt()})
			f(r, c, cell)
		}
	}
}

// ApplyFmt – apply_fmt над документом.
func (d *Doc) ApplyFmt(op base.Value) { applyFmt(d.Rows, &d.Merges, op) }

// ApplyFmt – apply_fmt над блоком.
func (b *Block) ApplyFmt(op base.Value) { applyFmt(b.Rows, &b.Merges, op) }

// applyFmt – apply_fmt: операция оформления области ("fmt", (r0, c0, r1, c1), свойство, значение) над строками блока
// или документа: значение – снимок исполнителя (цвет – «#hex» / «web:Имя» / имя из кода, граница – (толщина, вид, nil),
// шрифт – []base.NV, выравнивание – имя значения системного перечисления, текст – строка).
func applyFmt(rows []*Row, merges *[][4]int, opv base.Value) {
	op, _ := opv.(base.Tuple)
	if len(op) != 4 {
		if len(op) > 4 {
			py.Throw("ValueError", "too many values to unpack (expected 4)")
		}
		py.Throw("ValueError", fmt.Sprintf("not enough values to unpack (expected 4, got %d)", len(op)))
	}
	prop, _ := op[2].(string)
	value := op[3]
	switch prop {
	case "merge":
		// Объединить(): ячейки прямоугольника – одна (у строк целиком объединения нет)
		rect := rectOf(op[1])
		if rect[1] != nil && rect[3] != nil {
			if rect[2] == nil {
				py.Throw("TypeError", "'<' not supported between instances of 'int' and 'NoneType'")
			}
			if rect[0] == nil {
				py.Throw("TypeError", "unsupported operand type(s) for -: 'int' and 'NoneType'")
			}
			r0 := *rect[0]
			*merges = append(*merges, [4]int{r0, *rect[1], max(0, min(*rect[2], len(rows)-1)-r0), *rect[3] - *rect[1]})
		}
		return
	case "outline":
		// Обвести(Лево, Верх, Право, Низ): рамки по краям прямоугольника
		rect := rectOf(op[1])
		lines := map[string]base.Value{}
		vs, _ := value.(base.Tuple)
		for i, side := range []string{"bl", "bt", "br", "bb"} {
			if i < len(vs) {
				lines[side] = vs[i]
			}
		}
		type rc struct {
			r, c int
			cell *Cell
		}
		var cells []rc
		rectCells(rows, rect, func(r, c int, cell *Cell) { cells = append(cells, rc{r, c, cell}) })
		if len(cells) == 0 {
			return
		}
		rmax, cmin, cmax := cells[0].r, cells[0].c, cells[0].c
		for _, x := range cells {
			rmax, cmin, cmax = max(rmax, x.r), min(cmin, x.c), max(cmax, x.c)
		}
		for _, x := range cells {
			top := rect[0] != nil && x.r == *rect[0]
			for _, s := range []struct {
				side string
				on   bool
			}{{"bl", x.c == cmin}, {"br", x.c == cmax}, {"bt", top}, {"bb", x.r == rmax}} {
				if ln := lines[s.side]; s.on && ln != nil {
					x.cell.St.Set(s.side, borderOf(ln))
				}
			}
		}
		return
	}
	rectCells(rows, rectOf(op[1]), func(r, c int, cell *Cell) {
		st := cell.St
		_, unknown := value.(*Unknown)
		switch {
		case prop == "text":
			switch v := value.(type) {
			case string:
				cell.Text = v
			default:
				cell.Text = ""
				if unknown {
					cell.Text = SampleText("Текст", "", 1)
				}
			}
			cell.Value = true
		case prop == "halign" || prop == "valign" || prop == "place":
			if unknown {
				st.Set(prop, stGet(st, prop))
			} else if a, ok := align[py.Lower(pyStr(value))]; ok {
				st.Set(prop, a)
			} else {
				st.Set(prop, value)
			}
		case prop == "bl" || prop == "bt" || prop == "br" || prop == "bb":
			if _, ok := value.(base.Tuple); ok {
				st.Set(prop, borderOf(value))
			}
		case prop == "bc":
			if !unknown && value != nil {
				st.Set("bc", value)
			}
		case prop == "font" && isDict(value):
			for _, kv := range value.([]base.NV) {
				if kv.V != nil {
					st.Set(kv.N, kv.V)
				}
			}
		case prop == "rowh" && isNumOrBool(value) && py.Gt(numOf(value), int64(0)):
			rows[r].H = ip(toInt(py.RoundToInt(py.TrueDiv(py.Mul(numOf(value), int64(4)), int64(3)))))
		default:
			if !unknown && value != nil && prop != "font" && prop != "rowh" && prop != "colw" {
				st.Set(prop, value)
			}
		}
	})
}

// borderOf – граница (толщина, вид, цвет): вид «None» – без рамки (nil).
func borderOf(v base.Value) base.Value {
	t := v.(base.Tuple)
	if len(t) < 2 {
		py.Throw("IndexError", "tuple index out of range")
	}
	if s, ok := t[1].(string); ok && s == "None" {
		return nil
	}
	return t
}

func isDict(v base.Value) bool {
	_, ok := v.([]base.NV)
	return ok
}

func isNumOrBool(v base.Value) bool {
	switch base.Plain(v).(type) {
	case bool, int64, *big.Int, float64:
		return true
	}
	return false
}

// numOf – число Python (bool – 0 / 1).
func numOf(v base.Value) base.Value {
	switch x := base.Plain(v).(type) {
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	default:
		return x
	}
}

// ---------- повтор операций исполнителя ----------
// Операции документа (base.Ops.Items()): ("put", снимок, уровень) – Вывести; ("join", снимок) – Присоединить;
// ("break",) – горизонтальный разделитель страниц; ("gstart",) / ("gend",) – НачатьГруппуСтрок /
// ЗакончитьГруппуСтрок; ("clear",) – Очистить; ("fmt", (r0, c0, r1, c1), свойство, значение) – оформление области
// документа; ("skip", имя) – вызов, который мог выводить, не исполнен. Снимок области: ("area", макет, (r0, r1, c0, c1,
// набор), параметры ((имя, значение), ...), оформление (операции fmt)[, номер вывода]); ("doc", операции, ...) –
// собранный документ (Вывести(ТабличныйДокумент)); ("tpl", макет) – макет целиком.

// AreaOf – area_of: область-кортеж снимка (r0, r1, c0, c1, набор) → Area.
func AreaOf(v base.Value) *Area {
	t, _ := v.(base.Tuple)
	if len(t) < 5 {
		py.Throw("IndexError", "tuple index out of range")
	}
	a := &Area{R0: intArg(t[0]), R1: intArg(t[1])}
	if t[2] != nil {
		a.C0 = ip(intArg(t[2]))
	}
	if t[3] != nil {
		a.C1 = ip(intArg(t[3]))
	}
	if s, ok := t[4].(string); ok {
		a.Set = sp(s)
	}
	return a
}

// seq – кортеж или список значений.
func seq(v base.Value) []base.Value {
	switch x := v.(type) {
	case base.Tuple:
		return x
	case []base.Value:
		return x
	}
	return nil
}

// BlockOf – block_of: снимок области → блок для Doc.Put / Join; n – номер вывода (примерные значения).
func BlockOf(snap base.Value, n int) *Block {
	t := seq(snap)
	kind := ""
	if len(t) > 0 {
		kind, _ = t[0].(string)
	}
	switch kind {
	case "area":
		if len(t) < 5 {
			py.Throw("ValueError", fmt.Sprintf("not enough values to unpack (expected at least 5, got %d)", len(t)))
		}
		params := map[string]base.Value{}
		for _, p := range seq(t[3]) {
			kv := seq(p)
			k, _ := kv[0].(string)
			params[k] = kv[1]
		}
		var tag base.Value
		if len(t) > 5 {
			tag = t[5]
		}
		return MakeBlock(t[1].(*Template), AreaOf(t[2]), params, seq(t[4]), n, tag)
	case "tpl":
		tpl := t[1].(*Template)
		return MakeBlock(tpl, &Area{R0: 0, R1: tpl.last()}, nil, nil, n, nil)
	case "doc":
		return Replay(seq(t[1]), 0).AsBlock()
	}
	return &Block{Rows: []*Row{}, Merges: [][4]int{}}
}

// Replay – replay: операции документа по порядку → Doc; forks – сколько раз пути кода разошлись при выводе.
func Replay(ops []base.Value, forks int) *Doc {
	doc := NewDoc()
	n := 0
	var skipped []string
	for _, opv := range ops {
		op := seq(opv)
		kind, _ := op[0].(string)
		switch kind {
		case "put", "join":
			n++
			b := BlockOf(op[1], n)
			if kind == "put" {
				level := 0
				if len(op) > 2 && isIntLike(op[2]) {
					level = intArg(op[2])
				}
				doc.Put(b, level)
			} else {
				doc.Join(b)
			}
		case "break":
			doc.PageBreak()
		case "gstart":
			doc.StartGroup()
		case "gend":
			doc.EndGroup()
		case "clear":
			doc.Clear()
		case "fmt":
			applyFmt(doc.Rows, &doc.Merges, base.Tuple(op))
		case "skip":
			skipped = append(skipped, pyStr(op[1]))
		}
	}
	if len(skipped) > 0 {
		var uniq []string
		for _, s := range skipped {
			if !slices.Contains(uniq, s) {
				uniq = append(uniq, s)
			}
		}
		doc.Notes = append(doc.Notes, "вызовы, которые могли выводить в документ, не исполнены ("+
			strconv.Itoa(len(skipped))+"): "+py.Slice(strings.Join(uniq, ", "), 0, 300))
	}
	if forks != 0 {
		doc.Notes = append(doc.Notes, fmt.Sprintf("пути кода разошлись при выводе %d раз – нарисован более длинный", forks))
	}
	return doc
}

// isIntLike – isinstance(v, int): int и bool (с источником – тоже).
func isIntLike(v base.Value) bool {
	switch base.Plain(v).(type) {
	case bool, int64, *big.Int:
		return true
	}
	return false
}

// ---------- в канонический вид (дампы стенда и эталонов) ----------

func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func ints(xs []int) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func quads(xs [][4]int) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = []any{x[0], x[1], x[2], x[3]}
	}
	return out
}

func triples(xs [][3]int) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = []any{x[0], x[1], x[2]}
	}
	return out
}

func stCanon(st St) any {
	o := canon.Obj{}
	for k, v := range st.All() {
		o = append(o, canon.KV{K: k, V: valCanon(v)})
	}
	return o
}

// valCanon – значение снимка в канонический вид: кортеж – массив, шрифт – объект, неизвестное – {"$u": 1}, дата –
// {"$dt": [...]}.
func valCanon(v base.Value) any {
	switch x := v.(type) {
	case base.Tuple:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = valCanon(e)
		}
		return out
	case []base.NV:
		o := canon.Obj{}
		for _, kv := range x {
			o = append(o, canon.KV{K: kv.N, V: valCanon(kv.V)})
		}
		return canon.O("$font", o)
	case *Unknown:
		return canon.O("$u", 1)
	case base.PyDT:
		return canon.O("$dt", []any{x.Year(), x.Month(), x.Day(), x.Hour(), x.Minute(), x.Second()})
	case int:
		return x
	}
	return base.Plain(v)
}
