// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/cells_explain.py (brief: вызов модели «кратко» ячейки листа и кеш ответа; сборка и вход модели –
// internal/forms/svc_cells.go)
package service

import (
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
)

// cellsBrief – brief: ответ модели (из кеша, если вход тот же) → {summary, how, depends, model, took, cost}.
func (s *Server) cellsBrief(repo *source.Repo, system, user string, chk forms.D, fresh bool) any {
	sig := pySig([]any{int64(forms.BriefVersion), config.CellModel, config.CellEffort, system, user}, false, 16)
	raw := cachedCall(repo, "_cells/brief_"+sig+".json", fresh, func() (any, error) {
		return s.llm().Call(system, user, forms.Canon(forms.BriefSchema()), config.CellModel, config.CellEffort,
			"1Yes forms")
	})
	answer, _ := raw.Get("answer")
	out := forms.BriefCheck(forms.FromJSON(answer).(forms.D), chk)
	usage, _ := raw.Get("usage")
	model, _ := raw.Get("model")
	took, _ := raw.Get("took")
	o := forms.Canon(out).(canon.Obj)
	o = setObj(o, "model", model)
	o = setObj(o, "took", took)
	return setObj(o, "cost", get(usage, "cost"))
}

// setObj – {**o, k: v}: ключ на месте или в конец.
func setObj(o canon.Obj, k string, v any) canon.Obj {
	for i, kv := range o {
		if kv.K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}
