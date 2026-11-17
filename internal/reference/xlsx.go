// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/sheetcmp.py (xlsx_layout: чтение XLSX), openpyxl 3.1.5 (load_workbook: первый лист – ячейки,
// стили, объединения, размеры строк и колонок, разделители страниц)
package reference

// Из XLSX берётся то же, что берёт openpyxl для xlsx_layout: первый лист книги, его ячейки со значениями и стилями
// (шрифт, заливка, рамка, выравнивание), объединения (рамки объединения – как их раскладывает openpyxl: правая и
// нижняя от нижней правой ячейки – в верхнюю левую, края – в ячейки края), ширины колонок, высоты и уровни строк,
// разделители страниц. Формулы общего вида (shared, Translator) не перенесены: 1С их в XLSX не пишет.

import (
	"math"
	"math/big"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	nsMain   = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
	nsRel    = "{http://schemas.openxmlformats.org/officeDocument/2006/relationships}"
	ctXLSX   = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"
	ctXLSM   = "application/vnd.ms-excel.sheet.macroEnabled.main+xml"
	ctXLTX   = "application/vnd.openxmlformats-officedocument.spreadsheetml.template.main+xml"
	ctXLTM   = "application/vnd.ms-excel.template.macroEnabled.main+xml"
	ctShared = "application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"
)

// xSide – Side: style "" – None. Нет стороны у рамки – nil.
type xSide struct{ style string }

// xBorder – Border: стороны (nil – None).
type xBorder struct{ left, right, top, bottom *xSide }

func (b *xBorder) side(name string) *xSide {
	switch name {
	case "left":
		return b.left
	case "right":
		return b.right
	case "top":
		return b.top
	}
	return b.bottom
}

// plus – Border.__add__: сторона есть у обеих – стиль первой или второй (Side + Side), иначе – какая есть.
func (b *xBorder) plus(o *xBorder) *xBorder {
	pick := func(a, c *xSide) *xSide {
		if a != nil && c != nil {
			if a.style != "" {
				return a
			}
			return &xSide{c.style}
		}
		if a != nil {
			return a
		}
		return c
	}
	return &xBorder{pick(b.left, o.left), pick(b.right, o.right), pick(b.top, o.top), pick(b.bottom, o.bottom)}
}

// xColor – Color: type (rgb | indexed | theme | auto), rgb.
type xColor struct{ typ, rgb string }

// xFont – Font: name "" – None, sz nil – None, u "" – None.
type xFont struct {
	name  string
	sz    *float64
	b, i  bool
	u     string
	color *xColor
}

// xFill – Fill: patternType (у градиента – его type), fgColor.
type xFill struct {
	fillType string
	fg       *xColor
}

// xXf – StyleArray ячейки: номера шрифта, заливки, рамки, формата числа, выравнивание (horizontal, "" – None).
type xXf struct {
	font, fill, border, numFmt int
	horiz                      string
}

// xCell – ячейка листа: стиль, рамка после правок объединения (nil – по стилю), значение.
type xCell struct {
	xf     xXf
	border *xBorder
	value  any
}

// xSheet – прочитанный лист: что из него нужно xlsx_layout.
type xSheet struct {
	fonts   []*xFont
	fills   []*xFill
	borders []*xBorder
	cells   map[[2]int]*xCell
	cols    map[string]*py.Dict[string, string] // буква колонки → атрибуты <col>
	rowDims map[int]*py.Dict[string, string]    // строка → атрибуты <row> (только с данными, кроме r и spans)
	merges  [][4]int                            // min_row, min_col, max_row, max_col
	breaks  []int                               // id разделителей строк
}

func kidsNS(el *etree.Element, tag string) []*etree.Element {
	var out []*etree.Element
	for _, c := range el.Children {
		if c.Tag == nsMain+tag {
			out = append(out, c)
		}
	}
	return out
}

func kidNS(el *etree.Element, tag string) *etree.Element {
	for _, c := range el.Children {
		if c.Tag == nsMain+tag {
			return c
		}
	}
	return nil
}

func parseXML(b []byte) *etree.Element {
	el, err := etree.FromString(b)
	if err != nil {
		panic(err)
	}
	return el
}

// columnLetter – get_column_letter.
func columnLetter(n int) string {
	if n < 1 || n > 18278 {
		py.Throw("ValueError", "Invalid column index "+strconv.Itoa(n))
	}
	s := ""
	for n > 0 {
		n--
		s = string(rune('A'+n%26)) + s
		n /= 26
	}
	return s
}

// columnIndex – column_index_from_string.
func columnIndex(s string) int {
	n := 0
	for _, c := range strings.ToUpper(s) {
		n = n*26 + int(c-'A') + 1
	}
	if n < 1 || n > 18278 {
		py.Throw("ValueError", s+" is not a valid column name")
	}
	return n
}

