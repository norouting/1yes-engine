// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_mxlmove.py: эталоны раздела «макеты и табличный документ» (rt/mxl_runtime.py)
package rt_test

import (
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/mxl"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// formcode.Run в режиме примерных данных: код формы берёт макеты (ПолучитьОбщийМакет, ПолучитьМакет модуля
// менеджера), области, параметры и оформление и выводит их в табличные документы реквизитов формы; эталон –
// conform/py/gen_rt_mxlmove.py → testdata/rt/mxl_runtime_run.json (результат целиком, операции листов – mxlRunEnc).
// Случай, который упал на заглушке rt, пропускается (счёт по имени заглушки).

// mxlRunEnc – mxl_enc генератора: макет – {"$tpl": имя}, mxl.UNKNOWN – {"$u": 1}, datetime – {"$dt": [...]}, шрифт
// – {"$font": пары}, кортеж – список, значение base – как есть (кодек стенда).
func mxlRunEnc(x any) any {
	switch v := x.(type) {
	case *mxl.Template:
		return rt.NewDict("$tpl", v.Name)
	case *mxl.Unknown:
		return rt.NewDict("$u", int64(1))
	case base.PyDT:
		return rt.NewDict("$dt", []any{int64(v.Year()), int64(v.Month()), int64(v.Day()), int64(v.Hour()),
			int64(v.Minute()), int64(v.Second())})
	case []base.NV:
		pairs := []any{}
		for _, kv := range v {
			pairs = append(pairs, []any{kv.N, mxlRunEnc(kv.V)})
		}
		return rt.NewDict("$font", pairs)
	case base.Tuple:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = mxlRunEnc(e)
		}
		return out
	case []base.Value:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = mxlRunEnc(e)
		}
		return out
	}
	return x
}

func mxlRunCase(form, object string, tpls []any, row canon.Obj) any {
	get := func(k string) any { v, _ := row.Get(k); return v }
	sh := rt.NewShared()
	m, err := meta.LoadMeta(object)
	if err != nil {
		panic(err)
	}
	type key struct {
		kind, owner, name string
		none              bool
	}
	texts := map[key]any{}
	for _, x := range tpls {
		p := x.([]any)
		owner, _ := p[1].(string)
		texts[key{p[0].(string), owner, p[2].(string), p[1] == nil}] = p[3]
	}
	tplFn := func(kind string, owner base.Value, name string) base.Value {
		o, _ := owner.(string)
		got, ok := texts[key{kind, o, name, owner == nil}]
		if !ok || got == nil {
			return nil
		}
		if e, ok := got.(canon.Obj); ok {
			r, _ := e.Get("raise")
			p := r.([]any)
			py.Throw(p[0].(string), p[1].(string))
		}
		return got.(string)
	}
	of := func(kind, name string) *meta.Meta {
		if kind == "Document" && name == "Тест" {
			return m
		}
		return nil
	}
	smp := rt.NewDict("meta_of", &rt.MetaOf{Of: of}, "template", tplFn)
	if get("cells") == true {
		smp.Set("cells", true)
	}
	if get("track") == true {
		smp.Set("sources", rt.NewDict())
		smp.Set("sets", rt.NewDict())
		smp.Set("demand", rt.NewDict())
		smp.Set("derived", []any{})
	}
	mgr, _ := get("module").(string)
	body := get("body").(string)
	text := "\n&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)" + body + "\nКонецПроцедуры\n"
	objs := py.NewDict[string, string]()
	objs.Set("Document.тест", "Тест")
	a := formcode.Args{Shared: sh, Modules: []base.ModuleText{{Origin: "конфигурация", Text: text}}, XML: form,
		Meta: &rt.Meta{Meta: m}, Trace: get("cells") == true,
		Catalog: &source.Catalog{Common: py.NewDict[string, string](), Global: py.NewDict[string, string](),
			Objects: objs},
		Loader: func(kind, typ, name string) []base.ModuleText {
			if mgr != "" && kind == "manager" && typ == "Document" && name == "Тест" {
				return []base.ModuleText{{Origin: "конфигурация", Text: mgr}}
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
		if sheets, ok := out.Get("sheets"); ok {
			enc := rt.NewDict()
			for k, v := range sheets.(*rt.Dict).All() {
				if e, ok := v.([]any); ok {
					enc.Set(k, []any{mxlRunEnc(e[0]), e[1], e[2]})
				} else {
					enc.Set(k, v)
				}
			}
			out.Set("sheets", enc)
		}
		res = canon.O("ok", startRunNorm(startRunPlain(out, base.NewDumper(nil)).(canon.Obj)))
	}); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return res
}

func TestMxlRuntimeAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/mxl_runtime_run.json")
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
	tpls, _ := top.Get("templates")
	cases, _ := top.Get("cases")
	skip := map[string]int{}
	n, ok := 0, 0
	for _, c := range cases.([]any) {
		row := c.(canon.Obj)
		name, _ := row.Get("name")
		want, _ := row.Get("want")
		var got any
		if mvPending(skip, func() { got = mxlRunCase(form.(string), object.(string), tpls.([]any), row) }, name) {
			continue
		}
		n++
		if mvSame(t, "mxl_runtime "+name.(string), got, want) {
			ok++
		}
	}
	t.Logf("mxl_runtime: сверено %d, совпало %d, ждут порта: %s", n, ok, mvSkipped(skip))
}
