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
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
)

// Строка «cpu» /proc/stat: простой – idle и iowait, всё время – первые 8 полей (guest уже входит в user).
func TestCPUTimes(t *testing.T) {
	if idle, total, ok := cpuTimes("cpu  100 5 50 800 40 3 2 0 70 0"); !ok || idle != 840 || total != 1000 {
		t.Fatalf("простой %d из %d, %v", idle, total, ok)
	}
	for _, bad := range []string{"", "cpu0 1 2 3 4 5", "cpu 1 2 x 4 5", "cpu 1 2"} {
		if _, _, ok := cpuTimes(bad); ok {
			t.Errorf("разобрано %q", bad)
		}
	}
}

// Свободные ядра – среднее простоя последних замеров на число ядер; до второго замера (и без /proc/stat) машина
// свободна.
func TestCPUFree(t *testing.T) {
	p := filepath.Join(t.TempDir(), "stat")
	c := &cpuFree{path: p, ncpu: 8, n: 2}
	if c.sample() || !math.IsInf(c.free(), 1) {
		t.Fatal("без /proc/stat машина не свободна")
	}
	for i, x := range []struct {
		idle, busy uint64
		free       float64
	}{{0, 0, math.Inf(1)}, {100, 100, 4}, {100, 200, 2}, {200, 200, 4}} {
		if err := os.WriteFile(p, fmt.Appendf(nil, "cpu  %d 0 0 %d 0 0 0 0 0 0\ncpu0 1 1 1 1\n", x.busy, x.idle),
			0o600); err != nil {
			t.Fatal(err)
		}
		if !c.sample() {
			t.Fatalf("замер %d не прочитан", i)
		}
		if f := c.free(); f != x.free {
			t.Errorf("замер %d: свободных ядер %v, ждали %v", i, f, x.free)
		}
	}
}

