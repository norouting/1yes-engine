// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Реквизиты объекта в коде: обращение к реквизиту, которого у объекта или ссылки нет.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Проба 1С 8.3.27 (11.11, внешнее соединение): «О.Имя» объекта (Справочники.Х.СоздатьЭлемент(),
// Документы.Х.СоздатьДокумент()) и ссылки (ПустаяСсылка(), НайтиПоКоду(...)) без реквизита Имя – исключение «Поле
// объекта не обнаружено (Имя)», и чтение, и присваивание; модуль компилируется, регистр не важен. У ссылки нет и
// свойств объекта (ДополнительныеСвойства, ОбменДанными) – их не судим: имена объекта – верхняя граница.

var (
	// qObjAssign – «О = <Коллекция>.<Имя>.<Метод>(»: переменная (группа 1), коллекция (2), объект (3), метод (4)
	qObjAssign = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*(Справочники|Catalogs|Документы|Documents|`+
		`ПланыВидовХарактеристик|ChartsOfCharacteristicTypes|ПланыСчетов|ChartsOfAccounts|ПланыВидовРасчета|`+
		`ChartsOfCalculationTypes|ПланыОбмена|ExchangePlans|БизнесПроцессы|BusinessProcesses|Задачи|Tasks|Обработки|`+
		`DataProcessors|Отчеты|Reports)\s*\.\s*(\w+)\s*\.\s*(\w+)\s*\(`, pyre.I)
	// qObjColl – вид объекта коллекции менеджеров
	qObjColl = map[string]string{"справочники": "Catalog", "catalogs": "Catalog", "документы": "Document",
		"documents": "Document", "планывидовхарактеристик": "ChartOfCharacteristicTypes",
		"chartsofcharacteristictypes": "ChartOfCharacteristicTypes", "планысчетов": "ChartOfAccounts",
		"chartsofaccounts": "ChartOfAccounts", "планывидоврасчета": "ChartOfCalculationTypes",
		"chartsofcalculationtypes": "ChartOfCalculationTypes", "планыобмена": "ExchangePlan", "exchangeplans": "ExchangePlan",
		"бизнеспроцессы": "BusinessProcess", "businessprocesses": "BusinessProcess", "задачи": "Task", "tasks": "Task",
		"обработки": "DataProcessor", "dataprocessors": "DataProcessor", "отчеты": "Report", "reports": "Report"}
	// qObjMake, qObjFind – методы менеджера: новый объект и ссылка
	qObjMake = words("создатьэлемент createitem создатьгруппу createfolder создатьдокумент createdocument создатьсчет " +
		"createaccount создатьвидрасчета createcalculationtype создатьузел createnode создатьбизнеспроцесс " +
		"createbusinessprocess создатьзадачу createtask")
	qObjFind = words("найтипокоду findbycode найтипонаименованию findbydescription найтипономеру findbynumber " +
		"найтипореквизиту findbyattribute пустаяссылка emptyref получитьссылку getref этотузел thisnode")
	// qObjOf – чей реквизит в тексте ошибки
	qObjOf = map[string]string{"Catalog": "справочника", "Document": "документа",
		"ChartOfCharacteristicTypes": "плана видов характеристик", "ChartOfAccounts": "плана счетов",
		"ChartOfCalculationTypes": "плана видов расчёта", "ExchangePlan": "плана обмена", "BusinessProcess": "бизнес-процесса",
		"Task": "задачи", "DataProcessor": "обработки", "Report": "отчёта"}
	// qObjDirs – каталоги выгрузки видов qObjOf (у объекта – модуль объекта)
	qObjDirs = words("Catalogs Documents ChartsOfCharacteristicTypes ChartsOfAccounts ChartsOfCalculationTypes " +
		"ExchangePlans BusinessProcesses Tasks DataProcessors Reports")
	// qRowStd – свойства строки табличной части, кроме колонок
	qRowStd = words("номерстроки linenumber ссылка ref")
)

// moduleObjErrs – обращения «О.Имя» модуля text к реквизиту, которого у объекта нет: О – новый объект или ссылка из
// метода менеджера («Документы.Х.СоздатьДокумент()», «Справочники.Х.НайтиПоКоду(...)», «Обработки.Х.Создать()»,
// объект ссылки – «Р.ПолучитьОбъект()»), вызов – всё выражение присваивания; переменную процедура присваивает один
// раз и не перебирает, переменной модуля (Перем) с этим именем нет, оператора Выполнить в процедуре нет. Имена объекта –
// реквизиты, табличные части, общие реквизиты, свойства платформы (c.names) и экспортные переменные модуля объекта
// (c.exports; не знаем – не судим), строки табличной
// части (перебор, Добавить, Найти, «О.ТЧ[i]») – её колонки. Имя с латиницей и метод («О.Записать()») не судим.
// Записи наборов и менеджеров записей регистров – regErrs (c.metas).
func moduleObjErrs(text string, c qConf) []qErr {
	if c.table == nil {
		return nil
	}
	lits, code := moduleScan(text)
	whole := strings.Join(code, "\n")
	var out []qErr
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		q := qProc{code: code, a: a, b: b, all: strings.Join(code[a:b+1], "\n"), guard: qGuards(lits, a, b)}
		if qExecOp.Search(q.all) == nil && c.names != nil && c.exports != nil {
			out = q.objErrs(out, c, whole)
		}
		if qExecOp.Search(q.all) == nil && c.metas != nil {
			out = q.regErrs(out, c, whole)
		}
		if qExecOp.Search(q.all) == nil {
			out = q.mgrErrs(out, c, lits, whole)
		}
		a = b
	}
	return out
}

// objErrs – к out – ошибки объектов процедуры q (moduleObjErrs); whole – код модуля.
func (q qProc) objErrs(out []qErr, c qConf, whole string) []qErr {
	own := func(v string) bool { return q.own(v, whole) }
	whole1 := func(m *pyre.Match) bool { // вызов – всё выражение
		e := qCallEnd(q.all, m.End(0))
		return e >= 0 && strings.HasPrefix(strings.TrimLeft(q.all[e:], " \t\n"), ";")
	}
	for _, m := range qObjAssign.FindIter(q.all) {
		tag, meth := qObjColl[py.Lower(m.Group(2))], py.Lower(m.Group(4))
		proc := tag == "DataProcessor" || tag == "Report"
		ref := !proc && qObjFind[meth]
		if proc && meth != "создать" && meth != "create" || !proc && !ref && !qObjMake[meth] || latin(m.Group(3)) ||
			!whole1(m) || !own(m.Group(1)) {
			continue
		}
		name, ok := c.table(tag, m.Group(3))
		if !ok {
			continue
		}
		names, props, tabs := c.names(tag, name)
		exports, ok := c.exports(tag, name)
		if names == nil || !ok {
			continue
		}
		o := qObj{tag, name, names, props, exports, tabs}
		out = q.objFields(out, m.Group(1), q.lineOf(m), o)
		if ref {
			get := pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+pyre.Escape(m.Group(1))+`\s*\.\s*(?:ПолучитьОбъект|GetObject)\s*\(`,
				pyre.I)
			for _, g := range get.FindIter(q.all) {
				if whole1(g) && own(g.Group(1)) {
					out = q.objFields(out, g.Group(1), q.lineOf(g), o)
				}
			}
		}
	}
	return out
}

// qGuardCall – вызов, которым код проверяет, что имя есть («Метаданные...Реквизиты.Найти("Имя")»,
// ЕстьРеквизитОбъекта("Имя", ...), Свойство("Имя")), в конце текста перед литералом имени
var qGuardCall = pyre.MustCompile(`(?<![\w])(?:Найти|Find|ЕстьРеквизит\w*|ЕстьСвойство\w*|Свойство|Property|`+
	`ObjectAttributeExists|IsObjectAttribute)\s*\(\s*$`, pyre.I)

// qGuards – имена (нижний регистр), которые процедура в строках a..b кода проверяет на существование (qGuardCall): код
// библиотеки зовёт имя только там, где оно есть (БСП: «Если Метаданные...Реквизиты.Найти("КодФНС") <> Неопределено
// Тогда ... НайтиПоРеквизиту("КодФНС", ...)»).
func qGuards(lits []qLit, a, b int) map[string]bool {
	out := map[string]bool{}
	for _, x := range lits {
		if x.line-1 >= a && x.line-1 <= b && qGuardCall.Search(x.pre) != nil {
			out[py.Lower(strings.TrimSpace(x.text))] = true
		}
	}
	return out
}

// own – переменную v процедура присваивает один раз и не перебирает, переменной модуля (Перем) с этим именем в коде
// модуля whole нет.
func (q qProc) own(v, whole string) bool {
	return q.once(v) && pyre.MustCompile(`(?:Перем|Var)\s[^;\n]*(?<![\w.])`+pyre.Escape(v)+`(?![\w])`, pyre.I).
		Search(whole) == nil
}

// qObj – объект вида tag с именем name: его имена (names, props, экспортные переменные модуля объекта exports) и
// колонки табличных частей tabs (нижний регистр).
type qObj struct {
	tag, name      string
	names          *py.Dict[string, bool]
	props, exports map[string]bool
	tabs           map[string]map[string]bool
}

// objFields – к out – обращения «v.Имя» строк ниже at к имени, которого у объекта o нет, и строк его табличных частей
// к колонке, которой нет.
func (q qProc) objFields(out []qErr, v string, at int, o qObj) []qErr {
	of := qObjOf[o.tag] + " «" + o.name + "»"
	out = q.access(out, v, at+1, q.b, func(k string) bool { _, ok := o.names.Get(k); return ok || o.props[k] || o.exports[k] },
		func(k string) string { return "у " + of + " нет реквизита «" + k + "»" })
	ev := pyre.Escape(v)
	row := func(r string, ts string, from, to int) {
		cols, ok := o.tabs[py.Lower(ts)]
		if !ok {
			return
		}
		out = q.access(out, r, from, to, func(k string) bool { return cols[k] || qRowStd[k] },
			func(k string) string {
				return "у табличной части «" + ts + "» " + of + " нет колонки «" + k + "»"
			})
	}
	// переменная перебора: Каждого один раз, не присваивается – тело цикла
	for _, m := range pyre.MustCompile(qEach+ev+`\s*\.\s*(\w+)(?:\s+(?:Цикл|Do)(?![\w])|\s*\.\s*(?:НайтиСтроки|FindRows)\s*\()`,
		pyre.I).FindIter(q.all) {
		r := pyre.Escape(m.Group(1))
		if len(pyre.MustCompile(`(?:Каждого|Each)\s+`+r+`(?![\w])`, pyre.I).FindIter(q.all)) == 1 &&
			pyre.MustCompile(`(?<![\w.])`+r+`\s*=(?!=)`, pyre.I).Search(q.all) == nil {
			i := q.lineOf(m)
			row(m.Group(1), m.Group(2), i, qLoopEnd(q.code, i, q.b))
		}
	}
	one := `(?<![\w.])(\w+)\s*=\s*` + ev + `\s*\.\s*(\w+)\s*(?:\[[^\]\n]*\]|\.\s*(?:Добавить|Add|Вставить|Insert|Найти|Find|` +
		`Получить|Get)\s*\([^()\n]*\))\s*;`
	for _, m := range pyre.MustCompile(one, pyre.I).FindIter(q.all) {
		if q.once(m.Group(1)) {
			row(m.Group(1), m.Group(2), q.lineOf(m)+1, q.b)
		}
	}
	for _, m := range pyre.MustCompile(`(?<![\w.])`+ev+`\s*\.\s*(\w+)\s*\[[^\]\n]*\]\s*\.(\w+)(?![\w])(?!\s*\()`, pyre.I).
		FindIter(q.all) {
		ts, k := m.Group(1), m.Group(2)
		if cols, ok := o.tabs[py.Lower(ts)]; ok && q.lineOf(m) > at && !latin(k) && !cols[py.Lower(k)] && !qRowStd[py.Lower(k)] &&
			!q.guard[py.Lower(k)] {
			out = append(out, qErr{q.lineOf(m) + 1, "Поле объекта не обнаружено («" + v + "." + ts + "[...]." + k +
				"»): у табличной части «" + ts + "» " + of + " нет колонки «" + k + "»"})
		}
	}
	return out
}

// access – к out – обращения «v.Имя» строк from..to (не метод, не латиница), имени которых has не знает: miss – текст.
func (q qProc) access(out []qErr, v string, from, to int, has func(string) bool, miss func(string) string) []qErr {
	re := pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\.(\w+)(?![\w])(?!\s*\()`, pyre.I)
	for i := from; i <= to; i++ {
		seen := map[string]bool{} // одно имя на строке – одна ошибка
		for _, x := range re.FindIter(q.code[i]) {
			if k := x.Group(1); !latin(k) && !has(py.Lower(k)) && !seen[py.Lower(k)] && !q.guard[py.Lower(k)] {
				seen[py.Lower(k)] = true
				out = append(out, qErr{i + 1, "Поле объекта не обнаружено («" + v + "." + k + "»): " + miss(k)})
			}
		}
	}
	return out
}
