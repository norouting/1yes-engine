// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"slices"

	"github.com/1yes-pro/engine/internal/py"
)

// Valueish – _valueish: объект-значение – строка XML или объект, который сливается по значению.
func Valueish(v Value) bool {
	switch x := v.(type) {
	case *XmlText:
		return true
	case *Coll:
		return ByValue[x.Kind] && !x.G
	}
	return false
}

// Merger – слияние значений двух путей (m в _jb и _jd: jv или _Merge).
type Merger func(x, y Value) Value

// Jv – jv: слияние значений двух путей: совпало – значение, разошлось – U. Коллекция – одна и та же (дескриптор),
// её тела сливаются отдельно (JoinBodies).
func (rt *Rt) Jv(x, y Value) Value {
	if Is(x, y) {
		return x
	}
	if kx, ok := x.(*KV); ok {
		if ky, ok := y.(*KV); ok {
			return &KV{rt.Jv(kx.Key, ky.Key), rt.Jv(kx.Value, ky.Value)}
		}
	}
	_, xc := x.(*Coll)
	_, xkv := x.(*KV)
	if SameType(x, y) && !xc && !xkv && Eq(x, y) {
		if !IsTraced(x) && !IsTraced(y) {
			return x
		}
		return Traced(x, SrcOf(x).Union(SrcOf(y)))
	}
	if Ext {
		if v, ok := extTsJoin(x, y); ok {
			return v // (base.Ext) табличная часть объекта, строки которой пути изменили по-разному: ext_ts_join.go
		}
	}
	if ox, ok := x.(*Ops); ok {
		if oy, ok := y.(*Ops); ok {
			return OpsJoin(ox, oy)
		}
	}
	if rt.Optimistic {
		// неизвестное уступает известному, кроме пустого (Неопределено, пустая строка): строка, собранная из
		// неизвестного, остаётся неизвестной, а не пустой
		_, ykv := y.(*KV)
		if x == U && y != U && !ykv && y != nil && !Eq(y, "") {
			return y
		}
		if y == U && x != U && !xkv && x != nil && !Eq(x, "") {
			if rt.Mix.Else {
				return U
			}
			rt.Mix.Fill = true
			return x
		}
		// разные известные значения: у ветвления по неизвестному условию второй путь – ветка «Иначе»
		if SameType(x, y) && knownScalar(x) && !Eq(x, "") && !Eq(y, "") {
			rt.Mix.Pick = true
			return y
		}
	}
	return U
}

// knownScalar – isinstance(x, (str, int, float, Date, Ref, SysVal)) and not isinstance(x, bool).
func knownScalar(x Value) bool {
	switch x.(type) {
	case string, int64, TInt, float64, TFloat, *Date, *Ref, *SysVal:
		return true
	case nil, bool:
		return false
	}
	return Num(x)
}

// sameEntry – «e is f» кортежей свойств: в Go свойство – значение, тождественные кортежи Python – с тождественными
// полями (слияние тождественных значений даёт то же значение – результат тот же).
func sameEntry(e, f Entry) bool { return e.Name == f.Name && e.Implicit == f.Implicit && Is(e.V, f.V) }

