// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Правка убрала ветку «Иначе» или «ИначеЕсли» (или добавила): «Если Строки.Количество() = 0 Тогда Текущий =
// Неопределено; Иначе Текущий = Строки[0].Значение; КонецЕсли» → без «Иначе». Порт сравнивает такие «Если» целиком
// («иное»): значений, при которых решение изменилось бы, у него нет, допущений перебор не даёт, а сценарий формы с пустой
// таблицей до убранной ветки не доходит – «без изменений» (бенч многострочных мутантов 09.11, наборы 201:023, 201:038).
// Здесь ветки сопоставлены по условию: код убранной ветки – убранные операторы под её условием (условия веток выше –
// ложь), добавленной – добавленные, как у порта при правке тела ветки.

// extIfPair – изменения двух «Если», у которых ветки одной стороны – ветки другой без некоторых (по условию), в out, как
// у wPair; ложь – так сопоставить нельзя.
func extIfPair(a, b *bsl.If, path []wCond, loops []wLoop, out *[]*wChange, gates []Gate) bool {
	sub := func(x, y []bsl.Branch) bool { // условия x – подпоследовательность условий y
		i := 0
		for _, br := range y {
			if i < len(x) && wKey(x[i].Cond) == wKey(br.Cond) {
				i++
			}
		}
		return i == len(x)
	}
	if !sub(a.Branches, b.Branches) && !sub(b.Branches, a.Branches) {
		return false
	}
	var prev []wCond
	var pg []Gate
	for i, j := 0, 0; i < len(a.Branches) || j < len(b.Branches); {
		var ca, cb *bsl.Branch
		switch {
		case i < len(a.Branches) && j < len(b.Branches) && wKey(a.Branches[i].Cond) == wKey(b.Branches[j].Cond):
			ca, cb = &a.Branches[i], &b.Branches[j]
			i, j = i+1, j+1
		case len(a.Branches)-i > len(b.Branches)-j:
			ca, i = &a.Branches[i], i+1
		default:
			cb, j = &b.Branches[j], j+1
		}
		cond, la, lb := extBranchSides(ca, cb)
		var ba, bb bsl.Block
		if ca != nil {
			ba = ca.Body
		}
		if cb != nil {
			bb = cb.Body
		}
		wWalk(ba, bb, wAppendCond(wAppendCond(path, prev...), wCond{cond, true, false}), loops, out,
			concatGates(gates, pg, []Gate{{la, lb, true}}))
		prev = wAppendCond(prev, wCond{cond, false, false})
		pg = concatGates(pg, []Gate{{la, lb, false}})
	}
	wWalk(a.Else, b.Else, wAppendCond(path, prev...), loops, out, concatGates(gates, pg))
	return true
}

// extBranchSides – условие ветки и её строки до и после правки (0 – ветки на этой стороне нет).
func extBranchSides(ca, cb *bsl.Branch) (bsl.Expr, int, int) {
	switch {
	case ca == nil:
		return cb.Cond, 0, cb.At
	case cb == nil:
		return ca.Cond, ca.At, 0
	}
	return ca.Cond, ca.At, cb.At
}
