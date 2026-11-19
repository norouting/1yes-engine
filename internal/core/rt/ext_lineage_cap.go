// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
)

// extLinMax – предел узлов источника значения (lineage), развёрнутого в дерево.
const extLinMax = 20000

// extLinCap – под base.Ext источник значения или условие части запроса (lineage), которое, развёрнутое в дерево,
// больше extLinMax узлов, – неразобранное выражение {"k": "expr", "over": extLinMax}: откуда значение – не скажем.
// Цепочка временных таблиц, колонка которой берёт колонку прошлой в нескольких местах (ВЫБОР КОГДА Т.Х ... ТОГДА Т.Х),
// даёт источник с общими узлами: в памяти – тысячи, развёрнутый (выдача «почему набор пуст», обходы linOwn,
// movEmptyDoc, mvEq) – сотни миллионов. ERP 2.6, АмортизацияОС2_4: временные таблицы пакетов перестали уничтожаться
// (extTempNamed), и проведение упёрлось в 5 ГБ на выдаче. Без Ext – как у порта.
func extLinCap(v *Dict) *Dict {
	if !base.Ext || v == nil || linTreeSize(v, map[*Dict]int{}) <= extLinMax {
		return v
	}
	return NewDict("k", "expr", "over", int64(extLinMax))
}

// linTreeSize – узлов в v, развёрнутом в дерево (общий словарь считается один раз – memo), не больше extLinMax+1.
func linTreeSize(v any, memo map[*Dict]int) int {
	n := 1
	add := func(y any) bool {
		n += linTreeSize(y, memo)
		if n > extLinMax {
			n = extLinMax + 1
			return false
		}
		return true
	}
	switch x := v.(type) {
	case *Dict:
		if x == nil {
			return 1
		}
		if got, ok := memo[x]; ok {
			return got
		}
		for _, y := range x.All() {
			if !add(y) {
				break
			}
		}
		memo[x] = n
	case []any:
		for _, y := range x {
			if !add(y) {
				break
			}
		}
	case []*Dict:
		for _, y := range x {
			if !add(y) {
				break
			}
		}
	}
	return n
}
