// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// 1Yes.Flow на данных базы клиента (только Go, base.Ext; conform/EXT.md): POST /api/flow/{logic,need,explain,attr} –
// те же поля, что у GET, телом; с base_data – без кеша _viz/* на диске; want: "request" – запрос данных базы по
// документу, который пользователь выбрал в своей базе. Синтетика: проводимый заказ – проведение читает адрес склада и
// остатки регистра, которых в «пустой базе» нет.
package service

import (
	"bytes"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/viz"
)

const flForm = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Attributes>
    <Attribute name="Объект" id="1"><Type><v8:Type>cfg:DocumentObject.Заказ</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>
  </Attributes>
  <ChildItems>
    <InputField name="Склад" id="2"><DataPath>Объект.Склад</DataPath></InputField>
    <InputField name="Количество" id="3"><DataPath>Объект.Количество</DataPath></InputField>
  </ChildItems>
</Form>`

const flModule = `Процедура ОбработкаПроведения(Отказ, Режим)
	Запрос = Новый Запрос;
	Запрос.Текст = "ВЫБРАТЬ Т.КоличествоОстаток КАК Остаток ИЗ РегистрНакопления.ТоварыНаСкладах.Остатки(, Склад = &Склад) КАК Т";
	Запрос.УстановитьПараметр("Склад", Склад);
	Выборка = Запрос.Выполнить().Выбрать();
	Если Выборка.Следующий() Тогда
		Если Склад.Адрес <> "" Тогда
			Движения.ТоварыНаСкладах.Записывать = Истина;
			Движение = Движения.ТоварыНаСкладах.Добавить();
			Движение.ВидДвижения = ВидДвиженияНакопления.Расход;
			Движение.Период = Дата;
			Движение.Склад = Склад;
			Движение.Количество = Количество;
		КонецЕсли;
	КонецЕсли;
КонецПроцедуры
`

// flRepo – склад: заказ проводится, проведение пишет расход по остаткам склада; writes – куда сервис писал файлы
// кеша (файлы и правда пишутся: второй запрос читает их с диска).
func flRepo(t *testing.T, writes *[]string, mu *sync.Mutex) *source.Repo {
	t.Helper()
	cfg := `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + extNS +
		`><Configuration uuid="00000000-0000-0000-0000-000000000901"><Properties><Name>Склад5</Name>` +
		`<Version>5.0</Version></Properties><ChildObjects><Catalog>Склады</Catalog><Catalog>Пользователи</Catalog>` +
		`<Document>Заказ</Document><AccumulationRegister>ТоварыНаСкладах</AccumulationRegister></ChildObjects>` +
		`</Configuration></MetaDataObject>`
	files := map[string]string{
		"Configuration.xml":         cfg,
		"Catalogs/Склады.xml":       extObj("Catalog", "Склады", "Склады", "", extAttr("Attribute", "Адрес", "xs:string")),
		"Catalogs/Пользователи.xml": extObj("Catalog", "Пользователи", "Пользователи", "", ""),
		"Documents/Заказ.xml": extObj("Document", "Заказ", "Заказ", "<Posting>Allow</Posting>"+
			"<DefaultObjectForm>Document.Заказ.Form.ФормаДокумента</DefaultObjectForm>"+
			extRecords("AccumulationRegister.ТоварыНаСкладах"),
			`<Attribute uuid="00000000-0000-0000-0000-000000000902"><Properties><Name>Склад</Name><Type><v8:Type>`+
				`cfg:CatalogRef.Склады</v8:Type></Type><FillChecking>ShowError</FillChecking></Properties></Attribute>`+
				extAttr("Attribute", "Ответственный", "cfg:CatalogRef.Пользователи")+
				extAttr("Attribute", "Количество", "xs:decimal")+"<Form>ФормаДокумента</Form>"),
		"Documents/Заказ/Forms/ФормаДокумента/Ext/Form.xml": flForm,
		"Documents/Заказ/Ext/ObjectModule.bsl":              flModule,
		"AccumulationRegisters/ТоварыНаСкладах.xml": extObj("AccumulationRegister", "ТоварыНаСкладах",
			"Товары на складах", "<RegisterType>Balance</RegisterType>",
			extAttr("Dimension", "Склад", "cfg:CatalogRef.Склады")+extAttr("Resource", "Количество", "xs:decimal")),
	}
	sha := "fl00000000000000000000000000000000000001"
	cache := filepath.Join(t.TempDir(), "fl-repo", sha)
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", "cf", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("fl-repo", sha, "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		switch url {
		case source.Templatize + "/code-search":
			return 200, []byte(`{"commit_sha": "` + sha + `", "total": 0, "matches": []}`), nil
		case source.Templatize + "/functional-option-values":
			return 200, []byte(`{"options": {}}`), nil
		}
		return offlineCall(method, url, body, timeout, retries)
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(p string, data []byte) error {
		mu.Lock()
		*writes = append(*writes, filepath.ToSlash(p))
		mu.Unlock()
		return source.WriteAtomic(p, data)
	}
	return r
}

