// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"hash/crc32"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// typeName – type(v).__name__ Python (для «type(x) is type(y)» атомов и объектов).
func typeName(v Value) string {
	switch v.(type) {
	case *Date:
		return "Date"
	case *Ref:
		return "Ref"
	case *TypeV:
		return "TypeV"
	case *SysVal:
		return "SysVal"
	case *Item:
		return "Item"
	case *Sp:
		return "Sp"
	case *OneOf:
		return "OneOf"
	case *MaybeLines:
		return "MaybeLines"
	case *Some:
		return "Some"
	case *DcsField:
		return "DcsField"
	case *AsDoc:
		return "AsDoc"
	case *Opaque:
		return "Opaque"
	case *TypeDesc:
		return "TypeDesc"
	case *Uid:
		return "Uid"
	case *XmlText:
		return "XmlText"
	case *Bin:
		return "Bin"
	case *AtLeast:
		return "AtLeast"
	case *Maybe:
		return "Maybe"
	case *MaybeItem:
		return "MaybeItem"
	case *KV:
		return "KV"
	case *Coll:
		return "Coll"
	case *Ops:
		return "Ops"
	case *Line:
		return "Line"
	case *FontV:
		return "FontV"
	case Tuple:
		return "tuple"
	case *unknownT:
		return "_Unknown"
	case *nullT:
		return "_Null"
	case *atomT:
		return "_Atom"
	}
	return "?"
}

// PyTypeName – type(v).__name__ Python любого значения (тексты AttributeError: «'_Unknown' object has no attribute ...»).
func PyTypeName(v Value) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case TInt:
		return "TInt"
	case TFloat:
		return "TFloat"
	}
	return typeName(v)
}

// Truth – truth: значение условия; число платформа приводит к Булево (0 – Ложь), количество неполной коллекции с
// известными элементами – Истина.
func Truth(v Value) Value {
	if b, ok := v.(bool); ok {
		return b
	}
	if Num(v) {
		return !IsZero(v)
	}
	if a, ok := v.(*AtLeast); ok && a.N > 0 {
		return true
	}
	return U
}

// Eq1C – eq: равенство 1С: разные типы не равны; неизвестное – U.
func (rt *Rt) Eq1C(a, b Value) Value {
	la, aa := a.(*AtLeast)
	lb, ab := b.(*AtLeast)
	if aa || ab {
		lo, x := la, b
		if !aa {
			lo, x = lb, a
		}
		if Num(x) && Lt(x, int64(lo.N)) {
			return false
		}
		return U
	}
	oa, a1 := a.(*OneOf)
	ob, b1 := b.(*OneOf)
	if a1 || b1 {
		xs, ys := []Value{a}, []Value{b}
		if a1 {
			xs = oa.Vals
		}
		if b1 {
			ys = ob.Vals
		}
		var got []Value
		for _, x := range xs {
			for _, y := range ys {
				r := rt.Eq1C(x, y)
				if !slices.ContainsFunc(got, func(g Value) bool { return g == r }) {
					got = append(got, r)
				}
			}
		}
		if len(got) == 1 {
			return got[0]
		}
		return U
	}
	if Ext && extFilledUndef(a, b) {
		return false // (Ext) заполненное – не Неопределено: ext_filled_undef.go
	}
	ka, kb := Kind(a), Kind(b)
	if ka == "?" || kb == "?" {
		return U
	}
	if ka == "obj" || kb == "obj" {
		return Is(a, b)
	}
	if ka == "xml" || kb == "xml" {
		// строка XML сериализатора: две – по своему тексту, с обычной строкой – неизвестно
		if ka == kb {
			ta, oka := a.(*XmlText).Text(rt)
			tb, okb := b.(*XmlText).Text(rt)
			if !oka || !okb {
				return U
			}
			return ta == tb
		}
		if ka == "str" || kb == "str" {
			return U
		}
		return false
	}
	if ka != kb {
		return false
	}
	_, sa := a.(*Some)
	_, sb := b.(*Some)
	if sa || sb {
		other := a
		if sa {
			other = b
		}
		if _, ok := other.(*Some); !ok && rt.Filled(other, nil) == false {
			return false
		}
		return U
	}
	if ka == "Ref" {
		x, y := a.(*Ref), b.(*Ref)
		if x.Type != y.Type {
			return false
		}
		if x.Kind == "empty" || y.Kind == "empty" {
			return x.Kind == y.Kind
		}
		if x.Kind == "filled" || y.Kind == "filled" {
			// какой объект – неизвестно, но то же значение (из одной ячейки, через временные таблицы и выгрузки) равно
			// себе: атомы при ветвлении не копируются, а заполненную ссылку каждый раз создают заново
			if x == y {
				return true
			}
			if Ext && x.Kind == y.Kind && x.Name != "" && y.Name != "" {
				return x.Name == y.Name // (Ext) ссылки с идентификатором объекта базы: rt/ext_base_rows.go
			}
			return U
		}
		return x.Name == y.Name
	}
	return Eq(a, b)
}

