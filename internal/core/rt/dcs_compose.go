// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/dcs_compose.py
package rt

// «Сформировать» отчёта на СКД по базе примера. Как у платформы, когда пользователь нажимает «Сформировать» в форме
// отчёта (ОтчетОбъект.СкомпоноватьРезультат(ДокументРезультат, ДанныеРасшифровки)): модуль отчёта получает
// ПриКомпоновкеРезультата(ДокументРезультат, ДанныеРасшифровки, СтандартнаяОбработка) – меняет настройки компоновщика
// (Использование элементов выбора и полей группировки: элементы варианта – объектами с местом "\x00at") и схему (текст
// запроса набора); стандартная обработка не снята – компоновка: схема с правками кода, настройки компоновщика с
// пользовательскими, параметры с выражением – по нему, записи наборов – запросом по строкам базы примера (как у истории
// базы: примерных записей нет, HistoryRun), отбор настроек – по записям, макет и вывод – лист dcsresult с настоящими
// значениями. Код снял стандартную обработку и вывел результат сам (КомпоновщикМакета.Выполнить → ПроцессорКомпоновки →
// ПроцессорВывода...Вывести) – та же компоновка по схеме и снимку настроек его макета (by_code). Запрос набора ведёт
// воронку (qFunnel) и строки источников каждой записи – ими объясняется ячейка. Итог – Result()["compose"].

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// composeRecs – COMPOSE_RECS: записей набора и строк источников в итоге – не больше (для страницы).
const composeRecs = 200

// dcsComposeState – поля раздела dcs_compose: встроена в Engine.
type dcsComposeState struct {
	composeOut  *Dict                    // compose_out: итог «Сформировать»; nil – не формировали
	composeCode *composeCode             // compose_code: макет, который вывел код; nil – None
	composeFmt  *py.Dict[string, string] // compose_fmt: формат полей из условного оформления; nil – None
	// extCode – сверх оракула (ext_compose.go): таблицы фактов, которые читают запросы «Сформировать», → цепочки слов
	extCode *py.Dict[string, map[string]bool]
	// extLinks – сверх оракула (ext_compose.go): запросы «Сформировать» по таблицам фактов – как код связывает записи
	extLinks []string
	// extMods – сверх оракула (ext_compose.go): модули (вид, тип, имя), код которых читает таблицы фактов
	extMods [][3]string
	// extRaw – сверх оракула (ext_compose.go): тексты запросов «Сформировать» по таблицам фактов (имя набора схемы, текст)
	extRaw [][2]string
	// extTemps – сверх оракула (ext_query.go): временная таблица в нижнем регистре → имя, как в ПОМЕСТИТЬ
	extTemps map[string]string
}

// composeCode – compose_code: (макет, расшифровка), которые код передал ПроцессорВывода...Вывести.
type composeCode struct {
	tpl *base.Coll
	ext base.Value
}

func composeNote(out *Dict, notes ...string) {
	got, _ := out.Get("notes")
	lst, _ := got.([]any)
	for _, n := range notes {
		lst = append(lst, n)
	}
	out.Set("notes", lst)
}

