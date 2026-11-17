// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Имена реквизитов строкой в ЗначениеРеквизитаОбъекта и ЗначенияРеквизитовОбъекта: ссылка – свой объект модуля
// («Ссылка», реквизит без имени, «ЭтотОбъект.Договор»), основной реквизит формы, звенья дальше по полю ссылочного
// типа, пустая ссылка и предопределённый элемент менеджера, переменная с одним присваиванием. Есть: реквизит,
// свойство платформы, Представление, звено «Договор.Организация». Не судим: параметр процедуры с именем реквизита,
// переменная, присвоенная дважды, поле составного типа, имя, которое процедура проверяет на существование, имя не
// словом, вызов с первым аргументом-выражением.
func TestModuleAttrErrs(t *testing.T) {
	type obj struct {
		attrs map[string][]string // реквизит → типы
	}
	objs := map[string]obj{
		"Document.Заказ": {map[string][]string{"Договор": {"cfg:CatalogRef.Договоры"}, "Сумма": {"xs:decimal"},
			"Основание": {"cfg:DocumentRef.Заказ", "cfg:CatalogRef.Договоры"}}},
		"Catalog.Договоры":         {map[string][]string{"Организация": {"cfg:CatalogRef.Организации"}}},
		"Catalog.Организации":      {map[string][]string{"ИНН": {"xs:string"}}},
		"InformationRegister.Цены": {map[string][]string{"Договор": {"cfg:CatalogRef.Договоры"}}},
	}
	table := func(tag, name string) (string, bool) {
		_, ok := objs[tag+"."+name]
		return name, ok
	}
	names := func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		o, ok := objs[tag+"."+name]
		if !ok {
			return nil, nil, nil
		}
		d := py.NewDict[string, bool]()
		for n := range o.attrs {
			d.Set(py.Lower(n), true)
		}
		return d, words("ссылка наименование код дата номер пометкаудаления"), map[string]map[string]bool{}
	}
	metas := func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		o, ok := objs[tag+"."+name]
		if !ok {
			return nil, nil
		}
		md := &meta.Meta{Attrs: py.NewDict[string, *meta.Attr]()}
		for n, ts := range o.attrs {
			md.Attrs.Set(n, &meta.Attr{Types: ts})
		}
		return md, nil
	}
	predef := func(tag, name string) map[string]bool {
		if tag+"."+name == "Catalog.Договоры" {
			return words("основной")
		}
		return nil
	}
	c := qConf{names: names, table: table, metas: metas, predef: predef}
	object := []string{
		"Процедура А(Параметр, Знач Договор)",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Ссылка, \"Сумма\") + ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Ссылка, \"Цена\"); // ошибка",
		"\tХ = ОбщегоНазначения.ЗначенияРеквизитовОбъекта(Ссылка, \"Дата, Номер, Представление, Договор.Организация\");",
		"\tХ = ОбщегоНазначения.ЗначенияРеквизитовОбъекта(Ссылка, \"Дата, Договор.Контрагент\"); // ошибка",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Договор, \"Нет\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Основание, \"Нет\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Справочники.Договоры.ПустаяСсылка(), \"Нет\"); // ошибка",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Справочники.Договоры.Основной, \"Организация\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Справочники.Договоры.НеПредопределённый, \"Нет\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Выбор(Параметр), \"Нет\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Ссылка, \"Нет КАК Н\");",
		"КонецПроцедуры",
		"Процедура Б()",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Договор, \"ИНН\"); // ошибка",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(",
		"\t\tЭтотОбъект.Договор.Организация, \"Наименование, Адрес\"); // ошибка",
		"\tОрг = ЭтотОбъект.Договор.Организация;",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Орг, \"КПП\"); // ошибка",
		"\tД = Договор;",
		"\tЕсли Условие Тогда Д = Неопределено; КонецЕсли;",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Д, \"Нет\");",
		"\tЕсли ОбщегоНазначения.ЕстьРеквизитОбъекта(\"Склад\", Метаданные()) Тогда",
		"\t\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Ссылка, \"Склад\");",
		"\tКонецЕсли;",
		"КонецПроцедуры",
	}
	form := []string{
		"&НаСервере",
		"Процедура В()",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Объект.Договор, \"Организация\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Объект.Ссылка, \"Нет\"); // ошибка",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Ссылка, \"Нет\");",
		"КонецПроцедуры",
	}
	record := []string{
		"&НаСервере",
		"Процедура Г()",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Запись.Договор, \"Организация\");",
		"\tХ = ОбщегоНазначения.ЗначениеРеквизитаОбъекта(Запись.Договор, \"Нет\"); // ошибка",
		"КонецПроцедуры",
	}
	for _, tc := range []struct {
		lines []string
		s     qSelf
	}{{object, qSelf{"Document", "Заказ", "", true, nil}}, {form, qSelf{"Document", "Заказ", "объект", false, nil}},
		{record, qSelf{"InformationRegister", "Цены", "запись", false, nil}}} {
		var got, want []int
		for i, ln := range tc.lines {
			if strings.Contains(ln, "// ошибка") {
				want = append(want, i+1)
			}
		}
		errs := moduleAttrErrs(strings.Join(tc.lines, "\n"), c, tc.s)
		for _, e := range errs {
			got = append(got, e.line)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
		}
	}
	errs := moduleAttrErrs(strings.Join(object, "\n"), c, qSelf{"Document", "Заказ", "", true, nil})
	for _, m := range []string{
		"Неверный второй параметр Реквизиты в функции ОбщегоНазначения.ЗначениеРеквизитаОбъекта: у документа «Заказ» нет поля «Цена»",
		"Неверный второй параметр Реквизиты в функции ОбщегоНазначения.ЗначенияРеквизитовОбъекта: у справочника «Договоры» нет поля «Контрагент»",
		"Неверный второй параметр Реквизиты в функции ОбщегоНазначения.ЗначениеРеквизитаОбъекта: у справочника «Организации» нет поля «Адрес»",
	} {
		if !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
			t.Errorf("нет %q: %v", m, errs)
		}
	}
	if errs := moduleAttrErrs(strings.Join(object, "\n"), c, qSelf{}); len(errs) != 1 { // только пустая ссылка менеджера
		t.Errorf("без объекта модуля: %v", errs)
	}
}

