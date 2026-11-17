// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- даты: границы периодов от известной даты (НачалоМесяца, стандартный период от даты сеанса) ----------
// datetime Python – PyDT: календарь григорианский от 1 года, годы 1–9999 (вне – ValueError / OverflowError с
// текстами Python). Внутри – time.Time UTC: у Go тот же пролептический календарь.

// PyDT – datetime.datetime без микросекунд и пояса.
type PyDT struct{ t time.Time }

const (
	minYear = 1
	maxYear = 9999
)

// cInt – аргумент datetime(...) как C int: вне – OverflowError Python.
func cInt(v int64) int {
	switch {
	case v > 1<<31-1:
		py.Throw("OverflowError", "signed integer is greater than maximum")
	case v < -1<<31:
		py.Throw("OverflowError", "signed integer is less than minimum")
	}
	return int(v)
}

func daysIn(y, m int) int { return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// NewPyDT – datetime(y, mo, d, h, mi, s): части вне календаря – ValueError с текстом Python.
func NewPyDT(y, mo, d, h, mi, s int) PyDT {
	switch {
	case y < minYear || y > maxYear:
		py.Throw("ValueError", fmt.Sprintf("year %d is out of range", y))
	case mo < 1 || mo > 12:
		py.Throw("ValueError", "month must be in 1..12")
	case d < 1 || d > daysIn(y, mo):
		py.Throw("ValueError", "day is out of range for month")
	case h < 0 || h > 23:
		py.Throw("ValueError", "hour must be in 0..23")
	case mi < 0 || mi > 59:
		py.Throw("ValueError", "minute must be in 0..59")
	case s < 0 || s > 59:
		py.Throw("ValueError", "second must be in 0..59")
	}
	return PyDT{time.Date(y, time.Month(mo), d, h, mi, s, 0, time.UTC)}
}

func (x PyDT) Year() int   { return x.t.Year() }
func (x PyDT) Month() int  { return int(x.t.Month()) }
func (x PyDT) Day() int    { return x.t.Day() }
func (x PyDT) Hour() int   { return x.t.Hour() }
func (x PyDT) Minute() int { return x.t.Minute() }
func (x PyDT) Second() int { return x.t.Second() }

// Weekday – x.weekday(): понедельник – 0.
func (x PyDT) Weekday() int { return (int(x.t.Weekday()) + 6) % 7 }

// YearDay – x.timetuple().tm_yday.
func (x PyDT) YearDay() int { return x.t.YearDay() }

// Equal – x == y.
func (x PyDT) Equal(y PyDT) bool { return x.t.Equal(y.t) }

// SameDate – x.date() == y.date().
func (x PyDT) SameDate(y PyDT) bool {
	return x.Year() == y.Year() && x.Month() == y.Month() && x.Day() == y.Day()
}

// AddSeconds – x + timedelta(seconds=n): вне 1–9999 годов – OverflowError «date value out of range».
func (x PyDT) AddSeconds(n int64) PyDT {
	const span = int64(10000 * 366 * 86400)
	if n > span || n < -span {
		py.Throw("OverflowError", "date value out of range")
	}
	t := time.Unix(x.t.Unix()+n, 0).UTC()
	if t.Year() < minYear || t.Year() > maxYear {
		py.Throw("OverflowError", "date value out of range")
	}
	return PyDT{t}
}

// AddDays – x + timedelta(days=n).
func (x PyDT) AddDays(n int) PyDT { return x.AddSeconds(int64(n) * 86400) }

// Replace – x.replace(...): -1 – не менять; ошибки – как у конструктора.
func (x PyDT) Replace(y, mo, d, h, mi, s int) PyDT {
	pick := func(v, def int) int {
		if v < 0 {
			return def
		}
		return v
	}
	return NewPyDT(pick(y, x.Year()), pick(mo, x.Month()), pick(d, x.Day()), pick(h, x.Hour()), pick(mi, x.Minute()),
		pick(s, x.Second()))
}

// Strftime – подстановки %Y %m %d %H %M %S (год – четыре цифры, как у strftime macOS; PYBUGS: у glibc без нулей).
func (x PyDT) ymd() string {
	return fmt.Sprintf("%04d%02d%02d", x.Year(), x.Month(), x.Day())
}

func (x PyDT) hms() string { return fmt.Sprintf("%02d%02d%02d", x.Hour(), x.Minute(), x.Second()) }

// DMY – f"{x:%d.%m.%Y}".
func (x PyDT) DMY() string { return fmt.Sprintf("%02d.%02d.%04d", x.Day(), x.Month(), x.Year()) }

// DMYHMS – f"{x:%d.%m.%Y %H:%M:%S}".
func (x PyDT) DMYHMS() string {
	return x.DMY() + fmt.Sprintf(" %02d:%02d:%02d", x.Hour(), x.Minute(), x.Second())
}

func atoiPy(s string) int {
	n, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	if !n.IsInt64() {
		py.Throw("OverflowError", "Python int too large to convert to C long")
	}
	return cInt(n.Int64())
}

// Pydt – _pydt: Date → datetime.
func Pydt(d *Date) PyDT {
	s := d.S
	return NewPyDT(atoiPy(py.Slice(s, 0, 4)), atoiPy(py.Slice(s, 4, 6)), atoiPy(py.Slice(s, 6, 8)),
		atoiPy(py.Slice(s, 8, 10)), atoiPy(py.Slice(s, 10, 12)), atoiPy(py.Slice(s, 12, 14)))
}

// DateOf – _date: datetime → Date (strftime("%Y%m%d%H%M%S").rjust(14, "0")).
func DateOf(x PyDT) *Date { return &Date{x.ymd() + x.hms()} }

// DatePlus – _date_plus: Дата + Число секунд; дробное число и дата вне 01.01.0001 – 31.12.3999 – неизвестно.
func DatePlus(d *Date, n Value) Value {
	if !py.Eq(Plain(n), IntOf(n)) {
		return U
	}
	var out Value = U
	err := py.Catch(func() {
		secs := IntOf(n)
		i, ok := secs.(int64)
		if !ok {
			py.Throw("OverflowError", "Python int too large to convert to C int")
		}
		if i > 999999999*86400 || i < -999999999*86400 {
			py.Throw("OverflowError", "days=1000000000; must have magnitude <= 999999999")
		}
		x := Pydt(d).AddSeconds(i)
		if x.Year() <= 3999 {
			out = DateOf(x)
		}
	})
	if err != nil {
		if err.Type != "OverflowError" && err.Type != "ValueError" {
			panic(err)
		}
		return U
	}
	return out
}

// DateSecs – _date_secs: секунды от 01.01.0001 (Дата − Дата – число секунд).
func DateSecs(d *Date) int64 {
	return Pydt(d).t.Unix() - time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
}

// dateMs – _date_ms: дата → миллисекунды от 01.01.0001 (ТекущаяУниверсальнаяДатаВМиллисекундах).
func dateMs(d *Date) Value { return DateSecs(d) * 1000 }

// AddMonths – _add_months.
func AddMonths(x PyDT, n int) PyDT {
	m := x.Month() - 1 + n
	y := x.Year() + pyFloorDiv(m, 12)
	m = pyMod(m, 12) + 1
	if y < minYear || y > maxYear {
		py.Throw("ValueError", fmt.Sprintf("year %d is out of range", y))
	}
	return x.Replace(y, m, min(x.Day(), daysIn(y, m)), -1, -1, -1)
}

func pyFloorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func pyMod(a, b int) int { return a - pyFloorDiv(a, b)*b }

var monthsPer = map[string]int{"месяц": 1, "квартал": 3, "полугодие": 6, "год": 12}

// Bound – _bound: начало (end – конец) минуты, часа, дня, недели, декады, месяца, квартала, полугодия, года.
func Bound(unit string, x PyDT, end bool) PyDT {
	day := x.Replace(-1, -1, -1, 0, 0, 0)
	var start, nxt PyDT
	switch unit {
	case "минута", "час":
		if unit == "минута" {
			start = x.Replace(-1, -1, -1, -1, -1, 0)
			nxt = start.AddSeconds(60)
		} else {
			start = x.Replace(-1, -1, -1, -1, 0, 0)
			nxt = start.AddSeconds(3600)
		}
	case "день":
		start, nxt = day, day.AddDays(1)
	case "неделя":
		start = day.AddDays(-day.Weekday())
		nxt = start.AddDays(7)
	case "декада":
		d0 := 21
		if day.Day() <= 10 {
			d0 = 1
		} else if day.Day() <= 20 {
			d0 = 11
		}
		start = day.Replace(-1, -1, d0, -1, -1, -1)
		if d0 < 21 {
			nxt = start.Replace(-1, -1, d0+10, -1, -1, -1)
		} else {
			nxt = AddMonths(start.Replace(-1, -1, 1, -1, -1, -1), 1)
		}
	default:
		months, ok := monthsPer[unit]
		if !ok {
			py.Throw("KeyError", py.ReprStr(unit))
		}
		start = day.Replace(-1, (day.Month()-1)/months*months+1, 1, -1, -1, -1)
		nxt = AddMonths(start, months)
	}
	if end {
		return nxt.AddSeconds(-1)
	}
	return start
}

// Shift – _shift: дата x на n единиц периода вперёд (декада – по началу декады).
func Shift(unit string, x PyDT, n int) PyDT {
	switch unit {
	case "день":
		return x.AddDays(n)
	case "неделя":
		return x.AddDays(7 * n)
	case "декада":
		s := Bound("декада", x, false)
		for range max(n, -n) {
			if n > 0 {
				s = Bound("декада", s.AddDays(11), false)
			} else {
				s = Bound("декада", s.AddDays(-1), false)
			}
		}
		return s
	}
	months, ok := monthsPer[unit]
	if !ok {
		py.Throw("KeyError", py.ReprStr(unit))
	}
	return AddMonths(x, n*months)
}

// DaySpread – _day_spread: пример мастера: даты записей регистра, которые ищет отбор по дате диапазоном от lo до
// hi, – равномерно по дням диапазона, обе границы включены: не больше n (0 – RegDays) и не больше дней диапазона;
// первая – сама lo, остальные – начало дня. Конец неизвестен, пуст или раньше начала – одна lo.
func DaySpread(lo *Date, hi Value, n int) []*Date {
	h, ok := hi.(*Date)
	if !ok || h.S == EmptyDate.S || h.S < lo.S {
		return []*Date{lo}
	}
	a, b := Pydt(lo).Replace(-1, -1, -1, 0, 0, 0), Pydt(h).Replace(-1, -1, -1, 0, 0, 0)
	days := int((b.t.Unix()-a.t.Unix())/86400) + 1
	if n == 0 {
		n = RegDays
	}
	m := min(n, days)
	out := []*Date{lo}
	for i := 1; i < m; i++ {
		// смещение i-й записи – i·(days−1)/(m−1) дней, округление вверх от половины, целыми числами
		off := (2*i*(days-1) + m - 1) / (2 * (m - 1))
		d := a.AddDays(off)
		out = append(out, &Date{strfYear(d.Year()) + fmt.Sprintf("%02d%02d", d.Month(), d.Day()) + "000000"})
	}
	return out
}

// strfYear – strftime("%Y") Python: год меньше 1000 – как у libc платформы (macOS – четыре цифры, glibc – без
// ведущих нулей; PYBUGS `_day_spread`).
func strfYear(y int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("%04d", y)
	}
	return strconv.Itoa(y)
}

