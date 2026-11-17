// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/flows"
)

// Разбор shard помощника: доля и волна, сценарии второй волны, значения опций и профиль графа сборщика.
func TestShardSpec(t *testing.T) {
	graph := json.RawMessage(`{"fo":{"values":{"А":true,"Б":false},"sources":{"А":"снимок"},"notes":["заметка"]},` +
		`"profile":{"session_parameters":{}}}`)
	q := &checkRequest{Shard: &checkShard{Part: 1, Of: 3, Wave: 2, Key: "k", Graph: graph,
		Specs: json.RawMessage(`[[{"base":"Документ.А"},{"base":"Документ.А","data":{}}]]`)}}
	if msg := shardSpec(q); msg != "" {
		t.Fatal(msg)
	}
	if msg := shardSpec(q); msg != "" || len(q.Shard.specs) != 1 { // повторный разбор (sls) – без дублей
		t.Fatalf("повторный разбор: %q, сценариев %d", msg, len(q.Shard.specs))
	}
	if v, _ := q.Shard.fo.Values.Get("Б"); v != false || len(q.Shard.fo.Notes) != 1 {
		t.Fatalf("значения опций сборщика: %v %v", v, q.Shard.fo.Notes)
	}
	if _, ok := q.Shard.prof.(canon.Obj); !ok {
		t.Fatalf("профиль сборщика: %v", q.Shard.prof)
	}
	for _, bad := range []*checkShard{
		{Part: 3, Of: 3, Wave: 1, Key: "k", Graph: graph},
		{Part: 0, Of: 3, Wave: 3, Key: "k", Graph: graph},
		{Part: 0, Of: 3, Wave: 1, Graph: graph},
		{Part: 0, Of: 3, Wave: 2, Key: "k", Graph: graph, Specs: json.RawMessage(`[[{"base":"А"}]]`)},
		{Part: 0, Of: 3, Wave: 1, Key: "k", Graph: json.RawMessage(`{"fo":{}}`)},
	} {
		if msg := shardSpec(&checkRequest{Shard: bad}); msg == "" {
			t.Errorf("принят неверный shard %+v", bad)
		}
	}
}

// Волна у помощников: доли разом, тело сжато, итоги – по порядку сценариев (сценарий i – у доли i % of), входы базы
// помощников – в ответ сборщика; доля не ответила – волна не принята.
func TestShardWave(t *testing.T) {
	var fail atomic.Int32
	fail.Store(-1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer секрет" || r.Header.Get("Content-Encoding") != "gzip" ||
			r.Header.Get("Content-Type") != "application/octet-stream" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(z)
		var q checkRequest
		dec := json.NewDecoder(strings.NewReader(string(b)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&q); err != nil || q.Shard == nil || q.Commit != "c" || q.Heavy != 0 {
			t.Errorf("запрос помощнику: %v %s", err, b)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if msg := shardSpec(&q); msg != "" {
			t.Error(msg)
		}
		if int32(q.Shard.Part) == fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var got []canon.Obj
		var cost []float64
		for i := q.Shard.Part; i < len(q.Shard.specs); i += q.Shard.Of {
			got, cost = append(got, canon.O("i", i)), append(cost, float64(i))
		}
		inputs := &baseInputs{consts: map[string]string{"к" + string(rune('а'+q.Shard.Part)): "К"}, sess: map[string]string{}}
		shardReply(w, r, &checkShardDone{got, cost, canon.O("lines", []any{[]any{}, []any{}})}, inputs, 1)
	}))
	defer srv.Close()
	tok := t.TempDir() + "/token"
	if err := os.WriteFile(tok, []byte("секрет\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &shardConf{urls: []string{srv.URL}, of: 3, token: tok, client: srv.Client()}
	q := &checkRequest{RepositoryID: "x", Base: "Документ.А", Heavy: 30,
		inputs: &baseInputs{consts: map[string]string{}, sess: map[string]string{}, known: map[string]bool{}}}
	body := map[string]json.RawMessage{"repository_id": json.RawMessage(`"x"`), "base": json.RawMessage(`"Документ.А"`),
		"commit": json.RawMessage(`"c"`), "graph": json.RawMessage(`{"fo":{"values":{},"sources":{},"notes":[]},"profile":{}}`)}
	specs := make([][2]flows.Spec, 7)
	for i := range specs {
		specs[i] = [2]flows.Spec{canon.O("n", i), canon.O("n", i)}
	}
	got, cost, sides, err := c.wave(q, body, "k", 2, specs)
	if err != nil {
		t.Fatal(err)
	}
	for i, g := range got {
		if v, _ := g.Get("i"); v != int64(i) || cost[i] != float64(i) {
			t.Fatalf("итог %d – %v, цена %v", i, v, cost[i])
		}
	}
	if len(sides) != 3 {
		t.Fatalf("строк правки помощников – %d", len(sides))
	}
	if r := q.inputs.reply(); r == nil || len(r[0].V.([]any)) != 1 {
		t.Fatalf("входы базы помощников: %v", r) // одно имя под тремя ключами в нижнем регистре – одно и то же
	}
	fail.Store(1)
	if _, _, _, err := c.wave(q, body, "k", 2, specs); err == nil {
		t.Fatal("доля не ответила, а волна принята")
	}
}
