// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): итог вызова процедуры правки – пункт, когда больше ничего не видно.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCallOut(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"видцены", "заполнитьпараметры", "список", "настроить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	// open – тело ПриСозданииНаСервере; функция и процедура с параметром по ссылке – правка
	mod := func(open, kind, key string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" + open +
			"КонецПроцедуры\n\n&НаСервере\nФункция ВидЦены()\n\tВозврат \"" + kind + "\";\nКонецФункции\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьПараметры(Параметры)\n\tПараметры.Вставить(\"Ключ\", " + key +
			");\nКонецПроцедуры\n"
	}
	run := func(a, b string) string {
		before, after := extFormWitRepo(t, a), extFormWitRepo(t, b)
		ra, rb := NewRunner(before), NewRunner(after)
		w := extWatchOf(before, edited)
		ra.extWatch, rb.extWatch = w, w
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	// итог уходит туда, где прогон его не видит: результат – в переменную, структура – в ДополнительныеСвойства
	hidden := "\tВид = ВидЦены();\n\tП = Новый Структура;\n\tЗаполнитьПараметры(П);\n"
	got := run(mod(hidden, "Опт", "1"), mod(hidden, "Розница", "2"))
	for _, w := range []string{`"ВидЦены · результат"],"a":"«Опт»","b":"«Розница»"`,
		`"ЗаполнитьПараметры · параметр 1.Ключ"],"a":"1","b":"2"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %s\n%s", w, got)
		}
	}
	// итог виден и так (реквизит объекта) – пункта «итог вызова» нет
	shown := "\tОбъект.Вид = ВидЦены();\n"
	got = run(mod(shown, "Опт", "1"), mod(shown, "Розница", "1"))
	if !strings.Contains(got, `"Вид"`) || strings.Contains(got, "итог вызова") {
		t.Errorf("итог вызова рядом с видимым изменением\n%s", got)
	}
	// список значений: отмеченные – числом
	vl := func(mark string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tС = Список();\n" +
			"КонецПроцедуры\n\n&НаСервере\nФункция Список()\n\tС = Новый СписокЗначений;\n" +
			"\tС.Добавить(1, \"Один\", " + mark + ");\n\tВозврат С;\nКонецФункции\n"
	}
	if got = run(vl("Истина"), vl("Ложь")); !strings.Contains(got,
		`"Список · результат"],"a":"элементов 1, отмечено 1 (1)","b":"элементов 1 (1)"`) {
		t.Errorf("нет отметок списка значений\n%s", got)
	}
	// таблица значений без строк: колонки, которые добавляет цикл, – итог вызова
	vt := func(n string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tТ = Список();\n" +
			"КонецПроцедуры\n\n&НаСервере\nФункция Список()\n\tТ = Новый ТаблицаЗначений;\n" +
			"\tТ.Колонки.Добавить(\"Ссылка\");\n\tДля Сч = 1 По " + n + " Цикл\n\t\tТ.Колонки.Добавить(\"Имя\" + Сч);\n" +
			"\tКонецЦикла;\n\tВозврат Т;\nКонецФункции\n"
	}
	if got = run(vt("2"), vt("3")); !strings.Contains(got,
		`"Список · результат · колонки"],"a":"Ссылка, Имя1, Имя2","b":"Ссылка, Имя1, Имя2, Имя3"`) {
		t.Errorf("нет колонок таблицы значений\n%s", got)
	}
	if got = run(vt("2"), strings.Replace(vt("2"), "\tВозврат", "\tТ.Добавить();\n\tВозврат", 1)); strings.Contains(got,
		"колонки") || !strings.Contains(got, `"Список · результат"],"a":"строк 0","b":"строк 1"`) {
		t.Errorf("колонки те же – только строки\n%s", got)
	}
	// вход вызова: процедура правки зовёт процедуру вне правки со структурой, которую прогон дальше не видит
	in := func(use string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tНастроить();\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Настроить()\n\tП = Новый Структура(\"Использование\", " + use +
			");\n\tПрименить(П);\nКонецПроцедуры\n\n&НаСервере\nПроцедура Применить(П)\nКонецПроцедуры\n"
	}
	if got = run(in("Истина"), in("Ложь")); !strings.Contains(got,
		`"Применить · аргумент 1.Использование"],"a":"Истина","b":"Ложь"`) {
		t.Errorf("нет аргумента вызова вне правки\n%s", got)
	}
	// вызов, аргументы которого текстом не сравнить (форма), – сам вызов
	bare := func(call string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tНастроить();\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Настроить()\n" + call + "КонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура Применить(Форма)\nКонецПроцедуры\n"
	}
	if got = run(bare("\tПрименить(ЭтотОбъект);\n"), bare("")); !strings.Contains(got,
		`"Применить · вызов"],"a":"да","b":"нет"`) {
		t.Errorf("нет убранного вызова без аргументов-значений\n%s", got)
	}
	// процедура правки без итога, который сравнить текстом, вызвана только после правки – сам вызов
	if got = run(bare(""), strings.Replace(bare(""), "\tНастроить();\n", "\tНастроить();\n\tВидЦены();\n", 1)+
		"\n&НаСервере\nПроцедура ВидЦены()\nКонецПроцедуры\n"); !strings.Contains(got,
		`"ВидЦены · вызов"],"a":"нет","b":"да"`) {
		t.Errorf("нет вызова процедуры правки без итога\n%s", got)
	}
	// сам вызов – только когда о процедуре ничего другого нет (присвоено правкой, результат)
	if got := extBareDrop([][2]any{{rt.ExtCallOutOf, "Очистить · вызов"}, {rt.ExtSetOf, "Очистить · Форма.Итого"},
		{rt.ExtCallOutOf, "Другая · вызов"}, {rt.ExtCallInOf, "Другая · аргумент 1"}, {}}); !got[0] || got[1] ||
		got[2] || got[3] || got[4] {
		t.Errorf("сам вызов рядом с другим итогом процедуры: %v", got)
	}
	// одноимённые процедуры двух общих модулей с формой в аргументах: убранный вызов одной – свой ключ (с модулем)
	twin := func(call string) map[string]string {
		m := map[string]string{extFormWitPath: bare(call), "_catalog.json": `{"common": {"первый": "Первый", ` +
			`"второй": "Второй"}, "global": {}, "objects": {"Document.тест": "Тест"}}`}
		for _, n := range []string{"Первый", "Второй"} {
			m["src/cf/CommonModules/"+n+"/Ext/Module.bsl"] = "Процедура Записать(Форма) Экспорт\nКонецПроцедуры\n"
			m["src/cf/CommonModules/"+n+".xml"] = "<Properties><Server>true</Server></Properties>"
		}
		return m
	}
	before, after := extFormWitRepoFiles(t, twin("\tПервый.Записать(ЭтотОбъект);\n\tВторой.Записать(ЭтотОбъект);\n")),
		extFormWitRepoFiles(t, twin("\tВторой.Записать(ЭтотОбъект);\n"))
	ra, rb := NewRunner(before), NewRunner(after)
	w := extWatchOf(before, edited)
	ra.extWatch, rb.extWatch = w, w
	got = string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	if !strings.Contains(got, `"Первый.Записать · вызов"],"a":"да","b":"нет"`) {
		t.Errorf("убранный вызов одноимённой процедуры другого общего модуля – не пункт\n%s", got)
	}
	// рядом – только исключение библиотеки «при некоторых данных» (не в «Что правка меняет»): вход вызова остаётся
	call := &obs{kind: "реквизит", key: []any{"Изменение", rt.ExtCallInOf, "Применить · аргумент 1"}, a: "нет", b: "1"}
	libExc := &obs{kind: "исключение", key: []any{"Изменение", "ошибка", "Модуль.П"}, a: "нет", b: "да?",
		at: "библиотека"}
	if got := extObsCallOut([]*obs{call, libExc}, nil); len(got) != 2 {
		t.Errorf("вход вызова скрыт исключением библиотеки: %d", len(got))
	}
	// то же в прогоне: исключение библиотеки «при некоторых данных» не прячет вход вызова (бенч мутантов 3:030)
	ch := func(kind string, key []any, a, b, at string) canon.Obj {
		return canon.O("kind", kind, "key", key, "a", a, "b", b, "at", at, "service", false)
	}
	runCall := ch("реквизит", []any{"Изменение", rt.ExtCallInOf, "Применить · аргумент 1"}, "нет", "1", "")
	runLib := ch("исключение", []any{"Изменение", "ошибка", "Модуль.П"}, "да?", "нет", "ФМ.П:1 → библ.")
	if got := extCallOutOnly([]any{runCall, runLib}); len(got) != 2 {
		t.Errorf("вход вызова в прогоне скрыт исключением библиотеки: %d", len(got))
	}
	runOwn := ch("исключение", []any{"Изменение", "ошибка", "ФМ.П"}, "нет", "да", "ФМ.П:1")
	if got := extCallOutOnly([]any{runCall, runOwn}); len(got) != 1 {
		t.Errorf("вход вызова в прогоне рядом с изменением своего кода: %d", len(got))
	}
	own := &obs{kind: "исключение", key: []any{"Изменение", "ошибка", "ФМ.П"}, a: "нет", b: "да", at: "ФМ.П:1"}
	if got := extObsCallOut([]*obs{call, own}, nil); len(got) != 1 || got[0] != own {
		t.Errorf("вход вызова рядом с изменением своего кода: %d", len(got))
	}
	// без процедур правки – как раньше
	before, after = extFormWitRepo(t, mod(hidden, "Опт", "1")), extFormWitRepo(t, mod(hidden, "Розница", "2"))
	x := extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
	if s := string(canon.Encode(mustGet(x, "changes"))); strings.Contains(s, "итог вызова") {
		t.Errorf("итог вызова без процедур правки\n%s", s)
	}
}

// TestExtRetSrc – функция правки возвращает значение, которого прогон не знает (реквизит записанного объекта): какой
// Возврат сработал – итог вызова текстом выражения.
func TestExtRetSrc(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"номер"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	mod := func(from string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tН = Номер(Объект.Вид);\n" +
			"КонецПроцедуры\n\n&НаСервере\nФункция Номер(Т)\n\tВозврат Сред(Т, " + from + ");\nКонецФункции\n"
	}
	before, after := extFormWitRepo(t, mod("2")), extFormWitRepo(t, mod("3"))
	ra, rb := NewRunner(before), NewRunner(after)
	w := extWatchOf(before, edited)
	ra.extWatch, rb.extWatch = w, w
	got := string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	if !strings.Contains(got, `"Номер · возврат"]`) || !strings.Contains(got, "Сред(Т, 3)") {
		t.Errorf("нет итога вызова «возврат» текстом выражения\n%s", got)
	}
	// значение известно – сравнивается результатом, возврата текстом нет
	before, after = extFormWitRepo(t, strings.Replace(mod("2"), "Объект.Вид", `"7123"`, 1)),
		extFormWitRepo(t, strings.Replace(mod("3"), "Объект.Вид", `"7123"`, 1))
	ra, rb = NewRunner(before), NewRunner(after)
	ra.extWatch, rb.extWatch = w, w
	got = string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	if !strings.Contains(got, `"Номер · результат"]`) || strings.Contains(got, "возврат") {
		t.Errorf("известный результат – без возврата текстом\n%s", got)
	}
}

// TestExtCallInExpr – процедура правки передаёт процедуре вне правки аргумент, которого прогон не знает (реквизит
// записанного объекта): «вход вызова» – текстом выражения.
func TestExtCallInExpr(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"заполнить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	mod := func(from string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tЗаполнить(Объект.Вид);\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Заполнить(Т)\n\tЗапомнить(Сред(Т, " + from + "));\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Запомнить(С)\n\tХ = С;\nКонецПроцедуры\n"
	}
	run := func(a, b string) string {
		ra, rb := NewRunner(extFormWitRepo(t, a)), NewRunner(extFormWitRepo(t, b))
		w := extWatchOf(extFormWitRepo(t, a), edited)
		ra.extWatch, rb.extWatch = w, w
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	got := run(mod("2"), mod("3"))
	if !strings.Contains(got, `"Запомнить · аргумент 1"],"a":"неизвестно (Сред(Т, 2))","b":"неизвестно (Сред(Т, 3))"`) {
		t.Errorf("нет входа вызова текстом выражения\n%s", got)
	}
	// значение известно – сравнивается значением
	known := func(from string) string { return strings.Replace(mod(from), "Объект.Вид", `"7123"`, 1) }
	got = run(known("2"), known("3"))
	if !strings.Contains(got, `"Запомнить · аргумент 1"],"a":"«123»","b":"«23»"`) {
		t.Errorf("известный аргумент – значением\n%s", got)
	}
}
