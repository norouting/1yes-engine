// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Макеты черновика по модели XDTO платформы (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const xdtoXSI = "{http://www.w3.org/2001/XMLSchema-instance}"

// xdtoObj – тип объекта XDTO (таблица check_xml_xdto_table.go): базовый тип, открытый или смешанный (вложенные не
// судим) и свойства-элементы в порядке модели.
type xdtoObj struct {
	base  string
	open  bool
	props []xdtoProp
}

// xdtoProp – свойство-элемент: имя и тип – «{uri}имя».
type xdtoProp struct{ name, typ string }

// xdtoVal – тип значения: 'b' – булево, 'n' – десятичное, 'f' – с плавающей точкой, 'i' – целое, 'e' – перечисление
// (enum – его значения).
type xdtoVal struct {
	kind byte
	enum []string
}

var (
	xdtoOnce  sync.Once
	xdtoObjs  map[string]*xdtoObj
	xdtoVals  map[string]*xdtoVal
	xdtoKnown map[string]bool // типы пакетов таблицы: xsi:type не из них 1С не загрузит
	xdtoNS    map[string]bool // пространства имён таблицы: xsi:type из других не судим
)

// xdtoTemplates – тип XDTO содержимого макета (Ext/Template.xml) и корневой тег по TemplateType; другие виды – не XML
// или без модели (графическая и географическая схемы) – не судим.
var xdtoTemplates = map[string][2]string{
	"DataCompositionSchema": {"{http://v8.1c.ru/8.1/data-composition-system/schema}DataCompositionSchema",
		"{http://v8.1c.ru/8.1/data-composition-system/schema}DataCompositionSchema"},
	"SpreadsheetDocument": {"{http://v8.1c.ru/8.2/data/spreadsheet}SpreadsheetDocument",
		"{http://v8.1c.ru/8.2/data/spreadsheet}document"},
	"DataCompositionAppearanceTemplate": {
		"{http://v8.1c.ru/8.1/data-composition-system/appearance-template}AppearanceTemplate",
		"{http://v8.1c.ru/8.1/data-composition-system/appearance-template}AppearanceTemplate"},
}

// xdtoTemplateKinds – вид содержимого макета по TemplateType – для сообщения о макете не своего вида.
var xdtoTemplateKinds = map[string]string{"DataCompositionSchema": "схема компоновки данных",
	"SpreadsheetDocument": "табличный документ", "DataCompositionAppearanceTemplate": "макет оформления компоновки"}

// templateTypes – значения TemplateType описания макета (перечисление TemplateType модели EDT, MdClass.xcore).
var templateTypes = []string{"ActiveDocument", "AddIn", "BinaryData", "DataCompositionAppearanceTemplate",
	"DataCompositionSchema", "GeographicalSchema", "GraphicalSchema", "HTMLDocument", "SpreadsheetDocument",
	"TextDocument"}

var (
	templateTypeRe = pyre.MustCompile(`<TemplateType>\s*([^<\s]*)\s*</TemplateType>`, 0)
	xmlnsRe        = pyre.MustCompile(`\sxmlns(?::([\w.-]+))?\s*=\s*"([^"]*)"`, 0)
)

