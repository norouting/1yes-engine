// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): Неопределено в арифметике, условии, свойстве и обходе – исключение.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtArithUndef(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// обработчик колонки: pre, затем «Сумма = Сумма + 1» и поле текущей строки = v
	mod := func(pre, v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаКлиенте\n" +
			"Процедура ТаблицаИмяПриИзменении(Элемент)\n" + pre + "\n\tСумма = Сумма + 1;\n" +
			"\tТекущиеДанные = Элементы.Список.ТекущиеДанные;\n" +
			"\tЕсли ТекущиеДанные = Неопределено Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tТекущиеДанные.Свернута = " + v + ";\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура Заполнить(Знач А, Б)\n\tБ = 0;\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Свернута" id="1"><Type><v8:Type>xs:boolean</v8:Type></Type></Column></Columns></Attribute>`
	const tables = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"таблицаимяприизменении"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"()ТаблицаИмяПриИзменении"})
	run := func(preA, vA, preB, vB string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(preA, vA), attr, tables))
		rb := NewRunner(extFormWitRepoFiles(t, mod(preB, vB), attr, tables))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	// убрали начальное значение: у 1С – исключение, путь обрывается
	for _, pre := range []string{"", "\tСумма = Неопределено;"} {
		if got := run("\tСумма = 0;", "Истина", pre, "Истина"); !strings.Contains(got, rt.ExtNotNumber) {
			t.Errorf("%q: нет исключения\n%s", pre, got)
		}
	}
	// значение поставил код (по ссылке, метод неизвестного объекта, цикл по неизвестным строкам), слева строка –
	// путь идёт дальше; имя, которое присваивают только ниже, 1С не компилирует (проба 108) – выше Неопределено
	for _, pre := range []string{"\tСумма = Неопределено;\n\tЗаполнить(1, Сумма);",
		"\tСумма = Неопределено;\n\tЭлемент.Заполнить(Сумма);",
		"\tДля Каждого Стр Из Объект.Секции Цикл\n\t\tСумма = 0;\n\tКонецЦикла;",
		"\tДля Индекс = 1 По Элемент.Количество Цикл\n\t\tСумма = 0;\n\tКонецЦикла;",
		"\tПока Элемент.Следующий() Цикл\n\t\tСумма = 0;\n\tКонецЦикла;",
		"\tСумма = Неопределено;\n\tСтр = \"а\" + Сумма;\n\tСумма = 0;"} {
		got := run(pre, "Истина", pre, "Ложь")
		if strings.Contains(got, rt.ExtNotNumber) || !strings.Contains(got, "Свернута") {
			t.Errorf("%q: путь оборван\n%s", pre, got)
		}
	}
	// флаг без начального значения в условии (выше – только Неопределено: присвоенное лишь ниже 1С не компилирует,
	// проба 108): у 1С – исключение «... к типу Булево ...»
	for _, cond := range []string{"Найдено", "НЕ Найдено", "Найдено И Элемент.Видимость"} {
		pre := "\tНайдено = Неопределено;\n\tЕсли " + cond + " Тогда\n\t\tВозврат;\n\tКонецЕсли;\n\tНайдено = Истина;\n\tСумма = 0;"
		if got := run("\tНайдено = Ложь;\n"+pre, "Истина", pre, "Истина"); !strings.Contains(got, rt.ExtNotBool) {
			t.Errorf("%q: нет исключения\n%s", cond, got)
		}
	}
	// метод и свойство коллекции, которую создают ниже: у 1С – «Значение не является значением объектного типа (Имя)»
	for name, pre := range map[string]string{
		"Добавить":   "\tНабор.Добавить(1);\n\tНабор = Новый Массив;",
		"Количество": "\tК = Набор.Количество;\n\tНабор = Новый Структура(\"Количество\", 1);",
		"Поле":       "\tНабор.Поле = 1;\n\tНабор = Новый Структура(\"Поле\");",
	} {
		pre = "\tНабор = Неопределено;\n" + pre + "\n\tСумма = 0;"
		want := rt.ExtNotObject + " (" + name + ")"
		if got := run("\tСумма = 0;", "Истина", pre, "Истина"); !strings.Contains(got, want) {
			t.Errorf("%s: нет исключения\n%s", name, got)
		}
	}
	// обход коллекции, которую получают ниже: у 1С – «Итератор для значения не определен»
	preE := "\tСтроки = Неопределено;\n\tДля Каждого Стр Из Строки Цикл\n\t\tСумма = Стр;\n\tКонецЦикла;\n" +
		"\tСтроки = Объект.Секции.НайтиСтроки(Новый Структура(\"Имя\", \"а\"));\n\tСумма = 0;"
	if got := run("\tСумма = 0;", "Истина", preE, "Истина"); !strings.Contains(got, rt.ExtNoIterator) {
		t.Errorf("обход: нет исключения\n%s", got)
	}
	// обход ссылки вместо табличной части: у 1С – то же исключение
	preR := "\tДля Каждого Стр Из Объект.Ссылка Цикл\n\t\tСумма = Стр;\n\tКонецЦикла;\n\tСумма = 0;"
	preT := "\tДля Каждого Стр Из Объект.Секции Цикл\n\t\tСумма = Стр;\n\tКонецЦикла;\n\tСумма = 0;"
	if got := run(preT, "Истина", preR, "Истина"); !strings.Contains(got, rt.ExtNoIterator) {
		t.Errorf("обход ссылки: нет исключения\n%s", got)
	}
	preF := "\tФлаг = Ложь;\n\tДля Каждого Стр Из Флаг Цикл\n\t\tСумма = Стр;\n\tКонецЦикла;\n\tСумма = 0;"
	if got := run(preT, "Истина", preF, "Истина"); !strings.Contains(got, rt.ExtNoIterator) {
		t.Errorf("обход Булево: нет исключения\n%s", got)
	}
	// Неопределено из вычисления выше (Найти ничего не нашёл) – не «забыли присвоить»: путь идёт дальше
	pre1 := "\tНабор = Новый Массив;\n\tК = Набор.Найти(1);\n\tК.Поле = 1;\n\tСумма = 0;"
	if got := run(pre1, "Истина", pre1, "Ложь"); strings.Contains(got, rt.ExtNotObject) ||
		!strings.Contains(got, "Свернута") {
		t.Errorf("Неопределено из Найти: путь оборван\n%s", got)
	}
	pre0 := "\tНабор = Неопределено;\n\tЕсли Набор <> Неопределено Тогда\n\t\tНабор.Поле = 1;\n\tКонецЕсли;\n\tНабор = 1;\n\tСумма = 0;"
	got := run(pre0, "Истина", pre0, "Ложь")
	if strings.Contains(got, rt.ExtNotObject) || !strings.Contains(got, "Свернута") {
		t.Errorf("проверка на Неопределено: путь оборван\n%s", got)
	}
	// флаг поставлен в ветке по неизвестному условию – может быть, поставлен: путь идёт дальше
	pre := "\tЕсли Элемент.Видимость Тогда\n\t\tНайдено = Ложь;\n\tКонецЕсли;\n" +
		"\tЕсли Найдено = Истина Тогда\n\t\tВозврат;\n\tКонецЕсли;\n\tСумма = 0;"
	if got := run(pre, "Истина", pre, "Ложь"); strings.Contains(got, rt.ExtNotBool) || !strings.Contains(got, "Свернута") {
		t.Errorf("флаг в ветке: путь оборван\n%s", got)
	}
	base.Ext = false
	if got := run("\tСумма = 0;", "Истина", "", "Истина"); strings.Contains(got, rt.ExtNotNumber) {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
