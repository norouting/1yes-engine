// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServeMCPProtocol(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ready","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"nope"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := ServeMCP(&Env{}, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("строка не JSON: %s", l)
		}
		got[string(mustJSON(m["id"]))] = m
	}
	if len(got) != 4 {
		t.Fatalf("ответов %d, ждали 4: %s", len(got), out.String())
	}
	if v := got["1"]["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Fatalf("версия протокола: %v", v)
	}
	names := map[string]bool{}
	for _, x := range got["2"]["result"].(map[string]any)["tools"].([]any) {
		names[x.(map[string]any)["name"].(string)] = true
	}
	for _, n := range []string{"find_object", "object_info", "read_code", "find_code", "read", "run_scenario", "ready"} {
		if !names[n] {
			t.Fatalf("нет инструмента %s: %v", n, names)
		}
	}
	if len(names) != 7 {
		t.Fatalf("инструментов %d, ждали ровно 7: %v", len(names), names)
	}
	if !strings.Contains(out.String(), "пиши ответ") || got["4"]["error"] == nil {
		t.Fatalf("tools/call или ошибка метода: %s", out.String())
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestCodeToolsBench(t *testing.T) {
	m := &MCP{}
	m.once.Do(func() { m.tools = []Tool{{Name: "grep"}, {Name: "glob"}, {Name: "read"}, {Name: "search_code"}} })
	for code, want := range map[string]string{"grep": "find_object,object_info,run_scenario,ready,grep,glob,read",
		"bare": "ready,grep,glob,read"} {
		var names []string
		for _, x := range (&Env{MCP: m, Code: code}).Tools() {
			names = append(names, x.Name)
		}
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("инструменты замера %s: %s", code, got)
		}
	}
	for _, s := range []string{systemGeneralGrep, systemGeneralBare, timeGeneralDeepGrep} {
		if strings.Contains(s, "read_code") || strings.Contains(s, "find_code") || strings.Contains(s, "Вызывает") {
			t.Fatalf("в промпте замера остались инструменты кода исполнителя: %s", s)
		}
	}
	for _, w := range []string{"find_object", "object_info", "run_scenario"} {
		if strings.Contains(systemGeneralBare, w) {
			t.Fatalf("в промпте замера bare остался инструмент исполнителя %s", w)
		}
	}
}

// /mcp общего чата пускает только токены на все графы: токен клиента на свой граф – отказ, как и неверный.
func TestMCPAuthAllGraphsOnly(t *testing.T) {
	gb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Token string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch b.Token {
		case "все":
			_, _ = w.Write([]byte(`{"access":{"all_graphs":true,"repository_ids":["x"]}}`))
		case "клиент":
			_, _ = w.Write([]byte(`{"access":{"all_graphs":false,"repository_ids":["client1","*"]}}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer gb.Close()
	a := &MCPAuth{ValidateURL: gb.URL, Env: "dev", TTL: time.Minute, Client: gb.Client()}
	for token, want := range map[string]bool{"все": true, "клиент": false, "нет": false} {
		if got, err := a.Allowed(token); err != nil || got != want {
			t.Errorf("%s: %v %v, ждали %v", token, got, err, want)
		}
	}
	s := &Server{MCPAuth: a}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/mcp?repository_id=client1", strings.NewReader(`{}`))
	r.Header.Set("Authorization", "Bearer клиент")
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "/engine/mcp") {
		t.Errorf("клиентский токен: %d %s", rec.Code, rec.Body.String())
	}
}
