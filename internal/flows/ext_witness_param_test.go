// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): флаг формы из параметра открытия – «при X» с параметром.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessParam(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tФлагКопирования = ЗначениеЗаполнено(Параметры.ЗначениеКопирования);\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура Команда(Команда)\n\tЕсли ФлагКопирования Тогда\n\t\tОбъект.Вид = \"" + v +
			"\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="ФлагКопирования" id="7"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Commands><Command name="Команда" id="5"><Action>Команда</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, form("Копия"), extra...), extFormWitRepo(t, form("Другое"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"команда"})
	ra, rb := NewRunner(before), NewRunner(after)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"Команда"})
	run, err := caught(ra, spec)
	if err != nil {
		t.Fatal(err)
	}
	brief, err := NewBrief(run, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", Ran(brief)}}, ra, rb)
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(форма открыта с параметром ЗначениеКопирования)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"«Копия»","b":"«Другое»"`)
	}
	if !hit {
		t.Errorf("нет прогона «при ФлагКопирования = Истина» с параметром и изменением Вид\n%s", canon.Encode(got))
	}
	// выражение, которое параметр делает ложным, – без параметра
	params := extModuleParams(wModule("Процедура П()\n\tБезКопии = Параметры.ЗначениеКопирования = Неопределено;\n" +
		"КонецПроцедуры\n"))
	if data, _ := extParamDerived(nil, canon.Obj{{K: "безкопии", V: true}}, params); len(data) != 0 {
		t.Errorf("«БезКопии = Параметры.X = Неопределено» при БезКопии = Истина – параметр передан: %v", data)
	}
	if data, _ := extParamDerived(nil, canon.Obj{{K: "безкопии", V: false}}, params); len(data) != 1 {
		t.Errorf("«БезКопии = Параметры.X = Неопределено» при БезКопии = Ложь – параметра нет: %v", data)
	}
}
