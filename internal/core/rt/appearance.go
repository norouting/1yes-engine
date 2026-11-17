// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/appearance.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// appearanceState – поля раздела appearance, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type appearanceState struct {
	// CaRow – ca_row: ввод пользователя: (табличная часть, текущая строка) – оформление ячейки (CaBlocks); nil – None
	CaRow *CaRow
}

// appearCond – значение условия отбора: (значение, по данным строки, текст условия) Python.
type appearCond struct {
	V    base.Value
	Row  bool
	Text string
}

// appearEff – действие элемента оформления на свойство поля: (действует, значение, текст условия) Python.
type appearEff struct {
	Applies base.Value
	V       base.Value
	Cond    string
}

// appearElems – обход тела коллекции (for x in b.d): элементы списка; у словаря – ключи.
func appearElems(b *base.Body) []base.Value {
	switch d := b.D.(type) {
	case *base.List:
		return d.V
	case *base.Props:
		ks := d.Keys()
		out := make([]base.Value, len(ks))
		for i, k := range ks {
			out[i] = k
		}
		return out
	case *base.VMap:
		return d.Keys()
	}
	return nil
}

// appearHas – key in b.d у словаря свойств.
func appearHas(b *base.Body, key string) bool {
	p := b.P()
	return p != nil && p.Has(key)
}

// appearOut – out[k] итога формы (словарь имя → значение).
func appearOut(out *Dict, k string) *Dict {
	v, _ := out.Get(k)
	d, _ := v.(*Dict)
	return d
}

// appearVar – d.get(k, U) словаря пути (nil – пустой).
func appearVar(d *base.Vars, k string) (base.Value, bool) {
	if d == nil {
		return base.U, false
	}
	v, ok := d.Get(k)
	if !ok {
		return base.U, false
	}
	return v, true
}

// appearHead – v[:n] и хвост «; ещё N» отчёта.
func appearHead(v []string, n int, sep, more string) string {
	s := strings.Join(v[:min(n, len(v))], sep)
	if len(v) > n {
		s += more + strconv.Itoa(len(v)-n)
	}
	return s
}

// appearCa – self.ca: оформление формы (nil – None).
func (e *Engine) appearCa() base.Value {
	if e.Ca == nil {
		return nil
	}
	return e.Ca
}

// Appearance – appearance: Условное оформление по данным формы после открытия – платформа держит его, пока форма
// открыта. Поля вне таблиц: Видимость, Доступность, ТолькоПросмотр, Текст, ОтметкаНезаполненного – в out (как от
// кода); колонки таблиц (платформа оформляет ячейки, а не колонку), условия по данным строки, цвета и шрифты – строки
// отчёта. Условие, которое не вычислить, не решает ничего. → строки отчёта.
func (e *Engine) Appearance(st *base.State, out *Dict, unknown *[]string) []string {
	lst, ok := base.Prop(e.appearCa(), "элементы", nil, st).(*base.Coll)
	if !ok {
		return []string{}
	}
	effects := py.NewDict[Key2, []appearEff]()
	rows := py.NewDict[string, []string]()
	var cols, style, undecided []string
	var items []*base.Coll
	for _, x := range appearElems(st.R(lst)) {
		if c, ok := x.(*base.Coll); ok && c.Kind == "p:caitem" {
			items = append(items, c)
		}
	}
	func() {
		e.InCa = true
		defer func() { e.InCa = false }()
		for _, item := range items {
			e.CaItem(item, st, effects, rows, &cols, &style, &undecided)
		}
	}()
	applied := e.ApplyCa(effects, out, unknown, &undecided)
	report := []string{}
	if len(items) > 0 {
		s := "элементов " + strconv.Itoa(len(items)) + " (в Form.xml – " + strconv.Itoa(len(e.Form.CA)) + ")"
		if st.R(lst).Partial != 0 {
			s += "; дополняют и другие модули – их элементы не учтены"
		}
		report = append(report, s)
	}
	report = append(report, applied...)
	for t, v := range rows.All() {
		report = append(report, "строки «"+t+"» (условие по данным строки – в «как есть» строк нет): "+
			appearHead(v, 8, "; ", "; ещё "))
	}
	if len(cols) > 0 {
		report = append(report, "в таблицах (платформа оформляет ячейки, колонка остаётся): "+
			appearHead(cols, 8, "; ", "; ещё "))
	}
	if len(undecided) > 0 {
		report = append(report, "не вычислено: "+appearHead(undecided, 8, "; ", "; ещё "))
	}
	if len(style) > 0 {
		report = append(report, "цвет, шрифт, формат (у редактора нет такого вида): "+
			appearHead(style, 8, "; ", "; ещё "))
	}
	return report
}

