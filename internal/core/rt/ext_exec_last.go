// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
)

// extExecLast – под base.Ext номер результата, который возвращает Выполнить() пакета из n запросов: последний запрос,
// кроме УНИЧТОЖИТЬ (drop(i)), – их платформа не учитывает. ERP 2.6
// (КлючиАналитикиУчетаПартий.ТекстЗапросаВтТаблицаАналитикУчетаПартий) выгружает аналитики из Выполнить() пакета
// «ПОМЕСТИТЬ; ВЫБРАТЬ; УНИЧТОЖИТЬ ×3»: у порта результат – УНИЧТОЖИТЬ (пустая таблица), и у таможенной декларации на
// импорт не было строки НДСПредъявленный. Без Ext и в пакете из одних УНИЧТОЖИТЬ – последний, как у порта.
func extExecLast(n int, drop func(i int) bool) int {
	if base.Ext {
		for i := n - 1; i >= 0; i-- {
			if !drop(i) {
				return i
			}
		}
	}
	return n - 1
}

// extExecLastText – extExecLast по тексту пакета; запросов в тексте не n – последний.
func extExecLastText(text string, n int) int {
	if !base.Ext {
		return n - 1
	}
	stmts := dcs.Statements(text)
	if len(stmts) != n {
		return n - 1
	}
	return extExecLast(n, func(i int) bool { return stmts[i].Drop })
}
