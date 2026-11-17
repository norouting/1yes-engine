// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка в длинной цепочке веток – условия пути с одним именем сужают перебор.
package flows

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПриСозданииНаСервере: шестнадцать веток «ИначеЕсли Параметры.Свойство("Пn")», правка – заголовок в последней.
// Вариантов значений больше wCases, путь открыт при одном: прогон «при Параметры.Свойство("П16") = Истина» есть, а
// не переданные П1–П15 в подписи не перечислены.
func TestExtWitnessPrune(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const n = 16
	mod := func(v string) map[string]string {
		var b strings.Builder
		b.WriteString("&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n")
		for i := 1; i <= n; i++ {
			kw := "ИначеЕсли"
			if i == 1 {
				kw = "Если"
			}
			title := strconv.Itoa(i)
			if i == n {
				title = v
			}
			b.WriteString("\t" + kw + " Параметры.Свойство(\"П" + strconv.Itoa(i) + "\") Тогда\n\t\tЭлементы.Вид.Заголовок = \"" +
				title + "\";\n")
		}
		b.WriteString("\tКонецЕсли;\nКонецПроцедуры\n")
		return map[string]string{extFormWitPath: b.String()}
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	before, after := extFormWitRepoFiles(t, mod("А")), extFormWitRepoFiles(t, mod("Б"))
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}}}, NewRunner(before), NewRunner(after))))
	if !strings.Contains(s, `"label":"сценарий формы при Параметры.Свойство(\"П16\") = Истина","kind":"witness"`) ||
		!strings.Contains(s, `"a":"А","b":"Б"`) {
		t.Errorf("нет прогона «при Параметры.Свойство(\"П16\") = Истина» с заголовком «А» → «Б»\n%s", s)
	}
}

// Части «И» длинного условия пути сужают домены по одной: путь к убранному Возврат в ветке «ИначеЕсли» под условием
// на девять имён открыт при одном значении каждого (бенч мутантов 76:017) – без сужения выборка в него не попадала.
func TestExtWitnessPruneParts(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	var cond []string
	for i, n := range []string{"А", "Б", "В", "Г", "Д", "Е", "Ж", "З", "И"} {
		cond = append(cond, "ЭтотОбъект."+n+" = "+strconv.Itoa(i+1))
	}
	mod := func(ret string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tЕсли " + strings.Join(cond, " И ") + " Тогда\n" +
			"\t\tЕсли ЭтотОбъект.К = ЭтотОбъект.Л Тогда\n\t\t\tЭтотОбъект.М = 1;\n" +
			"\t\tИначеЕсли НЕ (ЭтотОбъект.К = ЭтотОбъект.Н ИЛИ ЭтотОбъект.П = 0) Тогда\n\t\t\tЭтотОбъект.М = 2;\n" + ret +
			"\t\tКонецЕсли;\n\tКонецЕсли;\n\tЭтотОбъект.М = 3;\nКонецПроцедуры\n"
	}
	fs, err := witnessFindingsT(mod("\t\t\tВозврат;\n"), mod(""), nil, true, nil)
	if err != nil || len(fs) != 1 || fs[0].Cases == 0 || len(fs[0].ExtAssume) == 0 {
		t.Fatalf("ждали случаи пути и допущения «при X»: %v %+v", err, fs)
	}
	if got := string(canon.Encode(fs[0].ExtAssume[0].Values)); !strings.Contains(got, `"этотобъект.а":1`) ||
		!strings.Contains(got, `"этотобъект.и":9`) {
		t.Errorf("допущение без частей условия: %s", got)
	}
}
