// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): синтаксис, который разбор порта берёт, а 1С – нет, – случаи проб CheckConfig
// 8.3.27 cprobe45–47 и cprobe50 (01.11).
package rt_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestExtCompileSyntax(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"унарные подряд", "Процедура П()\n\tА = - - Б;\n\tА = Б * - - В;\n\tА = Б - - В;\n\tА = Не -Б;\n" +
			"\tА = Б И Не Не В;\n\tА = (- - Б);\n\tА = Список[Не Не Б];\n\tА = - - - Б;\nКонецПроцедуры\n",
			"2 " + rt.ExprWant + "; 3 " + rt.ExprErr + "; 6 " + rt.ExprErr + "; 7 " + rt.ExprErr + "; 8 " + rt.ExprWant +
				"; 9 " + rt.ExprWant},
		{"унарные: начало выражения", "Функция Ф()\n\tДля Инд = - - 1 По 2 Цикл\n\tКонецЦикла;\n\tА = Б = - - В;\n" +
			"\tВызватьИсключение - - 1;\n\tВозврат Не Не 1;\nКонецФункции\n",
			"2 " + rt.ExprWant + "; 4 " + rt.ExprErr + "; 5 " + rt.RaiseOut + "; 6 " + rt.ExprWant},
		{"унарные по веткам #Если – не судим", "Процедура П()\n\tА = -\n#Если Сервер Тогда\n\t-1;\n#Иначе\n\tБ;\n" +
			"#КонецЕсли\nКонецПроцедуры\n", ""},
		{"Перейти без тильды", "Процедура П()\n\tПерейти М;\n\t~М:\n\tПерейти ~М;\nКонецПроцедуры\n", "2 " + rt.LabelWant},
		{"пробел за тильдой", "Процедура П()\n\tПерейти ~ М;\n\t~ М:\n\tА = \"~ М\"; // ~ М\n\tБ = \"а\n\t|~ М\";\nКонецПроцедуры\n",
			"2 " + rt.WantSemi + "; 3 " + rt.WantColon},
		{"за вызовом, индексом и константой", "Процедура П()\n\tА = Ф()();\n\tА = Список[0]();\n\tА = ?(Б, 1, 2)[0];\n" +
			"\tА = Строка(1)[0];\n\tА = Ф()[0];\n\tА = СтрНайти(\"а\", \"б\")[0];\n\tА = \"а\".Длина;\n\tА = Истина.А;\n" +
			"\tА = Структура.Истина;\n\tА = ?(Б, 1, 2).А;\n\tА = Ф() [0];\nКонецПроцедуры\n",
			"2 " + rt.UnknownOp + "; 3 " + rt.UnknownOp + "; 4 " + rt.UnknownOp + "; 5 " + rt.UnknownOp + "; 8 " +
				rt.UnknownOp + "; 9 " + rt.UnknownOp},
		{"Выполнить", "Процедура П()\n\tВыполнить = 1;\n\tВыполнить(\"А = 1\");\n\tВыполнить \"А = 1\";\n" +
			"\tА = Выполнить(\"1\");\n\tП2(Выполнить(\"1\"));\n\tВыполнить(\"А\", 2);\n\tВыполнить();\n\tЗапрос.Выполнить();\n" +
			"\tВыполнить(, \"А\");\nКонецПроцедуры\n",
			"2 " + rt.ExprWant + "; 5 " + rt.ExprWant + "; 6 " + rt.UnknownOp + "; 7 " + rt.WantParen + "; 8 " + rt.ExprErr +
				"; 10 " + rt.ExprErr},
		{"«&» вне строки", "Процедура П()\n\tА = \"а\" & \"б\";\n\tА = \"ВЫБРАТЬ\n\t|ГДЕ 1 = &П\";\n\tА = 1; // &НаСервере\n" +
			"\t&НаСервере\n\tБ = \"а\n\t|б\" & \"в\";\n\tВ = \"а\n\t// &к\n\t|б\";\nКонецПроцедуры\n",
			"2 " + rt.UnknownOp + "; 6 " + rt.UnknownOp + "; 8 " + rt.UnknownOp},
		{"«&» на месте операнда", "Функция Ф()\n\tА = &П;\n\tА = Б + &П;\n\tА = Ф(&П);\n\tА = Б &П;\n\tА = Ф() &П;\n" +
			"\tВозврат &П;\nКонецФункции\n", "2 " + rt.ExprWant + "; 3 " + rt.ExprWant + "; 4 " + rt.ExprWant + "; 5 " +
			rt.UnknownOp + "; 6 " + rt.UnknownOp + "; 7 " + rt.ExprWant},
		{"ветки #Если в начале оператора – не судим", "Процедура П()\n\tА = 1 +\n#Если Сервер Тогда\n\t2;\n#Иначе\n" +
			"\t3;\n#КонецЕсли\nКонецПроцедуры\n", ""},
		{"число и «.Имя»", "Процедура П()\n\tА = 1.А;\n\tА = 1.5.А;\n\tА = 1 .А;\n\tА = 1.Б + 2;\n\tА = Список[1].А;\n\tЕсли А > 0. Тогда\n\tКонецЕсли;\n\tБ = А <> 0. И Б = 0.;\n" +
			"КонецПроцедуры\n", "2 " + rt.NumBad + "; 3 " + rt.UnknownOp + "; 4 " + rt.UnknownOp + "; 5 " + rt.NumBad},
		{"значение по умолчанию", "Процедура П1(А = (1))\nКонецПроцедуры\n\nПроцедура П2(А = -Истина, Б = -\"а\", " +
			"В = - - 1, Г = \"а\" \"б\", Д = -1, Е = -Неопределено)\nКонецПроцедуры\n\nПроцедура П3(А = 1 + 1, " +
			"Б = Истина И Ложь, В = Б)\nКонецПроцедуры\n",
			"1 " + rt.ParamConst + "; 4 " + rt.NumConstWant + "; 4 " + rt.ParamConst + "; 7 " + rt.WantParen + "; 7 " +
				rt.WantParen + "; 7 " + rt.ParamConst},
		{"оператор без вызова и присваивания", "Процедура П()\n\tА;\n\tСтруктура.Очистить;\n\tСписок[0].А;\n\tФ().А\n" +
			"\tСтруктура.Очистить();\n\tА.Б(1)[0].В = 2;\n\tВыполнить Стр;\n\tЕсли Истина Тогда\n\t\tА\n\tКонецЕсли;\n" +
			"\tБ\n&НаКлиенте\nКонецПроцедуры\n", "2 " + rt.UnknownOp + "; 3 " + rt.UnknownOp + "; 4 " + rt.UnknownOp + "; 6 " +
			rt.UnknownOp + "; 11 " + rt.UnknownOp + "; 13 " + rt.UnknownOp},
	} {
		var got []string
		for _, e := range rt.TextDeclErrors(c.text, "common") {
			got = append(got, strconv.Itoa(e.Line)+" "+e.Text)
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, g, c.want)
		}
	}
}
