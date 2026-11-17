// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
package dcs

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ParamPrefix – PARAM_PREFIX: параметр схемы в выражении встроенного языка (&Имя → переменная).
const ParamPrefix = "ПараметрКомпоновки__"

// _DX_KW: ключевые слова языка выражений компоновки → каноническое имя
var dxKw = map[string]string{"выбор": "case", "case": "case", "когда": "when", "when": "when", "тогда": "then",
	"then": "then", "иначе": "else", "else": "else", "конец": "end", "end": "end", "есть": "is", "is": "is",
	"null": "null", "не": "not", "not": "not", "и": "and", "and": "and", "или": "or", "or": "or", "в": "in",
	"in": "in", "подобно": "like", "like": "like", "между": "between", "between": "between", "значение": "value",
	"value": "value", "типзначения": "valuetype", "valuetype": "valuetype", "датавремя": "datetime",
	"datetime": "datetime"}

var dxAgg = set("сумма", "sum", "количество", "count", "максимум", "max", "минимум", "min", "среднее", "avg")

// _DX_FN: функции языка выражений компоновки, которых нет во встроенном языке (имя → каноническое)
var dxFn = map[string]string{"естьnull": "естьnull", "isnull": "естьnull", "началопериода": "началопериода",
	"beginofperiod": "началопериода", "конецпериода": "конецпериода", "endofperiod": "конецпериода",
	"выразить": "выразить", "cast": "выразить", "добавитькдате": "добавитькдате", "dateadd": "добавитькдате",
	"подстрока": "подстрока", "substring": "подстрока"}

// _DX_UNIT: единица периода строкой («Месяц») → окончание функций встроенного языка НачалоМесяца / КонецМесяца
var dxUnit = map[string]string{"год": "Года", "year": "Года", "квартал": "Квартала", "quarter": "Квартала",
	"месяц": "Месяца", "month": "Месяца", "неделя": "Недели", "week": "Недели", "день": "Дня", "day": "Дня",
	"час": "Часа", "hour": "Часа", "минута": "Минуты", "minute": "Минуты"}

// _DX_ADD: единица периода → (месяцы "m" | секунды "s", сколько в ней)
type dxAddT struct {
	how string
	n   int
}

var dxAdd = map[string]dxAddT{"год": {"m", 12}, "year": {"m", 12}, "квартал": {"m", 3}, "quarter": {"m", 3},
	"месяц": {"m", 1}, "month": {"m", 1}, "неделя": {"s", 604800}, "week": {"s", 604800}, "день": {"s", 86400},
	"day": {"s", 86400}, "час": {"s", 3600}, "hour": {"s", 3600}, "минута": {"s", 60}, "minute": {"s", 60},
	"секунда": {"s", 1}, "second": {"s", 1}}

var reUnitStr = pyre.MustCompile(`"(\w+)"`, 0)

// noExpr – _NoExpr: выражение не переводится.
type noExpr struct{}

func noX() { panic(noExpr{}) }

type dxp struct {
	toks []tok
	pos  int
}

func (d *dxp) peek() tok {
	if d.pos < len(d.toks) {
		return d.toks[d.pos]
	}
	return tokEOF
}

// stop – kw in stops or (k == "op" and s in stops).
func stop(x tok, stops []string) bool {
	for _, s := range stops {
		if x.kw != "" && x.kw == s || x.k == tOp && x.s == s {
			return true
		}
	}
	return false
}

// seq – токены до стоп-слова верхнего уровня (в скобках – свои) → текст.
func (d *dxp) seq(stops []string) string {
	var out []string
	depth := 0
	for {
		x := d.peek()
		k, s, kw := x.k, x.s, x.kw
		if k == tEOF {
			if depth != 0 {
				noX()
			}
			return strings.Join(out, " ")
		}
		if depth == 0 && stop(x, stops) {
			return strings.Join(out, " ")
		}
		d.pos++
		low := ""
		if k == tID {
			low = py.Lower(s)
		}
		switch {
		case k == tOp && s == "(":
			depth++
			out = append(out, s)
		case k == tOp && s == ")":
			depth--
			if depth < 0 {
				noX()
			}
			out = append(out, s)
		case kw == "case":
			out = append(out, d.caseOf())
		case kw == "in" || kw == "like" || kw == "between":
			noX()
		case kw == "is":
			neg := d.peek().kw == "not"
			if neg {
				d.pos++
			}
			if d.peek().kw != "null" {
				noX()
			}
			d.pos++
			if neg {
				out = append(out, "<> NULL")
			} else {
				out = append(out, "= NULL")
			}
		case kw == "null":
			out = append(out, "NULL")
		case kw == "and":
			out = append(out, "И")
		case kw == "or":
			out = append(out, "ИЛИ")
		case kw == "not":
			out = append(out, "НЕ")
		case kw == "valuetype":
			out = append(out, "ТипЗнч")
		case kw == "datetime":
			out = append(out, "Дата")
		case kw == "value" && d.peek().s == "(":
			d.pos++
			var parts []string
			for d.peek().k != tEOF && d.peek().s != ")" {
				parts = append(parts, d.toks[d.pos].s)
				d.pos++
			}
			if d.peek().s != ")" {
				noX()
			}
			d.pos++
			out = append(out, `ПредопределенноеЗначение("`+strings.Join(parts, "")+`")`)
		case k == tID && dxAgg[low] && d.peek().s == "(":
			noX() // агрегатная функция – не выражение записи
		case k == tID && (low == "представление" || low == "presentation") && d.peek().s == "(":
			out = append(out, "Строка") // Представление(x) компоновки – строковое представление значения
		case k == tID && dxFn[low] != "" && d.peek().s == "(" && (len(out) < 1 || out[len(out)-1] != "."):
			out = append(out, d.fn(dxFn[low]))
		case k == tPar:
			out = append(out, ParamPrefix+s[1:])
		case kw == "when" || kw == "then" || kw == "else" || kw == "end":
			noX()
		default:
			out = append(out, s)
		}
	}
}

