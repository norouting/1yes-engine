// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/condexpr.py
//
// Условие развилки 1Yes.Flow разбором – для схемы «И / ИЛИ»: группы «и» / «или» и части – что о каком поле сказано.
// «Не» – внутрь (законы де Моргана), сравнения одного поля – одной частью, вложенные группы того же вида – в одну. Без
// исполнения: что выполняется при значениях документа, считает страница по профилю.
//
// Часть: {k: attr | tab | opt | row | calc | answer | code, f, id?, n?, rel, v?}; группа: {op: and | or, items}.
package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Fields – поля условия: имя в коде → {t – словами, k, id?, n?} (порядок – как у словаря Python).
type Fields = *py.Dict[string, D]

// EnumTitle – синоним значения перечисления (перечисление, имя) или "" (ENUM_TITLE Python: ставит слой логики на
// время сборки); nil – по имени.
type EnumTitle func(enum, name string) string

var (
	reCTok = pyre.MustCompile(`\s*(?:(?P<str>"(?:[^"]|"")*")|(?P<num>\d+(?:\.\d+)?)|(?P<cmp><=|>=|<>|=|<|>)|(?P<p>[(),+\-*/])|`+
		`(?P<id>[A-Za-zА-Яа-яЁё_][\wЁё]*(?:\.[\wЁё]+)*))`, 0)
	reStripObj   = pyre.MustCompile(`\b(?:Форма\.)?(?:Объект|ЭтотОбъект|ThisObject)\.`, 0)
	reCEmpty     = pyre.MustCompile(`(?i)неопределено|undefined|""|'00010101'|[\wЁё.]+\.ПустаяСсылка\(\)|Дата\(1,\s*1,\s*1\)`, 0)
	reCEnum      = pyre.MustCompile(`Перечисления\.([\wЁё]+)\.([\wЁё]+)`, 0)
	reCAnswer    = pyre.MustCompile(`(?:КодВозвратаДиалога|DialogReturnCode)\.([\wЁё]+)`, 0)
	reCAnswerAny = pyre.MustCompile(`(?:КодВозвратаДиалога|DialogReturnCode)\.[\wЁё]+`, 0)
	reCTrue      = pyre.MustCompile(`(?i)истина|true`, 0)
	reCFalse     = pyre.MustCompile(`(?i)ложь|false`, 0)
	reCNum       = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	reCStr       = pyre.MustCompile(`"((?:[^"]|"")*)"`, 0)
	reCDay       = pyre.MustCompile(`(НачалоДня|КонецДня|BegOfDay|EndOfDay)\(\s*([\wЁё.]+)\s*\)`, 0)
	reCNow       = pyre.MustCompile(`(?i)(?:ТекущаяДатаСеанса|ТекущаяДата|CurrentSessionDate|CurrentDate)\(\s*\)`, 0)
	reCFilled    = pyre.MustCompile(`(?i)(?:ЗначениеЗаполнено|ValueIsFilled)\(\s*([\wЁё.]+)\s*\)`, 0)
	reCFO        = pyre.MustCompile(`(?i)(?:ПолучитьФункциональнуюОпцию|GetFunctionalOption)\(\s*"([\wЁё]+)"\s*\)`, 0)
	reCName      = pyre.MustCompile(`[\wЁё]+(?:\.[\wЁё]+)*`, 0)
	reCComment   = pyre.MustCompile(`//[^\n]*`, 0)
	reCHead      = pyre.MustCompile(`^\s*(?:ИначеЕсли|Если|ElsIf|If)\s+`, pyre.I)
	reCThen      = pyre.MustCompile(`\s+(?:Тогда|Then)\s*$`, pyre.I)
)

// flip – _FLIP: обратное отношение.
var flip = map[string]string{"да": "нет", "нет": "да", "пусто": "заполнено", "заполнено": "пусто", "=": "≠", "≠": "=",
	"<": "≥", "≥": "<", ">": "≤", "≤": ">"}

// ccmpKeys, ccmp – _CMP: оператор кода → отношение (порядок ключей – как в Python).
var (
	ccmpKeys = []string{"=", "<>", "<", ">", "<=", ">="}
	ccmp     = map[string]string{"=": "=", "<>": "≠", "<": "<", ">": ">", "<=": "≤", ">=": "≥"}
)

// answers – _ANSWER: ответ на вопрос (КодВозвратаДиалога) словами кнопки.
var answers = map[string]string{"yes": "Да", "no": "Нет", "ok": "ОК", "cancel": "Отмена", "abort": "Прервать",
	"retry": "Повторить", "ignore": "Пропустить", "timeout": "Таймаут"}

type ctok struct {
	kind, text string // kind "" – конец (None)
	start, end int
}

