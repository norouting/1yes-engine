// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/sheetcmp.py
package reference

// Сверка листа (данные узла sheet) с табличным документом 1С, который сохранил form-shot (<режим>.sheet.html,
// <режим>.sheet.xlsx). Два вида:
//   - Compare – результат отчёта на СКД (лист dcsresult) против HTML5 табличного документа;
//   - CompareTemplate – вывод по макету (лист mxl: формы печати, отчёты без схемы СКД) против XLSX (общая сетка колонок,
//     объединения, шрифты, рамки, группы строк, разделители страниц), см. template.go.
//
// Результат отчёта на СКД (Compare): HTML5 – логические колонки в px, готовый текст, стили ячеек. Значения в строках –
// примерные, их не сверяем. Сверяется раскладка – то, что делает платформа: заголовок отчёта, строки блока
// «Параметры:», заголовки элементов структуры; шапка каждой таблицы (значения группировок колонок – данные, в сверке
// помечены); строки: уровни группировок (фон), отступ поля группировки по уровню, «Итого»; ресурсы: формат числа.

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const headerBG = "#f4ecc5"

var groupBGs = []string{"#f8f2d8", "#fbf9ec"}

// Row – строка сверки: вид, что, совпало.
type Row struct {
	Kind, Text string
	Good       bool
}

var (
	reValue   = pyre.MustCompile("^[-\\d\\s\u00a0.,]+$|^\\d\\d\\.\\d\\d\\.\\d{4}", 0)
	reRule    = pyre.MustCompile(`([^{}]+)\{([^}]*)\}`, 0)
	reTdClass = pyre.MustCompile(`td\.(\w+)`, 0)
	reDecl    = pyre.MustCompile(`([\w-]+)\s*:\s*([^;]+)`, 0)
	reStyle   = pyre.MustCompile(`<STYLE[^>]*>(.*?)</STYLE>`, pyre.S|pyre.I)
	reTable   = pyre.MustCompile(`<TABLE.*?</TABLE>`, pyre.S|pyre.I)
	reColW    = pyre.MustCompile(`<COL WIDTH=(\d+)`, 0)
	reTR      = pyre.MustCompile(`<TR[^>]*>(.*?)</TR>`, pyre.S|pyre.I)
	reTD      = pyre.MustCompile(`<TD([^>]*)>(.*?)</TD>`, pyre.S|pyre.I)
	reBR      = pyre.MustCompile(`<BR\s*/?>`, pyre.I)
	reTag     = pyre.MustCompile(`<[^>]+>`, 0)
	reSpaces  = pyre.MustCompile("[ \t\u00a0]+", 0)
	reClass   = pyre.MustCompile(`CLASS="?(\w+)`, 0)
	reColspan = pyre.MustCompile(`COLSPAN=(\d+)`, 0)
	reRowspan = pyre.MustCompile(`ROWSPAN=(\d+)`, 0)
	reDigit   = pyre.MustCompile(`\d`, 0)
	reNum     = pyre.MustCompile(`^-?[\d\s.,]+$`, 0)
)

// ---------- эталон: HTML табличного документа ----------

// cssStyle – стиль класса HTML 1С: {bg, size, bold, align, indent, color}; нет ключа – пусто (indent – nil).
type cssStyle struct {
	bg, align, color string
	size             float64
	bold             bool
	indent           any
}

// css – _css: классы стилей HTML 1С → стиль.
func css(text string) map[string]*cssStyle {
	out := map[string]*cssStyle{}
	for _, g := range reRule.FindAllGroups(text) {
		m := reTdClass.Search(g[0])
		if m == nil {
			continue
		}
		st := &cssStyle{}
		for _, kv := range reDecl.FindAllGroups(g[1]) {
			k, v := kv[0], py.Strip(kv[1])
			switch {
			case k == "background-color":
				st.bg = py.Lower(v)
			case k == "font-size" && strings.HasSuffix(v, "pt"):
				st.size = py.ParseFloat(v[:len(v)-2])
			case k == "font-weight" && v == "bold":
				st.bold = true
			case k == "text-align":
				st.align = v
			case k == "padding-left" && strings.HasSuffix(v, "px"):
				st.indent = py.IntFromStr(v[:len(v)-2])
			case k == "color":
				st.color = py.Lower(v)
			}
		}
		out[m.Group(1)] = st
	}
	return out
}