// ComposeReport – compose_report: «Сформировать»: ПриКомпоновкеРезультата модуля отчёта, затем стандартная компоновка
// (composeStandard), если код её не снял. → путь после формирования.
func (e *Engine) ComposeReport(st *base.State) *base.State {
	out := NewDict("std", nil, "notes", []any{})
	e.composeOut = out
	e.composeCode = nil
	if base.Ext {
		e.extCode, e.extLinks, e.extMods, e.extRaw = nil, nil, nil, nil
		defer e.extCodeOut(out)
	}
	ctx := e.Module("object", "Report", e.Meta.Name)
	key := ""
	for _, k := range []string{"прикомпоновкерезультата", "oncomposeresult"} {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	var std base.Value = true
	if key != "" {
		fr := e.Rt().NewVars(nil)
		fr.Set("\x00std", true)
		st.Push(fr)
		func() {
			_, end := e.Stage("ПриКомпоновкеРезультата", "объект")
			defer end()
			if base.Ext {
				// сверх оракула (ext_compose.go): запросы кода – по строкам базы примера, как запрос набора
				// (composeStandard), а не примерными записями – иначе строки отчёта, которые собирает код, неизвестны
				defer e.extComposeRun()()
			}
			e.Foreign(ctx, key, []bsl.Expr{nil, nil, &bsl.N{Key: "\x00std", Name: "\x00std"}}, st,
				[]base.Value{e.Rt().MxlDoc(nil, nil), e.Rt().Empty("?"), true}, 0)
		}()
		std = base.U
		if x, ok := st.FrameAt(st.NFrames() - 1).Get("\x00std"); ok {
			std = x
		}
		st.Pop()
	}
	if b, ok := std.(bool); ok {
		out.Set("std", b)
	} else {
		out.Set("std", nil)
	}
	out.Set("handler", key != "")
	code := e.composeCode
	if std == false && code != nil {
		// код снял стандартную обработку и вывел результат сам – как в ERP: КомпоновщикМакета.Выполнить(Схема,
		// Настройки) → ПроцессорКомпоновки.Инициализировать(Макет) → ПроцессорВывода...ВТабличныйДокумент.Вывести;
		// результат – та же компоновка по схеме и настройкам макета
		out.Set("by_code", true)
		composeNote(out, "стандартная обработка снята кодом отчёта – результат вывел код: компоновка по его схеме и "+
			"настройкам")
		func() {
			_, end := e.Stage("Компоновка", "платформа")
			defer end()
			e.composeStandard(st, out, code.tpl)
		}()
		return st
	}
	if std != true {
		if std == false {
			composeNote(out, "стандартная обработка снята кодом отчёта – результат выводит код")
		} else {
			composeNote(out, "стандартная обработка не вычислена – результат неизвестен")
		}
		return st
	}
	func() {
		_, end := e.Stage("Компоновка", "платформа")
		defer end()
		e.composeStandard(st, out, nil)
	}()
	return st
}

// composeSheetSchema – схема для листа и текстов ячеек (dcsresult): из макета – она сама; собранная кодом – её части
// (поля, параметры, ресурсы), варианты и оформление макета, заголовки, типы и поиск полей – как у _CodeSchema.
func composeSheetSchema(v *dcvSchema) *dcs.Schema {
	if !v.Code {
		return v.src
	}
	s := &dcs.Schema{Name: v.Name, Variants: []*base.DcVariant{}, Params: py.NewDict[string, *dcs.Param](),
		Fields: py.NewDict[string, *dcs.Field](), Totals: v.Totals,
		Appearance: py.NewDict[string, *py.Dict[string, string]](), Sets: v.Sets, Links: v.Links,
		Calc: py.NewDict[string, *dcs.Calc](), Code: v.cs}
	if v.Base != nil {
		s.Variants, s.Appearance = v.Base.Variants, v.Base.Appearance
		s.TotalGroups = v.Base.TotalGroups
	}
	for k, p := range v.Params.All() {
		s.Params.Set(k, &dcs.Param{Name: p.Name, Title: p.Title, Types: []string{}, List: p.List,
			Restricted: p.Restricted, Always: p.Always})
	}
	for k, f := range v.Fields.All() {
		s.Fields.Set(k, &dcs.Field{Path: f.Path, Title: f.Title, Types: []string{}})
	}
	for k, c := range v.Calc.All() {
		s.Calc.Set(k, &dcs.Calc{Path: c.Path, Expr: c.Expr, Types: []string{}})
	}
	return s
}

// composeStandard – compose_standard: стандартная компоновка по схеме и настройкам компоновщика отчёта на записях базы
// примера → out: variant, sets (запрос набора и поменял ли его код), params, changed (Использование, которое поменял
// код), funnel, records, sources, sheet, cells. tpl – макет, который вывел код (схема и снимок настроек – его).
func (e *Engine) composeStandard(st *base.State, out *Dict, tpl *base.Coll) {
	comp, _ := st.Obj.Get("компоновщикнастроек")
	var settings base.Value = base.U
	if c, ok := comp.(*base.Coll); ok && c.Kind == "p:composer" {
		settings = base.Prop(c, "настройки", base.U, st)
	}
	if tpl != nil {
		settings = base.Prop(tpl, "\x00settings", base.U, st)
	}
	variant := e.Variant
	sc, ok := settings.(*base.Coll)
	if !ok || sc.Kind != "p:dcsettings" || variant == nil {
		composeNote(out, "настройки отчёта не вычислены – результат неизвестен")
		return
	}
	var sch base.Value
	if tpl != nil {
		sch = base.Prop(tpl, "\x00schema", nil, st)
	} else {
		sch, _ = st.Obj.Get("схемакомпоновкиданных")
	}
	schema := e.dcvSchemaOf(sch, st)
	if schema == nil {
		schema = e.dcvTplView(e.Schema)
	}
	sheet := composeSheetSchema(schema)
	vname, _ := variant.Get("name")
	vtitle, _ := variant.Get("title")
	out.Set("variant", NewDict("name", vname, "title", vtitle))
	baseQ := map[string]string{}
	for _, ds := range composeSets(e.Schema.Sets) {
		baseQ[py.Lower(ds.Name)] = ds.Query
	}
	sets := []any{}
	for _, ds := range composeSets(schema.Sets) {
		was, ok := baseQ[py.Lower(ds.Name)]
		if !ok {
			was = ds.Query
		}
		sets = append(sets, NewDict("name", ds.Name, "query", ds.Query, "changed", ds.Query != was))
	}
	out.Set("sets", sets)
	// настройки: Использование, которое поставил код, – в копию XML варианта (по месту элемента: "\x00at")
	vs, _ := variant.Get("settings")
	xml := vs.(*etree.Element).DeepCopy()
	out.Set("changed", e.composeUse(xml, sc, st))
	users, uvals := e.composeUsers(comp, st)
	params, ptext := e.composeParams(schema, sheet, sc, uvals, st)
	ps := []any{}
	for _, p := range schema.Params.All() {
		if !p.Restricted {
			var v any
			if t := ptext(py.Lower(p.Name)); t != nil {
				v = *t
			}
			ps = append(ps, NewDict("name", p.Name, "title", p.Title, "value", v))
		}
	}
	out.Set("params", ps)
	// записи наборов – по строкам базы примера; воронка запроса – у схемы из одного набора-запроса
	one := len(schema.Sets) == 1 && schema.Sets[0].Kind == "query" && len(schema.Links) == 0
	var recs []*base.DcNode
	var fun *qFunnel
	func() {
		savedH, savedF := e.HistoryRun, e.qFunnel
		defer func() { e.HistoryRun, e.qFunnel = savedH, savedF }()
		e.HistoryRun, e.qFunnel = true, nil
		if one {
			e.qFunnel = &qFunnel{}
		}
		var xsets base.Value
		if base.Ext && tpl != nil && e.composeCode != nil {
			// сверх оракула: внешние наборы данных, которые код передал ПроцессорКомпоновки.Инициализировать (у Python –
			// не передаются: строки наборов-объектов неизвестны; ext_compose.go)
			xsets = e.composeCode.ext
		}
		recs, ok = e.dcvRecords(schema, params, xsets, st)
		fun = e.qFunnel
	}()
	if !ok {
		composeNote(out, "записи наборов данных неизвестны – результат неизвестен")
		why := e.QUnknown[max(0, len(e.QUnknown)-3):]
		for _, w := range why {
			composeNote(out, "запрос: "+w)
		}
		return
	}
	var part *qFunnelPart
	if fun != nil && len(fun.parts) > 0 {
		part = fun.parts[len(fun.parts)-1]
	}
	if part != nil {
		where := make([]any, len(part.where))
		for i, n := range part.where {
			if n != nil {
				where[i] = int64(*n)
			}
		}
		var groups, having any
		if part.hasGroups {
			groups = int64(part.groups)
		}
		if part.having != nil {
			having = int64(*part.having)
		}
		out.Set("funnel", NewDict("from", int64(part.from), "where", where, "groups", groups, "having", having,
			"rows", int64(len(part.rows))))
	}
	flt := e.composeFilter(sc, st)
	keep := make([]int, len(recs))
	for i := range keep {
		keep[i] = i
	}
	if len(flt) > 0 {
		kept, ok := e.dcvFilterRecs(schema, flt, recs, params, st)
		if !ok {
			// отбор не решить (значение поля или параметра неизвестно) – результат неизвестен, а не все записи
			var paths []string
			for _, it := range composeFlatFilter(flt) {
				if p, _ := it[1].(string); !slices.Contains(paths, p) {
					paths = append(paths, p)
				}
			}
			quoted := make([]string, min(4, len(paths)))
			for i := range quoted {
				quoted[i] = "«" + paths[i] + "»"
			}
			composeNote(out, "отбор варианта не вычислен ("+strings.Join(quoted, ", ")+") – результат неизвестен")
			return
		}
		ids := map[*base.DcNode]bool{}
		for _, n := range kept {
			ids[n] = true
		}
		keep = keep[:0]
		for i, n := range recs {
			if ids[n] {
				keep = append(keep, i)
			}
		}
		out.Set("filter", int64(len(recs)-len(keep)))
	}
	e.composeFmt = composeCaFormats(xml, params, composeTextParam)
	paths := composePaths(xml, schema)
	rows := make([]*py.Dict[string, base.Value], len(keep))
	for k, i := range keep {
		r := py.NewDict[string, base.Value]()
		for _, p := range paths {
			r.Set(p, e.dcvValue(schema, recs[i], p, params, st))
		}
		rows[k] = r
	}
	var srcs []qFunnelRow
	if part != nil && len(part.rows) == len(recs) {
		srcs = part.rows
	}
	records := []any{}
	for _, r := range rows[:min(composeRecs, len(rows))] {
		d := NewDict()
		for p, v := range r.All() {
			if v != base.NULL {
				d.Set(p, e.composeText(sheet, p, v))
			}
		}
		records = append(records, d)
	}
	out.Set("records", records)
	if srcs != nil {
		sources := []any{}
		for _, i := range keep[:min(composeRecs, len(keep))] {
			envs := srcs[i].envs
			one := []any{}
			for _, env := range envs[:min(12, len(envs))] {
				d := NewDict()
				for a, r := range env.All() {
					cols := NewDict()
					for c, x := range composeRowItems(r) {
						if !strings.HasPrefix(c, "\x00") && x != base.NULL && x != nil {
							cols.Set(c, e.composeText(nil, c, x))
						}
					}
					d.Set(a, cols)
				}
				one = append(one, d)
			}
			sources = append(sources, one)
		}
		out.Set("sources", sources)
	}
	data := &dcsresult.Data{Recs: rows,
		Text:  func(p string, v base.Value) string { return e.composeText(sheet, p, v) },
		Key:   base.QKey,
		Order: base.DcSortKey,
		Total: func(p string, vals []base.Value) base.Value { return composeTotal(schema, p, vals) },
		Group: func(p string, grp []*py.Dict[string, base.Value]) base.Value {
			return e.composeGroupTotal(schema, p, grp, params, st)
		}}
	var session *base.PyDT
	if d := e.SessionDate; d != nil && d.S != base.EmptyDate.S {
		s := base.Pydt(d)
		day := base.NewPyDT(s.Year(), s.Month(), s.Day(), 0, 0, 0)
		session = &day
	}
	name, _ := vname.(string)
	title, _ := vtitle.(string)
	node, notes, fields := dcsresult.BuildFields(sheet, &base.DcVariant{Name: name, Title: title, Settings: xml}, users,
		e.MetaOf, e.EnumValues, nil, func(p *dcs.Setting, _ *dcsresult.User) *string {
			return ptext(py.Lower(p.Name))
		}, session, data)
	cells := NewDict()
	for k, c := range fields.All() {
		paths := make([]any, len(c.Paths))
		for i, p := range c.Paths {
			paths[i] = p
		}
		d := NewDict("paths", paths, "resource", c.Resource, "text", c.Text)
		if c.Recs != nil {
			rs := make([]any, len(c.Recs))
			for i, j := range c.Recs {
				rs[i] = int64(j)
			}
			d.Set("recs", rs)
		}
		cells.Set(k, d)
	}
	out.Set("sheet", node)
	out.Set("cells", cells)
	for _, n := range notes {
		composeNote(out, "лист: "+n)
	}
}

// composeRowItems – (r or {}).items() строки источника: известные поля (у ленивой строки – прочитанные).
func composeRowItems(r any) func(yield func(string, base.Value) bool) {
	var d *py.Dict[string, base.Value]
	switch x := r.(type) {
	case *py.Dict[string, base.Value]:
		d = x
	case *base.LazyRow:
		d = x.D
	case *base.ObjRow:
		d = x.D
	}
	return func(yield func(string, base.Value) bool) {
		if d == nil {
			return
		}
		for k, v := range d.All() {
			if !yield(k, v) {
				return
			}
		}
	}
}

// composeGroupTotal – compose_total: итог ресурса, выражение которого не агрегат одного поля («ВЫБОР КОГДА
// &КоличественныеИтогиПоЕдИзм И Количество(Различные ЕдиницаОтчета) > 1 ТОГДА 0 ИНАЧЕ Сумма(Приход) КОНЕЦ» складских
// отчётов ERP), – выражением языка запросов по записям группы (агрегаты – по ним, параметры – компоновки); не разобрать
// или не вычислить – nil (ячейка пустая).
func (e *Engine) composeGroupTotal(schema *dcvSchema, path string, rows []*py.Dict[string, base.Value],
	params *py.Dict[string, base.Value], st *base.State) (res base.Value) {
	expr := base.Get(schema.Totals, py.Lower(path), "")
	var ast base.Tuple
	if py.Strip(expr) != "" {
		ast = dcs.Expression(expr)
	}
	if ast == nil || len(rows) == 0 {
		return nil
	}
	cols := map[string]bool{}
	grp := &qGrp{}
	for _, r := range rows {
		rec := py.NewDict[string, base.Value]()
		for k, v := range r.All() {
			if v == nil {
				v = base.NULL
			}
			rec.Set(py.Lower(k), v)
			cols[py.Lower(k)] = true
		}
		env := py.NewDict[string, any]()
		env.Set("\x00r", rec)
		grp.envs = append(grp.envs, env)
	}
	scope := []base.QScope{{Alias: "\x00r", Cols: cols}}
	defer func() {
		if r := recover(); r != nil {
			if _, nk := r.(*base.NotKnown); !nk {
				panic(r)
			}
			res = nil
		}
	}()
	v := e.qEval(ast, grp.envs[0], scope, params, st, grp)
	if _, some := v.(*base.Some); v == base.U || v == base.NULL || some {
		return nil
	}
	return v
}

// ---------- настройки ----------

// composeUse – compose_use: Использование элементов настроек (объекты компоновщика с местом в XML варианта – "\x00at")
// → в XML: выбор, поля группировки, элементы структуры, строки и колонки таблиц. → [что поменял код: {"what", "name",
// "use"}].
func (e *Engine) composeUse(xml *etree.Element, settings *base.Coll, st *base.State) []any {
	changed := []any{}
	put := func(el *etree.Element, use base.Value, what string, name base.Value) {
		u, ok := use.(bool)
		if el == nil || !ok {
			return
		}
		was, _ := dcs.Text(el, "use")
		if (was != "false") == u {
			return
		}
		node := dcs.Kid(el, "use")
		if node == nil {
			ns := ""
			if strings.HasPrefix(el.Tag, "{") {
				ns = el.Tag[:strings.IndexByte(el.Tag, '}')+1]
			}
			node = &etree.Element{Tag: ns + "use"}
			el.Insert(0, node)
		}
		node.Text = "false"
		if u {
			node.Text = "true"
		}
		changed = append(changed, NewDict("what", what, "name", name, "use", u))
	}
	items := func(c base.Value) []*base.Coll {
		lst, ok := base.Prop(c, "элементы", nil, st).(*base.Coll)
		if !ok {
			return nil
		}
		var out []*base.Coll
		for _, x := range dcrElems(st.R(lst)) {
			if xc, ok := x.(*base.Coll); ok {
				out = append(out, xc)
			}
		}
		return out
	}
	at := func(c *base.Coll, kids []*etree.Element) *etree.Element {
		p, ok := st.R(c).D.(*base.Props)
		if !ok {
			return nil
		}
		k, ok := dcrGet(p, "\x00at", nil).(int64)
		if !ok || k >= int64(len(kids)) {
			return nil
		}
		return kids[k]
	}
	path := func(f base.Value) string {
		if x, ok := f.(*base.DcsField); ok {
			return x.Path
		}
		return ""
	}
	var walkSel func(c base.Value, el *etree.Element)
	walkSel = func(c base.Value, el *etree.Element) {
		for _, x := range items(c) {
			sub := at(x, dcs.Kids(el, "item"))
			put(sub, base.Prop(x, "использование", base.U, st), "выбор", path(base.Prop(x, "поле", nil, st)))
			if x.Kind == "p:dcselfolder" {
				walkSel(x, sub)
			}
		}
	}
	var node func(c *base.Coll, el *etree.Element)
	walk := func(c *base.Coll, el *etree.Element, tag string) {
		sub := at(c, dcs.Kids(el, tag))
		var name base.Value = base.Prop(c, "имя", "", st)
		if !truthy(name) {
			name = ""
		}
		put(sub, base.Prop(c, "использование", base.U, st), "элемент", name)
		node(c, sub)
	}
	node = func(c *base.Coll, el *etree.Element) {
		if el == nil {
			return
		}
		walkSel(base.Prop(c, "выбор", nil, st), dcs.Kid(el, "selection"))
		gf := base.Prop(c, "полягруппировки", nil, st)
		gel := dcs.Kid(el, "groupItems")
		if _, ok := gf.(*base.Coll); ok {
			for _, x := range items(gf) {
				sub := at(x, dcs.Kids(gel, "item"))
				put(sub, base.Prop(x, "использование", base.U, st), "поле группировки",
					path(base.Prop(x, "поле", nil, st)))
			}
		}
		for _, kt := range [][2]string{{"структура", "item"}, {"строки", "row"}, {"колонки", "column"}} {
			coll, ok := base.Prop(c, kt[0], nil, st).(*base.Coll)
			if !ok || !dcrHas(st.R(coll), "\x00items") {
				continue
			}
			for _, x := range dcrElems(st.R(base.ItemsList(coll, st))) {
				if xc, ok := x.(*base.Coll); ok {
					walk(xc, el, kt[1])
				}
			}
		}
	}
	node(settings, xml)
	return changed
}

// composeUsers – compose_users: пользовательские настройки компоновщика → ({идентификатор: использование} – для
// dcsresult, {параметр в нижнем регистре: (использование, значение)} – значения параметров данных, как их отдаст
// ПолучитьНастройки).
func (e *Engine) composeUsers(comp base.Value, st *base.State) (map[string]*dcsresult.User,
	*py.Dict[string, [2]base.Value]) {
	users, vals := map[string]*dcsresult.User{}, py.NewDict[string, [2]base.Value]()
	us := base.Prop(comp, "пользовательскиенастройки", nil, st)
	var lst base.Value
	if _, ok := us.(*base.Coll); ok {
		lst = base.Prop(us, "элементы", nil, st)
	}
	lc, ok := lst.(*base.Coll)
	if !ok {
		return users, vals
	}
	for _, x := range dcrElems(st.R(lc)) {
		xc, ok := x.(*base.Coll)
		if !ok {
			continue
		}
		uid, _ := base.Prop(xc, "идентификаторпользовательскойнастройки", "", st).(string)
		use := base.Prop(xc, "использование", base.U, st)
		if b, ok := use.(bool); ok && uid != "" {
			users[uid] = &dcsresult.User{Use: &b}
		}
		if xc.Kind == "p:param" {
			if n, ok := base.Prop(xc, "параметр", nil, st).(string); ok {
				vals.Set(py.Lower(n), [2]base.Value{use, base.Prop(xc, "значение", base.U, st)})
			}
		}
	}
	return users, vals
}

// composeParams – compose_params: значения параметров компоновки: настройки (используемые и «Всегда»), поверх –
// пользовательские настройки, параметр с выражением, которого настройки не задали, – по выражению. → ({имя: значение},
// текст значения: nil – None). sheet – схема для текстов (оформление).
func (e *Engine) composeParams(schema *dcvSchema, sheet *dcs.Schema, settings *base.Coll,
	uvals *py.Dict[string, [2]base.Value], st *base.State) (*py.Dict[string, base.Value], func(string) *string) {
	params := e.dcvParams(schema, settings, st)
	given := map[string]bool{}
	if lst, ok := base.Prop(base.Prop(settings, "параметрыданных", nil, st), "элементы", nil, st).(*base.Coll); ok {
		for _, x := range dcrElems(st.R(lst)) {
			xc, ok := x.(*base.Coll)
			if !ok {
				continue
			}
			if n, ok := base.Prop(xc, "параметр", nil, st).(string); ok && base.Prop(xc, "использование", nil, st) == true {
				given[py.Lower(n)] = true
			}
		}
	}
	for n, uv := range uvals.All() {
		p, _ := schema.Params.Get(n)
		if uv[0] == true || p != nil && p.Always {
			params.Set(n, uv[1])
			given[n] = true
		}
	}
	for n := range schema.Params.All() {
		// выражение параметра – из макета (у схемы, которую взял код, оно не переносится в объекты)
		expr := ""
		if schema.src != nil {
			if p, ok := schema.src.Params.Get(n); ok {
				expr = p.Expr
			}
		}
		if expr == "" && e.Schema != nil {
			if p, ok := e.Schema.Params.Get(n); ok {
				expr = p.Expr
			}
		}
		if expr != "" && !given[n] {
			params.Set(n, e.dcvEval(schema, expr, nil, params, st))
		}
	}
	text := func(n string) *string {
		v, ok := params.Get(n)
		if !ok {
			v = base.U
		}
		if c, ok := v.(*base.Coll); ok && c.Kind == "p:period" {
			a, aok := base.Prop(c, "датаначала", base.U, st).(*base.Date)
			b, bok := base.Prop(c, "датаокончания", base.U, st).(*base.Date)
			if aok && bok && !(a.S == b.S && b.S == base.EmptyDate.S) {
				s := composeStr(e.Display(a, nil)) + " - " + composeStr(e.Display(b, nil))
				return &s
			}
			if base.Ext && aok && bok {
				s := "" // сверх оракула: пустой период – строка «Период:» без значения, как у 1С
				return &s
			}
			return nil
		}
		if _, isColl := v.(*base.Coll); isColl {
			return nil
		}
		if _, some := v.(*base.Some); v == base.U || v == nil || some {
			return nil
		}
		if base.Ext {
			if s, ok := extParamPres(sheet, n, v); ok {
				return &s // сверх оракула: представление доступного значения параметра
			}
		}
		if x := e.composeText(sheet, n, v); x != "" {
			return &x
		}
		return nil
	}
	return params, text
}

// composeStr – str() значения, которое вернул display (строка).
func composeStr(v base.Value) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return "None"
	}
	return base.Repr(v)
}

