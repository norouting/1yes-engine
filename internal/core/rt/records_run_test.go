// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_records.py: эталоны разделов «записи и пример» (records.py, sample.py, sample_base.py,
// sample_sources.py)
package rt_test

import (
	"bytes"
	"fmt"
	"os"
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

// formcode.Run в режиме примерных данных (как его зовёт мастер): код модуля менеджера документа читает и пишет записи
// примера – запросы, реквизиты ссылок, СоздатьЭлемент, ПолучитьОбъект, Записать, Удалить, наборы записей регистров;
// эталон – conform/py/gen_rt_records.py → testdata/rt/records_run.json (дамп слоя formcode целиком). Случай, который
// упал на заглушке rt, пропускается (счёт по имени заглушки).

// recRunCase – formcode.Run случая row: метаданные objects ([вид, имя, XML]), модуль формы, модули других объектов
// ([вид, тип, Имя, текст]), sample сверх общего (nil – без примера мастера), данные сценария, предопределённые.
func recRunCase(form string, objects []any, row canon.Obj) any {
	get := func(k string) any { v, _ := row.Get(k); return v }
	sh := rt.NewShared()
	r := sh.Rt
	mods := map[[3]string]string{}
	for _, x := range startRunList(get("modules")) {
		p := x.([]any)
		mods[[3]string{p[0].(string), p[1].(string), p[2].(string)}] = p[3].(string)
	}
	metas := map[[2]string]*meta.Meta{}
	objs := py.NewDict[string, string]()
	enums := map[string][][2]string{}
	for _, x := range objects {
		p := x.([]any)
		kind, name := p[0].(string), p[1].(string)
		m, err := meta.LoadMeta(p[2].(string))
		if err != nil {
			panic(err)
		}
		metas[[2]string{kind, name}] = m
		objs.Set(kind+"."+py.Lower(name), name)
		if kind == "Enum" {
			enums[name] = m.ValueNames
		}
	}
	of := func(kind, name string) *meta.Meta { return metas[[2]string{kind, name}] }
	smp := rt.NewDict("meta_of", &rt.MetaOf{Of: of},
		"template", func(string, base.Value, string) base.Value { return nil }, "records", true)
	if sample := get("sample"); sample != nil {
		smp.Set("sources", rt.NewDict())
		smp.Set("sets", rt.NewDict())
		smp.Set("demand", rt.NewDict())
		smp.Set("derived", []any{})
		for _, kv := range sample.(canon.Obj) {
			smp.Set(kv.K, startRunArg(r, kv.V))
		}
	}
	// sample["predef_tree"](вид, имя) → [{"name", "title", "folder", "parent"}]
	if tree := get("predef_tree"); tree != nil {
		m := map[[2]string][]*rt.Dict{}
		for _, x := range startRunList(tree) {
			p := x.([]any)
			var items []*rt.Dict
			for _, y := range startRunArg(r, p[2]).([]any) {
				items = append(items, y.(*rt.Dict))
			}
			m[[2]string{p[0].(string), p[1].(string)}] = items
		}
		smp.Set("predef_tree", func(kind, name string) []*rt.Dict { return m[[2]string{kind, name}] })
	}
	// sample["predefined"](вид, имя) → [(имя, наименование, типы)]
	if pre := get("predefined"); pre != nil {
		m := map[[2]string][]source.Predef{}
		for _, x := range startRunList(pre) {
			p := x.([]any)
			ps := []source.Predef{}
			for _, y := range startRunArg(r, p[2]).([]any) {
				q := y.([]any)
				var types []string
				for _, t := range q[2].([]any) {
					types = append(types, t.(string))
				}
				ps = append(ps, source.Predef{Name: q[0].(string), Description: q[1].(string), Types: types})
			}
			m[[2]string{p[0].(string), p[1].(string)}] = ps
		}
		fn := func(kind, name string) []source.Predef { return m[[2]string{kind, name}] }
		smp.Set("predefined", rt.PredefinedFn(fn))
	}
	a := formcode.Args{Shared: sh, Modules: []base.ModuleText{{Origin: "конфигурация", Text: get("module").(string)}},
		XML: form, Meta: &rt.Meta{Meta: metas[[2]string{"Document", "Тест"}]}, Data: startRunDict(r, get("data")),
		EnumValues: func(n string) [][2]string { return enums[n] },
		Catalog: &source.Catalog{Common: py.NewDict[string, string](), Global: py.NewDict[string, string](),
			Objects: objs},
		Loader: func(kind, typ, name string) []base.ModuleText {
			if text, ok := mods[[3]string{kind, typ, name}]; ok {
				return []base.ModuleText{{Origin: "конфигурация", Text: text}}
			}
			return []base.ModuleText{}
		},
		SessionDate: &base.Date{S: "20260105000000"}, Sample: smp}
	var res any
	if err := base.CatchAny(func() {
		out := formcode.Run(a)
		if out == nil {
			res = canon.O("ok", nil)
			return
		}
		res = canon.O("ok", startRunNorm(startRunPlain(out, base.NewDumper(nil)).(canon.Obj)))
	}); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return res
}

func TestRecordsRunAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/records_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	form, _ := top.Get("form")
	objects, _ := top.Get("objects")
	cases, _ := top.Get("cases")
	skip := map[string]int{}
	n, ok := 0, 0
	for _, c := range cases.([]any) {
		row := c.(canon.Obj)
		name, _ := row.Get("name")
		want, _ := row.Get("want")
		var got any
		pending := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					x, isP := r.(rt.Pending)
					if !isP {
						panic(fmt.Sprintf("%s: %v", name, r))
					}
					skip[x.What]++
					p = true
				}
			}()
			got = recRunCase(form.(string), objects.([]any), row)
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
		t.Errorf("records_run %s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	}
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("records_run: сверено %d, совпало %d, ждут порта: %s", n, ok, strings.Join(sk, ", "))
}
