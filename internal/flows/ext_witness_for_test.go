// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): изменённая граница цикла «Для» – условием перебора, число строк табличной
// части модуля объекта – данными сценария.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessFor – «По Секции.Количество() - 1» → «- 2»: последняя строка не проверяется; у нового документа строк
// нет, цикл не исполнялся ни до, ни после – ветку открывает только «при Секции.Количество() = 1».
func TestExtWitnessFor(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := func(to string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tДля Индекс = 0 По " + to + " Цикл\n" +
			"\t\tЕсли Не ЗначениеЗаполнено(Секции[Индекс].Имя) Тогда\n\t\t\tВид = \"Пусто\";\n\t\tКонецЕсли;\n" +
			"\tКонецЦикла;\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{om, "передзаписью"}: true}
	run := func(a, b string) string {
		repo := func(text string) map[string]string {
			return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": extTsDoc}
		}
		before, after := extFormWitRepoFiles(t, repo(obj(a)), ""), extFormWitRepoFiles(t, repo(obj(b)), "")
		edited := py.NewDict[string, []string]()
		edited.Set(om, []string{"передзаписью"})
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма", ran}}, NewRunner(before),
			NewRunner(after))
		return string(canon.Encode(got))
	}
	if s := run("Секции.Количество() - 1", "Секции.Количество() - 2"); !strings.Contains(s,
		"при Секции.Количество() = 1") || !strings.Contains(s, `"Вид"`) {
		t.Errorf("нет прогона «при Секции.Количество() = 1» с изменением реквизита\n%s", s)
	}
	// граница та же – условия нет
	if s := run("Секции.Количество() - 1", "Секции.Количество() - 1"); strings.Contains(s, "Количество() =") {
		t.Errorf("«при X» без изменения границы\n%s", s)
	}
	for _, c := range [][2]string{{"секции.количество()", "Секции.Количество()"},
		{"этотобъект.секции.количество()", "ЭтотОбъект.Секции.Количество()"}} {
		if ts, rows, ok := extObjCount(c[0], c[1], int64(1)); !ok || ts != "Секции" || rows != "заполнено" {
			t.Errorf("%s: %s %v", c[0], ts, rows)
		}
	}
	if _, _, ok := extObjCount("а.б.количество()", "А.Б.Количество()", int64(1)); ok {
		t.Error("вложенное имя – не табличная часть объекта")
	}
}
