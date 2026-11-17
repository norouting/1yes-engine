// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/queries.py: примерные записи регистров (q_reg_rows, reg_qual, reg_default, q_info_rows)
package rt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qKeyText – ключ _q_key текстом (сравнимые ключи – Go-синтаксис значения: разные ключи – разные тексты).
func qKeyText(k any) string { return fmt.Sprintf("%#v", k) }

// qRegKey – ключ reg_recs: кортеж ключей _q_key текстом; неизвестное (свой object() у Python) – новый ключ.
func (e *Engine) qRegKey(keys ...any) string {
	var sb strings.Builder
	for _, k := range keys {
		if qKeyUnknown(k) {
			e.qUniq++
			return "\x00?" + strconv.Itoa(e.qUniq)
		}
		sb.WriteString(qKeyText(k))
		sb.WriteByte(0)
	}
	return sb.String()
}

// qRegNo – regs.setdefault(key, len(regs) + 1): номер записи регистра примера.
func (e *Engine) qRegNo(reg string, keys ...any) int {
	regs := e.RegRecs[reg]
	if regs == nil {
		regs = map[string]int{}
		e.RegRecs[reg] = regs
	}
	k := e.qRegKey(keys...)
	if n, ok := regs[k]; ok {
		return n
	}
	regs[k] = len(regs) + 1
	return regs[k]
}

// qSessionDay – self.session_date or Date(self.samples().date(1).strftime("%Y%m%d") + "000000").
func (e *Engine) qSessionDay() *base.Date {
	if e.SessionDate != nil {
		return e.SessionDate
	}
	return &base.Date{S: base.DateOf(e.qSamples().Date(1)).S[:8] + "000000"}
}

// qMoney – a.get("fraction") == 2: денежный ресурс.
func qMoney(a *meta.Attr) bool { return a.Fraction != nil && *a.Fraction == 2 }

// qResNumber – _norm(self.samples().number(...)): число примера ресурса n регистра m записи k.
func (e *Engine) qResNumber(m *meta.Meta, n string, a *meta.Attr, k int) base.Value {
	if qMoney(a) {
		return e.qNumber(m.Name, int64(k), "ЧДЦ=2")
	}
	return e.qNumber(m.Name+"."+n, int64(k), "")
}

// qSynOr – a.get("synonym") or humanize(n).
func qSynOr(a *meta.Attr, n string) string {
	if a != nil && a.Synonym != "" {
		return a.Synonym
	}
	return source.Humanize(n)
}

// qQual – подпись записи в мастере: ((поле, значение словами), ...) – в src_read индексом 4 ([][2]string, пустой – ()).
func qQual(pairs [][2]string) [][2]string {
	return append([][2]string{}, pairs...)
}

