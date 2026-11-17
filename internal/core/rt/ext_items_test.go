// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): обращение к элементу формы, которого нет, – ошибка платформы.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extItemsArgs – форма документа с полем «Вид» (Form.xml) и модулем формы text; данные: Вид = "x".
const extItemsArgs = `{"modules": [["конфигурация", ""]], "xml": "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Form xmlns=\"http://v8.1c.ru/8.3/xcf/logform\" xmlns:v8=\"http://v8.1c.ru/8.1/data/core\"\n      xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" xmlns:cfg=\"http://v8.1c.ru/8.1/data/enterprise/current-config\">\n  <Events>\n    <Event name=\"OnCreateAtServer\">ПриСозданииНаСервере</Event>\n  </Events>\n  <ChildItems>\n    <InputField name=\"Вид\" id=\"1\"><DataPath>Объект.Вид</DataPath></InputField>\n  </ChildItems>\n  <Attributes>\n    <Attribute name=\"Объект\" id=\"1\">\n      <Type><v8:Type>cfg:DocumentObject.Тест</v8:Type></Type>\n      <MainAttribute>true</MainAttribute>\n    </Attribute>\n  </Attributes>\n</Form>", "base_xml": null, "meta": {"object": "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<MetaDataObject xmlns=\"http://v8.1c.ru/8.3/MDClasses\" xmlns:v8=\"http://v8.1c.ru/8.1/data/core\"\n                xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n  <Document uuid=\"00000000-0000-0000-0000-000000000001\">\n    <Properties><Name>Тест</Name></Properties>\n    <ChildObjects>\n      <Attribute uuid=\"1\"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>\n    </ChildObjects>\n  </Document>\n</MetaDataObject>"}, "data": {"$dict": [["Вид", "x"]]}, "existing": false, "catalog": {"common": {"подписки": "Подписки"}, "global": {}, "objects": {"Document.тест": "Тест"}}, "rights": null, "unknown_rest": false, "session": null, "session_date": null, "trace": true, "write": false, "flow": false, "react": false, "changes": null, "mech": {}, "has": ["loader"], "exact": true, "asked": {"loader": [], "fo_on": [], "enum_values": [], "reuse": [], "predefined": [], "meta_of": [], "const_types": [], "subsystem": [], "subscriptions": [], "register": [], "set_events": []}}`

// extItemsRun – прогон открытия формы с модулем text (items – элементы формы правки) → итог целиком (канонический JSON).
func extItemsRun(t *testing.T, text string, items ...any) string {
	t.Helper()
	return extItemsRunOn(t, extItemsArgs, text, items...)
}

// extItemsRunOn – extItemsRun с аргументами прогона src.
func extItemsRunOn(t *testing.T, src, text string, items ...any) string {
	t.Helper()
	v, err := canon.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		if args[i].K == "modules" {
			args[i].V = []any{[]any{"конфигурация", text}}
		}
	}
	if items != nil {
		args = append(args, canon.KV{K: "items", V: items})
	}
	return string(canon.Encode(startRunCase(args)))
}

func TestExtNoItem(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	cases := []struct {
		name, body string
		raise      bool // ошибка платформы
		cut        bool // путь оборван: Вид после обращения не скрыт
	}{
		{"нет элемента", "Элементы.Нет.Видимость = Ложь;\nЭлементы.Вид.Видимость = Ложь;\n", true, true},
		{"чтение свойства", "Если Элементы.нет.Видимость Тогда\nКонецЕсли;\nЭлементы.Вид.Видимость = Ложь;\n", true, true},
		{"элемент Form.xml", "Элементы.Вид.Видимость = Ложь;\n", false, false},
		{"добавлен кодом", "Элементы.Добавить(\"Новый\", Тип(\"ПолеФормы\"));\nЭлементы.Новый.Видимость = Ложь;\n" +
			"Элементы.Вид.Видимость = Ложь;\n", false, false},
		{"в Попытка", "Попытка\nЭлементы.Нет.Видимость = Ложь;\nИсключение\nКонецПопытки;\nЭлементы.Вид.Видимость = Ложь;\n",
			false, false},
	}
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		for _, c := range cases {
			got := extItemsRun(t, head+c.body+"КонецПроцедуры\n")
			raised := strings.Contains(got, rt.NoItem)
			hidden := strings.Contains(got, `"visible":{"Вид":false`)
			if want := c.raise && ext; raised != want {
				t.Errorf("Ext=%v %s: ошибка %v, ждали %v\n%.600s", ext, c.name, raised, want, got)
			}
			if want := !(c.cut && ext); hidden != want {
				t.Errorf("Ext=%v %s: Вид скрыт %v, ждали %v\n%.300s", ext, c.name, hidden, want, got)
			}
		}
	}
	base.Ext = true
	if got := extItemsRun(t, head+"Элементы.Нет.Видимость = Ложь;\nКонецПроцедуры\n"); !strings.Contains(got, rt.NoItem+" (Нет)") {
		t.Errorf("имя элемента – как в коде:\n%.600s", got)
	}
	// элемент объявляет форма правки (её метаданные прогон не применяет) – не ошибка
	if got := extItemsRun(t, head+"Элементы.Нет.Видимость = Ложь;\nКонецПроцедуры\n", "нет"); strings.Contains(got, rt.NoItem) {
		t.Errorf("элемент формы правки:\n%.600s", got)
	}
}

// TestExtAutoItem – элемент автозаполнения (кнопка командной панели формы, кнопка и колонка таблицы): в Form.xml его нет,
// а у 1С он есть, если команду показывает автозаполнение, – исключение «может быть», путь идёт дальше.
func TestExtAutoItem(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	src := strings.Replace(extItemsArgs, `<InputField name=\"Вид\"`,
		`<Table name=\"Список\" id=\"2\"><DataPath>Объект.Товары</DataPath></Table>\n    <InputField name=\"Вид\"`, 1)
	for _, c := range []struct {
		name, item string
		cut        bool // путь оборван
	}{
		{"кнопка формы", "ФормаРежимПросмотра", false},
		{"кнопка таблицы", "СписокСоздать", false},
		{"колонка таблицы", "СписокОтборЛевоеЗначение", false},
		{"имя формы без команды", "Форма", true},
		{"таблица без команды – сама таблица", "Список", false},
		{"другое имя", "Нет", true},
	} {
		got := extItemsRunOn(t, src, head+"Элементы."+c.item+".Видимость = Ложь;\nЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n")
		if hidden := strings.Contains(got, `"visible":{"Вид":false`) || strings.Contains(got, `"Вид":false`); hidden == c.cut {
			t.Errorf("%s: Вид скрыт %v, путь оборван – ждали %v\n%.600s", c.name, hidden, c.cut, got)
		}
	}
}
