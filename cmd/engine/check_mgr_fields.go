// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Имена, которые код берёт у менеджера объекта или регистра: поле выборки (Выбрать) и
// структуры ПолучитьПоследнее, ключ её отбора, имя реквизита в НайтиПоРеквизиту, – которых нет.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Проба 1С 8.3.27 (11.11, внешнее соединение): «В.Имя» выборки менеджера (Справочники.Х.Выбрать(), и пустой;
// РегистрыСведений.Х.Выбрать()) без поля Имя – «Поле объекта не обнаружено (Имя)», свойств объекта
// (ДополнительныеСвойства) у выборки нет. ПолучитьПоследнее и ПолучитьПервое регистра сведений возвращают структуру
// одних ресурсов: измерение, реквизит, Период и чужое имя – то же исключение (и «...ПолучитьПоследнее(...).Имя»).
// Ключ отбора ПолучитьПоследнее – не измерение (ресурс, чужое имя) – «Ошибка при вызове метода контекста
// (ПолучитьПоследнее): Неверное значение параметра (номер 2)». НайтиПоРеквизиту("Имя") без реквизита Имя (и по
// стандартному: Код) – «Ошибка при вызове метода контекста (НайтиПоРеквизиту): Неверно задан реквизит»; регистр букв
// имени не важен.

