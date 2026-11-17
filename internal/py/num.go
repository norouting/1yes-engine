// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

// Числа Python. int – int64, а вне его диапазона – *big.Int (всегда приведённый: влезает в int64 – int64); float –
// float64; bool – подвид int (True == 1, True + 1 == 2). Операции повторяют Python: тип результата («/» – float,
// «//» и «%» – знак делителя), точное сравнение int и float, исключения (ZeroDivisionError, OverflowError,
// ValueError) – panic(*Exc) с текстом Python 3.13.

import (
	"math"
	"math/big"
	"runtime"
	"strconv"
	"strings"
)

// IntMaxStrDigits – sys.get_int_max_str_digits(): str(int) и int(str) длиннее – ValueError.
const IntMaxStrDigits = 4300

var (
	bigMinI64 = big.NewInt(math.MinInt64)
	bigMaxI64 = big.NewInt(math.MaxInt64)
)

// IsInt – isinstance(v, int) and not isinstance(v, bool).
// ERange – текст OverflowError от errno ERANGE: strerror ОС, как у Python на той же машине (macOS – «Result too
// large», Linux – «Numerical result out of range»).
var ERange = func() string {
	if runtime.GOOS == "darwin" {
		return "(34, 'Result too large')"
	}
	return "(34, 'Numerical result out of range')"
}()

func IsInt(v any) bool {
	switch v.(type) {
	case int64, *big.Int:
		return true
	}
	return false
}

// IsFloat – isinstance(v, float).
func IsFloat(v any) bool {
	_, ok := v.(float64)
	return ok
}

// IsNum – число, но не bool (int или float).
func IsNum(v any) bool {
	switch v.(type) {
	case int64, *big.Int, float64:
		return true
	}
	return false
}

// IsIntLike – isinstance(v, int): int или bool.
func IsIntLike(v any) bool {
	switch v.(type) {
	case int64, *big.Int, bool:
		return true
	}
	return false
}

// NormBig – *big.Int → int64, если влезает.
func NormBig(b *big.Int) any {
	if b.IsInt64() {
		return b.Int64()
	}
	return b
}

// BigOf – целое (int64, *big.Int, bool) → новый *big.Int.
func BigOf(v any) *big.Int {
	switch x := v.(type) {
	case int64:
		return big.NewInt(x)
	case *big.Int:
		return new(big.Int).Set(x)
	case bool:
		if x {
			return big.NewInt(1)
		}
		return big.NewInt(0)
	}
	panic("py.BigOf: не целое")
}

func i64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// ToFloat – float(x) числа: int вне диапазона double – OverflowError.
func ToFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case *big.Int:
		f, _ := new(big.Float).SetInt(x).Float64()
		if math.IsInf(f, 0) {
			Throw("OverflowError", "int too large to convert to float")
		}
		return f
	}
	panic("py.ToFloat: не число")
}

// ToInt – int(x) числа: float – к нулю; inf – OverflowError, nan – ValueError.
func ToInt(v any) any {
	switch x := v.(type) {
	case int64, *big.Int:
		return x
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case float64:
		if math.IsNaN(x) {
			Throw("ValueError", "cannot convert float NaN to integer")
		}
		if math.IsInf(x, 0) {
			Throw("OverflowError", "cannot convert float infinity to integer")
		}
		t := math.Trunc(x)
		if t >= -9.2e18 && t <= 9.2e18 {
			return int64(t)
		}
		b, _ := new(big.Float).SetFloat64(t).Int(nil)
		return NormBig(b)
	}
	panic("py.ToInt: не число")
}

// FloorToInt – math.floor(x) → int.
func FloorToInt(v any) any {
	if f, ok := v.(float64); ok {
		return ToInt(math.Floor(f))
	}
	return ToInt(v)
}

// RoundToInt – round(x) без знаков: ближайшее целое, половина – к чётному.
func RoundToInt(v any) any {
	if f, ok := v.(float64); ok {
		return ToInt(math.RoundToEven(f))
	}
	return ToInt(v)
}

// IsInteger – float.is_integer().
func IsInteger(f float64) bool {
	return !math.IsInf(f, 0) && !math.IsNaN(f) && f == math.Trunc(f)
}

// Sign – знак целого (-1, 0, 1).
func Sign(v any) int {
	switch x := v.(type) {
	case int64:
		switch {
		case x < 0:
			return -1
		case x > 0:
			return 1
		}
		return 0
	case *big.Int:
		return x.Sign()
	case bool:
		if x {
			return 1
		}
		return 0
	}
	panic("py.Sign: не целое")
}