// Filled – filled: отличается ли значение от пустого значения своего типа (Ложь у Булево – пустое). Встроенная
// ЗначениеЗаполнено отличается только Булево (Builtins). st – путь, в котором читать коллекцию.
func (rt *Rt) Filled(v Value, st *State) Value {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case *Some, *XmlText:
		return true
	case *AtLeast:
		if x.N > 0 {
			return true
		}
		return U
	case string:
		return py.Strip(x) != ""
	case *DcsField:
		return x.Path != ""
	case *Date:
		return !Eq(x, EmptyDate)
	case *Ref:
		return x.Kind != "empty"
	case *Uid:
		if rt.Mech.Platform {
			return strings.ReplaceAll(strings.ReplaceAll(x.V, "0", ""), "-", "") != ""
		}
		return U
	case *Coll:
		switch {
		case x.Kind == "p:vt":
			d, unsure := VtState(VtRows(x, st), st)
			for _, r := range d {
				if !VtMaybe(r, st) {
					return true
				}
			}
			if unsure {
				return U
			}
			return false
		case ItemsKinds[x.Kind]:
			return rt.Filled(ItemsList(x, st), st)
		case x.Kind == "p:recset" && Bd(x, st).P().Has("\x00mov"):
			// набор записей движений документа: заполнен, если в нём есть записи
			d := Bd(x, st).P()
			rows, _ := d.Get1("\x00rows")
			rs, ok := rows.(Tuple)
			if d.Has("\x00read") || !ok {
				return U
			}
			if len(rs) > 0 {
				return true
			}
			if d.Has("\x00partial") {
				return U
			}
			return false
		case x.Kind != "?":
			if st == nil {
				py.Throw("AttributeError", "'NoneType' object has no attribute 'r'")
			}
			b := st.R(x)
			if b.D.Len() > 0 {
				return true
			}
			if b.Partial != 0 {
				return U
			}
			return false
		}
		return U
	case *Item:
		if x.Key != "" {
			return true
		}
		return U
	case *Sp:
		if x.Kind == "table" {
			return false
		}
		return U
	}
	if v == NULL {
		return false
	}
	if Num(v) {
		return !IsZero(v)
	}
	return U
}

var nstrRe = pyre.MustCompile(`(\w+)\s*=\s*'((?:[^']|'')*)'`, 0)

// nstrMemo – итог Nstr по тексту на процесс: НСтр – чистая функция строки, а её аргумент – почти всегда литерал кода,
// одни и те же тексты в каждом прогоне (разбор регуляркой – заметная доля formcode). Длинные тексты и сверх
// nstrMemoMax байт не запоминаются.
var (
	nstrMemo  sync.Map // string → string
	nstrMemoN atomic.Int64
)

const nstrMemoMax = 32 << 20

// Nstr – НСтр: вариант ru (или первый) из «ru = '...'; en = '...'».
func Nstr(s string) string {
	if v, ok := nstrMemo.Load(s); ok {
		return v.(string)
	}
	if len(s) > 4096 || nstrMemoN.Load() >= nstrMemoMax {
		return nstr(s)
	}
	k := strings.Clone(s) // s – бывает срезом текста модуля: память не держит его целиком
	out := nstr(k)
	if _, had := nstrMemo.LoadOrStore(k, out); !had {
		nstrMemoN.Add(int64(len(k) + len(out)))
	}
	return out
}

func nstr(s string) string {
	ms := nstrRe.FindIter(s)
	if len(ms) == 0 {
		return s
	}
	d := map[string]string{}
	for _, m := range ms {
		d[py.Lower(m.Group(1))] = strings.ReplaceAll(m.Group(2), "''", "'")
	}
	if v, ok := d["ru"]; ok {
		return v
	}
	return strings.ReplaceAll(ms[0].Group(2), "''", "'")
}

