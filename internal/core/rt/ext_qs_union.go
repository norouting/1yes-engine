// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Объединение схемой запроса: копия оператора другой схемы в конец объединения (Операторы.Добавить(Оператор)), его
// выбираемые поля заново (ВыбираемыеПоля.Очистить, ВыбираемыеПоля.Добавить(Выражение, Индекс),
// Колонки[N].Поля.Установить(НомерОператора, Выражение), Колонка.Поля[N]) и текст с новыми частями
// (ПолучитьТекстЗапроса). Так механизм себестоимости ERP 2.6 собирает данные операций документа
// (РасчетСебестоимостиПроведениеДокументов.ТекстЗапросаВТДанныеДокументаПредварительная). У порта операторы после
// Добавить неизвестны, а с ними текст запроса и весь пакет проведения (ОбщегоНазначенияУТ.ВыполнитьПакетЗапросов
// соединяет тексты): у документов с операциями себестоимости (таможенная декларация на импорт, приобретение,
// реализация) не было движений ни по одному регистру.

// extQsColRef – выражения колонки (Колонка.Поля): колонки запроса и сама колонка.
type extQsColRef struct {
	cols, col *base.Coll
}

var (
	// оператор, который копия переносит без изменений: ВЫБРАТЬ [РАЗЛИЧНЫЕ] [ПЕРВЫЕ N]
	reExtQsHead    = pyre.MustCompile(`^(?:ВЫБРАТЬ|SELECT)\b(?:\s+(?:РАЗЛИЧНЫЕ|DISTINCT|(?:ПЕРВЫЕ|TOP)\s+\d+))*$`, pyre.I)
	reExtQsAllowed = pyre.MustCompile(`\s+(?:РАЗРЕШЕННЫЕ|ALLOWED)\b`, pyre.I)
	// предложения запроса после объединения: части после них не допишешь, копия с ними – не оператор
	reExtQsEnd = pyre.MustCompile(`\b(?:УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|ИНДЕКСИРОВАТЬ|INDEX|ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE|`+
		`АВТОУПОРЯДОЧИВАНИЕ|AUTOORDER)\b`, pyre.I)
	// помещение и блоки компоновки – тоже запроса, не оператора
	reExtQsInto  = pyre.MustCompile(`\{|\b(?:ПОМЕСТИТЬ|INTO)\b`, pyre.I)
	reExtQsAlias = pyre.MustCompile(`^(.*\S)\s+(?:КАК|AS)\s+([^\W\d]\w*)\s*$`, pyre.I|pyre.S)
)

// extQsNoComments – текст запроса без комментариев «//» (строки "..." – как есть).
func extQsNoComments(s string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			in = !in
		} else if !in && c == '/' && i+1 < len(s) && s[i+1] == '/' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// extQsItem – поле списка выбора «Выражение [КАК Псевдоним]» → (выражение, псевдоним; без КАК – "").
func extQsItem(item string) (string, string) {
	s := py.Strip(extQsNoComments(item))
	if m := reExtQsAlias.Match(dcs.Qmask(s)); m != nil {
		return py.Strip(s[:m.End(1)]), s[m.Start(2):m.End(2)]
	}
	return s, ""
}

// extQsOpOf – оператор номер i запроса q; нет – nil.
func extQsOpOf(q *base.Coll, i base.Value, st *base.State) *base.Coll {
	n, ok := dcvInt(i)
	if !ok {
		return nil
	}
	ops := st.R(dcvColl(base.Prop(q, "операторы", nil, st)))
	if d := dcrElems(ops); ops.Partial == 0 && 0 <= n && n < int64(len(d)) {
		c, _ := d[n].(*base.Coll)
		return c
	}
	return nil
}

