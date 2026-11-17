// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Engine – что функции платформы base берут у исполнителя (formcode.Engine, методы rt/*). Узкий интерфейс: волна rt
// реализует его своей структурой исполнителя (docs/interpreter.md).
type Engine interface {
	Rt() *Rt                         // состояние прогона base: коллекции, механизмы, счётчики
	ToStr(v Value, st *State) Value  // to_str: Строка(Значение)
	TypeOf(v Value, st *State) Value // type_of: ТипЗнч
	// Right – right(ключ, текст, по умолчанию): право или роль текущего пользователя (допущения профиля).
	Right(key, text string, def Value) Value
	// FoValue – fo_value(имя): значение функциональной опции без параметров – Истина, Ложь или U.
	FoValue(name string) Value
	FoLog(name string) // fo_log.append(имя)
	Journal() bool     // журнал этапов ведётся (eng.journal)
	Seen(kind, key, name string, on Value)
	Track() bool    // пример мастера (track)
	Sample() bool   // режим примерных данных (bool(sample))
	BaseLive() bool // base_live: база примера «живая» (с историей или проведением)
	// SampleLanguage – sample["language"][0] у примера мастера ("" – нет).
	SampleLanguage() string
	Predef(name string) Value
	FillProps(v []Value, st *State) Value
	FromFormAttr(v Value, st *State) Value
	Evaluate(v Value, st *State) Value
	ToFormAttr(v Value, name string, st *State) Value
	UnknownCall(a []bsl.Expr, st *State) Value
	// SessionDate – session_date (false – None).
	SessionDate() (Value, bool)
	Written() bool
	SafeMode(st *State) Value
	SetSafeMode(v Value, st *State) Value
	Messages() bool // код отправлял сообщения (bool(messages))
	ExclusiveMode(st *State) Value
	SetExclusiveMode(v Value, st *State) Value
	SessionFn(key string) Value
	Tries() int // getattr(e, "tries", 0): глубина Попытки
	QAttr(ref Value, key string, base bool) Value
}

// MxlValueText – mxl.value_text(значение, формат). Ставит пакет mxl при загрузке: base его не импортирует
// (mxl → dcsresult → base).
var MxlValueText = func(x Value, f string) string {
	panic("нет mxl: mxl.value_text (импортировать internal/core/mxl)")
}

// ---------- ЧислоПрописью (русская локализация платформы) ----------

// Scales – _SCALES: разряды: формы (1, 2–4, 5–20) и род.
var Scales = []struct {
	Forms  [3]string
	Gender string
}{{[3]string{"тысяча", "тысячи", "тысяч"}, "ж"}, {[3]string{"миллион", "миллиона", "миллионов"}, "м"},
	{[3]string{"миллиард", "миллиарда", "миллиардов"}, "м"}, {[3]string{"триллион", "триллиона", "триллионов"}, "м"}}

// Plural – _plural: форма слова при числе n: 1 – первая, 2–4 – вторая, остальное (и 11–14) – третья.
func Plural(n Value, forms []string) string {
	k := py.Mod(py.Abs(IntOf(n)), int64(100)).(int64)
	if 11 <= k && k <= 14 {
		return forms[2]
	}
	switch k % 10 {
	case 1:
		return forms[0]
	case 2, 3, 4:
		return forms[1]
	}
	return forms[2]
}

func triad(n int64, gender string) []string {
	var out []string
	h, rest := n/100, n%100
	if h != 0 {
		out = append(out, Hundreds[h])
	}
	if 10 <= rest && rest < 20 {
		out = append(out, Teens[rest-10])
	} else {
		t, u := rest/10, rest%10
		if t != 0 {
			out = append(out, Tens[t])
		}
		if u != 0 {
			ones, _ := Ones.Get(gender)
			out = append(out, ones[u])
		}
	}
	return out
}

