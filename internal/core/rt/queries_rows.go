// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/queries.py: запрос по известным строкам (q_rows_exec ... q_cast)
package rt

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qEnv – строка соединения: {псевдоним: строка источника | nil – строка без пары (None)}.
type qEnv = *py.Dict[string, any]

// qRows – строки источника: ([(колонка в нижнем регистре, имя)], [строка]); строка – *py.Dict[string, base.Value]
// (dict), *base.LazyRow, *base.ObjRow; nil – неизвестны (None).
type qRows struct {
	Cols [][2]string
	Rows []any
}

// qGrp – строки группы (агрегатные функции); nil – None.
type qGrp struct{ envs []qEnv }

// qPartCut – q_part_cut: строки части – сколько дал первый источник (First; nil – None), отсекло ли ГДЕ все строки.
type qPartCut struct {
	First *int
	Where bool
}

// qOuter – (строка, источники) внешнего запроса у вложенного запроса в условии.
type qOuter struct {
	env   qEnv
	scope []base.QScope
}

// qGot – источник части и его строки (srcs у q_part_rows).
type qGot struct {
	s   QSrc
	got *qRows
}

// qGet – row.get(key, default).
func qGet(row any, key string, def base.Value) base.Value {
	switch r := row.(type) {
	case *py.Dict[string, base.Value]:
		if v, ok := r.Get(key); ok {
			return v
		}
	case *base.LazyRow:
		return r.Get(key, def)
	case *base.ObjRow:
		return r.Get(key, def)
	}
	return def
}

// qHas – key in row (у ленивых строк – только вычисленные поля).
func qHas(row any, key string) bool {
	switch r := row.(type) {
	case *py.Dict[string, base.Value]:
		return r.Has(key)
	case *base.LazyRow:
		return r.D.Has(key)
	case *base.ObjRow:
		return r.D.Has(key)
	}
	return false
}

// qRowVals – row.values(); не строка (isinstance(row, dict) ложно) – nil.
func qRowVals(row any) []base.Value {
	switch r := row.(type) {
	case *py.Dict[string, base.Value]:
		return r.Values()
	case *base.LazyRow:
		return r.D.Values()
	case *base.ObjRow:
		return r.D.Values()
	}
	return nil
}

// qTry – f(); _NotKnown – пойман (результат), прочее – дальше.
func qTry(f func()) (nk *base.NotKnown) {
	defer func() {
		if r := recover(); r != nil {
			if x, ok := r.(*base.NotKnown); ok {
				nk = x
				return
			}
			panic(r)
		}
	}()
	f()
	return nil
}

// qIsBool – v is b.
func qIsBool(v base.Value, b bool) bool {
	x, ok := v.(bool)
	return ok && x == b
}

// qRowsExec – q_rows_exec: запрос по известным строкам (dcs.select) → (колонки ((колонка, имя, типы | None), ...) – имена
// и типы из QueryTypes (bcols), у «*» – колонки источника, записи ((значения, None), ...)); источник или условие
// неизвестны – _NotKnown. ОБЪЕДИНИТЬ без ВСЕ – без повторов; УПОРЯДОЧИТЬ ПО у объединения – по колонкам результата.
func (e *Engine) qRowsExec(sel QQuery, bcols dcs.Cols, params *py.Dict[string, base.Value], st *base.State) *QKnown {
	prev := e.qSt
	e.qSt = st // q_attr: реквизиты проводимого документа – данные пути
	defer func() { e.qSt = prev }()
	single := len(sel.Parts) == 1
	var names []string
	var out [][]base.Value
	partial := false
	cuts := &[]*qPartCut{} // по частям: q_part_cut
	e.qLastExecCut = cuts
	for i, part := range sel.Parts {
		var order []QOrder
		if single {
			order = sel.Order
		}
		pnames, prows := e.qPart(part, params, st, order, nil)
		*cuts = append(*cuts, e.qLastPartCut)
		partial = partial || e.QLastPartPartial
		if i == 0 {
			names, out = pnames, prows
			continue
		}
		if len(pnames) != len(names) {
			panic(&base.NotKnown{})
		}
		out = append(slices.Clip(out), prows...)
		if !sel.Unions[i-1] {
			out = base.QDistinct(out)
		}
	}
	if !single && len(sel.Order) > 0 {
		out = base.QOrderOut(out, names, sel.Order)
	}
	cols := base.Tuple{}
	if bcols.Len() == len(names) && !bcols.Has("*") {
		for _, c := range bcols.Values() {
			var types base.Value
			if len(c.Types) > 0 {
				types = qStrTuple(c.Types)
			}
			cols = append(cols, base.Tuple{py.Lower(c.Name), c.Name, types})
		}
	} else {
		for _, n := range names {
			cols = append(cols, base.Tuple{py.Lower(n), n, nil})
		}
	}
	if partial && !single && slices.Contains(sel.Unions, false) {
		panic(&base.NotKnown{}) // ОБЪЕДИНИТЬ без ВСЕ: повторы с неизвестными строками не убрать
	}
	e.QLastExecPartial = partial
	recs := make(base.Tuple, len(out))
	for i, vals := range out {
		recs[i] = base.Tuple{base.Tuple(vals), nil}
	}
	return &QKnown{Cols: cols, Recs: recs}
}

// qStrTuple – tuple(строки).
func qStrTuple(xs []string) base.Tuple {
	t := make(base.Tuple, len(xs))
	for i, s := range xs {
		t[i] = s
	}
	return t
}

// qPart – q_part: часть объединения по известным строкам → (имена колонок, [значения колонок строки]): источники и
// соединения (q_from), ГДЕ, СГРУППИРОВАТЬ ПО с агрегатами и ИМЕЮЩИЕ, колонки, РАЗЛИЧНЫЕ, УПОРЯДОЧИТЬ ПО (запрос из
// одной части), ПЕРВЫЕ. outer – (строка, источники) внешнего запроса у вложенного запроса в условии («В (ВЫБРАТЬ
// ...)»): его поля видны вложенному.
func (e *Engine) qPart(part QPart, params *py.Dict[string, base.Value], st *base.State, order []QOrder,
	outer *qOuter) ([]string, [][]base.Value) {
	saved := e.QPartPartial
	e.QPartPartial = false
	// строки части: сколько дал первый источник, отсекло ли ГДЕ все строки (q_early, ГДЕ целиком) – пустой результат
	// решили данные документа (mov_empty_by_data)
	savedCut := e.qPartCut
	e.qPartCut = &qPartCut{}
	// «Сформировать» (dcsCompose): воронка части верхнего уровня – сколько строк после соединений, каждой части ГДЕ,
	// группировки, ИМЕЮЩИЕ, и строки источников каждой строки результата; вложенные запросы условий – нет
	fun := e.qFunnel
	if fun != nil && (outer != nil || fun.busy) {
		fun = nil
	}
	if fun != nil {
		fun.busy = true
	}
	defer func() {
		if fun != nil {
			fun.busy = false
		}
		e.QLastPartPartial, e.QPartPartial = e.QPartPartial, saved
		e.qLastPartCut, e.qPartCut = e.qPartCut, savedCut
	}()
	return e.qPartRows(part, params, st, order, outer, fun)
}

// qFunnel – q_funnel: воронка «Сформировать» (dcsCompose): части верхнего уровня запроса набора; busy – часть
// исполняется (вложенный запрос условия – не в воронку).
type qFunnel struct {
	busy  bool
	parts []*qFunnelPart
}

// qFunnelPart – часть воронки: строк после соединений (from), после каждой части ГДЕ (where; nil – не вычислить),
// групп (groups; hasGroups – группировали), строк после ИМЕЮЩИЕ (having; nil – не группировали), колонки и строки
// результата со строками источников (rows; done – часть дошла до конца).
type qFunnelPart struct {
	from      int
	where     []*int
	groups    int
	hasGroups bool
	cols      []string
	having    *int
	rows      []qFunnelRow
	done      bool
}

