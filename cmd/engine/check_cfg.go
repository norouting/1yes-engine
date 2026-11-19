// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Конфигурации клиентов в GitLab 1Yes (только Go): репо на конфигурацию – выгрузка конфигуратора (src/cf,
// src/cfe/<Имя>), в main – поставки клиента, правки – в ветках. Графа у такой конфигурации нет: исполнитель читает её из
// полного клона репо (<ENGINE_CFG_DIR>/<id>.git) на точке ответвления ветки от main – файлы и поиск по коду отвечает
// cfgCall вместо templatize и bsl-code-distributor, поэтому правка ветки ложится файлами целиком, без наложения диффа.
// Ручки – только панели graph-builder (Bearer ENGINE_MCP_ADMIN_TOKEN): тенант проверяет она и даёт токен чтения проекта,
// сервис его не хранит; адрес репо – только под ENGINE_CFG_GITLAB.
//
//	POST /cfg/check  – что 1С не скомпилирует в модулях ветки: секунды, без сценария, слотом и суточным пределом
//	                   сценариев MCP;
//	POST /cfg/scenario – сценарий объекта на main: что код конфигурации делает сейчас, до правки (run_scenario
//	                   клиентского MCP); секунды, слотом и суточным пределом сценариев MCP;
//	POST /cfg/report – отчёт об изменениях ветки по сценарию объекта: фоном, в очереди и пределах отчётов MCP;
//	GET  /cfg/report?repository_id=&id=&part= – готовность и текст частями;
//	POST /cfg/warm   – забрать main сразу после поставки, чтобы первая проверка не ждала;
//	DELETE /cfg/repo?repository_id= – репо удалено: клон, исходники и отчёты – с диска.
//
// Клиенту – только отказы по его ветке (cfgUser); сбой git, диска или исполнителя – общими словами, подробности – в
// журнал сервиса.
package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
)

const (
	cfgGrepCap     = 20000 // строк поиска, дальше – coverage partial, как у bsl-code-distributor
	cfgGrepThreads = "2"   // машина общая с продом исполнителя
	cfgMaxFile     = 20 << 20
	cfgScenWait    = 25 * time.Second // панель ждёт ответа 35 с
	cfgGitParallel = 2                // fetch разных репо разом
	cfgBusy        = "исполнитель не смог забрать репо – повторите через пару минут"
)

// cfgUser – отказ по ветке клиента: текст ему как есть.
type cfgUser struct{ msg string }

func (e cfgUser) Error() string { return e.msg }

func cfgRefuse(format string, a ...any) error { return cfgUser{fmt.Sprintf(format, a...)} }

// cfgSay – текст ошибки для клиента: отказ – как есть, сбой – общими словами и в журнал.
func cfgSay(id string, err error) string {
	var u cfgUser
	if errors.As(err, &u) {
		return u.msg
	}
	log.Printf("cfg %s: %v", id, err)
	return cfgBusy
}

type cfgRepos struct {
	mcp    *mcpServer
	gitlab string // префикс адресов репо: https://git.../
	dir    string
	mu     sync.Mutex
	locks  map[string]*sync.Mutex // git одного клона – по одному
	git    chan struct{}          // fetch разных клонов – не больше cfgGitParallel
	local  bool                   // engine local: main и ветку в клон кладёт localOpen, сети нет (local.go)
}

// cfgRequest – тело ручек: репо, токен чтения от панели, ветка и сценарий отчёта (поля build_report).
type cfgRequest struct {
	mcpArgs
	RepositoryID string `json:"repository_id"`
	GitURL       string `json:"git_url"`
	Token        string `json:"token"`
	// Profile – (base.Ext) профиль базы клиента (опции, константы, параметры сеанса), как у /check
	Profile *checkProfile `json:"profile"`
	// Field – поля формы для /cfg/explain: «откуда значение»
	Field []string `json:"field"`
}

// cfgBranch – правка ветки: base – точка ответвления от main (коммит прогона), files – изменённые модули и метаданные
// ветки целиком (путь от корня репо → текст), skipped – что прогон не видит.
type cfgBranch struct {
	label, base, rev string
	files            map[string]string
	skipped          []string
}

func newCfg(m *mcpServer) (*cfgRepos, error) {
	u := os.Getenv("ENGINE_CFG_GITLAB")
	if u == "" {
		return nil, nil
	}
	if m == nil || m.admin == "" {
		return nil, errors.New("нужны ENGINE_MCP_VALIDATE_URL и ENGINE_MCP_ADMIN_TOKEN: ручки – панели, отчёты – в очереди MCP")
	}
	if p, err := url.Parse(u); err != nil || p.Scheme != "https" && p.Scheme != "http" || p.Host == "" {
		return nil, fmt.Errorf("ENGINE_CFG_GITLAB – адрес GitLab: %q", u)
	}
	return &cfgRepos{mcp: m, gitlab: strings.TrimRight(u, "/") + "/", dir: envOr("ENGINE_CFG_DIR", filepath.Join(m.state, "cfg")),
		locks: map[string]*sync.Mutex{}, git: make(chan struct{}, cfgGitParallel)}, nil
}

