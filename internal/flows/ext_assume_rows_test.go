// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): допущение «Выборка.Следующий() = Истина» – одна строка выборки.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Текст по строкам выборки (как предупреждение о повторных заявках T8): с одной строкой цикл кончается, текст известен.
func TestExtAssumeRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	body := "\tЗапрос = Новый Запрос(\"ВЫБРАТЬ Т.Номер КАК Номер ИЗ Документ.Тест КАК Т\");\n" +
		"\tВыборка = Запрос.Выполнить().Выбрать();\n\tТекст = \"\";\n" +
		"\tПока Выборка.Следующий() Цикл\n\t\tТекст = Текст + Выборка.Номер + \";\";\n\tКонецЦикла;\n" +
		"\tЭлементы.Вид.Заголовок = Текст;\n"
	before, after := extFormWitRepo(t, head+"КонецПроцедуры\n"), extFormWitRepo(t, head+body+"КонецПроцедуры\n")
	key := func(s string) string {
		x, err := bsl.Expression(s)
		if err != nil {
			t.Fatal(err)
		}
		return bsl.ExprKey(x)
	}
	vals := canon.Obj{{K: key("Выборка.Следующий()"), V: true}, {K: key("Выборка.Номер"), V: "А1"}}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"assume", []any{canon.O("module", []any{"form", "", "модуль формы"}, "values", vals)})
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		// порт: Истина на каждый вызов, цикл до предела – текста нет
		if got := strings.Contains(text, "заголовок: нет → А1; ("); got != ext {
			t.Errorf("Ext=%v: «заголовок: нет → А1; (» – %v:\n%s", ext, got, text)
		}
	}
}
