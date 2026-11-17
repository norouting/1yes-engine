// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Реквизит своего объекта через ЭтотОбъект или Ссылка, которого у объекта нет.
// В модуле объекта голое имя реквизита проверяет компиляция («Переменная не определена»), а «ЭтотОбъект.Имя» и
// «Ссылка.Имя» – нет: имени, которого у объекта нет, – «Поле объекта не обнаружено (Имя)», когда строка выполнится
// (как у объекта из метода менеджера, moduleObjErrs). Реквизит переименовали или убрали, процедуру скопировали из
// модуля другого объекта – модуль компилируется, падает запись или проведение.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qModVars – переменные модуля («Перем А, Б Экспорт;»): имена – группа 1
var qModVars = pyre.MustCompile(`(?:^|;|\n)\s*(?:Перем|Var)\s+([^;\n]*)`, pyre.I)

// moduleOwnRefErrs – обращения «ЭтотОбъект.Имя» и «Ссылка.Имя» модуля объекта s (text) к имени, которого у объекта нет:
// ни реквизита, ни табличной части, ни общего реквизита, ни свойства платформы (c.names), ни переменной модуля (Перем,
// и не экспортной). Ссылку (кроме обработки и отчёта) судим по тем же именам (свойства объекта у неё – верхняя
// граница). Одно имя – одна строка (первая). Не судим: ЭтотОбъект и Ссылка – параметр или переменная процедуры (Ссылка
// – и модуля), метод («ЭтотОбъект.Записать()»), имя с латиницей, имя, которое процедура проверяет литералом (qGuards),
// процедуру с оператором Выполнить; объекта не знаем – без проверки.
func moduleOwnRefErrs(text string, c qConf, s qSelf) []qErr {
	if !s.bare || qObjOf[s.kind] == "" || c.names == nil || c.table == nil {
		return nil
	}
	name, ok := c.table(s.kind, s.name)
	if !ok {
		return nil
	}
	names, props, _ := c.names(s.kind, name)
	if names == nil {
		return nil
	}
	lits, code := moduleScan(text)
	whole := strings.Join(code, "\n")
	vars := map[string]bool{}
	for _, m := range qModVars.FindIter(whole) {
		for _, w := range strings.FieldsFunc(m.Group(1), isNotWord) {
			vars[py.Lower(w)] = true
		}
	}
	has := func(k string) bool { _, ok := names.Get(k); return ok || props[k] || vars[k] }
	of := qObjOf[s.kind] + " «" + name + "»"
	miss := func(k string) string { return "у " + of + " нет реквизита «" + k + "»" }
	// своё имя процедуры (ЭтотОбъект, Ссылка): присваивание в начале оператора, переменная перебора, параметр – в
	// заголовке («Процедура ПриСозданииНаСервере(ЭтотОбъект, Отказ)» модуля отчёта – форма, не объект)
	own := func(ru, en string) (*pyre.Regexp, *pyre.Regexp) {
		w := `(?:` + ru + `|` + en + `)`
		return pyre.MustCompile(`(?:^|;|\n)\s*`+w+`\s*=|(?:Каждого|Each)\s+`+w+`(?![\w])`, pyre.I),
			pyre.MustCompile(`(?<![\w.])`+w+`(?![\w])`, pyre.I)
	}
	thisOwn, thisParam := own("ЭтотОбъект", "ThisObject")
	refOwn, refParam := own("Ссылка", "Ref")
	ref := s.kind != "DataProcessor" && s.kind != "Report" && !vars["ссылка"] && !vars["ref"]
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
		if qExecOp.Search(q.all) == nil {
			if thisOwn.Search(q.all) == nil && thisParam.Search(code[a]) == nil {
				out = q.access(out, "ЭтотОбъект", a+1, b, has, miss)
				out = q.access(out, "ThisObject", a+1, b, has, miss)
			}
			if ref && refOwn.Search(q.all) == nil && refParam.Search(code[a]) == nil {
				out = q.access(out, "Ссылка", a+1, b, has, miss)
				out = q.access(out, "Ref", a+1, b, has, miss)
			}
		}
		a = b
	}
	// одно имя – одна строка (первая)
	seen := map[string]bool{}
	uniq := out[:0]
	for _, e := range out {
		k := py.Lower(e.text[:strings.Index(e.text, "»")])
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, e)
		}
	}
	return uniq
}