// xdtoLoad – разбор таблицы xmlXDTOText: «n uri» – пространство имён (номер – по порядку), «o i:имя база открыт» и
// строки с табуляцией – пары «свойство тип», «v i:имя вид значения...» (продолжение значений – строки с табуляцией),
// «k i:имя ...» – типы без описания.
func xdtoLoad() {
	xdtoObjs, xdtoVals, xdtoKnown, xdtoNS = map[string]*xdtoObj{}, map[string]*xdtoVal{}, map[string]bool{},
		map[string]bool{}
	var uris []string
	name := func(s string) string {
		i, l, _ := strings.Cut(s, ":")
		n, _ := strconv.Atoi(i)
		if uris[n] == "" {
			return l
		}
		return "{" + uris[n] + "}" + l
	}
	var o *xdtoObj
	var v *xdtoVal
	known := false
	for _, line := range strings.Split(xmlXDTOText, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			if o != nil {
				for i := 0; i+1 < len(f); i += 2 {
					o.props = append(o.props, xdtoProp{name(f[i]), name(f[i+1])})
				}
			} else if v != nil {
				v.enum = append(v.enum, f...)
			} else if known {
				for _, s := range f {
					xdtoKnown[name(s)] = true
				}
			}
			continue
		}
		o, v, known = nil, nil, false
		switch f[0] {
		case "n":
			uri := strings.TrimSpace(strings.TrimPrefix(line, "n"))
			uris = append(uris, uri)
			xdtoNS[uri] = true
		case "o":
			o = &xdtoObj{open: f[3] == "1"}
			if f[2] != "-" {
				o.base = name(f[2])
			}
			xdtoObjs[name(f[1])] = o
			xdtoKnown[name(f[1])] = true
		case "v":
			v = &xdtoVal{kind: f[2][0], enum: f[3:]}
			xdtoVals[name(f[1])] = v
			xdtoKnown[name(f[1])] = true
		case "k":
			known = true
			for _, s := range f[1:] {
				xdtoKnown[name(s)] = true
			}
		}
	}
}

// xdtoProps – свойства-элементы типа t с унаследованными (имя → тип) и их имена по порядку; ok=false – тип открытый
// или его нет в таблице (вложенные не судим).
func xdtoProps(t string) (props map[string]string, order []string, ok bool) {
	props = map[string]string{}
	for seen := map[string]bool{}; t != "" && !seen[t]; {
		seen[t] = true
		o := xdtoObjs[t]
		if o == nil {
			break
		}
		if o.open {
			return nil, nil, false
		}
		ok = true
		for _, p := range o.props {
			if _, had := props[p.name]; !had {
				props[p.name] = p.typ
				order = append(order, p.name)
			}
		}
		t = o.base
	}
	return props, order, ok
}

