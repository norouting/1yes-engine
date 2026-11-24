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
	"bytes"
	"context"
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

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/par"
	"github.com/1yes-pro/engine/internal/viz"
)

const localMCPUsage = `engine mcp [--repo [ИМЯ=]ПУТЬ ...] [--repos-file ФАЙЛ] [--main ВЕТКА] [--src КАТАЛОГ] [--profile ФАЙЛ]
           [--state КАТАЛОГ] [--addr ХОСТ:ПОРТ (--token ТОКЕН | --token-file ФАЙЛ | --no-auth)]
    укажите --repo или --repos-file (JSON со списком репозиториев; перечитывается без перезапуска);
    автономный MCP-коннектор исполнителя по локальным git-репо конфигураций:
    без --addr – транспорт stdio (локально рядом с агентом);
    с --addr   – HTTP POST /mcp и GET /healthz (для своего сервера и доступа снаружи; вне localhost обязателен токен)`

var localMCPCapabilities = []string{
	"repo_info",
	"object_facts",
	"check_branch",
	"check_code",
	"check_steps",
	"run_scenario",
	"build_report",
	"get_report",
	"render_form",
	"explain_field",
	"flow_find",
	"flow_object",
	"flow_expand",
}

type localMCPRepo struct {
	alias   string
	path    string
	main    string
	src     string
	profile string
	mu      *sync.Mutex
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
	state string
	srv   *checkServer
	auth  localMCPAuth

	repoMu    sync.Mutex
	static    []localMCPRepoSpec
	reposFile string
	repoData  []byte
	repos     map[string]*localMCPRepo
	repoOrder []string
	repoLocks map[string]*sync.Mutex

	jobsMu sync.Mutex
	jobs   map[string]localMCPJobMeta
}

type localMCPOpts struct {
	repos            []string
	reposFile        string
	readyFile        string
	stopOnStdinClose bool
	main             string
	src              string
	profile          string
	state            string
	addr             string
	token            string
	tokenFile        string
	noAuth           bool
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
	fs.StringVar(&o.reposFile, "repos-file", "", "")
	fs.StringVar(&o.readyFile, "ready-file", "", "")
	fs.BoolVar(&o.stopOnStdinClose, "stop-on-stdin-close", false, "")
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
	if len(o.repos) == 0 && o.reposFile == "" {
		return o, localMCPUsage
	}
	if o.addr == "" && (o.readyFile != "" || o.stopOnStdinClose) {
		return o, "--ready-file и --stop-on-stdin-close требуют --addr"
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
		auth: localMCPAuth{
			token:     o.token,
			tokenFile: o.tokenFile,
			noAuth:    o.noAuth,
		},
		reposFile: o.reposFile,
		repoLocks: map[string]*sync.Mutex{},
		jobs:      map[string]localMCPJobMeta{},
	}
	for _, spec := range o.repos {
		alias, rawPath, hasAlias := strings.Cut(spec, "=")
		if !hasAlias {
			rawPath = spec
			alias = ""
		}
		m.static = append(m.static, localMCPRepoSpec{
			ID: alias, Path: rawPath, Main: o.main, Src: o.src, Profile: o.profile,
		})
	}
	if err := m.reloadRepos(); err != nil {
		return nil, err
	}
	return m, nil
}

type localMCPRepoSpec struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Main    string `json:"main"`
	Src     string `json:"src"`
	Profile string `json:"profile"`
}

