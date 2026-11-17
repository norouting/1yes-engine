// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

// difflib.SequenceMatcher Python 3.13 без мусора (isjunk=None, autojunk=False) над последовательностями строк:
// get_matching_blocks и get_opcodes – тот же алгоритм и тот же порядок совпадений.

import "slices"

// Opcode – (tag, i1, i2, j1, j2) get_opcodes: tag – "replace", "delete", "insert", "equal".
type Opcode struct {
	Tag            string
	I1, I2, J1, J2 int
}

type matcher struct {
	a, b []string
	b2j  map[string][]int
}

// Opcodes – difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes().
func Opcodes(a, b []string) []Opcode {
	m := &matcher{a: a, b: b, b2j: map[string][]int{}}
	for j, x := range b {
		m.b2j[x] = append(m.b2j[x], j)
	}
	i, j := 0, 0
	var out []Opcode
	for _, blk := range m.matchingBlocks() {
		ai, bj, size := blk[0], blk[1], blk[2]
		tag := ""
		switch {
		case i < ai && j < bj:
			tag = "replace"
		case i < ai:
			tag = "delete"
		case j < bj:
			tag = "insert"
		}
		if tag != "" {
			out = append(out, Opcode{tag, i, ai, j, bj})
		}
		i, j = ai+size, bj+size
		if size > 0 {
			out = append(out, Opcode{"equal", ai, i, bj, j})
		}
	}
	return out
}

// longest – find_longest_match(alo, ahi, blo, bhi) без мусора.
func (m *matcher) longest(alo, ahi, blo, bhi int) (int, int, int) {
	besti, bestj, bestsize := alo, blo, 0
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range m.b2j[m.a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}
	for besti > alo && bestj > blo && m.a[besti-1] == m.b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && m.a[besti+bestsize] == m.b[bestj+bestsize] {
		bestsize++
	}
	return besti, bestj, bestsize
}

// matchingBlocks – get_matching_blocks: [(i, j, n)] по возрастанию, смежные слиты, последний – (len(a), len(b), 0).
func (m *matcher) matchingBlocks() [][3]int {
	la, lb := len(m.a), len(m.b)
	queue := [][4]int{{0, la, 0, lb}}
	var blocks [][3]int
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		alo, ahi, blo, bhi := q[0], q[1], q[2], q[3]
		i, j, k := m.longest(alo, ahi, blo, bhi)
		if k > 0 {
			blocks = append(blocks, [3]int{i, j, k})
			if alo < i && blo < j {
				queue = append(queue, [4]int{alo, i, blo, j})
			}
			if i+k < ahi && j+k < bhi {
				queue = append(queue, [4]int{i + k, ahi, j + k, bhi})
			}
		}
	}
	slices.SortFunc(blocks, func(x, y [3]int) int {
		for n := range 3 {
			if x[n] != y[n] {
				return x[n] - y[n]
			}
		}
		return 0
	})
	var out [][3]int
	i1, j1, k1 := 0, 0, 0
	for _, blk := range blocks {
		i2, j2, k2 := blk[0], blk[1], blk[2]
		if i1+k1 == i2 && j1+k1 == j2 {
			k1 += k2
		} else {
			if k1 > 0 {
				out = append(out, [3]int{i1, j1, k1})
			}
			i1, j1, k1 = i2, j2, k2
		}
	}
	if k1 > 0 {
		out = append(out, [3]int{i1, j1, k1})
	}
	return append(out, [3]int{la, lb, 0})
}
