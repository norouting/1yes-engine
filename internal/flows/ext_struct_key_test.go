// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ключ структуры, которого в ней нет, – исключение.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtStructKey(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// обработчик колонки: pre строит структуру, процедура модуля читает её ключ, затем поле текущей строки = v
	mod := func(pre, v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаКлиенте\n" +
			"Процедура ТаблицаИмяПриИзменении(Элемент)\n\tП = Новый Структура(\"А\", 1);\n" + pre + "\n" +
			"\tСумма = Прочитать(П);\n\tТекущиеДанные = Элементы.Список.ТекущиеДанные;\n" +
			"\tЕсли ТекущиеДанные = Неопределено Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tТекущиеДанные.Свернута = " + v + ";\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nФункция Прочитать(Параметры)\n\tВозврат Параметры.Б;\nКонецФункции\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Свернута" id="1"><Type><v8:Type>xs:boolean</v8:Type></Type></Column></Columns></Attribute>`
	const tables = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"таблицаимяприизменении"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"()ТаблицаИмяПриИзменении"})
	run := func(preA, vA, preB, vB string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(preA, vA), attr, tables))
		rb := NewRunner(extFormWitRepoFiles(t, mod(preB, vB), attr, tables))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	const want = rt.NoItem + " (Б)"
	base.Ext = true
	// правка убрала ключ, который читает другая процедура: у 1С – исключение, путь обрывается
	for _, pre := range []string{"", "\tП.Вставить(\"В\", 2);", "\tП = Новый ФиксированнаяСтруктура(П);"} {
		if got := run("\tП.Вставить(\"Б\", 2);", "Истина", pre, "Истина"); !strings.Contains(got, want) {
			t.Errorf("%q: нет исключения\n%s", pre, got)
		}
	}
	// состав структуры неполон (ключ неизвестным именем, неизвестный вызов, ключ в ветке), проверка Свойство, Попытка –
	// путь идёт дальше
	for _, pre := range []string{"\tП.Вставить(Элемент.Имя, 2);", "\tЭлемент.Заполнить(П);",
		"\tЕсли Элемент.Видимость Тогда\n\t\tП.Вставить(\"Б\", 2);\n\tКонецЕсли;",
		"\tЕсли Не П.Свойство(\"Б\") Тогда\n\t\tП.Вставить(\"Б\", 2);\n\tКонецЕсли;",
		"\tПопытка\n\t\tК = П.Б;\n\tИсключение\n\tКонецПопытки;\n\tП.Вставить(\"Б\", 2);"} {
		got := run(pre, "Истина", pre, "Ложь")
		if strings.Contains(got, want) || !strings.Contains(got, "Свернута") {
			t.Errorf("%q: путь оборван\n%s", pre, got)
		}
	}
	base.Ext = false
	if got := run("\tП.Вставить(\"Б\", 2);", "Истина", "", "Истина"); strings.Contains(got, want) {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
