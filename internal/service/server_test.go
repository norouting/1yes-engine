// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/server.py (проверка ручек: маршруты, коды, тексты ошибок, холсты, конкурентность)
package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/bi"
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/viz"
)

const testConfig = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" version="2.21">
	<Configuration uuid="00000000-0000-0000-0000-000000000001">
		<Properties><Name>Тест</Name></Properties>
		<ChildObjects>
			<Document>ПриходТовара</Document>
			<Catalog>Товары</Catalog>
		</ChildObjects>
	</Configuration>
</MetaDataObject>`

const testDoc = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config" version="2.21">
	<Document uuid="00000000-0000-0000-0000-000000000002">
		<Properties>
			<Name>ПриходТовара</Name>
			<Synonym><v8:item><v8:lang>ru</v8:lang><v8:content>Приход товара</v8:content></v8:item></Synonym>
		</Properties>
		<ChildObjects>
			<Attribute uuid="00000000-0000-0000-0000-000000000003">
				<Properties>
					<Name>Сумма</Name>
					<Synonym><v8:item><v8:lang>ru</v8:lang><v8:content>Сумма</v8:content></v8:item></Synonym>
					<Type><v8:Type>xs:decimal</v8:Type></Type>
				</Properties>
			</Attribute>
			<Attribute uuid="00000000-0000-0000-0000-000000000004">
				<Properties>
					<Name>Товар</Name>
					<Type><v8:Type>cfg:CatalogRef.Товары</v8:Type></Type>
				</Properties>
			</Attribute>
		</ChildObjects>
	</Document>
</MetaDataObject>`

func offlineCall(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
	return 0, nil, &source.SourceError{Msg: "стенд без сети: " + method + " " + url}
}

