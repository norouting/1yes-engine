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

// TooMany, NotEnough – ошибки компиляции модуля у платформы: число фактических параметров вызова процедуры модуля.
const (
	TooMany   = "Слишком много фактических параметров"
	NotEnough = "Недостаточно фактических параметров"
)

// CommonSides – где платформа компилирует общий модуль: флаги Server и ClientManagedApplication его XML; Call – флаг
// ServerCall (серверный модуль виден клиенту, cprobe79), Global – глобальный модуль.
type CommonSides struct{ Server, Thin, Call, Global bool }

// CommonSidesOf – CommonSides по XML общего модуля.
func CommonSidesOf(xml string) *CommonSides {
	return &CommonSides{Server: strings.Contains(xml, "<Server>true</Server>"),
		Thin: strings.Contains(xml, "<ClientManagedApplication>true</ClientManagedApplication>"),
		Call: strings.Contains(xml, "<ServerCall>true</ServerCall>"), Global: strings.Contains(xml, "<Global>true</Global>")}
}

type extCtxKey struct {
	procs  *py.Dict[string, *bsl.Proc]
	chain  *py.Dict[string, []*base.Layer]
	kind   string
	global *py.Dict[string, string]
	known  bool
	sides  CommonSides
	thin   bool
}

var (
	extCtxMu    sync.Mutex
	extCtxCache = map[extCtxKey][]CompileErr{}
)

// CtxErrors – ошибки компиляции, которые платформа находит по месту компиляции процедуры и по процедурам модуля
// (CheckConfig 8.3.27 – 30.10):
//   - вызов без объекта функции глобального контекста и «Новый» с типом, которых нет на сервере, в процедуре, которая
//     там компилируется (extNoServerCalls, extNoServerTypes): модуль объекта, набора записей и менеджера (тип без
//     таблицы – не судим: свои методы объекта неизвестны); процедура формы – по директиве (без неё в управляемой форме
//     – как &НаСервере, extFormDirIn; в обычной – не судим); общий модуль – по флагам sides (nil – не знаем) и
//     директиве. Процедура модуля и расширения, экспортная процедура глобального модуля, метод формы и объекта – не
//     функция платформы;
//   - вызов процедуры модуля, у которого позиций аргументов больше её параметров или меньше последнего обязательного
//     (пустая позиция – передана: «Ф(1, )» – два; обязательный параметр пустой позицией пропустить можно: «Ф(, 2)»).
//     Процедура под #Если и имя с несколькими заголовками в модуле – не судим;
//   - процедура в выражении (extProcAsFunc), встроенная функция оператором (extBuiltinFuncs), имя процедуры – метод
//     объекта, формы или функция платформы там, где компилируется процедура (extTakenName) – CheckConfig 31.10;
//   - вызов без объекта функции глобального контекста с числом аргументов, которого 1С не допускает там, где
//     компилируется процедура (extArityErr, cprobe40–41 – 01.11). Своя процедура, метод формы и объекта, экспортная
//     процедура глобального модуля с тем же именем – не функция платформы;
//   - «Новый» с числом аргументов, под которое у типа нет конструктора (extCtorErr, cprobe42–44 – 01.11).
//
// Строки внутри #Если и процедуры, которые разбор не берёт, – без проверки. По строкам; имя – как в коде.
func CtxErrors(ctx *base.ModuleCtx, global *py.Dict[string, string], sides *CommonSides) []CompileErr {
	return extCtxErrs(ctx, global, sides, false)
}

// ThinErrors – то же для тонкого клиента (extNoThinCalls, extNoThinTypes): процедура формы &НаКлиенте, общий модуль с
// флагом клиента – и только вне #Если между процедурами (обёртка «#Если Сервер Или ...» убирает код из клиента). Путь
// это не обрывает: в толстом клиенте такой код работает, и в базах клиентов он бывает (транзакции и запросы в
// &НаКлиенте); отчёт engine check – о новых в черновике (cmd/engine/check_thin.go).
func ThinErrors(ctx *base.ModuleCtx, global *py.Dict[string, string], sides *CommonSides) []CompileErr {
	return extCtxErrs(ctx, global, sides, true)
}

