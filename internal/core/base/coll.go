// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"maps"
	"slices"

	"github.com/1yes-pro/engine/internal/py"
)

// MB – список значений, в котором неизвестно только, есть ли элементы, добавленные одним из слившихся путей:
// Partial = MB (истинно – для кода, который о таких элементах не знает, это неполный список), Mk – номера этих
// элементов в D (_MB).
const MB int8 = 2

// Coll – изменяемая коллекция: struct, fstruct, array, farray, map, fmap или «?» – объект неизвестного вида (результат
// вызова другого модуля). Объекты платформы – вид «p:...», коллекция элементов «p:list:...» – список. Coll – дескриптор:
// вид и UID одни на все пути, содержимое – тело (Body) в каждом пути своё (State.R, State.W); B – тело, созданное
// вместе с коллекцией. G – объект общий для всех путей (условное оформление формы): тело одно, при ветвлении не
// копируется.
type Coll struct {
	Kind string
	UID  int64
	G    bool
	B    *Body
}

// Data – элементы тела: *Props (структура, «?», объекты платформы), *List (массивы и списки), *VMap (соответствия).
type Data interface {
	Len() int
	clone() Data
}

// Entry – свойство структуры: (имя, значение, неявный) Python; неявное – свойство прочитано, при обходе не участвует.
type Entry struct {
	Name     string
	V        Value
	Implicit bool
}

// Props – словарь тела по ключам (ключ – имя в нижнем регистре): порядок вставки, как dict Python.
type Props struct{ py.Dict[string, Entry] }

// NewProps – пустой словарь свойств.
func NewProps() *Props { return &Props{} }

// PropsOf – словарь из пар ключ, свойство (порядок – как переданы; повтор ключа – на месте первого).
func PropsOf(kv ...any) *Props {
	p := NewProps()
	for i := 0; i+1 < len(kv); i += 2 {
		p.Set(kv[i].(string), kv[i+1].(Entry))
	}
	return p
}

// H – скрытое свойство («\x00...»: ("", значение, True)).
func H(v Value) Entry { return Entry{"", v, true} }

// E – явное свойство (имя, значение, False).
func E(name string, v Value) Entry { return Entry{name, v, false} }

func (p *Props) clone() Data { return &Props{*p.Dict.CopyKeys()} }

// Get1 – e[1] свойства или nil, ok.
func (p *Props) Get1(key string) (Value, bool) {
	e, ok := p.Get(key)
	return e.V, ok
}

// List – элементы массива или списка.
type List struct{ V []Value }

// Len – len(d).
func (l *List) Len() int { return len(l.V) }

func (l *List) clone() Data { return &List{slices.Clone(l.V)} }

// Append – d.append(x).
func (l *List) Append(xs ...Value) { l.V = append(l.V, xs...) }

// VMap – соответствие: ключи – значения 1С с равенством и хешем Python (KeyOf), порядок вставки; ключ остаётся
// первым вставленным (1 и 1.0 – один ключ, остаётся 1).
type VMap struct {
	keys []Value
	vals []Value
	idx  map[any]int
}

// NewVMap – пустое соответствие.
func NewVMap() *VMap { return &VMap{idx: map[any]int{}} }

// newVMapCap – пустое соответствие с местом под n ключей (слияние: ключей – как у одного из тел).
func newVMapCap(n int) *VMap {
	return &VMap{make([]Value, 0, n), make([]Value, 0, n), make(map[any]int, n)}
}

// Len – len(d).
func (m *VMap) Len() int { return len(m.keys) }

func (m *VMap) clone() Data {
	return &VMap{slices.Clone(m.keys), slices.Clone(m.vals), maps.Clone(m.idx)}
}

// Get – d.get(k).
func (m *VMap) Get(k Value) (Value, bool) {
	if i, ok := m.idx[KeyOf(k)]; ok {
		return m.vals[i], true
	}
	return nil, false
}

// Has – k in d.
func (m *VMap) Has(k Value) bool { _, ok := m.idx[KeyOf(k)]; return ok }

