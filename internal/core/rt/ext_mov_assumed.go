// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// extMovAssumedWritten – под base.Ext записанный набор, который ветка, пропущенная по допущению, загрузила или
// записала бы (MovAssumed, mov_shadow_if), – «может быть» с ключами этих допущений. У порта ключи получает только
// незаписанный набор, а записанный остаётся уверенным: ERP 2.6 ставит Записывать = Истина наборам с движениями
// (ПроведениеДокументов.ПодготовитьНаборыЗаписейКРегистрацииДвижений) и потом в ОтразитьДвижения пропускает
// Загрузить по неизвестной таблице – выходило «записано, строк нет» без отметки.
func (e *Engine) extMovAssumedWritten(x *Dict) {
	if !base.Ext || dictGet(x, "written") != true || truthy(dictGet(x, "maybe")) {
		return
	}
	reg, _ := dictGet(x, "register").(string)
	keys, ok := e.MovAssumed.Get(reg)
	if !ok || len(keys) == 0 {
		return
	}
	l := make([]any, len(keys))
	for i, k := range keys {
		l[i] = k
	}
	x.Set("maybe", true)
	x.Set("assumed", l)
}
