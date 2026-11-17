// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): отбор и параметры динамического списка формы – в итоге открытия.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtDynlistFilter – форма списка ставит списку отбор (элемент отбора, как библиотечные помощники) и параметр
// запроса: правка значения отбора и параметра видна.
func TestExtDynlistFilter(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const path = "src/cf/Documents/Тест/Forms/ФормаСписка/Ext/Form/Module.bsl"
	mod := func(v, p string) map[string]string {
		return map[string]string{path: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЭлемент = Список.Отбор.Элементы.Добавить(Тип(\"ЭлементОтбораКомпоновкиДанных\"));\n" +
			"\tЭлемент.ЛевоеЗначение = Новый ПолеКомпоновкиДанных(\"Вид\");\n" +
			"\tЭлемент.ВидСравнения = ВидСравненияКомпоновкиДанных.Равно;\n\tЭлемент.ПравоеЗначение = \"" + v + "\";\n" +
			"\tЭлемент.Использование = Истина;\n" +
			"\tСписок.Параметры.УстановитьЗначениеПараметра(\"Порог\", " + p + ");\nКонецПроцедуры\n",
			"src/cf/Documents/Тест/Forms/ФормаСписка/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <Events><Event name="OnCreateAtServer">ПриСозданииНаСервере</Event></Events>
  <ChildItems><Table name="Список" id="1"><DataPath>Список</DataPath></Table></ChildItems>
  <Attributes><Attribute name="Список" id="1"><Type><v8:Type>cfg:DynamicList</v8:Type></Type><MainAttribute>true</MainAttribute>` +
				`<Settings xsi:type="DynamicList"><ManualQuery>true</ManualQuery>` +
				`<QueryText>ВЫБРАТЬ Т.Ссылка ИЗ Документ.Тест КАК Т ГДЕ Т.Номер &gt; &amp;Порог</QueryText>` +
				`<MainTable>Document.Тест</MainTable></Settings></Attribute></Attributes>
</Form>`}
	}
	edited := py.NewDict[string, []string]()
	edited.Set(path, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", "ФормаСписка", "existing", false, "data", canon.Obj{},
		"change", []any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(a, b map[string]string) string {
		x := extRunPair(spec, "сценарий формы", "variant", NewRunner(extFormWitRepoFiles(t, a)),
			NewRunner(extFormWitRepoFiles(t, b)), edited)
		return string(canon.Encode(mustGet(x, "changes")))
	}
	got := run(mod("А", "1"), mod("Б", "2"))
	for _, w := range []string{`["Список","отбор"],"a":"Вид = «А»","b":"Вид = «Б»"`,
		`["Список","параметры"],"a":"Порог = 1","b":"Порог = 2"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %s\n%s", w, got)
		}
	}
	if got := run(mod("А", "1"), mod("А", "1")); got != "[]" && got != "null" {
		t.Errorf("та же форма – разница\n%s", got)
	}
}
