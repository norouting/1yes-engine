// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/dcs_values.py
package rt

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/mxl"
	"github.com/1yes-pro/engine/internal/py"
)

// Нажатия аналитика в форме обработки (пример мастера, sample["press"] – словарь): analyst_steps и что по ним видно –
// журнал нажатий (press_log), таблицы формы после нажатия (tables_now), флажки строк и правка ячеек.

// pressJSONInt – int(x) числа из JSON примера (целое, float с целым значением); ok false – не число.
func pressJSONInt(x any) (int, bool) {
	switch n := x.(type) {
	case int64:
		return int(n), true
	case int:
		return n, true
	case float64:
		return int(n), true
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// pressEqNum – x == n (число JSON примера, 1.0 == 1, как в Python).
func pressEqNum(x any, n int) bool {
	switch x.(type) {
	case int64, int, float64, *big.Int, bool:
		return py.Eq(x, int64(n))
	}
	return false
}

// pressTraceN – self.trace.n if self.trace is not None else None.
func (e *Engine) pressTraceN() any {
	if e.Trace != nil {
		return e.Trace.N
	}
	return nil
}

// pressPage – (ключ группы страниц, текущая страница) pages_now: страница – str() значения (сравнение до и после).
type pressPage struct {
	key  string
	page string
	v    base.Value
}

// AnalystSteps – analyst_steps: Аналитик в форме обработки после открытия идёт к результату (пример мастера,
// sample["press"] – словарь): plan = {"press": команда, "times": сколько раз нажать не больше, "tick": перед нажатием
// отметить флажки строк таблиц формы (TickRows), "edits": ячейки, которые аналитик правит перед нажатием номер before
// (EditCells), "until": тип ссылки объекта («документссылка.имя»), ради которого нажимают}. Нажатие – Press (пустые
// обязательные – пример, запросы к регистрам – записи примера). Хватит, когда объект until создан (Created), нажатия
// кончились или нажатие ничего не поменяло: страница та же, созданных нет.
func (e *Engine) AnalystSteps(st *base.State, plan *Dict) *base.State {
	e.Pressed = []*Dict{} // что стало после каждого нажатия (лента реквизита: шаги обработки) – в результат
	times := 1
	if t := dictGet(plan, "times"); truthy(t) {
		if n, ok := pressJSONInt(t); ok {
			times = n
		}
	}
	press, _ := dictGet(plan, "press").(string)
	for i := 0; i < times; i++ {
		ticked, edited := []any{}, []any{}
		if truthy(dictGet(plan, "tick")) {
			st = e.TickRows(st, &ticked)
		}
		var mine []*Dict
		if edits, ok := dictGet(plan, "edits").([]any); ok {
			for _, x := range edits {
				if d, ok := x.(*Dict); ok && pressEqNum(dictGet(d, "before"), i+1) {
					mine = append(mine, d)
				}
			}
		}
		if len(mine) > 0 {
			st = e.EditCells(st, mine, &edited)
		}
		created0, pages0 := len(e.Created), e.PagesNow(st)
		// вызовы журнала этого нажатия – [call, call_end): события нажатия (присваивания, запросы) по номеру вызова
		rec := NewDict("press", dictGet(plan, "press"), "n", int64(i+1), "renames", []any{}, "groups", []any{},
			"filters", []any{}, "ticked", ticked)
		if len(edited) > 0 {
			rec.Set("edited", edited)
		}
		rec.Set("sets", []any{})
		rec.Set("inserts", []any{})
		rec.Set("fills", []any{})
		rec.Set("created_before", int64(len(e.Created)))
		rec.Set("call", e.pressTraceN())
		e.Pressed = append(e.Pressed, rec)
		st = e.Press(st, press)
		rec.Set("call_end", e.pressTraceN())
		rec.Set("created", int64(len(e.Created)))
		rec.Set("tables", e.TablesNow(st, 20))
		pages := []any{}
		for _, p := range e.PagesNow(st) {
			var key any
			if it, ok := p.v.(*base.Item); ok {
				key = it.Key
			}
			pages = append(pages, []any{p.key, key})
		}
		rec.Set("pages", pages)
		if until := dictGet(plan, "until"); truthy(until) {
			hit := false
			for _, c := range e.Created {
				if dictGet(c, "type") == until {
					hit = true
					break
				}
			}
			if hit {
				break
			}
		}
		if len(e.Created) == created0 && slices.Equal(pressPageKeys(e.PagesNow(st)), pressPageKeys(pages0)) {
			e.SampleNotes = append(e.SampleNotes, "«"+press+"» (нажатие "+strconv.Itoa(i+1)+
				"): форма не изменилась – дальше не нажата")
			break
		}
	}
	return st
}

// pressPageKeys – pages_now для сравнения: ключ и str() страницы.
func pressPageKeys(ps []pressPage) []string {
	out := make([]string, 0, 2*len(ps))
	for _, p := range ps {
		out = append(out, p.key, p.page)
	}
	return out
}

// pressLog – press_log: Что код делает со значениями по пути к созданному объекту – в запись текущего нажатия аналитика
// (AnalystSteps) с местом в коде и номером вызова журнала (порядок с его событиями): переименование колонки таблицы
// значений, Свернуть, Выгрузить с отбором; sets – присваивание реквизиту созданного объекта («ДокументОбъект.Статус =
// ...»), inserts – ключ структуры (Вставить, присваивание полю: uid структуры), fills – ЗаполнитьЗначенияСвойств
// (приёмник и источник: вид и uid, какие свойства). По ним лента реквизита идёт от реквизита созданного объекта к
// колонке таблицы формы.
func (e *Engine) pressLog(kind string, data *Dict) {
	if len(e.Pressed) == 0 {
		return
	}
	rec := e.Pressed[len(e.Pressed)-1]
	d := data.Copy()
	d.Set("at", e.Place())
	d.Set("line", int64(e.CurLine))
	d.Set("call", e.pressTraceN())
	l, ok := rec.Get(kind)
	if !ok {
		py.Throw("KeyError", py.ReprStr(kind))
	}
	rec.Set(kind, append(l.([]any), d))
}

// PressLogging – press_logging: идут нажатия аналитика (AnalystSteps): журнал нажатий пишется – иначе вызывающий
// значение не готовит.
func (e *Engine) PressLogging() bool { return len(e.Pressed) > 0 }

// pressTreeRows – tree_rows(cont, st, True, levels, lvl): строки дерева по порядку с подчинёнными; levels – уровень
// каждой строки (0 – верхний).
func (e *Engine) pressTreeRows(cont *base.Coll, st *base.State, levels *[]any, lvl int) ([]base.Value, int8) {
	rb := st.R(base.VtRows(cont, st))
	out, unsure := []base.Value{}, rb.Partial
	for _, r := range dcrElems(rb) {
		out = append(out, r)
		if levels != nil {
			*levels = append(*levels, int64(lvl))
		}
		if en, ok := dcrProps(dcvColl(r), st).Get("\x00kids"); ok {
			got, u := e.pressTreeRows(en.V.(*base.Coll), st, levels, lvl+1)
			out = append(out, got...)
			if unsure == 0 {
				unsure = u
			}
		}
	}
	return out, unsure
}

// TablesNow – tables_now: Таблицы формы после нажатия: табличные части объекта и таблицы значений реквизитов формы →
// [{path («Объект.Имя» | «Имя»), rows, partial, cols: {колонка: [значения словами первых limit строк]}}].
func (e *Engine) TablesNow(st *base.State, limit int) []any {
	out := []any{}
	tsNames := map[string]string{}
	for _, n := range e.Meta.TS.Keys() {
		tsNames[py.Lower(n)] = n
	}
	for _, src := range []string{"obj", "mod"} {
		d := st.Obj
		if src == "mod" {
			d = st.Mod
		}
		keys, vals := slices.Clone(d.Keys()), slices.Clone(d.Values())
		for i, k := range keys {
			v, ok := vals[i].(*base.Coll)
			if !ok || v.Kind != "p:vt" {
				continue
			}
			tree := base.InTree(v, st)
			if tree != nil && tree != v {
				continue
			}
			// дерево (реквизит формы – дерево значений): строки по порядку, каждая – с подчинёнными; уровень строки – в
			// levels (0 – верхний)
			var levels *[]any
			var rows []base.Value
			unsure := false
			if tree == v {
				levels = &[]any{}
				var u int8
				rows, u = e.pressTreeRows(v, st, levels, 0)
				unsure = u != 0
			} else {
				rows, unsure = e.Iterate(v, st)
			}
			var names []base.Value
			if cc, ok := base.Prop(v, "колонки", nil, st).(*base.Coll); ok {
				for _, c := range dcrElems(st.R(cc)) {
					names = append(names, base.Prop(c, "имя", nil, st))
				}
			} else {
				py.Throw("AttributeError", "'NoneType' object has no attribute 'b'")
			}
			name := k
			if src == "obj" {
				if n, ok := tsNames[k]; ok {
					name = n
				}
			} else if a, _ := e.Form.Attrs.Get(k); a != nil && a.Name != "" {
				name = a.Name
			}
			head := rows[:min(limit, len(rows))]
			cols := py.NewDict[string, []base.Value]()
			for _, n := range names {
				s, ok := n.(string)
				if !ok {
					continue
				}
				vs := make([]base.Value, 0, len(head))
				for _, r := range head {
					vs = append(vs, e.Member(r, py.Lower(s), s, st))
				}
				cols.Set(s, vs)
			}
			tpath := name
			if src == "obj" {
				ma, ok := e.Form.Attrs.Get(e.Form.Main)
				if !ok {
					py.Throw("KeyError", py.ReprStr(e.Form.Main))
				}
				tpath = ma.Name + "." + name
			}
			// колонки, которые пользователь может править (EditCells), – аналитику тоже
			edit := []any{}
			for _, n := range cols.Keys() {
				if e.CellClosed(tpath, n, st) == "" {
					edit = append(edit, n)
				}
			}
			texts, cells := NewDict(), NewDict()
			for n, vs := range cols.All() {
				t, c := make([]any, len(vs)), make([]any, len(vs))
				for j, x := range vs {
					t[j], c[j] = e.ValueText(x, nil), e.CellText(x)
				}
				texts.Set(n, t)
				cells.Set(n, c)
			}
			item := NewDict("path", tpath, "rows", int64(len(rows)), "partial", unsure, "cols", texts, "cells", cells)
			if levels != nil {
				item.Set("levels", (*levels)[:min(limit, len(*levels))])
			}
			if len(edit) > 0 {
				item.Set("edit", edit)
			}
			out = append(out, item)
		}
	}
	keys, vals := slices.Clone(st.Mod.Keys()), slices.Clone(st.Mod.Values())
	for i, k := range keys {
		// динамический список реквизита формы: строки, которые платформа покажет, – запросом списка; не вычислили –
		// таблицы нет (строки неизвестны)
		v, ok := vals[i].(*base.Coll)
		if !ok || v.Kind != "p:dynlist" {
			continue
		}
		got := e.dynlistRows(v, st, limit)
		if got == nil {
			continue
		}
		texts, cells := NewDict(), NewDict()
		for j, c := range got.cols {
			t, cl := make([]any, len(got.rows)), make([]any, len(got.rows))
			for r, row := range got.rows {
				t[r], cl[r] = e.ValueText(row[j], nil), e.CellText(row[j])
			}
			texts.Set(c[1], t)
			cells.Set(c[1], cl)
		}
		path := k
		if a, _ := e.Form.Attrs.Get(k); a != nil && a.Name != "" {
			path = a.Name
		}
		out = append(out, NewDict("path", path, "rows", int64(got.n), "partial", got.partial, "cols", texts,
			"cells", cells))
	}
	return out
}

// dynRows – итог dynlist_rows: колонки (в нижнем регистре, имя), строки – значения первых limit, всего, неполно.
type dynRows struct {
	cols    [][2]string
	rows    [][]base.Value
	n       int
	partial bool
}

// pathParts – части поля запроса ("path", части): список строк (разбор dcs) или кортеж (дерево запроса base.qtree,
// колонки «*» – queries_rows).
func pathParts(v base.Value) []string {
	if s, ok := v.([]string); ok {
		return s
	}
	t, _ := v.(base.Tuple)
	out := make([]string, len(t))
	for i, x := range t {
		out[i], _ = x.(string)
	}
	return out
}

// dynlistRows – dynlist_rows: Строки динамического списка (base.Dynlist), как их читает платформа для показа: запрос
// списка (текст при произвольном запросе, иначе – поля основной таблицы, dynlistText), отбор компоновщика – Настройки
// и ФиксированныеНастройки, элементы верхнего уровня и группы «И» – в условие ГДЕ частей запроса по выражению поля
// списка (qExtWhere), параметры – используемые значения параметров данных. Порядок строк – как вернул запрос (порядок
// списка не моделируется). nil – строки неизвестны: запрос не исполнился по известным строкам (записи базы примера,
// которые к чему-то привязаны: отбор по ссылке ...), отбор не по полю списка, «ИЛИ» / «НЕ», элементы неизвестны.
func (e *Engine) dynlistRows(v *base.Coll, st *base.State, limit int) *dynRows {
	comp := base.Prop(v, "компоновщикнастроек", nil, st)
	var flt []base.Tuple
	for _, part := range []string{"настройки", "фиксированныенастройки"} {
		got, ok := e.dcvFilter(base.Prop(base.Prop(comp, part, nil, st), "отбор", nil, st), st)
		if !ok {
			return nil
		}
		flt = append(flt, got...)
	}
	var flat func(items []base.Tuple) ([]base.Tuple, bool)
	flat = func(items []base.Tuple) ([]base.Tuple, bool) {
		var out []base.Tuple
		for _, it := range items {
			if it[0] == "grp" {
				if it[1] != "and" {
					return nil, false
				}
				sub, ok := flat(it[2].([]base.Tuple))
				if !ok {
					return nil, false
				}
				out = append(out, sub...)
			} else {
				out = append(out, it)
			}
		}
		return out, true
	}
	flt, ok := flat(flt)
	if !ok {
		return nil
	}
	var text base.Value
	if base.Prop(v, "произвольныйзапрос", false, st) == true {
		text = base.Prop(v, "текстзапроса", "", st)
	} else if s := e.dynlistText(base.Prop(v, "основнаятаблица", "", st)); s != "" {
		text = s
	}
	var stmts []dcs.Stmt
	if s, ok := text.(string); ok && py.Strip(s) != "" {
		stmts = dcs.Statements(s)
	}
	if len(stmts) != 1 || stmts[0].Drop {
		return nil
	}
	sel := dcs.Select(stmts[0].Text, stmts[0].Strings)
	if sel == nil {
		return nil
	}
	for _, c := range sel.Parts[0].Cols {
		if c[0] != "col" {
			return nil
		}
	}
	// поля списка – псевдонимы колонок первой части; выражение поля в каждой части – её колонка того же номера
	names := []string{}
	for _, c := range sel.Parts[0].Cols {
		n := ""
		if a, ok := c[1].(string); ok && a != "" {
			n = a
		} else if x, ok := c[2].(base.Tuple); ok && x[0] == "path" {
			ps := pathParts(x[1])
			n = ps[len(ps)-1]
		}
		names = append(names, py.Lower(n))
	}
	decls := []*py.Dict[string, string]{}
	for _, p := range sel.Parts {
		decl := py.NewDict[string, string]()
		for i, n := range names {
			if i >= len(p.Cols) {
				break
			}
			c := p.Cols[i]
			if x, ok := c[2].(base.Tuple); n != "" && c[0] == "col" && ok && x[0] == "path" {
				decl.Set(n, strings.Join(pathParts(x[1]), "."))
			}
		}
		decls = append(decls, decl)
	}
	ext := py.NewDict[string, any]()
	for _, f := range flt {
		path := f[1].(string)
		low := py.Lower(path)
		head, rest, _ := strings.Cut(low, ".")
		if !decls[0].Has(head) || ext.Has(low) {
			return nil
		}
		_, tail, _ := strings.Cut(path, ".")
		for _, decl := range decls {
			if d, ok := decl.Get(head); ok && rest != "" {
				decl.Set(low, d+"."+tail)
			}
		}
		ext.Set(low, base.Tuple{f[2], f[3]})
	}
	params := py.NewDict[string, base.Value]()
	pv := base.Prop(base.Prop(comp, "настройки", nil, st), "параметрыданных", nil, st)
	if items, ok := base.Prop(pv, "элементы", nil, st).(*base.Coll); ok {
		for _, x := range dcrElems(st.R(items)) {
			var n base.Value
			if _, ok := x.(*base.Coll); ok {
				n = base.Prop(x, "параметр", nil, st)
			}
			if s, ok := n.(string); ok {
				if base.Prop(x, "использование", false, st) == true {
					params.Set(py.Lower(s), base.Prop(x, "значение", nil, st))
				} else {
					params.Set(py.Lower(s), base.U)
				}
			}
		}
	}
	sTpl, sUsed, sDecl, sPlan := e.QExtTpl, e.QExtUsed, e.QExtDecl, e.QPlanRows
	e.QExtTpl, e.QExtUsed, e.QExtDecl, e.QPlanRows = ext, NewSet[string](), &[][]*py.Dict[string, string]{decls}, nil
	var res []base.Value
	var used *Set[string]
	var byRows []bool
	func() {
		defer func() { e.QExtTpl, e.QExtUsed, e.QExtDecl, e.QPlanRows = sTpl, sUsed, sDecl, sPlan }()
		res = e.QRun(text.(string), params, st)
		used, byRows = e.QExtUsed, e.QPlanRows
	}()
	if len(res) == 0 || len(byRows) == 0 || !byRows[len(byRows)-1] {
		return nil
	}
	for _, k := range ext.Keys() {
		if !used.Has(k) {
			return nil
		}
	}
	b := st.R(res[len(res)-1].(*base.Coll)).P()
	recs := recHidden(b, "\x00recs").(base.Tuple)
	out := &dynRows{n: len(recs), partial: b.Has("\x00partial")}
	for _, c := range recHidden(b, "\x00cols").(base.Tuple) {
		t := c.(base.Tuple)
		out.cols = append(out.cols, [2]string{t[0].(string), t[1].(string)})
	}
	for _, r := range recs[:min(limit, len(recs))] {
		out.rows = append(out.rows, slices.Clone([]base.Value(r.(base.Tuple)[0].(base.Tuple))))
	}
	return out
}

// dynlistText – dynlist_text: Запрос динамического списка без произвольного запроса: поля основной таблицы
// («Документ.Имя») – ссылка, стандартные реквизиты и реквизиты, как поля списка у платформы; основная таблица –
// документ или справочник, иначе "" – None (поля других видов не моделируются).
func (e *Engine) dynlistText(table base.Value) string {
	t, _ := table.(string)
	k, name, _ := strings.Cut(t, ".")
	kind := map[string]string{"документ": "Document", "справочник": "Catalog"}[py.Lower(k)]
	if kind == "" || name == "" {
		return ""
	}
	m := e.metaRtOf(kind, e.MetaProper(kind, py.Lower(name), name))
	if m == nil {
		return ""
	}
	var std []string
	if kind == "Document" {
		std = []string{"ПометкаУдаления", "Номер", "Дата", "Проведен"}
	} else {
		std = []string{"ПометкаУдаления", "Код", "Наименование"}
		if m.Hierarchical {
			std = append(std, "Родитель", "ЭтоГруппа")
		}
		if len(m.Owners) > 0 {
			std = append(std, "Владелец")
		}
	}
	lows := map[string]bool{}
	for _, s := range std {
		lows[py.Lower(s)] = true
	}
	fields := append([]string{"Ссылка"}, std...)
	for _, n := range m.Attrs.Keys() {
		if !lows[py.Lower(n)] {
			fields = append(fields, n)
		}
	}
	parts := make([]string, len(fields))
	for i, n := range fields {
		parts[i] = "\tТ." + n + " КАК " + n
	}
	return "ВЫБРАТЬ\n" + strings.Join(parts, ",\n") + "\nИЗ\n\t" + t + " КАК Т"
}

// CellText – cell_text: Значение в ячейке таблицы формы, как его показывает 1С (мастер форм: таблица после нажатий):
// пустое – пусто, строка – как есть, дата – ДД.ММ.ГГГГ (время – если есть), число – с группами разрядов, ссылка –
// представлением, перечисление – синонимом; булево – само (флажок или «Да» / «Нет» решает колонка формы); неизвестное –
// nil.
func (e *Engine) CellText(v base.Value) any {
	if v == base.U {
		return nil
	}
	switch x := v.(type) {
	case *base.Maybe:
		return nil
	case nil:
		return ""
	case *base.Ref:
		if x.Kind == "empty" {
			return ""
		}
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return ""
		}
		t := py.Slice(x.S, 8, 14)
		out := py.Slice(x.S, 6, 8) + "." + py.Slice(x.S, 4, 6) + "." + py.Slice(x.S, 0, 4)
		if strings.Trim(t, "0") != "" {
			out += " " + py.Slice(t, 0, 2) + ":" + py.Slice(t, 2, 4) + ":" + py.Slice(t, 4, 6)
		}
		return out
	case bool:
		return x
	case string:
		return x
	}
	if v == base.NULL {
		return ""
	}
	if base.Num(v) {
		return mxl.ValueText(pressIntIfWhole(base.Plain(v)), "")
	}
	if r, ok := v.(*base.Ref); ok && r.Kind == "enum" {
		// значение перечисления – синонимом из метаданных (ссылка из кода его не несёт), без синонима – как есть
		_, name, _ := strings.Cut(r.Type, ".")
		for _, x := range e.EnumList(name) {
			if py.Lower(x[0]) == py.Lower(r.Name) {
				if x[1] != "" {
					return x[1]
				}
				break
			}
		}
	}
	if r, ok := v.(*base.Ref); ok && r.Kind == "predef" {
		// предопределённый элемент – наименованием из метаданных (так его показывает 1С), иначе – представлением
		pref, low, _ := strings.Cut(r.Type, ".")
		title := ""
		if kind, ok := base.RefKind.Get(pref); ok {
			for _, x := range e.PredefItems(kind, e.MetaProper(kind, low, low)) {
				if py.Lower(x.Name) == r.Name {
					title = x.Description
					break
				}
			}
		}
		if title != "" {
			return title
		}
		if p, ok := r.Pres.(string); ok && p != "" {
			return p
		}
	}
	text := e.ValueText(v, nil)
	if text == "?" || text == "неизвестно" {
		return nil
	}
	return text
}

// pressIntIfWhole – int(v) if float(v).is_integer() else float(v).
func pressIntIfWhole(v base.Value) base.Value {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && !math.IsInf(x, 0) {
			if math.Abs(x) < 1<<62 {
				return int64(x)
			}
			b, _ := new(big.Float).SetFloat64(x).Int(nil)
			return b
		}
		return x
	case *big.Int:
		f, _ := new(big.Float).SetInt(x).Float64()
		if math.IsInf(f, 0) {
			py.Throw("OverflowError", "int too large to convert to float")
		}
		return x
	}
	return v
}

