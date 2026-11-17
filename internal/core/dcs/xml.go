// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
//
// Package dcs – схема компоновки данных (СКД) отчёта и тексты запросов 1С: варианты настроек и пользовательские
// настройки для формы отчёта (Schema, ParseSettings, UserItems), типы колонок запросов (QueryTypes), разбор запроса
// для исполнения по строкам (Select, Statements, Expression), маски и части текста запроса (Qmask, QsParts, QsHead,
// ExtFields), перевод выражений компоновки во встроенный язык (BslExpr).
//
// Позиции в тексте запроса (QsParts, маски) – байтовые смещения строки Go: маски Mask, Qmask, Qbmask сохраняют длину
// в байтах (символ внутри скобок, строки, комментария – столько пробелов, сколько в нём байтов), поэтому позиция в
// маске – позиция в тексте. У Python маска – символ на символ; дамп стенда переводит позиции в символы.
package dcs

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

const (
	// XSI – атрибут xsi:type.
	XSI = "{http://www.w3.org/2001/XMLSchema-instance}type"
	// NIL – атрибут xsi:nil.
	NIL = "{http://www.w3.org/2001/XMLSchema-instance}nil"
)

// Ln – _ln: имя тега без пространства имён.
func Ln(el *etree.Element) string {
	if l, ok := etree.Local(el.Tag); ok {
		return l
	}
	return el.Tag
}

// Kid – _kid: первый дочерний элемент с именем name; el nil – nil.
func Kid(el *etree.Element, name string) *etree.Element {
	if el == nil {
		return nil
	}
	for _, c := range el.Children {
		if Ln(c) == name {
			return c
		}
	}
	return nil
}

// Kids – _kids: дочерние элементы с именем name по порядку; el nil – пусто.
func Kids(el *etree.Element, name string) []*etree.Element {
	if el == nil {
		return nil
	}
	var out []*etree.Element
	for _, c := range el.Children {
		if Ln(c) == name {
			out = append(out, c)
		}
	}
	return out
}

// Text – _text(el, name): текст дочернего элемента без пробелов по краям; ok = false – элемента нет (default None).
func Text(el *etree.Element, name string) (string, bool) {
	c := Kid(el, name)
	if c == nil {
		return "", false
	}
	return py.Strip(c.Text), true
}

// TextS – _text(el, name) or "".
func TextS(el *etree.Element, name string) string {
	s, _ := Text(el, name)
	return s
}

// langKey – ключ словаря по языку: _text(i, "lang") бывает None (элемента lang нет) и "" – разные ключи.
type langKey struct {
	s    string
	none bool
}

// Local – _local: строка на русском из LocalStringType (или простой текст); el nil – "".
func Local(el *etree.Element) string {
	if el == nil {
		return ""
	}
	items := Kids(el, "item")
	if len(items) == 0 {
		return py.Strip(el.Text)
	}
	by := py.NewDict[langKey, string]()
	for _, i := range items {
		l, ok := Text(i, "lang")
		by.Set(langKey{l, !ok}, TextS(i, "content"))
	}
	if v, ok := by.Get(langKey{s: "ru"}); ok {
		return v
	}
	return by.Values()[0]
}

var (
	xsTypes = map[string]bool{"decimal": true, "string": true, "boolean": true, "dateTime": true}
	v8Types = map[string]bool{"StandardPeriod": true, "StandardBeginningDate": true, "ValueListType": true,
		"UUID": true, "TypeDescription": true, "ValueStorage": true}
)

// Vtypes – _vtypes: типы значения (valueType) → типы как в Form.xml (cfg:CatalogRef.X, xs:string ...): префикс
// пространства имён в макете бывает любым (d5p1:CatalogRef.X).
func Vtypes(el *etree.Element) []string {
	out := []string{}
	if el == nil {
		return out
	}
	for _, t := range el.Children {
		if Ln(t) != "Type" || t.Text == "" {
			continue
		}
		local := rpartition(py.Strip(t.Text), ":")
		switch {
		case xsTypes[local]:
			out = append(out, "xs:"+local)
		case v8Types[local]:
			out = append(out, "v8:"+local)
		default:
			out = append(out, "cfg:"+local)
		}
	}
	return out
}

// Avail – _avail: доступные значения (availableValue) → [(элемент значения, представление)]; nil – не заданы.
func Avail(el *etree.Element) []base.AvailValue {
	var out []base.AvailValue
	for _, a := range Kids(el, "availableValue") {
		out = append(out, base.AvailValue{V: Kid(a, "value"), Pres: Local(Kid(a, "presentation"))})
	}
	return out
}

// xsiType – el.get(XSI) or "".
func xsiType(el *etree.Element) string {
	v, _ := el.Get(XSI)
	return v
}

// rpartition – s.rpartition(sep)[2].
func rpartition(s, sep string) string {
	for i := len(s) - len(sep); i >= 0; i-- {
		if s[i:i+len(sep)] == sep {
			return s[i+len(sep):]
		}
	}
	return s
}

// lastSplit – s.split(sep)[-1].
func lastSplit(s, sep string) string { return rpartition(s, sep) }
