// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Новую группу справочника 1С создаёт группой («Создать группу» в списке, СоздатьГруппу()): ЭтоГруппа истинна уже в
// ОбработкаЗаполнения. Данные сценария ядро ставит после заполнения нового объекта, и «ЭтоГруппа = Истина» до
// обработчика не доходила: ветку «Если ЭтоГруппа» ОбработкаЗаполнения не исполнял ни один прогон, правка в ней шла «без
// изменений» (бенч мутантов 47:051). Здесь ЭтоГруппа из данных – до заполнения нового объекта; остальные данные – как
// раньше, после него (их вводит пользователь в открытой форме).

// extFolderFirst – ЭтоГруппа из данных сценария – объекту st до заполнения нового.
func (e *Engine) extFolderFirst(st *base.State) {
	if !base.Ext || !st.Obj.Has("этогруппа") {
		return
	}
	for k, v := range e.Data.All() {
		if n := journalDataKey(k); base.Get(base.StdAlias, n, n) == "этогруппа" {
			e.ApplyData(st, k, v)
		}
	}
}
