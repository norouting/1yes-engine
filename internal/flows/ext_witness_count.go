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

// Счётчик строк табличной части: «Список = Новый СписокЗначений; Для Каждого Строка Из Объект.Причины Цикл
// Список.Добавить(Строка.Причина); КонецЦикла; Если Список.Количество() > 0 Тогда <правка>». Перебор считает
// «Список.Количество()» свободным именем, а ядро знает список: у нового объекта строк нет, допущение известного не
// перекрывает, и граница «> 0» → «> 1» шла «без изменений» (бенч мутантов 42:038). Здесь в текстах для перебора
// «Список.Количество()» после цикла – «Объект.Причины.Количество()»: число строк части – данные сценария
// (ext_witness_each.go, extCountFilled). Список – имя, которое процедура один раз присваивает на верхнем уровне тела
// «Новый Массив» или «Новый СписокЗначений», до цикла не трогает, а в цикле «Для Каждого» по табличной части объекта
// формы (верхний уровень тела) пополняет одним Добавить на каждую строку: оператор тела цикла, без Продолжить и
// Прервать. Подстановка – до первой строки, где список нужен иначе (передан в вызов, изменён), то же до и после правки.

// extCounts – счётчики строк процедур модуля text: ключ процедуры → ключ имени → табличная часть текстом BSL и строка
// первого оператора после цикла.
func extCounts(text string) map[string]map[string]extLocalConst {
	out := map[string]map[string]extLocalConst{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		sets := map[string]int{}
		for _, x := range ast.Params {
			sets[x.Key] = 2 // параметр – не список процедуры
		}
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				switch x := s.(type) {
				case *bsl.Set:
					if n, ok := x.Target.(*bsl.N); ok {
						sets[n.Key]++
					}
				case *bsl.Each:
					sets[py.Lower(x.Var)] = 2
				case *bsl.For:
					sets[py.Lower(x.Var)] = 2
				}
				for _, sub := range extSubBlocks(s) {
					walk(sub)
				}
			}
		}
		walk(ast.Body)
		lists := map[string]int{} // имя → индекс присваивания в теле
		for i, s := range ast.Body {
			if x, ok := s.(*bsl.Set); ok {
				n, isN := x.Target.(*bsl.N)
				nw, isNew := x.Value.(*bsl.New)
				if isN && isNew && len(nw.Args) == 0 && extMemberTypes[py.Lower(nw.Type)] && sets[n.Key] == 1 {
					lists[n.Key] = i
				}
				continue
			}
			x, ok := s.(*bsl.Each)
			if !ok || i+1 >= len(ast.Body) {
				continue
			}
			coll, ok := extObjectPart(x.Coll)
			if !ok {
				continue
			}
			name, ok := extCountAdd(x.Body)
			at, isList := lists[name]
			if !ok || !isList || extUses(ast.Body[at+1:i], name) != 0 {
				continue
			}
			if out[p.Key] == nil {
				out[p.Key] = map[string]extLocalConst{}
			}
			out[p.Key][name] = extLocalConst{coll, ast.Body[i+1].Line()}
			delete(lists, name)
		}
	}
	return out
}

// extObjectPart – «Объект.Имя» (табличная часть объекта формы) текстом BSL.
func extObjectPart(e bsl.Expr) (string, bool) {
	m, ok := e.(*bsl.M)
	if !ok {
		return "", false
	}
	if n, ok := m.X.(*bsl.N); !ok || n.Key != "объект" && n.Key != "object" {
		return "", false
	}
	return extConstSrc(m)
}

// extCountAdd – тело цикла body пополняет одно имя одним «Имя.Добавить(...)» оператором тела на каждую строку: ключ
// имени (больше в теле не встречается), без Продолжить и Прервать.
func extCountAdd(body bsl.Block) (string, bool) {
	name := ""
	for _, s := range body {
		x, ok := s.(*bsl.Call)
		if !ok {
			continue
		}
		f, ok := x.X.(*bsl.F)
		if !ok {
			continue
		}
		m, ok := f.Fn.(*bsl.M)
		if !ok || m.Key != "добавить" && m.Key != "add" {
			continue
		}
		if n, ok := m.X.(*bsl.N); ok {
			if name != "" {
				return "", false
			}
			name = n.Key
		}
	}
	if name == "" || extUses(body, name) != 1 || extJumps(body) {
		return "", false
	}
	return name, true
}