// xdtoSubtypes – типы таблицы, производные от t (и он сам), – по-короткому, по алфавиту.
func xdtoSubtypes(t string) []string {
	var out []string
	for n := range xdtoObjs {
		for b, seen := n, map[string]bool{}; b != "" && !seen[b]; b = xdtoObjs[b].base {
			seen[b] = true
			if b == t {
				l, _ := etree.Local(n)
				out = append(out, l)
				break
			}
			if xdtoObjs[b] == nil {
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// bad – что не так со значением s типа v: "" – значение подходит.
func (v *xdtoVal) bad(s string) string {
	switch v.kind {
	case 'b':
		if s != "true" && s != "false" && s != "1" && s != "0" {
			return "только true или false"
		}
	case 'n':
		if !xmlDecimal(s) {
			return "нужно число"
		}
	case 'f':
		if _, err := strconv.ParseFloat(s, 64); err != nil && s != "INF" && s != "-INF" && s != "NaN" {
			return "нужно число"
		}
	case 'i':
		if d := strings.TrimLeft(s, "+-"); d == "" || len(s)-len(d) > 1 || strings.Trim(d, "0123456789") != "" {
			return "нужно целое число"
		}
	case 'e':
		if !slices.Contains(v.enum, s) {
			return "можно: " + xdtoList(v.enum)
		}
	}
	return ""
}

// xdtoList – первые 12 значений через запятую.
func xdtoList(vs []string) string {
	if len(vs) > 12 {
		vs = append(slices.Clip(vs[:12]), "...")
	}
	return strings.Join(vs, ", ")
}

// xmlNSMap – префиксы пространств имён XML x (у корня и вложенных; "" – по умолчанию); префикс с разными uri – "-"
// (xsi:type с ним не судим).
func xmlNSMap(x string) map[string]string {
	out := map[string]string{}
	for _, g := range xmlnsRe.FindIter(x) {
		p, uri := g.Group(1), g.Group(2)
		if was, ok := out[p]; ok && was != uri {
			uri = "-"
		}
		out[p] = uri
	}
	return out
}

// templateErrs – содержимое макета x вида tt (TemplateType; "" – по корневому тегу) не по модели XDTO платформы: 1С
// загрузку не начинает (проба 101). Тег, которого у типа нет (T01, T09, T14: «Error converting XDTO data:
// PropertyStart»), xsi:type, которого нет (T04: «Missing mapping for type»), булево и число не своего вида (T03, T11:
// «Error transforming XML data»), перечисление не из своего набора (T10: «Mapping lexical value ... to value type»),
// содержимое другого вида (T15: схема компоновки в табличном документе). Тип со свободным содержимым, xsi:type не из
// пространств имён таблицы и с префиксом, который в файле объявлен по-разному, не судим.
func templateErrs(x, tt string) []string {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	xdtoOnce.Do(xdtoLoad)
	if tt == "" {
		for k, v := range xdtoTemplates {
			if v[1] == root.Tag {
				tt = k
			}
		}
	}
	rt, ok := xdtoTemplates[tt]
	if !ok {
		return nil
	}
	if root.Tag != rt[1] {
		for k, v := range xdtoTemplates {
			if v[1] == root.Tag {
				return []string{"Error converting XDTO data (макет вида " + tt + ", а в файле – " +
					xdtoTemplateKinds[k] + ": TemplateType в описании макета – по содержимому)"}
			}
		}
	}
	ns := xmlNSMap(x)
	var out []string
	var walk func(e *etree.Element, t, path string)
	walk = func(e *etree.Element, t, path string) {
		if v, _ := e.Get(xdtoXSI + "nil"); v == "true" {
			return
		}
		if xt, ok := e.Get(xdtoXSI + "type"); ok {
			p, l, found := strings.Cut(py.Strip(xt), ":")
			if !found {
				p, l = "", p
			}
			uri, ok := ns[p]
			if !ok || uri == "-" || !xdtoNS[uri] {
				return
			}
			n := "{" + uri + "}" + l
			if !xdtoKnown[n] {
				can := ""
				if sub := xdtoSubtypes(t); len(sub) > 0 {
					can = " – можно: " + xdtoList(sub)
				}
				out = append(out, "Type mapping error: Missing mapping for type '"+l+"' ("+path+can+")")
				return
			}
			t = n
		}
		if v := xdtoVals[t]; v != nil {
			if s := py.Strip(e.Text); len(e.Children) == 0 && s != "" {
				if why := v.bad(s); why != "" && v.kind == 'e' {
					l, _ := etree.Local(t)
					out = append(out, "Type mapping error: Mapping lexical value '"+s+"' to value type '"+l+"' ("+
						path+" – "+why+")")
				} else if why != "" {
					out = append(out, "Error transforming XML data ("+path+" «"+s+"» – "+why+")")
				}
			}
			return
		}
		props, order, ok := xdtoProps(t)
		if !ok {
			return
		}
		for _, c := range e.Children {
			l, _ := etree.Local(c.Tag)
			if l == "" {
				l = c.Tag
			}
			cp := l
			if path != "" {
				cp = path + "/" + l
			}
			pt, ok := props[c.Tag]
			if !ok {
				tl, _ := etree.Local(t)
				var have []string
				for _, n := range order {
					nl, _ := etree.Local(n)
					have = append(have, nl)
				}
				out = append(out, "Error converting XDTO data (PropertyStart: "+cp+" – у "+tl+" такого свойства нет; "+
					"есть: "+xdtoList(have)+")")
				continue
			}
			if _, typed := c.Get(xdtoXSI + "type"); strings.HasSuffix(pt, "}anyType") && !typed {
				continue
			}
			walk(c, pt, cp)
		}
	}
	walk(root, rt[0], "")
	return out
}

// tplMD – описание макета (Документы/Имя/Templates/Макет.xml, CommonTemplates/Макет.xml) по пути rel его содержимого
// (.../Ext/Template.xml) или самого описания; ok=false – rel не макет.
func tplMD(rel string) (string, bool) {
	parts := strings.Split(rel, "/")
	if n := len(parts); n >= 4 && parts[n-1] == "Template.xml" && parts[n-2] == "Ext" {
		parts = append(slices.Clip(parts[:n-3]), parts[n-3]+".xml")
	}
	n := len(parts)
	return strings.Join(parts, "/"), strings.HasSuffix(rel, ".xml") &&
		(n == 2 && parts[0] == "CommonTemplates" || n == 4 && parts[2] == "Templates")
}

// tplErrs – ошибки макета с описанием md конфигурации r (файлы черновика drafts – поверх; path – путь черновика по
// rel): TemplateType не из перечисления (проба 101, T16: «Wrong enumeration value») и содержимое не по модели XDTO
// (templateErrs).
func tplErrs(r *source.Repo, drafts map[string]string, md, base string, path func(string) string) ([]string, error) {
	read := func(rel string) (string, bool, error) {
		if x, ok := drafts[path(rel)]; ok {
			return x, true, nil
		}
		b, ok, err := r.ReadBytes(rel, base)
		return string(b), ok, err
	}
	mx, ok, err := read(md)
	if err != nil {
		return nil, err
	}
	tt := ""
	if g := templateTypeRe.Search(mx); ok && g != nil {
		tt = g.Group(1)
		if !slices.Contains(templateTypes, tt) {
			n, _ := strings.CutSuffix(md[strings.LastIndex(md, "/")+1:], ".xml")
			return []string{path(md) + ": Wrong enumeration value (Template " + n + ": TemplateType «" + tt +
				"» – можно: " + xdtoList(templateTypes) + ")"}, nil
		}
	}
	crel := strings.TrimSuffix(md, ".xml") + "/Ext/Template.xml"
	cx, ok, err := read(crel)
	if err != nil || !ok {
		return nil, err
	}
	var out []string
	for _, e := range templateErrs(cx, tt) {
		out = append(out, path(crel)+": "+e)
	}
	return out, nil
}

// draftTemplates – макеты черновика (содержимое или описание; skip – файлы, которые не разбираются, у них – свой
// пункт), которые 1С не загрузит (tplErrs), – новые против макета до правки, не больше 5 на макет.
func draftTemplates(before, after *source.Repo, drafts map[string]string, skip []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, base, _ := draftXMLFile(after, p)
		md, ok := tplMD(rel)
		if !ok || slices.Contains(skip, p) || seen[base+"|"+md] {
			continue
		}
		seen[base+"|"+md] = true
		root := strings.TrimSuffix(p, rel)
		path := func(rel string) string { return root + rel }
		now, err := tplErrs(after, drafts, md, base, path)
		if err != nil {
			return nil, err
		}
		if len(now) == 0 {
			continue
		}
		was, err := tplErrs(before, nil, md, base, path)
		if err != nil {
			return nil, err
		}
		var add []string
		for _, e := range now {
			if !slices.Contains(was, e) && !slices.Contains(add, e) {
				add = append(add, e)
			}
		}
		if len(add) > 5 {
			add = append(add[:5], path(md)+": ещё "+strconv.Itoa(len(add)-5)+" таких мест в этом макете")
		}
		out = append(out, add...)
	}
	return out, nil
}

// mxlBorders – свойства формата табличного документа со ссылкой на линию (<line> документа).
var mxlBorders = map[string]bool{"border": true, "leftBorder": true, "rightBorder": true, "topBorder": true,
	"bottomBorder": true, "drawingBorder": true}

// mxlRefsUnread – ссылки табличного документа x (содержимое макета p) за пределами его списков: формат (f ячейки,
// formatIndex колонок, строк и рисунков, defaultFormatIndex – номер с 1, не больше числа <format>), шрифт (font
// формата – с 0 по числу <font>), линия (border, leftBorder ..., drawingBorder формата – с 0 по числу <line>), набор
// колонок (columnsID – id из <columns>), картинка (picIndex формата и pictureIndex рисунка – index картинки плюс 1,
// как во всех макетах ERP 2.6). 1С загружает макет, но молча ставит другое (проба 102: шрифт 99 – 0, формат ячейки
// 999 – 15, линия 99 – 0, columnsID и формат по умолчанию выбрасывает; проба 104: картинка 5 и 2 – 1, а саму картинку
// стирает, без картинок – пустая; drawingBorder 99 выбрасывает): печатная форма выйдет не такой. Индекс не числом –
// раздел «не загрузит» (templateErrs). Вложенный лист (baseSheet, originalSheet ... – свойство типа табличного
// документа по модели XDTO; у макетов расширений) – со своими списками.
func mxlRefsUnread(p, x string) []string {
	doc := xdtoTemplates["SpreadsheetDocument"]
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil || root.Tag != doc[1] {
		return nil
	}
	xdtoOnce.Do(xdtoLoad)
	sheets := map[string]bool{}
	for _, o := range xdtoObjs {
		for _, pr := range o.props {
			if pr.typ == doc[0] {
				sheets[pr.name] = true
			}
		}
	}
	type lists struct {
		count map[string]int
		ids   map[string]bool // id наборов колонок
		pics  map[string]bool // index картинок
	}
	listsOf := func(s *etree.Element) lists {
		ls := lists{map[string]int{}, map[string]bool{}, map[string]bool{}}
		for _, c := range s.Children {
			l, _ := etree.Local(c.Tag)
			ls.count[l]++
			for _, k := range c.Children {
				if kl, _ := etree.Local(k.Tag); l == "columns" && kl == "id" {
					ls.ids[py.Strip(k.Text)] = true
				} else if l == "picture" && kl == "index" {
					ls.pics[py.Strip(k.Text)] = true
				}
			}
		}
		return ls
	}
	var out []string
	add := func(s string) {
		if s = p + ": " + s; !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	over := func(what, v, path, list string, n, from int) {
		i, err := strconv.Atoi(v)
		if err != nil || i < n+from {
			return
		}
		add(what + " №" + v + " (" + path + ") – в макете их " + strconv.Itoa(n) + " (<" + list + ">, с " +
			strconv.Itoa(from) + "), 1С молча подставит другой – печатная форма выйдет не такой")
	}
	var walk func(e, sheet *etree.Element, ls lists, path string, top bool)
	walk = func(e, sheet *etree.Element, ls lists, path string, top bool) {
		el, _ := etree.Local(e.Tag)
		for _, c := range e.Children {
			l, _ := etree.Local(c.Tag)
			cp := l
			if path != "" {
				cp = path + "/" + l
			}
			v := py.Strip(c.Text)
			switch {
			case l == "f" || l == "formatIndex" || l == "defaultFormatIndex":
				over("формат", v, cp, "format", ls.count["format"], 1)
			case top && el == "format" && l == "font":
				over("шрифт", v, cp, "font", ls.count["font"], 0)
			case top && el == "format" && mxlBorders[l]:
				over("линия", v, cp, "line", ls.count["line"], 0)
			case l == "picIndex" || l == "pictureIndex":
				if i, err := strconv.Atoi(v); err == nil && i > 0 && !ls.pics[strconv.Itoa(i-1)] {
					add("картинка №" + v + " (" + cp + ") – картинки с <index>" + strconv.Itoa(i-1) +
						"</index> (ссылка – index плюс 1) в макете нет, 1С молча подставит другую или пустую – " +
						"печатная форма выйдет не такой")
				}
			case l == "columnsID" && v != "" && !ls.ids[v]:
				add("набор колонок " + v + " (" + cp + ") – такого id нет в <columns>, 1С его молча отбросит: " +
					"область возьмёт колонки документа")
			}
			if sheets[c.Tag] {
				walk(c, c, listsOf(c), cp, false)
			} else {
				walk(c, sheet, ls, cp, e == sheet)
			}
		}
	}
	walk(root, root, listsOf(root), "", false)
	if len(out) > 5 {
		out = append(out[:5], p+": ещё "+strconv.Itoa(len(out)-5)+" таких ссылок в этом макете")
	}
	return out
}
