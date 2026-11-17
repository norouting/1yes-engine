// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «при Параметры.Свойство("П") = Истина» – параметр П передан.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormWitParamPassed(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	// параметр Вид форма не объявляет: перенос его в реквизит объекта убран
	// и свойство стандартного параметра-структуры, которого не передали (пустая структура)
	for _, c := range []struct{ cond, set string }{
		{"Параметры.Свойство(\"Вид\")", "Объект.Вид = Параметры.Вид;"},
		{"Параметры.Свойство(\"Вид\", З)", "Объект.Вид = З;"},
		{"Параметры.ЗначенияЗаполнения.Свойство(\"Вид\")", "Объект.Вид = Параметры.ЗначенияЗаполнения.Вид;"},
	} {
		head := head + "\tЗ = Неопределено;\n"
		a := head + "\tЕсли " + c.cond + " Тогда\n\t\t" + c.set + "\n\tКонецЕсли;\nКонецПроцедуры\n"
		b := head + "\tЕсли " + c.cond + " Тогда\n\t\t//" + c.set + "\n\tКонецЕсли;\nКонецПроцедуры\n"
		before, after := extFormWitRepo(t, a), extFormWitRepo(t, b)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"присозданиинасервере"})
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change",
			[]any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
		ra, rb := NewRunner(before), NewRunner(after)
		x := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited)
		got := extFormWitness(before, after, edited, []extWitBase{extRanBase(spec, "сценарий формы", x)}, ra, rb)
		hit := false
		for _, w := range got {
			hit = hit || strings.Contains(pstr(mustGet(w, "label")), strings.SplitAfter(c.cond, `"Вид"`)[0]) &&
				strings.Contains(string(canon.Encode(mustGet(w, "changes"))), `"Вид"`)
		}
		if !hit {
			t.Errorf("%s: нет «при Параметры.Свойство(\"Вид\") = Истина» с реквизитом Вид\n%s", c.cond,
				canon.Encode(got))
		}
	}
}
