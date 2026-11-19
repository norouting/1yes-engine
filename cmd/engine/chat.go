// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// engine chat – чат об объекте конфигурации (internal/chat): сервис для страницы объекта и вопрос из терминала.
//
//	engine chat serve [--addr 127.0.0.1:8792]
//	engine chat ask <repository_id> <Вид.Имя> <вопрос>
//	engine chat tool <repository_id> <Вид.Имя> <инструмент> [<аргументы JSON>]
//	engine chat mcp <repository_id>
//
// tool – инструмент модели без модели: что увидит модель (rules – ещё и прогрев кеша правил перед вопросами);
// инструмент brief – сведения об объекте из системного промпта. mcp – инструменты общего чата MCP-сервером (stdio) для
// внешнего агента, например Claude Code со скиллом.
//
// Модель – OpenRouter: ENGINE_CHAT_MODEL (по умолчанию openai/gpt-6.1-sol), рассуждение ответа ENGINE_CHAT_EFFORT
// (medium) и ходов чтения ENGINE_CHAT_READ_EFFORT (low); ключ, адрес и
// прокси – как у исполнителя (OPENROUTER_API_KEY, ENGINE_OPENROUTER_URL, ENGINE_OPENROUTER_PROXY). Сервис:
// ENGINE_CHAT_PARALLEL – вопросов за раз (2), ENGINE_CHAT_DAILY – вопросов в сутки (300, 0 – без предела). Вопрос без
// объекта (общий чат, продуктовый чат теста) – глубокий режим: рассуждение ENGINE_CHAT_GENERAL_EFFORT и
// ENGINE_CHAT_GENERAL_READ_EFFORT (high), своя очередь ENGINE_CHAT_GENERAL_PARALLEL (3), чтение до 7 минут, до $4;
// ENGINE_CHAT_GENERAL_CODE=grep|bare – его инструменты кода (нужен MCP templatize). ENGINE_CHAT_PAGE_GENERAL=1 – чат
// страницы на той же архитектуре: глубокий режим, инструменты кода ENGINE_CHAT_GENERAL_CODE, рассуждение
// ENGINE_CHAT_PAGE_EFFORT и ENGINE_CHAT_PAGE_READ_EFFORT (medium), чтение до 5 минут. ENGINE_CHAT_EXT_TOKEN – ручка
// /ext/chat с этим токеном (вход снаружи через ingress теста, прод-чат).
// ENGINE_CHAT_MCP_URL и ENGINE_CHAT_MCP_TOKEN – MCP templatize (grep, glob, read и др. по всей конфигурации).
// ENGINE_CHAT_MCP_VALIDATE_URL (+ ENGINE_CHAT_MCP_ENV) – ручка /mcp: инструменты общего чата внешнему агенту по
// MCP-токенам graph-builder на все графы (клиентские – нет); ENGINE_CHAT_CLIENT_MCP_URL – MCP исполнителя для
// конфигурации клиента, его называет отказ клиентскому токену.
// ask с ENGINE_CHAT_DEEP=1 – глубокий режим для замеров: ENGINE_CHAT_TURNS ходов (100), ENGINE_CHAT_CALLS вызовов (400),
// контекст хода до ENGINE_CHAT_PROMPT токенов (300000), не больше ENGINE_CHAT_COST долларов на вопрос (4), без
// предела по времени. Объект «-» – общий чат без объекта страницы (7 инструментов, объекты модель находит сама).
// ask с ENGINE_CHAT_CODE (общий чат, нужен MCP templatize) – замер: grep – код через grep, glob, read templatize вместо
// read_code, find_code и своего read; bare – только grep, glob, read, без инструментов исполнителя.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/1yes-pro/engine/internal/chat"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/par"
)

const chatUsage = "engine chat serve [--addr 127.0.0.1:8792] | engine chat ask <repository_id> <Вид.Имя> <вопрос> | " +
	"engine chat tool <repository_id> <Вид.Имя> <инструмент> [<аргументы JSON>] | engine chat mcp <repository_id>"

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}

func chatAgent() (*chat.Agent, error) {
	return chatAgentEffort(envOr("ENGINE_CHAT_EFFORT", "medium"), envOr("ENGINE_CHAT_READ_EFFORT", "low"))
}