// Compare – сравнение чисел Python (int с float – точно, как float_richcompare): -1, 0, 1; ok = false – NaN.
func Compare(a, b any) (int, bool) {
	fa, aF := a.(float64)
	fb, bF := b.(float64)
	switch {
	case aF && bF:
		if math.IsNaN(fa) || math.IsNaN(fb) {
			return 0, false
		}
		return cmpF(fa, fb), true
	case !aF && !bF:
		x, xok := i64(a)
		y, yok := i64(b)
		if xok && yok {
			return cmpI(x, y), true
		}
		return BigOf(a).Cmp(BigOf(b)), true
	case aF:
		c, ok := cmpIntFloat(b, fa)
		return -c, ok
	default:
		return cmpIntFloat(a, fb)
	}
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpI(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// cmpIntFloat – целое i против float f, точно.
func cmpIntFloat(i any, f float64) (int, bool) {
	if math.IsNaN(f) {
		return 0, false
	}
	if math.IsInf(f, 1) {
		return -1, true
	}
	if math.IsInf(f, -1) {
		return 1, true
	}
	if x, ok := i64(i); ok && x >= -(1<<53) && x <= 1<<53 {
		return cmpF(float64(x), f), true
	}
	r := new(big.Rat).SetInt(BigOf(i))
	q := new(big.Rat)
	q.SetFloat64(f)
	return r.Cmp(q), true
}

// Eq – a == b для чисел.
func Eq(a, b any) bool {
	c, ok := Compare(a, b)
	return ok && c == 0
}

// Lt – a < b; Le, Gt, Ge – так же (с NaN – False).
func Lt(a, b any) bool { c, ok := Compare(a, b); return ok && c < 0 }
func Le(a, b any) bool { c, ok := Compare(a, b); return ok && c <= 0 }
func Gt(a, b any) bool { c, ok := Compare(a, b); return ok && c > 0 }
func Ge(a, b any) bool { c, ok := Compare(a, b); return ok && c >= 0 }

// Add – a + b.
func Add(a, b any) any {
	if isF(a) || isF(b) {
		return ToFloat(a) + ToFloat(b)
	}
	x, xok := i64(a)
	y, yok := i64(b)
	if xok && yok {
		s := x + y
		if (s > x) == (y > 0) {
			return s
		}
	}
	return NormBig(new(big.Int).Add(BigOf(a), BigOf(b)))
}

// Sub – a - b.
func Sub(a, b any) any {
	if isF(a) || isF(b) {
		return ToFloat(a) - ToFloat(b)
	}
	x, xok := i64(a)
	y, yok := i64(b)
	if xok && yok {
		s := x - y
		if (s < x) == (y > 0) {
			return s
		}
	}
	return NormBig(new(big.Int).Sub(BigOf(a), BigOf(b)))
}

// Mul – a * b.
func Mul(a, b any) any {
	if isF(a) || isF(b) {
		return ToFloat(a) * ToFloat(b)
	}
	x, xok := i64(a)
	y, yok := i64(b)
	if xok && yok {
		if x == 0 || y == 0 {
			return int64(0)
		}
		p := x * y
		if p/y == x && !(x == -1 && y == math.MinInt64) && !(y == -1 && x == math.MinInt64) {
			return p
		}
	}
	return NormBig(new(big.Int).Mul(BigOf(a), BigOf(b)))
}

// TrueDiv – a / b: всегда float.
func TrueDiv(a, b any) any {
	if isF(a) || isF(b) {
		x, y := ToFloat(a), ToFloat(b)
		if y == 0 {
			Throw("ZeroDivisionError", "float division by zero")
		}
		return x / y
	}
	if Sign(b) == 0 {
		Throw("ZeroDivisionError", "division by zero")
	}
	x, xok := i64(a)
	y, yok := i64(b)
	if xok && yok && x >= -(1<<53) && x <= 1<<53 && y >= -(1<<53) && y <= 1<<53 {
		return float64(x) / float64(y)
	}
	x2, y2 := BigOf(a), BigOf(b)
	neg := (x2.Sign() < 0) != (y2.Sign() < 0)
	f, _ := new(big.Rat).SetFrac(x2.Abs(x2), y2.Abs(y2)).Float64()
	if math.IsInf(f, 0) {
		Throw("OverflowError", "integer division result too large for a float")
	}
	if neg {
		f = -f
	}
	return f
}

// FloorDiv – a // b.
func FloorDiv(a, b any) any {
	if isF(a) || isF(b) {
		x, y := ToFloat(a), ToFloat(b)
		if y == 0 {
			Throw("ZeroDivisionError", "float floor division by zero")
		}
		d, _ := floatDivmod(x, y)
		return d
	}
	if Sign(b) == 0 {
		Throw("ZeroDivisionError", "integer division or modulo by zero")
	}
	q, _ := bigDivmod(BigOf(a), BigOf(b))
	return NormBig(q)
}

// Mod – a % b: знак делителя.
func Mod(a, b any) any {
	if isF(a) || isF(b) {
		x, y := ToFloat(a), ToFloat(b)
		if y == 0 {
			Throw("ZeroDivisionError", "float modulo by zero")
		}
		_, m := floatDivmod(x, y)
		return m
	}
	if Sign(b) == 0 {
		Throw("ZeroDivisionError", "integer modulo by zero")
	}
	_, m := bigDivmod(BigOf(a), BigOf(b))
	return NormBig(m)
}

func bigDivmod(a, b *big.Int) (*big.Int, *big.Int) {
	q, m := new(big.Int).QuoRem(a, b, new(big.Int))
	if m.Sign() != 0 && (m.Sign() < 0) != (b.Sign() < 0) {
		q.Sub(q, big.NewInt(1))
		m.Add(m, b)
	}
	return q, m
}

// floatDivmod – float_divmod CPython.
func floatDivmod(vx, wx float64) (float64, float64) {
	mod := math.Mod(vx, wx)
	div := (vx - mod) / wx
	if mod != 0 {
		if (wx < 0) != (mod < 0) {
			mod += wx
			div -= 1.0
		}
	} else {
		mod = math.Copysign(0, wx)
	}
	var floordiv float64
	if div != 0 {
		floordiv = math.Floor(div)
		if div-floordiv > 0.5 {
			floordiv += 1.0
		}
	} else {
		floordiv = math.Copysign(0, vx/wx)
	}
	return floordiv, mod
}

// Complex – результат float ** float, который в Python – complex (отрицательное в дробной степени): число
// исполнителя он не даёт.
type Complex struct{}

// Pow – a ** b.
func Pow(a, b any) any {
	if !isF(a) && !isF(b) {
		if Sign(b) >= 0 {
			return NormBig(new(big.Int).Exp(BigOf(a), BigOf(b), nil))
		}
		return floatPow(ToFloat(a), ToFloat(b))
	}
	return floatPow(ToFloat(a), ToFloat(b))
}

// floatPow – float_pow CPython.
func floatPow(iv, iw float64) any {
	if iw == 0 {
		return 1.0
	}
	if math.IsNaN(iv) {
		return iv
	}
	if math.IsNaN(iw) {
		if iv == 1.0 {
			return 1.0
		}
		return iw
	}
	if math.IsInf(iw, 0) {
		iv = math.Abs(iv)
		switch {
		case iv == 1.0:
			return 1.0
		case (iw > 0) == (iv > 1.0):
			return math.Abs(iw)
		}
		return 0.0
	}
	if math.IsInf(iv, 0) {
		odd := math.Mod(math.Abs(iw), 2.0) == 1.0
		if iw > 0 {
			if odd {
				return iv
			}
			return math.Abs(iv)
		}
		if odd {
			return math.Copysign(0.0, iv)
		}
		return 0.0
	}
	if iv == 0.0 {
		odd := math.Mod(math.Abs(iw), 2.0) == 1.0
		if iw < 0.0 {
			Throw("ZeroDivisionError", "0.0 cannot be raised to a negative power")
		}
		if odd {
			return iv
		}
		return 0.0
	}
	negate := false
	if iv < 0.0 {
		if iw != math.Floor(iw) {
			if math.IsInf(powRound(-iv, iw), 0) {
				Throw("OverflowError", "complex exponentiation")
			}
			return Complex{}
		}
		iv = -iv
		negate = math.Mod(math.Abs(iw), 2.0) == 1.0
	}
	if iv == 1.0 {
		if negate {
			return -1.0
		}
		return 1.0
	}
	ix := powRound(iv, iw)
	if math.IsInf(ix, 0) {
		Throw("OverflowError", ERange)
	}
	if negate {
		ix = -ix
	}
	return ix
}

// Neg – -a.
func Neg(a any) any {
	switch x := a.(type) {
	case float64:
		return -x
	case int64:
		if x != math.MinInt64 {
			return -x
		}
	}
	return NormBig(new(big.Int).Neg(BigOf(a)))
}

// Abs – abs(a).
func Abs(a any) any {
	switch x := a.(type) {
	case float64:
		return math.Abs(x)
	case int64:
		if x >= 0 {
			return x
		}
		if x != math.MinInt64 {
			return -x
		}
	case bool:
		return ToInt(x)
	}
	return NormBig(new(big.Int).Abs(BigOf(a)))
}

// Pos – +a (bool → int).
func Pos(a any) any {
	if b, ok := a.(bool); ok {
		return ToInt(b)
	}
	return a
}

// IsZero – a == 0.
func IsZero(a any) bool {
	switch x := a.(type) {
	case float64:
		return x == 0
	case int64:
		return x == 0
	case *big.Int:
		return x.Sign() == 0
	case bool:
		return !x
	}
	return false
}

func isF(v any) bool {
	_, ok := v.(float64)
	return ok
}

// Str – str() числа: int – цифры (длиннее IntMaxStrDigits – ValueError), float – repr, bool – True / False.
func Str(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(x, 10)
	case *big.Int:
		s := x.String()
		if n := len(strings.TrimPrefix(s, "-")); n > IntMaxStrDigits {
			Throw("ValueError", "Exceeds the limit (4300 digits) for integer string conversion; use "+
				"sys.set_int_max_str_digits() to increase the limit")
		}
		return s
	case float64:
		return FloatRepr(x)
	}
	panic("py.Str: не число")
}

// asciiNumber – _PyUnicode_TransformDecimalAndSpaceToASCII: десятичные цифры Unicode – ASCII, пробелы – « »; другой
// символ вне ASCII – ok = false (Python потом не разберёт строку).
func asciiNumber(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case IsSpace(r):
			b.WriteByte(' ')
		default:
			if !IsDecimal(r) {
				return "", false
			}
			b.WriteByte(byte('0' + DecimalValue(r)))
		}
	}
	return b.String(), true
}