// refCell – ячейка эталона: текст, colspan, rowspan, стиль.
type refCell struct {
	text   string
	cs, rs any
	st     *cssStyle
}

func (c *refCell) indent() any {
	if c.st.indent == nil {
		return int64(2)
	}
	return c.st.indent
}

// block – таблица HTML: ширины колонок (px), строки ячеек.
type block struct {
	cols []any
	rows [][]*refCell
}

// reference – reference: HTML эталона → блоки по таблицам документа.
func reference(path string) []block {
	b, err := os.ReadFile(path)
	if err != nil {
		py.Throw(osErrType(err), err.Error())
	}
	text := py.ReadText(b)
	style := ""
	if m := reStyle.Search(text); m != nil {
		style = m.Group(1)
	}
	cs := css(style)
	var blocks []block
	for _, tb := range reTable.FindAll(text) {
		var cols []any
		for _, w := range reColW.FindAll(tb) {
			cols = append(cols, py.IntFromStr(w))
		}
		var rows [][]*refCell
		for _, tr := range reTR.FindAll(tb) {
			var cells []*refCell
			for _, g := range reTD.FindAllGroups(tr) {
				attrs, body := g[0], g[1]
				t := py.HTMLUnescape(reTag.Sub(" ", reBR.Sub("\n", body, 0), 0))
				parts := strings.Split(t, "\n")
				for i, x := range parts {
					parts[i] = py.Strip(reSpaces.Sub(" ", x, 0))
				}
				t = py.Strip(strings.Join(parts, "\n"))
				c := &refCell{text: t, cs: int64(1), rs: int64(1), st: &cssStyle{}}
				if m := reColspan.Search(attrs); m != nil {
					c.cs = py.IntFromStr(m.Group(1))
				}
				if m := reRowspan.Search(attrs); m != nil {
					c.rs = py.IntFromStr(m.Group(1))
				}
				if m := reClass.Search(attrs); m != nil {
					if st, ok := cs[m.Group(1)]; ok {
						c.st = st
					}
				}
				cells = append(cells, c)
			}
			rows = append(rows, cells)
		}
		blocks = append(blocks, block{cols: cols, rows: rows})
	}
	return blocks
}

// osErrType – тип исключения open() Python по ошибке Go.
func osErrType(err error) string {
	switch {
	case os.IsNotExist(err):
		return "FileNotFoundError"
	case os.IsPermission(err):
		return "PermissionError"
	case strings.Contains(err.Error(), "is a directory"):
		return "IsADirectoryError"
	}
	return "OSError"
}

// table – таблица листа: шапка (строки текстов), уровни строк, отступы по уровню, «Итого», числа ресурсов.
type table struct {
	head    [][]any
	levels  *oset
	indents *omap // уровень → *oset отступов
	total   bool
	numbers []any
}

// features – то, что сверяется: заголовок (nil – None), параметры, заголовки таблиц, таблицы.
type features struct {
	title             any
	params, subtitles []any
	tables            []*table
}

func refHead(r []*refCell) bool {
	if len(r) == 0 {
		return false
	}
	for _, c := range r {
		if c.st.bg != headerBG || c.text == "Итого" {
			return false
		}
	}
	return true
}

func refFeatures(blocks []block) *features {
	f := &features{}
	for _, b := range blocks {
		rows := make([][]*refCell, len(b.rows))
		var cells []*refCell
		for i, r := range b.rows {
			for _, c := range r {
				if c.text != "" || c.st.bg != "" {
					rows[i] = append(rows[i], c)
				}
			}
			cells = append(cells, rows[i]...)
		}
		if len(cells) == 0 {
			continue
		}
		head := false
		for _, r := range rows {
			if refHead(r) {
				head = true
				break
			}
		}
		if head {
			f.tables = append(f.tables, refTable(rows))
			continue
		}
		for _, c := range cells {
			switch {
			case c.st.bold && c.st.size >= 17:
				f.title = c.text
			case c.st.bold && c.st.size >= 12:
				f.subtitles = append(f.subtitles, c.text)
			case c.text != "" && c.text != "Параметры:" && strings.Contains(c.text, ":") && c.st.bg == "":
				for _, x := range strings.Split(c.text, "\n") {
					if x != "" {
						f.params = append(f.params, x)
					}
				}
			}
		}
	}
	return f
}

