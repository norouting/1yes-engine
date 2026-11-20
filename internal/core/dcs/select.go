// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/dcs.py
package dcs

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- запрос по строкам (пример мастера: таблица-параметр, временные таблицы с известными строками) ----------
// Разбор одного запроса пакета (текст после Clean) в дерево для исполнения по строкам (base.QQuery): части
// объединения, колонки, источники с видом соединения и условием ПО, ГДЕ, СГРУППИРОВАТЬ ПО, ИМЕЮЩИЕ, УПОРЯДОЧИТЬ ПО;
// вложенный запрос в ИЗ; параметры виртуальной таблицы; выражения – деревом. Не разбирается – ИТОГИ, ГРУППИРУЮЩИЕ
// НАБОРЫ: такой запрос исполняется, как раньше.

// виды токенов _QX / _DX
const (
	tEOF = iota
	tStr
	tNum
	tPar
	tID
	tOp
)

// tok – токен (вид, текст, каноническое ключевое слово – у имени; "" – None).
type tok struct {
	k     int
	s, kw string
}

var tokEOF = tok{tEOF, "", ""}

// lex – токены _QX (ops – знаки) или _DX (ops с «[]»): текст разбирается целиком, без пробелов; непонятный символ –
// ok = false. Токены str – как в тексте, с кавычками.
func lex(text string, brackets bool, kws map[string]string) ([]tok, bool) {
	var out []tok
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '"':
			// "(?:[^"]|"")*": жадно; без закрывающей – до первой кавычки последней пары «""»
			end, pair := -1, -1
			for j := i + 1; j < len(text); {
				if text[j] == '"' {
					if j+1 < len(text) && text[j+1] == '"' {
						pair = j
						j += 2
						continue
					}
					end = j + 1
					break
				}
				_, m := utf8.DecodeRuneInString(text[j:])
				j += m
			}
			if end < 0 && pair >= 0 {
				end = pair + 1
			}
			if end < 0 {
				return nil, false
			}
			out = append(out, tok{tStr, text[i:end], ""})
			i = end
		case py.IsDigit(r):
			j := digits(text, i)
			if j < len(text) && text[j] == '.' {
				if k := digits(text, j+1); k > j+1 {
					j = k
				}
			}
			out = append(out, tok{tNum, text[i:j], ""})
			i = j
		case r == '&':
			r2, m := utf8.DecodeRuneInString(text[i+1:])
			if i+1 >= len(text) || !py.IsIdentStart(r2) {
				return nil, false
			}
			j := word(text, i+1+m)
			out = append(out, tok{tPar, text[i:j], ""})
			i = j
		case py.IsIdentStart(r):
			j := word(text, i+n)
			s := text[i:j]
			out = append(out, tok{tID, s, kws[py.Lower(s)]})
			i = j
		case strings.HasPrefix(text[i:], "<>") || strings.HasPrefix(text[i:], "<=") || strings.HasPrefix(text[i:], ">="):
			out = append(out, tok{tOp, text[i : i+2], ""})
			i += 2
		case strings.ContainsRune("-+*/%=<>(),.", r) || brackets && (r == '[' || r == ']'):
			out = append(out, tok{tOp, text[i : i+1], ""})
			i++
		case py.IsSpace(r):
			j := i + n
			for j < len(text) {
				r3, m := utf8.DecodeRuneInString(text[j:])
				if !py.IsSpace(r3) {
					break
				}
				j += m
			}
			i = j
		default:
			return nil, false
		}
	}
	return out, true
}

// digits – конец цифр \d с позиции i.
func digits(s string, i int) int {
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !py.IsDigit(r) {
			break
		}
		i += n
	}
	return i
}

// word – конец символов \w с позиции i.
func word(s string, i int) int {
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !py.IsWord(r) {
			break
		}
		i += n
	}
	return i
}

// _QKW: слово → каноническое имя
var qkw = func() map[string]string {
	out := map[string]string{}
	for _, cw := range [][2]string{{"select", "выбрать select"}, {"allowed", "разрешенные allowed"},
		{"distinct", "различные distinct"}, {"top", "первые top"}, {"into", "поместить into"}, {"append", "добавить"},
		{"from", "из from"},
		{"where", "где where"}, {"group", "сгруппировать group"}, {"po", "по by on"}, {"having", "имеющие having"},
		{"union", "объединить union"}, {"all", "все all"}, {"order", "упорядочить order"}, {"totals", "итоги totals"},
		{"index", "индексировать index"}, {"autoorder", "автоупорядочивание autoorder"}, {"for", "для for"},
		{"as", "как as"}, {"left", "левое left"}, {"right", "правое right"}, {"full", "полное full"},
		{"inner", "внутреннее inner"}, {"outer", "внешнее outer"}, {"join", "соединение join"}, {"and", "и and"},
		{"or", "или or"}, {"not", "не not"}, {"in", "в in"}, {"hierarchy", "иерархии иерархия hierarchy"},
		{"between", "между between"}, {"like", "подобно like"}, {"escape", "спецсимвол escape"}, {"is", "есть is"},
		{"null", "null"}, {"refs", "ссылка refs"}, {"case", "выбор case"}, {"when", "когда when"},
		{"then", "тогда then"}, {"else", "иначе else"}, {"end", "конец end"}, {"true", "истина true"},
		{"false", "ложь false"}, {"undefined", "неопределено undefined"}, {"asc", "возр asc"},
		{"desc", "убыв desc"}} {
		for _, w := range strings.Fields(cw[1]) {
			out[w] = cw[0]
		}
	}
	return out
}()