// QBound – _q_bound: НАЧАЛОПЕРИОДА / КОНЕЦПЕРИОДА запроса: секунда, минута, час – здесь, день ... год – как Bound.
func QBound(unit string, x PyDT, end bool) PyDT {
	if n, ok := QSeconds.Get(unit); ok && (unit == "секунда" || unit == "минута" || unit == "час") {
		off := 0
		if unit != "секунда" {
			off = (x.Minute()*60 + x.Second()) % n
		}
		start := x.AddSeconds(int64(-off))
		if end {
			return start.AddSeconds(int64(n - 1))
		}
		return start
	}
	return Bound(unit, x, end)
}

var (
	ppLang   = pyre.MustCompile(`(?:^|;)\s*(?:Л|L)\s*=\s*(?!ru)`, pyre.I)
	pdRel    = pyre.MustCompile(`(эта|этот|это|прошлая|прошлый|прошлое|следующая|следующий|следующее)(неделя|декада|месяц|квартал|полугодие|год)`, 0)
	pdToDate = pyre.MustCompile(`(сначала|доконца)(этой|этого)(\w+)`, 0)
)

// PeriodPres – _period_pres: ПредставлениеПериода(Начало, Конец[, ФорматнаяСтрока]) – русская локализация
// платформы: день – «ДД.ММ.ГГГГ», целый месяц – «Сентябрь 2026 г.», квартал, полугодие, год; иначе
// «ДД.ММ.ГГГГ - ДД.ММ.ГГГГ» (со временем, если границы не целые дни); другой язык – неизвестно.
func PeriodPres(v []Value) Value {
	var a, b Value = U, U
	if len(v) > 0 {
		a = v[0]
	}
	if len(v) > 1 {
		b = v[1]
	}
	var fmtV Value = ""
	if len(v) > 2 {
		fmtV = v[2]
	}
	da, ok1 := a.(*Date)
	db, ok2 := b.(*Date)
	f, ok3 := fmtV.(string)
	if !ok1 || !ok2 || !ok3 || ppLang.Search(f) != nil {
		return U
	}
	if py.Slice(da.S, 0, 8) == "00010101" || py.Slice(db.S, 0, 8) == "00010101" {
		return U
	}
	x, y := Pydt(da), Pydt(db)
	whole := x.Equal(Bound("день", x, false)) && y.Equal(Bound("день", y, true))
	if !whole {
		return x.DMYHMS() + " - " + y.DMYHMS()
	}
	if x.SameDate(y) {
		return x.DMY()
	}
	for _, unit := range []string{"месяц", "квартал", "полугодие", "год"} {
		if x.Equal(Bound(unit, x, false)) && y.Equal(Bound(unit, x, true)) {
			yr := strconv.Itoa(x.Year())
			switch unit {
			case "месяц":
				return MonthsNom[x.Month()-1] + " " + yr + " г."
			case "квартал":
				return strconv.Itoa((x.Month()-1)/3+1) + " квартал " + yr + " г."
			case "полугодие":
				return strconv.Itoa((x.Month()-1)/6+1) + " полугодие " + yr + " г."
			}
			return yr + " г."
		}
	}
	return x.DMY() + " - " + y.DMY()
}

