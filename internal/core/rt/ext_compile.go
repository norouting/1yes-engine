// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"sort"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// NotDefined – ошибка компиляции модуля у платформы: вызов без объекта, имени которого нет.
const NotDefined = "Процедура или функция с указанным именем не определена"

// UndefCall – вызов без объекта, имени которого нет ни в модуле, ни среди экспортных процедур глобальных общих
// модулей, ни среди функций платформы (и методов формы – в модуле формы): модуль с ним платформа не компилирует, и
// ни одна его процедура не исполняется.
type UndefCall struct {
	Name, Proc string
	Line       int
	Borrow     bool // реквизит основного объекта, которого расширение не заимствовало (ExtNames)
	Late       bool // переменная процедуры, которую присваивают только ниже
}

// extCompileKey – модуль (процедуры – общие у контекстов одного текста) и что видно из него глобально.
type extCompileKey struct {
	procs  *py.Dict[string, *bsl.Proc]
	chain  *py.Dict[string, []*base.Layer]
	kind   string
	global *py.Dict[string, string]
}

var (
	extCompileMu    sync.Mutex
	extCompileCache = map[extCompileKey][]UndefCall{}
)

// DropCompileCaches – забыть итоги проверок компиляции (их ключи держат процедуры модулей, и после bsl.DropCaches и
// base.DropCaches память не освобождается). Для долгого процесса – вместе с ними.
func DropCompileCaches() {
	extCompileMu.Lock()
	extCompileCache = map[extCompileKey][]UndefCall{}
	extCompileMu.Unlock()
	extWeaveMu.Lock()
	extWeaveCache = map[*py.Dict[string, *bsl.Proc]][]CompileErr{}
	extWeaveMu.Unlock()
	extCtxMu.Lock()
	extCtxCache = map[extCtxKey][]CompileErr{}
	extCtxMu.Unlock()
	extDeclMu.Lock()
	extDeclCache = map[extDeclKey]extDeclRes{}
	extDeclMu.Unlock()
	extVarsMu.Lock()
	extVarsCache = map[extVarsKey][]UndefCall{}
	extVarsMu.Unlock()
	extSideMu.Lock()
	extSideCache = map[extSideKey][]CompileErr{}
	extSideMu.Unlock()
	extScopeMu.Lock()
	extScopeCache = map[*py.Dict[string, string]]*VarScope{}
	extScopeMu.Unlock()
	extTypesMu.Lock()
	extTypesCache = map[extTypesKey][]UndefCall{}
	extTypesMu.Unlock()
}

// extMod – разбор процедур модуля и его строки (extProcLines) на время одной проверки компиляции (ModuleCompileErrs):
// подпроверки разбирали модуль каждая заново – 5 разборов и 6 проходов по строкам на модуль, больше половины CPU
// сценария (07.11, ERP: ~500 модулей и 1,3 млн строк на сценарий). Дольше проверки разбор не держим – память.
type extMod struct {
	mu   sync.Mutex
	refs int
	asts map[*bsl.Proc]extAST
	decl map[string]bool
	cond map[int]bool
}

type extAST struct {
	ast *bsl.ProcAST
	err error
}

var (
	extModMu sync.Mutex
	extMods  = map[*base.ModuleCtx]*extMod{}
)

// extModUse – разбор модуля ctx общий у подпроверок, пока не вызвана возвращённая функция.
func extModUse(ctx *base.ModuleCtx) (done func()) {
	extModMu.Lock()
	m := extMods[ctx]
	if m == nil {
		m = &extMod{asts: map[*bsl.Proc]extAST{}}
		extMods[ctx] = m
	}
	m.refs++
	extModMu.Unlock()
	return func() {
		extModMu.Lock()
		if m.refs--; m.refs == 0 {
			delete(extMods, ctx)
		}
		extModMu.Unlock()
	}
}

func extModOf(ctx *base.ModuleCtx) *extMod {
	extModMu.Lock()
	defer extModMu.Unlock()
	return extMods[ctx]
}

