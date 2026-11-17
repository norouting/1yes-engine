// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле, которое меняет сценарий формы, – значением перебора реквизита.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessChange – убранный Возврат после ветки «поле очищено» в обработчике изменения: сценарий «изменить:
// ПолеВид» вводил «заполнено» поверх значения перебора, ветка не исполнялась; поле (имя не совпадает с реквизитом) –
// значением перебора, подпись – «(ввод)».
func TestExtWitnessChange(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	field := `<InputField name="ПолеВид" id="5"><DataPath>Объект.Вид</DataPath>` +
		`<Events><Event name="OnChange">ПолеВидПриИзменении</Event></Events></InputField>`
	const a = "&НаКлиенте\nПроцедура ПолеВидПриИзменении(Элемент)\n\tВидПриИзмененииНаСервере();\nКонецПроцедуры\n" +
		"&НаСервере\nПроцедура ВидПриИзмененииНаСервере()\n\tЕсли Не ЗначениеЗаполнено(Объект.Вид) Тогда\n" +
		"\t\tЭлементы.Вид.Видимость = Ложь;\n\t\tВозврат;\n\tКонецЕсли;\n\tЭлементы.Вид.Видимость = Истина;\n" +
		"КонецПроцедуры\n"
	b := strings.Replace(a, "\t\tВозврат;\n", "\t\t//Возврат;\n", 1)
	before, after := extFormWitRepo(t, a, field), extFormWitRepo(t, b, field)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"видприизменениинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", "ФормаДокумента", "existing", false, "data", canon.Obj{},
		"change", []any{[]any{"ПолеВид", Filled}}, "write", false, "post", false, "session_date", nil,
		"fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "полевидприизменении"}: true,
		{extFormWitPath, "видприизменениинасервере"}: true}
	label := "форма Документ.Тест.ФормаДокумента (изменить: ПолеВид)"
	got := extFormWitness(before, after, edited, []extWitBase{{spec, label, ran}}, NewRunner(before), NewRunner(after))
	found := false
	for _, x := range got {
		l := pstr(mustGet(x, "label"))
		found = found || strings.HasPrefix(l, label+" при Объект.Вид = ") && strings.HasSuffix(l, " (ввод)") &&
			len(list(mustGet(x, "changes"))) > 0
	}
	if !found {
		t.Errorf("нет «при X» с вводом пустого поля и изменением видимости\n%s", canon.Encode(got))
	}
	// поле не реквизита объекта, строки табличной части и «заполнено» – ввод как был
	attrs := extChangeAttrs(before, after, spec)
	if len(attrs) != 1 || attrs["вид"] != "ПолеВид" {
		t.Errorf("поля сценария: %v", attrs)
	}
	ch := []any{[]any{"ПолеВид", Filled}}
	for _, v := range []any{Filled, []canon.Obj{{}}} {
		if out, typed := extChangeData(ch, canon.Obj{{K: "Вид", V: v}}, attrs); len(typed) != 0 ||
			!pyEq(list(out[0])[1], Filled) {
			t.Errorf("значение %v: ввод %s", v, canon.Encode(out))
		}
	}
	if out, typed := extChangeData(ch, canon.Obj{{K: "Вид", V: ""}}, attrs); !typed["вид"] ||
		!pyEq(list(out[0])[1], "") {
		t.Errorf("пустое: ввод %s", canon.Encode(out))
	}
}
