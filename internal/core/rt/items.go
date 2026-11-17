// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/items.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// itemsState – поля раздела items, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type itemsState struct{}

// Свойства элемента в пути (st.items[ключ] Python) – *Dict: «\x00new», «\x00parent», «p:...», «видимость» ...; словарь
// общий с другими путями – не менять, запись – новым словарем (st.Put), как {**props, ...} у Python.

// itemsEvents – ITEM_EVENTS: события элемента формы: имя в коде (ПолучитьДействие, УстановитьДействие) → имя в
// Form.xml (Events/Event name).
var itemsEvents = itemsDictS(
	"приизменении", "OnChange", "нажатие", "Click", "началовыбора", "StartChoice", "обработкавыбора",
	"ChoiceProcessing", "очистка", "Clearing", "открытие", "Opening", "регулирование", "Tuning", "автоподбор",
	"AutoComplete", "окончаниевводатекста", "TextEditEnd", "обработканавигационнойссылки", "URLProcessing",
	"выбор", "Selection", "приактивизациистроки", "OnActivateRow", "приактивизацииполя", "OnActivateField",
	"приактивизацииячейки", "OnActivateCell", "передначаломдобавления", "BeforeAddRow",
	"передудалением", "BeforeDeleteRow", "передначаломизменения", "BeforeRowChange",
	"приначалередактирования", "OnStartEdit", "приокончанииредактирования", "OnEditEnd",
	"передокончаниемредактирования", "BeforeEditEnd", "послеудаления", "AfterDeleteRow",
	"присменестраницы", "OnCurrentPageChange")

// itemsEventsEn – _ITEM_EVENTS_EN: имя события по-английски в нижнем регистре → имя в Form.xml.
var itemsEventsEn = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for _, v := range itemsEvents.Values() {
		d.Set(py.Lower(v), v)
	}
	return d
}()

// itemsDictS – словарь строк из пар.
func itemsDictS(kv ...string) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i], kv[i+1])
	}
	return d
}

// itemsEvent – item_event: имя события элемента из кода (по-русски или по-английски) → имя в Form.xml («OnChange»);
// "" – None.
func itemsEvent(name base.Value) string {
	k := ""
	if s, ok := name.(string); ok {
		k = py.Lower(py.Strip(s))
	}
	if v, ok := itemsEvents.Get(k); ok && v != "" {
		return v
	}
	v, _ := itemsEventsEn.Get(k)
	return v
}

// itemsProps – st.items.get(key) or {}: свойства элемента в пути (nil – нет; читать, не менять).
func itemsProps(st *base.State, key string) *Dict {
	v, _ := st.Items.Get(key)
	d, _ := v.(*Dict)
	return d
}

