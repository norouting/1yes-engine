// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): условие тела изменённой ветки – условие пути сценария «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessInner – правка условия ветки, тело которой действует, только если в табличной части есть строки: у
// нового объекта их нет – без условия тела «при Параметры.Режим = 1» разницы не видно.
func TestExtWitnessInner(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(c string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЕсли Параметры.Режим = " + c + " Тогда\n\t\tЕсли Объект.Секции.Количество() > 0 Тогда\n" +
			"\t\t\tОбъект.Вид = \"А\";\n\t\tКонецЕсли;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: text, "src/cf/Documents/Тест.xml": extTsDoc}
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	before, after := extFormWitRepoFiles(t, repo(mod("1"))), extFormWitRepoFiles(t, repo(mod("2")))
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Количество()") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со строкой табличной части, в котором правка меняет Вид\n%s", canon.Encode(got))
	}
	// тело – цикл по табличной части: условие «строки есть»
	loop := func(c string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЕсли Параметры.Режим = " + c + " Тогда\n\t\tДля Каждого С Из Объект.Секции Цикл\n" +
			"\t\t\tОбъект.Вид = \"А\";\n\t\tКонецЦикла;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	before, after = extFormWitRepoFiles(t, repo(loop("1"))), extFormWitRepoFiles(t, repo(loop("2")))
	got = extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit = false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Объект.Секции.Количество() = 1") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со строкой табличной части цикла тела\n%s", canon.Encode(got))
	}
	// тело – не только «Если»: условие тела не добавляется
	ch := &wChange{kind: "условие", lineB: 3}
	ast, _ := wAST(wModule(strings.Replace(mod("1"), "\t\tЕсли Объект", "\t\tОбъект.Вид = \"Б\";\n\t\tЕсли Объект",
		1)).Procs[0])
	if extBodyCond(ast.Body, []*wChange{ch}); len(ch.path) != 0 {
		t.Errorf("условие тела с оператором вне «Если»: %v", ch.path)
	}
	// вложенное «Если» с «Иначе»: тело действует и без его условия
	ch = &wChange{kind: "условие", lineB: 3}
	ast, _ = wAST(wModule(strings.Replace(mod("1"), "\t\tКонецЕсли;", "\t\tИначе\n\t\t\tОбъект.Вид = \"Б\";\n"+
		"\t\tКонецЕсли;", 1)).Procs[0])
	if extBodyCond(ast.Body, []*wChange{ch}); len(ch.path) != 0 {
		t.Errorf("условие тела с «Иначе»: %v", ch.path)
	}
}