// В engine sls уходит запрос конфигурации с пакетом, когда занята очередь проверок, сценариев или ядра машины; запросы
// /cfg/*, доли раздачи и запросы без base.Ext – всегда здесь.
func TestOffloadable(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	cpu := &cpuFree{ncpu: 8}
	packs := filepath.Join(t.TempDir(), "packs.json")
	if err := os.WriteFile(packs, []byte(`{"client1":"c"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &checkServer{parallel: make(chan struct{}, 1), mcp: &mcpServer{scen: make(chan struct{}, 1)},
		off: &offloadConf{packs: &offloadPacks{path: packs}, free: 2, cpu: cpu}}
	busy := func(want string) {
		t.Helper()
		q := &checkRequest{RepositoryID: "client1"}
		why, ok := s.offloadable(q)
		if ok != (want != "") || q.busy != ok || !strings.Contains(why, want) {
			t.Fatalf("занято %v (%q), ждали %q", ok, why, want)
		}
	}
	busy("")
	s.parallel <- struct{}{}
	busy("проверок 1 из 1")
	for name, q := range map[string]*checkRequest{"нет пакета": {RepositoryID: "erp"},
		"/cfg": {RepositoryID: "client1", cfg: true}, "доля": {RepositoryID: "client1", Shard: &checkShard{}}} {
		if _, ok := s.offloadable(q); ok || q.busy {
			t.Errorf("%s: ушёл бы в engine sls", name)
		}
	}
	base.Ext = false
	if _, ok := s.offloadable(&checkRequest{RepositoryID: "client1"}); ok {
		t.Error("без base.Ext ушёл бы в engine sls")
	}
	base.Ext = true
	<-s.parallel
	s.mcp.scen <- struct{}{}
	busy("сценариев 1 из 1")
	<-s.mcp.scen
	cpu.idle = []float64{0.1}
	busy("свободных ядер 0.8")
	s.off.free = 0.5
	busy("")
}

// Файл пакетов перечитывается при смене; испорченный – прежний список, удалённый – пусто.
func TestOffloadPacks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packs.json")
	p := &offloadPacks{path: path}
	if len(p.get()) != 0 {
		t.Fatal("без файла есть пакеты")
	}
	put := func(body string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Now().Add(-time.Hour)
	put(`{"a":"1","b":"2"}`, t0)
	if got := p.get(); got["a"] != "1" || got["b"] != "2" {
		t.Fatalf("пакеты %v", got)
	}
	put(`{"a":"3"}`, t0.Add(time.Minute))
	if got := p.get(); got["a"] != "3" || len(got) != 1 {
		t.Fatalf("после смены файла – %v", got)
	}
	put(`{"a":`, t0.Add(2*time.Minute))
	if got := p.get(); got["a"] != "3" {
		t.Fatalf("испорченный файл – %v, ждали прежний", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := p.get(); len(got) != 0 {
		t.Fatalf("файл удалён, а пакеты %v", got)
	}
}

// Ответ engine sls: отчёт – what и markdown; тяжёлый сверх порога вызывающего – ему как есть, иначе – собирать здесь;
// без отчёта – ошибка (прогон здесь).
func TestOffloadParse(t *testing.T) {
	heavy := []byte(`{"heavy":{"contexts":120,"after":4.1},"took":4.2}`)
	for _, caller := range []int{0, 120, 200} {
		if o, err := offloadParse(heavy, caller); err != nil || !o.here {
			t.Errorf("порог вызывающего %d: %+v %v – не здесь", caller, o, err)
		}
	}
	if o, err := offloadParse(heavy, 100); err != nil || o.here || !bytes.Equal(o.raw, heavy) {
		t.Errorf("сверх порога вызывающего: %+v %v", o, err)
	}
	done := []byte(`{"what":"Ч","markdown":"М","result":null,"took":1}`)
	if o, err := offloadParse(done, 0); err != nil || o.here || o.what != "Ч" || o.markdown != "М" ||
		!bytes.Equal(o.raw, done) {
		t.Errorf("отчёт: %+v %v", o, err)
	}
	for _, bad := range []string{`{"error":"x","took":1}`, `[`, `{"what":"Ч"}`} {
		if _, err := offloadParse([]byte(bad), 0); err == nil {
			t.Errorf("принят ответ %s", bad)
		}
	}
}

// Запрос в engine sls: тело сборщика с offload {graph} вместо graph, порог heavy – меньший из порога раздачи и порога
// вызывающего, сжато, с токеном; ответ не 200 – ошибка.
func TestOffloadSend(t *testing.T) {
	var mu sync.Mutex // ответ сервера и порог в его запросе
	var reply []byte
	code := http.StatusOK
	var heavy int
	set := func(c int, b string) {
		mu.Lock()
		code, reply = c, []byte(b)
		mu.Unlock()
	}
	got := func() int {
		mu.Lock()
		defer mu.Unlock()
		return heavy
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer секрет" || r.Header.Get("Content-Encoding") != "gzip" ||
			r.Header.Get("Content-Type") != "application/octet-stream" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(z)
		var q checkRequest
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&q); err != nil || q.Offload == nil || q.Shard != nil || q.Commit != "c" {
			t.Errorf("запрос в engine sls: %v %s", err, b)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, msg := checkSpec(&q); msg != "" || q.Offload.fo == nil || q.Offload.prof == nil {
			t.Errorf("offload.graph: %q", msg)
		}
		mu.Lock()
		defer mu.Unlock()
		heavy = q.Heavy
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(code)
		zw := gzip.NewWriter(w)
		_, _ = zw.Write(reply)
		_ = zw.Close()
	}))
	defer srv.Close()
	tok := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tok, []byte("секрет\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &shardConf{urls: []string{srv.URL}, of: 2, min: 30, token: tok, client: srv.Client()}
	body := map[string]json.RawMessage{"repository_id": json.RawMessage(`"client1"`), "base": json.RawMessage(`"Документ.А"`),
		"commit": json.RawMessage(`"c"`), "graph": json.RawMessage(`{"fo":{"values":{},"sources":{},"notes":[]},"profile":{}}`)}
	set(http.StatusOK, `{"what":"Ч","markdown":"М","result":null,"took":1}`)
	for _, x := range [][2]int{{0, 30}, {10, 10}, {100, 30}} {
		if o, err := c.offload(srv.URL, body, x[0]); err != nil || o.markdown != "М" || got() != x[1] {
			t.Errorf("порог вызывающего %d: %+v %v, порог в engine sls %d, ждали %d", x[0], o, err, got(), x[1])
		}
	}
	if _, ok := body["offload"]; ok || body["graph"] == nil {
		t.Error("тело сборщика изменено")
	}
	set(http.StatusOK, `{"heavy":{"contexts":120,"after":4},"took":4}`)
	if o, err := c.offload(srv.URL, body, 100); err != nil || o.here || string(o.raw) != `{"heavy":{"contexts":120,"after":4},"took":4}` {
		t.Errorf("тяжёлый сверх порога вызывающего: %+v %v", o, err)
	}
	set(http.StatusConflict, `{"error":"пакет на другом коммите"}`)
	if _, err := c.offload(srv.URL, body, 0); err == nil || !strings.Contains(err.Error(), "HTTP 409") {
		t.Errorf("ответ 409 принят: %v", err)
	}
}
