// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Колонки результата запроса в коде: обращение к колонке выборки, которой в запросе нет.
package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Проба 1С 8.3.27 (11.11, внешнее соединение): «Выборка.Имя» выборки результата запроса (Выполнить().Выбрать()), у
// которого нет колонки Имя, – исключение «Поле объекта не обнаружено (Имя)», модуль компилируется. Колонки – последнего
// запроса пакета, имена – первой части объединения, без учёта регистра; у колонки без псевдонима – как у временной
// таблицы («Т.Ссылка.Код» – СсылкаКод, не Код; «СУММА(Т.А)» – А; ПолеN); ИТОГИ колонок не добавляют, «Представление» к
// имени колонки-ссылки 1С не добавляет. Таблица значений результата (Выполнить().Выгрузить()) – те же колонки: «Стр.Имя»
// строки (перебор, Добавить, Найти, ТЗ[i]) – то же исключение, имя колонки строкой в методе таблицы (ВыгрузитьКолонку,
// Итог, Сортировать, Свернуть, Найти, НайтиСтроки и Скопировать с отбором структурой, ЗаполнитьЗначения,
// ЗагрузитьКолонку, Индексы.Добавить) – «Ошибка при вызове метода контекста (...)»: «Неверное имя колонки» или «Колонка не принадлежит
// коллекции»; пустой результат – то же для методов.

const (
	// qExecRes – результат запроса, qSelect – его выборка
	qExecRes = `\.(?:Выполнить|Execute)\s*\(\s*\)`
	qSelect  = `\.(?:Выбрать|Select)\s*\(`
	// qUnload – таблица значений результата (с параметром Выгрузить даёт дерево – не судим)
	qUnload = `\.(?:Выгрузить|Unload)\s*\(\s*\)`
)

var (
	// qLoopOpen, qLoopClose – начало тела цикла и его конец в строке кода
	qLoopOpen  = pyre.MustCompile(`(?<![\w.])(?:Цикл|Do)(?![\w])`, pyre.I)
	qLoopClose = pyre.MustCompile(`(?<![\w.])(?:КонецЦикла|EndDo)(?![\w])`, pyre.I)
	// qLoopHead – за выражением перебора – тело цикла
	qLoopHead = pyre.MustCompile(`^\s+(?:Цикл|Do)(?![\w])`, pyre.I)
	// qFuncHead – строка кода – заголовок функции (имя – группа 1; асинхронная возвращает Обещание – не судим)
	qFuncHead = pyre.MustCompile(`^\s*(?:Функция|Function)\s+(\w+)\s*\(`, pyre.I)
	// qReturn – оператор Возврат
	qReturn = pyre.MustCompile(`(?<![\w.])(?:Возврат|Return)(?![\w])`, pyre.I)
	// qColArg0, qColArg1 – методы таблицы значений с именами колонок строкой первым и вторым аргументом (нижний регистр)
	qColArg0 = words("выгрузитьколонку unloadcolumn итог total сортировать sort индексы.добавить indexes.add " +
		"свернуть groupby")
	qColArg1 = words("найти find заполнитьзначения fillvalues загрузитьколонку loadcolumn скопировать copy свернуть " +
		"groupby")
)

