// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext): пустое значение данных сценария у реквизита-характеристики (ext_char_empty.go).
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtCharEmpty(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	char := []string{"cfg:Characteristic.СтатьиРасходов"}
	for _, c := range []struct {
		ext   bool
		in    any
		types []string
		want  base.Value
	}{
		{true, "", char, nil},  // пусто – Неопределено
		{true, nil, char, nil}, // null из выгрузки – так же
		{false, "", char, base.U},
		{false, nil, char, base.U}, // порт: неизвестно
		{true, "", []string{"xs:string"}, ""},
		{true, "", []string{"cfg:CatalogRef.А", "cfg:CatalogRef.Б"}, nil}, // составной – как прежде
	} {
		base.Ext = c.ext
		if got := e.Convert(c.in, c.types, "Аналитика"); got != c.want {
			t.Errorf("Ext=%v %v %v: %v, ждали %v", c.ext, c.in, c.types, got, c.want)
		}
	}
}
