// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Снимки конфигурации в Object Storage (только Go): версия – хеш дерева выгрузки (snapshot_tree.go), слой – полный
// (full: base, compact) или дельта поверх родителя (delta), объекты слоя – <id>/<layout>/<версия>/<имя> (snapshot_pack.go
// собирает их). Слои читаются кусками с кешем на диске экземпляра; версия не меняется, поэтому кеш не сбрасывается.
//
// Откуда слои:
//   - POST /scenario с полем тела engine_config или заголовком X-Engine-Config (sls.go) – цепочки слоёв и подписанные
//     ссылки на их объекты от вызывающего; у экземпляра прав на бакет нет. snapshots с ролями base и version –
//     «до/после» одним запросом. Открытая версия остаётся в кеше экземпляра: доступ к id проверяет вызывающий;
//   - POST /snapshots/scenario и /snapshots/compare – пилот: бакет ENGINE_SNAPSHOT_BUCKET с правами сервисного
//     аккаунта (или каталог ENGINE_SNAPSHOT_ROOT) и одна конфигурация ENGINE_SNAPSHOT_REPOSITORY.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

var errSnapshotNotFound = errors.New("снимок не опубликован")

var procStart = time.Now()

// snapConfigHeader – заголовок запроса со слоями (JSON в base64url).
const snapConfigHeader = "X-Engine-Config"

// procCPU – процессорное время процесса (user+sys), с: доля расчёта в холодном старте
func procCPU() float64 {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e9
}

// snapshotRef – слой: конфигурация, версия и раскладка (full – полный, delta – дельта).
type snapshotRef struct {
	ID      string `json:"-"`
	Version string `json:"version"`
	Layout  string `json:"layout"`
}

func (r snapshotRef) valid() bool {
	return slsID(r.ID) && len(r.Version) == 40 && isHex(r.Version) && strings.ToLower(r.Version) == r.Version &&
		(r.Layout == "full" || r.Layout == "delta")
}

func (r snapshotRef) prefix() string {
	return r.ID + "/" + r.Layout + "/" + r.Version + "/"
}

// snapLayerDoc – слой в engine_config (X-Engine-Config) и /pack: "version", "kind" (base, compact, delta) и ссылки на объекты слоя
// по именам (files.idx, files.dat, trigrams.idx, tree.json.gz, manifest.json; необязательные – hot.dat,
// compile.json.gz; прочие – не нужны исполнителю и пропускаются).
type snapLayerDoc map[string]string

func (l snapLayerDoc) ref(id string) (snapshotRef, error) {
	r := snapshotRef{ID: id, Version: l["version"]}
	switch l["kind"] {
	case "base", "compact", "full":
		r.Layout = "full"
	case "delta":
		r.Layout = "delta"
	}
	if !r.valid() {
		return r, fmt.Errorf("слой: version – хеш дерева (40 знаков hex), kind – base, compact или delta")
	}
	return r, nil
}

// snapObjectKey – имя объекта слоя в хранилище по имени в запросе; ok false – исполнителю объект не нужен.
func snapObjectKey(name string) (string, bool) {
	switch name {
	case "files.idx", "files.dat", "trigrams.idx", snapTreeName, snapManifestName:
		return name, true
	case "hot.dat":
		return "hot-v1.dat", true
	case "compile.json.gz":
		return snapshotCompileFile(slsBuildID()), true
	}
	return "", false
}

type snapshotView struct {
	version string
	store   *slsStore
	repo    *source.Repo
	tree    map[string]string
	disk    *rt.CompileDisk // итоги проверки компиляции модулей для сценария, рядом с манифестом
}
type snapshotAPI struct {
	origin                      *snapOrigin
	sourceID, scratch, instance string
	hotObject                   string
	procs                       int
	mu                          sync.Mutex
	views                       map[snapshotRef]*snapshotView
}

