// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы 1Yes.Flow (только Go, base.Ext; conform/EXT.md): без документа – список документов (docs:); с
// выбранным документом – пути от документа к значениям строк профиля слоя и записи регистров «пустой базы» с отбором
// путями от документа; персональные данные – без read; значений базы и выбранного документа в строках нет.
package viz

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
)

const frNS = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
	`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
	`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" version="2.21"`

func frAttr(tag, name, typ string) string {
	return `<` + tag + `><Properties><Name>` + name + `</Name><Type><v8:Type>` + typ + `</v8:Type></Type></Properties></` +
		tag + `>`
}

func frTS(name, cols string) string {
	return `<TabularSection><Properties><Name>` + name + `</Name></Properties><ChildObjects>` + cols +
		`</ChildObjects></TabularSection>`
}

func frObj(kind, name, syn, props, children string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + frNS + `><` + kind + `><Properties><Name>` +
		name + `</Name><Synonym><v8:item><v8:lang>ru</v8:lang><v8:content>` + syn + `</v8:content></v8:item></Synonym>` +
		props + `</Properties><ChildObjects>` + children + `</ChildObjects></` + kind + `></MetaDataObject>`
}

// frRepo – склад: проводимый заказ (склад, ответственный-пользователь, товары, контактная информация), акт без
// проведения; регистры остатков, оборотов, цен (периодический) и контактов физлиц (измерение – физлицо).
func frRepo(t *testing.T) *source.Repo {
	t.Helper()
	files := map[string]string{
		"Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + frNS +
			`><Configuration><Properties><Name>Склад4</Name><Version>4.1</Version></Properties></Configuration></MetaDataObject>`,
		"Documents/Заказ.xml": frObj("Document", "Заказ", "Заказ товаров", "<Posting>Allow</Posting>",
			frAttr("Attribute", "Склад", "cfg:CatalogRef.Склады")+
				frAttr("Attribute", "Ответственный", "cfg:CatalogRef.Пользователи")+
				frAttr("Attribute", "Комментарий", "xs:string")+
				frTS("Товары", frAttr("Attribute", "Номенклатура", "cfg:CatalogRef.Номенклатура")+
					frAttr("Attribute", "Количество", "xs:decimal"))+
				frTS("КонтактнаяИнформация", frAttr("Attribute", "Склад", "cfg:CatalogRef.Склады"))),
		"Documents/Акт.xml": frObj("Document", "Акт", "Акт", "<Posting>Deny</Posting>",
			frAttr("Attribute", "Склад", "cfg:CatalogRef.Склады")),
		"Catalogs/Склады.xml": frObj("Catalog", "Склады", "Склады", "",
			frAttr("Attribute", "Адрес", "xs:string")+frAttr("Attribute", "Кладовщик", "cfg:CatalogRef.ФизическиеЛица")+
				frTS("КонтактнаяИнформация", frAttr("Attribute", "Представление", "xs:string"))),
		"Catalogs/Номенклатура.xml": frObj("Catalog", "Номенклатура", "Номенклатура", "",
			frAttr("Attribute", "ТипНоменклатуры", "cfg:EnumRef.ТипыНоменклатуры")),
		"Catalogs/ФизическиеЛица.xml": frObj("Catalog", "ФизическиеЛица", "Физические лица", "", ""),
		"AccumulationRegisters/ТоварыНаСкладах.xml": frObj("AccumulationRegister", "ТоварыНаСкладах", "Товары на складах",
			"<RegisterType>Balance</RegisterType>", frAttr("Dimension", "Склад", "cfg:CatalogRef.Склады")+
				frAttr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+
				frAttr("Dimension", "Серия", "cfg:CatalogRef.Серии")+frAttr("Resource", "Количество", "xs:decimal")),
		"AccumulationRegisters/Продажи.xml": frObj("AccumulationRegister", "Продажи", "Продажи",
			"<RegisterType>Turnovers</RegisterType>", frAttr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+
				frAttr("Resource", "Сумма", "xs:decimal")),
		"InformationRegisters/Цены.xml": frObj("InformationRegister", "Цены", "Цены",
			"<InformationRegisterPeriodicity>Day</InformationRegisterPeriodicity>",
			frAttr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+frAttr("Resource", "Цена", "xs:decimal")),
		"InformationRegisters/КонтактыФизлиц.xml": frObj("InformationRegister", "КонтактыФизлиц", "Контакты физлиц",
			"<InformationRegisterPeriodicity>Nonperiodical</InformationRegisterPeriodicity>",
			frAttr("Dimension", "ФизЛицо", "cfg:CatalogRef.ФизическиеЛица")+frAttr("Resource", "Телефон", "xs:string")),
	}
	cache := filepath.Join(t.TempDir(), "fr-repo", "fr00000001")
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", "cf", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("fr-repo", "fr00000001", "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url == source.Templatize+"/code-search" {
			return 200, []byte(`{"commit_sha": "fr00000001", "total": 0, "matches": []}`), nil
		}
		return 0, nil, &source.SourceError{Msg: "без сети: " + url}
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	return r
}