// PagesNow – pages_now: Текущие страницы групп страниц формы – было ли нажатие шагом вперёд (по ключу группы).
func (e *Engine) PagesNow(st *base.State) []pressPage {
	var out []pressPage
	for k, it := range e.Form.Items.All() {
		if it.Tag != "Pages" {
			continue
		}
		v := stmtGet(stmtItemProps(st, k), "текущаястраница", nil)
		out = append(out, pressPage{k, pressStr(v), v})
	}
	slices.SortFunc(out, func(a, b pressPage) int {
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return strings.Compare(a.page, b.page)
	})
	return out
}

// pressStr – str() текущей страницы для сравнения: элемент – по ключу, нет – None.
func pressStr(v base.Value) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case *base.Item:
		return "Item(key=" + py.ReprStr(x.Key) + ")"
	case string:
		return x
	}
	if v == base.U {
		return "U"
	}
	return canon.PyStr(v)
}

// pressDataPath – (it["xml"].get("DataPath") or "").
func pressDataPath(it *base.FormItem) string {
	if it == nil || it.XML == nil {
		return ""
	}
	s, _ := it.XML.Get("DataPath")
	return s
}

// pressBits – [b.lower() for b in path.split(".")].
func pressBits(path string) []string {
	out := strings.Split(path, ".")
	for i, b := range out {
		out[i] = py.Lower(b)
	}
	return out
}

