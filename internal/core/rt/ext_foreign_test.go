// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): Заполнить() чужого объекта – его ОбработкаЗаполнения; ЗаполнитьЗначенияСвойств
// в чужой объект – по его реквизитам; режим записи, который решают данные.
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

const extForeignMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Document uuid="00000000-0000-0000-0000-000000000002">
    <Properties><Name>Чужой</Name></Properties>
    <ChildObjects>
      <Attribute uuid="2"><Properties><Name>Статус</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="3"><Properties><Name>Комментарий</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="4"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
    </ChildObjects>
  </Document>
</MetaDataObject>`

// модуль объекта «Чужой»: заполнение из структуры и свои реквизиты (Вид – и у основного объекта формы)
const extForeignModule = "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
	"ЗаполнитьЗначенияСвойств(ЭтотОбъект, ДанныеЗаполнения);\nКомментарий = \"из заполнения\";\nВид = \"чужой\";\n" +
	"КонецПроцедуры\n"

// открытие формы: чужой документ заполняется и пишется в режиме, который решает ПроверитьЗаполнение(); второй –
// ЗаполнитьЗначенияСвойств и запись
const extForeignForm = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
	"Д = Документы.Чужой.СоздатьДокумент();\nП = Новый Структура(\"Статус, Лишнее\", \"Утвержден\", 1);\n" +
	"Д.Заполнить(П);\nЕсли Д.ПроверитьЗаполнение() Тогда\nРежим = РежимЗаписиДокумента.Проведение;\nИначе\n" +
	"Режим = РежимЗаписиДокумента.Запись;\nКонецЕсли;\nД.Записать(Режим);\n" +
	"С = Документы.Чужой.СоздатьДокумент();\nЗаполнитьЗначенияСвойств(С, П);\n" +
	"С.Записать(РежимЗаписиДокумента.Запись);\nКонецПроцедуры\n"

func extForeignRun(t *testing.T) string {
	t.Helper()
	return extForeignRunWith(t, extForeignMeta, "Document", "Чужой", extForeignModule, extForeignForm)
}

// extForeignRunWith – прогон формы extItemsArgs с модулем form и чужим объектом typ.name (метаданные metaXML, модуль
// объекта module).
func extForeignRunWith(t *testing.T, metaXML, typ, name, module, form string) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", form}}
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "objects" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: typ + "." + py.Lower(name), V: name})
				}
			}
		}
	}
	m, err := meta.LoadMeta(metaXML)
	if err != nil {
		t.Fatal(err)
	}
	sh := rt.NewShared()
	a := startRunArgs(sh, args)
	a.Loader = func(kind, t, n string) []base.ModuleText {
		if kind == "object" && t == typ && n == name {
			return []base.ModuleText{{Origin: "конфигурация", Text: module}}
		}
		return []base.ModuleText{}
	}
	a.Facts = &rt.Facts{Register: func(kind, n string) *meta.Meta {
		if kind == typ && n == name {
			return m
		}
		return nil
	}}
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtForeign(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = false
	off := extForeignRun(t)
	base.Ext = true
	on := extForeignRun(t)
	for _, c := range []struct {
		name, out, want string
		has             bool
	}{
		{"выкл: полей заполнения нет", off, `"fields":{},"src":"Д.Записать(Режим);"`, true},
		{"выкл: ЗаполнитьЗначенияСвойств не ставит", off, `"fields":{},"mode":"запись"`, true},
		{"выкл: режим не показан", off, "решают данные", false},
		{"вкл: поля обработчика", on, `"fields":{"Статус":"«Утвержден»","Комментарий":"«из заполнения»","Вид":"«чужой»"},` +
			`"mode":"решают данные","src":"Д.Записать(Режим);"`, true},
		{"вкл: ЗаполнитьЗначенияСвойств – реквизиты", on, `"fields":{"Статус":"«Утвержден»"},"mode":"запись"`, true},
		{"вкл: не реквизит", on, `"Лишнее"`, false},
	} {
		if strings.Contains(c.out, c.want) != c.has {
			t.Errorf("%s: ждали %v «%s»\n%s", c.name, c.has, c.want, extForeignEvents(c.out))
		}
	}
	// Вид чужого объекта – не реквизит формы: в журнале его нет нигде, кроме полей чужой записи
	if n := strings.Count(on, "«чужой»"); n != 1 {
		t.Errorf("«чужой» в итоге %d раз, ждали 1 (поле чужой записи)\n%s", n, on)
	}
}

// extForeignEvents – события fwrite и assign итога (для отладки и проверок).
func extForeignEvents(out string) string {
	var b strings.Builder
	for _, k := range []string{`"fwrite"`, `"assign"`} {
		s := out
		for {
			i := strings.Index(s, k)
			if i < 0 {
				break
			}
			b.WriteString(s[max(i-50, 0):min(i+400, len(s))] + "\n")
			s = s[i+len(k):]
		}
	}
	return b.String()
}

const extAddrMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Task uuid="00000000-0000-0000-0000-000000000003">
    <Properties><Name>Поручение</Name></Properties>
    <ChildObjects>
      <Attribute uuid="2"><Properties><Name>Описание</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <AddressingAttribute uuid="3"><Properties><Name>Исполнитель</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></AddressingAttribute>
    </ChildObjects>
  </Task>
</MetaDataObject>`