// moduleSelectErrs – обращения «Выборка.Поле» модуля text к колонке, которой у результата запроса нет, и то же у
// таблицы значений результата: «Стр.Поле» её строки, имя колонки строкой в её методе. Судим запрос, текст которого –
// литерал целиком (qFullText) без «{...}», процедура создаёт запрос сама (own) и ставит ему текст один раз (и
// переменную с текстом присваивает один раз), последний запрос пакета разобран, без ПОМЕСТИТЬ и «*»; выборка – Выбрать()
// результата Выполнить() этого запроса (сразу или через переменную, которую процедура присваивает один раз), её
// переменную процедура присваивает один раз и не перебирает, оператора Выполнить в процедуре нет. Таблица – Выгрузить()
// того же результата (qTableErrs). Строка – строка обращения.
func moduleSelectErrs(text string) []qErr {
	lits, code := moduleScan(text)
	var out []qErr
	rets := map[int][]qRet{} // начало функции → таблицы, которые она может вернуть
	for _, l := range lits {
		head, _ := qSkipSpace(l.text)
		if qSyntaxHead.Search(head) == nil || strings.Contains(l.text, "{") {
			continue
		}
		own, full, objs := qFullText(l, code)
		if !own || !full || len(objs) != 1 || objs[0] == "" {
			continue
		}
		cols, ok := qResultCols(l.text)
		if !ok {
			continue
		}
		a, b := qProcOf(l, code)
		all := strings.Join(code[a:b+1], "\n")
		o := pyre.Escape(objs[0])
		sets := pyre.MustCompile(`(?<![\w.])`+o+`\.(?:Текст|Text)\s*=(?!=)|(?<![\w.])`+o+
			`\s*=\s*(?:Новый|New)\s+(?:Запрос|Query)\s*\(\s*[^\s)]`, pyre.I)
		if qExecOp.Search(all) != nil || len(sets.FindIter(all)) != 1 {
			continue
		}
		// текст через переменную – она присвоена один раз: в ветках разные тексты, и колонку читают в своей ветке
		if v := qTextVar(l, code); v != "" &&
			len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\s*=(?!=)`, pyre.I).FindIter(all)) != 1 {
			continue
		}
		q := qProc{code, a, b, all, cols, l.line, qTabWhat, nil, ""}
		// результат – сразу или переменная, присвоенная один раз
		srcs := []string{o + qExecRes}
		for _, r := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+o+qExecRes+`\s*;`, pyre.I).FindIter(all) {
			if q.once(r.Group(1)) {
				srcs = append(srcs, pyre.Escape(r.Group(1)))
			}
		}
		for _, src := range srcs {
			for _, m := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+src+`\s*`+qSelect, pyre.I).FindIter(all) {
				if q.once(m.Group(1)) {
					out = q.fields(out, m.Group(1), q.lineOf(m)+1, b, "у результата запроса")
				}
			}
		}
		// что функция может вернуть: Выгрузить() результата и таблицу, присвоенную из него
		var alts []string
		for _, src := range srcs {
			out = q.tableErrs(out, lits, src)
			alts = append(alts, `(?:`+src+`)\s*`+qUnload)
			for _, t := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+src+`\s*`+qUnload+`\s*;`, pyre.I).FindIter(all) {
				if q.tableOK(t.Group(1)) {
					alts = append(alts, pyre.Escape(t.Group(1)))
				}
			}
		}
		rets[a] = append(rets[a], qRet{pyre.MustCompile(`^(?:Возврат|Return)\s+(?:`+strings.Join(alts, "|")+`)\s*;$`,
			pyre.I), q})
	}
	return moduleCallerErrs(out, lits, code, rets)
}

// qRet – что функция может вернуть: возврат, который подходит под re, – таблица значений результата запроса q.
type qRet struct {
	re *pyre.Regexp
	q  qProc
}

// moduleCallerErrs – к out – ошибки таблиц значений, которые процедуры модуля берут из его функции: функция, каждый
// возврат которой – таблица значений результата одного и того же запроса или одна и та же своя таблица (Колонки.Добавить,
// копия со списком колонок – made; rets – по началу функции), – её колонки;
// «Т = Функция(...);» и «Для Каждого Стр Из Функция(...) Цикл» в других процедурах модуля судим как таблицу
// Выгрузить() (tableErrs). Запрос в функции поменяли, а процедуры, что берут её таблицу, читают колонку старого.
func moduleCallerErrs(out []qErr, lits []qLit, code []string, rets map[int][]qRet) []qErr {
	type fn struct {
		name string
		q    qProc
	}
	var fns []fn
	starts := make([]int, 0, len(rets))
	for a := range rets {
		starts = append(starts, a)
	}
	slices.Sort(starts)
	for _, a := range starts {
		h := qFuncHead.Search(code[a])
		if h == nil {
			continue
		}
		rs := rets[a]
		all := rs[0].q.all
		var src *qProc
		for _, r := range qReturn.FindIter(all) {
			end := strings.IndexByte(all[r.Start(0):], ';')
			if end < 0 {
				src = nil
				break
			}
			stmt := all[r.Start(0) : r.Start(0)+end+1]
			var hit *qProc
			for i := range rs {
				if rs[i].re.Search(stmt) != nil {
					hit = &rs[i].q
					break
				}
			}
			if hit == nil || src != nil && src.line != hit.line {
				src = nil
				break
			}
			src = hit
		}
		if src != nil {
			fns = append(fns, fn{h.Group(1), *src})
		}
	}
	if len(fns) == 0 {
		return out
	}
	var procs [][2]int // процедуры модуля: строки начала и конца
	for i := 0; i < len(code); i++ {
		if qProcHead.Search(code[i]) != nil {
			j := i
			for j < len(code)-1 && qProcEnd.Search(code[j]) == nil {
				j++
			}
			procs = append(procs, [2]int{i, j})
			i = j
		}
	}
	for _, f := range fns {
		call := `(?<![\w.])` + pyre.Escape(f.name) + `\s*\(`
		assign := pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+call, pyre.I)
		each := pyre.MustCompile(qEach+call, pyre.I)
		for _, p := range procs {
			if p[0] == f.q.a {
				continue
			}
			all := strings.Join(code[p[0]:p[1]+1], "\n")
			tab := "у таблицы значений из «" + f.name + "()»"
			if f.q.made == "" {
				tab += " – результата запроса"
			}
			q := qProc{code, p[0], p[1], all, f.q.cols, f.q.line, tab, nil, f.q.made}
			for _, m := range assign.FindIter(all) {
				// своя таблица функции (made): у взявшей её переменной колонки не добавляют – как у таблицы запроса
				if e := qCallEnd(all, m.End(0)); e >= 0 && strings.HasPrefix(strings.TrimLeft(all[e:], " \t\n"), ";") &&
					q.tableOK(m.Group(1)) {
					out = q.table(out, lits, m, 0)
				}
			}
			for _, m := range each.FindIter(all) {
				if e := qCallEnd(all, m.End(0)); e >= 0 && qLoopHead.Search(all[e:]) != nil {
					out = q.rowErrs(out, m)
				}
			}
		}
	}
	return out
}

// qCallEnd – место за скобкой, которая закрывает вызов, начатый перед i в s (за «(»); -1 – не закрыта.
func qCallEnd(s string, i int) int {
	for depth := 1; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// qProc – процедура (строки code a..b, их текст all) с запросом, у результата которого колонки cols; текст запроса – на
// строке line (и в процедуре, которая берёт таблицу значений из функции модуля, – tab).
type qProc struct {
	code []string
	a, b int
	all  string
	cols map[string]bool
	line int
	tab  string // чья таблица значений в тексте ошибки
	// guard – имена, которые процедура проверяет на существование (qGuards): обращение к ним не судим
	guard map[string]bool
	// made – таблицу процедура создала сама (Новый ТаблицаЗначений, колонки – Колонки.Добавить литералом): откуда
	// колонки в тексте ошибки вместо текста запроса (check_own_tables.go)
	made string
}

// once – переменную v процедура присваивает один раз и не перебирает.
func (q qProc) once(v string) bool {
	v = pyre.Escape(v)
	return len(pyre.MustCompile(`(?<![\w.])`+v+`\s*=(?!=)`, pyre.I).FindIter(q.all)) == 1 &&
		pyre.MustCompile(`(?:Каждого|Each)\s+`+v+`(?![\w])`, pyre.I).Search(q.all) == nil
}

// lineOf – индекс строки code, на которой место m в all.
func (q qProc) lineOf(m *pyre.Match) int { return q.a + strings.Count(q.all[:m.Start(0)], "\n") }

// miss – текст ошибки: у what нет колонки k.
func (q qProc) miss(head, what, k string) string {
	if q.made != "" {
		return head + ": " + what + " (" + q.made + ") нет колонки «" + k + "»"
	}
	return head + ": " + what + " (текст на строке " + strconv.Itoa(q.line) + ") нет колонки «" + k + "»"
}

// fields – к out – обращения «v.Поле» строк from..to к колонке, которой нет.
func (q qProc) fields(out []qErr, v string, from, to int, what string) []qErr {
	access := pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\.(\w+)(?![\w])(?!\s*\()`, pyre.I)
	for i := from; i <= to; i++ {
		for _, x := range access.FindIter(q.code[i]) {
			if k := x.Group(1); !q.cols[py.Lower(k)] {
				out = append(out, qErr{i + 1, q.miss("Поле объекта не обнаружено («"+v+"."+k+"»)", what, k)})
			}
		}
	}
	return out
}

// tableErrs – к out – ошибки таблицы значений Выгрузить() результата src (регулярка): «Стр.Поле» строки таблицы, имя
// колонки строкой в методе таблицы. Судим таблицу, которую процедура присваивает один раз и саму не отдаёт (только её
// методы, индекс, перебор, Возврат, параметр запроса, ЗначениеЗаполнено и ТипЗнч), колонок не добавляет (Колонки) и
// строку к таблице не ведёт (Владелец); Свернуть и Скопировать колонки только убирают – колонки запроса остаются
// верхней границей (и у копии таблицы). Строка – переменная перебора таблицы (Каждого один раз, не присваивается) –
// тело цикла; Добавить, Вставить, Найти, Получить, «ТЗ[i]» в переменную, присвоенную один раз, – ниже в процедуре.
func (q qProc) tableErrs(out []qErr, lits []qLit, src string) []qErr {
	for _, m := range pyre.MustCompile(qEach+src+`\s*`+qUnload+`\s+(?:Цикл|Do)(?![\w])`, pyre.I).FindIter(q.all) {
		out = q.rowErrs(out, m)
	}
	for _, t := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+src+`\s*`+qUnload+`\s*;`, pyre.I).FindIter(q.all) {
		out = q.table(out, lits, t, 0)
	}
	return out
}