// CaItem – ca_item: Элемент условного оформления по данным формы: что он делает полям (effects) и строки отчёта.
// Входы его отбора – в журнал входов, оформляемые поля – зависящие от них элементы.
func (e *Engine) CaItem(item *base.Coll, st *base.State, effects *py.Dict[Key2, []appearEff],
	rows *py.Dict[string, []string], cols, style, undecided *[]string) {
	if Links.Load() { // links.py: записи журнала – с параметрами оформления
		n0 := len(e.AffLog)
		defer func() {
			if p := recover(); p != nil {
				panic(p)
			}
			e.linksMark(n0, e.linksCa(item))
		}()
	}
	use := base.Truth(base.Prop(item, "использование", base.U, st))
	if use == false {
		return
	}
	d0 := len(e.DepLog)
	cond := e.FilterEval(base.Prop(item, "отбор", base.U, st), st)
	toks := e.CondSeen(d0, cond.V)
	var applies base.Value = base.U
	if cond.V == false {
		applies = false
	} else if cond.V == true && use == true && !appearHas(st.R(item), "\x00maybe") {
		applies = true
	}
	targets := e.CaTargets(item, st)
	params, partial := e.CaParams(item, st)
	if len(targets) > 0 && (params.Len() > 0 || partial) {
		for _, t := range toks.Items() {
			if t.In {
				continue
			}
			for _, k := range targets {
				if k != "*" {
					e.AffLog = append(e.AffLog, Aff{T: t, Key: k})
				}
			}
		}
	}
	if applies == false || len(targets) == 0 || !(params.Len() > 0 || partial) {
		return
	}
	shown := map[string]bool{}
	var shownV = map[string]base.Value{}
	for p, v := range params.All() {
		if slices.Contains(base.CaShown, p) {
			shown[p], shownV[p] = true, v
		}
	}
	var wp []string
	for p, v := range params.All() {
		wp = append(wp, base.CaParamText(p, v))
	}
	what := strings.Join(wp, ", ")
	var nm []string
	for _, t := range targets[:min(6, len(targets))] {
		if t != "*" {
			it, _ := e.Form.Items.Get(t)
			nm = append(nm, "«"+it.Name+"»")
		} else {
			nm = append(nm, "все поля")
		}
	}
	names := strings.Join(nm, ", ")
	if len(targets) > 6 {
		names += " и ещё " + strconv.Itoa(len(targets)-6)
	}
	table := ""
	for _, t := range targets {
		if t != "*" && e.TableOf(t) != "" {
			table = e.TableOf(t)
			break
		}
	}
	if cond.Row || table != "" {
		switch {
		case cond.Row && table != "":
			rows.Set(table, append(rows.SetDefault(table, nil), names+" – "+what+" (если "+cond.Text+")"))
		case table != "":
			*cols = append(*cols, "колонки "+names+" – "+what+" (если "+cond.Text+")")
		default:
			*undecided = append(*undecided, names+" – "+what+": условие по строкам таблицы ("+cond.Text+")")
		}
		return
	}
	for p, v := range params.All() {
		if !slices.Contains(base.CaShown, p) {
			s := names + " – " + base.CaParamText(p, v)
			if applies != true {
				s += " (условие неизвестно)"
			}
			*style = append(*style, s)
		}
	}
	for _, t := range targets {
		for _, p := range base.CaShown {
			if shown[p] || partial {
				var v base.Value = base.U
				if shown[p] {
					v = shownV[p]
				}
				k := Key2{t, p}
				effects.Set(k, append(effects.SetDefault(k, nil), appearEff{applies, v, cond.Text}))
			}
		}
	}
}

