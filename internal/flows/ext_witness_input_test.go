// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «при X» по реквизиту формы с полем – вводом в поле после открытия.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessInput(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// переключатель ставит модуль при создании («2» у нового объекта), видимость – по его значению; правка – в ветке
	// «0», до которой доходит только выбор пользователя
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tВосстановитьЗначение();\n" +
			"\tУстановитьВидимость();\nКонецПроцедуры\n\n&НаСервере\nПроцедура ВосстановитьЗначение()\n" +
			"\tЕсли ЗначениеЗаполнено(Объект.Вид) Тогда\n\t\tПереключатель = \"0\";\n\tИначе\n\t\tПереключатель = \"2\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n\n&НаКлиенте\nПроцедура ПереключательПриИзменении(Элемент)\n" +
			"\tУстановитьВидимость();\nКонецПроцедуры\n\n&НаСервере\nПроцедура УстановитьВидимость()\n" +
			"\tЕсли Переключатель = \"0\" Тогда\n\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	const attr = `<Attribute name="Переключатель" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`
	const field = `<RadioButtonField name="Переключатель" id="2"><DataPath>Переключатель</DataPath>` +
		`<Events><Event name="OnChange">ПереключательПриИзменении</Event></Events></RadioButtonField>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"установитьвидимость"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "установитьвидимость"}: true}
	run := func(extra ...string) []any {
		before, after := extFormWitRepo(t, mod("Ложь"), extra...), extFormWitRepo(t, mod("Истина"), extra...)
		return extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
			NewRunner(after))
	}
	hit := func(got []any) bool {
		for _, x := range got {
			label := pstr(mustGet(x, "label"))
			s := string(canon.Encode(mustGet(x, "changes")))
			if strings.Contains(label, `Переключатель = "0" (ввод)`) && strings.Contains(s, `"Вид"`) {
				return true
			}
		}
		return false
	}
	if got := run(attr, field); !hit(got) {
		t.Errorf("нет «при X» вводом в переключатель\n%s", canon.Encode(got))
	}
	// реквизит без поля на форме пользователь не вводит – ввода нет
	if got := run(attr); hit(got) {
		t.Errorf("ввод в реквизит без поля\n%s", canon.Encode(got))
	}
	// «заполнено» – вводом: без комментария команда выходит раньше правки (бенч многострочных мутантов 201:009)
	cmd := func(v string) string {
		return "&НаКлиенте\nПроцедура КомментарийПриИзменении(Элемент)\n\tЕсли НЕ ЗначениеЗаполнено(Комментарий) Тогда\n" +
			"\t\tСообщить(\"Укажите комментарий\");\n\t\tВозврат;\n\tКонецЕсли;\n\tЭлементы.Вид.Видимость = " + v +
			";\nКонецПроцедуры\n"
	}
	const cattr = `<Attribute name="Комментарий" id="3"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`
	const cfield = `<InputField name="Комментарий" id="3"><DataPath>Комментарий</DataPath>` +
		`<Events><Event name="OnChange">КомментарийПриИзменении</Event></Events></InputField>`
	cedited := py.NewDict[string, []string]()
	cedited.Set(extFormWitPath, []string{"комментарийприизменении"})
	before, after := extFormWitRepo(t, cmd("Ложь"), cattr, cfield), extFormWitRepo(t, cmd("Истина"), cattr, cfield)
	got := extFormWitness(before, after, cedited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "комментарийприизменении"}: true}}}, NewRunner(before), NewRunner(after))
	filled := false
	for _, x := range got {
		filled = filled || strings.Contains(pstr(mustGet(x, "label")), "Комментарий = заполнено (ввод)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !filled {
		t.Errorf("нет «при Комментарий = заполнено (ввод)»\n%s", canon.Encode(got))
	}
	base.Ext = false
	fs, _ := WitnessFindings(mod("Ложь"), mod("Истина"), nil)
	for _, f := range fs {
		if len(f.ExtAssume) > 0 {
			t.Errorf("без Ext – как у порта: %v", f.ExtAssume)
		}
	}
}
