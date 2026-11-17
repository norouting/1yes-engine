// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Pillow 11.3 (PIL/ImageDraw.py: rectangle, rounded_rectangle, ellipse, line; PIL/ImageColor.py: getcolor для
// «#...»; _imaging.c: проверки координат _draw_*; libImaging/Draw.c: hline32, line32, ImagingDrawRectangle, эллипс
// quarter_* и ellipse_*, дуга и сектор с деревом отсечения; Paste.c: ImagingPaste) – то, что берёт
// engine/forms/render.py; рисунок совпадает с Pillow байт в байт (testdata/forms/draw.json)
package forms

import (
	"math"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// rgb – цвет точки («чернила» Pillow у картинки RGB; четвёртый байт 255 у Pillow ни на что здесь не влияет).
type rgb [3]uint8

// pimage – картинка Pillow «RGB»: 3 байта на точку построчно (у Pillow – 4 с байтом заполнения).
type pimage struct {
	W, H int
	Pix  []uint8
}

// newImage – Image.new("RGB", (w, h), c): размер меньше нуля – ValueError.
func newImage(w, h int, c rgb) *pimage {
	if w < 0 || h < 0 {
		py.Throw("ValueError", "Width and height must be >= 0")
	}
	im := &pimage{W: w, H: h, Pix: make([]uint8, 3*w*h)}
	for i := 0; i < len(im.Pix); i += 3 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2] = c[0], c[1], c[2]
	}
	return im
}

// RGBA – tobytes() после convert("RGBA"): 4 байта на точку, альфа 255.
func (im *pimage) RGBA() []uint8 {
	out := make([]uint8, 4*im.W*im.H)
	for i, j := 0, 0; i < len(im.Pix); i, j = i+3, j+4 {
		out[j], out[j+1], out[j+2], out[j+3] = im.Pix[i], im.Pix[i+1], im.Pix[i+2], 255
	}
	return out
}

func (im *pimage) set(x, y int, c rgb) {
	i := 3 * (y*im.W + x)
	im.Pix[i], im.Pix[i+1], im.Pix[i+2] = c[0], c[1], c[2]
}

// point – point32.
func (im *pimage) point(x, y int, c rgb) {
	if x >= 0 && x < im.W && y >= 0 && y < im.H {
		im.set(x, y, c)
	}
}

// hline – hline32 без маски: x0..x1 включительно, обрезка по картинке.
func (im *pimage) hline(x0, y0, x1 int, c rgb) {
	if y0 < 0 || y0 >= im.H {
		return
	}
	if x0 < 0 {
		x0 = 0
	} else if x0 >= im.W {
		return
	}
	if x1 < 0 {
		return
	} else if x1 >= im.W {
		x1 = im.W - 1
	}
	for ; x0 <= x1; x0++ {
		im.set(x0, y0, c)
	}
}

// line – line32: Брезенхем без последней точки.
func (im *pimage) line(x0, y0, x1, y1 int, c rgb) {
	dx, xs := x1-x0, 1
	if dx < 0 {
		dx, xs = -dx, -1
	}
	dy, ys := y1-y0, 1
	if dy < 0 {
		dy, ys = -dy, -1
	}
	switch {
	case dx == 0:
		for i := 0; i < dy; i++ {
			im.point(x0, y0, c)
			y0 += ys
		}
	case dy == 0:
		for i := 0; i < dx; i++ {
			im.point(x0, y0, c)
			x0 += xs
		}
	case dx > dy:
		n := dx
		dy += dy
		e := dy - dx
		dx += dx
		for i := 0; i < n; i++ {
			im.point(x0, y0, c)
			if e >= 0 {
				y0 += ys
				e -= dx
			}
			e += dy
			x0 += xs
		}
	default:
		n := dy
		dx += dx
		e := dx - dy
		dy += dy
		for i := 0; i < n; i++ {
			im.point(x0, y0, c)
			if e >= 0 {
				x0 += xs
				e -= dy
			}
			e += dx
			y0 += ys
		}
	}
}

// lines – ImageDraw.line(xy, fill) толщины 1 (_draw_lines): отрезки по точкам (координаты – (int) C) и последняя
// точка.
func (im *pimage) lines(xy []float64, c rgb) {
	n := len(xy) / 2
	for i := 0; i+1 < n; i++ {
		p := xy[2*i:]
		im.line(int(p[0]), int(p[1]), int(p[2]), int(p[3]), c)
	}
	if n > 1 {
		im.point(int(xy[2*n-2]), int(xy[2*n-1]), c)
	}
}

