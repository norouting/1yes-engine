// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"math/big"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Присвоено правкой: процедура правки ставит свойство или элемент объекта, которого прогон дальше не видит (строка
// таблицы, которую уносят в ДополнительныеСвойства, элемент формы по имени из данных, параметры диалога, отбор
// компоновки, команда формы), переменную модуля (флаг объекта на время записи) или локальную переменную, которая
// дальше идёт туда, где прогон её не различает (текст сообщения при неизвестных данных, флаг цикла по строкам базы,
// шрифт оформления), – убранное или перевёрнутое присваивание было «без изменений». Здесь каждое присваивание
// процедуры правки – присваивание журнала этапов «Процедура · Получатель.Свойство» (как в коде) значением, как у итога
// вызова (структура – по полям; объект, форма – «да»): пункт отчёта, только когда больше ничего не видно (flows:
// extBehind).

// ExtSetOf – присваивание журнала этапов: присваивание процедуры правки («Процедура · Получатель.Свойство»).
const ExtSetOf = "присвоено правкой"

// extWatchedTop – процедура верха стека – процедура правки; её имя.
func (e *Engine) extWatchedTop() (string, bool) {
	if e.Trace == nil || e.Trace.Flow != nil || e.extFacts == nil || len(e.extFacts.Watch) == 0 ||
		len(e.Stack) == 0 {
		return "", false
	}
	f := e.Stack[len(e.Stack)-1]
	if f.Ctx == nil || f.Proc == nil || !e.extWatchedProc(f.Ctx, f.Proc) {
		return "", false
	}
	return f.Proc.Name, true
}

// extSet – присваивание target = x (значение v) в процедуре правки – в журнал этапов.
func (e *Engine) extSet(target, x bsl.Expr, v base.Value, st *base.State) {
	proc, ok := e.extWatchedTop()
	if !ok {
		return
	}
	name := proc + " · " + extExprText(target)
	if !e.extOutRoom(ExtSetOf, name) {
		return
	}
	if t, ok := extNewText(x); ok {
		e.extOutEvent(ExtSetOf, name, t)
		return
	}
	call, isCall := e.extCallText(x, extRootKey(target), st)
	if isCall && e.extPartial(v, st) {
		e.extOutEvent(ExtSetOf, name, call)
		return
	}
	n0 := len(e.Trace.Events)
	e.extOut(ExtSetOf, name, v, st)
	if len(e.Trace.Events) == n0 {
		if !isCall {
			call = "да" // значение текстом не сравнить (объект, форма)
		}
		e.extOutEvent(ExtSetOf, name, call)
	}
}

// Объект платформы, текст которого – только тип (шрифт, цвет, описание типов, рамка), – одно и то же с обеих сторон:
// перевёрнутый аргумент «Новый Шрифт(, 9, Истина)» был «без изменений» (бенч мутантов 2:011). Объект, который создаёт
// конструктор из одних констант, определяют сами константы: такое присваивание – текстом конструктора.

// extNewText – текст «Новый Тип(аргументы)» выражения x: конструктор, аргументы которого – константы, пропуски и такие
// же конструкторы.
func extNewText(x bsl.Expr) (string, bool) {
	n, ok := x.(*bsl.New)
	if !ok || !extConstArgs(n.Args) {
		return "", false
	}
	t := extExprText(n)
	if r, size := utf8.DecodeRuneInString(n.Type); unicode.IsLower(r) {
		t = strings.Replace(t, n.Type, string(unicode.ToUpper(r))+n.Type[size:], 1)
	}
	return t, true
}

// extMetaRoots – менеджеры, у которых «Менеджер.Тип.Имя» – значение перечисления или предопределённое.
var extMetaRoots = map[string]bool{"перечисления": true, "enums": true, "справочники": true, "catalogs": true,
	"планывидовхарактеристик": true, "chartsofcharacteristictypes": true, "планысчетов": true,
	"chartsofaccounts": true, "планывидоврасчета": true, "chartsofcalculationtypes": true}

// extConstArgs – аргументы конструктора – константы, пропуски и конструкторы из констант.
func extConstArgs(args []bsl.Expr) bool {
	for _, a := range args {
		if a != nil && !extConstArg(a) {
			return false
		}
	}
	return true
}

