// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/conform_py/base.py: кодек значений base для стенда и фикстур (enc, dec)
package base

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// Dumper – enc() стенда: значение → JSON (canon). Коллекция – uid и вид, тело (в пути St; nil – тело создания) – при
// первой встрече в этом дампе.
type Dumper struct {
	St   *State
	seen map[int64]bool
	memo map[any]any
}

// NewDumper – дамп значений в пути st (один на весь дамп: тело общей коллекции – один раз).
func NewDumper(st *State) *Dumper { return &Dumper{St: st, seen: map[int64]bool{}} }

// DumpExt – кодек значений, которых base не знает (макет и неизвестное mxl, схема компоновки dcs: их пакеты base не
// импортирует); ставит стенд (conform). false – значение не его.
var DumpExt func(x *Dumper, v Value) (any, bool)

// Memo – запись f() по ключу k раз на дамп (отпечаток макета: печатные формы – десятки МБ разбора).
func (x *Dumper) Memo(k any, f func() any) any {
	if r, ok := x.memo[k]; ok {
		return r
	}
	if x.memo == nil {
		x.memo = map[any]any{}
	}
	r := f()
	x.memo[k] = r
	return r
}

// Dump – enc(v, st): значение одним дампом.
func Dump(v Value, st *State) any { return NewDumper(st).Value(v) }

func srcList(s *Srcs) []any {
	out := []any{}
	for _, x := range s.List() {
		out = append(out, x)
	}
	return out
}

func (x *Dumper) list(vs []Value) []any {
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = x.Value(v)
	}
	return out
}

func (x *Dumper) Value(v Value) any {
	switch v {
	case U:
		return canon.O("$", "U")
	case NULL:
		return canon.O("$", "NULL")
	case Missing:
		return canon.O("$", "MISSING")
	case Blank:
		return canon.O("$", "BLANK")
	}
	switch y := v.(type) {
	case nil, bool, string, int64, *big.Int:
		return y
	case int:
		return int64(y)
	case float64:
		return canon.O("F", py.FloatRepr(y))
	case TInt:
		return canon.O("TInt", y.V, "src", srcList(y.Src))
	case TFloat:
		return canon.O("TFloat", py.FloatRepr(y.V), "src", srcList(y.Src))
	case Tuple:
		return x.list(y)
	case []Value:
		return x.list(y)
	case []string:
		out := make([]any, len(y))
		for i, s := range y {
			out[i] = s
		}
		return out
	case *Coll:
		r := canon.O("coll", y.UID, "kind", y.Kind)
		if y.G {
			r = append(r, canon.KV{K: "g", V: true})
		}
		if !x.seen[y.UID] {
			x.seen[y.UID] = true
			b := y.B
			if x.St != nil {
				b = x.St.R(y)
			}
			r = append(r, canon.KV{K: "body", V: x.body(b, y.Kind)})
		}
		return r
	case *KV:
		return canon.O("@", "KV", "key", x.Value(y.Key), "value", x.Value(y.Value))
	case *MaybeItem:
		return canon.O("@", "MaybeItem", "v", x.Value(y.V))
	case *Maybe:
		return canon.O("@", "Maybe", "v", x.Value(y.V))
	case *XmlText:
		return canon.O("@", "XmlText", "value", x.Value(y.Value))
	case *Bin:
		return canon.O("@", "Bin", "b", hex.EncodeToString(y.B))
	case *TypeDesc:
		names := make([]any, len(y.Names))
		for i, n := range y.Names {
			names[i] = n
		}
		quals := make([]any, len(y.Quals))
		for i, q := range y.Quals {
			quals[i] = []any{q.K, x.Value(q.V)}
		}
		return canon.O("@", "TypeDesc", "names", names, "quals", quals)
	case *OneOf:
		return canon.O("@", "OneOf", "vals", x.list(y.Vals))
	case *MaybeLines:
		parts := make([]any, len(y.Parts))
		for i, p := range y.Parts {
			parts[i] = []any{p.Text, p.Maybe}
		}
		return canon.O("@", "MaybeLines", "parts", parts)
	case *Date:
		return canon.O("@", "Date", "s", y.S)
	case *Ref:
		return canon.O("@", "Ref", "kind", y.Kind, "type", y.Type, "name", y.Name, "pres", x.Value(y.Pres), "new", y.New,
			"born", y.Born)
	case *TypeV:
		return canon.O("@", "TypeV", "name", y.Name)
	case *SysVal:
		return canon.O("@", "SysVal", "enum", y.Enum, "name", y.Name)
	case *Item:
		return canon.O("@", "Item", "key", y.Key)
	case *Sp:
		return canon.O("@", "Sp", "kind", y.Kind, "name", y.Name)
	case *Some:
		return canon.O("@", "Some", "kind", y.Kind, "pres", x.Value(y.Pres))
	case *DcsField:
		return canon.O("@", "DcsField", "path", y.Path)
	case *AsDoc:
		return canon.O("@", "AsDoc", "key", y.Key, "name", y.Name)
	case *Opaque:
		return canon.O("@", "Opaque", "kind", y.Kind, "text", y.Text)
	case *Uid:
		return canon.O("@", "Uid", "v", y.V)
	case *AtLeast:
		return canon.O("@", "AtLeast", "n", int64(y.N))
	case *Line:
		return canon.O("@", "Line", "width", x.Value(y.Width), "style", y.Style)
	case *FontV:
		return canon.O("@", "FontV", "face", x.Value(y.Face), "pt", x.Value(y.Pt), "bold", x.Value(y.Bold), "italic",
			x.Value(y.Italic), "underline", x.Value(y.Underline))
	case *Ops:
		return canon.O("@", "Ops", "items", x.list(y.Items()), "h", x.Value(y.H), "w", x.Value(y.W), "top", x.Value(y.Top),
			"forks", int64(y.Forks))
	case PyDT:
		return canon.O("@", "datetime", "v", []any{int64(y.Year()), int64(y.Month()), int64(y.Day()), int64(y.Hour()),
			int64(y.Minute()), int64(y.Second())})
	case []NV:
		out := canon.Obj{} // шрифт оформления: как словарь у _plain
		for _, kv := range y {
			out = append(out, canon.KV{K: kv.N, V: x.Value(kv.V)})
		}
		return out
	}
	if DumpExt != nil {
		if r, ok := DumpExt(x, v); ok {
			return r
		}
	}
	// enc: raise TypeError – значения без кодека (и без DumpExt) – падение входа «TypeError», как у Python
	py.Throw("TypeError", fmt.Sprintf("значение без кодека: %T", v))
	return nil
}

