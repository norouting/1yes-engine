// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Вызовы через имя модуля в правке и в модулях вне правки (check_calls.go).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

// Правка добавила обязательный параметр процедуре Ф общего модуля, удалила функцию Г и процедуру Пересчитать модуля
// менеджера: модуль вне правки, который их зовёт, – «Недостаточно фактических параметров», «Метод объекта не
// обнаружен» с пометкой; вызов, сломанный и до правки (Общий.Нет), и процедура, которую правка не трогала (Без), – не
// судим. Модуль правки – новые вызовы процедуры, которой нет, и с лишними аргументами, без пометки.
func TestDraftCalls(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		common = "src/cf/CommonModules/Общий/Ext/Module.bsl"
		mine   = "src/cf/CommonModules/Правка/Ext/Module.bsl"
		mgr    = "src/cf/Catalogs/Товары/Ext/ManagerModule.bsl"
	)
	oldCommon := "Процедура Ф(А) Экспорт\nКонецПроцедуры\n\nФункция Г() Экспорт\n\tВозврат 1;\nКонецФункции\n\n" +
		"Процедура Без(А = 1) Экспорт\nКонецПроцедуры\n"
	newCommon := "Процедура Ф(А, Б) Экспорт\nКонецПроцедуры\n\nПроцедура Без(А = 1) Экспорт\nКонецПроцедуры\n"
	oldMgr := "Функция Пересчитать(А) Экспорт\n\tВозврат 1;\nКонецФункции\n"
	newMgr := "Функция ПересчитатьВсе(А) Экспорт\n\tВозврат 1;\nКонецФункции\n"
	oldMine := "Процедура П() Экспорт\n\tОбщий.Без();\nКонецПроцедуры\n"
	newMine := "Процедура П() Экспорт\n\tОбщий.Без();\n\tОбщий.Ф(1, 2);\n\tОбщий.Опечатка();\n" +
		"\tСправочники.Товары.НетМетода();\n\tОбщий.Без(1, 2);\n\tА = Новый ОписаниеОповещения(\"Нет\", Общий);\n" +
		"\tА = Новый ОписаниеОповещения(\"Без\", Общий);\n\tЗ = Новый Запрос(\"ВЫБРАТЬ &Б\");\n\tЗ.Выполнить();\n" +
		"КонецПроцедуры\n"
	other := "Процедура П() Экспорт\n\tОбщий.Ф(1);\n\tА = Общий.Г();\n\tОбщий.Без();\n" +
		"\tСправочники.Товары.Пересчитать(1);\n\tОбщий.Нет();\nКонецПроцедуры\n"
	open := func(cmod, man, own string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"общий": "Общий", "правка": "Правка", "чужой": "Чужой"}, "global": {}, ` +
				`"objects": {"Catalog.товары": "Товары"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>Общий</CommonModule>\n" +
				"\t<CommonModule>Правка</CommonModule>\n\t<CommonModule>Чужой</CommonModule>\n\t<Catalog>Товары</Catalog>\n" +
				"</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Товары.xml": `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="1">` +
				`<Properties><Name>Товары</Name></Properties><ChildObjects/></Catalog></MetaDataObject>`,
			"files/" + common: cmod, "files/" + mgr: man, "files/" + mine: own,
			"files/src/cf/CommonModules/Чужой/Ext/Module.bsl": other}
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	got, err := draftQueries(open(oldCommon, oldMgr, oldMine), open(newCommon, newMgr, newMine),
		map[string]string{common: newCommon, mgr: newMgr, mine: newMine})
	if err != nil {
		t.Fatal(err)
	}
	const others = "src/cf/CommonModules/Чужой/Ext/Module.bsl"
	want := []string{mine + ":6: Слишком много фактических параметров «Общий.Без»",
		mine + ":4: Метод объекта не обнаружен «Общий.Опечатка»",
		mine + ":5: Метод объекта не обнаружен «Справочники.Товары.НетМетода»",
		mine + ":7: Метод объекта не обнаружен «Общий.Нет»",
		mine + ":10: Не задано значение параметра «Б»",
		others + ":2: Недостаточно фактических параметров «Общий.Ф»" + qOthersMark,
		others + ":3: Метод объекта не обнаружен «Общий.Г»" + qOthersMark,
		others + ":5: Метод объекта не обнаружен «Справочники.Товары.Пересчитать»" + qOthersMark}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("вызовы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// правка без смены процедур – модули вне правки не ищем
	got, err = draftQueries(open(oldCommon, oldMgr, oldMine), open(oldCommon+"\n", oldMgr, oldMine),
		map[string]string{common: oldCommon + "\n"})
	if err != nil || len(got) != 0 {
		t.Errorf("правка без смены процедур: %v %v", got, err)
	}
}

