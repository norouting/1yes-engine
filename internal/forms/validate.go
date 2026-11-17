// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/validate.py
//
// Проверка холста редактора форм 1Yes против контракта редактора (2s-frontend reactFlowForms): errors – на этом
// редактор ломается (белый экран, «зависший» узел, неработающие действия); warns – прототип будет выглядеть неряшливо
// (наложения, обрезанный текст, узел у края родителя).
package forms

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/1yes-pro/engine/internal/py"
)

var (
	vKnown = []string{"form", "tabs", "table", "primaryAction", "secondaryAction", "text", "link", "title", "group",
		"input", "comment", "checkbox", "radio", "switch", "segmentTabs", "image", "transparent", "sheet"}
	vContainers = []string{"form", "tabs", "group", "transparent"}
	vVolatile   = []string{"selected", "dragging", "resizing", "measured", "zIndex"}
)

// pyFloat – float(v): число, строка с числом; иначе ValueError или TypeError.
func pyFloat(v any) float64 {
	if n, ok := numOf(v); ok {
		return n.V
	}
	if s, ok := v.(string); ok {
		f, ok := parseFloat(s)
		if !ok {
			py.Throw("ValueError", "could not convert string to float: "+py.ReprStr(s))
		}
		return f
	}
	py.Throw("TypeError", "float() argument must be a string or a real number, not '"+typeName(v)+"'")
	return 0
}

func vSize(n D) (float64, float64) {
	m := orD(get(n, "measured"))
	w := or(or(get(n, "width"), get(m, "width")), 0)
	h := or(get(n, "height"), get(m, "height"))
	if !truthy(h) && pyEq(get(n, "type"), "table") {
		rows := get(orD(get(n, "data")), "rows")
		if !truthy(rows) {
			rows = newL(newL())
		}
		k := 1
		if pyLen(rows) > 1 {
			k = pyLen(pyIndex(rows, 1)) + 1
		}
		h = 32*k + 6
	}
	return pyFloat(w), pyFloat(or(h, 0))
}

func vLabel(n D) string {
	d := orD(get(n, "data"))
	return pyStr(get(n, "type")) + " «" + py.Slice(pyStr(getOr(d, "text", "")), 0, 24) + "»"
}

// idKey – ключ значения для множества и словаря Python (1, 1.0 и True – один ключ).
func idKey(v any) string {
	if n, ok := numOf(v); ok {
		return "n:" + strconv.FormatFloat(n.V, 'g', -1, 64)
	}
	switch x := v.(type) {
	case string:
		return "s:" + x
	case nil:
		return "None"
	}
	return "r:" + pyRepr(v)
}

func fmt0f(v any) string { return strconv.FormatFloat(num(v).V, 'f', 0, 64) }

