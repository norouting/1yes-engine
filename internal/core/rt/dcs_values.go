// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/dcs_values.py
package rt

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// dcsValuesState – поля раздела dcs_values, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type dcsValuesState struct {
	// Pressed – pressed: нажатия аналитика (AnalystSteps) – запись каждого нажатия; пустой – журнал не пишется
	Pressed []*Dict
	// dcvQsReg – qs_reg: uid колонок или выбираемых полей запроса СхемыЗапроса → (запрос, номер оператора)
	dcvQsReg map[int64]dcvQsOwner
	// dcvSchemas – dc_schemas: разобранные макеты схем по (имя, текст); nil – не разобран
	dcvSchemas map[[2]string]*dcs.Schema
	// dcvViews – схема из макета в частях для компоновки (кеш Go: dcs.Schema не меняется)
	dcvViews map[*dcs.Schema]*dcvSchema
}

// dcvQsOwner – (запрос, номер оператора | None) qs_reg.
type dcvQsOwner struct {
	q *base.Coll
	i base.Value
}

// dcvParam – параметр схемы (dcs.Schema.params или собранный кодом): значение – элемент XML (El) или как задал код
// (Py, Value).
type dcvParam struct {
	Name, Title                  string
	Value                        base.Value
	El                           *etree.Element
	Py, List, Restricted, Always bool
}

// dcvField – поле набора или вычисляемое поле схемы: путь, заголовок, выражение (у вычисляемого), типы, ОписаниеТипов
// (собранная кодом; nil – None).
type dcvField struct {
	Path, Title, Expr string
	Types             []string
	TD                base.Value
}

// dcvSchema – схема в частях, которые читает компоновка: dcs.Schema или _CodeSchema Python.
type dcvSchema struct {
	Name   string
	Sets   []*dcs.DataSet
	Links  []*dcs.Link
	Params *py.Dict[string, *dcvParam]
	Calc   *py.Dict[string, *dcvField]
	Fields *py.Dict[string, *dcvField]
	Totals *py.Dict[string, string]
	Code   bool        // isinstance(schema, _CodeSchema)
	Base   *dcs.Schema // _CodeSchema.base; nil – None
	title  func(path string) string
	src    *dcs.Schema      // схема из макета (не Code); nil – собранная кодом
	cs     *base.CodeSchema // собранная кодом (Code): заголовки, типы и поиск полей
}

// dcvCS – настройки или группировка для вывода компоновки (dcs.comp_settings, dcx_cs): выбор, поля группировки,
// вложенные группировки, есть ли другие элементы структуры, отбор, порядок.
type dcvCS struct {
	Selection []string
	Fields    []string
	Items     []*dcvCS
	Other     bool
	Filter    []base.Tuple
	Order     []dcvOrd
}

// dcvOrd – (поле, по убыванию) порядка.
type dcvOrd struct {
	Field string
	Desc  bool
}

// dcvNotKnownT – _NotKnown внутри dc_code_schema.
type dcvNotKnownT struct{}

var (
	dcvSqlComment = pyre.MustCompile(`//[^\n]*`, 0)
	dcvSqlStr     = pyre.MustCompile(`"(?:[^"]|"")*"`, 0)
	dcvAmpParam   = pyre.MustCompile(`&([^\W\d]\w*)`, 0)
	dcvAggCall    = pyre.MustCompile(`\b(\w+)\s*\(`, 0)
	dcvAggFull    = pyre.MustCompile(`\s*(\w+)\s*\(\s*(?:(РАЗЛИЧНЫЕ|DISTINCT)\s+)?(.*?)\s*\)\s*`, pyre.I|pyre.S)
	dcvPathRe     = pyre.MustCompile(`[\w.]+`, 0)
	dcvWordRe     = pyre.MustCompile(`[^\W\d]\w*`, 0)
)

// dcvExcStr – str(e) исключения Python.
func dcvExcStr(err error) string {
	var x *py.Exc
	if errors.As(err, &x) {
		return x.Msg
	}
	return err.Error()
}

// dcvRethrow – raise: исключение идёт дальше.
func dcvRethrow(err error) {
	if pe, ok := err.(base.PyErr); ok {
		base.Rethrow(pe)
	}
	panic(err)
}

// dcvEntry – d[key] тела свойств: нет – KeyError.
func dcvEntry(p *base.Props, key string) base.Entry {
	en, ok := p.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return en
}

// dcvVt – st.r(row).d["\x00vt"][1]: коллекция строки.
func dcvVt(row *base.Coll, st *base.State) base.Value {
	return dcvEntry(dcrProps(row, st), "\x00vt").V
}

// dcvColl – c как коллекция для st.r: не коллекция – AttributeError Python (у None и атомов нет .b).
func dcvColl(v base.Value) *base.Coll {
	c, ok := v.(*base.Coll)
	if !ok || c == nil {
		if ok {
			v = nil
		}
		py.Throw("AttributeError", "'"+base.PyTypeName(v)+"' object has no attribute 'b'")
	}
	return c
}

// dcvLower – x.lower() строки: не строка – AttributeError.
func dcvLower(v base.Value) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("AttributeError", "'"+base.PyTypeName(v)+"' object has no attribute 'lower'")
	}
	return py.Lower(s)
}

// dcvInt – isinstance(x, int) and not isinstance(x, bool) → число int (ok – да).
func dcvInt(v base.Value) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case base.TInt:
		if n, ok := base.Plain(x).(int64); ok {
			return n, true
		}
	}
	return 0, false
}

// dcvSeq – элементы кортежа или списка Python (колонки и записи результата запроса).
func dcvSeq(v base.Value) []base.Value {
	switch x := v.(type) {
	case base.Tuple:
		return x
	case []base.Value:
		return x
	}
	return nil
}

// dcvIn – x in xs (==: значения True, False, U).
func dcvIn(xs []base.Value, x base.Value) bool {
	for _, y := range xs {
		if base.Is(y, x) || base.Eq(y, x) {
			return true
		}
	}
	return false
}

// --- дерево значений и компоновка в коллекцию значений (пример мастера) ---

// TreeMember – tree_member: Строки и Родитель в дереве значений: у строки – её подчинённые строки и родитель (строка
// или Неопределено), у коллекции строк – строки (она сама) и родитель; _MISSING – не дерево или другое свойство.
// base.Missing – не свойство дерева.
func (e *Engine) TreeMember(v base.Value, key string, st *base.State) base.Value {
	c := dcvColl(v)
	rows, parent := key == "строки" || key == "rows", key == "родитель" || key == "parent"
	if c.Kind == "p:vtrow" {
		cont := dcvVt(c, st)
		if base.InTree(cont, st) == nil {
			return base.Missing
		}
		if rows {
			return e.TreeKids(c, st)
		}
		if parent {
			return base.Prop(cont, "\x00parent", nil, st)
		}
		return base.Missing
	}
	if base.InTree(c, st) == nil {
		return base.Missing
	}
	if rows {
		return c
	}
	if parent {
		return base.Prop(c, "\x00parent", nil, st)
	}
	return base.Missing
}

// TreeKids – tree_kids: Подчинённые строки строки дерева: коллекция с колонками дерева (общими), родитель – строка;
// создаётся при первом обращении.
func (e *Engine) TreeKids(row *base.Coll, st *base.State) *base.Coll {
	if en, ok := dcrProps(row, st).Get("\x00kids"); ok {
		return en.V.(*base.Coll)
	}
	cd := dcrProps(dcvColl(dcvVt(row, st)), st)
	rt := e.Rt()
	rt.Tok = st.Tok
	cols, tree := dcvEntry(cd, "колонки"), dcvEntry(cd, "\x00tree")
	rows := rt.Plist("vtrow", nil, false, false)
	kids := rt.NewColl("p:vt", base.PropsOf("колонки", cols, "\x00rows", base.H(rows), "\x00tree", tree,
		"\x00parent", base.H(row)), 0, false)
	st.W(row).P().Set("\x00kids", base.H(kids))
	return kids
}

// dcvTreeRows – tree_rows с partial как есть (и _MB).
func (e *Engine) dcvTreeRows(cont *base.Coll, st *base.State, sub bool) ([]base.Value, int8) {
	rb := st.R(base.VtRows(cont, st))
	out, unsure := []base.Value{}, rb.Partial
	for _, r := range dcrElems(rb) {
		out = append(out, r)
		if !sub {
			continue
		}
		if en, ok := dcrProps(dcvColl(r), st).Get("\x00kids"); ok {
			got, u := e.dcvTreeRows(en.V.(*base.Coll), st, true)
			out = append(out, got...)
			if unsure == 0 {
				unsure = u
			}
		}
	}
	return out, unsure
}

// TreeRows – tree_rows: Строки коллекции дерева по порядку: свои, с sub – и подчинённые (строка, затем её подчинённые)
// → (строки, есть ли неизвестные).
func (e *Engine) TreeRows(cont *base.Coll, st *base.State, sub bool) ([]*base.Coll, bool) {
	rows, unsure := e.dcvTreeRows(cont, st, sub)
	out := make([]*base.Coll, 0, len(rows))
	for _, r := range rows {
		if c, ok := r.(*base.Coll); ok {
			out = append(out, c)
		}
	}
	return out, unsure != 0
}

// dcvIndex – rows.index(x) (строки – по тождеству).
func dcvIndex(rows []base.Value, x base.Value) int {
	for i, r := range rows {
		if base.Is(r, x) {
			return i
		}
	}
	py.Throw("ValueError", "list.index(x): x not in list")
	return -1
}

