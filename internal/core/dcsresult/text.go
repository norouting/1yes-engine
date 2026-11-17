// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcsresult.py
//
// Package dcsresult – результат отчёта на СКД: табличный документ, как его выводит платформа (компоновщик макета →
// процессор компоновки → вывод в табличный документ) по настройкам варианта и пользовательским настройкам. Данных нет –
// значения примерные, по типам полей; раскладка – механизм платформы, стандартное оформление компоновки. Здесь же –
// меры текста листа (TextPx, LinesIn) и числа по форматной строке 1С (FmtNumber): ими пользуется и mxl.
package dcsresult

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// PT – пункт → px (96 точек на дюйм): высоты строк и шрифт листа 1С – в пунктах. Переменная, а не константа: Go
// считает константные выражения точно, Python – в double по шагам.
var PT = 4.0 / 3

const (
	CharPx = 7 // символ ширины колонки: MinWidth 12 → 84 px, 18 → 126 px (HTML результата)
	// Стандартное оформление компоновки – цвета 1С (редактор и sheetcmp узнают по ним шапку и уровни: менять вместе).
	HeaderBG, Border, Ink = "#f4ecc5", "#ccc085", "#333333"
	Pad                   = 2  // поле текста ячейки слева, px
	Indent                = 10 // отступ поля группировки на уровень, px (у 1С 2 → 11 → 21)
	ParamsLabel           = 85 // колонка подписи «Параметры:» / «Отбор:», px (кадры)
	ColMin, ColMax        = 44, 420
	SampleTop, SampleLeaf = 3, 5
	SampleCols, MaxColSet = 2, 12
	SortIcon              = 37 // «↓≡» спрайта редактора: сортировка по полю группировки в шапке (кадры)
)

// GroupBG – строки группировок по уровню.
var GroupBG = [2]string{"#f8f2d8", "#fbf9ec"}

// RowPt – высоты строк листа, пт.
var RowPt = struct{ Gap, Title, Subtitle, Line, Body int64 }{10, 25, 22, 13, 11}

// Lorem – слова примерных строк.
var Lorem = strings.Fields("Lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor incididunt ut " +
	"labore et dolore magna aliqua")

// faces – шрифты макетов, которыми меряется текст; другие – как Arial.
var faces = map[string]string{"arial": "Arial", "tahoma": "Tahoma", "verdana": "Verdana",
	"times new roman": "Times New Roman", "courier new": "Courier New"}

// getFont – fonts.font (подмена в тестах: меры без шрифтов).
var getFont = fonts.Get

// fontOf – _font: шрифт документа кеглем pt (px – round(pt·4/3)); nil – нет файла (ширина – по числу символов).
func fontOf(pt float64, bold bool, face string) *fonts.Font {
	if face == "" {
		face = "Arial"
	}
	name, ok := faces[py.Lower(face)]
	if !ok {
		name = "Arial"
	}
	px := math.RoundToEven(pt * PT)
	if !(px >= 1 && px <= 65535) {
		return nil // ValueError / OSError у Pillow: нет шрифта
	}
	return getFont(int64(px), name, bold)
}

// ptOf – кегль числом Python (int, float, с источником) → float(pt); не число – TypeError, как pt * PT.
func ptOf(pt base.Value) float64 {
	pt = base.Plain(pt)
	if !py.IsNum(pt) && !py.IsIntLike(pt) {
		py.Throw("TypeError", "unsupported operand type(s) for *: '"+pyTypeName(pt)+"' and 'float'")
	}
	return py.ToFloat(pt)
}

func pyTypeName(v base.Value) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case string:
		return "str"
	}
	return "object"
}

// truncInt – int(x) float → int (пиксели: в int64 влезают).
func truncInt(x float64) int {
	switch v := py.ToInt(x).(type) {
	case int64:
		return int(v)
	}
	py.Throw("OverflowError", "Python int too large to convert to C ssize_t")
	return 0
}