type flEnv struct {
	s      *Server
	repo   *source.Repo
	mu     sync.Mutex
	writes []string
}

func flServer(t *testing.T, ext bool) *flEnv {
	t.Helper()
	old := base.Ext
	base.Ext = ext
	t.Cleanup(func() { base.Ext = old })
	ResetCaches()
	viz.ResetCaches()
	forms.ResetWizard()
	e := &flEnv{}
	e.repo = flRepo(t, &e.writes, &e.mu)
	forms.SetCanvasRepo(e.repo.Name, false, e.repo)
	t.Cleanup(func() { forms.SetCanvasRepo(e.repo.Name, false, nil) })
	e.s = New(t.TempDir())
	e.s.Log = io.Discard
	e.s.Call = offlineCall
	open := func(name string) (*source.Repo, error) {
		if name != e.repo.Name {
			return nil, &source.SourceError{Msg: "нет конфигурации " + name}
		}
		return e.repo, nil
	}
	e.s.Open, e.s.Flow = open, open
	return e
}

// vizWrites – сколько файлов _viz/* записано с начала (или с mark).
func (e *flEnv) vizWrites(from int) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, p := range e.writes[from:] {
		if strings.Contains(p, "/_viz/") {
			out = append(out, p)
		}
	}
	return out
}

func (e *flEnv) mark() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.writes)
}

func flGet(t *testing.T, s *Server, path string, kv ...string) (int, string) {
	t.Helper()
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", path+"?"+q.Encode(), nil))
	return w.Code, w.Body.String()
}

func flPost(t *testing.T, s *Server, path string, body canon.Obj) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(canon.PyDumps(body, false))))
	return w.Code, w.Body.String()
}

var flDoc = canon.O("ref", "5e0c1a7e-0000-4000-8000-00000000c0de", "title", "Заказ 0000-000777 от 28.10.2026")

// Без base.Ext POST Flow – как у Python: такой ручки нет.
func TestFlowPostOffAsPython(t *testing.T) {
	e := flServer(t, false)
	for _, body := range []canon.Obj{canon.O("repo", "fl-repo", "object", "Документ.Заказ"),
		canon.O("repo", "fl-repo", "object", "Документ.Заказ", "want", "request", "base_data", canon.O("document", flDoc))} {
		for _, path := range []string{"/api/flow/logic", "/api/flow/need", "/api/flow/explain", "/api/flow/attr"} {
			if code, got := flPost(t, e.s, path, body); code != 404 || got != `{"error": "not found"}` {
				t.Errorf("%s: %d %s", path, code, got)
			}
		}
	}
	if w := e.vizWrites(0); len(w) != 0 {
		t.Errorf("без base.Ext POST ничего не считает: %v", w)
	}
}

