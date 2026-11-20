// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/calls.py
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Таблица значений (vt_method и помощники) и копия значения (deep).

// callsAnyMaybe – any(_vt_maybe(r, st) for r in rows).
func callsAnyMaybe(rows []base.Value, st *base.State) bool {
	for _, r := range rows {
		if base.VtMaybe(r, st) {
			return true
		}
	}
	return false
}

// callsColsOf – тело колонок таблицы: st.r(_prop(vt, "колонки", st=st)).
func callsColsOf(vt *base.Coll, st *base.State) *base.Body {
	return st.R(base.PropC(vt, "колонки", st))
}

// callsColIn – str(_prop(c, "имя", st=st) [or ""]).lower() in cols.
func callsColIn(c base.Value, cols []string, orEmpty bool, st *base.State) bool {
	n := base.Prop(c, "имя", base.U, st)
	if orEmpty {
		n = callsOrEmpty(n)
	}
	low := py.Lower(callsPyStr(n))
	for _, x := range cols {
		if x == low {
			return true
		}
	}
	return false
}

// callsStrIn – x in xs.
func callsStrIn(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// callsRowsCopy – list(rb.d).
func callsRowsCopy(rb *base.Body) []base.Value {
	return append([]base.Value(nil), callsList(rb)...)
}

// callsRow – строка таблицы коллекцией; неизвестная строка (не коллекция) – AttributeError, как у Python на первом
// атрибуте вызова: set_pprop – kind, havoc_coll – uid.
func callsRow(r base.Value, attr string) *base.Coll {
	c, ok := r.(*base.Coll)
	if !ok {
		py.Throw("AttributeError", "'"+base.PyTypeName(r)+"' object has no attribute '"+attr+"'")
	}
	return c
}

// callsVtFind – Найти(Значение, [Колонки]) и НайтиСтроки(Структура) таблицы значений.
func (e *Engine) callsVtFind(vt *base.Coll, rb *base.Body, key string, v []base.Value, st *base.State) base.Value {
	x0 := callsArg(v, 0, base.U)
	find := key == "найти" || key == "find"
	var conds []ColCond
	var anyCol bool
	if find {
		var spec base.Value
		if s, ok := callsArg(v, 1, nil).(string); ok && len(v) > 1 {
			spec = s
		}
		cols := e.VtCols(vt, spec, st)
		if cols == nil {
			return base.U
		}
		conds, anyCol = make([]ColCond, len(cols)), true
		for i, c := range cols {
			conds[i] = ColCond{c, x0}
		}
	} else if xs, ok := x0.(*base.Coll); ok && (xs.Kind == "struct" || xs.Kind == "fstruct") && st.R(xs).Partial == 0 {
		for k, en := range st.R(xs).P().All() {
			if !en.Implicit {
				conds = append(conds, ColCond{k, en.V})
			}
		}
	} else {
		if find {
			return base.U
		}
		return e.Rt().NewColl("array", nil, 1, false)
	}
	found, maybe, unsure := e.VtMatch(rb, conds, anyCol, st, find)
	if e.Track && len(conds) == 1 && callsHas(st.R(vt), "\x00rec") {
		e.SettingRead(vt, conds[0], found, len(maybe) > 0 || unsure != 0, st)
	}
	if find {
		rd := callsList(rb)
		if len(found) > 0 {
			before := false
			for _, m := range maybe {
				if callsIndexEq(rd, m) < callsIndexEq(rd, found[0]) {
					before = true
					break
				}
			}
			if !before {
				if unsure == 0 {
					return found[0]
				}
				return base.U
			}
		}
		if len(maybe) == 0 && unsure == 0 && e.Track {
			if s, ok := callsArg(v, 1, nil).(string); ok && len(v) > 1 {
				if got := e.DemandRow(vt, s, x0, st); got != nil {
					return got
				}
			}
		}
		if len(maybe) > 0 || unsure != 0 {
			return base.U
		}
		return nil
	}
	partial := unsure
	if partial == 0 {
		partial = base.Bool8(len(maybe) > 0)
	}
	if found == nil {
		found = []base.Value{}
	}
	return e.Rt().NewColl("array", &base.List{V: found}, partial, false)
}

// callsIndexEq – list.index(x): первый элемент, равный x (у коллекций – тот же объект).
func callsIndexEq(xs []base.Value, x base.Value) int {
	for i, y := range xs {
		if base.Is(y, x) || base.Eq(y, x) {
			return i
		}
	}
	py.Throw("ValueError", "list.index(x): x not in list")
	return -1
}

// callsAnyAll – hit if hit in res else all if all(x is all for x in res) else U.
func callsAnyAll(res []base.Value, hit, all bool) base.Value {
	every := true
	for _, x := range res {
		if x == hit {
			return hit
		}
		if x != all {
			every = false
		}
	}
	if every {
		return all
	}
	return base.U
}

// VtCopy – vt_copy: Скопировать([Строки | Отбор], [Колонки]): новая таблица – копии строк (все, из массива или по
// отбору структурой) с указанными колонками.
func (e *Engine) VtCopy(vt *base.Coll, rb *base.Body, v []base.Value, st *base.State) base.Value {
	sel, spec := callsArg(v, 0, nil), callsArg(v, 1, nil)
	var sspec base.Value
	if s, ok := spec.(string); ok {
		sspec = s
	}
	cols := e.VtCols(vt, sspec, st)
	if _, ok := spec.(string); spec != nil && !ok || cols == nil {
		if spec != nil {
			return e.Rt().Empty("?")
		}
		return e.Deep(vt, st, nil)
	}
	var picked, maybe []base.Value
	unsure := false
	sc, isC := sel.(*base.Coll)
	switch {
	case sel == nil:
		picked, unsure = callsRowsCopy(rb), rb.Partial != 0
	case isC && (sc.Kind == "struct" || sc.Kind == "fstruct") && st.R(sc).Partial == 0:
		var conds []ColCond
		for k, en := range st.R(sc).P().All() {
			if !en.Implicit {
				conds = append(conds, ColCond{k, en.V})
			}
		}
		var p int8
		picked, maybe, p = e.VtMatch(rb, conds, false, st, false)
		unsure = p != 0
	case isC && (sc.Kind == "array" || sc.Kind == "farray"):
		b := st.R(sc)
		unsure = b.Partial != 0
		for _, r := range callsList(b) {
			if rc, ok := r.(*base.Coll); ok && rc.Kind == "p:vtrow" {
				picked = append(picked, r)
			} else {
				unsure = true
			}
		}
	default:
		unsure = true
	}
	cb := callsColsOf(vt, st)
	var outCols []base.Value
	for _, c := range callsList(cb) {
		if callsColIn(c, cols, false, st) {
			outCols = append(outCols, e.Deep(c, st, nil))
		}
	}
	out := e.Rt().Vt(outCols)
	if e.Rt().Mech.Maybe && cb.Partial == base.MB && cb.Mk.Len() > 0 && len(cols) == len(callsList(cb)) {
		ob := base.PropC(out, "колонки", nil).B // все колонки по порядку: колонки «может быть» – на своих местах
		ob.Partial, ob.Mk = base.MB, cb.Mk
	}
	rows := base.VtRows(out, st)
	keep := map[base.Value]bool{} // id(r): строка – по указателю, неизвестная (U) – одна
	for _, r := range picked {
		keep[r] = true
	}
	inMaybe := map[base.Value]bool{}
	for _, r := range maybe {
		keep[r] = true
		inMaybe[r] = true
	}
	src := picked
	if len(maybe) > 0 {
		src = callsList(rb) // порядок строк – как в исходной таблице
	}
	for _, x := range src {
		if !keep[x] {
			continue
		}
		r, ok := x.(*base.Coll)
		if !ok { // строка неизвестна – копия неполная
			unsure = true
			continue
		}
		nr := e.Rt().NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(out)), 0, false)
		sd := st.R(r).P()
		for _, c := range cols {
			if en, ok := sd.Get(c); ok {
				nr.B.P().Set(c, base.E(en.Name, e.Deep(en.V, st, nil)))
			} else {
				nr.B.P().Set(c, base.E(c, e.Member(r, c, c, st)))
			}
		}
		if inMaybe[r] || sd.Has("\x00maybe") {
			nr.B.P().Set("\x00maybe", base.H(true))
		}
		st.W(rows).L().Append(nr)
	}
	if unsure {
		st.W(rows).Partial = 1
	}
	return vtSrc(vt, out, st)
}