// extUses – сколько раз имя name встречается в операторах block (и вложенных).
func extUses(block bsl.Block, name string) int {
	n := 0
	for _, s := range block {
		for _, x := range valOwn(s) {
			valWalk(x.e, func(e bsl.Expr) {
				if y, ok := e.(*bsl.N); ok && y.Key == name {
					n++
				}
			})
		}
		if x, ok := s.(*bsl.Each); ok && py.Lower(x.Var) == name {
			n++
		}
		for _, sub := range extSubBlocks(s) {
			n += extUses(sub, name)
		}
	}
	return n
}

// extJumps – в block (и вложенных) есть Продолжить или Прервать.
func extJumps(block bsl.Block) bool {
	for _, s := range block {
		switch s.(type) {
		case *bsl.Cont, *bsl.Brk:
			return true
		}
		for _, sub := range extSubBlocks(s) {
			if extJumps(sub) {
				return true
			}
		}
	}
	return false
}

// extCountSubst – тексты модуля до и после правки для перебора: «Список.Количество()» счётчика строк (тот же у обеих
// сторон) после цикла – числом строк табличной части.
func extCountSubst(textA, textB string) (string, string) {
	ca, cb := extCounts(textA), extCounts(textB)
	for p, ns := range ca {
		for n, c := range ns {
			if cb[p][n].src != c.src {
				delete(ns, n)
				delete(cb[p], n)
			}
		}
	}
	for p, ns := range cb {
		for n := range ns {
			if _, ok := ca[p][n]; !ok {
				delete(ns, n)
			}
		}
	}
	return extCountApply(textA, ca, ".Количество()"), extCountApply(textB, cb, ".Количество()")
}

// extCountApply – text со счётчиками строк counts процедур: «Имя.Количество()» со строки после цикла до первой
// строки, где имя нужно иначе, – значением счётчика и suffix (у накопителя, ext_witness_accum.go, – без него).
func extCountApply(text string, counts map[string]map[string]extLocalConst, suffix string) string {
	if len(counts) == 0 {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for _, p := range wModule(text).Procs {
		last := min(p.Line+strings.Count(strings.TrimRight(p.Text, "\n"), "\n"), len(lines)) // строки модуля – с 1
		for name, c := range counts[p.Key] {
			for i := c.line - 1; i >= p.Line && i < last; i++ {
				s, ok := extCountLine(lines[i], name, c.src+suffix)
				if !ok {
					break
				}
				lines[i] = s
			}
		}
	}
	return strings.Join(lines, "")
}

// extCountLine – строка line с «Имя.Количество()» (имя – ключ name, не после точки, вне строк и комментария) →
// repl; ложь – имя в строке нужно иначе.
func extCountLine(line, name, repl string) (string, bool) {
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
			return b.String(), true
		case py.IsIdentStart(r):
			j := extWordEnd(line, i)
			if py.Lower(line[i:j]) == name && !extAfterDot(line[:i]) {
				end, ok := extCountCall(line, j)
				if !ok {
					return line, false
				}
				b.WriteString(repl)
				i = end
				continue
			}
			b.WriteString(line[i:j])
			i = j
			continue
		}
		b.WriteRune(r)
		i += n
	}
	return b.String(), true
}

// extCountCall – после имени (line[j:]) – «.Количество()» в этой строке: конец вызова.
func extCountCall(line string, j int) (int, bool) {
	skip := func(k int) int {
		for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
			k++
		}
		return k
	}
	k := skip(j)
	if k >= len(line) || line[k] != '.' {
		return 0, false
	}
	k = skip(k + 1)
	e := extWordEnd(line, k)
	if w := py.Lower(line[k:e]); w != "количество" && w != "count" {
		return 0, false
	}
	e = skip(e)
	if e >= len(line) || line[e] != '(' {
		return 0, false
	}
	e = skip(e + 1)
	if e >= len(line) || line[e] != ')' {
		return 0, false
	}
	return e + 1, true
}