var (
	reCoord     = pyre.MustCompile(`^[$]?([A-Za-z]{1,3})[$]?(\d+)$`, 0)
	reRange     = pyre.MustCompile(`^[$]?(?:([A-Za-z]{1,3})?[$]?(\d+)?)(?::[$]?(?:([A-Za-z]{1,3})?[$]?(\d+)?))?$`, 0)
	reStrip     = pyre.MustCompile(`".*?"|\[(?!hh?\]|mm?\]|ss?\])[^\]]*\]`, 0)
	reDateC     = pyre.MustCompile(`(?<![_\\])[dmhysDMHYS]`, 0)
	reTimedelta = pyre.MustCompile(`\[hh?\](:mm(:ss(\.0*)?)?)?|\[mm?\](:ss(\.0*)?)?|\[ss?\](\.0*)?`, pyre.I)
	reISO       = pyre.MustCompile(`
(?P<date>(?P<year>\d{4})-(?P<month>\d{2})-(?P<day>\d{2}))?T?
(?P<time>(?P<hour>\d{2}):(?P<minute>\d{2})(:(?P<second>\d{2})(?P<microsecond>\.\d{1,3})?)?)?Z?`, pyre.X)
	reDur = pyre.MustCompile(`PT((?P<hours>\d+)H)?((?P<minutes>\d+)M)?((?P<seconds>\d+(\.\d{1,3})?)S)?`, 0)
	reRGB = pyre.MustCompile(`^([A-Fa-f0-9]{8}|[A-Fa-f0-9]{6})$`, 0)
)

// coordinate – coordinate_to_tuple: «B12» → (12, 2).
func coordinate(s string) (int, int) {
	m := reCoord.Match(s)
	if m == nil {
		py.Throw("ValueError", "Invalid cell coordinates ("+s+")")
	}
	row := mustInt(py.IntFromStr(m.Group(2)))
	if row == 0 {
		py.Throw("ValueError", "There is no row 0 ("+s+")")
	}
	return row, columnIndex(m.Group(1))
}

// boundaries – range_boundaries: (min_col, min_row, max_col, max_row).
func boundaries(s string) (int, int, int, int) {
	m := reRange.Match(s)
	if m == nil || (m.Group(1) == "" && m.Group(2) == "") {
		py.Throw("ValueError", s+" is not a valid coordinate or range")
	}
	minC, minR, maxC, maxR := 0, 0, 0, 0
	if m.Group(1) != "" {
		minC = columnIndex(m.Group(1))
	}
	if m.Group(2) != "" {
		minR = mustInt(py.IntFromStr(m.Group(2)))
	}
	_, hasMax := m.GroupOK(3)
	_, hasMaxR := m.GroupOK(4)
	switch {
	case hasMax || hasMaxR:
		if m.Group(3) != "" {
			maxC = columnIndex(m.Group(3))
		}
		if m.Group(4) != "" {
			maxR = mustInt(py.IntFromStr(m.Group(4)))
		}
	default:
		maxC, maxR = minC, minR
	}
	return minC, minR, maxC, maxR
}

// isDateFormat – is_date_format.
func isDateFormat(f string, ok bool) bool {
	if !ok {
		return false
	}
	f = strings.SplitN(f, ";", 2)[0]
	return reDateC.Search(reStrip.Sub("", f, 0)) != nil
}

func isTimedeltaFormat(f string, ok bool) bool {
	if !ok {
		return false
	}
	return reTimedelta.Search(strings.SplitN(f, ";", 2)[0]) != nil
}

var builtinFormats = map[int]string{0: "General", 1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00",
	5: `"$"#,##0_);("$"#,##0)`, 6: `"$"#,##0_);[Red]("$"#,##0)`, 7: `"$"#,##0.00_);("$"#,##0.00)`,
	8: `"$"#,##0.00_);[Red]("$"#,##0.00)`, 9: "0%", 10: "0.00%", 11: "0.00E+00", 12: "# ?/?", 13: "# ??/??",
	14: "mm-dd-yy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy", 18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm",
	21: "h:mm:ss", 22: "m/d/yy h:mm", 37: "#,##0_);(#,##0)", 38: "#,##0_);[Red](#,##0)", 39: "#,##0.00_);(#,##0.00)",
	40: "#,##0.00_);[Red](#,##0.00)", 41: `_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`,
	42: `_("$"* #,##0_);_("$"* \(#,##0\);_("$"* "-"_);_(@_)`,
	43: `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`,
	44: `_("$"* #,##0.00_)_("$"* \(#,##0.00\)_("$"* "-"??_)_(@_)`, 45: "mm:ss", 46: "[h]:mm:ss", 47: "mmss.0",
	48: "##0.0E+0", 49: "@"}

// pyBool – Bool дескриптора openpyxl из строки атрибута: «false», «f», «0» – ложь, пустая – ложь, иначе – истина.
func pyBool(s string) bool { return s != "" && s != "false" && s != "f" && s != "0" }

func attr(el *etree.Element, name string) (string, bool) { return el.Get(name) }