// box2 – проверка координат _draw_rectangle, _draw_ellipse, _draw_pieslice, _draw_arc и (int) C.
func box2(xy [4]float64) (int, int, int, int) {
	if xy[2] < xy[0] {
		py.Throw("ValueError", "x1 must be greater than or equal to x0")
	}
	if xy[3] < xy[1] {
		py.Throw("ValueError", "y1 must be greater than or equal to y0")
	}
	return int(xy[0]), int(xy[1]), int(xy[2]), int(xy[3])
}

// getink – _getink(outline, fill) ImageDraw: оба None – обводка чернилами рисунка по умолчанию (draw_ink(-1) у RGB –
// белый).
func getink(fill, outline *rgb) (*rgb, *rgb) {
	if fill == nil && outline == nil {
		return nil, &rgb{255, 255, 255}
	}
	return fill, outline
}

// outlineToo – рисовать ли обводку: обводка задана, «ink != fill_ink» ImageDraw и толщина не 0 (nil – None).
func outlineToo(fill, outline *rgb, width int) bool {
	return outline != nil && (fill == nil || *outline != *fill) && width != 0
}

// rectangle – ImageDraw.rectangle(xy, fill, outline, width).
func (im *pimage) rectangle(xy [4]float64, fill, outline *rgb, width int) {
	fill, outline = getink(fill, outline)
	if fill != nil {
		x0, y0, x1, y1 := box2(xy)
		im.drawRectangle(x0, y0, x1, y1, *fill, true, 1)
	}
	if outlineToo(fill, outline, width) {
		x0, y0, x1, y1 := box2(xy)
		im.drawRectangle(x0, y0, x1, y1, *outline, false, width)
	}
}

// drawRectangle – ImagingDrawRectangle.
func (im *pimage) drawRectangle(x0, y0, x1, y1 int, c rgb, fill bool, width int) {
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	if fill {
		if y0 < 0 {
			y0 = 0
		} else if y0 >= im.H {
			return
		}
		if y1 < 0 {
			return
		} else if y1 > im.H {
			y1 = im.H
		}
		for y := y0; y <= y1; y++ {
			im.hline(x0, y, x1, c)
		}
		return
	}
	if width == 0 {
		width = 1
	}
	for i := 0; i < width; i++ {
		im.hline(x0, y0+i, x1, c)
		im.hline(x0, y1-i, x1, c)
		im.line(x1-i, y0+width, x1-i, y1-width+1, c)
		im.line(x0+i, y0+width, x0+i, y1-width+1, c)
	}
}

// ellipse – ImageDraw.ellipse(xy, fill, outline, width).
func (im *pimage) ellipse(xy [4]float64, fill, outline *rgb, width int) {
	fill, outline = getink(fill, outline)
	if fill != nil {
		x0, y0, x1, y1 := box2(xy)
		im.ellipseNew(x0, y0, x1, y1, *fill, true, 1)
	}
	if outlineToo(fill, outline, width) {
		x0, y0, x1, y1 := box2(xy)
		im.ellipseNew(x0, y0, x1, y1, *outline, false, width)
	}
}

// ---------- эллипс: Draw.c quarter_*, ellipse_* ----------

type quarter struct {
	a, b, cx, cy, ex, ey int32
	a2, b2, a2b2         int64
	finished             bool
}

func (s *quarter) init(a, b int32) {
	if a < 0 || b < 0 {
		s.finished = true
		return
	}
	*s = quarter{a: a, b: b, cx: a, cy: b % 2, ex: a % 2, ey: b}
	s.a2, s.b2 = int64(a*a), int64(b*b)
	s.a2b2 = s.a2 * s.b2
}

func (s *quarter) delta(x, y int64) int64 {
	d := s.a2*y*y + s.b2*x*x - s.a2b2
	if d < 0 {
		return -d
	}
	return d
}

func (s *quarter) next() (int32, int32, bool) {
	if s.finished {
		return 0, 0, false
	}
	x, y := s.cx, s.cy
	if s.cx == s.ex && s.cy == s.ey {
		s.finished = true
	} else {
		nx, ny := s.cx, s.cy+2
		nd := s.delta(int64(nx), int64(ny))
		if nx > 1 {
			if d := s.delta(int64(s.cx-2), int64(s.cy+2)); nd > d {
				nx, ny, nd = s.cx-2, s.cy+2, d
			}
			if d := s.delta(int64(s.cx-2), int64(s.cy)); nd > d {
				nx, ny = s.cx-2, s.cy
			}
		}
		s.cx, s.cy = nx, ny
	}
	return x, y, true
}

