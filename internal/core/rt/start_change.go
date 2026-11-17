// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/start.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- изменение полей пользователем ----------

// startDataPath – (it["xml"].get("DataPath") or "").
func startDataPath(it *base.FormItem) string { return startXML(it, "DataPath") }

// startObjKey – путь «Объект.Имя» → имя в нижнем регистре без «объект.»/«object.» (removeprefix по очереди).
func startObjKey(path string) string {
	k := py.Lower(py.Strip(path))
	for _, p := range []string{"объект.", "object."} {
		k = strings.TrimPrefix(k, p)
	}
	return k
}

// startHeadName – (DataPath or "").lower().partition("."): (голова, остаток).
func startHeadName(it *base.FormItem) (string, string) {
	head, name, _ := strings.Cut(py.Lower(startDataPath(it)), ".")
	return head, name
}

// startIsObj – head in ("объект", "object").
func startIsObj(head string) bool { return head == "объект" || head == "object" }

// startTable – isinstance(value, (dict, list)).
func startTable(v any) bool {
	switch v.(type) {
	case *Dict, []any:
		return true
	}
	return false
}

// ChangeField – change_field: Сценарий: пользователь меняет поле формы. Поле – элемент по имени или по пути к данным
// («Объект.Имя», реквизит формы); значение – как данные сценария (apply_data), затем ПриИзменении элемента, как при
// вводе в форме (этап журнала «ПриИзменении: Элемент»). Элемента с таким полем нет – только значение и заметка. →
// путь после изменения.
func (e *Engine) ChangeField(st *base.State, key string, value any) *base.State {
	k := startObjKey(key)
	if startTable(value) {
		if ts, ok := e.TsOf(k); ok {
			return e.ChangeRow(st, ts, value, false)
		}
		if ft, ok := e.FormTableOf(k); ok {
			return e.ChangeRow(st, ft, value, true)
		}
	}
	ik, hasIk := "", false
	if it, ok := e.Form.Items.Get(k); ok && startDataPath(it) != "" {
		ik, hasIk = k, true
	} else {
		for n, it := range e.Form.Items.All() {
			dp := py.Lower(startDataPath(it))
			if dp == k || dp == "объект."+k || dp == "object."+k {
				ik, hasIk = n, true
				break
			}
		}
	}
	var it *base.FormItem
	if hasIk && ik != "" {
		it, _ = e.Form.Items.Get(ik)
	}
	path := key
	if it != nil {
		if dp := startDataPath(it); dp != "" {
			path = dp
		}
	}
	if cur := startCurrentData.Match(py.Strip(path)); cur != nil {
		if !e.CurrentSet(st, py.Lower(cur.Group(1)), cur.Group(2), value) {
			e.Note("изменение поля «" + key + "»: текущей строки таблицы «" + cur.Group(1) + "» нет – значение не введено")
			return st
		}
	} else {
		e.ApplyData(st, path, value)
		e.ChoiceBind(st, ik, path)
		low := py.Lower(py.Strip(path))
		if strings.HasPrefix(low, "объект.") {
			low = strings.TrimPrefix(low, "объект.")
		} else {
			low = strings.TrimPrefix(low, "object.")
		}
		for _, n := range e.Meta.Attrs.Keys() {
			if py.Lower(n) == low {
				e.MovColsBy.Delete(n) // ввёл не код
				break
			}
		}
	}
	e.InputSet(path) // введённое – не вход формы: дальше его чтения журнал входов не спрашивает
	// действие ПриИзменении – из Form.xml или поставленное кодом (УстановитьДействие)
	var h base.Value
	if it != nil {
		h = e.ItemAction(ik, "OnChange", st)
	}
	func() {
		saved := e.HasCancel
		e.HasCancel = false // у ПриИзменении нет Отказ
		defer func() { e.HasCancel = saved }()
		name := key
		if it != nil {
			name = it.Name
		}
		stg, end := e.Stage("ПриИзменении: "+name, "форма")
		defer end()
		if stg != nil { // журнал: что ввёл пользователь
			a := startObjKey(path)
			a = base.Get(base.StdAlias, a, a)
			var v base.Value
			if x, ok := st.Obj.Get(a); ok {
				v = x
			} else if x, ok := st.Mod.Get(a); ok {
				v = x
			} else {
				v = base.U
			}
			stg.Set("input", NewDict("field", path, "value", e.Trace.Value(v)))
		}
		if it != nil && h != base.U { // «перед» расширений, действие, «после»
			st, _ = e.RunItemEvent(ik, "OnChange", []base.Value{&base.Item{Key: ik}}, st)
		}
	}()
	if it == nil {
		e.Note("изменение поля «" + key + "»: на форме нет элемента с этими данными – только значение")
	} else if h == base.U {
		e.Note("изменение поля «" + key + "»: действие ПриИзменении поставил код, какое – неизвестно; не исполнено")
	}
	return st
}

// startTsMark – vt.b.d["\x00ts"] = ("", n, True): таблица значений – табличная часть n с известными строками.
func startTsMark(vt base.Value, n string) *base.Coll {
	c, ok := vt.(*base.Coll)
	if !ok {
		py.Throw("AttributeError", "'"+startTypeName(vt)+"' object has no attribute 'b'")
	}
	p := c.B.D.(*base.Props)
	p.Set("\x00ts", base.H(n))
	return c
}

// TsKnown – ts_known: Режим движений (MECH platform): табличные части нового объекта – известные пустые таблицы
// (колонки по метаданным, ts_unload), как у платформы: строки, которые добавит код (Добавить, Загрузить), известны, а не
// «строки неизвестны». Так же табличную часть ведёт ввод строки сценарием (change_row).
func (e *Engine) TsKnown(st *base.State) {
	for _, n := range e.Meta.TS.Keys() {
		k := py.Lower(n)
		if v, ok := dictGetV(st.Obj, k).(*base.Sp); ok && v.Kind == "table" {
			if vt, ok := e.TsUnload(n).(*base.Coll); ok {
				st.Put(st.Obj, k, startTsMark(vt, n))
			}
		}
	}
}

// startGiven – данные сценария поля шапки: (ключ как в запросе, значение).
type startGiven struct {
	key   string
	value any
}

