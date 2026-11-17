// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/py"

// extStdNames – стандартные реквизиты объектов (их нет в реквизитах метаданных): ключ → имя, как его пишет платформа.
// Иначе в журнале реквизит – под ключом в нижнем регистре, а тот же реквизит, поставленный по имени из кода, – под
// своим написанием: одно поле в отчёте двумя пунктами («Исполнитель: X → нет», «исполнитель: нет → Y»).
var extStdNames = func() map[string]string {
	out := map[string]string{}
	for _, n := range []string{"Ссылка", "Номер", "Дата", "Проведен", "ПометкаУдаления", "Код", "Наименование",
		"Родитель", "Владелец", "ЭтоГруппа", "Предопределенный", "ИмяПредопределенныхДанных", "ВерсияДанных",
		"Выполнена", "БизнесПроцесс", "ТочкаМаршрута", "Стартован", "Завершен", "ВедущаяЗадача", "ГоловнаяЗадача",
		"ТипЗначения", "Порядок", "Забалансовый", "Период", "Регистратор", "Активность", "НомерСтроки"} {
		out[py.Lower(n)] = n
	}
	return out
}()

// extStdName – имя стандартного реквизита по ключу; "" – не стандартный.
func extStdName(key string) string { return extStdNames[key] }
