// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле, которого нет у объекта ссылки, – исключение на пути.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

// extRefPartners – справочник Партнёры: реквизиты ИНН (строка) и Головной (ссылка на Партнёры), табличная часть
// Контакты.
const extRefPartners = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Catalog uuid="00000000-0000-0000-0000-000000000005">
    <Properties><Name>Партнёры</Name></Properties>
    <ChildObjects>
      <Attribute uuid="2"><Properties><Name>ИНН</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="3"><Properties><Name>Головной</Name><Type><v8:Type>cfg:CatalogRef.Партнёры</v8:Type></Type>` +
	`</Properties></Attribute>
      <TabularSection uuid="4"><Properties><Name>Контакты</Name></Properties><ChildObjects/></TabularSection>
    </ChildObjects>
  </Catalog>
</MetaDataObject>`

// extRefRun – прогон открытия формы extItemsArgs с модулем text: у документа Тест – реквизиты Контрагент (Партнёры),
// Составной (Партнёры или строка) и Чужой (ссылка на справочник, которого нет в каталоге); метаданные справочника и
// документа – Facts.Object, общий реквизит – ОбластьДанных; stale – Facts.Stale.
func extRefRun(t *testing.T, text string, stale map[string]bool) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	var doc string
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", text}}
		case "meta":
			m := args[i].V.(canon.Obj)
			attr := func(name, types string) string {
				return `<Attribute uuid="` + name + `"><Properties><Name>` + name + `</Name><Type>` + types +
					`</Type></Properties></Attribute>`
			}
			doc = strings.Replace(m[0].V.(string), "</ChildObjects>", attr("Контрагент",
				`<v8:Type>cfg:CatalogRef.Партнёры</v8:Type>`)+attr("Составной",
				`<v8:Type>cfg:CatalogRef.Партнёры</v8:Type><v8:Type>xs:string</v8:Type>`)+attr("Чужой",
				`<v8:Type>cfg:CatalogRef.Нет</v8:Type>`)+"</ChildObjects>", 1)
			m[0].V = doc
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "objects" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: "Catalog.партнёры", V: "Партнёры"})
				}
			}
		}
	}
	partners, err := meta.LoadMeta(extRefPartners)
	if err != nil {
		t.Fatal(err)
	}
	test, err := meta.LoadMeta(doc)
	if err != nil {
		t.Fatal(err)
	}
	a := startRunArgs(rt.NewShared(), args)
	a.Catalog.Attrs = py.NewDict[string, string]()
	a.Catalog.Attrs.Set("областьданных", "ОбластьДанных")
	a.Facts = &rt.Facts{
		Register: func(string, string) *meta.Meta { return nil },
		Object: func(kind, n string) *meta.Meta {
			switch {
			case kind == "Catalog" && n == "Партнёры":
				return partners
			case kind == "Document" && n == "Тест":
				return test
			}
			return nil
		},
		Stale: stale,
	}
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtRefField(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	for _, c := range []struct {
		name, body, raise string // raise – имя в ошибке; "" – путь идёт дальше
	}{
		{"нет поля", "А = Объект.Контрагент.ИНИ;\n", "ИНИ"},
		{"поля есть", "А = Объект.Контрагент.ИНН;\nБ = Объект.Контрагент.Наименование;\nВ = Объект.Контрагент.Description;\n" +
			"Г = Объект.Контрагент.Контакты;\nД = Объект.Контрагент.ОбластьДанных;\nЕ = Объект.Контрагент.ЭтоГруппа;\n" +
			"Ж = Объект.Контрагент.Ссылка;\n", ""},
		{"через ссылку дальше", "А = Объект.Контрагент.Головной.Головной.ИНИ;\n", "ИНИ"},
		{"через ссылку дальше, поле есть", "А = Объект.Контрагент.Головной.ИНН;\n", ""},
		{"составной: поля нет", "А = Объект.Составной.ИНИ;\n", "ИНИ"},
		{"составной: поле есть", "А = Объект.Составной.ИНН;\n", ""},
		{"Ссылка объекта формы", "А = Объект.Ссылка.Контрагент;\nБ = Объект.Ссылка.Котрагент;\n", "Котрагент"},
		{"присваивание полю", "Объект.Контрагент.ИНИ = 1;\n", "ИНИ"},
		{"метаданных типа нет", "А = Объект.Чужой.ИНИ;\n", ""},
		{"метод", "А = Объект.Контрагент.ПолучитьОбъект();\n", ""},
		{"внутри Попытка", "Попытка\nА = Объект.Контрагент.ИНИ;\nИсключение\nКонецПопытки;\n", ""},
		{"поле объекта формы", "А = Объект.Вид;\nБ = Объект.Контрагент;\nВ = Объект.Ссылка;\nГ = Объект.Номер;\n" +
			"Д = Объект.ОбластьДанных;\nЕ = Объект.Number;\nЖ = Объект.Котрагент;\n", "Котрагент"},
		{"метод объекта формы", "А = Объект.Свойство(\"Вид\");\n", ""},
		{"параметр с именем Объект", "Проверить(Новый Структура(\"Контрагент, Котрагент\", Новый Структура(\"ИНИ\", 1), 1));\n",
			""},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			text := head + c.body + tail
			if strings.Contains(c.body, "Проверить(") {
				text += "\n&НаСервере\nПроцедура Проверить(Объект)\nА = Объект.Контрагент.ИНИ;\nБ = Объект.Котрагент;\n" +
					"КонецПроцедуры\n"
			}
			got := extRefRun(t, text, nil)
			want := c.raise != "" && ext
			if raised := strings.Contains(got, rt.NoItem); raised != want ||
				want && !strings.Contains(got, rt.NoItem+" ("+c.raise+")") {
				t.Errorf("Ext=%v %s: ошибка %v, ждали %v\n%.800s", ext, c.name, raised, want, got)
			}
		}
	}
}

// Метаданные, которые правка ветки меняет, а прогон не применяет (Facts.Stale): «нет в метаданных» по этому объекту –
// не ошибка (новый реквизит ветки), по остальным – как раньше.
func TestExtStale(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	for _, c := range []struct {
		name, body, stale, raise string
	}{
		{"поле объекта формы", "А = Объект.Котрагент;\n", "document.тест", ""},
		{"поле через ссылку", "А = Объект.Контрагент.ИНИ;\n", "catalog.партнёры", ""},
		{"другой объект ветки", "А = Объект.Котрагент;\n", "catalog.партнёры", "Котрагент"},
		{"метод простого реквизита", "А = Объект.Контрагент.ИНН.Пустая();\n", "catalog.партнёры", ""},
		{"метод простого реквизита, ветка не меняет", "А = Объект.Контрагент.ИНН.Пустая();\n", "catalog.другой", "Пустая"},
	} {
		got := extRefRun(t, head+c.body+tail, map[string]bool{c.stale: true})
		msg := rt.NoItem
		if c.raise == "Пустая" {
			msg = rt.ExtNotObject
		}
		if raised := strings.Contains(got, rt.NoItem) || strings.Contains(got, rt.ExtNotObject); raised != (c.raise != "") ||
			c.raise != "" && !strings.Contains(got, msg+" ("+c.raise+")") {
			t.Errorf("%s: ошибка %v, ждали %q\n%.800s", c.name, raised, c.raise, got)
		}
	}
}