// qFunnelRow – строка результата части: значения колонок и строки источников (группа – все её строки).
type qFunnelRow struct {
	vals []base.Value
	envs []qEnv
}

// qItem – колонка части: имя и выражение.
type qItem struct {
	name string
	x    base.Tuple
}

// qOut – строка части: значения колонок, строка соединения, группа.
type qOut struct {
	vals []base.Value
	env  qEnv
	grp  *qGrp
}

// qPartRows – q_part_rows: часть объединения по строкам; неполный источник (известные строки и, может быть, ещё –
// строки самого документа, которые код мог добавить, mov_own_rows) – только построчно: без группировок, агрегатов,
// РАЗЛИЧНЫЕ и ПЕРВЫЕ (результат – известные строки и пометка q_part_partial), иначе неизвестно. fun – воронка
// «Сформировать» (qPart): части ГДЕ проверяются после всех соединений, счёт строк – в неё.
func (e *Engine) qPartRows(part QPart, params *py.Dict[string, base.Value], st *base.State, order []QOrder,
	outer *qOuter, fun *qFunnel) ([]string, [][]base.Value) {
	var srcs []qGot
	var scope []base.QScope
	var envs []qEnv
	if outer != nil {
		scope = slices.Clone(outer.scope)
		envs = []qEnv{outer.env.Copy()}
	} else {
		envs = []qEnv{py.NewDict[string, any]()}
	}
	// части ГДЕ отсекают строки, как только соединены их источники (кроме ПРАВОГО и ПОЛНОГО соединения: там строки
	// другой стороны появляются позже)
	var early []base.Tuple
	if fun == nil && !slices.ContainsFunc(base.QFlat(part.From), func(x *base.QSrc) bool {
		return x.Join == "right" || x.Join == "full"
	}) {
		early = base.QConj(part.Where)
	}
	if e.qStaticFalse(part, params, st) {
		// ГДЕ без полей источников ложно: строк нет, записи источников не нужны
		for _, x := range base.QFlat(part.From) {
			srcs = append(srcs, qGot{x, nil})
			scope = append(scope, base.QScope{Alias: x.Alias, Cols: map[string]bool{}})
		}
		envs = []qEnv{}
	} else {
		envs = e.qFrom(part.From, part, params, st, envs, &scope, &srcs, early, nil)
	}
	var rec *qFunnelPart
	if fun != nil {
		rec = &qFunnelPart{from: len(envs)}
		rec.where = e.qFunnelWhere(part, envs, scope, params, st)
		fun.parts = append(fun.parts, rec)
	}
	if part.Where != nil {
		kept := []qEnv{}
		for _, en := range envs {
			if e.qTrue(part.Where, en, scope, params, st, nil) {
				kept = append(kept, en)
			}
		}
		if len(envs) > 0 && len(kept) == 0 {
			e.qPartCut.Where = true
		}
		envs = kept
	}
	var items []qItem
	for _, c := range part.Cols {
		if c[0] == "star" {
			for _, sg := range srcs {
				if c[1] == nil || sg.s.Alias == c[1] {
					var cols [][2]string
					if sg.got != nil {
						cols = sg.got.Cols
					} else if cols = e.extStarCols(sg.s); cols == nil || len(envs) > 0 {
						// (base.Ext) строк нет – колонки по метаданным: ext_star_cols.go
						panic(&base.NotKnown{}) // колонки таблицы базы неизвестны
					}
					for _, col := range cols {
						items = append(items, qItem{col[1], base.Tuple{"path", base.Tuple{sg.s.Alias, col[0]}}})
					}
				}
			}
			continue
		}
		x := c[2].(base.Tuple)
		name, _ := c[1].(string)
		if name == "" {
			if x[0] == "path" {
				p := x[1].(base.Tuple)
				name = p[len(p)-1].(string)
			} else {
				name = "Поле" + strconv.Itoa(len(items)+1)
			}
		}
		items = append(items, qItem{name, x})
	}
	rt := e.Rt()
	grouped := part.Group != nil || part.Having != nil ||
		slices.ContainsFunc(items, func(it qItem) bool { return rt.QHasAgg(it.x) })
	if e.QPartPartial && (grouped || part.Distinct || part.Top != nil) {
		panic(&base.NotKnown{})
	}
	type rowG struct {
		env  qEnv
		grp  *qGrp
		gset *[]base.Tuple // группирующий набор строки (ГРУППИРУЮЩИЕ НАБОРЫ); nil – None
	}
	var rows []rowG
	if grouped {
		type group struct {
			key  []any
			envs []qEnv
		}
		// ГРУППИРУЮЩИЕ НАБОРЫ – группировка по каждому набору подряд (поля вне набора – NULL, СГРУППИРОВАНОПО – входит
		// ли поле в набор строки); обычная группировка – один набор
		sets := part.GroupSets
		if sets == nil {
			sets = [][]base.Tuple{part.Group}
		}
		for _, gs := range sets {
			var gset *[]base.Tuple
			if part.GroupSets != nil {
				gset = &gs
			}
			var groups []*group
			for _, en := range envs {
				key := make([]any, len(gs))
				for i, g := range gs {
					key[i] = base.QKey(e.qEval(g, en, scope, params, st, nil))
				}
				i := slices.IndexFunc(groups, func(g *group) bool { return slices.Equal(g.key, key) })
				if i < 0 {
					groups = append(groups, &group{key: key})
					i = len(groups) - 1
				}
				groups[i].envs = append(groups[i].envs, en)
			}
			if len(gs) == 0 && len(groups) == 0 {
				groups = append(groups, &group{}) // агрегаты без группировки по пустому набору – одна строка
			}
			if rec != nil {
				rec.groups += len(groups)
				rec.hasGroups = true
			}
			for _, g := range groups {
				var e0 qEnv
				if len(g.envs) > 0 {
					e0 = g.envs[0]
				} else {
					e0 = py.NewDict[string, any]()
					for _, s := range scope {
						e0.Set(s.Alias, nil)
					}
				}
				grp := &qGrp{g.envs}
				ok := func() bool {
					e.qGset = gset
					defer func() { e.qGset = nil }()
					return part.Having == nil || e.qTrue(part.Having, e0, scope, params, st, grp)
				}()
				if ok {
					rows = append(rows, rowG{e0, grp, gset})
				}
			}
		}
	} else {
		for _, en := range envs {
			rows = append(rows, rowG{en, nil, nil})
		}
	}
	// АВТОНОМЕРЗАПИСИ() – номер записи результата по порядку (уникальный, как у платформы)
	out := make([]qOut, 0, len(rows))
	func() {
		savedNum := e.qAutonum
		e.qAutonum = new(int64)
		defer func() { e.qAutonum, e.qGset = savedNum, nil }()
		for _, r := range rows {
			vals := make([]base.Value, len(items))
			e.qGset = r.gset
			for i, it := range items {
				if r.gset != nil && !rt.QHasAgg(it.x) && !slices.ContainsFunc(*r.gset, func(g base.Tuple) bool {
					return base.TreeEq(g, it.x)
				}) && !qGfn(it.x) && len(base.QPaths(it.x)) > 0 {
					vals[i] = base.NULL
				} else {
					vals[i] = e.qEval(it.x, r.env, scope, params, st, r.grp)
				}
			}
			out = append(out, qOut{vals, r.env, r.grp})
		}
	}()
	if part.Distinct {
		var seen [][]any
		var uniq []qOut
		for _, it := range out {
			k := make([]any, len(it.vals))
			for i, v := range it.vals {
				k[i] = base.QKey(v)
			}
			if !slices.ContainsFunc(seen, func(s []any) bool { return slices.Equal(s, k) }) {
				seen = append(seen, k)
				uniq = append(uniq, it)
			}
		}
		out = uniq
	}
	if len(order) > 0 {
		lows := make([]string, len(items))
		for i, it := range items {
			lows[i] = py.Lower(it.name)
		}
		keyOf := func(it qOut, node base.Tuple) base.Value {
			if node[0] == "path" {
				if p := node[1].(base.Tuple); len(p) == 1 {
					if j := slices.Index(lows, py.Lower(p[0].(string))); j >= 0 {
						return it.vals[j]
					}
				}
			}
			return e.qEval(node, it.env, scope, params, st, it.grp)
		}
		keys := make([][]base.QSortKey, len(out))
		for i, it := range out {
			keys[i] = make([]base.QSortKey, len(order))
			for j, o := range order {
				keys[i][j] = base.QSortKeyOf(keyOf(it, o.E))
			}
		}
		idx := make([]int, len(out))
		for i := range idx {
			idx[i] = i
		}
		for j := len(order) - 1; j >= 0; j-- {
			desc := order[j].Desc
			slices.SortStableFunc(idx, func(a, b int) int {
				x, y := keys[a][j], keys[b][j]
				if desc {
					x, y = y, x
				}
				if x.Less(y) {
					return -1
				}
				if y.Less(x) {
					return 1
				}
				return 0
			})
		}
		sorted := make([]qOut, len(out))
		for k, i := range idx {
			sorted[k] = out[i]
		}
		out = sorted
	}
	if part.Top != nil {
		if n, ok := part.Top.(int64); ok && int(n) < len(out) {
			out = out[:n]
		}
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.name
	}
	if rec != nil {
		rec.cols, rec.done = names, true
		if grouped {
			n := len(rows)
			rec.having = &n
		}
		for _, it := range out {
			envs := []qEnv{it.env}
			if it.grp != nil {
				envs = it.grp.envs
			}
			rec.rows = append(rec.rows, qFunnelRow{it.vals, envs})
		}
	}
	vals := make([][]base.Value, len(out))
	for i, it := range out {
		vals[i] = it.vals
	}
	return names, vals
}

