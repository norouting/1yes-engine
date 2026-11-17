// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/witness.py: различающие значения правки – изменённые условия и значения процедуры (до и после
// правки), перебором малых доменов: при каких значениях правка решает иначе и равносильна ли она прежнему коду на
// перебранных значениях.
//
// Зачем: контекст вне формы исполняется на своих данных, где условие правки до и после решается одинаково
// «неизвестно», а изменённое значение до и после – «неизвестно»: разницы прогоны не видят, хотя правка исполнена.
// Перебор находит значения, которые её дают: реквизит объекта модуля и колонку его табличной части – входом
// контекста (impact), остальное – примером в отчёте. Без исполнения и сети; функции – чистые (тексты модулей на
// входе, разбор – из потокобезопасного кеша ядра), их можно звать параллельно.
//
// Порядок значений домена в Python – порядок set подсказок (хеши строк, PYTHONHASHSEED): здесь подсказки
// перебираются по возрастанию канонического ключа (wHintKey); стенд ставит Python тот же порядок (PYBUGS.md).
package flows

import (
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	wDomain   = 6    // значений на имя
	wCases    = 4096 // вариантов значений на изменение
	wExamples = 2    // входов контекста на изменение (разные значения реквизитов)
	wSrcLines = 8    // строк исходника в тексте изменения: условие – до «Тогда», значение – до «;»
)

var (
	wManagers = map[string]string{"перечисления": "Перечисление", "enums": "Перечисление",
		"справочники": "Справочник", "catalogs": "Справочник",
		"планывидовхарактеристик": "ПланВидовХарактеристик", "chartsofcharacteristictypes": "ПланВидовХарактеристик",
		"планысчетов": "ПланСчетов", "chartsofaccounts": "ПланСчетов"}
	wPredef = map[string]string{"перечисление": "перечисления", "справочник": "справочники",
		"планвидовхарактеристик": "планывидовхарактеристик", "плансчетов": "планысчетов"}
	wSysEnums = setOf("режимзаписидокумента", "режимпроведениядокумента", "виддвижениянакопления",
		"виддвижениябухгалтерии", "статуссообщения", "documentwritemode", "documentpostingmode",
		"accumulationrecordtype", "accountingrecordtype")
	wNumFuncs  = setOf("окр", "round", "цел", "int", "макс", "max", "мин", "min", "число", "number")
	wCounts    = setOf("количество", "count") // Количество() коллекции: целое не меньше нуля
	wDateFuncs = map[string]string{"началодня": "000000", "begofday": "000000", "конецдня": "235959",
		"endofday": "235959"}
	wSrcEnd = map[string]*pyre.Regexp{
		"условие":  pyre.MustCompile(`(?<!\w)(?:Тогда|Then|Цикл|Do)\s*(?://.*)?$`, pyre.I),
		"выход":    pyre.MustCompile(`(?<!\w)(?:Тогда|Then)\s*(?://.*)?$`, pyre.I),
		"значение": pyre.MustCompile(`;\s*(?://.*)?$`, 0),
		"оператор": pyre.MustCompile(`(?:;|(?<!\w)(?:Тогда|Then|Цикл|Do))\s*(?://.*)?$`, pyre.I),
	}
)

