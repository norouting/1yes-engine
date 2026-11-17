// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): убранная или добавленная ветка «Иначе», «ИначеЕсли» – значения пути к ней в
// «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessElse(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// правка убрала «Иначе»: заголовок из найденной строки ставится, только когда строки нашлись (бенч 201:023)
	mod := func(rest string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tСтроки = ОбщийМодуль.Строки();\n\tЕсли Строки.Количество() = 0 Тогда\n" +
			"\t\tЭлементы.Вид.Заголовок = \"Нет\";\n" + rest + "\tКонецЕсли;\nКонецПроцедуры\n"
	}
	a, b := mod("\tИначе\n\t\tЭлементы.Вид.Заголовок = \"Есть\";\n"), mod("")
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	repo := func(text string) *source.Repo {
		return extFormWitRepoFiles(t, map[string]string{extFormWitPath: text, "_catalog.json": `{"common": ` +
			`{"общиймодуль": "ОбщийМодуль"}, "global": {}, "objects": {"Document.тест": "Тест"}}`})
	}
	before, after := repo(a), repo(b)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "при Строки.Количество() = ") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» с путём к убранной ветке «Иначе»\n%s", canon.Encode(got))
	}
	// убранная «ИначеЕсли» и добавленная «Иначе» – находки с путём к ветке; без Ext – как у порта, без находок
	elif := mod("\tИначеЕсли Строки.Количество() = 1 Тогда\n\t\tЭлементы.Вид.Заголовок = \"Одна\";\n" +
		"\tИначе\n\t\tЭлементы.Вид.Заголовок = \"Есть\";\n")
	for _, c := range [][2]string{{elif, a}, {b, a}} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			fs, err := witnessFindings(c[0], c[1], nil, ext)
			if err != nil || ext != (len(fs) > 0) {
				t.Errorf("Ext=%v: находок %d, ошибка %v\n%s", ext, len(fs), err, c[0])
			}
		}
	}
}