// TextPx – text_px: ширина строки (самой длинной из строк текста) шрифтом документа 1С (по умолчанию Arial 8 пт), px.
func TextPx(s string, pt base.Value, bold bool, face string) int {
	p := ptOf(pt)
	f := fontOf(p, bold, face)
	lines := strings.Split(s, "\n")
	if f == nil {
		n := 0
		for _, x := range lines {
			n = max(n, py.Len(x))
		}
		return truncInt(0.55 * p * PT * float64(n))
	}
	// шрифт PIL – целого размера в px, браузер рисует pt точно (10pt = 13,33 px) и чуть шире: поправка и запас 3%
	scale := p * PT / math.RoundToEven(p*PT) * 1.03
	w := 0.0
	for i, x := range lines {
		if l := f.Length(x); i == 0 || l > w {
			w = l
		}
	}
	return truncInt(w*scale) + 2
}

// LinesIn – lines_in: строк текста при переносе по словам в ширину width px (как у ячейки с переносом).
func LinesIn(s string, width int, pt base.Value, bold bool, face string) int {
	total := 0
	for _, part := range strings.Split(s, "\n") {
		n, cur := 1, ""
		for _, word := range strings.Split(part, " ") {
			probe := py.Strip(cur + " " + word)
			if cur != "" && TextPx(probe, pt, bold, face) > width {
				n, cur = n+1, word
			} else {
				cur = probe
			}
		}
		total += n
	}
	return max(1, total)
}

var placeholderRe = pyre.MustCompile(`[,;]?\s*%\d+%`, 0)

// Placeholder – _placeholder: заголовок, который подставляет код отчёта («%11%», «Вес (нетто), %12%»): без подстановки.
func Placeholder(s string) string { return py.Strip(placeholderRe.Sub("", s, 0)) }

// H – _h: устойчивое число из частей (md5 их записи через «|», первые 8 шестнадцатеричных цифр).
func H(parts ...string) int64 {
	sum := md5.Sum([]byte(strings.Join(parts, "|")))
	n, _ := strconv.ParseInt(hex.EncodeToString(sum[:])[:8], 16, 64)
	return n
}

// ---------- числа по форматной строке ----------

var (
	optsRe  = pyre.MustCompile(`([A-ZА-ЯЁ]+)\s*=\s*([^;]*)`, pyre.I)
	shiftRe = pyre.MustCompile(`-?\d+`, 0)
)

func fmtOpts(f string) *py.Dict[string, string] {
	o := py.NewDict[string, string]()
	for _, g := range optsRe.FindAllGroups(f) {
		o.Set(py.Upper(g[0]), g[1])
	}
	return o
}

// getOr – opts.get(a, opts.get(b, def)).
func getOr(o *py.Dict[string, string], a, b, def string) string {
	if v, ok := o.Get(a); ok {
		return v
	}
	if v, ok := o.Get(b); ok {
		return v
	}
	return def
}

// orOf – opts.get(a) or opts.get(b) or "".
func orOf(o *py.Dict[string, string], a, b string) string {
	if v, _ := o.Get(a); v != "" {
		return v
	}
	v, _ := o.Get(b)
	return v
}

func parseIntPy(s string) *big.Int {
	n, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	return n
}

