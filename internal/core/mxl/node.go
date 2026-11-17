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
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/py"
)

// ---------- документ → данные узла sheet ----------

// ptNum – кегль числом Python (bool – 0 / 1, с источником – как без); не число – TypeError, как в выражении.
func ptNum(pt base.Value) base.Value {
	switch x := numOf(pt).(type) {
	case int64, *big.Int, float64:
		return x
	}
	py.Throw("TypeError", "'<=' not supported between instances of '"+pyTypeName(pt)+"' and 'int'")
	return nil
}

// AutoH – auto_h: высота строки по кеглю шрифта (кадры 1С), px.
func AutoH(pt base.Value) int {
	p := ptNum(pt)
	for i := 0; i+1 < len(autoHPt); i++ {
		a, ha, b, hb := autoHPt[i][0], autoHPt[i][1], autoHPt[i+1][0], autoHPt[i+1][1]
		if py.Le(p, b) {
			return toInt(py.RoundToInt(py.Add(ha, py.TrueDiv(py.Mul(hb-ha, py.Sub(p, a)), b-a))))
		}
	}
	return toInt(py.RoundToInt(py.Mul(p, 1.9)))
}

// LineH – line_h: строка переноса, px (pt × 4/3 × 1,15).
func LineH(pt base.Value) base.Value {
	return py.Mul(py.TrueDiv(py.Mul(ptNum(pt), int64(4)), int64(3)), 1.15)
}

// Marks – разметка для сверки с 1С (sheetcmp): Values – ячейки узла со значением (параметр, шаблон, текст от кода)
// [строка, колонка], Static – тексты ячеек макета.
type Marks struct {
	Values [][2]int
	Static map[string]bool
}

// FixSpec – фиксация документа, которую поставил код (ФиксацияСверху / ФиксацияСлева): строк и колонок, значения
// исполнителя; nil – нет.
type FixSpec struct{ Top, Left base.Value }

// NCell – ячейка узла sheet.
type NCell struct {
	R, C   int
	Text   string
	S      int
	K      base.Value // номер вывода области (журнал ячеек), nil – нет
	KP     []string
	CS     int  // 0 – нет
	RS, W  *int // nil – нет
	hasTag bool
}

// Canon – ключи в порядке Python: r, c, text, s, k, kp, cs, rs, w.
func (c NCell) Canon() any {
	o := canon.O("r", c.R, "c", c.C, "text", c.Text, "s", c.S)
	if c.hasTag {
		o = append(o, canon.KV{K: "k", V: valCanon(c.K)}, canon.KV{K: "kp", V: c.KP})
	}
	if c.CS != 0 {
		o = append(o, canon.KV{K: "cs", V: c.CS})
	}
	if c.RS != nil {
		o = append(o, canon.KV{K: "rs", V: *c.RS})
	}
	if c.W != nil {
		o = append(o, canon.KV{K: "w", V: *c.W})
	}
	return o
}

// Node – данные узла редактора sheet.
type Node struct {
	Columns []int
	Rows    []int
	Styles  []canon.Obj
	Cells   []NCell
	Outline []dcsresult.Group
	Breaks  []int     // nil – нет
	Fix     canon.Obj // nil – нет
}

// Canon – {"columns", "rows", "styles", "cells", "outline"[, "breaks"][, "fix"]}.
func (n *Node) Canon() any {
	st := make([]any, len(n.Styles))
	for i, s := range n.Styles {
		st[i] = s
	}
	cells := make([]any, len(n.Cells))
	for i, c := range n.Cells {
		cells[i] = c
	}
	out := make([]any, len(n.Outline))
	for i, g := range n.Outline {
		out[i] = g
	}
	o := canon.O("columns", n.Columns, "rows", n.Rows, "styles", st, "cells", cells, "outline", out)
	if n.Breaks != nil {
		o = append(o, canon.KV{K: "breaks", V: n.Breaks})
	}
	if n.Fix != nil {
		o = append(o, canon.KV{K: "fix", V: n.Fix})
	}
	return o
}

type span struct {
	h, w int
	none bool // ячейка внутри объединения (None)
}