// color – Color.from_tree.
func color(el *etree.Element) *xColor {
	if el == nil {
		return nil
	}
	known := map[string]bool{"rgb": true, "indexed": true, "auto": true, "theme": true, "tint": true, "type": true,
		"index": true}
	for _, a := range el.Attrib {
		if !strings.HasPrefix(a.Name, "{") && !known[a.Name] {
			py.Throw("TypeError", "Color.__init__() got an unexpected keyword argument "+py.ReprStr(a.Name))
		}
	}
	if v, ok := attr(el, "tint"); ok {
		t := py.ParseFloat(v)
		if t < -1 || t > 1 {
			py.Throw("ValueError", "Min value is -1")
		}
	}
	if v, ok := attr(el, "indexed"); ok {
		py.IntFromStr(v)
		return &xColor{typ: "indexed"}
	}
	if v, ok := attr(el, "index"); ok {
		py.IntFromStr(v)
		return &xColor{typ: "indexed"}
	}
	if v, ok := attr(el, "theme"); ok {
		py.IntFromStr(v)
		return &xColor{typ: "theme"}
	}
	if _, ok := attr(el, "auto"); ok {
		return &xColor{typ: "auto"}
	}
	rgb := "00000000"
	if v, ok := attr(el, "rgb"); ok {
		if reRGB.Match(v) == nil {
			py.Throw("ValueError", "Colors must be aRGB hex values")
		}
		if len(v) == 6 {
			v = "00" + v
		}
		rgb = v
	}
	return &xColor{typ: "rgb", rgb: rgb}
}

// xcolor – _xcolor: цвет openpyxl → "#rrggbb" или None (авто, тема, индексный, чёрный без альфы «00000000»).
func xcolor(c *xColor) any {
	if c == nil || c.typ != "rgb" || c.rgb == "00000000" {
		return nil
	}
	return "#" + py.Lower(c.rgb[len(c.rgb)-6:])
}

var sideStyles = map[string]bool{"dashDot": true, "dashDotDot": true, "dashed": true, "dotted": true, "double": true,
	"hair": true, "medium": true, "mediumDashDot": true, "mediumDashDotDot": true, "mediumDashed": true,
	"slantDashDot": true, "thick": true, "thin": true}

func noneSet(v string, ok bool, allowed map[string]bool) string {
	if !ok || v == "none" {
		return ""
	}
	if !allowed[v] {
		py.Throw("ValueError", "Value must be one of "+v)
	}
	return v
}

func border(el *etree.Element) *xBorder {
	b := &xBorder{}
	for _, c := range el.Children {
		l, _ := etree.Local(c.Tag)
		st, ok := attr(c, "style")
		s := &xSide{noneSet(st, ok, sideStyles)}
		switch l {
		case "left":
			b.left = s
		case "right":
			b.right = s
		case "top":
			b.top = s
		case "bottom":
			b.bottom = s
		}
	}
	return b
}

var underlines = map[string]bool{"single": true, "double": true, "singleAccounting": true, "doubleAccounting": true}

func font(el *etree.Element) *xFont {
	f := &xFont{}
	for _, c := range el.Children {
		l, _ := etree.Local(c.Tag)
		v, ok := attr(c, "val")
		switch l {
		case "name":
			if ok {
				f.name = v
			}
		case "sz":
			if ok {
				x := py.ParseFloat(v)
				f.sz = &x
			}
		case "b":
			f.b = !ok || pyBool(v)
		case "i":
			f.i = !ok || pyBool(v)
		case "u":
			if !ok {
				v, ok = "single", true
			}
			f.u = noneSet(v, ok, underlines)
		case "color":
			f.color = color(c)
		}
	}
	return f
}

var horizontals = map[string]bool{"general": true, "left": true, "center": true, "right": true, "fill": true,
	"justify": true, "centerContinuous": true, "distributed": true}

func fill(el *etree.Element) *xFill {
	if len(el.Children) == 0 {
		return nil
	}
	c := el.Children[0]
	if strings.Contains(c.Tag, "patternFill") {
		f := &xFill{fg: &xColor{typ: "rgb", rgb: "00000000"}}
		pt, ok := attr(c, "patternType")
		if ok && pt != "none" {
			f.fillType = pt
		}
		for _, k := range c.Children {
			if l, _ := etree.Local(k.Tag); l == "fgColor" {
				f.fg = color(k)
			}
		}
		return f
	}
	t, ok := attr(c, "type")
	if !ok {
		t = "linear"
	}
	return &xFill{fillType: t}
}

// workbook – стили книги (apply_stylesheet) и эпоха дат.
type workbook struct {
	fonts             []*xFont
	fills             []*xFill
	borders           []*xBorder
	styles            []xXf
	dates, timedeltas map[int]bool
	epoch1904         bool
	shared            []string
	names             map[string]bool
	archive           *source.ZipArchive
}

func defaultWorkbook() *workbook {
	sz := 11.0
	return &workbook{fonts: []*xFont{{name: "Calibri", sz: &sz, color: &xColor{typ: "theme"}}},
		fills:   []*xFill{{fg: &xColor{typ: "rgb", rgb: "00000000"}}, {fillType: "gray125", fg: &xColor{typ: "rgb", rgb: "00000000"}}},
		borders: []*xBorder{{&xSide{}, &xSide{}, &xSide{}, &xSide{}}}, styles: []xXf{{}},
		dates: map[int]bool{}, timedeltas: map[int]bool{}}
}

