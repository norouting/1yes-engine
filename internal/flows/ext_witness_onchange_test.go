// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): состояние формы, которое ставит изменение другого поля, – вводом в это поле.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessOnChange – флаг формы сбрасывает обработчик создания, ставит – изменение поля «Имя», правка – в
// команде под флагом: данными до открытия флаг не поставить, только вводом в поле.
func TestExtWitnessOnChange(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tФлаг = Ложь;\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nПроцедура ИмяПриИзменении(Элемент)\n\tФлаг = Истина;\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tЕсли Флаг Тогда\n\t\tОбъект.Вид = \"" + v + "\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Флаг" id="7"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Attribute name="Имя" id="8"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
		`<InputField name="Имя" id="9"><DataPath>Имя</DataPath>` +
			`<Events><Event name="OnChange">ИмяПриИзменении</Event></Events></InputField>`,
		`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Флаг = Истина (после ввода в Имя)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона с вводом в поле, которое ставит флаг, и изменением Вид\n%s", canon.Encode(got))
	}
	// флаг, который обработчик открытия не трогает, – данными сценария, без ввода
	sets := map[string]map[string][]any{"флаг": {"имяприизменении": {true}}}
	onChange := map[string]string{"имяприизменении": "Имя"}
	vals := canon.Obj{{K: "флаг", V: true}}
	if pre, _ := extStateChange(vals, map[string]string{"флаг": "Флаг"}, sets, onChange,
		map[string]bool{"присозданиинасервере": true}, "командаотметить", nil); len(pre) != 0 {
		t.Errorf("ввод без обработчика открытия: %v", pre)
	}
}