// cfgID – id репо конфигурации панели: c- (репо клиента) или l- (конфигурация организации из 1Yes) и 10 знаков hex.
func cfgID(id string) bool {
	rest, ok := strings.CutPrefix(id, "c-")
	if !ok {
		rest, ok = strings.CutPrefix(id, "l-")
	}
	return ok && len(rest) == 10 && isHex(rest)
}

func (c *cfgRepos) lock(id string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.locks[id] == nil {
		c.locks[id] = &sync.Mutex{}
	}
	return c.locks[id]
}

func (c *cfgRepos) clone(id string) string { return filepath.Join(c.dir, id+".git") }

// request – тело ручки после проверки токена панели и адреса репо; msg – отказ.
func (c *cfgRepos) request(w http.ResponseWriter, r *http.Request) (*cfgRequest, int, string) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(c.mcp.admin)) != 1 {
		return nil, http.StatusUnauthorized, "нужен токен панели"
	}
	q := &cfgRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxBody)).Decode(q); err != nil {
		return nil, http.StatusBadRequest, "тело – JSON: " + err.Error()
	}
	q.Branch = strings.TrimSpace(q.Branch)
	switch {
	case !cfgID(q.RepositoryID):
		return nil, http.StatusBadRequest, "repository_id – id репо конфигурации"
	case !strings.HasPrefix(q.GitURL, c.gitlab) || !strings.HasSuffix(q.GitURL, "/"+q.RepositoryID+".git"):
		return nil, http.StatusBadRequest, "git_url – адрес этого репо в GitLab конфигураций"
	case q.Token == "":
		return nil, http.StatusBadRequest, "нужен token – чтение репо"
	}
	return q, 0, ""
}

// fetch – main (и ветка, если не пусто) в голый клон: только они, без чужих веток. Нет ветки в GitLab – отказ.
func (c *cfgRepos) fetch(q *cfgRequest, branch string) (*mcpGit, string, error) {
	g := &mcpGit{URL: q.GitURL, User: "oauth2", Token: q.Token, Main: "main"}
	dir := c.clone(q.RepositoryID)
	if c.local {
		return &mcpGit{Main: "main"}, dir, nil
	}
	c.git <- struct{}{}
	defer func() { <-c.git }()
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if err := os.MkdirAll(c.dir, 0o750); err != nil {
			return nil, "", err
		}
		_ = os.RemoveAll(dir) // клон, оборванный на середине
		if _, err := g.run(c.dir, "init", "-q", "--bare", dir); err != nil {
			return nil, "", err
		}
	}
	if _, err := g.run(dir, "fetch", "-q", "--no-tags", g.URL, "+refs/heads/main:refs/heads/main"); err != nil {
		if strings.Contains(err.Error(), "couldn't find remote ref") {
			return nil, "", cfgRefuse("в main ещё нет конфигурации – сначала поставка")
		}
		return nil, "", err
	}
	if branch != "" {
		ref := "refs/heads/" + branch
		if _, err := g.run(dir, "fetch", "-q", "--no-tags", g.URL, "+"+ref+":"+ref); err != nil {
			if strings.Contains(err.Error(), "couldn't find remote ref") {
				return nil, "", cfgRefuse("в репо нет ветки «%s» – запушьте правку (git push -u origin %s)", branch, branch)
			}
			return nil, "", err
		}
	}
	return g, dir, nil
}

