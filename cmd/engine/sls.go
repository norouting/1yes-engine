// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// engine sls serve – исполнитель в Serverless Containers Яндекс Облака (только Go): конфигурация – пакет рядом,
// разложенный в образе контейнера (ENGINE_SLS_BAKED), иначе <repository_id>.tar в бакете Object Storage
// ENGINE_SLS_BUCKET (или в каталоге ENGINE_SLS_PACKS – сборка пакета, тесты). В пакете – хранилище cfg/<id>
// (sls_store.go: файлы коммита и индекс поиска по коду, отвечает вместо bsl-code-distributor и templatize) и кеши
// коммита src/<id>/<коммит>, собранные при сборке пакета. Экземпляр при первом сценарии конфигурации копирует кеши
// из образа на свой эфемерный диск (каталог над $ENGINE_HOME/src) или скачивает и раскладывает туда пакет из бакета.
// Графа нет; значений опций и синонимов тоже (как у /cfg/*). Итоги проверки компиляции модулей (rt.CompileDisk) –
// в кешах коммита, файл _compile_ext.json с номером сборки исполнителя: их копит прогрев пакета (ENGINE_SLS_WARM=1 –
// запись после каждого сценария), экземпляр с другой сборкой их не читает.
//
//	engine sls pack <голый клон> <каталог> – хранилище коммита main клона;
//	engine sls verify <голый клон> <каталог> <запросы> – хранилище против git: файлы и поиски (строки JSON
//	                {"query", "path_glob"}, их пишет serve в ENGINE_SLS_SEARCH_LOG);
//	engine sls search <каталог> <запросы> – время каждого поиска по хранилищу.
//
//	POST /scenario {repository_id, object, ...поля run_scenario} – сводка сценария; unpack_sec – раскладка пакета этим
//	                запросом, из неё download_sec – скачивание (0 – экземпляр уже тёплый), took_sec – весь запрос;
//	                files и searches – чтения файлов и поиски по коду сценария, file_sec и search_sec – их время;
//	POST /scenario с X-Engine-Config или полем engine_config – то же по снимкам конфигурации (snapshot_api.go): слои
//	                и подписанные ссылки на них, пара snapshots base/version – отчёт «до/после»;
//	POST /pack {mode, id, version, source, layers, out} – слой снимка из архива выгрузки (snapshot_pack.go);
//	POST /warm {repository_id} – только раскладка: прогрев экземпляра до первого сценария;
//	POST /check {..., shard} – доля раздачи тяжёлого отчёта (check_shard.go): пакет – на коммите графа сборщика;
//	POST /check {..., offload} – весь отчёт или сценарий сборщика, у которого машина занята (check_offload.go);
//	POST /brief {repository_id, commit, offload, object, args, ext} – run_scenario чата (chat_offload.go); в образе с
//	                бинарём чата (ENGINE_SLS_PEER) – ему (sls_peer.go).
//
// /check и /brief – только от той же сборки исполнителя (X-Engine-Build = main.buildCommit), иначе 409. Кеши коммита
// пакета в образе – архив cfg/<id>/src.tar.zst (прежние пакеты – каталог src/<id>).
//
// Доступ – IAM облака (контейнер не публичный), порт – $PORT. Бакет читается токеном сервисного аккаунта ревизии из
// сервиса метаданных.
package main

import (
	"archive/tar"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"net/http/pprof"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/par"
)

const slsUsage = "engine sls serve (ENGINE_SLS_BAKED – пакеты, разложенные в образе, ENGINE_SLS_BUCKET – бакет " +
	"пакетов <repository_id>.tar или ENGINE_SLS_PACKS – их каталог, PORT – порт, 8080)\n" +
	"engine sls pack <голый клон> <каталог>\nengine sls verify <голый клон> <каталог> <запросы JSON>\n" +
	"engine sls search <каталог> <запросы JSON>\nengine sls sha <repository_id>... – коммит графа, как у check serve\n" +
	"engine sls version – метка сборки (main.buildCommit)"

// buildCommit – коммит сборки исполнителя: bin/remote собирает с -ldflags -X main.buildCommit=<коммит> (с правками
// сверх коммита – <коммит>+<хеш правок>); "" – собран без метки (тесты, go build руками).
var buildCommit string

