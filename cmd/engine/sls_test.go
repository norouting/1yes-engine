// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"archive/tar"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
)

func slsTar(t *testing.T, files map[string]string, extra ...*tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for name, text := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range extra {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSlsUntar(t *testing.T) {
	root := t.TempDir()
	pack := slsTar(t, map[string]string{"cfg/x.git/HEAD": "ref: refs/heads/main\n", "src/x/abc/_catalog.json": "{}"})
	if err := slsUntar(bytes.NewReader(pack), root); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "src/x/abc/_catalog.json")); err != nil || string(b) != "{}" {
		t.Fatalf("кеш коммита: %q %v", b, err)
	}
	for _, bad := range [][]byte{
		slsTar(t, map[string]string{"../evil": "x"}),
		slsTar(t, map[string]string{"/etc/evil": "x"}),
		slsTar(t, nil, &tar.Header{Name: "cfg/link", Linkname: "/etc", Typeflag: tar.TypeSymlink}),
	} {
		if err := slsUntar(bytes.NewReader(bad), root); err == nil {
			t.Fatal("пакет с путём вне каталога или ссылкой разложен")
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil")); err == nil {
		t.Fatal("файл записан вне каталога")
	}
}

func TestSlsEnsure(t *testing.T) {
	src, root := t.TempDir(), t.TempDir()
	repo := t.TempDir()
	cfgGit(t, repo, "init", "-q", "-b", "main")
	cfgWrite(t, repo, map[string]string{"src/cf/Configuration.xml": "<?xml version=\"1.0\"?>"})
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "c")
	sha := cfgGit(t, repo, "rev-parse", "HEAD")
	clone := filepath.Join(root, "x.git")
	cfgGit(t, root, "clone", "-q", "--bare", repo, clone)
	if err := slsBuildStore(clone, filepath.Join(root, "pack", "cfg", "x"), 2); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	if err := tw.AddFS(os.DirFS(filepath.Join(root, "pack"))); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "x.tar"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(root, "disk")
	cache := source.CacheDir
	source.CacheDir = filepath.Join(disk, "src")
	t.Cleanup(func() { source.CacheDir = cache })
	p := &slsPacks{src: src, root: disk, locks: map[string]*sync.Mutex{}, stores: map[string]*slsStore{}}
	if _, _, _, err := p.ensure("y"); !errors.Is(err, errNoPack) {
		t.Fatalf("нет пакета: %v", err)
	}
	got, _, took, err := p.ensure("x")
	if err != nil || got != sha || took == 0 {
		t.Fatalf("первая раскладка: %s %v %v", got, took, err)
	}
	if got, _, took, err = p.ensure("x"); err != nil || got != sha || took != 0 {
		t.Fatalf("тёплый экземпляр раскладывает снова: %s %v %v", got, took, err)
	}
	rp, _ := p.open("x", sha)
	if b, ok, err := rp.Fetch("src/cf/Configuration.xml"); err != nil || !ok || string(b) != "<?xml version=\"1.0\"?>" {
		t.Fatalf("файл из клона: %q %v %v", b, ok, err)
	}
	if st := p.stats(); st.files != 1 {
		t.Fatalf("чтений файлов: %d", st.files)
	}

	// пакет в образе: клон читается на месте, кеши коммита – копия на диске
	baked := filepath.Join(root, "image")
	if err := slsBuildStore(clone, filepath.Join(baked, "cfg", "z"), 1); err != nil {
		t.Fatal(err)
	}
	cat := filepath.Join(baked, "src", "z", sha, "_catalog.json")
	if err := os.MkdirAll(filepath.Dir(cat), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cat, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(baked, "src", "z", sha, "files", "src", "cf", "М.bsl")
	if err := os.MkdirAll(filepath.Dir(mod), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, []byte("Процедура П()\nКонецПроцедуры\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.baked = baked
	if got, down, took, err := p.ensure("z"); err != nil || got != sha || down != 0 || took == 0 {
		t.Fatalf("пакет из образа: %s %v %v %v", got, down, took, err)
	}
	if b, err := os.ReadFile(filepath.Join(source.CacheDir, "z", sha, "_catalog.json")); err != nil || string(b) != "{}" {
		t.Fatalf("кеши из образа: %q %v", b, err)
	}
	// исходник коммита – ссылка на образ, остальные кеши – копия
	link := filepath.Join(source.CacheDir, "z", sha, "files", "src", "cf", "М.bsl")
	if to, err := os.Readlink(link); err != nil || to != mod {
		t.Fatalf("исходник из образа: %s %v", to, err)
	}
	if fi, err := os.Lstat(filepath.Join(source.CacheDir, "z", sha, "_catalog.json")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("каталог из образа – не копия: %v", err)
	}
	if p.dir("z") != filepath.Join(baked, "cfg", "z") || p.dir("x") != filepath.Join(disk, "cfg", "x") {
		t.Fatalf("хранилища: %s %s", p.dir("z"), p.dir("x"))
	}

	// кеши коммита – архивом в пакете (src.tar.zst): разложены на диск экземпляра
	wdir := filepath.Join(baked, "cfg", "w")
	if err := slsBuildStore(clone, wdir, 1); err != nil {
		t.Fatal(err)
	}
	var a bytes.Buffer
	zw, _ := zstd.NewWriter(&a)
	_, _ = zw.Write(slsTar(t, map[string]string{sha + "/_catalog.json": `{"w": 1}`, sha + "/xref/ab.json": "[]"}))
	_ = zw.Close()
	if err := os.WriteFile(filepath.Join(wdir, slsSrcArchive), a.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, down, took, err := p.ensure("w"); err != nil || got != sha || down != 0 || took == 0 {
		t.Fatalf("пакет из образа с архивом кешей: %s %v %v %v", got, down, took, err)
	}
	for name, want := range map[string]string{"_catalog.json": `{"w": 1}`, "xref/ab.json": "[]"} {
		if b, err := os.ReadFile(filepath.Join(source.CacheDir, "w", sha, name)); err != nil || string(b) != want {
			t.Fatalf("кеш %s из архива: %q %v", name, b, err)
		}
	}
}

// TestSlsStore – хранилище отвечает, как git: файлы байт в байт, поиск – тот же ответ, что у git grep (cfgSearch);
// блоки по 1 МБ (всё в одном) и по 256 байт (файл от половины блока – отдельно, от 4 КБ – потоком), списки кусков
// индекса – сжатые.
func TestSlsStore(t *testing.T) {
	for _, c := range []struct{ block, zmin, huge int }{{1 << 20, 64, 64 << 20}, {256, 1, 4096}} {
		t.Run(fmt.Sprintf("блок %d", c.block), func(t *testing.T) {
			block, zmin, huge := slsBlock, slsZMin, slsHuge
			slsBlock, slsZMin, slsHuge = c.block, c.zmin, c.huge
			t.Cleanup(func() { slsBlock, slsZMin, slsHuge = block, zmin, huge })
			slsStoreCase(t)
		})
	}
}

func slsStoreCase(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	cfgGit(t, root, "init", "-q", "-b", "main", repo)
	many := strings.Repeat("ЭтотОбъект.Записать();\n", cfgGrepCap+5)
	// куски индекса: «Страна = 1» и «Регистрации = 2» – в разных (между ними кусок без обоих), «Объект.СтранаРегистрации»
	// – в последнем
	big := strings.Repeat("Страна = 1;\n", slsTriChunk/16) + strings.Repeat("Пусто;\n", slsTriChunk/8) +
		strings.Repeat("Регистрации = 2;\n", slsTriChunk/16) + "Объект.СтранаРегистрации = 3;\n"
	// ~80 кусков индекса с одними и теми же триграммами: длинные списки кусков – сжатые
	long := strings.Repeat("Длинный.Модуль();\n", 80*slsTriChunk/30)
	cfgWrite(t, repo, map[string]string{
		"src/cf/Configuration.xml":                               "<?xml version=\"1.0\"?>\n<Configuration/>",
		"src/cf/Модуль.bsl":                                      "\ufeffПроцедура А()\r\n\tДвижения.Товары.Записать();\r\nКонецПроцедуры",
		"src/cf/Documents/Заказ.xml":                             "<Name>Заказ</Name>\n<Type>cfg:DocumentRef.Заказ</Type>\n",
		"src/cf/Documents/Заказ/Ext/ObjectModule.bsl":            "Движения.Товары.Записать();\nДвижения.Товары.Очистить();\n\nА(\"Заказ\");",
		"src/cf/Documents/Заказ/Forms/Форма/Ext/Form.xml":        "<DataPath>Объект.Товары</DataPath>\n",
		"src/cf/Documents/Заказ/Forms/Форма/Ext/Form/Module.bsl": "&НаКлиенте\nПроцедура П()\n\tА(); // Движения.Товары\nКонецПроцедуры\n",
		"src/cf/Roles/Р/Ext/Rights.xml":                          "<setForNewObjects>true</setForNewObjects>\n",
		"src/cf/CommonTemplates/Т/Ext/Template.bin":              "Движения\x00двоичный",
		"src/cf/CommonModules/Много/Ext/Module.bsl":              many,
		"src/cf/CommonModules/Большой/Ext/Module.bsl":            big,
		"src/cf/CommonModules/Длинный/Ext/Module.bsl":            long,
		"src/cfe/Расш/Configuration.xml":                         "<?xml version=\"1.0\"?>\n<ConfigurationExtensionPurpose>Customization<",
		"src/cfe/Расш/CommonModules/М/Ext/Module.bsl":            "&После(\"Записать\")\nПроцедура Расш_Записать()\nКонецПроцедуры",
		"src/cf/Битый.bsl":                                       "\xd0\xd0Движения.Товары\xff\nА\xe2\x82Записать",
		"src/cfx.bsl":                                            "Движения.Товары",
	})
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "c")
	sha := cfgGit(t, repo, "rev-parse", "HEAD")
	clone := filepath.Join(root, "c.git")
	cfgGit(t, root, "clone", "-q", "--bare", repo, clone)
	dir := filepath.Join(root, "store")
	if err := slsBuildStore(clone, dir, 3); err != nil {
		t.Fatal(err)
	}
	var queries []string
	for _, q := range [][2]string{
		{"Движения.Товары", ""}, {"Движения.Товары", "cf/**/*.bsl"}, {"Движения.Товары", "cfe/**/*.bsl"},
		{"Движения", "*"}, {".Товары", "cf/**/*.{bsl,xml}"}, {"Записать", "{cf,cfe}/**/*.bsl"},
		{"<?xml", "cf/Configuration.xml"}, {"<?xml", "cfe/*/Configuration.xml"}, {"А(", "cf/**/*.bsl"},
		{"Заказ<", "cf/Documents/*.xml"}, {"cfg:DocumentRef.Заказ<", "cf/**/*.xml"}, {"<setForNewObjects>true</setForNewObjects>",
			"cf/Roles/*/Ext/Rights.xml"}, {"Объект.Товары</DataPath>", "cf/**/Form.xml"}, {"ЭтотОбъект.Записать", ""},
		{"Записать", "cf/CommonModules/*/Ext/Module.bsl"}, {"Нет такого", ""}, {"А", ""}, {"", "cf/Documents/*.xml"},
		{"Очистить\nОчистить", ""}, {"Товары\nЗаказ", "cf/**"}, {"\ufeffПроцедура", ""}, {"двоичный", "*"},
		{"Конец", "Documents/**/*.bsl"}, {"Движения.Товары", "?rc/cfx.bsl"}, {".СтранаРегистрации", ""},
		{"Страна = 2", ""}, {"СтранаРегистрации = 3", "cf/**/*.bsl"}, {"(Движения.Товары", ""}, {".Товарыы", ""},
		{"кт.СтранаРегистрацииКонтрагента", ""}, {"Объект.СтранаРег", ""}, {"=\"Заказ\"", ""}, {"(\"Заказ\");", ""},
	} {
		b, _ := json.Marshal(map[string]string{"query": q[0], "path_glob": q[1]})
		queries = append(queries, string(b))
	}
	qf := filepath.Join(root, "queries.jsonl")
	if err := os.WriteFile(qf, []byte(strings.Join(queries, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	bad, err := slsVerify(clone, dir, qf, &out)
	if err != nil || bad != 0 {
		t.Fatalf("расхождений %d %v:\n%s", bad, err, out.String())
	}
	st, _ := slsOpenStore(dir)
	if st.commit != sha {
		t.Fatalf("коммит %s вместо %s", st.commit, sha)
	}
	if err := st.loadTri(); err != nil {
		t.Fatal(err)
	}
	packed := 0
	for _, w := range st.triZ {
		packed += bits.OnesCount64(w)
	}
	if packed == 0 || slsBlock < 1<<20 && len(st.blocks) < 4 {
		t.Fatalf("блоков %d, сжатых списков %d", len(st.blocks), packed)
	}
	for _, e := range st.ents { // большой файл – один в своём блоке
		if e.size >= int64(slsBlock/2) && (e.off != 0 || st.blocks[e.blk].size != e.size) {
			t.Fatalf("файл %s (%d байт) – в блоке %d с другими", e.path, e.size, e.blk)
		}
	}
	if ids, _, err := st.plan([]string{"*"}, "Страна = 2"); err != nil || len(ids) != 0 { // триграммы – в разных кусках
		t.Fatalf("отбор по кускам: %v %v", ids, err)
	}
	// все триграммы «.СтранаРегистрацииК» в последнем куске есть, а слова с таким началом нет
	if ids, _, err := st.plan([]string{"*"}, ".СтранаРегистрацииК"); err != nil || len(ids) != 0 {
		t.Fatalf("отбор по началу слова: %v %v", ids, err)
	}
	o := canon.O("repository_id", "x", "query", "ЭтотОбъект.Записать", "path_glob", "", "offset", 0, "limit", 1)
	if _, b, _ := st.call("POST", source.Templatize+"/code-search", o, 0, 0); !strings.Contains(string(b), "'coverage': 'partial'") &&
		!strings.Contains(string(b), `"coverage": "partial"`) {
		t.Fatalf("потолок поиска: %.300s", b)
	}
	for _, c := range []struct {
		ref, path string
		code      int
	}{{sha, "src/cf/Модуль.bsl", 200}, {sha, "src/cf/Нет.bsl", 400}, {strings.Repeat("0", 40), "src/cf/Модуль.bsl", 400},
		{"main", "src/cf/Модуль.bsl", 400}} {
		code, _, _ := st.call("POST", source.Distributor+"/api/v1/git/file", canon.O("ref", c.ref, "file_path", c.path), 0, 0)
		if code != c.code {
			t.Errorf("файл %s:%s – HTTP %d вместо %d", c.ref, c.path, code, c.code)
		}
	}
	// пакет помощника раздачи отчёта: те же файлы на коммите графа (ENGINE_SLS_COMMIT) – хранилище отвечает на нём, сверка
	// с клоном – та же
	graph := strings.Repeat("ab", 20)
	t.Setenv("ENGINE_SLS_COMMIT", graph)
	gdir := filepath.Join(root, "graph")
	if err := slsBuildStore(clone, gdir, 2); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if bad, err := slsVerify(clone, gdir, qf, &out); err != nil || bad != 0 {
		t.Fatalf("на коммите графа расхождений %d %v:\n%s", bad, err, out.String())
	}
	gst, _ := slsOpenStore(gdir)
	if gst.commit != graph {
		t.Fatalf("коммит хранилища %s вместо коммита графа", gst.commit)
	}
	for ref, want := range map[string]int{graph: 200, sha: 400} {
		code, _, _ := gst.call("POST", source.Distributor+"/api/v1/git/file", canon.O("ref", ref, "file_path",
			"src/cf/Модуль.bsl"), 0, 0)
		if code != want {
			t.Errorf("файл на %s – HTTP %d вместо %d", ref, code, want)
		}
	}
	t.Setenv("ENGINE_SLS_COMMIT", "не коммит")
	if err := slsBuildStore(clone, filepath.Join(root, "bad"), 1); err == nil {
		t.Fatal("ENGINE_SLS_COMMIT не коммит – принят")
	}
}

func TestSlsWild(t *testing.T) {
	for _, c := range []struct {
		p, t string
		ok   bool
	}{
		{"*cf/**/*.bsl", "src/cf/М.bsl", false}, {"*cf/**/*.bsl", "src/cf/a/b/М.bsl", true},
		{"*cf/**/*.bsl", "src/cfe/a/М.bsl", false}, {"*cf/Documents/*.xml", "src/cf/Documents/a/Forms/F.xml", true},
		{"*.bsl", "a/b.bsl", true}, {"*.bsl", "a/b.bsl.x", false}, {"a?c", "abc", true}, {"a?c", "ac", false},
		{"**/x", "x", false}, {"a**b", "a/c/b", true}, {"*cf/**", "src/cf/", true},
	} {
		if slsWild(c.p, c.t) != c.ok {
			t.Errorf("slsWild(%q, %q) = %v", c.p, c.t, !c.ok)
		}
	}
	// возврат к последней звезде – то же, что перебор хвостов (прежняя рекурсия)
	var rec func(p, t string) bool
	rec = func(p, t string) bool {
		for p != "" {
			switch p[0] {
			case '?':
				if t == "" {
					return false
				}
				p, t = p[1:], t[1:]
			case '*':
				p = strings.TrimLeft(p, "*")
				for k := 0; k <= len(t); k++ {
					if rec(p, t[k:]) {
						return true
					}
				}
				return false
			default:
				if t == "" || t[0] != p[0] {
					return false
				}
				p, t = p[1:], t[1:]
			}
		}
		return t == ""
	}
	r := rand.New(rand.NewPCG(1, 2))
	word := func(abc string, n int) string {
		b := make([]byte, r.IntN(n))
		for i := range b {
			b[i] = abc[r.IntN(len(abc))]
		}
		return string(b)
	}
	for range 20000 {
		p, s := word("ab/*?", 8), word("ab/", 10)
		if slsWild(p, s) != rec(p, s) {
			t.Fatalf("slsWild(%q, %q) = %v, перебор – %v", p, s, slsWild(p, s), rec(p, s))
		}
	}
}

func TestSlsID(t *testing.T) {
	for id, want := range map[string]bool{"erp26-vendor": true, "c-0a1b2c3d4e": true, "": false, "-x": false, "Erp": false,
		"a/b": false, "../x": false} {
		if slsID(id) != want {
			t.Errorf("slsID(%q) = %v", id, !want)
		}
	}
}

func TestSlsDownload(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789абв"), 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"t1","expires_in":3600}`))
		case r.Header.Get("X-YaCloud-SubjectToken") != "t1":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path != "/b/x.tar":
			w.WriteHeader(http.StatusNotFound)
		default:
			http.ServeContent(w, r, "x.tar", time.Time{}, bytes.NewReader(data))
		}
	}))
	defer srv.Close()
	was := []any{slsStorage, slsMetadata, slsGetChunk}
	slsStorage, slsMetadata, slsGetChunk = srv.URL, srv.URL+"/token", 1000
	t.Cleanup(func() {
		slsStorage, slsMetadata, slsGetChunk = was[0].(string), was[1].(string), was[2].(int64)
	})
	dst := filepath.Join(t.TempDir(), "x.tar")
	if err := slsDownload("b", "x.tar", dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); !bytes.Equal(b, data) {
		t.Fatalf("скачано %d байт из %d, совпадает %v", len(b), len(data), strings.HasPrefix(string(data), string(b)))
	}
	if err := slsDownload("b", "y.tar", dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(fmt.Sprint("нет объекта: ", err))
	}
}

// TestSlsCompileDisk – итоги проверки компиляции из кеша коммита читает только сборка исполнителя, которая их записала.
func TestSlsCompileDisk(t *testing.T) {
	if slsBuildID() == "" {
		t.Fatal("нет Go build ID исполнителя")
	}
	cache := source.CacheDir
	source.CacheDir = t.TempDir()
	t.Cleanup(func() { source.CacheDir = cache })
	dir := filepath.Join(source.CacheDir, "x", "abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(slsCompile{Build: "b1", Errs: map[string][]rt.CompileErr{"k": {{Text: "т", Proc: "П", Line: 2}}}})
	if err := os.WriteFile(filepath.Join(dir, slsCompileFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if d := (&slsPacks{}).disk("x", "abc"); d != nil {
		t.Fatal("итоги без номера сборки")
	}
	if d := (&slsPacks{build: "b2"}).disk("x", "abc"); d == nil || d.Len() != 0 {
		t.Fatal("итоги другой сборки")
	}
	p := &slsPacks{build: "b1"}
	if d := p.disk("x", "abc"); d == nil || d.Len() != 1 || p.disk("x", "abc") != d {
		t.Fatal("итоги своей сборки")
	}
	if err := p.saveDisk("x", "abc"); err != nil { // ничего не прибавилось – файл тот же
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, slsCompileFile)); string(got) != string(b) {
		t.Fatalf("файл итогов: %s", got)
	}
}

// TestSlsStoreFormat1 – пакет прежнего формата (файл по одному flate, индекс без сжатия) читается: файлы и поиск – те
// же, что у нового.
func TestSlsStoreFormat1(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	cfgGit(t, root, "init", "-q", "-b", "main", repo)
	cfgWrite(t, repo, map[string]string{
		"src/cf/Модуль.bsl":  "Процедура А()\n\tДвижения.Товары.Записать();\nКонецПроцедуры\n",
		"src/cf/Пусто.bsl":   "",
		"src/cf/Много.bsl":   strings.Repeat("ЭтотОбъект.Записать();\n", 2000),
		"src/cf/Т.bin":       "Движения\x00двоичный",
		"src/cf/Длинный.bsl": strings.Repeat("Длинный.Модуль();\n", 80*slsTriChunk/30),
	})
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "c")
	clone := filepath.Join(root, "c.git")
	cfgGit(t, root, "clone", "-q", "--bare", repo, clone)
	block, zmin := slsBlock, slsZMin
	slsBlock, slsZMin = 256, 1
	t.Cleanup(func() { slsBlock, slsZMin = block, zmin })
	dir := filepath.Join(root, "v2")
	if err := slsBuildStore(clone, dir, 2); err != nil {
		t.Fatal(err)
	}
	st, err := slsOpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	packed := 0
	if err := st.loadTri(); err == nil {
		for _, w := range st.triZ {
			packed += bits.OnesCount64(w)
		}
	}
	if packed == 0 {
		t.Fatal("в индексе нет сжатых списков")
	}
	old := filepath.Join(root, "v1")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	var dat bytes.Buffer
	idx := binary.AppendUvarint(append([]byte(slsStoreMagic1), st.commit...), uint64(len(st.ents)))
	for i, e := range st.ents {
		b, err := st.read(int32(i))
		if err != nil {
			t.Fatal(err)
		}
		var c bytes.Buffer
		fw, _ := flate.NewWriter(&c, flate.DefaultCompression)
		_, _ = fw.Write(b)
		_ = fw.Close()
		idx = append(binary.AppendUvarint(idx, uint64(len(e.path))), e.path...)
		idx = binary.AppendUvarint(binary.AppendUvarint(binary.AppendUvarint(idx, uint64(dat.Len())), uint64(c.Len())),
			uint64(len(b)))
		idx = append(idx, map[bool]byte{true: 1, false: 0}[e.text])
		dat.Write(c.Bytes())
	}
	head := binary.LittleEndian.AppendUint32([]byte(slsTriMagic3), uint32(len(st.chunks)))
	head = binary.LittleEndian.AppendUint32(head, uint32(len(st.tris)))
	for _, f := range st.chunks {
		head = binary.LittleEndian.AppendUint32(head, uint32(f))
	}
	for _, k := range st.tris {
		head = binary.LittleEndian.AppendUint32(head, k)
	}
	var lists []byte
	for k := range st.tris {
		head = binary.LittleEndian.AppendUint64(head, uint64(len(lists)))
		l, err := st.list(k)
		if err != nil {
			t.Fatal(err)
		}
		lists = append(lists, l...)
	}
	head = binary.LittleEndian.AppendUint64(head, uint64(len(lists)))
	for name, b := range map[string][]byte{"files.idx": idx, "files.dat": dat.Bytes(), "trigrams.idx": append(head,
		lists...)} {
		if err := os.WriteFile(filepath.Join(old, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ost, err := slsOpenStore(old)
	if err != nil || ost.blocks != nil {
		t.Fatalf("прежний формат: %v", err)
	}
	for i := range st.ents {
		a, _ := st.read(int32(i))
		b, err := ost.read(int32(i))
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("файл %s: %q вместо %q (%v)", st.ents[i].path, b, a, err)
		}
	}
	for _, q := range []string{"Движения.Товары", "Записать", "двоичный", "Нет такого", "А"} {
		h1, p1, err1 := st.search([]string{"*"}, q)
		h2, p2, err2 := ost.search([]string{"*"}, q)
		if err1 != nil || err2 != nil || p1 != p2 || fmt.Sprint(h1) != fmt.Sprint(h2) || len(h1) == 0 && q == "Записать" {
			t.Fatalf("поиск %q: %d и %d строк (%v %v)", q, len(h1), len(h2), err1, err2)
		}
	}
	if ost.triZ != nil {
		t.Fatal("индекс без сжатия – со сжатыми списками")
	}
}