// appearFlag – флаг оформления: значение, которое оформление только ставит, и ключ итога.
type appearFlag struct {
	V   bool
	Out string
}

// appearFlags – свойства, которые оформление только выключает (доступность) или только включает.
var appearFlags = map[string]appearFlag{"доступность": {false, "enabled"}, "толькопросмотр": {true, "readonly"},
	"отметканезаполненного": {true, "required"}}

// ApplyCa – apply_ca: Оформление полей вне таблиц: элементы по порядку, последний действующий – главный. Видимость
// оформление только убирает, доступность – только выключает, «только просмотр» и отметку – только включает. «*» –
// все поля формы (пустой список оформляемых полей).
func (e *Engine) ApplyCa(effects *py.Dict[Key2, []appearEff], out *Dict, unknown *[]string,
	undecided *[]string) []string {
	lines := py.NewDict[string, []string]()
	addLine := func(k, s string) { lines.Set(k, append(lines.SetDefault(k, nil), s)) }
	var fields []string
	for k, it := range e.Form.Items.All() {
		if base.CaFields[it.Tag] {
			fields = append(fields, k)
		}
	}
	for tp, seq := range effects.All() {
		t, p := tp[0], tp[1]
		var cur base.Value
		var conds []string
		for _, x := range seq {
			if x.Applies == true {
				cur, conds = x.V, []string{x.Cond}
			} else {
				if cur != nil && e.Rt().Eq1C(cur, x.V) == true {
					cur = x.V
				} else {
					cur = base.U
				}
				conds = append(conds, x.Cond)
			}
		}
		when := strings.Join(conds, " или ")
		flag, isFlag := appearFlags[p]
		cb, isBool := cur.(bool)
		if t == "*" {
			if isFlag && isBool && cb == flag.V && p != "отметканезаполненного" {
				o := appearOut(out, flag.Out)
				for _, key := range fields {
					it, _ := e.Form.Items.Get(key)
					o.Set(it.Name, cur)
				}
				addLine(base.CaParamText(p, cur), "все поля формы, "+strconv.Itoa(len(fields))+" (если "+when+")")
			}
			continue
		}
		it, _ := e.Form.Items.Get(t)
		name := it.Name
		switch {
		case p == "видимость" && isBool && !cb:
			appearOut(out, "visible").Set(name, false)
			appearOut(out, "why").Set(name, "условное оформление скрывает (если "+when+")")
			if i := appearIndex(*unknown, name); i >= 0 {
				*unknown = append((*unknown)[:i], (*unknown)[i+1:]...)
			}
			addLine("скрыто", "«"+name+"» (если "+when+")")
		case p == "видимость" && cur == base.U:
			vis := appearOut(out, "visible")
			if v, _ := vis.Get(name); v != false {
				vis.Delete(name)
				*unknown = append(*unknown, name)
				*undecided = append(*undecided, "«"+name+"» – видимость")
			}
		case isFlag && isBool && cb == flag.V:
			appearOut(out, flag.Out).Set(name, cur)
			addLine(base.CaParamText(p, cur), "«"+name+"»")
		case p == "текст" && appearIsStr(cur):
			appearOut(out, "text").Set(name, cur)
			addLine("текст", "«"+name+"» – «"+cur.(string)+"»")
		case cur == base.U:
			*undecided = append(*undecided, "«"+name+"» – "+base.Get(base.CaParamNames, p, p))
		}
	}
	res := []string{}
	for k, v := range lines.All() {
		res = append(res, k+": "+appearHead(v, 10, ", ", " и ещё "))
	}
	return res
}

