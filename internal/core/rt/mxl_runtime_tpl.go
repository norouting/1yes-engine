// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/mxl_runtime.py
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/mxl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Макет и его области – слой mxl: разбор макета, области и параметры по макету, размер выведенного, снимок значений,
// оформление. Области-кортежи – как у Python: (r0, r1, c0, c1, набор) у области макета, (r0, c0, r1, c1) у
// ОбластиЯчеек; числа – int64, нет колонок – nil.

// mxrDcsRe – макет – схема компоновки данных.
var mxrDcsRe = pyre.MustCompile("\\ufeff?\\s*(?:<\\?xml[^>]*\\?>\\s*)?<DataCompositionSchema\\b", 0)

// mxrTemplate – mxl_template: Макет объекта (kind – вид метаданных, owner – имя объекта) или общий (kind
// "CommonTemplate") → ТабличныйДокумент-макет; не табличный или не найден – неизвестно.
func (e *Engine) mxrTemplate(kind string, owner, name base.Value) base.Value {
	s, ok := name.(string)
	if !ok || e.Sample == nil || e.Sample.Len() == 0 || !truthy(e.metaRtSample("template")) {
		return base.U
	}
	f, isFn := e.metaRtSample("template").(func(string, base.Value, string) base.Value)
	var text base.Value
	err := base.CatchAny(func() {
		if !isFn {
			py.Throw("TypeError", "'"+base.PyTypeName(e.metaRtSample("template"))+"' object is not callable")
		}
		text = f(kind, owner, s)
	})
	if err != nil {
		// макет не прочитан: значение неизвестно
		e.SampleNotes = append(e.SampleNotes, "макет "+mxrOwner(owner)+"."+s+" не прочитан: "+err.Error())
		return base.U
	}
	t, _ := text.(string)
	if e.Track && t != "" && mxrDcsRe.Match(t) != nil {
		return e.DcSchema(t, s) // макет – схема компоновки данных
	}
	var tpl *mxl.Template
	if t != "" {
		tpl = mxl.Parse(t, s)
	}
	if tpl == nil {
		if text == nil {
			e.SampleNotes = append(e.SampleNotes, "макет "+kind+" "+mxrOwner(owner)+"."+s+" не найден")
		}
		return base.U
	}
	return e.Rt().MxlDoc(tpl, nil)
}

// mxrOwner – владелец макета в заметке: нет – пустая строка.
func mxrOwner(owner base.Value) string {
	if !truthy(owner) {
		return ""
	}
	return stmtStr(owner)
}

// mxrValue – mxl_value: Значение параметра области на момент вывода → снимок для отрисовки (mxl): строка, число,
// булево, дата, Неопределено; неизвестное – mxl.UNKNOWN (в ячейке – примерное).
func (e *Engine) mxrValue(v base.Value, st *base.State) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool, string:
		return v
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return nil
		}
		return base.Pydt(x)
	case *base.Ref:
		if x.Kind == "empty" {
			return ""
		}
		if t, ok := e.ToStr(v, st).(string); ok {
			return t
		}
		if (x.Kind == "enum" || x.Kind == "predef") && x.Name != "" {
			return source.Humanize(x.Name)
		}
		return mxl.UNKNOWN
	case *base.Some:
		if p, ok := x.Pres.(string); ok {
			return p
		}
		return mxl.UNKNOWN
	case *base.Coll:
		if x.Kind == "p:vlitem" {
			if p, ok := base.Prop(x, "представление", "", st).(string); ok && p != "" {
				return p
			}
			return e.mxrValue(base.Prop(x, "значение", nil, st), st)
		}
	}
	if v == base.NULL {
		return nil
	}
	if base.Num(v) {
		return v
	}
	return mxl.UNKNOWN
}

// mxrI – целое области (int64 | nil).
func mxrI(p *int) base.Value {
	if p == nil {
		return nil
	}
	return int64(*p)
}

// mxrArith – a ± b целых области: None – TypeError выражения Python.
func mxrArith(a, b base.Value, minus bool) base.Value {
	op := "+"
	if minus {
		op = "-"
	}
	if a == nil || b == nil {
		py.Throw("TypeError", "unsupported operand type(s) for "+op+": '"+base.PyTypeName(a)+"' and '"+
			base.PyTypeName(b)+"'")
	}
	if minus {
		return py.Sub(a, b)
	}
	return py.Add(a, b)
}

