// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): операторы обёрнуты в «Если» или «Если» снято – «при X» с ложным условием.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessWrap(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(body string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tДанные = ОбщийМодуль.Данные();\n" + body + "\tЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	}
	bare := mod("\tЭлементы.Вид.Заголовок = \"А\";\n")
	wrapped := mod("\tЕсли Данные.Флаг Тогда\n\t\tЭлементы.Вид.Заголовок = \"А\";\n\tКонецЕсли;\n")
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	repo := func(text string) *source.Repo {
		return extFormWitRepoFiles(t, map[string]string{extFormWitPath: text, "_catalog.json": `{"common": ` +
			`{"общиймодуль": "ОбщийМодуль"}, "global": {}, "objects": {"Document.тест": "Тест"}}`})
	}
	// обёрнут (бенч 202:000) и снято (202:024): разница – только при ложном условии
	for _, c := range [][2]string{{bare, wrapped}, {wrapped, bare}} {
		before, after := repo(c[0]), repo(c[1])
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
			NewRunner(after))
		hit := false
		for _, x := range got {
			hit = hit || strings.Contains(pstr(mustGet(x, "label")), "при Данные.Флаг = Ложь") &&
				strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
		}
		if !hit {
			t.Errorf("нет «при Данные.Флаг = Ложь»\n%s\n→\n%s\n%s", c[0], c[1], canon.Encode(got))
		}
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			if fs, err := witnessFindings(c[0], c[1], nil, ext); err != nil || ext != (len(fs) > 0) {
				t.Errorf("Ext=%v: находок %d, ошибка %v", ext, len(fs), err)
			}
		}
		base.Ext = true
	}
	// тело «Если» – не те операторы: как у порта
	other := mod("\tЕсли Данные.Флаг Тогда\n\t\tЭлементы.Вид.Заголовок = \"Б\";\n\tКонецЕсли;\n")
	for _, c := range wChanges(bare, other, false) {
		t.Errorf("тело – другие операторы: изменение %s", c.ch.kind)
	}
}
