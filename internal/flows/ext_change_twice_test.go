// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): обработчик изменения поля, который помнит прошлый ввод, – поле меняется
// дважды.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtChangeTwice(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const field = `<InputField name="ВидВвод" id="5"><DataPath>Объект.Вид</DataPath><Events>` +
		`<Event name="OnChange">ВидПриИзменении</Event></Events></InputField>`
	const attr = `<Attribute name="Прошлый" id="3"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`
	for _, c := range []struct {
		name, body, label string
		changes           bool
	}{
		// ветка по прошлому вводу: первый ввод видит Прошлый пустым, второй – прошлым значением (бенч мутантов 65:019)
		{"помнит прошлый ввод", "\tЕсли Не ПустаяСтрока(Прошлый) И Прошлый <> Объект.Вид Тогда\n" +
			"\t\tЭлементы.Вид.Видимость = %s;\n\tКонецЕсли;\n\tПрошлый = Объект.Вид;\n", "(изменить: ВидВвод дважды)", true},
		{"без памяти", "\tЕсли Не ПустаяСтрока(Объект.Вид) Тогда\n\t\tЭлементы.Вид.Видимость = %s;\n\tКонецЕсли;\n",
			"(изменить: ВидВвод)", true},
	} {
		mod := func(v string) map[string]string {
			return map[string]string{extFormWitPath: "&НаСервере\n" +
				"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n&НаКлиенте\n" +
				"Процедура ВидПриИзменении(Элемент)\n" + strings.Replace(c.body, "%s", v, 1) + "КонецПроцедуры\n"}
		}
		before := extFormWitRepoFiles(t, mod("Ложь"), field, attr)
		after := extFormWitRepoFiles(t, mod("Истина"), field, attr)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"видприизменении"})
		out, _ := extReach(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after), "Документ.Тест",
			"ФормаДокумента")
		if len(out) != 1 || !strings.HasSuffix(pstr(mustGet(out[0], "label")), c.label) ||
			(len(list(mustGet(out[0], "changes"))) > 0) != c.changes {
			t.Errorf("%s: ждали %q, изменения %v\n%s", c.name, c.label, c.changes, canon.Encode(out))
		}
	}
	for _, c := range []struct {
		text string
		want bool
	}{
		{"Процедура П(Элемент)\n\tЕсли Прошлый <> Объект.Вид Тогда\n\tКонецЕсли;\n\tПрошлый = Объект.Вид;\nКонецПроцедуры", true},
		{"Процедура П(Элемент)\n\tСчетчик = Счетчик + 1;\nКонецПроцедуры", true},
		{"Процедура П(Элемент)\n\tА = 1;\n\tБ = А;\n\tА = Б;\nКонецПроцедуры", false},
		{"Процедура П(Элемент)\n\tЭлемент = Элемент.Родитель;\nКонецПроцедуры", false},
		{"Процедура П(Элемент)\n\tПерем Х;\n\tБ = Х;\n\tХ = 1;\nКонецПроцедуры", false},
		{"Процедура П(Элемент)\n\tОбновить();\n\tОбновить = 1;\nКонецПроцедуры", false},
	} {
		if got := extReadsBeforeSet(&impProc{Name: "П", Line: 1, Text: c.text}); got != c.want {
			t.Errorf("extReadsBeforeSet(%q) = %v, ждали %v", c.text, got, c.want)
		}
	}
}
