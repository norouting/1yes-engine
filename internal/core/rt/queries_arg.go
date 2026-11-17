// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/queries.py: вызов про пример (peek, sample_arg, dc_tainted)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// peek – peek: значение переменной или её свойства без вычисления вызовов (для выбора бюджета) или nil – None.
func (e *Engine) peek(x bsl.Expr, st *base.State) base.Value {
	switch n := x.(type) {
	case *bsl.N:
		f := st.FrameAt(st.NFrames() - 1)
		if v, ok := f.Get(n.Key); ok {
			return v
		}
		if e.Ctx().Kind == "form" {
			v, _ := st.Mod.Get(n.Key)
			return v
		}
	case *bsl.M:
		if o, ok := n.X.(*bsl.N); ok && e.Ctx().Kind == "form" {
			if sp, ok := e.FormNames[o.Key].(*base.Sp); ok && *sp == (base.Sp{Kind: "params"}) {
				v, _ := e.Params.Get(n.Key)
				return v
			}
		}
		switch b := e.peek(n.X, st).(type) {
		case *base.Coll:
			if p, ok := st.R(b).D.(*base.Props); ok && b.Kind != "map" && b.Kind != "fmap" {
				if en, ok := p.Get(n.Key); ok {
					return en.V
				}
				return nil
			}
		case *base.KV:
			switch n.Key {
			case "значение", "value":
				return b.Value
			case "ключ", "key":
				return b.Key
			}
		}
	}
	return nil
}

// sampleArg – sample_arg: табличный документ (область, макет) в значении; объект примера – только сам или в массиве,
// списке, соответствии (запись выборки или структура с объектом примера – данные для вывода, а не вывод).
func (e *Engine) sampleArg(v base.Value, st *base.State, depth int, refs bool) bool {
	c, ok := v.(*base.Coll)
	if !ok {
		return refs && e.Tainted(v, st, 3)
	}
	switch c.Kind {
	case "p:mxl", "p:mxlarea":
		return true
	case "p:composer", "p:dcsettings", "p:dctpl", "p:dcproc":
		if e.Track && depth < 2 {
			// компоновка по данным примера: в параметрах данных настроек – данные сценария
			return e.dcTainted(c, st)
		}
	}
	if c.Kind == "p:qsel" || c.Kind == "p:vtrow" || c.Kind == "struct" || c.Kind == "fstruct" || c.Kind == "?" ||
		strings.HasPrefix(c.Kind, "p:") && !strings.HasPrefix(c.Kind, "p:list:") {
		// в примере мастера структура с данными сценария (параметры отчёта), таблица и дерево значений со строками
		// записей примера (структура вида бюджета) – работа с примером
		refs = refs && e.Track && (c.Kind == "struct" || c.Kind == "fstruct" || c.Kind == "p:vt" || c.Kind == "p:vtrow")
	}
	if depth < 2 && c.Kind != "?" {
		for _, x := range qCollVals(c, st) {
			if e.sampleArg(x, st, depth+1, refs) {
				return true
			}
		}
	}
	return false
}

// dcTainted – dc_tainted: объект компоновки (компоновщик, настройки, макет, процессор) с данными сценария в
// параметрах данных.
func (e *Engine) dcTainted(c *base.Coll, st *base.State) bool {
	var v base.Value = c
	if c.Kind == "p:dcproc" {
		v = base.Prop(v, "\x00tpl", nil, st)
	}
	if x, ok := v.(*base.Coll); ok && x.Kind == "p:dctpl" {
		v = base.Prop(v, "\x00settings", nil, st)
	}
	if x, ok := v.(*base.Coll); ok && x.Kind == "p:composer" {
		v = base.Prop(v, "настройки", nil, st)
	}
	var lst base.Value
	if _, ok := v.(*base.Coll); ok {
		lst = base.Prop(base.Prop(v, "параметрыданных", nil, st), "элементы", nil, st)
	}
	l, ok := lst.(*base.Coll)
	if !ok {
		return false
	}
	d, ok := st.R(l).D.(*base.List) // обход словаря – ключи (строки): не коллекции
	if !ok {
		return false
	}
	for _, x := range d.V {
		if _, ok := x.(*base.Coll); ok && e.Tainted(base.Prop(x, "значение", nil, st), st, 1) {
			return true
		}
	}
	return false
}

// qCollVals – значения коллекции, как их обходят sample_arg и tainted: список – элементы, соответствие – значения,
// словарь свойств – значения свойств (служебные «\x00...» – только строки таблицы «\x00rows»).
func qCollVals(c *base.Coll, st *base.State) []base.Value {
	switch d := st.R(c).D.(type) {
	case *base.List:
		return d.V
	case *base.VMap:
		if c.Kind == "map" || c.Kind == "fmap" {
			return d.Values()
		}
	case *base.Props:
		var out []base.Value
		for k, x := range d.All() {
			if !strings.HasPrefix(k, "\x00") || k == "\x00rows" {
				out = append(out, x.V)
			}
		}
		return out
	}
	return nil
}