// composeFilter – compose_filter: отбор настроек (элементы в использовании) → как dcs.comp_settings "filter"; nil –
// нет (собранный кодом – по объектам, dcx_filter; неизвестен – тоже нет).
func (e *Engine) composeFilter(settings *base.Coll, st *base.State) []base.Tuple {
	code, ok := e.dcvFilter(base.Prop(settings, "отбор", nil, st), st)
	if !ok || len(code) == 0 {
		// пусто – отбор варианта из XML: у dcs.comp_settings его нет (None)
		return nil
	}
	return code
}

// ---------- значения ----------

// composeText – compose_text: текст значения ячейки, как его выводит компоновка: ссылка – представление, дата – по
// формату поля (оформление схемы, «ДФ=...»), иначе дата и время, число – по формату поля, булево – Да / Нет. schema nil
// – None (формата нет).
func (e *Engine) composeText(schema *dcs.Schema, path string, v base.Value) string {
	if v == base.NULL || v == nil {
		return ""
	}
	f := ""
	if schema != nil {
		low := py.Lower(path)
		if e.composeFmt != nil {
			f = base.Get(e.composeFmt, low, "")
		}
		if f == "" {
			if a, ok := schema.Appearance.Get(low); ok && a != nil {
				f = base.Get(a, "Format", "")
			}
		}
	}
	if b, ok := v.(bool); ok {
		if b {
			return "Да"
		}
		return "Нет"
	}
	if base.Num(v) {
		return dcsresult.FmtNumber(v, f)
	}
	switch x := v.(type) {
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return ""
		}
		return dcsresult.FmtDf(base.Pydt(x), f)
	case *base.Ref:
		if x.Kind == "empty" {
			return ""
		}
		if x.Kind == "enum" || x.Kind == "predef" {
			// значение перечисления – синонимом, как в 1С (запись регистра из данных примера: «Приход денежных
			// средств», а не «приходденежныхсредств»)
			var got base.Value = e.Pretty[Key2{x.Type, x.Name}]
			if !truthy(got) {
				got = x.Pres
			}
			if !truthy(got) && x.Kind == "enum" {
				got = nil
				_, en, _ := strings.Cut(x.Type, ".")
				for _, nv := range e.EnumList(en) {
					if py.Lower(nv[0]) == py.Lower(x.Name) {
						got = nv[1]
						break
					}
				}
			}
			if !truthy(got) {
				return x.Name
			}
			return composeStr(got)
		}
		var p base.Value = x.Pres
		if !truthy(p) {
			p = x.Name
		}
		return composeStr(p)
	case string:
		return x
	case *base.Uid:
		return x.V
	case *base.SysVal:
		return x.Name
	}
	return "?"
}

