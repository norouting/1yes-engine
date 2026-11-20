// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Ссылка из снимка против предопределённой, которой в снимке нет: решает объект (ext_predef_obj.go).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtPredefByObj(t *testing.T) {
	const typ = "ПланСчетов.Счета"
	const refType = "плансчетовссылка.счета"
	saved := base.Ext
	defer func() { base.Ext = saved }()
	predefined := &base.Ref{Kind: "predef", Type: refType, Name: "специальные"}
	ref := &base.Ref{Kind: "filled", Type: refType, Name: "id"}
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil) // с каталогом: недостающий объект уходит в Asked
	plain := NewDict("ИмяПредопределенныхДанных", "", "Предопределенный", false)
	other := NewDict("ИмяПредопределенныхДанных", "Прочие", "Предопределенный", true)
	for _, tc := range []struct {
		name      string
		data      *Dict
		ext       bool
		wantEqual base.Value
		asked     bool
	}{
		{"обычный счёт", NewDict("objects", NewDict(typ, NewDict("ID", plain))), true, false, false},
		{"другой предопределённый", NewDict("objects", NewDict(typ, NewDict("ID", other))), true, false, false},
		{"объекта нет – просим", NewDict(), true, base.U, true},
		{"без имени в выгрузке", NewDict("objects", NewDict(typ, NewDict("ID", NewDict("Код", "1")))), true, base.U, false},
		{"порт", NewDict("objects", NewDict(typ, NewDict("ID", plain))), false, base.U, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			e.extRows = NewBaseData(tc.data).For("doc")
			for _, args := range [][2]*base.Ref{{ref, predefined}, {predefined, ref}} {
				if got := e.qCmp("=", args[0], args[1]); got != tc.wantEqual {
					t.Errorf("сравнение ссылок = %v, ожидали %v", got, tc.wantEqual)
				}
			}
			objs, _ := e.extRows.Asked().Get("objects")
			if got := objs.(*Dict).Len() > 0; got != tc.asked {
				t.Errorf("объект в Asked: %v, ожидали %v", got, tc.asked)
			}
		})
	}
}
