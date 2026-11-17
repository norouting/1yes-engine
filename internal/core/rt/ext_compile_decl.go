// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"bytes"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Тексты платформы (CheckConfig 1С 8.3.27 с /Lru, 31.10).
const (
	DupProc   = "Процедура или функция с указанным именем уже определена"
	DupVar    = "Переменная с указанным именем уже определена"
	VarPlace  = "Объявления переменных должны быть расположены в начале модуля, процедуры или функции"
	RetValue  = "Процедура не может возвращать значение"
	RetNone   = "Ожидается выражение"
	AwaitSync = "Оператор Ждать (Await) может употребляться только в асинхронных процедурах или функциях"
	AsyncDecl = "Недопустимое объявление асинхронной процедуры или функции"
	ProcOnly  = "Данный модуль может содержать только определения процедур и функций"
	// пробы 31.10 (cprobe18)
	BreakOut     = "Оператор Прервать (Break) может употребляться только внутри цикла"
	ContinueOut  = "Оператор Продолжить (Continue) может употребляться только внутри цикла"
	RaiseOut     = "Оператор ВызватьИсключение (Raise) без аргументов может употребляться только при обработке исключения"
	ParamDup     = "Формальный параметр с указанным именем уже определен"
	ParamConst   = "Ожидается константа типа Число, Строка, Дата или Булево"
	LabelDup     = "Метка с указанным именем уже определена"
	LabelNone    = "Метка не определена в процедуре, функции или теле модуля"
	ReturnOut    = "Оператор Возврат (Return) не может употребляться вне процедуры или функции"
	PPIfOpen     = "Ожидается завершение оператора препроцессора Если (If)"
	PPRegionOpen = "Ожидается завершение оператора препроцессора Область (Region)"
	PPRegionLost = "Пропущен оператор препроцессора Область (Region)"
	// пробы 31.10 (cprobe19–22)
	PPIfLost      = "Пропущен оператор препроцессора Если (If)"
	ProcAfterBody = "Определения процедур и функций должны размещаться перед операторами тела модуля"
	LocalExport   = "Локальная переменная не может быть экспортирована"
	NewPrimitive  = "С помощью оператора Новый (New) не могут создаваться значения примитивных типов"
	ProcNameWant  = "Ожидается имя процедуры"
	FuncNameWant  = "Ожидается имя функции"
	BuiltinStmt   = "Встроенная функция может быть использована только в выражении."
	ProcAsFunc    = "Обращение к процедуре как к функции"
	// пробы 31.10 (cprobe24–25)
	GotoInto     = "На метку с указанным именем имеется недопустимый переход"
	BadDate      = "Неправильная константа типа Дата"
	PPWant       = "Ожидается оператор препроцессора"
	PPBad        = "Ошибка в операторе препроцессора"
	PPThenWant   = "Ожидается ключевое слово 'Тогда' ('Then')"
	PPRegionName = "Ожидается имя области"
	AnnMulti     = "Многократное использование аннотации"
	AnnNoAttr    = "Отсутствует атрибут аннотации (value)"
	AnnBadAttr   = "Неизвестный атрибут аннотации (value)"
	AnnNotStr    = "Неверное значение атрибута аннотации (value): Значением атрибута аннотации может быть Строка"
	WantParen    = "Ожидается символ ')'"
	WantEq       = "Ожидается символ '='"
	// пробы 31.10 (cprobe26–27)
	UnknownOp   = "Неопознанный оператор"
	EndProcWant = "Ожидается ключевое слово 'КонецПроцедуры' ('EndProcedure')"
	EndFuncWant = "Ожидается ключевое слово 'КонецФункции' ('EndFunction')"
	ParamName   = "Ожидается имя формального параметра"
	// пробы 31.10 (cprobe28–29)
	LogicalEnd = "Обнаружено логическое завершение исходного текста модуля"
	ProcWant   = "Ожидается определение процедуры/функции"
	EventBad   = "Неправильное описание события"
	HandlerBad = "Неправильное описание обработчика события"
	ExprErr    = "Ошибка в выражении"
	WantComma  = "Ожидается символ ','"
)

// extPPBlocks – строки #Вставка и #Удаление: вид блока и открывает ли его строка.
var extPPBlocks = map[string]struct {
	kind string
	open bool
}{
	"вставка": {"insert", true}, "insert": {"insert", true}, "конецвставки": {"insert", false}, "endinsert": {"insert", false},
	"удаление": {"delete", true}, "delete": {"delete", true}, "конецудаления": {"delete", false},
	"enddelete": {"delete", false},
}

// extPPOf – строка ln – #Вставка или #Удаление (или их конец): вид блока и открывает ли его.
func extPPOf(ln string) (kind string, open, ok bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(strings.TrimPrefix(ln, "\ufeff"), py.IsSpace), "#")
	if !ok {
		return "", false, false
	}
	low := py.Lower(strings.TrimLeft(rest, " \t"))
	if j := strings.IndexFunc(low, func(r rune) bool { return !py.IsWord(r) }); j >= 0 {
		low = low[:j]
	}
	b, ok := extPPBlocks[low]
	return b.kind, b.open, ok
}

// extPPText – тексты платформы о блоке вида: нет завершения (открытие внутри него), нет начала.
var extPPText = map[string][2]string{
	"insert": {"Ожидается оператор препроцессора КонецВставки (EndInsert)", "Пропущен оператор препроцессора Вставка (Insert)"},
	"delete": {"Ожидается оператор препроцессора КонецУдаления (EndDelete)", "Пропущен оператор препроцессора Удаление (Delete)"},
}

// InsertErrors – #Вставка и #Удаление текста модуля, с которыми платформа его не компилирует (CheckConfig 8.3.27,
// cprobe24–25): в основной конфигурации (ext – нет) каждая их строка – «Ожидается оператор препроцессора»; в
// расширении – открытие внутри открытого блока (любого из двух видов; открытие не засчитывается) и закрытие без
// открытия своего вида. Блок, не закрытый к концу модуля, платформа принимает. Строки – с 1.
func InsertErrors(text string, ext bool) []CompileErr {
	var out []CompileErr
	open := "" // вид открытого блока
	for i, ln := range strings.Split(text, "\n") {
		kind, opens, ok := extPPOf(ln)
		switch {
		case !ok:
		case !ext:
			out = append(out, CompileErr{Text: PPWant, Line: i + 1})
		case opens && open != "":
			out = append(out, CompileErr{Text: extPPText[open][0], Line: i + 1})
		case opens:
			open = kind
		case open == kind:
			open = ""
		default:
			out = append(out, CompileErr{Text: extPPText[kind][1], Line: i + 1})
		}
	}
	return out
}

type extDeclKey struct {
	procs *py.Dict[string, *bsl.Proc]
	where string
}

// extDeclRes – ошибки объявлений модуля и его Перем (TakenVarErrors).
type extDeclRes struct {
	errs []CompileErr
	vars []extVar
}

