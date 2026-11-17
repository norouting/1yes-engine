// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ПустаяСтрока(X) в переборе – как Не ЗначениеЗаполнено(X).
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessBlank(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// правку закрывает проверка пустой строки: путь к ней – при заполненном реквизите
	mod := func(op string) string {
		return "Процедура П()\n\tЕсли ПустаяСтрока(Объект.Описание) Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tЕсли Объект.ЧекЛист.Количество() " + op + " 0 Тогда\n\t\tСообщить(\"Вопрос\");\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	find := func() string {
		fs, err := WitnessFindings(mod("<>"), mod("="), nil)
		if err != nil || len(fs) != 1 {
			t.Fatalf("находок %d, ошибка %v", len(fs), err)
		}
		var out []string
		for _, a := range fs[0].ExtAssume {
			out = append(out, string(canon.Encode(a.Data))+" "+string(canon.Encode(a.Values)))
		}
		return strings.Join(out, "; ")
	}
	base.Ext = true
	if got := find(); !strings.Contains(got, `{"Описание":"заполнено"}`) || strings.Contains(got, "пустаястрока") {
		t.Errorf("ранний выход по ПустаяСтрока – не данными «Описание = заполнено»: %s", got)
	}
	funcs := extBlankFuncs
	extBlankFuncs = map[string]bool{}
	if got := find(); !strings.Contains(got, `"пустаястрока(объект.описание)":false`) {
		t.Errorf("без механизма – вызов одним именем: %s", got)
	}
	extBlankFuncs = funcs
	for v, want := range map[any]bool{"": true, "  ": true, "А": false, nil: true, wEmpty: true, wFilled: false,
		int64(0): false} {
		if extBlankV(v) != want {
			t.Errorf("ПустаяСтрока(%v) – не %v", v, want)
		}
	}
}
