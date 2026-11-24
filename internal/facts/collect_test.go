// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package facts

import (
	"io/fs"
	"reflect"
	"slices"
	"testing"
)

const (
	orderXML    = "src/cf/Documents/Заявка.xml"
	orderModule = "src/cf/Documents/Заявка/Ext/ObjectModule.bsl"
	helper      = "src/cf/CommonModules/Помощник/Ext/Module.bsl"
	extModule   = "src/cfe/Дополнение/Documents/Заявка/Ext/ObjectModule.bsl"
)

func staticCard(t *testing.T, files map[string]string) Card {
	t.Helper()
	paths := make([]string, 0, len(files))
	for file := range files {
		paths = append(paths, file)
	}
	card, err := Collect("документ.Заявка", paths, func(file string) ([]byte, error) {
		if data, ok := files[file]; ok {
			return []byte(data), nil
		}
		return nil, fs.ErrNotExist
	})
	if err != nil {
		t.Fatal(err)
	}
	return card
}

const metadataFixture = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses">
  <Document>
    <Properties>
      <Name>Заявка</Name>
      <RegisterRecords><Item>AccumulationRegister.Остатки</Item></RegisterRecords>
    </Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties>
        <Name>Сумма</Name>
        <FillChecking>ShowError</FillChecking>
      </Properties></Attribute>
      <Attribute uuid="2"><Properties><Name>УстановитьСумму</Name></Properties></Attribute>
      <TabularSection uuid="3">
        <Properties><Name>Строки</Name></Properties>
        <ChildObjects><Attribute uuid="4"><Properties>
          <Name>Количество</Name>
          <FillChecking>ShowError</FillChecking>
        </Properties></Attribute></ChildObjects>
      </TabularSection>
    </ChildObjects>
  </Document>
</MetaDataObject>`

func TestLocalObjectFactsAcrossModules(t *testing.T) {
	card := staticCard(t, map[string]string{
		orderXML: metadataFixture,
		orderModule: `Процедура ПередЗаписью(Отказ)
Если УстановитьСумму Тогда
    Помощник.УстановитьСумму(ЭтотОбъект);
Иначе
    Сумма = 10;
КонецЕсли;
Если Сумма < 0 Тогда
    Отказ = Истина;
КонецЕсли;
КонецПроцедуры

Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Движения.Остатки.Добавить();
КонецПроцедуры`,
		helper: `Процедура УстановитьСумму(Параметр) Экспорт
Алиас = Параметр;
Если Признак Тогда
    Алиас.Сумма = 42;
КонецЕсли;
Другой = Документы.Другая.СоздатьДокумент();
Другой.Сумма = 999;
КонецПроцедуры`,
		extModule: `&После("ПередЗаписью")
Процедура Доп_ПередЗаписью(Отказ)
    ЭтотОбъект.Сумма = 15;
КонецПроцедуры`,
	})
	if card.Object != "Document.Заявка" {
		t.Fatalf("object = %q", card.Object)
	}
	expected := []Fact{
		{Kind: "register", Path: orderXML, Line: 5, Field: "AccumulationRegister.Остатки"},
		{Kind: "required", Path: orderXML, Line: 10, Field: "Сумма", Value: "ShowError"},
		{Kind: "required", Path: orderXML, Line: 17, Field: "Строки.Количество", Value: "ShowError"},
		{Kind: "read", Path: orderModule, Line: 2, Procedure: "ПередЗаписью", Field: "УстановитьСумму"},
		{Kind: "write", Path: orderModule, Line: 5, Procedure: "ПередЗаписью", Field: "Сумма", Value: "10", Conditions: []string{"НЕ (УстановитьСумму)"}},
		{Kind: "validation", Path: orderModule, Line: 8, Procedure: "ПередЗаписью", Field: "Отказ", Value: "Истина", Conditions: []string{"Сумма < 0"}},
		{Kind: "movement", Path: orderModule, Line: 13, Procedure: "ОбработкаПроведения", Field: "Остатки", Value: "Движения.Остатки.Добавить()"},
		{Kind: "write", Path: helper, Line: 4, Procedure: "УстановитьСумму", Field: "Сумма", Value: "42", Conditions: []string{"УстановитьСумму", "Признак"}},
		{Kind: "write", Path: extModule, Line: 3, Procedure: "Доп_ПередЗаписью", Field: "Сумма", Value: "15"},
	}
	for _, want := range expected {
		if !slices.ContainsFunc(card.Facts, func(got Fact) bool { return reflect.DeepEqual(got, want) }) {
			t.Errorf("fact missing: %#v; got %#v; warnings: %#v", want, card.Facts, card.Warnings)
		}
	}
	if slices.ContainsFunc(card.Facts, func(f Fact) bool { return f.Kind == "write" && f.Value == "999" }) {
		t.Fatal("included a write on a different document")
	}
}

func TestLocalFactsDiscardAmbiguousObjectAlias(t *testing.T) {
	card := staticCard(t, map[string]string{
		orderXML: metadataFixture,
		orderModule: `Процедура ПередЗаписью(Отказ)
