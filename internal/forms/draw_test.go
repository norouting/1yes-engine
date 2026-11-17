// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Pillow 11.3 (рисунок engine/forms/render.py): эталоны testdata/forms/draw.json (conform/py/gen_forms_draw.py).
package forms

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/py"
)

type drawFixture struct {
	Cases []struct {
		Size [2]int  `json:"size"`
		Bg   rgb     `json:"bg"`
		Ops  [][]any `json:"ops"`
		Out  []any   `json:"out"`
		Exc  []any   `json:"exc"`
	} `json:"cases"`
	Colors [][2]any `json:"colors"`
	Resize []struct {
		W, H int
		Px   string `json:"px"`
		To   [2]int `json:"to"`
		Sha1 string `json:"sha1"`
	} `json:"resize"`
	Metrics []struct {
		Bold bool  `json:"bold"`
		Size int64 `json:"size"`
		M    []int `json:"m"`
	} `json:"metrics"`
	Files   map[string]*string `json:"files"`
	FontDir string             `json:"font_dir"`
	Text    []struct {
		Size [2]int     `json:"size"`
		Bg   rgb        `json:"bg"`
		XY   [2]float64 `json:"xy"`
		S    string     `json:"s"`
		Font [2]any     `json:"font"`
		Fill rgb        `json:"fill"`
		Px   string     `json:"px"`
	} `json:"text"`
}

func loadDraw(t *testing.T) *drawFixture {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "forms", "draw.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d drawFixture
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return &d
}

func fl4(v any) [4]float64 {
	xs := v.([]any)
	return [4]float64{xs[0].(float64), xs[1].(float64), xs[2].(float64), xs[3].(float64)}
}

func optColor(v any) *rgb {
	switch c := v.(type) {
	case nil:
		return nil
	case string:
		x := getcolor(c)
		return &x
	case []any:
		x := rgb{uint8(c[0].(float64)), uint8(c[1].(float64)), uint8(c[2].(float64))}
		return &x
	}
	panic("цвет")
}

func replay(size [2]int, bg rgb, ops [][]any) *pimage {
	im := newImage(size[0], size[1], bg)
	for _, op := range ops {
		switch op[0] {
		case "rect":
			im.rectangle(fl4(op[1]), optColor(op[2]), optColor(op[3]), int(op[4].(float64)))
		case "rrect":
			im.roundedRectangle(fl4(op[1]), op[2].(float64), optColor(op[3]), optColor(op[4]), int(op[5].(float64)))
		case "ellipse":
			im.ellipse(fl4(op[1]), optColor(op[2]), optColor(op[3]), int(op[4].(float64)))
		case "line":
			var xy []float64
			for _, v := range op[1].([]any) {
				xy = append(xy, v.(float64))
			}
			im.lines(xy, *optColor(op[2]))
		case "pie":
			im.pieslice(fl4(op[1]), float32(op[2].(float64)), float32(op[3].(float64)), *optColor(op[4]))
		case "arc":
			im.arc(fl4(op[1]), float32(op[2].(float64)), float32(op[3].(float64)), *optColor(op[4]),
				int(op[5].(float64)))
		case "paste":
			w, h := int(op[1].(float64)), int(op[2].(float64))
			px, _ := base64.StdEncoding.DecodeString(op[3].(string))
			im.paste(&pimage{w, h, px}, int(op[4].(float64)), int(op[5].(float64)))
		}
	}
	return im
}

func sha(b []byte) string {
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:])
}

