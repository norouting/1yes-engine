// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check, base.Ext) Разделы о модулях влитой правки (check_merged.go).
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// Влитая правка: процедура вне сценария зовёт имя, которого нет, и читает поле, которого нет у справочника, – оба
// раздела; таблица объекта, чьи метаданные меняет ветка (stale), – не судим; ошибка, которая была до правки, – не
// новая. Правка уже в коде графа (revert: тексты правки – «до») – то же.
func TestMergedSections(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute></ChildObjects></Catalog></MetaDataObject>`
	open := func(module string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"м": "М"}, "global": {}, "objects": {"Catalog.т": "Т"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
				"\t<CommonModule>М</CommonModule>\n</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Т.xml": obj, "files/" + mod: module,
			"files/src/cf/CommonModules/М.xml": "<MetaDataObject><CommonModule><Properties><Server>true</Server>" +
				"</Properties></CommonModule></MetaDataObject>"}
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
		return r
	}
	q := func(name, body string) string {
		return "Процедура " + name + "() Экспорт\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ\n\t|" + body +
			"\");\n\tЗапрос.Выполнить();\nКонецПроцедуры\n\n"
	}
	old := q("Было", "\tТ.Было\n\t|ИЗ\n\t|\tСправочник.Т КАК Т")
	now := old + q("Стало", "\tТ.Цена, Т.Вкус\n\t|ИЗ\n\t|\tСправочник.Т КАК Т") +
		q("Новое", "\tН.Код\n\t|ИЗ\n\t|\tСправочник.Новый КАК Н") +
		"Процедура Вне() Экспорт\n\tНетТакой();\nКонецПроцедуры\n"
	stale := []string{"Catalog.Новый"}
	for _, revert := range []bool{false, true} {
		before, after, drafts := open(old), open(now), map[string]string{mod: now}
		if revert {
			drafts = map[string]string{mod: old}
		}
		got, err := mergedSections("# Проверка\n\n## Что правка меняет\n", before, after, drafts, revert, stale)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{"## Что 1С не скомпилирует – 1\n", mod + ":26 Вне: ", "НетТакой",
			"## Что 1С не выполнит в запросах и коде – 1\n", mod + ":10: Поле не найдено «Т.Вкус» (Catalog.Т)",
			"В модулях правки"} {
			if !strings.Contains(got, w) {
				t.Errorf("revert=%v: нет %q\n%s", revert, w, got)
			}
		}
		for _, w := range []string{"Новый", "Было", "черновик", "Работы вручную"} {
			if strings.Contains(got, w) {
				t.Errorf("revert=%v: лишнее %q\n%s", revert, w, got)
			}
		}
		if strings.Index(got, "не скомпилирует") > strings.Index(got, "Что правка меняет") {
			t.Errorf("revert=%v: разделы – перед первым разделом отчёта\n%s", revert, got)
		}
	}
}