// _QSTOP: слова, с которых выражение не начинается (конец колонки, условия, источника)
var qstop = set("select", "into", "append", "from", "where", "group", "po", "having", "union", "order", "totals", "index", "as",
	"join", "when", "then", "else", "end", "and", "or", "in", "between", "like", "is", "autoorder", "for")

// _QFN: английские имена функций языка запросов → русские
var qfn = map[string]string{"beginofperiod": "началопериода", "endofperiod": "конецпериода",
	"dateadd": "добавитькдате", "datediff": "разностьдат", "isnull": "естьnull", "value": "значение", "type": "тип",
	"cast": "выразить", "valuetype": "типзначения", "presentation": "представление",
	"refpresentation": "представлениессылки", "substring": "подстрока", "year": "год", "quarter": "квартал",
	"month": "месяц", "dayofyear": "деньгода", "day": "день", "week": "неделя", "weekday": "деньнедели", "hour": "час",
	"minute": "минута", "second": "секунда", "datetime": "датавремя", "sum": "сумма", "count": "количество",
	"max": "максимум", "min": "минимум", "avg": "среднее", "upper": "врег", "lower": "нрег", "triml": "сокрл",
	"trimr": "сокрп", "trimall": "сокрлп", "left": "лев", "right": "прав", "stringlength": "длинастроки",
	"strfind": "стрнайти", "strreplace": "стрзаменить", "string": "строка"}

var qagg = set("сумма", "количество", "максимум", "минимум", "среднее")

// _QUNITS: единицы периода – английские → русские; _QUNIT_ARG: номер аргумента-единицы у функций дат
var (
	qunits = map[string]string{"second": "секунда", "minute": "минута", "hour": "час", "day": "день",
		"week": "неделя", "tenday": "декада", "month": "месяц", "quarter": "квартал", "halfyear": "полугодие",
		"year": "год"}
	qunitArg = map[string]int{"началопериода": 1, "конецпериода": 1, "добавитькдате": 1, "разностьдат": 2}
	qtypes   = map[string]string{"строка": "string", "string": "string", "число": "number", "number": "number",
		"дата": "date", "date": "date", "булево": "bool", "boolean": "bool"}
)

func set(ws ...string) map[string]bool {
	out := make(map[string]bool, len(ws))
	for _, w := range ws {
		out[w] = true
	}
	return out
}

// noQuery – _NoQuery: запрос не разбирается.
type noQuery struct{}

func fail() { panic(noQuery{}) }

// qp – _QP: разбор одного запроса пакета (текст после Clean; строки запроса – по порядку в strs).
type qp struct {
	t []tok
	i int
}

func newQP(text string, strs []string) *qp {
	ts, ok := lex(text, false, qkw)
	if !ok {
		fail() // непонятный символ
	}
	n := 0
	for j, x := range ts {
		if x.k != tStr {
			continue
		}
		if x.s == `"S"` {
			if n >= len(strs) {
				fail() // текст строки неизвестен
			}
			ts[j].s = strs[n]
			n++
		} else {
			ts[j].s = strings.ReplaceAll(x.s[1:len(x.s)-1], `""`, `"`)
		}
	}
	return &qp{t: ts}
}

func (p *qp) peek(k int) tok {
	if j := p.i + k; j < len(p.t) {
		return p.t[j]
	}
	return tokEOF
}

// kwd – kw: текущее слово – ключевое из names: пропустить → его каноническое имя; иначе "".
func (p *qp) kwd(names ...string) string {
	x := p.peek(0)
	if x.k == tID && x.kw != "" {
		for _, n := range names {
			if x.kw == n {
				p.i++
				return n
			}
		}
	}
	return ""
}

func (p *qp) atKw(name string) bool {
	x := p.peek(0)
	return x.k == tID && x.kw == name
}

