// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/movements.py
package rt

import (
	"math/big"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Движения документа при проведении (режим movements). Без режима ядро движения объекта не ведёт: код тронул Движения –
// записи регистров движений неизвестны (movements_touched). В режиме (formcode.Run с Movements) Движения – как у
// платформы: коллекция наборов записей регистров RegisterRecords документа; набор – набор регистра (recset_method) со
// свойствами Записывать и ДополнительныеСвойства, Загрузить(ТаблицаЗначений), Выгрузить(); у нового документа наборы
// пусты. Записи, которые проведение пишет, – результат movements. Запросы проведения по самому документу читают данные
// прогона (MovOwnSrc, MovOwnRows); временные таблицы живут в менеджере запроса между пакетами (MovTempsIn,
// MovTempsOut).

// movementsState – поля раздела movements, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type movementsState struct {
	// mvFields – _mov_fields: регистр «Вид.Имя» → поля записи {имя в нижнем регистре: Имя}; nil – метаданных нет
	mvFields map[string]*py.Dict[string, string]
	// mvRowSetsCache – _mov_row_sets: блок → присваивания колонкам строк в нём (mov_row_sets)
	mvRowSetsCache map[ShadowKey][]mvRowSet
	movWhenState
}

// mvStdFields – _STD_FIELDS: стандартные поля записи регистра – их Загрузить переносит, даже если метаданные регистра
// не знают.
var mvStdFields = [][2]string{{"период", "Период"}, {"регистратор", "Регистратор"}, {"номерстроки", "НомерСтроки"},
	{"активность", "Активность"}, {"виддвижения", "ВидДвижения"}}