// InputUser – input_user: Сценарий «как пользователь» (режим движений, movements["input"]): после открытия
// пользователь вводит в форму всё, что в неё можно ввести, – поля шапки по порядку элементов формы (form_order), затем
// строки табличных частей сценария (change_row). Номер и код не вводит – их даёт автонумерация. Заданное сценарием
// (changes) – на месте своего поля в порядке формы и своим значением; поле, которого на форме нет, – после полей
// шапки. Каждый ввод – своё действие пользователя (MAX_STEPS) и change_field; что введено – self.entered. → путь после
// ввода.
func (e *Engine) InputUser(st *base.State) *base.State {
	given := py.NewDict[string, startGiven]()
	var rows []Change
	type againOne struct {
		k string
		g startGiven
	}
	var again []againOne
	for _, c := range e.Changes {
		k := ReactKey(c.Key)
		if _, ok := e.TsOf(k); ok && startTable(c.Value) {
			rows = append(rows, c)
		} else if given.Has(k) {
			// то же поле ещё раз – ввод после остальных: его сбросил более поздний ввод (ПриИзменении договора очищает
			// статью), пользователь вводит снова
			again = append(again, againOne{k, startGiven{c.Key, c.Value}})
		} else {
			given.Set(k, startGiven{c.Key, c.Value})
		}
	}
	free := dictGetV(st.Mod, "толькопросмотр") != true
	e.startUserComputed = NewSet[string]() // реквизиты, которые код формы присвоил в ответ на ввод: вычислены формой
	var done []againOne                    // введённое заданное – вдруг его очистит более поздний ввод
	rt := e.Rt()
	for _, ik := range e.FormOrder(st, "") {
		it, ok := e.Form.Items.Get(ik)
		if !ok || it == nil || it.Tag != "InputField" {
			continue
		}
		head, name := startHeadName(it)
		if !startIsObj(head) || name == "" || strings.Contains(name, ".") {
			continue
		}
		k := base.Get(base.StdAlias, name, name)
		if g, ok := given.Get(k); ok {
			given.Delete(k)
			if !(startFilledWord(g.value) && rt.Filled(dictGetV(st.Obj, k), st) == true) {
				st = e.UserEnter(st, ik, k, g.value, "given")
				done = append(done, againOne{k, startGiven{ik, g.value}})
			}
			continue
		}
		if !free || !st.Obj.Has(k) || k == "номер" || k == "код" || e.startUserComputed.Has(k) || !e.CanInput(ik, st, nil) {
			continue
		}
		got := rt.Filled(dictGetV(st.Obj, k), st)
		if got == true || got != false && !e.Assume {
			continue // неизвестное без допущений – может быть заполнено, с ними – пусто (пустая база)
		}
		var types []string
		found := false
		for n, a := range e.Meta.Attrs.All() {
			if py.Lower(n) == k {
				types, found = a.Types, true
				break
			}
		}
		if !found {
			types, _ = base.StdTypes.Get(k)
		}
		if value := e.UserValue(types); value != nil {
			st = e.UserEnter(st, ik, k, value, "input")
		}
	}
	for k, g := range given.All() {
		st = e.UserEnter(st, g.key, k, g.value, "given")
		done = append(done, againOne{k, g})
	}
	for _, c := range rows {
		e.Action0 = e.Work()
		st = e.ChangeField(st, c.Key, c.Value)
	}
	// заданное, которое очистил более поздний ввод (ERP ПКО: «ПриИзменении» партнёра строки расшифровки очищает её
	// объект расчетов, партнёра в пустой базе по контрагенту не подобрать – его вводит пользователь), пользователь
	// видит пустым и вводит снова – после остальных, один раз
	twice := NewSet[string]()
	for _, x := range again {
		twice.Add(x.k)
	}
	for _, x := range done {
		if !twice.Has(x.k) && x.g.value != "" && x.g.value != nil && e.EnteredEmpty(st, x.k) == (OptBool{true, true}) {
			again = append(again, x)
			twice.Add(x.k)
		}
	}
	for _, x := range again {
		st = e.UserEnter(st, x.g.key, x.k, x.g.value, "given")
	}
	return st
}

// EnteredEmpty – entered_empty: Поле, которое ввёл пользователь (InputUser): реквизит шапки k или поле текущих данных
// таблицы (имя элемента k, «Элементы.Т.ТекущиеДанные.Колонка»), – пусто ли сейчас (Ok = false – не знаем).
func (e *Engine) EnteredEmpty(st *base.State, k string) OptBool {
	it, _ := e.Form.Items.Get(k)
	rt := e.Rt()
	isBool := func(got base.Value) OptBool {
		if b, ok := got.(bool); ok {
			return OptBool{!b, true}
		}
		return OptBool{}
	}
	cur := startCurrentData.Match(startXML(it, "DataPath"))
	if cur == nil {
		v := dictGetV(st.Obj, k)
		if _, sp := v.(*base.Sp); !st.Obj.Has(k) || sp {
			return OptBool{}
		}
		return isBool(rt.Filled(v, st))
	}
	tbl, col := py.Lower(cur.Group(1)), py.Lower(cur.Group(2))
	row := e.TsCurrent(tbl, st)
	if row == base.Missing {
		var vt base.Value
		if ts, ok := e.TsOf(tbl); ok && ts != "" {
			vt = dictGetV(st.Obj, py.Lower(ts))
		}
		var got []base.Value
		more := true
		if c, ok := vt.(*base.Coll); ok && c.Kind == "p:vt" {
			got, more = e.Iterate(vt, st)
		}
		row = nil
		if len(got) > 0 && !more {
			row = got[0]
		}
	}
	rc, ok := row.(*base.Coll)
	if !ok || rc.Kind != "p:vtrow" {
		return OptBool{}
	}
	en, ok := st.R(rc).P().Get(col)
	if !ok {
		return OptBool{}
	}
	return isBool(rt.Filled(en.V, st))
}

// UserEnter – user_enter: Ввод пользователя в поле шапки (input_user): своё действие (MAX_STEPS), change_field, запись в
// self.entered (повторный ввод того же – одной записью).
func (e *Engine) UserEnter(st *base.State, key, k string, value any, how string) *base.State {
	e.Action0 = e.Work()
	a0 := e.Assigned.Copy()
	st = e.ChangeField(st, key, value)
	for _, x := range e.Assigned.Items() {
		if !a0.Has(x) && x[0] == "obj" && x[1] != k {
			e.startUserComputed.Add(x[1])
		}
	}
	name, _ := base.StdNames.Get(k)
	if name == "" {
		name = e.AttrName(k)
	}
	got := []any{name, startEnteredText(value), how}
	if !slices.ContainsFunc(e.Entered, func(x []any) bool { return startSameEntry(x, got) }) {
		e.Entered = append(e.Entered, got)
	}
	return st
}

// startSameEntry – запись self.entered == got (списки Python: по элементам).
func startSameEntry(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !base.Eq(a[i], b[i]) {
			return false
		}
	}
	return true
}

// FormOrder – form_order: Ключи элементов формы (под элементом root) в пути по порядку – обход дерева (kids_of:
// перенесённые и созданные кодом – на своих местах).
func (e *Engine) FormOrder(st *base.State, root string) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(key string)
	walk = func(key string) {
		kids, _ := e.KidsOf(key, st)
		for _, k := range kids {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
				walk(k)
			}
		}
	}
	walk(root)
	return out
}

