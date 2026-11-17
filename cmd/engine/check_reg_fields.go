// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Поля записи регистра в коде: обращение к полю, которого у регистра нет.
package main

import (
	"slices"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Проба 1С 8.3.27 (11.11, внешнее соединение): у записи набора (Добавить, перебор, Н[0]) и менеджера записи регистра
// сведений и накопления без поля Имя «З.Имя» – исключение «Поле объекта не обнаружено (Имя)», и чтение, и
// присваивание; Период, Регистратор, Активность, НомерСтроки (у накопления и ВидДвижения) есть у записи любого
// регистра, и непериодического, и независимого; свойств объекта (ДополнительныеСвойства) у записи нет, у менеджера
// записи из них есть ЗаписьИсторииДанных (у записи набора – нет). Отбор набора:
// измерение, Период периодического, Регистратор – есть; ресурс, Период регистра накопления и чужое имя – то же
// исключение.

var (
	// qRegAssign – «Н = <Регистры>.<Имя>.<Метод>();»: переменная (группа 1), коллекция (2), регистр (3), метод (4)
	qRegAssign = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*(РегистрыСведений|InformationRegisters|РегистрыНакопления|`+
		`AccumulationRegisters)\s*\.\s*(\w+)\s*\.\s*(СоздатьНаборЗаписей|CreateRecordSet|СоздатьМенеджерЗаписи|`+
		`CreateRecordManager)\s*\(\s*\)\s*;`, pyre.I)
	qRegColl = map[string]string{"регистрысведений": "InformationRegister", "informationregisters": "InformationRegister",
		"регистрынакопления": "AccumulationRegister", "accumulationregisters": "AccumulationRegister"}
	qRegOf = map[string]string{"InformationRegister": "регистра сведений", "AccumulationRegister": "регистра накопления"}
	// qRecStd – поля записи любого регистра, кроме измерений, ресурсов и реквизитов; qFilterStd – то же у отбора
	qRecStd    = words("период period регистратор recorder активность active номерстроки linenumber виддвижения recordtype")
	qFilterStd = words("период period регистратор recorder")
	// qMgrStd – свойство менеджера записи сверх полей записи
	qMgrStd = words("записьисторииданных writedatahistory")
	// qMoves – «Движения.Имя»: набор записей регистра Имя среди движений документа (группа 1)
	qMoves = pyre.MustCompile(`(?<![\w.])(?:Движения|RegisterRecords)\s*\.\s*(\w+)(?![\w])`, pyre.I)
)

// qReg – регистр: чей (of – в тексте ошибки), его поля и ресурсы (нижний регистр), роль своего поля (Dimension,
// Resource, Attribute; у общего реквизита – нет), периодический ли (регистр сведений).
type qReg struct {
	of          string
	fields, res map[string]bool
	role        map[string]string
	periodic    bool
}

func (r qReg) has(k string) bool { return r.fields[k] || qRecStd[k] }
func (r qReg) miss(k string) string {
	return "у записи " + r.of + " нет поля «" + k + "»"
}
func (r qReg) filterHas(k string) bool { return r.fields[k] && !r.res[k] || qFilterStd[k] }

// regOf – регистр вида tag с именем name конфигурации c; ложь – регистра нет или его полей не знаем.
func regOf(c qConf, tag, name string) (qReg, bool) {
	n, ok := c.table(tag, name)
	if !ok {
		return qReg{}, false
	}
	md, common := c.metas(tag, n)
	if md == nil || md.Attrs == nil {
		return qReg{}, false
	}
	r := qReg{qRegOf[tag] + " «" + n + "»", map[string]bool{}, map[string]bool{}, map[string]string{},
		md.Periodicity != "Nonperiodical"}
	for k, a := range md.Attrs.All() {
		r.fields[py.Lower(k)] = true
		r.res[py.Lower(k)] = a.Role == "Resource"
		r.role[py.Lower(k)] = a.Role
	}
	if common != nil { // общие реквизиты (разделители) – поля записи и отбора, как в запросе (qRegFields)
		for k := range common.All() {
			r.fields[py.Lower(k)] = true
		}
	}
	return r, true
}

// regErrs – к out – обращения процедуры q к полю записи регистра, которого нет: набор записей и менеджер записи из
// метода менеджера («Н = РегистрыСведений.Имя.СоздатьНаборЗаписей();», переменную процедура присваивает один раз, не
// перебирает, переменной модуля с этим именем нет) и набор движений документа «Движения.Имя» (Движения процедура не
// присваивает, переменной модуля Движения нет; имя – ровно один регистр сведений или накопления, регистров
// бухгалтерии и расчёта с этим именем нет). Записи набора – перебор, Добавить, Получить, «Н[i]»; отбор – «Н.Отбор.Имя».
// whole – код модуля.
func (q qProc) regErrs(out []qErr, c qConf, whole string) []qErr {
	for _, m := range qRegAssign.FindIter(q.all) {
		v, tag, meth := m.Group(1), qRegColl[py.Lower(m.Group(2))], py.Lower(m.Group(4))
		if latin(m.Group(3)) || !q.own(v, whole) {
			continue
		}
		r, ok := regOf(c, tag, m.Group(3))
		if !ok {
			continue
		}
		if meth == "создатьменеджерзаписи" || meth == "createrecordmanager" {
			out = q.access(out, v, q.lineOf(m)+1, q.b, func(k string) bool { return r.has(k) || qMgrStd[k] }, r.miss)
		} else {
			out = q.setFields(out, pyre.Escape(v), v, q.lineOf(m)+1, r)
		}
	}
	if pyre.MustCompile(`(?<![\w.])(?:Движения|RegisterRecords)\s*=(?!=)`, pyre.I).Search(q.all) != nil ||
		pyre.MustCompile(`(?:Перем|Var)\s[^;\n]*(?<![\w.])(?:Движения|RegisterRecords)(?![\w])`, pyre.I).Search(whole) != nil {
		return out
	}
	var seen []string
	for _, m := range qMoves.FindIter(q.all) {
		n := m.Group(1)
		if latin(n) || slices.Contains(seen, py.Lower(n)) {
			continue
		}
		seen = append(seen, py.Lower(n))
		var regs []qReg
		other := false
		for _, tag := range []string{"InformationRegister", "AccumulationRegister", "AccountingRegister", "CalculationRegister"} {
			if _, ok := c.table(tag, n); !ok {
				continue
			}
			if r, ok := regOf(c, tag, n); ok && qRegOf[tag] != "" {
				regs = append(regs, r)
			} else {
				other = true
			}
		}
		if len(regs) != 1 || other {
			continue
		}
		e := `(?:Движения|RegisterRecords)\s*\.\s*` + pyre.Escape(n)
		out = q.setFields(out, e, "Движения."+n, q.a, regs[0])
		for _, s := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+e+`\s*;`, pyre.I).FindIter(q.all) {
			if q.own(s.Group(1), whole) {
				out = q.setFields(out, pyre.Escape(s.Group(1)), s.Group(1), q.lineOf(s)+1, regs[0])
			}
		}
	}
	return out
}

// setFields – к out – обращения записей набора e (регулярка; show – в тексте ошибки) регистра r строк from..q.b к
// полю, которого нет: переменная перебора (тело цикла), запись Добавить, Получить, «Н[i]» в переменную, присвоенную
// один раз (ниже в процедуре), «Н[i].Имя» и отбор «Н.Отбор.Имя».
func (q qProc) setFields(out []qErr, e, show string, from int, r qReg) []qErr {
	for _, m := range pyre.MustCompile(qEach+e+`\s+(?:Цикл|Do)(?![\w])`, pyre.I).FindIter(q.all) {
		v := pyre.Escape(m.Group(1))
		if i := q.lineOf(m); i >= from &&
			len(pyre.MustCompile(`(?:Каждого|Each)\s+`+v+`(?![\w])`, pyre.I).FindIter(q.all)) == 1 &&
			pyre.MustCompile(`(?<![\w.])`+v+`\s*=(?!=)`, pyre.I).Search(q.all) == nil {
			out = q.access(out, m.Group(1), i, qLoopEnd(q.code, i, q.b), r.has, r.miss)
		}
	}
	one := `(?<![\w.])(\w+)\s*=\s*` + e + `\s*(?:\[[^\]\n]*\]|\.\s*(?:Добавить|Add|Получить|Get)\s*\([^()\n]*\))\s*;`
	for _, m := range pyre.MustCompile(one, pyre.I).FindIter(q.all) {
		if i := q.lineOf(m); i >= from && q.once(m.Group(1)) {
			out = q.access(out, m.Group(1), i+1, q.b, r.has, r.miss)
		}
	}
	at := func(re string, has func(string) bool, path func(k string) string, miss func(k string) string) {
		for _, m := range pyre.MustCompile(`(?<![\w.])`+e+re, pyre.I).FindIter(q.all) {
			if k := m.Group(1); q.lineOf(m) >= from && !latin(k) && !has(py.Lower(k)) && !q.guard[py.Lower(k)] {
				out = append(out, qErr{q.lineOf(m) + 1, "Поле объекта не обнаружено («" + path(k) + "»): " + miss(k)})
			}
		}
	}
	at(`\s*\[[^\]\n]*\]\s*\.\s*(\w+)(?![\w])(?!\s*\()`, r.has, func(k string) string { return show + "[...]." + k }, r.miss)
	at(`\s*\.\s*(?:Отбор|Filter)\s*\.\s*(\w+)(?![\w])(?!\s*\()`, r.filterHas,
		func(k string) string { return show + ".Отбор." + k }, func(k string) string {
			if r.res[py.Lower(k)] {
				return "«" + k + "» – ресурс " + r.of + ", в отборе набора записей его нет"
			}
			return "в отборе набора записей " + r.of + " нет поля «" + k + "»"
		})
	return out
}
