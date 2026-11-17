// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка за состоянием формы, которое сбрасывает сама команда, – нажатия
// сценария дважды.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessAgain(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(reset, set string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tФлаг = Истина;\n" +
			"КонецПроцедуры\n&НаКлиенте\nПроцедура КомандаСохранить(Команда)\n\tСохранить(Истина);\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Сохранить(Закрывать)\n\tЕсли Флаг Тогда\n\t\t" + reset +
			"\n\tИначеЕсли Закрывать Тогда\n\t\t" + set + "\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Флаг" id="2"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Commands><Command name="КомандаСохранить" id="5"><Action>КомандаСохранить</Action></Command></Commands>`}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаСохранить"})
	ran := map[Proc]bool{{extFormWitPath, "командасохранить"}: true, {extFormWitPath, "сохранить"}: true}
	run := func(reset string) string {
		before := extFormWitRepo(t, form(reset, `Объект.Вид = "А";`), extra...)
		after := extFormWitRepo(t, form(reset, `Объект.Вид = "Б";`), extra...)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"сохранить"})
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаСохранить)", ran}},
			NewRunner(before), NewRunner(after))
		return string(canon.Encode(got))
	}
	// флаг открытия сбрасывает первое нажатие – ветку правки исполняет второе
	if s := run("Флаг = Ложь;"); !strings.Contains(s, "(нажатия дважды)") || !strings.Contains(s, "«Б»") {
		t.Errorf("нет прогона с нажатиями дважды и изменением реквизита\n%s", s)
	}
	// флаг не сбрасывает ни одна исполненная процедура – второе нажатие идёт той же веткой, нажатия не повторяются
	if s := run("Сообщить(1);"); strings.Contains(s, "(нажатия дважды)") {
		t.Errorf("нажатия дважды без состояния, которое меняет сценарий\n%s", s)
	}
	// переключатель: первое нажатие ставит флаг и идёт первой веткой, «Иначе» исполняет второе
	form = func(_, set string) string {
		return "&НаКлиенте\nПроцедура КомандаСохранить(Команда)\n\tФлаг = Не Флаг;\n\tЕсли Флаг Тогда\n" +
			"\t\tСообщить(1);\n\tИначе\n\t\t" + set + "\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	ran = map[Proc]bool{{extFormWitPath, "командасохранить"}: true}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командасохранить"})
	before := extFormWitRepo(t, form("", `Объект.Вид = "А";`), extra...)
	after := extFormWitRepo(t, form("", `Объект.Вид = "Б";`), extra...)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаСохранить)", ran}},
		NewRunner(before), NewRunner(after))
	if s := string(canon.Encode(got)); !strings.Contains(s, "(нажатия дважды)") || !strings.Contains(s, "«Б»") {
		t.Errorf("нет прогона с нажатиями дважды у переключателя\n%s", s)
	}
	// два переключателя, каждый сбрасывает другой: «Иначе» (оба сняты) – второе нажатие той же команды подряд
	form = func(_, set string) string {
		return "&НаКлиенте\nПроцедура КомандаА(Команда)\n\tБ = Ложь;\n\tА = Не А;\n\tОбновить();\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура КомандаБ(Команда)\n\tА = Ложь;\n\tБ = Не Б;\n\tОбновить();\nКонецПроцедуры\n" +
			"&НаКлиенте\nПроцедура Обновить()\n\tЕсли А Тогда\n\t\tСообщить(1);\n\tИначеЕсли Б Тогда\n" +
			"\t\tСообщить(2);\n\tИначе\n\t\t" + set + "\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra = []string{`<Attribute name="А" id="2"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>` +
		`<Attribute name="Б" id="3"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Commands><Command name="КомандаА" id="5"><Action>КомандаА</Action></Command>` +
			`<Command name="КомандаБ" id="6"><Action>КомандаБ</Action></Command></Commands>`}
	ran = map[Proc]bool{{extFormWitPath, "командаа"}: true, {extFormWitPath, "командаб"}: true,
		{extFormWitPath, "обновить"}: true}
	edited = py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"обновить"})
	before = extFormWitRepo(t, form("", `Объект.Вид = "Х";`), extra...)
	after = extFormWitRepo(t, form("", `Объект.Вид = "У";`), extra...)
	got = extFormWitness(before, after, edited, []extWitBase{{with(spec, "press", []any{"КомандаА", "КомандаБ"}),
		"форма (нажать: КомандаА, КомандаБ)", ran}}, NewRunner(before), NewRunner(after))
	if s := string(canon.Encode(got)); !strings.Contains(s, "(нажатия дважды)") || !strings.Contains(s, "«У»") {
		t.Errorf("нет прогона с нажатиями дважды подряд у переключателей, которые сбрасывают друг друга\n%s", s)
	}
}
