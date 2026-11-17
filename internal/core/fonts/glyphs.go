// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/fonts.py (раскладка и контуры глифов для рисунка текста engine/forms/render.py: FreeType 2.13.3
// у Pillow 11.3 – text_layout_fallback и font_render _imagingft.c, sfobjs.c, ttobjs.c tt_size_reset, ttgload.c)
package fonts

import (
	"math"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
)

// Раскладка строки – та же, что у Length (BASIC: продвижения FT_PIX_ROUND, кернинг пары – к продвижению предыдущего
// глифа в 1/64 px), и контуры глифов из glyf без хинтинга: x – как у FreeType в режиме обратной совместимости v40
// (x_scale, начало – левая фантомная точка), y – масштабом без привязки к сетке. Хинтинг по y не переносится: рисунок
// текста сверяется с допуском (conform/README.md, слой forms-render).

// Glyph – глиф строки: индекс и точка пера от начала строки, 26.6.
type Glyph struct {
	Index uint32
	Pen   int64
}

// Size – размер шрифта, px (FreeTypeFont.size).
func (ft *Font) Size() int64 { return ft.size }

// Layout – text_layout_fallback: глифы строки с точками пера (позиция – int, как у Pillow); ошибка загрузки глифа –
// OSError, как у Length.
func (ft *Font) Layout(s string) []Glyph {
	f := ft.f
	var out []Glyph
	var pen int32
	var last uint32
	for _, r := range s {
		g := f.charIndex(uint32(r))
		m := f.metrics(g)
		if m.err != "" {
			py.Throw("OSError", m.err)
		}
		if last != 0 && g != 0 && f.kernAvail != 0 {
			if k := f.kerning(last, g); k != 0 {
				x := mulFix(k, ft.scale)
				if ft.size < 25 {
					x = mulDiv(x, ft.size, 25)
				}
				pen += int32(pixRound(x) >> 6)
			}
		}
		out = append(out, Glyph{Index: g, Pen: int64(pen)})
		pen += int32(pixRound(mulFix(m.p1+m.aw, ft.scale) - mulFix(m.p1, ft.scale)))
		last = g
	}
	return out
}

// Metrics – getmetrics(): восхождение и нисхождение размера в px – PIXEL(size.metrics.ascender) и
// -PIXEL(size.metrics.descender). Линии шрифта – как sfobjs.c: USE_TYPO_METRICS (бит 7 fsSelection OS/2) – sTypo*,
// иначе hhea, у нулевых hhea – sTypo* OS/2, нулевые и они – usWin*; у размера – масштаб с FT_PIX_CEIL и FT_PIX_FLOOR
// (GRID_FIT_METRICS FT_Request_Size; сверено с Pillow на Arial 6–32 px).
func (ft *Font) Metrics() (int, int) {
	f := ft.f
	a, d := (mulFix(f.ascender, ft.scale)+63)&^63, mulFix(f.descender, ft.scale)&^63
	return int(((a + 32) &^ 63) >> 6), -int(((d + 32) &^ 63) >> 6)
}

// Point – точка контура глифа, 26.6 от начала глифа (y – вверх); On – на контуре, иначе управляющая квадратичной
// кривой (между двумя управляющими – подразумеваемая точка посередине).
type Point struct {
	X, Y int64
	On   bool
}

type outKey struct {
	g     uint32
	scale int64
}

var (
	outMu    sync.Mutex
	outCache = map[*face]map[outKey][][]Point{}
)

