// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Реквизит своего объекта через ЭтотОбъект или Ссылка, которого у объекта нет (check_own_refs.go).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Судим: «ЭтотОбъект.Имя» и «Ссылка.Имя» имени, которого у документа нет, одно имя – одна строка. Не судим: реквизит,
// табличную часть, свойство платформы, переменную модуля, метод, имя с проверкой литералом, ЭтотОбъект и Ссылка –
// параметр, присвоенная или перебор, модуль обработки (Ссылки нет), объект, которого не знаем.
func TestModuleOwnRefErrs(t *testing.T) {
	c := qConf{
		table: func(tag, name string) (string, bool) { return name, tag == "Document" && name == "Заказ" },
		names: func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
			d := py.NewDict[string, bool]()
			for _, n := range []string{"контрагент", "товары"} {
				d.Set(n, true)
			}
			return d, words("ссылка дата номер дополнительныесвойства"), nil
		},
	}
	lines := []string{
		"Перем Кеш;",
		"Процедура ПередЗаписью(Отказ)",
		"\tА = ЭтотОбъект.Контрагент;",
		"\tБ = ЭтотОбъект.Контрагнет; // ошибка",
		"\tЭтотОбъект.ДополнительныеСвойства.Вставить(\"А\", 1);",
		"\tЭтотОбъект.Записать();",
		"\tВ = Ссылка.Договор; // ошибка",
		"\tГ = Ссылка.Дата + ЭтотОбъект.Кеш;",
		"\tЕсли Метаданные().Реквизиты.Найти(\"Склад\") <> Неопределено Тогда Д = ЭтотОбъект.Склад; КонецЕсли;",
		"КонецПроцедуры",
		"Функция Чужая(Ссылка)",
		"\tВозврат Ссылка.Договор;",
		"КонецФункции",
		"Процедура Перебор(Список)",
		"\tДля Каждого Ссылка Из Список Цикл",
		"\t\tХ = Ссылка.Договор;",
		"\tКонецЦикла;",
		"КонецПроцедуры",
		"Процедура ПриСозданииНаСервере(ЭтотОбъект, Отказ) Экспорт",
		"\tА = ЭтотОбъект.Параметры;",
		"КонецПроцедуры",
		"Процедура Повтор()",
		"\tА = ЭтотОбъект.Контрагнет;",
		"\tБ = Ссылка.Договор;",
		"КонецПроцедуры",
	}
	text := strings.Join(lines, "\n")
	var want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleOwnRefErrs(text, c, qSelf{"Document", "Заказ", "", true, nil})
	var got []int
	for _, e := range errs {
		got = append(got, e.line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	if m := "Поле объекта не обнаружено («ЭтотОбъект.Контрагнет»): у документа «Заказ» нет реквизита «Контрагнет»"; errs[0].text != m {
		t.Errorf("%q\nнужно %q", errs[0].text, m)
	}
	for _, s := range []qSelf{{"Document", "Нет", "", true, nil}, {"InformationRegister", "Заказ", "", true, nil},
		{"Document", "Заказ", "объект", false, nil}} {
		if errs := moduleOwnRefErrs(text, c, s); len(errs) != 0 {
			t.Errorf("%v: %v", s, errs)
		}
	}
}

// TestExtOwnRefScan – кеши корпусов ENGINE_OWN_REF_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): модули объектов (с расширениями) – «НАЙДЕНО путь:строка: ошибка» moduleOwnRefErrs.
func TestExtOwnRefScan(t *testing.T) {
	roots := os.Getenv("ENGINE_OWN_REF_SCAN")
	if roots == "" {
		t.Skip("ENGINE_OWN_REF_SCAN не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	for _, dir := range strings.Split(roots, ",") {
		r := source.Open("scan", filepath.Base(dir), "src/cf", dir)
		r.Absent = func(string) bool { return true }
		if _, err := r.Catalog(); err != nil {
			t.Fatal(err)
		}
		c := queryConf(r)
		files := filepath.Join(dir, "files", "src")
		mods, found := 0, 0
		err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, "/Ext/ObjectModule.bsl") {
				return nil
			}
			rel, _ := filepath.Rel(files, p)
			m, ok := draftModuleOf(strings.TrimPrefix(filepath.ToSlash(rel), "cf/"))
			if !ok {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			mods++
			for _, e := range moduleOwnRefErrs(strings.TrimPrefix(string(b), "\ufeff"), c, m.self(r)) {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей объектов %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}

// Правка метаданных справочника без модуля убрала реквизит: «ЭтотОбъект.Имя» модуля объекта – новая ошибка.
func TestDraftOwnRefGone(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		cat = "src/cf/Catalogs/Склады.xml"
		mod = "src/cf/Catalogs/Склады/Ext/ObjectModule.bsl"
	)
	xml := func(attrs ...string) string {
		items := ""
		for i, a := range attrs {
			items += `<Attribute uuid="` + fmt.Sprint(i+2) + `"><Properties><Name>` + a +
				`</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>`
		}
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Склады</Name></Properties>` +
			`<ChildObjects>` + items + `</ChildObjects></Catalog></MetaDataObject>`
	}
	code := "Процедура ПередЗаписью(Отказ)\n\tА = ЭтотОбъект.Адрес;\n\tБ = ЭтотОбъект.Ответственный;\nКонецПроцедуры\n"
	open := func(x string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.склады": "Склады"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Склады</Catalog>\n" +
				"</ChildObjects></Configuration>",
			"files/" + cat: x, "files/" + mod: code}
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
	after := xml("Адрес")
	got, err := draftQueriesGone(open(xml("Адрес", "Ответственный")), open(after), map[string]string{cat: after}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := mod + ":3: Поле объекта не обнаружено («ЭтотОбъект.Ответственный»): у справочника «Склады» нет реквизита " +
		"«Ответственный»"
	if strings.Join(got, "\n") != want {
		t.Errorf("%s\nнужно:\n%s", strings.Join(got, "\n"), want)
	}
}
