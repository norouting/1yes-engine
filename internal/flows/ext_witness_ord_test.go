// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): сравнение порядка двух имён без констант – домен числа или даты.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessOrd(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(cond string) string {
		return "Процедура П()\n\tЕсли " + cond + " Тогда\n\t\tСообщить(\"Сверх\");\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	find := func(a, b string) string {
		fs, err := WitnessFindings(mod(a), mod(b), nil)
		if err != nil || len(fs) != 1 {
			t.Fatalf("находок %d, ошибка %v", len(fs), err)
		}
		return string(canon.Encode(fs[0].Canon()))
	}
	for _, c := range []struct{ a, b, want string }{
		// граница двух чисел: решает иначе при равенстве
		{"Сумма > Лимит", "Сумма >= Лимит", `"example":{"Лимит":"-1","Сумма":"-1"}`},
		// дата текущая и реквизит: даты, равные
		{"ТекущаяДата() > Объект.ДатаНачала", "ТекущаяДата() >= Объект.ДатаНачала",
			`"Объект.ДатаНачала":"15.01.2024 00:00","ТекущаяДата()":"15.01.2024 00:00"`},
	} {
		base.Ext = true
		if got := find(c.a, c.b); !strings.Contains(got, c.want) || strings.Contains(got, `"cases":0`) {
			t.Errorf("%s → %s: %s", c.a, c.b, got)
		}
		base.Ext = false
		if got := find(c.a, c.b); !strings.Contains(got, `"cases":0`) {
			t.Errorf("без Ext – как у порта (вариантов 0): %s", got)
		}
	}
}
