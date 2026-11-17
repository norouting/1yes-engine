// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Лист компоновки сверх оракула (только Go, base.Ext; список – conform/EXT.md): «Рассчитывать по» ресурса, условное
// оформление «Текст», ноль без ЧН, поля группировки по папкам выбора настроек, параметры схемы «Всегда». Сверено с
// листом 1С отладочного отчёта (testdata/ext/compose/erp26-fact-cost).
package dcsresult

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// extZero – ноль, формат которого не задаёт ЧН: 1С выводит пустую ячейку (у порта – «0,00»).
func extZero(v base.Value, f string) bool {
	if !py.IsZero(base.Plain(v)) {
		return false
	}
	o := fmtOpts(f)
	return !o.Has("ЧН") && !o.Has("NZ")
}

// extCalc – ресурс path считается в группировке по полям fields (overall – в общем итоге): «Рассчитывать по» схемы;
// ресурса без него – везде.
func (r *Result) extCalc(path string, fields []GroupField, overall bool) bool {
	gs := r.Schema.TotalGroups[py.Lower(path)]
	if len(gs) == 0 {
		return true
	}
	for _, g := range gs {
		lg := py.Lower(g)
		if overall {
			if lg == "общийитог" || lg == "overall" {
				return true
			}
			continue
		}
		for _, f := range fields {
			if py.Lower(f.Path) == lg {
				return true
			}
		}
	}
	return false
}

// extCA – элемент условного оформления с параметром «Текст»: поля (нижний регистр, пусто – все), условия
// «Заполнено»/«Не заполнено», текст (text) или значение поля (field), применять ли к общему итогу.
type extCA struct {
	fields  map[string]bool
	conds   [][2]string // (поле в нижнем регистре, Filled | NotFilled)
	text    *string
	field   string
	overall bool
}

// extCAItems – условное оформление «Текст» элемента настроек el (варианта или группировки). Элемент с условием,
// которое здесь не вычисляется (группа условий, сравнение со значением), пропускается: не применять лучше, чем
// применить неверно.
func extCAItems(el *etree.Element) []extCA {
	var out []extCA
	for _, it := range dcs.Kids(dcs.Kid(el, "conditionalAppearance"), "item") {
		if u, _ := dcs.Text(it, "use"); u == "false" {
			continue
		}
		ca := extCA{fields: map[string]bool{}, overall: dcs.TextS(it, "useInOverall") != "DontUse"}
		for _, s := range dcs.Kids(dcs.Kid(it, "selection"), "item") {
			if f := dcs.TextS(s, "field"); f != "" {
				ca.fields[py.Lower(f)] = true
			}
		}
		ok := true
		for _, c := range dcs.Kids(dcs.Kid(it, "filter"), "item") {
			if u, _ := dcs.Text(c, "use"); u == "false" {
				continue
			}
			cmp := dcs.TextS(c, "comparisonType")
			if xsiLast(c) != "FilterItemComparison" || cmp != "Filled" && cmp != "NotFilled" {
				ok = false
				break
			}
			ca.conds = append(ca.conds, [2]string{py.Lower(dcs.TextS(c, "left")), cmp})
		}
		if !ok {
			continue
		}
		for _, a := range dcs.Kids(dcs.Kid(it, "appearance"), "item") {
			if u, _ := dcs.Text(a, "use"); u == "false" {
				continue
			}
			if p := dcs.TextS(a, "parameter"); p != "Text" && p != "Текст" {
				continue
			}
			v := dcs.Kid(a, "value")
			if v == nil {
				continue
			}
			if xsiLast(v) == "Field" {
				ca.field = py.Strip(v.Text)
			} else {
				t := dcs.Local(v)
				ca.text = &t
			}
		}
		if ca.text != nil || ca.field != "" {
			out = append(out, ca)
		}
	}
	return out
}

// extFilled – значение поля группировки заполнено (условие «Заполнено»): число – не ноль, булево – всегда (как
// ЗначениеЗаполнено), остальное – по тексту значения.
func (r *Result) extFilled(path string, v base.Value) bool {
	switch x := base.Plain(v).(type) {
	case nil:
		return false
	case bool:
		return true
	default:
		if base.IsNumber(x) {
			return !py.IsZero(x)
		}
	}
	return r.Data.Text(path, v) != ""
}