// FmtNumber – fmt_number: число по форматной строке 1С (ЧДЦ – знаков дробной части, ЧГ=0 – без групп разрядов, ЧН –
// пустое, ЧС – сдвиг разрядов: ЧС=3 – в тысячах, отрицательный – умножение). x – int, float (с источником – как без).
func FmtNumber(x base.Value, f string) string {
	x = base.Plain(x)
	if b, ok := x.(bool); ok { // bool – int Python
		x = int64(0)
		if b {
			x = int64(1)
		}
	}
	opts := fmtOpts(f)
	shift := py.Strip(orOf(opts, "ЧС", "NS"))
	if shiftRe.FullMatch(shift) != nil {
		n := py.NormBig(parseIntPy(shift))
		if py.Gt(n, int64(0)) {
			x = py.TrueDiv(x, py.Pow(int64(10), n))
		} else {
			x = py.Mul(x, py.Pow(int64(10), py.Neg(n)))
		}
	}
	if py.IsZero(x) && (opts.Has("ЧН") || opts.Has("NZ")) {
		return py.Strip(getOr(opts, "ЧН", "NZ", ""))
	}
	fd := -1
	if v, ok := opts.Get("ЧДЦ"); ok || opts.Has("NFD") {
		if !ok {
			v, _ = opts.Get("NFD")
		}
		if v != "" && py.IsDigitStr(py.Strip(v)) {
			n := parseIntPy(v)
			if !n.IsInt64() || n.Int64() > 1<<31 {
				py.Throw("ValueError", "Too many decimal digits in format string")
			}
			fd = int(n.Int64())
		}
	}
	if fd < 0 {
		fd = 2
		if py.IsInteger(py.ToFloat(x)) {
			fd = 0
		}
	}
	s := formatGrouped(py.Abs(x), fd)
	whole, frac, _ := strings.Cut(s, ".")
	sep := "\u00a0" // неразрывный пробел – разделитель групп разрядов
	if py.Strip(getOr(opts, "ЧГ", "NG", "")) == "0" {
		sep = ""
	}
	whole = strings.ReplaceAll(whole, ",", sep)
	out := whole
	if py.Lt(x, int64(0)) {
		out = "-" + out
	}
	if frac != "" {
		// ЧРД – разделитель дробной части, без него – запятая: код собирает число в текст запроса Формат(..., "ЧРД=.")
		dsep := getOr(opts, "ЧРД", "NDS", "")
		if dsep == "" {
			dsep = ","
		}
		out += dsep + frac
	}
	return out
}

// formatGrouped – f"{x:,.{fd}f}" неотрицательного числа: int – через float (как у Python).
func formatGrouped(x base.Value, fd int) string {
	f := py.ToFloat(x)
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 0):
		return "inf"
	}
	s := strconv.FormatFloat(f, 'f', fd, 64)
	whole, frac, dot := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if dot {
		b.WriteByte('.')
		b.WriteString(frac)
	}
	return b.String()
}

// round2 – round(x, 2) float: десятичное округление по точному значению double (половина – к чётному).
func round2(x float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 2, 64), 64)
	return r
}

// StrfYear – год strftime("%Y"): как у libc платформы – на Linux без нулей (1 → «1»), на macOS – четыре цифры
// («0001»). Python повторяет libc (PYBUGS.md), Go – тоже: те же ответы, что у оракула на той же машине.
func StrfYear(y int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("%04d", y)
	}
	return strconv.Itoa(y)
}

// FmtDate – fmt_date: дата «ДД.ММ.ГГГГ» (с временем – « 10:00:00»).
func FmtDate(d base.PyDT, withTime bool) string {
	s := fmt.Sprintf("%02d.%02d.", d.Day(), d.Month()) + StrfYear(d.Year())
	if withTime {
		s += " 10:00:00"
	}
	return s
}

var (
	months = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь",
		"ноябрь", "декабрь"}
	monthsGen = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября",
		"октября", "ноября", "декабря"}
	dfRe    = pyre.MustCompile(`(?:ДФ|DF)\s*=\s*(?:'([^']*)'|"([^"]*)"|([^;]+))`, 0)
	dlfRe   = pyre.MustCompile(`(?:ДЛФ|DLF)\s*=\s*(\w+)`, 0)
	dfDayRe = pyre.MustCompile(`[dд]`, 0)
)

