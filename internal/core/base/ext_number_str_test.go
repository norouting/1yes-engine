// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md) Число(Строка): ext_number_str.go.
package base

import (
	"math/big"
	"testing"
)

func TestExtNumberStr(t *testing.T) {
	saved := Ext
	defer func() { Ext = saved }()
	num := Builtins["число"]
	huge, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	for _, c := range []struct {
		s    string
		want Value
	}{
		{"1", int64(1)},
		{"-12", int64(-12)},
		{"+3", int64(3)},
		{"007", int64(7)},
		{"12.50", 12.5},
		{"-0.25", -0.25},
		{"123456789012345678901234567890", huge},
		{"", nil},
		{" 1", nil},
		{"1 000", nil},
		{"1,5", nil},
		{"1e3", nil},
		{"1.", nil},
		{".5", nil},
		{"--1", nil},
		{"абв", nil},
	} {
		Ext = true
		got := num(nil, []Value{c.s}, nil, nil)
		switch w := c.want.(type) {
		case nil:
			if got != U {
				t.Errorf("Число(%q) = %v, ждали неизвестно", c.s, got)
			}
		case *big.Int:
			if g, ok := got.(*big.Int); !ok || g.Cmp(w) != 0 {
				t.Errorf("Число(%q) = %v, ждали %v", c.s, got, w)
			}
		default:
			if got != c.want {
				t.Errorf("Число(%q) = %v (%T), ждали %v", c.s, got, got, c.want)
			}
		}
		Ext = false
		if got := num(nil, []Value{c.s}, nil, nil); got != U {
			t.Errorf("без Ext Число(%q) = %v, ждали неизвестно", c.s, got)
		}
	}
}
