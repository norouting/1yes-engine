// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): Записать() формы из её команды – запись в порядке платформы.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormWrite(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// правка убирает Записать() из команды: ПередЗаписью модуля объекта ставит Вид – только при записи
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := "Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n\tВид = \"Записан\";\nКонецПроцедуры\n"
	form := func(body string) map[string]string {
		return map[string]string{om: obj, extFormWitPath: "&НаКлиенте\nПроцедура КомандаЗаписать(Команда)\n" + body +
			"КонецПроцедуры\n"}
	}
	cmd := `<Commands><Command name="КомандаЗаписать" id="5"><Action>КомандаЗаписать</Action></Command></Commands>`
	ra, rb := extFormWitRepoFiles(t, form("\tЗаписать();\n"), cmd), extFormWitRepoFiles(t, form("\tВозврат;\n"), cmd)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаЗаписать"})
	run := func() string {
		a, err := Scenario(ra, spec)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Scenario(rb, spec)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(a, b, []string{extFormWitPath})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	base.Ext = false
	if got := run(); strings.Contains(got, "Записан") {
		t.Errorf("оракул: Записать() формы из команды не пишет\n%s", got)
	}
	base.Ext = true
	if got := run(); !strings.Contains(got, "Записан") {
		t.Errorf("нет записи по Записать() из команды\n%s", got)
	}
	// «не записан» (проверка заполнения по данным, которых прогон не знает) – неизвестно: «Если Записать() Тогда»
	// проходит обе ветки
	obj = "Процедура ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты)\n\tОтказ = Истина;\nКонецПроцедуры\n"
	ra = extFormWitRepoFiles(t, form("\tЕсли Записать() Тогда\n\t\tСообщить(\"записан\");\n\tКонецЕсли;\n"), cmd)
	rb = extFormWitRepoFiles(t, form("\tЕсли Записать() Тогда\n\t\tСообщить(\"другое\");\n\tКонецЕсли;\n"), cmd)
	if got := run(); !strings.Contains(got, "записан") {
		t.Errorf("«не записан» – известно: ветка «Если Записать()» не исполнялась\n%s", got)
	}
	// у нового объекта после такого Записать() ссылка неизвестна: «Если НЕ Объект.Ссылка.Пустая()» – обе ветки
	for i := range spec {
		if spec[i].K == "existing" {
			spec[i].V = false
		}
	}
	after := func(v string) map[string]string {
		return form("\tЗаписать();\n\tЕсли НЕ Объект.Ссылка.Пустая() Тогда\n\t\tОбъект.Вид = \"" + v +
			"\";\n\tКонецЕсли;\n")
	}
	ra, rb = extFormWitRepoFiles(t, after("Записан"), cmd), extFormWitRepoFiles(t, after("Другое"), cmd)
	if got := run(); !strings.Contains(got, "Записан") {
		t.Errorf("ссылка нового объекта после «не записан» – пустая: ветка не исполнялась\n%s", got)
	}
}

// TestExtWriteFailed – «при Записать() = Ложь» у записанного объекта: запись не состоялась, ветка отказа исполняется
// (core/rt/ext_form_write.go, extWriteFailed).
func TestExtWriteFailed(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	cmd := `<Commands><Command name="КомандаЗаписать" id="5"><Action>КомандаЗаписать</Action></Command></Commands>`
	form := func(exit string) *source.Repo {
		return extFormWitRepo(t, "&НаКлиенте\nПроцедура КомандаЗаписать(Команда)\n\tЕсли Не Записать() Тогда\n"+exit+
			"\tКонецЕсли;\n\tЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n", cmd)
	}
	before, after := form("\t\tВозврат;\n"), form("")
	x, err := bsl.Expression("Записать()")
	if err != nil {
		t.Fatal(err)
	}
	spec := func(v bool) Spec {
		return canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
			"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
			"press", []any{"КомандаЗаписать"}, "assume", []any{canon.O("module", []any{"form", "", "модуль формы"},
				"values", canon.Obj{{K: bsl.ExprKey(x), V: v}})})
	}
	base.Ext = true
	for _, written := range []bool{false, true} {
		text, _, err := Check(before, after, nil, spec(written), "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		// «при Записать() = Истина» запись прошла – обе стороны идут дальше
		if got := strings.Contains(text, "Вид · видимость"); got == written {
			t.Errorf("Записать()=%v: «Вид · видимость» – %v:\n%s", written, got, text)
		}
	}
}

// TestExtFormRewrite – Записать() в ПослеЗаписи при записи сценария: новой записи нет (у порта – 40 записей подряд до
// предела глубины), правка после неё видна и при неизвестном условии (бенч мутантов 75:043).
func TestExtFormRewrite(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const form = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Events><Event name="OnCreateAtServer">ПриСозданииНаСервере</Event><Event name="BeforeWrite">ПередЗаписью</Event><Event name="AfterWrite">ПослеЗаписи</Event></Events>
  <ChildItems><InputField name="Вид" id="1"><DataPath>Объект.Вид</DataPath></InputField></ChildItems>
  <Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:DocumentObject.Тест</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute></Attributes>
</Form>`
	// у нового объекта Вид пуст – условие истинно, у записанного – неизвестно
	mod := func(mark, ro string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест/Forms/ФормаДокумента/Ext/Form.xml": form, extFormWitPath: "&НаСервере\n" +
			"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tЭлементы.Вид.Заголовок = \"В\";\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура ПередЗаписью(Отказ, ПараметрыЗаписи)\n" +
			"\tЭлементы.Вид.Заголовок = Элементы.Вид.Заголовок + \"" + mark + "\";\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура ПослеЗаписи(ПараметрыЗаписи)\n\tЕсли НЕ ЗначениеЗаполнено(Объект.Вид) Тогда\n" +
			"\t\tЗаписать();\n\tКонецЕсли;\n\tЭлементы.Вид.ТолькоПросмотр = " + ro + ";\nКонецПроцедуры\n"}
	}
	before, after := extFormWitRepoFiles(t, mod("+", "Ложь")), extFormWitRepoFiles(t, mod("-", "Истина"))
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"передзаписью", "послезаписи"})
	for _, existing := range []bool{false, true} {
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", existing, "data", canon.Obj{}, "change",
			[]any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
		got := string(canon.Encode(get(extRunPair(spec, "x", "variant", NewRunner(before), NewRunner(after), edited),
			"changes")))
		if !strings.Contains(got, `"a":"В+","b":"В-"`) || !strings.Contains(got, `["Вид","только просмотр"]`) {
			t.Errorf("записанный %v: ждали одну запись и правку после Записать()\n%s", existing, got)
		}
	}
}
