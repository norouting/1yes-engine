// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"math"
	"math/big"
)

// RoundN – round(x, n) Python для числа x (int, bool, float) и целого n: int – int (n ≥ 0 – само число, иначе –
// к ближайшему кратному 10**-n, половина – к чётному), float – float (double_round: точное десятичное значение,
// половина – к чётному; n > 323 – само число, n < -308 – ±0.0; inf и nan – сами).
func RoundN(x any, n int64) any {
	switch v := x.(type) {
	case bool, int64, *big.Int:
		i := BigOf(v)
		if n >= 0 {
			return NormBig(i)
		}
		p := new(big.Int).Exp(big.NewInt(10), big.NewInt(-n), nil)
		return NormBig(new(big.Int).Mul(divNear(i, p), p))
	case float64:
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return v
		}
		if n > 323 {
			return v
		}
		if n < -308 {
			return 0.0 * v
		}
		r := new(big.Rat).SetFloat64(v)
		p := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(abs64(n)), nil))
		if n >= 0 {
			r.Mul(r, p)
		} else {
			r.Quo(r, p)
		}
		q := divNear(r.Num(), r.Denom())
		out := new(big.Rat).SetInt(q)
		if n >= 0 {
			out.Quo(out, p)
		} else {
			out.Mul(out, p)
		}
		f, _ := out.Float64()
		if f == 0 && math.Signbit(v) {
			return math.Copysign(0, -1)
		}
		if math.IsInf(f, 0) {
			Throw("OverflowError", "rounded value too large to represent")
		}
		return f
	}
	panic("py.RoundN: не число")
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// divNear – a / b, округлённое к ближайшему целому, половина – к чётному (_PyLong_DivmodNear), b > 0.
func divNear(a, b *big.Int) *big.Int {
	q, r := new(big.Int).DivMod(a, b, new(big.Int)) // r ≥ 0
	c := new(big.Int).Lsh(r, 1).Cmp(b)
	if c > 0 || c == 0 && q.Bit(0) == 1 {
		q.Add(q, big.NewInt(1))
	}
	return q
}
