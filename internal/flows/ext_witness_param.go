// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Флаг формы, который модуль вычисляет из параметра открытия («ФлагКопирования =
// ЗначениеЗаполнено(Параметры.ЗначениеКопирования)» в ПриСозданииНаСервере), а правка стоит под «Если ФлагКопирования»
// в другом обработчике (ПередЗаписью формы). Сценарий формы открывает её без параметров – ядро знает флаг (Ложь), и
// допущение перебора «при Флаг = Истина» известного не перекрывает: ветку правки не исполнял ни один прогон (бенч
// мутантов 54:019). Здесь параметр, с которым выражение флага даёт значение допущения, а без него – иное, – в данных
// сценария «заполнено», как у extParamPassed: форма открыта с этим параметром.

// extModuleParams – простые имена, которым модуль присваивает выражение с параметром формы («Параметры.Имя»): имя →
// такие выражения.
func extModuleParams(m *bsl.Module) map[string][]bsl.Expr {
	out := map[string][]bsl.Expr{}
	extEachSet(m, func(x *bsl.Set) {
		if n, ok := x.Target.(*bsl.N); ok && len(extParamsIn(x.Value)) > 0 {
			out[n.Key] = append(out[n.Key], x.Value)
		}
	})
	return out
}

// extParamsIn – параметры формы («Параметры.Имя») в выражении e: выражения членов по порядку встречи.
func extParamsIn(e bsl.Expr) []bsl.Expr {
	var out []bsl.Expr
	valWalk(e, func(y bsl.Expr) {
		if m, ok := y.(*bsl.M); ok {
			if r, ok := m.X.(*bsl.N); ok && (r.Key == "параметры" || r.Key == "parameters") &&
				!slices.ContainsFunc(out, func(z bsl.Expr) bool { return wKey(z) == wKey(m) }) {
				out = append(out, m)
			}
		}
	})
	return out
}

// extParamDerived – данные сценария формы data с параметрами, с которыми выражение имени из допущений vals (params)
// даёт булево значение допущения, а без них (Неопределено) – иное; shown – имена переданных параметров.
func extParamDerived(data, vals canon.Obj, params map[string][]bsl.Expr) (canon.Obj, map[string]string) {
	var shown map[string]string
	for _, kv := range vals {
		want, ok := kv.V.(bool)
		if !ok || strings.ContainsAny(kv.K, ".([") {
			continue
		}
		for _, x := range params[kv.K] {
			ps := extParamsIn(x)
			idx := make(map[string]int, len(ps))
			for i, p := range ps {
				idx[wKey(p)] = i
			}
			given, none := make([]any, len(ps)), make([]any, len(ps))
			for i := range ps {
				given[i] = wFilled
			}
			a, okA := wEv(x, wEnv{idx, given})
			b, okB := wEv(x, wEnv{idx, none})
			if !okA || !okB || a != want || b == want {
				continue
			}
			for _, p := range ps {
				key := "Параметры." + p.(*bsl.M).Name
				if !slices.ContainsFunc(data, func(y canon.KV) bool { return py.Lower(y.K) == py.Lower(key) }) {
					data = append(data, canon.KV{K: key, V: "заполнено"})
				}
				if shown == nil {
					shown = map[string]string{}
				}
				shown[kv.K] = p.(*bsl.M).Name
			}
			break
		}
	}
	return data, shown
}
