// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md) Формат даты: ext_format_date.go.
package base

import "testing"

func TestExtFormatDate(t *testing.T) {
	saved := Ext
	Ext = true
	defer func() { Ext = saved }()
	d := &Date{"20220326090503"}
	for _, c := range []struct {
		v    Value
		f    string
		want Value
	}{
		{d, "ДФ=yyyyMMddHHmmss", "20220326090503"},
		{d, "ДФ='dd.MM.yy H:m:s'", "26.03.22 9:5:3"},
		{d, `ДФ="yyyy 'г.'"`, nil},
		{d, "DF=hh:mm", "09:05"},
		{&Date{"20220326230000"}, "ДФ=h", "11"},
		{d, "ДЛФ=Д", "26.03.2022"},
		{d, "ДЛФ=В", "9:05:03"},
		{d, "ДЛФ=ДВ", "26.03.2022 9:05:03"},
		{EmptyDate, "ДФ=yyyyMMdd", ""},
		{EmptyDate, "ДФ=yyyyMMdd; ДП=нет", "нет"},
		{d, "ДЛФ=ДД", nil},
		{d, "ДФ=dd MMMM yyyy", nil},
		{d, "ДФ=yyyy; ДЛФ=Д", nil},
		{d, "", nil},
		{d, "ДФ=yyyy; ЧДЦ=2", nil},
	} {
		got := Format([]Value{c.v, c.f})
		if c.want == nil {
			if got != U {
				t.Errorf("Формат(%v, %q) = %v, ждали неизвестно", c.v, c.f, got)
			}
		} else if got != c.want {
			t.Errorf("Формат(%v, %q) = %v, ждали %v", c.v, c.f, got, c.want)
		}
	}
	Ext = false
	if got := Format([]Value{d, "ДФ=yyyy"}); got != U {
		t.Errorf("без base.Ext – как у порта (неизвестно): %v", got)
	}
}
