// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"iter"
	"maps"
	"slices"
)

// dictSmall – до стольких ключей поиск идёт перебором, без карты индексов: словари пути, кадры процедур и свойства
// элементов в основном маленькие, а копия словаря с картой – копия карты (их копируют при каждой записи после
// ветвления). 16 и 32 на client2 – одно время, 8 – на 4% дольше.
const dictSmall = 16

// Dict – dict Python: ключи в порядке вставки, присваивание по старому ключу – на месте, удаление и новая вставка –
// в конец. Нулевой *Dict (nil) читается как пустой.
type Dict[K comparable, V any] struct {
	keys []K
	vals []V
	idx  map[K]int // nil – ключей не больше dictSmall, поиск перебором
	// shared – keys и idx общие с другим словарём (CopyKeys, WithKeysOf): значения у каждого свои, набор ключей перед
	// сменой (новый ключ, удаление, рост) – своей копией
	shared bool
	// vshared – и vals общие с другим словарём (ShareOf): любая запись – сначала своей копией значений
	vshared bool
}

// own – свои keys и idx перед сменой набора ключей (shared), с местом ещё под extra ключей (копия и сразу рост –
// два выделения).
func (d *Dict[K, V]) own(extra int) {
	if !d.shared {
		return
	}
	d.shared = false
	d.keys = append(make([]K, 0, len(d.keys)+extra), d.keys...)
	if d.idx != nil {
		d.idx = maps.Clone(d.idx)
	}
}

// ownVals – свои vals перед записью (vshared), с местом ещё под extra значений.
func (d *Dict[K, V]) ownVals(extra int) {
	if d.vshared {
		d.vshared = false
		d.vals = append(make([]V, 0, len(d.vals)+extra), d.vals...)
	}
}

// NewDict – пустой словарь.
func NewDict[K comparable, V any]() *Dict[K, V] { return &Dict[K, V]{} }

// find – место ключа в порядке вставки или -1.
func (d *Dict[K, V]) find(k K) int {
	if d.idx != nil {
		if i, ok := d.idx[k]; ok {
			return i
		}
		return -1
	}
	for i, x := range d.keys {
		if x == k {
			return i
		}
	}
	return -1
}

// Grow – место ещё под n новых ключей (собирать словарь известного размера без перевыделений).
func (d *Dict[K, V]) Grow(n int) {
	if n > 0 {
		d.own(n)
		d.ownVals(n)
	}
	d.keys, d.vals = slices.Grow(d.keys, n), slices.Grow(d.vals, n)
	if d.idx == nil && len(d.keys)+n > dictSmall {
		d.idx = make(map[K]int, len(d.keys)+n)
		for i, x := range d.keys {
			d.idx[x] = i
		}
	}
}

// Reserve – места ещё под n ключей без карты индексов (её заведёт Append на ключе dictSmall+1, как без Reserve):
// словарь, который сразу наполнят, растёт без копий.
func (d *Dict[K, V]) Reserve(n int) {
	if n > 0 {
		d.own(n)
		d.ownVals(n)
	}
	d.keys, d.vals = slices.Grow(d.keys, n), slices.Grow(d.vals, n)
}

// Len – len(d).
func (d *Dict[K, V]) Len() int {
	if d == nil {
		return 0
	}
	return len(d.keys)
}

// Get – d.get(k): значение и есть ли ключ.
func (d *Dict[K, V]) Get(k K) (V, bool) {
	if d != nil {
		if i := d.find(k); i >= 0 {
			return d.vals[i], true
		}
	}
	var zero V
	return zero, false
}

// Index – место ключа в порядке вставки или -1.
func (d *Dict[K, V]) Index(k K) int {
	if d == nil {
		return -1
	}
	return d.find(k)
}

// Has – k in d.
func (d *Dict[K, V]) Has(k K) bool {
	return d != nil && d.find(k) >= 0
}

// Set – d[k] = v.
func (d *Dict[K, V]) Set(k K, v V) {
	if i := d.find(k); i >= 0 {
		d.ownVals(0)
		d.vals[i] = v
		return
	}
	d.Append(k, v)
}

// Append – d[k] = v для ключа, которого в d нет (вызывающий знает это сам: ключи другого словаря по порядку), – без
// поиска.
func (d *Dict[K, V]) Append(k K, v V) {
	d.own(1)
	d.ownVals(1)
	switch {
	case d.idx != nil:
		d.idx[k] = len(d.keys)
	case len(d.keys) >= dictSmall:
		d.idx = make(map[K]int, 2*len(d.keys))
		for i, x := range d.keys {
			d.idx[x] = i
		}
		d.idx[k] = len(d.keys)
	}
	d.keys = append(d.keys, k)
	d.vals = append(d.vals, v)
}

