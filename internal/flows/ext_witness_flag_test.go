// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): флаг проверок процедуры – в переборе условиями проверок.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessFlag – правка под «Если Не Ошибка Тогда», флаг ставит проверка «строк нет»: у нового документа
// строк нет, «при Ошибка = Ложь» флаг не перекрывает – нужен прогон со строкой.
func TestExtWitnessFlag(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := func(v string) string {
		return "&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tОшибка = Ложь;\n" +
			"\tЕсли Объект.Секции.Количество() = 0 Тогда // строк нет\n\t\tСообщить(\"Нет строк\");\n" +
			"\t\tОшибка = Истина;\n\tКонецЕсли;\n\tЕсли Не Ошибка Тогда\n\t\tОбъект.Вид = \"" + v + "\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"
	}
	cmd := `<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: text, "src/cf/Documents/Тест.xml": extTsDoc}
	}
	before, after := extFormWitRepoFiles(t, repo(form("А")), cmd), extFormWitRepoFiles(t, repo(form("Б")), cmd)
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
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Количество()") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона со строкой табличной части, в котором правка меняет Вид\n%s", canon.Encode(got))
	}
	src := func(text string) string { return extFlags(text)["п"]["ошибка"].src }
	const head = "Процедура П(Параметр)\n"
	// условие во много строк, флаг с «Истина»
	if s := src(head + "\tОшибка = Истина;\n\tЕсли А = 1\n\t\tИ Б Тогда\n\t\tОшибка = Ложь;\n\tКонецЕсли;\n" +
		"\tВ = Ошибка;\nКонецПроцедуры\n"); s != "(НЕ ((А = 1 И Б)))" {
		t.Errorf("флаг с «Истина»: %q", s)
	}
	// обратный литерал во вложенном «Если» – условия по пути через И
	if s := src(head + "\tОшибка = Истина;\n\tЕсли Не А.Пустая() Тогда\n\t\tС = Новый Массив;\n" +
		"\t\tЕсли С.Количество() > 0 Тогда\n\t\t\tОшибка = Ложь;\n\t\tКонецЕсли;\n\tКонецЕсли;\n" +
		"\tВ = Ошибка;\nКонецПроцедуры\n"); s != "(НЕ (((Не А.Пустая()) И (С.Количество() > 0))))" {
		t.Errorf("флаг во вложенном «Если»: %q", s)
	}
	// не флаг: аргумент вызова (его ставит вызванная процедура), ветка «Иначе», параметр
	for _, text := range []string{
		head + "\tОшибка = Ложь;\n\tЕсли А Тогда\n\t\tОшибка = Истина;\n\tКонецЕсли;\n\tПроверить(Ошибка);\n" +
			"\tВ = Ошибка;\nКонецПроцедуры\n",
		head + "\tОшибка = Ложь;\n\tЕсли А Тогда\n\t\tОшибка = Истина;\n\tИначе\n\t\tВ = 1;\n\tКонецЕсли;\n" +
			"\tВ = Ошибка;\nКонецПроцедуры\n",
		head + "\tОшибка = Ложь;\n\tЕсли А Тогда\n\t\tЕсли Б Тогда\n\t\t\tВ = 1;\n\t\tИначе\n\t\t\tОшибка = Истина;\n" +
			"\t\tКонецЕсли;\n\tКонецЕсли;\n\tВ = Ошибка;\nКонецПроцедуры\n",
		"Процедура П(Ошибка)\n\tОшибка = Ложь;\n\tЕсли А Тогда\n\t\tОшибка = Истина;\n\tКонецЕсли;\n\tВ = Ошибка;\n" +
			"КонецПроцедуры\n",
	} {
		if s := src(text); s != "" {
			t.Errorf("не флаг – условием %q:\n%s", s, text)
		}
	}
}
