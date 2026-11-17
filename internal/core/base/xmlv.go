// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// xmlvEnumValue – re.sub(r"(?i)\.EnumValue\.", ".", s) значения DesignTimeRef.
var xmlvEnumValue = pyre.MustCompile(`(?i)\.EnumValue\.`, 0)

// digitsOnly – re.sub(r"\D", "", s): только десятичные цифры (любого письма, как \d Python).
func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if py.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// dateDigits – Date(d[:14].ljust(14, "0")) | ok = false – цифр нет.
func dateDigits(s string) (*Date, bool) {
	d := py.Slice(digitsOnly(s), 0, 14)
	if d == "" {
		return nil, false
	}
	if n := py.Len(d); n < 14 {
		d += strings.Repeat("0", 14-n)
	}
	return &Date{d}, true
}

func elText(el *etree.Element, path string) (string, bool) { return el.FindText(path) }

// XmlValue – _xml_value: значение в настройках компоновки Form.xml (левое/правое значение отбора, значение
// параметра оформления); el nil – Неопределено.
func (rt *Rt) XmlValue(el *etree.Element) Value {
	if el == nil {
		return nil
	}
	xt, _ := el.Get(Xsi)
	parts := strings.Split(xt, ":")
	t, s := parts[len(parts)-1], py.Strip(el.Text)
	switch t {
	case "Field":
		return &DcsField{s}
	case "boolean":
		return s == "true"
	case "decimal":
		var out Value
		if err := py.Catch(func() { out = Norm(py.ParseFloat(s)) }); err != nil {
			if err.Type != "ValueError" {
				panic(err)
			}
			return U
		}
		return out
	case "string":
		return s
	case "dateTime":
		if d, ok := dateDigits(s); ok {
			return d
		}
		return U
	case "DesignTimeValue":
		return Predefined(s)
	case "DesignTimeRef":
		// значение, выбранное в конфигураторе (список выбора поля): «Enum.Имя.EnumValue.Значение»,
		// «Catalog.Имя.Предопределенный», «....EmptyRef»
		return Predefined(xmlvEnumValue.Sub(".", s, 0))
	case "LocalStringType":
		type key struct {
			s  string
			ok bool
		}
		items := py.NewDict[key, string]()
		for _, i := range el.FindAll("{*}item") {
			l, ok := i.FindText("{*}lang")
			c, _ := i.FindText("{*}content")
			items.Set(key{l, ok}, c)
		}
		if v, ok := items.Get(key{"ru", true}); ok {
			return v
		}
		if items.Len() > 0 {
			return items.Values()[0]
		}
		return ""
	case "Color", "Font":
		kind := "шрифт"
		if t == "Color" {
			kind = "цвет"
		}
		ref, _ := el.Get("ref")
		if s != "" {
			ref = s
		}
		return &Opaque{kind, ref}
	case "ValueListType":
		var items []Value
		for _, v := range el.FindAll("{*}item/{*}value") {
			items = append(items, rt.VlItem(rt.XmlValue(v), ""))
		}
		return rt.Plist("vl", items, false, false)
	case "StandardPeriod":
		date := func(tag string) *Date {
			t, _ := el.FindText("{*}" + tag)
			if d, ok := dateDigits(t); ok {
				return d
			}
			return EmptyDate
		}
		v := py.Strip(el.FindTextOr("{*}variant", "Custom"))
		return rt.Period(v, date("startDate"), date("endDate"))
	case "StandardBeginningDate":
		v := py.Strip(el.FindTextOr("{*}variant", "Custom"))
		t, _ := el.FindText("{*}date")
		d, ok := dateDigits(t)
		if !ok {
			d = EmptyDate
		}
		return rt.Bdate(v, d)
	}
	return U
}

// XmlFilter – узел отбора Form.xml: элемент сравнения (Grp = false: Use, Left, Cmp, Right) или группа (Grp: Use,
// GroupType, Items).
type XmlFilter struct {
	Grp       bool
	Use       bool
	Left      Value
	Cmp       string
	Right     Value
	GroupType string
	Items     []XmlFilter
}

func findNot(el *etree.Element, path, v string) bool {
	t, ok := el.FindText(path)
	return !ok || t != v
}

