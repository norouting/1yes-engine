// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Итог вызова процедуры правки: правка часто меняет только то, что функция возвращает вызывающему (поле структуры,
// флаг, строку, массив), или то, что процедура кладёт в параметр по ссылке, а вызывающий уносит это туда, где прогон
// его не видит (параметр события платформы, кеш, вызов вне конфигурации), – отчёт был «без изменений», хотя итог
// процедуры другой. Здесь после каждого вызова процедуры правки (Facts.Watch) – присваивания «итог вызова» журнала
// этапов: результат функции и параметры по ссылке; структура – по полям, массив и список значений – числом элементов
// (у списка – и отмеченных) и первыми значениями, таблица значений – числом строк и колонками; объекты, формы и прочие
// коллекции – нет: их видно иначе или текстом не сравнить. То же наоборот – «вход вызова»: аргументы, с которыми
// процедура правки зовёт процедуру вне правки (библиотека меняет то, чего прогон не видит: регламентное задание,
// настройки, очередь).

// ExtCallOutOf – присваивание журнала этапов: итог вызова процедуры правки («Процедура · результат», «Процедура ·
// параметр N»).
const ExtCallOutOf = "итог вызова"

// ExtCallInOf – присваивание журнала этапов: аргумент вызова из процедуры правки в процедуру вне правки
// («Процедура · аргумент N», у общего модуля – «Модуль.Процедура · аргумент N»).
const ExtCallInOf = "вход вызова"

// ExtWatchKey – процедура правки для Facts.Watch: вид модуля (form, common, object, manager, recordset), тип объекта
// (Document ...; у формы и общего модуля – пусто), имя объекта или общего модуля (у формы – пусто), процедура – всё в
// нижнем регистре, кроме типа.
type ExtWatchKey struct{ Kind, Type, Obj, Proc string }

// extWatchKey – ключ процедуры proc (нижний регистр) модуля ctx. Ключ считают на каждом присваивании, условии и вызове
// процедуры прогона: py.Lower имени объекта каждый раз – 37 с CPU из 888 на отчёте по слиянию; имя – одно на модуль.
func (e *Engine) extWatchKey(ctx *base.ModuleCtx, proc string) ExtWatchKey {
	if ctx.Kind == "form" {
		return ExtWatchKey{Kind: "form", Proc: proc}
	}
	obj, ok := e.extWatchObj[ctx]
	if !ok {
		name := ctx.Obj
		if name == "" && ctx.Kind == "common" {
			name = ctx.Name
		}
		obj = py.Lower(name)
		if e.extWatchObj == nil {
			e.extWatchObj = map[*base.ModuleCtx]string{}
		}
		e.extWatchObj[ctx] = obj
	}
	if ctx.Kind == "common" {
		return ExtWatchKey{Kind: "common", Obj: obj, Proc: proc}
	}
	return ExtWatchKey{ctx.Kind, ctx.Type, obj, proc}
}

type extWatchPK struct {
	ctx  *base.ModuleCtx
	proc *bsl.Proc
}

// extWatchedProc – процедура proc модуля ctx – процедура правки (Facts.Watch). Спрашивают на каждом присваивании,
// условии и вызове прогона: ключ из четырёх строк хешировался каждый раз (~2,5% CPU отчёта, 09.11) – по указателям
// один раз на процедуру.
func (e *Engine) extWatchedProc(ctx *base.ModuleCtx, proc *bsl.Proc) bool {
	pk := extWatchPK{ctx, proc}
	w, ok := e.extWatched[pk]
	if !ok {
		w = e.extFacts.Watch[e.extWatchKey(ctx, proc.Key)]
		if e.extWatched == nil {
			e.extWatched = map[extWatchPK]bool{}
		}
		e.extWatched[pk] = w
	}
	return w
}

// extCallOut – итог вызова proc модуля ctx (параметры params, результат ret, значения параметров после вызова out) в
// журнал этапов, если это процедура правки.
func (e *Engine) extCallOut(ctx *base.ModuleCtx, proc *bsl.Proc, params []bsl.Param, ret base.Value,
	out []base.Value, st *base.State) {
	if ctx == nil || e.Trace == nil || e.Trace.Flow != nil || e.extFacts == nil || len(e.extFacts.Watch) == 0 ||
		!e.extWatchedProc(ctx, proc) {
		return
	}
	head := py.Lower(py.LStrip(proc.Text))
	head = strings.TrimPrefix(strings.TrimPrefix(head, "асинх"), "async")
	if !e.extOutRoom(ExtCallOutOf, proc.Name) {
		return
	}
	n0 := len(e.Trace.Events)
	if head = py.LStrip(head); strings.HasPrefix(head, "функция") || strings.HasPrefix(head, "function") {
		e.extOut(ExtCallOutOf, proc.Name+" · результат", ret, st)
	}
	for i, p := range params { // по номеру, не по имени: переименованный параметр – не изменение итога
		if !p.ByVal && i < len(out) && out[i] != base.Missing {
			e.extOut(ExtCallOutOf, proc.Name+" · параметр "+strconv.Itoa(i+1), out[i], st)
		}
	}
	if len(e.Trace.Events) == n0 {
		// итога, который сравнить текстом, нет (процедура без параметров, параметр – команда формы) – сам вызов:
		// новый обработчик команды, который нажатие исполняет только после правки, был «без изменений»
		e.extOutEvent(ExtCallOutOf, proc.Name+" · вызов", "да")
	}
}