func (p *qp) op(s string) bool {
	if x := p.peek(0); x.k == tOp && x.s == s {
		p.i++
		return true
	}
	return false
}

func (p *qp) needOp(s string) {
	if !p.op(s) {
		fail()
	}
}

func (p *qp) needKw(name string) {
	if p.kwd(name) == "" {
		fail()
	}
}

func (p *qp) ident() string {
	x := p.peek(0)
	if x.k != tID {
		fail()
	}
	p.i++
	return x.s
}

func (p *qp) dotted() []string {
	parts := []string{p.ident()}
	for p.op(".") {
		parts = append(parts, p.ident())
	}
	return parts
}

// isOp – x[:2] == ("op", s).
func isOp(x tok, s string) bool { return x.k == tOp && x.s == s }

// --- предложения ---

func (p *qp) query() *base.QQuery {
	parts, unions := []*base.QPart{p.part()}, []bool{}
	for p.kwd("union") != "" {
		unions = append(unions, p.kwd("all") != "")
		parts = append(parts, p.part())
	}
	order := []base.QOrder{}
	for p.peek(0).k != tEOF {
		switch {
		case p.kwd("order") != "":
			p.needKw("po")
			order = p.orderItems()
		case p.kwd("autoorder") != "":
		case p.kwd("index") != "":
			p.needKw("po")
			if x, nxt := p.peek(0), p.peek(1); x.k == tID && (py.Lower(x.s) == "наборам" || py.Lower(x.s) == "sets") &&
				isOp(nxt, "(") {
				// ИНДЕКСИРОВАТЬ ПО НАБОРАМ ((Поле, ...), (...)) – наборы индексов, результата тоже не меняют
				p.i++
				p.skipParens()
			} else {
				p.exprList() // индексы результата не меняют
			}
		case p.kwd("for") != "":
			p.i = len(p.t) // ДЛЯ ИЗМЕНЕНИЯ
		default:
			fail() // ИТОГИ и прочее – не по строкам
		}
	}
	return &base.QQuery{Parts: parts, Unions: unions, Order: order, Into: parts[0].Into, Append: parts[0].Append}
}

func (p *qp) part() *base.QPart {
	p.needKw("select")
	out := &base.QPart{}
	for {
		if p.kwd("allowed") != "" {
			continue
		}
		if p.kwd("distinct") != "" {
			out.Distinct = true
			continue
		}
		if p.kwd("top") != "" {
			x := p.peek(0)
			if x.k != tNum {
				fail()
			}
			p.i++
			out.Top = py.ToInt(py.ParseFloat(x.s))
			continue
		}
		break
	}
	out.Cols = []base.Tuple{p.column()}
	for p.op(",") {
		out.Cols = append(out.Cols, p.column())
	}
	if p.kwd("into") != "" {
		out.Into = p.ident()
	} else if p.kwd("append") != "" {
		out.Into, out.Append = p.ident(), true // ДОБАВИТЬ ВременнаяТаблица – строки добавляются к уже помещённым
	}
	out.From = []*base.QSrc{}
	if p.kwd("from") != "" {
		out.From = p.sources()
	}
	if p.kwd("where") != "" {
		out.Where = p.expr(0)
	}
	if p.kwd("group") != "" {
		p.needKw("po")
		if x, y := p.peek(0), p.peek(1); x.k == tID && (py.Lower(x.s) == "группирующим" || py.Lower(x.s) == "grouping") &&
			y.k == tID && (py.Lower(y.s) == "наборам" || py.Lower(y.s) == "sets") {
			// СГРУППИРОВАТЬ ПО ГРУППИРУЮЩИМ НАБОРАМ ((А, Б), (А), ()) – группировки по каждому набору подряд
			p.i += 2
			p.needOp("(")
			out.GroupSets = [][]base.Tuple{}
			for {
				p.needOp("(")
				gs := []base.Tuple{}
				if !isOp(p.peek(0), ")") {
					gs = p.exprList()
				}
				out.GroupSets = append(out.GroupSets, gs)
				p.needOp(")")
				if !p.op(",") {
					break
				}
			}
			p.needOp(")")
			seen := []base.Tuple{}
			for _, gs := range out.GroupSets {
				for _, e := range gs {
					if !slices.ContainsFunc(seen, func(x base.Tuple) bool { return base.TreeEq(x, e) }) {
						seen = append(seen, e)
					}
				}
			}
			out.Group = seen
		} else {
			out.Group = p.exprList()
		}
	}
	if p.kwd("having") != "" {
		out.Having = p.expr(0)
	}
	return out
}

