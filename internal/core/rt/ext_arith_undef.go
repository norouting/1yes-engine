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

// Неопределено в арифметике, условии и обращении к свойству: переменная процедуры до первого присваивания –
// Неопределено, и «Сумма = Сумма + X» без «Сумма = 0» выше у 1С – исключение платформы «Преобразование значения к типу
// Число не может быть выполнено», «Если Найдено Тогда» без «Найдено = Ложь» – «... к типу Булево ...»,
// «Массив.Добавить(X)» без «Массив = Новый Массив» – «Значение не является значением объектного типа (Добавить)»,
// «Для Каждого Строка Из Строки» без «Строки = ...НайтиСтроки(...)» – «Итератор для значения не определен»: путь
// обрывается. У Python результат – неизвестное значение (условие – обе ветки), путь шёл дальше, и правка, убравшая
// начальное значение счётчика, суммы, флага или коллекции, была «без изменений». Только «забыли присвоить»: локальная
// переменная (не параметр), которой текстом выше этой строки ничего, кроме Неопределено, не присваивают, и которая
// Неопределено на всех путях. Поле структуры, реквизит, переменная модуля, параметр и Неопределено из вычисления выше
// (Найти ничего не нашёл – а прогон мог не знать строк таблицы) – нет. «Строка + Неопределено» – соединение строк, не
// исключение. Внутри Попытка – ничего.

// ExtNotNumber – текст исключения платформы при арифметике с Неопределено.
const ExtNotNumber = "Преобразование значения к типу Число не может быть выполнено"

// ExtNotBool – текст исключения платформы при условии со значением Неопределено.
const ExtNotBool = "Преобразование значения к типу Булево не может быть выполнено"

// extCond – значение v условия x (Если, Пока, ?(...), НЕ, И, ИЛИ); x – локальная переменная со значением Неопределено
// – исключение платформы.
func (e *Engine) extCond(x bsl.Expr, v base.Value, st *base.State) base.Value {
	if base.Ext && v == nil && e.extUndefLocal(x, st) {
		e.extRaise(ExtNotBool)
	}
	return v
}

// extRaise – исключение платформы text на текущей строке: путь обрывается.
func (e *Engine) extRaise(text string) {
	e.Trace.Raise(OptStr{V: text, Ok: true}, e.CurLine, false)
	panic(&base.Raise{What: text})
}

// ExtNoIterator – текст исключения платформы при обходе «Для Каждого» значения Неопределено.
const ExtNoIterator = "Итератор для значения не определен"

// extEachUndef – коллекция x обхода «Для Каждого» со значением v: x – локальная переменная со значением Неопределено
// – исключение платформы. Так же – известная ссылка и Булево: у 1С их не обходят («Для Каждого Стр Из Объект.Ссылка» –
// исключение), у Python – неизвестные строки, и правка, которая подставила в обход реквизит-ссылку или реквизит-флаг
// вместо табличной части, шла «без изменений» (бенч мутантов 29:059). Строка – нет: «заполнено» данных
// контекста места – заглушка значения неизвестного типа (ДополнительныеСвойства.ТаблицаИнтересов), а не строка
// (ретро-скан Клиент1 06.11).
func (e *Engine) extEachUndef(x bsl.Expr, v base.Value, st *base.State) {
	if v == nil && e.extUndefLocal(x, st) {
		e.extRaise(ExtNoIterator)
	}
	switch v.(type) {
	case *base.Ref, bool:
		if e.extMissingOn("\x00обход") {
			e.extRaise(ExtNoIterator)
		}
	}
}

// ExtNotObject – начало текста исключения платформы при свойстве или методе значения Неопределено.
const ExtNotObject = "Значение не является значением объектного типа"

// extNotObject – свойство или метод name (как в коде) выражения x со значением Неопределено: x – локальная переменная –
// исключение платформы.
func (e *Engine) extNotObject(x bsl.Expr, name string, st *base.State) {
	if e.extUndefLocal(x, st) {
		e.extRaise(ExtNotObject + " (" + name + ")")
	}
}

// extArithUndef – исключение платформы, если операнд арифметики x – локальная переменная со значением Неопределено
// (a, b – значения операндов).
func (e *Engine) extArithUndef(x *bsl.Op, a, b base.Value, st *base.State) {
	switch x.Sign {
	case "+", "-", "*", "/", "%":
	default:
		return
	}
	bad := a == nil && e.extUndefLocal(x.A, st)
	if !bad && b == nil && e.extUndefLocal(x.B, st) {
		_, date := a.(*base.Date)
		bad = x.Sign != "+" || base.Num(a) || date // слева строка или неизвестное – может быть соединение строк
	}
	if bad {
		e.extRaise(ExtNotNumber)
	}
}

// extUndefLocal – x – локальная переменная текущей процедуры (не параметр) со значением Неопределено, которой выше
// текущей строки значения не присваивают, проверка на пути включена.
func (e *Engine) extUndefLocal(x bsl.Expr, st *base.State) bool {
	n, ok := x.(*bsl.N)
	if !ok || !e.extMissingOn(n.Key) || st.NFrames() == 0 {
		return false
	}
	if v, ok := stmtTop(st).Get(n.Key); !ok || v != nil {
		return false
	}
	fr := e.Stack[len(e.Stack)-1]
	p := fr.Proc
	if p == nil {
		return false
	}
	if s, ok := extObjSpecOf(fr.Ctx); ok && s.props[n.Key] {
		// свойство объекта у платформы, которого нет в метаданных (у задачи – Выполнена, БизнесПроцесс, у
		// бизнес-процесса – Стартован): у порта – переменная процедуры, у 1С – реквизит, а не «забыли присвоить»
		return false
	}
	ast, err := p.AST()
	if err != nil {
		return false
	}
	for _, q := range ast.Params {
		if q.Key == n.Key {
			return false
		}
	}
	first, ok := extFirstSet(ast)[n.Key]
	return !ok || first >= e.CurLine
}

// extFirstSets – строка первого присваивания (не Неопределено) переменной процедуры и переменной цикла: по разобранной
// процедуре.
var extFirstSets sync.Map // *bsl.ProcAST → map[string]int

// extFirstSet – переменная → строка первого текстом присваивания ей значения (не литерала Неопределено) или цикла по
// ней. Неопределено, которое пришло из присваивания выше (Найти ничего не нашёл, ветка, которую прогон счёл
// неисполненной), – вывод прогона по данным, а не «забыли присвоить»: такие исключение не дают.
func extFirstSet(ast *bsl.ProcAST) map[string]int {
	if got, ok := extFirstSets.Load(ast); ok {
		return got.(map[string]int)
	}
	out := map[string]int{}
	set := func(key string, line int) {
		if was, ok := out[key]; !ok || line < was {
			out[key] = line
		}
	}
	var walk func(b bsl.Block)
	walk = func(b bsl.Block) {
		for _, x := range b {
			switch s := x.(type) {
			case *bsl.Set:
				if n, ok := s.Target.(*bsl.N); ok && !extUndefLit(s.Value) {
					set(n.Key, s.At)
				}
			case *bsl.If:
				for _, br := range s.Branches {
					walk(br.Body)
				}
				walk(s.Else)
			case *bsl.Each:
				set(py.Lower(s.Var), s.At)
				walk(s.Body)
			case *bsl.For:
				set(py.Lower(s.Var), s.At)
				walk(s.Body)
			case *bsl.While:
				walk(s.Body)
			case *bsl.Try:
				walk(s.Body)
				walk(s.Except)
			}
		}
	}
	walk(ast.Body)
	got, _ := extFirstSets.LoadOrStore(ast, out)
	return got.(map[string]int)
}
