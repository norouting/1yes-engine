// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcsresult.py
package dcsresult

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ---------- лист: колонки по x-границам всех блоков, строки подряд ----------

// Group – группа строк листа (outline): с, по, уровень.
type Group struct{ From, To, Level int }

// Canon – {"from", "to", "level"}.
func (g Group) Canon() any { return canon.O("from", g.From, "to", g.To, "level", g.Level) }

// Style – стиль листа: пары по возрастанию ключа (dict(sorted(...)) Python).
type Style = canon.Obj

// StyleKey – ключ таблицы стилей: пары без пустых значений (None, False, 0, ""), по ключу; равные числа (10 и 10.0,
// True и 1) – один ключ, как у кортежа Python.
func StyleKey(st Style) string {
	var b strings.Builder
	for _, kv := range st {
		b.WriteString(kv.K)
		b.WriteByte('\x00')
		keyOf(&b, kv.V)
		b.WriteByte('\x01')
	}
	return b.String()
}

func keyOf(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("N")
	case bool:
		if x {
			b.WriteString("n1")
		} else {
			b.WriteString("n0")
		}
	case string:
		b.WriteString("s" + x)
	case int:
		b.WriteString("n" + strconv.Itoa(x))
	case int64, float64:
		if f, ok := x.(float64); ok && !py.IsInteger(f) {
			b.WriteString("f" + strconv.FormatFloat(f, 'g', -1, 64))
			return
		}
		b.WriteString("n" + py.Str(py.ToInt(x)))
	case canon.Obj:
		b.WriteString("(")
		for _, kv := range x {
			b.WriteString(kv.K + "\x02")
			keyOf(b, kv.V)
			b.WriteByte('\x03')
		}
		b.WriteString(")")
	default:
		b.WriteString("?" + string(canon.Encode(x)))
	}
}

// Empty – v in (None, False, 0, ""): значение стиля не записывается.
func Empty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case int:
		return x == 0
	case int64:
		return x == 0
	case float64:
		return x == 0
	}
	return false
}