// appearIndex – list.index(x) или -1.
func appearIndex(xs []string, x string) int {
	for i, s := range xs {
		if s == x {
			return i
		}
	}
	return -1
}

// appearIsStr – isinstance(v, str).
func appearIsStr(v base.Value) bool {
	_, ok := v.(string)
	return ok
}

// CaBlocks – ca_blocks: Условное оформление не даёт пользователю ввести в поле key (ввод пользователя, can_input):
// элемент оформления этого поля (или всех полей) скрывает его, выключает доступность или ставит «только просмотр» и по
// данным формы – у колонки и по данным текущей строки row: (табличная часть, строка) – действует или неизвестно,
// действует ли (платформа оформляет ячейку, пока форма открыта) → True; такого нет – False. Чтение данных
// оформлением в журнал входов не идёт.
// row nil – None.
func (e *Engine) CaBlocks(key string, st *base.State, row *CaRow) bool {
	lst, ok := base.Prop(e.appearCa(), "элементы", nil, st).(*base.Coll)
	if !ok {
		return false
	}
	inCa, caRow, journal, nd, na := e.InCa, e.CaRow, e.Journal, len(e.DepLog), len(e.AffLog)
	e.InCa, e.CaRow, e.Journal = true, row, JournalOff
	defer func() {
		e.InCa, e.CaRow, e.Journal = inCa, caRow, journal
		if len(e.DepLog) > nd {
			e.DepLog = e.DepLog[:nd]
		}
		if len(e.AffLog) > na {
			e.AffLog = e.AffLog[:na]
		}
	}()
	for _, x := range appearElems(st.R(lst)) {
		item, ok := x.(*base.Coll)
		if !ok || item.Kind != "p:caitem" || base.Truth(base.Prop(item, "использование", base.U, st)) == false {
			continue
		}
		targets := e.CaTargets(item, st)
		if appearIndex(targets, key) < 0 && appearIndex(targets, "*") < 0 {
			continue
		}
		params, partial := e.CaParams(item, st)
		vis, _ := params.Get("видимость")
		en, _ := params.Get("доступность")
		ro, _ := params.Get("толькопросмотр")
		if !(partial || vis == false || en == false || ro == true) {
			continue
		}
		if e.FilterEval(base.Prop(item, "отбор", base.U, st), st).V != false {
			return true
		}
	}
	return false
}

// CaTargets – ca_targets: Оформляемые поля → ключи элементов формы; пустой список – все поля формы ("*"). st – путь
// (оформление формы – общий объект: без пути – его тело).
func (e *Engine) CaTargets(item base.Value, st *base.State) []string {
	lst, ok := base.Prop(base.Prop(item, "поля", base.U, st), "элементы", nil, st).(*base.Coll)
	if !ok {
		return []string{}
	}
	out, b := []string{}, base.Bd(lst, st)
	elems := appearElems(b)
	for _, f := range elems {
		if base.Truth(base.Prop(f, "использование", base.U, st)) == false {
			continue
		}
		name := ""
		switch v := base.Prop(f, "поле", base.U, st).(type) {
		case *base.DcsField:
			name = v.Path
		case string:
			name = v
		}
		if k := py.Lower(name); e.Form.Items.Has(k) {
			out = append(out, k)
		}
	}
	if len(out) > 0 || len(elems) > 0 || b.Partial != 0 {
		return out
	}
	return []string{"*"}
}

// CaParams – ca_params: → ({параметр: значение} включённых параметров оформления, могут ли быть ещё неизвестные).
func (e *Engine) CaParams(item base.Value, st *base.State) (*py.Dict[string, base.Value], bool) {
	out := py.NewDict[string, base.Value]()
	a, ok := base.Prop(item, "оформление", nil, st).(*base.Coll)
	if !ok || base.Bd(a, st).P() == nil {
		return out, true
	}
	b := base.Bd(a, st)
	for k, en := range b.P().All() {
		pv := en.V
		use := base.Truth(base.Prop(pv, "использование", base.U, st))
		if use != false {
			if use == true {
				out.Set(k, base.Prop(pv, "значение", base.U, st))
			} else {
				out.Set(k, base.U)
			}
		}
	}
	return out, b.Partial != 0
}

