// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/provenance.py
package rt

import (
	"fmt"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Откуда значения таблиц значений при нажатиях аналитика. Результат запроса и временная таблица помнят, каким запросом
// пакета получены (разбор dcs.select), где в коде исполнен пакет, с какими параметрами и какие строки вышли («\x00qsrc»
// у результата, qTsrc – временные таблицы по имени). Таблица значений несёт это дальше: Выгрузить, Скопировать,
// СкопироватьКолонки, временное хранилище, таблица-параметр следующего запроса. Когда код присваивает колонке строки
// таблицы формы значение колонки другой строки («НоваяСтрокаИтог.НачатьНеРанее = СтрокаИзделия.ДатаЗапуска»), журнал
// нажатий получает путь этой колонки до таблиц базы: выражение колонки в каждом запросе, временные таблицы,
// таблицы-параметры, значения параметров и строк на этих данных. Пишется только при нажатиях аналитика (PressLogging)
// – прогоны мастера и регрессия его не видят.

const (
	srcDepth  = 10 // SRC_DEPTH: запросов и таблиц на пути колонки – не больше
	srcNodes  = 40 // SRC_NODES: узлов пути одной колонки – не больше
	srcValues = 3  // SRC_VALUES: различных значений колонки на этих данных – не больше
)

// QSrcInfo – источник запроса пакета (q_src_batch): разбор (nil – не разобран), ПОМЕСТИТЬ ("" – None), где исполнен
// пакет, параметры, временные таблицы прошлых пакетов, пакет и место в нём, строки (nil – не по строкам), текст, ветви
// ВЫБОР по строкам (nil – нет).
type QSrcInfo struct {
	Sel    QQuery
	Into   string
	At     string
	Line   int
	Params *py.Dict[string, base.Value]
	Temps  *py.Dict[string, *QSrcInfo]
	Batch  *[]*QSrcInfo
	I      int
	Known  *QKnown
	Text   string
	Cases  map[*base.Value][]int
}

// qParsed – запрос пакета для q_src_batch: (разбор | nil, ПОМЕСТИТЬ, УНИЧТОЖИТЬ, текст).
type qParsed struct {
	sel           QQuery
	into, dropped string
	text          string
}

// pvJSON – _jsonable: разбор выражения запроса (кортежи) → JSON (списки); неизвестное – текстом.
func pvJSON(e base.Value) any {
	switch x := e.(type) {
	case base.Tuple:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = pvJSON(y)
		}
		return out
	case base.QCols:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = pvJSON(y)
		}
		return out
	case nil, string, int64, float64, bool:
		return x
	}
	return fmt.Sprint(e)
}

// pvChildren – элементы кортежа или списка выражения.
func pvChildren(e base.Value) []base.Value {
	switch x := e.(type) {
	case base.Tuple:
		return x
	case base.QCols:
		out := make([]base.Value, len(x))
		for i, y := range x {
			out[i] = y
		}
		return out
	}
	return nil
}

// pvCaseNodes – _case_nodes: ВЫБОР в выражении – по порядку обхода (сначала сам, затем вложенные): так их находит и
// слой слов.
func pvCaseNodes(e base.Value, out []base.Tuple) []base.Tuple {
	if t, ok := e.(base.Tuple); ok && len(t) > 0 && t[0] == "case" {
		out = append(out, t)
	}
	for _, x := range pvChildren(e) {
		switch x.(type) {
		case base.Tuple, base.QCols:
			out = pvCaseNodes(x, out)
		}
	}
	return out
}

// pvHasAgg – _has_agg: в выражении есть агрегатная функция (МИНИМУМ, СУММА...).
func pvHasAgg(e base.Value) bool {
	if t, ok := e.(base.Tuple); ok && len(t) > 0 && t[0] == "agg" {
		return true
	}
	for _, x := range pvChildren(e) {
		switch x.(type) {
		case base.Tuple, base.QCols:
			if pvHasAgg(x) {
				return true
			}
		}
	}
	return false
}

// srcTemp – src_temp: источник временной таблицы name для запроса src: раньше в том же пакете, иначе – из прошлых
// пакетов.
func srcTemp(src *QSrcInfo, name string) *QSrcInfo {
	low := py.Lower(name)
	batch := (*src.Batch)[:src.I]
	for i := len(batch) - 1; i >= 0; i-- {
		if py.Lower(batch[i].Into) == low {
			return batch[i]
		}
	}
	got, _ := src.Temps.Get(low)
	return got
}