func (x *Dumper) entry(e Entry) []any { return []any{e.Name, x.Value(e.V), e.Implicit} }

func (x *Dumper) body(b *Body, kind string) canon.Obj {
	var r canon.Obj
	switch d := b.D.(type) {
	case *List:
		r = canon.O("list", x.list(d.V))
	case *VMap:
		m := []any{}
		for i, k := range d.Keys() {
			m = append(m, []any{x.Value(k), x.Value(d.Values()[i])})
		}
		r = canon.O("map", m)
	case *Props:
		ps := []any{}
		for k, e := range d.All() {
			ps = append(ps, append([]any{k}, x.entry(e)...))
		}
		r = canon.O("props", ps)
	default:
		panic(fmt.Sprintf("тело без кодека: %T", b.D))
	}
	r = append(r, canon.KV{K: "partial", V: int64(b.Partial)})
	if b.SL {
		r = append(r, canon.KV{K: "sl", V: true})
	}
	if b.Mk != nil {
		ks := canon.Set{}
		for _, k := range b.Mk.Values() {
			ks = append(ks, NewDumper(nil).Value(k))
		}
		r = append(r, canon.KV{K: "mk", V: ks})
	}
	if b.Mv != nil {
		mv := []any{}
		for k, e := range b.Mv.All() {
			var after any
			if e.HasAfter {
				after = e.After
			}
			mv = append(mv, []any{k, x.entry(e.E), after})
		}
		r = append(r, canon.KV{K: "mv", V: mv})
	}
	return r
}

// Undump – dec() стенда: JSON (canon.Parse) → значение; {"new": вид, ...} – новая коллекция (элементы – раньше неё).
func (rt *Rt) Undump(j any) Value {
	switch y := j.(type) {
	case nil, bool, string, int64, *big.Int:
		return y
	case []any:
		out := make(Tuple, len(y))
		for i, v := range y {
			out[i] = rt.Undump(v)
		}
		return out
	case canon.Obj:
		return rt.undumpObj(y)
	}
	panic(fmt.Sprintf("Undump: %T", j))
}

func parseF(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic(err)
	}
	return f
}

func (rt *Rt) undumpList(l []any) []Value {
	out := make([]Value, len(l))
	for i, v := range l {
		out[i] = rt.Undump(v)
	}
	return out
}

