// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт – нет (только Go): engine mcp – автономный MCP-коннектор исполнителя по локальным git-репо выгрузки
// конфигурации без внешних сервисов. Один контракт инструментов работает в двух транспортах:
//   - stdio (по умолчанию, без --addr) – локальный запуск рядом с агентом;
//   - HTTP POST /mcp + GET /healthz (с --addr) – работа на своём сервере и доступ снаружи (HTTPS / туннель)
//     с проверкой Bearer-токена (--token, ENGINE_MCP_TOKEN или --token-file с живым отзывом без перезапуска).
package main

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/par"
)

const localMCPUsage = `engine mcp --repo [ИМЯ=]ПУТЬ [--repo ...] [--main ВЕТКА] [--src КАТАЛОГ] [--profile ФАЙЛ]
           [--state КАТАЛОГ] [--addr ХОСТ:ПОРТ (--token ТОКЕН | --token-file ФАЙЛ | --no-auth)]
    автономный MCP-коннектор исполнителя по локальному git-репо конфигурации:
    без --addr – транспорт stdio (локально рядом с агентом);
    с --addr   – HTTP POST /mcp и GET /healthz (для своего сервера и доступа снаружи; вне localhost обязателен токен)`

var localMCPCapabilities = []string{
	"repo_info",
	"check_branch",
	"run_scenario",
	"build_report",
	"get_report",
	"render_form",
	"explain_field",
}

type localMCPRepo struct {
	alias   string
	path    string
	main    string
	src     string
	profile string
	mu      sync.Mutex
}

type localMCPJobMeta struct {
	alias  string
	repoID string
	sha    string
	fix    *strings.Replacer
}

type localMCPAuth struct {
	token     string
	tokenFile string
	noAuth    bool
}

func (a localMCPAuth) check(r *http.Request) (bool, string) {
	if a.noAuth {
		return true, ""
	}
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || got == "" {
		return false, "нужен заголовок Authorization: Bearer <токен>"
	}
	expected := a.token
	if a.tokenFile != "" {
		raw, err := os.ReadFile(a.tokenFile)
		if err != nil {
			return false, "токен отозван или недоступен"
		}
		expected = strings.TrimSpace(string(raw))
	}
	if expected == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		return false, "неверный или отозванный токен"
	}
	return true, ""
}

type localMCPServer struct {
	state     string
	srv       *checkServer
	repos     map[string]*localMCPRepo
	repoOrder []string
	auth      localMCPAuth

	jobsMu sync.Mutex
	jobs   map[string]localMCPJobMeta
}

type localMCPOpts struct {
	repos     []string
	main      string
	src       string
	profile   string
	state     string
	addr      string
	token     string
	tokenFile string
	noAuth    bool
}

type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }
func (f *stringListFlag) Set(v string) error {
	*f = append(*f, v)
	return nil
}

