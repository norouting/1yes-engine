// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Путь по метаданным к реквизиту, табличной части, измерению, ресурсу, форме или макету
// объекта, которых нет: «Метаданные.Справочники.Имя.Реквизиты.Имя», «Метаданные().ТабличныеЧасти.Имя.Реквизиты.Имя» в
// модуле объекта. 1С такой код компилирует, а имя ищет при выполнении (проба 8.3.27, 12.11): «Поле объекта не
// обнаружено (Имя)»; стандартного реквизита («Наименование», «Код») в коллекции Реквизиты тоже нет – он в
// СтандартныеРеквизиты. Реквизит переименовали или убрали, а описание типа или синоним по метаданным читают по-старому –
// строка падает.
package main

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qMetaSubs – коллекция метаданных объекта: что в ней и как назвать в ошибке
var qMetaSubs = map[string][2]string{
	"реквизиты": {"Attribute", "реквизита"}, "attributes": {"Attribute", "реквизита"},
	"измерения": {"Dimension", "измерения"}, "dimensions": {"Dimension", "измерения"},
	"ресурсы": {"Resource", "ресурса"}, "resources": {"Resource", "ресурса"},
	"табличныечасти": {"TS", "табличной части"}, "tabularsections": {"TS", "табличной части"},
	"формы": {"Form", "формы"}, "forms": {"Form", "формы"},
	"макеты": {"Template", "макета"}, "templates": {"Template", "макета"},
}

const qMetaSubAlt = `Реквизиты|Attributes|Измерения|Dimensions|Ресурсы|Resources|ТабличныеЧасти|TabularSections|Формы|` +
	`Forms|Макеты|Templates`

var (
	// qMetaPath – «Метаданные.Коллекция.Объект.Коллекция.Имя» (коллекция объекта – группа 1, объект – 2, его коллекция
	// – 3, имя – 4) и «Метаданные().Коллекция.Имя» своего объекта (группа 5 – коллекция, 6 – имя); за табличной частью –
	// «.Реквизиты.Имя» (группа 7). Имя – не вызов метода коллекции (Найти, Содержит ...).
	qMetaPath = pyre.MustCompile(`(?<![\w.])(?:(?:Метаданные|Metadata)\s*\.\s*(\w+)\s*\.\s*(\w+)\s*\.\s*(`+qMetaSubAlt+
		`)\s*\.\s*(\w+)|(?:(?:ЭтотОбъект|ThisObject)\s*\.\s*)?(?:Метаданные|Metadata)\s*\(\s*\)\s*\.\s*(`+qMetaSubAlt+
		`)\s*\.\s*(\w+))(?![\w])(?!\s*\()(?:\s*\.\s*(?:Реквизиты|Attributes)\s*\.\s*(\w+)(?![\w])(?!\s*\())?`, pyre.I)
	// qMetaOwnVar – «Метаданные» – своя переменная модуля (присваивание, параметр, Перем)
	qMetaOwnVar = pyre.MustCompile(`(?<![\w.])(?:Метаданные|Metadata)\s*=(?!=)|(?:Перем|Var|Процедура|Функция|`+
		`Procedure|Function)\s[^;\n]*(?<![\w.])(?:Метаданные|Metadata)(?![\w])(?!\s*\()`, pyre.I)
	// qMetaRegOf – регистр в ошибке (объекты – qObjOf)
	qMetaRegOf = map[string]string{"InformationRegister": "регистра сведений", "AccumulationRegister": "регистра накопления",
		"AccountingRegister": "регистра бухгалтерии", "CalculationRegister": "регистра расчёта"}
	// qMetaKinds – коллекция Метаданные видов с менеджером → вид
	qMetaKinds = func() map[string]string {
		out := map[string]string{}
		for t, ru := range qColls {
			out[py.Lower(ru)] = t
		}
		for t, d := range map[string]string{"Catalog": "Catalogs", "Document": "Documents", "Enum": "Enums",
			"InformationRegister": "InformationRegisters", "AccumulationRegister": "AccumulationRegisters",
			"AccountingRegister": "AccountingRegisters", "CalculationRegister": "CalculationRegisters",
			"ChartOfCharacteristicTypes": "ChartsOfCharacteristicTypes", "ChartOfAccounts": "ChartsOfAccounts",
			"ChartOfCalculationTypes": "ChartsOfCalculationTypes", "ExchangePlan": "ExchangePlans",
			"BusinessProcess": "BusinessProcesses", "Task": "Tasks", "DataProcessor": "DataProcessors",
			"Report": "Reports", "DocumentJournal": "DocumentJournals"} {
			out[py.Lower(d)] = t
		}
		return out
	}()
)