// WordsRu – _words_ru: целое неотрицательное число словами, род единиц – gender (м, ж, с); больше триллионов – "".
func WordsRu(n Value, gender string) string {
	b := py.BigOf(n)
	if b.Sign() == 0 {
		return "ноль"
	}
	var parts []string
	scale := -1
	x := new(big.Int).Set(b)
	k := big.NewInt(1000)
	tri := new(big.Int)
	for x.Sign() != 0 {
		x.DivMod(x, k, tri)
		if t := tri.Int64(); t != 0 {
			if scale < 0 {
				parts = append([]string{strings.Join(triad(t, gender), " ")}, parts...)
			} else if scale < len(Scales) {
				sc := Scales[scale]
				ws := append(triad(t, sc.Gender), Plural(t, sc.Forms[:]))
				parts = append([]string{strings.Join(ws, " ")}, parts...)
			} else {
				return ""
			}
		}
		scale++
	}
	return strings.Join(parts, " ")
}

func fmtOpts(f string) *py.Dict[string, string] {
	opts := py.NewDict[string, string]()
	for _, part := range strings.Split(f, ";") {
		k, val, _ := strings.Cut(part, "=")
		opts.Set(py.Lower(py.Strip(k)), py.Strip(val))
	}
	return opts
}

func optOr(opts *py.Dict[string, string], keys ...string) string {
	for _, k := range keys {
		if v, _ := opts.Get(k); v != "" {
			return v
		}
	}
	return ""
}

// InWords – _in_words: ЧислоПрописью(Число, ФорматнаяСтрока, ПараметрыПредметаИсчисления) – русская локализация:
// целая часть словами с предметом исчисления, дробная – числом (ДП=Истина – словами) с дробной единицей; НП / НД –
// без названий. Неизвестные параметры предмета и формат – в режиме примерных данных рубли и формат по умолчанию;
// иначе результат неизвестен.
func InWords(e Engine, v []Value) Value {
	var x Value = U
	if len(v) > 0 {
		x = v[0]
	}
	var f Value = ""
	if len(v) > 1 {
		f = v[1]
	}
	var subj Value
	if len(v) > 2 {
		subj = v[2]
	}
	if _, ok := f.(string); f != nil && !ok && e.Sample() {
		f = ""
	}
	fs, ok := f.(string)
	if !Num(x) || f != nil && !ok {
		return U
	}
	opts := fmtOpts(fs)
	lang := optOr(opts, "л", "l")
	if lang == "" {
		lang = "ru"
	}
	if !strings.HasPrefix(py.Lower(lang), "ru") {
		return U
	}
	on := func(def bool, keys ...string) bool {
		for _, k := range keys {
			if o, ok := opts.Get(k); ok {
				l := py.Lower(o)
				return l == "истина" || l == "true" || l == "1"
			}
		}
		return def
	}
	fracWords, withName, withFracName := on(false, "дп", "fs"), on(true, "нп", "sn"), on(true, "нд", "fn")
	if _, ok := subj.(string); subj != nil && !ok {
		if !e.Sample() {
			return U
		}
		subj = SampleSubject
	}
	ss, _ := subj.(string)
	var p []string
	for _, s := range strings.Split(ss, ",") {
		p = append(p, py.Strip(s))
	}
	has := ss != ""
	if has && len(p) < 9 {
		return U
	}
	digits := Value(int64(2))
	if has && py.IsDigitStr(p[8]) {
		n, err := py.ParseInt(p[8])
		if err != nil {
			panic(err)
		}
		digits = py.NormBig(n)
	}
	x = Plain(Abs(x))
	whole := IntOf(x)
	unit := py.Pow(int64(10), digits)
	frac := py.ToInt(py.RoundToInt(py.Mul(py.Sub(x, whole), unit)))
	if py.Ge(frac, unit) {
		whole, frac = py.Add(whole, int64(1)), py.Sub(frac, unit)
	}
	g1, g2 := "м", "ж"
	if has {
		if h := py.Slice(py.Lower(p[3]), 0, 1); Ones.Has(h) {
			g1 = h
		}
		if h := py.Slice(py.Lower(p[7]), 0, 1); Ones.Has(h) {
			g2 = h
		}
	}
	words := WordsRu(whole, g1)
	if words == "" {
		return U
	}
	out := []string{words}
	if has && withName {
		out = append(out, Plural(whole, p[0:3]))
	}
	if has {
		if fracWords {
			out = append(out, WordsRu(frac, g2))
		} else {
			out = append(out, py.ZFill(py.Str(frac), int(py.ToInt(digits).(int64))))
		}
		if withFracName {
			out = append(out, Plural(frac, p[4:7]))
		}
	}
	var ws []string
	for _, w := range out {
		if w != "" {
			ws = append(ws, w)
		}
	}
	text := strings.Join(ws, " ")
	return py.Upper(py.Slice(text, 0, 1)) + py.Slice(text, 1, py.Len(text))
}