type ellipseState struct {
	o, i       quarter
	py, pl, pr int32
	cy, cl, cr [4]int32
	bufcnt     int
	finished   bool
	leftmost   int32
}

func (s *ellipseState) init(a, b, w int32) {
	s.bufcnt = 0
	s.leftmost = a % 2
	s.o.init(a, b)
	var ok bool
	if w >= 1 {
		s.pr, s.py, ok = s.o.next()
	}
	if w < 1 || !ok {
		s.finished = true
		return
	}
	s.finished = false
	s.i.init(a-2*(w-1), b-2*(w-1))
	s.pl = s.leftmost
}

func (s *ellipseState) next() (x0, y, x1 int32, ok bool) {
	if s.bufcnt == 0 {
		if s.finished {
			return 0, 0, 0, false
		}
		y := s.py
		l, r := s.pl, s.pr
		var cx, cy int32
		var more bool
		for {
			cx, cy, more = s.o.next()
			if !more || cy > y {
				break
			}
		}
		if !more {
			s.finished = true
		} else {
			s.pr, s.py = cx, cy
		}
		for {
			cx, cy, more = s.i.next()
			if !more || cy > y {
				break
			}
			l = cx
		}
		if more {
			s.pl = cx
		} else {
			s.pl = s.leftmost
		}
		push := func(a, yy, b int32) {
			s.cl[s.bufcnt], s.cy[s.bufcnt], s.cr[s.bufcnt] = a, yy, b
			s.bufcnt++
		}
		l2 := l
		if l == 0 {
			l2 = 2
		}
		if (l > 0 || l < r) && y > 0 {
			push(l2, y, r)
		}
		if y > 0 {
			push(-r, y, -l)
		}
		if l > 0 || l < r {
			push(l2, -y, r)
		}
		push(-r, -y, -l)
	}
	s.bufcnt--
	return s.cl[s.bufcnt], s.cy[s.bufcnt], s.cr[s.bufcnt], true
}

// ellipseNew – Draw.c ellipseNew: заливка – толщина a + b.
func (im *pimage) ellipseNew(x0, y0, x1, y1 int, c rgb, fill bool, width int) {
	a, b := x1-x0, y1-y0
	if a < 0 || b < 0 {
		return
	}
	if fill {
		width = a + b
	}
	var st ellipseState
	st.init(int32(a), int32(b), int32(width))
	for {
		X0, Y, X1, ok := st.next()
		if !ok {
			return
		}
		im.hline(x0+(int(X0)+a)/2, y0+(int(Y)+b)/2, x0+(int(X1)+a)/2, c)
	}
}

// ---------- дуга и сектор: дерево отсечения Draw.c ----------

const (
	ctAnd = iota
	ctOr
	ctClip
)

type clipNode struct {
	typ     int
	a, b, c float64
	l, r    *clipNode
}

// event – конец отрезка строки: 1 – левый, -1 – правый.
type event struct {
	x   int32
	typ int8
}

func (n *clipNode) transpose() {
	if n == nil {
		return
	}
	if n.typ == ctClip {
		n.a, n.b = n.b, n.a
	}
	n.l.transpose()
	n.r.transpose()
}