func (m *localMCPServer) reloadRepos() error {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()

	const maxRepoFile = 4 << 20
	var data []byte
	var extra []localMCPRepoSpec
	if m.reposFile != "" {
		file, err := os.Open(m.reposFile)
		if err != nil {
			return fmt.Errorf("список репозиториев MCP недоступен: %w", err)
		}
		defer file.Close()
		data, err = io.ReadAll(io.LimitReader(file, maxRepoFile+1))
		if err != nil {
			return fmt.Errorf("список репозиториев MCP недоступен: %w", err)
		}
		if len(data) > maxRepoFile {
			return errors.New("список репозиториев MCP превышает 4 МиБ")
		}
		if m.repos != nil && bytes.Equal(data, m.repoData) {
			return nil
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&extra); err != nil || extra == nil || dec.Decode(new(any)) != io.EOF {
			return errors.New("список репозиториев MCP должен быть массивом JSON с полями id, path, main, src, profile")
		}
	} else if m.repos != nil {
		return nil
	}

	repos := make(map[string]*localMCPRepo, len(m.static)+len(extra))
	order := make([]string, 0, len(m.static)+len(extra))
	for _, spec := range slices.Concat(m.static, extra) {
		rawPath := strings.TrimSpace(spec.Path)
		if rawPath == "" {
			return fmt.Errorf("пустой путь репо %q", spec.ID)
		}
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			return err
		}
		alias := strings.TrimSpace(spec.ID)
		if alias == "" {
			alias = filepath.Base(absPath)
		}
		if alias == "" || strings.ContainsAny(alias, "/\\ \t\r\n") {
			return fmt.Errorf("недопустимое имя репо %q", alias)
		}
		if _, dup := repos[alias]; dup {
			return fmt.Errorf("дубликат имени репо %q – задайте уникальное имя репо", alias)
		}
		lock := m.repoLocks[absPath]
		if lock == nil {
			lock = &sync.Mutex{}
			m.repoLocks[absPath] = lock
		}
		repos[alias] = &localMCPRepo{
			alias: alias, path: absPath, main: spec.Main, src: spec.Src, profile: spec.Profile, mu: lock,
		}
		order = append(order, alias)
	}
	m.repos, m.repoOrder, m.repoData = repos, order, data
	return nil
}

func (m *localMCPServer) repositoryIDs() []string {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	return m.repoOrder
}

