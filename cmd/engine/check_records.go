// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Движения документа по регистру, который в движениях документа не отмечен.
// «Движения.Имя» модуля объекта документа: у коллекции движений есть только наборы регистров из RegisterRecords
// документа (с расширениями), «Движения.Регистр» другого регистра – «Поле объекта не обнаружено (Регистр)», когда строка
// выполнится; модуль компилируется. Регистр добавили в код проведения (или скопировали процедуру из другого документа),
// а в движениях документа не отметили – проведение падает.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	// qRecordsRef – «Движения.Имя» и «ЭтотОбъект.Движения.Имя» не методом (имя – группа 1)
	qRecordsRef = pyre.MustCompile(`(?<![\w.])(?:(?:ЭтотОбъект|ThisObject)\s*\.\s*)?(?:Движения|RegisterRecords)\s*\.\s*`+
		`(\w+)(?![\w])(?!\s*\()`, pyre.I)
	// qRecordsCheck – проверка по метаданным, есть ли движения по регистру («Метаданные().Движения.Содержит(...)»), или
	// код подсистемы, которой может не быть («ОбщегоНазначения.ПодсистемаСуществует(...)»: библиотека пишет движения по
	// регистрам необязательной подсистемы)
	qRecordsCheck = pyre.MustCompile(`(?:Движения|RegisterRecords)\s*\.\s*(?:Содержит|Contains|Найти|Find)\s*\(|`+
		`(?:ПодсистемаСуществует|SubsystemExists)\s*\(`, pyre.I)
	// qRecordsOwn – Движения – параметр или переменная процедуры: «Движения =» или в заголовке
	qRecordsOwn = pyre.MustCompile(`(?<![\w.])(?:Движения|RegisterRecords)(?:\s*=(?!=)|\s*[,)])`, pyre.I)
)

// moduleRecordsErrs – обращения модуля объекта документа s к набору движений «Движения.Имя» регистра, которого нет в
// движениях документа (RegisterRecords с расширениями; метаданные документа не прочитались – без проверки). Одно имя –
// одна строка (первая). Не судим: процедуру с проверкой по метаданным («Метаданные().Движения.Содержит(...)»), с
// проверкой подсистемы (ПодсистемаСуществует) и процедуры модуля, которые она зовёт, процедуру с оператором Выполнить,
// имя, которое процедура проверяет литералом (qGuards), Движения – параметр или переменная процедуры.
func moduleRecordsErrs(text string, c qConf, s qSelf) []qErr {
	if s.kind != "Document" || !s.bare || c.metas == nil || !strings.Contains(text, "вижения") &&
		!strings.Contains(text, "RegisterRecords") {
		return nil
	}
	md, _ := c.metas("Document", s.name)
	if md == nil {
		return nil
	}
	have := map[string]bool{}
	for _, r := range md.RegisterRecords {
		have[py.Lower(r[strings.LastIndexByte(r, '.')+1:])] = true
	}
	lits, code := moduleScan(text)
	type proc struct {
		a, b int
		all  string
	}
	var procs []proc
	skip := map[string]bool{} // процедуры, которые зовёт процедура с проверкой подсистемы или метаданных
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		pr := proc{a, b, strings.Join(code[a:b+1], "\n")}
		procs = append(procs, pr)
		if qRecordsCheck.Search(pr.all) != nil {
			for _, m := range qCallName.FindIter(strings.Join(code[a+1:b+1], "\n")) {
				skip[py.Lower(m.Group(1))] = true
			}
		}
		a = b
	}
	var out []qErr
	seen := map[string]bool{}
	for _, pr := range procs {
		if h := qCallName.Search(pr.all); h != nil && skip[py.Lower(h.Group(1))] || qExecOp.Search(pr.all) != nil ||
			qRecordsCheck.Search(pr.all) != nil || qRecordsOwn.Search(pr.all) != nil {
			continue
		}
		guard := qGuards(lits, pr.a, pr.b)
		for _, m := range qRecordsRef.FindIter(pr.all) {
			k := py.Lower(m.Group(1))
			if have[k] || guard[k] || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, qErr{pr.a + 1 + strings.Count(pr.all[:m.Start(0)], "\n"), "Поле объекта не обнаружено («Движения." +
				m.Group(1) + "»): у документа «" + s.name + "» нет движений по регистру «" + m.Group(1) +
				"» – регистр не отмечен в движениях документа"})
		}
	}
	return out
}
