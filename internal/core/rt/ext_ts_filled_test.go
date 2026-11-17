// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «заполнено» у табличной части в данных сценария – одна строка.
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtTsFilled(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	for _, v := range []any{"заполнено", " Filled "} {
		if rows := extTsFilled(v); len(rows) != 1 {
			t.Errorf("%q: строк %d", v, len(rows))
		}
	}
	for _, v := range []any{"пусто", true, []any{}} {
		if extTsFilled(v) != nil {
			t.Errorf("%v – не «заполнено»", v)
		}
	}
	base.Ext = false
	if extTsFilled("заполнено") != nil {
		t.Error("без Ext – как у порта")
	}
}
