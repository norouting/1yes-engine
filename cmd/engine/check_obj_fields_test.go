// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Реквизита нет: новый объект и ссылка из метода менеджера (чтение и присваивание, регистр не важен), объект ссылки
// (ПолучитьОбъект), строки табличной части (перебор, Добавить, «О.ТЧ[i]»), обработка (Создать); экспортная
// переменная модуля объекта – есть. Не судим: метод объекта, латиница, переменную присваивают дважды, переменная
// модуля, оператор Выполнить, вызов – не всё выражение, объекта нет, имён объекта или его модуля не знаем, обращение до
// создания.
func TestModuleObjErrs(t *testing.T) {
	dict := func(ns ...string) *py.Dict[string, bool] {
		d := py.NewDict[string, bool]()
		for _, n := range ns {
			d.Set(n, true)
		}
		return d
	}
	names := func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		switch tag + "." + name {
		case "Document.Расход":
			return dict("склад", "товары"), words("номер дата ссылка дополнительныесвойства"),
				map[string]map[string]bool{"товары": words("номенклатура количество")}
		case "Document.Прочее":
			return dict("склад"), map[string]bool{}, map[string]map[string]bool{}
		case "Catalog.Валюты":
			return dict("наименованиеполное"), words("код наименование ссылка"), map[string]map[string]bool{}
		case "DataProcessor.Загрузка":
			return dict("файл"), map[string]bool{}, map[string]map[string]bool{}
		}
		return nil, nil, nil
	}
	table := func(tag, name string) (string, bool) { return name, name != "Нет" }
	lines := []string{
		"Перем Модульная;",
		"Процедура А()",
		"\tД = Документы.Расход.СоздатьДокумент();",
		"\tД.Склад = 1; Д.номер = 2; Д.ДополнительныеСвойства.Вставить(\"Х\");",
		"\tД.Склады = 1; // ошибка",
		"\tХ = Д.Записать() + Д.Recorder;",
		"\tСтр = Д.Товары.Добавить();",
		"\tСтр.Номенклатура = 1; Стр.НомерСтроки = 2;",
		"\tСтр.Цена = Стр.Цена + 3; // ошибка (одна на строку)",
		"\tДля Каждого Т Из Д.Товары Цикл",
		"\t\tХ = Т.Количество + Т.Сумма; // ошибка",
		"\tКонецЦикла;",
		"\tХ = Д.Товары[0].Номер; // ошибка",
		"\tР = Справочники.Валюты.НайтиПоКоду(\"643\");",
		"\tХ = Р.Код + Р.НаименованиеПолное + Р.Курс; // ошибка",
		"\tО = Р.ПолучитьОбъект();",
		"\tО.Кратность = 1; // ошибка",
		"\tОбр = Обработки.Загрузка.Создать();",
		"\tХ = Обр.Файл + Обр.Путь + Обр.Регистрация; // ошибка",
		"КонецПроцедуры",
		"Процедура Б()",
		"\tХ = Д.Нет;",
		"\tД = Документы.Расход.СоздатьДокумент();",
		"\tЕсли Условие Тогда",
		"\t\tД = Другой;",
		"\tКонецЕсли;",
		"\tХ = Д.Нет;",
		"\tМодульная = Документы.Расход.СоздатьДокумент();",
		"\tХ = Модульная.Нет;",
		"\tН = Документы.Расход.СоздатьДокумент().Склад;",
		"\tЗ = Документы.Нет.СоздатьДокумент();",
		"\tХ = З.Нет;",
		"\tУ = Документы.Прочее.СоздатьДокумент();",
		"\tХ = У.Нет;",
		"КонецПроцедуры",
		"Процедура В()",
		"\tД = Документы.Расход.СоздатьДокумент();",
		"\tВыполнить(Код);",
		"\tХ = Д.Нет;",
		"КонецПроцедуры",
	}
	var got, want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	exports := func(tag, name string) (map[string]bool, bool) {
		if name == "Прочее" {
			return nil, false
		}
		if name == "Загрузка" {
			return words("регистрация"), true
		}
		return map[string]bool{}, true
	}
	errs := moduleObjErrs(strings.Join(lines, "\n"), qConf{names: names, table: table, exports: exports})
	for _, e := range errs {
		got = append(got, e.line)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	for _, m := range []string{
		"Поле объекта не обнаружено («Д.Склады»): у документа «Расход» нет реквизита «Склады»",
		"Поле объекта не обнаружено («Т.Сумма»): у табличной части «Товары» документа «Расход» нет колонки «Сумма»",
		"Поле объекта не обнаружено («Д.Товары[...].Номер»): у табличной части «Товары» документа «Расход» нет колонки «Номер»",
		"Поле объекта не обнаружено («О.Кратность»): у справочника «Валюты» нет реквизита «Кратность»",
	} {
		if !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
			t.Errorf("нет %q: %v", m, errs)
		}
	}
}