func extCtxErrs(ctx *base.ModuleCtx, global *py.Dict[string, string], sides *CommonSides, thinOnly bool) []CompileErr {
	if ctx == nil {
		return nil
	}
	key := extCtxKey{procs: ctx.Procs, chain: ctx.Chain, kind: ctx.Kind + "." + ctx.Type, global: global, thin: thinOnly}
	if sides != nil {
		key.known, key.sides = true, *sides
	}
	extCtxMu.Lock()
	got, ok := extCtxCache[key]
	extCtxMu.Unlock()
	if ok {
		return got
	}
	type call struct {
		f    *bsl.F
		n    *bsl.N
		proc *bsl.Proc
		line int
	}
	var out []CompileErr
	var calls []call
	params := map[string][]bsl.Param{}
	decl, cond := extProcLines(ctx)
	spec, specOK := extObjSpecOf(ctx)
	heads := extHeads(ctx)
	sidesOf := func(p *bsl.Proc) (server, thin, formDir bool) {
		server, thin = extProcSides(ctx, p, sides, specOK)
		formDir = ctx.Kind == "form" && (extFormDir(p) == "client" || extFormDir(p) == "server")
		return server && !thinOnly, thin && thinOnly, formDir
	}
	// имя процедуры занято платформой: 1С определение не берёт, вызов этого имени – к платформе, не к ней (у вызова
	// своей СтрНайти – только «уже определена», cprobe20)
	taken := map[string]bool{}
	for _, p := range ctx.Procs.Values() {
		if server, thin, formDir := sidesOf(p); !p.InPP && heads[p.Key] <= 1 &&
			extTakenName(p.Key, spec, specOK, server, thin, formDir && !thinOnly) {
			taken[p.Key] = true
			out = append(out, CompileErr{Text: DupProc + " (" + p.Name + ")", Proc: p.Name, Line: p.Line})
		}
	}
	// две разные директивы над процедурой формы: «уже определена» в тонком клиенте, если одна из них клиентская, иначе
	// на сервере (CheckConfig 8.3.27, cprobe57 – 01.11); одинаковые (и &НаКлиенте с &AtClient) – можно
	for _, p := range ctx.Procs.Values() {
		if ctx.Kind == "form" && !p.InPP && !(thinOnly && p.InIf) && extTwoDirs(p, thinOnly) {
			out = append(out, CompileErr{Text: DupProc + " (" + p.Name + ")", Proc: p.Name, Line: p.Line})
		}
	}
	for _, p := range ctx.Procs.Values() {
		if p.InPP || extSkipProc(ctx, p) {
			continue
		}
		server, thin, formDir := sidesOf(p)
		ast, err := extParse(ctx, p)
		if err != nil || ast == nil {
			continue
		}
		params[p.Key] = ast.Params
		noCtx := ctx.Kind == "form" && !thinOnly && extFormDir(p) == "noctx"
		lines := strings.Split(p.Text, "\n")
		stmt := map[*bsl.F]bool{} // вызовы-операторы («Ф();»); остальные вызовы – в выражении
		extStmtCalls(ast.Body, stmt)
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) {
			if cond[line] {
				return
			}
			switch t := x.(type) {
			case *bsl.F:
				n, ok := t.Fn.(*bsl.N)
				if !ok {
					return
				}
				if !thinOnly {
					calls = append(calls, call{t, n, p, line})
				}
				if stmt[t] && !thinOnly && extBuiltinFuncs[n.Key] && !ctx.Has(n.Key, false) {
					out = append(out, CompileErr{Text: BuiltinStmt + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
				}
				if !stmt[t] && !taken[n.Key] && extProcAsFunc(ctx, p, n.Key, heads, decl, global, spec, specOK, server,
					thin, formDir && !thinOnly, !thinOnly) {
					out = append(out, CompileErr{Text: ProcAsFunc + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
				}
				if (server && extNoServerCalls[n.Key] || thin && extNoThinCalls[n.Key]) && !decl[n.Key] &&
					!extOwnCall(ctx, n.Key, global, spec) {
					out = append(out, CompileErr{Text: NotDefined + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
				}
				// метод формы (Закрыть, РеквизитФормыВЗначение) процедуре без контекста не виден
				if noCtx && (base.FormMethods[n.Key] || extFormCalls[n.Key]) && !ctx.Has(n.Key, false) && !decl[n.Key] &&
					!extPlatformCalls[n.Key] && !global.Has(n.Key) {
					out = append(out, CompileErr{Text: NotDefined + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
				}
			case *bsl.New:
				if server && extNoServerTypes[t.Type] || thin && extNoThinTypes[t.Type] {
					name := t.Type
					if i := line - p.Line; i >= 0 && i < len(lines) {
						name = extWordOf(lines[i], t.Type)
					}
					out = append(out, CompileErr{Text: NotType + " (" + name + ")", Proc: p.Name, Line: line})
				}
				if srv, thn := extProcSides(ctx, p, sides, specOK); !thinOnly && extCtorErr(t.Type, len(t.Args), srv, thn) {
					out = append(out, CompileErr{Text: NoCtor, Proc: p.Name, Line: line})
				}
			}
		})
	}
	for _, c := range calls {
		ps, ok := params[c.n.Key]
		if !ok && !decl[c.n.Key] && !taken[c.n.Key] && !extOwnCall(ctx, c.n.Key, global, spec) {
			server, thin := extProcSides(ctx, c.proc, sides, specOK)
			if t := extArityErr(c.n.Key, extNameOf(c.n), c.f.Args, server, thin); t != "" {
				out = append(out, CompileErr{Text: t, Proc: c.proc.Name, Line: c.line})
			}
		}
		if !ok || heads[c.n.Key] > 1 || taken[c.n.Key] {
			continue
		}
		if q, _ := ctx.Procs.Get(c.n.Key); ctx.Kind == "form" && !extFormSees(ctx, c.proc, q) &&
			!extGlobalCall(c.n.Key, global) {
			out = append(out, CompileErr{Text: NotDefined + " (" + extNameOf(c.n) + ")", Proc: c.proc.Name, Line: c.line})
			continue
		}
		req := 0
		for i, a := range ps {
			if a.Default == nil {
				req = i + 1
			}
		}
		switch {
		case len(c.f.Args) > len(ps):
			out = append(out, CompileErr{Text: TooMany + " (" + extNameOf(c.n) + ")", Proc: c.proc.Name, Line: c.line})
		case len(c.f.Args) < req:
			out = append(out, CompileErr{Text: NotEnough + " (" + extNameOf(c.n) + ")", Proc: c.proc.Name, Line: c.line})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extCtxMu.Lock()
	if len(extCtxCache) > 20000 {
		extCtxCache = map[extCtxKey][]CompileErr{}
	}
	extCtxCache[key] = out
	extCtxMu.Unlock()
	return out
}

// extProcSides – компилирует ли платформа процедуру p модуля ctx на сервере и в тонком клиенте (CtxErrors). В общем
// модуле и модуле объекта директива над процедурой сужает место (у типовых УХ – &НаКлиенте в клиент-серверном модуле).
// Модуль сеанса, сервиса, внешнего соединения – сервер, управляемого приложения – клиент, команды – по директиве
// (CheckConfig 8.3.27, cprobe61–62 – 01.11).
func extProcSides(ctx *base.ModuleCtx, p *bsl.Proc, sides *CommonSides, specOK bool) (server, thin bool) {
	ds, dt, dir := extDirSides(p)
	switch {
	case extObjModule(ctx): // &НаКлиенте над процедурой модуля объекта – у обработок для обоих приложений
		return specOK && (ds || !dir), false
	case ctx.Kind == "common" && sides != nil:
		return sides.Server && (ds || !dir), sides.Thin && (dt || !dir) && !p.InIf
	case ctx.Kind == "form":
		return ds || !dir && extManaged(ctx), dt && !p.InIf
	case ctx.Kind == "session" || ctx.Kind == "service" || ctx.Kind == "external": // сеанса, HTTP- и веб-сервиса,
		// внешнего соединения – сервер (cprobe61 С01–С15, cprobe62)
		return true, false
	case ctx.Kind == "application": // модуль управляемого приложения – клиент (cprobe61 П01–П15)
		return false, !p.InIf
	case ctx.Kind == "command": // модуль команды: без директивы – сервер (cprobe61 К0), без контекста – нигде
		return !extSkipProc(ctx, p) && (ds || !dir), dt && !p.InIf
	}
	return false, false
}

// extPlainModule – модуль без своих имён (реквизитов объекта и формы): общий, команды, сеанса, управляемого
// приложения, HTTP- и веб-сервиса, внешнего соединения – что ему видно, знаем без них.
func extPlainModule(ctx *base.ModuleCtx) bool {
	switch ctx.Kind {
	case "common", "command", "session", "application", "service", "external":
		return true
	}
	return false
}

// extSkipProc – процедуру p модуля ctx CheckConfig не проверяет: &НаСервереБезКонтекста в модуле команды – ни одной
// ошибки, ни чтения неизвестного имени, ни вызова (cprobe61 КБ01–КБ15, 61d – 01.11).
func extSkipProc(ctx *base.ModuleCtx, p *bsl.Proc) bool {
	return ctx.Kind == "command" && extFormDir(p) == "noctx"
}

// extDirSides – директива компиляции над процедурой: на сервере, в клиенте; dir false – директивы нет.
func extDirSides(p *bsl.Proc) (server, thin, dir bool) {
	for _, a := range p.Dirs() {
		switch a.Key {
		case "наклиенте", "atclient":
			return false, true, true
		case "насервере", "atserver", "насерверебезконтекста", "atservernocontext":
			return true, false, true
		case "наклиентенасерверебезконтекста", "atclientatservernocontext", "наклиентенасервере", "atclientatserver":
			return true, true, true
		}
	}
	return false, false, false
}

// extFormDirIn – extFormDir процедуры p модуля формы ctx; без директивы в управляемой форме (extManaged) – "server":
// 1С компилирует её как &НаСервере (CheckConfig 8.3.27, cprobe57 Б01–Б09 – 01.11: клиентские функции и ПараметрЗапуска –
// ошибка, контекст формы и серверные функции – можно, процедуру &НаКлиенте не видит).
func extFormDirIn(ctx *base.ModuleCtx, p *bsl.Proc) string {
	if d := extFormDir(p); d != "" || !extManaged(ctx) {
		return d
	}
	return "server"
}

// extManaged – модуль формы ctx – управляемой: директива есть хоть над одной его процедурой (у обычной формы директив
// нет, процедура без директивы там – клиент). Без единой директивы – не знаем (false).
func extManaged(ctx *base.ModuleCtx) bool {
	if ctx.Kind != "form" {
		return false
	}
	for _, p := range ctx.Procs.Values() {
		for _, a := range p.Dirs() {
			if extDirKinds[a.Key] != "" {
				return true
			}
		}
	}
	return false
}

// extTwoDirs – над процедурой две разные директивы компиляции, и 1С говорит об этом в тонком клиенте (thin: одна из
// них клиентская) или на сервере (обе серверные).
func extTwoDirs(p *bsl.Proc, thin bool) bool {
	seen := map[string]bool{}
	client := false
	for _, a := range p.Dirs() {
		d := extDirKinds[a.Key]
		if d == "" {
			continue
		}
		seen[d] = true
		client = client || d != "server" && d != "noctx"
	}
	return len(seen) > 1 && client == thin
}

// extDirKinds – директива компиляции (русская и английская) → вид.
var extDirKinds = map[string]string{"наклиенте": "client", "atclient": "client", "насервере": "server",
	"atserver": "server", "насерверебезконтекста": "noctx", "atservernocontext": "noctx",
	"наклиентенасерверебезконтекста": "clientnoctx", "atclientatservernocontext": "clientnoctx",
	"наклиентенасервере": "clientserver", "atclientatserver": "clientserver"}

// extFormDir – директива процедуры модуля формы: "client" (&НаКлиенте), "server" (&НаСервере), "noctx"
// (&НаСервереБезКонтекста, &НаКлиентеНаСервереБезКонтекста – без контекста формы и на клиенте), "" – без директивы.
func extFormDir(p *bsl.Proc) string {
	for _, a := range p.Dirs() {
		switch a.Key {
		case "наклиенте", "atclient":
			return "client"
		case "насервере", "atserver":
			return "server"
		case "насерверебезконтекста", "atservernocontext", "наклиентенасерверебезконтекста", "atclientatservernocontext":
			return "noctx"
		}
	}
	return ""
}

// extFormSees – видит ли процедура формы caller процедуру callee того же модуля ctx (CheckConfig 8.3.27, 30.10): без
// контекста – только процедуры без контекста; &НаСервере (и без директивы в управляемой форме – extFormDirIn) – всё,
// кроме &НаКлиенте; &НаКлиенте – всё. Вызывающая без директивы в обычной форме – не судим.
func extFormSees(ctx *base.ModuleCtx, caller, callee *bsl.Proc) bool {
	if callee == nil || callee.InPP {
		return true
	}
	switch to := extFormDir(callee); extFormDirIn(ctx, caller) {
	case "noctx":
		return to == "noctx"
	case "server":
		return to != "client"
	}
	return true
}

// extGlobalCall – имя – функция платформы или экспортная процедура глобального модуля: одноимённая процедура формы,
// которую вызывающая не видит, – не ошибка (какую возьмёт платформа, не проверяли).
func extGlobalCall(key string, global *py.Dict[string, string]) bool {
	if extPlatformCalls[key] || base.Pure[key] || base.Noop[key] || base.Idle[key] {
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
	return false
}

// extOwnCall – имя вызова без объекта – не функция платформы: процедура модуля или расширения, экспортная процедура
// глобального модуля, метод формы или своего объекта.
func extOwnCall(ctx *base.ModuleCtx, key string, global *py.Dict[string, string], spec extObjSpec) bool {
	if ctx.Has(key, false) || spec.calls[key] {
		return true
	}
	if global != nil {
		if g, _ := global.Get(key); g != "" {
			return true
		}
	}
	return ctx.Kind == "form" && (base.FormMethods[key] || extFormCalls[key])
}

// extTakenName – имя процедуры модуля уже занято (CheckConfig 8.3.27, пробы cprobe15–22): метод своего объекта или
// менеджера (модуль объекта, набора записей, менеджера на сервере), метод формы (процедура формы с директивой – form),
// функция платформы там, где 1С процедуру компилирует (server, thin). Имя встроенной функции – «Ожидается имя» (DeclErrors).
func extTakenName(key string, spec extObjSpec, specOK, server, thin, form bool) bool {
	switch {
	case extBuiltinFuncs[key]:
		return false
	case server && specOK && spec.calls[key], form && extFormTaken[key]:
		return true
	}
	return server && (extNamesBoth[key] || extNamesServer[key]) || thin && (extNamesBoth[key] || extNamesThin[key])
}

// extProcAsFunc – вызов key без объекта в выражении зовёт процедуру (CheckConfig 8.3.27, пробы cprobe19–21): процедуру
// модуля (и Асинх; имя с несколькими заголовками, процедура под #Если и в форме та, которой вызывающая caller не видит,
// – не судим), процедуру своего объекта на сервере (extObjProcs), формы (extFormProcs; form – у caller директива) и
// глобального контекста там, где caller компилируется (server, thin). Через объект (ЭтотОбъект.Ф(), Модуль.Ф()) 1С не
// судит. all – судить процедуры модуля, объекта и формы (проход не только тонкого клиента).
func extProcAsFunc(ctx *base.ModuleCtx, caller *bsl.Proc, key string, heads map[string]int, decl map[string]bool,
	global *py.Dict[string, string], spec extObjSpec, specOK, server, thin, form, all bool) bool {
	if q, ok := ctx.Procs.Get(key); ok {
		return all && !q.InPP && heads[key] <= 1 && extIsProc(q) && (ctx.Kind != "form" || extFormSees(ctx, caller, q))
	}
	if decl[key] || ctx.Has(key, false) {
		return false
	}
	if global != nil {
		if g, _ := global.Get(key); g != "" {
			return false
		}
	}
	if all && (server && specOK && spec.calls[key] && extObjProcs[key] || form && extFormProcs[key]) {
		return true
	}
	return server && extProcsServer[key] || thin && extProcsThin[key]
}

// extIsProc – заголовок процедуры – «Процедура» (первое из слов Процедура, Функция в его строке: аннотация бывает на
// той же строке).
func extIsProc(p *bsl.Proc) bool {
	head, _, _ := strings.Cut(p.Text, "\n")
	for _, w := range strings.FieldsFunc(py.Lower(head), func(r rune) bool { return !py.IsWord(r) }) {
		switch w {
		case "процедура", "procedure":
			return true
		case "функция", "function":
			return false
		}
	}
	return false
}

// extStmtCalls – вызовы-операторы блока и вложенных блоков («Ф();») в set.
func extStmtCalls(b bsl.Block, set map[*bsl.F]bool) {
	for _, s := range b {
		switch t := s.(type) {
		case *bsl.Call:
			if f, ok := t.X.(*bsl.F); ok {
				set[f] = true
			}
		case *bsl.If:
			for _, br := range t.Branches {
				extStmtCalls(br.Body, set)
			}
			extStmtCalls(t.Else, set)
		case *bsl.Each:
			extStmtCalls(t.Body, set)
		case *bsl.For:
			extStmtCalls(t.Body, set)
		case *bsl.While:
			extStmtCalls(t.Body, set)
		case *bsl.Try:
			extStmtCalls(t.Body, set)
			extStmtCalls(t.Except, set)
		}
	}
}

// extHeads – сколько раз имя (нижний регистр) стоит в заголовках процедур текстов модуля: одноимённые процедуры в
// ветках #Если – у вызова неизвестно, какая.
func extHeads(ctx *base.ModuleCtx) map[string]int {
	out := map[string]int{}
	for _, t := range ctx.Texts {
		for _, line := range strings.Split(t.Text, "\n") {
			low := py.Lower(strings.TrimLeftFunc(line, py.IsSpace))
			if rest, ok := strings.CutPrefix(low, "асинх"); ok {
				low = strings.TrimLeftFunc(rest, py.IsSpace)
			} else if rest, ok := strings.CutPrefix(low, "async"); ok {
				low = strings.TrimLeftFunc(rest, py.IsSpace)
			}
			for _, w := range []string{"процедура", "функция", "procedure", "function"} {
				rest, ok := strings.CutPrefix(low, w)
				if !ok || rest == "" || !py.IsSpace([]rune(rest)[0]) {
					continue
				}
				rest = strings.TrimLeftFunc(rest, py.IsSpace)
				if j := strings.IndexFunc(rest, func(r rune) bool { return !py.IsWord(r) }); j > 0 {
					out[rest[:j]]++
				}
			}
		}
	}
	return out
}

// extNameOf – имя вызова, как в коде.
func extNameOf(n *bsl.N) string {
	if n.Name == "" {
		return n.Key
	}
	return n.Name
}
