// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): каскад запасных вызовов – допущение у каждого вызова, не у имени.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessReassign(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// второй Возврат убран: результат – третий поиск, а не второй
	mod := func(ret string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tОбъект.Вид = Активность();\nКонецПроцедуры\n\n&НаСервере\nФункция Активность()\n" +
			"\tА = Поиск(1);\n\tЕсли Не А = Неопределено Тогда\n\t\tВозврат А;\n\tКонецЕсли;\n" +
			"\tА = Поиск(2);\n\tЕсли Не А = Неопределено Тогда\n\t\t" + ret + "\n\tКонецЕсли;\n" +
			"\tА = Поиск(3);\n\tЕсли Не А = Неопределено Тогда\n\t\tВозврат А;\n\tКонецЕсли;\n" +
			"КонецФункции\n\n&НаСервере\nФункция Поиск(Н)\n\tВозврат Объект.Вид;\nКонецФункции\n"
	}
	a, b := mod("Возврат А;"), mod("// Возврат А;")
	// перебор: допущения – у вызовов «Поиск(1)» (пусто) и «Поиск(2)» (заполнено), имени «А» нет
	fs, err := WitnessFindings(a, b, nil)
	if err != nil || len(fs) == 0 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	s := string(canon.Encode(fs[0].Canon()))
	if !strings.Contains(s, `"поиск(2)":"заполнено"`) || strings.Contains(s, `"а"`) {
		t.Errorf("допущение не у вызова каскада\n%s", s)
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"активность"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true, {extFormWitPath, "активность"}: true}
	before, after := extFormWitRepo(t, a), extFormWitRepo(t, b)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		hit = hit || strings.Contains(label, "Поиск(2) = заполнено") && strings.Contains(label, "Поиск(1) = пусто") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"заполнено","b":"Неопределено"`)
	}
	if !hit {
		t.Errorf("нет «при X», где срабатывает убранный Возврат\n%s", canon.Encode(got))
	}
	// имя, которое передают аргументом (его может поставить вызванная процедура), – как раньше: допущение у имени
	byRef := strings.Replace(a, "\tА = Поиск(2);\n", "\tА = Поиск(2);\n\tПоиск(А);\n", 1)
	if fs, err = WitnessFindings(byRef, strings.Replace(byRef, "\t\tВозврат А;\n\tКонецЕсли;\n\tА = Поиск(3)",
		"\t\t// Возврат А;\n\tКонецЕсли;\n\tА = Поиск(3)", 1), nil); err != nil || len(fs) == 0 {
		t.Fatalf("аргумент: находок %d, ошибка %v", len(fs), err)
	}
	if s = string(canon.Encode(fs[0].Canon())); !strings.Contains(s, `"а":"заполнено"`) {
		t.Errorf("имя-аргумент подставлено вызовом\n%s", s)
	}
}