// qFunnelWhere – q_funnel_where: воронка «Сформировать»: сколько строк остаётся после каждой части «И» условия ГДЕ по
// порядку → [число | nil – часть не вычислить: дальше неизвестно]. Сам отбор строк – ГДЕ целиком (qPartRows), как
// всегда.
func (e *Engine) qFunnelWhere(part QPart, envs []qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State) []*int {
	out := []*int{}
	if part.Where == nil {
		return out
	}
	conj := base.QConj(part.Where)
	left := slices.Clone(envs)
	for _, c := range conj {
		ok := func() (ok bool) {
			defer func() {
				if r := recover(); r != nil {
					if _, nk := r.(*base.NotKnown); !nk {
						panic(r)
					}
					ok = false
				}
			}()
			kept := []qEnv{}
			for _, en := range left {
				if e.qTrue(c, en, scope, params, st, nil) {
					kept = append(kept, en)
				}
			}
			left = kept
			return true
		}()
		if !ok {
			for len(out) < len(conj) {
				out = append(out, nil)
			}
			return out
		}
		n := len(left)
		out = append(out, &n)
	}
	return out
}

// qFrom – q_from: источники части запроса по строкам по порядку → соединённые строки ({псевдоним: строка});
// вложенное соединение – группа своих источников, соединённая со строками своим условием (q_join_group). early –
// части ГДЕ: строка, на которой часть не выполнена, дальше не соединяется (q_early); look – строки внешнего
// соединения (из них – значения привязки записей объектов вложенного, q_anchors).
func (e *Engine) qFrom(sources []*base.QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State,
	envs []qEnv, scope *[]base.QScope, srcs *[]qGot, early []base.Tuple, look [][]qEnv) []qEnv {
	for j, s := range sources {
		prev := make([]string, len(*scope))
		for i, x := range *scope {
			prev[i] = x.Alias
		}
		if j > 0 && len(envs) == 0 && (s.Join == "left" || s.Join == "inner" || s.Join == "cross") {
			// известная сторона пуста: соединение пусто при любых записях источника – они не нужны
			for _, x := range base.QFlat([]*base.QSrc{s}) {
				*srcs = append(*srcs, qGot{x, nil})
				*scope = append(*scope, base.QScope{Alias: x.Alias, Cols: map[string]bool{}})
			}
			continue
		}
		views := append([][]qEnv{envs}, look...)
		if s.Kind == "nest" {
			var inner []base.QScope
			got := e.qFrom(s.From, part, params, st, []qEnv{py.NewDict[string, any]()}, &inner, srcs, nil, views)
			*scope = append(*scope, inner...)
			names := make([]string, len(inner))
			for i, x := range inner {
				names[i] = x.Alias
			}
			envs = e.qJoinGroup(envs, got, s, prev, names, *scope, params, st)
		} else {
			e.QSrcPartial = false
			got := e.qSrc(s, params, st, part, views)
			var one *meta.Meta
			if got == nil && e.BaseNew {
				one = e.qLeftOne(s)
			}
			if one != nil {
				// база с историей: записи регистра неизвестны, а записей на строку не больше одной (q_left_one) –
				// строки те же, по одной, поля регистра неизвестны (строка без колонок: q_path – U)
				cols := qInfoCols(one)
				*srcs = append(*srcs, qGot{s, &qRows{cols, []any{}}})
				cm := map[string]bool{}
				for _, c := range cols {
					cm[c[0]] = true
				}
				*scope = append(*scope, base.QScope{Alias: s.Alias, Cols: cm})
				next := make([]qEnv, len(envs))
				for i, en := range envs {
					x := en.Copy()
					x.Set(s.Alias, py.NewDict[string, base.Value]())
					next[i] = x
				}
				envs = next
				if len(early) > 0 {
					envs = e.qEarly(envs, early, *scope, params, st)
				}
				continue
			}
			if got == nil {
				panic(&base.NotKnown{What: "записи источника " + s.Alias + " неизвестны"})
			}
			if e.QSrcPartial {
				if j > 0 || s.Join != "" {
					panic(&base.NotKnown{}) // неполный источник – только первый: соединение с ним неизвестно
				}
				e.QPartPartial = true
			}
			*srcs = append(*srcs, qGot{s, got})
			cols := map[string]bool{}
			for _, c := range got.Cols {
				cols[c[0]] = true
			}
			*scope = append(*scope, base.QScope{Alias: s.Alias, Cols: cols})
			if j == 0 && len(look) == 0 && e.qPartCut != nil {
				n := len(got.Rows)
				e.qPartCut.First = &n
			}
			envs = e.qJoin(envs, s, got.Rows, prev, *scope, params, st)
		}
		if len(early) > 0 {
			envs = e.qEarly(envs, early, *scope, params, st)
		}
	}
	return envs
}

// qEarly – q_early: части условия ГДЕ, все источники которых уже соединены: строка, на которой часть не выполнена
// (Ложь, NULL), дальше не соединяется; неизвестно – решит условие целиком (q_part).
func (e *Engine) qEarly(envs []qEnv, conds []base.Tuple, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State) []qEnv {
	have := map[string]bool{}
	for _, s := range scope {
		have[s.Alias] = true
	}
	var ready []base.Tuple
	for _, c := range conds {
		if r, ok := base.QRefs(c, scope); ok {
			sub := true
			for a := range r {
				if !have[a] {
					sub = false
					break
				}
			}
			if sub {
				ready = append(ready, c)
			}
		}
	}
	if len(ready) == 0 {
		return envs
	}
	out := []qEnv{}
	for _, en := range envs {
		keep := true
		for _, c := range ready {
			v := e.qEval(c, en, scope, params, st, nil)
			if qIsBool(v, false) || v == base.NULL {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, en)
		}
	}
	if len(envs) > 0 && len(out) == 0 && e.qPartCut != nil {
		e.qPartCut.Where = true
	}
	return out
}

