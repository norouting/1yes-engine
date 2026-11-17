// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Отчёт на данных базы клиента (только Go, base.Ext; conform/EXT.md): POST /api/flow/compose с want: "request" – что
// прочитать в базе клиента за период (источники и поля – по запросам отчёта и метаданным, не по данным страницы), с
// base_data – лист на записях базы без кеша. Синтетика – «Выработка» extRepo с отбором варианта по товару и
// исполнителю (сотрудник – персональные данные) и измерением «Аналитика» составного типа: товар или сотрудник (О5).
package service

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
)

// rrFilterSettings – отбор варианта: товар (пользовательская настройка) и исполнитель.
const rrFilterSettings = `<dcsset:filter>` +
	`<dcsset:item xsi:type="dcsset:FilterItemComparison"><dcsset:use>false</dcsset:use>` +
	`<dcsset:left xsi:type="dcscor:Field">Товар</dcsset:left><dcsset:comparisonType>Equal</dcsset:comparisonType>` +
	`<dcsset:userSettingID>6c2a0b1e-0000-4000-8000-0000000000a1</dcsset:userSettingID></dcsset:item>` +
	`<dcsset:item xsi:type="dcsset:FilterItemComparison"><dcsset:use>false</dcsset:use>` +
	`<dcsset:left xsi:type="dcscor:Field">Исполнитель</dcsset:left><dcsset:comparisonType>Equal</dcsset:comparisonType>` +
	`<dcsset:userSettingID>6c2a0b1e-0000-4000-8000-0000000000a2</dcsset:userSettingID></dcsset:item>` +
	`</dcsset:filter>`

type rrEnv struct {
	s      *Server
	repo   *source.Repo
	mu     sync.Mutex
	writes []string
}

// rrServer – сервис extServer, у конфигурации – отчёт «ВыработкаОтбор» (схема «Выработки» с отбором варианта); файлы
// кеша и правда пишутся (writes – куда).
func rrServer(t *testing.T, ext bool) *rrEnv {
	t.Helper()
	e := &rrEnv{s: extServer(t, ext, "e5e5e5e5e5e5e5e5e5e5", nil, nil)}
	r, err := e.s.Open("ext-repo")
	if err != nil {
		t.Fatal(err)
	}
	e.repo = r
	dir := filepath.Join(r.Cache, "files", "src", "cf")
	put := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "Configuration.xml"))
	if err != nil {
		t.Fatal(err)
	}
	put("Configuration.xml", strings.Replace(string(cfg), "<Report>Выработка</Report>",
		"<Report>Выработка</Report><Report>ВыработкаОтбор</Report>", 1))
	put("Reports/ВыработкаОтбор.xml", extObj("Report", "ВыработкаОтбор", "Выработка с отбором",
		"<DefaultForm>Report.ВыработкаОтбор.Form.ФормаОтчета</DefaultForm>"+
			"<MainDataCompositionSchema>Report.ВыработкаОтбор.Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
		"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"))
	put("Reports/ВыработкаОтбор/Forms/ФормаОтчета/Ext/Form.xml", strings.ReplaceAll(extForm, "Выработка", "ВыработкаОтбор"))
	schema := strings.Replace(extSchema(), "</dcsset:selection>", "</dcsset:selection>"+rrFilterSettings, 1)
	schema = strings.Replace(schema, "Обороты.Товар КАК Товар,", "Обороты.Товар КАК Товар,\n\tОбороты.Аналитика КАК Аналитика,", 1)
	schema = strings.Replace(schema, "\tОбороты.Товар,\n", "\tОбороты.Товар,\n\tОбороты.Аналитика,\n", 1)
	put("Reports/ВыработкаОтбор/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml", schema)
	// измерение составного типа: товар или сотрудник – среди вариантов есть люди (О5)
	mixed := func(uid string) string {
		return `<Dimension uuid="00000000-0000-0000-0000-0000000009` + uid + `"><Properties><Name>Аналитика</Name><Type>` +
			`<v8:Type>cfg:CatalogRef.Товары</v8:Type><v8:Type>cfg:CatalogRef.Сотрудники</v8:Type></Type></Properties></Dimension>`
	}
	put("AccumulationRegisters/ТоварыНаСкладе.xml", extObj("AccumulationRegister", "ТоварыНаСкладе", "Товары на складе",
		"<RegisterType>Balance</RegisterType>", extAttr("Dimension", "Товар", "cfg:CatalogRef.Товары")+mixed("a1")+
			extAttr("Resource", "Количество", "xs:decimal")))
	put("AccumulationRegisters/ТоварыКОтбору.xml", extObj("AccumulationRegister", "ТоварыКОтбору", "Товары к отбору",
		"<RegisterType>Balance</RegisterType>", extAttr("Dimension", "Товар", "cfg:CatalogRef.Товары")+mixed("a2")+
			extAttr("Resource", "Отобрано", "xs:decimal")))
	r.Write = func(p string, data []byte) error {
		e.mu.Lock()
		e.writes = append(e.writes, filepath.ToSlash(p))
		e.mu.Unlock()
		return source.WriteAtomic(p, data)
	}
	return e
}