func setOf(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// ---------- значения перебора ----------
//
// Значение – any: nil (Неопределено), bool, int64 и *big.Int (int Python), float64, string, *wItem (значение
// перечисления, предопределённое, системное перечисление, Тип(...) – по тексту), *wOpaque (EMPTY, FILLED, OTHER),
// wDate.

// wItem – значение по тексту: равны значения с одним ключом.
type wItem struct{ key, text string }

// wOpaque – заполненное значение, какое – неважно: равны только одноимённые (три экземпляра ниже).
type wOpaque struct{ tag string }

// wDate – дата ГГГГММДДччммсс.
type wDate struct{ s string }

var (
	wEmpty  = &wOpaque{""} // пустое значение ссылки, даты, строки
	wFilled = &wOpaque{"заполнено"}
	wOther  = &wOpaque{"иное"} // заполнено, но не то, с чем сравнивают
	wDay    = wDate{"20240115000000"}
	wDayTm  = wDate{"20240115153000"}
)

// wMiss – _MISS: не константа (не допущение, не данные).
type wMissT struct{}

var wMiss any = wMissT{}

// wKey – bsl.expr_key: ключ свободного имени и сравнения операторов – тот же, что у допущений ядра.
func wKey(e bsl.Expr) string { return exprKey(e) }

// wShow – свободное имя (и выражение аргумента вызова) текстом, как в коде: регистр исходника, константы – как в 1С.
func wShow(e bsl.Expr) string {
	if c := wConst(e); c != wMiss {
		return wText(c)
	}
	switch x := e.(type) {
	case *bsl.N:
		return x.Name
	case *bsl.M:
		return wShow(x.X) + "." + x.Name
	case *bsl.I:
		return wShow(x.X) + "[" + wKey(x.Index) + "]"
	case *bsl.F:
		parts := make([]string, len(x.Args))
		for i, a := range x.Args {
			if a != nil {
				parts[i] = wShow(a)
			}
		}
		return wShow(x.Fn) + "(" + strings.Join(parts, ", ") + ")"
	case *bsl.Not:
		return "НЕ " + wShow(x.X)
	case *bsl.Neg:
		return "-" + wShow(x.X)
	case *bsl.And:
		return wShow(x.A) + " И " + wShow(x.B)
	case *bsl.Or:
		return wShow(x.A) + " ИЛИ " + wShow(x.B)
	case *bsl.Op:
		return wShow(x.A) + " " + x.Sign + " " + wShow(x.B)
	}
	return wKey(e)
}

// ---------- ключи операторов ----------

func wBK(block bsl.Block) string {
	parts := make([]string, len(block))
	for i, s := range block {
		parts[i] = wSK(s)
	}
	return strings.Join(parts, ";")
}

// wSK – оператор → текст без номеров строк.
func wSK(s bsl.Stmt) string {
	switch x := s.(type) {
	case *bsl.Set:
		return wKey(x.Target) + "=" + wKey(x.Value)
	case *bsl.Call:
		return "вызов " + wKey(x.X)
	case *bsl.If:
		parts := make([]string, len(x.Branches))
		for i, br := range x.Branches {
			parts[i] = wKey(br.Cond) + ":" + wBK(br.Body)
		}
		return "если " + strings.Join(parts, "|") + "|иначе:" + wBK(x.Else)
	case *bsl.Each:
		return "каждого " + x.Var + " из " + wKey(x.Coll) + ":" + wBK(x.Body)
	case *bsl.For:
		return "для " + x.Var + "=" + wKey(x.From) + " по " + wKey(x.To) + ":" + wBK(x.Body)
	case *bsl.While:
		return "пока " + wKey(x.Cond) + ":" + wBK(x.Body)
	case *bsl.Try:
		return "попытка " + wBK(x.Body) + " исключение " + wBK(x.Except)
	case *bsl.Ret:
		return "ret " + wKey(x.X)
	case *bsl.Raise:
		return "raise " + wKey(x.X)
	case *bsl.Var:
		return "перем " + strings.Join(x.Names, ",")
	case *bsl.Cont:
		return "cont"
	case *bsl.Brk:
		return "brk"
	}
	panic("witness: оператор неизвестного вида")
}

// wConst – константа выражения (*wItem, wEmpty, литерал) | wMiss – не константа.
func wConst(e bsl.Expr) any {
	switch x := e.(type) {
	case *bsl.C:
		return x.V
	case *bsl.D:
		if strings.Trim(x.Digits, "0") != "" {
			return wDate{x.Digits}
		}
		return wEmpty
	case *bsl.N:
		if base.Ext {
			if it := extSelfItem(x); it != nil {
				return it // (base.Ext) ЭтотОбъект – сам модуль: ext_witness_self.go
			}
		}
	case *bsl.M:
		if n, ok := x.X.(*bsl.N); ok && wSysEnums[n.Key] {
			return &wItem{n.Key + "." + x.Key, n.Name + "." + x.Name}
		}
		if m, ok := x.X.(*bsl.M); ok {
			if n, ok := m.X.(*bsl.N); ok {
				if _, ok := wManagers[n.Key]; ok {
					return &wItem{n.Key + "." + m.Key + "." + x.Key, n.Name + "." + m.Name + "." + x.Name}
				}
			}
		}
	case *bsl.F:
		if m, ok := x.Fn.(*bsl.M); ok && len(x.Args) == 0 && (m.Key == "пустаяссылка" || m.Key == "emptyref") {
			return wEmpty
		}
		n, ok := x.Fn.(*bsl.N)
		if !ok {
			break
		}
		if d := extDateCtor(x, n); d != wMiss { // (base.Ext) Дата(1,1,1) – ext_witness_datector.go
			return d
		}
		if (n.Key == "предопределенноезначение" || n.Key == "predefinedvalue") && len(x.Args) > 0 {
			if s, ok := strConst(x.Args[0]); ok {
				bits := strings.Split(s, ".")
				if len(bits) == 3 {
					b0 := py.Lower(bits[0])
					if p, ok := wPredef[b0]; ok {
						b0 = p
					}
					return &wItem{b0 + "." + py.Lower(bits[1]) + "." + py.Lower(bits[2]), s}
				}
			}
		}
		if (n.Key == "тип" || n.Key == "type") && len(x.Args) == 1 {
			if s, ok := strConst(x.Args[0]); ok {
				return &wItem{"тип." + py.Lower(s), `Тип("` + s + `")`}
			}
		}
	}
	return wMiss
}

// strConst – выражение – строковая константа ("c", str) → строка.
func strConst(e bsl.Expr) (string, bool) {
	if c, ok := e.(*bsl.C); ok {
		if s, ok := c.V.(string); ok {
			return s, true
		}
	}
	return "", false
}

// wFree – свободное имя: выражение, которое перебор не вычисляет (имя, свойство, индекс, неизвестный вызов).
func wFree(e bsl.Expr) bool {
	switch x := e.(type) {
	case *bsl.N, *bsl.M, *bsl.I:
		return wConst(e) == wMiss
	case *bsl.F:
		if wConst(e) != wMiss {
			return false
		}
		if n, ok := x.Fn.(*bsl.N); ok {
			if n.Key == "значениезаполнено" || n.Key == "valueisfilled" || wNumFuncs[n.Key] {
				return false
			}
			if base.Ext && extBlankFuncs[n.Key] { // (base.Ext) ПустаяСтрока – ext_witness_blank.go
				return false
			}
			if _, ok := wDateFuncs[n.Key]; ok {
				return false
			}
		}
		return true
	}
	return false
}

// ---------- изменения ----------

// wChange – изменение: вид, до и после (выражение, оператор или nil), путь – условия веток над ним, циклы, строки
// до и после (0 – None); gates – строки условий пути. «иное» – изменение, которое перебор не разбирает: только для
// edits.
type wChange struct {
	kind         string
	a, b         any // bsl.Expr | bsl.Stmt | nil
	path         []wCond
	loops        []wLoop
	lineA, lineB int
	gates        []Gate
	sib          []bsl.Expr          // (base.Ext) условия веток ниже изменённого – ext_witness_sib.go
	xt           map[string][]string // (base.Ext) типы реквизитов формы по имени – ext_witness_typed.go
}

// wCond – условие пути: выражение и ветка; ext – (base.Ext) ранний выход выше в блоке (ext_witness_exit.go).
type wCond struct {
	e    bsl.Expr
	want bool
	ext  bool
}

// wLoop – цикл «Для Каждого Переменная Из Коллекция» над изменением.
type wLoop struct {
	v    string
	coll bsl.Expr
}

// Gate – строка условия пути до и после правки (0 – нет на этой стороне) и ветка (истина – внутри условия,
// ложь – после него или в следующих ветках).
type Gate struct {
	A, B   int
	Branch bool
}

// Canon – [строка до | None, строка после | None, ветка], как кортеж Python.
func (g Gate) Canon() any { return []any{lineOrNone(g.A), lineOrNone(g.B), g.Branch} }

func lineOrNone(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func wExits(block bsl.Block) bool {
	for _, s := range block {
		switch s.(type) {
		case *bsl.Ret, *bsl.Raise, *bsl.Brk, *bsl.Cont:
			return true
		}
	}
	return false
}

func concatGates(parts ...[]Gate) []Gate {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]Gate, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// wWalk – блоки до и после правки → изменения в out; gates – строки условий пути, к ним – ранние выходы блока перед
// оператором (wPrefix).
func wWalk(a, b bsl.Block, path []wCond, loops []wLoop, out *[]*wChange, gates []Gate) {
	ka, kb := make([]string, len(a)), make([]string, len(b))
	for i, s := range a {
		ka[i] = wSK(s)
	}
	for j, s := range b {
		kb[j] = wSK(s)
	}
	pa, pb := wPrefix(a, 0), wPrefix(b, 1)
	var xa, xb [][]wCond // (base.Ext) условия ранних выходов – ext_witness_exit.go
	if base.Ext {
		xa, xb = extExitConds(a), extExitConds(b)
	}
	ops := py.Opcodes(ka, kb)
	gone := map[string]bool{}
	for _, op := range ops {
		if op.Tag != "equal" {
			for _, k := range ka[op.I1:op.I2] {
				gone[k] = true
			}
		}
	}
	moved := map[string]bool{}
	for _, op := range ops {
		if op.Tag != "equal" {
			for _, k := range kb[op.J1:op.J2] {
				if gone[k] {
					moved[k] = true
				}
			}
		}
	}
	for _, op := range ops {
		if op.Tag == "equal" {
			continue
		}
		// (base.Ext) операторы обёрнуты в «Если» или «Если» снято – ext_witness_wrap.go
		if base.Ext && op.Tag == "replace" && extWrapped(a, b, op, path, xa, xb, pa, pb, loops, out, gates) {
			continue
		}
		if op.Tag == "replace" && op.I2-op.I1 == op.J2-op.J1 {
			for i, j := op.I1, op.J1; i < op.I2; i, j = i+1, j+1 {
				wPair(a[i], b[j], extExitPath(path, xa, i), loops, out, concatGates(gates, pa[i], pb[j]))
			}
			continue
		}
		for i := op.I1; i < op.I2; i++ {
			wGuard(a[i], extExitPath(path, xa, i), loops, out, true, concatGates(gates, pa[i]), moved[ka[i]])
		}
		for j := op.J1; j < op.J2; j++ {
			wGuard(b[j], extExitPath(path, xb, j), loops, out, false, concatGates(gates, pb[j]), moved[kb[j]])
		}
	}
}

// wExitIf – «Если Условие Тогда ... Возврат КонецЕсли» – одна ветка без Иначе с выходом → строка условия | 0.
func wExitIf(s bsl.Stmt) int {
	if x, ok := s.(*bsl.If); ok && len(x.Branches) == 1 && len(x.Else) == 0 && wExits(x.Branches[0].Body) {
		return x.Branches[0].At
	}
	return 0
}

// wPrefix – ранние выходы блока перед каждым оператором → условия пути: «Если Условие Тогда Возврат» выше – до
// оператора доходят, только если Условие – Ложь (строка – на стороне side: 0 – до правки, 1 – после).
func wPrefix(block bsl.Block, side int) [][]Gate {
	out := make([][]Gate, len(block))
	var acc []Gate
	for i, s := range block {
		out[i] = acc
		if line := wExitIf(s); line != 0 {
			g := Gate{A: line}
			if side == 1 {
				g = Gate{B: line}
			}
			acc = append(slices.Clip(acc), g)
		}
	}
	return out
}

func wAt(line, side int) (int, int) {
	if side == 0 {
		return line, 0
	}
	return 0, line
}

func wSides(x any, side int) (any, any) {
	if side == 0 {
		return x, nil
	}
	return nil, x
}

// wAdded – код, которого на другой стороне нет (процедура, добавленная или убранная правкой), → изменения в out:
// условие ветки и цикла – «условие» (решает правка), остальное, кроме передачи управления, – «иное»; условия пути –
// ветки и ранние выходы (side: 0 – код до правки, 1 – после).
func wAdded(block bsl.Block, side int, out *[]*wChange, gates []Gate) {
	pre := wPrefix(block, side)
	for i, s := range block {
		g := concatGates(gates, pre[i])
		switch x := s.(type) {
		case *bsl.If:
			var prev []Gate
			for _, br := range x.Branches {
				a, b := wSides(br.Cond, side)
				la, lb := wAt(br.At, side)
				*out = append(*out, &wChange{kind: "условие", a: a, b: b, lineA: la, lineB: lb,
					gates: concatGates(g, prev)})
				wAdded(br.Body, side, out, concatGates(g, prev, []Gate{{la, lb, true}}))
				prev = concatGates(prev, []Gate{{la, lb, false}})
			}
			wAdded(x.Else, side, out, concatGates(g, prev))
		case *bsl.While:
			a, b := wSides(x.Cond, side)
			la, lb := wAt(x.At, side)
			*out = append(*out, &wChange{kind: "условие", a: a, b: b, lineA: la, lineB: lb, gates: g})
			wAdded(x.Body, side, out, concatGates(g, []Gate{{la, lb, true}}))
		case *bsl.Each:
			wAdded(x.Body, side, out, g)
		case *bsl.For:
			wAdded(x.Body, side, out, g)
		case *bsl.Try:
			wAdded(x.Body, side, out, g)
			wAdded(x.Except, side, out, g)
		case *bsl.Var, *bsl.Brk, *bsl.Cont, *bsl.Raise:
		default:
			if r, ok := s.(*bsl.Ret); ok && r.X == nil {
				continue
			}
			a, b := wSides(s, side)
			la, lb := wAt(s.Line(), side)
			*out = append(*out, &wChange{kind: "иное", a: a, b: b, lineA: la, lineB: lb, gates: g})
		}
	}
}

// wSeen – изменение для edits: добавленный (убранный) вызов процедуры, которую правка добавила (убрала), – «вызов»:
// его следствия – её код, а сам он решает только, дойдут ли до неё (условия пути).
func wSeen(ch *wChange, fresh map[string]bool) *wChange {
	var one any
	if ch.a == nil {
		one = ch.b
	} else if ch.b == nil {
		one = ch.a
	}
	if (ch.kind == "иное" || ch.kind == "оператор") && wCallsTo(one, fresh) {
		ch.kind = "вызов"
	}
	return ch
}

// wCallsTo – оператор – вызов процедуры модуля из procs (имя или ЭтотОбъект.Имя): его следствия – её код.
func wCallsTo(s any, procs map[string]bool) bool {
	c, ok := s.(*bsl.Call)
	if !ok {
		return false
	}
	f, ok := c.X.(*bsl.F)
	if !ok {
		return false
	}
	switch fn := f.Fn.(type) {
	case *bsl.N:
		return procs[fn.Key]
	case *bsl.M:
		n, ok := fn.X.(*bsl.N)
		return ok && n.Key == "этотобъект" && procs[fn.Key]
	}
	return false
}

// wGuard – добавленная (убранная) проверка с выходом: Если Условие Тогда Возврат – до правки (после) условия нет.
// Другой оператор под условием – «оператор»: перебор найдёт значения, при которых путь к нему открыт (вне условий его
// исполняет любой прогон процедуры – «иное», как и переставленный оператор).
func wGuard(s bsl.Stmt, path []wCond, loops []wLoop, out *[]*wChange, before bool, gates []Gate, moved bool) {
	x, isIf := s.(*bsl.If)
	if moved || !isIf || len(x.Branches) != 1 || len(x.Else) > 0 || !wExits(x.Branches[0].Body) {
		if _, ok := s.(*bsl.Var); ok {
			return
		}
		kind := "иное"
		if len(path) > 0 && !moved {
			kind = "оператор"
		}
		ch := &wChange{kind: kind, path: path, loops: loops, gates: gates}
		if before {
			ch.a, ch.lineA = s, s.Line()
		} else {
			ch.b, ch.lineB = s, s.Line()
		}
		*out = append(*out, ch)
		return
	}
	cond, line := x.Branches[0].Cond, x.Branches[0].At
	no := &bsl.C{V: false}
	ch := &wChange{kind: "выход", path: path, loops: loops, gates: gates}
	if before {
		ch.a, ch.b, ch.lineA = cond, no, line
	} else {
		ch.a, ch.b, ch.lineB = no, cond, line
	}
	*out = append(*out, ch)
}

func wAppendCond(path []wCond, c ...wCond) []wCond {
	return append(slices.Clip(path), c...)
}

func wPair(sa, sb bsl.Stmt, path []wCond, loops []wLoop, out *[]*wChange, gates []Gate) {
	other := func() {
		*out = append(*out, &wChange{kind: "иное", a: sa, b: sb, path: path, loops: loops, lineA: sa.Line(),
			lineB: sb.Line(), gates: gates})
	}
	switch a := sa.(type) {
	case *bsl.If:
		b, ok := sb.(*bsl.If)
		if !ok {
			other()
			return
		}
		if len(a.Branches) != len(b.Branches) || a.HasElse != b.HasElse {
			// (base.Ext) ветка «Иначе», «ИначеЕсли» убрана или добавлена – ext_witness_else.go
			if !base.Ext || !extIfPair(a, b, path, loops, out, gates) {
				other()
			}
			return
		}
		var prev []wCond
		var pg []Gate
		for n := range a.Branches {
			ca, cb := a.Branches[n], b.Branches[n]
			if wKey(ca.Cond) != wKey(cb.Cond) {
				*out = append(*out, &wChange{kind: "условие", a: ca.Cond, b: cb.Cond, path: wAppendCond(path, prev...),
					loops: loops, lineA: ca.At, lineB: cb.At, gates: concatGates(gates, pg), sib: extSibConds(a, b, n)})
			}
			wWalk(ca.Body, cb.Body, wAppendCond(wAppendCond(path, prev...), wCond{ca.Cond, true, false}), loops, out,
				concatGates(gates, pg, []Gate{{ca.At, cb.At, true}}))
			prev = wAppendCond(prev, wCond{ca.Cond, false, false})
			pg = concatGates(pg, []Gate{{ca.At, cb.At, false}})
		}
		wWalk(a.Else, b.Else, wAppendCond(path, prev...), loops, out, concatGates(gates, pg))
	case *bsl.Set:
		b, ok := sb.(*bsl.Set)
		if !ok {
			other()
			return
		}
		if wKey(a.Target) != wKey(b.Target) {
			other()
			return
		}
		*out = append(*out, &wChange{kind: "значение", a: a.Value, b: b.Value, path: path, loops: loops,
			lineA: a.At, lineB: b.At, gates: gates})
	case *bsl.Ret:
		b, ok := sb.(*bsl.Ret)
		if !ok {
			other()
			return
		}
		if a.X == nil || b.X == nil {
			other()
			return
		}
		*out = append(*out, &wChange{kind: "значение", a: a.X, b: b.X, path: path, loops: loops, lineA: a.At,
			lineB: b.At, gates: gates})
	case *bsl.Call:
		b, ok := sb.(*bsl.Call)
		if !ok {
			other()
			return
		}
		if _, _, _, ok := wNarrow(a.X, b.X); !ok {
			other()
			return
		}
		*out = append(*out, &wChange{kind: "значение", a: a.X, b: b.X, path: path, loops: loops, lineA: a.At,
			lineB: b.At, gates: gates})
	case *bsl.Each:
		b, ok := sb.(*bsl.Each)
		if !ok {
			other()
			return
		}
		if a.Var != b.Var || wKey(a.Coll) != wKey(b.Coll) {
			other()
			return
		}
		// (base.Ext) и условие «табличная часть заполнена» – ext_witness_each.go
		wWalk(a.Body, b.Body, extEachPath(path, a.Coll), append(slices.Clip(loops), wLoop{a.Var, a.Coll}), out, gates)
	case *bsl.For:
		b, ok := sb.(*bsl.For)
		if !ok {
			other()
			return
		}
		if a.Var != b.Var {
			other()
			return
		}
		if ch := extForBound(a, b, path, loops, gates); ch != nil { // (base.Ext) граница цикла – ext_witness_for.go
			*out = append(*out, ch)
		}
		wWalk(a.Body, b.Body, path, loops, out, gates)
	case *bsl.While:
		b, ok := sb.(*bsl.While)
		if !ok {
			other()
			return
		}
		if wKey(a.Cond) != wKey(b.Cond) {
			*out = append(*out, &wChange{kind: "условие", a: a.Cond, b: b.Cond, path: path, loops: loops,
				lineA: a.At, lineB: b.At, gates: gates})
		}
		wWalk(a.Body, b.Body, wAppendCond(path, wCond{a.Cond, true, false}), loops, out,
			concatGates(gates, []Gate{{a.At, b.At, true}}))
	case *bsl.Try:
		b, ok := sb.(*bsl.Try)
		if !ok {
			other()
			return
		}
		wWalk(a.Body, b.Body, path, loops, out, gates)
		// (base.Ext) и условие «исключение в Попытке» – ext_witness_try.go
		wWalk(a.Except, b.Except, extTryPath(path, a, b), loops, out, gates)
	default:
		other()
	}
}

// wParts – части двух выражений одного вида с одной «головой» (вызов того же с тем же числом аргументов, та же
// операция, то же свойство) → [(часть до, часть после)] | ok = false – выражения устроены по-разному.
func wParts(a, b bsl.Expr) ([][2]bsl.Expr, bool) {
	switch x := a.(type) {
	case *bsl.F:
		y, ok := b.(*bsl.F)
		if !ok || wKey(x.Fn) != wKey(y.Fn) || len(x.Args) != len(y.Args) {
			return nil, false
		}
		out := make([][2]bsl.Expr, len(x.Args))
		for i := range x.Args {
			out[i] = [2]bsl.Expr{x.Args[i], y.Args[i]}
		}
		return out, true
	case *bsl.Not:
		if y, ok := b.(*bsl.Not); ok {
			return [][2]bsl.Expr{{x.X, y.X}}, true
		}
	case *bsl.Neg:
		if y, ok := b.(*bsl.Neg); ok {
			return [][2]bsl.Expr{{x.X, y.X}}, true
		}
	case *bsl.And:
		if y, ok := b.(*bsl.And); ok {
			return [][2]bsl.Expr{{x.A, y.A}, {x.B, y.B}}, true
		}
	case *bsl.Or:
		if y, ok := b.(*bsl.Or); ok {
			return [][2]bsl.Expr{{x.A, y.A}, {x.B, y.B}}, true
		}
	case *bsl.I:
		if y, ok := b.(*bsl.I); ok {
			return [][2]bsl.Expr{{x.X, y.X}, {x.Index, y.Index}}, true
		}
	case *bsl.Op:
		if y, ok := b.(*bsl.Op); ok && x.Sign == y.Sign {
			return [][2]bsl.Expr{{x.A, y.A}, {x.B, y.B}}, true
		}
	case *bsl.Cond:
		if y, ok := b.(*bsl.Cond); ok {
			return [][2]bsl.Expr{{x.If, y.If}, {x.Then, y.Then}, {x.Else, y.Else}}, true
		}
	case *bsl.M:
		if y, ok := b.(*bsl.M); ok && x.Key == y.Key {
			return [][2]bsl.Expr{{x.X, y.X}}, true
		}
	}
	return nil, false
}

// wNarrow – правка поменяла только аргумент неизвестного вызова (тот же вызов, та же операция над ним) → (аргумент
// до, аргумент после, вызов) | ok = false. Значение такого вызова перебор не вычисляет: до и после – два разных
// свободных имени, и «иначе» у них пустое (F(X) = Истина, F(НЕ X) = Ложь); а аргумент – вычисляет: что вызов
// получит иначе.
func wNarrow(a, b bsl.Expr) (bsl.Expr, bsl.Expr, *bsl.F, bool) {
	var call *bsl.F
	for a != nil && b != nil {
		parts, _ := wParts(a, b)
		var diff [][2]bsl.Expr
		for _, p := range parts {
			if wKey(p[0]) != wKey(p[1]) {
				diff = append(diff, p)
			}
		}
		if len(diff) != 1 {
			break
		}
		if f, ok := a.(*bsl.F); ok && wFree(a) {
			call = f
		}
		a, b = diff[0][0], diff[0][1]
	}
	if call != nil && a != nil && b != nil {
		return a, b, call, true
	}
	return nil, nil, nil, false
}

// ---------- домены ----------

// wHint – подсказка домена: ("bool",), ("count",), ("num",), ("num", c), ("eq", c), ("date",), ("filled",),
// ("link", ключ).
type wHint struct {
	kind string
	c    any  // num, eq: константа; link: ключ (string)
	has  bool // у num – есть константа
}

// wHintKey – ключ подсказки: равенство подсказок Python (1 == 1.0 == True у чисел) и порядок перебора (по
// возрастанию ключа).
func wHintKey(h wHint) string {
	switch h.kind {
	case "num":
		if !h.has {
			return "num"
		}
		return "num\x00" + wValKey(h.c)
	case "eq":
		return "eq\x00" + wValKey(h.c)
	case "link":
		return "link\x00" + h.c.(string)
	}
	return h.kind
}

// wValKey – ключ константы для множества: значения, равные в Python (и с тем же хешем), – один ключ.
func wValKey(v any) string {
	switch x := v.(type) {
	case nil:
		return "z"
	case bool:
		if x {
			return "n1"
		}
		return "n0"
	case int64:
		return "n" + strconv.FormatInt(x, 10)
	case *big.Int:
		return "n" + x.String()
	case float64:
		if py.IsInteger(x) {
			return "n" + py.Str(py.ToInt(x))
		}
		return "f" + py.FloatRepr(x)
	case string:
		return "s" + x
	case *wItem:
		return "t" + x.key
	case *wOpaque:
		return "o" + x.tag
	case wDate:
		return "d" + x.s
	}
	panic("witness: значение неизвестного вида")
}

// wHintSet – множество подсказок имени: порядок перебора – по ключу.
type wHintSet struct {
	byKey map[string]wHint
	keys  []string // по возрастанию
}

func newHintSet() *wHintSet { return &wHintSet{byKey: map[string]wHint{}} }

func (s *wHintSet) add(h wHint) {
	k := wHintKey(h)
	if _, ok := s.byKey[k]; ok {
		return
	}
	s.byKey[k] = h
	i, _ := slices.BinarySearch(s.keys, k)
	s.keys = slices.Insert(s.keys, i, k)
}

func (s *wHintSet) has(kind string) bool {
	if s == nil {
		return false
	}
	_, ok := s.byKey[kind]
	return ok
}

func (s *wHintSet) list() []wHint {
	if s == nil {
		return nil
	}
	out := make([]wHint, len(s.keys))
	for i, k := range s.keys {
		out[i] = s.byKey[k]
	}
	return out
}

// wSyms – свободные имена в порядке первой встречи: ключ → выражение.
type wSyms struct {
	keys []string
	expr map[string]bsl.Expr
}

func (s *wSyms) add(k string, e bsl.Expr) {
	if _, ok := s.expr[k]; !ok {
		s.expr[k] = e
		s.keys = append(s.keys, k)
	}
}

type wHints map[string]*wHintSet

func (h wHints) add(k string, x wHint) {
	s := h[k]
	if s == nil {
		s = newHintSet()
		h[k] = s
	}
	s.add(x)
}

func isNumC(c any) bool     { return py.IsNum(c) }              // int или float, не bool
func isIntFloat(c any) bool { return py.IsNum(c) || isBool(c) } // isinstance(c, (int, float))

func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// wScan – свободные имена выражения и подсказки домена. Аргументы неизвестного вызова – не имена: его значение –
// одно имя, от их значений перебор его не вычисляет.
func wScan(e bsl.Expr, syms *wSyms, hints wHints, logical bool) {
	if e == nil {
		return
	}
	if wFree(e) {
		k := wKey(e)
		syms.add(k, e)
		if logical {
			hints.add(k, wHint{kind: "bool"})
		}
		if f, ok := e.(*bsl.F); ok && len(f.Args) == 0 {
			if m, ok := f.Fn.(*bsl.M); ok && wCounts[py.Lower(m.Key)] {
				hints.add(k, wHint{kind: "count"})
			}
		}
		return
	}
	switch x := e.(type) {
	case *bsl.And:
		wScan(x.A, syms, hints, true)
		wScan(x.B, syms, hints, true)
	case *bsl.Or:
		wScan(x.A, syms, hints, true)
		wScan(x.B, syms, hints, true)
	case *bsl.Not:
		wScan(x.X, syms, hints, true)
	case *bsl.Cond:
		wScan(x.If, syms, hints, true)
		wScan(x.Then, syms, hints, false)
		wScan(x.Else, syms, hints, false)
	case *bsl.Neg:
		wHintOf(x.X, wHint{kind: "num"}, hints)
		wScan(x.X, syms, hints, false)
	case *bsl.Op:
		switch x.Sign {
		case "=", "<>", "<", ">", "<=", ">=":
			for _, pq := range [2][2]bsl.Expr{{x.A, x.B}, {x.B, x.A}} {
				p, q := pq[0], pq[1]
				if c := wConst(q); c != wMiss {
					wHintOf(p, wHint{kind: "eq", c: c}, hints)
					if x.Sign != "=" && x.Sign != "<>" || isNumC(c) {
						if isIntFloat(c) {
							wHintOf(p, wHint{kind: "num", c: c, has: true}, hints)
						} else {
							wHintOf(p, wHint{kind: "date"}, hints)
						}
					}
				} else if wFree(p) && wFree(q) {
					wHintOf(p, wHint{kind: "link", c: wKey(q)}, hints)
					if base.Ext {
						extOrdHint(x.Sign, p, hints) // (base.Ext) порядок двух имён – ext_witness_ord.go
					}
				}
			}
		default:
			wHintOf(x.A, wHint{kind: "num"}, hints)
			wHintOf(x.B, wHint{kind: "num"}, hints)
		}
		wScan(x.A, syms, hints, false)
		wScan(x.B, syms, hints, false)
	case *bsl.F:
		f := ""
		if n, ok := x.Fn.(*bsl.N); ok {
			f = n.Key
		}
		for _, a := range x.Args {
			switch {
			case f == "значениезаполнено" || f == "valueisfilled":
				wHintOf(a, wHint{kind: "filled"}, hints)
			case base.Ext && extBlankFuncs[f]: // (base.Ext) ПустаяСтрока – ext_witness_blank.go
				wHintOf(a, wHint{kind: "filled"}, hints)
			case wDateFuncs[f] != "":
				wHintOf(a, wHint{kind: "date"}, hints)
			case wNumFuncs[f]:
				wHintOf(a, wHint{kind: "num"}, hints)
			}
			wScan(a, syms, hints, false)
		}
	}
}

func wHintOf(e bsl.Expr, h wHint, hints wHints) {
	if e != nil && wFree(e) {
		hints.add(wKey(e), h)
	}
}

// wTypeName – type(v).__name__ значения перебора.
func wTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case *wItem:
		return "_Item"
	case *wOpaque:
		return "_Opaque"
	case wDate:
		return "_Date"
	}
	panic("witness: значение неизвестного вида")
}