// qMerge – {**a, **b}.
func qMerge(a, b qEnv) qEnv {
	out := a.Copy()
	for k, v := range b.All() {
		out.Set(k, v)
	}
	return out
}

// qNones – {x: None for x in names}.
func qNones(names []string) qEnv {
	out := py.NewDict[string, any]()
	for _, n := range names {
		out.Set(n, nil)
	}
	return out
}

// qJoinGroup – q_join_group: соединение строк envs со строками вложенного соединения inner ({псевдоним: строка} его
// источников) по условию ПО группы: как q_join, строка без пары – NULL у всех источников группы (names).
func (e *Engine) qJoinGroup(envs, inner []qEnv, s QSrc, prev, names []string, scope []base.QScope,
	params *py.Dict[string, base.Value], st *base.State) []qEnv {
	kind := s.Join
	out := []qEnv{}
	if kind == "" || kind == "cross" {
		for _, en := range envs {
			for _, g := range inner {
				out = append(out, qMerge(en, g))
			}
		}
		return out
	}
	used := map[int]bool{}
	for _, en := range envs {
		hit := false
		for j, g := range inner {
			env := qMerge(en, g)
			if e.qTrue(s.On, env, scope, params, st, nil) {
				out = append(out, env)
				used[j] = true
				hit = true
			}
		}
		if !hit && (kind == "left" || kind == "full") {
			out = append(out, qMerge(en, qNones(names)))
		}
	}
	if kind == "right" || kind == "full" {
		for j, g := range inner {
			if !used[j] {
				out = append(out, qMerge(qNones(prev), g))
			}
		}
	}
	return out
}

// qJoin – q_join: соединение собранных строк envs ({псевдоним: строка | None – строка без пары}) со строками
// источника s: первый и через запятую – все пары, ВНУТРЕННЕЕ – пары с условием ПО, ЛЕВОЕ – ещё строки без пары (поля
// источника – NULL), ПРАВОЕ и ПОЛНОЕ – так же со стороны источника (prev – псевдонимы до него).
func (e *Engine) qJoin(envs []qEnv, s QSrc, rows []any, prev []string, scope []base.QScope,
	params *py.Dict[string, base.Value], st *base.State) []qEnv {
	a, kind := s.Alias, s.Join
	with := func(en qEnv, r any) qEnv {
		out := en.Copy()
		out.Set(a, r)
		return out
	}
	out := []qEnv{}
	if kind == "" || kind == "cross" {
		for _, en := range envs {
			for _, r := range rows {
				out = append(out, with(en, r))
			}
		}
		return out
	}
	used := map[int]bool{}
	for _, en := range envs {
		hit := false
		for j, r := range rows {
			env := with(en, r)
			if e.qTrue(s.On, env, scope, params, st, nil) {
				out = append(out, env)
				used[j] = true
				hit = true
			}
		}
		if !hit && (kind == "left" || kind == "full") {
			out = append(out, with(en, nil))
		}
	}
	if kind == "right" || kind == "full" {
		for j, r := range rows {
			if !used[j] {
				out = append(out, with(qNones(prev), r))
			}
		}
	}
	return out
}

// qTrue – q_true: условие запроса выполнено: Истина – да, Ложь и NULL (сравнение с NULL) – нет, неизвестно –
// _NotKnown (неизвестное ничего не решает: запрос не по строкам).
func (e *Engine) qTrue(cond base.Tuple, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State, grp *qGrp) bool {
	v := e.qEval(cond, env, scope, params, st, grp)
	if qIsBool(v, true) {
		return true
	}
	if qIsBool(v, false) || v == base.NULL {
		return false
	}
	panic(&base.NotKnown{What: "условие неизвестно"})
}

