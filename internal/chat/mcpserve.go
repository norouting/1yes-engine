// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// MCP-сервер общего чата (stdio): инструменты общего режима (find_object, object_info, read_code, find_code, read,
// run_scenario, ready) – для внешнего агента (Claude Code со скиллом): тот же движок поиска и чтения кода, что у
// чата, другой агент. Транспорт – JSON-RPC построчно в stdin/stdout; вызовы инструментов – параллельно.

// mcpCall – ответ на один запрос JSON-RPC: результат или код и текст ошибки.
func mcpCall(env *Env, tools []Tool, method string, params json.RawMessage) (any, int, string) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-03-26"
		}
		return map[string]any{"protocolVersion": p.ProtocolVersion,
			"capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo":   map[string]any{"name": "engine-chat", "version": "1"}}, 0, ""
	case "ping":
		return map[string]any{}, 0, ""
	case "tools/list":
		var list []any
		for _, t := range tools {
			list = append(list, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Params})
		}
		return map[string]any{"tools": list}, 0, ""
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, -32602, fmt.Sprintf("параметры не разобраны: %v", err)
		}
		text := env.Exec(Call{Name: p.Name, Args: string(p.Arguments)})
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}, 0, ""
	}
	return nil, -32601, "нет метода " + method
}

// ServeMCP – обслуживать запросы MCP из in, ответы – в out, пока in не закроется.
func ServeMCP(env *Env, in io.Reader, out io.Writer) error {
	tools := env.Tools()
	var wmu sync.Mutex
	write := func(id json.RawMessage, result any, code int, msg string) {
		m := map[string]any{"jsonrpc": "2.0", "id": id}
		if code != 0 {
			m["error"] = map[string]any{"code": code, "message": msg}
		} else {
			m["result"] = result
		}
		b, _ := json.Marshal(m)
		wmu.Lock()
		defer wmu.Unlock()
		out.Write(append(b, '\n'))
	}
	var wg sync.WaitGroup
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil || req.Method == "" || len(req.ID) == 0 {
			continue // мусор и уведомления (notifications/initialized) – без ответа
		}
		wg.Add(1)
		go func() { // вызовы инструментов – параллельно, ответы – по готовности с их id
			defer wg.Done()
			res, code, msg := mcpCall(env, tools, req.Method, req.Params)
			write(req.ID, res, code, msg)
		}()
	}
	wg.Wait()
	return sc.Err()
}

// MCPAuth – проверка токена MCP тем же graph-builder, что у templatize и прочих MCP-серверов
// (POST <ValidateURL>?env=<Env> {"token"}); ответ кешируется на TTL. /mcp общего чата – только токенам на все графы
// (прод- и тест-чат, наши агенты): токен клиента открывает свой граф во всех сервисах, а исполнитель клиентам выдаётся
// явно – /engine/mcp сервиса проверок со своим списком конфигураций.
type MCPAuth struct {
	ValidateURL, Env string
	TTL              time.Duration
	Client           *http.Client

	mu    sync.Mutex
	cache map[string]mcpAccess
}

type mcpAccess struct {
	all     bool
	expires time.Time
}

// Allowed – токен действует и открывает все графы.
func (a *MCPAuth) Allowed(token string) (bool, error) {
	h := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(h[:])
	a.mu.Lock()
	acc, ok := a.cache[key]
	a.mu.Unlock()
	if !ok || time.Now().After(acc.expires) {
		body, _ := json.Marshal(map[string]string{"token": token})
		resp, err := a.Client.Post(a.ValidateURL+"?env="+a.Env, "application/json", bytes.NewReader(body))
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			return false, nil
		}
		if resp.StatusCode != http.StatusOK {
			return false, fmt.Errorf("проверка токена: %d", resp.StatusCode)
		}
		var v struct {
			Access struct {
				AllGraphs bool `json:"all_graphs"`
			} `json:"access"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
			return false, err
		}
		acc = mcpAccess{all: v.Access.AllGraphs, expires: time.Now().Add(a.TTL)}
		a.mu.Lock()
		if a.cache == nil {
			a.cache = map[string]mcpAccess{}
		}
		a.cache[key] = acc
		a.mu.Unlock()
	}
	return acc.all, nil
}
