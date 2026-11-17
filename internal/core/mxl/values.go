// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/mxl.py
package mxl

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

func init() { base.MxlValueText = ValueText }

// ---------- значения параметров ----------

// Unknown – значение, которое исполнитель не вычислил (данные базы): в ячейке – примерное.
type Unknown struct{ _ byte }

func (*Unknown) String() string { return "?" }

// UNKNOWN – единственное неизвестное значение mxl (не base.U: его исполнитель переводит в это при снимке).
var UNKNOWN = &Unknown{}

var fmtOptRe = pyre.MustCompile(`([A-ZА-ЯЁ]+)\s*=\s*('[^']*'|"[^"]*"|[^;]*)`, pyre.I)

// fmtOpts – _fmt_opts: {КЛЮЧ: значение без пробелов и кавычек по краям}.
func fmtOpts(f string) *py.Dict[string, string] {
	o := py.NewDict[string, string]()
	for _, g := range fmtOptRe.FindAllGroups(f) {
		o.Set(py.Upper(g[0]), strings.Trim(py.Strip(g[1]), `'"`))
	}
	return o
}

func optGet(o *py.Dict[string, string], k, def string) string {
	if v, ok := o.Get(k); ok {
		return v
	}
	return def
}

var months = strings.Fields("января февраля марта апреля мая июня июля августа сентября октября ноября декабря")

func pad2(n int) string { return fmt.Sprintf("%02d", n) }

// dmy – d.strftime("%d.%m.%Y") (год – по платформе, dcsresult.StrfYear).
func dmy(d base.PyDT) string {
	return pad2(d.Day()) + "." + pad2(d.Month()) + "." + dcsresult.StrfYear(d.Year())
}

func hms(d base.PyDT) string {
	return strconv.Itoa(d.Hour()) + ":" + pad2(d.Minute()) + ":" + pad2(d.Second())
}

// FmtDate – fmt_date: дата по форматной строке 1С: ДФ=dd.MM.yyyy (подмножество), ДЛФ=Д / ДД / ДВ / В / ДДВ; без
// формата – как у платформы «ДД.ММ.ГГГГ Ч:мм:сс» (время 0:00:00 – без времени).
func FmtDate(d base.PyDT, f string) string {
	o := fmtOpts(f)
	if o.Has("ДЛФ") || o.Has("DLF") {
		v, _ := o.Get("ДЛФ")
		if v == "" {
			v, _ = o.Get("DLF")
		}
		switch py.Upper(v) {
		case "ДД", "DD":
			return fmt.Sprintf("%d %s %d г.", d.Day(), months[d.Month()-1], d.Year())
		case "В", "T":
			// strftime("%H:%M:%S").lstrip("0"): у полуночного часа остаётся «:мм:сс» (PYBUGS.md)
			if s := strings.TrimLeft(pad2(d.Hour())+":"+pad2(d.Minute())+":"+pad2(d.Second()), "0"); s != "" {
				return s
			}
			return "0:00:00"
		case "ДВ", "DT":
			return dmy(d) + " " + hms(d)
		case "ДДВ", "DDT":
			return fmt.Sprintf("%d %s %d г. ", d.Day(), months[d.Month()-1], d.Year()) + hms(d)
		}
		return dmy(d)
	}
	pat, _ := o.Get("ДФ")
	if pat == "" {
		pat, _ = o.Get("DF")
	}
	if pat != "" {
		out := pat
		for _, r := range [][2]string{{"yyyy", fmt.Sprintf("%04d", d.Year())}, {"гггг", fmt.Sprintf("%04d", d.Year())},
			{"yy", pad2(d.Year() % 100)}, {"MMMM", months[d.Month()-1]}, {"MM", pad2(d.Month())}, {"dd", pad2(d.Day())},
			{"HH", pad2(d.Hour())}, {"mm", pad2(d.Minute())}, {"ss", pad2(d.Second())}} {
			out = strings.ReplaceAll(out, r[0], r[1])
		}
		return out
	}
	if d.Hour() == 0 && d.Minute() == 0 && d.Second() == 0 {
		return dmy(d)
	}
	return dmy(d) + " " + hms(d)
}

// isNum – isinstance(v, (int, float)) и не bool (с источником – тоже).
func isNum(v base.Value) bool {
	switch base.Plain(v).(type) {
	case int64, *big.Int, float64:
		return true
	}
	return false
}

