// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): параметр процедуры правки – значением вызова из обработчика изменения поля.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessCaller – процедуру правки при создании формы зовут с Истина, из обработчика изменения поля «Имя» – без
// аргумента (по умолчанию Ложь); правка решает иначе только при Ложь: ввод в поле перед сценарием.
func TestExtWitnessCaller(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(op string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tПрочитать(Истина);\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nПроцедура ИмяПриИзменении(Элемент)\n\tПрочитать();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура Прочитать(Знач Полное = Ложь)\n\tИзм = Ложь;\n" +
			"\tЕсли Изм " + op + " Не Полное Тогда\n\t\tОбъект.Вид = \"А\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Имя" id="8"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
		`<InputField name="Имя" id="9"><DataPath>Имя</DataPath>` +
			`<Events><Event name="OnChange">ИмяПриИзменении</Event></Events></InputField>`}
	before, after := extFormWitRepo(t, mod("И"), extra...), extFormWitRepo(t, mod("ИЛИ"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"прочитать"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "прочитать"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Полное = Ложь (после ввода в Имя)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона с вводом в поле, обработчик которого зовёт правку с Ложь, и изменением Вид\n%s",
			canon.Encode(got))
	}
	// литерал другого значения, вызов не из обработчика поля – ввода нет
	lits := map[string]map[string]map[string][]any{"прочитать": {"полное": {"имяприизменении": {true},
		"присозданиинасервере": {false}}}}
	onChange := map[string]string{"имяприизменении": "Имя"}
	if pre, _ := extCallerChange(canon.Obj{{K: "полное", V: false}}, "Прочитать", lits, onChange, nil); len(pre) != 0 {
		t.Errorf("ввод в поле, обработчик которого передаёт другое значение: %v", pre)
	}
	// аргумент пропущен – значение по умолчанию; пропущен и параметр без значения по умолчанию – не литерал
	mb := wModule("Процедура П(А = 1, Б)\nКонецПроцедуры\nПроцедура В()\n\tП(, 2);\n\tП();\nКонецПроцедуры\n")
	l := extCallLits(mb)
	if g := l["п"]["а"]["в"]; len(g) != 2 || g[0] != int64(1) || g[1] != int64(1) {
		t.Errorf("значение по умолчанию у пропущенного аргумента: %v", l)
	}
	if g := l["п"]["б"]["в"]; len(g) != 1 || g[0] != int64(2) {
		t.Errorf("литерал аргумента: %v", l)
	}
}
