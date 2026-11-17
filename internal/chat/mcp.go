// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// MCP templatize – поиск и чтение по всей конфигурации теми же инструментами, что у агента SDD и основного чата
// (grep, glob, read, поиск объектов и форм, связи, значения перечислений и опций). Транспорт – streamable HTTP без
// сессий (JSON-RPC в одном POST), описания инструментов – из tools/list сервера один раз на процесс;
// repository_id подставляет чат, модели он не показывается.

// MCPTools – инструменты templatize, которые видит модель: навигация по коду и метаданным (данные базы и права – нет;
// read_procedures требует коммит и путь из индекса – вместо него read_code по адресу).
var MCPTools = []string{"grep", "glob", "read", "search_code", "search_object", "search_form", "get_object_relations",
	"get_enum_values", "functional_option_values"}

// MCP – клиент MCP-сервера templatize.
type MCP struct {
	URL, Token string
	Client     *http.Client

	once  sync.Once
	tools []Tool
	err   error
}

// NewMCP – клиент с таймаутом вызова.
func NewMCP(url, token string) *MCP {
	return &MCP{URL: url, Token: token, Client: &http.Client{Timeout: 60 * time.Second}}
}

func (m *MCP) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", m.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+m.Token)
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MCP templatize: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("MCP templatize: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MCP templatize %d: %.300s", resp.StatusCode, raw)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") { // ответ событием: строки data:
		var data []string
		for _, l := range strings.Split(string(raw), "\n") {
			if d, ok := strings.CutPrefix(strings.TrimRight(l, "\r"), "data: "); ok {
				data = append(data, d)
			}
		}
		raw = []byte(strings.Join(data, ""))
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("MCP templatize: ответ не разобран: %.300s", raw)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("MCP templatize: %s", out.Error.Message)
	}
	return out.Result, nil
}

// Tools – инструменты MCPTools из tools/list без параметра repository_id; сервер не ответил – пусто (чат работает
// своими инструментами), причина – в Err.
func (m *MCP) Tools() []Tool {
	m.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := m.rpc(ctx, "tools/list", map[string]any{})
		if err != nil {
			m.err = err
			return
		}
		var list struct {
			Tools []struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(res, &list); err != nil {
			m.err = err
			return
		}
		for _, t := range list.Tools {
			if !slices.Contains(MCPTools, t.Name) {
				continue
			}
			schema := t.InputSchema
			if props, ok := schema["properties"].(map[string]any); ok {
				delete(props, "repository_id")
			}
			if req, ok := schema["required"].([]any); ok {
				schema["required"] = slices.DeleteFunc(req, func(v any) bool { return v == "repository_id" })
			}
			m.tools = append(m.tools, Tool{Name: t.Name, Description: t.Description, Params: schema})
		}
	})
	return m.tools
}

// Err – почему инструментов MCP нет (nil – есть или ещё не спрашивали).
func (m *MCP) Err() error { return m.err }

// Has – инструмент MCP, видимый модели.
func (m *MCP) Has(name string) bool {
	return slices.ContainsFunc(m.Tools(), func(t Tool) bool { return t.Name == name })
}

// Call – tools/call с repository_id конфигурации; ответ – тексты результата подряд, ошибка инструмента – текстом.
func (m *MCP) Call(name, args, repo string) (string, error) {
	a := map[string]any{}
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	a["repository_id"] = repo
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := m.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": a})
	if err != nil {
		return "", err
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return "", fmt.Errorf("MCP templatize: результат не разобран: %w", err)
	}
	var b strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	if out.IsError {
		return "", fmt.Errorf("%s", b.String())
	}
	return b.String(), nil
}
