// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check, base.Ext) Раздача тяжёлого отчёта по экземплярам исполнителя (flows.ExtShard). Сборщик –
// check serve с ENGINE_SHARD_URL: у отчёта по правке контекстов прогонов вне формы больше ENGINE_SHARD_MIN (30) – обе
// волны прогонов уходят помощникам: тот же запрос POST /check с shard {part, of, wave, key, specs, graph}; тело и ответ
// – gzip (предел запроса и ответа Serverless Containers – 3,5 МБ). Помощник – engine sls serve (пакет конфигурации на
// коммите графа сборщика) или другой check serve: считает места сам, прогоняет долю сценариев волны и отвечает
// {"shard": {"got", "cost", "side", "inputs"}}. Значения функциональных опций и профиль конфигурации продукта
// помощник берёт у сборщика (graph): у engine sls графа нет, а у графа они меняются без смены коммита. Помощник не
// ответил или ответ не тот – волну сборщик считает сам: отчёт тот же, только дольше.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
)

// checkShard – запрос помощнику: доля part из of сценариев волны wave; key – ключ первой волны сборщика; specs –
// сценарии второй волны ([[до, после], ...]); graph – значения опций и профиль продукта у графа сборщика.
type checkShard struct {
	Part  int             `json:"part"`
	Of    int             `json:"of"`
	Wave  int             `json:"wave"`
	Key   string          `json:"key"`
	Specs json.RawMessage `json:"specs,omitempty"`
	Graph json.RawMessage `json:"graph"`
	specs [][2]flows.Spec
	fo    *source.FOValues
	prof  any
}

// checkShardDone – итог доли помощника (flows.ExtShard.Out): отчёт обрывается им, ответ – {"shard": ...}.
type checkShardDone struct {
	got  []canon.Obj
	cost []float64
	side canon.Obj
}

func (*checkShardDone) Error() string { return "доля раздачи отчёта прогнана" }

// shardSpec – разбор shard запроса; msg – отказ.
func shardSpec(q *checkRequest) string {
	sh := q.Shard
	sh.specs = nil
	if sh.Of < 1 || sh.Part < 0 || sh.Part >= sh.Of || (sh.Wave != 1 && sh.Wave != 2) || sh.Key == "" {
		return "shard: part < of, wave 1 или 2, key"
	}
	if sh.Wave == 2 {
		v, err := canon.Parse(sh.Specs)
		xs, ok := v.([]any)
		if err != nil || !ok {
			return "shard.specs: ожидается [[сценарий до, после], ...]"
		}
		for _, x := range xs {
			p, ok := x.([]any)
			if !ok || len(p) != 2 {
				return "shard.specs: ожидается [[сценарий до, после], ...]"
			}
			a, ok1 := p[0].(canon.Obj)
			b, ok2 := p[1].(canon.Obj)
			if !ok1 || !ok2 {
				return "shard.specs: сценарий – объект JSON"
			}
			sh.specs = append(sh.specs, [2]flows.Spec{a, b})
		}
	}
	var msg string
	sh.fo, sh.prof, msg = graphAnswers(sh.Graph, "shard.graph")
	return msg
}

// graphAnswers – значения опций и профиль конфигурации продукта у графа сборщика (raw – {"fo": {values, sources,
// notes}, "profile"}); msg – отказ (at – поле запроса).
func graphAnswers(raw json.RawMessage, at string) (fo *source.FOValues, prof any, msg string) {
	v, err := canon.Parse(raw)
	g, ok := v.(canon.Obj)
	if err != nil || !ok {
		return nil, nil, at + ": ожидается {\"fo\": {values, sources, notes}, \"profile\": ...}"
	}
	fv, _ := g.Get("fo")
	f, ok := fv.(canon.Obj)
	if !ok {
		return nil, nil, at + ".fo: ожидается {values, sources, notes}"
	}
	fo = &source.FOValues{Values: py.NewDict[string, any](), Sources: py.NewDict[string, any]()}
	for _, x := range []struct {
		key string
		to  *py.Dict[string, any]
	}{{"values", fo.Values}, {"sources", fo.Sources}} {
		v, _ := f.Get(x.key)
		o, ok := v.(canon.Obj)
		if !ok {
			return nil, nil, at + ".fo." + x.key + ": ожидается объект JSON"
		}
		for _, kv := range o {
			x.to.Set(kv.K, kv.V)
		}
	}
	notes, _ := f.Get("notes")
	ns, ok := notes.([]any)
	if !ok {
		return nil, nil, at + ".fo.notes: ожидается список строк"
	}
	for _, n := range ns {
		s, ok := n.(string)
		if !ok {
			return nil, nil, at + ".fo.notes: ожидается список строк"
		}
		fo.Notes = append(fo.Notes, s)
	}
	if prof, ok = g.Get("profile"); !ok {
		return nil, nil, at + ".profile: нет"
	}
	return fo, prof, ""
}