// mvInto – ПОМЕСТИТЬ имя запроса пакета (mov_temps_lost).
var mvInto = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\s+([\w.]+)`, pyre.I)

// ---------- служебные значения тел: «==» Python по содержимому (base.PyEqual) ----------

// mvTemps – «\x00temps» менеджера временных таблиц: {имя: (колонки, записи[, неполная])} (dict Python).
type mvTemps struct{ d *py.Dict[string, *QKnown] }

// mvLost – «\x00lost» менеджера: frozenset имён таблиц, которые пакет мог поместить, а их строки неизвестны (None –
// любые: значение nil).
type mvLost struct{ s *Set[string] }

// mvLin – «\x00lin»: откуда значения колонок – [часть объединения] (list Python, LinSelect).
type mvLin []*Dict

// mvPlin – «\x00plin» запроса: {параметр: источник} (dict Python).
type mvPlin struct{ d *py.Dict[string, *Dict] }

// mvTlin – «\x00tlin» менеджера: {временная таблица: [часть]} (dict Python).
type mvTlin struct{ d *py.Dict[string, []*Dict] }

func (x *mvTemps) PyEq(o base.Value) bool {
	y, ok := o.(*mvTemps)
	if !ok || x.d.Len() != y.d.Len() {
		return false
	}
	for k, a := range x.d.All() {
		b, ok := y.d.Get(k)
		if !ok || !mvQKnownEq(a, b) {
			return false
		}
	}
	return true
}

func (x *mvLost) PyEq(o base.Value) bool {
	y, ok := o.(*mvLost)
	if !ok || x.s.Len() != y.s.Len() {
		return false
	}
	for _, k := range x.s.Items() {
		if !y.s.Has(k) {
			return false
		}
	}
	return true
}

func (x mvLin) PyEq(o base.Value) bool {
	y, ok := o.(mvLin)
	return ok && mvEq([]*Dict(x), []*Dict(y))
}

func (x *mvPlin) PyEq(o base.Value) bool {
	y, ok := o.(*mvPlin)
	if !ok || x.d.Len() != y.d.Len() {
		return false
	}
	for k, a := range x.d.All() {
		b, ok := y.d.Get(k)
		if !ok || !mvEq(a, b) {
			return false
		}
	}
	return true
}

func (x *mvTlin) PyEq(o base.Value) bool {
	y, ok := o.(*mvTlin)
	if !ok || x.d.Len() != y.d.Len() {
		return false
	}
	for k, a := range x.d.All() {
		b, ok := y.d.Get(k)
		if !ok || !mvEq(a, b) {
			return false
		}
	}
	return true
}

// PyEq – «==» кортежа (части, разделитель) mov_join (TextParts в «\x00textparts» запроса).
func (t *TextParts) PyEq(o base.Value) bool {
	u, ok := o.(*TextParts)
	return ok && t.Sep == u.Sep && mvEq(t.Parts, u.Parts)
}

// mvQKnownLen – длина кортежа Python (колонки, записи[, неполные[, допущения]]).
func mvQKnownLen(q *QKnown) int {
	switch {
	case q.Taint != nil:
		return 4
	case q.Partial:
		return 3
	}
	return 2
}

// mvQKnownEq – «==» кортежей временных таблиц.
func mvQKnownEq(a, b *QKnown) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || mvQKnownLen(a) != mvQKnownLen(b) || a.Partial != b.Partial {
		return false
	}
	return base.Eq(a.Cols, b.Cols) && base.Eq(a.Recs, b.Recs) && slices.Equal(a.Taint, b.Taint)
}

// mvEq – «==» Python данных раздела: словари (без порядка ключей), списки, значения base.
func mvEq(a, b any) bool {
	switch x := a.(type) {
	case *Dict:
		y, ok := b.(*Dict)
		if !ok {
			return false
		}
		if x == y {
			return true
		}
		if x.Len() != y.Len() {
			return false
		}
		for k, v := range x.All() {
			w, ok := y.Get(k)
			if !ok || !mvEq(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !mvEq(x[i], y[i]) {
				return false
			}
		}
		return true
	case []*Dict:
		y, ok := b.([]*Dict)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !mvEq(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return base.Is(a, b) || base.Eq(a, b)
}

// ---------- помощники: чтение тел как в Python ----------

// mvR – st.r(v): тело коллекции; не коллекция – AttributeError, как у Python.
func mvR(st *base.State, v base.Value) *base.Body {
	c, ok := v.(*base.Coll)
	if !ok {
		py.Throw("AttributeError", "'"+base.PyTypeName(v)+"' object has no attribute 'b'")
	}
	return st.R(c)
}

// mvProps – .d тела как словарь свойств; список – AttributeError у .get, как у Python.
func mvProps(b *base.Body) *base.Props {
	p := b.P()
	if p == nil {
		py.Throw("AttributeError", "'list' object has no attribute 'get'")
	}
	return p
}

// mvItem – d[k][1]: нет ключа – KeyError.
func mvItem(p *base.Props, k string) base.Value {
	e, ok := p.Get(k)
	if !ok {
		py.Throw("KeyError", py.ReprStr(k))
	}
	return e.V
}

// mvOpt – (d.get(k) or ("", None))[1].
func mvOpt(p *base.Props, k string) base.Value {
	e, _ := p.Get(k)
	return e.V
}

// mvVar – st.obj.get(k, def).
func mvVar(d *base.Vars, k string, def base.Value) base.Value {
	if v, ok := d.Get(k); ok {
		return v
	}
	return def
}

// mvLowName – str(meta.get("name") or "").lower().
func mvLowName(m *Meta) string {
	if m.Name == meta.NoName {
		return ""
	}
	return py.Lower(m.Name)
}

// mvTrue – x is True; mvFalse – x is False.
func mvTrue(x base.Value) bool  { b, ok := x.(bool); return ok && b }
func mvFalse(x base.Value) bool { b, ok := x.(bool); return ok && !b }

// mvArg0 – v[0] if v else U.
func mvArg0(v []base.Value) base.Value {
	if len(v) > 0 {
		return v[0]
	}
	return base.U
}

// mvKind – вид узла дерева запроса (x[0]); не кортеж – "".
func mvKind(x base.Value) string {
	t, ok := x.(base.Tuple)
	if !ok || len(t) == 0 {
		return ""
	}
	s, _ := t[0].(string)
	return s
}

// mvStrs – кортеж строк Python («\x00assumed» результата запроса) списком; не последовательность (пути слились) –
// TypeError обхода, как у Python.
func mvStrs(v base.Value) []string {
	switch x := v.(type) {
	case []string:
		return x
	case base.Tuple:
		out := make([]string, 0, len(x))
		for _, s := range x {
			if t, ok := s.(string); ok {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(x))
		for _, s := range x {
			if t, ok := s.(string); ok {
				out = append(out, t)
			}
		}
		return out
	}
	py.Throw("TypeError", "'"+base.PyTypeName(v)+"' object is not iterable")
	return nil
}

// mvAddNew – got += [k for k in keys if k not in got]: что добавить, решается по got до добавления.
func mvAddNew(got, keys []string) []string {
	var add []string
	for _, k := range keys {
		if !slices.Contains(got, k) {
			add = append(add, k)
		}
	}
	return append(got, add...)
}

// ---------- коллекция Движения ----------

// MovColl – mov_coll: Движения объекта (коллекция «p:regrecs») в пути st: наборы по RegisterRecords, у нового документа
// – пустые. Создаётся при первом обращении; одна на объект (свойство объекта, путь его копирует).
func (e *Engine) MovColl(st *base.State) *base.Coll {
	if c, ok := mvVar(st.Obj, "\x00movements", nil).(*base.Coll); ok {
		return c
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	props := base.NewProps()
	for _, full := range e.MovMetaRegs() {
		kind, proper, _ := strings.Cut(full, ".")
		low := py.Lower(proper)
		extra := rt.Empty("struct")
		// (base.Ext) Отбор – Регистратор = ссылка документа: ext_mov_filter.go
		rs := rt.Pobj("recset", []base.NV{{N: "Записывать", V: false}, {N: "ДополнительныеСвойства", V: extra},
			{N: "Отбор", V: e.extMovFilter(st)}, {N: "Модифицированность", V: false}}, false)
		p := rs.B.P()
		p.Set("\x00reg", base.H(Key2{kind, low}))
		p.Set("\x00rows", base.H(base.Tuple{}))
		p.Set("\x00mov", base.H(full))
		props.Set(low, base.E(proper, rs))
		// новый документ: в регистрах по его ссылке – только то, что запишет само проведение
		if _, ok := e.RegWrites.Get(Key2{kind, low}); !ok {
			e.RegWrites.Set(Key2{kind, low}, py.NewDict[int64, []*py.Dict[string, base.Value]]())
		}
	}
	c := rt.NewColl("p:regrecs", props, 0, false)
	st.Put(st.Obj, "\x00movements", c)
	return c
}

// MovOwn – mov_own: Код исполняется в модуле самого документа (его Движения), а не другого объекта.
func (e *Engine) MovOwn(ctx *base.ModuleCtx) bool {
	return ctx == nil || ctx.Obj == "" || ctx.Type == e.Meta.Kind && py.Lower(ctx.Obj) == mvLowName(e.Meta)
}

// MovRegsOf – mov_regs_of: Регистры движений документа по пути метаданных «Document.Имя#Движения»: самого документа
// сценария – mov_meta_regs, другого (пример мастера: объект набора, setobj_post) – по его метаданным.
func (e *Engine) MovRegsOf(path string) []string {
	own, _, _ := strings.Cut(path, "#")
	if own == e.metaRtOwn() {
		return e.MovMetaRegs()
	}
	kind, name, _ := strings.Cut(own, ".")
	var m *meta.Meta
	if e.Track {
		m = e.metaRtOf(kind, name)
	} else if e.extRegRecs != nil && kind == "Document" {
		return e.extMovRegsOf(name) // (base.Ext) по индексу движений документов: ext_meta_coll.go
	}
	out := []string{}
	if m != nil {
		for _, x := range m.RegisterRecords {
			k, n, _ := strings.Cut(x, ".")
			if strings.HasSuffix(k, "Register") && n != "" {
				out = append(out, k+"."+e.MetaProper(k, py.Lower(n), n))
			}
		}
	}
	return out
}

// MovMetaRegs – mov_meta_regs: Регистры движений документа «Вид.Имя» (имя – как в конфигурации).
func (e *Engine) MovMetaRegs() []string {
	out := []string{}
	for _, x := range e.Meta.RegisterRecords {
		k, n, _ := strings.Cut(x, ".")
		if strings.HasSuffix(k, "Register") && n != "" {
			out = append(out, k+"."+e.MetaProper(k, py.Lower(n), n))
		}
	}
	return out
}

// ---------- запросы проведения по самому документу ----------

// MovOwnSrc – mov_own_src: Источник части запроса – таблица самого документа (шапка или табличная часть), отобранная по
// его ссылке («... ГДЕ Т.Ссылка = &П» или «В (&П)», П – ссылка документа, записанного в этом прогоне): в транзакции
// записи 1С читает то, что записала, – данные прогона (MovOwnRows). Только в режиме движений.
func (e *Engine) MovOwnSrc(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) bool {
	if !e.Movements || s.Kind != "meta" {
		return false
	}
	m := s.Meta
	if m.Args || m.Kind != e.Meta.Kind || py.Lower(m.Name) != mvLowName(e.Meta) {
		return false
	}
	ref, ok := mvVar(st.Obj, "ссылка", nil).(*base.Ref)
	if !ok || !ref.Born {
		return false
	}
	alias := py.Lower(s.Alias)
	own := len(part.Where) > 0 && mvByRef(part.Where, alias, ref, params, st)
	if !own && base.Ext {
		own = e.extOwnSubquery(part.Where, alias, ref, params, st) || extOwnInnerJoin(s, part, ref, params, st)
	}
	if own {
		e.Impure++ // данные, записанные прогоном
	}
	return own
}

// mvByRef – by_ref: условие ГДЕ отбирает строки по ссылке самого документа.
func mvByRef(c base.Tuple, alias string, ref *base.Ref, params *py.Dict[string, base.Value], st *base.State) bool {
	var sides [2]base.Value
	switch mvKind(c) {
	case "and":
		for _, x := range c[1:] {
			if t, ok := x.(base.Tuple); ok && mvByRef(t, alias, ref, params, st) {
				return true
			}
		}
		return false
	case "cmp":
		if !base.Eq(c[1], "=") {
			return false
		}
		sides = [2]base.Value{c[2], c[3]}
	case "in":
		items, _ := c[2].(base.Tuple)
		if truthy(c[3]) || len(items) != 1 {
			return false
		}
		sides = [2]base.Value{c[1], items[0]}
	default:
		return false
	}
	var path, par base.Tuple
	for _, x := range sides {
		if path == nil && mvKind(x) == "path" {
			path = x.(base.Tuple)
		}
	}
	for _, x := range sides {
		if par == nil && mvKind(x) == "par" {
			par = x.(base.Tuple)
		}
	}
	if path == nil || par == nil {
		return false
	}
	bits, _ := path[1].(base.Tuple)
	if len(bits) != 2 {
		return false
	}
	b0, _ := bits[0].(string)
	b1, _ := bits[1].(string)
	if py.Lower(b0) != alias || py.Lower(b1) != "ссылка" && py.Lower(b1) != "ref" {
		return false
	}
	name, _ := par[1].(string)
	v, _ := params.Get(name)
	vals := []base.Value{v}
	if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
		vals = st.R(c).L().V
	}
	return len(vals) == 1 && base.Is(vals[0], ref)
}

// MovOwnRows – mov_own_rows: Строки таблицы самого документа (mov_own_src) → ([(колонка, Имя)], [{колонка: значение}])
// | None: шапка – одна строка из реквизитов объекта, табличная часть – её строки (не менявшаяся табличная часть нового
// документа – пуста), у строк – Ссылка и НомерСтроки. Строки, которые код мог добавить при неизвестном условии, –
// неполный источник (q_src_partial): известные строки и, может быть, ещё.
// nil – None.
func (e *Engine) MovOwnRows(s QSrc, st *base.State) *QTable {
	ref, ok := st.Obj.Get("ссылка")
	if !ok {
		py.Throw("KeyError", py.ReprStr("ссылка"))
	}
	rt := e.Rt()
	if ts := s.Meta.Sub; ts != "" {
		v := mvVar(st.Obj, py.Lower(ts), base.U)
		if sp, ok := v.(*base.Sp); ok && sp.Kind == "table" {
			v = e.TsUnload(sp.Name)
		}
		vt, ok := v.(*base.Coll)
		if !ok || vt.Kind != "p:vt" {
			return nil
		}
		sure, unsure := e.Iterate(vt, st)
		type col struct {
			low, name string
			td        base.Value
		}
		var cols []col
		for _, c := range mvR(st, base.Prop(vt, "колонки", base.U, st)).L().V {
			if n, ok := base.Prop(c, "имя", base.U, st).(string); ok {
				cols = append(cols, col{py.Lower(n), n, base.Prop(c, "типзначения", base.U, st)})
			}
		}
		rows := []*py.Dict[string, base.Value]{}
		for i, r := range sure {
			d := mvProps(mvR(st, r))
			// колонки, которых строка не задала, – пустое значение своего типа, как у платформы (q_param_rows)
			row := py.NewDict[string, base.Value]()
			for _, c := range cols {
				if x, ok := d.Get(c.low); ok {
					row.Set(c.low, x.V)
				} else {
					row.Set(c.low, rt.Default(c.td))
				}
			}
			row.Set("ссылка", ref)
			row.Set("номерстроки", int64(i+1))
			rows = append(rows, row)
		}
		if unsure {
			e.QSrcPartial = true
		}
		out := &QTable{Rows: rows}
		have := map[string]bool{}
		for _, c := range cols {
			out.Cols = append(out.Cols, [2]string{c.low, c.name})
			have[c.low] = true
		}
		for _, c := range [][2]string{{"ссылка", "Ссылка"}, {"номерстроки", "НомерСтроки"}} {
			if !have[c[0]] {
				out.Cols = append(out.Cols, c)
			}
		}
		return out
	}
	tables := map[string]bool{}
	for _, n := range e.Meta.TS.Keys() {
		tables[py.Lower(n)] = true
	}
	var names []string
	for _, n := range e.Meta.Attrs.Keys() {
		if !tables[py.Lower(n)] {
			names = append(names, n)
		}
	}
	names = append(names, "Ссылка", "Дата", "Номер", "Проведен", "ПометкаУдаления")
	out := &QTable{}
	row := py.NewDict[string, base.Value]()
	for _, n := range names {
		low := py.Lower(n)
		if row.Has(low) {
			continue
		}
		out.Cols = append(out.Cols, [2]string{low, n})
		row.Set(low, mvVar(st.Obj, low, base.U))
	}
	if base.Ext {
		e.extOwnMoment(row) // (base.Ext) поле МоментВремени шапки: ext_vt_bound.go
	}
	out.Rows = []*py.Dict[string, base.Value]{row}
	return out
}

// ---------- менеджер временных таблиц ----------

// MovTempmgr – mov_tempmgr: Новый МенеджерВременныхТаблиц (режим движений): временные таблицы, которые положили пакеты,
// исполненные по строкам, – «\x00temps» {имя: (колонки, записи[, неполная])}; «\x00lost» – таблицы, которые пакет мог
// поместить, но их строки неизвестны (None – любые); Таблицы.Найти(Имя) – по ним.
func (e *Engine) MovTempmgr() *base.Coll {
	rt := e.Rt()
	mgr := rt.Pobj("tempmgr", nil, false)
	p := mgr.B.P()
	p.Set("\x00temps", base.H(&mvTemps{py.NewDict[string, *QKnown]()}))
	p.Set("\x00lost", base.H(&mvLost{NewSet[string]()}))
	tables := rt.Pobj("temptables", nil, false)
	p.Set("таблицы", base.E("Таблицы", tables))
	tables.B.P().Set("\x00mgr", base.H(mgr))
	return mgr
}

// mgrState – mgr_state: Временные таблицы менеджера → ({имя: строки}, неизвестные имена | nil – любые). Пути с разными
// таблицами слились (значение неизвестно) – известных нет, неизвестны любые. Словарь – самого менеджера: не менять.
// staticmethod Python.
func mgrState(mgr base.Value, st *base.State) (*py.Dict[string, *QKnown], *Set[string]) {
	d := mvProps(mvR(st, mgr))
	temps, lost := mvItem(d, "\x00temps"), mvItem(d, "\x00lost")
	t, ok := temps.(*mvTemps)
	if !ok {
		return py.NewDict[string, *QKnown](), nil
	}
	switch l := lost.(type) {
	case nil:
		return t.d, nil
	case *mvLost:
		return t.d, l.s
	}
	return py.NewDict[string, *QKnown](), nil
}

// TempmgrMethod – tempmgr_method: Методы менеджера временных таблиц (Закрыть) и его коллекции Таблицы (Найти,
// Количество).
func (e *Engine) TempmgrMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := mvArg0(v)
	if c.Kind == "p:tempmgr" {
		if key == "закрыть" || key == "close" {
			b := st.W(c)
			b.P().Set("\x00temps", base.H(&mvTemps{py.NewDict[string, *QKnown]()}))
			b.P().Set("\x00lost", base.H(&mvLost{NewSet[string]()}))
			return nil
		}
		return base.U
	}
	mgr := mvItem(mvProps(st.R(c)), "\x00mgr")
	var temps *py.Dict[string, *QKnown]
	var lost *Set[string]
	if mvProps(mvR(st, mgr)).Has("\x00global") {
		// пример мастера: временные таблицы – прогона (q_rows – с известными строками, q_lost – неизвестными)
		temps = e.QRows.Copy()
		lost = NewSet[string]()
		if e.qLost != nil {
			lost = e.qLost.Copy()
		}
	} else {
		temps, lost = mgrState(mgr, st)
	}
	switch key {
	case "найти", "find":
		s, ok := x0.(string)
		if !ok {
			return base.U
		}
		if known, found := temps.Get(py.Lower(s)); found {
			if base.Ext {
				return e.extTempTable(s, known)
			}
			return e.Rt().Pobj("temptable", []base.NV{{N: "ПолноеИмя", V: s}}, false)
		}
		if lost == nil || lost.Has(py.Lower(s)) {
			return base.U
		}
		return nil
	case "количество", "count":
		if lost == nil || lost.Len() > 0 {
			return base.U
		}
		return int64(temps.Len())
	}
	return base.U
}

// mvMgr – (d.get("менеджервременныхтаблиц") or ("", None))[1] запроса: менеджер временных таблиц режима движений или
// nil.
func mvMgr(c *base.Coll, st *base.State) (*base.Coll, bool) {
	m, ok := mvOpt(mvProps(st.R(c)), "менеджервременныхтаблиц").(*base.Coll)
	return m, ok && m.Kind == "p:tempmgr"
}

// MovTempsLost – mov_temps_lost: Пакет не исполнен по строкам: временные таблицы, которые он помещает в менеджер,
// неизвестны (текст пакета неизвестен – любые).
func (e *Engine) MovTempsLost(c *base.Coll, st *base.State) {
	mgr, ok := mvMgr(c, st)
	if !e.Movements || !ok {
		return
	}
	text := mvOpt(mvProps(st.R(c)), "текст")
	temps, lost := mgrState(mgr, st)
	temps = temps.Copy()
	b := st.W(mgr)
	s, isStr := text.(string)
	if !isStr {
		b.P().Set("\x00lost", base.H(nil))
		return
	}
	names := NewSet[string]()
	for _, stmt := range dcs.Statements(s) {
		if stmt.Drop {
			continue
		}
		if m := mvInto.Search(dcs.Mask(stmt.Text)); m != nil {
			names.Add(py.Lower(m.Group(1)))
		}
	}
	for _, n := range names.Items() {
		temps.Delete(n)
	}
	b.P().Set("\x00temps", base.H(&mvTemps{temps}))
	if lost != nil {
		u := lost.Copy()
		for _, n := range names.Items() {
			u.Add(n)
		}
		b.P().Set("\x00lost", base.H(&mvLost{u}))
	}
}

// MovCacheSrc – mov_cache_src: Источник запроса – регистр сведений, который 1С считает сама (кеш: код пишет его
// менеджером записи, а читал до записи – movements_learn): как при промахе кеша – пуст, код посчитает и запишет то же,
// что в нём лежало бы. → метаданные регистра | None. Регистр, который источник читает, – в mov_read_first (до записи в
// этом прогоне).
// nil – None.
func (e *Engine) MovCacheSrc(s QSrc) *meta.Meta {
	if !e.Movements || s.Kind != "meta" {
		return nil
	}
	m := s.Meta
	if m.Kind != "InformationRegister" {
		return nil
	}
	low := py.Lower(m.Name)
	if !e.MovRmWrites.Has(low) {
		e.MovReadFirst.Add(low)
		e.Eff++
	}
	if m.Sub != "" || m.Args || !e.MovDerived.Has(low) || e.MovMetaOf == nil {
		return nil
	}
	return e.MovMetaOf.Of("InformationRegister", e.MetaProper("InformationRegister", low, m.Name))
}

// MovLearn – mov_learn: Что прогон узнал о кешах: регистры сведений, которые код писал менеджером записи, и которые
// читал до записи – вызывающий запоминает пересечение (derived) и повторяет прогон, если оно новое.
func (e *Engine) MovLearn() *Dict {
	return NewDict("written", sortedAny(e.MovRmWrites.Items()), "read_first", sortedAny(e.MovReadFirst.Items()))
}

// MovTextParts – mov_text_parts: Выражение СтрСоединить(Массив, Разделитель) (массив – переменная), результат которого
// неизвестен: часть элементов неизвестна → (части – строка или U, разделитель) | None. Тексты движений ERP склеивает в
// один пакет; известное начало пакета исполняется (q_by_rows), результаты после неизвестной части – неизвестны.
// nil – None.
func (e *Engine) MovTextParts(x bsl.Expr, st *base.State) *TextParts {
	f, ok := x.(*bsl.F)
	if !ok {
		return nil
	}
	if n, ok := f.Fn.(*bsl.N); !ok || n.Key != "стрсоединить" && n.Key != "strconcat" {
		return nil
	}
	if len(f.Args) == 0 || f.Args[0] == nil {
		return nil
	}
	if _, ok := f.Args[0].(*bsl.N); !ok {
		return nil
	}
	arr := e.Eval(f.Args[0], st)
	var sep base.Value = ""
	if len(f.Args) > 1 && f.Args[1] != nil {
		sep = e.Eval(f.Args[1], st)
	}
	c, ok := arr.(*base.Coll)
	s, isStr := sep.(string)
	if !ok || c.Kind != "array" && c.Kind != "farray" || !isStr {
		return nil
	}
	b := st.R(c)
	l := b.L()
	if l == nil || len(l.V) == 0 {
		return nil
	}
	if _, ok := l.V[0].(string); !ok {
		return nil
	}
	// неполный массив (пути разошлись: элемент добавил один из них) – известное начало и неизвестный хвост
	parts := make([]base.Value, 0, len(l.V)+1)
	for _, x := range l.V {
		if t, ok := x.(string); ok {
			parts = append(parts, t)
		} else {
			parts = append(parts, base.U)
		}
	}
	if b.Partial != 0 {
		parts = append(parts, base.U)
	}
	return &TextParts{Parts: parts, Sep: s}
}

// MovTextKnown – mov_text_known: Текст запроса, склеенный из частей (mov_text_parts), → известное начало (до первой
// неизвестной части) | None.
// false – None.
func (e *Engine) MovTextKnown(c *base.Coll, st *base.State) (string, bool) {
	got := mvOpt(mvProps(st.R(c)), "\x00textparts")
	if got == nil {
		return "", false
	}
	tp, ok := got.(*TextParts)
	if !ok {
		// пути с разными частями слились: parts, sep = U
		py.Throw("TypeError", "cannot unpack non-iterable "+base.PyTypeName(got)+" object")
	}
	var head []string
	for _, x := range tp.Parts {
		s, ok := x.(string)
		if !ok {
			break
		}
		head = append(head, s)
	}
	if len(head) == 0 {
		return "", false
	}
	return strings.Join(head, tp.Sep), true
}

// ---------- откуда значения: где их хранит запрос (LineageMixin) ----------

// MovLinIn – mov_lin_in: Источники значений для пакета запроса c: параметров (УстановитьПараметр из выборки –
// mov_lin_param) и временных таблиц менеджера → ({параметр: источник}, {таблица: [часть]}).
func (e *Engine) MovLinIn(c *base.Coll, st *base.State) (plin *py.Dict[string, *Dict], tlin *py.Dict[string, []*Dict]) {
	d := mvProps(st.R(c))
	plin = mvLinDict(mvOpt(d, "\x00plin"))
	tlin = py.NewDict[string, []*Dict]()
	if mgr, ok := mvOpt(d, "менеджервременныхтаблиц").(*base.Coll); ok && mgr.Kind == "p:tempmgr" {
		if x, ok := mvOpt(mvProps(st.R(mgr)), "\x00tlin").(*mvTlin); ok {
			tlin = x.d.Copy()
		}
	}
	return plin, tlin
}

// mvLinDict – _lin_dict: Источники параметров запроса (запись «plin») → словарь; ветки при неизвестном условии задали
// параметры по-разному – после слияния значение неизвестно (не словарь): источников нет – параметр по имени.
func mvLinDict(x base.Value) *py.Dict[string, *Dict] {
	if p, ok := x.(*mvPlin); ok {
		return p.d.Copy()
	}
	return py.NewDict[string, *Dict]()
}

// MovLinOut – mov_lin_out.
func (e *Engine) MovLinOut(c *base.Coll, tlin *py.Dict[string, []*Dict], st *base.State) {
	if mgr, ok := mvMgr(c, st); ok {
		st.W(mgr).P().Set("\x00tlin", base.H(&mvTlin{tlin.Copy()}))
	}
}

// MovLinPut – mov_lin_put: Результат запроса пакета → он же с источниками значений своих колонок.
// staticmethod Python.
func (e *Engine) MovLinPut(res base.Value, lin []*Dict) base.Value {
	if c, ok := res.(*base.Coll); ok && len(lin) > 0 {
		if p := c.B.P(); p != nil {
			p.Set("\x00lin", base.H(mvLin(lin)))
		}
	}
	return res
}

// MovLinParam – mov_lin_param: Запрос.УстановитьПараметр(Имя, Значение): источник значения параметра – колонка выборки
// (Выборка.Поле, Выборка[Имя]), реквизит или ссылка самого документа, постоянное в вызове, параметр процедуры, который
// получил постоянное значение по умолчанию (вызов его не передал, процедура не присваивает); откуда – неизвестно:
// параметр с именем, как в коде → в «\x00plin» запроса.
func (e *Engine) MovLinParam(c *base.Coll, a []bsl.Expr, v []base.Value, st *base.State) {
	if !e.Movements || len(a) < 2 || a[1] == nil || len(v) == 0 {
		return
	}
	name, ok := v[0].(string)
	if !ok {
		return
	}
	x := a[1]
	var got *Dict
	var dflt map[string]base.Value
	if len(e.MovDflt) > 0 && len(e.Stack) > 0 {
		dflt = e.MovDflt[len(e.MovDflt)-1]
	}
	ref, _ := st.Obj.Get("ссылка")
	var obj, idx bsl.Expr
	switch y := x.(type) {
	case *bsl.M:
		obj = y.X
	case *bsl.I:
		obj, idx = y.X, y.Index
	}
	_, objN := obj.(*bsl.N)
	n, isN := x.(*bsl.N)
	switch {
	case len(v) > 1 && v[1] != nil && base.Is(v[1], ref):
		got = NewDict("k", "self")
	case isN && len(v) > 1 && e.movDfltConst(n.Key, dflt, v[1]):
		got = NewDict("k", "const", "text", mvConstText(dflt[n.Key], true))
	case obj != nil && objN:
		bv := e.Eval(obj, st)
		var field base.Value
		if m, ok := x.(*bsl.M); ok {
			field = m.Key
		} else {
			field = e.Eval(idx, st)
		}
		var lin base.Value
		if bc, ok := bv.(*base.Coll); ok {
			if p := st.R(bc).P(); p != nil {
				lin = mvOpt(p, "\x00lin")
			}
		}
		if lin != nil && !(isLinEmpty(lin)) {
			if f, ok := field.(string); ok {
				l, ok := lin.(mvLin)
				if !ok {
					py.Throw("TypeError", "'"+base.PyTypeName(lin)+"' object is not subscriptable")
				}
				if o, ok := dictGet(l[0], "cols").(*Dict).Get(py.Lower(f)); ok {
					got, _ = o.(*Dict)
				}
			}
		}
	case isN && e.Ctx().Kind == "object" && e.MovOwn(e.Ctx()) && e.mvAttrsLow()[n.Key] != "":
		for _, an := range e.Meta.Attrs.Keys() {
			if py.Lower(an) == n.Key {
				got = NewDict("k", "attr", "name", an)
				break
			}
		}
	default:
		if k, ok := x.(*bsl.C); ok && (k.V == nil || mvRealNum(k.V) || isBool(k.V)) {
			got = NewDict("k", "const", "text", mvConstText(k.V, false))
		} else if m, ok := x.(*bsl.M); ok {
			// значение перечисления в коде (Перечисления.Статусы.Закрыт) – постоянное: слой называет его синонимом
			if m2, ok := m.X.(*bsl.M); ok {
				if n2, ok := m2.X.(*bsl.N); ok && (n2.Key == "перечисления" || n2.Key == "enums") {
					enum := m2.Name
					if e.Catalog != nil && e.Catalog.Objects != nil {
						if o, ok := e.Catalog.Objects.Get("Enum." + m2.Key); ok {
							enum = o
						}
					}
					got = NewDict("k", "const", "text", m.Name, "enum", enum)
				}
			}
		}
	}
	if got == nil {
		got = NewDict("k", "param", "name", name) // откуда – неизвестно: имя, как в коде («ЭтоГрафикДоговора»)
	}
	d := mvLinDict(mvOpt(mvProps(st.R(c)), "\x00plin"))
	d.Set(py.Lower(name), got)
	st.W(c).P().Set("\x00plin", base.H(&mvPlin{d}))
}

func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// movDfltConst – параметр key процедуры получил постоянное значение по умолчанию (None, bool, int, float, str; вызов
// его не передал), процедура его не присваивает, и значение параметра запроса – оно же того же типа.
func (e *Engine) movDfltConst(key string, dflt map[string]base.Value, v base.Value) bool {
	d, ok := dflt[key]
	if !ok {
		return false
	}
	if locs, _ := e.Stack[len(e.Stack)-1].Proc.Locals(); slices.Contains(locs, key) {
		return false
	}
	switch d.(type) {
	case nil, bool, int64, *big.Int, float64, string, base.TInt, base.TFloat:
	default:
		return false
	}
	if base.PyTypeName(v) != base.PyTypeName(d) {
		return false
	}
	switch x := d.(type) {
	case nil:
		return true
	case bool, string:
		return x == v
	case base.TInt:
		return py.Eq(x.V, v.(base.TInt).V)
	case base.TFloat:
		return py.Eq(x.V, v.(base.TFloat).V)
	}
	return py.Eq(d, v)
}

// mvConstText – постоянное словами: Неопределено, Истина / Ложь, строка в «ёлочках» (quote), число – str().
func mvConstText(x base.Value, quote bool) string {
	switch y := x.(type) {
	case nil:
		return "Неопределено"
	case bool:
		if y {
			return "Истина"
		}
		return "Ложь"
	case string:
		if quote {
			return "«" + y + "»"
		}
	case base.TInt:
		return py.Str(y.V)
	case base.TFloat:
		return py.Str(y.V)
	}
	return py.Str(x)
}

// isLinEmpty – not lin у списка частей (пустой список – ложь).
func isLinEmpty(v base.Value) bool {
	l, ok := v.(mvLin)
	return ok && len(l) == 0
}

// MovTempsIn – mov_temps_in: Временные таблицы менеджера запроса (МенеджерВременныхТаблиц), которые положили прошлые
// пакеты, – {имя: (колонки, записи[, неполная])}; режим движений: ERP собирает данные документа одним запросом, тексты
// движений – другим.
func (e *Engine) MovTempsIn(c *base.Coll, st *base.State) *py.Dict[string, *QKnown] {
	mgr, ok := mvMgr(c, st)
	if !e.Movements || !ok {
		return py.NewDict[string, *QKnown]()
	}
	temps, _ := mgrState(mgr, st)
	return temps.Copy()
}

// MovTempsOut – mov_temps_out: Временные таблицы пакета, исполненного по строкам, – в менеджер запроса (mov_temps_in);
// gone – таблицы, которые пакет помещает, но их строки неизвестны; tail – у пакета неизвестный хвост (mov_text_known):
// он мог поместить любые.
// gone nil – ().
func (e *Engine) MovTempsOut(c *base.Coll, rows *py.Dict[string, *QKnown], st *base.State, gone *Set[string], tail bool) {
	mgr, ok := mvMgr(c, st)
	if !e.Movements || !ok {
		return
	}
	_, lost := mgrState(mgr, st)
	b := st.W(mgr)
	temps := py.NewDict[string, *QKnown]()
	for k, x := range rows.All() {
		if !gone.Has(k) {
			temps.Set(k, x)
		}
	}
	b.P().Set("\x00temps", base.H(&mvTemps{temps}))
	if tail {
		b.P().Set("\x00lost", base.H(nil))
	} else if lost != nil {
		u := NewSet[string]()
		for _, k := range lost.Items() {
			if !rows.Has(k) {
				u.Add(k)
			}
		}
		for _, k := range gone.Items() {
			u.Add(k)
		}
		b.P().Set("\x00lost", base.H(&mvLost{u}))
	}
}

// ---------- коллекция Движения и наборы ----------

// MovSets – mov_sets: Наборы коллекции Движения по порядку регистров документа.
func (e *Engine) MovSets(c *base.Coll, st *base.State) []base.Value {
	out := []base.Value{}
	for k, en := range mvProps(st.R(c)).All() {
		if !strings.HasPrefix(k, "\x00") {
			out = append(out, en.V)
		}
	}
	return out
}

// RegrecsMethod – regrecs_method: Методы коллекции Движения: Найти(Имя), Количество(), Записать() – наборы с Записывать
// = Истина.
func (e *Engine) RegrecsMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := mvArg0(v)
	switch key {
	case "найти", "find":
		s, ok := x0.(string)
		if !ok {
			return base.U
		}
		if en, ok := mvProps(st.R(c)).Get(py.Lower(s)); ok {
			return en.V
		}
		return nil
	case "количество", "count":
		return int64(len(e.MovSets(c, st)))
	case "записать", "write":
		for _, rs := range e.MovSets(c, st) {
			flag := base.Prop(rs, "записывать", base.U, st)
			if mvTrue(flag) {
				e.RecsetMethod(rs.(*base.Coll), "записать", []base.Value{}, st)
			} else if !mvFalse(flag) {
				e.MovWritten(rs.(*base.Coll), st, true)
			}
		}
		return nil
	}
	return base.U
}

// MovLoad – mov_load: Набор.Загрузить(ТаблицаЗначений): записи из строк таблицы – поля записи по именам колонок (что не
// поле регистра, не переносится, как у платформы). Строки таблицы неизвестны – записи набора неизвестны; известные
// строки и, может быть, ещё – записи по известным, набор неполный.
func (e *Engine) MovLoad(rs *base.Coll, vt base.Value, st *base.State) {
	b := st.W(rs)
	var lin base.Value
	vc, isColl := vt.(*base.Coll)
	if isColl {
		if p := st.R(vc).P(); p != nil {
			lin = mvOpt(p, "\x00lin")
		}
	}
	if lin != nil && !isLinEmpty(lin) {
		b.P().Set("\x00lin", base.H(lin)) // откуда значения записей (запрос таблицы движений)
	}
	if !isColl || vc.Kind != "p:vt" {
		// записи неизвестны; не пустой кортеж: путь, где набор не грузили, при слиянии дал бы «записей нет»
		b.P().Set("\x00read", base.H(true))
		b.P().Set("\x00rows", base.H(base.U))
		return
	}
	rb := st.R(base.VtRows(vc, st))
	var full string
	if b.P().Has("\x00mov") {
		full, _ = mvItem(b.P(), "\x00mov").(string)
	} else {
		full = e.regFull(mvItem(b.P(), "\x00reg").(Key2))
	}
	fields := e.movFields(full)
	rt := e.Rt()
	rt.Tok = st.Tok
	live := e.BaseLive()
	// При перепроведении заполняем незаданные поля. NULL из вычисленного запроса
	// оставляем неизвестным в сверке: исходных записей для соединения могло не хватить.
	replay := base.Ext && e.MovOwnDoc && e.extRows != nil
	recs := base.Tuple{}
	unsure := rb.Partial != 0
	for _, r := range rb.L().V {
		if base.VtMaybe(r, st) {
			unsure = true
			continue
		}
		var rec []base.NV
		for k, en := range mvProps(mvR(st, r)).All() {
			if strings.HasPrefix(k, "\x00") {
				continue
			}
			if fields == nil {
				rec = append(rec, base.NV{N: en.Name, V: en.V})
			} else if f, ok := fields.Get(k); ok {
				rec = append(rec, base.NV{N: f, V: en.V})
			}
		}
		if live || replay {
			recs = append(recs, e.recrowNew(mvItem(b.P(), "\x00reg").(Key2), rec, !live))
		} else {
			recs = append(recs, rt.Pobj("recrow", rec, false))
		}
	}
	b = st.W(rs)
	if unsure && len(recs) == 0 {
		// ни одной известной строки, а ещё могут быть – записи неизвестны (не «нет записей»)
		b.P().Set("\x00read", base.H(true))
		b.P().Set("\x00rows", base.H(base.U))
		return
	}
	b.P().Set("\x00rows", base.H(recs))
	b.P().Delete("\x00read")
	if unsure {
		b.P().Set("\x00partial", base.H(true)) // есть строки, про которые неизвестно, есть ли они
	} else {
		b.P().Delete("\x00partial")
	}
}

// MovUnload – mov_unload: Набор.Выгрузить() → таблица значений: колонки – поля записи (как у платформы,
// reg_unload_cols), строки – записи набора; ВыгрузитьКолонки() – без строк.
func (e *Engine) MovUnload(rs *base.Coll, st *base.State, rows bool) *base.Coll {
	d := mvProps(st.R(rs))
	full, _ := mvItem(d, "\x00mov").(string)
	fields := e.movFields(full)
	var recs base.Tuple
	if rows {
		recs, _ = mvItem(d, "\x00rows").(base.Tuple)
	}
	reg, _ := mvItem(d, "\x00reg").(Key2)
	given := e.regUnloadCols(reg)
	var names []string
	switch {
	case len(given) > 0:
		for _, c := range given {
			names = append(names, c.name)
		}
	case fields != nil && fields.Len() > 0:
		names = slices.Clone(fields.Values())
	}
	for _, r := range recs {
		for k, en := range mvProps(mvR(st, r)).All() {
			if !strings.HasPrefix(k, "\x00") && !slices.Contains(names, en.Name) {
				names = append(names, en.Name)
			}
		}
	}
	types := map[string]*base.TypeDesc{}
	for _, c := range given {
		types[c.name] = c.td
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	vt := rt.Vt(nil)
	cols := base.Prop(vt, "колонки", base.U, nil).(*base.Coll)
	for _, n := range names {
		td := types[n]
		if td == nil {
			td = &base.TypeDesc{}
		}
		cols.B.L().Append(rt.VtCol(n, td, ""))
	}
	lst := base.VtRows(vt, nil)
	for _, r := range recs {
		row := rt.VtRow(vt, st)
		for k, en := range mvProps(mvR(st, r)).All() {
			if !strings.HasPrefix(k, "\x00") {
				row.B.P().Set(k, base.E(en.Name, en.V))
			}
		}
		lst.B.L().Append(row)
	}
	if d.Has("\x00read") || d.Has("\x00partial") {
		lst.B.Partial = 1
	}
	return vt
}

// mvCol – колонка выгрузки набора записей: Имя и ОписаниеТипов.
type mvCol struct {
	name string
	td   *base.TypeDesc
}

// regUnloadCols – reg_unload_cols: Колонки выгрузки набора записей регистра (Выгрузить, ВыгрузитьКолонки), как у
// платформы: Период – у регистра накопления и периодического регистра сведений; Регистратор, НомерСтроки, Активность –
// у подчинённого регистратору; ВидДвижения – у регистра накопления остатков; измерения, ресурсы, реквизиты;
// МоментВремени – у подчинённого регистратору с периодом. reg – (вид, имя в нижнем регистре). → [(Имя, ОписаниеТипов)]
// | nil – метаданных регистра нет (или регистр не сведений и не накопления).
func (e *Engine) regUnloadCols(reg Key2) []mvCol {
	kind, low := reg[0], reg[1]
	metaOf := e.MovMetaOf
	if metaOf == nil {
		metaOf = e.MetaOf
	}
	if metaOf == nil || metaOf.Of == nil || kind != "InformationRegister" && kind != "AccumulationRegister" {
		return nil
	}
	m := metaOf.Of(kind, e.MetaProper(kind, low, low))
	if m == nil {
		return nil
	}
	accum := kind == "AccumulationRegister"
	period := accum || m.Periodicity != "" && m.Periodicity != "Nonperiodical"
	sub := accum || m.WriteMode == "RecorderSubordinate"
	out := []mvCol{}
	if period {
		out = append(out, mvCol{"Период", &base.TypeDesc{Names: []string{"дата"}}})
	}
	if sub {
		out = append(out, mvCol{"Регистратор", &base.TypeDesc{}}, mvCol{"НомерСтроки", &base.TypeDesc{Names: []string{"число"}}},
			mvCol{"Активность", &base.TypeDesc{Names: []string{"булево"}}})
	}
	if accum && m.RegisterType != "Turnovers" {
		out = append(out, mvCol{"ВидДвижения", &base.TypeDesc{}})
	}
	for _, role := range []string{"Dimension", "Resource", "Attribute"} {
		for n, a := range m.Attrs.All() {
			r := a.Role
			if r == "" {
				r = "Attribute"
			}
			if r != role {
				continue
			}
			td, ok := base.TdAttr(a.Types, a.Fixed, a.Length).(*base.TypeDesc)
			if !ok {
				td = &base.TypeDesc{}
			}
			out = append(out, mvCol{n, td})
		}
	}
	if sub && period {
		out = append(out, mvCol{"МоментВремени", &base.TypeDesc{}})
	}
	return out
}

// RecUnload – rec_unload: Выгрузить() и ВыгрузитьКолонки() набора записей регистра, который создал код
// (СоздатьНаборЗаписей; MECH platform): колонки – reg_unload_cols, строки – записи набора (прочитан – неизвестны).
// Метаданных нет – U.
func (e *Engine) RecUnload(rs *base.Coll, st *base.State, rows bool) base.Value {
	d := mvProps(st.R(rs))
	reg, _ := mvItem(d, "\x00reg").(Key2)
	cols := e.regUnloadCols(reg)
	if cols == nil {
		return base.U
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	vcols := make([]base.Value, len(cols))
	for i, c := range cols {
		vcols[i] = rt.VtCol(c.name, c.td, "")
	}
	vt := rt.Vt(vcols)
	lst := base.VtRows(vt, nil)
	var recs base.Tuple
	if rows {
		recs, _ = mvItem(d, "\x00rows").(base.Tuple)
	}
	for _, r := range recs {
		row := rt.VtRow(vt, st)
		for k, en := range mvProps(mvR(st, r)).All() {
			if !strings.HasPrefix(k, "\x00") {
				row.B.P().Set(k, base.E(en.Name, en.V))
			}
		}
		lst.B.L().Append(row)
	}
	if rows && d.Has("\x00read") {
		lst.B.Partial = 1
	}
	return vt
}

// movFields – mov_fields: Поля записи регистра «Вид.Имя»: {имя в нижнем регистре: Имя} – стандартные и из метаданных;
// метаданные не известны – nil (Загрузить переносит все колонки).
func (e *Engine) movFields(full string) *py.Dict[string, string] {
	if e.mvFields == nil {
		e.mvFields = map[string]*py.Dict[string, string]{}
	}
	if got, ok := e.mvFields[full]; ok {
		return got
	}
	kind, name, _ := strings.Cut(full, ".")
	var m *meta.Meta
	metaOf := e.MovMetaOf
	if metaOf == nil || metaOf.Of == nil {
		metaOf = e.MetaOf // пример мастера – метаданные примера
	}
	if metaOf != nil && metaOf.Of != nil {
		m = metaOf.Of(kind, name)
	}
	if m == nil {
		e.mvFields[full] = nil
		return nil
	}
	out := py.NewDict[string, string]()
	for _, f := range mvStdFields {
		out.Set(f[0], f[1])
	}
	if kind != "AccumulationRegister" || m.RegisterType == "Turnovers" {
		out.Delete("виддвижения") // вид движения – только у записи регистра остатков
	}
	if kind == "InformationRegister" && m.WriteMode == "Independent" {
		out.Delete("регистратор")
	}
	for _, n := range m.Attrs.Keys() {
		out.Set(py.Lower(n), n)
	}
	e.mvFields[full] = out
	return out
}

// regFull – reg_full: Ключ регистра (вид, имя в нижнем регистре) → «Вид.Имя» (имя – как в конфигурации).
func (e *Engine) regFull(reg Key2) string {
	return reg[0] + "." + e.MetaProper(reg[0], reg[1], reg[1])
}

// ---------- кто пишет регистр и при каком условии (механизм, «когда пишет») ----------

// MovByNote – mov_by_note: Набор движений регистра full пишут (Загрузить, Добавить, Записать): стек первой записи –
// mov_by.
func (e *Engine) MovByNote(full string) {
	if e.MovPosting {
		if _, ok := e.MovBy[full]; !ok {
			e.MovBy[full] = e.movFrames()
		}
	}
}

// MovWhenIf – mov_when_if: Условие s при проведении (ветка i решена: v): до каких регистров документа код доходит только
// при одном исходе. Сторона исхода – код ветки и, если ветка не выходит из процедуры (Возврат, ВызватьИсключение), то,
// что после «Если» в процедуре; регистр называет код (mov_refs: строкой, Движения.Имя, РегистрыНакопления.Имя, в
// процедурах, которые он зовёт, – до MOV_REF_DEPTH уровней; переменная – по значению сейчас). Регистр только на одной
// стороне – условие решает, дойдёт ли код до него: mov_when {регистр: [{at, module, proc, line, src, on – исход, при
// котором код доходит до регистра, v – исход сейчас, obj? – переменные с самим документом}]} по порядку исполнения.
// Регистр на обеих сторонах, но ветки по-разному присваивают переменную, которую дальше код передаёт туда, где назван
// регистр (только у условия над данными документа): ветки присваивают постоянные – переключатель (mov_select); решают
// несколько переключателей – одно условие «или» (mov_sel_put); не вывести – on: None. Условие, которое само называет
// регистр, – выбор регистра кодом: не идёт. Непройденная ветка, которая пишет набор движений, – стек в mov_tried.
// deps – входы, которые прочло условие: реквизиты документа из них – в reads с flow (условие над переменной, в которую
// реквизит пришёл данными). deps у Python – множество (порядок хешей, PYBUGS): реквизиты – по возрастанию, прочитанный
// сам – раньше пришедшего потоком.
func (e *Engine) MovWhenIf(s *bsl.If, i int, v bool, rest []bsl.Block, st *base.State, deps *Set[Tok]) {
	names := e.movNamesGet()
	if len(names) == 0 || len(e.Stack) == 0 {
		return
	}
	top := e.Stack[len(e.Stack)-1]
	proc, ctx := top.Proc, top.Ctx
	if e.movIfv == nil {
		e.movIfv = map[*bsl.If]bool{}
	}
	e.movIfv[s] = v // исход – переключателям (mov_select)
	br := s.Branches[i]
	cond, body, line := br.Cond, br.Body, br.At
	var empty []*Dict
	emptyDone := false
	for _, b := range rest {
		if len(b) == 0 {
			continue
		}
		for _, t := range e.movShadowTargets(b) {
			var x base.Value
			if err := base.CatchAny(func() { x = e.Quiet(t, st) }); err != nil {
				continue // цель не вычислить: не знаем, чей набор
			}
			c, ok := x.(*base.Coll)
			if !ok || c.Kind != "p:recset" {
				continue
			}
			if p := st.R(c).P(); p != nil && p.Has("\x00mov") {
				full, _ := mvItem(p, "\x00mov").(string)
				if _, ok := e.MovTried[full]; !ok {
					e.MovTried[full] = e.movFrames()
				}
				if !emptyDone {
					empty, emptyDone = e.movEmptyOf(cond, st), true
				}
				if _, ok := e.MovEmpty[full]; len(empty) > 0 && !ok {
					x := NewDict("at", ctx.Name+"."+proc.Name+":"+py.Str(int64(line)), "parts", mvDictsAny(empty))
					if doc := e.movEmptyDoc(empty, st); doc.Len() > 0 {
						x.Set("doc", doc)
					}
					e.MovEmpty[full] = x
				}
			}
		}
	}
	var others []bsl.Block
	for _, b := range s.Branches[i+1:] {
		others = append(others, b.Body)
	}
	if s.HasElse && len(s.Else) > 0 {
		others = append(others, s.Else)
	}
	cont := e.movCont(proc, s)
	var frame *base.Vars
	if st.NFrames() > 0 {
		frame = st.Frame()
	}
	yesB := []bsl.Block{body}
	if !mvExits(body) {
		yesB = append(yesB, cont)
	}
	yes := e.movRefs(yesB, ctx, frame)
	no := e.movRefs(append(slices.Clone(others), cont), ctx, frame)
	onlyT, onlyF := mvSet{}, mvSet{}
	for k := range yes {
		if _, ok := no[k]; !ok {
			onlyT[k] = struct{}{}
		}
	}
	for k := range no {
		if _, ok := yes[k]; !ok {
			onlyF[k] = struct{}{}
		}
	}
	// ветки по-разному присваивают переменную, а дальше код передаёт её туда, где назван регистр (ERP: «Если Статус
	// ... Тогда ТекстПланыОплат = "" Иначе ТекстПланыОплат = "ВЫБРАТЬ ..."», потом «Если НЕ
	// ЗначениеЗаполнено(ТекстПланыОплат)») – регистр зависит от условия
	through := mvSet{}
	if sets := e.movAssigned(append([]bsl.Block{body}, others...)); len(sets) > 0 {
		used := mvSet{}
		for _, x := range cont {
			mvUnion(used, e.movStmtRefs(x, ctx).keys)
		}
		for k := range sets {
			if _, ok := used[k]; ok {
				for r := range yes {
					if _, ok := no[r]; ok {
						through[r] = struct{}{}
					}
				}
				break
			}
		}
	}
	if len(onlyT) == 0 && len(onlyF) == 0 && len(through) == 0 {
		return
	}
	own, obj, reads := e.movCondRefs(cond, frame, ctx)
	otype := e.movTypeVars(cond, frame)
	attrs := e.mvAttrsLow()
	var toks []Tok
	for _, t := range deps.Items() {
		if t.Kind == "attr" {
			toks = append(toks, t)
		}
	}
	slices.SortStableFunc(toks, func(a, b Tok) int {
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		switch {
		case a.In == b.In:
			return 0
		case !a.In:
			return -1
		}
		return 1
	})
	for _, t := range toks {
		name, ok := attrs[t.Key]
		if !ok || slices.ContainsFunc(reads, func(r *Dict) bool { return dictGet(r, "name") == name }) {
			continue
		}
		r := NewDict("k", "attr", "name", name)
		if t.In {
			r.Set("flow", true)
		}
		reads = append(reads, r)
	}
	at := ctx.Name + "." + proc.Name + ":" + py.Str(int64(line))
	src := mvSrcLine(proc, line)
	put := func(low string, on any) {
		full := names[low]
		got := e.MovWhen[full]
		if len(got) >= movWhenMax {
			return
		}
		for _, y := range got {
			if dictGet(y, "at") == at && dictGet(y, "on") == on {
				return
			}
		}
		x := NewDict("at", at, "module", ctx.Name, "proc", proc.Name, "line", line, "src", src, "on", on, "v", v)
		if len(obj) > 0 {
			x.Set("obj", mvStrsAny(obj))
		}
		if otype != nil {
			x.Set("otype", otype)
		}
		if len(reads) > 0 {
			x.Set("reads", mvDictsAny(reads))
		}
		e.MovWhen[full] = append(got, x)
	}
	for _, low := range mvSorted(onlyT, own) {
		put(low, true)
	}
	for _, low := range mvSorted(onlyF, own) {
		put(low, false)
	}
	// ветки присваивают переменной постоянные, дальше её передают туда, где назван регистр: при каком исходе код
	// доходит до регистра – по переключателям процедуры (mov_select); не вывести – зависит, исход неизвестен
	if len(through) == 0 || len(reads) == 0 {
		return
	}
	thr := mvSet{}
	for _, k := range mvSorted(through, own) {
		thr[k] = struct{}{}
	}
	sel := e.movSelect(proc, ctx, s, thr)
	for _, low := range mvSorted(thr, nil) {
		how, ok := sel[low]
		switch {
		case ok && how.skip:
			continue
		case ok && how.isBool:
			put(low, how.on)
			continue
		case ok && e.movSelPut(names[low], how, proc, ctx, frame):
			continue
		}
		put(low, nil)
	}
}

// ---------- «не записан» по допущению ----------

// MovShadowIf – mov_shadow_if: Режим допущений, проведение: условие решено – допущением (by – его ключ) или данными,
// посчитанными на допущениях (результат запроса, его выборка и выгрузка с отметкой «\x00assumed», mov_taint). Наборы
// движений, которые пишут непройденные ветки blocks (Записывать = Истина, Загрузить, Записать, Добавить у набора
// движений документа; цель – выражение без вызовов, его значение – в состоянии на условии), не записаны из-за
// допущения: mov_assumed {регистр: ключи}. Пишет ли ветка наборы, – по тексту (один раз на ветку).
func (e *Engine) MovShadowIf(blocks []bsl.Block, cond bsl.Expr, by []string, st *base.State) {
	var targets []bsl.Expr
	for _, b := range blocks {
		if len(b) > 0 {
			targets = append(targets, e.movShadowTargets(b)...)
		}
	}
	if len(targets) == 0 {
		return
	}
	keys := by
	if len(keys) == 0 {
		keys = e.movTaint(cond, st, false)
	}
	if len(keys) == 0 {
		return
	}
	for _, t := range targets {
		var v base.Value
		if err := base.CatchAny(func() { v = e.Quiet(t, st) }); err != nil {
			continue // цель не вычислить: не знаем, чей набор
		}
		c, ok := v.(*base.Coll)
		if !ok || c.Kind != "p:recset" {
			continue
		}
		d := mvProps(st.R(c))
		if !d.Has("\x00mov") {
			continue
		}
		full, _ := mvItem(d, "\x00mov").(string)
		got, ok := e.MovAssumed.Get(full)
		if !ok {
			got = []string{}
		}
		e.MovAssumed.Set(full, mvAddNew(got, keys))
	}
}

// movShadowTargets – mov_shadow_targets: Цели записи наборов в блоке (вложенные блоки тоже, вызовы – нет): выражения
// наборов – без вызовов.
func (e *Engine) movShadowTargets(block bsl.Block) []bsl.Expr {
	key := ShadowKey{&block[0], len(block)}
	if got, ok := e.ShadowCache[key]; ok {
		return got
	}
	var out []bsl.Expr
	var walk func(stmts bsl.Block)
	walk = func(stmts bsl.Block) {
		for _, s := range stmts {
			switch y := s.(type) {
			case *bsl.Set:
				if m, ok := y.Target.(*bsl.M); ok && (m.Key == "записывать" || m.Key == "write") {
					out = append(out, m.X)
				}
			case *bsl.Call:
				if f, ok := y.X.(*bsl.F); ok {
					if m, ok := f.Fn.(*bsl.M); ok {
						switch m.Key {
						case "загрузить", "load", "записать", "write", "добавить", "add":
							out = append(out, m.X)
						}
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
	plain := []bsl.Expr{}
	for _, t := range out {
		if mvPlainTarget(t) {
			plain = append(plain, t)
		}
	}
	e.ShadowCache[key] = plain
	return plain
}

// movTaint – mov_taint: Ключи допущений, на которых посчитаны данные условия: значения его частей без вызовов
// (переменные, свойства, элементы), – результат запроса, выборка, таблица значений с отметкой «\x00assumed». rows – и
// строки: строка такой таблицы значений, колонка строки, которую код не присвоил из-за данных на допущениях (отметка
// «\x00acol», mov_skip_rows).
func (e *Engine) movTaint(cond bsl.Expr, st *base.State, rows bool) []string {
	var keys []string
	todo := []bsl.Expr{cond}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if x == nil {
			continue
		}
		switch x.(type) {
		case *bsl.N, *bsl.M, *bsl.I:
			if mvPlainTarget(x) {
				var v base.Value
				if err := base.CatchAny(func() { v = e.Quiet(x, st) }); err != nil {
					v = nil
				}
				if c, ok := v.(*base.Coll); ok {
					if p := st.R(c).P(); p != nil && p.Has("\x00assumed") {
						keys = mvAddNew(keys, mvStrs(mvItem(p, "\x00assumed")))
					}
				}
				if rows {
					keys = mvAddNew(keys, e.movRowTaint(x, v, st))
				}
			}
		}
		switch y := x.(type) {
		case *bsl.F:
			for _, a := range y.Args {
				if a != nil {
					todo = append(todo, a)
				}
			}
			if m, ok := y.Fn.(*bsl.M); ok {
				todo = append(todo, m.X)
			}
		case *bsl.And:
			todo = append(todo, y.A, y.B)
		case *bsl.Or:
			todo = append(todo, y.A, y.B)
		case *bsl.Op:
			todo = append(todo, y.A, y.B)
		case *bsl.Not:
			todo = append(todo, y.X)
		case *bsl.Neg:
			todo = append(todo, y.X)
		case *bsl.I:
			todo = append(todo, y.X)
		case *bsl.M:
			todo = append(todo, y.X)
		}
	}
	return keys
}

// mvPlainTarget – _plain_target: Выражение без вызовов: переменная, свойство, элемент по индексу без вызовов,
// константа.
func mvPlainTarget(x bsl.Expr) bool {
	switch y := x.(type) {
	case *bsl.N, *bsl.C, *bsl.D, *bsl.Null:
		return true
	case *bsl.M:
		return mvPlainTarget(y.X)
	case *bsl.I:
		return mvPlainTarget(y.X) && mvPlainTarget(y.Index)
	}
	return false
}

// ---------- итог ----------

// MovWritten – mov_written: Набор движений записан (Записать): его записи – в результат movements (последняя запись
// набора важнее). maybe – записан ли, неизвестно (Записывать неизвестно); при неизвестном условии – тоже.
func (e *Engine) MovWritten(rs *base.Coll, st *base.State, maybe bool) {
	e.Eff++
	full, _ := mvItem(mvProps(st.R(rs)), "\x00mov").(string)
	e.MovLog = append(e.MovLog, MovLogEntry{Full: full, State: e.movState(rs, st, maybe || e.Uncertain != 0)})
}

// movState – mov_state: Набор → {"rows": [запись] | None – неизвестны, "partial": есть ли ещё записи, которых не знаем,
// "maybe"}.
func (e *Engine) movState(rs base.Value, st *base.State, maybe bool) *Dict {
	d := mvProps(mvR(st, rs))
	rows, isTuple := mvItem(d, "\x00rows").(base.Tuple)
	var recs any
	if isTuple && !d.Has("\x00read") {
		l := make([]any, len(rows))
		for i, r := range rows {
			l[i] = e.movRecord(r, st)
		}
		recs = l
	}
	out := NewDict("rows", recs, "partial", d.Has("\x00partial"), "maybe", maybe)
	if lin, ok := mvOpt(d, "\x00lin").(mvLin); ok {
		full, _ := mvItem(d, "\x00mov").(string)
		fields := e.movFields(full)
		parts := make([]any, len(lin))
		for i, p := range lin {
			f := NewDict()
			cols, _ := dictGet(p, "cols").(*Dict)
			for k, o := range cols.All() {
				if fields == nil {
					f.Set(k, o)
				} else if name, ok := fields.Get(k); ok {
					f.Set(name, o)
				}
			}
			parts[i] = NewDict("rows", dictGet(p, "rows"), "where", dictGet(p, "where"), "fields", f)
		}
		out.Set("parts", parts)
		var names []string
		mvLinAttrs(parts, &names)
		if len(names) > 0 {
			doc := NewDict()
			for _, n := range names {
				doc.Set(n, e.movValue(mvVar(st.Obj, py.Lower(n), base.U)))
			}
			out.Set("doc", doc)
		}
	}
	return out
}

// mvLinAttrs – _lin_attrs: Реквизиты шапки документа, которые читает lineage (источники и условия частей), – в out по
// порядку.
func mvLinAttrs(o any, out *[]string) {
	switch x := o.(type) {
	case []any:
		for _, y := range x {
			mvLinAttrs(y, out)
		}
	case []*Dict:
		for _, y := range x {
			mvLinAttrs(y, out)
		}
	case *Dict:
		if x == nil {
			return
		}
		if dictGet(x, "k") == "attr" {
			if n, ok := dictGet(x, "name").(string); ok && n != "" && !slices.Contains(*out, n) {
				*out = append(*out, n)
			}
		}
		for _, v := range x.Values() {
			switch v.(type) {
			case []any, []*Dict, *Dict:
				mvLinAttrs(v, out)
			}
		}
	}
}

// movRecord – mov_record: Запись набора → {Поле: значение словами}.
func (e *Engine) movRecord(r base.Value, st *base.State) *Dict {
	out := NewDict()
	for k, en := range mvProps(mvR(st, r)).All() {
		if !strings.HasPrefix(k, "\x00") {
			out.Set(en.Name, e.movValue(en.V))
		}
	}
	return out
}

// movValue – mov_value: Значение поля записи словами – как в журнале этапов.
func (e *Engine) movValue(v base.Value) string { return ValueText(e, v) }

// MovFinish – mov_finish: Конец проведения: наборы с Записывать = Истина, которые проведение не записало само, пишет
// платформа. → result["movements"]: [{"register": «Вид.Имя», "written": True | None – неизвестно | False, "rows":
// [запись] | None – неизвестны, "partial", "maybe"}] по порядку регистров документа.
func (e *Engine) MovFinish(st *base.State) {
	c := mvVar(st.Obj, "\x00movements", nil)
	out := py.NewDict[string, *Dict]()
	withState := func(full string, written any, state *Dict) *Dict {
		x := NewDict("register", full, "written", written)
		for k, v := range state.All() {
			x.Set(k, v)
		}
		return x
	}
	for _, m := range e.MovLog {
		state := m.State.(*Dict)
		var written any = true
		if truthy(dictGet(state, "maybe")) {
			written = nil
		}
		out.Set(m.Full, withState(m.Full, written, state))
	}
	if cc, ok := c.(*base.Coll); ok {
		for _, rs := range e.MovSets(cc, st) {
			full, _ := mvItem(mvProps(mvR(st, rs)), "\x00mov").(string)
			flag := base.Prop(rs, "записывать", base.U, st)
			if x, ok := out.Get(full); ok && dictGet(x, "written") == true {
				continue
			}
			if mvTrue(flag) {
				out.Set(full, withState(full, true, e.movState(rs, st, false)))
			} else if !mvFalse(flag) && !out.Has(full) {
				out.Set(full, withState(full, nil, e.movState(rs, st, true)))
			}
		}
	}
	order := e.MovMetaRegs()
	e.MovOut = []*Dict{}
	for _, f := range order {
		x, ok := out.Get(f)
		if !ok {
			x = NewDict("register", f, "written", false, "rows", []any{}, "partial", false, "maybe", false)
		}
		e.MovOut = append(e.MovOut, x)
	}
	for f, x := range out.All() {
		if !slices.Contains(order, f) {
			e.MovOut = append(e.MovOut, x)
		}
	}
	for _, x := range e.MovOut {
		if dictGet(x, "written") != false {
			e.extMovAssumedWritten(x) // (base.Ext) записанный, но пропущенный допущением: ext_mov_assumed.go
			continue
		}
		reg, _ := dictGet(x, "register").(string)
		if keys, ok := e.MovAssumed.Get(reg); ok {
			// не записан, потому что так решило допущение «пустая база» (условие или данные, mov_shadow_if)
			l := make([]any, len(keys))
			for i, k := range keys {
				l[i] = k
			}
			x.Set("assumed", l)
		}
		if em, ok := e.MovEmpty[reg]; ok {
			// код до регистра не дошёл: таблица движений пуста – все строки отсекло условие запроса (mov_empty_of)
			x.Set("empty", em)
		}
	}
	for _, x := range e.MovOut {
		// кто пишет (стек первой записи набора или непройденной ветки, которая его пишет) и условия, от которых
		// зависело, дойдёт ли код до регистра (mov_when_if)
		reg, _ := dictGet(x, "register").(string)
		by := e.MovBy[reg]
		if len(by) == 0 {
			by = e.MovTried[reg]
		}
		if len(by) > 0 {
			x.Set("by", by)
		}
		if w := e.MovWhen[reg]; len(w) > 0 {
			x.Set("when", mvDictsAny(w))
		}
		// реквизиты и колонки строк, которые читали запросы и условия «когда пишет», – кто их присвоил до
		// проведения (mov_col_set, mov_attr_set: ERP «Вернуть многооборотную тару» очищает «Перед записью»)
		var names []string
		add := func(k string) {
			if !slices.Contains(names, k) {
				names = append(names, k)
			}
		}
		doc, _ := dictGet(x, "doc").(*Dict)
		em, _ := dictGet(x, "empty").(*Dict)
		edoc, _ := dictGet(em, "doc").(*Dict)
		for _, d := range []*Dict{doc, edoc} {
			for _, k := range d.Keys() {
				add(k)
			}
		}
		for _, w := range e.MovWhen[reg] {
			rs, _ := dictGet(w, "reads").([]any)
			for _, r := range rs {
				if rd, ok := r.(*Dict); ok && dictGet(rd, "k") == "attr" {
					add(dictGet(rd, "name").(string))
				}
			}
		}
		setBy := NewDict()
		for _, nm := range names {
			if by, ok := e.MovColsBy.Get(nm); ok {
				setBy.Set(nm, by)
			}
		}
		if setBy.Len() > 0 {
			x.Set("set_by", setBy)
		}
	}
}

// sortedAny – sorted(set строк) списком JSON.
func sortedAny(xs []string) []any {
	s := slices.Clone(xs)
	slices.Sort(s)
	out := make([]any, len(s))
	for i, x := range s {
		out[i] = x
	}
	return out
}