// PluralCat – _plural_cat: категория числительного CLDR (правила русского и английского; дробное в записи –
// «другое»), иначе "".
func PluralCat(lang string, n Value, frac, ordinal bool) string {
	if lang != "ru" && lang != "en" {
		return ""
	}
	if frac {
		return "other"
	}
	i := py.BigOf(py.Abs(IntOf(n)))
	m10 := new(big.Int).Mod(i, big.NewInt(10)).Int64()
	m100 := new(big.Int).Mod(i, big.NewInt(100)).Int64()
	if lang == "ru" {
		if ordinal {
			return "other"
		}
		switch {
		case m10 == 1 && m100 != 11:
			return "one"
		case 2 <= m10 && m10 <= 4 && !(12 <= m100 && m100 <= 14):
			return "few"
		}
		return "many"
	}
	if !ordinal {
		if i.Cmp(big.NewInt(1)) == 0 {
			return "one"
		}
		return "other"
	}
	switch {
	case m10 == 1 && m100 != 11:
		return "one"
	case m10 == 2 && m100 != 12:
		return "two"
	case m10 == 3 && m100 != 13:
		return "few"
	}
	return "other"
}

var digitSep = pyre.MustCompile(`\d[,.]\d`, 0)

// WithNumber – _with_number: СтрокаСЧислом(Шаблон, Число, ВидЧисловогоЗначения, ФорматнаяСтрока): форма шаблона по
// категории числительного, в форме %1 – число по формату (mxl.value_text).
func WithNumber(e Engine, v []Value, st *State) Value {
	vs := make([]Value, 4)
	for i := range vs {
		if i < len(v) && v[i] != Missing {
			vs[i] = v[i]
		}
	}
	tpl, isStr := vs[0].(string)
	x, kind := vs[1], vs[2]
	f := vs[3]
	if f == nil {
		f = ""
	}
	fs, fok := f.(string)
	sv, kok := kind.(*SysVal)
	if !isStr || !Num(x) || !fok || !(kind == nil || kok && sv.Enum == "видчисловогозначения") {
		return U
	}
	opts := fmtOpts(fs)
	lang := optOr(opts, "л", "l")
	if lang == "" {
		lang = "ru"
	}
	lang = py.Slice(py.Lower(lang), 0, 2)
	text := MxlValueText(x, fs)
	parts := strings.Split(tpl, ";")
	cat := PluralCat(lang, x, digitSep.Search(text) != nil, kind != nil && sv.Name == "порядковое")
	form := ""
	if cat != "" && len(parts) == len(PluralCats) {
		for i, c := range PluralCats {
			if c == cat {
				form = parts[i]
			}
		}
	}
	if form == "" {
		return U
	}
	return strings.ReplaceAll(form, "%1", text)
}

// ---------- функции платформы ----------

// Nums – _nums: все значения – числа (не Булево).
func Nums(v []Value) bool {
	if len(v) == 0 {
		return false
	}
	for _, x := range v {
		if !Num(x) {
			return false
		}
	}
	return true
}