// FmtDf – fmt_df: дата по формату поля компоновки: «ДФ=...» – шаблон (гггг / yyyy, ММММ / MMMM – месяц словом, с днём –
// в родительном падеже, МММ, ММ, дд, ЧЧ, мм, сс), «ДЛФ=D» – дата, «ДЛФ=DD» – дата словами; без формата – дата и время
// («20.10.2026 0:00:00»), как представление даты у платформы.
func FmtDf(dt base.PyDT, f string) string {
	m, lf := dfRe.Search(f), dlfRe.Search(f)
	dmy := func() string { return fmt.Sprintf("%02d.%02d.", dt.Day(), dt.Month()) + StrfYear(dt.Year()) }
	hms := func() string { return fmt.Sprintf("%d:%02d:%02d", dt.Hour(), dt.Minute(), dt.Second()) }
	if m == nil && lf != nil {
		switch py.Upper(lf.Group(1)) {
		case "D":
			return dmy()
		case "DD":
			return fmt.Sprintf("%d %s %d г.", dt.Day(), monthsGen[dt.Month()-1], dt.Year())
		case "T":
			return hms()
		}
	}
	if m == nil {
		return dmy() + " " + hms()
	}
	var pat string
	for g := 1; g <= 3; g++ {
		if v, ok := m.GroupOK(g); ok {
			pat = v
			break
		}
	}
	hasDay := dfDayRe.Search(pat) != nil
	month := func() string {
		if hasDay {
			return monthsGen[dt.Month()-1]
		}
		rs := []rune(months[dt.Month()-1])
		return py.Upper(string(rs[:1])) + string(rs[1:])
	}
	toks := []struct {
		ru, en string
		fn     func() string
	}{
		{"гггг", "yyyy", func() string { return fmt.Sprintf("%04d", dt.Year()) }},
		{"гг", "yy", func() string { return fmt.Sprintf("%02d", dt.Year()%100) }},
		{"ММММ", "MMMM", month},
		{"МММ", "MMM", func() string { return string([]rune(months[dt.Month()-1])[:3]) }},
		{"ММ", "MM", func() string { return fmt.Sprintf("%02d", dt.Month()) }},
		{"дд", "dd", func() string { return fmt.Sprintf("%02d", dt.Day()) }},
		{"ЧЧ", "HH", func() string { return fmt.Sprintf("%02d", dt.Hour()) }},
		{"мм", "mm", func() string { return fmt.Sprintf("%02d", dt.Minute()) }},
		{"сс", "ss", func() string { return fmt.Sprintf("%02d", dt.Second()) }},
		{"М", "M", func() string { return strconv.Itoa(dt.Month()) }},
		{"д", "d", func() string { return strconv.Itoa(dt.Day()) }},
		{"Ч", "H", func() string { return strconv.Itoa(dt.Hour()) }},
	}
	var out strings.Builder
	rs := []rune(pat)
	at := func(i int, s string) bool {
		t := []rune(s)
		return i+len(t) <= len(rs) && string(rs[i:i+len(t)]) == s
	}
	for i := 0; i < len(rs); {
		if rs[i] == '"' {
			// текст в кавычках – как есть («dd.MM.yyyy "г."»)
			j := i + 1
			for j < len(rs) && rs[j] != '"' {
				j++
			}
			out.WriteString(string(rs[i+1 : j]))
			i = j + 1
			continue
		}
		hit := false
		for _, t := range toks {
			if at(i, t.ru) || at(i, t.en) {
				out.WriteString(t.fn())
				i += len([]rune(t.ru))
				hit = true
				break
			}
		}
		if !hit {
			out.WriteRune(rs[i])
			i++
		}
	}
	return out.String()
}

// ---------- примерные значения ----------

// EnumValues – enum_values(имя) → [(имя, синоним)] значений перечисления (имя meta.NoName – None).
type EnumValues func(name string) [][2]string

// Samples – примерные значения полей по типу: Meta – метаданные объекта (nil – нет meta_of), Enum – значения
// перечисления, Period – начало и конец дат отчёта.
type Samples struct {
	Meta   func(kind, name string) *meta.Meta
	Enum   EnumValues
	Period [2]base.PyDT
}

var (
	refRe   = pyre.MustCompile(`cfg:(\w+)Ref\.(\w+)`, 0)
	parenRe = pyre.MustCompile(`\s*\([^)]*\)\s*$`, 0)
	nfdRe   = pyre.MustCompile(`(?:ЧДЦ|NFD)\s*=\s*(\d+)`, 0)
)

func (sm *Samples) meta(kind, name string) *meta.Meta {
	if sm.Meta == nil {
		return nil
	}
	return sm.Meta(kind, name)
}

// ObjectTitle – object_title: cfg:CatalogRef.Склады → «Склад»: представление объекта без пояснения в скобках, иначе
// синоним; ok = false – не ссылка (None).
func (sm *Samples) ObjectTitle(t string) (string, bool) {
	m := refRe.FullMatch(t)
	if m == nil {
		return "", false
	}
	md := sm.meta(m.Group(1), m.Group(2))
	title := ""
	if md != nil {
		title = md.ObjectPres
		if title == "" {
			title = md.Synonym
		}
	}
	if title == "" {
		title = source.Humanize(m.Group(2))
	}
	if r := py.Strip(parenRe.Sub("", title, 0)); r != "" {
		return r, true
	}
	return title, true
}