// qRegRows – q_reg_rows: пример мастера (запрос про пример): примерные записи регистра накопления – его таблицы или
// виртуальной таблицы (Обороты, Остатки, ОстаткиИОбороты), источника s части part запроса по строкам, – согласованные
// с отборами: условием в параметрах виртуальной таблицы, условиями ГДЕ части по этому источнику и отбором компоновки
// по полям расширения запроса (q_ext). Запись – сочетание значений измерений и даты (не больше REG_MAX). Ресурсы –
// числа примера; их читает источник (src_read). → ([(колонка, имя)], [строка]) | nil – не регистр накопления;
// условие не решить – _NotKnown.
func (e *Engine) qRegRows(s QSrc, params *py.Dict[string, base.Value], st *base.State, part QPart) *qRows {
	kind, name, vt := s.Meta.Kind, s.Meta.Name, s.Meta.Sub
	var m *meta.Meta
	if kind == "AccumulationRegister" {
		m = e.qOf(kind, name)
	}
	vtk, ok := base.RegVt.Get(py.Lower(vt))
	if m == nil || !ok || s.Meta.Args && s.Params == nil {
		return nil
	}
	slots, _ := base.RegSlots.Get(vtk)
	if len(s.Params) > len(slots) {
		return nil
	}
	arg := map[string]base.Value{}
	for i, sl := range slots {
		if i < len(s.Params) {
			arg[sl] = s.Params[i]
		}
	}
	type na struct {
		n string
		a *meta.Attr
	}
	var dims, res, props []na
	for n, a := range m.Attrs.All() {
		switch a.Role {
		case "Dimension":
			dims = append(dims, na{n, a})
		case "Resource":
			res = append(res, na{n, a})
		case "Attribute":
			props = append(props, na{n, a}) // реквизиты: одно значение
		}
	}
	dimset := map[string]bool{}
	for _, x := range dims {
		dimset[py.Lower(x.n)] = true
	}
	for _, x := range props {
		dimset[py.Lower(x.n)] = true
	}
	withPer := func(f string) bool { return f != "" && (dimset[f] || f == "период") }
	alias := s.Alias
	empty := py.NewDict[string, any]()
	eval := func(x base.Value) base.Value { return e.qEval(x.(base.Tuple), empty, nil, params, st, nil) }
	ev := func(x base.Value) base.Value {
		v := eval(x)
		if v == base.U {
			panic(&base.NotKnown{})
		}
		return v
	}
	fld := func(x base.Value) string {
		if t, ok := x.(base.Tuple); ok && len(t) > 0 && t[0] == "path" {
			if p := t[1].(base.Tuple); len(p) == 1 {
				return py.Lower(p[0].(string))
			}
		}
		return ""
	}
	when := func(x base.Value) *base.Date {
		if x == nil {
			return nil
		}
		if d, ok := ev(x).(*base.Date); ok && d.S != base.EmptyDate.S {
			return d
		}
		return nil
	}
	start, end := when(arg["start"]), when(arg["end"])
	var own []base.Tuple
	single := len(part.From) == 1
	for _, c := range base.QConj(part.Where) {
		if z := base.QStrip(c, alias, single); z != nil {
			own = append(own, z.(base.Tuple))
		}
	}
	prov := py.NewDict[string, []base.Value]()  // поле → значения записей (из отборов)
	rng := py.NewDict[string, *[2]base.Value]() // поле → [начало, конец] диапазона из отборов (МЕЖДУ, >= и <=)
	exact := map[string]bool{}                  // поля с отбором «=»
	var cond base.Tuple
	if c, ok := arg["cond"].(base.Tuple); ok {
		cond = c
	}
	for _, c := range append(slices.Clone(base.QConj(cond)), own...) {
		op, _ := c[1].(string)
		switch {
		case c[0] == "cmp" && (op == "=" || op == ">=" || op == "<=") && withPer(fld(c[2])):
			f, v := fld(c[2]), eval(c[3])
			if op == "=" || !prov.Has(f) {
				if v == base.U {
					panic(&base.NotKnown{})
				}
				prov.Set(f, []base.Value{v})
			}
			if op == "=" {
				exact[f] = true
			} else {
				r, ok := rng.Get(f)
				if !ok {
					r = &[2]base.Value{}
					rng.Set(f, r)
				}
				if op == "<=" {
					r[1] = v
				} else {
					r[0] = v
				}
			}
		case c[0] == "cmp" && op == "=" && withPer(fld(c[3])):
			prov.Set(fld(c[3]), []base.Value{ev(c[2])})
			exact[fld(c[3])] = true
		case c[0] == "in" && !c[3].(bool) && dimset[fld(c[1])]:
			var vals []base.Value
			for _, it := range c[2].(base.Tuple) {
				v := ev(it)
				if cc, ok := v.(*base.Coll); ok {
					vals = append(vals, e.QList(cc, st)...)
				} else {
					vals = append(vals, v)
				}
			}
			if slices.Contains(vals, base.Value(base.U)) {
				panic(&base.NotKnown{})
			}
			prov.Set(fld(c[1]), vals)
		case c[0] == "between" && !c[4].(bool) && withPer(fld(c[1])):
			lo := ev(c[2])
			if lo != base.NULL {
				prov.Set(fld(c[1]), []base.Value{lo})
			} else {
				prov.Set(fld(c[1]), []base.Value{ev(c[3])})
			}
			rng.Set(fld(c[1]), &[2]base.Value{lo, eval(c[3])})
		case c[0] == "dcx":
			// отбор компоновки по полю расширения запроса, который платформа положила в ГДЕ этой части (q_ext_where):
			// у Python – только при выражении строкой, а оно – разбор (ветвь не срабатывает)
			if x1, isStr := c[1].(string); isStr && (c[2] == "equal" || c[2] == "inlist" ||
				c[2] == "inlistbyhierarchy" || c[2] == "inhierarchy") {
				bits := strings.Split(x1, ".")
				f := ""
				if len(bits) == 2 && py.Lower(bits[0]) == alias {
					f = bits[1]
				} else if len(bits) == 1 {
					f = bits[0]
				}
				f = py.Lower(f)
				vals := []base.Value{c[3]}
				if cc, ok := c[3].(*base.Coll); ok {
					vals = e.QList(cc, st)
				}
				if dimset[f] && len(vals) > 0 && vals[0] != base.U && !prov.Has(f) {
					prov.Set(f, vals[:1])
				}
			}
		}
	}
	type extF struct {
		f, cmp string
		right  base.Value
	}
	var ext []extF
	for a, x := range e.QExt.All() {
		t := x.(base.Tuple) // (выражение, вид сравнения, значение)
		f := py.Lower(t[0].(string))
		if !dimset[f] {
			continue
		}
		if e.QExtUsed == nil {
			e.QExtUsed = NewSet[string]()
		}
		e.QExtUsed.Add(a)
		cmp := t[1].(string)
		ext = append(ext, extF{f, cmp, t[2]})
		if !prov.Has(f) && cmp == "equal" {
			prov.Set(f, []base.Value{t[2]})
		} else if !prov.Has(f) && (cmp == "inlist" || cmp == "inlistbyhierarchy" || cmp == "inhierarchy") {
			vals := []base.Value{t[2]}
			if cc, ok := t[2].(*base.Coll); ok {
				vals = e.QList(cc, st)
			}
			if len(vals) > 0 && vals[0] != base.U {
				prov.Set(f, vals[:1])
			}
		}
	}
	// требования отбора компоновки к полям расширения этого запроса в любой ветке отбора (q_ext_hint): запись примера
	// – такая, какую ищет отбор
	for expr, x := range e.QExtHint.All() {
		vals, _ := x.([]base.Value)
		bits := strings.Split(expr, ".")
		f := ""
		if len(bits) == 2 && bits[0] == alias {
			f = bits[1]
		} else if len(bits) == 1 {
			f = bits[0]
		}
		if dimset[f] && !prov.Has(f) && len(vals) > 0 {
			prov.Set(f, vals[:1])
		}
	}
	// отбор по дате диапазоном – записи равномерно по дням диапазона
	for f, r := range rng.All() {
		if lo, ok := r[0].(*base.Date); ok && !exact[f] && lo.S != base.EmptyDate.S {
			prov.Set(f, qDates(base.DaySpread(lo, r[1], 0)))
		}
	}
	// даты записей: начало и конец виртуальной таблицы, иначе отбор по «Периоду» или первому полю-дате (pf: у записи
	// – дата этого поля), иначе дата сеанса
	pf := ""
	for _, f := range append([]string{"период"}, prov.Keys()...) {
		if vs, _ := prov.Get(f); len(vs) > 0 {
			if d, ok := vs[0].(*base.Date); ok && d.S != base.EmptyDate.S {
				pf = f
				break
			}
		}
	}
	var periods []base.Value
	switch {
	case start != nil:
		var hi base.Value // конца нет – None, а не пустой указатель
		if end != nil {
			hi = end
		}
		periods, pf = qDates(base.DaySpread(start, hi, 0)), ""
	case end != nil:
		periods, pf = []base.Value{end}, ""
	case pf != "":
		periods, _ = prov.Get(pf)
	default:
		periods = []base.Value{e.qSessionDay()}
	}
	period := periods[0]
	lists := make([][]base.Value, 0, len(dims)+1)
	low := make([]string, len(dims))
	for i, x := range dims {
		low[i] = py.Lower(x.n)
		if vs, ok := prov.Get(low[i]); ok {
			lists = append(lists, vs)
		} else {
			lists = append(lists, []base.Value{e.regDefault(m, x.n, x.a, period)})
		}
	}
	per, hasPer := base.PerUnits.Get(fld(arg["per"]))
	tied := slices.Contains(low, pf) // дата записи – значение её измерения (ПериодПланирования): дат – столько же
	var cols [][2]string
	for _, x := range dims {
		cols = append(cols, [2]string{py.Lower(x.n), x.n})
	}
	if vtk == "table" {
		for _, x := range props {
			cols = append(cols, [2]string{py.Lower(x.n), x.n})
		}
	}
	if vtk != "bal" {
		cols = append(cols, [2]string{"период", "Период"})
		for _, f := range base.PerFields {
			cols = append(cols, [2]string{py.Lower(f[0]), f[0]})
		}
		cols = append(cols, [2]string{"регистратор", "Регистратор"}, [2]string{"номерстроки", "НомерСтроки"})
	}
	if vtk == "table" {
		cols = append(cols, [2]string{"активность", "Активность"})
	}
	sufs, _ := base.RegRes.Get(vtk)
	for _, x := range res {
		for _, suf := range sufs {
			cols = append(cols, [2]string{py.Lower(x.n + suf[0]), x.n + suf[0]})
		}
	}
	reg := py.Lower(m.Name)
	if tied {
		lists = append(lists, []base.Value{nil})
	} else {
		lists = append(lists, periods)
	}
	var rows []*base.LazyRow
	qProduct(lists, base.RegMax, func(all []base.Value) {
		combo := all[:len(all)-1]
		var period base.Value
		if tied {
			period = all[slices.Index(low, pf)]
		} else {
			period = all[len(all)-1]
		}
		pdt := base.Pydt(period.(*base.Date))
		keys := make([]any, 0, len(combo)+1)
		for _, v := range combo {
			keys = append(keys, base.QKey(v))
		}
		k := e.qRegNoTuple(reg, keys, base.QKey(period))
		row := base.NewLazyRow()
		for i, x := range dims {
			row.D.Set(py.Lower(x.n), combo[i])
		}
		for _, x := range props {
			l := py.Lower(x.n)
			switch vs, inProv := prov.Get(l); {
			case l == pf:
				row.D.Set(l, period)
			case inProv:
				row.D.Set(l, vs[0])
			default:
				row.D.Set(l, e.regDefault(m, x.n, x.a, period))
			}
		}
		if vtk != "bal" {
			if hasPer {
				row.D.Set("период", base.DateOf(base.QBound(per, pdt, false)))
			} else {
				row.D.Set("период", period)
			}
			for _, f := range base.PerFields {
				row.D.Set(py.Lower(f[0]), base.DateOf(base.QBound(f[1], pdt, false)))
			}
			row.D.Set("регистратор", base.U)
			row.D.Set("номерстроки", int64(1))
		}
		if vtk == "table" {
			row.D.Set("активность", true) // запись примера – активное движение
		}
		// подпись записи в мастере: сначала измерения из отборов (статья, период), потом остальные
		var pairs [][2]string
		for i, x := range dims {
			pairs = append(pairs, [2]string{x.n, e.regQual(combo[i])})
		}
		if !tied && len(periods) > 1 {
			pairs = append(pairs, [2]string{"Период", e.regQual(period)}) // записи с разными датами – разные в мастере
		}
		var kept [][2]string
		for _, p := range pairs {
			if p[1] != "" {
				kept = append(kept, p)
			}
		}
		slices.SortStableFunc(kept, func(a, b [2]string) int {
			x, y := !prov.Has(py.Lower(a[0])), !prov.Has(py.Lower(b[0]))
			switch {
			case x == y:
				return 0
			case !x:
				return -1
			}
			return 1
		})
		qual := qQual(kept)
		for _, x := range res {
			n, a := x.n, x.a
			val := func() base.Value {
				// денежные ресурсы записи (сумма упр., регл., в валюте) – одна сумма: валюты примера совпадают
				num := e.qResNumber(m, n, a, k)
				types := a.Types
				if len(types) == 0 {
					types = []string{"xs:decimal"}
				}
				return e.SrcRead(base.Tuple{kind, m.Name, nil, n, qual}, types, k, qSynOr(a, n),
					Key2{"#", strconv.Itoa(k)}, num)
			}
			for _, suf := range sufs {
				if suf[1] == "v" {
					row.Lazy.Set(py.Lower(n+suf[0]), val)
				} else {
					row.Lazy.Set(py.Lower(n+suf[0]), func() base.Value { return int64(0) })
				}
			}
		}
		rows = append(rows, row)
	})
	colset := map[string]bool{}
	for _, c := range cols {
		colset[c[0]] = true
	}
	scope := []base.QScope{{Alias: alias, Cols: colset}}
	out := &qRows{Cols: cols, Rows: []any{}}
	for _, row := range rows {
		if arg["cond"] != nil {
			en := py.NewDict[string, any]()
			en.Set(alias, row)
			if !e.qTrue(arg["cond"].(base.Tuple), en, scope, params, st, nil) {
				continue
			}
		}
		hit := make([]base.Value, len(ext))
		for i, x := range ext {
			hit[i] = e.DcxCmp(row.Get(x.f, nil), x.cmp, x.right, st)
		}
		if slices.Contains(hit, base.Value(base.U)) {
			panic(&base.NotKnown{})
		}
		if !slices.ContainsFunc(hit, func(h base.Value) bool { return !qIsBool(h, true) }) {
			out.Rows = append(out.Rows, row)
			if e.Pressing {
				// формирование отчёта: записи регистра – данные отчёта, ссылки из них – тоже: запросы с ними про
				// пример
				for _, v := range row.D.Values() {
					if r, ok := v.(*base.Ref); ok && r.Kind == "sample" {
						e.RecVals.Add(qRefKey(r))
					}
				}
			}
		}
	}
	return out
}