// TestExtAddressing – своё (только Go, base.Ext): реквизит адресации задачи – реквизит объекта (ЗаполнитьЗначенияСвойств
// ставит его), имя поля – как в метаданных, а не как написал код; стандартный реквизит – как у платформы.
func TestExtAddressing(t *testing.T) {
	form := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"З = Задачи.Поручение.СоздатьЗадачу();\n" +
		"ЗаполнитьЗначенияСвойств(З, Новый Структура(\"исполнитель, Описание\", \"Иванов\", \"х\"));\n" +
		"З.Записать();\nП = Задачи.Поручение.СоздатьЗадачу();\nП.исполнитель = \"Петров\";\nП.наименование = \"н\";\n" +
		"П.Записать();\nКонецПроцедуры\n"
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	on := extForeignRunWith(t, extAddrMeta, "Task", "Поручение", "", form)
	for _, want := range []string{`"fields":{"Исполнитель":"«Иванов»","Описание":"«х»"}`,
		`"fields":{"Исполнитель":"«Петров»","Наименование":"«н»"}`} {
		if !strings.Contains(on, want) {
			t.Errorf("нет %s\n%s", want, extForeignEvents(on))
		}
	}
	base.Ext = false
	if off := extForeignRunWith(t, extAddrMeta, "Task", "Поручение", "", form); strings.Contains(off, `"Исполнитель"`) {
		t.Errorf("без Ext реквизит адресации известен\n%s", extForeignEvents(off))
	}
}

const extFtsMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Document uuid="00000000-0000-0000-0000-000000000004">
    <Properties><Name>Установка</Name></Properties>
    <ChildObjects>
      <TabularSection uuid="5"><Properties><Name>Формы</Name></Properties><ChildObjects>
        <Attribute uuid="6"><Properties><Name>Используется</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute>
        <Attribute uuid="7"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      </ChildObjects></TabularSection>
    </ChildObjects>
  </Document>
</MetaDataObject>`

// TestExtForeignTs – своё (только Go, base.Ext): строки табличной части нового чужого документа, которые код добавил
// перед записью, – в полях записи (колонки, которые поставил код; пустые значения новой строки – нет).
func TestExtForeignTs(t *testing.T) {
	form := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"Д = Документы.Установка.СоздатьДокумент();\nС = Д.Формы.Добавить();\nС.Используется = Истина;\n" +
		"С = Д.Формы.Добавить();\nС.Используется = Ложь;\nД.Записать();\nКонецПроцедуры\n"
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	on := extForeignRunWith(t, extFtsMeta, "Document", "Установка", "", form)
	if want := `"fields":{"Формы":"строк 2","Формы.Используется":"Истина; Ложь"}`; !strings.Contains(on, want) {
		t.Errorf("нет %s\n%s", want, extForeignEvents(on))
	}
	base.Ext = false
	if off := extForeignRunWith(t, extFtsMeta, "Document", "Установка", "", form); strings.Contains(off, `"Формы`) {
		t.Errorf("без Ext строки табличной части известны\n%s", extForeignEvents(off))
	}
}

const extRecMgrMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <InformationRegister uuid="00000000-0000-0000-0000-000000000005">
    <Properties><Name>Состояния</Name></Properties>
    <ChildObjects>
      <Dimension uuid="8"><Properties><Name>Договор</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Dimension>
      <Resource uuid="9"><Properties><Name>Документ</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Resource>
    </ChildObjects>
  </InformationRegister>
</MetaDataObject>`

// TestExtRecMgr – своё (только Go, base.Ext): менеджер записи регистра сведений – чужим объектом: поля, которые
// поставил код, – в записи (fwrite).
func TestExtRecMgr(t *testing.T) {
	form := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"М = РегистрыСведений.Состояния.СоздатьМенеджерЗаписи();\nМ.договор = \"Д1\";\nМ.Документ = \"Док\";\n" +
		"М.Записать(Истина);\nКонецПроцедуры\n"
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	on := extForeignRunWith(t, extRecMgrMeta, "InformationRegister", "Состояния", "", form)
	want := `"what":"РегистрСведений.Состояния (менеджер записи)","op":"Записать","new":false,` +
		`"fields":{"Договор":"«Д1»","Документ":"«Док»"},"src"` // Записать(Замещать) – без режима
	if !strings.Contains(on, want) {
		t.Errorf("нет %s\n%s", want, extForeignEvents(on))
	}
	base.Ext = false
	if off := extForeignRunWith(t, extRecMgrMeta, "InformationRegister", "Состояния", "", form); strings.Contains(off,
		"менеджер записи") {
		t.Errorf("без Ext менеджер записи известен\n%s", extForeignEvents(off))
	}
}
