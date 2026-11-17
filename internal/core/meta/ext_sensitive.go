// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Разделы данных базы клиента (только Go, base.Ext; список – conform/EXT.md): в какой раздел окна подтверждения
// попадает значение, которое исполнитель просит прочитать в базе клиента (запрос данных мастера и Flow), – по виду
// ключа профиля и типам метаданных; персональные данные (физлица и пользователи) исполнитель не запрашивает.
package meta

import (
	"slices"
	"strings"
)

// Разделы запроса данных базы.
const (
	SectionOptions   = "options"   // функциональные опции
	SectionSettings  = "settings"  // константа или параметр сеанса: булево, перечисление
	SectionRef       = "ref"       // константа или параметр сеанса – ссылка: «Настройки», если предопределённая (решает коннектор)
	SectionSensitive = "sensitive" // строки, числа, даты, записи справочников и документов
	SectionPersonal  = "personal"  // персональные данные: не загружаем
)

// personalCatalogs – справочники физлиц и пользователей; «КонтактныеЛица...» – по началу имени.
var personalCatalogs = []string{"ФизическиеЛица", "Сотрудники", "Пользователи", "ВнешниеПользователи"}

const personalPrefix = "КонтактныеЛица"

// PersonalTS – табличная часть контактной информации: адреса, телефоны, почта.
const PersonalTS = "КонтактнаяИнформация"

func personalCatalog(name string) bool {
	return slices.Contains(personalCatalogs, name) || strings.HasPrefix(name, personalPrefix)
}

// refOf – тип-ссылка XML («cfg:CatalogRef.Имя», «CatalogRef.Имя») → вид («Catalog») и имя.
func refOf(t string) (kind, name string, ok bool) {
	if i := strings.IndexByte(t, ':'); i >= 0 {
		t = t[i+1:]
	}
	head, name, found := strings.Cut(t, ".")
	if !found || !strings.HasSuffix(head, "Ref") || name == "" {
		return "", "", false
	}
	return strings.TrimSuffix(head, "Ref"), name, true
}

// PersonalType – тип – ссылка на справочник физлиц или пользователей.
func PersonalType(t string) bool {
	kind, name, ok := refOf(t)
	return ok && kind == "Catalog" && personalCatalog(name)
}

// PersonalTypes – среди типов значения есть ссылка на персональные данные (составной тип – тоже).
func PersonalTypes(types []string) bool {
	return slices.ContainsFunc(types, PersonalType)
}

// PersonalObject – объект «Вид.Имя» (по-русски или по-английски) – справочник физлиц или пользователей.
func PersonalObject(obj string) bool {
	kind, name, _ := strings.Cut(obj, ".")
	return (kind == "Справочник" || kind == "Catalog") && personalCatalog(name)
}

// PersonalMeta – записи объекта – персональные данные: справочник физлиц или пользователей, регистр с измерением такого
// типа.
func PersonalMeta(m *Meta) bool {
	if m == nil {
		return false
	}
	if m.Kind == "Catalog" && personalCatalog(m.Name) {
		return true
	}
	if strings.HasSuffix(m.Kind, "Register") && m.Attrs != nil {
		for _, a := range m.Attrs.All() {
			if a != nil && a.Role == "Dimension" && PersonalTypes(a.Types) {
				return true
			}
		}
	}
	return false
}

// TypeKind – вид значения по типам: bool, enum, num, str, date, ref; составной тип из ссылок – ref.
func TypeKind(types []string) string {
	kinds := map[string]bool{}
	for _, t := range types {
		switch t {
		case "xs:boolean":
			kinds["bool"] = true
		case "xs:decimal":
			kinds["num"] = true
		case "xs:string":
			kinds["str"] = true
		case "xs:dateTime":
			kinds["date"] = true
		default:
			if kind, _, ok := refOf(t); ok {
				if kind == "Enum" {
					kinds["enum"] = true
				} else {
					kinds["ref"] = true
				}
			} else {
				kinds["str"] = true
			}
		}
	}
	if len(kinds) == 1 {
		for k := range kinds {
			return k
		}
	}
	if kinds["ref"] && !kinds["str"] && !kinds["num"] && !kinds["date"] && !kinds["bool"] {
		return "ref"
	}
	return "str"
}

// Section – раздел значения по ключу профиля («fo:», «const:», «session:», «sample:», «records:», «doc:») и типам:
// опция – options; константа и параметр сеанса – булево и перечисление – settings, ссылка – ref, прочее – sensitive;
// записи и значения записей – sensitive; ссылка на физлиц и пользователей – personal.
func Section(key string, types []string) string {
	kind, _, _ := strings.Cut(key, ":")
	if kind == "fo" {
		return SectionOptions
	}
	if PersonalTypes(types) {
		return SectionPersonal
	}
	if kind != "const" && kind != "session" || len(types) == 0 {
		return SectionSensitive
	}
	if !slices.ContainsFunc(types, func(t string) bool {
		k, _, ok := refOf(t)
		return t != "xs:boolean" && !(ok && k == "Enum")
	}) {
		return SectionSettings
	}
	if TypeKind(types) == "ref" {
		return SectionRef
	}
	return SectionSensitive
}