// qEval – q_eval: выражение запроса (dcs.select) над строкой env по правилам языка запросов: сравнение с NULL – NULL
// (условие не выполнено), логика трёхзначная, неизвестное – U; функции – как у встроенного языка (q_fn); grp –
// строки группы (агрегатные функции).
func (e *Engine) qEval(x base.Tuple, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State, grp *qGrp) base.Value {
	ev := func(y base.Value) base.Value { return e.qEval(y.(base.Tuple), env, scope, params, st, grp) }
	// items – значения списка «В (...)»: коллекция – её элементы (q_list)
	items := func(xs base.Tuple) []base.Value {
		var vals []base.Value
		for _, it := range xs {
			v := ev(it)
			if c, ok := v.(*base.Coll); ok {
				vals = append(vals, e.QList(c, st)...)
			} else {
				vals = append(vals, v)
			}
		}
		return vals
	}
	// anyOf – True, если есть True; U, если есть U; NULL, если a – NULL или есть NULL; иначе False
	anyOf := func(a base.Value, res []base.Value) base.Value {
		if slices.ContainsFunc(res, func(y base.Value) bool { return qIsBool(y, true) }) {
			return true
		}
		if slices.Contains(res, base.Value(base.U)) {
			return base.U
		}
		if a == base.NULL || slices.Contains(res, base.Value(base.NULL)) {
			return base.NULL
		}
		return false
	}
	neg := func(r base.Value, n base.Value) base.Value {
		if n.(bool) {
			return base.QNot(r)
		}
		return r
	}
	switch x[0] {
	case "lit":
		return e.qLit(x[1].(base.Tuple))
	case "par":
		if v, ok := params.Get(x[1].(string)); ok {
			return v
		}
		return base.U
	case "tsel":
		// вложенная выборка табличной части: у объекта «пустой базы» (q_assumed_objs) строк нет – пустой результат
		// запроса с этими колонками, как у 1С; у других источников – неизвестно
		path := x[1].(base.Tuple)
		var row any
		if len(path) > 0 {
			row, _ = env.Get(py.Lower(path[0].(string)))
		}
		if row != nil && qHas(row, "\x00obj") && len(path) == 2 {
			var cols base.Tuple
			for n, c := range x[2].(base.QCols) {
				if c[0] != "col" {
					continue
				}
				name, _ := c[1].(string)
				if name == "" {
					if ce := c[2].(base.Tuple); ce[0] == "path" {
						p := ce[1].(base.Tuple)
						name = p[len(p)-1].(string)
					} else {
						name = "Поле" + strconv.Itoa(n+1)
					}
				}
				cols = append(cols, base.Tuple{py.Lower(name), name, nil})
			}
			if cols == nil {
				cols = base.Tuple{}
			}
			return e.Rt().NewColl("p:qres", base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(base.Tuple{}),
				"\x00totals", base.H(base.Tuple{})), 0, false)
		}
		return base.U
	case "path":
		return e.qPath(x[1].(base.Tuple), env, scope)
	case "and", "or":
		stop := x[0] == "or"
		a := ev(x[1])
		if qIsBool(a, stop) {
			return stop
		}
		b := ev(x[2])
		if qIsBool(b, stop) {
			return stop
		}
		_, ab := a.(bool)
		_, bb := b.(bool)
		if !(ab || a == base.NULL) || !(bb || b == base.NULL) {
			return base.U
		}
		if a == base.NULL || b == base.NULL {
			return base.NULL
		}
		return !stop
	case "not":
		return base.QNot(ev(x[1]))
	case "cmp":
		return e.qCmp(x[1].(string), ev(x[2]), ev(x[3]))
	case "op":
		a, b := ev(x[2]), ev(x[3])
		if a == base.U || b == base.U {
			return base.U
		}
		if a == base.NULL || b == base.NULL {
			return base.NULL
		}
		if sa, ok := a.(string); ok && x[1] == "+" {
			if sb, ok := b.(string); ok {
				return sa + sb
			}
		}
		if base.Num(a) && base.Num(b) {
			return e.Binop(x[1].(string), a, b)
		}
		return base.U
	case "neg":
		v := ev(x[1])
		if v == base.NULL {
			return v
		}
		if base.Num(v) {
			return base.Neg(v)
		}
		return base.U
	case "in":
		a := ev(x[1])
		vals := items(x[2].(base.Tuple))
		if a == base.U {
			return base.U
		}
		res := make([]base.Value, len(vals))
		for i, v := range vals {
			res[i] = e.qCmp("=", a, v)
		}
		return neg(anyOf(a, res), x[3])
	case "inh":
		// «x В ИЕРАРХИИ (...)»: x – одно из значений (Истина) или подчинённый ему элемент того же объекта (иерархию
		// записей пример не знает – неизвестно); значение другого типа – Ложь
		a := ev(x[1])
		vals := items(x[2].(base.Tuple))
		if a == base.U || a == base.NULL {
			return a
		}
		rt := e.Rt()
		res := make([]base.Value, len(vals))
		for i, v := range vals {
			res[i] = rt.Eq1C(a, v)
		}
		var r base.Value = base.U
		if slices.ContainsFunc(res, func(y base.Value) bool { return qIsBool(y, true) }) {
			r = true
		} else {
			all := true
			for i, y := range res {
				ra, aok := a.(*base.Ref)
				rv, vok := vals[i].(*base.Ref)
				if !qIsBool(y, false) || aok && vok && ra.Type == rv.Type {
					all = false
					break
				}
			}
			if all {
				r = false
			}
		}
		return neg(r, x[3])
	case "between":
		a := ev(x[1])
		lo, hi := ev(x[2]), ev(x[3])
		return neg(base.QAnd(e.qCmp(">=", a, lo), e.qCmp("<=", a, hi)), x[4])
	case "isnull":
		v := ev(x[1])
		if v == base.U {
			return base.U
		}
		if x[2].(bool) {
			return v != base.NULL
		}
		return v == base.NULL
	case "refs":
		v := ev(x[1])
		bits := strings.Split(x[2].(string), ".")
		kind := dcs.SrcKind(py.Lower(bits[0]))
		pref, isRef := base.KindRef.Get(kind)
		if v == base.U || len(bits) != 2 || !isRef {
			return base.U
		}
		r, ok := v.(*base.Ref)
		return ok && r.Type == pref+"."+py.Lower(bits[1])
	case "like":
		return e.qLike(x, env, scope, params, st, grp)
	case "case":
		var subj base.Value
		if x[1] != nil {
			subj = ev(x[1])
		}
		arms := x[2].(base.Tuple)
		log := e.qCaseLog // нажатия аналитика: какая ветвь по строкам (provenance)
		hit := func(i int) {
			k := &x[0]
			h, ok := log[k]
			if !ok {
				h = make([]int, len(arms)+2)
				log[k] = h
			}
			h[(i+len(h))%len(h)]++
		}
		for i, arm := range arms {
			cv := ev(arm.(base.Tuple)[0])
			cond := cv
			if x[1] != nil {
				cond = e.qCmp("=", subj, cv)
			}
			if qIsBool(cond, true) {
				if log != nil {
					hit(i)
				}
				return ev(arm.(base.Tuple)[1])
			}
			if !qIsBool(cond, false) && cond != base.NULL {
				if log != nil {
					hit(-1)
				}
				return base.U // условие неизвестно – неизвестно, какая ветвь
			}
		}
		if log != nil {
			hit(-2)
		}
		if x[3] != nil {
			return ev(x[3])
		}
		return base.NULL
	case "fn":
		return e.qFn(x[1].(string), x[2].(base.Tuple), env, scope, params, st, grp)
	case "agg":
		return e.qAgg(x, scope, params, st, grp)
	case "cast":
		return e.qCast(ev(x[1]), x[2].(base.Tuple))
	case "attr":
		v := ev(x[1])
		for _, f := range x[2].(base.Tuple) {
			if v == base.NULL || v == base.U {
				return v
			}
			v = e.QAttr(v, f.(string), false)
		}
		return v
	case "insub":
		var a base.Value
		var res []base.Value
		if l := x[1].(base.Tuple); l[0] == "tuple" {
			// (А, Б) В (ВЫБРАТЬ ...): строка вложенного запроса, у которой каждая колонка равна своему полю
			ys := l[1].(base.Tuple)
			as := make([]base.Value, len(ys))
			for i, y := range ys {
				as[i] = ev(y)
			}
			rows, ok := e.qSubRows(x[2].(*base.QQuery), env, scope, params, st)
			if slices.Contains(as, base.Value(base.U)) || !ok ||
				slices.ContainsFunc(rows, func(r []base.Value) bool { return len(r) < len(as) }) {
				return base.U
			}
			res = make([]base.Value, len(rows))
			for i, r := range rows {
				cs := make([]base.Value, len(as))
				for j, y := range as {
					cs[j] = e.qCmp("=", y, r[j])
				}
				res[i] = qAnd3(cs)
			}
			a = l // кортеж – не NULL
		} else {
			a = ev(x[1])
			vals, ok := e.qSubVals(x[2].(*base.QQuery), env, scope, params, st)
			if a == base.U || !ok {
				return base.U
			}
			res = make([]base.Value, len(vals))
			for i, v := range vals {
				res[i] = e.qCmp("=", a, v)
			}
		}
		return neg(anyOf(a, res), x[3])
	case "dcx":
		// отбор компоновки по полю расширения, который платформа кладёт в запрос (q_ext_where)
		v := ev(x[1])
		if v == base.NULL {
			v = nil
		}
		return e.DcxCmp(v, x[2].(string), x[3], st)
	}
	return base.U
}

// qSubVals – q_sub_vals: вложенный запрос в условии «x В (ВЫБРАТЬ ...)» по строкам: значения его первой колонки; поля
// внешнего запроса (строка env) видны его условиям. Не исполнить по строкам – ok false (None).
func (e *Engine) qSubVals(sub QQuery, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State) (out []base.Value, ok bool) {
	nk := qTry(func() {
		for _, part := range sub.Parts {
			_, rows := e.qPart(part, params, st, nil, &qOuter{env, scope})
			for _, r := range rows {
				if len(r) > 0 {
					out = append(out, r[0])
				}
			}
		}
	})
	if nk != nil {
		return nil, false
	}
	return out, true
}

// qSubRows – q_sub_vals(whole=True): строки вложенного запроса в условии «(А, Б) В (ВЫБРАТЬ ...)» целиком. Не исполнить
// по строкам – ok false (None).
func (e *Engine) qSubRows(sub QQuery, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State) (out [][]base.Value, ok bool) {
	nk := qTry(func() {
		for _, part := range sub.Parts {
			_, rows := e.qPart(part, params, st, nil, &qOuter{env, scope})
			for _, r := range rows {
				if len(r) > 0 {
					out = append(out, slices.Clone(r))
				}
			}
		}
	})
	if nk != nil {
		return nil, false
	}
	return out, true
}

// qGfn – _q_gfn: выражение – СГРУППИРОВАНОПО(...): его значение – по набору строки, не NULL вне набора.
func qGfn(x base.Tuple) bool {
	return len(x) >= 2 && x[0] == "fn" && (x[1] == "сгруппированопо" || x[1] == "groupedby")
}