// Jb – _jb: слияние двух тел одной коллекции (пути разошлись): совпало – значение, разошлось – U (m – слияние
// значений); элемент списка есть не в обоих – есть неизвестные элементы, ключ есть не в обоих – этот ключ «может
// быть» (Mk: остальных ключей точно нет, если оба тела не были неполными без ограничения).
func (rt *Rt) Jb(x, y *Body, tok int64, m Merger) *Body {
	if m == nil {
		m = rt.Jv
	}
	rt.Copied++
	partial := x.Partial
	if partial == 0 {
		partial = y.Partial
	}
	var b *Body
	var bp *bodyProps
	var bl *bodyList
	share := false // тела совпали по ключам и свойствам – словарь слитого тела – словарь x (Body.sd)
	switch xd := x.D.(type) {
	case *Props:
		if share = propsSame(xd, y.P()); share {
			b = new(Body)
		} else {
			bp = new(bodyProps)
			b = &bp.b
		}
	case *List:
		bl = new(bodyList)
		b = &bl.b
	default:
		b = new(Body)
	}
	b.Partial, b.Tok, b.H, b.SL = partial, tok, x.H, x.SL || y.SL
	if xl, ok := x.D.(*List); ok {
		yd := y.D.(*List).V
		xd := xl.V
		h := x.H.Kind
		if rt.Mech.Maybe && (h == "p:list:vl" || h == "p:list:vtcol" || h == "array" || h == "p:list:vtrow") &&
			(x.Partial == 0 || x.Partial == MB) && (y.Partial == 0 || y.Partial == MB) && !rt.Optimistic {
			// список значений и колонки таблицы значений: элементы, которые добавил только один путь (общее начало у
			// путей одно), – «может быть» на своих местах
			short, long := xd, yd
			longIsX := false
			if len(xd) > len(yd) {
				short, long, longIsX = yd, xd, true
			}
			var sub []int
			if len(short) < len(long) {
				sub = subseq(short, long)
			}
			if sub != nil {
				// один путь удалил или добавил элементы в середине: элементы другого – те же, по ссылке; которых нет
				// в одном из путей – «может быть»
				var sx, sy []int
				if longIsX {
					sx = sub
				} else {
					sy = sub
				}
				in := map[int]bool{}
				for _, i := range sub {
					in[i] = true
				}
				mk := remapMk(x, sx).Union(remapMk(y, sy))
				for i := range long {
					if !in[i] {
						mk.add(int64(i))
					}
				}
				b.D = bl.list(slices.Clone(long))
				b.Mk, b.Partial = nil, 0
				if mk.Len() > 0 {
					b.Mk, b.Partial = mk, MB
				}
				return b
			}
			// общее начало – поэлементно; элемент стал неизвестным – просто неполный (ниже)
			head := make([]Value, 0, len(short))
			for i := range min(len(xd), len(yd)) {
				if Is(xd[i], yd[i]) {
					head = append(head, xd[i])
				} else {
					head = append(head, m(xd[i], yd[i]))
				}
			}
			known := true
			for _, e := range head {
				if e == U {
					known = false
					break
				}
			}
			if known {
				mk := NewKeySet()
				if x.Partial == MB {
					mk = mk.Union(x.Mk)
				}
				if y.Partial == MB {
					mk = mk.Union(y.Mk)
				}
				for i := len(short); i < len(long); i++ {
					mk.add(int64(i))
				}
				b.D = bl.list(append(head, long[len(short):]...))
				b.Mk, b.Partial = nil, 0
				if mk.Len() > 0 {
					b.Mk, b.Partial = mk, MB
				}
				return b
			}
		}
		if b.Partial == MB {
			b.Partial = 1 // «может быть» на своих местах – только у слияния выше; здесь просто неполный
		}
		d := make([]Value, 0, min(len(xd), len(yd)))
		for i := range min(len(xd), len(yd)) {
			if Is(xd[i], yd[i]) {
				d = append(d, xd[i])
			} else {
				d = append(d, m(xd[i], yd[i]))
			}
		}
		if rt.Optimistic && len(xd) != len(yd) {
			// режим примерных данных: элементы, которые добавил один путь, остаются известными
			longer := yd
			if len(xd) > len(yd) {
				longer = xd
			}
			b.D = bl.list(append(d, longer[len(d):]...))
			return b
		}
		b.D = bl.list(d)
		if b.Partial == 0 && len(xd) != len(yd) {
			b.Partial = 1
		}
		return b
	}
	// odd – ключи, которые есть не в обоих путях, с элементом пути, где ключ есть (dict Python: порядок – ключи x,
	// затем y; nil – пока ключей нет, обычно); je – слияние элементов (у соответствия – значений, у структуры – свойств)
	var odd *KeySet
	var je func(e, f any) any
	if xm, ok := x.D.(*VMap); ok {
		je = func(e, f any) any { return m(e, f) }
		ym := y.D.(*VMap)
		d := newVMapCap(len(xm.keys))
		b.D = d
		for i, k := range xm.keys {
			e := xm.vals[i]
			f, _ := ym.Get(k)
			switch {
			case f == nil: // d.get(k) is None: значение Неопределено – как нет ключа
				oddPut(&odd, k, e)
			case Is(e, f):
				d.Set(k, e)
			default:
				d.Set(k, m(e, f))
			}
		}
		if ym.Len() != d.Len() {
			for i, k := range ym.keys {
				if !xm.Has(k) {
					oddPut(&odd, k, ym.vals[i])
				}
			}
		}
		if rt.Optimistic && odd.Len() > 0 {
			// режим примерных данных: ключ, который вставил один путь, остаётся известным
			for i, k := range odd.Values() {
				d.Set(k, odd.els[i])
			}
			odd = nil
		}
	} else {
		je = func(e, f any) any {
			x, y := e.(Entry), f.(Entry)
			return Entry{x.Name, m(x.V, y.V), x.Implicit && y.Implicit}
		}
		xp, yp := x.P(), y.P()
		if share {
			// тела совпали (propsSame): словарь слитого тела – словарь x, без копии; запись в любое из двух – своим
			// словарём (Body.ownD), ключей не в обоих нет
			b.D, b.sd, x.sd = xp, true, true
		} else {
			d := &bp.p
			b.D = d
			yk, yv := yp.Keys(), yp.Values()
			if xk, xv := xp.Keys(), xp.Values(); sameOrder(xk, yk) {
				// ключи те же и в том же порядке (обычно): набор ключей – общий с x (WithKeysOf), свои – только
				// свойства (какое-то разошлось: совпали все – словарь x, выше)
				i := 0
				for i < len(xv) && sameEntry(xv[i], yv[i]) {
					i++
				}
				vals := make([]Entry, len(xv))
				copy(vals, xv[:i])
				for ; i < len(xv); i++ {
					e, f := xv[i], yv[i]
					if sameEntry(e, f) {
						vals[i] = e
						continue
					}
					v := e.V
					if !Is(e.V, f.V) {
						v = m(e.V, f.V)
					}
					vals[i] = Entry{e.Name, v, e.Implicit && f.Implicit}
				}
				d.WithKeysOf(&xp.Dict, vals)
			} else {
				d.Grow(xp.Len())
				// ключи в разном порядке или разные: свойство y – по месту, поиск – только при несовпадении
				for i, k := range xk {
					e := xv[i]
					var f Entry
					ok := i < len(yk) && yk[i] == k
					if ok {
						f = yv[i]
					} else {
						f, ok = yp.Get(k)
					}
					switch {
					case !ok:
						oddPut(&odd, k, e)
					case sameEntry(e, f):
						d.Append(k, e)
					default:
						v := e.V
						if !Is(e.V, f.V) {
							v = m(e.V, f.V)
						}
						d.Append(k, Entry{e.Name, v, e.Implicit && f.Implicit})
					}
				}
			}
			if yp.Len() != d.Len() {
				for k, f := range yp.All() {
					if !xp.Has(k) {
						oddPut(&odd, k, f)
					}
				}
			}
			if rt.Optimistic && odd.Len() > 0 {
				for i, k := range odd.Values() {
					d.Set(k.(string), odd.els[i].(Entry))
				}
				odd = nil
			}
		}
	}
	switch {
	case x.Partial != 0 && x.Mk == nil || y.Partial != 0 && y.Mk == nil:
		b.Partial, b.Mk = 1, nil
	case odd.Len() > 0 || x.Mk.Len() > 0 || y.Mk.Len() > 0:
		// ключи слитого тела: set(odd) | x.mk | y.mk – те же и в том же порядке, что у dict ниже
		oddKeys := odd.Values()
		mk := joinMk(odd, x.Mk, y.Mk, je)
		// MECH maybe: каким «может быть»-ключ был в пути, где он есть, и на каком месте (по ключам до слияния)
		var mv *Mv
		if rt.Mech.Maybe && (x.H.Kind == "struct" || x.H.Kind == "fstruct") {
			mv = maybeValues(x, y, mk, oddKeys, m)
		}
		b.Partial, b.Mk, b.Mv = 1, mk, mv
	}
	return b
}

