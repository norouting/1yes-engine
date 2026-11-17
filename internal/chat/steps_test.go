// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"strings"
	"testing"
)

// Шаги видит пользователь чата: ни кода (имён процедур и модулей, путей, шаблонов и запросов поиска), ни подсказок,
// как устроен ответ. Без Repo синонимов нет – только вид объекта.
func TestStepUserWords(t *testing.T) {
	e := &Env{Object: "Документ.ЗаказКлиента"}
	cases := map[[2]string]string{
		{"find_object", `{"query":"РеализацияТоваровУслуг"}`}: "Ищу подходящие объекты в конфигурации",
		{"object_info", `{}`}: "Изучаю устройство документа",
		{"object_info", `{"object":"РегистрНакопления.ТоварыНаСкладах"}`}: "Изучаю устройство регистра накопления",
		{"run_scenario", `{"action":"post"}`}: "Разбираю проведение документа",
		{"rules", `{}`}:                       "Разбираю условия работы документа",
		{"read_code", `{"address":"МО.ОбработкаПроверкиЗаполнения"}`}:                                  "Разбираю логику документа",
		{"read_code", `{"address":"Документ.РеализацияТоваровУслуг.ФМ.ПриСозданииНаСервере"}`}:         "Разбираю логику формы документа",
		{"read_code", `{"address":"ПродажиСервер.ПроверитьЗаказ"}`}:                                    "Изучаю общую логику конфигурации",
		{"read", `{"file_path":"src/cf/Documents/ЗаказКлиента/Forms/ФормаДокумента/Ext/Form.xml"}`}:    "Смотрю форму документа",
		{"read", `{"file_path":"cf/Documents/ЗаказКлиента/Forms/ФормаДокумента/Ext/Form/Module.bsl"}`}: "Разбираю логику формы документа",
		{"read", `{"file_path":"cf/Catalogs/Номенклатура.xml"}`}:                                       "Смотрю реквизиты справочника",
		{"read", `{"file_path":"cf/CommonModules/ПродажиСервер/Ext/Module.bsl"}`}:                      "Изучаю общую логику конфигурации",
		{"read", `{"file_path":"cf/Roles/ДобавлениеИзменениеРеализаций/Ext/Rights.xml"}`}:              "Смотрю права доступа",
		{"read", `{"file_path":"cfe/Доработки/Documents/ЗаказКлиента/Ext/ObjectModule.bsl"}`}:          "Смотрю доработки конфигурации",
		{"grep", `{"pattern":"ОбработкаПроверкиЗаполнения(","paths":["cf/Documents/ЗаказКлиента"]}`}:   "Разбираю логику документа",
		{"grep", `{"pattern":"Не указан склад отгрузки"}`}:                                             "Ищу связанные места в конфигурации",
		{"find_code", `{"text":"ТекстЗапросаТаблица","scope":"all"}`}:                                  "Ищу связанные места в конфигурации",
		{"find_code", `{"text":"Склад"}`}:             "Разбираю логику документа",
		{"glob", `{"pattern":"cf/Documents/Заказ*"}`}: "Просматриваю состав конфигурации",
	}
	leaks := []string{"cf/", ".bsl", "ОбработкаПроверкиЗаполнения", "ПриСозданииНаСервере", "ПродажиСервер",
		"Реализация", "склад", "код", "модул", "механизм", "Моделир", "расширени", "«"}
	for in, want := range cases {
		got := e.Step(in[0], in[1])
		if got != want {
			t.Errorf("%s %s: %q, ожидалось %q", in[0], in[1], got, want)
		}
		for _, leak := range leaks {
			if strings.Contains(got, leak) {
				t.Errorf("%s: в шаге %q подсказка %q", in[0], got, leak)
			}
		}
	}
}
