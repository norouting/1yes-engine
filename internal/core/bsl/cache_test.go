// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package bsl

import "testing"

// Сброс кешей процесса: тот же текст после DropCaches разбирается заново (engine check serve между прогонами).
func TestDropCaches(t *testing.T) {
	text := "Процедура А()\nКонецПроцедуры\n"
	m := ModuleOf(text, "проба", false)
	if ModuleOf(text, "проба", false) != m {
		t.Fatal("модуль не из кеша")
	}
	e, err := Expression("1 + 2")
	if err != nil {
		t.Fatal(err)
	}
	DropCaches()
	if ModuleOf(text, "проба", false) == m {
		t.Fatal("после сброса – прежний модуль")
	}
	if got, _ := Expression("1 + 2"); got == e {
		t.Fatal("после сброса – прежнее выражение")
	}
}
