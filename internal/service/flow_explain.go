// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_explain.py (brief: вызов модели краткого режима 1Yes.Flow и кеш ответа)
package service

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

// ExplainError – модель краткого режима не ответила или ответ не JSON (RuntimeError у Python: ручка – 500).
type ExplainError struct{ Msg string }

func (e *ExplainError) Error() string { return e.Msg }

// PyType – имя класса исключения Python.
func (e *ExplainError) PyType() string { return "ExplainError" }

var (
	llmGuard sync.Mutex
	llmLocks = map[string]*sync.Mutex{}
)

// lockOf – _lock: один вызов модели на подпись за раз (второй запрос того же ждёт первый).
func lockOf(key string) *sync.Mutex {
	llmGuard.Lock()
	defer llmGuard.Unlock()
	m := llmLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		llmLocks[key] = m
	}
	return m
}

func (s *Server) llm() *OpenRouter {
	if s.LLM != nil {
		return s.LLM
	}
	return DefaultOpenRouter()
}

// pySig – hashlib.sha1(json.dumps(parts, ensure_ascii=False)).hexdigest()[:n].
func pySig(parts []any, sortKeys bool, n int) string {
	h := sha1.Sum(canon.PyDumps(parts, sortKeys))
	return hex.EncodeToString(h[:])[:n]
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// cachedCall – with _lock(name): fresh – удалить ответ на диске; repo._cached(name, call).
func cachedCall(repo *source.Repo, name string, fresh bool, call func() (any, error)) canon.Obj {
	m := lockOf(name)
	m.Lock()
	defer m.Unlock()
	p := filepath.Join(repo.Cache, filepath.FromSlash(name))
	if fresh && fileExists(p) {
		throw(os.Remove(p))
	}
	raw, err := repo.Cached(name, call)
	throw(err)
	o, _ := raw.(canon.Obj)
	return o
}

// flowBrief – brief: краткий режим для слоя логики layer объекта ref: {overall, stages, model, took, cost}; fresh –
// вызвать модель заново (кеш перезаписывается); readyOnly – только готовый ответ (открытый экземпляр модель не зовёт).
func (s *Server) flowBrief(repo *source.Repo, ref string, layer viz.D, fresh, readyOnly bool) viz.D {
	if layer == nil || !viz.Truthy(viz.Get(layer, "diagram")) {
		py.Throw("ValueError", "у слоя нет диаграммы")
	}
	schema, err := viz.Build(repo, ref)
	throw(err)
	var system, user string
	var ctx viz.D
	throw(viz.Try(func() { system, user, ctx = viz.ModelInput(layer, schema) }))
	sig := pySig([]any{int64(viz.PromptVersion), config.FlowModel, config.FlowEffort, system, user}, false, 16)
	name := "_viz/explain_" + sig + ".json"
	if readyOnly {
		m := lockOf(name)
		m.Lock()
		ok := fileExists(filepath.Join(repo.Cache, filepath.FromSlash(name)))
		m.Unlock()
		if !ok {
			py.Throw("ValueError", "краткий режим на открытом экземпляре – только готовый")
		}
	}
	call := func() (any, error) {
		out, err := s.llm().Call(system, user, viz.ToObj(viz.ExplainSchema()), config.FlowModel, config.FlowEffort,
			"1Yes Flow")
		var le *LlmError
		if errors.As(err, &le) {
			return nil, &ExplainError{le.Msg}
		}
		return out, err
	}
	var raw canon.Obj
	if s.noDisk() {
		// сверх оракула: с данными базы клиента – модель как обычно, ответ на диск не кладётся и не берётся с него
		v, err := s.vizCached(repo, name, call)
		throw(err)
		raw, _ = v.(canon.Obj)
	} else {
		raw = cachedCall(repo, name, fresh, call)
	}
	answer, _ := raw.Get("answer")
	var out viz.D
	throw(viz.Try(func() { out = viz.Check(answer, ctx) }))
	usage, _ := raw.Get("usage")
	model, _ := raw.Get("model")
	took, _ := raw.Get("took")
	out.Set("model", model)
	out.Set("took", took)
	out.Set("cost", viz.Get(orD(usage), "cost"))
	return out
}
