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

// Параметр открытия, которого форма не объявляет (у 1С он всё равно в Параметрах при создании формы:
// «ЗаполнитьЗначенияСвойств(Участник, Параметры)»), порт по данным сценария держит строкой: «Параметры.Роль» =
// «Перечисление.Роли.Заемщик» (так значение пишут в коде и в ПредопределенноеЗначение, так его ставит перебор «при X»)
// – строка, и сравнение реквизита формы, в который код скопировал параметр, с этим значением перечисления ложно (бенч
// мутантов 57:009). Здесь полная запись значения перечисления конфигурации у параметра без типа – это значение
// (ext_enum_data.go).

// extParamEnum – значение данных value параметра без типа – полная запись значения перечисления конфигурации: это
// значение (ok).
func (e *Engine) extParamEnum(value any, key string) (base.Value, bool) {
	s, ok := value.(string)
	if !ok {
		return nil, false
	}
	parts := strings.Split(py.Strip(s), ".")
	if len(parts) != 3 {
		return nil, false
	}
	typ := py.Strip(parts[1])
	if _, _, ok := extEnumData(s, typ); !ok || len(e.EnumList(typ)) == 0 {
		return nil, false
	}
	return e.Convert(s, []string{"cfg:EnumRef." + typ}, key), true
}