// extVar – Перем модуля: имя (ключ – нижний регистр), директива над ним, строка; srv – компилируется на сервере
// наверняка, plain – вне #Если.
type extVar struct {
	key, name, dir string
	line           int
	srv, plain     bool
}

var (
	extDeclMu    sync.Mutex
	extDeclCache = map[extDeclKey]extDeclRes{}
)

// DeclErrors – ошибки объявлений, с которыми платформа модуль не компилирует (CheckConfig 1С 8.3.27 на учебной
// конфигурации, 31.10): второе объявление процедуры или функции с тем же именем (регистр не важен, процедура и функция
// – одно, директивы формы – тоже), второе Перем с тем же именем в модуле (в форме – с той же директивой) или в
// процедуре (и с именем её параметра; локальная с именем переменной модуля – можно), Перем после процедур модуля и
// после операторов процедуры, «Возврат Значение» в процедуре и «Возврат;» в функции, Ждать вне Асинх («Ждать = 1» –
// имя, можно), Асинх у процедуры, которую платформа компилирует на сервере (DeclWhere; sides – флаги общего модуля,
// nil – не знаем), Перем в общем модуле, модулях менеджера, команды, сеанса, сервиса («Данный модуль может содержать
// только определения процедур и функций»; у набора записей, приложения, внешнего соединения, константы – можно);
// Прервать и Продолжить вне цикла, ВызватьИсключение без аргументов вне Исключение (и в Попытка), повтор имени
// параметра, значение параметра по умолчанию – не константа, повтор метки
// и Перейти к метке, которой нет, Возврат в теле модуля, #Если и #Область без завершения, #КонецОбласти без начала
// (cprobe18; неизвестный символ #Если – можно); процедура после операторов тела модуля, «Перем А Экспорт» в процедуре,
// «Новый Строка» (примитивный тип), процедура с именем встроенной функции, #КонецЕсли и #Иначе без #Если
// (cprobe19–22); переход на метку внутрь блока (тело цикла, Попытка, Исключение, ветка Если), в котором его нет,
// неверная константа даты, #Если без условия и без Тогда, #Область без имени, ошибки атрибута аннотации (у директивы
// – любой, у перехвата – пустой, не строка, имя без «=», второй), повтор аннотации перехвата, Перем формы с директивой
// без контекста; #Вставка и #Удаление (InsertErrors) у текста основной конфигурации и расширения – по происхождению
// (cprobe24–25). Каждый текст – свой модуль (расширения – отдельно). #Если платформа компилирует в каждом контексте
// своей веткой: два объявления сравниваются, только если одно компилируется всегда, когда и другое (та же ветка или
// вложенная в неё); разные ветки и разные #Если – нет.
func DeclErrors(ctx *base.ModuleCtx, sides *CommonSides) []CompileErr {
	return extDeclOf(ctx, sides).errs
}

func extDeclOf(ctx *base.ModuleCtx, sides *CommonSides) extDeclRes {
	if ctx == nil {
		return extDeclRes{}
	}
	key := extDeclKey{ctx.Procs, DeclWhere(ctx.Kind, ctx.Type, sides)}
	extDeclMu.Lock()
	got, ok := extDeclCache[key]
	extDeclMu.Unlock()
	if ok {
		return got
	}
	var out extDeclRes
	for _, t := range ctx.Texts {
		errs, vars := extDeclText(t.Text, key.where, ctx.Procs.Has)
		out.errs, out.vars = append(out.errs, errs...), append(out.vars, vars...)
		if ext := strings.HasPrefix(t.Origin, "расширение "); ext || t.Origin == "конфигурация" { // происхождение source.Repo
			out.errs = append(out.errs, InsertErrors(t.Text, ext)...)
		}
	}
	sort.SliceStable(out.errs, func(i, j int) bool { return out.errs[i].Line < out.errs[j].Line })
	extDeclMu.Lock()
	if len(extDeclCache) > 20000 {
		extDeclCache = map[extDeclKey]extDeclRes{}
	}
	extDeclCache[key] = out
	extDeclMu.Unlock()
	return out
}

// TakenVarErrors – Перем модуля с именем, которое модулю уже видно, – «Переменная с указанным именем уже определена»
// (CheckConfig 8.3.27, 31.10). На сервере (модуль объекта и набора записей, Перем &НаСервере формы) – общий модуль и
// глобальное имя (свойство глобального контекста, системное перечисление, менеджер); в модуле объекта и набора записей
// ещё стандартное свойство вида (у набора – Отбор, ОбменДанными ...) и ЭтотОбъект, у объекта – и его имя (own: реквизит,
// табличная часть, общий реквизит; измерение и ресурс регистра в модуле набора Перем не занимают – cprobe30); в форме –
// реквизит формы (own) и её свойство. Глобальные имена клиента у Перем &НаКлиенте другие (ПараметрЗапуска – занято,
// Справочники – нет), а список исполнителя один – не судим; Перем формы без директивы – тоже (у обычной формы это
// клиент). Локальная Перем и параметр с такими именами – можно. own nil – имён объекта (формы) не знаем; scope nil –
// общих модулей и глобальных имён не судим.
func TakenVarErrors(ctx *base.ModuleCtx, own Names, scope *VarScope, sides *CommonSides) []CompileErr {
	if ctx == nil || ctx.Kind != "form" && ctx.Kind != "object" && ctx.Kind != "recordset" {
		return nil
	}
	spec, specOK := extObjSpecOf(ctx)
	global := func(key string) bool {
		return scope != nil && (extPlatformNames[key] || extPlatformMore[key] || extEngineNames()[key] ||
			scope.Common != nil && scope.Common.Has(key))
	}
	var out []CompileErr
	for _, v := range extDeclOf(ctx, sides).vars {
		var taken bool
		if ctx.Kind == "form" {
			server := v.dir == "насервере" || v.dir == "atserver"
			taken = v.plain && v.dir != "" && (own != nil && own.Has(v.key) || extFormProps[v.key]) ||
				server && v.srv && global(v.key)
		} else {
			fields := ctx.Kind == "object" // поля регистра в модуле набора записей Перем не занимают (cprobe30)
			taken = v.srv && (global(v.key) || v.key == "этотобъект" || v.key == "thisobject" ||
				fields && own != nil && own.Has(v.key) || specOK && spec.props[v.key])
		}
		if taken {
			out = append(out, CompileErr{Text: DupVar + " (" + v.name + ")", Line: v.line})
		}
	}
	return out
}

