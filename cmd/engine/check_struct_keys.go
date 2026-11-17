// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Ключи структуры в коде: обращение к ключу, которого у структуры нет.
package main

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Чтение и присваивание «С.Ключ» структуры без такого ключа – исключение «Поле объекта не обнаружено (Ключ)», когда
// строка выполнится; модуль компилируется (тип переменной компилятор не знает). Судим структуру, которую процедура
// создаёт сама литералом ключей («С = Новый Структура("А, Б")») или без ключей («С = Новый Структура;») и не отдаёт:
// сама переменная нигде не читается (аргумент, «Х = С», «С[...]», «Для Каждого ... Из С»), кроме «Возврат С;», Вставить
// и Свойство – только литералом целиком, оператора Выполнить в процедуре нет. Ключ из Вставить и Свойство («Если
// С.Свойство("К") Тогда С.К») – есть. Функция модуля, каждый Возврат которой – такая структура (или «Новый Структура(...)»
// литералом), – её ключи судим и у процедур модуля, которые берут структуру («П = Функция(...);» – П присвоена один раз,
// так же не отдаётся): функцию-конструктор поменяли, а тот, кто её зовёт, читает старый ключ.
// Так же – функция общего модуля («П = ОбщийМодуль.Функция(...);»: экспортная, объявлена один раз, модуль не
// перехватывает расширение): ключи параметров БСП переименовали при обновлении, а вызывающий пишет старый.
// Структуру, которую процедура потом отдаёт (аргумент вызова, «Х = С», «С[...]»), судим до первой передачи: ключ ей
// может добавить только вызванная процедура; цикл между созданием и передачей и Перейти – не судим.
// Переменная – своя у процедуры: не Перем модуля и не общее имя (другая процедура или тело модуля читает его без
// своего присваивания – реквизит формы или объекта, ключи ему добавляет вызванная процедура).
// Так же – структура «Р = ОбщегоНазначения.ЗначенияРеквизитовОбъекта(Ссылка, "А, Б.В")»: БСП кладёт в неё ровно
// запрошенные имена (у «Б.В» – ключ «БВ», точки убраны), и при пустой ссылке тоже.
// Структура-параметр: процедура модуля читает ключ параметра, а каждый вызов модуля передаёт ей такую структуру
// (своя переменная вызывающего, «Новый Структура("А, Б")» или пустой конструктор) – ключ, которого нет ни у одной,
// читается зря. Обработчик оповещения – так же по «Новый ОписаниеОповещения("Имя", ЭтотОбъект, Структура)» (структура
// – последний параметр), если описание уходит только в диалог платформы (Показать*, Начать*): открытая форма
// и процедуры модулей дописывают ДополнительныеПараметры. Не судим процедуру, которую зовут через точку или имя
// которой строкой не в оповещении, экспортную – без оповещения или вне модуля формы (её зовут и другие модули).

