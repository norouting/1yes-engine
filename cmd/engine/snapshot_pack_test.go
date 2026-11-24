// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const snapTestID = "test"

// snapTestRepo – git-репо выгрузки с файлами first; коммит.
func snapTestRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	repo := t.TempDir()
	cfgGit(t, repo, "init", "-q", "-b", "main")
	cfgWrite(t, repo, files)
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "fixture")
	return repo, cfgGit(t, repo, "rev-parse", "HEAD")
}

// snapTestDiff – архив загрузчика (engine snapshot diff) для версии рабочего дерева или коммита rev.
func snapTestDiff(t *testing.T, repo, rev string, worktree bool, parentTree, out string) map[string]any {
	t.Helper()
	files, _, read, err := snapCollect(repo, rev, worktree, false, "")
	if err != nil {
		t.Fatal(err)
	}
	tree := map[string]string{}
	for p, f := range files {
		tree[p] = f.entry
	}
	v, err := snapTreeID(tree)
	if err != nil {
		t.Fatal(err)
	}
	res, err := snapWriteDiff(files, tree, v, parentTree, out, read)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Версия снимка – тот же хеш дерева, что у git, на путях с «-», «.», вложенными каталогами, исполняемым файлом и ссылкой.
func TestSnapshotTreeIDMatchesGit(t *testing.T) {
	repo, _ := snapTestRepo(t, map[string]string{
		"src/cf/Configuration.xml": "<Configuration/>\n",
		"src/cf/a-b.xml":           "1",
		"src/cf/a.b":               "2",
		"src/cf/a/c.xml":           "3",
		"src/cf/a0":                "4",
		"src/cf/CommonModules/Общий/Ext/Module.bsl":    "Процедура П() КонецПроцедуры\n",
		"src/cfe/Расш/Configuration.xml":               "<Configuration/>\n",
		"src/cfe/Расш/Catalogs/Предмет/Ext/Module.bsl": "",
	})
	if err := os.Chmod(filepath.Join(repo, "src/cf/a0"), 0o755); err != nil {
		t.Fatal(err)
	}
	// ссылки: на файл, битая и на каталог – в снимке цель ссылки, по ней не ходим
	for name, target := range map[string]string{"link": "a0", "dangling": "нет-такого", "dirlink": "a"} {
		if err := os.Symlink(target, filepath.Join(repo, "src/cf", name)); err != nil {
			t.Fatal(err)
		}
	}
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "modes")
	files, _, _, err := snapCollect(repo, "", false, false, "")
	if err != nil {
		t.Fatal(err)
	}
	tree := map[string]string{}
	for p, f := range files {
		tree[p] = f.entry
	}
	got, err := snapTreeID(tree)
	if err != nil {
		t.Fatal(err)
	}
	if want := cfgGit(t, repo, "rev-parse", "HEAD^{tree}"); got != want {
		t.Fatalf("хеш дерева %s, у git %s", got, want)
	}
	if got, want := snapBlobID([]byte("Процедура П() КонецПроцедуры\n")),
		cfgGit(t, repo, "rev-parse", "HEAD:src/cf/CommonModules/Общий/Ext/Module.bsl"); got != want {
		t.Fatalf("хеш файла %s, у git %s", got, want)
	}
	// тот же каталог без git – та же версия
	dirFiles, _, dirRead, err := snapCollect(repo, "", false, true, "")
	if err != nil {
		t.Fatal(err)
	}
	for p, f := range dirFiles {
		if tree[p] != f.entry {
			t.Fatalf("%s: каталог %q, git %q", p, f.entry, tree[p])
		}
	}
	if len(dirFiles) != len(tree) {
		t.Fatalf("файлов в каталоге %d, в git %d", len(dirFiles), len(tree))
	}
	if _, err := snapWriteDiff(dirFiles, tree, got, "", filepath.Join(t.TempDir(), "a.tar.zst"), dirRead); err != nil {
		t.Fatalf("архив из каталога: %v", err)
	}
	// файл «a» и каталог «a/» – не дерево git, даже когда между ними в сортировке «a-b»
	if _, err := snapTreeID(map[string]string{"a": tree["src/cf/a0"], "a-b": tree["src/cf/a0"],
		"a/c": tree["src/cf/a0"]}); err == nil {
		t.Fatal("файл и каталог с одним именем приняты")
	}
}