// qSrcBatch – q_src_batch: пакет запроса при нажатии аналитика → [источник каждого запроса пакета]. Временные
// таблицы, которые пакет поместил, – в qTsrc (по имени, как их видят следующие пакеты того же сеанса).
func (e *Engine) qSrcBatch(stmts []qParsed, params *py.Dict[string, base.Value]) []*QSrcInfo {
	if e.qTsrc == nil {
		e.qTsrc = py.NewDict[string, *QSrcInfo]()
	}
	reg := e.qTsrc
	temps0 := reg.Copy()
	batch := &[]*QSrcInfo{}
	at, line := e.Place(), e.CurLine
	for _, x := range stmts {
		src := &QSrcInfo{Sel: x.sel, Into: x.into, At: at, Line: line, Params: params, Temps: temps0, Batch: batch,
			I: len(*batch), Text: x.text}
		*batch = append(*batch, src)
		if x.dropped != "" {
			reg.Delete(py.Lower(x.dropped))
		}
		if x.into != "" {
			reg.Set(py.Lower(x.into), src)
		}
	}
	return *batch
}

// qSrcPut – q_src_put: результат запроса пакета → он же с источником («\x00qsrc»); known – его строки, если исполнен
// по строкам.
func qSrcPut(res base.Value, src *QSrcInfo, known *QKnown) {
	src.Known = known
	if c, ok := res.(*base.Coll); ok && c.B.P() != nil {
		c.B.P().Set("\x00qsrc", base.H(src))
	}
}

// qSrcOf – st.r(c).d.get("\x00qsrc")[1]: источник таблицы, выборки или результата запроса | nil.
func qSrcOf(c *base.Coll, st *base.State) *QSrcInfo {
	p := st.R(c).P()
	if p == nil {
		return nil
	}
	en, ok := p.Get("\x00qsrc")
	if !ok {
		return nil
	}
	src, _ := en.V.(*QSrcInfo)
	return src
}

// QSrcTouch – q_src_touch: код присвоил колонке строки таблицы значений своё значение (после запроса): колонка – уже
// не из запроса.
func (e *Engine) QSrcTouch(row *base.Coll, key string, st *base.State) {
	en, ok := st.R(row).P().Get("\x00vt")
	if !ok {
		return
	}
	vt, isColl := en.V.(*base.Coll)
	if !isColl {
		return
	}
	if e.qTouched == nil {
		e.qTouched = map[int64]*py.Dict[string, *Dict]{}
	}
	cols := e.qTouched[vt.UID]
	if cols == nil {
		cols = py.NewDict[string, *Dict]()
		e.qTouched[vt.UID] = cols
	}
	if !cols.Has(key) {
		cols.Set(key, NewDict("at", e.Place(), "line", e.CurLine))
	}
}

// pvCall – self.trace.n if self.trace is not None else None.
func (e *Engine) pvCall() any {
	if e.Trace != nil {
		return e.Trace.N
	}
	return nil
}

// PressCell – press_cell: присваивание колонке строки таблицы формы при нажатии (Строка.Колонка = выражение) – в
// журнал нажатия (cols): таблица, колонка, место в коде, значение, сколько раз; откуда значение – путь колонки, которую
// читает правая часть (Строка.Колонка другой таблицы значений, выборки), до таблиц базы (srcColumn). Одно место – одна
// запись (код идёт по строкам в цикле).
func (e *Engine) PressCell(row *base.Coll, key, text string, v base.Value, st *base.State) {
	en, _ := st.R(row).P().Get("\x00vt")
	vt := en.V.(*base.Coll)
	root := base.InTree(vt, st)
	if root == nil {
		root = vt
	}
	path, ok := e.formTablePath(root, st)
	if !ok {
		return
	}
	rec := e.Pressed[len(e.Pressed)-1]
	log, _ := dictGet(rec, "cols").([]*Dict)
	if !rec.Has("cols") {
		log = []*Dict{}
		rec.Set("cols", log)
	}
	at, line := e.Place(), e.CurLine
	for _, x := range log {
		if dictGet(x, "at") == at && dictGet(x, "line") == line && dictGet(x, "table") == path &&
			py.Lower(dictGet(x, "col").(string)) == key {
			x.Set("n", dictGet(x, "n").(int)+1)
			return
		}
	}
	entry := NewDict("table", path, "col", text, "at", at, "line", line, "n", 1, "v", e.ValueText(v, st),
		"call", e.pvCall())
	if rhs, isM := e.rhsAst.(*bsl.M); isM {
		if n, isN := rhs.X.(*bsl.N); isN {
			bv, _ := st.Frame().Get(n.Key) // локальная переменная – без журнала чтений (как name)
			var src *QSrcInfo
			if bc, isColl := bv.(*base.Coll); isColl && bc.Kind == "p:vtrow" {
				ben, _ := st.R(bc).P().Get("\x00vt")
				bvt := ben.V.(*base.Coll)
				src = qSrcOf(bvt, st)
				if cols := e.qTouched[bvt.UID]; cols != nil {
					if touched, ok := cols.Get(rhs.Key); ok && touched != nil {
						entry.Set("from_code", touched) // колонку той таблицы код поставил сам после запроса
					}
				}
			} else if isColl && bc.Kind == "p:qsel" {
				src = qSrcOf(bc, st)
			}
			entry.Set("rhs", NewDict("var", n.Name, "col", rhs.Name))
			if src != nil {
				budget := srcNodes
				entry.Set("src", e.srcColumn(src, rhs.Name, st, 0, &budget))
			}
		}
	}
	rec.Set("cols", append(log, entry))
}