// mxrTpl – макет документа (_tpl_of): nil – не макет.
func mxrTpl(doc base.Value, st *base.State) (*mxl.Template, base.Value) {
	t, a0 := base.TplOf(doc, st)
	tpl, _ := t.(*mxl.Template)
	return tpl, a0
}

// mxrNum – x is None or x is _MISSING or (_num(x) and not isinstance(x, bool)).
func mxrNum(x base.Value) bool { return x == nil || x == base.Missing || base.Num(x) }

// mxrNumVals – [int(x) - 1 if _num(x) else None for x in (list(v) + [None] * 4)[:4]].
func mxrNumVals(v []base.Value) [4]base.Value {
	var out [4]base.Value
	for i := range out {
		if i < len(v) && base.Num(v[i]) {
			out[i] = py.Sub(py.ToInt(base.Plain(v[i])), int64(1))
		}
	}
	return out
}

// mxrLast – max(tpl.height - 1, max(tpl.rows) if tpl.rows else 0).
func mxrLast(tpl *mxl.Template) int {
	m := 0
	for i, k := range tpl.Rows.Keys() {
		if i == 0 || k > m {
			m = k
		}
	}
	return max(tpl.Height-1, m)
}

// mxrAreaSpec – mxl_area_spec: Аргументы ПолучитьОбласть / Область → область макета-кортеж (r0, r1, c0, c1, набор) в
// координатах макета: имя («Имя», «Строки|Колонки»), R1C1-строка или номера (Верх, Лево, Низ, Право с 1, пропущенные
// – все); nil – нет.
func (e *Engine) mxrAreaSpec(tpl *mxl.Template, a0 base.Value, v []base.Value) base.Value {
	var r0, r1, c0, c1, set, x0 base.Value
	if len(v) > 0 {
		x0 = v[0]
	}
	if s, ok := x0.(string); ok {
		a := tpl.Area(s)
		if a == nil {
			return nil
		}
		r0, r1, c0, c1 = int64(a.R0), int64(a.R1), mxrI(a.C0), mxrI(a.C1)
		if a.Set != nil {
			set = *a.Set
		}
	} else {
		head := v[:min(len(v), 4)]
		all, anyNum := len(v) > 0, false
		for _, x := range head {
			all = all && mxrNum(x)
			anyNum = anyNum || base.Num(x)
		}
		if !all || !anyNum {
			return nil
		}
		vals := mxrNumVals(v)
		top, left, bottom, right := vals[0], vals[1], vals[2], vals[3]
		r0, r1, c0 = top, bottom, left
		if top == nil {
			r0 = int64(0)
		}
		if bottom == nil {
			r1 = int64(mxrLast(tpl))
		}
		if left != nil {
			c1 = right
		}
	}
	if a0 != nil {
		// область внутри области-документа: координаты области-документа сдвигают
		t := a0.(base.Tuple)
		dr := t[0]
		var dc base.Value = int64(0)
		if truthy(t[2]) {
			dc = t[2]
		}
		r0, r1 = mxrArith(r0, dr, false), mxrArith(r1, dr, false)
		if c0 != nil {
			c0 = mxrArith(c0, dc, false)
		} else {
			c0 = t[2]
		}
		if c1 != nil {
			c1 = mxrArith(c1, dc, false)
		} else {
			c1 = t[3]
		}
	}
	return base.Tuple{r0, r1, c0, c1, set}
}

// mxrGetArea – mxl_get_area: ПолучитьОбласть: область макета – новый ТабличныйДокумент с её параметрами
// (Неопределено) и оформлением; у собранного документа – неизвестно.
func (e *Engine) mxrGetArea(doc *base.Coll, v []base.Value, st *base.State) base.Value {
	tpl, a0 := mxrTpl(doc, st)
	if tpl == nil {
		return base.U
	}
	a := e.mxrAreaSpec(tpl, a0, v)
	if a == nil {
		what := "?"
		if len(v) > 0 {
			what = mxrStr(v[0])
		}
		e.SampleNotes = append(e.SampleNotes, "область "+what+" не найдена в макете "+tpl.Name)
		return base.U
	}
	return e.Rt().MxlDoc(base.Tuple{"area", tpl, a}, tpl.ParamsOf(mxl.AreaOf(a)))
}