// ctokens – _tokens: текст условия → токены; что не разобрать – ok=false.
func ctokens(src string) ([]ctok, bool) {
	var out []ctok
	for i := 0; i < len(src); {
		if py.Strip(src[i:]) == "" {
			break
		}
		m := reCTok.MatchAt(src, i)
		if m == nil {
			return nil, false
		}
		kind := m.LastGroup()
		g, _ := reCTok.GroupIndex(kind)
		out = append(out, ctok{kind, m.Group(g), m.Start(g), m.End(0)})
		i = m.End(0)
	}
	return out, true
}

// cnode – узел разбора: or / and (items), not (x), cmp (l, op?, r).
type cnode struct {
	t        string
	items    []*cnode
	x        *cnode
	l, op, r string
	hasOp    bool
}

// cValueError – ValueError разбора (ловят neg и parse_n).
type cValueError struct{}

type cparser struct {
	src string
	t   []ctok
	i   int
}

func (p *cparser) peek(k int) ctok {
	if p.i+k < len(p.t) {
		return p.t[p.i+k]
	}
	return ctok{"", "", len(p.src), len(p.src)}
}

func (p *cparser) word() string {
	if t := p.peek(0); t.kind == "id" {
		return py.Lower(t.text)
	}
	return "\x00"
}

func (p *cparser) take() ctok {
	t := p.peek(0)
	p.i++
	return t
}

func (p *cparser) expr() *cnode {
	items := []*cnode{p.conj()}
	for w := p.word(); w == "или" || w == "or"; w = p.word() {
		p.take()
		items = append(items, p.conj())
	}
	if len(items) == 1 {
		return items[0]
	}
	return &cnode{t: "or", items: items}
}

func (p *cparser) conj() *cnode {
	items := []*cnode{p.neg()}
	for w := p.word(); w == "и" || w == "and"; w = p.word() {
		p.take()
		items = append(items, p.neg())
	}
	if len(items) == 1 {
		return items[0]
	}
	return &cnode{t: "and", items: items}
}

func (p *cparser) neg() *cnode {
	if w := p.word(); w == "не" || w == "not" {
		p.take()
		return &cnode{t: "not", x: p.neg()}
	}
	if pk := p.peek(0); pk.text == "(" && pk.kind == "p" {
		// скобка – группа условий, если за ней не сравнение («(А + Б) > 0» – операнд)
		save := p.i
		if inner := p.group(); inner != nil {
			return inner
		}
		p.i = save
	}
	return p.atom()
}

func (p *cparser) group() (out *cnode) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(cValueError); !ok {
				panic(r)
			}
			out = nil
		}
	}()
	p.take()
	inner := p.expr()
	if p.peek(0).text == ")" {
		p.take()
		if p.peek(0).kind != "cmp" {
			return inner
		}
	}
	return nil
}

// operand – операнд текстом кода как есть: имя, вызов со скобками, значение; арифметика – целиком.
func (p *cparser) operand() string {
	start := p.peek(0).start
	p.term()
	for pk := p.peek(0); pk.kind == "p" && strings.Contains("+-*/", pk.text); pk = p.peek(0) {
		p.take()
		p.term()
	}
	return py.Strip(p.src[start:p.t[p.i-1].end])
}

// skip – скобки до парной закрывающей (открывающая уже взята); не закрылась – ошибка.
func (p *cparser) skip() {
	depth := 1
	for depth != 0 && p.peek(0).kind != "" {
		t := p.take()
		if t.kind == "p" && t.text == "(" {
			depth++
		}
		if t.kind == "p" && t.text == ")" {
			depth--
		}
	}
	if depth != 0 {
		panic(cValueError{})
	}
}

func (p *cparser) term() {
	t := p.take()
	if t.kind == "p" && t.text == "(" {
		p.skip()
		return
	}
	if t.kind == "p" && t.text == "-" {
		p.term()
		return
	}
	if t.kind != "id" && t.kind != "str" && t.kind != "num" {
		panic(cValueError{})
	}
	if pk := p.peek(0); t.kind == "id" && pk.kind == "p" && pk.text == "(" {
		p.take()
		p.skip()
	}
}

func (p *cparser) atom() *cnode {
	left := p.operand()
	if p.peek(0).kind == "cmp" {
		op := ccmp[p.take().text]
		return &cnode{t: "cmp", l: left, op: op, hasOp: true, r: p.operand()}
	}
	return &cnode{t: "cmp", l: left}
}

func stripObj(s string) string { return reStripObj.Sub("", s, 0) }