// TableOf – table_of: Таблица формы, в которой лежит элемент (колонка), или None ("").
func (e *Engine) TableOf(key string) string {
	it, _ := e.Form.Items.Get(key)
	for it != nil && it.Parent != "" {
		it, _ = e.Form.Items.Get(it.Parent)
		if it != nil && it.Tag == "Table" {
			return it.Name
		}
	}
	return ""
}

// FilterEval – filter_eval: ОтборКомпоновкиДанных по данным формы → (Истина | Ложь | U, условие по данным строки,
// текст условия).
func (e *Engine) FilterEval(f base.Value, st *base.State) appearCond {
	lst, ok := base.Prop(f, "элементы", nil, st).(*base.Coll)
	if !ok {
		return appearCond{base.U, false, "?"}
	}
	r := e.GroupEval("and", lst, st, true)
	if r.Text == "" {
		r.Text = "всегда"
	}
	return r
}

// GroupEval – group_eval: группа отбора (И, ИЛИ, НЕ) → значение, по строкам, текст.
func (e *Engine) GroupEval(kind string, lst *base.Coll, st *base.State, top bool) appearCond {
	var vals []base.Value
	var texts []string
	row, b := false, st.R(lst)
	for _, it := range appearElems(b) {
		r, ok := e.FilterItemEval(it, st)
		if !ok {
			continue
		}
		vals = append(vals, r.V)
		row, texts = row || r.Row, append(texts, r.Text)
	}
	nKnown, hasT, hasF := 0, false, false
	for _, v := range vals {
		if x, ok := v.(bool); ok {
			nKnown++
			hasT, hasF = hasT || x, hasF || !x
		}
	}
	whole := nKnown == len(vals) && b.Partial == 0
	var val base.Value = base.U
	if kind == "or" {
		if hasT {
			val = true
		} else if whole {
			val = false
		}
	} else {
		if hasF {
			val = false
		} else if whole {
			val = true
		}
		if kind == "not" {
			if x, ok := val.(bool); ok {
				val = !x
			} else {
				val = base.U
			}
		}
	}
	sep := " и "
	if kind == "or" {
		sep = " или "
	}
	text := strings.Join(texts, sep)
	if b.Partial != 0 {
		text += " и \u2026"
	}
	if kind == "not" {
		text = "не (" + text + ")"
	} else if len(texts) > 1 && !top {
		text = "(" + text + ")"
	}
	return appearCond{val, row && val != false, text}
}

// FilterItemEval – filter_item_eval: Элемент или группа отбора → (значение, по строкам, текст); выключенный
// (Использование = Ложь) – None (false).
func (e *Engine) FilterItemEval(it base.Value, st *base.State) (appearCond, bool) {
	c, ok := it.(*base.Coll)
	if !ok || c.Kind != "p:filteritem" && c.Kind != "p:filtergroup" {
		return appearCond{base.U, false, "?"}, true
	}
	use := base.Truth(base.Prop(c, "использование", base.U, st))
	if use == false {
		return appearCond{}, false
	}
	var r appearCond
	if c.Kind == "p:filtergroup" {
		g := base.Prop(c, "типгруппы", base.U, st)
		sub, ok := base.Prop(c, "элементы", nil, st).(*base.Coll)
		if !ok {
			return appearCond{base.U, false, "?"}, true
		}
		kind := "and"
		if sv, ok := g.(*base.SysVal); ok {
			kind = sv.Name
		}
		r = e.GroupEval(kind, sub, st, false)
	} else {
		l := e.FilterOperand(base.Prop(c, "левоезначение", base.U, st), st)
		rr := e.FilterOperand(base.Prop(c, "правоезначение", base.U, st), st)
		cmp := ""
		if sv, ok := base.Prop(c, "видсравнения", base.U, st).(*base.SysVal); ok && sv.Enum == "видсравнения" {
			cmp = sv.Name
		}
		r.Row = l.Row || rr.Row
		if r.Row || st.R(c).Partial != 0 {
			r.V = base.U
		} else {
			r.V = e.Compare(cmp, l.V, rr.V, st)
		}
		def := cmp
		if def == "" {
			def = "?"
		}
		op := base.Get(base.CmpText, cmp, def)
		if cmp == "filled" || cmp == "notfilled" {
			r.Text = l.Text + " " + op
		} else {
			r.Text = l.Text + " " + op + " " + rr.Text
		}
	}
	if use != true {
		r.V = base.U
	}
	return r, true
}