// rowSrc – колонка таблицы, которую код собрал из строк запроса (\x00rowsrc): источник запроса, место в коде.
type rowSrc struct {
	src  *QSrcInfo
	at   string
	line int
}

// rowVt – st.r(row).d["\x00vt"][1]: таблица строки таблицы значений (nil – не коллекция).
func rowVt(row *base.Coll, st *base.State) *base.Coll {
	en, ok := st.R(row).P().Get("\x00vt")
	if !ok {
		py.Throw("KeyError", py.ReprStr("\x00vt"))
	}
	vt, _ := en.V.(*base.Coll)
	return vt
}

// rowSrcs – st.r(vt).d.get("\x00rowsrc")[1]: колонки таблицы, собранной кодом из строк запроса | nil.
func rowSrcs(vt *base.Coll, st *base.State) *py.Dict[string, rowSrc] {
	if vt == nil || st.R(vt).P() == nil {
		return nil
	}
	en, ok := st.R(vt).P().Get("\x00rowsrc")
	if !ok {
		return nil
	}
	got, _ := en.V.(*py.Dict[string, rowSrc])
	return got
}

// rowQsrc – row_qsrc: строка таблицы значений или выборка → источник запроса, из которого её колонки (\x00qsrc) | nil.
func rowQsrc(row base.Value, st *base.State) *QSrcInfo {
	c, ok := row.(*base.Coll)
	if !ok {
		return nil
	}
	switch c.Kind {
	case "p:vtrow":
		if vt := rowVt(c, st); vt != nil {
			return qSrcOf(vt, st)
		}
	case "p:qsel":
		return qSrcOf(c, st)
	}
	return nil
}

// rowColsrc – row_colsrc: колонка col строки row → источник запроса этой колонки: таблица из запроса (rowQsrc) или
// таблица, которую код собрал из строк запроса (\x00rowsrc: ЗаполнитьЗначенияСвойств, pressRowfill) | nil.
func rowColsrc(row base.Value, col string, st *base.State) *QSrcInfo {
	if q := rowQsrc(row, st); q != nil {
		return q
	}
	if c, ok := row.(*base.Coll); ok && c.Kind == "p:vtrow" {
		if got, ok := rowSrcs(rowVt(c, st), st).Get(py.Lower(col)); ok {
			return got.src
		}
	}
	return nil
}

