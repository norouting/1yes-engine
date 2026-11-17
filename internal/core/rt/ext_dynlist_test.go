// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ПриПолученииДанныхНаСервере динамического списка после открытия формы; поле
// Данные, которого может не быть, – исключение «может быть».
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

const extDynlistXML = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core"
      xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"
      xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <Events>
    <Event name="OnCreateAtServer">ПриСозданииНаСервере</Event>
  </Events>
  <ChildItems>
    <Table name="Список" id="1">
      <DataPath>Список</DataPath>
      <Events>
        <Event name="OnGetDataAtServer">СписокПриПолученииДанныхНаСервере</Event>
      </Events>
      <ChildItems>
        <LabelField name="Поле" id="2"><DataPath>Список.Поле</DataPath></LabelField>
      </ChildItems>
    </Table>
  </ChildItems>
  <Attributes>
    <Attribute name="Список" id="1">
      <Type><v8:Type>cfg:DynamicList</v8:Type></Type>
      <MainAttribute>true</MainAttribute>
      <UseAlways><Field>Список.Всегда</Field></UseAlways>
      <Settings xsi:type="DynamicList">
        <ManualQuery>false</ManualQuery>
        <DynamicDataRead>true</DynamicDataRead>
        <MainTable>Document.Тест</MainTable>
      </Settings>
    </Attribute>
  </Attributes>
</Form>`

const extDynlistModule = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
	"Список.УстановитьОбязательноеИспользование(\"Обязательное\", Истина);\nКонецПроцедуры\n\n" +
	"&НаСервереБезКонтекста\nПроцедура СписокПриПолученииДанныхНаСервере(ИмяЭлемента, Настройки, Строки)\n" +
	"Для Каждого Строка Из Строки Цикл\nДанные = Строка.Значение.Данные;\nДанные.Всегда = 1;\n" +
	"Данные.Обязательное = 2;\nА = Данные.Ссылка;\nЕсли Данные.Свойство(\"Проверенное\") Тогда\n" +
	"Данные.Проверенное = 3;\nКонецЕсли;\nДанные.Поле = 4;\nБ = Данные[\"Другое\"];\nКонецЦикла;\nКонецПроцедуры\n"

func extDynlistRun(t *testing.T) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", extDynlistModule}}
		case "xml":
			args[i].V = extDynlistXML
		case "data":
			args[i].V = canon.O("$dict", []any{})
		}
	}
	return string(canon.Encode(startRunCase(args)))
}

func TestExtDynlist(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		got := extDynlistRun(t)
		for _, f := range []string{"Поле", "Другое", "Всегда", "Обязательное", "Ссылка", "Проверенное"} {
			want := ext && (f == "Поле" || f == "Другое")
			if has := strings.Contains(got, rt.NoItem+" ("+f+")"); has != want {
				t.Errorf("Ext=%v %s: исключение %v, ждали %v\n%.3000s", ext, f, has, want, got)
			}
		}
		if has := strings.Contains(got, "Получение данных: Список"); has != ext {
			t.Errorf("Ext=%v: этап получения данных %v", ext, has)
		}
	}
}