// FilterOperand – filter_operand: операнд элемента отбора: поле – по данным формы, значение – как есть.
func (e *Engine) FilterOperand(v base.Value, st *base.State) appearCond {
	if f, ok := v.(*base.DcsField); ok {
		val, row := e.DataPath(f.Path, st)
		return appearCond{val, row, f.Path}
	}
	return appearCond{v, false, e.ValueText(v, st)}
}

// DataPath – data_path: Путь к данным формы → (значение, путь по строкам таблицы).
func (e *Engine) DataPath(path string, st *base.State) (base.Value, bool) {
	var parts []string
	for _, x := range strings.Split(path, ".") {
		if x != "" {
			parts = append(parts, x)
		}
	}
	if len(parts) == 0 {
		return base.U, false
	}
	head := py.Lower(parts[0])
	if head == e.Form.Main && e.Form.MainKind != "" {
		if e.Form.MainKind == "list" {
			return base.U, true
		}
		if len(parts) == 1 {
			return base.U, false
		}
		k := base.Get(base.StdAlias, py.Lower(parts[1]), py.Lower(parts[1]))
		if len(parts) == 3 && e.CaRow != nil && e.CaRow.Key == k {
			// оформление ячейки текущей строки (CaBlocks): колонка – значение в строке
			return e.Member(e.CaRow.Row, py.Lower(parts[2]), parts[2], st), false
		}
		v, has := appearVar(st.Obj, k)
		if sp, ok := v.(*base.Sp); ok && sp.Kind == "table" {
			return base.U, len(parts) > 2
		}
		if e.Journal != JournalOff && has {
			e.AttrSeen("obj", k, v)
		}
		if len(parts) == 2 {
			return v, false
		}
		return base.U, false
	}
	a, ok := e.Form.Attrs.Get(head)
	if !ok || a == nil {
		return base.U, false
	}
	for _, t := range a.Types {
		if base.TableTypes[t] {
			return base.U, len(parts) > 1
		}
	}
	var v base.Value = base.U
	if len(parts) == 1 {
		v, _ = appearVar(st.Mod, head)
	}
	if e.Journal != JournalOff && len(parts) == 1 {
		e.AttrSeen("mod", head, v)
	}
	switch v.(type) {
	case *base.Sp, *base.Coll:
		return base.U, false
	}
	return v, false
}

// appearBinop – знак сравнения отбора → операция Binop.
var appearBinop = map[string]string{"less": "<", "lessorequal": "<=", "greater": ">", "greaterorequal": ">="}

// appearNot – not r у известного значения, неизвестное – как есть.
func appearNot(r base.Value) base.Value {
	if b, ok := r.(bool); ok {
		return !b
	}
	return r
}