// TickRows – tick_rows: Аналитик отмечает все строки таблиц формы: колонка-флажок с путём «Объект.ТЧ.Колонка» (или
// «Таблица.Колонка» реквизита формы), не скрытая, – Истина в каждой строке, как щелчок по каждому флажку; обработчик
// колонки при этом зовётся с Элементом, строка – текущая. → путь; что отметил – в out.
func (e *Engine) TickRows(st *base.State, out *[]any) *base.State {
	done := []string{}
	keys, items := slices.Clone(e.Form.Items.Keys()), slices.Clone(e.Form.Items.Values())
	for ki, key := range keys {
		it := items[ki]
		if it.Tag != "CheckBoxField" || stmtGet(stmtItemProps(st, key), "видимость", nil) == false {
			continue
		}
		bits := pressBits(pressDataPath(it))
		var vt base.Value
		col := ""
		switch {
		case len(bits) == 3 && bits[0] == e.Form.Main:
			vt, _ = st.Obj.Get(bits[1])
			col = bits[2]
		case len(bits) == 2:
			vt, _ = st.Mod.Get(bits[0])
			col = bits[1]
		default:
			continue
		}
		vc, ok := vt.(*base.Coll)
		if !ok || vc.Kind != "p:vt" {
			continue
		}
		rows := dcrElems(st.R(base.VtRows(vc, st)))
		n := 0
		// щелчок по флажку, как в 1С: значение – как его ставит платформа (булево – Истина, флажок с тремя
		// состояниями – 1), строка – текущая (ТекущиеДанные таблицы), обработчик ПриИзменении колонки – с Элементом
		var handler []string
		if e.Track && len(rows) <= base.TickHandlerMax {
			if hs, unk := e.ItemHandlers(key, "OnChange", st); !unk {
				handler = hs
			}
		}
		tbl := ""
		if len(handler) > 0 {
			want := bits[:len(bits)-1]
			for ti, tk := range keys {
				if items[ti].Tag == "Table" && slices.Equal(pressBits(pressDataPath(items[ti])), want) {
					tbl = tk
					break
				}
			}
		}
		for _, r := range rows {
			rc, ok := r.(*base.Coll)
			if !ok {
				py.Throw("AttributeError", "строка таблицы – не коллекция")
			}
			en, ok := st.R(rc).P().Get(col)
			if !ok || en.V == true {
				continue
			}
			_, isB := en.V.(bool)
			num := base.Num(en.V) && !isB
			if num && py.Eq(base.Plain(en.V), int64(1)) {
				continue
			}
			var on base.Value = true
			if num {
				on = int64(1)
			}
			st.W(rc).P().Set(col, base.Entry{Name: en.Name, V: on, Implicit: en.Implicit})
			n++
			if len(handler) > 0 && tbl != "" {
				st.Put(st.Items, tbl, stmtItemWith(stmtItemProps(st, tbl), "p:текущиеданные", r))
				e.HasCancel = false
				func() {
					_, end := e.Stage("ПриИзменении: "+it.Name, "форма")
					defer end()
					st, _ = e.RunItemEvent(key, "OnChange", []base.Value{&base.Item{Key: key}}, st)
				}()
			}
		}
		if n > 0 {
			done = append(done, it.Name+" – "+strconv.Itoa(n))
			if out != nil { // что отметил – в запись нажатия: путь колонки и сколько строк
				*out = append(*out, NewDict("path", pressDataPath(it), "rows", int64(n)))
			}
		}
	}
	if len(done) > 0 {
		e.SampleNotes = append(e.SampleNotes, "аналитик отметил строки: "+strings.Join(done, ", "))
	}
	return st
}