// branch – правка ветки от main по свежему клону репо: сначала список файлов и пределы, потом их тексты. Отказ по
// ветке – cfgUser, остальное – сбой.
func (c *cfgRepos) branch(q *cfgRequest) (*cfgBranch, error) {
	branch := q.Branch
	switch {
	case branch == "":
		return nil, cfgRefuse("нужна ветка с правкой")
	case branch == "main":
		return nil, cfgRefuse("main – конфигурация клиента из поставок; проверяется ветка с правкой от main")
	case strings.HasPrefix(branch, "-") || exec.Command("git", "check-ref-format", "--branch", branch).Run() != nil:
		return nil, cfgRefuse("недопустимое имя ветки «%s»", branch)
	}
	l := c.lock(q.RepositoryID)
	l.Lock()
	defer l.Unlock()
	g, dir, err := c.fetch(q, branch)
	if err != nil {
		return nil, err
	}
	rev, err := g.line(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return nil, err
	}
	mainRev, err := g.line(dir, "rev-parse", "--verify", "--quiet", "refs/heads/main^{commit}")
	if err != nil {
		return nil, err
	}
	base, err := g.line(dir, "merge-base", rev, mainRev)
	if err != nil {
		return nil, cfgRefuse("у ветки «%s» нет общей истории с main – начните её заново от main и перенесите правку", branch)
	}
	if base == rev {
		return nil, cfgRefuse("в ветке «%s» нет своих коммитов от main – закоммитьте и запушьте правку", branch)
	}
	changed, err := g.run(dir, "diff", "--no-renames", "--name-status", "-z", base, rev)
	if err != nil {
		return nil, err
	}
	b := &cfgBranch{label: fmt.Sprintf("ветка %s (%.12s) от main в %.12s", branch, rev, base), base: base, rev: rev,
		files: map[string]string{}}
	var read []string
	f := strings.Split(changed, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		st, p := f[i], f[i+1]
		switch {
		case !strings.HasPrefix(p, "src/cf/") && !strings.HasPrefix(p, "src/cfe/") || !checkPath(p):
			b.skipped = append(b.skipped, p+" (вне конфигурации)")
		case !strings.HasSuffix(p, ".bsl") && !strings.HasSuffix(p, ".xml"):
			b.skipped = append(b.skipped, p)
		case st == "D":
			b.skipped = append(b.skipped, p+" (удалён)")
		default:
			read = append(read, p)
		}
	}
	switch {
	case len(read) == 0:
		return nil, cfgRefuse("в правке (%s) нет изменённых модулей и метаданных конфигурации", b.label)
	case len(read) > checkMaxFiles:
		return nil, cfgRefuse("в правке (%s) %d изменённых файлов конфигурации – за раз проверяется до %d. Обычно это "+
			"смена кодировки или переводов строк: сравни ветку с main (git diff --stat origin/main...HEAD) и верни "+
			"лишнее; большую доработку раздели на ветки", b.label, len(read), checkMaxFiles)
	}
	for _, p := range read {
		size, err := g.line(dir, "cat-file", "-s", rev+":"+p)
		if err != nil {
			return nil, err
		}
		if n, _ := strconv.Atoi(size); n > cfgMaxFile {
			return nil, cfgRefuse("файл %s – %d МБ: файлы конфигурации больше %d МБ не проверяются", p, n>>20, cfgMaxFile>>20)
		}
		if b.files[p], err = g.run(dir, "cat-file", "blob", rev+":"+p); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// warm – main репо в клон до первой проверки.
func (c *cfgRepos) warm(q *cfgRequest) error {
	_, err := c.head(q)
	return err
}

// head – свежая main репо в клоне и её коммит: на нём идёт сценарий.
func (c *cfgRepos) head(q *cfgRequest) (string, error) {
	l := c.lock(q.RepositoryID)
	l.Lock()
	defer l.Unlock()
	g, dir, err := c.fetch(q, "")
	if err != nil {
		return "", err
	}
	return g.line(dir, "rev-parse", "--verify", "--quiet", "refs/heads/main^{commit}")
}

// forget – удалённое репо: клон, разобранные исходники коммитов и отчёты.
func (c *cfgRepos) forget(id string) error {
	l := c.lock(id)
	l.Lock()
	defer l.Unlock()
	if err := os.RemoveAll(c.clone(id)); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(source.CacheDir, id)); err != nil {
		return err
	}
	c.mcp.forget(id)
	return nil
}

// open – конфигурация на коммите репо: файлы и поиск – из клона.
func (c *cfgRepos) open(id, sha string) (*source.Repo, error) {
	if len(sha) != 40 || !isHex(sha) {
		return nil, &source.SourceError{Msg: id + ": нужен полный коммит репо конфигурации"}
	}
	rp := source.Open(id, sha, "src/cf", filepath.Join(source.CacheDir, id, sha))
	rp.Call = c.call(c.clone(id), sha)
	return rp, nil
}

// call – ответы сервисов исходников по клону на коммите sha: файл коммита, поиск по коду; опций и синонимов у репо
// нет (пусто), остального – 404.
func (c *cfgRepos) call(dir, sha string) source.CallFunc {
	return func(method, raw string, body any, _ time.Duration, _ int) (int, []byte, error) {
		o, _ := body.(canon.Obj)
		switch {
		case method == "POST" && raw == source.Distributor+"/api/v1/git/file":
			return cfgFile(dir, cfgStr(o, "ref"), cfgStr(o, "file_path"))
		case method == "POST" && raw == source.Templatize+"/code-search":
			return cfgSearch(dir, sha, o)
		case method == "POST" && raw == source.Templatize+"/functional-option-values":
			return 200, canon.PyDumps(canon.O("options", canon.Obj{}), false), nil
		case method == "GET" && strings.HasPrefix(raw, source.Templatize+"/synonyms?"):
			return 200, canon.PyDumps(canon.O("data", []any{}), false), nil
		}
		return 404, canon.PyDumps(canon.O("detail", "нет у конфигурации из репо", "error", "нет у конфигурации из репо"),
			false), nil
	}
}

func cfgStr(o canon.Obj, k string) string {
	v, _ := o.Get(k)
	s, _ := v.(string)
	return s
}

func cfgInt(o canon.Obj, k string, def int) int {
	v, _ := o.Get(k)
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return def
}

// cfgFile – файл коммита: 200 и байты; нет файла – 400 «does not exist», как у bsl-code-distributor.
func cfgFile(dir, ref, path string) (int, []byte, error) {
	if len(ref) != 40 || !isHex(ref) || !checkPath(path) {
		return 400, canon.PyDumps(canon.O("detail", "ref – коммит, file_path – путь от корня репо"), false), nil
	}
	cmd := exec.Command("git", "-C", dir, "cat-file", "blob", ref+":"+path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return 200, out, nil
	}
	msg := strings.TrimSpace(stderr.String())
	if strings.Contains(msg, "does not exist") || strings.Contains(msg, "Not a valid object name") {
		return 400, canon.PyDumps(canon.O("detail", "path '"+path+"' does not exist in '"+ref+"'"), false), nil
	}
	log.Printf("cfg файл %s:%s: %s", ref, path, msg)
	return 500, canon.PyDumps(canon.O("detail", "файл не прочитан"), false), nil
}

// cfgSpecs – запрос и маски /code-search, как у templatize (bsl-code-distributor): маска без ведущего «*» – от любого
// уровня дерева, {a,b} – варианты, по умолчанию *.bsl.
func cfgSpecs(o canon.Obj) (string, []string) {
	query, glob := cfgStr(o, "query"), cfgStr(o, "path_glob")
	if glob == "" {
		glob = "*.bsl"
	}
	var specs []string
	for _, g := range cfgBraces(glob) {
		if !strings.HasPrefix(g, "*") && !strings.HasPrefix(g, ":(") && !strings.HasPrefix(g, "/") {
			g = "*" + g
		}
		specs = append(specs, g)
	}
	return query, specs
}

// cfgSearch – поиск по коду коммита sha, как /code-search templatize (bsl-code-distributor): git grep буквально по
// маскам cfgSpecs; строки – без пробелов по краям.
func cfgSearch(dir, sha string, o canon.Obj) (int, []byte, error) {
	query, specs := cfgSpecs(o)
	args := []string{"-C", dir, "-c", "core.quotePath=false", "-c", "grep.threads=" + cfgGrepThreads, "grep",
		"--no-color", "-I", "-n", "-z", "--fixed-strings"}
	if cs, ok := o.Get("case_sensitive"); ok && cs == false {
		args = append(args, "-i")
	}
	args = append(append(args, "-e", query, sha, "--"), specs...)
	cmd := exec.Command("git", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0) {
		log.Printf("cfg поиск %s: %s", sha, strings.TrimSpace(stderr.String()))
		return 500, canon.PyDumps(canon.O("error", "поиск не выполнен"), false), nil
	}
	var matches []any
	partial := false
	for _, rec := range bytes.Split(out, []byte("\n")) {
		name, tail, ok := bytes.Cut(rec, []byte{0})
		if !ok {
			continue
		}
		num, text, ok := bytes.Cut(tail, []byte{0})
		n, err := strconv.Atoi(string(num))
		if !ok || err != nil {
			continue
		}
		if len(matches) == cfgGrepCap {
			partial = true
			break
		}
		matches = append(matches, cfgMatch(strings.TrimPrefix(strings.ToValidUTF8(string(name), "�"), sha+":"), n, text))
	}
	return cfgSearchReply(o, sha, query, specs, matches, partial)
}

// cfgMatch – строка выдачи поиска: текст – без пробелов по краям.
func cfgMatch(path string, line int, text []byte) canon.Obj {
	return canon.O("file_path", path, "line", line, "text", py.Strip(strings.ToValidUTF8(string(text), "�")))
}

// cfgSearchReply – ответ /code-search: окно offset/limit из найденного (не больше cfgGrepCap строк, partial – были
// ещё).
func cfgSearchReply(o canon.Obj, sha, query string, specs []string, matches []any, partial bool) (int, []byte, error) {
	offset, limit := max(cfgInt(o, "offset", 0), 0), max(cfgInt(o, "limit", 100), 0)
	window := matches[min(offset, len(matches)):min(offset+limit, len(matches))]
	var next any
	if offset+len(window) < len(matches) {
		next = offset + len(window)
	}
	coverage := "none"
	switch {
	case partial:
		coverage = "partial"
	case len(matches) > 0:
		coverage = "complete"
	}
	return 200, canon.PyDumps(canon.O("repository_id", cfgStr(o, "repository_id"), "commit_sha", sha, "query", query,
		"path_glob", strings.Join(specs, " "), "output_mode", "content", "total", len(matches), "matches", cfgList(window),
		"files", []any{}, "total_files", nil, "offset", offset, "next_offset", next, "truncated", next != nil,
		"coverage", coverage, "notes", []any{}), false), nil
}

func cfgList(xs []any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}

// cfgBraces – {a,b} маски как в bash (вложенные – тоже): pathspec git скобок не знает.
func cfgBraces(s string) []string {
	i := strings.IndexByte(s, '{')
	if i < 0 {
		return []string{s}
	}
	depth, parts, from := 0, []string{}, i+1
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				parts = append(parts, s[from:j])
				var out []string
				for _, p := range parts {
					out = append(out, cfgBraces(s[:i]+p+s[j+1:])...)
				}
				return out
			}
		case ',':
			if depth == 1 {
				parts = append(parts, s[from:j])
				from = j + 1
			}
		}
	}
	return []string{s}
}

