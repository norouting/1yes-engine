// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/bi/catalog.py
//
// Package bi – отчёты конфигурации для «Доработать отчёт из конфигурации» 1Yes BI.
//
//   - Find(repo, q) – отчёты по словам запроса, у каждого – как он получает данные (kind) и правит ли модуль отчёта
//     наборы схемы (module_sets): от этого зависит, насколько паспорт отчёта повторит 1С.
//   - Card(repo, name) – варианты основной схемы и что в каждом: показатели (ресурсы среди выбранных полей), разрезы
//     (группировки структуры), отборы и параметры варианта – словами схемы, как их видит пользователь в форме отчёта.
//
// kind: dcs – основная схема компоновки на запросах; external – в схеме есть внешний набор (данные готовит код отчёта);
// code – основной схемы нет (отчёт выводит код).
package bi

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const typ = "Report"

// moduleMark – модуль, который трогает наборы данных схемы (и ВнешниеНаборыДанных), меняет то, что исполняет
// платформа; паспорт валидатора без кода этих правок не видит.
const moduleMark = "НаборыДанных"

var (
	reExternal = pyre.MustCompile(`type="[\w-]*:?DataSetObject"`, 0)
)

// xsi – тип xsi:type без префикса.
func xsi(el *etree.Element) string {
	v, _ := el.Get(dcs.XSI)
	if i := strings.LastIndex(v, ":"); i >= 0 {
		return v[i+1:]
	}
	return v
}

func module(repo *source.Repo, name string) (string, error) {
	s, _, err := repo.Read("Reports/"+name+"/Ext/ObjectModule.bsl", "")
	return s, err
}

// kindOf – _kind: (kind, module_sets) отчёта – без разбора схемы целиком: для списка поиска.
func kindOf(repo *source.Repo, name, objectXML string) (string, bool, error) {
	text := ""
	if tpl := dcs.SchemaName(objectXML); tpl != "" {
		t, _, err := repo.Read("Reports/"+name+"/Templates/"+tpl+"/Ext/Template.xml", "")
		if err != nil {
			return "", false, err
		}
		text = t
	}
	kind := "dcs"
	if text == "" {
		kind = "code"
	} else if reExternal.Search(text) != nil {
		kind = "external"
	}
	mod, err := module(repo, name)
	if err != nil {
		return "", false, err
	}
	return kind, strings.Contains(mod, moduleMark), nil
}

// Find – find: отчёты по словам запроса: [{name, ref, synonym, kind, module_sets}].
func Find(repo *source.Repo, query string, limit int) ([]any, error) {
	if py.Strip(query) == "" {
		return []any{}, nil
	}
	objs, err := source.FindObjects(repo, query, []string{typ}, limit)
	if err != nil {
		return nil, err
	}
	hits := make([]string, len(objs))
	for i, o := range objs {
		hits[i] = o.Name
	}
	syn, err := repo.Synonyms()
	if err != nil {
		return nil, err
	}
	return source.Pmap(hits, func(name string) (any, error) {
		xml, _, err := repo.ObjectXML(typ, name)
		if err != nil {
			return nil, err
		}
		kind, moduleSets, err := kindOf(repo, name, xml)
		if err != nil {
			return nil, err
		}
		synonym, _ := syn.Get(source.Object{Type: typ, Name: name})
		if synonym == "" && xml != "" {
			m, err := meta.LoadMeta(xml)
			if err != nil {
				return nil, err
			}
			synonym = m.Synonym
		}
		if synonym == "" {
			synonym = source.Humanize(name)
		}
		return canon.O("name", name, "ref", "Отчет."+name, "synonym", synonym, "kind", kind,
			"module_sets", moduleSets), nil
	})
}

// значения настроек и отборы словами (clean_title, value_words, filter_items) – общие со схемой отчёта 1Yes.Flow и
// мастером: core/dcsfield

// dims – _dims: поля группировок структуры варианта по порядку вложенности (таблицы – строки, затем колонки).
func dims(el *etree.Element, out *[]string) {
	for _, c := range el.Children {
		switch name := dcs.Ln(c); {
		case name == "groupItems":
			for _, gi := range dcs.Kids(c, "item") {
				if dcs.TextS(gi, "use") != "false" && dcs.TextS(gi, "field") != "" {
					*out = append(*out, dcs.TextS(gi, "field"))
				}
			}
		case (name == "item" || name == "row" || name == "column" || name == "series" || name == "point") &&
			dcs.TextS(c, "use") != "false":
			dims(c, out)
		}
	}
}

