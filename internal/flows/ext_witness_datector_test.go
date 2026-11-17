// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): Дата(...) с постоянными аргументами – постоянная дата перебора.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessDateCtor – правка «Д <> Дата(1,1,1)» → «Д <> Дата(1,1,2)», Д ядро не знает: прогон «при Д = пустая
// дата» решает иначе.
func TestExtWitnessDateCtor(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура КомандаОтметить(Команда)\n\tЕсли Параметры.Окончание <> Дата(" + v + ") Тогда\n" +
			"\t\tОбъект.Вид = \"А\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := `<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`
	before, after := extFormWitRepo(t, mod("1, 1, 1"), extra), extFormWitRepo(t, mod("1, 1, 2"), extra)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	runs := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range runs {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Параметры.Окончание") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона при Параметры.Окончание = пустая дата с изменением Вид\n%s", canon.Encode(runs))
	}
	for src, want := range map[string]any{"Дата(1, 1, 1)": wDate{"00010101000000"},
		"Дата(2024, 2, 29, 13, 5, 0)": wDate{"20240229130500"}, `Дата("20240101")`: wDate{"20240101000000"},
		"Дата(2024, 13, 1)": wMiss, "Дата(Г, 1, 1)": wMiss, `Дата("2024")`: wMiss} {
		e, err := bsl.Expression(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := wConst(e); got != want {
			t.Errorf("%s: %v, а не %v", src, got, want)
		}
	}
}
