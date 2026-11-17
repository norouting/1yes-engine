// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Каскад запасных поисков: «Активность = НайтиСвои(...); Если Не Активность = Неопределено Тогда Возврат Активность;
// КонецЕсли; Активность = НайтиВсе(...); Если ...» – процедура присваивает одному имени результат разных функций перед
// каждой проверкой. Допущение перебора – у имени, одно на все проверки: «при Активность = заполнено» выходило на
// первой, и правка у пятой (убранный Возврат) не исполнялась ни до, ни после (бенч мутантов 45:047). Здесь в текстах
// для перебора имя между присваиваниями – вызовом, который его вычислил (только само значение: не перед точкой и
// индексом): допущение – у каждого вызова своё, ядро подставляет его результату вызова, и перебор находит «первые
// четыре – пусто, пятый – заполнен». Имя – то, которому процедура присваивает вызов функции на верхнем уровне тела не
// меньше двух раз и больше нигде; не параметр, не переменная цикла и не аргумент вызова (его может поставить
// вызванная процедура); вызовы те же до и после правки.

// extReassign – вызов текстом BSL и строки модуля [from, to) (с 0), где имя – его результат.
type extReassign struct {
	src      string
	from, to int
}

// extReassigns – каскады процедур модуля text: ключ процедуры → ключ имени → отрезки по порядку присваиваний.
func extReassigns(text string) map[string]map[string][]extReassign {
	out := map[string]map[string][]extReassign{}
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
		top := map[string][]int{} // присваивания вызова на верхнем уровне: номера операторов тела
		var names []string
		for i, s := range ast.Body {
			x, ok := s.(*bsl.Set)
			if !ok {
				continue
			}
			n, ok := x.Target.(*bsl.N)
			if f, isF := x.Value.(*bsl.F); ok && isF && wFree(f) {
				if top[n.Key] == nil {
					names = append(names, n.Key)
				}
				top[n.Key] = append(top[n.Key], i)
			}
		}
		end := p.Line + strings.Count(strings.TrimRight(p.Text, "\n"), "\n") // строка КонецФункции (с 1)
		for _, name := range names {
			at := top[name]
			if len(at) < 2 || len(at) != sets[name] || args[name] {
				continue
			}
			var rs []extReassign
			for j, i := range at {
				src, ok := extConstSrc(ast.Body[i].(*bsl.Set).Value)
				if !ok {
					rs = nil
					break
				}
				from, to := end-1, end-1
				if i+1 < len(ast.Body) {
					from = ast.Body[i+1].Line() - 1
				}
				if j+1 < len(at) {
					to = ast.Body[at[j+1]].Line() - 1
				}
				rs = append(rs, extReassign{src, from, to})
			}
			if rs != nil {
				if out[p.Key] == nil {
					out[p.Key] = map[string][]extReassign{}
				}
				out[p.Key][name] = rs
			}
		}
	}
	return out
}

// extReassignSubst – тексты модуля до и после правки для перебора: имя каскада (те же вызовы у обеих сторон) между
// присваиваниями – вызовом.
func extReassignSubst(textA, textB string) (string, string) {
	ra, rb := extReassigns(textA), extReassigns(textB)
	if len(ra) == 0 || len(rb) == 0 {
		return textA, textB
	}
	same := func(x, y []extReassign) bool {
		return slices.EqualFunc(x, y, func(a, b extReassign) bool { return a.src == b.src })
	}
	for p, ns := range ra {
		for n, rs := range ns {
			if !same(rs, rb[p][n]) {
				delete(ns, n)
			}
		}
	}
	return extReassignApply(textA, ra, ra), extReassignApply(textB, ra, rb)
}

// extReassignApply – text с каскадами имён keep: отрезки – own, каскады этого же текста.
func extReassignApply(text string, keep, own map[string]map[string][]extReassign) string {
	lines := strings.SplitAfter(text, "\n")
	for p, ns := range keep {
		for name := range ns {
			for _, r := range own[p][name] {
				if r.from < 0 || r.to > len(lines) || r.from >= r.to {
					continue
				}
				sub := strings.SplitAfter(extSubstNameX(strings.Join(lines[r.from:r.to], ""), name, r.src, true), "\n")
				if len(sub) > 0 && sub[len(sub)-1] == "" {
					sub = sub[:len(sub)-1]
				}
				if len(sub) == r.to-r.from {
					copy(lines[r.from:r.to], sub)
				}
			}
		}
	}
	return strings.Join(lines, "")
}
