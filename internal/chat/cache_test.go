// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCacheBreakpoint(t *testing.T) {
	big := strings.Repeat("слово ", 1000)
	raw := func(v map[string]any) json.RawMessage { b, _ := json.Marshal(v); return b }
	// вопрос последний: метка на вопросе, последняя строка – отдельным блоком
	msgs := []json.RawMessage{raw(map[string]any{"role": "system", "content": big}),
		raw(map[string]any{"role": "user", "content": "строка один\nстрока два"})}
	out := withCacheBreakpoint(msgs)
	var m struct {
		Content []map[string]any `json:"content"`
	}
	if err := json.Unmarshal(out[1], &m); err != nil || len(m.Content) != 2 || m.Content[0]["cache_control"] == nil ||
		m.Content[0]["text"] != "строка один\n" || m.Content[1]["text"] != "строка два" {
		t.Fatalf("последний user: %s", out[1])
	}
	if string(msgs[1]) == string(out[1]) {
		t.Fatal("исходный срез изменён или метки нет")
	}
	// за вопросом – ответы инструментов: метка на вопросе, без отделения хвоста
	msgs = append(msgs, raw(map[string]any{"role": "assistant", "content": ""}),
		raw(map[string]any{"role": "tool", "tool_call_id": "1", "content": "ответ"}))
	out = withCacheBreakpoint(msgs)
	if err := json.Unmarshal(out[1], &m); err != nil || len(m.Content) != 1 || m.Content[0]["cache_control"] == nil {
		t.Fatalf("user с продолжением: %s", out[1])
	}
	// короткий запрос – без метки
	short := []json.RawMessage{raw(map[string]any{"role": "system", "content": "кратко"}),
		raw(map[string]any{"role": "user", "content": "вопрос"})}
	if out := withCacheBreakpoint(short); string(out[1]) != string(short[1]) {
		t.Fatalf("короткий: %s", out[1])
	}
}