var (
	// qStructNew – код перед литералом ключей Новый Структура (переменная – группа 1)
	qStructNew = pyre.MustCompile(`(?:^|[^\w.])(\w+)\s*=\s*(?:Новый|New)\s+(?:Структура|Structure)\s*\(\s*$`, pyre.I)
	// qStructAttrs – код перед литералом имён ОбщегоНазначения.ЗначенияРеквизитовОбъекта (переменная – группа 1)
	qStructAttrs = pyre.MustCompile(`(?:^|[^\w.])(\w+)\s*=\s*(?:ОбщегоНазначения|ОбщегоНазначенияВызовСервера)\s*\.\s*`+
		`ЗначенияРеквизитовОбъекта\s*\(\s*[^,;()]*(?:\([^()]*\)[^,;()]*)*,\s*$`, pyre.I)
	// qStructKeyed – метод структуры с ключом первым аргументом (Вставить, Свойство)
	qStructKeyed = `(?:Вставить|Insert|Свойство|Property)`
	// qStructEmpty – «С = Новый Структура;» без ключей (переменная – группа 1)
	qStructEmpty = pyre.MustCompile(`(?:^|[^\w.])(\w+)\s*=\s*(?:Новый|New)\s+(?:Структура|Structure)\s*(?:\(\s*\))?\s*;`,
		pyre.I)
	// qStructRet – код перед литералом ключей «Возврат Новый Структура(»
	qStructRet = pyre.MustCompile(`(?:^|[^\w.])(?:Возврат|Return)\s+(?:Новый|New)\s+(?:Структура|Structure)\s*\(\s*$`,
		pyre.I)
	// qStructRetVar, qStructRetEmpty, qStructRetLit – оператор Возврат: переменная (группа 1), Новый Структура без ключей,
	// с ключами литералом
	qStructRetVar   = pyre.MustCompile(`^(?:Возврат|Return)\s+(\w+)\s*;$`, pyre.I)
	qStructRetEmpty = pyre.MustCompile(`^(?:Возврат|Return)\s+(?:Новый|New)\s+(?:Структура|Structure)\s*(?:\(\s*\))?\s*;$`,
		pyre.I)
	qStructRetLit = pyre.MustCompile(`^(?:Возврат|Return)\s+(?:Новый|New)\s+(?:Структура|Structure)\s*\(\s*""`, pyre.I)
	// qExecOp – оператор Выполнить: строкой процедура присваивает что угодно («Выполнить "С = " + Имя»)
	qExecOp = pyre.MustCompile(`(?<![\w.])(?:Выполнить|Execute)\s*[("]`, pyre.I)
	// qLoopKw – начало цикла («... Цикл»): код выше по тексту выполняется и после кода ниже (Перейти – qGoto)
	qLoopKw = pyre.MustCompile(`(?<![\w.])(?:Цикл|Do)(?![\w])`, pyre.I)
	// qCommonAssign – «П = Модуль.Функция(»: переменная (1), модуль (2), функция (3)
	qCommonAssign = pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*(\w+)\s*\.\s*(\w+)\s*\(`, pyre.I)
)

// moduleStructErrs – обращения «С.Ключ» модуля text к ключу, которого у структуры С нет (см. выше): строка обращения.
// Переменную процедура может присвоить и несколько раз – когда каждое присваивание создаёт структуру ключами
// литералом, ключа, которого не даёт ни одно из них, у неё нет при любом пути выполнения.
func moduleStructErrs(text string) []qErr {
	return moduleStructErrsWith(text, nil)
}

// moduleStructErrsWith – moduleStructErrs и структуры, которые процедуры берут у функций общих модулей cm
// («П = ОбщийМодуль.Функция(...);»).
func moduleStructErrsWith(text string, cm qCommonFns) []qErr {
	out, _ := structScan(text, cm)
	return out
}

// qFnRet – функция модуля, каждый Возврат которой – структура с известными ключами: строка заголовка (от 1), ключи,
// Экспорт.
type qFnRet struct {
	line   int
	keys   map[string]bool
	export bool
}

// qCommonFns – функции-конструкторы общего модуля (имя в нижнем регистре → qFnRet, только экспортные); nil – не общий
// модуль или его не судим.
type qCommonFns func(module string) map[string]qFnRet

// moduleStructFns – экспортные функции модуля text, каждый Возврат которых – структура с известными ключами.
func moduleStructFns(text string) map[string]qFnRet {
	_, fns := structScan(text, nil)
	for n, f := range fns {
		if !f.export {
			delete(fns, n)
		}
	}
	return fns
}

// structScan – ошибки moduleStructErrsWith и функции-конструкторы модуля text (имя объявлено в модуле один раз: под
// #Если бывает и другая её версия).
func structScan(text string, cm qCommonFns) ([]qErr, map[string]qFnRet) {
	lits, code := moduleScan(text)
	type made struct {
		line, end int    // строка присваивания (от 1) и строка конца литерала (от 0)
		how       string // откуда ключи: "" – литерал, "attrs" – ЗначенияРеквизитовОбъекта, "empty" – без ключей
		keys      map[string]bool
	}
	type proc struct{ a, b int }
	vars := map[proc]map[string][]made{}
	names := map[proc]map[string]string{}
	var order []proc
	add := func(pr proc, name string, m made) {
		v := py.Lower(name)
		if vars[pr] == nil {
			vars[pr], names[pr] = map[string][]made{}, map[string]string{}
			order = append(order, pr)
		}
		if _, seen := names[pr][v]; !seen {
			names[pr][v] = name
		}
		vars[pr][v] = append(vars[pr][v], m)
	}
	for _, l := range lits {
		if !qWholeArg(code, l) {
			continue
		}
		var keys map[string]bool
		ok, how, at := false, "", l.line
		m := qStructNew.Search(l.pre)
		if m != nil {
			keys, ok = qStructKeys(l.text)
		} else {
			head := l.pre // вызов – и с переносом строк перед литералом
			if from := max(0, l.line-4); from < l.line-1 {
				head = strings.Join(code[from:l.line-1], "\n") + "\n" + l.pre
			}
			if m = qStructAttrs.Search(head); m != nil {
				keys, ok = qStructKeys(strings.ReplaceAll(l.text, ".", ""))
				how, at = "attrs", l.line-strings.Count(head[m.Start(1):], "\n") // строка вызова
			}
		}
		if ok {
			a, b := qProcOf(l, code)
			add(proc{a, b}, m.Group(1), made{at, l.end, how, keys})
		}
	}
	for i, ln := range code { // «С = Новый Структура;» – ключи дают только Вставить
		for _, m := range qStructEmpty.FindIter(ln) {
			a, b := qProcOf(qLit{line: i + 1, end: i}, code)
			add(proc{a, b}, m.Group(1), made{i + 1, i, "empty", map[string]bool{}})
		}
	}
	var out []qErr
	// keysOf – ключи структуры v процедуры из Вставить и Свойство (литералом); сама переменная – только в «Возврат С;»
	// и ещё passed раз (аргумент вызова, который судят отдельно); ложь – ключи неизвестны.
	keysOf := func(pr proc, all, v string, passed int) (map[string]bool, bool) {
		ev := pyre.Escape(v)
		if len(pyre.MustCompile(`(?<![\w.])`+ev+`(?![\w.])(?!\s*=(?!=))`, pyre.I).FindIter(all)) !=
			len(pyre.MustCompile(`(?:Возврат|Return)\s+`+ev+`\s*;`, pyre.I).FindIter(all))+passed ||
			pyre.MustCompile(`(?:Каждого|Each)\s+`+ev+`(?![\w])`, pyre.I).Search(all) != nil {
			return nil, false
		}
		keys := map[string]bool{}
		keyed := pyre.MustCompile(`(?<![\w.])`+ev+`\s*\.\s*`+qStructKeyed+`\s*\(\s*$`, pyre.I)
		calls := len(pyre.MustCompile(`(?<![\w.])`+ev+`\s*\.\s*`+qStructKeyed+`\s*\(`, pyre.I).FindIter(all))
		for _, x := range lits {
			if x.line-1 >= pr.a && x.line-1 <= pr.b && keyed.Search(x.pre) != nil && qWholeArg(code, x) {
				keys[py.Lower(py.Strip(x.text))] = true
				calls--
			}
		}
		return keys, calls == 0
	}
	// handed – переменную v процедуры pr, присвоенную на строке at (от 0), отдают дальше (аргумент вызова, «Х = С»,
	// «С[...]»): ключи, которые ей добавит вызванная процедура, известны только после этого – судим строки до первой
	// передачи (to). Цикл между присваиванием и передачей (обращение выше по тексту выполнится и после неё) и Перейти –
	// не судим; не отдают – до конца процедуры. n – сколько раз переменную отдают (без «Возврат С;»).
	handed := func(pr proc, all, v string, at int) (to, n int, ok bool) {
		ev := pyre.Escape(v)
		ret := pyre.MustCompile(`(?:Возврат|Return)\s+$`, pyre.I)
		first := -1
		for _, u := range pyre.MustCompile(`(?<![\w.])`+ev+`(?![\w.])(?!\s*=(?!=))`, pyre.I).FindIter(all) {
			if ret.Search(all[:u.Start(0)]) != nil {
				continue
			}
			if n++; first < 0 {
				first = u.Start(0)
			}
		}
		if n == 0 {
			return pr.b, 0, true
		}
		l := pr.a + strings.Count(all[:first], "\n")
		if l <= at || qGoto.Search(all) != nil {
			return 0, 0, false
		}
		for i := at; i <= l; i++ {
			if qLoopKw.Search(code[i]) != nil {
				return 0, 0, false
			}
		}
		return l - 1, n, true
	}
	// judge – к out – обращения «v.Ключ» строк from..to процедуры pr к ключу, которого нет в keys (why – откуда
	// ключи); имя, общее для модуля (qShared), не судим.
	judge := func(pr proc, v string, from, to int, keys map[string]bool, why string) {
		access := pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\.(\w+)(?![\w])(?!\s*\()`, pyre.I)
		var errs []qErr
		for i := from; i <= to; i++ {
			for _, x := range access.FindIter(code[i]) {
				if k := x.Group(1); !keys[py.Lower(k)] {
					errs = append(errs, qErr{i + 1, "Поле объекта не обнаружено («" + v + "." + k + "»): у структуры нет ключа «" +
						k + "» – " + why + ", Вставить его не добавляет"})
				}
			}
		}
		if len(errs) > 0 && !qModVar(text, v) && !qShared(code, pr.a, pr.b, v) {
			out = append(out, errs...)
		}
	}
	fns := map[string]qFnRet{} // функция модуля → ключи структуры, которую возвращает каждый её Возврат
	rets := map[proc]map[string]map[string]bool{}
	for _, pr := range order {
		a, b := pr.a, pr.b
		all := strings.Join(code[a:b+1], "\n")
		if qExecOp.Search(all) != nil { // строкой Выполнить процедура присваивает что угодно
			continue
		}
		for _, lv := range slices.Sorted(maps.Keys(vars[pr])) {
			mades, name := vars[pr][lv], names[pr][lv]
			slices.SortStableFunc(mades, func(x, y made) int { return x.line - y.line })
			// каждое присваивание – создание с известными ключами
			if len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(name)+`\s*=(?!=)`, pyre.I).FindIter(all)) != len(mades) {
				continue
			}
			keys, ok := keysOf(pr, all, name, 0)
			to := b
			if !ok && len(mades) == 1 { // отдают дальше – до первой передачи
				var n int
				if to, n, ok = handed(pr, all, name, mades[0].end); ok {
					keys, ok = keysOf(pr, all, name, n)
				}
				if !ok {
					continue
				}
			} else if !ok {
				continue
			}
			for _, x := range mades {
				for k := range x.keys {
					keys[k] = true
				}
			}
			if to == b {
				if rets[pr] == nil {
					rets[pr] = map[string]map[string]bool{}
				}
				rets[pr][lv] = keys
			}
			first := mades[0]
			why := "создана ключами строкой на строке " + strconv.Itoa(first.line)
			switch first.how {
			case "attrs":
				why = "ЗначенияРеквизитовОбъекта на строке " + strconv.Itoa(first.line) + " вернула только запрошенные реквизиты"
			case "empty":
				why = "создана без ключей на строке " + strconv.Itoa(first.line)
			}
			if len(mades) > 1 {
				var lit, attr, empty []string
				for _, x := range mades {
					switch x.how {
					case "attrs":
						attr = append(attr, strconv.Itoa(x.line))
					case "empty":
						empty = append(empty, strconv.Itoa(x.line))
					default:
						lit = append(lit, strconv.Itoa(x.line))
					}
				}
				var at []string
				for _, g := range []struct {
					what  string
					lines []string
				}{{"ключи строкой", lit}, {"ЗначенияРеквизитовОбъекта", attr}, {"без ключей", empty}} {
					if len(g.lines) == 1 {
						at = append(at, g.what+" на строке "+g.lines[0])
					} else if len(g.lines) > 1 {
						at = append(at, g.what+" на строках "+strings.Join(g.lines, ", "))
					}
				}
				why = "его не даёт ни одно её присваивание (" + strings.Join(at, "; ") + ")"
			}
			judge(pr, name, first.end+1, to, keys, why)
		}
	}
	// known – ключи своей структуры v процедуры pr (каждое присваивание – создание с известными ключами, переменная –
	// только в «Возврат С;» и ещё passed раз аргументом), ложь – неизвестны.
	known := func(pr proc, v string, passed int) (map[string]bool, bool) {
		mades := vars[pr][py.Lower(v)]
		all := strings.Join(code[pr.a:pr.b+1], "\n")
		if len(mades) == 0 || qExecOp.Search(all) != nil ||
			len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(v)+`\s*=(?!=)`, pyre.I).FindIter(all)) != len(mades) {
			return nil, false
		}
		keys, ok := keysOf(pr, all, v, passed)
		if !ok || qModVar(text, v) || qShared(code, pr.a, pr.b, v) {
			return nil, false
		}
		for _, x := range mades {
			for k := range x.keys {
				keys[k] = true
			}
		}
		return keys, true
	}
	// функции модуля, каждый Возврат которых – структура с известными ключами
	var procs []proc
	defs := map[string]int{} // сколько раз имя процедуры объявлено в модуле
	for i := 0; i < len(code); i++ {
		if qProcHead.Search(code[i]) == nil {
			continue
		}
		j := i
		for j < len(code)-1 && qProcEnd.Search(code[j]) == nil {
			j++
		}
		pr := proc{i, j}
		procs = append(procs, pr)
		i = j
		if m := qCallName.Search(code[pr.a]); m != nil {
			defs[py.Lower(m.Group(1))]++
		}
		h := qFuncHead.Search(code[pr.a])
		all := strings.Join(code[pr.a:pr.b+1], "\n")
		if h == nil || qExecOp.Search(all) != nil {
			continue
		}
		keys, n := map[string]bool{}, 0
		for _, r := range qReturn.FindIter(all) {
			end := strings.IndexByte(all[r.Start(0):], ';')
			if end < 0 {
				n = -1
				break
			}
			stmt := all[r.Start(0) : r.Start(0)+end+1]
			line := pr.a + strings.Count(all[:r.Start(0)], "\n")
			var got map[string]bool
			if m := qStructRetVar.Search(stmt); m != nil {
				got = rets[pr][py.Lower(m.Group(1))]
			} else if qStructRetEmpty.Search(stmt) != nil {
				got = map[string]bool{}
			} else if qStructRetLit.Search(stmt) != nil {
				for _, x := range lits {
					if x.line-1 == line && qStructRet.Search(x.pre) != nil && qWholeArg(code, x) {
						got, _ = qStructKeys(x.text)
					}
				}
			}
			if got == nil {
				n = -1
				break
			}
			for k := range got {
				keys[k] = true
			}
			n++
		}
		if n > 0 {
			hd, ok := qHeadOf(code, pr.a, pr.b)
			fns[py.Lower(h.Group(1))] = qFnRet{pr.a + 1, keys, ok && hd.export}
		}
	}
	for n := range fns {
		if defs[n] > 1 {
			delete(fns, n)
		}
	}
	// процедуры модуля, которые берут структуру функции: «П = Функция(...);»
	for _, fname := range slices.Sorted(maps.Keys(fns)) {
		f := fns[fname]
		assign := pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+pyre.Escape(fname)+`\s*\(`, pyre.I)
		for _, pr := range procs {
			if pr.a == f.line-1 {
				continue
			}
			all := strings.Join(code[pr.a:pr.b+1], "\n")
			if qExecOp.Search(all) != nil {
				continue
			}
			for _, m := range assign.FindIter(all) {
				e := qCallEnd(all, m.End(0))
				name := m.Group(1)
				if e < 0 || !strings.HasPrefix(strings.TrimLeft(all[e:], " \t\n"), ";") ||
					len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(name)+`\s*=(?!=)`, pyre.I).FindIter(all)) != 1 {
					continue
				}
				at := pr.a + strings.Count(all[:e], "\n") // строка конца вызова
				to, n, ok := handed(pr, all, name, at)
				var keys map[string]bool
				if ok {
					keys, ok = keysOf(pr, all, name, n)
				}
				if !ok {
					continue
				}
				for k := range f.keys {
					keys[k] = true
				}
				h := qFuncHead.Search(code[f.line-1])
				judge(pr, name, at+1, to, keys, "её вернула «"+h.Group(1)+"()» (строка "+strconv.Itoa(f.line)+
					") без этого ключа")
			}
		}
	}
	// процедуры, которые берут структуру функции общего модуля: «П = ОбщийМодуль.Функция(...);»
	if cm != nil {
		for _, pr := range procs {
			all := strings.Join(code[pr.a:pr.b+1], "\n")
			if qExecOp.Search(all) != nil {
				continue
			}
			for _, m := range qCommonAssign.FindIter(all) {
				mod, name := m.Group(2), m.Group(1)
				f, ok := cm(mod)[py.Lower(m.Group(3))]
				// имя модуля – не переменная и не параметр этого модуля
				if !ok || pyre.MustCompile(`(?<![\w.])`+pyre.Escape(mod)+`\s*=(?!=)`, pyre.I).Search(text) != nil ||
					qModVar(text, mod) || pyre.MustCompile(`(?<![\w.])`+pyre.Escape(mod)+`(?![\w])`, pyre.I).Search(code[pr.a]) != nil {
					continue
				}
				e := qCallEnd(all, m.End(0))
				if e < 0 || !strings.HasPrefix(strings.TrimLeft(all[e:], " \t\n"), ";") ||
					len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(name)+`\s*=(?!=)`, pyre.I).FindIter(all)) != 1 {
					continue
				}
				at := pr.a + strings.Count(all[:e], "\n")
				to, n, ok := handed(pr, all, name, at)
				var keys map[string]bool
				if ok {
					keys, ok = keysOf(pr, all, name, n)
				}
				if !ok {
					continue
				}
				for k := range f.keys {
					keys[k] = true
				}
				judge(pr, name, at+1, to, keys, "её вернула «"+mod+"."+m.Group(3)+"()» (строка "+strconv.Itoa(f.line)+
					" общего модуля) без этого ключа")
			}
		}
	}
	paramErrs := func() {
		whole := strings.Join(code, "\n")
		offs := make([]int, len(code)) // начало строки в whole
		for i := 1; i < len(code); i++ {
			offs[i] = offs[i-1] + len(code[i-1]) + 1
		}
		lineOf := func(pos int) int { return sort.SearchInts(offs, pos+1) - 1 }
		procAt := func(line int) (proc, bool) {
			i := sort.Search(len(procs), func(i int) bool { return procs[i].b >= line })
			if i < len(procs) && procs[i].a <= line {
				return procs[i], true
			}
			return proc{}, false
		}
		calls, dotted, named := map[string][]int{}, map[string]bool{}, map[string][]qLit{}
		for _, m := range qCallName.FindIter(whole) {
			n := py.Lower(m.Group(1))
			calls[n] = append(calls[n], m.Start(1))
		}
		for _, m := range qDotCall.FindIter(whole) {
			dotted[py.Lower(m.Group(1))] = true
		}
		for _, x := range lits {
			if !strings.ContainsAny(x.text, " \n") {
				named[py.Lower(x.text)] = append(named[py.Lower(x.text)], x)
			}
		}
		type site struct {
			pr     proc
			line   int      // строка вызова (от 0)
			open   int      // «(» вызова в whole
			args   [][2]int // аргументы – от open+1
			notify bool     // ОписаниеОповещения: структура – третий аргумент, у обработчика – последний параметр
		}
		arg := func(s site, i int) string { return whole[s.open+1+s.args[i][0] : s.open+1+s.args[i][1]] }
		own := map[string]bool{} // процедуры модуля
		for _, pr := range procs {
			if m := qCallName.Search(code[pr.a]); m != nil {
				own[py.Lower(m.Group(1))] = true
			}
		}
		form := qAtClient.Search(text) != nil // модуль формы: экспортную процедуру другие модули зовут редко
		for _, ce := range procs {
			h, ok := qHeadOf(code, ce.a, ce.b)
			n := py.Lower(h.name)
			if !ok || len(h.params) == 0 || dotted[n] {
				continue
			}
			all := strings.Join(code[ce.a:ce.b+1], "\n")
			body := strings.Join(code[ce.a+1:ce.b+1], "\n")
			if qExecOp.Search(all) != nil {
				continue
			}
			type cand struct {
				k    int
				keys map[string]bool
			}
			var cands []cand // параметры, у которых читают ключ: сама процедура их не присваивает и не отдаёт
			for k, p := range h.params {
				ep := pyre.Escape(p)
				if pyre.MustCompile(`(?<![\w.])`+ep+`\.\w+(?![\w])(?!\s*\()`, pyre.I).Search(body) == nil ||
					pyre.MustCompile(`(?<![\w.])`+ep+`\s*=(?!=)`, pyre.I).Search(body) != nil {
					continue
				}
				if keys, ok := keysOf(ce, body, p, 0); ok {
					cands = append(cands, cand{k, keys})
				}
			}
			if len(cands) == 0 {
				continue
			}
			var sites []site
			bad, notify := false, false
			for _, at := range calls[n] {
				line := lineOf(at)
				if line == ce.a {
					continue
				}
				pr, ok := procAt(line)
				open := at + strings.IndexByte(whole[at:], '(')
				e := qCallEnd(whole, open+1)
				if bad = !ok || e < 0; bad {
					break
				}
				sites = append(sites, site{pr, line, open, qTopArgs(whole[open+1 : e-1]), false})
			}
			for _, x := range named[n] { // имя строкой – только ОписаниеОповещения(Имя, ЭтотОбъект, Структура)
				if bad || x.line-1 != x.end {
					bad = true
					break
				}
				line := x.line - 1
				pr, ok := procAt(line)
				open := offs[line] + strings.LastIndexByte(x.pre, '(')
				e := -1
				if qNotifyNew.Search(x.pre) != nil {
					e = qCallEnd(whole, open+1)
				}
				if !ok || e < 0 {
					bad = true
					break
				}
				s := site{pr, line, open, qTopArgs(whole[open+1 : e-1]), true}
				prAll := strings.Join(code[pr.a:pr.b+1], "\n")
				if bad = len(s.args) != 3 || !qThisOwner[py.Lower(py.Strip(arg(s, 1)))] ||
					qNotifyExtra.Search(prAll) != nil || !qNotifyStays(prAll, open-offs[pr.a], own); bad {
					break
				}
				sites, notify = append(sites, s), true
			}
			if bad || len(sites) == 0 || h.export && (!notify || !form) { // экспортную зовут и из других модулей
				continue
			}
			for _, c := range cands {
				keys := maps.Clone(c.keys)
				passed := map[proc]map[string]int{}
				idx := func(s site) int {
					if s.notify {
						return 2
					}
					return c.k
				}
				ok := true
				for _, s := range sites {
					if s.notify && c.k != len(h.params)-1 || idx(s) >= len(s.args) {
						ok = false
						break
					}
					if m := qIdentArg.Search(arg(s, idx(s))); m != nil {
						if passed[s.pr] == nil {
							passed[s.pr] = map[string]int{}
						}
						passed[s.pr][py.Lower(m.Group(1))]++
					}
				}
				var lines []int
				for _, s := range sites {
					if !ok {
						break
					}
					a, at := arg(s, idx(s)), s.open+1+s.args[idx(s)][0]
					var got map[string]bool
					if qStructEmptyArg.Search(a) != nil {
						got = map[string]bool{}
					} else if m := qIdentArg.Search(a); m != nil {
						got, ok = known(s.pr, m.Group(1), passed[s.pr][py.Lower(m.Group(1))])
					} else if m := qStructLitArg.Search(a); m != nil {
						q := at + m.End(0) - 2 // «""» литерала ключей
						line := lineOf(q)
						open := at + strings.IndexByte(a, '(')
						e := qCallEnd(whole, open+1)
						ok = false
						for _, x := range lits {
							if x.line-1 == line && len(x.pre) == q-offs[line] && x.end == line && e > 0 &&
								strings.TrimSpace(whole[e:at+len(a)]) == "" {
								got, ok = qStructKeys(x.text)
							}
						}
					} else {
						ok = false
					}
					for k := range got {
						keys[k] = true
					}
					lines = append(lines, s.line+1)
				}
				if !ok {
					continue
				}
				slices.Sort(lines)
				lines = slices.Compact(lines)
				var at []string
				for _, l := range lines {
					at = append(at, strconv.Itoa(l))
				}
				why := "её передают вызовы «" + h.name + "()» на строк"
				switch {
				case notify && !slices.ContainsFunc(sites, func(s site) bool { return !s.notify }):
					why = "её передаёт ОписаниеОповещения на строк"
				case notify:
					why = "её передают вызовы «" + h.name + "()» и ОписаниеОповещения на строк"
				}
				if len(at) == 1 {
					why += "е " + at[0]
				} else {
					why += "ах " + strings.Join(at, ", ")
				}
				judge(ce, h.params[c.k], ce.a+1, ce.b, keys, why+" без этого ключа")
			}
		}
	}
	paramErrs()
	slices.SortStableFunc(out, func(x, y qErr) int { return x.line - y.line })
	return out, fns
}

