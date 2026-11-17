// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/sheetcmp.py (вывод по макету: xlsx_layout, node_layout, align_rows, compare_template)
package reference

// Лист – данные узла sheet (mxl.to_node) и ячейки со значениями (параметр, шаблон, текст от кода: values [(r, c)]);
// эталон – XLSX, который сервер 1С записал из табличного документа поля. Строки сопоставляются по текстам макета и
// раскладке ячеек: строк данных у примера и у базы разное число – лишние строки данных не ошибка. Значения –
// заполнено/пусто (совпавший текст – тоже совпадение: подписи из метаданных код вычисляет, как 1С).

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	xlsxW = 6 // ширина колонки XLSX (символы) × 6 = px листа 1С
	tol   = 3 // px: совпадение границ ячеек и колонок
	hTol  = 2 // px: высота строки
)

// xlsxH – высота строки XLSX (пункты) → px: 4 / 3.
const xlsxH = 4.0 / 3.0

var sides = []string{"left", "top", "right", "bottom"}

var reWS = pyre.MustCompile(`\s+`, 0)

// tText – _t: текст без лишних пробелов (неразрывный – пробел).
func tText(v any) string {
	s := ""
	if d, ok := v.(*pyDate); ok && truthy(v) {
		s = d.String()
	} else if truthy(v) {
		s = str(v)
	}
	return py.Strip(reWS.Sub(" ", strings.ReplaceAll(s, "\u00a0", " "), 0))
}

// lcell – ячейка общего вида: строка, границы x, строк объединения, колонок (XLSX), текст, шрифт, цвет, фон,
// выравнивание, значение (лист).
type lcell struct {
	r, x0, x1, rs, cols     any
	t                       string
	size                    float64
	bold, italic, underline bool
	font, color, bg, align  any
	value                   bool
}

// lrow – строка общего вида: высота, уровень группы, ячейки; tail – пустая строка в конце до разделителя (XLSX).
type lrow struct {
	h, level any
	cells    []*lcell
	tail     bool
}

// layout – общий вид стороны: границы колонок, строки, вертикальные линии по строкам, горизонтальные по границам
// строк (отрезки), разделители страниц.
type layout struct {
	edges  []any
	rows   []*lrow
	v      []*oset
	hb     [][]any
	breaks []any
}

// line – линия рамки: строка, сторона, x0, x1, строк.
type line struct {
	r      any
	side   string
	x0, x1 any
	rs     any
}

func minAny(a, b any) any {
	if less(b, a) {
		return b
	}
	return a
}

func maxAny(a, b any) any {
	if less(a, b) {
		return b
	}
	return a
}

// pyRange – range(a, b) целых.
func pyRange(a, b any) []int {
	x, y := mustInt(a), mustInt(b)
	var out []int
	for k := x; k < y; k++ {
		out = append(out, k)
	}
	return out
}

func at(n int, i any) int {
	k, ok := intOf(i)
	if !ok {
		py.Throw("TypeError", "list indices must be integers or slices, not "+typeName(i))
	}
	if k < 0 {
		k += n
	}
	if k < 0 || k >= n {
		py.Throw("IndexError", "list index out of range")
	}
	return k
}

// buildLayout – _layout.
func buildLayout(edges []any, rows []*lrow, cells []*lcell, lines []line) *layout {
	n := len(rows)
	for _, c := range cells {
		r := rows[at(n, c.r)]
		r.cells = append(r.cells, c)
	}
	v := make([]*oset, n)
	for i := range v {
		v[i] = newOset()
	}
	hb := make([][]any, n+1)
	for _, l := range lines {
		switch l.side {
		case "left":
			for _, k := range pyRange(l.r, minAny(add(l.r, l.rs), int64(n))) {
				v[at(n, k)].add(l.x0)
			}
		case "right":
			for _, k := range pyRange(l.r, minAny(add(l.r, l.rs), int64(n))) {
				v[at(n, k)].add(l.x1)
			}
		case "top":
			k := at(n+1, l.r)
			hb[k] = append(hb[k], tup{l.x0, l.x1})
		case "bottom":
			k := at(n+1, minAny(add(l.r, l.rs), int64(n)))
			hb[k] = append(hb[k], tup{l.x0, l.x1})
		}
	}
	for _, r := range rows {
		keys := make(map[*lcell]any, len(r.cells))
		for _, c := range r.cells {
			keys[c] = c.x0
		}
		slices.SortStableFunc(r.cells, func(a, b *lcell) int {
			if less(keys[a], keys[b]) {
				return -1
			}
			if less(keys[b], keys[a]) {
				return 1
			}
			return 0
		})
	}
	out := &layout{edges: edges, rows: rows, v: v, hb: make([][]any, len(hb))}
	for i, x := range hb {
		out.hb[i] = union(x)
	}
	return out
}

