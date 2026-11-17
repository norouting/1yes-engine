// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// extForeignStd – стандартные реквизиты, которые код заполняет (ЗаполнитьЗначенияСвойств, присваивание в модуле
// объекта); Ссылка и Проведен ставит платформа.
var extForeignStd = map[string][]string{
	"Document":                   {"Номер", "Дата", "ПометкаУдаления"},
	"BusinessProcess":            {"Номер", "Дата", "ПометкаУдаления"},
	"Task":                       {"Номер", "Дата", "Наименование", "ПометкаУдаления"},
	"Catalog":                    {"Код", "Наименование", "Родитель", "Владелец", "ПометкаУдаления"},
	"ChartOfCharacteristicTypes": {"Код", "Наименование", "Родитель", "ПометкаУдаления"},
	"ChartOfAccounts":            {"Код", "Наименование", "Родитель", "ПометкаУдаления"},
	"ChartOfCalculationTypes":    {"Код", "Наименование", "ПометкаУдаления"},
	"ExchangePlan":               {"Код", "Наименование", "ПометкаУдаления"},
}

// extForeignNames – реквизиты шапки чужого объекта по его метаданным (факт register: метаданные любого объекта) и
// стандартные: ключ → имя в порядке метаданных. Табличных частей нет: они – ext_foreign_ts.go.
func (e *Engine) extForeignNames(w foreignWhat) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	if fn, ok := dictGet(e.Facts, "register").(func(kind, name string) *meta.Meta); ok {
		if m := fn(w.Kind, w.Proper); m != nil && m.Attrs != nil {
			for n := range m.Attrs.All() {
				out.Set(py.Lower(n), n)
			}
		}
	}
	for _, n := range extForeignStd[w.Kind] {
		out.Set(py.Lower(n), n)
	}
	return out
}

// extForeignAttr – имя реквизита k чужого объекта c ("" – такого реквизита нет): ЗаполнитьЗначенияСвойств в чужой
// объект ставит и поля, которых код ему ещё не ставил.
func (e *Engine) extForeignAttr(c *base.Coll, k string, st *base.State) string {
	w, _ := postEntry(st.R(c).P(), "\x00fobj").(foreignWhat)
	if w.Kind == "" {
		return ""
	}
	name, _ := e.extForeignNames(w).Get(k)
	return name
}

// extForeignFill – Заполнить(ДанныеЗаполнения) чужого объекта, как у платформы: ОбработкаЗаполнения его модуля объекта
// (ДанныеЗаполнения, ТекстЗаполнения = "", СтандартнаяОбработка = Истина). ЭтотОбъект в обработчике – поля, которые
// код уже поставил, и реквизиты шапки по метаданным (значения неизвестны); что обработчик поставил, – поля объекта
// (их показывает fwrite при записи). Реквизиты основного объекта в журнале обработчик не трогает (extForeign).
// Только для отчёта об изменениях (без потока данных 1Yes.Flow). → false – обработчика нет, как раньше.
func (e *Engine) extForeignFill(c *base.Coll, v []base.Value, st *base.State) bool {
	d := st.R(c).P()
	w, _ := postEntry(d, "\x00fobj").(foreignWhat)
	if w.Kind == "" || e.Trace == nil || e.Trace.Flow != nil {
		return false
	}
	ctx := e.Module("object", w.Kind, w.Proper)
	key := ""
	for _, k := range []string{"обработказаполнения", "fillingprocessing"} {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	if key == "" {
		return false
	}
	var x base.Value
	if len(v) > 0 {
		x = v[0]
	}
	names := e.extForeignNames(w)
	rt := e.Rt()
	work := st.Fork()
	work.SetFrames([]*base.Vars{rt.NewVars(nil)})
	work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
	obj := rt.NewVars(nil)
	for k := range names.All() {
		obj.Set(k, base.U)
	}
	for k, en := range d.All() {
		if !strings.HasPrefix(k, "\x00") {
			obj.Set(k, en.V)
			names.Set(k, en.Name)
		}
	}
	obj.Set("\x00new", w.New)
	// ЭтотОбъект – объект своего вида (calls: Метаданные(), методы объекта без «ЭтотОбъект.»)
	obj.Set("\x00set", base.Tuple{w.Kind, w.Proper, base.Get(base.KindRef, w.Kind, "") + "." + py.Lower(w.Proper)})
	work.Obj = obj
	fr := &base.Vars{}
	fr.Set("\x00отказ", x)
	work.Push(fr)
	e.extForeign++
	func() {
		defer func() { e.extForeign-- }()
		e.Foreign(ctx, key, []bsl.Expr{&bsl.N{Key: "\x00отказ", Name: "\x00отказ"}, nil, nil}, work,
			[]base.Value{x, "", true}, 0)
	}()
	saved := rt.Tok
	rt.Tok = rt.NextTok()
	defer func() { rt.Tok = saved }()
	p := st.W(c).P()
	for k, y := range work.Obj.All() {
		if strings.HasPrefix(k, "\x00") {
			continue
		}
		cur, has := p.Get(k)
		if !has && y == base.U || has && base.Is(y, cur.V) {
			continue // реквизит, которого обработчик не ставил
		}
		if yc, isColl := y.(*base.Coll); isColl {
			y = e.Deep(yc, work, nil)
		}
		name, _ := names.Get(k)
		if name == "" {
			name = k
		}
		if n := extStdName(k); name == k && n != "" {
			name = n
		}
		p.Set(k, base.E(name, y))
	}
	return true
}
