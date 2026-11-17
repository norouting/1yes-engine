// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/patch.py
//
// Доработка формы «как есть» операциями: нетронутая часть не «плывёт», изменения помечаются сами. Цель (target, into,
// after, before, table) ищется по подписи элемента, заголовку группы, страницы, таблицы, имени таблицы или тексту
// кнопки – без учёта регистра и двоеточия в конце; операции – docstring Python.
package forms

import (
	"fmt"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// PatchError – ошибка операции патча (ValueError у Python).
const PatchError = "PatchError"

func throwPatch(msg string) { py.Throw(PatchError, msg) }

// normS – _norm: без пробелов по краям и двоеточий в конце, нижний регистр, «ё» – «е».
func normS(s any) string {
	x := pyStr(or(s, ""))
	x = strings.TrimRight(strip(x), ":")
	return strings.ReplaceAll(lower(strip(x)), "ё", "е")
}

// TitleOf – title_of: подпись элемента.
func TitleOf(it D) any {
	for _, k := range []string{"field", "check", "memo", "label", "link", "group", "radio"} {
		if v, ok := it.Get(k); ok {
			return v
		}
	}
	return or(get(it, "title"), get(it, "table"))
}

func matches(it D, name any) bool {
	n := normS(name)
	return n != "" && (n == normS(get(it, "name")) || n == normS(TitleOf(it)) || n == normS(get(it, "table")) ||
		n == normS(get(it, "title")))
}

// Walk – walk: fn(item, list, index) для всех элементов, включая вложенные и страницы.
func Walk(lst L, fn func(it D, l L, i int)) {
	for i, x := range append([]any{}, (*lst)...) {
		it := x.(D)
		fn(it, lst, i)
		for _, k := range []string{"row", "col", "items"} {
			if v, ok := it.Get(k); ok {
				Walk(asLOrThrow(v), fn)
			}
		}
		for _, p := range items(getOr(it, "pages", newL())) {
			Walk(asLOrThrow(idx(p, "items")), fn)
		}
	}
}

func asLOrThrow(v any) L {
	if l, ok := v.(L); ok && l != nil {
		return l
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not iterable")
	return nil
}

type hit struct {
	it  D
	lst L
}

func specList(spec D, k string) L {
	v, ok := spec.Get(k)
	if !ok {
		return newL()
	}
	return asLOrThrow(v)
}

func find(spec D, name any, pred func(D) bool) []hit {
	var byName, byTitle []hit
	add := func(it D, lst L) {
		if normS(get(it, "name")) == normS(name) {
			byName = append(byName, hit{it, lst})
		} else {
			byTitle = append(byTitle, hit{it, lst})
		}
	}
	fn := func(it D, lst L, _ int) {
		if matches(it, name) && (pred == nil || pred(it)) {
			add(it, lst)
		}
		for _, pp := range items(getOr(it, "pages", newL())) {
			p := pp.(D)
			n := normS(name)
			if (n == normS(idx(p, "title")) || n == normS(get(p, "name"))) && (pred == nil || pred(p)) {
				add(p, idx(it, "pages").(L))
			}
		}
	}
	Walk(specList(spec, "body"), fn)
	Walk(specList(spec, "footer"), fn)
	if len(byName) > 0 {
		return byName
	}
	return byTitle
}

func markChange(it D, note string, how string) {
	it.Set("change", or(get(it, "change"), how))
	if note != "" && !strings.Contains(pyStr(or(get(it, "note"), "")), note) {
		if gt(it, "note") {
			it.Set("note", pyStr(idx(it, "note"))+"; "+note)
		} else {
			it.Set("note", note)
		}
	}
}

// ApplyPatch – apply_patch: копия спецификации с операциями ops.
func ApplyPatch(spec D, ops L) D {
	spec = deepcopy(spec).(D)
	for n0, opv := range *ops {
		op := opv.(D)
		n := n0 + 1
		kind := get(op, "op")
		noteV := getOr(op, "note", "")
		note := ""
		if truthy(noteV) {
			note = pyStr(noteV)
		}
		where := fmt.Sprintf("операция %d (%s)", n, pyStr(kind))
		switch kind {
		case "add_field":
			src := get(op, "items")
			if !truthy(src) {
				src = newL(idx(op, "item"))
			}
			its := newL()
			for _, x := range items(src) {
				i := x.(D)
				d := with(i, "change", or(get(i, "change"), "new"))
				if truthy(noteV) && !gt(i, "note") {
					d.Set("note", noteV)
				}
				its.Append(d)
			}
			insertItems(spec, op, its, where)
		case "add_columns":
			hits := find(spec, idx(op, "table"), func(it D) bool { return it.Has("table") })
			if len(hits) == 0 {
				throwPatch(where + ": таблица «" + pyStr(idx(op, "table")) + "» не найдена" + why(spec, idx(op, "table")))
			}
			t := hits[0].it
			asCol := func(c any) D {
				if d, ok := c.(D); ok {
					return d
				}
				return newD("title", c)
			}
			var old []D
			for _, c := range items(idx(t, "columns")) {
				old = append(old, asCol(c))
			}
			var nw []D
			for _, c := range items(idx(op, "columns")) {
				nw = append(nw, with(asCol(c), "change", "new"))
			}
			var cols []D
			ell := newD("title", "\u2026")
			if get(op, "focus") != nil {
				focus := num(idx(op, "focus")).Int()
				keep := append([]D{}, old[:clampSlice(focus, len(old))]...)
				ref := or(get(op, "after"), get(op, "before"))
				ix := -1
				for i, c := range keep {
					if truthy(ref) && normS(idx(c, "title")) == normS(ref) {
						ix = i
						break
					}
				}
				if truthy(ref) && ix < 0 {
					var refOld D
					for _, c := range old {
						if normS(idx(c, "title")) == normS(ref) {
							refOld = c
							break
						}
					}
					if refOld == nil {
						throwPatch(where + ": колонка «" + pyStr(ref) + "» не найдена в «" + pyStr(idx(op, "table")) + "»")
					}
					keep = append(keep, refOld)
					ix = len(keep) - 1
				}
				if ix >= 0 {
					pos := ix
					if gt(op, "after") {
						pos = ix + 1
					}
					cols = append(append(append([]D{}, keep[:pos]...), nw...), keep[pos:]...)
					if len(old) > len(keep) {
						cols = append(cols, ell)
					}
				} else {
					cols = append([]D{}, keep...)
					if num(len(old)).Gt(num(idx(op, "focus"))) {
						cols = append(cols, ell)
					}
					cols = append(cols, nw...)
				}
			} else {
				ref := or(get(op, "after"), get(op, "before"))
				pos := len(old)
				if truthy(ref) {
					ix := -1
					for i, c := range old {
						if normS(idx(c, "title")) == normS(ref) {
							ix = i
							break
						}
					}
					if ix < 0 {
						var ts []string
						for _, c := range old {
							ts = append(ts, sadd(idx(c, "title"), ""))
						}
						throwPatch(where + ": колонка «" + pyStr(ref) + "» не найдена в «" + pyStr(idx(op, "table")) + "»: " +
							strings.Join(ts, ", "))
					}
					pos = ix
					if gt(op, "after") {
						pos = ix + 1
					}
				}
				cols = append(append(append([]D{}, old[:pos]...), nw...), old[pos:]...)
			}
			t.Set("columns", lOf(cols))
			markChange(t, note, "changed")
			t.Set("rows", newL())
		case "add_button":
			b := with(asD(idx(op, "button")), "change", "new")
			if truthy(noteV) {
				b.Set("note", noteV)
			}
			ref := or(get(op, "after"), get(op, "before"))
			target := setdefaultL(spec, "commands")
			if truthy(ref) {
				var rows []D
				Walk(specList(spec, "body"), func(it D, _ L, _ int) {
					if it.Has("buttons") {
						rows = append(rows, it)
					}
				})
				lists := []L{asL(idx(spec, "commands"))}
				for _, r := range rows {
					lists = append(lists, asL(idx(r, "buttons")))
				}
				found := false
				for _, lst := range lists {
					for _, x := range *lst {
						if normS(btnText(x.(D))) == normS(ref) {
							target, found = lst, true
							break
						}
					}
					if found {
						break
					}
				}
				if !found {
					throwPatch(where + ": кнопка «" + pyStr(ref) + "» не найдена" + why(spec, ref))
				}
				ix := 0
				for i, x := range *target {
					if normS(btnText(x.(D))) == normS(ref) {
						ix = i
						break
					}
				}
				if gt(op, "after") {
					ix++
				}
				target.Insert(ix, b)
			} else {
				pos := target.Len()
				for pos > 0 && gt((*target)[pos-1].(D), "right") {
					pos--
				}
				target.Insert(pos, b)
			}
		case "add_page":
			var sets []D
			Walk(specList(spec, "body"), func(it D, _ L, _ int) {
				if it.Has("pages") {
					sets = append(sets, it)
				}
			})
			if gt(op, "pages") {
				var keep []D
				for _, s := range sets {
					for _, p := range items(idx(s, "pages")) {
						if normS(idx(p, "title")) == normS(idx(op, "pages")) {
							keep = append(keep, s)
							break
						}
					}
				}
				sets = keep
			}
			pitems := newL()
			for _, i := range items(getOr(op, "items", newL())) {
				pitems.Append(dcopy(i.(D)))
			}
			page := newD("title", idx(op, "title"), "items", pitems)
			if len(sets) == 0 {
				extra := ""
				if gt(op, "pages") {
					extra = " со страницей «" + pyStr(idx(op, "pages")) + "»"
				}
				throwPatch(where + ": на форме нет вкладок" + extra)
			}
			pages := asL(idx(sets[0], "pages"))
			pages.Append(page)
			for _, i := range *pitems {
				markChange(i.(D), note, "new")
			}
			if gt(op, "active") {
				sets[0].Set("active", pages.Len()-1)
			}
		case "show_page":
			var sets []D
			Walk(specList(spec, "body"), func(it D, _ L, _ int) {
				if it.Has("pages") {
					sets = append(sets, it)
				}
			})
			done := false
			for _, ps := range sets {
				for i, p := range items(idx(ps, "pages")) {
					n := normS(idx(op, "page"))
					if n == normS(idx(p, "title")) || n == normS(get(p.(D), "name")) {
						ps.Set("active", i)
						done = true
						break
					}
				}
				if done {
					break
				}
			}
			if !done {
				throwPatch(where + ": страница «" + pyStr(idx(op, "page")) + "» не найдена" + why(spec, idx(op, "page")))
			}
		case "set", "mark", "hide":
			hits := find(spec, idx(op, "target"), nil)
			cmds := specList(spec, "commands")
			for _, b := range *cmds {
				if normS(btnText(b.(D))) == normS(idx(op, "target")) {
					hits = append(hits, hit{b.(D), cmds})
				}
			}
			hits = append(hits, findButtons(spec, idx(op, "target"))...)
			if len(hits) == 0 {
				if kind == "hide" && why(spec, idx(op, "target")) != "" {
					continue
				}
				throwPatch(where + ": элемент «" + pyStr(idx(op, "target")) + "» не найден" + why(spec, idx(op, "target")))
			}
			for _, h := range hits {
				if kind == "hide" {
					h.lst.Remove(h.it)
					continue
				}
				if kind == "set" {
					for k, v := range orD(getOr(op, "props", newD())).All() {
						h.it.Set(k, v)
					}
					if isBoolFalse(get(op, "mark")) {
						continue
					}
				}
				markChange(h.it, note, "changed")
			}
		default:
			throwPatch(where + ": неизвестная операция")
		}
	}
	for _, k := range []string{"body", "footer"} {
		if spec.Has(k) {
			spec.Set(k, prune(asLOrThrow(idx(spec, k))))
		}
	}
	return spec
}

// btnText – _btn: текст кнопки; у кнопки-иконки – её название из подсказки.
func btnText(b D) any { return or(or(get(b, "button"), get(b, "note")), "") }

// why – _why: почему элемента нет – его скрыла платформа при сборке «как есть».
func why(spec D, name any) string {
	for _, hh := range items(getOr(spec, "auto_hidden", newL())) {
		h := hh.(D)
		n := normS(name)
		if n == normS(get(h, "name")) || n == normS(get(h, "title")) {
			return " – скрыт автоматически: " + pyStr(idx(h, "why")) +
				" (значения опций – forms.py profile; сценарий – functional_options холста или --fo)"
		}
	}
	return ""
}

func findButtons(spec D, name any) []hit {
	var hits []hit
	fn := func(it D, _ L, _ int) {
		for _, b := range items(getOr(it, "buttons", newL())) {
			if normS(btnText(b.(D))) == normS(name) {
				hits = append(hits, hit{b.(D), idx(it, "buttons").(L)})
			}
		}
	}
	Walk(specList(spec, "body"), fn)
	Walk(specList(spec, "footer"), fn)
	return hits
}

// prune – _prune: группа, ряд кнопок или страница без видимых элементов не показываются.
func prune(lst L) L {
	out := newL()
	for _, x := range *lst {
		it := x.(D)
		for _, k := range []string{"row", "col", "items"} {
			if v, ok := it.Get(k); ok {
				it.Set(k, prune(asLOrThrow(v)))
			}
		}
		if it.Has("pages") {
			pages := asL(idx(it, "pages"))
			var active any
			a := gn(it, "active", 0).Int()
			if pages.Len() > 0 && a < pages.Len() {
				active = pages.At(a)
			}
			for _, pg := range *pages {
				pg.(D).Set("items", prune(asLOrThrow(idx(pg, "items"))))
			}
			kept := newL()
			for _, pg := range *pages {
				if truthy(idx(pg, "items")) {
					kept.Append(pg)
				}
			}
			it.Set("pages", kept)
			ai := 0
			for i, pg := range *kept {
				if active != nil && pg.(D) == active.(D) {
					ai = i
					break
				}
			}
			it.Set("active", ai)
		}
		empty := false
		for _, k := range []string{"buttons", "row", "col", "pages"} {
			if v, ok := it.Get(k); ok && !truthy(v) {
				empty = true
				break
			}
		}
		empty = empty || (it.Has("group") && !gt(it, "items"))
		if empty && !gt(it, "change") {
			continue
		}
		out.Append(it)
	}
	return out
}

func insertItems(spec D, op D, its L, where string) {
	ref := or(get(op, "after"), get(op, "before"))
	scope := asLOrThrow(idx(spec, "body"))
	if gt(op, "into") {
		hits := find(spec, idx(op, "into"), func(it D) bool { return it.Has("items") || it.Has("group") })
		if len(hits) == 0 {
			throwPatch(where + ": группа/страница «" + pyStr(idx(op, "into")) + "» не найдена" + why(spec, idx(op, "into")))
		}
		scope = asLOrThrow(idx(hits[0].it, "items"))
	}
	if truthy(ref) {
		placed := false
		Walk(scope, func(it D, lst L, _ int) {
			if !placed && matches(it, ref) {
				pos := lst.Index(it)
				if gt(op, "after") {
					pos++
				}
				*lst = append((*lst)[:pos], append(append([]any{}, (*its)...), (*lst)[pos:]...)...)
				placed = true
			}
		})
		if !placed {
			in := ""
			if gt(op, "into") {
				in = " в «" + pyStr(idx(op, "into")) + "»"
			}
			throwPatch(where + ": элемент «" + pyStr(ref) + "» не найден" + in + why(spec, ref))
		}
		return
	}
	target := scope
	for target.Len() == 1 && (has((*target)[0], "col") || has((*target)[0], "row")) {
		t0 := (*target)[0].(D)
		var next any = get(t0, "col")
		if !truthy(next) {
			row := asLOrThrow(idx(t0, "row"))
			next = get(row.At(-1).(D), "col")
			if !truthy(next) {
				next = idx(t0, "row")
			}
		}
		target = asLOrThrow(next)
	}
	target.Append((*its)...)
}

func nm(it D) string {
	if gt(it, "name") {
		return " [" + pyStr(idx(it, "name")) + "]"
	}
	return ""
}

// Outline – outline: текстовое дерево FormSpec – агенту видеть структуру «как есть» и имена для патча.
func Outline(spec D) string {
	var cmds []string
	for _, bb := range items(getOr(spec, "commands", newL())) {
		b := bb.(D)
		s := pyStr(get(b, "button"))
		if !gt(b, "button") {
			s = "[" + pyStr(getOr(b, "note", "иконка")) + "]"
		}
		if gt(b, "menu") {
			s += "▾"
		}
		cmds = append(cmds, s)
	}
	out := []string{"«" + pyStr(getOr(spec, "title", "")) + "»", "  команды: " + strings.Join(cmds, " | ")}
	if gt(spec, "navigation") {
		var ns []string
		for _, x := range items(idx(spec, "navigation")) {
			ns = append(ns, sadd(x, ""))
		}
		out = append(out, "  навигация: "+strings.Join(ns, " | "))
	}
	var rec func(lst any, ind int)
	rec = func(lst any, ind int) {
		for _, x := range items(lst) {
			it := x.(D)
			k := KindOf(it)
			pad := strings.Repeat("  ", ind)
			switch {
			case k == "row" || k == "col":
				a := "↕"
				if k == "row" {
					a = "↔"
				}
				out = append(out, pad+a)
				rec(idx(it, k), ind+1)
			case k == "group":
				s := pad + "группа «" + pyStr(idx(it, "group")) + "»"
				if gt(it, "collapsed") {
					s += " (свёрнута)"
				}
				out = append(out, s+nm(it))
				rec(getOr(it, "items", newL()), ind+1)
			case k == "pages" && gt(it, "switch"):
				act := gn(it, "active", 0).Int()
				pages := asL(idx(it, "pages"))
				out = append(out, pad+"страницы без закладок (переключает код), показана «"+
					pyStr(idx(pages.At(act), "title"))+"»:")
				for i, pp := range *pages {
					p := pp.(D)
					s := pad + "  страница «" + pyStr(idx(p, "title")) + "» [" + pyStr(getOr(p, "name", "")) + "]"
					if i == act {
						s += " ← показана"
					}
					out = append(out, s)
					rec(idx(p, "items"), ind+2)
				}
			case k == "pages":
				for _, pp := range items(idx(it, "pages")) {
					p := pp.(D)
					out = append(out, pad+"вкладка «"+pyStr(idx(p, "title"))+"» ["+pyStr(getOr(p, "name", ""))+"]")
					rec(idx(p, "items"), ind+1)
				}
			case k == "table":
				var cs []string
				for _, c := range items(idx(it, "columns")) {
					if d, ok := c.(D); ok {
						cs = append(cs, sadd(idx(d, "title"), ""))
					} else {
						cs = append(cs, sadd(c, ""))
					}
				}
				out = append(out, pad+"таблица «"+pyStr(or(get(it, "title"), ""))+"» ["+pyStr(idx(it, "table"))+"]: "+
					strings.Join(cs, ", "))
			case k == "buttons":
				var bs []string
				for _, b := range items(idx(it, "buttons")) {
					bs = append(bs, sadd(btnText(b.(D)), ""))
				}
				out = append(out, pad+"кнопки: "+strings.Join(bs, " | "))
			default:
				extra := ""
				if k == "field" {
					extra = ": " + pyStr(get(it, "type"))
				}
				if gt(it, "nolabel") {
					extra += " (без подписи)"
				}
				if gt(it, "disabled") {
					extra += " (недоступно)"
				} else if gt(it, "readonly") {
					extra += " (только просмотр)"
				}
				out = append(out, pad+k+" «"+pyStr(TitleOf(it))+"»"+nm(it)+extra)
			}
		}
	}
	rec(getOr(spec, "body", newL()), 1)
	if gt(spec, "footer") {
		out = append(out, "  подвал:")
		rec(idx(spec, "footer"), 2)
	}
	var hidden []D
	for _, hh := range items(getOr(spec, "auto_hidden", newL())) {
		h := hh.(D)
		if !strings.HasPrefix(sadd(idx(h, "why"), ""), "внутри скрытого") {
			hidden = append(hidden, h)
		}
	}
	if len(hidden) > 0 {
		out = append(out, fmt.Sprintf("\n  скрыто платформой (%d, вложенные не перечислены):", len(hidden)))
		for i, h := range hidden {
			if i >= 60 {
				break
			}
			out = append(out, "    ["+pyStr(idx(h, "name"))+"] – "+pyStr(idx(h, "why")))
		}
		if len(hidden) > 60 {
			out = append(out, fmt.Sprintf("    \u2026 ещё %d", len(hidden)-60))
		}
	}
	return strings.Join(out, "\n")
}
