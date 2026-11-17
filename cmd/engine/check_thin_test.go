// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Клиентский код черновика, которого нет в тонком клиенте: новое в форме, общем модуле и форме расширения – в разделе;
// то, что было до правки, серверное и чтение реквизита формы с именем глобального – нет.
func TestDraftThin(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_extensions_ordered.json", `[]`)
	write("_catalog.json", `{"common": {}, "global": {}, "objects": {}}`)
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl"
	const old = "&НаКлиенте\nПроцедура Старая()\n\tНачатьТранзакцию();\nКонецПроцедуры\n"
	write("files/"+form, "\ufeff"+old)
	write("files/src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml",
		`<Form><Attributes><Attribute name="Документы"/></Attributes></Form>`)
	const cmod = "src/cf/CommonModules/М/Ext/Module.bsl"
	write("files/src/cf/CommonModules/М.xml", "<Properties><ClientManagedApplication>true</ClientManagedApplication>"+
		"<Server>false</Server></Properties>")
	write("files/"+cmod, "Процедура П() Экспорт\nКонецПроцедуры\n")
	const ext = "src/cfe/Р/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl"
	write("files/"+ext+".404", "") // модуля расширения до правки не было
	write("files/src/cfe/Р/Catalogs/Т/Forms/Ф/Ext/Form.xml.404", "")
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	got, err := draftThin(repo, map[string]string{
		form: old + "\n&НаКлиенте\nПроцедура Новая()\n\tЗ = Новый Запрос;\n\tА = Справочники;\n\tБ = Документы;\n" +
			"КонецПроцедуры\n\n&НаСервере\n" +
			"Процедура Серверная()\n\tПоказатьПредупреждение(, \"x\");\nКонецПроцедуры\n",
		cmod: "Процедура П() Экспорт\n\tА = ТекущаяДатаСеанса();\nКонецПроцедуры\n",
		ext:  "&НаКлиенте\nПроцедура Р_Новая()\n\tСтарая();\n\tА = ЗначениеВСтрокуВнутр(1);\nКонецПроцедуры\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		form + ":8 Новая: Тип не определен (Запрос)",
		form + ":9 Новая: Переменная не определена (Справочники)",
		cmod + ":2 П: Процедура или функция с указанным именем не определена (ТекущаяДатаСеанса)",
		ext + ":4 Р_Новая: Процедура или функция с указанным именем не определена (ЗначениеВСтрокуВнутр)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withThin("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Что 1С не скомпилирует в тонком клиенте – 4\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}

// Общий модуль не на своей стороне (cprobe79): серверный без вызова сервера в клиенте – раздел тонкого клиента, с вызовом
// сервера – можно, клиентский на сервере и глобальная клиентская процедура – раздел «Что 1С не скомпилирует»; флаги
// модуля из черновика – черновика.
func TestDraftCommonSides(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_extensions_ordered.json", `[]`)
	write("_catalog.json", `{"common": {"серв": "Серв", "вызов": "Вызов", "клиент": "Клиент", "глобк": "ГлобК"}, `+
		`"global": {"глобк_ф": "ГлобК"}, "objects": {}}`)
	for n, f := range map[string]string{"Серв": "<Server>true</Server>",
		"Вызов":  "<Server>true</Server><ServerCall>true</ServerCall>",
		"Клиент": "<ClientManagedApplication>true</ClientManagedApplication>",
		"ГлобК":  "<Global>true</Global><ClientManagedApplication>true</ClientManagedApplication>"} {
		write("files/src/cf/CommonModules/"+n+".xml", "<Properties>"+f+"</Properties>")
	}
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl"
	write("files/"+form, "\ufeff")
	write("files/src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml", `<Form><Attributes/></Form>`)
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	draft := "&НаКлиенте\nПроцедура К()\n\tСерв.Ф();\n\tВызов.Ф();\n\tКлиент.Ф();\nКонецПроцедуры\n\n" +
		"&НаСервере\nПроцедура С()\n\tСерв.Ф();\n\tКлиент.Ф();\n\tГлобК_Ф();\nКонецПроцедуры\n"
	got, err := draftThin(repo, map[string]string{form: draft})
	if err != nil {
		t.Fatal(err)
	}
	if want := form + ":3 К: Переменная не определена (Серв)"; strings.Join(got, "\n") != want {
		t.Fatalf("тонкий клиент:\n%s\nждали:\n%s", strings.Join(got, "\n"), want)
	}
	// черновик дал модулю Серв вызов сервера – клиенту он виден
	got, err = draftThin(repo, map[string]string{form: draft, "src/cf/CommonModules/Серв.xml": "<Properties>" +
		"<Server>true</Server><ServerCall>true</ServerCall></Properties>"})
	if err != nil || len(got) != 0 {
		t.Fatalf("Серв с вызовом сервера: %v %v", got, err)
	}
	m, ok := draftModuleOf(strings.TrimPrefix(form, "src/cf/"))
	if !ok {
		t.Fatal("не модуль формы")
	}
	write("files/"+form, "\ufeff"+draft)
	after := source.Open("test-repo", "abc", "src/cf", dir)
	after.Absent = func(string) bool { return true } // модулей приложения и расширений нет
	errs, err := m.errs(after)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, e := range errs {
		s = append(s, e.Proc+": "+e.Text)
	}
	if want := "С: Переменная не определена (Клиент)\nС: Процедура или функция с указанным именем не определена (ГлобК_Ф)"; strings.Join(s, "\n") != want {
		t.Fatalf("на сервере:\n%s\nждали:\n%s", strings.Join(s, "\n"), want)
	}
}
