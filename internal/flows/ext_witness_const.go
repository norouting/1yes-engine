// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Перебор «при X» (witness.go) у порта не задаёт строку: условие «Если ВидОперации = "Продажа"» над переменной или
// параметром, которых исполнитель не знает, перебор решает, а допущением ядру его значение не уходит (wAssume – только
// булево, число, дата, тип, предопределённое) – ветка правки не исполняется ни в одном прогоне. И сравнение с функцией
// модуля, которая возвращает постоянное значение («Если НазваниеТаблицы = ЦеныПоКатегориям() Тогда», «Возврат
// "ЦеныПоКатегориям"»), перебор считает двумя свободными именами: «заполнено» у обоих – равны, а у ядра функция
// исполняется и с «заполнено» не совпадает. Здесь: строка – допущением (кроме тех, что ядро читает иначе: пусто,
// «заполнено», число, булево, «Вид.Имя.Элемент»), вызов такой функции без параметров – её значением в тексте модуля для
// перебора (строки на месте; функция одна и та же до и после правки).

// extAssumeStr – строка перебора → допущение ядра | wMiss: строка, которую base.Loose вернёт той же строкой.
func extAssumeStr(s string) any {
	if strings.Count(s, ".") == 2 {
		return wMiss
	}
	if v, ok := base.Loose(s).(string); !ok || v != s {
		return wMiss
	}
	return s
}

// Строка, которую ядро прочтёт иначе (код «00037», «643» – числом, «Да» – булевым), допущением не уходила: условие
// «Если Адрес.Код = "00037" Тогда» оставалось неизвестным, и ветка правки под ним сливалась с соседней – разница до и
// после правки терялась. Допущение ядру – строкой явно ({"str": ...}, rt.assumedOf); данным сценария – как раньше.

// extAssumeStrV – строка перебора → допущение ядра: строка как есть или {"str": s}; пустая – wMiss.
func extAssumeStrV(s string) any {
	if x := extAssumeStr(s); x != wMiss || s == "" {
		return x
	}
	return canon.O("str", s)
}

// extEqNil – имя сравнивают с Неопределено («Если ВыбранноеЗначение = Неопределено Тогда Возврат»): пусто перебора
// (пустая ссылка, строка, дата) – не Неопределено, а допущение ядру nil – Неопределено; такое пусто ядру не передать –
// иначе ранний выход, который перебор обошёл этим значением, у ядра срабатывает, и до правки прогон не доходит. Само
// Неопределено перебора у порта допущением не уходит вовсе – здесь уходит nil: правка «= Неопределено» видна и с той
// стороны, где имя не заполнено (нет текущей строки).
func extEqNil(hs *wHintSet) bool {
	for _, h := range hs.list() {
		if h.kind == "eq" && h.c == nil {
			return true
		}
	}
	return false
}

// extConstCalls – тексты модуля до и после правки для перебора: вызов «Имя()» функции модуля, которая только
// возвращает литерал (строка в одну строку, целое, булево) и не менялась правкой, – этим литералом.
func extConstCalls(textA, textB string) (string, string) {
	ca, cb := extConstFuncs(textA), extConstFuncs(textB)
	for k, v := range ca {
		if cb[k] != v {
			delete(ca, k)
		}
	}
	if len(ca) == 0 {
		return textA, textB
	}
	return extSubstCalls(textA, ca), extSubstCalls(textB, ca)
}

// extConstFuncs – функции модуля без параметров с телом «Возврат <литерал>»: ключ имени → литерал текстом BSL.
func extConstFuncs(text string) map[string]string {
	out := map[string]string{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil || len(ast.Params) > 0 || len(ast.Body) != 1 {
			continue
		}
		r, ok := ast.Body[0].(*bsl.Ret)
		if !ok {
			continue
		}
		c, ok := r.X.(*bsl.C)
		if !ok {
			continue
		}
		switch v := c.V.(type) {
		case string:
			if !strings.ContainsAny(v, "\n\r") {
				out[p.Key] = `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
			}
		case int64:
			out[p.Key] = strconv.FormatInt(v, 10)
		case bool:
			out[p.Key] = map[bool]string{true: "Истина", false: "Ложь"}[v]
		}
	}
	return out
}

// extSubstCalls – «Имя()» (не после точки и не в заголовке процедуры, вне строк и комментариев) → литерал.
func extSubstCalls(text string, consts map[string]string) string {
	var b strings.Builder
	inStr, prevWord := false, ""
	lineStart := true
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '\n':
			lineStart = true
			b.WriteRune(r)
			i += n
			continue
		case inStr:
			if r == '"' {
				inStr = false
			}
			b.WriteRune(r)
			i += n
		case r == '"':
			inStr = true
			b.WriteRune(r)
			i += n
		case lineStart && r == '|':
			inStr = true // продолжение многострочной строки
			b.WriteRune(r)
			i += n
		case r == '/' && strings.HasPrefix(text[i:], "//"):
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				j = len(text) - i
			}
			b.WriteString(text[i : i+j])
			i += j
		case py.IsIdentStart(r):
			j := i
			for j < len(text) {
				q, m := utf8.DecodeRuneInString(text[j:])
				if !py.IsWord(q) {
					break
				}
				j += m
			}
			word := text[i:j]
			key := py.Lower(word)
			lit, ok := consts[key]
			k := j
			for k < len(text) && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if ok && k < len(text) && text[k] == '(' && !extAfterDot(text[:i]) && !extProcHead[py.Lower(prevWord)] {
				k++
				for k < len(text) && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < len(text) && text[k] == ')' {
					b.WriteString(lit)
					i, prevWord = k+1, ""
					break
				}
			}
			b.WriteString(word)
			i, prevWord = j, word
		default:
			b.WriteRune(r)
			i += n
		}
		if r != ' ' && r != '\t' && r != '\r' {
			lineStart = false
		}
	}
	return b.String()
}

var extProcHead = map[string]bool{"функция": true, "function": true, "процедура": true, "procedure": true}

// extAfterDot – перед именем (через пробелы) точка: метод объекта, а не функция модуля.
func extAfterDot(before string) bool {
	s := strings.TrimRight(before, " \t")
	return strings.HasSuffix(s, ".")
}