// startPropOf – pr[p] if p in pr else self.initial_prop(k, p): свойство элемента в пути или из Form.xml.
func (e *Engine) startPropOf(st *base.State, k, p string) base.Value {
	if pr := startProps(st, k); pr.Has(p) {
		return dictGet(pr, p)
	}
	return e.InitialProp(k, p, false)
}

// CanInput – can_input: В поле можно ввести (ввод пользователя, input_user): оно и все элементы над ним видимы,
// доступны и не только для просмотра – наверняка (неизвестное – нельзя), и условное оформление (у колонки – ячейки
// текущей строки row) этого не отменяет (ca_blocks). Свойства – в пути (что поставил код) или из Form.xml.
// row nil – None.
func (e *Engine) CanInput(key string, st *base.State, row *CaRow) bool {
	prop := func(k, p string) base.Value {
		// созданный кодом (Элементы.Добавить) – умолчания нового элемента, а не Form.xml (его там нет)
		pr := startProps(st, k)
		if pr.Has(p) {
			return dictGet(pr, p)
		}
		return e.InitialProp(k, p, pr.Has("\x00new"))
	}
	var k base.Value = key
	seen := map[string]bool{}
	for {
		s, ok := k.(string)
		if !ok || s == "" || seen[s] {
			break
		}
		seen[s] = true
		if prop(s, "видимость") != true || prop(s, "доступность") != true || prop(s, "толькопросмотр") != false {
			return false
		}
		k = e.ParentOf(s, st)
	}
	return k == "" && !e.CaBlocks(key, st, row)
}

var startRefRe = pyre.MustCompile(`(?:cfg:)?(\w+Ref)\.`, 0)

// UserValue – user_value: Что пользователь вводит в пустое поле (input_user, строка change_row) – как данные сценария,
// детерминированно: число – 1, дата – дата сеанса (не задана – заполнена, какая – неизвестно), ссылка (и составной тип
// из ссылок) – «заполнено» при вводе "all"; булево и перечисление не переключает, строку и прочее не вводит → значение |
// None (nil).
func (e *Engine) UserValue(types []string) any {
	var ts []string
	for _, t := range types {
		if t != "" {
			ts = append(ts, t)
		}
	}
	if len(ts) == 0 {
		return nil
	}
	refs := true
	for _, t := range ts {
		m := startRefRe.Match(t)
		if m == nil || !base.XmlRef.Has(m.Group(1)) || m.Group(1) == "EnumRef" {
			refs = false
			break
		}
	}
	if refs {
		if e.MovInput == "all" {
			return "заполнено"
		}
		return nil
	}
	if len(ts) == 1 && ts[0] == "xs:decimal" {
		return int64(1)
	}
	if len(ts) == 1 && ts[0] == "xs:dateTime" {
		if e.SessionDate != nil {
			return e.SessionDate
		}
		return &base.Some{Kind: "Date"}
	}
	return nil
}

// startField – поле реакции: (ключ элемента, имя элемента, значение).
type startField struct {
	key, name string
	value     any
}

// ListChoices – list_choices: Поля реквизитов шапки с выбором из списка (ListChoiceMode Form.xml,
// РежимВыбораИзСписка кода): пользователь выбирает только из списка выбора поля – Form.xml или наполненного кодом,
// каким он стал сейчас (ERP: «Хозяйственная операция» реализации – операции продажи, а не всё перечисление). →
// {реквизит в нижнем регистре: [имена значений перечисления в нижнем регистре]} – списки из одних значений
// перечисления, известные целиком.
func (e *Engine) ListChoices(st *base.State) *Dict {
	out := NewDict()
	for key, it := range e.Form.Items.All() {
		if it.Tag != "InputField" {
			continue
		}
		head, attr, _ := strings.Cut(py.Lower(startXML(it, "DataPath")), ".")
		if !startIsObj(head) || attr == "" || strings.Contains(attr, ".") {
			continue
		}
		props := dcvItemProps(st, key)
		mode, hasMode := props.Get("p:режимвыбораизсписка")
		if mode != true && !((!hasMode || mode == nil) && startXML(it, "ListChoiceMode") == "true") {
			continue
		}
		var vals []base.Value
		known := true
		if lst, ok := dictGet(props, "p:списоквыбора").(*base.Coll); ok {
			b := st.R(lst)
			if b.Partial != 0 {
				known = false
			} else {
				for _, x := range dcrElems(b) {
					vals = append(vals, base.Prop(x, "значение", base.U, st))
				}
			}
		} else {
			for _, c := range it.Choices {
				vals = append(vals, c.V)
			}
		}
		if !known || len(vals) == 0 {
			continue
		}
		names := make([]any, len(vals))
		all := true
		for i, v := range vals {
			r, ok := v.(*base.Ref)
			if !ok || r.Kind != "enum" {
				all = false
				break
			}
			names[i] = r.Name
		}
		if all {
			out.Set(base.Get(base.StdAlias, attr, attr), names)
		}
	}
	return out
}

