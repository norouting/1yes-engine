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
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// extObjSpec – имена платформы у модулей одного вида и типа (extObjSpecs): свойства и методы без объекта.
type extObjSpec struct {
	common, predef bool
	props, calls   map[string]bool
}

// extObjSpecOf – имена платформы у модуля объекта, набора записей или менеджера ctx;
// ok false – модуль другой или тип без таблицы: без проверки.
func extObjSpecOf(ctx *base.ModuleCtx) (extObjSpec, bool) {
	if !extObjModule(ctx) {
		return extObjSpec{}, false
	}
	s, ok := extObjSpecs[[2]string{ctx.Kind, ctx.Type}]
	return s, ok
}

// ObjProps – свойства объекта (набора записей, менеджера) вида kind типа typ у платформы (extObjSpecs: русское и
// английское имя, нижний регистр) – для путей к данным формы (engine check); nil – таблицы нет.
func ObjProps(kind, typ string) map[string]bool {
	return extObjSpecs[[2]string{kind, typ}].props
}

// extObjModule – модуль объекта (менеджера значения константы), набора записей или менеджера.
func extObjModule(ctx *base.ModuleCtx) bool {
	return ctx.Kind == "object" || ctx.Kind == "recordset" || ctx.Kind == "manager"
}

// ObjNames – свои имена объекта модуля ctx (в нижнем регистре): реквизиты (измерения и ресурсы регистра, реквизиты
// адресации), табличные части и признаки учёта плана счетов из метаданных m и общие реквизиты конфигурации common (у
// объектов, у которых они есть); у менеджера – значения перечисления и предопределённые элементы predef. nil – имён не
// знаем: метаданных нет, тип без таблицы, общие реквизиты (common nil) или предопределённые (predef nil) нужны, а их не
// читали.
func ObjNames(ctx *base.ModuleCtx, m *meta.Meta, common *py.Dict[string, string], predef []string) *py.Dict[string, bool] {
	s, ok := extObjSpecOf(ctx)
	if !ok || m == nil || s.common && common == nil || s.predef && predef == nil {
		return nil
	}
	out := py.NewDict[string, bool]()
	if ctx.Kind == "manager" {
		for _, v := range m.ValueNames {
			out.Set(py.Lower(v[0]), true)
		}
		for _, n := range predef {
			out.Set(py.Lower(n), true)
		}
		return out
	}
	for n := range m.Attrs.All() {
		out.Set(py.Lower(n), true)
	}
	for n := range m.TS.All() {
		out.Set(py.Lower(n), true)
	}
	for _, n := range m.Flags {
		out.Set(py.Lower(n), true)
	}
	if s.common {
		for n := range common.All() {
			out.Set(n, true)
		}
	}
	return out
}

// ExtNames – имена объекта модуля (Names) и те из них, которых процедурам расширения по имени не видно (HiddenNames).
// Hidden: происхождение текста модуля («расширение Имя») → имена в нижнем регистре.
type ExtNames struct {
	Names
	Hidden  map[string]map[string]bool
	Inserts map[string]map[int]bool // происхождение текста → строки внутри #Вставка (ExtInserts)
}

// ExtInserts – строки внутри #Вставка ... #КонецВставки текстов расширений texts (до снятия: engine check снимает их
// пустыми строками, номера те же): происхождение → номера строк.
func ExtInserts(texts []base.ModuleText) map[string]map[int]bool {
	out := map[string]map[int]bool{}
	for _, t := range texts {
		lines := map[int]bool{}
		insert := false
		for i, ln := range strings.Split(t.Text, "\n") {
			if kind, open, ok := extPPOf(ln); ok {
				if kind == "insert" {
					insert = open
				}
				continue
			}
			if insert {
				lines[i+1] = true
			}
		}
		out[t.Origin] = lines
	}
	return out
}