// union – _union: отрезки по порядку, слитые при зазоре не больше TOL.
func union(segs []any) []any {
	var out []any
	for _, s := range sorted(segs) {
		a, b := s.(tup)[0], s.(tup)[1]
		if len(out) > 0 && le(a, add(out[len(out)-1].(tup)[1], int64(tol))) {
			last := out[len(out)-1].(tup)
			out[len(out)-1] = tup{last[0], maxAny(last[1], b)}
		} else {
			out = append(out, tup{a, b})
		}
	}
	return out
}

// xlsxLayout – xlsx_layout: XLSX табличного документа → общий вид + разделители страниц (после строки, от 0).
func xlsxLayout(p string) *layout {
	_, ws := loadSheet(p)
	maxCol, maxRow := ws.maxCol(), ws.maxRow()
	edges := []any{int64(0)}
	for c := 1; c <= maxCol; c++ {
		w := 8.43
		if d, ok := ws.cols[columnLetter(c)]; ok {
			cw := 13.0
			if v, ok := d.Get("width"); ok {
				cw = floatAttr(v)
			}
			if cw != 0 {
				w = cw
			}
		}
		edges = append(edges, add(edges[len(edges)-1], py.RoundToInt(w*xlsxW)))
	}
	rngOf := map[[2]int][4]int{}
	for _, m := range ws.merges {
		for r := m[0]; r <= m[2]; r++ {
			for c := m[1]; c <= m[3]; c++ {
				rngOf[[2]int{r, c}] = m
			}
		}
	}
	var rows []*lrow
	var cells []*lcell
	var lines []line
	for r := 1; r <= maxRow; r++ {
		h, level := any(int64(15)), any(int64(0))
		if d, ok := ws.rowDims[r]; ok {
			if v, ok := d.Get("ht"); ok {
				if f := floatAttr(v); f != 0 {
					h = py.RoundToInt(f * xlsxH)
				}
			}
			if v, ok := d.Get("outlineLevel"); ok {
				level = intAttr(v)
			}
		}
		rows = append(rows, &lrow{h: h, level: level})
		for c := 1; c <= maxCol; c++ {
			rg, ok := rngOf[[2]int{r, c}]
			if !ok {
				rg = [4]int{r, c, r, c}
			}
			r0, c0, r1, c1 := rg[0], rg[1], rg[2], rg[3]
			x := ws.cell(r, c)
			b := ws.borderOf(x)
			for _, side := range sides {
				s := b.side(side)
				if s == nil || s.style == "" {
					continue
				}
				if side == "left" && c != c0 || side == "right" && c != c1 || side == "top" && r != r0 ||
					side == "bottom" && r != r1 {
					continue // внутри объединения линий нет
				}
				lines = append(lines, line{int64(r - 1), side, edges[c-1], edges[c], int64(1)})
			}
			if r != r0 || c != c0 {
				continue
			}
			f := ws.font(x)
			var bg any
			if fl := ws.fill(x); fl != nil && fl.fillType == "solid" {
				bg = xcolor(fl.fg)
			}
			cell := &lcell{r: int64(r - 1), x0: edges[c0-1], x1: edges[c1], rs: int64(r1 - r0 + 1),
				cols: int64(c1 - c0 + 1), t: tText(x.value), size: 8.0, font: "Arial"}
			if f.sz != nil && *f.sz != 0 {
				cell.size = *f.sz
			}
			cell.bold, cell.italic, cell.underline = f.b, f.i, f.u != ""
			if f.name != "" {
				cell.font = f.name
			}
			cell.color = xcolor(f.color)
			if bg != nil && bg != "#ffffff" {
				cell.bg = bg
			}
			if x.xf.horiz != "" && x.xf.horiz != "general" {
				cell.align = x.xf.horiz
			}
			if cell.t != "" || cell.bg != nil {
				cells = append(cells, cell)
			}
		}
	}
	var breaks []int
	for _, id := range ws.breaks {
		if id != 0 {
			breaks = append(breaks, id-1)
		}
	}
	slices.Sort(breaks)
	// пустые строки в конце документа 1С в XLSX не пишет, разделитель после них – пишет: строки до разделителя
	if len(breaks) > 0 {
		for range max(0, breaks[len(breaks)-1]+1-len(rows)) {
			rows = append(rows, &lrow{h: int64(15), level: int64(0), tail: true})
		}
	}
	out := buildLayout(edges, rows, cells, lines)
	for _, b := range breaks {
		out.breaks = append(out.breaks, int64(b))
	}
	return out
}

