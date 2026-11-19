// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/core/rt"
)

type snapshotTestTransport func(*http.Request) (*http.Response, error)

func (f snapshotTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Загрузка набора прогрева зависит от маршрута и объекта, даже если артефакт опубликован для того же снимка.
func TestSnapshotScenarioHotRouting(t *testing.T) {
	const object = "Справочник.Предмет"
	repo, _ := snapTestRepo(t, map[string]string{"src/cf/Configuration.xml": "<Configuration/>\n",
		"src/cf/Catalogs/Предмет.xml": "<Catalog/>"})
	bucket, work := t.TempDir(), t.TempDir()
	d := snapTestDiff(t, repo, "", false, "", filepath.Join(work, "a.tar.zst"))
	ref := snapshotRef{"test", d["version"].(string), "full"}
	if err := snapshotPackLocal(filepath.Join(bucket, "bucket"), "test", "base", ref.Version, "",
		filepath.Join(work, "a.tar.zst"), "", ""); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(bucket))
	for _, tc := range []struct {
		name, route, configured, object string
		wantHot                         int32
	}{
		{"ordinary", "scenario", object, object, 1},
		{"another object", "scenario", object, "Справочник.Другой", 0},
		{"disabled", "scenario", "", object, 0},
		{"heavy", "compare", object, object, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hotReads, compileReads atomic.Int32
			transport := snapshotTestTransport(func(r *http.Request) (*http.Response, error) {
				switch name := filepath.Base(r.URL.Path); {
				case name == "hot-v1.dat":
					hotReads.Add(1)
				case strings.HasPrefix(name, "compile-"):
					compileReads.Add(1)
				}
				rec := httptest.NewRecorder()
				files.ServeHTTP(rec, r)
				return rec.Result(), nil
			})
			api := &snapshotAPI{
				sourceID: "test", scratch: t.TempDir(), hotObject: tc.configured, procs: 1,
				views: map[snapshotRef]*snapshotView{},
				origin: &snapOrigin{bucket: "bucket", refresh: time.Now().Add(time.Hour),
					client: &http.Client{Transport: transport}},
			}
			defer api.clear()
			body, err := json.Marshal(map[string]any{
				"repository_id": "test", "a": ref, "b": ref, "scenario": mcpArgs{Object: tc.object},
			})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			api.serve(w, httptest.NewRequest(http.MethodPost, "/snapshots/"+tc.route, bytes.NewReader(body)))
			if api.views[ref] == nil || hotReads.Load() != tc.wantHot {
				t.Fatalf("HTTP %d, запросов набора %d, ждали %d: %s", w.Code, hotReads.Load(), tc.wantHot, w.Body)
			}
			if tc.route == "compare" && compileReads.Load() != 0 {
				t.Fatal("отчёт запросил итоги компиляции отдельного сценария")
			}
		})
	}
}