// TestExtAttrScan – кеши корпусов ENGINE_ATTR_SCAN (как TestExtQueryScan, только на сервере): каждое имя реквизита
// строкой в ЗначениеРеквизитаОбъекта, которого у объекта нет, – строка «НАЙДЕНО путь:строка: ошибка». ENGINE_ATTR_MUT –
// мутанты: имя «Х» – «НетХ» (найдено – сколько вызовов проверка судит); ENGINE_ATTR_OBJ – и объекты, записи регистров,
// менеджеры (moduleObjErrs); ENGINE_ATTR_STRUCT – и ключи структур (moduleStructErrs); ENGINE_ATTR_OWN – только своя
// таблица значений процедуры (moduleOwnTableErrs); ENGINE_ATTR_CUT – только колонки, которые убрали Свернуть и
// Скопировать (moduleCutTableErrs); ENGINE_ATTR_KEYS – только ключи структур (moduleStructErrs).
func TestExtAttrScan(t *testing.T) {
	roots, mut, obj, st := os.Getenv("ENGINE_ATTR_SCAN"), os.Getenv("ENGINE_ATTR_MUT") != "", os.Getenv("ENGINE_ATTR_OBJ") != "", os.Getenv("ENGINE_ATTR_STRUCT") != ""
	if roots == "" {
		t.Skip("ENGINE_ATTR_SCAN не задан")
	}
	own, cut, keys := os.Getenv("ENGINE_ATTR_OWN") != "", os.Getenv("ENGINE_ATTR_CUT") != "", os.Getenv("ENGINE_ATTR_KEYS") != ""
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
		c.dyn = dynBy(func(term string) ([][2]string, error) { // поиск по коду – grep по файлам корпуса, с регистром
			b, err := exec.Command("grep", "-rF", "--include=*.bsl", "-e", term, files).Output()
			if err != nil && len(b) == 0 {
				return nil, nil // не нашёл
			}
			var out [][2]string
			for _, l := range strings.Split(string(b), "\n") {
				if f, t, ok := strings.Cut(l, ":"); ok {
					out = append(out, [2]string{f, t})
				}
			}
			return out, nil
		})
		mods, typed, found := 0, 0, 0
		err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			text := strings.TrimPrefix(string(b), "\ufeff")
			if mut { // мутанты: имя каждого реквизита строкой – с приставкой «Нет» (сколько вызовов проверка судит)
				text = qAttrMut.Sub(`\g<1>Нет\g<2>`, text, 0)
			}
			mods++
			rel, _ := filepath.Rel(files, p)
			if own || cut || keys {
				errs := moduleOwnTableErrs
				if cut {
					errs = moduleCutTableErrs
				} else if keys {
					errs = func(text string) []qErr { return moduleStructErrsWith(text, c.common) }
				}
				for _, e := range errs(text) {
					found++
					fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
				}
				return nil
			}
			s := qSelf{}
			if m, ok := draftModuleOf(strings.TrimPrefix(filepath.ToSlash(rel), "cf/")); ok {
				s = m.self(r)
			}
			if s.kind != "" {
				typed++
			}
			errs := moduleSelfErrs(text, c, s)
			if obj {
				errs = append(errs, moduleObjErrs(text, c)...)
			}
			if st {
				errs = append(errs, moduleStructErrs(text)...)
			}
			for _, e := range errs {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей %d, со своим объектом %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, typed, found)
	}
}

// qAttrMut – «ЗначениеРеквизитаОбъекта(<аргумент>, "» (группа 1) и имя (2) – для мутантов TestExtAttrScan
var qAttrMut = pyre.MustCompile(`((?:ЗначениеРеквизитаОбъекта|ЗначенияРеквизитовОбъекта)\s*\(\s*[^,()";]+(?:\(\s*\))?\s*,\s*")(\w)`, pyre.I)
