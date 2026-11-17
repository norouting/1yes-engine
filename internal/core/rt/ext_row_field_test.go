// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле, которого у строки табличной части нет, в цикле по неизвестным строкам –
// исключение на пути.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestExtNoRowField(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"Для Каждого Стр Из Объект.Секции Цикл\n"
	const tail = "КонецЦикла;\nЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	for _, c := range []struct{ name, body, raise string }{ // raise – имя в ошибке; "" – путь идёт дальше
		{"чтение поля другой табличной части", "Если Стр.Использование Тогда\nА = 1;\nКонецЕсли;\n", "Использование"},
		{"присваивание", "Стр.Адрес = 1;\n", "Адрес"},
		{"колонка и номер строки", "А = Стр.Имя + Стр.НомерСтроки;\nСтр.Имя = \"\";\n", ""},
		{"дополнительная колонка формы", "Стр.Отметка = Истина;\n", ""},
		{"внутри Попытка", "Попытка\nА = Стр.Использование;\nИсключение\nКонецПопытки;\n", ""},
		{"переменная не цикла", "Строка = Новый Структура(\"Использование\", 1);\nА = Строка.Использование;\n", ""},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extPrimRun(t, head+c.body+tail, true)
			want := c.raise != "" && ext
			text := rt.NoItem + " (" + c.raise + ")"
			// строк может не быть: путь без исключения тоже есть, Вид скрыт в любом случае
			if strings.Contains(got, rt.NoItem) != want || want && !strings.Contains(got, text) ||
				!strings.Contains(got, `"visible":{"Вид":false`) {
				t.Errorf("Ext=%v %s: ждали ошибку %v\n%.800s", ext, c.name, want, got)
			}
		}
	}
}