// wDomain – домен свободного имени: по подсказкам и типу реквизита (types – типы метаданных, если имя – реквизит).
// Подсказки по ссылке («link») дописываются в множество имени, как в Python (hs |= ...).
func wDomainOf(k string, hints wHints, types []string) []any {
	hs := hints[k]
	if hs == nil {
		hs = newHintSet() // в Python – новый set, в hints не попадает
	}
	for _, h := range hs.list() {
		if h.kind == "link" {
			for _, x := range hints[h.c.(string)].list() {
				if x.kind != "link" {
					hs.add(x)
				}
			}
		}
	}
	tset := map[string]bool{}
	for _, t := range types {
		tset[py.Lower(t)] = true
	}
	hl := hs.list()
	var out []any
	if hs.has("bool") || tset["xs:boolean"] {
		out = append(out, true, false)
	}
	var nums []any
	for _, h := range hl {
		if h.kind == "num" && h.has {
			nums = append(nums, h.c)
		}
	}
	anyNum := base.Ext && extOrdNum(hs, tset) // (base.Ext) порядок двух имён без дат – числа: ext_witness_ord.go
	for _, h := range hl {
		if h.kind == "eq" && isNumC(h.c) {
			nums = append(nums, h.c)
		}
		anyNum = anyNum || h.kind == "num"
	}
	if anyNum || tset["xs:decimal"] {
		cs := nums
		if len(cs) == 0 {
			cs = []any{int64(0)}
		}
		for _, c := range cs {
			out = append(out, py.Sub(c, int64(1)), c, py.Add(c, int64(1)))
		}
		out = append(out, int64(-1), int64(0), int64(1))
	}
	if hs.has("count") {
		kept := out[:0:0]
		for _, v := range out {
			if isBool(v) || !py.IsNum(v) || py.Ge(v, int64(0)) {
				kept = append(kept, v)
			}
		}
		out = kept
	}
	if hs.has("date") || tset["xs:datetime"] {
		out = append(out, wDay, wDayTm, wEmpty)
	}
	var eqs []any
	for _, h := range hl {
		if h.kind == "eq" && !isIntFloat(h.c) {
			eqs = append(eqs, h.c)
		}
	}
	out = append(out, eqs...)
	if len(eqs) > 0 || hs.has("filled") || len(out) == 0 {
		if len(eqs) > 0 {
			out = append(out, wEmpty, wOther)
		} else {
			out = append(out, wEmpty, wFilled)
		}
	}
	seen := map[string]bool{}
	var uniq []any
	for _, v := range out {
		key := wTypeName(v) + "\x00"
		if f, ok := v.(float64); ok {
			r := py.RoundN(f, 6).(float64)
			if r == 0 {
				r = 0 // -0.0 и 0.0 – одно значение
			}
			key += py.FloatRepr(r)
		} else {
			key += wValKey(v)
		}
		if !seen[key] {
			seen[key] = true
			uniq = append(uniq, v)
		}
	}
	if len(uniq) > wDomain {
		uniq = uniq[:wDomain]
	}
	return uniq
}

