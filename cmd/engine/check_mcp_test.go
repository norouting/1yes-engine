// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/mcpauth"
)

// testMCP – сервис с клиентским MCP: graph-builder – подставной (токен «ок» открывает client1 и vendor), исполнитель включён
// только client1.
func testMCP(t *testing.T) (*checkServer, http.Handler) {
	gb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Token string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if r.URL.Query().Get("env") != "dev" || b.Token != "ок" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"access":{"repository_ids":["client1"],"vendor_repository_ids":["vendor"]}}`))
	}))
	t.Cleanup(gb.Close)
	m := &mcpServer{auth: &mcpauth.Auth{ValidateURL: gb.URL + "/api/mcp-tokens/validate", Env: "dev", TTL: time.Minute,
		Client: gb.Client()}, repos: map[string]bool{"client1": true}, dir: t.TempDir(), keep: 7 * 24 * time.Hour,
		scen: make(chan struct{}, 1), defaults: mcpLimits{Scenarios: 2, Reports: 1, Open: 3},
		limits: map[string]mcpLimits{}, usage: map[string]map[string]*mcpUsage{}, state: t.TempDir(), admin: "админ",
		jobs: map[string]*mcpJob{}}
	s := &checkServer{token: "т0кен", parallel: make(chan struct{}, 1), mcp: m}
	return s, s.handler()
}

func mcpPost(h http.Handler, token, repo, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/mcp?repository_id="+repo, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// mcpText – текст ответа tools/call и isError.
func mcpText(t *testing.T, w *httptest.ResponseRecorder) (string, bool) {
	var v struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.Result.Content) != 1 {
		t.Fatalf("ответ tools/call: %d %s", w.Code, w.Body.String())
	}
	return v.Result.Content[0].Text, v.Result.IsError
}

// Доступ: токен graph-builder, граф токена, включён ли исполнитель графу; протокол – initialize, уведомление,
// tools/list; отказы инструментов до прогона.
func TestMCPAccessAndProtocol(t *testing.T) {
	_, h := testMCP(t)
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	for _, c := range []struct {
		name, token, repo string
		code              int
	}{
		{"без токена", "", "client1", 401}, {"чужой токен", "нет", "client1", 401}, {"граф не токена", "ок", "other", 401},
		{"исполнитель не включён", "ок", "vendor", 403}, {"без repository_id", "ок", "", 400}, {"можно", "ок", "client1", 200},
	} {
		if w := mcpPost(h, c.token, c.repo, initReq); w.Code != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
	}
	w := mcpPost(h, "ок", "client1", initReq)
	if !strings.Contains(w.Body.String(), `"protocolVersion":"2025-06-18"`) ||
		!strings.Contains(w.Body.String(), "engine-executor") ||
		!strings.Contains(w.Body.String(), "Исполнитель 1С по конфигурации client1") {
		t.Errorf("initialize: %s", w.Body.String())
	}
	if w := mcpPost(h, "ок", "client1", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 202 {
		t.Errorf("уведомление: %d", w.Code)
	}
	w = mcpPost(h, "ок", "client1", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var list struct {
		Result struct {
			Tools []struct{ Name, Description string }
		}
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	var names []string
	for _, x := range list.Result.Tools {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "run_scenario,build_report,get_report" ||
		!strings.Contains(list.Result.Tools[1].Description, "1 отчётов в сутки и не больше 3 в работе") {
		t.Errorf("tools/list: %s", w.Body.String())
	}
	for _, c := range []struct{ args, msg string }{
		{`{"name":"run_scenario","arguments":{}}`, "нужен object"},
		{`{"name":"run_scenario","arguments":{"object":"Склад.А"}}`, "неизвестный тип"},
		{`{"name":"build_report","arguments":{"object":"Документ.А"}}`, "branch"},
		{`{"name":"build_report","arguments":{"object":"Документ.А","branch":"feature"}}`, "не подключён GitLab"},
		{`{"name":"get_report","arguments":{"id":"нет"}}`, "нет отчёта"},
		{`{"name":"нет","arguments":{}}`, "нет инструмента"},
	} {
		text, isErr := mcpText(t, mcpPost(h, "ок", "client1", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":`+c.args+`}`))
		if !isErr || !strings.Contains(text, c.msg) {
			t.Errorf("%s: %v %q", c.args, isErr, text)
		}
	}
}

