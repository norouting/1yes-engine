// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): исключение в переименованной процедуре – не изменение.
package flows

import (
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtRaiseRename(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	proc := func(name, body string) string {
		return "Процедура " + name + "()\n" + body + "КонецПроцедуры\n\n"
	}
	raise := "\tЕсли Номер = \"1\" Тогда\n\t\tВызватьИсключение \"Неверный номер\";\n\tКонецЕсли;\n"
	head := func(calls string) string {
		return "Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n" + calls + "КонецПроцедуры\n\n"
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	pair := func(textA, textB string, names ...string) canon.Obj {
		before := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: textA})
		after := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: textB})
		edited := py.NewDict[string, []string]()
		edited.Set(obj, names)
		return extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
	}
	raises := func(textA, textB string, names ...string) int {
		x := pair(textA, textB, names...)
		n := 0
		for _, c := range list(mustGet(x, "changes")) {
			if pyEq(mustGet(c, "kind"), "исключение") {
				n++
			}
		}
		return n
	}
	// переименование: та же проверка под новым именем – изменений исключения нет
	if n := raises(head("\tПроверитьь();\n")+proc("Проверитьь", raise), head("\tПроверить();\n")+proc("Проверить", raise),
		"передзаписью", "проверитьь", "проверить"); n != 0 {
		t.Errorf("переименование: изменений исключения %d, ждали 0", n)
	}
	// перенос проверки в процедуру, которая была и до правки, – два изменения, как раньше
	if n := raises(head("\tА();\n\tБ();\n")+proc("А", raise)+proc("Б", ""),
		head("\tА();\n\tБ();\n")+proc("А", "")+proc("Б", raise), "а", "б"); n != 2 {
		t.Errorf("перенос: изменений исключения %d, ждали 2", n)
	}
	// исключение в процедуре, которой не было до правки, – с пометкой; в процедуре, которая была, – без неё
	only := func(x canon.Obj) []bool {
		var out []bool
		for _, c := range list(mustGet(x, "changes")) {
			if pyEq(mustGet(c, "kind"), "исключение") {
				out = append(out, truthy(get(c, extOnlyKey)))
			}
		}
		return out
	}
	if got := only(pair(head(""), head("\tНовая();\n")+proc("Новая", raise), "передзаписью", "новая")); len(got) != 1 ||
		!got[0] {
		t.Errorf("новая процедура: пометки %v, ждали [true]", got)
	}
	if got := only(pair(head("\tБ();\n")+proc("Б", ""), head("\tБ();\n")+proc("Б", raise), "б")); len(got) != 1 ||
		got[0] {
		t.Errorf("прежняя процедура: пометки %v, ждали [false]", got)
	}
	// пара из разных прогонов (вызов напрямую старой – до правки, новой – после) – склеена; перенос в прежнюю – нет
	ob := func(proc, a, b string, only bool, i int) *obs {
		return &obs{kind: "исключение", key: []any{"Из кода: вызов", "Неверный номер", "МО." + proc}, a: a, b: b,
			obj: "Документ.Тест", where: where{kind: "ctx", i: i}, extOnly: only}
	}
	renamed := []*obs{ob("Старая", "да?", "нет", true, 0), ob("Новая", "нет", "да?", true, 1)}
	if got := extRenamedObs(renamed); len(got) != 0 {
		t.Errorf("переименование по прогонам: осталось %d, ждали 0", len(got))
	}
	moved := []*obs{ob("А", "да?", "нет", false, 0), ob("Б", "нет", "да?", false, 1)}
	if got := extRenamedObs(moved); len(got) != 2 {
		t.Errorf("перенос по прогонам: осталось %d, ждали 2", len(got))
	}
}
