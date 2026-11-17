// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/warm.py (проверка прогрева исходников на синтетике: кеш теста, прежний коммит, по файлу)
package service

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

func put(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour) // старше SETTLE: файл чужого кеша дописан
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

// Горячий список – пути прежнего коммита: A есть в кеше теста на том же коммите, D (маркер «нет файла») между
// коммитами не менялся, B изменился, C не видно сравнению коммитов – B и C по файлу.
func TestWarmRepo(t *testing.T) {
	tmp := t.TempDir()
	own, peer := filepath.Join(tmp, "own"), filepath.Join(tmp, "peer")
	put(t, filepath.Join(own, "cfg/aaaa/files/src/cf/A.bsl"), "a")
	put(t, filepath.Join(own, "cfg/aaaa/files/src/cf/B.bsl"), "b-old")
	put(t, filepath.Join(own, "cfg/aaaa/files/src/cf/C.txt"), "c")
	put(t, filepath.Join(own, "cfg/aaaa/files/src/cf/D.bsl.404"), "")
	put(t, filepath.Join(peer, "cfg/bbbb/files/src/cf/A.bsl"), "a-peer")
	put(t, filepath.Join(own, "cfg/bbbb/_extensions_ordered.json"), "[]")

	var mu sync.Mutex
	fetched := map[string]bool{}
	repo := source.Open("cfg", "bbbb", "src/cf", filepath.Join(own, "cfg/bbbb"))
	repo.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		switch {
		case strings.HasSuffix(url, "/api/v1/git/compare"):
			return 200, []byte(`{"head_commit_sha": "bbbb", "base_commit_sha": "aaaa",
				"diffs": [{"old_path": "src/cf/B.bsl", "new_path": "src/cf/B.bsl"}]}`), nil
		case strings.HasSuffix(url, "/api/v1/git/file"):
			p, _ := body.(canon.Obj).Get("file_path")
			mu.Lock()
			fetched[canon.PyStr(p)] = true
			mu.Unlock()
			switch canon.PyStr(p) {
			case "src/cf/B.bsl":
				return 200, []byte("b-new"), nil
			case "src/cf/C.txt":
				return 400, []byte(`{"detail": "path 'src/cf/C.txt' does not exist in 'bbbb'"}`), nil
			}
		}
		return offlineCall(method, url, body, timeout, retries) // индексы коммита – без сети
	}
	w := &warmer{bases: []string{own, peer}, peer: peer, threads: 2, deadline: time.Now().Add(time.Minute),
		log: os.Stderr, listed: map[string]map[string]bool{}}
	line, did, err := w.warmRepo(repo, false)
	if err != nil || !did {
		t.Fatalf("warmRepo: %v %v", did, err)
	}
	if !strings.HasPrefix(line, "горячих 4, из кеша теста 1, с прежнего коммита 1, скачано 1, нет файла 1;") {
		t.Errorf("итог: %s", line)
	}
	if !fetched["src/cf/B.bsl"] || !fetched["src/cf/C.txt"] || fetched["src/cf/A.bsl"] || fetched["src/cf/D.bsl"] {
		t.Errorf("по файлу: %v", fetched)
	}
	files := filepath.Join(own, "cfg/bbbb/files/src/cf")
	for p, want := range map[string]string{"A.bsl": "a-peer", "B.bsl": "b-new", "D.bsl.404": "", "C.txt.404": ""} {
		if b, err := os.ReadFile(filepath.Join(files, p)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
	// индексы без сети не посчитаны – отметки «прогрето» нет, следующий прогон – снова
	st := warmStateOf(repo)
	if v, _ := get(st, "version").(int64); v != warmVersion || truthy(get(st, "files_at")) ||
		!truthy(get(st, "indexes_failed")) {
		t.Errorf("отметка: %s", canon.Encode(st))
	}
	if warmReady(repo) {
		t.Error("warmReady без индексов")
	}

	// отметка свежая и полная – коммит не трогается
	st = objSet(st, "files_at", "2026-10-30T00:00:00")
	st = objSet(st, "files_ts", float64(time.Now().Unix()))
	if err := source.WriteAtomic(filepath.Join(repo.Cache, warmState), canon.PyDumpsIndent(st, 1)); err != nil {
		t.Fatal(err)
	}
	if !warmReady(repo) {
		t.Error("warmReady с отметкой")
	}
	if _, did, err := w.warmRepo(repo, false); err != nil || did {
		t.Errorf("прогретый коммит: %v %v", did, err)
	}
	// целиком (full) после прогрева не целиком – греть снова, с общими модулями состава
	put(t, filepath.Join(files, "Configuration.xml"), "<Configuration><ChildObjects><CommonModule>Общий</CommonModule>"+
		"</ChildObjects></Configuration>")
	if line, did, err := w.warmRepo(repo, true); err != nil || !did || !strings.HasPrefix(line, "горячих 7,") {
		t.Errorf("целиком: %v %v %s", did, err, line)
	}
	if !fetched["src/cf/CommonModules/Общий.xml"] || !fetched["src/cf/CommonModules/Общий/Ext/Module.bsl"] {
		t.Errorf("общие модули: %v", fetched)
	}
}