// POST – те же поля, что у GET, телом: тот же ответ (set – объектом или строкой JSON); открытый экземпляр – 404.
func TestFlowPostAsGet(t *testing.T) {
	e := flServer(t, true)
	set := canon.O("values", []any{[]any{"Количество", "5"}})
	setJSON := string(canon.PyDumps(set, false))
	common := []string{"repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01"}
	cases := []struct {
		path string
		get  []string
		post canon.Obj
	}{
		{"/api/flow/logic", append(append([]string{}, common...), "run", "post", "set", setJSON),
			canon.O("repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01", "run", "post", "set", set)},
		{"/api/flow/logic", append(append([]string{}, common...), "run", "write", "set", setJSON),
			canon.O("repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01", "run", "write", "set", setJSON)},
		{"/api/flow/need", append(append([]string{}, common...), "register", "РегистрНакопления.ТоварыНаСкладах"),
			canon.O("repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01",
				"register", "РегистрНакопления.ТоварыНаСкладах")},
		{"/api/flow/attr", append(append([]string{}, common...), "attr", "Склад", "case", "create"),
			canon.O("repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01", "attr", "Склад",
				"case", "create")},
		{"/api/flow/logic", []string{"repo", "fl-repo", "object", "Документ.Нет"},
			canon.O("repo", "fl-repo", "object", "Документ.Нет")},
	}
	for _, c := range cases {
		gc, g := flGet(t, e.s, c.path, c.get...)
		pc, p := flPost(t, e.s, c.path, c.post)
		if gc != pc || g != p {
			t.Errorf("%s: GET %d %.300s\nPOST %d %.300s", c.path, gc, g, pc, p)
		}
	}
	e.s.Only = "flow"
	if code, got := flPost(t, e.s, "/api/flow/logic", cases[0].post); code != 404 || got != `{"error": "not found"}` {
		t.Errorf("открытый экземпляр: %d %s", code, got)
	}
}