// qRegNoTuple – regs.setdefault((tuple(ключи), ключ периода)[+ (ключ регистратора,)], len(regs) + 1).
func (e *Engine) qRegNoTuple(reg string, keys []any, rest ...any) int {
	// кортеж ключей – отдельным уровнем: ((k1, k2), kp) и (k1, k2, kp) у Python – разные ключи
	all := []any{qTupleKey{len(keys)}}
	all = append(all, keys...)
	all = append(all, rest...)
	return e.qRegNo(reg, all...)
}

// qTupleKey – граница вложенного кортежа в ключе reg_recs.
type qTupleKey struct{ n int }

// qDates – []*base.Date → []base.Value.
func qDates(ds []*base.Date) []base.Value {
	out := make([]base.Value, len(ds))
	for i, d := range ds {
		out[i] = d
	}
	return out
}

// regQual – reg_qual: значение измерения примерной записи регистра для её подписи в мастере («запись «...»»): у
// перечисления – имя (синоним – у мастера), у ссылки – представление, дата – ДД.ММ.ГГГГ; пустое – "".
func (e *Engine) regQual(v base.Value) string {
	r, isRef := v.(*base.Ref)
	if v == nil || v == base.NULL || v == base.U || v == "" || qIsBool(v, false) || isRef && r.Kind == "empty" {
		return ""
	}
	if isRef && r.Kind == "enum" {
		// имя, как в коде (список значений перечисления – без обращения к сервису), иначе представление
		if p := e.Pretty[qRefKey(r)]; p != "" {
			return p
		}
		if p, ok := r.Pres.(string); ok {
			return p
		}
		return r.Name
	}
	if d, ok := v.(*base.Date); ok {
		if d.S == base.EmptyDate.S {
			return ""
		}
		return d.S[6:8] + "." + d.S[4:6] + "." + d.S[:4]
	}
	if base.Num(v) {
		return ""
	}
	if isRef && r.Kind == "sample" {
		if name := e.SetName(r.Type, r.Name); name != "" {
			return name
		}
	}
	return e.ValueText(v, nil)
}