// vtSrc – _vt_src: копия таблицы значений (Скопировать, СкопироватьКолонки) – и откуда её колонки (\x00qsrc: нажатия
// аналитика; \x00rowsrc – таблица, собранная кодом из строк запроса).
func vtSrc(vt *base.Coll, out base.Value, st *base.State) base.Value {
	p := st.R(vt).P()
	if p == nil {
		return out
	}
	for _, k := range []string{"\x00qsrc", "\x00rowsrc"} {
		en, ok := p.Get(k)
		if oc, isC := out.(*base.Coll); ok && isC && oc.B.P() != nil {
			oc.B.P().Set(k, en)
		}
	}
	return out
}

// VtGroup – vt_group: Свернуть("КолонкиГруппировок", "КолонкиСуммирования"): строки с одинаковыми значениями колонок
// группировок сливаются (порядок – по первому появлению), колонки суммирования складываются, остальные колонки
// удаляются (у табличной части объекта под base.Ext – очищаются); неизвестное значение группировки – строки неизвестны, суммы неизвестного – неизвестны; у неполной таблицы
// – группы известных строк, суммы неизвестны, таблица неполная. Строка «может быть» влияет только на группы, с
// которыми может совпасть по известным колонкам группировки: их суммы неизвестны; не совпадает ни с одной – своя
// группа «может быть» (одна строка – её значения, несколько – суммы неизвестны).
func (e *Engine) VtGroup(vt, rows *base.Coll, rb *base.Body, v []base.Value, st *base.State) {
	var g []string
	if s, ok := callsArg(v, 0, nil).(string); ok {
		g = e.VtCols(vt, s, st)
	}
	s := []string{}
	if x, ok := callsArg(v, 1, nil).(string); ok {
		s = e.VtCols(vt, x, st)
	}
	if v0, ok := callsArg(v, 0, nil).(string); ok && e.Track {
		by := []any{}
		for _, c := range strings.Split(v0, ",") {
			if c = py.Strip(c); c != "" {
				by = append(by, c)
			}
		}
		e.pressLog("groups", NewDict("by", by, "rows", len(callsList(st.R(rows))), "known", g != nil))
	}
	if g == nil || s == nil {
		e.VtUnknown(rows, st)
		return
	}
	keep := append([]string{}, g...)
	for _, c := range s {
		if !callsStrIn(g, c) {
			keep = append(keep, c)
		}
	}
	// ключи групп – кортежи значений с равенством словаря Python (KeyOf)
	type group struct {
		vals map[string]base.Value
	}
	groups := map[any]*group{}
	var order []base.Tuple
	maybeG, spoiled := map[any]bool{}, map[any]bool{}
	same := func(ka, kb []base.Value) base.Value {
		res := make([]base.Value, 0, len(ka))
		for i := range ka {
			if i < len(kb) {
				res = append(res, e.Rt().Eq1C(ka[i], kb[i]))
			}
		}
		return callsAnyAll(res, false, true)
	}
	accOf := func(r base.Value) map[string]base.Value {
		acc := map[string]base.Value{}
		for _, c := range keep {
			acc[c] = e.Member(r, c, c, st)
		}
		return acc
	}
	for _, r := range callsRowsCopy(rb) {
		vals := make([]base.Value, len(g))
		for i, c := range g {
			vals[i] = e.Member(r, c, c, st)
		}
		rm := base.VtMaybe(r, st)
		if !rm {
			for _, x := range vals {
				if !base.GroupKey(x) {
					e.VtUnknown(rows, st)
					return
				}
			}
		}
		var hit base.Tuple
		hasHit := false
		for _, k := range order {
			if same(k, vals) == true {
				hit, hasHit = k, true
				break
			}
		}
		var maybeHits []base.Tuple
		for _, k := range order {
			if same(k, vals) == base.U {
				maybeHits = append(maybeHits, k)
			}
		}
		if rm || len(maybeHits) > 0 {
			for _, k := range maybeHits {
				spoiled[base.KeyOf(k)] = true // в группу может попасть или не попасть: суммы неизвестны
			}
			if hasHit {
				spoiled[base.KeyOf(hit)] = true
			}
			if !hasHit && len(maybeHits) == 0 {
				k := base.Tuple(vals)
				groups[base.KeyOf(k)] = &group{accOf(r)}
				order = append(order, k)
				maybeG[base.KeyOf(k)] = true
			} else if !hasHit && !rm {
				e.VtUnknown(rows, st) // точная строка с неизвестной колонкой группировки
				return
			}
			continue
		}
		if !hasHit {
			k := base.Tuple(vals)
			groups[base.KeyOf(k)] = &group{accOf(r)}
			order = append(order, k)
		} else {
			acc := groups[base.KeyOf(hit)].vals
			for _, c := range s {
				a, x := acc[c], e.Member(r, c, c, st)
				if base.Num(a) && base.Num(x) {
					acc[c] = base.Norm(e.extDecAdd(a, x))
				} else {
					acc[c] = base.U
				}
			}
		}
	}
	// (base.Ext) табличная часть объекта: колонки – её реквизиты и не удаляются, значения колонок вне обоих списков
	// очищаются (пустое значение типа), строки перенумеровываются. ERP 2.6, отчёт комитенту: виды запасов после
	// перезаполнения сворачиваются без ИдентификаторСтроки, у 1С он пуст и ЗаполнитьИдентификаторыДокумента даёт новый,
	// а у порта колонки не стало – идентификатор неизвестен, и в три регистра шла пустая строка
	ts := base.Ext && callsHas(st.R(vt), "\x00ts")
	var cleared []base.Value
	if ts {
		for _, c := range callsList(st.R(base.PropC(vt, "колонки", st))) {
			if !callsColIn(c, keep, true, st) {
				cleared = append(cleared, c)
			}
		}
	} else {
		cb := st.W(base.PropC(vt, "колонки", st))
		var kept []base.Value
		for _, c := range callsList(cb) {
			if callsColIn(c, keep, true, st) {
				kept = append(kept, c)
			}
		}
		cb.D = &base.List{V: kept}
		if kept == nil {
			cb.D = &base.List{V: []base.Value{}}
		}
	}
	nw := []base.Value{}
	for _, key := range order {
		kk := base.KeyOf(key)
		nr := e.Rt().NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt)), 0, false)
		for _, c := range keep {
			col := base.VtColumn(vt, c, st)
			var x base.Value
			if (rb.Partial != 0 || spoiled[kk]) && callsStrIn(s, c) && !callsStrIn(g, c) {
				// у неполной таблицы неизвестные строки могут попасть в группу: суммы неизвестны
				x = base.U
			} else {
				x = groups[kk].vals[c]
			}
			name := c
			if col != nil {
				name, _ = base.Prop(col, "имя", base.U, st).(string)
			}
			nr.B.P().Set(c, base.E(name, x))
		}
		for _, c := range cleared {
			if n, ok := base.Prop(c, "имя", base.U, st).(string); ok {
				nr.B.P().Set(e.Rt().LowerKey(n), base.E(n, e.Rt().Default(base.Prop(c, "типзначения", base.U, st))))
			}
		}
		if maybeG[kk] {
			nr.B.P().Set("\x00maybe", base.H(true))
		}
		nw = append(nw, nr)
	}
	b := st.W(rows)
	b.D, b.Partial = &base.List{V: nw}, rb.Partial
	if ts {
		e.TsRenumber(vt, st)
	}
}

// VtUnknown – vt_unknown: Строки таблицы значений неизвестны (порядок или состав не вычислен).
func (e *Engine) VtUnknown(rows *base.Coll, st *base.State) {
	b := st.W(rows)
	b.D, b.Partial = &base.List{}, 1
}
