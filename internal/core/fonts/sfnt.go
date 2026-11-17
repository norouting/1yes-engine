// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/fonts.py (меры FreeType 2.13.3 у Pillow 11.3: sfnt/ttcmap.c, sfnt/ttkern.c, truetype/ttgload.c)
package fonts

import (
	"encoding/binary"
	"errors"
)

// Файл TrueType – только то, из чего FreeType берёт продвижения глифов и кернинг при загрузке с хинтингом
// (FT_LOAD_DEFAULT) в режиме обратной совместимости интерпретатора v40: hmtx, заголовки glyf, cmap, kern.

var errFormat = errors.New("unknown file format") // FT_Err_Unknown_File_Format: Pillow – OSError

type face struct {
	numGlyphs uint32
	upem      int64
	numHM     uint32
	hmtx      []byte
	loca      []byte
	locFmt    int16
	numLoc    uint32
	glyf      []byte
	hasGlyf   bool
	cmap      []byte // таблица cmap целиком (границы чтения – как у FreeType)
	sub       []byte // выбранная подтаблица Unicode
	subFmt    uint16
	sub4      cmap4 // флаги проверки формата 4
	kern      []byte
	kernN     int
	kernAvail uint32
	kernOrder uint32
	glyphs    []glyphMetrics // по индексу глифа: продвижение и pp1 источника метрик
	ascender  int64          // линии шрифта (sfobjs.c), единицы шрифта – Metrics
	descender int64
}

// glyphMetrics – aw и pp1.x (xMin − lsb) глифа, чьи фантомные точки остаются у загруженного глифа (у составного с
// USE_MY_METRICS – последнего такого компонента); err – ошибка FreeType при загрузке (Pillow бросает OSError).
type glyphMetrics struct {
	aw, p1 int64
	err    string
	done   bool
}

type cmap4 struct{ unsorted, overlapping bool }

func u16(b []byte, i int) uint16 { return binary.BigEndian.Uint16(b[i:]) }
func i16(b []byte, i int) int16  { return int16(binary.BigEndian.Uint16(b[i:])) }
func u32(b []byte, i int) uint32 { return binary.BigEndian.Uint32(b[i:]) }

// parseFace – разбор файла шрифта (FT_New_Face, индекс 0); ошибка – файл не открылся бы у FreeType.
func parseFace(data []byte) (*face, error) {
	if len(data) < 12 {
		return nil, errFormat
	}
	tag := u32(data, 0)
	if tag != 0x00010000 && tag != 0x74727565 { // TrueType: 1.0 или 'true'
		return nil, errFormat
	}
	n := int(u16(data, 4))
	if len(data) < 12+16*n {
		return nil, errFormat
	}
	tables := map[string][]byte{}
	for i := 0; i < n; i++ {
		r := data[12+16*i:]
		off, ln := u32(r, 8), u32(r, 12)
		if uint64(off)+uint64(ln) > uint64(len(data)) {
			if uint64(off) > uint64(len(data)) {
				continue
			}
			ln = uint32(len(data)) - off // FreeType урезает таблицу до конца файла
		}
		tables[string(r[:4])] = data[off : off+ln]
	}
	f := &face{}
	head, ok := tables["head"]
	if !ok || len(head) < 54 {
		return nil, errFormat
	}
	f.upem = int64(u16(head, 18))
	f.locFmt = i16(head, 50)
	maxp, ok := tables["maxp"]
	if !ok || len(maxp) < 6 {
		return nil, errFormat
	}
	f.numGlyphs = uint32(u16(maxp, 4))
	hhea, ok := tables["hhea"]
	if !ok || len(hhea) < 36 {
		return nil, errFormat
	}
	f.numHM = uint32(u16(hhea, 34))
	f.hmtx = tables["hmtx"]
	f.loca = tables["loca"]
	if f.locFmt != 0 {
		f.numLoc = uint32(len(f.loca) / 4)
	} else {
		f.numLoc = uint32(len(f.loca) / 2)
	}
	f.glyf, f.hasGlyf = tables["glyf"]
	if !f.hasGlyf || f.loca == nil {
		return nil, errFormat // шрифт без контуров (CFF, только растры) – не TrueType с хинтингом
	}
	f.cmap = tables["cmap"]
	f.pickCmap()
	f.loadKern(tables["kern"])
	f.glyphs = make([]glyphMetrics, f.numGlyphs)
	f.lineMetrics(hhea, tables["OS/2"])
	return f, nil
}