func (p *qp) column() base.Tuple {
	if p.op("*") {
		return base.Tuple{"star", nil}
	}
	x, y, z := p.peek(0), p.peek(1), p.peek(2)
	if x.k == tID && isOp(y, ".") && isOp(z, "*") {
		p.i += 3
		return base.Tuple{"star", py.Lower(x.s)}
	}
	e := p.expr(0)
	var alias base.Value
	if p.kwd("as") != "" {
		alias = p.ident()
	} else if x := p.peek(0); x.k == tID && x.kw == "" {
		alias = p.ident() // псевдоним без КАК: «Т.Поле Поле»
	}
	return base.Tuple{"col", alias, e}
}

func (p *qp) sources() []*base.QSrc {
	out := []*base.QSrc{p.source("")}
	for {
		if p.op(",") {
			out = append(out, p.source("cross"))
			continue
		}
		kind := p.join()
		if kind == "" {
			return out
		}
		out = append(out, p.joined(kind))
	}
}

// joined – источник соединения с условием ПО. Вложенное соединение «А СОЕДИНЕНИЕ Б СОЕДИНЕНИЕ В ПО у1 ПО у2» – Б
// соединяется с В по у1, результат – с А по у2: вид "nest", From – источники вложенного соединения.
func (p *qp) joined(kind string) *base.QSrc {
	s := p.source(kind)
	var inner []*base.QSrc
	for {
		k := p.join()
		if k == "" {
			break
		}
		inner = append(inner, p.joined(k))
	}
	p.needKw("po")
	on := p.expr(0)
	if len(inner) == 0 {
		s.On = on
		return s
	}
	s.Join, s.On = "", nil
	return &base.QSrc{Kind: "nest", From: append([]*base.QSrc{s}, inner...), Join: kind, On: on}
}

// join – [ЛЕВОЕ | ПРАВОЕ | ПОЛНОЕ | ВНУТРЕННЕЕ] [ВНЕШНЕЕ] СОЕДИНЕНИЕ – пропустить → вид; иначе "".
func (p *qp) join() string {
	j := p.i
	kind := p.kwd("left", "right", "full", "inner")
	if kind == "" {
		kind = "inner"
	}
	p.kwd("outer")
	if p.kwd("join") != "" {
		return kind
	}
	p.i = j
	return ""
}

func (p *qp) source(join string) *base.QSrc {
	x := p.peek(0)
	var s *base.QSrc
	var def string
	hasDef := true
	switch {
	case x.k == tPar:
		p.i++
		s, def = &base.QSrc{Kind: "param", Name: py.Lower(x.s[1:])}, x.s[1:]
	case x.k == tID:
		parts := p.dotted()
		args := isOp(p.peek(0), "(")
		var params []base.Value
		if args {
			j := p.i
			if !p.try(func() { params = p.vtParams() }) { // параметры виртуальной таблицы
				p.i, params = j, nil
				p.skipParens()
			}
		}
		low := py.Lower(parts[0])
		kind := srcKinds[low]
		if kind == "" {
			kind = querySrcKinds[low]
		}
		switch {
		case kind != "" && len(parts) >= 2:
			m := base.QMeta{Kind: kind, Name: parts[1], Args: args}
			if len(parts) > 2 {
				m.Sub = parts[2]
			}
			s = &base.QSrc{Kind: "meta", Meta: m, Params: params}
		case len(parts) == 1 && !args && constantsTable[low]:
			s = &base.QSrc{Kind: "meta", Meta: base.QMeta{Kind: "Constants"}}
		case len(parts) == 1 && !args:
			s = &base.QSrc{Kind: "temp", Name: low}
		default:
			fail()
		}
		def = parts[len(parts)-1]
	case isOp(x, "(") && p.peek(1).kw == "select":
		s, hasDef = &base.QSrc{Kind: "sub", Query: p.subquery()}, false
	default:
		fail()
	}
	alias, ok := def, hasDef
	if p.kwd("as") != "" {
		alias, ok = p.ident(), true
	} else if x := p.peek(0); x.k == tID && x.kw == "" {
		alias, ok = p.ident(), true // псевдоним без КАК: «ИЗ Таблица Т»
	}
	if !ok {
		fail() // вложенный запрос без псевдонима
	}
	s.Alias, s.Join, s.On = py.Lower(alias), join, nil
	return s
}

// try – try: f() except _NoQuery → false.
func (p *qp) try(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(noQuery); !is {
				panic(r)
			}
			ok = false
		}
	}()
	f()
	return true
}