// XmlFilters – _xml_filter: элементы отбора Form.xml → [("cmp", use, левое, вид, правое) | ("grp", use, тип,
// [узлы])].
func (rt *Rt) XmlFilters(el *etree.Element) []XmlFilter {
	var out []XmlFilter
	if el == nil {
		return out
	}
	for _, it := range el.FindAll("{*}item") {
		use := findNot(it, "{*}use", "false")
		if xt, _ := it.Get(Xsi); strings.HasSuffix(xt, "FilterItemGroup") {
			g := py.Lower(it.FindTextOr("{*}groupType", "AndGroup"))
			out = append(out, XmlFilter{Grp: true, Use: use, GroupType: Get(Grp, g, "and"), Items: rt.XmlFilters(it)})
		} else {
			left := rt.XmlValue(it.Find("{*}left"))
			cmp := Get(Cmp, py.Lower(it.FindTextOr("{*}comparisonType", "Equal")), "equal")
			right := rt.XmlValue(it.Find("{*}right"))
			out = append(out, XmlFilter{Use: use, Left: left, Cmp: cmp, Right: right})
		}
	}
	return out
}

// CaXmlField – поле элемента условного оформления Form.xml.
type CaXmlField struct {
	Name string
	Use  bool
}

// CaXmlParam – параметр оформления Form.xml.
type CaXmlParam struct {
	Name  string
	Value Value
	Use   bool
}

// CaXmlItem – элемент условного оформления Form.xml ({"use", "fields", "filter", "params"} Python).
type CaXmlItem struct {
	Use    bool
	Fields []CaXmlField
	Filter []XmlFilter
	Params []CaXmlParam
}

// CaXml – _ca_xml: условное оформление из Form.xml (Attributes/ConditionalAppearance).
func (rt *Rt) CaXml(root *etree.Element) []CaXmlItem {
	ca := root.Find(F + "Attributes/" + F + "ConditionalAppearance")
	var out []CaXmlItem
	if ca == nil {
		return out
	}
	for _, it := range ca.FindAll("{*}item") {
		x := CaXmlItem{Use: findNot(it, "{*}use", "false")}
		for _, f := range it.FindAll("{*}selection/{*}item") {
			x.Fields = append(x.Fields, CaXmlField{f.FindTextOr("{*}field", ""), findNot(f, "{*}use", "false")})
		}
		x.Filter = rt.XmlFilters(it.Find("{*}filter"))
		for _, pi := range it.FindAll("{*}appearance/{*}item") {
			name := pi.FindTextOr("{*}parameter", "")
			v := rt.XmlValue(pi.Find("{*}value"))
			x.Params = append(x.Params, CaXmlParam{name, v, findNot(pi, "{*}use", "false")})
		}
		out = append(out, x)
	}
	return out
}

// CaFromXml – _ca_from_xml: элемент условного оформления Form.xml → объект платформы (свой на каждое исполнение).
func (rt *Rt) CaFromXml(x CaXmlItem) *Coll {
	item := rt.CaItem(true)
	d := item.B.P()
	e, _ := d.Get("использование")
	d.Set("использование", Entry{e.Name, x.Use, false})
	fields := PropC(PropC(item, "поля", nil), "элементы", nil).B.L()
	for _, f := range x.Fields {
		fields.Append(rt.CaField(f.Name, f.Use, true))
	}
	var build func(nodes []XmlFilter, coll *Coll)
	build = func(nodes []XmlFilter, coll *Coll) {
		for _, n := range nodes {
			if n.Grp {
				grp := rt.FilterGroup(n.Use, n.GroupType, true, "элементы")
				build(n.Items, PropC(grp, "элементы", nil))
				coll.B.L().Append(grp)
			} else {
				coll.B.L().Append(rt.FilterItem(n.Use, n.Left, n.Cmp, n.Right, true, "элементы"))
			}
		}
	}
	build(x.Filter, PropC(PropC(item, "отбор", nil), "элементы", nil))
	for _, p := range x.Params {
		rt.SetParam(PropC(item, "оформление", nil).B, p.Name, p.Value, p.Use)
	}
	return item
}