func (d *dxp) caseOf() string {
	subj, hasSubj := "", false
	if d.peek().kw != "when" {
		subj, hasSubj = d.seq([]string{"when"}), true
	}
	type arm struct{ c, v string }
	var arms []arm
	other := "NULL"
	for d.peek().kw == "when" {
		d.pos++
		c := d.seq([]string{"then"})
		d.pos++
		v := d.seq([]string{"when", "else", "end"})
		if hasSubj {
			c = "(" + subj + ") = (" + c + ")"
		}
		arms = append(arms, arm{c, v})
	}
	if d.peek().kw == "else" {
		d.pos++
		other = d.seq([]string{"end"})
	}
	if d.peek().kw != "end" || len(arms) == 0 {
		noX()
	}
	d.pos++
	out := other
	for i := len(arms) - 1; i >= 0; i-- {
		out = "?(" + arms[i].c + ", " + arms[i].v + ", " + out + ")"
	}
	return out
}

// unit – единица периода строкой «"Месяц"» → в нижнем регистре; иначе "".
func unit(a string) string {
	if m := reUnitStr.FullMatch(py.Strip(a)); m != nil {
		return py.Lower(m.Group(1))
	}
	return ""
}

// fn – функция языка компоновки → выражение встроенного языка: ЕСТЬNULL(а, б) → ?(а = NULL, б, а),
// НАЧАЛОПЕРИОДА(x, "Месяц") → НачалоМесяца(x) (КОНЕЦПЕРИОДА – Конец...), ВЫРАЗИТЬ(x, "Тип") → x,
// ДОБАВИТЬКДАТЕ(x, "Месяц", n) → ДобавитьМесяц(x, n) (дни и меньше – секундами), ПОДСТРОКА → Сред; единица периода не
// строкой или без функции во встроенном языке (декада, полугодие) – не переводится.
func (d *dxp) fn(name string) string {
	d.pos++ // «(»
	var args []string
	for {
		args = append(args, d.seq([]string{",", ")"}))
		s := d.peek().s
		d.pos++
		if s == ")" {
			break
		}
		if s != "," {
			noX()
		}
	}
	switch {
	case name == "естьnull" && len(args) == 2:
		return "?((" + args[0] + ") = NULL, " + args[1] + ", " + args[0] + ")"
	case (name == "началопериода" || name == "конецпериода") && len(args) == 2 && dxUnit[unit(args[1])] != "":
		head := "Конец"
		if name == "началопериода" {
			head = "Начало"
		}
		return head + dxUnit[unit(args[1])] + "(" + args[0] + ")"
	case name == "выразить" && len(args) == 2:
		return "(" + args[0] + ")"
	case name == "добавитькдате" && len(args) == 3 && dxAdd[unit(args[1])].how != "":
		a := dxAdd[unit(args[1])]
		n := strconv.Itoa(a.n)
		if a.how == "m" {
			return "ДобавитьМесяц(" + args[0] + ", (" + args[2] + ") * " + n + ")"
		}
		return "(" + args[0] + ") + (" + args[2] + ") * " + n
	case name == "подстрока" && len(args) == 3:
		return "Сред(" + args[0] + ", " + args[1] + ", " + args[2] + ")"
	}
	noX()
	return ""
}

// BslExpr – bsl_expr: выражение языка компоновки → выражение встроенного языка или ok = false – не переводится (В
// (...), ПОДОБНО, МЕЖДУ, агрегатные функции). Представление(x) → Строка(x). ВЫБОР КОГДА ... ТОГДА ... ИНАЧЕ ... КОНЕЦ → ?(...,
// ..., ...) (без ИНАЧЕ – NULL), ВЫБОР Выражение КОГДА Значение ... – сравнение с ним, ЕСТЬ [НЕ] NULL → = NULL / <> NULL,
// ТипЗначения → ТипЗнч, ЗНАЧЕНИЕ(Вид.Имя.Значение) → ПредопределенноеЗначение("Вид.Имя.Значение"), ДАТАВРЕМЯ → Дата,
// &Параметр → переменная ParamPrefix + Имя; функции компоновки, которых нет во встроенном языке, – их выражением (fn);
// функция общего модуля – вызов, как есть.
func BslExpr(text string) (got string, ok bool) {
	toks, whole := lex(text, true, dxKw)
	if !whole {
		return "", false // непонятный символ
	}
	d := &dxp{toks: toks}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, is := r.(noExpr); !is {
					panic(r)
				}
				ok = false
			}
		}()
		got, ok = d.seq(nil), true
	}()
	if !ok || d.pos != len(toks) || got == "" {
		return "", false
	}
	return got, true
}
