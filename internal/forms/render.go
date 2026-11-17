// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/render.py
//
// Грубый рендер JSON редактора форм 1Yes (узлы ReactFlow) в картинку: прототип без фронта – для разбора форм клиентов
// и самопроверки генератора. Стиль приблизительный (1С «Такси»), геометрия – точная: position относительно родителя,
// размеры из width/height | measured | style. Рисунок – Pillow (draw.go, text.go); надписи – своя растеризация, их
// области (Picture.Areas) стенд сверяет с допуском.
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/py"
)

var (
	rInk       = rgb{40, 40, 40}
	rMuted     = rgb{120, 120, 120}
	rLine      = rgb{190, 190, 190}
	rLink      = rgb{30, 90, 200}
	rPrimary   = rgb{250, 216, 90}
	rSecondary = rgb{244, 244, 244}
)

// Picture – картинка render: RGB построчно и области надписей в порядке рисования (textArea).
type Picture struct {
	W, H  int
	Pix   []uint8
	Areas [][4]int
}

// RGBA – tobytes() после convert("RGBA").
func (p *Picture) RGBA() []uint8 { return (&pimage{p.W, p.H, p.Pix}).RGBA() }

// renderFonts – _Fonts: Arial размера при первом обращении; нет файла – у Python шрифт Pillow по умолчанию, его в Go
// нет – OSError.
type renderFonts struct {
	bold bool
	m    map[int]*fonts.Font
}

func (f *renderFonts) get(size int) *fonts.Font {
	if ft, ok := f.m[size]; ok {
		return ft
	}
	ft := fonts.Get(int64(size), "Arial", f.bold)
	if ft == nil {
		py.Throw("OSError", "нет шрифта Arial: ImageFont.load_default в Go не перенесён")
	}
	f.m[size] = ft
	return ft
}

// sizeOf – size_of(n): ширина и высота узла.
func sizeOf(n any) (float64, float64) {
	m := or(get(n, "measured"), newD())
	st := func() any { return or(get(n, "style"), newD()) }
	w := get(n, "width")
	if !truthy(w) {
		w = get(m, "width")
	}
	if !truthy(w) {
		w = get(st(), "width")
	}
	if !truthy(w) {
		w = 120
	}
	h := get(n, "height")
	if !truthy(h) {
		h = get(m, "height")
	}
	if !truthy(h) {
		h = get(st(), "height")
	}
	if !truthy(h) && pyEq(get(n, "type"), "table") {
		rows := or(get(or(get(n, "data"), newD()), "rows"), newL(newL()))
		if pyLen(rows) > 1 {
			h = 32*(pyLen(at(rows, 1))+1) + 6
		} else {
			h = 32*1 + 6
		}
	}
	if !truthy(h) {
		h = 32
	}
	return pyFloat(w), pyFloat(h)
}

// fnum – число для арифметики (не число – TypeError).
func fnum(v any) float64 { return num(v).V }

// hkey – ключ словаря Python по id узла: None, строка, число; список и словарь – TypeError unhashable.
func hkey(v any) string {
	switch v.(type) {
	case L, D:
		py.Throw("TypeError", "unhashable type: '"+typeName(v)+"'")
	case nil:
		return "\x00None"
	}
	return pyRepr(v)
}