// oddPut – odd[k] = e: dict заводится с первым ключом (у большинства слияний ключей не в обоих путях нет).
func oddPut(odd **KeySet, k Value, e any) {
	if *odd == nil {
		*odd = NewKeyDict()
	}
	(*odd).Put(k, e)
}

// joinMk – «может быть»-ключи слитого тела: odd, затем ключи x и y со значением; на путях, где ключ есть, оно одно и
// то же (f is e) или слитое je. Dict тела после сборки не меняется: новых ключей нет, а y пуст, тот же или его ключи
// есть в x с тем же элементом – итог равен x (у пустого x – y), он и берётся, без копии (обычно: оба пути
// «может быть» не трогали).
func joinMk(odd, x, y *KeySet, je func(e, f any) any) *KeySet {
	if odd.Len() == 0 {
		if x.IsDict() && x.Len() > 0 && (y == x || y.Len() == 0 || inMk(y, x)) {
			return x
		}
		if x.Len() == 0 && y.IsDict() {
			return y
		}
	}
	for _, mk := range []*KeySet{x, y} {
		for i, k := range mk.Values() {
			var e any
			if mk.els != nil {
				e = mk.els[i]
			}
			f, ok := odd.Elem(k)
			if !ok || sameElem(f, e) {
				oddPut(&odd, k, e)
			} else {
				oddPut(&odd, k, je(f, e))
			}
		}
	}
	return odd
}