// Set – d[k] = v.
func (m *VMap) Set(k, v Value) {
	key := KeyOf(k)
	if i, ok := m.idx[key]; ok {
		m.vals[i] = v
		return
	}
	m.idx[key] = len(m.keys)
	m.keys = append(m.keys, k)
	m.vals = append(m.vals, v)
}

// Delete – del d[k] (нет ключа – ничего).
func (m *VMap) Delete(k Value) {
	key := KeyOf(k)
	i, ok := m.idx[key]
	if !ok {
		return
	}
	m.keys = slices.Delete(m.keys, i, i+1)
	m.vals = slices.Delete(m.vals, i, i+1)
	delete(m.idx, key)
	for j := i; j < len(m.keys); j++ {
		m.idx[KeyOf(m.keys[j])] = j
	}
}

// Keys – list(d); Values – list(d.values()). Не менять.
func (m *VMap) Keys() []Value   { return m.keys }
func (m *VMap) Values() []Value { return m.vals }

// KeySet – ключи «может быть» тела (Mk): у списка – frozenset номеров элементов; у структуры и соответствия – dict
// {ключ: элемент, как в D, с путей, где ключ есть} (_jb: значение ключа «может быть»; не меняется на месте – тело
// копируют с ним). Порядок обхода – порядок добавления (у Python у списка – порядок хешей: где он доходит до результата
// – conform/PYBUGS.md; у dict – тот же порядок добавления).
type KeySet struct {
	vals []Value
	idx  map[any]int
	els  []any // элементы ключей у dict (Entry у структуры, значение у соответствия); nil – множество
}

// NewKeySet – множество из значений.
func NewKeySet(xs ...Value) *KeySet {
	s := &KeySet{idx: map[any]int{}}
	for _, x := range xs {
		s.add(x)
	}
	return s
}

// NewKeyDict – пустой dict «может быть»-ключей с элементами.
func NewKeyDict() *KeySet { return &KeySet{idx: map[any]int{}, els: []any{}} }

func (s *KeySet) add(x Value) {
	k := KeyOf(x)
	if _, ok := s.idx[k]; !ok {
		s.idx[k] = len(s.vals)
		s.vals = append(s.vals, x)
		if s.els != nil {
			s.els = append(s.els, nil)
		}
	}
}

// Put – s[k] = el у dict: есть ключ – элемент заменяется на месте, нет – в конец.
func (s *KeySet) Put(x Value, el any) {
	k := KeyOf(x)
	if i, ok := s.idx[k]; ok {
		s.els[i] = el
		return
	}
	s.idx[k] = len(s.vals)
	s.vals = append(s.vals, x)
	s.els = append(s.els, el)
}

// Elem – s.get(k) у dict.
func (s *KeySet) Elem(x Value) (any, bool) {
	if s == nil || s.els == nil {
		return nil, false
	}
	i, ok := s.idx[KeyOf(x)]
	if !ok {
		return nil, false
	}
	return s.els[i], true
}

// IsDict – isinstance(mk, dict): ключи с элементами.
func (s *KeySet) IsDict() bool { return s != nil && s.els != nil }

// Elems – s.values() у dict (по порядку Values). Не менять.
func (s *KeySet) Elems() []any {
	if s == nil {
		return nil
	}
	return s.els
}

// Len – len(s); у nil – 0.
func (s *KeySet) Len() int {
	if s == nil {
		return 0
	}
	return len(s.vals)
}

// Has – x in s.
func (s *KeySet) Has(x Value) bool {
	if s == nil {
		return false
	}
	_, ok := s.idx[KeyOf(x)]
	return ok
}

// Values – элементы. Не менять.
func (s *KeySet) Values() []Value {
	if s == nil {
		return nil
	}
	return s.vals
}

// Union – s | o (новое множество, без элементов: только у множеств номеров и ключей).
func (s *KeySet) Union(o ...*KeySet) *KeySet {
	out := NewKeySet(s.Values()...)
	for _, x := range o {
		for _, v := range x.Values() {
			out.add(v)
		}
	}
	return out
}

