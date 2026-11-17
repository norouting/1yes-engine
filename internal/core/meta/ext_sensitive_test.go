// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Разделы данных базы клиента (только Go, base.Ext; conform/EXT.md): правило по метаданным – опции, настройки,
// ссылки, чувствительное и персональные данные, которые исполнитель не запрашивает.
package meta

import (
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

func TestSectionByKeyAndType(t *testing.T) {
	cases := []struct {
		key   string
		types []string
		want  string
	}{
		// опция – всегда «Опции», типов у неё нет
		{"fo:ИспользоватьСклады", nil, SectionOptions},
		// константа и параметр сеанса: булево, перечисление – «Настройки»
		{"const:ИспользоватьСклады", []string{"xs:boolean"}, SectionSettings},
		{"const:ВидУчета", []string{"cfg:EnumRef.ВидыУчета"}, SectionSettings},
		{"session:РежимОбмена", []string{"xs:boolean"}, SectionSettings},
		{"const:Признак", []string{"xs:boolean", "cfg:EnumRef.ВидыУчета"}, SectionSettings},
		// ссылка – раздел решает коннектор (предопределённая – «Настройки»)
		{"const:ОсновнаяОрганизация", []string{"cfg:CatalogRef.Организации"}, SectionRef},
		{"session:ТекущаяОрганизация", []string{"cfg:CatalogRef.Организации", "cfg:DocumentRef.Заказ"}, SectionRef},
		// строка, число, дата – «Чувствительные»
		{"const:ЗаголовокСистемы", []string{"xs:string"}, SectionSensitive},
		{"const:Порог", []string{"xs:decimal"}, SectionSensitive},
		{"const:ДатаЗапрета", []string{"xs:dateTime"}, SectionSensitive},
		{"const:Смешанный", []string{"xs:boolean", "xs:string"}, SectionSensitive},
		{"const:БезТипа", nil, SectionSensitive},
		// значения записей и наборы – «Чувствительные» при любом типе (И1: настройки – только константы и сеанс)
		{"sample:Справочник.Организации.Активна#1", []string{"xs:boolean"}, SectionSensitive},
		{"sample:Справочник.Организации.Вид#1", []string{"cfg:EnumRef.ВидыОрганизаций"}, SectionSensitive},
		{"sample:Справочник.Организации.Банк#1", []string{"cfg:CatalogRef.Банки"}, SectionSensitive},
		{"records:Справочник.Склады", nil, SectionSensitive},
		{"doc:Склад", []string{"cfg:CatalogRef.Склады"}, SectionSensitive},
		// ссылка на физлиц и пользователей – персональные данные, где бы ни встретилась
		{"session:ТекущийПользователь", []string{"cfg:CatalogRef.Пользователи"}, SectionPersonal},
		{"const:Руководитель", []string{"cfg:CatalogRef.ФизическиеЛица"}, SectionPersonal},
		{"const:Ответственный", []string{"cfg:CatalogRef.Сотрудники", "cfg:CatalogRef.Организации"}, SectionPersonal},
		{"sample:Документ.Заказ.Контакт#1", []string{"cfg:CatalogRef.КонтактныеЛицаПартнеров"}, SectionPersonal},
		{"sample:Документ.Заказ.Автор#1", []string{"cfg:CatalogRef.ВнешниеПользователи"}, SectionPersonal},
		// опция не бывает персональной: тип у неё булево
		{"fo:Пользователи", []string{"cfg:CatalogRef.Пользователи"}, SectionOptions},
	}
	for _, c := range cases {
		if got := Section(c.key, c.types); got != c.want {
			t.Errorf("Section(%q, %v) = %q, ждали %q", c.key, c.types, got, c.want)
		}
	}
}

func TestPersonalObjects(t *testing.T) {
	for obj, want := range map[string]bool{
		"Справочник.ФизическиеЛица": true, "Catalog.Пользователи": true, "Справочник.Сотрудники": true,
		"Справочник.КонтактныеЛица": true, "Справочник.КонтактныеЛицаПартнеров": true,
		"Справочник.ВнешниеПользователи": true, "Справочник.Организации": false, "Документ.ФизическиеЛица": false,
		"РегистрСведений.Пользователи": false,
	} {
		if got := PersonalObject(obj); got != want {
			t.Errorf("PersonalObject(%q) = %v", obj, got)
		}
	}
	for typ, want := range map[string]bool{
		"cfg:CatalogRef.ФизическиеЛица": true, "CatalogRef.Пользователи": true, "cfg:DocumentRef.Пользователи": false,
		"cfg:CatalogRef.Банки": false, "xs:string": false,
	} {
		if got := PersonalType(typ); got != want {
			t.Errorf("PersonalType(%q) = %v", typ, got)
		}
	}
}

func TestPersonalMeta(t *testing.T) {
	attrs := func(kv ...any) *py.Dict[string, *Attr] {
		d := py.NewDict[string, *Attr]()
		for i := 0; i < len(kv); i += 2 {
			d.Set(kv[i].(string), kv[i+1].(*Attr))
		}
		return d
	}
	cat := &Meta{Kind: "Catalog", Name: "Пользователи", Attrs: attrs()}
	org := &Meta{Kind: "Catalog", Name: "Организации",
		Attrs: attrs("Руководитель", &Attr{Types: []string{"cfg:CatalogRef.ФизическиеЛица"}, Role: "Attribute"})}
	// регистр с измерением-физлицом – персональные данные; ресурс-физлицо и реквизит справочника – нет
	reg := &Meta{Kind: "InformationRegister", Name: "КонтактыФизлиц",
		Attrs: attrs("ФизЛицо", &Attr{Types: []string{"cfg:CatalogRef.ФизическиеЛица"}, Role: "Dimension"})}
	res := &Meta{Kind: "AccumulationRegister", Name: "Выработка",
		Attrs: attrs("Товар", &Attr{Types: []string{"cfg:CatalogRef.Товары"}, Role: "Dimension"},
			"Исполнитель", &Attr{Types: []string{"cfg:CatalogRef.Сотрудники"}, Role: "Resource"})}
	for m, want := range map[*Meta]bool{cat: true, org: false, reg: true, res: false, nil: false} {
		if got := PersonalMeta(m); got != want {
			name := "nil"
			if m != nil {
				name = m.Kind + "." + m.Name
			}
			t.Errorf("PersonalMeta(%s) = %v", name, got)
		}
	}
}

func TestTypeKind(t *testing.T) {
	for _, c := range []struct {
		types []string
		want  string
	}{
		{[]string{"xs:boolean"}, "bool"}, {[]string{"cfg:EnumRef.X"}, "enum"}, {[]string{"xs:decimal"}, "num"},
		{[]string{"xs:string"}, "str"}, {[]string{"xs:dateTime"}, "date"}, {[]string{"cfg:CatalogRef.X"}, "ref"},
		{[]string{"cfg:CatalogRef.X", "cfg:DocumentRef.Y"}, "ref"}, {[]string{"cfg:CatalogRef.X", "cfg:EnumRef.Y"}, "ref"},
		{[]string{"xs:string", "xs:decimal"}, "str"}, {nil, "str"},
	} {
		if got := TypeKind(c.types); got != c.want {
			t.Errorf("TypeKind(%v) = %q, ждали %q", c.types, got, c.want)
		}
	}
}