// MaxMin – _maxmin: Макс (max – true), Мин: значения одного простого типа – числа, строки, даты, булево (Ложь <
// Истина); иначе – неизвестно. Из равных – первое, как max/min Python.
func MaxMin(max bool, v []Value) Value {
	if len(v) == 0 {
		return U
	}
	less := func(a, b Value) bool { return py.Lt(Plain(a), Plain(b)) }
	all := func(test func(Value) bool) bool {
		for _, x := range v {
			if !test(x) {
				return false
			}
		}
		return true
	}
	switch {
	case Nums(v):
	case all(func(x Value) bool { _, ok := x.(bool); return ok }):
		less = func(a, b Value) bool { return !a.(bool) && b.(bool) }
	case all(func(x Value) bool { _, ok := x.(string); return ok }):
		less = func(a, b Value) bool { return a.(string) < b.(string) }
	case all(func(x Value) bool { _, ok := x.(*Date); return ok }):
		less = func(a, b Value) bool { return a.(*Date).S < b.(*Date).S }
	default:
		return U
	}
	best := v[0]
	for _, x := range v[1:] {
		if max && less(best, x) || !max && less(x, best) {
			best = x
		}
	}
	return best
}

// StrFind – _strfind: СтрНайти(Строка, Подстрока[, Направление][, НачальнаяПозиция][, НомерВхождения]) → позиция
// с 1, 0 – нет.
func StrFind(v []Value) Value {
	s := StrArgs(v, 2)
	if s == nil {
		return U
	}
	var direction Value
	if len(v) > 2 {
		direction = v[2]
	}
	dsv, isSv := direction.(*SysVal)
	back := isSv && (dsv.Name == "сконца" || dsv.Name == "fromend")
	if len(v) > 2 && direction != nil && !isSv {
		return U
	}
	var start Value
	if len(v) > 3 && v[3] != nil {
		start = v[3]
	}
	var nth Value = int64(1)
	if len(v) > 4 && v[4] != nil {
		nth = v[4]
	}
	if start != nil && !Num(start) || !Num(nth) || Lt(nth, int64(1)) {
		return U
	}
	text, sub := s[0], s[1]
	pos := -1
	n := IntIdx(IntOf(nth))
	if back {
		end := py.Len(text)
		if start != nil {
			end = IntIdx(IntOf(start))
		}
		for range n {
			pos = py.RFind(text, sub, 0, end)
			if pos < 0 {
				return int64(0)
			}
			end = pos + py.Len(sub) - 1
		}
	} else {
		beg := 0
		if start != nil {
			beg = IntIdx(IntOf(start)) - 1
		}
		for range n {
			pos = py.Find(text, sub, beg, py.End)
			if pos < 0 {
				return int64(0)
			}
			beg = pos + 1
		}
	}
	return int64(pos + 1)
}

// XmlString – _xml_string: XMLСтрока(Значение) простого значения; остальное неизвестно.
func XmlString(x Value) Value {
	switch y := x.(type) {
	case bool:
		if y {
			return "true"
		}
		return "false"
	case string:
		return y
	case *Date:
		s := y.S
		return py.Slice(s, 0, 4) + "-" + py.Slice(s, 4, 6) + "-" + py.Slice(s, 6, 8) + "T" + py.Slice(s, 8, 10) + ":" +
			py.Slice(s, 10, 12) + ":" + py.Slice(s, 12, 14)
	}
	if Num(x) {
		f := FloatOf(x)
		if py.IsInteger(f) {
			return py.Str(IntOf(x))
		}
		return py.FloatRepr(f)
	}
	return U
}

// rxArgs – _rx: первые n аргументов – известные строки, ИгнорироватьРегистр (аргумент с индексом ci, -1 – n: сразу
// за строками) – булево или пропущен → (строки, выражение); не скомпилировалось – nil.
func rxArgs(v []Value, n, ci int) ([]string, *pyre.Regexp) {
	s := StrArgs(v, n)
	if ci < 0 {
		ci = n
	}
	var c Value
	if len(v) > ci {
		c = v[ci]
	}
	cb, isB := c.(bool)
	if s == nil || c != nil && !isB {
		return nil, nil
	}
	var fl pyre.Flag
	if cb {
		fl = pyre.I
	}
	rx, err := pyre.Compile(s[1], fl)
	if err != nil {
		return nil, nil
	}
	return s, rx
}

