// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Ключ структуры, которого в ней нет: «П = Новый Структура; П.Вставить("Адрес", А); ... П.ТипОбъекта» – у 1С исключение
// платформы «Поле объекта не обнаружено (ТипОбъекта)», путь обрывается. У Python чтение такого ключа – неизвестное
// значение, и правка, которая убрала или переименовала ключ структуры параметров (а читатель – другая процедура,
// часто другого модуля), была «без изменений». Только структура, которую создал код («Новый Структура» на этом пути) и
// все ключи которой на пути известны: ключ, вставленный неизвестным именем, неизвестный вызов, которому её передали,
// и ветка, где ключ мог появиться, делают состав неполным – не исключение. Структуры платформы (ДополнительныеСвойства,
// параметры формы, данные сценария) пополняет код, которого прогон не видит, – тоже нет. Внутри Попытка – ничего.

// extNewStruct – структура c создана кодом («Новый Структура», «Новый ФиксированнаяСтруктура»).
func (e *Engine) extNewStruct(c *base.Coll) {
	if e.extStructs == nil {
		e.extStructs = map[*base.Coll]bool{}
	}
	e.extStructs[c] = true
}

// extNoKey – чтение ключа key (text – как в коде) структуры v, которого в ней нет (вызывать, когда ключ не нашёлся).
func (e *Engine) extNoKey(v *base.Coll, key, text string, st *base.State) {
	if !e.extStructs[v] || !e.extMissingOn(key) || st.R(v).Partial != 0 {
		return
	}
	what := OptStr{V: NoItem + " (" + text + ")", Ok: true}
	e.Trace.Raise(what, e.CurLine, false)
	panic(&base.Raise{What: what.V})
}