// clip – clip_tree_do_clip: отрезок строки y от x0 до x1 → упорядоченные непересекающиеся отрезки.
func (n *clipNode) clip(x0, y, x1 int32) []event {
	if n == nil {
		return []event{{x0, 1}, {x1, -1}}
	}
	switch n.typ {
	case ctClip:
		const eps = 1e-9
		A, B, C := n.a, n.b, n.c
		if math.Abs(A) < eps {
			if B*float64(y)+C < -eps {
				x0, x1 = 1, 0
			}
		} else {
			ix := -(B*float64(y) + C) / A
			if A*float64(x0)+B*float64(y)+C < eps {
				x0 = int32(math.Round(math.Max(float64(x0), ix)))
			}
			if A*float64(x1)+B*float64(y)+C < eps {
				x1 = int32(math.Round(math.Min(float64(x1), ix)))
			}
		}
		if x0 <= x1 {
			return []event{{x0, 1}, {x1, -1}}
		}
		return nil
	case ctOr, ctAnd:
		l1, l2 := n.l.clip(x0, y, x1), n.r.clip(x0, y, x1)
		var out []event
		k1, k2 := 0, 0
		for len(l1) > 0 || len(l2) > 0 {
			var t event
			if len(l2) == 0 || len(l1) > 0 && (l1[0].x < l2[0].x || l1[0].x == l2[0].x && l1[0].typ > l2[0].typ) {
				t = l1[0]
				k1 += int(t.typ)
				l1 = l1[1:]
			} else {
				t = l2[0]
				k2 += int(t.typ)
				l2 = l2[1:]
			}
			tailOpen := len(out) > 0 && out[len(out)-1].typ == 1
			tailNone := len(out) == 0 || out[len(out)-1].typ == -1
			if n.typ == ctOr && (t.typ == 1 && tailNone || t.typ == -1 && k1 == 0 && k2 == 0) ||
				n.typ == ctAnd && (t.typ == 1 && tailNone && k1 > 0 && k2 > 0 ||
					t.typ == -1 && tailOpen && (k1 == 0 || k2 == 0)) {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// normalizeAngles – normalize_angles (углы float C).
func normalizeAngles(al, ar float32) (float32, float32) {
	if ar-al >= 360 {
		return 0, 360
	}
	var a float64
	if al < 0 {
		a = 360 - math.Mod(-float64(al), 360)
	} else {
		a = float64(al)
	}
	al = float32(math.Mod(a, 360))
	var b float64
	if ar < al {
		b = 360 - math.Mod(float64(al-ar), 360)
	} else {
		b = float64(ar - al)
	}
	ar = float32(float64(al) + math.Mod(b, 360))
	return al, ar
}

type clipEllipse struct {
	st   ellipseState
	root *clipNode
	head []event
	y    int32
}

func newClip(typ int) *clipNode { return &clipNode{typ: typ} }

// arcInit – arc_init: дуга с торцами, перпендикулярными кривой.
func (s *clipEllipse) arcInit(a, b, w int32, al, ar float32) {
	if a < b {
		s.arcInit(b, a, w, 90-ar, 90-al)
		s.st.init(a, b, w)
		s.root.transpose()
		return
	}
	s.st.init(a, b, w)
	s.head = nil
	al, ar = normalizeAngles(al, ar)
	if ar == al+360 {
		s.root = nil
		return
	}
	fa, fb := float64(a), float64(b)
	fal, far := float64(al), float64(ar)
	lc := &clipNode{typ: ctClip, a: -fa * math.Sin(fal*math.Pi/180.0), b: fb * math.Cos(fal*math.Pi/180.0),
		c: float64(a*a-b*b) * math.Sin(fal*math.Pi/90.0) / 2.0}
	rc := &clipNode{typ: ctClip, a: fa * math.Sin(far*math.Pi/180.0), b: -fb * math.Cos(far*math.Pi/180.0),
		c: float64(b*b-a*a) * math.Sin(far*math.Pi/90.0) / 2.0}
	switch {
	case math.Mod(fal, 180) == 0 || math.Mod(far, 180) == 0:
		s.root = &clipNode{l: lc, r: rc, typ: ctOr}
		if ar-al < 180 {
			s.root.typ = ctAnd
		}
	case (int(al/180)+int(ar/180))%2 == 1:
		ll := &clipNode{typ: ctClip, b: -1}
		if int(al/180)%2 == 0 {
			ll.b = 1
		}
		rl := &clipNode{typ: ctClip, b: -1}
		if int(ar/180)%2 == 0 {
			rl.b = 1
		}
		s.root = &clipNode{typ: ctOr, l: &clipNode{typ: ctAnd, l: ll, r: lc}, r: &clipNode{typ: ctAnd, l: rl, r: rc}}
	default:
		t := ctOr
		if ar-al < 180 {
			t = ctAnd
		}
		r := &clipNode{typ: ctClip, b: -1}
		if ar < 180 || ar > 540 {
			r.b = 1
		}
		s.root = &clipNode{typ: t, l: &clipNode{typ: t, l: lc, r: rc}, r: r}
	}
}

// pieInit – pie_init: сектор.
func (s *clipEllipse) pieInit(a, b, w int32, al, ar float32) {
	s.st.init(a, b, w)
	s.head = nil
	fal, far := float64(al), float64(ar)
	xl, xr := float64(a)*math.Cos(fal*math.Pi/180.0), float64(a)*math.Cos(far*math.Pi/180.0)
	yl, yr := float64(b)*math.Sin(fal*math.Pi/180.0), float64(b)*math.Sin(far*math.Pi/180.0)
	lc := &clipNode{typ: ctClip, a: -yl, b: xl}
	rc := &clipNode{typ: ctClip, a: yr, b: -xr}
	s.root = &clipNode{l: lc, r: rc, typ: ctOr}
	if ar-al < 180 {
		s.root.typ = ctAnd
	}
	if ar-al < 90 {
		spike := &clipNode{typ: ctClip, a: (xl + xr) / 2.0, b: (yl + yr) / 2.0}
		s.root = &clipNode{typ: ctAnd, l: s.root, r: spike}
	}
}

func (s *clipEllipse) next() (x0, y, x1 int32, ok bool) {
	for len(s.head) == 0 {
		X0, Y, X1, more := s.st.next()
		if !more {
			return 0, 0, 0, false
		}
		s.head = s.root.clip(X0, Y, X1)
		s.y = Y
	}
	x0, x1 = s.head[0].x, s.head[1].x
	s.head = s.head[2:]
	return x0, s.y, x1, true
}

// clipEllipseNew – clipEllipseNew с arc_init (arc=true) или pie_init.
func (im *pimage) clipEllipseNew(x0, y0, x1, y1 int, start, end float32, c rgb, width int, arc bool) {
	a, b := x1-x0, y1-y0
	if a < 0 || b < 0 {
		return
	}
	var st clipEllipse
	if arc {
		st.arcInit(int32(a), int32(b), int32(width), start, end)
	} else {
		st.pieInit(int32(a), int32(b), int32(width), start, end)
	}
	for {
		X0, Y, X1, ok := st.next()
		if !ok {
			return
		}
		im.hline(x0+(int(X0)+a)/2, y0+(int(Y)+b)/2, x0+(int(X1)+a)/2, c)
	}
}

// arc – draw_arc (_draw_arc → ImagingDrawArc).
func (im *pimage) arc(xy [4]float64, start, end float32, c rgb, width int) {
	x0, y0, x1, y1 := box2(xy)
	start, end = normalizeAngles(start, end)
	if start+360 == end {
		im.ellipseNew(x0, y0, x1, y1, c, false, width)
		return
	}
	if start == end {
		return
	}
	im.clipEllipseNew(x0, y0, x1, y1, start, end, c, width, true)
}

// pieslice – draw_pieslice с заливкой (_draw_pieslice → ImagingDrawPieslice, fill=1).
func (im *pimage) pieslice(xy [4]float64, start, end float32, c rgb) {
	x0, y0, x1, y1 := box2(xy)
	start, end = normalizeAngles(start, end)
	if start+360 == end {
		im.ellipseNew(x0, y0, x1, y1, c, true, 1)
		return
	}
	if start == end {
		return
	}
	im.clipEllipseNew(x0, y0, x1, y1, start, end, c, x1+y1-x0-y0, false)
}

// roundedRectangle – ImageDraw.rounded_rectangle(xy, radius, fill, outline, width) со всеми углами.
func (im *pimage) roundedRectangle(xy [4]float64, radius float64, fill, outline *rgb, width int) {
	x0f, y0f, x1f, y1f := xy[0], xy[1], xy[2], xy[3]
	if x1f < x0f {
		py.Throw("ValueError", "x1 must be greater than or equal to x0")
	}
	if y1f < y0f {
		py.Throw("ValueError", "y1 must be greater than or equal to y0")
	}
	d := radius * 2
	x0, y0 := math.RoundToEven(x0f), math.RoundToEven(y0f)
	x1, y1 := math.RoundToEven(x1f), math.RoundToEven(y1f)
	fullX := d >= x1-x0-1
	if fullX {
		d = x1 - x0
	}
	fullY := d >= y1-y0-1
	if fullY {
		d = y1 - y0
	}
	if fullX && fullY {
		im.ellipse(xy, fill, outline, width)
		return
	}
	if d == 0 {
		im.rectangle(xy, fill, outline, width)
		return
	}
	r := math.Floor(d / 2)
	fill, outline = getink(fill, outline)
	corners := func(pie bool) {
		type part struct {
			b    [4]float64
			s, e float32
		}
		var parts []part
		switch {
		case fullX:
			parts = []part{{[4]float64{x0, y0, x0 + d, y0 + d}, 180, 360}, {[4]float64{x0, y1 - d, x0 + d, y1}, 0, 180}}
		case fullY:
			parts = []part{{[4]float64{x0, y0, x0 + d, y0 + d}, 90, 270}, {[4]float64{x1 - d, y0, x1, y0 + d}, 270, 90}}
		default:
			parts = []part{{[4]float64{x0, y0, x0 + d, y0 + d}, 180, 270}, {[4]float64{x1 - d, y0, x1, y0 + d}, 270, 360},
				{[4]float64{x1 - d, y1 - d, x1, y1}, 0, 90}, {[4]float64{x0, y1 - d, x0 + d, y1}, 90, 180}}
		}
		for _, p := range parts {
			if pie {
				im.pieslice(p.b, p.s, p.e, *fill)
			} else {
				im.arc(p.b, p.s, p.e, *outline, width)
			}
		}
	}
	rect := func(b [4]float64, c rgb) {
		x0, y0, x1, y1 := box2(b)
		im.drawRectangle(x0, y0, x1, y1, c, true, 1)
	}
	if fill != nil {
		corners(true)
		if fullX {
			rect([4]float64{x0, y0 + r + 1, x1, y1 - r - 1}, *fill)
		} else if x1-r-1 > x0+r+1 {
			rect([4]float64{x0 + r + 1, y0, x1 - r - 1, y1}, *fill)
		}
		if !fullX && !fullY {
			rect([4]float64{x0, y0 + r + 1, x0 + r, y1 - r - 1}, *fill)
			rect([4]float64{x1 - r, y0 + r + 1, x1, y1 - r - 1}, *fill)
		}
	}
	if outlineToo(fill, outline, width) {
		corners(false)
		w := float64(width)
		if !fullX {
			rect([4]float64{x0 + r + 1, y0, x1 - r - 1, y0 + w - 1}, *outline)
			rect([4]float64{x0 + r + 1, y1 - w + 1, x1 - r - 1, y1}, *outline)
		}
		if !fullY {
			rect([4]float64{x0, y0 + r + 1, x0 + w - 1, y1 - r - 1}, *outline)
			rect([4]float64{x1 - w + 1, y0 + r + 1, x1, y1 - r - 1}, *outline)
		}
	}
}

// paste – Image.paste(src, (x, y)): копия с обрезкой по картинке (ImagingPaste).
func (im *pimage) paste(src *pimage, x, y int) {
	for sy := 0; sy < src.H; sy++ {
		dy := y + sy
		if dy < 0 || dy >= im.H {
			continue
		}
		for sx := 0; sx < src.W; sx++ {
			dx := x + sx
			if dx < 0 || dx >= im.W {
				continue
			}
			i, j := 3*(dy*im.W+dx), 3*(sy*src.W+sx)
			im.Pix[i], im.Pix[i+1], im.Pix[i+2] = src.Pix[j], src.Pix[j+1], src.Pix[j+2]
		}
	}
}

// getcolor – ImageColor.getcolor(s, "RGB") для строк «#...» (render берёт только их): #rgb, #rgba, #rrggbb,
// #rrggbbaa (альфа отбрасывается), «$» регулярки – и перед последним «\n»; иное – ValueError, как у Pillow.
func getcolor(s string) rgb {
	if py.Len(s) > 100 {
		py.Throw("ValueError", "color specifier is too long")
	}
	c := py.Lower(s)
	body, ok := strings.CutPrefix(c, "#")
	body = strings.TrimSuffix(body, "\n")
	hex := ok
	for _, r := range body {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			hex = false
		}
	}
	h := func(s string) uint8 {
		var v uint8
		for _, r := range s {
			d := uint8(r - '0')
			if r >= 'a' {
				d = uint8(r-'a') + 10
			}
			v = v*16 + d
		}
		return v
	}
	if hex {
		switch len(body) {
		case 3, 4:
			return rgb{h(body[0:1] + body[0:1]), h(body[1:2] + body[1:2]), h(body[2:3] + body[2:3])}
		case 6, 8:
			return rgb{h(body[0:2]), h(body[2:4]), h(body[4:6])}
		}
	}
	py.Throw("ValueError", "unknown color specifier: "+py.ReprStr(c))
	return rgb{}
}