// qAnd3 – _q_and3: «И» трёхзначной логики запроса: Ложь – если есть Ложь, NULL – если есть NULL, неизвестно – U,
// иначе Истина.
func qAnd3(vals []base.Value) base.Value {
	if slices.ContainsFunc(vals, func(v base.Value) bool { return qIsBool(v, false) }) {
		return false
	}
	if slices.Contains(vals, base.Value(base.NULL)) {
		return base.NULL
	}
	if slices.ContainsFunc(vals, func(v base.Value) bool { return !qIsBool(v, true) }) {
		return base.U
	}
	return true
}

// qSimpleTypes – простые типы ТИП(...) запроса.
var qSimpleTypes = map[string]string{"строка": "строка", "string": "строка", "число": "число", "number": "число",
	"дата": "дата", "date": "дата", "булево": "булево", "boolean": "булево"}

// qLit – q_lit: литерал выражения запроса: как у колонки-литерала (q_literal), ЗНАЧЕНИЕ(...) – значение перечисления,
// пустая ссылка, предопределённый; ТИП(...) – тип.
func (e *Engine) qLit(lit base.Tuple) base.Value {
	switch lit[0] {
	case "value":
		s := lit[1].(string)
		bits := strings.Split(s, ".")
		kind := dcs.SrcKind(py.Lower(bits[0]))
		low := py.Lower(bits[len(bits)-1])
		// (base.Ext) ЗНАЧЕНИЕ(Перечисление.Вид.ПустаяСсылка) в условии – пустая ссылка, как в колонке выборки (dcs
		// shape); порт – значение перечисления с именем «пустаяссылка», не равное пустому полю: отбор
		// «Вид В (ЗНАЧЕНИЕ(...ПустаяСсылка), ...)» уверенно отсекал строки с пустым видом
		if len(bits) == 3 && kind == "Enum" && !(base.Ext && (low == "пустаяссылка" || low == "emptyref")) {
			return e.QLiteral(base.Tuple{"enum", bits[1], bits[2]})
		}
		if len(bits) == 3 && kind != "" && (low == "пустаяссылка" || low == "emptyref") {
			return base.EmptyValue([]string{"cfg:" + kind + "Ref." + bits[1]})
		}
		if len(bits) == 2 {
			if g, ok := e.Globals[py.Lower(bits[0])].(*base.Sp); ok && g.Kind == "sysenum" {
				// ЗНАЧЕНИЕ(ВидДвиженияНакопления.Приход) – значение системного перечисления, как в коде
				return e.Member(g, py.Lower(bits[1]), bits[1], nil)
			}
		}
		return e.Predef(s)
	case "type":
		bits := strings.Split(lit[1].(string), ".")
		kind := dcs.SrcKind(py.Lower(bits[0]))
		if pref, ok := base.KindRef.Get(kind); ok && len(bits) == 2 {
			return &base.TypeV{Name: pref + "." + py.Lower(bits[1])}
		}
		if t, ok := qSimpleTypes[py.Lower(bits[0])]; ok && len(bits) == 1 {
			return &base.TypeV{Name: t}
		}
		return base.U
	}
	return e.QLiteral(lit)
}

// qPath – q_path: поле «Псевдоним.Колонка[.Реквизит...]» (без псевдонима – колонка источника, у которого она одна):
// строка без пары соединения – NULL; дальше через точку – реквизит значения (q_attr).
func (e *Engine) qPath(parts base.Tuple, env qEnv, scope []base.QScope) base.Value {
	rt := e.Rt()
	low := rt.LowerKey(parts[0].(string))
	var row any
	var col string
	var rest base.Tuple
	if len(parts) > 1 && env.Has(low) {
		row, _ = env.Get(low)
		col, rest = rt.LowerKey(parts[1].(string)), parts[2:]
	} else {
		var hits []string
		for _, s := range scope {
			if s.Cols[low] {
				hits = append(hits, s.Alias)
			}
		}
		if len(hits) != 1 {
			return base.U
		}
		row, _ = env.Get(hits[0])
		col, rest = low, parts[1:]
	}
	if row == nil {
		return base.NULL
	}
	v := qGet(row, col, base.U)
	if qHas(row, "\x00obj") {
		e.qObjAttrRead(row, col) // реквизит объекта «пустой базы» – допущение
	}
	or, isObj := row.(*base.ObjRow)
	quiet := isObj && or.Base // от строки базы примера – тоже служебно
	for _, attr := range rest {
		if v == base.NULL || v == base.U {
			return v
		}
		v = e.QAttr(v, attr.(string), quiet)
	}
	return v
}

// qCmp – q_cmp: сравнение в запросе: с NULL – NULL (условие не выполнено), разные типы не равны, неизвестное – U.
func (e *Engine) qCmp(op string, a, b base.Value) base.Value {
	if a == base.U || b == base.U {
		return base.U
	}
	if a == base.NULL || b == base.NULL {
		return base.NULL
	}
	ra, aok := a.(*base.Ref)
	rb, bok := b.(*base.Ref)
	if base.Ext && e.extRows != nil && aok && bok && (op == "=" || op == "<>") {
		if equal, known := e.extRows.predefEqual(ra, rb); known {
			return equal == (op == "=")
		}
		if equal, known := e.extPredefByObj(ra, rb); known { // по объекту ссылки: ext_predef_obj.go
			return equal == (op == "=")
		}
	}
	if (op == "=" || op == "<>") && aok && bok && ra.Kind == "filled" && rb.Kind == "filled" &&
		(e.qAssumedRefs[ra] || e.qAssumedRefs[rb]) && !(base.Ext && ra.Name != "" && rb.Name != "") {
		return (ra == rb) == (op == "=") // объект «пустой базы» (q_assumed_objs) – только своя ссылка
	}
	switch op {
	case "=":
		return e.Rt().Eq1C(a, b)
	case "<>":
		if r, ok := e.Rt().Eq1C(a, b).(bool); ok {
			return !r
		}
		return base.U
	}
	xa, aIsB := a.(bool)
	xb, bIsB := b.(bool)
	if aIsB && bIsB {
		a, b = qBoolInt(xa), qBoolInt(xb)
	}
	return e.Binop(op, a, b)
}