// slsBuildHeader – метка сборки вызывающего в запросах engine sls (доля раздачи, отдача, run_scenario чата).
const slsBuildHeader = "X-Engine-Build"

// slsSameBuild – запрос от той же сборки, что у экземпляра, иначе 409: ответ посчитал бы другой код, а вызывающий
// отдаёт его как свой (и складывает доли волн со своими прогонами). Экземпляр без метки (тесты) принимает любой.
func (s *checkServer) slsSameBuild(w http.ResponseWriter, r *http.Request) bool {
	if got := r.Header.Get(slsBuildHeader); buildCommit != "" && got != buildCommit {
		s.cfgFail(w, http.StatusConflict, fmt.Sprintf("engine sls: сборка экземпляра %s, у вызывающего %q", buildCommit,
			got))
		return false
	}
	return true
}

// slsPacks – пакеты конфигураций: baked – разложенные в образе, остальные – из бакета Object Storage bucket, иначе из
// каталога src; root – диск экземпляра.
type slsPacks struct {
	baked, bucket, src, root string
	mu                       sync.Mutex
	locks                    map[string]*sync.Mutex
	stores                   map[string]*slsStore
	files, searches          atomic.Int64 // обращения к конфигурации: где уходит время холодного прогона
	fileNs, searchNs         atomic.Int64
	searchLog                *os.File // ENGINE_SLS_SEARCH_LOG: поиски строками JSON – запросы для engine sls verify

	// конфигурация по id и коммиту: пакет не меняется, а каталог Repo – ключ кешей проверки компиляции модулей (новый
	// Repo на сценарий – все ~500 модулей сценария ERP проверяются заново, 07.11)
	repos map[[2]string]*source.Repo

	// итоги проверки компиляции по id и коммиту (disk); build – сборка исполнителя (slsBuildID, "" – итогов нет), warm
	// – прогрев пакета: итоги пишутся в кеш коммита после сценария
	disks map[[2]string]*rt.CompileDisk
	build string
	warm  bool
}

// slsCompileFile – итоги проверки компиляции в кеше коммита.
const slsCompileFile = "_compile_ext.json"

type slsCompile struct {
	Build string                     `json:"build"`
	Errs  map[string][]rt.CompileErr `json:"errs"`
}

// slsBuildID – Go build ID исполнителя (ELF): итоги проверки компиляции годятся только сборке, которая их посчитала;
// не прочитан – "".
func slsBuildID() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := elf.Open(exe)
	if err != nil {
		return ""
	}
	defer f.Close()
	sec := f.Section(".note.go.buildid")
	if sec == nil {
		return ""
	}
	b, err := sec.Data()
	if err != nil || len(b) <= 16 { // заголовок заметки (12 байт) и имя «Go\0\0»
		return ""
	}
	return strings.TrimRight(string(b[16:]), "\x00")
}

// disk – итоги проверки компиляции конфигурации id на коммите sha: из кеша коммита, если их посчитала эта сборка;
// сборка не известна – nil.
func (p *slsPacks) disk(id, sha string) *rt.CompileDisk {
	if p.build == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := [2]string{id, sha}
	if d := p.disks[key]; d != nil {
		return d
	}
	var f slsCompile
	if b, err := os.ReadFile(filepath.Join(source.CacheDir, id, sha, slsCompileFile)); err == nil {
		if err := json.Unmarshal(b, &f); err != nil || f.Build != p.build {
			f.Errs = nil
		}
	}
	if p.disks == nil {
		p.disks = map[[2]string]*rt.CompileDisk{}
	}
	d := rt.NewCompileDisk(f.Errs)
	p.disks[key] = d
	log.Printf("sls %s: готовых итогов проверки компиляции %d", id, d.Len())
	return d
}

