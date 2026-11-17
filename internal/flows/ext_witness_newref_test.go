// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ветка нового объекта в процедуре, которую исполнил записанный, – «при X» на
// новом объекте.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessNewRef – правка в команде под «Если Объект.Ссылка.Пустая()», сценарий – записанный объект: ядро знает
// ссылку непустой – прогон «при Объект.Ссылка.Пустая() = Истина» идёт на новом объекте.
func TestExtWitnessNewRef(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура КомандаОтметить(Команда)\n\tЕсли Объект.Ссылка.Пустая() Тогда\n" +
			"\t\tОбъект.Вид = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (записанный) (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "форма (новый) (нажать: КомандаОтметить) при") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона на новом объекте при Объект.Ссылка.Пустая() = Истина с изменением Вид\n%s", canon.Encode(got))
	}
	names := canon.Obj{{K: "к", V: "Не ЗначениеЗаполнено(Объект.Ссылка)"}}
	if extWitNewRef(spec, canon.Obj{{K: "к", V: false}}, names) {
		t.Errorf("Не ЗначениеЗаполнено – не проверка «новый» в таблице")
	}
	names = canon.Obj{{K: "к", V: "ЗначениеЗаполнено(Объект.Ссылка)"}}
	if !extWitNewRef(spec, canon.Obj{{K: "к", V: false}}, names) || extWitNewRef(spec, canon.Obj{{K: "к", V: true}}, names) {
		t.Errorf("ЗначениеЗаполнено(Объект.Ссылка) = Ложь – новый, Истина – нет")
	}
	if extWitNewRef(with(spec, "existing", false), canon.Obj{{K: "к", V: false}}, names) {
		t.Errorf("сценарий нового объекта – и так новый")
	}
	// зеркально: «Если Не Объект.Ссылка.Пустая()», сценарий – новый объект: «при X» на записанном
	mod = func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура КомандаОтметить(Команда)\n\tЕсли Не Объект.Ссылка.Пустая() Тогда\n" +
			"\t\tОбъект.Вид = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	before, after = extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	got = extFormWitness(before, after, edited, []extWitBase{{with(spec, "existing", false),
		"форма (нажать: КомандаОтметить)", ran}}, NewRunner(before), NewRunner(after))
	hit = false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "форма (нажать: КомандаОтметить) (записанный) при") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона на записанном объекте при Объект.Ссылка.Пустая() = Ложь с изменением Вид\n%s",
			canon.Encode(got))
	}
	if extWitOldRef(with(spec, "existing", false), canon.Obj{{K: "к", V: false}}, names,
		map[Proc]bool{{extFormWitPath, "командаотметить"}: true}, extFormWitPath, "КомандаОтметить") {
		t.Errorf("процедуру исполнил сценарий записанного – его «при X» и так есть")
	}
}
