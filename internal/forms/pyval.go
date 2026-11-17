// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/__init__.py (значения Python, которыми мастер форм описывает формы и холсты)
//
// Package forms – прототипы и мастер форм 1С для редактора «Формы» 1Yes – поверх ядра (internal/core):
//
//	formxml  – Form.xml + метаданные (ядро) → FormSpec «как есть»
//	compiler – FormSpec → узлы редактора (раскладка по правилам управляемой формы)
//	patch    – доработка формы «как есть» операциями с пометкой изменений
//	canvas   – сборка холста из нескольких форм, пример мастера, сеансы формы владельца
//	wizard   – мастер «Форма из конфигурации»: план вопросов, ответы, сборка
//	printcmd – команды печати объекта (соглашение БСП)
//	links    – связи журнала входов со свойствами элементов
//	shot, compare – сверка формы с кадром form-shot (internal/reference)
//	icons, metrics, render, validate, inputs – значки, ширины текста, PNG для самопроверки, контракт редактора, входы
//
// Спецификации форм и узлы редактора – словари и списки JSON, которые код правит по месту, как Python: словарь – D
// (*py.Dict, порядок вставки), список – *List (общий у всех, кто его держит), число – int или float64 (1 и 1.0 в JSON
// разные), строка, bool, nil. Ответ – тот же, что у Python, байт в байт.
package forms

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// D – словарь JSON (dict Python): порядок вставки, правка по месту.
type D = *py.Dict[string, any]

// List – список JSON (list Python); *List – общий у всех, кто его держит (append, insert, remove – видны всем).
type List []any

// L – ссылка на список.
type L = *List

