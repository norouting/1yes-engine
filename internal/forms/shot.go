// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/shot.py, engine/reference/shotmerge.py (_flatten, norm, page_key – их берут shot и compare)
//
// Эталон form-shot для инструмента форм: параметры эталона (опции базы, права, режим, данные, ширина кадра) для формы
// «как есть» и разбор документа эталона. Слияние структуры формы с местами на кадрах – internal/reference (Merge).
package forms

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reShotWS    = pyre.MustCompile("[\\s\u00a0\u202f]+", 0)
	rePageCnt   = pyre.MustCompile(` \(\d*\)$`, 0)
	reRunStart  = pyre.MustCompile(`start=(\d{4}-\d\d-\d\d)`, 0)
	reSpace1    = pyre.MustCompile(`\s`, 0)
	reDigit     = pyre.MustCompile(`\d`, 0)
	reShotDate  = pyre.MustCompile(`\d\d\.\d\d\.\d{4}(?:\s+\d\d?:\d\d(?::\d\d)?)?`, 0)
	reEnumRefT  = pyre.MustCompile(`(?:cfg:)?EnumRef\.`, 0)
	reFormatKey = map[string]*pyre.Regexp{}
	shotBool    = map[string]bool{"да": true, "нет": false, "истина": true, "ложь": false, "true": true, "false": false}
	shotStd     = map[string][]string{"Number": {"xs:string"}, "Date": {"xs:dateTime"}, "Code": {"xs:string"},
		"Description": {"xs:string"}, "Posted": {"xs:boolean"}, "DeletionMark": {"xs:boolean"}}
)

func init() {
	for _, k := range []string{"БЛ", "BF", "БИ", "BT"} {
		reFormatKey[k] = pyre.MustCompile(`(?:^|;)\s*`+k+`\s*=\s*'([^']*)'`, 0)
	}
}

// ShotNorm – shotmerge.norm: текст для сравнения без регистра, пробелов (и неразрывных) и двоеточия подписи в конце.
func ShotNorm(s any) string {
	return strings.TrimRight(py.Lower(reShotWS.Sub("", pyStr(or(s, "")), 0)), ":")
}

// ShotPageKey – shotmerge.page_key: заголовок закладки без счётчика « (N)», который рисует платформа.
func ShotPageKey(s any) string {
	return py.Lower(rePageCnt.Sub("", py.Strip(pyStr(or(s, ""))), 0))
}

// shotRec – запись shotmerge._flatten: элемент, индекс родителя (-1 – None), страницы предков, внутри командной
// панели, подменю, таблицы, свёрнутой группы.
type shotRec struct {
	el                       D
	parent                   int
	pages                    [][2]any
	bar, menu, table, folded bool
}

// shotFlatten – shotmerge._flatten: элементы документа эталона в порядке обхода.
func shotFlatten(top any) []*shotRec {
	var out []*shotRec
	var walk func(lst any, parent int, pages [][2]any, bar, menu, table, folded bool)
	walk = func(lst any, parent int, pages [][2]any, bar, menu, table, folded bool) {
		for _, e := range items(lst) {
			el := asD(e)
			k := len(out)
			out = append(out, &shotRec{el, parent, pages, bar, menu, table, folded})
			view := getOr(el, "view", "")
			kids := or(get(el, "children"), newL())
			if pyEq(view, "Страницы") {
				for _, pg := range items(kids) {
					j := len(out)
					out = append(out, &shotRec{asD(pg), k, pages, bar, menu, table, folded})
					np := append(append([][2]any{}, pages...), [2]any{idx(el, "name"), idx(pg, "name")})
					walk(or(get(pg, "children"), newL()), j, np, bar, menu, table, folded)
				}
			} else {
				walk(kids, k, pages, bar || pyEq(view, "Командная панель"), menu || pyEq(view, "Подменю"),
					table || pyEq(get(el, "kind"), "table"), folded || isFalse(get(el, "opened")))
			}
		}
	}
	walk(top, -1, nil, false, false, false, false)
	return out
}

