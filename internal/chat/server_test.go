// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Вопрос без объекта страницы (продуктовый чат) проходит разбор запроса; неверный объект – 400. Предел суток исчерпан,
// поэтому дальше разбора запрос не идёт: 429 – признак, что разбор пройден.
func TestChatGeneralWithoutObject(t *testing.T) {
	s := &Server{Daily: 1, day: time.Now().Format("2006-01-02"), count: 1}
	for object, want := range map[string]int{"": http.StatusTooManyRequests, "Заказ": http.StatusBadRequest,
		"Документ.ЗаказКлиента": http.StatusTooManyRequests} {
		body := fmt.Sprintf(`{"repository_id":"erp26-vendor","object":%q,"question":"Какие табличные части?"}`, object)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("object=%q: код %d, ожидался %d: %s", object, rec.Code, want, rec.Body.String())
		}
	}
}

// Инструменты кода (Code) – только общему чату: чат страницы объекта их не получает.
func TestAgentForCodeOnlyGeneral(t *testing.T) {
	page, general := &Agent{}, &Agent{}
	s := &Server{Agent: page, General: general, Code: "grep"}
	if ag, env := s.agentFor(Request{Object: "Документ.ЗаказКлиента"}, nil); ag != page || env.Code != "" {
		t.Errorf("чат страницы: агент общего чата=%v, Code=%q", ag == general, env.Code)
	}
	if ag, env := s.agentFor(Request{}, nil); ag != general || env.Code != "grep" {
		t.Errorf("общий чат: агент общего чата=%v, Code=%q", ag == general, env.Code)
	}
}

// Чат страницы с Page – агент Page и инструменты кода общего чата.
func TestAgentForPage(t *testing.T) {
	fast, general, page := &Agent{}, &Agent{}, &Agent{}
	s := &Server{Agent: fast, General: general, Page: page, Code: "grep"}
	if ag, env := s.agentFor(Request{Object: "Документ.ЗаказКлиента"}, nil); ag != page || env.Code != "grep" {
		t.Errorf("чат страницы: агент Page=%v, Code=%q", ag == page, env.Code)
	}
	if ag, _ := s.agentFor(Request{}, nil); ag != general {
		t.Errorf("общий чат: не агент общего чата")
	}
}

// /ext/chat – только с токеном: без него и с чужим 401, с верным запрос идёт в чат (400 на пустой вопрос); без
// ExtToken ручки нет.
func TestExtChatToken(t *testing.T) {
	s := &Server{ExtToken: "секрет"}
	for auth, want := range map[string]int{"": http.StatusUnauthorized, "Bearer чужой": http.StatusUnauthorized,
		"секрет": http.StatusUnauthorized, "Bearer секрет": http.StatusBadRequest} {
		req := httptest.NewRequest(http.MethodPost, "/ext/chat", strings.NewReader(`{"question":""}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Authorization %q: код %d, ожидался %d", auth, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	(&Server{}).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ext/chat", strings.NewReader("{}")))
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("без ExtToken: код %d, ручки быть не должно", rec.Code)
	}
}
