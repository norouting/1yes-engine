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

// powRound – pow(x, y) libm для конечного x > 0, x != 1, конечного y != 0: с правильным округлением (у libm Python –
// почти всегда так; math.Pow Go ошибается на несколько ulp). Целая степень – точно, дробная – через exp(y·ln x) с
// запасом точности.
func powRound(x, y float64) float64 {
	const prec = 192
	if y == math.Trunc(y) && math.Abs(y) <= 4096 {
		n := int64(math.Abs(y))
		r := new(big.Float).SetPrec(uint(53*n + 64)).SetFloat64(1)
		b := new(big.Float).SetPrec(uint(53*n + 64)).SetFloat64(x)
		for n > 0 {
			if n&1 == 1 {
				r.Mul(r, b)
			}
			n >>= 1
			if n > 0 {
				b.Mul(b, b)
			}
		}
		if y < 0 {
			r = new(big.Float).SetPrec(prec).Quo(new(big.Float).SetPrec(prec).SetFloat64(1), r)
		}
		f, _ := r.Float64()
		return f
	}
	l := bigLog(new(big.Float).SetPrec(prec).SetFloat64(x), prec)
	t := new(big.Float).SetPrec(prec).Mul(l, new(big.Float).SetPrec(prec).SetFloat64(y))
	tf, _ := t.Float64()
	if tf > 710 {
		return math.Inf(1)
	}
	if tf < -746 {
		return 0
	}
	f, _ := bigExp(t, prec).Float64()
	return f
}

// bigLog – ln(x), x > 0: x = m·2^e, ln m = 2·atanh((m-1)/(m+1)).
func bigLog(x *big.Float, prec uint) *big.Float {
	m := new(big.Float).SetPrec(prec)
	e := x.MantExp(m) // x = m·2^e, m ∈ [0.5, 1)
	r := atanh2(m, prec)
	if e != 0 {
		ln2 := atanh2(new(big.Float).SetPrec(prec).SetFloat64(2), prec)
		r.Add(r, new(big.Float).SetPrec(prec).Mul(ln2, new(big.Float).SetPrec(prec).SetInt64(int64(e))))
	}
	return r
}

// atanh2 – ln(m) = 2·atanh(z), z = (m-1)/(m+1).
func atanh2(m *big.Float, prec uint) *big.Float {
	one := new(big.Float).SetPrec(prec).SetFloat64(1)
	z := new(big.Float).SetPrec(prec).Quo(new(big.Float).SetPrec(prec).Sub(m, one),
		new(big.Float).SetPrec(prec).Add(m, one))
	z2 := new(big.Float).SetPrec(prec).Mul(z, z)
	sum := new(big.Float).SetPrec(prec).Set(z)
	term := new(big.Float).SetPrec(prec).Set(z)
	eps := new(big.Float).SetPrec(prec).SetMantExp(one, -int(prec)-8)
	for k := int64(3); ; k += 2 {
		term.Mul(term, z2)
		q := new(big.Float).SetPrec(prec).Quo(term, new(big.Float).SetPrec(prec).SetInt64(k))
		sum.Add(sum, q)
		if new(big.Float).Abs(q).Cmp(eps) < 0 {
			break
		}
	}
	return sum.Mul(sum, new(big.Float).SetPrec(prec).SetFloat64(2))
}

// bigExp – e^t: t / 2^s до |t| < 2^-10, ряд Тейлора, затем s возведений в квадрат.
func bigExp(t *big.Float, prec uint) *big.Float {
	p := prec + 64
	r := new(big.Float).SetPrec(p).Set(t)
	s := 0
	lim := new(big.Float).SetPrec(p).SetFloat64(1.0 / 1024)
	for new(big.Float).Abs(r).Cmp(lim) > 0 {
		r.SetMantExp(r, -1)
		s++
	}
	one := new(big.Float).SetPrec(p).SetFloat64(1)
	sum := new(big.Float).SetPrec(p).Set(one)
	term := new(big.Float).SetPrec(p).Set(one)
	eps := new(big.Float).SetPrec(p).SetMantExp(one, -int(p)-8)
	for k := int64(1); ; k++ {
		term.Mul(term, r)
		term.Quo(term, new(big.Float).SetPrec(p).SetInt64(k))
		sum.Add(sum, term)
		if new(big.Float).Abs(term).Cmp(eps) < 0 {
			break
		}
	}
	for ; s > 0; s-- {
		sum.Mul(sum, sum)
	}
	return sum
}