// itemsWith – {**props, k1: v1, ...}: новый словарь свойств (старый ключ – на своём месте, новый – в конец).
func itemsWith(props *Dict, kv ...any) *Dict {
	d := props.Copy()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// itemsGet – props.get(k, def).
func itemsGet(props *Dict, k string, def base.Value) base.Value {
	if v, ok := props.Get(k); ok {
		return v
	}
	return def
}

// ItemAction – item_action: Действие события элемента (event – имя в Form.xml): поставленное кодом (УстановитьДействие)
// или из Form.xml; нет – "" (как ПолучитьДействие у платформы), поставленное неизвестно – U.
func (e *Engine) ItemAction(key, event string, st *base.State) base.Value {
	if v, ok := itemsProps(st, key).Get("\x00on:" + event); ok {
		return v
	}
	if it, ok := e.Form.Items.Get(key); ok {
		v, _ := it.Events.Get(event)
		return v
	}
	return ""
}

// ItemHandlers – item_handlers: процедуры события элемента по порядку, как их зовёт платформа: «перед» расширений,
// действие (поставленное кодом, иначе обработчик формы конфигурации или «вместо» расширения – ItemAction), «после»
// расширений; только процедуры модуля формы, в нижнем регистре. Действие поставил код, какое – неизвестно, – unk (U).
func (e *Engine) ItemHandlers(key, event string, st *base.State) (hs []string, unk bool) {
	act := e.ItemAction(key, event, st)
	if act == base.U {
		return nil, true
	}
	var before, after []string
	if it, ok := e.Form.Items.Get(key); ok && it.Around != nil {
		if ar, ok := it.Around.Get(event); ok {
			before, after = ar[0], ar[1]
		}
	}
	hs = []string{}
	add := func(h base.Value) {
		if s, ok := h.(string); ok && s != "" && e.Procs.Has(py.Lower(s)) {
			hs = append(hs, py.Lower(s))
		}
	}
	for _, h := range before {
		add(h)
	}
	add(act)
	for _, h := range after {
		add(h)
	}
	return hs, false
}

// RunItemEvent – run_item_event: событие элемента – процедуры ItemHandlers по очереди, параметры по ссылке (Отказ,
// СтандартнаяОбработка) – из одной в следующую. → (путь, значения параметров после вызова).
func (e *Engine) RunItemEvent(key, event string, vals []base.Value, st *base.State) (*base.State, []base.Value) {
	if key == "" {
		return st, vals
	}
	hs, _ := e.ItemHandlers(key, event, st)
	for _, h := range hs {
		_, st, vals = e.RunChain(e.FormCtx, h, vals, st, true)
	}
	return st, vals
}

// CommandHandlers – command_handlers: процедуры действия команды формы по порядку: «перед» расширений, действие (своё
// или «вместо»), «после»; только процедуры модуля формы, в нижнем регистре.
func (e *Engine) CommandHandlers(cmd string) []string {
	cmd = py.Lower(cmd)
	var before, after []string
	if ar, ok := e.Form.CommandAround.Get(cmd); ok {
		before, after = ar[0], ar[1]
	}
	main, _ := e.Form.Commands.Get(cmd)
	out := []string{}
	for _, h := range append(append(slices.Clone(before), main), after...) {
		if h != "" && e.Procs.Has(py.Lower(h)) {
			out = append(out, py.Lower(h))
		}
	}
	return out
}

// ItemActionMethod – item_action_method: Элемент.ПолучитьДействие(Событие) → имя процедуры ("" – нет);
// Элемент.УстановитьДействие(Событие, Действие) – дальше событие зовёт эту процедуру (ERP: подписка на изменение полей
// записанного документа подменяет их ПриИзменении своим обработчиком).
func (e *Engine) ItemActionMethod(key, method string, vals []base.Value, st *base.State) base.Value {
	var x0 base.Value
	if len(vals) > 0 {
		x0 = vals[0]
	}
	ev := itemsEvent(x0)
	if method == "получитьдействие" || method == "getaction" {
		if ev == "" {
			return base.U
		}
		return e.ItemAction(key, ev, st)
	}
	if ev != "" {
		var act base.Value = ""
		if len(vals) > 1 {
			act = vals[1]
		}
		if _, ok := act.(string); !ok {
			act = base.U
		}
		st.Put(st.Items, key, itemsWith(itemsProps(st, key), "\x00on:"+ev, act))
	}
	return nil
}

// ---------- элементы, которые создаёт код ----------

// XmlProp – xml_prop: Свойство элемента Form.xml, которое читает код (ИмяКоманды, ПутьКДанным, Ширина, Группировка...):
// значение из Form.xml, нет тега – значение по умолчанию; свойство, которого исполнение не знает, – неизвестно.
func (e *Engine) XmlProp(it *base.FormItem, key string) base.Value {
	spec, ok := base.XmlProps.Get(key)
	if !ok {
		return base.U
	}
	x, ok := it.XML.Get(spec.Tag)
	if !ok {
		return spec.Default
	}
	switch spec.Kind {
	case "str":
		return x
	case "cmd":
		if strings.HasPrefix(x, "Form.Command.") {
			parts := strings.Split(x, ".")
			return parts[len(parts)-1]
		}
		return x
	case "num":
		var f float64
		if err := py.Catch(func() { f = py.ParseFloat(x) }); err != nil {
			if err.Type == "ValueError" {
				return base.U
			}
			panic(err)
		}
		return base.Norm(f)
	case "bool":
		return x == "true"
	}
	return &base.SysVal{Enum: spec.Kind, Name: base.Get(base.XmlEnum, x, py.Lower(x))}
}

// Exists – exists: Элемент есть в пути: из Form.xml или создан кодом, не удалён; U – неизвестно (создан или удалён в
// одной ветке неизвестного условия).
func (e *Engine) Exists(key string, st *base.State) base.Value {
	props := itemsProps(st, key)
	d := itemsGet(props, "\x00del", false)
	if !e.Form.Items.Has(key) {
		n := itemsGet(props, "\x00new", nil)
		if n == nil {
			return false
		}
		if _, ok := n.(string); !ok {
			return base.U
		}
	}
	if b, ok := d.(bool); ok {
		return !b
	}
	return base.U
}

// MayBeKid – may_be_kid: Элемент, созданный кодом с неизвестным родителем (props – его свойства в пути), – может ли он
// быть подчинённым key. У колонок таблицы (сама таблица, группа колонок в ней) подчинённые – только поля с путём к
// данным этой таблицы: группа, кнопка, декорация и поле других данных её колонкой не бывают (иначе любой такой
// элемент библиотеки делал бы неизвестным состав колонок каждой таблицы).
func (e *Engine) MayBeKid(props *Dict, key string) bool {
	var table *base.FormItem
	for k := key; k != ""; {
		it, ok := e.Form.Items.Get(k)
		if !ok || it == nil || it.Tag != "ColumnGroup" && it.Tag != "Table" {
			break
		}
		if it.Tag == "Table" {
			table = it
			break
		}
		k = it.Parent
	}
	if table == nil {
		return true
	}
	if n, ok := itemsGet(props, "\x00new", nil).(string); ok && n != "field" {
		return false
	}
	dp := itemsGet(props, "p:путькданным", base.Missing)
	tp, _ := table.XML.Get("DataPath")
	tpath := py.Lower(tp)
	if s, ok := dp.(string); ok {
		return tpath != "" && strings.HasPrefix(py.Lower(s), tpath+".")
	}
	return dp != base.Missing // путь неизвестен – может быть колонкой; не задан – не колонка
}

// ParentOf – parent_of: Родитель элемента в пути: ключ, "" – форма, U – неизвестно.
func (e *Engine) ParentOf(key string, st *base.State) base.Value {
	if v, ok := itemsProps(st, key).Get("\x00parent"); ok {
		return v
	}
	if it, ok := e.Form.Items.Get(key); ok {
		return it.Parent
	}
	return base.U
}

// itemsPlaced – элемент, переставленный или созданный кодом (kids_of): порядок записи, ключ, сосед.
type itemsPlaced struct {
	seq    int64
	key    string
	before base.Value
}

// itemsBig – 1 << 60: порядок записи, который неизвестен.
const itemsBig = int64(1) << 60

// KidsOf – kids_of: Подчинённые элементы в пути по порядку → (ключи, есть ли неизвестные): из Form.xml – без
// перенесённых и удалённых, затем перенесённые и созданные кодом – перед указанным соседом или в конец, в порядке
// записи.
func (e *Engine) KidsOf(key string, st *base.State) ([]string, bool) {
	var kids []string
	if key != "" {
		if it, ok := e.Form.Items.Get(key); ok {
			kids = it.Kids
		}
	} else {
		kids = e.Form.Roots
	}
	unsure := false
	order := []string{}
	for _, k := range kids {
		ex, par := e.Exists(k, st), e.ParentOf(k, st)
		if itemsProps(st, k).Has("\x00seq") {
			continue // переставлен – на своё место ниже
		}
		ps, isStr := par.(string)
		unsure = unsure || ex == base.U || !isStr
		if ex == true && isStr && ps == key {
			order = append(order, k)
		}
	}
	var placed []itemsPlaced
	for k, v := range st.Items.All() {
		props, _ := v.(*Dict)
		if !props.Has("\x00seq") {
			continue
		}
		ex := e.Exists(k, st)
		par, _ := props.Get("\x00parent")
		ps, isStr := par.(string)
		if !isStr || ex == base.U {
			unsure = unsure || isStr && ps == key || !isStr && e.MayBeKid(props, key)
			continue
		}
		if ex == true && ps == key {
			seq, _ := props.Get("\x00seq")
			n, ok := seq.(int64)
			if !ok {
				n = itemsBig
			}
			placed = append(placed, itemsPlaced{n, k, itemsGet(props, "\x00before", nil)})
		}
	}
	slices.SortFunc(placed, func(a, b itemsPlaced) int {
		if a.seq != b.seq {
			if a.seq < b.seq {
				return -1
			}
			return 1
		}
		return strings.Compare(a.key, b.key)
	})
	for _, p := range placed {
		if b, ok := p.before.(string); ok && slices.Contains(order, b) {
			i := slices.Index(order, b)
			order = slices.Insert(order, i, p.key)
		} else {
			unsure = unsure || p.before == base.U
			order = append(order, p.key)
		}
	}
	return order, unsure
}

// ItemArg – item_arg: Родитель (parent) или сосед из аргумента Добавить/Вставить/Переместить: ключ элемента; родитель
// не указан или форма – "", сосед не указан – nil (None); U – неизвестно.
func (e *Engine) ItemArg(x base.Value, parent bool) base.Value {
	if x == nil || x == base.Missing {
		if parent {
			return ""
		}
		return nil
	}
	if it, ok := x.(*base.Item); ok && it.Key != "" {
		return it.Key
	}
	if sp, ok := x.(*base.Sp); ok && parent && sp.Kind == "form" {
		return ""
	}
	return base.U
}

// itemsSimple – xml_types: простые типы ОписанияТипов → типы Form.xml.
var itemsSimple = itemsDictS("булево", "xs:boolean", "строка", "xs:string", "число", "xs:decimal", "дата", "xs:dateTime",
	"списокзначений", "v8:ValueListType", "стандартныйпериод", "v8:StandardPeriod",
	"таблицазначений", "v8:ValueTable", "уникальныйидентификатор", "v8:UUID")

// itemsRefs – {v: k for k, v in _XML_REF.items()}: тип ссылки → тип Form.xml (повтор – последний).
var itemsRefs = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, v := range base.XmlRef.All() {
		d.Set(v, k)
	}
	return d
}()

