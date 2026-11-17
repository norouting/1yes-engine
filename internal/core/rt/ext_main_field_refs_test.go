// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): обращение «Объект.Имя» к полю, которого у объекта формы нет.
package rt_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestMainFieldRefs(t *testing.T) {
	known := func(key string) bool { return key == "номер" || key == "товары" || key == "ссылка" }
	for _, c := range []struct{ name, kind, dir, body, want string }{
		{"есть", "form", "НаСервере", "А = Объект.Номер;\nОбъект.Товары.Очистить();\nБ = Объект.Ссылка;", ""},
		{"нет", "form", "НаСервере", "А = Объект.Номр;\nОбъект.Сумма = 1;\nП2(Объект.Номр, Объект.Склад);",
			"Номр:3; Сумма:4; Склад:5"},
		{"метод и поле дальше", "form", "НаКлиенте", "Объект.Нет.Добавить();\nА = Объект.Товары.Нет2;", "Нет:3"},
		{"метод реквизита", "form", "НаКлиенте", "Если Объект.Свойство(\"Сумма\") Тогда\nКонецЕсли;\nОбъект.Нет();", ""},
		{"в Попытка", "form", "НаСервере", "Попытка\n\tА = Объект.Нет;\nИсключение\n\tБ = Объект.Нет2;\nКонецПопытки;",
			"Нет2:6"},
		{"локальная", "form", "НаСервере", "Объект = Новый Структура;\nА = Объект.Нет;", ""},
		{"без контекста", "form", "НаСервереБезКонтекста", "А = Объект.Нет;", ""},
		{"внутри #Если", "form", "НаСервере", "#Если Сервер Тогда\nА = Объект.Нет;\n#КонецЕсли", ""},
		{"не форма", "object", "НаСервере", "А = Объект.Нет;", ""},
	} {
		text := "&" + c.dir + "\nПроцедура П()\n\t" + strings.ReplaceAll(c.body, "\n", "\n\t") + "\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура П2(Объект, Б)\n\tА = Объект.Нет;\nКонецПроцедуры\n"
		ctx := base.NewModuleCtx(c.kind, "Форма", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
		var got []string
		for _, u := range rt.MainFieldRefs(ctx, "объект", known) {
			got = append(got, u.Name+":"+strconv.Itoa(u.Line))
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, g, c.want)
		}
	}
}
