// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Тексты платформы (CheckConfig 1С 8.3.27 с /Lru, пробы cprobe45–47 и cprobe50, 01.11).
const (
	LabelWant    = "Ожидается метка"
	NumConstWant = "Ожидается числовая константа"
	NumBad       = "Неправильная константа типа Число"
	WantSemi     = "Ожидается символ ';'"
	WantColon    = "Ожидается символ ':'"
)

// extKw – ключевое слово на i (не имя после «.» и «~»: «Структура.Истина», метка «~Возврат:»).
func extKw(toks []bsl.Token, i int, keys ...string) bool {
	if i < 0 || i >= len(toks) || toks[i].Kind != bsl.KKw || i > 0 && (extOp(toks, i-1, ".") || extOp(toks, i-1, "~")) {
		return false
	}
	for _, k := range keys {
		if toks[i].Key == k {
			return true
		}
	}
	return false
}

func extOp(toks []bsl.Token, i int, op string) bool {
	return i >= 0 && i < len(toks) && toks[i].Kind == bsl.KOp && toks[i].Text == op
}

// extOperandEnd – на i кончается операнд: имя, константа, «)», «]» – знак за ним бинарный.
func extOperandEnd(toks []bsl.Token, i int) bool {
	if i < 0 {
		return false
	}
	switch t := toks[i]; t.Kind {
	case bsl.KID, bsl.KNum, bsl.KStr, bsl.KDate:
		return true
	case bsl.KOp:
		return t.Text == ")" || t.Text == "]"
	case bsl.KKw: // Истина, Неопределено ...; слово после точки – имя
		return extKw(toks, i, "true", "false", "undefined", "null") || !extKw(toks, i, t.Key)
	}
	return false
}

// extBinary – на i бинарный оператор (знак, сравнение, И, Или; «=» присваивания – нет).
func extBinary(toks []bsl.Token, i int, assign map[int]bool) bool {
	if extKw(toks, i, "and", "or") {
		return true
	}
	if i < 0 || toks[i].Kind != bsl.KOp || assign[i] {
		return false
	}
	switch toks[i].Text {
	case "+", "-", "*", "/", "%", "<", ">", "=", "<=", ">=", "<>":
		return true
	}
	return false
}

// extUnary – на i унарный оператор: «-», «+» не за операндом или «Не»; sign – знак.
func extUnary(toks []bsl.Token, i int) (ok, sign bool) {
	if extOp(toks, i, "-") || extOp(toks, i, "+") {
		return !extOperandEnd(toks, i-1), true
	}
	return extKw(toks, i, "not"), false
}

