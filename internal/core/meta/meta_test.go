// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package meta

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Эталоны – от engine/core/meta.py: conform/py/gen_meta.py → testdata/meta/cases.json.

type cases struct {
	Load  [][3]json.RawMessage `json:"load"`
	Merge [][5]json.RawMessage `json:"merge"`
	Forms [][4]json.RawMessage `json:"forms"`
}

func str(t *testing.T, m json.RawMessage) string {
	var s string
	if err := json.Unmarshal(m, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// part – вид результата эталона: значение или {"$err": тип, "msg": текст у SourceError}.
func part(v any, err error) any {
	if err == nil {
		return v
	}
	var se *source.SourceError
	if errors.As(err, &se) {
		return canon.O("$err", "SourceError", "msg", se.Msg)
	}
	return canon.O("$err", py.TypeOf(err))
}

func check(t *testing.T, name string, want json.RawMessage, got any) {
	t.Helper()
	w, err := canon.Parse(want)
	if err != nil {
		t.Fatal(err)
	}
	if g := canon.Encode(got); !bytes.Equal(g, canon.Encode(w)) {
		p, a, b := canon.Diff(got, w)
		t.Errorf("%s: расхождение в %s:\n go %s\n py %s", name, p, a, b)
	}
}

// fetcher – определяемые типы эталона: имя → XML | null (нет) | "!err" (SourceError).
func fetcher(t *testing.T, m json.RawMessage) Fetch {
	if string(m) == "null" {
		return nil
	}
	var d map[string]*string
	if err := json.Unmarshal(m, &d); err != nil {
		t.Fatal(err)
	}
	return func(name string) (string, bool, error) {
		v := d[name]
		switch {
		case v == nil:
			return "", false, nil
		case *v == "!err":
			return "", false, &source.SourceError{Msg: "нет сети: " + name}
		}
		return *v, true, nil
	}
}

func canonOf(m *Meta, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return m.Canon(), nil
}

func load(t *testing.T) cases {
	b, err := os.ReadFile("../../../testdata/meta/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLoadMetaAsPython(t *testing.T) {
	for _, c := range load(t).Load {
		check(t, str(t, c[0]), c[2], part(canonOf(LoadMeta(str(t, c[1])))))
	}
}

func TestMergeExpandAsPython(t *testing.T) {
	for _, c := range load(t).Merge {
		var exts [][2]string
		if err := json.Unmarshal(c[2], &exts); err != nil {
			t.Fatal(err)
		}
		fetch := fetcher(t, c[3])
		got := part(func() (any, error) {
			m, err := LoadMeta(str(t, c[1]))
			if err != nil {
				return nil, err
			}
			var ext []ExtXML
			for _, e := range exts {
				ext = append(ext, ExtXML{Ext: e[0], Text: e[1]})
			}
			if m, err = MergeMeta(m, ext); err != nil {
				return nil, err
			}
			return canonOf(ExpandDefinedTypes(m, fetch))
		}())
		check(t, str(t, c[0]), c[4], got)
	}
}

// formAttrs – реквизиты формы так, как их читает base: квалификаторы, типы, заголовок, раскрытый определяемый тип.
func formAttrs(text string, fetch Fetch) (any, error) {
	root, err := etree.FromString([]byte(text))
	if err != nil {
		return nil, err
	}
	fix := DefinedTypeFixer(fetch)
	out := []any{}
	for a := range root.Iter(F + "Attribute") {
		q, err := QualsOf(a)
		if err != nil {
			return nil, err
		}
		ty, err := Types(a)
		if err != nil {
			return nil, err
		}
		x := &Attr{Types: slices.Clone(ty), Quals: q}
		fixed := part(func() (any, error) {
			if err := fix(x); err != nil {
				return nil, err
			}
			return append(x.Quals.Canon().(canon.Obj), canon.KV{K: "types", V: strs(x.Types)}), nil
		}())
		out = append(out, canon.O("quals", q.Canon(), "types", strs(ty), "title", Content(a.Find(F+"Title")),
			"fix", fixed))
	}
	return out, nil
}

func TestFormAttrsAsPython(t *testing.T) {
	for _, c := range load(t).Forms {
		check(t, str(t, c[0]), c[3], part(formAttrs(str(t, c[1]), fetcher(t, c[2]))))
	}
}