// SetDefault – d.setdefault(k, v): значение по ключу (новый ключ – с v).
func (d *Dict[K, V]) SetDefault(k K, v V) V {
	if old, ok := d.Get(k); ok {
		return old
	}
	d.Set(k, v)
	return v
}

// Delete – del d[k] (нет ключа – ничего).
func (d *Dict[K, V]) Delete(k K) {
	i := d.find(k)
	if i < 0 {
		return
	}
	d.own(0)
	d.ownVals(0)
	d.keys = append(d.keys[:i], d.keys[i+1:]...)
	d.vals = append(d.vals[:i], d.vals[i+1:]...)
	if d.idx != nil {
		delete(d.idx, k)
		for j := i; j < len(d.keys); j++ {
			d.idx[d.keys[j]] = j
		}
	}
}

// Keys – list(d).
func (d *Dict[K, V]) Keys() []K {
	if d == nil {
		return nil
	}
	return d.keys
}

// Values – list(d.values()).
func (d *Dict[K, V]) Values() []V {
	if d == nil {
		return nil
	}
	return d.vals
}

// All – d.items() в порядке вставки.
func (d *Dict[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if d == nil {
			return
		}
		for i, k := range d.keys {
			if !yield(k, d.vals[i]) {
				return
			}
		}
	}
}

// Copy – dict(d): новый словарь с теми же парами (значения – не копии).
func (d *Dict[K, V]) Copy() *Dict[K, V] {
	out := &Dict[K, V]{}
	if d.Len() > 0 {
		out.keys, out.vals = slices.Clone(d.keys), slices.Clone(d.vals)
		if d.idx != nil {
			out.idx = maps.Clone(d.idx)
		}
	}
	return out
}

// CopyKeys – Copy с набором ключей, общим с d, пока ни один из двух его не сменит (значения – свои): копия словаря
// пути при записи после ветвления меняет обычно значение, а не набор ключей, а копия ключей и карты индексов большого
// словаря (переменные модуля, данные объекта) – основная её цена. d и копию держит один поток.
func (d *Dict[K, V]) CopyKeys() *Dict[K, V] {
	out := &Dict[K, V]{}
	d.CopyKeysTo(out)
	return out
}

// CopyKeysTo – CopyKeys в пустой out (out – часть другого объекта: без своего выделения).
func (d *Dict[K, V]) CopyKeysTo(out *Dict[K, V]) {
	if d.Len() > 0 {
		out.keys, out.vals, out.idx, out.shared = d.keys, slices.Clone(d.vals), d.idx, true
		d.shared = true
	}
}

// CopyKeysBuf – CopyKeysTo со значениями в buf (место – у вызывающего, len(buf) не меньше d.Len(): заголовок и
// значения – одним выделением).
func (d *Dict[K, V]) CopyKeysBuf(out *Dict[K, V], buf []V) {
	if d.Len() > 0 {
		out.keys, out.vals, out.idx, out.shared = d.keys, buf[:copy(buf, d.vals)], d.idx, true
		d.shared = true
	}
}

// WithKeysOf – пустой d – словарь с ключами src по порядку и значениями vals (len(vals) = src.Len(); vals d забирает),
// набор ключей общий с src, как у CopyKeys.
func (d *Dict[K, V]) WithKeysOf(src *Dict[K, V], vals []V) {
	d.vals = vals
	if len(src.keys) > 0 { // пустой src – ключи свои: у пустого массива бывает место, и вставки обоих легли бы на него
		d.keys, d.idx = src.keys, src.idx
		d.shared, src.shared = true, true
	}
}

// ShareOf – пустой d – копия src, у которой и ключи, и значения общие с src, пока ни один из двух их не сменит:
// запись в любой из двух (значение, новый ключ, удаление, рост) – своей копией (слияние путей, где тела совпали, –
// без копии значений).
func (d *Dict[K, V]) ShareOf(src *Dict[K, V]) {
	if len(src.keys) == 0 { // пустой – свой пустой (массивы с местом, но без флагов, вставки обоих клали бы на одни места)
		return
	}
	d.keys, d.vals, d.idx = src.keys, src.vals, src.idx
	d.shared, src.shared = true, true
	d.vshared, src.vshared = true, true
}