func (s *checkServer) cfgFail(w http.ResponseWriter, code int, msg string) {
	checkReply(w, code, canon.O("error", msg))
}

// cfgFailErr – отказ по ветке – 422 его текстом, сбой – 503 общими словами.
func (s *checkServer) cfgFailErr(w http.ResponseWriter, id string, err error) {
	code := http.StatusServiceUnavailable
	if errors.As(err, new(cfgUser)) {
		code = http.StatusUnprocessableEntity
	}
	s.cfgFail(w, code, cfgSay(id, err))
}

// cfgWarm – main нового репо в клон сразу после поставки: первая проверка ветки не ждёт клонирования.
func (s *checkServer) cfgWarm(w http.ResponseWriter, r *http.Request) {
	q, code, msg := s.cfg.request(w, r)
	if msg != "" {
		s.cfgFail(w, code, msg)
		return
	}
	if err := s.cfg.warm(q); err != nil {
		s.cfgFailErr(w, q.RepositoryID, err)
		return
	}
	checkReply(w, http.StatusOK, canon.O("ok", true))
}

// cfgForget – репо удалено в панели: его клон, исходники и отчёты – с диска. Общую блокировку прогонов не берёт: она
// ждала бы чужие отчёты, а новые проверки ждали бы её; идущий прогон удалённого репо просто не допишется.
func (s *checkServer) cfgForget(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.mcp.admin)) != 1 {
		s.cfgFail(w, http.StatusUnauthorized, "нужен токен панели")
		return
	}
	id := r.URL.Query().Get("repository_id")
	if !cfgID(id) {
		s.cfgFail(w, http.StatusBadRequest, "repository_id – id репо конфигурации")
		return
	}
	if err := s.cfg.forget(id); err != nil {
		log.Printf("cfg %s не удалено: %v", id, err)
		s.cfgFail(w, http.StatusInternalServerError, "репо не удалено с диска исполнителя")
		return
	}
	checkReply(w, http.StatusOK, canon.O("ok", true))
}

