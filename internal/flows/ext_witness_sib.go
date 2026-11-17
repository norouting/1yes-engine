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

// Правка условия ветки в цепочке «Если Вид = "А" Тогда ... ИначеЕсли Вид = "Б" Тогда ... ИначеЕсли Вид = "В"»: перебор
// порта берёт значения имени только из самого условия и пути (ветки выше) – «А», пусто, иное. Но значение, которое
// правка перевела из ветки в ветку, часто – значение соседней ветки ниже: убранное или обращённое условие первой ветки
// уводит «Б» в первую ветку, а «А» и пусто ни одна ветка ниже не берёт – с ними прогоны до и после правки одинаково
// ничего не делают, и отчёт – «без изменений». Здесь сравнения тех же имён в условиях веток ниже – подсказки домена
// перебора «при X» (новых имён не добавляют): значение соседней ветки попадает в допущения сценария.

// extSibConds – (base.Ext) условия веток ниже изменённой (n) в цепочках до и после правки.
func extSibConds(a, b *bsl.If, n int) []bsl.Expr {
	if !base.Ext {
		return nil
	}
	var out []bsl.Expr
	for _, x := range []*bsl.If{a, b} {
		for _, br := range x.Branches[n+1:] {
			out = append(out, br.Cond)
		}
	}
	return out
}

// extSibHints – подсказки имён изменения syms из условий соседних веток sib (кроме ссылок на другие имена).
func extSibHints(sib []bsl.Expr, syms *wSyms, hints wHints) {
	if len(sib) == 0 {
		return
	}
	ts, th := &wSyms{expr: map[string]bsl.Expr{}}, wHints{}
	for _, e := range sib {
		wScan(e, ts, th, true)
	}
	for _, k := range syms.keys {
		for _, h := range th[k].list() {
			if h.kind != "link" {
				hints.add(k, h)
			}
		}
	}
}
