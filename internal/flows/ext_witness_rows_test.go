// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка в цикле по табличной части – строкой с колонками перебора в данных
// сценария «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessRows – номер строки в тексте («Секция » + Формат(Строка.НомерСтроки - 1, "ЧГ=0")) → «- 2» под условием
// на колонку строки: у нового документа строк нет, цикл не исполнялся ни до, ни после правки; Формат вне режима
// движений был неизвестен (rt/ext_format.go).
func TestExtWitnessRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := func(coll, n string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tДля Каждого Строка Из " + coll + " Цикл\n" +
			"\t\tЕсли Строка.Свернута Тогда\n\t\t\tВид = \"Секция \" + Формат(Строка.НомерСтроки - " + n +
			", \"ЧГ=0\");\n\t\tКонецЕсли;\n\tКонецЦикла;\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{om, "передзаписью"}: true}
	run := func(a, b string) string {
		repo := func(text string) map[string]string {
			return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": extTsDoc}
		}
		before, after := extFormWitRepoFiles(t, repo(a), ""), extFormWitRepoFiles(t, repo(b), "")
		edited := py.NewDict[string, []string]()
		edited.Set(om, []string{"передзаписью"})
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма", ran}}, NewRunner(before),
			NewRunner(after))
		return string(canon.Encode(got))
	}
	for _, coll := range []string{"Секции", "ЭтотОбъект.Секции"} {
		if s := run(obj(coll, "1"), obj(coll, "2")); !strings.Contains(s, "Строка.Свернута = Истина") ||
			!strings.Contains(s, `"Вид"`) {
			t.Errorf("%s: нет прогона «при Строка.Свернута = Истина» с изменением реквизита\n%s", coll, s)
		}
	}
	// коллекция – параметр процедуры, не табличная часть: строки в данных нет
	loops := []wLoop{{"строка", &bsl.N{Key: "секции", Name: "Секции"}}}
	if _, _, ok := extLoopRow("строка.свернута", "Строка.Свернута", true, loops, []string{"секции"}); ok {
		t.Error("параметр – строкой табличной части")
	}
	if ts, col, ok := extLoopRow("строка.свернута", "Строка.Свернута", true, loops, nil); !ok || ts != "Секции" ||
		col != "Свернута" {
		t.Errorf("строка цикла: %s %s %v", ts, col, ok)
	}
}
