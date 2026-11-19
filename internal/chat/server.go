// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package chat

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

const (
	maxQuestion = 4000 // знаков вопроса
	maxHistory  = 20   // реплик прошлого разговора
	askTimeout  = 10 * time.Minute
)

// Server – HTTP чата: POST /chat – ответ потоком событий (text/event-stream), GET /health.
type Server struct {
	Agent    *Agent
	Procs    int           // горутин карты переворотов
	Parallel chan struct{} // вопросов за раз: прогоны держат память и ядра
	Daily    int           // вопросов в сутки на сервис (защита от расхода на модель), 0 – без предела
	MCP      *MCP          // инструменты templatize по всей конфигурации; nil – нет
	MCPAuth  *MCPAuth      // HTTP-MCP общего чата (/mcp) для внешнего агента; nil – ручки нет
	// ClientMCP – адрес MCP исполнителя для конфигурации клиента, его называет отказ /mcp токену без всех графов
	// (ENGINE_CHAT_CLIENT_MCP_URL); "" – отказ без адреса
	ClientMCP string
	Code     string        // инструменты кода общего чата (Env.Code): grep – grep, glob, read templatize; чату страницы – с Page
	// General – агент общего чата (вопрос без объекта страницы, продуктовый чат): глубокий режим, своё рассуждение и
	// своя очередь GeneralParallel – долгие вопросы не держат слоты чата страницы; nil – Agent и Parallel
	General         *Agent
	GeneralParallel chan struct{}
	// Page – агент чата страницы на архитектуре общего чата: глубокий режим, инструменты кода Code, объект страницы –
	// отправная точка; nil – Agent (быстрый режим со своими инструментами)
	Page *Agent
	// ExtToken – токен ручки /ext/chat (Authorization: Bearer): вход снаружи через ingress теста, прод-чат; "" – ручки
	// нет. /chat открыт только подсети кластера теста
	ExtToken string
	// Offload – run_scenario в другом месте, когда машина занята (Env.Offload); nil – всегда здесь
	Offload func(rp *source.Repo, object, args string) (string, bool)

	repoMu sync.Mutex
	repos  map[string]repoEntry // Repo на repository_id для /mcp: кеш модулей между вызовами агента

	mu    sync.Mutex
	day   string
	count int
}

// Request – вопрос со страницы объекта.
type Request struct {
	RepositoryID    string `json:"repository_id"`
	RepositoryLabel string `json:"repository_label"`
	Object          string `json:"object"`
	Question        string `json:"question"`
	History         []Turn `json:"history"`
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /chat", s.chat)
	if s.ExtToken != "" {
		mux.HandleFunc("POST /ext/chat", func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.ExtToken)) != 1 {
				http.Error(w, "нужен токен", http.StatusUnauthorized)
				return
			}
			s.chat(w, r)
		})
	}
	if s.MCPAuth != nil { // через ingress MCP-хоста: /engine-chat/mcp → /mcp/mcp
		mux.HandleFunc("POST /mcp", s.mcp)
		mux.HandleFunc("POST /mcp/mcp", s.mcp)
	}
	return mux
}

// take – ещё один вопрос в суточный предел.
func (s *Server) take() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := time.Now().Format("2006-01-02"); d != s.day {
		s.day, s.count = d, 0
	}
	if s.Daily > 0 && s.count >= s.Daily {
		return false
	}
	s.count++
	return true
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var q Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q); err != nil {
		http.Error(w, "запрос не разобран", http.StatusBadRequest)
		return
	}
	q.Question = strings.TrimSpace(q.Question)
	if q.Question == "" || py.Len(q.Question) > maxQuestion {
		http.Error(w, fmt.Sprintf("вопрос пустой или длиннее %d знаков", maxQuestion), http.StatusBadRequest)
		return
	}
	if q.Object != "" { // без объекта страницы – общий чат
		if _, _, _, err := source.ParseObject(q.Object); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if len(q.History) > maxHistory {
		q.History = q.History[len(q.History)-maxHistory:]
	}
	if !s.take() {
		http.Error(w, "на сегодня вопросы закончились", http.StatusTooManyRequests)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "нет потока", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	var wmu sync.Mutex
	send := func(kind string, v any) {
		b, _ := json.Marshal(v)
		wmu.Lock()
		defer wmu.Unlock()
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		fl.Flush()
	}
	live, stop := context.WithCancel(r.Context()) // соединение: очередь и ответ
	defer stop()
	go func() { // пустые строки, пока модель думает: прокси не рвут молчащее соединение
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-live.Done():
				return
			case <-t.C:
				wmu.Lock()
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
				wmu.Unlock()
			}
		}
	}()
	slots := s.Parallel
	if q.Object == "" && s.GeneralParallel != nil {
		slots = s.GeneralParallel
	}
	select {
	case slots <- struct{}{}:
	default:
		send("step", Event{Kind: "step", Text: "Скоро начну разбирать вопрос"})
		select {
		case slots <- struct{}{}:
		case <-live.Done():
			return
		}
	}
	defer func() { <-slots }()
	// предел ответа – с получения слота: ожидание в очереди его не съедает (раньше вопросы из очереди умирали через
	// askTimeout после отправки, не начав работу)
	ctx, cancel := context.WithTimeout(live, askTimeout)
	defer cancel()

	t0 := time.Now()
	st, err := s.Ask(ctx, q, func(e Event) { send(e.Kind, e) })
	took := time.Since(t0).Seconds()
	errText := ""
	if err != nil {
		errText = err.Error()
		send("error", Event{Kind: "error", Text: "Не получилось ответить: " + errText})
	}
	if st == nil {
		st = &Stats{}
	}
	send("done", map[string]any{"took": took, "calls": len(st.Calls)})
	log.Printf("chat %s %s вопрос=%d знаков вызовы=%s токены=%d+%d из_кеша=%d $%.3f %.0f с ошибка=%q",
		q.RepositoryID, q.Object, py.Len(q.Question), strings.Join(st.Calls, ","), st.Usage.Prompt,
		st.Usage.Completion, st.Usage.Details.Cached, st.Usage.Cost, took, errText)
}