// saveDisk – прибавившиеся итоги проверки компиляции – в кеш коммита (через временный файл).
func (p *slsPacks) saveDisk(id, sha string) error {
	p.mu.Lock()
	d := p.disks[[2]string{id, sha}]
	p.mu.Unlock()
	if d == nil {
		return nil
	}
	errs := d.Added()
	if errs == nil {
		return nil
	}
	b, err := json.Marshal(slsCompile{Build: p.build, Errs: errs})
	if err != nil {
		return err
	}
	path := filepath.Join(source.CacheDir, id, sha, slsCompileFile)
	if err := os.WriteFile(path+".tmp", b, 0o640); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// slsStats – обращения к конфигурации с запуска: чтения файлов и поиски по коду, их время.
type slsStats struct{ files, searches, fileNs, searchNs int64 }

func (p *slsPacks) stats() slsStats {
	return slsStats{p.files.Load(), p.searches.Load(), p.fileNs.Load(), p.searchNs.Load()}
}

// slsRequest – тело ручек: конфигурация и поля сценария run_scenario.
type slsRequest struct {
	mcpArgs
	RepositoryID string      `json:"repository_id"`
	EngineConfig *snapConfig `json:"engine_config"` // снимки конфигурации (snapshot_api.go), то же, что X-Engine-Config
}

var errNoPack = errors.New("нет пакета конфигурации")

func slsMain(argv []string) int {
	switch {
	case len(argv) == 3 && argv[0] == "pack":
		if err := slsBuildStore(argv[1], argv[2], flowsProcs()); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	case len(argv) == 3 && argv[0] == "search":
		if err := slsSearchBench(argv[1], argv[2], os.Stdout); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	case len(argv) == 1 && argv[0] == "version": // метка сборки – синхронизации пакетов: бинарь образа = бинарь потребителя
		fmt.Println(buildCommit)
		return 0
	case len(argv) >= 2 && argv[0] == "sha": // коммит графа конфигураций – сборщику пакетов (кеш графа тот же, что у check serve)
		for _, id := range argv[1:] {
			rp, err := source.New(id, false)
			if err != nil {
				return flowsFail(1, err.Error())
			}
			fmt.Println(id, rp.Sha)
		}
		return 0
	case len(argv) == 4 && argv[0] == "verify":
		bad, err := slsVerify(argv[1], argv[2], argv[3], os.Stdout)
		if err != nil {
			return flowsFail(1, err.Error())
		}
		return min(bad, 1)
	case len(argv) != 1 || argv[0] != "serve":
		return flowsFail(2, slsUsage)
	}
	baked, bucket, src := os.Getenv("ENGINE_SLS_BAKED"), os.Getenv("ENGINE_SLS_BUCKET"), os.Getenv("ENGINE_SLS_PACKS")
	// без пакетов – универсальный экземпляр: конфигурации только снимками из запроса (engine_config)
	// продукт: с поведением сверх оракула (base/ext.go); ENGINE_SLS_EXT=0 – без него, как у engine chat serve (экземпляр
	// для run_scenario чата, chat_offload.go)
	base.Ext = os.Getenv("ENGINE_SLS_EXT") != "0"
	par.GC()
	s := &checkServer{parallel: make(chan struct{}, 1), procs: flowsProcs(),
		trimAt: uint64(max(envInt("ENGINE_CHECK_TRIM_MB", 1536), 1)) << 20,
		sls: &slsPacks{baked: baked, bucket: bucket, src: src, root: filepath.Dir(source.CacheDir),
			locks: map[string]*sync.Mutex{}, stores: map[string]*slsStore{}, build: slsBuildID(),
			warm: os.Getenv("ENGINE_SLS_WARM") == "1"}}
	if f := os.Getenv("ENGINE_SLS_SEARCH_LOG"); f != "" {
		var err error
		if s.sls.searchLog, err = os.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o640); err != nil {
			return flowsFail(1, err.Error())
		}
	}
	mux := http.NewServeMux()
	snap, err := registerSnapshotAPI(mux, s.procs)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	s.snap = snap
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /scenario", s.slsScenario)
	mux.HandleFunc("POST /facts", s.slsFacts)
	mux.HandleFunc("POST /warm", s.slsWarm)
	mux.HandleFunc("POST /check", s.slsCheck)
	brief := s.slsBrief
	if bin := os.Getenv("ENGINE_SLS_PEER"); bin != "" { // run_scenario чата – его бинарю рядом (sls_peer.go)
		brief = newSlsPeer(bin, filepath.Join(s.sls.root, "peer"), envOr("ENGINE_SLS_PEER_PORT", "8081")).serve
		log.Printf("engine sls: /brief – исполнителю чата %s", bin)
	}
	mux.HandleFunc("POST /brief", brief)
	if os.Getenv("ENGINE_PPROF") != "" { // профиль процессора и памяти: /debug/pprof/ (замеры на сервере)
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	}
	addr := envOr("ENGINE_SLS_LISTEN", ":"+envOr("PORT", "8080"))
	log.Printf("engine sls: %s, пакеты %s %s%s, диск %s, base.Ext %v", addr, baked, bucket, src, s.sls.root, base.Ext)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		return flowsFail(1, err.Error())
	}
	return 0
}

