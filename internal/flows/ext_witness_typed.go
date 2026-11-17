// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Правка сравнения подменила имя: «ЭтоЗаемщик = (ЭтотОбъект.Роль = ПредопределенноеЗначение("Перечисление.Роли.
// Заемщик"))» → «ЭтотОбъект.Клиент = ...», а Клиент – ссылка на справочник. Перебор давал новому имени константу
// сравнения – значение перечисления, которого у реквизита такого типа не бывает: различающий пример «при Клиент =
// Заемщик, Роль = пусто» – состояние, которого у формы нет, и прогон по нему ничего не показал, хотя при Роль = Заемщик
// до правки флаг Истина, после – Ложь (бенч мутантов 57:009). Здесь константа предопределённого значения
// (перечисление, справочник, план видов характеристик, план счетов) – в домене имени, только если среди типов имени
// есть ссылка того же вида и объекта; типы – метаданные реквизита объекта, у модуля формы – и реквизиты формы.

// extRefTypes – вид менеджера предопределённого значения (ключ wItem, wManagers) → префикс типа ссылки (в нижнем
// регистре).
var extRefTypes = map[string]string{
	"перечисления": "cfg:enumref.",
	"enums":        "cfg:enumref.",
	"справочники":  "cfg:catalogref.",
	"catalogs":     "cfg:catalogref.",
	"планывидовхарактеристик":     "cfg:chartofcharacteristictypesref.",
	"chartsofcharacteristictypes": "cfg:chartofcharacteristictypesref.",
	"планысчетов":                 "cfg:chartofaccountsref.",
	"chartsofaccounts":            "cfg:chartofaccountsref.",
}

// extDomainTyped – домен dom имени с типами types без предопределённых значений, которых у этих типов не бывает; типы
// неизвестны или среди них не только ссылки и простые – домен как есть.
func extDomainTyped(dom []any, types []string) []any {
	if len(types) == 0 {
		return dom
	}
	low := make([]string, len(types))
	for i, t := range types {
		low[i] = py.Lower(t)
		ref := strings.HasPrefix(low[i], "cfg:") && strings.Contains(low[i], "ref.")
		if !ref && !strings.HasPrefix(low[i], "xs:") {
			return dom // любая ссылка, таблица, хранилище – константа может подойти
		}
	}
	out := dom[:0:0]
	for _, v := range dom {
		if it, ok := v.(*wItem); ok {
			bits := strings.Split(it.key, ".")
			if pre, ok := extRefTypes[bits[0]]; ok && len(bits) == 3 && !slices.Contains(low, pre+bits[1]) {
				continue
			}
		}
		out = append(out, v)
	}
	return out
}

// extFormTypes – типы реквизитов формы модуля path по имени, как его пишет код модуля: «имя», «ЭтотОбъект.Имя»,
// «ЭтаФорма.Имя» (ключи перебора).
func extFormTypes(r *source.Repo, path string) map[string][]string {
	out := map[string][]string{}
	text, ok := extReadText(r, strings.TrimSuffix(path, "/Module.bsl")+".xml")
	if !ok || text == "" {
		return out
	}
	root, err := etree.FromText(text)
	if err != nil {
		return out
	}
	for _, el := range root.FindAll(logform + "Attributes/" + logform + "Attribute") {
		name, _ := el.Get("name")
		if name == "" {
			continue
		}
		var types []string
		for _, t := range el.FindAll(logform + "Type/{http://v8.1c.ru/8.1/data/core}Type") {
			types = append(types, py.Strip(t.Text))
		}
		if len(types) == 0 {
			continue
		}
		n := py.Lower(name)
		for _, k := range []string{n, "этотобъект." + n, "thisobject." + n, "этаформа." + n, "thisform." + n} {
			out[k] = types
		}
	}
	return out
}