// part – помощник: flows.ExtShard доли запроса.
func (sh *checkShard) part() *flows.ExtShard {
	return &flows.ExtShard{Part: sh.Part, Of: sh.Of, Wave: sh.Wave, Key: sh.Key, Specs: sh.specs,
		Out: func(got []canon.Obj, cost []float64, side canon.Obj) error {
			return &checkShardDone{got, cost, side}
		}}
}

// shardReply – ответ помощника: итоги доли, цена, строки правки и входы базы, которых она не сказала (base_inputs).
func shardReply(w http.ResponseWriter, r *http.Request, done *checkShardDone, inputs *baseInputs, took float64) {
	got := make([]any, len(done.got))
	for i, g := range done.got {
		got[i] = g
	}
	cost := make([]any, len(done.cost))
	for i, c := range done.cost {
		cost[i] = c
	}
	out := canon.O("got", got, "cost", cost, "side", done.side)
	if inputs != nil {
		if b := inputs.reply(); b != nil {
			out = append(out, canon.KV{K: "inputs", V: b})
		}
	}
	body := canon.PyDumps(canon.O("shard", out, "took", took), false)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		z := gzip.NewWriter(w)
		_, _ = z.Write(body)
		_ = z.Close()
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// extShard – раздача отчёта запроса q: помощник – его доля; сборщик – если помощники есть, а отчёт можно собрать у
// них: конфигурация – граф на его коммите (не репо /cfg/*), допущений нет (их итог – по всем прогонам); с отдачей
// запросов в engine sls (check_offload.go) – только когда машина была занята; иначе nil.
func (s *checkServer) extShard(q *checkRequest, graph *source.Repo) *flows.ExtShard {
	switch {
	case !base.Ext:
		return nil
	case q.Shard != nil:
		return q.Shard.part()
	case s.shard == nil || s.sls != nil || q.cfg || len(q.Assume) > 0 || (s.off != nil && !q.busy) ||
		(q.Commit != "" && !strings.HasPrefix(graph.Sha, q.Commit)):
		return nil
	}
	return s.shard.ext(q, graph)
}

// shardConf – сборщик: помощники (адреса POST /check; доля part – адрес part % len), сколько долей, порог контекстов,
// файл токена помощников (Authorization: Bearer – IAM облака, его обновляет таймер машины сборщика).
type shardConf struct {
	urls   []string
	of     int
	min    int
	token  string
	client *http.Client
}

// newShardConf – из окружения: ENGINE_SHARD_URL (адреса через запятую), ENGINE_SHARD_OF (долей, по умолчанию – число
// адресов), ENGINE_SHARD_MIN, ENGINE_SHARD_TOKEN_FILE; нет адреса – nil (раздачи нет).
func newShardConf() *shardConf {
	u := os.Getenv("ENGINE_SHARD_URL")
	if u == "" {
		return nil
	}
	urls := strings.Split(u, ",")
	return &shardConf{urls: urls, of: max(envInt("ENGINE_SHARD_OF", len(urls)), 1), min: envInt("ENGINE_SHARD_MIN", 30),
		token: os.Getenv("ENGINE_SHARD_TOKEN_FILE"), client: &http.Client{Timeout: 20 * time.Minute}}
}

// ext – сборщик запроса q: graph – Repo графа до профиля базы (его значения опций и профиль – помощникам), sha – его
// коммит.
func (c *shardConf) ext(q *checkRequest, graph *source.Repo) *flows.ExtShard {
	var once sync.Once
	var body map[string]json.RawMessage
	var err error
	return &flows.ExtShard{Min: c.min, Run: func(key string, wave int, specs [][2]flows.Spec) ([]canon.Obj, []float64,
		[]canon.Obj, error) {
		once.Do(func() { body, err = shardBody(q, graph) })
		if err != nil {
			log.Printf("check: раздача не собрана: %v", err)
			return nil, nil, nil, err
		}
		got, cost, sides, err := c.wave(q, body, key, wave, specs)
		if err != nil {
			log.Printf("check: волна %d – у помощников не вышла, считаю сам: %v", wave, err)
		}
		return got, cost, sides, err
	}}
}

// shardBody – тело запроса помощнику без shard: запрос q (без порога heavy и пустых полей) на коммите графа сборщика.
func shardBody(q *checkRequest, graph *source.Repo) (map[string]json.RawMessage, error) {
	b, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for k, v := range m {
		if string(v) == "null" {
			delete(m, k)
		}
	}
	delete(m, "heavy")
	if m["commit"], err = json.Marshal(graph.Sha); err != nil {
		return nil, err
	}
	if m["graph"], err = graphJSON(graph); err != nil {
		return nil, err
	}
	return m, nil
}

// graphJSON – значения опций и профиль конфигурации продукта у графа сборщика (разбирает graphAnswers).
func graphJSON(graph *source.Repo) (json.RawMessage, error) {
	fo, err := graph.FOValues()
	if err != nil {
		return nil, err
	}
	dict := func(d *py.Dict[string, any]) canon.Obj {
		o := canon.Obj{}
		for k, v := range d.All() {
			o = append(o, canon.KV{K: k, V: v})
		}
		return o
	}
	notes := make([]any, len(fo.Notes))
	for i, n := range fo.Notes {
		notes[i] = n
	}
	return canon.PyDumps(canon.O("fo", canon.O("values", dict(fo.Values), "sources", dict(fo.Sources),
		"notes", notes), "profile", graph.Profile()), false), nil
}

// wave – волна у помощников: доли разом, итоги – по порядку сценариев (сценарий i – у доли i % of).
func (c *shardConf) wave(q *checkRequest, body map[string]json.RawMessage, key string, wave int,
	specs [][2]flows.Spec) ([]canon.Obj, []float64, []canon.Obj, error) {
	t0 := time.Now()
	var raw json.RawMessage
	if wave == 2 {
		xs := make([]any, len(specs))
		for i, s := range specs {
			xs[i] = []any{s[0], s[1]}
		}
		raw = canon.PyDumps(xs, false)
	}
	type part struct {
		got    []any
		cost   []any
		side   canon.Obj
		inputs canon.Obj
		took   float64
		size   [2]int
		err    error
	}
	parts := make([]part, c.of)
	var wg sync.WaitGroup
	for p := range c.of {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := &parts[p]
			x.got, x.cost, x.side, x.inputs, x.took, x.size, x.err = c.post(c.urls[p%len(c.urls)], body,
				checkShard{Part: p, Of: c.of, Wave: wave, Key: key, Specs: raw})
		}()
	}
	wg.Wait()
	got, cost := make([]canon.Obj, len(specs)), make([]float64, len(specs))
	var sides []canon.Obj
	var sent, recv int
	var slow float64
	for p, x := range parts {
		if x.err != nil {
			return nil, nil, nil, fmt.Errorf("доля %d: %w", p, x.err)
		}
		n := 0
		for i := p; i < len(specs); i += c.of {
			if n >= len(x.got) || n >= len(x.cost) {
				return nil, nil, nil, fmt.Errorf("доля %d: итогов %d, а сценариев больше", p, len(x.got))
			}
			o, ok := x.got[n].(canon.Obj)
			f, okf := x.cost[n].(float64)
			if !ok || !okf {
				return nil, nil, nil, fmt.Errorf("доля %d: итог %d – не объект или цена не число", p, n)
			}
			got[i], cost[i] = o, f
			n++
		}
		if n != len(x.got) {
			return nil, nil, nil, fmt.Errorf("доля %d: итогов %d, сценариев %d", p, len(x.got), n)
		}
		sides = append(sides, x.side)
		sent, recv, slow = sent+x.size[0], recv+x.size[1], max(slow, x.took)
	}
	if q.inputs != nil { // входы базы, которые прочитали прогоны помощников, – в ответ base_inputs сборщика
		for _, x := range parts {
			q.inputs.add(x.inputs)
		}
	}
	log.Printf("check: волна %d – %d сценариев у %d помощников за %.1f с (дольше всех считал %.1f с), запросы %d КБ, "+
		"ответы %d КБ (сжатые)", wave, len(specs), c.of, time.Since(t0).Seconds(), slow, sent>>10, recv>>10)
	return got, cost, sides, nil
}

