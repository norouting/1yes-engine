// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Новый СхемаЗапроса в режиме движений. У порта схема запроса (текст пакета туда и обратно, QsMethod) есть только в
// режиме примера мастера, при проведении – неизвестный объект: ERP разбирает тексты операций себестоимости схемой
// (РасчетСебестоимостиПроведениеДокументов.ОтразитьОперацииВУчетеСебестоимости: колонки последнего запроса пакета), без
// колонок собирала текст движений без полей, и ПроведениеДокументов.СтруктураПолейВыборки поднимала исключение «Для
// всех полей выборки должен быть задан псевдоним» (замер регресса исполнителем 16.11, приобретение ERP 2.6).

// extQsNew – Новый СхемаЗапроса в режиме движений без примера; другое – base.Missing.
func (e *Engine) extQsNew(name string) base.Value {
	if !base.Ext || !e.Movements || truthy(e.Sample) || name != "схемазапроса" && name != "queryschema" {
		return base.Missing
	}
	return e.Rt().QsSchema()
}
