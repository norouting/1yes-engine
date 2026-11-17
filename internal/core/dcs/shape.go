// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
package dcs

import (
	"fmt"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- тип поля набора данных из запроса и разбор запроса для примерных записей ----------

// srcKinds – _SRC_KINDS: вид источника запроса (нижний регистр) → вид метаданных.
var srcKinds = map[string]string{"справочник": "Catalog", "catalog": "Catalog", "документ": "Document",
	"document": "Document", "регистрнакопления": "AccumulationRegister", "accumulationregister": "AccumulationRegister",
	"регистрсведений": "InformationRegister", "informationregister": "InformationRegister",
	"регистрбухгалтерии": "AccountingRegister", "accountingregister": "AccountingRegister",
	"регистррасчета": "CalculationRegister", "calculationregister": "CalculationRegister",
	"перечисление": "Enum", "enum": "Enum",
	"планвидовхарактеристик": "ChartOfCharacteristicTypes", "chartofcharacteristictypes": "ChartOfCharacteristicTypes",
	"плансчетов": "ChartOfAccounts", "chartofaccounts": "ChartOfAccounts",
	"планвидоврасчета": "ChartOfCalculationTypes", "chartofcalculationtypes": "ChartOfCalculationTypes",
	"бизнеспроцесс": "BusinessProcess", "businessprocess": "BusinessProcess",
	"задача": "Task", "task": "Task",
	"планобмена": "ExchangePlan", "exchangeplan": "ExchangePlan"}

// SrcKind – _SRC_KINDS.get(слово в нижнем регистре): вид метаданных источника запроса; "" – не источник.
func SrcKind(low string) string { return srcKinds[low] }

// querySrcKinds – _QUERY_SRC_KINDS: источник только языка запросов: таблица константы «Константа.Имя».
var querySrcKinds = map[string]string{"константа": "Constant", "constant": "Constant"}

// constantsTable – _CONSTANTS_TABLE: таблица констант «Константы».
var constantsTable = map[string]bool{"константы": true, "constants": true}

// RefKinds – _REF_KINDS: виды метаданных со ссылкой.
var RefKinds = map[string]bool{"Catalog": true, "Document": true, "Enum": true, "ChartOfCharacteristicTypes": true,
	"ChartOfAccounts": true, "ChartOfCalculationTypes": true, "BusinessProcess": true, "Task": true,
	"ExchangePlan": true}

// virtual – _VIRTUAL: виртуальные таблицы регистров: суффиксы ресурсов (ресурс – число).
var virtual = map[string][]string{"остатки": {"Остаток"}, "balance": {"Остаток"},
	"обороты": {"Оборот", "Приход", "Расход"}, "turnovers": {"Оборот", "Приход", "Расход"},
	"остаткииобороты":     {"НачальныйОстаток", "КонечныйОстаток", "Оборот", "Приход", "Расход"},
	"balanceandturnovers": {"НачальныйОстаток", "КонечныйОстаток", "Оборот", "Приход", "Расход"},
	"срезпоследних":       {""}, "slicelast": {""}, "срезпервых": {""}, "slicefirst": {""}}

// stdCols – _STD_COLS: стандартные поля → тип ("ref" – ссылка своего объекта).
var stdCols = map[string]string{"ссылка": "ref", "ref": "ref", "родитель": "ref", "parent": "ref",
	"наименование": "xs:string", "description": "xs:string", "код": "xs:string", "code": "xs:string",
	"номер": "xs:string", "number": "xs:string", "дата": "xs:dateTime", "date": "xs:dateTime",
	"период": "xs:dateTime", "period": "xs:dateTime", "номерстроки": "xs:decimal", "linenumber": "xs:decimal",
	"пометкаудаления": "xs:boolean", "deletionmark": "xs:boolean", "проведен": "xs:boolean",
	"posted": "xs:boolean", "активность": "xs:boolean", "active": "xs:boolean"}

const kwEndFrom = `\b(?:ГДЕ|WHERE|СГРУППИРОВАТЬ|GROUP|ИМЕЮЩИЕ|HAVING|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|` +
	`ИНДЕКСИРОВАТЬ|INDEX|ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE)\b`

func refType(kind, name string) string { return "cfg:" + kind + "Ref." + name }

// litKinds – _LIT_KINDS.
var litKinds = map[string]string{"перечисление": "Enum", "enum": "Enum", "справочник": "Catalog",
	"catalog": "Catalog", "документ": "Document", "document": "Document", "плансчетов": "ChartOfAccounts",
	"chartofaccounts": "ChartOfAccounts", "планвидовхарактеристик": "ChartOfCharacteristicTypes",
	"chartofcharacteristictypes": "ChartOfCharacteristicTypes", "планвидоврасчета": "ChartOfCalculationTypes",
	"chartofcalculationtypes": "ChartOfCalculationTypes", "бизнеспроцесс": "BusinessProcess",
	"businessprocess": "BusinessProcess", "задача": "Task", "task": "Task", "планобмена": "ExchangePlan",
	"exchangeplan": "ExchangePlan"}

var (
	reNum      = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	reStrLit   = pyre.MustCompile(`"(?:[^"]|"")*"`, pyre.S)
	reLineBar  = pyre.MustCompile(`\n\s*\|`, 0)
	reValueLit = pyre.MustCompile(`(?:ЗНАЧЕНИЕ|VALUE)\s*\(\s*(\w+)\s*\.\s*(\w+)\s*\.\s*(\w+)\s*\)`, pyre.I)
	reDateLit  = pyre.MustCompile(`(?:ДАТАВРЕМЯ|DATETIME)\s*\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)`+
		`(?:\s*,\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+))?\s*\)`, pyre.I)
)

// Literal – _literal: литерал колонки запроса → вид значения (Tuple как в shape "lits") или nil – выражение. Строка
// очищенного запроса – «"S"»: её текст – text (ok = false – неизвестен).
func Literal(expr, text string, ok bool) base.Tuple {
	e := py.Strip(expr)
	low := py.Lower(e)
	if e == `"S"` {
		if ok {
			return base.Tuple{"str", text}
		}
		return nil
	}
	switch low {
	case "неопределено", "undefined":
		return base.Tuple{"undef"}
	case "null":
		return base.Tuple{"null"}
	case "истина", "true", "ложь", "false":
		return base.Tuple{"bool", low == "истина" || low == "true"}
	}
	if reNum.FullMatch(e) != nil {
		return base.Tuple{"num", py.ParseFloat(e)}
	}
	if reStrLit.FullMatch(e) != nil {
		return base.Tuple{"str", strings.ReplaceAll(reLineBar.Sub("\n", e[1:len(e)-1], 0), `""`, `"`)}
	}
	if x := reValueLit.FullMatch(e); x != nil {
		if kind := litKinds[py.Lower(x.Group(1))]; kind != "" {
			if g3 := py.Lower(x.Group(3)); g3 == "пустаяссылка" || g3 == "emptyref" {
				return base.Tuple{"empty", kind, x.Group(2)}
			}
			if kind == "Enum" {
				return base.Tuple{"enum", x.Group(2), x.Group(3)}
			}
			return nil
		}
	}
	if d := reDateLit.FullMatch(e); d != nil {
		var v [6]any
		for i := range v {
			g, ok := d.GroupOK(i + 1)
			if !ok {
				g = "0"
			}
			v[i] = py.IntFromStr(g)
		}
		return base.Tuple{"date", fmt.Sprintf("%s%s%s%s%s%s", zpad(v[0], 4), zpad(v[1], 2), zpad(v[2], 2), zpad(v[3], 2),
			zpad(v[4], 2), zpad(v[5], 2))}
	}
	return nil
}

// zpad – f"{n:0Nd}" для int Python (int64 | *big.Int): знак – перед нулями.
func zpad(n any, w int) string {
	s := py.Str(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
		w--
	}
	if len(s) < w {
		s = strings.Repeat("0", w-len(s)) + s
	}
	if neg {
		return "-" + s
	}
	return s
}

// Shape – разбор запроса для примерных записей (shape): первая часть объединения.
type Shape struct {
	// Src – главный источник (первый в ИЗ): ("meta", вид, имя, подтаблица | nil) | ("temp", имя) | ("param", имя) |
	// nil; Alias – его псевдоним ("" – None).
	Src   base.Tuple
	Alias string
	// HasAlias – Alias задан (не None).
	HasAlias bool
	Eq, In   [][2]string // (выражение, параметр): «выражение = &П», «выражение В (&П)»
	// Items – (псевдоним колонки, выражение без пробелов).
	Items [][2]string
	// Lits – {псевдоним в нижнем регистре: литерал колонки} (Literal).
	Lits   *py.Dict[string, base.Tuple]
	Totals []string // поля ИТОГИ ПО
	// Top – ПЕРВЫЕ N (int Python); nil – ключа нет.
	Top          any
	Inh, Ne, Nin [][2]string
	LitsIn       []LitsIn
	// Sources – {псевдоним в нижнем регистре: источник как Src}; nil – ключа нет (нет ВЫБРАТЬ).
	Sources *py.Dict[string, base.Tuple]
	// On – условия соединения «Псевдоним.Поле = &П»: {псевдоним: [(поле, параметр)]}; nil – ключа нет.
	On *py.Dict[string, [][2]string]
}

// LitsIn – «= ЗНАЧЕНИЕ(...)», «В (литералы)»: выражение, литералы, НЕ.
type LitsIn struct {
	Expr string
	Lits []base.Tuple
	Not  bool
}

var (
	reShapeHead = pyre.MustCompile(`^\s*(?:(?:РАЗРЕШЕННЫЕ|ALLOWED|РАЗЛИЧНЫЕ|DISTINCT)\s+|(?:ПЕРВЫЕ|TOP)\s+\d+\s+)*`, fI)
	reTop       = pyre.MustCompile(`\b(?:ПЕРВЫЕ|TOP)\s+(\d+)`, fI)
	reWs        = pyre.MustCompile(`\s+`, 0)
	reKwEndFrom = pyre.MustCompile(kwEndFrom, fI)
	reJoins     = pyre.MustCompile(`,|\b(?:(?:ЛЕВОЕ|ПРАВОЕ|ПОЛНОЕ|ВНУТРЕННЕЕ|LEFT|RIGHT|FULL|INNER)\s+)?`+
		`(?:(?:ВНЕШНЕЕ|OUTER)\s+)?(?:СОЕДИНЕНИЕ|JOIN)\b`, fI)
	reShapeSrc  = pyre.MustCompile(`\s*(&?[\w.]+)(?:\s*\([^()]*(?:\([^()]*\)[^()]*)*\))?\s*(?:(?:КАК|AS)\s+(\w+))?`, fI)
	reOn        = pyre.MustCompile(`\b(?:ПО|ON)\b`, fI)
	reAnd       = pyre.MustCompile(`\b(?:И|AND)\b`, fI)
	reOnEq      = pyre.MustCompile(`\s*\(?\s*(\w+)\.(\w+)\s*=\s*&(\w+)\s*\)?\s*`, fI)
	reWhere     = pyre.MustCompile(`\b(?:ГДЕ|WHERE)\b`, fI)
	reWhereStop = pyre.MustCompile(`\b(?:СГРУППИРОВАТЬ|GROUP|ИМЕЮЩИЕ|HAVING|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|ИНДЕКСИРОВАТЬ|INDEX|`+
		`ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE)\b`, fI)
	reCEq    = pyre.MustCompile(`\s*\(?\s*([\w.]+)\s*=\s*&(\w+)\s*\)?\s*`, fI)
	reCIn    = pyre.MustCompile(`\s*\(?\s*([\w.]+)\s+(?:В|IN)\s*\(\s*&(\w+)\s*\)\s*\)?\s*`, fI)
	reCInh   = pyre.MustCompile(`\s*\(?\s*([\w.]+)\s+(?:В|IN)\s+(?:ИЕРАРХИИ|HIERARCHY)\s*\(\s*&(\w+)\s*\)\s*\)?\s*`, fI)
	reCNe    = pyre.MustCompile(`\s*\(?\s*([\w.]+)\s*<>\s*&(\w+)\s*\)?\s*`, fI)
	reCNotEq = pyre.MustCompile(`\s*\(?\s*(?:НЕ|NOT)\s+\(?\s*([\w.]+)\s*=\s*&(\w+)\s*\)?\s*\)?\s*`, fI)
	reCNin   = pyre.MustCompile(`\s*\(?\s*(?:НЕ|NOT)\s+([\w.]+)\s+(?:В|IN)\s*\(\s*&(\w+)\s*\)\s*\)?\s*`, fI)
	reCLits  = pyre.MustCompile(`(НЕ\s+|NOT\s+)?([\w.]+)\s*(=|<>|(?:В|IN)\b)\s*(.+)`, fI)
	reTotals = pyre.MustCompile(`\b(?:ИТОГИ|TOTALS)\b`, fI)
	reBy     = pyre.MustCompile(`\b(?:ПО|BY)\b`, fI)
	reHier   = pyre.MustCompile(`\b(?:ИЕРАРХИЯ|HIERARCHY|ТОЛЬКО\s+ИЕРАРХИЯ|ONLY\s+HIERARCHY)\b`, fI)
)

// ShapeOf – shape(stmt, strings): разбор запроса для примерных записей (первая часть объединения). strs nil – None.
func ShapeOf(stmt string, strs []string, hasStrs bool) *Shape {
	part := splitTop(stmt, reUnionAll)[0]
	m := Mask(part)
	out := &Shape{Lits: py.NewDict[string, base.Tuple]()}
	s := reSelect.Search(m)
	if s == nil {
		return out
	}
	rest := m[s.End(0):]
	var body string
	if f := reIntoOrFrom.Search(rest); f != nil {
		body = part[s.End(0) : s.End(0)+f.Start(0)]
	} else {
		body = part[s.End(0):]
	}
	if head := reShapeHead.Match(body); head != nil {
		if top := reTop.Search(head.Group(0)); top != nil {
			out.Top = py.IntFromStr(top.Group(1)) // ПЕРВЫЕ N: записей не больше N
		}
		body = body[head.End(0):]
	}
	seen := strings.Count(part[:s.End(0)], `"S"`) // строк запроса до этой колонки
	for _, item := range splitTop(body, reComma) {
		n := strings.Count(item, `"S"`)
		item = py.Strip(item)
		if item == "" {
			seen += n
			continue
		}
		expr, alias, ok := colAlias(item)
		if !ok {
			alias = lastSplit(item, ".")
		}
		out.Items = append(out.Items, [2]string{py.Strip(alias), reWs.Sub("", expr, 0)})
		var lit base.Tuple
		if hasStrs && n == 1 && seen < len(strs) {
			lit = Literal(expr, strs[seen], true)
		} else {
			lit = Literal(expr, "", false)
		}
		seen += n
		if lit != nil {
			out.Lits.Set(py.Lower(py.Strip(alias)), lit)
		}
	}
	out.Sources = py.NewDict[string, base.Tuple]()
	if fm := reFrom.Search(m); fm != nil {
		rest := part[fm.End(0):]
		src := rest
		if end := reKwEndFrom.Search(Mask(rest)); end != nil {
			src = rest[:end.Start(0)]
		}
		src = py.Strip(src)
		for i, chunk := range splitTop(src, reJoins) {
			x := reShapeSrc.Match(chunk)
			if x == nil {
				continue
			}
			name := x.Group(1)
			alias, ok := x.GroupOK(2)
			if !ok || alias == "" {
				alias = lastSplit(name, ".")
			}
			bits := strings.Split(name, ".")
			kind := srcKinds[py.Lower(bits[0])]
			var got base.Tuple
			switch {
			case strings.HasPrefix(name, "&"):
				got = base.Tuple{"param", name[1:]}
			case kind != "" && len(bits) >= 2:
				var sub any
				if len(bits) > 2 {
					sub = bits[2]
				}
				got = base.Tuple{"meta", kind, bits[1], sub}
			case len(bits) == 1:
				got = base.Tuple{"temp", name}
			default:
				continue
			}
			out.Sources.Set(py.Lower(alias), got)
			if i == 0 {
				out.Src, out.Alias, out.HasAlias = got, alias, true
			}
			if on := reOn.Search(Mask(chunk)); on != nil {
				// условия соединения «Псевдоним.Поле = &Параметр» (табличная часть, соединённая с отбором строки)
				for _, conj := range splitTop(chunk[on.End(0):], reAnd) {
					e := reOnEq.FullMatch(conj)
					if e != nil && py.Lower(e.Group(1)) == py.Lower(alias) {
						if out.On == nil {
							out.On = py.NewDict[string, [][2]string]()
						}
						k := py.Lower(alias)
						l, _ := out.On.Get(k)
						out.On.Set(k, append(l, [2]string{e.Group(2), e.Group(3)}))
					}
				}
			}
		}
	}
	if w := reWhere.Search(m); w != nil {
		tail := part[w.End(0):]
		cond := tail
		if stop := reWhereStop.Search(Mask(tail)); stop != nil {
			cond = tail[:stop.Start(0)]
		}
		for _, conj := range splitTop(cond, reAnd) {
			if e := reCEq.FullMatch(conj); e != nil {
				out.Eq = append(out.Eq, [2]string{e.Group(1), e.Group(2)})
				continue
			}
			if e := reCIn.FullMatch(conj); e != nil {
				out.In = append(out.In, [2]string{e.Group(1), e.Group(2)})
				continue
			}
			if e := reCInh.FullMatch(conj); e != nil {
				out.Inh = append(out.Inh, [2]string{e.Group(1), e.Group(2)})
				continue
			}
			e := reCNe.FullMatch(conj)
			if e == nil {
				e = reCNotEq.FullMatch(conj)
			}
			if e != nil {
				out.Ne = append(out.Ne, [2]string{e.Group(1), e.Group(2)})
				continue
			}
			if e := reCNin.FullMatch(conj); e != nil {
				out.Nin = append(out.Nin, [2]string{e.Group(1), e.Group(2)})
				continue
			}
			bare := py.Strip(conj)
			for strings.HasPrefix(bare, "(") && strings.HasSuffix(bare, ")") && strings.Count(Mask(bare), "(") == 1 {
				bare = py.Strip(bare[1 : len(bare)-1]) // условие в скобках
			}
			if e := reCLits.FullMatch(bare); e != nil {
				rhs := py.Strip(e.Group(4))
				op := py.Upper(e.Group(3))
				if op == "В" || op == "IN" {
					if !(strings.HasPrefix(rhs, "(") && strings.HasSuffix(rhs, ")")) {
						continue
					}
					rhs = rhs[1 : len(rhs)-1]
				}
				var lits []base.Tuple
				all := true
				for _, x := range splitTop(rhs, reComma) {
					l := Literal(x, "", false)
					lits = append(lits, l)
					all = all && l != nil
				}
				if len(lits) > 0 && all {
					_, neg := e.GroupOK(1)
					out.LitsIn = append(out.LitsIn, LitsIn{e.Group(2), lits, neg != (e.Group(3) == "<>")})
				}
			}
		}
	}
	if t := reTotals.Search(m); t != nil {
		if by := reBy.Search(m[t.End(0):]); by != nil {
			for _, fld := range splitTop(part[t.End(0)+by.End(0):], reComma) {
				fld = py.Strip(reHier.Sub("", fld, 0))
				if rePathChars.FullMatch(fld) != nil {
					out.Totals = append(out.Totals, fld)
				}
			}
		}
	}
	return out
}

// notAlias – _NOT_ALIAS: слово в конце колонки, которое не псевдоним без КАК: конец выражения ВЫБОР, литералы.
var notAlias = map[string]bool{"конец": true, "end": true, "истина": true, "ложь": true, "true": true, "false": true,
	"null": true, "неопределено": true, "undefined": true, "иерархия": true, "hierarchy": true}

// colAlias – _col_alias: колонка выборки → (выражение, псевдоним; ok=false – псевдонима нет, None): «Выражение КАК
// Имя», и без КАК – «МАКСИМУМ(Т.Поле) Имя», «Т.Поле Имя» (язык запросов 1С это допускает: БСП, «Годы графика
// предприятия»).
func colAlias(item string) (expr, alias string, ok bool) {
	bits := splitTop(item, reAs)
	if len(bits) > 1 {
		return py.Strip(strings.Join(bits[:len(bits)-1], " ")), py.Strip(bits[len(bits)-1]), true
	}
	if m := reColAlias.FullMatch(py.Strip(item)); m != nil && !notAlias[py.Lower(m.Group(2))] &&
		reColAliasEnd.Search(m.Group(1)) == nil {
		return py.Strip(m.Group(1)), m.Group(2), true
	}
	return item, "", false
}
