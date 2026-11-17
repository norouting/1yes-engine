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

// Допущение «Выборка.Следующий() = Истина» – в выборке одна строка: первый Следующий() этой выборки – Истина,
// следующие – Ложь. У порта допущение отвечает Истиной на каждый вызов, и «Пока Выборка.Следующий() Цикл» не
// кончается: цикл упирается в предел, а то, что он собирал (текст по строкам выборки), – неизвестно (судья D5 и D6: T8 –
// предупреждение о повторной заявке «нет → да?», «текст неизвестен» при заданных полях строки). Прочитанная строка –
// служебный ключ тела выборки в состоянии прогона: ветки исполнения его не делят, новая выборка (Выбрать()) – с начала.

// assumeRow – значение v вызова x после допущения: Ложь, если это «Имя.Следующий()» выборки с неизвестными строками,
// строку которой допущение уже отдало.
func (e *Engine) assumeRow(x *bsl.F, v base.Value, st *base.State) base.Value {
	if v != true || len(x.Args) != 0 {
		return v
	}
	m, ok := x.Fn.(*bsl.M)
	if !ok || m.Key != "следующий" && m.Key != "next" {
		return v
	}
	n, ok := m.X.(*bsl.N)
	if !ok || st.NFrames() == 0 {
		return v
	}
	sel, _ := stmtTop(st).Get(n.Key)
	c, ok := sel.(*base.Coll)
	if !ok || c.Kind != "?" || st.R(c).P() == nil {
		return v
	}
	if callsHas(st.R(c), "\x00row") {
		return false
	}
	st.W(c).P().Set("\x00row", base.H(true))
	return v
}
