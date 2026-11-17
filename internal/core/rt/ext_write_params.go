// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПараметрыЗаписи, которые передал код («Записать(Новый Структура("ЗапуститьПроверку"))» команды), обработчики записи
// формы читают свойством («?(ПараметрыЗаписи.Свойство("ЗапуститьПроверку"), ВОбработке, НеОтправлен)»). Запись
// сценария – кнопка, платформа передаёт только режим записи: ядро знает Свойство ложным, и допущение перебора «Свойство
// = Истина» его не перекрывало – ветка правки не исполнялась ни в одном прогоне. Данные сценария «ПараметрыЗаписи.Имя»
// (перебор «при X» сценария формы, flows/ext_witness_writeparams.go) – свойства структуры, которую платформа передаёт
// записи: «заполнено» – значение неизвестно.

// extWriteData – данные сценария key «ПараметрыЗаписи.Имя» (ok): свойство ПараметрыЗаписи записи из формы.
func (e *Engine) extWriteData(key string, value any) bool {
	k := py.Lower(py.Strip(key))
	head, n, _ := strings.Cut(k, ".")
	if head != "параметрызаписи" && head != "writeparameters" || n == "" || strings.ContainsAny(n, ".[(") {
		return false
	}
	_, name, _ := strings.Cut(py.Strip(key), ".")
	if e.extWrite == nil {
		e.extWrite = base.NewProps()
	}
	e.extWrite.Set(n, base.E(name, base.Loose(value)))
	return true
}

// extWriteParams – ПараметрыЗаписи платформы v со свойствами из данных сценария.
func (e *Engine) extWriteParams(v base.Value) base.Value {
	c, ok := v.(*base.Coll)
	if !ok || e.extWrite == nil || c.B.P() == nil {
		return v
	}
	for k, x := range e.extWrite.All() {
		c.B.P().Set(k, x)
	}
	return c
}
