// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Форма бизнес-процесса для задачи его точки маршрута (БСП «Бизнес-процессы и задачи»: форма задачи, «Действие...»)
// – основной реквизит формы – объект задачи («cfg:TaskObject.ЗадачаИсполнителя»), а не владельца. Сценарий формы брал
// объект владельца: реквизиты задачи («БизнесПроцесс», «ПринятаКИсполнению», «Исполнитель») ему чужие, модуль объекта и
// запись – бизнес-процесса, и ветки по реквизитам задачи решались не так, как у 1С (бенч мутантов 54:013: «Если
// ЗначениеЗаполнено(Объект.Ссылка) И ЗначениеЗаполнено(Объект.БизнесПроцесс)» у записанной задачи – ложь, ветку с
// правкой не исполнял ни один прогон). Здесь объект сценария – по типу основного реквизита формы: метаданные, модуль
// объекта, запись; форма и её модуль – владельца.

// extFormMainObject – вид и имя объекта основного реквизита формы xml («cfg:TaskObject.Имя» → "Task", "Имя"), если это
// записываемый объект (extObjKinds) другого вида или имени, чем t.name.
func extFormMainObject(xml, t, name string) (string, string, bool) {
	if !base.Ext || strings.Contains(xml, "cfg:"+t+"Object."+name+"<") {
		return "", "", false // основной реквизит – почти всегда объект владельца: без разбора формы
	}
	root, err := etree.FromText(xml)
	if err != nil {
		return "", "", false
	}
	for _, el := range root.FindAll(logform + "Attributes/" + logform + "Attribute") {
		if main, _ := el.FindText(logform + "MainAttribute"); main != "true" {
			continue
		}
		typ, _ := el.FindText(logform + "Type/{http://v8.1c.ru/8.1/data/core}Type")
		kind, n, ok := strings.Cut(strings.TrimPrefix(typ, "cfg:"), "Object.")
		if !ok || !extObjKinds[kind] || n == "" || strings.Contains(n, ".") || kind == t && n == name {
			return "", "", false
		}
		return kind, n, true
	}
	return "", "", false
}
