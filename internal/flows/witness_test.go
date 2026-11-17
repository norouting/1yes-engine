// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Эталоны – conform/py/gen_flows_witness.py → testdata/flows/witness.json: вызовы witness, которые делают тесты
// Python, и ответы Python.

// wtMeta – метаданные findings из эталона: {"truthy", "attrs": [[имя, типы]], "ts": [[имя, [[колонка,
// типы]]]]} | null (как пишет jmeta генератора; стенд и тесты слоя – тем же видом).
func wtMeta(v any) *WitnessMeta {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil
	}
	if t, _ := o.Get("truthy"); t != true {
		return nil
	}
	m := &WitnessMeta{}
	attrs, _ := o.Get("attrs")
	for _, a := range attrs.([]any) {
		p := a.([]any)
		m.Attrs = append(m.Attrs, WitnessAttr{p[0].(string), wtStrs(p[1])})
	}
	tss, _ := o.Get("ts")
	for _, x := range tss.([]any) {
		p := x.([]any)
		ts := WitnessTS{Name: p[0].(string)}
		for _, c := range p[1].([]any) {
			q := c.([]any)
			ts.Cols = append(ts.Cols, WitnessAttr{q[0].(string), wtStrs(q[1])})
		}
		m.TS = append(m.TS, ts)
	}
	return m
}

func wtStrs(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

// wtOpts – implied, foreign, methods, globals эталона → WitnessCallsOpts.
func wtOpts(c canon.Obj) WitnessCallsOpts {
	var o WitnessCallsOpts
	if v, _ := c.Get("implied"); v != nil {
		o.Implied = map[string][]string{}
		for _, x := range v.([]any) {
			p := x.([]any)
			o.Implied[p[0].(string)] = wtStrs(p[1])
		}
	}
	if v, _ := c.Get("foreign"); v != nil {
		o.Foreign = map[[2]string][][2]string{}
		for _, x := range v.([]any) {
			p := x.([]any)
			k := wtStrs(p[0])
			var xs [][2]string
			for _, y := range p[1].([]any) {
				t := wtStrs(y)
				xs = append(xs, [2]string{t[0], t[1]})
			}
			o.Foreign[[2]string{k[0], k[1]}] = xs
		}
	}
	switch v, _ := c.Get("methods"); x := v.(type) {
	case bool:
		o.AllMethods = x
	case []any:
		o.Methods = map[string]bool{}
		for _, k := range wtStrs(x) {
			o.Methods[k] = true
		}
	}
	if v, _ := c.Get("globals"); v != nil {
		o.Globals = map[string]string{}
		for _, x := range v.([]any) {
			p := wtStrs(x)
			o.Globals[p[0]] = p[1]
		}
	}
	return o
}

// wtResult – {"ok": значение} | {"error": [тип, текст]}, как run() генератора.
func wtResult(v any, err error) canon.Obj {
	if err != nil {
		we := err.(*WitnessError)
		return canon.O("error", []any{we.Type, we.Msg})
	}
	return canon.O("ok", v)
}

func wtStr(c canon.Obj, k string) string {
	v, _ := c.Get(k)
	s, _ := v.(string)
	return s
}

func wtList[T any](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func TestWitnessAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/flows/witness.json")
	if err != nil {
		t.Fatal(err)
	}
	all, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, raw := range all.([]any) {
		c := raw.(canon.Obj)
		op, _ := c.Get("op")
		var got canon.Obj
		switch op {
		case "findings":
			meta, _ := c.Get("meta")
			fs, err := WitnessFindings(wtStr(c, "a"), wtStr(c, "b"), wtMeta(meta))
			got = wtResult(wtList(fs), err)
		case "edits":
			es, err := WitnessEdits(wtStr(c, "a"), wtStr(c, "b"))
			got = wtResult(wtList(es), err)
		case "calls":
			ps, err := WitnessModuleCalls(wtStr(c, "text"), wtOpts(c))
			got = wtResult(WitnessCallsCanon(ps), err)
		case "proc_calls":
			m := bsl.ModuleOf(wtStr(c, "text"), "", false)
			cs, ok, err := WitnessProcCallsOf(m, wtStr(c, "key"), wtOpts(c))
			got = wtResult(WitnessCallsList(cs, ok), err)
		case "assume_text":
			v, _ := c.Get("v")
			got = canon.O("ok", WitnessAssumeText(v))
		default:
			t.Fatalf("неизвестный случай %v", op)
		}
		want, _ := c.Get("want")
		if g, w := canon.Encode(got), canon.Encode(want); !bytes.Equal(g, w) {
			gv, _ := canon.Parse(g)
			path, ga, wa := canon.Diff(gv, want)
			t.Errorf("случай %d (%s): %s\n  go     %s\n  python %s", i, op, path, ga, wa)
		}
	}
	_ = json.Valid
}
