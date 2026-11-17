// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): накопитель процедуры – в переборе суммой условий пополнений.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessAccum – правка под «Если Список.Количество() > 0 Тогда», список пополняет проверка вида: у нового
// документа вид пуст, «при Список.Количество() = 1» список не перекрывает – нужен прогон с видом «Особый» (бенч
// мутантов 72:012).
func TestExtWitnessAccum(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(v string) string {
		return "&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tСписок = Новый Массив;\n" +
			"\tЕсли ЗначениеЗаполнено(Объект.Вид) Тогда\n\t\tЕсли Объект.Вид = \"Особый\" Тогда\n" +
			"\t\t\tСписок.Добавить(Объект.Вид);\n\t\tИначе\n\t\t\tВозврат;\n\t\tКонецЕсли;\n\tКонецЕсли;\n" +
			"\tЕсли Список.Количество() > 0 Тогда\n\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	cmd := `<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`
	repo := func(text string) map[string]string { return map[string]string{extFormWitPath: text} }
	before := extFormWitRepoFiles(t, repo(form("Ложь")), cmd)
	after := extFormWitRepoFiles(t, repo(form("Истина")), cmd)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Особый") && len(list(mustGet(x, "changes"))) > 0
	}
	if !hit {
		t.Errorf("нет прогона с видом «Особый», в котором правка меняет видимость\n%s", canon.Encode(got))
	}
	const head = "Процедура П(Параметр)\n\tСписок = Новый Массив;\n"
	const tail = "\tЕсли Список.Количество() > 0 Тогда\n\t\tВ = 1;\n\tКонецЕсли;\nКонецПроцедуры\n"
	for _, c := range []struct{ name, body, want string }{
		{"вложенное «Если» с «Иначе» без пополнения", "\tЕсли А Тогда\n\t\tЕсли Б = 1 Тогда\n" +
			"\t\t\tСписок.Добавить(1);\n\t\tИначе\n\t\t\tВозврат;\n\t\tКонецЕсли;\n\tКонецЕсли;\n",
			"(?((А) И (Б = 1), 1, 0))"},
		{"два пополнения, одно без условия", "\tЕсли А Тогда\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n" +
			"\tСписок.Добавить(2);\n", "(?((А), 1, 0) + 1)"},
		{"пополнение в «Иначе»", "\tЕсли А Тогда\n\t\tВ = 2;\n\tИначе\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n",
			"(?(НЕ (А), 1, 0))"},
		{"в цикле", "\tДля Каждого Х Из Т Цикл\n\t\tСписок.Добавить(Х);\n\tКонецЦикла;\n", ""},
		{"в «ИначеЕсли»", "\tЕсли А Тогда\n\t\tВ = 2;\n\tИначеЕсли Б Тогда\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n", ""},
		{"передан в вызов", "\tЕсли А Тогда\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n\tПроверить(Список);\n", ""},
		{"условие меняется до чтения", "\tЕсли А Тогда\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n\tА = Ложь;\n", ""},
		{"условие читает список", "\tЕсли Список.Количество() = 0 Тогда\n\t\tСписок.Добавить(1);\n\tКонецЕсли;\n", ""},
	} {
		text := head + c.body + tail
		got, _ := extAccumSubst(text, text)
		if c.want == "" && got != text || c.want != "" && !strings.Contains(got, "Если "+c.want+" > 0 Тогда") {
			t.Errorf("%s: ждали %q\n%s", c.name, c.want, got)
		}
	}
}
