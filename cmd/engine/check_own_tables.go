// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Таблица значений, которую процедура строит сама: колонка, которой у неё нет.
package main

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// «ТЗ = Новый ТаблицаЗначений;» и колонки «ТЗ.Колонки.Добавить("Имя", ...)» с именем литералом: других колонок у
// таблицы нет ни в одном месте процедуры (литералы Добавить – верхняя граница, даже если колонку добавляют в ветке).
// «Стр.Нет» строки таблицы – «Поле объекта не обнаружено (Нет)», имя колонки строкой в методе таблицы (Сортировать,
// Итог, ВыгрузитьКолонку, Найти ...) – «Ошибка при вызове метода контекста», когда строка выполнится; модуль
// компилируется. Строки и методы – как у таблицы результата запроса (qProc.table). Судим таблицу, которую процедура
// присваивает один раз и саму не отдаёт (tableKept: только её методы, индекс, перебор, Возврат, параметр запроса), и
// каждое «ТЗ.Колонки» – Добавить с именем литералом или чтение (Найти, Количество, Индекс, Получить, перебор; имя,
// которое код ищет Колонки.Найти, не судим);
// Вставить, Добавить с именем выражением, Колонки аргументом или в переменную – колонки неизвестны. Процедуру с
// оператором Выполнить не судим.

var (
	// qOwnNew – «ТЗ = Новый ТаблицаЗначений;» (переменная – группа 1)
	qOwnNew = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*(?:Новый|New)\s+(?:ТаблицаЗначений|ValueTable)\s*(?:\(\s*\))?\s*;`, pyre.I)
)

// moduleOwnTableErrs – обращения модуля text к колонке, которой нет у таблицы значений, построенной процедурой (см.
// выше): строка обращения.
func moduleOwnTableErrs(text string) []qErr {
	lits, code := moduleScan(text)
	var out []qErr
	rets := map[int][]qRet{} // начало функции → своя таблица, которую она возвращает
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		all := strings.Join(code[a:b+1], "\n")
		if qExecOp.Search(all) == nil {
			for _, t := range qOwnNew.FindIter(all) {
				out = ownTable(out, lits, code, a, b, all, t, rets)
			}
		}
		a = b
	}
	return moduleCallerErrs(out, lits, code, rets)
}

// ownTable – к out – ошибки таблицы, которую создаёт присваивание t процедуры (строки a..b, текст all); функцию, которая
// таблицу возвращает, – в rets (её колонки судим и у тех, кто таблицу берёт, – moduleCallerErrs).
func ownTable(out []qErr, lits []qLit, code []string, a, b int, all string, t *pyre.Match, rets map[int][]qRet) []qErr {
	name := t.Group(1)
	v := pyre.Escape(name)
	q := qProc{code: code, a: a, b: b, all: all, guard: qGuards(lits, a, b)}
	if !q.once(name) || !q.tableKept(name) {
		return out
	}
	cols := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(?:Колонки|Columns)(?![\w])`, pyre.I).FindIter(all)
	read := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(?:Колонки|Columns)\s*\.\s*(?:Найти|Find|Количество|Count|Индекс|IndexOf|`+
		`Получить|Get)\s*\(|`+qEach+v+`\s*\.\s*(?:Колонки|Columns)\s+(?:Цикл|Do)(?![\w])`, pyre.I)
	add := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(?:Колонки|Columns)\s*\.\s*(?:Добавить|Add)\s*\(\s*$`, pyre.I)
	find := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(?:Колонки|Columns)\s*\.\s*(?:Найти|Find)\s*\(\s*$`, pyre.I)
	known := len(read.FindIter(all))
	q.cols = map[string]bool{}
	for _, x := range lits {
		if x.line-1 < a || x.line-1 > b {
			continue
		}
		if find.Search(x.pre) != nil { // колонку, которую код ищет, не судим
			q.cols[py.Lower(py.Strip(x.text))] = true
			continue
		}
		if add.Search(x.pre) == nil {
			continue
		}
		// имя – литерал первым аргументом целиком, одно слово
		next := strings.TrimLeft(code[x.end][x.col:], " \t")
		k := py.Strip(x.text)
		if !strings.HasPrefix(next, ")") && !strings.HasPrefix(next, ",") || k == "" || py.IsDigit([]rune(k)[0]) ||
			strings.IndexFunc(k, isNotWord) >= 0 {
			return out
		}
		q.cols[py.Lower(k)] = true
		known++
	}
	if known != len(cols) || len(q.cols) == 0 {
		return out
	}
	at := q.lineOf(t) + 1
	q.tab, q.made = "у таблицы значений «"+name+"»", "колонки ей процедура добавляет Колонки.Добавить, создана на строке "+
		strconv.Itoa(at)
	qRetOf(rets, q, name, at, "колонки ей «%s()» добавляет Колонки.Добавить, создана на строке "+strconv.Itoa(at))
	return q.table(out, lits, t, 0)
}

// qRetOf – если процедура q – функция, к rets – возврат таблицы name, созданной на строке line (разные таблицы одной
// функции – разные строки); made – откуда колонки для тех, кто таблицу берёт («%s» – имя функции).
func qRetOf(rets map[int][]qRet, q qProc, name string, line int, made string) {
	h := qFuncHead.Search(q.code[q.a])
	if h == nil {
		return
	}
	q.line, q.made = line, strings.Replace(made, "%s", h.Group(1), 1)
	rets[q.a] = append(rets[q.a], qRet{pyre.MustCompile(`^(?:Возврат|Return)\s+`+pyre.Escape(name)+`\s*;$`, pyre.I), q})
}