// mxrStr – f"{x}" имени области в заметке: строка, число, булево, None, U («?»); остальное (repr датаклассов и
// объектов Python) – не перенесено.
func mxrStr(x base.Value) string {
	switch x.(type) {
	case nil, bool, string, int64, float64:
		return stmtStr(x)
	}
	if x == base.U {
		return "?"
	}
	if base.Num(x) {
		return stmtStr(x)
	}
	panic(Pending{"mxl_runtime.mxl_get_area (имя области – " + base.PyTypeName(x) + ")"})
}

// mxrAreaOf – mxl_area_of: Область(...) документа: именованная (у макета и области макета), R1C1 или номерами →
// ОбластьЯчеек.
func (e *Engine) mxrAreaOf(doc *base.Coll, v []base.Value, st *base.State) base.Value {
	var x0 base.Value
	if len(v) > 0 {
		x0 = v[0]
	}
	tpl, a0 := mxrTpl(doc, st)
	s, isStr := x0.(string)
	rt := e.Rt()
	if isStr && tpl != nil {
		var r0, r1, c0, c1 int
		found := false
		if a0 != nil {
			if n, ok := tpl.NamesIn(mxl.AreaOf(a0)).Get(py.Lower(s)); ok {
				r0, r1, c0, c1, found = n.R0, n.R1, n.C0, n.C1, true
			}
		} else if n, ok := tpl.Areas.Get(py.Lower(s)); ok {
			r0, r1, c0, c1, found = n.R0, n.R1, n.C0, n.C1, true
		}
		if found {
			var cc0, cc1 base.Value
			if c0 >= 0 {
				cc0, cc1 = int64(c0), int64(c1)
			}
			return rt.MxlArea(doc, base.Tuple{int64(r0), cc0, int64(r1), cc1}, s)
		}
	}
	if isStr {
		var rect base.Value
		if a := mxl.R1C1(s); a != nil {
			rect = base.Tuple{int64(a.R0), mxrI(a.C0), int64(a.R1), mxrI(a.C1)}
		}
		return rt.MxlArea(doc, rect, s)
	}
	vals := mxrNumVals(v)
	top, left, bottom, right := vals[0], vals[1], vals[2], vals[3]
	if top == nil && left == nil && bottom == nil && right == nil {
		return rt.MxlArea(doc, nil, "")
	}
	if top == nil {
		top = int64(0)
	}
	if bottom == nil {
		bottom = int64(1000000)
	}
	if left == nil {
		right = nil
	}
	return rt.MxlArea(doc, base.Tuple{top, left, bottom, right}, "")
}

// mxrMember – mxl_member: Свойства ТабличногоДокумента: ВысотаТаблицы, ШиринаТаблицы – по выведенному,
// ТекущаяОбласть – первая ячейка; остальные – свойства тела (base.Missing).
func (e *Engine) mxrMember(v *base.Coll, key, text string, st *base.State) base.Value {
	switch key {
	case "высотатаблицы", "tableheight", "ширинатаблицы", "tablewidth":
		ops := base.Prop(v, "\x00ops", nil, st)
		tpl, a0 := mxrTpl(v, st)
		wide := key == "ширинатаблицы" || key == "tablewidth"
		if a0 != nil {
			t := a0.(base.Tuple)
			if !wide {
				return mxrArith(mxrArith(t[1], t[0], true), int64(1), false)
			}
			if t[2] != nil {
				return mxrArith(mxrArith(t[3], t[2], true), int64(1), false)
			}
			set, _ := t[4].(string)
			return int64(len(tpl.Widths(set)))
		}
		if tpl != nil {
			if wide {
				return int64(len(tpl.Widths("")))
			}
			return int64(tpl.Height)
		}
		if o, ok := ops.(*base.Ops); ok {
			if wide {
				return o.W
			}
			return o.H
		}
		return base.U
	case "текущаяобласть", "currentarea":
		return e.Rt().MxlArea(v, base.Tuple{int64(0), int64(0), int64(0), int64(0)}, "R1C1")
	}
	return base.Missing
}

