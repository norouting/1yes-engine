// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Строки нового объекта: табличная часть нового объекта пуста (Количество – 0, Выгрузить – без строк), но у порта
// первая же «ТЧ.Добавить()» делает её «строки неизвестны» и возвращает Неопределено: поля новой строки
// («Строка.Поле = ...» в ОбработкаЗаполнения, ПриСозданииНаСервере) – без следа, и правка значения поля была
// «без изменений». Под base.Ext табличная часть нового объекта при первом добавлении строки – таблица с известными
// строками (как в режиме движений, TsKnown): строка – настоящая, её поля – события row со значением (TraceRowField).

// extNewRow – «ТЧ.Добавить()» / «ТЧ.Вставить()» у табличной части obj нового объекта: таблица с известными строками и
// новая строка; ok=false – не он.
func (e *Engine) extNewRow(obj *base.Sp, key string, v []base.Value, st *base.State) (base.Value, bool) {
	if !base.Ext || obj.Kind != "table" || e.Written || e.Existing || !e.Exact || e.Trace == nil ||
		key != "добавить" && key != "add" && key != "вставить" && key != "insert" {
		return nil, false
	}
	low := py.Lower(obj.Name)
	if cur, _ := appearVar(st.Obj, low); !base.Eq(cur, obj) {
		return nil, false
	}
	vt, ok := e.TsUnloadForm(obj.Name, true).(*base.Coll) // и дополнительные колонки формы: их ставит код формы
	if !ok {
		return nil, false
	}
	st.Put(st.Obj, low, startTsMark(vt, obj.Name))
	return e.VtMethod(vt, key, v, st), true
}
