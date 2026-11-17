// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/server.py, engine/forms/wizard.py (configurations, config_title – реестр конфигураций
// приложения), engine/service/warm.py (active, ready – отметка прогрева)
//
// Package service – HTTP-сервис исполнителя: /health, /version, схемы 1Yes.Flow (GET /api/flow/*), слой логики схем,
// лента реквизита (flow_attr.go), отчёты 1Yes BI, картинки конфигурации, холсты лаборатории форм, мастер «Форма из
// конфигурации» (forms_handlers.go). Слой service берёт инструменты и ядро, его не импортирует никто.
package service

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/bi"
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

const (
	RepoTTL     = 60 * time.Second   // коммит графа конфигурации сервис перепроверяет не чаще (follow)
	SwitchWait  = 1800 * time.Second // новый коммит не прогрет – столько отвечать по прежнему, затем перейти всё равно
	registryTTL = 600 * time.Second
	warmState   = "_warm.json" // отметка прогрева в каталоге коммита (warm.STATE)
	warmVersion = 1            // warm.VERSION
)

var reWord = pyre.MustCompile(`\w+`, 0)

// мастер форм на открытом экземпляре (--only flow-forms): только эти ручки и только типовых конфигураций реестра
var (
	openFormsGet = map[string]bool{"/api/config/canvas": true, "/api/config/find": true, "/api/config/forms": true,
		"/api/config/attr": true, "/api/config/picture": true}
	openFormsPost = map[string]bool{"/api/config/build": true, "/api/config/cell": true, "/api/config/cell/scope": true,
		"/api/config/sheet/reach": true, "/api/config/suggest": true}
)

// Server – сервис: конфигурации процесса (canvas._REPOS), переход на новый коммит графа (follow), реестр приложения.
type Server struct {
	Only string                                  // "flow", "flow-run", "flow-forms" – открытый экземпляр схем 1Yes.Flow
	Open func(name string) (*source.Repo, error) // конфигурация по repository_id (Repo(name)); nil – source.New
	Flow func(name string) (*source.Repo, error) // конфигурация схем (document.repo_of); nil – viz.RepoOf
	Call source.CallFunc                         // сеть реестра приложения; nil – source.Call
	Now  func() time.Time                        // часы follow и реестра; nil – time.Now
	Log  io.Writer                               // журнал запросов и переходов; nil – os.Stderr
	LLM  *OpenRouter                             // модель краткого режима и мастера; nil – DefaultOpenRouter

	version canon.Obj

	mu     sync.Mutex
	fstate map[string]*followState
	follow sync.Mutex // проверяет один поток за раз (_FOLLOWING)

	work sync.Mutex // BUILD: схемы, отчёты и исполнение форм – по одному: кеши viz, bi и forms общие на процесс
	// сверх оракула (base.Ext): ручка Flow с данными базы клиента (ext_flow.go) держит work – кеш _viz/* на диске не
	// читается и не пишется; ставит и снимает только тот, кто держит work
	baseData bool

	cacheOnce   sync.Once
	canvasCache *forms.CanvasCache // CACHE: формы лаборатории и мастера (_Lru)
	init        sync.Once

	regMu   sync.Mutex
	regAt   time.Time
	regRows []any
}

type followState struct {
	at, since time.Time
	next      *source.Repo
}

// New – сервис; root – рабочая копия (.engine-version или git – для /version).
func New(root string) *Server {
	forms.InstallLinks() // server.py импортирует wizard: links.install на весь процесс
	s := &Server{fstate: map[string]*followState{}}
	s.version = versionOf(root)
	return s
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) log() io.Writer {
	if s.Log != nil {
		return s.Log
	}
	return os.Stderr
}

func (s *Server) open(name string) (*source.Repo, error) {
	if s.Open != nil {
		return s.Open(name)
	}
	return source.New(name, false)
}

func (s *Server) flowRepo(name string) (*source.Repo, error) {
	if s.Flow != nil {
		return s.Flow(name)
	}
	return viz.RepoOf(name)
}