// Ask – вопрос без HTTP: конфигурация по repository_id, ответ модели с инструментами исполнителя.
func (s *Server) Ask(ctx context.Context, q Request, emit func(Event)) (*Stats, error) {
	if q.RepositoryLabel == "" {
		q.RepositoryLabel = q.RepositoryID
	}
	repo, err := source.New(q.RepositoryID, false)
	if err != nil {
		return nil, fmt.Errorf("конфигурация %s: %s", q.RepositoryID, errText(err))
	}
	ag, env := s.agentFor(q, repo)
	return ag.Ask(ctx, env, q.RepositoryLabel, q.History, q.Question, emit)
}

// agentFor – агент и окружение вопроса: без объекта страницы – общий чат (General, инструменты кода Code); чат
// страницы – Page с теми же инструментами кода, нет Page – Agent.
func (s *Server) agentFor(q Request, repo *source.Repo) (*Agent, *Env) {
	env := &Env{Repo: repo, Object: q.Object, Procs: s.Procs, MCP: s.MCP, Offload: s.Offload}
	if q.Object != "" {
		if s.Page == nil {
			return s.Agent, env
		}
		env.Code = s.Code
		return s.Page, env
	}
	env.Code = s.Code
	if s.General != nil {
		return s.General, env
	}
	return s.Agent, env
}

type repoEntry struct {
	repo *source.Repo
	at   time.Time
}

// repoFor – Repo конфигурации для /mcp, один на 10 минут: коммит графа перечитывается, кеш модулей живёт между
// вызовами одного агента.
func (s *Server) repoFor(id string) (*source.Repo, error) {
	s.repoMu.Lock()
	defer s.repoMu.Unlock()
	if e, ok := s.repos[id]; ok && time.Since(e.at) < 10*time.Minute {
		return e.repo, nil
	}
	r, err := source.New(id, false)
	if err != nil {
		return nil, err
	}
	if s.repos == nil {
		s.repos = map[string]repoEntry{}
	}
	s.repos[id] = repoEntry{r, time.Now()}
	return r, nil
}

// mcp – HTTP-MCP общего чата без сессий: один запрос JSON-RPC в теле – один ответ JSON. Токен – MCP-токен
// graph-builder на все графы (Authorization: Bearer), конфигурация – ?repository_id=.
func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	repo := r.URL.Query().Get("repository_id")
	if !ok || token == "" {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return
	}
	if repo == "" {
		http.Error(w, "repository_id обязателен", http.StatusBadRequest)
		return
	}
	allowed, err := s.MCPAuth.Allowed(token)
	if err != nil {
		http.Error(w, "проверка токена недоступна", http.StatusServiceUnavailable)
		return
	}
	if !allowed {
		msg := "invalid token or no access: MCP общего чата – только токенам на все графы"
		if s.ClientMCP != "" {
			msg += "; исполнитель для конфигурации клиента – " + s.ClientMCP
		}
		http.Error(w, msg, http.StatusUnauthorized)
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.Method == "" {
		http.Error(w, "ожидается запрос JSON-RPC", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 { // уведомление
		w.WriteHeader(http.StatusAccepted)
		return
	}
	rp, err := s.repoFor(repo)
	if err != nil {
		http.Error(w, "конфигурация "+repo+": "+errText(err), http.StatusBadGateway)
		return
	}
	env := &Env{Repo: rp, Procs: s.Procs, RulesWait: 10 * time.Second, Offload: s.Offload}
	res, code, msg := mcpCall(env, env.Tools(), req.Method, req.Params)
	out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if code != 0 {
		out["error"] = map[string]any{"code": code, "message": msg}
	} else {
		out["result"] = res
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
	if req.Method == "tools/call" {
		log.Printf("chat mcp %s %.200s", repo, req.Params)
	}
}
