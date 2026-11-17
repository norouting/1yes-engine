// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): булево допущение Модифицированность формы – вместо значения по соглашению.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Ветка «Если Модифицированность Тогда»: с открытия формы – Ложь (base.Ext, journal.go), допущение «Модифицированность =
// Истина» доводит до правки; код сам присвоил свойство – допущение не действует.
func TestExtAssumeFormState(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		name, pre, key string
		want           bool
	}{
		{"имя", "", "Модифицированность", true},
		{"ЭтаФорма", "", "ЭтаФорма.ТолькоПросмотр", true},
		{"ЭтотОбъект", "", "ЭтотОбъект.Модифицированность", true},
		{"присвоил код", "\tМодифицированность = Ложь;\n", "Модифицированность", false},
	} {
		head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" + c.pre +
			"\tЕсли " + c.key + " Тогда\n"
		tail := "\tКонецЕсли;\nКонецПроцедуры\n"
		before := extFormWitRepo(t, head+"\t\tЭлементы.Вид.Видимость = Истина;\n"+tail)
		after := extFormWitRepo(t, head+"\t\tЭлементы.Вид.Видимость = Ложь;\n"+tail)
		x, err := bsl.Expression(c.key)
		if err != nil {
			t.Fatal(err)
		}
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change",
			[]any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
			"assume", []any{canon.O("module", []any{"form", "", "модуль формы"}, "values",
				canon.Obj{{K: bsl.ExprKey(x), V: true}})})
		base.Ext = true
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(text, "Вид · видимость"); got != c.want {
			t.Errorf("%s: «Вид · видимость» – %v:\n%s", c.name, got, text)
		}
	}
}