// extQsAddOp – Операторы.Добавить(Оператор): копия оператора src (часть запроса, разобранного схемой, без правок
// кода) в конец объединения запроса, чьи операторы ops; копию сделать нельзя – nil, false.
func (e *Engine) extQsAddOp(ops *base.Coll, src base.Value, st *base.State) (base.Value, bool) {
	sc, ok := src.(*base.Coll)
	if !ok || sc.Kind != "p:qsop" || st.R(ops).Partial != 0 {
		return nil, false
	}
	target, ok1 := e.dcvQsReg[ops.UID]
	sel := dcvColl(base.Prop(sc, "выбираемыеполя", base.U, st))
	owner, ok2 := e.dcvQsReg[sel.UID]
	if !ok1 || !ok2 {
		return nil, false
	}
	qp := dcrProps(owner.q, st)
	op := dcrProps(sc, st)
	text, ok := dcrGet(qp, "\x00text", base.U).(string)
	if !ok || qp.Has("\x00dirty") || op.Has("\x00dirty") || op.Has("\x00dels") || op.Has("\x00body") {
		return nil, false
	}
	n, _ := dcvInt(owner.i)
	parts := dcs.QsParts(text)
	if !(0 <= n && n < int64(len(parts))) {
		return nil, false
	}
	part := parts[n]
	sb := st.R(sel)
	elems := dcrElems(sb)
	if sb.Partial != 0 || len(elems) != len(part.Items) || len(part.Items) == 0 {
		return nil, false
	}
	for k, x := range elems {
		if o, ok := base.Prop(x, "\x00orig", nil, st).(int64); !ok || o != int64(k) {
			return nil, false
		}
	}
	if w := st.R(dcvColl(base.Prop(sc, "выраженияотборакомпоновкиданных", base.U, st))); w.Partial != 0 ||
		len(dcrElems(w)) > 0 {
		return nil, false
	}
	head := reExtQsAllowed.Sub("", py.Strip(text[part.Span.A:part.Items[0].A]), 0)
	body := text[part.SelectEnd:part.Span.B]
	if mb := dcs.Qmask(body); reExtQsHead.Match(dcs.Qmask(head)) == nil || reExtQsEnd.Search(mb) != nil ||
		reExtQsInto.Search(mb) != nil {
		return nil, false
	}
	rt := e.Rt()
	var exprs []base.Value
	var aliases []string
	for _, it := range part.Items {
		x, al := extQsItem(text[it.A:it.B])
		c := rt.Pobj("qsexpr", nil, false)
		c.B.P().Set("\x00text", base.H(x))
		c.B.P().Set("\x00new", base.H(true))
		exprs = append(exprs, c)
		aliases = append(aliases, al)
	}
	l := st.W(ops).L()
	i := int64(len(l.V))
	list := rt.Plist("qsexpr", exprs, false, false)
	cp := rt.Pobj("qsop", []base.NV{{N: "ВыраженияОтбораКомпоновкиДанных", V: rt.Plist("qsdcw", nil, false, false)},
		{N: "ВыбираемыеПоля", V: list}, {N: "Источники", V: rt.Plist("qssrc", nil, true, false)},
		{N: "Отбор", V: rt.Plist("qsexpr", nil, true, false)}}, false)
	cp.B.P().Set("\x00i", base.H(i))
	cp.B.P().Set("\x00head", base.H(head))
	cp.B.P().Set("\x00body", base.H(body))
	l.V = append(l.V, cp)
	e.dcvQsReg[list.UID] = dcvQsOwner{target.q, i}
	// полей больше, чем колонок, – новые колонки с их псевдонимами (без псевдонима – «ПолеN»)
	cols := dcvColl(base.Prop(target.q, "колонки", nil, st))
	if cb := st.R(cols); cb.Partial == 0 {
		cl := st.W(cols).L()
		for k := len(cl.V); k < len(aliases); k++ {
			al := aliases[k]
			if al == "" {
				al = "Поле" + py.Str(int64(k+1))
			}
			cl.V = append(cl.V, rt.Pobj("qscol", []base.NV{{N: "Псевдоним", V: al}}, false))
		}
	}
	return cp, true
}

// extQsClear – ВыбираемыеПоля.Очистить() у копии оператора (extQsAddOp); у оператора из текста – false (вырезать
// все поля исходного текста вывод не умеет).
func (e *Engine) extQsClear(c *base.Coll, st *base.State) bool {
	owner, has := e.dcvQsReg[c.UID]
	if !has || st.R(c).Partial != 0 {
		return false
	}
	op := extQsOpOf(owner.q, owner.i, st)
	if op == nil || !dcrProps(op, st).Has("\x00body") {
		return false
	}
	st.W(c).L().V = nil
	return true
}

// extQsColFields – Колонка.Поля: выражения колонки в операторах её запроса (по месту колонки), неизвестное –
// частично; колонка не из схемы – неизвестно.
func (e *Engine) extQsColFields(col *base.Coll, st *base.State) base.Value {
	var cols *base.Coll
	var owner dcvQsOwner
	for uid, o := range e.dcvQsReg {
		if o.i != nil {
			continue
		}
		c := dcvColl(base.Prop(o.q, "колонки", nil, st))
		if c.UID != uid {
			continue
		}
		for _, x := range dcrElems(st.R(c)) {
			if base.Is(x, col) {
				cols, owner = c, o
			}
		}
	}
	if cols == nil {
		return base.U
	}
	k := -1
	for i, x := range dcrElems(st.R(cols)) {
		if base.Is(x, col) {
			k = i
		}
	}
	ops := st.R(dcvColl(base.Prop(owner.q, "операторы", nil, st)))
	partial := ops.Partial != 0
	text, _ := dcrGet(dcrProps(owner.q, st), "\x00text", base.U).(string)
	var parts []dcs.QsPart
	var out []base.Value
	for j, op := range dcrElems(ops) {
		lb := st.R(dcvColl(base.Prop(op, "выбираемыеполя", nil, st)))
		d := dcrElems(lb)
		if lb.Partial != 0 || k >= len(d) {
			partial = true
			break
		}
		x := dcvColl(d[k])
		if o, ok := base.Prop(x, "\x00orig", nil, st).(int64); ok && text != "" {
			if parts == nil {
				parts = dcs.QsParts(text)
			}
			if j < len(parts) && o < int64(len(parts[j].Items)) {
				it := parts[j].Items[o]
				expr, _ := extQsItem(text[it.A:it.B])
				if e.extQsExpr == nil {
					e.extQsExpr = map[int64]string{}
				}
				e.extQsExpr[x.UID] = expr
			}
		}
		out = append(out, x)
	}
	list := e.Rt().Plist("qsexpr", out, partial, false)
	if e.extQsCols == nil {
		e.extQsCols = map[int64]extQsColRef{}
	}
	e.extQsCols[list.UID] = extQsColRef{cols, col}
	return list
}