// LoadReference – load_reference: «<каталог прогона>/<режим>» или «.../<режим>.elements.json» → (документ эталона,
// режим, каталог базы кадров). Нет эталона – ValueError.
func LoadReference(path string) (D, string, string) {
	p := path
	if !strings.HasSuffix(filepath.Base(p), ".elements.json") {
		p = filepath.Join(filepath.Dir(p), filepath.Base(p)+".elements.json")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		py.Throw("ValueError", "нет эталона "+p+": снимите форму form-shot.sh или укажите <каталог прогона>/<режим>")
	}
	v := mustLoads(strings.TrimPrefix(string(data), "\ufeff"))
	doc, ok := v.(D)
	if !ok {
		py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute 'setdefault'")
	}
	mode := strings.TrimSuffix(filepath.Base(p), ".elements.json")
	res := resolvePath(p)
	run := filepath.Dir(res)
	if !doc.Has("object") {
		doc.Set("object", filepath.Base(filepath.Dir(run)))
	}
	// дата сеанса 1С – день прогона на стенде (первая строка run.log: start=ГГГГ-ММ-ДДTчч:мм:сс)
	if b, err := os.ReadFile(filepath.Join(run, "run.log")); err == nil {
		s := strings.ToValidUTF8(strings.TrimPrefix(string(b), "\ufeff"), "\ufffd")
		if m := reRunStart.Search(py.Slice(s, 0, 500)); m != nil && !doc.Has("session_date") {
			doc.Set("session_date", m.Group(1))
		}
	}
	return doc, mode, filepath.Dir(filepath.Dir(run))
}

// resolvePath – Path.resolve(): абсолютный путь без ссылок (нет файла – как есть, абсолютным).
func resolvePath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(a); err == nil {
		return r
	}
	return a
}

// FormOf – form_of: имя формы эталона «Документ.X.Форма.Y» → Y; общая форма – как есть.
func FormOf(doc D) string {
	f := strOf(or(get(doc, "form"), ""))
	if source.CommonForm(f) != "" {
		return f
	}
	parts := strings.Split(f, ".")
	if len(parts) >= 4 {
		return parts[3]
	}
	return ""
}

// DefaultNamed – default_named: эталон основной формы объекта без своей формы («Тип.Имя.Форма»).
func DefaultNamed(doc D) bool {
	parts := strings.Split(strOf(or(get(doc, "form"), "")), ".")
	return len(parts) == 3 && (parts[2] == "Форма" || parts[2] == "Form")
}

// BaseOf – base_of: объект эталона «Тип.Имя» из имени формы, у общей формы – каталог прогона.
func BaseOf(doc D) string {
	f := strOf(or(get(doc, "form"), ""))
	if source.CommonForm(f) != "" {
		return strOf(or(get(doc, "object"), ""))
	}
	parts := strings.Split(f, ".")
	return strings.Join(parts[:min(2, len(parts))], ".")
}

// formatBool – _format_bool: булево по формату поля (БЛ/BF – текст Ложь, БИ/BT – текст Истина); ok=false – нет.
func formatBool(fmtS any, text string) (bool, bool) {
	f := strOf(or(fmtS, ""))
	for _, kv := range []struct {
		k string
		v bool
	}{{"БЛ", false}, {"BF", false}, {"БИ", true}, {"BT", true}} {
		if m := reFormatKey[kv.k].Search(f); m != nil && ShotNorm(m.Group(1)) == ShotNorm(text) {
			return kv.v, true
		}
	}
	return false, false
}

// dataValue – _data_value: показанный текст поля → значение данных сценария; why != "" – почему нет.
func dataValue(text string, types []string, binding D) (any, string) {
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	for _, c := range items(get(binding, "choices")) {
		pres, xtype, raw := strOf(at(c, 0)), strOf(at(c, 1)), strOf(at(c, 2))
		if pres != "" && ShotNorm(pres) == ShotNorm(text) {
			switch {
			case xtype == "DesignTimeRef" && strings.Contains(raw, ".EnumValue."):
				return raw[strings.LastIndex(raw, ".")+1:], ""
			case xtype == "decimal" || xtype == "string":
				return raw, ""
			case xtype == "boolean":
				if raw == "true" {
					return "Да", ""
				}
				return "Нет", ""
			}
			return "заполнено: " + pres, ""
		}
	}
	switch {
	case t == "xs:boolean":
		b, ok := shotBool[py.Lower(py.Strip(text))]
		if !ok {
			b, ok = formatBool(get(binding, "format"), text)
		}
		if !ok {
			return nil, "«" + text + "» не булево"
		}
		if b {
			return "Да", ""
		}
		return "Нет", ""
	case t == "xs:decimal":
		s := strings.ReplaceAll(reSpace1.Sub("", text, 0), ",", ".")
		if s == "" {
			return "", ""
		}
		if exc := catchPy(func() { py.ParseFloat(s) }, "ValueError"); exc != nil {
			return nil, "«" + text + "» не число"
		}
		return s, ""
	case t == "xs:dateTime":
		if reDigit.Search(text) == nil {
			return "", "" // пустая дата: в поле – маска «  .  .    »
		}
		if reShotDate.FullMatch(py.Strip(text)) != nil {
			return py.Strip(text), ""
		}
		return nil, "«" + text + "» не дата"
	case t == "xs:string" || reEnumRefT.Match(t) != nil || (t != "" && strings.Contains(t, "Ref.")):
		return text, ""
	}
	if py.Strip(text) != "" { // составной или неизвестный тип
		return "заполнено: " + text, ""
	}
	return "", ""
}

