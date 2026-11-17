// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check, base.Ext) Отчёт и сценарий целиком – в engine sls, когда машина занята. check serve
// (ENGINE_OFFLOAD_PACKS – файл {конфигурация: коммит её пакета в engine sls}, его ведёт сборщик пакетов и check serve
// перечитывает при смене; ENGINE_OFFLOAD_URL – адрес /check engine sls для запросов целиком, по умолчанию – первый адрес
// раздачи ENGINE_SHARD_URL; токен – ENGINE_SHARD_TOKEN_FILE) перед прогоном смотрит, свободна ли машина: идёт другая
// проверка или сценарий, или свободных ядер меньше ENGINE_OFFLOAD_FREE (2; по /proc/stat за 10 с – грузят и чужие
// сервисы) – запрос уходит в engine sls тем же POST /check с offload {graph} (значения опций и профиль продукта у
// графа, как помощнику раздачи) на коммите графа; пакет на другом коммите – прогон здесь, без запроса. Порог heavy – ENGINE_SHARD_MIN (или меньший порог вызывающего): тяжёлый отчёт engine sls
// не собирает, а сообщает сразу, и отчёт собирается здесь в очереди (два прогона в процессе – двойная память под
// MemoryMax юнита), но волны – помощникам (check_shard.go). Не ответил, ответ не 200 (пакет на другом коммите, предел
// облака) – как без него: прогон здесь, в очереди. Свободна машина – всё здесь, как прежде, и раздача волн тоже не идёт.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// checkOffload – (engine sls) весь отчёт сборщика: graph – значения опций и профиль продукта у его графа.
type checkOffload struct {
	Graph json.RawMessage `json:"graph"`
	fo    *source.FOValues
	prof  any
}

// offloadConf – что и когда уходит в engine sls: packs – конфигурации с пакетом и его коммит; url – адрес запросов
// целиком; free – свободных ядер меньше – машина занята; cpu – свободные ядра машины.
type offloadConf struct {
	packs *offloadPacks
	url   string
	free  float64
	cpu   *cpuFree
}

// newOffloadConf – из окружения (ENGINE_OFFLOAD_PACKS, ENGINE_OFFLOAD_URL, ENGINE_OFFLOAD_FREE); без файла пакетов или
// без адреса engine sls – nil.
func newOffloadConf(shard *shardConf) *offloadConf {
	path := os.Getenv("ENGINE_OFFLOAD_PACKS")
	if path == "" || shard == nil {
		return nil
	}
	c := &offloadConf{packs: &offloadPacks{path: path}, url: envOr("ENGINE_OFFLOAD_URL", shard.urls[0]), free: 2,
		cpu: newCPUFree("/proc/stat", 2*time.Second, 5)}
	if f, err := strconv.ParseFloat(os.Getenv("ENGINE_OFFLOAD_FREE"), 64); err == nil {
		c.free = f
	}
	return c
}

// offloadPacks – файл {конфигурация: коммит пакета}: перечитывается, когда сменились время или размер; не прочитан –
// прежний список (нет файла – пусто).
type offloadPacks struct {
	mu   sync.Mutex
	path string
	mod  time.Time
	size int64
	sha  map[string]string
}

// get – конфигурации с пакетом и коммит пакета.
func (p *offloadPacks) get() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, err := os.Stat(p.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("check: пакеты engine sls %s: %v", p.path, err)
		}
		p.sha, p.mod, p.size = nil, time.Time{}, 0
		return p.sha
	}
	if st.ModTime().Equal(p.mod) && st.Size() == p.size {
		return p.sha
	}
	b, err := os.ReadFile(p.path)
	var sha map[string]string
	if err == nil {
		err = json.Unmarshal(b, &sha)
	}
	if err != nil {
		log.Printf("check: пакеты engine sls %s не прочитаны, прежние: %v", p.path, err)
		return p.sha
	}
	p.sha, p.mod, p.size = sha, st.ModTime(), st.Size()
	return p.sha
}

// busy – машина занята: идёт проверка или сценарий, или свободных ядер меньше порога; why – чем.
func (s *checkServer) busy() (bool, string) {
	switch f := s.off.cpu.free(); {
	case len(s.parallel) >= cap(s.parallel):
		return true, fmt.Sprintf("проверок %d из %d", len(s.parallel), cap(s.parallel))
	case s.mcp != nil && len(s.mcp.scen) >= cap(s.mcp.scen):
		return true, fmt.Sprintf("сценариев %d из %d", len(s.mcp.scen), cap(s.mcp.scen))
	case f < s.off.free:
		return true, fmt.Sprintf("свободных ядер %.1f", f)
	}
	return false, ""
}

// offloadReply – ответ engine sls на весь запрос: raw – тело (тот же JSON, что у check serve), what и markdown – из
// него; here – отчёт тяжёлый: собирать здесь в очереди, раздавая волны.
type offloadReply struct {
	raw            []byte
	what, markdown string
	here           bool
}

// offload – запрос q – в engine sls, если машина занята; nil – прогон здесь, как прежде.
func (s *checkServer) offload(q *checkRequest) *offloadReply {
	why, ok := s.offloadable(q)
	if !ok {
		return nil
	}
	return s.offloadRun(q, why)
}

// offloadable – запрос q уходит в engine sls: у его конфигурации есть пакет, а машина занята (why – чем); тогда и волны
// его тяжёлого отчёта – помощникам (extShard).
func (s *checkServer) offloadable(q *checkRequest) (string, bool) {
	if !base.Ext || s.off == nil || s.sls != nil || q.cfg || q.Shard != nil {
		return "", false
	}
	if _, ok := s.off.packs.get()[q.RepositoryID]; !ok {
		return "", false
	}
	busy, why := s.busy()
	q.busy = busy
	return why, busy
}