// Render – render(nodes, pad, only_root): картинка холста (onlyRoot nil – все корни).
func Render(nodes any, pad int, onlyRoot any) *Picture {
	all := sgIter(nodes)
	byid := map[string]any{}
	for _, n := range all {
		byid[hkey(idx(n, "id"))] = n
	}
	inBy := func(v any) bool {
		_, ok := byid[hkey(v)]
		return ok
	}
	byGet := func(v any) any { return byid[hkey(v)] }
	kids := map[string][]any{}
	for _, n := range all {
		var p any
		if pp := get(n, "parentId"); inBy(pp) {
			p = pp
		}
		k := hkey(p)
		kids[k] = append(kids[k], n)
	}
	abspos := func(n any) (float64, float64) {
		x, y := fnum(getOr(getOr(n, "position", newD()), "x", 0)), fnum(getOr(getOr(n, "position", newD()), "y", 0))
		for p := byGet(get(n, "parentId")); truthy(p); p = byGet(get(p, "parentId")) {
			x += fnum(idx(idx(p, "position"), "x"))
			y += fnum(idx(idx(p, "position"), "y"))
		}
		return x, y
	}
	var roots []any
	for _, n := range kids[hkey(nil)] {
		if onlyRoot == nil || pyEq(idx(n, "id"), onlyRoot) {
			roots = append(roots, n)
		}
	}
	var scope []any
	var subtree func(n any)
	subtree = func(n any) {
		scope = append(scope, n)
		for _, k := range kids[hkey(idx(n, "id"))] {
			subtree(k)
		}
	}
	for _, r := range roots {
		subtree(r)
	}
	if len(scope) == 0 {
		py.Throw("ValueError", "min() iterable argument is empty")
	}
	type box struct{ x, y, w, h float64 }
	boxes := make([]box, len(scope))
	for i, n := range scope {
		x, y := abspos(n)
		w, h := sizeOf(n)
		boxes[i] = box{x, y, w, h}
	}
	minx, miny := boxes[0].x, boxes[0].y
	maxx, maxy := boxes[0].x+boxes[0].w, boxes[0].y+boxes[0].h
	for _, b := range boxes[1:] {
		minx, miny = min(minx, b.x), min(miny, b.y)
		maxx, maxy = max(maxx, b.x+b.w), max(maxy, b.y+b.h)
	}
	W, H := int(maxx-minx+float64(2*pad)), int(maxy-miny+float64(2*pad))
	img := newImage(W, H, rgb{236, 238, 241})
	out := &Picture{W: W, H: H}
	ox, oy := float64(pad)-minx, float64(pad)-miny
	F := &renderFonts{false, map[int]*fonts.Font{}}
	FB := &renderFonts{true, map[int]*fonts.Font{}}

	drawText := func(x, y float64, s string, ft *fonts.Font, c rgb) {
		img.text(x, y, s, ft, c)
		if s == "" {
			return
		}
		if a, ok := textArea(x, y, s, ft, W, H); ok {
			out.Areas = append(out.Areas, a)
		}
	}
	// textIn – text_in: строки текста, у maxw – обрезка многоточием (символ U+2026, как у Python) по ширине.
	textIn := func(x, y float64, s any, ft *fonts.Font, c rgb, maxw *float64) {
		for i, line := range strings.Split(pyStr(s), "\n") {
			if maxw != nil && *maxw != 0 {
				for line != "" && ft.Length(line) > *maxw {
					if py.Len(line) > 2 {
						line = py.Slice(line, 0, py.Len(line)-2) + ellipsis
					} else {
						line = ""
					}
					if strings.HasSuffix(line, ellipsis) && ft.Length(line) <= *maxw {
						break
					}
				}
			}
			drawText(x, y+float64(i)*float64(ft.Size()+3), line, ft, c)
		}
	}
	mw := func(v float64) *float64 { return &v }
	visible := func(n any) bool {
		if truthy(get(n, "hidden")) {
			return false
		}
		p := byGet(get(n, "parentId"))
		tab := get(or(get(n, "data"), newD()), "tabId")
		if p != nil && pyEq(get(p, "type"), "tabs") && truthy(tab) {
			var act []any
			for _, o := range sgIter(getOr(idx(p, "data"), "options", newL())) {
				if truthy(get(o, "isActive")) {
					act = append(act, idx(o, "id"))
				}
			}
			if len(act) > 0 && !slices.ContainsFunc(act, func(a any) bool { return pyEq(a, tab) }) {
				return false
			}
		}
		if p != nil && pyEq(get(p, "type"), "group") && truthy(get(idx(p, "data"), "collapsed")) {
			return false
		}
		return true
	}
	imageFirst := func(ns []any) []any {
		out := slices.Clone(ns)
		slices.SortStableFunc(out, func(a, b any) int {
			ka, kb := 1, 1
			if pyEq(get(a, "type"), "image") {
				ka = 0
			}
			if pyEq(get(b, "type"), "image") {
				kb = 0
			}
			return ka - kb
		})
		return out
	}
	ptr := func(c rgb) *rgb { return &c }
	var draw func(n any)
	draw = func(n any) {
		if !visible(n) {
			return
		}
		t := get(n, "type")
		dd := or(get(n, "data"), newD())
		x, y := abspos(n)
		w, h := sizeOf(n)
		x, y = x+ox, y+oy
		bx := [4]float64{x, y, x + w, y + h}
		txt := or(get(dd, "text"), "")
		bg := get(or(get(n, "style"), newD()), "backgroundColor")
		ts, _ := t.(string)
		if truthy(bg) && strings.HasPrefix(sgStr(bg, "startswith"), "#") && !pyEq(t, "form") {
			img.roundedRectangle(bx, 4, ptr(getcolor(bg.(string))), nil, 1)
		}
		switch {
		case pyEq(t, "form"):
			img.rectangle(bx, ptr(rgb{255, 255, 255}), ptr(rgb{160, 160, 160}), 1)
			textIn(x+12, y+14, txt, FB.get(16), rInk, mw(w-24))
			if truthy(get(dd, "isVisibleOptions")) {
				cx := x + 12
				for _, o := range sgIter(getOr(dd, "options", newL())) {
					tw := textlength(idx(o, "title"), F.get(13)) + 16
					if truthy(get(o, "isActive")) {
						img.rectangle([4]float64{cx, y + 64, cx + tw, y + 94}, ptr(rgb{242, 246, 247}), nil, 1)
						textIn(cx+8, y+72, idx(o, "title"), F.get(13), rInk, nil)
					} else {
						textIn(cx+8, y+72, idx(o, "title"), F.get(13), rLink, nil)
						img.lines([]float64{cx + 8, y + 88, cx + tw - 8, y + 88}, rLink)
					}
					cx += tw + 4
				}
			}
		case pyEq(t, "image") && strings.HasPrefix(sgStr(or(get(dd, "src"), ""), "startswith"), "data:image"):
			src := sgStr(idx(dd, "src"), "split")
			_, b64, ok := strings.Cut(src, ",")
			if !ok {
				py.Throw("IndexError", "list index out of range")
			}
			data, err := pyB64Decode(b64)
			if err != "" {
				py.Throw("Error", err)
			}
			m, ok := decodePNG(data)
			if !ok {
				py.Throw("UnidentifiedImageError", "cannot identify image file")
			}
			pix := make([]uint8, 3*m.W*m.H)
			for i, j := 0, 0; j < len(m.Pix); i, j = i+3, j+4 {
				pix[i], pix[i+1], pix[i+2] = m.Pix[j], m.Pix[j+1], m.Pix[j+2]
			}
			rw, rh := max(1, int(w)), max(1, int(h))
			if rw != m.W || rh != m.H {
				pix = resizeRGB(pix, m.W, m.H, rw, rh, filterBicubic)
			}
			img.paste(&pimage{rw, rh, pix}, int(x), int(y))
		case pyEq(t, "image"):
			img.rectangle(bx, ptr(rgb{225, 225, 225}), ptr(rLine), 1)
			textIn(x+6, y+6, "[картинка]", F.get(12), rMuted, nil)
		case pyEq(t, "tabs"):
			img.rectangle([4]float64{x, y + 30, x + w, y + h}, nil, ptr(rLine), 1)
			cx := x
			for _, o := range sgIter(getOr(dd, "options", newL())) {
				tw := textlength(idx(o, "title"), F.get(13)) + 20
				fill := rgb{230, 230, 230}
				if truthy(get(o, "isActive")) {
					fill = rgb{255, 255, 255}
				}
				img.rectangle([4]float64{cx, y + 4, cx + tw, y + 30}, &fill, ptr(rLine), 1)
				ft := F.get(13)
				if truthy(get(o, "isActive")) {
					ft = FB.get(13)
				}
				textIn(cx+10, y+10, idx(o, "title"), ft, rInk, nil)
				cx += tw + 2
			}
		case pyEq(t, "group"):
			mark := "⌄ "
			if truthy(get(dd, "collapsed")) {
				mark = "› "
			}
			textIn(x+4, y+8, mark+strConcat(txt), F.get(13), rgb{30, 130, 70}, nil)
			if !truthy(get(dd, "collapsed")) {
				img.rectangle(bx, nil, ptr(rgb{215, 215, 215}), 1)
			}
		case pyEq(t, "transparent"):
			bgc := get(dd, "background")
			if truthy(bgc) && strings.HasPrefix(sgStr(bgc, "startswith"), "#") {
				img.roundedRectangle(bx, 4, ptr(getcolor(bgc.(string))), ptr(rgb{236, 214, 120}), 1)
			}
		case pyEq(t, "text") || pyEq(t, "title"):
			al := getOr(dd, "textAlign", "left")
			lines := strings.Split(sgStr(txt, "split"), "\n")
			tw := 0.0
			for i, l := range lines {
				if v := textlength(l, F.get(13)); i == 0 || v > tw {
					tw = v
				}
			}
			tx := x
			if pyEq(al, "center") {
				tx = x + (w-tw)/2
			} else if pyEq(al, "right") {
				tx = x + w - tw
			}
			th := float64(len(lines) * 16)
			ty := y
			if pyEq(getOr(dd, "textValign", "middle"), "middle") {
				ty = y + (h-th)/2
			}
			ft := F.get(13)
			if ts == "title" {
				ft = FB.get(16)
			}
			textIn(tx, ty, txt, ft, rInk, nil)
		case pyEq(t, "link"):
			textIn(x, y+8, txt, F.get(13), rLink, nil)
			first, _, _ := strings.Cut(sgStr(txt, "split"), "\n")
			tw := textlength(first, F.get(13))
			img.lines([]float64{x, y + 24, x + tw, y + 24}, rLink)
		case pyEq(t, "primaryAction") || pyEq(t, "secondaryAction"):
			fill := rSecondary
			if ts == "primaryAction" {
				fill = rPrimary
			}
			img.roundedRectangle(bx, 3, &fill, ptr(rgb{170, 170, 170}), 1)
			icons := or(get(dd, "icons"), newD())
			label := ""
			if get(icons, "left") != nil {
				label = "◆ "
			}
			label += strConcat(txt)
			if get(icons, "right1") != nil {
				label += " ▾"
			}
			ft := F.get(12)
			if ts == "primaryAction" {
				ft = FB.get(12)
			}
			textIn(x+8, y+9, label, ft, rInk, mw(w-10))
		case pyEq(t, "input"):
			img.rectangle(bx, ptr(rgb{255, 255, 255}), ptr(rgb{170, 170, 170}), 1)
			acts := or(get(dd, "actions"), newD())
			ct := getOr(dd, "contentType", "default")
			right := ""
			switch k := hkey(ct); k {
			case "'list'", "'select'":
				right = "▾"
			case "'calendar'":
				right = "▦"
			case "'search'":
				right = "⌕"
			}
			if inOp("open", getOr(acts, "icons", newL())) {
				right += " ⧉"
			}
			if pyEq(ct, "calendar") {
				dt := or(get(dd, "dates"), newD())
				if truthy(dt) {
					txt = py.Strip(strConcat(getOr(dt, "date", "")) + " " + strConcat(getOr(dt, "time", "")))
				} else {
					txt = ""
				}
			}
			c := rMuted
			if truthy(txt) {
				c = rInk
			}
			textIn(x+5, y+9, or(txt, getOr(dd, "placeholder", "")), F.get(12), c, mw(w-30))
			if right != "" {
				textIn(x+w-22, y+9, right, F.get(12), rMuted, nil)
			}
			if truthy(get(acts, "required")) {
				img.lines([]float64{x + 3, y + h - 4, x + w - 3, y + h - 4}, rgb{220, 60, 60})
			}
		case pyEq(t, "comment"):
			img.rectangle(bx, ptr(rgb{255, 255, 255}), ptr(rgb{170, 170, 170}), 1)
			textIn(x+5, y+6, txt, F.get(12), rInk, mw(w-10))
		case pyEq(t, "checkbox") || pyEq(t, "switch"):
			img.rectangle([4]float64{x + 2, y + 9, x + 16, y + 23}, ptr(rgb{255, 255, 255}), ptr(rgb{130, 130, 130}), 1)
			if truthy(get(dd, "checked")) {
				textIn(x+4, y+8, "✓", FB.get(13), rgb{40, 140, 60}, nil)
			}
			textIn(x+22, y+9, txt, F.get(13), rInk, nil)
		case pyEq(t, "radio"):
			cx, cy := x, y+10
			for _, o := range sgIter(getOr(dd, "options", newL())) {
				var fill *rgb
				if truthy(get(o, "isActive")) {
					fill = ptr(rgb{60, 60, 60})
				}
				img.ellipse([4]float64{cx + 2, cy, cx + 14, cy + 12}, fill, ptr(rgb{130, 130, 130}), 1)
				textIn(cx+20, cy-1, idx(o, "title"), F.get(13), rInk, nil)
				if truthy(get(dd, "checked")) {
					cx += textlength(idx(o, "title"), F.get(13)) + 34
				} else {
					cy += 20
				}
			}
		case pyEq(t, "segmentTabs"):
			cx := x
			for _, o := range sgIter(getOr(dd, "options", newL())) {
				tw := textlength(idx(o, "title"), F.get(12)) + 16
				fill := rgb{225, 225, 225}
				if truthy(get(o, "isActive")) {
					fill = rgb{255, 255, 255}
				}
				img.rectangle([4]float64{cx, y + 4, cx + tw, y + 28}, &fill, ptr(rLine), 1)
				textIn(cx+8, y+10, idx(o, "title"), F.get(12), rInk, nil)
				cx += tw
			}
		case pyEq(t, "table"):
			renderTable(img, dd, x, y, w, h, F.get(11), textIn)
		default:
			img.rectangle(bx, nil, ptr(rgb{255, 0, 0}), 1)
			textIn(x+3, y+3, "?"+pyStr(t), F.get(11), rgb{255, 0, 0}, nil)
		}
		for _, k := range imageFirst(kids[hkey(idx(n, "id"))]) {
			draw(k)
		}
	}
	for _, r := range imageFirst(roots) {
		draw(r)
	}
	out.Pix = img.Pix
	return out
}

