// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): процедура, которую правка переименовала, – вызов напрямую одним прогоном.
package flows

import (
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtRenameDirect(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const cpath = "src/cf/CommonModules/Общий/Ext/Module.bsl"
	proc := func(name, params, msg string) string {
		return "Процедура " + name + "(" + params + ") Экспорт\n\tСумма = 0;\n\tДля Сч = 1 По 3 Цикл\n" +
			"\t\tСумма = Сумма + Сч;\n\tКонецЦикла;\n\tЕсли Сумма > 0 Тогда\n\t\tВызватьИсключение \"" + msg +
			"\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	repo := func(text string) *source.Repo {
		return extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", cpath: text,
			"src/cf/CommonModules/Общий.xml": "<Properties><Server>true</Server>" +
				"<ClientManagedApplication>false</ClientManagedApplication></Properties>",
			"_catalog.json": `{"common": {"общий": "Общий"}, "global": {}, "objects": {"Document.тест": "Тест"}}`})
	}
	run := func(a, b string) []any {
		before, after := repo(a), repo(b)
		var names []string // процедуры правки – все процедуры обоих текстов
		for _, x := range append(impProcs(a), impProcs(b)...) {
			names = append(names, py.Lower(x.Name))
		}
		edited := py.NewDict[string, []string]()
		edited.Set(cpath, names)
		got, _ := extDirect(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after),
			"Документ.Тест")
		return got
	}
	// переименование с правкой текста ошибки: один прогон, в разнице – только текст
	got := run(proc("Старая", "Документ", "Ошибка А"), proc("Новая", "Документ", "Ошибка Б"))
	s := string(canon.Encode(got))
	if len(got) != 1 || !strings.Contains(s, `"label":"вызов Общий.Новая (до правки – Старая)"`) {
		t.Fatalf("переименованная процедура – не одним прогоном\n%s", s)
	}
	for _, w := range []string{"Ошибка А", "Ошибка Б"} {
		if !strings.Contains(s, w) {
			t.Errorf("нет «%s» в разнице\n%s", w, s)
		}
	}
	// переименование без правки тела – разницы нет (служебные «процедура исполнена» отчёт не показывает)
	got = run(proc("Старая", "Документ", "Ошибка А"), proc("Новая", "Документ", "Ошибка А"))
	if len(got) != 1 || slices.ContainsFunc(list(mustGet(got[0], "changes")), func(c any) bool {
		return !truthy(get(c, "service"))
	}) {
		t.Errorf("переименование без правки: %s", canon.Encode(got))
	}
	// другие параметры и нет общего слова в именах – другая процедура: два прогона, как раньше
	if got := run(proc("Старая", "Документ", "Ошибка А"), proc("Новая", "Документ, Отказ", "Ошибка А")); len(got) != 2 {
		t.Errorf("другие параметры: прогонов %d, ждали 2\n%s", len(got), canon.Encode(got))
	}
	// переименование со сменой параметров и общим словом в именах – один прогон
	got = run(proc("ЗавершитьАктивность", "Задача, Активность", "Ошибка А"),
		proc("ЗавершитьВстречу", "Задача", "Ошибка А"))
	if s := string(canon.Encode(got)); len(got) != 1 ||
		!strings.Contains(s, `"label":"вызов Общий.ЗавершитьВстречу (до правки – ЗавершитьАктивность)"`) {
		t.Errorf("переименование со сменой параметров – не одним прогоном\n%s", s)
	}
}