// extOpen – индекс «(», которую закрывает «)» на i (-1 – нет).
func extOpen(toks []bsl.Token, i int) int {
	for depth := 0; i >= 0; i-- {
		switch {
		case extOp(toks, i, ")"):
			depth++
		case extOp(toks, i, "("):
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// extExecute – имя Выполнить (Execute) на i: у 1С это оператор с одним выражением, а не функция и не переменная.
func extExecute(toks []bsl.Token, i int) bool {
	return i >= 0 && i < len(toks) && toks[i].Kind == bsl.KID && (toks[i].Key == "выполнить" || toks[i].Key == "execute") &&
		!extOp(toks, i-1, ".") && !extOp(toks, i-1, "~")
}

// extExprErr – ошибка разбора выражения у токена i тела процедуры, которую разбор порта пропускает (CheckConfig 8.3.27,
// пробы cprobe45–47 – 01.11); start – начинается ли с j оператор, assign – индексы «=» присваивания (и «Для А =»):
//   - унарные подряд («- -», «+ -», «Не Не», «-Не»; «Не -» можно, «Б - - В» – бинарный и унарный): в начале выражения
//     (за «=» присваивания, «,», «[», «(» вызова и ?(), ключевым словом) – «Ожидается выражение», за бинарным и «(»
//     скобок – «Ошибка в выражении», за ВызватьИсключение – как без аргументов;
//   - «Перейти» без «~» – «Ожидается метка»;
//   - «(» за «)» и «]» (Ф()(), Список[0](), ?()()), «[» за ?() и встроенной функцией (Строка(1)[0]; за функцией
//     платформы и методом – можно), «(», «[», «.» за константой («"а".Длина», Истина.А, Null[0]) – «Неопознанный оператор»;
//   - Выполнить: оператор с присваиванием, индексом или точкой («Выполнить = 1») и в выражении – «Ожидается выражение»
//     (за «(» – «Неопознанный оператор»); «Выполнить(А, Б)» – «Ожидается символ ')'», «Выполнить()» и «Выполнить(, А)» –
//     «Ошибка в выражении».
//
// Пара токенов из разных веток #Если – не судим; unary – индекс последнего унарного, о котором уже сказано (цепочка –
// одной ошибкой).
func extExprErr(toks []bsl.Token, i int, start func(int) bool, assign map[int]bool, branch func(int) string,
	unary *int) string {
	x := toks[i]
	same := i > 0 && branch(toks[i-1].Line) == branch(x.Line)
	if u2, s2 := extUnary(toks, i); u2 && same && *unary != i-1 {
		if u1, s1 := extUnary(toks, i-1); u1 && (s1 && (s2 || x.Key == "not") || !s1 && !s2) {
			*unary = i
			c := i - 1
			for c > 0 {
				if u, _ := extUnary(toks, c-1); !u {
					break
				}
				c--
			}
			if start(c) {
				return "" // «- Б» оператором – extStmtErr
			}
			p := c - 1
			switch {
			case extKw(toks, p, "raise"):
				return RaiseOut
			case extOp(toks, p, "(") && extGroup(toks, p), extBinary(toks, p, assign):
				return ExprErr
			}
			return ExprWant
		}
	}
	switch {
	case extKw(toks, i, "goto") && !extOp(toks, i+1, "~"):
		return LabelWant
	case !same:
	case extOp(toks, i, "(") && (extOp(toks, i-1, ")") || extOp(toks, i-1, "]")):
		return UnknownOp
	case extOp(toks, i, "[") && extOp(toks, i-1, ")"):
		if o := extOpen(toks, i-1); o > 0 && (extOp(toks, o-1, "?") ||
			toks[o-1].Kind == bsl.KID && extBuiltinFuncs[toks[o-1].Key] && !extOp(toks, o-2, ".")) {
			return UnknownOp
		}
	case (extOp(toks, i, "(") || extOp(toks, i, "[") || extOp(toks, i, ".")) && !start(i-1) &&
		(toks[i-1].Kind == bsl.KStr || toks[i-1].Kind == bsl.KDate || toks[i-1].Kind == bsl.KNum && x.Text != "." ||
			extKw(toks, i-1, "true", "false", "undefined", "null")):
		return UnknownOp
	case extExecute(toks, i) && start(i):
		switch {
		case extOp(toks, i+1, "=") || extOp(toks, i+1, "[") || extOp(toks, i+1, "."):
			return ExprWant
		case extOp(toks, i+1, "("):
			if extOp(toks, i+2, ")") || extOp(toks, i+2, ",") {
				return ExprErr
			}
			for j, depth := i+2, 0; j < len(toks); j++ {
				switch {
				case extOp(toks, j, "(") || extOp(toks, j, "["):
					depth++
				case extOp(toks, j, ")") || extOp(toks, j, "]"):
					if depth--; depth < 0 {
						return ""
					}
				case depth == 0 && extOp(toks, j, ","):
					return WantParen
				}
			}
		}
	case extExecute(toks, i):
		if extOp(toks, i-1, "(") {
			return UnknownOp
		}
		return ExprWant
	}
	return ""
}

// extDefaultErr – ошибка значения параметра по умолчанию с i (CheckConfig 8.3.27, пробы cprobe39, cprobe45–46): нужна
// константа – число (со знаком), строка (соседние 1С склеивает), дата, Истина, Ложь, Неопределено, Null (со знаком – тоже)
// – и за ней «,» или «)»; скобка, имя, выражение – «Ожидается константа ...», знак у строки и даты – «Ожидается
// числовая константа», константа с продолжением – «Ожидается символ ')'».
func extDefaultErr(toks []bsl.Token, i int) string {
	if i >= len(toks) {
		return ""
	}
	if extOp(toks, i, "-") || extOp(toks, i, "+") {
		switch {
		case i+1 < len(toks) && (toks[i+1].Kind == bsl.KStr || toks[i+1].Kind == bsl.KDate):
			return NumConstWant
		case i+1 < len(toks) && toks[i+1].Kind == bsl.KNum,
			extKw(toks, i+1, "true", "false", "undefined", "null"):
			i++
		default:
			return ParamConst
		}
	} else if toks[i].Kind == bsl.KStr {
		for i+1 < len(toks) && toks[i+1].Kind == bsl.KStr {
			i++
		}
	}
	t := toks[i]
	switch {
	case !(t.Kind == bsl.KNum || t.Kind == bsl.KStr || t.Kind == bsl.KDate ||
		extKw(toks, i, "true", "false", "undefined", "null")):
		return ParamConst
	case extOp(toks, i+1, ",") || extOp(toks, i+1, ")"):
		return ""
	}
	return WantParen // «А = 1 + 1», «А = Истина И Ложь» – cprobe39
}

// extAmpLines – строки текста (с 1) с «&» после кода вне строки и комментария и текст ошибки 1С: лексер порта
// отбрасывает строку от «&» до конца, а 1С за операндом («А = "а" & "б"», «А = 1 & 2») – «Неопознанный оператор», на
// месте операнда («А = &П», за знаком, скобкой, Возврат, Не ...) – «Ожидается выражение» (cprobe45, 47, cprobe39).
// Строковый литерал на несколько строк – по состоянию с прошлой строки (строка комментария внутри него – тоже его); «&»
// в тексте запроса («&Параметр») – внутри строки.
func extAmpLines(lines []string) map[int]string {
	out := map[int]string{}
	str := false
	for n, ln := range lines {
		if str && strings.HasPrefix(strings.TrimLeft(ln, " \t"), "//") {
			continue
		}
		code := false
	scan:
		for i := 0; i < len(ln); i++ {
			c := ln[i]
			switch {
			case str:
				if c == '"' {
					if i+1 < len(ln) && ln[i+1] == '"' {
						i++
					} else {
						str, code = false, true
					}
				}
			case c == '"':
				str, code = true, true
			case c == '/' && i+1 < len(ln) && ln[i+1] == '/':
				break scan
			case c == '&':
				if code {
					out[n+1] = extAmpText(strings.TrimRight(ln[:i], " \t"))
				}
				break scan
			case c != ' ' && c != '\t' && c != '\r':
				code = true
			}
		}
	}
	return out
}

// extAmpOperand – ключевые слова, за которыми ждут выражение.
var extAmpOperand = procWords(`возврат return не not и and или or если if иначеесли elsif пока while по to
	вызватьисключение raise ждать await`)

// extAmpText – текст ошибки «&» за кодом before (без пробелов на конце): за операндом – «Неопознанный оператор», на
// месте операнда – «Ожидается выражение».
func extAmpText(before string) string {
	r, _ := utf8.DecodeLastRuneInString(before)
	switch {
	case r == '"' || r == ')' || r == ']' || r == '\'':
		return UnknownOp
	case py.IsWord(r):
		w := strings.TrimRightFunc(before, py.IsWord)
		if extAmpOperand[py.Lower(before[len(w):])] {
			return ExprWant
		}
		return UnknownOp
	}
	return ExprWant
}

// extTildeSpace – в строке кода за «~» вне строкового литерала и комментария пробел: метку и переход 1С пишет слитно
// («~ М:» – «Ожидается символ ':'», «Перейти ~ М;» – «Ожидается символ ';'», CheckConfig 8.3.27, пробы cprobe46 и
// cprobe50), а лексер порта даёт те же токены. Строка продолжения литерала («|...») – внутри него.
func extTildeSpace(ln string) bool {
	s := strings.TrimLeft(ln, " \t")
	str := strings.HasPrefix(s, "|")
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			str = !str
		case str:
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			return false
		case c == '~' && i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\t'):
			return true
		}
	}
	return false
}
