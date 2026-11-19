// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Остаток суммы при распределении запасов.
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtMovementDecimal(t *testing.T) {
	saved := base.Ext
	t.Cleanup(func() { base.Ext = saved })
	e := &Engine{sh: NewShared(), Movements: true, extRows: &BaseData{}}
	residual := func() base.Value {
		sum := e.Binop("-", 29234.44, 23387.57)
		return e.Binop("-", sum, 5846.87)
	}
	base.Ext = true
	if got := residual(); got != int64(0) {
		t.Fatalf("остаток после распределения: %v", got)
	}
	if got := e.Binop("-", e.Binop("+", 0.1, 0.2), 0.3); got != int64(0) {
		t.Fatalf("остаток после сложения: %v", got)
	}
	if got := e.Binop("-", e.Binop("*", 0.1, int64(3)), 0.3); got != int64(0) {
		t.Fatalf("остаток после умножения: %v", got)
	}
	if got := e.Binop("-", 5846.870000000001, 5846.87); got != 1e-12 {
		t.Fatalf("явно заданная малая разница: %v", got)
	}
	base.Ext = false
	if got := residual(); got == int64(0) {
		t.Fatal("Ext=false: исчезла двоичная погрешность оракула")
	}
	base.Ext = true
	e.extRows = nil
	if got := residual(); got == int64(0) {
		t.Fatal("без данных базы: изменилось поведение")
	}
}
