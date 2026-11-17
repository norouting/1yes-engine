// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Pillow 11.3 (PIL/ImageDraw.py text и textlength; _imagingft.c font_render и bounding_box_and_anchors:
// размещение глифов строки и сложение их масок; Paste.c fill_mask_L: смешение маски с цветом) – надписи
// engine/forms/render.py. Контур глифа растеризуется своим кодом (точная площадь покрытия точки, без хинтинга
// FreeType), поэтому пиксели внутри надписи сверяются с допуском – правило слоя forms-render в conform/README.md.
package forms

import (
	"math"
	"strings"

	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/py"
)

// rect – прямоугольник точек [x0, x1) × [y0, y1).
type rect [4]int

// textArea – область надписи d.text((x, y), s, font) (правило forms-render): ⌊x⌋-2 ... ⌈x+L⌉+2 по горизонтали,
// ⌊y⌋-2 ... ⌊y⌋+A+D+3 по вертикали (L – getlength, A и D – getmetrics), обрезанная по картинке; ok=false – пусто.
func textArea(x, y float64, s string, ft *fonts.Font, w, h int) (rect, bool) {
	a, d := ft.Metrics()
	r := rect{int(math.Floor(x)) - 2, int(math.Floor(y)) - 2, int(math.Ceil(x+ft.Length(s))) + 2,
		int(math.Floor(y)) + a + d + 3}
	r[0], r[1] = max(r[0], 0), max(r[1], 0)
	r[2], r[3] = min(r[2], w), min(r[3], h)
	return r, r[0] < r[2] && r[1] < r[3]
}

// textlength – ImageDraw.textlength(s, font): не строка – TypeError, перевод строки – ValueError.
func textlength(v any, ft *fonts.Font) float64 {
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "argument of type '"+typeName(v)+"' is not iterable")
	}
	if strings.Contains(s, "\n") {
		py.Throw("ValueError", "can't measure length of multiline text")
	}
	return ft.Length(s)
}

// pixel26 – PIXEL _imagingft.c: 26.6 → целые px с округлением.
func pixel26(x int64) int64 { return ((x + 32) &^ 63) >> 6 }

// glyphTile – покрытие глифа: точки [x0, x0+w) × [y0, y0+h) картинки, 0..255.
type glyphTile struct {
	x0, y0, w, h int
	cov          []uint8
}

// text – d.text((x, y), s, font, fill) одной строки (якорь «la»): точки пера и начало строки – как font_render (целый
// px глифа – PIXEL пера с дробной частью начала, линия шрифта – восхождение размера), маски глифов складываются как у
// FreeType в Pillow, маска смешивается с цветом (BLEND fill_mask_L). Пустая строка – ничего.
func (im *pimage) text(x, y float64, s string, ft *fonts.Font, c rgb) {
	if s == "" {
		return
	}
	if py.Len(s) > fonts.MaxStringLength {
		py.Throw("ValueError", "too many characters in string")
	}
	gl := ft.Layout(s)
	outs := make([][][]fonts.Point, len(gl))
	xm, ym := int64(0), int64(0)
	for i, g := range gl {
		o := ft.Outline(g.Index)
		outs[i] = o
		if len(o) == 0 {
			continue
		}
		minX, maxY := o[0][0].X, o[0][0].Y
		for _, cn := range o {
			for _, p := range cn {
				minX, maxY = min(minX, p.X), max(maxY, p.Y)
			}
		}
		xm = min(xm, (minX>>6)+pixel26(g.Pen))
		ym = max(ym, (maxY+63)>>6)
	}
	_, xs := math.Modf(x)
	_, ys := math.Modf(y)
	ox := int64(math.Round(float64((float32(-xm) + float32(xs)) * 64)))
	oy := int64(math.Round(float64((float32(-ym) - float32(ys)) * 64)))
	asc, _ := ft.Metrics()
	base := int(y) + asc - int(ym) - int(pixel26(oy)) // y_offset = восхождение - y_max, линия в маске – -PIXEL(oy)
	baseX := int(x) + int(xm)
	var tiles []glyphTile
	for i, g := range gl {
		if len(outs[i]) == 0 {
			continue
		}
		gx := baseX + int(pixel26(ox+g.Pen))
		if t, ok := rasterGlyph(outs[i], gx, base); ok {
			tiles = append(tiles, t)
		}
	}
	if len(tiles) == 0 {
		return
	}
	u := rect{tiles[0].x0, tiles[0].y0, tiles[0].x0 + tiles[0].w, tiles[0].y0 + tiles[0].h}
	for _, t := range tiles[1:] {
		u = rect{min(u[0], t.x0), min(u[1], t.y0), max(u[2], t.x0+t.w), max(u[3], t.y0+t.h)}
	}
	mw := u[2] - u[0]
	mask := make([]uint8, mw*(u[3]-u[1]))
	for _, t := range tiles {
		for ty := 0; ty < t.h; ty++ {
			row := (t.y0 + ty - u[1]) * mw
			for tx := 0; tx < t.w; tx++ {
				src := uint32(t.cov[ty*t.w+tx])
				if src == 0 {
					continue
				}
				p := &mask[row+t.x0+tx-u[0]]
				if *p > 0 {
					*p = uint8(min(255, src+muldiv255(uint32(*p), 255-src)))
				} else {
					*p = uint8(src)
				}
			}
		}
	}
	for my := u[1]; my < u[3]; my++ {
		if my < 0 || my >= im.H {
			continue
		}
		for mx := u[0]; mx < u[2]; mx++ {
			if mx < 0 || mx >= im.W {
				continue
			}
			m := uint32(mask[(my-u[1])*mw+mx-u[0]])
			if m == 0 {
				continue
			}
			i := 3 * (my*im.W + mx)
			for k := 0; k < 3; k++ {
				im.Pix[i+k] = blend(m, uint32(im.Pix[i+k]), uint32(c[k]))
			}
		}
	}
}

