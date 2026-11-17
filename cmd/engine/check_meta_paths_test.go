// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Путь по метаданным к реквизиту, табличной части, форме или макету объекта, которых нет
// (check_meta_paths.go).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func metaPathConf() qConf {
	doc := &meta.Meta{Kind: "Document", Name: "Заказ", Attrs: py.NewDict[string, *meta.Attr](),
		TS: py.NewDict[string, *meta.TS](), Forms: []string{"ФормаДокумента"}, Templates: []string{"Печать"}}
	doc.Attrs.Set("Контрагент", &meta.Attr{Role: "Attribute"})
	cols := py.NewDict[string, *meta.Attr]()
	cols.Set("Номенклатура", &meta.Attr{Role: "Attribute"})
	doc.TS.Set("Товары", &meta.TS{Cols: cols})
	reg := &meta.Meta{Kind: "InformationRegister", Name: "Цены", Attrs: py.NewDict[string, *meta.Attr](),
		TS: py.NewDict[string, *meta.TS]()}
	reg.Attrs.Set("Номенклатура", &meta.Attr{Role: "Dimension"})
	reg.Attrs.Set("Цена", &meta.Attr{Role: "Resource"})
	common := py.NewDict[string, string]()
	common.Set("организация", "Организация")
	return qConf{metas: func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		switch {
		case tag == "Document" && py.Lower(name) == "заказ":
			return doc, common
		case tag == "InformationRegister" && py.Lower(name) == "цены":
			return reg, common
		}
		return nil, common
	}}
}