// frLayer – слой «Провести» заказа: строки профиля всех видов и запись регистра, которая читает склад и номенклатуру.
func frLayer() D {
	row := func(kv ...any) D { return newD(kv...) }
	prof := []any{
		row("id", "Document.Заказ.Attribute.Склад", "name", "Склад", "kind", "attribute", "title", "Склад",
			"type", "filled", "value", "заполнено", "filled", true),
		row("id", "Document.Заказ.Attribute.Ответственный", "name", "Ответственный", "kind", "attribute",
			"title", "Ответственный", "type", "filled", "value", "заполнено", "section", "input"),
		row("id", "Document.Заказ.TabularSection.Товары", "name", "Товары", "kind", "tabular", "title", "Товары",
			"type", "rows", "value", "есть строка"),
		row("id", "Document.Заказ.TabularSection.Товары.Attribute.Номенклатура", "name", "Товары.Номенклатура",
			"kind", "column", "title", "Номенклатура", "type", "filled", "value", "заполнено", "section", "data"),
		row("id", "Document.Заказ.Attribute.Дата", "name", "Дата", "kind", "attribute", "title", "Дата", "type", "date",
			"value", "заполнено", "section", "input"),
		row("id", "Catalog.Склады.Attribute.Адрес", "name", "Справочник.Склады.Адрес", "kind", "base",
			"title", "Склады: Адрес", "type", "filled", "value", "не заполнено", "section", "data",
			"by", newD("title", "Обработка проведения", "assumed",
				[]any{"таблица:РегистрСведений.Цены", "таблица:Справочник.Склады"})),
		row("id", "Catalog.Номенклатура.Attribute.ТипНоменклатуры", "name", "Справочник.Номенклатура.ТипНоменклатуры",
			"kind", "base", "title", "Номенклатура: Тип номенклатуры", "type", "enum", "value", "не заполнено",
			"section", "data"),
		row("id", "Catalog.Склады.Attribute.Кладовщик", "name", "Справочник.Склады.Кладовщик", "kind", "base",
			"title", "Склады: Кладовщик", "type", "filled", "value", "не заполнено", "section", "data"),
		row("id", "Catalog.Склады.TabularSection.КонтактнаяИнформация", "name", "Справочник.Склады.КонтактнаяИнформация",
			"kind", "base", "title", "Склады: Контактная информация", "type", "rows", "value", "нет строк"),
		row("id", "Document.Заказ#assume.1", "name", "МодульОбъекта:12", "kind", "assume", "title", "Есть резерв",
			"type", "bool", "value", "нет", "section", "logic"),
		row("id", "FunctionalOption.ВестиСклады", "name", "ВестиСклады", "kind", "option", "title", "Вести склады",
			"type", "bool", "value", "да"),
		row("id", "Document.Заказ.Attribute.ТаблицаФормы", "name", "ТаблицаФормы", "kind", "attribute",
			"title", "Таблица формы", "type", "filled", "value", "заполнено", "section", "input"),
	}
	recs := []any{newD("register", "РегистрНакопления.ТоварыНаСкладах", "written", false,
		"reads", []any{[]any{"Document.Заказ.Attribute.Склад", "@when"},
			[]any{"Document.Заказ.TabularSection.Товары.Attribute.Номенклатура", "Номенклатура"}})}
	return newD("run", "post", "profile", prof, "diagram", newD("records", recs))
}

