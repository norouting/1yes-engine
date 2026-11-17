// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_calls.py: эталоны разделов «вызовы платформы» (calls.py, items.py, appearance.py, metadata.py)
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
)

// formcode.Run на модулях формы, которые зовут методы коллекций, таблицы значений, элементов формы, условного
// оформления и метаданных: эталон – conform/py/gen_rt_calls.py → testdata/rt/calls.json (дамп слоя formcode целиком).
// Случай, который упал на заглушке rt, пропускается (счёт по имени заглушки).

func callsCase(form, object, module string) any {
	m, err := meta.LoadMeta(object)
	if err != nil {
		panic(err)
	}
	a := formcode.Args{Modules: []base.ModuleText{{Origin: "конфигурация", Text: module}}, XML: form,
		Meta: &rt.Meta{Meta: m}, Catalog: &source.Catalog{},
		Loader: func(kind, typ, name string) []base.ModuleText { return []base.ModuleText{} }}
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

func TestCallsAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	form, _ := top.Get("form")
	object, _ := top.Get("object")
	cases, _ := top.Get("cases")
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range cases.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		module, _ := row.Get("module")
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
			got = callsCase(form.(string), object.(string), module.(string))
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
		t.Errorf("calls %s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	}
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("calls: сверено %d, совпало %d, ждут порта: %s", n, ok, strings.Join(sk, ", "))
}