// DeclWhere – что TextDeclErrors судит в модуле вида kind с типом объекта typ (CheckConfig 8.3.27, 31.10, cprobe64
// 01.11): "form" – Асинх у процедуры с директивой, кроме &НаКлиенте (без директивы – не судим: у обычной формы это
// клиент); "object" (объект, набор записей, внешнее соединение, менеджер константы), "manager", "common-server"
// (общий с флагом сервера, модули сеанса и сервиса) – Асинх у процедуры без директивы и с серверной (&НаКлиенте не
// проверяли – не судим); "command" – Асинх без директивы и &НаСервере (прочие CheckConfig не проверяет); у "manager",
// "command", "common-server" и "common" (общий без флага сервера или флаги не знаем) – Перем и тело модуля; "" – ни
// того, ни другого (модуль приложения – клиент, Перем и тело можно).
func DeclWhere(kind, typ string, sides *CommonSides) string {
	switch {
	case kind == "manager" && typ == "Constant": // у менеджера константы Перем и тело можно, в отличие от прочих
		return "object"
	case kind == "form", kind == "manager", kind == "command":
		return kind
	case kind == "object" || kind == "recordset" || kind == "external":
		return "object"
	case kind == "common" && sides != nil && sides.Server, kind == "session", kind == "service":
		return "common-server"
	case kind == "common":
		return "common"
	}
	return ""
}

// extDecl – объявленное имя: ключ (нижний регистр; у Перем модуля – с директивой), как в коде, строка и ветка #Если.
type extDecl struct {
	key, name, at string
	line          int
}

// TextDeclErrors – DeclErrors одного текста модуля where (DeclWhere; без кеша: скан корпусов). Строки препроцессора
// снимаются (ветка каждой строки – extBranches), #Удаление расширения – вместе с кодом; текст, который лексер не берёт, –
// без проверки.
func TextDeclErrors(text, where string) []CompileErr {
	errs, _ := extDeclText(text, where, nil)
	return errs
}