// extConstArg – x – константа (и с минусом), значение перечисления, предопределённое или конструктор из констант.
func extConstArg(x bsl.Expr) bool {
	switch y := x.(type) {
	case *bsl.C, *bsl.D, *bsl.Null:
		return true
	case *bsl.M:
		m, ok := y.X.(*bsl.M)
		if !ok {
			return false
		}
		n, ok := m.X.(*bsl.N)
		return ok && extMetaRoots[n.Key]
	case *bsl.Neg:
		_, ok := y.X.(*bsl.C)
		return ok
	case *bsl.New:
		return extConstArgs(y.Args)
	}
	return false
}

// Итог вызова, который прогон текстом не знает (строки дерева, найденные по отбору, выборка) или знает не весь
// (строки из базы: «элементов не меньше 0»), с константой в аргументах – «Узел.Строки.НайтиСтроки(Отбор, Истина)»:
// перевёрнутый флаг (включать подчинённые) или другая константа отбора были «без изменений» – один и тот же текст с
// обеих сторон (бенч мутантов 3:007, 5:043, 3:031). Такое присваивание – текстом вызова, как вызвано правкой:
// аргументы текстом кода.

//
// То же, когда в аргументе – локальная переменная процедуры с известным простым значением: два поиска подряд
// «НайтиСтроки(Новый Структура("ТипСериализации", ТипСериализации))» с разными значениями переменной – один и тот же
// текст, и убранный второй поиск (видимость считается по строкам первого) был «без изменений» (бенч мутантов 2:013).
// Такое имя в тексте вызова – его значением, как константа; кроме имени, которому присваивают (его значение – уже
// новое).

//
// То же у свойства итога вызова: «Состояние = РегистрыСведений.Состояния.ПолучитьПоследнее(ТекущаяДата(), Новый
// Структура("Объект", Основание.Объекты[0].Объект)).Состояние» – другая строка основания в отборе среза была «без
// изменений»: реквизит неизвестен с обеих сторон (бенч мутантов 06.11, набор 28:018). Свойство итога – текстом вызова и
// свойства.

// То же, когда в аргументе – реквизит объекта («Объект.Вид») или элемент по номеру («Части[0]»), и когда вызов – под
// «Не», сравнением, сложением строк и другими операциями: «Видимость = НЕ Виды.Найти(Объект.Вид) = Неопределено» с
// другим реквизитом в поиске было «без изменений» – массив из константы базы, итог неизвестен с обеих сторон (бенч
// мутантов 38:029; другой номер части имени в аргументе – 38:018; заголовок элемента «"(" + Строка(Объект.Сумма) + ...»
// с другим реквизитом – 32:019). Реквизит и элемент – текстом кода, выражение – целиком.

// extCallText – текст вызова x (и свойства его итога: «Вызов(...).Свойство»), у которого среди аргументов есть
// константа, конструктор из констант, реквизит объекта или локальная переменная (не skip) с известным простым
// значением – она значением; вызовы под операциями («Не», «И», сравнение, сложение, «?(...)») – текстом всего
// выражения.
func (e *Engine) extCallText(x bsl.Expr, skip string, st *base.State) (string, bool) {
	switch x.(type) {
	case *bsl.Not, *bsl.Neg, *bsl.Op, *bsl.And, *bsl.Or, *bsl.Cond:
		full, hit := extExprText(x), false
		for _, c := range extOpCalls(x, nil) {
			if t, ok := e.extCallText(c, skip, st); ok {
				full, hit = strings.Replace(full, extExprText(c), t, 1), true
			}
		}
		return full, hit
	}
	props := ""
	for {
		m, ok := x.(*bsl.M)
		if !ok {
			break
		}
		props, x = "."+m.Name+props, m.X
	}
	f, ok := x.(*bsl.F)
	if !ok {
		return "", false
	}
	parts, hit := make([]string, len(f.Args)), false
	for i, a := range f.Args {
		if a == nil {
			continue
		}
		if t, ok := e.extArgText(a, skip, st); ok {
			parts[i], hit = t, true
		} else {
			parts[i] = extExprText(a)
		}
	}
	if !hit {
		return "", false
	}
	return extExprText(f.Fn) + "(" + strings.Join(parts, ", ") + ")" + props, true
}

