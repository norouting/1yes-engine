// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Функциональные опции и параметры отчёта в запросе данных базы и на листе (только Go, base.Ext; conform/EXT.md;
// О6, О7, О10 06-report-scenario.md): all_options – все опции конфигурации в запросе мастера, Flow и отчёта; опция,
// которая меняет форму, проведение или лист, – в запросе всегда, прочитанная раньше – с refresh; set.fo у отчёта –
// опции профиля в ветках кода; params – параметры отчёта для панели, их значения в settings – на листе.
package service

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

// ofPut – файл синтетики rel (от корня выгрузки) в кеше repo.
func ofPut(t *testing.T, r *source.Repo, rel, text string) {
	t.Helper()
	p := filepath.Join(r.Cache, "files", "src", "cf", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ofAddFO – опции names (хранятся в булевых константах того же имени) и children – в составе конфигурации repo.
func ofAddFO(t *testing.T, r *source.Repo, children string, names ...string) {
	t.Helper()
	p := filepath.Join(r.Cache, "files", "src", "cf", "Configuration.xml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	add := children
	for _, n := range names {
		add += "<FunctionalOption>" + n + "</FunctionalOption><Constant>" + n + "</Constant>"
		ofPut(t, r, "FunctionalOptions/"+n+".xml", extObj("FunctionalOption", n, source.Humanize(n),
			"<Location>Constant."+n+"</Location>", ""))
		ofPut(t, r, "Constants/"+n+".xml", bpTyped("Constant", n, "xs:boolean"))
	}
	ofPut(t, r, "Configuration.xml", strings.Replace(string(b), "<ChildObjects>", "<ChildObjects>"+add, 1))
}

// ofRows – строки запроса данных по ключу.
func ofRows(dr any) map[string]canon.Obj {
	out := map[string]canon.Obj{}
	for _, r := range asList(extField(dr, "rows")) {
		out[extField(r, "key").(string)] = r.(canon.Obj)
	}
	return out
}

// ofObj – строки по ключу – объектом canon (по порядку ключей).
func ofObj(m map[string]canon.Obj) canon.Obj {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := canon.Obj{}
	for _, k := range keys {
		out = append(out, canon.KV{K: k, V: m[k]})
	}
	return out
}

// Мастер: опции, которые читает код формы, – в запросе всегда (и снимок инфобазы профиля конфигурации, и опция из
// base_data.keys – обновлением), ответ аналитика – нет; all_options – и опция, которую форма не читает (где пусто), без
// request – ответ как без флага.
func TestOptionsWizard(t *testing.T) {
	s, repo := bpServer(t, true)
	ofAddFO(t, repo, "", "ВестиПартии", "ВестиСерии", "ВестиСклады")
	rows := bpRows(t, bpBuild(t, s, "request", true))
	for _, k := range []string{"fo:ВестиПартии", "fo:ВестиСерии"} {
		if extField(rows[k], "section") != "options" || bpJSON(extField(rows[k], "read")) !=
			bpJSON(canon.O("kind", "fo", "name", strings.TrimPrefix(k, "fo:"))) {
			t.Errorf("%s – опция формы: %s", k, bpJSON(rows[k]))
		}
	}
	if _, ok := rows["fo:ВестиСклады"]; ok {
		t.Error("без all_options – только опции, которые читает форма")
	}
	all := bpRows(t, bpBuild(t, s, "request", true, "all_options", true))
	if got := bpJSON(all["fo:ВестиСклады"]); got != `{"key": "fo:ВестиСклады", "label": "Вести склады", "now": `+
		`{"source": "не задана", "value": null}, "read": {"kind": "fo", "name": "ВестиСклады"}, "section": "options", `+
		`"type": "bool", "where": []}` {
		t.Errorf("all_options: опция, которую форма не читает: %s", got)
	}
	if bpJSON(all["fo:ВестиПартии"]) != bpJSON(rows["fo:ВестиПартии"]) || len(all) != len(rows)+1 {
		t.Errorf("all_options: опция формы – той же строкой, новая – одна: %d → %d", len(rows), len(all))
	}
	re := bpRows(t, bpBuild(t, s, "request", true, "all_options", true, "profile", canon.O("fo:ВестиПартии", true,
		"fo:ВестиСклады", true, "const:ИспользоватьАдреса", true), "base_data", canon.O("at", "2026-10-29",
		"keys", []any{"fo:ВестиПартии", "fo:ВестиСклады", "const:ИспользоватьАдреса"})))
	for _, k := range []string{"fo:ВестиПартии", "fo:ВестиСклады"} {
		if extField(re[k], "refresh") != true {
			t.Errorf("%s из базы – обновлением: %s", k, bpJSON(re[k]))
		}
	}
	if extField(re["fo:ВестиСерии"], "refresh") != nil {
		t.Errorf("не из base_data.keys – без refresh: %s", bpJSON(re["fo:ВестиСерии"]))
	}
	if _, ok := re["const:ИспользоватьАдреса"]; ok {
		t.Error("ключ base_data.keys не опции – по-прежнему не спрашивается")
	}
	ans := bpRows(t, bpBuild(t, s, "request", true, "answers", canon.O("fo:ВестиПартии", false)))
	if _, ok := ans["fo:ВестиПартии"]; ok {
		t.Error("опция – ответ аналитика: не значение базы, в запросе её нет")
	}
	if plain, got := bpStable(bpBuild(t, s)), bpStable(bpBuild(t, s, "all_options", true)); got != plain {
		t.Errorf("all_options без request меняет ответ:\n%.300s\n---\n%.300s", got, plain)
	}
}

// ofFlowModule – проведение заказа под опцией «ВестиСклады».
const ofFlowModule = `Процедура ОбработкаПроведения(Отказ, Режим)
	Если ПолучитьФункциональнуюОпцию("ВестиСклады") Тогда
		Движения.ТоварыНаСкладах.Записывать = Истина;
		Движение = Движения.ТоварыНаСкладах.Добавить();
		Движение.ВидДвижения = ВидДвиженияНакопления.Расход;
		Движение.Период = Дата;
		Движение.Склад = Склад;
		Движение.Количество = Количество;
	КонецЕсли;
КонецПроцедуры
`

// Flow: опция, от которой зависит проведение, – строкой fo: в запросе по документу, прочитанная раньше – с refresh;
// all_options – все опции и без документа; all_options – не поле GET.
func TestOptionsFlow(t *testing.T) {
	e := flServer(t, true)
	ofAddFO(t, e.repo, "", "ВестиСклады", "ВестиПартии")
	ofPut(t, e.repo, "Documents/Заказ/Ext/ObjectModule.bsl", ofFlowModule)
	doc := canon.O("document", flDoc)
	rows := ofRows(flRequest(t, e, "/api/flow/logic", "date", "2026-10-01", "base_data", doc))
	fo := rows["fo:ВестиСклады"]
	if extField(fo, "section") != "options" || bpJSON(extField(fo, "read")) != `{"kind": "fo", "name": "ВестиСклады"}` ||
		extField(fo, "type") != "bool" || extField(fo, "refresh") != nil {
		t.Fatalf("опция проведения: %s; строки %v", bpJSON(fo), flKeys(flRequest(t, e, "/api/flow/logic", "date",
			"2026-10-01", "base_data", doc)))
	}
	if _, ok := rows["fo:ВестиПартии"]; ok {
		t.Error("без all_options – только опции проведения")
	}
	re := ofRows(flRequest(t, e, "/api/flow/logic", "date", "2026-10-01", "base_data", canon.O("document", flDoc,
		"keys", []any{"fo:ВестиСклады"})))
	if extField(re["fo:ВестиСклады"], "refresh") != true {
		t.Errorf("прочитанная раньше – обновлением: %s", bpJSON(re["fo:ВестиСклады"]))
	}
	nodoc := flRequest(t, e, "/api/flow/logic", "all_options", true)
	if got := strings.Join(flKeys(nodoc), ","); got != "docs:Документ.Заказ,fo:ВестиСклады,fo:ВестиПартии" {
		t.Errorf("без документа с all_options: %s", got)
	}
	if got := strings.Join(flKeys(flRequest(t, e, "/api/flow/logic")), ","); got != "docs:Документ.Заказ" {
		t.Errorf("без флага – как было: %s", got)
	}
	body := canon.O("repo", "fl-repo", "object", "Документ.Заказ", "run", "post", "date", "2026-10-01")
	_, plain := flPost(t, e.s, "/api/flow/logic", body)
	if _, got := flPost(t, e.s, "/api/flow/logic", append(append(canon.Obj{}, body...),
		canon.KV{K: "all_options", V: true})); got != plain {
		t.Errorf("all_options – не поле GET: ответ изменился")
	}
}

// ofCodeModule – строки собирает код; выключена опция «УчетВыработки» – строк нет.
const ofCodeModule = `Процедура ПриКомпоновкеРезультата(ДокументРезультат, ДанныеРасшифровки, СтандартнаяОбработка)
	СтандартнаяОбработка = Ложь;
	Запрос = Новый Запрос;
	Запрос.Текст = "ВЫБРАТЬ
	|	Обороты.Регистратор.Ответственный КАК Исполнитель,
	|	Обороты.КоличествоПриход КАК Количество
	|ИЗ
	|	РегистрНакопления.ТоварыНаСкладе.Обороты(, , Запись, ) КАК Обороты
	|ГДЕ
	|	Обороты.Регистратор ССЫЛКА Документ.Приход";
	Данные = Запрос.Выполнить().Выгрузить();
	Если Не ПолучитьФункциональнуюОпцию("УчетВыработки") Тогда
		Данные.Очистить();
	КонецЕсли;
	ВнешниеНаборыДанных = Новый Структура("Данные", Данные);
	НастройкиОтчета = КомпоновщикНастроек.ПолучитьНастройки();
	КомпоновщикМакета = Новый КомпоновщикМакетаКомпоновкиДанных;
	МакетКомпоновки = КомпоновщикМакета.Выполнить(СхемаКомпоновкиДанных, НастройкиОтчета, ДанныеРасшифровки);
	ПроцессорКомпоновки = Новый ПроцессорКомпоновкиДанных;
	ПроцессорКомпоновки.Инициализировать(МакетКомпоновки, ВнешниеНаборыДанных, ДанныеРасшифровки);
	ПроцессорВывода = Новый ПроцессорВыводаРезультатаКомпоновкиДанныхВТабличныйДокумент;
	ПроцессорВывода.УстановитьДокумент(ДокументРезультат);
	ПроцессорВывода.Вывести(ПроцессорКомпоновки);
КонецПроцедуры
`

// ofReport – отчёт name синтетики rrServer: схема schema, модуль объекта module ("" – нет).
func ofReport(t *testing.T, r *source.Repo, name, schema, module string) {
	t.Helper()
	p := filepath.Join(r.Cache, "files", "src", "cf", "Configuration.xml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	ofPut(t, r, "Configuration.xml", strings.Replace(string(b), "<Report>Выработка</Report>",
		"<Report>Выработка</Report><Report>"+name+"</Report>", 1))
	ofPut(t, r, "Reports/"+name+".xml", extObj("Report", name, name,
		"<DefaultForm>Report."+name+".Form.ФормаОтчета</DefaultForm>"+
			"<MainDataCompositionSchema>Report."+name+".Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
		"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"))
	ofPut(t, r, "Reports/"+name+"/Forms/ФормаОтчета/Ext/Form.xml", strings.ReplaceAll(extForm, "Выработка", name))
	ofPut(t, r, "Reports/"+name+"/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml", schema)
	if module != "" {
		ofPut(t, r, "Reports/"+name+"/Ext/ObjectModule.bsl", module)
	}
}

func ofPost(t *testing.T, e *rrEnv, name string, kv ...any) (int, string) {
	t.Helper()
	return e.post(t, canon.O(append([]any{"repo", "ext-repo", "object", "Отчет." + name, "date", "2026-10-28"}, kv...)...))
}

func ofSheet(t *testing.T, e *rrEnv, name string, kv ...any) string {
	t.Helper()
	code, got := ofPost(t, e, name, kv...)
	v, _ := canon.ParsePy(got)
	if code != 200 {
		t.Fatalf("%s %v: %d %.300s", name, kv, code, got)
	}
	return extTexts(extField(v, "diagram"))
}

// Отчёт: set.fo – опции профиля в ветках кода отчёта (лист другой, кеш – свой); опция, которую читает код отчёта, – в
// запросе данных всегда, прочитанная раньше – с refresh; all_options – и остальные опции; ошибки set – без значений.
func TestOptionsReport(t *testing.T) {
	e := rrServer(t, true)
	ofAddFO(t, e.repo, "", "УчетВыработки", "ВестиСклады")
	ofReport(t, e.repo, "ВыработкаОпция", extSchemaObject(), ofCodeModule)
	recs := extSample()
	plain := ofSheet(t, e, "ВыработкаОпция", "records", recs)
	if !strings.Contains(plain, "Иванов Пётр") {
		t.Fatalf("без set опция включена – строки есть: %s", plain)
	}
	if off := ofSheet(t, e, "ВыработкаОпция", "records", recs, "set", canon.O("fo", canon.O("УчетВыработки", false))); strings.Contains(off, "Иванов") {
		t.Errorf("опция профиля выключена – ветка кода без строк, а лист: %s", off)
	}
	if on := ofSheet(t, e, "ВыработкаОпция", "records", recs, "set", canon.O("fo", canon.O("УчетВыработки", true))); on != plain {
		t.Errorf("опция включена – лист как без set: %s", on)
	}
	if again := ofSheet(t, e, "ВыработкаОпция", "records", recs); again != plain {
		t.Errorf("лист с set не лёг в кеш листа без set: %s", again)
	}
	// на данных базы (base_data) – тоже
	if off := ofSheet(t, e, "ВыработкаОпция", "records", recs, "base_data", canon.O("at", "2026-10-29", "period", rrPeriod),
		"set", canon.O("fo", canon.O("УчетВыработки", false))); strings.Contains(off, "Иванов") {
		t.Errorf("лист на данных базы без опции: %s", off)
	}
	req := func(kv ...any) map[string]canon.Obj {
		t.Helper()
		code, got := ofPost(t, e, "ВыработкаОпция", append([]any{"want", "request"}, kv...)...)
		v, _ := canon.ParsePy(got)
		if code != 200 {
			t.Fatalf("want: request: %d %.300s", code, got)
		}
		return ofRows(extField(v, "data_request"))
	}
	rows := req("base_data", canon.O("period", rrPeriod))
	if got := bpJSON(rows["fo:УчетВыработки"]); got != `{"key": "fo:УчетВыработки", "label": "Учет выработки", "now": `+
		`{"source": "не задана", "value": null}, "read": {"kind": "fo", "name": "УчетВыработки"}, "section": "options", `+
		`"type": "bool", "where": [{"affects": 1, "place": "Код отчёта"}]}` {
		t.Errorf("опция кода отчёта: %s", got)
	}
	if _, ok := rows["fo:ВестиСклады"]; ok {
		t.Error("без all_options – только опции, от которых зависит лист")
	}
	re := req("all_options", true, "base_data", canon.O("period", rrPeriod, "keys", []any{"fo:УчетВыработки"}))
	if extField(re["fo:УчетВыработки"], "refresh") != true || bpJSON(extField(re["fo:ВестиСклады"], "where")) != `[]` ||
		len(re) != len(rows)+1 {
		t.Errorf("all_options и base_data.keys: %s", bpJSON(ofObj(re)))
	}
	// источники запроса от опций и set страницы не зависят
	if bpJSON(ofObj(req("base_data", canon.O("period", rrPeriod), "set", canon.O("fo", canon.O("УчетВыработки", false))))) !=
		bpJSON(ofObj(rows)) {
		t.Error("запрос зависит от set страницы")
	}
	var log bytes.Buffer
	e.s.Log = &log
	for _, set := range []any{"Тайная строка", canon.O("values", []any{}), canon.O("fo", "Тайная опция"),
		canon.O("fo", canon.O("ТайнаяОпция", "да")), canon.O("fo", canon.O("ТайнаяОпция", int64(1)))} {
		code, got := ofPost(t, e, "ВыработкаОпция", "records", recs, "set", set)
		if code != 400 || !strings.Contains(got, "set") || strings.Contains(got, "Тайн") {
			t.Errorf("set %s: %d %s", bpJSON(set), code, got)
		}
	}
	if strings.Contains(log.String(), "Тайн") {
		t.Errorf("в журнале – значения set: %s", log.String())
	}
	// без base.Ext set – чужое поле тела, как у Python
	off := rrServer(t, false)
	ofAddFO(t, off.repo, "", "УчетВыработки")
	ofReport(t, off.repo, "ВыработкаОпция", extSchemaObject(), ofCodeModule)
	_, a := ofPost(t, off, "ВыработкаОпция", "records", recs)
	if _, b := ofPost(t, off, "ВыработкаОпция", "records", recs, "set", canon.O("fo", canon.O("УчетВыработки", false))); a != b {
		t.Error("без base.Ext set меняет ответ")
	}
}

// ofParams – параметры схемы: показатель с доступными значениями (пользовательская настройка варианта), «Только
// приход» (без пользовательской настройки, «Всегда»), служебный (ограничение использования), ответственный (люди).
const ofParams = `<parameter><name>Показатель</name><title xsi:type="v8:LocalStringType"><v8:item><v8:lang>ru</v8:lang>` +
	`<v8:content>Показатель</v8:content></v8:item></title><valueType><v8:Type>xs:decimal</v8:Type></valueType>` +
	`<value xsi:type="xs:decimal">1</value><useRestriction>false</useRestriction>` +
	`<availableValue><value xsi:type="xs:decimal">1</value><presentation xsi:type="v8:LocalStringType"><v8:item>` +
	`<v8:lang>ru</v8:lang><v8:content>Количество</v8:content></v8:item></presentation></availableValue>` +
	`<availableValue><value xsi:type="xs:decimal">2</value><presentation xsi:type="v8:LocalStringType"><v8:item>` +
	`<v8:lang>ru</v8:lang><v8:content>Сумма</v8:content></v8:item></presentation></availableValue><use>Always</use></parameter>` +
	`<parameter><name>ТолькоПриход</name><title xsi:type="v8:LocalStringType"><v8:item><v8:lang>ru</v8:lang>` +
	`<v8:content>Только приход</v8:content></v8:item></title><valueType><v8:Type>xs:boolean</v8:Type></valueType>` +
	`<value xsi:type="xs:boolean">false</value><useRestriction>false</useRestriction><use>Always</use></parameter>` +
	`<parameter><name>Служебный</name><valueType><v8:Type>xs:string</v8:Type></valueType>` +
	`<useRestriction>true</useRestriction></parameter>` +
	`<parameter><name>Ответственный</name><valueType><v8:Type>d5p1:CatalogRef.Сотрудники</v8:Type></valueType>` +
	`<useRestriction>false</useRestriction></parameter>`

const ofDataParams = `<dcsset:dataParameters><dcscor:item xsi:type="dcsset:SettingsParameterValue">` +
	`<dcscor:parameter>Показатель</dcscor:parameter><dcscor:value xsi:type="xs:decimal">1</dcscor:value>` +
	`<dcsset:userSettingID>6c2a0b1e-0000-4000-8000-0000000000b1</dcsset:userSettingID></dcscor:item></dcsset:dataParameters>`

// Параметры отчёта для панели (О10): параметры данных и отбор варианта, которые видит пользователь, – с видом,
// значением варианта и выбором; ссылка – списком list:; значения в settings – на листе: доступное значение
// представлением, параметр без пользовательской настройки, отбор варианта по полю ссылкой примера.
func TestReportParams(t *testing.T) {
	e := rrServer(t, true)
	schema := strings.Replace(extSchema(), "</dcsset:selection>", "</dcsset:selection>"+rrFilterSettings, 1)
	schema = strings.Replace(schema, "<settingsVariant>", ofParams+"<settingsVariant>", 1)
	schema = strings.Replace(schema, "<dcsset:settings>", "<dcsset:settings>"+ofDataParams, 1)
	ofReport(t, e.repo, "ВыработкаПараметры", schema, "")
	code, got := ofPost(t, e, "ВыработкаПараметры", "want", "request", "base_data", canon.O("period", rrPeriod))
	v, _ := canon.ParsePy(got)
	if code != 200 {
		t.Fatalf("want: request: %d %.300s", code, got)
	}
	if p := bpJSON(extField(v, "params")); p != `[{"choices": ["Количество", "Сумма"], "name": "Показатель", `+
		`"title": "Показатель", "type": "num", "value": "Количество"}, {"name": "ТолькоПриход", "title": "Только приход", `+
		`"type": "bool", "value": false}, {"choices": "list:Справочник.Товары", "name": "Товар", "title": "Товар", `+
		`"type": "ref", "use": false}]` {
		t.Errorf("params: %s", p)
	}
	if r := ofRows(extField(v, "data_request"))["list:Справочник.Товары"]; r == nil {
		t.Error("список значений ссылки – строкой list: запроса")
	}
	// лист: параметры варианта по умолчанию; значения из панели – на листе
	recs := extSample()
	recs = setObj(recs, "Справочник.Товары", []any{canon.O("fields", canon.O("Наименование", "Стул офисный")),
		canon.O("fields", canon.O("Наименование", "Стол"))})
	recs = setObj(recs, "РегистрНакопления.ТоварыНаСкладе", []any{
		canon.O("fields", canon.O("Период", "05.10.2026", "ВидДвижения", "Приход", "Товар", "Справочник.Товары №1",
			"Количество", int64(7), "Регистратор", "Документ.Приход №1")),
		canon.O("fields", canon.O("Период", "05.10.2026", "ВидДвижения", "Приход", "Товар", "Справочник.Товары №2",
			"Количество", int64(5), "Регистратор", "Документ.Приход №1"))})
	diagram := func(kv ...any) string {
		t.Helper()
		code, got := ofPost(t, e, "ВыработкаПараметры", append([]any{"records", recs}, kv...)...)
		if code != 200 {
			t.Fatalf("%v: %d %.300s", kv, code, got)
		}
		v, _ := canon.ParsePy(got)
		return bpJSON(extField(v, "diagram"))
	}
	plain := diagram()
	for _, w := range []string{"«Показатель» – Количество", "«Только приход» – Нет", `"12"`} {
		if !strings.Contains(plain, w) {
			t.Errorf("по умолчанию нет «%s»: %.2000s", w, plain)
		}
	}
	if d := diagram("settings", canon.O("Показатель", "Сумма")); !strings.Contains(d, "«Показатель» – Сумма") {
		t.Errorf("доступное значение представлением: %.2000s", d)
	}
	if d := diagram("settings", canon.O("ТолькоПриход", true)); !strings.Contains(d, "«Только приход» – Да") {
		t.Errorf("параметр без пользовательской настройки: %.2000s", d)
	}
	if d := diagram("settings", canon.O("Товар", "Справочник.Товары №1")); strings.Contains(d, `"12"`) ||
		!strings.Contains(d, `"7"`) {
		t.Errorf("отбор по товару №1 – 7 из 12: %.3000s", d)
	}
	if d := diagram("settings", canon.O("Неизвестный", true)); d != plain {
		t.Error("чего нет в схеме и варианте – не настройка, лист прежний")
	}
}
