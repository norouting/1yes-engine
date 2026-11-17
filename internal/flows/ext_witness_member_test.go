// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поиск в списке констант процедуры – в переборе условием на аргумент.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessMember – правка под «Если Не Виды.Найти(Объект.Вид) = Неопределено», список – константы: у нового
// объекта вид пуст, допущение поиска известного не перекрывает – только вид из списка данными сценария.
func TestExtWitnessMember(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(use, v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tВиды = Новый Массив;\n" +
			"\tВиды.Добавить(\"Опт\");\n\tВиды.Добавить(\"Розница\");\n" + use +
			"\tЕсли Не Виды.Найти(Объект.Вид) = Неопределено Тогда // вид из списка\n" +
			"\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	before, after := extFormWitRepo(t, mod("", "Ложь")), extFormWitRepo(t, mod("", "Истина"))
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), `Объект.Вид = "Опт"`) &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при Объект.Вид = \"Опт\"» с видимостью Вид\n%s", canon.Encode(got))
	}
	// список, который уходит в вызов (его может поменять вызванная процедура), – не список констант
	if m := extMembers(mod("\tДополнить(Виды);\n", "Ложь")); len(m) != 0 {
		t.Errorf("список, переданный в вызов, – список констант: %v", m)
	}
	if m := extMembers(mod("\tВиды.Добавить(Объект.Вид);\n", "Ложь")); len(m) != 0 {
		t.Errorf("список с неконстантой – список констант: %v", m)
	}
}