var frTables = [][2]string{{"РегистрНакопления.ТоварыНаСкладах", "РегистрНакопления.ТоварыНаСкладах"},
	{"РегистрНакопления.Продажи", "РегистрНакопления.ТоварыНаСкладах"},
	{"РегистрСведений.КонтактыФизлиц", "РегистрНакопления.ТоварыНаСкладах"}}

func frJSON(v any) string { return string(canon.PyDumps(ToObj(v), true)) }

func frRows(t *testing.T, dr D) map[string]D {
	t.Helper()
	out := map[string]D{}
	for _, r := range jlist(jget(dr, "rows")) {
		out[pyStr(jget(r, "key"))] = r.(D)
	}
	return out
}

func frRead(t *testing.T, rows map[string]D, key string) D {
	t.Helper()
	r, ok := rows[key]
	if !ok {
		t.Fatalf("нет строки %s", key)
	}
	rd, _ := jget(r, "read").(D)
	if rd == nil {
		t.Fatalf("%s: нет read: %s", key, frJSON(r))
	}
	return rd
}

// Без выбранного документа – одна строка: список документов базы клиента для выбора; объект – физлица: только подпись.
func TestFlowRequestDocs(t *testing.T) {
	repo := frRepo(t)
	dr, err := FlowRequest(repo, "Документ.Заказ", nil, nil, nil, meta.ReqOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if got := frJSON(jget(dr, "target")); got != `{"kind": "flow", "object": "Документ.Заказ"}` {
		t.Errorf("target: %s", got)
	}
	if !pyEq(jget(dr, "v"), int64(1)) || frJSON(jget(dr, "config")) != `{"name": "Склад4", "version": "4.1"}` ||
		!isStr(jget(dr, "repo"), "fr-repo") || len(pyStr(jget(dr, "id"))) != 64 {
		t.Errorf("шапка: %s", frJSON(dr))
	}
	rows := frRows(t, dr)
	if len(rows) != 1 {
		t.Fatalf("строки: %s", frJSON(dr))
	}
	r := rows["docs:Документ.Заказ"]
	if frJSON(jget(r, "read")) != `{"kind": "docs", "limit": 50, "obj": "Документ.Заказ"}` ||
		!isStr(jget(r, "section"), "sensitive") || !isStr(jget(r, "type"), "rows") ||
		!isStr(jget(r, "label"), "Заказ товаров") {
		t.Errorf("docs: %s", frJSON(r))
	}
	// сценарий страницы и профиль на запрос без документа не влияют: его строит метаданные
	if dr2, _ := FlowRequest(repo, "Document.Заказ", nil, frLayer(), frTables, meta.ReqOpts{}); jget(dr2, "id") != jget(dr, "id") {
		t.Errorf("id зависит от слоя: %s %s", jget(dr2, "id"), jget(dr, "id"))
	}
	p, err := FlowRequest(repo, "Справочник.ФизическиеЛица", nil, nil, nil, meta.ReqOpts{})
	if err != nil {
		t.Fatal(err)
	}
	pr := frRows(t, p)["docs:Справочник.ФизическиеЛица"]
	if pr == nil || jget(pr, "read") != nil || !isStr(jget(pr, "section"), "personal") {
		t.Errorf("физлица – без read: %s", frJSON(p))
	}
}

// С выбранным документом: значения документа – путём от него (реквизит, строка табличной части, реквизит объекта
// базы через поле документа его типа); регистры «пустой базы» – с отбором путями от документа; персональное – без read.
func TestFlowRequestDocument(t *testing.T) {
	repo := frRepo(t)
	doc := newD("ref", "8c0b6f2e-0000-4000-8000-000000000017", "title", "Заказ товаров 0000-000017 от 01.10.2026")
	dr, err := FlowRequest(repo, "Документ.Заказ", doc, frLayer(), frTables, meta.ReqOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if got := frJSON(jget(jget(dr, "target"), "document")); got !=
		`{"ref": "8c0b6f2e-0000-4000-8000-000000000017", "title": "Заказ товаров 0000-000017 от 01.10.2026"}` {
		t.Errorf("target.document: %s", got)
	}
	rows := frRows(t, dr)
	root := `{"doc": "Документ.Заказ"}`
	paths := map[string]string{
		"doc:Склад":  `["Склад"]`,
		"doc:Дата":   `["Дата"]`,
		"doc:Товары": `["Товары", "НомерСтроки"]`,
		"doc:Товары.Номенклатура":                 `["Товары", "Номенклатура"]`,
		"doc:Склад.Адрес":                         `["Склад", "Адрес"]`,
		"doc:Товары.Номенклатура.ТипНоменклатуры": `["Товары", "Номенклатура", "ТипНоменклатуры"]`,
	}
	for key, path := range paths {
		rd := frRead(t, rows, key)
		if !isStr(jget(rd, "kind"), "path") || frJSON(jget(rd, "root")) != root || frJSON(jget(rd, "path")) != path {
			t.Errorf("%s: путь от документа %s, а не %s", key, path, frJSON(rd))
		}
		if !isStr(jget(rows[key], "section"), "sensitive") {
			t.Errorf("%s: значения документа – чувствительные: %s", key, frJSON(rows[key]))
		}
		// строк табличной части – одна, как в сценарии
		if inTS := strings.HasPrefix(path, `["Товары"`); inTS != pyEq(jget(rd, "limit"), int64(1)) {
			t.Errorf("%s: limit %v", key, jget(rd, "limit"))
		}
	}
	types := map[string]string{"doc:Склад": "ref", "doc:Дата": "date", "doc:Товары": "rows",
		"doc:Склад.Адрес": "str", "doc:Товары.Номенклатура.ТипНоменклатуры": "enum"}
	for key, typ := range types {
		if !isStr(jget(rows[key], "type"), typ) {
			t.Errorf("%s: type %v, а не %s", key, jget(rows[key], "type"), typ)
		}
	}
	// строка – к какой строке профиля: страница кладёт прочитанное в set
	if got := frJSON(jget(rows["doc:Склад.Адрес"], "flow")); got !=
		`{"id": "Catalog.Склады.Attribute.Адрес", "kind": "base", "name": "Справочник.Склады.Адрес"}` {
		t.Errorf("flow: %s", got)
	}
	if got := frJSON(jget(rows["doc:Склад"], "where")); got != `[{"affects": 1, "place": "Товары на складах"}]` {
		t.Errorf("where склада – запись регистра, которая его читает: %s", got)
	}
	if got := frJSON(jget(rows["doc:Склад"], "now")); got != `{"source": "assumed", "value": "заполнено"}` {
		t.Errorf("now: %s", got)
	}
	if !isStr(jget(jget(rows["doc:Дата"], "now"), "source"), "example") {
		t.Errorf("ввод пользователя в сценарии – пример: %s", frJSON(rows["doc:Дата"]))
	}
	// персональные данные: ответственный-пользователь, кладовщик-физлицо – подписью, без чтения
	for _, key := range []string{"doc:Ответственный", "doc:Склад.Кладовщик"} {
		r := rows[key]
		if r == nil || jget(r, "read") != nil || !isStr(jget(r, "section"), "personal") {
			t.Errorf("%s – персональные данные без read: %v", key, frJSON(r))
		}
	}
	// не адресовать путём от документа: табличная часть объекта базы, предположение, реквизит формы; опция – строкой
	// fo: (О7), а не путём
	for key := range rows {
		if key == "fo:ВестиСклады" {
			continue
		}
		for _, bad := range []string{"КонтактнаяИнформация", "МодульОбъекта", "ВестиСклады", "ТаблицаФормы", "Справочник."} {
			if strings.Contains(key, bad) {
				t.Errorf("лишняя строка %s", key)
			}
		}
	}

	reg := frRead(t, rows, "records:РегистрНакопления.ТоварыНаСкладах")
	if !isStr(jget(reg, "kind"), "reg") || !isStr(jget(reg, "virtual"), "Остатки") ||
		!isStr(jget(reg, "obj"), "РегистрНакопления.ТоварыНаСкладах") || !pyEq(jget(reg, "limit"), int64(1)) ||
		frJSON(jget(reg, "fields")) != `["Склад", "Номенклатура", "Серия", "Количество"]` {
		t.Errorf("остатки: %s", frJSON(reg))
	}
	// отбор: значения измерений – путями от документа (того же типа поле), не литералами; без такого поля – без отбора
	filter := jget(reg, "filter").(D)
	if got := frJSON(filter); got != `{"Номенклатура": {"path": ["Товары", "Номенклатура"]}, "Склад": {"path": ["Склад"]}}` {
		t.Errorf("отбор: %s", got)
	}
	for k, v := range filter.All() {
		d, ok := v.(D)
		if !ok || d.Len() != 1 || !d.Has("path") {
			t.Errorf("отбор %s – литерал, а не путь: %s", k, frJSON(v))
		}
	}
	if got := frJSON(jget(rows["records:РегистрНакопления.ТоварыНаСкладах"], "flow")); got !=
		`{"id": "AccumulationRegister.ТоварыНаСкладах", "kind": "table", "name": "РегистрНакопления.ТоварыНаСкладах"}` {
		t.Errorf("flow регистра – id как у need.missing: %s", got)
	}
	if !isStr(jget(frRead(t, rows, "records:РегистрНакопления.Продажи"), "virtual"), "Обороты") {
		t.Errorf("оборотный регистр – обороты: %s", frJSON(rows["records:РегистрНакопления.Продажи"]))
	}
	// регистр из сброса значения строки профиля (by.assumed); периодический – срез последних
	prices := frRead(t, rows, "records:РегистрСведений.Цены")
	if !isStr(jget(prices, "virtual"), "СрезПоследних") ||
		frJSON(jget(rows["records:РегистрСведений.Цены"], "where")) != `[{"affects": 1, "place": "Склады: Адрес"}]` {
		t.Errorf("цены: %s", frJSON(rows["records:РегистрСведений.Цены"]))
	}
	if r := rows["records:РегистрСведений.КонтактыФизлиц"]; r == nil || jget(r, "read") != nil ||
		!isStr(jget(r, "section"), "personal") {
		t.Errorf("регистр с измерением-физлицом – без read: %v", frJSON(r))
	}

	// в строках нет выбранного документа: только в target; другой документ того же вида – тот же запрос (id)
	if s := frJSON(jget(dr, "rows")); strings.Contains(s, "8c0b6f2e") || strings.Contains(s, "0000-000017") {
		t.Errorf("документ в строках: %s", s)
	}
	other, _ := FlowRequest(repo, "Документ.Заказ", newD("ref", "11111111-0000-4000-8000-000000000001", "title", "Другой"),
		frLayer(), frTables, meta.ReqOpts{})
	if jget(other, "id") != jget(dr, "id") {
		t.Errorf("id зависит от документа")
	}
	if fewer, _ := FlowRequest(repo, "Документ.Заказ", doc, frLayer(), frTables[:1], meta.ReqOpts{}); jget(fewer, "id") == jget(dr, "id") {
		t.Errorf("другой состав строк – тот же id")
	}
}

// Регистры «пустой базы» сценария – только незаписанных движений и только регистры (не справочники, не реквизиты).
func TestAssumedTables(t *testing.T) {
	sc := newD("movements", []any{
		newD("register", "РегистрНакопления.ТоварыНаСкладах", "written", false, "assumed",
			[]any{"таблица:РегистрНакопления.Продажи", "таблица:Справочник.Склады", "таблица:Справочник.Склады.Товары",
				"Справочник.Склады.Адрес", "таблица:InformationRegister.Цены"}),
		newD("register", "РегистрНакопления.Продажи", "written", true, "assumed", []any{"таблица:РегистрСведений.Цены"}),
		newD("register", "РегистрСведений.Цены", "written", nil, "assumed", []any{"таблица:РегистрСведений.Цены"}),
	})
	got := AssumedTables(sc)
	want := [][2]string{{"РегистрНакопления.Продажи", "РегистрНакопления.ТоварыНаСкладах"},
		{"РегистрСведений.Цены", "РегистрНакопления.ТоварыНаСкладах"}}
	if !slices.Equal(got, want) {
		t.Errorf("AssumedTables: %v", got)
	}
	if AssumedTables(nil) != nil {
		t.Error("без сценария – пусто")
	}
}

// Сценарий запроса – по метаданным: проводимый документ – «Провести», иначе «Записать».
func TestFlowRequestRun(t *testing.T) {
	repo := frRepo(t)
	for ref, want := range map[string]string{"Документ.Заказ": "post", "Документ.Акт": "write",
		"Справочник.Склады": "write"} {
		if got, err := FlowRequestRun(repo, ref); err != nil || got != want {
			t.Errorf("%s: %s %v, а не %s", ref, got, err, want)
		}
	}
}

// frRepoFO – frRepo с опциями «ВестиСклады» и «ВестиПартии» в составе конфигурации.
func frRepoFO(t *testing.T) *source.Repo {
	t.Helper()
	r := frRepo(t)
	cfg := `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + frNS + `><Configuration><Properties>` +
		`<Name>Склад4</Name><Version>4.1</Version></Properties><ChildObjects><FunctionalOption>ВестиСклады</FunctionalOption>` +
		`<FunctionalOption>ВестиПартии</FunctionalOption></ChildObjects></Configuration></MetaDataObject>`
	if err := os.WriteFile(filepath.Join(r.Cache, "files", "src", "cf", "Configuration.xml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

// О7: опция, от которой зависит проведение (строка профиля «опция»), – строкой fo: всегда; прочитанная раньше
// (base_data.keys) – с refresh. О6: all_options – и остальные опции конфигурации (где пусто), и без документа; опция
// проведения – одной строкой.
func TestFlowRequestOptions(t *testing.T) {
	repo := frRepoFO(t)
	doc := newD("ref", "8c0b6f2e-0000-4000-8000-000000000017", "title", "Заказ")
	dr, err := FlowRequest(repo, "Документ.Заказ", doc, frLayer(), frTables, meta.ReqOpts{})
	if err != nil {
		t.Fatal(err)
	}
	rows := frRows(t, dr)
	if got := frJSON(rows["fo:ВестиСклады"]); got != `{"key": "fo:ВестиСклады", "label": "Вести склады", "now": `+
		`{"source": "assumed", "value": true}, "read": {"kind": "fo", "name": "ВестиСклады"}, "section": "options", `+
		`"type": "bool", "where": []}` {
		t.Errorf("опция проведения: %s", got)
	}
	if _, ok := rows["fo:ВестиПартии"]; ok {
		t.Error("без all_options – только опции, от которых зависит проведение")
	}
	re, _ := FlowRequest(repo, "Документ.Заказ", doc, frLayer(), frTables,
		meta.ReqOpts{Keys: map[string]bool{"fo:ВестиСклады": true, "doc:Склад": true}})
	rr := frRows(t, re)
	if !pyEq(jget(rr["fo:ВестиСклады"], "refresh"), true) {
		t.Errorf("прочитанная раньше опция – обновление: %s", frJSON(rr["fo:ВестиСклады"]))
	}
	if jget(rr["doc:Склад"], "refresh") != nil || rr["doc:Склад"] == nil {
		t.Errorf("refresh – только у опций, остальное как было: %s", frJSON(rr["doc:Склад"]))
	}
	all, _ := FlowRequest(repo, "Документ.Заказ", doc, frLayer(), frTables, meta.ReqOpts{AllOptions: true})
	ar := frRows(t, all)
	if frJSON(ar["fo:ВестиСклады"]) != frJSON(rows["fo:ВестиСклады"]) || len(ar) != len(rows)+1 {
		t.Errorf("all_options: опция проведения – той же строкой, одна новая: %d → %d", len(rows), len(ar))
	}
	if got := frJSON(ar["fo:ВестиПартии"]); got != `{"key": "fo:ВестиПартии", "label": "Вести партии", "now": `+
		`{"source": "не задана", "value": null}, "read": {"kind": "fo", "name": "ВестиПартии"}, "section": "options", `+
		`"type": "bool", "where": []}` {
		t.Errorf("опция, от которой проведение не зависит: %s", got)
	}
	nodoc, _ := FlowRequest(repo, "Документ.Заказ", nil, nil, nil, meta.ReqOpts{AllOptions: true})
	var keys []string
	for _, r := range jlist(jget(nodoc, "rows")) {
		keys = append(keys, pyStr(jget(r, "key")))
	}
	if got := strings.Join(keys, ","); got != "docs:Документ.Заказ,fo:ВестиСклады,fo:ВестиПартии" {
		t.Errorf("без документа с all_options: %s", got)
	}
	plain, _ := FlowRequest(repo, "Документ.Заказ", nil, nil, nil, meta.ReqOpts{})
	if len(jlist(jget(plain, "rows"))) != 1 {
		t.Errorf("без документа и all_options – одна строка списка: %s", frJSON(plain))
	}
}