func TestDraw(t *testing.T) {
	d := loadDraw(t)
	bad := 0
	for i, c := range d.Cases {
		var im *pimage
		e := py.Catch(func() { im = replay(c.Size, c.Bg, c.Ops) })
		switch {
		case c.Exc != nil:
			if e == nil || e.Type != c.Exc[0] || e.Msg != c.Exc[1] {
				t.Errorf("случай %d %v: Python %v, Go %v", i, c.Ops, c.Exc, e)
				bad++
			}
		case e != nil:
			t.Errorf("случай %d %v: Go %s: %s", i, c.Ops, e.Type, e.Msg)
			bad++
		default:
			if got := sha(im.RGBA()); got != c.Out[2] || im.W != int(c.Out[0].(float64)) {
				t.Errorf("случай %d %v: пиксели расходятся", i, c.Ops)
				bad++
			}
		}
		if bad > 20 {
			t.Fatal("больше 20 расхождений")
		}
	}
	for _, c := range d.Colors {
		var got any
		if e := py.Catch(func() { x := getcolor(c[0].(string)); got = []any{float64(x[0]), float64(x[1]), float64(x[2])} }); e != nil {
			got = []any{e.Type, e.Msg}
		}
		if g, w := mustJSON(got), mustJSON(c[1]); g != w {
			t.Errorf("цвет %q: Python %s, Go %s", c[0], w, g)
		}
	}
	for i, c := range d.Resize {
		px, _ := base64.StdEncoding.DecodeString(c.Px)
		out := px
		if c.To != [2]int{c.W, c.H} {
			out = resizeRGB(px, c.W, c.H, c.To[0], c.To[1], filterBicubic)
		}
		if got := sha((&pimage{c.To[0], c.To[1], out}).RGBA()); got != c.Sha1 {
			t.Errorf("resize %d: %dx%d → %v расходится", i, c.W, c.H, c.To)
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// drawFonts – шрифты эталона: каталог эталона или ENGINE_FONT_DIR с теми же файлами (sha1); нет – false.
func drawFonts(t *testing.T, d *drawFixture) bool {
	same := func(dir string) bool {
		for n, h := range d.Files {
			b, err := os.ReadFile(filepath.Join(dir, n+".ttf"))
			if h == nil || err != nil || sha(b) != *h {
				return false
			}
		}
		return true
	}
	switch {
	case same(d.FontDir):
		old := fonts.Dir
		fonts.Dir = d.FontDir
		t.Cleanup(func() { fonts.Dir = old })
	case !same(fonts.Dir):
		return false
	}
	return true
}

func TestTextMetrics(t *testing.T) {
	d := loadDraw(t)
	if !drawFonts(t, d) {
		t.Skip("нет шрифтов эталона")
	}
	for _, m := range d.Metrics {
		f := fonts.Get(m.Size, "Arial", m.Bold)
		if f == nil {
			t.Fatalf("нет Arial %d", m.Size)
		}
		if a, ds := f.Metrics(); a != m.M[0] || ds != m.M[1] {
			t.Errorf("Arial %d bold=%v: Python %v, Go [%d %d]", m.Size, m.Bold, m.M, a, ds)
		}
	}
}

func unzip(t *testing.T, s string) []byte {
	b, _ := base64.StdEncoding.DecodeString(s)
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTextPillow – надписи против Pillow (FreeType с хинтингом): вне области – байт в байт, внутри – правилом допуска.
func TestTextPillow(t *testing.T) {
	d := loadDraw(t)
	if !drawFonts(t, d) {
		t.Skip("нет шрифтов эталона")
	}
	for i, c := range d.Text {
		ft := fonts.Get(int64(c.Font[0].(float64)), "Arial", c.Font[1].(bool))
		im := newImage(c.Size[0], c.Size[1], c.Bg)
		im.text(c.XY[0], c.XY[1], c.S, ft, c.Fill)
		want := unzip(t, c.Px)
		got := im.RGBA()
		var areas [][4]int
		if a, ok := textArea(c.XY[0], c.XY[1], c.S, ft, c.Size[0], c.Size[1]); ok && c.S != "" {
			areas = append(areas, a)
		}
		v := ComparePictures(want, got, c.Size[0], c.Size[1], areas)
		if v.Verdict == PicFar {
			t.Errorf("надпись %d %q %v: %s", i, c.S, c.Font, v.Why)
		}
		t.Logf("надпись %d %q %v: %s", i, c.S, c.Font, v.Why)
	}
}

// TestTextRule – правило допуска различает ошибки рисунка надписи: та же область, а надпись сдвинута на точку,
// другого цвета, другие глифы (строка задом наперёд – та же ширина) или другое начертание. Печатает распределение
// худшей доли по порогам канала у настоящих пар (Go против Pillow) и у испорченных – по нему (и по стенду forms-render)
// выбраны пороги PicChannelTol и PicShareTol.
func TestTextRule(t *testing.T) {
	d := loadDraw(t)
	if !drawFonts(t, d) {
		t.Skip("нет шрифтов эталона")
	}
	kinds := []string{"как есть", "x+1", "y+1", "цвет", "задом наперёд", "начертание"}
	worst := make([][]PicCompare, len(kinds))
	for _, c := range d.Text {
		size, bold := int64(c.Font[0].(float64)), c.Font[1].(bool)
		ft := fonts.Get(size, "Arial", bold)
		a, ok := textArea(c.XY[0], c.XY[1], c.S, ft, c.Size[0], c.Size[1])
		if !ok || c.S == "" {
			continue
		}
		areas := [][4]int{a}
		want := unzip(t, c.Px)
		inked := false
		for i := 0; i < len(want); i += 4 {
			if want[i] != c.Bg[0] || want[i+1] != c.Bg[1] || want[i+2] != c.Bg[2] {
				inked = true
				break
			}
		}
		if !inked {
			continue
		}
		rev := []rune(c.S)
		for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
			rev[i], rev[j] = rev[j], rev[i]
		}
		ink := rgb{40, 40, 40}
		if c.Fill == ink {
			ink = rgb{120, 120, 120}
		}
		for k := range kinds {
			x, y, s, f, fill := c.XY[0], c.XY[1], c.S, ft, c.Fill
			switch k {
			case 1:
				x++
			case 2:
				y++
			case 3:
				fill = ink
			case 4:
				if s = string(rev); s == c.S {
					continue
				}
			case 5:
				if f = fonts.Get(size, "Arial", !bold); f == nil {
					continue
				}
			}
			im := newImage(c.Size[0], c.Size[1], c.Bg)
			im.text(x, y, s, f, fill)
			// сдвиг и начертание выходят за область: здесь меряется только она
			worst[k] = append(worst[k], CompareAreas(CropAreas(want, c.Size[0], 4, areas),
				CropAreas(im.RGBA(), c.Size[0], 4, areas), 4, areas))
		}
	}
	for k, name := range kinds {
		far := 0
		for _, v := range worst[k] {
			if v.Verdict == PicFar {
				far++
			}
		}
		line := fmt.Sprintf("%-14s пар %3d, вне допуска %3d;", name, len(worst[k]), far)
		for ti, tol := range PicTols {
			xs := make([]float64, 0, len(worst[k]))
			for _, v := range worst[k] {
				xs = append(xs, v.Worst[ti])
			}
			slices.Sort(xs)
			if len(xs) > 0 {
				line += fmt.Sprintf(" T%d %.3f/%.3f/%.3f", tol, xs[0], xs[len(xs)/2], xs[len(xs)-1])
			}
		}
		t.Log(line)
		if k == 0 && far > 0 {
			t.Errorf("настоящие пары вне допуска: %d", far)
		}
		if k > 0 && 2*far < len(worst[k]) { // 22.10: x+1 – 78%, y+1 – 67%, цвет – 59%, задом наперёд – 92%, начертание – 57%
			t.Errorf("%s: правило пропускает больше половины испорченных", name)
		}
	}
}

// TestCompareAreasGroups – области с общей точкой сверяются группой: точка перекрытия считается один раз, доля – по
// объединению, отдельная область – своей группой.
func TestCompareAreasGroups(t *testing.T) {
	const w, h = 30, 12
	areas := [][4]int{{0, 0, 10, 10}, {8, 0, 12, 10}, {20, 0, 30, 10}}
	want := make([]uint8, 3*w*h)
	got := make([]uint8, 3*w*h)
	for y := 0; y < 10; y++ {
		for x := 8; x < 10; x++ { // разница только в перекрытии первых двух областей
			got[3*(y*w+x)] = 200
		}
	}
	got[3*(5*w+25)+1] = 100 // в третьей области – одна точка из 100
	c := CompareAreas(CropAreas(want, w, 3, areas), CropAreas(got, w, 3, areas), 3, areas)
	if g := c.Worst[picTolIndex()]; g != 20.0/120 {
		t.Errorf("доля группы %.4f, ждали %.4f", g, 20.0/120)
	}
	if c.Verdict != PicFar {
		t.Errorf("итог %v, ждали вне допуска (0.167 > %.2f)", c.Verdict, PicShareTol)
	}
}
