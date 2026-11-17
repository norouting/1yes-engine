// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Поведение сверх оракула (только Go): репо Python закрыто на запись с 28.10.2026, новое поведение ядра и слоёв –
// только здесь.
package base

import (
	"os"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
)

// Ext – новое поведение сверх оракула включено: продукт (engine-service) – всегда; стенд, эталоны оракула и engine
// dump – нет, иначе сверка порта с Python видела бы новое как расхождение (обзор с ним – ENGINE_GO_EXT=1). Место нового
// поведения – ветка `if base.Ext`, поведение порта рядом – как у Python, байт в байт; список – conform/EXT.md.
var Ext = os.Getenv("ENGINE_GO_EXT") == "1"

// реквизиты адресации задач (meta/ext_addressing.go), соседние строковые литералы (bsl/ext_strings.go)
func init() {
	meta.ExtOn = func() bool { return Ext }
	bsl.ExtOn = func() bool { return Ext }
}
