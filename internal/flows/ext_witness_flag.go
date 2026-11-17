// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Флаг процедуры: «Отказ = Ложь; Если Не ЗначениеЗаполнено(Комментарий) Тогда Сообщить(...); Отказ = Истина;
// КонецЕсли; Если Объект.Причины.Количество() = 0 Тогда ... Отказ = Истина; КонецЕсли; Если Не Отказ Тогда <правка>».
// Перебор считает флаг свободным и даёт «при Отказ = Ложь», но флаг вычисляет код процедуры: допущение его не
// перекрывает, проверки выше ставят «Истина» (у нового объекта строк нет), и до правки не доходит ни один прогон (бенч
// мутантов 06.11, набор 23:059). Здесь в текстах для перебора флаг после последней проверки – условиями проверок:
// «Не ((Не ЗначениеЗаполнено(Комментарий)) ИЛИ (Объект.Причины.Количество() = 0))», и перебор ищет значения, при
// которых ни одна проверка не сработала (комментарий заполнен, строка причины есть). Флаг – имя, которое процедура
// присваивает булевым литералом на верхнем уровне тела, а затем – только обратным литералом в теле «Если» без
// «Иначе» верхнего уровня, прямо или во вложенных «Если» без «Иначе» (условия по пути – через И: «Если Не
// Объект.Ссылка.Пустая() Тогда ... Если Список.Количество() > 0 Тогда Флаг = Ложь» – бенч мутантов 07.11, набор
// 32:001); не параметр, не переменная цикла и не аргумент вызова (его может поставить вызванная процедура).

// extFlagEnd – конец условия «Если» в строке: «Тогда» (комментарий после – можно).
var extFlagEnd = pyre.MustCompile(`(?<!\w)(?:Тогда|Then)\s*$`, pyre.I)

// extFlagCond – «Если <условие> Тогда» одной строкой.
var extFlagCond = pyre.MustCompile(`^(?:Если|If)\s+(.+?)\s+(?:Тогда|Then)$`, pyre.I)