// MakeStyle – tuple(sorted((k, v) for k, v in s.items() if v not in (None, False, 0, ""))).
func MakeStyle(kv ...any) Style {
	var st Style
	for i := 0; i < len(kv); i += 2 {
		if v := kv[i+1]; !Empty(v) {
			st = append(st, canon.KV{K: kv[i].(string), V: v})
		}
	}
	slices.SortStableFunc(st, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
	return st
}

type sheetCell struct {
	r, x0 int
	x1    *int // nil – без правой границы
	rs    int
	text  string
	s     int
	icon  *int
	// f – пути полей схемы, значения которых в ячейке (nil – нет: в карту ячеек не идёт), res – ресурс
	f   []string
	res bool
	// recs – записи компоновки, из которых ячейка (Data; nil – нет)
	recs []int
}

// Sheet – табличный документ в пикселях: ячейки по x-границам (как у 1С, общая сетка всех блоков), строки подряд.
type Sheet struct {
	Rows    []int // высоты, px
	cells   []sheetCell
	Outline []Group
	Styles  []Style
	si      map[string]int
}

// NewSheet – Sheet().
func NewSheet() *Sheet {
	return &Sheet{Rows: []int{}, Outline: []Group{}, Styles: []Style{}, si: map[string]int{}}
}

// Row – строка высотой pt пунктов → её номер.
func (sh *Sheet) Row(pt int64) int {
	sh.Rows = append(sh.Rows, int(math.RoundToEven(float64(pt)*PT)))
	return len(sh.Rows) - 1
}

// Style – номер стиля в таблице стилей (пары ключ, значение).
func (sh *Sheet) Style(kv ...any) int {
	st := MakeStyle(kv...)
	k := StyleKey(st)
	if i, ok := sh.si[k]; ok {
		return i
	}
	sh.si[k] = len(sh.Styles)
	sh.Styles = append(sh.Styles, st)
	return len(sh.Styles) - 1
}

// Cell – ячейка: строка, x-границы (x1 nil – без правой), текст, стиль, строк, значок (nil – нет).
func (sh *Sheet) Cell(r, x0 int, x1 *int, text string, style, rs int, icon *int) {
	sh.cells = append(sh.cells, sheetCell{r: r, x0: x0, x1: x1, rs: rs, text: text, s: style, icon: icon})
}

// CellFields – cell(..., fields, resource, recs): ячейка данных с путями полей схемы, значения которых в ней
// (группировка – её поля, ресурс – он сам), recs – записи компоновки, из которых ячейка (Data; nil – нет): карта ячеек
// для объяснения (FieldMap), в узел листа не идёт.
func (sh *Sheet) CellFields(r, x0 int, x1 *int, text string, style, rs int, fields []string, resource bool, recs []int) {
	c := sheetCell{r: r, x0: x0, x1: x1, rs: rs, text: text, s: style}
	if len(fields) > 0 {
		c.f, c.res = slices.Clone(fields), resource
	}
	if recs != nil {
		c.recs = append([]int{}, recs...)
	}
	sh.cells = append(sh.cells, c)
}

// edges – _edges: x-границы колонок по порядку и номер колонки по границе.
func (sh *Sheet) edges() ([]int, map[int]int) {
	set := map[int]bool{0: true}
	for _, c := range sh.cells {
		set[c.x0] = true
		if c.x1 != nil {
			set[*c.x1] = true
		}
	}
	edges := make([]int, 0, len(set))
	for x := range set {
		edges = append(edges, x)
	}
	slices.Sort(edges)
	col := make(map[int]int, len(edges))
	for i, x := range edges {
		col[x] = i
	}
	return edges, col
}

// FieldCell – ячейка данных в карте ячеек: пути полей схемы, ресурс ли (итог по полю), текст, записи компоновки, из
// которых она (nil – нет: примерные значения).
type FieldCell struct {
	Paths    []string
	Resource bool
	Text     string
	Recs     []int
}

// FieldMap – field_map: ячейки данных → поля схемы: {"строка:колонка" (как у узла листа): ячейка}.
func (sh *Sheet) FieldMap() *py.Dict[string, FieldCell] {
	_, col := sh.edges()
	out := py.NewDict[string, FieldCell]()
	for _, c := range sh.cells {
		if len(c.f) > 0 {
			out.Set(strconv.Itoa(c.r)+":"+strconv.Itoa(col[c.x0]), FieldCell{c.f, c.res, c.text, c.recs})
		}
	}
	return out
}

func ip(x int) *int { return &x }

func styleGet(st Style, k string) (any, bool) {
	for _, kv := range st {
		if kv.K == k {
			return kv.V, true
		}
	}
	return nil, false
}

// Cell узла sheet: r, c, text, s; cs, rs, icon, w – если есть.
type Cell struct {
	R, C    int
	Text    string
	S       int
	CS, RS  int  // 0 – нет
	Icon, W *int // nil – нет
}

// Canon – ключи в порядке Python.
func (c Cell) Canon() any {
	o := canon.O("r", c.R, "c", c.C, "text", c.Text, "s", c.S)
	if c.CS != 0 {
		o = append(o, canon.KV{K: "cs", V: c.CS})
	}
	if c.RS != 0 {
		o = append(o, canon.KV{K: "rs", V: c.RS})
	}
	if c.Icon != nil {
		o = append(o, canon.KV{K: "icon", V: *c.Icon})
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
	Styles  []Style
	Cells   []Cell
	Outline []Group
	Fix     canon.Obj // nil – нет
}

// Canon – {"columns", "rows", "styles", "cells", "outline"[, "fix"]}.
func (n *Node) Canon() any {
	cells := make([]any, len(n.Cells))
	for i, c := range n.Cells {
		cells[i] = c
	}
	out := make([]any, len(n.Outline))
	for i, g := range n.Outline {
		out[i] = g
	}
	st := make([]any, len(n.Styles))
	for i, s := range n.Styles {
		st[i] = s
	}
	o := canon.O("columns", n.Columns, "rows", n.Rows, "styles", st, "cells", cells, "outline", out)
	if n.Fix != nil {
		o = append(o, canon.KV{K: "fix", V: n.Fix})
	}
	return o
}

// Fix – фиксация документа: строк сверху и граница закреплённых колонок, px (nil – None).
type Fix struct {
	Top int
	X   *int
}

func styleSize(st Style) base.Value {
	if v, ok := styleGet(st, "size"); ok {
		return v
	}
	return int64(8)
}

func truthy(v any) bool { return !Empty(v) }

// ToNode – to_node: колонки по границам ячеек, ячейка – (r, c, rs, cs), у текста без правой границы – ширина текста w
// (заходит на пустые ячейки справа, как у 1С); fix – {"top", "left": колонок}.
func (sh *Sheet) ToNode(fix *Fix) *Node {
	edges, col := sh.edges()
	cells := []Cell{}
	for _, c := range sh.cells {
		out := Cell{R: c.r, C: col[c.x0], Text: c.text, S: c.s}
		if c.x1 != nil && col[*c.x1]-col[c.x0] > 1 {
			out.CS = col[*c.x1] - col[c.x0]
		}
		if c.rs > 1 {
			out.RS = c.rs
		}
		out.Icon = c.icon
		if c.x1 == nil {
			st := sh.Styles[c.s]
			b, _ := styleGet(st, "bold")
			out.W = ip(TextPx(c.text, styleSize(st), truthy(b), "Arial") + Pad*2)
		}
		cells = append(cells, out)
	}
	widths := []int{}
	for i := 1; i < len(edges); i++ {
		widths = append(widths, edges[i]-edges[i-1])
	}
	if len(widths) == 0 {
		widths = []int{100}
	}
	// последняя колонка – у текстов без правой границы: до конца самого длинного
	tail := 0
	for _, c := range sh.cells {
		if c.x1 == nil {
			tail = max(tail, c.x0+TextPx(c.text, styleSize(sh.Styles[c.s]), false, "Arial")+Pad*2)
		}
	}
	if tail > edges[len(edges)-1] {
		widths = append(widths, tail-edges[len(edges)-1])
	}
	n := &Node{Columns: widths, Rows: sh.Rows, Styles: sh.Styles, Cells: cells, Outline: sh.Outline}
	if fix != nil {
		var got canon.Obj
		if fix.Top != 0 {
			got = append(got, canon.KV{K: "top", V: fix.Top})
		}
		left := 0
		if fix.X != nil {
			left = col[*fix.X] // нет такой границы – 0
		}
		if left != 0 {
			got = append(got, canon.KV{K: "left", V: left})
		}
		if got != nil {
			n.Fix = got
		}
	}
	return n
}
