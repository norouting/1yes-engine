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
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- Формат (русская локализация платформы) ----------

var fmtParamRe = pyre.MustCompile(`\s*([^\W\d_]+)\s*=\s*('[^']*'|"[^"]*"|[^;]*)\s*(?:;|$)`, 0)

// fmtParams – _fmt_params: форматная строка 1С («ЧДЦ=2; ЧГ=0», значение – и в кавычках) → {параметр по-русски в
// нижнем регистре: значение} (порядок – первого появления); не разобрать – ok = false.
func fmtParams(f string) (*py.Dict[string, string], bool) {
	out := py.NewDict[string, string]()
	for _, m := range fmtParamRe.FindIter(f) {
		v := py.Strip(m.Group(2))
		k := py.Lower(m.Group(1))
		if ru, ok := FmtEn.Get(k); ok {
			k = ru
		}
		if (v == "" || v[0] == '\'' || v[0] == '"') && py.Len(v) > 1 {
			v = py.Slice(v, 1, py.Len(v)-1)
		}
		out.Set(k, v)
	}
	rest, _ := fmtParamRe.SubFunc(f, func(*pyre.Match) string { return "" }, 0)
	if strings.Trim(rest, " ;") != "" {
		return nil, false
	}
	return out, true
}

// dec – десятичное число decimal.Decimal: знак, коэффициент (модуль) и показатель; special – бесконечность ('F') или
// NaN ('n'), коэффициента у них нет.
type dec struct {
	neg     bool
	coef    *big.Int
	exp     int
	special byte
}

var bigTen = big.NewInt(10)

func pow10(n int) *big.Int { return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil) }

// decOf – Decimal(repr(float(x))) у float, Decimal(int(x)) у целого.
func decOf(x Value) (dec, bool) {
	switch y := Plain(x).(type) {
	case float64:
		if math.IsInf(y, 0) {
			return dec{neg: y < 0, special: 'F'}, true
		}
		if math.IsNaN(y) {
			return dec{special: 'n'}, true
		}
		s := py.FloatRepr(y)
		d := dec{neg: strings.HasPrefix(s, "-")}
		s = strings.TrimPrefix(s, "-")
		mant, e, _ := strings.Cut(s, "e")
		if e != "" {
			n, _ := py.ParseInt(e)
			d.exp = int(n.Int64())
		}
		whole, frac, _ := strings.Cut(mant, ".")
		d.exp -= len(frac)
		d.coef, _ = new(big.Int).SetString(whole+frac, 10)
		return d, true
	case int64:
		return dec{neg: y < 0, coef: new(big.Int).Abs(big.NewInt(y))}, true
	case *big.Int:
		return dec{neg: y.Sign() < 0, coef: new(big.Int).Abs(y)}, true
	case bool:
		if y {
			return dec{coef: big.NewInt(1)}, true
		}
		return dec{coef: new(big.Int)}, true
	}
	return dec{}, false
}

func (d dec) zero() bool { return d.special == 0 && d.coef.Sign() == 0 }

// normalize – d.normalize(): без хвостовых нулей коэффициента (ноль – показатель 0); digits – число цифр.
func (d dec) normalize() (dec, int) {
	if d.zero() {
		return dec{neg: d.neg, coef: new(big.Int), exp: 0}, 1
	}
	c, e := new(big.Int).Set(d.coef), d.exp
	r := new(big.Int)
	for {
		q, m := new(big.Int).QuoRem(c, bigTen, r)
		if m.Sign() != 0 {
			break
		}
		c, e = q, e+1
	}
	return dec{neg: d.neg, coef: c, exp: e}, len(c.String())
}

// integral – d == d.to_integral_value().
func (d dec) integral() bool {
	if d.exp >= 0 || d.zero() {
		return true
	}
	if -d.exp > len(d.coef.String()) {
		return false
	}
	return new(big.Int).Rem(d.coef, pow10(-d.exp)).Sign() == 0
}

// quantize – d.quantize(Decimal(1).scaleb(-fd), ROUND_HALF_UP): больше 28 цифр – InvalidOperation, как decimal.
func (d dec) quantize(fd int) dec {
	if fd > decMaxJump || fd < -decMaxJump {
		py.Throw("InvalidOperation", "[<class 'decimal.InvalidOperation'>]") // Decimal(1).scaleb(-fd)
	}
	if -fd > 999999 {
		py.Throw("Overflow", "[<class 'decimal.Overflow'>]")
	}
	target := max(-fd, -1000026) // Decimal(1).scaleb(-fd) ниже Etiny – 0E-1000026
	c := new(big.Int).Set(d.coef)
	switch {
	case d.exp > target:
		if d.exp-target > 64 && !d.zero() {
			py.Throw("InvalidOperation", "[<class 'decimal.InvalidOperation'>]")
		}
		c.Mul(c, pow10(d.exp-target))
	case d.exp < target:
		k := target - d.exp
		if k > len(c.String())+1 {
			c.SetInt64(0)
		} else {
			p := pow10(k)
			q, r := new(big.Int).QuoRem(c, p, new(big.Int))
			if new(big.Int).Mul(r, big.NewInt(2)).Cmp(p) >= 0 {
				q.Add(q, big.NewInt(1))
			}
			c = q
		}
	}
	if c.Sign() != 0 && len(c.String()) > 28 {
		py.Throw("InvalidOperation", "[<class 'decimal.InvalidOperation'>]")
	}
	return dec{neg: d.neg, coef: c, exp: target}
}

