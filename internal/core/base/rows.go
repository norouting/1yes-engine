// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math/big"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- таблицы со значениями-объектами (генератор их не пишет) ----------

// XmlProp – свойство элемента Form.xml, которое читает код: тег, вид значения (str, cmd – имя команды формы, num,
// bool или системное перечисление – значение из XmlEnum) и значение без тега.
type XmlProp struct {
	Tag, Kind string
	Default   Value
}

// XmlProps – _XML_PROPS.
var XmlProps = func() *py.Dict[string, XmlProp] {
	d := py.NewDict[string, XmlProp]()
	for _, x := range []struct {
		k string
		p XmlProp
	}{{"имякоманды", XmlProp{"CommandName", "cmd", ""}}, {"путькданным", XmlProp{"DataPath", "str", ""}},
		{"ширина", XmlProp{"Width", "num", int64(0)}}, {"высота", XmlProp{"Height", "num", int64(0)}},
		{"растягиватьпогоризонтали", XmlProp{"HorizontalStretch", "bool", nil}},
		{"растягиватьповертикали", XmlProp{"VerticalStretch", "bool", nil}},
		{"отображатьзаголовок", XmlProp{"ShowTitle", "bool", true}},
		{"отображениезаголовка", XmlProp{"ShowTitle", "bool", true}},
		{"поведение", XmlProp{"Behavior", "поведениеобычнойгруппы", &SysVal{"поведениеобычнойгруппы", "обычное"}}},
		{"группировка", XmlProp{"Group", "группировкаподчиненныхэлементовформы", U}},
		{"отображение", XmlProp{"Representation", "отображениеобычнойгруппы", U}},
		{"положениезаголовка", XmlProp{"TitleLocation", "положениезаголовкаэлементаформы", U}}} {
		d.Set(x.k, x.p)
	}
	return d
}()

func nvDict(kv ...NV) *py.Dict[string, Value] {
	d := py.NewDict[string, Value]()
	for _, x := range kv {
		d.Set(x.N, x.V)
	}
	return d
}

// NewDefaults – _NEW_DEFAULTS.
var NewDefaults = nvDict(NV{"видимость", true}, NV{"доступность", true}, NV{"толькопросмотр", false},
	NV{"заголовок", ""}, NV{"свернута", false})

// NewItemDefaults – _NEW_ITEM_DEFAULTS: свойства элемента, созданного кодом, пока их не задали.
var NewItemDefaults = nvDict(NV{"поведение", &SysVal{"поведениеобычнойгруппы", "обычное"}}, NV{"подсказка", ""},
	NV{"высота", int64(0)}, NV{"ширина", int64(0)}, NV{"растягиватьповертикали", nil},
	NV{"растягиватьпогоризонтали", nil}, NV{"подсказкаввода", ""})

// SessionFn – значение функции сеанса тонкого клиента: системное перечисление ("" – булево) и значение.
type SessionFn struct {
	Enum  string
	Value Value
}

// SessionFns – _SESSION_FNS.
var SessionFns = func() *py.Dict[string, SessionFn] {
	d := py.NewDict[string, SessionFn]()
	d.Set("получитьскоростьклиентскогосоединения", SessionFn{"скоростьклиентскогосоединения", "обычная"})
	d.Set("текущийрежимзапуска", SessionFn{"режимзапускаклиентскогоприложения", "управляемоеприложение"})
	d.Set("конфигурациябазыданныхизмененадинамически", SessionFn{"", false})
	d.Set("конфигурацияизменена", SessionFn{"", false})
	return d
}()

// InitialHandlers – INITIAL_HANDLERS: соглашение БСП – обработчики обновления, которые 1С исполняет при создании
// базы.
var InitialHandlers = struct {
	Flag, Proc, Add string
	Integration     [2]string
	Write           [3]string
}{"НачальноеЗаполнение", "Процедура", "Добавить", [2]string{"ИнтеграцияПодсистемБСП",
	"ПриДобавленииОбработчиковОбновления"}, [3]string{"ОбновлениеИнформационнойБазы", "ЗаписатьОбъект", "ЗаписатьДанные"}}

