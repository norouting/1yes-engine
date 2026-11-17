// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): булево допущение вызова своей функции – результат вызова.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Ранний выход по функции проверки, которая у сценария вычисляет Ложь: допущение «Проверить() = Истина» доводит до
// правки ниже.
func TestExtAssumeOwnCall(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tЕсли Не Проверить() Тогда\n\t\tВозврат;\n\tКонецЕсли;\n"
	tail := "КонецПроцедуры\n\n&НаСервере\nФункция Проверить()\n\tОтказ = Истина;\n\tВозврат Не Отказ;\nКонецФункции\n"
	before := extFormWitRepo(t, head+tail)
	after := extFormWitRepo(t, head+"\tЭлементы.Вид.Видимость = Ложь;\n"+tail)
	x, err := bsl.Expression("Проверить()")
	if err != nil {
		t.Fatal(err)
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"assume", []any{canon.O("module", []any{"form", "", "модуль формы"}, "values",
			canon.Obj{{K: bsl.ExprKey(x), V: true}})})
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		// порт: тело вычислило Ложь, допущение не действует – выход до правки
		if got := strings.Contains(text, "Вид · видимость"); got != ext {
			t.Errorf("Ext=%v: «Вид · видимость» – %v:\n%s", ext, got, text)
		}
	}
}