func (e *rrEnv) mark() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.writes)
}

func (e *rrEnv) since(from int, part string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, p := range e.writes[from:] {
		if strings.Contains(p, part) {
			out = append(out, p)
		}
	}
	return out
}

func (e *rrEnv) post(t *testing.T, body canon.Obj) (int, string) {
	t.Helper()
	return flPost(t, e.s, "/api/flow/compose", body)
}

var rrPeriod = canon.O("from", "2026-10-01", "to", "2026-10-31")

func rrBody(kv ...any) canon.Obj {
	return canon.O(append([]any{"repo", "ext-repo", "object", "Отчет.ВыработкаОтбор", "date", "2026-10-28"}, kv...)...)
}

func (e *rrEnv) request(t *testing.T, kv ...any) canon.Obj {
	t.Helper()
	code, got := e.post(t, rrBody(append([]any{"want", "request"}, kv...)...))
	v, _ := canon.ParsePy(got)
	dr, _ := extField(v, "data_request").(canon.Obj)
	if code != 200 || dr == nil {
		t.Fatalf("want: request: %d %s", code, got)
	}
	return dr
}

func rrRows(dr canon.Obj) map[string]canon.Obj {
	out := map[string]canon.Obj{}
	for _, r := range asList(extField(dr, "rows")) {
		out[extField(r, "key").(string)] = r.(canon.Obj)
	}
	return out
}

// Без base.Ext want и base_data – чужие поля тела: ответ байт в байт как без них.
func TestReportRequestOffAsPython(t *testing.T) {
	e := rrServer(t, false)
	_, plain := e.post(t, rrBody())
	for _, kv := range [][]any{{"want", "request", "base_data", canon.O("period", rrPeriod)},
		{"base_data", canon.O("at", "2026-10-29T10:00:00Z", "period", rrPeriod), "records", canon.Obj{}},
		{"want", "plan"}} {
		if code, got := e.post(t, rrBody(kv...)); code != 200 || got != plain {
			t.Errorf("%v: %d\n%.300s\n---\n%.300s", kv, code, got, plain)
		}
	}
}