// ---------- строки запроса по строкам ----------

// DcParam – параметр схемы компоновки (Engine.dc_code_schema / dcs.Schema): Py – значение задал код (Value), иначе
// значение – элемент XML (El, nil – нет).
type DcParam struct {
	Py    bool
	Value Value
	El    *etree.Element
}

// DcParamValue – _dc_param_value: значение параметра схемы: у собранной кодом – как задал код, у макета – из XML.
func (rt *Rt) DcParamValue(p DcParam) Value {
	if p.Py {
		return p.Value
	}
	if p.El == nil {
		return nil
	}
	return rt.XmlValue(p.El)
}

// QSortKey – ключ _q_sort_key: (класс, значения) – сравнение кортежей Python.
type QSortKey struct {
	Class int
	Vals  []Value
}

// Less – сравнение ключей как кортежей Python (числа – по значению, строки – по символам, Булево – как 0/1).
func (a QSortKey) Less(b QSortKey) bool {
	if a.Class != b.Class {
		return a.Class < b.Class
	}
	for i := 0; i < len(a.Vals) && i < len(b.Vals); i++ {
		x, y := a.Vals[i], b.Vals[i]
		if pyEqKey(x, y) {
			continue
		}
		return pyLess(x, y)
	}
	return len(a.Vals) < len(b.Vals)
}

func pyEqKey(x, y Value) bool {
	if sx, ok := x.(string); ok {
		sy, ok := y.(string)
		return ok && sx == sy
	}
	return py.Eq(Plain(x), Plain(y))
}

// pyLess – x < y Python для элементов ключа: числа и Булево, строки; разные виды – TypeError Python.
func pyLess(x, y Value) bool {
	sx, okx := x.(string)
	sy, oky := y.(string)
	if okx && oky {
		return sx < sy
	}
	if okx || oky || !IsNumber(x) || !IsNumber(y) {
		py.Throw("TypeError", "'<' not supported between instances of '"+typeName(x)+"' and '"+typeName(y)+"'")
	}
	return py.Lt(Plain(x), Plain(y))
}

// QSortKeyOf – _q_sort_key: порядок УПОРЯДОЧИТЬ ПО: NULL и Неопределено – первыми, затем булево, числа, строки,
// даты, ссылки (номер примера), остальное – последним.
func QSortKeyOf(v Value) QSortKey {
	if v == NULL || v == nil {
		return QSortKey{0, []Value{int64(0)}}
	}
	switch x := v.(type) {
	case bool:
		return QSortKey{1, []Value{IntOf(x)}}
	case string:
		return QSortKey{3, []Value{py.Lower(x)}}
	case *Date:
		return QSortKey{4, []Value{x.S}}
	case *Ref:
		var n Value = int64(0)
		if py.IsDigitStr(x.Name) {
			b, err := py.ParseInt(x.Name)
			if err != nil {
				panic(err)
			}
			n = py.NormBig(b)
		}
		return QSortKey{5, []Value{x.Type, x.Kind != "empty", n, x.Name}}
	}
	if Num(v) {
		return QSortKey{2, []Value{v}}
	}
	return QSortKey{9, []Value{int64(0)}}
}

// DcSortKey – _dc_sort_key: порядок групп компоновки: пустые значения – после заполненных, ссылки – по
// представлению.
func DcSortKey(v Value) QSortKey {
	if r, ok := v.(*Ref); ok {
		c := 5
		if r.Kind == "empty" {
			c = 6
		}
		var p Value = r.Pres
		if !truthy(p) {
			p = r.Name
		}
		return QSortKey{c, []Value{py.Lower(pyStrOf(p))}}
	}
	return QSortKeyOf(v)
}

