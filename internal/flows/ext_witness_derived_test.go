// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): флаг формы из данных объекта – «при X» на записанном объекте.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessDerived – флаг формы вычисляет создание из реквизита объекта, правка – в команде под флагом: у нового
// объекта реквизит пуст, ядро знает флаг ложным – прогон «при Флаг = Истина» идёт на записанном объекте.
func TestExtWitnessDerived(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tФлаг = Объект.Вид = \"Особый\";\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tЕсли Флаг Тогда\n\t\tОбъект.Вид = \"" + v + "\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Флаг" id="7"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(записанный) при Флаг = Истина") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона на записанном объекте при Флаг = Истина с изменением Вид\n%s", canon.Encode(got))
	}
	// процедуру правки исполнил и сценарий записанного объекта – его «при X» есть, новый остаётся новым
	derived := map[string]bool{"флаг": true}
	vals := canon.Obj{{K: "флаг", V: true}}
	if !extWitExisting(spec, vals, derived, map[Proc]bool{}, extFormWitPath, "КомандаОтметить") {
		t.Errorf("флаг из данных объекта на новом – не записанный")
	}
	if extWitExisting(spec, vals, derived, map[Proc]bool{{extFormWitPath, "командаотметить"}: true},
		extFormWitPath, "КомандаОтметить") {
		t.Errorf("процедуру исполнил записанный – а прогон снова на записанном")
	}
}

// TestExtWitnessDerivedLocal – переменная команды – список, который функция строит по объекту целиком: у нового объекта
// размер известен (0), прогон «при Список.Количество() = 1» – на записанном объекте.
func TestExtWitnessDerivedLocal(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(n string) string {
		return "&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tСписок = Список(Объект);\n" +
			"\tЕсли Список.Количество() > " + n + " Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n\n&НаКлиентеНаСервереБезКонтекста\nФункция Список(Данные)\n\tМ = Новый Массив;\n" +
			"\tЕсли ЗначениеЗаполнено(Данные.Вид) Тогда\n\t\tМ.Добавить(Данные.Вид);\n\tКонецЕсли;\n\tВозврат М;\n" +
			"КонецФункции\n"
	}
	extra := []string{`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("0"), extra...), extFormWitRepo(t, mod("1"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(записанный) при Список.Количество() = 1") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"видимость"`)
	}
	if !hit {
		t.Errorf("нет прогона на записанном объекте при Список.Количество() = 1 с изменением видимости\n%s",
			canon.Encode(got))
	}
	if !extWitExisting(spec, canon.Obj{{K: "список.количество()", V: int64(1)}}, map[string]bool{"список": true},
		map[Proc]bool{}, extFormWitPath, "КомандаОтметить") {
		t.Errorf("член переменной из данных объекта – не записанный")
	}
}

// Выборка запроса, которому параметром передали табличную часть объекта: у нового объекта она пуста, допущение
// «Выборка.Следующий() = Истина» цикл не открывает – прогон на записанном.
func TestExtWitnessDerivedQuery(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n\tЗапрос = Новый Запрос;\n\tЗапрос.Текст = \"ВЫБРАТЬ " +
			"Т.Пользователь КАК Пользователь ПОМЕСТИТЬ ВТ ИЗ &Т КАК Т; ВЫБРАТЬ ВТ.Пользователь ИЗ ВТ КАК ВТ\";\n" +
			"\tТаблица = Объект.Участники.Выгрузить();\n\tЗапрос.УстановитьПараметр(\"Т\", Таблица);\n" +
			"\tВыборка = Запрос.Выполнить().Выбрать();\n\tПока Выборка.Следующий() Цикл\n\t\tОбъект.Вид = \"" + v +
			"\";\n\tКонецЦикла;\nКонецПроцедуры\n"
	}
	before, after := extTsJoinRepo(t, mod("А")), extTsJoinRepo(t, mod("Б"))
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"заполнитьнасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"Заполнить"})
	ran := map[Proc]bool{{extFormWitPath, "заполнитьнасервере"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: Заполнить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(записанный) при Выборка.Следующий() = Истина") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"«А»","b":"«Б»"`)
	}
	if !hit {
		t.Errorf("нет прогона на записанном объекте при Выборка.Следующий() = Истина с изменением Вид\n%s",
			canon.Encode(got))
	}
	d := extModuleDerived(wModule("Процедура П()\n\tЗапрос = Новый Запрос;\n\tЗапрос.УстановитьПараметр(\"Д\", " +
		"ТекущаяДатаСеанса());\n\tВ = Запрос.Выполнить().Выбрать();\nКонецПроцедуры\n"))
	if d["в"] || d["запрос"] {
		t.Errorf("запрос без данных объекта – из данных объекта: %v", d)
	}
}

// Прогон, которому нужна ветка нового объекта («Если Объект.Ссылка.Пустая()»), остаётся на новом, даже если допущение
// ставит и реквизит формы из данных объекта: на записанном ссылка известна, ветка закрыта (бенч мутантов 77:035).
func TestExtWitnessDerivedNew(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(op string) map[string]string {
		return map[string]string{
			extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
				"\tТек = СокрЛП(Объект.Вид);\nКонецПроцедуры\n\n" +
				"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tЕсли Объект.Ссылка.Пустая() Тогда\n" +
				"\t\tЕсли ПустаяСтрока(Объект.Имя) Тогда\n\t\t\tОбъект.Имя = \"Н\";\n" +
				"\t\tИначеЕсли НЕ ПустаяСтрока(Объект.Вид) " + op + " ПустаяСтрока(Тек) Тогда\n" +
				"\t\t\tОбъект.Имя = Объект.Имя + \"!\";\n\t\tКонецЕсли;\n\tКонецЕсли;\nКонецПроцедуры\n",
			"src/cf/Documents/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Document uuid="00000000-0000-0000-0000-000000000001">
    <Properties><Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="2"><Properties><Name>Имя</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Form>ФормаДокумента</Form>
    </ChildObjects>
  </Document>
</MetaDataObject>`,
		}
	}
	extra := []string{`<Attribute name="Тек" id="7"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
		`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepoFiles(t, mod("И"), extra...), extFormWitRepoFiles(t, mod("ИЛИ"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		hit = hit || !strings.Contains(label, "(записанный)") && strings.Contains(label, "Тек = пусто") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Имя"`)
	}
	if !hit {
		t.Errorf("нет прогона на новом объекте при Тек = пусто с изменением Имя\n%s", canon.Encode(got))
	}
}

// Функция формы возвращает выражение со значением основного реквизита («РеквизитФормыВЗначение("Объект")»): у нового
// объекта реквизит пуст, ядро знает итог ложным – прогон «при ЕстьВид() = Истина» идёт на записанном (бенч мутантов
// 80:057).
func TestExtWitnessDerivedFunc(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nФункция ЕстьВид()\n\tДокументОбъект = РеквизитФормыВЗначение(\"Объект\");\n" +
			"\tВозврат ДокументОбъект.Вид = \"Особый\";\nКонецФункции\n\n" +
			"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tЕсли ЕстьВид() Тогда\n" +
			"\t\tЭлементы.Вид.Заголовок = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(записанный) при ЕстьВид() = Истина") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"А","b":"Б"`)
	}
	if !hit {
		t.Errorf("нет прогона на записанном объекте при ЕстьВид() = Истина с заголовком «А» → «Б»\n%s", canon.Encode(got))
	}
}