// registerSnapshotAPI – POST /pack всегда; пилотные /snapshots/* – если задан бакет или каталог снимков.
func registerSnapshotAPI(mux *http.ServeMux, procs int) (*snapshotAPI, error) {
	local, bucket := os.Getenv("ENGINE_SNAPSHOT_ROOT"), os.Getenv("ENGINE_SNAPSHOT_BUCKET")
	id := os.Getenv("ENGINE_SNAPSHOT_REPOSITORY")
	pilot := local != "" || bucket != ""
	if pilot && (!slsID(id) || bucket != "" && (strings.ContainsAny(bucket, "/\\?#@") || local != "")) {
		return nil, fmt.Errorf("нужен один источник снимков и его repository_id")
	}
	home := filepath.Dir(source.CacheDir)
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(home, "snapshots-")
	if err != nil {
		return nil, err
	}
	a := &snapshotAPI{sourceID: id, scratch: tmp, instance: filepath.Base(tmp), procs: procs,
		views: map[snapshotRef]*snapshotView{}, origin: &snapOrigin{local: local, bucket: bucket,
			urls:   map[string]string{},
			slots:  make(chan struct{}, max(envInt("ENGINE_SNAPSHOT_S3_CONC", 32), 1)),
			client: &http.Client{Transport: snapTransport(), Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}
	if os.Getenv("ENGINE_SNAPSHOT_HOT_PACK") == "1" {
		a.hotObject = strings.TrimSpace(os.Getenv("ENGINE_SNAPSHOT_HOT_OBJECT"))
	}
	if pilot {
		mux.HandleFunc("POST /snapshots/scenario", a.serve)
		mux.HandleFunc("POST /snapshots/compare", a.serve)
	}
	mux.HandleFunc("POST /pack", a.servePack)
	return a, nil
}
func (a *snapshotAPI) clear() {
	for _, v := range a.views {
		if f, ok := v.store.dat.(io.Closer); ok {
			f.Close()
		}
		if f, ok := v.store.triSrc.(io.Closer); ok {
			f.Close()
		} else if f, ok := v.store.tri.(io.Closer); ok {
			f.Close()
		}
	}
	clear(a.views)
	entries, _ := os.ReadDir(a.scratch)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "pack-") {
			os.RemoveAll(filepath.Join(a.scratch, e.Name()))
		}
	}
}

// register – ссылки слоёв цепочки (снизу вверх: полный, затем дельты); верхний слой.
func (a *snapshotAPI) register(id string, layers []snapLayerDoc) (snapshotRef, error) {
	var top snapshotRef
	if len(layers) == 0 || len(layers) > 9 {
		return top, fmt.Errorf("цепочка – от 1 до 9 слоёв")
	}
	for i, l := range layers {
		r, err := l.ref(id)
		if err != nil {
			return top, err
		}
		if (i == 0) != (r.Layout == "full") {
			return top, fmt.Errorf("цепочка: внизу – полный слой (base или compact), выше – только delta")
		}
		for name, u := range l {
			key, ok := snapObjectKey(name)
			if name == "version" || name == "kind" || !ok {
				continue
			}
			if !snapURLOK(u) {
				return top, fmt.Errorf("слой %.12s: %s – подписанная ссылка на объект в хранилище", r.Version, name)
			}
			a.origin.sign(r.prefix()+key, u)
		}
		top = r
	}
	return top, nil
}

