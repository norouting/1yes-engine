// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/mxl.py
package mxl

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_mxl.py → testdata/mxl: ответы Python. Даты с годом < 1000 сверяются только на той же
// платформе (strftime libc), листы to_node – только с теми же файлами шрифтов ENGINE_FONT_DIR (sha1).

func load(t *testing.T, name string, v any) {
	b, err := os.ReadFile("../../../testdata/mxl/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func parse(t *testing.T, raw json.RawMessage) any {
	v, err := canon.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// same – значение Go и ответ Python (JSON) совпадают в каноническом JSON.
func same(t *testing.T, got any, want json.RawMessage) bool {
	return string(canon.Encode(got)) == string(canon.Encode(parse(t, want)))
}

func check(t *testing.T, what string, got any, want json.RawMessage) {
	t.Helper()
	if !same(t, got, want) {
		t.Errorf("%s:\n  Go     %s\n  Python %s", what, canon.Encode(got), canon.Encode(parse(t, want)))
	}
}

// answer – {"ok": значение} | {"error": [тип, текст]} от f.
func answer(f func() any) (out any) {
	if e := py.Catch(func() { out = canon.O("ok", f()) }); e != nil {
		return canon.O("error", []any{e.Type, e.Msg})
	}
	return out
}

// dec – значение случая (JSON с метками gen_mxl.dec) → значение Go: массив – кортеж.
func dec(t *testing.T, tpls []*Template, x any) base.Value {
	switch v := x.(type) {
	case []any:
		out := make(base.Tuple, len(v))
		for i, e := range v {
			out[i] = dec(t, tpls, e)
		}
		return out
	case canon.Obj:
		if len(v) != 1 {
			t.Fatalf("метка: %v", v)
		}
		a := v[0].V
		switch v[0].K {
		case "$u":
			return UNKNOWN
		case "$dt":
			return dt(a.([]any))
		case "$t":
			return dec(t, tpls, a)
		case "$font":
			var nv []base.NV
			for _, p := range a.([]any) {
				kv := p.([]any)
				nv = append(nv, base.NV{N: kv[0].(string), V: dec(t, tpls, kv[1])})
			}
			return nv
		case "$tpl":
			return tpls[a.(int64)]
		case "$f":
			f, err := strconv.ParseFloat(a.(string), 64)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
		t.Fatalf("метка: %v", v)
	}
	return x
}

func dt(d []any) base.PyDT {
	n := make([]int, 6)
	for i := range n {
		n[i] = int(d[i].(int64))
	}
	return base.NewPyDT(n[0], n[1], n[2], n[3], n[4], n[5])
}

func decRaw(t *testing.T, tpls []*Template, raw json.RawMessage) base.Value {
	return dec(t, tpls, parse(t, raw))
}

func areaAny(a *Area) any {
	if a == nil {
		return nil
	}
	return a
}

// none – цвет: "" – None.
func none(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func sameFonts(want map[string]*string) bool {
	for n, h := range want {
		b, err := os.ReadFile(filepath.Join(fonts.Dir, n+".ttf"))
		if h == nil || err != nil {
			return false
		}
		s := sha1.Sum(b)
		if hex.EncodeToString(s[:]) != *h {
			return false
		}
	}
	return true
}

type funcsFile struct {
	Platform string `json:"platform"`
	Color    []struct {
		V    json.RawMessage `json:"v"`
		Own  bool            `json:"own"`
		Want json.RawMessage `json:"want"`
	} `json:"color"`
	R1C1 []struct {
		S    string          `json:"s"`
		Want json.RawMessage `json:"want"`
	} `json:"r1c1"`
	FmtDate []struct {
		D    []int           `json:"d"`
		Fmt  string          `json:"fmt"`
		Want json.RawMessage `json:"want"`
	} `json:"fmt_date"`
	ValueText []struct {
		V    json.RawMessage `json:"v"`
		Fmt  string          `json:"fmt"`
		Want json.RawMessage `json:"want"`
	} `json:"value_text"`
	SampleText []struct {
		Name string          `json:"name"`
		Fmt  string          `json:"fmt"`
		N    int             `json:"n"`
		Want json.RawMessage `json:"want"`
	} `json:"sample_text"`
	AutoH []struct {
		Pt   json.RawMessage `json:"pt"`
		Want json.RawMessage `json:"want"`
	} `json:"auto_h"`
	LineH []struct {
		Pt   json.RawMessage `json:"pt"`
		Want json.RawMessage `json:"want"`
	} `json:"line_h"`
}

// samePlatform – эталон снят на той же платформе (sys.platform Python – GOOS).
func samePlatform(p string) bool { return p == runtime.GOOS }

func TestFuncs(t *testing.T) {
	var f funcsFile
	load(t, "funcs.json", &f)
	own := map[string]string{"мойцвет": "#010203", "Мой:Цвет:Ещё": "#040506"}
	ownFn := func(n string) string {
		if v := own[py.Lower(n)]; v != "" {
			return v
		}
		return own[n]
	}
	for _, c := range f.Color {
		v := decRaw(t, nil, c.V)
		var fn Colors
		if c.Own {
			fn = ownFn
		}
		check(t, "color "+string(c.V), answer(func() any { return none(Color(v, fn)) }), c.Want)
	}
	for _, c := range f.R1C1 {
		check(t, "_r1c1 "+c.S, answer(func() any { return areaAny(R1C1(c.S)) }), c.Want)
	}
	for _, c := range f.FmtDate {
		if c.D[0] < 1000 && !samePlatform(f.Platform) {
			continue
		}
		d := base.NewPyDT(c.D[0], c.D[1], c.D[2], c.D[3], c.D[4], c.D[5])
		check(t, "fmt_date "+c.Fmt, answer(func() any { return FmtDate(d, c.Fmt) }), c.Want)
	}
	for _, c := range f.ValueText {
		v := decRaw(t, nil, c.V)
		check(t, "value_text "+string(c.V)+" "+c.Fmt, answer(func() any { return ValueText(v, c.Fmt) }), c.Want)
	}
	for _, c := range f.SampleText {
		check(t, "sample_text "+c.Name+" "+c.Fmt, answer(func() any { return SampleText(c.Name, c.Fmt, c.N) }), c.Want)
	}
	for _, c := range f.AutoH {
		pt := decRaw(t, nil, c.Pt)
		check(t, "auto_h "+string(c.Pt), answer(func() any { return AutoH(pt) }), c.Want)
	}
	for _, c := range f.LineH {
		pt := decRaw(t, nil, c.Pt)
		check(t, "line_h "+string(c.Pt), answer(func() any { return LineH(pt) }), c.Want)
	}
}

type templatesFile struct {
	Templates []struct {
		Name string          `json:"name"`
		Text string          `json:"text"`
		Want json.RawMessage `json:"want"`
	} `json:"templates"`
	Areas []struct {
		Tpl     int             `json:"tpl"`
		Spec    string          `json:"spec"`
		Area    json.RawMessage `json:"area"`
		Params  json.RawMessage `json:"params"`
		NamesIn json.RawMessage `json:"names_in"`
	} `json:"areas"`
	Blocks []struct {
		Tpl    int             `json:"tpl"`
		Area   json.RawMessage `json:"area"`
		Params json.RawMessage `json:"params"`
		Fmts   json.RawMessage `json:"fmts"`
		N      int             `json:"n"`
		Tag    json.RawMessage `json:"tag"`
		Want   json.RawMessage `json:"want"`
	} `json:"blocks"`
}

// templates – макеты-заготовки и разобранные (не None) по порядку: на них ссылаются случаи ({"$tpl": i}).
func templates(t *testing.T) (templatesFile, []*Template) {
	var f templatesFile
	load(t, "templates.json", &f)
	var tpls []*Template
	for _, c := range f.Templates {
		var tp *Template
		got := answer(func() any {
			if tp = Parse(c.Text, c.Name); tp != nil {
				return tp
			}
			return nil
		})
		check(t, "parse "+c.Name, got, c.Want)
		if tp != nil {
			tpls = append(tpls, tp)
		}
	}
	return f, tpls
}

func TestTemplates(t *testing.T) {
	f, tpls := templates(t)
	for _, c := range f.Areas {
		tp := tpls[c.Tpl]
		a := tp.Area(c.Spec)
		what := tp.Name + " " + c.Spec
		check(t, "area "+what, areaAny(a), c.Area)
		check(t, "params "+what, answer(func() any { return tp.Params(c.Spec) }), c.Params)
		var in any
		if a != nil {
			in = answer(func() any {
				out := []any{}
				for k, v := range tp.NamesIn(a).All() {
					out = append(out, []any{k, v})
				}
				return out
			})
		}
		check(t, "names_in "+what, in, c.NamesIn)
	}
	for i, c := range f.Blocks {
		tp := tpls[c.Tpl]
		a := AreaOf(decRaw(t, tpls, c.Area))
		params := map[string]base.Value{}
		for _, p := range decRaw(t, tpls, c.Params).(base.Tuple) {
			kv := p.(base.Tuple)
			params[kv[0].(string)] = kv[1]
		}
		fmts := []base.Value(decRaw(t, tpls, c.Fmts).(base.Tuple))
		tag := decRaw(t, tpls, c.Tag)
		got := answer(func() any { return MakeBlock(tp, a, params, fmts, c.N, tag) })
		check(t, "block "+strconv.Itoa(i)+" "+tp.Name+" "+string(c.Area), got, c.Want)
	}
}

type replayFile struct {
	Fonts   map[string]*string `json:"fonts"`
	Replays []struct {
		Name  string          `json:"name"`
		Ops   json.RawMessage `json:"ops"`
		Forks int             `json:"forks"`
		Doc   json.RawMessage `json:"doc"`
		Nodes []struct {
			Fix    json.RawMessage `json:"fix"`
			Colors bool            `json:"colors"`
			Want   json.RawMessage `json:"want"`
		} `json:"nodes"`
	} `json:"replays"`
}

func fixOfJSON(t *testing.T, raw json.RawMessage) *FixSpec {
	v := parse(t, raw)
	if v == nil {
		return nil
	}
	fs := &FixSpec{}
	for _, kv := range v.(canon.Obj) {
		switch kv.K {
		case "top":
			fs.Top = kv.V
		case "left":
			fs.Left = kv.V
		}
	}
	return fs
}

func TestReplay(t *testing.T) {
	_, tpls := templates(t)
	var f replayFile
	load(t, "replay.json", &f)
	fontsOK := sameFonts(f.Fonts)
	if !fontsOK {
		t.Log("шрифты не те, что у эталона: листы to_node не сверяются")
	}
	colors := func(n string) string {
		return map[string]string{"цветтекстаполя": "#0a0b0c", "мой": "#101010"}[py.Lower(n)]
	}
	for _, c := range f.Replays {
		ops := func() []base.Value { return []base.Value(decRaw(t, tpls, c.Ops).(base.Tuple)) }
		what := c.Name + " forks=" + strconv.Itoa(c.Forks)
		check(t, "replay "+what, answer(func() any { return Replay(ops(), c.Forks) }), c.Doc)
		if !fontsOK {
			continue
		}
		for _, n := range c.Nodes {
			var fn Colors
			if n.Colors {
				fn = colors
			}
			fix := fixOfJSON(t, n.Fix)
			got := answer(func() any {
				marks := &Marks{}
				node, notes := ToNode(Replay(ops(), c.Forks), fn, marks, fix)
				vals := make([]any, len(marks.Values))
				for i, v := range marks.Values {
					vals[i] = []any{v[0], v[1]}
				}
				static := []string{}
				for s := range marks.Static {
					static = append(static, s)
				}
				slices.Sort(static)
				return []any{node, notes, canon.O("values", vals, "static", static)}
			})
			check(t, "to_node "+what+" fix="+string(n.Fix)+" colors="+strconv.FormatBool(n.Colors), got, n.Want)
		}
	}
}