// fixed – f"{abs(d):f}".
func (d dec) fixed() string {
	s := d.coef.String()
	if d.exp >= 0 {
		if d.zero() {
			return "0"
		}
		return s + strings.Repeat("0", d.exp)
	}
	k := -d.exp
	if len(s) > k {
		return s[:len(s)-k] + "." + s[len(s)-k:]
	}
	return "0." + strings.Repeat("0", k-len(s)) + s
}

// decMaxJump – предел сдвига scaleb контекста decimal по умолчанию: 2·(Emax + prec); дальше – InvalidOperation.
const decMaxJump = 2 * (999999 + 28)

// pyIntStr – int(s) Python у параметра формата: не число – ok = false (ValueError); за пределами ±2^40 – насыщение
// (дальше сдвиг decimal всё равно невозможен).
func pyIntStr(s string) (int, bool) {
	n, err := py.ParseInt(s)
	if err != nil {
		return 0, false
	}
	if !n.IsInt64() || n.Int64() > 1<<40 || n.Int64() < -(1<<40) {
		if n.Sign() < 0 {
			return -(1 << 40), true
		}
		return 1 << 40, true
	}
	return int(n.Int64()), true
}

// Format – _format: Формат(Значение, ФорматнаяСтрока) – русская локализация. Число: ЧДЦ (знаков дробной части,
// округление – от нуля), ЧС (сдвиг разрядов), ЧРД (разделитель дробной части, «,»), ЧРГ (разделитель групп –
// неразрывный пробел), ЧГ («0» или пусто – без групп, иначе по три), ЧН (представление нуля; без него ноль – пустая
// строка), ЧЦ (всего знаков – пока число помещается) и ЧВН с ним (ведущие нули); без ЧДЦ дробная часть – сколько есть.
// Булево: БЛ / БИ («Нет» / «Да»). Строка формата неизвестна, в ней ЧО, ЧФ, язык не русский, пустое ЧН, другие типы
// значения – неизвестно.
func Format(v []Value) Value {
	var x Value = U
	if len(v) > 0 {
		x = v[0]
	}
	var f Value = ""
	if len(v) > 1 && v[1] != nil {
		f = v[1]
	}
	fs, ok := f.(string)
	if !ok {
		return U
	}
	p, ok := fmtParams(fs)
	if !ok {
		return U
	}
	get := func(k, def string) string {
		if s, ok := p.Get(k); ok {
			return s
		}
		return def
	}
	if l := strings.ReplaceAll(py.Lower(get("л", "ru")), "-", "_"); l != "ru" && l != "ru_ru" {
		return U
	}
	if dt, ok := x.(*Date); ok && Ext {
		if got, ok := extFormatDate(dt, p); ok {
			return got // (base.Ext) формат даты: ext_format_date.go
		}
		return U
	}
	if b, ok := x.(bool); ok {
		if b {
			return get("би", "Да")
		}
		return get("бл", "Нет")
	}
	if !Num(x) {
		return U
	}
	for _, k := range p.Keys() {
		switch k {
		case "чц", "чдц", "чс", "чрд", "чрг", "чн", "чвн", "чг", "л":
		default:
			return U
		}
	}
	d, ok := decOf(x)
	if !ok {
		return U
	}
	if s := get("чс", ""); py.Strip(s) != "" {
		n, ok := pyIntStr(s)
		if !ok {
			return U
		}
		if n > decMaxJump || n < -decMaxJump {
			return U // scaleb – InvalidOperation (перехвачено: неизвестно)
		}
		if d.special == 0 {
			var ok bool
			if d, ok = d.scaled(-n); !ok {
				return U // переполнение – Overflow (перехвачено)
			}
		}
	}
	var fd, nd *int
	if s := get("чдц", ""); py.Strip(s) != "" {
		n, ok := pyIntStr(s)
		if !ok {
			return U
		}
		fd = &n
	}
	if s := get("чц", ""); py.Strip(s) != "" {
		n, ok := pyIntStr(s)
		if !ok {
			return U
		}
		nd = &n
	}
	if d.zero() {
		zn, has := p.Get("чн")
		switch {
		case zn != "":
			return zn
		case !has:
			return ""
		}
		return U
	}
	if d.special != 0 {
		return formatSpecial(d, p, fd, nd)
	}
	if fd == nil {
		norm, digits := d.normalize()
		if !d.integral() && (nd != nil || digits > 15) {
			return U // дробная часть без ЧДЦ при ЧЦ; длиннее точности числа с плавающей точкой – неизвестно
		}
		n := max(0, -norm.exp)
		fd = &n
	}
	q := d.quantize(*fd)
	if q.zero() {
		return U // округлилось до нуля: ЧН или нули – не проверено
	}
	whole, frac, _ := strings.Cut(q.fixed(), ".")
	_, lz := p.Get("чвн")
	if nd != nil {
		w := strings.TrimLeft(whole, "0")
		if w == "" {
			w = "0"
		}
		if len(w) > *nd-*fd {
			return U // не помещается в ЧЦ
		}
		if lz && len(whole) < *nd-*fd {
			whole = strings.Repeat("0", *nd-*fd-len(whole)) + whole
		}
	} else if lz {
		return U
	}
	g := strings.ReplaceAll(get("чг", "3,0"), " ", "")
	if g != "" && g != "0" && g != "3" && g != "3,0" {
		return U
	}
	if g != "" && g != "0" {
		sep := get("чрг", " ")
		head := len(whole) % 3
		if head == 0 {
			head = 3
		}
		parts := []string{whole[:min(head, len(whole))]}
		for i := head; i < len(whole); i += 3 {
			parts = append(parts, whole[i:min(i+3, len(whole))])
		}
		whole = strings.Join(parts, sep)
	}
	out := whole
	if frac != "" {
		out += get("чрд", ",") + frac
	}
	if q.neg {
		out = "-" + out
	}
	return out
}