func (s *Server) call() source.CallFunc {
	if s.Call != nil {
		return s.Call
	}
	return source.Call
}

func gitOut(root string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	done := make(chan struct{})
	var out []byte
	go func() {
		out, _ = cmd.Output()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return ""
	}
	return strings.TrimSpace(string(out))
}

// codeSig – подпись исполняемого кода: sha1 файла сервиса (у Python – подпись исходников engine, _impl_sig).
func codeSig() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:])[:12]
}

// versionOf – _version: коммит и ветка – из .engine-version (пишет bin/remote), иначе из git; code – подпись кода.
func versionOf(root string) canon.Obj {
	var commit, branch string
	var dirty bool
	ok := false
	if b, err := os.ReadFile(filepath.Join(root, ".engine-version")); err == nil {
		if v, err := canon.ParsePy(string(b)); err == nil {
			if o, isObj := v.(canon.Obj); isObj {
				ok = true
				c, _ := o.Get("commit")
				br, _ := o.Get("branch")
				d, _ := o.Get("dirty")
				commit, branch = strOrEmpty(c), strOrEmpty(br)
				dirty = truthy(d)
			}
		}
	}
	if !ok {
		commit, branch = gitOut(root, "rev-parse", "HEAD"), gitOut(root, "rev-parse", "--abbrev-ref", "HEAD")
		dirty = gitOut(root, "status", "--porcelain") != ""
	}
	return canon.O("commit", commit, "branch", branch, "dirty", dirty, "code", codeSig(),
		"started_at", time.Now().Format("2006-01-02T15:04:05"), "pid", int64(os.Getpid()))
}

func strOrEmpty(v any) string {
	if !truthy(v) {
		return ""
	}
	return canon.PyStr(v)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int64:
		return x != 0
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case canon.Obj:
		return len(x) > 0
	}
	return true
}

// Version – VERSION: что исполняется (для /version и строки запуска).
func (s *Server) Version() canon.Obj { return s.version }

// repo – canvas._repo: одна конфигурация на процесс (переход на новый коммит – follow).
func (s *Server) repo(name string) (*source.Repo, error) {
	if r := forms.CanvasRepoGet(name, false); r != nil {
		return r, nil
	}
	r, err := s.open(name)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if x := forms.CanvasRepoGet(name, false); x != nil {
		return x, nil
	}
	forms.SetCanvasRepo(name, false, r)
	return r, nil
}