// TestExtCallersScan – ENGINE_CALLS_SCAN=<кеш корпуса> и ENGINE_CALLS_SWAP=<папка> (только на сервере): правка корпуса
// – модули из <папка>/before и <папка>/after (пути от корня выгрузки); что draftQueries найдёт в правке и в модулях вне
// правки, строкой «НАЙДЕНО ...».
func TestExtCallersScan(t *testing.T) {
	dir, swap := os.Getenv("ENGINE_CALLS_SCAN"), os.Getenv("ENGINE_CALLS_SWAP")
	if dir == "" || swap == "" {
		t.Skip("ENGINE_CALLS_SCAN или ENGINE_CALLS_SWAP не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	repo := source.Open("scan", filepath.Base(dir), "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	localSearch(repo, dir)
	if _, err := repo.Catalog(); err != nil {
		t.Fatal(err)
	}
	side := func(name string) map[string][]byte {
		out := map[string][]byte{}
		root := filepath.Join(swap, name)
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(root, p)
			out[repo.Root+"/"+filepath.ToSlash(rel)] = b
			return nil
		})
		return out
	}
	was, now := side("before"), side("after")
	drafts := map[string]string{}
	for p, b := range now {
		drafts[p] = string(b)
	}
	start := time.Now()
	got, err := draftQueries(flows.Overlay(repo, was), flows.Overlay(repo, now), drafts)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range got {
		fmt.Printf("НАЙДЕНО %s\n", x)
	}
	fmt.Printf("ВСЕГО %d из %d модулей правки за %s\n", len(got), len(drafts), time.Since(start).Round(time.Second))
}

