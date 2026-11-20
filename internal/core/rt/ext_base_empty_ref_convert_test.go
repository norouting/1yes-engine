// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Пустая ссылка с типом в данных проводимого документа (Convert → extBaseRef).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtBaseEmptyRefConvert(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	composite := []string{"cfg:CatalogRef.Договоры", "cfg:CatalogRef.Партнеры"}
	got := e.Convert(NewDict("type", "Справочник.Договоры", "empty", true), composite, "Договор")
	if r, ok := got.(*base.Ref); !ok || r.Kind != "empty" || r.Type != "справочникссылка.договоры" {
		t.Fatalf("пустая ссылка с типом: %#v", got)
	}
	if got := e.Convert("", composite, "Договор"); got != nil {
		t.Fatalf("пусто без типа у составного – не Неопределено: %#v", got)
	}
	single := e.Convert(NewDict("type", "Справочник.Договоры", "empty", true), composite[:1], "Договор")
	if !base.Eq(single, base.EmptyValue(composite[:1])) {
		t.Fatalf("у одного типа – не как пустое значение типа: %#v", single)
	}
}