// Outline – контуры глифа g этого размера: точки glyf, FT_MulFix на x_scale и y_scale, x – от левой фантомной точки
// (pp1 источника метрик, как у продвижения); составной глиф – компоненты с матрицей 2×2 и смещением (у
// ROUND_XY_TO_GRID y смещения – FT_PIX_ROUND, x – нет, как у v40; точки привязки – разностью точек). Пустой или
// испорченный глиф – nil. Результат общий (кеш) – не менять.
func (ft *Font) Outline(g uint32) [][]Point {
	f := ft.f
	k := outKey{g, ft.scale}
	outMu.Lock()
	if c, ok := outCache[f][k]; ok {
		outMu.Unlock()
		return c
	}
	outMu.Unlock()
	var out [][]Point
	if m := f.metrics(g); m.err == "" {
		out = f.loadOutline(g, ft.scale, nil)
		dx := mulFix(m.p1, ft.scale)
		for _, c := range out {
			for j := range c {
				c[j].X -= dx
			}
		}
	}
	outMu.Lock()
	if outCache[f] == nil {
		outCache[f] = map[outKey][][]Point{}
	}
	outCache[f][k] = out
	outMu.Unlock()
	return out
}

const (
	argsAreXY     = 0x0002
	roundXYToGrid = 0x0004
	scaledOffset  = 0x0800
)

// loadOutline – контуры глифа в 26.6 у начала координат глифа (без сдвига на pp1).
func (f *face) loadOutline(g uint32, scale int64, stack []uint32) [][]Point {
	if g >= f.numGlyphs {
		return nil
	}
	off, ln := f.location(g)
	if ln < 10 {
		return nil
	}
	d := f.glyf[off : off+ln]
	nc := int(i16(d, 0))
	switch {
	case nc == 0:
		return nil
	case nc > 0:
		out := simpleOutline(d, nc)
		for _, c := range out {
			for j := range c {
				c[j].X, c[j].Y = mulFix(c[j].X, scale), mulFix(c[j].Y, scale)
			}
		}
		return out
	}
	for _, s := range stack {
		if s == g {
			return nil
		}
	}
	stack = append(stack, g)
	var out [][]Point
	p := 10
	for {
		if p+4 > len(d) {
			return nil
		}
		fl, gi := u16(d, p), uint32(u16(d, p+2))
		p += 4
		var a1, a2 int64
		switch {
		case fl&argsAreWords != 0 && fl&argsAreXY != 0:
			if p+4 > len(d) {
				return nil
			}
			a1, a2 = int64(i16(d, p)), int64(i16(d, p+2))
			p += 4
		case fl&argsAreWords != 0:
			if p+4 > len(d) {
				return nil
			}
			a1, a2 = int64(u16(d, p)), int64(u16(d, p+2))
			p += 4
		case fl&argsAreXY != 0:
			if p+2 > len(d) {
				return nil
			}
			a1, a2 = int64(int8(d[p])), int64(int8(d[p+1]))
			p += 2
		default:
			if p+2 > len(d) {
				return nil
			}
			a1, a2 = int64(d[p]), int64(d[p+1])
			p += 2
		}
		xx, xy, yx, yy := int64(1<<16), int64(0), int64(0), int64(1<<16)
		have := true
		switch {
		case fl&haveScale != 0:
			if p+2 > len(d) {
				return nil
			}
			xx = int64(i16(d, p)) * 4
			yy = xx
			p += 2
		case fl&haveXYScale != 0:
			if p+4 > len(d) {
				return nil
			}
			xx, yy = int64(i16(d, p))*4, int64(i16(d, p+2))*4
			p += 4
		case fl&have2x2 != 0:
			if p+8 > len(d) {
				return nil
			}
			xx, yx = int64(i16(d, p))*4, int64(i16(d, p+2))*4
			xy, yy = int64(i16(d, p+4))*4, int64(i16(d, p+6))*4
			p += 8
		default:
			have = false
		}
		sub := f.loadOutline(gi, scale, stack)
		if have {
			for _, c := range sub {
				for j := range c {
					x, y := c[j].X, c[j].Y
					c[j].X = mulFix(x, xx) + mulFix(y, xy)
					c[j].Y = mulFix(x, yx) + mulFix(y, yy)
				}
			}
		}
		var x, y int64
		if fl&argsAreXY != 0 {
			x, y = a1, a2
			if have && fl&scaledOffset != 0 {
				x = mulFix(x, int64(math.Hypot(float64(xx), float64(xy))))
				y = mulFix(y, int64(math.Hypot(float64(yy), float64(yx))))
			}
			x, y = mulFix(x, scale), mulFix(y, scale)
			if fl&roundXYToGrid != 0 {
				y = pixRound(y)
			}
		} else if b, ok := nthPoint(out, int(a1)); ok {
			if c, ok := nthPoint(sub, int(a2)); ok {
				x, y = b.X-c.X, b.Y-c.Y
			}
		}
		for _, c := range sub {
			for j := range c {
				c[j].X += x
				c[j].Y += y
			}
		}
		out = append(out, sub...)
		if fl&moreComps == 0 {
			break
		}
	}
	return out
}