// HiddenNames – ExtNames.Hidden модуля объекта: реквизиты и табличные части основного объекта base для текстов
// расширений origins, в которых у объекта нет XML (заготовка SDD: состав и модули, объект заимствует человек по «Работе
// вручную», реквизиты при этом не заимствуются). Модулю расширения по имени видны только заимствованные: CheckConfig
// 8.3.27 и 8.5.1 (проба 107 на учебной, черновики SDD на ERP 2.6 – 03.11) – «Variable is not defined»; стандартные
// реквизиты – можно, ЭтотОбъект.Имя – только предупреждение; режим совместимости расширения (8.3.12–8.3.27) не важен.
// Расширение с XML объекта из репо не судим: в выгрузке клиента модули заимствованного объекта без заимствованных
// реквизитов читают их по имени (скан 49) – сверить в 1С нечем. XML объекта из черновика (сборка заготовки SDD) судим:
// listed – имена (в нижнем регистре), которые этот XML заимствует или добавляет, они видны (1С 8.5.1 на той же сборке
// черновиков D1 U2 и D3 R1, 04.11, – те же ошибки, что у заготовки). В методе &ИзменениеИКонтроль текст основного
// метода их читает законно, судим только #Вставка (проба 111: S1 – ошибка только во вставке, S2 &Вместо – как у
// обычной процедуры; черновики SDD C1–C5 – иначе ~30 ложных на каждом). Пусто – nil.
func HiddenNames(base *meta.Meta, origins []string, listed map[string]map[string]bool) map[string]map[string]bool {
	if base == nil || len(origins) == 0 {
		return nil
	}
	hid := map[string]bool{}
	for n := range base.Attrs.All() {
		hid[py.Lower(n)] = true
	}
	for n := range base.TS.All() {
		hid[py.Lower(n)] = true
	}
	if len(hid) == 0 {
		return nil
	}
	out := map[string]map[string]bool{}
	for _, o := range origins {
		if len(listed[o]) == 0 {
			out[o] = hid
			continue
		}
		own := map[string]bool{}
		for n := range hid {
			if !listed[o][n] {
				own[n] = true
			}
		}
		if len(own) > 0 {
			out[o] = own
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// extObjNames – ObjNames объекта модуля ctx: метаданные с расширениями (Facts.Object, в режиме примера – MetaOf),
// общие реквизиты каталога, предопределённые (Facts.Predef, PredefinedFn); чего-то нет – nil (без проверки). На модуль
// – один раз за прогон: от ответа зависит кеш UndefinedVars.
func (e *Engine) extObjNames(ctx *base.ModuleCtx) *py.Dict[string, bool] {
	if own, ok := e.extObjOwn[ctx]; ok {
		return own
	}
	own := e.extObjNames0(ctx)
	if e.extObjOwn == nil {
		e.extObjOwn = map[*base.ModuleCtx]*py.Dict[string, bool]{}
	}
	e.extObjOwn[ctx] = own
	return own
}

func (e *Engine) extObjNames0(ctx *base.ModuleCtx) *py.Dict[string, bool] {
	s, ok := extObjSpecOf(ctx)
	if !ok || ctx.Obj == "" {
		return nil
	}
	m, ok := e.extObjMeta(ctx)
	if !ok {
		return nil
	}
	var predef []string
	if base.CatchAny(func() {
		switch {
		case !s.predef:
		case e.extFacts != nil && e.extFacts.Predef != nil:
			predef = e.extFacts.Predef(ctx.Type, ctx.Obj)
		case e.PredefinedFn != nil:
			predef = []string{}
			for _, p := range e.PredefinedFn(ctx.Type, ctx.Obj) {
				predef = append(predef, p.Name)
			}
		}
	}) != nil {
		return nil
	}
	var common *py.Dict[string, string]
	if e.Catalog != nil {
		common = e.Catalog.Attrs
	}
	return ObjNames(ctx, m, common, predef)
}

// extObjMeta – метаданные объекта модуля ctx с расширениями (Facts.Object, в режиме примера – MetaOf); ok false –
// чтение упало.
func (e *Engine) extObjMeta(ctx *base.ModuleCtx) (m *meta.Meta, ok bool) {
	ok = base.CatchAny(func() {
		switch {
		case e.extFacts != nil && e.extFacts.Object != nil:
			m = e.extFacts.Object(ctx.Type, ctx.Obj)
		case e.MetaOf != nil && e.MetaOf.Of != nil:
			m = e.MetaOf.Of(ctx.Type, e.MetaProper(ctx.Type, py.Lower(ctx.Obj), ctx.Obj))
		}
	}) == nil
	return m, ok
}