func (sm *Samples) objectTitleText(t string) string {
	s, ok := sm.ObjectTitle(t)
	if !ok {
		return "None"
	}
	return s
}

// Date – date(n): n-я дата (с 1) – по порядку от начала периода отчёта, по кругу в его пределах.
func (sm *Samples) Date(n int64) base.PyDT {
	a, b := sm.Period[0], sm.Period[1]
	span := max(0, dayNum(b)-dayNum(a)) + 1
	return a.AddDays(int(pyMod(n-1, span)))
}

func dayNum(d base.PyDT) int64 {
	return civil(int64(d.Year()), int64(d.Month()), int64(d.Day()))
}

// civil – номер дня пролептического григорианского календаря.
func civil(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 && y%400 != 0 {
		era--
	}
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe
}

func pyMod(a, b int64) int64 {
	r := a % b
	if r != 0 && (r < 0) != (b < 0) {
		r += b
	}
	return r
}

// Value – value: текст значения поля с типами types для записи n (с 1).
func (sm *Samples) Value(types []string, n int64, key, title string) string {
	t, none := "", true
	if len(types) > 0 {
		t, none = types[0], false
	}
	m := refRe.FullMatch(t)
	if m != nil && m.Group(1) == "Enum" {
		var vals [][2]string
		if sm.Enum != nil {
			vals = sm.Enum(m.Group(2))
		}
		if len(vals) > 0 {
			v := vals[pyMod(n-1, int64(len(vals)))]
			if v[1] != "" {
				return v[1]
			}
			return humanizeName(v[0])
		}
	}
	if m != nil && m.Group(1) == "Document" {
		md := sm.meta("Document", m.Group(2))
		num := 11
		if md != nil && md.StdLen != nil {
			if v, _ := md.StdLen.Get("Number"); v != 0 {
				num = v
			}
		}
		num = max(6, num-5)
		return sm.objectTitleText(t) + " 0000-" + zpad(n, num) + " от " + FmtDate(sm.Date(n), false)
	}
	if m != nil {
		return sm.objectTitleText(t) + " " + strconv.FormatInt(n, 10)
	}
	switch {
	case none:
	case t == "xs:boolean":
		if n%2 != 0 {
			return "Да"
		}
		return "Нет"
	case t == "xs:dateTime":
		return FmtDate(sm.Date(n), false)
	case t == "xs:decimal":
		return FmtNumber(Number(key, n, ""), "")
	case t == "xs:string":
		i := int(H(key, strconv.FormatInt(n, 10)) % int64(len(Lorem)))
		return capitalize(strings.Join(Lorem[i:min(i+2, len(Lorem))], " "))
	}
	return title + " " + strconv.FormatInt(n, 10)
}

// humanizeName – humanize(имя значения перечисления): None – TypeError, как у re.sub.
func humanizeName(name string) string {
	if name == meta.NoName {
		py.Throw("TypeError", "expected string or bytes-like object, got 'NoneType'")
	}
	return source.Humanize(name)
}

// zpad – f"{n:0{w}d}".
func zpad(n int64, w int) string {
	s := strconv.FormatInt(n, 10)
	neg := n < 0
	if neg {
		s = s[1:]
		w--
	}
	if len(s) < w {
		s = strings.Repeat("0", w-len(s)) + s
	}
	if neg {
		s = "-" + s
	}
	return s
}

// capitalize – str.capitalize слов LOREM (ASCII): первая заглавная, остальные строчные.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}

// Number – Samples.number: число ресурса записи: целое у количества (ЧДЦ=3), с копейками у суммы (ЧДЦ=2).
func Number(key string, n int64, f string) float64 {
	ns := strconv.FormatInt(n, 10)
	v := 1 + H(key, ns)%40
	if m := nfdRe.Search(f); m != nil && m.Group(1) == "2" {
		return round2(float64(v*1250) + float64(H(key, ns, "k")%100)/100)
	}
	return float64(v)
}