// offloadRun – запрос q – в engine sls; nil – не вышло (прогон здесь).
func (s *checkServer) offloadRun(q *checkRequest, why string) *offloadReply {
	t0 := time.Now()
	o, err := s.offloadSend(q)
	switch {
	case err != nil:
		log.Printf("check: занято (%s), %s %s в engine sls не вышло – здесь: %v", why, q.RepositoryID, q.Base, err)
		return nil
	case o.here:
		log.Printf("check: занято (%s), %s %s – тяжёлый: здесь в очереди, волны – помощникам", why, q.RepositoryID,
			q.Base)
	default:
		log.Printf("check: занято (%s), %s %s – в engine sls за %.1f с", why, q.RepositoryID, q.Base,
			time.Since(t0).Seconds())
	}
	return o
}

// offloadSend – весь запрос q engine sls: на коммите графа, с его значениями опций и профилем; пакет на другом
// коммите – ошибка без запроса.
func (s *checkServer) offloadSend(q *checkRequest) (*offloadReply, error) {
	s.running.RLock()
	graph, err := s.open(q.RepositoryID, q.Commit, false)
	var body map[string]json.RawMessage
	if err == nil {
		if want := s.off.packs.get()[q.RepositoryID]; want != graph.Sha {
			err = fmt.Errorf("пакет на коммите %.12s, граф – на %.12s", want, graph.Sha)
		} else {
			body, err = shardBody(q, graph)
		}
	}
	s.running.RUnlock()
	if err != nil {
		return nil, err
	}
	return s.shard.offload(s.off.url, body, q.Heavy)
}

// offload – запрос сборщика body (shardBody) с порогом вызывающего heavy (0 – нет) – engine sls по адресу url; порог
// heavy в engine sls – порог раздачи (или меньший heavy). Тяжёлый сверх heavy – ответ вызывающему, как у check serve;
// сверх порога раздачи – here.
func (c *shardConf) offload(url string, body map[string]json.RawMessage, heavy int) (*offloadReply, error) {
	probe := c.min
	if heavy > 0 {
		probe = min(probe, heavy)
	}
	m := make(map[string]json.RawMessage, len(body)+1)
	for k, v := range body {
		m[k] = v
	}
	m["heavy"], _ = json.Marshal(probe)
	m["offload"], _ = json.Marshal(map[string]json.RawMessage{"graph": body["graph"]})
	delete(m, "graph")
	code, b, _, err := c.send(url, m)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %.300s", code, b)
	}
	return offloadParse(b, heavy)
}

// offloadParse – ответ engine sls b на весь запрос с порогом вызывающего heavy (0 – нет).
func offloadParse(b []byte, heavy int) (*offloadReply, error) {
	var r struct {
		What     *string `json:"what"`
		Markdown *string `json:"markdown"`
		Heavy    *struct {
			Contexts int `json:"contexts"`
		} `json:"heavy"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	switch {
	case r.Heavy != nil && heavy > 0 && r.Heavy.Contexts > heavy:
		return &offloadReply{raw: b}, nil
	case r.Heavy != nil:
		return &offloadReply{here: true}, nil
	case r.What == nil || r.Markdown == nil:
		return nil, fmt.Errorf("ответ без what и markdown: %.300s", b)
	}
	return &offloadReply{raw: b, what: *r.What, markdown: *r.Markdown}, nil
}

// cpuFree – свободные ядра машины по /proc/stat: замер раз в every, среднее за последние n.
type cpuFree struct {
	mu    sync.Mutex
	path  string
	ncpu  int
	last  [2]uint64 // простой и всё время всех ядер в прошлом замере
	idle  []float64 // доля простоя в последних замерах
	n     int
	ready bool
}

// newCPUFree – замер запущен (файла нет – машина всегда свободна).
func newCPUFree(path string, every time.Duration, n int) *cpuFree {
	c := &cpuFree{path: path, ncpu: runtime.NumCPU(), n: n}
	if c.sample() {
		go func() {
			for range time.Tick(every) {
				c.sample()
			}
		}()
	}
	return c
}

// sample – замер; false – /proc/stat не прочитан.
func (c *cpuFree) sample() bool {
	b, err := os.ReadFile(c.path)
	if err != nil {
		return false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	idle, total, ok := cpuTimes(line)
	if !ok {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready && total > c.last[1] {
		c.idle = append(c.idle, float64(idle-c.last[0])/float64(total-c.last[1]))
		if len(c.idle) > c.n {
			c.idle = c.idle[1:]
		}
	}
	c.last, c.ready = [2]uint64{idle, total}, true
	return true
}

// free – свободных ядер в среднем за последние замеры; замеров нет – бесконечно много.
func (c *cpuFree) free() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.idle) == 0 {
		return math.Inf(1)
	}
	var sum float64
	for _, x := range c.idle {
		sum += x
	}
	return sum / float64(len(c.idle)) * float64(c.ncpu)
}

// cpuTimes – строка «cpu ...» /proc/stat: простой (idle + iowait) и всё время; ok – разобрана.
func cpuTimes(line string) (idle, total uint64, ok bool) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	for i, x := range f[1:] {
		v, err := strconv.ParseUint(x, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		if i >= 8 { // guest и guest_nice уже входят в user и nice
			break
		}
		total += v
		if i == 3 || i == 4 {
			idle += v
		}
	}
	return idle, total, true
}
