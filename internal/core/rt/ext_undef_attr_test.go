// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext): реквизит Неопределено в запросе – NULL (QAttr).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtQueryUndefAttr(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	// ЕСТЬNULL(Д.Заказ.Организация, НЕОПРЕДЕЛЕНО) <> НЕОПРЕДЕЛЕНО при пустом заказе составного типа (Неопределено)
	undef := base.Tuple{"lit", base.Tuple{"undef"}}
	cond := base.Tuple{"cmp", "<>", base.Tuple{"fn", "естьnull", base.Tuple{
		base.Tuple{"path", base.Tuple{"Д", "Заказ", "Организация"}}, undef}}, undef}
	row := py.NewDict[string, base.Value]()
	row.Set("заказ", nil)
	env := py.NewDict[string, any]()
	env.Set("д", row)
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
		return e.qTrue(cond, env, nil, params, nil, nil), false
	}
	base.Ext = true
	if got, unknown := run(); got || unknown {
		t.Errorf("Ext: условие %v (неизвестно %v), ждали ложь", got, unknown)
	}
	if v := e.QAttr(nil, "Организация", false); v != base.NULL {
		t.Errorf("Ext: Неопределено.Организация = %v, ждали NULL", v)
	}
	base.Ext = false
	if _, unknown := run(); !unknown {
		t.Error("порт: условие должно быть неизвестным")
	}
}
