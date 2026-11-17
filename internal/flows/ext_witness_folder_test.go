// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ЭтоГруппа справочника – реквизит перебора, данными сценария.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

func TestExtWitnessFolder(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// правка – только в ветке групп: у нового элемента ЭтоГруппа = Ложь
	mod := func(v string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tЕсли ЭтоГруппа Тогда\n\t\tНаименование = \"" + v + "\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	a, b := mod("Папка"), mod("Группа")
	fs, err := WitnessFindings(a, b, &WitnessMeta{Folders: true})
	if err != nil || len(fs) != 1 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	var data canon.Obj
	for _, in := range fs[0].Inputs {
		if v, ok := in.Get("ЭтоГруппа"); ok && v == true {
			data = in
		}
	}
	if data == nil {
		t.Fatalf("нет входа «ЭтоГруппа = Истина»: %s", canon.Encode(fs[0].Canon()))
	}
	spec := canon.O("base", "Справочник.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "write"))
	run := func(s Spec) string {
		ra, err := Scenario(extNewRowsRepo(t, a), s)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extNewRowsRepo(t, b), s)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{"src/cf/Catalogs/Тест/Ext/ObjectModule.bsl"})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	if got := run(spec); strings.Contains(got, "Папка") {
		t.Errorf("ветка групп исполнилась у нового элемента\n%s", got)
	}
	if got := run(with(spec, "data", data)); !strings.Contains(got, `"Наименование"],"a":"«Папка»","b":"«Группа»"`) {
		t.Errorf("с группой нет правки ветки групп\n%s", got)
	}
	// не объект с группами (документ) и имя, которое процедура присваивает, – не реквизит
	if fs, _ = WitnessFindings(a, b, &WitnessMeta{}); len(fs) != 1 || len(fs[0].Inputs) != 0 {
		t.Errorf("ЭтоГруппа без групп – вход: %s", canon.Encode(fs[0].Canon()))
	}
	local := func(s string) string { return strings.Replace(s, "\tЕсли", "\tЭтоГруппа = Ложь;\n\tЕсли", 1) }
	if fs, _ = WitnessFindings(local(a), local(b), &WitnessMeta{Folders: true}); len(fs) == 0 ||
		len(fs[0].Inputs) != 0 {
		t.Errorf("локальная ЭтоГруппа – вход: %v", fs)
	}
}

// TestExtFolderFirst – «ЭтоГруппа = Истина» в данных сценария доходит до ОбработкаЗаполнения нового объекта
// (core/rt/ext_folder_first.go).
func TestExtFolderFirst(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Catalogs/Тест/Ext/ObjectModule.bsl"
	obj := func(v string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
			"\tЕсли ЭтоГруппа Тогда\n\t\tВид = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	repo := func(text string) *source.Repo {
		return extFormWitRepoFiles(t, map[string]string{om: text,
			"src/cf/Catalogs/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
				`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="00000000-0000-0000-0000-000000000002">` +
				`<Properties><Name>Тест</Name><Hierarchical>true</Hierarchical><DefaultObjectForm>Catalog.Тест.Form.` +
				`ФормаЭлемента</DefaultObjectForm></Properties><ChildObjects><Attribute uuid="1"><Properties><Name>Вид` +
				`</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute><Form>ФормаЭлемента</Form>` +
				`</ChildObjects></Catalog></MetaDataObject>`,
			"src/cf/Catalogs/Тест/Forms/ФормаЭлемента/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
				`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems><InputField name="Вид" ` +
				`id="1"><DataPath>Объект.Вид</DataPath></InputField></ChildItems><Attributes><Attribute name="Объект" ` +
				`id="1"><Type><v8:Type>cfg:CatalogObject.Тест</v8:Type></Type><MainAttribute>true</MainAttribute>` +
				`</Attribute></Attributes></Form>`,
			"src/cf/Catalogs/Тест/Forms/ФормаЭлемента/Ext/Form/Module.bsl": "",
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.тест": "Тест", "Catalog.тест": "Тест"}}`,
		})
	}
	ra, rb := NewRunner(repo(obj("Папка"))), NewRunner(repo(obj("Группа")))
	spec := canon.O("base", "Справочник.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(s Spec) string {
		a, errA := caught(ra, s)
		b, errB := caught(rb, s)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		d, err := Compare(a, b, []string{om})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	if got := run(spec); strings.Contains(got, "Папка") {
		t.Errorf("ветка групп ОбработкаЗаполнения исполнилась у нового элемента\n%s", got)
	}
	if got := run(with(spec, "data", canon.O("ЭтоГруппа", true))); !strings.Contains(got,
		`"a":"«Папка»","b":"«Группа»"`) {
		t.Errorf("у новой группы ОбработкаЗаполнения не прошла ветку групп\n%s", got)
	}
}