// want: "request": источники отчёта – регистры за период по «Период», документы-регистраторы по «Дата», справочники, на
// которые ссылаются поля, – по ссылкам (by), без периода; справочник людей – строкой без read, поле целиком
// персонального типа не читается, поле составного типа с людьми – читается с отметкой mask (О5); поле отбора – список
// справочника; предел – 1000; id – sha256 строк; от данных страницы запрос не зависит.
func TestReportRequest(t *testing.T) {
	e := rrServer(t, true)
	dr := e.request(t, "base_data", canon.O("period", rrPeriod))
	rows := rrRows(dr)
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range rows {
			if !yield(k) {
				return
			}
		}
	})
	want := []string{"list:Справочник.Товары", "records:Документ.Перемещение", "records:Документ.Приход",
		"records:РегистрНакопления.ТоварыКОтбору", "records:РегистрНакопления.ТоварыНаСкладе",
		"records:Справочник.Сотрудники", "records:Справочник.Товары"}
	if !slices.Equal(keys, want) {
		t.Fatalf("строки: %v\nждали %v", keys, want)
	}
	if got := bpJSON(extField(dr, "target")); got != `{"kind": "report", "object": "Отчет.ВыработкаОтбор", `+
		`"period": {"from": "2026-10-01", "to": "2026-10-31"}}` {
		t.Errorf("target: %s", got)
	}
	reg := extField(rows["records:РегистрНакопления.ТоварыНаСкладе"], "read")
	if got := bpJSON(extField(reg, "period")); got != `{"field": "Период", "from": "2026-10-01T00:00:00", `+
		`"to": "2026-10-31T23:59:59"}` {
		t.Errorf("регистр – за период по «Период»: %s", got)
	}
	if k := extField(reg, "kind"); k != "reg" || extField(reg, "virtual") != nil {
		t.Errorf("регистр – записи таблицы регистра: %s", bpJSON(reg))
	}
	if fs := asList(extField(reg, "fields")); !slices.Contains(fs, any("Регистратор")) ||
		!slices.Contains(fs, any("Товар")) || !slices.Contains(fs, any("Количество")) ||
		!slices.Contains(fs, any("Аналитика")) {
		t.Errorf("поля регистра, которые читает отчёт: %v", fs)
	}
	// О5: составное поле с людьми – читается, ссылка на человека скрыта (mask); регистр – не персональный
	if got := bpJSON(extField(reg, "mask")); got != `["Аналитика"]` ||
		extField(rows["records:РегистрНакопления.ТоварыНаСкладе"], "section") != meta.SectionSensitive {
		t.Errorf("составное поле с людьми – в mask: %s", bpJSON(rows["records:РегистрНакопления.ТоварыНаСкладе"]))
	}
	if m := extField(extField(rows["records:Документ.Приход"], "read"), "mask"); m != nil {
		t.Errorf("у документа составных полей с людьми нет: %s", bpJSON(m))
	}
	doc := extField(rows["records:Документ.Приход"], "read")
	if got := bpJSON(extField(doc, "period")); got != `{"field": "Дата", "from": "2026-10-01T00:00:00", `+
		`"to": "2026-10-31T23:59:59"}` || extField(doc, "kind") != "records" {
		t.Errorf("документ – за период по «Дата»: %s", bpJSON(doc))
	}
	cat := extField(rows["records:Справочник.Товары"], "read")
	if extField(cat, "period") != nil || bpJSON(extField(cat, "by")) != `[{"field": "Товар", "key": `+
		`"records:РегистрНакопления.ТоварыНаСкладе"}, {"field": "Аналитика", "key": "records:РегистрНакопления.ТоварыНаСкладе"}, `+
		`{"field": "Товар", "key": "records:РегистрНакопления.ТоварыКОтбору"}, {"field": "Аналитика", "key": `+
		`"records:РегистрНакопления.ТоварыКОтбору"}]` {
		t.Errorf("справочник – по ссылкам прочитанных, без периода: %s", bpJSON(cat))
	}
	if got := bpJSON(extField(cat, "fields")); got != `["Наименование"]` {
		t.Errorf("справочник по ссылке – наименование: %s", got)
	}
	// И9: сотрудники – не читаются, поля только со ссылкой на них (Ответственный, Исполнитель) – тоже
	p := rows["records:Справочник.Сотрудники"]
	if extField(p, "section") != meta.SectionPersonal || extField(p, "read") != nil {
		t.Errorf("сотрудники – персональные, без read: %s", bpJSON(p))
	}
	for k, r := range rows {
		s := bpJSON(extField(r, "read"))
		if strings.Contains(s, "Ответственный") || strings.Contains(s, "Исполнитель") {
			t.Errorf("%s: персональное поле в чтении: %s", k, s)
		}
		if strings.HasPrefix(k, "records:") && extField(r, "read") != nil && extField(extField(r, "read"), "limit") != int64(1000) {
			t.Errorf("%s: предел 1000: %s", k, s)
		}
		if strings.HasPrefix(k, "records:") && extField(r, "section") != meta.SectionSensitive &&
			k != "records:Справочник.Сотрудники" {
			t.Errorf("%s: раздел «Чувствительные»: %s", k, bpJSON(r))
		}
	}
	// поле отбора: товар есть у регистров; исполнитель (сотрудник) – персональный, отбора по нему нет
	list := rows["list:Справочник.Товары"]
	if got := bpJSON(extField(list, "read")); got != `{"kind": "list", "limit": 50, "obj": "Справочник.Товары"}` {
		t.Errorf("список товаров: %s", got)
	}
	if got := bpJSON(extField(list, "filter_fields")); got != `[{"name": "Товар", "title": "Товар"}]` {
		t.Errorf("поля отбора: %s", got)
	}
	// id – sha256 строк; запрос не зависит от данных страницы (records, settings) и тот же на пустой базе
	var canonRows []canon.Obj
	for _, r := range asList(extField(dr, "rows")) {
		canonRows = append(canonRows, r.(canon.Obj))
	}
	if extField(dr, "id") != meta.RequestID(canonRows) {
		t.Errorf("id – sha256 строк: %v", extField(dr, "id"))
	}
	again := e.request(t, "records", extSample(), "settings", canon.O("Период", "01.09.2026 - 30.09.2026"),
		"base_data", canon.O("period", rrPeriod))
	if bpJSON(again) != bpJSON(dr) {
		t.Errorf("с данными примера – другой запрос:\n%s\n---\n%s", bpJSON(again), bpJSON(dr))
	}
	other := e.request(t, "base_data", canon.O("period", canon.O("from", "2026-09-01", "to", "2026-09-30")))
	if extField(other, "id") == extField(dr, "id") {
		t.Error("другой период – другой id")
	}
}