// send – запрос m экземпляру url: код и тело ответа (распакованное), размер запроса и ответа (сжатых).
func (c *shardConf) send(url string, m map[string]json.RawMessage) (code int, b []byte, size [2]int, err error) {
	plain, err := json.Marshal(m)
	if err != nil {
		return
	}
	var zb bytes.Buffer
	z := gzip.NewWriter(&zb)
	_, _ = z.Write(plain)
	_ = z.Close()
	size[0] = zb.Len()
	req, err := http.NewRequest(http.MethodPost, url, &zb)
	if err != nil {
		return
	}
	// не application/json: Serverless Containers такое тело читает текстом и портит сжатые байты («gzip: invalid header»
	// у помощника, проба 10.11)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Accept-Encoding", "gzip") // сам: размер ответа – сжатый, как его меряет облако
	// метка сборки: engine sls другой сборки отвечает 409 (slsSameBuild) – прогон здесь
	if buildCommit != "" {
		req.Header.Set(slsBuildHeader, buildCommit)
	}
	if c.token != "" {
		t, e := os.ReadFile(c.token)
		if e != nil {
			err = e
			return
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(t)))
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if b, err = io.ReadAll(resp.Body); err != nil {
		return
	}
	size[1], code = len(b), resp.StatusCode
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, e := gzip.NewReader(bytes.NewReader(b))
		if e != nil {
			err = e
			return
		}
		b, err = io.ReadAll(zr)
	}
	return
}