// slsID – repository_id из repo-config: строчные латиница и цифры, «-» не первым, до 63 знаков (как source.New).
func slsID(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' && i > 0) {
			return false
		}
	}
	return true
}

func (p *slsPacks) lock(id string) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.locks[id] == nil {
		p.locks[id] = &sync.Mutex{}
	}
	return p.locks[id]
}

// dir – хранилище конфигурации: в образе или на диске экземпляра.
func (p *slsPacks) dir(id string) string {
	if p.inImage(id) {
		return filepath.Join(p.baked, "cfg", id)
	}
	return filepath.Join(p.root, "cfg", id)
}

// inImage – пакет конфигурации разложен в образе: хранилище читается оттуда, кеши коммита копируются на диск (их
// пишет сценарий).
func (p *slsPacks) inImage(id string) bool {
	if p.baked == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(p.baked, "cfg", id, "files.idx"))
	return err == nil
}

// store – открытое хранилище конфигурации (одно на процесс).
func (p *slsPacks) store(id string) (*slsStore, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.stores[id]; st != nil {
		return st, nil
	}
	st, err := slsOpenStore(p.dir(id))
	if err != nil {
		return nil, err
	}
	p.stores[id] = st
	return st, nil
}

// ready – метка разложенного пакета: её пишет только законченная раскладка (оборванная – раскладывается заново).
func (p *slsPacks) ready(id string) string { return filepath.Join(p.root, "cfg", id+".ready") }

// ensure – пакет конфигурации на диске экземпляра и коммит его main; down и took – скачивание и вся раскладка этим
// вызовом (0 – экземпляр уже тёплый).
func (p *slsPacks) ensure(id string) (sha string, down, took time.Duration, err error) {
	l := p.lock(id)
	l.Lock()
	defer l.Unlock()
	if _, err := os.Stat(p.ready(id)); err != nil {
		t0 := time.Now()
		if err := os.MkdirAll(filepath.Dir(p.ready(id)), 0o750); err != nil {
			return "", 0, 0, err
		}
		if z := filepath.Join(p.baked, "cfg", id, slsSrcArchive); p.inImage(id) && slsIsFile(z) {
			err = slsUntarZst(z, filepath.Join(p.root, "src", id))
		} else if p.inImage(id) {
			err = slsCopyTree(filepath.Join(p.baked, "src", id), filepath.Join(p.root, "src", id))
		} else {
			down, err = p.unpack(id)
		}
		if err != nil {
			return "", 0, 0, err
		}
		if err := os.WriteFile(p.ready(id), nil, 0o640); err != nil {
			return "", 0, 0, err
		}
		took = time.Since(t0)
		log.Printf("sls %s: пакет скачан за %.1f с, разложен за %.1f с", id, down.Seconds(), (took - down).Seconds())
	}
	st, err := p.store(id)
	if err != nil {
		return "", 0, 0, err
	}
	return st.commit, down, took, nil
}

// unpack – пакет из бакета или каталога на диск экземпляра; down – скачивание.
func (p *slsPacks) unpack(id string) (time.Duration, error) {
	t0 := time.Now()
	local := filepath.Join(p.root, id+".tar")
	var err error
	if p.bucket != "" {
		err = slsDownload(p.bucket, id+".tar", local)
	} else {
		err = slsCopy(filepath.Join(p.src, id+".tar"), local)
	}
	if errors.Is(err, os.ErrNotExist) {
		return 0, errNoPack
	}
	if err != nil {
		return 0, err
	}
	down := time.Since(t0)
	f, err := os.Open(local)
	if err != nil {
		return 0, err
	}
	err = slsUntar(f, p.root)
	f.Close()
	os.Remove(local)
	return down, err
}