var (
	// qSelAssign – «В = <Коллекция>.<Имя>.Выбрать(»: переменная (группа 1), коллекция (2), объект (3)
	qSelAssign = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*(Справочники|Catalogs|Документы|Documents|`+
		`ПланыВидовХарактеристик|ChartsOfCharacteristicTypes|ПланыСчетов|ChartsOfAccounts|ПланыВидовРасчета|`+
		`ChartsOfCalculationTypes|ПланыОбмена|ExchangePlans|БизнесПроцессы|BusinessProcesses|Задачи|Tasks|`+
		`РегистрыСведений|InformationRegisters|РегистрыНакопления|AccumulationRegisters)\s*\.\s*(\w+)\s*\.\s*`+
		`(?:Выбрать|Select|ВыбратьИерархически|SelectHierarchically)\s*\(`, pyre.I)
	// qLastCall – «РегистрыСведений.<Имя>.ПолучитьПоследнее(»: регистр (группа 1), метод (2)
	qLastCall = `(?:РегистрыСведений|InformationRegisters)\s*\.\s*(\w+)\s*\.\s*(ПолучитьПоследнее|SliceLast|` +
		`ПолучитьПервое|SliceFirst)\s*\(`
	qLastAny    = pyre.MustCompile(`(?<![\w.])`+qLastCall, pyre.I)
	qLastAssign = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+qLastCall, pyre.I) // переменная – группа 1
	qLastField  = pyre.MustCompile(`^\s*\.\s*(\w+)(?![\w])(?!\s*\()`, pyre.I)
	// qNewStruct – «Новый Структура(» в конце текста перед литералом
	qNewStruct = pyre.MustCompile(`(?:Новый|New)\s+(?:Структура|Structure)\s*\(\s*$`, pyre.I)
	// qFindAttr – «<Коллекция>.<Имя>.НайтиПоРеквизиту(» в конце текста перед литералом: коллекция (1), объект (2)
	qFindAttr = pyre.MustCompile(`(?<![\w.])(Справочники|Catalogs|Документы|Documents|ПланыВидовХарактеристик|`+
		`ChartsOfCharacteristicTypes|ПланыСчетов|ChartsOfAccounts|ПланыВидовРасчета|ChartsOfCalculationTypes|`+
		`ПланыОбмена|ExchangePlans)\s*\.\s*(\w+)\s*\.\s*(?:НайтиПоРеквизиту|FindByAttribute)\s*\(\s*$`, pyre.I)
)

// mgrErrs – к out – имена процедуры q, которых у менеджера нет: «В.Имя» выборки «В = Справочники.Х.Выбрать(...);»
// (и ВыбратьИерархически, документы, планы, задачи, регистры сведений и накопления) – поля объекта (реквизиты,
// табличные части, общие реквизиты, свойства платформы) или записи регистра; «С.Имя» структуры
// «С = РегистрыСведений.Х.ПолучитьПоследнее(...);» (и ПолучитьПервое, и «...ПолучитьПоследнее(...).Имя») – ресурсы
// периодического регистра (и общие реквизиты: роли не знаем); ключ «Новый Структура("А, Б", ...)» вторым аргументом
// ПолучитьПоследнее – измерения; литерал НайтиПоРеквизиту("Имя", ...) – реквизиты (и стандартные: верхняя граница).
// Переменную процедура присваивает один раз и не перебирает, переменной модуля с этим именем нет, вызов – всё
// выражение. lits – литералы модуля, whole – его код.
func (q qProc) mgrErrs(out []qErr, c qConf, lits []qLit, whole string) []qErr {
	whole1 := func(m *pyre.Match) bool {
		e := qCallEnd(q.all, m.End(0))
		return e >= 0 && strings.HasPrefix(strings.TrimLeft(q.all[e:], " \t\n"), ";")
	}
	for _, m := range qSelAssign.FindIter(q.all) {
		v, coll := m.Group(1), py.Lower(m.Group(2))
		if latin(m.Group(3)) || !whole1(m) || !q.own(v, whole) {
			continue
		}
		at := q.lineOf(m) + 1
		if tag, ok := qRegColl[coll]; ok {
			if r, ok := regOf(c, tag, m.Group(3)); c.metas != nil && ok {
				out = q.access(out, v, at, q.b, r.has, func(k string) string {
					return "у выборки " + r.of + " нет поля «" + k + "»"
				})
			}
			continue
		}
		tag := qObjColl[coll]
		name, ok := c.table(tag, m.Group(3))
		if !ok || c.names == nil {
			continue
		}
		if names, props, _ := c.names(tag, name); names != nil {
			of := qObjOf[tag] + " «" + name + "»"
			out = q.access(out, v, at, q.b, func(k string) bool { _, ok := names.Get(k); return ok || props[k] },
				func(k string) string { return "у выборки " + of + " нет поля «" + k + "»" })
		}
	}
	if c.metas != nil {
		out = q.lastErrs(out, c, whole1, whole)
	}
	for _, x := range lits {
		if x.line-1 < q.a || x.line-1 > q.b {
			continue
		}
		// литерал – аргумент целиком
		if next := strings.TrimLeft(q.code[x.end][x.col:], " \t"); !strings.HasPrefix(next, ")") &&
			!strings.HasPrefix(next, ",") {
			continue
		}
		if m := qFindAttr.Search(x.pre); m != nil {
			out = q.findAttrErr(out, c, x, qObjColl[py.Lower(m.Group(1))], m.Group(2))
		} else if c.metas != nil {
			out = q.lastFilterErrs(out, c, x)
		}
	}
	return out
}

// lastReg – периодический регистр сведений name конфигурации c (ПолучитьПоследнее и ПолучитьПервое).
func lastReg(c qConf, name string) (qReg, bool) {
	r, ok := regOf(c, "InformationRegister", name)
	return r, ok && r.periodic
}

// lastHas – имя k есть в структуре ПолучитьПоследнее регистра r: ресурс или общий реквизит (роли нет).
func (r qReg) lastHas(k string) bool { return r.res[k] || r.fields[k] && r.role[k] == "" }

// lastMiss – текст ошибки: имени k нет в структуре метода meth (ПолучитьПоследнее) регистра r.
func (r qReg) lastMiss(meth string) func(string) string {
	return func(k string) string {
		head := meth + " " + r.of + " возвращает только ресурсы: "
		switch lk := py.Lower(k); {
		case r.role[lk] == "Dimension":
			return head + "«" + k + "» – измерение"
		case r.role[lk] == "Attribute":
			return head + "«" + k + "» – реквизит"
		case qRecStd[lk]:
			return head + "«" + k + "» – поле записи"
		}
		return head + "ресурса «" + k + "» нет"
	}
}

// lastErrs – к out – «С.Имя» структуры «С = РегистрыСведений.Х.ПолучитьПоследнее(...);» и
// «РегистрыСведений.Х.ПолучитьПоследнее(...).Имя» процедуры q, когда Имя – не ресурс (mgrErrs).
func (q qProc) lastErrs(out []qErr, c qConf, whole1 func(*pyre.Match) bool, whole string) []qErr {
	for _, m := range qLastAssign.FindIter(q.all) {
		v := m.Group(1)
		if latin(m.Group(2)) || !whole1(m) || !q.own(v, whole) {
			continue
		}
		if r, ok := lastReg(c, m.Group(2)); ok {
			out = q.access(out, v, q.lineOf(m)+1, q.b, r.lastHas, r.lastMiss(m.Group(3)))
		}
	}
	for _, m := range qLastAny.FindIter(q.all) {
		e := qCallEnd(q.all, m.End(0))
		if e < 0 || latin(m.Group(1)) {
			continue
		}
		f := qLastField.Search(q.all[e:])
		if f == nil || latin(f.Group(1)) {
			continue
		}
		if r, ok := lastReg(c, m.Group(1)); ok && !r.lastHas(py.Lower(f.Group(1))) && !q.guard[py.Lower(f.Group(1))] {
			line := q.a + strings.Count(q.all[:e], "\n") + 1
			out = append(out, qErr{line, "Поле объекта не обнаружено («" + m.Group(2) + "(...)." + f.Group(1) + "»): " +
				r.lastMiss(m.Group(2))(f.Group(1))})
		}
	}
	return out
}

// findAttrErr – к out – литерал x – имя реквизита НайтиПоРеквизиту объекта вида tag с именем name, которого у объекта
// нет (ни реквизита, ни табличной части, ни общего реквизита, ни свойства платформы).
func (q qProc) findAttrErr(out []qErr, c qConf, x qLit, tag, name string) []qErr {
	k := strings.TrimSpace(x.text)
	if c.names == nil || latin(name) || latin(k) || k == "" || q.guard[py.Lower(k)] || strings.IndexFunc(k, func(r rune) bool { return !py.IsWord(r) }) >= 0 {
		return out
	}
	n, ok := c.table(tag, name)
	if !ok {
		return out
	}
	names, props, _ := c.names(tag, n)
	if names == nil {
		return out
	}
	if _, ok := names.Get(py.Lower(k)); ok || props[py.Lower(k)] {
		return out
	}
	return append(out, qErr{x.line, "Ошибка при вызове метода контекста (НайтиПоРеквизиту): у " + qObjOf[tag] + " «" + n +
		"» нет реквизита «" + k + "»"})
}

// lastFilterErrs – к out – литерал x – ключи «Новый Структура("А, Б", ...)» вторым аргументом ПолучитьПоследнее
// (ПолучитьПервое) периодического регистра сведений: ключ – не измерение (и не общий реквизит).
func (q qProc) lastFilterErrs(out []qErr, c qConf, x qLit) []qErr {
	ns := qNewStruct.Search(x.pre)
	if ns == nil {
		return out
	}
	head := x.pre[:ns.Start(0)]
	ms := qLastAny.FindIter(head)
	if len(ms) == 0 {
		return out
	}
	m := ms[len(ms)-1]
	if pos, ok := qArgPos(head[m.End(0):]); !ok || pos != 1 || latin(m.Group(1)) {
		return out
	}
	r, ok := lastReg(c, m.Group(1))
	keys, ok2 := qColNames(x.text, false)
	if !ok || !ok2 {
		return out
	}
	for _, k := range keys {
		if lk := py.Lower(k); !latin(k) && r.role[lk] != "Dimension" && !(r.fields[lk] && r.role[lk] == "") && !q.guard[lk] {
			out = append(out, qErr{x.line, "Ошибка при вызове метода контекста (" + m.Group(2) + "): в отборе «" + k +
				"» – не измерение " + r.of})
		}
	}
	return out
}