// Аргумент, которого прогон не знает (поле выборки из запроса, имя элемента формы): правка меняет выражение аргумента
// («Выборка.НомерСтроки - 1» → «- 2», «Прав(Элемент.Имя, 37)» → «38»), а «вход вызова» – «неизвестно» с обеих сторон,
// отчёт был «без изменений» (бенч мутантов 45:058, 43:008). Здесь неизвестный аргумент – «неизвестно (выражение)», как
// Возврат функции правки текстом выражения (extRetSrc).

// extArgMost – символов выражения неизвестного аргумента, как у условия (extCondText).
const extArgMost = 120

// extCallIn – аргументы vals вызова proc модуля ctx (вне правки) из процедуры правки (верх стека) в журнал этапов.
func (e *Engine) extCallIn(ctx *base.ModuleCtx, proc *bsl.Proc, vals []base.Value, st *base.State) {
	if ctx == nil || e.Trace == nil || e.Trace.Flow != nil || e.extFacts == nil || len(e.extFacts.Watch) == 0 ||
		len(e.Stack) == 0 || e.extWatchedProc(ctx, proc) {
		return
	}
	name := proc.Name
	if ctx.Kind == "common" {
		// процедура общего модуля – с модулем: одноимённые процедуры библиотеки («УправлениеСвойствами» и
		// «УправлениеКонтактнойИнформацией» – обе «ПередЗаписьюНаСервере(ЭтотОбъект, ТекущийОбъект)») давали один ключ,
		// и убранный вызов одной из них был «да» с обеих сторон (бенч мутантов 9:006)
		name = ctx.Name + "." + name
	}
	f := e.Stack[len(e.Stack)-1]
	if f.Ctx == nil || f.Proc == nil || !e.extWatchedProc(f.Ctx, f.Proc) ||
		!e.extOutRoom(ExtCallInOf, name) {
		return
	}
	var xs []bsl.Expr // выражения аргументов этого вызова (CallArgs): тот же срез значений
	if len(vals) > 0 && len(e.extArgV) == len(vals) && &e.extArgV[0] == &vals[0] {
		xs = e.extArgX
	}
	n0 := len(e.Trace.Events)
	for i, v := range vals { // по номеру, как у итога вызова
		if v == base.Missing {
			continue
		}
		arg := name + " · аргумент " + strconv.Itoa(i+1)
		if xs != nil && xs[i] != nil && base.Unknown(v) {
			t := extExprText(xs[i])
			if py.Len(t) > extArgMost {
				t = py.Slice(t, 0, extArgMost-3) + "..."
			}
			e.extOutEvent(ExtCallInOf, arg, "неизвестно ("+t+")")
			continue
		}
		e.extOut(ExtCallInOf, arg, v, st)
	}
	if len(e.Trace.Events) == n0 {
		// аргументов, которые сравнить текстом, нет (форма, объект, без аргументов) – сам вызов: убранный
		// «ПодключаемыеКомандыКлиент.НачатьОбновлениеКоманд(ЭтотОбъект)» был «без изменений» (бенч мутантов 5:002)
		e.extOutEvent(ExtCallInOf, name+" · вызов", "да")
	}
}

// extOut – итог name (присваивание of) значением v: структура – по полям, остальное – extOutOne.
func (e *Engine) extOut(of, name string, v base.Value, st *base.State) {
	if c, ok := v.(*base.Coll); ok && (c.Kind == "struct" || c.Kind == "fstruct") {
		if p := st.R(c).P(); p != nil {
			for _, en := range p.All() {
				if !strings.HasPrefix(en.Name, "\x00") {
					e.extOutOne(of, name+"."+en.Name, en.V, st)
				}
			}
		}
		return
	}
	e.extOutOne(of, name, v, st)
}