// XmlCanon – _xml_canon: текст значения вместо XML сериализатора (ЗначениеВСтрокуXML, хеш настроек):
// детерминированный – одинаковые значения дают одинаковый текст. Общая ссылка внутри – по номеру первого появления
// (memo: uid → номер). Неизвестное внутри – ok = false (None).
func XmlCanon(rt *Rt, v Value, st *State, memo map[int64]int) (string, bool) {
	if memo == nil {
		memo = map[int64]int{}
	}
	if v == NULL {
		return "null", true
	}
	switch x := v.(type) {
	case nil:
		return "~", true
	case bool:
		if x {
			return "b:1", true
		}
		return "b:0", true
	case string:
		return "s:" + string(canon.Encode(x)), true
	case *Date:
		return "d:" + x.S, true
	case *Ref:
		if x.Kind == "filled" && !(Ext && x.Name != "") {
			return "", false
		}
		return "r:" + x.Kind + ":" + x.Type + ":" + x.Name, true
	case *SysVal:
		return "e:" + x.Enum + "." + x.Name, true
	case *DcsField:
		return "f:" + x.Path, true
	case *TypeDesc:
		names := slices.Clone(x.Names)
		slices.Sort(names)
		return "t:" + strings.Join(names, ",") + ":" + qualsRepr(x.Quals), true
	case *TypeV:
		return "T:" + x.Name, true
	case *Uid:
		if strings.HasPrefix(x.V, "#") {
			return "", false
		}
		return "g:" + x.V, true
	case *XmlText:
		t, ok := x.Text(rt)
		if !ok {
			return "", false
		}
		return "x:" + t, true
	case *Bin:
		return "h:" + x.Text(), true
	case *KV:
		k, ok1 := XmlCanon(rt, x.Key, st, memo)
		y, ok2 := XmlCanon(rt, x.Value, st, memo)
		if !ok1 || !ok2 {
			return "", false
		}
		return "kv(" + k + "," + y + ")", true
	case *Coll:
		if x.Kind == "?" {
			return "", false
		}
		if n, ok := memo[x.UID]; ok {
			return "@" + strconv.Itoa(n), true
		}
		memo[x.UID] = len(memo)
		b := Bd(x, st)
		if b.Partial != 0 {
			return "", false
		}
		var parts []string
		switch d := b.D.(type) {
		case *List:
			ok := true
			for _, e := range d.V {
				p, k := XmlCanon(rt, e, st, memo)
				ok = ok && k
				parts = append(parts, p)
			}
			if !ok {
				return "", false
			}
		case *VMap:
			for i, k := range d.keys {
				parts = append(parts, pyStrCanon(XmlCanon(rt, k, st, memo))+"="+
					pyStrCanon(XmlCanon(rt, d.vals[i], st, memo)))
			}
			slices.Sort(parts)
			for _, p := range parts {
				if strings.HasPrefix(p, "None=") || strings.HasSuffix(p, "=None") {
					return "", false
				}
			}
		case *Props:
			keys := slices.Clone(d.Keys())
			slices.Sort(keys)
			for _, k := range keys {
				if strings.HasPrefix(x.Kind, "p:") && strings.HasPrefix(k, "доступн") {
					continue
				}
				e, _ := d.Get(k)
				if e.V == U && CanonDefaults[k] {
					parts = append(parts, k+"=~dflt")
				} else {
					parts = append(parts, k+"="+pyStrCanon(XmlCanon(rt, e.V, st, memo)))
				}
			}
			for _, p := range parts {
				if strings.HasSuffix(p, "=None") {
					return "", false
				}
			}
		}
		return x.Kind + "[" + strings.Join(parts, ";") + "]", true
	}
	if Num(v) {
		if IsIntegerV(v) {
			return "n:" + py.Str(IntOf(v)), true
		}
		return "n:" + py.FloatRepr(FloatOf(v)), true
	}
	return "", false
}

// pyStrCanon – str() результата XmlCanon в f-строке: None – «None».
func pyStrCanon(s string, ok bool) string {
	if !ok {
		return "None"
	}
	return s
}

// qualsRepr – str(sorted(quals)) Python: [('digits', 10), ('fraction', 2)].
func qualsRepr(qs []Qual) string {
	qs = slices.Clone(qs)
	slices.SortStableFunc(qs, func(a, b Qual) int {
		if c := strings.Compare(a.K, b.K); c != 0 {
			return c
		}
		if Lt(a.V, b.V) {
			return -1
		}
		if Lt(b.V, a.V) {
			return 1
		}
		return 0
	})
	var sb strings.Builder
	sb.WriteByte('[')
	for i, q := range qs {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("(" + py.ReprStr(q.K) + ", " + Repr(q.V) + ")")
	}
	sb.WriteByte(']')
	return sb.String()
}

