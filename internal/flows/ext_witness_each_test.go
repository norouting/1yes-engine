// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка в цикле по табличной части объекта формы – «при Объект.Имя =
// заполнено».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessEach(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(set string) string {
		return "&НаКлиенте\nПроцедура КомандаСвернуть(Команда)\n\tСвернуть(Истина);\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Свернуть(Флаг)\n\tДля Каждого Строка Из Объект.Секции Цикл\n\t\t" + set +
			"\n\tКонецЦикла;\nКонецПроцедуры\n"
	}
	cmd := `<Commands><Command name="КомандаСвернуть" id="5"><Action>КомандаСвернуть</Action></Command></Commands>`
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаСвернуть"})
	ran := map[Proc]bool{{extFormWitPath, "свернуть"}: true}
	run := func(a, b string) string {
		repo := func(text string) map[string]string {
			return map[string]string{extFormWitPath: text, "src/cf/Documents/Тест.xml": extTsDoc}
		}
		before, after := extFormWitRepoFiles(t, repo(form(a)), cmd), extFormWitRepoFiles(t, repo(form(b)), cmd)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"свернуть"})
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаСвернуть)", ran}},
			NewRunner(before), NewRunner(after))
		return string(canon.Encode(got))
	}
	// строку убрали и значение поменяли: у нового документа секций нет – тело цикла исполняет только «при X»
	for _, b := range []string{"// Строка.Свернута = Флаг;", "Строка.Свернута = Не Флаг;"} {
		s := run("Строка.Свернута = Флаг;", b)
		if !strings.Contains(s, "Объект.Секции = заполнено") || !strings.Contains(s, `"Свернута"`) {
			t.Errorf("%s: нет прогона «при Объект.Секции = заполнено» с изменением колонки\n%s", b, s)
		}
	}
	// условие числом строк: у нового документа – 0, ветку правки исполняет только «при Количество() > 0»
	form = func(set string) string {
		return "&НаКлиенте\nПроцедура КомандаСвернуть(Команда)\n\tСвернуть(Истина);\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Свернуть(Флаг)\n\tЕсли Объект.Секции.Количество() > 0 Тогда\n\t\t" + set +
			"\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	if s := run("Объект.Вид = \"А\";", "Объект.Вид = \"Б\";"); !strings.Contains(s, "Объект.Секции.Количество() = ") ||
		!strings.Contains(s, `"Вид"`) {
		t.Errorf("нет прогона «при Объект.Секции.Количество() > 0» с изменением реквизита\n%s", s)
	}
	// больше одной строки: «при Количество() = 2» – две пустые строки («заполнено» – одна, ветка не исполнялась)
	form = func(set string) string {
		return "&НаКлиенте\nПроцедура КомандаСвернуть(Команда)\n\tСвернуть(Истина);\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Свернуть(Флаг)\n\tЕсли Объект.Секции.Количество() > 1 Тогда\n\t\t" + set +
			"\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	if s := run("Объект.Вид = \"А\";", "Объект.Вид = \"Б\";"); !strings.Contains(s, "Объект.Секции.Количество() = 2") ||
		!strings.Contains(s, `"Вид"`) {
		t.Errorf("нет прогона «при Объект.Секции.Количество() = 2» с изменением реквизита\n%s", s)
	}
	// счётчик строк: список пополняется в цикле по строке на строку части, граница «> 0» → «> 1»
	count := func(cond string) string {
		return "\tСписок = Новый СписокЗначений;\n\tДля Каждого Строка Из Объект.Секции Цикл\n" +
			"\t\tСписок.Добавить(Строка.Свернута);\n\tКонецЦикла;\n" + cond
	}
	form = func(cond string) string {
		return "&НаКлиенте\nПроцедура КомандаСвернуть(Команда)\n\tСвернуть(Истина);\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Свернуть(Флаг)\n" + count(cond) + "\nКонецПроцедуры\n"
	}
	branch := "\tЕсли Список.Количество() > %s Тогда\n\t\tОбъект.Вид = \"А\";\n\tКонецЕсли;"
	if s := run(strings.Replace(branch, "%s", "0", 1), strings.Replace(branch, "%s", "1", 1)); !strings.
		Contains(s, "Объект.Секции.Количество() = ") || !strings.Contains(s, `"Вид"`) {
		t.Errorf("нет прогона «при Объект.Секции.Количество()» у счётчика строк с изменением реквизита\n%s", s)
	}
	for _, c := range []struct{ text, want string }{
		{count("\tЕсли Список.Количество() > 0 Тогда\n"), "Если Объект.Секции.Количество() > 0"},
		// список передан в вызов – дальше он может быть любым
		{count("\tОбработать(Список);\n\tЕсли Список.Количество() > 0 Тогда\n"), "Если Список.Количество() > 0"},
		// в цикле Добавить не на каждую строку
		{strings.Replace(count("\tЕсли Список.Количество() > 0 Тогда\n"), "\t\tСписок.Добавить",
			"\t\tЕсли Строка.Свернута Тогда Продолжить; КонецЕсли;\n\t\tСписок.Добавить", 1),
			"Если Список.Количество() > 0"},
	} {
		text := "Процедура П()\n" + c.text + "\tКонецЕсли;\nКонецПроцедуры\n"
		if got, _ := extCountSubst(text, text); !strings.Contains(got, c.want) {
			t.Errorf("подстановка: нет %q\n%s", c.want, got)
		}
	}
	for v, want := range map[any]int{int64(1): 0, int64(3): 3, int64(extCountMax + 1): 0, 2.0: 0} {
		_, rows, ok := extCountFilled("объект.секции.количество()", "Объект.Секции.Количество()", v)
		if got, _ := rows.([]canon.Obj); !ok || len(got) != want || want == 0 && rows != "заполнено" {
			t.Errorf("Количество() = %v: данные %v", v, rows)
		}
	}
	// цикл не по табличной части объекта – условия «заполнено» нет
	if s := run("Для Каждого Х Из Строка Цикл КонецЦикла;", "Для Каждого Х Из Строка Цикл Х = 1; КонецЦикла;"); strings.
		Contains(s, "Строка = заполнено") {
		t.Errorf("условие «заполнено» у коллекции не табличной части объекта\n%s", s)
	}
}

func TestExtWitnessFormRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// правка в ветке по строкам таблицы формы: у открытой формы таблица пуста
	mod := func(v string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tЕсли Список.Количество() > 0 Тогда\n\t\tЭлементы.Вид.Видимость = " + v +
			";\n\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Имя" id="1"><Type><v8:Type>xs:string</v8:Type></Type></Column></Columns></Attribute>`
	const table = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	before, after := extFormWitRepoFiles(t, mod("Ложь"), attr, table), extFormWitRepoFiles(t, mod("Истина"), attr, table)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Список.Количество()") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со строками таблицы формы\n%s", canon.Encode(got))
	}
	// правка в теле цикла по таблице формы (бенч мутантов 44:020): тело исполняет только «при Список.Количество()»
	loop := func(c string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tДля Каждого Стр Из Список Цикл\n\t\tЕсли " + c + "(Стр.Имя = \"А\") Тогда\n" +
			"\t\t\tЭлементы.Вид.Видимость = Ложь;\n\t\tКонецЕсли;\n\tКонецЦикла;\nКонецПроцедуры\n"}
	}
	before, after = extFormWitRepoFiles(t, loop(""), attr, table), extFormWitRepoFiles(t, loop("Не "), attr, table)
	got = extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit = false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Список.Количество()") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со строками таблицы формы у правки в цикле по ней\n%s", canon.Encode(got))
	}
	// цикл по своей переменной процедуры – условия числа строк нет
	ast := func(text string) *bsl.ProcAST {
		a, _ := wAST(wModule(text).Procs[0])
		return a
	}
	a := ast("Процедура П()\n\tМ = Новый Массив;\n\tДля Каждого Х Из М Цикл\n\t\tА = 1;\n\tКонецЦикла;\nКонецПроцедуры\n")
	ch := &wChange{loops: []wLoop{{"Х", &bsl.N{Key: "м", Name: "М"}}}}
	if extTableLoops(a, a, []*wChange{ch}); len(ch.path) != 0 {
		t.Errorf("условие числа строк у цикла по своей переменной: %v", ch.path)
	}
}