// newD – словарь из чередования ключ, значение.
func newD(kv ...any) D {
	d := py.NewDict[string, any]()
	for i := 0; i < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// newL – список из элементов.
func newL(xs ...any) L {
	l := List(xs)
	if l == nil {
		l = List{}
	}
	return &l
}

// lOf – список из среза любых значений.
func lOf[T any](xs []T) L {
	l := make(List, len(xs))
	for i, x := range xs {
		l[i] = x
	}
	return &l
}

// Append – list.append.
func (l *List) Append(xs ...any) { *l = append(*l, xs...) }

// Len – len(list).
func (l *List) Len() int {
	if l == nil {
		return 0
	}
	return len(*l)
}

// At – list[i] (отрицательный – с конца).
func (l *List) At(i int) any {
	if i < 0 {
		i += len(*l)
	}
	if i < 0 || i >= len(*l) {
		py.Throw("IndexError", "list index out of range")
	}
	return (*l)[i]
}

// Insert – list.insert(i, x) Python: индекс за пределами – к краю.
func (l *List) Insert(i int, x any) {
	n := len(*l)
	if i < 0 {
		i += n
		if i < 0 {
			i = 0
		}
	}
	if i > n {
		i = n
	}
	*l = slices.Insert(*l, i, x)
}

// Index – list.index(x): первый равный (==), нет – ValueError.
func (l *List) Index(x any) int {
	for i, y := range *l {
		if pyEq(y, x) {
			return i
		}
	}
	py.Throw("ValueError", "list.index(x): x not in list")
	return -1
}

// Remove – list.remove(x): первый равный (==), нет – ValueError.
func (l *List) Remove(x any) {
	for i, y := range *l {
		if pyEq(y, x) {
			*l = slices.Delete(*l, i, i+1)
			return
		}
	}
	py.Throw("ValueError", "list.remove(x): x not in list")
}

// Copy – list(l).
func (l *List) Copy() L {
	if l == nil {
		return newL()
	}
	return newL(slices.Clone(*l)...)
}

// items – элементы списка (*List, []any) или nil: для обхода for x in v.
func items(v any) []any {
	switch x := v.(type) {
	case L:
		if x == nil {
			return nil
		}
		return *x
	case []any:
		return x
	case Tuple:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case D:
		if x == nil {
			return nil
		}
		ks := x.Keys()
		out := make([]any, len(ks))
		for i, k := range ks {
			out[i] = k
		}
		return out
	case string:
		out := []any{}
		for _, r := range x {
			out = append(out, string(r))
		}
		return out
	}
	return nil
}

// ---------- словари ----------

// isD – isinstance(v, dict).
func isD(v any) bool {
	d, ok := v.(D)
	return ok && d != nil
}

// isL – isinstance(v, list).
func isL(v any) bool {
	l, ok := v.(L)
	return ok && l != nil
}

// asD – словарь или nil.
func asD(v any) D {
	d, _ := v.(D)
	return d
}

// asL – список или nil.
func asL(v any) L {
	l, _ := v.(L)
	return l
}

// get – d.get(k): не словарь – AttributeError, как у Python.
func get(d any, k string) any {
	switch x := d.(type) {
	case D:
		if x == nil {
			break
		}
		v, _ := x.Get(k)
		return v
	}
	py.Throw("AttributeError", "'"+typeName(d)+"' object has no attribute 'get'")
	return nil
}

// getOr – d.get(k, dflt).
func getOr(d any, k string, dflt any) any {
	if x, ok := d.(D); ok && x != nil {
		if v, ok := x.Get(k); ok {
			return v
		}
		return dflt
	}
	py.Throw("AttributeError", "'"+typeName(d)+"' object has no attribute 'get'")
	return nil
}

// idx – d[k]: нет ключа – KeyError, не словарь – TypeError.
func idx(d any, k string) any {
	if x, ok := d.(D); ok && x != nil {
		if v, ok := x.Get(k); ok {
			return v
		}
		py.Throw("KeyError", py.ReprStr(k))
	}
	if d == nil {
		py.Throw("TypeError", "'NoneType' object is not subscriptable")
	}
	if _, ok := d.(L); ok {
		py.Throw("TypeError", "list indices must be integers or slices, not str")
	}
	py.Throw("TypeError", "'"+typeName(d)+"' object is not subscriptable")
	return nil
}

// has – k in d.
func has(d any, k string) bool {
	switch x := d.(type) {
	case D:
		return x != nil && x.Has(k)
	case L:
		if x == nil {
			return false
		}
		for _, y := range *x {
			if s, ok := y.(string); ok && s == k {
				return true
			}
		}
		return false
	case string:
		return strings.Contains(x, k)
	case nil:
		py.Throw("TypeError", "argument of type 'NoneType' is not iterable")
	}
	return false
}

// gets – d.get(k) строкой ("" – нет или не строка).
func gets(d D, k string) string {
	if d == nil {
		return ""
	}
	v, _ := d.Get(k)
	s, _ := v.(string)
	return s
}

// getD – d.get(k) словарём (nil – нет или не словарь).
func getD(d D, k string) D {
	if d == nil {
		return nil
	}
	v, _ := d.Get(k)
	x, _ := v.(D)
	return x
}

// getL – d.get(k) списком (nil – нет или не список).
func getL(d D, k string) L {
	if d == nil {
		return nil
	}
	v, _ := d.Get(k)
	x, _ := v.(L)
	return x
}

// orL – (v or []): список или пустой.
func orL(v any) L {
	if l, ok := v.(L); ok && l != nil {
		return l
	}
	return newL()
}

// orD – (v or {}): словарь или пустой.
func orD(v any) D {
	if d, ok := v.(D); ok && d != nil {
		return d
	}
	return newD()
}

// dcopy – dict(d): поверхностная копия.
func dcopy(d D) D {
	if d == nil {
		return newD()
	}
	return d.Copy()
}

// with – {**d, k: v, ...} / dict(d, k=v): копия с заменой ключей (новый ключ – в конец, старый – на месте).
func with(d D, kv ...any) D {
	out := dcopy(d)
	for i := 0; i < len(kv); i += 2 {
		out.Set(kv[i].(string), kv[i+1])
	}
	return out
}

// merge – {**a, **b}.
func merge(ds ...D) D {
	out := newD()
	for _, d := range ds {
		if d == nil {
			continue
		}
		for k, v := range d.All() {
			out.Set(k, v)
		}
	}
	return out
}

// without – {k: v for k, v in d.items() if k not in keys}.
func without(d D, keys ...string) D {
	out := newD()
	for k, v := range d.All() {
		if !slices.Contains(keys, k) {
			out.Set(k, v)
		}
	}
	return out
}

// setdefaultL – d.setdefault(k, []) списком.
func setdefaultL(d D, k string) L {
	if v, ok := d.Get(k); ok {
		if l, ok := v.(L); ok {
			return l
		}
		py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute 'append'")
	}
	l := newL()
	d.Set(k, l)
	return l
}

// setdefaultD – d.setdefault(k, {}) словарём.
func setdefaultD(d D, k string) D {
	if v, ok := d.Get(k); ok {
		if x, ok := v.(D); ok {
			return x
		}
		py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute 'setdefault'")
	}
	x := newD()
	d.Set(k, x)
	return x
}

// ---------- истинность, типы, равенство ----------

// typeName – type(v).__name__.
func typeName(v any) string {
	switch v.(type) {
	case base.TInt:
		return "TInt"
	case base.TFloat:
		return "TFloat"
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int, int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case L, []any, []string:
		return "list"
	case D, canon.Obj:
		return "dict"
	case Tuple:
		return "tuple"
	}
	return "object"
}

// Tuple – кортеж Python (неизменяемый; в JSON – список).
type Tuple []any

// truthy – bool(v).
func truthy(v any) bool {
	switch x := v.(type) {
	case base.TInt:
		return truthy(x.V)
	case base.TFloat:
		return x.V != 0
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case *big.Int:
		return x.Sign() != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case L:
		return x != nil && len(*x) > 0
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case Tuple:
		return len(x) > 0
	case D:
		return x != nil && x.Len() > 0
	case N:
		return x.V != 0
	}
	return true
}

// or – a or b.
func or(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}

// isNum – число (не bool).
func isNum(v any) bool {
	switch v.(type) {
	case int, int64, float64, *big.Int, base.TInt, base.TFloat:
		return true
	}
	return false
}

// isInt – isinstance(v, int) (с bool, как Python).
func isInt(v any) bool {
	switch v.(type) {
	case int, int64, *big.Int, bool, base.TInt:
		return true
	}
	return false
}

// pyEq – a == b Python: числа (и bool) по значению, словари – по парам без порядка, списки – по элементам.
func pyEq(a, b any) bool {
	if na, ok := numOf(a); ok {
		if nb, ok := numOf(b); ok {
			return na.V == nb.V
		}
		return false
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case canon.Obj: // значение страницы мастера (base.Wire: ссылка, дата) – словарь
		y, ok := b.(canon.Obj)
		if d, isD := b.(D); isD {
			y, ok = toCanon(d).(canon.Obj)
		}
		if !ok || len(x) != len(y) {
			return false
		}
		for _, kv := range x {
			w, ok := y.Get(kv.K)
			if !ok || !pyEq(kv.V, w) {
				return false
			}
		}
		return true
	case D:
		if _, ok := b.(canon.Obj); ok {
			return pyEq(b, a)
		}
		y, ok := b.(D)
		if !ok || x.Len() != y.Len() {
			return false
		}
		if x == y {
			return true
		}
		for k, v := range x.All() {
			w, ok := y.Get(k)
			if !ok || !pyEq(v, w) {
				return false
			}
		}
		return true
	case L, []any, Tuple:
		xs := items(a)
		if t, ok := a.(Tuple); ok {
			xs = t
		}
		var ys []any
		switch y := b.(type) {
		case L, []any:
			if _, isT := a.(Tuple); isT {
				return false
			}
			ys = items(y)
		case Tuple:
			if _, isT := a.(Tuple); !isT {
				return false
			}
			ys = y
		default:
			return false
		}
		if len(xs) != len(ys) {
			return false
		}
		for i := range xs {
			if !pyEq(xs[i], ys[i]) {
				return false
			}
		}
		return true
	}
	return a == b
}

// ---------- числа ----------

// N – число Python: целое (F=false, значение в V точно – координаты и размеры малы) или float.
type N struct {
	V float64
	F bool
}

// I – целое.
func I(n int) N { return N{V: float64(n)} }

// Fl – float.
func Fl(f float64) N { return N{V: f, F: true} }

// numOf – число из значения JSON: int, float, bool (True == 1).
func numOf(v any) (N, bool) {
	switch x := v.(type) {
	case base.TInt:
		return numOf(x.V)
	case base.TFloat:
		return N{V: x.V, F: true}, true
	case int:
		return N{V: float64(x)}, true
	case int64:
		return N{V: float64(x)}, true
	case float64:
		return N{V: x, F: true}, true
	case bool:
		if x {
			return N{V: 1}, true
		}
		return N{}, true
	case *big.Int:
		f, _ := new(big.Float).SetInt(x).Float64()
		return N{V: f}, true
	case N:
		return x, true
	}
	return N{}, false
}

// num – значение как число; не число – TypeError с текстом операции op.
func num(v any) N {
	if n, ok := numOf(v); ok {
		return n
	}
	py.Throw("TypeError", "unsupported operand type(s): '"+typeName(v)+"'")
	return N{}
}

// Any – значение для JSON: int или float64.
func (a N) Any() any {
	if a.F {
		return a.V
	}
	return int(a.V)
}

func (a N) Add(b N) N { return N{a.V + b.V, a.F || b.F} }
func (a N) Sub(b N) N { return N{a.V - b.V, a.F || b.F} }
func (a N) Mul(b N) N { return N{a.V * b.V, a.F || b.F} }

// Div – a / b (всегда float); деление на ноль – ZeroDivisionError.
func (a N) Div(b N) N {
	if b.V == 0 {
		if a.F || b.F {
			py.Throw("ZeroDivisionError", "float division by zero")
		}
		py.Throw("ZeroDivisionError", "division by zero")
	}
	return N{a.V / b.V, true}
}

// FloorDiv – a // b.
func (a N) FloorDiv(b N) N {
	if b.V == 0 {
		if a.F || b.F {
			py.Throw("ZeroDivisionError", "float floor division by zero")
		}
		py.Throw("ZeroDivisionError", "integer division or modulo by zero")
	}
	return N{math.Floor(a.V / b.V), a.F || b.F}
}

func (a N) AddI(b int) N   { return a.Add(I(b)) }
func (a N) SubI(b int) N   { return a.Sub(I(b)) }
func (a N) MulI(b int) N   { return a.Mul(I(b)) }
func (a N) Lt(b N) bool    { return a.V < b.V }
func (a N) Le(b N) bool    { return a.V <= b.V }
func (a N) Gt(b N) bool    { return a.V > b.V }
func (a N) Ge(b N) bool    { return a.V >= b.V }
func (a N) Neg() N         { return N{-a.V, a.F} }
func (a N) IsZero() bool   { return a.V == 0 }
func (a N) Int() int       { return int(a.V) }
func (a N) Float() float64 { return a.V }

// nmax – max(a, b, ...): первый наибольший (как Python – тип первого из равных).
func nmax(a N, bs ...N) N {
	for _, b := range bs {
		if b.V > a.V {
			a = b
		}
	}
	return a
}

// nmin – min(a, b, ...): первый наименьший.
func nmin(a N, bs ...N) N {
	for _, b := range bs {
		if b.V < a.V {
			a = b
		}
	}
	return a
}

// nsum – sum(xs): начало – int 0.
func nsum(xs []N) N {
	var s pysum
	for _, x := range xs {
		s.add(x)
	}
	return s.val()
}

// pysum – sum() Python 3.12+ (builtin_sum_impl): целые – точно, с первого float – сложение с компенсацией Ноймайера
// (целые слагаемые после него – без компенсации), в конце компенсация прибавляется, если она не 0 и конечна. Простое
// сложение по очереди расходится с Python в последнем знаке, а округление до 0.1 это показывает (ширины колонок).
type pysum struct {
	s, c float64
	f    bool
}

func (a *pysum) add(x N) {
	if !x.F || !a.f {
		a.s += x.V
		a.f = a.f || x.F
		return
	}
	t := a.s + x.V
	if math.Abs(a.s) >= math.Abs(x.V) {
		a.c += (a.s - t) + x.V
	} else {
		a.c += (x.V - t) + a.s
	}
	a.s = t
}

func (a *pysum) val() N {
	if a.f && a.c != 0 && !math.IsInf(a.c, 0) && !math.IsNaN(a.c) {
		return N{a.s + a.c, true}
	}
	return N{a.s, a.f}
}

// round1 – round(x, 1): int – как есть, float – к ближайшему с одним знаком (точное десятичное, половина – к чётному).
func round1(a N) N {
	if !a.F {
		return a
	}
	return N{py.RoundN(a.V, 1).(float64), true}
}

// roundInt – round(x): ближайшее целое, половина – к чётному.
func roundInt(a N) int {
	if !a.F {
		return int(a.V)
	}
	return int(math.RoundToEven(a.V))
}

// truncInt – int(x): отбросить дробную часть.
func truncInt(a N) int { return int(math.Trunc(a.V)) }

// ---------- строки ----------

// pyStr – str(v).
func pyStr(v any) string {
	switch x := v.(type) {
	case base.TInt:
		return pyStr(x.V)
	case base.TFloat:
		return py.FloatRepr(x.V)
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case *big.Int:
		return x.String()
	case float64:
		return py.FloatRepr(x)
	case N:
		return pyStr(x.Any())
	case *base.AsDoc:
		return x.String()
	}
	if s, ok := atomRepr(v); ok {
		return s
	}
	return pyRepr(v)
}

// atomRepr – repr значения исполнителя (dataclass Python: «Ref(kind='filled', type=..., ...)», U – «?»).
func atomRepr(v any) (string, bool) {
	r := py.ReprStr
	switch x := v.(type) {
	case *base.Ref:
		return "Ref(kind=" + r(x.Kind) + ", type=" + r(x.Type) + ", name=" + r(x.Name) + ", pres=" + pyRepr(x.Pres) +
			", new=" + pyStr(x.New) + ", born=" + pyStr(x.Born) + ")", true
	case *base.Date:
		return "Date(s=" + r(x.S) + ")", true
	case *base.TypeV:
		return "TypeV(name=" + r(x.Name) + ")", true
	case *base.SysVal:
		return "SysVal(enum=" + r(x.Enum) + ", name=" + r(x.Name) + ")", true
	case *base.Item:
		return "Item(key=" + r(x.Key) + ")", true
	case *base.Sp:
		return "Sp(kind=" + r(x.Kind) + ", name=" + r(x.Name) + ")", true
	case *base.Some:
		return "Some(kind=" + r(x.Kind) + ", pres=" + pyRepr(x.Pres) + ")", true
	case *base.AsDoc:
		return "AsDoc(key=" + r(x.Key) + ", name=" + r(x.Name) + ")", true
	case *base.DcsField:
		return "DcsField(path=" + r(x.Path) + ")", true
	case *base.Opaque:
		return "Opaque(kind=" + r(x.Kind) + ", text=" + r(x.Text) + ")", true
	case *base.Uid:
		return "Uid(v=" + r(x.V) + ")", true
	}
	if v == base.U {
		return "?", true
	}
	return "", false
}

// pyRepr – repr(v).
func pyRepr(v any) string {
	var b strings.Builder
	writeRepr(&b, v)
	return b.String()
}

func writeRepr(b *strings.Builder, v any) {
	switch x := v.(type) {
	case string:
		b.WriteString(py.ReprStr(x))
	case D:
		b.WriteByte('{')
		i := 0
		for k, e := range x.All() {
			if i > 0 {
				b.WriteString(", ")
			}
			i++
			b.WriteString(py.ReprStr(k))
			b.WriteString(": ")
			writeRepr(b, e)
		}
		b.WriteByte('}')
	case Tuple:
		b.WriteByte('(')
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writeRepr(b, e)
		}
		if len(x) == 1 {
			b.WriteByte(',')
		}
		b.WriteByte(')')
	case L, []any, []string:
		b.WriteByte('[')
		for i, e := range items(x) {
			if i > 0 {
				b.WriteString(", ")
			}
			writeRepr(b, e)
		}
		b.WriteByte(']')
	default:
		if s, ok := atomRepr(v); ok {
			b.WriteString(s)
			return
		}
		b.WriteString(pyStr(v))
	}
}