func levelOf(bg string) any {
	for i, g := range groupBGs {
		if g == bg {
			return int64(i)
		}
	}
	return "детальные"
}

// refTable – _ref_table: шапка (строки с фоном шапки подряд сверху), уровни строк, «Итого», ресурсы.
func refTable(rows [][]*refCell) *table {
	t := &table{levels: newOset(), indents: newOmap()}
	i := 0
	for i < len(rows) && refHead(rows[i]) {
		var h []any
		for _, c := range rows[i] {
			h = append(h, c.text)
		}
		t.head = append(t.head, h)
		i++
	}
	for _, r := range rows[i:] {
		if len(r) == 0 {
			continue
		}
		if r[0].text == "Итого" {
			t.total = true
			continue
		}
		lvl := levelOf(r[0].st.bg)
		t.levels.add(lvl)
		inds := make([]any, len(r))
		for k, c := range r {
			inds[k] = c.indent()
		}
		t.indents.setdefault(lvl, newOset()).(*oset).add(maxOf(inds, int64(2)))
		for _, c := range r {
			if c.st.align == "right" && c.text != "" {
				t.numbers = append(t.numbers, c.text)
			}
		}
	}
	return t
}

// ---------- модель: лист узла sheet ----------

// styleOf – стиль ячейки листа: styles[c["s"]], если s задан и меньше len(styles), иначе {}.
func styleOf(styles []any, c any) any {
	s := get(c, "s", nil)
	if s == nil || !less(s, int64(len(styles))) {
		return py.NewDict[string, any]()
	}
	return index(styles, item(c, "s"))
}

func byC(cells []any) []any {
	keys := make([]any, len(cells))
	for i, c := range cells {
		keys[i] = item(c, "c")
	}
	ord := make([]int, len(cells))
	for i := range ord {
		ord[i] = i
	}
	slices.SortStableFunc(ord, func(i, j int) int {
		if less(keys[i], keys[j]) {
			return -1
		}
		if less(keys[j], keys[i]) {
			return 1
		}
		return 0
	})
	out := make([]any, len(cells))
	for i, k := range ord {
		out[i] = cells[k]
	}
	return out
}

