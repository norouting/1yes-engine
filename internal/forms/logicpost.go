// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/logic.py (post_as_user)
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// logicFlips – FLIPS: попыток переворота допущений «как пользователь» на прогон (цепочка объектов базы).
const logicFlips = 6

var (
	rePostSDate  = pyre.MustCompile(`(\d{4})-(\d\d)-(\d\d)`, 0)
	rePostEnum   = pyre.MustCompile(`(?:cfg:)?EnumRef\.(.+)$`, 0)
	rePostRowMsg = pyre.MustCompile(`^(.*) \(строка \d+, (.*)\)$`, 0)
)

// setLess – a < b у множеств Python: строгое подмножество.
func setLess(a, b []string) bool {
	if len(a) >= len(b) {
		return false
	}
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	for _, x := range a {
		if !in[x] {
			return false
		}
	}
	return true
}

// setEq – a == b у множеств (без повторов).
func setEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	for _, x := range a {
		if !in[x] {
			return false
		}
	}
	return true
}

func writtenTrue(s D) bool { return get(orD(get(s, "write")), "written") == true }

// rowSet – row.setdefault(t, {})[c] = v.
func rowSet(row D, t, c string, v any) {
	x, ok := row.Get(t)
	if !ok {
		x = newD()
		row.Set(t, x)
	}
	x.(D).Set(c, v)
}

