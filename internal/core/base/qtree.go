// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py, engine/core/dcs.py
package base

import (
	"reflect"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// ---------- разбор запроса для исполнения по строкам (dcs.select): типы и обход деревьев ----------
// Разбор строит пакет dcs (dcs.Select, dcs.Expression), читают base и rt. Выражение – кортеж Python (Tuple): первым –
// вид узла (строка), дальше – части по порядку, как у Python:
//
//	("lit", литерал) – литерал: ("num", float64) | ("str", s) | ("bool", b) | ("undef",) | ("null",) |
//	  ("value", "Вид.Имя.Значение") | ("type", "Вид.Имя");
//	("par", имя в нижнем регистре), ("path", (имена...)), ("neg", x), ("op", знак, a, b), ("cmp", знак, a, b),
//	("and" | "or", a, b), ("not", x), ("in" | "inh", x, (элементы...), НЕ), ("between", x, от, до, НЕ),
//	("like", x, шаблон, спецсимвол | nil, НЕ), ("isnull", x, НЕ), ("refs", x, "Вид.Имя"),
//	("case", предмет | nil, ((когда, тогда)...), иначе | nil), ("fn", имя, (аргументы...; единица периода –
//	  ("unit", имя))), ("agg", имя, РАЗЛИЧНЫЕ, аргумент | nil – *), ("cast", x, ("string" | "number" | "date" |
//	  "bool", длина int64 | nil) | ("ref", вид, имя)), ("insub", x, *QQuery, НЕ), ("attr", x, (поля...)),
//	("tsel", (части пути к табличной части), QCols) – вложенная выборка табличной части.
//
// Колонка части – ("col", псевдоним string | nil, выражение) | ("star", псевдоним источника в нижнем регистре | nil).
// Узлы, которые добавляет rt (("dcx", ...)), – тоже Tuple. Разбор общий (кеш dcs): не менять, правка – копией.

// QCols – список Python в узле выражения (колонки «tsel»): обходы, которые в Python берут только tuple, его
// пропускают, а с isinstance(x, (tuple, list)) – обходят.
type QCols []Tuple

// Tuple – tuple(l): те же узлы кортежем.
func (l QCols) Tuple() Tuple {
	if len(l) == 0 {
		return nil
	}
	t := make(Tuple, len(l))
	for i, c := range l {
		t[i] = c
	}
	return t
}

// QQuery – разбор запроса пакета: части объединения, ВСЕ у каждой следующей части, УПОРЯДОЧИТЬ ПО, ПОМЕСТИТЬ ("" –
// None).
type QQuery struct {
	Parts  []*QPart
	Unions []bool
	Order  []QOrder
	Into   string
	Append bool // первая часть – ДОБАВИТЬ (к помещённой временной таблице)
}

// QOrder – элемент УПОРЯДОЧИТЬ ПО: выражение и по убыванию.
type QOrder struct {
	E    Tuple
	Desc bool
}

// QPart – часть объединения: РАЗЛИЧНЫЕ, ПЕРВЫЕ N (nil – None; int64 | *big.Int), колонки, ПОМЕСТИТЬ ("" – None),
// источники, ГДЕ, СГРУППИРОВАТЬ ПО (nil – None), ИМЕЮЩИЕ (nil у выражения – None).
type QPart struct {
	Distinct bool
	Top      Value
	Cols     []Tuple
	Into     string
	From     []*QSrc
	Where    Tuple
	Group    []Tuple
	Having   Tuple
	// Append – ДОБАВИТЬ Into вместо ПОМЕСТИТЬ: строки добавляются к уже помещённым
	Append bool
	// GroupSets – СГРУППИРОВАТЬ ПО ГРУППИРУЮЩИМ НАБОРАМ: наборы по порядку (nil – нет; Group – их поля без повторов)
	GroupSets [][]Tuple
}

// TreeEq – == Python у деревьев запроса (кортежи, словари вложенных запросов): поэлементно, вглубь.
func TreeEq(a, b Tuple) bool { return reflect.DeepEqual(a, b) }

// QSrc – источник части: Kind "param" | "temp" | "meta" | "sub" | "nest"; Name – параметр или временная таблица (в
// нижнем регистре); Meta – (вид, имя, подтаблица, есть параметры) и Params – параметры виртуальной таблицы (nil – None;
// элемент – Tuple или nil – не задан); Query – вложенный запрос; From – источники вложенного соединения («А СОЕДИНЕНИЕ Б
// СОЕДИНЕНИЕ В ПО ... ПО ...»); Alias – в нижнем регистре ("" – None, у nest); Join – "" (первый, None) | "cross" | "inner"
// | "left" | "right" | "full"; On – условие ПО (nil – None).
type QSrc struct {
	Kind   string
	Name   string
	Meta   QMeta
	Params []Value
	Query  *QQuery
	From   []*QSrc
	Alias  string
	Join   string
	On     Tuple
}

// QMeta – источник-объект метаданных: вид, имя, подтаблица ("" – None), есть ли скобки параметров.
type QMeta struct {
	Kind, Name, Sub string
	Args            bool
}

// QFlat – _q_flat: источники части запроса без вложенных соединений (их источники – по порядку).
func QFlat(srcs []*QSrc) []*QSrc {
	var out []*QSrc
	for _, s := range srcs {
		if s.Kind == "nest" {
			out = append(out, QFlat(s.From)...)
		} else {
			out = append(out, s)
		}
	}
	return out
}

// isTuple – isinstance(x, tuple) и непустой.
func isTuple(x Value) (Tuple, bool) {
	t, ok := x.(Tuple)
	return t, ok && len(t) > 0
}

// QPaths – _q_paths: псевдонимы (нижний регистр) в полях «Псевдоним.Поле» выражения запроса; вложенный запрос – свои.
func QPaths(x Value) map[string]bool {
	out := map[string]bool{}
	var walk func(y Value)
	walk = func(y Value) {
		t, ok := isTuple(y)
		if !ok {
			return
		}
		switch t[0] {
		case "path":
			if p := t[1].(Tuple); len(p) >= 2 {
				out[py.Lower(p[0].(string))] = true
			}
			return
		case "insub":
			walk(t[1])
			return
		}
		for _, z := range t {
			if _, ok := z.(Tuple); ok {
				walk(z)
			}
		}
	}
	walk(x)
	return out
}

// QField – _q_field: поле источника alias в выражении запроса: «Псевдоним.Поле», «Поле» (источник в части один),
// «ВЫРАЗИТЬ(... КАК Тип)» от них → (поле в нижнем регистре, тип ВЫРАЗИТЬ | nil); иначе ("", nil).
func QField(x Value, alias string, single bool) (string, Value) {
	t, ok := isTuple(x)
	if ok && t[0] == "cast" {
		if f, _ := QField(t[1], alias, single); f != "" {
			return f, t[2]
		}
		return "", nil
	}
	if ok && t[0] == "path" {
		p := t[1].(Tuple)
		if len(p) == 2 && py.Lower(p[0].(string)) == alias {
			return py.Lower(p[1].(string)), nil
		}
		if len(p) == 1 && single {
			return py.Lower(p[0].(string)), nil
		}
	}
	return "", nil
}

// QOwn – _q_own: часть условия «Поле источника = Выражение» (в любую сторону, выражение без полей этого источника) →
// (поле в нижнем регистре, выражение); иначе ("", nil).
func QOwn(c Tuple, alias string, single bool) (string, Value) {
	if c[0] == "cmp" && c[1] == "=" {
		for _, ab := range [][2]Value{{c[2], c[3]}, {c[3], c[2]}} {
			f, _ := QField(ab[0], alias, single)
			if f != "" && !QPaths(ab[1])[alias] && !(single && QHasBare(ab[1])) {
				return f, ab[1]
			}
		}
	}
	return "", nil
}

// QHasBare – _q_has_bare: в выражении есть поле без псевдонима («Поле»).
func QHasBare(x Value) bool {
	t, ok := isTuple(x)
	if !ok {
		return false
	}
	if t[0] == "path" {
		return len(t[1].(Tuple)) == 1
	}
	for _, z := range t {
		if _, ok := z.(Tuple); ok && QHasBare(z) {
			return true
		}
	}
	return false
}

// QScope – соединённый источник для QRefs: псевдоним и его колонки (в нижнем регистре).
type QScope struct {
	Alias string
	Cols  map[string]bool
}

// QRefs – _q_refs: псевдонимы источников, поля которых нужны выражению запроса (scope – соединённые); поле, которое не
// отнести к одному из них, или вложенный запрос – ok = false (None).
func QRefs(x Value, scope []QScope) (map[string]bool, bool) {
	names := map[string]bool{}
	for _, s := range scope {
		names[s.Alias] = true
	}
	out := map[string]bool{}
	var walk func(y Value) bool
	walk = func(y Value) bool {
		t, ok := isTuple(y)
		if !ok {
			return true
		}
		if k, isStr := t[0].(string); isStr {
			switch k {
			case "path":
				p := t[1].(Tuple)
				low := py.Lower(p[0].(string))
				if len(p) > 1 && names[low] {
					out[low] = true
					return true
				}
				var hits []string
				for _, s := range scope {
					if s.Cols[low] {
						hits = append(hits, s.Alias)
					}
				}
				if len(hits) == 1 {
					out[hits[0]] = true
					return true
				}
				return false
			case "insub":
				return false
			case "lit", "par", "unit":
				return true
			}
			for _, z := range t[1:] {
				if !walk(z) {
					return false
				}
			}
			return true
		}
		for _, z := range t {
			if !walk(z) {
				return false
			}
		}
		return true
	}
	if walk(x) {
		return out, true
	}
	return nil, false
}

// QConj – _q_conj: условие запроса → части, соединённые «И».
func QConj(x Tuple) []Tuple {
	if x == nil {
		return nil
	}
	if x[0] == "and" {
		return append(QConj(x[1].(Tuple)), QConj(x[2].(Tuple))...)
	}
	return []Tuple{x}
}

// QStrip – _q_strip: условие части по одному её источнику: поле «Псевдоним.Поле» → «Поле» (без псевдонима – если
// источник один); поле другого источника – nil (None).
func QStrip(x Value, alias string, single bool) Value {
	t, ok := x.(Tuple)
	if !ok {
		return x
	}
	if len(t) > 0 && t[0] == "path" {
		p := t[1].(Tuple)
		if len(p) >= 2 && py.Lower(p[0].(string)) == alias {
			return Tuple{"path", slices.Clone(p[1:])}
		}
		if single && len(p) == 1 {
			return x
		}
		return nil
	}
	out := make(Tuple, 0, len(t))
	for _, y := range t {
		if _, isT := y.(Tuple); isT {
			z := QStrip(y, alias, single)
			if z == nil {
				return nil
			}
			out = append(out, z)
		} else {
			out = append(out, y)
		}
	}
	return out
}

// QOrderOut – _q_order_out: УПОРЯДОЧИТЬ ПО у объединения – по колонкам результата (псевдоним или последняя часть
// пути); не колонка – порядок не меняется.
func QOrderOut(rows [][]Value, names []string, order []QOrder) [][]Value {
	lows := make([]string, len(names))
	for i, n := range names {
		lows[i] = py.Lower(n)
	}
	for i := len(order) - 1; i >= 0; i-- {
		node, desc := order[i].E, order[i].Desc
		if node[0] != "path" {
			continue
		}
		p := node[1].(Tuple)
		col := py.Lower(p[len(p)-1].(string))
		j := slices.Index(lows, col)
		if j < 0 {
			continue
		}
		keys := make([]QSortKey, len(rows))
		idx := make([]int, len(rows))
		for k, r := range rows {
			keys[k], idx[k] = QSortKeyOf(r[j]), k
		}
		// sorted(key, reverse=desc): устойчиво, равные – в исходном порядке
		slices.SortStableFunc(idx, func(a, b int) int {
			x, y := keys[a], keys[b]
			if desc {
				x, y = y, x
			}
			if x.Less(y) {
				return -1
			}
			if y.Less(x) {
				return 1
			}
			return 0
		})
		sorted := make([][]Value, len(rows))
		for k, n := range idx {
			sorted[k] = rows[n]
		}
		rows = sorted
	}
	return rows
}

// QHasAgg – _q_has_agg: выражение запроса с агрегатной функцией; с MECH platform – и в аргументах функции и ветках
// ВЫБОР (кортеж узлов, а не узел: ЕСТЬNULL(СУММА(...), 0) – агрегат, запрос группирует).
func (rt *Rt) QHasAgg(x Value) bool {
	if l, ok := x.(QCols); ok {
		// список колонок «tsel»: первым – узел, а не имя, как у кортежа узлов
		x = l.Tuple()
	}
	t, ok := isTuple(x)
	if !ok {
		return false
	}
	k, isStr := t[0].(string)
	if !isStr {
		// кортеж узлов (аргументы функции, ветки ВЫБОР): без механизма первый пропускался, как имя узла
		ys := t[1:]
		if rt.Mech.Platform {
			ys = t
		}
		for _, y := range ys {
			if rt.QHasAgg(y) {
				return true
			}
		}
		return false
	}
	switch k {
	case "agg":
		return true
	case "lit", "par", "path", "unit":
		return false
	}
	for _, y := range t[1:] {
		_, isT := y.(Tuple)
		_, isL := y.(QCols)
		if (isT || isL) && rt.QHasAgg(y) {
			return true
		}
	}
	return false
}

// DcxHints – _dcx_hints: отбор компоновки (dcx_filter: ("grp", вид, элементы) | ("cmp", поле, сравнение, значение,
// ...)) → {поле в нижнем регистре: [значения]} – требования «равно» и «в списке» в любой его ветке: по ним пример
// мастера строит записи, которые этот отбор ищет (q_reg_rows).
func DcxHints(flt []Tuple) *py.Dict[string, []Value] {
	out := py.NewDict[string, []Value]()
	var walk func(items []Tuple)
	walk = func(items []Tuple) {
		for _, it := range items {
			if len(it) == 0 {
				continue
			}
			if it[0] == "grp" {
				walk(it[2].([]Tuple))
				continue
			}
			f, isStr := it[1].(string)
			if it[0] != "cmp" || !isStr {
				continue
			}
			switch it[2] {
			case "equal", "inlist", "inlistbyhierarchy", "inhierarchy":
			default:
				continue
			}
			var vals []Value
			c, isColl := it[3].(*Coll)
			switch {
			case isColl && (c.Kind == "array" || c.Kind == "farray"):
				vals = slices.Clone(Bd(c, nil).L().V)
			case isColl && c.Kind == "p:list:vl":
				for _, x := range Bd(c, nil).L().V {
					vals = append(vals, Prop(x, "значение", U, nil))
				}
			default:
				vals = []Value{it[3]}
			}
			low := py.Lower(f)
			key := strings.TrimRight(low, ".")
			if key == "" {
				key = low
			}
			got, _ := out.Get(key)
			if got == nil {
				got = []Value{}
			}
			for _, v := range vals {
				if v != U {
					got = append(got, v)
				}
			}
			out.Set(key, got)
		}
	}
	walk(flt)
	return out
}
