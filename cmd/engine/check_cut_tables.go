// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Колонка таблицы значений, которую уже убрали Свернуть, Скопировать или Выгрузить со
// списком колонок.
package main

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Проба 1С 8.3.27 (12.11, внешнее соединение): после «ТЗ.Свернуть("А", "Б")» у таблицы остаются только колонки
// группировки и суммирования (без второго параметра или с "" – только группировки; регистр имён не важен), «ТЗ[0].В»
// и «С.В» строки – «Поле объекта не обнаружено (В)», имя колонки строкой в методе (Итог, Сортировать,
// ВыгрузитьКолонку ...) – «Ошибка при вызове метода контекста»; у «К = ТЗ.Скопировать(Отбор, "А")» и
// «К = ТЗ.СкопироватьКолонки("А")» – только колонки списка, у «К = Объект.Товары.Выгрузить(, "А")» табличной части
// (набора записей, коллекции формы) – тоже, без НомерСтроки. Модуль компилируется: колонку забыли перечислить при
// сворачивании или читают её по старой памяти, а падает строка у пользователя. Колонки до сворачивания знать не нужно:
// граница – сам список.

var (
	// qCutGroup – оператор «ТЗ.Свернуть("...")» или «ТЗ.Свернуть("...", "...")» в начале строки кода (литералы – «""»;
	// переменная – группа 1)
	qCutGroup = pyre.MustCompile(`^\s*(\w+)\s*\.\s*(?:Свернуть|GroupBy)\s*\(\s*""\s*(?:,\s*""\s*)?\)\s*;`, pyre.I)
	// qCutCopy – «К = Т.Скопировать(» («Т.ТЧ.Выгрузить(» ...) в начале кода перед литералом (переменная – группа 1,
	// источник – 2, метод – 3)
	qCutCopy = pyre.MustCompile(`^\s*(\w+)\s*=\s*(\w+(?:\s*\.\s*\w+)*)\s*\.\s*(Скопировать|Copy|СкопироватьКолонки|`+
		`CopyColumns|Выгрузить|Unload)\s*\(`, pyre.I)
	// qCutOwners – начало пути к табличной части своего объекта или формы
	qCutOwners = words("объект object этотобъект thisobject этаформа thisform")
	// qBlockWord – слово, которое открывает блок операторов (1), закрывает (2), начинает другую его ветку (3), выходит
	// из него (4)
	qBlockWord = pyre.MustCompile(`(?<![\w.])(?:(Если|If|Цикл|Do|Попытка|Try)|(КонецЕсли|EndIf|КонецЦикла|EndDo|`+
		`КонецПопытки|EndTry)|(Иначе|Else|ИначеЕсли|ElsIf|Исключение|Except)|(Возврат|Return|Прервать|Break|`+
		`Продолжить|Continue|ВызватьИсключение|Raise))(?![\w])`, pyre.I)
	// qCutTail – за литералом конец вызова и оператора
	qCutTail = pyre.MustCompile(`^\s*\)\s*;`, 0)
	// qGoto – переход на метку: порядок исполнения по строкам не судим
	qGoto = pyre.MustCompile(`(?<![\w.])(?:Перейти|Goto)(?![\w])`, pyre.I)
)

// moduleCutTableErrs – обращения модуля text к колонке таблицы значений, которой после Свернуть или у копии
// Скопировать (СкопироватьКолонки, Выгрузить) со списком колонок литералом уже нет (см. выше): строка обращения.
// Свернуть – оператор в начале строки, судим строки ниже, до которых исполнение идёт, не покидая его блока (qDomEnd),
// пока таблицу не присвоили, не тронули Колонки и не отдали в вызов; таблица – своя переменная процедуры (присвоена в
// ней или параметр, переменной модуля с этим именем нет, в другую переменную не присвоена). Копию процедура присваивает
// один раз, колонок не добавляет и в вызов не отдаёт. Строки и методы – как у таблицы результата запроса (qProc.table). Процедуру с
// Выполнить и Перейти не судим.
func moduleCutTableErrs(text string) []qErr {
	lits, code := moduleScan(text)
	var out []qErr
	rets := map[int][]qRet{} // начало функции → копия, которую она возвращает
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		all := strings.Join(code[a:b+1], "\n")
		if qExecOp.Search(all) == nil && qGoto.Search(all) == nil {
			q := qProc{code: code, a: a, b: b, all: all}
			for i := a + 1; i < b; i++ {
				if m := qCutGroup.Search(code[i]); m != nil {
					out = q.cutGroup(out, lits, text, i, m)
				}
			}
			out = q.cutCopies(out, lits, text, rets)
		}
		a = b
	}
	out = moduleCallerErrs(out, lits, code, rets)
	// одно место – одна ошибка (таблица свёрнута дважды, копия свёрнута)
	seen := map[string]bool{}
	var res []qErr
	for _, e := range out {
		head, _, _ := strings.Cut(e.text, ": ")
		if k := strconv.Itoa(e.line) + "\x00" + head; !seen[k] {
			seen[k] = true
			res = append(res, e)
		}
	}
	return res
}