// Without – s - {x} (у dict – {k: e for k, e in s.items() if k != x}).
func (s *KeySet) Without(x Value) *KeySet {
	out := NewKeySet()
	if s.IsDict() {
		out = NewKeyDict()
	}
	k := KeyOf(x)
	for i, v := range s.Values() {
		if KeyOf(v) != k {
			if out.els != nil {
				out.Put(v, s.els[i])
			} else {
				out.add(v)
			}
		}
	}
	return out
}

// MinInt – min(s) множества номеров.
func (s *KeySet) MinInt() int {
	m := 0
	for i, v := range s.Values() {
		n := IntIdx(v)
		if i == 0 || n < m {
			m = n
		}
	}
	return m
}

// MvEntry – «может быть»-ключ структуры (Mv): каким свойство было в пути, где оно есть, и после какого ключа (HasAfter
// = false – первым).
type MvEntry struct {
	E        Entry
	After    string
	HasAfter bool
}

// Mv – {ключ из Mk: (свойство, после какого ключа)} тела структуры.
type Mv = py.Dict[string, MvEntry]

// Body – содержимое коллекции в пути (_Body). D – элементы; Partial – есть неизвестные элементы (MB – только
// «может быть» на своих местах); SL – у «?» вызывали Вставить: обходится как структура; Mk – у неполного тела по
// ключам: какие ключи могут быть сверх D (nil – любые); Mv – у структуры с Mk (MECH maybe): каким ключ был в пути, где
// он есть (nil – не знаем). Tok – метка пути-владельца: другой путь тело не меняет, а копирует (State.W); H – дескриптор.
type Body struct {
	D       Data
	Partial int8
	SL      bool
	sd      bool // D – словарь, общий с другим телом (Jb: тела совпали); запись владельца – сначала свой (ownD)
	Tok     int64
	H       *Coll
	Mk      *KeySet
	Mv      *Mv
}

// bodyProps – тело с элементами по ключам одним выделением (тела структур создаются, копируются и сливаются чаще
// всего: два объекта на каждое – заметная доля выделений и работы сборщика мусора).
type bodyProps struct {
	b Body
	p Props
}

// bodyList – тело со списком одним выделением (тела массивов и колонок сливаются и копируются на каждом ветвлении).
type bodyList struct {
	b Body
	l List
}

// list – элементы v – список этого тела.
func (x *bodyList) list(v []Value) Data {
	x.l.V = v
	return &x.l
}

// collBody – коллекция с её первым телом одним выделением; collProps – и с элементами по ключам.
type collBody struct {
	c Coll
	b Body
}

type collProps struct {
	collBody
	p Props
}

// collList, collMap – коллекция с первым телом и его элементами (массив, соответствие) одним выделением.
type collList struct {
	collBody
	l List
}

type collMap struct {
	collBody
	m VMap
}

// Clone – своя копия тела для пути с меткой tok: поверхностная – вложенные коллекции – те же дескрипторы.
func (b *Body) Clone(rt *Rt, tok int64) *Body {
	rt.Copied++
	if p, ok := b.D.(*Props); ok {
		x := new(bodyProps)
		p.Dict.CopyKeysTo(&x.p.Dict)
		x.b = Body{&x.p, b.Partial, b.SL, false, tok, b.H, b.Mk, b.Mv}
		return &x.b
	}
	if l, ok := b.D.(*List); ok {
		x := new(bodyList)
		x.b = Body{x.list(slices.Clone(l.V)), b.Partial, b.SL, false, tok, b.H, b.Mk, b.Mv}
		return &x.b
	}
	return &Body{b.D.clone(), b.Partial, b.SL, false, tok, b.H, b.Mk, b.Mv}
}

// ownD – свой словарь элементов вместо общего с другим телом (sd): заголовок – новый, ключи и значения – общие до
// первой записи (ShareOf: запись в любой из двух – своей копией).
func (b *Body) ownD() {
	b.sd = false
	if p, ok := b.D.(*Props); ok {
		x := new(Props)
		x.ShareOf(&p.Dict)
		b.D = x
	}
}

// P – элементы тела по ключам (nil – тело не словарь свойств).
func (b *Body) P() *Props { p, _ := b.D.(*Props); return p }

// L – элементы списка (nil – тело не список).
func (b *Body) L() *List { l, _ := b.D.(*List); return l }