// nthPoint – точка с номером n по всем контурам подряд.
func nthPoint(cs [][]Point, n int) (Point, bool) {
	for _, c := range cs {
		if n < len(c) {
			return c[n], true
		}
		n -= len(c)
	}
	return Point{}, false
}

// simpleOutline – TT_Load_Simple_Glyph: концы контуров, флаги с повтором, приращения x и y (единицы шрифта).
func simpleOutline(d []byte, nc int) [][]Point {
	p := 10
	if p+2*nc+2 > len(d) {
		return nil
	}
	ends := make([]int, nc)
	for i := range ends {
		ends[i] = int(u16(d, p+2*i))
		if i > 0 && ends[i] < ends[i-1] {
			return nil
		}
	}
	p += 2 * nc
	n := ends[nc-1] + 1
	p += 2 + int(u16(d, p))
	flags := make([]byte, n)
	for i := 0; i < n; {
		if p >= len(d) {
			return nil
		}
		fl := d[p]
		p++
		flags[i] = fl
		i++
		if fl&8 != 0 {
			if p >= len(d) {
				return nil
			}
			cnt := int(d[p])
			p++
			for ; cnt > 0 && i < n; cnt-- {
				flags[i] = fl
				i++
			}
		}
	}
	coords := func(short, same byte) []int64 {
		out := make([]int64, n)
		var v int64
		for i, fl := range flags {
			switch {
			case fl&short != 0:
				if p >= len(d) {
					return nil
				}
				dv := int64(d[p])
				p++
				if fl&same == 0 {
					dv = -dv
				}
				v += dv
			case fl&same == 0:
				if p+2 > len(d) {
					return nil
				}
				v += int64(i16(d, p))
				p += 2
			}
			out[i] = v
		}
		return out
	}
	xs := coords(2, 16)
	ys := coords(4, 32)
	if xs == nil || ys == nil {
		return nil
	}
	out := make([][]Point, 0, nc)
	start := 0
	for _, e := range ends {
		c := make([]Point, 0, e-start+1)
		for i := start; i <= e; i++ {
			c = append(c, Point{X: xs[i], Y: ys[i], On: flags[i]&1 != 0})
		}
		out = append(out, c)
		start = e + 1
	}
	return out
}

// lineMetrics – root->ascender и root->descender (sfobjs.c sfnt_load_face).
func (f *face) lineMetrics(hhea, os2 []byte) {
	f.ascender, f.descender = int64(i16(hhea, 4)), int64(i16(hhea, 6))
	if len(os2) < 78 { // нет OS/2 (version 0xFFFF)
		return
	}
	typoA, typoD := int64(i16(os2, 68)), int64(i16(os2, 70))
	if u16(os2, 0) != 0xFFFF && u16(os2, 62)&128 != 0 {
		f.ascender, f.descender = typoA, typoD
		return
	}
	if f.ascender != 0 || f.descender != 0 || u16(os2, 0) == 0xFFFF {
		return
	}
	if typoA != 0 || typoD != 0 {
		f.ascender, f.descender = typoA, typoD
		return
	}
	f.ascender, f.descender = int64(int16(u16(os2, 74))), -int64(int16(u16(os2, 76)))
}
