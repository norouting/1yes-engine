// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mcpJSONRPC(t *testing.T, handler http.Handler, urlPath, token string, req map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, urlPath, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	return rec
}

func TestLocalMCPParseSecurity(t *testing.T) {
	if _, msg := localMCPParse([]string{"--repo", "/tmp/r", "--addr", "0.0.0.0:8797"}); msg == "" {
		t.Fatal("ожидался отказ: HTTP без токена")
	}
	if _, msg := localMCPParse([]string{"--repo", "/tmp/r", "--addr", "0.0.0.0:8797", "--no-auth"}); msg == "" {
		t.Fatal("ожидался отказ: --no-auth вне localhost")
	}
	if _, msg := localMCPParse([]string{"--repo", "/tmp/r", "--addr", "127.0.0.1:8797", "--no-auth"}); msg != "" {
		t.Fatalf("локальный --no-auth должен разрешаться: %s", msg)
	}
	if _, msg := localMCPParse([]string{"--repo", "/tmp/r", "--addr", "0.0.0.0:8797", "--token", "secret"}); msg != "" {
		t.Fatalf("HTTP с токеном должен разрешаться: %s", msg)
	}
}

func TestLocalMCPObjectFactsWorktree(t *testing.T) {
	work, state := localFixture(t)
	head := cfgGit(t, work, "rev-parse", "HEAD")
	srv, err := newLocalMCPServer(localMCPOpts{
		repos: []string{"demo=" + work}, state: state, addr: "127.0.0.1:0", token: "fixture-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"object": "Справочник.Т", "expected_sha": head}
	request := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "object_facts", "arguments": args,
	}}
	read := func(data []byte, wantError bool) string {
		t.Helper()
		var response struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(data, &response); err != nil || response.Result.IsError != wantError || len(response.Result.Content) != 1 {
			t.Fatalf("object_facts: %v\n%s", err, data)
		}
		return response.Result.Content[0].Text
	}
	type result struct {
		Snapshot string `json:"snapshot"`
		HeadSHA  string `json:"head_sha"`
		CacheHit bool   `json:"cache_hit"`
	}
	decode := func(data string) result {
		t.Helper()
		var value result
		if err := json.Unmarshal([]byte(data), &value); err != nil || value.HeadSHA != head || value.Snapshot == "" {
			t.Fatalf("карточка: %v\n%s", err, data)
		}
		return value
	}
	stdin, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := srv.serveStdio(bytes.NewReader(append(stdin, '\n')), &stdout); err != nil {
		t.Fatal(err)
	}
	firstText := read(stdout.Bytes(), false)
	first := decode(firstText)
	if first.CacheHit || !strings.Contains(firstText, "из кода") {
		t.Fatal(firstText)
	}
	httpCall := func(wantError bool) string {
		t.Helper()
		resp := mcpJSONRPC(t, srv.httpHandler(), "/mcp?repository_id=demo", "fixture-token", request)
		if resp.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", resp.Code, resp.Body.String())
		}
		return read(resp.Body.Bytes(), wantError)
	}
	if repeated := decode(httpCall(false)); !repeated.CacheHit || repeated.Snapshot != first.Snapshot {
		t.Fatalf("HTTP: %+v, stdio: %+v", repeated, first)
	}
	const path = "Catalogs/Т/Ext/ObjectModule.bsl"
	cfgWrite(t, work, map[string]string{path: "Процедура ПередЗаписью(Отказ)\n\tВид = \"из рабочей папки\";\nКонецПроцедуры\n"})
	changedText := httpCall(false)
	changed := decode(changedText)
	if changed.CacheHit || changed.Snapshot == first.Snapshot || !strings.Contains(changedText, path) ||
		!strings.Contains(changedText, "из рабочей папки") || strings.Contains(changedText, "из кода") {
		t.Fatal(changedText)
	}
	cli, message := localParse([]string{"facts", work, "Справочник.Т", "--refresh", "--expected-sha", head})
	if message != "" {
		t.Fatal(message)
	}
	output, _, err := localRun(state, cli)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed := decode(output); refreshed.CacheHit || refreshed.Snapshot != changed.Snapshot {
		t.Fatal(output)
	}
	args["expected_sha"] = "000000000000"
	if errorText := httpCall(true); !strings.Contains(errorText, "коммит не совпадает") {
		t.Fatal(errorText)
	}
}