func (w *workbook) stylesheet() {
	b, err := w.archive.Read("xl/styles.xml")
	if err != nil {
		return
	}
	root := parseXML(b)
	var fonts []*xFont
	var fills []*xFill
	var borders []*xBorder
	custom := map[int]string{}
	var xfs []*etree.Element
	for _, c := range root.Children {
		l, _ := etree.Local(c.Tag)
		switch l {
		case "numFmts":
			for _, n := range c.Children {
				id, _ := attr(n, "numFmtId")
				code, _ := attr(n, "formatCode")
				custom[mustInt(py.IntFromStr(id))] = code
			}
		case "fonts":
			fonts = nil
			for _, n := range c.Children {
				fonts = append(fonts, font(n))
			}
		case "fills":
			fills = nil
			for _, n := range c.Children {
				fills = append(fills, fill(n))
			}
		case "borders":
			borders = nil
			for _, n := range c.Children {
				borders = append(borders, border(n))
			}
		case "cellXfs":
			xfs = nil
			for _, n := range c.Children {
				if l2, _ := etree.Local(n.Tag); l2 == "xf" {
					xfs = append(xfs, n)
				}
			}
		}
	}
	if len(xfs) == 0 {
		return
	}
	reverse := map[string]int{}
	for k, v := range builtinFormats {
		reverse[v] = k
	}
	var styles []xXf
	dates, tds := map[int]bool{}, map[int]bool{}
	var extra []string
	for idx, x := range xfs {
		num := func(name string) int {
			if v, ok := attr(x, name); ok {
				return mustInt(py.IntFromStr(v))
			}
			return 0
		}
		s := xXf{font: num("fontId"), fill: num("fillId"), border: num("borderId"), numFmt: num("numFmtId")}
		if al := kidNS(x, "alignment"); al != nil {
			h, ok := attr(al, "horizontal")
			s.horiz = noneSet(h, ok, horizontals)
		}
		var f string
		fok := true
		if code, ok := custom[s.numFmt]; ok {
			f = code
			if id, ok := reverse[code]; ok {
				s.numFmt = id
			} else {
				at := -1
				for i, e := range extra {
					if e == code {
						at = i
					}
				}
				if at < 0 {
					at = len(extra)
					extra = append(extra, code)
				}
				s.numFmt = at + 164
			}
		} else {
			f, fok = builtinFormats[s.numFmt]
		}
		if isDateFormat(f, fok) {
			dates[idx] = true
		}
		if isTimedeltaFormat(f, fok) {
			tds[idx] = true
		}
		styles = append(styles, s)
	}
	w.fonts, w.fills, w.borders, w.styles, w.dates, w.timedeltas = fonts, fills, borders, styles, dates, tds
}

// text – Text.from_tree(node).content: <t> и <t> каждого <r> подряд (фонетика – нет).
func text(el *etree.Element) string {
	plain, ok := "", false
	var runs []string
	for _, c := range el.Children {
		l, _ := etree.Local(c.Tag)
		switch l {
		case "t":
			plain, ok = c.Text, c.Text != ""
		case "r":
			for _, t := range c.Children {
				if l2, _ := etree.Local(t.Tag); l2 == "t" && t.Text != "" {
					runs = append(runs, t.Text)
				}
			}
		}
	}
	if ok {
		return plain + strings.Join(runs, "")
	}
	return strings.Join(runs, "")
}

