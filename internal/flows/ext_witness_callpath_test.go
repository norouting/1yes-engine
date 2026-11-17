// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): условия пути к месту вызова процедуры правки – в переборе «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Команда вызывает ИзСМС только в «Иначе» по неизвестному КаналПочта(); правка – в ИзСМС. Обе ветки ставят Вид:
// сценарий формы сливает пути, и правки не видно; «при КаналПочта() = Ложь» – изменение Вид.
func TestExtWitnessCallPath(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(v string) string {
		return "&НаКлиенте\nПроцедура Команда(Команда)\n\tЗаполнить();\nКонецПроцедуры\n\n" +
			"&НаСервере\nФункция КаналПочта()\n\tВозврат ПараметрыСеанса.Канал = 1;\nКонецФункции\n\n" +
			"&НаСервере\nПроцедура Заполнить()\n\tЕсли КаналПочта() Тогда\n\t\tИзПочты();\n\tИначе\n" +
			"\t\tИзСМС();\n\tКонецЕсли;\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ИзПочты()\n\tОбъект.Вид = \"Почта\";\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ИзСМС()\n\tОбъект.Вид = \"" + v + "\";\nКонецПроцедуры\n"
	}
	extra := []string{`<Commands><Command name="Команда" id="5"><Action>Команда</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, form("СМС"), extra...), extFormWitRepo(t, form("Другое"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"изсмс"})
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
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "КаналПочта() = Ложь") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"«СМС»","b":"«Другое»"`)
	}
	if !hit {
		t.Errorf("нет прогона «при КаналПочта() = Ложь» с изменением Вид\n%s", canon.Encode(got))
	}
	// место вызова не одно – условий нет; вызов без условий – тоже
	m := wModule("Процедура А()\n\tЕсли Х Тогда\n\t\tБ();\n\tКонецЕсли;\n\tБ();\nКонецПроцедуры\n\n" +
		"Процедура Б()\nКонецПроцедуры\n\nПроцедура В()\n\tГ();\nКонецПроцедуры\n\nПроцедура Г()\nКонецПроцедуры\n")
	if cp := extCallPath(m, "б"); len(cp) != 0 {
		t.Errorf("два места вызова Б – условия %v", cp)
	}
	if cp := extCallPath(m, "г"); len(cp) != 0 {
		t.Errorf("вызов Г без условий – условия %v", cp)
	}
}
