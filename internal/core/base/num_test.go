// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

package base

import (
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// TestBinopTypeError – арифметика с не числом – TypeError Python (*py.Exc, его ловит except Exception сценария):
// «seq += 1» у номера строк дерева, который слияние путей сделало неизвестным, роняло запрос проверки целиком
// (py.BigOf: не целое – бенч мутантов 16:029).
func TestBinopTypeError(t *testing.T) {
	exc := func(f func()) (e *py.Exc) {
		defer func() { e, _ = recover().(*py.Exc) }()
		f()
		return nil
	}
	for _, c := range []struct {
		f    func()
		want string
	}{
		{func() { Add(U, int64(1)) }, "unsupported operand type(s) for +: '_Unknown' and 'int'"},
		{func() { Sub(int64(1), U) }, "unsupported operand type(s) for -: 'int' and '_Unknown'"},
		{func() { Pow(NULL, 2.0) }, "unsupported operand type(s) for ** or pow(): '_Null' and 'float'"},
	} {
		if e := exc(c.f); e == nil || e.Type != "TypeError" || e.Msg != c.want {
			t.Errorf("%v, ждали %q", e, c.want)
		}
	}
	if r := Add(true, int64(2)); r != int64(3) {
		t.Errorf("True + 2 = %v", r)
	}
}
