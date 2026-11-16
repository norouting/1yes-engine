// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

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
