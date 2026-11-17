// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): локальная константа процедуры в переборе – её значением.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessLocal(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(op, extra string) string {
		return "Процедура П()\n\tТипК = ПредопределенноеЗначение(\"Перечисление.ВидыПлатежей.Кредит\");\n" + extra +
			"\tДля Каждого Строка Из Объект.План Цикл\n\t\tЕсли Строка.Вид = ТипК И Строка.Тип " + op +
			" \"\" Тогда\n\t\t\tСтрока.Дата = '20240101';\n\t\tКонецЕсли;\n\tКонецЦикла;\nКонецПроцедуры\n"
	}
	find := func(a, b string) string {
		fs, err := WitnessFindings(a, b, nil)
		if err != nil || len(fs) != 1 {
			t.Fatalf("находок %d, ошибка %v", len(fs), err)
		}
		return string(canon.Encode(fs[0].Canon()))
	}
	const want = `"Строка.Вид":"Перечисление.ВидыПлатежей.Кредит"`
	base.Ext = true
	if got := find(mod("=", ""), mod("<>", "")); !strings.Contains(got, want) {
		t.Errorf("нет вида «Кредит» в примере: %s", got)
	}
	// присвоено дважды – не константа
	twice := "\tЕсли Условие Тогда\n\t\tТипК = Неопределено;\n\tКонецЕсли;\n"
	if got := find(mod("=", twice), mod("<>", twice)); strings.Contains(got, want) {
		t.Errorf("присвоено дважды – не константа: %s", got)
	}
	// менеджер перечисления в переменной: «Виды.Кредит» – значение перечисления
	alias := func(op string) string {
		return "Процедура П()\n\tВиды = Перечисления.ВидыПлатежей;\n\tДля Каждого Строка Из Объект.План Цикл\n" +
			"\t\tЕсли Строка.Вид = Виды.Кредит И Строка.Тип " + op + " \"\" Тогда\n\t\t\tСтрока.Дата = '20240101';\n" +
			"\t\tКонецЕсли;\n\tКонецЦикла;\nКонецПроцедуры\n"
	}
	if got := find(alias("="), alias("<>")); !strings.Contains(got, `"Строка.Вид":"Перечисления.ВидыПлатежей.Кредит"`) {
		t.Errorf("нет вида «Кредит» по менеджеру в переменной: %s", got)
	}
	base.Ext = false
	if got := find(mod("=", ""), mod("<>", "")); strings.Contains(got, want) {
		t.Errorf("без Ext – как у порта: %s", got)
	}
}
