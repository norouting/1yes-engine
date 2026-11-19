// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// extMapKey – ключ соответствия известен (base.KnownKey); под base.Ext – и Неопределено: у 1С это обычный ключ, а
// порт считал его неизвестным и терял всё соответствие. ERP 2.6.1 (ЗакупкиСервер.ПарыОперацийРаздельнойЗакупки)
// вставляет в соответствие пустые элементы массива «Новый Массив(5)», после чего операция поступления списания
// расхождений была неизвестна, и с ней – движения ТоварыОрганизаций.
func extMapKey(k base.Value) bool {
	return base.KnownKey(k) || base.Ext && k == nil
}