// composeTextParam – compose_text_param: значение параметра для сравнения с условием оформления: значение перечисления
// – «перечисление.Имя.Значение» (как DesignTimeValue в XML настроек), иначе текст; nil – None.
func composeTextParam(v base.Value) *string {
	var s string
	switch x := v.(type) {
	case *base.Ref:
		if x.Kind != "enum" {
			return nil
		}
		t := x.Type
		if _, rest, ok := strings.Cut(t, "."); ok {
			t = rest
		}
		s = "перечисление." + t + "." + x.Name
	case bool:
		s = "false"
		if x {
			s = "true"
		}
	case string:
		s = py.Lower(x)
	default:
		if !base.IsNumber(v) {
			return nil
		}
		s = py.Lower(base.NumStr(v))
	}
	return &s
}

// composeFlatFilter – _flat_filter: элементы отбора компоновки без групп: [("cmp", путь, сравнение, значение)].
func composeFlatFilter(flt []base.Tuple) []base.Tuple {
	var out []base.Tuple
	for _, it := range flt {
		if it[0] == "grp" {
			sub, _ := it[2].([]base.Tuple)
			out = append(out, composeFlatFilter(sub)...)
		} else {
			out = append(out, it)
		}
	}
	return out
}

var composeDpRe = pyre.MustCompile(`(?:ПараметрыДанных|DataParameters)\.(\w+)`, 0)

