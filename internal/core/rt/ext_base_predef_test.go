// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Идентичность предопределённого объекта в запросе на снимке базы.
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtBasePredefinedComparison(t *testing.T) {
	const typ = "Справочник.Партнеры"
	const refType = "справочникссылка.партнеры"
	attrs := NewDict("ИмяПредопределенныхДанных", "Наш", "Предопределенный", true)
	saved := base.Ext
	defer func() { base.Ext = saved }()
	predefined := &base.Ref{Kind: "predef", Type: refType, Name: "наш"}
	ref := &base.Ref{Kind: "filled", Type: refType, Name: "id"}
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil) // с каталогом: недостающий объект уходит в Asked
	for _, tc := range []struct {
		name      string
		data      *Dict
		ext       bool
		wantEqual base.Value
	}{
		{"object", NewDict("objects", NewDict(typ, NewDict("ID", attrs))), true, true},
		{"table", NewDict("tables", NewDict(typ, []any{NewDict("ИмяПредопределенныхДанных", "Наш",
			"Предопределенный", true, "Ссылка", NewDict("ref", "ID", "type", typ))})), true, true},
		{"missing", NewDict(), true, base.U},
		{"duplicate", NewDict("objects", NewDict(typ, NewDict("ID", attrs, "Other", attrs))), true, base.U},
		{"oracle", NewDict("objects", NewDict(typ, NewDict("ID", attrs))), false, base.U},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			e.extRows = NewBaseData(tc.data).For("doc")
			for _, args := range [][2]*base.Ref{{ref, predefined}, {predefined, ref}} {
				if got := e.qCmp("=", args[0], args[1]); got != tc.wantEqual {
					t.Errorf("сравнение ссылок = %v, ожидали %v", got, tc.wantEqual)
				}
			}
			if tc.wantEqual == true {
				other := &base.Ref{Kind: "filled", Type: refType, Name: "another"}
				if got := e.qCmp("<>", predefined, other); got != true {
					t.Errorf("другой идентификатор: <> %v, ожидали Истина", got)
				}
			}
		})
	}
}