// floatAttr – Float дескриптора openpyxl из строки атрибута: не число – TypeError.
func floatAttr(s string) float64 {
	var f float64
	if e := py.Catch(func() { f = py.ParseFloat(s) }); e != nil {
		py.Throw("TypeError", "expected <class 'float'>")
	}
	return f
}

// intAttr – Integer дескриптора: не целое – TypeError.
func intAttr(s string) any {
	var v any
	if e := py.Catch(func() { v = py.IntFromStr(s) }); e != nil {
		py.Throw("TypeError", "expected <class 'int'>")
	}
	return v
}

func (ws *xSheet) font(c *xCell) *xFont {
	if c.xf.font < 0 || c.xf.font >= len(ws.fonts) {
		py.Throw("IndexError", "list index out of range")
	}
	return ws.fonts[c.xf.font]
}

func (ws *xSheet) fill(c *xCell) *xFill {
	if c.xf.fill < 0 || c.xf.fill >= len(ws.fills) {
		py.Throw("IndexError", "list index out of range")
	}
	return ws.fills[c.xf.fill]
}

// floatOf – float(x) для числа или строки.
func floatOf(v any) float64 {
	switch x := v.(type) {
	case string:
		return py.ParseFloat(x)
	case int64, *big.Int, float64, bool:
		return py.ToFloat(x)
	}
	py.Throw("TypeError", "float() argument must be a string or a real number, not '"+typeName(v)+"'")
	return 0
}

// lowerOr – (v or "").lower() or None.
func lowerOr(v any) any {
	if !truthy(v) {
		return nil
	}
	s := py.Lower(strOf(v, "lower"))
	if s == "" {
		return nil
	}
	return s
}