// at – xs[i] Python (отрицательный – с конца; вне – IndexError).
func at(xs []int, i int) int {
	j, ok := pyIndex(i, len(xs))
	if !ok {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[j]
}

// faceOf – (face or "Arial") строкой: не строка – AttributeError, как у .lower() в text_px.
func faceOf(v base.Value) string {
	if !truthy(v) {
		return "Arial"
	}
	s, ok := v.(string)
	if !ok {
		py.Throw("AttributeError", "'"+pyTypeName(v)+"' object has no attribute 'lower'")
	}
	return s
}

// ptOr8 – st.get("pt") or 8.
func ptOr8(st St) base.Value {
	if v := stGet(st, "pt"); truthy(v) {
		return v
	}
	return int64(8)
}

// ToNode – to_node: Doc → данные узла sheet: колонки по границам всех строк (у строк с разными наборами колонок – свои
// границы; ближе Snap px – одна), строки, стили, ячейки (объединение, перенос, текст с шириной w – заходит на пустые
// ячейки, как у 1С: выровненный влево – справа, вправо – слева, по центру – в обе стороны), дерево групп строк,
// разделители страниц → данные и заметки. marks – разметка для сверки с 1С (nil – не нужна); fix – фиксация документа:
// строки те же, колонки – по границе после первых left колонок первой прокручиваемой строки, где они есть.
func ToNode(doc *Doc, colors Colors, marks *Marks, fix *FixSpec) (*Node, []string) {
	notes := append([]string{}, doc.Notes...)
	rows := doc.Rows
	if len(rows) > MaxRows {
		rows = rows[:MaxRows]
		notes = append(notes, fmt.Sprintf("в документе строк %d – в листе первые %d", len(doc.Rows), MaxRows))
	}
	merged := map[[2]int]span{}
	for _, m := range doc.Merges {
		r, c, h, w := m[0], m[1], m[2], m[3]
		if r < len(rows) {
			merged[[2]int{r, c}] = span{h: h, w: w}
			for dr := 0; dr <= h; dr++ {
				for dc := 0; dc <= w; dc++ {
					if dr != 0 || dc != 0 {
						merged[[2]int{r + dr, c + dc}] = span{none: true}
					}
				}
			}
		}
	}
	spanOf := func(r, c int) span {
		if s, ok := merged[[2]int{r, c}]; ok && !s.none {
			return s
		}
		return span{}
	}
	inside := func(r, c int) bool {
		s, ok := merged[[2]int{r, c}]
		return ok && s.none
	}
	// границы колонок по строкам: сумма ширин × 7/8
	edgesOf := make([][]int, len(rows))
	for r, row := range rows {
		last, _ := lastOf(row, r, spanOf)
		ws := row.Widths
		if n := last - len(ws); n > 0 {
			ws = append(append([]Width{}, ws...), repeatW(DefaultW, n)...)
		}
		ws = pySlice(ws, 0, max(last, 0))
		acc, e := 0.0, []int{0}
		for _, w := range ws {
			acc += w.V
			e = append(e, toInt(py.RoundToInt(acc*WUnit)))
		}
		edgesOf[r] = e
	}
	var all []int
	for _, e := range edgesOf {
		all = append(all, e...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	grid := []int{}
	for _, e := range all {
		if len(grid) > 0 && e-grid[len(grid)-1] <= Snap {
			continue
		}
		grid = append(grid, e)
	}
	if len(grid) == 0 {
		grid = []int{0}
	}
	// gi – индекс границы листа для границы строки x (ближайшая)
	gi := func(x int) int {
		lo, hi := 0, len(grid)-1
		for lo < hi {
			mid := (lo + hi) / 2
			if grid[mid] < x-Snap {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return lo
	}
	styles, sidx := []canon.Obj{}, map[string]int{}
	style := func(s canon.Obj) int {
		var key canon.Obj
		for _, kv := range s {
			if !styleEmpty(kv.V) {
				key = append(key, kv)
			}
		}
		slices.SortStableFunc(key, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
		k := dcsresult.StyleKey(key)
		if i, ok := sidx[k]; ok {
			return i
		}
		if key == nil {
			key = canon.Obj{}
		}
		sidx[k] = len(styles)
		styles = append(styles, key)
		return len(styles) - 1
	}
	cells, heights := []NCell{}, []int{}
	for r, row := range rows {
		e := edgesOf[r]
		hmax := 0 // None и 0 – одно: max(hmax or 0, ...)
		// Keys – срез самого словаря: сортировать копию
		keys := slices.Clone(row.Cells.Keys())
		slices.Sort(keys)
		for _, c := range keys {
			x, _ := row.Cells.Get(c)
			if inside(r, c) || c+1 >= len(e) {
				continue
			}
			sp := spanOf(r, c)
			st := x.St
			if st == nil {
				st = newSt()
			}
			text := x.Text
			if text == "" && !visible(st) {
				continue
			}
			x0, x1 := at(e, c), at(e, min(c+1+sp.w, len(e)-1))
			ci, cj := gi(x0), gi(x1)
			if cj <= ci || ci >= MaxCols {
				continue
			}
			ns := nodeStyle(st, colors)
			if x.Num && styleVal(ns, "align") == nil {
				setStyle(&ns, "align", "right") // «Авто»: число – вправо
			}
			out := NCell{R: r, C: ci, Text: text, S: style(ns)}
			if x.Tag != nil {
				out.hasTag, out.K, out.KP = true, x.Tag, x.TP // номер вывода области и параметры области в ячейке
				if out.KP == nil {
					out.KP = []string{}
				}
			}
			if marks != nil {
				if x.Value {
					marks.Values = append(marks.Values, [2]int{r, ci})
				} else if text != "" {
					if marks.Static == nil {
						marks.Static = map[string]bool{}
					}
					marks.Static[text] = true
				}
			}
			if cj-ci > 1 {
				out.CS = min(cj, MaxCols) - ci
			}
			if sp.h != 0 {
				out.RS = ip(min(sp.h+1, len(rows)-r))
			}
			wrap := stGet(st, "place") == "Wrap"
			pt := ptOr8(st)
			if text != "" {
				face := faceOf(stGet(st, "face"))
				bold := truthy(stGet(st, "bold"))
				tw := dcsresult.TextPx(text, pt, bold, face) + Pad*2
				place := stGet(st, "place")
				spill := !wrap && tw > x1-x0 && (place == nil || place == "" || place == "Auto")
				var stop *int
				left := 0
				if spill {
					// соседние ячейки с текстом: справа – начало первой, слева – конец последней (с объединением)
					for _, c2 := range keys {
						if c2 > c+sp.w && c2 < len(e) {
							if x2, _ := row.Cells.Get(c2); x2.Text != "" {
								stop = ip(at(e, c2))
								break
							}
						}
					}
					for c2, x2 := range row.Cells.All() {
						if c2 < c && x2.Text != "" && !inside(r, c2) {
							left = max(left, at(e, min(c2+1+spanOf(r, c2).w, len(e)-1)))
						}
					}
				}
				al := styleVal(ns, "align")
				halign := stGet(st, "halign")
				switch {
				case spill && (al == nil || al == "left"):
					// заходит на пустые ячейки справа до первой непустой
					w := tw
					if stop != nil {
						w = min(tw, *stop-x0)
					}
					out.W = ip(w)
				case spill && halign == "Right":
					// выровненный вправо – на пустые ячейки слева до последней непустой
					out.W = ip(min(tw, x1-left))
				case spill && halign == "Center":
					// по центру – поровну в обе стороны, насколько пустых хватает с каждой стороны
					room := min(x0-left, tw)
					if stop != nil {
						room = min(x0-left, *stop-x1)
					}
					out.W = ip(min(tw, x1-x0+2*max(0, room)))
				}
				if sp.h == 0 {
					lines := strings.Count(text, "\n") + 1
					if wrap {
						lines = dcsresult.LinesIn(text, max(10, x1-x0-Pad*2), pt, bold, face)
					}
					need := AutoH(pt) + toInt(py.RoundToInt(py.Mul(LineH(pt), int64(lines-1))))
					hmax = max(hmax, need)
				}
			} else if sp.h == 0 {
				h := 0
				if truthy(stGet(st, "pt")) {
					h = AutoH(pt)
				}
				hmax = max(hmax, h)
			}
			cells = append(cells, out)
		}
		if row.H != nil {
			heights = append(heights, *row.H)
		} else {
			heights = append(heights, max(hmax, AutoH(int64(8))))
		}
	}
	widths := []int{}
	for i := 1; i < len(grid); i++ {
		widths = append(widths, grid[i]-grid[i-1])
	}
	if len(widths) > MaxCols {
		widths = widths[:MaxCols]
	}
	if len(grid)-1 > MaxCols {
		notes = append(notes, fmt.Sprintf("колонок %d – в листе первые %d", len(grid)-1, MaxCols))
	}
	node := &Node{Columns: widths, Rows: heights, Styles: styles, Cells: cells, Outline: outlineOf(doc, len(rows))}
	if len(widths) == 0 {
		node.Columns = []int{100}
	}
	var br []int
	for _, b := range sortedKeys(doc.Breaks) {
		if b < len(rows) {
			br = append(br, b)
		}
	}
	node.Breaks = br
	if fix != nil {
		node.Fix = fixOf(fix, rows, edgesOf, gi, len(widths))
	}
	return node, notes
}

// lastOf – max([c + 1 + w объединения у ячеек с текстом или рамкой] or [0]) строки: ok = false – таких нет (0).
func lastOf(row *Row, r int, spanOf func(r, c int) span) (int, bool) {
	got, ok := 0, false
	for c, x := range row.Cells.All() {
		if x.Text != "" || visible(x.St) {
			v := c + 1 + spanOf(r, c).w
			if !ok || v > got {
				got = v
			}
			ok = true
		}
	}
	return got, ok
}

// fixOf – "fix" узла: {"top": строк, "left": колонок листа}; nil – нет.
func fixOf(fix *FixSpec, rows []*Row, edgesOf [][]int, gi func(int) int, ncols int) canon.Obj {
	var got canon.Obj
	topN := 0
	if top, ok := intLikeOrZero(fix.Top); ok && py.Gt(top, int64(0)) {
		if py.Lt(int64(len(rows)), top) {
			got = append(got, canon.KV{K: "top", V: len(rows)})
			topN = len(rows)
		} else {
			got = append(got, canon.KV{K: "top", V: valCanon(top)})
			topN = intArg(top)
		}
	}
	if left, ok := intLikeOrZero(fix.Left); ok && py.Gt(left, int64(0)) {
		var e []int
		for _, x := range append(append([][]int{}, edgesOf[min(topN, len(rows)):]...), edgesOf...) {
			if py.Gt(int64(len(x)), left) {
				e = x
				break
			}
		}
		if e != nil {
			if g := gi(e[intArg(left)]); g > 0 {
				got = append(got, canon.KV{K: "left", V: min(g, ncols)})
			}
		}
	}
	return got
}

// intLikeOrZero – (v or 0), если это int Python (bool – тоже): значение и подходит ли.
func intLikeOrZero(v base.Value) (base.Value, bool) {
	if !truthy(v) {
		return int64(0), true
	}
	if !isIntLike(v) {
		return nil, false
	}
	return base.Plain(v), true
}

// outlineOf – _outline: группы строк: явные (НачатьГруппуСтрок) и по уровням Вывести(Область, Уровень) – подряд идущие
// строки уровня ≥ L.
func outlineOf(doc *Doc, n int) []dcsresult.Group {
	out := []dcsresult.Group{}
	for _, g := range doc.Groups {
		if g[0] < n {
			out = append(out, dcsresult.Group{From: g[0], To: min(g[1], n-1), Level: g[2]})
		}
	}
	top := 0
	for _, lv := range pySlice(doc.Levels, 0, n) {
		top = max(top, lv)
	}
	explicit := map[[2]int]bool{}
	for _, g := range out {
		explicit[[2]int{g.From, g.To}] = true
	}
	for lv := 1; lv <= top; lv++ {
		start := -1
		for i := 0; i <= n; i++ {
			in := i < n && doc.Levels[i] >= lv
			if in && start < 0 {
				start = i
			} else if !in && start >= 0 {
				if !explicit[[2]int{start, i - 1}] {
					out = append(out, dcsresult.Group{From: start, To: i - 1, Level: lv})
				}
				start = -1
			}
		}
	}
	slices.SortStableFunc(out, func(a, b dcsresult.Group) int {
		if a.From != b.From {
			return a.From - b.From
		}
		return a.Level - b.Level
	})
	return out
}

// styleEmpty – v in (None, False, "", 0): значение стиля не записывается.
func styleEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case int:
		return x == 0
	case int64, *big.Int, float64:
		return py.IsZero(x)
	}
	return false
}

func styleVal(o canon.Obj, k string) any {
	for _, kv := range o {
		if kv.K == k {
			return kv.V
		}
	}
	return nil
}

func setStyle(o *canon.Obj, k string, v any) {
	for i, kv := range *o {
		if kv.K == k {
			(*o)[i].V = v
			return
		}
	}
	*o = append(*o, canon.KV{K: k, V: v})
}

var (
	hAlign = map[string]any{"Left": "left", "Right": "right", "Center": "center", "Justify": "left", "Auto": nil, "": nil}
	vAlign = map[string]string{"Top": "top", "Center": "middle", "Bottom": "bottom"}
	lineOf = map[string]string{"Solid": "solid", "Dotted": "dotted", "ThinDashed": "dashed", "ThickDashed": "dashed",
		"Double": "double", "LargeDashed": "dashed", "Dashed": "dashed"}
)

// round1 – round(x, 1) Python: int – как есть, float – десятичное округление по точному значению (половина – к чётному).
func round1(v base.Value) base.Value {
	switch x := numOf(v).(type) {
	case int64, *big.Int:
		return x
	case float64:
		r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
		return r
	}
	py.Throw("TypeError", "type "+pyTypeName(v)+" doesn't define __round__ method")
	return nil
}

// intOfW – int(w or 1) толщины рамки.
func intOfW(w base.Value) int {
	if !truthy(w) {
		return 1
	}
	switch x := numOf(w).(type) {
	case int64, *big.Int, float64:
		return toInt(x)
	case string:
		return atoi(x)
	}
	py.Throw("TypeError", "int() argument must be a string, a bytes-like object or a real number, not '"+
		pyTypeName(w)+"'")
	return 0
}

// orVal – a or b значений.
func orVal(a, b base.Value) base.Value {
	if truthy(a) {
		return a
	}
	return b
}

// nodeStyle – _node_style: оформление ячейки → стиль узла sheet (SheetStyle): шрифт, кегль, начертание, цвета,
// выравнивание (по вертикали по умолчанию – низ, как у табличного документа), перенос, рамки по сторонам. Пустые
// значения отбрасывает и ключи сортирует style.
func nodeStyle(st St, colors Colors) canon.Obj {
	var size any = round1(ptOr8(st))
	if py.Eq(size, int64(8)) {
		size = nil
	}
	var font any
	if face := stGet(st, "face"); orVal(face, "Arial") != "Arial" {
		font = valCanon(face)
	}
	str := func(c string) any {
		if c == "" {
			return nil
		}
		return c
	}
	var al any
	if h, ok := orVal(stGet(st, "halign"), "").(string); ok {
		al = hAlign[h]
	}
	va := "bottom"
	if v, ok := orVal(stGet(st, "valign"), "").(string); ok {
		if x, ok := vAlign[v]; ok {
			va = x
		}
	}
	out := canon.O("size", valCanon(size), "bold", truthy(stGet(st, "bold")), "italic", truthy(stGet(st, "italic")),
		"underline", truthy(stGet(st, "underline")), "font", font, "color", str(Color(stGet(st, "color"), colors)),
		"bg", str(Color(stGet(st, "bg"), colors)), "align", al, "valign", va, "wrap", stGet(st, "place") == "Wrap")
	var borders canon.Obj
	for _, sn := range [][2]string{{"l", "left"}, {"t", "top"}, {"r", "right"}, {"b", "bottom"}} {
		b := stGet(st, "b"+sn[0])
		if !truthy(b) {
			continue
		}
		t, ok := b.(base.Tuple)
		if !ok || len(t) != 3 {
			py.Throw("ValueError", "рамка – не кортеж (толщина, вид, цвет)")
		}
		c := Color(orVal(t[2], stGet(st, "bc")), colors)
		if c == "" {
			c = "#000000"
		}
		bo := canon.O("color", c)
		ls := "solid"
		if s, ok := t[1].(string); ok {
			if x, ok := lineOf[s]; ok {
				ls = x
			}
		}
		if ls != "solid" {
			bo = append(bo, canon.KV{K: "style", V: ls})
		}
		bo = append(bo, canon.KV{K: "width", V: intOfW(t[0])})
		borders = append(borders, canon.KV{K: sn[1], V: bo})
	}
	if borders != nil {
		slices.SortStableFunc(borders, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
		out = append(out, canon.KV{K: "borders", V: borders})
	}
	return out
}
