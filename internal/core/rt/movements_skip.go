// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/movements.py
package rt

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Режим допущений до проведения: кто присвоил колонки строк и реквизиты шапки (mov_col_set, mov_attr_set) и какие
// колонки строк код не присвоил из-за данных на допущениях (отметка «\x00acol»: mov_skip_rows, mov_skip_loop,
// mov_mark_set, mov_skip_copy).

// MovCond – элемент mov_conds: [условие «Если», глубина кадра, ключи допущений | None] (keys – посчитаны ли: Done).
type MovCond struct {
	Cond  bsl.Expr
	Depth int
	Keys  []string
	Done  bool
}

// mvAcol – «\x00acol» строки, структуры или таблицы: {колонка | "*": ключи допущений} (dict Python кортежей).
type mvAcol struct{ d *py.Dict[string, []string] }

func (x *mvAcol) PyEq(o base.Value) bool {
	y, ok := o.(*mvAcol)
	if !ok || x.d.Len() != y.d.Len() {
		return false
	}
	for k, a := range x.d.All() {
		b, ok := y.d.Get(k)
		if !ok || !slices.Equal(a, b) {
			return false
		}
	}
	return true
}

// mvAcolOf – _acol: Отметка «\x00acol» тела строки или структуры → {колонка | "*": ключи}; нет – пустой (у структуры с
// неизвестными ключами чтение отсутствующего – неизвестное значение). Словарь – самой отметки: не менять.
func mvAcolOf(p *base.Props) *py.Dict[string, []string] {
	if p != nil {
		if en, ok := p.Get("\x00acol"); ok {
			if a, ok := en.V.(*mvAcol); ok {
				return a.d
			}
		}
	}
	return py.NewDict[string, []string]()
}