// extDeclText – TextDeclErrors и Перем модуля текста; known – есть ли в модуле процедура (ключ; nil – процедуры текста):
// имя обработчика ДобавитьОбработчик.
func extDeclText(text, where string, known func(string) bool) ([]CompileErr, []extVar) {
	lines, at, srv, pp := extBranches(text)
	toks, err := bsl.Tokenize(strings.Join(lines, "\n"), 1)
	if err != nil {
		return nil, nil
	}
	out := pp
	ampAt := extAmpLines(lines)
	var vars []extVar
	procOnly := where == "manager" || where == "command" || where == "common" || where == "common-server"
	bodyless := procOnly // тела модуля нет: оператор вне процедуры – логическое завершение модуля
	dup := func(seen []extDecl, d extDecl, text string, proc string) []extDecl {
		for _, s := range seen {
			if s.key == d.key && extNested(s.at, d.at) {
				out = append(out, CompileErr{Text: text + " (" + d.name + ")", Proc: proc, Line: d.line})
				break
			}
		}
		return append(seen, d)
	}
	// слово после точки и тильды – имя («Перечисления.Виды.Возврат», метка «~КонецПроцедуры:» – 1С принимает)
	isKw := func(i int, keys ...string) bool {
		if i < 0 || i >= len(toks) || toks[i].Kind != bsl.KKw ||
			i > 0 && toks[i-1].Kind == bsl.KOp && (toks[i-1].Text == "." || toks[i-1].Text == "~") {
			return false
		}
		for _, k := range keys {
			if toks[i].Key == k {
				return true
			}
		}
		return false
	}
	isOp := func(i int, op string) bool {
		return i >= 0 && i < len(toks) && toks[i].Kind == bsl.KOp && toks[i].Text == op
	}
	// stmt – с i начинается оператор: первый токен тела b (модуля – 0), за «;», Тогда, Иначе, Цикл, Попытка, Исключение,
	// меткой «~М:» и концом процедуры. Токены соседней ветки #Если перед i не в счёт: в «А = 1 +», за которым
	// «#Если Сервер Тогда 2; #Иначе 3; #КонецЕсли», 3 продолжает выражение (CheckConfig 8.3.27, проба cprobe50)
	stmt := func(i, b int) bool {
		p := i - 1
		for p >= b && i < len(toks) && !extNested(at[toks[p].Line], at[toks[i].Line]) {
			p--
		}
		return p < b || isOp(p, ";") || isKw(p, "then", "else", "do", "try", "except", "endprocedure", "endfunction") ||
			isOp(p, ":") && isOp(p-2, "~")
	}
	type ref struct {
		tok  bsl.Token
		proc string
	}
	var refs []ref // обработчики ДобавитьОбработчик – имя процедуры модуля
	// names – имена Перем с i (на «Перем»): «Перем А Экспорт, Б;» → А, Б; конец – за «;»
	names := func(i int) ([]bsl.Token, int) {
		var got []bsl.Token
		for i++; i < len(toks) && toks[i].Kind == bsl.KID; i++ {
			got = append(got, toks[i])
			if isKw(i+1, "export") {
				i++
			}
			if !isOp(i+1, ",") {
				i++
				break
			}
			i++
		}
		if isOp(i, ";") {
			i++
		}
		return got, i
	}
	var mvars, heads []extDecl
	headAt := map[string]bool{} // ветки, где в модуле уже была процедура
	bodyAt := map[string]bool{} // ветки, где в модуле уже был оператор тела («КонецПроцедуры;» – тоже)
	afterBody := false          // процедура после операторов тела: платформа – одной ошибкой
	dir := ""                   // директива над Перем модуля (у формы переменные клиента и сервера – разные)
	cdir := ""                  // директива компиляции над заголовком (аннотации расширения её не сбрасывают)
	head := func(t bsl.Token, name string) {
		if !afterBody && extAfter(bodyAt, at[t.Line]) {
			out = append(out, CompileErr{Text: ProcAfterBody, Proc: name, Line: t.Line})
			afterBody = true
		}
	}
	var anns []bsl.Token    // аннотации подряд (над одним объявлением)
	multi := map[int]bool{} // строки аннотаций, повтор которых уже в ошибках
	for i := 0; i < len(toks); {
		t := toks[i]
		if t.Kind != bsl.KAnn {
			anns = nil
		}
		switch {
		case t.Kind == bsl.KAnn:
			dir = t.Key
			if _, ok := bsl.Directives[t.Key]; ok {
				cdir = t.Key
			}
			if e := extAnnotErr(lines[t.Line-1], t.Key); e != "" {
				out = append(out, CompileErr{Text: e, Line: t.Line})
			}
			if h, _ := base.Hooks.Get(t.Key); h != "" { // два перехвата одного вида – ошибка у каждого (директивы – можно)
				for _, a := range anns {
					if g, _ := base.Hooks.Get(a.Key); g != h {
						continue
					}
					for _, x := range []bsl.Token{a, t} {
						if !multi[x.Line] {
							multi[x.Line] = true
							out = append(out, CompileErr{Text: AnnMulti + " (" + extAnnName(lines[x.Line-1]) + ")",
								Line: x.Line})
						}
					}
				}
			}
			anns = append(anns, t)
			i++
		case isKw(i, "var"):
			if extAfter(headAt, at[t.Line]) {
				out = append(out, CompileErr{Text: VarPlace, Line: t.Line})
			}
			if where == "form" && bsl.Directives[dir] == "nocontext" { // у переменной формы – контекст формы
				out = append(out, CompileErr{Text: ProcOnly, Line: t.Line})
			}
			if procOnly && (at[t.Line] == "" || srv[t.Line]) { // платформа – одной ошибкой на модуль
				out = append(out, CompileErr{Text: ProcOnly, Line: t.Line})
				procOnly = false
			}
			got, j := names(i)
			for _, n := range got {
				mvars = dup(mvars, extDecl{dir + " " + n.Key, n.Text, at[n.Line], n.Line}, DupVar, "")
				vars = append(vars, extVar{n.Key, n.Text, dir, n.Line, srv[n.Line], at[n.Line] == ""})
			}
			dir, cdir, i = "", "", j
		case isKw(i, "procedure", "function") && i+1 < len(toks) && toks[i+1].Kind == bsl.KID:
			fn, async := t.Key == "function", isKw(i-1, "async")
			n := toks[i+1]
			head(t, n.Text)
			if extBuiltinFuncs[n.Key] { // имя встроенной функции – не имя
				out = append(out, CompileErr{Text: map[bool]string{false: ProcNameWant, true: FuncNameWant}[fn], Proc: n.Text,
					Line: n.Line})
			}
			heads = dup(heads, extDecl{n.Key, n.Text, at[t.Line], t.Line}, DupProc, n.Text)
			headAt[at[t.Line]] = true
			if a := toks[max(i-1, 0)].Line; async && srv[a] && extAsyncServer(where, cdir) {
				out = append(out, CompileErr{Text: AsyncDecl, Proc: n.Text, Line: a})
			}
			dir, cdir = "", ""
			i += 2
			var locals []extDecl
			if isOp(i, "(") { // параметры: «(Знач А, Б = 1)»
				depth, want := 0, false
				for ; i < len(toks); i++ {
					if depth == 1 && isOp(i, "=") {
						if e := extDefaultErr(toks, i+1); e != "" {
							out = append(out, CompileErr{Text: e, Proc: n.Text, Line: toks[i].Line})
						}
					}
					if toks[i].Kind == bsl.KDate && extBadDate(toks[i].Text) {
						out = append(out, CompileErr{Text: BadDate, Proc: n.Text, Line: toks[i].Line})
					}
					if depth == 1 && want && (isOp(i, ",") || isOp(i, ")") && isOp(i-1, ",")) { // «(А, )», «(, А)»
						out = append(out, CompileErr{Text: ParamName, Proc: n.Text, Line: toks[i].Line})
					}
					if isOp(i, "(") {
						depth++
						want = depth == 1
						continue
					}
					if isOp(i, ")") {
						if depth--; depth == 0 {
							i++
							break
						}
						continue
					}
					if depth == 1 && isOp(i, ",") {
						want = true
						continue
					}
					if depth == 1 && want && isKw(i, "val") {
						continue
					}
					if depth == 1 && want && toks[i].Kind == bsl.KID {
						for _, l := range locals {
							if l.key == toks[i].Key {
								out = append(out, CompileErr{Text: ParamDup + " (" + toks[i].Text + ")", Proc: n.Text,
									Line: toks[i].Line})
								break
							}
						}
						locals = append(locals, extDecl{toks[i].Key, toks[i].Text, at[t.Line], toks[i].Line})
					}
					want = false
				}
			}
			if isKw(i, "export") {
				i++
			}
			stmts := map[string]bool{} // ветки, где в процедуре уже был оператор
			// циклы, Попытка (true – в Исключение) и метки: по токенам, только у процедуры без #Если внутри (ветки
			// препроцессора дают лишние Цикл и КонецЦикла)
			loops, tries, inPP := 0, []bool{}, false
			var flow []CompileErr
			// метки и переходы – с блоком (тело цикла, Попытка, Исключение, ветка Если), где стоят: метку внутри блока
			// платформа даёт переходу только из него (и вложенных)
			type mark struct {
				tok    bsl.Token
				blocks []int
			}
			labels, gotos := map[string][]int{}, []mark{}
			blocks, nblk := []int{}, 0
			assign, unary, last := map[int]bool{}, -1, toks[i-1].Line // «=» присваивания; последний унарный с ошибкой; строка
			for b := i; i < len(toks) && !isKw(i, "endprocedure", "endfunction", "procedure", "function"); i++ {
				x := toks[i]
				inPP = inPP || at[x.Line] != at[t.Line]
				bad := ""
				if stmt(i, b) && x.Kind == bsl.KID {
					if j, _ := extChain(toks, i); isOp(j, "=") {
						assign[j] = true
					}
				}
				if isKw(i, "for") && i+2 < len(toks) && toks[i+1].Kind == bsl.KID && isOp(i+2, "=") {
					assign[i+2] = true
				}
				if e := extExprErr(toks, i, func(j int) bool { return stmt(j, b) }, assign,
					func(l int) string { return at[l] }, &unary); e != "" {
					out = append(out, CompileErr{Text: e, Proc: n.Text, Line: x.Line})
				}
				// число и «.Имя»: «1.А» 1С читает числом с буквой, «1.5.А» и «1 .А» – «Неопознанный оператор»
				// (CheckConfig 8.3.27, проба cprobe50); разбор порта берёт свойство числа. «0. Тогда», «0. И» – число
				// «0.» (типовые)
				if isOp(i, ".") && i > b && toks[i-1].Kind == bsl.KNum && !stmt(i-1, b) && i+1 < len(toks) &&
					toks[i+1].Kind == bsl.KID && at[toks[i-1].Line] == at[x.Line] {
					e := UnknownOp
					if !strings.Contains(toks[i-1].Text, ".") &&
						strings.Contains(lines[x.Line-1], toks[i-1].Text+"."+toks[i+1].Text) {
						e = NumBad
					}
					out = append(out, CompileErr{Text: e, Proc: n.Text, Line: x.Line})
				}
				if isOp(i, "~") && extTildeSpace(lines[x.Line-1]) {
					out = append(out, CompileErr{Text: map[bool]string{false: WantColon, true: WantSemi}[isKw(i-1, "goto")],
						Proc: n.Text, Line: x.Line})
				}
				if x.Kind == bsl.KAnn && ampAt[x.Line] == "" { // аннотация в теле процедуры («&» за кодом – ниже)
					out = append(out, CompileErr{Text: UnknownOp, Proc: n.Text, Line: x.Line})
				}
				// «&» после кода (и в строке без своих токенов – конце строкового литерала); в условии Если, Пока, Для
				// лексер съедает и Тогда (Цикл) – разбор не берёт, текст у 1С другой
				for l := last + 1; l <= x.Line; l++ {
					if e := ampAt[l]; e != "" && (l < x.Line || !isKw(i, "if", "elsif", "while", "for")) {
						out = append(out, CompileErr{Text: e, Proc: n.Text, Line: l})
					}
				}
				last = max(last, x.Line)
				if stmt(i, b) {
					bad = extStmtErr(toks[i])
					if bad != "" {
						out = append(out, CompileErr{Text: bad, Proc: n.Text, Line: x.Line})
					} else if x.Kind == bsl.KID && !extExecute(toks, i) {
						// «Ф() = 1»; цепочка без вызова и присваивания («А;», «Структура.Очистить;», «Список[0];») –
						// на токене за ней (CheckConfig 8.3.27, пробы cprobe39 и cprobe51); аннотация за ней – своей
						// ошибкой выше
						if j, last := extChain(toks, i); j < len(toks) && (last == "call") == isOp(j, "=") &&
							toks[j].Kind != bsl.KAnn {
							out = append(out, CompileErr{Text: UnknownOp, Proc: n.Text, Line: toks[j].Line})
						}
					}
				}
				switch {
				case isKw(i, "do", "try", "then"):
					nblk++
					blocks = append(blocks, nblk)
				case isKw(i, "except", "else"):
					nblk++
					blocks = append(blocks[:max(len(blocks)-1, 0)], nblk)
				case isKw(i, "enddo", "endtry", "elsif", "endif"):
					blocks = blocks[:max(len(blocks)-1, 0)]
				case x.Kind == bsl.KDate && extBadDate(x.Text):
					out = append(out, CompileErr{Text: BadDate, Proc: n.Text, Line: x.Line})
				case isKw(i, "addhandler", "removehandler"):
					if e, h := extHandlerErr(toks, i); e != "" {
						out = append(out, CompileErr{Text: e, Proc: n.Text, Line: x.Line})
					} else if h >= 0 {
						refs = append(refs, ref{toks[h], n.Text})
					}
				case bad == "" && (isKw(i, "new") || isOp(i, "(") && extGroup(toks, i)):
					if j := extAfterNew(toks, i); j < len(toks) && (isOp(j, ".") || isOp(j, "[")) {
						out = append(out, CompileErr{Text: UnknownOp, Proc: n.Text, Line: toks[j].Line})
					}
				}
				switch {
				case isKw(i, "do"):
					loops++
				case isKw(i, "enddo"):
					loops = max(loops-1, 0)
				case isKw(i, "try"):
					tries = append(tries, false)
				case isKw(i, "except") && len(tries) > 0:
					tries[len(tries)-1] = true
				case isKw(i, "endtry") && len(tries) > 0:
					tries = tries[:len(tries)-1]
				case isKw(i, "break") && loops == 0:
					flow = append(flow, CompileErr{Text: BreakOut, Proc: n.Text, Line: x.Line})
				case isKw(i, "continue") && loops == 0:
					flow = append(flow, CompileErr{Text: ContinueOut, Proc: n.Text, Line: x.Line})
				case isKw(i, "raise") && (isOp(i+1, ";") || isKw(i+1, "endif", "else", "elsif", "enddo", "endtry",
					"except", "endprocedure", "endfunction")) && !slices.Contains(tries, true):
					flow = append(flow, CompileErr{Text: RaiseOut, Proc: n.Text, Line: x.Line})
				case isKw(i, "goto") && isOp(i+1, "~") && i+2 < len(toks) && extWord(toks[i+2]):
					gotos = append(gotos, mark{toks[i+2], slices.Clone(blocks)})
				case isOp(i, "~") && !isKw(i-1, "goto") && i+2 < len(toks) && extWord(toks[i+1]) && isOp(i+2, ":"):
					if _, ok := labels[toks[i+1].Key]; ok {
						flow = append(flow, CompileErr{Text: LabelDup, Proc: n.Text, Line: x.Line})
					} else {
						labels[toks[i+1].Key] = slices.Clone(blocks)
					}
				case isKw(i, "new") && i+1 < len(toks) && toks[i+1].Kind == bsl.KID && extPrimitive[toks[i+1].Key]:
					out = append(out, CompileErr{Text: NewPrimitive, Proc: n.Text, Line: toks[i+1].Line})
				}
				switch {
				case isKw(i, "var"):
					if extAfter(stmts, at[x.Line]) {
						out = append(out, CompileErr{Text: VarPlace, Proc: n.Text, Line: x.Line})
					}
					got, j := names(i)
					for k := i; k < j; k++ {
						if isKw(k, "export") && toks[k-1].Kind == bsl.KID {
							out = append(out, CompileErr{Text: LocalExport + " (" + toks[k-1].Text + ")", Proc: n.Text,
								Line: toks[k].Line})
						}
					}
					for _, v := range got {
						locals = dup(locals, extDecl{v.Key, v.Text, at[v.Line], v.Line}, DupVar, n.Text)
					}
					i = j - 1
					continue
				case isKw(i, "return"):
					none := i+1 >= len(toks) || isOp(i+1, ";") ||
						isKw(i+1, "endif", "else", "elsif", "enddo", "endtry", "except", "endprocedure", "endfunction")
					if fn && none {
						out = append(out, CompileErr{Text: RetNone, Proc: n.Text, Line: x.Line})
					} else if !fn && !none {
						out = append(out, CompileErr{Text: RetValue, Proc: n.Text, Line: x.Line})
					}
				case isKw(i, "await") && !async && i+1 < len(toks) && toks[i+1].Kind == bsl.KID:
					out = append(out, CompileErr{Text: AwaitSync, Proc: n.Text, Line: x.Line})
				}
				stmts[at[x.Line]] = true
			}
			for l := last + 1; i < len(toks) && l < toks[i].Line; l++ { // строки перед концом процедуры
				if e := ampAt[l]; e != "" {
					out = append(out, CompileErr{Text: e, Proc: n.Text, Line: l})
				}
			}
			into := map[string]bool{} // метки с переходом внутрь блока – одна ошибка на метку, на конце процедуры
			for _, g := range gotos {
				l, ok := labels[g.tok.Key]
				switch {
				case !ok:
					flow = append(flow, CompileErr{Text: LabelNone + " (~" + g.tok.Text + ")", Proc: n.Text,
						Line: g.tok.Line})
				case !into[g.tok.Key] && (len(l) > len(g.blocks) || !slices.Equal(l, g.blocks[:len(l)])):
					into[g.tok.Key] = true
					end := t.Line
					if i < len(toks) {
						end = toks[i].Line
					}
					flow = append(flow, CompileErr{Text: GotoInto + " (~" + g.tok.Text + ")", Proc: n.Text, Line: end})
				}
			}
			if isKw(i, "procedure", "function") && at[toks[i].Line] != at[t.Line] { // заголовок по веткам #Если
				inPP = true
			}
			if !inPP {
				out = append(out, flow...)
				switch end := map[bool]string{false: EndProcWant, true: EndFuncWant}[fn]; {
				case i >= len(toks): // конца нет – на последней строке текста
					out = append(out, CompileErr{Text: end, Proc: n.Text, Line: len(lines)})
				case isKw(i, map[bool]string{false: "endfunction", true: "endprocedure"}[fn], "procedure", "function"):
					out = append(out, CompileErr{Text: end, Proc: n.Text, Line: toks[i].Line}) // и заголовок следующей
				}
			}
			if !isKw(i, "procedure", "function") {
				i++
			}
		case isKw(i, "procedure", "function"): // заголовок, который не разобран (имя – ключевое слово), – до конца без проверки
			head(t, "")
			for i++; i < len(toks) && !isKw(i, "endprocedure", "endfunction"); i++ {
			}
			i++
		case isKw(i, "endprocedure", "endfunction") && at[t.Line] == "" ||
			bodyless && !isKw(i, "async") && (at[t.Line] == "" || srv[t.Line]):
			// конец процедуры без начала, у модуля без тела (procOnly) – и оператор вне процедуры: на конце прежнего
			// токена, дальше платформа модуль не компилирует (cprobe28–29). Под #Если – конец процедуры не судим (заголовки
			// по веткам), оператор – только в ветке сервера (у типовых менеджеров «#Иначе ВызватьИсключение» – клиент)
			line := 1
			if i > 0 {
				line = toks[i-1].Line
			}
			out = append(out, CompileErr{Text: LogicalEnd, Line: line})
			i = len(toks)
		case isKw(i, "return"):
			out = append(out, CompileErr{Text: ReturnOut, Line: t.Line})
			bodyAt[at[t.Line]] = true
			i++
		default:
			if !isKw(i, "async") {
				cdir = ""
				bodyAt[at[t.Line]] = true
			}
			if stmt(i, 0) {
				if e := extStmtErr(t); e != "" {
					out = append(out, CompileErr{Text: e, Line: t.Line})
				}
			}
			dir = ""
			i++
		}
	}
	if len(anns) > 0 { // аннотации в конце модуля
		out = append(out, CompileErr{Text: ProcWant, Line: len(lines)})
	}
	if known == nil {
		known = func(k string) bool { return slices.ContainsFunc(heads, func(d extDecl) bool { return d.key == k }) }
	}
	for _, r := range refs {
		if !known(r.tok.Key) {
			out = append(out, CompileErr{Text: NotDefined + " (" + r.tok.Text + ")", Proc: r.proc, Line: r.tok.Line})
		}
	}
	return out, vars
}