func modelFeatures(data any) *features {
	styles := orList(get(data, "styles", nil))
	st := func(c any) any { return styleOf(styles, c) }
	byRow := newOmap()
	for _, c := range orList(get(data, "cells", nil)) {
		l := byRow.setdefault(item(c, "r"), &[]any{}).(*[]any)
		*l = append(*l, c)
	}
	rowCells := func(k any) []any { v, _ := byRow.get(k); return *v.(*[]any) }
	f := &features{}
	rows := sorted(byRow.keys)
	headRow := func(cs []any) bool {
		for _, c := range cs {
			if !eq(get(st(c), "bg", nil), headerBG) {
				return false
			}
		}
		for _, c := range cs {
			if eq(item(c, "text"), "Итого") {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(rows); {
		cells := byC(rowCells(rows[i]))
		isHead := false
		for _, c := range cells {
			if eq(get(st(c), "bg", nil), headerBG) && !eq(item(c, "text"), "Итого") {
				isHead = true
				break
			}
		}
		if isHead {
			j := i
			t := &table{levels: newOset(), indents: newOmap()}
			for j < len(rows) && headRow(rowCells(rows[j])) {
				var h []any
				for _, c := range byC(rowCells(rows[j])) {
					h = append(h, item(c, "text"))
				}
				t.head = append(t.head, h)
				j++
			}
			for j < len(rows) {
				border := false
				for _, c := range rowCells(rows[j]) {
					if truthy(get(st(c), "border", nil)) {
						border = true
						break
					}
				}
				if !border {
					break
				}
				r := byC(rowCells(rows[j]))
				j++
				if eq(item(r[0], "text"), "Итого") {
					t.total = true
					break
				}
				bg := get(st(r[0]), "bg", nil)
				var lvl any = "детальные"
				if s, ok := bg.(string); ok {
					lvl = levelOf(s)
				}
				t.levels.add(lvl)
				inds := make([]any, len(r))
				for k, c := range r {
					if ind := get(st(c), "indent", nil); truthy(ind) {
						inds[k] = add(int64(2), get(st(c), "indent", int64(0)))
					} else {
						inds[k] = int64(2)
					}
				}
				t.indents.setdefault(lvl, newOset()).(*oset).add(maxOf(inds, int64(2)))
				for _, c := range r {
					if eq(get(st(c), "align", nil), "right") && truthy(item(c, "text")) {
						t.numbers = append(t.numbers, item(c, "text"))
					}
				}
			}
			f.tables = append(f.tables, t)
			if j > i {
				i = j
			} else {
				i++
			}
			continue
		}
		for _, c := range cells {
			s := st(c)
			switch {
			case truthy(get(s, "bold", nil)) && le(int64(17), get(s, "size", int64(8))):
				f.title = item(c, "text")
			case truthy(get(s, "bold", nil)) && le(int64(12), get(s, "size", int64(8))):
				f.subtitles = append(f.subtitles, item(c, "text"))
			default:
				t := item(c, "text")
				if truthy(t) && !eq(t, "Параметры:") && in(":", t) && !truthy(get(s, "bg", nil)) {
					f.params = append(f.params, t)
				}
			}
		}
		i++
	}
	return f
}

// ---------- сверка ----------

// numSig – _num_sig: формат числа (знаков дробной части, есть группы разрядов).
func numSig(v any) tup {
	t := strOf(v, "split")
	t = py.Strip(strings.ReplaceAll(strings.SplitN(t, "\n", 2)[0], "\u00a0", " "))
	frac := 0
	if i := strings.LastIndex(t, ","); i >= 0 {
		frac = py.Len(t[i+1:])
	}
	return tup{int64(frac), strings.Contains(strings.TrimLeft(t, "-"), " ")}
}

// Compare – compare: результат отчёта (данные узла sheet, JSON) против HTML табличного документа 1С → строки сверки.
// Ошибка – исключение Python (тип – py.TypeOf).
func Compare(htmlPath string, data any) (out []Row, err error) {
	if e := py.Catch(func() { out = compare(htmlPath, data) }); e != nil {
		return nil, e
	}
	return out, nil
}

func compare(htmlPath string, data any) []Row {
	ref, our := refFeatures(reference(htmlPath)), modelFeatures(data)
	out := []Row{{"заголовок", "1С «" + str(ref.title) + "» | у нас «" + str(our.title) + "»", eq(ref.title, our.title)}}
	for _, p := range ref.params {
		out = append(out, Row{"параметры", p.(string), contains(our.params, p)})
	}
	for _, p := range our.params {
		if !contains(ref.params, p) {
			out = append(out, Row{"параметры", "лишняя строка: " + str(p), false})
		}
	}
	for _, s := range ref.subtitles {
		out = append(out, Row{"заголовок таблицы", s.(string), contains(our.subtitles, s)})
	}
	for k := 0; k < len(ref.tables) && k < len(our.tables); k++ {
		rt, ot := ref.tables[k], our.tables[k]
		ti := strconv.Itoa(k + 1)
		for hi := 0; hi < max(len(rt.head), len(ot.head)); hi++ {
			var a, b []any
			if hi < len(rt.head) {
				for _, t := range rt.head[hi] {
					if truthy(t) {
						a = append(a, t)
					}
				}
			}
			if hi < len(ot.head) {
				for _, t := range ot.head[hi] {
					if truthy(t) {
						b = append(b, t)
					}
				}
			}
			var miss []any
			for _, t := range a {
				if reValue.Match(t.(string)) == nil && !contains(miss, t) && !contains(b, t) {
					miss = append(miss, t)
				}
			}
			as := make([]string, len(a))
			for i, t := range a {
				as[i] = t.(string)
			}
			text := "1С " + strconv.Itoa(len(a)) + ": " + slice(strings.Join(as, " | "), 160)
			if len(miss) > 0 {
				ms := make([]string, len(miss))
				for i, t := range miss {
					ms[i] = t.(string)
				}
				text += "  \u2014 нет у нас: " + slice(strings.Join(ms, ", "), 120)
			}
			out = append(out, Row{"таблица " + ti + ": шапка " + strconv.Itoa(hi+1), text,
				len(miss) == 0 && len(rt.head) == len(ot.head)})
		}
		out = append(out, Row{"таблица " + ti + ": уровни строк", "1С " + levelsText(rt.levels) + " | у нас " +
			levelsText(ot.levels), eq(rt.levels, ot.levels)})
		ri, oi := sortedSets(rt.indents), sortedSets(ot.indents)
		good := true
		for i, k := range ri.keys {
			v := ri.vals[i].([]any)
			w, ok := oi.get(k)
			if !ok {
				w = []any{int64(0)}
			}
			mv, mw := maxOf(v, nil), maxOf(w.([]any), nil)
			if !eq(mv, mw) && !le(abs(sub(mv, mw)), int64(1)) {
				good = false
				break
			}
		}
		out = append(out, Row{"таблица " + ti + ": отступы", "1С " + repr(ri) + " | у нас " + repr(oi), good})
		out = append(out, Row{"таблица " + ti + ": «Итого»", "1С " + yesNo(rt.total) + " | у нас " + yesNo(ot.total),
			rt.total == ot.total})
		rs, os := sigs(rt.numbers), sigs(ot.numbers)
		inter := false
		for _, x := range rs.items {
			if os.has(x) {
				inter = true
			}
		}
		out = append(out, Row{"таблица " + ti + ": формат чисел", "1С " + repr(sorted(rs.items)) + " | у нас " +
			repr(sorted(os.items)), len(rs.items) == 0 || inter})
	}
	if len(ref.tables) != len(our.tables) {
		out = append(out, Row{"таблицы", "1С " + strconv.Itoa(len(ref.tables)) + " | у нас " +
			strconv.Itoa(len(our.tables)), false})
	}
	return out
}

func yesNo(b bool) string {
	if b {
		return "есть"
	}
	return "нет"
}

// levelsText – sorted(map(str, levels)) в repr.
func levelsText(s *oset) string {
	xs := make([]any, len(s.items))
	for i, x := range s.items {
		xs[i] = str(x)
	}
	return repr(sorted(xs))
}

// sortedSets – {k: sorted(v) for k, v in indents.items()}.
func sortedSets(m *omap) *omap {
	out := newOmap()
	for i, k := range m.keys {
		out.set(k, sorted(m.vals[i].(*oset).items))
	}
	return out
}

// sigs – {_num_sig(t) for t in numbers[:40] if re.search(r"\d", t)}.
func sigs(nums []any) *oset {
	s := newOset()
	for i, t := range nums {
		if i >= 40 {
			break
		}
		ts, ok := t.(string)
		if !ok {
			py.Throw("TypeError", "expected string or bytes-like object, got '"+typeName(t)+"'")
		}
		if reDigit.Search(ts) != nil {
			s.add(numSig(t))
		}
	}
	return s
}

// Summary – summary: строки сверки → [(вид, совпало, всего)] в порядке первого появления (вид – до «:»).
func Summary(res []Row) [][3]any {
	var out [][3]any
	at := map[string]int{}
	for _, r := range res {
		k := strings.SplitN(r.Kind, ":", 2)[0]
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, [3]any{k, 0, 0})
		}
		if r.Good {
			out[i][1] = out[i][1].(int) + 1
		}
		out[i][2] = out[i][2].(int) + 1
	}
	return out
}