// ReactFields – react_fields: Сценарий «реакции полей» (react): у записанного объекта пользователь меняет поле – каждое
// поле отдельно, от состояния после записи (копия пути; итог прогона – состояние после записи, реакции его не меняют).
// Значение – по правилу платформы для типа реквизита (react_value). Каждое изменение – своё действие пользователя
// (MAX_STEPS) и этап «ПриИзменении: Элемент» в этапе «Реакции полей»; что поле не уложилось в бюджет (over), что
// запомнили функции ПовтИсп и что знает поток данных, следующему полю не передаётся. → путь после записи.
func (e *Engine) ReactFields(st *base.State) *base.State {
	if dictGetV(st.Mod, "толькопросмотр") == true {
		e.Note("реакции полей: форма только для просмотра – пользователь поля не меняет")
		return st
	}
	spec, _ := e.React.(*Dict)
	if spec == nil {
		var f any
		if e.React != true {
			f = e.React
		}
		spec = NewDict("fields", f)
	}
	var want *Set[string]
	if f := dictGet(spec, "fields"); f != nil {
		want = NewSet[string]()
		for _, x := range anyList(f) {
			want.Add(ReactKey(x))
		}
	}
	var fields []startField
	done, matched := NewSet[string](), NewSet[string]()
	why := py.NewDict[string, string]()
	for key, it := range e.Form.Items.All() {
		head, name := startHeadName(it)
		if it.Tag != "InputField" && it.Tag != "CheckBoxField" && it.Tag != "RadioButtonField" || !startIsObj(head) ||
			name == "" || strings.Contains(name, ".") {
			continue
		}
		k := base.Get(base.StdAlias, name, name)
		if want != nil {
			var m []string
			for _, x := range []string{key, py.Lower(it.Name), name, k} {
				if want.Has(x) && !slices.Contains(m, x) {
					m = append(m, x)
				}
			}
			if len(m) == 0 {
				continue
			}
			for _, x := range m {
				matched.Add(x)
			}
		}
		var types []string
		found := false
		for n, a := range e.Meta.Attrs.All() {
			if py.Lower(n) == k {
				types, found = a.Types, true
				break
			}
		}
		if !found {
			types, _ = base.StdTypes.Get(k)
		}
		acts, unk := e.ItemHandlers(key, "OnChange", st)
		reason := ""
		if len(acts) == 0 || unk {
			reason = "нет ПриИзменении"
		} else if !e.CanEdit(key, st) {
			reason = "пользователь не может изменить (скрыто, недоступно или только просмотр)"
		}
		if len(types) == 0 || !st.Obj.Has(k) || done.Has(k) || reason != "" {
			if reason != "" && want != nil {
				why.SetDefault(it.Name, reason)
			}
			continue
		}
		done.Add(k) // реквизит – одним полем (у дубля поля на другой странице реакция та же)
		why.Delete(it.Name)
		fields = append(fields, startField{key, it.Name, e.ReactValue(types, dictGetV(st.Obj, k))})
	}
	if want != nil {
		var rest []string
		for _, x := range want.Items() {
			if !matched.Has(x) {
				rest = append(rest, x)
			}
		}
		slices.Sort(rest)
		for _, x := range rest {
			why.SetDefault(x, "на форме нет поля с этими данными")
		}
		for n, r := range why.All() {
			e.Note("реакция поля «" + n + "»: " + r + " – не исполнена")
		}
	}
	userSet, assigned, given, userOver := e.UserSet.Copy(), e.Assigned.Copy(), e.Given.Copy(), e.UserOver.Copy()
	shown, whyV, visFo, over := e.Shown.Copy(), e.Why.Copy(), e.VisFo.Copy(), e.Over.Copy()
	reuse := e.ReuseCache.Copy()
	var fl *Flow
	if e.Trace != nil {
		fl = e.Trace.Flow
	}
	var flSaved *FlowSaved
	if fl != nil {
		flSaved = fl.Save()
	}
	part, parts := int(startInt(dictGet(spec, "part"))), max(1, int(startInt(startOr(dictGet(spec, "of"), int64(1)))))
	func() {
		_, end := e.Stage("Реакции полей", "платформа")
		defer end()
		for i, f := range fields {
			if i%parts != part {
				continue
			}
			e.Action0 = e.Work()
			n0 := 0
			if e.Trace != nil {
				n0 = len(e.Trace.Stages)
			}
			e.ChangeField(st.Fork(), f.name, f.value)
			if e.Trace != nil && n0 < len(e.Trace.Stages) {
				e.Trace.Stages[n0].Set("index", int64(i))
			}
			e.UserSet, e.Assigned, e.Given, e.UserOver = userSet.Copy(), assigned.Copy(), given.Copy(), userOver.Copy()
			e.Shown, e.Why, e.VisFo = shown.Copy(), whyV.Copy(), visFo.Copy()
			*e.Over = *over.Copy()      // на месте: при повторе исполнения (_Restart) словарь общий у попыток
			e.ReuseCache = reuse.Copy() // ПовтИсп – как после записи, не после прошлого поля
			if fl != nil {
				fl.Restore(flSaved) // поток данных: переменные модуля и поля коллекций – как после записи
			}
		}
	}()
	return st
}

// startInt – int(x or 0) у значений данных (число или строка с числом).
func startInt(x any) int64 {
	switch v := x.(type) {
	case nil:
		return 0
	case bool:
		if v {
			return 1
		}
		return 0
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		if v == "" {
			return 0
		}
		n, err := strconv.ParseInt(py.Strip(v), 10, 64)
		if err != nil {
			py.Throw("ValueError", "invalid literal for int() with base 10: "+py.ReprStr(v))
		}
		return n
	}
	py.Throw("TypeError", "int() argument must be a string, a bytes-like object or a real number")
	return 0
}

// CanEdit – can_edit: Поле может изменить пользователь: оно и группы над ним видимы, оно доступно и не только для
// просмотра (не «Ложь» / «Истина» точно; неизвестное – может).
func (e *Engine) CanEdit(key string, st *base.State) bool {
	props := startProps(st, key)
	if e.startPropOf(st, key, "доступность") == false || e.startPropOf(st, key, "толькопросмотр") == true {
		return false
	}
	var k base.Value = key
	seen := map[string]bool{}
	for {
		s, ok := k.(string)
		if !ok || s == "" || seen[s] {
			break
		}
		seen[s] = true
		if e.startPropOf(st, s, "видимость") == false {
			return false
		}
		k = e.ParentOf(s, st)
	}
	return props.Len() > 0 || e.Form.Items.Has(key)
}

var startEnumTailRe = pyre.MustCompile(`(?:cfg:)?EnumRef\.(.+)$`, 0)

// ReactValue – react_value: Значение, которое пользователь вводит в поле (react_fields), – как данные сценария
// (apply_data): флажок – противоположное (неизвестно – Истина), перечисление – имя первого значения, не равного
// нынешнему, остальное – «заполнено».
func (e *Engine) ReactValue(types []string, cur base.Value) any {
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	if t == "xs:boolean" {
		if b, ok := cur.(bool); ok {
			return !b
		}
		return true
	}
	if m := startEnumTailRe.Match(t); m != nil {
		now, hasNow := "", false
		if r, ok := cur.(*base.Ref); ok && r.Kind == "enum" {
			now, hasNow = r.Name, true
		}
		for _, x := range e.EnumList(m.Group(1)) {
			if !hasNow || py.Lower(x[0]) != now {
				return x[0]
			}
		}
		return "заполнено"
	}
	return "заполнено"
}

// TsOf – ts_of: Табличная часть объекта формы по имени или по таблице формы с путём к данным «Объект.Имя» → имя | None
// (false).
func (e *Engine) TsOf(key string) (string, bool) {
	k := py.Lower(py.Strip(key))
	names := map[string]string{}
	if e.Form.MainKind == "object" {
		for _, n := range e.Meta.TS.Keys() {
			names[py.Lower(n)] = n
		}
	}
	if n, ok := names[k]; ok {
		return n, true
	}
	it, _ := e.Form.Items.Get(k)
	head, rest, _ := strings.Cut(py.Lower(startXML(it, "DataPath")), ".")
	if startIsObj(head) {
		n, ok := names[rest]
		return n, ok
	}
	return "", false
}