// graph – _graph: {repository_id: коммит графа} конфигураций процесса.
func (s *Server) graph() canon.Obj {
	shas := forms.CanvasRepoNames()
	names := make([]string, 0, len(shas))
	for n := range shas {
		names = append(names, n)
	}
	sort.Strings(names)
	out := canon.Obj{}
	for _, n := range names {
		out = append(out, canon.KV{K: n, V: cut(shas[n], 10)})
	}
	return out
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// warmActive – warm.active: прогрев на этом $ENGINE_HOME есть (его замок – с первого прогона).
func warmActive() bool {
	_, err := os.Stat(filepath.Join(config.Home, "warm.lock"))
	return err == nil
}

// warmReady – warm.ready: исходники коммита графа repo прогреты (отметка этой версии прогрева).
func warmReady(r *source.Repo) bool {
	b, err := os.ReadFile(filepath.Join(r.Cache, warmState))
	if err != nil {
		return false
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		return false
	}
	o, ok := v.(canon.Obj)
	if !ok {
		return false
	}
	ver, _ := o.Get("version")
	files, _ := o.Get("files_at")
	n, isInt := ver.(int64)
	return isInt && n == warmVersion && truthy(files)
}

// Follow – follow: переход конфигурации процесса на новый коммит графа без перезапуска сервиса: раз в RepoTTL –
// ревизия графа; сменился коммит – новая конфигурация, когда её исходники прогреты (или прогрева нет, или он не успел
// за SwitchWait). Сбой связи – без перехода (проверка в следующий раз).
func (s *Server) Follow(name string) {
	if name == "" {
		return
	}
	cur := forms.CanvasRepoGet(name, false)
	if cur == nil || !s.follow.TryLock() {
		return
	}
	defer s.follow.Unlock()
	now := s.now()
	st := s.fstate[name]
	if st == nil {
		st = &followState{at: now}
		s.fstate[name] = st
	}
	if now.Sub(st.at) >= RepoTTL {
		st.at = now
		cand, err := s.open(name)
		if err != nil {
			return
		}
		if cand.Sha == cur.Sha {
			st.next, st.since = nil, time.Time{}
		} else if st.next == nil || st.next.Sha != cand.Sha {
			st.next, st.since = cand, now
		}
	}
	cand := st.next
	if cand == nil {
		return
	}
	warmed := warmReady(cand)
	if warmActive() && !warmed && now.Sub(st.since) < SwitchWait {
		return
	}
	if !s.work.TryLock() {
		return // идёт сборка – перейти при следующем запросе
	}
	forms.SetCanvasRepo(name, false, cand)
	s.work.Unlock()
	st.next, st.since = nil, time.Time{}
	why := "прогрев не успел"
	switch {
	case warmed:
		why = "исходники прогреты"
	case !warmActive():
		why = "прогрева нет"
	}
	fmt.Fprintf(s.log(), "%s %s: коммит графа %s → %s (%s)\n", time.Now().Format("15:04:05"), name, cut(cur.Sha, 10),
		cut(cand.Sha, 10), why)
}

// pyJSON – _json: тело ответа сервиса как JSON; не JSON – {"error": начало тела}.
func pyJSON(payload []byte) any {
	if utf8.Valid(payload) {
		if v, err := canon.ParsePy(string(payload)); err == nil {
			return v
		}
	}
	return canon.O("error", decodeReplace(payload[:min(300, len(payload))]))
}

// decodeReplace – bytes.decode("utf-8", "replace").
func decodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "\ufffd")
}

func get(d any, k string) any {
	if o, ok := d.(canon.Obj); ok {
		v, _ := o.Get(k)
		return v
	}
	return nil
}

// Configurations – wizard.configurations: реестр конфигураций приложения (repo-config продукта, публичная ручка
// шлюза): [{repo, name, version, versions, kind}] в порядке реестра; ответ держится registryTTL.
func (s *Server) Configurations() ([]any, error) {
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if s.regAt.IsZero() || s.now().Sub(s.regAt) > registryTTL {
		st, payload, err := s.call()("GET", config.GatewayURL+"/api/repo-config", nil, 15*time.Second, 1)
		if err != nil {
			return nil, err
		}
		var rows any
		if st == 200 {
			j := pyJSON(payload)
			if !truthy(j) {
				j = canon.Obj{}
			}
			o, ok := j.(canon.Obj)
			if !ok {
				return nil, py.Raise("AttributeError", "%s", "'"+pyTypeName(j)+"' object has no attribute 'get'")
			}
			rows, _ = o.Get("data")
		}
		if rows != nil {
			list, ok := rows.([]any)
			if !ok {
				return nil, py.Raise("TypeError", "%s", "'"+pyTypeName(rows)+"' object is not iterable")
			}
			out := []any{}
			for _, r := range list {
				versions := get(r, "versions")
				if !truthy(versions) {
					versions = []any{}
				}
				var version any = ""
				if vs, ok := versions.([]any); ok && len(vs) > 0 {
					version = vs[0]
				}
				out = append(out, canon.O("repo", orEmpty(get(r, "repo_id")), "name", orEmpty(get(r, "name")),
					"version", version, "versions", versions, "kind", orEmpty(get(r, "kind"))))
			}
			s.regAt, s.regRows = s.now(), out
		}
	}
	if s.regRows == nil {
		return []any{}, nil
	}
	return s.regRows, nil
}

func orEmpty(v any) any {
	if !truthy(v) {
		return ""
	}
	return v
}

func pyTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	case canon.Obj:
		return "dict"
	}
	return "object"
}

