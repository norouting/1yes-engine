// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «Новый» с числом аргументов, под которое нет конструктора, – случаи проб
// CheckConfig 8.3.27 cprobe42–44 (01.11).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCompileCtor(t *testing.T) {
	srv := &rt.CommonSides{Server: true}
	cases := []struct {
		name, kind string
		sides      *rt.CommonSides
		body, want string // body – тело процедуры П; want "" – ошибок нет
	}{
		{"лишние", "common", srv, "\tА = Новый Запрос(1, 2, 3);\n\tА = Новый Соответствие(1, 2);\n" +
			"\tА = Новый ТаблицаЗначений(1);\n", rt.NoCtor + "; " + rt.NoCtor + "; " + rt.NoCtor},
		{"допустимые", "common", srv, "\tА = Новый Запрос;\n\tА = Новый Запрос(\"ВЫБРАТЬ 1\");\n" +
			"\tА = Новый Соответствие();\n\tА = Новый Цвет(1, 2, 3);\n", ""},
		{"без предела", "common", srv, "\tА = Новый Массив(1, 2, 3, 4, 5, 6);\n" +
			"\tА = Новый Структура(\"А, Б\", 1, 2, 3, 4, 5, 6, 7);\n", ""},
		{"пропуск в середине", "common", srv, "\tА = Новый Цвет(1, 2);\n\tА = Новый ОписаниеТипов(\"Строка\", , , , , , , );\n",
			rt.NoCtor + "; " + rt.NoCtor},
		{"пустые позиции – аргументы", "common", srv, "\tА = Новый Цвет(, , );\n\tА = Новый Запрос( );\n" +
			"\tА = Новый Запрос(, );\n", rt.NoCtor},
		{"без аргументов нельзя", "common", srv, "\tА = Новый ДвоичныеДанные;\n\tА = Новый Граница();\n", rt.NoCtor + "; " + rt.NoCtor},
		{"английское имя", "common", srv, "\tА = Новый Query(1, 2, 3);\n\tА = Новый Map(1);\n", rt.NoCtor},
		{"тип без конструктора", "common", srv, "\tА = Новый СтрокаТаблицыЗначений;\n\tА = Новый HTTPОтвет(1, 2, 3);\n", rt.NoCtor},
		// сторона, где компилируется процедура
		{"клиентский тип в клиенте", "form", nil, "&НаКлиенте\nПроцедура К()\n" +
			"\tА = Новый ОписаниеОповещения(\"П\", ЭтотОбъект, Неопределено, \"О\");\n\tА = Новый ОписаниеОповещения(\"П\");\n" +
			"\tА = Новый ОписаниеОповещения(\"П\", ЭтотОбъект);\nКонецПроцедуры\n", rt.NoCtor + "; " + rt.NoCtor},
		{"клиентский тип на сервере – не по числу", "common", srv, "\tА = Новый ОписаниеОповещения(\"П\");\n",
			rt.NotType + " (ОписаниеОповещения)"},
		{"серверный тип в клиенте – не судим", "form", nil, "&НаКлиенте\nПроцедура К()\n\tА = Новый Запрос(1, 2, 3);\n" +
			"КонецПроцедуры\n", ""},
		{"форма без директивы: тип обеих сторон", "form", nil, "\tА = Новый Соответствие(1, 2);\n", rt.NoCtor},
		{"форма без директивы: тип одной стороны", "form", nil, "\tА = Новый Запрос(1, 2, 3);\n", ""},
		{"флаги общего неизвестны", "common", nil, "\tА = Новый Соответствие(1, 2);\n\tА = Новый Граница;\n", rt.NoCtor},
		{"модуль объекта", "object", nil, "\tА = Новый Граница;\n", rt.NoCtor},
		{"под #Если", "common", srv, "#Если Сервер Тогда\n\tА = Новый Соответствие(1, 2);\n#КонецЕсли\n", ""},
		{"Новый(Тип) – не судим", "common", srv, "\tА = Новый(\"Соответствие\", Новый Массив(2));\n", ""},
	}
	global := py.NewDict[string, string]()
	for _, c := range cases {
		text := c.body
		if !strings.HasPrefix(text, "&") {
			text = "Процедура П() Экспорт\n" + text + "КонецПроцедуры\n"
		}
		typ := ""
		if c.kind == "object" {
			typ = "Catalog"
		}
		ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, typ, false)
		var got []string
		for _, e := range rt.CtxErrors(ctx, global, c.sides) {
			got = append(got, e.Text)
		}
		if s := strings.Join(got, "; "); s != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, s, c.want)
		}
	}
}