// Манифест и все пути объектов выдаёт доверенный загрузчик. В запросе есть только id и точная версия.
func (a *snapshotAPI) load(r snapshotRef, path map[snapshotRef]bool, hot bool) (*snapshotView, error) {
	if v := a.views[r]; v != nil {
		return v, nil
	}
	if !r.valid() || path[r] || len(path) >= 9 {
		return nil, fmt.Errorf("недопустимая цепочка слоёв")
	}
	path[r] = true
	defer delete(path, r)
	key := r.prefix()
	in, err := a.origin.open(key + snapManifestName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errSnapshotNotFound
	}
	if err != nil {
		return nil, err
	}
	var m snapManifest
	err = json.NewDecoder(io.LimitReader(in, 8<<20)).Decode(&m)
	in.Close()
	if err != nil {
		return nil, err
	}
	if m.Format != snapFormat || m.Version != r.Version || (m.Parent == "") != (r.Layout == "full") {
		return nil, fmt.Errorf("манифест не соответствует запрошенной версии")
	}
	dir := filepath.Join(a.scratch, r.ID, r.Layout, r.Version)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	loaded := false
	defer func() {
		if !loaded {
			os.RemoveAll(dir)
		}
	}()
	var prior *snapshotView
	if m.Parent != "" {
		// версия – содержимое: полный слой той же версии читается вместо дельты
		prior, err = a.load(snapshotRef{r.ID, m.Parent, "full"}, path, hot)
		if errors.Is(err, errSnapshotNotFound) {
			prior, err = a.load(snapshotRef{r.ID, m.Parent, "delta"}, path, hot)
		}
		if errors.Is(err, errSnapshotNotFound) {
			return nil, fmt.Errorf("родитель %s не опубликован", m.Parent)
		}
		if err != nil {
			return nil, fmt.Errorf("родитель: %w", err)
		}
	}
	if err = a.origin.materialize(key+snapTreeName, filepath.Join(dir, "tree.gz"), m.Artifacts[snapTreeName]); err != nil {
		return nil, err
	}
	tree, err := snapReadTree(filepath.Join(dir, "tree.gz"))
	if err != nil {
		return nil, err
	}
	// trigrams.idx из S3 заранее целиком не качается (у ERP 261 МБ одним потоком – 14–21 с): поиск читает его
	// кусками по ходу (ниже). Хеш индекса тогда не сверяется: объекты снимка неизменяемы (политика бакета
	// запрещает перезапись), куски проверяет Content-Range.
	remote := a.origin.remote(key)
	names := []string{"files.idx", "trigrams.idx"}
	tri, ok := m.Artifacts["trigrams.idx"]
	if remote {
		if !ok || tri.Size < 0 {
			return nil, fmt.Errorf("нет trigrams.idx")
		}
		names = names[:1]
	}
	for _, f := range names {
		if err = a.origin.materialize(key+f, filepath.Join(dir, f), m.Artifacts[f]); err != nil {
			return nil, err
		}
	}
	obj, ok := m.Artifacts["files.dat"]
	if !ok || obj.Size < 0 {
		return nil, fmt.Errorf("нет files.dat")
	}
	var data io.ReaderAt = &snapRange{a.origin, key + "files.dat", obj.Size, false}
	// блоки модулей – куски по 128 КБ с кешем на диске: Range поштучно – 503 SlowDown, кусками по 1 МБ – лишние
	// ~100 МБ при полосе экземпляра ~12 МБ/с; холодный сценарий ERP 37 → 22 с вместе с индексом (19.11)
	if kb := envInt("ENGINE_SNAPSHOT_DAT_CHUNK_KB", 128); kb > 0 && remote {
		if data, err = newSnapCached(data, obj.Size, int64(kb)<<10, filepath.Join(dir, "files.dat.part")); err != nil {
			return nil, err
		}
		defer func() {
			if !loaded {
				data.(io.Closer).Close()
			}
		}()
	}
	if !remote {
		file, err := os.Open(filepath.Join(a.origin.local, key, "files.dat"))
		if err != nil {
			return nil, err
		}
		data = file
		defer func() {
			if !loaded {
				file.Close()
			}
		}()
	}
	st, err := slsOpenStoreData(dir, data)
	if err != nil {
		return nil, err
	}
	if remote {
		// списки нужных триграмм разбросаны по индексу: тысячи Range по списку медленнее целого файла (замер
		// 19.11: 2222 чтения – 52 с холодного старта против 37 с), поэтому – кусками по 64 КБ с кешем на диске (4 МБ – лишние ~100 МБ)
		src := &snapRange{a.origin, key + "trigrams.idx", tri.Size, true}
		st.triSrc = src
		if kb := envInt("ENGINE_SNAPSHOT_TRI_CHUNK_KB", 64); kb > 0 {
			if st.triSrc, err = newSnapCached(src, tri.Size, int64(kb)<<10, filepath.Join(dir, "trigrams.idx.part")); err != nil {
				return nil, err
			}
			defer func() {
				if !loaded {
					st.triSrc.(io.Closer).Close()
				}
			}()
		}
	}
	if st.commit != r.Version {
		return nil, fmt.Errorf("версия в files.idx не совпадает")
	}
	var parentTree map[string]string
	if prior != nil {
		parentTree = prior.tree
		st.parent = prior.store
	}
	if st.deleted, err = snapCheckLayer(st, tree, parentTree, m.Deleted); err != nil {
		return nil, err
	}
	if hot && remote {
		dataCache, _ := st.dat.(*snapCached)
		indexCache, _ := st.triSrc.(*snapCached)
		if n, err := a.loadHotPack(key, m.Artifacts, dataCache, indexCache); err != nil {
			log.Printf("snapshot: горячий набор недоступен: %v", err)
		} else {
			log.Printf("snapshot: горячий набор %d байт", n)
		}
	}
	rp := source.Open(r.ID, r.Version, "src/cf", filepath.Join(dir, "derived"))
	rp.Call = st.call
	view := &snapshotView{version: r.Version, store: st, repo: rp, tree: tree}
	a.views[r] = view
	loaded = true
	return view, nil
}

