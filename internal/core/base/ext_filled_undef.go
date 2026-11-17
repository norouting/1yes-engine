// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package base

// Заполненное значение неизвестного типа (допущение «при X = заполнено», данные сценария «заполнено») не равно
// Неопределено и Null: у 1С они не заполнены. У Python сравнение – неизвестно, и прогон «при ТекущиеДанные =
// заполнено» проходил «Если ТекущиеДанные = Неопределено Тогда Возврат» обеими ветвями – правка, которая обратила
// проверку текущей строки, была «без изменений».

// extFilledUndef – одно из a, b – заполненное значение неизвестного типа, другое – Неопределено или Null.
func extFilledUndef(a, b Value) bool {
	s, ok := a.(*Some)
	other := b
	if !ok {
		s, ok = b.(*Some)
		other = a
	}
	return ok && s.Kind == "any" && (other == nil || other == NULL)
}
