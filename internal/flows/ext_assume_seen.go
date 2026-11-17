// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// NewAssumeSeen – итог допущений сценария spec (rt/ext_assume_seen.go): отмечают только прогоны с теми же
// допущениями – сценарий, до и после правки, другой объект и ввод на основании; перебор «при X» задаёт свои.
func NewAssumeSeen(spec Spec) *rt.AssumeSeen { return rt.NewAssumeSeen(assumeKey(spec)) }

func assumeKey(spec Spec) string { return string(canon.PyDumps(get(spec, "assume"), false)) }
