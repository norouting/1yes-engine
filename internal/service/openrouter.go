// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/openrouter.py
//
// Модель через OpenRouter – для кратких объяснений аналитику. Ключ – OPENROUTER_API_KEY, ответ – строгий JSON по
// схеме; ENGINE_OPENROUTER_PROXY (socks5h://хост:порт) – соединение через SOCKS5, когда с машины OpenRouter не пускает.

package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
)

// LlmError – модель не ответила, ответ не JSON или прокси не пустил.
type LlmError struct{ Msg string }

func (e *LlmError) Error() string { return e.Msg }

// PyType – имя класса исключения Python.
func (e *LlmError) PyType() string { return "LlmError" }

func llmErr(format string, a ...any) error { return &LlmError{fmt.Sprintf(format, a...)} }

// OpenRouter – клиент: адрес, ключ и прокси (по умолчанию – из config); TLS – доверенные корни (тесты подставляют свой
// сервер).
type OpenRouter struct {
	URL, Key, Proxy string
	TLS             *tls.Config
	Timeout         time.Duration
}

// DefaultOpenRouter – клиент с адресом, ключом и прокси окружения.
func DefaultOpenRouter() *OpenRouter {
	return &OpenRouter{URL: config.OpenRouterURL, Key: config.OpenRouterKey, Proxy: config.OpenRouterProxy,
		Timeout: 300 * time.Second}
}

// socks – _socks: соединение с host:port – напрямую или через SOCKS5 прокси (без авторизации, имя хоста – прокси).
func (o *OpenRouter) socks(ctx context.Context, host string, port int, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	if o.Proxy == "" {
		return d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	}
	u, err := url.Parse(o.Proxy)
	if err != nil {
		return nil, err
	}
	pp := u.Port()
	if pp == "" {
		pp = "1080"
	}
	s, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), pp))
	if err != nil {
		return nil, err
	}
	if timeout > 0 {
		_ = s.SetDeadline(time.Now().Add(timeout))
	}
	fail := func(e error) (net.Conn, error) {
		s.Close()
		return nil, e
	}
	if _, err := s.Write([]byte{5, 1, 0}); err != nil {
		return fail(err)
	}
	r := make([]byte, 2)
	if n, _ := io.ReadFull(s, r); n != 2 || r[0] != 5 || r[1] != 0 {
		return fail(llmErr("SOCKS-прокси не пустил"))
	}
	h := []byte(host)
	req := append([]byte{5, 1, 0, 3, byte(len(h))}, h...)
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := s.Write(req); err != nil {
		return fail(err)
	}
	r = make([]byte, 4)
	if n, _ := io.ReadFull(s, r); n < 4 || r[1] != 0 {
		return fail(llmErr("SOCKS-прокси не соединил с %s", host))
	}
	n := map[byte]int{1: 4, 4: 16}[r[3]]
	if n == 0 {
		b := make([]byte, 1)
		if _, err := io.ReadFull(s, b); err != nil {
			return fail(err)
		}
		n = int(b[0])
	}
	if _, err := io.ReadFull(s, make([]byte, n+2)); err != nil {
		return fail(err)
	}
	_ = s.SetDeadline(time.Time{})
	return s, nil
}

// Call – call: → {answer, model, provider, usage, took}; не ответила или ответ не JSON – *LlmError.
func (o *OpenRouter) Call(system, user string, schema any, model, effort, title string) (canon.Obj, error) {
	if o.Key == "" {
		return nil, llmErr("нет ключа OpenRouter (OPENROUTER_API_KEY)")
	}
	if title == "" {
		title = "1Yes"
	}
	u, err := url.Parse(o.URL)
	if err != nil {
		return nil, llmErr("OpenRouter не ответил: %v", err)
	}
	port := 443
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	body := canon.O("model", model,
		"messages", []any{canon.O("role", "system", "content", system), canon.O("role", "user", "content", user)},
		"response_format", canon.O("type", "json_schema",
			"json_schema", canon.O("name", "brief", "strict", true, "schema", schema)),
		"reasoning", canon.O("effort", effort), "usage", canon.O("include", true))
	timeout := o.Timeout
	if timeout == 0 {
		timeout = 300 * time.Second
	}
	host := u.Hostname()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return o.socks(ctx, host, port, timeout)
		},
		TLSClientConfig: o.TLS,
		Proxy:           nil,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	target := "https://" + net.JoinHostPort(host, strconv.Itoa(port)) + u.EscapedPath() + "/chat/completions"
	t0 := time.Now()
	req, err := http.NewRequest("POST", target, bytes.NewReader(canon.PyDumps(body, false)))
	if err != nil {
		return nil, llmErr("OpenRouter не ответил: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+o.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", title)
	resp, err := client.Do(req)
	if err != nil {
		if le, ok := unwrapLlm(err); ok {
			return nil, le
		}
		return nil, llmErr("OpenRouter не ответил: %v", err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, llmErr("OpenRouter не ответил: %v", err)
	}
	if resp.StatusCode != 200 {
		return nil, llmErr("OpenRouter %d: %s", resp.StatusCode, decodeReplace(data[:min(300, len(data))]))
	}
	v, err := canon.ParsePy(string(data))
	if err != nil {
		return nil, err // json.loads ответа – JSONDecodeError, как у Python
	}
	if e := get(v, "error"); truthy(e) {
		return nil, llmErr("OpenRouter: %s", canon.PyStr(e))
	}
	choices, _ := get(v, "choices").([]any)
	var first any = canon.Obj{}
	if len(choices) > 0 {
		first = choices[0]
	}
	msg := get(first, "message")
	content, _ := get(msg, "content").(string)
	answer, err := canon.ParsePy(content)
	if err != nil {
		return nil, llmErr("ответ модели – не JSON: %s", pySlice(content, 200))
	}
	took := math.Round(time.Since(t0).Seconds()*10) / 10
	return canon.O("answer", answer, "model", get(v, "model"), "provider", get(v, "provider"), "usage", get(v, "usage"),
		"took", took), nil
}

func unwrapLlm(err error) (*LlmError, bool) {
	for e := err; e != nil; {
		if le, ok := e.(*LlmError); ok {
			return le, true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return nil, false
		}
		e = u.Unwrap()
	}
	return nil, false
}

// pySlice – s[:n] в символах.
func pySlice(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}
