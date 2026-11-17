// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка значения, которого перебор не вычисляет (конструктор, вызов метода: «НайтиСтроки(Новый Структура("Пометка",
// Истина))»), за условием пути «Если КоличествоСтрок > 0 Тогда»: перебор порта не находит ни одного случая – значения
// до и после не вычисляются, – и допущений «при X» для условий пути не даёт. А без них ветка правки при неизвестном
// числе строк в прогоне не исполняется ни до, ни после правки – «без изменений» (бенч мутантов 3:031). Здесь такое
// изменение – разные значения до и после (текст разный), а «при X» – значения условий пути, при которых правку
// исполняют; итог перебора порта (раздел «Перебор значений правки») – прежний.

// extDecideOpaque – перебор условий пути изменения ch значения, которого перебор got не вычислил ни в одном случае: до
// и после – разные константы.
func extDecideOpaque(ch *wChange, typesOf func(string) []string, got *wDecided) (*wDecided, bool) {
	if !base.Ext || got.cases > 0 || ch.kind != "значение" || len(ch.path) == 0 {
		return nil, false
	}
	x := *ch
	x.a, x.b = &bsl.C{V: "до"}, &bsl.C{V: "после"}
	d := wDecideX(&x, typesOf, true)
	return d, len(d.differ) > 0
}