// extParse – bsl.ParseProc процедуры p модуля ctx; в проверке модуля (extModUse) – один раз на процедуру.
func extParse(ctx *base.ModuleCtx, p *bsl.Proc) (*bsl.ProcAST, error) {
	m := extModOf(ctx)
	if m == nil {
		return bsl.ParseProc(p.Text, p.Line, p.Exec)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.asts[p]; ok {
		return r.ast, r.err
	}
	ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
	m.asts[p] = extAST{ast, err}
	return ast, err
}

// UndefinedCalls – такие вызовы модуля формы, общего модуля, модуля объекта, набора записей и менеджера (они зовут без
// объекта и методы своего объекта – extObjSpecs; тип, которого в таблице нет, – без проверки), модуля команды (кроме
// &НаСервереБезКонтекста – extSkipProc), сеанса, управляемого приложения, сервиса, внешнего соединения; global –
// экспортные процедуры глобальных общих модулей (имя → модуль). Процедура, которую разбор не берёт, – без проверки.
// По строкам.
func UndefinedCalls(ctx *base.ModuleCtx, global *py.Dict[string, string]) []UndefCall {
	if ctx == nil || ctx.Kind != "form" && !extPlainModule(ctx) && !extObjModule(ctx) {
		return nil
	}
	if _, ok := extObjSpecOf(ctx); extObjModule(ctx) && !ok {
		return nil
	}
	key := extCompileKey{ctx.Procs, ctx.Chain, ctx.Kind + "." + ctx.Type, global}
	extCompileMu.Lock()
	got, ok := extCompileCache[key]
	extCompileMu.Unlock()
	if ok {
		return got
	}
	var out []UndefCall
	decl, cond := extProcLines(ctx)
	for _, p := range ctx.Procs.Values() {
		if p.InPP || extSkipProc(ctx, p) {
			continue
		}
		ast, err := extParse(ctx, p) // не p.AST(): разбор всех процедур модуля в памяти не держим
		if err != nil || ast == nil {
			continue
		}
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) {
			f, ok := x.(*bsl.F)
			if !ok {
				return
			}
			n, ok := f.Fn.(*bsl.N)
			if ok && !decl[n.Key] && !cond[line] && !extKnownCall(ctx, n.Key, global) {
				name := n.Name
				if name == "" {
					name = n.Key
				}
				out = append(out, UndefCall{Name: name, Proc: p.Name, Line: line})
			}
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extCompileMu.Lock()
	if len(extCompileCache) > 20000 { // долгий процесс: контексты модулей пересобираются (DropCaches)
		extCompileCache = map[extCompileKey][]UndefCall{}
	}
	extCompileCache[key] = out
	extCompileMu.Unlock()
	return out
}

// extProcLines – по строкам текстов модуля: имена объявленных процедур (нарезка на процедуры не узнаёт «КонецПроцедуры»
// после неразрывного пробела – у платформы это пробел, – и следующие процедуры уходят в текст предыдущей; заголовок с
// именем на следующей строке после «Функция» – тоже) и строки
// внутри #Если: исполнитель берёт ветки для сервера и тонкого клиента, а платформа компилирует модуль в каждом его
// контексте со своими символами – вызов там проверять нечем.
// В проверке модуля (extModUse) – один раз на модуль; карты общие – не менять.
func extProcLines(ctx *base.ModuleCtx) (decl map[string]bool, cond map[int]bool) {
	m := extModOf(ctx)
	if m == nil {
		return extScanLines(ctx)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.decl == nil {
		m.decl, m.cond = extScanLines(ctx)
	}
	return m.decl, m.cond
}

// extHeadRune – строка (без пробелов в начале) начинается с «#» или первой буквы «Процедура», «Функция», «Procedure»,
// «Function» в любом регистре: другим строкам py.Lower целиком не нужен – ни одно их начало в нижнем регистре не
// совпадёт (строчные п, ф, p, f дают только они и их заглавные).
func extHeadRune(s string) bool {
	return s != "" && (strings.IndexByte("#pPfF", s[0]) >= 0 || strings.HasPrefix(s, "п") || strings.HasPrefix(s, "П") ||
		strings.HasPrefix(s, "ф") || strings.HasPrefix(s, "Ф"))
}

func extScanLines(ctx *base.ModuleCtx) (decl map[string]bool, cond map[int]bool) {
	decl, cond = map[string]bool{}, map[int]bool{}
	for _, t := range ctx.Texts { // «Функция» и имя на разных строках – нарезка такую процедуру не берёт, платформа – да
		head := false
		for _, line := range strings.Split(t.Text, "\n") {
			s := py.Strip(line)
			if !head && (len(s) > len("процедура") || !extHeadRune(s)) { // не «Функция» одна на строке
				continue
			}
			low := py.Lower(s)
			if head && low != "" {
				if j := strings.IndexFunc(low, func(r rune) bool { return !py.IsWord(r) }); j > 0 {
					decl[low[:j]] = true
				}
			}
			head = head && low == "" || low == "процедура" || low == "функция" || low == "procedure" || low == "function"
		}
	}
	for _, p := range ctx.Procs.Values() {
		depth := 0
		for i, line := range strings.Split(p.Text, "\n") {
			low := strings.TrimLeftFunc(line, py.IsSpace)
			if !extHeadRune(low) {
				if depth > 0 {
					cond[p.Line+i] = true
				}
				continue
			}
			low = py.Lower(low)
			if rest, ok := strings.CutPrefix(low, "#"); ok { // «# Если» с пробелом платформа принимает
				low = "#" + strings.TrimLeft(rest, " \t")
			}
			switch {
			case strings.HasPrefix(low, "#если") || strings.HasPrefix(low, "#if"):
				depth++
			case strings.HasPrefix(low, "#конецесли") || strings.HasPrefix(low, "#endif"):
				depth = max(depth-1, 0)
			}
			if depth > 0 {
				cond[p.Line+i] = true
			}
			for _, w := range []string{"процедура", "функция", "procedure", "function"} {
				if rest, ok := strings.CutPrefix(low, w); ok && rest != "" && py.IsSpace([]rune(rest)[0]) {
					rest = strings.TrimLeftFunc(rest, py.IsSpace)
					if j := strings.IndexFunc(rest, func(r rune) bool { return !py.IsWord(r) }); j > 0 {
						decl[rest[:j]] = true
					} else if j < 0 && rest != "" {
						decl[rest] = true
					}
				}
			}
		}
	}
	return decl, cond
}

// extKnownCall – имя вызова без объекта видно из модуля: процедура модуля (и расширений), экспортная процедура
// глобального общего модуля, функция платформы или то, что исполнитель исполняет сам; в модуле формы – и метод формы.
// Метод формы (РеквизитФормыВЗначение, ИзменитьРеквизиты ...) исполнитель исполняет и вне формы, а 1С там его не знает
// (CheckConfig 8.3.27, cprobe65–66: общий модуль, объект, менеджер, команда, сеанс, сервис, приложение).
func extKnownCall(ctx *base.ModuleCtx, key string, global *py.Dict[string, string]) bool {
	if base.FormMethods[key] && ctx.Kind != "form" && !ctx.Has(key, false) {
		return global.Has(key)
	}
	if ctx.Has(key, false) || extPlatformCalls[key] || base.Pure[key] || base.Noop[key] || base.Idle[key] {
		return true
	}
	if _, ok := base.Builtins[key]; ok {
		return true
	}
	if global != nil {
		if g, _ := global.Get(key); g != "" {
			return true
		}
	}
	if extObjModule(ctx) {
		s, _ := extObjSpecOf(ctx)
		return s.calls[key]
	}
	return ctx.Kind == "form" && (base.FormMethods[key] || extFormCalls[key])
}

// extWalkBlock – выражения (и вложенные) в операторах блока со строкой оператора.
func extWalkBlock(b bsl.Block, f func(bsl.Expr, int)) {
	for _, s := range b {
		line := s.Line()
		x := func(e bsl.Expr) { extWalkExpr(e, line, f) }
		switch t := s.(type) {
		case *bsl.Set:
			x(t.Target)
			x(t.Value)
		case *bsl.Call:
			x(t.X)
		case *bsl.If:
			for _, br := range t.Branches {
				x(br.Cond)
				extWalkBlock(br.Body, f)
			}
			extWalkBlock(t.Else, f)
		case *bsl.Each:
			x(t.Coll)
			extWalkBlock(t.Body, f)
		case *bsl.For:
			x(t.From)
			x(t.To)
			extWalkBlock(t.Body, f)
		case *bsl.While:
			x(t.Cond)
			extWalkBlock(t.Body, f)
		case *bsl.Try:
			extWalkBlock(t.Body, f)
			extWalkBlock(t.Except, f)
		case *bsl.Ret:
			x(t.X)
		case *bsl.Raise:
			x(t.X)
		}
	}
}

func extWalkExpr(e bsl.Expr, line int, f func(bsl.Expr, int)) {
	if e == nil {
		return
	}
	f(e, line)
	switch t := e.(type) {
	case *bsl.F:
		if _, ok := t.Fn.(*bsl.N); !ok {
			extWalkExpr(t.Fn, line, f)
		}
		for _, a := range t.Args {
			extWalkExpr(a, line, f)
		}
	case *bsl.M:
		extWalkExpr(t.X, line, f)
	case *bsl.I:
		extWalkExpr(t.X, line, f)
		extWalkExpr(t.Index, line, f)
	case *bsl.New:
		for _, a := range t.Args {
			extWalkExpr(a, line, f)
		}
	case *bsl.NewD:
		for _, a := range t.Args {
			extWalkExpr(a, line, f)
		}
	case *bsl.Cond:
		extWalkExpr(t.If, line, f)
		extWalkExpr(t.Then, line, f)
		extWalkExpr(t.Else, line, f)
	case *bsl.And:
		extWalkExpr(t.A, line, f)
		extWalkExpr(t.B, line, f)
	case *bsl.Or:
		extWalkExpr(t.A, line, f)
		extWalkExpr(t.B, line, f)
	case *bsl.Not:
		extWalkExpr(t.X, line, f)
	case *bsl.Neg:
		extWalkExpr(t.X, line, f)
	case *bsl.Op:
		extWalkExpr(t.A, line, f)
		extWalkExpr(t.B, line, f)
	}
}

// extCompile – оператор исполнения: путь вошёл в модуль формы или общий модуль, который платформа не компилирует, –
// исключение платформы на первом его операторе (путь обрывается, как у вызова такого модуля в 1С). Модуль –
// проверяется, когда меняется модуль верхнего кадра; ошибки модуля за прогон не меняются – считаются один раз (путь
// ходит между модулем объекта и общими модулями, и проверка каждого входа заново – 15% CPU отчёта по слиянию).
func (e *Engine) extCompile() {
	ctx := e.Stack[len(e.Stack)-1].Ctx
	if ctx == e.extCompileLast {
		return
	}
	e.extCompileLast = ctx
	bad, ok := e.extCompileMemo[ctx]
	if !ok {
		if bad = e.extCompileErrs(ctx); len(bad) > 0 {
			bad = e.extCompileNew(ctx, bad)
		}
		if e.extCompileMemo == nil {
			e.extCompileMemo = map[*base.ModuleCtx][]CompileErr{}
		}
		e.extCompileMemo[ctx] = bad
	}
	if len(bad) == 0 {
		return
	}
	text := OptStr{V: bad[0].Text, Ok: true}
	e.Trace.Raise(text, bad[0].Line, false)
	panic(&base.Raise{What: text.V})
}

// extCompileNew – ошибки bad, которых в модуле не было до правки (Facts.CompileWas: та же процедура и текст). Проверка
// сравнивает путь до и после: ошибка исходника оборвала бы оба на одном операторе, и правка за ним не видна (31.10:
// опечатка в конце функции модуля формы клиента – у мутанта движений «Поведение не изменилось»).
func (e *Engine) extCompileNew(ctx *base.ModuleCtx, bad []CompileErr) []CompileErr {
	if e.extFacts == nil || e.extFacts.CompileWas == nil {
		return bad
	}
	name := ctx.Obj
	if ctx.Kind == "form" {
		name = ""
	}
	was, ok := e.extFacts.CompileWas(ctx.Kind, ctx.Type, name)
	if !ok {
		return bad
	}
	seen := map[[2]string]int{}
	for _, x := range was {
		seen[[2]string{x.Proc, x.Text}]++
	}
	var out []CompileErr
	for _, x := range bad {
		if k := [2]string{x.Proc, x.Text}; seen[k] > 0 {
			seen[k]--
			continue
		}
		out = append(out, x)
	}
	return out
}

// extCompileErrs – ModuleCompileErrs с тем, что знает прогон: переменные модуля формы – когда известны все её реквизиты
// (форма правки ветки не применена – ExtKnown – не проверяется), модуля объекта – когда известны его метаданные
// (ext_compile_obj.go). Итоги, которые переживают процесс (Facts.CompileDisk), – у всех модулей, кроме формы прогона.
func (e *Engine) extCompileErrs(ctx *base.ModuleCtx) []CompileErr {
	in := CompileIn{Global: e.Catalog.Global, Sides: e.extCommonSides(ctx)}
	var disk *CompileDisk
	if e.extFacts != nil {
		disk = e.extFacts.CompileDisk
	}
	switch {
	case ctx.Kind == "common":
		in.Scope = e.extVarScope()
	case ctx.Kind == "form" && ctx == e.FormCtx && e.Form != nil && e.Form.ExtKnown == nil && e.Form.Attrs != nil:
		in.Scope, in.Own, in.Texts = e.extVarScope(), e.Form.Attrs, e.extFormTexts
		disk = nil
	case extObjModule(ctx) && !e.extStale(ctx.Type, ctx.Obj): // имена объекта ветки не знаем – переменные не проверяются
		if own := e.extObjNames(ctx); own != nil {
			in.Scope, in.Own, in.Texts = e.extVarScope(), own, ctx.Texts
		}
	}
	if disk != nil {
		return disk.moduleErrs(ctx, in)
	}
	return ModuleCompileErrs(ctx, in)
}

// CompileIn – что, кроме текстов, нужно проверке компиляции модуля (ModuleCompileErrs).
type CompileIn struct {
	Global *py.Dict[string, string] // экспортные процедуры глобальных общих модулей (имя → модуль)
	Scope  *VarScope                // что видно из конфигурации; nil – переменные не проверяются
	Own    Names                    // реквизиты формы, имена объекта; nil – у формы и объекта переменные не проверяются
	Texts  []base.ModuleText        // тексты модуля для его переменных (Перем); у общего модуля – не нужны
	Sides  *CommonSides             // флаги общего модуля; nil – не знаем
}

// ModuleCompileErrs – ошибки компиляции модуля по строкам: вызов неизвестного имени, чтение неизвестной переменной и
// глобального имени, которого нет на сервере (ext_compile_vars.go), «Новый» с типом, которого нет (ext_compile_types.go), перехваты расширений
// (ext_compile_weave.go), имена, которых нет там, где компилируется процедура, контекст формы, число параметров вызова
// процедуры модуля, процедура как функция, встроенная функция оператором и занятое имя процедуры (ext_compile_ctx.go),
// объявления – повтор имён, Перем не в начале и с занятым именем, Перем там, где нельзя, Возврат, Ждать, Асинх на
// сервере (ext_compile_decl.go). Путь исполнения (extCompileErrs) и раздел отчёта engine check о модулях черновика –
// одна проверка.
func ModuleCompileErrs(ctx *base.ModuleCtx, in CompileIn) []CompileErr {
	defer extModUse(ctx)()
	var out []CompileErr
	for _, u := range UndefinedCalls(ctx, in.Global) {
		out = append(out, CompileErr{Text: NotDefined + " (" + u.Name + ")", Proc: u.Proc, Line: u.Line})
	}
	if in.Scope != nil && (extPlainModule(ctx) || in.Own != nil) {
		for _, u := range UndefinedVars(ctx, in.Texts, in.Scope, in.Own) {
			t := NotVar + " (" + u.Name + ")"
			switch {
			case u.Borrow: // присвоить выше – завести переменную вместо реквизита: компилируется, но не то
				t += " – реквизит или табличная часть основного объекта, не заимствованные расширением: пиши ЭтотОбъект." +
					u.Name + " или заимствуй " + u.Name + " в расширение"
			case u.Late:
				t += " – его присваивают ниже, а переменная процедуры есть только со строки первого присваивания: " +
					"присвой до чтения"
			}
			out = append(out, CompileErr{Text: t, Proc: u.Proc, Line: u.Line})
		}
		out = append(out, SideVarErrors(ctx, in.Texts, in.Scope, in.Own, in.Sides)...)
	}
	for _, u := range UndefinedTypes(ctx) {
		out = append(out, CompileErr{Text: NotType + " (" + u.Name + ")", Proc: u.Proc, Line: u.Line})
	}
	out = append(out, WeaveErrors(ctx)...)
	out = append(out, CtxErrors(ctx, in.Global, in.Sides)...)
	out = append(out, DeclErrors(ctx, in.Sides)...)
	out = append(out, TakenVarErrors(ctx, in.Own, in.Scope, in.Sides)...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// extCommonSides – флаги общего модуля ctx (Facts.Common); не общий модуль или не знаем – nil.
func (e *Engine) extCommonSides(ctx *base.ModuleCtx) *CommonSides {
	if ctx.Kind != "common" || e.extFacts == nil || e.extFacts.Common == nil {
		return nil
	}
	var out *CommonSides
	if base.CatchAny(func() { out = e.extFacts.Common(ctx.Name) }) != nil {
		return nil
	}
	return out
}
