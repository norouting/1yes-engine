// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «при X» по параметру процедуры – аргументом её вызова из модуля формы.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessArgs(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// параметр вычисляет вызов из реквизита («Не Флаг»), при открытии он истинен; правка – в ветке «Иначе»
	mod := func(v, arg string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tНастроитьОтображение();\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nПроцедура ФлагПриИзменении(Элемент)\n\tНастроитьОтображение();\n" +
			"КонецПроцедуры\n\n&НаКлиентеНаСервере\nПроцедура НастроитьОтображение()\n\tУстановитьВидимость(" + arg +
			");\nКонецПроцедуры\n\n&НаКлиентеНаСервере\nПроцедура УстановитьВидимость(Условие)\n\tЕсли Условие Тогда\n" +
			"\t\tЭлементы.Вид.Видимость = Истина;\n\tИначе\n\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	const attr = `<Attribute name="Флаг" id="2"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`
	const field = `<InputField name="Флаг" id="2"><DataPath>Флаг</DataPath>` +
		`<Events><Event name="OnChange">ФлагПриИзменении</Event></Events></InputField>`
	const doc = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"` +
		` xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Document uuid="00000000-0000-0000-0000-000000000001">
    <Properties><Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="2"><Properties><Name>Отмечен</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties>` +
		`</Attribute>
      <Form>ФормаДокумента</Form>
    </ChildObjects>
  </Document>
</MetaDataObject>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"установитьвидимость"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "установитьвидимость"}: true}
	run := func(arg string, extra ...string) []any {
		files := func(v string) map[string]string {
			return map[string]string{extFormWitPath: mod(v, arg), "src/cf/Documents/Тест.xml": doc}
		}
		before := extFormWitRepoFiles(t, files("Ложь"), extra...)
		after := extFormWitRepoFiles(t, files("Истина"), extra...)
		return extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
			NewRunner(after))
	}
	hit := func(got []any, part string) bool {
		for _, x := range got {
			if strings.Contains(pstr(mustGet(x, "label")), part) &&
				strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`) {
				return true
			}
		}
		return false
	}
	if got := run("Не Флаг", attr, field); !hit(got, "Флаг = Истина (ввод)") {
		t.Errorf("нет «при X» вводом в поле аргумента\n%s", canon.Encode(got))
	}
	if got := run("Не Объект.Отмечен"); !hit(got, "Объект.Отмечен = Истина") {
		t.Errorf("нет «при X» реквизитом объекта аргумента\n%s", canon.Encode(got))
	}
	// реквизит без поля, которому модуль ничего не присваивает, – не состояние формы: значения нет
	if got := run("Не Флаг", attr); hit(got, "Флаг = Истина") {
		t.Errorf("реквизит без поля и без присваивания – данными\n%s", canon.Encode(got))
	}
	base.Ext = false
	fs, _ := WitnessFindings(mod("Ложь", "Не Флаг"), mod("Истина", "Не Флаг"), nil)
	for _, f := range fs {
		if len(f.ExtAssume) > 0 {
			t.Errorf("без Ext – как у порта: %v", f.ExtAssume)
		}
	}
}