const (
	// qEach – «Каждого Стр Из » (переменная перебора – группа 1)
	qEach = `(?:Каждого|Each)\s+(\w+)\s+(?:Из|In)\s+`
	// qTabWhat – чья колонка в тексте ошибки
	qTabWhat = "у таблицы значений результата запроса"
)

// qOwner – строка ведёт к своей таблице: через неё колонки можно добавить
var qOwner = pyre.MustCompile(`\.\s*(?:Владелец|Owner)\s*\(`, pyre.I)

// rowErrs – к out – обращения переменной перебора таблицы m («Каждого Стр Из ...») к колонке, которой нет, в теле цикла.
func (q qProc) rowErrs(out []qErr, m *pyre.Match) []qErr {
	v := pyre.Escape(m.Group(1))
	if len(pyre.MustCompile(`(?:Каждого|Each)\s+`+v+`(?![\w])`, pyre.I).FindIter(q.all)) != 1 ||
		pyre.MustCompile(`(?<![\w.])`+v+`\s*=(?!=)`, pyre.I).Search(q.all) != nil || qOwner.Search(q.all) != nil {
		return out
	}
	at := q.lineOf(m)
	return q.fields(out, m.Group(1), at, qLoopEnd(q.code, at, q.b), q.tab)
}

// tableOK – таблицу name процедура присваивает один раз, колонок не добавляет и саму не читает, кроме «ТЗ.», «ТЗ[»,
// присваивания, перебора и чтений, которые колонок не добавляют.
func (q qProc) tableOK(name string) bool {
	v := pyre.Escape(name)
	return q.once(name) && pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(?:Колонки|Columns)(?![\w])`, pyre.I).Search(q.all) == nil &&
		q.tableKept(name)
}

// tableKept – таблицу name процедура саму не читает, кроме «ТЗ.», «ТЗ[», присваивания, перебора и чтений, которые
// колонок не добавляют.
func (q qProc) tableKept(name string) bool {
	v := pyre.Escape(name)
	bare := pyre.MustCompile(`(?<![\w.])`+v+`(?![\w])(?!\s*[.\[])(?!\s*=(?!=))`, pyre.I).FindIter(q.all)
	safe := pyre.MustCompile(qEach+v+`(?![\w])(?!\s*[.\[])|(?:Возврат|Return)\s+`+v+`\s*;|(?:ЗначениеЗаполнено|`+
		`ValueIsFilled|ТипЗнч|TypeOf)\s*\(\s*`+v+`\s*\)|\.\s*(?:УстановитьПараметр|SetParameter)\s*\([^()\n]*,\s*`+v+`\s*\)`,
		pyre.I).FindIter(q.all)
	return len(bare) == len(safe)
}

// table – к out – ошибки таблицы значений, присвоенной в t (группа 1 – переменная), и её копий (Скопировать; глубина
// depth) – см. tableErrs.
func (q qProc) table(out []qErr, lits []qLit, t *pyre.Match, depth int) []qErr {
	name := t.Group(1)
	v := pyre.Escape(name)
	// своя таблица (made) – колонки добавляет она сама, это проверено; её копия – как таблица запроса
	if depth > 3 || !(depth == 0 && q.made != "" || q.tableOK(name)) {
		return out
	}
	at := q.lineOf(t)
	for _, m := range pyre.MustCompile(qEach+v+`(?:\s+(?:Цикл|Do)(?![\w])|\s*\.\s*(?:НайтиСтроки|FindRows)\s*\()`,
		pyre.I).FindIter(q.all) {
		out = q.rowErrs(out, m)
	}
	one := `(?<![\w.])(\w+)\s*=\s*` + v + `\s*(?:\[[^\]\n]*\]|\.\s*(?:Добавить|Add|Вставить|Insert|Найти|Find|Получить|Get)\s*` +
		`\([^()\n]*\))\s*;`
	for _, m := range pyre.MustCompile(one, pyre.I).FindIter(q.all) {
		if q.once(m.Group(1)) && qOwner.Search(q.all) == nil {
			out = q.fields(out, m.Group(1), q.lineOf(m)+1, q.b, q.tab)
		}
	}
	for _, m := range pyre.MustCompile(`(?<![\w.])`+v+`\s*\[[^\]\n]*\]\s*\.(\w+)(?![\w])(?!\s*\()`, pyre.I).
		FindIter(q.all) {
		if k := m.Group(1); q.lineOf(m) > at && !q.cols[py.Lower(k)] {
			out = append(out, qErr{q.lineOf(m) + 1, q.miss("Поле объекта не обнаружено («"+name+"[...]."+k+"»)", q.tab, k)})
		}
	}
	out = q.colArgErrs(out, lits, name, at)
	for _, c := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+v+`\s*\.\s*(?:Скопировать|Copy)\s*\(`, pyre.I).
		FindIter(q.all) {
		out = q.table(out, lits, c, depth+1)
	}
	return out
}

// colArgErrs – к out – имена колонок строкой в методах таблицы t (строки ниже at), которых у результата нет.
func (q qProc) colArgErrs(out []qErr, lits []qLit, t string, at int) []qErr {
	v := pyre.Escape(t)
	call := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*((?:Индексы|Indexes)\s*\.\s*(?:Добавить|Add)|\w+)\s*\(`, pyre.I)
	keys := pyre.MustCompile(`(?<![\w.])`+v+`\s*\.\s*(НайтиСтроки|FindRows|Скопировать|Copy)\s*\(\s*(?:Новый|New)\s+`+
		`(?:Структура|Structure)\s*\(\s*$`, pyre.I)
	for _, x := range lits {
		if x.line-1 <= at || x.line-1 > q.b {
			continue
		}
		// литерал – аргумент целиком
		if next := strings.TrimLeft(q.code[x.end][x.col:], " \t"); !strings.HasPrefix(next, ")") &&
			!strings.HasPrefix(next, ",") {
			continue
		}
		var meth string
		var names []string
		if m := keys.Search(x.pre); m != nil {
			var ok bool
			if names, ok = qColNames(x.text, false); !ok {
				continue
			}
			meth = m.Group(1)
		} else {
			ms := call.FindIter(x.pre)
			if len(ms) == 0 {
				continue
			}
			m := ms[len(ms)-1]
			pos, ok := qArgPos(x.pre[m.End(0):])
			name := strings.Join(strings.Fields(py.Lower(m.Group(1))), "")
			if !ok || !(pos == 0 && qColArg0[name] || pos == 1 && qColArg1[name]) {
				continue
			}
			meth = m.Group(1)
			sort := name == "сортировать" || name == "sort"
			if names, ok = qColNames(x.text, sort); !ok {
				continue
			}
		}
		for _, k := range names {
			if !q.cols[py.Lower(k)] {
				out = append(out, qErr{x.line, q.miss("Ошибка при вызове метода контекста ("+meth+")", q.tab, k)})
			}
		}
	}
	return out
}

// qArgPos – номер аргумента (с 0), который начинается сразу за кодом s после «(» вызова: ложь – литерал не аргумент
// этого вызова целиком (вложенные скобки, выражение перед ним).
func qArgPos(s string) (int, bool) {
	depth, pos, last := 0, 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth--; depth < 0 {
				return 0, false
			}
		case ',':
			if depth == 0 {
				pos, last = pos+1, i+1
			}
		}
	}
	return pos, depth == 0 && strings.TrimLeft(s[last:], " \t") == ""
}

