// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): присваивание и вызов метода платформы процедурой правки, итог которых прогон
// дальше не видит, – пункт.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtSet(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"настроить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	runOn := func(spec Spec, a, b string) string {
		files := func(text string) map[string]string {
			return map[string]string{extFormWitPath: text, "src/cf/Documents/Тест.xml": extTsDoc,
				"src/cf/Enums/Типы.xml": extSetEnum, "_catalog.json": `{"common": {}, "global": {}, ` +
					`"objects": {"Document.тест": "Тест", "Enum.типы": "Типы"}}`}
		}
		before, after := extFormWitRepoFiles(t, files(a)), extFormWitRepoFiles(t, files(b))
		ra, rb := NewRunner(before), NewRunner(after)
		w := extWatchOf(before, edited)
		ra.extWatch, rb.extWatch = w, w
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	run := func(a, b string) string { return runOn(spec, a, b) }
	// строка таблицы, которую прогон дальше не видит, переменная модуля, локальная переменная, которую дальше не читают
	mod := func(body string) string {
		return "&НаСервере\nПерем Флаг;\n\n&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tНастроить();\nКонецПроцедуры\n\n&НаСервере\nПроцедура Настроить()\n\tТ = Новый ТаблицаЗначений;\n" +
			"\tТ.Колонки.Добавить(\"Основной\");\n\tС = Т.Добавить();\n" + body + "КонецПроцедуры\n"
	}
	got := run(mod("\tС.Основной = Истина;\n\tФлаг = 1;\n\tЛ = 1;\n"), mod("\tС.Основной = Ложь;\n\tЛ = 2;\n"))
	for _, w := range []string{`"Настроить · С.Основной"],"a":"Истина","b":"Ложь"`,
		`"Настроить · Флаг"],"a":"1","b":"нет"`, `"Настроить · Л"],"a":"1","b":"2"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %s\n%s", w, got)
		}
	}
	// вызов метода платформы: убранный элемент массива; процедура конфигурации – не «вызвано правкой» (её вход вызова)
	called := func(body string) string {
		return mod("\tМ = Новый Массив;\n\tМ.Добавить(\"А\");\n"+body) +
			"\n&НаСервере\nПроцедура Другая(Форма)\nКонецПроцедуры\n"
	}
	got = run(called("\tМ.Добавить(\"Б\");\n\tДругая(ЭтотОбъект);\n"), called(""))
	if !strings.Contains(got, `"М.Добавить"],"a":"\"А\" / \"Б\"","b":"\"А\""`) ||
		!strings.Contains(got, "Другая · вызов") || strings.Contains(got, `"вызвано правкой","Другая"`) {
		t.Errorf("нет вызова метода платформы или лишний вызов процедуры\n%s", got)
	}
	// метод коллекции платформы, аргумент которого зовёт функцию конфигурации (у сторон одинаково), – вызвано правкой
	colored := func(key string) string {
		return mod("\tМ = Новый Массив;\n\tМ.Добавить(Новый Структура(\""+key+"\", Цвет(\"А\")));\n") +
			"\n&НаСервере\nФункция Цвет(Имя)\n\tВозврат Имя;\nКонецФункции\n"
	}
	got = run(colored("Шрифт"), colored("Рамка"))
	if !strings.Contains(got, `"М.Добавить"]`) || !strings.Contains(got, "Шрифт") || !strings.Contains(got, "Рамка") {
		t.Errorf("нет вызова метода коллекции с функцией конфигурации в аргументе\n%s", got)
	}
	// реквизит объекта в поиске по массиву из базы под «НЕ ... = Неопределено» – текстом выражения (бенч мутантов 38:029)
	found := func(attr string) string {
		return mod("\tЗапрос = Новый Запрос(\"ВЫБРАТЬ Т.Вид КАК Вид ИЗ Документ.Тест КАК Т\");\n" +
			"\tВиды = Запрос.Выполнить().Выгрузить().ВыгрузитьКолонку(\"Вид\");\n" +
			"\tЛ = НЕ Виды.Найти(Объект." + attr + ") = Неопределено;\n")
	}
	if got = run(found("Вид"), found("Ссылка")); !strings.Contains(got, `"Настроить · Л"]`) ||
		!strings.Contains(got, "Виды.Найти(Объект.Вид) = Неопределено") ||
		!strings.Contains(got, "Виды.Найти(Объект.Ссылка) = Неопределено") {
		t.Errorf("нет поиска с другим реквизитом объекта текстом выражения\n%s", got)
	}
	if got = run(found("Вид"), found("Вид")+"\n"); strings.Contains(got, "Настроить · Л") {
		t.Errorf("тот же поиск – не пункт\n%s", got)
	}
	// элемент по номеру в аргументе вызова с неизвестным итогом – текстом вызова (бенч мутантов 38:018)
	part := func(n string) string {
		return strings.Replace(found("Вид"), "\tЛ = НЕ", "\tД = СтрДлина(Виды["+n+"]);\n\tЛ = НЕ", 1)
	}
	if got = run(part("0"), part("1")); !strings.Contains(got, `"Настроить · Д"],"a":"СтрДлина(Виды[0])","b":"СтрДлина(Виды[1])"`) {
		t.Errorf("нет вызова с другим элементом по номеру\n%s", got)
	}
	// вызов в сложении строк – текстом всего выражения (бенч мутантов 32:019)
	sum := func(n string) string {
		return strings.Replace(found("Вид"), "\tЛ = НЕ", "\tЗ = \"(\" + Строка(Виды["+n+"]) + \")\";\n\tЛ = НЕ", 1)
	}
	if got = run(sum("0"), sum("1")); !strings.Contains(got, `"Настроить · З"]`) ||
		!strings.Contains(got, "+ Строка(Виды[0])) +") || !strings.Contains(got, "+ Строка(Виды[1])) +") {
		t.Errorf("нет сложения строк с вызовом текстом выражения\n%s", got)
	}
	// очистка табличной части объекта, вынесенная в новую процедуру правки (через «Форма.»), – тот же вызов на этапе
	edited.Set(extFormWitPath, []string{"настроить", "очиститьсекции"})
	moved := "\n&НаСервере\nПроцедура ОчиститьСекции(Форма)\n\tФорма.Объект.Секции.Очистить();\nКонецПроцедуры\n"
	got = run(mod("\tобъект.Секции.Очистить();\n"), mod("\tОчиститьСекции(ЭтотОбъект);\n")+moved)
	if strings.Contains(got, "вызвано правкой") {
		t.Errorf("вызов, вынесенный в новую процедуру, – вызвано правкой\n%s", got)
	}
	// изменение видно и так (реквизит объекта) – присваиваний правки в пунктах нет
	got = run(mod("\tОбъект.Вид = \"Опт\";\n\tС.Основной = Истина;\n"), mod("\tОбъект.Вид = \"Розница\";\n"))
	if !strings.Contains(got, `"Вид"`) || strings.Contains(got, "присвоено правкой") {
		t.Errorf("присвоено правкой рядом с видимым изменением\n%s", got)
	}
	// объект платформы, текст которого – только тип: конструктор из констант – его текстом (тип в разборе – в нижнем
	// регистре, заглавная – первая буква), из переменной – нет
	font := func(v string) string {
		return mod("\tШ = Новый Шрифт(, 9, " + v + ", , );\n\tО = Новый ОписаниеТипов(\"Строка\", , " +
			"Новый КвалификаторыСтроки(" + v + "));\n\tР = Новый Шрифт(Ш, , " + v + ");\n")
	}
	got = run(font("Истина"), font("Ложь"))
	for _, w := range []string{`"Настроить · Ш"],"a":"Новый Шрифт(, 9, Истина, , )","b":"Новый Шрифт(, 9, Ложь, , )"`,
		`"Настроить · О"],"a":"Новый Описаниетипов(\"Строка\", , Новый квалификаторыстроки(Истина))"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %s\n%s", w, got)
		}
	}
	if strings.Contains(got, `"Настроить · Р"],"a":"Новый`) {
		t.Errorf("конструктор с переменной – текстом\n%s", got)
	}
	// итог вызова, который прогон текстом не знает (строки, найденные по отбору) или знает не весь (строки записанного
	// объекта – из базы), с константой в аргументах – текстом вызова; без константы – нет
	find := func(v string) string {
		return mod("\tД = РеквизитФормыВЗначение(\"Дерево\");\n\tН = Д.Строки.НайтиСтроки(Новый Структура(\"Основной\", " +
			v + "), " + v + ");\n\tП = Д.Строки.НайтиСтроки(Т);\n" +
			"\tК = Объект.Секции.НайтиСтроки(Новый Структура(\"Свернута\", " + v + "));\n")
	}
	got = runOn(with(spec, "existing", true), find("Истина"), find("Ложь"))
	if !strings.Contains(got, `"Настроить · Н"],"a":"Д.Строки.НайтиСтроки(Новый структура(\"Основной\", Истина), `+
		`Истина)","b":"Д.Строки.НайтиСтроки(Новый структура(\"Основной\", Ложь), Ложь)"`) ||
		!strings.Contains(got, `"Настроить · К"],"a":"Объект.Секции.НайтиСтроки(Новый структура(\"Свернута\", `+
			`Истина))"`) {
		t.Errorf("нет итога вызова с константой текстом вызова\n%s", got)
	}
	if strings.Contains(got, `"Настроить · П"],"a":"Д.`) {
		t.Errorf("итог вызова без константы – текстом вызова\n%s", got)
	}
	// константа – значение перечисления, у конструктора отбора есть и неизвестные аргументы – они текстом кода
	enum := func(v string) string {
		return mod("\tН = Объект.Секции.НайтиСтроки(Новый Структура(Объект.Вид, Перечисления.Типы." + v +
			", Объект.Вид));\n")
	}
	got = runOn(with(spec, "existing", true), enum("Почта"), enum("Сайт"))
	if !strings.Contains(got, `"Настроить · Н"],"a":"Объект.Секции.НайтиСтроки(Новый структура(Объект.Вид, `+
		`Перечисления.Типы.Почта, Объект.Вид))"`) {
		t.Errorf("нет итога вызова с значением перечисления в отборе\n%s", got)
	}
	// свойство итога такого вызова – текстом вызова и свойства
	prop := func(v string) string {
		return mod("\tН = Объект.Секции.Найти(" + v + ", \"Свернута\").НомерСтроки;\n")
	}
	got = runOn(with(spec, "existing", true), prop("Истина"), prop("Ложь"))
	if !strings.Contains(got, `"Настроить · Н"],"a":"Объект.Секции.Найти(Истина, \"Свернута\").НомерСтроки",`+
		`"b":"Объект.Секции.Найти(Ложь, \"Свернута\").НомерСтроки"`) {
		t.Errorf("нет свойства итога вызова с константой текстом вызова\n%s", got)
	}
	// аргумент – локальная переменная с известным значением: второй поиск с другим значением убран – видимость
	// считается по строкам первого
	twice := func(second string) string {
		return mod("\tВ = \"А\";\n\tС = Объект.Секции.НайтиСтроки(Новый Структура(\"Вид\", В));\n\tВ = \"Б\";\n" +
			second + "\tЭлементы.Вид.Видимость = С.Количество() > 0;\n")
	}
	got = runOn(with(spec, "existing", true), twice("\tС = Объект.Секции.НайтиСтроки(Новый Структура(\"Вид\", В));\n"),
		twice(""))
	if !strings.Contains(got, `"Настроить · С"],"a":"Объект.Секции.НайтиСтроки(Новый структура(\"Вид\", «А»)) / `+
		`Объект.Секции.НайтиСтроки(Новый структура(\"Вид\", «Б»)) / да","b":"Объект.Секции.НайтиСтроки(Новый `+
		`структура(\"Вид\", «А»)) / да"`) {
		t.Errorf("нет итога вызова со значением переменной в тексте\n%s", got)
	}
	// присваивание в цикле: событий журнала – не больше extOutMost на имя (в рекурсии по метаданным – миллионы)
	loop := func(v string) string {
		return mod("\tДля Сч = 1 По 1000 Цикл\n\t\tЛ = " + v + ";\n\tКонецЦикла;\n")
	}
	got = run(loop("Сч"), loop("Сч + 1"))
	if !strings.Contains(got, `"Настроить · Л"],"a":"1 / `) || strings.Count(got, " / 33 / ") != 1 ||
		strings.Count(got, " / ") != 2*(extOutMostTest-1) {
		t.Errorf("значений присваивания в цикле – не первые %d\n%s", extOutMostTest, got)
	}
}

// extOutMostTest – rt.extOutMost (событий одного присваивания журнала за прогон).
const extOutMostTest = 32

// extSetEnum – перечисление Типы (Почта, Сайт).
const extSetEnum = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"><Enum ` +
	`uuid="00000000-0000-0000-0000-000000000009"><Properties><Name>Типы</Name></Properties><ChildObjects>` +
	`<EnumValue uuid="00000000-0000-0000-0000-00000000000a"><Properties><Name>Почта</Name></Properties></EnumValue>` +
	`<EnumValue uuid="00000000-0000-0000-0000-00000000000b"><Properties><Name>Сайт</Name></Properties></EnumValue>` +
	`</ChildObjects></Enum></MetaDataObject>`
