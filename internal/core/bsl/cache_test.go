// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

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
