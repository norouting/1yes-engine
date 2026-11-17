// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/source.py
package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// CallFunc – запрос к сервису: (код, тело) или *SourceError (нет связи, не дождался прогрева).
type CallFunc func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error)

// Таймауты и повторы по умолчанию (_call Python): 60 с, 30 повторов ответа 202.
const (
	DefaultTimeout = 60 * time.Second
	DefaultRetries = 30
)

// HTTPClient – клиент запросов; переадресация – как у urllib: POST по 307/308 не повторяется, петля (тот же адрес в
// 4-й раз или 10 разных) – ответ переадресации как есть (HTTPError).
var HTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		r := req.Response
		if r != nil && r.Request != nil && r.Request.Method != http.MethodGet && r.Request.Method != http.MethodHead &&
			(r.StatusCode == 307 || r.StatusCode == 308) {
			return http.ErrUseLastResponse
		}
		seen, same := map[string]bool{}, 0
		for _, v := range via[1:] {
			seen[v.URL.String()] = true
			if v.URL.String() == req.URL.String() {
				same++
			}
		}
		if same >= 4 || len(seen) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

// RetryWait – пауза перед повтором ответа 202 «кеш прогревается» (тесты укорачивают).
var RetryWait = time.Second

// Call – _call: → (код, тело). Ответ 202 «кеш прогревается» у templatize повторяется. Таймаут – на каждое ожидание
// сети (как таймаут сокета urllib), а не на весь запрос.
func Call(method, rawURL string, body any, timeout time.Duration, retries int) (int, []byte, error) {
	var data []byte
	if body != nil {
		data = canon.PyDumps(body, false)
	}
	base := strings.SplitN(rawURL, "?", 2)[0]
	for range retries {
		status, payload, err := do(method, rawURL, data, timeout)
		if py.TypeOf(err) == "IncompleteRead" { // http.client: не OSError – мимо SourceError
			return 0, nil, err
		}
		if err != nil {
			Failures.Add(1)
			return 0, nil, srcErr("сервис недоступен: %s (%s)", base, err.Error())
		}
		if status >= 500 {
			Failures.Add(1)
		}
		if status != 202 {
			return status, payload, nil
		}
		time.Sleep(RetryWait)
	}
	return 0, nil, srcErr("сервис не дождался прогрева кеша: %s", base)
}

// idle – таймаут простоя: отменяет запрос, если сеть молчит дольше timeout.
type idle struct {
	r     io.Reader
	t     *time.Timer
	limit time.Duration
}

func (x *idle) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	if n > 0 {
		x.t.Reset(x.limit)
	}
	return n, err
}

// do – один запрос, как urlopen: ошибка до отправки запроса целиком (соединение, запись) – URLError
// «<urlopen error ...>», после – исключение сокета как есть («timed out»).
func do(method, rawURL string, data []byte, timeout time.Duration) (int, []byte, error) {
	var wrote atomic.Bool
	ctx, cancel := context.WithCancel(httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	}))
	defer cancel()
	var timedOut atomic.Bool
	timer := time.AfterFunc(timeout, func() { timedOut.Store(true); cancel() })
	defer timer.Stop()
	var rd io.Reader
	if data != nil {
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rd)
	if err != nil {
		return 0, nil, urlError(err, false, false)
	}
	req.Header.Set("Accept-Encoding", "identity")
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return 0, nil, urlError(err, timedOut.Load(), wrote.Load())
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(&idle{resp.Body, timer, timeout})
	if errors.Is(err, io.ErrUnexpectedEOF) && !timedOut.Load() {
		return 0, nil, py.Raise("IncompleteRead", "IncompleteRead(%d bytes read)", len(payload))
	}
	if err != nil {
		return 0, nil, urlError(err, timedOut.Load(), true)
	}
	return resp.StatusCode, payload, nil
}

// urlError – текст ошибки связи, как str() исключения urllib: до отправки запроса – «<urlopen error ...>», после –
// исключение сокета: «timed out», «Remote end closed connection without response», «[Errno N] ...».
func urlError(err error, timedOut, wrote bool) error {
	var text string
	var ne net.Error
	var en syscall.Errno
	var dns *net.DNSError
	switch {
	case timedOut || errors.As(err, &ne) && ne.Timeout():
		text = "timed out"
	case errors.As(err, &en):
		text = "[Errno " + itoa(int(en)) + "] " + errnoText(en)
	case wrote && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)):
		text = "Remote end closed connection without response"
	case errors.As(err, &dns):
		text = dns.Err
	default:
		text = err.Error()
	}
	if wrote {
		return errors.New(text)
	}
	return errors.New("<urlopen error " + text + ">")
}

func errnoText(en syscall.Errno) string {
	s := en.Error()
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// PyJSON – _json для инструментов (flows/patch): JSON ответа или {"error": первые 300 байт текстом}.
func PyJSON(payload []byte) any { return pyJSON(payload) }

// pyJSON – _json: JSON ответа (значение canon) или {"error": первые 300 байт текстом}.
func pyJSON(payload []byte) any {
	if v, err := canon.ParsePy(string(payload)); err == nil {
		return v
	}
	return canon.O("error", decodeReplace(payload[:min(len(payload), 300)]))
}

// decodeReplace – bytes.decode("utf-8", "replace"): каждая неправильная последовательность (наибольшая
// допустимая часть) – один U+FFFD.
func decodeReplace(b []byte) string {
	var out strings.Builder
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			out.WriteByte(c)
			i++
			continue
		}
		n, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			n = 1
		case c == 0xE0:
			n, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC || c == 0xEE || c == 0xEF:
			n = 2
		case c == 0xED:
			n, hi = 2, 0x9F
		case c == 0xF0:
			n, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			n = 3
		case c == 0xF4:
			n, hi = 3, 0x8F
		}
		j := i + 1
		for k := 0; k < n && j < len(b); k++ {
			l, h := byte(0x80), byte(0xBF)
			if k == 0 {
				l, h = lo, hi
			}
			if b[j] < l || b[j] > h {
				break
			}
			j++
		}
		if n > 0 && j == i+1+n {
			out.Write(b[i:j])
		} else {
			out.WriteString("\uFFFD")
		}
		i = j
	}
	return out.String()
}