// truthy – bool(x) простого значения (представление ссылки).
func truthy(x Value) bool {
	switch y := x.(type) {
	case nil:
		return false
	case bool:
		return y
	case string:
		return y != ""
	}
	if IsNumber(x) {
		return !IsZero(x)
	}
	return true
}

// pyStrOf – str(x) простого значения.
func pyStrOf(x Value) string {
	if s, ok := x.(string); ok {
		return s
	}
	if IsNumber(x) {
		return NumStr(x)
	}
	return Repr(x)
}

// QNot – _q_not: НЕ по правилам запроса.
func QNot(v Value) Value {
	if b, ok := v.(bool); ok {
		return !b
	}
	if v == NULL {
		return NULL
	}
	return U
}

// QAnd – _q_and: И по правилам запроса: Ложь решает, NULL – не выполнено, неизвестное – U.
func QAnd(a, b Value) Value {
	if a == false || b == false {
		return false
	}
	_, ab := a.(bool)
	_, bb := b.(bool)
	if !(ab || a == NULL) || !(bb || b == NULL) {
		return U
	}
	if a == NULL || b == NULL {
		return NULL
	}
	return true
}

// LazyRow – _LazyRow: строка источника запроса по строкам, поля которой вычисляются при первом чтении.
type LazyRow struct {
	D    *py.Dict[string, Value]
	Lazy *py.Dict[string, func() Value]
}

// NewLazyRow – пустая строка.
func NewLazyRow() *LazyRow {
	return &LazyRow{py.NewDict[string, Value](), py.NewDict[string, func() Value]()}
}

// Get – get(key, default): ленивое поле вычисляется один раз.
func (r *LazyRow) Get(key string, def Value) Value {
	if v, ok := r.D.Get(key); ok {
		return v
	}
	f, ok := r.Lazy.Get(key)
	if !ok {
		return def
	}
	r.Lazy.Delete(key)
	if f == nil {
		return def
	}
	v := f()
	r.D.Set(key, v)
	return v
}

// ObjRow – _ObjRow: строка таблицы ссылочного объекта в запросе по строкам (пример мастера, Engine.q_obj_rows):
// поля записи ref читаются при первом обращении (Engine.q_attr).
type ObjRow struct {
	D    *py.Dict[string, Value]
	eng  Engine
	Ref  Value
	Base bool
}

// NewObjRow – _ObjRow(eng, ref, base).
func NewObjRow(eng Engine, ref Value, base bool) *ObjRow {
	r := &ObjRow{D: py.NewDict[string, Value](), eng: eng, Ref: ref, Base: base}
	r.D.Set("ссылка", ref)
	return r
}

// Get – get(key, default): поле записи; default не используется (q_attr отвечает всегда), как в Python.
func (r *ObjRow) Get(key string, def Value) Value {
	if v, ok := r.D.Get(key); ok {
		return v
	}
	v := r.eng.QAttr(r.Ref, key, r.Base)
	r.D.Set(key, v)
	return v
}

// ---------- начальное заполнение и обработчики базы (пример мастера) ----------