// ItemByPath – item_by_path: элемент формы с путём к данным path (без учёта регистра) → ключ | "".
func (e *Engine) ItemByPath(path string) string {
	low := py.Lower(path)
	for k, x := range e.Form.Items.All() {
		if py.Lower(pressDataPath(x)) == low {
			return k
		}
	}
	return ""
}

// CellClosed – cell_closed: Почему пользователь не может править колонку col таблицы формы path → причина | "" – может:
// элемент колонки и таблица видимы и не «Только просмотр» (свойства – как их оставил код).
func (e *Engine) CellClosed(path, col string, st *base.State) string {
	ckey, tkey := e.ItemByPath(path+"."+col), e.ItemByPath(path)
	if ckey == "" || tkey == "" {
		return "колонки нет на форме"
	}
	for _, k := range []string{ckey, tkey} {
		props := stmtItemProps(st, k)
		vis := e.InitialProp(k, "видимость", false)
		if x, ok := props.Get("видимость"); ok {
			vis = x
		}
		if vis == false {
			return "колонка скрыта"
		}
		ro := e.InitialProp(k, "толькопросмотр", false)
		if x, ok := props.Get("толькопросмотр"); ok {
			ro = x
		}
		if ro != false {
			return "колонка только для просмотра"
		}
	}
	return ""
}