// charPos – позиции символов строки: байтовое смещение → номер символа.
type charPos struct {
	s   string
	off []int // off[i] – байт символа i; off[n] = len(s)
}

func newCharPos(s string) *charPos {
	cp := &charPos{s: s, off: make([]int, 0, utf8.RuneCountInString(s)+1)}
	for i := range s {
		cp.off = append(cp.off, i)
	}
	cp.off = append(cp.off, len(s))
	return cp
}

func (c *charPos) char(b int) int {
	lo, hi := 0, len(c.off)-1
	for lo < hi {
		mid := (lo + hi) / 2
		if c.off[mid] < b {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func (c *charPos) byteAt(ch int) int { return c.off[min(ch, len(c.off)-1)] }

// groupNames – {номер: имя} именованных групп выражения (m.re.groupindex).
func groupNames(rx *pyre.Regexp) map[int]string {
	out := map[int]string{}
	for _, n := range rx.GroupNames() {
		i, _ := rx.GroupIndex(n)
		out[i] = n
	}
	return out
}

// RxHit – _rx_hit: результат поиска по регулярному выражению: позиция с 1 (0 – не найдено), длина, значение, группы.
func (rt *Rt) RxHit(rx *pyre.Regexp, m *pyre.Match, cp *charPos) *Coll {
	if m == nil {
		return rt.Pobj("rxresult", []NV{{"НачальнаяПозиция", int64(0)}, {"Длина", int64(0)}, {"Значение", ""}}, false)
	}
	a, b := cp.char(m.Start(0)), cp.char(m.End(0))
	c := rt.Pobj("rxresult", []NV{{"НачальнаяПозиция", int64(a + 1)}, {"Длина", int64(b - a)}, {"Значение", m.Group(0)}},
		false)
	names := groupNames(rx)
	groups := Tuple{}
	for i := 1; i <= rx.Groups(); i++ {
		if m.Start(i) < 0 {
			groups = append(groups, rt.Pobj("rxgroup", []NV{{"НачальнаяПозиция", int64(0)}, {"Длина", int64(0)},
				{"Значение", ""}, {"Имя", names[i]}}, false))
		} else {
			ga, gb := cp.char(m.Start(i)), cp.char(m.End(i))
			groups = append(groups, rt.Pobj("rxgroup", []NV{{"НачальнаяПозиция", int64(ga + 1)},
				{"Длина", int64(gb - ga)}, {"Значение", m.Group(i)}, {"Имя", names[i]}}, false))
		}
	}
	c.B.P().Set("\x00groups", H(groups))
	return c
}

// RxFind – _rx_find: СтрНайтиПоРегулярномуВыражению(Строка, РегулярноеВыражение[, НаправлениеПоиска]
// [, НачальнаяПозиция][, НомерВхождения][, ИгнорироватьРегистр]) → РезультатПоискаПоРегулярномуВыражению; не найдено –
// НачальнаяПозиция 0. С конца – вхождение, которое кончается не правее начальной позиции (по умолчанию – конец
// строки), N-е от конца.
func (rt *Rt) RxFind(v []Value) Value {
	s, rx := rxArgs(v, 2, 5)
	var direction Value
	if len(v) > 2 {
		direction = v[2]
	}
	var nth Value = int64(1)
	if len(v) > 4 && v[4] != nil {
		nth = v[4]
	}
	dir, isDir := direction.(*SysVal)
	if rx == nil || direction != nil && !isDir || !Num(nth) || Lt(nth, int64(1)) || len(v) > 6 {
		return U
	}
	text := s[0]
	cp := newCharPos(text)
	n := py.Len(text)
	back := isDir && (dir.Name == "сконца" || dir.Name == "fromend")
	var start Value = int64(1)
	switch {
	case len(v) > 3 && v[3] != nil:
		start = v[3]
	case back:
		start = int64(n)
	}
	if !Num(start) || Lt(start, int64(1)) {
		return U
	}
	if back {
		end := min(IntIdx(IntOf(start)), n)
		var m *pyre.Match
		for range IntIdx(IntOf(nth)) {
			m = nil
			for i := end; i >= 0; i-- {
				if x := rx.MatchRange(text, cp.byteAt(i), cp.byteAt(end)); x != nil {
					m = x
					break
				}
			}
			if m == nil {
				return rt.RxHit(rx, nil, cp)
			}
			if a, b := cp.char(m.Start(0)), cp.char(m.End(0)); b > a {
				end = b - 1
			} else {
				end = a - 1
			}
		}
		return rt.RxHit(rx, m, cp)
	}
	pos := IntIdx(IntOf(start)) - 1
	var m *pyre.Match
	for range IntIdx(IntOf(nth)) {
		if pos > n {
			return rt.RxHit(rx, nil, cp)
		}
		m = rx.SearchAt(text, cp.byteAt(pos))
		if m == nil {
			return rt.RxHit(rx, nil, cp)
		}
		if e := cp.char(m.End(0)); e > cp.char(m.Start(0)) {
			pos = e
		} else {
			pos = e + 1
		}
	}
	return rt.RxHit(rx, m, cp)
}

// RxFindAll – _rx_find_all: СтрНайтиВсеПоРегулярномуВыражению → массив результатов.
func (rt *Rt) RxFindAll(v []Value) Value {
	s, rx := rxArgs(v, 2, -1)
	if rx == nil || len(v) > 3 {
		return U
	}
	cp := newCharPos(s[0])
	var hits []Value
	for _, m := range rx.FindIter(s[0]) {
		hits = append(hits, rt.RxHit(rx, m, cp))
	}
	return rt.NewColl("array", &List{hits}, 0, false)
}

var rxSubst = pyre.MustCompile(`\$[\d{$]`, 0)

// RxReplace – _rx_replace: СтрЗаменитьПоРегулярномуВыражению – все вхождения; подстановка групп ($1, ${имя}, $$,
// \) – неизвестно.
func RxReplace(v []Value) Value {
	s, rx := rxArgs(v, 3, -1)
	if rx == nil || len(v) > 4 {
		return U
	}
	text, repl := s[0], s[2]
	if rxSubst.Search(repl) != nil || strings.Contains(repl, "\\") {
		return U
	}
	out, _ := rx.SubFunc(text, func(*pyre.Match) string { return repl }, 0)
	return out
}

// Split – _split: СтрРазделить(Строка, Разделители[, ВключатьПустые]): разделитель – любой символ из строки
// разделителей (re.split по классу символов).
func (rt *Rt) Split(v []Value) Value {
	s := StrArgs(v, 2)
	if s == nil {
		return U
	}
	parts := []Value{}
	if s[1] == "" {
		parts = append(parts, s[0])
	} else {
		cur := 0
		for i, r := range s[0] {
			if strings.ContainsRune(s[1], r) {
				parts = append(parts, s[0][cur:i])
				cur = i + utf8.RuneLen(r)
			}
		}
		parts = append(parts, s[0][cur:])
	}
	if len(v) > 2 && v[2] == false {
		kept := []Value{}
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		parts = kept
	}
	return rt.NewColl("array", &List{parts}, 0, false)
}

// Concat – _concat: СтрСоединить(Массив[, Разделитель]); с MECH maybe – элементы «может быть» и «одно из»: строка –
// одна из вариантов (не больше ConcatVariants), строки кода через перевод строки – MaybeLines.
func (rt *Rt) Concat(v []Value, st *State) Value {
	var c Value = U
	if len(v) > 0 {
		c = v[0]
	}
	sep := ""
	if len(v) > 1 {
		if s, ok := v[1].(string); ok {
			sep = s
		}
	}
	cc, ok := c.(*Coll)
	if !ok || cc.Kind != "array" && cc.Kind != "farray" {
		return U
	}
	b := st.R(cc)
	d := b.L().V
	allStr := func() bool {
		for _, x := range d {
			if _, ok := x.(string); !ok {
				return false
			}
		}
		return true
	}
	if b.Partial == 0 && allStr() {
		ss := make([]string, len(d))
		for i, x := range d {
			ss[i] = x.(string)
		}
		return strings.Join(ss, sep)
	}
	inMk := func(i int) bool { return b.Partial == MB && b.Mk != nil && b.Mk.Len() > 0 && b.Mk.Has(int64(i)) }
	okPartial := b.Partial == 0 || b.Partial == MB
	if rt.Mech.Maybe && okPartial && allOf(d, func(x Value) bool {
		if _, ok := x.(string); ok {
			return true
		}
		o, ok := x.(*OneOf)
		return ok && allOf(o.Vals, func(y Value) bool { _, ok := y.(string); return ok })
	}) {
		out := [][]Value{{}}
		for i, x := range d {
			var opts []Value
			if o, ok := x.(*OneOf); ok {
				opts = append(opts, o.Vals...)
			} else {
				opts = []Value{x}
			}
			if inMk(i) {
				opts = append(opts, nil)
			}
			var next [][]Value
			for _, o := range out {
				for _, y := range opts {
					next = append(next, append(append([]Value{}, o...), y))
				}
			}
			out = next
			if len(out) > ConcatVariants {
				out = nil
				break
			}
		}
		if out != nil {
			seen := map[string]bool{}
			var got []Value
			for _, o := range out {
				var ss []string
				for _, y := range o {
					if y != nil {
						ss = append(ss, y.(string))
					}
				}
				j := strings.Join(ss, sep)
				if !seen[j] {
					seen[j] = true
					got = append(got, j)
				}
			}
			if len(got) == 1 {
				return got[0]
			}
			return &OneOf{got}
		}
	}
	if rt.Mech.Maybe && (sep == "\n" || sep == "\r\n") && okPartial && allOf(d, func(x Value) bool {
		switch x.(type) {
		case string, *MaybeLines:
			return true
		}
		return false
	}) {
		var parts []LinePart
		any := false
		for i, x := range d {
			mb := inMk(i)
			if ml, ok := x.(*MaybeLines); ok {
				for _, p := range ml.Parts {
					parts = append(parts, LinePart{p.Text, mb || p.Maybe})
				}
			} else {
				parts = append(parts, LinePart{x.(string), mb})
			}
		}
		for _, p := range parts {
			any = any || p.Maybe
		}
		if any {
			return &MaybeLines{parts}
		}
		ss := make([]string, len(parts))
		for i, p := range parts {
			ss[i] = p.Text
		}
		return strings.Join(ss, sep)
	}
	if Ext && b.Partial == 0 && extConcatFilled(d) { // (base.Ext) заполненная строка в массиве (ext_some_str.go)
		return &Some{Kind: "str"}
	}
	return U
}

func allOf(xs []Value, f func(Value) bool) bool {
	for _, x := range xs {
		if !f(x) {
			return false
		}
	}
	return true
}

// Fo – _fo: ПолучитьФункциональнуюОпцию(Имя): параметризуемая опция – неизвестно.
func Fo(e Engine, v []Value) Value {
	var n Value = U
	if len(v) > 0 {
		n = v[0]
	}
	s, ok := n.(string)
	if !ok || len(v) > 1 {
		return U
	}
	e.FoLog(s)
	on := e.FoValue(s)
	if e.Journal() {
		e.Seen("fo", py.Lower(s), s, on)
	}
	return on
}

// MetaText – _meta_text: объект метаданных в тексте проверки прав: «Документ.Имя», «Метаданные»; иначе «?».
func MetaText(x Value) string {
	sp, ok := x.(*Sp)
	if !ok || sp.Kind != "meta" || strings.Contains(sp.Name, "#") {
		return "?"
	}
	if sp.Name == "" {
		return "Метаданные"
	}
	parts := strings.Split(sp.Name, ".")
	parts[0] = Get(RuKinds, parts[0], parts[0])
	return strings.Join(parts, ".")
}

// Role – _role: РольДоступна(Имя | Метаданные.Роли.Имя).
func Role(e Engine, v []Value) Value {
	var x Value = U
	if len(v) > 0 {
		x = v[0]
	}
	name := "?"
	if s, ok := x.(string); ok {
		name = s
	} else if sp, ok := x.(*Sp); ok && sp.Kind == "meta" && strings.HasPrefix(sp.Name, "Role.") {
		_, name, _ = strings.Cut(sp.Name, ".")
	}
	return e.Right("роль:"+py.Lower(name), "РольДоступна("+name+")", U)
}

// Access – _access: ПравоДоступа(Право, ОбъектМетаданных[, Пользователь | Роль][, Поле]) текущего пользователя;
// право другой роли или пользователя – есть.
func Access(e Engine, v []Value) Value {
	if len(v) > 2 && v[2] != nil {
		return true
	}
	r := "?"
	if len(v) > 0 {
		if s, ok := v[0].(string); ok {
			r = py.Strip(s)
		}
	}
	var o Value = U
	if len(v) > 1 {
		o = v[1]
	}
	obj := MetaText(o)
	return e.Right("право:"+py.Lower(r)+":"+py.Lower(obj), "ПравоДоступа("+r+", "+obj+")", true)
}

// Builtin – функция платформы: e – исполнитель, v – значения аргументов (Missing – пропущен), a – их деревья.
type Builtin func(e Engine, v []Value, a []bsl.Expr, st *State) Value

// S1 – _s1: строковая функция одного аргумента; аргумент не строка – неявное приведение.
func S1(fn func(string) Value) Builtin {
	return func(e Engine, v []Value, a []bsl.Expr, st *State) Value {
		if len(v) == 0 {
			return U // без аргумента – None, не строка
		}
		s, ok := ImplicitStr(v[0])
		if !ok {
			return U
		}
		return fn(s)
	}
}

// Repeatable – _repeatable: результат вызова, который можно отдать повтору (Engine.run_repeat): простое значение,
// ссылка, значение перечисления, тип, объект метаданных, общий модуль или менеджер – не коллекция.
func Repeatable(v Value) bool {
	switch x := v.(type) {
	case nil, bool, int64, *big.Int, TInt, float64, TFloat, string, *Date, *Ref, *SysVal, *TypeV:
		return true
	case *Sp:
		return x.Kind == "meta" || x.Kind == "mgr" || x.Kind == "mgrs" || x.Kind == "cmod"
	}
	return v == U || v == NULL
}

// reuseKey – ключ ReuseKey: вид и ключ значения (KeyOf).
type reuseKey struct {
	kind string
	k    any
}

// ReuseKey – _reuse_key: ключ параметра для повторного использования возвращаемых значений: известное простое
// значение → ключ; иначе nil (вызов исполняется). Вид – type(v).__name__: int и TInt – разные ключи.
func ReuseKey(v Value) any {
	if v == nil || v == Missing {
		return reuseKey{"nil", nil}
	}
	if v == NULL {
		return reuseKey{"null", nil}
	}
	switch x := v.(type) {
	case bool:
		return reuseKey{"bool", KeyOf(x)}
	case string:
		return reuseKey{"str", x}
	case int64, *big.Int:
		return reuseKey{"int", KeyOf(x)}
	case float64:
		return reuseKey{"float", KeyOf(x)}
	case TInt:
		return reuseKey{"TInt", KeyOf(x)}
	case TFloat:
		return reuseKey{"TFloat", KeyOf(x)}
	case *Date, *TypeV, *SysVal:
		return reuseKey{"atom", KeyOf(x)}
	case *Ref:
		if x.Kind != "filled" || Ext && x.Name != "" {
			return reuseKey{"atom", KeyOf(x)}
		}
	}
	return nil
}