func (s *checkServer) cfgCheck(w http.ResponseWriter, r *http.Request) {
	q, code, msg := s.cfg.request(w, r)
	if msg != "" {
		s.cfgFail(w, code, msg)
		return
	}
	b, err := s.cfg.branch(q)
	if err != nil {
		s.cfgFailErr(w, q.RepositoryID, err)
		return
	}
	select {
	case s.mcp.scen <- struct{}{}:
	case <-r.Context().Done():
		return
	case <-time.After(cfgScenWait):
		s.cfgFail(w, http.StatusServiceUnavailable, "исполнитель занят – повторите через минуту")
		return
	}
	defer func() {
		s.trim()
		<-s.mcp.scen
	}()
	if !s.mcp.take(q.RepositoryID, 0) {
		s.cfgFail(w, http.StatusTooManyRequests, fmt.Sprintf("на сегодня проверки по этой конфигурации закончились (%d в "+
			"сутки) – продолжите завтра", s.mcp.limitsOf(q.RepositoryID).Scenarios))
		return
	}
	t0 := time.Now()
	text, n, err := s.cfgCompile(q.RepositoryID, b)
	if err != nil {
		log.Printf("cfg проверка %s %s: %v", q.RepositoryID, b.rev, err)
		s.cfgFail(w, http.StatusUnprocessableEntity, "исполнитель не смог проверить ветку – повторите позже; повторится – "+
			"напишите нам")
		return
	}
	checkReply(w, http.StatusOK, canon.O("label", b.label, "base", b.base, "rev", b.rev,
		"files", cfgStrs(slices.Sorted(maps.Keys(b.files))), "skipped", cfgStrs(b.skipped), "errors", n, "text", text,
		"took_sec", time.Since(t0).Round(time.Second).Seconds()))
}