// extAsyncServer – компилирует ли платформа на сервере процедуру с директивой dir (ключ, "" – нет) модуля where
// (DeclWhere).
func extAsyncServer(where, dir string) bool {
	switch {
	case where == "" || where == "common", dir == "наклиенте" || dir == "atclient":
		return false
	case where == "command": // модуль команды: без директивы и &НаСервере – сервер (cprobe61, cprobe64)
		return dir == "" || bsl.Directives[dir] == "server"
	case dir == "":
		return where != "form"
	}
	return true
}

// extBranches – строки текста без препроцессора и удалённого расширением (#Удаление), ветка #Если каждой строки
// (с 1): «номер #Если.номер ветки/» по вложенности, вне #Если – "", и компилирует ли её платформа на сервере
// наверняка (условия веток – extServerIf; не разобрано – нет); #Область на ветку не влияет.
func extBranches(text string) ([]string, []string, []bool, []CompileErr) {
	lines := strings.Split(text, "\n")
	at := make([]string, len(lines)+2)
	srv := make([]bool, len(lines)+2)
	var regions, ifs []int // строки открытых #Область и #Если
	var pp []CompileErr
	// kinds – открытые #Область ('r') и #Если ('i') одним стеком: конец или #Иначе не своего вида на вершине – «Пропущен
	// оператор препроцессора ...» его вида, одна ошибка на модуль (cprobe32; через границы процедур – можно)
	var kinds []byte
	crossed := false
	cross := func(k byte, text string, line int) {
		if !crossed && len(kinds) > 0 && kinds[len(kinds)-1] != k {
			pp = append(pp, CompileErr{Text: text, Line: line})
			crossed = true
		}
	}
	pop := func(k byte) {
		if j := bytes.LastIndexByte(kinds, k); j >= 0 {
			kinds = append(kinds[:j], kinds[j+1:]...)
		}
	}
	ext := false // текст расширения (#Вставка, #Удаление): баланс не судим
	type frame struct {
		id, branch       int
		on, taken, vague bool // ветка – на сервере; ветка выше – на сервере; условие какой-то ветки не разобрано
	}
	var stack []frame
	ids, deleting := 0, 0
	var path strings.Builder
	for i, ln := range lines {
		s := strings.TrimLeftFunc(ln, py.IsSpace)
		if rest, ok := strings.CutPrefix(s, "#"); ok {
			low := py.Lower(strings.TrimLeft(rest, " \t"))
			word := low
			if j := strings.IndexFunc(low, func(r rune) bool { return !py.IsWord(r) }); j >= 0 {
				word = low[:j]
			}
			cond := "" // ошибка условия #Если, #ИначеЕсли: такой #Если платформа не открывает
			if word == "если" || word == "if" || word == "иначеесли" || word == "elsif" {
				cond = extPPCond(low[len(word):])
			}
			switch word {
			case "область", "region":
				if py.Strip(low[len(word):]) == "" { // без имени – на следующем слове; #КонецОбласти – без начала
					pp = append(pp, CompileErr{Text: PPRegionName, Line: extNextLine(lines, i)})
				} else {
					regions = append(regions, i+1)
					kinds = append(kinds, 'r')
				}
			case "конецобласти", "endregion":
				if len(regions) == 0 {
					pp = append(pp, CompileErr{Text: PPRegionLost, Line: i + 1})
				} else {
					regions = regions[:len(regions)-1]
					cross('r', PPRegionLost, i+1)
					pop('r')
				}
			case "вставка", "insert", "конецвставки", "endinsert":
				ext = true
			case "иначеесли", "elsif", "иначе", "else", "конецесли", "endif":
				if len(ifs) == 0 {
					pp = append(pp, CompileErr{Text: PPIfLost, Line: i + 1})
				} else {
					cross('i', PPIfLost, i+1)
				}
			}
			if cond != "" {
				pp = append(pp, CompileErr{Text: cond, Line: i + 1})
			}
			switch {
			case cond != "" && (word == "если" || word == "if"):
			case word == "если" || word == "if":
				ids++
				ifs = append(ifs, i+1)
				kinds = append(kinds, 'i')
				v, ok := extServerIf(low[len(word):])
				stack = append(stack, frame{id: ids, on: ok && v, taken: ok && v, vague: !ok})
			case word == "иначеесли" || word == "elsif":
				if len(stack) > 0 {
					f := &stack[len(stack)-1]
					v, ok := extServerIf(low[len(word):])
					f.branch++
					f.on = !f.vague && !f.taken && ok && v
					f.taken, f.vague = f.taken || ok && v, f.vague || !ok
				}
			case word == "иначе" || word == "else":
				if len(stack) > 0 {
					f := &stack[len(stack)-1]
					f.branch++
					f.on = !f.vague && !f.taken
				}
			case word == "конецесли" || word == "endif":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				if len(ifs) > 0 {
					ifs = ifs[:len(ifs)-1]
					pop('i')
				}
			case word == "удаление" || word == "delete":
				ext = true
				deleting++
			case word == "конецудаления" || word == "enddelete":
				deleting = max(0, deleting-1)
			}
			lines[i] = ""
			continue
		}
		if deleting > 0 {
			lines[i] = ""
			continue
		}
		path.Reset()
		on := true
		for _, f := range stack {
			path.WriteString(strconv.Itoa(f.id) + "." + strconv.Itoa(f.branch) + "/")
			on = on && f.on
		}
		at[i+1], srv[i+1] = path.String(), on
	}
	for _, l := range regions {
		pp = append(pp, CompileErr{Text: PPRegionOpen, Line: l})
	}
	for _, l := range ifs {
		pp = append(pp, CompileErr{Text: PPIfOpen, Line: l})
	}
	if ext {
		pp = nil
	}
	return lines, at, srv, pp
}