// subquery – вложенный запрос в ИЗ: «(ВЫБРАТЬ ... [ОБЪЕДИНИТЬ ...] [УПОРЯДОЧИТЬ ПО ...])» – разбор, как у запроса, без
// ПОМЕСТИТЬ.
func (p *qp) subquery() *base.QQuery {
	p.needOp("(")
	parts, unions := []*base.QPart{p.part()}, []bool{}
	for p.kwd("union") != "" {
		unions = append(unions, p.kwd("all") != "")
		parts = append(parts, p.part())
	}
	order := []base.QOrder{}
	if p.kwd("order") != "" {
		p.needKw("po")
		order = p.orderItems()
	}
	p.needOp(")")
	for _, x := range parts {
		if x.Into != "" {
			fail()
		}
	}
	return &base.QQuery{Parts: parts, Unions: unions, Order: order}
}

// vtParams – параметры виртуальной таблицы «(П1, , Периодичность, Условие)» → [выражение | nil – не задан]; блоки
// компоновки {...} уже вырезаны (Clean) – такой параметр не задан.
func (p *qp) vtParams() []base.Value {
	p.needOp("(")
	out := []base.Value{}
	for {
		if x := p.peek(0); isOp(x, ",") || isOp(x, ")") {
			out = append(out, nil)
		} else {
			out = append(out, p.expr(0))
		}
		if p.op(")") {
			return out
		}
		p.needOp(",")
	}
}