// AddsRow – _adds_row: оператор верхнего уровня «X = <Элементы>.Добавить()» (начало блока элемента).
func AddsRow(s bsl.Stmt, rowsKey string) bool {
	set, ok := s.(*bsl.Set)
	if !ok {
		return false
	}
	f, ok := set.Value.(*bsl.F)
	if !ok {
		return false
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok || m.Key != "добавить" {
		return false
	}
	n, ok := m.X.(*bsl.N)
	return ok && n.Key == rowsKey
}

// NamesItem – _names_item: в операторе (и вложенных) – присваивание «X.<ключ> = "<элемент>"» строкой.
func NamesItem(node bsl.Stmt, nameKey, item string) bool {
	switch s := node.(type) {
	case *bsl.Set:
		if m, ok := s.Target.(*bsl.M); ok && m.Key == nameKey {
			if c, ok := s.Value.(*bsl.C); ok {
				if t, ok := c.V.(string); ok && py.Lower(t) == item {
					return true
				}
			}
		}
	case *bsl.If:
		for _, b := range s.Branches {
			if namesBlock(b.Body, nameKey, item) {
				return true
			}
		}
		return namesBlock(s.Else, nameKey, item)
	case *bsl.Each:
		return namesBlock(s.Body, nameKey, item)
	case *bsl.For:
		return namesBlock(s.Body, nameKey, item)
	case *bsl.While:
		return namesBlock(s.Body, nameKey, item)
	case *bsl.Try:
		return namesBlock(s.Body, nameKey, item) || namesBlock(s.Except, nameKey, item)
	}
	return false
}

func namesBlock(b bsl.Block, nameKey, item string) bool {
	for _, s := range b {
		if NamesItem(s, nameKey, item) {
			return true
		}
	}
	return false
}

// MentionRe – _mention_re: упоминание объекта метаданных в коде: «Справочники.Имя», «Справочник.Имя» (текст
// запроса), «СправочникСсылка.Имя» (тип) и их английские формы.
func MentionRe(kind, name string) *pyre.Regexp {
	ru := Get(RuKinds, kind, kind)
	var alts []string
	for n, t := range MetaColl.All() {
		if t == kind {
			alts = append(alts, n)
		}
	}
	alts = append(alts, ru, kind)
	for _, s := range []string{"Ссылка", "Объект", "Менеджер", "Выборка", "Список"} {
		alts = append(alts, ru+s)
	}
	for _, s := range []string{"Ref", "Object", "Manager", "Selection", "List"} {
		alts = append(alts, kind+s)
	}
	for i, a := range alts {
		alts[i] = pyre.Escape(a)
	}
	return pyre.Cached(`(?<![\w.])(?:`+strings.Join(alts, "|")+`)\.`+pyre.Escape(name)+`(?!\w)`, pyre.I)
}

var localCall = pyre.MustCompile(`(?<![\w.])(\w+)\s*\(`, 0)

// LocalCalls – _local_calls: имена процедур, которые текст зовёт без модуля (в нижнем регистре).
func LocalCalls(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range localCall.FindIter(text) {
		out[py.Lower(m.Group(1))] = true
	}
	return out
}

// constSet – _CONST_SET: запись константы (механизм платформы): Константы.Имя.Установить(...),
// Константы[Имя].Установить(...).
var constSet = pyre.MustCompile(`(?<![\w.])(?:Константы|Constants)\s*(?:\.\s*\w+|\[[^\]\n]*\])\s*\.\s*(?:Установить|Set)\s*\(`,
	pyre.I)

// ConstWriters – _const_writers: процедуры модуля ctx, которые пишут константы – сами (Константы.Имя.Установить,
// Константы[Имя].Установить) или вызовом другой процедуры того же модуля, → {имя в нижнем регистре}.
func ConstWriters(ctx *ModuleCtx) map[string]bool {
	out := map[string]bool{}
	for k, p := range ctx.Procs.All() {
		if constSet.Search(p.Text) != nil {
			out[k] = true
		}
	}
	type kc struct {
		k  string
		cs map[string]bool
	}
	var calls []kc
	for k, p := range ctx.Procs.All() {
		if out[k] {
			continue
		}
		cs := map[string]bool{}
		for c := range LocalCalls(p.Text) {
			if ctx.Procs.Has(c) {
				cs[c] = true
			}
		}
		calls = append(calls, kc{k, cs})
	}
	for grew := true; grew; {
		grew = false
		for _, x := range calls {
			if out[x.k] {
				continue
			}
			for c := range x.cs {
				if out[c] {
					out[x.k] = true
					grew = true
					break
				}
			}
		}
	}
	return out
}

// ConstStmt – _const_stmt: в операторе (и вложенных) – запись константы: Установить у Константы.Имя / Константы[Имя]
// или вызов процедуры модуля из writers (ConstWriters). Обход – как у кортежей Python (ObjStmt): условие ветки Если
// не просматривается.
func ConstStmt(node bsl.Stmt, writers map[string]bool) bool {
	var expr func(x bsl.Expr) bool
	var block func(b bsl.Block) bool
	var stmt func(s bsl.Stmt) bool
	exprs := func(xs []bsl.Expr) bool {
		for _, x := range xs {
			if x != nil && expr(x) {
				return true
			}
		}
		return false
	}
	expr = func(x bsl.Expr) bool {
		switch e := x.(type) {
		case *bsl.F:
			if n, ok := e.Fn.(*bsl.N); ok && writers[n.Key] {
				return true
			}
			if m, ok := e.Fn.(*bsl.M); ok && (m.Key == "установить" || m.Key == "set") {
				var in bsl.Expr
				switch o := m.X.(type) {
				case *bsl.M:
					in = o.X
				case *bsl.I:
					in = o.X
				}
				if n, ok := in.(*bsl.N); ok && (n.Key == "константы" || n.Key == "constants") {
					return true
				}
			}
			return expr(e.Fn) || exprs(e.Args)
		case *bsl.M:
			return expr(e.X)
		case *bsl.I:
			return expr(e.X) || expr(e.Index)
		case *bsl.New:
			return exprs(e.Args)
		case *bsl.NewD:
			return exprs(e.Args)
		case *bsl.Cond:
			return expr(e.If) || expr(e.Then) || expr(e.Else)
		case *bsl.And:
			return expr(e.A) || expr(e.B)
		case *bsl.Or:
			return expr(e.A) || expr(e.B)
		case *bsl.Not:
			return expr(e.X)
		case *bsl.Neg:
			return expr(e.X)
		case *bsl.Op:
			return expr(e.A) || expr(e.B)
		}
		return false
	}
	block = func(b bsl.Block) bool {
		for _, s := range b {
			if stmt(s) {
				return true
			}
		}
		return false
	}
	stmt = func(s bsl.Stmt) bool {
		switch x := s.(type) {
		case *bsl.Set:
			return expr(x.Target) || expr(x.Value)
		case *bsl.Call:
			return expr(x.X)
		case *bsl.If:
			for _, br := range x.Branches {
				if block(br.Body) { // (условие, блок, строка): обход x[1:] – условие пропускается
					return true
				}
			}
			return x.HasElse && block(x.Else)
		case *bsl.Each:
			return expr(x.Coll) || block(x.Body)
		case *bsl.For:
			return expr(x.From) || expr(x.To) || block(x.Body)
		case *bsl.While:
			return expr(x.Cond) || block(x.Body)
		case *bsl.Try:
			return block(x.Body) || block(x.Except)
		case *bsl.Ret:
			return x.X != nil && expr(x.X)
		case *bsl.Raise:
			return x.X != nil && expr(x.X)
		}
		return false
	}
	return stmt(node)
}

// ObjStmt – _obj_stmt: в операторе (и вложенных) – вызовы, которые доходят до объекта name (метод его менеджера,
// процедура модуля ctx, которая его называет), и другие упоминания объекта (строка – текст запроса или тип,
// менеджер объекта в выражении) → (есть вызовы, есть другие упоминания). Обход – как у кортежей Python: у ветки
// Если (условие, блок, строка) первый элемент не просматривается (PYBUGS: условие ветки не видно).
func ObjStmt(node bsl.Stmt, pat *pyre.Regexp, colls map[string]bool, name string, ctx *ModuleCtx) (bool, bool) {
	calls, other := false, false
	mgr := func(x bsl.Expr) bool {
		m, ok := x.(*bsl.M)
		if !ok {
			return false
		}
		n, ok := m.X.(*bsl.N)
		return ok && colls[n.Key] && m.Key == name
	}
	var expr func(x bsl.Expr)
	var block func(b bsl.Block)
	var stmt func(s bsl.Stmt)
	exprs := func(xs []bsl.Expr) {
		for _, x := range xs {
			if x != nil {
				expr(x)
			}
		}
	}
	expr = func(x bsl.Expr) {
		switch e := x.(type) {
		case *bsl.C:
			if s, ok := e.V.(string); ok && pat.Search(s) != nil {
				other = true
			}
			return
		case *bsl.F:
			hit := false
			if m, ok := e.Fn.(*bsl.M); ok && mgr(m.X) {
				hit = true
			} else if n, ok := e.Fn.(*bsl.N); ok {
				if p, ok := ctx.Procs.Get(n.Key); ok && pat.Search(p.Text) != nil {
					hit = true
				}
			}
			if hit {
				calls = true
				exprs(e.Args)
				return
			}
			expr(e.Fn)
			exprs(e.Args)
			return
		}
		if mgr(x) {
			other = true
			return
		}
		switch e := x.(type) {
		case *bsl.M:
			expr(e.X)
		case *bsl.I:
			expr(e.X)
			expr(e.Index)
		case *bsl.New:
			exprs(e.Args)
		case *bsl.NewD:
			exprs(e.Args)
		case *bsl.Cond:
			expr(e.If)
			expr(e.Then)
			expr(e.Else)
		case *bsl.And:
			expr(e.A)
			expr(e.B)
		case *bsl.Or:
			expr(e.A)
			expr(e.B)
		case *bsl.Not:
			expr(e.X)
		case *bsl.Neg:
			expr(e.X)
		case *bsl.Op:
			expr(e.A)
			expr(e.B)
		}
	}
	block = func(b bsl.Block) {
		for _, s := range b {
			stmt(s)
		}
	}
	stmt = func(s bsl.Stmt) {
		switch x := s.(type) {
		case *bsl.Set:
			expr(x.Target)
			expr(x.Value)
		case *bsl.Call:
			expr(x.X)
		case *bsl.If:
			for _, br := range x.Branches {
				block(br.Body) // (условие, блок, строка): walk(x[1:]) – условие пропускается
			}
			if x.HasElse {
				block(x.Else)
			}
		case *bsl.Each:
			expr(x.Coll)
			block(x.Body)
		case *bsl.For:
			expr(x.From)
			expr(x.To)
			block(x.Body)
		case *bsl.While:
			expr(x.Cond)
			block(x.Body)
		case *bsl.Try:
			block(x.Body)
			block(x.Except)
		case *bsl.Ret:
			if x.X != nil {
				expr(x.X)
			}
		case *bsl.Raise:
			if x.X != nil {
				expr(x.X)
			}
		}
	}
	stmt(node)
	return calls, other
}

// ---------- снимок базы примера ----------

// BaseVal – _bval_dump: значение базы примера – простыми данными для производного кеша (_base_dump, Engine.init_consts).
func BaseVal(v Value) Value {
	if v == U {
		return Tuple{"\x00U"}
	}
	switch x := v.(type) {
	case nil, bool, string, int64, *big.Int, TInt, float64, TFloat:
		return Plain(v)
	case *Ref:
		var p Value
		if s, ok := x.Pres.(string); ok {
			p = s
		}
		return Tuple{"\x00R", x.Kind, x.Type, x.Name, p}
	case *Date:
		return Tuple{"\x00D", x.S}
	case *SysVal:
		return Tuple{"\x00S", x.Enum, x.Name}
	}
	return Tuple{"\x00U"}
}

// BaseUnval – _bval_load: значение базы примера из производного кеша (BaseVal).
func BaseUnval(v Value) Value {
	t, ok := v.(Tuple)
	if !ok || len(t) == 0 {
		return v
	}
	switch t[0] {
	case "\x00U":
		return U
	case "\x00R":
		return &Ref{Kind: t[1].(string), Type: t[2].(string), Name: t[3].(string), Pres: t[4]}
	case "\x00D":
		return &Date{t[1].(string)}
	case "\x00S":
		return &SysVal{t[1].(string), t[2].(string)}
	}
	return v
}

// BaseDump – _base_dump: снимок базы примера (Engine.base_of) для производного кеша: значения – простые данные.
// База – {"kind", "name", "ref_type", "order", "sure", "why"?, "recs": {имя: {"ref", "pname", "attrs", "ts"}}},
// табличная часть записи – []any строк {колонка: значение}.
func BaseDump(b *py.Dict[string, Value]) *py.Dict[string, Value] {
	recs := py.NewDict[string, Value]()
	src, _ := smpBaseKey(b, "recs").(*py.Dict[string, Value])
	for k, x := range src.All() {
		r := x.(*py.Dict[string, Value])
		pname, _ := r.Get("pname")
		if s, ok := pname.(string); !ok || s == "" {
			pname = ""
		}
		recs.Set(k, smpBaseRec(BaseVal(smpBaseKey(r, "ref")), pname, smpBaseKey(r, "attrs"), smpBaseKey(r, "ts"), BaseVal))
	}
	out := py.NewDict[string, Value]()
	for _, k := range []string{"kind", "name", "ref_type", "order", "sure"} {
		out.Set(k, smpBaseKey(b, k))
	}
	why, _ := b.Get("why")
	out.Set("why", why)
	out.Set("recs", recs)
	return out
}

// BaseLoad – _base_load: снимок базы примера из производного кеша (BaseDump): записи – новые, состояние – «done».
func BaseLoad(data *py.Dict[string, Value]) *py.Dict[string, Value] {
	recs := py.NewDict[string, Value]()
	src, _ := smpBaseKey(data, "recs").(*py.Dict[string, Value])
	for k, x := range src.All() {
		r := x.(*py.Dict[string, Value])
		recs.Set(k, smpBaseRec(BaseUnval(smpBaseKey(r, "ref")), smpBaseKey(r, "pname"), smpBaseKey(r, "attrs"),
			smpBaseKey(r, "ts"), BaseUnval))
	}
	out := data.Copy()
	out.Set("recs", recs)
	out.Set("state", "done")
	return out
}

// smpBaseKey – d[k] Python: нет ключа – KeyError.
func smpBaseKey(d *py.Dict[string, Value], k string) Value {
	v, ok := d.Get(k)
	if !ok {
		py.Throw("KeyError", py.ReprStr(k))
	}
	return v
}

// smpBaseRec – запись снимка {"ref", "pname", "attrs", "ts"}: значения реквизитов и строк – через val.
func smpBaseRec(ref, pname, attrs, ts Value, val func(Value) Value) *py.Dict[string, Value] {
	a := py.NewDict[string, Value]()
	if src, ok := attrs.(*py.Dict[string, Value]); ok {
		for n, x := range src.All() {
			a.Set(n, val(x))
		}
	}
	t := py.NewDict[string, Value]()
	if src, ok := ts.(*py.Dict[string, Value]); ok {
		for n, rows := range src.All() {
			list, _ := rows.([]any)
			out := make([]any, 0, len(list))
			for _, row := range list {
				d := py.NewDict[string, Value]()
				if rd, ok := row.(*py.Dict[string, Value]); ok {
					for c, x := range rd.All() {
						d.Set(c, val(x))
					}
				}
				out = append(out, d)
			}
			t.Set(n, out)
		}
	}
	r := py.NewDict[string, Value]()
	r.Set("ref", ref)
	r.Set("pname", pname)
	r.Set("attrs", a)
	r.Set("ts", t)
	return r
}

// ---------- запрос по строкам ----------

// QBlank – _q_blank: пустое значение (не заполнено): Неопределено, NULL, пустая ссылка, пустая строка, 0, Ложь,
// пустая дата.
func QBlank(v Value) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case *Ref:
		return x.Kind == "empty"
	case *Date:
		return x.S == EmptyDate.S
	}
	if v == NULL {
		return true
	}
	return Num(v) && IsZero(v)
}

