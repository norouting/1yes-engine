// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/formcode.py: run
//
// Package formcode – исполнение кода формы при открытии (formcode.run): форма нового или записанного объекта, поверх
// – данные сценария; повторы из-за вложенных вызовов вне бюджета, сбой исполнения – пустой результат с причиной в
// notes. Исполнитель – internal/core/rt.
package formcode

import (
	"strconv"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Args – аргументы formcode.run (смысл и умолчания – docstring Python). Shared – состояние прогона (base, кеши rt):
// nil – новый прогон; общий Shared – как один процесс Python (кеши с историей переживают прогоны).
type Args struct {
	Modules     []base.ModuleText
	XML         string
	BaseXML     string // Form.xml основной конфигурации у формы из расширения; "" – None
	Meta        *rt.Meta
	FoOn        func(name string) bool // nil – None
	Data        *py.Dict[string, any]
	EnumValues  func(name string) [][2]string // nil – None
	Fix         func(*base.AttrType)          // раскрытие определяемых типов (Fixer); nil – None
	Existing    bool
	Loader      rt.Loader
	Catalog     *source.Catalog
	Rights      *py.Dict[string, any]
	UnknownRest bool
	Report      rt.DcsSchema
	Session     *py.Dict[string, any]
	SessionDate *base.Date // nil – None
	Sample      *rt.Dict
	Trace       bool
	Write       rt.Mode // "" | "true" | "post" | "load" (запись обменом, под exact)
	Flow        bool
	Changes     []rt.Change
	Reuse       func(module string) bool
	React       any
	Movements   *rt.Movements
	Predefined  rt.PredefinedFn
	// Exact – механизмы платформы и записи журнала, ещё не включённые для всех (цепочки flows, Engine); FoSources –
	// откуда значения функциональных опций {опция: "infobase" | "profile" | подпись source.FOSources}; Facts – факты
	// конфигурации; Press – затем пользователь нажимает команды формы ([имя команды]); Code – объект пишет код, а не
	// форма (под exact, code_scenario)
	Exact     bool
	FoSources map[string]string
	Facts     *rt.Facts
	Press     []string
	Code      *rt.Code
	// ExtItems – (только Go, base.Ext) имена элементов форм правки, которых нет в Form.xml графа (FormModel.ExtKnown)
	ExtItems []string
	// ExtBase – (только Go, base.Ext) входы из базы клиента (rt.Opts.ExtBase)
	ExtBase map[string]bool
	// Make – новый объект не командой «Создать» (make_new): {"copy": {"values"}} | {"basis": {"type", "key"?}}
	Make   *rt.Dict
	Shared *rt.Shared
}

// caught – исключения, при которых run отдаёт пустой результат с причиной (except в formcode.run): RecursionError –
// счётчик глубины rt (docs/interpreter.md, раздел 7); BslError – подкласс ValueError.
var caught = map[string]bool{"RecursionError": true, "ParseError": true, "KeyError": true, "TypeError": true,
	"ValueError": true, "BslError": true, "AttributeError": true, "IndexError": true}

// emptyKeys – ключи-словари пустого результата, по порядку.
var emptyKeys = []string{"visible", "enabled", "readonly", "title", "page", "switch", "collapsed", "why", "fo", "text",
	"required", "status"}

// Run – formcode.run: результат исполнения (как Engine.result) или пустой при сбое; nil – все повторы ушли в
// перезапуск (None у Python). Заглушки rt (rt.Pending) и исключения вне списка except идут дальше.
func Run(a Args) *rt.Dict {
	sh := a.Shared
	if sh == nil {
		sh = rt.NewShared()
	}
	if a.Movements != nil {
		// движения – MECH движений на время прогона (finally – как было)
		mech := &sh.Rt.Mech
		saved := *mech
		for _, k := range base.MoveMech {
			mech.Set(k, true)
		}
		defer func() { *mech = saved }()
	}
	return run(a, sh)
}

func run(a Args, sh *rt.Shared) (res *rt.Dict) {
	defer func() {
		if p := recover(); p != nil {
			x, ok := p.(*py.Exc)
			if e, bad := p.(*bsl.Error); bad { // ошибка разбора процедуры (startThrow): BslError(ValueError) Python
				x, ok = &py.Exc{Type: "BslError", Msg: e.Msg}, true
			}
			if !ok || !caught[x.Type] {
				panic(p)
			}
			res = failed(a, x)
		}
	}()
	// over, mods – на один run, общие для повторов
	sh.Over, sh.Mods, sh.History = py.NewDict[string, int](), map[rt.ModKey]*base.ModuleCtx{}, nil
	form := sh.Rt.NewFormModel(a.XML, a.BaseXML, a.Fix)
	if base.Ext && len(a.ExtItems) > 0 {
		form.ExtKnown = map[string]bool{}
		for _, n := range a.ExtItems {
			form.ExtKnown[py.Lower(n)] = true
		}
	}
	for attempt := 0; attempt <= base.MaxRestarts; attempt++ {
		r, restart := once(a, sh, form, attempt)
		if restart {
			continue
		}
		if attempt > 0 {
			note := "исполнение повторено " + strconv.Itoa(attempt) + " раз: вложенные вызовы вне бюджета не исполняются"
			switch l := dictGet(r, "notes").(type) {
			case []any:
				r.Set("notes", append(l, note))
			case []string:
				r.Set("notes", append(l, note))
			}
		}
		return r
	}
	return nil
}

// once – один повтор: Engine заново (повтор на последнем – вложенные вызовы с копией пути); _Restart – повторить.
func once(a Args, sh *rt.Shared, form *base.FormModel, attempt int) (r *rt.Dict, restart bool) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(*base.Restart); ok {
				restart = true
				return
			}
			panic(p)
		}
	}()
	e := rt.NewEngine(rt.Opts{Shared: sh, Modules: a.Modules, Form: form, Meta: a.Meta, FoOn: a.FoOn, Data: a.Data,
		EnumValues: a.EnumValues, Existing: a.Existing, Loader: a.Loader, Catalog: a.Catalog, Rights: a.Rights,
		UnknownRest: a.UnknownRest, NestedFork: attempt == base.MaxRestarts, Report: a.Report, Session: a.Session,
		SessionDate: a.SessionDate, Sample: a.Sample, Trace: a.Trace, Write: a.Write, Flow: a.Flow,
		Changes: a.Changes, Reuse: a.Reuse, React: a.React, Movements: a.Movements, Predefined: a.Predefined,
		Exact: a.Exact, FoSources: a.FoSources, Facts: a.Facts, Press: a.Press, Code: a.Code,
		Make: a.Make, ExtBase: a.ExtBase})
	if a.Sample != nil && a.Sample.Len() > 0 {
		return e.RunSample(), false
	}
	return e.Run(), false
}

