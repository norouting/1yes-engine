// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): реквизит формы, который видит пользователь, – пункт отчёта.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormShown(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(body string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			body + "КонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Сумма" id="2"><Type><v8:Type>xs:decimal</v8:Type></Type></Attribute>`
	const field = `<InputField name="ПолеСумма" id="5"><DataPath>Сумма</DataPath></InputField>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	// service изменения реквизита name: "" – изменения нет
	service := func(a, b, name string, extra ...string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(a), extra...))
		rb := NewRunner(extFormWitRepoFiles(t, mod(b), extra...))
		for _, c := range list(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")) {
			if k := list(mustGet(c, "key")); pyEq(mustGet(c, "kind"), "реквизит") && pyEq(k[len(k)-1], name) {
				if truthy(mustGet(c, "service")) {
					return "служебный"
				}
				return "виден"
			}
		}
		return ""
	}
	base.Ext = true
	if got := service("\tСумма = 1;\n", "\tСумма = 2;\n", "Сумма", attr, field); got != "виден" {
		t.Errorf("реквизит в поле формы: %q", got)
	}
	if got := service("\tСумма = 1;\n", "\tСумма = 2;\n", "Сумма", attr); got != "служебный" {
		t.Errorf("реквизит без поля – служебный, как у порта: %q", got)
	}
	base.Ext = false
	if got := service("\tСумма = 1;\n", "\tСумма = 2;\n", "Сумма", attr, field); !strings.Contains(got, "служебный") {
		t.Errorf("без Ext – как у порта: %q", got)
	}
}