// extCAText – текст ячейки ресурса path строки с записями idx по условному оформлению «Текст»: элементы варианта, затем
// группировки строки lvEl (у 1С оформление группировки – только её строки). Условие – по полям avail (группировки
// строки и выше): поля в них нет – элемент не применяется, как у 1С («Стоимость» строки изделия при условии на
// «Затрата» уровня ниже). Последний подходящий элемент важнее. ok = false – оформления нет.
func (r *Result) extCAText(lvEl *etree.Element, avail []GroupField, idx []int, path string,
	overall bool) (string, bool) {
	if r.Data == nil || len(idx) == 0 {
		return "", false
	}
	items := r.extCA
	if lvEl != nil {
		items = append(slices.Clone(items), extCAItems(lvEl)...)
	}
	has := map[string]string{}
	for _, f := range avail {
		has[py.Lower(f.Path)] = f.Path
	}
	text, ok := "", false
	for _, ca := range items {
		if len(ca.fields) > 0 && !ca.fields[py.Lower(path)] || overall && !ca.overall {
			continue
		}
		fit := true
		for _, c := range ca.conds {
			p, in := has[c[0]]
			if !in || r.extFilled(p, r.Data.value(p, idx[0])) != (c[1] == "Filled") {
				fit = false
				break
			}
		}
		if !fit {
			continue
		}
		switch {
		case ca.text != nil:
			text, ok = *ca.text, true
		case r.isResource(ca.field):
			v := r.Data.total(ca.field, idx)
			text, ok = numText(v, r.appearance(ca.field, "Format")), true
		default:
			text, ok = r.Data.text(ca.field, idx[0]), true
		}
	}
	return text, ok
}

// extAvail – поля группировок, доступные строке уровня i ветки: строки группировки снаружи таблицы и уровней до i.
func (r *Result) extAvail(branch []*level, i int) []GroupField {
	out := slices.Clone(r.extOuter)
	for _, lv := range branch[:i+1] {
		out = append(out, lv.fields...)
	}
	return out
}

// extAutoCols – поля группировки «Авто» колонками, как у 1С: поле, которое есть в папке выбора настроек «Вместе», –
// колонкой этой папки (заголовки её полей через запятую, свои заголовки полей), поле выбора – со своим заголовком,
// остальные – отдельно. Поля папки – только поля этой группировки, в порядке папки. skip – поля, уже выбранные явно.
func (r *Result) extAutoCols(fields []GroupField, skip map[string]bool) []*col {
	own := map[string]bool{}
	for _, f := range fields {
		own[py.Lower(f.Path)] = true
	}
	done := map[string]bool{}
	var cols []*col
	for _, f := range fields {
		lf := py.Lower(f.Path)
		if skip[lf] || done[lf] || r.isResource(f.Path) {
			continue
		}
		c := &col{title: r.title(f.Path, ""), paths: []string{f.Path}}
		for _, s := range r.reportSel {
			if !s.Use {
				continue
			}
			if s.Kind == "field" && py.Lower(s.Path) == lf {
				c.title = r.title(f.Path, s.Title)
				break
			}
			if s.Kind != "folder" || !slices.ContainsFunc(s.Items, func(i SelItem) bool {
				return i.Kind == "field" && i.Use && py.Lower(i.Path) == lf
			}) {
				continue
			}
			if !s.Together {
				for _, i := range s.Items {
					if i.Kind == "field" && py.Lower(i.Path) == lf {
						c.title = r.title(f.Path, i.Title)
					}
				}
				break
			}
			var ts, ps []string
			for _, i := range s.Items {
				if li := py.Lower(i.Path); i.Kind == "field" && i.Use && own[li] && !skip[li] {
					ts = append(ts, r.title(i.Path, i.Title))
					ps = append(ps, i.Path)
					done[li] = true
				}
			}
			c.paths = ps
			if c.title = Placeholder(s.Title); c.title == "" {
				c.title = strings.Join(ts, ", ")
			}
			break
		}
		done[lf] = true
		cols = append(cols, c)
	}
	return cols
}

// extAlwaysParams – строки «Параметры:» параметров схемы с использованием «Всегда», которых нет в параметрах варианта:
// 1С выводит и их («Отображать ПР и ВР: Нет» у «Фактической себестоимости продукции»).
func (r *Result) extAlwaysParams(parsed *dcs.Setting) []string {
	in := map[string]bool{}
	for _, p := range parsed.Params {
		in[py.Lower(p.Name)] = true
	}
	var lines []string
	for k, sp := range r.Schema.Params.All() {
		if in[k] || !sp.Always || sp.Restricted {
			continue
		}
		p := &dcs.Setting{Kind: "param", Name: sp.Name, Title: sp.Title, Use: true, Always: true,
			Types: sp.Types, Avail: sp.Avail, HasAvail: sp.Avail != nil}
		if text := r.ParamText(p, nil); text != nil {
			lines = append(lines, p.Title+": "+*text)
		}
	}
	return lines
}