// ---------- вычисление ----------

// wEnv – значения свободных имён одного варианта: ключи (по возрастанию) общие, значения – свои.
type wEnv struct {
	idx  map[string]int
	vals []any
}

func (e wEnv) get(k string) (any, bool) {
	i, ok := e.idx[k]
	if !ok {
		return nil, false
	}
	return e.vals[i], true
}

func wTruth(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func wFilledV(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case *wOpaque:
		return x != wEmpty
	}
	if py.IsNum(v) {
		return !py.IsZero(v)
	}
	return true
}

func wNum(v any) (any, bool) {
	if py.IsNum(v) {
		return v, true
	}
	return nil, false
}

// wSame – _same: числа – по значению (int и float), иначе – тот же тип и равны.
func wSame(a, b any) bool {
	if py.IsNum(a) && py.IsNum(b) {
		return py.Eq(a, b)
	}
	if wTypeName(a) != wTypeName(b) {
		return false
	}
	switch x := a.(type) {
	case nil:
		return true
	case bool:
		return x == b.(bool)
	case string:
		return x == b.(string)
	case *wItem:
		return x.key == b.(*wItem).key
	case *wOpaque:
		return x.tag == b.(*wOpaque).tag
	case wDate:
		return x.s == b.(wDate).s
	}
	return false
}

// wEv – значение выражения на значениях имён | ok = false – не вычисляется (_Undecided).
func wEv(e bsl.Expr, env wEnv) (any, bool) {
	if c := wConst(e); c != wMiss {
		return c, true
	}
	if wFree(e) {
		return env.get(wKey(e))
	}
	switch x := e.(type) {
	case *bsl.Cond:
		c, ok := wEv(x.If, env)
		if !ok {
			return nil, false
		}
		t, ok := wTruth(c)
		if !ok {
			return nil, false
		}
		if t {
			return wEv(x.Then, env)
		}
		return wEv(x.Else, env)
	case *bsl.And:
		a, ok := wEvTruth(x.A, env)
		if !ok {
			return nil, false
		}
		if !a {
			return false, true
		}
		return wEvTruthAny(x.B, env)
	case *bsl.Or:
		a, ok := wEvTruth(x.A, env)
		if !ok {
			return nil, false
		}
		if a {
			return true, true
		}
		return wEvTruthAny(x.B, env)
	case *bsl.Not:
		a, ok := wEvTruth(x.X, env)
		if !ok {
			return nil, false
		}
		return !a, true
	case *bsl.Neg:
		v, ok := wEv(x.X, env)
		if !ok {
			return nil, false
		}
		n, ok := wNum(v)
		if !ok {
			return nil, false
		}
		return py.Neg(n), true
	case *bsl.Op:
		return wEvOp(x, env)
	case *bsl.F:
		if n, ok := x.Fn.(*bsl.N); ok {
			return wEvFunc(n.Key, x.Args, env)
		}
	}
	return nil, false
}

