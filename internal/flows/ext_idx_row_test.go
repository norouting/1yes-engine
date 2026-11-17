// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле строки табличной части объекта по индексу.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Команда ставит поле строки по номеру, которого ядро не знает (параметр сеанса), и по номеру 0 у записанного объекта
// (строк не знаем); правка меняет значение. У порта строка неизвестна – без следа; под base.Ext – изменение поля строк.
func TestExtIdxRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		name, idx string
		existing  bool
	}{{"номер неизвестен", "ПараметрыСеанса.НомерСтроки - 1", false}, {"номер неизвестен, записанный",
		"ПараметрыСеанса.НомерСтроки - 1", true}, {"строки записанного", "0", true}} {
		mod := func(b string) string {
			return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
				"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n\tОбъект.Участники[" + c.idx + "].Ответственный = " + b +
				";\nКонецПроцедуры\n"
		}
		before := extTsJoinRepo(t, mod("Истина"))
		after := extTsJoinRepo(t, mod("Ложь"))
		diffs := []canon.Obj{canon.O("old_path", extFormWitPath, "new_path", extFormWitPath)}
		for _, ext := range []bool{false, true} {
			base.Ext = ext
			spec := canon.O("base", "Документ.Тест", "form", nil, "existing", c.existing, "data", canon.Obj{},
				"change", []any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow",
				false, "press", []any{"Заполнить"})
			_, d, err := Check(before, after, diffs, spec, "проба", CheckOpts{})
			if err != nil {
				t.Fatal(err)
			}
			var rows []string
			for _, x := range list(get(d, "changes")) {
				if pstr(get(x, "kind")) == "строки" && strings.Contains(pstr(get(x, "key")), "Ответственный") {
					rows = append(rows, pstr(get(x, "a"))+" → "+pstr(get(x, "b")))
				}
			}
			if ext != (len(rows) == 1 && strings.TrimSuffix(rows[0], "?") == "Истина → Ложь") || !ext && len(rows) > 0 {
				t.Errorf("%s, Ext=%v: поле строк %v\n%s", c.name, ext, rows, canon.Encode(d))
			}
		}
	}
}
