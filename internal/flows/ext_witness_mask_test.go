// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ветки других присваиваний той же цели в переборе «при X» – ложны.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Две ветки по неизвестным условиям добавляют строку участника с «Ответственный = Истина»; правка убирает поле во
// второй. «При» только условии правки первая ветка тоже может поставить Истину – значения поля строк до и после
// одинаковы; ветка первой ложна – изменение поля строк.
func TestExtWitnessMask(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(set string) string {
		return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n\tЕсли ЗначениеЗаполнено(ПараметрыСеанса.А) Тогда\n" +
			"\t\tСтрока = Объект.Участники.Добавить();\n\t\tСтрока.Пользователь = \"а\";\n" +
			"\t\tСтрока.Ответственный = Истина;\n\tКонецЕсли;\n\tЕсли ЗначениеЗаполнено(ПараметрыСеанса.Б) Тогда\n" +
			"\t\tСтрока = Объект.Участники.Добавить();\n\t\tСтрока.Пользователь = \"б\";\n" + set +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	before, after := extTsJoinRepo(t, mod("\t\tСтрока.Ответственный = Истина;\n")), extTsJoinRepo(t, mod(""))
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"заполнитьнасервере"})
	ra, rb := NewRunner(before), NewRunner(after)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"Заполнить"})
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
		for _, c := range list(mustGet(x, "changes")) {
			hit = hit || pstr(get(c, "kind")) == "строки" && strings.Contains(pstr(get(c, "key")), "Ответственный") &&
				strings.Contains(pstr(mustGet(x, "label")), "ПараметрыСеанса.А = пусто")
		}
	}
	if !hit {
		t.Errorf("нет прогона «при ПараметрыСеанса.А = пусто» с изменением поля строк\n%s", canon.Encode(got))
	}
}
