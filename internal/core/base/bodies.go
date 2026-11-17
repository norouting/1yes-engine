// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math/bits"
	"sync/atomic"
	"unsafe"
)

// bodies – словарь uid → тело (loc и lay Python), который пути делят без копии: дерево по 5 бит uid на уровень. Запись
// копирует узлы от корня до листа – прежние версии словаря не меняются; узлы своего правщика – на месте. Копия
// словаря – копия корня. У Python ветвление и заморозка слоя копируют dict целиком.
type bodies struct {
	root  *bnode
	ed    uint64 // правщик: его узлы – только этого словаря, запись меняет их на месте; 0 – ещё не выдан
	n     int32  // ключей
	shift uint32 // корень делит uid по битам [shift, shift+5): ключи < 1<<(shift+5)
	// n и shift – по 4 байта: путь со своими телами (stateLoc) – 144 байта, а не 160 (ветвление и слияние – на каждом
	// условии)
}

// bnode – узел: внутренний (места – *bnode) или лист (места – *Body, shift 0); bits – какие из 32 ветвей есть, места
// – только их, по порядку. Места – массив в том же объекте (nodeOf): узел без двух заголовков срезов – 24 байта, а
// не 64 (копия узла – на каждой записи в общий словарь, в основном узлы из одной-двух ветвей).
type bnode struct {
	ed   uint64
	bits uint32
	c    uint32         // мест
	a    unsafe.Pointer // *[c]unsafe.Pointer: заняты первые popcount(bits)
}

func (n *bnode) slots() []unsafe.Pointer { return unsafe.Slice((*unsafe.Pointer)(n.a), n.c) }

func (n *bnode) at(j int) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Add(n.a, uintptr(j)*unsafe.Sizeof(n.a)))
}

const (
	bBits = 5
	bMask = 1<<bBits - 1
)

// edSeq – правщики: у каждой копии словаря после разделения – свой (общий счётчик: словари не переходят между
// прогонами, но так правщик не повторится и там).
var edSeq atomic.Uint64

func (t *bodies) get(u int64) *Body {
	if t == nil {
		return nil
	}
	k := uint64(u)
	n := t.root
	if n == nil || k>>(t.shift+bBits) != 0 {
		return nil
	}
	for s := t.shift; ; s -= bBits {
		bit := uint32(1) << (uint32(k>>s) & bMask)
		if n.bits&bit == 0 {
			return nil
		}
		x := n.at(bits.OnesCount32(n.bits & (bit - 1)))
		if s == 0 {
			return (*Body)(x)
		}
		n = (*bnode)(x)
	}
}

// set – t[u] = x: узлы пути чужого правщика – копии; своему узлу не хватает места – свой новый, побольше.
func (t *bodies) set(u int64, x *Body) {
	if t.ed == 0 {
		t.ed = edSeq.Add(1)
	}
	ed, k := t.ed, uint64(u)
	if t.root == nil {
		t.shift = 0
	}
	for k>>(t.shift+bBits) != 0 { // ключ за пределами корня – корень ниже нового
		if t.root != nil {
			r := nodeOf(ed, 1, nil, 0, 1)
			r.slots()[0] = unsafe.Pointer(t.root)
			t.root = r
		}
		t.shift += bBits
	}
	p := &t.root
	for s := t.shift; ; s -= bBits {
		n := *p
		bit := uint32(1) << (uint32(k>>s) & bMask)
		var cnt int
		has := false
		if n != nil {
			cnt, has = bits.OnesCount32(n.bits), n.bits&bit != 0
		}
		switch {
		case n == nil:
			n = nodeOf(ed, 0, nil, 0, 1)
			*p = n
		case n.ed != ed:
			// копия узла – сразу с местом под новую ветвь, если её нет (вставка ниже – без второго выделения)
			add := 0
			if !has {
				add = 1
			}
			n = nodeOf(ed, n.bits, n.a, cnt, add)
			*p = n
		case !has && cnt == int(n.c):
			// свой узел полон – вдвое больше: его заполняют (новые тела пути – подряд по uid)
			n = nodeOf(ed, n.bits, n.a, cnt, cnt)
			*p = n
		}
		j := bits.OnesCount32(n.bits & (bit - 1))
		sl := n.slots()
		if !has {
			copy(sl[j+1:cnt+1], sl[j:cnt])
			sl[j] = nil
			n.bits |= bit
		}
		if s == 0 {
			sl[j] = unsafe.Pointer(x)
			if !has {
				t.n++
			}
			return
		}
		p = (**bnode)(unsafe.Pointer(&sl[j]))
	}
}

// nodeOf – узел правщика ed: ветви bits, места – первые cnt из src и ещё add свободных; места – в том же объекте,
// по классам размера выделений (узел из одной ветви – 32 байта).
func nodeOf(ed uint64, bits uint32, src unsafe.Pointer, cnt, add int) *bnode {
	var n *bnode
	switch c := cnt + add; {
	case c <= 1:
		x := new(struct {
			bnode
			a [1]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 1
	case c <= 3:
		x := new(struct {
			bnode
			a [3]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 3
	case c <= 5:
		x := new(struct {
			bnode
			a [5]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 5
	case c <= 9:
		x := new(struct {
			bnode
			a [9]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 9
	case c <= 17:
		x := new(struct {
			bnode
			a [17]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 17
	default:
		x := new(struct {
			bnode
			a [32]unsafe.Pointer
		})
		n = &x.bnode
		n.a, n.c = unsafe.Pointer(&x.a), 32
	}
	n.ed, n.bits = ed, bits
	if cnt > 0 {
		copy(n.slots(), unsafe.Slice((*unsafe.Pointer)(src), cnt))
	}
	return n
}

// share – копия словаря: у обоих – новые правщики (узлы теперь общие, запись копирует путь).
func (t *bodies) share() bodies {
	t.ed = 0
	return *t
}

// all – пары по возрастанию uid.
func (t *bodies) all(yield func(int64, *Body) bool) {
	if t != nil && t.root != nil {
		t.root.walk(uint(t.shift), 0, yield)
	}
}

func (n *bnode) walk(s uint, pre uint64, yield func(int64, *Body) bool) bool {
	sl := n.slots()
	b, j := n.bits, 0
	for b != 0 {
		i := uint64(bits.TrailingZeros32(b))
		b &= b - 1
		k := pre | i<<s
		if s == 0 {
			if !yield(int64(k), (*Body)(sl[j])) {
				return false
			}
		} else if !(*bnode)(sl[j]).walk(s-bBits, k, yield) {
			return false
		}
		j++
	}
	return true
}

// dict – копия словарём.
func (t *bodies) dict() map[int64]*Body {
	if t == nil {
		return map[int64]*Body{}
	}
	m := make(map[int64]*Body, t.n)
	for k, v := range t.all {
		m[k] = v
	}
	return m
}