// muldiv255, blend – MULDIV255 и BLEND ImagingUtils.h.
func muldiv255(a, b uint32) uint32 {
	t := a*b + 128
	return ((t >> 8) + t) >> 8
}

func blend(mask, in1, in2 uint32) uint8 {
	t := in1*(255-mask) + in2*mask + 128
	return uint8(((t >> 8) + t) >> 8)
}

// rasterGlyph – покрытие контуров глифа с началом в точке (gx, base) картинки (y контура – вверх): квадратичные
// кривые TrueType делятся на отрезки, у каждой точки – площадь под контуром (правило ненулевого обхода), 0..255.
func rasterGlyph(cs [][]fonts.Point, gx, base int) (glyphTile, bool) {
	var segs [][4]float64
	tx := func(p fonts.Point) (float64, float64) {
		return float64(gx) + float64(p.X)/64, float64(base) - float64(p.Y)/64
	}
	for _, c := range cs {
		n := len(c)
		if n < 2 {
			continue
		}
		start := -1
		for i, p := range c {
			if p.On {
				start = i
				break
			}
		}
		var sx, sy float64
		if start < 0 {
			ax, ay := tx(c[0])
			bx, by := tx(c[n-1])
			sx, sy = (ax+bx)/2, (ay+by)/2
			start = 0
		} else {
			sx, sy = tx(c[start])
			start++
		}
		px, py := sx, sy
		var cx, cy float64
		haveCtl := false
		for k := 0; k < n; k++ {
			p := c[(start+k)%n]
			x, y := tx(p)
			if p.On {
				if haveCtl {
					segs = quadSegs(segs, px, py, cx, cy, x, y)
					haveCtl = false
				} else {
					segs = append(segs, [4]float64{px, py, x, y})
				}
				px, py = x, y
				continue
			}
			if haveCtl {
				mx, my := (cx+x)/2, (cy+y)/2
				segs = quadSegs(segs, px, py, cx, cy, mx, my)
				px, py = mx, my
			}
			cx, cy, haveCtl = x, y, true
		}
		if haveCtl {
			segs = quadSegs(segs, px, py, cx, cy, sx, sy)
		} else if px != sx || py != sy {
			segs = append(segs, [4]float64{px, py, sx, sy})
		}
	}
	if len(segs) == 0 {
		return glyphTile{}, false
	}
	minX, minY, maxX, maxY := segs[0][0], segs[0][1], segs[0][0], segs[0][1]
	for _, s := range segs {
		minX, maxX = math.Min(minX, math.Min(s[0], s[2])), math.Max(maxX, math.Max(s[0], s[2]))
		minY, maxY = math.Min(minY, math.Min(s[1], s[3])), math.Max(maxY, math.Max(s[1], s[3]))
	}
	x0, y0 := int(math.Floor(minX)), int(math.Floor(minY))
	w, h := int(math.Ceil(maxX))-x0, int(math.Ceil(maxY))-y0
	if w <= 0 || h <= 0 {
		return glyphTile{}, false
	}
	aw := w + 2
	acc := make([]float64, aw*h)
	for _, s := range segs {
		accLine(acc, aw, h, s[0]-float64(x0), s[1]-float64(y0), s[2]-float64(x0), s[3]-float64(y0))
	}
	t := glyphTile{x0: x0, y0: y0, w: w, h: h, cov: make([]uint8, w*h)}
	for y := 0; y < h; y++ {
		a := 0.0
		for x := 0; x < w; x++ {
			a += acc[y*aw+x]
			v := int(math.Abs(a) * 256)
			if v > 255 {
				v = 255
			}
			t.cov[y*w+x] = uint8(v)
		}
	}
	return t, true
}

