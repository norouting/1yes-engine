// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"github.com/1yes-pro/engine/internal/py"
)

// ---------- таблица и дерево значений ----------

// Vt – _vt: новая ТаблицаЗначений: колонки (Колонки) и строки (скрыты от кода, «\x00rows»).
func (rt *Rt) Vt(cols []Value) *Coll {
	vt := rt.Pobj("vt", []NV{{"Колонки", rt.Plist("vtcol", cols, false, false)}}, false)
	vt.B.P().Set("\x00rows", H(rt.Plist("vtrow", nil, false, false)))
	return vt
}

// Vtree – _vtree: новое ДеревоЗначений (пример мастера): колонки и строки верхнего уровня – как у таблицы значений;
// Строки дерева – оно само. Строки строки дерева – такая же коллекция с общими колонками, её родитель – эта строка.
func (rt *Rt) Vtree(cols []Value) *Coll {
	t := rt.Vt(cols)
	t.B.P().Set("\x00tree", H(t))
	t.B.P().Set("\x00parent", H(nil))
	return t
}

// RowsView – _RowsView: строки для поиска (Engine.vt_match) не из тела коллекции: строки дерева с подчинёнными.
type RowsView struct {
	D       []Value
	Partial int8
}

// DcNode – запись набора данных схемы для компоновки (_dc_node): V – значения по колонкам и путям полей набора, C –
// вычисленные поля, Kids – подчинённые записи рекурсивной связи.
type DcNode struct {
	V    *py.Dict[string, Value]
	C    *py.Dict[string, Value]
	Kids []*DcNode
}

// NewDcNode – _dc_node(ds, vals): fields – поля набора (путь, поле), vals – колонки запроса (объекта) в нижнем
// регистре.
func NewDcNode(fields [][2]string, vals *py.Dict[string, Value]) *DcNode {
	v := vals.Copy()
	for _, f := range fields {
		if x, ok := vals.Get(py.Lower(f[1])); ok {
			v.Set(py.Lower(f[0]), x)
		}
	}
	return &DcNode{V: v, C: py.NewDict[string, Value]()}
}

// InTree – _in_tree: коллекция строк дерева значений (само дерево или строки его строки) → дерево; иначе nil.
func InTree(c Value, st *State) *Coll {
	x, ok := c.(*Coll)
	if !ok || x.Kind != "p:vt" {
		return nil
	}
	if e, ok := Bd(x, st).P().Get("\x00tree"); ok {
		t, _ := e.V.(*Coll)
		return t
	}
	return nil
}

// TreeOf – _tree_of: дерево строки дерева или коллекции его строк; иначе nil.
func TreeOf(c Value, st *State) *Coll {
	if x, ok := c.(*Coll); ok && x.Kind == "p:vtrow" {
		e, ok := Bd(x, st).P().Get("\x00vt")
		if !ok {
			py.Throw("KeyError", py.ReprStr("\x00vt"))
		}
		c = e.V
	}
	return InTree(c, st)
}

// FormTree – _form_tree: дерево данных формы (ДанныеФормыДерево): дерево значений с отметкой «\x00fdt».
func FormTree(c Value, st *State) bool {
	t := TreeOf(c, st)
	return t != nil && Bd(t, st).P().Has("\x00fdt")
}

// AttrInitial – _attr_initial: значение реквизита формы при создании формы: пустое значение типа; таблица значений
// – пустая, с колонками из Form.xml.
func (rt *Rt) AttrInitial(a *FormAttr) Value {
	if len(a.Types) == 1 && a.Types[0] == "v8:ValueTable" {
		var cols []Value
		for _, c := range a.Cols {
			td, _ := Td(c.Types).(*TypeDesc)
			cols = append(cols, rt.VtCol(c.Name, td, c.Title))
		}
		return rt.Vt(cols)
	}
	return EmptyValue(a.Types)
}

// VtCol – _vt_col: колонка таблицы значений (td nil – любой тип).
func (rt *Rt) VtCol(name string, td *TypeDesc, title Value) *Coll {
	var t Value = td
	if td == nil {
		t = &TypeDesc{}
	}
	if _, ok := title.(string); !ok {
		title = ""
	}
	return rt.Pobj("vtcol", []NV{{"Имя", name}, {"ТипЗначения", t}, {"Заголовок", title}}, false)
}

// VtRows – _vt_rows: строки таблицы значений (коллекция «p:list:vtrow»).
func VtRows(vt *Coll, st *State) *Coll {
	e, ok := Bd(vt, st).P().Get("\x00rows")
	if !ok {
		py.Throw("KeyError", py.ReprStr("\x00rows"))
	}
	return e.V.(*Coll)
}