// post – доля помощнику: итоги, цена, строки правки, входы базы, его время, размер запроса и ответа (сжатых).
func (c *shardConf) post(url string, body map[string]json.RawMessage, sh checkShard) (got, cost []any, side,
	inputs canon.Obj, took float64, size [2]int, err error) {
	m := make(map[string]json.RawMessage, len(body)+1)
	for k, v := range body {
		m[k] = v
	}
	sh.Graph = body["graph"]
	delete(m, "graph")
	if m["shard"], err = json.Marshal(sh); err != nil {
		return
	}
	code, b, size, err := c.send(url, m)
	if err != nil {
		return
	}
	if code != http.StatusOK {
		err = fmt.Errorf("HTTP %d: %.300s", code, b)
		return
	}
	v, err := canon.Parse(b)
	if err != nil {
		return
	}
	o, _ := v.(canon.Obj)
	s, _ := o.Get("shard")
	so, ok := s.(canon.Obj)
	if !ok {
		err = errors.New("в ответе нет shard")
		return
	}
	g, _ := so.Get("got")
	cs, _ := so.Get("cost")
	sd, _ := so.Get("side")
	in, _ := so.Get("inputs")
	t, _ := o.Get("took")
	got, _ = g.([]any)
	cost, _ = cs.([]any)
	side, _ = sd.(canon.Obj)
	inputs, _ = in.(canon.Obj)
	took, _ = t.(float64)
	if got == nil || cost == nil || side == nil {
		err = errors.New("в ответе shard без got, cost или side")
	}
	return
}