// extBadDate – константа даты (цифры литерала: прочие знаки платформа пропускает, буквы – ошибка разбора), которую
// платформа не компилирует (CheckConfig 8.3.27, cprobe24–25): цифр не 8, 12 и не 14; месяц не 1–12, день не по
// календарю (29 февраля – в високосный год), час больше 23, минута и секунда больше 59. Все нули – пустая дата, можно;
// год 0000 при прочем ненулевом – не судим.
func extBadDate(d string) bool {
	if len(d) != 8 && len(d) != 12 && len(d) != 14 {
		return true
	}
	if strings.Trim(d, "0") == "" {
		return false
	}
	num := func(a, b int) int {
		if b > len(d) {
			return 0
		}
		v, _ := strconv.Atoi(d[a:b])
		return v
	}
	y, m, day := num(0, 4), num(4, 6), num(6, 8)
	if y == 0 {
		return false
	}
	days := [13]int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		days[2] = 29
	}
	return m < 1 || m > 12 || day < 1 || day > days[m] || num(8, 10) > 23 || num(10, 12) > 59 || num(12, 14) > 59
}

// extAnnName – имя аннотации строки raw (с «&»), как в коде.
func extAnnName(raw string) string {
	s := raw[strings.IndexByte(raw, '&')+1:]
	if j := strings.IndexFunc(s, func(r rune) bool { return !py.IsWord(r) }); j >= 0 {
		s = s[:j]
	}
	return s
}