// typeName – type(x).__name__ значения JSON.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case string:
		return "str"
	case int, int64:
		return "int"
	case float64:
		return "float"
	case canon.Obj:
		return "dict"
	case []any:
		return "list"
	}
	return "object"
}

// get – v.get(k) у словаря JSON: (значение или nil, есть ли); не словарь – AttributeError.
func get(v any, k string) (any, bool, error) {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, false, py.Raise("AttributeError", "'%s' object has no attribute 'get'", typeName(v))
	}
	x, ok := o.Get(k)
	return x, ok, nil
}

// item – v[k] у словаря JSON: нет ключа – KeyError, не словарь – TypeError.
func item(v any, k string) (any, error) {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "'%s' object is not subscriptable", typeName(v))
	}
	x, ok := o.Get(k)
	if !ok {
		return nil, py.Raise("KeyError", "%s", py.ReprStr(k))
	}
	return x, nil
}

// truthy – bool(v) Python.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case canon.Obj:
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return true
}

// pyEq – a == b для значений JSON (1 == 1.0 == True).
func pyEq(a, b any) bool {
	num := func(v any) (float64, bool) {
		switch x := v.(type) {
		case bool:
			if x {
				return 1, true
			}
			return 0, true
		case int64:
			return float64(x), true
		case int:
			return float64(x), true
		case float64:
			return x, true
		}
		return 0, false
	}
	if x, ok := num(a); ok {
		y, ok := num(b)
		return ok && x == y
	}
	return string(canon.Encode(a)) == string(canon.Encode(b))
}

// quote – urllib.parse.quote(s) (safe="/").
func quote(s string) string {
	const hexd = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexd[c>>4])
			b.WriteByte(hexd[c&15])
		}
	}
	return b.String()
}

// CodeSearch – буквальный поиск по файлам конфигурации на коммите графа (templatize → bsl-code-distributor).
func CodeSearch(repositoryID, query, pathGlob string, offset, limit int) (canon.Obj, error) {
	return codeSearch(Call, repositoryID, query, pathGlob, offset, limit)
}

func codeSearch(call CallFunc, repositoryID, query, pathGlob string, offset, limit int) (canon.Obj, error) {
	status, payload, err := call("POST", Templatize+"/code-search", canon.O(
		"repository_id", repositoryID, "query", query, "path_glob", pathGlob,
		"offset", offset, "limit", limit, "case_sensitive", true), DefaultTimeout, DefaultRetries)
	if err != nil {
		return nil, err
	}
	data := pyJSON(payload)
	if status == 404 {
		return nil, srcErr("репозиторий «%s» не зарегистрирован в продукте (repo-config TEST)", repositoryID)
	}
	e, _, gerr := get(data, "error")
	if status != 200 || gerr == nil && truthy(e) {
		if gerr != nil {
			return nil, gerr
		}
		shown := e
		if !truthy(e) {
			shown = data
		}
		return nil, srcErr("поиск по коду «%s» в %s: HTTP %d – %s", query, pathGlob, status, canon.PyStr(shown))
	}
	if gerr != nil {
		return nil, gerr
	}
	return data.(canon.Obj), nil
}

// Pmap – _pmap для слоёв над ядром (bi, viz).
func Pmap[T, R any](items []T, fn func(T) (R, error)) ([]R, error) { return pmap(items, fn) }

// pmap – _pmap: fn на всех входах в Workers потоков, результаты – в порядке входов; ошибка – первая по порядку
// (остальные входы всё равно исполнены, как у ThreadPoolExecutor.map). Один вход и меньше – по порядку, до первой
// ошибки.
func pmap[T, R any](items []T, fn func(T) (R, error)) ([]R, error) {
	out := make([]R, len(items))
	if len(items) <= 1 {
		for i, x := range items {
			r, err := fn(x)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	}
	errs := make([]error, len(items))
	next := make(chan int)
	done := make(chan struct{})
	for range min(Workers, len(items)) {
		go func() {
			for i := range next {
				out[i], errs[i] = fn(items[i])
			}
			done <- struct{}{}
		}()
	}
	for i := range items {
		next <- i
	}
	close(next)
	for range min(Workers, len(items)) {
		<-done
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// osErr – ошибка ОС как исключение Python (FileNotFoundError, PermissionError, IsADirectoryError, OSError).
func osErr(err error) error {
	if err == nil {
		return nil
	}
	typ := "OSError"
	switch {
	case errors.Is(err, os.ErrNotExist):
		typ = "FileNotFoundError"
	case errors.Is(err, os.ErrPermission):
		typ = "PermissionError"
	case errors.Is(err, syscall.EISDIR):
		typ = "IsADirectoryError"
	case errors.Is(err, syscall.ENOTDIR):
		typ = "NotADirectoryError"
	}
	return &py.Exc{Type: typ, Msg: err.Error()}
}

func decodeRune(s string) (rune, int) { return utf8.DecodeRuneInString(s) }
