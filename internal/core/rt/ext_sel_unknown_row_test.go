// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext): поля выборки неполного результата после Следующий() за известными записями
// (ext_sel_unknown_row.go).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtSelUnknownRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	cols := base.Tuple{base.Tuple{"ссылка", "Ссылка", nil}, base.Tuple{"сумма", "Сумма", nil}}
	field := func(sel *base.Coll, st *base.State, name string) base.Value {
		en, _ := st.R(sel).P().Get(name)
		return en.V
	}
	for _, c := range []struct {
		name string
		ext  bool
		recs base.Tuple
		want base.Value // поле «Сумма» после второго Следующий() (первый – к известной записи, если она есть)
	}{
		{"нет известных записей", true, base.Tuple{}, base.U},
		{"за известной записью", true, base.Tuple{base.Tuple{base.Tuple{"р", int64(5)}, nil}}, base.U},
		{"порт: нет известных записей", false, base.Tuple{}, nil},
		{"порт: за известной записью", false, base.Tuple{base.Tuple{base.Tuple{"р", int64(5)}, nil}}, int64(5)},
	} {
		t.Run(c.name, func(t *testing.T) {
			base.Ext = c.ext
			st := stmtTestRoot(e)
			sel := e.QSelect(cols, c.recs)
			st.W(sel).P().Set("\x00partial", base.H(true))
			if len(c.recs) > 0 {
				if got := e.qMethod_(sel, "следующий", nil, st); got != true {
					t.Fatalf("Следующий() к известной записи = %v", got)
				}
				if got := field(sel, st, "сумма"); got != int64(5) {
					t.Fatalf("поле известной записи = %v", got)
				}
			}
			if got := e.qMethod_(sel, "следующий", nil, st); got != base.U {
				t.Fatalf("Следующий() за известными записями = %v, ждали неизвестно", got)
			}
			if got := field(sel, st, "сумма"); got != c.want {
				t.Errorf("поле после Следующий() = %v, ждали %v", got, c.want)
			}
			// Сбросить() – к началу: поля – Неопределено, как у платформы
			e.qMethod_(sel, "сбросить", nil, st)
			if got := field(sel, st, "ссылка"); got != nil {
				t.Errorf("после Сбросить() поле = %v, ждали Неопределено", got)
			}
		})
	}
}
