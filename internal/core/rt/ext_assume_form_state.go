// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Модифицированность и ТолькоПросмотр формы исполнитель с открытия знает по соглашению – Ложь (данные не меняли, права
// на изменение есть), а у 1С это состояние платформы: пользователь поменял поле до нажатия команды или запись не
// удалась (Отказ в ПередЗаписью) – Модифицированность Истина, прав только на чтение – ТолькоПросмотр Истина. Допущение
// «при X» известное значение не перекрывает: ветка «Записать(); Если Модифицированность Тогда ...» команды не
// исполнялась ни в одном прогоне (бенч мутантов 21:009). Булево допущение такого свойства формы («Модифицированность»,
// «ЭтаФорма.ТолькоПросмотр», «ЭтотОбъект.Модифицированность» – в модуле формы ЭтотОбъект и есть форма, 29:029) – его
// значение, пока код сам его не присвоил.

// extFormStates – свойства формы, которые исполнитель знает только по соглашению.
var extFormStates = map[string]bool{"модифицированность": true, "modified": true, "толькопросмотр": true,
	"readonly": true}

// extAssumeFormState – чтение x свойства формы из extFormStates дало v: булево допущение – вместо v (ok).
func (e *Engine) extAssumeFormState(x bsl.Expr, v base.Value) (base.Value, bool) {
	if _, ok := v.(bool); !ok || len(e.Stack) == 0 || e.Ctx().Kind != "form" || e.Journal == JournalOff {
		return v, false
	}
	name := ""
	switch n := x.(type) {
	case *bsl.N:
		name = n.Key
	case *bsl.M:
		if r, ok := n.X.(*bsl.N); ok && (r.Key == "этаформа" || r.Key == "thisform" || r.Key == "этотобъект" ||
			r.Key == "thisobject") {
			name = n.Key
		}
	}
	if !extFormStates[name] || e.Assigned.Has(Key2{"mod", name}) {
		return v, false
	}
	k := bsl.ExprKey(x)
	a, ok := e.assumesHere()[k].(bool)
	if !ok {
		return v, false
	}
	if e.assumeSeen != nil {
		e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
	}
	return a, true
}