// digitsUnderscores – цифры с одиночными «_» между ними (PEP 515) → цифры без «_»; иначе ok = false.
func digitsUnderscores(s string) (string, bool) {
	if s == "" || s[0] == '_' || s[len(s)-1] == '_' || strings.Contains(s, "__") {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c != '_' && (c < '0' || c > '9') {
			return "", false
		}
	}
	return strings.ReplaceAll(s, "_", ""), true
}

// ParseFloat – float(str): пробелы по краям, «_» между цифрами, inf / infinity / nan с регистром любым, цифры
// Unicode; иначе ValueError «could not convert string to float: '...'».
func ParseFloat(s string) float64 {
	fail := func() { Throw("ValueError", "could not convert string to float: "+ReprStr(s)) }
	a, ok := asciiNumber(s)
	if !ok {
		fail()
	}
	a = strings.Trim(a, " \t\n\v\f\r")
	body, sign := a, ""
	if body != "" && (body[0] == '+' || body[0] == '-') {
		sign, body = body[:1], body[1:]
	}
	switch strings.ToLower(body) {
	case "inf", "infinity":
		if sign == "-" {
			return math.Inf(-1)
		}
		return math.Inf(1)
	case "nan":
		return math.NaN()
	}
	mant, exp := body, ""
	if i := strings.IndexAny(body, "eE"); i >= 0 {
		mant, exp = body[:i], body[i+1:]
		if exp == "" {
			fail()
		}
		es := ""
		if exp[0] == '+' || exp[0] == '-' {
			es, exp = exp[:1], exp[1:]
		}
		d, ok := digitsUnderscores(exp)
		if !ok {
			fail()
		}
		exp = es + d
	}
	ip, fp, dot := mant, "", false
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		ip, fp, dot = mant[:i], mant[i+1:], true
	}
	if ip == "" && fp == "" {
		fail()
	}
	if ip != "" {
		if ip, ok = digitsUnderscores(ip); !ok {
			fail()
		}
	}
	if fp != "" {
		if fp, ok = digitsUnderscores(fp); !ok {
			fail()
		}
	}
	t := sign + ip
	if dot {
		t += "." + fp
	}
	if exp != "" {
		t += "e" + exp
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil && !strings.Contains(err.Error(), "range") {
		fail()
	}
	return f
}

// IntFromStr – int(str) по основанию 10 значением (int64 | *big.Int): пробелы по краям, знак, «_» между цифрами,
// цифры Unicode, предел 4300 цифр; иначе ValueError «invalid literal for int() with base 10: '...'» (panic, как Throw).
func IntFromStr(s string) any {
	fail := func() { Throw("ValueError", "invalid literal for int() with base 10: "+ReprStr(s)) }
	a, ok := asciiNumber(s)
	if !ok {
		fail()
	}
	a = strings.Trim(a, " \t\n\v\f\r")
	sign := ""
	if a != "" && (a[0] == '+' || a[0] == '-') {
		sign, a = a[:1], a[1:]
	}
	d, ok := digitsUnderscores(a)
	if !ok {
		fail()
	}
	if len(d) > IntMaxStrDigits {
		Throw("ValueError", "Exceeds the limit (4300 digits) for integer string conversion: value has "+
			strconv.Itoa(len(d))+" digits; use sys.set_int_max_str_digits() to increase the limit")
	}
	b, _ := new(big.Int).SetString(sign+d, 10)
	return NormBig(b)
}
