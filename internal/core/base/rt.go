// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import "github.com/1yes-pro/engine/internal/py"

// Константы исполнения (имена – как в Python, без подчёркивания).
const (
	MaxSteps    = 2_000_000
	MaxDepth    = 40
	MaxIter     = 1000
	MaxUnsure   = 8 // итераций «Пока», на которых выход решают неизвестные данные, до прохода с неизвестными
	MaxRestarts = 5 // повторов исполнения формы из-за вложенных вызовов вне бюджета; дальше – вложенные с копией
	// MoveBudgetX – режим движений: бюджет события проведения верхнего уровня во столько раз больше.
	MoveBudgetX   = 10
	SampleBudgetX = 4  // режим примерных данных: бюджеты во столько раз больше
	BaseBudgetX   = 10 // пример мастера: код создания базы – бюджеты во столько раз больше
	// DeepShare – пример мастера: вызову глубже уровней Budgets – такая доля оставшегося у вызывающего.
	DeepShare     = 0.5
	SrcCandidates = 8  // пример мастера: кандидатов у решения – последние прочитанные до него источники
	DcDepth       = 6  // пример мастера: уровней рекурсивной связи наборов при компоновке
	RegMax        = 50 // пример мастера: примерных записей регистра на запрос
	RegDays       = 10 // пример мастера: отбор регистра по дате диапазоном – записей равномерно по дням
	DemandMax     = 30 // пример мастера: записей в наборе по требованию кода
	// TickHandlerMax – пример мастера: строк, по флажкам которых аналитик щёлкает с обработчиком (tick_rows).
	TickHandlerMax = 50
	CopyUnit       = 25 // скопированных и слитых тел коллекций на единицу работы (шаг – единица)
	LocMax         = 256
	VtCols         = 64
	// ConcatVariants – СтрСоединить массива с элементами «может быть» (MECH maybe): вариантов строки не больше.
	ConcatVariants = 16
	bigTD          = 64
)

// BigTD – _BIG_TD: описание типов больше стольких имён – большое: его типы (Типы(), СодержитТип) – общий список и
// множество имён (TdParts).
const BigTD = bigTD

// Budgets – работа на вызов другого модуля из модуля формы и на вызовы внутри него по уровням вложенности.
var Budgets = [4]int{180_000, 45_000, 15_000, 6_000}

// SampleTree – пример мастера: записей иерархического справочника по уровням.
var SampleTree = [3]int{3, 2, 2}

// Mech – механизмы платформы и исполнителя, которые меняют результат и включаются по отдельности (MECH): platform,
// maybe, fields, exec, session, repeat. По умолчанию выключены; режим движений включает MoveMech.
type Mech struct{ Platform, Maybe, Fields, Exec, Session, Repeat bool }

// MechNames – имена механизмов, как в MECH.
var MechNames = []string{"platform", "maybe", "fields", "exec", "session", "repeat"}

// Get – MECH[name].
func (m *Mech) Get(name string) bool { return *m.ptr(name) }

// Set – set_mech(name, on) без разбора: exec меняет и разбор «Выполнить Строка» (bsl) – это забота вызывающего (ключ
// кеша разбора – с флагом exec, docs/interpreter.md).
func (m *Mech) Set(name string, on bool) { *m.ptr(name) = on }

func (m *Mech) ptr(name string) *bool {
	switch name {
	case "platform":
		return &m.Platform
	case "maybe":
		return &m.Maybe
	case "fields":
		return &m.Fields
	case "exec":
		return &m.Exec
	case "session":
		return &m.Session
	case "repeat":
		return &m.Repeat
	}
	panic("KeyError: " + name)
}

// Mix – режим примерных данных, слияние путей (_MIX): Pick – по разошедшимся известным значениям взят путь «Иначе»,
// Fill – неизвестное второго пути заполнено известным значением первого; Else – слияние повторяется по пути «Иначе».
type Mix struct{ Pick, Fill, Else bool }