// EnumValue – enum_value: значение перечисления синонимом, как его показывает 1С; синонима нет – имя словами.
func EnumValue(et EnumTitle, enum, name string) string {
	if et != nil {
		if v := et(enum, name); v != "" {
			return v
		}
	}
	return source.Humanize(name)
}

// must – d[k]: нет ключа – KeyError.
func must(d any, k string) any {
	if x, ok := d.(D); ok {
		if v, ok := x.Get(k); ok {
			return v
		}
		py.Throw("KeyError", py.ReprStr(k))
	}
	if x, ok := d.(canon.Obj); ok {
		for _, kv := range x {
			if kv.K == k {
				return kv.V
			}
		}
		py.Throw("KeyError", py.ReprStr(k))
	}
	py.Throw("TypeError", "'"+typeName(d)+"' object is not subscriptable")
	return nil
}

func cfield(name string, fields Fields) D {
	f, _ := fields.Get(name)
	if !truthy(f) {
		return nil
	}
	out := newD("k", must(f, "k"), "f", must(f, "t"))
	if id := jget(f, "id"); truthy(id) {
		out.Set("id", id)
	}
	if n := jget(f, "n"); truthy(n) {
		out.Set("n", n)
	}
	return out
}

// cvalue – _value: правый операнд словами; пустое значение – ok=false; не прочесть – код как есть.
func cvalue(raw string, fields Fields, et EnumTitle) (any, bool) {
	s := py.Strip(stripObj(raw))
	if reCEmpty.FullMatch(s) != nil {
		return nil, false
	}
	if m := reCEnum.FullMatch(s); m != nil {
		return "«" + EnumValue(et, m.Group(1), m.Group(2)) + "»", true
	}
	if m := reCAnswer.FullMatch(s); m != nil {
		a, ok := answers[py.Lower(m.Group(1))]
		if !ok {
			a = m.Group(1)
		}
		return "«" + a + "»", true
	}
	if reCTrue.FullMatch(s) != nil {
		return "да", true
	}
	if reCFalse.FullMatch(s) != nil {
		return "нет", true
	}
	if reCNum.FullMatch(s) != nil {
		return s, true
	}
	if m := reCStr.FullMatch(s); m != nil {
		return "«" + m.Group(1) + "»", true
	}
	if f, ok := fields.Get(s); ok {
		return must(f, "t"), true
	}
	if m := reCDay.FullMatch(s); m != nil {
		if f, ok := fields.Get(stripObj(m.Group(2))); ok {
			w := "конец"
			if m.Group(1) == "НачалоДня" || m.Group(1) == "BegOfDay" {
				w = "начало"
			}
			return w + " дня " + pyFormat(must(f, "t")), true
		}
	}
	if reCNow.FullMatch(s) != nil {
		return "текущая дата", true
	}
	return py.Strip(raw), true
}

// catom – _atom: сравнение или значение само по себе → часть.
func catom(n *cnode, fields Fields, et EnumTitle) D {
	left := py.Strip(stripObj(n.l))
	op := n.op
	code := newD("k", "code", "f", n.l)
	if n.hasOp {
		inv := ""
		for _, k := range ccmpKeys {
			if ccmp[k] == op {
				inv = k
				break
			}
		}
		code.Set("f", n.l+" "+inv+" "+n.r)
	}
	if m := reCFilled.FullMatch(left); m != nil && !n.hasOp {
		if f := cfield(stripObj(m.Group(1)), fields); f != nil {
			return withKV(f, "rel", "заполнено")
		}
		return code
	}
	var leftF D
	if m := reCFO.FullMatch(left); m != nil {
		o := m.Group(1)
		f := cfield(o, fields)
		if f == nil {
			f = newD("k", "opt", "f", source.Humanize(o), "n", o)
		}
		f.Set("k", "opt")
		if !n.hasOp {
			return withKV(f, "rel", "да")
		}
		leftF = f
	} else {
		leftF = cfield(left, fields)
	}
	if reCAnswerAny.FullMatch(stripObj(n.r)) != nil {
		leftF = newD("k", "answer", "f", "Ответ")
	}
	if leftF == nil && reCName.FullMatch(py.Strip(n.l)) != nil {
		// имя, которое словами не прочесть (свойство другого объекта, переменная), – полем кодом
		leftF = newD("k", "code", "f", py.Strip(n.l))
	}
	if leftF == nil {
		return code
	}
	if !n.hasOp {
		return withKV(leftF, "rel", "да")
	}
	v, ok := cvalue(n.r, fields, et)
	if !ok && (op == "=" || op == "≠") {
		rel := "заполнено"
		if op == "=" {
			rel = "пусто"
		}
		return withKV(leftF, "rel", rel)
	}
	if vs, _ := v.(string); ok && (vs == "да" || vs == "нет") && (op == "=" || op == "≠") {
		rel := vs
		if op != "=" {
			rel = flip[vs]
		}
		return withKV(leftF, "rel", rel)
	}
	if !ok {
		return code
	}
	return withKV(leftF, "rel", op, "v", []any{v})
}

