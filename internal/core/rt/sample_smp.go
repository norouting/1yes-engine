// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/sample.py
package rt

import (
	"fmt"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
)

// smpCache – кеш samples (_samples): тело dcsresult.Samples.
type smpCache struct{ s *dcsresult.Samples }

// smpSamples – тело samples: заводится один раз; период – неделя от даты сеанса (не задана – от сегодня).
func (e *Engine) smpSamples() Samples {
	if e.smp.s == nil {
		var start base.PyDT
		if d := e.SessionDate; d != nil && d.S != base.EmptyDate.S {
			start = base.NewPyDT(smpInt(d.S[:4]), smpInt(d.S[4:6]), smpInt(d.S[6:8]), 0, 0, 0)
		} else {
			y, m, dd := time.Now().Date()
			start = base.NewPyDT(y, int(m), dd, 0, 0, 0)
		}
		e.smp.s = &dcsresult.Samples{Meta: e.metaRtOf, Enum: e.EnumList, Period: [2]base.PyDT{start, start.AddDays(6)}}
	}
	return e.smp.s
}

// smpValue – samples().value(types, n, key, title): текст значения поля по типам для записи n (с 1).
func (e *Engine) smpValue(types []string, n int, key, title string) string {
	e.smpSamples()
	return e.smp.s.Value(types, int64(n), key, title)
}

// smpDate – samples().date(n).strftime("%Y%m%d"): n-я дата периода примера.
func (e *Engine) smpDate(n int) string {
	e.smpSamples()
	d := e.smp.s.Date(int64(n))
	return dcsresult.StrfYear(d.Year()) + fmt.Sprintf("%02d%02d", d.Month(), d.Day())
}

// smpNumber – samples().number(key, n, f): число ресурса записи.
func (e *Engine) smpNumber(key string, n int, f string) float64 {
	return dcsresult.Number(key, int64(n), f)
}

// smpObjectTitle – samples().object_title(t): представление объекта ссылочного типа; ok = false – None.
func (e *Engine) smpObjectTitle(t string) (string, bool) {
	e.smpSamples()
	return e.smp.s.ObjectTitle(t)
}
