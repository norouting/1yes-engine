// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Package chat – чат об объекте конфигурации: модель отвечает аналитику по прогонам исполнителя (сценарии «открыть»,
// «записать», «провести», перевороты входов), метаданным из выгрузки и коду конфигурации по адресам журнала, без
// графа. Слой только Go, в Python-исполнителе его нет: сверочного стенда у него нет.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/py"
)

// LLM – модель за OpenRouter: chat completions с инструментами и уровнем рассуждения: Effort – ход ответа,
// ReadEffort – ходы чтения (выбор, что читать, быстрее ответа).
type LLM struct {
	URL, Key, Model, Effort, ReadEffort string
	Client                              *http.Client
}

// Tool – инструмент модели: имя, описание, JSON Schema параметров.
type Tool struct {
	Name, Description string
	Params            any
}

// Call – вызов инструмента моделью: аргументы – JSON строкой, как их прислала модель.
type Call struct{ ID, Name, Args string }

// Usage – расход одного ответа модели; Cost – в долларах, как считает OpenRouter; Details.Cached – входные токены,
// прочитанные из кеша промпта.
type Usage struct {
	Prompt     int     `json:"prompt_tokens"`
	Completion int     `json:"completion_tokens"`
	Cost       float64 `json:"cost"`
	Details    struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u *Usage) add(o Usage) {
	u.Prompt += o.Prompt
	u.Completion += o.Completion
	u.Cost += o.Cost
	u.Details.Cached += o.Details.Cached
}

// cacheMinChars – меньше стольких знаков до метки кеш не окупается (минимум записи – 1024 токена).
const cacheMinChars = 4000

// withCacheBreakpoint – метка кеша промпта (cache_control), как в yes_agent (src/llm/cache_control.py): на последнем
// сообщении user с текстом (нет – на system); если за ним ничего нет, его последняя строка уходит отдельным блоком
// за меткой – иначе запрос целиком оплачивается как обычный вход. OpenAI кеширует префикс сам и метку пропускает,
// Gemini и Anthropic через OpenRouter кешируют только по ней. Исходный срез не меняется.
func withCacheBreakpoint(msgs []json.RawMessage) []json.RawMessage {
	type head struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	ms := make([]head, len(msgs))
	for i, raw := range msgs {
		_ = json.Unmarshal(raw, &ms[i])
	}
	at := -1
	for _, role := range []string{"user", "system"} {
		for i := len(ms) - 1; i >= 0 && at < 0; i-- {
			if s, ok := ms[i].Content.(string); ok && ms[i].Role == role && s != "" {
				at = i
			}
		}
		if at >= 0 {
			break
		}
	}
	if at < 0 {
		return msgs
	}
	text, tail := ms[at].Content.(string), ""
	follows := false
	for _, m := range ms[at+1:] {
		follows = follows || m.Role != "system"
	}
	if ms[at].Role == "user" && !follows {
		text, tail = splitTail(text)
	}
	n := py.Len(text)
	for _, m := range ms[:at] {
		if s, ok := m.Content.(string); ok {
			n += py.Len(s)
		}
	}
	if n < cacheMinChars {
		return msgs
	}
	blocks := []any{map[string]any{"type": "text", "text": text, "cache_control": map[string]string{"type": "ephemeral"}}}
	if tail != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": tail})
	}
	var full map[string]json.RawMessage
	if json.Unmarshal(msgs[at], &full) != nil {
		return msgs
	}
	full["content"], _ = json.Marshal(blocks)
	b, err := json.Marshal(full)
	if err != nil {
		return msgs
	}
	out := append([]json.RawMessage(nil), msgs...)
	out[at] = b
	return out
}

// splitTail – короткий хвост текста: последняя строка, иначе последнее слово, иначе символ.
func splitTail(text string) (string, string) {
	for _, sep := range []string{"\n", " "} {
		if i := strings.LastIndex(text, sep); i > 0 && i+len(sep) < len(text) {
			return text[:i+len(sep)], text[i+len(sep):]
		}
	}
	if r := []rune(text); len(r) > 1 {
		return string(r[:len(r)-1]), string(r[len(r)-1:])
	}
	return text, ""
}

// Reply – ответ модели. Message – сообщение ассистента как пришло (с reasoning_details): его кладут в историю без
// правок, иначе рассуждение не продолжится после ответа инструмента.
type Reply struct {
	Message json.RawMessage
	Content string
	Calls   []Call
	Usage   Usage
}

// NewLLM – клиент с прокси (SOCKS или HTTP), если он задан.
func NewLLM(base, key, model, effort, readEffort, proxy string) (*LLM, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("прокси OpenRouter: %w", err)
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &LLM{URL: strings.TrimRight(base, "/"), Key: key, Model: model, Effort: effort, ReadEffort: readEffort,
		Client: &http.Client{Transport: tr, Timeout: 5 * time.Minute}}, nil
}

// errRetry – сбой, после которого запрос стоит повторить (сеть, 429, 5xx).
type errRetry struct{ error }