// cfgScenario – сценарий объекта на свежей main репо: ход, решения, что код ставит в объект, движения. Сбой
// исполнителя на сценарии – общими словами, как у отчёта.
func (s *checkServer) cfgScenario(w http.ResponseWriter, r *http.Request) {
	q, code, msg := s.cfg.request(w, r)
	if msg != "" {
		s.cfgFail(w, code, msg)
		return
	}
	id := q.RepositoryID
	if q.Object == "" {
		s.cfgFail(w, http.StatusBadRequest, "нужен object – объект сценария («Документ.Имя»)")
		return
	}
	cq := q.request(id)
	cq.Profile = q.Profile
	if _, msg := checkSpec(&cq); msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	rev, err := s.cfg.head(q)
	if err != nil {
		s.cfgFailErr(w, id, err)
		return
	}
	t, name, _, _ := source.ParseObject(q.Object)
	rp, err := s.cfg.open(id, rev)
	var ok bool
	if err == nil {
		_, ok, err = rp.ObjectXML(t, name)
	}
	if err != nil {
		s.cfgFailErr(w, id, err)
		return
	}
	if !ok {
		s.cfgFail(w, http.StatusUnprocessableEntity, fmt.Sprintf("в main нет объекта %s – вид и имя, как в метаданных",
			q.Object))
		return
	}
	cq.Commit, cq.cfg = rev, true
	spec, msg := checkSpec(&cq)
	if msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	select {
	case s.mcp.scen <- struct{}{}:
	case <-r.Context().Done():
		return
	case <-time.After(cfgScenWait):
		s.cfgFail(w, http.StatusServiceUnavailable, "исполнитель занят – повторите через минуту")
		return
	}
	defer func() {
		s.trim()
		<-s.mcp.scen
	}()
	if !s.mcp.take(id, 0) {
		s.cfgFail(w, http.StatusTooManyRequests, fmt.Sprintf("на сегодня сценарии и проверки по этой конфигурации "+
			"закончились (%d в сутки) – продолжите завтра", s.mcp.limitsOf(id).Scenarios))
		return
	}
	t0 := time.Now()
	text, _, what, err := s.run(&cq, spec)
	if err != nil {
		s.mcp.count(id, func(u *mcpUsage) { u.ScenarioErrors++ })
		msg := checkErr(err)
		if cfgJobError(msg) != msg {
			log.Printf("cfg сценарий %s %s %s: %s", id, rev, q.Object, msg)
			msg = "исполнитель не прошёл этот сценарий – поменяйте форму, данные или объект"
		}
		s.cfgFail(w, http.StatusUnprocessableEntity, msg)
		return
	}
	checkReply(w, http.StatusOK, canon.O("commit", rev, "text", cfgWords(what+"\n\n"+withBaseInputs(text, cq.inputs)),
		"took_sec", time.Since(t0).Round(time.Second).Seconds()))
}

// cfgJobError – причина несобранного отчёта для клиента: сообщение исполнителя о сценарии («нет формы ...») – как
// есть, перезапуск – «поставьте снова», сбой самого исполнителя (исключение порта, паника, сервис исходников) – общими
// словами, подробности – в журнале сервиса.
func cfgJobError(msg string) string {
	if strings.HasPrefix(msg, "сервис перезапущен") {
		return "исполнитель перезапущен во время сборки – поставьте тот же отчёт снова"
	}
	head, _, _ := strings.Cut(msg, ":")
	exc := head != "" && !strings.ContainsFunc(head, func(r rune) bool { return !unicode.IsLetter(r) && r != '.' && r != '_' }) &&
		(strings.HasSuffix(head, "Error") || strings.HasSuffix(head, "Exception"))
	if exc || strings.HasPrefix(msg, "исполнитель упал") || strings.Contains(msg, "bsl-code-distributor") ||
		strings.Contains(msg, "templatize") || !strings.ContainsFunc(msg, func(r rune) bool {
		return unicode.Is(unicode.Cyrillic, r)
	}) {
		return "исполнитель не прошёл этот сценарий на конфигурации ветки – поставьте отчёт по другому объекту или " +
			"сценарию; ошибки ветки покажет проверка"
	}
	return msg
}