// registryRepos – [r["repo"] for r in configurations() if r["repo"]]; реестр не ответил – пусто.
func (s *Server) registryRepos() []string {
	rows, err := s.Configurations()
	var se *source.SourceError
	if err != nil && errors.As(err, &se) {
		return nil
	}
	var out []string
	for _, r := range rows {
		if n, ok := get(r, "repo").(string); ok && n != "" {
			out = append(out, n)
		}
	}
	return out
}

// DefaultRepo – default_repo: FORMS_REPO, иначе единственная, с которой работали (кеш исходников), иначе первая из
// реестра приложения, что есть в кеше, иначе первая в реестре.
func (s *Server) DefaultRepo() string {
	if v := os.Getenv("FORMS_REPO"); v != "" {
		return v
	}
	var known []string
	if ents, err := os.ReadDir(config.SrcCache); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				known = append(known, e.Name())
			}
		}
	}
	sort.Strings(known)
	if len(known) == 1 {
		return known[0]
	}
	rows := s.registryRepos()
	for _, r := range rows {
		for _, k := range known {
			if r == k {
				return r
			}
		}
	}
	switch {
	case len(rows) > 0:
		return rows[0]
	case len(known) > 0:
		return known[0]
	}
	return ""
}

// publicRepo – public_repo: открытый экземпляр отдаёт схемы только общих конфигураций реестра; реестр не ответил –
// закрыто всё.
func (s *Server) publicRepo(name string) error {
	for _, r := range s.registryRepos() {
		if r == name {
			return nil
		}
	}
	return py.Raise("ValueError", "конфигурация недоступна")
}

// publicAny – public_repo(имя or default_repo()): имя – значение из запроса (не строка – недоступна).
func (s *Server) publicAny(name any) error {
	if !truthy(name) {
		return s.publicRepo(s.DefaultRepo())
	}
	if n, ok := name.(string); ok {
		return s.publicRepo(n)
	}
	return py.Raise("ValueError", "конфигурация недоступна")
}

// query – parse_qs Python (keep_blank_values=False): пары без «=» и с пустым значением пропускаются.
type query map[string][]string

func parseQS(q string) query {
	out := query{}
	for _, nv := range strings.Split(q, "&") {
		if nv == "" {
			continue
		}
		k, v, ok := strings.Cut(nv, "=")
		if !ok || v == "" {
			continue
		}
		k, v = unquotePlus(k), unquotePlus(v)
		out[k] = append(out[k], v)
	}
	return out
}