// startCurrentData – _CURRENT_DATA: поле текущих данных таблицы формы: «Элементы.Таблица.ТекущиеДанные.Колонка»
// (Form.xml – Items...CurrentData...).
var startCurrentData = pyre.MustCompile(`^(?:элементы|items)\.([^\W\d][\w]*)\.(?:текущиеданные|currentdata)\.([^\W\d][\w]*)$`,
	pyre.I)

// CurrentSet – current_set: Ввод в поле текущих данных таблицы формы («Элементы.Т.ТекущиеДанные.Колонка»; ERP – поля
// расшифровки платежа без разбиения): колонка текущей строки таблицы tbl с табличной частью объекта – значение, как в
// данных сценария. Текущая строка – поставленная кодом (ТекущаяСтрока), не поставлена – первая: у открытой формы
// платформа делает текущей первую строку таблицы; пользователь, вводя в поле, её не меняет. Строк нет или они
// неизвестны, колонки нет – false.
func (e *Engine) CurrentSet(st *base.State, tbl, col string, value any) bool {
	it, _ := e.Form.Items.Get(tbl)
	head, ts, _ := strings.Cut(py.Lower(startXML(it, "DataPath")), ".")
	tsn, cn := "", ""
	if startIsObj(head) && ts != "" && !strings.Contains(ts, ".") {
		tsn, _ = e.TsOf(tbl)
	}
	if tsn != "" {
		tm, _ := e.Meta.TS.Get(tsn)
		for _, c := range tm.Cols.Keys() {
			if py.Lower(c) == py.Lower(col) {
				cn = c
				break
			}
		}
	}
	var row base.Value
	if cn != "" {
		row = e.TsCurrent(tbl, st)
	}
	if row == base.Missing {
		vt := dictGetV(st.Obj, py.Lower(tsn))
		var got []base.Value
		more := true
		if c, ok := vt.(*base.Coll); ok && c.Kind == "p:vt" && st.R(c).P().Has("\x00ts") {
			got, more = e.Iterate(vt, st)
		}
		row = nil
		if len(got) > 0 && !more {
			row = got[0]
		}
		if r, ok := row.(*base.Coll); ok {
			st.Put(st.Items, tbl, startWith(startProps(st, tbl), "p:текущаястрока", e.TsRowId(r, st)))
		}
	}
	r, ok := row.(*base.Coll)
	if !ok || r.Kind != "p:vtrow" {
		return false
	}
	tm, _ := e.Meta.TS.Get(tsn)
	var types []string
	if a, _ := tm.Cols.Get(cn); a != nil {
		types = a.Types
	}
	if types == nil {
		types = []string{}
	}
	e.SetPprop(r, py.Lower(cn), cn, e.Convert(value, types, tsn+"."+cn), st)
	e.MovColsBy.Delete(tsn + "." + cn) // ввёл пользователь, не код
	if e.MovInput != "" {
		e.Entered = append(e.Entered, []any{tsn + "." + cn, startEnteredText(value), "given"})
	}
	return true
}

// FormTableOf – form_table_of: Реквизит формы – таблица значений, которую форма показывает таблицей (кросс-таблица
// плана: «Продукция по датам»), по имени реквизита или таблицы формы с этим путём к данным → имя, как в форме | None
// (false).
func (e *Engine) FormTableOf(key string) (string, bool) {
	k := py.Lower(py.Strip(key))
	a, _ := e.Form.Attrs.Get(k)
	if a == nil {
		it, _ := e.Form.Items.Get(k)
		if dp := startXML(it, "DataPath"); dp != "" && !strings.Contains(dp, ".") {
			a, _ = e.Form.Attrs.Get(py.Lower(dp))
		}
	}
	if a == nil || a.Main || !slices.ContainsFunc(a.Types, func(t string) bool {
		return strings.Contains(py.Lower(t), "valuetable")
	}) {
		return "", false
	}
	for _, it := range e.Form.Items.All() {
		if it.Tag == "Table" && py.Lower(startDataPath(it)) == py.Lower(a.Name) {
			return a.Name, true
		}
	}
	return "", false
}

// rowCols – row_cols: Колонки строки, которую вводит сценарий (ChangeRow): у табличной части – по метаданным; у
// таблицы значений – реквизита формы – её колонки сейчас (и добавленные кодом, ИзменитьРеквизиты), типы – колонки,
// иначе из Form.xml → ({имя в нижнем регистре: имя}, {имя: типы}).
func (e *Engine) rowCols(vt *base.Coll, ts string, st *base.State, own bool) (map[string]string, map[string][]string) {
	names, types := map[string]string{}, map[string][]string{}
	if !own {
		tm, ok := e.Meta.TS.Get(ts)
		if !ok {
			py.Throw("KeyError", py.ReprStr(ts))
		}
		for n, a := range tm.Cols.All() {
			names[py.Lower(n)] = n
			var t []string
			if a != nil {
				t = a.Types
			}
			if len(t) == 0 {
				t = []string{}
			}
			types[n] = t
		}
		return names, types
	}
	decl := map[string][]string{}
	if a, _ := e.Form.Attrs.Get(py.Lower(ts)); a != nil {
		for _, c := range a.Cols {
			decl[py.Lower(c.Name)] = c.Types
		}
	}
	cols, ok := base.Prop(vt, "колонки", base.U, st).(*base.Coll)
	if !ok {
		py.Throw("AttributeError", "'_Unknown' object has no attribute 'uid'")
	}
	for _, col := range startListItems(st.R(cols)) {
		n, ok := base.Prop(col, "имя", base.U, st).(string)
		if !ok {
			continue
		}
		td := base.Prop(col, "типзначения", base.U, st)
		names[py.Lower(n)] = n
		var t []string
		if x, ok := td.(*base.TypeDesc); ok {
			t = e.XmlTypes(x)
		}
		if len(t) == 0 {
			t = decl[py.Lower(n)]
		}
		if len(t) == 0 {
			t = []string{}
		}
		types[n] = t
	}
	return names, types
}

// ChoiceBind – choice_bind: «Пустая база» (допущения): пользователь выбирает ссылку из списка, который отбирают
// параметры выбора поля (choiceFilters), – у выбранного объекта эти реквизиты равны значениям отбора на момент выбора.
// Заполненная ссылка, введённая в реквизит шапки path («Объект.Реквизит»), запоминает их (choiceBound; читает
// choiceAttrs). Ввод в поле, на которое ссылается связь с режимом «Очищать», – как в 1С: платформа очищает связанное
// поле, пользователь выбирает заново из нового отбора (choiceRebind). ik "" – элемента нет.
func (e *Engine) ChoiceBind(st *base.State, ik, path string) {
	k := startObjKey(path)
	k = base.Get(base.StdAlias, k, k)
	if strings.Contains(k, ".") {
		return
	}
	where := Key2{"mod", k}
	if st.Obj.Has(k) {
		where = Key2{"obj", k}
	}
	e.choiceRebind(st, where)
	var v base.Value
	if x, ok := st.Obj.Get(k); ok {
		v = x
	}
	r, ok := v.(*base.Ref)
	if !(e.Assume && ok && r.Kind == "filled" && !r.New && !r.Born) {
		return
	}
	got := e.choiceFilters(ik, k, st)
	if got.Len() == 0 {
		return
	}
	vals := py.NewDict[string, base.Value]()
	for a, x := range got.All() {
		vals.Set(a, x.v)
	}
	if e.choiceBound == nil {
		e.choiceBound = map[*base.Ref]*choiceBind{}
	}
	e.choiceBound[r] = &choiceBind{vals, got}
}