// open – конфигурация на коммите sha: файлы и поиск – из хранилища, кеш – каталог коммита пакета.
func (p *slsPacks) open(id, sha string) (*source.Repo, error) {
	st, err := p.store(id)
	if err != nil {
		return nil, err
	}
	key := [2]string{id, sha}
	p.mu.Lock()
	rp := p.repos[key]
	p.mu.Unlock()
	if rp != nil {
		return rp, nil
	}
	rp = source.Open(id, sha, "src/cf", filepath.Join(source.CacheDir, id, sha))
	rp.Call = func(method, raw string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		t0 := time.Now()
		code, b, err := st.call(method, raw, body, timeout, retries)
		if err != nil {
			log.Printf("sls %s %s: %v", id, raw, err)
			err = nil // ответ – уже код и тело ошибки, как у сервиса
		}
		switch raw {
		case source.Distributor + "/api/v1/git/file":
			p.files.Add(1)
			p.fileNs.Add(int64(time.Since(t0)))
		case source.Templatize + "/code-search":
			p.searches.Add(1)
			p.searchNs.Add(int64(time.Since(t0)))
			if p.searchLog != nil {
				o, _ := body.(canon.Obj)
				line, _ := json.Marshal(map[string]string{"query": cfgStr(o, "query"), "path_glob": cfgStr(o, "path_glob")})
				p.mu.Lock()
				_, _ = p.searchLog.Write(append(line, '\n'))
				p.mu.Unlock()
			}
		}
		return code, b, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if was := p.repos[key]; was != nil {
		return was, nil
	}
	if p.repos == nil {
		p.repos = map[[2]string]*source.Repo{}
	}
	p.repos[key] = rp
	return rp, nil
}

// drop – забыть конфигурации и распакованные файлы поиска (вместе со сбросом кешей процесса: Repo держит прочитанные
// модули).
func (p *slsPacks) drop() {
	p.mu.Lock()
	p.repos = nil
	stores := slices.Collect(maps.Values(p.stores))
	p.mu.Unlock()
	for _, st := range stores {
		st.dropCache()
	}
}

// slsCopyTree – кеши коммитов src в dst: каталоги и обычные файлы; исходники коммита (<коммит>/files/...) не меняются –
// вместо копии ссылка (кеши ERP – 219 МБ исходников, копия – ~1 с холодного экземпляра, а сценарий читает малую их
// часть, 08.11); нет src – ничего.
func slsCopyTree(src, dst string) error {
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o750)
		case d.Type().IsRegular() && slsLinked(rel):
			_ = os.Remove(to) // раскладка, оборванная на этом файле
			return os.Symlink(path, to)
		case d.Type().IsRegular():
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, in)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			return err
		}
		return fmt.Errorf("в образе не файл и не каталог: %s", path)
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// slsSrcArchive – кеши коммитов конфигурации в пакете образа: tar (<коммит>/...), сжатый zstd – каталог, xref в
// первую очередь, жмётся в 30 раз (ERP 2.6: 264 МБ → 8 МБ, 11.11).
const slsSrcArchive = "src.tar.zst"

func slsIsFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// slsUntarZst – кеши коммитов из архива пакета в каталог dst.
func slsUntarZst(path, dst string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return err
	}
	defer d.Close()
	return slsUntar(d, dst)
}

// slsLinked – файл кеша коммита rel (<коммит>/...) – исходник коммита.
func slsLinked(rel string) bool {
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 3)
	return len(parts) == 3 && parts[1] == "files"
}

// slsCopy – пакет из каталога на диск экземпляра.
func slsCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(out, in, make([]byte, 8<<20))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

const (
	slsGetWorkers  = 8
	slsGetAttempts = 3
)

// адреса хранилища и метаданных, кусок скачивания (тесты подставляют свои)
var (
	slsStorage  = "https://storage.yandexcloud.net"
	slsMetadata = "http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token"
	slsGetChunk = int64(64 << 20)
)

// slsToken – IAM-токен сервисного аккаунта ревизии из сервиса метаданных.
func slsToken() (string, error) {
	req, _ := http.NewRequest("GET", slsMetadata, nil)
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var t struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil || t.AccessToken == "" {
		return "", fmt.Errorf("токен из метаданных: HTTP %d %v", resp.StatusCode, err)
	}
	return t.AccessToken, nil
}

