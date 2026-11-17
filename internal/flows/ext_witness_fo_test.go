// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «при X» с выключенной функциональной опцией – опцией сценария.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessFo – убранный Возврат в ветке «опция выключена» команды формы: опцию, которую сценарий не задал,
// исполнитель считает включённой, допущение «= Ложь» её не перекрывало; реквизит формы со значением опции и вызов
// опции в условии – опцией сценария.
func TestExtWitnessFo(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	commands := `<Commands><Command name="Заполнить" id="1"><Action>Заполнить</Action></Command></Commands>`
	flag := `<Attribute name="ИспользоватьГруппы" id="3"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`
	const create = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tИспользоватьГруппы = ПолучитьФункциональнуюОпцию(\"ИспользоватьГруппыПользователей\");\nКонецПроцедуры\n"
	cases := []struct{ name, cond, label string }{
		{"реквизит формы", "Не ИспользоватьГруппы", "при ИспользоватьГруппы = Ложь"},
		{"вызов в условии", "Не ПолучитьФункциональнуюОпцию(\"ИспользоватьГруппыПользователей\")",
			"при ПолучитьФункциональнуюОпцию(\"ИспользоватьГруппыПользователей\") = Ложь"},
	}
	for _, c := range cases {
		a := create + "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЕсли " + c.cond + " Тогда\n" +
			"\t\tПоказатьПредупреждение(, \"Группы выключены\");\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
		b := strings.Replace(a, "\t\tВозврат;\n", "\t\t//Возврат;\n", 1)
		before, after := extFormWitRepo(t, a, commands, flag), extFormWitRepo(t, b, commands, flag)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"заполнить"})
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{},
			"change", []any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
			"press", []any{"Заполнить"})
		label := "форма Документ.Тест.ФормаДокумента (нажать: Заполнить)"
		ran := map[Proc]bool{{extFormWitPath, "заполнить"}: true, {extFormWitPath, "присозданиинасервере"}: true}
		got := extFormWitness(before, after, edited, []extWitBase{{spec, label, ran}}, NewRunner(before),
			NewRunner(after))
		found := false
		for _, x := range got {
			found = found || strings.HasPrefix(pstr(mustGet(x, "label")), label+" "+c.label) &&
				len(list(mustGet(x, "changes"))) > 0
		}
		if !found {
			t.Errorf("%s: нет «%s» с изменением видимости\n%s", c.name, c.label, canon.Encode(got))
		}
	}
	fos := extModuleFos(wModule("Процедура А()\n\tХ = ПолучитьФункциональнуюОпцию(\"Один\");\n" +
		"\tЕсли Истина Тогда\n\t\tХ = ПолучитьФункциональнуюОпцию(\"Два\");\n\tКонецЕсли;\n" +
		"\tУ = GetFunctionalOption(\"Три\");\nКонецПроцедуры\n"))
	if fos["х"] != "" || fos["у"] != "Три" {
		t.Errorf("имена со значением опции: %v", fos)
	}
}