// Отбор аналитика: по полю источника с тем же именем и справочником (у документов товара нет), в target; ссылка – без
// лишних ключей; поле не из отчёта и персональное – ошибка без значений.
func TestReportRequestFilter(t *testing.T) {
	e := rrServer(t, true)
	ref := canon.O("ref", "9f8e7d6c-0000-4000-8000-00000000beef", "type", "СправочникСсылка.Товары", "title", "Стул")
	dr := e.request(t, "base_data", canon.O("period", rrPeriod, "filter", canon.O("Товар", ref)))
	rows := rrRows(dr)
	want := `{"Товар": {"ref": "9f8e7d6c-0000-4000-8000-00000000beef", "type": "СправочникСсылка.Товары"}}`
	for _, k := range []string{"records:РегистрНакопления.ТоварыНаСкладе", "records:РегистрНакопления.ТоварыКОтбору"} {
		if got := bpJSON(extField(extField(rows[k], "read"), "filter")); got != want {
			t.Errorf("%s: отбор по товару: %s", k, got)
		}
	}
	for _, k := range []string{"records:Документ.Приход", "records:Справочник.Товары"} {
		if f := extField(extField(rows[k], "read"), "filter"); f != nil {
			t.Errorf("%s: поля товара нет – отбора нет: %s", k, bpJSON(f))
		}
	}
	if got := bpJSON(extField(extField(dr, "target"), "filter")); got != want {
		t.Errorf("target.filter: %s", got)
	}
	in := e.request(t, "base_data", canon.O("period", rrPeriod, "filter", canon.O("товар", canon.O("in", []any{ref}))))
	if got := bpJSON(extField(extField(rrRows(in)["records:РегистрНакопления.ТоварыНаСкладе"], "read"), "filter")); got !=
		`{"Товар": {"in": [{"ref": "9f8e7d6c-0000-4000-8000-00000000beef", "type": "СправочникСсылка.Товары"}]}}` {
		t.Errorf("отбор списком: %s", got)
	}
	secret := canon.O("ref", "секрет-ссылка-777", "title", "Секретный товар")
	for _, f := range []canon.Obj{canon.O("Исполнитель", secret), canon.O("Склад", secret),
		canon.O("Товар", "секрет-строка-777"), canon.O("Товар", canon.O("in", []any{}))} {
		code, got := e.post(t, rrBody("want", "request", "base_data", canon.O("period", rrPeriod, "filter", f)))
		if code != 400 || !strings.Contains(got, "base_data.filter") || strings.Contains(got, "секрет") ||
			strings.Contains(got, "Секрет") {
			t.Errorf("%s: %d %s", bpJSON(f), code, got)
		}
	}
}

