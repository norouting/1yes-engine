// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка поменяла только аргумент неизвестного вызова в условии («Если Имя = "Х" И НЕ ЗначениеЗаполнено(Значение) И
// НЕ ТипЗнч(Значение) = Тип("Строка") Тогда» → «ТипЗнч(Имя)»): перебор сравнивает аргументы до и после правки, а
// другие части того же «И» в него не входили – допущения ставили имена «заполнено» без литерала «Х», и условие не
// выполнялось ни в одном прогоне (бенч мутантов 08.11, набор 68:059). Здесь части «И», одинаковые до и после правки, –
// условия пути к изменённому аргументу (истинны) для допущений «при X».

// extArgSiblings – условия пути path и части «И» условия ch, одинаковые до и после правки.
func extArgSiblings(ch *wChange, path []wCond) []wCond {
	a, okA := ch.a.(bsl.Expr)
	b, okB := ch.b.(bsl.Expr)
	if ch.kind != "условие" || !okA || !okB {
		return path
	}
	same := map[string]bool{}
	for _, x := range extConjuncts(b) {
		same[wKey(x)] = true
	}
	out := slices.Clip(path)
	for _, x := range extConjuncts(a) {
		if same[wKey(x)] {
			out = append(out, wCond{e: x, want: true, ext: true})
		}
	}
	return out
}

// extConjuncts – части «A И B И ...» выражения e (не «И» – само выражение).
func extConjuncts(e bsl.Expr) []bsl.Expr {
	if x, ok := e.(*bsl.And); ok {
		return append(extConjuncts(x.A), extConjuncts(x.B)...)
	}
	return []bsl.Expr{e}
}
