// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Макет строкой, которого нет у объекта или среди общих макетов (check_templates.go).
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

// Судим: свой макет, макет через менеджер, общий макет, путь БСП – имени нет (и в ветке Исключение). Не судим: макет
// есть (и с суффиксом языка у пути БСП), склейку, имя с проверкой литералом, объект, которого нет, тело Попытка, модуль
// не объекта (свой макет).
func TestModuleTemplateErrs(t *testing.T) {
	c := qConf{
		table: func(tag, name string) (string, bool) {
			return name, tag == "Document" && name == "Заказ" || tag == "Report" && name == "Продажи"
		},
		metas: func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
			switch {
			case tag == "Document" && name == "Заказ":
				return &meta.Meta{Templates: []string{"ПФ_MXL_Заказ", "ПФ_MXL_Счет_ru"}}, nil
			case tag == "Report" && name == "Продажи":
				return &meta.Meta{Templates: []string{"ОсновнаяСхема"}}, nil
			}
			return nil, nil
		},
		tpls:     func(name string) bool { return name == "Общий" },
		tplsLang: func(name string) bool { return name == "ОбщийЯз" },
	}
	lines := []string{
		"Функция Печать()",
		"\tМ = ПолучитьМакет(\"ПФ_MXL_Заказ\");",
		"\tМ = ПолучитьМакет(\"ПФ_MXL_Заказ2\"); // ошибка",
		"\tМ = ЭтотОбъект.ПолучитьМакет(\"ПФ_MXL_Заказ2\");",
		"\tМ = ПолучитьМакет(\"ПФ_\" + Имя);",
		"\tМ = Отчеты.Продажи.ПолучитьМакет(\"ОсновнаяСхема\");",
		"\tМ = Отчеты.Продажи.ПолучитьМакет(\"Схема\"); // ошибка",
		"\tМ = Отчеты.НетОтчета.ПолучитьМакет(\"Схема\");",
		"\tМ = ПолучитьОбщийМакет(\"Общий\");",
		"\tМ = ПолучитьОбщийМакет(\"НетОбщего\"); // ошибка",
		"\tМ = УправлениеПечатью.МакетПечатнойФормы(\"Документ.Заказ.ПФ_MXL_Заказ\");",
		"\tМ = УправлениеПечатью.МакетПечатнойФормы(\"Документ.Заказ.ПФ_MXL_Счет\", КодЯзыка);",
		"\tМ = УправлениеПечатью.МакетПечатнойФормы(\"Документ.Заказ.ПФ_MXL_Акт\"); // ошибка",
		"\tМ = УправлениеПечатью.МакетПечатнойФормы(\"ОбщийМакет.ОбщийЯз\");",
		"\tМ = УправлениеПечатью.МакетПечатнойФормы(\"ОбщийМакет.НетОбщего2\"); // ошибка",
		"КонецФункции",
		"Функция Проверка()",
		"\tПопытка",
		"\t\tМ = ПолучитьОбщийМакет(\"НетОбщего3\");",
		"\tИсключение",
		"\t\tМ = ПолучитьОбщийМакет(\"НетОбщего4\"); // ошибка",
		"\tКонецПопытки;",
		"\tЕсли Метаданные().Макеты.Найти(\"ПФ_Старый\") <> Неопределено Тогда М = ПолучитьМакет(\"ПФ_Старый\"); КонецЕсли;",
		"КонецФункции",
	}
	text := strings.Join(lines, "\n")
	var want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleTemplateErrs(text, c, [2]string{"Document", "Заказ"})
	var got []int
	for _, e := range errs {
		got = append(got, e.line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	if m := "Ошибка при вызове метода контекста (ПолучитьМакет): у документа «Заказ» нет макета «ПФ_MXL_Заказ2» – " +
		"«Неверное значение параметра (номер параметра '1')»"; errs[0].text != m {
		t.Errorf("%q\nнужно %q", errs[0].text, m)
	}
	if m := "Исключение «Макет \"Документ.Заказ.ПФ_MXL_Акт\" не существует. Операция прервана.» " +
		"(УправлениеПечатью.МакетПечатнойФормы): у документа «Заказ» нет макета «ПФ_MXL_Акт»"; errs[3].text != m {
		t.Errorf("%q\nнужно %q", errs[3].text, m)
	}
	// модуль не объекта: свой макет не судим
	if errs := moduleTemplateErrs("М = ПолучитьМакет(\"Нет\");", c, [2]string{}); len(errs) != 0 {
		t.Errorf("общий модуль: %v", errs)
	}
}

// TestExtTemplateScan – кеши корпусов ENGINE_TEMPLATE_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): все модули (с расширениями) – «НАЙДЕНО путь:строка: ошибка» moduleTemplateErrs.
func TestExtTemplateScan(t *testing.T) {
	roots := os.Getenv("ENGINE_TEMPLATE_SCAN")
	if roots == "" {
		t.Skip("ENGINE_TEMPLATE_SCAN не задан")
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
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			rel, _ := filepath.Rel(files, p)
			rel = filepath.ToSlash(rel)
			in := strings.TrimPrefix(rel, "cf/")
			if x, ok := strings.CutPrefix(rel, "cfe/"); ok {
				_, in, _ = strings.Cut(x, "/")
			}
			var own [2]string
			if m, ok := draftModuleOf(in); ok {
				own = m.tplOwner()
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			mods++
			for _, e := range moduleTemplateErrs(strings.TrimPrefix(string(b), "\ufeff"), c, own) {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}