// mvUniq – tuple(dict.fromkeys(xs)): без повторов, по первому вхождению.
func mvUniq(xs ...[]string) []string {
	out := []string{}
	for _, l := range xs {
		for _, k := range l {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// mvDictBody – значение – коллекция с телом-словарём (isinstance(st.r(v).d, dict)).
func mvDictBody(v base.Value, st *base.State) (*base.Coll, *base.Props) {
	c, ok := v.(*base.Coll)
	if !ok {
		return nil, nil
	}
	p := st.R(c).P()
	if p == nil {
		return nil, nil
	}
	return c, p
}

// mvQuiet – self.quiet(x, st) под «except Exception»: исключение – ok false.
func (e *Engine) mvQuiet(x bsl.Expr, st *base.State) (v base.Value, ok bool) {
	if err := base.CatchAny(func() { v = e.Quiet(x, st) }); err != nil {
		return nil, false
	}
	return v, true
}

// mvTargetX – target[1] цели «Цель.Колонка» / «Цель[Имя]»: выражение цели; другая цель – nil.
func mvTargetX(t bsl.Expr) bsl.Expr {
	switch y := t.(type) {
	case *bsl.M:
		return y.X
	case *bsl.I:
		return y.X
	}
	return nil
}

// movRowTaint – mov_row_taint: Часть условия x (значение v) – строка таблицы значений, посчитанной на допущениях, или
// колонка строки («Строка.Колонка», «Строка["Колонка"]»), которую код не присвоил из-за данных на допущениях (отметка
// «\x00acol» у строки, колонка или «*» – любая; у строки колонки нет – отметка её таблицы, mov_skip_loop), → ключи
// допущений.
func (e *Engine) movRowTaint(x bsl.Expr, v base.Value, st *base.State) []string {
	out := []string{}
	if c, ok := v.(*base.Coll); ok && c.Kind == "p:vtrow" {
		if _, vp := mvDictBody(mvOpt(st.R(c).P(), "\x00vt"), st); vp != nil {
			if en, ok := vp.Get("\x00assumed"); ok {
				out = append(out, mvStrs(en.V)...)
			}
		}
	}
	tx := mvTargetX(x)
	if !e.MovSkips || tx == nil {
		return out
	}
	col := e.movColOf(x, st)
	row, ok := e.mvQuiet(tx, st)
	if !ok {
		return out
	}
	if _, rp := mvDictBody(row, st); col != "" && rp != nil {
		marks := mvAcolOf(rp)
		a, _ := marks.Get(col)
		b, _ := marks.Get("*")
		out = append(append(out, a...), b...)
		if _, vp := mvDictBody(mvOpt(rp, "\x00vt"), st); !marks.Has(col) && vp != nil {
			tm := mvAcolOf(vp) // отметка таблицы (mov_skip_loop): у строк, колонку которых код не присвоил
			a, _ := tm.Get(col)
			b, _ := tm.Get("*")
			out = append(append(out, a...), b...)
		}
	}
	return out
}

// movColOf – mov_col_of: Колонка (поле) части «Цель.Колонка» / «Цель[Имя]» – в нижнем регистре; имя – постоянное или
// значение выражения без вызовов сейчас; не вычислить – "" (None).
func (e *Engine) movColOf(x bsl.Expr, st *base.State) string {
	switch y := x.(type) {
	case *bsl.M:
		return y.Key
	case *bsl.I:
		if c, ok := y.Index.(*bsl.C); ok {
			if s, ok := c.V.(string); ok {
				return py.Lower(s)
			}
			return ""
		}
		if !mvPlainTarget(y.Index) {
			return ""
		}
		v, ok := e.mvQuiet(y.Index, st)
		if s, isStr := v.(string); ok && isStr {
			return py.Lower(s)
		}
	}
	return ""
}

// MovMarkSet – mov_mark_set: Код присвоил полю строки таблицы значений или структуры (target – «Цель.Колонка» /
// «Цель[Имя]»; col – имя поля, если оно не в цели: Структура.Вставить) значение, посчитанное на допущениях (keys –
// ключи; пусто – нет): отметка «\x00acol» поля – эти ключи; данные без допущений отметку поля снимают.
func (e *Engine) MovMarkSet(target bsl.Expr, keys []string, st *base.State, col string) {
	if col == "" {
		col = e.movColOf(target, st)
	}
	tx := mvTargetX(target)
	if tx == nil {
		return
	}
	row, ok := e.mvQuiet(tx, st)
	if !ok {
		return
	}
	rc, rp := mvDictBody(row, st)
	if col == "" || rc == nil || rc.Kind != "p:vtrow" && rc.Kind != "struct" {
		return
	}
	marks := mvAcolOf(rp)
	tm := py.NewDict[string, []string]()
	if _, vp := mvDictBody(mvOpt(rp, "\x00vt"), st); vp != nil {
		tm = mvAcolOf(vp)
	}
	if len(keys) == 0 && !marks.Has(col) && !tm.Has(col) && !tm.Has("*") {
		return
	}
	got := py.NewDict[string, []string]()
	for c, k := range marks.All() {
		if c != col {
			got.Set(c, k)
		}
	}
	if len(keys) > 0 {
		got.Set(col, mvUniq(keys))
		e.MovSkips = true
	} else if tm.Has(col) || tm.Has("*") {
		got.Set(col, []string{}) // у таблицы отметка (mov_skip_loop), а эту колонку строки код присвоил чистыми данными
	}
	st.W(rc).P().Set("\x00acol", base.H(&mvAcol{got}))
}

// mvRowSet – (цель – выражение без вызовов, колонка в нижнем регистре | "*") mov_row_sets.
type mvRowSet struct {
	target bsl.Expr
	col    string
}

// MovSkipRows – mov_skip_rows: Режим допущений, до проведения: условие cond решено допущением (by – его ключ) или
// данными, посчитанными на допущениях (mov_taint со строками), – код skipped, который поэтому не исполнится
// (непройденная ветка; ветка, которая выходит из процедуры, – и остаток процедуры), присвоил бы колонки строк: у строки
// таблицы значений или структуры (значение цели сейчас) – отметка «\x00acol» {колонка | "*": ключи допущений}.
func (e *Engine) MovSkipRows(skipped []bsl.Block, cond bsl.Expr, by []string, st *base.State) {
	var sets []mvRowSet
	for _, b := range skipped {
		if len(b) > 0 {
			sets = append(sets, e.movRowSets(b)...)
		}
	}
	if len(sets) == 0 {
		return
	}
	keys := slices.Clone(by)
	if len(keys) == 0 {
		keys = e.movTaint(cond, st, true)
	}
	if len(keys) == 0 {
		return
	}
	for _, s := range sets {
		row, ok := e.mvQuiet(s.target, st)
		if !ok {
			continue // цель не вычислить: не знаем, чья строка
		}
		rc, _ := mvDictBody(row, st)
		if rc == nil || rc.Kind != "p:vtrow" && rc.Kind != "struct" {
			continue
		}
		b := st.W(rc).P()
		marks := mvAcolOf(b).Copy()
		cur, _ := marks.Get(s.col)
		marks.Set(s.col, mvUniq(cur, keys))
		b.Set("\x00acol", base.H(&mvAcol{marks}))
		e.MovSkips = true
	}
}

// MovSkipLoop – mov_skip_loop: Режим допущений до проведения: тело «Пока» или «Для Каждого» не исполнилось ни разу –
// условие над данными на допущениях ложно или коллекция на допущениях пуста (cond – условие или коллекция). Таблица,
// которой тело добавило бы строки («Таблица.Добавить()»), – отметка «\x00assumed». Колонки строк, которые тело
// присвоило бы, – как у непройденной ветки (mov_skip_rows), а у строки, которую тело берёт по индексу из таблицы, –
// отметка «\x00acol» таблицы: колонка; по имени из переменной цикла «Для Каждого Имя Из Коллекция» тела – каждое имя
// коллекции сейчас; иначе «*» (любая).
func (e *Engine) MovSkipLoop(body bsl.Block, cond bsl.Expr, st *base.State) {
	keys := e.movTaint(cond, st, true)
	if len(keys) == 0 {
		return
	}
	e.MovSkipRows([]bsl.Block{body}, cond, keys, st)
	froms := map[string]bsl.Expr{}
	names := map[string]bsl.Expr{}
	type setOf struct {
		v      string
		target bsl.Expr // nil – None (ЗаполнитьЗначенияСвойств)
	}
	var sets []setOf
	var adds []bsl.Expr
	addOf := func(x bsl.Expr) {
		// «Таблица.Добавить()» / «Вставить(...)»: таблица – выражение без вызовов
		if f, ok := x.(*bsl.F); ok {
			if m, ok := f.Fn.(*bsl.M); ok && mvPlainTarget(m.X) {
				switch m.Key {
				case "добавить", "add", "вставить", "insert":
					adds = append(adds, m.X)
				}
			}
		}
	}
	var walk func(stmts bsl.Block)
	walk = func(stmts bsl.Block) {
		for _, x := range stmts {
			switch y := x.(type) {
			case *bsl.Set:
				addOf(y.Value)
				if n, ok := y.Target.(*bsl.N); ok {
					if i, ok := y.Value.(*bsl.I); ok && mvPlainTarget(i.X) {
						froms[n.Key] = i.X
						continue
					}
				}
				if tx := mvTargetX(y.Target); tx != nil {
					if n, ok := tx.(*bsl.N); ok {
						sets = append(sets, setOf{n.Key, y.Target})
					}
				}
			case *bsl.Call:
				addOf(y.X)
				if f, ok := y.X.(*bsl.F); ok {
					if fn, ok := f.Fn.(*bsl.N); ok && (fn.Key == "заполнитьзначениясвойств" || fn.Key == "fillpropertyvalues") &&
						len(f.Args) > 0 && f.Args[0] != nil {
						if a, ok := f.Args[0].(*bsl.N); ok {
							sets = append(sets, setOf{a.Key, nil})
						}
					}
				}
			case *bsl.If:
				for _, br := range y.Branches {
					walk(br.Body)
				}
				walk(y.Else)
			case *bsl.Each:
				if mvPlainTarget(y.Coll) {
					names[y.Var] = y.Coll
				}
				walk(y.Body)
			case *bsl.While:
				walk(y.Body)
			case *bsl.For:
				walk(y.Body)
			case *bsl.Try:
				walk(y.Body)
			}
		}
	}
	walk(body)
	for _, s := range sets {
		from, ok := froms[s.v]
		if !ok {
			continue
		}
		vt, ok := e.mvQuiet(from, st)
		if !ok {
			continue // таблицу не вычислить
		}
		vc, _ := mvDictBody(vt, st)
		if vc == nil || vc.Kind != "p:vt" {
			continue
		}
		cols := []string{"*"}
		switch t := s.target.(type) {
		case *bsl.M:
			cols = []string{t.Key}
		case *bsl.I:
			if c, ok := t.Index.(*bsl.C); ok {
				if str, ok := c.V.(string); ok {
					cols = []string{py.Lower(str)}
				}
			} else if n, ok := t.Index.(*bsl.N); ok {
				if coll, ok := names[n.Key]; ok {
					var sure []base.Value
					unsure := true
					if err := base.CatchAny(func() {
						cv := e.Quiet(coll, st)
						sure, unsure = e.Iterate(cv, st)
					}); err != nil {
						sure, unsure = nil, true
					}
					if len(sure) > 0 && !unsure {
						var strs []string
						for _, c := range sure {
							if str, ok := c.(string); ok {
								strs = append(strs, py.Lower(str))
							}
						}
						if len(strs) == len(sure) {
							cols = strs
						}
					}
				}
			}
		}
		b := st.W(vc).P()
		marks := mvAcolOf(b).Copy()
		for _, c := range cols {
			cur, _ := marks.Get(c)
			marks.Set(c, mvUniq(cur, keys))
		}
		b.Set("\x00acol", base.H(&mvAcol{marks}))
		e.MovSkips = true
	}
	// строки, которые тело добавило бы: сколько их у таблицы, решили допущения (Товары.Количество() – mov_taint)
	for _, x := range adds {
		vt, ok := e.mvQuiet(x, st)
		if !ok {
			continue
		}
		if vc, _ := mvDictBody(vt, st); vc != nil && vc.Kind == "p:vt" {
			b := st.W(vc).P()
			var cur []string
			if en, ok := b.Get("\x00assumed"); ok {
				cur = mvStrs(en.V)
			}
			b.Set("\x00assumed", base.H(mvUniq(cur, keys)))
		}
	}
}

// movRowSets – mov_row_sets: Присваивания колонкам строк в блоке (вложенные блоки тоже, вызовы – нет): «Цель.Колонка =
// ...», «Цель["Колонка"] = ...», ЗаполнитьЗначенияСвойств(Цель, ...) (колонка «*»). Кеш – на блок.
func (e *Engine) movRowSets(block bsl.Block) []mvRowSet {
	key := ShadowKey{&block[0], len(block)}
	if got, ok := e.mvRowSetsCache[key]; ok {
		return got
	}
	out := []mvRowSet{}
	var walk func(stmts bsl.Block)
	walk = func(stmts bsl.Block) {
		for _, s := range stmts {
			switch y := s.(type) {
			case *bsl.Set:
				switch t := y.Target.(type) {
				case *bsl.M:
					if mvPlainTarget(t.X) {
						out = append(out, mvRowSet{t.X, t.Key})
					}
				case *bsl.I:
					if c, ok := t.Index.(*bsl.C); ok {
						if str, ok := c.V.(string); ok && mvPlainTarget(t.X) {
							out = append(out, mvRowSet{t.X, py.Lower(str)})
						}
					}
				}
			case *bsl.Call:
				if f, ok := y.X.(*bsl.F); ok {
					if fn, ok := f.Fn.(*bsl.N); ok && (fn.Key == "заполнитьзначениясвойств" || fn.Key == "fillpropertyvalues") &&
						len(f.Args) > 0 && f.Args[0] != nil && mvPlainTarget(f.Args[0]) {
						out = append(out, mvRowSet{f.Args[0], "*"})
					}
				}
			case *bsl.If:
				for _, br := range y.Branches {
					walk(br.Body)
				}
				walk(y.Else)
			case *bsl.Each:
				walk(y.Body)
			case *bsl.While:
				walk(y.Body)
			case *bsl.For:
				walk(y.Body)
			case *bsl.Try:
				walk(y.Body)
			}
		}
	}
	walk(block)
	if e.mvRowSetsCache == nil {
		e.mvRowSetsCache = map[ShadowKey][]mvRowSet{}
	}
	e.mvRowSetsCache[key] = out
	return out
}

// MovSkipCopy – mov_skip_copy: ЗаполнитьЗначенияСвойств(dst, src[, only]) в режиме допущений до проведения: колонки
// приёмника – строки таблицы значений или структуры – решили данные на допущениях (отметка «\x00acol»): у источника –
// строки таблицы, посчитанной на допущениях, – колонки, которые переносятся (общие, из списка only), у источника с
// отметкой – его отметка. only nil – None.
func (e *Engine) MovSkipCopy(dst, src base.Value, st *base.State, only base.Value) {
	sc, sok := src.(*base.Coll)
	dc, dok := dst.(*base.Coll)
	if !sok || !dok || dc.Kind != "p:vtrow" && dc.Kind != "struct" {
		return
	}
	sb, db := st.R(sc).P(), st.R(dc).P()
	if sb == nil || db == nil {
		return
	}
	marks := mvAcolOf(sb).Copy()
	// строка таблицы на допущениях; выборка результата запроса на допущениях
	var keys []string
	switch sc.Kind {
	case "p:vtrow":
		keys = e.movRowTaint(&bsl.N{}, src, st)
	case "p:qsel":
		if en, ok := sb.Get("\x00assumed"); ok {
			keys = mvStrs(en.V)
		}
	}
	if len(keys) > 0 {
		var names map[string]bool
		if s, ok := only.(string); ok {
			names = map[string]bool{}
			for _, k := range strings.Split(s, ",") {
				if py.Strip(k) != "" {
					names[py.Lower(py.Strip(k))] = true
				}
			}
		}
		var cols []string
		for k, en := range sb.All() {
			if !strings.HasPrefix(k, "\x00") && !en.Implicit && (names == nil || names[k]) &&
				(dc.Kind == "struct" || db.Has(k)) {
				cols = append(cols, k)
			}
		}
		for _, col := range cols {
			cur, _ := marks.Get(col)
			marks.Set(col, mvUniq(cur, keys))
		}
	}
	if marks.Len() == 0 {
		return
	}
	got := mvAcolOf(db).Copy()
	for col, ks := range marks.All() {
		cur, _ := got.Get(col)
		got.Set(col, mvUniq(cur, ks))
	}
	st.W(dc).P().Set("\x00acol", base.H(&mvAcol{got}))
	e.MovSkips = true
}

// movResetKeys – mov_reset_keys: Ключи допущений, на которых посчитаны данные условий «Если» своей процедуры, под
// которыми исполняется код сейчас (mov_conds), – из-за чего код присвоил колонке строки пустое (mov_col_set) или полю –
// значение (mov_mark_set).
func (e *Engine) movResetKeys(st *base.State) []string {
	var keys []string
	depth := st.NFrames()
	for _, c := range e.MovConds {
		if c.Depth == depth { // условия своей процедуры: переменные – её кадра
			if !c.Done {
				c.Keys, c.Done = e.movTaint(c.Cond, st, true), true // раз на исполнение ветки
			}
			keys = mvAddNew(keys, c.Keys)
		}
	}
	return keys
}

// MovResetKeys – movResetKeys для разделов исполнения (statements, calls).
func (e *Engine) MovResetKeys(st *base.State) []string { return e.movResetKeys(st) }

// movSetBy – {stage, kind, at, assumed?, data?} mov_col_set и mov_attr_set: этап журнала, «Модуль.Процедура» вызова,
// ключи допущений, реквизиты документа, от которых зависело присвоенное (MovSetData).
func (e *Engine) movSetBy(keys, data []string) *Dict {
	out := NewDict()
	if tr := e.Trace; tr != nil && tr.stageNow.Ok {
		stage := tr.Stages[tr.stageNow.V]
		out.Set("stage", dictGet(stage, "name"))
		out.Set("kind", dictGet(stage, "kind"))
	}
	if frames := e.movFrames(); len(frames) > 0 {
		var parts []string
		for _, x := range frames[len(frames)-1].([]any) {
			parts = append(parts, x.(string))
		}
		out.Set("at", strings.Join(parts, "."))
	}
	if len(keys) > 0 {
		l := make([]any, len(keys))
		for i, k := range keys {
			l[i] = k
		}
		out.Set("assumed", l)
	}
	if len(data) > 0 {
		l := make([]any, len(data))
		for i, k := range data {
			l[i] = k
		}
		out.Set("data", l)
	}
	return out
}

// MovColSet – mov_col_set: Код присвоил колонку key строки (тело b) табличной части объекта до проведения значение v:
// кто – последний → mov_cols_by[«ТЧ.Колонка»] = {stage – этап журнала, kind – его вид, at – «Модуль.Процедура»,
// assumed – режим допущений, присвоено пустое под условием над данными на допущениях: их ключи (mov_reset_keys)}. Не
// строка табличной части объекта – ничего.
func (e *Engine) MovColSet(b *base.Props, key string, st *base.State, v base.Value) {
	vt, isColl := mvOpt(b, "\x00vt").(*base.Coll)
	if !isColl {
		return
	}
	ts, ok := mvOpt(st.R(vt).P(), "\x00ts").(string)
	if !ok {
		return
	}
	tm, _ := e.Meta.TS.Get(ts)
	if tm == nil {
		return
	}
	cn := ""
	for _, c := range tm.Cols.Keys() {
		if py.Lower(c) == key {
			cn = c
			break
		}
	}
	if cn == "" {
		return
	}
	var keys []string
	var fst *base.State // Python – filled(v) без пути: коллекция в колонке – AttributeError (PYBUGS.md)
	if base.Ext {
		fst = st // (base.Ext) заполненность коллекции – по её строкам на этом пути
	}
	if e.Assume && len(e.MovConds) > 0 && e.Rt().Filled(v, fst) == false {
		keys = e.movResetKeys(st)
	}
	e.MovColsBy.Set(ts+"."+cn, e.movSetBy(keys, e.MovSetData(OptStr{})))
}

// MovAttrSet – mov_attr_set: Код присвоил реквизиту шапки key (в нижнем регистре) до проведения в режиме допущений:
// кто – последний, и ключи допущений его значения – данные правой части и условия своей процедуры над данными на
// допущениях → mov_cols_by[«Реквизит»] = {stage, kind, at, assumed?, data?}, как у колонок (mov_col_set).
func (e *Engine) MovAttrSet(key string, st *base.State, keys []string) {
	an := ""
	for _, n := range e.Meta.Attrs.Keys() {
		if py.Lower(n) == key {
			an = n
			break
		}
	}
	if an == "" {
		return
	}
	e.MovColsBy.Set(an, e.movSetBy(mvUniq(keys), e.MovSetData(OptStr{key, true})))
}

// MovSetData – mov_set_data: От каких реквизитов документа зависело, что код присвоил реквизит key (колонку – None)
// именно так: входы условий, под которыми присвоено (CondDep), и имени цели «Объект[Имя] = ...» (MovTgt – журнал
// выражения цели), – прочитанные и пришедшие через данные (метка IN потока: имя – элемент массива, который модуль
// собрал под условием над операцией; ERP «Перед записью» очищает реквизиты, которые хозяйственная операция не
// использует) → имена реквизитов по алфавиту, кроме key.
func (e *Engine) MovSetData(key OptStr) []string {
	attrs := map[string]string{}
	for _, n := range e.Meta.Attrs.Keys() {
		attrs[py.Lower(n)] = n
	}
	var toks []Tok
	for _, s := range e.CondDep {
		toks = append(toks, s.Items()...)
	}
	if e.MovTgt.Ok {
		for _, d := range e.DepLog[e.MovTgt.V:] {
			toks = append(toks, d.T)
		}
	}
	out := NewSet[string]()
	for _, t := range toks {
		if n, ok := attrs[t.Key]; ok && t.Kind == "attr" && (!key.Ok || t.Key != key.V) {
			out.Add(n)
		}
	}
	return slices.Sorted(slices.Values(out.Items()))
}
