// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Колонка строки табличной части своего объекта: модуль объекта – «Товары», «ЭтотОбъект.Товары» (перебор, Добавить,
// индекс); форма – «Объект.Товары» и текущие данные таблицы формы с этим путём, дополнительная колонка формы – есть,
// имя поля формы вместо колонки – с подсказкой.
// Не судим: параметр с именем табличной части или «Объект», имя, которое процедура проверяет (Свойство), строку,
// присвоенную дважды, таблицу формы не табличной части, форму, которая меняет реквизиты кодом.
func TestModuleSelfRows(t *testing.T) {
	names := func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		if tag+"."+name != "Document.Заказ" {
			return nil, nil, nil
		}
		d := py.NewDict[string, bool]()
		d.Set("товары", true)
		return d, words("ссылка дата номер"), map[string]map[string]bool{"товары": words("номенклатура количество")}
	}
	c := qConf{names: names, dyn: func(string) (bool, bool) { return false, true }}
	object := []string{
		"Процедура А()",
		"\tДля Каждого Стр Из Товары Цикл",
		"\t\tХ = Стр.Номенклатура + Стр.Цена; // ошибка",
		"\tКонецЦикла;",
		"\tН = ЭтотОбъект.Товары.Добавить();",
		"\tН.Количество = 1;",
		"\tН.Сумма = 2; // ошибка",
		"\tХ = Товары[0].Скидка; // ошибка",
		"\tХ = Товары[0].НомерСтроки;",
		"КонецПроцедуры",
		"Процедура Б(Товары)",
		"\tДля Каждого Стр Из Товары Цикл",
		"\t\tХ = Стр.Цена;",
		"\tКонецЦикла;",
		"КонецПроцедуры",
		"Процедура В()",
		"\tДля Каждого Стр Из Товары Цикл",
		"\t\tЕсли Стр.Свойство(\"Цена\") Тогда Х = Стр.Цена; КонецЕсли;",
		"\tКонецЦикла;",
		"\tС = Товары.Найти(1, \"Количество\");",
		"\tС = Неопределено;",
		"\tХ = С.Цена;",
		"КонецПроцедуры",
	}
	form := []string{
		"&НаКлиенте",
		"Процедура Г()",
		"\tД = Элементы.ТоварыТаблица.ТекущиеДанные;",
		"\tХ = Д.Цена + Д.Скидка; // ошибка",
		"\tХ = Д.ТоварыТаблицаКоличество; // ошибка",
		"\tХ = Элементы.ТоварыТаблица.ТекущиеДанные.Сумма; // ошибка",
		"\tХ = Элементы.Список.ТекущиеДанные.Сумма;",
		"КонецПроцедуры",
		"&НаСервере",
		"Процедура Д()",
		"\tДля Каждого Стр Из Объект.Товары Цикл",
		"\t\tСтр.Сумма = 1; // ошибка",
		"\tКонецЦикла;",
		"КонецПроцедуры",
		"Процедура Е(Объект)",
		"\tХ = Объект.Товары[0].Сумма;",
		"КонецПроцедуры",
	}
	rows := &qFormRows{map[string]map[string]bool{"объект.товары": words("цена")},
		map[string]string{"товарытаблица": "Объект.Товары", "список": "Список",
			"товарытаблицаколичество": "Объект.Товары.Количество"}, nil}
	for _, tc := range []struct {
		lines []string
		s     qSelf
	}{{object, qSelf{"Document", "Заказ", "", true, nil}}, {form, qSelf{"Document", "Заказ", "объект", false, rows}}} {
		var got, want []int
		for i, ln := range tc.lines {
			if strings.Contains(ln, "// ошибка") {
				want = append(want, i+1)
			}
		}
		errs := moduleSelfErrs(strings.Join(tc.lines, "\n"), c, tc.s)
		for _, e := range errs {
			got = append(got, e.line)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
		}
	}
	errs := moduleSelfErrs(strings.Join(form, "\n"), c, qSelf{"Document", "Заказ", "объект", false, rows})
	if m := "Поле объекта не обнаружено («Д.Скидка»): у табличной части «Товары» документа «Заказ» нет колонки «Скидка», " +
		"и форма её не добавляет"; !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
		t.Errorf("нет %q: %v", m, errs)
	}
	// имя поля формы вместо колонки – подсказка
	if m := "Поле объекта не обнаружено («Д.ТоварыТаблицаКоличество»): у табличной части «Товары» документа «Заказ» нет " +
		"колонки «ТоварыТаблицаКоличество», и форма её не добавляет («ТоварыТаблицаКоличество» – имя поля формы, его колонка – " +
		"«Количество»)"; !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
		t.Errorf("нет %q: %v", m, errs)
	}
	// колонку может добавить модуль, который зовёт ИзменитьРеквизиты, или поиск не ответил – не судим
	c2 := c
	c2.dyn = func(n string) (bool, bool) { return n == "Скидка", n == "Скидка" }
	if errs := moduleSelfErrs(strings.Join(form, "\n"), c2, qSelf{"Document", "Заказ", "объект", false, rows}); len(errs) != 0 {
		t.Errorf("динамические колонки: %v", errs)
	}
	// строку проверяют на колонку – не судим; имя строкой в модуле формы – не судим
	guarded := []string{"Процедура З()", "\tД = Элементы.ТоварыТаблица.ТекущиеДанные;",
		"\tЕсли ОбщегоНазначенияКлиентСервер.ЕстьРеквизитИлиСвойствоОбъекта(Д, \"Флаг\") Тогда Х = Д.Флаг; КонецЕсли;",
		"\tХ = Д.Нет;", "\tХ = Элементы.ТоварыТаблица.ТекущиеДанные.Метка;", "\tП = \"Метка, Другое\";", "КонецПроцедуры"}
	if errs := moduleSelfErrs(strings.Join(guarded, "\n"), c, qSelf{"Document", "Заказ", "объект", false, rows}); len(errs) != 0 {
		t.Errorf("проверенная строка и имя строкой: %v", errs)
	}
	dyn := append(slices.Clone(form), "Процедура Ж()", "\tИзменитьРеквизиты(Новые);", "КонецПроцедуры")
	if errs := moduleSelfErrs(strings.Join(dyn, "\n"), c, qSelf{"Document", "Заказ", "объект", false, rows}); len(errs) != 0 {
		t.Errorf("форма меняет реквизиты кодом: %v", errs)
	}
}