func (p *qp) skipParens() {
	depth := 0
	for {
		x := p.peek(0)
		if x.k == tEOF {
			fail()
		}
		p.i++
		if isOp(x, "(") {
			depth++
		} else if isOp(x, ")") {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (p *qp) orderItems() []base.QOrder {
	var out []base.QOrder
	for {
		e := p.expr(0)
		desc := p.kwd("asc", "desc") == "desc"
		p.kwd("hierarchy")
		out = append(out, base.QOrder{E: e, Desc: desc})
		if !p.op(",") {
			return out
		}
	}
}

func (p *qp) exprList() []base.Tuple {
	out := []base.Tuple{p.expr(0)}
	for p.op(",") {
		out = append(out, p.expr(0))
	}
	return out
}

// tuples – tuple(items) как значение узла.
func tuples(xs []base.Tuple) base.Tuple {
	out := make(base.Tuple, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// --- выражения: ИЛИ < И < НЕ < сравнения (=, <>, В, МЕЖДУ, ПОДОБНО, ЕСТЬ NULL, ССЫЛКА) < +, - < *, /, % ---

func isCmp(s string) bool {
	switch s {
	case "=", "<>", "<", ">", "<=", ">=":
		return true
	}
	return false
}

func (p *qp) lbp(x tok) int {
	if x.k == tOp {
		switch {
		case isCmp(x.s):
			return 40
		case x.s == "+" || x.s == "-":
			return 50
		case x.s == "*" || x.s == "/" || x.s == "%":
			return 60
		}
		return 0
	}
	if x.k != tID {
		return 0
	}
	switch x.kw {
	case "or":
		return 10
	case "and":
		return 20
	case "in", "between", "like", "is":
		return 40
	case "not":
		if k := p.peek(1).kw; k == "in" || k == "between" || k == "like" {
			return 40
		}
	case "refs":
		if p.peek(1).k == tID {
			return 40
		}
	}
	return 0
}

func (p *qp) expr(rbp int) base.Tuple {
	left := p.prefix()
	for {
		x := p.peek(0)
		if p.lbp(x) <= rbp {
			return left
		}
		left = p.infix(left, x)
	}
}

// opt – значение Python: nil-кортеж – None.
func opt(t base.Tuple) base.Value {
	if t == nil {
		return nil
	}
	return t
}

func (p *qp) infix(left base.Tuple, x tok) base.Tuple {
	p.i++
	if x.k == tOp {
		if isCmp(x.s) {
			return base.Tuple{"cmp", x.s, left, p.expr(40)}
		}
		bp := 60
		if x.s == "+" || x.s == "-" {
			bp = 50
		}
		return base.Tuple{"op", x.s, left, p.expr(bp)}
	}
	kw := x.kw
	if kw == "or" || kw == "and" {
		bp := 20
		if kw == "or" {
			bp = 10
		}
		return base.Tuple{kw, left, p.expr(bp)}
	}
	neg := false
	if kw == "not" {
		neg, kw = true, p.peek(0).kw
		p.i++
	}
	switch kw {
	case "in":
		if p.kwd("hierarchy") != "" {
			// «x В ИЕРАРХИИ (...)» – x среди значений или их подчинённых
			p.needOp("(")
			items := p.exprList()
			p.needOp(")")
			return base.Tuple{"inh", left, tuples(items), neg}
		}
		p.needOp("(")
		if p.atKw("select") {
			// вложенный запрос в условии: значения его первой колонки (может ссылаться на поля внешнего запроса);
			// набор полей «(А, Б) В (ВЫБРАТЬ ...)» – строки его колонок
			p.i--
			return base.Tuple{"insub", left, p.subquery(), neg}
		}
		if len(left) > 0 && left[0] == "tuple" {
			fail()
		}
		items := p.exprList()
		p.needOp(")")
		return base.Tuple{"in", left, tuples(items), neg}
	case "between":
		lo := p.expr(40)
		p.needKw("and")
		return base.Tuple{"between", left, lo, p.expr(40), neg}
	case "like":
		pat := p.expr(40)
		var esc base.Value
		if p.kwd("escape") != "" {
			esc = p.expr(40)
		}
		return base.Tuple{"like", left, pat, esc, neg}
	case "is":
		n := p.kwd("not") != ""
		p.needKw("null")
		return base.Tuple{"isnull", left, n}
	case "refs":
		return base.Tuple{"refs", left, strings.Join(p.dotted(), ".")}
	}
	fail()
	return nil
}

func (p *qp) prefix() base.Tuple {
	x := p.peek(0)
	p.i++
	switch x.k {
	case tNum:
		return base.Tuple{"lit", base.Tuple{"num", py.ParseFloat(x.s)}}
	case tStr:
		return base.Tuple{"lit", base.Tuple{"str", x.s}}
	case tPar:
		return base.Tuple{"par", py.Lower(x.s[1:])}
	case tOp:
		if x.s == "(" {
			if p.atKw("select") {
				fail() // вложенный запрос
			}
			e := p.expr(0)
			if isOp(p.peek(0), ",") {
				// (А, Б) В (ВЫБРАТЬ ...) – набор полей, сравнивается со строками вложенного запроса
				items := []base.Tuple{e}
				for p.op(",") {
					items = append(items, p.expr(0))
				}
				p.needOp(")")
				if !p.atKw("in") && !(p.atKw("not") && p.peek(1).kw == "in") {
					fail()
				}
				return base.Tuple{"tuple", tuples(items)}
			}
			p.needOp(")")
			return p.fieldsAfter(e)
		}
		if x.s == "-" || x.s == "+" {
			e := p.expr(70)
			if x.s == "-" {
				return base.Tuple{"neg", e}
			}
			return e
		}
		fail()
	}
	if x.k != tID || qstop[x.kw] && !(base.Ext && isOp(p.peek(0), ".")) {
		fail() // (base.Ext) слово запроса перед точкой – имя: псевдоним «Итоги» ERP 2.6 (ext_kw_alias_test.go)
	}
	switch x.kw {
	case "not":
		return base.Tuple{"not", p.expr(30)}
	case "true", "false":
		return base.Tuple{"lit", base.Tuple{"bool", x.kw == "true"}}
	case "undefined":
		return base.Tuple{"lit", base.Tuple{"undef"}}
	case "null":
		return base.Tuple{"lit", base.Tuple{"null"}}
	case "case":
		return p.caseOf()
	}
	if isOp(p.peek(0), "(") {
		return p.fieldsAfter(p.call(py.Lower(x.s)))
	}
	parts := base.Tuple{x.s}
	for p.op(".") {
		if isOp(p.peek(0), "(") {
			// «Источник.ТабличнаяЧасть.(Поле КАК Имя, ...)» – вложенная выборка табличной части: значение колонки –
			// результат запроса по строкам табличной части
			p.op("(")
			cols := base.QCols{p.column()}
			for p.op(",") {
				cols = append(cols, p.column())
			}
			p.needOp(")")
			return base.Tuple{"tsel", parts, cols}
		}
		parts = append(parts, p.ident())
	}
	return base.Tuple{"path", parts}
}

// fieldsAfter – поле через точку после скобок или функции – «ВЫРАЗИТЬ(Т.Поле КАК Справочник.Имя).Реквизит» →
// ("attr", выражение, (поля)).
func (p *qp) fieldsAfter(e base.Tuple) base.Tuple {
	var names base.Tuple
	for isOp(p.peek(0), ".") && p.peek(1).k == tID {
		p.i++
		names = append(names, p.ident())
	}
	if base.Ext && names != nil && isOp(p.peek(0), ".") && isOp(p.peek(1), "(") {
		// (base.Ext) «ВЫРАЗИТЬ(Т.Ссылка КАК Документ.Имя).ТабличнаяЧасть.(Поле, ...)» – вложенная выборка табличной
		// части по ссылке, как «Т.Ссылка.ТабличнаяЧасть.(...)»; порт запрос не разбирал – результат был неизвестен
		// целиком, хотя остальные колонки известны (реквизиты документа при проведении ERP)
		if path, ok := castRefPath(e); ok {
			p.i++
			p.op("(")
			cols := base.QCols{p.column()}
			for p.op(",") {
				cols = append(cols, p.column())
			}
			p.needOp(")")
			return base.Tuple{"tsel", append(path, names...), cols}
		}
	}
	if names != nil {
		return base.Tuple{"attr", e, names}
	}
	return e
}

// castRefPath – части пути «Т.Поле» у «ВЫРАЗИТЬ(Т.Поле КАК Вид.Имя)» (копия: разбор общий).
func castRefPath(e base.Tuple) (base.Tuple, bool) {
	if len(e) != 3 || e[0] != "cast" {
		return nil, false
	}
	x, ok1 := e[1].(base.Tuple)
	t, ok2 := e[2].(base.Tuple)
	if !ok1 || !ok2 || len(x) != 2 || x[0] != "path" || len(t) == 0 || t[0] != "ref" {
		return nil, false
	}
	parts, ok := x[1].(base.Tuple)
	if !ok {
		return nil, false
	}
	return slices.Clone(parts), true
}

func (p *qp) caseOf() base.Tuple {
	var subj base.Value
	if !p.atKw("when") {
		subj = p.expr(0)
	}
	arms := base.Tuple{}
	for p.kwd("when") != "" {
		c := p.expr(0)
		p.needKw("then")
		arms = append(arms, base.Tuple{c, p.expr(0)})
	}
	var other base.Value
	if p.kwd("else") != "" {
		other = p.expr(0)
	}
	p.needKw("end")
	if len(arms) == 0 {
		fail()
	}
	return base.Tuple{"case", subj, arms, other}
}

func (p *qp) call(name string) base.Tuple {
	p.needOp("(")
	if n, ok := qfn[name]; ok {
		name = n
	}
	if qagg[name] {
		distinct := p.kwd("distinct") != ""
		var arg base.Value
		if !p.op("*") {
			arg = p.expr(0)
		}
		p.needOp(")")
		return base.Tuple{"agg", name, distinct, arg}
	}
	if name == "значение" || name == "тип" {
		path := strings.Join(p.dotted(), ".")
		p.needOp(")")
		k := "type"
		if name == "значение" {
			k = "value"
		}
		return base.Tuple{"lit", base.Tuple{k, path}}
	}
	if name == "выразить" {
		e := p.expr(0)
		p.needKw("as")
		t := p.qtype()
		p.needOp(")")
		return base.Tuple{"cast", e, t}
	}
	args := base.Tuple{}
	if !p.op(")") {
		ua, hasUA := qunitArg[name]
		for {
			if hasUA && len(args) == ua {
				u := py.Lower(p.ident())
				if v, ok := qunits[u]; ok {
					u = v
				}
				args = append(args, base.Tuple{"unit", u})
			} else {
				args = append(args, p.expr(0))
			}
			if p.op(")") {
				break
			}
			p.needOp(",")
		}
	}
	return base.Tuple{"fn", name, args}
}

// qtype – тип в ВЫРАЗИТЬ: Строка(N), Число(N, M), Дата, Булево, Справочник.Имя ...
func (p *qp) qtype() base.Tuple {
	parts := p.dotted()
	var n base.Value
	if p.op("(") {
		for !p.op(")") {
			x := p.peek(0)
			if x.k == tEOF {
				fail()
			}
			p.i++
			if x.k == tNum && n == nil {
				n = py.ToInt(py.ParseFloat(x.s))
			}
		}
	}
	low := py.Lower(parts[0])
	if kind := srcKinds[low]; RefKinds[kind] && len(parts) == 2 {
		return base.Tuple{"ref", kind, parts[1]}
	}
	if t, ok := qtypes[low]; ok && len(parts) == 1 {
		return base.Tuple{t, n}
	}
	fail()
	return nil
}

// ---------- select, select_failure, expression: разбор с кешем процесса ----------

// кеши процесса (_QCACHE, _QFAIL, _EXPRS): разбор общий – вызывающие его не меняют
var (
	qMu     sync.Mutex
	qCache  = map[string]*base.QQuery{}
	qFail   = map[string]string{}
	exMu    sync.Mutex
	exCache = map[string]base.Tuple{}
	reDotWs = pyre.MustCompile(`\s*\.\s*`, 0)
)

// qkey – ключ (stmt, tuple(strings)).
func qkey(stmt string, strs []string) string {
	var b strings.Builder
	if base.Ext {
		b.WriteByte('x') // (base.Ext) разбор зависит от режима: prefix
	}
	b.WriteString(strconv.Itoa(len(stmt)))
	b.WriteByte(':')
	b.WriteString(stmt)
	for _, s := range strs {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	return b.String()
}

// parsed – f() с _NoQuery и ValueError → ok = false (except (_NoQuery, ValueError)); прочее идёт дальше.
func parsed(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(noQuery); is {
				ok = false
				return
			}
			if e, is := r.(*py.Exc); is && e.Type == "ValueError" {
				ok = false
				return
			}
			panic(r)
		}
	}()
	f()
	return true
}

// Select – select: запрос пакета (текст после Clean, strs – тексты его строк по порядку) → разбор для исполнения по
// строкам (base.QQuery) или nil – не разбирается. Разбор общий – не менять.
func Select(stmt string, strs []string) *base.QQuery {
	key := qkey(stmt, strs)
	qMu.Lock()
	got, hit := qCache[key]
	qMu.Unlock()
	if hit {
		return got
	}
	got, where, failed := ParseSelect(stmt, strs)
	qMu.Lock()
	if failed {
		qFail[key] = where
	}
	if len(qCache) > 4000 {
		clear(qCache)
		clear(qFail)
	}
	qCache[key] = got
	qMu.Unlock()
	return got
}

// ParseSelect – разбор Select без кеша процесса: дерево (nil – не разбирается) и, если не разобран, где остановился
// разбор (слова вокруг места; "" – непонятный символ): то, что Select кладёт в кеш и SelectFailure.
func ParseSelect(stmt string, strs []string) (got *base.QQuery, where string, failed bool) {
	var p *qp
	if parsed(func() {
		p = newQP(stmt, strs)
		got = p.query()
	}) {
		return got, "", false
	}
	if p != nil {
		a, b := max(0, p.i-4), min(len(p.t), p.i+3)
		ws := []string{}
		for j := a; j < b; j++ {
			ws = append(ws, p.t[j].s)
		}
		where = reDotWs.Sub(".", strings.Join(ws, " "), 0)
	}
	return nil, where, true
}

// SelectFailure – select_failure: запрос, который Select не разобрал, → слова, на которых разбор остановился (""
// – непонятный символ); ok = false – None (разобран, не разбирался или запись ушла с очисткой кеша).
func SelectFailure(stmt string, strs []string) (string, bool) {
	qMu.Lock()
	defer qMu.Unlock()
	s, ok := qFail[qkey(stmt, strs)]
	return s, ok
}

// Expression – expression: выражение языка запросов (поле расширения запроса, «ВЫРАЗИТЬ(Т.Поле КАК
// Справочник.Имя)») → разбор, как у Select, или nil – не разбирается. Разбор общий – не менять.
func Expression(text string) base.Tuple {
	exMu.Lock()
	got, hit := exCache[text]
	exMu.Unlock()
	if hit {
		return got
	}
	ok := parsed(func() {
		var strs []string
		p := newQP(CleanStrings(text, &strs), strs)
		got = p.expr(0)
		if p.peek(0).k != tEOF {
			got = nil
		}
	})
	if !ok {
		got = nil
	}
	exMu.Lock()
	if len(exCache) > 4000 {
		clear(exCache)
	}
	exCache[text] = got
	exMu.Unlock()
	return got
}

// ResetCaches – пустые кеши процесса (стенд: результат входа не зависит от истории процесса).
func ResetCaches() {
	qMu.Lock()
	clear(qCache)
	clear(qFail)
	qMu.Unlock()
	exMu.Lock()
	clear(exCache)
	exMu.Unlock()
	stmtsMu.Lock()
	clear(stmts)
	stmtsMu.Unlock()
	sextMu.Lock()
	clear(sexts)
	sextMu.Unlock()
}

// Qs – разбор запросов для _qs_stmt (base.QsDcs).
type Qs struct{}

var _ base.QsDcs = Qs{}

func (Qs) Qmask(text string) string { return Qmask(text) }

// Select – select(statements(text)[0]) у пакета из одного запроса выбора; разбор упал (RecursionError, re.error,
// IndexError, ValueError, KeyError) – nil.
func (Qs) Select(text string) (sel *base.QQuery) {
	if e := py.Catch(func() {
		if stm := Statements(text); len(stm) == 1 && !stm[0].Drop {
			sel = Select(stm[0].Text, stm[0].Strings)
		}
	}); e != nil {
		switch e.Type {
		case "RecursionError", "error", "PatternError", "IndexError", "ValueError", "KeyError":
			return nil
		}
		panic(e)
	}
	return sel
}

func (Qs) SelectBlock(text string) (string, bool) {
	ps := QsParts(text)
	if len(ps) == 0 || ps[0].SelectBlock == nil {
		return "", false
	}
	b := ps[0].SelectBlock
	return sl(text, b.A+1, b.B), true
}

func (Qs) ExtFields(text string) *py.Dict[string, string] { return ExtFields(text) }

// QsHead – qs_head: таблица для помещения ("" – нет, как у Python) и РАЗРЕШЕННЫЕ.
func (Qs) QsHead(text string) (base.Value, base.Value) {
	into, allowed := QsHead(text)
	return into, allowed
}