// qColNames – имена колонок строки-перечня text («А, Б»; у Сортировать – с направлением «А Убыв»); ложь – не имена.
func qColNames(text string, sort bool) ([]string, bool) {
	var out []string
	for _, k := range strings.Split(text, ",") {
		f := strings.Fields(k)
		if sort && len(f) == 2 {
			if d := py.Lower(f[1]); d != "возр" && d != "убыв" && d != "asc" && d != "desc" {
				return nil, false
			}
			f = f[:1]
		}
		if len(f) != 1 || py.IsDigit([]rune(f[0])[0]) || strings.IndexFunc(f[0], func(r rune) bool { return !py.IsWord(r) }) >= 0 {
			return nil, false
		}
		out = append(out, f[0])
	}
	return out, true
}

// qLoopEnd – индекс строки code, на которой кончается цикл, начатый на строке i (пара КонецЦикла; не дальше b).
func qLoopEnd(code []string, i, b int) int {
	depth := 0
	for ; i <= b; i++ {
		if depth += len(qLoopOpen.FindIter(code[i])) - len(qLoopClose.FindIter(code[i])); depth <= 0 {
			return i
		}
	}
	return b
}

// qResultCols – имена колонок результата текста запроса q (последний запрос пакета; нижний регистр, как у qTempOf –
// все допустимые); ложь – колонки неизвестны: запрос не разобран, ПОМЕСТИТЬ, УНИЧТОЖИТЬ, «*».
func qResultCols(q string) (map[string]bool, bool) {
	stmts := dcs.Statements(q)
	if len(stmts) == 0 || stmts[len(stmts)-1].Drop {
		return nil, false
	}
	s := stmts[len(stmts)-1]
	sel := dcs.Select(s.Text, s.Strings)
	if sel == nil || sel.Into != "" {
		return nil, false
	}
	t, ok := qTempOf(sel)
	if !ok {
		return nil, false
	}
	cols := map[string]bool{}
	for c := range t.cols {
		cols[py.Lower(c)] = true
	}
	return cols, true
}