// choiceRebind – choice_rebind: Изменилось поле where (("obj" | "mod", ключ)): у ссылок, выбранных раньше по связи с
// ним в режиме «Очищать», реквизит отбора – новое значение (ChoiceBind).
func (e *Engine) choiceRebind(st *base.State, where Key2) {
	for _, b := range e.choiceBound {
		for a, x := range b.src.All() {
			if !x.clear || !x.path.Ok {
				continue
			}
			if got, ok := e.choicePathKey(x.path.V); ok && got == where {
				b.vals.Set(a, e.choicePathValue(x.path.V, st))
			}
		}
	}
}

// choiceFilters – choice_filters: Отбор списка выбора поля реквизита шапки k (элемент формы ik): параметры выбора
// реквизита в метаданных и элемента формы (Form.xml или поставленные кодом – СвязиПараметровВыбора, ПараметрыВыбора; у
// элемента то же имя важнее) → {реквизит выбираемого объекта в нижнем регистре: (значение, путь связи | None,
// очищать)}. Берутся «Отбор.Реквизит»: связь – значение по пути к данным, параметр – постоянное; неизвестное и массив
// («В списке») – пропускаются.
func (e *Engine) choiceFilters(ik, k string, st *base.State) *py.Dict[string, choiceGot] {
	type link struct {
		path  string
		clear bool
	}
	var attr *meta.Attr
	for n, a := range e.Meta.Attrs.All() {
		if py.Lower(n) == k {
			attr = a
			break
		}
	}
	links := py.NewDict[string, link]()
	params := py.NewDict[string, base.Value]()
	if attr != nil {
		for _, l := range attr.Links {
			links.Set(py.Lower(l.Name), link{l.Path, l.Clear})
		}
		for _, x := range attr.CParams {
			params.Set(py.Lower(x.Name), e.choiceConst(x.Type, x.Text))
		}
	}
	var it *base.FormItem
	var props *Dict
	if ik != "" {
		it, _ = e.Form.Items.Get(ik)
		props = startProps(st, ik)
	}
	code := base.Value(base.Missing)
	for _, p := range []string{"p:связипараметроввыбора", "p:choiceparameterlinks"} {
		if props.Has(p) {
			code = dictGet(props, p)
			break
		}
	}
	if c, ok := code.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
		for _, x := range startListItems(st.R(c)) {
			n, nok := base.Prop(x, "имя", base.U, st).(string)
			p, pok := base.Prop(x, "путькданным", base.U, st).(string)
			mode := base.Prop(x, "режимизменениязначения", base.U, st)
			if nok && pok {
				sv, isSys := mode.(*base.SysVal)
				links.Set(py.Lower(n), link{p, !(isSys && (sv.Name == "неизменять" || sv.Name == "dontchange"))})
			}
		}
	} else if code == base.Missing && it != nil {
		for _, l := range it.Links {
			links.Set(py.Lower(l.Name), link{l.Path, l.Clear})
		}
	}
	code = base.Missing
	for _, p := range []string{"p:параметрывыбора", "p:choiceparameters"} {
		if props.Has(p) {
			code = dictGet(props, p)
			break
		}
	}
	if c, ok := code.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
		for _, x := range startListItems(st.R(c)) {
			if n, ok := base.Prop(x, "имя", base.U, st).(string); ok {
				params.Set(py.Lower(n), base.Prop(x, "значение", base.U, st))
			}
		}
	} else if code == base.Missing && it != nil {
		for _, x := range it.CParams {
			params.Set(py.Lower(x.Name), e.choiceConst(x.Type, x.Text))
		}
	}
	out := py.NewDict[string, choiceGot]()
	put := func(name string, got choiceGot) {
		head, a, _ := strings.Cut(name, ".")
		if head != "отбор" && head != "filter" || a == "" || strings.Contains(a, ".") || got.v == base.U {
			return
		}
		switch got.v.(type) {
		case *base.Coll, *base.Sp:
			return
		}
		out.Set(base.Get(base.StdAlias, a, a), got)
	}
	for n, v := range params.All() {
		put(n, choiceGot{v, OptStr{}, false})
	}
	for n, l := range links.All() {
		put(n, choiceGot{e.choicePathValue(l.path, st), SomeStr(l.path), l.clear})
	}
	return out
}

// choicePathKey – choice_path_key: Путь к данным связи параметра выбора → ("obj", реквизит объекта) – «Объект.Реквизит»
// и «Document.Имя.Attribute.Реквизит» (свой объект, метаданные); ("mod", имя) – реквизит формы; другое – false.
func (e *Engine) choicePathKey(path string) (Key2, bool) {
	var bits []string
	for _, b := range strings.Split(path, ".") {
		bits = append(bits, py.Lower(py.Strip(b)))
	}
	if len(bits) == 2 && (bits[0] == "объект" || bits[0] == "object" || bits[0] == e.Form.Main) {
		return Key2{"obj", base.Get(base.StdAlias, bits[1], bits[1])}, true
	}
	if len(bits) == 4 && (bits[2] == "attribute" || bits[2] == "реквизит") && bits[1] == py.Lower(startModName(e.Meta.Name)) {
		return Key2{"obj", bits[3]}, true
	}
	if len(bits) == 1 && e.Form.Attrs.Has(bits[0]) {
		return Key2{"mod", bits[0]}, true
	}
	return Key2{}, false
}

// choicePathValue – choice_path_value: Значение по пути к данным связи параметра выбора (choicePathKey); другое – U.
func (e *Engine) choicePathValue(path string, st *base.State) base.Value {
	got, ok := e.choicePathKey(path)
	if !ok {
		return base.U
	}
	src := st.Mod
	if got[0] == "obj" {
		src = st.Obj
	}
	v, ok := src.Get(got[1])
	if !ok {
		return base.U
	}
	if _, isSp := v.(*base.Sp); isSp {
		return base.U
	}
	return v
}

