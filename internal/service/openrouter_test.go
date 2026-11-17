// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/openrouter.py (проверка на подставном сервере: запрос, разбор ответа, ошибки, SOCKS5)
package service

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

// recorded – ответ OpenRouter, записанный с настоящего (без ключа и лишних полей).
const recorded = `{"id": "gen-1", "provider": "OpenAI", "model": "openai/gpt-5-mini", "object": "chat.completion",
"choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant",
"content": "{\"overall\": \"Суть\", \"stages\": []}"}}],
"usage": {"prompt_tokens": 120, "completion_tokens": 30, "total_tokens": 150, "cost": 0.0001}}`

type fake struct {
	srv    *httptest.Server
	body   string
	header http.Header
	path   string
	status int
	reply  string
}

func newFake(t *testing.T) *fake {
	f := &fake{status: 200, reply: recorded}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.body, f.header, f.path = string(b), r.Header.Clone(), r.URL.Path
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.reply)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) client(t *testing.T) *OpenRouter {
	pool := x509.NewCertPool()
	pool.AddCert(f.srv.Certificate())
	return &OpenRouter{URL: strings.Replace(f.srv.URL, "https://", "https://", 1) + "/api/v1", Key: "k-test",
		TLS: &tls.Config{RootCAs: pool, ServerName: "example.com"}}
}

func TestOpenRouterCall(t *testing.T) {
	f := newFake(t)
	o := f.client(t)
	schema := canon.O("type", "object", "required", []any{"overall"})
	out, err := o.Call("система", "вход «модели»", schema, "openai/gpt-5-mini", "low", "")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model": "openai/gpt-5-mini", "messages": [{"role": "system", "content": "система"}, ` +
		`{"role": "user", "content": "вход «модели»"}], "response_format": {"type": "json_schema", "json_schema": ` +
		`{"name": "brief", "strict": true, "schema": {"type": "object", "required": ["overall"]}}}, ` +
		`"reasoning": {"effort": "low"}, "usage": {"include": true}}`
	if f.body != want || f.path != "/api/v1/chat/completions" || f.header.Get("Authorization") != "Bearer k-test" ||
		f.header.Get("X-Title") != "1Yes" || f.header.Get("Content-Type") != "application/json" {
		t.Fatalf("запрос: %s %s %v", f.path, f.body, f.header)
	}
	got := string(canon.PyDumps(out[:4], false))
	if got != `{"answer": {"overall": "Суть", "stages": []}, "model": "openai/gpt-5-mini", "provider": "OpenAI", `+
		`"usage": {"prompt_tokens": 120, "completion_tokens": 30, "total_tokens": 150, "cost": 0.0001}}` {
		t.Fatalf("ответ: %s", got)
	}
	if out[4].K != "took" {
		t.Fatalf("took: %v", out[4])
	}
}

func TestOpenRouterErrors(t *testing.T) {
	f := newFake(t)
	o := f.client(t)
	call := func() string {
		_, err := o.Call("s", "u", canon.Obj{}, "m", "low", "x")
		if err == nil {
			return ""
		}
		return err.Error()
	}
	o.Key = ""
	if e := call(); e != "нет ключа OpenRouter (OPENROUTER_API_KEY)" {
		t.Fatal(e)
	}
	o.Key = "k"
	f.status, f.reply = 429, `{"error": {"message": "`+strings.Repeat("я", 200)+`"}}`
	if e := call(); !strings.HasPrefix(e, "OpenRouter 429: {\"error\"") || len([]rune(e)) > 330 {
		t.Fatal(e)
	}
	f.status, f.reply = 200, `{"error": {"message": "нет денег", "code": 402}}`
	if e := call(); e != "OpenRouter: {'message': 'нет денег', 'code': 402}" {
		t.Fatal(e)
	}
	f.reply = `{"choices": [{"message": {"content": "не json"}}]}`
	if e := call(); e != "ответ модели – не JSON: не json" {
		t.Fatal(e)
	}
	f.reply = `{"choices": []}`
	if e := call(); e != "ответ модели – не JSON: " {
		t.Fatal(e)
	}
	o.URL = "https://127.0.0.1:1/api/v1"
	if e := call(); !strings.HasPrefix(e, "OpenRouter не ответил: ") {
		t.Fatal(e)
	}
}

// socks5 – прокси SOCKS5 без авторизации: CONNECT на имя хоста – к target (адрес подставного сервера).
func socks5(t *testing.T, target string, refuse bool) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				b := make([]byte, 3)
				if _, err := io.ReadFull(c, b); err != nil {
					return
				}
				if refuse {
					_, _ = c.Write([]byte{5, 0xff})
					return
				}
				_, _ = c.Write([]byte{5, 0})
				h := make([]byte, 5)
				if _, err := io.ReadFull(c, h); err != nil {
					return
				}
				rest := make([]byte, int(h[4])+2)
				if _, err := io.ReadFull(c, rest); err != nil {
					return
				}
				_ = binary.BigEndian.Uint16(rest[len(rest)-2:])
				up, err := net.Dial("tcp", target)
				if err != nil {
					_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer up.Close()
				_, _ = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 80})
				go func() { _, _ = io.Copy(up, c) }()
				_, _ = io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func TestOpenRouterSocks(t *testing.T) {
	f := newFake(t)
	o := f.client(t)
	o.URL = "https://openrouter.test:443/api/v1"
	o.Proxy = "socks5h://" + socks5(t, f.srv.Listener.Addr().String(), false)
	out, err := o.Call("s", "u", canon.Obj{}, "m", "low", "")
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := out.Get("answer"); string(canon.PyDumps(a, false)) != `{"overall": "Суть", "stages": []}` {
		t.Fatalf("через прокси: %v", out)
	}
	o.Proxy = "socks5h://" + socks5(t, f.srv.Listener.Addr().String(), true)
	if _, err := o.Call("s", "u", canon.Obj{}, "m", "low", ""); err == nil || err.Error() != "SOCKS-прокси не пустил" {
		t.Fatalf("отказ прокси: %v", err)
	}
}
