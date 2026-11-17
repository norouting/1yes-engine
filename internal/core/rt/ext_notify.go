// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Описание оповещения, переданное в вызов, которого исполнитель сам не исполняет (диалог платформы: ПоказатьВопрос,
// ПоказатьПредупреждение, ОткрытьФорму с оповещением о закрытии, ввод значения, помещение файла; вызов другого
// модуля), платформа вызовет потом – когда пользователь ответит, закроет форму, выберет файл. Без этого продолжения
// диалогов («ПослеВопроса», «...Завершение») не исполнял ни один прогон flows, и правка в них в отчёт не попадала.
// Процедура оповещения исполняется сразу после вызова как действие платформы, результат неизвестен (что ответит
// пользователь, решает он). Только прогоны flows (Exact): форма-прототип показывает форму до ответа. При записи
// сценария вопрос по-прежнему отвечает кнопкой по умолчанию (questionAsk).

const extNotifyDepth = 3 // продолжений одно в другом (оповещение из продолжения)

// extNotifyAfter – продолжения описаний оповещения среди аргументов vals вызова, который исполнитель не исполнил.
func (e *Engine) extNotifyAfter(vals []base.Value, st *base.State) {
	if !base.Ext || !e.Exact || e.Writing != "" || e.extNotifyLevel >= extNotifyDepth {
		return
	}
	for _, v := range vals {
		if c, ok := v.(*base.Coll); ok && c.Kind == "p:notify" {
			func() {
				e.extNotifyLevel++
				defer func() { e.extNotifyLevel-- }()
				e.notifyCall(v, base.U, st)
			}()
		}
	}
}
