// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «заполнено» у табличной части в данных сценария – одна строка; подпись
// «при X» со значением системного перечисления – парой имён.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extTsDoc – документ Тест с реквизитом Вид и табличной частью Секции (Имя, Свернута).
const extTsDoc = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
	`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Document uuid="00000000-0000-0000-0000-000000000001"><Properties>` +
	`<Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>` +
	`<ChildObjects><Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type>` +
	`</Properties></Attribute><TabularSection uuid="2"><Properties><Name>Секции</Name></Properties><ChildObjects>` +
	`<Attribute uuid="3"><Properties><Name>Имя</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>` +
	`<Attribute uuid="4"><Properties><Name>Свернута</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties>` +
	`</Attribute></ChildObjects></TabularSection><Form>ФормаДокумента</Form></ChildObjects></Document></MetaDataObject>`

func TestExtTsFilled(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// команда: заполненную табличную часть перезаполняет только после «Да» – правка обращает условие ответа
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := "Процедура ЗаполнитьСекции() Экспорт\n\tСекции.Очистить();\n\tДля Каждого Х Из ОбщийМодуль.Данные() Цикл\n" +
		"\t\tС = Секции.Добавить();\n\t\tС.Свернута = Истина;\n\tКонецЦикла;\nКонецПроцедуры\n"
	form := func(c string) string {
		return "&НаКлиенте\nАсинх Процедура КомандаЗаполнить(Команда)\n\tЕсли ЗначениеЗаполнено(Объект.Секции) Тогда\n" +
			"\t\tОбещание = ВопросАсинх(\"?\", РежимДиалогаВопрос.ДаНет, , КодВозвратаДиалога.Да);\n" +
			"\t\tРезультат = Ждать Обещание;\n\t\tЕсли " + c + " Тогда\n\t\t\tЗаполнить();\n\t\tКонецЕсли;\n\tИначе\n" +
			"\t\tЗаполнить();\n\tКонецЕсли;\nКонецПроцедуры\n&НаСервере\nПроцедура Заполнить()\n" +
			"\tДокументОбъект = РеквизитФормыВЗначение(\"Объект\");\n\tДокументОбъект.ЗаполнитьСекции();\n" +
			"\tЗначениеВРеквизитФормы(ДокументОбъект, \"Объект\");\nКонецПроцедуры\n"
	}
	a, b := form("Результат = КодВозвратаДиалога.Да"), form("Не (Результат = КодВозвратаДиалога.Да)")
	cmd := `<Commands><Command name="КомандаЗаполнить" id="5"><Action>КомандаЗаполнить</Action></Command></Commands>`
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: text, om: obj, "src/cf/Documents/Тест.xml": extTsDoc}
	}
	before, after := extFormWitRepoFiles(t, repo(a), cmd), extFormWitRepoFiles(t, repo(b), cmd)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командазаполнить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаЗаполнить"})
	ran := map[Proc]bool{{extFormWitPath, "командазаполнить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаЗаполнить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		if strings.Contains(label, "КодВозвратаДиалога.Да = ") {
			t.Errorf("значение перечисления – отдельным именем в подписи: %s", label)
		}
		hit = hit || strings.Contains(label, "Объект.Секции = заполнено") &&
			strings.Contains(label, "Результат = КодВозвратаДиалога.Да") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Секции","=","Свернута"`)
	}
	if !hit {
		t.Errorf("нет перезаполнения табличной части «при Результат = КодВозвратаДиалога.Да»\n%s", canon.Encode(got))
	}
	if s := string(canon.Encode(got)); !strings.Contains(s, "Результат <> КодВозвратаДиалога.Да") {
		t.Errorf("нет подписи «ответ – не Да»\n%s", s)
	}
}
