// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/bsl"

// Свойство элемента формы, переданное в процедуру по ссылке («ПродажиСервер.УстановитьДоступностьДоговора(Объект,
// Элементы.Договор.Доступность, Элементы.Договор.Видимость)»): порт возвращает в свойство только определённое значение
// (procSettled), а значение, которое зависит от неизвестных данных, отбрасывает – у элемента остаётся прежнее
// (видимость из Form.xml – Истина), и отчёт выдавал его за итог кода (D5 S2: «нет → Истина» у поля под договором,
// которое при пустом соглашении 1С скрывает). Здесь в свойство элемента формы уходит и неопределённое значение.

// extItemProp – x – свойство элемента формы: Элементы.Имя.Свойство.
func extItemProp(x bsl.Expr) bool {
	m, ok := x.(*bsl.M)
	if !ok {
		return false
	}
	it, ok := m.X.(*bsl.M)
	if !ok {
		return false
	}
	n, ok := it.X.(*bsl.N)
	return ok && n.Key == "элементы"
}