// metaHas – есть ли у объекта md в коллекции sub (qMetaSubs) имя name; ok=false – не знаем (не судим).
func metaHas(md *meta.Meta, sub, name string) (has, ok bool) {
	low := py.Lower(name)
	eq := func(s string) bool { return py.Lower(s) == low }
	switch sub {
	case "Attribute", "Dimension", "Resource":
		if md.Attrs == nil {
			return false, false
		}
		for _, k := range md.Attrs.Keys() {
			if a, _ := md.Attrs.Get(k); eq(k) && a != nil && a.Role == sub {
				return true, true
			}
		}
		return false, true
	case "TS":
		if md.TS == nil {
			return false, false
		}
		return slices.ContainsFunc(md.TS.Keys(), eq), true
	case "Form":
		return slices.ContainsFunc(md.Forms, eq), true
	case "Template":
		if md.Templates == nil {
			return false, false
		}
		return slices.ContainsFunc(md.Templates, eq), true
	}
	return false, false
}

// moduleMetaPathErrs – пути модуля text по метаданным объекта (qMetaPath) к имени, которого у объекта нет: объект –
// «Метаданные.Коллекция.Имя» конфигурации c или свой объект s модуля объекта («Метаданные()»). Не судим: объект, которого
// нет или чьи метаданные не прочитались (объекта нет – «Объект не найден» refErrs), общий реквизит, имя, которое модуль
// держит строкой (проверяет сам: «...Реквизиты.Найти("Имя")»), тело Попытка, модуль с Перейти (запутанный код) и со
// своей переменной «Метаданные». Одно имя объекта – одна строка (первая).
func moduleMetaPathErrs(text string, c qConf, s qSelf) []qErr {
	if c.metas == nil || !strings.Contains(text, "етаданные") && !strings.Contains(text, "etadata") {
		return nil
	}
	lits, code := moduleScan(text)
	if whole := strings.Join(code, "\n"); qGoto.Search(whole) != nil || qMetaOwnVar.Search(whole) != nil {
		return nil
	}
	off := qTryLines(code)
	named := map[string]bool{}
	for _, l := range lits {
		named[py.Lower(py.Strip(l.text))] = true
	}
	var out []qErr
	seen := map[string]bool{}
	for i, ln := range code {
		if off[i] {
			continue
		}
		for _, m := range qMetaPath.FindIter(ln) {
			kind, obj, sub, name := "", "", m.Group(3), m.Group(4)
			if sub != "" {
				kind, obj = qMetaKinds[py.Lower(m.Group(1))], m.Group(2)
			} else if s.bare && s.kind != "" {
				kind, obj, sub, name = s.kind, s.name, m.Group(5), m.Group(6)
			}
			of := qObjOf[kind]
			if of == "" {
				of = qMetaRegOf[kind]
			}
			if of == "" {
				continue
			}
			at := py.Strip(m.Group(0)) // как написано в коде
			of += " «" + obj + "»"
			md, common := c.metas(kind, obj)
			if md == nil {
				continue
			}
			sw := qMetaSubs[py.Lower(sub)]
			ts, col := name, m.Group(7)
			check := func(sub, name, what string) bool { // ложь – дальше не судим
				if named[py.Lower(name)] || common != nil && common.Has(py.Lower(name)) && sub == "Attribute" {
					return false
				}
				has, ok := metaHas(md, sub, name)
				if !ok || has {
					return ok
				}
				if k := kind + "." + py.Lower(obj) + "." + sub + "." + py.Lower(name); !seen[k] {
					seen[k] = true
					out = append(out, qErr{i + 1, "Поле объекта не обнаружено («" + at + "»): у " + of + " нет " + what +
						" «" + name + "»"})
				}
				return false
			}
			if !check(sw[0], name, sw[1]) || sw[0] != "TS" || col == "" || named[py.Lower(col)] {
				continue
			}
			if t, _ := md.TS.Get(findKey(md.TS.Keys(), ts)); t != nil && t.Cols != nil &&
				!slices.ContainsFunc(t.Cols.Keys(), func(k string) bool { return py.Lower(k) == py.Lower(col) }) {
				if k := kind + "." + py.Lower(obj) + ".TS." + py.Lower(ts) + "." + py.Lower(col); !seen[k] {
					seen[k] = true
					out = append(out, qErr{i + 1, "Поле объекта не обнаружено («" + at + "»): у табличной части «" + ts +
						"» " + of + " нет реквизита «" + col + "»"})
				}
			}
		}
	}
	return out
}

// findKey – ключ из keys, равный name без учёта регистра; нет – name.
func findKey(keys []string, name string) string {
	for _, k := range keys {
		if py.Lower(k) == py.Lower(name) {
			return k
		}
	}
	return name
}
