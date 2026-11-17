// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package canon

import (
	"encoding/hex"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_pyjson.py → testdata/py/pyjson.json: [компактный JSON, dumps, dumps с sort_keys, repr, str,
// dumps с indent=1].

func TestPyDumpsAsPython(t *testing.T) {
	var cases [][6]string
	load(t, "pyjson.json", &cases)
	for _, c := range cases {
		v, err := Parse([]byte(c[0]))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(Encode(v)); got != c[0] {
			t.Errorf("Encode %s: %s", c[0], got)
		}
		if got := string(PyDumps(v, false)); got != c[1] {
			t.Errorf("dumps %s:\n go %s\n py %s", c[0], got, c[1])
		}
		if got := string(PyDumps(v, true)); got != c[2] {
			t.Errorf("dumps sort_keys %s:\n go %s\n py %s", c[0], got, c[2])
		}
		if got := PyRepr(v); got != c[3] {
			t.Errorf("repr %s:\n go %s\n py %s", c[0], got, c[3])
		}
		if got := PyStr(v); got != c[4] {
			t.Errorf("str %s:\n go %s\n py %s", c[0], got, c[4])
		}
		if got := string(PyDumpsIndent(v, 1)); got != c[5] {
			t.Errorf("dumps indent=1 %s:\n go %s\n py %s", c[0], got, c[5])
		}
	}
}

// Словарь, который правят по месту (*py.Dict – assume сценария, таблица строк в значении), в repr и str – как Obj:
// 27.10 таблица в assume роняла исполнитель паникой canon.PyRepr.
func TestPyReprDict(t *testing.T) {
	var cases [][6]string
	load(t, "pyjson.json", &cases)
	var toDict func(v any) any
	toDict = func(v any) any {
		switch x := v.(type) {
		case Obj:
			d := py.NewDict[string, any]()
			for _, kv := range x {
				d.Set(kv.K, toDict(kv.V))
			}
			return d
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = toDict(e)
			}
			return out
		}
		return v
	}
	for _, c := range cases {
		v, err := Parse([]byte(c[0]))
		if err != nil {
			t.Fatal(err)
		}
		d := toDict(v)
		if got := PyRepr(d); got != c[3] {
			t.Errorf("repr %s:\n go %s\n py %s", c[0], got, c[3])
		}
		if got := PyStr(d); got != c[4] {
			t.Errorf("str %s:\n go %s\n py %s", c[0], got, c[4])
		}
		// список словарей срезом []Obj (строки таблицы во входах witness) – как список: 29.10 ронял отчёт
		if got := PyRepr(toObjs(v)); got != c[3] {
			t.Errorf("repr []Obj %s:\n go %s\n py %s", c[0], got, c[3])
		}
	}
}

// toObjs – v, где непустой список из одних словарей – []Obj.
func toObjs(v any) any {
	switch x := v.(type) {
	case Obj:
		out := make(Obj, len(x))
		for i, kv := range x {
			out[i] = KV{K: kv.K, V: toObjs(kv.V)}
		}
		return out
	case []any:
		objs := make([]Obj, 0, len(x))
		for _, e := range x {
			o, ok := toObjs(e).(Obj)
			if !ok {
				break
			}
			objs = append(objs, o)
		}
		if len(x) > 0 && len(objs) == len(x) {
			return objs
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toObjs(e)
		}
		return out
	}
	return v
}

// Эталоны – conform/py/gen_pyloads.py → testdata/py/pyloads.json: [текст в hex, канонический JSON | null, исключение].
func TestParsePyAsPython(t *testing.T) {
	var cases [][3]*string
	load(t, "pyloads.json", &cases)
	for _, c := range cases {
		text, _ := hex.DecodeString(*c[0])
		v, err := ParsePy(string(text))
		switch {
		case c[2] != nil:
			if err == nil || err.Error() != *c[2] {
				t.Errorf("loads %q: Python – %s, Go – %v", text, *c[2], err)
			}
		case err != nil:
			t.Errorf("loads %q: Go – %v, Python – %s", text, err, *c[1])
		default:
			if got := string(Encode(v)); got != *c[1] {
				t.Errorf("loads %q:\n go %s\n py %s", text, got, *c[1])
			}
		}
	}
}
