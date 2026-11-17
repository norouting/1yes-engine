// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): факт «при некоторых данных» под другим условием ветки – изменение.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWhen(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"настроить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(a, b string) string {
		before, after := extFormWitRepo(t, a), extFormWitRepo(t, b)
		ra, rb := NewRunner(before), NewRunner(after)
		w := extWatchOf(before, edited)
		ra.extWatch, rb.extWatch = w, w
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	// условие, которое данные прогона не решают (реквизит записанного объекта), – ветки «может быть»
	mod := func(body string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tНастроить();\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Настроить()\n" + body + "КонецПроцедуры\n"
	}
	then := func(cond string) string {
		return mod("\tЕсли " + cond + " Тогда\n\t\tОбъект.Вид = \"Опт\";\n\tКонецЕсли;\n")
	}
	// перевёрнутое условие: «Опт» при других данных
	got := run(then("Объект.Вид = \"А\""), then("Не Объект.Вид = \"А\""))
	if !strings.Contains(got, `"a":"при «Объект.Вид = \"А\"»: «Опт»?",`+
		`"b":"при «Не (Объект.Вид = \"А\")»: «Опт»?"`) {
		t.Errorf("нет перевёрнутого условия\n%s", got)
	}
	// Иначе – «Не (...)» условий веток выше
	other := func(cond string) string {
		return mod("\tЕсли " + cond + " Тогда\n\t\tВозврат;\n\tИначе\n\t\tОбъект.Вид = \"Опт\";\n\tКонецЕсли;\n")
	}
	got = run(other("Объект.Вид = \"А\""), other("Объект.Вид = \"А\" ИЛИ Объект.Вид = \"Б\""))
	if !strings.Contains(got, `"a":"при «Не (Объект.Вид = \"А\")»: «Опт»?",`+
		`"b":"при «Не ((Объект.Вид = \"А\") ИЛИ (Объект.Вид = \"Б\"))»: «Опт»?"`) {
		t.Errorf("нет условия ветки Иначе\n%s", got)
	}
	// ранний выход: дальше – при «Не (условие выхода)»
	exit := func(cond string) string {
		return mod("\tЕсли " + cond + " Тогда\n\t\tВозврат;\n\tКонецЕсли;\n\tОбъект.Вид = \"Опт\";\n")
	}
	got = run(exit("Объект.Вид = \"А\""), exit("Не Объект.Вид = \"А\""))
	if !strings.Contains(got, `"a":"при «Не (Объект.Вид = \"А\")»: «Опт»?",`+
		`"b":"при «Не (Не (Объект.Вид = \"А\"))»: «Опт»?"`) {
		t.Errorf("нет условия после раннего выхода\n%s", got)
	}
	loop := func(cond string) string {
		return mod("\tДля Сч = 1 По 2 Цикл\n\t\tЕсли " + cond + " Тогда\n\t\t\tПродолжить;\n\t\tКонецЕсли;\n" +
			"\t\tОбъект.Вид = \"Опт\";\n\tКонецЦикла;\n")
	}
	got = run(loop("Объект.Вид = \"А\""), loop("Объект.Вид <> \"А\""))
	if !strings.Contains(got, `"a":"при «Не (Объект.Вид = \"А\")»: «Опт»?",`+
		`"b":"при «Не (Объект.Вид <> \"А\")»: «Опт»?"`) {
		t.Errorf("нет условия после Продолжить\n%s", got)
	}
	// различие только в условиях, когда видно другое (сообщение), – не пункт
	both := func(cond, msg string) string {
		return mod("\tЕсли " + cond + " Тогда\n\t\tОбъект.Вид = \"Опт\";\n\tКонецЕсли;\n\tСообщить(\"" + msg +
			"\");\n")
	}
	got = run(both("Объект.Вид = \"А\"", "1"), both("Не Объект.Вид = \"А\"", "2"))
	if !strings.Contains(got, `"сообщение"`) || strings.Contains(got, "при «") {
		t.Errorf("различие условий рядом с видимым изменением\n%s", got)
	}
	// условие процедуры вне правки (библиотеки) – не в условиях событий
	lib := func(cond string) string {
		return mod("\tДругая();\n") + "\n&НаСервере\nПроцедура Другая()\n\tЕсли " + cond +
			" Тогда\n\t\tОбъект.Вид = \"Опт\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	if got = run(lib("Объект.Вид = \"А\""), lib("Не Объект.Вид = \"А\"")); got != "[]" {
		t.Errorf("условие процедуры вне правки\n%s", got)
	}
	// то же условие – без изменений
	if got = run(then("Объект.Вид = \"А\""), then("Объект.Вид = \"А\"")); got != "[]" {
		t.Errorf("изменение без правки условия\n%s", got)
	}
}

// TestExtWhenMany – условий веток у факта много (цикл с ветками): у стороны – только её условия, до extWhenMax текстом,
// остальные и общие – числом; тот же набор в другом порядке – не различие.
func TestExtWhenMany(t *testing.T) {
	ws := func(xs ...string) *Fact { return &Fact{extWhen: xs} }
	a, b := ws("О1", "О2", "А1"), ws("О1", "О2", "Б1", "Б2", "Б3", "Б4", "Б5")
	if !extWhenDiffer(a, b) {
		t.Error("разные наборы условий – не различие")
	}
	if extWhenDiffer(ws("А", "Б"), ws("Б", "А")) {
		t.Error("тот же набор в другом порядке – различие")
	}
	va, vb := extWhenPair(a, b, "да?", "да?")
	if va != "при «А1» (общих с другой стороной – 2): да?" {
		t.Errorf("было: %s", va)
	}
	if vb != "при «Б1 / Б2 / Б3» и ещё 2 своих (общих с другой стороной – 2): да?" {
		t.Errorf("стало: %s", vb)
	}
	if va, _ = extWhenPair(ws("О1"), ws("О1", "Б1"), "да?", "да?"); va != "только при общих условиях (1): да?" {
		t.Errorf("только общие: %s", va)
	}
}
