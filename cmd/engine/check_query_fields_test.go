// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Поля и таблицы текстов запросов в коде – против метаданных (check_query_fields.go).
package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Литерал модуля – как у 1С: продолжение строки с «|», «""» – кавычка, строка-комментарий внутри литерала, комментарий
// и дата вне строк – не литералы.
func TestModuleLiterals(t *testing.T) {
	text := "А = \"ВЫБРАТЬ\n\t|\tТ.Код\n//|\tТ.Было\n\t|ИЗ \"\"Т\"\"\"; // \"не литерал\"\nБ = '20260101'; В = \"х\";"
	got := moduleLiterals(text)
	if len(got) != 2 || got[0].text != "ВЫБРАТЬ\n\tТ.Код\nИЗ \"Т\"" || got[0].line != 1 || got[1].text != "х" ||
		got[1].line != 5 {
		t.Errorf("литералы: %+v", got)
	}
}

// Поле, которого нет у справочника и у его табличной части, табличная часть вложенной выборки, которой нет, и таблица,
// которой нет, – новые против модуля до правки; ошибка, которая была до правки, – не новая; реквизит, стандартный
// реквизит, колонка ТЧ, НомерСтроки, имя-заглушка СтрЗаменить, латиница и поле временной таблицы – не ошибка.
func TestDraftQueries(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection></ChildObjects></Catalog></MetaDataObject>`
	open := func(module string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n" +
				"\t<CommonModule>М</CommonModule>\n</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Т.xml": obj, "files/" + mod: module}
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
	q := func(body string) string {
		return "Процедура П() Экспорт\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ\n\t|" + body + "\");\n\tЗапрос.Выполнить();\n" +
			"КонецПроцедуры\n"
	}
	old := q("\tТ.Было КАК Б\n\t|ИЗ\n\t|\tСправочник.Т КАК Т")
	draft := old + q("\tТ.Цена, Т.Код, Т.Ссылка, Т.Наименование, Т.Price, Т.Вкус, Т.Вкус КАК В2, Т.Товары.(Количество) КАК Т1,"+
		" Т.Услуги.(Цена) КАК Т2\n\t|ИЗ\n"+
		"\t|\tСправочник.Т КАК Т\n\t|\tЛЕВОЕ СОЕДИНЕНИЕ Справочник.Т.Товары КАК ТЧ\n\t|\tПО ТЧ.Ссылка = Т.Ссылка "+
		"И ТЧ.НомерСтроки = 1 И ТЧ.Количество > 0 И ТЧ.Цвет = 1\n\t|ГДЕ\n\t|\tТ.Цена В (ВЫБРАТЬ Н.Х ИЗ Справочник.Нет КАК Н)") +
		strings.Replace(q("\tВТ.Что угодно\n\t|ИЗ\n\t|\tВТ КАК ВТ"), "\tЗапрос.Выполнить", // таблица – из менеджера
			"\tЗапрос.МенеджерВременныхТаблиц = МВТ;\n\tЗапрос.Выполнить", 1) +
		q("\tТ.ИмяПоля\n\t|ИЗ\n\t|\tСправочник.Т КАК Т\");\n\tТекст = СтрЗаменить(Текст, \"ИмяПоля\", Имя);//\"")
	got, err := draftQueries(open(old), open(draft), map[string]string{mod: draft})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{mod + ":9: Поле не найдено «Т.Вкус» (Catalog.Т)", mod + ":9: Поле не найдено «Т.Услуги» (Catalog.Т)",
		mod + ":9: Поле не найдено «ТЧ.Цвет» (Catalog.Т.Товары)", mod + ":9: Таблица не найдена «Catalog.Нет»"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("запросы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withQueries("# Проверка\n\n## Что правка меняет", got); !strings.Contains(s, "## Что 1С не выполнит в "+
		"запросах и коде – 4\n") || strings.Index(s, "не выполнит") > strings.Index(s, "Что правка меняет") {
		t.Errorf("раздел:\n%s", s)
	}
}

// Регистры: таблицы, которой нет, срез непериодического регистра сведений, остатки регистра оборотов и опечатка в
// виртуальной таблице – «Таблица не найдена»; ресурс без суффикса у остатков и поле, которого нет у основной таблицы и
// среза, – «Поле не найдено» (ошибка, которая была до правки, – не новая: второе такое же чтение – новое); поля
// периода оборотов, стандартные реквизиты записи и «Изменения» – можно.
func TestDraftQueriesRegs(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	reg := func(kind, name, props, kids string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><` + kind + ` uuid="1"><Properties><Name>` + name + `</Name>` +
			props + `</Properties><ChildObjects>` + kids + `</ChildObjects></` + kind + `></MetaDataObject>`
	}
	field := func(tag, name string) string {
		return `<` + tag + ` uuid="2"><Properties><Name>` + name + `</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
			`</Properties></` + tag + `>`
	}
	open := func(module string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"InformationRegister.цены": "Цены", ` +
				`"InformationRegister.настройки": "Настройки", "AccumulationRegister.товары": "Товары", ` +
				`"AccumulationRegister.продажи": "Продажи"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>М</CommonModule>\n" +
				"\t<InformationRegister>Цены</InformationRegister>\n\t<InformationRegister>Настройки</InformationRegister>\n" +
				"\t<AccumulationRegister>Товары</AccumulationRegister>\n\t<AccumulationRegister>Продажи</AccumulationRegister>\n" +
				"</ChildObjects></Configuration>",
			"files/src/cf/InformationRegisters/Цены.xml": reg("InformationRegister", "Цены",
				"<InformationRegisterPeriodicity>Day</InformationRegisterPeriodicity>",
				field("Dimension", "Номенклатура")+field("Resource", "Цена")+field("Attribute", "Комментарий")),
			"files/src/cf/InformationRegisters/Настройки.xml": reg("InformationRegister", "Настройки",
				"<InformationRegisterPeriodicity>Nonperiodical</InformationRegisterPeriodicity>",
				field("Dimension", "Ключ")+field("Resource", "Значение")),
			"files/src/cf/AccumulationRegisters/Товары.xml": reg("AccumulationRegister", "Товары",
				"<RegisterType>Balance</RegisterType>", field("Dimension", "Склад")+field("Resource", "Количество")),
			"files/src/cf/AccumulationRegisters/Продажи.xml": reg("AccumulationRegister", "Продажи",
				"<RegisterType>Turnovers</RegisterType>", field("Dimension", "Склад")+field("Resource", "Сумма")),
			"files/" + mod: module}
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
	q := func(body string) string {
		return "Процедура П() Экспорт\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ " + body + "\");\n\tЗапрос.Выполнить();\n" +
			"КонецПроцедуры\n"
	}
	old := q("О.Количество ИЗ РегистрНакопления.Товары.Остатки КАК О")
	draft := old + q("Ц.Цена, Ц.Номенклатура, Ц.Период, Ц.Комментарий, Ц.Вкус ИЗ РегистрСведений.Цены.СрезПоследних(&Д, ) КАК Ц") +
		q("Н.Значение ИЗ РегистрСведений.Настройки.СрезПоследних КАК Н") +
		q("О.КоличествоОстаток, О.Склад, О.Количество ИЗ РегистрНакопления.Товары.Остатки(&Д, Склад = &С) КАК О") +
		q("П.СуммаОборот ИЗ РегистрНакопления.Продажи.Остатки КАК П") +
		q("П.СуммаОборот, П.Склад, П.Период, П.ПериодМесяц ИЗ РегистрНакопления.Продажи.Обороты(, , Месяц) КАК П") +
		q("О.КоличествоПриход, О.КоличествоКонечныйОстаток ИЗ РегистрНакопления.Товары.ОстаткиИОбороты КАК О") +
		q("Т.Количество, Т.ВидДвижения, Т.Регистратор, Т.Цвет ИЗ РегистрНакопления.Товары КАК Т") +
		q("Х.Ы ИЗ РегистрСведений.НетТакого КАК Х") +
		q("Т.Склад ИЗ РегистрНакопления.Товары.Остатокки КАК Т") +
		q("И.Ключ, И.Что ИЗ РегистрСведений.Настройки.Изменения КАК И") +
		q("Б.Что ИЗ РегистрБухгалтерии.Нет КАК Б")
	got, err := draftQueries(open(old), open(draft), map[string]string{mod: draft})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, x := range got {
		_, e, _ := strings.Cut(strings.TrimPrefix(x, mod+":"), ": ")
		texts = append(texts, e)
	}
	want := []string{"Поле не найдено «Ц.Вкус» (InformationRegister.Цены.СрезПоследних)",
		"Таблица не найдена «InformationRegister.Настройки.СрезПоследних» (регистр непериодический)",
		"Поле не найдено «О.Количество» (AccumulationRegister.Товары.Остатки)",
		"Таблица не найдена «AccumulationRegister.Продажи.Остатки» (регистр оборотов)",
		"Поле не найдено «Т.Цвет» (AccumulationRegister.Товары)",
		"Таблица не найдена «InformationRegister.НетТакого»",
		"Таблица не найдена «AccumulationRegister.Товары.Остатокки»",
		"Таблица не найдена «AccountingRegister.Нет»"}
	if strings.Join(texts, "\n") != strings.Join(want, "\n") {
		t.Errorf("запросы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Звенья дальше первого: поле объекта единственного ссылочного типа реквизита, колонки табличной части, Ссылки,
// Родителя и измерения регистра – «Поле не найдено» с путём; за полем составного и примитивного типа – не судим.
func TestDraftQueriesLinks(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	head := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">`
	attr := func(tag, name string, types ...string) string {
		x := `<` + tag + ` uuid="2"><Properties><Name>` + name + `</Name><Type>`
		for _, t := range types {
			x += `<v8:Type>` + t + `</v8:Type>`
		}
		return x + `</Type></Properties></` + tag + `>`
	}
	obj := func(kind, name, props, kids string) string {
		return head + `<` + kind + ` uuid="1"><Properties><Name>` + name + `</Name>` + props + `</Properties>` +
			`<ChildObjects>` + kids + `</ChildObjects></` + kind + `></MetaDataObject>`
	}
	open := func(module string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.контрагенты": "Контрагенты", ` +
				`"Catalog.номенклатура": "Номенклатура", "Document.заказ": "Заказ", "InformationRegister.цены": "Цены"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>М</CommonModule>\n" +
				"\t<Catalog>Контрагенты</Catalog>\n\t<Catalog>Номенклатура</Catalog>\n\t<Document>Заказ</Document>\n" +
				"\t<InformationRegister>Цены</InformationRegister>\n</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Контрагенты.xml": obj("Catalog", "Контрагенты", "",
				attr("Attribute", "ИНН", "xs:string")),
			"files/src/cf/Catalogs/Номенклатура.xml": obj("Catalog", "Номенклатура", "<Hierarchical>true</Hierarchical>",
				attr("Attribute", "Артикул", "xs:string")),
			"files/src/cf/Documents/Заказ.xml": obj("Document", "Заказ", "",
				attr("Attribute", "Контрагент", "cfg:CatalogRef.Контрагенты")+
					attr("Attribute", "Составной", "cfg:CatalogRef.Контрагенты", "cfg:CatalogRef.Номенклатура")+
					`<TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>`+
					attr("Attribute", "Номенклатура", "cfg:CatalogRef.Номенклатура")+`</ChildObjects></TabularSection>`),
			"files/src/cf/InformationRegisters/Цены.xml": obj("InformationRegister", "Цены",
				"<InformationRegisterPeriodicity>Day</InformationRegisterPeriodicity>",
				attr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+attr("Resource", "Цена", "xs:decimal")),
			"files/" + mod: module}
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
	q := func(body string) string {
		return "Процедура П() Экспорт\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ " + body + "\");\n\tЗапрос.Выполнить();\n" +
			"КонецПроцедуры\n"
	}
	old := q("З.Контрагент.ИНН ИЗ Документ.Заказ КАК З")
	draft := old + q("З.Контрагент.ИНН, З.Контрагент.Наименование, З.Контрагент.Ссылка.ИНН, З.Ссылка.Контрагент.ИНН, "+
		"З.Контрагент.ИННН, З.Ссылка.Контрагент.Вкус, З.Составной.Что, З.Дата.Год, З.Контрагент.ИНН.Длина "+
		"ИЗ Документ.Заказ КАК З") +
		q("Т.Номенклатура.Артикул, Т.Номенклатура.Цвет, Т.Ссылка.Номер, Т.Ссылка.Вес ИЗ Документ.Заказ.Товары КАК Т") +
		q("Н.Родитель.Артикул, Н.Родитель.Родитель.Вкус ИЗ Справочник.Номенклатура КАК Н") +
		q("Ц.Номенклатура.Артикул, Ц.Номенклатура.Вес ИЗ РегистрСведений.Цены.СрезПоследних КАК Ц")
	got, err := draftQueries(open(old), open(draft), map[string]string{mod: draft})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, x := range got {
		_, e, _ := strings.Cut(strings.TrimPrefix(x, mod+":"), ": ")
		texts = append(texts, e)
	}
	want := []string{"Поле не найдено «З.Контрагент.ИННН» (Catalog.Контрагенты)",
		"Поле не найдено «З.Ссылка.Контрагент.Вкус» (Catalog.Контрагенты)",
		"Поле не найдено «Т.Номенклатура.Цвет» (Catalog.Номенклатура)",
		"Поле не найдено «Т.Ссылка.Вес» (Document.Заказ)",
		"Поле не найдено «Н.Родитель.Родитель.Вкус» (Catalog.Номенклатура)",
		"Поле не найдено «Ц.Номенклатура.Вес» (Catalog.Номенклатура)"}
	if strings.Join(texts, "\n") != strings.Join(want, "\n") {
		t.Errorf("запросы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Временные таблицы пакета: колонка, которой нет у помещённой раньше таблицы, – «Поле не найдено»; имена колонок без
// псевдонима – как у 1С (последнее звено, склейка звеньев, имя параметра, поле агрегата, ПолеПредставление), ПолеN у
// выражения; «*», шаблон (колонки подставляет СтрЗаменить или раскомментирует код), таблица из другого литерала, после УНИЧТОЖИТЬ и после запроса, который не
// разобрался, – не судим.
func TestModuleQueryTemps(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	none := func(string, string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		return nil, nil, nil
	}
	table := func(_, name string) (string, bool) { return name, true }
	metas := func(string, string) (*meta.Meta, *py.Dict[string, string]) { return nil, nil }
	lit := func(text string) string { return "Т = \"" + text + "\";\n" }
	text := lit("ВЫБРАТЬ Д.Ссылка, Д.Контрагент.ИНН, Д.Сумма КАК Итог, СУММА(Д.Сумма) ПОМЕСТИТЬ ВТ ИЗ Документ.Д КАК Д;"+
		"ВЫБРАТЬ ВТ.Ссылка, ВТ.ИНН, ВТ.КонтрагентИНН, ВТ.Итог, ВТ.Поле4, ВТ.Сумма, ВТ.Цена ИЗ ВТ КАК ВТ") +
		lit("ВЫБРАТЬ * ПОМЕСТИТЬ ВЗ ИЗ Документ.Д КАК Д; ВЫБРАТЬ ВЗ.Что ИЗ ВЗ КАК ВЗ") +
		lit("ВЫБРАТЬ ВТ.Что ИЗ ВТ КАК ВТ") +
		lit("ВЫБРАТЬ Д.Ссылка ПОМЕСТИТЬ ВТ ИЗ Документ.Д КАК Д; УНИЧТОЖИТЬ ВТ; ВЫБРАТЬ ВТ.Что ИЗ ВТ КАК ВТ") +
		lit("ВЫБРАТЬ Д.Ссылка ПОМЕСТИТЬ ВТ ИЗ Документ.Д КАК Д; ВЫБРАТЬ ИЗ ГДЕ; ВЫБРАТЬ ВТ.Что ИЗ ВТ КАК ВТ") +
		lit("ВЫБРАТЬ Д.Ссылка ПОМЕСТИТЬ ВТ ИЗ Документ.Д КАК Д ОБЪЕДИНИТЬ ВСЕ ВЫБРАТЬ Д.Дата ИЗ Документ.Д КАК Д;"+
			"ВЫБРАТЬ ВТ.Ссылка, ВТ.Дата, ВТ.Вкус ИЗ ВТ КАК ВТ ГДЕ ВТ.Ссылка В (ВЫБРАТЬ Х.Цвет ИЗ ВТ КАК Х)") +
		lit("ВЫБРАТЬ &Организация, СУММА(Д.Количество) ПОМЕСТИТЬ ВТ2 ИЗ Документ.Д КАК Д;"+
			"ВЫБРАТЬ ВТ2.Организация, ВТ2.Количество, ВТ2.Нет ИЗ ВТ2 КАК ВТ2") +
		lit("ВЫБРАТЬ &Поля ПОМЕСТИТЬ ВТ3 ИЗ Документ.Д КАК Д; ВЫБРАТЬ ВТ3.Что ИЗ ВТ3 КАК ВТ3") +
		lit("ВЫБРАТЬ\n\t|//%Склад% КАК Склад,\n\t|ПРЕДСТАВЛЕНИЕ(Д.Этап), Д.Ссылка ПОМЕСТИТЬ ВТ4 ИЗ Документ.Д КАК Д;"+
			"\n\t|ВЫБРАТЬ ВТ4.Склад, ВТ4.ЭтапПредставление, ВТ4.Цех ИЗ ВТ4 КАК ВТ4") +
		"Т = СтрЗаменить(Т, \"&Поля\", П);\n"
	var got []string
	for _, e := range moduleQueryErrs(text, qConf{none, table, metas, func(string, string) map[string]bool { return nil }, nil, nil, nil, nil, nil, nil, false}) {
		got = append(got, strconv.Itoa(e.line)+": "+e.text)
	}
	want := []string{"1: Поле не найдено «ВТ.Цена» (временная таблица ВТ)",
		"6: Поле не найдено «ВТ.Вкус» (временная таблица ВТ)",
		"6: Поле не найдено «Х.Цвет» (временная таблица ВТ)",
		"7: Поле не найдено «ВТ2.Нет» (временная таблица ВТ2)",
		"9: Поле не найдено «ВТ4.Цех» (временная таблица ВТ4)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("временные таблицы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// ЗНАЧЕНИЕ(): значения перечисления и предопределённого элемента, которых нет, – «Значение не найдено» (и в параметрах
// виртуальной таблицы); объекта нет – «Таблица не найдена»; ПустаяСсылка, справочник без Predefined.xml и системные
// перечисления – не судим. В коде – то же у «Перечисления.Вид.Значение» («Справочники...») и литерала
// ПредопределенноеЗначение, объект менеджера («Справочники.Нет», «Метаданные.Документы.Нет») – «Объект не найден»,
// имя типа строкой (Тип, ОписаниеТипов: ссылка, объект, запись регистра, английское имя), объекта которого нет, – «Тип
// не определен», склейку и типы платформы – не судим;
// и внутри #Если (в процедуре и вокруг неё) – тоже; метод менеджера, «Метаданные.Перечисления.Вид.Свойство»,
// менеджер-переменная, комментарий, строка и начало склейки аргумента – не значения.
func TestDraftQueriesValues(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	head := `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">`
	obj := func(kind, name, props, kids string) string {
		return head + `<` + kind + ` uuid="1"><Properties><Name>` + name + `</Name>` + props + `</Properties>` +
			`<ChildObjects>` + kids + `</ChildObjects></` + kind + `></MetaDataObject>`
	}
	val := func(name string) string {
		return `<EnumValue uuid="2"><Properties><Name>` + name + `</Name></Properties></EnumValue>`
	}
	field := func(tag, name, typ string) string {
		return `<` + tag + ` uuid="3"><Properties><Name>` + name + `</Name><Type><v8:Type>` + typ + `</v8:Type></Type>` +
			`</Properties></` + tag + `>`
	}
	open := func(module string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Enum.статусы": "Статусы", ` +
				`"Catalog.валюты": "Валюты", "Catalog.склады": "Склады", "InformationRegister.цены": "Цены"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>М</CommonModule>\n" +
				"\t<Enum>Статусы</Enum>\n\t<Catalog>Валюты</Catalog>\n\t<Catalog>Склады</Catalog>\n" +
				"\t<InformationRegister>Цены</InformationRegister>\n</ChildObjects></Configuration>",
			"files/src/cf/Enums/Статусы.xml":   obj("Enum", "Статусы", "", val("Новый")+val("Закрыт")),
			"files/src/cf/Catalogs/Валюты.xml": obj("Catalog", "Валюты", "", ""),
			"files/src/cf/Catalogs/Валюты/Ext/Predefined.xml": `<PredefinedData><Item id="1"><Name>Рубль</Name>` +
				`<Code>643</Code></Item></PredefinedData>`,
			"files/src/cf/Catalogs/Склады.xml": obj("Catalog", "Склады", "", ""),
			"files/src/cf/InformationRegisters/Цены.xml": obj("InformationRegister", "Цены",
				"<InformationRegisterPeriodicity>Day</InformationRegisterPeriodicity>",
				field("Dimension", "Валюта", "cfg:CatalogRef.Валюты")+field("Resource", "Цена", "xs:decimal")),
			"files/" + mod: module}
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
	q := func(body string) string {
		return "Процедура П() Экспорт\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ " + body + "\");\n\tЗапрос.Выполнить();\n" +
			"КонецПроцедуры\n"
	}
	old := q("Вл.Код ИЗ Справочник.Валюты КАК Вл")
	draft := old + q("ЗНАЧЕНИЕ(Перечисление.Статусы.Новый), ЗНАЧЕНИЕ(Перечисление.Статусы.Удален), "+
		"ЗНАЧЕНИЕ(Перечисление.Статусы.ПустаяСсылка), ЗНАЧЕНИЕ(Справочник.Валюты.Рубль), "+
		"ЗНАЧЕНИЕ(Справочник.Валюты.Доллар), ЗНАЧЕНИЕ(Справочник.Склады.Основной), ЗНАЧЕНИЕ(Перечисление.Нет.Х), "+
		"ЗНАЧЕНИЕ(ВидДвиженияНакопления.Приход) ИЗ Справочник.Валюты КАК Вл ГДЕ Вл.Ссылка <> ЗНАЧЕНИЕ(Справочник.Валюты.Евро)") +
		q("Ц.Цена ИЗ РегистрСведений.Цены.СрезПоследних(, Валюта = ЗНАЧЕНИЕ(Справочник.Валюты.Юань)) КАК Ц") +
		"Процедура К()\n\tА = Перечисления.Статусы.Новый; Б = Перечисления.Статусы.Удален;\n" +
		"\tВ = Перечисления.Статусы.ПустаяСсылка(); Г = Справочники.Валюты.Доллар.Код; Д = Справочники.Склады.Основной;\n" +
		"\tЕ = Перечисления.Нет.Х; Ж = ПредопределенноеЗначение(\"Перечисление.Статусы.Удален2\");\n" +
		"\tЗ = Метаданные.Перечисления.Статусы.ЗначенияПеречисления; // И = Перечисления.Статусы.Комментарий;\n" +
		"\tК = \"Перечисления.Статусы.ВСтроке\"; Л = Перечисления.Статусы.Получить(0);\n" +
		"\tМ = ПредопределенноеЗначение(\"Справочник.Валюты.Рубль\");\n" +
		"\tН = ПредопределенноеЗначение(\"Перечисление.Статусы.Удален\" + Суффикс);\n" +
		"\tТ1 = Тип(\"СправочникСсылка.Валюты\"); Т2 = Тип(\"СправочникСсылка.НетСпр\"); Т3 = Тип(\"Строка\");\n" +
		"\tЕсли ТипЗнч(Т1) = Тип(\"ДокументОбъект.НетДок\") Или Т1 = Тип(\"СправочникСсылка.\" + Имя) Тогда КонецЕсли;\n" +
		"\tТ4 = Новый ОписаниеТипов(\"СправочникСсылка.Склады, ПеречислениеСсылка.НетПер\", , Новый КвалификаторыСтроки(10));\n" +
		"\tТ5 = Тип(\"CatalogRef.NoCat\"); Т6 = Тип(\"РегистрСведенийНаборЗаписей.Цены\"); Т7 = Тип(\"РегистрСведенийЗапись.НетРег\");\n" +
		"\tТ8 = \"Тип(\"\"СправочникСсылка.ВСтроке\"\")\"; // Т9 = Тип(\"СправочникСсылка.ВКомментарии\");\n" +
		"\tДокументы = Новый Массив; Документы.Добавить(1); О = Справочники.НетТакого.НайтиПоКоду(\"1\");\n" +
		"\tП = Метаданные.Документы.НетДока; Р = РегистрыСведений.Цены.СоздатьНаборЗаписей();\n" +
		"#Если Клиент Тогда\n\tС = Справочники.НаКлиенте;\n#КонецЕсли\nКонецПроцедуры\n" +
		"#Если ТолстыйКлиентОбычноеПриложение Тогда\nПроцедура Т()\n\tУ = Перечисления.Статусы.Обычное;\n" +
		"КонецПроцедуры\n#КонецЕсли\n"
	got, err := draftQueries(open(old), open(draft), map[string]string{mod: draft})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, x := range got {
		_, e, _ := strings.Cut(strings.TrimPrefix(x, mod+":"), ": ")
		texts = append(texts, e)
	}
	want := []string{"Значение не найдено «Перечисление.Статусы.Удален» (ЗНАЧЕНИЕ)",
		"Значение не найдено «Справочник.Валюты.Доллар» (ЗНАЧЕНИЕ)",
		"Таблица не найдена «Перечисление.Нет.Х» (ЗНАЧЕНИЕ)",
		"Значение не найдено «Справочник.Валюты.Евро» (ЗНАЧЕНИЕ)",
		"Значение не найдено «Справочник.Валюты.Юань» (ЗНАЧЕНИЕ)",
		"Значение не найдено «Перечисление.Статусы.Удален2» (ПредопределенноеЗначение)",
		"Тип не определен (СправочникСсылка.НетСпр)", "Тип не определен (ДокументОбъект.НетДок)",
		"Тип не определен (ПеречислениеСсылка.НетПер) (ОписаниеТипов)", "Тип не определен (CatalogRef.NoCat)",
		"Тип не определен (РегистрСведенийЗапись.НетРег)",
		"Значение не найдено «Перечисления.Статусы.Удален»", "Значение не найдено «Справочники.Валюты.Доллар»",
		"Объект не найден «Перечисления.Нет»", "Объект не найден «Справочники.НетТакого»",
		"Объект не найден «Метаданные.Документы.НетДока»", "Объект не найден «Справочники.НаКлиенте»",
		"Значение не найдено «Перечисления.Статусы.Обычное»"}
	if strings.Join(texts, "\n") != strings.Join(want, "\n") {
		t.Errorf("запросы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Имя формы строкой (ОткрытьФорму, ПолучитьФорму, английское имя): формы нет у объекта – «Формы нет», объекта или
// общей формы нет – «Объект не найден»; форма расширения, стандартная форма («Вид.Объект.ФормаСписка») объекта, который
// есть, склейка, метод менеджера, второй аргумент, внешняя обработка и строка вне вызова – не судим. Правка убрала форму
// из объекта – модуль вне правки, который её открывает, – тоже.
func TestDraftQueriesForms(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/М/Ext/Module.bsl"
	obj := func(kind, name, kids string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><` + kind + ` uuid="1"><Properties><Name>` + name +
			`</Name></Properties><ChildObjects>` + kids + `</ChildObjects></` + kind + `></MetaDataObject>`
	}
	openWith := func(module, cat string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `["Р"]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.валюты": "Валюты", ` +
				`"DataProcessor.загрузка": "Загрузка", "CommonForm.вопрос": "Вопрос"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>М</CommonModule>\n" +
				"\t<Catalog>Валюты</Catalog>\n\t<DataProcessor>Загрузка</DataProcessor>\n\t<CommonForm>Вопрос</CommonForm>\n" +
				"</ChildObjects></Configuration>",
			"files/src/cf/Catalogs/Валюты.xml":         cat,
			"files/src/cf/DataProcessors/Загрузка.xml": obj("DataProcessor", "Загрузка", "<Form>Форма</Form>"),
			"files/src/cf/CommonForms/Вопрос.xml":      obj("CommonForm", "Вопрос", ""),
			"files/src/cfe/Р/Configuration.xml":        "<Configuration><ChildObjects><Catalog>Валюты</Catalog></ChildObjects></Configuration>",
			"files/src/cfe/Р/Catalogs/Валюты.xml":      obj("Catalog", "Валюты", "<Form>ФормаКурсов</Form>"),
			"files/" + mod: module}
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
	full := obj("Catalog", "Валюты", "<Form>ФормаЭлемента</Form>")
	open := func(module string) *source.Repo { return openWith(module, full) }
	old := "Процедура П() Экспорт\n\tОткрытьФорму(\"Справочник.Валюты.Форма.ФормаЭлемента\");\nКонецПроцедуры\n"
	draft := old + "Процедура К()\n" +
		"\tОткрытьФорму(\"Справочник.Валюты.Форма.ФормаЭлемента\", Новый Структура(\"Ключ\", Ссылка));\n" +
		"\tФ = ПолучитьФорму(\"Справочник.Валюты.Форма.ФормаКурсов\"); Г = ОткрытьФорму(\"Справочник.Валюты.ФормаСписка\");\n" +
		"\tОткрытьФорму(\"Справочник.Валюты.Форма.ФормаВыбораНет\", , ЭтаФорма);\n" +
		"\tОткрытьФормуМодально(\"Обработка.Загрузка.Форма.Нет\"); OpenForm(\"Catalog.Валюты.Form.ФОРМАЭЛЕМЕНТА\");\n" +
		"\tОткрытьФорму(\"Справочник.НетСпр.ФормаОбъекта\"); ОткрытьФорму(\"Документ.НетДок.Форма.ФормаДокумента\");\n" +
		"\tОткрытьФорму(\"ОбщаяФорма.Вопрос\"); ОткрытьФорму(\"ОбщаяФорма.НетФормы\"); GetForm(\"CommonForm.NoForm\");\n" +
		"\tОткрытьФорму(\"Справочник.Валюты.Форма.\" + Имя); Справочники.Валюты.ПолучитьФорму(\"Форма.Нет\");\n" +
		"\tОткрытьФорму(Имя, \"Справочник.Нет.Форма.Х\"); ОткрытьФорму(\"ВнешняяОбработка.Х.Форма.Нет\");\n" +
		"\tА = \"Справочник.Валюты.Форма.Нет2\"; // ОткрытьФорму(\"ОбщаяФорма.ВКомментарии\");\nКонецПроцедуры\n"
	got, err := draftQueries(open(old), open(draft), map[string]string{mod: draft})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		mod + ":7: Формы нет «Справочник.Валюты.Форма.ФормаВыбораНет» (ОткрытьФорму): ни у объекта, ни в расширениях – " +
			"1С её не откроет",
		mod + ":8: Формы нет «Обработка.Загрузка.Форма.Нет» (ОткрытьФормуМодально): ни у объекта, ни в расширениях – " +
			"1С её не откроет",
		mod + ":9: Объект не найден «Справочник.НетСпр.ФормаОбъекта» (ОткрытьФорму)",
		mod + ":9: Объект не найден «Документ.НетДок.Форма.ФормаДокумента» (ОткрытьФорму)",
		mod + ":10: Объект не найден «ОбщаяФорма.НетФормы» (ОткрытьФорму)",
		mod + ":10: Объект не найден «CommonForm.NoForm» (GetForm)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("формы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// правка – только XML справочника: форму убрали, общий модуль вне правки её открывает
	const cat = "src/cf/Catalogs/Валюты.xml"
	cut := obj("Catalog", "Валюты", "")
	got, err = draftQueries(openWith(old, full), openWith(old, cut), map[string]string{cat: cut})
	if err != nil {
		t.Fatal(err)
	}
	w := mod + ":2: Формы нет «Справочник.Валюты.Форма.ФормаЭлемента» (ОткрытьФорму): ни у объекта, ни в расширениях – " +
		"1С её не откроет" + qOthersMark
	if strings.Join(got, "\n") != w {
		t.Errorf("форму убрали:\n%s\nнужно:\n%s", strings.Join(got, "\n"), w)
	}
}

// Начало пути «Х.Поле», которого нет среди псевдонимов и полей источников запроса (проба 1С 11.11), – «Поле не
// найдено»: псевдоним переименовали, псевдоним колонки, нет псевдонима в ПО. Псевдоним внешнего запроса во вложенном,
// поле источника в начале пути, полное имя таблицы, запрос с источником-параметром, часть без ИЗ, текст с «{...}»,
// кусок склейки и запрос, который процедура отдаёт (шаблон), – не судим.
func TestModuleQueryAliases(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	own := py.NewDict[string, bool]()
	for _, n := range []string{"ссылка", "код", "наименование"} {
		own.Set(n, true)
	}
	names := func(string, string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		return own, map[string]bool{}, map[string]map[string]bool{}
	}
	table := func(_, name string) (string, bool) { return name, true }
	metas := func(string, string) (*meta.Meta, *py.Dict[string, string]) { return nil, nil }
	lit := func(text string) string {
		return "Процедура П()\n\tЗапрос = Новый Запрос;\n\tЗапрос.Текст = \"" + text + "\";\nКонецПроцедуры\n"
	}
	text := lit("ВЫБРАТЬ Х.Код КАК К ИЗ Справочник.Т КАК Т") +
		lit("ВЫБРАТЬ Т.Код КАК К ИЗ Справочник.Т КАК Т ГДЕ Т.Ссылка В (ВЫБРАТЬ Б.Ссылка ИЗ Справочник.Т КАК Б ГДЕ Б.Код = Т.Код)") +
		lit("ВЫБРАТЬ Ссылка.Код КАК К ИЗ Справочник.Т КАК Т") +
		lit("ВЫБРАТЬ Т.Ссылка КАК Вал, Вал.Код КАК К ИЗ Справочник.Т КАК Т") +
		lit("ВЫБРАТЬ Справочник.Т.Код КАК К ИЗ Справочник.Т") +
		lit("ВЫБРАТЬ Х.Код КАК К ИЗ &Таб КАК Б") +
		lit("ВЫБРАТЬ Т.Код КАК К ИЗ Справочник.Т КАК Т ЛЕВОЕ СОЕДИНЕНИЕ Справочник.Т КАК Б ПО Б.Ссылка = Х.Ссылка") +
		lit("ВЫБРАТЬ П.А КАК А ИЗ (ВЫБРАТЬ Т.Код КАК А ИЗ Справочник.Т КАК Т) КАК П ГДЕ Т.Код = 1") +
		lit("ВЫБРАТЬ 1 КАК А ПОМЕСТИТЬ ВТ;\n\t|ВЫБРАТЬ ВТ.А КАК А") + // без ИЗ путь называет таблицу
		lit("ВЫБРАТЬ Т.Код КАК К, Б.Код КАК Б ИЗ Справочник.Т КАК Т {ЛЕВОЕ СОЕДИНЕНИЕ Справочник.Т КАК Б ПО ИСТИНА}") +
		"Процедура Р()\n\tЗапрос = Новый Запрос;\n\tЗапрос.Текст = \"ВЫБРАТЬ Х.Код КАК К ИЗ \" + Имя + \" КАК Т\";\nКонецПроцедуры\n" +
		"Функция Ф()\n\tЗапрос = Новый Запрос;\n\tЗапрос.Текст = \"ВЫБРАТЬ Х.Код КАК К ИЗ Справочник.Т КАК Т\";\n\tВозврат Запрос;\nКонецФункции\n"
	var got []string
	for _, e := range moduleQueryErrs(text, qConf{names, table, metas, func(string, string) map[string]bool { return nil }, nil, nil, nil, nil, nil, nil, false}) {
		got = append(got, strconv.Itoa(e.line)+": "+e.text)
	}
	want := []string{"3: Поле не найдено «Х.Код» (в запросе нет таблицы и поля «Х»)",
		"15: Поле не найдено «Вал.Код» (в запросе нет таблицы и поля «Вал»)",
		"27: Поле не найдено «Х.Ссылка» (в запросе нет таблицы и поля «Х»)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("псевдонимы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
