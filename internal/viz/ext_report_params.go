// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Параметры отчёта для панели 1Yes и опции, от которых зависит лист (только Go, base.Ext; список – conform/EXT.md):
// ответ want: "request" у /api/flow/compose – params (О10, 06-report-scenario.md) и строки fo: запроса данных (О7).
package viz

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// rrParams – параметры отчёта name для панели (О10): параметры данных схемы, которые пользователь видит на листе (не
// «ограничение использования», без выражения, не стандартный период – он отдельно, не «недоступно» в варианте), и
// элементы отбора варианта по умолчанию верхнего уровня, которые он видит (не «недоступно»); персональные – нет (И9).
// Элемент: {name, title, type: bool|num|str|date|enum|ref, value? – как в варианте (иначе в схеме): да/нет, число,
// строка, представление доступного значения или значения перечисления; choices? – доступные значения схемы или
// значения перечисления (представлениями), у ссылки на один справочник – «list:<Справочник>»; use? – используется ли
// по умолчанию (у параметра «Всегда» – нет)}. Второе значение – справочники строк list: по порядку.
func rrParams(repo *source.Repo, name string) ([]any, []string) {
	xml, _, err := repo.ObjectXML("Report", name)
	throwErr(err)
	schema, err := dcs.Load(repo, "Report", name, xml)
	throwErr(err)
	out := []any{}
	var cats []string
	if schema == nil {
		return out, cats
	}
	var st *base.Setting
	if v := schema.Variant(nil); v != nil && v.Settings != nil {
		st = dcs.ParseSettings(v.Settings, schema)
	}
	inVariant := map[string]*base.Setting{}
	if st != nil {
		for _, p := range st.Params {
			inVariant[py.Lower(p.Name)] = p
		}
	}
	addCat := func(c string) {
		for _, x := range cats {
			if x == c {
				return
			}
		}
		cats = append(cats, c)
	}
	for _, p := range schema.Params.Values() {
		if p.Restricted || p.Expr != "" || len(p.Types) == 1 && p.Types[0] == "v8:StandardPeriod" ||
			meta.PersonalTypes(p.Types) {
			continue
		}
		vp := inVariant[py.Lower(p.Name)]
		if vp != nil && vp.View == "inaccessible" {
			continue
		}
		val := p.Value
		if vp != nil && vp.Value != nil {
			val = vp.Value
		}
		r := rrParam(repo, p.Name, orStr(p.Title, source.Humanize(p.Name)), p.Types, p.Avail, val, addCat)
		if !p.Always {
			r.Set("use", vp != nil && vp.Use)
		}
		out = append(out, r)
	}
	if st != nil && st.Filter != nil {
		for _, it := range st.Filter.Items {
			if it.Kind != "fitem" || it.View == "inaccessible" || it.Left == "" || meta.PersonalTypes(it.Types) {
				continue
			}
			r := rrParam(repo, it.Left, orStr(it.Pres, orStr(it.Title, source.Humanize(it.Left))), it.Types, it.Avail,
				it.Right, addCat)
			r.Set("use", it.Use)
			out = append(out, r)
		}
	}
	return out, cats
}

// rrParam – элемент params: вид и выбор по типам, значение value (XML варианта или схемы) – для панели.
func rrParam(repo *source.Repo, name, title string, types []string, avail []base.AvailValue, value *etree.Element,
	cat func(string)) D {
	ts := []string{}
	for _, t := range types {
		switch {
		case t == "":
		case strings.HasPrefix(t, "xs:") || strings.HasPrefix(t, "v8:"):
			ts = append(ts, t)
		default:
			ts = append(ts, rrRefType(t)) // ссылка – без пространства имён схемы
		}
	}
	kind := "str"
	if len(ts) > 0 {
		kind = meta.TypeKind(ts)
	}
	r := newD("name", name, "title", title, "type", kind)
	text, has := rrXMLText(value)
	switch {
	case len(avail) > 0:
		ch := []any{}
		for _, a := range avail {
			p, _ := a.Pres.(string)
			if p == "" && a.V != nil {
				p = py.Strip(a.V.Text)
			}
			ch = append(ch, p)
			if has && a.V != nil && py.Strip(a.V.Text) == text {
				r.Set("value", p)
			}
		}
		r.Set("choices", ch)
	case kind == "enum" && len(ts) == 1:
		_, en, _ := strings.Cut(ts[0], ".")
		var vals [][2]string
		_ = catchAll(func() { vals = enumChoices(repo, en) })
		ch := []any{}
		for _, v := range vals {
			p := orStr(v[1], source.Humanize(v[0]))
			ch = append(ch, p)
			if has && (py.Lower(v[0]) == py.Lower(rrLast(text)) || py.Lower(p) == py.Lower(text)) {
				r.Set("value", p)
			}
		}
		r.Set("choices", ch)
	case kind == "ref":
		var one []string
		for _, t := range ts {
			head, cn, ok := strings.Cut(t, ".")
			if !ok || head != "CatalogRef" && head != "ChartOfCharacteristicTypesRef" {
				one = nil
				break
			}
			c := "Справочник." + cn
			if head != "CatalogRef" {
				c = "ПланВидовХарактеристик." + cn
			}
			if len(one) == 0 || one[0] != c {
				one = append(one, c)
			}
		}
		if len(one) == 1 {
			r.Set("choices", "list:"+one[0])
			cat(one[0])
		}
	case kind == "bool" && has:
		r.Set("value", text == "true")
	case kind == "num" && has:
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			r.Set("value", n)
		} else if f, err := strconv.ParseFloat(text, 64); err == nil {
			r.Set("value", f)
		}
	case (kind == "str" || kind == "date") && has:
		r.Set("value", text)
	}
	return r
}

// rrXMLText – текст значения XML (dcscor:value, right); пусто, xsi:nil, нет – ok=false.
func rrXMLText(el *etree.Element) (string, bool) {
	if el == nil {
		return "", false
	}
	if v, ok := el.Get("{http://www.w3.org/2001/XMLSchema-instance}nil"); ok && v == "true" {
		return "", false
	}
	t := py.Strip(el.Text)
	return t, t != ""
}

// rrLast – последняя часть имени через точку («Перечисление.Вид.Значение» → «Значение»).
func rrLast(s string) string {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// rrCatTitle – название справочника «Справочник.Имя» (синоним; нет – имя словами).
func rrCatTitle(repo *source.Repo, cat string) string {
	ru, n, _ := strings.Cut(cat, ".")
	if en := rrKinds[ru]; en != "" {
		if m := dcs.MetaReader(repo).Of(en, n); m != nil && m.Synonym != "" {
			return m.Synonym
		}
	}
	return source.Humanize(n)
}

// rrOptions – опции, от которых зависит лист отчёта (О7): прочитанные кодом отчёта при «Сформировать» (read) и
// развилки ленты по опции (reads «FunctionalOption.Имя»), – именами конфигурации, без повторов; опции, которой в
// конфигурации нет, – нет.
func rrOptions(repo *source.Repo, diagram any, read []string) []string {
	names := map[string]string{}
	for _, n := range meta.OptionNames(repo) {
		names[py.Lower(n)] = n
	}
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if p, ok := names[py.Lower(n)]; ok && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, n := range read {
		add(n)
	}
	for _, st := range jlist(orList(jget(diagram, "steps"))) {
		for _, f := range jlist(orList(jget(st, "forks"))) {
			for _, r := range jlist(orList(jget(f, "reads"))) {
				if s, ok := strings.CutPrefix(pyStr(r), "FunctionalOption."); ok {
					add(s)
				}
			}
		}
	}
	return out
}
