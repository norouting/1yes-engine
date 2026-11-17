// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_dcsrt.py: эталоны разделов «дерево значений и компоновка в коллекцию значений» (dcs_values.py)
// и «отчёт на СКД» (dcs_report.py)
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
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// formcode.Run на формах документа в режиме примера мастера (sample) и на форме отчёта с основной схемой (report,
// данные сценария): эталон – conform/py/gen_rt_dcsrt.py → testdata/rt/dcs_values.json (дамп слоя formcode целиком).
// Случай, который упал на заглушке rt, пропускается (счёт по имени заглушки).

// dcsrtDict – JSON-объект как словарь Python (*rt.Dict), вложенные – тоже.
func dcsrtDict(v any) any {
	o, ok := v.(canon.Obj)
	if !ok {
		return v
	}
	d := rt.NewDict()
	for _, kv := range o {
		d.Set(kv.K, dcsrtDict(kv.V))
	}
	return d
}

// dcsrtSortKeys – словарь с ключами по порядку.
func dcsrtSortKeys(d canon.Obj) canon.Obj {
	s := slices.Clone(d)
	slices.SortStableFunc(s, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
	return s
}

// dcsrtNormTree – нормализация дерева, как conform_py.formcode._norm: unplaced, delete, props – по имени, skipped_in и
// свойства элементов (props[*].props, add[*].props) – по ключам (обход множеств Python).
func dcsrtNormTree(tree canon.Obj) {
	name := func(x any) string {
		if el, ok := x.(canon.Obj); ok {
			x, _ = el.Get("name")
		}
		s, _ := x.(string)
		return s
	}
	for t, part := range tree {
		switch part.K {
		case "unplaced", "delete", "props":
			if list, ok := part.V.([]any); ok {
				s := slices.Clone(list)
				slices.SortStableFunc(s, func(a, b any) int { return strings.Compare(name(a), name(b)) })
				tree[t].V = s
			}
		case "skipped_in":
			if d, ok := part.V.(canon.Obj); ok {
				tree[t].V = dcsrtSortKeys(d)
			}
		}
		if part.K != "props" && part.K != "add" {
			continue
		}
		list, _ := tree[t].V.([]any)
		for _, x := range list {
			el, _ := x.(canon.Obj)
			for j, p := range el {
				if d, ok := p.V.(canon.Obj); ok && p.K == "props" {
					el[j].V = dcsrtSortKeys(d)
				}
			}
		}
	}
}

func dcsrtCase(form, object, module string, sample, data any, report *dcs.Schema) any {
	m, err := meta.LoadMeta(object)
	if err != nil {
		panic(err)
	}
	a := formcode.Args{Modules: []base.ModuleText{{Origin: "конфигурация", Text: module}}, XML: form,
		Meta: &rt.Meta{Meta: m}, Catalog: &source.Catalog{}, Report: report,
		Loader: func(kind, typ, name string) []base.ModuleText { return []base.ModuleText{} }}
	if s, ok := dcsrtDict(sample).(*rt.Dict); ok {
		a.Sample = s
	}
	if d, ok := dcsrtDict(data).(*rt.Dict); ok {
		a.Data = (*py.Dict[string, any])(d)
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
				o[i].V = dcsrtSortKeys(d)
			}
			if tree, ok := kv.V.(canon.Obj); ok && kv.K == "tree" {
				dcsrtNormTree(tree)
			}
		}
		res = canon.O("ok", o)
	}); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return res
}

func TestDcsValuesAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/dcs_values.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	get := func(o canon.Obj, k string) any {
		x, _ := o.Get(k)
		return x
	}
	schemaText := get(top, "report_schema").(string)
	skip := map[string]int{}
	n, ok := 0, 0
	run := func(kind string, rows []any, form, object string, report bool) {
		for _, r := range rows {
			row := r.(canon.Obj)
			name, module, want := get(row, "name"), get(row, "module"), get(row, "want")
			var schema *dcs.Schema
			if report {
				if schema, err = dcs.NewSchema(schemaText, "ОсновнаяСхемаКомпоновкиДанных", nil); err != nil {
					t.Fatal(err)
				}
			}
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
				got = dcsrtCase(form, object, module.(string), get(row, "sample"), get(row, "data"), schema)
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
			t.Errorf("%s %s\n  %s\n  go: %s\n  py: %s", kind, name, p, a, b)
		}
	}
	run("dcs_values", get(top, "cases").([]any), get(top, "form").(string), get(top, "object").(string), false)
	run("dcs_report", get(top, "report_cases").([]any), get(top, "report_form").(string),
		get(top, "report_object").(string), true)
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("dcs_values: сверено %d, совпало %d, ждут порта: %s", n, ok, strings.Join(sk, ", "))
}
