// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка модуля объекта за условием на его реквизит – реквизит «при X» данными
// сценария.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessObj(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := func(v string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tЕсли Вид = \"Особый\" Тогда\n\t\tВид = \"" + v +
			"\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{om, "передзаписью"}: true}
	run := func(base string) string {
		repo := func(text string) map[string]string {
			return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": extTsDoc}
		}
		before, after := extFormWitRepoFiles(t, repo(obj("А")), ""), extFormWitRepoFiles(t, repo(obj("Б")), "")
		edited := py.NewDict[string, []string]()
		edited.Set(om, []string{"передзаписью"})
		got := extFormWitness(before, after, edited, []extWitBase{{with(spec, "base", base), "форма", ran}},
			NewRunner(before), NewRunner(after))
		return string(canon.Encode(got))
	}
	// у нового документа Вид пуст: ветку правки исполняет только «при Вид = "Особый"» данными сценария
	if s := run("Документ.Тест"); !strings.Contains(s, `при Вид = \"Особый\"`) || !strings.Contains(s, `"Вид"`) {
		t.Errorf("нет прогона «при Вид = \"Особый\"» с изменением реквизита\n%s", s)
	}
	// модуль формы: «Объект.Вид = "Особый"» – строка данными сценария, как и другие значения реквизита объекта
	form := func(v string) string {
		return "&НаКлиенте\nПроцедура КомандаВид(Команда)\n\tЕсли Объект.Вид = \"Особый\" Тогда\n\t\tОбъект.Вид = \"" + v +
			"\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	cmd := `<Commands><Command name="КомандаВид" id="5"><Action>КомандаВид</Action></Command></Commands>`
	before := extFormWitRepoFiles(t, map[string]string{extFormWitPath: form("А")}, cmd)
	after := extFormWitRepoFiles(t, map[string]string{extFormWitPath: form("Б")}, cmd)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командавид"})
	fspec := with(spec, "write", false, "press", []any{"КомандаВид"})
	got := extFormWitness(before, after, edited, []extWitBase{{fspec, "форма (нажать: КомандаВид)",
		map[Proc]bool{{extFormWitPath, "командавид"}: true}}}, NewRunner(before), NewRunner(after))
	if s := string(canon.Encode(got)); !strings.Contains(s, `при Объект.Вид = \"Особый\"`) ||
		!strings.Contains(s, "«Б»") {
		t.Errorf("нет прогона «при Объект.Вид = \"Особый\"» с изменением реквизита\n%s", s)
	}
	// сценарий записывает другой объект – реквизит правки не его, данными не ставится
	if s := run("Документ.Другой"); strings.Contains(s, `"Вид"`) {
		t.Errorf("данные «при X» у объекта не модуля правки\n%s", s)
	}
}