// qKey – ключ _q_key (сравнимый в Go); неизвестное – свой указатель (ни с чем не сливается).
type qKey struct {
	kind string
	a, b any
}

// QKey – _q_key: значение → ключ РАЗЛИЧНЫЕ, СГРУППИРОВАТЬ ПО, ОБЪЕДИНИТЬ без ВСЕ.
func QKey(v Value) any {
	if v == NULL {
		return qKey{kind: "null"}
	}
	switch x := v.(type) {
	case nil:
		return qKey{kind: "undef"}
	case bool:
		return qKey{"b", x, nil}
	case string:
		return qKey{"s", x, nil}
	case *Date:
		return qKey{"d", x.S, nil}
	case *Ref:
		if x.Kind != "filled" || Ext && x.Name != "" {
			n := x.Name
			if x.Kind == "empty" {
				n = ""
			}
			return qKey{"r", x.Type, n}
		}
	case *TypeV, *SysVal:
		return qKey{"t", KeyOf(x), nil}
	case *Uid:
		return qKey{"u", x.V, nil} // УникальныйИдентификатор (ключ партии): равные – одна группа
	case *Coll:
		return qKey{"c", x.UID, nil}
	}
	if Num(v) {
		return qKey{"n", KeyOf(FloatOf(v)), nil}
	}
	return &qKey{kind: "?"}
}