// renderTable – ветка table: rows[0] – шапка, rows[1+c] – колонка c сверху вниз (хранение по колонкам).
func renderTable(img *pimage, dd any, x, y, w, h float64, ft *fonts.Font,
	textIn func(x, y float64, s any, ft *fonts.Font, c rgb, maxw *float64)) {
	rows := or(get(dd, "rows"), newL(newL()))
	head := at(rows, 0)
	var cols []any
	if xs := items(rows); len(xs) > 1 {
		cols = xs[1:]
	}
	nrow := 0
	for _, c := range cols {
		nrow = max(nrow, pyLen(c))
	}
	white, frame := rgb{255, 255, 255}, rgb{170, 170, 170}
	img.rectangle([4]float64{x, y, x + w, y + h}, &white, &frame, 1)
	hs := sgIter(head)
	ws := make([]N, len(hs))
	raw := make([]any, len(hs))
	allW := true
	for i, c := range hs {
		raw[i] = get(c, "width")
		allW = allW && truthy(raw[i])
	}
	for i := range ws {
		if allW {
			ws[i] = num(raw[i])
		} else {
			ws[i] = Fl(w / float64(max(1, len(hs))))
		}
	}
	k := (w - 4) / max(1, nsum(ws).V)
	cw := make([]float64, len(ws))
	for i, v := range ws {
		cw[i] = v.V * k
	}
	cx := x + 2
	headFill := rgb{242, 242, 242}
	for ci, hc := range hs {
		img.rectangle([4]float64{cx, y + 2, cx + cw[ci], y + 32}, &headFill, nil, 1)
		maxw := cw[ci] - 8
		textIn(cx+4, y+10, getOr(hc, "value", ""), ft, rInk, &maxw)
		for ri := 0; ri < nrow; ri++ {
			ry := y + float64(32*(ri+1))
			var v any = ""
			if ci < len(cols) && ri < pyLen(cols[ci]) {
				v = getOr(at(cols[ci], ri), "value", "")
			}
			textIn(cx+4, ry+10, v, ft, rInk, &maxw)
			img.lines([]float64{x, ry + 32, x + w, ry + 32}, rgb{230, 230, 230})
		}
		img.lines([]float64{cx, y + 2, cx, y + h - 2}, rgb{220, 220, 220})
		cx += cw[ci]
	}
}