// loadSheet – load_workbook(path).worksheets[0] в объёме xlsx_layout.
func loadSheet(p string) (*workbook, *xSheet) {
	switch strings.ToLower(path.Ext(p)) {
	case ".xlsx", ".xlsm", ".xltx", ".xltm":
	default:
		py.Throw("InvalidFileException", "openpyxl does not support "+path.Ext(p)+" file format")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		py.Throw(osErrType(err), err.Error())
	}
	z, err := source.OpenZip(data)
	if err != nil {
		panic(err)
	}
	w := defaultWorkbook()
	w.archive = z
	w.names = map[string]bool{}
	for _, n := range z.Names() {
		w.names[n] = true
	}
	read := func(name string) []byte {
		b, err := z.Read(name)
		if err != nil {
			panic(err)
		}
		return b
	}
	manifest := parseXML(read("[Content_Types].xml"))
	override := func(ct string) string {
		for _, o := range manifest.Children {
			if l, _ := etree.Local(o.Tag); l == "Override" {
				if v, _ := attr(o, "ContentType"); v == ct {
					pn, _ := attr(o, "PartName")
					return pn
				}
			}
		}
		return ""
	}
	if pn := override(ctShared); pn != "" {
		root := parseXML(read(pn[1:]))
		var walk func(el *etree.Element)
		walk = func(el *etree.Element) {
			for _, c := range el.Children {
				walk(c)
			}
			if el.Tag == nsMain+"si" {
				w.shared = append(w.shared, strings.ReplaceAll(text(el), "x005F_", ""))
			}
		}
		walk(root)
	}
	wbPart := ""
	for _, ct := range []string{ctXLTM, ctXLTX, ctXLSM, ctXLSX} {
		if pn := override(ct); pn != "" {
			wbPart = pn[1:]
			break
		}
	}
	if wbPart == "" {
		for _, d := range manifest.Children {
			if l, _ := etree.Local(d.Tag); l == "Default" {
				if v, _ := attr(d, "ContentType"); v == ctXLSX || v == ctXLSM || v == ctXLTX || v == ctXLTM {
					wbPart = "xl/workbook.xml"
				}
			}
		}
		if wbPart == "" {
			py.Throw("OSError", "File contains no valid workbook part")
		}
	}
	wb := parseXML(read(wbPart))
	if pr := kidNS(wb, "workbookPr"); pr != nil {
		if v, ok := attr(pr, "date1904"); ok {
			w.epoch1904 = pyBool(v)
		}
	}
	relsPath := path.Join(path.Dir(wbPart), "_rels", path.Base(wbPart)+".rels")
	rels := map[string][2]string{}
	if w.names[relsPath] {
		root := parseXML(read(relsPath))
		parent := path.Dir(path.Dir(relsPath))
		for _, r := range root.Children {
			id, _ := attr(r, "Id")
			t, _ := attr(r, "Target")
			typ, _ := attr(r, "Type")
			if mode, _ := attr(r, "TargetMode"); mode != "External" {
				if strings.HasPrefix(t, "/") {
					t = t[1:]
				} else {
					t = path.Clean(path.Join(parent, t))
				}
			}
			rels[id] = [2]string{t, typ}
		}
	}
	w.stylesheet()
	var sheetEl *etree.Element
	if s := kidNS(wb, "sheets"); s != nil {
		for _, sh := range kidsNS(s, "sheet") {
			id, _ := attr(sh, nsRel+"id")
			rel, ok := rels[id]
			if !ok {
				py.Throw("KeyError", py.ReprStr(id))
			}
			if !w.names[rel[0]] || strings.Contains(rel[1], "chartsheet") {
				continue
			}
			sheetEl = parseXML(read(rel[0]))
			break
		}
	}
	if sheetEl == nil {
		py.Throw("IndexError", "list index out of range")
	}
	return w, w.sheet(sheetEl)
}

// sheet – WorksheetReader.bind_all в объёме xlsx_layout.
func (w *workbook) sheet(root *etree.Element) *xSheet {
	ws := &xSheet{fonts: w.fonts, fills: w.fills, borders: w.borders, cells: map[[2]int]*xCell{},
		cols: map[string]*py.Dict[string, string]{}, rowDims: map[int]*py.Dict[string, string]{}}
	rowCounter, colCounter := 0, 0
	var mergeEl, hyperEl *etree.Element
	var walk func(el *etree.Element)
	walk = func(el *etree.Element) {
		if el.Tag == nsMain+"row" {
			w.row(ws, el, &rowCounter, &colCounter)
			return
		}
		for _, c := range el.Children {
			walk(c)
		}
		switch el.Tag {
		case nsMain + "col":
			a := py.NewDict[string, string]()
			for _, x := range el.Attrib {
				a.Set(x.Name, x.Value)
			}
			mn, _ := attr(el, "min")
			ws.cols[columnLetter(mustInt(py.IntFromStr(mn)))] = a
		case nsMain + "rowBreaks":
			ws.breaks = nil
			for _, b := range kidsNS(el, "brk") {
				id := 0
				if v, ok := attr(b, "id"); ok {
					id = mustInt(py.IntFromStr(v))
				}
				ws.breaks = append(ws.breaks, id)
			}
		case nsMain + "customSheetViews":
			ws.breaks = nil
		case nsMain + "mergeCells":
			mergeEl = el
		case nsMain + "hyperlinks":
			hyperEl = el
		}
	}
	walk(root)
	if mergeEl != nil {
		for _, m := range kidsNS(mergeEl, "mergeCell") {
			ref, _ := attr(m, "ref")
			c0, r0, c1, r1 := boundaries(ref)
			ws.merge(w, r0, c0, r1, c1)
			ws.merges = append(ws.merges, [4]int{r0, c0, r1, c1})
		}
	}
	if hyperEl != nil {
		for _, h := range kidsNS(hyperEl, "hyperlink") {
			ref, _ := attr(h, "ref")
			if strings.Contains(ref, ":") {
				c0, r0, c1, r1 := boundaries(ref)
				for r := r0; r <= r1; r++ {
					for c := c0; c <= c1; c++ {
						ws.cell(r, c)
					}
				}
			} else {
				ws.cell(coordinate(ref))
			}
		}
	}
	for _, a := range ws.cols {
		if s, ok := a.Get("style"); ok {
			w.style(mustInt(py.IntFromStr(s)))
		}
	}
	return ws
}

func (w *workbook) style(i int) xXf {
	if i < 0 || i >= len(w.styles) {
		py.Throw("IndexError", "list index out of range")
	}
	return w.styles[i]
}