func dictGet(d *rt.Dict, k string) any {
	v, _ := d.Get(k)
	return v
}

// failed – результат сбоя: кода будто нет, причина – в notes.
func failed(a Args, x *py.Exc) *rt.Dict {
	d := rt.NewDict()
	for _, k := range emptyKeys {
		d.Set(k, rt.NewDict())
	}
	unused := []any{}
	for _, k := range a.Data.Keys() {
		unused = append(unused, k)
	}
	d.Set("unknown", []any{})
	d.Set("form_readonly", nil)
	d.Set("existing", a.Existing)
	d.Set("notes", []any{"код формы не исполнен: " + x.Type + ": " + x.Msg})
	d.Set("unused_data", unused)
	return d
}

// Fixer – fix для FormModel из meta.DefinedTypeFixer: реквизит формы {**квалификаторы, "types": типы} правится на
// месте; ошибка чтения определяемого типа – исключение Python (Throw).
func Fixer(fix func(*meta.Attr) error) func(*base.AttrType) {
	if fix == nil {
		return nil
	}
	return func(t *base.AttrType) {
		a := &meta.Attr{Types: t.Types, Quals: t.Quals}
		if err := fix(a); err != nil {
			Throw(err)
		}
		t.Types, t.Quals = a.Types, a.Quals
	}
}

// Throw – ошибка с типом Python (*py.Exc, source.SourceError, ...) как исключение Python: panic(*py.Exc) с тем же
// типом и str(e). Ошибка без типа Python – ошибка порта: panic(err).
func Throw(err error) {
	if x, ok := err.(*py.Exc); ok {
		panic(x)
	}
	t := py.TypeOf(err)
	if t == "" {
		panic(err)
	}
	panic(&py.Exc{Type: t, Msg: err.Error()})
}