func localMCPParse(argv []string) (localMCPOpts, string) {
	var o localMCPOpts
	var repos stringListFlag
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.Var(&repos, "repo", "")
	fs.StringVar(&o.main, "main", "", "")
	fs.StringVar(&o.src, "src", "", "")
	fs.StringVar(&o.profile, "profile", "", "")
	fs.StringVar(&o.state, "state", "", "")
	fs.StringVar(&o.addr, "addr", "", "")
	fs.StringVar(&o.token, "token", "", "")
	fs.StringVar(&o.tokenFile, "token-file", "", "")
	fs.BoolVar(&o.noAuth, "no-auth", false, "")
	fs.Usage = func() {}
	if err := fs.Parse(argv); err != nil {
		return o, localMCPUsage
	}
	o.repos = append(repos, fs.Args()...)
	if len(o.repos) == 0 {
		return o, localMCPUsage
	}
	if o.token == "" && o.tokenFile == "" {
		o.token = strings.TrimSpace(os.Getenv("ENGINE_MCP_TOKEN"))
	}
	if o.tokenFile == "" {
		o.tokenFile = strings.TrimSpace(os.Getenv("ENGINE_MCP_TOKEN_FILE"))
	}
	if o.addr != "" {
		if o.token != "" && o.tokenFile != "" {
			return o, "укажите либо --token, либо --token-file"
		}
		if o.noAuth && (o.token != "" || o.tokenFile != "") {
			return o, "--no-auth нельзя совмещать с --token или --token-file"
		}
		if o.token == "" && o.tokenFile == "" {
			if !o.noAuth {
				return o, "для HTTP-режима (--addr) нужен --token, --token-file или ENGINE_MCP_TOKEN (для локальной отладки на localhost допустим --no-auth)"
			}
			if !isLoopbackAddr(o.addr) {
				return o, "для прослушивания вне localhost нужен --token, --token-file или ENGINE_MCP_TOKEN"
			}
		}
	}
	return o, ""
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func newLocalMCPServer(o localMCPOpts) (*localMCPServer, error) {
	state := o.state
	if state == "" {
		state = filepath.Join(config.Home, "local")
	}
	srv, err := localServer(state)
	if err != nil {
		return nil, err
	}
	m := &localMCPServer{
		state: state,
		srv:   srv,
		repos: map[string]*localMCPRepo{},
		auth: localMCPAuth{
			token:     o.token,
			tokenFile: o.tokenFile,
			noAuth:    o.noAuth,
		},
		jobs: map[string]localMCPJobMeta{},
	}
	for _, spec := range o.repos {
		alias, rawPath, hasAlias := strings.Cut(spec, "=")
		if !hasAlias {
			rawPath = spec
			alias = ""
		}
		rawPath = strings.TrimSpace(rawPath)
		if rawPath == "" {
			return nil, fmt.Errorf("пустой путь репо в %q", spec)
		}
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			return nil, err
		}
		if alias == "" {
			alias = filepath.Base(absPath)
		}
		alias = strings.TrimSpace(alias)
		if alias == "" || strings.ContainsAny(alias, "/\\ \t\r\n") {
			return nil, fmt.Errorf("недопустимое имя репо %q", alias)
		}
		if _, dup := m.repos[alias]; dup {
			return nil, fmt.Errorf("дубликат имени репо %q – задайте уникальное имя через имя=путь", alias)
		}
		m.repos[alias] = &localMCPRepo{
			alias:   alias,
			path:    absPath,
			main:    o.main,
			src:     o.src,
			profile: o.profile,
		}
		m.repoOrder = append(m.repoOrder, alias)
	}
	return m, nil
}

func localMCPMain(argv []string) int {
	o, msg := localMCPParse(argv)
	if msg != "" {
		return flowsFail(2, msg)
	}
	base.Ext = true
	par.GC()
	m, err := newLocalMCPServer(o)
	if err != nil {
		return flowsFail(2, err.Error())
	}
	log.SetOutput(os.Stderr)
	if o.addr == "" {
		if err := m.serveStdio(os.Stdin, os.Stdout); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	}
	log.Printf("engine mcp: http://%s/mcp, репозитории %v", o.addr, m.repoOrder)
	hs := &http.Server{
		Addr:              o.addr,
		Handler:           m.httpHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := hs.ListenAndServe(); err != nil {
		return flowsFail(1, err.Error())
	}
	return 0
}

type localMCPReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (m *localMCPServer) serveStdio(r io.Reader, w io.Writer) error {
	br := bufio.NewReaderSize(r, 64*1024)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				if len(trimmed) > mcpMaxBody {
					_ = enc.Encode(map[string]any{
						"jsonrpc": "2.0",
						"id":      nil,
						"error":   map[string]any{"code": -32600, "message": "запрос превышает предел размера"},
					})
					continue
				}
				var req localMCPReq
				if jerr := json.Unmarshal([]byte(trimmed), &req); jerr != nil || req.Method == "" {
					_ = enc.Encode(map[string]any{
						"jsonrpc": "2.0",
						"id":      nil,
						"error":   map[string]any{"code": -32700, "message": "ожидается запрос JSON-RPC"},
					})
					continue
				}
				if len(req.ID) == 0 {
					continue // уведомление JSON-RPC
				}
				res, code, msg := m.dispatch("", req.Method, req.Params)
				out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
				if code != 0 {
					out["error"] = map[string]any{"code": code, "message": msg}
				} else {
					out["result"] = res
				}
				if werr := enc.Encode(out); werr != nil {
					return werr
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (m *localMCPServer) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"version":      engineVersion(),
			"repos":        m.repoOrder,
			"capabilities": localMCPCapabilities,
		})
	})
	mux.HandleFunc("POST /mcp", m.handleHTTP)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "используйте POST /mcp", http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("DELETE /mcp", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "сессии не используются", http.StatusMethodNotAllowed)
	})
	return mux
}