// choiceConst – choice_const: Постоянное параметра выбора из XML (тип, текст): булево, число, строка, значение
// перечисления, предопределённый элемент; другое (массив, пустая ссылка) – U.
func (e *Engine) choiceConst(t, text string) base.Value {
	if t == "boolean" || t == "decimal" || t == "string" {
		return e.FillValue(&meta.Attr{Types: []string{}, Fill: &meta.Fill{Type: t, Text: text}})
	}
	var parts []string
	if t == "DesignTimeRef" {
		parts = strings.Split(text, ".")
	}
	if len(parts) >= 4 && (parts[2] == "EnumValue" || parts[2] == "ЗначениеПеречисления") {
		return &base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(parts[1]), Name: py.Lower(parts[3])}
	}
	if len(parts) == 3 && parts[2] != "EmptyRef" && parts[2] != "ПустаяСсылка" {
		return base.Predefined(text)
	}
	return base.U
}

// startPlan – шаг ввода строки (change_row): колонка, значение (startInput – вводит пользователь), ключ поля колонки.
type startPlan struct {
	c  any
	v  any
	fk string
}

// ChangeRow – change_row: Сценарий: пользователь добавляет строки в табличную часть ts (rows – {колонка: значение} или
// их список), как в таблице формы с путём к данным «Объект.ts»: на строку – ПередНачаломДобавления (Отказ – строки
// нет), новая строка становится текущей, ПриНачалеРедактирования, колонки по порядку – значение и ПриИзменении поля
// колонки, ПриОкончанииРедактирования, ПриИзменении таблицы. Колонку со значением «заполнено», которую форма уже
// заполнила, пользователь не вводит. Строки неизвестны – строку не добавить: заметка. own – таблица значений,
// реквизит формы (FormTableOf; ERP: кросс-таблица плана по датам): путь к данным таблицы и её полей – «Имя»,
// «Имя.Колонка», колонки – её (rowCols). → путь после ввода.
func (e *Engine) ChangeRow(st *base.State, ts string, rows any, own bool) *base.State {
	tk := py.Lower(ts)
	paths := []string{"объект." + tk, "object." + tk}
	if own {
		paths = []string{tk}
	}
	tbl := ""
	for k, it := range e.Form.Items.All() {
		if it.Tag == "Table" && slices.Contains(paths, py.Lower(startDataPath(it))) {
			tbl = k
			break
		}
	}
	list, isList := rows.([]any)
	if !isList {
		list = []any{rows}
	}
	rt := e.Rt()
	for _, valsX := range list {
		var vt base.Value
		var vc *base.Coll
		if own {
			vt = dictGetV(st.Mod, tk)
			c, ok := vt.(*base.Coll)
			if !(ok && c.Kind == "p:vt") || func() bool { _, u := e.Iterate(vt, st); return u }() {
				e.Note("строка «" + ts + "»: строки реквизита формы неизвестны – строка не добавлена")
				return st
			}
			vc = c
		} else {
			vt = dictGetV(st.Obj, tk)
			if sp, ok := vt.(*base.Sp); ok && sp.Kind == "table" && !e.Written {
				vt = startTsMark(e.TsUnload(ts), ts)
				st.Put(st.Obj, tk, vt)
			}
			c, ok := vt.(*base.Coll)
			if !(ok && c.Kind == "p:vt" && st.R(c).P().Has("\x00ts")) || func() bool { _, u := e.Iterate(vt, st); return u }() {
				e.Note("строка «" + ts + "»: строки табличной части неизвестны – строка не добавлена")
				return st
			}
			vc = c
		}
		cols, ctypes := e.rowCols(vc, ts, st, own)
		colTypes := func(cn string) []string { return ctypes[cn] }
		var adds []string
		addsU := false
		if tbl != "" {
			adds, addsU = e.ItemHandlers(tbl, "BeforeAddRow", st)
		}
		if len(adds) > 0 && !addsU {
			e.HasCancel = false
			var out []base.Value
			func() {
				_, end := e.Stage("ПередНачаломДобавления: "+e.startItem(tbl).Name, "форма")
				defer end()
				st, out = e.RunItemEvent(tbl, "BeforeAddRow", []base.Value{&base.Item{Key: tbl}, false, false, nil, false,
					nil}, st)
			}()
			var c base.Value = base.U
			if len(out) > 1 {
				c = out[1]
			}
			if c != false {
				e.Note("строка «" + ts + "»: ПередНачаломДобавления – Отказ (или неизвестно), строка не добавлена")
				continue
			}
		}
		rowV := e.VtMethod(vc, "добавить", []base.Value{}, st)
		row, _ := rowV.(*base.Coll)
		if tbl != "" {
			st.Put(st.Items, tbl, startWith(startProps(st, tbl), "p:текущаястрока", e.TsRowId(row, st)))
		}
		st = e.RowEvent(st, tbl, "OnStartEdit", "ПриНачалеРедактирования", []base.Value{true, false})
		var vals *Dict
		switch v := valsX.(type) {
		case *Dict:
			vals = v
		case nil:
		default:
			if truthy(v) {
				py.Throw("AttributeError", "'"+startTypeName(v)+"' object has no attribute 'items'")
			}
		}
		var plan []startPlan
		for c, v := range vals.All() {
			plan = append(plan, startPlan{c, v, ""})
		}
		computed := NewSet[string]()
		if e.MovInput != "" && tbl != "" {
			// ввод пользователя (input_user): колонки по порядку полей таблицы на форме – заданные своим значением,
			// остальные, в которые можно ввести, которые ещё пусты и которые код формы не присвоил в ответ (computed), –
			// по типу
			type cv struct {
				c string
				v any
			}
			given := py.NewDict[string, cv]()
			for c, v := range vals.All() {
				given.Set(py.Lower(py.Strip(c)), cv{c, v})
			}
			plan = nil
			for _, fk := range e.FormOrder(st, tbl) {
				it, _ := e.Form.Items.Get(fk)
				dp := py.Lower(startXML(it, "DataPath"))
				tag := ""
				if it != nil {
					tag = it.Tag
				}
				if props := startProps(st, fk); it == nil && dictGet(props, "\x00new") == "field" {
					// поле, созданное кодом (кросс-таблица: колонки количества по периодам) – путь из свойств в пути
					dpv, isStr := dictGet(props, "p:путькданным").(string)
					tag, dp = "InputField", ""
					if isStr {
						dp = py.Lower(dpv)
					}
				}
				var c string
				mine := false // таблица поля – эта
				if own {
					var head string
					head, c, _ = strings.Cut(dp, ".")
					mine = head == tk
				} else if head, rest, _ := strings.Cut(dp, "."); startIsObj(head) {
					var t string
					t, c, _ = strings.Cut(rest, ".")
					mine = t == tk
				}
				_, inCols := cols[c]
				if tag != "InputField" || !mine || !inCols ||
					slices.ContainsFunc(plan, func(p startPlan) bool { return py.Lower(p.c.(string)) == c }) {
					continue
				}
				if g, ok := given.Get(c); ok {
					given.Delete(c)
					plan = append(plan, startPlan{cols[c], g.v, ""})
				} else {
					plan = append(plan, startPlan{cols[c], startInput, fk})
				}
			}
			for _, g := range given.Values() {
				plan = append(plan, startPlan{g.c, g.v, ""})
			}
		}
		for _, p := range plan {
			c, v, fk := p.c, p.v, p.fk
			cn, ok := cols[py.Lower(py.Strip(canon.PyStr(c)))]
			if !ok {
				e.Note("строка «" + ts + "»: колонки «" + canon.PyStr(c) + "» нет")
				continue
			}
			how := "given"
			if v == any(startInput) {
				got := rt.Filled(e.Member(rowV, py.Lower(cn), cn, st), st)
				if got == true || got != false && !e.Assume || computed.Has(py.Lower(cn)) ||
					!e.CanInput(fk, st, &CaRow{Key: tk, Row: rowV}) {
					continue // заполнено, вычислила форма (в ответ на ввод, даже 0) или ввести нельзя
				}
				v, how = e.UserValue(colTypes(cn)), "input"
				if v == nil {
					continue
				}
			}
			if s, ok := v.(string); ok {
				if l := py.Lower(py.Strip(s)); (l == "заполнено" || l == "filled") &&
					rt.Filled(e.Member(rowV, py.Lower(cn), cn, st), st) != false {
					continue // форма уже заполнила колонку вводом предыдущих
				}
			}
			if e.MovInput != "" {
				e.Action0 = e.Work() // ввод пользователя: каждая колонка – своё действие (MAX_STEPS)
				e.Entered = append(e.Entered, []any{ts + "." + cn, startEnteredText(v), how})
			}
			types := colTypes(cn)
			if types == nil {
				types = []string{}
			}
			e.SetPprop(row, py.Lower(cn), cn, e.Convert(v, types, ts+"."+cn), st)
			e.MovColsBy.Delete(ts + "." + cn) // ввёл пользователь, не код
			fld := ""
			for k, it := range e.Form.Items.All() {
				dp := py.Lower(startDataPath(it))
				if slices.ContainsFunc(paths, func(p string) bool { return dp == p+"."+py.Lower(cn) }) {
					if hs, unk := e.ItemHandlers(k, "OnChange", st); unk || len(hs) > 0 {
						fld = k
						break
					}
				}
			}
			isList := false
			if fld != "" {
				_, unk := e.ItemHandlers(fld, "OnChange", st)
				isList = !unk
			}
			if !isList {
				e.Note("строка «" + ts + "»: колонка «" + cn + "» – на форме нет поля с обработчиком изменения, только " +
					"значение")
				continue
			}
			e.HasCancel = false
			if e.MovInput != "" {
				e.RowSet = NewSet[string]()
			}
			func() {
				defer func() {
					if e.RowSet != nil {
						for _, x := range e.RowSet.Items() {
							if x != py.Lower(cn) {
								computed.Add(x)
							}
						}
					}
					e.RowSet = nil
				}()
				_, end := e.Stage("ПриИзменении: "+e.startItem(fld).Name, "форма")
				defer end()
				st, _ = e.RunItemEvent(fld, "OnChange", []base.Value{&base.Item{Key: fld}}, st)
			}()
		}
		st = e.RowEvent(st, tbl, "OnEditEnd", "ПриОкончанииРедактирования", []base.Value{true, false})
		st = e.RowEvent(st, tbl, "OnChange", "ПриИзменении", []base.Value{})
	}
	return st
}

