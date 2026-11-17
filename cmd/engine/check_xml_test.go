// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"archive/zip"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Типы XML черновика, которых 1С не знает (проба 87): объекта нет в составе, вид и тип платформы по-русски, xs: не из
// XML Schema – в разделе; имя в другом регистре, xs:int, вид без имени, тип с пространством имён на самом элементе,
// перерасчёт и незнакомый вид латиницей – нет; ошибка, которая была в файле до правки, – тоже нет.
func TestDraftXMLTypes(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const obj = "src/cf/Catalogs/Т.xml"
	const head = `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" ` +
		`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Catalog>Валюты</Catalog>\n\t<DefinedType>ДТ</DefinedType>\n</ChildObjects></Configuration>"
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
	typ := func(s string) string { return "<v8:Type>" + s + "</v8:Type>" }
	old := head + typ("cfg:CatalogRef.БылоНет")
	before := open(map[string]string{"files/" + form: old + "</Form>", "files/" + obj: head + "</Form>"})
	drafts := map[string]string{
		form: old + typ("cfg:CatalogRef.НетТакого") + typ("cfg:CatalogRef.валюты") + typ("cfg:СправочникСсылка.Валюты") +
			typ("v8:ТаблицаЗначений") + typ("xs:строка") + typ("xs:int") + typ("cfg:DynamicList") +
			"<v8:TypeSet>cfg:CatalogRef</v8:TypeSet><v8:TypeSet>cfg:DefinedType.ДТ</v8:TypeSet>" +
			"<v8:TypeSet>cfg:DefinedType.НетДТ</v8:TypeSet>" + typ("cfg:RecalculationRecordSet.П") +
			typ("cfg:CatalogLink.Т") + typ("v8:ValueTabel") + typ("cfg:CatalogRef.НетТакого") +
			`<v8:Type xmlns:d5p1="http://v8.1c.ru/8.1/data/enterprise/current-config">d5p1:EnumRef.НетПеречисления</v8:Type>` +
			"</Form>",
		obj: head + typ("cfg:InformationRegisterRecordManager.НетРегистра") + typ("cfg:CatalogObject.Т") +
			"<ChildObjects><Form>Ф</Form></ChildObjects></Form>",
		"src/cf/Catalogs/Т/Templates/М/Ext/Template.xml": head + typ("cfg:CatalogRef.НетВМакете") + "</Form>",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{obj + ": Unknown type name (cfg:InformationRegisterRecordManager.НетРегистра)",
		form + ": Unknown type name (cfg:CatalogRef.НетТакого)", form + ": Unknown type name (cfg:СправочникСсылка.Валюты)",
		form + ": Unknown type name (v8:ТаблицаЗначений)", form + ": Unknown type name (xs:строка)",
		form + ": Unknown type name (cfg:DefinedType.НетДТ)", form + ": Unknown type name (d5p1:EnumRef.НетПеречисления)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withXML("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Что 1С не загрузит – 7\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}

// Скан XML корпуса (ENGINE_XML_SCAN=<корпус из conform/corpus.json>, на сервере): ошибки xmlTypeErrs, xmlPathErrs,
// xmlNameErrs и xmlMissingFiles во всех формах, объектах и составах конфигурации и расширений, draftUnread – и в
// модулях объектов конфигурации – у конфигурации, которую 1С загружает, их быть не должно.
func TestDraftXMLScan(t *testing.T) {
	name := os.Getenv("ENGINE_XML_SCAN")
	if name == "" {
		t.Skip("ENGINE_XML_SCAN не задан")
	}
	saved := base.Ext // как у сервиса: реквизиты адресации задачи и признаки учёта – в метаданных
	base.Ext = true
	defer func() { base.Ext = saved }()
	b, err := os.ReadFile("../../conform/corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpora map[string]struct{ Repo, Commit string }
	if err := json.Unmarshal(b, &corpora); err != nil {
		t.Fatal(err)
	}
	c := corpora[name]
	dir := filepath.Join(os.Getenv("ENGINE_HOME"), "src", c.Repo, c.Commit)
	r := source.Open(c.Repo, c.Commit, "src/cf", dir)
	r.Absent = func(string) bool { return true }
	comp, err := xmlComposition(r)
	if err != nil {
		t.Fatal(err)
	}
	names, predef, kids := xmlNamesOf(r), xmlPredefOf(r), xmlKidsOf(r)
	subs, types := xmlSubsOf(r, comp), xmlTypesOf(r)
	limit, _ := strconv.Atoi(os.Getenv("ENGINE_XML_SCAN_N"))
	if limit == 0 {
		limit = 30
	}
	files, errs, unread := 0, 0, 0
	err = filepath.WalkDir(filepath.Join(dir, "files", "src"), func(p string, d os.DirEntry, err error) error {
		mod := strings.HasSuffix(p, "Module.bsl") // модуль объекта – только раздел «не прочитает»
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".xml") && !mod {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, filepath.Join(dir, "files")+string(filepath.Separator)))
		if mod && strings.Count(rel, "/") != 5 {
			return nil
		}
		text := ""
		if strings.HasSuffix(rel, "/Ext/Form.xml") || strings.Count(rel, "/") == 3 || // события формы, uuid объекта,
			strings.HasSuffix(rel, "/Ext/Rights.xml") || strings.HasSuffix(rel, "/Ext/Template.xml") { // права, макеты
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			text = string(b)
		}
		if !mod { // XML, который не разбирается (draftXML)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if e := xmlParseErr(string(b)); e != nil {
				if errs++; errs <= limit {
					t.Logf("  %s: XML parsing error (%v)", rel, e)
				}
				return nil
			}
		}
		un, _, err := draftUnread(nil, r, map[string]string{rel: text})
		if err != nil {
			return err
		}
		for _, e := range un {
			if unread++; unread <= limit {
				t.Logf("  не прочитает: %s", e)
			}
		}
		if mod {
			return nil
		}
		rel0, base, ok := draftXMLFile(r, rel)
		if md, tpl := tplMD(rel0); tpl && md == rel0 { // макет: описание и содержимое (draftTemplates)
			es, err := tplErrs(r, nil, md, base, func(rel string) string { return rel })
			if err != nil {
				return err
			}
			for _, e := range es {
				if errs++; errs <= limit {
					t.Logf("  %s", e)
				}
			}
		}
		if rel0 == "Configuration.xml" {
			x, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			es, err := xmlMissingFiles(r, string(x), base, nil)
			if err != nil {
				return err
			}
			for _, e := range append(es, xmlValueErrs(string(x), "obj")...) {
				if errs++; errs <= limit {
					t.Logf("  %s: %s", rel, e)
				}
			}
		}
		if !ok {
			return nil
		}
		form := strings.HasSuffix(rel, "/Ext/Form.xml")
		if form {
			if loaded, err := formLoaded(r, rel0, base, comp); err != nil || !loaded {
				return err
			}
		}
		x, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		for _, e := range xmlErrsOf(rel0, string(x), comp, predef, names, kids, subs, types) {
			if errs++; errs <= limit {
				t.Logf("  %s: %s", rel, e)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range source.ExtDirs.Values() { // TypeId и ValueId объектов вида – без повторов (draftGenIDs)
		local := filepath.Join(dir, "files", "src", "cf", d)
		es, _ := os.ReadDir(local)
		seen := map[string]string{}
		for _, e := range es {
			b, err := os.ReadFile(filepath.Join(local, e.Name()))
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".xml") || err != nil {
				continue
			}
			for _, id := range genIDs(string(b)) {
				if o, dup := seen[id]; dup && o != e.Name() {
					if errs++; errs <= limit {
						t.Logf("  %s/%s: InternalInfo %s – как у %s", d, e.Name(), id, o)
					}
				}
				seen[id] = e.Name()
			}
		}
	}
	t.Logf("== %s: файлов %d, объектов в составе %d, ошибок %d, не прочитает %d", name, files, len(comp), errs, unread)
}

// Пути к данным Form.xml, которых нет (проба 87): первое звено не реквизит формы, Items.<элемента нет>, реквизит и
// колонка ТЧ объекта, которых нет, – в разделе; стандартный реквизит по-русски и в другом регистре, общий реквизит,
// НомерСтроки, RowsCount, дополнительная колонка формы, итог колонки, индекс строки, путь по id, «~», динамический
// список и путь заимствованной формы (BaseForm), форма не из форм объекта – нет; звено после примитива – в разделе.
func TestDraftXMLPaths(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection><Form>Ф</Form></ChildObjects></Catalog></MetaDataObject>`
	const head = `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems>`
	const tail = `</ChildItems><Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:CatalogObject.Т</v8:Type>` +
		`</Type><Columns><AdditionalColumns table="Объект.Товары"><Column name="ДопКолонка" id="5"/></AdditionalColumns>` +
		`</Columns></Attribute><Attribute name="Список" id="2"><Type><v8:Type>cfg:DynamicList</v8:Type></Type></Attribute>` +
		`</Attributes><BaseForm><ChildItems><InputField name="Б" id="9"><DataPath>НетВБазовой</DataPath></InputField>` +
		`</ChildItems></BaseForm></Form>`
	field := func(n, dp string) string {
		return `<InputField name="` + n + `" id="1"><DataPath>` + dp + `</DataPath></InputField>`
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<CommonAttribute>ОбщийР</CommonAttribute>\n" +
			"\t<Catalog>Т</Catalog>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = obj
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
	old := field("Было", "Объект.БылоНет")
	before := open(map[string]string{"files/" + form: head + old + tail})
	draft := head + old + field("Код", "Объект.Код") + field("Н", "Объект.description") + field("Ц", "объект.цена") +
		field("О", "Объект.ОбщийР") + field("К", "Объект.Товары.Количество") + field("НС", "Объект.Товары.LineNumber") +
		field("Г", "Объект.Цена.Глубже") + field("Д", "Список.НетПоля") + field("Т", "~Объект.Код") +
		field("И", "Items.Код.CurrentData.Х") + field("Р1", "Объект.НетРеквизита") + field("Р2", "НетРеквизитаФормы") +
		field("Р3", "Объект.Товары.НетКолонки") + field("Р4", "Items.НетЭлемента.CurrentData.Ссылка") +
		field("Р5", "Объект.НетРеквизита") + field("ДК", "Объект.Товары.ДопКолонка") + field("ИН", "Объект.Товары[0].Количество") +
		field("ИТ", "Объект.Товары.TotalКоличество") + field("Р6", "Объект.Товары.TotalНетКолонки") +
		field("РС", "Объект.Товары.RowsCount") + field("ИД", "1/0:54915f85-e9f9-4b18-a602-aa2f29b12d3a") +
		tail
	const alien = "src/cf/Catalogs/Т/Forms/НеВСоставе/Ext/Form.xml" // формы нет среди форм объекта – 1С её не грузит
	drafts := map[string]string{form: draft, alien: head + field("Ч", "НетРеквизитаФормы") + tail}
	got, err := draftXML(before, open(map[string]string{"files/" + form: draft, "files/" + alien: drafts[alien]}), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{form + ": invalid data path (Объект.Цена.Глубже)", // после примитива – проба 93, Q07
		form + ": invalid data path (Объект.НетРеквизита)", form + ": invalid data path (НетРеквизитаФормы)",
		form + ": invalid data path (Объект.Товары.НетКолонки)",
		form + ": invalid data path (Items.НетЭлемента.CurrentData.Ссылка)",
		form + ": invalid data path (Объект.Товары.TotalНетКолонки)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Путь формы через реквизит-ссылку (проба 93): реквизита нет у объекта ссылки, звено после примитива, колонка ТЧ –
// ссылка и реквизит формы – ссылка к реквизиту, которого нет, – в разделе; реквизит объекта ссылки, стандартный
// реквизит по-английски и по-русски, звено после стандартного реквизита и составного типа – нет.
func TestDraftXMLDeepPaths(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	attr := func(n, typ string) string {
		return `<Attribute uuid="2"><Properties><Name>` + n + `</Name><Type>` + typ + `</Type></Properties></Attribute>`
	}
	ref := func(cat string) string { return "<v8:Type>cfg:CatalogRef." + cat + "</v8:Type>" }
	obj := func(name, kids string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
			`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
			`<Catalog uuid="1"><Properties><Name>` + name + `</Name></Properties><ChildObjects>` + kids +
			`</ChildObjects></Catalog></MetaDataObject>`
	}
	field := func(dp string) string {
		return `<InputField name="П" id="1"><DataPath>` + dp + `</DataPath></InputField>`
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т", "Catalog.л": "Л"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Catalog>Л</Catalog>\n</ChildObjects></Configuration>"
		kids := attr("Лицо", ref("Л")) + attr("Цена", "<v8:Type>xs:decimal</v8:Type>") +
			attr("Составной", ref("Л")+"<v8:Type>xs:string</v8:Type>") + `<TabularSection uuid="3"><Properties>` +
			`<Name>Товары</Name></Properties><ChildObjects>` + attr("Лицо", ref("Л")) + `</ChildObjects>` +
			`</TabularSection><Form>Ф</Form>`
		files["files/src/cf/Catalogs/Т.xml"] = obj("Т", kids)
		files["files/src/cf/Catalogs/Л.xml"] = obj("Л", attr("ИНН", "<v8:Type>xs:string</v8:Type>"))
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
	draft := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems>` +
		field("Объект.Лицо.ИНН") + field("Объект.Лицо.НетИ") + field("Объект.Лицо.ИНН.Длина") +
		field("Объект.Лицо.Description") + field("Объект.Лицо.Код") + field("Объект.Товары.Лицо.ИНН") +
		field("Объект.Товары.Лицо.НетК") + field("ЛицоФормы.ИНН") + field("ЛицоФормы.НетФ") +
		field("Объект.Ссылка.Что") + field("Объект.Составной.Что") +
		`</ChildItems><Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:CatalogObject.Т</v8:Type>` +
		`</Type></Attribute><Attribute name="ЛицоФормы" id="2"><Type>` + ref("Л") + `</Type></Attribute>` +
		`</Attributes></Form>`
	got, err := draftXML(open(map[string]string{}), open(map[string]string{"files/" + form: draft}),
		map[string]string{form: draft})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		form + ": invalid data path (Объект.Лицо.НетИ)",
		form + ": invalid data path (Объект.Лицо.ИНН.Длина)",
		form + ": invalid data path (Объект.Товары.Лицо.НетК)",
		form + ": invalid data path (ЛицоФормы.НетФ)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Динамический список (проба 90): основной таблицы нет в составе, путь к полю, которого нет у основной таблицы списка
// без своего запроса, путь к полю таблицы вне своего запроса и путь списка, в запросе которого (в колонке или ГДЕ) поле,
// которого нет у таблицы, – в разделе; свойство списка с таким запросом, Представление, звено глубже и поле латиницей
// в запросе – нет; реквизит, стандартный реквизит
// по-английски, табличная часть основной таблицы, псевдоним, поле без псевдонима (слитно и последним звеном), Code к
// полю Код, имя с латиницей (ЗаданиеNumber), Ссылка, поле настроек списка (Field), путь с «~», свойство списка (Отбор,
// SettingsComposer), запрос с ИТОГИ,
// основная таблица регистра (и со своим запросом – измерения в полях вне запроса) и список без настроек – нет.
func TestDraftXMLLists(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection><Form>Ф</Form></ChildObjects></Catalog></MetaDataObject>`
	list := func(n, manual, main, query string) string {
		return `<Attribute name="` + n + `" id="1"><Type><v8:Type>cfg:DynamicList</v8:Type></Type>` +
			`<Settings xsi:type="DynamicList"><ManualQuery>` + manual + `</ManualQuery><QueryText>` + query +
			`</QueryText><Field xsi:type="dcssch:DataSetFieldField"><dcssch:dataPath>ДопПоле.Глубже</dcssch:dataPath>` +
			`</Field><MainTable>` + main + `</MainTable></Settings></Attribute>`
	}
	field := func(dp string) string {
		return `<InputField name="П" id="1"><DataPath>` + dp + `</DataPath></InputField>`
	}
	paths := []string{"Список1.Цена", "Список1.Description", "Список1.Товары", "Список1.НетПоля", "Список2.Code",
		"Список2.Стоимость", "Список2.ТоварыКоличество", "Список2.Количество", "Список2.Ссылка", "Список2.Цена",
		"Список2.Наименование", "Список2.ДопПоле", "~Список2.Потерянное", "Список2.Отбор", "Список1.SettingsComposer.Settings",
		"Список3.Что", "Список4.Любое", "Список5.Любое", "Список6.Любое",
		"Список7.Измерение", "Список2.ЦенаNumber",
		"Список8.Ссылка", "Список8.Отбор", "Список9.Цена", "Список10.Ссылка", "Список8.Код"}
	draft := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:dcssch="http://v8.1c.ru/8.1/data-composition-system/schema" ` +
		`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems>`
	for _, p := range paths {
		draft += field(p)
	}
	draft += `</ChildItems><Attributes>` + list("Список1", "false", "Catalog.Т", "") +
		list("Список2", "true", "Catalog.Т", "ВЫБРАТЬ Т.Ссылка, Т.Код, Т.Цена КАК Стоимость, Т.Товары.Количество "+
			"ИЗ Справочник.Т КАК Т") + list("Список3", "false", "Catalog.НетТакого", "") +
		list("Список4", "true", "Catalog.Т", "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ИТОГИ ПО Т.Ссылка") +
		list("Список5", "false", "InformationRegister.Р", "") +
		list("Список7", "true", "InformationRegister.Р", "ВЫБРАТЬ Т.Период ИЗ РегистрСведений.Р КАК Т") +
		list("Список8", "true", "Catalog.Т", "ВЫБРАТЬ Т.Ссылка, Т.НетПоля ИЗ Справочник.Т КАК Т") +
		list("Список9", "true", "Catalog.Т", "ВЫБРАТЬ Т.Ссылка, Т.Представление, Т.Цена, Т.Ссылка.НетГлубже, "+
			"Т.Code ИЗ Справочник.Т КАК Т ГДЕ Т.Цена > 0") +
		list("Список10", "true", "Catalog.Т", "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ГДЕ Т.НетВГде = 1") +
		`<Attribute name="Список6" id="6"><Type><v8:Type>cfg:DynamicList</v8:Type></Type></Attribute></Attributes></Form>`
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<InformationRegister>Р</InformationRegister>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = obj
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
	drafts := map[string]string{form: draft}
	got, err := draftXML(open(map[string]string{}), open(map[string]string{"files/" + form: draft}), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{form + ": invalid main table specified for the dynamic list (Catalog.НетТакого)",
		form + ": invalid data path (Список1.НетПоля)", form + ": invalid data path (Список2.Цена)",
		form + ": invalid data path (Список2.Наименование)",
		form + ": invalid data path (Список8.Ссылка, Список8.Код): в запросе списка поля Т.НетПоля нет у Catalog.Т – 1С не загрузит ни " +
			"один путь списка",
		form + ": invalid data path (Список10.Ссылка): в запросе списка поля Т.НетВГде нет у Catalog.Т – 1С не загрузит " +
			"ни один путь списка"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Имена реквизитов XML объекта (пробы 87–89): стандартный реквизит вида по-русски и по-английски, колонка ТЧ НомерСтроки
// и Ref, ВидДвижения у регистра накопления, повтор без учёта регистра у реквизитов, измерений и колонок, реквизит с
// именем табличной части, имя с цифры и с пробелом – в разделе; имя с «-» (NCName), колонка с именем реквизита объекта,
// колонка Ссылка у ТЧ обработки, ВерсияДанных и повтор, который был до правки, – нет.
func TestDraftXMLNames(t *testing.T) {
	const obj = "src/cf/Documents/Д.xml"
	const reg = "src/cf/AccumulationRegisters/Р.xml"
	attr := func(tag, n string) string {
		return "<" + tag + " uuid=\"1\"><Properties><Name>" + n + "</Name></Properties></" + tag + ">"
	}
	ts := func(n string, cols ...string) string {
		return `<TabularSection uuid="2"><Properties><Name>` + n + `</Name></Properties><ChildObjects>` +
			strings.Join(cols, "") + `</ChildObjects></TabularSection>`
	}
	md := func(kind string, kids ...string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><` + kind + ` uuid="0"><Properties><Name>Д</Name>` +
			`</Properties><ChildObjects>` + strings.Join(kids, "") + `</ChildObjects></` + kind + `></MetaDataObject>`
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Document>Д</Document>\n" +
			"\t<AccumulationRegister>Р</AccumulationRegister>\n\t<DataProcessor>О</DataProcessor>\n</ChildObjects></Configuration>"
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
	old := attr("Attribute", "Было") + attr("Attribute", "было")
	before := open(map[string]string{"files/" + obj: md("Document", old)})
	drafts := map[string]string{
		obj: md("Document", old, attr("Attribute", "Номер"), attr("Attribute", "Posted"), attr("Attribute", "ВерсияДанных"),
			attr("Attribute", "Цена"), attr("Attribute", "ЦЕНА"), attr("Attribute", "1Сумма"), attr("Attribute", "Товары"),
			attr("Attribute", "Сумма-Итог"), attr("Attribute", "Сумма Итог"),
			ts("Товары", attr("Attribute", "НомерСтроки"), attr("Attribute", "Ref"), attr("Attribute", "Цена"),
				attr("Attribute", "Кол"), attr("Attribute", "кол"))),
		reg: md("AccumulationRegister", attr("Dimension", "Склад"), attr("Resource", "ВидДвижения"),
			attr("Attribute", "склад")),
		"src/cf/DataProcessors/О.xml": md("DataProcessor", ts("Строки", attr("Attribute", "Ссылка"))),
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{reg + ": Invalid attribute name (ВидДвижения)", reg + ": Duplicate metadata object name (склад)",
		obj + ": Invalid attribute name (Номер)", obj + ": Invalid attribute name (Posted)",
		obj + ": Duplicate metadata object name (ЦЕНА)", obj + ": does not match simple type NCName (1Сумма)",
		obj + ": does not match simple type NCName (Сумма Итог)",
		obj + ": The same name for attribute and tabular section is specified (Товары)",
		obj + ": Invalid attribute name (Товары.НомерСтроки)", obj + ": Invalid attribute name (Товары.Ref)",
		obj + ": Duplicate metadata object name (Товары.кол)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Состав Configuration.xml (проба 87, M06): новый объект без файла – в разделе; файл в правке или в снимке, вид без
// известной папки (WSReference), объект, который был в составе до правки без файла, – нет.
func TestDraftXMLComposition(t *testing.T) {
	const conf = "src/cf/Configuration.xml"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {}}`
		files["files/src/cf/Documents/Есть.xml"] = "<MetaDataObject/>"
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
	comp := func(kids ...string) string {
		return "<MetaDataObject><Configuration><Properties><Name>К</Name></Properties><ChildObjects>\n\t" +
			strings.Join(kids, "\n\t") + "\n</ChildObjects></Configuration></MetaDataObject>"
	}
	old := []string{"<Catalog>Старый</Catalog>", "<Document>Есть</Document>"}
	before := open(map[string]string{"files/" + conf: comp(old...)})
	drafts := map[string]string{
		conf: comp(append(old, "<Catalog>Новый</Catalog>", "<Catalog>ВПравке</Catalog>", "<WSReference>Ссылка</WSReference>",
			"<Subsystem>НоваяПодсистема</Subsystem>")...),
		"src/cf/Catalogs/ВПравке.xml": "<MetaDataObject/>",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{conf + ": Object file not found (Catalogs/Новый.xml)",
		conf + ": Object file not found (Subsystems/НоваяПодсистема.xml)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Ссылки XML на метаданные, которых нет (проба 90): объект в составе подсистемы (и подчинённой) и в движениях
// документа, общий модуль обработчика подписки и метода задания, значение перечисления и предопределённый элемент в
// значении заполнения и в форме, событие подписки по-русски – в разделе; процедура, которой нет, в модуле, который
// есть, вложенный предопределённый (ChildItems), пустая ссылка, объект без Predefined.xml и ошибка, которая была до
// правки, – нет.
func TestDraftXMLRefs(t *testing.T) {
	const conf = "src/cf/Configuration.xml"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {}}`
		files["files/"+conf] = "<MetaDataObject><Configuration><ChildObjects>\n\t<Catalog>Валюты</Catalog>\n" +
			"\t<Catalog>Страны</Catalog>\n\t<Enum>Вид</Enum>\n\t<CommonModule>Есть</CommonModule>\n" +
			"\t<Document>Док</Document>\n\t<AccumulationRegister>Остатки</AccumulationRegister>\n" +
			"\t<Subsystem>Прочее</Subsystem>\n\t<EventSubscription>Подп</EventSubscription>\n" +
			"\t<ScheduledJob>Задание</ScheduledJob>\n</ChildObjects></Configuration></MetaDataObject>"
		files["files/src/cf/Enums/Вид.xml"] = "<MetaDataObject><Enum><ChildObjects>\n" +
			"<EnumValue uuid=\"1\">\n<Properties>\n<Name>Физ</Name>\n</Properties>\n</EnumValue>\n" +
			"<EnumValue uuid=\"2\"><Properties><Name>Юр</Name></Properties></EnumValue>\n</ChildObjects></Enum></MetaDataObject>"
		files["files/src/cf/Catalogs/Валюты/Ext/Predefined.xml"] = "<PredefinedData><Item id=\"1\"><Name>Группа</Name>" +
			"<ChildItems>\n\t<Item id=\"2\">\n\t\t<Name>Рубль</Name>\n\t</Item>\n</ChildItems></Item></PredefinedData>"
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
	const ns = ` xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	ref := func(kind, v string) string { return `<xr:Item xsi:type="xr:` + kind + `">` + v + "</xr:Item>\n" }
	fill := func(v string) string { return `<FillValue xsi:type="xr:DesignTimeRef">` + v + "</FillValue>\n" }
	old := "<MetaDataObject><Document uuid=\"1\"><Properties><RegisterRecords>\n" +
		ref("MDObjectRef", "AccumulationRegister.Остатки") + ref("MDObjectRef", "AccumulationRegister.Было") +
		"</RegisterRecords></Properties></Document></MetaDataObject>"
	before := open(map[string]string{"files/src/cf/Documents/Док.xml": old})
	drafts := map[string]string{
		"src/cf/Documents/Док.xml": strings.Replace(old, "<RegisterRecords>\n",
			"<RegisterRecords>\n"+ref("MDObjectRef", "AccumulationRegister.Нет")+ref("MDObjectRef", "accumulationregister.x"), 1),
		"src/cf/Subsystems/Прочее.xml": "<MetaDataObject" + ns + "><Subsystem uuid=\"1\"><Properties><Content>\n" +
			ref("MDObjectRef", "Catalog.Валюты") + ref("MDObjectRef", "Catalog.валюты") + ref("MDObjectRef", "Catalog.НетS") +
			"</Content></Properties></Subsystem></MetaDataObject>",
		"src/cf/Subsystems/Прочее/Subsystems/Под.xml": "<MetaDataObject" + ns +
			"><Subsystem uuid=\"1\"><Properties><Content>\n" + ref("MDObjectRef", "Document.НетП") +
			"</Content></Properties></Subsystem></MetaDataObject>",
		"src/cf/EventSubscriptions/Подп.xml": "<MetaDataObject" + ns + "><EventSubscription uuid=\"1\"><Properties>" +
			"<Event>ПриЗаписи</Event><Handler>CommonModule.НетМ.Проц</Handler></Properties></EventSubscription></MetaDataObject>",
		"src/cf/EventSubscriptions/Подп2.xml": "<MetaDataObject" + ns + "><EventSubscription uuid=\"1\"><Properties>" +
			"<Event>OnWrite</Event><Handler>CommonModule.Есть.НетПроцедуры</Handler></Properties></EventSubscription></MetaDataObject>",
		"src/cf/ScheduledJobs/Задание.xml": "<MetaDataObject" + ns + "><ScheduledJob uuid=\"1\"><Properties>" +
			"<MethodName>CommonModule.НетЗ.Проц</MethodName></Properties></ScheduledJob></MetaDataObject>",
		"src/cf/Catalogs/Страны.xml": "<MetaDataObject" + ns + "><Catalog uuid=\"1\"><ChildObjects>" +
			fill("Enum.Вид.EnumValue.Физ") + fill("Enum.Вид.EnumValue.юр") + fill("Enum.Вид.EnumValue.НетЗ") +
			fill("Enum.Вид.EmptyRef") + fill("Enum.НетП.EnumValue.А") + fill("Catalog.Валюты.Рубль") +
			fill("Catalog.Валюты.НетЭ") + fill("Catalog.Валюты.EmptyRef") + fill("Catalog.Страны.Любой") +
			"</ChildObjects></Catalog></MetaDataObject>",
		"src/cf/Catalogs/Страны/Ext/Form.xml": "<Form" + ns + "><Attributes/>" +
			`<Value xsi:type="xr:DesignTimeRef">Enum.Вид.EnumValue.НетФ</Value></Form>`,
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"src/cf/Catalogs/Страны.xml: Link to unknown predefined object (Enum.Вид.EnumValue.НетЗ)",
		"src/cf/Catalogs/Страны.xml: Unknown metadata object (Enum.НетП)",
		"src/cf/Catalogs/Страны.xml: Link to unknown predefined object (Catalog.Валюты.НетЭ)",
		"src/cf/Catalogs/Страны/Ext/Form.xml: Link to unknown predefined object (Enum.Вид.EnumValue.НетФ)",
		"src/cf/Documents/Док.xml: Unknown metadata object (AccumulationRegister.Нет)",
		"src/cf/EventSubscriptions/Подп.xml: Event name required (ПриЗаписи)",
		"src/cf/EventSubscriptions/Подп.xml: Link to unknown method (CommonModule.НетМ.Проц)",
		"src/cf/ScheduledJobs/Задание.xml: Link to unknown method (CommonModule.НетЗ.Проц)",
		"src/cf/Subsystems/Прочее.xml: Unknown metadata object (Catalog.НетS)",
		"src/cf/Subsystems/Прочее/Subsystems/Под.xml: Unknown metadata object (Document.НетП)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Ссылки XML текстом, которых нет (проба 91): форма и макет объекта, общая форма, нумератор, реквизит ввода по
// строке, колонка в связи параметров выбора, общая картинка (и в форме), стандартная по-русски, группа команды
// (группы команд нет, не стандартная), в форме – команда кнопки и командного интерфейса (формы, общая, объекта,
// объект стандартной), функциональная опция реквизита, форма выбора поля и путь картинки строки – в разделе;
// команда формы у заимствованной формы (BaseForm), то же, что есть, имя в другом регистре, стандартный реквизит
// и команда, картинка латиницей, комментарий, синоним и группа элементов формы – нет.
func TestDraftXMLLinks(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const doc = "src/cf/Documents/Д.xml"
	const based = "src/cf/Catalogs/Т/Forms/Ф2/Ext/Form.xml"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection><Form>Ф</Form><Form>Ф2</Form><Template>М</Template><Command uuid="5">` +
		`<Properties><Name>Печать</Name></Properties></Command></ChildObjects></Catalog></MetaDataObject>`
	el := func(tag, v string) string { return "<" + tag + ">" + v + "</" + tag + ">\n" }
	draftDoc := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><Document uuid="1"><Properties><Name>Д</Name>` +
		el("Comment", "Catalog.Т.Form.Старая") + "<Synonym><v8:item>" + el("v8:content", "Catalog.Т.Form.Старая") +
		"</v8:item></Synonym>" + el("DefaultObjectForm", "Catalog.Т.Form.Ф") + el("DefaultListForm", "Catalog.Т.Form.НетФ") +
		el("DefaultChoiceForm", "Catalog.НетО.Form.Ф") + el("MainDataCompositionSchema", "Catalog.т.Template.м") +
		el("AuxiliaryObjectForm", "Catalog.Т.Template.НетМ") + el("DefaultForm", "CommonForm.НетОФ") +
		el("Numerator", "DocumentNumerator.Нум") + el("Numerator", "DocumentNumerator.НетН") + "<InputByString>" +
		el("xr:Field", "Catalog.Т.Attribute.Цена") + el("xr:Field", "Catalog.Т.Attribute.НетР") +
		el("xr:Field", "Catalog.Т.StandardAttribute.Description") + "</InputByString><ChoiceParameterLinks><xr:Link>" +
		`<xr:DataPath xsi:type="xs:string">Catalog.Т.TabularSection.Товары.Attribute.Количество</xr:DataPath>` +
		`<xr:DataPath xsi:type="xs:string">Catalog.Т.TabularSection.Товары.Attribute.НетК</xr:DataPath>` +
		`<xr:DataPath xsi:type="xs:string">Catalog.Т.Attribute.цена</xr:DataPath></xr:Link></ChoiceParameterLinks>` +
		"</Properties><ChildObjects><Command uuid=\"2\"><Properties><Name>К</Name>" + el("Group", "FormCommandBarImportant") +
		el("Group", "CommandGroup.Гр") + el("Group", "CommandGroup.НетГ") + el("Group", "Важное") + "<Picture>" +
		el("xr:Ref", "CommonPicture.Карт") + el("xr:Ref", "CommonPicture.НетКарт") + el("xr:Ref", "StdPicture.Print") +
		el("xr:Ref", "StdPicture.Печать") + "</Picture></Properties></Command></ChildObjects></Document></MetaDataObject>"
	button := func(cmd string) string { return `<Button name="К" id="1">` + el("CommandName", cmd) + "</Button>" }
	draftForm := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
		"<ChildItems>" + button("Form.Command.Есть") + button("Form.Command.НетК") + button("CommonCommand.Общ") +
		button("CommonCommand.НетОК") + button("Catalog.Т.Command.Печать") + button("Catalog.Т.Command.НетП") +
		button("Catalog.НетО.StandardCommand.Create") + button("Catalog.Т.StandardCommand.Create") +
		button("Form.StandardCommand.Close") + `<Button name="КП" id="5"><Picture>` + el("xr:Ref", "CommonPicture.НетКФ") +
		"</Picture></Button>" + `<UsualGroup name="Г" id="2">` + el("Group", "Vertical") + "</UsualGroup>" +
		`<InputField name="П" id="3">` + el("DataPath", "Объект.Цена") + el("ChoiceForm", "Catalog.Т.Form.НетВ") +
		"</InputField>" + `<Table name="Т" id="4">` + el("RowPictureDataPath", "Объект.НетКарт") + "</Table>" +
		"</ChildItems><Attributes><Attribute name=\"Объект\" id=\"1\"><Type><v8:Type>cfg:CatalogObject.Т</v8:Type>" +
		"</Type></Attribute><Attribute name=\"Р\" id=\"2\"><FunctionalOptions>" + el("Item", "FunctionalOption.Опц") +
		el("Item", "FunctionalOption.НетОпц") + "</FunctionalOptions></Attribute></Attributes><Commands>" +
		"<Command name=\"Есть\" id=\"1\"/></Commands><CommandInterface><CommandBar><Item>" +
		el("Command", "CommonCommand.Общ") + "</Item><Item>" + el("Command", "Catalog.Т.Command.НетКИ") +
		"</Item></CommandBar></CommandInterface></Form>"
	draftBased := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"><ChildItems>` + button("Form.Command.ИзБазовой") +
		"</ChildItems><BaseForm><Commands><Command name=\"ИзБазовой\" id=\"1\"/></Commands></BaseForm></Form>"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Document>Д</Document>\n\t<DocumentNumerator>Нум</DocumentNumerator>\n\t<CommandGroup>Гр</CommandGroup>\n" +
			"\t<CommonPicture>Карт</CommonPicture>\n\t<CommonCommand>Общ</CommonCommand>\n" +
			"\t<FunctionalOption>Опц</FunctionalOption>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = obj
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
	drafts := map[string]string{form: draftForm, doc: draftDoc, based: draftBased}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(open(map[string]string{}), open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		form + ": invalid data path (Объект.НетКарт)",
		form + ": Invalid name of form item command (Form.Command.НетК)",
		form + ": Invalid name of form item command (CommonCommand.НетОК)",
		form + ": Invalid name of form item command (Catalog.Т.Command.НетП)",
		form + ": Invalid name of form item command (Catalog.НетО.StandardCommand.Create)",
		form + ": Invalid picture name (CommonPicture.НетКФ)",
		form + ": Unknown metadata object (Catalog.Т.Form.НетВ)",
		form + ": Unknown metadata object (FunctionalOption.НетОпц)",
		form + ": Invalid name of form item command (Catalog.Т.Command.НетКИ)",
		doc + ": Unknown metadata object (Catalog.Т.Form.НетФ)",
		doc + ": Unknown metadata object (Catalog.НетО)",
		doc + ": Unknown metadata object (Catalog.Т.Template.НетМ)",
		doc + ": Unknown metadata object (CommonForm.НетОФ)",
		doc + ": Unknown metadata object (DocumentNumerator.НетН)",
		doc + ": Link to unknown field or field does not exist (Catalog.Т.Attribute.НетР)",
		doc + ": Wrong field path (Catalog.Т.TabularSection.Товары.Attribute.НетК)",
		doc + ": Invalid picture name (CommonPicture.НетКарт)",
		doc + ": Invalid picture name (StdPicture.Печать)",
		doc + ": Unknown command category (CommandGroup.НетГ)",
		doc + ": Unknown command category (Важное)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Предопределённые, состав плана обмена, функциональная опция, перечисление, план обмена и связь поля формы (проба
// 92): повтор имени предопределённого (и у подчинённого с именем родителя), тип, которого нет, объект состава плана
// обмена, которого нет, место хранения и состав опции (объекта, реквизита, колонки нет), повтор значения
// перечисления, стандартное имя реквизита плана обмена, путь связи параметров выбора поля формы – в разделе; повтор
// кода, значение с цифры, объект состава дважды, стандартный реквизит в составе опции, Предопределенный у плана
// обмена, параметр отбора связи – нет.
func TestDraftXMLPredefContentOptions(t *testing.T) {
	const predef = "src/cf/Catalogs/Т/Ext/Predefined.xml"
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const enum = "src/cf/Enums/Е.xml"
	const plan = "src/cf/ExchangePlans/П.xml"
	const content = "src/cf/ExchangePlans/П/Ext/Content.xml"
	const fo = "src/cf/FunctionalOptions/О.xml"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection><Form>Ф</Form></ChildObjects></Catalog></MetaDataObject>`
	el := func(tag, v string) string { return "<" + tag + ">" + v + "</" + tag + ">\n" }
	item := func(name, code, kids string) string {
		return `<Item id="` + name + code + `">` + el("Name", name) + el("Code", code) + kids + "</Item>\n"
	}
	draftPredef := `<PredefinedData xmlns="http://v8.1c.ru/8.3/xcf/predef" xmlns:v8="http://v8.1c.ru/8.1/data/core">` +
		item("RUB", "1", "") + item("USD", "1", "") + item("RUB", "3", "") +
		item("Группа", "4", "<Type><v8:Type xmlns:d4p1=\"http://v8.1c.ru/8.1/data/enterprise/current-config\">"+
			"d4p1:CatalogRef.НетТ</v8:Type></Type><ChildItems>"+item("Группа", "5", "")+"</ChildItems>") +
		"</PredefinedData>"
	draftForm := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
		`<ChildItems><InputField name="П" id="1">` + el("DataPath", "Объект.Цена") + "<ChoiceParameterLinks><xr:Link>" +
		el("xr:Name", "Отбор.НетО") + el("xr:DataPath", "Объект.НетР") + "</xr:Link></ChoiceParameterLinks>" +
		"</InputField></ChildItems><Attributes><Attribute name=\"Объект\" id=\"1\"><Type>" +
		"<v8:Type>cfg:CatalogObject.Т</v8:Type></Type></Attribute></Attributes></Form>"
	value := func(n string) string {
		return `<EnumValue uuid="1"><Properties>` + el("Name", n) + "</Properties></EnumValue>"
	}
	draftEnum := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Enum uuid="1"><Properties><Name>Е</Name>` +
		"</Properties><ChildObjects>" + value("Знач") + value("знач") + value("1Знач") +
		"</ChildObjects></Enum></MetaDataObject>"
	attr := func(n string) string {
		return `<Attribute uuid="1"><Properties>` + el("Name", n) + "</Properties></Attribute>"
	}
	draftPlan := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><ExchangePlan uuid="1"><Properties><Name>П` +
		"</Name></Properties><ChildObjects>" + attr("Код") + attr("Предопределенный") +
		"</ChildObjects></ExchangePlan></MetaDataObject>"
	contentItem := func(ref string) string { return "<Item>" + el("Metadata", ref) + "</Item>" }
	draftContent := `<ExchangePlanContent xmlns="http://v8.1c.ru/8.3/xcf/extrnprops">` + contentItem("Catalog.Т") +
		contentItem("Document.НетД") + contentItem("Catalog.Т") + "</ExchangePlanContent>"
	draftFO := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:xr="http://v8.1c.ru/8.3/xcf/readable">` +
		`<FunctionalOption uuid="1"><Properties><Name>О</Name>` + el("Location", "Constant.Конст") +
		el("Location", "Constant.НетК") + "<Content>" + el("xr:Object", "Catalog.Т.Attribute.Цена") +
		el("xr:Object", "Catalog.Т.Attribute.НетР") + el("xr:Object", "Catalog.НетО.Attribute.Код") +
		el("xr:Object", "Catalog.Т.TabularSection.Товары.Attribute.НетК") +
		el("xr:Object", "Catalog.Т.TabularSection.Товары.Attribute.Количество") +
		el("xr:Object", "Catalog.Т.StandardAttribute.Code") + el("xr:Object", "Catalog.Т") +
		"</Content></Properties></FunctionalOption></MetaDataObject>"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Enum>Е</Enum>\n\t<ExchangePlan>П</ExchangePlan>\n\t<FunctionalOption>О</FunctionalOption>\n" +
			"\t<Constant>Конст</Constant>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = obj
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
	drafts := map[string]string{predef: draftPredef, form: draftForm, enum: draftEnum, plan: draftPlan,
		content: draftContent, fo: draftFO}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(open(map[string]string{}), open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		predef + ": Unknown type name (d4p1:CatalogRef.НетТ)",
		predef + ": Predefined item name is not unique (RUB)",
		predef + ": Predefined item name is not unique (Группа)",
		form + ": Wrong field path (Объект.НетР)",
		enum + ": Duplicate metadata object name (знач)",
		plan + ": Invalid attribute name (Код)",
		content + ": XDTO exception, Metadata (Document.НетД)",
		fo + ": Unknown metadata object (Constant.НетК)",
		fo + ": Unknown metadata object (Catalog.Т.Attribute.НетР)",
		fo + ": Unknown metadata object (Catalog.НетО.Attribute.Код)",
		fo + ": Unknown metadata object (Catalog.Т.TabularSection.Товары.Attribute.НетК)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Неизменённая форма объекта, которую сломала правка его XML (проба 92 a3): реквизит переименован, колонка и команда
// удалены – пункты по форме вне черновика; объект с новым реквизитом и форма, которая есть в черновике, – нет.
func TestDraftXMLObjForms(t *testing.T) {
	const cat, cat2 = "src/cf/Catalogs/Т.xml", "src/cf/Catalogs/Т2.xml"
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	obj := func(name, attrs, col, cmd string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>` + name + `</Name>` +
			`</Properties><ChildObjects>` + attrs + `<TabularSection uuid="3"><Properties><Name>Товары</Name>` +
			`</Properties><ChildObjects>` + col + `</ChildObjects></TabularSection><Form>Ф</Form>` + cmd +
			`</ChildObjects></Catalog></MetaDataObject>`
	}
	attr := func(n string) string {
		return `<Attribute uuid="2"><Properties><Name>` + n + `</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
			`</Properties></Attribute>`
	}
	const cmd = `<Command uuid="5"><Properties><Name>Печать</Name></Properties></Command>`
	formOf := func(cat string) string {
		return `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems>` +
			`<InputField name="П" id="1"><DataPath>Объект.Цена</DataPath></InputField>` +
			`<InputField name="К" id="2"><DataPath>Объект.Товары.Количество</DataPath></InputField>` +
			`<Button name="Б" id="3"><CommandName>Catalog.` + cat + `.Command.Печать</CommandName></Button>` +
			`</ChildItems><Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:CatalogObject.` + cat +
			`</v8:Type></Type></Attribute></Attributes></Form>`
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т", "Catalog.т2": "Т2"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Catalog>Т2</Catalog>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"] = formOf("Т")
		files["files/src/cf/Catalogs/Т2/Forms/Ф/Ext/Form.xml"] = formOf("Т2")
		for _, c := range []string{cat, cat2} {
			if _, ok := files["files/"+c]; !ok {
				files["files/"+c] = obj(strings.TrimSuffix(c[len("src/cf/Catalogs/"):], ".xml"), attr("Цена"),
					attr("Количество"), cmd)
			}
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
		return r
	}
	run := func(drafts map[string]string) []string {
		files := map[string]string{}
		for p, x := range drafts {
			files["files/"+p] = x
		}
		got, err := draftXML(open(map[string]string{}), open(files), drafts)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := run(map[string]string{cat: obj("Т", attr("Стоимость"), "", ""),
		cat2: obj("Т2", attr("Цена")+attr("Новый"), attr("Количество"), cmd)})
	tail := " – формы нет в черновике, её сломала правка Catalogs/Т.xml"
	want := []string{
		form + ": invalid data path (Объект.Цена)" + tail,
		form + ": invalid data path (Объект.Товары.Количество)" + tail,
		form + ": Invalid name of form item command (Catalog.Т.Command.Печать)" + tail,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := run(map[string]string{cat: obj("Т", attr("Стоимость"), "", ""), form: formOf("Т")}); len(got) == 0 ||
		strings.Contains(strings.Join(got, "\n"), tail) {
		t.Fatalf("форма в черновике – пункты как у черновика, без приписки:\n%s", strings.Join(got, "\n"))
	}
}

// Командный интерфейс подсистемы и конфигурации (проба 91): команда видимости, размещения и порядка (общей, объекта,
// объекта стандартной нет), группа не стандартная и CommandGroup, которой нет, подсистема в порядке подсистем, которой
// нет (вложенная и верхняя), – в разделе; то, что есть, подсистема и группа по uuid – нет.
func TestDraftXMLCommandInterface(t *testing.T) {
	const ci = "src/cf/Subsystems/Орг/Ext/CommandInterface.xml"
	const root = "src/cf/Ext/CommandInterface.xml"
	cmd := func(sec, name, group string) string {
		return "<" + sec + `><Command name="` + name + `">` + group + "</Command></" + sec + ">\n"
	}
	grp := func(g string) string { return "<CommandGroup>" + g + "</CommandGroup>" }
	draftCI := `<CommandInterface xmlns="http://v8.1c.ru/8.3/xcf/extrnprops">` + "\n" +
		cmd("CommandsVisibility", "CommonCommand.Общ", "") + cmd("CommandsVisibility", "CommonCommand.НетОК", "") +
		cmd("CommandsPlacement", "Catalog.НетО.StandardCommand.OpenList", grp("NavigationPanelOrdinary")) +
		cmd("CommandsOrder", "Catalog.Т.Command.Печать", grp("CommandGroup.Гр")) +
		cmd("CommandsOrder", "Catalog.Т.Command.НетП", grp("НетГр")) +
		cmd("CommandsOrder", "Catalog.Т.StandardCommand.OpenList", grp("CommandGroup.НетГ")) +
		"<SubsystemsOrder><Subsystem>Subsystem.Орг.Subsystem.Под</Subsystem>" +
		"<Subsystem>Subsystem.Орг.Subsystem.НетПод</Subsystem></SubsystemsOrder>" +
		"<GroupsOrder><Group>ActionsPanelTools</Group><Group>Важное</Group>" +
		"<Group>00000000-0000-0000-0000-000000000000</Group></GroupsOrder></CommandInterface>"
	draftRoot := `<CommandInterface xmlns="http://v8.1c.ru/8.3/xcf/extrnprops"><SubsystemsOrder>` +
		"<Subsystem>bb8fc3e8-04a7-443a-bb5c-76a94160d54f</Subsystem><Subsystem>Subsystem.Орг</Subsystem>" +
		"<Subsystem>Subsystem.НетС</Subsystem></SubsystemsOrder></CommandInterface>"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<Subsystem>Орг</Subsystem>\n\t<CommandGroup>Гр</CommandGroup>\n\t<CommonCommand>Общ</CommonCommand>\n" +
			"</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = "<MetaDataObject><Catalog uuid=\"1\"><ChildObjects><Command uuid=\"2\">" +
			"<Properties><Name>Печать</Name></Properties></Command></ChildObjects></Catalog></MetaDataObject>"
		files["files/src/cf/Subsystems/Орг.xml"] = "<MetaDataObject><Subsystem uuid=\"1\"><ChildObjects>\n" +
			"\t<Subsystem>Под</Subsystem>\n</ChildObjects></Subsystem></MetaDataObject>"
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
	drafts := map[string]string{ci: draftCI, root: draftRoot}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(open(map[string]string{}), open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		root + ": XDTO exception, Subsystem (Subsystem.НетС)",
		ci + ": Unknown command (CommonCommand.НетОК)",
		ci + ": Unknown command (Catalog.НетО.StandardCommand.OpenList)",
		ci + ": Unknown command (Catalog.Т.Command.НетП)",
		ci + ": Unknown command group (НетГр)",
		ci + ": Unknown command group (CommandGroup.НетГ)",
		ci + ": XDTO exception, Subsystem (Subsystem.Орг.Subsystem.НетПод)",
		ci + ": Unknown command group (Важное)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Файлы черновика, которые 1С не прочитает (проба 87): справочник вне состава (XML и модуль – одной строкой), форма,
// которой нет в ChildObjects объекта, – в разделе, их файлы – в пропуске (другим разделам не судить); событие формы с
// русским именем – в разделе; модуль, которого у вида нет (проба 94b2: набор записей справочника, модуль объекта
// перечисления), – в разделе и в пропуске; форма из ChildObjects, справочник в составе, общая форма в составе, файл вне
// папок видов, событие по-английски, модуль менеджера перечисления и набор записей регистра – нет.
func TestDraftUnread(t *testing.T) {
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {}}`
		files["files/src/cf/Configuration.xml"] = "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
			"\t<CommonForm>Общая</CommonForm>\n\t<Enum>Виды</Enum>\n" +
			"\t<InformationRegister>Курсы</InformationRegister>\n</ChildObjects></Configuration>"
		files["files/src/cf/Catalogs/Т.xml"] = `<MetaDataObject><Catalog><ChildObjects><Form>Есть</Form>` +
			`</ChildObjects></Catalog></MetaDataObject>`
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
	const bad = `<MetaDataObject xmlns:v8="http://v8.1c.ru/8.1/data/core"><Catalog><ChildObjects><Attribute><Properties>` +
		`<Name>Код</Name></Properties></Attribute></ChildObjects></Catalog></MetaDataObject>`
	drafts := map[string]string{
		"src/cf/Catalogs/Вне.xml":                         bad,
		"src/cf/Catalogs/Вне/Ext/ObjectModule.bsl":        "",
		"src/cf/Catalogs/Т/Forms/Нет/Ext/Form.xml":        "<Form/>",
		"src/cf/Catalogs/Т/Forms/Нет/Ext/Form/Module.bsl": "",
		"src/cf/Catalogs/Т/Forms/Есть/Ext/Form.xml": `<Form><Events><Event name="OnOpen">ПриОткрытии</Event>` +
			`<Event name="ПриСозданииНаСервере">ПриСозданииНаСервере</Event></Events></Form>`,
		"src/cf/Catalogs/Т/Ext/ObjectModule.bsl":                    "",
		"src/cf/Catalogs/Т/Ext/RecordSetModule.bsl":                 "",
		"src/cf/CommonForms/Общая/Ext/Form.xml":                     "<Form/>",
		"src/cf/Enums/Виды/Ext/ManagerModule.bsl":                   "",
		"src/cf/Enums/Виды/Ext/ObjectModule.bsl":                    "",
		"src/cf/Ext/ParameterizedPicture.xml":                       "",
		"src/cf/InformationRegisters/Курсы/Ext/RecordSetModule.bsl": "",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	after := open(files)
	got, skip, err := draftUnread(nil, after, drafts)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"src/cf/Catalogs/Вне.xml", "src/cf/Catalogs/Вне/Ext/ObjectModule.bsl",
		"src/cf/Catalogs/Т/Ext/RecordSetModule.bsl", "src/cf/Catalogs/Т/Forms/Нет/Ext/Form.xml",
		"src/cf/Catalogs/Т/Forms/Нет/Ext/Form/Module.bsl", "src/cf/Enums/Виды/Ext/ObjectModule.bsl"}; strings.Join(
		slices.Sorted(maps.Keys(skip)), "\n") != strings.Join(want, "\n") {
		t.Fatalf("пропуск: %v", slices.Sorted(maps.Keys(skip)))
	}
	const mod = " – 1С файл не читает, его код не выполнится (модуль объекта – у справочника, документа, плана " +
		"видов характеристик, счетов, видов расчёта и обмена, бизнес-процесса, задачи, обработки и отчёта, модуль " +
		"набора записей – у регистра и последовательности, менеджера значения – у константы)"
	want := []string{"Catalogs/Вне: объекта нет в составе Configuration.xml – 1С его файлы не читает (добавь " +
		"<Catalog>Вне</Catalog> в ChildObjects)", "Catalogs/Т/Ext/RecordSetModule.bsl: у вида Catalog нет модуля " +
		"RecordSetModule" + mod, "Catalogs/Т/Forms/Нет: формы нет в ChildObjects Catalogs/Т.xml – 1С её " +
		"файлы не читает (добавь <Form>Нет</Form>)", "Enums/Виды/Ext/ObjectModule.bsl: у вида Enum нет модуля " +
		"ObjectModule" + mod, "src/cf/Catalogs/Т/Forms/Есть/Ext/Form.xml: событие " +
		"«ПриСозданииНаСервере» (обработчик ПриСозданииНаСервере) – 1С его не загрузит, обработчик не вызовется: имя " +
		"события в Form.xml – по-английски (OnOpen, OnCreateAtServer, OnChange, BeforeWrite ...)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withUnread("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Что 1С не прочитает – 5\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}

// События подписки по видам источника (проба 94d): событие, которого нет ни у одного вида источника, и опечатка –
// «Event name required»; хватает одного вида, который событие поддерживает; определяемый тип и незнакомый вид не судим.
func TestSubEventOK(t *testing.T) {
	for _, c := range []struct {
		ev    string
		kinds []string
		ok    bool
	}{
		{"OnWrite", []string{"DocumentManager"}, false},
		{"OnWrite", []string{"DocumentObject", "DocumentManager"}, true},
		{"FormGetProcessing", []string{"CatalogObject"}, false},
		{"Posting", []string{"CatalogObject"}, false},
		{"OnSetNewNumber", []string{"CatalogObject"}, false},
		{"OnSetNewCode", []string{"DocumentObject"}, false},
		{"BeforeDelete", []string{"InformationRegisterRecordSet"}, false},
		{"Filling", []string{"InformationRegisterRecordSet"}, true},
		{"OnCopy", []string{"InformationRegisterRecordSet"}, false},
		{"ChoiceDataGetProcessing", []string{"DocumentManager"}, true},
		{"FormGetProcessing", []string{"CatalogManager"}, true},
		{"OnWrite", []string{"CatalogObject"}, true},
		{"Posting", []string{"DocumentObject"}, true},
		{"FillCheckProcessing", []string{"InformationRegisterRecordSet"}, true},
		{"OnWrit", []string{"CatalogObject"}, false},
		{"UndoPosting", []string{"CatalogObject"}, false},
		{"PresentationGetProcessing", []string{"CatalogManager"}, true},
		{"OnSetNewCode", []string{"ChartOfCharacteristicTypesObject"}, true},
		{"OnWrite", []string{"ConstantValueManager"}, true},
		{"FormGetProcessing", []string{"ConstantValueManager"}, true},
		{"Posting", []string{"DefinedType"}, true},
		{"OnExecute", []string{"CatalogObject"}, true},
		{"ПриЗаписи", []string{"CatalogObject"}, false},
		{"OnWrite", nil, true},
	} {
		if got := subEventOK(c.ev, c.kinds); got != c.ok {
			t.Errorf("%s %v: %v, ждали %v", c.ev, c.kinds, got, c.ok)
		}
	}
}

// Хранение реквизитов (проба 95): строка неограниченной длины с индексированием, в измерении регистра и длиннее 1024,
// движения документа в независимый регистр сведений – в разделе; неограниченная строка без индекса и в ресурсе,
// длина 1024, движения в подчинённый регистр сведений и в регистр накопления – нет.
func TestDraftXMLStorage(t *testing.T) {
	const cat = "src/cf/Catalogs/К.xml"
	const reg = "src/cf/InformationRegisters/РС.xml"
	const doc = "src/cf/Documents/Д.xml"
	prop := func(tag, n, ln, ix string) string {
		return "<" + tag + ` uuid="1"><Properties><Name>` + n + "</Name><Type><v8:Type>xs:string</v8:Type>" +
			"<v8:StringQualifiers><v8:Length>" + ln + "</v8:Length></v8:StringQualifiers></Type><Indexing>" + ix +
			"</Indexing></Properties></" + tag + ">"
	}
	md := func(kind, props, kids string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><` +
			kind + ` uuid="0"><Properties>` + props + `</Properties><ChildObjects>` + kids + `</ChildObjects></` +
			kind + `></MetaDataObject>`
	}
	ref := func(r string) string { return `<xr:Item xsi:type="xr:MDObjectRef">` + r + `</xr:Item>` }
	drafts := map[string]string{
		cat: md("Catalog", "<Name>К</Name>", prop("Attribute", "Полное", "0", "Index")+
			prop("Attribute", "Полное2", "0", "DontIndex")+prop("Attribute", "Длинная", "1025", "DontIndex")+
			prop("Attribute", "Ровно", "1024", "DontIndex")),
		reg: md("InformationRegister", "<Name>РС</Name><WriteMode>Independent</WriteMode>",
			prop("Dimension", "Назв", "0", "DontIndex")+prop("Resource", "Описание", "0", "DontIndex")),
		doc: md("Document", "<Name>Д</Name><RegisterRecords>"+ref("InformationRegister.РС")+
			ref("InformationRegister.Подч")+ref("AccumulationRegister.Р")+"</RegisterRecords>", ""),
	}
	files := map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json":            `{"common": {}, "global": {}, "objects": {}}`,
		"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>К</Catalog>\n" +
			"\t<Document>Д</Document>\n\t<InformationRegister>РС</InformationRegister>\n" +
			"\t<InformationRegister>Подч</InformationRegister>\n\t<AccumulationRegister>Р</AccumulationRegister>\n" +
			"</ChildObjects></Configuration>",
		"files/src/cf/InformationRegisters/Подч.xml": md("InformationRegister",
			"<Name>Подч</Name><WriteMode>RecorderSubordinate</WriteMode>", ""),
		"files/src/cf/AccumulationRegisters/Р.xml": md("AccumulationRegister", "<Name>Р</Name>", ""),
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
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
	before := open(maps.Clone(files))
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		cat + ": Indexing is not available for the specified type (Полное)",
		cat + ": Length descriptor too large (Длинная)",
		doc + ": Register records list contains references to objects that cannot act as register records " +
			"(InformationRegister.РС)",
		reg + ": Attempt to include TEXT, NTEXT, IMAGE or ROWVERSION type field in index (Назв)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Таблица типов листовых свойств XML (check_xml_schema.go) по вендорским корпусам: ENGINE_XML_SCHEMA_GEN=1 – все
// корпуса conform/corpus.json без client; свойство – булево, если во всех файлах только true и false, число – если
// только числа (xmlDecimal). Формы – Ext/Form.xml, объекты – XML верхнего уровня и подчинённых подсистем.
func TestXMLSchemaGen(t *testing.T) {
	if os.Getenv("ENGINE_XML_SCHEMA_GEN") == "" {
		t.Skip("ENGINE_XML_SCHEMA_GEN не задан")
	}
	b, err := os.ReadFile("../../conform/corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpora map[string]struct {
		Repo, Commit string
		Client       bool
	}
	if err := json.Unmarshal(b, &corpora); err != nil {
		t.Fatal(err)
	}
	all := map[string]*[2]bool{} // ключ → только булево, только число
	for _, name := range slices.Sorted(maps.Keys(corpora)) {
		c := corpora[name]
		if c.Client {
			continue
		}
		dir := filepath.Join(os.Getenv("ENGINE_HOME"), "src", c.Repo, c.Commit, "files", "src", "cf")
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".xml") {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(p, dir+string(filepath.Separator)))
			kind := "obj"
			if strings.HasSuffix(rel, "/Ext/Form.xml") {
				kind = "form"
			} else if parts := strings.Split(rel, "/"); len(parts) != 2 && rel != "Configuration.xml" &&
				!(len(parts)%2 == 0 && parts[0] == "Subsystems" && !strings.Contains(rel, "/Ext/")) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			root, err := etree.FromText(strings.TrimPrefix(string(b), "\ufeff"))
			if err != nil {
				return nil
			}
			xmlLeaves(root, kind, func(key, _, v string) {
				s := all[key]
				if s == nil {
					s = &[2]bool{true, true}
					all[key] = s
				}
				s[0] = s[0] && (v == "true" || v == "false")
				s[1] = s[1] && xmlDecimal(v)
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var bools, nums []string
	for _, k := range slices.Sorted(maps.Keys(all)) {
		switch s := all[k]; {
		case s[0]:
			bools = append(bools, k)
		case s[1]:
			nums = append(nums, k)
		}
	}
	wrap := func(keys []string) string {
		var out, line strings.Builder
		for _, k := range keys {
			if line.Len() > 0 && line.Len()+1+len(k) > 116 {
				out.WriteString(line.String() + "\n")
				line.Reset()
			}
			if line.Len() > 0 {
				line.WriteString(" ")
			}
			line.WriteString(k)
		}
		return out.String() + line.String()
	}
	src := "// Код сгенерирован TestXMLSchemaGen (ENGINE_XML_SCHEMA_GEN=1) по вендорским корпусам " +
		"conform/corpus.json; руками не\n// править.\npackage main\n\n// xmlBoolKeys и xmlNumKeys – листовые " +
		"свойства XML формы и объекта (ключ xmlLeaves), у которых во всех файлах\n// вендорских корпусов значение – " +
		"только true и false или только число.\nconst xmlBoolKeys = `\n" + wrap(bools) + "\n`\n\n" +
		"const xmlNumKeys = `\n" + wrap(nums) + "\n`\n"
	if err := os.WriteFile("check_xml_schema.go", []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("булевых %d, чисел %d", len(bools), len(nums))
}

// Таблица перечислений (check_xml_enums.go): ENGINE_XML_ENUM_ZIP – архив model/*.xcore из плагинов EDT
// (com._1c.g5.*.jar в .p2/pool/plugins). Набор тега – объединение литералов перечислений атрибутов с тем же именем
// (без учёта регистра) и литералов перечисления того же имени платформы 8.3.27 (ENGINE_XDTO_MODEL – выгрузка модели
// XDTO, как у TestXDTOGen: xcf/enums и managed-application/logform; проба 103): модель EDT отстаёт от платформы
// (HTTPMethod без HEAD) и не знает части тегов (RadioButtonType, ScriptVariant), а у платформы отстают другие
// (CompatibilityMode – до 8.3.12); тег судим, если все его значения во всех корпусах conform/corpus.json (и
// клиентских) – в наборе.
func TestXMLEnumGen(t *testing.T) {
	zipPath := os.Getenv("ENGINE_XML_ENUM_ZIP")
	if zipPath == "" {
		t.Skip("ENGINE_XML_ENUM_ZIP не задан")
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	enumRe := pyre.MustCompile(`(?sm)^\s*enum\s+(\w+)\s*\{(.*?)^\s*\}`, 0)
	litRe := pyre.MustCompile(`(?m)^\s*(\w+)\s*(?:=\s*-?\d+)?\s*(?://.*)?$`, 0)
	attrRe := pyre.MustCompile(`(?m)^\s*(?:(?:unsettable|transient|derived|volatile|readonly|id|unique|unordered|`+
		`resolving|local|contains|refers|container)\s+)*([A-Z]\w*)(?:\[\])?\s+(\w+)\s*(?:=.*)?$`, 0)
	var texts []string
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, ".xcore") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(b))
	}
	enums := map[string]map[string]bool{}
	for _, x := range texts {
		for _, m := range enumRe.FindIter(x) {
			if enums[m.Group(1)] == nil {
				enums[m.Group(1)] = map[string]bool{}
			}
			for _, l := range litRe.FindIter(m.Group(2)) {
				enums[m.Group(1)][l.Group(1)] = true
			}
		}
	}
	allowed := map[string]map[string]bool{} // имя атрибута в нижнем регистре → литералы
	for _, x := range texts {
		for _, m := range attrRe.FindIter(x) {
			if e := enums[m.Group(1)]; e != nil {
				a := py.Lower(m.Group(2))
				if allowed[a] == nil {
					allowed[a] = map[string]bool{}
				}
				maps.Copy(allowed[a], e)
			}
		}
	}
	if path := os.Getenv("ENGINE_XDTO_MODEL"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		vals := map[string]map[string]string{}
		for _, l := range strings.Split(string(b), "\n") {
			if fs := strings.Split(strings.TrimRight(l, "\r"), "\t"); fs[0] == "V" && len(fs) > 1 {
				vals[fs[1]] = xdtoKV(fs[2:])
			}
		}
		ns := []string{"http://v8.1c.ru/8.3/xcf/enums", "http://v8.1c.ru/8.2/managed-application/logform"}
		added := 0
		for _, tn := range slices.Sorted(maps.Keys(vals)) {
			u, l, _ := strings.Cut(strings.TrimPrefix(tn, "{"), "}")
			e := xdtoEnumOf(vals, tn)
			if e == nil || !slices.Contains(ns, u) {
				continue
			}
			a := py.Lower(l)
			if allowed[a] == nil {
				allowed[a] = map[string]bool{}
			}
			for _, v := range e {
				if !allowed[a][v] {
					allowed[a][v] = true
					added++
				}
			}
		}
		t.Logf("значений платформы сверх EDT %d", added)
	}
	b, err := os.ReadFile("../../conform/corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpora map[string]struct{ Repo, Commit string }
	if err := json.Unmarshal(b, &corpora); err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{} // «вид:тег» → все значения в наборе
	for _, name := range slices.Sorted(maps.Keys(corpora)) {
		c := corpora[name]
		dir := filepath.Join(os.Getenv("ENGINE_HOME"), "src", c.Repo, c.Commit, "files", "src", "cf")
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".xml") {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(p, dir+string(filepath.Separator)))
			kind := "obj"
			if strings.HasSuffix(rel, "/Ext/Form.xml") {
				kind = "form"
			} else if parts := strings.Split(rel, "/"); len(parts) != 2 && rel != "Configuration.xml" &&
				!(len(parts)%2 == 0 && parts[0] == "Subsystems" && !strings.Contains(rel, "/Ext/")) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			root, err := etree.FromText(strings.TrimPrefix(string(b), "\ufeff"))
			if err != nil {
				return nil
			}
			xmlLeaves(root, kind, func(key, _, v string) {
				_, tag, _ := strings.Cut(key, "/")
				if set := allowed[py.Lower(tag)]; set != nil {
					k := kind + ":" + tag
					ok, seen := covered[k]
					covered[k] = (ok || !seen) && set[v]
				}
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var src strings.Builder
	src.WriteString("// Код сгенерирован TestXMLEnumGen (ENGINE_XML_ENUM_ZIP, ENGINE_XDTO_MODEL) по модели EDT, " +
		"модели XDTO\n// платформы и корпусам conform/corpus.json; руками не править.\npackage main\n\n" +
		"// xmlEnumText – перечисления листовых свойств XML формы и объекта: ключ «вид:тег», за ним – значения.\n" +
		"const xmlEnumText = `\n")
	n := 0
	for _, k := range slices.Sorted(maps.Keys(covered)) {
		if !covered[k] {
			continue
		}
		n++
		_, tag, _ := strings.Cut(k, ":")
		line := k
		for _, v := range slices.Sorted(maps.Keys(allowed[py.Lower(tag)])) {
			if len(line)+1+len(v) > 116 {
				src.WriteString(line + "\n")
				line = "\t" + v
				continue
			}
			line += " " + v
		}
		src.WriteString(line + "\n")
	}
	src.WriteString("`\n")
	if err := os.WriteFile("check_xml_enums.go", []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("тегов %d из %d", n, len(covered))
}

// Типы значений (проба 100): булево «да» в форме и «нет» в объекте, число словом – в разделе; true, 1, число с точкой
// и значение с xsi:type – нет. Элемент формы вида TextField – «не прочитает», если его не было до правки.
func TestXMLValueErrs(t *testing.T) {
	form := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"><ChildItems><InputField name="Код" id="1">` +
		`<ExtendedEditMultipleValues>да</ExtendedEditMultipleValues><Width>широко</Width></InputField>` +
		`<InputField name="Имя" id="2"><ExtendedEditMultipleValues>True</ExtendedEditMultipleValues>` +
		`<Width>10.5</Width></InputField><TextField name="Поле" id="3"><Width>широко</Width></TextField>` +
		`</ChildItems></Form>`
	if got, want := strings.Join(xmlValueErrs(form, "form"), "\n"), "Error transforming XML data (InputField Код: "+
		"ExtendedEditMultipleValues «да» – только true или false)\nError converting XDTO data (InputField Код: Width "+
		"«широко» – нужно число)"; got != want {
		t.Fatalf("форма:\n%s\nждали:\n%s", got, want)
	}
	obj := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="1"><Properties><Name>В</Name>` +
		`<Hierarchical>нет</Hierarchical><CodeLength xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ` +
		`xsi:type="xs:string">девять</CodeLength></Properties></Catalog></MetaDataObject>`
	if got, want := strings.Join(xmlValueErrs(obj, "obj"), "\n"), "Error converting XDTO data (Catalog В: "+
		"Hierarchical «нет» – только true или false)"; got != want {
		t.Fatalf("объект:\n%s\nждали:\n%s", got, want)
	}
	pages := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"><ChildItems><Pages name="Стр" id="1">` +
		`<PagesRepresentation>TabsOnTopp</PagesRepresentation></Pages><Pages name="Стр2" id="2">` +
		`<PagesRepresentation>Swipe</PagesRepresentation></Pages></ChildItems></Form>`
	if got, want := strings.Join(xmlValueErrs(pages, "form"), "\n"), "Different property and XDTO data item (Pages "+
		"Стр: PagesRepresentation «TabsOnTopp» – можно: Auto, None, Swipe, TabsOnBottom, TabsOnLeftHorizontal, "+
		"TabsOnRightHorizontal, TabsOnTop)"; got != want {
		t.Fatalf("перечисление формы:\n%s\nждали:\n%s", got, want)
	}
	code := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="1"><Properties><Name>В</Name>` +
		`<CodeType>Numeric</CodeType><CodeAllowedLength>Variable</CodeAllowedLength></Properties></Catalog>` +
		`</MetaDataObject>`
	if got, want := strings.Join(xmlValueErrs(code, "obj"), "\n"), "Wrong enumeration value (Catalog В: CodeType "+
		"«Numeric» – можно: Number, String)"; got != want {
		t.Fatalf("перечисление объекта:\n%s\nждали:\n%s", got, want)
	}
	http := func(m string) []string { // HEAD – у платформы 8.3.27 есть, в модели EDT нет (класс 72)
		return xmlValueErrs(`<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><HTTPService uuid="1"><Properties>`+
			`<Name>С</Name></Properties><ChildObjects><URLTemplate uuid="2"><Properties><Name>Ш</Name></Properties>`+
			`<ChildObjects><Method uuid="3"><Properties><Name>М</Name><HTTPMethod>`+m+`</HTTPMethod></Properties>`+
			`</Method></ChildObjects></URLTemplate></ChildObjects></HTTPService></MetaDataObject>`, "obj")
	}
	got, bad := http("HEAD"), http("HED")
	if got != nil || len(bad) != 1 || !strings.Contains(bad[0], "HTTPMethod «HED»") {
		t.Fatalf("HTTPMethod: HEAD %v, HED %v", got, bad)
	}
	radio := `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"><ChildItems><RadioButtonField name="Вид" id="1">` +
		`<RadioButtonType>Tumblr</RadioButtonType></RadioButtonField></ChildItems></Form>` // нет в EDT (класс 73)
	cfg := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Configuration uuid="1"><Properties><Name>К` +
		`</Name><ScriptVariant>German</ScriptVariant><UseManagedFormInOrdinaryApplication>да` +
		`</UseManagedFormInOrdinaryApplication><IncludeHelpInContents>1</IncludeHelpInContents></Properties>` +
		`</Configuration></MetaDataObject>` // проба 103 V05, проба 105 Z01 и Z02
	if got := xmlValueErrs(cfg, "obj"); len(got) != 2 || !strings.HasPrefix(got[0], "Wrong enumeration value "+
		"(Configuration К: ScriptVariant «German» – можно: English, Russian") || got[1] != "Error converting XDTO "+
		"data (Configuration К: UseManagedFormInOrdinaryApplication «да» – только true или false)" {
		t.Fatalf("Configuration.xml: %v", got)
	}
	if got, want := strings.Join(xmlValueErrs(radio, "form"), "\n"), "Different property and XDTO data item "+
		"(RadioButtonField Вид: RadioButtonType «Tumblr» – можно: Auto, RadioButtons, Tumbler)"; got != want {
		t.Fatalf("перечисление платформы:\n%s\nждали:\n%s", got, want)
	}
	const p = "src/cf/Catalogs/К/Forms/Ф/Ext/Form.xml"
	if got, want := strings.Join(formItemsUnread(p, form), "\n"), p+": элемент «Поле» вида TextField – такого вида "+
		"элемента формы нет, 1С его пропустит вместе с вложенными (виды: InputField, LabelField, CheckBoxField, "+
		"Button, UsualGroup, Pages, Page, Table, LabelDecoration, PictureDecoration ...)"; got != want {
		t.Fatalf("не прочитает:\n%s\nждали:\n%s", got, want)
	}
}

// Права роли (проба 99): значение не true и не false – «не загрузит»; право по-русски и с опечаткой, объект вне
// состава – «не прочитает»; право своего вида, реквизит, которого нет, Configuration и объект вне состава, права на
// который были и до правки, – нет.
func TestDraftRights(t *testing.T) {
	const role = "src/cf/Roles/Р/Ext/Rights.xml"
	obj := func(name string, rights ...string) string {
		s := "<object><name>" + name + "</name>"
		for _, r := range rights {
			n, v, _ := strings.Cut(r, "=")
			s += "<right><name>" + n + "</name><value>" + v + "</value></right>"
		}
		return s + "</object>"
	}
	x := `<Rights xmlns="http://v8.1c.ru/8.2/roles"><setForNewObjects>нет</setForNewObjects>` +
		obj("Catalog.Есть", "Read=true", "Чтение=true", "Reed=false", "Delete=Да") +
		obj("Catalog.Нет", "Read=true") + obj("Catalog.Есть.Attribute.НетРеквизита", "View=true") +
		obj("Configuration.Конф", "ThinClient=true") + obj("Catalog.Старый", "Read=true") + `</Rights>`
	if got, want := strings.Join(xmlRightsErrs(x), "\n"), "Error converting XDTO data (Value: нет – setForNewObjects: "+
		"только true или false)\nError converting XDTO data (Value: Да – право Delete у Catalog.Есть: только true или "+
		"false)"; got != want {
		t.Fatalf("не загрузит:\n%s\nждали:\n%s", got, want)
	}
	dir := t.TempDir()
	for rel, text := range map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json":            `{"common": {}, "global": {}, "objects": {}}`,
		"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Есть</Catalog>\n" +
			"\t<Role>Р</Role>\n</ChildObjects></Configuration>",
		"files/" + role: x,
	} {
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
	bdir := t.TempDir()
	for rel, text := range map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json":            `{"common": {}, "global": {}, "objects": {}}`,
		"files/" + role: `<Rights xmlns="http://v8.1c.ru/8.2/roles">` + obj("Catalog.Старый", "Read=true") +
			`</Rights>`,
	} {
		p := filepath.Join(bdir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := source.Open("test-repo", "abc", "src/cf", bdir)
	before.Absent = func(string) bool { return true }
	got, _, err := draftUnread(before, r, map[string]string{role: x})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		role + ": право «Чтение» у Catalog.Есть – такого права в платформе нет, 1С его пропустит, роль его не даст " +
			"(имена прав – по-английски: Read, Insert, Update, Delete, View, Edit, Posting, Use ...)",
		role + ": право «Reed» у Catalog.Есть – такого права в платформе нет, 1С его пропустит, роль его не даст " +
			"(имена прав – по-английски: Read, Insert, Update, Delete, View, Edit, Posting, Use ...)",
		role + ": права на Catalog.Нет – объекта нет в составе Configuration.xml, 1С их пропустит (имя объекта – как " +
			"в составе)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("не прочитает:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// XML, который не разбирается (проба 98): новая форма с «&» в тексте и макет с перепутанным тегом – в разделе, другие
// проверки их не судят; права роли, которые и до правки не разбирались, объект с &amp; и модуль с «&» – нет.
func TestDraftXMLParse(t *testing.T) {
	const cat, form = "src/cf/Catalogs/К.xml", "src/cf/Catalogs/К/Forms/Ф/Ext/Form.xml"
	const tmpl, rights = "src/cf/Catalogs/К/Templates/Т/Ext/Template.xml", "src/cf/Roles/Р/Ext/Rights.xml"
	obj := func(syn string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Catalog uuid="0"><Properties><Name>К</Name>` +
			`<Comment>` + syn + `</Comment></Properties><ChildObjects><Form>Ф</Form><Template>Т</Template>` +
			`</ChildObjects></Catalog></MetaDataObject>`
	}
	drafts := map[string]string{
		cat:    obj("Save &amp; close"),
		form:   "<Form><Title>Save & close</Title></Form>",
		tmpl:   "<doc><a></b></doc>",
		rights: "<Rights><b></Rights>",
		"src/cf/Catalogs/К/Ext/ObjectModule.bsl": "&НаСервере\nПроцедура П()\nКонецПроцедуры\n",
	}
	files := map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json":            `{"common": {}, "global": {}, "objects": {}}`,
		"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>К</Catalog>\n\t<Role>Р</Role>\n" +
			"</ChildObjects></Configuration>",
		"files/" + cat:    obj(""),
		"files/" + tmpl:   "<doc><a></a></doc>",
		"files/" + rights: "<Rights><a></Rights>",
	}
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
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
	before := open(maps.Clone(files))
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftXML(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		form + ": XML parsing error (not well-formed (invalid token): line 1, column 19)",
		tmpl + ": XML parsing error (mismatched tag: line 1, column 10)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Копия XML объекта (пробы 96–97): новый справочник с TypeId другого справочника (до правки и в черновике) и с его
// uuid объекта – в разделе; свои новые id, id самого объекта до правки и копия с новыми id, но uuid реквизитов
// исходного, – нет. Повтор uuid реквизита в XML объекта – пункт «не прочитает» о втором.
func TestDraftGenIDs(t *testing.T) {
	const a, b, c = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222",
		"33333333-3333-3333-3333-333333333333"
	const d, e = "55555555-5555-5555-5555-555555555555", "66666666-6666-6666-6666-666666666666"
	obj := map[string]string{"Исходный": d, "Копия4": d}
	cat := func(n, tid, attr string) string {
		u := obj[n]
		if u == "" {
			u = "0"
		}
		return `<MetaDataObject xmlns:xr="http://v8.1c.ru/8.3/xcf/readable"><Catalog uuid="` + u + `"><InternalInfo>` +
			`<xr:GeneratedType name="CatalogObject.` + n + `" category="Object"><xr:TypeId>` + tid + `</xr:TypeId>` +
			`</xr:GeneratedType></InternalInfo><Properties><Name>` + n + `</Name></Properties><ChildObjects>` +
			`<Attribute uuid="` + attr + `"><Properties><Name>Р</Name></Properties></Attribute>` +
			`</ChildObjects></Catalog></MetaDataObject>`
	}
	dir := t.TempDir()
	for rel, text := range map[string]string{"files/src/cf/Catalogs/Исходный.xml": cat("Исходный", a, c),
		"files/src/cf/Catalogs/Свой.xml": cat("Свой", b, c)} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := source.Open("test-repo", "abc", "src/cf", dir)
	before.Absent = func(string) bool { return true }
	drafts := map[string]string{
		"src/cf/Catalogs/Копия.xml":  cat("Копия", strings.ToUpper(a), c),
		"src/cf/Catalogs/Копия2.xml": cat("Копия2", "44444444-4444-4444-4444-444444444444", c),
		"src/cf/Catalogs/Копия3.xml": cat("Копия3", "44444444-4444-4444-4444-444444444444", c),
		"src/cf/Catalogs/Копия4.xml": cat("Копия4", e, c),
		"src/cf/Catalogs/Свой.xml":   cat("Свой", b, a),
	}
	want := []string{"src/cf/Catalogs/Копия.xml: type generated by the InternalInfo object contains a value that is " +
		"not unique (" + a + " – как у Catalogs/Исходный.xml)", "src/cf/Catalogs/Копия3.xml: type generated by the " +
		"InternalInfo object contains a value that is not unique (44444444-4444-4444-4444-444444444444 – как у " +
		"Catalogs/Копия2.xml)", "src/cf/Catalogs/Копия4.xml: Duplicate metadata object name (uuid объекта " + d +
		" – как у Catalogs/Исходный.xml)"}
	if got := draftGenIDs(before, drafts); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	x := `<Catalog uuid="0"><ChildObjects><Attribute uuid="A"><Properties><Name>Первый</Name></Properties>` +
		`</Attribute><Attribute uuid="a"><Properties><Name>Второй</Name></Properties></Attribute>` +
		`<TabularSection uuid="B"><Properties><Name>Т</Name></Properties></TabularSection></ChildObjects></Catalog>`
	if got := xmlDupUUIDs("Catalogs/К.xml", x); strings.Join(got, "\n") != "Catalogs/К.xml: Attribute Второй с uuid "+
		"a, как у Attribute Первый выше, – 1С прочитает только первый, второго в базе не будет (дай ему свой uuid)" {
		t.Fatalf("повтор uuid: %v", got)
	}
}