// Validate – validate(nodes, generated): ошибки и предупреждения холста.
func Validate(nodes L, generated bool) ([]string, []string) {
	var errors, warns []string
	ns := make([]D, nodes.Len())
	for i, x := range *nodes {
		ns[i] = x.(D)
	}
	ids := map[string]bool{}
	for _, n := range ns {
		ids[idKey(idx(n, "id"))] = true
	}
	if len(ids) != len(ns) {
		errors = append(errors, "повторяющиеся id")
	}
	pos := map[string]int{}
	byid := map[string]D{}
	for i, n := range ns {
		k := idKey(idx(n, "id"))
		pos[k] = i
		byid[k] = n
	}
	for i, n := range ns {
		t, d, p := get(n, "type"), orD(get(n, "data")), get(n, "parentId")
		ts, _ := t.(string)
		if !slices.Contains(vKnown, ts) || t == nil {
			errors = append(errors, pyStr(idx(n, "id"))+": неизвестный тип "+pyStr(t))
		}
		if !pyEq(get(d, "type"), t) {
			errors = append(errors, vLabel(n)+": data.type ≠ type")
		}
		if generated {
			var vol []string
			for _, k := range vVolatile {
				if n.Has(k) {
					vol = append(vol, k)
				}
			}
			if len(vol) > 0 {
				slices.Sort(vol)
				errs := make([]any, len(vol))
				for j, v := range vol {
					errs[j] = v
				}
				warns = append(warns, vLabel(n)+": служебные ключи "+pyRepr(errs))
			}
		}
		if ts == "table" {
			rows := items(or(get(d, "rows"), newL()))
			bad := len(rows) < 2
			if !bad {
				bad = len(rows) != pyLen(rows[0])+1
			}
			if !bad {
				lens := map[int]bool{}
				for _, c := range rows[1:] {
					lens[pyLen(c)] = true
				}
				bad = len(lens) > 1
			}
			if bad {
				errors = append(errors, vLabel(n)+": rows не в формате «шапка + по массиву на колонку»")
			}
		}
		if ts == "sheet" {
			ncol, nrow := pyLen(or(get(d, "columns"), newL())), pyLen(or(get(d, "rows"), newL()))
			if !isL(get(d, "cells")) {
				errors = append(errors, vLabel(n)+": нет cells")
			}
			nst := pyLen(or(get(d, "styles"), newL()))
			bad := 0
			for _, cc := range items(or(get(d, "cells"), newL())) {
				c := cc.(D)
				r, cl := num(getOr(c, "r", -1)), num(getOr(c, "c", -1))
				in := I(0).Le(r) && r.Lt(I(nrow)) && I(0).Le(cl) && cl.Lt(I(ncol))
				badS := false
				if s := get(c, "s"); s != nil {
					sv := num(idx(c, "s"))
					badS = !(I(0).Le(sv) && sv.Lt(I(nst)))
				}
				if !in || badS {
					bad++
				}
			}
			if bad > 0 {
				errors = append(errors, fmt.Sprintf("%s: ячейки вне сетки листа или без стиля: %d", vLabel(n), bad))
			}
		}
		if ts == "input" && !isL(get(orD(get(d, "actions")), "icons")) {
			errors = append(errors, vLabel(n)+": нет actions.icons")
		}
		if ts == "input" && pyEq(get(d, "contentType"), "calendar") && !gt(d, "dates") {
			warns = append(warns, vLabel(n)+": календарь без dates – покажет заглушку дд.мм.гггг")
		}
		active := func() int {
			c := 0
			for _, o := range items(getOr(d, "options", newL())) {
				if truthy(get(o, "isActive")) {
					c++
				}
			}
			return c
		}
		if ts == "tabs" && active() != 1 {
			errors = append(errors, vLabel(n)+": должна быть ровно одна активная опция")
		}
		if (ts == "radio" || ts == "segmentTabs") && active() > 1 {
			errors = append(errors, vLabel(n)+": выбрано больше одного варианта")
		}
		if !truthy(p) {
			continue
		}
		par, ok := byid[idKey(p)]
		if !ok {
			errors = append(errors, vLabel(n)+": родитель "+pyStr(p)+" не найден")
			continue
		}
		if pos[idKey(p)] > i {
			errors = append(errors, vLabel(n)+": родитель идёт после ребёнка")
		}
		pt, _ := get(par, "type").(string)
		if !slices.Contains(vContainers, pt) {
			errors = append(errors, vLabel(n)+": родитель "+pyStr(get(par, "type"))+" не контейнер")
		}
		if !pyEq(get(n, "extent"), "parent") {
			warns = append(warns, vLabel(n)+": нет extent=parent")
		}
		pw, ph := vSize(par)
		w, h := vSize(n)
		position := idx(n, "position")
		x, y := num(idx(position, "x")).V, num(idx(position, "y")).V
		if x < 1 || y < 1 || x+w > pw-1 || y+h > ph-1 {
			warns = append(warns, vLabel(n)+": касается края или выходит за "+pyStr(get(par, "type"))+
				" (узел выпрыгнет при перетаскивании)")
		}
		if pt == "tabs" {
			opts := map[string]any{}
			for _, o := range items(getOr(idx(par, "data"), "options", newL())) {
				opts[idKey(idx(o, "id"))] = get(o, "isActive")
			}
			if v, ok := opts[idKey(get(d, "tabId"))]; !ok {
				errors = append(errors, vLabel(n)+": tabId не из вкладок родителя")
			} else if gt(n, "hidden") == truthy(v) {
				errors = append(errors, vLabel(n)+": hidden не соответствует активной вкладке")
			}
		}
		if (ts == "input" || ts == "text" || ts == "link" || ts == "primaryAction" || ts == "secondaryAction") &&
			gt(d, "text") && gt(n, "width") {
			need := textWAny(idx(d, "text"))
			if ts == "input" {
				need += 30
			}
			if get(orD(get(d, "icons")), "left") != nil {
				need += 22
			}
			if float64(need) > num(idx(n, "width")).V+4 {
				warns = append(warns, vLabel(n)+": текст обрезан ("+fmt0f(need)+" > "+fmt0f(idx(n, "width"))+")")
			}
			lines := countSub(sadd(idx(d, "text"), ""), "\n") + 1
			if lines > 1 && gt(n, "height") && float64(16*lines+4) > num(idx(n, "height")).V+4 {
				warns = append(warns, fmt.Sprintf("%s: %d строк не помещаются по высоте", vLabel(n), lines))
			}
		}
	}
	// поддерево контейнера – непрерывный блок сразу за ним
	for i, n := range ns {
		nt, _ := get(n, "type").(string)
		if !slices.Contains(vContainers, nt) {
			continue
		}
		inside := func(k int) bool {
			a, ok := byid[idKey(get(ns[k], "parentId"))]
			for ok && a != nil {
				if pyEq(idx(a, "id"), idx(n, "id")) {
					return true
				}
				a, ok = byid[idKey(get(a, "parentId"))]
			}
			return false
		}
		j := i + 1
		for j < len(ns) && inside(j) {
			j++
		}
		for k := j; k < len(ns); k++ {
			if inside(k) {
				errors = append(errors, vLabel(n)+": поддерево разорвано в массиве")
				break
			}
		}
	}
	// наложения соседей
	type gk struct{ p, t string }
	var order []gk
	sib := map[gk][]D{}
	for _, n := range ns {
		if gt(n, "hidden") {
			continue
		}
		k := gk{idKey(get(n, "parentId")), idKey(get(orD(get(n, "data")), "tabId"))}
		if _, ok := sib[k]; !ok {
			order = append(order, k)
		}
		sib[k] = append(sib[k], n)
	}
	for _, k := range order {
		group := sib[k]
		for ai, a := range group {
			ap := idx(a, "position")
			ax, ay := num(idx(ap, "x")).V, num(idx(ap, "y")).V
			aw, ah := vSize(a)
			for _, b := range group[ai+1:] {
				if pyEq(idx(a, "type"), "image") || pyEq(idx(b, "type"), "image") {
					continue
				}
				bp := idx(b, "position")
				bx, by := num(idx(bp, "x")).V, num(idx(bp, "y")).V
				bw, bh := vSize(b)
				if min(ax+aw, bx+bw)-max(ax, bx) > 3 && min(ay+ah, by+bh)-max(ay, by) > 3 {
					warns = append(warns, "наложение: "+vLabel(a)+" и "+vLabel(b))
				}
			}
		}
	}
	return errors, warns
}