func wEvTruth(e bsl.Expr, env wEnv) (bool, bool) {
	v, ok := wEv(e, env)
	if !ok {
		return false, false
	}
	return wTruth(v)
}

func wEvTruthAny(e bsl.Expr, env wEnv) (any, bool) {
	b, ok := wEvTruth(e, env)
	if !ok {
		return nil, false
	}
	return b, true
}

func wEvOp(x *bsl.Op, env wEnv) (any, bool) {
	a, ok := wEv(x.A, env)
	if !ok {
		return nil, false
	}
	b, ok := wEv(x.B, env)
	if !ok {
		return nil, false
	}
	switch x.Sign {
	case "=":
		return wSame(a, b), true
	case "<>":
		return !wSame(a, b), true
	case "<", ">", "<=", ">=":
		da, okA := a.(wDate)
		db, okB := b.(wDate)
		var c int
		if okA && okB {
			c = strings.Compare(da.s, db.s)
		} else {
			na, ok := wNum(a)
			if !ok {
				return nil, false
			}
			nb, ok := wNum(b)
			if !ok {
				return nil, false
			}
			var cmp bool
			if c, cmp = py.Compare(na, nb); !cmp {
				return false, true // NaN: все сравнения ложны
			}
		}
		switch x.Sign {
		case "<":
			return c < 0, true
		case ">":
			return c > 0, true
		case "<=":
			return c <= 0, true
		}
		return c >= 0, true
	}
	if sa, ok := a.(string); ok && x.Sign == "+" {
		if sb, ok := b.(string); ok {
			return sa + sb, true
		}
	}
	na, ok := wNum(a)
	if !ok {
		return nil, false
	}
	nb, ok := wNum(b)
	if !ok {
		return nil, false
	}
	switch x.Sign {
	case "+":
		return py.Add(na, nb), true
	case "-":
		return py.Sub(na, nb), true
	case "*":
		return py.Mul(na, nb), true
	}
	if py.IsZero(nb) {
		return nil, false
	}
	if x.Sign == "/" {
		return py.TrueDiv(na, nb), true
	}
	return py.Mod(na, nb), true
}

func wEvFunc(f string, argExprs []bsl.Expr, env wEnv) (any, bool) {
	args := make([]any, len(argExprs))
	for i, a := range argExprs {
		if a == nil {
			continue
		}
		v, ok := wEv(a, env)
		if !ok {
			return nil, false
		}
		args[i] = v
	}
	if len(args) == 0 {
		return nil, false
	}
	switch {
	case f == "значениезаполнено" || f == "valueisfilled":
		return wFilledV(args[0]), true
	case base.Ext && extBlankFuncs[f]: // (base.Ext) ПустаяСтрока – ext_witness_blank.go
		return extBlankV(args[0]), true
	case wDateFuncs[f] != "":
		if o, ok := args[0].(*wOpaque); ok && o == wEmpty {
			return wEmpty, true
		}
		if d, ok := args[0].(wDate); ok {
			return wDate{py.Slice(d.s, 0, 8) + wDateFuncs[f]}, true
		}
		return nil, false
	case f == "окр" || f == "round":
		x, ok := wNum(args[0])
		if !ok {
			return nil, false
		}
		var nd int64
		if len(args) > 1 && args[1] != nil {
			n, ok := wNum(args[1])
			if !ok {
				return nil, false
			}
			switch v := py.ToInt(n).(type) {
			case int64:
				nd = v
			default:
				return nil, false // за пределами ssize_t: в Python OverflowError, не встречается
			}
		}
		return py.RoundN(x, nd), true
	case f == "цел" || f == "int":
		x, ok := wNum(args[0])
		if !ok {
			return nil, false
		}
		return py.ToInt(x), true
	case f == "макс" || f == "max" || f == "мин" || f == "min":
		var best any
		for i, a := range args {
			n, ok := wNum(a)
			if !ok {
				return nil, false
			}
			if i == 0 {
				best = n
				continue
			}
			if (f == "макс" || f == "max") && py.Gt(n, best) || (f == "мин" || f == "min") && py.Lt(n, best) {
				best = n
			}
		}
		return best, true
	case f == "число" || f == "number":
		return wNum(args[0])
	}
	return nil, false
}

// wText – значение перебора текстом примера.
func wText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "Истина"
		}
		return "Ложь"
	case nil:
		return "Неопределено"
	case *wOpaque:
		switch x {
		case wEmpty:
			return "пусто"
		case wFilled:
			return "заполнено"
		}
		return "иное значение"
	case *wItem:
		return x.text
	case wDate:
		s := x.s
		return py.Slice(s, 6, 8) + "." + py.Slice(s, 4, 6) + "." + py.Slice(s, 0, 4) + " " + py.Slice(s, 8, 10) + ":" +
			py.Slice(s, 10, 12)
	case float64:
		if py.IsInteger(x) {
			return py.Str(py.ToInt(x))
		}
		return py.FloatRepr(x)
	case string:
		return `"` + x + `"`
	}
	return py.Str(v)
}

// wDecided – итог перебора изменения (decide).
type wDecided struct {
	cases  int
	differ []wEnv
	always bool
	keys   []string // ключи имён по возрастанию (порядок окружений)
	names  map[string]string
	own    map[string]bool
	hints  wHints
	exprs  map[string]bsl.Expr
}

// wDecide – перебор изменения: условие – по истинности, значение – по равенству; убранный или добавленный оператор –
// иначе везде, где путь к нему открыт, и его имена – имена пути.
func wDecide(ch *wChange, typesOf func(string) []string) *wDecided { return wDecideX(ch, typesOf, false) }

// wDecideX – wDecide; ext – (base.Ext) и с условиями ранних выходов пути (ext_witness_exit.go), иначе их нет.
func wDecideX(ch *wChange, typesOf func(string) []string, ext bool) *wDecided {
	syms, hints := &wSyms{expr: map[string]bsl.Expr{}}, wHints{}
	if ch.kind != "оператор" {
		for _, x := range []any{ch.a, ch.b} {
			e, _ := x.(bsl.Expr)
			wScan(e, syms, hints, ch.kind != "значение")
		}
	}
	own := map[string]bool{}
	for _, k := range syms.keys {
		own[k] = true
	}
	for _, c := range ch.path {
		if c.ext && !ext {
			continue
		}
		wScan(c.e, syms, hints, true)
	}
	if ext {
		extSibHints(ch.sib, syms, hints)
	}
	if ch.kind == "оператор" {
		for _, k := range syms.keys {
			own[k] = true
		}
	}
	keys := slices.Clone(syms.keys)
	slices.Sort(keys)
	doms := make([][]any, len(keys))
	total := 1
	var first map[string][]any
	if base.Ext {
		first = extPathEq(ch, ext) // (base.Ext) константы ветки правки и изменения – первыми: ext_witness_reach.go
	}
	for i, k := range keys {
		doms[i] = wDomainOf(k, hints, typesOf(k))
		if base.Ext {
			types := typesOf(k)
			if len(types) == 0 {
				types = ch.xt[k]
			}
			// и без предопределённых значений, которых у типа имени не бывает: ext_witness_typed.go
			doms[i] = extDomainTyped(extDomainOther(extDomainFirst(doms[i], first[k]), hints[k]), types)
		}
		if total <= wCases {
			total *= len(doms[i])
		}
	}
	if base.Ext && total > wCases { // (base.Ext) условия пути с одним именем сужают домены: ext_witness_prune.go
		total = extPruneDomains(ch, ext, keys, doms)
	}
	idx := make(map[string]int, len(keys))
	for i, k := range keys {
		idx[k] = i
	}
	d := &wDecided{keys: keys, own: own, hints: hints, exprs: syms.expr, names: map[string]string{}}
	try := func(vals []any) {
		env := wEnv{idx, vals}
		for _, c := range ch.path {
			if c.ext && !ext {
				continue
			}
			t, ok := wEvTruth(c.e, env)
			if !ok {
				return
			}
			if t != c.want {
				return // all() с ложным – дальше условия пути не вычисляются
			}
		}
		var va, vb any
		if ch.kind == "оператор" {
			va, vb = ch.a != nil, ch.b != nil
		} else {
			var ok bool
			if va, ok = wEv(ch.a.(bsl.Expr), env); !ok {
				return
			}
			if vb, ok = wEv(ch.b.(bsl.Expr), env); !ok {
				return
			}
			if ch.kind != "значение" {
				ta, okA := wTruth(va)
				if !okA {
					return
				}
				tb, okB := wTruth(vb)
				if !okB {
					return
				}
				va, vb = ta, tb
			}
		}
		d.cases++
		if !wSame(va, vb) {
			d.differ = append(d.differ, env)
		}
	}
	if total == 0 { // (base.Ext) путь не открыт ни при каком значении – ext_witness_prune.go
	} else if total <= wCases {
		pos := make([]int, len(keys))
		for {
			vals := make([]any, len(keys))
			for i := range keys {
				vals[i] = doms[i][pos[i]]
			}
			try(vals)
			i := len(keys) - 1
			for i >= 0 {
				pos[i]++
				if pos[i] < len(doms[i]) {
					break
				}
				pos[i] = 0
				i--
			}
			if i < 0 {
				break
			}
		}
	} else {
		rnd := py.NewRandom(0)
		for range wCases {
			vals := make([]any, len(keys))
			for i := range keys {
				vals[i] = doms[i][rnd.Choice(len(doms[i]))]
			}
			try(vals)
		}
	}
	d.always = len(d.differ) > 0 && len(d.differ) == d.cases
	for _, k := range syms.keys {
		d.names[k] = wShow(syms.expr[k])
	}
	return d
}

// wProcChange – изменение процедуры: имя, процедура (после правки; убранная – до), изменение.
type wProcChange struct {
	name string
	proc *bsl.Proc
	ch   *wChange
}

// WitnessError – исключение Python, которое witness не ловит (разбор – не BslError, арифметика перебора –
// OverflowError и т. п.): у Python – падение вызова; Type – type(e).__name__, Msg – str(e).
type WitnessError struct{ Type, Msg string }

func (e *WitnessError) Error() string { return e.Type + ": " + e.Msg }

