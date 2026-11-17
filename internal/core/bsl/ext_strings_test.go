// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): соседние строковые литералы, метки, переход и «1.» – случаи проб CheckConfig
// 8.3.27 cprobe45–46, cprobe48, cprobe50.
package bsl

import (
	"fmt"
	"testing"
)

func TestExtStrJoin(t *testing.T) {
	saved := ExtOn
	defer func() { ExtOn = saved }()
	text := "Процедура П(А = \"а\" \"б\")\n\tВызватьИсключение \"в\"\n\n\t// к\n\t\"г\" \"\";\nКонецПроцедуры\n"
	ExtOn = func() bool { return false }
	if _, err := ParseProc(text, 1, false); err == nil {
		t.Fatal("без Ext разбор должен не брать (как Python)")
	}
	ExtOn = func() bool { return true }
	ast, err := ParseProc(text, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%v %v", ast.Params[0].Default, ast.Body[0].(*Raise).X)
	if want := "&{аб} &{вг}"; got != want {
		t.Errorf("%s, ждали %s", got, want)
	}
}

func TestExtLabelGotoNum(t *testing.T) {
	saved := ExtOn
	defer func() { ExtOn = saved }()
	for _, c := range []struct {
		name, body string
		python, ext bool // разбор берёт: без Ext (как Python), с Ext (как 1С)
	}{
		{"метки подряд", "\t~М:\n\t~Н:\n\tА = 1;\n", false, true},
		{"оператор за меткой в строке", "\t~М: А = 1\n", false, true},
		{"метка с «;»", "\tПерейти ~М;\n\t~М: ;\n", true, true},
		{"оператор перед меткой без «;»", "\tА = 1\n\t~М:\n", false, false},
		{"Перейти перед меткой без «;»", "\tПерейти ~М\n\t~М:\n", true, false},
		{"Перейти в конце блока", "\tЕсли Истина Тогда\n\t\tПерейти ~М\n\tКонецЕсли;\n\t~М:\n", true, true},
		{"строки через #Область", "\tА = \"а\"\n#Область О\n\t\"б\";\n#КонецОбласти\n", false, false},
		{"строки через пустую строку", "\tА = \"а\"\n\n\t\"б\";\n", false, true},
		{"«1.» – число", "\tА = 1.;\n\tБ = (2.);\n\tЕсли А > 0. Тогда\n\tКонецЕсли;\n\tВ = А > 0. И Б < 1.;\n", false, true},
		{"«1.А» – свойство", "\tА = 1.А;\n", true, true},
	} {
		text := "Процедура П()\n" + c.body + "КонецПроцедуры\n"
		for _, on := range []bool{false, true} {
			ExtOn = func() bool { return on }
			_, err := ParseProc(text, 1, false)
			if want := map[bool]bool{false: c.python, true: c.ext}[on]; (err == nil) != want {
				t.Errorf("%s (Ext %v): ошибка разбора %v, ждали разбор %v", c.name, on, err, want)
			}
		}
	}
}