// QDistinct – _q_distinct: строки без повторов (порядок первого появления).
func QDistinct(rows [][]Value) [][]Value {
	seen := map[string]bool{}
	var out [][]Value
	for _, vals := range rows {
		var sb strings.Builder
		uniq := false
		for _, v := range vals {
			k := QKey(v)
			if _, ok := k.(*qKey); ok {
				uniq = true
				break
			}
			sb.WriteString(keyText(Tuple{k.(qKey).kind, k.(qKey).a, k.(qKey).b}))
			sb.WriteByte(0)
		}
		if uniq {
			out = append(out, vals)
			continue
		}
		if !seen[sb.String()] {
			seen[sb.String()] = true
			out = append(out, vals)
		}
	}
	return out
}

// QMaybeRows – _q_maybe_rows: быстро по тексту: источники пакета – только параметры и временные таблицы с
// известными строками (known) или созданные в нём же (ПОМЕСТИТЬ). clean – dcs._clean (ждёт dcs). Разбор – один раз
// на текст (кеш процесса, как _Q_SOURCES).
func (rt *Rt) QMaybeRows(text string, known func(string) bool, clean func(string) string) bool {
	got, ok := rt.qSources[text]
	if !ok {
		c := clean(text)
		own := map[string]bool{}
		for _, m := range qmInto.FindIter(c) {
			own[py.Lower(m.Group(1))] = true
		}
		var srcs []string
		seen := map[string]bool{}
		for _, m := range qmFrom.FindIter(c) {
			if g := m.Group(1); !strings.HasPrefix(g, "&") {
				l := py.Lower(g)
				if !own[l] && !seen[l] {
					seen[l] = true
					srcs = append(srcs, l)
				}
			}
		}
		if len(rt.qSources) > 4000 {
			clear(rt.qSources)
		}
		got = srcs
		rt.qSources[text] = got
	}
	for _, x := range got {
		if !known(x) {
			return false
		}
	}
	return true
}

// QSources – _Q_SOURCES[text][0]: источники пакета без параметров, которые он не создаёт сам (после QMaybeRows по
// этому тексту; порядок – первого появления, у Python – frozenset).
func (rt *Rt) QSources(text string) []string { return rt.qSources[text] }

var (
	qmInto = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\s+([\w.]+)`, pyre.I)
	qmFrom = pyre.MustCompile(`\b(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)\s+(&?[\w.]+)`, pyre.I)
)
