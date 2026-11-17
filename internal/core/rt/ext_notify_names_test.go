// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): процедура оповещения и обработчика ожидания, переданная строкой, которой нет.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestNotifyCalls(t *testing.T) {
	common := py.NewDict[string, string]()
	common.Set("общий", "Общий")
	has := func(mod, key string) bool { return mod == "общий" && key == "послеответа" }
	const own = "\n\n&НаКлиенте\nПроцедура ПослеВопроса(Результат, Параметры) Экспорт\nКонецПроцедуры\n\n" +
		"&НаКлиенте\nПроцедура Таймер()\nКонецПроцедуры\n"
	for _, c := range []struct{ name, kind, body, want string }{
		{"своя есть", "form", "А = Новый ОписаниеОповещения(\"ПослеВопроса\", ЭтотОбъект);\n" +
			"ПодключитьОбработчикОжидания(\"Таймер\", 1, Истина);", ""},
		{"своей нет", "form", "А = Новый ОписаниеОповещения(\"ПослеВопросаЗавершение\", ЭтаФорма, 1);", "ПослеВопросаЗавершение"},
		{"регистр", "form", "А = Новый ОписаниеОповещения(\"послевопроса\", ЭтотОбъект);", ""},
		{"обработчик ожидания", "form", "ПодключитьОбработчикОжидания(\"Таймер2\", 1);\nЭтаФорма.ПодключитьОбработчикОжидания(\"Т3\", 1);",
			"Таймер2; Т3"},
		{"команда", "command", "А = Новый ОписаниеОповещения(\"Нет\", ЭтотОбъект);\nПодключитьОбработчикОжидания(\"Нет\", 1);",
			"Нет"},
		{"общий модуль", "form", "А = Новый ОписаниеОповещения(\"ПослеОтвета\", Общий);\n" +
			"Б = Новый ОписаниеОповещения(\"Другое\", Общий);", "Общий.Другое"},
		{"модуль – переменная", "form", "Общий = 1;\nА = Новый ОписаниеОповещения(\"Другое\", Общий);", ""},
		{"имя выражением", "form", "А = Новый ОписаниеОповещения(\"Подключаемый_\" + Имя, ЭтотОбъект);\n" +
			"А = Новый ОписаниеОповещения(Имя, ЭтотОбъект);\nА = Новый ОписаниеОповещения(\"А.Б\", ЭтотОбъект);", ""},
		{"чужой модуль", "form", "А = Новый ОписаниеОповещения(\"Нет\", Форма);", ""},
		{"общий модуль – своих нет", "common", "А = Новый ОписаниеОповещения(\"Нет\", ЭтотОбъект);\n" +
			"ПодключитьОбработчикОжидания(\"Нет\", 1);", ""},
		{"внутри #Если", "form", "#Если Сервер Тогда\nА = Новый ОписаниеОповещения(\"Нет\", ЭтотОбъект);\n#КонецЕсли", ""},
	} {
		text := "&НаКлиенте\nПроцедура П(Имя, Форма)\n\t" + strings.ReplaceAll(c.body, "\n", "\n\t") + "\nКонецПроцедуры" + own
		ctx := base.NewModuleCtx(c.kind, "Модуль", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
		var got []string
		for _, u := range rt.NotifyCalls(ctx, common, nil, has) {
			got = append(got, u.Name)
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, g, c.want)
		}
	}
}