// ValueText – value_text: значение параметра (снимок исполнителя: строка, число, булево, дата, nil) → текст ячейки по
// формату ячейки.
func ValueText(v base.Value, f string) string {
	switch x := base.Plain(v).(type) {
	case nil:
		return ""
	case bool:
		o := fmtOpts(f)
		if x {
			return optGet(o, "БИ", optGet(o, "BT", "Да"))
		}
		return optGet(o, "БЛ", optGet(o, "BF", "Нет"))
	case int64, *big.Int, float64:
		if f != "" {
			return dcsresult.FmtNumber(x, f)
		}
		return plainNumber(x)
	case base.PyDT:
		return FmtDate(x, f)
	}
	return pyStr(v)
}

// plainNumber – _plain_number: число без формата, как у платформы: группы разрядов, дробная часть – сколько есть.
func plainNumber(x base.Value) string {
	if fl, ok := x.(float64); ok {
		if !py.IsInteger(fl) {
			if math.IsInf(fl, 0) || math.IsNaN(fl) {
				py.Throw("IndexError", "list index out of range") // f"{inf:.6f}" – без точки
			}
			s := strings.TrimRight(strconv.FormatFloat(fl, 'f', 6, 64), "0")
			_, frac, _ := strings.Cut(s, ".")
			return dcsresult.FmtNumber(fl, "ЧДЦ="+strconv.Itoa(len(frac)))
		}
		return dcsresult.FmtNumber(py.ToInt(fl), "ЧДЦ=0")
	}
	py.ToFloat(x) // float(x): OverflowError у большого int
	return dcsresult.FmtNumber(x, "ЧДЦ=0")
}

// SampleText – sample_text: примерное значение параметра, который исполнитель не вычислил: по формату ячейки – число
// или дата, иначе заглушка – название параметра словами в угловых скобках (<Номер>).
func SampleText(name, f string, n int) string {
	o := fmtOpts(f)
	for _, k := range []string{"ЧДЦ", "NFD", "ЧЦ", "ND", "ЧГ", "NG"} {
		if o.Has(k) {
			return dcsresult.FmtNumber(dcsresult.Number(name, int64(n), f), f)
		}
	}
	for _, k := range []string{"ДФ", "DF", "ДЛФ", "DLF"} {
		if o.Has(k) {
			d := base.NewPyDT(2026, 1, 1, 0, 0, 0).AddDays(int(dcsresult.H(name, strconv.Itoa(n)) % 28))
			return FmtDate(d, f)
		}
	}
	if name == "" {
		return ""
	}
	return "<" + source.Humanize(name) + ">"
}

// ---------- значения Python: str, bool ----------

// truthy – bool(v) Python.
func truthy(v base.Value) bool {
	switch x := base.Plain(v).(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int64, *big.Int, float64:
		return !py.IsZero(x)
	case base.Tuple:
		return len(x) > 0
	case []base.Value:
		return len(x) > 0
	case []base.NV:
		return len(x) > 0
	}
	return true
}

// pyStr – str(v) значения снимка.
func pyStr(v base.Value) string {
	switch x := base.Plain(v).(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool, int64, *big.Int, float64:
		return py.Str(x)
	case base.PyDT:
		return dmyISO(x)
	case base.Tuple:
		return reprSeq("(", x, ")", len(x) == 1)
	case []base.Value:
		return reprSeq("[", x, "]", false)
	case fmt.Stringer:
		return x.String()
	}
	return fmt.Sprint(v)
}

// dmyISO – str(datetime): «ГГГГ-ММ-ДД ЧЧ:ММ:СС».
func dmyISO(d base.PyDT) string {
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", d.Year(), d.Month(), d.Day(), d.Hour(), d.Minute(), d.Second())
}

func pyRepr(v base.Value) string {
	if s, ok := base.Plain(v).(string); ok {
		return py.ReprStr(s)
	}
	return pyStr(v)
}

func reprSeq(open string, xs []base.Value, close string, one bool) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = pyRepr(x)
	}
	s := open + strings.Join(parts, ", ")
	if one {
		s += ","
	}
	return s + close
}

// cut – s.partition(sep), если sep есть.
func cut(s, sep string) (string, string, bool) { return strings.Cut(s, sep) }
