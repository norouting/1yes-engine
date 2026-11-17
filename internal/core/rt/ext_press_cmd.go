// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Один обработчик на несколько команд формы – частый приём: действие разбирает Команда.Имя («Если Команда.Имя =
// "Печать" Тогда», СтрРазделить(Команда.Имя, "_")) и переключает форму на выбранное. Нажатие сценария передавало
// параметр «Команда» неизвестным: каждое нажатие проходило все ветки сразу, правка в ветке одной команды показывалась
// «может быть» под каждой нажатой (бенч мутантов 41:026). Здесь параметр – команда формы с именем, как в описании
// формы (тип – КомандаФормы: действие, которое зовут и элементом списка, проверяет ТипЗнч); остальные её свойства
// неизвестны.

// extCommandArg – параметр «Команда» действия команды формы cmd (имя в нижнем регистре), которую нажимает сценарий;
// команды нет в описании формы – неизвестно, как у порта.
func (e *Engine) extCommandArg(cmd string) base.Value {
	if e.Form == nil || e.Form.ExtCommandNames == nil {
		return base.U
	}
	name, ok := e.Form.ExtCommandNames.Get(cmd)
	if !ok {
		return base.U
	}
	return e.Rt().Pobj("formcmd", []base.NV{{N: "Имя", V: name}}, false)
}