func (m *localMCPServer) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if ok, reason := m.auth.check(r); !ok {
		http.Error(w, reason, http.StatusUnauthorized)
		return
	}
	repoHint := strings.TrimSpace(r.URL.Query().Get("repository_id"))
	if repoHint != "" {
		if _, ok := m.repos[repoHint]; !ok {
			http.Error(w, "репозиторий «"+repoHint+"» не подключён", http.StatusForbidden)
			return
		}
	}
	var req localMCPReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxBody)).Decode(&req); err != nil || req.Method == "" {
		http.Error(w, "ожидается запрос JSON-RPC", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	res, code, msg := m.dispatch(repoHint, req.Method, req.Params)
	out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if code != 0 {
		out["error"] = map[string]any{"code": code, "message": msg}
	} else {
		out["result"] = res
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (m *localMCPServer) instructions(repoHint string) string {
	target := strings.Join(m.repoOrder, ", ")
	if repoHint != "" {
		target = repoHint
	}
	return "Автономный исполнитель 1С по локальному git-репо (" + target + "): работает без сервисов облака и без базы данных. " +
		"Поддерживает: repo_info (актуальный Git SHA, ветка и возможности), check_branch (проверка компиляции, XML и обработчиков ветки), " +
		"run_scenario (исполнение сценария объекта), build_report и get_report (сравнение до/после по ветке), " +
		"render_form (дерево и холст формы), explain_field (источник значения поля формы). " +
		"Для фиксации ревизии передавайте expected_sha – при расхождении с фактическим коммитом вызов будет отклонён."
}

func (m *localMCPServer) toolsList() []any {
	commonProps := map[string]any{
		"repository_id": map[string]any{"type": "string",
			"description": "Имя подключённого репо (необязательно, если подключён один репо)"},
		"main": map[string]any{"type": "string",
			"description": "Основная ветка (по умолчанию как при запуске или main/master)"},
		"expected_sha": map[string]any{"type": "string",
			"description": "Ожидаемый Git SHA (полный или префикс от 7 символов); при несовпадении вызов отклоняется"},
	}
	withCommon := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range commonProps {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	scenarioProps := withCommon(mcpScenarioProps)
	reportProps := withCommon(mcpScenarioProps)
	reportProps["branch"] = map[string]any{"type": "string",
		"description": "Ветка с правкой от main (по умолчанию текущая ветка HEAD)"}
	reportProps["wait"] = map[string]any{"type": "boolean",
		"description": "Дождаться завершения отчёта в этом же вызове (по умолчанию false – вернуть id для get_report)"}

	formProps := withCommon(map[string]any{
		"object":   mcpScenarioProps["object"],
		"form":     mcpScenarioProps["form"],
		"existing": mcpScenarioProps["existing"],
		"data":     mcpScenarioProps["data"],
		"fo":       mcpScenarioProps["fo"],
		"branch":   map[string]any{"type": "string", "description": "Ветка с правкой (необязательно; без неё – на main)"},
		"out":      map[string]any{"type": "string", "description": "Каталог для PNG и JSON холста формы"},
	})
	explainProps := withCommon(mcpScenarioProps)
	explainProps["branch"] = map[string]any{"type": "string", "description": "Ветка с правкой (необязательно; без неё – на main)"}
	explainProps["field"] = map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"minItems":    1,
		"description": "Имена полей формы, откуда нужно проследить значение",
	}

	return []any{
		map[string]any{
			"name":        "repo_info",
			"description": "Возвращает имя репо, основную ветку, текущую ветку, точные Git SHA, признак незакоммиченных правок, версию исполнителя и список возможностей.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repository_id": commonProps["repository_id"],
					"main":          commonProps["main"],
				},
			},
		},
		map[string]any{
			"name":        "check_branch",
			"description": "Проверяет ветку с правкой против main: компиляция BSL, синтаксис, тонкий клиент, обработчики форм, перехваты расширений, XML и запросы. Различает дефекты конфигурации и ошибки входа.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": withCommon(map[string]any{
					"branch": map[string]any{"type": "string",
						"description": "Ветка с правкой (по умолчанию текущая ветка HEAD)"},
				}),
			},
		},
		map[string]any{
			"name":        "run_scenario",
			"description": "Исполняет сценарий объекта 1С («Документ.Имя», «Справочник.Имя») на основной ветке конфигурации без базы данных: ход, решения, реквизиты, отмены и движения.",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"object"},
				"properties": scenarioProps,
			},
		},
		map[string]any{
			"name":        "build_report",
			"description": "Строит отчёт об изменениях ветки по сценарию объекта: что правка меняет в поведении конфигурации. Возвращает id для get_report (или готовый отчёт при wait=true).",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"object"},
				"properties": reportProps,
			},
		},
		map[string]any{
			"name":        "get_report",
			"description": "Возвращает статус и текст отчёта build_report по id (частями по part, начиная с 1).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"id"},
				"properties": map[string]any{
					"repository_id": commonProps["repository_id"],
					"id":            map[string]any{"type": "string"},
					"part":          map[string]any{"type": "integer", "minimum": 1},
				},
			},
		},
		map[string]any{
			"name":        "render_form",
			"description": "Собирает форму объекта как её увидит пользователь (дерево, скрытые элементы, PNG и холст редактора «Формы»).",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"object"},
				"properties": formProps,
			},
		},
		map[string]any{
			"name":        "explain_field",
			"description": "Объясняет, откуда берётся значение поля формы: шаги кода, реквизиты, константы, опции и регистры.",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"object", "field"},
				"properties": explainProps,
			},
		},
	}
}