// XmlTypes – xml_types: ОписаниеТипов реквизита, добавленного кодом → типы Form.xml (xs:boolean,
// cfg:CatalogRef.Имя...): имя объекта ссылки – как в метаданных (каталог модулей); тип, которого Form.xml не знает,
// пропускается.
func (e *Engine) XmlTypes(td base.Value) []string {
	out := []string{}
	t, ok := td.(*base.TypeDesc)
	if !ok {
		return out
	}
	for _, n := range t.Names {
		head, rest, _ := strings.Cut(n, ".")
		ref, isRef := itemsRefs.Get(head)
		if s, ok := itemsSimple.Get(n); ok {
			out = append(out, s)
		} else if isRef && rest != "" {
			kind := ref[:len(ref)-3]
			if proper, _ := e.Catalog.Objects.Get(kind + "." + rest); proper != "" {
				out = append(out, "cfg:"+ref+"."+proper)
			}
		}
	}
	return out
}

// ItemsMethod – items_method: Методы коллекции Элементы: Найти, Добавить, Вставить, Переместить, Удалить.
func (e *Engine) ItemsMethod(key string, v []base.Value, st *base.State) base.Value {
	arg := func(i int) base.Value {
		if len(v) > i {
			return v[i]
		}
		return nil
	}
	var n base.Value = base.U
	if len(v) > 0 {
		n = v[0]
	}
	switch key {
	case "найти", "find":
		s, ok := n.(string)
		if !ok {
			return base.U
		}
		switch e.Exists(py.Lower(s), st) {
		case true:
			return &base.Item{Key: py.Lower(s)}
		case false:
			if e.extUnnamedMaybe(py.Lower(s), st) { // (base.Ext) ext_items.go
				return base.U
			}
			return nil
		}
		return base.U
	case "добавить", "add", "вставить", "insert":
		s, ok := n.(string)
		if !ok || s == "" {
			e.Unnamed++
			par, ok := e.ItemArg(arg(2), true).(string)
			if !ok {
				par = "?"
			}
			c, _ := e.UnnamedIn.Get(par)
			e.UnnamedIn.Set(par, c+1)
			return &base.Item{}
		}
		k := py.Lower(s)
		if (e.Form.Items.Has(k) || itemsGet(itemsProps(st, k), "\x00new", nil) != nil) && e.Exists(k, st) != false {
			// имя занято (или неизвестно, удалён ли): платформа выдаст ошибку, форма не меняется; удалённый
			// (Элементы.Удалить) имя освобождает – новый элемент с тем же именем (ERP: колонки кросс-таблицы плана
			// пересоздаются при смене периодов – сначала удалить, затем добавить с теми же именами)
			return &base.Item{Key: k}
		}
		var t base.Value = base.U
		if len(v) > 1 {
			t = v[1]
		}
		kind := "?"
		if tv, ok := t.(*base.TypeV); ok {
			kind = base.Get(base.NewKinds, tv.Name, "?")
		}
		var before base.Value
		if key == "вставить" || key == "insert" {
			before = e.ItemArg(arg(3), false)
		}
		par := e.ItemArg(arg(2), true)
		st.Put(st.Items, k, NewDict("\x00new", kind, "\x00name", s, "\x00parent", par, "\x00before", before,
			"\x00seq", e.sh.Rt.NextSeq(), "\x00del", false))
		if e.Trace != nil {
			pn := ""
			if ps, ok := par.(string); ok {
				pn = ps
				if it, ok := e.Form.Items.Get(ps); ok {
					pn = it.Name
				}
			}
			tk := kind
			if tk == "?" {
				tk = ""
			}
			e.Trace.Add("элемент", s, NewDict("kind", tk, "parent", pn))
		}
		return &base.Item{Key: k}
	case "переместить", "move":
		if it, ok := n.(*base.Item); ok && it.Key != "" {
			cur := itemsProps(st, it.Key)
			st.Put(st.Items, it.Key, itemsWith(cur, "\x00parent", e.ItemArg(arg(1), true),
				"\x00before", e.ItemArg(arg(2), false), "\x00seq", e.sh.Rt.NextSeq()))
		}
		return nil
	case "удалить", "delete":
		if it, ok := n.(*base.Item); ok && it.Key != "" {
			st.Put(st.Items, it.Key, itemsWith(itemsProps(st, it.Key), "\x00del", true))
		}
		return nil
	}
	return nil
}

