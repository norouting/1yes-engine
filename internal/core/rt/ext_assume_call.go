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

// Ранний выход по своей функции проверки: «Если Не ПроверкиПередЗагрузкой() Тогда Возврат» – у сценария нового
// объекта тело функции вычисляет Ложь (поля пусты), и допущение «ПроверкиПередЗагрузкой() = Истина», которое перебор
// «при X» ставит, чтобы дойти до правки ниже, не действовало (известное значение допущение не перекрывает): прогон
// выходил раньше, правка была «без изменений» (бенч мутантов 19:059). Булево допущение вызова функции этого модуля по
// имени – результат вызова, что бы ни вычислило тело (тело исполнено: его действия и сообщения в прогоне остаются).

// extAssumeOwnCall – вызов x функции модуля по имени вычислил v: булево допущение этого вызова – вместо v (ok).
func (e *Engine) extAssumeOwnCall(x *bsl.F, v base.Value) (base.Value, bool) {
	n, ok := x.Fn.(*bsl.N)
	if !ok || len(e.Stack) == 0 || !e.Ctx().Has(n.Key, false) {
		return v, false
	}
	got := e.assumesHere()
	if len(got) == 0 {
		return v, false
	}
	k := bsl.ExprKey(x)
	a, ok := got[k].(bool)
	if !ok {
		return v, false
	}
	if e.assumeSeen != nil {
		e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
	}
	return a, true
}