// row – parse_row и parse_cell: ячейки строки со значениями.
func (w *workbook) row(ws *xSheet, el *etree.Element, rowCounter, colCounter *int) {
	if v, ok := attr(el, "r"); ok {
		f := py.ParseFloat(v)
		if strings.ContainsAny(v, ".eE") {
			if f != math.Trunc(f) {
				py.Throw("ValueError", v+" is not a valid row number")
			}
			*rowCounter = int(f)
		} else {
			*rowCounter = mustInt(py.IntFromStr(v))
		}
	} else {
		*rowCounter++
	}
	*colCounter = 0
	extra := false
	a := py.NewDict[string, string]()
	for _, x := range el.Attrib {
		a.Set(x.Name, x.Value)
		if !strings.HasPrefix(x.Name, "{") && x.Name != "r" && x.Name != "spans" {
			extra = true
		}
	}
	if extra {
		ws.rowDims[*rowCounter] = a
	}
	for _, c := range el.Children {
		w.cellOf(ws, c, *rowCounter, colCounter)
	}
}

func (w *workbook) cellOf(ws *xSheet, el *etree.Element, rowCounter int, colCounter *int) {
	dataType, ok := attr(el, "t")
	if !ok {
		dataType = "n"
	}
	styleID := 0
	if s, ok := attr(el, "s"); ok && s != "" {
		styleID = mustInt(py.IntFromStr(s))
	}
	var value any
	if dataType != "inlineStr" {
		if v := kidNS(el, "v"); v != nil && v.Text != "" {
			value = v.Text
		}
	}
	row, col := 0, 0
	if coord, ok := attr(el, "r"); ok && coord != "" {
		row, col = coordinate(coord)
		*colCounter = col
	} else {
		*colCounter++
		row, col = rowCounter, *colCounter
	}
	if f := kidNS(el, "f"); f != nil {
		value = "=" + f.Text
	} else if value != nil {
		s := value.(string)
		switch dataType {
		case "n":
			if strings.ContainsAny(s, ".Ee") {
				value = py.ParseFloat(s)
			} else {
				value = py.IntFromStr(s)
			}
			if w.dates[styleID] {
				value = fromExcel(value, w.epoch1904, w.timedeltas[styleID])
			}
		case "s":
			i := mustInt(py.IntFromStr(s))
			if i < 0 {
				i += len(w.shared)
			}
			if i < 0 || i >= len(w.shared) {
				py.Throw("IndexError", "list index out of range")
			}
			value = w.shared[i]
		case "b":
			n := py.IntFromStr(s)
			value = !py.IsZero(n)
		case "d":
			value = fromISO(s)
		}
	} else if dataType == "inlineStr" {
		if is := kidNS(el, "is"); is != nil {
			value = text(is)
		}
	}
	ws.cells[[2]int{row, col}] = &xCell{xf: w.style(styleID), value: value}
}

// cell – ws.cell(r, c): ячейка, при нужде – новая (стиль по умолчанию: всё – с номером 0).
func (ws *xSheet) cell(r, c int) *xCell {
	if r < 1 || r > 1048576 {
		py.Throw("ValueError", "Row numbers must be between 1 and 1048576. Row number supplied was "+strconv.Itoa(r))
	}
	x, ok := ws.cells[[2]int{r, c}]
	if !ok {
		x = &xCell{}
		ws.cells[[2]int{r, c}] = x
	}
	return x
}

func (ws *xSheet) borderOf(c *xCell) *xBorder {
	if c.border != nil {
		return c.border
	}
	if c.xf.border < 0 || c.xf.border >= len(ws.borders) {
		py.Throw("IndexError", "list index out of range")
	}
	return ws.borders[c.xf.border]
}

// merge – MergedCellRange(ws, ref) и ws._clean_merge_range: правая и нижняя рамка нижней правой ячейки – верхней
// левой; остальные ячейки – новые (MergedCell, стиль по умолчанию); края получают свою сторону рамки верхней левой.
func (ws *xSheet) merge(w *workbook, r0, c0, r1, c1 int) {
	start := ws.cell(r0, c0)
	if end, ok := ws.cells[[2]int{r1, c1}]; ok {
		eb := ws.borderOf(end)
		start.border = ws.borderOf(start).plus(&xBorder{right: eb.right, bottom: eb.bottom})
	}
	first := true
	for r := r0; r <= r1; r++ {
		for c := c0; c <= c1; c++ {
			if first {
				first = false
				continue
			}
			ws.cells[[2]int{r, c}] = &xCell{}
		}
	}
	edges := map[string][][2]int{}
	for c := c0; c <= c1; c++ {
		edges["top"] = append(edges["top"], [2]int{r0, c})
		edges["bottom"] = append(edges["bottom"], [2]int{r1, c})
	}
	for r := r0; r <= r1; r++ {
		edges["left"] = append(edges["left"], [2]int{r, c0})
		edges["right"] = append(edges["right"], [2]int{r, c1})
	}
	for _, name := range []string{"top", "left", "right", "bottom"} {
		side := ws.borderOf(start).side(name)
		if side != nil && side.style == "" {
			continue
		}
		add := &xBorder{}
		switch name {
		case "top":
			add.top = side
		case "left":
			add.left = side
		case "right":
			add.right = side
		case "bottom":
			add.bottom = side
		}
		for _, k := range edges[name] {
			x := ws.cell(k[0], k[1])
			x.border = ws.borderOf(x).plus(add)
		}
	}
}