// formatSpecial – _format у бесконечности и NaN, как decimal Python: без ЧДЦ показатель – строка ('F', 'n') и унарный
// минус над ней – TypeError (у NaN при ЧЦ – раньше неизвестно); с ЧДЦ бесконечность – InvalidOperation квантования,
// NaN доходит до сравнения с нулём – InvalidOperation (если раньше не вышло неизвестно).
func formatSpecial(d dec, p *py.Dict[string, string], fd, nd *int) Value {
	if fd == nil {
		if d.special == 'n' && nd != nil {
			return U
		}
		py.Throw("TypeError", "bad operand type for unary -: 'str'")
	}
	if d.special == 'F' {
		py.Throw("InvalidOperation", "[<class 'decimal.InvalidOperation'>]")
	}
	_, lz := p.Get("чвн")
	if nd != nil {
		if 3 > *nd-*fd {
			return U
		}
	} else if lz {
		return U
	}
	g := "3,0"
	if s, ok := p.Get("чг"); ok {
		g = s
	}
	if g = strings.ReplaceAll(g, " ", ""); g != "" && g != "0" && g != "3" && g != "3,0" {
		return U
	}
	py.Throw("InvalidOperation", "[<class 'decimal.InvalidOperation'>]")
	return nil
}

// scaled – d.scaleb(n) в контексте по умолчанию (prec 28, Emax 999999, Etiny -1000026, ROUND_HALF_EVEN): больше 28
// цифр – округление, ниже Etiny – округление до Etiny (может стать нулём); переполнение – ok = false (Overflow).
func (d dec) scaled(n int) (dec, bool) {
	r := dec{neg: d.neg, coef: new(big.Int).Set(d.coef), exp: d.exp + n}
	if r.coef.Sign() == 0 {
		r.exp = min(max(r.exp, -1000026), 999999)
		return r, true
	}
	if k := len(r.coef.String()) - 28; k > 0 {
		r = r.roundEven(r.exp + k)
	}
	if r.exp < -1000026 {
		r = r.roundEven(-1000026)
	}
	if r.coef.Sign() != 0 && r.exp+len(r.coef.String())-1 > 999999 {
		return r, false
	}
	return r, true
}

// roundEven – коэффициент к показателю exp (больше текущего) с округлением половины к чётному.
func (d dec) roundEven(exp int) dec {
	k := exp - d.exp
	if k <= 0 {
		return d
	}
	if k > len(d.coef.String())+1 {
		return dec{neg: d.neg, coef: new(big.Int), exp: exp}
	}
	p := pow10(k)
	q, r := new(big.Int).QuoRem(d.coef, p, new(big.Int))
	switch c := new(big.Int).Mul(r, big.NewInt(2)).Cmp(p); {
	case c > 0, c == 0 && q.Bit(0) == 1:
		q.Add(q, big.NewInt(1))
	}
	if len(q.String()) > 28 { // перенос разряда: ещё раз
		return dec{neg: d.neg, coef: q, exp: exp}.roundEven(exp + 1)
	}
	return dec{neg: d.neg, coef: q, exp: exp}
}
