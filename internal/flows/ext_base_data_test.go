// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): константы и параметры сеанса базы клиента в прогоне сценария (ext_base_data.go).
package flows

import (
	"reflect"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Значения обработки «Подключение 1Yes» → значения исполнителя: точно – булево, число, строка, перечисление по имени,
// пустая ссылка (null), заполненная ссылка (объект); дата, составной тип, персональное, строка вместо ссылки – нет.
func TestExtBaseValue(t *testing.T) {
	enum, ref := []string{"cfg:EnumRef.Режимы"}, []string{"cfg:CatalogRef.Пользователи"}
	enumType := base.EmptyValue(enum).(*base.Ref).Type
	refType := base.EmptyValue(ref).(*base.Ref).Type
	cases := []struct {
		name  string
		types []string
		v     any
		want  base.Value
		ok    bool
	}{
		{"булево", []string{"xs:boolean"}, true, true, true},
		{"булево строкой", []string{"xs:boolean"}, "true", nil, false},
		{"число", []string{"xs:decimal"}, int64(20), int64(20), true},
		{"целое с точкой", []string{"xs:decimal"}, 2.0, int64(2), true},
		{"дробное", []string{"xs:decimal"}, 2.5, 2.5, true},
		{"число строкой", []string{"xs:decimal"}, "2", nil, false},
		{"строка", []string{"xs:string"}, "Р", "Р", true},
		{"дата", []string{"xs:dateTime"}, "2026-01-01T00:00:00", nil, false},
		{"составной", []string{"xs:string", "xs:decimal"}, "1", nil, false},
		{"перечисление", enum, " Полный ", &base.Ref{Kind: "enum", Type: enumType, Name: "полный"}, true},
		{"пустое перечисление", enum, nil, base.EmptyValue(enum), true},
		{"пустая ссылка", ref, nil, base.EmptyValue(ref), true},
		{"ссылка", ref, canon.O("title", "Иванов", "ref", "1", "type", "Справочник.Пользователи"),
			&base.Ref{Kind: "filled", Type: refType}, true},
		{"персональное", ref, canon.O("type", "Справочник.Пользователи", "hidden", true), nil, false},
		{"ссылка строкой", ref, "Иванов", nil, false},
	}
	for _, c := range cases {
		got, ok := extBaseValue(c.types, c.v)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v %v, ждали %#v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// Спрашивать у базы – булево, число, перечисление, ссылку; текст (пароли, ключи), хранилище, коллекции, дату, составной
// тип – нет.
func TestExtBaseAsk(t *testing.T) {
	for types, want := range map[string]bool{"xs:boolean": true, "xs:decimal": true, "cfg:EnumRef.Режимы": true,
		"cfg:CatalogRef.Валюты": true, "xs:string": false, "v8:ValueStorage": false, "v8:FixedStructure": false,
		"xs:dateTime": false, "v8:UUID": false, "xs:string xs:decimal": false} {
		if got := ExtBaseAsk(strings.Fields(types)); got != want {
			t.Errorf("%s: %v, ждали %v", types, got, want)
		}
	}
}

// extBaseTypeXML – объект метаданных kind с именем name и типом значения typ (Constants/, SessionParameters/).
func extBaseTypeXML(kind, name, typ string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <` + kind + ` uuid="00000000-0000-0000-0000-000000000009">
    <Properties><Name>` + name + `</Name><Type><v8:Type>` + typ + `</v8:Type></Type></Properties>
  </` + kind + `>
</MetaDataObject>`
}

// Форма читает булеву константу, ссылочный параметр сеанса и константу-дату. База дала все три: первые две – в прогоне,
// решения по ним – «снимок»; дата – неизвестна, как без базы. Данные сценария – поверх базы; без base.Ext – как прежде.
func TestExtBaseData(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tЕсли Константы.ВестиУчет.Получить() Тогда\n\t\tОбъект.Вид = \"учёт\";\n\tКонецЕсли;\n" +
		"\tЕсли ЗначениеЗаполнено(ПараметрыСеанса.ТекущийПользователь) Тогда\n" +
		"\t\tОбъект.Вид = Объект.Вид + \"+п\";\n\tКонецЕсли;\n" +
		"\tЕсли Константы.ДатаЗапрета.Получить() = Дата(1, 1, 1) Тогда\n" +
		"\t\tОбъект.Вид = Объект.Вид + \"+д\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	repo := extFormWitRepoFiles(t, map[string]string{extFormWitPath: mod,
		"src/cf/Constants/ВестиУчет.xml":   extBaseTypeXML("Constant", "ВестиУчет", "xs:boolean"),
		"src/cf/Constants/ДатаЗапрета.xml": extBaseTypeXML("Constant", "ДатаЗапрета", "xs:dateTime"),
		"src/cf/SessionParameters/ТекущийПользователь.xml": extBaseTypeXML("SessionParameter", "ТекущийПользователь",
			"cfg:CatalogRef.Пользователи")})
	consts := canon.Obj{{K: "ВестиУчет", V: true}, {K: "ДатаЗапрета", V: "2026-01-01T00:00:00"}}
	session := canon.Obj{{K: "ТекущийПользователь", V: canon.O("title", "Иванов", "ref", "1", "type",
		"Справочник.Пользователи")}}
	withBase, err := repo.WithBase(canon.Obj{}, consts, session, "база")
	if err != nil {
		t.Fatal(err)
	}
	_, _, from, err := extBaseData(withBase, nil, py.NewDict[string, any]())
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"const:вестиучет": true, "session:текущийпользователь": true}; !reflect.DeepEqual(from,
		want) {
		t.Errorf("входы из базы: %v, ждали %v", from, want)
	}
	grounds := func(r *Run) string {
		b, err := NewBrief(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		md := b.Markdown(Budget)
		_, rest, _ := strings.Cut(md, "Основания решений")
		line, _, _ := strings.Cut(rest, ".") // счёт оснований, без легенды
		return line
	}
	run := func(r *Run, err error) *Run {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	spec := func(data canon.Obj) Spec {
		return canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", data, "change", []any{},
			"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	}
	if got := grounds(run(Scenario(withBase, spec(canon.Obj{})))); !strings.Contains(got, "снимок 2") {
		t.Errorf("константа и параметр сеанса из базы – не «снимок»: %q", got)
	}
	if got := grounds(run(Scenario(withBase, spec(canon.Obj{{K: "Константы.ВестиУчет", V: false}})))); !strings.Contains(
		got, "снимок 1") || !strings.Contains(got, "сценарий 1") {
		t.Errorf("данные сценария – поверх базы: %q", got)
	}
	base.Ext = false
	if got := grounds(run(Scenario(withBase, spec(canon.Obj{})))); strings.Contains(got, "снимок") {
		t.Errorf("без base.Ext – как прежде: %q", got)
	}
}