// mxrAreasGet – mxl_areas_get: Области.Имя, Области["Имя"], Области.Найти("Имя") у макета и области макета; у
// собранного – неизвестно, нет такой – nil.
func (e *Engine) mxrAreasGet(areas *base.Coll, name base.Value, st *base.State) base.Value {
	doc, ok := base.Prop(areas, "\x00doc", nil, st).(*base.Coll)
	s, isStr := name.(string)
	if !ok || !isStr {
		return base.U
	}
	tpl, a0 := mxrTpl(doc, st)
	if tpl == nil {
		return base.U
	}
	area := e.mxrAreaOf(doc, []base.Value{s}, st)
	if base.Prop(area, "\x00rect", nil, st) == nil || !truthy(base.Prop(area, "\x00name", "", st)) {
		return nil
	}
	var has bool
	if a0 != nil {
		has = tpl.NamesIn(mxl.AreaOf(a0)).Has(py.Lower(s))
	} else {
		has = tpl.Areas.Has(py.Lower(s))
	}
	if !has {
		return nil
	}
	return area
}

// mxrAreaSet – mxl_area_set: Свойство ОбластиЯчеек: оформление (цвета, шрифт, рамки, выравнивание, текст, высота
// строки) – операция fmt в цепочку документа области; остальное (Имя, Расшифровка, Защита) на вид не влияет.
func (e *Engine) mxrAreaSet(area *base.Coll, key string, v base.Value, st *base.State) {
	prop, isFmt := mxl.FmtProps[key]
	doc, rect, ok := mxrRect(area, st)
	if !isFmt || !ok {
		return
	}
	e.mxrOp(doc, base.Tuple{"fmt", rect, prop, e.mxrFmtValue(prop, v, st)}, st, base.Missing, base.Missing,
		base.Missing)
}

// mxrFmtValue – mxl_fmt_value: значение свойства оформления для снимка: шрифт – пары заданных полей, линия –
// (толщина, вид, None), системное значение – имя, текст – строкой.
func (e *Engine) mxrFmtValue(prop string, v base.Value, st *base.State) base.Value {
	switch x := v.(type) {
	case *base.Opaque:
		if x.Text == "" {
			return nil
		}
		return x.Text
	case *base.Line:
		return base.Tuple{x.Width, x.Style, nil}
	case *base.FontV:
		var out []base.NV
		for _, f := range []base.NV{{N: "face", V: x.Face}, {N: "pt", V: x.Pt}, {N: "bold", V: x.Bold},
			{N: "italic", V: x.Italic}, {N: "underline", V: x.Underline}} {
			if f.V != nil {
				out = append(out, f)
			}
		}
		if out == nil {
			out = []base.NV{}
		}
		return out
	case *base.SysVal:
		return x.Name
	}
	if prop == "text" {
		t := v
		if _, ok := v.(string); !ok {
			t = e.ToStr(v, st)
		}
		if s, ok := t.(string); ok {
			return s
		}
		return mxl.UNKNOWN
	}
	if _, ok := v.(string); ok || base.Num(v) {
		return v
	}
	return mxl.UNKNOWN
}

// mxrSize – mxl_size: (строк, колонок) снимка области.
func mxrSize(snap base.Tuple) (base.Value, base.Value) {
	switch snap[0] {
	case "area":
		a := snap[2].(base.Tuple)
		var cols base.Value
		if a[2] != nil {
			cols = mxrArith(mxrArith(a[3], a[2], true), int64(1), false)
		} else {
			set, _ := a[4].(string)
			cols = int64(len(snap[1].(*mxl.Template).Widths(set)))
		}
		return mxrArith(mxrArith(a[1], a[0], true), int64(1), false), cols
	case "tpl":
		tpl := snap[1].(*mxl.Template)
		return int64(tpl.Height), int64(len(tpl.Widths("")))
	case "doc":
		return snap[2], snap[3]
	}
	return int64(0), int64(0)
}

