// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

// Запрос чата в engine sls: сжат, с токеном, поля – как разбирает /brief (с base.Ext чата); ответ не 200 – ошибка.
func TestChatBriefPost(t *testing.T) {
	var mu sync.Mutex
	code, args := http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer секрет" || r.Header.Get("Content-Encoding") != "gzip" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(z)
		var q slsBriefRequest
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&q); err != nil || q.RepositoryID != "client1" || q.Commit != "c" || q.Object != "Документ.А" ||
			q.Ext != base.Ext || q.Offload == nil {
			t.Errorf("запрос /brief: %v %s", err, b)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, _, msg := graphAnswers(q.Offload.Graph, "offload.graph"); msg != "" {
			t.Error(msg)
		}
		mu.Lock()
		defer mu.Unlock()
		args = q.Args
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(code)
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte(`{"markdown":"Журнал","took":1}`))
		_ = zw.Close()
	}))
	defer srv.Close()
	tok := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tok, []byte("секрет\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &shardConf{token: tok, client: srv.Client()}
	graph := json.RawMessage(`{"fo":{"values":{},"sources":{},"notes":[]},"profile":{}}`)
	if out, err := chatBriefPost(c, srv.URL, "client1", "c", graph, "Документ.А", `{"action":"post"}`); err != nil ||
		out != "Журнал" {
		t.Fatalf("ответ %q %v", out, err)
	}
	mu.Lock()
	if args != `{"action":"post"}` {
		t.Errorf("аргументы инструмента %q", args)
	}
	code = http.StatusConflict
	mu.Unlock()
	if _, err := chatBriefPost(c, srv.URL, "client1", "c", graph, "Документ.А", "{}"); err == nil ||
		!strings.Contains(err.Error(), "HTTP 409") {
		t.Fatalf("ответ 409 принят: %v", err)
	}
}

// /brief отказывает до пакета: тело не разобрано, нет offload или конфигурации, base.Ext чата другой.
func TestSlsBriefRejects(t *testing.T) {
	s := &checkServer{parallel: make(chan struct{}, 1)}
	graph := `{"fo":{"values":{},"sources":{},"notes":[]},"profile":{}}`
	for _, c := range []struct {
		body string
		code int
		msg  string
	}{
		{`{"repository_id":"client1","patch":1}`, 400, "не разобран"},
		{`{"repository_id":"client1","commit":"c"}`, 400, "offload"},
		{`{"repository_id":"../x","offload":{"graph":` + graph + `}}`, 400, "repository_id"},
		{`{"repository_id":"client1","offload":{"graph":{"fo":{}}}}`, 400, "offload.graph"},
		{`{"repository_id":"client1","offload":{"graph":` + graph + `},"ext":` + map[bool]string{true: "false",
			false: "true"}[base.Ext] + `}`, 409, "base.Ext"},
	} {
		w := httptest.NewRecorder()
		s.slsBrief(w, httptest.NewRequest("POST", "/brief", strings.NewReader(c.body)))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.msg) {
			t.Errorf("%s: %d %s, ждали %d с %q", c.body, w.Code, w.Body.String(), c.code, c.msg)
		}
	}
}

// engine sls с меткой сборки принимает /check и /brief только от той же сборки (иначе 409 – прогон у вызывающего);
// вызывающий шлёт свою метку.
func TestSlsSameBuild(t *testing.T) {
	saved := buildCommit
	defer func() { buildCommit = saved }()
	buildCommit = "a"
	s := &checkServer{parallel: make(chan struct{}, 1)}
	for name, h := range map[string]http.HandlerFunc{"/check": s.slsCheck, "/brief": s.slsBrief} {
		for _, got := range []string{"", "b", "a"} {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("POST", name, strings.NewReader("{}"))
			if got != "" {
				r.Header.Set(slsBuildHeader, got)
			}
			h(w, r)
			refused := w.Code == http.StatusConflict && strings.Contains(w.Body.String(), "сборка экземпляра a")
			if refused != (got != "a") {
				t.Errorf("%s от сборки %q: %d %s", name, got, w.Code, w.Body.String())
			}
		}
	}
	var mu sync.Mutex
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Get(slsBuildHeader)
		mu.Unlock()
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv.Close()
	if _, _, _, err := (&shardConf{client: srv.Client()}).send(srv.URL, map[string]json.RawMessage{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got != "a" {
		t.Errorf("метка сборки в запросе %q", got)
	}
}