// VtMaybe – _vt_maybe: строка таблицы значений «может быть»: известная строка, про которую неизвестно, есть ли она в
// таблице (прошла ли отбор; добавлена не во всех путях – номер в «может быть» списка строк).
func VtMaybe(r Value, st *State) bool {
	c, ok := r.(*Coll)
	if !ok {
		return false
	}
	d := Bd(c, st).P()
	if d.Has("\x00maybe") {
		return true
	}
	e, ok := d.Get("\x00vt")
	vt, isColl := e.V.(*Coll)
	if !ok || !isColl {
		return false
	}
	rows, ok := Bd(vt, st).P().Get("\x00rows")
	rc, isColl := rows.V.(*Coll)
	if !ok || !isColl {
		return false
	}
	rb := Bd(rc, st)
	if rb.Partial != MB || rb.Mk.Len() == 0 {
		return false
	}
	l := rb.L().V
	for _, i := range rb.Mk.Values() {
		if n := IntIdx(i); n < len(l) && Is(l[n], r) {
			return true
		}
	}
	return false
}

// VtState – _vt_state: строки таблицы → (строки, есть ли неизвестное в составе: неполнота или строки «может быть»).
func VtState(rows *Coll, st *State) ([]Value, bool) {
	b := Bd(rows, st)
	l := b.L().V
	if b.Partial != 0 {
		return l, true
	}
	for _, r := range l {
		if VtMaybe(r, st) {
			return l, true
		}
	}
	return l, false
}

// ItemsList – _items_list: элементы коллекции структуры компоновки (список «p:list:struct»).
func ItemsList(c *Coll, st *State) *Coll {
	e, ok := Bd(c, st).P().Get("\x00items")
	if !ok {
		py.Throw("KeyError", py.ReprStr("\x00items"))
	}
	return e.V.(*Coll)
}

// VtColumn – _vt_column: колонка таблицы значений по имени в нижнем регистре или nil.
func VtColumn(vt *Coll, key string, st *State) *Coll {
	cols, _ := Prop(vt, "колонки", U, st).(*Coll)
	for _, c := range Bd(cols, st).L().V {
		if n, ok := Prop(c, "имя", U, st).(string); ok && lowerIn(st, n) == key {
			return c.(*Coll)
		}
	}
	return nil
}

// VtRow – _vt_row: новая строка: у колонки одного типа – его пустое значение или новый объект.
func (rt *Rt) VtRow(vt *Coll, st *State) *Coll {
	row := rt.NewColl("p:vtrow", PropsOf("\x00vt", H(vt)), 0, false)
	d := row.B.P()
	cols, _ := Prop(vt, "колонки", U, st).(*Coll)
	d.Grow(Bd(cols, st).L().Len())
	for _, c := range Bd(cols, st).L().V {
		if n, ok := Prop(c, "имя", U, st).(string); ok {
			d.Set(rt.LowerKey(n), E(n, rt.Default(Prop(c, "типзначения", U, st))))
		}
	}
	return row
}

// Default – _default: значение по умолчанию описания типов: один тип – его пустое значение или новый объект; иначе
// Неопределено.
func (rt *Rt) Default(td Value) Value {
	t, ok := td.(*TypeDesc)
	if !ok || len(t.Names) != 1 {
		return nil
	}
	n := t.Names[0]
	switch n {
	case "строка":
		// строка фиксированной длины: пустое значение – пробелы
		var fixed, length Value
		for _, x := range t.Quals {
			switch x.K {
			case "fixed":
				fixed = x.V
			case "length":
				length = x.V
			}
		}
		if truthy(fixed) && truthy(length) {
			return strings.Repeat(" ", max(0, IntIdx(IntOf(length))))
		}
		return ""
	case "число":
		return int64(0)
	case "булево":
		return false
	case "дата":
		return EmptyDate
	case "уникальныйидентификатор":
		return ZeroUid
	case "массив":
		return rt.Empty("array")
	case "структура":
		return rt.Empty("struct")
	case "соответствие":
		return rt.Empty("map")
	case "отборкомпоновкиданных":
		return rt.Pobj("filter", []NV{{"Элементы", rt.Plist("filter", nil, false, false)}}, false)
	case "списокзначений":
		return rt.Plist("vl", nil, false, false)
	case "таблицазначений":
		return rt.Vt(nil)
	}
	head, _, _ := strings.Cut(n, ".")
	for _, v := range KindRef.Values() {
		if v == head && strings.Contains(n, ".") {
			return &Ref{Kind: "empty", Type: n}
		}
	}
	return nil
}

