// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «Параметры.Имя» на клиенте – параметра, которого форма не объявила.
package rt_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestFormParamRefs(t *testing.T) {
	known := func(key string) bool { return key == "организация" }
	for _, c := range []struct{ name, kind, dir, body, want string }{
		{"объявлен и стандартный", "form", "НаКлиенте", "А = Параметры.Организация;\nБ = Параметры.Ключ;\n" +
			"В = Параметры.Отбор.Склад;", ""},
		{"нет", "form", "НаКлиенте", "А = Параметры.Склад;\nПараметры.Сумма = 1;\nП2(Параметры.Склад, Параметры.Нет);",
			"Склад:3; Сумма:4; Нет:5"},
		{"на сервере", "form", "НаСервере", "А = Параметры.Склад;", ""},
		{"без директивы", "form", "", "А = Параметры.Склад;", ""},
		{"метод и проверка Свойство", "form", "НаКлиенте",
			"Если Параметры.Свойство(\"Склад\") Тогда\n\tА = Параметры.Склад;\nКонецЕсли;\n" +
				"Б = Параметры.Нет.Получить();", "Нет:6"},
		{"строка – ключ другой структуры", "form", "НаКлиенте",
			"Д = Новый Структура;\nД.Вставить(\"ТекущиеДанные\", 1);\nА = Параметры.ТекущиеДанные;", "ТекущиеДанные:5"},
		{"директива над комментарием", "form", "НаКлиенте\n// описание\n//", "А = Параметры.Нет;", "Нет:5"},
		{"в Попытка", "form", "НаКлиенте", "Попытка\n\tА = Параметры.Нет;\nИсключение\nКонецПопытки;", ""},
		{"локальная", "form", "НаКлиенте", "Параметры = Новый Структура;\nА = Параметры.Нет;", ""},
		{"внутри #Если", "form", "НаКлиенте", "#Если ВебКлиент Тогда\nА = Параметры.Нет;\n#КонецЕсли", ""},
		{"не форма", "common", "НаКлиенте", "А = Параметры.Нет;", ""},
	} {
		dir := ""
		if c.dir != "" {
			dir = "&" + c.dir + "\n"
		}
		text := dir + "Процедура П()\n\t" + strings.ReplaceAll(c.body, "\n", "\n\t") + "\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура П2(Параметры, Б)\n\tА = Параметры.Нет2;\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tА = Параметры.Склад2;\nКонецПроцедуры\n"
		ctx := base.NewModuleCtx(c.kind, "Форма", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
		var got []string
		for _, u := range rt.FormParamRefs(ctx, known) {
			got = append(got, u.Name+":"+strconv.Itoa(u.Line))
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, g, c.want)
		}
	}
}