// mxrOut – mxl_out: Вывести / Присоединить: снимок области (параметры и оформление на этот момент) – в цепочку
// документа; → выведенная область (Верх, Лево, Низ, Право) – ею код объединяет ячейки.
func (e *Engine) mxrOut(doc *base.Coll, kind string, area, level base.Value, st *base.State) base.Value {
	snap := e.mxrSnapshot(area, st)
	ops, ok := base.Prop(doc, "\x00ops", nil, st).(*base.Ops)
	if !ok {
		return nil
	}
	if snap == nil {
		// что выводится, не вычислено: документ неизвестен дальше
		st.W(doc).P().Set("\x00ops", base.H(base.U))
		return nil
	}
	if e.Trace != nil && e.Trace.Cells != nil && snap[0] == "area" && len(snap[3].(base.Tuple)) > 0 {
		// журнал ячеек: номер вывода – меткой у ячеек области, в которые идут её параметры (mxl.block)
		cl := e.Trace.Cells
		ps := snap[3].(base.Tuple)
		params := make([]any, len(ps))
		vals := make([][2]base.Value, len(ps))
		for i, p := range ps {
			kv := p.(base.Tuple)
			params[i] = []any{kv[0], cl.Text(kv[1])}
			vals[i] = [2]base.Value{kv[0], kv[1]}
		}
		snap = append(snap[:len(snap):len(snap)], int64(cl.Out(e.CurLine, kind, params, vals)))
	}
	h, w := mxrSize(snap)
	rt := e.Rt()
	nz := truthy(h) && truthy(w)
	// присоединённая – справа от последней выведенной в той же строке
	if kind == "put" || ops.Top == nil {
		e.mxrOp(doc, base.Tuple{"put", snap, level}, st, py.Add(ops.H, h), mxrMax(ops.W, w), ops.H)
		if !nz {
			return rt.MxlArea(doc, nil, "")
		}
		return rt.MxlArea(doc, base.Tuple{ops.H, int64(0), py.Sub(py.Add(ops.H, h), int64(1)),
			py.Sub(w, int64(1))}, "")
	}
	left := mxrRight(ops)
	e.mxrOp(doc, base.Tuple{"join", snap}, st, mxrMax(ops.H, py.Add(ops.Top, h)), py.Add(ops.W, w), ops.Top)
	if !nz {
		return rt.MxlArea(doc, nil, "")
	}
	return rt.MxlArea(doc, base.Tuple{ops.Top, left, py.Sub(py.Add(ops.Top, h), int64(1)),
		py.Sub(py.Add(left, w), int64(1))}, "")
}

// mxrMax – max(a, b) целых.
func mxrMax(a, b base.Value) base.Value {
	if py.Gt(b, a) {
		return b
	}
	return a
}

// mxrRight – mxl_right: Правый край текущей строки вывода: ширина последней выведенной области и присоединённых к ней.
func mxrRight(ops *base.Ops) base.Value {
	var right base.Value = int64(0)
	for p := ops; p != nil && p.Op != nil; p = p.Prev {
		op := p.Op.(base.Tuple)
		if op[0] == "put" || op[0] == "join" {
			_, w := mxrSize(op[1].(base.Tuple))
			right = py.Add(right, w)
			if op[0] == "put" {
				break
			}
		}
	}
	return right
}

// mxrSnapshot – mxl_snapshot: что выводится: ("area", макет, область, параметры, оформление), ("tpl", макет) или
// ("doc", операции, высота, ширина); nil – не табличный документ.
func (e *Engine) mxrSnapshot(area base.Value, st *base.State) base.Tuple {
	c, ok := area.(*base.Coll)
	if !ok || c.Kind != "p:mxl" {
		return nil
	}
	src := base.Prop(c, "\x00src", nil, st)
	ops, isOps := base.Prop(c, "\x00ops", nil, st).(*base.Ops)
	if t, ok := src.(base.Tuple); ok && len(t) > 0 && t[0] == "area" {
		params := base.Tuple{}
		if pc, ok := base.Prop(c, "параметры", nil, st).(*base.Coll); ok {
			for k, en := range mvProps(st.R(pc)).All() {
				if !en.Implicit {
					params = append(params, base.Tuple{k, e.mxrValue(en.V, st)})
				}
			}
		}
		fmts := base.Tuple{}
		if isOps {
			for _, op := range ops.Items() {
				if op.(base.Tuple)[0] == "fmt" {
					fmts = append(fmts, op)
				}
			}
		}
		return base.Tuple{"area", t[1], t[2], params, fmts}
	}
	if tpl, ok := src.(*mxl.Template); ok {
		return base.Tuple{"tpl", tpl}
	}
	if isOps {
		return base.Tuple{"doc", ops.Items(), ops.H, ops.W}
	}
	return nil
}

// mxrFormat – Формат(Значение, Строка) примера: mxl.value_text(mxl_value(x), формат).
func (e *Engine) mxrFormat(x base.Value, f string, st *base.State) base.Value {
	return mxl.ValueText(e.mxrValue(x, st), f)
}