// Цепочка база → дельта → уплотнение: файлы и поиск по дельте – как по полной сборке той же версии, уплотнение
// побайтно равно полной сборке, версия, не совпавшая с деревом, отклоняется.
func TestSnapshotPackChain(t *testing.T) {
	const (
		keep    = "src/cf/CommonModules/Общий/Ext/Module.bsl"
		change  = "src/cf/Catalogs/Предмет/Ext/ObjectModule.bsl"
		removed = "src/cf/Documents/Проба/Ext/ObjectModule.bsl"
		added   = "src/cfe/Расш/CommonModules/Новый/Ext/Module.bsl"
	)
	repo, _ := snapTestRepo(t, map[string]string{
		"src/cf/Configuration.xml": "<Configuration/>\n",
		keep:                       "Процедура Метка() КонецПроцедуры\n",
		change:                     "// было Метка\n",
		removed:                    "Метка();\n",
	})
	root, work := t.TempDir(), t.TempDir()
	base := snapTestDiff(t, repo, "", false, "", filepath.Join(work, "base.tar.zst"))
	v1 := base["version"].(string)
	if base["mode"] != "base" {
		t.Fatalf("первая загрузка – %v", base["mode"])
	}
	if err := snapshotPackLocal(root, snapTestID, "base", v1, "", filepath.Join(work, "base.tar.zst"), "", ""); err != nil {
		t.Fatal(err)
	}
	// правка без коммита: рабочее дерево с неотслеживаемым файлом
	cfgWrite(t, repo, map[string]string{change: "// стало Другое\n", added: "Метка();\n"})
	if err := os.Remove(filepath.Join(repo, removed)); err != nil {
		t.Fatal(err)
	}
	parentTree := filepath.Join(root, snapshotRef{snapTestID, v1, "full"}.prefix(), snapTreeName)
	d := snapTestDiff(t, repo, "", true, parentTree, filepath.Join(work, "delta.tar.zst"))
	v2 := d["version"].(string)
	if d["mode"] != "delta" || d["files"] != 2 || d["deleted"] != 1 {
		t.Fatalf("дельта: %v", d)
	}
	if status := cfgGit(t, repo, "status", "--porcelain"); !strings.Contains(status, "??") {
		t.Fatalf("загрузчик тронул индекс пользователя: %q", status)
	}
	// чужая версия – сборщик не публикует
	err := snapshotPackLocal(root, snapTestID, "delta", v1, "", filepath.Join(work, "delta.tar.zst"), v1, "full")
	if !errors.Is(err, errSnapVersion) {
		t.Fatalf("неверная версия собралась: %v", err)
	}
	if err := snapshotPackLocal(root, snapTestID, "delta", v2, "", filepath.Join(work, "delta.tar.zst"), v1, "full"); err != nil {
		t.Fatal(err)
	}
	// эталон – полная сборка той же версии
	full := snapTestDiff(t, repo, "", true, "", filepath.Join(work, "full.tar.zst"))
	if full["version"] != v2 {
		t.Fatalf("полная сборка – другая версия %v", full["version"])
	}
	fullRoot := t.TempDir()
	if err := snapshotPackLocal(fullRoot, snapTestID, "base", v2, "", filepath.Join(work, "full.tar.zst"), "", ""); err != nil {
		t.Fatal(err)
	}
	open := func(root string, r snapshotRef) *snapshotView {
		api := &snapshotAPI{origin: &snapOrigin{local: root}, scratch: t.TempDir(), views: map[snapshotRef]*snapshotView{}}
		t.Cleanup(api.clear)
		v, err := api.load(r, map[snapshotRef]bool{}, false)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	layered := open(root, snapshotRef{snapTestID, v2, "delta"})
	whole := open(fullRoot, snapshotRef{snapTestID, v2, "full"})
	if !reflect.DeepEqual(layered.tree, whole.tree) {
		t.Fatal("дерево дельты не равно дереву полной сборки")
	}
	for _, p := range []string{keep, change, removed, added} {
		got, ok, err := layered.store.file(p)
		want, wantOK, wantErr := whole.store.file(p)
		if err != nil || wantErr != nil || ok != wantOK || !bytes.Equal(got, want) {
			t.Fatalf("%s: слои отличаются от полной сборки", p)
		}
	}
	for _, q := range []string{"Метка", "Другое", "было"} {
		got, gp, err := layered.store.search(nil, q)
		want, wp, werr := whole.store.search(nil, q)
		if err != nil || werr != nil || gp != wp || !reflect.DeepEqual(got, want) {
			t.Fatalf("поиск %q по слоям отличается от полной сборки", q)
		}
	}
	// уплотнение цепочки – тот же слой, что полная сборка
	if err := snapshotPackLocal(root, snapTestID, "compact", v2, "", "", v2, "delta"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"files.idx", "files.dat", "trigrams.idx", snapTreeName} {
		a, _ := os.ReadFile(filepath.Join(root, snapshotRef{snapTestID, v2, "full"}.prefix(), name))
		b, _ := os.ReadFile(filepath.Join(fullRoot, snapshotRef{snapTestID, v2, "full"}.prefix(), name))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Fatalf("%s уплотнения отличается от полной сборки", name)
		}
	}
	// ничего не изменилось – загружать нечего
	same := snapTestDiff(t, repo, "", true, filepath.Join(root, snapshotRef{snapTestID, v2, "delta"}.prefix(), snapTreeName),
		filepath.Join(work, "same.tar.zst"))
	if same["mode"] != "none" {
		t.Fatalf("без изменений: %v", same)
	}
}

