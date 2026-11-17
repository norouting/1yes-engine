// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Список констант процедуры: «Виды = Новый Массив; Виды.Добавить(Справочники.ВидыДоговоров.Резервирование);
// Виды.Добавить(Справочники.ВидыДоговоров.Аренда); Если Не Виды.Найти(ЭтотОбъект.ВидДоговора) = Неопределено Тогда
// <правка>». Перебор считает «Виды.Найти(ЭтотОбъект.ВидДоговора)» свободным именем, а ядро знает и список, и пустой вид
// договора нового объекта: допущение вызова известного не перекрывает, и до правки не доходит ни один прогон (бенч
// мутантов 28:020). Здесь в текстах для перебора поиск в таком списке после последнего Добавить – условием на
// аргумент: «?(Х = К1 ИЛИ Х = К2, 0, Неопределено)»; значения Х перебор берёт из констант списка (реквизит – данными
// сценария). Список – имя, которое процедура один раз присваивает на верхнем уровне тела «Новый Массив» или «Новый
// СписокЗначений» и дальше только пополняет константами (Добавить на верхнем уровне тела) и ищет в нём (Найти,
// НайтиПоЗначению с одним аргументом), то же до и после правки.

// extMemberTypes – типы списка констант.
var extMemberTypes = map[string]bool{"массив": true, "array": true, "списокзначений": true, "valuelist": true}

// extMemberFinds – поиск в списке.
var extMemberFinds = map[string]bool{"найти": true, "find": true, "найтипозначению": true, "findbyvalue": true}

// extMembers – списки констант процедур модуля text: ключ процедуры → ключ имени → условие принадлежности «Х = К1
// ИЛИ ...» (Х – «\x00») и строка последнего Добавить.
func extMembers(text string) map[string]map[string]extLocalConst {
	out := map[string]map[string]extLocalConst{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		type list struct {
			consts []string
			sets   int
			line   int
		}
		lists, used, ok := map[string]*list{}, map[string]int{}, map[string]int{}
		for _, x := range ast.Params {
			lists[x.Key] = &list{sets: 2} // параметр – не список процедуры
		}
		for _, s := range ast.Body {
			switch x := s.(type) {
			case *bsl.Set:
				n, isN := x.Target.(*bsl.N)
				nw, isNew := x.Value.(*bsl.New)
				if !isN || !isNew || len(nw.Args) != 0 || !extMemberTypes[py.Lower(nw.Type)] {
					continue
				}
				if lists[n.Key] == nil {
					lists[n.Key] = &list{}
				}
				lists[n.Key].sets++
				ok[n.Key]++
			case *bsl.Call:
				if n, c, add := extMemberAdd(x); add && lists[n] != nil {
					lists[n].consts, lists[n].line = append(lists[n].consts, c), x.At
					ok[n]++
				}
			}
		}
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				for _, x := range valOwn(s) {
					valWalk(x.e, func(e bsl.Expr) {
						switch y := e.(type) {
						case *bsl.N:
							used[y.Key]++
						case *bsl.F:
							if m, isM := y.Fn.(*bsl.M); isM && extMemberFinds[m.Key] && len(y.Args) == 1 {
								if n, isN := m.X.(*bsl.N); isN {
									ok[n.Key]++
								}
							}
						}
					})
				}
				switch x := s.(type) {
				case *bsl.If:
					for _, br := range x.Branches {
						walk(br.Body)
					}
					walk(x.Else)
				case *bsl.Each:
					used[py.Lower(x.Var)]++
					walk(x.Body)
				case *bsl.For:
					used[py.Lower(x.Var)]++
					walk(x.Body)
				case *bsl.While:
					walk(x.Body)
				case *bsl.Try:
					walk(x.Body)
					walk(x.Except)
				}
			}
		}
		walk(ast.Body)
		for name, l := range lists {
			if l.sets != 1 || len(l.consts) == 0 || used[name] != ok[name] {
				continue
			}
			parts := make([]string, len(l.consts))
			for i, c := range l.consts {
				parts[i] = "\x00 = " + c
			}
			if out[p.Key] == nil {
				out[p.Key] = map[string]extLocalConst{}
			}
			out[p.Key][name] = extLocalConst{strings.Join(parts, " ИЛИ "), l.line}
		}
	}
	return out
}