// PyType – имя класса исключения Python (py.TypeOf).
func (e *WitnessError) PyType() string { return e.Type }

// wAST – тело процедуры | ok = false – BslError; исключение не BslError – panic(*WitnessError), как у Python.
func wAST(p *bsl.Proc) (*bsl.ProcAST, bool) {
	ast, err := p.AST()
	if err == nil {
		return ast, true
	}
	if pe, ok := err.(*bsl.PyError); ok {
		panic(&WitnessError{pe.Type, pe.Msg})
	}
	return nil, false
}

// wModule – bsl.module(text): модуль из кеша разбора ядра (флаг «Выполнить Строка» выключен, как у Python по
// умолчанию).
func wModule(text string) *bsl.Module { return bsl.ModuleOf(text, "", false) }

// wChanges – модуль до и после правки → изменения процедур, которые есть в обоих вариантах и разбираются; every – и
// «иное», и код процедур, которые правка добавила или убрала: вызов такой процедуры – «вызов» (edits).
func wChanges(textA, textB string, every bool) []wProcChange {
	ma, mb := wModule(textA), wModule(textB)
	fresh := map[string]bool{}
	if every {
		for _, p := range ma.Procs {
			if mb.Proc(p.Key) == nil {
				fresh[p.Key] = true
			}
		}
		for _, p := range mb.Procs {
			if ma.Proc(p.Key) == nil {
				fresh[p.Key] = true
			}
		}
	}
	var out []wProcChange
	for _, pa := range ma.Procs {
		pb := mb.Proc(pa.Key)
		if pb == nil || pa.Text == pb.Text {
			continue
		}
		var got []*wChange
		aa, okA := wAST(pa)
		var ab *bsl.ProcAST
		okB := false
		if okA {
			ab, okB = wAST(pb)
		}
		if !okA || !okB {
			got = []*wChange{{kind: "иное"}} // не разбирается: что изменилось, неизвестно
		} else {
			wWalk(aa.Body, ab.Body, nil, nil, &got, nil)
			if base.Ext {
				extExitAfter(aa.Body, ab.Body, got) // (base.Ext) выходы после изменённого выхода – ext_witness_exit.go
				extBodyCond(ab.Body, got)           // (base.Ext) условие тела изменённой ветки – ext_witness_inner.go
				extTableLoops(aa, ab, got)          // (base.Ext) цикл по таблице формы – ext_witness_each.go
			}
		}
		for _, ch := range got {
			if every {
				out = append(out, wProcChange{pb.Name, pb, wSeen(ch, fresh)})
			} else if ch.kind != "иное" {
				out = append(out, wProcChange{pb.Name, pb, ch})
			}
		}
	}
	keys := make([]string, 0, len(fresh))
	for k := range fresh {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		side, proc := 1, mb.Proc(key)
		if proc == nil {
			side, proc = 0, ma.Proc(key)
		}
		ast, ok := wAST(proc)
		if !ok {
			out = append(out, wProcChange{proc.Name, proc, &wChange{kind: "иное"}})
			continue
		}
		var got []*wChange
		wAdded(ast.Body, side, &got, nil)
		for _, ch := range got {
			out = append(out, wProcChange{proc.Name, proc, ch})
		}
	}
	return out
}

// WitnessEdit – изменение процедуры для impact: какие решения кода ведут к нему – ветки и ранние выходы над ним.
type WitnessEdit struct {
	Proc         string
	Kind         string // условие, выход, значение, оператор, иное, вызов
	LineA, LineB int    // 0 – нет на этой стороне
	Gates        []Gate
}

// Canon – {"proc", "kind", "line_a", "line_b", "gates"}, как у Python.
func (e WitnessEdit) Canon() any {
	gates := make([]any, len(e.Gates))
	for i, g := range e.Gates {
		gates[i] = g
	}
	return canon.O("proc", e.Proc, "kind", e.Kind, "line_a", lineOrNone(e.LineA), "line_b", lineOrNone(e.LineB),
		"gates", gates)
}

// WitnessEdits – witness.edits: все изменения процедур модуля, и те, что перебор не разбирает («иное»), и код
// процедур, которые правка добавила или убрала, со строками условий пути до и после (impact: решило их то, что ставит
// место, или данные, которых прогон не знает). Исключение Python не BslError – ошибка *WitnessError.
func WitnessEdits(textA, textB string) (out []WitnessEdit, err error) {
	defer catchWitness(&err)
	for _, c := range wChanges(textA, textB, true) {
		out = append(out, WitnessEdit{c.name, c.ch.kind, c.ch.lineA, c.ch.lineB, slices.Clone(c.ch.gates)})
	}
	return out, nil
}

func catchWitness(err *error) {
	if p := recover(); p != nil {
		switch x := p.(type) {
		case *WitnessError:
			*err = x
			return
		case *py.Exc:
			*err = &WitnessError{x.Type, x.Msg}
			return
		}
		panic(p)
	}
}

// WitnessMeta – метаданные объекта модуля для findings: реквизиты и табличные части с колонками, в порядке
// метаданных (имя → типы). Пустой словарь Python (ложь, как None) – nil.
type WitnessMeta struct {
	Attrs   []WitnessAttr
	TS      []WitnessTS
	Folders bool // (base.Ext) объект с группами – ext_witness_folder.go
}

// noneName – имя None в метаданных (meta.NoName).
const noneName = meta.NoName

// errNoneLower – имя None в метаданных: у Python n.lower() – AttributeError.
var errNoneLower = &WitnessError{"AttributeError", "'NoneType' object has no attribute 'lower'"}

// WitnessAttr – реквизит (колонка): имя (meta.NoName – None) и типы метаданных.
type WitnessAttr struct {
	Name  string
	Types []string
}

// WitnessTS – табличная часть и её колонки.
type WitnessTS struct {
	Name string
	Cols []WitnessAttr
}

// WitnessMetaOf – метаданные объекта (meta.load_meta, merge_meta) для findings; nil – None.
func WitnessMetaOf(m *meta.Meta) *WitnessMeta {
	if m == nil {
		return nil
	}
	out := &WitnessMeta{Folders: base.Ext && extFolderKinds[m.Kind]}
	if m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			out.Attrs = append(out.Attrs, WitnessAttr{n, a.Types})
		}
	}
	if m.TS != nil {
		for n, t := range m.TS.All() {
			ts := WitnessTS{Name: n}
			if t.Cols != nil {
				for c, a := range t.Cols.All() {
					ts.Cols = append(ts.Cols, WitnessAttr{c, a.Types})
				}
			}
			out.TS = append(out.TS, ts)
		}
	}
	return out
}

// WitnessFinding – изменение модуля с перебором (findings).
type WitnessFinding struct {
	Proc   string
	Line   int
	Kind   string
	A, B   string
	Cases  int
	Same   bool
	Always bool
	// Example – {имя как в коде: значение текстом} первого варианта, где правка решает иначе.
	Example canon.Obj
	// Inputs – данные контекста: {реквизит: значение} и {табличная часть: [{колонка: значение}]}.
	Inputs []canon.Obj
	Assume []WitnessAssume
	Arg    *WitnessArg // правка поменяла только аргумент неизвестного вызова
	// ExtAssume – (только Go, base.Ext) допущения и для имён условий пути к правке, не только самой правки:
	// сценарию формы «при X» (ext_formwit.go); в Canon не входит
	ExtAssume []WitnessAssume
}

// WitnessAssume – допущение ядру: данные контекста, значения имён (ключ → значение _assume) и их тексты.
type WitnessAssume struct {
	Data   canon.Obj
	Values canon.Obj // ключ имени → bool, int64, float64, string ("заполнено", «Вид.Имя.Элемент»), nil (пусто), {"date"} / {"type"}
	Names  canon.Obj
	// Input – (только Go, base.Ext) ввод в поле формы: имя реквизита формы → значение (ext_witness_input.go)
	Input canon.Obj
	// Links – (только Go, base.Ext) значение системного перечисления → ключ имени, с которым его сравнивают
	// (ext_witness_label.go)
	Links canon.Obj
	// Obj – (только Go, base.Ext) реквизит → значение данными сценария, если правка – в модуле объекта
	// (ext_witness_obj.go)
	Obj canon.Obj
}

// WitnessArg – вызов и его аргумент до и после.
type WitnessArg struct{ Call, A, B string }

// Canon – как dict Python findings.
func (f WitnessFinding) Canon() any {
	inputs := make([]any, len(f.Inputs))
	for i, x := range f.Inputs {
		inputs[i] = x
	}
	assume := make([]any, len(f.Assume))
	for i, a := range f.Assume {
		assume[i] = canon.O("data", a.Data, "values", a.Values, "names", a.Names)
	}
	out := canon.O("proc", f.Proc, "line", lineOrNone(f.Line), "kind", f.Kind, "a", f.A, "b", f.B, "cases", f.Cases,
		"same", f.Same, "always", f.Always, "example", f.Example, "inputs", inputs, "assume", assume)
	if f.Arg != nil {
		out = append(out, canon.KV{K: "arg", V: canon.O("call", f.Arg.Call, "a", f.Arg.A, "b", f.Arg.B)})
	}
	return out
}

// wWhere – куда ведёт имя: реквизит или колонка табличной части в цикле по ней.
type wWhere struct {
	kind  string // "attr" | "ts"
	name  string // реквизит или табличная часть
	col   string
	types []string
}

// WitnessFindings – witness.findings: изменения модуля с перебором. meta – метаданные объекта модуля (nil – нет):
// имя-реквизит (не локальная переменная процедуры) и колонка табличной части в цикле по ней – входы контекста; без
// meta – только пример. Остальные имена самого изменения – допущения ядру, кроме вызова процедуры модуля, которую
// правка добавила или изменила. Исключение Python не BslError – ошибка *WitnessError.
func WitnessFindings(textA, textB string, meta *WitnessMeta) (out []WitnessFinding, err error) {
	return witnessFindings(textA, textB, meta, false)
}

// witnessFindings – WitnessFindings; replaced – (base.Ext) и заменённые операторы под условием: ext_witness_replaced.go.
func witnessFindings(textA, textB string, meta *WitnessMeta, replaced bool) (out []WitnessFinding, err error) {
	return witnessFindingsT(textA, textB, meta, replaced, nil)
}