// nodeLayout – node_layout: данные узла sheet + ячейки со значениями → общий вид + разделители.
func nodeLayout(data, values any) *layout {
	edges := []any{int64(0)}
	for _, w := range orList(get(data, "columns", nil)) {
		edges = append(edges, add(edges[len(edges)-1], w))
	}
	styles := orList(get(data, "styles", nil))
	hs := orList(get(data, "rows", nil))
	n := len(hs)
	level := make([]any, n)
	for i := range level {
		level[i] = int64(0)
	}
	for _, g := range orList(get(data, "outline", nil)) {
		for _, k := range pyRange(item(g, "from"), add(minAny(item(g, "to"), int64(n-1)), int64(1))) {
			i := at(n, k)
			level[i] = maxAny(level[i], item(g, "level"))
		}
	}
	rows := make([]*lrow, n)
	for i, h := range hs {
		rows[i] = &lrow{h: h, level: level[i]}
	}
	vals := newOset()
	for _, x := range list(orNil(values)) {
		vals.add(tup(list(x)))
	}
	var cells []*lcell
	var lines []line
	last := func(i any) any { return edges[at(len(edges), minAny(i, int64(len(edges)-1)))] }
	for _, c := range orList(get(data, "cells", nil)) {
		st := styleOf(styles, c)
		x0, x1, rs := last(item(c, "c")), last(add(item(c, "c"), get(c, "cs", int64(1)))), get(c, "rs", int64(1))
		bs := get(st, "borders", nil)
		if !truthy(bs) {
			if truthy(get(st, "border", nil)) {
				d := py.NewDict[string, any]()
				for _, k := range sides {
					d.Set(k, py.NewDict[string, any]())
				}
				bs = d
			} else {
				bs = py.NewDict[string, any]()
			}
		}
		for _, side := range sides {
			if in(side, bs) {
				lines = append(lines, line{item(c, "r"), side, x0, x1, rs})
			}
		}
		cell := &lcell{r: item(c, "r"), x0: x0, x1: x1, rs: rs, t: tText(get(c, "text", nil))}
		if sz := get(st, "size", nil); truthy(sz) {
			cell.size = floatOf(sz)
		} else {
			cell.size = 8
		}
		cell.bold, cell.italic = truthy(get(st, "bold", nil)), truthy(get(st, "italic", nil))
		cell.underline = truthy(get(st, "underline", nil))
		cell.font = get(st, "font", nil)
		if !truthy(cell.font) {
			cell.font = "Arial"
		}
		cell.color, cell.bg, cell.align = lowerOr(get(st, "color", nil)), lowerOr(get(st, "bg", nil)), get(st, "align", nil)
		cell.value = vals.has(tup{item(c, "r"), item(c, "c")})
		if cell.bg == "#ffffff" {
			cell.bg = nil
		}
		if cell.t != "" || cell.bg != nil || cell.value {
			cells = append(cells, cell)
		}
	}
	out := buildLayout(edges, rows, cells, lines)
	out.breaks = append([]any{}, orList(get(data, "breaks", nil))...)
	return out
}

func orNil(v any) any {
	if !truthy(v) {
		return []any{}
	}
	return v
}

// inside – _inside: ячейка XLSX o без объединения внутри нашей c и с общим краем (1С записывает в XLSX ячейку строки
// с другим набором колонок – текст в крайнюю колонку по выравниванию, без объединения).
func inside(o, c *lcell) bool {
	return eq(o.cols, int64(1)) && le(sub(c.x0, int64(tol)), o.x0) && le(o.x1, add(c.x1, int64(tol))) &&
		(le(abs(sub(o.x0, c.x0)), int64(tol)) || le(abs(sub(o.x1, c.x1)), int64(tol)))
}

// near – _near: ближайшее к x из xs, если оно не дальше tol; иначе nil.
func near(x any, xs []any) any {
	if len(xs) == 0 {
		return nil
	}
	best, bd := xs[0], abs(sub(xs[0], x))
	for _, y := range xs[1:] {
		if d := abs(sub(y, x)); less(d, bd) {
			best, bd = y, d
		}
	}
	if !le(bd, int64(tol)) {
		return nil
	}
	return best
}

// score – _score: похожесть строки 1С a и нашей b; > 0 – строки можно сопоставить.
func score(a, b *lrow) float64 {
	ca, cb := a.cells, b.cells
	hOK := func() bool { return le(abs(sub(a.h, b.h)), int64(hTol)) }
	if len(ca) == 0 && len(cb) == 0 {
		if hOK() {
			return 0.5
		}
		return 0.2
	}
	if len(ca) == 0 || len(cb) == 0 {
		return -1.0
	}
	ta, sb := map[string]bool{}, map[string]bool{}
	for _, c := range ca {
		if c.t != "" {
			ta[c.t] = true
		}
	}
	for _, c := range cb {
		if c.t != "" && !c.value {
			sb[c.t] = true
		}
	}
	both, only := 0, 0
	for t := range sb {
		if ta[t] {
			both++
		} else {
			only++
		}
	}
	s := 3.0*float64(both) - 2.0*float64(only)
	x0a := make([]any, len(ca))
	for i, c := range ca {
		x0a[i] = c.x0
	}
	for _, c := range cb {
		m := near(c.x0, x0a)
		if m == nil {
			s -= 0.5
			continue
		}
		hit := false
		for _, o := range ca {
			if eq(o.x0, m) && le(abs(sub(o.x1, c.x1)), int64(tol)) {
				hit = true
				break
			}
		}
		if hit {
			s += 1.0
		} else {
			s += 0.5
		}
	}
	x0b := make([]any, len(cb))
	for i, c := range cb {
		x0b[i] = c.x0
	}
	k := 0
	for _, c := range ca {
		if c.t != "" && near(c.x0, x0b) == nil {
			k++
		}
	}
	s -= 0.5 * float64(k)
	if hOK() {
		return s + 0.5
	}
	return s + 0.0
}

