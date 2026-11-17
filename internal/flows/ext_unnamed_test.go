// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): код добавил элемент с неизвестным именем – Элементы.Найти другого имени
// неизвестна, обращение по имени пути не обрывает, свойства такого элемента – в итоге.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtUnnamed – ПриСозданииНаСервере добавляет кнопку с именем из параметра (общий модуль строит имена из данных):
// «Элементы.КнопкаА.Видимость» правка меняет – изменение видно и без проверки (путь не обрывается), и под
// «Если Элементы.Найти("КнопкаА") <> Неопределено» – прогоном «при X».
func TestExtUnnamed(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const add = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tК = Элементы.Добавить(\"Кнопка\" + Параметры.Имя, Тип(\"КнопкаФормы\"));\n"
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	mod := func(v string) string {
		return add + "\tЭлементы.КнопкаА.Видимость = " + v + ";\nКонецПроцедуры\n"
	}
	x := extRunPair(spec, "сценарий формы", "variant", NewRunner(extFormWitRepo(t, mod("Ложь"))),
		NewRunner(extFormWitRepo(t, mod("Истина"))), edited)
	got := string(canon.Encode(mustGet(x, "changes")))
	if !strings.Contains(got, `["КнопкаА","видимость"],"a":"Ложь","b":"Истина"`) {
		t.Errorf("видимость элемента, которого нет в Form.xml, при добавленных с неизвестным именем\n%s", got)
	}
	// под проверкой Найти – прогон «при Элементы.Найти(...) = заполнено»
	mod = func(v string) string {
		return add + "КонецПроцедуры\n\n&НаСервере\nПроцедура КомандаОтметить(Команда)\n" +
			"\tЕсли Элементы.Найти(\"КнопкаА\") <> Неопределено Тогда\n\t\tЭлементы.КнопкаА.Видимость = " + v + ";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := `<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`
	before, after := extFormWitRepo(t, mod("Ложь"), extra), extFormWitRepo(t, mod("Истина"), extra)
	edited = py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec = with(spec, "press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	runs := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range runs {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Найти") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `["КнопкаА","видимость"]`)
	}
	if !hit {
		t.Errorf("нет прогона при Элементы.Найти(\"КнопкаА\") = заполнено с изменением видимости\n%s", canon.Encode(runs))
	}
	// без элементов с неизвестным именем – как раньше: Найти – Неопределено, ветки нет
	mod = func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура КомандаОтметить(Команда)\n" +
			"\tЕсли Элементы.Найти(\"КнопкаА\") <> Неопределено Тогда\n\t\tЭлементы.КнопкаА.Видимость = " + v + ";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	before, after = extFormWitRepo(t, mod("Ложь"), extra), extFormWitRepo(t, mod("Истина"), extra)
	x = extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
	if got := list(mustGet(x, "changes")); len(got) != 0 {
		t.Errorf("элемента нет и код имён не строил – разница\n%s", canon.Encode(got))
	}
}