// extFlags – флаги процедур модуля text: ключ процедуры → ключ имени → значение условием (текст BSL) и строка, после
// которой оно действует (extLocalApply).
func extFlags(text string) map[string]map[string]extLocalConst {
	lines := strings.Split(text, "\n")
	out := map[string]map[string]extLocalConst{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		sets, args := map[string]int{}, map[string]bool{}
		for _, x := range ast.Params {
			args[x.Key] = true
		}
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				if x, ok := s.(*bsl.Set); ok {
					if n, ok := x.Target.(*bsl.N); ok {
						sets[n.Key]++
					}
				}
				for _, x := range valOwn(s) {
					valWalk(x.e, func(e bsl.Expr) {
						if f, ok := e.(*bsl.F); ok {
							for _, a := range f.Args {
								if n, ok := a.(*bsl.N); ok {
									args[n.Key] = true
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
					args[py.Lower(x.Var)] = true
					walk(x.Body)
				case *bsl.For:
					args[py.Lower(x.Var)] = true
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
		type flag struct {
			init, bad   bool
			conds       []string
			n, last, at int
		}
		flags := map[string]*flag{}
		for i, s := range ast.Body {
			switch x := s.(type) {
			case *bsl.Set:
				if n, v, ok := extFlagSet(x); ok && flags[n] == nil {
					flags[n] = &flag{init: v}
				}
			case *bsl.If:
				if len(x.Branches) != 1 || x.HasElse {
					continue
				}
				for name, f := range flags {
					sub, n, at, good := extFlagHits(lines, x.Branches[0].Body, name, !f.init)
					if n == 0 {
						continue
					}
					src, ok := extCondSrc(lines, x.Branches[0].At)
					for _, c := range sub {
						if c == "" {
							f.conds = append(f.conds, "("+src+")")
						} else {
							f.conds = append(f.conds, "(("+src+") И "+c+")")
						}
					}
					f.n, f.at, f.bad, f.last = f.n+n, max(f.at, at), f.bad || !ok || !good, i
				}
			}
		}
		for name, f := range flags {
			if f.n == 0 || f.bad || args[name] || sets[name] != 1+f.n || f.last+1 >= len(ast.Body) {
				continue
			}
			next := ast.Body[f.last+1].Line()
			if next <= f.at {
				continue // «КонецЕсли; Если Не Отказ» в строке присваивания
			}
			src := "(" + strings.Join(f.conds, " ИЛИ ") + ")"
			if f.init {
				src = "(НЕ " + src + ")"
			}
			if out[p.Key] == nil {
				out[p.Key] = map[string]extLocalConst{}
			}
			out[p.Key][name] = extLocalConst{src, next - 1}
		}
	}
	return out
}

// extFlagHits – присваивания флага name литералом v в теле b: прямо в теле – условие "" (вложенные тогда не
// нужны), в теле вложенного «Если» без «Иначе» – его условие и условия глубже через И; n – сколько присваиваний, at –
// строка последнего, ok=false – условие не читается одной строкой.
func extFlagHits(lines []string, b bsl.Block, name string, v bool) (conds []string, n, at int, ok bool) {
	ok = true
	direct := false
	for _, t := range b {
		switch y := t.(type) {
		case *bsl.Set:
			if k, w, isFlag := extFlagSet(y); isFlag && k == name && w == v {
				n, at, direct = n+1, max(at, y.At), true
			}
		case *bsl.If:
			if len(y.Branches) != 1 || y.HasElse {
				continue
			}
			sub, m, a, good := extFlagHits(lines, y.Branches[0].Body, name, v)
			if m == 0 {
				continue
			}
			src, okc := extCondSrc(lines, y.Branches[0].At)
			n, at, ok = n+m, max(at, a), ok && good && okc
			for _, c := range sub {
				if c == "" {
					conds = append(conds, "("+src+")")
				} else {
					conds = append(conds, "("+src+") И "+c)
				}
			}
		}
	}
	if direct {
		conds = []string{""}
	}
	return conds, n, at, ok
}

// extFlagSet – «Имя = Истина|Ложь»: ключ имени и значение.
func extFlagSet(x *bsl.Set) (string, bool, bool) {
	n, ok := x.Target.(*bsl.N)
	if !ok {
		return "", false, false
	}
	c, ok := x.Value.(*bsl.C)
	if !ok {
		return "", false, false
	}
	v, ok := c.V.(bool)
	return n.Key, v, ok
}

// extCondSrc – условие «Если» со строки at текстом в одну строку: строки до «Тогда» без комментариев.
func extCondSrc(lines []string, at int) (string, bool) {
	var parts []string
	for i := at - 1; i >= 0 && i < len(lines) && i < at-1+wSrcLines; i++ {
		s, ok := extNoComment(lines[i])
		if !ok {
			return "", false
		}
		parts = append(parts, py.Strip(s))
		if extFlagEnd.Search(parts[len(parts)-1]) != nil {
			if m := extFlagCond.FullMatch(strings.Join(parts, " ")); m != nil {
				return m.Group(1), true
			}
			return "", false
		}
	}
	return "", false
}

// extNoComment – строка кода без комментария «//» (вне строковых литералов); незакрытый литерал – false.
func extNoComment(line string) (string, bool) {
	in := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '"':
			in = !in
		case !in && strings.HasPrefix(line[i:], "//"):
			return line[:i], true
		}
	}
	return line, !in
}

// extFlagSubst – тексты модуля до и после правки для перебора: флаг процедуры (то же условие у обеих сторон) после
// последней проверки – её условиями.
func extFlagSubst(textA, textB string) (string, string) {
	fa, fb := extFlags(textA), extFlags(textB)
	for p, ns := range fa {
		for n, f := range ns {
			if g, ok := fb[p][n]; !ok || g.src != f.src {
				delete(ns, n)
			}
		}
	}
	for p, ns := range fb {
		for n := range ns {
			if _, ok := fa[p][n]; !ok {
				delete(ns, n)
			}
		}
	}
	return extLocalApply(textA, fa), extLocalApply(textB, fb)
}
