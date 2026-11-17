// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Сам модуль: «Если ИсточникВыбора.ВладелецФормы = ЭтотОбъект Тогда <правка>» в ОбработкаВыбора формы. Перебор считал
// ЭтотОбъект свободным именем и связывал его с владельцем: оба «пусто» – условие истинно, а ядро знает форму, допущение
// её не перекрывает, и сравнение «пусто = форма» ложно – до правки не доходил ни один прогон (бенч мутантов 29:025).
// Здесь ЭтотОбъект и ЭтаФорма – значение перебора «сам модуль»: равно только себе, допущения ядру не даёт (wAssume –
// wMiss), и сравнение с ним в прогоне «при X» решает ядро – владелец, которого прогон не знает, даёт обе ветки.

// extSelfNames – имена самого модуля.
var extSelfNames = map[string]bool{"этотобъект": true, "thisobject": true, "этаформа": true, "thisform": true}

// extSelfItem – x – имя самого модуля: значение перебора «сам модуль» | nil.
func extSelfItem(x *bsl.N) *wItem {
	if extSelfNames[x.Key] {
		return &wItem{"\x00сам", x.Name}
	}
	return nil
}