// itemsCount – d.get(k, 0) счётчика.
func itemsCount(d *Dict, k string) int {
	v, _ := d.Get(k)
	n, _ := v.(int)
	return n
}

// Tree – tree: Что код поменял в дереве элементов (formxml.apply_tree): добавленные (с видом, родителем, соседом и
// свойствами), перенесённые, удалённые; реквизиты, добавленные кодом. Неизвестное ничего не решает: элемент,
// добавленный в одной ветке неизвестного условия или без известного имени, типа, родителя, не рисуется (skipped: в
// Form.xml его нет); перенесённый в одной ветке остаётся на месте из Form.xml (unplaced), удалённый в одной ветке – на
// месте, видимость не вычислена (unknown); добавленный с неизвестным соседом – в конце родителя. Удалённая группа
// удаляет и подчинённые (как в 1С). Панель пользовательских настроек отчёта (settings_items) – снимок метода
// платформы: элементы, которые метод создал, а код после него переложил или удалил так, что место не вычислено,
// рисуются, как их создал метод (snapshot).
func (e *Engine) Tree(st *base.State, unknown *[]string) *Dict {
	attrs := []any{}
	for _, a := range e.AddedAttrs.Values() {
		attrs = append(attrs, a)
	}
	t := &itemsTree{add: []*Dict{}, move: []*Dict{}, del: []any{}, unplaced: []any{}, snapshot: []any{},
		props: []any{}, skippedIn: NewDict(), skipped: e.Unnamed}
	nameOf := func(k string) base.Value {
		if it, ok := e.Form.Items.Get(k); ok {
			return it.Name
		}
		return itemsGet(itemsProps(st, k), "\x00name", nil)
	}
	for k, n := range e.UnnamedIn.All() {
		parName := k
		if k != "" && k != "?" {
			parName = "?"
			if s, ok := nameOf(k).(string); ok && s != "" {
				parName = s
			}
		}
		t.skippedIn.Set(parName, itemsCount(t.skippedIn, parName)+n)
	}
	var alive func(k string, depth int) base.Value
	alive = func(k string, depth int) base.Value {
		if k == "" {
			return true
		}
		ex := e.Exists(k, st)
		if ex != true || depth > 50 {
			if ex != true {
				return ex
			}
			return base.U
		}
		if par, ok := e.ParentOf(k, st).(string); ok {
			return alive(par, depth+1)
		}
		return base.U
	}
	skipped := py.NewDict[string, string]() // не нарисованные: ключ → родитель
	for k, v := range st.Items.All() {
		props, _ := v.(*Dict)
		it, isXML := e.Form.Items.Get(k)
		var name base.Value
		if isXML {
			name = it.Name
		} else {
			name = itemsGet(props, "\x00name", nil)
		}
		if isXML && slices.ContainsFunc(props.Keys(), func(p string) bool { return strings.HasPrefix(p, "p:") }) {
			// свойства элемента Form.xml, которые поставил код (группировка, ширина, отображение...)
			sel := NewDict()
			for p, x := range props.All() {
				if strings.HasPrefix(p, "p:") && e.sh.Rt.Jv(x, e.XmlProp(it, p[2:])) == base.U {
					sel.Set(p, x)
				}
			}
			if own := base.PropsOfRec(sel); own.Len() > 0 {
				t.props = append(t.props, NewDict("name", name, "props", own))
			}
		}
		sname, isStr := name.(string)
		if !isStr || !props.Has("\x00seq") && !props.Has("\x00del") {
			continue
		}
		ex := e.Exists(k, st)
		par, before := itemsGet(props, "\x00parent", nil), itemsGet(props, "\x00before", nil)
		if ex == false {
			if isXML {
				t.del = append(t.del, sname)
			}
			continue
		}
		var parent base.Value
		ps, parStr := par.(string)
		if parStr {
			if ps == "" {
				parent = ""
			} else {
				parent = nameOf(ps)
			}
		}
		var bname base.Value
		if bs, ok := before.(string); ok {
			bname = nameOf(bs)
		}
		seq := itemsBig
		if s, ok := itemsGet(props, "\x00seq", nil).(int64); ok {
			seq = s
		}
		place := NewDict("name", sname, "parent", parent, "before", bname, "seq", seq)
		if isXML {
			if ex == base.U {
				*unknown = append(*unknown, sname) // удалён в одной ветке
			} else if props.Has("\x00seq") {
				if parent == nil || before == base.U {
					t.unplaced = append(t.unplaced, sname) // перенесён в одной ветке: место – как в Form.xml
				} else {
					t.move = append(t.move, place)
				}
			}
			continue
		}
		n := itemsGet(props, "\x00new", nil)
		var up base.Value = base.U
		if parStr {
			up = alive(ps, 0)
		}
		if up == false {
			continue // удалён вместе с группой
		}
		ns, newStr := n.(string)
		if ex == base.U || !newStr || ns == "?" || parent == nil || up == base.U {
			t.skipped++
			parName := "?"
			if p, ok := parent.(string); ok {
				parName = p
			}
			skipped.Set(k, parName)
			t.skippedIn.Set(parName, itemsCount(t.skippedIn, parName)+1)
			continue
		}
		pr := base.PropsOfRec(props)
		if ns == "button" {
			own, title := e.CmdProps(itemsGet(props, "p:имякоманды", nil), st)
			merged := own.Copy()
			for p, x := range pr.All() {
				merged.Set(p, x)
			}
			pr = merged
			if _, ok := itemsGet(props, "заголовок", nil).(string); title != "" && !ok {
				place.Set("cmd_title", title) // заголовок кнопки – у её команды
			}
		}
		add := place.Copy()
		add.Set("kind", ns)
		add.Set("props", pr)
		t.add = append(t.add, add)
	}
	e.RestoreSnapshot(t, st, nameOf, alive, skipped)
	for _, l := range [][]*Dict{t.add, t.move} {
		slices.SortStableFunc(l, func(a, b *Dict) int {
			// seq – всегда целое: порядок записи, 1 << 60 – неизвестен; у снимка – номер при создании
			x, _ := a.Get("seq")
			y, _ := b.Get("seq")
			switch {
			case base.Lt(x, y):
				return -1
			case base.Lt(y, x):
				return 1
			}
			return 0
		})
	}
	add, move := make([]any, len(t.add)), make([]any, len(t.move))
	for i, x := range t.add {
		add[i] = x
	}
	for i, x := range t.move {
		move[i] = x
	}
	return NewDict("add", add, "move", move, "delete", t.del, "attrs", attrs, "skipped", t.skipped,
		"unplaced", t.unplaced, "snapshot", t.snapshot, "props", t.props, "skipped_in", t.skippedIn)
}