// testRepo – конфигурация во временном каталоге: файлы коммита на диске, остального нет, сети нет.
func testRepo(t *testing.T, name, sha string) *source.Repo {
	t.Helper()
	cache := filepath.Join(t.TempDir(), name, sha)
	for rel, text := range map[string]string{"Configuration.xml": testConfig, "Documents/ПриходТовара.xml": testDoc} {
		p := filepath.Join(cache, "files", "src", "cf", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open(name, sha, "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url == source.Templatize+"/code-search" { // поиск по коду – пустая выдача на коммите
			return 200, []byte(`{"commit_sha": "` + sha + `", "total": 0, "matches": []}`), nil
		}
		return offlineCall(method, url, body, timeout, retries)
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	return r
}

type registry struct{ calls atomic.Int32 }

func (g *registry) call(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
	if url != config.GatewayURL+"/api/repo-config" {
		return offlineCall(method, url, body, timeout, retries)
	}
	g.calls.Add(1)
	return 200, []byte(`{"data": [{"repo_id": "test-repo", "name": "Тестовая", "versions": ["1.0", "0.9"], "kind": "vendor"},
		{"repo_id": "", "name": "без кода"}, {"repo_id": "other", "name": "Другая"}]}`), nil
}

func newTestServer(t *testing.T) (*Server, *source.Repo, *registry) {
	t.Helper()
	// конфигурации процесса (canvas._REPOS) общие на процесс: каталог прошлого теста уже удалён – начинаем с пустых
	names := forms.CanvasRepoNames()
	names["test-repo"], names["r1"] = "", ""
	for n := range names {
		forms.SetCanvasRepo(n, false, nil)
		forms.SetCanvasRepo(n, true, nil)
	}
	repo := testRepo(t, "test-repo", "0123456789abcdef0123")
	g := &registry{}
	s := New(t.TempDir())
	s.Log = io.Discard
	s.Call = g.call
	open := func(name string) (*source.Repo, error) {
		if name != "test-repo" {
			return nil, &source.SourceError{Msg: "нет конфигурации " + name}
		}
		return repo, nil
	}
	s.Open, s.Flow = open, open
	return s, repo, g
}

func do(t *testing.T, s http.Handler, method, target string) (int, string, http.Header) {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w.Code, w.Body.String(), w.Header()
}

func pyJSONText(v any) string { return string(canon.PyDumps(viz.ToObj(v), false)) }

func TestHealthOptionsAndUnknown(t *testing.T) {
	s, _, _ := newTestServer(t)
	if code, body, h := do(t, s, "GET", "/health"); code != 200 || body != `{"ok": true}` ||
		h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Content-Type") != "application/json" {
		t.Fatalf("health: %d %s %v", code, body, h)
	}
	if code, body, _ := do(t, s, "OPTIONS", "/api/flow/object"); code != 204 || body != "" {
		t.Fatalf("options: %d %q", code, body)
	}
	for _, p := range []string{"/nope", "/api/flow/nope?repo=test-repo", "/api/config/nope?repo=test-repo"} {
		if code, body, _ := do(t, s, "GET", p); code != 404 || body != `{"error": "not found"}` {
			t.Fatalf("%s: %d %s", p, code, body)
		}
	}
	if code, _, _ := do(t, s, "POST", "/api/nope"); code != 404 {
		t.Fatalf("post nope: %d", code)
	}
}

// TestCanvases – холсты лаборатории (каталог лаборатории – временный): создать, список, узлы, параметры, проверка
// узлов; плохое имя – 400, нет холста – 404.
func TestCanvases(t *testing.T) {
	s, _, _ := newTestServer(t)
	lab := config.Lab
	config.Lab = t.TempDir()
	defer func() { config.Lab = lab }()
	post := func(target, body string) (int, string) {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("POST", target, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if code, body, _ := do(t, s, "GET", "/api/canvases"); code != 200 || body != "[]" {
		t.Fatalf("список: %d %s", code, body)
	}
	code, body := post("/api/canvases", `{"title": " Мой "}`)
	if code != 200 || !strings.HasPrefix(body, `{"name": "new-`) {
		t.Fatalf("создать: %d %s", code, body)
	}
	name := strings.TrimSuffix(strings.TrimPrefix(body, `{"name": "`), `"}`)
	if code, body, _ := do(t, s, "GET", "/api/canvases"); code != 200 || !strings.Contains(body, `"title": "Мой"`) {
		t.Fatalf("список: %d %s", code, body)
	}
	if code, body, _ := do(t, s, "GET", "/api/canvases/"+name); code != 200 || body != "[]" {
		t.Fatalf("узлы: %d %s", code, body)
	}
	if code, body, _ := do(t, s, "GET", "/api/canvases/"+name+"/inputs"); code != 200 ||
		!strings.HasPrefix(body, `{"forms": [], "lab": {}, "spec": "", "rebuildable": false`) {
		t.Fatalf("параметры: %d %s", code, body)
	}
	if code, body := post("/api/validate", "[]"); code != 200 || body != `{"errors": [], "warns": []}` {
		t.Fatalf("проверка: %d %s", code, body)
	}
	for _, p := range []string{"/api/canvases/x", "/api/canvases/x/inputs", "/api/canvases/x/preview.png"} {
		if code, body, _ := do(t, s, "GET", p); code != 404 || body != `{"error": "not found"}` {
			t.Fatalf("%s: %d %s", p, code, body)
		}
	}
	if code, body, _ := do(t, s, "GET", "/api/canvases/a%20b"); code != 400 || body != `{"error": "bad name"}` {
		t.Fatalf("имя: %d %s", code, body)
	}
}

func TestFlowAndBIAsDirectCalls(t *testing.T) {
	s, repo, _ := newTestServer(t)
	expect := func(target string, out any, err error) {
		t.Helper()
		code, body, _ := do(t, s, "GET", target)
		if err != nil {
			typ, msg := errText(err)
			if badRequest(err) {
				if code != 400 || body != pyJSONText(canon.O("error", msg)) {
					t.Fatalf("%s: %d %s, ждали 400 %s", target, code, body, msg)
				}
				return
			}
			if code != 500 || body != pyJSONText(canon.O("error", typ+": "+msg)) {
				t.Fatalf("%s: %d %s", target, code, body)
			}
			return
		}
		if l, ok := out.([]any); ok && l == nil {
			out = []any{}
		}
		if code != 200 || body != pyJSONText(out) {
			t.Fatalf("%s: %d %s\nждали %s", target, code, body, pyJSONText(out))
		}
	}
	ref := "Документ.ПриходТовара"
	viz.ResetCaches()
	out, err := viz.Build(repo, ref)
	if err != nil {
		t.Fatalf("схема тестовой конфигурации: %v", err)
	}
	expect("/api/flow/object?repo=test-repo&object="+ref, out, err)
	expect("/api/flow/object?object="+ref+"&repo=test-repo&repo=other", out, err)
	viz.ResetCaches()
	got, err := viz.Find(repo, "приход", 3)
	if err != nil || len(got) == 0 {
		t.Fatalf("поиск в тестовой конфигурации: %v %v", got, err)
	}
	expect("/api/flow/find?repo=test-repo&q=%D0%BF%D1%80%D0%B8%D1%85%D0%BE%D0%B4&limit=+3+", got, err)
	viz.ResetCaches()
	ex, err := viz.Expand(repo, ref, "Document.ПриходТовара#journals")
	expect("/api/flow/expand?repo=test-repo&object="+ref+"&node=Document.ПриходТовара%23journals", ex, err)
	expect("/api/flow/describe?repo=test-repo&type=Document&name=ПриходТовара", canon.Obj{}, nil)
	rep, err := bi.Find(repo, "", 20)
	expect("/api/config/reports?repo=test-repo", rep, err)
	card, err := bi.Card(repo, "Нет")
	expect("/api/config/report?repo=test-repo&name=Отчет.Нет", card, err)
	if code, body, _ := do(t, s, "GET", "/api/flow/find?repo=test-repo&q=x&limit=x"); code != 400 ||
		body != `{"error": "invalid literal for int() with base 10: 'x'"}` {
		t.Fatalf("limit: %d %s", code, body)
	}
	if code, body, _ := do(t, s, "GET", "/api/flow/object?repo=nope&object=x"); code != 400 ||
		body != `{"error": "нет конфигурации nope"}` {
		t.Fatalf("repo: %d %s", code, body)
	}
	png, err := repo.Picture("Нет")
	code, body, _ := do(t, s, "GET", "/api/config/picture?repo=test-repo&name=CommonPicture.Нет")
	switch {
	case err != nil:
		if _, msg := errText(err); code != 400 || body != pyJSONText(canon.O("error", msg)) {
			t.Fatalf("picture: %d %s", code, body)
		}
	case png == nil && code != 404, png != nil && code != 200:
		t.Fatalf("picture: %d", code)
	}
	if code, _, _ := do(t, s, "GET", "/api/config/picture?repo=test-repo&name=../x"); code != 404 {
		t.Fatalf("picture name: %d", code)
	}
}

func TestConfigsVersionAndOnly(t *testing.T) {
	s, _, g := newTestServer(t)
	code, body, _ := do(t, s, "GET", "/api/flow/configs")
	want := `[{"repo": "test-repo", "name": "Тестовая", "version": "1.0", "versions": ["1.0", "0.9"], "kind": "vendor"}, ` +
		`{"repo": "", "name": "без кода", "version": "", "versions": [], "kind": ""}, ` +
		`{"repo": "other", "name": "Другая", "version": "", "versions": [], "kind": ""}]`
	if code != 200 || body != want {
		t.Fatalf("configs: %d %s", code, body)
	}
	do(t, s, "GET", "/api/flow/configs")
	if g.calls.Load() != 1 {
		t.Fatalf("реестр спрошен %d раз, ждали 1 (кеш 600 с)", g.calls.Load())
	}
	do(t, s, "GET", "/api/config/reports?repo=test-repo")
	code, body, _ = do(t, s, "GET", "/version")
	for _, k := range []string{`"commit": `, `"branch": `, `"dirty": `, `"code": `, `"started_at": `, `"pid": `,
		`"graph": {"test-repo": "0123456789"}`} {
		if code != 200 || !strings.Contains(body, k) {
			t.Fatalf("version: %d %s (нет %s)", code, body, k)
		}
	}
	s.Only = "flow"
	for _, c := range [][3]string{
		{"GET", "/version", `{"error": "not found"}`}, {"GET", "/api/canvases", `{"error": "not found"}`},
		{"POST", "/api/config/build", `{"error": "not found"}`}, {"PUT", "/api/canvases/x", `{"error": "not found"}`},
		{"GET", "/api/flow/logic?repo=test-repo", `{"error": "логика схемы на открытом экземпляре не считается"}`},
		{"GET", "/api/flow/explain?repo=test-repo", `{"error": "краткий режим на открытом экземпляре не считается"}`},
		{"GET", "/api/flow/attr?repo=test-repo", `{"error": "лента реквизита на открытом экземпляре не считается"}`},
		{"GET", "/api/flow/object?repo=other2&object=x", `{"error": "конфигурация недоступна"}`},
	} {
		if _, body, _ := do(t, s, c[0], c[1]); body != c[2] {
			t.Fatalf("only %s %s: %s", c[0], c[1], body)
		}
	}
	// flow-run: те же ограничения открытого экземпляра, логику и ленту исполняет (без объекта – ошибка разбора
	// объекта, как у схемы)
	s.Only = "flow-run"
	_, noObject, _ := do(t, s, "GET", "/api/flow/object?repo=test-repo")
	for _, c := range [][3]string{
		{"GET", "/version", `{"error": "not found"}`}, {"POST", "/api/config/build", `{"error": "not found"}`},
		{"GET", "/api/flow/logic?repo=test-repo", noObject},
		{"GET", "/api/flow/object?repo=other2&object=x", `{"error": "конфигурация недоступна"}`},
	} {
		if _, body, _ := do(t, s, c[0], c[1]); body != c[2] {
			t.Fatalf("only flow-run %s %s: %s", c[0], c[1], body)
		}
	}
	if code, body, _ := do(t, s, "GET", "/api/flow/attr?repo=test-repo"); code == 404 || strings.Contains(body,
		"на открытом экземпляре") {
		t.Fatalf("only flow-run attr: %d %s", code, body)
	}
	if code, _, _ := do(t, s, "GET", "/health"); code != 200 {
		t.Fatal("only: health")
	}
}

func TestQueryAndInt(t *testing.T) {
	q := parseQS("a=1&a=2&b=&c&d=%D0%B9+x&e=%zz&f=%D0&=x")
	if strings.Join(q["a"], ",") != "1,2" || q.arg("b", "-") != "-" || q.arg("c", "-") != "-" ||
		q.arg("d", "") != "й x" || q.arg("e", "") != "%zz" || q.arg("f", "") != "\ufffd" || q.arg("", "") != "x" {
		t.Fatalf("parse_qs: %v", q)
	}
	for in, want := range map[string]int{"20": 20, " 7 ": 7, "1_0": 10, "-3": -3, "+4": 4} {
		if n, err := pyInt(in); err != nil || n != want {
			t.Fatalf("int(%q) = %d, %v", in, n, err)
		}
	}
	for _, in := range []string{"x", "1__0", "_1", "", "1.5"} {
		if _, err := pyInt(in); err == nil {
			t.Fatalf("int(%q) без ошибки", in)
		}
	}
}

func TestFollow(t *testing.T) {
	s, _, _ := newTestServer(t)
	home := config.Home
	config.Home = t.TempDir()
	defer func() { config.Home = home }()
	sha := "a000000000000000"
	s.Open = func(name string) (*source.Repo, error) { return source.Open(name, sha, "src/cf", t.TempDir()), nil }
	now := time.Unix(1_000_000, 0)
	s.Now = func() time.Time { return now }
	if _, err := s.repo("r1"); err != nil {
		t.Fatal(err)
	}
	s.Follow("r1") // первая проверка – отметка времени, без запроса
	sha = "b000000000000000"
	now = now.Add(30 * time.Second)
	s.Follow("r1")
	if g := string(canon.PyDumps(s.graph(), false)); g != `{"r1": "a000000000"}` {
		t.Fatalf("до TTL: %s", g)
	}
	now = now.Add(31 * time.Second)
	s.Follow("r1") // прогрева нет – переход сразу
	if g := string(canon.PyDumps(s.graph(), false)); g != `{"r1": "b000000000"}` {
		t.Fatalf("после TTL: %s", g)
	}
	// прогрев есть, коммит не прогрет – ждём SwitchWait
	if err := os.WriteFile(filepath.Join(config.Home, "warm.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	sha = "c000000000000000"
	now = now.Add(61 * time.Second)
	s.Follow("r1")
	if g := string(canon.PyDumps(s.graph(), false)); g != `{"r1": "b000000000"}` {
		t.Fatalf("не прогрет: %s", g)
	}
	now = now.Add(SwitchWait)
	s.Follow("r1")
	if g := string(canon.PyDumps(s.graph(), false)); g != `{"r1": "c000000000"}` {
		t.Fatalf("прогрев не успел: %s", g)
	}
}

func TestConcurrentRequests(t *testing.T) {
	s, _, _ := newTestServer(t)
	srv := httptest.NewServer(s)
	defer srv.Close()
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths := []string{"/api/flow/object?repo=test-repo&object=Документ.ПриходТовара",
				"/api/flow/find?repo=test-repo&q=товар", "/api/config/reports?repo=test-repo", "/health", "/version",
				"/api/flow/configs", "/api/flow/logic?repo=test-repo"}
			p := paths[i%len(paths)]
			resp, err := http.Get(srv.URL + p)
			if err != nil {
				errs <- err.Error()
				return
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode >= 500 {
				errs <- p + ": " + resp.Status
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

// TestOnlyFlowForms – test_only_flow_forms: открытый экземпляр с мастером форм (--only flow-forms) – ручки мастера
// только типовых конфигураций реестра, холсты лаборатории и модель закрыты (подбор – только из кеша).
func TestOnlyFlowForms(t *testing.T) {
	s, _, _ := newTestServer(t)
	call := func(method, target, body string) (int, string) {
		w := httptest.NewRecorder()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		s.ServeHTTP(w, httptest.NewRequest(method, target, r))
		return w.Code, w.Body.String()
	}
	s.Only = "flow-run"
	if code, _ := call("GET", "/api/config/find?repo=test-repo&q=x", ""); code != 404 {
		t.Fatalf("flow-run find: %d", code)
	}
	s.Only = "flow-forms"
	for _, c := range [][3]string{{"GET", "/api/canvases", ""}, {"GET", "/version", ""},
		{"GET", "/api/config/canvas?c=x", ""}, {"GET", "/api/config/reports?q=x", ""},
		{"POST", "/api/canvases", `{"title": "x"}`}, {"PUT", "/api/canvases/x", "[]"},
		{"POST", "/api/config/cell/brief", `{"repo": "test-repo"}`}} {
		if code, body := call(c[0], c[1], c[2]); code != 404 {
			t.Fatalf("%s %s: %d %s", c[0], c[1], code, body)
		}
	}
	for _, c := range [][3]string{{"GET", "/api/config/find?repo=client-custom&q=x", ""},
		{"POST", "/api/config/build", `{"repo": "client-custom"}`}, {"POST", "/api/config/build", `{"repo": 5}`}} {
		if code, body := call(c[0], c[1], c[2]); code != 400 || body != `{"error": "конфигурация недоступна"}` {
			t.Fatalf("%s %s: %d %s", c[0], c[1], code, body)
		}
	}
	if code, body := call("POST", "/api/config/build", "{"); code != 400 || !strings.Contains(body, "Expecting") {
		t.Fatalf("build не JSON: %d %s", code, body)
	}
	if code, _ := call("GET", "/api/config/find?repo=test-repo&q=x", ""); code != 200 {
		t.Fatalf("find: %d", code)
	}
	want := pyJSONText(forms.Canon(forms.SuggestCached("test-repo", "Справочник.Х", "", nil)))
	if code, body := call("POST", "/api/config/suggest", `{"repo": "test-repo", "base": "Справочник.Х"}`); code != 200 ||
		body != want {
		t.Fatalf("suggest: %d %s (ждали %s)", code, body, want)
	}
	if code, body := call("POST", "/api/config/suggest", `[1]`); code != 500 ||
		body != `{"error": "TypeError: 'list' object is not a mapping"}` {
		t.Fatalf("suggest список: %d %s", code, body)
	}
}
