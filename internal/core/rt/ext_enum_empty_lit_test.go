// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext): ЗНАЧЕНИЕ(Перечисление.Вид.ПустаяСсылка) в условии запроса – пустая ссылка (qLit).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtEnumEmptyLit(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	sel := dcs.Select("ВЫБРАТЬ Т.Вид КАК Вид ИЗ Т КАК Т ГДЕ Т.Вид В (ЗНАЧЕНИЕ(Перечисление.ВидыКорректировок.ПустаяСсылка), "+
		"ЗНАЧЕНИЕ(Перечисление.ВидыКорректировок.ТекущийГод))", nil)
	if sel == nil || len(sel.Parts) != 1 || sel.Parts[0].Where == nil {
		t.Fatal("запрос не разобран")
	}
	where := sel.Parts[0].Where
	row := py.NewDict[string, base.Value]()
	row.Set("вид", base.EmptyValue([]string{"cfg:EnumRef.ВидыКорректировок"})) // пустое поле строки
	env := py.NewDict[string, any]()
	env.Set("т", row)
	params := py.NewDict[string, base.Value]()
	run := func() (got bool, unknown bool) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*base.NotKnown); !ok {
					panic(r)
				}
				unknown = true
			}
		}()
		return e.qTrue(where, env, nil, params, nil, nil), false
	}
	base.Ext = true
	if got, unknown := run(); !got || unknown {
		t.Errorf("Ext: пустой вид В (ПустаяСсылка, ...) = %v (неизвестно %v), ждали истину", got, unknown)
	}
	base.Ext = false
	if got, _ := run(); got {
		t.Error("порт: пустой вид не равен ЗНАЧЕНИЕ(...ПустаяСсылка) – прежнее поведение")
	}
}
