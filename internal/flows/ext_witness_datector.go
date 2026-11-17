// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"fmt"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Перебор у порта знает дату-литерал ('00010101'), но не конструктор даты: «Договор.ДатаРасторжения <> Дата(1,1,1)» –
// сравнение двух свободных имён, значений для реквизита нет, и правка константы в Дата(...) («Дата(1,1,2)») шла «без
// изменений» ни в одном прогоне (бенч мутантов 34:058). Здесь Дата(Г, М, Д[, Ч, Мин, С]) с целыми константами и
// Дата("ГГГГММДД[ччммсс]") – постоянная дата, как литерал.

// extDateCtor – вызов n(...) – Дата с постоянными аргументами → дата перебора | wMiss.
func extDateCtor(x *bsl.F, n *bsl.N) any {
	if !base.Ext || n.Key != "дата" && n.Key != "date" {
		return wMiss
	}
	switch len(x.Args) {
	case 1:
		s, ok := strConst(x.Args[0])
		if !ok || len(s) != 8 && len(s) != 14 || strings.Trim(s, "0123456789") != "" {
			return wMiss
		}
		return wDate{s + strings.Repeat("0", 14-len(s))}
	case 3, 6:
		var p [6]int64
		for i, a := range x.Args {
			c, ok := a.(*bsl.C)
			if !ok {
				return wMiss
			}
			if p[i], ok = c.V.(int64); !ok {
				return wMiss
			}
		}
		if p[0] < 1 || p[0] > 9999 || p[1] < 1 || p[1] > 12 || p[2] < 1 || p[2] > 31 || p[3] > 23 || p[4] > 59 ||
			p[5] > 59 {
			return wMiss
		}
		return wDate{fmt.Sprintf("%04d%02d%02d%02d%02d%02d", p[0], p[1], p[2], p[3], p[4], p[5])}
	}
	return wMiss
}
