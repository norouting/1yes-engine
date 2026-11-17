// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcsresult.py
package dcsresult

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_dcsresult.py → testdata/dcsresult: ответы Python. Меры со шрифтами сверяются, только если
// файлы шрифтов ENGINE_FONT_DIR те же, что у эталона (sha1); без шрифтов (getFont → nil) – всегда.

func load(t *testing.T, name string, v any) {
	b, err := os.ReadFile("../../../testdata/dcsresult/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// sameFonts – файлы шрифтов fonts.Dir те же, что у эталона.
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

// withFonts – f без шрифтов (off) или с ними.
func withFonts(off bool, f func()) {
	if off {
		saved := getFont
		getFont = func(int64, string, bool) *fonts.Font { return nil }
		defer func() { getFont = saved }()
	}
	f()
}

// num – число случая: {"int": цифры} | {"float": repr} | {"bool": b}.
func num(t *testing.T, m map[string]any) base.Value {
	switch {
	case m["int"] != nil:
		n, ok := new(big.Int).SetString(m["int"].(string), 10)
		if !ok {
			t.Fatalf("int %v", m["int"])
		}
		return py.NormBig(n)
	case m["float"] != nil:
		f, err := strconv.ParseFloat(m["float"].(string), 64)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	return m["bool"].(bool)
}

// answer – {"ok": значение} | {"error": [тип, текст]} от f.
func answer(f func() any) (out any) {
	if e := py.Catch(func() { out = canon.O("ok", f()) }); e != nil {
		return canon.O("error", []any{e.Type, e.Msg})
	}
	return out
}

// same – значение Go и ответ Python (JSON) совпадают в каноническом JSON: ключи по порядку, int и float различаются.
func same(t *testing.T, got any, want json.RawMessage) bool {
	w, err := canon.Parse(want)
	if err != nil {
		t.Fatal(err)
	}
	return string(canon.Encode(got)) == string(canon.Encode(w))
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func must(v any, err error) any {
	if err != nil {
		panic(err)
	}
	return v
}

type funcsFile struct {
	fakeMeta
	Fonts     map[string]*string `json:"fonts"`
	FmtNumber []struct {
		X    map[string]any  `json:"x"`
		Fmt  string          `json:"fmt"`
		Want json.RawMessage `json:"want"`
	} `json:"fmt_number"`
	TextPx []struct {
		NoFont bool            `json:"nofont"`
		S      string          `json:"s"`
		Pt     map[string]any  `json:"pt"`
		Face   *string         `json:"face"`
		Bold   bool            `json:"bold"`
		Want   json.RawMessage `json:"want"`
	} `json:"text_px"`
	LinesIn []struct {
		NoFont bool            `json:"nofont"`
		S      string          `json:"s"`
		Pt     map[string]any  `json:"pt"`
		Width  int             `json:"width"`
		Want   json.RawMessage `json:"want"`
	} `json:"lines_in"`
	Placeholder []struct {
		S    *string         `json:"s"`
		Want json.RawMessage `json:"want"`
	} `json:"placeholder"`
	H []struct {
		Parts []string        `json:"parts"`
		Want  json.RawMessage `json:"want"`
	} `json:"h"`
	Samples []struct {
		Period [][3]int        `json:"period"`
		Types  []string        `json:"types"`
		N      int64           `json:"n"`
		Key    string          `json:"key"`
		Title  string          `json:"title"`
		Want   json.RawMessage `json:"want"`
		Date   json.RawMessage `json:"date"`
	} `json:"samples"`
	Number []struct {
		Key  string          `json:"key"`
		N    int64           `json:"n"`
		Fmt  string          `json:"fmt"`
		Want json.RawMessage `json:"want"`
	} `json:"number"`
}

// fakeMeta – заглушки метаданных и перечислений эталона (META, ENUMS генератора): [вид, имя, {"object_pres", "synonym",
// "std_len", "attrs"}].
type fakeMeta struct {
	Meta  [][3]any               `json:"meta"`
	Enums map[string][][2]string `json:"enums"`
}

func (fm fakeMeta) of() func(kind, name string) *meta.Meta {
	out := map[[2]string]*meta.Meta{}
	for _, m := range fm.Meta {
		d := m[2].(map[string]any)
		md := &meta.Meta{Kind: m[0].(string), Name: m[1].(string), ObjectPres: str(d["object_pres"]),
			Synonym: str(d["synonym"])}
		if sl, ok := d["std_len"].(map[string]any); ok {
			md.StdLen = py.NewDict[string, int]()
			for k, v := range sl {
				md.StdLen.Set(k, int(v.(float64)))
			}
		}
		if as, ok := d["attrs"].(map[string]any); ok {
			md.Attrs = py.NewDict[string, *meta.Attr]()
			for k, v := range as {
				md.Attrs.Set(k, &meta.Attr{Synonym: str(v.(map[string]any)["synonym"])})
			}
		}
		out[[2]string{m[0].(string), m[1].(string)}] = md
	}
	return func(kind, name string) *meta.Meta { return out[[2]string{kind, name}] }
}

func (fm fakeMeta) enum(name string) [][2]string { return fm.Enums[name] }

func dt(d [3]int) base.PyDT { return base.NewPyDT(d[0], d[1], d[2], 0, 0, 0) }

func TestFuncs(t *testing.T) {
	var f funcsFile
	load(t, "funcs.json", &f)
	fontsOK := sameFonts(f.Fonts)
	if !fontsOK {
		t.Logf("шрифты %s не те, что у эталона: меры со шрифтами не сверяются", fonts.Dir)
	}
	bad := 0
	check := func(what string, got any, want json.RawMessage) {
		if !same(t, got, want) {
			if bad++; bad <= 20 {
				t.Errorf("%s: Go %s, Python %s", what, canon.Encode(got), want)
			}
		}
	}
	for _, c := range f.FmtNumber {
		x := num(t, c.X)
		check(fmt.Sprintf("fmt_number(%v, %q)", c.X, c.Fmt), answer(func() any { return FmtNumber(x, c.Fmt) }), c.Want)
	}
	runs := 0
	for _, c := range f.TextPx {
		if !c.NoFont && !fontsOK {
			continue
		}
		face := ""
		if c.Face != nil {
			face = *c.Face
		}
		pt := num(t, c.Pt)
		withFonts(c.NoFont, func() {
			check(fmt.Sprintf("text_px(%q, %v, %v, %q, nofont=%v)", c.S, c.Pt, c.Bold, face, c.NoFont),
				answer(func() any { return TextPx(c.S, pt, c.Bold, face) }), c.Want)
		})
		runs++
	}
	for _, c := range f.LinesIn {
		if !c.NoFont && !fontsOK {
			continue
		}
		pt := num(t, c.Pt)
		withFonts(c.NoFont, func() {
			check(fmt.Sprintf("lines_in(%q, %d, %v, nofont=%v)", c.S, c.Width, c.Pt, c.NoFont),
				answer(func() any { return LinesIn(c.S, c.Width, pt, false, "Arial") }), c.Want)
		})
		runs++
	}
	for _, c := range f.Placeholder {
		s := ""
		if c.S != nil {
			s = *c.S
		}
		check(fmt.Sprintf("_placeholder(%q)", s), answer(func() any { return Placeholder(s) }), c.Want)
	}
	for _, c := range f.H {
		check(fmt.Sprintf("_h(%q)", c.Parts), H(c.Parts...), c.Want)
	}
	for _, c := range f.Samples {
		sm := &Samples{Period: [2]base.PyDT{base.NewPyDT(2026, 1, 1, 0, 0, 0), base.NewPyDT(2026, 1, 7, 0, 0, 0)}}
		if c.Period != nil {
			sm = &Samples{Meta: f.of(), Enum: f.enum, Period: [2]base.PyDT{dt(c.Period[0]), dt(c.Period[1])}}
		}
		if c.Date != nil {
			var got []any
			for n := int64(1); n < 40; n++ {
				got = append(got, answer(func() any {
					d := sm.Date(n)
					return fmt.Sprintf("%04d-%02d-%02d", d.Year(), d.Month(), d.Day())
				}))
			}
			check(fmt.Sprintf("Samples%v.date", c.Period), got, c.Date)
			continue
		}
		check(fmt.Sprintf("Samples%v.value(%q, %d, %q)", c.Period, c.Types, c.N, c.Key),
			answer(func() any { return sm.Value(c.Types, c.N, c.Key, c.Title) }), c.Want)
	}
	for _, c := range f.Number {
		check(fmt.Sprintf("Samples.number(%q, %d, %q)", c.Key, c.N, c.Fmt), Number(c.Key, c.N, c.Fmt), c.Want)
	}
	if bad > 0 {
		t.Fatalf("расхождений: %d", bad)
	}
	t.Logf("fmt_number %d, мер %d, _placeholder %d, _h %d, Samples %d, number %d", len(f.FmtNumber), runs,
		len(f.Placeholder), len(f.H), len(f.Samples), len(f.Number))
}

type buildFile struct {
	fakeMeta
	Fonts  map[string]*string `json:"fonts"`
	Schema string             `json:"schema"`
	Cases  []struct {
		NoFont  bool                      `json:"nofont"`
		Session *string                   `json:"session"`
		Users   map[string]map[string]any `json:"users"`
		Variant string                    `json:"variant"`
		Period  [][3]int                  `json:"period"`
		Plain   bool                      `json:"plain"`
		Want    json.RawMessage           `json:"want"`
	} `json:"cases"`
}

func TestBuild(t *testing.T) {
	var f buildFile
	load(t, "build.json", &f)
	fontsOK := sameFonts(f.Fonts)
	if !fontsOK {
		t.Logf("шрифты %s не те, что у эталона: результаты со шрифтами не сверяются", fonts.Dir)
	}
	schema, err := dcs.NewSchema(f.Schema, "Схема", nil)
	if err != nil {
		t.Fatal(err)
	}
	metaOf := &dcs.MetaOf{Of: f.of()}
	runs := 0
	for _, c := range f.Cases {
		if !c.NoFont && !fontsOK {
			continue
		}
		var v *base.DcVariant
		for _, x := range schema.Variants {
			if x.Name == c.Variant {
				v = x
			}
		}
		var users map[string]*User
		if c.Users != nil {
			users = map[string]*User{}
			for k, u := range c.Users {
				uu := &User{}
				if b, ok := u["use"].(bool); ok {
					uu.Use = &b
				}
				if val, ok := u["value"].(map[string]any); ok {
					if s, ok := val["text"].(string); ok {
						uu.Text = &s
					}
				}
				users[k] = uu
			}
		}
		var session *base.Date
		day := base.NewPyDT(2026, 1, 15, 0, 0, 0)
		if c.Session != nil {
			s := *c.Session
			session = &base.Date{S: s}
			day = base.NewPyDT(atoi(s[:4]), atoi(s[4:6]), atoi(s[6:8]), 0, 0, 0)
		}
		got := any(nil)
		withFonts(c.NoFont, func() {
			got = answer(func() any {
				if c.Plain {
					p := [2]base.PyDT{dt(c.Period[0]), dt(c.Period[1])}
					node, notes := Build(schema, v, nil, nil, nil, &p, nil, &day)
					return []any{node, notes}
				}
				node, notes := Build(schema, v, users, metaOf, f.enum, nil, ParamTextFn(session, f.enum), &day)
				return []any{node, notes}
			})
		})
		if !same(t, got, c.Want) {
			w, _ := canon.Parse(c.Want)
			at, gv, wv := canon.Diff(must(canon.Parse(canon.Encode(got))), w)
			t.Errorf("build(%s, session=%v, users=%v, nofont=%v): %s: Go %s, Python %s", c.Variant, c.Session != nil,
				c.Users != nil, c.NoFont, at, gv, wv)
		}
		runs++
	}
	t.Logf("build: %d из %d", runs, len(f.Cases))
}