// arg – qs.get(k, [d])[0].
func (q query) arg(k, d string) string {
	if v, ok := q[k]; ok {
		return v[0]
	}
	return d
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// unquotePlus – urllib.parse.unquote(s.replace("+", " ")): %XX – байт, неверная – как есть, UTF-8 с заменой.
func unquotePlus(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			h, ok1 := unhex(s[i+1])
			l, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b = append(b, h<<4|l)
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return decodeReplace(b)
}

var reIntLit = regexp.MustCompile(`^[+-]?[0-9](?:_?[0-9])*$`)

// pyInt – int(s) Python для строки запроса: пробелы по краям, знак, «_» между цифрами; иначе ValueError.
func pyInt(s string) (int, error) {
	t := py.Strip(s)
	if !reIntLit.MatchString(t) {
		return 0, py.Raise("ValueError", "%s", "invalid literal for int() with base 10: "+py.ReprStr(s))
	}
	n, err := strconv.Atoi(strings.ReplaceAll(t, "_", ""))
	if err != nil {
		return 0, py.Raise("ValueError", "%s", "invalid literal for int() with base 10: "+py.ReprStr(s))
	}
	return n, nil
}

// errText – str(e) исключения и f"{type(e).__name__}: {e}".
func errText(err error) (string, string) {
	var se *source.SourceError
	if errors.As(err, &se) {
		return "SourceError", se.Msg
	}
	var e *py.Exc
	if errors.As(err, &e) {
		return e.Type, e.Msg
	}
	if t := py.TypeOf(err); t != "" {
		return t, err.Error()
	}
	return "Exception", err.Error()
}

// badRequest – except (SourceError, ValueError): 400 с текстом ошибки.
func badRequest(err error) bool {
	t, _ := errText(err)
	return t == "SourceError" || isValueError(t)
}

// flowGet – flow_get: GET /api/flow/... – схемы 1Yes.Flow (исполнения кода нет). nil, nil – нет такой ручки.
func (s *Server) flowGet(path string, qs query) (any, int, error) {
	return s.flowGetWith(path, qs, nil)
}

// flowGetWith – flowGet; x – сверх оракула (base.Ext): POST Flow с данными базы клиента (ext_flow.go), nil – GET.
func (s *Server) flowGetWith(path string, qs query, x *flowExt) (any, int, error) {
	if path == "/api/flow/configs" {
		rows, err := s.Configurations()
		return rows, 200, err
	}
	name := qs.arg("repo", "")
	if name == "" {
		name = s.DefaultRepo()
	}
	if s.Only != "" {
		if err := s.publicRepo(name); err != nil {
			return nil, 0, err
		}
	}
	repo, err := s.flowRepo(name)
	if err != nil {
		return nil, 0, err
	}
	s.work.Lock()
	defer s.work.Unlock()
	if x != nil {
		defer s.withFlowExt(x)()
	}
	switch path {
	case "/api/flow/find":
		limit, err := pyInt(qs.arg("limit", "20"))
		if err != nil {
			return nil, 0, err
		}
		out, err := viz.Find(repo, qs.arg("q", ""), limit)
		return out, 200, err
	case "/api/flow/object":
		out, err := viz.Build(repo, qs.arg("object", ""))
		return out, 200, err
	case "/api/flow/expand":
		out, err := viz.Expand(repo, qs.arg("object", ""), qs.arg("node", ""))
		return out, 200, err
	case "/api/flow/logic", "/api/flow/need":
		// исполнение кода: только в лаборатории, одно за раз (как сборка)
		if s.Only == "flow" {
			return nil, 0, py.Raise("ValueError", "логика схемы на открытом экземпляре не считается")
		}
		var out any
		err := catch(func() {
			set := parseSet(qs.arg("set", ""))
			if path == "/api/flow/logic" {
				out = s.flowLayer(repo, qs.arg("object", ""), qs.arg("run", "write"), set, qs.arg("date", ""), false,
					nil)
				return
			}
			// пересчётов несколько – у Python сборка держится на каждый; у Go ручка и так под замком
			out = s.needPath(repo, qs.arg("object", ""), qs.arg("register", ""), set, qs.arg("date", ""), nil, 3)
		})
		return out, 200, err
	case "/api/flow/attr":
		// лента реквизита: поиск по коду у Python – вне сборки (сеть), сценарий случая – под ней; у Go ручка под
		// замком целиком
		if s.Only == "flow" {
			return nil, 0, py.Raise("ValueError", "лента реквизита на открытом экземпляре не считается")
		}
		var out any
		err := catch(func() {
			attrStatic(repo, qs.arg("object", ""), qs.arg("attr", ""))
			set := parseSet(qs.arg("set", ""))
			records, edits := faJSONArg(qs.arg("records", "")), faJSONArg(qs.arg("edits", ""))
			out = s.attrView(repo, qs.arg("object", ""), qs.arg("attr", ""), qs.arg("case", "create"), set,
				qs.arg("date", ""), records, edits)
		})
		return out, 200, err
	case "/api/flow/explain":
		// слой логики – под сборкой (исполнение), модель – у Python вне её; у Go ручка под замком целиком
		if s.Only == "flow" {
			return nil, 0, py.Raise("ValueError", "краткий режим на открытом экземпляре не считается")
		}
		var out any
		err := catch(func() {
			layer := s.flowLayer(repo, qs.arg("object", ""), qs.arg("run", "post"), parseSet(qs.arg("set", "")),
				qs.arg("date", ""), false, nil)
			// открытый экземпляр («flow-run») модель не зовёт: только готовый ответ
			out = s.flowBrief(repo, qs.arg("object", ""), layer, qs.arg("fresh", "") == "1" && s.Only == "",
				s.Only != "")
		})
		return out, 200, err
	case "/api/flow/describe":
		if key := qs.arg("key", ""); key != "" {
			out, err := viz.FormDescription(repo, key)
			if out == nil {
				out = canon.Obj{}
			}
			return out, 200, err
		}
		o := source.Object{Type: qs.arg("type", ""), Name: qs.arg("name", "")}
		got, err := viz.Descriptions(repo, []source.Object{o})
		if err != nil {
			return nil, 0, err
		}
		if d, ok := got.Get(o); ok {
			return canon.O("short", d.Short, "description", d.Description), 200, nil
		}
		return canon.Obj{}, 200, nil
	}
	return nil, 404, nil
}

// composePost – _flow_compose, _flow_fill: POST /api/flow/compose {"repo", "object": «Отчет.Имя», "records": данные
// базы примера, "date", "settings", "opened"} – лента «Сформировать» (composeLayer), исполнение – под сборкой; данные
// базы (дни графика работы) велики для строки запроса – телом. POST /api/flow/compose/fill {те же} – «Заполнить
// примером» (flow_fill.go): лента на данных страницы – под сборкой, модель – вне её (сеть); открытый экземпляр модель
// зовёт с ограничением в час.
func (s *Server) composePost(w http.ResponseWriter, path string, raw []byte) {
	if s.Only == "flow" {
		s.notFound(w)
		return
	}
	fill := path == "/api/flow/compose/fill"
	var out any
	err := catch(func() {
		b, err := bodyJSON(raw)
		throw(err)
		if _, ok := b.(canon.Obj); truthy(b) && !ok {
			py.Throw("AttributeError", "'"+pyTypeName(b)+"' object has no attribute 'get'")
		}
		body := orObj(b)
		or := func(k string) any {
			if v := get(body, k); truthy(v) {
				return v
			}
			return nil
		}
		x := s.reportExtOf(body, fill) // сверх оракула (ext_report.go): данные базы клиента; nil – как у Python
		var fo canon.Obj
		if !fill {
			fo = composeSetOf(body) // сверх оракула (ext_report.go): опции set.fo; nil – как у Python
		}
		name := or("repo")
		if name == nil {
			name = s.DefaultRepo()
		}
		if s.Only != "" {
			throw(s.publicAny(name))
		}
		repo, err := s.flowRepo(canon.PyStr(name))
		throw(err)
		ref := canon.PyStr(orStr(get(body, "object")))
		records := or("records")
		s.work.Lock()
		if x != nil {
			defer s.work.Unlock()
			out = s.composeExt(repo, ref, records, or("date"), or("settings"), or("opened"), x, fo)
			return
		}
		if !fill {
			defer s.work.Unlock()
			out, _ = s.composeLayerFo(repo, ref, records, or("date"), or("settings"), or("opened"), fo)
			return
		}
		ctx, system, user := func() (*viz.FillCtx, string, string) {
			defer s.work.Unlock()
			return s.fillPrepare(repo, ref, records, or("date"), or("settings"), or("opened"))
		}()
		out = s.fill(repo, ctx, system, user, records, s.Only != "")
	})
	if err != nil {
		t, msg := errText(err)
		if badRequest(err) || fill && t == "LlmError" {
			s.send(w, 400, canon.O("error", msg), "")
		} else {
			s.send(w, 500, canon.O("error", t+": "+msg), "")
		}
		return
	}
	s.send(w, 200, out, "")
}

// configGet – config_get: GET /api/config/... мастера «Форма из конфигурации» и отчёты 1Yes BI.
func (s *Server) configGet(path string, qs query) (any, int, error) {
	if path == "/api/config/canvas" {
		var out any
		err := catch(func() {
			c := qs.arg("c", "")
			if c != "" && reName.Match(c) == nil {
				py.Throw("ValueError", "bad canvas name")
			}
			name := qs.arg("repo", "")
			if name == "" {
				if c != "" {
					name = s.canvasRepo(c)
				} else {
					name = s.DefaultRepo()
				}
			}
			out = append(canon.O("repo", name), s.configTitle(name)...)
		})
		return out, 200, err
	}
	repo, err := s.repo(qs.arg("repo", ""))
	if err != nil {
		return nil, 0, err
	}
	s.work.Lock()
	defer s.work.Unlock()
	if path == "/api/config/attr" {
		// откуда значение поля и куда идёт (лента реквизита 1Yes.Flow) – для мастера форм: тот же ответ, что
		// /api/flow/attr, под префиксом мастера; у Python поиск по коду – вне сборки, у Go ручка под замком целиком
		var out any
		err := catch(func() {
			frepo, err := s.flowRepo(repo.Name)
			throw(err)
			attrStatic(frepo, qs.arg("object", ""), qs.arg("attr", ""))
			set := parseSet(qs.arg("set", ""))
			out = s.attrView(frepo, qs.arg("object", ""), qs.arg("attr", ""), qs.arg("case", "create"), set,
				qs.arg("date", ""), faJSONArg(qs.arg("records", "")), nil)
		})
		return out, 200, err
	}
	switch path {
	case "/api/config/find":
		limit, err := pyInt(qs.arg("limit", "20"))
		if err != nil {
			return nil, 0, err
		}
		var out any
		err = catch(func() { out = forms.Canon(forms.WizardFind(repo, qs.arg("q", ""), limit)) })
		return out, 200, err
	case "/api/config/forms":
		// команды печати исполняет formcode – одно исполнение за раз, как сборка
		var out any
		err := catch(func() { out = forms.Canon(forms.ObjectForms(repo, qs.arg("object", ""))) })
		return out, 200, err
	case "/api/config/reports":
		limit, err := pyInt(qs.arg("limit", "20"))
		if err != nil {
			return nil, 0, err
		}
		out, err := bi.Find(repo, qs.arg("q", ""), limit)
		return out, 200, err
	case "/api/config/report":
		out, err := bi.Card(repo, strings.TrimPrefix(qs.arg("name", ""), "Отчет."))
		return out, 200, err
	}
	return nil, 404, nil
}

func (s *Server) send(w http.ResponseWriter, code int, body any, ctype string) {
	var data []byte
	if b, ok := body.([]byte); ok {
		data = b
	} else {
		data = canon.PyDumps(viz.ToObj(body), false)
	}
	if ctype == "" {
		ctype = "application/json"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, PUT, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

func (s *Server) notFound(w http.ResponseWriter) {
	s.send(w, 404, canon.O("error", "not found"), "")
}

// ServeHTTP – Handler: GET, PUT, POST, OPTIONS как у сервиса Python.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.init.Do(func() {
		if s.Open != nil { // конфигурации ручек forms – тем же открытием, что у сервиса (тесты – подставной реестр)
			forms.OpenRepo = func(name string, _ bool) (*source.Repo, error) { return s.Open(name) }
		}
	})
	target := r.RequestURI
	if target == "" {
		target = r.URL.RequestURI()
	}
	path, rest, _ := strings.Cut(target, "?")
	rawQuery, _, _ := strings.Cut(rest, "#")
	start := time.Now()
	defer func() {
		if p := recover(); p != nil {
			// ошибку показываем на странице, сервер живёт дальше
			t, msg := "Exception", fmt.Sprint(p)
			if e, ok := p.(error); ok {
				t, msg = errText(e)
			}
			s.send(w, 500, canon.O("error", t+": "+msg), "")
		}
		if path != "/health" && path != "/version" && path != "/api/canvases" {
			fmt.Fprintf(s.log(), "%s \"%s %s\" %s\n", time.Now().Format("15:04:05"), r.Method, target,
				time.Since(start).Round(time.Millisecond))
		}
	}()
	switch r.Method {
	case http.MethodOptions:
		s.send(w, 204, []byte{}, "")
	case http.MethodGet:
		s.get(w, path, rawQuery)
	case http.MethodPut:
		raw, _ := io.ReadAll(r.Body)
		s.canvasPut(w, path, raw)
	case http.MethodPost:
		raw, _ := io.ReadAll(r.Body)
		if path == "/api/flow/compose" || path == "/api/flow/compose/fill" {
			s.composePost(w, path, raw)
			return
		}
		if s.flowPostRoute(path) {
			// сверх оракула: Flow телом – данные базы клиента в строку запроса (журналы) не идут
			s.flowPost(w, path, raw)
			return
		}
		m := reRecordsAct.Match(path)
		if s.Only != "" {
			// мастер форм открытого экземпляра (--only flow-forms): свои ручки, конфигурация – типовая; форма владельца
			// набора открывается по токену своей сборки
			if s.Only != "flow-forms" || !(m != nil || openFormsPost[path]) {
				s.notFound(w)
				return
			}
			if m == nil {
				b, err := bodyJSON(raw)
				if err == nil {
					var repo any
					if _, ok := b.(canon.Obj); ok {
						repo = get(b, "repo")
					}
					err = s.publicAny(repo)
				}
				if err != nil {
					t, msg := errText(err)
					if !isValueError(t) {
						panic(err)
					}
					s.send(w, 400, canon.O("error", msg), "")
					return
				}
			}
		}
		if strings.HasPrefix(path, "/api/config/") && m == nil {
			var repo any
			if b, err := bodyJSON(raw); err == nil {
				repo = get(b, "repo") // не JSON – ответит ручка
			}
			if rs, ok := repo.(string); ok {
				s.Follow(rs)
			}
		}
		s.formsPost(w, path, raw)
	default:
		s.send(w, 501, canon.O("error", "unsupported method"), "")
	}
}