// Объект отчёта проверяется до очереди: нет на коммите графа – отказ сразу и подсказка, где взять точное имя.
func TestMCPNoObject(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "files", "src", "cf", "Documents", "А.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("<MetaDataObject/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	rp := source.Open("client1", "abcd1234", "src/cf", dir)
	rp.Absent = func(string) bool { return true } // без сети: чего нет в кеше, нет и на коммите
	for _, c := range []struct{ object, want string }{
		{"Документ.А", ""}, {"Document.Б", "client1: нет объекта Document.Б – точное имя"},
		{"Document:А", "ожидается Тип.Имя"},
	} {
		msg, err := mcpNoObject(rp, c.object)
		if err != nil || (c.want == "") != (msg == "") || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %q %v", c.object, msg, err)
		}
	}
}

// Отчёт: в очереди – место, готов – частями по разделам, чужая конфигурация отчёта не видит; задание, оборванное
// перезапуском, после загрузки – ошибкой; суточный предел.
func TestMCPReports(t *testing.T) {
	s, h := testMCP(t)
	m := s.mcp
	q, _ := m.add("client1", "abcd1234", "Документ.А", "ветка f", []string{"src/cf/x.bsl (+1 −0)"})
	if text, isErr := mcpText(t, mcpPost(h, "ок", "client1", `{"jsonrpc":"2.0","id":1,"method":"tools/call",`+
		`"params":{"name":"get_report","arguments":{"id":"`+q.ID+`"}}}`)); isErr || !strings.Contains(text, "в очереди") {
		t.Errorf("в очереди: %v %q", isErr, text)
	}
	body := "# Отчёт\n\n## Первое\n" + strings.Repeat("строка\n", 5000) + "## Второе\n" + strings.Repeat("ещё\n", 100)
	if err := os.WriteFile(filepath.Join(m.dir, q.ID+".md"), []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	m.set(q.ID, func(j *mcpJob) { j.State, j.Started, j.Finished = "done", time.Now().Add(-3*time.Minute), time.Now() })
	call := func(repo, args string) (string, bool) {
		return mcpText(t, mcpPost(h, "ок", repo, `{"jsonrpc":"2.0","id":1,"method":"tools/call",`+
			`"params":{"name":"get_report","arguments":`+args+`}}`))
	}
	p1, _ := call("client1", `{"id":"`+q.ID+`"}`)
	p2, _ := call("client1", `{"id":"`+q.ID+`","part":2}`)
	if !strings.Contains(p1, "часть 1 из 2") || !strings.Contains(p1, "part=2") || !strings.Contains(p2, "## Второе") ||
		strings.Contains(p1, "## Второе") || !strings.Contains(p1, "собран за 3 мин") || !strings.Contains(p1, "· ветка f ·") {
		t.Errorf("части:\n%.200s\n...\n%.200s", p1, p2)
	}
	if _, isErr := call("client1", `{"id":"`+q.ID+`","part":3}`); !isErr {
		t.Error("нет части 3 – ждали ошибку")
	}
	// оборванное перезапуском
	r, _ := m.add("client1", "abcd1234", "Документ.Б", "", nil)
	m.set(r.ID, func(j *mcpJob) { j.State = "running" })
	m2 := &mcpServer{dir: m.dir, keep: m.keep, jobs: map[string]*mcpJob{}}
	if err := m2.load(); err != nil {
		t.Fatal(err)
	}
	if j, _ := m2.get(r.ID); j == nil || j.State != "failed" || !strings.Contains(j.Error, "перезапущен") {
		t.Errorf("после перезапуска: %+v", j)
	}
	if j, _ := m2.get(q.ID); j == nil || j.State != "done" {
		t.Errorf("готовый после перезапуска: %+v", j)
	}
	if !m.take("client1", 1) || m.take("client1", 1) || !m.take("other", 1) {
		t.Error("суточный предел отчётов")
	}
}

func TestSplitReport(t *testing.T) {
	text := "## А\n" + strings.Repeat("я", 30) + "\n## Б\n" + strings.Repeat("ю", 10) + "\n"
	parts := splitReport(text, 40)
	if len(parts) != 2 || !strings.HasPrefix(parts[1], "## Б") || parts[0] != "## А\n"+strings.Repeat("я", 30) {
		t.Errorf("%q", parts)
	}
	if parts := splitReport(strings.Repeat("я", 25), 10); len(parts) != 3 || parts[2] != "яяяяя" {
		t.Errorf("без строк: %q", parts)
	}
	if parts := splitReport("коротко", 10); len(parts) != 1 {
		t.Errorf("короткий: %q", parts)
	}
}

// Панель: ручки – только под её токеном (не MCP-токен клиента и не токен /check); свои пределы конфигурации действуют
// сразу и вместе с расходом (отказы по пределу – тоже расход) переживают перезапуск; пределы вне границ и конфигурация
// без исполнителя – отказ; limits null – снова общие. Без токена панели ручек нет.
func TestMCPAdmin(t *testing.T) {
	s, h := testMCP(t)
	m := s.mcp
	type report struct {
		Defaults mcpLimits `json:"defaults"`
		Repos    []struct {
			Repo   string    `json:"repository_id"`
			Custom bool      `json:"custom"`
			Limits mcpLimits `json:"limits"`
			Today  mcpUsage  `json:"today"`
			Days   []struct {
				Day   string   `json:"day"`
				Usage mcpUsage `json:"usage"`
			} `json:"days"`
		} `json:"repos"`
	}
	do := func(method, token, body string) (int, string) {
		path := "/mcp/admin"
		if method == "PUT" {
			path += "/limits"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for _, tok := range []string{"", "ок", "т0кен"} {
		if code, _ := do("GET", tok, ""); code != 401 {
			t.Errorf("токен %q: %d", tok, code)
		}
	}
	for _, c := range []struct {
		body string
		code int
	}{
		{`{"repository_id":"vendor","limits":{"scenarios":1,"reports":1,"open":1}}`, 400},
		{`{"repository_id":"client1","limits":{"scenarios":1,"reports":1,"open":0}}`, 400},
		{`{"repository_id":"client1","limits":{"scenarios":-1,"reports":1,"open":1}}`, 400},
		{`{"repository_id":"client1","limits":{"scenarios":1,"reports":0,"open":2}}`, 200},
	} {
		if code, body := do("PUT", "админ", c.body); code != c.code {
			t.Errorf("%s: %d %s", c.body, code, body)
		}
	}
	if !m.take("client1", 0) || m.take("client1", 0) || !m.take("client1", 1) || !m.take("client1", 1) {
		t.Error("свои пределы: сценарий – один в сутки, отчёты – без предела")
	}
	m.count("client1", func(u *mcpUsage) { u.ScenarioErrors++ })
	code, body := do("GET", "админ", "")
	var v report
	if err := json.Unmarshal([]byte(body), &v); err != nil || code != 200 || len(v.Repos) != 1 {
		t.Fatalf("GET: %d %v %s", code, err, body)
	}
	got := v.Repos[0]
	want := mcpUsage{Scenarios: 1, ScenarioErrors: 1, Reports: 2, Refused: 1}
	if got.Repo != "client1" || !got.Custom || got.Limits != (mcpLimits{1, 0, 2}) || got.Today != want ||
		len(got.Days) != 1 || got.Days[0].Usage != want || v.Defaults != m.defaults {
		t.Errorf("GET: %s", body)
	}
	m2 := &mcpServer{state: m.state, repos: m.repos, defaults: m.defaults}
	m2.loadState()
	if m2.lim("client1") != (mcpLimits{1, 0, 2}) || m2.take("client1", 0) || m2.today("client1").Refused != 2 {
		t.Errorf("после перезапуска: %+v %+v", m2.lim("client1"), m2.today("client1"))
	}
	if code, body := do("PUT", "админ", `{"repository_id":"client1","limits":null}`); code != 200 ||
		m.limitsOf("client1") != m.defaults || !strings.Contains(body, `"custom":false`) {
		t.Errorf("общие пределы: %d %s", code, body)
	}
	m.admin = ""
	if w := httptest.NewRecorder(); func() int { s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/mcp/admin", nil)); return w.Code }() != 404 {
		t.Error("без токена панели ручки есть")
	}
}