func srcsOf(l []any) *Srcs {
	var s []string
	for _, x := range l {
		s = append(s, x.(string))
	}
	return NewSrcs(s...)
}

func (rt *Rt) undumpObj(o canon.Obj) Value {
	if f, ok := o.Get("F"); ok {
		return parseF(f.(string))
	}
	if v, ok := o.Get("TInt"); ok {
		return Traced(v, srcsOf(objList(o, "src")))
	}
	if v, ok := o.Get("TFloat"); ok {
		return Traced(parseF(v.(string)), srcsOf(objList(o, "src")))
	}
	if v, ok := o.Get("$"); ok {
		return map[string]Value{"U": U, "NULL": NULL, "MISSING": Missing, "BLANK": Blank}[v.(string)]
	}
	if k, ok := o.Get("new"); ok && objGet(o, "@") == nil {
		kind := k.(string)
		var d Data
		if l, ok := o.Get("list"); ok {
			d = &List{rt.undumpList(l.([]any))}
		} else if m, ok := o.Get("map"); ok {
			vm := NewVMap()
			for _, kv := range m.([]any) {
				p := kv.([]any)
				key := rt.Undump(p[0])
				vm.Set(key, rt.Undump(p[1]))
			}
			d = vm
		} else {
			ps := NewProps()
			for _, kv := range objList(o, "props") {
				p := kv.([]any)
				n := p[0].(string)
				ps.Set(py.Lower(n), E(n, rt.Undump(p[1])))
			}
			d = ps
		}
		var partial int64
		if p, ok := o.Get("partial"); ok {
			partial = p.(int64)
		}
		c := rt.NewColl(kind, d, int8(partial), false)
		if mk, ok := o.Get("mk"); ok {
			c.B.Mk = NewKeySet(rt.undumpList(mk.([]any))...)
		}
		return c
	}
	s := func(k string) string { return objStr(o, k) }
	switch objStr(o, "@") {
	case "KV":
		return &KV{rt.Undump(objGet(o, "key")), rt.Undump(objGet(o, "value"))}
	case "XmlText":
		return NewXmlText(rt.Undump(objGet(o, "value")))
	case "Bin":
		b, err := hex.DecodeString(s("b"))
		if err != nil {
			panic(err)
		}
		return &Bin{b}
	case "TypeDesc":
		td := &TypeDesc{}
		for _, n := range objList(o, "names") {
			td.Names = append(td.Names, n.(string))
		}
		for _, q := range objList(o, "quals") {
			p := q.([]any)
			td.Quals = append(td.Quals, Qual{p[0].(string), rt.Undump(p[1])})
		}
		return td
	case "OneOf":
		return &OneOf{rt.undumpList(objList(o, "vals"))}
	case "MaybeLines":
		ml := &MaybeLines{}
		for _, p := range objList(o, "parts") {
			q := p.([]any)
			ml.Parts = append(ml.Parts, LinePart{q[0].(string), q[1].(bool)})
		}
		return ml
	case "Maybe":
		return &Maybe{rt.Undump(objGet(o, "v"))}
	case "MaybeItem":
		return &MaybeItem{rt.Undump(objGet(o, "v"))}
	case "Date":
		return &Date{s("s")}
	case "Ref":
		return &Ref{Kind: s("kind"), Type: s("type"), Name: s("name"), Pres: rt.Undump(objGet(o, "pres")), New: objBool(o, "new"),
			Born: objBool(o, "born")}
	case "TypeV":
		return &TypeV{s("name")}
	case "SysVal":
		return &SysVal{s("enum"), s("name")}
	case "Item":
		return &Item{s("key")}
	case "Sp":
		return &Sp{s("kind"), s("name")}
	case "Some":
		return &Some{s("kind"), rt.Undump(objGet(o, "pres"))}
	case "DcsField":
		return &DcsField{s("path")}
	case "Opaque":
		return &Opaque{s("kind"), s("text")}
	case "Uid":
		return &Uid{s("v")}
	case "AtLeast":
		return &AtLeast{int(objGet(o, "n").(int64))}
	}
	panic(fmt.Sprintf("Undump: %s", canon.Encode(o)))
}

func objGet(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

func objStr(o canon.Obj, k string) string { s, _ := objGet(o, k).(string); return s }

func objBool(o canon.Obj, k string) bool { b, _ := objGet(o, k).(bool); return b }

func objList(o canon.Obj, k string) []any { l, _ := objGet(o, k).([]any); return l }