// selected – _selected: выбранные поля варианта и его группировок; «авто» – отдельной меткой. Выбор условного
// оформления (к каким полям применить) и отбора – не вывод, пропускается.
func selected(el *etree.Element, out *[]string) {
	for _, c := range el.Children {
		switch dcs.Ln(c) {
		case "conditionalAppearance", "filter", "order", "dataParameters", "outputParameters":
			continue
		case "selection":
		default:
			selected(c, out)
			continue
		}
		stack := slices.Clone(dcs.Kids(c, "item"))
		for len(stack) > 0 {
			it := stack[0]
			stack = stack[1:]
			if dcs.TextS(it, "use") == "false" {
				continue
			}
			switch xsi(it) {
			case "SelectedItemAuto":
				*out = append(*out, "auto")
			case "SelectedItemField":
				if f := dcs.TextS(it, "field"); f != "" {
					*out = append(*out, f)
				}
			case "SelectedItemFolder":
				stack = append(slices.Clone(dcs.Kids(it, "item")), stack...)
			}
		}
	}
}

// unique – dict.fromkeys(xs): без повторов, в порядке первого появления.
func unique(xs []string) []string {
	var out []string
	for _, x := range xs {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func variantOf(v *base.DcVariant, schema *dcs.Schema) canon.Obj {
	title := v.Title
	if title == "" {
		title = source.Humanize(v.Name)
	}
	settings := v.Settings
	if settings == nil {
		return canon.O("name", v.Name, "title", title, "measures", []any{}, "dims", []any{}, "filters", []any{},
			"params", []any{})
	}
	var sel, dm []string
	selected(settings, &sel)
	dims(settings, &dm)
	resources := map[string]bool{}
	for _, k := range schema.Totals.Keys() {
		if k != "" {
			resources[k] = true
		}
	}
	var measures []string
	for _, p := range unique(sel) {
		if p != "auto" && resources[py.Lower(p)] {
			measures = append(measures, p)
		}
	}
	if len(measures) == 0 && slices.Contains(sel, "auto") {
		// «авто» выводит ресурсы схемы
		for _, k := range schema.Totals.Keys() {
			if k == "" {
				continue
			}
			p := k
			if f, ok := schema.Fields.Get(k); ok && f.Path != "" {
				p = f.Path
			}
			measures = append(measures, p)
		}
	}
	var fs []dcsfield.Filter
	dcsfield.FilterItems(dcs.Kid(settings, "filter"), schema, &fs)
	fl := make([]any, len(fs))
	for i, f := range fs {
		fl[i] = canon.O("title", f.Title, "text", f.Text, "use", f.Use, "user", f.User)
	}
	params := []any{}
	for _, it := range dcs.Kids(dcs.Kid(settings, "dataParameters"), "item") {
		name := dcs.TextS(it, "parameter")
		pt := ""
		if sp, ok := schema.Params.Get(py.Lower(name)); ok && sp != nil {
			pt = sp.Title
		}
		if pt == "" {
			pt = source.Humanize(name)
		}
		params = append(params, canon.O("name", name, "title", pt, "value", dcsfield.ValueWords(dcs.Kid(it, "value")),
			"use", dcs.TextS(it, "use") != "false", "user", dcs.TextS(it, "userSettingID") != ""))
	}
	paths := func(xs []string) []any {
		out := make([]any, len(xs))
		for i, p := range xs {
			out[i] = canon.O("path", p, "title", dcsfield.CleanTitle(schema.FieldTitle(p)))
		}
		return out
	}
	return canon.O("name", v.Name, "title", title, "measures", paths(measures), "dims", paths(unique(dm)),
		"filters", fl, "params", params)
}

// Card – card: отчёт-основа: {name, ref, synonym, kind, module_sets, variants: [{name, title, measures, dims, filters,
// params}]} – варианты основной схемы в порядке схемы (первый открывает 1С без ключа варианта).
func Card(repo *source.Repo, name string) (canon.Obj, error) {
	name, err := repo.ProperName(typ, name)
	if err != nil {
		return nil, err
	}
	xml, _, err := repo.ObjectXML(typ, name)
	if err != nil {
		return nil, err
	}
	if xml == "" {
		return nil, &source.SourceError{Msg: "Отчет." + name + " не найден в исходниках"}
	}
	kind, moduleSets, err := kindOf(repo, name, xml)
	if err != nil {
		return nil, err
	}
	m, err := meta.LoadMeta(xml)
	if err != nil {
		return nil, err
	}
	synonym := m.Synonym
	if synonym == "" {
		synonym = source.Humanize(name)
	}
	out := canon.O("name", name, "ref", "Отчет."+name, "synonym", synonym, "kind", kind, "module_sets", moduleSets,
		"variants", []any{})
	if kind == "code" {
		return out, nil
	}
	schema, err := dcs.Load(repo, typ, name, xml)
	if err != nil {
		var pe *etree.ParseError
		if errors.As(err, &pe) {
			return nil, &source.SourceError{Msg: "схема Отчет." + name + " не прочитана: " + pe.Error()}
		}
		return nil, err
	}
	if schema != nil {
		found := make([]canon.Obj, len(schema.Variants))
		refs := make([]VariantRef, len(schema.Variants))
		for i, v := range schema.Variants {
			found[i] = variantOf(v, schema)
			refs[i] = VariantRef{v.Name, v.Title}
		}
		conf, err := Settings(repo, name, refs)
		if err != nil {
			return nil, err
		}
		var shown []canon.Obj
		for _, v := range found {
			vname, _ := v.Get("name")
			c, _ := conf.Get(vname.(string))
			if !Chosen(c) {
				continue
			}
			if c != nil && c.Title != nil && *c.Title != "" {
				v = objSet(v, "title", *c.Title)
			}
			desc := ""
			if c != nil && c.Description != nil {
				desc = *c.Description
			}
			shown = append(shown, objSet(v, "description", desc))
		}
		if len(shown) == 0 {
			shown = found
		}
		distinctTitles(shown)
		vs := make([]any, len(shown))
		for i, v := range shown {
			vs[i] = v
		}
		out[len(out)-1].V = vs
	}
	return out, nil
}

// objSet – d[k] = v у словаря: ключ на своём месте, новый – в конце.
func objSet(o canon.Obj, k string, v any) canon.Obj {
	for i := range o {
		if o[i].K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}

// distinctTitles – _distinct_titles: Одинаковые названия вариантов (в схеме так бывает: «Задолженность клиентов» у
// основного и базового) – с отличием ключа словами: «Задолженность клиентов (базовая)». Общее начало ключей – до
// границы слова.
func distinctTitles(variants []canon.Obj) {
	str := func(o canon.Obj, k string) string {
		v, _ := o.Get(k)
		s, _ := v.(string)
		return s
	}
	by := py.NewDict[string, []int]()
	for i, v := range variants {
		t := str(v, "title")
		got, _ := by.Get(t)
		by.Set(t, append(got, i))
	}
	for _, same := range by.Values() {
		if len(same) < 2 {
			continue
		}
		keys := make([][]rune, len(same))
		for i, j := range same {
			keys[i] = []rune(str(variants[j], "name"))
		}
		p := commonLen(keys)
		edge := func(p int) bool { // все ключи кончаются на p или продолжаются заглавной
			for _, k := range keys {
				if !(len(k) == p || unicode.In(k[p], unicode.Lu, unicode.Other_Uppercase)) {
					return false
				}
			}
			return true
		}
		for p > 0 && !edge(p) {
			p--
		}
		for _, j := range same {
			name := []rune(str(variants[j], "name"))
			if tail := string(name[p:]); tail != "" {
				if t := py.Lower(source.Humanize(tail)); t != "" {
					variants[j] = objSet(variants[j], "title", str(variants[j], "title")+" ("+t+")")
				}
			}
		}
	}
}

// commonLen – len(_common(keys)): общее начало наименьшего и наибольшего ключа (в символах).
func commonLen(keys [][]rune) int {
	first, last := string(keys[0]), string(keys[0])
	for _, k := range keys[1:] {
		s := string(k)
		first, last = min(first, s), max(last, s)
	}
	a, b := []rune(first), []rune(last)
	n := 0
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	return n
}