// extMemberAdd – «Имя.Добавить(Константа[, ...])»: ключ имени и константа текстом BSL.
func extMemberAdd(x *bsl.Call) (string, string, bool) {
	f, ok := x.X.(*bsl.F)
	if !ok || len(f.Args) == 0 || f.Args[0] == nil {
		return "", "", false
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok || m.Key != "добавить" && m.Key != "add" {
		return "", "", false
	}
	n, ok := m.X.(*bsl.N)
	if !ok || wConst(f.Args[0]) == wMiss {
		return "", "", false
	}
	for _, a := range f.Args[1:] {
		if _, ok := extConstSrc(a); a != nil && !ok {
			return "", "", false
		}
	}
	c, ok := extConstSrc(f.Args[0])
	return n.Key, c, ok
}

// extMemberSubst – тексты модуля до и после правки для перебора: поиск в списке констант процедуры (тот же список у
// обеих сторон) после последнего Добавить – условием на аргумент.
func extMemberSubst(textA, textB string) (string, string) {
	ma, mb := extMembers(textA), extMembers(textB)
	for p, ns := range ma {
		for n, c := range ns {
			if mb[p][n].src != c.src {
				delete(ns, n)
				delete(mb[p], n)
			}
		}
	}
	for p, ns := range mb {
		for n := range ns {
			if _, ok := ma[p][n]; !ok {
				delete(ns, n)
			}
		}
	}
	return extMemberApply(textA, ma), extMemberApply(textB, mb)
}

// extMemberApply – text со списками констант lists процедур: «Имя.Найти(Х)» в строках после последнего Добавить.
func extMemberApply(text string, lists map[string]map[string]extLocalConst) string {
	if len(lists) == 0 {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for _, p := range wModule(text).Procs {
		last := min(p.Line+strings.Count(strings.TrimRight(p.Text, "\n"), "\n"), len(lines)) // строки модуля – с 1
		for name, c := range lists[p.Key] {
			for i := c.line; i >= p.Line && i < last; i++ {
				lines[i] = extMemberLine(lines[i], name, c.src)
			}
		}
	}
	return strings.Join(lines, "")
}

// extMemberLine – строка line с «Имя.Найти(Х)» (имя – ключ name, не после точки, вне строк и комментария) →
// «?(cond, 0, Неопределено)», где в cond «\x00» – Х.
func extMemberLine(line, name, cond string) string {
	var b strings.Builder
	inStr := strings.HasPrefix(strings.TrimLeft(line, " \t"), "|")
	for i := 0; i < len(line); {
		r, n := utf8.DecodeRuneInString(line[i:])
		switch {
		case inStr:
			inStr = r != '"'
		case r == '"':
			inStr = true
		case r == '/' && strings.HasPrefix(line[i:], "//"):
			b.WriteString(line[i:])
			return b.String()
		case py.IsIdentStart(r):
			j := extWordEnd(line, i)
			if py.Lower(line[i:j]) == name && !extAfterDot(line[:i]) {
				if arg, end, ok := extMemberCall(line, j); ok {
					b.WriteString("?(" + strings.ReplaceAll(cond, "\x00", "("+arg+")") + ", 0, Неопределено)")
					i = end
					continue
				}
			}
			b.WriteString(line[i:j])
			i = j
			continue
		}
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

// extWordEnd – конец слова, которое начинается в line[i].
func extWordEnd(line string, i int) int {
	for i < len(line) {
		r, n := utf8.DecodeRuneInString(line[i:])
		if !py.IsWord(r) {
			break
		}
		i += n
	}
	return i
}

// extMemberCall – после имени (line[j:]) – «.Найти(Х)» одним аргументом в этой строке: Х и конец вызова.
func extMemberCall(line string, j int) (string, int, bool) {
	k := j
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k >= len(line) || line[k] != '.' {
		return "", 0, false
	}
	k++
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	e := extWordEnd(line, k)
	if !extMemberFinds[py.Lower(line[k:e])] {
		return "", 0, false
	}
	for e < len(line) && (line[e] == ' ' || line[e] == '\t') {
		e++
	}
	if e >= len(line) || line[e] != '(' {
		return "", 0, false
	}
	depth, inStr := 0, false
	for q := e; q < len(line); q++ {
		switch c := line[q]; {
		case inStr:
			inStr = c != '"'
		case c == '"':
			inStr = true
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				arg := strings.TrimSpace(line[e+1 : q])
				return arg, q + 1, arg != "" && !extTopComma(arg)
			}
		case c == '/' && strings.HasPrefix(line[q:], "//"):
			return "", 0, false
		}
	}
	return "", 0, false
}

// extTopComma – в тексте выражения s есть запятая вне скобок и строк.
func extTopComma(s string) bool {
	depth, inStr := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case inStr:
			inStr = c != '"'
		case c == '"':
			inStr = true
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			return true
		}
	}
	return false
}