// request – тело запроса хода. Инструменты идут и в ходе ответа (choice none – вызывать нельзя): их описание стоит
// в начале промпта, без него ход ответа не попадает в кеш префикса ходов чтения.
func (l *LLM) request(msgs []json.RawMessage, tools []Tool, choice, effort string, stream bool) ([]byte, error) {
	var ts []any
	for _, t := range tools {
		ts = append(ts, map[string]any{"type": "function",
			"function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Params}})
	}
	req := map[string]any{"model": l.Model, "messages": withCacheBreakpoint(msgs), "tools": ts,
		"reasoning": map[string]any{"effort": effort}, "usage": map[string]any{"include": true}}
	if len(ts) > 0 {
		req["tool_choice"] = choice
	}
	if stream {
		req["stream"] = true
	}
	return json.Marshal(req)
}

// Complete – один ход модели с уровнем рассуждения effort; choice – required (модель обязана вызвать инструмент) или
// none (только текст). Сеть, 429 и 5xx – ещё две попытки с паузой.
func (l *LLM) Complete(ctx context.Context, msgs []json.RawMessage, tools []Tool, choice, effort string) (*Reply,
	error) {
	body, err := l.request(msgs, tools, choice, effort, false)
	if err != nil {
		return nil, err
	}
	var last error
	for i, pause := range []time.Duration{0, 3 * time.Second, 10 * time.Second} {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(pause):
			}
		}
		r, err := l.once(ctx, body)
		if err == nil {
			return r, nil
		}
		last = err
		var re errRetry
		if !errors.As(err, &re) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, last
}

func (l *LLM) once(ctx context.Context, body []byte) (*Reply, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", l.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+l.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.Client.Do(req)
	if err != nil {
		return nil, errRetry{fmt.Errorf("OpenRouter: %w", err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errRetry{fmt.Errorf("OpenRouter: %w", err)}
	}
	var out struct {
		Choices []struct {
			Message json.RawMessage `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		e := fmt.Errorf("OpenRouter %d: %.300s", resp.StatusCode, raw)
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			return nil, errRetry{e}
		}
		return nil, e
	}
	if out.Error != nil || len(out.Choices) == 0 {
		msg := "пустой ответ"
		if out.Error != nil {
			msg = fmt.Sprintf("%v: %s", out.Error.Code, out.Error.Message)
		}
		e := fmt.Errorf("OpenRouter %d: %s", resp.StatusCode, msg)
		if resp.StatusCode == 429 || resp.StatusCode >= 500 || out.Error == nil {
			return nil, errRetry{e}
		}
		return nil, e
	}
	var m struct {
		Content   *string `json:"content"`
		ToolCalls []struct {
			ID       string `json:"id"`
			Function struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	}
	if err := json.Unmarshal(out.Choices[0].Message, &m); err != nil {
		return nil, fmt.Errorf("OpenRouter: сообщение не разобрано: %w", err)
	}
	r := &Reply{Message: out.Choices[0].Message, Usage: out.Usage}
	if m.Content != nil {
		r.Content = *m.Content
	}
	for _, c := range m.ToolCalls {
		r.Calls = append(r.Calls, Call{ID: c.ID, Name: c.Function.Name, Args: c.Function.Arguments})
	}
	return r, nil
}

const streamEvery = 400 * time.Millisecond // как часто отдавать растущий текст ответа

// Stream – ход ответа потоком (инструменты в запросе, вызывать нельзя): onText получает весь текст по мере прихода
// (не чаще streamEvery), чтобы аналитик читал ответ, пока модель его пишет. Сбой до первого текста – тот же ход без
// потока (Complete).
func (l *LLM) Stream(ctx context.Context, msgs []json.RawMessage, tools []Tool, effort string,
	onText func(string)) (*Reply, error) {
	var text strings.Builder
	r, err := l.stream(ctx, msgs, tools, effort, func(s string) {
		text.WriteString(s)
		onText(text.String())
	})
	if err != nil && text.Len() == 0 && ctx.Err() == nil {
		return l.Complete(ctx, msgs, tools, "none", effort)
	}
	return r, err
}

func (l *LLM) stream(ctx context.Context, msgs []json.RawMessage, tools []Tool, effort string,
	onChunk func(string)) (*Reply, error) {
	body, err := l.request(msgs, tools, "none", effort, true)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", l.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+l.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("OpenRouter: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("OpenRouter %d: %.300s", resp.StatusCode, raw)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var content, pending strings.Builder
	var usage Usage
	last := time.Now()
	flush := func() {
		if pending.Len() > 0 {
			onChunk(pending.String())
			pending.Reset()
			last = time.Now()
		}
	}
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok { // «: OPENROUTER PROCESSING» и пустые строки
			continue
		}
		if data == "[DONE]" {
			break
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
				Code    any    `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil {
			flush()
			return nil, fmt.Errorf("OpenRouter: %v: %s", ch.Error.Code, ch.Error.Message)
		}
		if ch.Usage != nil {
			usage = *ch.Usage
		}
		if len(ch.Choices) > 0 && ch.Choices[0].Delta.Content != "" {
			content.WriteString(ch.Choices[0].Delta.Content)
			pending.WriteString(ch.Choices[0].Delta.Content)
			if time.Since(last) >= streamEvery {
				flush()
			}
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("OpenRouter: поток прерван: %w", err)
	}
	if content.Len() == 0 {
		return nil, fmt.Errorf("OpenRouter: пустой ответ")
	}
	msg, _ := json.Marshal(map[string]any{"role": "assistant", "content": content.String()})
	return &Reply{Message: msg, Content: content.String(), Usage: usage}, nil
}