// ---------- описание типов ----------
// Большие описания типов (все ссылки конфигурации – тысячи имён; ОписаниеТипаВсеСсылки собирает их на каждый вызов
// ЭтоСсылка): части неизменяемы (ОписаниеТипов, фиксированный массив) – одинаковые части дают тот же результат, а
// Типы() и СодержитТип не перебирают тысячи имён заново. Тождество кортежа Python – тождество массива среза Go.

// seqID – тождество кортежа или списка Python: начало массива и длина среза.
type seqID struct {
	p unsafe.Pointer
	n int
}

func namesID(xs []string) seqID { return seqID{unsafe.Pointer(unsafe.SliceData(xs)), len(xs)} }
func listID(xs []Value) seqID   { return seqID{unsafe.Pointer(unsafe.SliceData(xs)), len(xs)} }

// tdParts – запись _TD_TYPES: список TypeV для Типы() (общий: фиксированный массив) и множество имён.
type tdParts struct {
	types []Value
	names map[string]bool
}

// tdHit – запись _TD_MEMO: крупные части (по тождеству) и результат.
type tdHit struct {
	big []seqID
	res *TypeDesc
}

// TdParts – _td_parts: (список TypeV, множество имён) описания – одни и те же, пока жив кортеж имён.
func (rt *Rt) TdParts(names []string) ([]Value, map[string]bool) {
	id := namesID(names)
	hit, ok := rt.tdType[id]
	if !ok {
		hit = tdParts{make([]Value, len(names)), make(map[string]bool, len(names))}
		for i, n := range names {
			hit.types[i] = &TypeV{n}
			hit.names[n] = true
		}
		rt.tdType[id] = hit
	}
	return hit.types, hit.names
}

// Typedesc – _typedesc: Новый ОписаниеТипов(Типы | Описание[, ДобавляемыеТипы]): имена типов. Ключ кеша – как кортеж
// Python: крупная часть – тождество, мелкая – её элементы (имя у TypeV, иначе сам элемент).
func (rt *Rt) Typedesc(vals []Value, st *State) *TypeDesc {
	type part struct {
		id    seqID
		names []string // имена описания (элементы ключа – строки; без среза Value: тысячи имён на каждый вызов)
		elems []Value  // элементы фиксированного массива
	}
	var parts []part
	size := 0
	for _, v := range vals[:min(2, len(vals))] {
		if td, ok := v.(*TypeDesc); ok {
			parts = append(parts, part{id: namesID(td.Names), names: td.Names})
			size += len(td.Names)
		} else if c, ok := v.(*Coll); ok && c.Kind == "farray" {
			if st == nil {
				py.Throw("AttributeError", "'NoneType' object has no attribute 'r'")
			}
			l := st.R(c).L().V
			parts = append(parts, part{id: listID(l), elems: l})
			size += len(l)
		} else {
			parts = nil
			break
		}
	}
	var key string
	var big []seqID
	if len(parts) > 0 && size > bigTD && len(vals) <= 2 {
		var sb strings.Builder
		est := 0
		for _, p := range parts {
			est += tdKeyLen(p.id.n, p.names, p.elems)
		}
		sb.Grow(est)
		for _, p := range parts {
			if p.id.n > bigTD {
				sb.WriteString("id:" + strconv.FormatUint(uint64(uintptr(p.id.p)), 16) + ":" + strconv.Itoa(p.id.n) + ";")
				big = append(big, p.id)
				continue
			}
			sb.WriteString("v:(")
			for _, n := range p.names {
				tdKeyStr(&sb, n)
			}
			for _, y := range p.elems {
				switch x := y.(type) {
				case *TypeV:
					tdKeyStr(&sb, x.Name)
				case string:
					tdKeyStr(&sb, x)
				default:
					sb.WriteString(keyText(y))
					sb.WriteByte(',')
				}
			}
			sb.WriteString(");")
		}
		key = sb.String()
		if hit, ok := rt.tdMemo[key]; ok && len(hit.big) == len(big) {
			same := true
			for i := range big {
				same = same && hit.big[i] == big[i]
			}
			if same {
				return hit.res
			}
		}
	}
	res := rt.typedesc(vals, st)
	if key != "" {
		rt.tdMemo[key] = tdHit{big, res}
	}
	return res
}

// tdKeyLen – примерная длина части ключа Typedesc (место в строителе сразу, без удвоений на тысячах имён).
func tdKeyLen(n int, names []string, elems []Value) int {
	if n > bigTD {
		return 48
	}
	k := 8
	for _, s := range names {
		k += len(s) + 6
	}
	for _, y := range elems {
		if t, ok := y.(*TypeV); ok {
			k += len(t.Name) + 6
		} else {
			k += 24
		}
	}
	return k
}

