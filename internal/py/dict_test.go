// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
)

// refDict – образец порядка dict Python: пары в срезе, поиск перебором.
type refDict struct {
	keys []string
	vals []int
}

func (r *refDict) set(k string, v int) {
	if i := slices.Index(r.keys, k); i >= 0 {
		r.vals[i] = v
		return
	}
	r.keys, r.vals = append(r.keys, k), append(r.vals, v)
}

func (r *refDict) del(k string) {
	if i := slices.Index(r.keys, k); i >= 0 {
		r.keys, r.vals = slices.Delete(r.keys, i, i+1), slices.Delete(r.vals, i, i+1)
	}
}

// TestDictRandom – случайные Set, Delete, SetDefault, Copy, CopyKeys, WithKeysOf, ShareOf против образца: порядок ключей,
// значения, Get и Has по обе стороны порога перебора (dictSmall); копии и оригинал не видят записей друг друга.
func TestDictRandom(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for round := range 400 {
		n := 2 + round%40 // алфавит ключей: меньше и больше порога
		d, ref := NewDict[string, int](), &refDict{}
		var copies []*Dict[string, int]
		var refs []refDict
		for step := range 300 {
			k := strconv.Itoa(rnd.IntN(n))
			switch rnd.IntN(10) {
			case 0, 1, 2:
				d.Delete(k)
				ref.del(k)
			case 3:
				if got := d.SetDefault(k, step); got != step {
					if i := slices.Index(ref.keys, k); i < 0 || ref.vals[i] != got {
						t.Fatalf("setdefault %s: %d", k, got)
					}
				} else {
					ref.set(k, step)
				}
			case 4:
				if rnd.IntN(3) == 0 {
					d.Grow(rnd.IntN(12))
				}
				switch rnd.IntN(4) {
				case 0:
					copies = append(copies, d.Copy())
				case 1: // ключи общие до смены набора у любого из двух
					copies = append(copies, d.CopyKeys())
				case 2: // ключи и значения общие до записи в любой из двух
					c := NewDict[string, int]()
					c.ShareOf(d)
					copies = append(copies, c)
				default: // ключи d, значения свои
					c := NewDict[string, int]()
					c.WithKeysOf(d, slices.Clone(d.Values()))
					copies = append(copies, c)
				}
				refs = append(refs, refDict{slices.Clone(ref.keys), slices.Clone(ref.vals)})
				if rnd.IntN(2) == 0 { // дальше меняется копия, а оригинал не должен видеть её записей
					d, copies[len(copies)-1] = copies[len(copies)-1], d
				}
			default:
				d.Set(k, step)
				ref.set(k, step)
			}
			if !slices.Equal(d.Keys(), ref.keys) || !slices.Equal(d.Values(), ref.vals) || d.Len() != len(ref.keys) {
				t.Fatalf("раунд %d шаг %d: %v %v против %v %v", round, step, d.Keys(), d.Values(), ref.keys, ref.vals)
			}
			for j := range n {
				k := strconv.Itoa(j)
				v, ok := d.Get(k)
				i := slices.Index(ref.keys, k)
				if ok != (i >= 0) || ok && v != ref.vals[i] || d.Has(k) != ok {
					t.Fatalf("раунд %d шаг %d: get %s", round, step, k)
				}
			}
		}
		for i, c := range copies { // копии не видят записей в оригинал и друг в друга
			if !slices.Equal(c.Keys(), refs[i].keys) || !slices.Equal(c.Values(), refs[i].vals) {
				t.Fatalf("раунд %d: копия %d", round, i)
			}
			for j := range n {
				k := strconv.Itoa(j)
				v, ok := c.Get(k)
				x := slices.Index(refs[i].keys, k)
				if ok != (x >= 0) || ok && v != refs[i].vals[x] || c.Has(k) != ok {
					t.Fatalf("раунд %d: копия %d, get %s", round, i, k)
				}
			}
		}
	}
	var nilD *Dict[string, int]
	if c := nilD.Copy(); c.Len() != 0 {
		t.Fatal("nil copy")
	}
}
