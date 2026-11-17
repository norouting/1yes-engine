// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Ранний выход перед правкой в модуле не формы: «Если ЗначениеЗаполнено(ДанныеЗаполнения) И ... Тогда Возврат;» в
// начале ОбработкаЗаполнения, правка ниже. Контексты вне формы (impact_run.go witnesses) получали допущения только для
// имён самой правки: данные заполнения места исполнитель не знает, ранний выход – неизвестно, пути сливаются, и итог
// прогона – «по данным: ... неизвестно» без изменений. Перебор же находит допущения и для условий пути (ExtAssume,
// как сценарию формы «при X», ext_formwit.go) – здесь они идут и контекстам вне формы.

// extOutAssume – допущения перебора f для контекстов вне формы: каждое – с условиями пути, если перебор их нашёл
// (ExtAssume с теми же данными и значениями имён правки и ещё другими – самое короткое); данные – как у допущения.
func extOutAssume(f *WitnessFinding) []WitnessAssume {
	if !base.Ext || len(f.ExtAssume) == 0 {
		return f.Assume
	}
	out := make([]WitnessAssume, len(f.Assume))
	for i, a := range f.Assume {
		out[i] = a
		best := -1
		for j := range f.ExtAssume {
			x := &f.ExtAssume[j]
			if len(x.Values) <= len(a.Values) || !extObjSub(a.Data, x.Data) || !extObjSub(a.Values, x.Values) {
				continue
			}
			if best < 0 || len(x.Values) < len(f.ExtAssume[best].Values) {
				best = j
			}
		}
		if best >= 0 {
			x := f.ExtAssume[best]
			out[i] = WitnessAssume{Data: a.Data, Values: x.Values, Names: x.Names}
		}
	}
	return out
}

// extObjSub – каждое значение a есть в b с тем же значением.
func extObjSub(a, b canon.Obj) bool {
	for _, kv := range a {
		if v, ok := b.Get(kv.K); !ok || !pyEq(kv.V, v) {
			return false
		}
	}
	return true
}