// inMk – каждый ключ y есть в x с тем же элементом (sameElem): слияние x с y даёт x.
func inMk(y, x *KeySet) bool {
	if y.Len() > x.Len() {
		return false
	}
	for i, k := range y.vals {
		var e any
		if y.els != nil {
			e = y.els[i]
		}
		f, ok := x.Elem(k)
		if !ok || !sameElem(f, e) {
			return false
		}
	}
	return true
}

// sameElem – «f is e» элементов «может быть»-ключа: свойства – sameEntry, значения – Is.
func sameElem(f, e any) bool {
	if x, ok := f.(Entry); ok {
		y, ok := e.(Entry)
		return ok && sameEntry(x, y)
	}
	return Is(f, e)
}

// subseq – _subseq: список short – подпоследовательность long по ссылкам (элементы – объекты) → место в long
// каждого элемента short | nil. Только если в short нет простых значений.
func subseq(short, long []Value) []int {
	out, j := []int{}, 0
	for i, e := range long {
		if j < len(short) && Is(short[j], e) {
			out = append(out, i)
			j++
		}
	}
	if j != len(short) {
		return nil
	}
	for _, e := range short {
		if _, ok := e.(*Coll); !ok {
			return nil
		}
	}
	return out
}

// remapMk – _remap_mk: «может быть» тела x (номера в нём) → номера в слитом списке (places nil – те же).
func remapMk(x *Body, places []int) *KeySet {
	out := NewKeySet()
	if x.Partial != MB || x.Mk.Len() == 0 {
		return out
	}
	for _, v := range x.Mk.Values() {
		if places == nil {
			out.add(v)
		} else if i := IntIdx(v); i < len(places) {
			out.add(int64(places[i]))
		}
	}
	return out
}

// after – _after: ключ перед key в порядке словаря тела (ok = false – key первый).
func after(d *Props, key string) (string, bool) {
	prev, has := "", false
	for _, k := range d.Keys() {
		if k == key {
			return prev, has
		}
		prev, has = k, true
	}
	return prev, has
}

// maybeValues – _maybe_values: «может быть»-ключи структуры – каким ключ был в пути, где он есть, и на каком месте;
// значение какого-то ключа не знаем – nil. Порядок – детерминированный: ключи слияния, потом «может быть» из путей.
func maybeValues(x, y *Body, mk *KeySet, odd []Value, m Merger) *Mv {
	out := &Mv{}
	var keys []string
	inOdd := map[string]bool{}
	for _, k := range odd {
		keys = append(keys, k.(string))
		inOdd[k.(string)] = true
	}
	for _, mv := range []*Mv{x.Mv, y.Mv} {
		if mv != nil {
			for _, k := range mv.Keys() {
				if !inOdd[k] {
					keys = append(keys, k)
				}
			}
		}
	}
	side := func(b *Body, k string) (MvEntry, bool) {
		if e, ok := b.P().Get(k); ok {
			a, has := after(b.P(), k)
			return MvEntry{e, a, has}, true
		}
		if b.Mv != nil {
			return b.Mv.Get(k)
		}
		return MvEntry{}, false
	}
	for _, k := range keys {
		if !mk.Has(k) || out.Has(k) {
			continue
		}
		sx, okx := side(x, k)
		sy, oky := side(y, k)
		switch {
		case !okx && !oky:
			return nil
		case !okx:
			out.Set(k, sy)
		case !oky || sameEntry(sx.E, sy.E):
			out.Set(k, sx)
		default:
			e, f := sx.E, sy.E
			v := e.V
			if !Is(e.V, f.V) {
				v = m(e.V, f.V)
			}
			out.Set(k, MvEntry{Entry{e.Name, v, e.Implicit && f.Implicit}, sx.After, sx.HasAfter})
		}
	}
	if out.Len() != mk.Len() {
		return nil
	}
	return out
}

