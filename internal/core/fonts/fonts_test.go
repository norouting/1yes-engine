// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package fonts

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_fonts.py → testdata/fonts: ширины Pillow. Шрифты не в git: случай сверяется, если файл в
// каталоге эталона (или ENGINE_FONT_DIR) тот же по sha1; поиск по каталогам системы – только на той же платформе.

type pyLen struct {
	Platform string             `json:"platform"`
	Dir      string             `json:"dir"`
	Files    map[string]*string `json:"files"`
	Strings  []string           `json:"strings"`
	Reps     [][2]any           `json:"reps"`
	Limit    [][2]any           `json:"limit"`
	Cases    []struct {
		Face  string `json:"face"`
		Bold  bool   `json:"bold"`
		Size  int64  `json:"size"`
		W     []any  `json:"w"`
		Reps  []any  `json:"reps"`
		Limit []any  `json:"limit"`
	} `json:"cases"`
}

func fileSha(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:])
}

// sameFiles – в каталоге d файлы шрифтов эталона те же (sha1).
func sameFiles(d string, want map[string]*string) bool {
	for n, h := range want {
		if h == nil || fileSha(joinPath(d, n+".ttf")) != *h {
			return false
		}
	}
	return true
}

func measure(f *Font, s string) (r any) {
	if e := py.Catch(func() { r = f.Length(s) }); e != nil {
		return []any{e.Type, e.Msg}
	}
	return r
}

func same(got, want any) bool {
	if m, ok := want.(map[string]any); ok {
		e, _ := m["error"].([]any)
		g, _ := got.([]any)
		return len(e) == 2 && len(g) == 2 && g[0] == e[0] && g[1] == e[1]
	}
	return got == want
}

func reps(spec [][2]any) []string {
	var out []string
	for _, r := range spec {
		out = append(out, strings.Repeat(r[0].(string), int(r[1].(float64))))
	}
	return out
}

func TestLength(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/fonts/length.json")
	if err != nil {
		t.Fatal(err)
	}
	var d pyLen
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	old := Dir
	defer func() { Dir = old }()
	switch {
	case sameFiles(d.Dir, d.Files):
		Dir = d.Dir
	case !sameFiles(Dir, d.Files):
		t.Skip("нет шрифтов эталона ни в", d.Dir, "ни в ENGINE_FONT_DIR")
	}
	rs, lim := reps(d.Reps), reps(d.Limit)
	n := 0
	for _, c := range d.Cases {
		if _, known := d.Files[c.Face+map[bool]string{true: " Bold"}[c.Bold]]; !known && runtime.GOOS != d.Platform {
			continue // другое имя файла: открывает ли его ФС – вопрос платформы
		}
		f := Get(c.Size, c.Face, c.Bold)
		if (f == nil) != (c.W == nil) {
			t.Errorf("%q %v %d: Go шрифт %v, Python %v", c.Face, c.Bold, c.Size, f != nil, c.W != nil)
			continue
		}
		if f == nil {
			continue
		}
		check := func(ss []string, want []any) {
			for i, w := range want {
				if g := measure(f, ss[i]); !same(g, w) {
					t.Errorf("%q %v %d: %q (%d симв.) – Go %v, Python %v", c.Face, c.Bold, c.Size,
						py.Slice(ss[i], 0, 20), py.Len(ss[i]), g, w)
				}
				n++
			}
		}
		check(d.Strings, c.W)
		check(rs, c.Reps)
		check(lim, c.Limit)
	}
	t.Logf("сверено ширин: %d", n)
}

func TestSearch(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/fonts/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Platform string `json:"platform"`
		Dir      string `json:"dir"`
		Cases    []struct {
			Face string  `json:"face"`
			Bold bool    `json:"bold"`
			Path *string `json:"path"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != d.Platform {
		t.Skip("поиск файла – по каталогам шрифтов платформы", d.Platform)
	}
	old := Dir
	defer func() { Dir = old }()
	Dir = d.Dir
	for _, c := range d.Cases {
		name := c.Face + map[bool]string{true: " Bold"}[c.Bold] + ".ttf"
		got := search(name)
		want := ""
		if c.Path != nil {
			want = *c.Path
		}
		if got != want {
			t.Errorf("%s: Go %q, Python %q", name, got, want)
		}
		if f := Get(13, c.Face, c.Bold); (f != nil) != (c.Path != nil) {
			t.Errorf("%s: Go шрифт %v, Python %v", name, f != nil, c.Path != nil)
		}
	}
}
