// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"encoding/json"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
)

// kindOf – вид объекта в родительном падеже для шага: «Изучаю устройство документа «Заказ клиента»».
var kindOf = map[string]string{
	"Document": "документа", "Catalog": "справочника", "DataProcessor": "обработки", "Report": "отчёта",
	"InformationRegister": "регистра сведений", "AccumulationRegister": "регистра накопления",
	"AccountingRegister": "регистра бухгалтерии", "CalculationRegister": "регистра расчёта",
	"ChartOfCharacteristicTypes": "плана видов характеристик", "ChartOfAccounts": "плана счетов",
	"ChartOfCalculationTypes": "плана видов расчёта", "BusinessProcess": "бизнес-процесса", "Task": "задачи",
	"ExchangePlan": "плана обмена", "Enum": "перечисления", "DocumentJournal": "журнала документов",
	"CommonForm": "общей формы", "Constant": "константы", "Role": "роли",
}

// dirTypes – папка выгрузки → тип метаданных (обратное source.ExtDirs).
var dirTypes = func() map[string]string {
	m := map[string]string{}
	for _, t := range source.ExtDirs.Keys() {
		d, _ := source.ExtDirs.Get(t)
		m[d] = t
	}
	return m
}()

// Step – что делается сейчас, словами аналитика: действие и объект его синонимом. Шаг видит пользователь чата: ни
// кода (имён процедур и модулей, путей, шаблонов и запросов поиска), ни подсказок, как устроен ответ (чтение кода,
// поиск по коду, моделирование, общие модули, расширения), – только то, что аналитик видит в программе.
func (e *Env) Step(name, args string) string {
	var a struct {
		Object, Action, Query, Address, Text, Scope, Path, Pattern string
		FilePath                                                   string `json:"file_path"`
		Paths                                                      []string
	}
	_ = json.Unmarshal([]byte(args), &a)
	if a.Object == "" {
		a.Object = e.Object
	}
	switch name {
	case "find_object":
		return "Ищу подходящие объекты в конфигурации"
	case "object_info":
		return join("Изучаю устройство", e.objRef(a.Object))
	case "run_scenario":
		what := map[string]string{"write": "Разбираю запись", "post": "Разбираю проведение"}[a.Action]
		if what == "" {
			what = "Разбираю работу формы"
		}
		return join(what, e.objRef(a.Object))
	case "rules":
		return join("Разбираю условия работы", e.objRef(a.Object))
	case "read_code":
		return e.addressStep(a.Address)
	case "read":
		if a.FilePath != "" {
			a.Path = a.FilePath
		}
		return e.pathStep(a.Path)
	case "find_code", "grep", "search_code":
		obj := ""
		if name == "find_code" && a.Scope != "all" {
			obj = e.objRef(a.Object)
		} else if len(a.Paths) == 1 {
			if t, n := pathObject(a.Paths[0]); t != "" && t != "CommonModule" {
				obj = e.named2(t, n)
			}
		}
		if obj != "" {
			return "Разбираю логику " + obj
		}
		return "Ищу связанные места в конфигурации"
	case "glob":
		return "Просматриваю состав конфигурации"
	case "search_object", "search_form", "get_object_relations":
		return "Смотрю описание объектов"
	case "get_enum_values":
		return "Смотрю значения перечислений"
	case "functional_option_values":
		return "Смотрю настройки функциональных опций"
	}
	return "Изучаю конфигурацию"
}

// objRef – «документа «Заказ клиента»» по «Вид.Имя» (русский или английский тип); не разобрано – пусто.
func (e *Env) objRef(ref string) string {
	t, n, _, err := source.ParseObject(ref)
	if err != nil {
		return ""
	}
	return e.named2(t, n)
}

// named2 – вид в родительном падеже и синоним: «документа «Заказ клиента»»; синонима нет – только вид (имя
// метаданных аналитику не показываем).
func (e *Env) named2(t, name string) string {
	kind := kindOf[t]
	syn := ""
	if e.Repo != nil {
		syn = e.synonym(t, name)
	}
	if syn == "" {
		return kind
	}
	if kind == "" {
		return "«" + syn + "»"
	}
	return kind + " «" + syn + "»"
}

// addressStep – шаг read_code по адресу «Вид.Имя.МО.Процедура», «МО.Процедура» (объект страницы) или
// «ОбщийМодуль.Процедура».
func (e *Env) addressStep(addr string) string {
	parts := strings.Split(addr, ".")
	obj, mod := e.Object, ""
	switch {
	case len(parts) >= 3 && source.RuTypes.Has(parts[0]):
		obj, mod = parts[0]+"."+parts[1], parts[2]
	case len(parts) >= 1 && isModuleKind(parts[0]):
		mod = parts[0]
	default:
		return commonStep()
	}
	if strings.HasPrefix(mod, "ФМ") {
		return join("Разбираю логику формы", e.objRef(obj))
	}
	return join("Разбираю логику", e.objRef(obj))
}

func isModuleKind(s string) bool {
	switch s {
	case "МО", "ММ", "МН", "ФМ", "Лок":
		return true
	}
	return strings.HasPrefix(s, "ФМ:")
}

// commonStep – общий модуль: ни имени, ни синонима (это код), только то, что логика общая.
func commonStep() string {
	return "Изучаю общую логику конфигурации"
}

// pathStep – шаг чтения файла выгрузки: что это (логика, форма, реквизиты, права, макет) и чьё.
func (e *Env) pathStep(path string) string {
	t, n := pathObject(path)
	rest := pathRest(path)
	switch {
	case strings.HasPrefix(path, "cfe/") || strings.Contains(path, "/cfe/"):
		return "Смотрю доработки конфигурации"
	case t == "":
		return "Изучаю конфигурацию"
	case t == "CommonModule":
		return commonStep()
	case t == "Role":
		return "Смотрю права доступа"
	case strings.Contains(rest, "/Forms/") && strings.HasSuffix(rest, ".bsl"):
		return join("Разбираю логику формы", e.named2(t, n))
	case strings.Contains(rest, "/Forms/"):
		return join("Смотрю форму", e.named2(t, n))
	case strings.Contains(rest, "/Templates/"):
		return join("Смотрю макет", e.named2(t, n))
	case strings.HasSuffix(rest, ".bsl"):
		return join("Разбираю логику", e.named2(t, n))
	}
	return join("Смотрю реквизиты", e.named2(t, n))
}

// pathObject – тип и имя объекта по пути выгрузки (…/cf/Documents/Имя[.xml|/…]); не объект – пусто.
func pathObject(path string) (string, string) {
	parts := strings.Split(strings.Trim(pathRest(path), "/"), "/")
	if len(parts) < 2 {
		return "", ""
	}
	t, ok := dirTypes[parts[0]]
	if !ok {
		return "", ""
	}
	return t, strings.TrimSuffix(parts[1], ".xml")
}

// pathRest – путь от корня конфигурации (после «cf/» или «cfe/<расширение>/»).
func pathRest(path string) string {
	for _, root := range []string{"cf/", "cfe/"} {
		if i := strings.Index(path, root); i == 0 || i > 0 && path[i-1] == '/' {
			rest := path[i+len(root):]
			if root == "cfe/" {
				_, rest, _ = strings.Cut(rest, "/")
			}
			return rest
		}
	}
	return path
}

func join(verb, obj string) string {
	if obj == "" {
		return verb
	}
	return verb + " " + obj
}
