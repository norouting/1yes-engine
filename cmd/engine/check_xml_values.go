// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Значения свойств и виды элементов XML черновика (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// xmlLeafTypes – тип листового свойства по ключу xmlLeaves: 'b' – булево, 'n' – число (check_xml_schema.go).
var xmlLeafTypes = map[string]byte{}

// xmlEnumVals – значения перечисления по ключу «вид:тег» листового свойства (check_xml_enums.go).
var xmlEnumVals = map[string]map[string]bool{}

// xmlFormItemKinds – виды элементов формы (теги в ChildItems): все из форм 12 корпусов и учебной конфигурации и
// поля дендрограммы и географической схемы из справки 1С.
var xmlFormItemKinds = map[string]bool{}

func init() {
	for _, k := range strings.Fields(xmlBoolKeys) {
		xmlLeafTypes[k] = 'b'
	}
	for _, k := range strings.Fields(xmlNumKeys) {
		xmlLeafTypes[k] = 'n'
	}
	var vals map[string]bool
	for _, w := range strings.Fields(xmlEnumText) {
		if strings.HasPrefix(w, "form:") || strings.HasPrefix(w, "obj:") {
			vals = map[string]bool{}
			xmlEnumVals[w] = vals
			continue
		}
		vals[w] = true
	}
	for _, k := range strings.Fields(`Button ButtonGroup CalendarField ChartField CheckBoxField ColumnGroup CommandBar
		DendrogramField FormattedDocumentField GanttChartField GeographicalSchemaField GraphicalSchemaField
		HTMLDocumentField InputField LabelDecoration LabelField PDFDocumentField Page Pages PeriodField
		PictureDecoration PictureField PlannerField Popup ProgressBarField RadioButtonField SearchControlAddition
		SearchStringAddition SpreadSheetDocumentField Table TextDocumentField TrackBarField UsualGroup
		ViewStatusAddition`) {
		xmlFormItemKinds[k] = true
	}
}

// xmlLeaves – листовые свойства XML формы (kind "form") или объекта ("obj"): без вложенных, с текстом, без xsi:type.
// Ключ – «вид:владелец/тег», владелец – ближайший выше элемент с id (форма) или uuid (объект), у корня – вид; owner –
// владелец для сообщения (вид элемента и имя).
func xmlLeaves(root *etree.Element, kind string, leaf func(key, owner, v string)) {
	who := map[string]string{"form": "форма", "obj": "объект"}[kind]
	var rec func(e *etree.Element, tag, owner string)
	rec = func(e *etree.Element, tag, owner string) {
		for _, k := range e.Children {
			kt, _ := etree.Local(k.Tag)
			if v := py.Strip(k.Text); len(k.Children) == 0 && v != "" && !xmlTyped(k) {
				leaf(kind+":"+tag+"/"+kt, owner, v)
			}
			t, o := tag, owner
			if _, ok := k.Get(map[string]string{"form": "id", "obj": "uuid"}[kind]); ok {
				n, _ := k.Get("name")
				if kind == "obj" {
					n = py.Strip(k.FindTextOr("{*}Properties/{*}Name", ""))
				}
				t, o = kt, kt+" "+n
			}
			rec(k, t, o)
		}
	}
	rec(root, kind, who)
}

// xmlTyped – у элемента есть xsi:type (значение своего типа – не судим).
func xmlTyped(e *etree.Element) bool {
	for _, a := range e.Attrib {
		if l, _ := etree.Local(a.Name); l == "type" {
			return true
		}
	}
	return false
}

// xmlDecimal – s в записи xs:decimal: знак, цифры, точка.
func xmlDecimal(s string) bool {
	s = strings.TrimLeft(s, "+-")
	digits, dots := 0, 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.':
			dots++
		default:
			return false
		}
	}
	return digits > 0 && dots <= 1
}

// xmlValueErrs – листовые свойства XML формы или объекта (kind – как у xmlLeaves) со значением не своего типа:
// булево не true и не false, число не числом – 1С загрузку не начинает (проба 100: S04 в форме – «Error transforming
// XML data», S07 и S11 – «Error converting XDTO data»; проба 105 Z01 – в Configuration.xml). Регистр булева 1С не
// важен, 1 и 0 – тоже булево (Z02–Z05: True, TRUE, 1 – сохранила как true). Тип свойства – по вендорским корпусам
// (xmlLeafTypes; на 7 клиентских – 0 расхождений). Перечисление не из своего набора – тоже (S03 в форме – «Different
// property and XDTO data item», S09 в объекте – «Wrong enumeration value»), с учётом регистра (Z06–Z08): наборы – из
// модели EDT и модели XDTO платформы (проба 103: HEAD у HTTPMethod, RadioButtonType), по тегу (xmlEnumVals).
func xmlValueErrs(x, kind string) []string {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	var out []string
	xmlLeaves(root, kind, func(key, owner, v string) {
		_, prop, _ := strings.Cut(key, "/")
		if vals, ok := xmlEnumVals[kind+":"+prop]; ok && !vals[v] {
			head := "Wrong enumeration value"
			if kind == "form" {
				head = "Different property and XDTO data item"
			}
			can := slices.Sorted(maps.Keys(vals))
			if len(can) > 12 {
				can = append(can[:12], "...")
			}
			out = append(out, head+" ("+owner+": "+prop+" «"+v+"» – можно: "+strings.Join(can, ", ")+")")
			return
		}
		switch xmlLeafTypes[key] {
		case 'b':
			if !strings.EqualFold(v, "true") && !strings.EqualFold(v, "false") && v != "1" && v != "0" {
				head := "Error converting XDTO data"
				if kind == "form" {
					head = "Error transforming XML data"
				}
				out = append(out, head+" ("+owner+": "+prop+" «"+v+"» – только true или false)")
			}
		case 'n':
			if !xmlDecimal(v) {
				out = append(out, "Error converting XDTO data ("+owner+": "+prop+" «"+v+"» – нужно число)")
			}
		}
	})
	return out
}

// formItemsUnread – элементы формы x (черновик p) вида, которого нет (xmlFormItemKinds): 1С пропускает их молча вместе
// с вложенными (проба 100, S06: TextField вместо InputField – поля в базе нет, конфигуратор молчит). Тег свойства с
// опечаткой и свойство другого вида элемента 1С тоже пропускает (S01, S02) – не судим.
func formItemsUnread(p, x string) []string {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	var out []string
	var rec func(e *etree.Element)
	rec = func(e *etree.Element) {
		for _, k := range e.Children {
			if l, _ := etree.Local(e.Tag); l == "ChildItems" {
				if kt, _ := etree.Local(k.Tag); !xmlFormItemKinds[kt] {
					n, _ := k.Get("name")
					out = append(out, p+": элемент «"+n+"» вида "+kt+" – такого вида элемента формы нет, 1С его "+
						"пропустит вместе с вложенными (виды: InputField, LabelField, CheckBoxField, Button, "+
						"UsualGroup, Pages, Page, Table, LabelDecoration, PictureDecoration ...)")
					continue
				}
			}
			rec(k)
		}
	}
	rec(root)
	return out
}