// pressRowfill – press_rowfill: ЗаполнитьЗначенияСвойств(строка таблицы, строка запроса | строка таблицы, собранной из
// запроса) при нажатии аналитика: таблица-приёмник помнит, из какого запроса каждая её колонка (\x00rowsrc – по ней
// путь колонки идёт дальше, когда таблица станет параметром запроса, srcColumn); строка табличной части объекта,
// который заполняет его модуль (объект набора: «Обработка заполнения» созданного документа), – в журнал нажатия
// (rows): объект, табличная часть, место в коде, сколько раз, путь каждой колонки до таблиц базы (лента колонки
// 1Yes.Flow: откуда значение по строкам). Одно место – одна запись (код идёт по строкам в цикле).
func (e *Engine) pressRowfill(dst, src *base.Coll, names []string, st *base.State) {
	dvt := rowVt(dst, st)
	if dvt == nil || st.R(dvt).P() == nil {
		return
	}
	at, line := e.Place(), e.CurLine
	srcs := py.NewDict[string, *QSrcInfo]()
	for _, n := range names {
		if q := rowColsrc(src, n, st); q != nil {
			srcs.Set(n, q)
		}
	}
	if srcs.Len() > 0 {
		have := rowSrcs(dvt, st)
		all := py.NewDict[string, rowSrc]()
		for k, v := range have.All() {
			all.Set(k, v)
		}
		fresh := false
		for n, q := range srcs.All() {
			if !have.Has(n) {
				all.Set(n, rowSrc{q, at, line})
				fresh = true
			}
		}
		if fresh {
			st.W(dvt).P().Set("\x00rowsrc", base.H(all))
		}
	}
	own, _ := st.Obj.Get("\x00set")
	if t, isT := own.(base.Tuple); own == nil || isT && len(t) == 0 {
		return
	}
	ot, isT := own.(base.Tuple)
	if !isT {
		py.Throw("TypeError", "'"+base.PyTypeName(own)+"' object is not subscriptable")
	}
	kind, proper := ot[0].(string), ot[1].(string)
	var tmeta *py.Dict[string, *meta.TS]
	if m := e.metaRtOf(kind, proper); m != nil {
		tmeta = m.TS
	}
	tname := ""
	for k, x := range st.Obj.All() {
		if c, ok := x.(*base.Coll); ok && c.UID == dvt.UID {
			if n, ok := tsProper(tmeta, k); ok {
				tname = n
				break
			}
		}
	}
	if tname == "" {
		return
	}
	rec := e.Pressed[len(e.Pressed)-1]
	log, _ := dictGet(rec, "rows").([]any)
	if !rec.Has("rows") {
		log = []any{}
		rec.Set("rows", log)
	}
	for _, xv := range log {
		x := xv.(*Dict)
		if dictGet(x, "at") == at && dictGet(x, "line") == line && dictGet(x, "table") == tname {
			x.Set("n", dictGet(x, "n").(int)+1)
			return
		}
	}
	cols := map[string]string{}
	if m := e.metaRtOf(kind, proper); m != nil {
		if tm, ok := m.TS.Get(tname); ok && tm != nil && tm.Cols != nil {
			for c := range tm.Cols.All() {
				cols[py.Lower(c)] = c
			}
		}
	}
	// колонку строки-источника код поставил сам после запроса («Строка.Количество = ...»): место – в путь колонки
	var touched *py.Dict[string, *Dict]
	if src.Kind == "p:vtrow" {
		if svt := rowVt(src, st); svt != nil {
			touched = e.qTouched[svt.UID]
		}
	}
	paths := NewDict()
	for n, q := range srcs.All() {
		if cn, ok := cols[n]; ok {
			budget := srcNodes
			p := e.srcColumn(q, cn, st, 0, &budget)
			if t, ok := touched.Get(n); ok {
				p.Set("from_code", t)
			}
			paths.Set(cn, p)
		}
	}
	nm := make([]any, len(names))
	for i, n := range names {
		if cn, ok := cols[n]; ok {
			nm[i] = cn
		} else {
			nm[i] = n
		}
	}
	rec.Set("rows", append(log, NewDict("object", base.Get(base.RuKinds, kind, kind)+"."+proper, "table", tname,
		"at", at, "line", line, "n", 1, "names", nm, "cols", paths, "call", e.pvCall())))
}

// tsProper – {n.lower(): n for n in ts}.get(k): имя табличной части как в метаданных по ключу в нижнем регистре.
func tsProper(ts *py.Dict[string, *meta.TS], k string) (string, bool) {
	got, ok := "", false
	for n := range ts.All() {
		if py.Lower(n) == k {
			got, ok = n, true
		}
	}
	return got, ok
}

// formTablePath – form_table_path: таблица значений (дерево) – реквизит формы или табличная часть основного реквизита
// → путь данных («Имя» | «Объект.ТЧ»); ok false – таблица кода.
func (e *Engine) formTablePath(vt *base.Coll, st *base.State) (string, bool) {
	for k, x := range st.Mod.All() {
		if c, ok := x.(*base.Coll); ok && c.UID == vt.UID {
			if a, ok := e.Form.Attrs.Get(k); ok && a != nil && a.Name != "" {
				return a.Name, true
			}
			return k, true
		}
	}
	ts := map[string]string{}
	if e.Meta.Meta != nil {
		for n := range e.Meta.TS.All() {
			ts[py.Lower(n)] = n
		}
	}
	for k, x := range st.Obj.All() {
		if c, ok := x.(*base.Coll); ok && c.UID == vt.UID {
			if n, ok := ts[k]; ok {
				a, _ := e.Form.Attrs.Get(e.Form.Main)
				return a.Name + "." + n, true
			}
		}
	}
	return "", false
}

