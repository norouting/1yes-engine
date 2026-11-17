// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Сравнение порядка двух значений без констант («Если Сумма > Лимит», «Если ТекущаяДата() > Объект.ДатаНачала»): у
// порта подсказка таких имён – только ссылка друг на друга, домен у обоих – «пусто» и «заполнено», а их порядок
// перебор не вычисляет – вариантов 0, и правка границы (`>` → `>=`, бенч мутантов 12:012) в разделе «Перебор значений
// правки» не появлялась. Здесь у обоих имён – подсказка порядка: домен – числа вокруг нуля, а если у одного из них есть
// признак даты (вызов, который возвращает дату, сравнение с датой, тип реквизита) – даты; ссылка дописывает подсказки
// второго имени, так что у обоих одни и те же значения, и равенство, на котором граница решает иначе, в переборе есть.

// extOrdSigns – операции порядка.
var extOrdSigns = setOf("<", ">", "<=", ">=")

// extDateCalls – функции без параметров, которые возвращают дату.
var extDateCalls = setOf("текущаядата", "currentdate", "текущаядатасеанса", "currentsessiondate",
	"текущаяуниверсальнаядата", "currentuniversaldate")

// extOrdHint – подсказки имени p, которое сравнивают операцией sign с другим именем: порядок, у вызова, который
// возвращает дату, – и дата.
func extOrdHint(sign string, p bsl.Expr, hints wHints) {
	if !extOrdSigns[sign] {
		return
	}
	wHintOf(p, wHint{kind: "ord"}, hints)
	if f, ok := p.(*bsl.F); ok && len(f.Args) == 0 {
		if n, ok := f.Fn.(*bsl.N); ok && extDateCalls[n.Key] {
			wHintOf(p, wHint{kind: "date"}, hints)
		}
	}
}

// extOrdNum – у имени с подсказками hs (и типами реквизита tset) – порядок без признака даты: домен – числа.
func extOrdNum(hs *wHintSet, tset map[string]bool) bool {
	return hs.has("ord") && !hs.has("date") && !tset["xs:datetime"]
}