// itemsTree – out метода tree, пока он собирается.
type itemsTree struct {
	add, move                      []*Dict
	del, unplaced, snapshot, props []any
	skippedIn                      *Dict
	skipped                        int
}

// itemsPanel – self.panel: снимок метода СоздатьЭлементыФормыПользовательскихНастроек (settings_items) – «snapshot»
// (ключ элемента → его свойства, *py.Dict[string, *Dict] или *Dict), «group» (*Dict | nil), «parent».
func itemsPanel(p *Dict) (snap []struct {
	k string
	r *Dict
}, grp *Dict, parent base.Value) {
	if p == nil {
		return
	}
	switch s := dictGet(p, "snapshot").(type) {
	case *py.Dict[string, *Dict]:
		for k, r := range s.All() {
			snap = append(snap, struct {
				k string
				r *Dict
			}{k, r})
		}
	case *Dict:
		for k, r := range s.All() {
			d, _ := r.(*Dict)
			snap = append(snap, struct {
				k string
				r *Dict
			}{k, d})
		}
	}
	grp, _ = dictGet(p, "group").(*Dict)
	return snap, grp, dictGet(p, "parent")
}

// RestoreSnapshot – restore_snapshot: Снимок метода СоздатьЭлементыФормыПользовательскихНастроек (settings_items):
// элементы, которых к концу открытия нет на месте (код переложил или удалил их, а перекладку исполнение не
// повторяет), рисуются, как их создал метод, – в той же группе; группа, созданная кодом и потом удалённая, – тоже по
// снимку.
func (e *Engine) RestoreSnapshot(t *itemsTree, st *base.State, nameOf func(string) base.Value,
	alive func(string, int) base.Value, skipped *py.Dict[string, string]) {
	snap, grp, pk := itemsPanel(e.Panel)
	drawn := map[any]bool{}
	for _, r := range t.add {
		n, _ := r.Get("name")
		drawn[base.KeyOf(n)] = true
	}
	var lost []struct {
		k string
		r *Dict
	}
	for _, x := range snap {
		n, _ := x.r.Get("\x00name")
		if !drawn[base.KeyOf(n)] {
			lost = append(lost, x)
		}
	}
	if len(lost) == 0 {
		return
	}
	var parent base.Value
	pks, pkStr := pk.(string)
	switch {
	case pkStr && alive(pks, 0) == true:
		if pks == "" {
			parent = ""
		} else {
			parent = nameOf(pks)
		}
	case grp != nil && drawn[base.KeyOf(itemsGet(grp, "\x00name", nil))]:
		parent = itemsGet(grp, "\x00name", nil)
	case grp != nil:
		gp := itemsGet(grp, "\x00parent", nil)
		var gparent base.Value = ""
		if gs, ok := gp.(string); ok && alive(gs, 0) == true {
			if gs != "" {
				gparent = nameOf(gs)
			}
		}
		gname := itemsGet(grp, "\x00name", nil)
		t.add = append(t.add, NewDict("name", gname, "kind", itemsGet(grp, "\x00new", nil), "before", nil,
			"parent", gparent, "seq", itemsGet(grp, "\x00seq", nil), "props", base.PropsOfRec(grp)))
		t.snapshot = append(t.snapshot, gname)
		parent = gname
	default:
		return
	}
	for _, x := range lost {
		name := itemsGet(x.r, "\x00name", nil)
		t.add = append(t.add, NewDict("name", name, "kind", itemsGet(x.r, "\x00new", nil), "parent", parent,
			"before", nil, "seq", itemsGet(x.r, "\x00seq", nil), "props", base.PropsOfRec(x.r)))
		t.snapshot = append(t.snapshot, name)
		if sk, ok := skipped.Get(x.k); ok {
			t.skipped--
			n := itemsCount(t.skippedIn, sk) - 1
			if n > 0 {
				t.skippedIn.Set(sk, n)
			} else {
				t.skippedIn.Delete(sk)
			}
		}
	}
	e.Note("панель настроек отчёта – снимок метода платформы СоздатьЭлементыФормыПользовательскихНастроек: " +
		"элементов " + strconv.Itoa(len(lost)) + ", как их создал метод; куда их потом переложил код, не вычислено")
}