// Судим: реквизит, стандартный реквизит, табличная часть, её колонка, форма, макет, измерение и ресурс, которых нет,
// через «Метаданные.Коллекция.Имя» и «Метаданные()» модуля объекта; одно имя – одна строка. Не судим: что есть (без
// учёта регистра), общий реквизит, метод коллекции, имя с проверкой строкой, тело Попытка, объект, которого нет, модуль
// не объекта для «Метаданные()», модуль со своей переменной «Метаданные».
func TestModuleMetaPathErrs(t *testing.T) {
	c := metaPathConf()
	lines := []string{
		"Процедура А()",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Контрагент.Тип;",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.контрагент.Синоним;",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Контрагнет.Тип; // ошибка",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Номер.Тип; // ошибка",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Организация.Тип;",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Найти(\"Нет\");",
		"\tТ = Метаданные.Документы.Заказ.ТабличныеЧасти.Товары.Реквизиты.Номенклатура.Тип;",
		"\tТ = Метаданные.Документы.Заказ.ТабличныеЧасти.Товары.Реквизиты.Количество.Тип; // ошибка",
		"\tТ = Метаданные.Документы.Заказ.ТабличныеЧасти.Услуги; // ошибка",
		"\tТ = Метаданные.Документы.Заказ.Формы.ФормаДокумента;",
		"\tТ = Metadata.Documents.Заказ.Forms.ФормаСписка; // ошибка",
		"\tТ = Метаданные.Документы.Заказ.Макеты.Печать;",
		"\tТ = Метаданные.Документы.Заказ.Макеты.Накладная; // ошибка",
		"\tТ = Метаданные.Документы.НетТакого.Реквизиты.Нет;",
		"\tТ = Метаданные.РегистрыСведений.Цены.Измерения.Номенклатура;",
		"\tТ = Метаданные.РегистрыСведений.Цены.Ресурсы.Номенклатура; // ошибка",
		"\tТ = Метаданные.РегистрыСведений.Цены.Ресурсы.Цена;",
		"\tТ = Метаданные().Реквизиты.Склад; // ошибка",
		"\tТ = ЭтотОбъект.Метаданные().Реквизиты.Контрагент;",
		"\tЕсли Метаданные().Реквизиты.Найти(\"Проверен\") <> Неопределено Тогда Т = Метаданные().Реквизиты.Проверен; КонецЕсли;",
		"\tПопытка",
		"\t\tТ = Метаданные().Реквизиты.Склад2;",
		"\tИсключение",
		"\tКонецПопытки;",
		"\tТ = Метаданные.Документы.Заказ.Реквизиты.Контрагнет.Синоним;",
		"\tТ = Объект.Метаданные().Реквизиты.Склад3;",
		"КонецПроцедуры",
	}
	text := strings.Join(lines, "\n")
	var want []string
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, fmt.Sprint(i+1))
		}
	}
	var got []string
	errs := moduleMetaPathErrs(text, c, qSelf{"Document", "Заказ", "", true, nil})
	for _, e := range errs {
		got = append(got, fmt.Sprint(e.line))
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	for i, m := range map[int]string{
		0: "Поле объекта не обнаружено («Метаданные.Документы.Заказ.Реквизиты.Контрагнет»): у документа «Заказ» нет " +
			"реквизита «Контрагнет»",
		2: "Поле объекта не обнаружено («Метаданные.Документы.Заказ.ТабличныеЧасти.Товары.Реквизиты.Количество»): у " +
			"табличной части «Товары» документа «Заказ» нет реквизита «Количество»",
		6: "Поле объекта не обнаружено («Метаданные.РегистрыСведений.Цены.Ресурсы.Номенклатура»): у регистра сведений " +
			"«Цены» нет ресурса «Номенклатура»",
		7: "Поле объекта не обнаружено («Метаданные().Реквизиты.Склад»): у документа «Заказ» нет реквизита «Склад»",
	} {
		if errs[i].text != m {
			t.Errorf("%d: %q\nнужно %q", i, errs[i].text, m)
		}
	}
	// модуль не объекта: «Метаданные()» не судим, «Метаданные.Документы...» – да
	if errs := moduleMetaPathErrs("Т = Метаданные().Реквизиты.Склад;\nТ = Метаданные.Документы.Заказ.Формы.Нет;", c,
		qSelf{}); len(errs) != 1 || errs[0].line != 2 {
		t.Errorf("не объект: %v", errs)
	}
	for _, own := range []string{"Перем Метаданные;\n", "Процедура Б(Метаданные)\nКонецПроцедуры\n",
		"Метаданные = Получить();\n", "А = 1; Перейти ~М;\n"} {
		if errs := moduleMetaPathErrs(own+text, c, qSelf{"Document", "Заказ", "", true, nil}); len(errs) != 0 {
			t.Errorf("%q: %v", own, errs)
		}
	}
}

// TestExtMetaPathScan – кеши корпусов ENGINE_META_PATH_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): все модули конфигурации и расширений – «НАЙДЕНО путь:строка: ошибка».
func TestExtMetaPathScan(t *testing.T) {
	roots := os.Getenv("ENGINE_META_PATH_SCAN")
	if roots == "" {
		t.Skip("ENGINE_META_PATH_SCAN не задан")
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
		n, found := 0, 0
		_ = filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			x, err := os.ReadFile(p)
			if err != nil || !strings.Contains(string(x), "етаданные") && !strings.Contains(string(x), "etadata") {
				return nil
			}
			fr, _ := filepath.Rel(files, p)
			fr = filepath.ToSlash(fr)
			rel, ok := strings.CutPrefix(fr, "cf/")
			if r, ext := strings.CutPrefix(fr, "cfe/"); ext { // модуль расширения: «cfe/<расширение>/...»
				_, rel, ok = strings.Cut(r, "/")
			}
			s := qSelf{}
			if m, mod := draftModuleOf(rel); ok && mod {
				s = m.self(r)
			}
			n++
			for _, e := range moduleMetaPathErrs(strings.TrimPrefix(string(x), "\ufeff"), c, s) {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", fr, e.line, e.text)
			}
			return nil
		})
		fmt.Printf("КОРПУС %s: модулей с метаданными %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), n, found)
	}
}