// С base_data: сценарий слоя не берётся с диска (даже готовый) и не кладётся на диск; без base_data – как у GET.
func TestFlowPostBaseDataNoDisk(t *testing.T) {
	e := flServer(t, true)
	set := canon.O("values", []any{[]any{"Количество", "7"}})
	body := func(kv ...any) canon.Obj {
		return canon.O(append([]any{"repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01", "run", "post",
			"set", set}, kv...)...)
	}
	_, plain := flPost(t, e.s, "/api/flow/logic", body())
	var logic string
	for _, p := range e.vizWrites(0) {
		if strings.Contains(p, "/_viz/logic_") {
			logic = p
		}
	}
	if logic == "" {
		t.Fatalf("без base_data сценарий – в кеше на диске: %v", e.vizWrites(0))
	}
	// подменённый сценарий на диске: без base_data его берут (слой другой), с base_data – нет
	if err := os.WriteFile(logic, []byte(`{"run": "post", "summary": {}, "movements": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetCaches()
	from := e.mark()
	code, got := flPost(t, e.s, "/api/flow/logic", body("base_data", canon.O("at", "2026-10-28T10:00:00Z",
		"infobase", "Склад (рабочая)", "document", flDoc)))
	if code != 200 || got != plain {
		t.Errorf("с base_data – сценарий не с диска:\n%.400s\n---\n%.400s", got, plain)
	}
	if w := e.vizWrites(from); len(w) != 0 {
		t.Errorf("с base_data на диск ничего не пишется: %v", w)
	}
	// «что задать» – те же пересчёты без диска
	code, _ = flPost(t, e.s, "/api/flow/need", body("register", "РегистрНакопления.ТоварыНаСкладах",
		"base_data", canon.O("document", flDoc)))
	if w := e.vizWrites(from); code != 200 || len(w) != 0 {
		t.Errorf("need с base_data: %d %v", code, w)
	}
	// лента реквизита: поиск по коду (статический, без данных базы) прогрет GET; с base_data – сценарии без диска
	flGet(t, e.s, "/api/flow/attr", "repo", "fl-repo", "object", "Документ.Заказ", "attr", "Склад", "case", "create",
		"date", "2026-10-01")
	at := e.mark()
	code, _ = flPost(t, e.s, "/api/flow/attr", body("attr", "Склад", "case", "create", "set",
		canon.O("values", []any{[]any{"Количество", "9"}}), "base_data", canon.O("document", flDoc)))
	if w := e.vizWrites(at); code != 200 || len(w) != 0 {
		t.Errorf("attr с base_data: %d %v", code, w)
	}
	ResetCaches()
	if _, again := flPost(t, e.s, "/api/flow/logic", body()); again == plain {
		t.Error("без base_data сценарий берётся с диска – подмена не видна (проверка выше ничего не доказывает)")
	}
}

// Краткий режим с base_data: модель зовётся как обычно, ответ – мимо диска (ни взять готовый, ни положить).
func TestFlowExplainBaseData(t *testing.T) {
	e := flServer(t, true)
	f := newFake(t)
	e.s.LLM = f.client(t)
	body := canon.O("repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01")
	gc, g := flGet(t, e.s, "/api/flow/explain", "repo", "fl-repo", "object", "Документ.Заказ", "date", "2026-10-01")
	if f.body == "" {
		t.Fatalf("GET explain: модель не звали: %d %s", gc, g)
	}
	f.body = ""
	pc, p := flPost(t, e.s, "/api/flow/explain", body)
	if f.body != "" || pc != gc || p != g {
		t.Errorf("POST без base_data – готовый ответ с диска, как GET: модель %v, %d %.200s", f.body != "", pc, p)
	}
	from := e.mark()
	f.body = ""
	bc, _ := flPost(t, e.s, "/api/flow/explain", append(body, canon.KV{K: "base_data", V: canon.O("document", flDoc)}))
	if f.body == "" {
		t.Errorf("с base_data модель зовётся (готовый ответ с диска не берётся): %d", bc)
	}
	if w := e.vizWrites(from); len(w) != 0 {
		t.Errorf("с base_data ответ модели на диск не пишется: %v", w)
	}
}

func flRequest(t *testing.T, e *flEnv, path string, kv ...any) canon.Obj {
	t.Helper()
	code, got := flPost(t, e.s, path, canon.O(append([]any{"repo", "fl-repo", "object", "Документ.Заказ",
		"want", "request"}, kv...)...))
	v, _ := canon.ParsePy(got)
	dr, _ := extField(v, "data_request").(canon.Obj)
	if code != 200 || dr == nil {
		t.Fatalf("%s: %d %s", path, code, got)
	}
	return dr
}

func flKeys(dr canon.Obj) []string {
	var out []string
	for _, r := range asList(extField(dr, "rows")) {
		out = append(out, extField(r, "key").(string))
	}
	return out
}

// want: "request": без документа – список документов (без исполнения); с документом – значения документа путём от
// него и остатки регистра «пустой базы» с отбором от реквизитов документа; от run, set и ручки не зависит.
func TestFlowRequest(t *testing.T) {
	e := flServer(t, true)
	docs := flRequest(t, e, "/api/flow/logic")
	if got := strings.Join(flKeys(docs), ","); got != "docs:Документ.Заказ" {
		t.Fatalf("без документа: %s", got)
	}
	if w := e.vizWrites(0); len(w) != 0 {
		t.Errorf("без документа – только метаданные, сценарий не исполняется: %v", w)
	}
	if got := bpJSON(extField(docs, "target")); got != `{"kind": "flow", "object": "Документ.Заказ"}` {
		t.Errorf("target: %s", got)
	}
	// прогрев статических кешей схемы (подписки событий) – они не о данных базы
	flGet(t, e.s, "/api/flow/object", "repo", "fl-repo", "object", "Документ.Заказ")
	from := e.mark()
	dr := flRequest(t, e, "/api/flow/logic", "date", "2026-10-01", "base_data", canon.O("document", flDoc))
	if w := e.vizWrites(from); len(w) != 0 {
		t.Errorf("с документом (base_data) – без кеша на диске: %v", w)
	}
	if got := strings.Join(flKeys(dr), ","); got != "doc:Склад,doc:Количество,records:РегистрНакопления.ТоварыНаСкладах" {
		t.Fatalf("строки: %s", got)
	}
	rows := map[string]canon.Obj{}
	for _, r := range asList(extField(dr, "rows")) {
		rows[extField(r, "key").(string)] = r.(canon.Obj)
	}
	if got := bpJSON(extField(rows["doc:Склад"], "read")); got !=
		`{"kind": "path", "path": ["Склад"], "root": {"doc": "Документ.Заказ"}}` {
		t.Errorf("склад – путём от документа: %s", got)
	}
	if got := bpJSON(extField(rows["records:РегистрНакопления.ТоварыНаСкладах"], "read")); got != `{"fields": `+
		`["Склад", "Количество"], "filter": {"Склад": {"path": ["Склад"]}}, "kind": "reg", "limit": 1, `+
		`"obj": "РегистрНакопления.ТоварыНаСкладах", "virtual": "Остатки"}` {
		t.Errorf("остатки по складу документа: %s", got)
	}
	if got := bpJSON(extField(extField(dr, "target"), "document")); got != bpJSON(flDoc) {
		t.Errorf("target.document: %s", got)
	}
	if s := bpJSON(extField(dr, "rows")); strings.Contains(s, "5e0c1a7e") || strings.Contains(s, "000777") {
		t.Errorf("выбранный документ – только в target: %s", s)
	}
	// от сценария страницы (run), профиля (set) и ручки запрос не зависит
	for _, c := range []struct {
		path string
		kv   []any
	}{
		{"/api/flow/logic", []any{"run", "write"}},
		{"/api/flow/logic", []any{"run", "post", "set", canon.O("values", []any{[]any{"Количество", "3"}})}},
		{"/api/flow/need", []any{"register", "РегистрНакопления.ТоварыНаСкладах"}},
		{"/api/flow/explain", nil},
		{"/api/flow/attr", []any{"attr", "Склад", "case", "create"}},
	} {
		got := flRequest(t, e, c.path, append([]any{"date", "2026-10-01", "base_data", canon.O("document", flDoc)},
			c.kv...)...)
		if bpJSON(got) != bpJSON(dr) {
			t.Errorf("%s %v: другой запрос:\n%s\n---\n%s", c.path, c.kv, bpJSON(got), bpJSON(dr))
		}
	}
	if code, got := flPost(t, e.s, "/api/flow/logic", canon.O("repo", "fl-repo", "object", "Документ.Заказ",
		"want", "plan")); code != 400 || !strings.Contains(got, "want") {
		t.Errorf("неизвестный want: %d %s", code, got)
	}
}

// Тексты ошибок и журнал запросов – без значений base_data: только путь.
func TestFlowPostNoBaseDataInErrors(t *testing.T) {
	e := flServer(t, true)
	var log bytes.Buffer
	e.s.Log = &log
	secret := canon.O("at", "2026-10-28T10:00:00Z", "infobase", "Тайная база", "document",
		canon.O("ref", "secret-ref-777", "title", "Секретный заказ №9"))
	for _, path := range []string{"/api/flow/logic", "/api/flow/need", "/api/flow/explain", "/api/flow/attr"} {
		for _, want := range []any{nil, "request"} {
			body := canon.O("repo", "fl-repo", "object", "Документ.Нет", "base_data", secret)
			if want != nil {
				body = append(body, canon.KV{K: "want", V: want})
			}
			code, got := flPost(t, e.s, path, body)
			if code < 400 {
				t.Errorf("%s: объекта нет – ошибка: %d %s", path, code, got)
			}
			for _, bad := range []string{"secret-ref", "Секретный", "Тайная"} {
				if strings.Contains(got, bad) {
					t.Errorf("%s: в тексте ошибки значение base_data: %s", path, got)
				}
			}
		}
	}
	for _, bad := range []string{"secret-ref", "Секретный", "Тайная", "Документ.Нет"} {
		if strings.Contains(log.String(), bad) {
			t.Errorf("в журнале запросов – данные тела: %s", log.String())
		}
	}
	if !strings.Contains(log.String(), "POST /api/flow/logic") {
		t.Errorf("журнал: %s", log.String())
	}
	if code, got := flPost(t, e.s, "/api/flow/logic", nil); code != 400 && code != 500 || got == "" {
		t.Errorf("пустое тело: %d %s", code, got)
	}
	w := httptest.NewRecorder()
	e.s.ServeHTTP(w, httptest.NewRequest("POST", "/api/flow/logic", strings.NewReader(`[1]`)))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "объект JSON") {
		t.Errorf("тело – не объект: %d %s", w.Code, w.Body.String())
	}
}
