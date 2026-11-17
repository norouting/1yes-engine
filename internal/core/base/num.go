// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math"
	"math/big"
	"slices"

	"github.com/1yes-pro/engine/internal/py"
)

// ---------- число с источником (журнал ячеек) ----------
// В режиме ячеек (sample["cells"]) число, прочитанное из данных примера, помнит источник – ответ мастера
// «источник#запись»; арифметика объединяет источники. Вне режима ячеек таких чисел нет. Сравнение, хеш, вывод – как
// у обычного числа. Протокол операторов Python (_lift): правый операнд – подкласс левого (int + TInt, float + TFloat)
// – считает он и метка остаётся; float + TInt и bool + TInt – считает левый, метка теряется.

// Srcs – множество источников (frozenset строк): по возрастанию, без повторов; nil – пусто. Не менять.
type Srcs struct{ s []string }

// List – источники по возрастанию.
func (s *Srcs) List() []string {
	if s == nil {
		return nil
	}
	return s.s
}

// Len – число источников.
func (s *Srcs) Len() int {
	if s == nil {
		return 0
	}
	return len(s.s)
}

// NewSrcs – множество из строк.
func NewSrcs(xs ...string) *Srcs {
	if len(xs) == 0 {
		return nil
	}
	out := slices.Clone(xs)
	slices.Sort(out)
	out = slices.Compact(out)
	return &Srcs{out}
}

// Union – a | b.
func (s *Srcs) Union(o *Srcs) *Srcs {
	switch {
	case o.Len() == 0:
		return s
	case s.Len() == 0:
		return o
	}
	return NewSrcs(append(slices.Clone(s.s), o.s...)...)
}

// TInt – int с источниками (V – int64 | *big.Int).
type TInt struct {
	V   Value
	Src *Srcs
}

// TFloat – float с источниками.
type TFloat struct {
	V   float64
	Src *Srcs
}

// Traced – traced(v, src): число с источниками src; не число, bool или пустые источники – как есть.
func Traced(v Value, src *Srcs) Value {
	if src.Len() == 0 {
		return v
	}
	switch x := v.(type) {
	case int64, *big.Int:
		return TInt{x, src}
	case float64:
		return TFloat{x, src}
	case TInt:
		return TInt{x.V, src}
	case TFloat:
		return TFloat{x.V, src}
	}
	return v
}

// SrcOf – src_of(v): источники числа (nil – не из данных примера).
func SrcOf(v Value) *Srcs {
	switch x := v.(type) {
	case TInt:
		return x.Src
	case TFloat:
		return x.Src
	}
	return nil
}

// IsTraced – type(v) in _TRACED.
func IsTraced(v Value) bool {
	switch v.(type) {
	case TInt, TFloat:
		return true
	}
	return false
}

// Plain – число без источников (int(TInt), float(TFloat)); не число – как есть.
func Plain(v Value) Value {
	switch x := v.(type) {
	case TInt:
		return x.V
	case TFloat:
		return x.V
	}
	return v
}

// IsNumber – isinstance(v, (int, float)): bool, int, float, с источником.
func IsNumber(v Value) bool {
	switch v.(type) {
	case bool, int64, *big.Int, float64, TInt, TFloat:
		return true
	}
	return false
}

// Num – _num: число, но не Булево.
func Num(v Value) bool {
	switch v.(type) {
	case int64, *big.Int, float64, TInt, TFloat:
		return true
	}
	return false
}

// IsIntV – isinstance(v, int): int, bool, TInt.
func IsIntV(v Value) bool {
	switch v.(type) {
	case bool, int64, *big.Int, TInt:
		return true
	}
	return false
}

// IsFloatV – isinstance(v, float): float, TFloat.
func IsFloatV(v Value) bool {
	switch v.(type) {
	case float64, TFloat:
		return true
	}
	return false
}

// Norm – _norm: целое float – int (с источником – TInt).
func Norm(v Value) Value {
	switch x := v.(type) {
	case float64:
		if py.IsInteger(x) {
			return py.ToInt(x)
		}
	case TFloat:
		if py.IsInteger(x.V) {
			return Traced(py.ToInt(x.V), x.Src)
		}
	}
	return v
}

// SameType – _same_type: тип для слияния путей (число с источником – тот же тип, что обычное число).
func SameType(x, y Value) bool { return plainType(x) == plainType(y) }

// plainType – type(v) Python без меток источника: int64 и *big.Int – один int.
func plainType(v Value) string {
	switch v.(type) {
	case nil:
		return "None"
	case bool:
		return "bool"
	case int64, *big.Int, TInt:
		return "int"
	case float64, TFloat:
		return "float"
	case string:
		return "str"
	}
	return typeName(v)
}

// SameExactType – type(x) is type(y) Python (TInt и int – разные).
func SameExactType(x, y Value) bool { return exactType(x) == exactType(y) }

