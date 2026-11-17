// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// extForeignParams – параметры экспортной процедуры key модуля m, которую зовут через имя модуля (общий модуль,
// менеджер); ok=false – не судим: процедуры нет, она не экспортная, под #Если, с несколькими заголовками или её
// перехватывает расширение.
func extForeignParams(m *base.ModuleCtx, key string) ([]bsl.Param, bool) {
	if m.Procs == nil {
		return nil, false
	}
	k := extForeignKey{m.Procs, key}
	extForeignMu.Lock()
	r, ok := extForeignCache[k]
	extForeignMu.Unlock()
	if ok {
		return r.ps, r.ok
	}
	r = extForeignRes{}
	if p, _ := m.Procs.Get(key); p != nil && p.Export() && !p.InPP && !m.Chain.Has(key) && extHeadsOf(m)[key] <= 1 {
		if ast, err := extParse(m, p); err == nil && ast != nil {
			r = extForeignRes{ast.Params, true}
		}
	}
	extForeignMu.Lock()
	if len(extForeignCache) > 20000 {
		extForeignCache = map[extForeignKey]extForeignRes{}
	}
	extForeignCache[k] = r
	extForeignMu.Unlock()
	return r.ps, r.ok
}

type (
	// extForeignKey – процедура модуля: по процедурам модуля (base.NewModuleCtx – общие у прогонов с теми же текстами),
	// а не по ModuleCtx – он у каждого прогона свой, и кеш по нему считал заново в каждом прогоне.
	extForeignKey struct {
		procs *py.Dict[string, *bsl.Proc]
		key   string
	}
	extForeignRes struct {
		ps []bsl.Param
		ok bool
	}
)

var (
	extForeignMu    sync.Mutex
	extForeignCache = map[extForeignKey]extForeignRes{}
	extForeignHeads = map[*py.Dict[string, *bsl.Proc]]map[string]int{}
)

// extHeadsOf – extHeads модуля m один раз на тексты модуля (заголовки большого общего модуля – на каждый вызов и
// каждый прогон дорого).
func extHeadsOf(m *base.ModuleCtx) map[string]int {
	extForeignMu.Lock()
	h, ok := extForeignHeads[m.Procs]
	extForeignMu.Unlock()
	if ok {
		return h
	}
	h = extHeads(m)
	extForeignMu.Lock()
	if len(extForeignHeads) > 2000 {
		extForeignHeads = map[*py.Dict[string, *bsl.Proc]]map[string]int{}
	}
	extForeignHeads[m.Procs] = h
	extForeignMu.Unlock()
	return h
}

// extArityText – «Слишком много (Недостаточно) фактических параметров» для n позиций аргументов при параметрах ps
// (пустая позиция – передана, обязательный параметр ею пропустить можно); "" – число подходит.
func extArityText(ps []bsl.Param, n int) string {
	req := 0
	for i, a := range ps {
		if a.Default == nil {
			req = i + 1
		}
	}
	switch {
	case n > len(ps):
		return TooMany
	case n < req:
		return NotEnough
	}
	return ""
}

// extForeignArity – вызов экспортной процедуры key модуля m через имя модуля (общий модуль, менеджер) с позициями
// аргументов a: их больше параметров процедуры или меньше последнего обязательного – аргументы вычисляются, исключение
// платформы «Слишком много (Недостаточно) фактических параметров» (без имени), путь обрывается. Модуль компилируется:
// проба 1С 8.3.27 (09.11) – общий модуль и метод объекта, пустая позиция сверх параметров – лишняя, пропуск
// обязательного пустой позицией – можно, аргументы вычислены до исключения.
func (e *Engine) extForeignArity(m *base.ModuleCtx, key string, a []bsl.Expr, st *base.State) {
	ps, ok := extForeignParams(m, key)
	if !ok {
		return
	}
	if t := extArityText(ps, len(a)); t != "" {
		e.Args(a, st)
		e.extRaise(t)
	}
}

// ExportParams – параметры экспортной процедуры key модуля m, которую зовут через имя модуля (как extForeignParams):
// ok=false – процедуры нет, она не экспортная или её не судим.
func ExportParams(m *base.ModuleCtx, key string) ([]bsl.Param, bool) { return extForeignParams(m, key) }

// ArityCalls – вызовы «ОбщийМодуль.Метод(...)» и «Коллекция.Имя.Метод(...)» (объект – именем в коде) в процедурах
// модуля, у которых позиций аргументов больше параметров экспортной процедуры модуля (cmod – общего модуля по имени в
// нижнем регистре, mgr – модуля менеджера вида и имени; nil – текста нет) или меньше последнего обязательного; для
// сверки на корпусах (conform/ext_compile_scan_test.go): extForeignArity ловит их на пути. Имя модуля – не параметр и не переменная процедуры или
// модуля, не имя его объекта own; строки внутри #Если – без проверки. Name – «Модуль.Метод: текст ошибки»
// (у менеджера – «Справочники.Имя.Метод: ...»), имена – как в коде.
func ArityCalls(ctx *base.ModuleCtx, common *py.Dict[string, string], own Names,
	cmod func(mod string) *base.ModuleCtx, mgr func(t, name string) *base.ModuleCtx) []UndefCall {
	var out []UndefCall
	_, cond := extProcLines(ctx)
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		local := map[string]bool{}
		for _, a := range ast.Params {
			local[a.Key] = true
		}
		for _, n := range bsl.Locals(ast.Body) {
			local[n] = true
		}
		mine := func(k string) bool { return local[k] || ctx.Vars.Has(k) || own != nil && own.Has(k) }
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) {
			f, ok := x.(*bsl.F)
			if !ok || cond[line] {
				return
			}
			m, ok := f.Fn.(*bsl.M)
			if !ok {
				return
			}
			var target *base.ModuleCtx
			var recv string
			switch o := m.X.(type) {
			case *bsl.N:
				if mine(o.Key) || !common.Has(o.Key) {
					return
				}
				target, recv = cmod(o.Key), o.Name
			case *bsl.M:
				n, ok := o.X.(*bsl.N)
				if !ok {
					return
				}
				t, isMgr := extMgrWords()[n.Key]
				if !isMgr || mine(n.Key) {
					return
				}
				target, recv = mgr(t, o.Name), n.Name+"."+o.Name
			}
			if target == nil {
				return
			}
			if ps, ok := extForeignParams(target, m.Key); ok {
				if t := extArityText(ps, len(f.Args)); t != "" {
					out = append(out, UndefCall{Name: recv + "." + m.Name + ": " + t, Proc: p.Name, Line: line})
				}
			}
		})
	}
	return out
}