func (m *localMCPServer) dispatch(repoHint, method string, params json.RawMessage) (any, int, string) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-03-26"
		}
		return map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{
				"name":    "1yes-engine-mcp",
				"version": engineVersion(),
			},
			"instructions": m.instructions(repoHint),
		}, 0, ""
	case "ping":
		return map[string]any{}, 0, ""
	case "tools/list":
		return map[string]any{"tools": m.toolsList()}, 0, ""
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, -32602, "параметры не разобраны: " + err.Error()
		}
		t0 := time.Now()
		text, isErr := m.callTool(repoHint, p.Name, p.Arguments)
		log.Printf("local-mcp %s %.1f с ошибка=%v", p.Name, time.Since(t0).Seconds(), isErr)
		return map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}},
			"isError": isErr,
		}, 0, ""
	}
	return nil, -32601, "нет метода " + method
}

type localMCPToolArgs struct {
	mcpArgs
	RepositoryID string   `json:"repository_id"`
	Main         string   `json:"main"`
	ExpectedSHA  string   `json:"expected_sha"`
	Wait         bool     `json:"wait"`
	Field        []string `json:"field"`
	Out          string   `json:"out"`
}

func (m *localMCPServer) resolveRepo(repoHint, argRepo string) (*localMCPRepo, string) {
	argRepo = strings.TrimSpace(argRepo)
	if repoHint != "" && argRepo != "" && repoHint != argRepo {
		return nil, fmt.Sprintf("ошибка входа: repository_id «%s» не совпадает с адресом «%s»", argRepo, repoHint)
	}
	name := repoHint
	if name == "" {
		name = argRepo
	}
	if name == "" {
		if len(m.repoOrder) == 1 {
			name = m.repoOrder[0]
		} else {
			return nil, fmt.Sprintf("ошибка входа: подключено несколько репо (%s) – укажите repository_id", strings.Join(m.repoOrder, ", "))
		}
	}
	r := m.repos[name]
	if r == nil {
		return nil, fmt.Sprintf("репозиторий «%s» не подключён", name)
	}
	return r, ""
}