// С base_data лист – тот же, что без него, и подпись за период; итог ядра не берётся с диска (даже готовый) и не
// кладётся на диск, лента не остаётся в памяти процесса.
func TestReportComposeBaseData(t *testing.T) {
	e := rrServer(t, true)
	body := rrBody("records", extSample())
	code, plain := e.post(t, body)
	all := e.since(0, "/_viz/compose_")
	if code != 200 || len(all) != 1 {
		t.Fatalf("без base_data итог ядра – в кеше на диске: %d %v", code, all)
	}
	// подменённый итог на диске: без base_data его берут, с base_data – нет
	if err := os.WriteFile(all[0], []byte(`{"compose": {}, "notes": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetCaches()
	from := e.mark()
	bd := canon.O("at", "2026-10-29T10:00:00Z", "infobase", "Склад (рабочая)", "period", rrPeriod)
	code, got := e.post(t, append(append(canon.Obj{}, body...), canon.KV{K: "base_data", V: bd}))
	v, _ := canon.ParsePy(got)
	o, _ := v.(canon.Obj)
	if code != 200 || extField(o, "base_label") != "по данным вашей базы за 01.10.2026 – 31.10.2026" {
		t.Fatalf("подпись: %d %.300s", code, got)
	}
	var bare canon.Obj
	for _, kv := range o {
		if kv.K != "base_label" {
			bare = append(bare, kv)
		}
	}
	if string(canon.PyDumps(bare, false)) != plain {
		t.Errorf("с base_data – другой лист (или итог с диска):\n%.400s\n---\n%.400s", canon.PyDumps(bare, false), plain)
	}
	if !strings.Contains(plain, "Иванов") {
		t.Errorf("лист на данных примера: %.300s", plain)
	}
	if w := e.since(from, ""); len(w) != 0 {
		t.Errorf("с base_data на диск ничего не пишется: %v", w)
	}
	// без периода – подпись на дату чтения
	code, got = e.post(t, append(append(canon.Obj{}, body...), canon.KV{K: "base_data",
		V: canon.O("at", "2026-10-29T10:00:00Z")}))
	if v, _ := canon.ParsePy(got); code != 200 || extField(v, "base_label") != "по данным вашей базы на 29.10.2026" {
		t.Errorf("подпись без периода: %d %.200s", code, got)
	}
	// лист на данных базы не лёг и в память процесса: без base_data – подмена с диска (иначе – лента из памяти)
	if _, again := e.post(t, body); again == plain {
		t.Error("без base_data – не подмена с диска: лента с base_data осталась в памяти (или проверка выше ничего " +
			"не доказывает)")
	}
}

// Тексты ошибок и журнал – без значений base_data; ошибка сборки листа на данных базы – текстом без данных.
func TestReportNoBaseDataInErrors(t *testing.T) {
	e := rrServer(t, true)
	var log bytes.Buffer
	e.s.Log = &log
	secret := canon.O("at", "Тайное время", "infobase", "Тайная база", "period", canon.O("from", "секрет-1", "to", "секрет-2"))
	cases := []canon.Obj{
		rrBody("want", "request", "base_data", secret),
		rrBody("want", "request", "base_data", canon.O("infobase", "Тайная база")),
		rrBody("base_data", secret),
		rrBody("want", "request", "base_data", canon.O("period", canon.O("from", "2026-10-31", "to", "2026-10-01"))),
		rrBody("base_data", "Тайная строка"),
		canon.O("repo", "ext-repo", "object", "Отчет.ТайныйОтчет", "records", extSample(),
			"base_data", canon.O("infobase", "Тайная база", "period", rrPeriod)),
	}
	for _, c := range cases {
		code, got := e.post(t, c)
		if code < 400 {
			t.Errorf("%s: ошибка: %d %s", bpJSON(c), code, got)
		}
		for _, bad := range []string{"Тайн", "секрет", "Иванов"} {
			if strings.Contains(got, bad) {
				t.Errorf("в тексте ошибки – данные тела: %s", got)
			}
		}
	}
	// ошибка сборки листа на данных базы – текстом без подробностей (в них могли бы быть значения записей)
	if code, got := e.post(t, cases[len(cases)-1]); code != 400 || !strings.Contains(got, "текст ошибки скрыт") {
		t.Errorf("ошибка сборки на данных базы: %d %s", code, got)
	}
	if code, got := e.post(t, rrBody("want", "request", "base_data", canon.O("period", rrPeriod))); code != 200 {
		t.Errorf("запрос без ошибки: %d %.200s", code, got)
	}
	for _, bad := range []string{"Тайн", "секрет", "ВыработкаОтбор"} {
		if strings.Contains(log.String(), bad) {
			t.Errorf("в журнале – данные тела: %s", log.String())
		}
	}
	// открытый экземпляр и «Заполнить примером» данных базы не берут
	e.s.Only = "flow-forms"
	if code, got := e.post(t, rrBody("want", "request", "base_data", canon.O("period", rrPeriod))); code != 400 {
		t.Errorf("открытый экземпляр: %d %.200s", code, got)
	}
	e.s.Only = ""
	if code, got := flPost(t, e.s, "/api/flow/compose/fill", rrBody("base_data", canon.O("period", rrPeriod))); code != 400 ||
		!strings.Contains(got, "Заполнить примером") {
		t.Errorf("«Заполнить примером» с base_data: %d %.200s", code, got)
	}
}
