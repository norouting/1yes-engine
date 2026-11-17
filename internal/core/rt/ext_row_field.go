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
	"github.com/1yes-pro/engine/internal/py"
)

// Поле, которого у строки табличной части нет: «Для Каждого Узел Из Объект.ПараметрыПодключения Цикл Если
// Узел.Использование ...», а колонка Использование – у другой табличной части. 1С модуль компилирует (позднее
// связывание), а на первой же строке – исключение платформы «Поле объекта не обнаружено (Использование)». Строк
// записанного объекта прогон не знает (TsLoops): поле такой строки у порта – неизвестное значение, путь шёл дальше, и
// правка, подставившая в обход не ту табличную часть, была «без изменений» (бенч мутантов 66:039). Здесь чтение и
// присваивание поля, которого нет среди колонок табличной части в метаданных (и не НомерСтроки), – исключение; тело
// цикла по неизвестным строкам исполняется ветвлением, путь без строк – без исключения. В модуле формы у строки
// Объект.ТЧ есть и дополнительные колонки формы (AdditionalColumns) – их поле не ошибка.

// extRowStd – стандартные поля строки табличной части (в нижнем регистре).
var extRowStd = map[string]bool{"номерстроки": true, "linenumber": true, "ссылка": true, "ref": true}

// extNoRowField – свойство name (как в коде) выражения x со значением v: x – переменная цикла по табличной части с
// неизвестными строками, колонки name у неё нет – исключение платформы; метод (call) – без проверки.
func (e *Engine) extNoRowField(x bsl.Expr, v base.Value, name string, call bool) {
	n, ok := x.(*bsl.N)
	if !ok || call || len(e.TsLoops) == 0 || e.Meta == nil || e.Meta.Meta == nil ||
		e.extStale(e.Meta.Meta.Kind, e.Meta.Meta.Name) {
		return
	}
	if _, row := v.(*base.Coll); row {
		return // строка известна: поле решает она
	}
	ts, ok := e.TsLoops[TsLoopKey{e.Depth, n.Key}]
	if !ok {
		return
	}
	tm, ok := e.Meta.TS.Get(ts)
	key := py.Lower(name)
	if !ok || tm == nil || tm.Cols == nil || tm.Cols.Len() == 0 || extRowStd[key] {
		return
	}
	for _, c := range tm.Cols.Keys() {
		if py.Lower(c) == key {
			return
		}
	}
	if e.Form != nil {
		more, _ := e.Form.MoreCols.Get(e.Form.Main + "." + py.Lower(ts))
		for _, c := range more {
			if py.Lower(c.Name) == key {
				return
			}
		}
	}
	e.extRaise(NoItem + " (" + name + ")")
}