func checkExpectedSHA(expected, actual string) string {
	expected = strings.ToLower(strings.TrimSpace(expected))
	if expected == "" {
		return ""
	}
	if len(expected) < 7 || !isHex(expected) {
		return "ошибка входа: expected_sha должен быть hex-коммитом от 7 символов"
	}
	actual = strings.ToLower(strings.TrimSpace(actual))
	if !strings.HasPrefix(actual, expected) {
		return fmt.Sprintf("коммит не совпадает: ожидался %s, фактический %s", expected, actual)
	}
	return ""
}

func (m *localMCPServer) callTool(repoHint, name string, raw json.RawMessage) (text string, isErr bool) {
	defer func() {
		if e := recover(); e != nil {
			text, isErr = fmt.Sprintf("исполнитель упал: %v", e), true
		}
	}()
	var a localMCPToolArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return "ошибка входа: аргументы не разобраны: " + err.Error(), true
		}
	}
	for i, x := range a.Assume {
		if t, msg := diffTarget(x.Module, nil, "src/cf", "src/cfe"); msg == "" {
			a.Assume[i].Module = t
		}
	}
	switch name {
	case "repo_info":
		return m.toolRepoInfo(repoHint, &a)
	case "check_branch":
		return m.toolCheck(repoHint, &a)
	case "run_scenario":
		return m.toolScenario(repoHint, &a)
	case "build_report":
		return m.toolBuildReport(repoHint, &a)
	case "get_report":
		return m.toolGetReport(repoHint, &a)
	case "render_form":
		return m.toolForm(repoHint, &a)
	case "explain_field":
		return m.toolExplain(repoHint, &a)
	}
	return "неподдерживаемая возможность: нет инструмента " + name, true
}