// qWholeArg – литерал l – аргумент вызова целиком: за ним «)» или «,».
func qWholeArg(code []string, l qLit) bool {
	next := strings.TrimLeft(code[l.end][l.col:], " \t")
	return strings.HasPrefix(next, ")") || strings.HasPrefix(next, ",")
}

// qShared – имя v общее для модуля code: его упоминает код вне процедур или другая процедура (не строки a..b), которая
// его не присваивает и не объявляет (параметр, Перем, Для Каждого), или «ЭтотОбъект.v» – реквизит формы или объекта,
// переменная модуля: ключи ему может добавить вызванная процедура («ДанныеКС = Новый Структура; СформироватьДанные();»).
func qShared(code []string, a, b int, v string) bool {
	ev := pyre.Escape(v)
	use := pyre.MustCompile(`(?<![\w.])`+ev+`(?![\w])(?!\s*\()`, pyre.I)
	own := pyre.MustCompile(`(?<![\w.])(?:ЭтотОбъект|ThisObject|ЭтаФорма|ThisForm)\s*\.\s*`+ev+`(?![\w])`, pyre.I)
	for _, ln := range code {
		if own.Search(ln) != nil { // реквизит формы или объекта
			return true
		}
	}
	for i := 0; i < len(code); i++ {
		if i == a {
			i = b
			continue
		}
		if qProcHead.Search(code[i]) == nil {
			if use.Search(code[i]) != nil {
				return true
			}
			continue
		}
		j := i
		for j < len(code)-1 && qProcEnd.Search(code[j]) == nil {
			j++
		}
		if q := (qProc{code: code, a: i, b: j, all: strings.Join(code[i:j+1], "\n")}); use.Search(q.all) != nil && !q.mine(v) {
			return true
		}
		i = j
	}
	return false
}

// qStructKeys – ключи литерала Новый Структура("А, Б") в нижнем регистре; ложь – не имена (шаблон, выражение).
func qStructKeys(text string) (map[string]bool, bool) {
	keys := map[string]bool{}
	if py.Strip(text) == "" {
		return keys, true
	}
	for _, k := range strings.Split(text, ",") {
		k = py.Strip(k)
		if k == "" || py.IsDigit([]rune(k)[0]) || strings.IndexFunc(k, func(r rune) bool { return !py.IsWord(r) }) >= 0 {
			return nil, false
		}
		keys[py.Lower(k)] = true
	}
	return keys, true
}
