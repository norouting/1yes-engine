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

// Накопитель процедуры: «Список = Новый Массив; Если ЗначениеЗаполнено(Партнер) И <проверка> Тогда
// Список.Добавить(Партнер); КонецЕсли; Если ЗначениеЗаполнено(Контакт) Тогда Список.Добавить(Контакт); КонецЕсли;
// Если Список.Количество() > 0 Тогда <правка>». Перебор считает «Список.Количество()» свободным именем и даёт «при
// Список.Количество() = 1», а ядро знает массив: пополнения под условиями, которых перебор не ставил, не исполнялись,
// допущение известного не перекрывает, и до правки не доходил ни один прогон (бенч мутантов 08.11, набор 72:012).
// Здесь в текстах для перебора «Список.Количество()» после пополнений – суммой их условий: «(?(<условие 1>, 1, 0) +
// ?(<условие 2>, 1, 0))», и перебор ищет значения, при которых пополнение было (партнёр заполнен, проверка не прошла).
// Накопитель – имя, которое процедура один раз присваивает «Новый Массив» или «Новый СписокЗначений»; дальше в том же
// блоке до первого другого чтения оно встречается только оператором «Имя.Добавить(...)» – прямо или в первой ветке
// «Если» (в «Иначе» – если «ИначеЕсли» нет), не в цикле; имена условий до чтения не присваиваются. То же до и после
// правки.

// extAccums – накопители процедур модуля text: ключ процедуры → ключ имени → сумма условий пополнений текстом BSL и
// строка первого оператора, который читает накопитель иначе.
func extAccums(text string) map[string]map[string]extLocalConst {
	lines := strings.Split(text, "\n")
	out := map[string]map[string]extLocalConst{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		sets := map[string]int{}
		for _, x := range ast.Params {
			sets[x.Key] = 2 // параметр – не накопитель процедуры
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
		var scan func(b bsl.Block)
		scan = func(b bsl.Block) {
			for i, s := range b {
				for _, sub := range extSubBlocks(s) {
					scan(sub)
				}
				x, ok := s.(*bsl.Set)
				if !ok {
					continue
				}
				n, isN := x.Target.(*bsl.N)
				nw, isNew := x.Value.(*bsl.New)
				if !isN || !isNew || len(nw.Args) != 0 || !extMemberTypes[py.Lower(nw.Type)] || sets[n.Key] != 1 {
					continue
				}
				if src, line, ok := extAccumAt(lines, b[i+1:], n.Key); ok {
					if out[p.Key] == nil {
						out[p.Key] = map[string]extLocalConst{}
					}
					out[p.Key][n.Key] = extLocalConst{src, line}
				}
			}
		}
		scan(ast.Body)
	}
	return out
}

// extAccumAt – операторы rest после присваивания накопителя name: сумма условий пополнений и строка первого оператора,
// который читает накопитель иначе; ложь – пополнений нет или накопитель нужен иначе раньше.
func extAccumAt(lines []string, rest bsl.Block, name string) (string, int, bool) {
	var terms []string
	var conds []bsl.Expr
	for k, s := range rest {
		if extUses(bsl.Block{s}, name) == 0 {
			continue
		}
		t, c := slices.Clone(terms), slices.Clone(conds)
		if extAccumAdds(lines, s, name, nil, &t, &c) {
			terms, conds = t, c
			continue
		}
		if len(terms) == 0 {
			return "", 0, false
		}
		changed := map[string]bool{}
		for _, x := range bsl.Locals(rest[:k]) {
			changed[x] = true
		}
		for _, c := range conds {
			if extNameIn(c, func(n string) bool { return changed[n] }) {
				return "", 0, false // условие пополнения к чтению уже другое
			}
		}
		return "(" + strings.Join(terms, " + ") + ")", s.Line(), true
	}
	return "", 0, false
}

// extAccumAdds – оператор s только пополняет накопитель name: «Имя.Добавить(...)» под условиями pre (текстом BSL) или
// «Если», где он только пополняет; слагаемые – в terms, условия «Если» – в conds.
func extAccumAdds(lines []string, s bsl.Stmt, name string, pre []string, terms *[]string, conds *[]bsl.Expr) bool {
	switch x := s.(type) {
	case *bsl.Call:
		f, ok := x.X.(*bsl.F)
		if !ok {
			return false
		}
		m, ok := f.Fn.(*bsl.M)
		if !ok || m.Key != "добавить" && m.Key != "add" {
			return false
		}
		if n, ok := m.X.(*bsl.N); !ok || n.Key != name || extUses(bsl.Block{s}, name) != 1 {
			return false
		}
		if len(pre) == 0 {
			*terms = append(*terms, "1")
		} else {
			*terms = append(*terms, "?("+strings.Join(pre, " И ")+", 1, 0)")
		}
		return true
	case *bsl.If:
		for _, br := range x.Branches {
			if extNameIn(br.Cond, func(n string) bool { return n == name }) {
				return false // условие читает накопитель
			}
		}
		src, ok := extCondSrc(lines, x.Branches[0].At)
		if !ok {
			return false
		}
		*conds = append(*conds, x.Branches[0].Cond)
		for i, br := range x.Branches {
			if extUses(br.Body, name) == 0 {
				continue
			}
			if i > 0 || !extAccumBlock(lines, br.Body, name, append(slices.Clip(pre), "("+src+")"), terms, conds) {
				return false
			}
		}
		if extUses(x.Else, name) > 0 && (len(x.Branches) != 1 ||
			!extAccumBlock(lines, x.Else, name, append(slices.Clip(pre), "НЕ ("+src+")"), terms, conds)) {
			return false
		}
		return true
	}
	return false
}

// extAccumBlock – extAccumAdds для каждого оператора блока b, где встречается накопитель.
func extAccumBlock(lines []string, b bsl.Block, name string, pre []string, terms *[]string, conds *[]bsl.Expr) bool {
	for _, s := range b {
		if extUses(bsl.Block{s}, name) > 0 && !extAccumAdds(lines, s, name, pre, terms, conds) {
			return false
		}
	}
	return true
}

// extNameIn – в выражении e есть имя, ключ которого подходит под want.
func extNameIn(e bsl.Expr, want func(string) bool) bool {
	hit := false
	valWalk(e, func(x bsl.Expr) {
		if n, ok := x.(*bsl.N); ok && want(n.Key) {
			hit = true
		}
	})
	return hit
}

// extAccumSubst – тексты модуля до и после правки для перебора: «Список.Количество()» накопителя (те же условия у
// обеих сторон) после пополнений – суммой их условий.
func extAccumSubst(textA, textB string) (string, string) {
	ca, cb := extAccums(textA), extAccums(textB)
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
	return extCountApply(textA, ca, ""), extCountApply(textB, cb, "")
}