// srcText – src_text: значение на пути колонки словами; дата со временем – с часами (конец дня в условиях ВЫБОР).
func (e *Engine) srcText(v base.Value, st *base.State) string {
	if d, ok := v.(*base.Date); ok && strings.Trim(d.S[8:], "0") != "" {
		return d.S[6:8] + "." + d.S[4:6] + "." + d.S[:4] + " " + d.S[8:10] + ":" + d.S[10:12] + ":" + d.S[12:14]
	}
	return e.ValueText(v, st)
}

// srcColumn – src_column: колонка col запроса src → узел пути {col, at, line – где исполнен пакет, into – временная
// таблица, expr – выражение колонки (разбор dcs.select), params – значения параметров выражения, values – различные
// значения колонки на этих данных, rows, union – частей объединения, hits – у каждого ВЫБОР выражения (по порядку
// обхода) строк по ветвям [ветви..., ИНАЧЕ, неизвестно] | None, from: {путь поля выражения: узел источника}}. Узел
// источника: колонка временной таблицы, таблицы-параметра или вложенного запроса – такой же узел; таблица базы –
// {table, kind, name, field}; таблица-параметр, которую собрал код, – {code}; не прошли – {unknown}.
func (e *Engine) srcColumn(src *QSrcInfo, col string, st *base.State, depth int, budget *int) *Dict {
	*budget--
	sel := src.Sel
	var cols []querylin.PartCol
	if sel != nil {
		cols = querylin.Cols(sel, col)
	}
	var part QPart
	var ex base.Tuple
	for _, c := range cols {
		if c.Expr != nil {
			part, ex = c.Part, c.Expr
			break
		}
	}
	if ex == nil {
		why := "запрос не разобран"
		if sel != nil {
			why = "колонки нет в запросе"
		}
		return NewDict("col", col, "unknown", why)
	}
	node := NewDict("col", col, "at", src.At, "line", src.Line, "expr", pvJSON(ex))
	if src.Into != "" {
		node.Set("into", src.Into)
	}
	if len(cols) > 1 {
		node.Set("union", len(cols))
	}
	params := NewDict()
	seenPar := map[string]bool{}
	for _, x := range querylin.Walk(ex, "par") {
		p, _ := x.(string)
		if seenPar[p] {
			continue
		}
		seenPar[p] = true
		var v base.Value = base.U
		if got, ok := src.Params.Get(py.Lower(p)); ok {
			v = got
		}
		// имя параметра – как в тексте запроса (разбор даёт нижний регистр): «ТекущаяДата»
		name := p
		if re, err := pyre.Compile(`&(`+pyre.Escape(p)+`)(?![\wЁё])`, pyre.I); err == nil {
			if m := re.Search(src.Text); m != nil {
				name = m.Group(1)
			}
		}
		if _, isColl := v.(*base.Coll); isColl {
			params.Set(name, "таблица")
		} else {
			params.Set(name, e.srcText(v, st))
		}
	}
	if params.Len() > 0 {
		node.Set("params", params)
	}
	// ВЫБОР в выражении – сколько строк ушло в каждую ветвь (исполнение запроса, qEval): [ветви..., ИНАЧЕ, неизвестно]
	if len(src.Cases) > 0 {
		var hits []any
		some := false
		for _, c := range pvCaseNodes(ex, nil) {
			if h, ok := src.Cases[&c[0]]; ok {
				n := make([]any, len(h)) // список чисел Python: его читают дамп и лента колонки
				for i, x := range h {
					n[i] = int64(x)
				}
				hits = append(hits, n)
				some = true
			} else {
				hits = append(hits, nil)
			}
		}
		if some {
			node.Set("hits", hits)
		}
	}
	if len(part.Group) > 0 && pvHasAgg(ex) {
		var g []any
		for _, x := range part.Group {
			g = append(g, querylin.Text(x, nil))
		}
		node.Set("group", g) // агрегат – по строкам с одинаковыми
	}
	if known := src.Known; known != nil {
		idx := -1
		for i, c := range known.Cols {
			if c.(base.Tuple)[0] == py.Lower(col) {
				idx = i
				break
			}
		}
		if idx >= 0 {
			var uniq []any
			seen := map[string]bool{}
			for _, r := range known.Recs {
				t := e.srcText(r.(base.Tuple)[0].(base.Tuple)[idx], st)
				if !seen[t] {
					seen[t] = true
					uniq = append(uniq, t)
				}
			}
			if len(uniq) > srcValues {
				uniq = uniq[:srcValues]
			}
			if uniq == nil {
				uniq = []any{}
			}
			node.Set("values", uniq)
			node.Set("rows", len(known.Recs))
			if known.Partial {
				node.Set("partial", true)
			}
		}
	}
	if depth >= srcDepth {
		return node
	}
	froms := base.QFlat(part.From)
	alias := map[string]QSrc{}
	for _, f := range froms {
		if f.Alias != "" {
			alias[py.Lower(f.Alias)] = f
		}
	}
	deps := NewDict()
	seenPath := map[string]bool{}
	for _, x := range querylin.Walk(ex, "path") {
		path, _ := x.([]string)
		key := strings.Join(path, ".")
		if seenPath[key] {
			continue
		}
		seenPath[key] = true
		if *budget <= 0 {
			break
		}
		var f QSrc
		rest := path
		if len(path) >= 2 && alias[py.Lower(path[0])] != nil {
			f, rest = alias[py.Lower(path[0])], path[1:]
		} else if len(froms) == 1 {
			f = froms[0]
		}
		if f == nil || len(rest) == 0 {
			deps.Set(key, NewDict("unknown", "источник не найден"))
			continue
		}
		field := make([]any, len(rest))
		for i, r := range rest {
			field[i] = r
		}
		switch f.Kind {
		case "meta":
			m := f.Meta
			ru, ok := querylin.RU[m.Kind]
			if !ok {
				ru = m.Kind
			}
			table := ru + "." + m.Name
			if m.Sub != "" {
				table += "." + m.Sub
			}
			d := NewDict("table", table, "kind", m.Kind, "name", m.Name)
			if m.Sub != "" {
				d.Set("sub", m.Sub)
			}
			d.Set("field", field)
			if f.On != nil {
				d.Set("alias", pvOrNil(f.Alias))
				d.Set("join", pvOrNil(f.Join))
				d.Set("on", pvJSON(f.On))
			}
			deps.Set(key, d)
		case "temp":
			if t := srcTemp(src, f.Name); t != nil {
				deps.Set(key, e.srcColumn(t, rest[0], st, depth+1, budget))
			} else {
				deps.Set(key, NewDict("unknown", "временная таблица "+f.Name+" – откуда, неизвестно"))
			}
		case "sub":
			sub := *src
			sub.Sel, sub.Into, sub.Known = f.Query, "", nil
			deps.Set(key, e.srcColumn(&sub, rest[0], st, depth+1, budget))
		case "param":
			xv, _ := src.Params.Get(py.Lower(f.Name))
			var q *QSrcInfo
			if c, ok := xv.(*base.Coll); ok {
				q = qSrcOf(c, st)
			}
			// таблица, которую код собрал из строк другого запроса (ЗаполнитьЗначенияСвойств): колонка – из него
			var rs rowSrc
			hasRs := false
			if c, ok := xv.(*base.Coll); ok && q == nil {
				rs, hasRs = rowSrcs(c, st).Get(py.Lower(rest[0]))
			}
			switch {
			case q != nil:
				deps.Set(key, e.srcColumn(q, rest[0], st, depth+1, budget))
			case hasRs:
				d := e.srcColumn(rs.src, rest[0], st, depth+1, budget)
				d.Set("code_at", rs.at)
				d.Set("code_line", rs.line)
				deps.Set(key, d)
			default:
				deps.Set(key, NewDict("code", f.Name, "field", field))
			}
		default:
			k := f.Kind
			if k == "" {
				k = "источник"
			}
			deps.Set(key, NewDict("unknown", k))
		}
		if (f.Kind == "temp" || f.Kind == "sub" || f.Kind == "param") && f.On != nil {
			// присоединённая таблица (её строки может не быть)
			j := f.Join
			if j == "" {
				j = "inner"
			}
			d, _ := deps.Get(key)
			d.(*Dict).Set("join", j)
		}
	}
	if deps.Len() > 0 {
		node.Set("from", deps)
	}
	return node
}

// pvOrNil – строка, "" – None.
func pvOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}