// qReRefType – re.match(r"cfg:\w+Ref\.", x).
var qReRefType = pyre.MustCompile(`cfg:\w+Ref\.`, 0)

// regDefault – reg_default: значение поля примерной записи регистра без отбора (измерение, реквизит, ресурс не
// числом): пример №1 по типу; составной тип ссылок – первый из допустимых; характеристика – Неопределено, дата –
// период записи.
func (e *Engine) regDefault(m *meta.Meta, n string, a *meta.Attr, period base.Value) base.Value {
	ts := a.Types
	if len(ts) > 1 && !slices.ContainsFunc(ts, func(x string) bool { return qReRefType.Match(x) == nil }) {
		ts = ts[:1]
	}
	t := ""
	if len(ts) == 1 {
		t = ts[0]
	}
	if t == "" || strings.HasPrefix(t, "cfg:Characteristic.") {
		return nil
	}
	if strings.HasPrefix(t, "xs:") {
		switch t {
		case "xs:dateTime":
			return period
		case "xs:boolean":
			return false
		case "xs:decimal":
			return int64(0)
		case "xs:string":
			return ""
		}
		return nil
	}
	title := a.Synonym
	if title == "" {
		title = n
	}
	return e.SampleValue(ts, 1, m.Name+"."+n, title)
}

