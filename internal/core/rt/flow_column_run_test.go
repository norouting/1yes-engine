// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_flow_column.py (rt/flow_column_run.json): строки табличных частей созданного объекта и путь
// колонки из ЗаполнитьЗначенияСвойств (лента колонки 1Yes.Flow)
package rt_test

import (
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// formcode.Run обработки, которая создаёт документ (нажатием аналитика или при открытии формы): «Обработка заполнения»
// документа кладёт строки запроса в табличную часть – created несёт строки (ts), журнал нажатия – путь колонки (rows);
// документ создаёт и открытие формы без нажатия (журнала нет). Эталон – дамп слоя formcode целиком.
func TestFlowColumnRunAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/flow_column_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	get := func(o canon.Obj, k string) any { x, _ := o.Get(k); return x }
	doc, err := meta.LoadMeta(get(top, "document").(string))
	if err != nil {
		t.Fatal(err)
	}
	obj, err := meta.LoadMeta(get(top, "object").(string))
	if err != nil {
		t.Fatal(err)
	}
	docMod := get(top, "doc_module").(string)
	for _, c := range get(top, "cases").([]any) {
		row := c.(canon.Obj)
		name := get(row, "name")
		smp := rt.NewDict("template", nil, "sources", rt.NewDict(), "meta_of", &rt.MetaOf{Of: func(kind, n string) *meta.Meta {
			if py.Lower(kind) == "document" && py.Lower(n) == "заказ" {
				return doc
			}
			return nil
		}})
		if get(row, "press") == true {
			smp.Set("press", rt.NewDict("press", "Создать", "times", int64(1)))
		}
		objs := py.NewDict[string, string]()
		objs.Set("Document.заказ", "Заказ")
		a := formcode.Args{Shared: rt.NewShared(),
			Modules: []base.ModuleText{{Origin: "конфигурация", Text: get(row, "module").(string)}},
			XML:     get(row, "form").(string), Meta: &rt.Meta{Meta: obj}, Data: py.NewDict[string, any](),
			Catalog: &source.Catalog{Common: py.NewDict[string, string](), Global: py.NewDict[string, string](),
				Objects: objs},
			Loader: func(kind, typ, n string) []base.ModuleText {
				if kind == "object" && py.Lower(n) == "заказ" {
					return []base.ModuleText{{Origin: "конфигурация", Text: docMod}}
				}
				return []base.ModuleText{}
			},
			Sample: smp, Trace: true}
		var got any
		if err := base.CatchAny(func() {
			out := formcode.Run(a)
			if out == nil {
				got = canon.O("ok", nil)
				return
			}
			got = canon.O("ok", startRunNorm(startRunPlain(out, base.NewDumper(nil)).(canon.Obj)))
		}); err != nil {
			got = canon.O("error", []any{err.PyType(), err.Error()})
		}
		g, w := canon.Encode(got), canon.Encode(get(row, "want"))
		if string(g) == string(w) {
			continue
		}
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, x, y := canon.Diff(gp, wp)
		t.Errorf("flow_column_run %s\n  %s\n  go: %s\n  py: %s\n  go целиком: %.300s", name, p, x, y, g)
	}
}