func cfgStrs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// cfgCompile – разделы проверки черновика по правке ветки (как у /check после отчёта): ошибки компиляции, процедуры,
// которые не разбираются, тонкий клиент, обработчики форм без процедуры, перехваты расширения, XML, который 1С не
// загрузит или пропустит молча; n – пунктов всего.
func (s *checkServer) cfgCompile(id string, b *cfgBranch) (string, int, error) {
	s.running.RLock()
	defer s.running.RUnlock()
	repo, err := s.cfg.open(id, b.base)
	if err != nil {
		return "", 0, err
	}
	files, drafts, err := draftOverlay(repo, b.files)
	if err != nil {
		return "", 0, err
	}
	before, after, _, _, err := flows.Sides(repo, "", files, b.label)
	if err != nil {
		return "", 0, err
	}
	unread, skip, err := draftUnread(before, after, drafts)
	if err != nil {
		return "", 0, err
	}
	hooks, err := draftHooks(after, drafts)
	if err != nil {
		return "", 0, err
	}
	if len(skip) > 0 {
		drafts = maps.Clone(drafts)
		maps.DeleteFunc(drafts, func(p, _ string) bool { return skip[p] })
	}
	broken, err := draftSyntax(repo, drafts)
	if err != nil {
		return "", 0, err
	}
	thin, err := draftThin(repo, drafts)
	if err != nil {
		return "", 0, err
	}
	compiled, err := draftCompile(before, after, drafts)
	if err != nil {
		return "", 0, err
	}
	handlers, err := draftHandlers(before, after, drafts)
	if err != nil {
		return "", 0, err
	}
	loaded, err := draftXML(before, after, drafts)
	if err != nil {
		return "", 0, err
	}
	queries, err := draftQueries(before, after, drafts)
	if err != nil {
		return "", 0, err
	}
	n := len(hooks) + len(broken) + len(thin) + len(compiled) + len(handlers) + len(loaded) + len(unread) + len(queries)
	head := fmt.Sprintf("# Проверка: %s\n\nФайлов правки: %d.", b.label, len(b.files))
	if n == 0 {
		head += " Ошибок, из-за которых 1С не скомпилирует или не исполнит правку, не найдено."
	}
	if len(b.skipped) > 0 {
		head += "\n\nНе проверено: " + strings.Join(b.skipped, "; ") + "."
	}
	text := withUnread(withXML(withHooks(withQueries(withCompile(withHandlers(withThin(withSyntax(head, broken), thin),
		handlers), compiled), queries), hooks), loaded), unread)
	if !slices.ContainsFunc(compiled, func(x string) bool { return strings.Contains(x, "Forms/") }) {
		text = strings.Replace(text, " "+cfgFormAttrs, "", 1)
	}
	return cfgWords(text), n, nil
}

// cfgFormAttrs – совет о реквизитах формы из раздела компиляции: без ошибок в модулях форм он не к месту.
const cfgFormAttrs = "Реквизиты формы компилятор берёт из Form.xml (с расширениями): реквизит из «Работы вручную» " +
	"добавь в Form.xml формы в черновике, созданный ИзменитьРеквизиты читай как ЭтаФорма[\"Имя\"]."

// cfgWords – тексты проверки и отчёта, общие с sdd-агентом, – словами репо конфигурации: правка – ветка, а не
// черновик, ручной работы спецификации нет, данных проверки (JSON) клиент не получает, проверки 1С – как в
// конфигураторе.
var cfgWords = strings.NewReplacer(
	"реквизит из «Работы вручную» добавь в Form.xml формы в черновике", "новый реквизит формы добавь в её Form.xml",
	" (данные – в JSON)", "",
	"; где – в данных проверки.", ".",
	" – в данных проверки.", " – в отчёт не вошли.",
	"так их находит CheckConfig 1С 8.3.27", "как их найдёт «Проверка конфигурации» в конфигураторе",
	"так это находит CheckConfig 1С", "так это найдёт «Проверка конфигурации» в конфигураторе",
	"(CheckConfig 1С 8.3.27)", "(«Проверка конфигурации» в конфигураторе)",
	"Загрузка конфигурации из файлов (1С 8.3.27)", "Загрузка конфигурации из файлов",
	"прогон её не исполнял", "исполнитель её не проверял",
	"До кода этих процедур прогон не дойдёт", "Платформа эти процедуры не вызовет",
	"черновик ветки", "правка ветки",
	"исправь черновик", "исправь правку",
	"поправь форму в черновике", "поправь форму в ветке",
	"нет в черновике", "нет в ветке",
	"Перехваты черновика", "Перехваты расширения",
	"коммит графа", "коммит",
	"[[src]] ставь по прочитанному коду", "вывод подтверждай прочитанным кодом",
	"; номер – текст запроса в JOURNAL.json", "",
	"черновика", "ветки",
).Replace

