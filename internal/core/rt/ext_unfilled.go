// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Запись нового объекта сценария обрывается проверкой заполнения: обязательный реквизит пуст («запись не записана (не
// заполнено: «Наименование»)»), и обработчики записи после проверки (ПередЗаписьюНаСервере и ПриЗаписиНаСервере формы,
// ПередЗаписью и ПриЗаписи объекта) у нового объекта не исполнял ни один прогон: записанный объект сценария их
// исполняет, но ветку «Если ЭтоНовый()» – нет (бенч мутантов 3:054). Здесь – имена незаполненных реквизитов и табличных
// частей последней проверки заполнения записи (результат журнала «ext_unfilled»): flows повторяет сценарий нового
// объекта с ними «заполнено» (flows/ext_unfilled.go).

// extUnfilled – запомнить незаполненные реквизиты и табличные части проверки записи (empty); Отказ обработчика
// проверки – не они.
func (e *Engine) extUnfilled(empty []startEmpty, cancel, cancel2 base.Value) {
	if !base.Ext {
		return
	}
	e.extUnfill = nil
	if cancel == true || cancel2 == true {
		return
	}
	for _, x := range empty {
		if x.K == "attr" || x.K == "ts" {
			e.extUnfill = append(e.extUnfill, x.F)
		}
	}
}