// extOutOne – итог name значением v (extOutText); у таблицы значений – ещё колонки («name · колонки»): функция,
// которая строит таблицу для вызывающего (печать, загрузка, отбор), меняет её колонки, а строк при неизвестных
// данных нет с обеих сторон – отчёт был «без изменений» (бенч мутантов 37:038: цикл, который добавляет колонки
// «Имя» + Номер, «По 2» → «По 3»).
func (e *Engine) extOutOne(of, name string, v base.Value, st *base.State) {
	if s, ok := e.extOutText(v, st); ok {
		e.extOutEvent(of, name, s)
	}
	if s, ok := extVtCols(v, st); ok {
		e.extOutEvent(of, name+" · колонки", s)
	}
}

// extVtCols – имена колонок таблицы значений v через запятую, как в коде; колонок, которые прогон знает, нет или v
// не таблица – ok=false.
func extVtCols(v base.Value, st *base.State) (string, bool) {
	x, ok := v.(*base.Coll)
	if !ok || x.Kind != "p:vt" {
		return "", false
	}
	cols, ok := base.Prop(x, "колонки", nil, st).(*base.Coll)
	if !ok {
		return "", false
	}
	var names []string
	for _, c := range callsList(st.R(cols)) {
		if n, ok := base.Prop(c, "имя", nil, st).(string); ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	s := strings.Join(names, ", ")
	if st.R(cols).Partial != 0 {
		s += " и не только"
	}
	return s, true
}

// extOutText – значение итога словами; ok=false – не показывать (объект, форма, коллекция, которую текстом не
// сравнить).
func (e *Engine) extOutText(v base.Value, st *base.State) (string, bool) {
	switch x := v.(type) {
	case *base.Coll:
		switch x.Kind {
		case "array", "farray", "p:list:vl":
			vals, partial := e.ListValues(v, st)
			n := strconv.Itoa(len(vals))
			if partial {
				n = "не меньше " + n
			}
			if x.Kind == "p:list:vl" { // список значений: отметки (флажки списка) – числом
				marked := 0
				for _, it := range appearElems(st.R(x)) {
					if base.Prop(it, "пометка", false, st) == true {
						marked++
					}
				}
				if marked > 0 {
					n += ", отмечено " + strconv.Itoa(marked)
				}
			}
			return "элементов " + n + " " + e.ValueText(v, st), true
		case "p:vt":
			rows := st.R(base.VtRows(x, st))
			n := "строк " + strconv.Itoa(len(callsList(rows)))
			if rows.Partial != 0 {
				n = "строк базы и ещё " + strconv.Itoa(len(callsList(rows)))
			}
			return n, true
		}
		return "", false
	case *base.Sp, *base.Item:
		return "", false
	}
	return e.Trace.Value(v), true
}

// extOutMost – событий одного присваивания журнала («итог вызова», «присвоено правкой», ...) за прогон: в цикле и
// рекурсии процедуры правки событие – каждое исполнение (рекурсия по дереву метаданных – миллионы событий, сервис
// упирался в предел памяти); значения факта – первые extOutMost, дальше – нет.
const extOutMost = 32

// extOutRoom – у присваивания of name журнала ещё есть место (extOutMost); засчитывает его.
func (e *Engine) extOutRoom(of, name string) bool {
	t := e.Trace
	if t.extOutN == nil {
		t.extOutN = map[string]int{}
	}
	k := of + "\x00" + name
	if t.extOutN[k] >= extOutMost {
		return false
	}
	t.extOutN[k]++
	return true
}

// extOutEvent – присваивание of («итог вызова», «вход вызова») name с текстом значения s.
func (e *Engine) extOutEvent(of, name, s string) {
	e.Trace.event("attr", e.CurLine, NewDict("of", of, "name", name, "v", s), nil)
}

// Функция правки возвращает значение, которого прогон не знает (строка из неизвестных данных: номер телефона без
// префикса страны), а правка меняет, какой Возврат сработает («Если П = "7" ИЛИ П = "8"» → «И»): результат –
// «неизвестно» с обеих сторон, отчёт был «без изменений» (бенч мутантов 37:015). Здесь у такого Возврат функции правки
// – «итог вызова · Процедура · возврат» текстом выражения: на переборе значений (П = "7") стороны возвращают разное.

// extRetSrc – Возврат x функции правки (верх стека) со значением v, которого текстом не сравнить, – в журнал этапов.
func (e *Engine) extRetSrc(x bsl.Expr, v base.Value) {
	switch v.(type) {
	case *base.Some, *base.Maybe:
	default:
		if !base.Unknown(v) {
			return
		}
	}
	proc, ok := e.extWatchedTop()
	if !ok || !e.extOutRoom(ExtCallOutOf, proc+" · возврат") {
		return
	}
	e.extOutEvent(ExtCallOutOf, proc+" · возврат", extExprText(x))
}
