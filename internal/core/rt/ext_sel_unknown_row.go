// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Выборка неполного результата (известные записи и, может быть, ещё – в том числе результат запроса, который не
// исполнен по строкам): Следующий() за известными записями неизвестен – и поля выборки тоже. Порт оставлял поля
// прежними (до первой записи – Неопределено), и код, который читает выборку без проверки Следующий() («Реквизиты.
// Следующий(); Для Каждого Колонка Из Результат.Колонки Цикл Запрос.УстановитьПараметр(Колонка.Имя, Реквизиты[...])»
// при проведении ERP), уверенно ставил параметру «Ссылка» Неопределено: запросы движений по нему отбирали 0 строк, и
// набор регистра выходил уверенно пустым.

// extSelUnknownRow – поля выборки c – неизвестны (позиция не меняется: Сбросить() вернёт её к началу).
func (e *Engine) extSelUnknownRow(c *base.Coll, st *base.State) {
	b := st.W(c).P()
	cols, _ := recHidden(b, "\x00cols").(base.Tuple)
	for _, cx := range cols {
		cc := cx.(base.Tuple)
		b.Set(recAs[string](cc[0]), base.E(recAs[string](cc[1]), base.U))
	}
}
