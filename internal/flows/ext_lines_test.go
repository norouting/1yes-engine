// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка в ветке, которую открытие формы не выбирает, – нажатие формы.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Открытие ставит реквизиту формы «Тип» значение «А» и настраивает форму; «Б» выбирает команда (ПоказатьБ →
// Переключить("Б") → Настроить). Правка – в ветке «Б»: процедуру исполнило открытие, а строку правки – нет; отчёт
// нажимает команду. Правка в ветке «А» (её исполнило открытие) – без нажатий.
func TestExtLineHit(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(a, b string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tТип = \"А\";\n\tНастроить();\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nПроцедура ПоказатьБ(Команда)\n\tПереключить(\"Б\");\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура Переключить(Знач Значение)\n\tТип = Значение;\n\tНастроить();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура Настроить()\n\tЕсли Тип = \"А\" Тогда\n\t\tЭлементы.Вид.Видимость = " + a + ";\n" +
			"\tИначеЕсли Тип = \"Б\" Тогда\n\t\tЭлементы.Вид.Видимость = " + b + ";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Тип" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
		`<Commands><Command name="ПоказатьБ" id="1"><Action>ПоказатьБ</Action></Command></Commands>`}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change",
		[]any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	for _, c := range []struct {
		name      string
		after     string
		wantPress bool
	}{
		{"ветка нажатия", mod("Истина", "Истина"), true},
		{"ветка открытия", mod("Ложь", "Ложь"), false},
	} {
		before := extFormWitRepo(t, mod("Истина", "Ложь"), extra...)
		after := extFormWitRepo(t, c.after, extra...)
		diffs := []canon.Obj{canon.O("old_path", extFormWitPath, "new_path", extFormWitPath)}
		text, _, err := Check(before, after, diffs, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(text, "нажать: ПоказатьБ"); got != c.wantPress {
			t.Errorf("%s: нажатие – %v:\n%s", c.name, got, text)
		}
		if !strings.Contains(text, "Вид · видимость") {
			t.Errorf("%s: нет «Вид · видимость»:\n%s", c.name, text)
		}
	}
}