// tdKeyStr – строка в ключе Typedesc: «"», длина, «:», сама строка (keyText строки – strconv.Quote, у значений других
// видов текст ключа с «"» не начинается; длина вместо экранирования – ключ однозначен, а Quote на каждый вызов был
// заметной долей formcode).
func tdKeyStr(sb *strings.Builder, s string) {
	sb.WriteByte('"')
	sb.WriteString(strconv.Itoa(len(s)))
	sb.WriteByte(':')
	sb.WriteString(s)
	sb.WriteByte(',')
}

// typedesc – _typedesc_. Имена – сразу без повторов (первое вхождение), в срез по числу имён частей; повторы
// большого списка – по множеству прогона (rt.tdSeen, очищается на каждый вызов), малого – перебором.
func (rt *Rt) typedesc(vals []Value, st *State) *TypeDesc {
	vs := vals[:min(2, len(vals))]
	n := 0 // имён самое большее
	for _, v := range vs {
		switch x := v.(type) {
		case string:
			n += strings.Count(x, ",") + 1
		case *TypeDesc:
			n += len(x.Names)
		case *TypeV:
			n++
		case *Coll:
			if (x.Kind == "array" || x.Kind == "farray") && st != nil {
				n += len(st.R(x).L().V)
			}
		}
	}
	u := tdUniq{names: make([]string, 0, n)}
	if n > 16 {
		if rt.tdSeen == nil {
			rt.tdSeen = map[string]struct{}{}
		}
		clear(rt.tdSeen)
		u.seen = rt.tdSeen
	}
	for _, v := range vs {
		switch x := v.(type) {
		case string:
			for s := range strings.SplitSeq(x, ",") {
				if py.Strip(s) != "" {
					u.add(TypeName(s))
				}
			}
		case *TypeDesc:
			for _, name := range x.Names {
				u.add(name)
			}
		case *TypeV:
			u.add(x.Name)
		case *Coll:
			if x.Kind == "array" || x.Kind == "farray" {
				if st == nil {
					py.Throw("AttributeError", "'NoneType' object has no attribute 'r'")
				}
				for _, y := range st.R(x).L().V {
					if t, ok := y.(*TypeV); ok {
						u.add(t.Name)
					}
				}
			}
		}
	}
	return &TypeDesc{u.names, rt.TdQualsOf(vals, st)}
}

// tdUniq – имена без повторов в порядке первого вхождения: seen nil – поиск перебором (имён немного).
type tdUniq struct {
	names []string
	seen  map[string]struct{}
}

func (u *tdUniq) add(n string) {
	if u.seen == nil {
		if !slices.Contains(u.names, n) {
			u.names = append(u.names, n)
		}
		return
	}
	if _, ok := u.seen[n]; !ok {
		u.seen[n] = struct{}{}
		u.names = append(u.names, n)
	}
}

// TdQualsOf – _td_quals: квалификаторы из параметров Новый ОписаниеТипов (КвалификаторыЧисла, КвалификаторыСтроки,
// КвалификаторыДаты; у исходного описания – его) → TypeDesc.Quals: известные (числа и Булево), по ключу.
func (rt *Rt) TdQualsOf(vals []Value, st *State) []Qual {
	q := py.NewDict[string, Value]()
	if len(vals) > 0 {
		if td, ok := vals[0].(*TypeDesc); ok {
			for _, x := range td.Quals {
				q.Set(x.K, x.V)
			}
		}
	}
	for _, v := range vals[min(1, len(vals)):] {
		c, ok := v.(*Coll)
		if !ok {
			continue
		}
		switch c.Kind {
		case "p:numq":
			q.Set("digits", Prop(c, "разрядность", int64(0), st))
			q.Set("fraction", Prop(c, "разрядностьдробнойчасти", int64(0), st))
		case "p:strq":
			q.Set("length", Prop(c, "длина", int64(0), st))
			if s, ok := Prop(c, "допустимаядлина", nil, st).(*SysVal); ok && (s.Name == "фиксированная" || s.Name == "fixed") {
				q.Set("fixed", true)
			}
		case "p:dateq":
			s, ok := Prop(c, "частидаты", nil, st).(*SysVal)
			q.Set("datetime", !(ok && (s.Name == "дата" || s.Name == "date" || s.Name == "время" || s.Name == "time")))
		}
	}
	var out []Qual
	for k, x := range q.All() {
		if IsNumber(x) {
			out = append(out, Qual{k, x})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].K < out[j].K })
	return out
}