// alignRows – align_rows: сопоставление строк (выравнивание с пропусками, максимум суммы похожести) → [(i, j)].
func alignRows(ref, our *layout) [][2]int {
	A, B := ref.rows, our.rows
	n, m := len(A), len(B)
	sc := make([][]float64, n)
	for i := range sc {
		sc[i] = make([]float64, m)
		for j := range sc[i] {
			sc[i][j] = score(A[i], B[j])
		}
	}
	dp := make([][]float64, n+1)
	for i := range dp {
		dp[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := math.Max(dp[i+1][j], dp[i][j+1])
			if sc[i][j] > 0 {
				best = math.Max(best, sc[i][j]+dp[i+1][j+1])
			}
			dp[i][j] = best
		}
	}
	var out [][2]int
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case sc[i][j] > 0 && dp[i][j] == sc[i][j]+dp[i+1][j+1]:
			out = append(out, [2]int{i, j})
			i, j = i+1, j+1
		case dp[i][j] == dp[i+1][j]:
			i++
		default:
			j++
		}
	}
	return out
}

func rowText(row *lrow, limit int) string {
	var ts []string
	for _, c := range row.cells {
		if c.t != "" {
			ts = append(ts, c.t)
		}
	}
	if s := slice(strings.Join(ts, " | "), limit); s != "" {
		return s
	}
	return "пустая, " + str(row.h) + " px"
}

func segText(segs []any) string {
	var ps []string
	for _, s := range segs {
		ps = append(ps, str(s.(tup)[0])+"–"+str(s.(tup)[1]))
	}
	if len(ps) == 0 {
		return "нет"
	}
	return strings.Join(ps, ", ")
}

// segsEqual – _segs_equal: отрезки линий совпадают с точностью TOL по концам (короткие куски ≤ TOL не в счёт).
func segsEqual(a, b []any) bool {
	long := func(xs []any) []tup {
		var out []tup
		for _, s := range xs {
			t := s.(tup)
			if less(int64(tol), sub(t[1], t[0])) {
				out = append(out, t)
			}
		}
		return out
	}
	la, lb := long(a), long(b)
	if len(la) != len(lb) {
		return false
	}
	for k := range la {
		if !le(abs(sub(la[k][0], lb[k][0])), int64(tol)) || !le(abs(sub(la[k][1], lb[k][1])), int64(tol)) {
			return false
		}
	}
	return true
}

// fontText – _font_text: «Arial 9pt ж к ч».
func fontText(size float64, bold, italic, underline bool, face any) string {
	s := str(face) + " " + formatG(size) + "pt"
	if bold {
		s += " ж"
	}
	if italic {
		s += " к"
	}
	if underline {
		s += " ч"
	}
	return s
}

// formatG – format(f, "g") Python.
func formatG(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	return strconv.FormatFloat(f, 'g', 6, 64)
}

// CompareTemplate – compare_template: лист вывода по макету (данные узла sheet и ячейки со значениями, JSON) против
// XLSX 1С → строки сверки. Виды: строки, тексты макета, значения, ячейки (границы и объединения), шрифт, фон и цвет,
// выравнивание, рамки, высота строк, колонки, группы строк, разделители. Ошибка – исключение Python.
func CompareTemplate(xlsxPath string, data, values any) (out []Row, err error) {
	if e := py.Catch(func() { out = compareTemplate(xlsxPath, data, values) }); e != nil {
		return nil, e
	}
	return out, nil
}