// extQsExprText – текст выражения схемы: добавленного кодом, разобранного Колонка.Поля или строкой; нет – false.
func (e *Engine) extQsExprText(v base.Value, st *base.State) (string, bool) {
	if s, ok := v.(string); ok {
		return s, true
	}
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "p:qsexpr" {
		return "", false
	}
	if s, ok := dcrGet(dcrProps(c, st), "\x00text", base.U).(string); ok {
		return s, true
	}
	s, ok := e.extQsExpr[c.UID]
	return s, ok
}

// extQsColMethod – метод Колонка.Поля (extQsColFields): Установить(НомерОператора, Выражение) у копии оператора –
// выражение на месте колонки; Количество, Получить, Индекс – как у списка; другое – неизвестно (запрос – с правкой,
// которой вывод не знает).
func (e *Engine) extQsColMethod(c *base.Coll, ref extQsColRef, key string, v []base.Value, st *base.State) (base.Value,
	bool) {
	switch key {
	case "количество", "count", "получить", "get", "индекс", "indexof":
		return nil, false
	}
	owner := e.dcvQsReg[ref.cols.UID]
	fail := func() (base.Value, bool) {
		st.W(owner.q).P().Set("\x00dirty", base.H(true))
		return base.U, true
	}
	if (key != "установить" && key != "set") || len(v) < 2 {
		return fail()
	}
	op := extQsOpOf(owner.q, v[0], st)
	text, ok := e.extQsExprText(v[1], st)
	if op == nil || !ok || !dcrProps(op, st).Has("\x00body") {
		return fail()
	}
	cb := st.R(ref.cols)
	k := -1
	for i, x := range dcrElems(cb) {
		if base.Is(x, ref.col) {
			k = i
		}
	}
	sel := dcvColl(base.Prop(op, "выбираемыеполя", nil, st))
	lb := st.R(sel)
	if k < 0 || cb.Partial != 0 || lb.Partial != 0 || k > len(dcrElems(lb)) {
		return fail()
	}
	x := e.Rt().Pobj("qsexpr", nil, false)
	x.B.P().Set("\x00text", base.H(text))
	x.B.P().Set("\x00new", base.H(true))
	l := st.W(sel).L()
	if k == len(l.V) {
		l.V = append(l.V, x)
	} else {
		l.V[k] = x
	}
	return nil, true
}

// extQsUnion – текст запроса rendered (вывод частей из текста) с частями – копиями операторов (extQsAddOp) в
// конце объединения; у запроса есть предложения после объединения (УПОРЯДОЧИТЬ, ИТОГИ ...) или поля копии не по
// колонкам – false.
func (e *Engine) extQsUnion(q *base.Coll, rendered string, st *base.State) (string, bool) {
	ops := dcrElems(st.R(dcvColl(base.Prop(q, "операторы", nil, st))))
	text, _ := dcrGet(dcrProps(q, st), "\x00text", base.U).(string)
	ncols := len(dcrElems(st.R(dcvColl(base.Prop(q, "колонки", nil, st)))))
	var sb strings.Builder
	for _, op := range ops {
		d := dcrProps(dcvColl(op), st)
		head, ok := dcrGet(d, "\x00head", base.U).(string)
		if !ok {
			continue
		}
		body, _ := dcrGet(d, "\x00body", base.U).(string)
		if sb.Len() == 0 {
			parts := dcs.QsParts(text)
			if last := parts[len(parts)-1]; reExtQsEnd.Search(dcs.Qmask(text[last.SelectEnd:last.Span.B])) != nil {
				return "", false
			}
		}
		lb := st.R(dcvColl(base.Prop(op, "выбираемыеполя", nil, st)))
		d2 := dcrElems(lb)
		if lb.Partial != 0 || len(d2) != ncols {
			return "", false
		}
		exprs := make([]string, len(d2))
		for i, x := range d2 {
			s, ok := e.extQsExprText(x, st)
			if !ok {
				return "", false
			}
			exprs[i] = s
		}
		sb.WriteString("\n\nОБЪЕДИНИТЬ ВСЕ\n\n" + head + "\n\t" + strings.Join(exprs, ",\n\t") + body)
	}
	return py.RStrip(rendered) + sb.String(), true
}