Алиас = ЭтотОбъект;
Если Признак Тогда
    Алиас = Документы.Другая.СоздатьДокумент();
КонецЕсли;
Алиас.Сумма = 999;
Если Признак Тогда
    Возврат;
КонецЕсли;
Сумма = 12;
КонецПроцедуры

Процедура ЛокальноеЗначение(Сумма)
Сумма = 999;
КонецПроцедуры`,
	})
	var writes []Fact
	for _, fact := range card.Facts {
		if fact.Kind == "write" {
			writes = append(writes, fact)
		}
	}
	want := []Fact{{Kind: "write", Path: orderModule, Line: 10, Procedure: "ПередЗаписью", Field: "Сумма", Value: "12", Conditions: []string{"НЕ (Признак)"}}}
	if !reflect.DeepEqual(writes, want) {
		t.Fatalf("writes = %#v, want %#v", writes, want)
	}
}

func TestCanonicalObjectRejectsPathOrForm(t *testing.T) {
	for _, object := range []string{"Document.Заявка.Форма.Ввод", "Document.../../Файл", "Document.123", "Ошибка.Заявка"} {
		if _, err := CanonicalObject(object); err == nil {
			t.Errorf("accepted %q", object)
		}
	}
}

func TestLocalFactsRecognizeTypedFormAndDiscardReassignedParameters(t *testing.T) {
	form := "src/cf/Documents/Заявка/Forms/ФормаЗаявки/Ext/"
	card := staticCard(t, map[string]string{
		orderXML: metadataFixture,
		form + "Form.xml": `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core">
<Attributes>
<Attribute name="МояЗаявка"><Type><v8:Type>cfg:DocumentObject.Заявка</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>
<Attribute name="Другая"><Type><v8:Type>cfg:DocumentObject.Другая</v8:Type></Type></Attribute>
</Attributes>
</Form>`,
		form + "Form/Module.bsl": `Процедура Заполнить()
    ЭтотОбъект.МояЗаявка.Сумма = 14;
    Другая.Сумма = 999;
    Алиас = МояЗаявка;
    Помощник.Поменять(Алиас);
    Алиас.Сумма = 999;
    Помощник.Сохранить(МояЗаявка);
КонецПроцедуры`,
		helper: `Процедура Поменять(Параметр) Экспорт
    Параметр = Документы.Другая.СоздатьДокумент();
    Параметр.Сумма = 999;
КонецПроцедуры

Процедура Сохранить(Знач Параметр) Экспорт
    Параметр.Сумма = 16;
КонецПроцедуры`,
	})
	var writes []string
	for _, fact := range card.Facts {
		if fact.Kind == "write" {
			writes = append(writes, fact.Value)
		}
	}
	slices.Sort(writes)
	if !slices.Equal(writes, []string{"14", "16"}) {
		t.Fatalf("writes = %v, warnings = %v", writes, card.Warnings)
	}
}