// slsDownload – объект бакета в файл dst кусками по slsGetChunk в slsGetWorkers запросов разом: смонтированный бакет
// отдавал пакет ERP (1,4 ГБ) одним потоком за 118 с, его же параллельным чтением – за 444 с. Нет объекта –
// os.ErrNotExist.
func slsDownload(bucket, key, dst string) error {
	token, err := slsToken()
	if err != nil {
		return err
	}
	url := slsStorage + "/" + bucket + "/" + key
	get := func(method, rng string) (*http.Response, error) {
		req, err := http.NewRequest(method, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("X-YaCloud-SubjectToken", token)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		return http.DefaultClient.Do(req)
	}
	resp, err := get("HEAD", "")
	if err != nil {
		return err
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return os.ErrNotExist
	case resp.StatusCode != http.StatusOK || resp.ContentLength < 0:
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	size := resp.ContentLength
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if err := out.Truncate(size); err != nil {
		out.Close()
		return err
	}
	part := func(off int64) error {
		end := min(off+slsGetChunk, size) - 1
		resp, err := get("GET", fmt.Sprintf("bytes=%d-%d", off, end))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusPartialContent {
			return fmt.Errorf("%s %d-%d: HTTP %d", url, off, end, resp.StatusCode)
		}
		_, err = io.Copy(io.NewOffsetWriter(out, off), io.LimitReader(resp.Body, end-off+1))
		return err
	}
	chunks := make(chan int64)
	errs := make(chan error, 1)
	var wg sync.WaitGroup
	for range slsGetWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for off := range chunks {
				var err error
				for range slsGetAttempts {
					if err = part(off); err == nil {
						break
					}
				}
				if err != nil {
					select { // первая ошибка – итог
					case errs <- err:
					default:
					}
				}
			}
		}()
	}
	for off := int64(0); off < size; off += slsGetChunk {
		chunks <- off
	}
	close(chunks)
	wg.Wait()
	close(errs)
	cerr := out.Close()
	if err := <-errs; err != nil {
		return err
	}
	return cerr
}

// slsUntar – пакет в каталог root: только каталоги и обычные файлы, пути – внутри root.
func slsUntar(r io.Reader, root string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("путь вне пакета: %q", h.Name)
		}
		path := filepath.Join(root, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				return err
			}
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("в пакете не файл и не каталог: %q", h.Name)
		}
	}
}

// slsRead – тело ручки; msg – отказ.
func slsRead(w http.ResponseWriter, r *http.Request) (*slsRequest, string) {
	q := &slsRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxBody)).Decode(q); err != nil {
		return nil, "тело – JSON: " + err.Error()
	}
	if !slsID(q.RepositoryID) && !(q.RepositoryID == "" && (r.Header.Get(snapConfigHeader) != "" || q.EngineConfig != nil)) {
		return nil, "repository_id – id конфигурации из repo-config"
	}
	return q, ""
}

func (s *checkServer) slsEnsure(w http.ResponseWriter, id string) (string, time.Duration, time.Duration, bool) {
	sha, down, took, err := s.sls.ensure(id)
	switch {
	case errors.Is(err, errNoPack):
		s.cfgFail(w, http.StatusNotFound, "нет пакета конфигурации "+id)
	case err != nil:
		log.Printf("sls %s: пакет не разложен: %v", id, err)
		// причина – в ответе: контейнер закрыт IAM, а журнал облака читается не всегда
		s.cfgFail(w, http.StatusServiceUnavailable, "пакет конфигурации не разложен – повторите позже ("+err.Error()+")")
	default:
		return sha, down, took, true
	}
	return "", 0, 0, false
}

func (s *checkServer) slsWarm(w http.ResponseWriter, r *http.Request) {
	q, msg := slsRead(w, r)
	if msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	sha, down, took, ok := s.slsEnsure(w, q.RepositoryID)
	if !ok {
		return
	}
	checkReply(w, http.StatusOK, canon.O("commit", sha, "download_sec", slsSec(down), "unpack_sec", slsSec(took)))
}