// composeCaFormats – _ca_formats: условное оформление настроек варианта: элементы с форматом (Format), у которых отбор
// – только сравнения параметров данных («ПараметрыДанных.Имя» Равно / НеРавно значению) и выполнен на этих значениях, →
// {поле: формат} для полей их оформляемых полей (платформа применяет оформление к этим полям; по данным строк – не
// здесь).
func composeCaFormats(xml *etree.Element, params *py.Dict[string, base.Value],
	ptext func(base.Value) *string) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	for _, it := range dcs.Kids(dcs.Kid(xml, "conditionalAppearance"), "item") {
		if u, _ := dcs.Text(it, "use"); u == "false" {
			continue
		}
		var fields []string
		for _, x := range dcs.Kids(dcs.Kid(it, "selection"), "item") {
			fields = append(fields, py.Lower(dcs.TextS(x, "field")))
		}
		ok := true
		for _, f := range dcs.Kids(dcs.Kid(it, "filter"), "item") {
			left := dcs.TextS(f, "left")
			cmp := dcs.TextS(f, "comparisonType")
			if cmp == "" {
				cmp = "Equal"
			}
			m := composeDpRe.FullMatch(py.Strip(left))
			if u, _ := dcs.Text(f, "use"); m == nil || cmp != "Equal" && cmp != "NotEqual" || u == "false" {
				ok = false
				break
			}
			want := py.Lower(py.Strip(dcs.TextS(f, "right")))
			v, has := params.Get(py.Lower(m.Group(1)))
			if !has {
				v = base.U
			}
			got := ptext(v)
			if got == nil || (*got == want) != (cmp == "Equal") {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for _, a := range dcs.Kids(dcs.Kid(it, "appearance"), "item") {
			p := dcs.TextS(a, "parameter")
			if u, _ := dcs.Text(a, "use"); (p == "Format" || p == "Формат") && u != "false" {
				f := ""
				if val := dcs.Kid(a, "value"); val != nil {
					f = dcs.Local(val)
				}
				for _, fd := range fields {
					if fd != "" && f != "" {
						out.Set(fd, f)
					}
				}
			}
		}
	}
	return out
}

// composeSets – _sets: наборы-запросы схемы (и в объединениях) в порядке обхода.
func composeSets(sets []*dcs.DataSet) []*dcs.DataSet {
	var out []*dcs.DataSet
	todo := slices.Clone(sets)
	for len(todo) > 0 {
		ds := todo[0]
		todo = append(todo[1:], ds.Items...)
		if ds.Kind == "query" {
			out = append(out, ds)
		}
	}
	return out
}

// composePaths – _paths: поля, значения которых нужны листу: все поля схемы, вычисляемые и ресурсы, поля из настроек
// (выбор, группировки, порядок, отбор) – пути в нижнем регистре, по порядку.
func composePaths(xml *etree.Element, schema *dcvSchema) []string {
	seen := map[string]bool{}
	for _, d := range []func() []string{schema.Fields.Keys, schema.Calc.Keys, schema.Totals.Keys} {
		for _, k := range d() {
			seen[k] = true
		}
	}
	for el := range xml.Iter("") {
		if ln := dcs.Ln(el); (ln == "field" || ln == "left") && py.Strip(el.Text) != "" {
			seen[py.Lower(py.Strip(el.Text))] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var composeAggRe = pyre.MustCompile(`\s*(\w+)\s*\(\s*([\w.]+)\s*\)\s*`, 0)

// composeTotal – _total: итог ресурса по значениям записей группы: выражение итога схемы – агрегат поля
// («Сумма(Количество)», «Максимум(...)»); другое выражение – nil (ячейка пустая; итог по записям группы – composeGroupTotal).
func composeTotal(schema *dcvSchema, path string, vals []base.Value) base.Value {
	m := composeAggRe.FullMatch(base.Get(schema.Totals, py.Lower(path), ""))
	name := ""
	if m != nil {
		name = base.Get(base.QfnAgg, py.Lower(m.Group(1)), "")
	}
	if name == "" || py.Lower(m.Group(2)) != py.Lower(path) {
		return nil
	}
	xs := make([]base.Value, len(vals))
	for i, v := range vals {
		if v == nil {
			v = base.NULL
		}
		xs[i] = v
	}
	got := qFold(name, xs, false)
	if _, some := got.(*base.Some); got == base.U || got == base.NULL || some {
		return nil
	}
	return got
}