func TestLocalMCPStdioAndParity(t *testing.T) {
	work, state := localFixture(t)
	mainSHA := cfgGit(t, work, "rev-parse", "main")
	headSHA := cfgGit(t, work, "rev-parse", "HEAD")

	srv, err := newLocalMCPServer(localMCPOpts{
		repos: []string{"demo=" + work},
		state: state,
	})
	if err != nil {
		t.Fatal(err)
	}

	reqs := []map[string]any{
		{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-03-26"}},
		{"jsonrpc": "2.0", "method": "notifications/initialized"},
		{"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
		{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{
			"name": "repo_info", "arguments": map[string]any{},
		}},
		{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{
			"name":      "run_scenario",
			"arguments": map[string]any{"object": "Справочник.Т", "write": true, "expected_sha": mainSHA},
		}},
		{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{
			"name":      "run_scenario",
			"arguments": map[string]any{"object": "Справочник.Т", "expected_sha": "deadbeef1234"},
		}},
		{"jsonrpc": "2.0", "id": 6, "method": "tools/call", "params": map[string]any{
			"name":      "check_branch",
			"arguments": map[string]any{"branch": "fix", "expected_sha": headSHA},
		}},
		{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{
			"name":      "unknown_tool",
			"arguments": map[string]any{},
		}},
	}
	var in bytes.Buffer
	for _, q := range reqs {
		b, _ := json.Marshal(q)
		in.Write(b)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := srv.serveStdio(&in, &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 { // 8 запросов, 1 уведомление без ответа
		t.Fatalf("ожидалось 7 ответов stdio, получено %d:\n%s", len(lines), out.String())
	}

	var resp map[string]any
	// id=2: tools/list
	if err := json.Unmarshal([]byte(lines[1]), &resp); err != nil {
		t.Fatal(err)
	}
	tools := resp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != len(localMCPCapabilities) {
		t.Fatalf("tools/list: %d инструментов, ожидалось %d", len(tools), len(localMCPCapabilities))
	}

	// id=3: repo_info
	_ = json.Unmarshal([]byte(lines[2]), &resp)
	infoText := resp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var info map[string]any
	if err := json.Unmarshal([]byte(infoText), &info); err != nil {
		t.Fatalf("repo_info не JSON: %v\n%s", err, infoText)
	}
	if info["main_sha"] != mainSHA || info["head_sha"] != headSHA || info["repository_id"] != "demo" {
		t.Fatalf("неожиданный repo_info: %+v", info)
	}

	// id=4: run_scenario с совпавшим expected_sha + сверка с localRun
	_ = json.Unmarshal([]byte(lines[3]), &resp)
	r4 := resp["result"].(map[string]any)
	if r4["isError"].(bool) {
		t.Fatalf("run_scenario вернул ошибку: %+v", r4)
	}
	scenText := r4["content"].([]any)[0].(map[string]any)["text"].(string)
	cliText, _, err := localRun(state, localOpts{cmd: "scenario", repo: work, object: "Справочник.Т", args: `{"write":true}`})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scenText, "sha: "+mainSHA) || !strings.Contains(scenText, cliText) {
		t.Fatalf("вывод MCP scenario не совпадает с CLI:\nMCP:\n%s\nCLI:\n%s", scenText, cliText)
	}

	// id=5: run_scenario с чужим expected_sha – отказ
	_ = json.Unmarshal([]byte(lines[4]), &resp)
	r5 := resp["result"].(map[string]any)
	if !r5["isError"].(bool) || !strings.Contains(r5["content"].([]any)[0].(map[string]any)["text"].(string), "коммит не совпадает") {
		t.Fatalf("ожидался отказ по expected_sha: %+v", r5)
	}

	// id=6: check_branch – дефект конфигурации (isError=false, status: configuration_errors, errors > 0)
	_ = json.Unmarshal([]byte(lines[5]), &resp)
	r6 := resp["result"].(map[string]any)
	if r6["isError"].(bool) {
		t.Fatalf("дефект конфигурации не должен помечаться ошибкой входа: %+v", r6)
	}
	chkText := r6["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(chkText, "status: configuration_errors") || !strings.Contains(chkText, "sha: "+headSHA) {
		t.Fatalf("неожиданный check_branch:\n%s", chkText)
	}

	// id=7: неподдерживаемая возможность
	_ = json.Unmarshal([]byte(lines[6]), &resp)
	r7 := resp["result"].(map[string]any)
	if !r7["isError"].(bool) || !strings.Contains(r7["content"].([]any)[0].(map[string]any)["text"].(string), "неподдерживаемая возможность") {
		t.Fatalf("ожидалась ошибка неподдерживаемой возможности: %+v", r7)
	}
}

func TestLocalMCPHTTPAuthAllowlistRevocationAndReport(t *testing.T) {
	work, state := localFixture(t)
	headSHA := cfgGit(t, work, "rev-parse", "HEAD")
	tokenPath := filepath.Join(t.TempDir(), "mcp.token")
	if err := os.WriteFile(tokenPath, []byte("tok-active-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := newLocalMCPServer(localMCPOpts{
		repos:     []string{"client-erp=" + work},
		state:     state,
		addr:      "127.0.0.1:0",
		tokenFile: tokenPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.httpHandler()

	// healthz без утечки путей
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), work) {
		t.Fatalf("healthz: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Без токена – 401
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=client-erp", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("без токена ожидался 401, получен %d", rec.Code)
	}

	// Чужой репозиторий – 403
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=other-repo", "tok-active-1", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("для чужого репо ожидался 403, получен %d", rec.Code)
	}

	// build_report с wait=true по закреплённому SHA
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=client-erp", "tok-active-1", map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{
			"name": "build_report",
			"arguments": map[string]any{
				"object": "Справочник.Т", "branch": "fix", "write": true, "expected_sha": headSHA, "wait": true,
			},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("build_report HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	res := out["result"].(map[string]any)
	if res["isError"].(bool) {
		t.Fatalf("build_report вернул ошибку: %+v", res)
	}
	repText := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(repText, "sha: "+headSHA) || !strings.Contains(repText, "part: 1/") {
		t.Fatalf("неожиданный отчёт:\n%s", repText)
	}

	// Живой отзыв токена через файл (без перезапуска сервера)
	if err := os.WriteFile(tokenPath, []byte("tok-rotated-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=client-erp", "tok-active-1", map[string]any{"jsonrpc": "2.0", "id": 4, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("после отзыва старого токена ожидался 401, получен %d", rec.Code)
	}
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=client-erp", "tok-rotated-2", map[string]any{"jsonrpc": "2.0", "id": 5, "method": "ping"})
	if rec.Code != http.StatusOK {
		t.Fatalf("с новым токеном ожидался 200, получен %d", rec.Code)
	}
}

func TestLocalMCPExtendedToolsCodeStepsFormAndFlow(t *testing.T) {
	work, state := localFormFixture(t)
	cfgGit(t, work, "switch", "-q", "main")
	cfgWrite(t, work, map[string]string{
		"Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses">` +
			`<Configuration><Properties><Name>Проба</Name></Properties><ChildObjects><Catalog>Т</Catalog>` +
			`<Catalog>Товары</Catalog><CommonModule>М</CommonModule></ChildObjects></Configuration></MetaDataObject>`,
		"Catalogs/Товары.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject ` +
			`xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="00000000-0000-0000-0000-000000000009">` +
			`<Properties><Name>Товары</Name></Properties><ChildObjects/></Catalog></MetaDataObject>`,
	})
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "товары")
	mainSHA := cfgGit(t, work, "rev-parse", "main")
	srv, err := newLocalMCPServer(localMCPOpts{
		repos:  []string{"demo=" + work},
		state:  state,
		addr:   "127.0.0.1:0",
		noAuth: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.httpHandler()

	// 1. check_code: валидный код и дефектный код (несуществующий справочник)
	rec := mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "check_code",
			"arguments": map[string]any{"code": "А = Справочники.Т.ПустаяСсылка();", "expected_sha": mainSHA},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check_code ok HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res := out["result"].(map[string]any)
	txt := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, "status: ok") {
		t.Fatalf("ожидался status: ok для валидного кода:\n%s", txt)
	}

	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{
			"name":      "check_code",
			"arguments": map[string]any{"code": "А = Справочники.НетТакого.ПустаяСсылка();", "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	txt = res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, "status: configuration_errors") {
		t.Fatalf("ожидался дефект конфигурации для несуществующего справочника:\n%s", txt)
	}

	// 2. check_steps: прогон текста .feature
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{
			"name":      "check_steps",
			"arguments": map[string]any{"feature": "Сценарий: Проверка\nИ я закрываю окно", "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	txt = res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, "status: ok") {
		t.Fatalf("неожиданный ответ check_steps:\n%s", txt)
	}

	// 3. render_form по HTTP: возвращает и текст, и image/png, и JSON холста
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{
			"name":      "render_form",
			"arguments": map[string]any{"object": "Справочник.Т.Ф", "include_canvas": true, "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	if res["isError"].(bool) {
		t.Fatalf("render_form ошибка: %+v", res)
	}
	blocks := res["content"].([]any)
	hasImage, hasCanvas := false, false
	for _, b := range blocks {
		bm := b.(map[string]any)
		if bm["type"] == "image" && bm["mimeType"] == "image/png" && len(bm["data"].(string)) > 50 {
			hasImage = true
		}
		if bm["type"] == "text" && strings.Contains(bm["text"].(string), "```json") {
			hasCanvas = true
		}
	}
	if !hasImage || !hasCanvas {
		t.Fatalf("render_form по HTTP должен вернуть image/png и canvas JSON (image=%v canvas=%v)", hasImage, hasCanvas)
	}

	// 4. explain_field по HTTP
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]any{
			"name":      "explain_field",
			"arguments": map[string]any{"object": "Справочник.Т.Ф", "field": []string{"Вид"}, "write": true, "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	txt = res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, "из кода") {
		t.Fatalf("explain_field ошибка:\n%s", txt)
	}

	// 5. flow_find и flow_object
	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "tools/call",
		"params": map[string]any{
			"name":      "flow_find",
			"arguments": map[string]any{"query": "Товары", "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	txt = res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, "Товары") {
		t.Fatalf("flow_find не нашёл Товары:\n%s", txt)
	}

	rec = mcpJSONRPC(t, h, "/mcp?repository_id=demo", "", map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{
			"name":      "flow_object",
			"arguments": map[string]any{"object": "Справочник.Товары", "include_json": true, "expected_sha": mainSHA},
		},
	})
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	res = out["result"].(map[string]any)
	txt = res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"].(bool) || !strings.Contains(txt, `"nodes"`) {
		t.Fatalf("flow_object не вернул схему:\n%s", txt)
	}
}

func TestLocalMCPReloadsRepoFile(t *testing.T) {
	dir := t.TempDir()
	repoFile := filepath.Join(dir, "repositories.json")
	if err := os.WriteFile(repoFile, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := newLocalMCPServer(localMCPOpts{
		reposFile: repoFile,
		state:     filepath.Join(dir, "state"),
		token:     "test-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.httpHandler()
	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "1yes/repositories/list"}
	replace := func(contents []byte) {
		t.Helper()
		tmp := repoFile + ".new"
		if err := os.WriteFile(tmp, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, repoFile); err != nil {
			t.Fatal(err)
		}
	}
	repos := []localMCPRepoSpec{{ID: "first", Path: filepath.Join(dir, "first")}, {ID: "second", Path: filepath.Join(dir, "second")}}
	content, err := json.Marshal(repos)
	if err != nil {
		t.Fatal(err)
	}
	replace(content)
	if rec := mcpJSONRPC(t, h, "/mcp", "test-token", list); rec.Code != 200 || !strings.Contains(rec.Body.String(), `["first","second"]`) || strings.Contains(rec.Body.String(), dir) {
		t.Fatalf("после подключения: %d %s", rec.Code, rec.Body.String())
	}
	if rec := mcpJSONRPC(t, h, "/mcp", "", list); rec.Code != 401 {
		t.Fatalf("список без токена: %d %s", rec.Code, rec.Body.String())
	}
	if rec := mcpJSONRPC(t, h, "/mcp?repository_id=first", "test-token", list); rec.Code != 200 || !strings.Contains(rec.Body.String(), `["first"]`) {
		t.Fatalf("список для первого репозитория: %d %s", rec.Code, rec.Body.String())
	}
	replace([]byte("{broken"))
	if rec := mcpJSONRPC(t, h, "/mcp?repository_id=first", "test-token", list); rec.Code != 503 {
		t.Fatalf("ошибка чтения списка сохранила доступ: %d %s", rec.Code, rec.Body.String())
	}
	content, err = json.Marshal(repos[1:])
	if err != nil {
		t.Fatal(err)
	}
	replace(content)
	if rec := mcpJSONRPC(t, h, "/mcp?repository_id=first", "test-token", list); rec.Code != 403 {
		t.Fatalf("удалённый репозиторий доступен: %d %s", rec.Code, rec.Body.String())
	}
	if rec := mcpJSONRPC(t, h, "/mcp?repository_id=second", "test-token", list); rec.Code != 200 || !strings.Contains(rec.Body.String(), `["second"]`) {
		t.Fatalf("второй репозиторий недоступен после удаления первого: %d %s", rec.Code, rec.Body.String())
	}
}
