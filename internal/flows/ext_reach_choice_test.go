// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): событие ВыборЗначения таблицы формы списка – форма открыта для выбора.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtReachChoice – правка в обработчике ВыборЗначения под проверкой режима выбора таблицы, который форма ставит из
// Параметры.РежимВыбора: прогон события – с формой, открытой для выбора.
func TestExtReachChoice(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const path = "src/cf/Documents/Тест/Forms/ФормаСписка/Ext/Form/Module.bsl"
	mod := func(x string) map[string]string {
		return map[string]string{path: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЭлементы.Список.РежимВыбора = Параметры.РежимВыбора;\nКонецПроцедуры\n\n&НаКлиенте\n" +
			"Процедура СписокВыборЗначения(Элемент, Значение, СтандартнаяОбработка)\n" +
			"\tЕсли Элементы.Список.РежимВыбора Тогда\n\t\tСообщить(\"" + x + "\");\n\tКонецЕсли;\nКонецПроцедуры\n",
			"src/cf/Documents/Тест/Forms/ФормаСписка/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <Events><Event name="OnCreateAtServer">ПриСозданииНаСервере</Event></Events>
  <ChildItems><Table name="Список" id="1"><DataPath>Список</DataPath>` +
				`<Events><Event name="ValueChoice">СписокВыборЗначения</Event></Events></Table></ChildItems>
  <Attributes><Attribute name="Список" id="1"><Type><v8:Type>cfg:DynamicList</v8:Type></Type><MainAttribute>true</MainAttribute>` +
				`<Settings xsi:type="DynamicList"><ManualQuery>false</ManualQuery><MainTable>Document.Тест</MainTable></Settings>` +
				`</Attribute></Attributes>
</Form>`}
	}
	before, after := extFormWitRepoFiles(t, mod("А")), extFormWitRepoFiles(t, mod("Б"))
	edited := py.NewDict[string, []string]()
	edited.Set(path, []string{"списоквыборзначения"})
	out, _ := extReach(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after), "Документ.Тест",
		"ФормаДокумента")
	hit := false
	for _, x := range out {
		hit = hit || strings.HasSuffix(pstr(mustGet(x, "label")), "(открыта для выбора)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Б"`)
	}
	if !hit {
		t.Errorf("нет прогона события с формой, открытой для выбора, и сообщением правки\n%s", canon.Encode(out))
	}
}