func (s *checkServer) slsScenario(w http.ResponseWriter, r *http.Request) {
	t0 := time.Now()
	q, msg := slsRead(w, r)
	if msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	if h := r.Header.Get(snapConfigHeader); (h != "" || q.EngineConfig != nil) && s.snap != nil {
		s.snap.serveConfig(w, h, q) // конфигурация – снимки по ссылкам вызывающего
		return
	}
	id := q.RepositoryID
	if q.Object == "" {
		s.cfgFail(w, http.StatusBadRequest, "нужен object – объект сценария («Документ.Имя»)")
		return
	}
	cq := q.request(id)
	if _, msg := checkSpec(&cq); msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	sha, down, unpack, ok := s.slsEnsure(w, id)
	if !ok {
		return
	}
	t, name, _, _ := source.ParseObject(q.Object)
	rp, err := s.sls.open(id, sha)
	if err == nil {
		_, ok, err = rp.ObjectXML(t, name)
	}
	if err != nil {
		log.Printf("sls %s: %v", id, err)
		s.cfgFail(w, http.StatusServiceUnavailable, "конфигурация не прочитана – повторите позже")
		return
	}
	if !ok {
		s.cfgFail(w, http.StatusUnprocessableEntity, fmt.Sprintf("нет объекта %s – вид и имя, как в метаданных", q.Object))
		return
	}
	cq.Commit, cq.cfg = sha, true
	spec, msg := checkSpec(&cq)
	if msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	s.parallel <- struct{}{}
	defer func() { <-s.parallel }()
	// сброс кешей – до прогона, а не после ответа: пока ручка не вернулась, облако считает экземпляр занятым и шлёт
	// следующий запрос в новый, холодный
	s.trim()
	st := s.sls.stats() // экземпляр исполняет один сценарий за раз: разница – обращения этого прогона
	text, _, what, err := s.run(&cq, spec)
	took, end := time.Since(t0), s.sls.stats()
	var ready, counted int // модули, чьи итоги проверки компиляции взяты готовыми и посчитаны этим прогоном
	if d := s.sls.disk(id, sha); d != nil {
		ready, counted = d.Stats()
	}
	if s.sls.warm {
		if err := s.sls.saveDisk(id, sha); err != nil {
			log.Printf("sls %s: итоги проверки компиляции не записаны: %v", id, err)
		}
	}
	log.Printf("sls %s %s %.1f с (пакет %.1f с, проверка компиляции: готовых %d, новых %d) ошибка=%v", id, q.Object,
		took.Seconds(), unpack.Seconds(), ready, counted, err)
	if err != nil {
		s.cfgFail(w, http.StatusUnprocessableEntity, checkErr(err))
		return
	}
	checkReply(w, http.StatusOK, canon.O("commit", sha, "text", cfgWords(what+"\n\n"+text), "took_sec", slsSec(took),
		"download_sec", slsSec(down), "unpack_sec", slsSec(unpack), "files", end.files-st.files,
		"file_sec", slsSec(time.Duration(end.fileNs-st.fileNs)), "searches", end.searches-st.searches,
		"search_sec", slsSec(time.Duration(end.searchNs-st.searchNs)), "compile_ready", ready, "compile_new", counted))
}

// slsCheck – POST /check помощника раздачи тяжёлого отчёта (check_shard.go): только доля (shard) и только на коммите
// пакета – он же коммит графа сборщика (pack.sh: ENGINE_SLS_COMMIT); доступ – IAM облака.
func (s *checkServer) slsCheck(w http.ResponseWriter, r *http.Request) {
	if !s.slsSameBuild(w, r) {
		return
	}
	s.checkBody(w, r, func(q *checkRequest) bool {
		if q.Shard == nil && q.Offload == nil {
			s.cfgFail(w, http.StatusBadRequest, "engine sls: /check – только доля раздачи отчёта (shard) или весь отчёт "+
				"сборщика (offload)")
			return false
		}
		if !slsID(q.RepositoryID) {
			s.cfgFail(w, http.StatusBadRequest, "repository_id – id конфигурации из repo-config")
			return false
		}
		sha, _, _, ok := s.slsEnsure(w, q.RepositoryID)
		if !ok {
			return false
		}
		if q.Commit != sha {
			s.cfgFail(w, http.StatusConflict, fmt.Sprintf("пакет %s – на коммите %.12s, а не %.12s", q.RepositoryID,
				sha, q.Commit))
			return false
		}
		return true
	})
}

func slsSec(d time.Duration) float64 {
	return float64(d.Round(100*time.Millisecond).Milliseconds()) / 1000
}
