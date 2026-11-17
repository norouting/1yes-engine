// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строка табличной части с неизвестными строками из поиска, индекса, ?(...).
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFoundRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// записанный объект: строки Секции неизвестны – правка поля строки, которую дал поиск
	form := func(get, v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаСервере\n" +
			"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tОтбор = Новый Структура(\"Имя\", \"А\");\n" +
			"\tСтроки = Объект.Секции.НайтиСтроки(Отбор);\n\tСтр = " + get + ";\n" +
			"\tЕсли Стр <> Неопределено Тогда\n\t\tСтр.Свернута = " + v + ";\n\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(get string) string {
		ra := NewRunner(extFormWitRepoFiles(t, form(get, "Истина")))
		rb := NewRunner(extFormWitRepoFiles(t, form(get, "Ложь")))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	for _, get := range []string{`Объект.Секции.Найти("А", "Имя")`, "Строки[0]", "Строки.Получить(0)",
		"?(Строки.Количество() = 0, Объект.Секции.Добавить(), Строки[0])",
		"?(Строки.Количество() = 0, Неопределено, Строки[0])"} {
		if got := run(get); !strings.Contains(got, `"Секции"`) || !strings.Contains(got, "Свернута") {
			t.Errorf("%s: нет поля строки\n%s", get, got)
		}
	}
	// номер в массиве найденных и ?(...) с чужим значением – не строка
	for _, get := range []string{"Строки.Найти(0)",
		"?(Строки.Количество() = 0, Новый Структура(\"Свернута\"), Строки[0])"} {
		if got := run(get); strings.Contains(got, `"Секции"`) {
			t.Errorf("%s: не строка табличной части\n%s", get, got)
		}
	}
	base.Ext = false
	if got := run("Строки[0]"); strings.Contains(got, "Свернута") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