// qBoolInt – int(b).
func qBoolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// qLike – q_like: ПОДОБНО: % – любые символы, _ – один, [..] – набор; спецсимвол экранирует.
func (e *Engine) qLike(x base.Tuple, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State, grp *qGrp) base.Value {
	a, pv := e.qEval(x[1].(base.Tuple), env, scope, params, st, grp), e.qEval(x[2].(base.Tuple), env, scope, params, st, grp)
	var esc base.Value
	if x[3] != nil {
		esc = e.qEval(x[3].(base.Tuple), env, scope, params, st, grp)
	}
	if a == base.U || pv == base.U || esc == base.U {
		return base.U
	}
	if a == base.NULL || pv == base.NULL {
		return base.NULL
	}
	s, ok1 := a.(string)
	pat, ok2 := pv.(string)
	if !ok1 || !ok2 {
		return base.U
	}
	es, _ := esc.(string)
	pr := []rune(pat)
	var rx strings.Builder
	for i := 0; i < len(pr); {
		ch := string(pr[i])
		if es != "" && ch == es && i+1 < len(pr) {
			rx.WriteString(pyre.Escape(string(pr[i+1])))
			i += 2
			continue
		}
		if ch == "[" {
			if j := slices.Index(pr[i:], ']'); j > 0 {
				rx.WriteString("[" + strings.ReplaceAll(string(pr[i+1:i+j]), `\`, `\\`) + "]")
				i += j + 1
				continue
			}
		}
		switch ch {
		case "%":
			rx.WriteString(".*")
		case "_":
			rx.WriteString(".")
		default:
			rx.WriteString(pyre.Escape(ch))
		}
		i++
	}
	re, err := pyre.Compile(rx.String(), pyre.I|pyre.S)
	if err != nil {
		kind := err.(*pyre.Error).Kind
		if kind == "error" {
			kind = "PatternError" // re.error Python 3.13
		}
		py.Throw(kind, err.Error())
	}
	r := re.FullMatch(s) != nil
	if x[4].(bool) {
		return !r
	}
	return r
}

// qTryDate – f(); ValueError, OverflowError – U (except (ValueError, OverflowError) у q_fn).
func qTryDate(f func() base.Value) (out base.Value) {
	defer func() {
		if r := recover(); r != nil {
			if x, ok := r.(*py.Exc); ok && (x.Type == "ValueError" || x.Type == "OverflowError") {
				out = base.U
				return
			}
			panic(r)
		}
	}()
	return f()
}

// qInt – int(v) числа для datetime (аргументы – int C): за пределами int32 – ok false (OverflowError).
func qInt(v base.Value) (int, bool) {
	switch x := py.ToInt(base.Plain(v)).(type) {
	case int64:
		if x >= math.MinInt32 && x <= math.MaxInt32 {
			return int(x), true
		}
	case *big.Int:
	}
	return 0, false
}

// qIdx – int(v) для индекса среза: за пределами int – край (срез Python его обрезает).
func qIdx(v base.Value) int {
	switch x := py.ToInt(base.Plain(v)).(type) {
	case int64:
		return int(max(min(x, math.MaxInt32), math.MinInt32))
	case *big.Int:
		if x.Sign() < 0 {
			return math.MinInt32
		}
	}
	return math.MaxInt32
}

// qFn – q_fn: функция языка запросов – как у встроенного языка: НАЧАЛОПЕРИОДА(x, МЕСЯЦ) – НачалоМесяца(x),
// КОНЕЦПЕРИОДА – Конец..., ДОБАВИТЬКДАТЕ(x, МЕСЯЦ, n) – ДобавитьМесяц(x, n) (ГОД – ×12, КВАРТАЛ – ×3, ДЕНЬ ... СЕКУНДА
// – секундами), РАЗНОСТЬДАТ – по началам единицы, ЕСТЬNULL, части даты, строки; NULL в аргументе – NULL; не знаем –
// U.
func (e *Engine) qFn(name string, args base.Tuple, env qEnv, scope []base.QScope, params *py.Dict[string, base.Value],
	st *base.State, grp *qGrp) base.Value {
	if name == "сгруппированопо" || name == "groupedby" {
		if e.qGset == nil || len(args) != 1 {
			return base.U
		}
		// поле входит в группирующий набор строки (ГРУППИРУЮЩИЕ НАБОРЫ)
		return slices.ContainsFunc(*e.qGset, func(g base.Tuple) bool { return base.TreeEq(g, args[0].(base.Tuple)) })
	}
	var units []string
	var v []base.Value
	for _, a := range args {
		t := a.(base.Tuple)
		if t[0] == "unit" {
			units = append(units, t[1].(string))
		} else {
			v = append(v, e.qEval(t, env, scope, params, st, grp))
		}
	}
	if name == "естьnull" {
		if len(v) != 2 || v[0] == base.U {
			return base.U
		}
		if v[0] == base.NULL {
			return v[1]
		}
		return v[0]
	}
	if slices.Contains(v, base.Value(base.U)) {
		return base.U
	}
	if name == "представление" || name == "представлениессылки" {
		if len(v) == 0 || v[0] == base.NULL {
			return ""
		}
		return e.ToStr(v[0], nil)
	}
	if name == "типзначения" {
		if len(v) > 0 {
			return e.TypeOf(v[0], st)
		}
		return base.U
	}
	if slices.Contains(v, base.Value(base.NULL)) {
		return base.NULL
	}
	allDates := func() bool {
		for _, a := range v {
			if _, ok := a.(*base.Date); !ok {
				return false
			}
		}
		return true
	}
	got := qTryDate(func() base.Value {
		d0, isDate := base.Value(nil), false
		if len(v) > 0 {
			_, isDate = v[0].(*base.Date)
			d0 = v[0]
		}
		switch {
		case (name == "началопериода" || name == "конецпериода") && len(v) == 1 && len(units) > 0 && isDate:
			return base.DateOf(base.QBound(units[0], base.Pydt(d0.(*base.Date)), name == "конецпериода"))
		case name == "добавитькдате" && len(v) == 2 && len(units) > 0 && isDate && base.Num(v[1]) &&
			py.Eq(base.Plain(v[1]), py.ToInt(base.Plain(v[1]))):
			x, u := base.Pydt(d0.(*base.Date)), units[0]
			n, ok := py.ToInt(base.Plain(v[1])).(int64)
			if secs, has := base.QSeconds.Get(u); has {
				if !ok || n > math.MaxInt64/int64(secs) || n < math.MinInt64/int64(secs) {
					py.Throw("OverflowError", "")
				}
				return base.DateOf(x.AddSeconds(n * int64(secs)))
			}
			if u == "декада" {
				if !ok || n > math.MaxInt32 || n < math.MinInt32 {
					py.Throw("OverflowError", "")
				}
				return base.DateOf(x.AddDays(10 * int(n)))
			}
			if m, has := base.QMonths.Get(u); has {
				if !ok || n > math.MaxInt32 || n < math.MinInt32 {
					py.Throw("OverflowError", "")
				}
				return base.DateOf(base.AddMonths(x, int(n)*m))
			}
			return base.U
		case name == "разностьдат" && len(v) == 2 && len(units) > 0 && allDates():
			a, b, u := v[0].(*base.Date), v[1].(*base.Date), units[0]
			switch u {
			case "секунда":
				return base.DateSecs(b) - base.DateSecs(a)
			case "минута", "час", "день":
				secs, _ := base.QSeconds.Get(u)
				d := base.DateSecs(base.DateOf(base.QBound(u, base.Pydt(b), false))) -
					base.DateSecs(base.DateOf(base.QBound(u, base.Pydt(a), false)))
				return qFloorDiv(d, int64(secs))
			case "месяц", "квартал", "год":
				m, _ := base.QMonths.Get(u)
				pa, pb := base.Pydt(a), base.Pydt(b)
				return qFloorDiv(int64(pb.Year()*12+pb.Month()-1), int64(m)) -
					qFloorDiv(int64(pa.Year()*12+pa.Month()-1), int64(m))
			}
			return base.U
		case name == "датавремя" && len(v) >= 3 && len(v) <= 6 && !slices.ContainsFunc(v, func(a base.Value) bool { return !base.Num(a) }):
			p := make([]int, 6)
			for i, a := range v {
				n, ok := qInt(a)
				if !ok {
					py.Throw("OverflowError", "")
				}
				p[i] = n
			}
			return base.DateOf(base.NewPyDT(p[0], p[1], p[2], p[3], p[4], p[5]))
		}
		return base.Missing
	})
	if got != base.Missing {
		return got
	}
	if len(v) == 1 {
		if d, ok := v[0].(*base.Date); ok {
			x := base.Pydt(d)
			switch name {
			case "год":
				return int64(x.Year())
			case "квартал":
				return int64((x.Month()-1)/3 + 1)
			case "месяц":
				return int64(x.Month())
			case "день":
				return int64(x.Day())
			case "деньгода":
				return int64(x.YearDay())
			case "деньнедели":
				return int64(x.Weekday() + 1)
			case "час":
				return int64(x.Hour())
			case "минута":
				return int64(x.Minute())
			case "секунда":
				return int64(x.Second())
			}
		}
	}
	if len(v) > 0 {
		if s, ok := v[0].(string); ok {
			switch {
			case name == "подстрока" && len(v) == 3 && base.Num(v[1]) && base.Num(v[2]) && base.Ge(v[1], int64(1)):
				a := qIdx(v[1]) - 1
				return py.Slice(s, a, a+qIdx(v[2]))
			case len(v) == 1 && (name == "врег" || name == "нрег" || name == "сокрл" || name == "сокрп" ||
				name == "сокрлп" || name == "длинастроки"):
				switch name {
				case "врег":
					return py.Upper(s)
				case "нрег":
					return py.Lower(s)
				case "сокрл":
					return py.LStrip(s)
				case "сокрп":
					return py.RStrip(s)
				case "сокрлп":
					return py.Strip(s)
				}
				return int64(py.Len(s))
			case (name == "лев" || name == "прав") && len(v) == 2 && base.Num(v[1]):
				n := max(0, qIdx(v[1]))
				if name == "лев" {
					return py.Slice(s, 0, n)
				}
				if n == 0 {
					return ""
				}
				return py.Slice(s, -n, py.Len(s))
			case name == "стрзаменить" && len(v) == 3 && qAllStr(v):
				return strings.ReplaceAll(s, v[1].(string), v[2].(string))
			case name == "стрнайти" && len(v) == 2 && qAllStr(v[1:]):
				return int64(py.Find(s, v[1].(string), 0, py.Len(s)) + 1)
			}
		}
	}
	if name == "строка" && len(v) == 1 {
		return e.ToStr(v[0], nil)
	}
	if (name == "автономерзаписи" || name == "recordautonumber") && len(v) == 0 && e.qAutonum != nil {
		*e.qAutonum++
		return *e.qAutonum
	}
	if (name == "уникальныйидентификатор" || name == "uuid") && len(v) == 1 && truthy(e.Sample) {
		return refUUID(v[0]) // ссылки примера – тот же, что УникальныйИдентификатор() ссылки
	}
	return base.U
}

// qAllStr – все значения – строки.
func qAllStr(v []base.Value) bool {
	for _, a := range v {
		if _, ok := a.(string); !ok {
			return false
		}
	}
	return true
}

// qFloorDiv – a // b Python.
func qFloorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// qAgg – q_agg: агрегатная функция по строкам группы: NULL не считается, КОЛИЧЕСТВО(*) – строки группы, пустая
// группа – NULL (КОЛИЧЕСТВО – 0); МАКСИМУМ, МИНИМУМ несравнимых значений (разные ссылки) – «заполнено, какое –
// неизвестно».
func (e *Engine) qAgg(x base.Tuple, scope []base.QScope, params *py.Dict[string, base.Value], st *base.State,
	grp *qGrp) base.Value {
	name, distinct, arg := x[1].(string), x[2].(bool), x[3]
	if grp == nil {
		return base.U
	}
	if arg == nil {
		return int64(len(grp.envs))
	}
	vals := make([]base.Value, len(grp.envs))
	for i, en := range grp.envs {
		vals[i] = e.qEval(arg.(base.Tuple), en, scope, params, st, nil)
	}
	return qFoldWith(name, vals, distinct, e.extDecAdd)
}

// qFold – _q_fold: агрегатная функция по значениям: NULL не считается, неизвестное – неизвестно, пустая группа –
// NULL (КОЛИЧЕСТВО – 0); МАКСИМУМ, МИНИМУМ несравнимых значений (разные ссылки) – «заполнено, какое – неизвестно».
func qFold(name string, vals []base.Value, distinct bool) base.Value {
	return qFoldWith(name, vals, distinct, base.Add)
}

// qFoldWith – qFold со сложением add у СУММА и СРЕДНЕЕ (запрос в прогоне движений на данных базы – десятично,
// e.extDecAdd).
func qFoldWith(name string, vals []base.Value, distinct bool, add func(a, b base.Value) base.Value) base.Value {
	if slices.Contains(vals, base.Value(base.U)) {
		return base.U
	}
	var xs []base.Value
	for _, v := range vals {
		if v != base.NULL {
			xs = append(xs, v)
		}
	}
	if distinct {
		rows := make([][]base.Value, len(xs))
		for i, v := range xs {
			rows[i] = []base.Value{v}
		}
		xs = nil
		for _, r := range base.QDistinct(rows) {
			xs = append(xs, r[0])
		}
	}
	if name == "количество" {
		return int64(len(xs))
	}
	if len(xs) == 0 {
		return base.NULL
	}
	if name == "сумма" || name == "среднее" {
		var sum base.Value = int64(0)
		for _, v := range xs {
			if !base.Num(v) {
				return base.U
			}
		}
		for _, v := range xs {
			sum = add(sum, v)
		}
		if name == "среднее" {
			sum = base.TrueDiv(sum, int64(len(xs)))
		}
		return base.Norm(sum)
	}
	isMax := name == "максимум"
	// pick – max / min: первое из равных
	pick := func(gt func(a, b base.Value) bool) base.Value {
		best := xs[0]
		for _, v := range xs[1:] {
			if isMax && gt(v, best) || !isMax && gt(best, v) {
				best = v
			}
		}
		return best
	}
	all := func(f func(base.Value) bool) bool {
		return !slices.ContainsFunc(xs, func(v base.Value) bool { return !f(v) })
	}
	switch {
	case all(func(v base.Value) bool { _, ok := v.(bool); return ok }):
		return pick(func(a, b base.Value) bool { return qBoolInt(a.(bool)) > qBoolInt(b.(bool)) })
	case all(base.Num):
		return base.Norm(pick(base.Gt))
	case all(func(v base.Value) bool { _, ok := v.(string); return ok }):
		return pick(func(a, b base.Value) bool { return a.(string) > b.(string) })
	case all(func(v base.Value) bool { _, ok := v.(*base.Date); return ok }):
		return pick(func(a, b base.Value) bool { return a.(*base.Date).S > b.(*base.Date).S })
	}
	k0 := base.QKey(xs[0])
	same := true
	for _, v := range xs[1:] {
		if base.QKey(v) != k0 {
			same = false
			break
		}
	}
	if same {
		return xs[0]
	}
	if all(func(v base.Value) bool { r, ok := v.(*base.Ref); return ok && r.Kind != "filled" }) {
		// пустая ссылка – наименьшая (нулевой идентификатор): МАКСИМУМ – заполненная, МИНИМУМ – пустая; разные
		// заполненные – порядок по идентификаторам неизвестен
		var empty, full []base.Value
		for _, v := range xs {
			if v.(*base.Ref).Kind == "empty" {
				empty = append(empty, v)
			} else {
				full = append(full, v)
			}
		}
		if len(empty) > 0 && !isMax {
			return empty[0]
		}
		if len(empty) > 0 && len(full) > 0 {
			k0, one := base.QKey(full[0]), true
			for _, v := range full[1:] {
				if base.QKey(v) != k0 {
					one = false
					break
				}
			}
			if one {
				return full[0]
			}
		}
	}
	return &base.Some{Kind: "any"}
}

// qCast – q_cast: ВЫРАЗИТЬ: значение своего типа остаётся (строка – не длиннее N), чужого – NULL.
func (e *Engine) qCast(v base.Value, t base.Tuple) base.Value {
	if v == base.U || v == base.NULL {
		return v
	}
	switch t[0] {
	case "string":
		s, ok := v.(string)
		if !ok {
			return base.NULL
		}
		if t[1] != nil && !py.IsZero(t[1]) {
			return py.Slice(s, 0, qIdx(t[1]))
		}
		return s
	case "number":
		if base.Num(v) {
			return v
		}
		return base.NULL
	case "date":
		if _, ok := v.(*base.Date); ok {
			return v
		}
		return base.NULL
	case "bool":
		if _, ok := v.(bool); ok {
			return v
		}
		return base.NULL
	case "ref":
		pref, _ := base.KindRef.Get(t[1].(string))
		if r, ok := v.(*base.Ref); ok && r.Type == pref+"."+py.Lower(t[2].(string)) {
			return v
		}
		return base.NULL
	}
	return base.U
}