func (s *checkServer) cfgReport(w http.ResponseWriter, r *http.Request) {
	q, code, msg := s.cfg.request(w, r)
	if msg != "" {
		s.cfgFail(w, code, msg)
		return
	}
	m, id := s.mcp, q.RepositoryID
	if q.Object == "" {
		s.cfgFail(w, http.StatusBadRequest, "нужен object – объект сценария («Документ.Имя»)")
		return
	}
	cq := q.request(id)
	cq.Profile = q.Profile
	if _, msg := checkSpec(&cq); msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	if n, full := m.busy(id); full {
		s.cfgFail(w, http.StatusTooManyRequests, fmt.Sprintf("отчётов по этой конфигурации в работе: %d из %d – дождитесь их",
			n, m.limitsOf(id).Open))
		return
	}
	b, err := s.cfg.branch(q)
	if err != nil {
		s.cfgFailErr(w, id, err)
		return
	}
	t, name, _, err := source.ParseObject(q.Object)
	if err != nil {
		s.cfgFail(w, http.StatusUnprocessableEntity, checkErr(err))
		return
	}
	rp, err := s.cfg.open(id, b.base)
	var ok bool
	if err == nil {
		_, ok, err = rp.ObjectXML(t, name)
	}
	if err != nil {
		s.cfgFailErr(w, id, err)
		return
	}
	if !ok {
		s.cfgFail(w, http.StatusUnprocessableEntity, fmt.Sprintf("в main нет объекта %s.%s – вид и имя, как в метаданных "+
			"(новый объект ветки отчёт пока не разбирает)", t, name))
		return
	}
	cq.Files, cq.Label, cq.Commit, cq.cfg = b.files, "ветки "+q.Branch, b.base, true
	spec, msg := checkSpec(&cq)
	if msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	if !m.take(id, 1) {
		s.cfgFail(w, http.StatusTooManyRequests, fmt.Sprintf("на сегодня отчёты по этой конфигурации закончились (%d в сутки)",
			m.limitsOf(id).Reports))
		return
	}
	files := slices.Sorted(maps.Keys(b.files))
	j, ahead := m.add(id, "1yes", q.Object, b.label, files)
	go s.mcpJobRun(j.ID, cq, spec, b.skipped)
	checkReply(w, http.StatusOK, canon.O("id", j.ID, "ahead", ahead, "label", b.label, "files", cfgStrs(files),
		"skipped", cfgStrs(b.skipped)))
}

func (s *checkServer) cfgReportGet(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.mcp.admin)) != 1 {
		s.cfgFail(w, http.StatusUnauthorized, "нужен токен панели")
		return
	}
	m, v := s.mcp, r.URL.Query()
	j, ahead := m.get(v.Get("id"))
	if j == nil || j.Repo != v.Get("repository_id") || !cfgID(j.Repo) {
		s.cfgFail(w, http.StatusNotFound, fmt.Sprintf("нет отчёта %q (отчёты хранятся %d дн.)", v.Get("id"),
			int(m.keep.Hours()/24)))
		return
	}
	out := canon.O("id", j.ID, "state", j.State, "object", j.Object, "label", j.Branch, "files", cfgStrs(j.Files))
	switch j.State {
	case "queued":
		checkReply(w, http.StatusOK, append(out, canon.O("ahead", ahead, "waited_sec", int(time.Since(j.Created).Seconds()))...))
		return
	case "running":
		checkReply(w, http.StatusOK, append(out, canon.O("running_sec", int(time.Since(j.Started).Seconds()))...))
		return
	case "failed":
		checkReply(w, http.StatusOK, append(out, canon.O("error", cfgJobError(j.Error))...))
		return
	}
	text, err := os.ReadFile(filepath.Join(m.dir, j.ID+".md"))
	if err != nil {
		s.cfgFail(w, http.StatusInternalServerError, "текст отчёта не прочитан")
		return
	}
	parts := splitReport(string(text), mcpPart)
	part, _ := strconv.Atoi(v.Get("part"))
	part = max(part, 1)
	if part > len(parts) {
		s.cfgFail(w, http.StatusBadRequest, fmt.Sprintf("у отчёта частей %d", len(parts)))
		return
	}
	checkReply(w, http.StatusOK, append(out, canon.O("part", part, "parts", len(parts), "text", parts[part-1],
		"took_sec", int(j.Finished.Sub(j.Started).Seconds()))...))
}