// Changed – _changed: uid коллекций, чьи тела два пути могли поменять после общего звена журналов, и это звено.
func Changed(la, lb *Log) (map[int64]bool, *Log) {
	uids, lca := changedUIDs(la, lb)
	keys := make(map[int64]bool, len(uids))
	for _, u := range uids {
		keys[u] = true
	}
	return keys, lca
}

// changedUIDs – Changed: uid по возрастанию, без повторов – срезом, без словаря (слияние путей – на каждом
// ветвлении, а uid в журналах после общего звена – немного).
func changedUIDs(la, lb *Log) ([]int64, *Log) {
	n := 0 // сначала – сколько: срез одним выделением
	for x, y := la, lb; x != y; {
		if x.N >= y.N {
			n += len(x.UIDs)
			x = x.Prev
		} else {
			n += len(y.UIDs)
			y = y.Prev
		}
	}
	if n == 0 {
		for la != lb {
			if la.N >= lb.N {
				la = la.Prev
			} else {
				lb = lb.Prev
			}
		}
		return nil, la
	}
	uids := make([]int64, 0, n)
	for la != lb {
		if la.N >= lb.N {
			uids = append(uids, la.UIDs...)
			la = la.Prev
		} else {
			uids = append(uids, lb.UIDs...)
			lb = lb.Prev
		}
	}
	slices.Sort(uids)
	return slices.Compact(uids), la
}

// JoinBodies – _join_bodies: тела слитого пути – как у a, кроме коллекций, которые хоть один путь менял после общего
// предка, – их тела сливаются → (слой, свои тела, журнал). Порядок слияния тел – по возрастанию uid (в Python –
// порядок обхода set: conform/PYBUGS.md). Свои тела – новый словарь (JoinLocs – без копии).
func (rt *Rt) JoinBodies(a, b *State, tok int64, m Merger) (map[int64]*Body, map[int64]*Body, *Log) {
	l, log := rt.JoinLocs(a, b, tok, m)
	return l.lay.dict(), l.l.dict(), log
}

// JoinLocs – JoinBodies для NewStateLocs: слой – как у a, свои тела слитого пути – те же части, что у a (dict(a.loc) у
// Python), поверх – слитые тела.
func (rt *Rt) JoinLocs(a, b *State, tok int64, m Merger) (Locs, *Log) {
	uids, lca := changedUIDs(a.Log, b.Log)
	al, bl := a.locs(), b.locs()
	loc := al.share()
	if len(uids) == 0 {
		return Locs{a.lay, loc}, lca
	}
	for _, u := range uids {
		x := al.get(u)
		if x == nil {
			x = a.lay.get(u)
		}
		y := bl.get(u)
		if y == nil {
			y = b.lay.get(u)
		}
		if x == nil {
			if y == nil { // тела нет ни в одном пути: y.h.b у None в Python (PYBUGS `_join_bodies`)
				if Ext {
					// (base.Ext) оба пути читают тело самой коллекции (State.R) – сливать нечего; у порта код формы
					// не исполнялся ни в одном прогоне (бенч мутантов 57:036)
					continue
				}
				py.Throw("AttributeError", "'NoneType' object has no attribute 'h'")
			}
			x = y.H.B
		} else if y == nil {
			y = x.H.B
		}
		if x != y {
			loc.set(u, rt.Jb(x, y, tok, m))
		}
	}
	return Locs{a.lay, loc}, NewLog(lca, uids, tok)
}