// ScenarioInputs – scenario_inputs: входы сборки «как есть», как у формы эталона: {"existing", "rights", "fo",
// "fo_source", "data", "width", "height", "session_date", "notes"}.
func ScenarioInputs(doc D, mode, baseDir, formXML string, m *meta.Meta) D {
	notes := newL()
	data := newD()
	out := newD("rights", newD("*", "full"), "fo", newD(), "data", data, "notes", notes)
	if mode == "new" {
		out.Set("existing", false)
	} else if mode == "first" || strings.HasPrefix(mode, "ref-") {
		out.Set("existing", true)
	}
	opts := filepath.Join(baseDir, "options.json")
	if b, err := os.ReadFile(opts); err == nil {
		o := mustLoads(string(b))
		fo := newD()
		for k, v := range asD(or(get(o, "values"), newD())).All() {
			if _, ok := v.(bool); ok {
				fo.Set(k, v)
			}
		}
		out.Set("fo", fo)
		out.Set("fo_source", "база кадров "+pyStr(getOr(o, "base", ""))+" ("+
			py.Slice(strOf(or(get(o, "read_at"), "")), 0, 10)+")")
	} else {
		notes.Append("опции базы не сняты (нет " + opts + "): form-shot.sh <база> --options <repo>")
	}
	for _, f := range items(get(doc, "frames")) {
		if pyEq(get(f, "frame"), mode) && truthy(get(f, "size")) {
			size := get(f, "size")
			out.Set("width", at(size, 0))
			out.Set("height", at(size, 1))
			break
		}
	}
	if v := get(doc, "session_date"); truthy(v) {
		out.Set("session_date", v)
	}
	binds := Bindings(formXML)
	main := get(or(get(binds, ""), newD()), "path")
	skipped := map[string][]string{}
	for _, rec := range shotFlatten(or(get(doc, "items"), newL())) {
		el := rec.el
		_, hasText := el.Get("text")
		_, hasData := el.Get("data")
		if !pyEq(get(el, "kind"), "field") || truthy(get(el, "column")) || rec.table || (!hasText && !hasData) {
			continue
		}
		var bv any
		if nm, ok := get(el, "name").(string); ok {
			bv = get(binds, nm)
		}
		if !truthy(bv) {
			skipped["nobind"] = append(skipped["nobind"], pyStr(idx(el, "name")))
			continue
		}
		b := asD(bv)
		parts := strings.Split(strOf(idx(b, "path")), ".")
		if !pyEq(parts[0], main) || len(parts) != 2 {
			k := "path"
			if len(parts) == 1 {
				k = "form"
			}
			skipped[k] = append(skipped[k], pyStr(idx(el, "name")))
			continue
		}
		attr := parts[1]
		if data.Has(attr) {
			continue
		}
		var types []string
		if a, ok := m.Attrs.Get(attr); ok && a != nil {
			types = a.Types
		} else {
			types = shotStd[attr]
		}
		ui := asD(or(get(el, "ui"), newD()))
		var text string
		switch uv, hasUV := ui.Get("value"); {
		case ui.Has("checked"):
			text = "Нет"
			if truthy(idx(ui, "checked")) {
				text = "Да"
			}
		case hasUV && uv != nil && (truthy(uv) || !truthy(get(el, "text"))):
			// в поле ввода – текст редактирования; пустой при непустом отображаемом – берётся отображаемое
			text = strOf(uv)
		default:
			if tv := get(el, "text"); tv != nil {
				text = strOf(tv)
			} else {
				text = strOf(or(get(el, "data"), ""))
			}
		}
		value, why := dataValue(text, types, b)
		if why != "" {
			skipped["type"] = append(skipped["type"], attr+": "+why)
			continue
		}
		data.Set(attr, value)
	}
	labels := [][2]string{{"form", "реквизиты формы (их ставит код)"}, {"path", "путь через таблицу или ссылку"},
		{"type", "текст не переводится в тип"}, {"nobind", "поле без пути к данным"}}
	for _, kv := range labels {
		lst := skipped[kv[0]]
		if len(lst) == 0 {
			continue
		}
		s := "не перенесено в данные – " + kv[1] + ": " + strings.Join(lst[:min(len(lst), 10)], ", ")
		if len(lst) > 10 {
			s += " и ещё " + strconv.Itoa(len(lst)-10)
		}
		notes.Append(s)
	}
	return out
}
