// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; conform/EXT.md): заполненное значение неизвестного типа не равно Неопределено и Null.
package base

import "testing"

func TestExtFilledUndef(t *testing.T) {
	saved := Ext
	defer func() { Ext = saved }()
	rt, some := NewRt(), &Some{Kind: "any"}
	for _, ext := range []bool{true, false} {
		Ext = ext
		var want Value = U // как у Python
		if ext {
			want = false
		}
		for _, c := range [][2]Value{{some, nil}, {nil, some}, {some, NULL}} {
			if got := rt.Eq1C(c[0], c[1]); got != want {
				t.Errorf("Ext=%v: %v = %v – %v, а не %v", ext, c[0], c[1], got, want)
			}
		}
		if got := rt.Eq1C(some, int64(0)); got != U { // «заполнено» перебора – и «не Неопределено»: ноль – может быть
			t.Errorf("Ext=%v: заполненное = 0 – %v", ext, got)
		}
	}
}
