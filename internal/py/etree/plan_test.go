// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package etree

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// TestPlanAsSelectors – find, findall и iterfind по плану (шаги по детям) против цепочки селекторов на случайных
// деревьях и путях; пути, которые план не берёт, – мимо него (тот же ответ или та же паника).
func TestPlanAsSelectors(t *testing.T) {
	rnd := rand.New(rand.NewPCG(5, 8))
	tags := []string{"a", "b", "{u}a", "{v}a", "{u}b", "c", "{u}c"}
	var build func(depth int) *Element
	build = func(depth int) *Element {
		el := &Element{Tag: tags[rnd.IntN(len(tags))], Text: string(rune('A' + rnd.IntN(26)))}
		if depth < 4 {
			for range rnd.IntN(4) {
				el.Children = append(el.Children, build(depth+1))
			}
		}
		return el
	}
	parts := []string{"a", "b", "c", "{u}a", "{*}a", "{*}b", "{u}*", "{}*", "{*}*", "*", ".", "{}a", "..", "//a", "/"}
	for range 3000 {
		root := build(0)
		var b strings.Builder
		for j := range 1 + rnd.IntN(4) {
			if j > 0 {
				b.WriteString("/")
			}
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		if rnd.IntN(5) == 0 {
			b.WriteString("/")
		}
		path := b.String()
		var slow []*Element
		slowPanic := panics(func() { slow = slices.Collect(root.iterFind(path)) })
		var all, it []*Element
		var first *Element
		fastPanic := panics(func() {
			all = root.FindAll(path)
			it = slices.Collect(root.IterFind(path))
			first = root.Find(path)
		})
		if slowPanic != fastPanic {
			t.Fatalf("%q: паника %v / %v", path, fastPanic, slowPanic)
		}
		if slowPanic {
			continue
		}
		var want *Element
		if len(slow) > 0 {
			want = slow[0]
		}
		if !slices.Equal(all, slow) || !slices.Equal(it, slow) || first != want {
			t.Fatalf("%q: план разошёлся с селекторами", path)
		}
	}
}

func panics(f func()) (p bool) {
	defer func() { p = recover() != nil }()
	f()
	return false
}
