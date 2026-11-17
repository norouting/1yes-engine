// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"cmp"
	"sort"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// NotVar – ошибка компиляции модуля у платформы: имя без объекта читается, а такой переменной нет.
const NotVar = "Переменная не определена"

// VarScope – что видно модулю из конфигурации: общие модули (имя в нижнем регистре → Имя) и экспортные переменные
// модулей приложения (глобальные в клиентском коде); Sides – флаги общего модуля по имени (nil – не знаем: сторону
// модуля не судим), Global – экспортные процедуры глобальных модулей (имя → модуль), – для SideVarErrors.
type VarScope struct {
	Common *py.Dict[string, string]
	App    map[string]bool
	Sides  func(name string) *CommonSides
	Global *py.Dict[string, string]
}

// extCommonOff – общий модуль name (имя модуля) есть в конфигурации, но не там, где компилируется процедура
// (CheckConfig 8.3.27, cprobe79 – 01.11): сервер видит модуль с флагом Server, тонкий клиент – с
// ClientManagedApplication или Server и ServerCall. Внешнее соединение (Server или ExternalConnection) не судим. byName –
// имя модуля в коде: имени глобального модуля нет нигде, и на его стороне («ГлобМодуль.Ф()», «А = ГлобМодуль» – cprobe79c;
// имя платформы с тем же именем – её: «Отчеты» у клиента – менеджер отчётов, это судит вызывающий).
func extCommonOff(scope *VarScope, name string, thin, byName bool) bool {
	if scope == nil || scope.Sides == nil || name == "" {
		return false
	}
	s := scope.Sides(name)
	return s != nil && (byName && s.Global || !thin && !s.Server || thin && !s.Thin && !(s.Server && s.Call))
}

// extNameAt – имя в строке процедуры: повтор неопределённого имени 1С сообщает в каждом месте, и дважды в одной строке
// (CheckConfig 8.3.27, cprobe81 – 01.11); отчёт – о строке, второе место в ней ничего не добавит.
type extNameAt struct {
	key  string
	line int
}

// Names – имена объекта модуля (в нижнем регистре): реквизиты формы, реквизиты и табличные части объекта.
type Names interface{ Has(key string) bool }

// extVarsKey – модуль, что видно ему из конфигурации и имена его объекта (nil – общий модуль).
type extVarsKey struct {
	procs *py.Dict[string, *bsl.Proc]
	chain *py.Dict[string, []*base.Layer]
	kind  string
	scope *VarScope
	own   Names
}

var (
	extVarsMu    sync.Mutex
	extVarsCache = map[extVarsKey][]UndefCall{}
)