// dynBy: имя строкой в модуле, который зовёт ИзменитьРеквизиты, – динамическое; в другом модуле или без кавычек – нет;
// поиск упал – не знаем.
func TestDynBy(t *testing.T) {
	files := map[string][]string{
		"cf/CommonModules/Планирование/Ext/Module.bsl": {"\tФорма.ИзменитьРеквизиты(Добавляемые);",
			"\tДоп.Вставить(\"Имя\", \"ФормулаВычисление\");", "\t|Картинка, Флаг\";"},
		"cf/CommonModules/Прочее/Ext/Module.bsl": {"\tХ = \"НомерПартии\";"},
		"cf/CommonModules/УчетНДФЛ/Ext/Module.bsl": {"\tЗарплатаКадры.ИзменитьРеквизитыФормы(Форма, Массив);",
			"\tР = Новый РеквизитФормы(\"Вычет\", Тип);"},
	}
	search := func(term string) ([][2]string, error) {
		var out [][2]string
		for f, ls := range files {
			for _, l := range ls {
				if strings.Contains(l, term) {
					out = append(out, [2]string{f, l})
				}
			}
		}
		return out, nil
	}
	dyn := dynBy(search)
	for name, want := range map[string]bool{"ФормулаВычисление": true, "Флаг": true, "НомерПартии": false, "Форма": false, "Вычет": true} {
		if d, ok := dyn(name); !ok || d != want {
			t.Errorf("%s: %v %v, нужно %v", name, d, ok, want)
		}
	}
	failed := dynBy(func(string) ([][2]string, error) { return nil, os.ErrDeadlineExceeded })
	if _, ok := failed("Х"); ok {
		t.Error("поиск упал – не знаем")
	}
}