// extAnnotErr – ошибка атрибута аннотации строки raw (с «&»; key – имя в нижнем регистре) у платформы (CheckConfig
// 8.3.27, cprobe24–25), "" – нет: у директивы любой атрибут – «Неизвестный атрибут аннотации» («()» – можно); у
// перехвата «()» – «Отсутствует атрибут», число – «Неверное значение атрибута», имя без «=» – «Ожидается символ '='»,
// вторая строка через запятую – «Ожидается символ ')'». Без скобок – можно. Прочее не судим.
func extAnnotErr(raw, key string) string {
	s := raw[strings.IndexByte(raw, '&')+1+len(extAnnName(raw)):]
	s, ok := strings.CutPrefix(strings.TrimLeft(s, " \t"), "(")
	if !ok {
		return ""
	}
	s = strings.TrimLeft(s, " \t")
	_, dir := bsl.Directives[key]
	hook, _ := base.Hooks.Get(key)
	r, _ := utf8.DecodeRuneInString(s)
	switch {
	case dir:
		if !strings.HasPrefix(s, ")") {
			return AnnBadAttr
		}
	case hook == "":
	case strings.HasPrefix(s, ")"):
		return AnnNoAttr
	case strings.HasPrefix(s, `"`):
		if q := strings.IndexByte(s[1:], '"'); q >= 0 && strings.HasPrefix(strings.TrimLeft(s[q+2:], " \t"), ",") {
			return WantParen
		}
	case py.IsDigit(r):
		return AnnNotStr
	case py.IsWord(r):
		if strings.HasPrefix(strings.TrimLeft(s[len(extAnnName("&"+s)):], " \t"), ")") {
			return WantEq
		}
	}
	return ""
}

// extGroup – «(» на i – скобки выражения, а не аргументы вызова: перед ней оператор (кроме «)», «]», «?» тернарного
// ?(...)) или ключевое слово (не имя после точки: «Запрос.Выполнить()»; не «Новый(...)»).
func extGroup(toks []bsl.Token, i int) bool {
	if i == 0 {
		return true
	}
	p := toks[i-1]
	switch p.Kind {
	case bsl.KOp:
		return p.Text != ")" && p.Text != "]" && p.Text != "?"
	case bsl.KKw:
		return p.Key != "new" && !(i >= 2 && toks[i-2].Kind == bsl.KOp && toks[i-2].Text == ".")
	}
	return false
}

