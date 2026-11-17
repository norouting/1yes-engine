// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): свойство или метод у реквизита простого типа, метод коллекции у реквизита
// ссылочного – исключение на пути.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extPrimRun – прогон открытия формы extItemsArgs с модулем text: у формы – реквизит Фамилия (строка), у документа –
// реквизит Контрагент (ссылка) и табличная часть Секции (поле Имя – строка); existing – документ записан (строки
// табличной части неизвестны).
func extPrimRun(t *testing.T, text string, existing bool) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", text}}
		case "xml":
			args[i].V = strings.Replace(args[i].V.(string), "</Attributes>", `<Attribute name="Фамилия" id="2">`+
				`<Type><v8:Type>xs:string</v8:Type></Type></Attribute></Attributes>`, 1)
			args[i].V = strings.Replace(args[i].V.(string), "<MainAttribute>true</MainAttribute>",
				`<MainAttribute>true</MainAttribute><Columns><AdditionalColumns table="Объект.Секции">`+
					`<Column name="Отметка" id="9"><Type><v8:Type>xs:boolean</v8:Type></Type></Column>`+
					`</AdditionalColumns></Columns>`, 1)
		case "meta":
			m := args[i].V.(canon.Obj)
			m[0].V = strings.Replace(m[0].V.(string), "</ChildObjects>", `<Attribute uuid="4"><Properties>`+
				`<Name>Контрагент</Name><Type><v8:Type>cfg:CatalogRef.Товары</v8:Type></Type></Properties></Attribute>`+
				`<TabularSection uuid="2"><Properties>`+
				`<Name>Секции</Name></Properties><ChildObjects><Attribute uuid="3"><Properties><Name>Имя</Name><Type>`+
				`<v8:Type>xs:string</v8:Type></Type></Properties></Attribute></ChildObjects></TabularSection>`+
				`</ChildObjects>`, 1)
		case "existing":
			args[i].V = existing
		}
	}
	a := startRunArgs(rt.NewShared(), args)
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtPrimMember(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	const check = "\n&НаСервере\nПроцедура Проверить(Объект)\nА = Объект.Вид.Поле;\nКонецПроцедуры\n"
	cases := []struct {
		name, body, raise string // raise – имя в ошибке; "" – путь идёт дальше
		existing          bool
	}{
		{"метод реквизита-строки", "Если Объект.Вид.Пустая() Тогда\nА = 1;\nКонецЕсли;\n", "Пустая", false},
		{"свойство", "А = Объект.Вид.Длина;\n", "Длина", false},
		{"присваивание свойству", "Объект.Вид.Поле = 1;\n", "Поле", false},
		{"реквизит формы", "А = Фамилия.Пустая();\n", "Пустая", false},
		{"стандартный реквизит", "А = Объект.Дата.Год;\n", "Год", false},
		{"поле строки табличной части", "Для Каждого Стр Из Объект.Секции Цикл\nА = Стр.Имя.Пустая();\nКонецЦикла;\n",
			"Пустая", true},
		{"функция над реквизитом", "А = СтрДлина(Объект.Вид) + СтрДлина(Фамилия);\nБ = Объект.Ссылка.Пустая();\n" +
			"В = Объект.Секции.Количество();\n", "", false},
		{"внутри Попытка", "Попытка\nА = Объект.Вид.Пустая();\nИсключение\nКонецПопытки;\n", "", false},
		{"параметр с именем Объект", "Проверить(Новый Структура(\"Вид\", Новый Структура(\"Поле\", 1)));\n", "", false},
		{"переменная с именем реквизита", "Фамилия = Новый Массив;\nФамилия.Добавить(1);\n", "", false},
		{"процедура без контекста", "Проверить(Параметры.Список);\n", "", false},
	}
	for _, c := range cases {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			text := head + c.body + tail
			if strings.Contains(c.body, "Проверить(Новый Структура(\"Вид\", Новый") {
				text += check
			} else if strings.Contains(c.body, "Проверить(") {
				text += "\n&НаСервереБезКонтекста\nПроцедура Проверить(Значение)\nФамилия = Значение;\n" +
					"А = Фамилия.Количество();\nКонецПроцедуры\n"
			}
			got := extPrimRun(t, text, c.existing)
			want := c.raise != "" && ext
			raised := strings.Contains(got, rt.ExtNotObject)
			hidden := strings.Contains(got, `"visible":{"Вид":false`)
			// цикл по неизвестным строкам: строк может не быть – путь без исключения тоже есть
			text = rt.ExtNotObject + " (" + c.raise + ")"
			if raised != want || hidden == want && !c.existing || want && !strings.Contains(got, text) {
				t.Errorf("Ext=%v %s: ошибка %v, Вид скрыт %v, ждали ошибку %v\n%.600s", ext, c.name, raised, hidden,
					want, got)
			}
		}
	}
	// реквизит ссылочного типа и стандартный Ссылка: метод коллекции – «Метод объекта не обнаружен» (мутант 19:059)
	for _, c := range []struct{ name, body, raise string }{
		{"метод таблицы у ссылки", "А = Объект.Контрагент.НайтиСтроки(Новый Структура);\n", "НайтиСтроки"},
		{"метод у стандартного реквизита Ссылка", "Объект.Ссылка.Очистить();\n", "Очистить"},
		{"методы и свойство ссылки", "А = Объект.Контрагент.Пустая() И Объект.Контрагент.Наименование = \"\";\n" +
			"Б = Объект.Ссылка.Метаданные();\nВ = Объект.Ссылка.МоментВремени();\n" +
			"Г = Объект.Контрагент.ПолноеНаименование();\n", ""},
		{"внутри Попытка", "Попытка\nОбъект.Контрагент.Очистить();\nИсключение\nКонецПопытки;\n", ""},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extPrimRun(t, head+c.body+tail, false)
			want := c.raise != "" && ext
			if raised := strings.Contains(got, rt.NoMethod); raised != want ||
				want && !strings.Contains(got, rt.NoMethod+" ("+c.raise+")") {
				t.Errorf("Ext=%v %s: ошибка %v, ждали %v\n%.600s", ext, c.name, raised, want, got)
			}
		}
	}
	// модуль объекта: реквизит Артикул – строка, Состав – табличная часть
	for _, c := range []struct {
		name, module string
		raise        bool
	}{
		{"реквизит по имени", "Если Артикул.Пустая() Тогда\nКонецЕсли;\n", true},
		{"ЭтотОбъект.Реквизит", "А = ЭтотОбъект.Артикул.Длина;\n", true},
		{"стандартный реквизит по имени", "Если Наименование.Пустая() Тогда\nКонецЕсли;\n", true},
		{"ЭтотОбъект.ПометкаУдаления", "А = ЭтотОбъект.ПометкаУдаления.Пустая();\n", true},
		{"метод коллекции у Ссылка", "А = Ссылка.Выгрузить();\n", true},
		{"методы ссылки", "А = Ссылка.Пустая();\nБ = ЭтотОбъект.Ссылка.УникальныйИдентификатор();\n", false},
		{"табличная часть и функция", "А = Состав.Количество();\nБ = СтрДлина(Артикул);\n", false},
		{"Перем с именем реквизита", "Перем Артикул;\nАртикул = Новый Массив;\nАртикул.Добавить(1);\n", false},
		// присваивание и переменная цикла пишут в реквизит с приведением к строке (проба 1С 8.3.27)
		{"присваивание имени реквизита", "Артикул = Новый Структура(\"А\", 1);\nАртикул.Вставить(\"Б\", 2);\n", true},
		{"переменная цикла", "Набор = Новый Массив;\nНабор.Добавить(Новый Структура);\n" +
			"Для Каждого Артикул Из Набор Цикл\nАртикул.Вставить(\"Б\", 2);\nКонецЦикла;\n", true},
		{"параметр с именем реквизита", "Проверить(Новый Структура);\nКонецПроцедуры\nПроцедура Проверить(Артикул)\n" +
			"Артикул.Вставить(\"Б\", 2);\n", false},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extObjRun(t, "", c.module, "", []string{})
			raised := strings.Contains(got, rt.ExtNotObject) || strings.Contains(got, rt.NoMethod)
			if raised != (c.raise && ext) {
				t.Errorf("Ext=%v %s: ошибка %v\n%.600s", ext, c.name, raised, got)
			}
		}
	}
}