// TreeMethod – tree_method: Методы коллекции строк дерева значений, которых нет у таблицы: Найти и НайтиСтроки с
// подчинёнными, Сортировать с подчинёнными; дерево – Скопировать (копия дерева); _MISSING – как у таблицы значений.
func (e *Engine) TreeMethod(cont *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(v) > 0 {
		x0 = v[0]
	}
	if key == "получитьэлементы" || key == "getitems" {
		return cont // ДанныеФормыДерево.ПолучитьЭлементы() – строки верхнего уровня
	}
	if key == "найтипоидентификатору" || key == "findbyid" {
		return e.TreeFindId(base.InTree(cont, st), x0, st)
	}
	find := key == "найти" || key == "find"
	var sub base.Value = false
	if find && len(v) > 2 {
		sub = v[2]
	} else if !find && len(v) > 1 {
		sub = v[1]
	}
	if (find || key == "найтистроки" || key == "findrows") && sub == true {
		rows, unsure := e.dcvTreeRows(cont, st, true)
		rb := &base.Body{D: &base.List{V: rows}, Partial: unsure}
		if find {
			var spec base.Value
			if s, ok := v[1].(string); ok {
				spec = s
			}
			cols := e.VtCols(cont, spec, st)
			if cols == nil {
				return base.U
			}
			conds := make([]ColCond, len(cols))
			for i, c := range cols {
				conds[i] = ColCond{c, x0}
			}
			found, maybe, unsure := e.VtMatch(rb, conds, true, st, true)
			if len(found) > 0 {
				before := false
				for _, m := range maybe {
					if dcvIndex(rows, m) < dcvIndex(rows, found[0]) {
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
			if len(maybe) > 0 || unsure != 0 {
				return base.U
			}
			return nil
		}
		xc, ok := x0.(*base.Coll)
		if !(ok && (xc.Kind == "struct" || xc.Kind == "fstruct") && st.R(xc).Partial == 0) {
			return e.Rt().NewColl("array", nil, 1, false)
		}
		var conds []ColCond
		for k, en := range st.R(xc).P().All() {
			if !en.Implicit {
				conds = append(conds, ColCond{k, en.V})
			}
		}
		found, maybe, unsure := e.VtMatch(rb, conds, false, st, false)
		partial := unsure
		if partial == 0 {
			partial = base.Bool8(len(maybe) > 0)
		}
		return e.Rt().NewColl("array", &base.List{V: append([]base.Value{}, found...)}, partial, false)
	}
	if (key == "сортировать" || key == "sort") && sub == true {
		rows := base.VtRows(cont, st)
		e.VtSort(cont, rows, st.R(rows), x0, st)
		for _, r := range dcrElems(st.R(base.VtRows(cont, st))) {
			if en, ok := dcrProps(dcvColl(r), st).Get("\x00kids"); ok {
				e.TreeMethod(en.V.(*base.Coll), key, v, st)
			}
		}
		return nil
	}
	if (key == "скопировать" || key == "copy") && base.InTree(cont, st) == cont {
		return e.Deep(cont, st, nil)
	}
	return base.Missing
}

// dcvRecInfo – self.rec_info[(тип, имя)] записи примера: нет – KeyError.
func (e *Engine) dcvRecInfo(r *base.Ref) *Dict {
	got, ok := e.RecInfo.Get(Key2{r.Type, r.Name})
	if !ok {
		py.Throw("KeyError", "("+py.ReprStr(r.Type)+", "+py.ReprStr(r.Name)+")")
	}
	return got
}

// dcvDem – (info.get("dem") or {}).get(low): искомое значение записи по требованию.
func dcvDem(info *Dict, low string) base.Value {
	if d, ok := dictGet(info, "dem").(*Dict); ok {
		v, _ := d.Get(low)
		return v
	}
	return nil
}

// dcvKids – rs["kids"].get(путь, ()): подчинённые записи набора.
func dcvKids(rs *Dict, path string) []*base.Ref {
	switch k := dictGet(rs, "kids").(type) {
	case *py.Dict[string, []*base.Ref]:
		got, _ := k.Get(path)
		return got
	case *Dict:
		got, _ := k.Get(path)
		switch l := got.(type) {
		case []*base.Ref:
			return l
		case []any:
			out := []*base.Ref{}
			for _, x := range l {
				if r, ok := x.(*base.Ref); ok {
					out = append(out, r)
				}
			}
			return out
		}
	}
	return nil
}

// dcvInOrder – ref in rs["order"].
func dcvInOrder(rs *Dict, ref base.Value) bool {
	switch l := dictGet(rs, "order").(type) {
	case []*base.Ref:
		for _, x := range l {
			if base.Eq(x, ref) {
				return true
			}
		}
	case []any:
		for _, x := range l {
			if base.Eq(x, ref) {
				return true
			}
		}
	}
	return false
}

// DemandRow – demand_row: Пример мастера: Найти(Значение, "Колонка") в строках дерева, выгруженного из записей набора
// по требованию кода, не нашёл (rec_demand): искомое – запись такого набора, которой нет в дереве (появилась после
// выгрузки), – её строка; у строки-родителя в колонке – запись такого набора, колонка – поле её объекта – подчинённая
// запись с искомым значением и её строка (в колонке родителя – новая запись). Строка – в дереве этого прогона, чтобы
// код шёл дальше; следующий прогон сборки выгрузит запись сам. Колонки строки, которые называются как поля объекта, –
// значения полей записи. → строка | None.
func (e *Engine) DemandRow(cont *base.Coll, col, x0 base.Value, st *base.State) base.Value {
	if _, ok := x0.(*base.Ref); !ok || base.InTree(cont, st) == nil {
		return nil
	}
	low := py.Lower(py.Strip(col.(string)))
	names := py.NewDict[string, string]()
	for _, c := range dcrElems(st.R(dcvColl(base.Prop(cont, "колонки", base.U, st)))) {
		if n, ok := base.Prop(c, "имя", base.U, st).(string); ok {
			names.Set(py.Lower(n), n)
		}
	}
	if !names.Has(low) {
		return nil
	}
	parent := base.Prop(cont, "\x00parent", nil, st)
	setOf := func(ref base.Value) (*Dict, *Dict) {
		r, ok := ref.(*base.Ref)
		if !ok {
			return nil, nil
		}
		info, has := e.RecInfo.Get(Key2{r.Type, r.Name})
		if !has || info == nil {
			return nil, nil
		}
		for _, x := range e.RecSets.Values() {
			if truthy(dictGet(x, "demand")) && dcvInOrder(x, ref) {
				return info, x
			}
		}
		return info, nil
	}
	info, rs := setOf(x0)
	pcol, hasPcol := "", false
	var newRef, ref base.Value
	if rs != nil && !truthy(dictGet(info, "fresh")) {
		return nil // запись была до прогона – выгрузка её знает: не нашлась – так и есть
	}
	if rs != nil {
		// запись набора, которой нет в выгрузке: родитель строки – её родитель
		var prec base.Value
		if pc, ok := parent.(*base.Coll); ok {
			for k, en := range dcrProps(pc, st).All() {
				if strings.HasPrefix(k, "\x00") {
					continue
				}
				if _, isRef := en.V.(*base.Ref); isRef {
					if _, s := setOf(en.V); s == rs {
						prec = en.V
						break
					}
				}
			}
		}
		ip, has := info.Get("parent")
		if !has {
			py.Throw("KeyError", py.ReprStr("parent"))
		}
		ipEmpty := ip.(*base.Ref).Kind == "empty"
		if (prec == nil) != ipEmpty || prec != nil && !base.Eq(prec, ip) {
			return nil
		}
		ref = x0
	} else {
		pc, ok := parent.(*base.Coll)
		if !ok {
			return nil
		}
		var prec base.Value
		found := false
		for k, en := range dcrProps(pc, st).All() {
			if strings.HasPrefix(k, "\x00") {
				continue
			}
			if _, s := setOf(en.V); s != nil {
				pcol, hasPcol, prec, found = k, true, en.V, true
				break
			}
		}
		if !found {
			return nil
		}
		_, rs = setOf(prec)
		m := e.metaRtOf(dictGet(rs, "kind").(string), dictGet(rs, "name").(string))
		var attrName string
		var attr *meta.Attr
		if m != nil {
			for n, a := range m.Attrs.All() {
				if py.Lower(n) == low {
					attrName, attr = n, a
					break
				}
			}
		}
		if attr == nil {
			return nil
		}
		// запись, которую уже создали в этом прогоне (форма владельца кладёт подчинённые вместе с записью), – она
		pr := prec.(*base.Ref)
		ppath, _ := dictGet(e.dcvRecInfo(pr), "path").(string)
		for _, x := range dcvKids(rs, ppath) {
			xi := e.dcvRecInfo(x)
			if truthy(dictGet(xi, "fresh")) && e.Rt().Eq1C(dcvDem(xi, low), x0) == true {
				newRef = x
				break
			}
		}
		if newRef == nil {
			title := attr.Synonym
			if title == "" {
				title = source.Humanize(attrName)
			}
			why := e.DemandWhy(title, x0, prec)
			fields := py.NewDict[string, base.Value]()
			fields.Set(low, x0)
			if got := e.RecDemand(rs, prec, fields, why, nil); got != nil {
				newRef = got
			}
		}
		ref = newRef
		if newRef == nil {
			return nil
		}
	}
	m := e.metaRtOf(dictGet(rs, "kind").(string), dictGet(rs, "name").(string))
	fields := NewSet[string]()
	if m != nil {
		for _, n := range m.Attrs.Keys() {
			fields.Add(py.Lower(n))
		}
	}
	for _, n := range []string{"ссылка", "наименование", "родитель", "владелец"} {
		fields.Add(n)
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	row := rt.VtRow(cont, st)
	rl := st.W(base.VtRows(cont, st)).L()
	rl.V = append(rl.V, row)
	b := st.W(row).P()
	for k, n := range names.All() {
		switch {
		case k == low:
			b.Set(k, base.E(n, x0))
		case hasPcol && k == pcol:
			b.Set(k, base.E(n, newRef))
		case fields.Has(k):
			b.Set(k, base.E(n, e.SampleAttr(ref.(*base.Ref), k, n)))
		}
	}
	return row
}

// TreeId – tree_id: ПолучитьИдентификатор() строки дерева данных формы: номер в дереве, постоянный для строки
// (tree_ids).
func (e *Engine) TreeId(row *base.Coll, st *base.State) base.Value {
	r := dcvColl(base.Value(row))
	en, ok := dcrProps(r, st).Get("\x00id")
	if !ok {
		tree := base.TreeOf(r, st)
		if tree == nil {
			return base.U
		}
		e.TreeIds(tree, st, false)
		en, ok = dcrProps(r, st).Get("\x00id")
	}
	if ok {
		return en.V
	}
	return base.U
}

// TreeIds – tree_ids: Идентификаторы строк дерева данных формы – как у платформы: номера дерева по порядку появления
// строк. Строки без номера получают следующие номера в прямом обходе; fresh – всё дерево заново с нуля
// (ЗначениеВРеквизитФормы: данные формы – новая коллекция). Два дерева, построенные кодом в одном порядке, получают
// одни номера.
func (e *Engine) TreeIds(tree *base.Coll, st *base.State, fresh bool) {
	t := dcvColl(base.Value(tree))
	var seq base.Value = int64(0)
	if en, ok := dcrProps(t, st).Get("\x00seq"); ok && !fresh {
		seq = en.V
	}
	rows, _ := e.dcvTreeRows(t, st, true)
	e.Rt().Tok = st.Tok
	for _, r := range rows {
		rc := r.(*base.Coll)
		if fresh || !dcrProps(rc, st).Has("\x00id") {
			st.W(rc).P().Set("\x00id", base.H(seq))
			seq = base.Add(seq, int64(1))
		}
	}
	st.W(t).P().Set("\x00seq", base.H(seq))
}

// dcvIdx – номер строки из НайтиПоИдентификатору: целое число → int; None – nil, ok; другое – не номер.
func dcvIdx(idx base.Value) (base.Value, bool, bool) {
	if _, isBool := idx.(bool); !isBool && base.Num(idx) && base.IsIntegerV(idx) {
		return base.IntOf(idx), false, true
	}
	if idx == nil {
		return nil, true, false
	}
	return nil, false, false
}

// TreeFindId – tree_find_id: НайтиПоИдентификатору: строка дерева данных формы с этим идентификатором; нет –
// Неопределено (у неполного дерева – неизвестно).
func (e *Engine) TreeFindId(tree *base.Coll, idx base.Value, st *base.State) base.Value {
	n, none, ok := dcvIdx(idx)
	if none {
		return nil
	}
	if !ok {
		return base.U
	}
	e.TreeIds(tree, st, false)
	rows, unsure := e.dcvTreeRows(tree, st, true)
	for _, r := range rows {
		var id base.Value
		if en, has := dcrProps(r.(*base.Coll), st).Get("\x00id"); has {
			id = en.V
		}
		if base.Eq(id, n) {
			return r
		}
	}
	if unsure == 0 {
		return nil
	}
	return base.U
}

// TreeRowMethod – tree_row_method: Строка дерева значений: Уровень() – число родителей, Владелец() – дерево. Строка
// дерева данных формы: ПолучитьЭлементы() – подчинённые строки, ПолучитьИдентификатор(), ПолучитьРодителя() – строка
// или Неопределено.
func (e *Engine) TreeRowMethod(row *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	switch key {
	case "получитьэлементы", "getitems":
		return e.TreeKids(row, st)
	case "получитьидентификатор", "getid":
		return e.TreeId(row, st)
	case "получитьродителя", "getparent":
		return base.Prop(dcvVt(row, st), "\x00parent", nil, st)
	}
	if (key == "свойство" || key == "property") && base.FormTree(row, st) {
		var x0 base.Value = base.U
		if len(v) > 0 {
			x0 = v[0]
		}
		if s, ok := x0.(string); ok {
			return dcrHas(st.R(row), py.Lower(s)) // колонка дерева данных формы
		}
		return base.U
	}
	if key == "уровень" || key == "level" {
		n, cont := int64(0), dcvVt(row, st)
		for {
			par, ok := base.Prop(cont, "\x00parent", nil, st).(*base.Coll)
			if !ok {
				return n
			}
			n, cont = n+1, dcvVt(par, st)
		}
	}
	if key == "владелец" || key == "owner" {
		if t := base.InTree(dcvVt(row, st), st); t != nil {
			return t
		}
		return nil
	}
	return base.U
}

// dcvNew – dc_new: Новые объекты компоновки в коллекцию значений и ДеревоЗначений (пример мастера); _MISSING – другие.
func (e *Engine) dcvNew(name string, vals []base.Value) base.Value {
	rt := e.Rt()
	switch name {
	case "деревозначений", "valuetree":
		return rt.Vtree(nil)
	case "схемакомпоновкиданных", "datacompositionschema":
		return rt.DcxSchema() // схема, которую соберёт код
	case "схемазапроса", "queryschema":
		return rt.QsSchema() // текст пакета туда и обратно (qs_method)
	case "источникдоступныхнастроеккомпоновкиданных", "datacompositionavailablesettingssource":
		o := rt.Pobj("dcsource", nil, false)
		var x base.Value = base.U
		if len(vals) > 0 {
			x = vals[0]
		}
		o.B.P().Set("\x00schema", base.H(x))
		return o
	}
	kind := map[string]string{"компоновщикмакетакомпоновкиданных": "dctplcomposer",
		"datacompositiontemplatecomposer": "dctplcomposer", "процессоркомпоновкиданных": "dcproc",
		"datacompositionprocessor": "dcproc", "процессорвыводарезультатакомпоновкиданныхвколлекциюзначений": "dcoutvc",
		"datacompositionresultvaluecollectionoutputprocessor":         "dcoutvc",
		"процессорвыводарезультатакомпоновкиданныхвтабличныйдокумент": "dcouttd",
		"datacompositionresultspreadsheetdocumentoutputprocessor":     "dcouttd"}[name]
	if kind != "" {
		return rt.Pobj(kind, nil, false)
	}
	return base.Missing
}

// QsMethod – qs_method: СхемаЗапроса (пример мастера) – текст пакета туда и обратно: УстановитьТекстЗапроса,
// ПакетЗапросов (Количество, Получить, [i]), у запроса выбора – поля компоновки (ПоляВыбораКомпоновкиДанных) и отборы
// компоновки частей объединения (Операторы[i].ВыраженияОтбораКомпоновкиДанных): Добавить(Выражение), Псевдоним,
// ИспользоватьРеквизиты; ТаблицаДляПомещения и ВыбиратьРазрешенные запроса (чтение и запись); ПолучитьТекстЗапроса –
// текст с блоками {ВЫБРАТЬ ...} и {ГДЕ ...}, ПОМЕСТИТЬ и РАЗРЕШЕННЫЕ (qs_text). Другие методы и свойства схема не
// знает – после них текст неизвестен.
func (e *Engine) QsMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(v) > 0 {
		x0 = v[0]
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	if c.Kind == "p:qschema" {
		lst := base.Prop(c, "пакетзапросов", nil, st)
		if key == "установитьтекстзапроса" || key == "setquerytext" {
			b := st.W(dcvColl(lst))
			if s, ok := x0.(string); ok {
				var qs []base.Value
				for _, t := range dcs.BatchTexts(s) {
					qs = append(qs, rt.QsStmt(dcs.Qs{}, t))
					if base.Ext {
						extQsProps(qs[len(qs)-1].(*base.Coll)) // сверх оракула (ext_query.go)
					}
				}
				b.D, b.Partial = &base.List{V: qs}, 0
			} else {
				b.D, b.Partial = &base.List{}, 1
			}
			if e.dcvQsReg == nil {
				e.dcvQsReg = map[int64]dcvQsOwner{}
			}
			for _, x := range b.L().V {
				q := dcvColl(x)
				if q.Kind == "p:qsq" { // чьи колонки и выбираемые поля (ВыбираемыеПоля.Добавить)
					e.dcvQsReg[dcvColl(base.Prop(q, "колонки", base.U, nil)).UID] = dcvQsOwner{q, nil}
					if base.Ext { // и операторы (Операторы.Добавить: ext_qs_union.go)
						e.dcvQsReg[dcvColl(base.Prop(q, "операторы", base.U, nil)).UID] = dcvQsOwner{q, nil}
					}
					for _, op := range dcrElems(dcvColl(base.Prop(q, "операторы", base.U, nil)).B) {
						e.dcvQsReg[dcvColl(base.Prop(op, "выбираемыеполя", base.U, nil)).UID] = dcvQsOwner{q,
							base.Prop(op, "\x00i", base.U, nil)}
					}
				}
			}
			return nil
		}
		if key == "получитьтекстзапроса" || key == "getquerytext" {
			return e.dcvQsText(dcvColl(lst), st)
		}
		st.W(dcvColl(lst)).Partial = 1
		return base.U
	}
	if strings.HasPrefix(c.Kind, "p:list:") {
		if base.Ext { // объединение схемой (ext_qs_union.go)
			if ref, ok := e.extQsCols[c.UID]; ok {
				if got, ok := e.extQsColMethod(c, ref, key, v, st); ok {
					return got
				}
			} else if (key == "добавить" || key == "add") && c.Kind == "p:list:qsop" {
				if got, ok := e.extQsAddOp(c, x0, st); ok {
					return got
				}
			} else if (key == "очистить" || key == "clear") && c.Kind == "p:list:qsexpr" && e.extQsClear(c, st) {
				return nil
			} else if (key == "добавить" || key == "add") && c.Kind == "p:list:qsexpr" && len(v) > 1 {
				// Добавить(Выражение, Индекс): поле не в конец списка вывод не умеет
				if n, ok := dcvInt(v[1]); !ok || n != int64(len(dcrElems(st.R(c)))) {
					st.W(c).Partial = 1
					return base.U
				}
			}
		}
		b := st.R(c)
		d := dcrElems(b)
		if key == "количество" || key == "count" {
			return base.Count(len(d), b.Partial != 0)
		}
		if key == "получить" || key == "get" {
			if n, ok := dcvInt(x0); ok && 0 <= n && n < int64(len(d)) {
				return d[n]
			}
			return base.U
		}
		if (key == "добавить" || key == "add") && (c.Kind == "p:list:qsdcf" || c.Kind == "p:list:qsdcw") {
			if s, ok := x0.(string); ok {
				x := rt.Pobj(c.Kind[len("p:list:"):], []base.NV{{N: "Выражение", V: s}, {N: "Псевдоним", V: ""},
					{N: "ИспользоватьРеквизиты", V: false}}, false)
				l := st.W(c).L()
				l.V = append(l.V, x)
				return x
			}
		}
		if (key == "найти" || key == "find") && (c.Kind == "p:list:qscol" || c.Kind == "p:list:qsdcf") && b.Partial == 0 {
			if s, ok := x0.(string); ok { // колонка, поле компоновки – по псевдониму
				for _, x := range d {
					if al, ok := base.Prop(x, "псевдоним", nil, st).(string); ok && py.Lower(al) == py.Lower(s) {
						return x
					}
				}
				return nil
			}
			i, has := -1, false
			if xc, ok := x0.(*base.Coll); ok && xc.Kind == "p:qsexpr" {
				i, has = e.dcvQsPlace(c, xc, st)
			}
			if c.Kind == "p:list:qscol" && has {
				if i < len(d) {
					return d[i] // колонка выбираемого поля – по его месту
				}
				return nil
			}
		}
		if (key == "удалить" || key == "delete") && c.Kind == "p:list:qscol" && b.Partial == 0 {
			e.dcvQsDropColumn(c, x0, st)
			return nil
		}
		if (key == "индекс" || key == "indexof") && b.Partial == 0 {
			for i, x := range d {
				if base.Is(x, x0) {
					return int64(i)
				}
			}
			return int64(-1)
		}
		if (key == "добавить" || key == "add") && c.Kind == "p:list:qsexpr" && b.Partial == 0 {
			if s, ok := x0.(string); ok {
				// выбираемое поле оператора: колонка – по его месту (нет такой – новая «ПолеN»)
				owner, has := e.dcvQsReg[c.UID]
				i := len(d)
				x := rt.Pobj("qsexpr", nil, false)
				x.B.P().Set("\x00text", base.H(s))
				x.B.P().Set("\x00new", base.H(true))
				l := st.W(c).L()
				l.V = append(l.V, x)
				if has {
					cols := dcvColl(base.Prop(owner.q, "колонки", nil, st))
					if cb := st.R(cols); cb.Partial == 0 && len(dcrElems(cb)) <= i {
						n := len(dcrElems(st.R(cols)))
						col := rt.Pobj("qscol", []base.NV{{N: "Псевдоним", V: "Поле" + py.Str(int64(n+1))}}, false)
						cl := st.W(cols).L()
						cl.V = append(cl.V, col)
					}
				}
				return x
			}
		}
		st.W(c).Partial = 1
		return base.U
	}
	if base.Ext && (c.Kind == "p:qsq" || c.Kind == "p:qsdrop") && (key == "получитьтекстзапроса" || key == "getquerytext") {
		return e.extQsText(c, st) // сверх оракула: текст этого запроса пакета (ext_query.go)
	}
	st.W(c).P().Set("\x00dirty", base.H(true)) // метод запроса или оператора схемы – текст неизвестен
	return base.U
}

// dcvQsPlace – qs_place: Место выбираемого поля x в списке своего оператора (= номер его колонки) запроса, чьи
// колонки cols; нет – false.
func (e *Engine) dcvQsPlace(cols *base.Coll, x *base.Coll, st *base.State) (int, bool) {
	owner, ok := e.dcvQsReg[cols.UID]
	if !ok {
		return 0, false
	}
	for _, op := range dcrElems(st.R(dcvColl(base.Prop(owner.q, "операторы", nil, st)))) {
		for k, y := range dcrElems(st.R(dcvColl(base.Prop(op, "выбираемыеполя", nil, st)))) {
			if base.Is(y, x) {
				return k, true
			}
		}
	}
	return 0, false
}

// dcvQsDropColumn – qs_drop_column: Колонки.Удалить(колонка или номер): колонка и поле на её месте во всех операторах;
// удалённое поле из текста запроса вырезает ПолучитьТекстЗапроса (\x00dels оператора – номера в исходном тексте).
func (e *Engine) dcvQsDropColumn(cols *base.Coll, x base.Value, st *base.State) {
	b := st.R(cols)
	d := dcrElems(b)
	var i base.Value = x
	if xc, ok := x.(*base.Coll); ok {
		i = nil
		for k, y := range d {
			if base.Is(y, xc) {
				i = int64(k)
				break
			}
		}
	}
	owner, has := e.dcvQsReg[cols.UID]
	n, isInt := dcvInt(i)
	if !isInt || !(0 <= n && n < int64(len(d))) || !has {
		if has {
			st.W(owner.q).P().Set("\x00dirty", base.H(true))
		}
		return
	}
	cl := st.W(cols).L()
	cl.V = slices.Delete(cl.V, int(n), int(n)+1)
	for _, op := range dcrElems(st.R(dcvColl(base.Prop(owner.q, "операторы", nil, st)))) {
		lst := dcvColl(base.Prop(op, "выбираемыеполя", nil, st))
		lb := st.R(lst)
		ld := dcrElems(lb)
		if lb.Partial != 0 || n >= int64(len(ld)) {
			st.W(owner.q).P().Set("\x00dirty", base.H(true))
			continue
		}
		if orig, ok := base.Prop(ld[n], "\x00orig", nil, st).(int64); ok {
			dels := append(base.Tuple{}, dcvSeq(base.Prop(op, "\x00dels", base.Tuple{}, st))...)
			st.W(dcvColl(op)).P().Set("\x00dels", base.H(append(dels, orig)))
		}
		ll := st.W(lst).L()
		ll.V = slices.Delete(ll.V, int(n), int(n)+1)
	}
}

// dcvQsSelects – qs_selects: Удалённые и новые выбираемые поля частей запроса (Колонки.Удалить, ВыбираемыеПоля.Добавить)
// → [(номера удалённых в тексте, [(выражение, псевдоним колонки)])] по частям | false – неизвестно.
func (e *Engine) dcvQsSelects(q *base.Coll, ops *base.Body, st *base.State) ([]dcs.QsSelectEdit, bool) {
	cols := st.R(dcvColl(base.Prop(q, "колонки", nil, st)))
	cd := dcrElems(cols)
	out := []dcs.QsSelectEdit{}
	for _, op := range dcrElems(ops) {
		lb := st.R(dcvColl(base.Prop(op, "выбираемыеполя", nil, st)))
		var dels []int
		for _, x := range dcvSeq(base.Prop(op, "\x00dels", base.Tuple{}, st)) {
			n, _ := dcvInt(x)
			dels = append(dels, int(n))
		}
		type nw struct {
			i int
			x *base.Coll
		}
		var news []nw
		for i, x := range dcrElems(lb) {
			if xc := dcvColl(x); dcrHas(st.R(xc), "\x00new") {
				news = append(news, nw{i, xc})
			}
		}
		if len(news) > 0 && (cols.Partial != 0 || lb.Partial != 0) {
			return nil, false
		}
		got := [][2]string{}
		for _, it := range news {
			x, okX := dcvEntry(st.R(it.x).P(), "\x00text").V.(string)
			var al base.Value
			if it.i < len(cd) {
				al = base.Prop(cd[it.i], "псевдоним", nil, st)
			}
			als, okA := al.(string)
			if !okX || !okA {
				return nil, false
			}
			got = append(got, [2]string{x, als})
		}
		out = append(out, dcs.QsSelectEdit{Dels: dels, New: got})
	}
	return out, true
}

// dcvQsText – qs_text: ПолучитьТекстЗапроса: тексты запросов пакета через «;», у запроса выбора – с полями и отборами
// компоновки (dcs.qs_render); пакет неизвестен или схема менялась тем, чего пример не знает, – неизвестно.
func (e *Engine) dcvQsText(lst *base.Coll, st *base.State) base.Value {
	b := st.R(lst)
	if b.Partial != 0 {
		return base.U
	}
	item := func(x base.Value, where bool) (string, bool) {
		d := dcrProps(dcvColl(x), st)
		ex := dcrGet(d, "выражение", base.U)
		alias := dcrGet(d, "псевдоним", base.U)
		attrs := dcrGet(d, "использоватьреквизиты", base.U)
		xs, ok1 := ex.(string)
		as, ok2 := alias.(string)
		ab, ok3 := attrs.(bool)
		if !ok1 || !ok2 || !ok3 || d.Has("\x00dirty") {
			return "", false
		}
		s := xs
		if ab {
			if where {
				s = "(" + xs + ").*"
			} else {
				s = xs + ".*"
			}
		}
		if as != "" {
			s += " КАК " + as
		}
		return s, true
	}
	out := []string{}
	for _, qv := range dcrElems(b) {
		q, isColl := qv.(*base.Coll)
		d := base.NewProps()
		if isColl {
			d = dcrProps(q, st)
		}
		text, ok := dcrGet(d, "\x00text", base.U).(string)
		if !ok || d.Has("\x00dirty") {
			return base.U
		}
		if q.Kind == "p:qsq" {
			fl := st.R(dcvColl(base.Prop(q, "полявыборакомпоновкиданных", nil, st)))
			ops := st.R(dcvColl(base.Prop(q, "операторы", nil, st)))
			if fl.Partial != 0 || ops.Partial != 0 {
				return base.U
			}
			fields, wheres := []string{}, [][]string{}
			bad := false
			for _, x := range dcrElems(fl) {
				if dcrHas(st.R(dcvColl(x)), "\x00old") {
					continue
				}
				s, ok := item(x, false)
				bad = bad || !ok
				fields = append(fields, s)
			}
			for _, op := range dcrElems(ops) {
				od := dcrProps(dcvColl(op), st)
				lw := st.R(dcvColl(base.Prop(op, "выраженияотборакомпоновкиданных", nil, st)))
				if od.Has("\x00dirty") || lw.Partial != 0 {
					return base.U
				}
				w := []string{}
				for _, x := range dcrElems(lw) {
					s, ok := item(x, true)
					bad = bad || !ok
					w = append(w, s)
				}
				wheres = append(wheres, w)
			}
			selects, ok := e.dcvQsSelects(q, ops, st)
			if bad || !ok {
				return base.U
			}
			text = dcs.QsRender(text, fields, wheres, selects)
			if base.Ext { // части – копии операторов в конце объединения (ext_qs_union.go)
				if text, ok = e.extQsUnion(q, text, st); !ok {
					return base.U
				}
			}
			// таблица для помещения и выбор разрешённых, которые поставил код (СхемыЗапросов.Установить
			// ПомещениеВоВременнуюТаблицу, УстановитьВыборкуРазрешенныхЗаписей)
			head := base.Tuple{dcrGet(d, "таблицадляпомещения", base.U), dcrGet(d, "выбиратьразрешенные", base.U)}
			was, _ := dcrGet(d, "\x00head", head).(base.Tuple)
			if !(len(was) == 2 && base.Eq(head[0], was[0]) && base.Eq(head[1], was[1])) {
				into, ok1 := head[0].(string)
				allowed, ok2 := head[1].(bool)
				if !ok1 || !ok2 {
					return base.U
				}
				text = dcs.QsSetHead(text, into, allowed)
			}
		}
		out = append(out, text)
	}
	return strings.Join(out, ";\n")
}

// DcSchema – dc_schema: Макет – схема компоновки данных → СхемаКомпоновкиДанных: варианты настроек и настройки по
// умолчанию (их XML – скрытое «\x00xml», для вывода компоновки), разобранная схема – скрытое «\x00schema».
func (e *Engine) DcSchema(text, name string) base.Value {
	if e.dcvSchemas == nil {
		e.dcvSchemas = map[[2]string]*dcs.Schema{}
	}
	key := [2]string{name, text}
	schema, ok := e.dcvSchemas[key]
	if !ok {
		var err error
		if x := base.CatchAny(func() { schema, err = dcs.NewSchema(text, name, e.MetaOf) }); x != nil {
			err = x
		}
		if err != nil {
			if t := py.TypeOf(err); t != "ValueError" && t != "ParseError" {
				dcvRethrow(err)
			}
			e.SampleNotes = append(e.SampleNotes, "схема компоновки "+name+" не разобрана: "+dcvExcStr(err))
			schema = nil
		}
		e.dcvSchemas[key] = schema
	}
	if schema == nil {
		return base.U
	}
	rt := e.Rt()
	settings := func(v *base.DcVariant) base.Value {
		var s *base.Coll
		if x := base.CatchAny(func() { s = rt.DcSettings(dcs.ParseSettings(v.Settings, schema)) }); x != nil {
			switch x.PyType() {
			case "AttributeError", "KeyError", "TypeError", "ValueError":
				return rt.Empty("?")
			}
			base.Rethrow(x)
		}
		s.B.P().Set("\x00xml", base.H(v.Settings))
		return s
	}
	vs := []base.Value{}
	for _, v := range schema.Variants {
		vs = append(vs, rt.Pobj("dcvariant", []base.NV{{N: "Имя", V: v.Name}, {N: "Представление", V: v.Title},
			{N: "Настройки", V: settings(v)}}, false))
	}
	plist := rt.Plist("dcvariant", vs, false, false)
	var def base.Value
	if len(schema.Variants) > 0 {
		def = settings(schema.Variants[0])
	} else {
		def = rt.DcSettings(nil)
	}
	obj := rt.Pobj("dcschema", []base.NV{{N: "ВариантыНастроек", V: plist}, {N: "НастройкиПоУмолчанию", V: def},
		{N: "НаборыДанных", V: rt.Empty("?")}, {N: "Параметры", V: rt.Empty("?")}}, false)
	obj.B.P().Set("\x00schema", base.H(schema))
	return obj
}

// dcvSetProp – o.b.d[k] = (o.b.d[k][0], x, False).
func dcvSetProp(o *base.Coll, k string, x base.Value) {
	d := o.B.P()
	d.Set(k, base.E(dcvEntry(d, k).Name, x))
}

// dcvTD – _td(types), если это ОписаниеТипов, иначе TypeDesc(()).
func dcvTD(types []string) base.Value {
	if td, ok := base.Td(types).(*base.TypeDesc); ok {
		return td
	}
	return &base.TypeDesc{}
}

// DcMaterialize – dc_materialize: Пример мастера: схема компоновки из макета, коллекции которой взял код (НаборыДанных,
// СвязиНаборовДанных, ВычисляемыеПоля, ПоляИтога, Параметры), – объектами, как схема, которую собирает код
// (_dcx_schema): наборы с полями и наборами объединения, связи, вычисляемые поля, ресурсы, параметры – из XML макета.
// Дальше код правит её объекты, компонуется она по ним (dc_code_schema); варианты и настройки по умолчанию – прежние,
// сведения о полях макета (заголовки, типы) – из разобранной схемы. → nil (None).
func (e *Engine) DcMaterialize(sch *base.Coll, st *base.State) base.Value {
	schema, _ := base.Prop(sch, "\x00schema", nil, st).(*dcs.Schema)
	if schema == nil {
		return nil
	}
	rt := e.Rt()
	var dset func(ds *dcs.DataSet) *base.Coll
	dset = func(ds *dcs.DataSet) *base.Coll {
		o := rt.DcxNew("dcxset", base.Get(base.DcxSetTypes, ds.Kind, ""))
		if o == nil {
			return nil
		}
		src := ""
		if ds.Kind == "query" {
			src = "ИсточникДанных1"
		}
		for _, kv := range []base.NV{{N: "имя", V: ds.Name}, {N: "запрос", V: ds.Query}, {N: "имяобъекта", V: ds.Object},
			{N: "источникданных", V: src}} {
			dcvSetProp(o, kv.N, kv.V)
		}
		flds := []base.Value{}
		for _, pf := range ds.Fields {
			path, fld := pf[0], pf[1]
			f := rt.DcxNew("dcxfield", "поленабораданныхсхемыкомпоновкиданных")
			info, _ := schema.Fields.Get(py.Lower(path))
			var types []string
			title := ""
			if info != nil {
				types, title = info.Types, info.Title
			}
			for _, kv := range []base.NV{{N: "поле", V: fld}, {N: "путькданным", V: path}, {N: "заголовок", V: title},
				{N: "типзначения", V: dcvTD(types)}} {
				dcvSetProp(f, kv.N, kv.V)
			}
			flds = append(flds, f)
		}
		dcvSetProp(o, "поля", rt.Plist("dcxfield", flds, false, false))
		items := []base.Value{}
		for _, x := range ds.Items {
			if got := dset(x); got != nil {
				items = append(items, got)
			}
		}
		dcvSetProp(o, "элементы", rt.Plist("dcxset", items, false, false))
		return o
	}
	obj := func(elem string, vals []base.NV) base.Value {
		o := rt.DcxNew(elem, "")
		for _, kv := range vals {
			dcvSetProp(o, kv.N, kv.V)
		}
		return o
	}
	links := []base.Value{}
	for _, x := range schema.Links {
		links = append(links, obj("dcxlink", []base.NV{{N: "наборданныхисточник", V: x.Src},
			{N: "наборданныхприемник", V: x.Dst}, {N: "выражениеисточник", V: x.SrcExpr},
			{N: "выражениеприемник", V: x.DstExpr}, {N: "параметр", V: x.Param}, {N: "начальноевыражение", V: x.Start},
			{N: "условиесвязи", V: x.Cond}, {N: "списокпараметров", V: x.List}}))
	}
	calc := []base.Value{}
	for k, x := range schema.Calc.All() {
		title := ""
		if f, _ := schema.Fields.Get(k); f != nil {
			title = f.Title
		}
		calc = append(calc, obj("dcxcalc", []base.NV{{N: "путькданным", V: x.Path}, {N: "выражение", V: x.Expr},
			{N: "заголовок", V: title}, {N: "типзначения", V: dcvTD(x.Types)}}))
	}
	totals := []base.Value{}
	for k, x := range schema.Totals.All() {
		path := k
		if f, _ := schema.Fields.Get(k); f != nil && f.Path != "" {
			path = f.Path
		}
		totals = append(totals, obj("dcxtotal", []base.NV{{N: "путькданным", V: path}, {N: "выражение", V: x}}))
	}
	params := []base.Value{}
	for _, p := range schema.Params.Values() {
		use := "авто"
		if p.Always {
			use = "всегда"
		}
		params = append(params, obj("dcxparam", []base.NV{{N: "имя", V: p.Name}, {N: "заголовок", V: p.Title},
			{N: "типзначения", V: dcvTD(p.Types)}, {N: "значение", V: rt.DcParamValue(base.DcParam{El: p.Value})},
			{N: "ограничениеиспользования", V: p.Restricted}, {N: "доступенсписокзначений", V: p.List},
			{N: "использование", V: &base.SysVal{Enum: "использованиепараметра", Name: use}}}))
	}
	w := st.W(sch).P()
	sets := []base.Value{}
	for _, ds := range schema.Sets {
		if got := dset(ds); got != nil {
			sets = append(sets, got)
		}
	}
	src := []base.Value{obj("dcxsrc", []base.NV{{N: "имя", V: "ИсточникДанных1"}, {N: "типисточникаданных", V: "Local"}})}
	for _, x := range []struct {
		key, name, elem string
		items           []base.Value
	}{{"наборыданных", "НаборыДанных", "dcxset", sets}, {"связинаборовданных", "СвязиНаборовДанных", "dcxlink", links},
		{"вычисляемыеполя", "ВычисляемыеПоля", "dcxcalc", calc}, {"поляитога", "ПоляИтога", "dcxtotal", totals},
		{"параметры", "Параметры", "dcxparam", params}, {"источникиданных", "ИсточникиДанных", "dcxsrc", src}} {
		w.Set(x.key, base.E(x.name, rt.Plist(x.elem, x.items, false, false)))
	}
	w.Set("\x00code", base.H(true))
	w.Set("\x00base", base.H(schema))
	return nil
}

// dcvTplView – dcs.Schema в частях компоновки (кеш на схему).
func (e *Engine) dcvTplView(s *dcs.Schema) *dcvSchema {
	if v, ok := e.dcvViews[s]; ok {
		return v
	}
	v := &dcvSchema{Name: s.Name, Sets: s.Sets, Links: s.Links, Totals: s.Totals, title: s.FieldTitle,
		Params: py.NewDict[string, *dcvParam](), Fields: py.NewDict[string, *dcvField](),
		Calc: py.NewDict[string, *dcvField](), src: s}
	for k, p := range s.Params.All() {
		v.Params.Set(k, &dcvParam{Name: p.Name, Title: p.Title, El: p.Value, List: p.List, Restricted: p.Restricted,
			Always: p.Always})
	}
	for k, f := range s.Fields.All() {
		v.Fields.Set(k, &dcvField{Path: f.Path, Title: f.Title, Types: f.Types})
	}
	for k, c := range s.Calc.All() {
		v.Calc.Set(k, &dcvField{Path: c.Path, Expr: c.Expr, Types: c.Types})
	}
	if e.dcvViews == nil {
		e.dcvViews = map[*dcs.Schema]*dcvSchema{}
	}
	e.dcvViews[s] = v
	return v
}

// dcvSchemaOf – dc_schema_of: СхемаКомпоновкиДанных → разобранная: из макета – dcs.Schema, собранная кодом –
// _CodeSchema; иначе nil.
func (e *Engine) dcvSchemaOf(sch base.Value, st *base.State) *dcvSchema {
	c, ok := sch.(*base.Coll)
	if !ok || c.Kind != "p:dcschema" {
		return nil
	}
	if dcrHas(st.R(c), "\x00code") {
		return e.dcvCodeSchema(c, st)
	}
	if s, ok := base.Prop(c, "\x00schema", nil, st).(*dcs.Schema); ok && s != nil {
		return e.dcvTplView(s)
	}
	return nil
}

// dcvCodeSchema – dc_code_schema: Схема, которую собрал код, → _CodeSchema; коллекция с неизвестными элементами – nil.
func (e *Engine) dcvCodeSchema(sch *base.Coll, st *base.State) (out *dcvSchema) {
	items := func(obj base.Value, name string) []*base.Coll {
		c, ok := base.Prop(obj, name, nil, st).(*base.Coll)
		if !ok {
			panic(dcvNotKnownT{})
		}
		b := st.R(c)
		if b.Partial != 0 || !b.IsList() {
			panic(dcvNotKnownT{})
		}
		var got []*base.Coll
		for _, x := range b.L().V {
			if xc, ok := x.(*base.Coll); ok {
				got = append(got, xc)
			}
		}
		return got
	}
	text := func(obj base.Value, name string) string {
		s, _ := base.Prop(obj, name, "", st).(string)
		return s
	}
	tdOf := func(obj base.Value) base.Value {
		if td, ok := base.Prop(obj, "типзначения", nil, st).(*base.TypeDesc); ok && len(td.Names) > 0 {
			return td
		}
		return nil
	}
	fields := py.NewDict[string, *dcvField]()
	var conv func(ds *base.Coll) *dcs.DataSet
	conv = func(ds *base.Coll) *dcs.DataSet {
		kind, _ := base.Prop(ds, "\x00setkind", "?", st).(string)
		flds := [][2]string{}
		for _, f := range items(ds, "поля") {
			if base.Prop(f, "\x00fkind", "", st) != "field" {
				continue
			}
			path := text(f, "путькданным")
			if path == "" {
				path = text(f, "поле")
			}
			if path == "" {
				continue
			}
			fld := text(f, "поле")
			if fld == "" {
				fld = path
			}
			flds = append(flds, [2]string{path, fld})
			if !fields.Has(py.Lower(path)) {
				fields.Set(py.Lower(path), &dcvField{Path: path, Title: text(f, "заголовок"), Types: []string{},
					TD: tdOf(f)})
			}
		}
		out := &dcs.DataSet{Name: text(ds, "имя"), Kind: kind, Query: text(ds, "запрос"), Object: text(ds, "имяобъекта"),
			Fields: flds, Items: []*dcs.DataSet{}}
		if kind == "union" {
			for _, x := range items(ds, "элементы") {
				out.Items = append(out.Items, conv(x))
			}
		}
		return out
	}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(dcvNotKnownT); ok {
				out = nil
				return
			}
			panic(r)
		}
	}()
	sets := []*dcs.DataSet{}
	for _, ds := range items(sch, "наборыданных") {
		sets = append(sets, conv(ds))
	}
	links := []*dcs.Link{}
	for _, x := range items(sch, "связинаборовданных") {
		links = append(links, &dcs.Link{Src: text(x, "наборданныхисточник"), Dst: text(x, "наборданныхприемник"),
			SrcExpr: text(x, "выражениеисточник"), DstExpr: text(x, "выражениеприемник"), Param: text(x, "параметр"),
			List: base.Prop(x, "списокпараметров", false, st) == true, Start: text(x, "начальноевыражение"),
			Cond: text(x, "условиесвязи")})
	}
	params := py.NewDict[string, *dcvParam]()
	for _, x := range items(sch, "параметры") {
		n := text(x, "имя")
		use := base.Prop(x, "использование", base.U, st)
		if n != "" {
			title := text(x, "заголовок")
			if title == "" {
				title = source.Humanize(n)
			}
			sv, isSys := use.(*base.SysVal)
			params.Set(py.Lower(n), &dcvParam{Name: n, Title: title, Value: base.Prop(x, "значение", nil, st), Py: true,
				List:       base.Prop(x, "доступенсписокзначений", false, st) == true,
				Restricted: base.Prop(x, "ограничениеиспользования", false, st) == true,
				Always:     isSys && (sv.Name == "всегда" || sv.Name == "always")})
		}
	}
	// параметры запросов наборов (и в блоках компоновки {&П}) платформа сама делает параметрами схемы: компоновщик
	// их знает, УстановитьЗначениеПараметра находит
	todo := append([]*dcs.DataSet{}, sets...)
	for len(todo) > 0 {
		ds := todo[0]
		todo = append(todo[1:], ds.Items...)
		q := dcvSqlStr.Sub(`""`, dcvSqlComment.Sub(" ", ds.Query, 0), 0)
		seen := map[string]bool{}
		for _, n := range dcvAmpParam.FindAll(q) {
			if seen[n] {
				continue
			}
			seen[n] = true
			if !params.Has(py.Lower(n)) {
				params.Set(py.Lower(n), &dcvParam{Name: n, Title: source.Humanize(n), Py: true})
			}
		}
	}
	calc := py.NewDict[string, *dcvField]()
	for _, x := range items(sch, "вычисляемыеполя") {
		path := text(x, "путькданным")
		td := tdOf(x)
		if path != "" {
			calc.Set(py.Lower(path), &dcvField{Path: path, Expr: text(x, "выражение"), Types: []string{}, TD: td,
				Title: text(x, "заголовок")})
		}
	}
	totals := py.NewDict[string, string]()
	for _, x := range items(sch, "поляитога") {
		if p := text(x, "путькданным"); p != "" {
			totals.Set(py.Lower(p), text(x, "выражение"))
		}
	}
	bs, _ := base.Prop(sch, "\x00base", nil, st).(*dcs.Schema)
	name := ""
	var sb base.SchemaBase
	if bs != nil {
		name, sb = bs.Name, bs
	}
	cf := func(d *py.Dict[string, *dcvField]) *py.Dict[string, *base.CodeField] {
		out := py.NewDict[string, *base.CodeField]()
		for k, f := range d.All() {
			out.Set(k, &base.CodeField{Path: f.Path, Title: f.Title, TD: f.TD})
		}
		return out
	}
	cs := base.NewCodeSchema(name, sets, links, params, cf(calc), cf(fields), totals, sb)
	return &dcvSchema{Name: name, Sets: sets, Links: links, Params: params, Calc: calc, Fields: fields, Totals: totals,
		Code: true, Base: bs, title: cs.FieldTitle, cs: cs}
}

// dcvCSOf – dcs.comp_settings → dcvCS (без отбора и порядка).
func dcvCSOf(c *dcs.CompSettings) *dcvCS {
	out := &dcvCS{Selection: c.Selection, Fields: c.Fields, Other: c.Other, Items: []*dcvCS{}}
	for _, x := range c.Items {
		out.Items = append(out.Items, dcvCSOf(x))
	}
	return out
}

// dcvCs – dcx_cs: Настройки или группировка, которые собрал код (объекты), → как dcs.comp_settings, и ещё отбор
// (dcx_filter) и порядок [(поле, по убыванию)]; элементы выбора, полей группировки или структуры неизвестны – nil.
func (e *Engine) dcvCs(node *base.Coll, st *base.State) *dcvCS {
	items := func(obj base.Value, part string) ([]*base.Coll, bool) {
		c := base.Prop(obj, part, nil, st)
		if cc, ok := c.(*base.Coll); ok && !strings.HasPrefix(cc.Kind, "p:list:") {
			c = base.Prop(cc, "элементы", nil, st)
		}
		cc, ok := c.(*base.Coll)
		if !ok {
			return nil, false
		}
		b := st.R(cc)
		if b.Partial != 0 || !b.IsList() {
			return nil, false
		}
		out := []*base.Coll{}
		for _, x := range b.L().V {
			if xc, ok := x.(*base.Coll); ok && base.Prop(xc, "использование", true, st) != false {
				out = append(out, xc)
			}
		}
		return out, true
	}
	var sel func(lst []*base.Coll) []string
	sel = func(lst []*base.Coll) []string {
		out := []string{}
		for _, x := range lst {
			switch {
			case x.Kind == "p:dcselauto":
				out = append(out, "auto")
			case x.Kind == "p:dcselfield":
				if f, ok := base.Prop(x, "поле", nil, st).(*base.DcsField); ok {
					out = append(out, f.Path)
				}
			case x.Kind == "p:dcselfolder":
				sub, _ := items(x, "элементы")
				for _, y := range sel(sub) {
					if y != "auto" {
						out = append(out, y)
					}
				}
			}
		}
		res := []string{}
		for _, x := range out {
			if x != "" {
				res = append(res, x)
			}
		}
		return res
	}
	got, ok := items(node, "выбор")
	if !ok {
		return nil
	}
	fields := []string{}
	if node.Kind == "p:dcgroup" || node.Kind == "p:dctgroup" || node.Kind == "p:dccgroup" {
		gf, ok := items(node, "полягруппировки")
		if !ok {
			return nil
		}
		for _, x := range gf {
			if f, ok := base.Prop(x, "поле", nil, st).(*base.DcsField); x.Kind == "p:dcgroupfield" && ok && f.Path != "" {
				fields = append(fields, f.Path)
			}
		}
	}
	var b *base.Body
	if s, ok := base.Prop(node, "структура", nil, st).(*base.Coll); ok && base.ItemsKinds[s.Kind] {
		b = st.R(base.ItemsList(s, st))
	}
	if b == nil || b.Partial != 0 {
		return nil
	}
	kids, other := []*dcvCS{}, false
	for _, x := range dcrElems(b) {
		xc, ok := x.(*base.Coll)
		if !ok || base.Prop(xc, "использование", true, st) == false {
			continue
		}
		if xc.Kind != "p:dcgroup" {
			other = true
			continue
		}
		k := e.dcvCs(xc, st)
		if k == nil {
			return nil
		}
		kids = append(kids, k)
	}
	order := []dcvOrd{}
	ol, _ := items(node, "порядок")
	for _, x := range ol {
		f, ok := base.Prop(x, "поле", nil, st).(*base.DcsField)
		if x.Kind == "p:dcorderfield" && ok && f.Path != "" {
			d, isSys := base.Prop(x, "типупорядочивания", nil, st).(*base.SysVal)
			order = append(order, dcvOrd{f.Path, isSys && (d.Name == "убыв" || d.Name == "desc")})
		}
	}
	flt, fok := e.dcvFilter(base.Prop(node, "отбор", nil, st), st)
	if flt == nil {
		flt = []base.Tuple{}
	}
	return &dcvCS{Selection: sel(got), Fields: fields, Items: kids, Other: other || !fok, Filter: flt, Order: order}
}

// dcvFilter – dcx_filter: Отбор компоновки из объектов → [("cmp", поле, вид сравнения, правое) | ("grp", тип,
// [узлы])] (только используемые элементы); элементы неизвестны – false.
func (e *Engine) dcvFilter(f base.Value, st *base.State) ([]base.Tuple, bool) {
	var lst base.Value
	if fc, ok := f.(*base.Coll); ok {
		lst = base.Prop(fc, "элементы", nil, st)
	}
	lc, ok := lst.(*base.Coll)
	if !ok {
		return nil, false
	}
	b := st.R(lc)
	if b.Partial != 0 {
		return nil, false
	}
	out := []base.Tuple{}
	for _, x := range dcrElems(b) {
		xc, ok := x.(*base.Coll)
		if !ok {
			if _, isMaybe := x.(*base.Maybe); x == base.U || isMaybe {
				return nil, false // элемент неизвестен (пути разошлись: в одном группа, в другом элемент)
			}
			continue
		}
		if base.Prop(xc, "использование", true, st) != true {
			continue
		}
		switch xc.Kind {
		case "p:filtergroup":
			sub, ok := e.dcvFilter(xc, st)
			t := base.Prop(xc, "типгруппы", nil, st)
			if !ok {
				return nil, false
			}
			kind := "and"
			if sv, isSys := t.(*base.SysVal); isSys {
				kind = sv.Name
			}
			out = append(out, base.Tuple{"grp", kind, sub})
		case "p:filteritem":
			left, okL := base.Prop(xc, "левоезначение", nil, st).(*base.DcsField)
			cmp, okC := base.Prop(xc, "видсравнения", nil, st).(*base.SysVal)
			if !okL || !okC {
				return nil, false
			}
			out = append(out, base.Tuple{"cmp", left.Path, base.Get(base.Cmp, cmp.Name, cmp.Name),
				base.Prop(xc, "правоезначение", nil, st)})
		}
	}
	return out, true
}

// dcvFilterRecs – dcx_filter_recs: Записи, которые проходят отбор (подчинённые записи иерархии – тоже); не решить –
// false.
func (e *Engine) dcvFilterRecs(schema *dcvSchema, flt []base.Tuple, recs []*base.DcNode,
	params *py.Dict[string, base.Value], st *base.State) ([]*base.DcNode, bool) {
	out := []*base.DcNode{}
	for _, n := range recs {
		r := e.dcvPass(schema, flt, n, params, st, "and")
		if r == base.U {
			return nil, false
		}
		if r == true {
			if len(n.Kids) > 0 {
				kids, ok := e.dcvFilterRecs(schema, flt, n.Kids, params, st)
				if !ok {
					return nil, false
				}
				n = &base.DcNode{V: n.V, C: n.C, Kids: kids}
			}
			out = append(out, n)
		}
	}
	return out, true
}

// dcvPass – dcx_pass: Отбор над записью: Истина, Ложь, U; kind – тип группы (and, or, not).
func (e *Engine) dcvPass(schema *dcvSchema, flt []base.Tuple, node *base.DcNode, params *py.Dict[string, base.Value],
	st *base.State, kind string) base.Value {
	res := []base.Value{}
	for _, it := range flt {
		if it[0] == "grp" {
			res = append(res, e.dcvPass(schema, it[2].([]base.Tuple), node, params, st, it[1].(string)))
			continue
		}
		path, cmp, right := it[1].(string), it[2].(string), it[3]
		left := e.dcvValue(schema, node, path, params, st)
		if f, ok := right.(*base.DcsField); ok {
			right = e.dcvValue(schema, node, f.Path, params, st)
		}
		res = append(res, e.DcxCmp(left, cmp, right, st))
	}
	switch kind {
	case "or", "группаили", "orgroup":
		if dcvIn(res, true) {
			return true
		}
		if dcvIn(res, base.U) {
			return base.U
		}
		return false
	}
	var r base.Value = true
	if dcvIn(res, false) {
		r = false
	} else if dcvIn(res, base.U) {
		r = base.U
	}
	switch kind {
	case "not", "группане", "notgroup":
		if b, ok := r.(bool); ok {
			return !b
		}
		return base.U
	}
	return r
}

// DcxCmp – dcx_cmp: Сравнение элемента отбора компоновки: Истина, Ложь, U.
func (e *Engine) DcxCmp(left base.Value, cmp string, right base.Value, st *base.State) base.Value {
	if left == base.U || right == base.U {
		return base.U
	}
	switch cmp {
	case "filled", "notfilled":
		f := e.Rt().Filled(left, st)
		if f == base.U {
			return base.U
		}
		if cmp == "filled" {
			return f
		}
		return f != true
	case "inlist", "notinlist", "inhierarchy", "inlistbyhierarchy", "notinhierarchy", "notinlistbyhierarchy":
		var vals []base.Value
		if _, ok := right.(*base.Coll); ok {
			vals = e.QList(right, st)
		} else {
			vals = []base.Value{right}
		}
		hits := make([]base.Value, len(vals))
		for i, x := range vals {
			hits[i] = e.dcvEq(left, x, strings.Contains(cmp, "hierarchy"), st)
		}
		var r base.Value = false
		if dcvIn(hits, true) {
			r = true
		} else if dcvIn(hits, base.U) {
			r = base.U
		}
		if b, ok := r.(bool); ok && strings.HasPrefix(cmp, "not") {
			return !b
		}
		return r
	case "equal", "notequal":
		var r base.Value = false
		if left != base.NULL {
			r = e.Rt().Eq1C(left, right)
		}
		if b, ok := r.(bool); ok && cmp != "equal" {
			return !b
		}
		return r
	case "less", "lessorequal", "greater", "greaterorequal":
		op := map[string]string{"less": "<", "lessorequal": "<=", "greater": ">", "greaterorequal": ">="}[cmp]
		return e.Binop(op, left, right)
	case "contains", "notcontains", "beginswith", "notbeginswith":
		ls, okL := left.(string)
		rs, okR := right.(string)
		if okL && okR {
			var r bool
			if strings.Contains(cmp, "contains") {
				r = strings.Contains(py.Lower(ls), py.Lower(rs))
			} else {
				r = strings.HasPrefix(py.Lower(ls), py.Lower(rs))
			}
			if strings.HasPrefix(cmp, "not") {
				return !r
			}
			return r
		}
	}
	return base.U
}

// dcvEq – dcx_eq: Равенство в отборе; в иерархии – ещё подчинённые записи набора примера (родитель по цепочке).
func (e *Engine) dcvEq(left, right base.Value, hier bool, st *base.State) base.Value {
	r := e.Rt().Eq1C(left, right)
	if r != false || !hier {
		return r
	}
	var info *Dict
	if ref, ok := left.(*base.Ref); ok {
		info, _ = e.RecInfo.Get(Key2{ref.Type, ref.Name})
	}
	for info != nil {
		par, ok := info.Get("parent")
		if !ok {
			py.Throw("KeyError", py.ReprStr("parent"))
		}
		if e.Rt().Eq1C(par, right) == true {
			return true
		}
		info = nil
		if ref, ok := par.(*base.Ref); ok {
			info, _ = e.RecInfo.Get(Key2{ref.Type, ref.Name})
		}
	}
	return false
}

// dcvTotal – dc_total: Ресурс (выражение поля итога схемы) по записям группировки: агрегатные функции (dc_agg) и
// выражение компоновки над ними («СУММА(А) - СУММА(Б)», ЕСТЬNULL...) – с их значениями; не разобрать – неизвестно.
func (e *Engine) dcvTotal(schema *dcvSchema, text string, nodes []*base.DcNode, params *py.Dict[string, base.Value],
	st *base.State) base.Value {
	aggs, i, out := []string{}, 0, []string{}
	for _, m := range dcvAggCall.FindIter(text) {
		if m.Start(0) < i || !base.QfnAgg.Has(py.Lower(m.Group(1))) {
			continue
		}
		depth, j := 0, m.End(0)-1
		for j < len(text) {
			switch text[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth == 0 {
				break
			}
			j++
		}
		if depth != 0 {
			return base.U
		}
		out = append(out, text[i:m.Start(0)]+"ИтогКомпоновки__"+py.Str(int64(len(aggs))))
		aggs = append(aggs, text[m.Start(0):j+1])
		i = j + 1
	}
	if len(aggs) == 0 {
		return base.U
	}
	vals := make([]base.Value, len(aggs))
	for k, a := range aggs {
		vals[k] = e.dcvAgg(schema, a, nodes, params, st)
	}
	rest := strings.Join(out, "") + text[i:]
	if py.Strip(rest) == "ИтогКомпоновки__0" {
		return vals[0]
	}
	for _, v := range vals {
		if v == base.U {
			return base.U
		}
	}
	v := py.NewDict[string, base.Value]()
	for n, x := range vals {
		v.Set("итогкомпоновки__"+py.Str(int64(n)), x)
	}
	return e.dcvEval(schema, rest, &base.DcNode{V: v, C: py.NewDict[string, base.Value]()}, params, st)
}

// dcvAgg – dc_agg: Агрегатная функция ресурса по записям группировки: СУММА, МАКСИМУМ, МИНИМУМ, СРЕДНЕЕ,
// КОЛИЧЕСТВО [РАЗЛИЧНЫЕ] от поля или выражения; NULL не считается; другое – неизвестно.
func (e *Engine) dcvAgg(schema *dcvSchema, expr string, nodes []*base.DcNode, params *py.Dict[string, base.Value],
	st *base.State) base.Value {
	m := dcvAggFull.FullMatch(expr)
	if m == nil {
		return base.U
	}
	name, ok := base.QfnAgg.Get(py.Lower(m.Group(1)))
	if !ok {
		return base.U
	}
	arg := m.Group(3)
	vals := []base.Value{}
	for _, n := range nodes {
		var x base.Value
		if dcvPathRe.FullMatch(arg) != nil {
			x = e.dcvValue(schema, n, arg, params, st)
		} else {
			x = e.dcvEval(schema, arg, n, params, st)
		}
		if x == base.U {
			return base.U
		}
		if x != base.NULL && x != nil {
			vals = append(vals, x)
		}
	}
	if g, ok := m.GroupOK(2); ok && g != "" {
		rows := make([][]base.Value, len(vals))
		for i, x := range vals {
			rows[i] = []base.Value{x}
		}
		vals = vals[:0:0]
		for _, r := range base.QDistinct(rows) {
			vals = append(vals, r[0])
		}
	}
	if name == "количество" {
		return int64(len(vals))
	}
	if len(vals) == 0 {
		if name != "сумма" {
			return base.NULL
		}
		return int64(0)
	}
	allNum, allStr := true, true
	for _, x := range vals {
		if !base.Num(x) {
			allNum = false
		}
		if _, ok := x.(string); !ok {
			allStr = false
		}
	}
	if name == "сумма" || name == "среднее" {
		if !allNum {
			return base.U
		}
		var sum base.Value = int64(0)
		for _, x := range vals {
			sum = base.Add(sum, x)
		}
		if name == "среднее" {
			sum = base.TrueDiv(sum, int64(len(vals)))
		}
		return base.Norm(sum)
	}
	if allNum || allStr {
		best := vals[0]
		for _, x := range vals[1:] {
			var better bool
			if allStr {
				if name == "максимум" {
					better = x.(string) > best.(string)
				} else {
					better = x.(string) < best.(string)
				}
			} else if name == "максимум" {
				better = base.Gt(x, best)
			} else {
				better = base.Lt(x, best)
			}
			if better {
				best = x
			}
		}
		return best
	}
	return base.U
}

// DcFillParams – dc_fill_params: Настройки, загруженные в компоновщик, связанный со схемой
// (Инициализировать(ИсточникДоступныхНастроек)): в параметрах данных – все параметры схемы, как у платформы
// (ПараметрыДанных.Элементы.Найти находит и параметр с ограничением использования); нет в варианте – значение из
// схемы, использование – у параметра «Всегда».
func (e *Engine) DcFillParams(comp *base.Coll, st *base.State) {
	schema := e.dcvSchemaOf(base.Prop(comp, "\x00source", nil, st), st)
	settings, ok := base.Prop(comp, "настройки", nil, st).(*base.Coll)
	if schema == nil || !ok || settings.Kind != "p:dcsettings" {
		return
	}
	lst, ok := base.Prop(base.Prop(settings, "параметрыданных", nil, st), "элементы", nil, st).(*base.Coll)
	if !ok {
		return
	}
	have := NewSet[string]()
	for _, x := range dcrElems(st.R(lst)) {
		if _, ok := x.(*base.Coll); ok {
			p := base.Prop(x, "параметр", "", st)
			if !stmtTruthy(p) {
				p = ""
			}
			have.Add(dcvLower(p))
		}
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	var add []base.Value
	for n, p := range schema.Params.All() {
		if !have.Has(n) {
			add = append(add, rt.ParamValue(p.Name, rt.DcParamValue(base.DcParam{Py: p.Py, Value: p.Value, El: p.El}),
				p.Always, false))
		}
	}
	if len(add) > 0 {
		l := st.W(lst).L()
		l.V = append(l.V, add...)
	}
}

// dcvParamValue – _dc_param_value(p).
func (e *Engine) dcvParamValue(p *dcvParam) base.Value {
	return e.Rt().DcParamValue(base.DcParam{Py: p.Py, Value: p.Value, El: p.El})
}

// DcMethod – dc_method: КомпоновщикМакетаКомпоновкиДанных.Выполнить(Схема, Настройки, ...) – макет: схема и снимок
// настроек; ПроцессорКомпоновкиДанных.Инициализировать(Макет, ВнешниеНаборыДанных, ...);
// ПроцессорВыводаРезультатаКомпоновки ДанныхВКоллекциюЗначений: УстановитьОбъект, Вывести (dc_output).
func (e *Engine) DcMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(v) > 0 {
		x0 = v[0]
	}
	rt := e.Rt()
	switch {
	case c.Kind == "p:dctplcomposer" && (key == "выполнить" || key == "execute"):
		var settings base.Value = base.U
		if len(v) > 1 {
			settings = v[1]
		}
		rt.Tok = st.Tok
		// значения параметров макета – из настроек и схемы (их код может поменять до компоновки)
		var schema *dcvSchema
		if e.Track {
			schema = e.dcvSchemaOf(x0, st)
		}
		if base.Ext && schema != nil {
			e.extSchemaLinks(schema.Sets) // сверх оракула: запросы схемы, которую компонует код отчёта (ext_compose.go)
		}
		vals := py.NewDict[string, base.Value]()
		if _, ok := settings.(*base.Coll); ok && schema != nil {
			vals = e.dcvParams(schema, settings, st)
		}
		items := []base.Value{}
		for k, x := range vals.All() {
			name := k
			if p, _ := schema.Params.Get(k); p != nil && p.Name != "" {
				name = p.Name
			}
			items = append(items, rt.Pobj("dctplparam", []base.NV{{N: "Имя", V: name}, {N: "Значение", V: x}}, false))
		}
		pl := rt.Plist("dctplparam", items, schema == nil, false)
		sets := []base.Value{}
		for _, x := range e.dcTplSets(schema, settings, st) {
			sets = append(sets, rt.Pobj("dctplset", []base.NV{{N: "Имя", V: x.ds.Name}, {N: "Запрос", V: x.text}}, false))
		}
		o := rt.Pobj("dctpl", []base.NV{{N: "ЗначенияПараметров", V: pl},
			{N: "НаборыДанных", V: rt.Plist("dctplset", sets, schema == nil, false)}}, false)
		o.B.P().Set("\x00schema", base.H(x0))
		var snap base.Value = base.U
		if sc, ok := settings.(*base.Coll); ok && sc.Kind == "p:dcsettings" {
			snap = e.Deep(settings, st, nil)
		}
		o.B.P().Set("\x00settings", base.H(snap))
		return o
	case c.Kind == "p:dcproc" && (key == "инициализировать" || key == "initialize"):
		b := st.W(c).P()
		b.Set("\x00tpl", base.H(x0))
		var ext base.Value
		if len(v) > 1 {
			ext = v[1]
		}
		b.Set("\x00ext", base.H(ext))
		return nil
	case c.Kind == "p:dcoutvc" && (key == "установитьобъект" || key == "setobject"):
		st.W(c).P().Set("\x00target", base.H(x0))
		return nil
	case c.Kind == "p:dcoutvc" && (key == "вывести" || key == "output"):
		return e.dcvOutput(c, x0, st)
	case c.Kind == "p:dcouttd" && (key == "установитьдокумент" || key == "setdocument"):
		return nil
	case c.Kind == "p:dcouttd" && (key == "вывести" || key == "output"):
		var tpl base.Value
		if p, ok := x0.(*base.Coll); ok && p.Kind == "p:dcproc" {
			tpl = base.Prop(p, "\x00tpl", nil, st)
		}
		if t, ok := tpl.(*base.Coll); ok && e.composeOut != nil {
			e.composeCode = &composeCode{t, base.Prop(x0, "\x00ext", nil, st)}
		}
		return nil
	}
	return base.U
}

// dcvTainted – есть ли во внешних наборах (структура таблиц значений) значения от объектов примера.
func (e *Engine) dcvTainted(xsets *base.Coll, st *base.State) bool {
	var vts []base.Value
	switch d := st.R(xsets).D.(type) {
	case *base.Props:
		for _, en := range d.Values() {
			vts = append(vts, en.V)
		}
	case *base.List:
		py.Throw("AttributeError", "'list' object has no attribute 'values'")
	case *base.VMap:
		for _, x := range d.Values() {
			py.Throw("TypeError", "'"+base.PyTypeName(x)+"' object is not subscriptable")
		}
	}
	for _, vt := range vts {
		vc, ok := vt.(*base.Coll)
		if !ok || vc.Kind != "p:vt" {
			continue
		}
		for _, r := range dcrElems(st.R(base.VtRows(vc, st))) {
			rc, ok := r.(*base.Coll)
			if !ok {
				continue
			}
			for k, en := range dcrProps(rc, st).All() {
				if !strings.HasPrefix(k, "\x00") && e.Tainted(en.V, st, 0) {
					return true
				}
			}
		}
	}
	return false
}

// dcvOutput – dc_output: Вывод результата компоновки в таблицу или дерево значений (объект из УстановитьОбъект, иначе
// новая таблица): записи наборов данных схемы (запрос – примерные записи, объект – внешний набор, рекурсивная связь –
// иерархия записей), вычисляемые поля, выбор и группировки настроек. Не вычислить (схема не из макета, записи
// неизвестны, в структуре таблица или диаграмма) – строки неизвестны.
func (e *Engine) dcvOutput(out *base.Coll, proc base.Value, st *base.State) base.Value {
	rt := e.Rt()
	rt.Tok = st.Tok
	target := base.Prop(out, "\x00target", nil, st)
	var tpl base.Value
	if pc, ok := proc.(*base.Coll); ok && pc.Kind == "p:dcproc" {
		tpl = base.Prop(pc, "\x00tpl", nil, st)
	}
	tc, tplColl := tpl.(*base.Coll)
	var sch, settings base.Value
	if tplColl {
		sch = base.Prop(tc, "\x00schema", nil, st)
	}
	schema := e.dcvSchemaOf(sch, st)
	if tplColl {
		settings = base.Prop(tc, "\x00settings", nil, st)
	}
	var xml *etree.Element
	if sc, ok := settings.(*base.Coll); ok {
		xml, _ = base.Prop(sc, "\x00xml", nil, st).(*etree.Element)
	}
	hasXML := xml != nil
	tgt, ok := target.(*base.Coll)
	if !ok || tgt.Kind != "p:vt" {
		tgt = rt.Vt(nil)
	}
	// настройки из варианта схемы – по XML; собранные кодом и у схемы, которую правил код, – по объектам (с отбором и
	// порядком: группировки и поля код добавляет объектами)
	edited := schema != nil && schema.Code
	var cs *dcvCS
	if hasXML && !edited {
		cs = dcvCSOf(dcs.CompSettingsOf(xml))
	} else if sc, ok := settings.(*base.Coll); ok && sc.Kind == "p:dcsettings" {
		cs = e.dcvCs(sc, st)
	}
	if cs != nil && hasXML && e.Track && !edited {
		// настройки из схемы, отбор в которые добавил код (УстановитьОтбор по полям схемы), – с этим отбором
		if flt, _ := e.dcvFilter(base.Prop(settings, "отбор", nil, st), st); len(flt) > 0 {
			c2 := *cs
			c2.Filter = flt
			cs = &c2
		}
	}
	why := ""
	switch {
	case schema == nil:
		why = "схема не из макета и не собрана кодом"
	case cs == nil:
		why = "настройки не из схемы"
	case cs.Other:
		why = "в структуре не только группировки"
	}
	var params *py.Dict[string, base.Value]
	var recs []*base.DcNode
	if why == "" {
		params = e.dcvParams(schema, settings, st)
		if tplColl {
			if tv, ok := base.Prop(tc, "значенияпараметров", nil, st).(*base.Coll); ok {
				for _, x := range dcrElems(st.R(tv)) {
					if n, ok := base.Prop(x, "имя", nil, st).(string); ok {
						params.Set(py.Lower(n), base.Prop(x, "значение", nil, st)) // значение параметра макета
					}
				}
			}
		}
		flt, ext := e.dcvExt(schema, cs.Filter)
		// отбор по полю расширения запроса: у схемы из кода – в примерные записи регистра (q_reg_rows), у схемы из
		// макета – в условие частей запроса (q_ext_where)
		isTpl := !schema.Code || schema.Base != nil
		sAll, sTpl, sRel, sHints := e.QExtAll, e.QExtTpl, e.DcRel, e.DcHints
		if isTpl {
			e.QExtAll, e.QExtTpl = py.NewDict[string, any](), ext
		} else {
			e.QExtAll, e.QExtTpl = ext, py.NewDict[string, any]()
		}
		e.DcHints = py.NewDict[string, any]()
		if e.Track {
			for k, x := range base.DcxHints(flt).All() {
				e.DcHints.Set(k, x)
			}
		}
		// внешние наборы с записями примера (правила его статей и т. п.) – компоновка про пример: её запросы –
		// примерными записями, как запрос с такими параметрами
		xsets := base.Prop(proc, "\x00ext", nil, st)
		if !e.DcRel && e.Track {
			if xc, ok := xsets.(*base.Coll); ok {
				e.DcRel = e.dcvTainted(xc, st)
			}
		}
		var known bool
		func() {
			defer func() { e.QExtAll, e.QExtTpl, e.DcRel, e.DcHints = sAll, sTpl, sRel, sHints }()
			recs, known = e.dcvRecords(schema, params, xsets, st)
		}()
		if known && len(flt) > 0 {
			recs, known = e.dcvFilterRecs(schema, flt, recs, params, st)
		}
		if !known {
			why = "записи наборов данных неизвестны"
		}
	}
	if why != "" {
		name := ""
		if schema != nil {
			name = schema.Name
		}
		e.SampleNotes = append(e.SampleNotes, "компоновка "+name+": "+why+" – результат неизвестен")
		e.DcUnknown = append(e.DcUnknown, [2]string{name, why})
		st.W(base.VtRows(tgt, st)).Partial = 1
		return tgt
	}
	e.dcvFill(tgt, cs, schema, recs, params, st)
	return tgt
}

// dcvExt – dc_ext: Отбор компоновки по полю расширения запроса набора {...} платформа кладёт в сам запрос – в параметры
// виртуальной таблицы или ГДЕ, на результат он не действует → (остальной отбор, {поле в нижнем регистре: (вид
// сравнения, значение)}) – только элементы верхнего уровня (И). У схемы, которую собрал код, – поля расширения,
// которые не поля набора и не вычисляемые; у схемы из макета (пример мастера) – все поля расширения.
func (e *Engine) dcvExt(schema *dcvSchema, flt []base.Tuple) ([]base.Tuple, *py.Dict[string, any]) {
	ext := py.NewDict[string, any]()
	if len(flt) == 0 || !(schema.Code || e.Track) {
		return flt, ext
	}
	decl := NewSet[string]()
	todo := append([]*dcs.DataSet{}, schema.Sets...)
	for len(todo) > 0 {
		ds := todo[len(todo)-1]
		todo = append(todo[:len(todo)-1], ds.Items...)
		if ds.Kind == "query" {
			for _, k := range dcs.ExtFields(ds.Query).Keys() {
				decl.Add(k)
			}
		}
	}
	code := schema.Code && schema.Base == nil
	rest := []base.Tuple{}
	for _, f := range flt {
		// точка в конце пути – само поле («Сценарий_ИД_.»: суффикс источника и пустой реквизит, dc_value)
		low := ""
		if f[0] == "cmp" {
			l := py.Lower(f[1].(string))
			low = strings.TrimRight(l, ".")
			if low == "" {
				low = l
			}
		}
		if low != "" && decl.Has(low) && (!code || !schema.Fields.Has(low) && !schema.Calc.Has(low)) {
			ext.Set(low, base.Tuple{f[2], f[3]})
		} else {
			rest = append(rest, f)
		}
	}
	return rest, ext
}

// dcvParams – dc_params: Значения параметров схемы при компоновке: из параметров данных настроек (используемых и
// «Всегда»), иначе – значение из схемы → {имя в нижнем регистре: значение}.
func (e *Engine) dcvParams(schema *dcvSchema, settings base.Value, st *base.State) *py.Dict[string, base.Value] {
	out := py.NewDict[string, base.Value]()
	for n, p := range schema.Params.All() {
		out.Set(n, e.dcvParamValue(p))
	}
	lst, ok := base.Prop(base.Prop(settings, "параметрыданных", nil, st), "элементы", nil, st).(*base.Coll)
	if !ok {
		return out
	}
	for _, x := range dcrElems(st.R(lst)) {
		xc, ok := x.(*base.Coll)
		if !ok {
			continue
		}
		n, ok := base.Prop(xc, "параметр", nil, st).(string)
		if !ok {
			continue
		}
		p, _ := schema.Params.Get(py.Lower(n))
		if base.Prop(xc, "использование", nil, st) == true || p != nil && p.Always {
			out.Set(py.Lower(n), base.Prop(xc, "значение", nil, st))
		}
	}
	return out
}

// dcvCopy – dict(params).
func dcvCopy(p *py.Dict[string, base.Value]) *py.Dict[string, base.Value] {
	if p == nil {
		return py.NewDict[string, base.Value]()
	}
	return p.Copy()
}

// dcvRecords – dc_records: Записи наборов данных схемы → [запись] | false. Рекурсивная связь набора с собой – иерархия:
// записи с параметром связи = начальное выражение, под каждой – записи с параметром = её выражение источника (глубина –
// DC_DEPTH). Связь разных наборов – левое соединение. Цепочки: от набора, который не приёмник, приёмники
// присоединяются по порядку, когда соединены все их источники. Наборы без связей между собой – их записи вместе.
func (e *Engine) dcvRecords(schema *dcvSchema, params *py.Dict[string, base.Value], ext base.Value,
	st *base.State) ([]*base.DcNode, bool) {
	rec := map[string]*dcs.Link{}
	var other []*dcs.Link
	for _, x := range schema.Links {
		if py.Lower(x.Src) == py.Lower(x.Dst) {
			rec[py.Lower(x.Dst)] = x
		} else if x.Src != "" && x.Dst != "" {
			other = append(other, x)
		}
	}
	sets := map[string]*dcs.DataSet{}
	for _, ds := range schema.Sets {
		sets[py.Lower(ds.Name)] = ds
	}
	incoming := py.NewDict[string, []*dcs.Link]()
	for _, x := range other {
		got, _ := incoming.Get(py.Lower(x.Dst))
		incoming.Set(py.Lower(x.Dst), append(got, x))
	}
	out := []*base.DcNode{}
	for _, ds := range schema.Sets {
		name := py.Lower(ds.Name)
		if incoming.Has(name) {
			continue // приёмник связи – записи в соединении с источниками
		}
		var got []*base.DcNode
		var ok bool
		if link := rec[name]; link != nil {
			var start base.Value
			if link.Start != "" {
				start = e.dcvEval(schema, link.Start, nil, params, st)
			}
			got, ok = e.dcvLevel(schema, ds, link, params, start, ext, st, 0)
		} else {
			got, ok = e.dcvSet(ds, params, ext, st)
		}
		done := NewSet(name)
		for ok {
			var ready []string
			for d, xs := range incoming.All() {
				if done.Has(d) {
					continue
				}
				for _, x := range xs {
					if done.Has(py.Lower(x.Src)) {
						ready = append(ready, d)
						break
					}
				}
			}
			if len(ready) == 0 {
				break
			}
			// сначала приёмник, все источники которого уже соединены
			var full []string
			for _, d := range ready {
				all := true
				xs, _ := incoming.Get(d)
				for _, x := range xs {
					if !(done.Has(py.Lower(x.Src)) || sets[py.Lower(x.Src)] == nil) {
						all = false
						break
					}
				}
				if all {
					full = append(full, d)
				}
			}
			d := ready[0]
			if len(full) > 0 {
				d = full[0]
			}
			if sets[d] == nil {
				return nil, false
			}
			var links []*dcs.Link
			xs, _ := incoming.Get(d)
			for _, x := range xs {
				if done.Has(py.Lower(x.Src)) {
					links = append(links, x)
				}
			}
			got, ok = e.dcvJoin(schema, got, sets[d], links, params, ext, st)
			done.Add(d)
		}
		if !ok {
			return nil, false
		}
		out = append(out, got...)
	}
	return out, true
}

// dcvJoin – dc_join: Левое соединение записей источника с записями набора ds по связям links (одной пары наборов): у
// записи приёмника выражения всех связей равны выражениям источника.
func (e *Engine) dcvJoin(schema *dcvSchema, recs []*base.DcNode, ds *dcs.DataSet, links []*dcs.Link,
	params *py.Dict[string, base.Value], ext base.Value, st *base.State) ([]*base.DcNode, bool) {
	out := []*base.DcNode{}
	for _, n := range recs {
		keys := make([]base.Value, len(links))
		for i, x := range links {
			keys[i] = e.dcvEval(schema, x.SrcExpr, n, params, st)
		}
		p2 := dcvCopy(params)
		for i, x := range links {
			if x.Param != "" {
				p2.Set(py.Lower(x.Param), keys[i])
			}
		}
		got, ok := e.dcvSet(ds, p2, ext, st)
		if !ok {
			return nil, false
		}
		var hits []*base.DcNode
		for _, d := range got {
			all := true
			for i, x := range links {
				if x.DstExpr != "" && e.Rt().Eq1C(e.dcvEval(schema, x.DstExpr, d, p2, st), keys[i]) == false {
					all = false
					break
				}
			}
			if all {
				hits = append(hits, d)
			}
		}
		for _, d := range hits {
			v := d.V.Copy()
			for k, x := range n.V.All() {
				if x != base.NULL {
					v.Set(k, x)
				}
			}
			out = append(out, &base.DcNode{V: v, C: py.NewDict[string, base.Value]()})
		}
		if len(hits) == 0 {
			out = append(out, n)
		}
	}
	return out, true
}

// dcvLevel – dc_level: Записи рекурсивной связи с параметром связи = parent и, под каждой, – подчинённые.
func (e *Engine) dcvLevel(schema *dcvSchema, ds *dcs.DataSet, link *dcs.Link, params *py.Dict[string, base.Value],
	parent, ext base.Value, st *base.State, depth int) ([]*base.DcNode, bool) {
	p2 := dcvCopy(params)
	p2.Set(py.Lower(link.Param), parent)
	got, ok := e.dcvSet(ds, p2, ext, st)
	if !ok || depth+1 >= base.DcDepth {
		return got, ok
	}
	for _, n := range got {
		key := e.dcvEval(schema, link.SrcExpr, n, params, st)
		if key == base.U || key == nil {
			continue
		}
		kids, ok := e.dcvLevel(schema, ds, link, params, key, ext, st, depth+1)
		if !ok {
			return nil, false
		}
		n.Kids = kids
	}
	return got, true
}

// dcvSet – dc_set: Записи набора данных схемы: запрос – примерные записи (q_run), объект – строки таблицы значений
// внешнего набора (ВнешниеНаборыДанных), объединение – записи его наборов → [запись] | false – неизвестны.
func (e *Engine) dcvSet(ds *dcs.DataSet, params *py.Dict[string, base.Value], ext base.Value,
	st *base.State) ([]*base.DcNode, bool) {
	switch ds.Kind {
	case "union":
		out := []*base.DcNode{}
		for _, sub := range ds.Items {
			got, ok := e.dcvSet(sub, params, ext, st)
			if !ok {
				return nil, false
			}
			out = append(out, got...)
		}
		return out, true
	case "object":
		var vt base.Value = base.U
		if _, ok := ext.(*base.Coll); ok {
			vt = e.Member(ext, py.Lower(ds.Object), ds.Object, st)
		}
		vc, ok := vt.(*base.Coll)
		if !ok || vc.Kind != "p:vt" {
			return nil, false
		}
		rows, unsure := e.Iterate(vc, st)
		if unsure {
			return nil, false
		}
		var names []base.Value
		for _, c := range dcrElems(st.R(dcvColl(base.Prop(vc, "колонки", base.U, st)))) {
			n := base.Prop(c, "имя", "", st)
			if !stmtTruthy(n) {
				n = ""
			}
			names = append(names, n)
		}
		out := []*base.DcNode{}
		for _, r := range rows {
			vals := py.NewDict[string, base.Value]()
			for _, n := range names {
				if stmtTruthy(n) {
					low := dcvLower(n)
					vals.Set(low, e.Member(r, low, n.(string), st))
				}
			}
			out = append(out, base.NewDcNode(ds.Fields, vals))
		}
		return out, true
	case "query":
	default:
		return nil, false
	}
	// отбор компоновки по полю расширения этого запроса {...} – в сам запрос (q_reg_rows); не применён – записи
	// неизвестны
	decl := py.NewDict[string, string]()
	if e.QExtAll.Len() > 0 || e.DcHints.Len() > 0 {
		decl = dcs.ExtFields(ds.Query)
	}
	mine := py.NewDict[string, any]()
	for a, x := range e.QExtAll.All() {
		if d, ok := decl.Get(a); ok {
			t := x.(base.Tuple)
			mine.Set(a, base.Tuple{d, t[0], t[1]})
		}
	}
	hint := py.NewDict[string, any]()
	for a, v := range e.DcHints.All() {
		if d, ok := decl.Get(a); ok {
			hint.Set(py.Lower(d), v)
		}
	}
	var res []base.Value
	var used *Set[string]
	func() {
		sExt, sUsed, sHint := e.QExt, e.QExtUsed, e.QExtHint
		e.QExt, e.QExtUsed, e.QExtHint = mine, NewSet[string](), hint
		defer func() { e.QExt, e.QExtUsed, e.QExtHint = sExt, sUsed, sHint }()
		res = e.QRun(ds.Query, params, st)
		used = e.QExtUsed
	}()
	rest := py.NewDict[string, any]()
	for a, x := range mine.All() {
		if !used.Has(a) {
			t := x.(base.Tuple)
			rest.Set(a, base.Tuple{t[1], t[2]})
		}
	}
	if len(res) > 0 && rest.Len() > 0 {
		// отбор, который не ушёл в примерные записи регистра (поле объявлено в блоке {ГДЕ ...} запроса по временной
		// таблице, справочнику), платформа кладёт в условие той части, где оно объявлено, – и у схемы из кода, как у
		// схемы из макета (q_ext_where); запрос – заново с ним
		func() {
			sExt, sUsed, sHint, sTpl := e.QExt, e.QExtUsed, e.QExtHint, e.QExtTpl
			tpl := py.NewDict[string, any]()
			for k, x := range e.QExtTpl.All() {
				tpl.Set(k, x)
			}
			for k, x := range rest.All() {
				tpl.Set(k, x)
			}
			e.QExt, e.QExtUsed, e.QExtHint, e.QExtTpl = mine, used.Copy(), hint, tpl
			defer func() { e.QExt, e.QExtUsed, e.QExtHint, e.QExtTpl = sExt, sUsed, sHint, sTpl }()
			res = e.QRun(ds.Query, params, st)
			used = e.QExtUsed
		}()
	}
	if len(res) == 0 {
		return nil, false
	}
	for _, a := range mine.Keys() {
		if !used.Has(a) {
			return nil, false
		}
	}
	b := dcrProps(dcvColl(res[len(res)-1]), st)
	cols, recs := dcvSeq(dcvEntry(b, "\x00cols").V), dcvSeq(dcvEntry(b, "\x00recs").V)
	out := []*base.DcNode{}
	for _, r := range recs {
		vals := dcvSeq(dcvSeq(r)[0])
		row := py.NewDict[string, base.Value]()
		for i := 0; i < len(cols) && i < len(vals); i++ {
			row.Set(dcvSeq(cols[i])[0].(string), vals[i])
		}
		out = append(out, base.NewDcNode(ds.Fields, row))
	}
	return out, true
}

// dcvValue – dc_value: Значение поля записи: поле набора, вычисляемое поле (один раз на запись), путь через точку –
// реквизит; поля нет в записи – NULL. Точка в конце пути – само поле («Сценарий_ИД_.»).
func (e *Engine) dcvValue(schema *dcvSchema, node *base.DcNode, path string, params *py.Dict[string, base.Value],
	st *base.State) base.Value {
	l := py.Lower(path)
	low := strings.TrimRight(l, ".")
	if low == "" {
		low = l
	}
	if x, ok := node.V.Get(low); ok {
		return x
	}
	if x, ok := node.C.Get(low); ok {
		return x
	}
	if calc, _ := schema.Calc.Get(low); calc != nil {
		node.C.Set(low, base.U) // поле, которое ссылается на себя, – неизвестно
		node.C.Set(low, e.dcvEval(schema, calc.Expr, node, params, st))
		x, _ := node.C.Get(low)
		return x
	}
	head, rest, _ := strings.Cut(low, ".")
	if rest != "" && (node.V.Has(head) || schema.Calc.Has(head)) {
		x := e.dcvValue(schema, node, head, params, st)
		for _, part := range strings.Split(rest, ".") {
			e.dcvRecSet(x)
			x = e.Member(x, part, part, st)
		}
		return x
	}
	return base.NULL
}

// dcvRecSet – dc_rec_set: ссылка на запись набора примера, набор которого ещё не собран (её прочитал запрос, а
// реквизит – компоновка: «Продукция.Артикул» – путь поля схемы), – собрать набор: реквизит – заданный в записи, а не
// пример.
func (e *Engine) dcvRecSet(x base.Value) {
	r, ok := x.(*base.Ref)
	if !ok || r.Kind != "sample" || e.RecInfo.Has(Key2{r.Type, r.Name}) {
		return
	}
	pref, nm, _ := strings.Cut(r.Type, ".")
	kind := base.Get(base.RefKind, pref, "")
	if !base.KindRef.Has(kind) {
		return
	}
	proper := e.MetaProper(kind, nm, nm)
	if proper != "" && e.RecData.Has(py.Lower(base.Get(base.RuKinds, kind, kind)+"."+proper)) {
		e.RecSet(kind, proper, nil)
	}
}

// dcvEval – dc_eval: Выражение компоновки над записью (вычисляемое поле, выражение связи): перевод в выражение
// встроенного языка (dcs.bsl_expr), поля записи и параметры схемы – переменные; не переводится, ошибка – неизвестно.
// node nil – None.
func (e *Engine) dcvEval(schema *dcvSchema, text string, node *base.DcNode, params *py.Dict[string, base.Value],
	st *base.State) (res base.Value) {
	code, ok := dcs.BslExpr(text)
	if !ok {
		return base.U
	}
	x, err := bsl.Expression(code)
	if err != nil {
		var pe *bsl.PyError
		if errors.As(err, &pe) {
			py.Throw(pe.Type, pe.Msg)
		}
		return base.U
	}
	pre := py.Lower(dcs.ParamPrefix)
	frame := e.Rt().NewVars(nil)
	for n, v := range params.All() {
		frame.Set(pre+n, v)
	}
	if node != nil {
		for k, v := range node.V.All() {
			frame.Set(k, v)
		}
		// set Python: порядок обхода – хеши строк; здесь – порядок появления (PYBUGS: dc_eval)
		seen := map[string]bool{}
		for _, w := range dcvWordRe.FindAll(py.Lower(code)) {
			if seen[w] {
				continue
			}
			seen[w] = true
			if schema.Calc.Has(w) && !frame.Has(w) {
				frame.Set(w, e.dcvValue(schema, node, w, params, st))
			}
		}
	}
	st.Push(frame)
	e.DcCalls++
	defer func() {
		e.DcCalls--
		st.Pop()
	}()
	if r := stmtTry(func() { res = e.Eval(x, st) }); r != nil {
		return base.U
	}
	return res
}

// dcvFill – dc_fill: Результат компоновки в таблицу или дерево значений: колонки – поля группировок и выбранные поля
// (путь без точек, тип – поля схемы и Null, заголовок – из схемы); группировка с полями – строка на значение полей (в
// дереве её записи – подчинённые строки), детальные записи – строка на запись, в дереве – с подчинёнными записями
// иерархии. В таблице значений у строк вложенной группировки и детальных записей – ещё значения полей группировок
// выше. Поля, которого нет в записи группировки (поле группировки ниже), у строки нет – Неопределено, как у
// платформы.
func (e *Engine) dcvFill(target *base.Coll, cs *dcvCS, schema *dcvSchema, recs []*base.DcNode,
	params *py.Dict[string, base.Value], st *base.State) {
	rt := e.Rt()
	tree := base.InTree(target, st) != nil
	cols := []string{}
	add := func(p string) {
		for _, c := range cols {
			if py.Lower(c) == py.Lower(p) {
				return
			}
		}
		cols = append(cols, p)
	}
	selOf := func(g *dcvCS, parent []string) []string {
		out := []string{}
		sel := g.Selection
		if len(sel) == 0 {
			sel = []string{"auto"}
		}
		for _, x := range sel {
			if x == "auto" {
				out = append(out, parent...)
			} else {
				out = append(out, x)
			}
		}
		return out
	}
	var walk func(g *dcvCS, parent []string)
	walk = func(g *dcvCS, parent []string) {
		sel := selOf(g, parent)
		for _, f := range append(append([]string{}, g.Fields...), sel...) {
			add(f)
		}
		for _, k := range g.Items {
			walk(k, sel)
		}
	}
	top := []string{}
	for _, x := range cs.Selection {
		if x != "auto" {
			top = append(top, x)
		}
	}
	groups := cs.Items
	if len(groups) == 0 {
		groups = []*dcvCS{{Selection: []string{"auto"}, Fields: []string{}, Items: []*dcvCS{}}}
	}
	for _, g := range groups {
		walk(g, top)
	}
	cb := st.W(dcvColl(base.Prop(target, "колонки", base.U, st)))
	have := NewSet[string]()
	for _, c := range dcrElems(cb) {
		n := base.Prop(c, "имя", "", st)
		if !stmtTruthy(n) {
			n = ""
		}
		have.Add(dcvLower(n))
	}
	for _, p := range cols {
		name := strings.ReplaceAll(p, ".", "")
		if have.Has(py.Lower(name)) {
			continue
		}
		f, _ := schema.Fields.Get(py.Lower(p))
		if f == nil {
			f, _ = schema.Calc.Get(py.Lower(p))
		}
		var td base.Value
		if f != nil && f.TD != nil {
			td = f.TD
		} else if f != nil && len(f.Types) > 0 {
			td = base.Td(f.Types)
		}
		t, isTD := td.(*base.TypeDesc)
		if isTD && len(t.Names) > 0 && !slices.Contains(t.Names, "null") {
			// составной тип: пустое значение – Неопределено
			t = &base.TypeDesc{Names: append(slices.Clone(t.Names), "null"), Quals: t.Quals}
		}
		if !isTD {
			t = nil
		}
		l := cb.L()
		l.V = append(l.V, rt.VtCol(name, t, schema.title(p)))
	}
	totals := schema.Totals
	order := cs.Order
	put := func(cont *base.Coll, nodes []*base.DcNode, fields []string, group bool, inh *py.Dict[string, base.Value]) *base.Coll {
		// у группировки ресурс (поле итога схемы) – итог по её записям, остальное – из первой записи; inh – значения
		// полей группировок выше (таблица значений)
		r := rt.VtRow(cont, st)
		for name, x := range inh.All() {
			r.B.P().Set(py.Lower(name), base.E(name, x))
		}
		for _, p := range fields {
			name := strings.ReplaceAll(p, ".", "")
			agg := ""
			if group {
				agg, _ = totals.Get(py.Lower(p))
			}
			var x base.Value
			if agg != "" {
				x = e.dcvTotal(schema, agg, nodes, params, st)
			} else {
				x = e.dcvValue(schema, nodes[0], p, params, st)
			}
			r.B.P().Set(py.Lower(name), base.E(name, x))
		}
		rl := st.W(base.VtRows(cont, st)).L()
		rl.V = append(rl.V, r)
		return r
	}
	type group struct {
		key   []base.Value
		nodes []*base.DcNode
	}
	sortGroups := func(gs []*group, fields []string) []*group {
		// группы по порядку настроек (поля порядка среди полей группировки); без порядка – как пришли
		var keys []dcvOrd
		for _, o := range order {
			for _, x := range fields {
				if py.Lower(x) == py.Lower(o.Field) {
					keys = append(keys, o)
					break
				}
			}
		}
		for ki := len(keys) - 1; ki >= 0; ki-- {
			j := 0
			for i, x := range fields {
				if py.Lower(x) == py.Lower(keys[ki].Field) {
					j = i
					break
				}
			}
			sk := make([]base.QSortKey, len(gs))
			for i, g := range gs {
				sk[i] = base.DcSortKey(g.key[j])
			}
			idx := make([]int, len(gs))
			for i := range idx {
				idx[i] = i
			}
			desc := keys[ki].Desc
			sort.SliceStable(idx, func(a, b int) bool {
				if desc {
					return sk[idx[b]].Less(sk[idx[a]])
				}
				return sk[idx[a]].Less(sk[idx[b]])
			})
			next := make([]*group, len(gs))
			for i, k := range idx {
				next[i] = gs[k]
			}
			gs = next
		}
		return gs
	}
	var emit func(cont *base.Coll, g *dcvCS, parent []string, nodes []*base.DcNode, inh *py.Dict[string, base.Value])
	emit = func(cont *base.Coll, g *dcvCS, parent []string, nodes []*base.DcNode, inh *py.Dict[string, base.Value]) {
		sel := selOf(g, parent)
		if len(g.Fields) > 0 {
			var order []*group
			for _, n := range nodes {
				key := make([]base.Value, len(g.Fields))
				for i, f := range g.Fields {
					key[i] = e.dcvValue(schema, n, f, params, st)
				}
				var hit *group
				for _, o := range order {
					same := true
					for i := 0; i < len(o.key) && i < len(key); i++ {
						if rt.Eq1C(o.key[i], key[i]) != true {
							same = false
							break
						}
					}
					if same {
						hit = o
						break
					}
				}
				if hit == nil {
					order = append(order, &group{key, []*base.DcNode{n}})
				} else {
					hit.nodes = append(hit.nodes, n)
				}
			}
			res := []string{}
			for _, p := range sel {
				if !totals.Has(py.Lower(p)) {
					continue
				}
				inFields := false
				for _, f := range g.Fields {
					if py.Lower(f) == py.Lower(p) {
						inFields = true
						break
					}
				}
				if !inFields {
					res = append(res, p)
				}
			}
			for _, o := range sortGroups(order, g.Fields) {
				r := put(cont, o.nodes, append(append([]string{}, g.Fields...), res...), true, inh)
				var down *py.Dict[string, base.Value]
				if !tree {
					down = dcvCopy(inh)
					for i, f := range g.Fields {
						if i < len(o.key) {
							down.Set(strings.ReplaceAll(f, ".", ""), o.key[i])
						}
					}
				}
				for _, k := range g.Items {
					c := cont
					if tree {
						c = e.TreeKids(r, st)
					}
					emit(c, k, sel, o.nodes, down)
				}
			}
			return
		}
		for _, n := range nodes {
			r := put(cont, []*base.DcNode{n}, sel, false, inh)
			if len(n.Kids) > 0 {
				c := cont
				if tree {
					c = e.TreeKids(r, st)
				}
				emit(c, g, parent, n.Kids, inh)
			}
		}
	}
	for _, g := range groups {
		emit(target, g, top, recs, nil)
	}
}

// dcvNumLike – isinstance(x, (int, float)) (и Булево).
func dcvNumLike(v base.Value) bool {
	if _, ok := v.(bool); ok {
		return true
	}
	return base.Num(v)
}

// SampleNew – sample_new: Новые объекты режима примерных данных: ТабличныйДокумент, Линия, Цвет(R, G, B), Шрифт;
// _MISSING – как без режима.
func (e *Engine) SampleNew(name string, vals []base.Value, st *base.State) base.Value {
	rt := e.Rt()
	if name == "табличныйдокумент" || name == "spreadsheetdocument" {
		return rt.MxlDoc(nil, nil)
	}
	at := func(i int) base.Value {
		if i < len(vals) {
			return vals[i]
		}
		return nil
	}
	if e.Track {
		if got := e.dcvNew(name, vals); got != base.Missing {
			return got
		}
		if name == "хранилищезначения" || name == "valuestorage" {
			vs := rt.Empty("p:vstore")
			var x base.Value
			if len(vals) > 0 {
				x = e.Deep(vals[0], st, nil)
			}
			vs.B.P().Set("\x00value", base.H(x))
			return vs
		}
		if name == "описаниеоповещения" || name == "notifydescription" {
			return rt.Pobj("notify", []base.NV{{N: "ИмяПроцедуры", V: at(0)}, {N: "Модуль", V: at(1)},
				{N: "ДополнительныеПараметры", V: at(2)}}, false)
		}
	}
	if name == "линия" || name == "line" {
		t := at(0)
		var w base.Value = int64(1)
		if len(vals) > 1 && base.Num(vals[1]) {
			w = vals[1]
		}
		style := "Solid"
		if sv, ok := t.(*base.SysVal); ok {
			style = base.Get(base.LineTypes, sv.Name, "Solid")
		}
		return &base.Line{Width: base.IntOf(w), Style: style}
	}
	if (name == "цвет" || name == "color") && len(vals) >= 3 && base.Num(vals[0]) && base.Num(vals[1]) &&
		base.Num(vals[2]) {
		var rgb [3]int64
		for i := range 3 {
			n := base.IntOf(vals[i])
			switch {
			case py.Lt(n, int64(0)):
				rgb[i] = 0
			case py.Gt(n, int64(255)):
				rgb[i] = 255
			default:
				rgb[i] = n.(int64)
			}
		}
		return &base.Opaque{Kind: "цвет", Text: fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])}
	}
	if name == "шрифт" || name == "font" {
		var face, pt, bold, italic, under base.Value
		v0 := at(0)
		if _, isStr := v0.(string); isStr || v0 == nil && dcvNumLike(at(1)) {
			face, pt, bold, italic, under = v0, at(1), at(2), at(3), at(4)
		} else {
			fb, _ := v0.(*base.FontV)
			if fb == nil {
				fb = &base.FontV{}
			}
			face, pt, bold, italic, under = fb.Face, fb.Pt, fb.Bold, fb.Italic, fb.Underline
			if _, ok := at(1).(string); ok {
				face = at(1)
			}
			if base.Num(at(2)) {
				pt = at(2)
			}
			if _, ok := at(3).(bool); ok {
				bold = at(3)
			}
			if _, ok := at(4).(bool); ok {
				italic = at(4)
			}
			if _, ok := at(5).(bool); ok {
				under = at(5)
			}
		}
		f := &base.FontV{}
		if s, ok := face.(string); ok && s != "" {
			f.Face = s
		}
		if base.Num(pt) {
			f.Pt = pt
		}
		if _, ok := bold.(bool); ok {
			f.Bold = bold
		}
		if _, ok := italic.(bool); ok {
			f.Italic = italic
		}
		if _, ok := under.(bool); ok {
			f.Underline = under
		}
		return f
	}
	return base.Missing
}

// dcTplSet – набор данных макета и текст его запроса (U – неизвестен).
type dcTplSet struct {
	ds   *dcs.DataSet
	text base.Value
}

// dcTplSets – dc_tpl_sets: Наборы данных макета (Выполнить) → [(набор схемы, текст запроса)]: у набора-запроса – его
// текст без блоков {...} (dcs.ComposedText), если в настройках нет отбора; отбор есть или неизвестен (компоновщик
// кладёт его в текст), у объединения и объекта – текст неизвестен. (У Python отбор схемы из макета – из
// comp_settings(xml)["filter"], которого comp_settings не возвращает: всегда пустой, как и здесь.)
func (e *Engine) dcTplSets(schema *dcvSchema, settings base.Value, st *base.State) []dcTplSet {
	if schema == nil {
		return nil
	}
	empty := false // flt == []
	if sc, ok := settings.(*base.Coll); ok && sc.Kind == "p:dcsettings" {
		code, ok := e.dcvFilter(base.Prop(sc, "отбор", nil, st), st)
		empty = ok && len(code) == 0
	}
	var out []dcTplSet
	for _, ds := range schema.Sets {
		var text base.Value = base.U
		if ds.Kind == "query" && empty {
			text = dcs.ComposedText(ds.Query)
		}
		out = append(out, dcTplSet{ds, text})
	}
	return out
}

// Press – press: Нажатие кнопки команды после открытия (формирование отчёта): пустые обязательные реквизиты объекта –
// пример №1 (как будто их заполнил пользователь, – в заметку), затем действие команды.
func (e *Engine) Press(st *base.State, command string) *base.State {
	cmd := ""
	if e.Form.Commands.Has(py.Lower(command)) {
		cmd = py.Lower(command)
	} else {
		for n, a := range e.Form.Commands.All() { // или по действию
			if py.Lower(a) == py.Lower(command) {
				cmd = n
				break
			}
		}
	}
	var actions []string
	if cmd != "" {
		actions = e.CommandHandlers(cmd)
	}
	if len(actions) == 0 {
		e.SampleNotes = append(e.SampleNotes, "команда "+command+" не найдена или без действия – не нажата")
		return st
	}
	done := []string{}
	mark := func(x base.Value) {
		if r, ok := x.(*base.Ref); ok && r.Kind == "sample" {
			if e.Scenario == nil {
				e.Scenario = NewSet[Key2]()
			}
			e.Scenario.Add(Key2{r.Type, r.Name})
		}
	}
	if e.Form.MainKind == "object" {
		for n, a := range e.Meta.Attrs.All() {
			v, _ := st.Obj.Get(py.Lower(n))
			if a.Required && e.Rt().Filled(v, st) != true {
				title := a.Synonym
				if title == "" {
					title = n
				}
				x := e.SampleValue(a.Types, 1, n, title)
				if x != base.U {
					st.Put(st.Obj, py.Lower(n), x)
					done = append(done, title+" = "+e.ValueText(x, nil))
					mark(x)
				}
			}
		}
	}
	for k, a := range e.Form.Attrs.All() {
		// реквизит формы с проверкой заполнения (FillCheck = ShowError)
		v, _ := st.Mod.Get(k)
		if a.Required && !a.Main && e.Rt().Filled(v, st) != true {
			x := e.SampleValue(a.Types, 1, a.Name, a.Name)
			if x != base.U {
				st.Put(st.Mod, k, x)
				done = append(done, a.Name+" = "+e.ValueText(x, nil))
				mark(x)
			}
		}
	}
	if len(done) > 0 {
		e.SampleNotes = append(e.SampleNotes, "перед формированием заполнены обязательные (пример): "+
			strings.Join(done, ", "))
	}
	e.HasCancel = false
	e.Pressing = true // формирование: запросы к регистрам накопления – данные отчёта (q_run)
	defer func() { e.Pressing = false }()
	for _, action := range actions { // «перед» расширений, действие команды, «после»
		_, st, _ = e.RunChain(e.FormCtx, action, []base.Value{base.U}, st, false)
	}
	return st
}

// dcvItemProps – st.items.get(key): свойства элемента в пути (nil – нет).
func dcvItemProps(st *base.State, key string) *Dict {
	v, _ := st.Items.Get(key)
	d, _ := v.(*Dict)
	return d
}

// VisitPages – visit_pages: Пример мастера: каждая вкладка на холсте – такой, какой её видит пользователь, открыв её.
// У группы страниц с обработчиком смены страницы (ПриСменеСтраницы) аналитик по очереди открывает видимые страницы,
// кроме текущей, – платформа вызывает обработчик с этой страницей (так строится отложенное: контактная информация,
// свойства), – и возвращается на текущую.
func (e *Engine) VisitPages(st *base.State) *base.State {
	keys, items := e.Form.Items.Keys(), e.Form.Items.Values() // list(self.form.items.items())
	for i, key := range keys {
		it := items[i]
		var hs []string
		unk := false
		if it.Tag == "Pages" {
			hs, unk = e.ItemHandlers(key, "OnCurrentPageChange", st)
		}
		if len(hs) == 0 || unk {
			continue
		}
		before := dcvItemProps(st, key)
		cur := e.InitialProp(key, "текущаястраница", false)
		if v, ok := before.Get("текущаястраница"); ok {
			cur = v
		}
		for _, page := range append([]string{}, it.Kids...) {
			pit, _ := e.Form.Items.Get(page)
			var shown any
			if pit != nil {
				shown = pit.Visible
			}
			if v, ok := dcvItemProps(st, page).Get("видимость"); ok {
				shown = v
			}
			ci, isItem := cur.(*base.Item)
			if pit == nil || pit.Tag != "Page" || shown == false || isItem && ci.Key == page {
				continue
			}
			st.Put(st.Items, key, startWith(dcvItemProps(st, key), "текущаястраница", &base.Item{Key: page}))
			e.HasCancel = false
			st, _ = e.RunItemEvent(key, "OnCurrentPageChange", []base.Value{&base.Item{Key: key}, &base.Item{Key: page}}, st)
		}
		props := NewDict()
		for p, x := range dcvItemProps(st, key).All() {
			if p != "текущаястраница" {
				props.Set(p, x)
			}
		}
		if v, ok := before.Get("текущаястраница"); before != nil && ok {
			props.Set("текущаястраница", v)
		}
		if props.Len() > 0 {
			st.Put(st.Items, key, props)
		} else if st.Items.Has(key) {
			st.Drop(st.Items, key)
		}
	}
	return st
}

// Idle – idle: Однократные обработчики ожидания, которые подключил код открытия (ПодключитьОбработчикОжидания(...,
// Истина)): платформа зовёт их сразу после открытия – до того, как пользователь что-то нажмёт.
func (e *Engine) Idle(st *base.State) *base.State {
	for _, name := range append([]string{}, e.IdleProcs...) {
		if e.Procs.Has(name) {
			e.HasCancel = false
			_, st, _ = e.RunChain(e.FormCtx, name, []base.Value{}, st, false)
		}
	}
	return st
}

// CurrentData – current_data: ТекущиеДанные таблицы формы сразу после открытия: первая строка реквизита-таблицы
// значений, пустая таблица – Неопределено; иначе неизвестно. У дерева данных формы с текущей строкой (пример мастера:
// строку выделил аналитик, ТекущаяСтрока) – строка с этим идентификатором.
func (e *Engine) CurrentData(key string, st *base.State) base.Value {
	path := ""
	if it, _ := e.Form.Items.Get(key); it != nil {
		path, _ = it.XML.Get("DataPath")
	}
	path = py.Lower(path)
	var vt base.Value
	if path != "" && !strings.Contains(path, ".") {
		vt, _ = st.Mod.Get(path)
	}
	var cur base.Value = base.Missing
	if v, ok := dcvItemProps(st, key).Get("p:текущаястрока"); ok {
		cur = v
	}
	vc, ok := vt.(*base.Coll)
	if ok && vc.Kind == "p:vt" && base.FormTree(vc, st) && cur != base.Missing {
		if cur == nil {
			return nil
		}
		return e.TreeFindId(base.InTree(vc, st), cur, st)
	}
	if ok && vc.Kind == "p:vt" {
		rows := st.R(base.VtRows(vc, st))
		d := dcrElems(rows)
		if rows.Partial == 0 {
			maybe := false
			for _, r := range d {
				if base.VtMaybe(r, st) {
					maybe = true
					break
				}
			}
			if !maybe {
				if len(d) > 0 {
					return d[0]
				}
				return nil
			}
		}
	}
	return base.U
}

// --- табличная часть объекта с известными строками (таблица значений с отметкой «\x00ts») ---

// TsCurrent – ts_current: ТекущиеДанные таблицы формы, связанной с табличной частью объекта («Объект.Имя»), строки
// которой известны (строку ввёл сценарий – change_row), когда текущую строку поставили (ТекущаяСтрока): строка с этим
// идентификатором (нет – Неопределено); иначе _MISSING – как без табличной части.
func (e *Engine) TsCurrent(key string, st *base.State) base.Value {
	path := ""
	if it, _ := e.Form.Items.Get(key); it != nil {
		path, _ = it.XML.Get("DataPath")
	}
	head, ts, _ := strings.Cut(py.Lower(path), ".")
	if head != "объект" && head != "object" || ts == "" || strings.Contains(ts, ".") {
		return base.Missing
	}
	var cur base.Value = base.Missing
	if v, ok := dcvItemProps(st, key).Get("p:текущаястрока"); ok {
		cur = v
	}
	v, _ := st.Obj.Get(ts)
	vt, ok := v.(*base.Coll)
	if cur == base.Missing || !(ok && vt.Kind == "p:vt" && dcrHas(st.R(vt), "\x00ts")) {
		return base.Missing
	}
	if cur == nil {
		return nil
	}
	return e.TsFindId(vt, cur, st)
}

// dcvTsIds – ts_ids: Идентификаторы строк табличной части в данных формы – как у платформы: номера по порядку появления
// строк, постоянные для строки (удалённая строка свой номер не отдаёт).
func (e *Engine) dcvTsIds(vt *base.Coll, st *base.State) {
	var seq base.Value = int64(0)
	if en, ok := dcrProps(vt, st).Get("\x00seq"); ok {
		seq = en.V
	}
	for _, r := range dcrElems(st.R(base.VtRows(vt, st))) {
		if rc, ok := r.(*base.Coll); ok && !dcrProps(rc, st).Has("\x00id") {
			st.W(rc).P().Set("\x00id", base.H(seq))
			seq = base.Add(seq, int64(1))
		}
	}
	st.W(vt).P().Set("\x00seq", base.H(seq))
}

// TsRowId – ts_row_id: ПолучитьИдентификатор() строки табличной части с известными строками.
func (e *Engine) TsRowId(row *base.Coll, st *base.State) base.Value {
	if !dcrProps(row, st).Has("\x00id") {
		e.dcvTsIds(dcvColl(dcvVt(row, st)), st)
	}
	if en, ok := dcrProps(row, st).Get("\x00id"); ok {
		return en.V
	}
	return base.U
}

// TsFindId – ts_find_id: НайтиПоИдентификатору табличной части с известными строками: строка с этим идентификатором;
// нет – Неопределено (строки неизвестны – неизвестно).
func (e *Engine) TsFindId(vt *base.Coll, idx base.Value, st *base.State) base.Value {
	n, none, ok := dcvIdx(idx)
	if none {
		return nil
	}
	if !ok {
		return base.U
	}
	e.dcvTsIds(vt, st)
	rows := st.R(base.VtRows(vt, st))
	d := dcrElems(rows)
	for _, r := range d {
		if rc, ok := r.(*base.Coll); ok {
			var id base.Value
			if en, has := dcrProps(rc, st).Get("\x00id"); has {
				id = en.V
			}
			if base.Eq(id, n) {
				return r
			}
		}
	}
	unsure := rows.Partial != 0
	for _, r := range d {
		if unsure {
			break
		}
		unsure = base.VtMaybe(r, st)
	}
	if !unsure {
		return nil
	}
	return base.U
}

// TsRenumber – ts_renumber: НомерСтроки строк табличной части – по порядку, как у платформы после добавления, вставки
// и удаления (строки неизвестны – номера неизвестны).
func (e *Engine) TsRenumber(vt *base.Coll, st *base.State) {
	rows := st.R(base.VtRows(vt, st))
	d := dcrElems(rows)
	unsure := rows.Partial != 0
	for _, r := range d {
		if unsure {
			break
		}
		unsure = base.VtMaybe(r, st)
	}
	for i, r := range d {
		if rc, ok := r.(*base.Coll); ok && dcrProps(rc, st).Has("номерстроки") {
			var n base.Value = int64(i + 1)
			if unsure {
				n = base.U
			}
			st.W(rc).P().Set("номерстроки", base.E("НомерСтроки", n))
		}
	}
}