func exactType(v Value) string {
	switch v.(type) {
	case TInt:
		return "TInt"
	case TFloat:
		return "TFloat"
	}
	return plainType(v)
}

// ---------- арифметика Python с метками ----------

// numKind – вид операнда для протокола операторов: f – float, b – bool, I – TInt, остальное – n.
func numKind(v Value) byte {
	switch v.(type) {
	case float64:
		return 'f'
	case bool:
		return 'b'
	case TInt:
		return 'I'
	}
	return 'n'
}

func binop(sign string, op func(a, b any) any, a, b Value) Value {
	x, y := Plain(a), Plain(b)
	_, xs := x.(string)
	_, ys := y.(string)
	if !xs && !ys && (!py.IsNum(x) && !py.IsIntLike(x) || !py.IsNum(y) && !py.IsIntLike(y)) {
		// операнд не число (неизвестное, дата, коллекция) – TypeError Python, его ловит except Exception
		// сценария, а не сбой запроса целиком
		py.Throw("TypeError", "unsupported operand type(s) for "+sign+": '"+PyTypeName(a)+"' and '"+
			PyTypeName(b)+"'")
	}
	r := op(x, y)
	if k := numKind(a); numKind(b) == 'I' && (k == 'f' || k == 'b') {
		return r // float.__add__ / int.__add__ bool считают сами: метка правого теряется
	}
	return Traced(r, SrcOf(a).Union(SrcOf(b)))
}

// Add – a + b чисел Python (исключения – panic *py.Exc).
func Add(a, b Value) Value { return binop("+", py.Add, a, b) }

// Sub – a - b.
func Sub(a, b Value) Value { return binop("-", py.Sub, a, b) }

// Mul – a * b.
func Mul(a, b Value) Value { return binop("*", py.Mul, a, b) }

// TrueDiv – a / b.
func TrueDiv(a, b Value) Value { return binop("/", py.TrueDiv, a, b) }

// FloorDiv – a // b.
func FloorDiv(a, b Value) Value { return binop("//", py.FloorDiv, a, b) }

// Mod – a % b.
func Mod(a, b Value) Value { return binop("%", py.Mod, a, b) }

// Pow – a ** b (комплексный результат – py.Complex{}).
func Pow(a, b Value) Value { return binop("** or pow()", py.Pow, a, b) }

// Neg – -a.
func Neg(a Value) Value { return Traced(py.Neg(Plain(a)), SrcOf(a)) }

// Pos – +a.
func Pos(a Value) Value { return Traced(py.Pos(Plain(a)), SrcOf(a)) }

// Abs – abs(a).
func Abs(a Value) Value { return Traced(py.Abs(Plain(a)), SrcOf(a)) }

// Round0 – round(a) без знаков: целое (у числа с источником – с ним).
func Round0(a Value) Value { return Traced(py.RoundToInt(Plain(a)), SrcOf(a)) }

// IntOf – int(x) числа: обычное int.
func IntOf(v Value) Value {
	if b, ok := v.(bool); ok {
		if b {
			return int64(1)
		}
		return int64(0)
	}
	return py.ToInt(Plain(v))
}

// FloatOf – float(x) числа.
func FloatOf(v Value) float64 { return py.ToFloat(Plain(v)) }

// IsZero – v == 0 числа.
func IsZero(v Value) bool { return py.IsZero(Plain(v)) }

// Lt – a < b чисел; Le, Gt, Ge – так же.
func Lt(a, b Value) bool { return py.Lt(Plain(a), Plain(b)) }
func Le(a, b Value) bool { return py.Le(Plain(a), Plain(b)) }
func Gt(a, b Value) bool { return py.Gt(Plain(a), Plain(b)) }
func Ge(a, b Value) bool { return py.Ge(Plain(a), Plain(b)) }

// NumStr – str() числа Python.
func NumStr(v Value) string { return py.Str(Plain(v)) }

// IsIntegerV – float(v).is_integer() числа (int – всегда; очень большое int – OverflowError, как float()).
func IsIntegerV(v Value) bool {
	if IsIntV(v) {
		FloatOf(v)
		return true
	}
	return py.IsInteger(FloatOf(v))
}

// IntIdx – целое как индекс среза Go (за пределами int – к границе: срез Python с таким индексом – край строки).
func IntIdx(v Value) int {
	switch x := Plain(v).(type) {
	case bool:
		if x {
			return 1
		}
		return 0
	case int64:
		if x > math.MaxInt32*1024 {
			return math.MaxInt32 * 1024
		}
		if x < -math.MaxInt32*1024 {
			return -math.MaxInt32 * 1024
		}
		return int(x)
	case *big.Int:
		if x.Sign() > 0 {
			return math.MaxInt32 * 1024
		}
		return -math.MaxInt32 * 1024
	}
	panic("base.IntIdx: не целое")
}
