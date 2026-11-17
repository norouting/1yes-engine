// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Место кода создаёт объект и вызывает Заполнить(): реквизиты, которые вызывающий ставит до Заполнить (или которые
// ОбработкаЗаполнения берёт из данных заполнения), исполнитель не знает, а данные сценария порт ставит только после
// заполнения – и ОбработкаЗаполнения всегда видела пустые реквизиты нового объекта. Правка в ОбработкаЗаполнения,
// которая ветвится по реквизиту («Если ВидДоговора = ... Тогда»), не открывалась ни в одном контексте, даже с входом
// перебора «при ВидДоговора = ...». Code.Prefill (вход перебора такой правки, ext_witness_prefill.go) ставит данные
// сценария и до заполнения; после него – как у порта.

// extPrefill – данные сценария до ОбработкаЗаполнения (Code.Prefill).
func (e *Engine) extPrefill(st *base.State) {
	for k, v := range e.Data.All() {
		e.ApplyData(st, k, v)
	}
}
