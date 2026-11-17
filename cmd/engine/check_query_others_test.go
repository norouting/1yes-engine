// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Модули вне правки, которые ломает правка метаданных (check_query_others.go).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

// Правка переименовала реквизит справочника в «УдалитьЗависимыйОбъект» и удалила значение перечисления: модуль вне
// правки, который читает их в запросе, литералом ПредопределенноеЗначение и через менеджер, – «Поле (Значение) не
// найдено ... (модуль вне правки)»; ошибка, которая была и до правки, модуль, который читает только то, что осталось,
// модуль, где имя объекта – начало другого имени («Перечисления.СтатусыДругие»), и правка без удалённых имён – не
// судим.
func TestDraftQueriesOthers(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	head := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	obj := func(kind, name, kids string) string {
		return head + `<` + kind + ` uuid="1"><Properties><Name>` + name + `</Name></Properties><ChildObjects>` + kids +
			`</ChildObjects></` + kind + `></MetaDataObject>`
	}
	val := func(name string) string {
		return `<EnumValue uuid="2"><Properties><Name>` + name + `</Name></Properties></EnumValue>`
	}
	attr := func(name string) string {
		return `<Attribute uuid="3"><Properties><Name>` + name + `</Name><Type><v8:Type>xs:string</v8:Type></Type>` +
			`</Properties></Attribute>`
	}
	const (
		catPath  = "src/cf/Catalogs/Объекты.xml"
		enumPath = "src/cf/Enums/Статусы.xml"
	)
	oldCat, newCat := obj("Catalog", "Объекты", attr("ЗависимыйОбъект")+attr("Вид")),
		obj("Catalog", "Объекты", attr("УдалитьЗависимыйОбъект")+attr("Вид"))
	oldEnum, newEnum := obj("Enum", "Статусы", val("Новый")+val("Удален")), obj("Enum", "Статусы", val("Новый"))
	mods := map[string]string{
		"Чужой": "Процедура П() Экспорт\n\tЗ = Новый Запрос(\"ВЫБРАТЬ О.ЗависимыйОбъект, О.Нет ИЗ Справочник.Объекты КАК О\");\n" +
			"\tА = Перечисления.Статусы.Удален; Б = ПредопределенноеЗначение(\"Перечисление.Статусы.Удален\");\n" +
			"\tВ = Перечисления.Статусы.НеБыло;\nКонецПроцедуры\n",
		"Похожий": "Процедура П() Экспорт\n\tА = Перечисления.СтатусыДругие.Удален;\nКонецПроцедуры\n",
		"Целый": "Процедура П() Экспорт\n\tЗ = Новый Запрос(\"ВЫБРАТЬ О.Вид ИЗ Справочник.Объекты КАК О\");\n" +
			"\tА = Перечисления.Статусы.Новый;\nКонецПроцедуры\n",
	}
	open := func(cat, enum string) *source.Repo {
		dir := t.TempDir()
		conf := "<Configuration><ChildObjects>\n\t<CommonModule>Чужой</CommonModule>\n\t<CommonModule>Целый</CommonModule>\n" +
			"\t<CommonModule>Похожий</CommonModule>\n" +
			"\t<Catalog>Объекты</Catalog>\n\t<Enum>Статусы</Enum>\n</ChildObjects></Configuration>"
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json":                  `{"common": {}, "global": {}, "objects": {"Catalog.объекты": "Объекты", "Enum.статусы": "Статусы"}}`,
			"files/src/cf/Configuration.xml": conf, "files/" + catPath: cat, "files/" + enumPath: enum}
		for name, text := range mods {
			files["files/src/cf/CommonModules/"+name+"/Ext/Module.bsl"] = text
		}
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
	got, err := draftQueries(open(oldCat, oldEnum), open(newCat, newEnum),
		map[string]string{catPath: newCat, enumPath: newEnum})
	if err != nil {
		t.Fatal(err)
	}
	const mod = "src/cf/CommonModules/Чужой/Ext/Module.bsl"
	want := []string{mod + ":2: Поле не найдено «О.ЗависимыйОбъект» (Catalog.Объекты) (модуль вне правки)",
		mod + ":3: Значение не найдено «Перечисление.Статусы.Удален» (ПредопределенноеЗначение) (модуль вне правки)",
		mod + ":3: Значение не найдено «Перечисления.Статусы.Удален» (модуль вне правки)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("модули вне правки:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// ветка клиента: метаданные правки не применены (после – те же), убранное – из диффа её .mdo; модуль правки, который
	// читает убранный реквизит, – без пометки
	const own = "src/cf/CommonModules/Целый/Ext/Module.bsl"
	draft := mods["Целый"] + "Процедура Н() Экспорт\n\tЗ = Новый Запрос(\"ВЫБРАТЬ О.ЗависимыйОбъект ИЗ Справочник.Объекты КАК О\");\n" +
		"КонецПроцедуры\n"
	got, err = draftQueriesGone(open(oldCat, oldEnum), open(oldCat, oldEnum), map[string]string{own: draft},
		map[string][]string{"Catalog.Объекты": {"ЗависимыйОбъект"}, "Enum.Статусы": {"Удален"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want = append([]string{own + ":6: Поле не найдено «О.ЗависимыйОбъект» (Catalog.Объекты)"}, want...)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ветка клиента:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// notStale снимает пункты об объекте, чьи метаданные меняет ветка, кроме пунктов о модулях вне правки; notStaleGone
	// оставляет и пункт модуля правки об убранном имени
	if kept := notStale(got, []string{"Catalog.Объекты"}); len(kept) != 3 || strings.Contains(kept[0], own) {
		t.Errorf("notStale: %q", kept)
	}
	gone := map[string][]string{"Catalog.Объекты": {"ЗависимыйОбъект"}}
	if kept := notStaleGone(append(got, own+":1: Поле не найдено «О.Новый» (Catalog.Объекты)"),
		[]string{"Catalog.Объекты"}, gone); strings.Join(kept, "\n") != strings.Join(got, "\n") {
		t.Errorf("notStaleGone: %q", kept)
	}
	// убранные имена – и из .mdo EDT (<name>), сам объект – не в счёт
	if g := xmlGone("<mdclass:Catalog><name>Объекты</name><attributes><name>А</name></attributes><attributes><name>Б"+
		"</name></attributes>", "<mdclass:Catalog><name>Объекты</name><attributes><name>УдалитьА</name></attributes>"+
		"<attributes><name>Б</name></attributes>", "Объекты"); strings.Join(g, ";") != "А" {
		t.Errorf("xmlGone: %q", g)
	}
	// правка без удалённых имён (реквизит добавлен) – модули вне правки не ищем
	added := obj("Catalog", "Объекты", attr("ЗависимыйОбъект")+attr("Вид")+attr("Новый"))
	got, err = draftQueries(open(oldCat, oldEnum), open(added, oldEnum), map[string]string{catPath: added})
	if err != nil || len(got) != 0 {
		t.Errorf("правка без удалённых имён: %v %v", got, err)
	}
}

// localSearch – поиск по коду Repo r (templatize code-search) – по .bsl в dir/files/src, построчно, как у сервиса.
func localSearch(r *source.Repo, dir string) {
	r.Call = func(method, url string, body any, _ time.Duration, _ int) (int, []byte, error) {
		o, _ := body.(canon.Obj)
		q, _ := o.Get("query")
		if url != source.Templatize+"/code-search" {
			return 404, []byte(`{}`), nil
		}
		var ms []any
		root := filepath.Join(dir, "files", "src")
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			b, _ := os.ReadFile(p)
			if !strings.Contains(string(b), q.(string)) {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			for _, line := range strings.Split(string(b), "\n") {
				if strings.Contains(line, q.(string)) {
					ms = append(ms, canon.O("file_path", filepath.ToSlash(rel), "text", strings.TrimSpace(line)))
				}
			}
			return nil
		})
		return 200, canon.PyDumps(canon.O("matches", ms, "total", int64(len(ms)), "commit_sha", r.Sha,
			"coverage", "full"), false), nil
	}
}

// TestExtOthersScan – ENGINE_OTHERS_SCAN=<кеш корпуса> и ENGINE_OTHERS_RENAME=<XML объекта от корня выгрузки>:<имя
// до>:<имя после> (только на сервере): правка корпуса, которая переименовала имя в XML объекта, – что draftOthers
// найдёт в модулях вне правки, строкой «НАЙДЕНО ...».
func TestExtOthersScan(t *testing.T) {
	dir, spec := os.Getenv("ENGINE_OTHERS_SCAN"), os.Getenv("ENGINE_OTHERS_RENAME")
	if dir == "" || spec == "" {
		t.Skip("ENGINE_OTHERS_SCAN или ENGINE_OTHERS_RENAME не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	parts := strings.Split(spec, ":")
	if len(parts) != 3 {
		t.Fatal("ENGINE_OTHERS_RENAME: путь:до:после")
	}
	repo := source.Open("scan", filepath.Base(dir), "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	localSearch(repo, dir)
	if _, err := repo.Catalog(); err != nil {
		t.Fatal(err)
	}
	text, ok, err := repo.Read(parts[0], repo.Root)
	if err != nil || !ok {
		t.Fatal(parts[0], ok, err)
	}
	p := repo.Root + "/" + parts[0]
	was := strings.ReplaceAll(text, ">"+parts[2]+"<", ">"+parts[1]+"<")
	now := strings.ReplaceAll(text, ">"+parts[1]+"<", ">"+parts[2]+"<")
	before := flows.Overlay(repo, map[string][]byte{p: []byte(was)})
	after := flows.Overlay(repo, map[string][]byte{p: []byte(now)})
	got, err := draftQueries(before, after, map[string]string{p: now})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range got {
		fmt.Printf("НАЙДЕНО %s\n", x)
	}
	fmt.Printf("ВСЕГО %d\n", len(got))
}