// lower – str.lower.
func lower(s string) string { return py.Lower(s) }

// strip – str.strip().
func strip(s string) string { return py.Strip(s) }

// plen – len(str) в символах.
func plen(s string) int { return py.Len(s) }

// ---------- копии ----------

// deepcopy – copy.deepcopy: словари и списки – новые, общие части остаются общими внутри копии (memo).
func deepcopy(v any) any { return deep(v, map[any]any{}) }

func deep(v any, memo map[any]any) any {
	switch x := v.(type) {
	case D:
		if x == nil {
			return x
		}
		if c, ok := memo[x]; ok {
			return c
		}
		out := py.NewDict[string, any]()
		memo[x] = out
		for k, e := range x.All() {
			out.Set(k, deep(e, memo))
		}
		return out
	case L:
		if x == nil {
			return x
		}
		if c, ok := memo[x]; ok {
			return c
		}
		out := make(List, len(*x))
		p := &out
		memo[x] = p
		for i, e := range *x {
			out[i] = deep(e, memo)
		}
		return p
	case Tuple:
		out := make(Tuple, len(x))
		for i, e := range x {
			out[i] = deep(e, memo)
		}
		return out
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = deep(e, memo)
		}
		return out
	}
	return v
}

// ---------- обход значений JSON ----------

