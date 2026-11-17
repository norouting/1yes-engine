// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// 1Yes.Flow на данных базы клиента (только Go, base.Ext; список – conform/EXT.md): POST /api/flow/{logic,need,explain,
// attr} – те же поля, что у GET, телом (строка запроса оседает в журналах шлюза и исполнителя, данным базы там не
// место); base_data – в запросе данные базы клиента: кеш _viz/* на диске не читается и не пишется (он общий для всех
// тенантов конфигурации), модель – как обычно; want: "request" – запрос данных базы (data_request, target.kind flow).
package service

import (
	"net/http"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

// flowPostPaths – ручки Flow, у которых есть POST-двойник GET.
var flowPostPaths = map[string]bool{"/api/flow/logic": true, "/api/flow/need": true, "/api/flow/explain": true,
	"/api/flow/attr": true}

// flowExt – POST Flow сверх оракула: в запросе данные базы клиента (base_data).
type flowExt struct {
	baseData bool
}

// flowPostRoute – POST path – Flow телом: только с base.Ext и не на открытом экземпляре (там Flow без исполнения).
func (s *Server) flowPostRoute(path string) bool {
	return base.Ext && s.Only == "" && flowPostPaths[path]
}

// withFlowExt – ставит режим запроса x (держащему work) и возвращает, чем его снять.
func (s *Server) withFlowExt(x *flowExt) func() {
	s.baseData = x.baseData
	return func() { s.baseData = false }
}

// noDisk – запрос с данными базы клиента: кеш _viz/* на диске – мимо.
func (s *Server) noDisk() bool { return base.Ext && s.baseData }

// vizCached – repo.Cached; с данными базы клиента в запросе (noDisk) – без диска: построенное без этих данных не
// читается, построенное с ними не пишется; значение – как после диска (JSON).
func (s *Server) vizCached(repo *source.Repo, name string, build func() (any, error)) (any, error) {
	if !s.noDisk() {
		return repo.Cached(name, build)
	}
	data, err := build()
	if err != nil {
		return nil, err
	}
	return canon.ParsePy(string(canon.PyDumps(data, false)))
}

// flowQuery – тело POST Flow → поля GET: строка – как есть, число – текстом, true – «1» (fresh), словарь и список –
// JSON (set, records, edits); base_data, want и all_options – не поля GET.
func flowQuery(body canon.Obj) query {
	qs := query{}
	for _, kv := range body {
		if kv.K == "base_data" || kv.K == "want" || kv.K == "all_options" {
			continue
		}
		var v string
		switch x := kv.V.(type) {
		case nil:
			continue
		case string:
			v = x
		case bool:
			if !x {
				continue
			}
			v = "1"
		case canon.Obj, []any:
			v = string(canon.PyDumps(x, false))
		default:
			v = canon.PyStr(x)
		}
		if v != "" {
			qs[kv.K] = []string{v}
		}
	}
	return qs
}

// flowPost – POST /api/flow/{logic,need,explain,attr}: ответ – как у GET с теми же полями; want: "request" –
// {data_request}. Тексты ошибок – без значений base_data.
func (s *Server) flowPost(w http.ResponseWriter, path string, raw []byte) {
	var out any
	code := 200
	err := catch(func() {
		b, err := bodyJSON(raw)
		throw(err)
		body, ok := b.(canon.Obj)
		if b != nil && !ok {
			py.Throw("ValueError", "тело запроса – объект JSON")
		}
		bd := get(body, "base_data")
		if _, ok := bd.(canon.Obj); bd != nil && !ok {
			py.Throw("ValueError", "base_data – объект JSON")
		}
		x := &flowExt{baseData: truthy(bd)}
		qs := flowQuery(body)
		if want := get(body, "want"); want != nil {
			if w, _ := want.(string); w != "request" {
				py.Throw("ValueError", "want – только request")
			}
			out = s.flowRequest(qs, bd, x, meta.ReqOptsOf(get(body, "all_options"), get(orObj(bd), "keys")))
			return
		}
		out, code, err = s.flowGetWith(path, qs, x)
		throw(err)
	})
	switch {
	case err != nil:
		t, msg := errText(err)
		if badRequest(err) {
			s.send(w, 400, canon.O("error", msg), "")
		} else {
			s.send(w, 500, canon.O("error", t+": "+msg), "")
		}
	case code == 404:
		s.notFound(w)
	default:
		s.send(w, 200, out, "")
	}
}

// flowRequest – want: "request": запрос данных базы Flow для объекта (viz.FlowRequest). Не зависит от сценария страницы
// (run), профиля (set) и ручки: без документа – только метаданные (список документов), с выбранным документом
// (base_data.document) – слой сценария по метаданным (viz.FlowRequestRun) с пустым профилем; o – all_options и
// base_data.keys (О6, О7).
func (s *Server) flowRequest(qs query, bd any, x *flowExt, o meta.ReqOpts) any {
	name := qs.arg("repo", "")
	if name == "" {
		name = s.DefaultRepo()
	}
	repo, err := s.flowRepo(name)
	throw(err)
	ref := qs.arg("object", "")
	var doc viz.D
	if d, ok := get(orObj(bd), "document").(canon.Obj); ok && truthy(get(d, "ref")) {
		doc, _ = viz.FromJSON(d).(viz.D)
	}
	s.work.Lock()
	defer s.work.Unlock()
	defer s.withFlowExt(x)()
	var layer viz.D
	var tables [][2]string
	if doc != nil {
		run, err := viz.FlowRequestRun(repo, ref)
		throw(err)
		layer, tables = s.flowLayerTables(repo, ref, run, flowSet{}, qs.arg("date", ""), false, nil)
	}
	dr, err := viz.FlowRequest(repo, ref, doc, layer, tables, o)
	throw(err)
	return vd("data_request", dr)
}