func TestSnapshotIncompletePublication(t *testing.T) {
	const version = "1111111111111111111111111111111111111111"
	const parent = "2222222222222222222222222222222222222222"
	origin, scratch := t.TempDir(), t.TempDir()
	api := &snapshotAPI{
		origin: &snapOrigin{local: origin}, sourceID: "test", scratch: scratch,
		views: map[snapshotRef]*snapshotView{},
	}
	request := func(layout, suffix string) int {
		body := `{"repository_id":"test","a":{"version":"` + version + `","layout":"` + layout +
			`"},"scenario":{"object":"Справочник.Предмет"}}` + suffix
		rec := httptest.NewRecorder()
		api.serve(rec, httptest.NewRequest(http.MethodPost, "/snapshots/scenario", strings.NewReader(body)))
		return rec.Code
	}
	if status := request("full", ""); status != http.StatusNotFound {
		t.Fatalf("отсутствующий снимок: HTTP %d", status)
	}
	if status := request("full", "{}"); status != http.StatusBadRequest {
		t.Fatalf("два JSON в запросе: HTTP %d", status)
	}
	for layout, base := range map[string]string{"full": "", "delta": parent} {
		dir := filepath.Join(origin, "test", layout, version)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		manifest, err := json.Marshal(snapManifest{
			Format: snapFormat, Version: version, Parent: base,
			Artifacts: map[string]snapObject{snapTreeName: {Size: 1, SHA256: strings.Repeat("0", 64)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, snapManifestName), manifest, 0600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if status := request(layout, ""); status != http.StatusBadGateway {
				t.Fatalf("неполная публикация %s: HTTP %d", layout, status)
			}
			if _, err := os.Stat(filepath.Join(scratch, "test", layout, version)); !os.IsNotExist(err) {
				t.Fatalf("после сбоя остался кеш %s: %v", layout, err)
			}
			if len(api.views) != 0 {
				t.Fatal("неполная публикация попала в кеш")
			}
		}
	}
}

// Итоги проверки компиляции снимка (compile.json) берутся, только если их посчитала эта сборка исполнителя.
func TestSnapshotCompileDisk(t *testing.T) {
	build := slsBuildID()
	if build == "" {
		t.Skip("сборка исполнителя не известна")
	}
	origin := t.TempDir()
	api := &snapshotAPI{origin: &snapOrigin{local: origin}}
	write := func(b string) {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if err := json.NewEncoder(zw).Encode(slsCompile{Build: b, Errs: map[string][]rt.CompileErr{"m": nil}}); err != nil {
			t.Fatal(err)
		}
		zw.Close()
		if err := os.WriteFile(filepath.Join(origin, snapshotCompileFile(build)), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if n := api.compileDisk("").Len(); n != 0 {
		t.Fatalf("без compile.json итогов %d", n)
	}
	write(build)
	if n := api.compileDisk("").Len(); n != 1 {
		t.Fatalf("итогов своей сборки %d, ждали 1", n)
	}
	write("другая")
	if n := api.compileDisk("").Len(); n != 0 {
		t.Fatalf("итогов чужой сборки %d", n)
	}
}

// Набор прогрева не должен обслуживать чтения из другого снимка или частично сохранённого объекта.
func TestSnapshotHotPack(t *testing.T) {
	files := snapObject{Size: 8, SHA256: strings.Repeat("a", 64)}
	index := snapObject{Size: 8, SHA256: strings.Repeat("b", 64)}
	artifacts := map[string]snapObject{"files.dat": files, "trigrams.idx": index}
	for _, defect := range []string{"нет", "чужой хеш", "обрезан", ""} {
		t.Run(defect, func(t *testing.T) {
			origin, dir := t.TempDir(), t.TempDir()
			api := &snapshotAPI{origin: &snapOrigin{local: origin}}
			const key = "snapshot/"
			if err := os.Mkdir(filepath.Join(origin, key), 0700); err != nil {
				t.Fatal(err)
			}
			data, err := newSnapCached(strings.NewReader("01234567"), files.Size, 4, filepath.Join(dir, "data"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { data.Close() })
			tri, err := newSnapCached(strings.NewReader("abcdefgh"), index.Size, 4, filepath.Join(dir, "index"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { tri.Close() })
			if defect != "нет" {
				hash := index.SHA256
				if defect == "чужой хеш" {
					hash = files.SHA256
				}
				var buf bytes.Buffer
				zw := gzip.NewWriter(&buf)
				if err := json.NewEncoder(zw).Encode([]snapshotHotPart{
					{"files.dat", files.SHA256, 4, []int64{0}},
					{"trigrams.idx", hash, 4, []int64{1}},
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := zw.Write([]byte("0123efgh")); err != nil {
					t.Fatal(err)
				}
				if err := zw.Close(); err != nil {
					t.Fatal(err)
				}
				packed := buf.Bytes()
				if defect == "обрезан" {
					packed = packed[:len(packed)-4]
				}
				if err := os.WriteFile(filepath.Join(origin, key, "hot-v1.dat"), packed, 0600); err != nil {
					t.Fatal(err)
				}
			}
			n, err := api.loadHotPack(key, artifacts, data, tri)
			if defect == "" {
				if err != nil || n != 8 || data.got[0] == nil || tri.got[1] == nil {
					t.Fatalf("набор не попал в кеш: %d, %v", n, err)
				}
			} else if err == nil || len(data.got) != 0 || len(tri.got) != 0 {
				t.Fatalf("неполный или чужой набор попал в кеш: %d, %v", n, err)
			}
			for _, tc := range []struct {
				cache *snapCached
				want  string
			}{{data, "01234567"}, {tri, "abcdefgh"}} {
				got := make([]byte, len(tc.want))
				if _, err := tc.cache.ReadAt(got, 0); err != nil || string(got) != tc.want {
					t.Fatalf("чтение с догрузкой: %q, %v", got, err)
				}
			}
		})
	}
}