func (s *Server) get(w http.ResponseWriter, path, rawQuery string) {
	if path == "/health" {
		s.send(w, 200, canon.O("ok", true), "")
		return
	}
	if s.Only != "" && !strings.HasPrefix(path, "/api/flow/") {
		// мастер форм открытого экземпляра: свои ручки, холст лаборатории (c=) закрыт, конфигурация – типовая
		qs := parseQS(rawQuery)
		if _, c := qs["c"]; s.Only != "flow-forms" || !openFormsGet[path] || c {
			s.notFound(w)
			return
		}
		if err := s.publicAny(qs.arg("repo", "")); err != nil {
			_, msg := errText(err)
			s.send(w, 400, canon.O("error", msg), "")
			return
		}
	}
	if path == "/version" {
		s.send(w, 200, append(append(canon.Obj{}, s.version...), canon.KV{K: "graph", V: s.graph()}), "")
		return
	}
	qs := parseQS(rawQuery)
	if strings.HasPrefix(path, "/api/config/") {
		s.Follow(qs.arg("repo", ""))
	}
	if path == "/api/config/picture" {
		name := strings.TrimPrefix(qs.arg("name", ""), "CommonPicture.")
		var png []byte
		if reWord.FullMatch(name) != nil {
			repo, err := s.repo(qs.arg("repo", ""))
			if err == nil {
				s.work.Lock()
				png, err = repo.Picture(name)
				s.work.Unlock()
			}
			if err != nil {
				if badRequest(err) {
					_, msg := errText(err)
					s.send(w, 400, canon.O("error", msg), "")
					return
				}
				panic(err)
			}
		}
		if png == nil {
			s.notFound(w)
			return
		}
		s.send(w, 200, png, "image/png")
		return
	}
	if strings.HasPrefix(path, "/api/config/") || strings.HasPrefix(path, "/api/flow/") {
		var out any
		var code int
		var err error
		if strings.HasPrefix(path, "/api/flow/") {
			out, code, err = s.flowGet(path, qs)
		} else {
			out, code, err = s.configGet(path, qs)
		}
		switch {
		case err != nil:
			t, msg := errText(err)
			if badRequest(err) {
				s.send(w, 400, canon.O("error", msg), "")
			} else {
				s.send(w, 500, canon.O("error", t+": "+msg), "")
			}
		case code == 404:
			s.notFound(w)
		default:
			if l, ok := out.([]any); ok && l == nil {
				out = []any{}
			}
			s.send(w, 200, out, "")
		}
		return
	}
	if s.canvasesGet(w, path) {
		return
	}
	s.notFound(w)
}