// Реквизит любой формы – таблица (дерево) значений: колонки из Form.xml; перебор, Добавить, индекс, ПолучитьЭлементы
// дерева, текущие данные таблицы формы с путём к реквизиту; имя поля формы вместо колонки – с подсказкой. Не судим:
// параметр и переменную с именем реквизита, динамические колонки (dyn).
func TestModuleSelfRowsFormValues(t *testing.T) {
	rows := &qFormRows{map[string]map[string]bool{}, map[string]string{"таблицаэлемент": "Таблица",
		"таблицаимя": "Таблица.Имя", "деревоэлемент": "Дерево"},
		map[string]qFormVals{"таблица": {words("имя сумма"), false}, "дерево": {words("узел"), true}}}
	c := qConf{dyn: func(n string) (bool, bool) { return n == "Динамическая", true }}
	lines := []string{
		"&НаСервере",
		"Процедура А()",
		"\tДля Каждого Стр Из Таблица Цикл",
		"\t\tХ = Стр.Имя + Стр.Цена; // ошибка",
		"\t\tХ = Стр.ТаблицаИмя; // ошибка",
		"\t\tХ = Стр.Динамическая;",
		"\tКонецЦикла;",
		"\tН = ЭтаФорма.Таблица.Добавить();",
		"\tН.Сумма = 1;",
		"\tН.Скидка = 2; // ошибка",
		"\tДля Каждого Э Из Дерево.ПолучитьЭлементы() Цикл",
		"\t\tХ = Э.Узел + Э.Лист; // ошибка",
		"\tКонецЦикла;",
		"\tХ = Таблица[0].Нет; // ошибка",
		"КонецПроцедуры",
		"&НаКлиенте",
		"Процедура Б()",
		"\tТ = Элементы.ТаблицаЭлемент.ТекущиеДанные;",
		"\tХ = Т.Сумма + Т.Нет; // ошибка",
		"\tХ = Элементы.ДеревоЭлемент.ТекущиеДанные.Узел;",
		"КонецПроцедуры",
		"&НаСервереБезКонтекста",
		"Процедура В(Таблица)",
		"\tДля Каждого Стр Из Таблица Цикл",
		"\t\tХ = Стр.Цена;",
		"\tКонецЦикла;",
		"КонецПроцедуры",
		"&НаСервереБезКонтекста",
		"Процедура Г()",
		"\tДерево = Новый ДеревоЗначений;",
		"\tДля Каждого Э Из Дерево.ПолучитьЭлементы() Цикл",
		"\t\tХ = Э.Лист;",
		"\tКонецЦикла;",
		"КонецПроцедуры",
	}
	var got, want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleSelfErrs(strings.Join(lines, "\n"), c, qSelf{form: rows})
	for _, e := range errs {
		got = append(got, e.line)
	}
	slices.Sort(got)
	got = slices.Compact(got)
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	for _, m := range []string{
		"Поле объекта не обнаружено («Стр.Цена»): у таблицы значений «Таблица» (реквизит формы) нет колонки «Цена»",
		"Поле объекта не обнаружено («Стр.ТаблицаИмя»): у таблицы значений «Таблица» (реквизит формы) нет колонки " +
			"«ТаблицаИмя» («ТаблицаИмя» – имя поля формы, его колонка – «Имя»)",
		"Поле объекта не обнаружено («Э.Лист»): у дерева значений «Дерево» (реквизит формы) нет колонки «Лист»",
	} {
		if !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
			t.Errorf("нет %q: %v", m, errs)
		}
	}
}