// EditCells – edit_cells: Аналитик правит ячейки таблицы формы перед нажатием (пример мастера, plan["edits"]):
// [{"table": путь данных таблицы («Имя» реквизита формы | «Объект.ТЧ»), "row": номер строки верхнего уровня с 0, "col":
// колонка, "value": значение текстом, как его вводит пользователь}]. Как в 1С: правится только видимая и открытая
// колонка (её элемент и таблица не «Только просмотр»), значение – по типу колонки (Convert), строка становится текущей
// (ТекущиеДанные), затем обработчик ПриИзменении колонки с Элементом. Колонка закрыта, строки нет, значение не разобрано
// – ячейка не правится, причина – в заметке и в записи нажатия (out).
func (e *Engine) EditCells(st *base.State, edits []*Dict, out *[]any) *base.State {
	done := []string{}
	for _, ed := range edits {
		path, col, row := pressStrOr(dictGet(ed, "table")), pressStrOr(dictGet(ed, "col")), dictGet(ed, "row")
		bits := pressBits(path)
		var types []string
		var vt base.Value
		if len(bits) == 1 {
			vt, _ = st.Mod.Get(bits[0])
			if a, _ := e.Form.Attrs.Get(bits[0]); a != nil {
				for _, c := range a.Cols {
					if py.Lower(c.Name) == py.Lower(col) {
						types = c.Types
						break
					}
				}
			}
		} else if len(bits) == 2 && bits[0] == e.Form.Main {
			vt, _ = st.Obj.Get(bits[1])
			for n, ts := range e.Meta.TS.All() {
				if py.Lower(n) == bits[1] {
					if ts != nil {
						for cn, ca := range ts.Cols.All() {
							if py.Lower(cn) == py.Lower(col) {
								if ca != nil {
									types = ca.Types
								}
								break
							}
						}
					}
					break
				}
			}
		}
		ckey, tkey := e.ItemByPath(path+"."+col), e.ItemByPath(path)
		why := ""
		vc, isVt := vt.(*base.Coll)
		if !isVt || vc.Kind != "p:vt" || len(types) == 0 {
			why = "таблицы или колонки нет"
		} else {
			why = e.CellClosed(path, col, st)
		}
		var rows []base.Value
		if why == "" {
			rows = dcrElems(st.R(base.VtRows(vc, st)))
		}
		ri, isInt := pressRowIndex(row)
		if why == "" && !(isInt && 0 <= ri && ri < len(rows)) {
			why = "строки нет"
		}
		var v base.Value = base.U
		if why == "" {
			v = e.Convert(dictGet(ed, "value"), types, path+"."+col)
		}
		if why == "" && v == base.U {
			why = "значение не разобрано"
		}
		if why == "" {
			r := rows[ri].(*base.Coll)
			low := py.Lower(col)
			old, had := st.R(r).P().Get(low)
			name, impl := col, false
			if had {
				name, impl = old.Name, old.Implicit
			}
			st.W(r).P().Set(low, base.Entry{Name: name, V: v, Implicit: impl})
			handler, unk := e.ItemHandlers(ckey, "OnChange", st)
			if unk {
				handler = nil
			}
			st.Put(st.Items, tkey, stmtItemWith(stmtItemProps(st, tkey), "p:текущиеданные", r))
			if len(handler) > 0 {
				e.HasCancel = false
				it, _ := e.Form.Items.Get(ckey)
				func() {
					_, end := e.Stage("ПриИзменении: "+it.Name, "форма")
					defer end()
					st, _ = e.RunItemEvent(ckey, "OnChange", []base.Value{&base.Item{Key: ckey}}, st)
				}()
			}
		}
		rowText := canon.PyStr(row)
		if isInt {
			rowText = strconv.Itoa(ri + 1)
		}
		what := "не поправлена: " + why
		if why == "" {
			what = canon.PyStr(dictGet(ed, "value"))
		}
		done = append(done, path+"."+col+" строка "+rowText+" – "+what)
		if out != nil {
			rec := NewDict("path", path+"."+col, "row", row, "value", dictGet(ed, "value"))
			if why != "" {
				rec.Set("why", why)
			}
			*out = append(*out, rec)
		}
	}
	if len(done) > 0 {
		e.SampleNotes = append(e.SampleNotes, "аналитик поправил ячейки: "+strings.Join(done, ", "))
	}
	return st
}

// pressStrOr – str(x or "").
func pressStrOr(x any) string {
	if !truthy(x) {
		return ""
	}
	return canon.PyStr(x)
}

// pressRowIndex – isinstance(row, int): номер строки из JSON (целое; bool – тоже int Python).
func pressRowIndex(row any) (int, bool) {
	switch n := row.(type) {
	case int64:
		return int(n), true
	case int:
		return n, true
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
