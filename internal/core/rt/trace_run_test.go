// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package rt_test

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// formcode.Run с журналом этапов (и потоком данных) на формах поведенческих тестов Python: эталон –
// conform/py/gen_rt_trace.py → testdata/rt/trace_run.json (аргументы и результат целиком). Случай, который упал на
// заглушке rt, пропускается (счёт по имени заглушки).

// traceRunSorted – словари порядка множеств Python: сортируются с обеих сторон (как у стенда formcode).
var traceRunSorted = []string{"visible", "enabled", "readonly", "title", "page", "switch", "collapsed", "why", "fo",
	"text", "required", "status", "shown"}

func traceRunPlain(v any, x *base.Dumper) any {
	switch y := v.(type) {
	case *rt.Dict:
		out := canon.Obj{}
		for k, e := range y.All() {
			out = append(out, canon.KV{K: k, V: traceRunPlain(e, x)})
		}
		return out
	case []any:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = traceRunPlain(e, x)
		}
		return out
	case []*rt.Dict:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = traceRunPlain(e, x)
		}
		return out
	}
	return x.Value(v)
}

func traceRunDict(o canon.Obj) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for _, kv := range o {
		d.Set(kv.K, kv.V.(string))
	}
	return d
}

func traceRunTexts(v any) []base.ModuleText {
	var out []base.ModuleText
	for _, x := range v.([]any) {
		p := x.([]any)
		out = append(out, base.ModuleText{Origin: p[0].(string), Text: p[1].(string)})
	}
	return out
}

func traceRunCase(args canon.Obj) any {
	get := func(k string) any { v, _ := args.Get(k); return v }
	m, err := meta.LoadMeta(get("object").(string))
	if err != nil {
		panic(err)
	}
	cat := get("catalog").(canon.Obj)
	cg := func(k string) canon.Obj { v, _ := cat.Get(k); return v.(canon.Obj) }
	a := formcode.Args{Modules: traceRunTexts(get("modules")), XML: get("xml").(string), Meta: &rt.Meta{Meta: m},
		Existing: get("existing") == true, Trace: get("trace") == true, Flow: get("flow") == true,
		Catalog: &source.Catalog{Common: traceRunDict(cg("common")), Global: traceRunDict(cg("global")),
			Objects: traceRunDict(cg("objects"))}}
	if get("write") == true {
		a.Write = "true"
	}
	if d, ok := get("data").(canon.Obj); ok {
		a.Data = py.NewDict[string, any]()
		for _, kv := range d {
			a.Data.Set(kv.K, kv.V)
		}
	}
	mods := map[[3]string][]base.ModuleText{}
	for _, x := range get("loader").([]any) {
		p := x.([]any)
		typ, _ := p[1].(string) // None – ""
		mods[[3]string{p[0].(string), typ, p[2].(string)}] = traceRunTexts(p[3])
	}
	a.Loader = func(kind, typ, name string) []base.ModuleText {
		got, ok := mods[[3]string{kind, typ, name}]
		if !ok {
			// Python этого не спрашивал: ответ его загрузчика неизвестен – расхождение покажет результат
			return []base.ModuleText{}
		}
		return got
	}
	var res any
	if err := base.CatchAny(func() {
		out := formcode.Run(a)
		if out == nil {
			res = canon.O("ok", nil)
			return
		}
		o := traceRunPlain(out, base.NewDumper(nil)).(canon.Obj)
		for i, kv := range o {
			if d, ok := kv.V.(canon.Obj); ok && slices.Contains(traceRunSorted, kv.K) {
				s := slices.Clone(d)
				slices.SortStableFunc(s, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
				o[i].V = s
			}
		}
		res = canon.O("ok", o)
	}); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return res
}

func TestTraceRunAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/trace_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		args, _ := row.Get("args")
		want, _ := row.Get("want")
		var got any
		pending := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					x, isP := r.(rt.Pending)
					if !isP {
						panic(r)
					}
					skip[x.What]++
					p = true
				}
			}()
			got = traceRunCase(args.(canon.Obj))
			return false
		}()
		if pending {
			continue
		}
		n++
		g, w := canon.Encode(got), canon.Encode(want)
		if bytes.Equal(g, w) {
			ok++
			continue
		}
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, a, b := canon.Diff(gp, wp)
		t.Errorf("trace_run %s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	}
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("trace_run: сверено %d, совпало %d, ждут порта: %s", n, ok, strings.Join(sk, ", "))
}
