// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/metrics.py
//
// Ширина текста так, как её измерит редактор форм (Roboto 12px во фронте). Откалибровано по авторазмерам 57 текстовых
// узлов реальных прототипов с прода: ширина ≈ 0,94 × Arial 13 + 3 px, погрешность ≤ 3,5 px. Без Arial – грубая
// оценка 6,6 px на символ.
package forms

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/fonts"
)

var textWCache sync.Map // строка → int (lru_cache Python: значения те же)

// textW – text_w(s): ширина текста в px (по строкам – самая широкая).
func textW(s string) int {
	if v, ok := textWCache.Load(s); ok {
		return v.(int)
	}
	lines := strings.Split(s, "\n")
	f := fonts.Get(13, "Arial", false)
	var out int
	if f == nil {
		m := 0
		for _, x := range lines {
			m = max(m, plen(x))
		}
		out = int(6.6*float64(m)) + 4
	} else {
		m := 0.0
		for _, x := range lines {
			m = max(m, f.Length(x))
		}
		out = int(0.94*m) + 4
	}
	textWCache.Store(s, out)
	return out
}

// textWAny – text_w(str(v)).
func textWAny(v any) int { return textW(pyStr(v)) }