// ---------- cmap: выбор подтаблицы (find_unicode_charmap) и FT_Get_Char_Index ----------

func unicodeEnc(pid, eid uint16) bool {
	switch pid {
	case 0, 2: // Apple Unicode, ISO
		return true
	case 3:
		return eid == 1 || eid == 10
	}
	return false
}

func (f *face) pickCmap() {
	c := f.cmap
	if len(c) < 4 {
		return
	}
	n := int(u16(c, 2))
	type rec struct {
		pid, eid uint16
		sub      []byte
		fmt      uint16
	}
	var recs []rec
	for i := 0; i < n && 4+8*i+8 <= len(c); i++ {
		pid, eid, off := u16(c, 4+8*i), u16(c, 6+8*i), u32(c, 8+8*i)
		if off == 0 || uint64(off)+2 > uint64(len(c)) {
			continue
		}
		sub := c[off:]
		fm := u16(sub, 0)
		if !validCmap(sub, fm) {
			continue
		}
		recs = append(recs, rec{pid, eid, sub, fm})
	}
	pick := -1
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		if unicodeEnc(r.pid, r.eid) && (r.pid == 3 && r.eid == 10 || r.pid == 0 && r.eid == 4) {
			pick = i
			break
		}
	}
	if pick < 0 {
		for i := len(recs) - 1; i >= 0; i-- {
			if unicodeEnc(recs[i].pid, recs[i].eid) {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		return
	}
	f.sub, f.subFmt = recs[pick].sub, recs[pick].fmt
	if f.subFmt == 4 {
		f.sub4 = cmap4Flags(f.sub)
	}
}

// validCmap – проверка подтаблицы уровня FT_VALIDATE_DEFAULT (только то, что отбрасывает подтаблицу).
func validCmap(t []byte, fm uint16) bool {
	switch fm {
	case 0:
		return len(t) >= 262
	case 4:
		if len(t) < 16 {
			return false
		}
		segs := int(u16(t, 6)) / 2
		if len(t) < 16+segs*8 {
			return false
		}
		for s := 0; s < segs; s++ {
			start, end := u16(t, 16+segs*2+2*s), u16(t, 14+2*s)
			off := u16(t, 16+segs*6+2*s)
			if start > end {
				return false
			}
			if off == 0xFFFF && !(s == segs-1 && start == 0xFFFF && end == 0xFFFF) {
				return false
			}
			if off != 0 && off != 0xFFFF && !(s == segs-1 && start == 0xFFFF && end == 0xFFFF) {
				p := 16 + segs*6 + 2*s + int(off)
				if p < 16+segs*8 || p+(int(end)-int(start)+1)*2 > len(t) {
					return false
				}
			}
		}
		return true
	case 6:
		if len(t) < 10 {
			return false
		}
		return len(t) >= 10+int(u16(t, 8))*2
	case 12:
		if len(t) < 16 {
			return false
		}
		ng := uint64(u32(t, 12))
		if uint64(len(t)) < 16+12*ng {
			return false
		}
		var last uint32
		for i := 0; i < int(ng); i++ {
			a, b := u32(t, 16+12*i), u32(t, 20+12*i)
			if a > b || i > 0 && a <= last {
				return false
			}
			last = b
		}
		return true
	}
	return false // форматы, которых нет у шрифтов исполнителя: подтаблица не берётся
}

func cmap4Flags(t []byte) cmap4 {
	var out cmap4
	segs := int(u16(t, 6)) / 2
	var lastStart, lastEnd uint16
	for s := 0; s < segs; s++ {
		start, end := u16(t, 16+segs*2+2*s), u16(t, 14+2*s)
		if s > 0 && start <= lastEnd {
			if lastStart > start || lastEnd > end {
				out.unsorted = true
			} else {
				out.overlapping = true
			}
		}
		lastStart, lastEnd = start, end
	}
	return out
}

// charIndex – FT_Get_Char_Index: глиф символа (0 – нет).
func (f *face) charIndex(ch uint32) uint32 {
	var g uint32
	t := f.sub
	switch {
	case t == nil:
		return 0
	case f.subFmt == 0:
		if ch < 256 {
			g = uint32(t[6+ch])
		}
	case f.subFmt == 6:
		first, cnt := uint32(u16(t, 6)), uint32(u16(t, 8))
		if ch >= first && ch-first < cnt {
			g = uint32(u16(t, 10+2*int(ch-first)))
		}
	case f.subFmt == 4:
		if ch >= 0x10000 {
			return 0
		}
		if f.sub4.unsorted {
			g = f.cmap4Linear(ch)
		} else {
			g = f.cmap4Binary(ch)
		}
	case f.subFmt == 12:
		ng := int(u32(t, 12))
		lo, hi := 0, ng
		for lo < hi {
			mid := (lo + hi) >> 1
			a, b := u32(t, 16+12*mid), u32(t, 20+12*mid)
			switch {
			case ch < a:
				hi = mid
			case ch > b:
				lo = mid + 1
			default:
				g = u32(t, 24+12*mid) + ch - a
				lo = hi
			}
		}
	}
	if g >= f.numGlyphs {
		return 0
	}
	return g
}

// seg4 – поля сегмента формата 4 и позиция idRangeOffset (от неё отсчитывается смещение).
func seg4(t []byte, segs, i int) (start, end uint16, delta int16, off uint16, at int) {
	end = u16(t, 14+2*i)
	start = u16(t, 16+segs*2+2*i)
	delta = i16(t, 16+segs*4+2*i)
	at = 16 + segs*6 + 2*i
	off = u16(t, at)
	return
}

// glyph4 – глиф символа по полям сегмента (хвост tt_cmap4_char_map_*, next = 0); граница чтения – конец таблицы
// cmap (у FreeType – face->cmap_table + cmap_size; f.sub – срез до конца cmap).
func (f *face) glyph4(ch uint32, start uint16, delta int16, off uint16, at int) uint32 {
	t := f.sub
	if off != 0 {
		p := at + int(off) + int(ch-uint32(start))*2
		if p < 0 || p+2 > len(t) {
			return 0 // FreeType прочтёт за таблицей; у проверенных подтаблиц не бывает
		}
		g := uint32(u16(t, p))
		if g != 0 {
			g = uint32((int(g) + int(delta)) & 0xFFFF)
			if g >= f.numGlyphs {
				g = 0
			}
		}
		return g
	}
	return uint32((int(ch) + int(delta)) & 0xFFFF)
}

// lastFix – «некоторые шрифты портят последний сегмент»: смещение за таблицу – delta 1 без смещения.
func (f *face) lastFix(segs, i int, start, end uint16, delta int16, off uint16, at int) (int16, uint16) {
	if i >= segs-1 && start == 0xFFFF && end == 0xFFFF && off != 0 && at+int(off)+2 > len(f.sub) {
		return 1, 0
	}
	return delta, off
}

// cmap4Binary – tt_cmap4_char_map_binary (next = 0), с поиском первого сегмента у пересекающихся.
func (f *face) cmap4Binary(ch uint32) uint32 {
	t := f.sub
	segs := int(u16(t, 6)) >> 1
	if segs == 0 {
		return 0
	}
	lo, hi := 0, segs
	for lo < hi {
		mid := (lo + hi) >> 1
		start, end, delta, off, at := seg4(t, segs, mid)
		if ch < uint32(start) {
			hi = mid
			continue
		}
		if ch > uint32(end) {
			lo = mid + 1
			continue
		}
		delta, off = f.lastFix(segs, mid, start, end, delta, off, at)
		if f.sub4.overlapping {
			max := mid
			if off == 0xFFFF {
				mid = max + 1
			}
			i := max
			for ; i > 0; i-- {
				_, pe, _, _, _ := seg4(t, segs, i-1)
				if ch > uint32(pe) {
					break
				}
				start, end, delta, off, at = seg4(t, segs, i-1)
				if off != 0xFFFF {
					mid = i - 1
				}
			}
			if mid == max+1 {
				if i != max {
					start, end, delta, off, at = seg4(t, segs, max)
				}
				mid = max
				for i = max + 1; i < segs; i++ {
					ns, _, _, _, _ := seg4(t, segs, i)
					if ch < uint32(ns) {
						break
					}
					start, end, delta, off, at = seg4(t, segs, i)
					if off != 0xFFFF {
						mid = i
					}
				}
				i--
				if mid == max {
					return 0
				}
			}
			if mid != i {
				start, _, delta, off, at = seg4(t, segs, mid)
			}
		} else if off == 0xFFFF {
			return 0
		}
		return f.glyph4(ch, start, delta, off, at)
	}
	return 0
}

// cmap4Linear – tt_cmap4_char_map_linear (next = 0): подтаблица с неупорядоченными сегментами.
func (f *face) cmap4Linear(ch uint32) uint32 {
	t := f.sub
	segs := int(u16(t, 6)) >> 1
	for i := 0; i < segs; i++ {
		start, end, delta, off, at := seg4(t, segs, i)
		if ch < uint32(start) {
			break
		}
		if ch <= uint32(end) {
			delta, off = f.lastFix(segs, i, start, end, delta, off, at)
			if off == 0xFFFF {
				continue
			}
			return f.glyph4(ch, start, delta, off, at)
		}
	}
	return 0
}

// ---------- kern (tt_face_load_kern, tt_face_get_kerning) ----------

func (f *face) loadKern(k []byte) {
	if len(k) < 4 {
		return
	}
	f.kern = k
	n := int(u16(k, 2))
	if n > 32 {
		n = 32
	}
	p, nn := 4, 0
	for ; nn < n; nn++ {
		if p+6 > len(k) {
			break
		}
		length, cov := int(u16(k, p+2)), u16(k, p+4)
		if length <= 6+8 {
			break
		}
		next := p + length
		if next > len(k) {
			next = len(k)
		}
		if cov>>8 == 0 && cov&3 == 1 && p+6+8 <= next {
			pairs := int(u16(k, p+6))
			q := p + 14
			if (next-q)/6 < pairs {
				pairs = (next - q) / 6
			}
			f.kernAvail |= 1 << nn
			if pairs > 0 {
				old := u32(k, q)
				ordered := true
				for c := 1; c < pairs; c++ {
					cur := u32(k, q+6*c)
					if cur < old {
						ordered = false
						break
					}
					old = cur
				}
				if ordered {
					f.kernOrder |= 1 << nn
				}
			}
		}
		p = next
	}
	f.kernN = nn
}

// kerning – значение кернинга пары глифов в единицах шрифта (сумма подтаблиц).
func (f *face) kerning(l, r uint32) int64 {
	k := f.kern
	if k == nil {
		return 0
	}
	var res int64
	p := 4
	key := l<<16 | r
	for i, mask := 0, uint32(1); i < f.kernN && p+6 <= len(k); i, mask = i+1, mask<<1 {
		base := p
		length, cov := int(u16(k, p+2)), u16(k, p+4)
		next := base + length
		if next > len(k) {
			next = len(k)
		}
		p = next
		if f.kernAvail&mask == 0 {
			continue
		}
		pairs := int(u16(k, base+6))
		q := base + 14
		if (next-q)/6 < pairs {
			pairs = (next - q) / 6
		}
		var value int64
		found := false
		if f.kernOrder&mask != 0 {
			lo, hi := 0, pairs
			for lo < hi {
				mid := (lo + hi) >> 1
				kk := u32(k, q+6*mid)
				if kk == key {
					value, found = int64(i16(k, q+6*mid+4)), true
					break
				}
				if kk < key {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
		} else {
			for c := 0; c < pairs; c++ {
				if u32(k, q+6*c) == key {
					value, found = int64(i16(k, q+6*c+4)), true
					break
				}
			}
		}
		if found {
			if cov&8 != 0 {
				res = value
			} else {
				res += value
			}
		}
	}
	return res
}

// ---------- метрики глифа (load_truetype_glyph: фантомные точки) ----------

const (
	argsAreWords  = 0x0001
	haveScale     = 0x0008
	moreComps     = 0x0020
	haveXYScale   = 0x0040
	have2x2       = 0x0080
	useMyMetrics  = 0x0200
	maxRecurseErr = "invalid composite glyph"
)

// hmetrics – TT_Get_HMetrics: (продвижение, левый отступ).
func (f *face) hmetrics(g uint32) (aw int64, lsb int64) {
	t := f.hmtx
	k := f.numHM
	if k == 0 {
		return 0, 0
	}
	if g < k {
		if int(4*g)+4 > len(t) {
			return 0, 0
		}
		return int64(u16(t, int(4*g))), int64(i16(t, int(4*g)+2))
	}
	at := int(4 * (k - 1))
	if at+2 > len(t) {
		return 0, 0
	}
	aw = int64(u16(t, at))
	at += 4 + 2*int(g-k)
	if at+2 > len(t) {
		return aw, 0
	}
	return aw, int64(i16(t, at))
}

// location – tt_face_get_location: смещение и длина глифа в glyf.
func (f *face) location(g uint32) (int, int) {
	var p1, p2 uint64
	if g < f.numLoc {
		if f.locFmt != 0 {
			p1 = uint64(u32(f.loca, int(4*g)))
			p2 = p1
			if g+1 < f.numLoc {
				p2 = uint64(u32(f.loca, int(4*g+4)))
			}
		} else {
			p1 = uint64(u16(f.loca, int(2*g)))
			p2 = p1
			if g+1 < f.numLoc {
				p2 = uint64(u16(f.loca, int(2*g+2)))
			}
			p1, p2 = p1<<1, p2<<1
		}
	}
	gl := uint64(len(f.glyf))
	if p1 > gl {
		return 0, 0
	}
	if p2 > gl {
		if f.numLoc >= 2 && g == f.numLoc-2 {
			p2 = gl
		} else {
			return 0, 0
		}
	}
	if p2 >= p1 {
		return int(p1), int(p2 - p1)
	}
	return int(p1), int(gl - p1)
}

// metrics – (aw, pp1) глифа g с фантомными точками, которые останутся после загрузки; ошибка – текст FreeType.
func (f *face) metrics(g uint32) glyphMetrics {
	if g < uint32(len(f.glyphs)) && f.glyphs[g].done {
		return f.glyphs[g]
	}
	m := f.load(g, nil)
	m.done = true
	if g < uint32(len(f.glyphs)) {
		f.glyphs[g] = m
	}
	return m
}

func (f *face) load(g uint32, stack []uint32) glyphMetrics {
	if g >= f.numGlyphs {
		return glyphMetrics{err: "invalid glyph index"}
	}
	off, ln := f.location(g)
	aw, lsb := f.hmetrics(g)
	if ln == 0 {
		return glyphMetrics{aw: aw, p1: -lsb} // пустой глиф: bbox = 0
	}
	if ln < 10 {
		return glyphMetrics{err: "invalid outline"}
	}
	d := f.glyf[off : off+ln]
	nc, xmin := i16(d, 0), int64(i16(d, 2))
	if nc == 0 {
		return glyphMetrics{aw: aw, p1: -lsb}
	}
	own := glyphMetrics{aw: aw, p1: xmin - lsb}
	if nc > 0 {
		return own
	}
	for _, s := range stack {
		if s == g {
			return glyphMetrics{err: maxRecurseErr}
		}
	}
	stack = append(stack, g)
	type comp struct {
		flags uint16
		idx   uint32
	}
	var comps []comp
	p := 10
	for {
		if p+4 > len(d) {
			return glyphMetrics{err: maxRecurseErr}
		}
		fl, gi := u16(d, p), uint32(u16(d, p+2))
		p += 4
		if gi >= f.numGlyphs {
			return glyphMetrics{err: maxRecurseErr}
		}
		cnt := 2
		if fl&argsAreWords != 0 {
			cnt += 2
		}
		switch {
		case fl&haveScale != 0:
			cnt += 2
		case fl&haveXYScale != 0:
			cnt += 4
		case fl&have2x2 != 0:
			cnt += 8
		}
		if p+cnt > len(d) {
			return glyphMetrics{err: maxRecurseErr}
		}
		p += cnt
		comps = append(comps, comp{fl, gi})
		if fl&moreComps == 0 {
			break
		}
	}
	cur := own
	for _, c := range comps {
		sub := f.load(c.idx, stack)
		if sub.err != "" {
			return sub
		}
		if c.flags&useMyMetrics != 0 {
			cur = sub
		}
	}
	return cur
}

// ---------- арифметика FreeType (ftcalc.c, 64-битный FT_Long) ----------

func mulFix(a, b int64) int64 {
	ab := a * b
	adj := int64(0x8000)
	if ab < 0 {
		adj--
	}
	return (ab + adj) >> 16
}

func divFix(a, b int64) int64 {
	s := int64(1)
	if a < 0 {
		a, s = -a, -s
	}
	if b < 0 {
		b, s = -b, -s
	}
	var q int64
	if b == 0 {
		q = 0x7FFFFFFF
	} else {
		q = int64((uint64(a)<<16 + uint64(b)>>1) / uint64(b))
	}
	return s * q
}

func mulDiv(a, b, c int64) int64 {
	s := int64(1)
	if a < 0 {
		a, s = -a, -s
	}
	if b < 0 {
		b, s = -b, -s
	}
	if c < 0 {
		c, s = -c, -s
	}
	var d int64
	if c > 0 {
		d = (a*b + c>>1) / c
	} else {
		d = 0x7FFFFFFF
	}
	return s * d
}

func pixRound(x int64) int64 { return (x + 32) &^ 63 }