// PeriodDates – _period_dates: даты стандартного периода варианта (русское имя в нижнем регистре) от даты сеанса d:
// (начало, конец) или false – вариант, границу которого не берёмся считать.
func PeriodDates(variant string, d Value) (*Date, *Date, bool) {
	dd, ok := d.(*Date)
	if !ok || py.Slice(dd.S, 0, 8) == "00010101" {
		return nil, nil, false
	}
	x := Pydt(dd)
	m := pdRel.FullMatch(variant)
	switch variant {
	case "сегодня", "вчера", "завтра":
		n := map[string]int{"сегодня": 0, "вчера": -1, "завтра": 1}[variant]
		y := Shift("день", x, n)
		return DateOf(Bound("день", y, false)), DateOf(Bound("день", y, true)), true
	}
	if m != nil {
		n := 1
		if g := m.Group(1); strings.HasPrefix(g, "эт") {
			n = 0
		} else if strings.HasPrefix(g, "прошл") {
			n = -1
		}
		y := Shift(m.Group(2), x, n)
		return DateOf(Bound(m.Group(2), y, false)), DateOf(Bound(m.Group(2), y, true)), true
	}
	if m := pdToDate.FullMatch(variant); m != nil {
		if u, ok := PeriodUnits.Get(m.Group(3)); ok {
			if m.Group(1) == "сначала" {
				return DateOf(Bound(u, x, false)), DateOf(Bound("день", x, true)), true
			}
			return DateOf(Bound("день", x, false)), DateOf(Bound(u, x, true)), true
		}
	}
	return nil, nil, false
}