// Слой, не согласованный со своим деревом (файл изменён, а в слое его нет; удаление без пометки), не открывается.
func TestSnapshotCheckLayer(t *testing.T) {
	st := &slsStore{byPath: map[string]int32{"a": 0}}
	parent := map[string]string{"a": "1", "b": "2", "c": "3"}
	for name, tc := range map[string]struct {
		tree    map[string]string
		deleted []string
		ok      bool
	}{
		"согласован":         {map[string]string{"a": "9", "b": "2"}, []string{"c"}, true},
		"изменён без файла":  {map[string]string{"a": "9", "b": "8"}, []string{"c"}, false},
		"удалён без пометки": {map[string]string{"a": "9", "b": "2"}, nil, false},
		"пометка лишняя":     {map[string]string{"a": "9", "b": "2", "c": "3"}, []string{"c"}, false},
	} {
		if _, err := snapCheckLayer(st, tc.tree, parent, tc.deleted); (err == nil) != tc.ok {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestSnapshotURLAllowList(t *testing.T) {
	t.Setenv("ENGINE_SNAPSHOT_URL_HOSTS", "storage.yandexcloud.net,127.0.0.1")
	for u, ok := range map[string]bool{
		"https://storage.yandexcloud.net/b/k?X-Amz-Signature=1": true,
		"http://127.0.0.1:8080/b/k":                             true,
		"http://storage.yandexcloud.net/b/k":                    false,
		"https://169.254.169.254/latest":                        false,
		"https://user@storage.yandexcloud.net/b/k":              false,
		"file:///etc/passwd":                                    false,
	} {
		if snapURLOK(u) != ok {
			t.Fatalf("%s: ждали %v", u, ok)
		}
	}
}

// snapTestStore – «S3» с подписанными ссылками: GET (с Range) и PUT по пути.
func snapTestStore(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sig") != "ok" {
			http.Error(w, "подпись", 403)
			return
		}
		if r.Method == http.MethodPut {
			p := filepath.Join(dir, filepath.FromSlash(r.URL.Path))
			if _, err := os.Stat(p); err == nil && r.Header.Get("If-None-Match") == "*" {
				http.Error(w, "есть", http.StatusPreconditionFailed)
				return
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Error(err)
			}
			b, _ := io.ReadAll(r.Body)
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Error(err)
			}
			return
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ENGINE_SNAPSHOT_URL_HOSTS", "127.0.0.1")
	return srv, dir
}

// /pack по ссылкам и сценарий «до/после» по X-Engine-Config: слои записаны по ссылкам на запись, прочитаны по ссылкам
// на чтение, экземпляр не знает бакета.
func TestSnapshotPackAndConfigOverURLs(t *testing.T) {
	srv, store := snapTestStore(t)
	sign := func(key string) string { return srv.URL + "/" + key + "?sig=ok" }
	repo, _ := snapTestRepo(t, map[string]string{
		"src/cf/Configuration.xml":            "<Configuration/>\n",
		"src/cf/Catalogs/Предмет.xml":         "<Catalog/>\n",
		"src/cf/Catalogs/Предмет/Ext/Mod.bsl": "Метка();\n",
	})
	api := &snapshotAPI{scratch: t.TempDir(), procs: 1, views: map[snapshotRef]*snapshotView{},
		origin: &snapOrigin{urls: map[string]string{}, client: srv.Client()}}
	defer api.clear()
	layerDoc := func(r snapshotRef) snapLayerDoc {
		kind := "base"
		if r.Layout == "delta" {
			kind = "delta"
		}
		d := snapLayerDoc{"version": r.Version, "kind": kind}
		for _, n := range snapLayerObjects {
			d[n] = sign("cfg/" + r.prefix() + n)
		}
		return d
	}
	pack := func(mode string, version string, archive string, layers []snapLayerDoc, out snapshotRef) *httptest.ResponseRecorder {
		t.Helper()
		body := map[string]any{"mode": mode, "id": snapTestID, "version": version, "layers": layers,
			"out": map[string]string{}}
		if archive != "" {
			b, err := os.ReadFile(archive)
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(store, "incoming", filepath.Base(archive))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
			body["source"] = sign("incoming/" + filepath.Base(archive))
		}
		outs := body["out"].(map[string]string)
		for _, n := range snapLayerObjects {
			outs[n] = sign("cfg/" + out.prefix() + n)
		}
		outs["deleted"] = sign("cfg/" + out.prefix() + "deleted")
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		api.servePack(rec, httptest.NewRequest(http.MethodPost, "/pack", bytes.NewReader(raw)))
		return rec
	}
	work := t.TempDir()
	b := snapTestDiff(t, repo, "", false, "", filepath.Join(work, "a.tar.zst"))
	a := snapshotRef{snapTestID, b["version"].(string), "full"}
	if rec := pack("base", a.Version, filepath.Join(work, "a.tar.zst"), nil, a); rec.Code != 200 {
		t.Fatalf("/pack base: %d %s", rec.Code, rec.Body)
	}
	cfgWrite(t, repo, map[string]string{"src/cf/Catalogs/Предмет/Ext/Mod.bsl": "Другое();\n"})
	d := snapTestDiff(t, repo, "", true, filepath.Join(store, "cfg", a.prefix(), snapTreeName), filepath.Join(work, "b.tar.zst"))
	bv := snapshotRef{snapTestID, d["version"].(string), "delta"}
	if rec := pack("delta", a.Version, filepath.Join(work, "b.tar.zst"), []snapLayerDoc{layerDoc(a)}, bv); rec.Code != 422 {
		t.Fatalf("/pack с чужой версией: %d %s", rec.Code, rec.Body)
	}
	if rec := pack("delta", bv.Version, filepath.Join(work, "b.tar.zst"), []snapLayerDoc{layerDoc(a)}, bv); rec.Code != 200 {
		t.Fatalf("/pack delta: %d %s", rec.Code, rec.Body)
	}
	// повтор той же сборки (ответ потерялся) – объекты уже записаны, запись «один раз» не мешает
	if rec := pack("delta", bv.Version, filepath.Join(work, "b.tar.zst"), []snapLayerDoc{layerDoc(a)}, bv); rec.Code != 200 {
		t.Fatalf("повтор /pack delta: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(store, "cfg", bv.prefix(), "deleted")); err != nil {
		t.Fatal("deleted не записан")
	}
	cfg, _ := json.Marshal(map[string]any{"id": snapTestID, "snapshots": []map[string]any{
		{"role": "version", "version": bv.Version, "layers": []snapLayerDoc{layerDoc(a), layerDoc(bv)}},
		{"role": "base", "version": a.Version, "layers": []snapLayerDoc{layerDoc(a)}},
	}})
	call := func(header string) *httptest.ResponseRecorder {
		q := &slsRequest{RepositoryID: "test", mcpArgs: mcpArgs{Object: "Справочник.Предмет"}}
		rec := httptest.NewRecorder()
		api.serveConfig(rec, header, q)
		return rec
	}
	rec := call(base64.RawURLEncoding.EncodeToString(cfg))
	if rec.Code == 400 || api.views[a] == nil || api.views[bv] == nil {
		t.Fatalf("«до/после» по ссылкам: %d %s", rec.Code, rec.Body)
	}
	if got := api.views[bv].tree["src/cf/Catalogs/Предмет/Ext/Mod.bsl"]; got != snapBlobID([]byte("Другое();\n")) {
		t.Fatalf("версия «после» – не та: %s", got)
	}
	// то же полем тела – цепочки не влезают в предел заголовка шлюза
	api.clear()
	var inBody snapConfig
	if err := json.Unmarshal(cfg, &inBody); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	api.serveConfig(rec, "", &slsRequest{RepositoryID: "test", mcpArgs: mcpArgs{Object: "Справочник.Предмет"},
		EngineConfig: &inBody})
	if rec.Code == 400 || api.views[bv] == nil {
		t.Fatalf("снимки в теле: %d %s", rec.Code, rec.Body)
	}
	// без repository_id в теле (вызов через /call/<app>/scenario?config=...) – id берётся из снимков
	api.clear()
	rec = httptest.NewRecorder()
	api.serveConfig(rec, base64.RawURLEncoding.EncodeToString(cfg), &slsRequest{mcpArgs: mcpArgs{Object: "Справочник.Предмет"}})
	if rec.Code == 400 || api.views[bv] == nil {
		t.Fatalf("без repository_id в теле: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(api.origin.urls[a.prefix()+"files.dat"], "sig=ok") {
		t.Fatal("ссылка слоя не зарегистрирована")
	}
	// истёкшая подпись – понятная ошибка, а не «нет снимка»
	api.clear()
	bad, _ := json.Marshal(map[string]any{"id": snapTestID, "layers": []snapLayerDoc{
		func() snapLayerDoc { d := layerDoc(a); d[snapManifestName] = srv.URL + "/x?sig=no"; return d }()}})
	if rec := call(base64.RawURLEncoding.EncodeToString(bad)); rec.Code != 502 || !strings.Contains(rec.Body.String(), "403") {
		t.Fatalf("истёкшая ссылка: %d %s", rec.Code, rec.Body)
	}
	if rec := call("не base64"); rec.Code != 400 {
		t.Fatalf("испорченный заголовок: %d", rec.Code)
	}
}