// chatAgentEffort – агент с рассуждением ответа effort и ходов чтения readEffort.
func chatAgentEffort(effort, readEffort string) (*chat.Agent, error) {
	if config.OpenRouterKey == "" {
		return nil, fmt.Errorf("нет OPENROUTER_API_KEY")
	}
	llm, err := chat.NewLLM(config.OpenRouterURL, config.OpenRouterKey, envOr("ENGINE_CHAT_MODEL",
		"openai/gpt-6.1-sol"), effort, readEffort, config.OpenRouterProxy)
	if err != nil {
		return nil, err
	}
	return &chat.Agent{LLM: llm}, nil
}

// chatMCP – MCP templatize для поиска и чтения по всей конфигурации: ENGINE_CHAT_MCP_URL и ENGINE_CHAT_MCP_TOKEN;
// нет – чат только со своими инструментами.
func chatMCP() *chat.MCP {
	url, token := os.Getenv("ENGINE_CHAT_MCP_URL"), os.Getenv("ENGINE_CHAT_MCP_TOKEN")
	if url == "" || token == "" {
		return nil
	}
	return chat.NewMCP(url, token)
}

func chatMain(argv []string) int {
	if len(argv) == 0 {
		return flowsFail(2, chatUsage)
	}
	par.GC()
	procs := flowsProcs()
	if procs <= 0 {
		procs = 2
	}
	if argv[0] == "tool" {
		return chatTool(argv[1:], procs)
	}
	if argv[0] == "mcp" { // инструменты общего чата для внешнего агента (Claude Code со скиллом), stdio
		if len(argv) != 2 {
			return flowsFail(2, chatUsage)
		}
		repo, err := source.New(argv[1], false)
		if err != nil {
			return flowsFail(1, err.Error())
		}
		if err := chat.ServeMCP(&chat.Env{Repo: repo, Procs: procs, RulesWait: 10 * time.Second}, os.Stdin,
			os.Stdout); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	}
	ag, err := chatAgent()
	if err != nil {
		return flowsFail(1, err.Error())
	}
	switch argv[0] {
	case "serve":
		addr := "127.0.0.1:8792"
		if len(argv) == 3 && argv[1] == "--addr" {
			addr = argv[2]
		} else if len(argv) != 1 {
			return flowsFail(2, chatUsage)
		}
		gen, err := chatAgentEffort(envOr("ENGINE_CHAT_GENERAL_EFFORT", "high"),
			envOr("ENGINE_CHAT_GENERAL_READ_EFFORT", "high"))
		if err != nil {
			return flowsFail(1, err.Error())
		}
		gen.Deep = &chat.Deep{Turns: 100, Calls: 400, Prompt: 300000, Cost: 4, Read: 7 * time.Minute}
		s := &chat.Server{Agent: ag, Procs: procs, Parallel: make(chan struct{}, envInt("ENGINE_CHAT_PARALLEL", 2)),
			Daily: envInt("ENGINE_CHAT_DAILY", 300), MCP: chatMCP(), General: gen,
			GeneralParallel: make(chan struct{}, envInt("ENGINE_CHAT_GENERAL_PARALLEL", 3)),
			Code:            os.Getenv("ENGINE_CHAT_GENERAL_CODE")}
		if s.Code != "" && (s.Code != "grep" && s.Code != "bare" || s.MCP == nil) {
			return flowsFail(2, "ENGINE_CHAT_GENERAL_CODE=grep|bare – только с MCP templatize (ENGINE_CHAT_MCP_URL)")
		}
		if os.Getenv("ENGINE_CHAT_PAGE_GENERAL") == "1" {
			page, err := chatAgentEffort(envOr("ENGINE_CHAT_PAGE_EFFORT", "medium"),
				envOr("ENGINE_CHAT_PAGE_READ_EFFORT", "medium"))
			if err != nil {
				return flowsFail(1, err.Error())
			}
			// чтение до 5 минут: ответ успевает до предела записи шлюза теста (600 с) вместе с очередью
			page.Deep = &chat.Deep{Turns: 100, Calls: 400, Prompt: 300000, Cost: 4, Read: 5 * time.Minute}
			s.Page = page
			log.Printf("engine chat: чат страницы – архитектура общего чата, ответ %s, чтение %s", page.LLM.Effort,
				page.LLM.ReadEffort)
		}
		s.ExtToken = os.Getenv("ENGINE_CHAT_EXT_TOKEN")
		if f := newChatOffload(); f != nil { // run_scenario при занятой машине – в engine sls (chat_offload.go)
			s.Offload = f
		}
		if u := os.Getenv("ENGINE_CHAT_MCP_VALIDATE_URL"); u != "" { // /mcp – инструменты общего чата внешнему агенту
			s.MCPAuth = &chat.MCPAuth{ValidateURL: u, Env: envOr("ENGINE_CHAT_MCP_ENV", "dev"), TTL: 10 * time.Minute,
				Client: &http.Client{Timeout: 5 * time.Second}}
			s.ClientMCP = os.Getenv("ENGINE_CHAT_CLIENT_MCP_URL")
		}
		if s.MCP != nil {
			log.Printf("engine chat: MCP templatize %s, инструментов %d (ошибка: %v)", s.MCP.URL, len(s.MCP.Tools()),
				s.MCP.Err())
		}
		log.Printf("engine chat: %s, модель %s, ответ %s, чтение %s; общий чат – глубокий, ответ %s, чтение %s, код %s",
			addr, ag.LLM.Model, ag.LLM.Effort, ag.LLM.ReadEffort, gen.LLM.Effort, gen.LLM.ReadEffort,
			map[string]string{"": "read_code и find_code", "grep": "grep, glob, read templatize",
				"bare": "только grep, glob, read templatize"}[s.Code])
		srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
		if err := srv.ListenAndServe(); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	case "ask":
		if len(argv) != 4 {
			return flowsFail(2, chatUsage)
		}
		t0 := time.Now()
		if os.Getenv("ENGINE_CHAT_DEEP") == "1" { // глубокий режим для замеров: сколько даёт чтение без спешки
			ag.Deep = &chat.Deep{Turns: envInt("ENGINE_CHAT_TURNS", 100), Calls: envInt("ENGINE_CHAT_CALLS", 400),
				Prompt: envInt("ENGINE_CHAT_PROMPT", 300000), Cost: float64(envInt("ENGINE_CHAT_COST", 4))}
		}
		if argv[2] == "-" { // общий чат: объект в вопросе не назван, модель находит его сама
			argv[2] = ""
		}
		s := &chat.Server{Agent: ag, Procs: procs, MCP: chatMCP(), Code: os.Getenv("ENGINE_CHAT_CODE")}
		if s.Code != "" && (s.Code != "grep" && s.Code != "bare" || argv[2] != "" || s.MCP == nil ||
			len(s.MCP.Tools()) == 0) {
			return flowsFail(2, "ENGINE_CHAT_CODE=grep|bare – только общий чат («-») и с MCP templatize")
		}
		st, err := s.Ask(context.Background(), chat.Request{RepositoryID: argv[1], Object: argv[2], Question: argv[3]},
			func(e chat.Event) {
				if e.Kind == "answer" {
					fmt.Println(e.Text)
				} else {
					fmt.Fprintf(os.Stderr, "· %s\n", e.Text)
				}
			})
		if st != nil {
			fmt.Fprintf(os.Stderr, "вызовы %v, токены %d+%d, $%.3f, %.0f с\n", st.Calls, st.Usage.Prompt,
				st.Usage.Completion, st.Usage.Cost, time.Since(t0).Seconds())
		}
		if err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	}
	return flowsFail(2, chatUsage)
}

func chatTool(argv []string, procs int) int {
	if len(argv) < 3 || len(argv) > 4 {
		return flowsFail(2, chatUsage)
	}
	repo, err := source.New(argv[0], false)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	args := "{}"
	if len(argv) > 3 {
		args = argv[3]
	}
	obj := argv[1]
	if obj == "-" { // общий чат: без объекта страницы
		obj = ""
	}
	env := &chat.Env{Repo: repo, Object: obj, Procs: procs, RulesWait: time.Hour, MCP: chatMCP()}
	t0 := time.Now()
	if argv[2] == "brief" { // сведения об объекте из системного промпта
		fmt.Println(env.Brief())
	} else {
		fmt.Println(env.Exec(chat.Call{Name: argv[2], Args: args}))
	}
	fmt.Fprintf(os.Stderr, "%.0f с\n", time.Since(t0).Seconds())
	return 0
}