var dateText = pyre.MustCompile(`\d{8}(?:\d{6})?`, 0)

// DateCtor – _date_ctor: Дата(Год, Месяц, День[, Час, Минута, Секунда]) и Дата(«ГГГГММДД[ччммсс]»), как у
// платформы: части вне календаря (год вне 1–3999) – исключение платформы (внутри Попытки – неизвестно); Дата(Дата) –
// та же дата; неизвестная или дробная часть, строка другого вида, другое число параметров – неизвестно.
func DateCtor(e Engine, v []Value) Value {
	var parts []Value
	switch {
	case len(v) == 1:
		x := v[0]
		if d, ok := x.(*Date); ok {
			return d
		}
		s, ok := x.(string)
		if !ok || dateText.FullMatch(s) == nil {
			return U
		}
		cut := func(a, b int) Value { return int64(atoiBig(py.Slice(s, a, b))) }
		parts = []Value{cut(0, 4), cut(4, 6), cut(6, 8), int64(0), int64(0), int64(0)}
		if py.Len(s) == 14 {
			parts[3], parts[4], parts[5] = cut(8, 10), cut(10, 12), cut(12, 14)
		}
	case len(v) >= 3 && len(v) <= 6:
		parts = make([]Value, 6)
		for i := range parts {
			parts[i] = int64(0)
			if i < len(v) && !(i >= 3 && v[i] == nil) {
				parts[i] = v[i]
			}
		}
		for _, p := range parts {
			if !Num(p) || !py.Eq(Plain(p), IntOf(p)) {
				return U
			}
		}
		for i, p := range parts {
			parts[i] = IntOf(p)
		}
	default:
		return U
	}
	var out Value
	err := py.Catch(func() {
		if y := parts[0]; py.Lt(y, int64(1)) || py.Gt(y, int64(3999)) {
			py.Throw("ValueError", py.Str(y))
		}
		ci := make([]int, 6)
		for i, p := range parts {
			n, ok := p.(int64)
			if !ok {
				py.Throw("OverflowError", "Python int too large to convert to C long")
			}
			ci[i] = cInt(n)
		}
		out = DateOf(NewPyDT(ci[0], ci[1], ci[2], ci[3], ci[4], ci[5]))
	})
	if err != nil {
		if err.Type != "ValueError" {
			panic(err)
		}
		if e.Tries() != 0 {
			return U
		}
		panic(&Raise{What: "Дата"})
	}
	return out
}

func atoiBig(s string) int {
	n, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	return int(n.Int64())
}

// PowFn – _pow: Pow(Основание, Показатель): целое в неотрицательной целой степени – точно, иначе – дробное;
// невещественный результат и переполнение – неизвестно.
func PowFn(v []Value) Value {
	if len(v) != 2 || !Num(v[0]) || !Num(v[1]) {
		return U
	}
	b, p := v[0], v[1]
	if IsIntV(b) && IsIntV(p) && Ge(p, int64(0)) {
		return Pow(b, p)
	}
	var r any
	err := py.Catch(func() { r = py.Pow(FloatOf(b), FloatOf(p)) })
	if err != nil {
		if err.Type != "OverflowError" && err.Type != "ZeroDivisionError" {
			panic(err)
		}
		return U
	}
	if f, ok := r.(float64); ok && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return Norm(f)
	}
	return U
}