// M – элементы соответствия (nil – тело не соответствие).
func (b *Body) M() *VMap { m, _ := b.D.(*VMap); return m }

// IsList – isinstance(b.d, list).
func (b *Body) IsList() bool { _, ok := b.D.(*List); return ok }

// NewColl – Coll(kind, d, partial, g): d nil – пустые элементы вида; «?» – всегда неполный.
func (rt *Rt) NewColl(kind string, d Data, partial int8, g bool) *Coll {
	rt.uid++
	rt.LastUID = rt.uid
	var x *collBody
	if d == nil {
		// элементы новой коллекции (d=None Python): [] у массивов, {} у остальных – вместе с коллекцией
		switch kind {
		case "array", "farray":
			y := new(collList)
			x, d = &y.collBody, &y.l
		case "map", "fmap":
			y := new(collMap)
			y.m.idx = map[any]int{}
			x, d = &y.collBody, &y.m
		default:
			y := new(collProps)
			x, d = &y.collBody, &y.p
		}
	} else {
		x = new(collBody)
	}
	if partial == 0 && kind == "?" {
		partial = 1
	}
	c := &x.c
	c.Kind, c.UID, c.G = kind, rt.uid, g
	x.b = Body{D: d, Partial: partial, Tok: rt.Tok, H: c}
	c.B = &x.b
	return c
}

// Empty – Coll(kind): новая пустая коллекция.
func (rt *Rt) Empty(kind string) *Coll { return rt.NewColl(kind, nil, 0, false) }

// Arr – Coll("array", [элементы]).
func (rt *Rt) Arr(kind string, xs ...Value) *Coll { return rt.NewColl(kind, &List{xs}, 0, false) }

// Bool8 – partial Python (bool) → Partial.
func Bool8(b bool) int8 {
	if b {
		return 1
	}
	return 0
}

// MbHead – _mb_head: тело списка → (элементы, неполон ли) для кода, который элементы «может быть» не различает: при
// MB – известное начало до первого из них и неизвестный хвост.
func MbHead(b *Body) ([]Value, bool) {
	l := b.L().V
	if b.Partial == MB && b.Mk.Len() > 0 {
		return l[:min(b.Mk.MinInt(), len(l))], true
	}
	return l, b.Partial != 0
}

// Count – _count: количество – известное или «не меньше» известных элементов неполной коллекции.
func Count(known int, partial bool) Value {
	if !partial {
		return int64(known)
	}
	if known != 0 {
		return &AtLeast{known}
	}
	return U
}

// MayHave – _may_have: ключа нет в теле по ключам b – может ли он быть (неполное тело, ключ не исключён).
func MayHave(b *Body, key Value) bool {
	return b.Partial != 0 && (b.Mk == nil || b.Mk.Has(key))
}

// UnknownKeys – _unknown_keys: тело по ключам стало неполным без ограничения ключей.
func UnknownKeys(b *Body) { b.Partial, b.Mk, b.Mv = 1, nil, nil }

// KnownKeySet – _known_key_set: ключ записан или удалён – он больше не «может быть»; если неполнота тела была только
// в таких ключах, она уходит вместе с последним.
func KnownKeySet(b *Body, key Value) {
	if b.Mk == nil || !b.Mk.Has(key) {
		return
	}
	b.Mk = b.Mk.Without(key)
	b.Partial = Bool8(b.Mk.Len() > 0)
	if b.Mk.Len() == 0 {
		b.Mk = nil
	}
	if b.Mk != nil && b.Mv != nil && b.Mv.Len() > 0 {
		mv := &Mv{}
		for k, x := range b.Mv.All() {
			if KeyOf(k) != KeyOf(key) {
				mv.Set(k, x)
			}
		}
		if mv.Len() == 0 {
			mv = nil
		}
		b.Mv = mv
	} else {
		b.Mv = nil
	}
}

// Bd – _b: тело коллекции для чтения: пути st, без пути – созданное вместе с ней.
func Bd(c *Coll, st *State) *Body {
	if st == nil {
		return c.B
	}
	return st.R(c)
}