// PostAsUser – post_as_user: «Провести» как пользователь в режиме допущений (f["assume"]; f["input"] – после открытия
// пользователь вводит всё, что в форму можно ввести): что 1С сочтёт незаполненным, пользователь заполняет и проводит
// снова, пока проводится или заполнять нечего; отказ из-за условия, решённого допущением, – обратный исход. rounds
// – заполнений (в Python по умолчанию 4), rowValues – колонки строк, заданные аналитиком {ТЧ: {колонка: значение}},
// noRows – табличные части без строк. → (сводка, журнал, итог, {"filled", "flipped", "checked"}).
func PostAsUser(repoName string, f, fo D, rounds int, rowValues D, noRows []string) (D, D, D, D) {
	run := func(f D) (D, D, D) { return LogicRun(repoName, f, fo) }
	s, j, r := run(f)
	prep := Prepare(repoName, f, fo, j)
	m, form := prep.Meta, prep.Form
	type hitA struct {
		n     string
		types []string
	}
	syn := map[string]hitA{}
	for n, a := range m.Attrs.All() {
		k := a.Synonym
		if k == "" {
			k = n
		}
		syn[py.Lower(k)] = hitA{n, a.Types}
	}
	tsyn := map[string]string{}
	for n, x := range m.TS.All() {
		k := x.Synonym
		if k == "" {
			k = n
		}
		tsyn[py.Lower(k)] = n
	}
	for n := range m.TS.All() {
		tsyn[py.Lower(n)] = n
	}
	skip := map[string]bool{}
	for _, t := range noRows {
		skip[py.Lower(t)] = true
	}
	rv := orD(rowValues)
	// колонки, заданные аналитиком, у табличной части, строку которой добавляет код формы (поле текущих данных над
	// таблицей, CurrentField), – ввод в это поле сразу, как реквизиты шапки
	var givenCur []any
	for t, cols := range rv.All() {
		if skip[py.Lower(t)] {
			continue
		}
		for c, v := range orD(cols).All() {
			if fld := CurrentField(form, t, c); fld != "" && !(v == nil || pyEq(v, "")) {
				givenCur = append(givenCur, newL(fld, v))
			}
		}
	}
	if len(givenCur) > 0 {
		f = with(f, "change", newL(append(slices.Clone(items(get(f, "change"))), givenCur...)...))
		s, j, r = run(f)
	}
	sd := rePostSDate.FullMatch(pyStr(or(get(f, "session_date"), "")))
	fill := func(types []string, name string) any {
		// что пользователь введёт в пустое поле: число – 1, дата – дата сеанса, перечисление – первое значение
		// списка: у поля с выбором из списка – его списка выбора (ядро: list_choices; ERP «Реализация»: операция –
		// «Реализация клиенту», а не первое значение всех операций), остальное – «заполнено»
		if slices.Contains(types, "xs:decimal") {
			return 1
		}
		if len(types) == 1 && types[0] == "xs:dateTime" && sd != nil {
			return sd.Group(3) + "." + sd.Group(2) + "." + sd.Group(1)
		}
		var vals [][2]string
		if len(types) == 1 {
			if mm := rePostEnum.Match(types[0]); mm != nil {
				vals = prep.EnumValues(mm.Group(1))
			}
		}
		only := items(get(orD(get(r, "list_choices")), py.Lower(name)))
		if len(vals) > 0 && len(only) > 0 {
			at := func(v [2]string) int {
				return slices.IndexFunc(only, func(x any) bool { return pyEq(x, py.Lower(v[0])) })
			}
			var got [][2]string
			for _, v := range vals {
				if at(v) >= 0 {
					got = append(got, v)
				}
			}
			slices.SortStableFunc(got, func(a, b [2]string) int { return at(a) - at(b) })
			if len(got) > 0 {
				vals = got
			}
		}
		if len(vals) > 0 {
			return vals[0][0]
		}
		return "заполнено"
	}
	attrSyn := func(n string) string {
		a, ok := m.Attrs.Get(n)
		if !ok {
			py.Throw("KeyError", py.ReprStr(n))
		}
		if a.Synonym != "" {
			return a.Synonym
		}
		return n
	}
	filled, flipped := newL(), newL()
	var checked any
	// mine, tried, ключи flipped – repr ключа (как have у RefusalAssumption и BaseRefFlips)
	mine := map[string]bool{}
	for _, k := range orD(get(f, "assume")).Keys() {
		mine[keyOf(k)] = true
	}
	kept, tried := map[string]bool{}, map[string]bool{}
	typed := map[string]bool{} // поля составного типа, типы которых уже перебирали (TypeTries)
	// поля, которые ввёл сам сценарий (не аналитик), и те, что он уже пробовал ввести ещё раз (redo ниже)
	ours, again := map[string]bool{}, map[string]bool{}
	haveFlip := func() map[string]bool {
		h := map[string]bool{}
		for k := range mine {
			h[k] = true
		}
		for _, x := range *flipped {
			h[keyOf(at(x, 0))] = true
		}
		for k := range tried {
			h[k] = true
		}
		return h
	}
	nFlips := func() int { return len(*flipped) + len(tried) }
	for range rounds + 2 + logicFlips { // заполнение – rounds, перевороты – FLIPS
		if writtenTrue(s) {
			break
		}
		sw, _, _ := run(with(f, "write", true))
		post := orD(get(orD(get(sw, "write")), "posting"))
		empty := strsOfAny(get(post, "empty"))
		for _, n := range Blockers(NewJournal(j), m) {
			if x := attrSyn(n); !slices.Contains(empty, x) {
				empty = append(empty, x)
			}
		}
		var head []L
		row := newD()
		add := NoRows(NewJournal(j), m, form)
		for _, e := range empty {
			if mm := rePostRowMsg.Match(e); mm != nil {
				tsn := ""
				var ts *meta.TS
				for n, x := range m.TS.All() {
					k := x.Synonym
					if k == "" {
						k = n
					}
					if py.Lower(k) == py.Lower(mm.Group(2)) {
						tsn, ts = n, x
						break
					}
				}
				if ts != nil && ts.Cols != nil {
					for n, c := range ts.Cols.All() {
						k := c.Synonym
						if k == "" {
							k = n
						}
						if py.Lower(k) == py.Lower(mm.Group(1)) {
							if n != "" {
								rowSet(row, tsn, n, fill(c.Types, ""))
							}
							break
						}
					}
				}
				continue
			}
			le := py.Lower(e)
			if t, ok := tsyn[le]; ok {
				if _, inSyn := syn[le]; !inSyn {
					add = append(add, t) // табличная часть без строк («Товары» не заполнена)
					continue
				}
			}
			if hit, ok := syn[le]; ok {
				head = append(head, newL(hit.n, fill(hit.types, hit.n)))
			}
		}
		// колонка строки из сообщения проверки кода – как незаполненная платформой; уже заполненное – не повторять,
		// заданное аналитиком – не трогать. Строку добавил не пользователь, а код формы (расшифровка платежа без
		// разбиения) – колонку он вводит в поле текущих данных таблицы (CurrentField), если оно есть
		givenRows := map[string]D{}
		for _, c := range items(get(f, "change")) {
			if v := at(c, 1); isD(v) {
				givenRows[pyStr(at(c, 0))] = v.(D)
			}
		}
		type curE struct {
			fld  string
			v    any
			name string
		}
		var cur []curE
		for _, tc := range RowBlockers(NewJournal(j), m, form) {
			tn, cn := tc[0], tc[1]
			if cols := orD(get(rv, tn)); cols.Has(cn) {
				if v := get(cols, cn); (v == nil || pyEq(v, "")) && !kept[tn+"."+cn] {
					kept[tn+"."+cn] = true
					filled.Append(newL(tn+"."+cn, nil)) // без неё 1С не проводит, аналитик оставил пустой
				}
				continue
			}
			var types []string
			found := false
			if ts, ok := m.TS.Get(tn); ok && ts != nil && ts.Cols != nil {
				if a, ok := ts.Cols.Get(cn); ok && a != nil {
					types, found = a.Types, true
				}
			}
			if !found { // колонка таблицы значений формы
				if fa, ok := form.Attrs.Get(py.Lower(tn)); ok && fa != nil {
					for _, c := range fa.Cols {
						if py.Lower(c.Name) == py.Lower(cn) {
							types = c.Types
							break
						}
					}
				}
			}
			if g, ok := givenRows[tn]; !ok {
				if fld := CurrentField(form, tn, cn); fld != "" {
					cur = append(cur, curE{fld, fill(types, ""), tn + "." + cn})
				}
			} else if v := get(g, cn); v == nil || pyEq(v, "") || pyEq(v, 0) {
				rowSet(row, tn, cn, fill(types, ""))
			}
		}
		var hx, tsx []any
		have, rowsHave := map[string]bool{}, map[string]bool{}
		for _, c := range items(get(f, "change")) {
			if isD(at(c, 1)) {
				x := dcopy(at(c, 1).(D))
				if rd, ok := row.Get(pyStr(at(c, 0))); ok {
					for k, v := range rd.(D).All() {
						x.Set(k, v)
					}
				}
				tsx = append(tsx, newL(at(c, 0), x))
				rowsHave[py.Lower(pyStr(at(c, 0)))] = true
			} else {
				hx = append(hx, c)
				have[keyOf(at(c, 0))] = true
			}
		}
		hv := func(n string) bool { return have[keyOf(n)] }
		// введённое сценарием, а 1С снова называет незаполненным: его сбросил более поздний ввод – ввести ещё раз после
		// остальных (ядро вводит повтор того же поля последним), отдельной попыткой: отказов не стало меньше – вернуть
		// как было (поле не принимает такой ввод)
		var redo []any
		for _, c := range cur {
			if hv(c.fld) && ours[c.fld] && !again[c.fld] {
				redo = append(redo, newL(c.fld, c.v))
			}
		}
		for _, h := range head {
			if n := pyStr(at(h, 0)); hv(n) && ours[n] && !again[n] {
				redo = append(redo, h)
			}
		}
		if len(redo) > 0 {
			for _, x := range redo {
				again[pyStr(at(x, 0))] = true
			}
			f2 := with(f, "change", newL(append(slices.Clone(items(get(f, "change"))), redo...)...))
			s2, j2, r2 := run(f2)
			if writtenTrue(s2) || setLess(Refusals(j2), Refusals(j)) {
				f, s, j, r = f2, s2, j2, r2
			}
			continue
		}
		cur = slices.DeleteFunc(cur, func(c curE) bool { return hv(c.fld) })
		if truthy(get(post, "sure")) {
			checked = get(post, "checked")
		}
		var chk []string
		if checked != nil {
			chk = strsOfAny(checked)
		}
		var newRows []any
		seenAdd := map[string]bool{}
		for _, t := range add {
			if seenAdd[t] {
				continue
			}
			seenAdd[t] = true
			lt := py.Lower(t)
			if skip[lt] && !kept[t] {
				kept[t] = true
				filled.Append(newL(t, nil)) // без строк 1С не проводит, аналитик оставил без строк
			}
			if skip[lt] || rowsHave[lt] {
				continue
			}
			vals := dcopy(RowInput(m, form, t, chk))
			for k, v := range orD(get(rv, t)).All() {
				vals.Set(k, v)
			}
			newRows = append(newRows, newL(t, vals))
		}
		for _, h := range head {
			if n := pyStr(at(h, 0)); hv(n) && !kept[n] && !ours[n] {
				kept[n] = true
				filled.Append(newL(n, nil)) // без него 1С не проводит, аналитик задал сам (пусто)
			}
		}
		head = slices.DeleteFunc(head, func(h L) bool { return hv(pyStr(at(h, 0))) })
		if len(head) == 0 && row.Len() == 0 && len(newRows) == 0 && len(cur) == 0 {
			// составной тип: отказ называет поле, введённое «заполнено» без типа, – тип по очереди (как пользователь
			// выбрал бы значение какого-то типа); отказов меньше – оставить
			if tt := TypeTries(j, m, get(f, "change"), typed); tt != nil {
				name := pyStr(at(tt, 0))
				typed[name] = true
				before := Refusals(j)
				for _, tname := range items(at(tt, 1)) {
					ch := newL()
					for _, c := range items(get(f, "change")) {
						if py.Lower(pyStr(at(c, 0))) != py.Lower(name) {
							ch.Append(c)
						}
					}
					ch.Append(newL(name, tname))
					f2 := with(f, "change", ch)
					s2, j2, r2 := run(f2)
					if writtenTrue(s2) || setLess(Refusals(j2), before) {
						nf := newL()
						for _, x := range *filled {
							if !pyEq(at(x, 0), name) {
								nf.Append(x)
							}
						}
						nf.Append(newL(name, tname))
						filled = nf
						f, s, j, r = f2, s2, j2, r2
						break
					}
				}
				continue
			}
			flip := RefusalAssumption(j, haveFlip(), prep.EnumValues, m)
			if flip != nil {
				if v, ok := at(flip, 1).(string); ok && strings.HasPrefix(v, "как в документе:") {
					// реквизит документа, который пользователь ввёл сам, – его значением: документ может брать
					// значение из этого объекта, «как в документе» – по кругу
					_, rest, _ := strings.Cut(v, ":")
					doc := py.Lower(py.Strip(rest))
					var val any
					for _, c := range items(get(f, "change")) {
						if py.Lower(pyStr(at(c, 0))) == doc && !isD(at(c, 1)) {
							val = at(c, 1)
							break
						}
					}
					if vs, ok := val.(string); ok && py.Strip(vs) != "" && py.Lower(py.Strip(vs)) != "заполнено" {
						flip = Tuple{at(flip, 0), vs}
					}
				}
			}
			if flip == nil {
				// реквизит объекта базы – пустая ссылка перед отказом: «как в документе» (отказов меньше), иначе
				// «заполнено» (отказов меньше или отказ читает дальше по цепочке – продвинулись)
				broke := false
				for _, kv := range BaseRefFlips(j, m, haveFlip()) {
					if nFlips() >= logicFlips {
						broke = true
						break
					}
					key, val := at(kv, 0), at(kv, 1)
					before, read0 := Refusals(j), BaseRead(j)
					f2 := with(f, "assume", with(orD(get(f, "assume")), pyStr(key), val))
					s2, j2, r2 := run(f2)
					after := Refusals(j2)
					deeper := false
					if pyEq(val, "заполнено") && len(after) <= len(before) {
						was := map[string]bool{}
						for _, x := range read0 {
							was[keyOf(x)] = true
						}
						for _, x := range BaseRead(j2) {
							if !was[keyOf(x)] {
								deeper = true
								break
							}
						}
					}
					if writtenTrue(s2) || setLess(after, before) || deeper {
						flipped.Append(newL(key, val))
						f, s, j, r = f2, s2, j2, r2
						broke = true
						break
					}
				}
				if !broke {
					for _, kv := range BaseRefFlips(j, m, haveFlip()) {
						tried[keyOf(at(kv, 0))] = true
					}
					if len(BaseRefFlips(j, m, haveFlip())) == 0 {
						break
					}
				}
				if nFlips() >= logicFlips {
					break
				}
				continue
			}
			if nFlips() >= 3 {
				break
			}
			// как пользователь: перевернул – провёл снова; 1С отказывает так же или больше – вернуть как было и это
			// допущение не трогать (ближайшее перед отказом условие бывает не тем, из-за которого отказ)
			before := Refusals(j)
			f2 := with(f, "assume", with(orD(get(f, "assume")), pyStr(at(flip, 0)), at(flip, 1)))
			s2, j2, r2 := run(f2)
			after := Refusals(j2)
			// отказов меньше – или отказ сменился тем, что пользователь заполнит (поле не заполнено), и их не больше
			fills := !setEq(after, before) && len(after) <= len(before) &&
				(len(Blockers(NewJournal(j2), m)) > 0 || len(RowBlockers(NewJournal(j2), m, form)) > 0)
			if writtenTrue(s2) || setLess(after, before) || fills {
				flipped.Append(newL(at(flip, 0), at(flip, 1)))
				f, s, j, r = f2, s2, j2, r2
			} else {
				tried[keyOf(at(flip, 0))] = true
			}
			continue
		}
		for _, h := range head {
			filled.Append(h)
		}
		for _, c := range cur {
			filled.Append(newL(c.name, c.v))
		}
		for t, cols := range row.All() {
			for c, v := range cols.(D).All() {
				filled.Append(newL(t+"."+c, v))
			}
		}
		filled.Append(newRows...)
		for _, h := range head {
			ours[pyStr(at(h, 0))] = true
		}
		for _, c := range cur {
			ours[c.fld] = true
		}
		ch := newL(hx...)
		for _, h := range head {
			ch.Append(h)
		}
		for _, c := range cur {
			ch.Append(newL(c.fld, c.v))
		}
		ch.Append(tsx...)
		ch.Append(newRows...)
		f = with(f, "change", ch)
		s, j, r = run(f)
	}
	return s, j, r, newD("filled", filled, "flipped", flipped, "checked", checked)
}