func (m *localMCPServer) toolRepoInfo(repoHint string, a *localMCPToolArgs) (string, bool) {
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	mainBranch := a.Main
	if mainBranch == "" {
		mainBranch = r.main
	}
	l, err := localOpen(m.state, localOpts{cmd: "scenario", repo: r.path, main: mainBranch, src: r.src})
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	headBranch, _ := localGit(r.path, "", nil, "symbolic-ref", "--short", "-q", "HEAD")
	headSHA, _ := localGit(r.path, "", nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	st, _ := localGit(r.path, "", nil, "status", "--porcelain", "-uno")
	info := map[string]any{
		"repository_id": r.alias,
		"main":          l.mainName,
		"main_sha":      l.mainRev,
		"head":          headBranch,
		"head_sha":      headSHA,
		"dirty":         st != "",
		"version":       engineVersion(),
		"capabilities":  localMCPCapabilities,
		"repos":         m.repoOrder,
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	return string(b), false
}

func (m *localMCPServer) buildBody(r *localMCPRepo, l *localRepo, a *localMCPToolArgs, withScenario bool) (map[string]any, string) {
	body := map[string]any{
		"repository_id": l.id,
		"git_url":       l.url,
		"token":         localToken,
	}
	if l.branch != "" {
		body["branch"] = l.branch
	}
	if a.Object != "" {
		body["object"] = a.Object
	}
	if withScenario {
		if a.Form != nil {
			body["form"] = *a.Form
		}
		if a.Existing {
			body["existing"] = true
		}
		if a.Write {
			body["write"] = true
		}
		if a.Post {
			body["post"] = true
		}
		if len(a.Data) > 0 && string(a.Data) != "null" {
			body["data"] = a.Data
		}
		if len(a.Change) > 0 {
			body["change"] = a.Change
		}
		if len(a.Press) > 0 {
			body["press"] = a.Press
		}
		if a.SessionDate != nil {
			body["session_date"] = *a.SessionDate
		}
		if len(a.FO) > 0 && string(a.FO) != "null" {
			body["fo"] = a.FO
		}
		if len(a.Assume) > 0 {
			body["assume"] = a.Assume
		}
		if r.profile != "" {
			p, err := localProfile(r.profile)
			if err != nil {
				return nil, err.Error()
			}
			body["profile"] = p
		}
	}
	return body, ""
}

func (m *localMCPServer) openFor(r *localMCPRepo, cmd string, a *localMCPToolArgs) (*localRepo, string) {
	mainBranch := a.Main
	if mainBranch == "" {
		mainBranch = r.main
	}
	l, err := localOpen(m.state, localOpts{
		cmd:    cmd,
		repo:   r.path,
		branch: strings.TrimSpace(a.Branch),
		main:   mainBranch,
		src:    r.src,
	})
	if err != nil {
		return nil, "ошибка входа: " + err.Error()
	}
	actualSHA := l.mainRev
	if l.branchRev != "" {
		actualSHA = l.branchRev
	}
	if msg := checkExpectedSHA(a.ExpectedSHA, actualSHA); msg != "" {
		return nil, msg
	}
	return l, ""
}

func (m *localMCPServer) toolCheck(repoHint string, a *localMCPToolArgs) (string, bool) {
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, errMsg := m.openFor(r, "check", a)
	if errMsg != "" {
		return errMsg, true
	}
	body, errMsg := m.buildBody(r, l, a, false)
	if errMsg != "" {
		return errMsg, true
	}
	out, err := localCall(m.srv, "POST", "/cfg/check", body)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	n := int(out["errors"].(float64))
	text := l.fix.Replace(fmt.Sprint(out["text"]))
	status := "ok"
	if n > 0 {
		status = "configuration_errors"
	}
	header := fmt.Sprintf("repository_id: %s\nbranch: %s\nsha: %s\nmain_sha: %s\nstatus: %s\nerrors: %d\n\n",
		r.alias, l.branch, l.branchRev, l.mainRev, status, n)
	return header + text, false
}

func (m *localMCPServer) toolScenario(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Object) == "" {
		return "ошибка входа: нужен object – объект сценария («Документ.Имя»)", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, errMsg := m.openFor(r, "scenario", a)
	if errMsg != "" {
		return errMsg, true
	}
	body, errMsg := m.buildBody(r, l, a, true)
	if errMsg != "" {
		return errMsg, true
	}
	out, err := localCall(m.srv, "POST", "/cfg/scenario", body)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	text := l.fix.Replace(fmt.Sprint(out["text"]))
	header := fmt.Sprintf("repository_id: %s\nmain: %s\nsha: %s\n\n", r.alias, l.mainName, l.mainRev)
	return header + text, false
}

func (m *localMCPServer) toolBuildReport(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Object) == "" {
		return "ошибка входа: нужен object – объект сценария («Документ.Имя»)", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	l, errMsg := m.openFor(r, "report", a)
	if errMsg != "" {
		r.mu.Unlock()
		return errMsg, true
	}
	body, errMsg := m.buildBody(r, l, a, true)
	if errMsg != "" {
		r.mu.Unlock()
		return errMsg, true
	}
	out, err := localCall(m.srv, "POST", "/cfg/report", body)
	r.mu.Unlock()
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	id := fmt.Sprint(out["id"])
	m.jobsMu.Lock()
	m.jobs[id] = localMCPJobMeta{alias: r.alias, repoID: l.id, sha: l.branchRev, fix: l.fix}
	m.jobsMu.Unlock()

	if !a.Wait {
		res := map[string]any{
			"id":            id,
			"state":         "queued",
			"repository_id": r.alias,
			"branch":        l.branch,
			"sha":           l.branchRev,
			"label":         l.fix.Replace(fmt.Sprint(out["label"])),
			"files":         out["files"],
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), false
	}

	for {
		j, _ := m.srv.mcp.get(id)
		switch {
		case j == nil:
			return "отчёт пропал", true
		case j.State == "failed":
			return cfgJobError(j.Error), true
		case j.State == "done":
			return m.toolGetReport(repoHint, &localMCPToolArgs{
				RepositoryID: r.alias,
				mcpArgs:      mcpArgs{ID: id, Part: 1},
			})
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func (m *localMCPServer) toolGetReport(repoHint string, a *localMCPToolArgs) (string, bool) {
	id := strings.TrimSpace(a.ID)
	if id == "" {
		return "ошибка входа: нужен id отчёта", true
	}
	m.jobsMu.Lock()
	meta, ok := m.jobs[id]
	m.jobsMu.Unlock()
	if !ok {
		return fmt.Sprintf("нет отчёта %q", id), true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	if r.alias != meta.alias {
		return fmt.Sprintf("отчёт %q принадлежит другому репо", id), true
	}
	part := max(a.Part, 1)
	q := fmt.Sprintf("/cfg/report?repository_id=%s&id=%s&part=%d",
		url.QueryEscape(meta.repoID), url.QueryEscape(id), part)
	out, err := localCall(m.srv, "GET", q, nil)
	if err != nil {
		return err.Error(), true
	}
	state := fmt.Sprint(out["state"])
	switch state {
	case "queued", "running":
		b, _ := json.MarshalIndent(map[string]any{
			"id":            id,
			"state":         state,
			"repository_id": meta.alias,
			"sha":           meta.sha,
		}, "", "  ")
		return string(b), false
	case "failed":
		return fmt.Sprint(out["error"]), true
	}
	text := meta.fix.Replace(fmt.Sprint(out["text"]))
	total := int(out["parts"].(float64))
	header := fmt.Sprintf("repository_id: %s\nsha: %s\npart: %d/%d\n\n", meta.alias, meta.sha, part, total)
	return header + text, false
}

func (m *localMCPServer) toolForm(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Object) == "" {
		return "ошибка входа: нужен object – объект формы («Документ.Имя[.Форма]»)", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, errMsg := m.openFor(r, "form", a)
	if errMsg != "" {
		return errMsg, true
	}
	body, errMsg := m.buildBody(r, l, a, true)
	if errMsg != "" {
		return errMsg, true
	}
	out, err := localCall(m.srv, "POST", "/cfg/form", body)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	text, err := localFormFiles(localOpts{object: a.Object, branch: l.branch, out: a.Out}, m.state, out)
	if err != nil {
		return err.Error(), true
	}
	sha := l.mainRev
	if l.branchRev != "" {
		sha = l.branchRev
	}
	header := fmt.Sprintf("repository_id: %s\nsha: %s\n\n", r.alias, sha)
	return header + l.fix.Replace(text), false
}

func (m *localMCPServer) toolExplain(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Object) == "" {
		return "ошибка входа: нужен object – объект формы («Документ.Имя[.Форма]»)", true
	}
	var fields []string
	for _, f := range a.Field {
		if f = strings.TrimSpace(f); f != "" {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		return "ошибка входа: нужен непустой список field", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, errMsg := m.openFor(r, "explain", a)
	if errMsg != "" {
		return errMsg, true
	}
	body, errMsg := m.buildBody(r, l, a, true)
	if errMsg != "" {
		return errMsg, true
	}
	body["field"] = slices.Clone(fields)
	out, err := localCall(m.srv, "POST", "/cfg/explain", body)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	sha := l.mainRev
	if l.branchRev != "" {
		sha = l.branchRev
	}
	header := fmt.Sprintf("repository_id: %s\nsha: %s\n\n", r.alias, sha)
	return header + l.fix.Replace(fmt.Sprint(out["text"])), false
}