// Rt – глобальное состояние base.py одного прогона (в Python – переменные модуля, общие на процесс): механизмы,
// счётчики меток, учёт копирования, оптимизм режима примерных данных, водяной знак повтора вызова, разделение по
// возвратам, кеши описаний типов. Один прогон – одна Rt; прогоны в разных горутинах – разные Rt.
type Rt struct {
	Mech Mech
	// Copied – тела коллекций, скопированные при записи и слитые при слиянии путей (учёт работы, _copied).
	Copied int64
	tok    int64 // _tok: метки путей
	// Tok – метка пути, который сейчас исполняется: новые коллекции – его (_TOK).
	Tok int64
	// Optimistic – режим примерных данных: при слиянии неизвестное уступает известному (_OPTIMISTIC).
	Optimistic bool
	uid        int64
	// LastUID – uid последней созданной коллекции (_LASTUID).
	LastUID int64
	// WM – повтор вызова: коллекции с uid ≤ WM[0] созданы до вызова; запись в такую – WM[1]++ (_WM).
	WM  [2]int64
	gen int64 // _gen: версии словарей пути
	seq int64 // _seq: порядок записи элементов
	Mix Mix
	// разделение по возвратам (split_epoch): uid объектов первого повтора – (a, b], второго – (b, c]
	splitA []int64
	splitE [][3]int64
	tdMemo map[string]tdHit
	tdType map[seqID]tdParts
	// qSources – _Q_SOURCES: текст пакета → источники без параметров, которые он не создаёт сам
	qSources map[string][]string
	low      map[string]string   // LowerKey
	tdSeen   map[string]struct{} // typedesc: повторы имён большого описания (очищается на каждый вызов)
	mg       Merge               // JoinMerge: слияние значений путей – одно на прогон
	mgTop    Merger              // mg.Top
}

// lowMax – LowerKey помнит не больше стольких ключей (ключ, собранный в цикле, не раздувает память).
const lowMax = 1 << 14

// LowerKey – py.Lower ключа структуры с памятью прогона: ключи – литералы кода, одни и те же на каждом проходе
// (Вставить, Свойство), а Lower имени с заглавной – новая строка.
func (rt *Rt) LowerKey(s string) string {
	if low, ok := rt.low[s]; ok {
		return low
	}
	low := py.Lower(s)
	if len(rt.low) < lowMax {
		if rt.low == nil {
			rt.low = map[string]string{}
		}
		rt.low[s] = low
	}
	return low
}

// lowerIn – py.Lower имени с памятью прогона пути st (без пути – без памяти).
func lowerIn(st *State, s string) string {
	if st != nil && st.Rt != nil {
		return st.Rt.LowerKey(s)
	}
	return py.Lower(s)
}

// NewRt – состояние нового прогона (механизмы выключены).
func NewRt() *Rt {
	return &Rt{tdMemo: map[string]tdHit{}, tdType: map[seqID]tdParts{}, qSources: map[string][]string{}}
}

// NextTok – next(_tok).
func (rt *Rt) NextTok() int64 { rt.tok++; return rt.tok }

// NextGen – next(_gen).
func (rt *Rt) NextGen() int64 { rt.gen++; return rt.gen }

// NextSeq – next(_seq).
func (rt *Rt) NextSeq() int64 { rt.seq++; return rt.seq }

// NextUID – next(_uid) без коллекции: номер нового УникальногоИдентификатора («#N»); LastUID не меняется (_LASTUID
// Python ставит только Coll).
func (rt *Rt) NextUID() int64 { rt.uid++; return rt.uid }

// SplitEpoch – split_epoch(a, b, c).
func (rt *Rt) SplitEpoch(a, b, c int64) {
	if c > b && b > a {
		if len(rt.splitA) > 200_000 {
			rt.splitA = append(rt.splitA[:0:0], rt.splitA[100_000:]...)
			rt.splitE = append(rt.splitE[:0:0], rt.splitE[100_000:]...)
		}
		rt.splitA = append(rt.splitA, a)
		rt.splitE = append(rt.splitE, [3]int64{a, b, c})
	}
}

// splitTwins – _split_twins: x и y – два дескриптора одного объекта двух исходов разделения по возвратам.
func (rt *Rt) splitTwins(x, y *Coll) bool {
	u, v := x.UID, y.UID
	if u > v {
		u, v = v, u
	}
	// bisect_left(_SPLIT_A, u) - 1
	lo, hi := 0, len(rt.splitA)
	for lo < hi {
		mid := (lo + hi) / 2
		if rt.splitA[mid] < u {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	i := lo - 1
	if i < 0 {
		return false
	}
	e := rt.splitE[i]
	return e[0] < u && u <= e[1] && e[1] < v && v <= e[2]
}

// JvStrict – _jv_strict: слияние свойств элементов формы без оптимизма режима примерных данных.
func (rt *Rt) JvStrict(x, y Value) Value {
	if !rt.Optimistic {
		return rt.Jv(x, y)
	}
	rt.Optimistic = false
	defer func() { rt.Optimistic = true }()
	return rt.Jv(x, y)
}