// snapReadTree – дерево версии из tree.json.gz.
func snapReadTree(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	var tree map[string]string
	if err = json.NewDecoder(io.LimitReader(gz, 512<<20)).Decode(&tree); err != nil {
		return nil, err
	}
	return tree, nil
}

func snapshotCompileFile(build string) string {
	return fmt.Sprintf("compile-%x.json.gz", sha256.Sum256([]byte(build)))
}

// compileDisk – итоги проверки компиляции модулей снимка рядом с манифестом, если их посчитала эта
// сборка исполнителя (как _compile_ext.json пакета в образе); иначе пустые – копятся в процессе.
// Холодный сценарий ERP без них ~5,5 с CPU тратит на ModuleCompileErrs (профиль 19.11).
func (a *snapshotAPI) compileDisk(key string) *rt.CompileDisk {
	build := slsBuildID()
	if build == "" {
		return nil
	}
	var f slsCompile
	if in, err := a.origin.open(key + snapshotCompileFile(build)); err == nil {
		zr, err := gzip.NewReader(io.LimitReader(in, 64<<20))
		if err == nil {
			defer zr.Close()
			if err = json.NewDecoder(io.LimitReader(zr, 64<<20)).Decode(&f); err != nil || f.Build != build {
				f.Errs = nil
			}
		}
		in.Close()
	}
	d := rt.NewCompileDisk(f.Errs)
	log.Printf("snapshot: готовых итогов проверки компиляции %d", d.Len())
	return d
}

