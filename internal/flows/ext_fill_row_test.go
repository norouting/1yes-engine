// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ЗаполнитьЗначенияСвойств в строку табличной части с неизвестными строками.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Команда на записанном объекте копирует свойства в найденную строку участника и в строки цикла; правка убирает
// копирование. У порта – без следа; под base.Ext – изменение поля строк.
func TestExtFillRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(body string) string {
		return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n\tИсточник = Новый Структура(\"Ответственный\", Истина);\n" +
			body + "КонецПроцедуры\n"
	}
	diffs := []canon.Obj{canon.O("old_path", extFormWitPath, "new_path", extFormWitPath)}
	for _, c := range []struct{ name, fill string }{
		{"найденная строка, список свойств", "\tСтроки = Объект.Участники.НайтиСтроки(Новый Структура(\"Пользователь\", " +
			"\"а\"));\n\tЕсли Строки.Количество() > 0 Тогда\n\t\tЗаполнитьЗначенияСвойств(Строки[0], Источник, " +
			"\"Ответственный\");\n\tКонецЕсли;\n"},
		{"строка цикла, свойства источника", "\tДля Каждого Стр Из Объект.Участники Цикл\n" +
			"\t\tЗаполнитьЗначенияСвойств(Стр, Источник);\n\tКонецЦикла;\n"},
	} {
		before, after := extTsJoinRepo(t, mod(c.fill)), extTsJoinRepo(t, mod(""))
		for _, ext := range []bool{false, true} {
			base.Ext = ext
			spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{},
				"change", []any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow",
				false, "press", []any{"Заполнить"})
			_, d, err := Check(before, after, diffs, spec, "проба", CheckOpts{})
			if err != nil {
				t.Fatal(err)
			}
			hit := false
			for _, x := range list(get(d, "changes")) {
				hit = hit || pstr(get(x, "kind")) == "строки" && strings.Contains(pstr(get(x, "key")), "Ответственный")
			}
			if hit != ext {
				t.Errorf("%s, Ext=%v: изменение поля строк %v\n%s", c.name, ext, hit, canon.Encode(d))
			}
		}
	}
}