// cutGroup – к out – ошибки таблицы, которую свернул оператор m на строке at (whole – текст модуля).
func (q qProc) cutGroup(out []qErr, lits []qLit, whole string, at int, m *pyre.Match) []qErr {
	name := m.Group(1)
	v := pyre.Escape(name)
	var names []string
	for _, x := range lits {
		if x.line-1 != at || len(x.pre) >= m.End(0) || x.text == "" { // "" вторым параметром – суммируемых нет
			continue
		}
		ks, ok := qColNames(x.text, false)
		if !ok {
			return out
		}
		names = append(names, ks...)
	}
	// своя переменная: присвоена в процедуре или параметр; не переменная модуля и не присвоена в другую
	if len(names) == 0 || qModVar(whole, name) || !q.mine(name) ||
		pyre.MustCompile(`(?<![\w.])\w+\s*=\s*`+v+`\s*;`, pyre.I).Search(q.all) != nil {
		return out
	}
	end := qDomEnd(q.code, at, m.End(0), q.b)
	spoil := pyre.MustCompile(`(?<![\w.])`+v+`\s*(?:=|\.\s*(?:Колонки|Columns)(?![\w]))`, pyre.I)
	for i := at; i <= end; i++ {
		r := qProc{all: q.code[i]}
		if i == at {
			r.all = q.code[i][m.End(0):]
		}
		if spoil.Search(r.all) != nil || !r.tableKept(name) {
			end = i - 1
			break
		}
	}
	if end <= at {
		return out
	}
	r := qProc{code: q.code, a: at, b: end, all: strings.Join(q.code[at:end+1], "\n"), cols: map[string]bool{}}
	for _, k := range names {
		r.cols[py.Lower(k)] = true
	}
	r.tab = "у таблицы значений «" + name + "»"
	r.made = "Свернуть на строке " + strconv.Itoa(at+1) + " оставил колонки «" + strings.Join(names, ", ") + "»"
	t := pyre.MustCompile(`(?<![\w.])(`+v+`)\s*\.`, pyre.I).Search(r.all)
	return r.table(out, lits, t, 0)
}

// cutCopies – к out – ошибки копий «К = Т.Скопировать(..., "А, Б")», «К = Т.СкопироватьКолонки("А, Б")» и выгрузок
// «К = Т.ТЧ.Выгрузить(..., "А, Б")» процедуры. Источник – своя переменная процедуры или модуля или путь от Объект,
// ЭтотОбъект, ЭтаФорма (метод с тем же именем у общего модуля – не таблица).
func (q qProc) cutCopies(out []qErr, lits []qLit, whole string, rets map[int][]qRet) []qErr {
	for _, x := range lits {
		if x.line-1 <= q.a || x.line-1 > q.b {
			continue
		}
		m := qCutCopy.Search(x.pre)
		if m == nil {
			continue
		}
		pos, ok := qArgPos(x.pre[m.End(0):])
		meth := m.Group(3)
		cols := strings.HasPrefix(py.Lower(meth), "скопироватьк") || py.Lower(meth) == "copycolumns"
		if !ok || cols && pos != 0 || !cols && pos != 1 ||
			qCutTail.Search(q.code[x.end][x.col:]) == nil {
			continue
		}
		names, ok := qColNames(x.text, false)
		name := m.Group(1)
		src := strings.Fields(strings.ReplaceAll(m.Group(2), ".", " "))
		if !ok || !q.tableOK(name) || qModVar(whole, name) ||
			!q.mine(src[0]) && !qModVar(whole, src[0]) && !(len(src) > 1 && qCutOwners[py.Lower(src[0])]) {
			continue
		}
		r := q
		r.cols = map[string]bool{}
		for _, k := range names {
			r.cols[py.Lower(k)] = true
		}
		r.tab = "у таблицы значений «" + name + "»"
		r.made = "её создал " + meth + " на строке " + strconv.Itoa(x.line) + " с колонками «" + strings.Join(names, ", ") +
			"»"
		qRetOf(rets, r, name, x.line, r.made)
		t := pyre.MustCompile(`(?<![\w.])(`+pyre.Escape(name)+`)\s*=(?!=)`, pyre.I).Search(q.all)
		out = r.table(out, lits, t, 0)
	}
	return out
}

// qDomEnd – последняя строка code (не дальше b), до которой исполнение идёт после оператора, который кончается в
// строке at на байте from, не покидая его блока: блок закрыт (КонецЕсли ...) или начата другая его ветка (Иначе,
// Исключение) – строкой раньше; выход из процедуры или цикла (Возврат, Прервать ...) в самом блоке – эта строка.
func qDomEnd(code []string, at, from, b int) int {
	depth := 0
	for i := at; i <= b; i++ {
		s := code[i]
		if i == at {
			s = s[from:]
		}
		for _, m := range qBlockWord.FindIter(s) {
			switch m.LastIndex() {
			case 1:
				depth++
			case 2:
				if depth == 0 {
					return i - 1
				}
				depth--
			case 3:
				if depth == 0 {
					return i - 1
				}
			case 4:
				if depth == 0 {
					return i
				}
			}
		}
	}
	return b
}

// mine – v присвоена в процедуре, её параметр или переменная (local).
func (q qProc) mine(v string) bool {
	return pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\s*=(?!=)`, pyre.I).Search(strings.Join(q.code[q.a+1:q.b+1], "\n")) != nil ||
		q.local(v, "")
}

// qModVar – в модуле whole есть переменная модуля (Перем) с именем v.
func qModVar(whole, v string) bool {
	return pyre.MustCompile(`(?:Перем|Var)\s[^;\n]*(?<![\w.])`+pyre.Escape(v)+`(?![\w])`, pyre.I).Search(whole) != nil
}