// UndefinedVars – имена без объекта, которые читает модуль формы (texts – его тексты, own – реквизиты формы), общий
// модуль, модуль команды, сеанса, управляемого приложения, сервиса, внешнего соединения (extPlainModule) или
// модуль объекта, набора записей, менеджера (own – ObjNames), а платформа их не знает: не параметр и не
// переменная процедуры (присваивание имени, переменная цикла, Перем), не переменная модуля, не реквизит и не свойство
// формы (объекта), не общий модуль, не свойство глобального контекста и не системное перечисление, не экспортная
// переменная модуля приложения. Присваивание делает имя переменной своей процедуры, и только со своей строки: чтение выше
// первого присваивания (переменной цикла, Перем) – тоже ошибка (проба 108 – 03.11: «Если ЗначениеЗаполнено(Х) Тогда
// Х = ...», условие Пока, тело цикла выше присваивания; «Х = Х + 1», ниже в другой ветви – можно; порядок – по тексту,
// не по исполнению), в другой процедуре того же имени нет – типичная ошибка правки (реквизит, добавленный
// ИзменитьРеквизиты, кодом читают как переменную). Имя перед точкой – так
// же (cprobe58: выдуманный общий модуль, «Объект.Наименование» в модуле объекта). Модуль с таким чтением платформа не
// компилирует. Чтения внутри #Если и процедуры, которые разбор не берёт, – без проверки.
// scope nil – что видно из конфигурации, неизвестно: без проверки.
func UndefinedVars(ctx *base.ModuleCtx, texts []base.ModuleText, scope *VarScope, own Names) []UndefCall {
	if ctx == nil || scope == nil || !extPlainModule(ctx) && own == nil {
		return nil
	}
	if ctx.Kind != "form" && !extPlainModule(ctx) {
		if _, ok := extObjSpecOf(ctx); !ok {
			return nil
		}
	}
	key := extVarsKey{ctx.Procs, ctx.Chain, ctx.Kind + "." + ctx.Type, scope, own}
	extVarsMu.Lock()
	got, ok := extVarsCache[key]
	extVarsMu.Unlock()
	if ok {
		return got
	}
	var out []UndefCall
	_, cond := extProcLines(ctx)
	mvars := extModuleVars(texts, false)
	type parsed struct {
		p   *bsl.Proc
		ast *bsl.ProcAST
	}
	var procs []parsed
	for _, p := range ctx.Procs.Values() {
		if p.InPP || extSkipProc(ctx, p) {
			continue
		}
		ast, err := extParse(ctx, p)
		if err != nil || ast == nil {
			continue
		}
		procs = append(procs, parsed{p, ast})
	}
	ext, _ := own.(*ExtNames)
	for _, pa := range procs {
		p, ast := pa.p, pa.ast
		noCtx := ctx.Kind == "form" && extFormDir(p) == "noctx"
		var hidden map[string]bool // реквизиты основного объекта, которых расширение процедуры не заимствовало
		if ext != nil {
			hidden = ext.Hidden[p.Origin]
		}
		// &ИзменениеИКонтроль: текст основного метода их читает (проба 111 S1 – 03.11), судим только строки #Вставка
		change, inserts := hidden != nil && extChangeHook(p), map[int]bool(nil)
		if change {
			inserts = ext.Inserts[p.Origin]
		}
		local := map[string]int{} // имя → строка, с которой оно переменная процедуры (параметр – с начала)
		extFirstDecl(ast.Body, local)
		for _, a := range ast.Params {
			local[a.Key] = 0
		}
		seen := map[extNameAt]bool{} // 1С сообщает каждое место имени (cprobe81), мы – по строке
		// имя перед точкой – так же, как без точки (cprobe58 – 01.11: «НетТакогоИмени.Свойство», «Объект.Наименование»
		// в модуле объекта, «ЭтотОбъект.Х» в менеджере – «Переменная не определена»); общий модуль и системное
		// перечисление – в extKnownVar
		extWalkNames(ast.Body, func(n *bsl.N, line int) {
			// Выполнить – оператор: в выражении у 1С – синтаксис («Ожидается выражение», extExprErr), не переменная
			at := extNameAt{n.Key, line}
			if from, ok := local[n.Key]; ok && line >= from || mvars[n.Key] || seen[at] || cond[line] ||
				n.Key == "выполнить" || n.Key == "execute" {
				return
			}
			hid := hidden[n.Key] && (!change || inserts[line])
			if !hid && extKnownVar(ctx, n.Key, scope, own, noCtx) {
				return
			}
			seen[at] = true
			name := n.Name
			if name == "" {
				name = n.Key
			}
			_, late := local[n.Key]
			out = append(out, UndefCall{Name: name, Proc: p.Name, Line: line, Borrow: hid, Late: late})
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extVarsMu.Lock()
	if len(extVarsCache) > 20000 {
		extVarsCache = map[extVarsKey][]UndefCall{}
	}
	extVarsCache[key] = out
	extVarsMu.Unlock()
	return out
}

type extSideKey struct {
	procs *py.Dict[string, *bsl.Proc]
	chain *py.Dict[string, []*base.Layer]
	kind  string
	scope *VarScope
	own   Names
	known bool
	sides CommonSides
	thin  bool
}

var (
	extSideMu    sync.Mutex
	extSideCache = map[extSideKey][]CompileErr{}
)

// SideVarErrors – чтение без объекта глобального имени, которого нет на сервере (extNoServerNames: ПараметрЗапуска,
// КодВозвратаДиалога, имена толстого клиента и мобильного приложения – РабочаяДата, ГлавныйИнтерфейс ...), в процедуре,
// которая там компилируется, – «Переменная не определена» (CheckConfig 8.3.27, cprobe52–56 – 01.11). Место компиляции –
// как у CtxErrors (extProcSides). Имя перед точкой – тоже («Метаданные.Справочники»). Своё имя – не глобальное:
// параметр и переменная процедуры, переменная модуля (texts), реквизит формы (процедуре без контекста не виден) и имя
// объекта (own), общий модуль (scope). Переменная модуля формы – только там, где она видна по директиве (cprobe57): Перем
// &НаКлиенте – клиентским процедурам, &НаСервере и без директивы – серверным с контекстом, процедурам без контекста
// (&НаСервереБезКонтекста, &НаКлиентеНаСервереБезКонтекста – и на клиенте) – ни одна; чтение чужой – «Переменная не
// определена». ЭтотОбъект общего модуля – только в клиенте (cprobe58). Общий модуль, которого там нет (extCommonOff:
// клиентский на сервере, серверный без вызова сервера в клиенте; глобальный – нигде), – «Переменная не определена
// (Модуль)», вызов без объекта экспортной процедуры такого глобального модуля – «Процедура или функция с указанным
// именем не определена» (своя процедура с тем же именем – своя; cprobe79). Чтения внутри #Если и процедуры, которые
// разбор не берёт, – без проверки; у формы и объекта own nil – без проверки.
func SideVarErrors(ctx *base.ModuleCtx, texts []base.ModuleText, scope *VarScope, own Names,
	sides *CommonSides) []CompileErr {
	return extSideVars(ctx, texts, scope, own, sides, false)
}

// ThinVarErrors – то же для тонкого клиента (extNoThinNames: Справочники, Метаданные, УровеньЖурналаРегистрации ...):
// процедура формы &НаКлиенте, общий модуль с флагом клиента вне #Если между процедурами (как ThinErrors).
func ThinVarErrors(ctx *base.ModuleCtx, texts []base.ModuleText, scope *VarScope, own Names,
	sides *CommonSides) []CompileErr {
	return extSideVars(ctx, texts, scope, own, sides, true)
}

func extSideVars(ctx *base.ModuleCtx, texts []base.ModuleText, scope *VarScope, own Names, sides *CommonSides,
	thinOnly bool) []CompileErr {
	if ctx == nil || !extPlainModule(ctx) && own == nil {
		return nil
	}
	key := extSideKey{procs: ctx.Procs, chain: ctx.Chain, kind: ctx.Kind + "." + ctx.Type, scope: scope, own: own,
		thin: thinOnly}
	if sides != nil {
		key.known, key.sides = true, *sides
	}
	extSideMu.Lock()
	got, ok := extSideCache[key]
	extSideMu.Unlock()
	if ok {
		return got
	}
	var out []CompileErr
	_, cond := extProcLines(ctx)
	_, specOK := extObjSpecOf(ctx)
	mvars := extModuleVars(texts, false)
	// Перем модуля формы вне #Если → где видна: client, server (и без директивы), both (одно имя под обеими)
	var fvars map[string]string
	if ctx.Kind == "form" {
		fvars = map[string]string{}
		for _, v := range extDeclOf(ctx, sides).vars {
			d := cmp.Or(extDirKinds[v.dir], "server")
			if !v.plain || d != "client" && d != "server" {
				continue
			}
			if was, ok := fvars[v.key]; ok && was != d {
				d = "both"
			}
			fvars[v.key] = d
		}
	}
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		server, thin := extProcSides(ctx, p, sides, specOK)
		on, names := server, extNoServerNames
		if thinOnly {
			on, names = thin, extNoThinNames
		}
		if !on {
			continue
		}
		ast, err := extParse(ctx, p)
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
		// каждое место – по строке (cprobe81)
		seen := map[extNameAt]bool{}
		mine := own != nil && !(ctx.Kind == "form" && extFormDir(p) == "noctx") // без контекста реквизитов формы не видно
		dir := extFormDirIn(ctx, p)
		extWalkNames(ast.Body, func(n *bsl.N, line int) {
			at := extNameAt{n.Key, line}
			if local[n.Key] || seen[at] || cond[line] {
				return
			}
			d, mod := fvars[n.Key]
			// ЭтотОбъект общего модуля и модуля команды на сервере нет, в клиенте – сам модуль (cprobe58, cprobe61)
			foreign := mod && (dir == "noctx" || dir == "client" && d == "server" || dir == "server" && d == "client") ||
				(ctx.Kind == "common" || ctx.Kind == "command") && !thinOnly &&
					(n.Key == "этотобъект" || n.Key == "thisobject")
			var cname string
			common := scope != nil && scope.Common != nil && scope.Common.Has(n.Key)
			if common {
				cname, _ = scope.Common.Get(n.Key)
			}
			if common && !mod && !extPlatformNames[n.Key] && !extPlatformMore[n.Key] && !extEngineNames()[n.Key] &&
				extCommonOff(scope, cname, thinOnly, true) { // cprobe79, cprobe79c
				if mvars[n.Key] || ctx.Vars.Has(n.Key) || mine && own.Has(n.Key) {
					return
				}
				foreign = true
			}
			if !foreign && (!names[n.Key] || mvars[n.Key] || ctx.Vars.Has(n.Key) || mine && own.Has(n.Key) || common) {
				return
			}
			seen[at] = true
			out = append(out, CompileErr{Text: NotVar + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
		})
		if scope == nil || scope.Global == nil {
			continue
		}
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) { // процедура глобального модуля не на своей стороне
			f, ok := x.(*bsl.F)
			if !ok {
				return
			}
			n, ok := f.Fn.(*bsl.N)
			if !ok || cond[line] || seen[extNameAt{"()" + n.Key, line}] || ctx.Has(n.Key, false) {
				return
			}
			if g, _ := scope.Global.Get(n.Key); extCommonOff(scope, g, thinOnly, false) {
				seen[extNameAt{"()" + n.Key, line}] = true
				out = append(out, CompileErr{Text: NotDefined + " (" + extNameOf(n) + ")", Proc: p.Name, Line: line})
			}
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extSideMu.Lock()
	if len(extSideCache) > 20000 {
		extSideCache = map[extSideKey][]CompileErr{}
	}
	extSideCache[key] = out
	extSideMu.Unlock()
	return out
}

// ExportVars – экспортные переменные модуля в текстах texts (нижний регистр): свойства объекта снаружи (engine check).
func ExportVars(texts []base.ModuleText) map[string]bool { return extModuleVars(texts, true) }

// extModuleVars – имена Перем в текстах модуля (export – только с «Экспорт»), и в объявлении на несколько строк
// (ctx.Vars – как у Python: только объявление в одну строку).
func extModuleVars(texts []base.ModuleText, export bool) map[string]bool {
	out := map[string]bool{}
	for _, t := range texts {
		in := false
		for _, line := range strings.Split(t.Text, "\n") {
			if i := strings.Index(line, "//"); i >= 0 {
				line = line[:i]
			}
			l := strings.TrimLeftFunc(line, py.IsSpace)
			if !in {
				if strings.HasPrefix(l, "&") { // &НаКлиенте Перем ...
					if i := strings.IndexFunc(l, py.IsSpace); i > 0 {
						l = strings.TrimLeftFunc(l[i:], py.IsSpace)
					}
				}
				low := py.Lower(l)
				for _, w := range []string{"перем", "var"} {
					if rest, ok := strings.CutPrefix(low, w); ok && (rest == "" || py.IsSpace([]rune(rest)[0])) {
						in, l = true, string([]rune(l)[len([]rune(w)):])
						break
					}
				}
				if !in {
					continue
				}
			}
			body, _, done := strings.Cut(l, ";")
			for _, n := range strings.Split(body, ",") {
				f := strings.Fields(n)
				if len(f) > 0 && (!export || len(f) > 1 && (py.Lower(f[1]) == "экспорт" || py.Lower(f[1]) == "export")) {
					out[py.Lower(f[0])] = true
				}
			}
			in = !done
		}
	}
	return out
}

// extKnownVar – имя видно из модуля как значение: переменная модуля, общий модуль, имя глобального контекста,
// ЭтотОбъект (в общем модуле – сам модуль: ОписаниеОповещения); в модуле формы – реквизит формы и её свойство; в модуле
// объекта, набора записей, менеджера – имя объекта (own) и свойство его вида.
func extKnownVar(ctx *base.ModuleCtx, key string, scope *VarScope, own Names, noCtx bool) bool {
	if ctx.Vars.Has(key) || extPlatformNames[key] || extPlatformMore[key] || extEngineNames()[key] || scope.App[key] ||
		scope.Common != nil && scope.Common.Has(key) {
		return true
	}
	switch {
	case noCtx: // процедура формы без контекста: ни реквизитов, ни свойств формы (CheckConfig 8.3.27, 30.10)
		return false
	case key == "этотобъект" || key == "thisobject": // у менеджера, модулей сеанса, приложения, сервиса, внешнего
		// соединения нет (cprobe58, cprobe61–62); у общего модуля и команды – только в клиенте (extSideVars)
		return ctx.Kind != "manager" && (!extPlainModule(ctx) || ctx.Kind == "common" || ctx.Kind == "command")
	case ctx.Kind == "form":
		return own.Has(key) || extFormProps[key]
	case extObjModule(ctx):
		s, _ := extObjSpecOf(ctx)
		return own.Has(key) || s.props[key]
	}
	return false
}

// extEngineNames – глобальные имена, которые исполнитель знает сам (менеджеры объектов, хранилища настроек,
// перечисления элементов формы): синтакс-помощник у них тот же, список – на случай, если выгрузке чего-то не хватает.
var extEngineNames = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for names := range base.Managers.All() {
		for _, n := range splitNames(names) {
			out[n] = true
		}
	}
	for n := range base.Stores.All() {
		out[n] = true
	}
	for _, names := range base.FormEnums {
		for _, n := range splitNames(names) {
			out[n] = true
		}
	}
	return out
})

// extChangeHook – процедура расширения с &ИзменениеИКонтроль.
func extChangeHook(p *bsl.Proc) bool {
	for _, a := range p.Annots {
		if h, _ := base.Hooks.Get(a.Key); h == "change" {
			return true
		}
	}
	return false
}

// extFirstDecl – переменные процедуры (bsl.Locals) со строкой первого объявления в тексте: присваивание имени,
// переменная цикла Для и Для Каждого, Перем.
func extFirstDecl(b bsl.Block, out map[string]int) {
	decl := func(n string, line int) {
		if was, ok := out[n]; !ok || line < was {
			out[n] = line
		}
	}
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.Set:
			if n, ok := x.Target.(*bsl.N); ok {
				decl(n.Key, x.At)
			}
		case *bsl.Each:
			decl(x.Var, x.At)
			extFirstDecl(x.Body, out)
		case *bsl.For:
			decl(x.Var, x.At)
			extFirstDecl(x.Body, out)
		case *bsl.Var:
			for _, n := range x.Names {
				decl(n, x.At)
			}
		case *bsl.If:
			for _, br := range x.Branches {
				extFirstDecl(br.Body, out)
			}
			extFirstDecl(x.Else, out)
		case *bsl.While:
			extFirstDecl(x.Body, out)
		case *bsl.Try:
			extFirstDecl(x.Body, out)
			extFirstDecl(x.Except, out)
		}
	}
}

// extWalkNames – имена (N), которые читают операторы и выражения блока, со строкой оператора: не цель присваивания,
// не вызываемое имя (вызов проверяет UndefinedCalls); имя перед точкой – тоже («Метаданные.Справочники»).
func extWalkNames(b bsl.Block, f func(n *bsl.N, line int)) {
	for _, s := range b {
		line := s.Line()
		x := func(e bsl.Expr) { extNamesExpr(e, line, f) }
		switch t := s.(type) {
		case *bsl.Set:
			if _, ok := t.Target.(*bsl.N); !ok {
				if r := extSetRoot(t.Target); r != nil {
					f(r, line) // «Имя.Свойство = ...»: свойств общего модуля и перечисления не присваивают
				}
				x(t.Target)
			}
			x(t.Value)
		case *bsl.Call:
			x(t.X)
		case *bsl.If:
			for _, br := range t.Branches {
				extNamesExpr(br.Cond, br.At, f) // условие ИначеЕсли – со своей строки: имя, присвоенное в ветви выше
				extWalkNames(br.Body, f)
			}
			extWalkNames(t.Else, f)
		case *bsl.Each:
			x(t.Coll)
			extWalkNames(t.Body, f)
		case *bsl.For:
			x(t.From)
			x(t.To)
			extWalkNames(t.Body, f)
		case *bsl.While:
			x(t.Cond)
			extWalkNames(t.Body, f)
		case *bsl.Try:
			extWalkNames(t.Body, f)
			extWalkNames(t.Except, f)
		case *bsl.Ret:
			x(t.X)
		case *bsl.Raise:
			x(t.X)
		}
	}
}

// extSetRoot – имя в корне цели присваивания «Имя.Свойство = ...», «Имя[Индекс] = ...»: переменная, реквизит или
// свойство глобального контекста, но не общий модуль и не системное перечисление – у них присваиваемых свойств нет (у
// процедуры, из которой убрали «Поле = Элемент.Поля.Элементы.Добавить()», «Поле.Поле = ...» – ошибка компиляции, даже
// если другие процедуры модуля такой переменной не держат). nil – цель не такая.
func extSetRoot(e bsl.Expr) *bsl.N {
	for {
		switch t := e.(type) {
		case *bsl.M:
			e = t.X
		case *bsl.I:
			e = t.X
		case *bsl.N:
			return t
		default:
			return nil
		}
	}
}

func extNamesExpr(e bsl.Expr, line int, f func(*bsl.N, int)) {
	switch t := e.(type) {
	case *bsl.N:
		f(t, line)
	case *bsl.F:
		if _, ok := t.Fn.(*bsl.N); !ok {
			extNamesExpr(t.Fn, line, f)
		}
		for _, a := range t.Args {
			extNamesExpr(a, line, f)
		}
	case *bsl.M:
		extNamesExpr(t.X, line, f)
	case *bsl.I:
		extNamesExpr(t.X, line, f)
		extNamesExpr(t.Index, line, f)
	case *bsl.New:
		for _, a := range t.Args {
			extNamesExpr(a, line, f)
		}
	case *bsl.NewD:
		for _, a := range t.Args {
			extNamesExpr(a, line, f)
		}
	case *bsl.Cond:
		extNamesExpr(t.If, line, f)
		extNamesExpr(t.Then, line, f)
		extNamesExpr(t.Else, line, f)
	case *bsl.And:
		extNamesExpr(t.A, line, f)
		extNamesExpr(t.B, line, f)
	case *bsl.Or:
		extNamesExpr(t.A, line, f)
		extNamesExpr(t.B, line, f)
	case *bsl.Not:
		extNamesExpr(t.X, line, f)
	case *bsl.Neg:
		extNamesExpr(t.X, line, f)
	case *bsl.Op:
		extNamesExpr(t.A, line, f)
		extNamesExpr(t.B, line, f)
	}
}

// extFormProps – свойства формы клиентского приложения и её расширений (формы объекта, отчёта), которые модуль формы
// читает без «ЭтаФорма.». СоставКоманднойПанелиНаМобильномУстройстве – только здесь: в общем модуле 1С его не знает
// (CheckConfig 8.3.27, cprobe82n – 01.11), типовые читают его в формах ЭДО.
var extFormProps = procWords(`этаформа thisform этотобъект thisobject элементы items параметры parameters команды commands
	условноеоформление conditionalappearance имяформы formname заголовок title автозаголовок autotitle
	толькопросмотр readonly модифицированность modified владелецформы formowner окно window
	уникальныйидентификатор uuid ключназначенияиспользования purposeusekey ключсохраненияположенияокна
	windowoptionskey режимоткрытияокна windowopeningmode закрыватьпривыборе closeonchoice
	закрыватьпризакрытиивладельца closeonownerclose текущийэлемент currentitem навигационнаяссылка url
	автонавигационнаяссылка autourl команднаяпанель commandbar положениекоманднойпанели commandbarlocation
	ширина width высота height масштаб scale вариантмасштаба scalingmode цветфона backcolor цветтекста textcolor
	цветрамки bordercolor шрифт font сохранениеданныхвнастройках savedatainsettings описаниеоповещенияозакрытии
	onclosenotifydescription ключуникальности uniquekey режимвыбора choicemode модальныйрежим используемыйсерверформы
	ключтекущеговарианта currentvariantkey вариантмодифицирован variantmodified пользовательскиенастройкимодифицированы
	usersettingsmodified ключтекущихпользовательскихнастроек currentusersettingskey представлениетекущеговарианта
	currentvariantpresentation представлениетекущихпользовательскихнастроек currentusersettingspresentation
	подчиненныеэлементы childitems составкоманднойпанелинамобильномустройстве mobiledevicecommandbarcontent
	доступность enabled проверятьзаполнениеавтоматически вертикальнаяпрокрутка группировка
	выравниваниеэлементовизаголовков положениезаголовка`) // с доступности – пробы 109, 110 (клиент и сервер)

var (
	extScopeMu    sync.Mutex
	extScopeCache = map[*py.Dict[string, string]]*VarScope{}
)

// AppVars – экспортные переменные модулей приложения (тексты управляемого и обычного, с расширениями).
func AppVars(texts []base.ModuleText) map[string]bool {
	return extModuleVars(texts, true)
}

// extVarScope – что видно модулям прогона из конфигурации: на каталог (коммит) – один раз; модули приложения не
// прочитались – nil (переменные не проверяются).
func (e *Engine) extVarScope() *VarScope {
	extScopeMu.Lock()
	s, ok := extScopeCache[e.Catalog.Common]
	extScopeMu.Unlock()
	if ok {
		return s
	}
	if e.Loader == nil {
		return nil
	}
	var texts []base.ModuleText
	for _, kind := range []string{"application", "ordinaryapplication"} {
		got, ok := e.extLoad(kind)
		if !ok {
			return nil
		}
		texts = append(texts, got...)
	}
	s = &VarScope{Common: e.Catalog.Common, App: AppVars(texts), Global: e.Catalog.Global}
	if e.extFacts != nil && e.extFacts.Common != nil { // кеш живёт дольше прогона: держит функцию фактов, не Engine
		common := e.extFacts.Common
		s.Sides = func(n string) *CommonSides {
			var out *CommonSides
			if base.CatchAny(func() { out = common(n) }) != nil {
				return nil
			}
			return out
		}
	}
	extScopeMu.Lock()
	if len(extScopeCache) > 1000 {
		extScopeCache = map[*py.Dict[string, string]]*VarScope{}
	}
	extScopeCache[e.Catalog.Common] = s
	extScopeMu.Unlock()
	return s
}

// extLoad – тексты модуля приложения; ok=false – загрузчик не прочитал (исключение).
func (e *Engine) extLoad(kind string) (out []base.ModuleText, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = nil, false
		}
	}()
	return e.Loader(kind, "", ""), true
}
