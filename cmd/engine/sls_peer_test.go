// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMain – и подставной исполнитель чата (ENGINE_TEST_SLS_PEER=1): тестовый бинарь, который запускает slsPeer.
func TestMain(m *testing.M) {
	if os.Getenv("ENGINE_TEST_SLS_PEER") == "1" {
		slsFakePeer()
		return
	}
	os.Exit(m.Run())
}

// slsFakePeer – /health; /brief – что пришло (метка сборки, тело) и окружение процесса; /exit – выйти.
func slsFakePeer() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /brief", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]string{"build": r.Header.Get(slsBuildHeader), "body": string(b),
			"ext": os.Getenv("ENGINE_SLS_EXT"), "home": os.Getenv("ENGINE_HOME"), "peer": os.Getenv("ENGINE_SLS_PEER"),
			"pid": strconv.Itoa(os.Getpid())})
	})
	mux.HandleFunc("POST /exit", func(http.ResponseWriter, *http.Request) { os.Exit(0) })
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), mux)
}

// /brief – исполнителю чата рядом: запускается первым запросом (без base.Ext, свой диск), живёт между запросами, вышел
// – запускается снова; бинаря нет – 503.
func TestSlsPeer(t *testing.T) {
	t.Setenv("ENGINE_TEST_SLS_PEER", "1")
	t.Setenv("ENGINE_SLS_PEER", "/app/chat/engine")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	home := filepath.Join(t.TempDir(), "peer")
	p := newSlsPeer(os.Args[0], home, port)
	t.Cleanup(p.stop)
	srv := httptest.NewServer(http.HandlerFunc(p.serve))
	defer srv.Close()
	ask := func() map[string]string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/brief", strings.NewReader("тело"))
		req.Header.Set(slsBuildHeader, "b1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var got map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTP %d: %v", resp.StatusCode, err)
		}
		return got
	}
	a := ask()
	if a["build"] != "b1" || a["body"] != "тело" || a["ext"] != "0" || a["home"] != home || a["peer"] != "" {
		t.Fatalf("исполнителю чата пришло: %v", a)
	}
	if b := ask(); b["pid"] != a["pid"] {
		t.Fatal("второй запрос – новый процесс")
	}
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	_, _ = http.Post("http://127.0.0.1:"+port+"/exit", "", nil)
	<-done
	if c := ask(); c["pid"] == a["pid"] {
		t.Fatal("вышедший процесс не запущен снова")
	}
	q := newSlsPeer(filepath.Join(home, "нет"), home, port)
	w := httptest.NewRecorder()
	q.serve(w, httptest.NewRequest(http.MethodPost, "/brief", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("бинаря нет – HTTP %d", w.Code)
	}
}