// strConcat – операнд «+» строк: не строка – TypeError, как у Python.
func strConcat(v any) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "can only concatenate str (not \""+typeName(v)+"\") to str")
	}
	return s
}

// inOp – x in v: список – по равенству, строка – подстрока, словарь – ключ; иное – TypeError.
func inOp(x string, v any) bool {
	switch c := v.(type) {
	case L, []any, Tuple:
		return slices.ContainsFunc(items(v), func(e any) bool { return pyEq(e, x) })
	case string:
		return strings.Contains(c, x)
	case D:
		return c != nil && c.Has(x)
	}
	py.Throw("TypeError", "argument of type '"+typeName(v)+"' is not iterable")
	return false
}

// pyB64Decode – base64.b64decode(s) без validate (binascii.a2b_base64 не строгий): символы вне алфавита
// пропускаются, полная группа «=» завершает разбор; ошибка – текст binascii.Error.
func pyB64Decode(s string) ([]byte, string) {
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out []byte
	var acc uint32
	quad, pads, n := 0, 0, 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '=' {
			if quad >= 2 {
				pads++
				if quad+pads >= 4 {
					return out, ""
				}
			}
			continue
		}
		v := strings.IndexByte(alpha, ch)
		if v < 0 {
			continue
		}
		pads = 0
		n++
		acc = acc<<6 | uint32(v)
		quad++
		switch quad {
		case 2:
			out = append(out, byte(acc>>4))
		case 3:
			out = append(out, byte(acc>>2))
		case 4:
			out = append(out, byte(acc))
			quad, acc = 0, 0
		}
	}
	switch quad {
	case 0:
		return out, ""
	case 1:
		return nil, "Invalid base64-encoded string: number of data characters (" + itoa(n) +
			") cannot be 1 more than a multiple of 4"
	}
	return nil, "Incorrect padding"
}

func itoa(n int) string { return pyStr(n) }