// Модуль формы правки обращается к элементу, которого у формы нет (опечатка), и к элементу, который правка убрала с
// формы, – «Поле объекта не обнаружено»; элемент, которого не было и до правки, автоимя таблицы и имя, которое строкой
// добавляет код конфигурации (библиотека), – не судим. Правка одной формы (без модуля) – обращения модуля к убранному
// элементу; элементы форм ветки (items) – известны.
func TestDraftItems(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		form = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form.xml"
		mod  = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form/Module.bsl"
	)
	xml := func(group string) string {
		return `<Form><AutoCommandBar name="ФормаКоманднаяПанель" id="-1"/><ChildItems>` +
			`<InputField name="Номер" id="1"><ContextMenu name="НомерКонтекстноеМеню" id="2"/></InputField>` + group +
			`<Table name="Список" id="4"/></ChildItems><Attributes><Attribute name="Реквизит" id="5"/></Attributes></Form>`
	}
	oldForm, newForm := xml(`<UsualGroup name="Группа" id="3"/>`), xml("")
	oldMod := "&НаСервере\nПроцедура П()\n\tЭлементы.Номер.Видимость = Ложь;\n\tЭлементы.Группа.Видимость = Ложь;\n" +
		"\tЭлементы.Пропал.Видимость = Ложь;\nКонецПроцедуры\n"
	newMod := "&НаСервере\nПроцедура П()\n\tЭлементы.Номер.Видимость = Ложь;\n\tЭлементы.Группа.Видимость = Ложь;\n" +
		"\tЭлементы.Пропал.Видимость = Ложь;\n\tЭлементы.Нмоер.Видимость = Ложь;\n\tЭлементы.СписокСоздать.Видимость = Ложь;\n" +
		"\tЭлементы.Библиотечный.Видимость = Ложь;\n\tЭлементы.Реквизит.Видимость = Ложь;\nКонецПроцедуры\n"
	open := func(x, m string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"библиотека": "Библиотека"}, "global": {}, "objects": {"Catalog.товары": "Товары"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>Библиотека</CommonModule>\n" +
				"\t<Catalog>Товары</Catalog>\n</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Товары.xml": `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="1">` +
				`<Properties><Name>Товары</Name></Properties><ChildObjects><Form>ФормаЭлемента</Form></ChildObjects></Catalog>` +
				`</MetaDataObject>`,
			"files/" + form: x, "files/" + mod: m,
			"files/src/cf/CommonModules/Библиотека/Ext/Module.bsl": "Процедура Добавить(Форма) Экспорт\n" +
				"\tФорма.Элементы.Добавить(\"Библиотечный\", Тип(\"ГруппаФормы\"));\nКонецПроцедуры\n"}
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	for _, c := range []struct {
		name   string
		drafts map[string]string
		items  []string
		want   []string
	}{
		{"модуль и форма", map[string]string{form: newForm, mod: newMod}, nil,
			[]string{mod + ":4: Поле объекта не обнаружено (Группа)", mod + ":6: Поле объекта не обнаружено (Нмоер)",
				mod + ":9: Поле объекта не обнаружено (Реквизит)"}},
		{"только форма", map[string]string{form: newForm}, nil, []string{mod + ":4: Поле объекта не обнаружено (Группа)"}},
		{"элементы форм ветки", map[string]string{mod: newMod}, []string{"нмоер", "реквизит"}, nil},
	} {
		x, m := newForm, oldMod
		if _, ok := c.drafts[form]; !ok {
			x = oldForm
		}
		if d, ok := c.drafts[mod]; ok {
			m = d
		}
		got, err := draftQueriesGone(open(oldForm, oldMod), open(x, m), c.drafts, nil, c.items)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n%s\nнужно:\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// Поле основного реквизита формы объекта, которого у объекта нет («Объект.Нет»), – «Поле объекта не обнаружено»
// во всех процедурах правки; реквизит, табличная часть, стандартный реквизит и свойство платформы – есть; форма
// без основного реквизита объекта (список) – не судим.
func TestDraftMainFields(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		form = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form.xml"
		mod  = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form/Module.bsl"
	)
	xml := func(typ string) string {
		return `<Form xmlns:v8="http://v8.1c.ru/8.1/data/core"><Attributes><Attribute name="Объект" id="1"><Type>` +
			`<v8:Type>` + typ + `</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>` +
			`<Attribute name="Реквизит" id="2"/></Attributes></Form>`
	}
	oldMod := "&НаСервере\nПроцедура П()\n\tА = Объект.Цена;\nКонецПроцедуры\n"
	newMod := "&НаСервере\nПроцедура П()\n\tА = Объект.Цена;\n\tБ = Объект.Цнеа;\n\tОбъект.Состав.Очистить();\n" +
		"\tВ = Объект.Наименование + Объект.Ссылка + Объект.ПометкаУдаления;\n\tОбъект.Склад = 1;\nКонецПроцедуры\n"
	open := func(x, m string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.товары": "Товары"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Товары</Catalog>\n" +
				"</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Товары.xml": `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" ` +
				`xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1">` +
				`<Properties><Name>Товары</Name><DescriptionLength>25</DescriptionLength></Properties><ChildObjects>` +
				`<Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
				`</Attribute><TabularSection uuid="3"><Properties><Name>Состав</Name></Properties><ChildObjects/>` +
				`</TabularSection><Form>ФормаЭлемента</Form></ChildObjects></Catalog></MetaDataObject>`,
			"files/" + form: x, "files/" + mod: m}
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	for _, c := range []struct {
		name, typ string
		want      []string
	}{
		{"форма объекта", "cfg:CatalogObject.Товары",
			[]string{mod + ":4: Поле объекта не обнаружено (Цнеа)", mod + ":7: Поле объекта не обнаружено (Склад)"}},
		{"форма списка", "cfg:DynamicList", nil},
		{"объект другого справочника", "cfg:CatalogObject.Склады", nil},
	} {
		got, err := draftQueriesGone(open(xml(c.typ), oldMod), open(xml(c.typ), newMod), map[string]string{mod: newMod},
			nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n%s\nнужно:\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// Параметр формы на клиенте, которого форма не объявила: новые обращения правки – «Поле объекта не обнаружено»;
// объявленный в Form.xml, стандартный и прочитанный на сервере – нет.
func TestDraftFormParams(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		form = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form.xml"
		mod  = "src/cf/Catalogs/Товары/Forms/ФормаЭлемента/Ext/Form/Module.bsl"
		xml  = `<Form xmlns:v8="http://v8.1c.ru/8.1/data/core"><Parameters><Parameter name="Организация"><Type>` +
			`<v8:Type>xs:string</v8:Type></Type></Parameter></Parameters></Form>`
	)
	oldMod := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tА = Параметры.Склад;\n" +
		"КонецПроцедуры\n"
	newMod := oldMod + "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\n\tА = Параметры.Организация;\n\tБ = Параметры.Ключ;\n" +
		"\tВ = Параметры.Склад;\nКонецПроцедуры\n"
	open := func(m string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.товары": "Товары"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Товары</Catalog>\n" +
				"</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Товары.xml": `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="1">` +
				`<Properties><Name>Товары</Name></Properties><ChildObjects><Form>ФормаЭлемента</Form></ChildObjects>` +
				`</Catalog></MetaDataObject>`,
			"files/" + form: xml, "files/" + mod: m}
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	got, err := draftQueriesGone(open(oldMod), open(newMod), map[string]string{mod: newMod}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := mod + ":9: Поле объекта не обнаружено («Параметры.Склад»): у формы нет параметра «Склад» – необъявленный " +
		"параметр есть только в ПриСозданииНаСервере, на клиенте – объявленные в форме"
	if strings.Join(got, "\n") != want {
		t.Errorf("%s\nнужно:\n%s", strings.Join(got, "\n"), want)
	}
}
