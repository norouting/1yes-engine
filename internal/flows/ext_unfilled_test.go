// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): новый объект, которого не записала проверка заполнения, – сценарий с
// «заполнено» у обязательных.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extUnfilledDoc – документ Тест: Вид – обязательный, Примечание – нет.
const extUnfilledDoc = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
	`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Document uuid="00000000-0000-0000-0000-000000000001"><Properties>` +
	`<Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>` +
	`<ChildObjects><Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type>` +
	`<FillChecking>ShowError</FillChecking></Properties></Attribute><Attribute uuid="2"><Properties>` +
	`<Name>Примечание</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>` +
	`<Form>ФормаДокумента</Form></ChildObjects></Document></MetaDataObject>`

func TestExtUnfilled(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := func(v string) string {
		return "Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n\tЕсли ЭтоНовый() Тогда\n" +
			"\t\tПримечание = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": extUnfilledDoc}
	}
	before, after := extFormWitRepoFiles(t, repo(obj("А"))), extFormWitRepoFiles(t, repo(obj("Б")))
	edited := py.NewDict[string, []string]()
	edited.Set(om, []string{"передзаписью"})
	ra, rb := NewRunner(before), NewRunner(after)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run, err := caught(ra, spec)
	if err != nil {
		t.Fatal(err)
	}
	brief, err := NewBrief(run, nil)
	if err != nil {
		t.Fatal(err)
	}
	ran := Ran(brief)
	if ran[Proc{om, "передзаписью"}] {
		t.Fatalf("сценарий записал новый документ с пустым обязательным Вид: %s", canon.Encode(get(run.Result, "notes")))
	}
	x, b, ok := extUnfilledVariant(spec, run, ran, false, ra, rb, edited, true)
	if !ok {
		t.Fatalf("нет сценария с заполненными обязательными: %s", canon.Encode(run.Result))
	}
	if s := string(canon.Encode(x)); !strings.Contains(s, "новый объект, заполнено «Вид»") || !strings.Contains(s, "«Б»") {
		t.Errorf("нет «Примечание: «А» → «Б»» на сценарии с заполненным Вид\n%s", s)
	}
	if !b.ran[Proc{om, "передзаписью"}] {
		t.Errorf("сценарий для «при X» не исполнил ПередЗаписью")
	}
	// сценарий исполнил все процедуры правки и показал разницу – не нужен
	if _, _, ok := extUnfilledVariant(spec, run, map[Proc]bool{{om, "передзаписью"}: true}, true, ra, rb, edited,
		true); ok {
		t.Errorf("сценарий с заполненными обязательными, хотя правку исполнили и разница есть")
	}
}

// ОбработкаЗаполнения нового документа ставит реквизит без поля на форме, запись обрывает пустой обязательный:
// сценарий правку исполнил, разницы не показал – тот же сценарий с «заполнено» у обязательного её показывает.
func TestExtUnfilledRan(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	obj := func(v string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
			"\tЕсли Не ЗначениеЗаполнено(Примечание) Тогда\n\t\tПримечание = \"" + v + "\";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": extUnfilledDoc}
	}
	before, after := extFormWitRepoFiles(t, repo(obj("А"))), extFormWitRepoFiles(t, repo(obj("Б")))
	edited := py.NewDict[string, []string]()
	edited.Set(om, []string{"обработказаполнения"})
	ra, rb := NewRunner(before), NewRunner(after)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run, err := caught(ra, spec)
	if err != nil {
		t.Fatal(err)
	}
	brief, err := NewBrief(run, nil)
	if err != nil {
		t.Fatal(err)
	}
	ran := Ran(brief)
	if !ran[Proc{om, "обработказаполнения"}] {
		t.Fatalf("сценарий нового документа не исполнил ОбработкаЗаполнения")
	}
	x, _, ok := extUnfilledVariant(spec, run, ran, false, ra, rb, edited, true)
	if !ok {
		t.Fatalf("нет сценария с заполненными обязательными: %s", canon.Encode(run.Result))
	}
	if s := string(canon.Encode(x)); !strings.Contains(s, "новый объект, заполнено «Вид»") ||
		!strings.Contains(s, `"a":"«А»","b":"«Б»"`) {
		t.Errorf("нет «Примечание: «А» → «Б»» на сценарии с заполненным Вид\n%s", s)
	}
}

// TestExtWitUnfilled – «при X», при котором обработчик проверки не снимает обязательный: прогон повторяется с
// «заполнено» у него и доходит до правки в ПередЗаписью.
func TestExtWitUnfilled(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const om = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	doc := strings.Replace(extUnfilledDoc, "<Form>", `<Attribute uuid="3"><Properties><Name>Особый</Name><Type>`+
		`<v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute><Attribute uuid="4"><Properties><Name>Срочный`+
		`</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute><Attribute uuid="5"><Properties>`+
		`<Name>Важный</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute><Form>`, 1)
	obj := func(op string) string {
		return "Процедура ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты)\n\tЕсли Не Особый Тогда\n" +
			"\t\tПроверяемыеРеквизиты.Очистить();\n\tКонецЕсли;\nКонецПроцедуры\n\n" +
			"Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n\tЕсли Не Особый Тогда\n\t\tВозврат;\n" +
			"\tКонецЕсли;\n\tЕсли Срочный " + op + " Важный Тогда\n\t\tПримечание = \"Да\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	repo := func(text string) map[string]string {
		return map[string]string{extFormWitPath: "", om: text, "src/cf/Documents/Тест.xml": doc}
	}
	before, after := extFormWitRepoFiles(t, repo(obj("И"))), extFormWitRepoFiles(t, repo(obj("ИЛИ")))
	edited := py.NewDict[string, []string]()
	edited.Set(om, []string{"передзаписью"})
	ra, rb := NewRunner(before), NewRunner(after)
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run, err := caught(ra, spec)
	if err != nil {
		t.Fatal(err)
	}
	brief, err := NewBrief(run, nil)
	if err != nil {
		t.Fatal(err)
	}
	ran := Ran(brief)
	if !ran[Proc{om, "передзаписью"}] {
		t.Fatalf("сценарий не записал документ (Особый = Ложь снимает проверку): %s", canon.Encode(run.Result))
	}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, ra, rb)
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "сценарий формы, заполнено «Вид» при ") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Примечание"`)
	}
	if !hit {
		t.Errorf("нет прогона «при Особый = Истина» с заполненным Вид и изменением Примечание\n%s", canon.Encode(got))
	}
	if got := extFilledLabel("сценарий формы, новый объект, заполнено «А»", []string{"«Б»"}); got !=
		"сценарий формы, новый объект, заполнено «А», «Б»" {
		t.Errorf("подпись: %s", got)
	}
}