// Compare – compare: вид сравнения отбора над значениями → Истина | Ложь | U.
func (e *Engine) Compare(cmp string, a, b base.Value, st *base.State) base.Value {
	switch cmp {
	case "equal", "notequal":
		r := e.Rt().Eq1C(a, b)
		if cmp == "equal" {
			return r
		}
		return appearNot(r)
	case "less", "lessorequal", "greater", "greaterorequal":
		return base.Truth(e.Binop(appearBinop[cmp], a, b))
	case "filled", "notfilled":
		r := e.Rt().Filled(a, st)
		if cmp == "filled" {
			return r
		}
		return appearNot(r)
	case "inlist", "notinlist", "inlistbyhierarchy", "inhierarchy":
		values, partial := e.ListValues(b, st)
		var r base.Value = false
		for _, x := range values {
			eq := e.Rt().Eq1C(a, x)
			if eq == true {
				r = true
				break
			}
			if eq != false {
				r = base.U
			}
		}
		if r == false && (partial || cmp == "inlistbyhierarchy" || cmp == "inhierarchy") {
			r = base.U // в иерархии – ещё и подчинённые, их не знаем
		}
		if cmp != "notinlist" {
			return r
		}
		return appearNot(r)
	case "contains", "notcontains", "beginswith", "notbeginswith":
		x, ok1 := a.(string)
		y, ok2 := b.(string)
		if !ok1 || !ok2 {
			return base.U
		}
		var r bool
		if strings.HasSuffix(cmp, "contains") {
			r = strings.Contains(x, y)
		} else {
			r = strings.HasPrefix(x, y)
		}
		if strings.HasPrefix(cmp, "not") {
			return !r
		}
		return r
	}
	return base.U
}

// ListValues – list_values: значения правой части «в списке»: массив, список значений или одно значение;
// и может ли быть ещё.
func (e *Engine) ListValues(v base.Value, st *base.State) ([]base.Value, bool) {
	if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray" || c.Kind == "p:list:vl") {
		if st == nil {
			py.Throw("AttributeError", "'NoneType' object has no attribute 'r'")
		}
		b := st.R(c)
		elems := appearElems(b)
		if c.Kind == "p:list:vl" {
			out := make([]base.Value, len(elems))
			for i, x := range elems {
				out[i] = base.Prop(x, "значение", base.U, st)
			}
			return out, b.Partial != 0
		}
		return append([]base.Value(nil), elems...), b.Partial != 0
	}
	return []base.Value{v}, false
}

// ValueText – value_text: Значение в тексте условия для отчёта (коллекция – в пути st).
// st nil – None.
func (e *Engine) ValueText(v base.Value, st *base.State) string {
	switch x := v.(type) {
	case nil:
		return "Неопределено"
	case bool:
		if x {
			return "Истина"
		}
		return "Ложь"
	case string:
		return "«" + x + "»"
	}
	if base.Num(v) {
		return py.Str(base.Plain(v))
	}
	switch x := v.(type) {
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return "пустая дата"
		}
		return py.Slice(x.S, 6, 8) + "." + py.Slice(x.S, 4, 6) + "." + py.Slice(x.S, 0, 4)
	case *base.Ref:
		if x.Kind == "empty" {
			return "пустая ссылка"
		}
		if x.Kind == "enum" || x.Kind == "predef" {
			if s, ok := e.Pretty[Key2{x.Type, x.Name}]; ok {
				return s
			}
			return x.Name
		}
		if s, ok := x.Pres.(string); ok && s != "" {
			return s
		}
		return "?"
	case *base.Uid:
		if x.V == base.ZeroUid.V {
			return "пустой идентификатор"
		}
		if py.Len(x.V) == 36 {
			return x.V
		}
		return "?"
	case *base.Coll:
		if x.Kind == "array" || x.Kind == "farray" || x.Kind == "p:list:vl" {
			vals, partial := e.ListValues(v, st)
			var ts []string
			for _, y := range vals[:min(6, len(vals))] {
				ts = append(ts, e.ValueText(y, st))
			}
			s := "(" + strings.Join(ts, ", ")
			if partial || len(vals) > 6 {
				s += ", \u2026"
			}
			return s + ")"
		}
	}
	return "?"
}
