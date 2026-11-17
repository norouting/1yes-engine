// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Движения документа по регистру, который в движениях документа не отмечен (check_records.go).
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
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Судим: «Движения.Имя» и «ЭтотОбъект.Движения.Имя» регистра не из движений документа – одно имя, одна строка. Не
// судим: регистр из движений, метод коллекции, проверку по метаданным и подсистеме (и процедуру, которую она зовёт),
// имя, которое процедура проверяет литералом, Движения – параметр процедуры, не модуль объекта документа, метаданные не
// прочитались.
func TestModuleRecordsErrs(t *testing.T) {
	c := qConf{metas: func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		if tag == "Document" && name == "Реализация" {
			return &meta.Meta{RegisterRecords: []string{"AccumulationRegister.Товары", "AccountingRegister.Хозрасчетный"}}, nil
		}
		return nil, nil
	}}
	lines := []string{
		"Процедура ОбработкаПроведения(Отказ, Режим)",
		"\tДвижения.Товары.Записывать = Истина;",
		"\tД = Движения.Взаиморасчеты.Добавить(); // ошибка",
		"\tДвижения.Записать();",
		"\tЭтотОбъект.Движения.Продажи.Записать(); // ошибка",
		"\tДвижения.Взаиморасчеты.Записать();",
		"\tДвижения.Хозрасчетный.Очистить();",
		"КонецПроцедуры",
		"Процедура Проверено()",
		"\tЕсли Метаданные().Движения.Содержит(Метаданные.РегистрыНакопления.Склад) Тогда",
		"\t\tДвижения.Склад.Записать();",
		"\tКонецЕсли;",
		"КонецПроцедуры",
		"Процедура Подсистема()",
		"\tЕсли ОбщегоНазначения.ПодсистемаСуществует(\"Мониторинг\") Тогда",
		"\t\tДвижения.Нарушения.Записывать = Истина;",
		"\t\tЗаполнитьНарушения();",
		"\tКонецЕсли;",
		"КонецПроцедуры",
		"Процедура ЗаполнитьНарушения()",
		"\tДвижения.Нарушения.Добавить();",
		"КонецПроцедуры",
		"Процедура Параметр(Движения)",
		"\tДвижения.Склад.Записать();",
		"КонецПроцедуры",
	}
	text := strings.Join(lines, "\n")
	var want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleRecordsErrs(text, c, qSelf{"Document", "Реализация", "", true, nil})
	var got []int
	for _, e := range errs {
		got = append(got, e.line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	if m := "Поле объекта не обнаружено («Движения.Взаиморасчеты»): у документа «Реализация» нет движений по регистру " +
		"«Взаиморасчеты» – регистр не отмечен в движениях документа"; errs[0].text != m {
		t.Errorf("%q\nнужно %q", errs[0].text, m)
	}
	for _, s := range []qSelf{{"Document", "Нет", "", true, nil}, {"Catalog", "Реализация", "", true, nil},
		{"Document", "Реализация", "объект", false, nil}} {
		if errs := moduleRecordsErrs(text, c, s); len(errs) != 0 {
			t.Errorf("%v: %v", s, errs)
		}
	}
}

// TestExtRecordsScan – кеши корпусов ENGINE_RECORDS_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): модули объектов документов (с расширениями) – «НАЙДЕНО путь:строка: ошибка» moduleRecordsErrs.
func TestExtRecordsScan(t *testing.T) {
	roots := os.Getenv("ENGINE_RECORDS_SCAN")
	if roots == "" {
		t.Skip("ENGINE_RECORDS_SCAN не задан")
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
			if err != nil || d.IsDir() || !strings.HasSuffix(p, "/Ext/ObjectModule.bsl") || !strings.Contains(p, "/Documents/") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(files, p)
			name := filepath.Base(filepath.Dir(filepath.Dir(p)))
			mods++
			text := strings.TrimPrefix(string(b), "\ufeff")
			for _, e := range moduleRecordsErrs(text, c, qSelf{"Document", name, "", true, nil}) {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей документов %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}

// Правка убрала регистр из движений документа, модуль объекта не трогала: его «Движения.Регистр» – новая ошибка.
func TestDraftRecordsGone(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		doc = "src/cf/Documents/Реализация.xml"
		mod = "src/cf/Documents/Реализация/Ext/ObjectModule.bsl"
	)
	xml := func(regs ...string) string {
		items := ""
		for _, r := range regs {
			items += `<xr:Item xsi:type="xr:MDObjectRef">AccumulationRegister.` + r + `</xr:Item>`
		}
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" ` +
			`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><Document uuid="1"><Properties><Name>Реализация</Name>` +
			`<RegisterRecords>` + items + `</RegisterRecords></Properties><ChildObjects/></Document></MetaDataObject>`
	}
	code := "Процедура ОбработкаПроведения(Отказ, Режим)\n\tДвижения.Товары.Записывать = Истина;\n" +
		"\tДвижения.Взаиморасчеты.Записывать = Истина;\nКонецПроцедуры\n"
	open := func(x string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.реализация": "Реализация"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Document>Реализация</Document>\n" +
				"</ChildObjects></Configuration>",
			"files/" + doc: x, "files/" + mod: code}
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
	after := xml("Товары")
	got, err := draftQueriesGone(open(xml("Товары", "Взаиморасчеты")), open(after), map[string]string{doc: after}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := mod + ":3: Поле объекта не обнаружено («Движения.Взаиморасчеты»): у документа «Реализация» нет движений по " +
		"регистру «Взаиморасчеты» – регистр не отмечен в движениях документа"
	if strings.Join(got, "\n") != want {
		t.Errorf("%s\nнужно:\n%s", strings.Join(got, "\n"), want)
	}
}
