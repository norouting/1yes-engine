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

// Строка, которую дали данные сценария («Имя = заполнено» – одна строка, список пустых – столько строк: табличная часть
// объекта, ext_ts_filled.go, и таблица формы, ext_form_rows.go), – строка, которую ввёл пользователь, а колонки у неё
// пустые лишь по соглашению. Допущение «при X» поля такой строки («Элем.ВидПодписанта = Перечисление.Вид.Элемент» в
// цикле по ней) известного не перекрывало: ядро вычисляло пустое значение колонки, и ветка правки в цикле не
// исполнялась ни в одном прогоне (бенч мутантов 52:033). Здесь допущение поля такой строки – её значение, пока код сам
// поле не присвоил.

// extScenRow – служебное свойство строки из данных сценария; с ключом поля – поле присвоил код.
const extScenRow = "\x00scen"

// extScenRowMark – строка r – из данных сценария.
func extScenRowMark(r base.Value, st *base.State) {
	if c, ok := r.(*base.Coll); ok && base.Ext {
		st.W(c).P().Set(extScenRow, base.H(true))
	}
}

// extScenRowOf – obj – строка из данных сценария, поле key которой код не присваивал.
func extScenRowOf(obj base.Value, key string, st *base.State) (*base.Coll, bool) {
	c, ok := obj.(*base.Coll)
	if !ok || c.Kind != "p:vtrow" {
		return nil, false
	}
	p := st.R(c).P()
	return c, p != nil && p.Has(extScenRow) && !p.Has(extScenRow+key)
}

// extScenRowSet – код присвоил поле key строки obj: допущение ему больше не подставляется.
func (e *Engine) extScenRowSet(obj base.Value, key string, st *base.State) {
	if c, ok := extScenRowOf(obj, key, st); ok {
		st.W(c).P().Set(extScenRow+key, base.H(true))
	}
}

// extAssumeScenRow – чтение x поля строки obj из данных сценария: допущение этого выражения в модуле (ok).
func (e *Engine) extAssumeScenRow(obj base.Value, x *bsl.M, st *base.State) (base.Value, bool) {
	if _, ok := extScenRowOf(obj, x.Key, st); !ok {
		return nil, false
	}
	got := e.assumesHere()
	if len(got) == 0 {
		return nil, false
	}
	k := bsl.ExprKey(x)
	a, ok := got[k]
	if !ok {
		return nil, false
	}
	if e.assumeSeen != nil {
		e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
	}
	return a, true
}