// fromCanon – значение canon.Parse/ParsePy → значение forms: Obj – D, []any – *List, int64 – int.
func fromCanon(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := py.NewDict[string, any]()
		for _, kv := range x {
			d.Set(kv.K, fromCanon(kv.V))
		}
		return d
	case []any:
		out := make(List, len(x))
		for i, e := range x {
			out[i] = fromCanon(e)
		}
		return &out
	case int64:
		return int(x)
	}
	return v
}

// toCanon – значение forms → canon (для стенда и фикстур): D – Obj, *List и Tuple – []any.
func toCanon(v any) any {
	switch x := v.(type) {
	case base.TInt: // число с источниками (режим ячеек) – как число, у Python подкласс int и float
		return x.V
	case base.TFloat:
		return x.V
	case D:
		if x == nil {
			return nil
		}
		o := make(canon.Obj, 0, x.Len())
		for k, e := range x.All() {
			o = append(o, canon.KV{K: k, V: toCanon(e)})
		}
		return o
	case L:
		if x == nil {
			return nil
		}
		out := make([]any, len(*x))
		for i, e := range *x {
			out[i] = toCanon(e)
		}
		return out
	case Tuple:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toCanon(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toCanon(e)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out
	case []D: // список словарей исполнителя ([]*rt.Dict: таблицы, заполнения нажатий)
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toCanon(e)
		}
		return out
	case N:
		return x.Any()
	}
	return v
}

// Canon – для стенда: значение forms в виде canon.
func Canon(v any) any { return toCanon(v) }

// PyStr – str(v) Python.
func PyStr(v any) string { return pyStr(v) }

// FromJSON – значение JSON (canon) в виде forms.
func FromJSON(v any) any { return fromCanon(v) }

// Truthy – для стенда: bool(v) Python.
func Truthy(v any) bool { return truthy(v) }

// Or – для стенда: a or b Python.
func Or(a, b any) any { return or(a, b) }

// Get – для сервиса: d.get(k) Python (не словарь – AttributeError).
func Get(d any, k string) any { return get(d, k) }