// То же, когда константа – значение перечисления или предопределённое («Перечисления.Типы.Почта») и когда у
// конструктора отбора есть и неизвестный аргумент: «НайтиСтроки(Новый Структура("Тип,Вид", Перечисления.Типы.Почта,
// Вид))» с другим значением перечисления было «без изменений» – отбор не текстом, раз Вид неизвестен (бенч мутантов
// 06.11, набор 26:056). Неизвестный аргумент конструктора – текстом кода, как аргумент вызова.

// extArgText – текст аргумента x: константа, реквизит объекта, элемент по номеру-константе и конструктор из констант
// – как в коде, локальная переменная (не skip) с известным простым значением – значением, конструктор, где есть те
// или другие, – так же, остальные его аргументы – текстом кода; ok=false – иначе.
func (e *Engine) extArgText(x bsl.Expr, skip string, st *base.State) (string, bool) {
	switch y := x.(type) {
	case *bsl.N:
		if y.Key == skip || st.NFrames() == 0 {
			return "", false
		}
		if v, ok := st.Frame().Get(y.Key); ok && extSimple(v) {
			return ValueText(e, v), true
		}
		return "", false
	case *bsl.New:
		parts, hit := make([]string, len(y.Args)), false
		for i, a := range y.Args {
			if a == nil {
				continue
			}
			if t, ok := e.extArgText(a, skip, st); ok {
				parts[i], hit = t, true
			} else {
				parts[i] = extExprText(a)
			}
		}
		return "Новый " + y.Type + "(" + strings.Join(parts, ", ") + ")", hit
	}
	if extConstArg(x) || extObjAttr(x) {
		return extExprText(x), true
	}
	if y, ok := x.(*bsl.I); ok && extConstArg(y.Index) { // элемент по номеру-константе
		return extExprText(x), true
	}
	return "", false
}

// extOpCalls – вызовы и свойства (операнды, которые не операции) выражения x под операциями – к out.
func extOpCalls(x bsl.Expr, out []bsl.Expr) []bsl.Expr {
	switch y := x.(type) {
	case *bsl.Not:
		return extOpCalls(y.X, out)
	case *bsl.Neg:
		return extOpCalls(y.X, out)
	case *bsl.Op:
		return extOpCalls(y.B, extOpCalls(y.A, out))
	case *bsl.And:
		return extOpCalls(y.B, extOpCalls(y.A, out))
	case *bsl.Or:
		return extOpCalls(y.B, extOpCalls(y.A, out))
	case *bsl.Cond:
		return extOpCalls(y.Else, extOpCalls(y.Then, extOpCalls(y.If, out)))
	case *bsl.F, *bsl.M:
		return append(out, x)
	}
	return out
}

// extObjAttr – x – реквизит объекта: «Объект.Реквизит», «ЭтотОбъект.Реквизит».
func extObjAttr(x bsl.Expr) bool {
	m, ok := x.(*bsl.M)
	if !ok {
		return false
	}
	n, ok := m.X.(*bsl.N)
	return ok && (n.Key == "объект" || n.Key == "object" || n.Key == "этотобъект" || n.Key == "thisobject")
}

// extSimple – v – простое значение, которое текстом сравнимо: Неопределено, строка, число, дата, булево, значение
// перечисления, предопределённое, пустая ссылка.
func extSimple(v base.Value) bool {
	switch x := v.(type) {
	case nil, string, bool, int64, float64, *big.Int, *base.Date:
		return true
	case *base.Ref:
		return x.Kind == "enum" || x.Kind == "predef" || x.Kind == "empty"
	}
	return false
}

// extRootKey – ключ имени, с которого начинается получатель присваивания x («С.Основной» → «с»); "" – не имя.
func extRootKey(x bsl.Expr) string {
	for {
		switch y := x.(type) {
		case *bsl.N:
			return y.Key
		case *bsl.M:
			x = y.X
		case *bsl.I:
			x = y.X
		default:
			return ""
		}
	}
}

// extPartial – значение v известно не целиком: неизвестно или коллекция, строки которой знает только база.
func (e *Engine) extPartial(v base.Value, st *base.State) bool {
	if base.Unknown(v) {
		return true
	}
	c, ok := v.(*base.Coll)
	if !ok {
		return false
	}
	switch c.Kind {
	case "array", "farray", "p:list:vl":
		_, partial := e.ListValues(v, st)
		return partial
	case "p:vt":
		return st.R(base.VtRows(c, st)).Partial != 0
	}
	return false
}