// withKV – {**d, k: v, ...}: копия словаря с ключами (есть – значение на прежнем месте).
func withKV(d D, kv ...any) D {
	out := d.Copy()
	for i := 0; i < len(kv); i += 2 {
		out.Set(kv[i].(string), kv[i+1])
	}
	return out
}

func ckey(a D) string {
	return string(canon.Append(nil, []any{must(a, "k"), must(a, "f"), jget(a, "id"), jget(a, "n")}))
}

// inList – x in list: равенство значений JSON.
func inList(xs []any, x any) bool {
	k := string(canon.Append(nil, ToObj(x)))
	for _, y := range xs {
		if string(canon.Append(nil, ToObj(y))) == k {
			return true
		}
	}
	return false
}

func cnorm(n *cnode, fields Fields, neg bool, et EnumTitle) D {
	switch n.t {
	case "not":
		return cnorm(n.x, fields, !neg, et)
	case "and", "or":
		op := n.t
		if neg {
			op = map[string]string{"and": "or", "or": "and"}[op]
		}
		var items []D
		for _, x := range n.items {
			nn := cnorm(x, fields, neg, et)
			if isStr(jget(nn, "op"), op) {
				for _, it := range jlist(jget(nn, "items")) {
					items = append(items, it.(D))
				}
			} else {
				items = append(items, nn)
			}
		}
		// сравнения одного поля – одной частью: «или» – «=», «и» – «≠»
		rel := "≠"
		if op == "or" {
			rel = "="
		}
		var merged []D
		for _, a := range items {
			var prev D
			for _, m := range merged {
				if !m.Has("op") && !a.Has("op") && isStr(jget(m, "rel"), rel) && isStr(jget(a, "rel"), rel) &&
					ckey(m) == ckey(a) {
					prev = m
					break
				}
			}
			if prev != nil {
				pv := jlist(must(prev, "v"))
				out := slices.Clone(pv)
				for _, v := range jlist(must(a, "v")) {
					if !inList(pv, v) {
						out = append(out, v)
					}
				}
				prev.Set("v", out)
			} else {
				merged = append(merged, a.Copy())
			}
		}
		if len(merged) == 1 {
			return merged[0]
		}
		return newD("op", op, "items", dList(merged))
	}
	a := catom(n, fields, et)
	if neg {
		if !a.Has("rel") {
			f := pyStr(must(a, "f"))
			if strings.HasPrefix(py.Lower(f), "не ") {
				f = py.Strip(py.Slice(f, 3, py.Len(f)))
			} else {
				f = "не " + f
			}
			a = withKV(a, "f", f)
		} else {
			r := pyStr(must(a, "rel"))
			nr, ok := flip[r]
			if !ok {
				py.Throw("KeyError", py.ReprStr(r))
			}
			a = withKV(a, "rel", nr)
		}
	}
	return a
}

func dList(xs []D) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// CondParse – parse: текст условия («Если ... Тогда») и поля → группа или часть; не разобрать – nil.
func CondParse(src string, fields Fields, et EnumTitle) D {
	d, _ := CondParseN(src, fields, et)
	return d
}

func ccount(n *cnode) int {
	switch {
	case n.items != nil:
		s := 0
		for _, x := range n.items {
			s += ccount(x)
		}
		return s
	case n.x != nil:
		return ccount(n.x)
	}
	return 1
}

// CondParseN – parse_n: то же и сколько сравнений в условии до склейки; не разобрать – (nil, 0).
func CondParseN(src string, fields Fields, et EnumTitle) (D, int) {
	s := reCComment.Sub("", src, 0)
	s = reCHead.Sub("", s, 0)
	s = reCThen.Sub("", py.Strip(s), 0)
	toks, ok := ctokens(s)
	if !ok || len(toks) == 0 {
		return nil, 0
	}
	p := &cparser{src: s, t: toks}
	tree := func() (tree *cnode) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(cValueError); !ok {
					panic(r)
				}
				tree = nil
			}
		}()
		return p.expr()
	}()
	if tree == nil || p.i != len(toks) {
		return nil, 0
	}
	return cnorm(tree, fields, false, et), ccount(tree)
}

// CondSize – size: сколько частей в условии.
func CondSize(expr any) int {
	if !truthy(expr) {
		return 0
	}
	if pyIn("op", expr) {
		s := 0
		for _, x := range jlist(must(expr, "items")) {
			s += CondSize(x)
		}
		return s
	}
	return 1
}
