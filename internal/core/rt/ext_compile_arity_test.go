// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): число аргументов функций глобального контекста – случаи проб CheckConfig
// 8.3.27 cprobe40–41 (01.11).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCompileArity(t *testing.T) {
	srv := &rt.CommonSides{Server: true}
	cases := []struct {
		name, kind, typ string
		sides           *rt.CommonSides
		body, want      string // body – тело процедуры П; want "" – ошибок нет
	}{
		{"мало", "common", "", srv, "\tА = СтрНайти(\"аб\");\n", rt.NotEnough + " (СтрНайти)"},
		{"много с пустыми позициями", "common", "", srv, "\tА = СтрНайти(\"аб\", \"б\", , , , );\n",
			rt.TooMany + " (СтрНайти)"},
		{"пустая позиция – передана", "common", "", srv, "\tА = СтрНайти(, \"б\");\n\tСообщить(, );\n", ""},
		{"процедура платформы", "common", "", srv, "\tСообщить(\"x\", , );\n", rt.TooMany + " (Сообщить)"},
		{"без аргументов", "common", "", srv, "\tА = ЗначениеЗаполнено( );\n", rt.NotEnough + " (ЗначениеЗаполнено)"},
		{"английское имя", "common", "", srv, "\tА = StrSplit(\"а,б\", \",\", Ложь, Истина);\n", rt.TooMany + " (StrSplit)"},
		{"без предела", "common", "", srv, "\tА = СтрШаблон(\"%1\", 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14);\n" +
			"\tА = Мин(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16);\n", ""},
		// встроенные функции 1С разбирает как синтаксис
		{"встроенная: лишний", "common", "", srv, "\tА = СтрДлина(\"аб\", 1);\n", rt.WantParen},
		{"встроенная: запятая за последним", "common", "", srv, "\tА = СтрДлина(\"аб\", );\n", rt.WantParen},
		{"встроенная: мало", "common", "", srv, "\tА = Лев(\"аб\");\n", rt.WantComma},
		{"встроенная: пусто", "common", "", srv, "\tА = Тип();\n", rt.ExprWant},
		{"встроенная: пустая позиция", "common", "", srv, "\tА = Окр(1.5, , 1);\n", rt.ExprWant},
		{"встроенная без параметров", "common", "", srv, "\tА = ИнформацияОбОшибке(1);\n", rt.WantParen},
		{"Дата: 1, 3, 6", "common", "", srv, "\tА = Дата(\"20200101\");\n\tА = Дата(2020, 1, 1);\n" +
			"\tА = Дата(2020, 1, 1, 0, 0, 0);\n", ""},
		{"Дата: 2", "common", "", srv, "\tА = Дата(2020, 1);\n", rt.WantComma},
		{"Вычислить: пусто", "common", "", srv, "\tА = Вычислить();\n", rt.ExprWant},
		{"Вычислить: два", "common", "", srv, "\tА = Вычислить(\"1\", 2);\n", rt.WantParen},
		{"Pow: один", "common", "", srv, "\tА = Pow(2);\n", rt.WantComma},
		{"Sqrt: запятая за последним", "common", "", srv, "\tА = Sqrt(4, );\n", rt.WantParen},
		{"математика и Вычислить", "common", "", srv, "\tА = Pow(2, 3) + Sqrt(4) + Log10(1) + Вычислить(\"1\");\n", ""},
		{"Дата: 7", "common", "", srv, "\tА = Дата(2020, 1, 1, 0, 0, 0, 0);\n", rt.WantParen},
		// сторона, где компилируется процедура
		{"сервер берёт два", "common", "", srv, "\tА = МестноеВремя(1, 2);\n", ""},
		{"клиент – один", "form", "", nil, "&НаКлиенте\nПроцедура К()\n\tА = МестноеВремя(1, 2);\nКонецПроцедуры\n",
			rt.TooMany + " (МестноеВремя)"},
		{"клиентская функция", "form", "", nil, "&НаКлиенте\nПроцедура К()\n\tПоказатьВопрос(, );\n\tПоказатьВопрос(, , );\n" +
			"КонецПроцедуры\n", rt.NotEnough + " (ПоказатьВопрос)"},
		{"клиентская на сервере – не по числу", "common", "", srv, "\tПоказатьВопрос(, );\n",
			rt.NotDefined + " (ПоказатьВопрос)"},
		{"модуль объекта", "object", "Catalog", nil, "\tА = СтрНайти(\"аб\");\n", rt.NotEnough + " (СтрНайти)"},
		{"процедура формы без директивы", "form", "", nil, "\tА = СтрНайти(\"аб\");\n", ""},
		{"флаги общего неизвестны", "common", "", nil, "\tА = СтрНайти(\"аб\");\n", ""},
		{"через объект – не функция платформы", "common", "", srv, "\tА = Стр.СтрНайти(\"аб\");\n", ""},
		{"экспортная процедура глобального модуля", "common", "", srv, "\tА = Глоб(1, 2, 3);\n", ""},
	}
	global := py.NewDict[string, string]()
	global.Set("глоб", "ГлобальныйМодуль")
	for _, c := range cases {
		text := c.body
		if !strings.HasPrefix(text, "&") {
			text = "Процедура П() Экспорт\n" + text + "КонецПроцедуры\n"
		}
		ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, c.typ, false)
		var got []string
		for _, e := range rt.CtxErrors(ctx, global, c.sides) {
			got = append(got, e.Text)
		}
		if s := strings.Join(got, "; "); s != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, s, c.want)
		}
	}
}
