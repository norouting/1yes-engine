// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле текущей строки таблицы формы («Элементы.Т.ТекущиеДанные»).
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCurRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// обработчик колонки правит поле текущей строки: таблица формы и табличная часть объекта
	mod := func(tab, v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаКлиенте\n" +
			"Процедура ТаблицаИмяПриИзменении(Элемент)\n\tТекущиеДанные = Элементы." + tab + ".ТекущиеДанные;\n" +
			"\tЕсли ТекущиеДанные = Неопределено Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tТекущиеДанные.Свернута = " + v + ";\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Свернута" id="1"><Type><v8:Type>xs:boolean</v8:Type></Type></Column></Columns></Attribute>`
	const tables = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>` +
		`<Table name="Секции" id="6"><DataPath>Объект.Секции</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"таблицаимяприизменении"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"()ТаблицаИмяПриИзменении"})
	run := func(tab string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(tab, "Истина"), attr, tables))
		rb := NewRunner(extFormWitRepoFiles(t, mod(tab, "Ложь"), attr, tables))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	for tab, want := range map[string]string{"Список": `"Список (форма)"`, "Секции": `"Секции"`} {
		if got := run(tab); !strings.Contains(got, want) || !strings.Contains(got, "Свернута") {
			t.Errorf("%s: нет поля текущей строки\n%s", tab, got)
		}
	}
	base.Ext = false
	if got := run("Список"); strings.Contains(got, "Свернута") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}

func TestExtCurField(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// обработчик колонки правит поле текущей строки напрямую, без переменной
	mod := func(tab, v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаКлиенте\n" +
			"Процедура ТаблицаИмяПриИзменении(Элемент)\n\tЭлементы." + tab + ".ТекущиеДанные.Свернута = " + v + ";\n" +
			"КонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Свернута" id="1"><Type><v8:Type>xs:boolean</v8:Type></Type></Column></Columns></Attribute>`
	const tables = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>` +
		`<Table name="Секции" id="6"><DataPath>Объект.Секции</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"таблицаимяприизменении"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"()ТаблицаИмяПриИзменении"})
	run := func(tab string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(tab, "Истина"), attr, tables))
		rb := NewRunner(extFormWitRepoFiles(t, mod(tab, "Ложь"), attr, tables))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	for tab, want := range map[string]string{"Список": `"Список (форма)"`, "Секции": `"Секции"`} {
		if got := run(tab); !strings.Contains(got, want) || !strings.Contains(got, "Свернута") {
			t.Errorf("%s: нет поля текущей строки\n%s", tab, got)
		}
	}
	base.Ext = false
	if got := run("Список"); strings.Contains(got, "Свернута") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