// snapCompileOf – итоги проверки компиляции для compile.json (gzip, base64; только при ENGINE_SNAPSHOT_COMPILE_RECORD=1)
func snapCompileOf(v *snapshotView) string {
	if os.Getenv("ENGINE_SNAPSHOT_COMPILE_RECORD") != "1" || v.disk == nil {
		return ""
	}
	errs := v.disk.Added()
	if errs == nil {
		return ""
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if json.NewEncoder(zw).Encode(slsCompile{Build: slsBuildID(), Errs: errs}) != nil || zw.Close() != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// snapshotDiff – изменённые, добавленные и удалённые файлы между деревьями версий: сравнение «до/после» знает их без
// git, по хешам содержимого.
func snapshotDiff(a, b map[string]string) []canon.Obj {
	paths := []string{}
	for p, id := range a {
		if b[p] != id {
			paths = append(paths, p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	result := make([]canon.Obj, 0, len(paths))
	for _, p := range paths {
		result = append(result, canon.O("old_path", p, "new_path", p))
	}
	return result
}

// serve – пилот: POST /snapshots/scenario {repository_id, a, scenario} и /snapshots/compare {…, b} по бакету пилота.
func (a *snapshotAPI) serve(w http.ResponseWriter, r *http.Request) {
	var q struct {
		RepositoryID string `json:"repository_id"`
		A, B         snapshotRef
		Scenario     mcpArgs
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	pair := r.URL.Path == "/snapshots/compare"
	q.A.ID, q.B.ID = a.sourceID, a.sourceID
	if err := dec.Decode(&q); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF ||
		q.RepositoryID != a.sourceID || !q.A.valid() || pair && !q.B.valid() {
		http.Error(w, "некорректный источник, версия или запрос", 400)
		return
	}
	var b *snapshotRef
	if pair {
		b = &q.B
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.run(w, q.Scenario.request(q.RepositoryID), q.A, b)
}

// snapConfig – engine_config (X-Engine-Config): основной снимок (version, layers) или пара snapshots с ролями base («до») и version
// («после»); expires – срок ссылок.
type snapConfig struct {
	ID        string         `json:"id"`
	Ref       string         `json:"ref"`
	Version   string         `json:"version"`
	Layers    []snapLayerDoc `json:"layers"`
	Snapshots []struct {
		Role    string         `json:"role"`
		Ref     string         `json:"ref"`
		Version string         `json:"version"`
		Layers  []snapLayerDoc `json:"layers"`
	} `json:"snapshots"`
	Expires string `json:"expires"`
}

// serveConfig – POST /scenario со снимками: сценарий на основном снимке или «до/после» на паре; тело – как у
// /scenario пакета (repository_id = id). Конфигурация снимков – заголовок X-Engine-Config или поле тела
// engine_config (тот же JSON): пара «до/после» из трёх слоёв (15 ссылок) уже не проходит предел заголовка шлюза
// Serverless Containers (400 Request Header Or Cookie Too Large, 19.11).
func (a *snapshotAPI) serveConfig(w http.ResponseWriter, header string, q *slsRequest) {
	var cfg snapConfig
	switch {
	case header != "" && q.EngineConfig != nil:
		http.Error(w, snapConfigHeader+" и engine_config – что-то одно", 400)
		return
	case q.EngineConfig != nil:
		cfg = *q.EngineConfig
	default:
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(header, "="))
		if err == nil {
			err = json.Unmarshal(b, &cfg)
		}
		if err != nil {
			http.Error(w, snapConfigHeader+" – JSON в base64url: "+fmt.Sprint(err), 400)
			return
		}
	}
	msg := ""
	switch {
	case q.RepositoryID != cfg.ID:
		msg = "repository_id тела и id снимков различаются"
	case q.Object == "":
		msg = "нужен object – объект сценария («Документ.Имя»)"
	}
	if t, err := time.Parse(time.RFC3339, cfg.Expires); msg == "" && cfg.Expires != "" && (err != nil || time.Now().After(t)) {
		msg = "ссылки снимков истекли (expires)"
	}
	if msg != "" {
		http.Error(w, msg, 400)
		return
	}
	var err error
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.views) > 3 {
		a.clear()
	}
	chain := func(version string, layers []snapLayerDoc) (snapshotRef, error) {
		top, err := a.register(cfg.ID, layers)
		if err == nil && version != "" && version != top.Version {
			err = fmt.Errorf("version %.12s – не верхний слой цепочки %.12s", version, top.Version)
		}
		return top, err
	}
	var left snapshotRef
	var right *snapshotRef
	switch {
	case len(cfg.Snapshots) == 0:
		left, err = chain(cfg.Version, cfg.Layers)
	case len(cfg.Snapshots) == 2:
		roles := map[string]int{}
		for i, s := range cfg.Snapshots {
			roles[s.Role] = i
		}
		bi, okBase := roles["base"]
		vi, okVersion := roles["version"]
		if !okBase || !okVersion {
			err = fmt.Errorf("snapshots – два снимка с ролями base и version")
			break
		}
		if left, err = chain(cfg.Snapshots[bi].Version, cfg.Snapshots[bi].Layers); err == nil {
			var after snapshotRef
			after, err = chain(cfg.Snapshots[vi].Version, cfg.Snapshots[vi].Layers)
			right = &after
		}
	default:
		err = fmt.Errorf("snapshots – два снимка с ролями base и version")
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	a.run(w, q.request(cfg.ID), left, right)
}

// run – сценарий на снимке left или сравнение left («до») с right («после»); вызывать под a.mu.
func (a *snapshotAPI) run(w http.ResponseWriter, req checkRequest, left snapshotRef, right *snapshotRef) {
	spec, msg := checkSpec(&req)
	if msg != "" {
		http.Error(w, msg, 400)
		return
	}
	if len(a.views) > 3 {
		a.clear()
	}
	pair := right != nil
	started := time.Now()
	o := a.origin
	before := [...]int64{o.reads.Load(), o.bytes.Load(), o.triReads.Load(), o.triBytes.Load(), o.whole.Load(), o.waitNs.Load(), o.retries.Load()}
	o.inflightMax.Store(0)
	cpu0 := procCPU()
	delta := func(i int, v int64) int64 { return v - before[i] }
	uptime, opened := started.Sub(procStart).Seconds(), time.Time{}
	// Пакет прогрет на конкретном объекте. Сравнения используют Range и уже открытые кеши.
	hot := !pair && a.hotObject != "" && strings.EqualFold(req.Base, a.hotObject)
	lv, err := a.load(left, map[snapshotRef]bool{}, hot)
	if err != nil {
		a.fail(w, left.ID, err)
		return
	}
	var body, compile, b string
	if pair {
		rv, err := a.load(*right, map[snapshotRef]bool{}, false)
		if err != nil {
			a.fail(w, left.ID, err)
			return
		}
		b = right.Version
		opened = time.Now()
		moved := snapshotDiff(lv.tree, rv.tree)
		body, _, err = flows.Check(lv.repo, rv.repo, moved, spec, req.Base, flows.CheckOpts{Impact: true, Procs: a.procs, CompileWas: compileWas(lv.repo)})
		if err != nil {
			a.fail(w, left.ID, err)
			return
		}
	} else {
		if lv.disk == nil {
			lv.disk = a.compileDisk(left.prefix())
		}
		opened = time.Now()
		runner := flows.NewRunner(lv.repo)
		runner.CompileDisk = lv.disk
		body, err = snapBrief(runner, spec)
		if err != nil {
			a.fail(w, left.ID, err)
			return
		}
		compile = snapCompileOf(lv)
	}
	checkReply(w, 200, canon.O("a", left.Version, "b", b, "instance", a.instance, "text", body,
		"seconds", time.Since(started).Seconds(), "range_reads", delta(0, o.reads.Load()), "range_bytes", delta(1, o.bytes.Load()),
		// раскладка холодного старта: uptime – возраст процесса к приходу запроса (≈0 – свежий экземпляр), open – манифесты,
		// деревья и оглавления снимков, s3_wait – суммарное ожидание S3 всех потоков (больше wall – чтения шли параллельно)
		"uptime_sec", uptime, "open_sec", opened.Sub(started).Seconds(), "run_sec", time.Since(opened).Seconds(),
		"tri_reads", delta(2, o.triReads.Load()), "tri_bytes", delta(3, o.triBytes.Load()), "whole_bytes", delta(4, o.whole.Load()),
		"compile", compile, "cpu_sec", procCPU()-cpu0, "s3_wait_sec", float64(delta(5, o.waitNs.Load()))/1e9, "s3_inflight_max", o.inflightMax.Load(), "s3_retries", delta(6, o.retries.Load())))
}

// snapBrief – сводка сценария, как у run_scenario.
func snapBrief(runner *flows.Runner, spec flows.Spec) (string, error) {
	run, err := runner.Run(spec)
	if err != nil {
		return "", err
	}
	brief, err := flows.NewBrief(run, nil)
	if err != nil {
		return "", err
	}
	if err = brief.Cross(); err != nil {
		return "", err
	}
	return brief.Markdown(flows.Budget), nil
}