// qInfoRows – q_info_rows: пример мастера (запрос про пример): записи основной таблицы регистра сведений, которые ищет
// часть запроса, соединяющая его с известными строками, – по привязке, как у таблицы объекта (q_anchors): измерения и
// реквизиты – значения условий «=» и «В», без привязки – пример №1 по типу (reg_default); период – из условий «=»,
// «<=», «<», «>=» с полем другого источника или параметром, начало периода по периодичности регистра, без условий –
// дата сеанса; у регистра, подчинённого регистратору, – записи регистратора, которого ищет условие (иначе
// неизвестен). Ресурсы – числа примера, другого типа – пример по типу (src_read). Регистр, в который код записал в
// этом прогоне, – прежним путём; кеш, который код пишет сам (derived), – пуст. → ([(колонка, имя)], [строка]) | nil.
func (e *Engine) qInfoRows(s QSrc, params *py.Dict[string, base.Value], st *base.State, part QPart,
	views [][]qEnv) *qRows {
	kind, name := s.Meta.Kind, s.Meta.Name
	m := e.qOf(kind, name)
	if m == nil || s.Meta.Sub != "" || s.Meta.Args {
		return nil
	}
	reg := py.Lower(m.Name)
	if e.RegRows != nil && e.RegRows.Has(reg) {
		return nil
	}
	e.RegFirst.Add(reg) // прочитан до записи: по нему canvas узнаёт кеш, который код пишет сам
	type na struct {
		n string
		a *meta.Attr
	}
	var dims, rest []na
	for n, a := range m.Attrs.All() {
		switch a.Role {
		case "Dimension":
			dims = append(dims, na{n, a})
		case "Resource", "Attribute":
			rest = append(rest, na{n, a})
		}
	}
	unit, hasUnit := base.IrUnits.Get(py.Lower(m.Periodicity))
	sub := py.Lower(m.WriteMode) == "recordersubordinate"
	cols := qInfoCols(m)
	if e.Derived.Has(reg) {
		return &qRows{cols, []any{}}
	}
	alias := s.Alias
	single := len(base.QFlat(part.From)) == 1
	anchors := e.qAnchors(s, part, params, st, views)
	bound := func(f string) []base.Value {
		var out []base.Value
		if a, ok := anchors.Get(f); ok {
			for _, v := range a.vals {
				if v != base.Blank {
					out = append(out, v)
				}
			}
		}
		return out
	}
	periods := []base.Value{nil}
	if hasUnit {
		type cand struct {
			op string
			v  base.Value
		}
		var cands []cand
		for _, v := range bound("период") {
			cands = append(cands, cand{"=", v})
		}
		for _, c := range e.qConds(part) {
			op, _ := c[1].(string)
			flip, ok := base.QFlip.Get(op)
			if c[0] != "cmp" || !ok {
				continue
			}
			for _, x := range [][3]base.Value{{c[2], c[3], op}, {c[3], c[2], flip}} {
				f, _ := base.QField(x[0], alias, single)
				if x[2] != ">" && f == "период" && !base.QPaths(x[1])[alias] {
					got, _ := e.qFreeVals(x[1], alias, part, params, st, views)
					for _, v := range got {
						cands = append(cands, cand{x[2].(string), v})
					}
				}
			}
		}
		periods = nil
		seen := map[string]bool{}
		for _, c := range cands {
			d, ok := c.v.(*base.Date)
			if !ok || d.S == base.EmptyDate.S {
				continue
			}
			x := base.Pydt(d)
			if c.op == "<" {
				x = x.AddSeconds(-1)
			}
			p := base.QBound(unit, x, false)
			if c.op == ">=" && base.DateOf(p).S < base.DateOf(x).S {
				p = base.QBound(unit, x, true).AddSeconds(1) // начало следующего периода
			}
			if dp := base.DateOf(p); !seen[dp.S] {
				seen[dp.S] = true
				periods = append(periods, dp)
			}
		}
		if len(periods) == 0 {
			periods = []base.Value{base.DateOf(base.QBound(unit, base.Pydt(e.qSessionDay()), false))}
		}
	}
	lists := make([][]base.Value, 0, len(dims)+2)
	for _, x := range dims {
		if b := bound(py.Lower(x.n)); len(b) > 0 {
			lists = append(lists, b)
		} else {
			lists = append(lists, []base.Value{e.regDefault(m, x.n, x.a, periods[0])})
		}
	}
	// подчинённый регистратору: записи регистратора, которого ищет соединение (документ примера), иначе неизвестно
	recorders := []base.Value{nil}
	if sub {
		recorders = nil
		for _, v := range bound("регистратор") {
			if _, ok := v.(*base.Ref); ok {
				recorders = append(recorders, v)
			}
		}
		if len(recorders) == 0 {
			recorders = []base.Value{base.U}
		}
	}
	lists = append(lists, recorders, periods)
	regKey := "сведения." + reg
	out := &qRows{Cols: cols, Rows: []any{}}
	qProduct(lists, base.RegMax, func(combo []base.Value) {
		dv, rec, per := combo[:len(combo)-2], combo[len(combo)-2], combo[len(combo)-1]
		keys := make([]any, 0, len(dv))
		for _, v := range dv {
			keys = append(keys, base.QKey(v))
		}
		restKeys := []any{base.QKey(per)}
		if rec != base.U && rec != nil {
			restKeys = append(restKeys, base.QKey(rec))
		}
		k := e.qRegNoTuple(regKey, keys, restKeys...)
		row := base.NewLazyRow()
		if hasUnit {
			row.D.Set("период", per)
		}
		if sub {
			row.D.Set("регистратор", rec)
			row.D.Set("номерстроки", int64(1))
			row.D.Set("активность", true)
		}
		for i, x := range dims {
			row.D.Set(py.Lower(x.n), dv[i])
		}
		// подпись записи в мастере: период и измерения
		var pairs [][2]string
		if hasUnit {
			pairs = append(pairs, [2]string{"Период", e.regQual(per)})
		}
		for i, x := range dims {
			pairs = append(pairs, [2]string{x.n, e.regQual(dv[i])})
		}
		var kept [][2]string
		for _, p := range pairs {
			if p[1] != "" {
				kept = append(kept, p)
			}
		}
		qual := qQual(kept)
		for _, x := range rest {
			n, a := x.n, x.a
			if got := bound(py.Lower(n)); len(got) > 0 {
				row.D.Set(py.Lower(n), got[0])
				continue
			}
			row.Lazy.Set(py.Lower(n), func() base.Value {
				ts := a.Types
				if len(ts) == 0 {
					ts = []string{"xs:decimal"}
				}
				var num base.Value
				if len(ts) == 1 && ts[0] == "xs:decimal" {
					num = e.qResNumber(m, n, a, k)
				} else {
					num = e.regDefault(m, n, a, per)
				}
				return e.SrcRead(base.Tuple{kind, m.Name, nil, n, qual}, ts, k, qSynOr(a, n),
					Key2{"#", strconv.Itoa(k)}, num)
			})
		}
		out.Rows = append(out.Rows, row)
	})
	return out
}