// Repr – repr() простого значения Python (строка, число, bool, None, кортеж); остальное – <тип>.
func Repr(v Value) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return py.ReprStr(x)
	case Tuple:
		var sb strings.Builder
		sb.WriteByte('(')
		for i, y := range x {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(Repr(y))
		}
		if len(x) == 1 {
			sb.WriteByte(',')
		}
		sb.WriteByte(')')
		return sb.String()
	}
	if IsNumber(v) {
		return py.Str(Plain(v))
	}
	return "<" + typeName(v) + ">"
}

// HashBytes – _hash_bytes: ХешированиеДанных.Добавить: строка – байты UTF-8, ДвоичныеДанные – как есть, строка XML
// сериализатора – её текст; другое и неизвестное – ok = false.
func HashBytes(rt *Rt, x Value) ([]byte, bool) {
	switch v := x.(type) {
	case string:
		return []byte(v), true
	case *Bin:
		return v.B, true
	case *XmlText:
		t, ok := v.Text(rt)
		if !ok {
			return nil, false
		}
		return []byte(t), true
	}
	return nil, false
}

// HashSum – _hash_sum: ХешСумма по функции (ХешФункция.MD5, SHA1, SHA256, CRC32): CRC32 – число, остальные –
// ДвоичныеДанные; known = false – данные неизвестны (U).
func HashSum(fn Value, data []byte, known bool) Value {
	f, ok := fn.(*SysVal)
	if !ok || !known {
		return U
	}
	switch f.Name {
	case "crc32":
		return int64(crc32.ChecksumIEEE(data))
	case "md5":
		s := md5.Sum(data)
		return &Bin{s[:]}
	case "sha1":
		s := sha1.Sum(data)
		return &Bin{s[:]}
	case "sha256":
		s := sha256.Sum256(data)
		return &Bin{s[:]}
	case "sha384":
		s := sha512.Sum384(data)
		return &Bin{s[:]}
	case "sha512":
		s := sha512.Sum512(data)
		return &Bin{s[:]}
	}
	return U
}

// PlainProp – _plain: значение свойства созданного элемента для Form.xml: строка, число, булево, значение системного
// перечисления («перечисление.значение»), картинка из библиотеки; остальное – nil (None).
func PlainProp(v Value) Value {
	switch x := v.(type) {
	case string, bool:
		return v
	case *SysVal:
		return x.Enum + "." + x.Name
	case *Opaque:
		if x.Kind == "картинка" && x.Text != "" {
			return "картинка:" + x.Text
		}
		return nil
	}
	if IsNumber(v) {
		return v
	}
	return nil
}

// TypeName – _type_name: имя типа Тип("...") – нижний регистр, английское имя – русское.
func TypeName(s string) string {
	head, rest, _ := strings.Cut(py.Lower(py.Strip(s)), ".")
	head = Get(TypeAliases, head, head)
	if rest != "" {
		return head + "." + rest
	}
	return head
}

var refTypeRe = pyre.MustCompile(`(?:cfg:)?(\w+Ref)\.(.+)$`, 0)

// FilledValue – filled_value: значение обязательного реквизита записанного объекта: заполнено, какое – неизвестно;
// булево – Ложь.
func FilledValue(types []string) Value {
	var ts []string
	for _, t := range types {
		if t != "" {
			ts = append(ts, t)
		}
	}
	if len(ts) != 1 {
		return U
	}
	switch ts[0] {
	case "xs:boolean":
		return false
	case "xs:decimal":
		return &Some{Kind: "num"}
	case "xs:string":
		return &Some{Kind: "str"}
	case "xs:dateTime":
		return &Some{Kind: "Date"}
	}
	if r, ok := EmptyValue(ts).(*Ref); ok {
		return &Ref{Kind: "filled", Type: r.Type}
	}
	return U
}

// EmptyValue – empty_value: пустое значение типа реквизита – так он заполнен у нового объекта; составной тип –
// Неопределено.
func EmptyValue(types []string) Value {
	var ts []string
	for _, t := range types {
		if t != "" {
			ts = append(ts, t)
		}
	}
	if len(ts) != 1 {
		return nil
	}
	t := ts[0]
	switch t {
	case "xs:boolean":
		return false
	case "xs:decimal":
		return int64(0)
	case "xs:string":
		return ""
	case "xs:dateTime":
		return EmptyDate
	case "v8:UUID":
		return ZeroUid // УникальныйИдентификатор: пустой – нулевой, как у платформы
	}
	if m := refTypeRe.Match(t); m != nil {
		if p, ok := XmlRef.Get(m.Group(1)); ok {
			return &Ref{Kind: "empty", Type: p + "." + py.Lower(m.Group(2))}
		}
	}
	return U
}