// RowEvent – row_event: Событие таблицы формы при вводе строки сценарием (change_row): обработчик с (Элемент, *args) –
// из Form.xml или поставленный кодом (УстановитьДействие).
// tbl "" – None.
func (e *Engine) RowEvent(st *base.State, tbl, event, ru string, args []base.Value) *base.State {
	if tbl == "" {
		return st
	}
	if hs, unk := e.ItemHandlers(tbl, event, st); len(hs) == 0 || unk {
		return st
	}
	e.HasCancel = false
	_, end := e.Stage(ru+": "+e.startItem(tbl).Name, "форма")
	defer end()
	st, _ = e.RunItemEvent(tbl, event, append([]base.Value{&base.Item{Key: tbl}}, args...), st)
	return st
}

// startAtom – atom (pick_choices): None, bool, int, float, str, Ref, SysVal, Date.
func startAtom(v base.Value) bool {
	if v == nil || base.IsNumber(v) {
		return true
	}
	switch v.(type) {
	case string, *base.Ref, *base.SysVal, *base.Date:
		return true
	}
	return false
}

// PickChoices – pick_choices: Аналитик выбирает то, что предлагает форма: поле объекта, значения которого нет в списке
// выбора его поля (наполненного кодом или из Form.xml), – первое значение списка, затем ПриИзменении поля, как при
// выборе в форме. Поля привязки (fixed) не меняются.
func (e *Engine) PickChoices(st *base.State, rec *Dict, fixed *Set[string]) *base.State {
	rt := e.Rt()
	for key, it := range e.Form.Items.All() {
		head, attr := startHeadName(it)
		if !startIsObj(head) || attr == "" || strings.Contains(attr, ".") || fixed.Has(attr) || !rec.Has(attr) {
			continue
		}
		var vals []base.Value
		if lst, ok := dictGet(startProps(st, key), "p:списоквыбора").(*base.Coll); ok && lst.Kind == "p:list:vl" {
			b := st.R(lst)
			all := true
			for _, x := range startListItems(b) {
				v := base.Prop(x, "значение", base.U, st)
				vals = append(vals, v)
				if !startAtom(v) {
					all = false
				}
			}
			if b.Partial != 0 || !all {
				continue
			}
		} else {
			for _, c := range it.Choices {
				if startAtom(c.V) {
					vals = append(vals, c.V)
				}
			}
		}
		cur, ok := st.Obj.Get(attr)
		if len(vals) == 0 || !ok || slices.ContainsFunc(vals, func(x base.Value) bool { return rt.Eq1C(cur, x) == true }) {
			continue
		}
		st.Put(st.Obj, attr, vals[0])
		e.Note("выбор в форме: " + e.AttrName(attr) + " = " + e.ValueText(vals[0], nil))
		if hs, unk := e.ItemHandlers(key, "OnChange", st); len(hs) > 0 && !unk {
			func() {
				_, end := e.Stage("ПриИзменении: "+it.Name, "форма")
				defer end()
				st, _ = e.RunItemEvent(key, "OnChange", []base.Value{&base.Item{Key: key}}, st)
			}()
		}
	}
	return st
}
