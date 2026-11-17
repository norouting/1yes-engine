// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext): итоги проверки компиляции, которые переживают процесс (CompileDisk), – те же,
// что у ModuleCompileErrs; другой текст, вид модуля или набор входов – другой ключ.
package rt

import (
	"reflect"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestCompileDisk(t *testing.T) {
	mod := func(kind, text string) *base.ModuleCtx {
		return base.NewModuleCtx(kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
	}
	bad := mod("common", "Процедура П()\n\tНетТакойПроцедуры();\nКонецПроцедуры\n")
	scope := &VarScope{Common: py.NewDict[string, string]()}
	in := CompileIn{Scope: scope}
	want := ModuleCompileErrs(bad, in)
	if len(want) == 0 {
		t.Fatal("нет ошибки у вызова неизвестной процедуры")
	}
	d := NewCompileDisk(nil)
	if got := d.moduleErrs(bad, in); !reflect.DeepEqual(got, want) {
		t.Fatalf("первая проверка: %v, ждали %v", got, want)
	}
	saved := d.Added()
	if len(saved) != 1 || d.Added() != nil {
		t.Fatalf("прибавилось: %v", saved)
	}
	// новый процесс с теми же итогами: проверка не считается заново
	d = NewCompileDisk(saved)
	if got := d.moduleErrs(bad, in); !reflect.DeepEqual(got, want) {
		t.Fatalf("готовые итоги: %v, ждали %v", got, want)
	}
	if hits, misses := d.Stats(); hits != 1 || misses != 0 || d.Added() != nil {
		t.Fatalf("готовых %d, новых %d", hits, misses)
	}
	// другой текст, вид модуля, набор входов – посчитать
	good := mod("common", "Процедура П()\nКонецПроцедуры\n")
	if got := d.moduleErrs(good, in); len(got) != 0 {
		t.Fatalf("модуль без ошибок: %v", got)
	}
	d.moduleErrs(mod("session", "Процедура П()\n\tНетТакойПроцедуры();\nКонецПроцедуры\n"), in)
	d.moduleErrs(bad, CompileIn{})
	if hits, misses := d.Stats(); hits != 0 || misses != 3 || len(d.Added()) != 4 {
		t.Fatalf("готовых %d, новых %d", hits, misses)
	}
	if _, ok := compileDiskKey(&base.ModuleCtx{Kind: "common"}, in); ok {
		t.Fatal("ключ у модуля без текстов")
	}
}