// witnessFindingsT – witnessFindings; xt – (base.Ext) типы реквизитов формы по имени (ext_witness_typed.go).
func witnessFindingsT(textA, textB string, meta *WitnessMeta, replaced bool, xt map[string][]string) (
	out []WitnessFinding, err error) {
	defer catchWitness(&err)
	la, lb := strings.Split(textA, "\n"), strings.Split(textB, "\n")
	if base.Ext {
		textA, textB = extConstCalls(textA, textB)    // (base.Ext) функция модуля-константа – ext_witness_const.go
		textA, textB = extLocalSubst(textA, textB)    // (base.Ext) локальная константа процедуры – ext_witness_local.go
		textA, textB = extReassignSubst(textA, textB) // (base.Ext) каскад запасных вызовов – ext_witness_reassign.go
		textA, textB = extFlagSubst(textA, textB)     // (base.Ext) флаг проверок процедуры – ext_witness_flag.go
		textA, textB = extMemberSubst(textA, textB)   // (base.Ext) список констант процедуры – ext_witness_member.go
		textA, textB = extCountSubst(textA, textB)    // (base.Ext) счётчик строк табличной части – ext_witness_count.go
		textA, textB = extAccumSubst(textA, textB)    // (base.Ext) накопитель процедуры – ext_witness_accum.go
	}
	ma, mb := wModule(textA), wModule(textB)
	var psrc map[string]string
	var msets map[string]map[string][]any
	if base.Ext {
		psrc = extParamSources(mb) // (base.Ext) имя из параметра формы – ext_witness.go
		msets = extModuleSets(mb)  // (base.Ext) состояние формы, которое ставит модуль, – ext_witness.go
	}
	made := map[string]bool{}
	for _, p := range mb.Procs {
		if q := ma.Proc(p.Key); q == nil || q.Text != p.Text {
			made[p.Key] = true
		}
	}
	type named struct {
		name  string
		types []string
	}
	attrs := map[string]named{}
	tss := map[string]WitnessTS{}
	noName := false // имя None у реквизита или ТЧ: n.lower() у Python – AttributeError на первом изменении
	if meta != nil {
		for _, a := range meta.Attrs {
			noName = noName || a.Name == noneName
			attrs[py.Lower(a.Name)] = named{a.Name, a.Types}
		}
		for _, t := range meta.TS {
			noName = noName || t.Name == noneName
			tss[py.Lower(t.Name)] = t
		}
	}
	metaTruthy := meta != nil
	changes := wChanges(textA, textB, false)
	if replaced {
		changes = append(changes, extReplaced(textA, textB)...) // (base.Ext) ext_witness_replaced.go
	}
	for _, c := range changes {
		if noName {
			panic(errNoneLower)
		}
		ch := c.ch
		if base.Ext && c.proc != nil {
			if cp := extCallPath(mb, c.proc.Key); len(cp) > 0 {
				x := *ch // (base.Ext) и условия пути к месту вызова процедуры правки – ext_witness_callpath.go
				x.path = append(cp, ch.path...)
				ch = &x
			}
			if pa := ma.Proc(c.proc.Key); pa != nil {
				if mk := extMaskPath(pa, ch); len(mk) > 0 {
					x := *ch // (base.Ext) и ветки других присваиваний той же цели – ложны: ext_witness_mask.go
					x.path = wAppendCond(ch.path, mk...)
					ch = &x
				}
			}
		}
		if base.Ext && xt != nil {
			x := *ch // (base.Ext) типы реквизитов формы – домену перебора: ext_witness_typed.go
			x.xt = xt
			ch = &x
		}
		local := map[string]bool{}
		if metaTruthy {
			ast, ok := wAST(c.proc)
			if ok {
				for _, k := range bsl.Locals(ast.Body) {
					if _, isAttr := attrs[k]; !isAttr {
						local[k] = true
					}
				}
			}
		}
		var extLocals []string // (base.Ext) имена, которые присваивает процедура правки
		var extOwn []string    // (base.Ext) и её параметры
		if base.Ext {
			if ast, ok := wAST(c.proc); ok {
				extLocals = bsl.Locals(ast.Body)
				extOwn = slices.Clone(extLocals)
				for _, x := range ast.Params {
					extOwn = append(extOwn, x.Key)
				}
			}
		}
		loops := map[string]string{}
		for _, l := range ch.loops {
			loops[l.v] = wKey(l.coll)
		}
		where := func(k string) *wWhere {
			bits := strings.Split(k, ".")
			if x := extFolderWhere(bits, meta != nil && meta.Folders, local[bits[0]]); x != nil {
				return x
			}
			if len(bits) == 1 {
				if a, ok := attrs[bits[0]]; ok && !local[bits[0]] {
					return &wWhere{kind: "attr", name: a.name, types: a.types}
				}
			}
			if len(bits) == 2 && (bits[0] == "этотобъект" || bits[0] == "thisobject") {
				if a, ok := attrs[bits[1]]; ok {
					return &wWhere{kind: "attr", name: a.name, types: a.types}
				}
			}
			if len(bits) == 2 {
				if coll, ok := loops[bits[0]]; ok {
					ts := strings.TrimPrefix(strings.TrimPrefix(coll, "этотобъект."), "thisobject.")
					if t, ok := tss[ts]; ok {
						var hit *wWhere // {имя в нижнем регистре: ...}: одноимённая колонка ниже – она
						for _, col := range t.Cols {
							if col.Name == noneName {
								panic(errNoneLower)
							}
							if py.Lower(col.Name) == bits[1] {
								hit = &wWhere{kind: "ts", name: t.Name, col: col.Name, types: col.Types}
							}
						}
						if hit != nil {
							return hit
						}
					}
				}
			}
			return nil
		}
		typesOf := func(k string) []string {
			if w := where(k); w != nil {
				return w.types
			}
			return nil
		}
		argA, argB, argCall, hasArg := wNarrowAny(ch.a, ch.b)
		dch := ch
		if hasArg {
			dch = &wChange{kind: "значение", a: argA, b: argB, path: ch.path, loops: ch.loops, lineA: ch.lineA,
				lineB: ch.lineB, xt: ch.xt}
			if base.Ext {
				dch.path = extArgSiblings(ch, dch.path) // (base.Ext) части «И» условия с аргументом – ext_witness_argsib.go
			}
		}
		got := wDecide(dch, typesOf)
		line := ch.lineB
		if line == 0 {
			line = ch.lineA
		}
		f := WitnessFinding{Proc: c.name, Line: line, Kind: ch.kind, A: wSrc(la, ch.lineA, ch.kind),
			B: wSrc(lb, ch.lineB, ch.kind), Cases: got.cases, Same: got.cases > 0 && len(got.differ) == 0,
			Always: got.always, Example: canon.Obj{}, Inputs: []canon.Obj{}, Assume: []WitnessAssume{}}
		if hasArg {
			f.Arg = &WitnessArg{wShow(argCall.Fn), wShow(argA), wShow(argB)}
		}
		// parts – окружение env перебора g: входы контекста (data), допущения изменения (vals) и (base.Ext) пути
		// (xvals), данные сценария формы (xdata) и реквизиты модуля объекта (xobj)
		parts := func(g *wDecided, env wEnv) (data, vals, xvals, xdata, xin, xobj canon.Obj) {
			data, vals, xvals, xdata, xin = canon.Obj{}, canon.Obj{}, canon.Obj{}, canon.Obj{}, canon.Obj{}
			xobj = canon.Obj{}
			for i, k := range g.keys {
				v := env.vals[i]
				w := where(k)
				val := wData(v)
				if w == nil || val == wMiss {
					// не реквизит (переменная, параметр, свойство, поле выборки, вызов) – допущением ядра, если
					// имя – в самом изменении: путь к нему исполнитель и так проходит при неизвестном
					if !wCallsMade(g.exprs[k], made) {
						if x := wAssume(v, g.hints[k]); x != wMiss {
							if g.own[k] {
								vals = setKV(vals, k, x)
							}
							xvals = setKV(xvals, k, x) // (base.Ext) и условие пути: слияние путей теряет разницу
						}
					}
					// (base.Ext) «Объект.Реквизит» и «Параметры.Имя» модуля формы – данными сценария: известное
					// значение (пусто у нового, Проведен, параметр формы с типом – пусто) допущение не перекрывает
					xval := extDataVal(v, val) // (base.Ext) и строка – ext_witness_obj.go
					if root, attr, ok := strings.Cut(k, "."); base.Ext && ok && !strings.ContainsAny(attr, ".()[") &&
						xval != wMiss {
						switch root {
						case "объект", "object":
							_, name, _ := strings.Cut(g.names[k], ".")
							xdata = setKV(xdata, name, xval)
						case "параметры", "parameters":
							pv := xval
							if t := extEnumItemData(v); t != "" {
								pv = t // (base.Ext) значение перечисления – полной записью: ext_witness.go
							}
							xdata = setKV(xdata, g.names[k], pv)
						}
					}
					if a, x, ok := extEmptyData(k, g.names[k], v); base.Ext && ok {
						xdata = setKV(xdata, a, x) // (base.Ext) «Объект.А.Пустая()» – данными: ext_witness_isempty.go
					}
					if ts, rows, ok := extCountFilled(k, g.names[k], v); ok {
						xdata = setKV(xdata, ts, rows) // (base.Ext) строки есть – ext_witness_each.go
					}
					if n, ok := extObjData(k, g.names[k], xval); ok {
						xobj = setKV(xobj, n, xval) // (base.Ext) реквизит модуля объекта – ext_witness_obj.go
					}
					if ts, rows, ok := extObjCount(k, g.names[k], v); ok {
						xobj = setKV(xobj, ts, rows) // (base.Ext) строки табличной части – ext_witness_for.go
					}
					if ts, col, ok := extLoopRow(k, g.names[k], xval, ch.loops, extOwn); base.Ext && ok {
						xobj = extRowSet(xobj, ts, col, xval) // (base.Ext) строка цикла по ТЧ – ext_witness_rows.go
					}
					if p := extParamData(k, v, val, psrc); p != "" {
						if a, ok := strings.CutPrefix(p, extObjPrefix); ok {
							xdata = setKV(xdata, a, xval) // копия реквизита объекта – ext_witness.go
						} else {
							xdata = setKV(xdata, p, extParamValue(v, val))
						}
					} else if x := extStateData(k, v, c.proc.Key, extLocals, msets); x != wMiss {
						xdata = setKV(xdata, g.names[k], x) // (base.Ext) состояние формы – ext_witness.go
					}
					if x, ok := extInputValue(k, v, extLocals); base.Ext && ok {
						xin = setKV(xin, g.names[k], x) // (base.Ext) ввод в поле формы – ext_witness_input.go
					}
					continue
				}
				if w.kind == "attr" {
					data = setKV(data, w.name, val)
				} else {
					row := getKV(data, w.name)
					if row == nil {
						row = []canon.Obj{{}}
						data = setKV(data, w.name, row)
					}
					rows := row.([]canon.Obj)
					rows[0] = setKV(rows[0], w.col, val)
				}
			}
			if base.Ext {
				xdata = extTypedEmpty(xdata, xvals, psrc) // (base.Ext) пусто типа – ext_witness_procparam.go
				xdata = append(slices.Clone(data), xdata...)
			}
			return data, vals, xvals, xdata, xin, xobj
		}
		seenX := map[string]bool{}
		addX := func(g *wDecided, xdata, xvals, xin, xobj canon.Obj) { // (base.Ext) допущение сценария «при X»
			if xk := wReprItems(xdata) + "\x01" + wReprItems(xvals) + "\x01" + wReprItems(xin) + "\x01" +
				wReprItems(xobj); (len(xvals) > 0 ||
				len(xin) > 0) && !seenX[xk] && extAssumeN(f.ExtAssume, len(xvals) > 0) < wExamples {
				seenX[xk] = true
				names := canon.Obj{}
				for _, kv := range xvals {
					names = setKV(names, kv.K, g.names[kv.K])
				}
				f.ExtAssume = append(f.ExtAssume, WitnessAssume{Data: xdata, Values: xvals, Names: names, Input: xin,
					Links: extSysLinks(xvals, g.hints), Obj: xobj})
			}
		}
		gotX := got // (base.Ext) допущения «при X» – и с условиями ранних выходов пути (ext_witness_exit.go)
		if base.Ext && (extExitIn(dch.path) || len(dch.sib) > 0) {
			if x := wDecideX(dch, typesOf, true); len(x.differ) > 0 {
				gotX = x
			}
		}
		if x, ok := extDecideOpaque(dch, typesOf, got); ok && gotX == got {
			gotX = x // (base.Ext) значение, которого перебор не вычисляет, – ext_witness_opaque.go
		}
		if len(got.differ) > 0 {
			env := got.differ[0]
			for i, k := range got.keys {
				f.Example = setKV(f.Example, got.names[k], wText(env.vals[i]))
			}
			seen, seenA := map[string]bool{}, map[string]bool{}
			for _, env := range got.differ {
				data, vals, xvals, xdata, xin, xobj := parts(got, env)
				key := wReprItems(data)
				if len(data) > 0 && !seen[key] && len(f.Inputs) < wExamples {
					seen[key] = true
					f.Inputs = append(f.Inputs, data)
				}
				key += "\x01" + wReprItems(vals)
				if len(vals) > 0 && !seenA[key] && len(f.Assume) < wExamples {
					seenA[key] = true
					names := canon.Obj{}
					for _, kv := range vals {
						names = setKV(names, kv.K, got.names[kv.K])
					}
					f.Assume = append(f.Assume, WitnessAssume{Data: data, Values: vals, Names: names})
				}
				if base.Ext && gotX == got {
					addX(got, xdata, xvals, xin, xobj)
				}
				if len(f.Inputs) >= wExamples && len(f.Assume) >= wExamples &&
					(!base.Ext || gotX != got || extAssumeN(f.ExtAssume, true) >= wExamples) {
					break
				}
			}
		}
		if gotX != got {
			for _, env := range gotX.differ {
				_, _, xvals, xdata, xin, xobj := parts(gotX, env)
				if addX(gotX, xdata, xvals, xin, xobj); extAssumeN(f.ExtAssume, true) >= wExamples {
					break
				}
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// wNarrowAny – wNarrow для сторон изменения: только выражения.
func wNarrowAny(a, b any) (bsl.Expr, bsl.Expr, *bsl.F, bool) {
	ea, okA := a.(bsl.Expr)
	eb, okB := b.(bsl.Expr)
	if !okA || !okB {
		return nil, nil, nil, false
	}
	return wNarrow(ea, eb)
}

// setKV – d[k] = v у словаря в порядке вставки.
func setKV(o canon.Obj, k string, v any) canon.Obj {
	for i := range o {
		if o[i].K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}

func getKV(o canon.Obj, k string) any {
	for _, kv := range o {
		if kv.K == k {
			return kv.V
		}
	}
	return nil
}

// wReprItems – repr(sorted(d.items())) для сравнения: тот же набор пар – тот же текст.
func wReprItems(o canon.Obj) string {
	keys := make([]string, len(o))
	for i, kv := range o {
		keys[i] = kv.K
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(py.ReprStr(k))
		b.WriteByte(':')
		b.WriteString(wReprVal(getKV(o, k)))
		b.WriteByte(';')
	}
	return b.String()
}

func wReprVal(v any) string {
	switch x := v.(type) {
	case []canon.Obj:
		var b strings.Builder
		b.WriteByte('[')
		for _, r := range x {
			b.WriteString(canon.PyRepr(r))
			b.WriteByte(',')
		}
		b.WriteByte(']')
		return b.String()
	case canon.Obj:
		return canon.PyRepr(x)
	case nil, bool, string, int64, *big.Int, float64:
		return canon.PyRepr(x)
	}
	panic("witness: значение данных неизвестного вида")
}

// wCallsMade – вызов процедуры модуля из procs (по имени, без «ЭтотОбъект.»).
func wCallsMade(e bsl.Expr, procs map[string]bool) bool {
	f, ok := e.(*bsl.F)
	if !ok {
		return false
	}
	n, ok := f.Fn.(*bsl.N)
	return ok && procs[n.Key]
}

// wSrc – текст оператора в исходнике с номера строки: условие во много строк – целиком (до «Тогда»).
func wSrc(lines []string, line int, kind string) string {
	if line == 0 || line > len(lines) {
		return "(нет)"
	}
	var got []string
	for _, x := range lines[line-1 : min(len(lines), line-1+wSrcLines)] {
		got = append(got, py.Strip(x))
		if wSrcEnd[kind].Search(x) != nil {
			break
		}
	}
	return strings.Join(got, " ")
}

// wAssume – значение перебора → допущение ядра (core rt/expressions.assumptions) | wMiss. Пусто без подсказки, с
// чем имя сравнивают или проверяют на заполненность, – не переводится: какого оно типа, неизвестно. Имя, которое
// сравнивают с типом, – только тип: «иной тип» и пусто ядру не передать.
func wAssume(v any, hs *wHintSet) any {
	if it, ok := v.(*wItem); ok && strings.HasPrefix(it.key, "тип.") {
		return canon.O("type", py.Slice(it.text, 5, py.Len(it.text)-2))
	}
	for _, h := range hs.list() {
		if it, ok := h.c.(*wItem); ok && h.kind == "eq" && strings.HasPrefix(it.key, "тип.") {
			return wMiss
		}
	}
	switch x := v.(type) {
	case nil:
		if base.Ext && extEqNil(hs) { // (base.Ext) Неопределено – допущением Неопределено: ext_witness_const.go
			return nil
		}
	case bool, int64, *big.Int, float64:
		return v
	case string:
		if base.Ext {
			return extAssumeStrV(x) // (base.Ext) сравнение со строкой – ext_witness_const.go
		}
	case wDate:
		return canon.O("date", x.s)
	case *wOpaque:
		if x == wFilled || x == wOther {
			return "заполнено"
		}
		if hs.has("date") {
			return canon.O("date", "00010101000000")
		}
		if base.Ext && x == wEmpty && extEqNil(hs) { // (base.Ext) пусто – не Неопределено: ext_witness_const.go
			return wMiss
		}
		for _, h := range hs.list() {
			if h.kind == "filled" || h.kind == "eq" || h.kind == "link" {
				return nil
			}
		}
		return wMiss
	case *wItem:
		bits := strings.Split(x.key, ".")
		if kind, ok := wManagers[bits[0]]; ok && len(bits) == 3 {
			return wManagerText(kind, x.text)
		}
	}
	return wMiss
}

// wManagerText – «Вид.Имя.Элемент» по тексту значения «Менеджер.Имя.Элемент»: у Python распаковка двух частей –
// другое число частей – ValueError.
func wManagerText(kind, text string) string {
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		panic(&WitnessError{"ValueError", "too many values to unpack (expected 2)"})
	}
	return kind + "." + parts[1] + "." + parts[2]
}

// WitnessAssumeText – witness.assume_text: значение допущения текстом метки контекста.
func WitnessAssumeText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "Истина"
		}
		return "Ложь"
	case nil:
		return "пусто"
	case canon.Obj:
		if t := getKV(x, "type"); t != nil {
			return `Тип("` + t.(string) + `")`
		}
		if s, ok := getKV(x, "str").(string); ok && base.Ext { // (base.Ext) строка явно – ext_witness_const.go
			return `"` + s + `"`
		}
		d := getKV(x, "date").(string)
		if d != "00010101000000" {
			return wText(wDate{d})
		}
		return "пустая дата"
	case float64:
		if py.IsInteger(x) {
			return py.Str(py.ToInt(x))
		}
	case string:
		if base.Ext && x != "заполнено" && strings.Count(x, ".") != 2 { // (base.Ext) строка сравнения – в кавычках
			return `"` + x + `"`
		}
		return x
	}
	return py.Str(v)
}

// wData – значение перебора → данные сценария (как у edit_inputs) | wMiss – не переводится.
func wData(v any) any {
	switch x := v.(type) {
	case bool, int64, *big.Int, float64:
		return v
	case *wOpaque:
		if x == wEmpty {
			return ""
		}
		return "заполнено"
	case *wItem:
		bits := strings.Split(x.key, ".")
		if bits[0] == "перечисления" || bits[0] == "enums" {
			parts := strings.Split(x.text, ".")
			return parts[len(parts)-1]
		}
		if kind, ok := wManagers[bits[0]]; ok && len(bits) == 3 {
			return wManagerText(kind, x.text)
		}
	}
	return wMiss
}
