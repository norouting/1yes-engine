// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/render.py (сверка картинок render с Pillow: правило слоя forms-render, conform/README.md)
package forms

import "fmt"

// Правило: размер, области надписей и точки вне областей – точно (стенд сверяет их sha1); внутри областей точка
// отличается, если разность хотя бы одного канала больше PicChannelTol, и таких точек в каждой группе областей
// (области с общей точкой – по цепочке) – не больше доли PicShareTol её точек. Пороги подобраны по данным стенда
// (conform/README.md).
const (
	PicChannelTol = 48
	PicShareTol   = 0.14
)

// PicTols – пороги канала, по которым сверка копит долю отличающихся точек (выбор порогов по данным).
var PicTols = [...]int{0, 16, 32, 48, 64, 96, 128, 160, 192, 224}

// PicVerdict – итог сверки картинки.
type PicVerdict int

const (
	PicSame PicVerdict = iota // байт в байт
	PicNear                   // в допуске
	PicFar                    // расхождение
)

// PicCompare – сверка двух картинок (или их областей надписей).
type PicCompare struct {
	Verdict PicVerdict
	Outside int                   // отличающихся точек вне областей
	Worst   [len(PicTols)]float64 // наибольшая по группам областей доля точек с разностью канала > PicTols[k]
	Why     string
}

// CropAreas – точки областей надписей подряд: область за областью по порядку, в области – построчно; ch – байт на
// точку (3 – RGB рендера, 4 – RGBA). Области – в пределах картинки w в ширину (textArea их обрезает).
func CropAreas(pix []uint8, w, ch int, areas [][4]int) []uint8 {
	var out []uint8
	for _, a := range areas {
		for y := a[1]; y < a[3]; y++ {
			out = append(out, pix[(y*w+a[0])*ch:(y*w+a[2])*ch]...)
		}
	}
	return out
}

// CompareAreas – правило внутри областей надписей: want и got – CropAreas обеих сторон с одними областями. Области
// с общей точкой объединяются (по цепочке) в группу: доля – по точкам группы, каждая точка один раз (иначе крупная
// надпись, задевшая мелкую область соседа, считалась бы долей этой мелкой области).
func CompareAreas(want, got []uint8, ch int, areas [][4]int) PicCompare {
	var out PicCompare
	n := 0
	for _, a := range areas {
		n += (a[2] - a[0]) * (a[3] - a[1])
	}
	if len(want) != n*ch || len(got) != n*ch {
		out.Verdict, out.Why = PicFar, "размер областей"
		return out
	}
	// начало каждой области в CropAreas
	starts := make([]int, len(areas))
	for i, at := 0, 0; i < len(areas); i++ {
		starts[i] = at
		at += (areas[i][2] - areas[i][0]) * (areas[i][3] - areas[i][1])
	}
	group := make([]int, len(areas))
	var find func(i int) int
	find = func(i int) int {
		for group[i] != i {
			i = group[i]
		}
		return i
	}
	for i, a := range areas {
		group[i] = i
		for j, b := range areas[:i] {
			if a[0] < b[2] && b[0] < a[2] && a[1] < b[3] && b[1] < a[3] {
				group[find(i)] = find(j)
			}
		}
	}
	same := true
	for g := range areas {
		if find(g) != g {
			continue
		}
		bx := areas[g]
		for i, a := range areas {
			if find(i) == g {
				bx = [4]int{min(bx[0], a[0]), min(bx[1], a[1]), max(bx[2], a[2]), max(bx[3], a[3])}
			}
		}
		bw := bx[2] - bx[0]
		d := make([]int16, bw*(bx[3]-bx[1])) // разность точки; -1 – не в группе
		for i := range d {
			d[i] = -1
		}
		for i, a := range areas {
			if find(i) != g {
				continue
			}
			p := starts[i]
			for y := a[1]; y < a[3]; y++ {
				for x := a[0]; x < a[2]; x, p = x+1, p+1 {
					v := 0
					for k := 0; k < ch; k++ {
						e := int(want[ch*p+k]) - int(got[ch*p+k])
						v = max(v, e, -e)
					}
					d[(y-bx[1])*bw+x-bx[0]] = int16(v)
				}
			}
		}
		var over [len(PicTols)]int
		np := 0
		for _, v := range d {
			if v < 0 {
				continue
			}
			np++
			if v > 0 {
				same = false
			}
			for k, t := range PicTols {
				if int(v) > t {
					over[k]++
				}
			}
		}
		for k := range over {
			out.Worst[k] = max(out.Worst[k], float64(over[k])/float64(max(np, 1)))
		}
	}
	k := picTolIndex()
	switch {
	case same:
		out.Verdict, out.Why = PicSame, "точно"
	case out.Worst[k] > PicShareTol:
		out.Verdict = PicFar
	default:
		out.Verdict = PicNear
	}
	if !same {
		out.Why = fmt.Sprintf("наибольшая доля точек группы областей с разностью канала > %d – %.3f (порог %.2f)",
			PicChannelTol, out.Worst[k], PicShareTol)
	}
	return out
}

// ComparePictures – правило forms-render над целыми картинками want и got (RGBA построчно, w×h) с областями надписей.
func ComparePictures(want, got []uint8, w, h int, areas [][4]int) PicCompare {
	if len(want) != 4*w*h || len(got) != 4*w*h {
		return PicCompare{Verdict: PicFar, Why: "размер"}
	}
	in := make([]bool, w*h)
	for _, a := range areas {
		for y := a[1]; y < a[3]; y++ {
			for x := a[0]; x < a[2]; x++ {
				in[y*w+x] = true
			}
		}
	}
	outside := 0
	for i := range in {
		if in[i] {
			continue
		}
		for k := 0; k < 4; k++ {
			if want[4*i+k] != got[4*i+k] {
				outside++
				break
			}
		}
	}
	out := CompareAreas(CropAreas(want, w, 4, areas), CropAreas(got, w, 4, areas), 4, areas)
	out.Outside = outside
	if outside > 0 {
		out.Verdict, out.Why = PicFar, fmt.Sprintf("вне надписей отличаются %d точек", outside)
	}
	return out
}

func picTolIndex() int {
	for k, t := range PicTols {
		if t == PicChannelTol {
			return k
		}
	}
	panic("PicChannelTol нет в PicTols")
}