func compareTemplate(xlsxPath string, data, values any) []Row {
	ref, our := xlsxLayout(xlsxPath), nodeLayout(data, values)
	pairs := alignRows(ref, our)
	var out []Row
	mi, mj := map[int]bool{}, map[int]bool{}
	for _, p := range pairs {
		mi[p[0]], mj[p[1]] = true, true
	}
	dataX := newOset() // начала ячеек значений в сопоставленных строках – строки данных
	for _, p := range pairs {
		rc := our.rows[p[1]].cells
		all := len(rc) > 0
		for _, c := range rc {
			if !c.value && c.t != "" {
				all = false
			}
		}
		if all {
			dataX.add(x0s(ref.rows[p[0]]))
		}
	}
	out = append(out, Row{"строки", "1С " + strconv.Itoa(len(ref.rows)) + " | у нас " + strconv.Itoa(len(our.rows)) +
		", сопоставлено " + strconv.Itoa(len(pairs)), true})
	lastRef := -1
	for i, r := range ref.rows {
		if len(r.cells) > 0 && !r.tail {
			lastRef = max(lastRef, i)
		}
	}
	tailJ := -1
	for _, p := range pairs {
		if p[0] <= lastRef {
			tailJ = max(tailJ, p[1])
		}
	}
	afterRef := false
	for _, p := range pairs {
		if p[0] > lastRef {
			afterRef = true
		}
	}
	for j, row := range our.rows {
		if mj[j] {
			continue
		}
		if len(row.cells) == 0 && j > tailJ && !afterRef {
			out = append(out, Row{"строки", "у нас пустая строка " + strconv.Itoa(j+1) +
				" в конце – в XLSX 1С пустые строки в конце не пишет", true})
			continue
		}
		static := false
		for _, c := range row.cells {
			if c.t != "" && !c.value {
				static = true
			}
		}
		switch {
		case static:
			out = append(out, Row{"строки", "у нас строка " + strconv.Itoa(j+1) + " – у 1С нет: " + rowText(row, 90), false})
		case len(row.cells) > 0:
			out = append(out, Row{"строки", "у нас строка данных " + strconv.Itoa(j+1) + " – у 1С нет (строк данных у " +
				"примера и базы разное число): " + rowText(row, 90), true})
		default:
			out = append(out, Row{"строки", "у нас пустая строка " + strconv.Itoa(j+1) + " (" + str(row.h) +
				" px) – у 1С нет", false})
		}
	}
	for i, row := range ref.rows {
		if mi[i] {
			continue
		}
		xs := x0s(row)
		if len(xs) > 0 && dataX.has(xs) {
			out = append(out, Row{"строки", "у 1С строка данных " + strconv.Itoa(i+1) + " – у нас нет (строк данных у " +
				"примера и базы разное число): " + rowText(row, 90), true})
		} else {
			out = append(out, Row{"строки", "у 1С строка " + strconv.Itoa(i+1) + " – у нас нет: " + rowText(row, 90), false})
		}
	}
	for _, p := range pairs {
		i, j := p[0], p[1]
		ra, rb := ref.rows[i], our.rows[j]
		where := "строка 1С " + strconv.Itoa(i+1) + " / у нас " + strconv.Itoa(j+1)
		used := map[int]bool{}
		for _, c := range rb.cells {
			var cand []int
			for k, o := range ra.cells {
				if !used[k] && le(abs(sub(o.x0, c.x0)), int64(tol)) {
					cand = append(cand, k)
				}
			}
			if len(cand) == 0 {
				for k, o := range ra.cells {
					if !used[k] && inside(o, c) {
						cand = append(cand, k)
					}
				}
			}
			k := -1
			if len(cand) > 0 {
				k = cand[0]
				bd := abs(sub(ra.cells[k].x0, c.x0))
				for _, q := range cand[1:] {
					if d := abs(sub(ra.cells[q].x0, c.x0)); less(d, bd) {
						k, bd = q, d
					}
				}
			}
			if k < 0 && c.t != "" && !c.value {
				for q, o := range ra.cells {
					if !used[q] && o.t == c.t {
						k = q
						break
					}
				}
			}
			if k < 0 {
				if c.value {
					t := where + ": у нас «" + slice(c.t, 40) + "» | у 1С пусто (x " + str(c.x0) + ")"
					if c.t != "" {
						t += " – заполнено/пусто"
					}
					out = append(out, Row{"значения", t, c.t == ""})
				} else if c.t != "" {
					out = append(out, Row{"тексты макета", where + ": «" + slice(c.t, 60) + "» – у 1С нет", false})
				}
				continue
			}
			used[k] = true
			o := ra.cells[k]
			if c.value {
				good := (c.t != "") == (o.t != "")
				t := where + ": у нас «" + slice(c.t, 40) + "» | у 1С «" + slice(o.t, 40) + "»"
				if !good {
					t += " – заполнено/пусто"
				}
				out = append(out, Row{"значения", t, good})
			} else if c.t != "" || o.t != "" {
				t := where + ": 1С «" + slice(o.t, 60) + "»"
				if o.t != c.t {
					t += " | у нас «" + slice(c.t, 60) + "»"
				}
				out = append(out, Row{"тексты макета", t, o.t == c.t})
			}
			ot := o.t
			if ot == "" {
				ot = c.t
			}
			if (less(int64(tol), abs(sub(o.x0, c.x0))) || less(int64(tol), abs(sub(o.x1, c.x1)))) && !inside(o, c) ||
				!eq(o.rs, c.rs) {
				t := where + " «" + slice(ot, 30) + "»: 1С x " + str(o.x0) + "–" + str(o.x1)
				if less(int64(1), o.rs) {
					t += " ×" + str(o.rs) + " строк"
				}
				t += " | у нас x " + str(c.x0) + "–" + str(c.x1)
				if less(int64(1), c.rs) {
					t += " ×" + str(c.rs) + " строк"
				}
				out = append(out, Row{"ячейки", t, false})
			} else {
				out = append(out, Row{"ячейки", where + " «" + slice(ot, 30) + "»: x " + str(o.x0) + "–" + str(o.x1), true})
			}
			if o.t != "" && c.t != "" {
				good := o.bold == c.bold && o.italic == c.italic && o.underline == c.underline && eq(o.font, c.font) &&
					eq(py.ToInt(o.size), py.ToInt(c.size)) // в XLSX 1С пишет целые пункты: 9,8 → 9
				t := where + " «" + slice(o.t, 30) + "»: 1С " + fontText(o.size, o.bold, o.italic, o.underline, o.font)
				if !good {
					t += " | у нас " + fontText(c.size, c.bold, c.italic, c.underline, c.font)
				}
				out = append(out, Row{"шрифт", t, good})
				if !(o.color == nil || o.color == "#000000") || !(c.color == nil || c.color == "#000000" ||
					c.color == "#262d30") {
					good := eq(o.color, c.color)
					byData := !good && c.value && o.t != c.t
					t := where + " «" + slice(o.t, 30) + "»: цвет текста 1С " + str(o.color)
					if !good {
						t += " | у нас " + str(c.color)
					}
					if byData {
						t += " – значение другое: оформление по данным"
					}
					out = append(out, Row{"фон и цвет", t, good || byData})
				}
				if truthy(o.align) && !eq(c.align, o.align) && !(eq(o.align, "left") && c.align == nil) {
					num := reNum.Match(o.t) != nil
					if !(c.value && num != (reNum.Match(c.t) != nil)) {
						ca := c.align
						if !truthy(ca) {
							ca = "left"
						}
						out = append(out, Row{"выравнивание", where + " «" + slice(o.t, 30) + "»: 1С " + str(o.align) +
							" | у нас " + str(ca), false})
					}
				}
			}
			if truthy(o.bg) || truthy(c.bg) {
				good := eq(o.bg, c.bg)
				t := where + " «" + slice(ot, 30) + "»: фон 1С " + str(o.bg)
				if !good {
					t += " | у нас " + str(c.bg)
				}
				out = append(out, Row{"фон и цвет", t, good})
			}
		}
		for k, o := range ra.cells {
			if !used[k] && o.t != "" {
				out = append(out, Row{"тексты макета", where + ": у 1С «" + slice(o.t, 60) + "» (x " + str(o.x0) +
					") – у нас нет", false})
			}
		}
		va, vb := sorted(ref.v[i].items), sorted(our.v[j].items)
		var miss, extra []any
		for _, x := range va {
			if near(x, vb) == nil {
				miss = append(miss, x)
			}
		}
		for _, x := range vb {
			if near(x, va) == nil {
				extra = append(extra, x)
			}
		}
		topOK := segsEqual(ref.hb[i], our.hb[j])
		botOK := segsEqual(ref.hb[i+1], our.hb[j+1])
		if len(va) > 0 || len(vb) > 0 || len(ref.hb[i]) > 0 || len(our.hb[j]) > 0 || len(ref.hb[i+1]) > 0 ||
			len(our.hb[j+1]) > 0 {
			var bad []string
			if len(miss) > 0 {
				bad = append(bad, "вертикальные у 1С x "+repr(miss)+" – у нас нет")
			}
			if len(extra) > 0 {
				bad = append(bad, "вертикальные у нас x "+repr(extra)+" – у 1С нет")
			}
			if !topOK {
				bad = append(bad, "сверху 1С "+segText(ref.hb[i])+" | у нас "+segText(our.hb[j]))
			}
			if !botOK {
				bad = append(bad, "снизу 1С "+segText(ref.hb[i+1])+" | у нас "+segText(our.hb[j+1]))
			}
			t := where + ": "
			if len(bad) > 0 {
				t += strings.Join(bad, "; ")
			} else {
				t += "вертикальные " + strconv.Itoa(len(va)) + ", линии сверху и снизу совпали"
			}
			out = append(out, Row{"рамки", t, len(bad) == 0})
		}
		good := le(abs(sub(ra.h, rb.h)), int64(hTol))
		wrap := false
		for _, c := range rb.cells {
			if c.value {
				wrap = true
			}
		}
		t := where + ": 1С " + str(ra.h) + " px | у нас " + str(rb.h) + " px"
		if !good && wrap {
			t += " (в строке значения – высота по тексту примера)"
		}
		out = append(out, Row{"высота строк", t, good || wrap})
		if truthy(ra.level) || truthy(rb.level) {
			out = append(out, Row{"группы строк", where + ": уровень 1С " + str(ra.level) + " | у нас " + str(rb.level),
				eq(ra.level, rb.level)})
		}
	}
	ea, eb := ref.edges, our.edges
	var miss, extra []any
	for _, x := range ea {
		if near(x, eb) == nil {
			miss = append(miss, x)
		}
	}
	for _, x := range eb {
		if near(x, ea) == nil {
			extra = append(extra, x)
		}
	}
	t := "границ колонок 1С " + strconv.Itoa(len(ea)) + " | у нас " + strconv.Itoa(len(eb)) + "; ширина листа 1С " +
		str(ea[len(ea)-1]) + " | у нас " + str(eb[len(eb)-1]) + " px"
	if len(miss) > 0 {
		t += "; нет у нас: " + repr(miss[:min(12, len(miss))])
	}
	if len(extra) > 0 {
		t += "; лишние у нас: " + repr(extra[:min(12, len(extra))])
	}
	out = append(out, Row{"колонки", t, len(miss) == 0 && len(extra) == 0})
	rbMap := newOmap()
	for _, p := range pairs {
		rbMap.set(int64(p[0]), int64(p[1]))
	}
	for _, b := range ref.breaks {
		j, ok := rbMap.get(b)
		good := ok && contains(our.breaks, j)
		t := "разделитель страниц после строки 1С " + str(add(b, int64(1)))
		switch {
		case good:
		case ok:
			t += " – у нас нет"
		default:
			t += " – строка не сопоставлена"
		}
		out = append(out, Row{"разделители", t, good})
	}
	back := newOmap()
	for _, p := range pairs {
		back.set(int64(p[1]), int64(p[0]))
	}
	for _, b := range our.breaks {
		i, _ := back.get(b)
		if !contains(ref.breaks, i) {
			out = append(out, Row{"разделители", "у нас разделитель после строки " + str(add(b, int64(1))) + " – у 1С нет",
				false})
		}
	}
	return out
}

// x0s – tuple(c["x0"] for c in row["cells"] if c["t"]).
func x0s(row *lrow) tup {
	out := tup{}
	for _, c := range row.cells {
		if c.t != "" {
			out = append(out, c.x0)
		}
	}
	return out
}