// extAfterNew – индекс токена после «Новый Тип(...)», «Новый(...)» (i – на «Новый») или после скобок выражения (i – на
// «(»): за ним платформа не берёт ни «.», ни «[» – «Неопознанный оператор» (CheckConfig 8.3.27, cprobe26–27; за
// результатом вызова и ?(...) – можно). «Новый Тип» без скобок – len(toks): не судим.
func extAfterNew(toks []bsl.Token, i int) int {
	open := func(j int) bool { return j < len(toks) && toks[j].Kind == bsl.KOp && toks[j].Text == "(" }
	if toks[i].Kind == bsl.KKw { // Новый
		switch {
		case open(i + 1):
			i++
		case i+1 < len(toks) && toks[i+1].Kind == bsl.KID && open(i+2):
			i += 2
		default:
			return len(toks)
		}
	}
	for depth := 0; i < len(toks); i++ {
		if toks[i].Kind != bsl.KOp {
			continue
		}
		switch toks[i].Text {
		case "(":
			depth++
		case ")":
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(toks)
}

// extStmtErr – ошибка оператора, который начинается с t (CheckConfig 8.3.27, cprobe28–29): константа, «Новый», «(», «-»,
// «Не», Истина, Ложь, Неопределено, Null – «Неопознанный оператор», «?» – «Встроенная функция может быть использована
// только в выражении. (?)»; "" – можно.
func extStmtErr(t bsl.Token) string {
	switch {
	case t.Kind == bsl.KNum || t.Kind == bsl.KStr || t.Kind == bsl.KDate,
		t.Kind == bsl.KOp && (t.Text == "(" || t.Text == "-"),
		t.Kind == bsl.KKw && (t.Key == "new" || t.Key == "not" || t.Key == "true" || t.Key == "false" ||
			t.Key == "undefined" || t.Key == "null"):
		return UnknownOp
	case t.Kind == bsl.KOp && t.Text == "?":
		return BuiltinStmt + " (?)"
	}
	return ""
}

// extChain – цепочка с имени на i («А.Б(1)[0].В»): индекс за ней и последнее звено – "name" (одно имя), "prop" («.Имя»),
// "call" («(...)»), "index" («[...]»).
func extChain(toks []bsl.Token, i int) (int, string) {
	last := "name"
	for i++; i < len(toks) && toks[i].Kind == bsl.KOp; {
		switch toks[i].Text {
		case ".":
			if i+1 >= len(toks) || !extWord(toks[i+1]) {
				return i, last
			}
			i, last = i+2, "prop"
		case "(", "[":
			last = map[string]string{"(": "call", "[": "index"}[toks[i].Text]
			i = extClose(toks, i) + 1
		default:
			return i, last
		}
	}
	return i, last
}

// extClose – индекс скобки, которая закрывает «(» или «[» на i (len(toks) – не закрыта).
func extClose(toks []bsl.Token, i int) int {
	for depth := 0; i < len(toks); i++ {
		if toks[i].Kind != bsl.KOp {
			continue
		}
		switch toks[i].Text {
		case "(", "[":
			depth++
		case ")", "]":
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(toks)
}

// extHandlerErr – ошибка «ДобавитьОбработчик Событие, Обработчик;» (и УдалитьОбработчик) с i (CheckConfig 8.3.27,
// cprobe28–29): событие – цепочка, последнее звено которой «.Имя» (иначе «Неправильное описание события»), за ним «,»;
// обработчик – цепочка с «.Имя» на конце («Объект.Метод») или имя процедуры модуля (индекс токена – для проверки по
// процедурам, иначе -1); вызов («Обр()» – «Ошибка в выражении», «Объект.Метод()») и индекс – «Неправильное описание
// обработчика события»; не имя (скобка, строка, «;») – «Ожидается выражение», лишнее за обработчиком – «Неопознанный
// оператор».
func extHandlerErr(toks []bsl.Token, i int) (string, int) {
	isOp := func(j int, op string) bool { return j < len(toks) && toks[j].Kind == bsl.KOp && toks[j].Text == op }
	if i+1 >= len(toks) || toks[i+1].Kind != bsl.KID {
		return RetNone, -1
	}
	j, last := extChain(toks, i+1)
	switch {
	case last != "prop":
		return EventBad, -1
	case !isOp(j, ","):
		return WantComma, -1
	case j+1 >= len(toks) || toks[j+1].Kind != bsl.KID:
		return RetNone, -1
	}
	h := j + 1
	j, last = extChain(toks, h)
	switch {
	case last == "call" && isOp(h+1, "(") && extClose(toks, h+1)+1 == j:
		return ExprErr, -1
	case last == "call" || last == "index":
		return HandlerBad, -1
	case j < len(toks) && !isOp(j, ";") && toks[j].Kind != bsl.KKw:
		return UnknownOp, -1
	case last == "name":
		return "", h
	}
	return "", -1
}

// extPPServer – символы препроцессора на сервере (CheckConfig 8.3.27, «Проверка: Сервер»): истина – сервер, ложь –
// клиенты, внешнее соединение и мобильные; прочих не знаем.
var extPPServer = map[string]bool{"сервер": true, "server": true, "насервере": true, "atserver": true,
	"клиент": false, "client": false, "наклиенте": false, "atclient": false, "тонкийклиент": false, "thinclient": false,
	"вебклиент": false, "webclient": false, "мобильныйклиент": false, "mobileclient": false,
	"толстыйклиентобычноеприложение": false, "thickclientordinaryapplication": false,
	"толстыйклиентуправляемоеприложение": false, "thickclientmanagedapplication": false,
	"внешнеесоединение": false, "externalconnection": false, "мобильноеприложениеклиент": false,
	"mobileappclient": false, "мобильноеприложениесервер": false, "mobileappserver": false,
	"мобильныйавтономныйсервер": false, "mobilestandaloneserver": false}

// extPPCond – ошибка условия #Если и #ИначеЕсли у платформы (rest – текст после слова, в нижнем регистре): условия нет
// («#Если Тогда») – «Ошибка в операторе препроцессора», нет «Тогда» в конце – «Ожидается ключевое слово 'Тогда'»
// (cprobe24–25); "" – нет. Комментарий в конце строки – не условие.
func extPPCond(rest string) string {
	if i := strings.Index(rest, "//"); i >= 0 {
		rest = rest[:i]
	}
	ws := strings.FieldsFunc(rest, func(r rune) bool { return !py.IsWord(r) })
	switch {
	case len(ws) == 1 && (ws[0] == "тогда" || ws[0] == "then"):
		return PPBad
	case len(ws) > 0 && ws[len(ws)-1] != "тогда" && ws[len(ws)-1] != "then":
		return PPThenWant
	}
	return ""
}

// extNextLine – строка (с 1) первого непустого текста после строки i (с 0); его нет – строка i.
func extNextLine(lines []string, i int) int {
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimFunc(lines[j], py.IsSpace) != "" {
			return j + 1
		}
	}
	return i + 1
}

// extServerIf – условие #Если (текст после «Если» в нижнем регистре, до «Тогда») на сервере: И, Или, Не и скобки над
// extPPServer; ok false – символ не знаем или разбор не взял.
func extServerIf(cond string) (v, ok bool) {
	var t []string
	for i := 0; i < len(cond); {
		r, n := utf8.DecodeRuneInString(cond[i:])
		switch {
		case r == '(' || r == ')':
			t = append(t, string(r))
		case py.IsWord(r):
			j := i + n
			for j < len(cond) {
				r, m := utf8.DecodeRuneInString(cond[j:])
				if !py.IsWord(r) {
					break
				}
				j += m
			}
			if w := cond[i:j]; w != "тогда" && w != "then" {
				t, i = append(t, w), j
				continue
			}
			i = len(cond)
			continue
		case !py.IsSpace(r):
			return false, false
		}
		i += n
	}
	k := 0
	is := func(ws ...string) bool {
		for _, w := range ws {
			if k < len(t) && t[k] == w {
				return true
			}
		}
		return false
	}
	var or func() (bool, bool)
	var not func() (bool, bool)
	not = func() (bool, bool) {
		switch {
		case k >= len(t):
			return false, false
		case is("не", "not"):
			k++
			v, ok := not()
			return !v, ok
		case is("("):
			k++
			v, ok := or()
			if !ok || !is(")") {
				return false, false
			}
			k++
			return v, true
		}
		v, ok := extPPServer[t[k]]
		k++
		return v, ok
	}
	and := func() (bool, bool) {
		v, ok := not()
		for ok && is("и", "and") {
			k++
			var w bool
			w, ok = not()
			v = v && w
		}
		return v, ok
	}
	or = func() (bool, bool) {
		v, ok := and()
		for ok && is("или", "or") {
			k++
			var w bool
			w, ok = and()
			v = v || w
		}
		return v, ok
	}
	v, ok = or()
	return v, ok && k == len(t)
}

// extWord – имя или ключевое слово (метка «~КонецПроцедуры:»).
func extWord(t bsl.Token) bool { return t.Kind == bsl.KID || t.Kind == bsl.KKw }

// extNested – одна ветка вложена в другую (или та же): код обеих компилируется вместе всегда, когда внутренняя.
func extNested(a, b string) bool { return strings.HasPrefix(a, b) || strings.HasPrefix(b, a) }

// extAfter – раньше было объявление (оператор) в ветке, которая компилируется всегда, когда at.
func extAfter(seen map[string]bool, at string) bool {
	for s := range seen {
		if strings.HasPrefix(at, s) {
			return true
		}
	}
	return false
}