func (ws *xSheet) maxRow() int {
	m := 1
	first := true
	for k := range ws.cells {
		if first || k[0] > m {
			m, first = k[0], false
		}
	}
	return m
}

func (ws *xSheet) maxCol() int {
	m := 1
	first := true
	for k := range ws.cells {
		if first || k[1] > m {
			m, first = k[1], false
		}
	}
	return m
}

// ---------- даты Excel (openpyxl.utils.datetime) ----------

// pyDate – datetime.date | datetime.time | datetime.datetime | datetime.timedelta: str() – как в Python.
type pyDate struct {
	kind                   string // date | time | datetime | timedelta
	y, mo, d, h, mi, s, us int
	days, secs, micros     int64 // timedelta
}

func (p *pyDate) String() string {
	frac := func(us int) string {
		if us == 0 {
			return ""
		}
		return "." + pad(us, 6)
	}
	switch p.kind {
	case "date":
		return pad(p.y, 4) + "-" + pad(p.mo, 2) + "-" + pad(p.d, 2)
	case "time":
		return pad(p.h, 2) + ":" + pad(p.mi, 2) + ":" + pad(p.s, 2) + frac(p.us)
	case "datetime":
		return pad(p.y, 4) + "-" + pad(p.mo, 2) + "-" + pad(p.d, 2) + " " + pad(p.h, 2) + ":" + pad(p.mi, 2) + ":" +
			pad(p.s, 2) + frac(p.us)
	}
	mm, ss := p.secs/60, p.secs%60
	hh, mm := mm/60, mm%60
	s := strconv.FormatInt(hh, 10) + ":" + pad(int(mm), 2) + ":" + pad(int(ss), 2) + frac(int(p.micros))
	if p.days != 0 {
		unit := " day, "
		if p.days != 1 && p.days != -1 {
			unit = " days, "
		}
		s = strconv.FormatInt(p.days, 10) + unit + s
	}
	return s
}

func pad(n, w int) string {
	s := strconv.Itoa(n)
	for len(s) < w {
		s = "0" + s
	}
	return s
}

// civil – дни от 0001-01-01 (ordinal - 1) → год, месяц, день.
func civil(n int64) (int, int, int) {
	// алгоритм datetime._ord2ymd
	n400, n := n/146097, n%146097
	year := n400*400 + 1
	n100, n := n/36524, n%36524
	n4, n := n/1461, n%1461
	n1, n := n/365, n%365
	year += n100*100 + n4*4 + n1
	if n1 == 4 || n100 == 4 {
		return int(year - 1), 12, 31
	}
	leap := n1 == 3 && (n4 != 24 || n100 == 3)
	dim := []int64{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if leap {
		dim[1] = 29
	}
	m := 0
	for n >= dim[m] {
		n -= dim[m]
		m++
	}
	return int(year), m + 1, int(n) + 1
}

// ordinal – дни от 0001-01-01 до даты.
func ordinal(y, m, d int) int64 {
	yy := int64(y - 1)
	days := yy*365 + yy/4 - yy/100 + yy/400
	dim := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		dim[1] = 29
	}
	for i := 0; i < m-1; i++ {
		days += int64(dim[i])
	}
	return days + int64(d-1)
}

// tdMicros – timedelta(days=x) в микросекундах (C accum: целая часть точно, дробная – с округлением к чётному).
func tdMicros(x any, factor int64) *big.Int {
	switch v := x.(type) {
	case int64:
		return new(big.Int).Mul(big.NewInt(v), big.NewInt(factor))
	case *big.Int:
		return new(big.Int).Mul(v, big.NewInt(factor))
	}
	f := x.(float64)
	if math.IsInf(f, 0) || math.IsNaN(f) {
		py.Throw("OverflowError", "cannot convert float infinity to integer")
	}
	ip, fp := math.Modf(f)
	bi, _ := new(big.Float).SetFloat64(ip).Int(nil)
	sum := new(big.Int).Mul(bi, big.NewInt(factor))
	if fp == 0 {
		return sum
	}
	d := float64(factor) * fp
	ip2, fp2 := math.Modf(d)
	b2, _ := new(big.Float).SetFloat64(ip2).Int(nil)
	sum.Add(sum, b2)
	r := math.RoundToEven(fp2)
	return sum.Add(sum, big.NewInt(int64(r)))
}

const usPerDay = 86400 * 1000000

// timedelta – нормализация микросекунд: (дни, секунды, микросекунды); вне ±999999999 дней – OverflowError.
func timedelta(us *big.Int) *pyDate {
	d, m := new(big.Int).DivMod(us, big.NewInt(usPerDay), new(big.Int))
	if !d.IsInt64() || d.Int64() > 999999999 || d.Int64() < -999999999 {
		py.Throw("OverflowError", "days=1000000000; must have magnitude <= 999999999")
	}
	r := m.Int64()
	return &pyDate{kind: "timedelta", days: d.Int64(), secs: r / 1000000, micros: r % 1000000}
}

