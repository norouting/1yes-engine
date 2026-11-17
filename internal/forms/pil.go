// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Pillow 11.3 (PngImagePlugin: разбор PNG и convert("RGBA"); AlphaComposite.c; Resample.c: BOX и BICUBIC для 8
// бит на канал; crop) – ровно то, что берут engine/forms/icons.py и render.py
package forms

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// rgba – картинка RGBA 8 бит на канал (Pillow «RGBA», не премультиплицированная).
type rgba struct {
	W, H int
	Pix  []uint8
}

func newRGBA(w, h int) *rgba { return &rgba{w, h, make([]uint8, 4*w*h)} }

// decodePNG – Image.open(png).convert("RGBA"): палитра с прозрачностью, серый и RGB с tRNS – альфой; 16 бит на канал
// – старший байт (у Pillow «I;16» серый 16 бит обрезается до 255 – такие PNG у картинок конфигураций не встречаются).
// ok=false – не картинка (Pillow – исключение).
func decodePNG(data []byte) (*rgba, bool) {
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := im.Bounds()
	out := newRGBA(b.Dx(), b.Dy())
	for y := 0; y < out.H; y++ {
		for x := 0; x < out.W; x++ {
			c := color.NRGBAModel.Convert(im.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			i := 4 * (y*out.W + x)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c.R, c.G, c.B, c.A
		}
	}
	return out, true
}

// crop – Image.crop((x0, y0, x1, y1)): вне картинки – нули.
func (m *rgba) crop(x0, y0, x1, y1 int) *rgba {
	w, h := max(0, x1-x0), max(0, y1-y0)
	out := newRGBA(w, h)
	for y := 0; y < h; y++ {
		sy := y0 + y
		if sy < 0 || sy >= m.H {
			continue
		}
		for x := 0; x < w; x++ {
			sx := x0 + x
			if sx < 0 || sx >= m.W {
				continue
			}
			copy(out.Pix[4*(y*w+x):4*(y*w+x)+4], m.Pix[4*(sy*m.W+sx):4*(sy*m.W+sx)+4])
		}
	}
	return out
}

// encodePNG – картинка PNG-ом (байты не как у Pillow – сжатие другое; пиксели те же).
func (m *rgba) encodePNG() []byte {
	im := &image.NRGBA{Pix: m.Pix, Stride: 4 * m.W, Rect: image.Rect(0, 0, m.W, m.H)}
	var buf bytes.Buffer
	_ = png.Encode(&buf, im)
	return buf.Bytes()
}

// shiftDiv255 – SHIFTFORDIV255 Pillow: (a + a/256) / 256 – деление на 255 со сдвигами.
func shiftDiv255(a uint32) uint32 { return ((a >> 8) + a) >> 8 }

// alphaOverWhite – Image.alpha_composite(белый RGBA, im) Pillow (AlphaComposite.c, точность 7 бит), затем
// convert("RGB"): → RGB по 3 байта.
func (m *rgba) alphaOverWhite() []uint8 {
	const prec = 7
	out := make([]uint8, 3*m.W*m.H)
	for i := 0; i < m.W*m.H; i++ {
		sr, sg, sb, sa := uint32(m.Pix[4*i]), uint32(m.Pix[4*i+1]), uint32(m.Pix[4*i+2]), uint32(m.Pix[4*i+3])
		if sa == 0 {
			out[3*i], out[3*i+1], out[3*i+2] = 255, 255, 255
			continue
		}
		const dr, dg, db, da = 255, 255, 255, 255
		blend := uint32(da) * (255 - sa)
		outa255 := sa*255 + blend
		coef1 := sa * 255 * 255 * (1 << prec) / outa255
		coef2 := 255*(1<<prec) - coef1
		tr := sr*coef1 + dr*coef2
		tg := sg*coef1 + dg*coef2
		tb := sb*coef1 + db*coef2
		out[3*i] = uint8(shiftDiv255(tr+(0x80<<prec)) >> prec)
		out[3*i+1] = uint8(shiftDiv255(tg+(0x80<<prec)) >> prec)
		out[3*i+2] = uint8(shiftDiv255(tb+(0x80<<prec)) >> prec)
	}
	return out
}

// resampleFilter – фильтр Resample.c: функция и support.
type resampleFilter struct {
	f       func(float64) float64
	support float64
}

var (
	filterBox = resampleFilter{func(x float64) float64 {
		if x > -0.5 && x <= 0.5 {
			return 1.0
		}
		return 0.0
	}, 0.5}
	filterBicubic = resampleFilter{func(x float64) float64 {
		const a = -0.5
		if x < 0.0 {
			x = -x
		}
		if x < 1.0 {
			return ((a+2.0)*x-(a+3.0))*x*x + 1
		}
		if x < 2.0 {
			return (((x-5)*x+8)*x - 4) * a
		}
		return 0.0
	}, 2.0}
)

// coeffs – precompute_coeffs Pillow: границы и веса фильтра на каждую точку выхода, нормированные в целые 22 бита
// (normalize_coeffs_8bpc).
func coeffs(inSize, outSize int, flt resampleFilter) (bounds []int, kk []int32, ksize int) {
	in0, in1 := 0.0, float64(inSize)
	scale := (in1 - in0) / float64(outSize)
	filterscale := scale
	if filterscale < 1.0 {
		filterscale = 1.0
	}
	support := flt.support * filterscale
	ksize = int(math.Ceil(support))*2 + 1
	pre := make([]float64, outSize*ksize)
	bounds = make([]int, outSize*2)
	for xx := 0; xx < outSize; xx++ {
		center := in0 + (float64(xx)+0.5)*scale
		ww := 0.0
		ss := 1.0 / filterscale
		xmin := int(center - support + 0.5)
		if xmin < 0 {
			xmin = 0
		}
		xmax := int(center + support + 0.5)
		if xmax > inSize {
			xmax = inSize
		}
		xmax -= xmin
		k := pre[xx*ksize : (xx+1)*ksize]
		for x := 0; x < xmax; x++ {
			w := flt.f((float64(x+xmin) - center + 0.5) * ss)
			k[x] = w
			ww += w
		}
		for x := 0; x < xmax; x++ {
			if ww != 0.0 {
				k[x] /= ww
			}
		}
		bounds[2*xx], bounds[2*xx+1] = xmin, xmax
	}
	const prec = 32 - 8 - 2
	kk = make([]int32, len(pre))
	for i, v := range pre {
		if v < 0 {
			kk[i] = int32(-0.5 + v*(1<<prec))
		} else {
			kk[i] = int32(0.5 + v*(1<<prec))
		}
	}
	return
}

func clip8(in int64) uint8 {
	const prec = 32 - 8 - 2
	if in >= 1<<prec<<8 {
		return 255
	}
	if in <= 0 {
		return 0
	}
	return uint8(in >> prec)
}

// resizeBoxRGB – Image.resize((w, h), BOX) картинки RGB (3 байта на точку).
func resizeBoxRGB(pix []uint8, inW, inH, outW, outH int) []uint8 {
	return resizeRGB(pix, inW, inH, outW, outH, filterBox)
}

// resizeRGB – Image.resize((w, h), фильтр) картинки RGB (3 байта на точку): два прохода Pillow – по горизонтали,
// затем по вертикали; размер тот же – копия.
func resizeRGB(pix []uint8, inW, inH, outW, outH int, flt resampleFilter) []uint8 {
	if inW == outW && inH == outH {
		return append([]uint8{}, pix...)
	}
	const prec = 32 - 8 - 2
	bh, kh, ksh := coeffs(inW, outW, flt)
	bv, kv, ksv := coeffs(inH, outH, flt)
	needH, needV := outW != inW, outH != inH
	cur, cw, ch := pix, inW, inH
	if needH {
		first := bv[0]
		last := bv[outH*2-2] + bv[outH*2-1]
		for i := 0; i < outH; i++ {
			bv[2*i] -= first
		}
		tmpH := last - first
		tmp := make([]uint8, 3*outW*tmpH)
		for yy := 0; yy < tmpH; yy++ {
			for xx := 0; xx < outW; xx++ {
				xmin, xmax := bh[2*xx], bh[2*xx+1]
				k := kh[xx*ksh:]
				var s [3]int64
				for c := range s {
					s[c] = 1 << (prec - 1)
				}
				for x := 0; x < xmax; x++ {
					p := 3 * ((yy+first)*cw + x + xmin)
					for c := 0; c < 3; c++ {
						s[c] += int64(cur[p+c]) * int64(k[x])
					}
				}
				for c := 0; c < 3; c++ {
					tmp[3*(yy*outW+xx)+c] = clip8(s[c])
				}
			}
		}
		cur, cw, ch = tmp, outW, tmpH
	}
	if needV {
		out := make([]uint8, 3*cw*outH)
		for yy := 0; yy < outH; yy++ {
			ymin, ymax := bv[2*yy], bv[2*yy+1]
			k := kv[yy*ksv:]
			for xx := 0; xx < cw; xx++ {
				var s [3]int64
				for c := range s {
					s[c] = 1 << (prec - 1)
				}
				for y := 0; y < ymax; y++ {
					p := 3 * ((y+ymin)*cw + xx)
					for c := 0; c < 3; c++ {
						s[c] += int64(cur[p+c]) * int64(k[y])
					}
				}
				for c := 0; c < 3; c++ {
					out[3*(yy*cw+xx)+c] = clip8(s[c])
				}
			}
		}
		cur, ch = out, outH
	}
	_ = ch
	return cur
}

// PNGPixels – Image.open(png).convert("RGBA") и tobytes(): ширина, высота, пиксели RGBA построчно; ok=false – не
// картинка (стенд сравнивает картинки по пикселям: байты PNG у Pillow и Go разные).
func PNGPixels(png []byte) (int, int, []byte, bool) {
	m, ok := decodePNG(png)
	if !ok {
		return 0, 0, nil, false
	}
	return m.W, m.H, m.Pix, true
}