func (m *localMCPServer) hasRepo(id string) bool {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	return m.repos[id] != nil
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
	listener, err := net.Listen("tcp", o.addr)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	defer listener.Close()
	log.Printf("engine mcp: http://%s/mcp, репозитории %v", listener.Addr(), m.repositoryIDs())
	if o.readyFile != "" {
		if err := os.WriteFile(o.readyFile, []byte(listener.Addr().String()+"\n"), 0o600); err != nil {
			return flowsFail(1, err.Error())
		}
	}
	hs := &http.Server{
		Addr:              o.addr,
		Handler:           m.httpHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if o.stopOnStdinClose {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			_ = listener.Close()
		}()
	}
	if err := hs.Serve(listener); err != nil && !errors.Is(err, net.ErrClosed) {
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

func localMCPText(text string) []any {
	return []any{map[string]any{"type": "text", "text": text}}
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
				res, code, msg := m.dispatch(context.Background(), "", false, req.Method, req.Params)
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
			"repos":        m.repositoryIDs(),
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
	if err := m.reloadRepos(); err != nil {
		log.Printf("local-mcp: %v", err)
		http.Error(w, "список репозиториев MCP недоступен", http.StatusServiceUnavailable)
		return
	}
	repoHint := strings.TrimSpace(r.URL.Query().Get("repository_id"))
	if repoHint != "" {
		if !m.hasRepo(repoHint) {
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
	res, code, msg := m.dispatch(r.Context(), repoHint, true, req.Method, req.Params)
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
	target := strings.Join(m.repositoryIDs(), ", ")
	if repoHint != "" {
		target = repoHint
	}
	return "Автономный исполнитель 1С по локальному git-репо (" + target + "): работает без сервисов облака и без базы данных. " +
		"Поддерживает: repo_info (актуальный Git SHA, ветка и возможности), object_facts (карточка объекта из сохранённых файлов рабочей папки), " +
		"check_branch (проверка компиляции, XML, обработчиков и запросов ветки), " +
		"check_code (проверка куска BSL-кода против метаданных), check_steps (проверка .feature Vanessa против форм), " +
		"run_scenario (исполнение сценария объекта), build_report и get_report (сравнение до/после по ветке), " +
		"render_form (дерево, PNG и холст формы), explain_field (источник значения поля формы), " +
		"flow_find / flow_object / flow_expand (поиск и схемы объекта Flow). " +
		"Для фиксации ревизии передавайте expected_sha – при расхождении с фактическим коммитом вызов будет отклонён. " +
		"В object_facts expected_sha проверяет HEAD, а snapshot в ответе обозначает содержимое сохранённой выгрузки с правками."
}

func (m *localMCPServer) toolsList() []any {
	commonProps := map[string]any{
		"repository_id": map[string]any{"type": "string",
			"description": "Имя подключённого репо (необязательно, если подключён один репо)"},
		"main": map[string]any{"type": "string",
			"description": "Основная ветка (по умолчанию как при запуске или main/master)"},
		"branch": map[string]any{"type": "string",
			"description": "Ветка или Git-ссылка конфигурации (по умолчанию основная ветка)"},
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
		"object":         mcpScenarioProps["object"],
		"form":           mcpScenarioProps["form"],
		"existing":       mcpScenarioProps["existing"],
		"data":           mcpScenarioProps["data"],
		"fo":             mcpScenarioProps["fo"],
		"branch":         map[string]any{"type": "string", "description": "Ветка с правкой (необязательно; без неё – на main)"},
		"out":            map[string]any{"type": "string", "description": "Каталог для записи PNG и JSON холста на диск (только stdio)"},
		"include_image":  map[string]any{"type": "boolean", "description": "Вернуть картинку PNG прямо в ответе MCP (по умолчанию true для HTTP и false для stdio)"},
		"include_canvas": map[string]any{"type": "boolean", "description": "Вернуть JSON холста редактора «Формы» прямо в ответе MCP"},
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
				"type":       "object",
				"properties": commonProps,
			},
		},
		map[string]any{
			"name":        "object_facts",
			"description": "Собирает карточку объекта 1С по сохранённым файлам текущей рабочей папки, включая правки до коммита. Повтор использует карточку той же версии. Возвращает факты со ссылками на строки кода и ограничения разбора.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"object"},
				"properties": map[string]any{
					"object":        map[string]any{"type": "string", "description": "Объект метаданных, например «Документ.Имя»"},
					"repository_id": commonProps["repository_id"],
					"expected_sha":  map[string]any{"type": "string", "description": "Ожидаемый коммит HEAD, полный или префикс от 7 символов"},
					"refresh":       map[string]any{"type": "boolean", "description": "Пересобрать карточку даже для той же версии файлов"},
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
			"name":        "check_code",
			"description": "Проверяет отдельный фрагмент кода 1С (BSL, например шаг Vanessa или Выполнить()) против метаданных конфигурации: компиляция, запросы, поля, таблицы, перечисления и менеджеры.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"code"},
				"properties": withCommon(map[string]any{
					"code":   map[string]any{"type": "string", "description": "Текст BSL-кода (тело процедуры)"},
					"client": map[string]any{"type": "boolean", "description": "Проверять как клиентский код (тонкий клиент / Vanessa), по умолчанию false (сервер)"},
					"branch": map[string]any{"type": "string", "description": "Ветка с правкой (необязательно; без неё – на main)"},
				}),
			},
		},
		map[string]any{
			"name":        "check_steps",
			"description": "Проверяет шаги автотеста Vanessa Automation (.feature) против форм конфигурации: скрытые элементы Form.xml и динамическая видимость в модулях форм.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"feature"},
				"properties": withCommon(map[string]any{
					"feature": map[string]any{"type": "string", "description": "Текст сценария .feature"},
					"branch":  map[string]any{"type": "string", "description": "Ветка с правкой (необязательно; без неё – на main)"},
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
			"description": "Собирает форму объекта как её увидит пользователь: дерево, скрытые элементы, картинка PNG (в ответе MCP и/или на диске) и JSON холста редактора «Формы».",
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
		map[string]any{
			"name":        "flow_find",
			"description": "Поиск объектов конфигурации для схемы Flow по имени, синониму или словам.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": withCommon(map[string]any{
					"query": map[string]any{"type": "string", "description": "Поисковая строка (слова имени или синонима)"},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Максимум результатов (по умолчанию 20)"},
				}),
			},
		},
		map[string]any{
			"name":        "flow_object",
			"description": "Строит схему объекта Flow: реквизиты, связи, движения, ввод на основании, подписки и логика. Возвращает сводку и при include_json=true полный JSON схемы.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"object"},
				"properties": withCommon(map[string]any{
					"object":       map[string]any{"type": "string", "description": "Ссылка объекта («Документ.Имя», «Справочник.Имя», «Отчет.Имя» и т.д.)"},
					"include_json": map[string]any{"type": "boolean", "description": "Вернуть полный JSON схемы для отрисовки Flow (по умолчанию false – компактная сводка)"},
				}),
			},
		},
		map[string]any{
			"name":        "flow_expand",
			"description": "Раскрывает свёрнутую группу узлов схемы Flow объекта (based_on, journals или reports).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"object", "node"},
				"properties": withCommon(map[string]any{
					"object": map[string]any{"type": "string", "description": "Ссылка объекта («Документ.Имя» и т.д.)"},
					"node":   map[string]any{"type": "string", "description": "Ключ группы: based_on | journals | reports"},
				}),
			},
		},
	}
}

func (m *localMCPServer) dispatch(ctx context.Context, repoHint string, isHTTP bool, method string, params json.RawMessage) (any, int, string) {
	if !isHTTP {
		if err := m.reloadRepos(); err != nil {
			return nil, -32603, "список репозиториев MCP недоступен: " + err.Error()
		}
	}
	switch method {
	case "1yes/repositories/list":
		ids := m.repositoryIDs()
		if repoHint != "" {
			ids = []string{repoHint}
		}
		return map[string]any{"repositories": ids}, 0, ""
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
		content, isErr := m.callTool(ctx, repoHint, isHTTP, p.Name, p.Arguments)
		log.Printf("local-mcp %s %.1f с ошибка=%v", p.Name, time.Since(t0).Seconds(), isErr)
		return map[string]any{
			"content": content,
			"isError": isErr,
		}, 0, ""
	}
	return nil, -32601, "нет метода " + method
}

type localMCPToolArgs struct {
	mcpArgs
	RepositoryID  string   `json:"repository_id"`
	Main          string   `json:"main"`
	ExpectedSHA   string   `json:"expected_sha"`
	Wait          bool     `json:"wait"`
	Field         []string `json:"field"`
	Out           string   `json:"out"`
	IncludeImage  *bool    `json:"include_image"`
	IncludeCanvas bool     `json:"include_canvas"`
	Code          string   `json:"code"`
	Client        bool     `json:"client"`
	Feature       string   `json:"feature"`
	Query         string   `json:"query"`
	Limit         int      `json:"limit"`
	Node          string   `json:"node"`
	IncludeJSON   bool     `json:"include_json"`
	Refresh       bool     `json:"refresh"`
}

func (m *localMCPServer) resolveRepo(repoHint, argRepo string) (*localMCPRepo, string) {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	argRepo = strings.TrimSpace(argRepo)
	if repoHint != "" && argRepo != "" && repoHint != argRepo {
		return nil, fmt.Sprintf("ошибка входа: repository_id «%s» не совпадает с адресом «%s»", argRepo, repoHint)
	}
	name := repoHint
	if name == "" {
		name = argRepo
	}
	if name == "" {
		if len(m.repoOrder) == 0 {
			return nil, "нет подключённых репозиториев"
		}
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

func (m *localMCPServer) callTool(ctx context.Context, repoHint string, isHTTP bool, name string, raw json.RawMessage) (content []any, isErr bool) {
	defer func() {
		if e := recover(); e != nil {
			content, isErr = localMCPText(fmt.Sprintf("исполнитель упал: %v", e)), true
		}
	}()
	var a localMCPToolArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return localMCPText("ошибка входа: аргументы не разобраны: " + err.Error()), true
		}
	}
	for i, x := range a.Assume {
		if t, msg := diffTarget(x.Module, nil, "src/cf", "src/cfe"); msg == "" {
			a.Assume[i].Module = t
		}
	}
	switch name {
	case "repo_info":
		t, bad := m.toolRepoInfo(repoHint, &a)
		return localMCPText(t), bad
	case "object_facts":
		r, message := m.resolveRepo(repoHint, a.RepositoryID)
		if message != "" {
			return localMCPText(message), true
		}
		if a.Main != "" || a.Branch != "" {
			return localMCPText("для фактов выберите рабочую папку нужной ветки"), true
		}
		result, err := localObjectFacts(ctx, m.state, r.path, r.src, a.Object, a.Refresh, a.ExpectedSHA)
		if err != nil {
			return localMCPText(err.Error()), true
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return localMCPText(err.Error()), true
		}
		return localMCPText(string(encoded)), false
	case "check_branch":
		t, bad := m.toolCheck(repoHint, &a)
		return localMCPText(t), bad
	case "check_code":
		t, bad := m.toolCheckCode(repoHint, &a)
		return localMCPText(t), bad
	case "check_steps":
		t, bad := m.toolCheckSteps(repoHint, &a)
		return localMCPText(t), bad
	case "run_scenario":
		t, bad := m.toolScenario(repoHint, &a)
		return localMCPText(t), bad
	case "build_report":
		t, bad := m.toolBuildReport(repoHint, &a)
		return localMCPText(t), bad
	case "get_report":
		t, bad := m.toolGetReport(repoHint, &a)
		return localMCPText(t), bad
	case "render_form":
		return m.toolForm(repoHint, isHTTP, &a)
	case "explain_field":
		t, bad := m.toolExplain(repoHint, &a)
		return localMCPText(t), bad
	case "flow_find":
		t, bad := m.toolFlowFind(repoHint, &a)
		return localMCPText(t), bad
	case "flow_object":
		t, bad := m.toolFlowObject(repoHint, &a)
		return localMCPText(t), bad
	case "flow_expand":
		t, bad := m.toolFlowExpand(repoHint, &a)
		return localMCPText(t), bad
	}
	return localMCPText("неподдерживаемая возможность: нет инструмента " + name), true
}

func (m *localMCPServer) openSourceRepo(r *localMCPRepo, a *localMCPToolArgs, allowBranch bool) (*localRepo, *source.Repo, string, string) {
	cmd := "scenario"
	if allowBranch && strings.TrimSpace(a.Branch) != "" {
		cmd = "form"
	}
	l, errMsg := m.openFor(r, cmd, a)
	if errMsg != "" {
		return nil, nil, "", errMsg
	}
	q := &cfgRequest{
		RepositoryID: l.id,
		GitURL:       l.url,
		Token:        localToken,
		mcpArgs:      mcpArgs{Branch: l.branch},
	}
	if r.profile != "" {
		p, err := localProfile(r.profile)
		if err != nil {
			return nil, nil, "", "ошибка входа: " + err.Error()
		}
		q.Profile = p
	}
	side, err := m.srv.formSides(q)
	if err != nil {
		return nil, nil, "", "ошибка входа: " + err.Error()
	}
	sha := l.mainRev
	if l.branchRev != "" {
		sha = l.branchRev
	}
	return l, side.repo, sha, ""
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
	selectedRef, selectedSHA := headBranch, headSHA
	if ref := strings.TrimSpace(a.Branch); ref != "" {
		selectedRef = ref
		selectedSHA, _ = localGit(r.path, "", nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
		if selectedSHA == "" {
			return fmt.Sprintf("ошибка входа: в репо нет ветки или коммита «%s»", ref), true
		}
	}
	if msg := checkExpectedSHA(a.ExpectedSHA, selectedSHA); msg != "" {
		return msg, true
	}
	st, _ := localGit(r.path, "", nil, "status", "--porcelain", "-uno")
	info := map[string]any{
		"repository_id": r.alias,
		"main":          l.mainName,
		"main_sha":      l.mainRev,
		"head":          headBranch,
		"head_sha":      headSHA,
		"selected_ref":  selectedRef,
		"selected_sha":  selectedSHA,
		"dirty":         st != "",
		"version":       engineVersion(),
		"capabilities":  localMCPCapabilities,
		"repos":         m.repositoryIDs(),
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

func (m *localMCPServer) toolCheckCode(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Code) == "" {
		return "ошибка входа: нужен непустой code", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, rp, sha, errMsg := m.openSourceRepo(r, a, true)
	if errMsg != "" {
		return errMsg, true
	}
	errs, err := codeErrs(rp, a.Code, a.Client)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	status := "ok"
	body := "Ошибок не найдено."
	if len(errs) > 0 {
		status = "configuration_errors"
		body = l.fix.Replace(strings.Join(errs, "\n"))
	}
	header := fmt.Sprintf("repository_id: %s\nsha: %s\nclient: %v\nstatus: %s\nerrors: %d\n\n",
		r.alias, sha, a.Client, status, len(errs))
	return header + body, false
}

func (m *localMCPServer) toolCheckSteps(repoHint string, a *localMCPToolArgs) (string, bool) {
	if strings.TrimSpace(a.Feature) == "" {
		return "ошибка входа: нужен непустой feature", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, rp, sha, errMsg := m.openSourceRepo(r, a, true)
	if errMsg != "" {
		return errMsg, true
	}
	errs, err := safeStepsErrs(rp, a.Feature)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	status := "ok"
	body := "Ошибок не найдено."
	if len(errs) > 0 {
		status = "configuration_errors"
		body = l.fix.Replace(strings.Join(errs, "\n"))
	}
	header := fmt.Sprintf("repository_id: %s\nsha: %s\nstatus: %s\nerrors: %d\n\n",
		r.alias, sha, status, len(errs))
	return header + body, false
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

func (m *localMCPServer) toolForm(repoHint string, isHTTP bool, a *localMCPToolArgs) ([]any, bool) {
	if strings.TrimSpace(a.Object) == "" {
		return localMCPText("ошибка входа: нужен object – объект формы («Документ.Имя[.Форма]»)"), true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return localMCPText(errMsg), true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, errMsg := m.openFor(r, "form", a)
	if errMsg != "" {
		return localMCPText(errMsg), true
	}
	body, errMsg := m.buildBody(r, l, a, true)
	if errMsg != "" {
		return localMCPText(errMsg), true
	}
	out, err := localCall(m.srv, "POST", "/cfg/form", body)
	if err != nil {
		return localMCPText("ошибка входа: " + err.Error()), true
	}
	sha := l.mainRev
	if l.branchRev != "" {
		sha = l.branchRev
	}
	includeImage := isHTTP
	if a.IncludeImage != nil {
		includeImage = *a.IncludeImage
	}

	text := fmt.Sprint(out["text"])
	if isHTTP && a.Out != "" {
		return localMCPText("ошибка входа: для HTTP используйте include_image или include_canvas"), true
	}
	if !isHTTP && (a.Out != "" || !includeImage) {
		saved, err := localFormFiles(localOpts{object: a.Object, branch: l.branch, out: a.Out}, m.state, out)
		if err != nil {
			return localMCPText(err.Error()), true
		}
		text = saved
	}
	header := fmt.Sprintf("repository_id: %s\nsha: %s\n\n", r.alias, sha)
	items := []any{
		map[string]any{"type": "text", "text": header + l.fix.Replace(text)},
	}
	if includeImage {
		if pngB64, ok := out["png"].(string); ok && pngB64 != "" {
			items = append(items, map[string]any{
				"type":     "image",
				"data":     pngB64,
				"mimeType": "image/png",
			})
		}
	}
	if a.IncludeCanvas {
		if canvasBytes, err := json.Marshal(out["canvas"]); err == nil {
			items = append(items, map[string]any{
				"type": "text",
				"text": "```json\n" + string(canvasBytes) + "\n```",
			})
		}
	}
	return items, false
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

func (m *localMCPServer) toolFlowFind(repoHint string, a *localMCPToolArgs) (string, bool) {
	query := strings.TrimSpace(a.Query)
	if query == "" {
		return "ошибка входа: нужен query для поиска объектов", true
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, rp, sha, errMsg := m.openSourceRepo(r, a, false)
	if errMsg != "" {
		return errMsg, true
	}
	found, err := viz.Find(rp, query, limit)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	var items []map[string]any
	for _, x := range found {
		items = append(items, map[string]any{
			"ref":        canon.PyStr(objGet(x, "ref")),
			"title":      canon.PyStr(objGet(x, "title")),
			"type":       canon.PyStr(objGet(x, "type")),
			"name":       canon.PyStr(objGet(x, "name")),
			"type_title": canon.PyStr(objGet(x, "type_title")),
		})
	}
	if items == nil {
		items = []map[string]any{}
	}
	b, _ := json.MarshalIndent(map[string]any{
		"repository_id": r.alias,
		"sha":           sha,
		"query":         query,
		"items":         items,
	}, "", "  ")
	return string(b), false
}

func (m *localMCPServer) toolFlowObject(repoHint string, a *localMCPToolArgs) (string, bool) {
	obj := strings.TrimSpace(a.Object)
	if obj == "" {
		return "ошибка входа: нужен object («Документ.Имя», «Справочник.Имя» и т.д.)", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, rp, sha, errMsg := m.openSourceRepo(r, a, false)
	if errMsg != "" {
		return errMsg, true
	}
	schema, err := viz.Build(rp, obj)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	if a.IncludeJSON {
		return viz.Dumps(schema), false
	}
	nodes, _ := objGet(schema, "nodes").([]any)
	edges, _ := objGet(schema, "edges").([]any)
	header := fmt.Sprintf("repository_id: %s\nsha: %s\nnodes: %d\nedges: %d\n\n",
		r.alias, sha, len(nodes), len(edges))
	return header + viz.Summary(schema), false
}

func (m *localMCPServer) toolFlowExpand(repoHint string, a *localMCPToolArgs) (string, bool) {
	obj := strings.TrimSpace(a.Object)
	node := strings.TrimSpace(a.Node)
	if obj == "" || node == "" {
		return "ошибка входа: нужны object и node (based_on | journals | reports)", true
	}
	r, errMsg := m.resolveRepo(repoHint, a.RepositoryID)
	if errMsg != "" {
		return errMsg, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, rp, _, errMsg := m.openSourceRepo(r, a, false)
	if errMsg != "" {
		return errMsg, true
	}
	part, err := viz.Expand(rp, obj, node)
	if err != nil {
		return "ошибка входа: " + err.Error(), true
	}
	return viz.Dumps(part), false
}