// quadSegs – квадратичная кривая p0–c–p2 отрезками: число – по отклонению управляющей точки.
func quadSegs(segs [][4]float64, x0, y0, cx, cy, x2, y2 float64) [][4]float64 {
	dx, dy := x0-2*cx+x2, y0-2*cy+y2
	dd := dx*dx + dy*dy
	if dd < 0.333 {
		return append(segs, [4]float64{x0, y0, x2, y2})
	}
	n := 1 + int(math.Floor(math.Sqrt(math.Sqrt(3*dd))))
	px, py := x0, y0
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		mt := 1 - t
		x := mt*mt*x0 + 2*mt*t*cx + t*t*x2
		y := mt*mt*y0 + 2*mt*t*cy + t*t*y2
		segs = append(segs, [4]float64{px, py, x, y})
		px, py = x, y
	}
	return segs
}

// accLine – вклад отрезка в накопитель площади: по каждой строке, которую он пересекает, – доля покрытия точек
// слева направо (сумма по строке слева – покрытие точки).
func accLine(acc []float64, aw, h int, x0, y0, x1, y1 float64) {
	if y0 == y1 {
		return
	}
	dir := 1.0
	if y0 > y1 {
		dir = -1.0
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	dxdy := (x1 - x0) / (y1 - y0)
	x := x0
	for y := int(math.Floor(y0)); y < h && float64(y) < y1; y++ {
		if y < 0 {
			continue
		}
		dy := math.Min(float64(y+1), y1) - math.Max(float64(y), y0)
		xn := x + dxdy*dy
		d := dy * dir
		a, b := x, xn
		if a > b {
			a, b = b, a
		}
		af := math.Floor(a)
		ai := int(af)
		bc := math.Ceil(b)
		bi := int(bc)
		row := y * aw
		if ai < 0 || bi+1 > aw {
			x = xn
			continue
		}
		if bi <= ai+1 {
			xmf := 0.5*(x+xn) - af
			acc[row+ai] += d - d*xmf
			acc[row+ai+1] += d * xmf
		} else {
			s := 1 / (b - a)
			x0f := a - af
			a0 := 0.5 * s * (1 - x0f) * (1 - x0f)
			x1f := b - bc + 1
			am := 0.5 * s * x1f * x1f
			acc[row+ai] += d * a0
			if bi == ai+2 {
				acc[row+ai+1] += d * (1 - a0 - am)
			} else {
				a1 := s * (1.5 - x0f)
				acc[row+ai+1] += d * (a1 - a0)
				for xi := ai + 2; xi < bi-1; xi++ {
					acc[row+xi] += d * s
				}
				a2 := a1 + float64(bi-ai-3)*s
				acc[row+bi-1] += d * (1 - a2 - am)
			}
			acc[row+bi] += d * am
		}
		x = xn
	}
}