// Jd – _jd: слияние словарей пути. Одна версия – не менялись ни на одном пути: тот же словарь, общий (ничей –
// запись копирует); иначе по ключам – свой словарь слитого пути (tok). Ключи только второго пути – в его порядке (в
// Python – порядок обхода set: conform/PYBUGS.md).
func (rt *Rt) Jd(x, y *Vars, missing Value, m Merger, tok int64) *Vars {
	if m == nil {
		m = rt.Jv
	}
	if x == y || x.Gen == y.Gen {
		x.Own = 0
		return x
	}
	xk, xv := x.Keys(), x.Values()
	yk, yv := y.Keys(), y.Values()
	if sameOrder(xk, yk) {
		// ключи те же и в том же порядке (обычно): набор ключей – общий с x (WithKeysOf), свои – только значения;
		// значения все те же (путь записал то же, что было, или словарь слит прежним слиянием) – и значения общие с x
		// (ShareOf: запись в любой из двух – своей копией)
		i := 0
		if len(xv) > 0 && &xv[0] == &yv[0] { // значения общие (ShareOf): запись в любой из двух – своей копией
			i = len(xv)
		}
		for i < len(xv) && Is(xv[i], yv[i]) {
			i++
		}
		if i == len(xv) {
			out := rt.NewVars(nil)
			out.Own = tok
			out.ShareOf(&x.Dict)
			return out
		}
		out, vals := varsBuf(len(xv)) // словарь и свои значения – одним выделением
		out.Gen, out.Own = rt.NextGen(), tok
		copy(vals, xv[:i])
		for ; i < len(xv); i++ {
			if a, b := xv[i], yv[i]; Is(a, b) {
				vals[i] = a
			} else {
				vals[i] = m(a, b)
			}
		}
		out.WithKeysOf(&x.Dict, vals)
		return out
	}
	out := rt.NewVars(nil)
	out.Own = tok
	out.Grow(x.Len())
	// ключи путей обычно в одном порядке: значение y – по месту, поиск – только при несовпадении
	same := len(yk) == x.Len() // ключи y – те же и на тех же местах
	for i, k := range x.Keys() {
		a := x.Values()[i]
		var b Value
		if i < len(yk) && yk[i] == k {
			b = yv[i]
		} else {
			same = false
			var ok bool
			if b, ok = y.Get(k); !ok {
				b = missing
			}
		}
		if Is(a, b) {
			out.Append(k, a)
		} else {
			out.Append(k, m(a, b))
		}
	}
	if !same {
		for k, v := range y.All() {
			if !x.Has(k) {
				out.Set(k, m(missing, v))
			}
		}
	}
	return out
}

// propsSame – у словарей свойств те же ключи на тех же местах и те же свойства (обычно: путь записал в тело то же,
// что было, или тело слито прежним слиянием, а ветки его не меняли) – слитое тело берёт словарь x как есть.
func propsSame(x, y *Props) bool {
	xk, xv := x.Keys(), x.Values()
	yk, yv := y.Keys(), y.Values()
	if !sameOrder(xk, yk) {
		return false
	}
	if len(xv) > 0 && &xv[0] == &yv[0] { // значения общие (ShareOf)
		return true
	}
	for i := range xv {
		if !sameEntry(xv[i], yv[i]) {
			return false
		}
	}
	return true
}

// sameOrder – ключи a и b – те же и на тех же местах.
func sameOrder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] { // набор ключей общий (CopyKeys, WithKeysOf) – обычно
		return true
	}
	for i, k := range a {
		if b[i] != k {
			return false
		}
	}
	return true
}

// Merge – _Merge: слияние значений двух путей (Engine.merger) со слиянием по значению объектов настроек компоновки
// (ByValue) и их частей; объект в одном пути и Неопределено в другом – Maybe.
type Merge struct {
	rt   *Rt
	A, B *State
	Tok  int64
	memo map[[2]int64]*Coll // nil – пока пусто (слияние путей – на каждом ветвлении, коллекций по значению – редко)
}

// NewMerge – _Merge(a, b, tok).
func (rt *Rt) NewMerge(a, b *State, tok int64) *Merge {
	return &Merge{rt, a, b, tok, nil}
}