// fromExcel – from_excel(value, epoch, timedelta): число Excel → дата, время или длительность; вне дат –
// "#VALUE!" (как в parse_cell).
func fromExcel(value any, mac, td bool) any {
	var out any
	err := py.Catch(func() {
		if td {
			t := timedelta(tdMicros(value, usPerDay))
			if t.micros != 0 {
				total := t.days*86400 + t.secs
				ms := py.RoundN(int64(t.micros), -3).(int64)
				t = timedelta(new(big.Int).Add(big.NewInt(total*1000000), big.NewInt(ms)))
			}
			out = t
			return
		}
		day := py.FloorDiv(value, int64(1))
		fraction := py.Mod(value, int64(1))
		ms := py.RoundToInt(py.Mul(py.Mul(fraction, int64(86400)), int64(1000)))
		diff := timedelta(new(big.Int).Mul(py.BigOf(ms), big.NewInt(1000)))
		if py.Ge(value, int64(0)) && py.Lt(value, int64(1)) && diff.days == 0 {
			out = &pyDate{kind: "time", h: int(diff.secs / 3600), mi: int(diff.secs % 3600 / 60),
				s: int(diff.secs % 60), us: int(diff.micros)}
			return
		}
		if !mac && py.Gt(value, int64(0)) && py.Lt(value, int64(60)) {
			day = py.Add(day, int64(1))
		}
		base := ordinal(1899, 12, 30)
		if mac {
			base = ordinal(1904, 1, 1)
		}
		total := new(big.Int).Mul(big.NewInt(base), big.NewInt(usPerDay))
		total.Add(total, tdMicros(day, usPerDay))
		total.Add(total, new(big.Int).Mul(big.NewInt(diff.days), big.NewInt(usPerDay)))
		total.Add(total, big.NewInt(diff.secs*1000000+diff.micros))
		dd, rem := new(big.Int).DivMod(total, big.NewInt(usPerDay), new(big.Int))
		if !dd.IsInt64() || dd.Int64() < 0 || dd.Int64() > ordinal(9999, 12, 31) {
			py.Throw("OverflowError", "date value out of range")
		}
		y, mo, d := civil(dd.Int64())
		r := rem.Int64()
		out = &pyDate{kind: "datetime", y: y, mo: mo, d: d, h: int(r / 3600000000), mi: int(r / 60000000 % 60),
			s: int(r / 1000000 % 60), us: int(r % 1000000)}
	})
	if err != nil {
		if err.Type == "OverflowError" || err.Type == "ValueError" {
			return "#VALUE!"
		}
		panic(err)
	}
	return out
}

// fromISO – from_ISO8601: «ГГГГ-ММ-ДДTчч:мм:сс.ммм» (части – по отдельности) или длительность «PTnHnMnS».
func fromISO(s string) any {
	if s == "" {
		return nil
	}
	if m := reISO.Match(s); m != nil {
		any := false
		for _, g := range m.Groups() {
			if g != "" {
				any = true
			}
		}
		if any {
			n := func(name string) int {
				if v, ok := m.NamedOK(name); ok && v != "" {
					return mustInt(py.IntFromStr(v))
				}
				return 0
			}
			us := 0
			if v, ok := m.NamedOK("microsecond"); ok && v != "" {
				us = mustInt(py.ToInt(py.Mul(py.ParseFloat(v), int64(1000000))))
			}
			_, hasDate := m.NamedOK("date")
			_, hasTime := m.NamedOK("time")
			hasDate = hasDate && m.Named("date") != ""
			hasTime = hasTime && m.Named("time") != ""
			check := func(ok bool, msg string) {
				if !ok {
					py.Throw("ValueError", msg)
				}
			}
			if !hasDate {
				check(n("hour") < 24, "hour must be in 0..23")
				check(n("minute") < 60, "minute must be in 0..59")
				check(n("second") < 60, "second must be in 0..59")
				return &pyDate{kind: "time", h: n("hour"), mi: n("minute"), s: n("second"), us: us}
			}
			y, mo, d := n("year"), n("month"), n("day")
			check(y >= 1, "year 0 is out of range")
			check(mo >= 1 && mo <= 12, "month must be in 1..12")
			_, _, last := civil(ordinal(y, mo, 1) + 31)
			_ = last
			dim := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
			if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
				dim[1] = 29
			}
			check(d >= 1 && d <= dim[mo-1], "day is out of range for month")
			if !hasTime {
				return &pyDate{kind: "date", y: y, mo: mo, d: d}
			}
			check(n("hour") < 24, "hour must be in 0..23")
			check(n("minute") < 60, "minute must be in 0..59")
			check(n("second") < 60, "second must be in 0..59")
			return &pyDate{kind: "datetime", y: y, mo: mo, d: d, h: n("hour"), mi: n("minute"), s: n("second"), us: us}
		}
	}
	if m := reDur.Match(s); m != nil {
		any := false
		for _, g := range m.Groups() {
			if g != "" {
				any = true
			}
		}
		if any {
			total := new(big.Int)
			for name, f := range map[string]int64{"hours": 3600, "minutes": 60, "seconds": 1} {
				if v := m.Named(name); v != "" {
					total.Add(total, tdMicros(py.ParseFloat(v), f*1000000))
				}
			}
			return timedelta(total)
		}
	}
	py.Throw("ValueError", "Invalid datetime value "+s)
	return nil
}