// JoinMerge – NewMerge(a, b, tok).Top без выделений: слияния путей не вложены (Merge.Call путей не сливает), поэтому
// объект и замыкание – одни на прогон (слияние путей – на каждом ветвлении, по два выделения на каждое).
func (rt *Rt) JoinMerge(a, b *State, tok int64) Merger {
	rt.mg = Merge{rt, a, b, tok, nil}
	if rt.mgTop == nil {
		rt.mgTop = rt.mg.Top
	}
	return rt.mgTop
}

// Top – m(x, y): слияние верхнего уровня (как Merger).
func (m *Merge) Top(x, y Value) Value { return m.Call(x, y, true) }

// Inner – слияние частей объекта, который сливается по значению: тоже по значению, в том числе структуры,
// соответствия и массивы в нём.
func (m *Merge) Inner(x, y Value) Value { return m.Call(x, y, false) }

// Call – _Merge.__call__(x, y, top).
func (m *Merge) Call(x, y Value, top bool) Value {
	rt := m.rt
	if Is(x, y) {
		return x
	}
	cx, xc := x.(*Coll)
	cy, yc := y.(*Coll)
	mx, xm := x.(*Maybe)
	my, ym := y.(*Maybe)
	if !xc && !yc && !xm && !ym && x != nil && y != nil {
		return rt.Jv(x, y)
	}
	if x == nil || y == nil || xm || ym {
		vx, vy := x, y
		if xm {
			vx = mx.V
		}
		if ym {
			vy = my.V
		}
		if vx == nil || vy == nil {
			v := vx
			if vx == nil {
				v = vy
			}
			switch {
			case v == nil:
				return nil
			case Valueish(v):
				return &Maybe{v}
			}
			return rt.Jv(x, y)
		}
		inner := m.Call(vx, vy, true)
		if Valueish(inner) {
			return &Maybe{inner}
		}
		return U
	}
	if xc && yc && cx.Kind == cy.Kind && !cx.G && !cy.G {
		k := cx.Kind
		coll := CollTypes.Has(k)
		if len(k) > 2 && k[:2] == "p:" && !ByRef[k] && (!top || ByValue[k]) || !top && coll ||
			k == "p:vtcol" && rt.Mech.Maybe || len(rt.splitA) > 0 && rt.splitTwins(cx, cy) {
			key := [2]int64{cx.UID, cy.UID}
			c := m.memo[key]
			if c == nil {
				c = rt.Empty(k)
				if m.memo == nil {
					m.memo = map[[2]int64]*Coll{}
				}
				m.memo[key] = c
				body := rt.Jb(m.A.R(cx), m.B.R(cy), m.Tok, m.Inner)
				if body.sd { // тело новой коллекции заполняют и напрямую (c.B) – свой словарь
					body.ownD()
				}
				body.H, c.B = c, body
			}
			return c
		}
	}
	if rt.Optimistic && xc != yc && (x == U || y == U) {
		if xc {
			return x
		}
		return y
	}
	if xc && yc {
		if rt.Optimistic && cx.Kind == cy.Kind && cx.Kind != "?" && !cx.G && !cy.G {
			// режим примерных данных: пути дали разные коллекции одного вида – та, где больше известного
			if m.B.R(cy).D.Len() > m.A.R(cx).D.Len() {
				return y
			}
			return x
		}
		if cx.Kind == "?" && cy.Kind == "?" {
			ex, okx := m.A.R(cx).P().Get("\x00cols")
			ey, oky := m.B.R(cy).P().Get("\x00cols")
			if okx && oky { // выборки запросов: строки неизвестны, колонки – обоих
				c := rt.Empty("?")
				tx, ok1 := ex.V.(Tuple)
				ty, ok2 := ey.V.(Tuple)
				if ok1 && ok2 {
					var cols Tuple
					seen := map[any]bool{}
					for _, v := range append(append(Tuple{}, tx...), ty...) {
						if k := KeyOf(v); !seen[k] {
							seen[k] = true
							cols = append(cols, v)
						}
					}
					c.B.P().Set("\x00cols", H(cols))
				}
				return c
			}
		}
	}
	return rt.Jv(x, y)
}
