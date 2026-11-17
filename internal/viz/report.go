// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/report.py
//
// Схема отчёта 1Yes.Flow: своё главное отчёта, а не шаблон документа (решение пользователя 25.10.2026, вариант А –
// состав). Содержание отчёта – в схеме компоновки и в модуле, а не в реквизитах:
//
//   - состав – «Поля» схемы (все на холсте, итоги первыми): откуда значение (таблица запроса и выражение –
//     core/dcsfield), итог ресурса, какие строки попадают (условия запроса набора словами, условие по параметру –
//     развилкой), где в варианте (строки, колонки, ячейки); «Параметры» – видимые пользователю (служебные, которые
//     схема считает из них, – строкой у своего); «Варианты» – строки, колонки, показатели, отбор, значения параметров;
//     «Форма отчёта» – свои формы или основная форма отчётов конфигурации (её открывает 1С, у отчёта своей нет);
//   - поведение – код отчёта, который вызывает 1С: «При компоновке результата» и процедуры модуля отчёта с именами
//     событий формы отчёта (их зовёт форма отчёта);
//   - связи – «Что читает» (таблицы запросов схемы и вложенных запросов их условий; от поля – провод «from» к таблице и
//     к параметру), «Откуда открывают» (по запросу: команды отчёта, места в коде, подсистемы);
//   - окружение – как у документа.
package viz

import (
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// repFormEvent – событие формы отчёта (платформа): процедура модуля отчёта с таким именем – обработчик, который зовёт
// форма отчёта (общая форма отчётов конфигурации или своя), → когда словами (FORM_EVENTS, по порядку).
type repFormEvent struct{ ev, when string }

var repFormEvents = []repFormEvent{{"ПриСозданииНаСервере", "при открытии формы"}, {"ПриОткрытии", "при открытии формы"},
	{"ПередЗагрузкойВариантаНаСервере", "перед загрузкой варианта"},
	{"ПриЗагрузкеВариантаНаСервере", "при загрузке варианта"},
	{"ПередЗагрузкойПользовательскихНастроекНаСервере", "перед загрузкой настроек пользователя"},
	{"ПриЗагрузкеПользовательскихНастроекНаСервере", "при загрузке настроек пользователя"},
	{"ПриОбновленииСоставаПользовательскихНастроекНаСервере", "при обновлении состава настроек"},
	{"ПриСохраненииВариантаНаСервере", "при сохранении варианта"},
	{"ПриСохраненииПользовательскихНастроекНаСервере", "при сохранении настроек пользователя"},
	{"ОбработкаРасшифровки", "при расшифровке ячейки"},
	{"ОбработкаДополнительнойРасшифровки", "при расшифровке ячейки"},
	{"ПередЗакрытием", "перед закрытием формы"}}

var (
	repCompose   = []string{"ПриКомпоновкеРезультата", "OnComposeResult"}
	repTypeWords = map[string]string{"v8:StandardPeriod": "Стандартный период",
		"v8:StandardBeginningDate": "Стандартная дата начала"}
	repView = map[string]string{"": "в панели формы", "QuickAccess": "в панели формы", "Auto": "в панели формы",
		"Normal": "в настройках", "Inaccessible": "недоступна пользователю"}
	repOps = map[string]string{"=": "=", "<>": "≠", "<": "<", ">": ">", "<=": "≤", ">=": "≥"}
	repFn  = map[string]string{"началопериода": "начало", "beginofperiod": "начало", "конецпериода": "конец",
		"endofperiod": "конец"}
	repUnit = map[string]string{"день": "дня", "day": "дня", "неделя": "недели", "week": "недели", "декада": "декады",
		"tendays": "декады", "месяц": "месяца", "month": "месяца", "квартал": "квартала", "quarter": "квартала",
		"полугодие": "полугодия", "halfyear": "полугодия", "год": "года", "year": "года"}
	repJoin = map[string]string{"left": "к каждой – строки", "inner": "только со строками", "full": "вместе со строками",
		"right": "к строкам"}
)

// reportOpenedV – OPENED_V: формат группы «Откуда открывают»: меняется – её кеш на диске сбрасывается.
const reportOpenedV = 2

var (
	reRepTotal    = pyre.MustCompile(`(?i)\s*([\wЁё]+)\s*\(\s*([\wЁё.]+)\s*\)\s*`, 0)
	reRepSpaces   = pyre.MustCompile(`\s+`, 0)
	reRepPeriod   = pyre.MustCompile(`&([\wЁё]+)\.(ДатаНачала|ДатаОкончания|StartDate|EndDate)`, 0)
	reRepNow      = pyre.MustCompile(`(?i)\s*(?:ТекущаяДата|CurrentDate)\s*\(\s*\)\s*`, 0)
	reRepDerived  = pyre.MustCompile(`&([\wЁё]+)\.[\wЁё]+`, 0)
	reRepExported = pyre.MustCompile(`(?im)^\s*(?:Процедура|Функция)\s+([\wЁё]+)\s*\([^)]*\)\s*Экспорт`, 0)
	reRepCmdType  = pyre.MustCompile(`cfg:(\w+)Ref\.(.+)$`, 0)
	reRepSubPath  = pyre.MustCompile(`/cf/(Subsystems/.+)\.xml$`, 0)
)

// repTypesText – _types_text: типы словами (стандартный период и дата начала – по-русски).
func repTypesText(types []string, syn synFunc) string {
	var known, other []string
	for _, t := range types {
		if w, ok := repTypeWords[t]; ok {
			known = append(known, w)
		} else {
			other = append(other, t)
		}
	}
	if rest := typeText(&meta.Attr{Types: other}, syn); rest != "" {
		known = append(known, rest)
	}
	return strings.Join(known, ", ")
}

// repTotal – _total: выражение ресурса «Сумма(Количество)» → «сумма»; другое – формулой.
func repTotal(expr string) string {
	if m := reRepTotal.FullMatch(expr); m != nil {
		if a, ok := querylin.AGG[py.Lower(m.Group(1))]; ok {
			return a
		}
	}
	return "по формуле: " + py.Strip(reRepSpaces.Sub(" ", expr, 0))
}

// ---------- условия запроса словами ----------

// repAlias – псевдонимы источников части запроса (в нижнем регистре) → источник, по порядку (dict Python).
type repAlias = *py.Dict[string, *base.QSrc]

// repCtx – (alias, outer): источники своей части и внешнего запроса (nil – None).
type repCtx struct{ alias, outer repAlias }

func repAliases(froms []*base.QSrc) repAlias {
	out := py.NewDict[string, *base.QSrc]()
	for _, f := range froms {
		if f.Alias != "" {
			out.Set(py.Lower(f.Alias), f)
		}
	}
	return out
}

// repMerge – {**a, **b}.
func repMerge(a, b repAlias) repAlias {
	out := py.NewDict[string, *base.QSrc]()
	if a != nil {
		for k, v := range a.All() {
			out.Set(k, v)
		}
	}
	for k, v := range b.All() {
		out.Set(k, v)
	}
	return out
}

// repWords – Words: условия запроса набора данных словами аналитика: поле таблицы – подписью с таблицей («Вид строки»
// в «Структура заказа»), параметр – заголовком схемы, служебный параметр из выражения схемы – от своего («начало
// периода «Период»»), значение перечисления – синонимом, «ИСТИНА НЕ В (ВЫБРАТЬ ПЕРВЫЕ 1 ИСТИНА ИЗ Т ГДЕ ...)» – «нет
// строк «Т», где ...». tables=false – поле без таблицы (таблицы названы рядом).
type repWords struct {
	schema *dcs.Schema
	titles *dcsfield.Titles
	enum   EnumTitle // nil – None
	tables bool
}

// param – параметр схемы: свой – «Заголовок»; служебный с выражением «&П.ДатаНачала» – начало периода своего →
// (слова, имя параметра; "" – None).
func (w *repWords) param(name string) (string, string) {
	p, _ := w.schema.Params.Get(py.Lower(name))
	expr := ""
	if p != nil {
		expr = p.Expr
	}
	if m := reRepPeriod.FullMatch(expr); m != nil {
		of, _ := w.schema.Params.Get(py.Lower(m.Group(1)))
		t := ""
		if of != nil {
			t = of.Title
		}
		if t == "" {
			t = source.Humanize(m.Group(1))
		}
		word := "конец"
		if g := m.Group(2); g == "ДатаНачала" || g == "StartDate" {
			word = "начало"
		}
		return word + " периода «" + t + "»", m.Group(1)
	}
	if reRepNow.FullMatch(expr) != nil {
		return "текущая дата", ""
	}
	t := ""
	if p != nil {
		t = p.Title
	}
	if t == "" {
		t = source.Humanize(name)
	}
	return "«" + t + "»", name
}

// periodOf – period_of: «МЕЖДУ &ДатаНачала И &ДатаОкончания» служебных параметров одного периода → его имя | "".
func (w *repWords) periodOf(lo, hi base.Value) string {
	l, ok1 := lo.(base.Tuple)
	h, ok2 := hi.(base.Tuple)
	if !ok1 || !ok2 || len(l) == 0 || len(h) == 0 || l[0] != "par" || h[0] != "par" {
		return ""
	}
	a0, a1 := w.param(pyStr(l[1]))
	b0, b1 := w.param(pyStr(h[1]))
	if a1 != "" && a1 == b1 && strings.HasPrefix(a0, "начало") && strings.HasPrefix(b0, "конец") {
		return a1
	}
	return ""
}

// lit – литерал разбора («lit», вид): значение перечисления – синонимом, булево – «да» / «нет», число – как есть.
func (w *repWords) lit(v base.Value) string {
	vt, ok := v.(base.Tuple)
	if ok && len(vt) > 0 {
		switch vt[0] {
		case "value":
			parts := strings.Split(pyStr(vt[1]), ".")
			if len(parts) == 3 && (parts[0] == "Перечисление" || parts[0] == "Enum") && w.enum != nil {
				t := w.enum(parts[1], parts[2])
				if t == "" {
					t = source.Humanize(parts[2])
				}
				return "«" + t + "»"
			}
			if last := parts[len(parts)-1]; last == "ПустаяСсылка" || last == "EmptyRef" {
				return "пусто"
			} else {
				return "«" + source.Humanize(last) + "»"
			}
		case "type":
			return pyStr(vt[1])
		case "bool":
			if truthy(vt[1]) {
				return "да"
			}
			return "нет"
		case "num":
			f, isF := vt[1].(float64)
			if !isF {
				return pyStr(vt[1])
			}
			if py.IsInteger(f) {
				return py.Str(py.ToInt(f))
			}
			return strings.ReplaceAll(py.FloatRepr(f), ".", ",")
		case "str":
			return "«" + pyStr(vt[1]) + "»"
		case "null", "undef":
			return "пусто"
		}
	}
	if ok {
		if len(vt) == 0 {
			py.Throw("IndexError", "tuple index out of range")
		}
		return pyStr(vt[len(vt)-1])
	}
	return pyStr(v)
}

// path – путь «Т.Поле» → подпись поля с таблицей; поле внешнего запроса во вложенном – «... строки».
func (w *repWords) path(p []string, ctx repCtx) string {
	head := ""
	if len(p) >= 2 {
		head = py.Lower(p[0])
	}
	var src *base.QSrc
	rest, own := p, true
	if got, ok := ctx.alias.Get(head); head != "" && ok {
		src, rest = got, p[1:]
	} else if got, ok := ctx.outer.Get(head); head != "" && ctx.outer != nil && ctx.outer.Len() > 0 && ok {
		src, rest, own = got, p[1:], false
	} else if ctx.alias.Len() == 1 {
		src = ctx.alias.Values()[0]
	}
	if src != nil && src.Kind == "meta" {
		f := w.titles.Field(src.Meta.Kind, src.Meta.Name, rest)
		if !own {
			return f + " строки"
		}
		if w.tables {
			return f + " в «" + w.titles.Table(src.Meta.Kind, src.Meta.Name) + "»"
		}
		return f
	}
	return "«" + source.Humanize(p[len(p)-1]) + "»"
}

func repPathOf(v base.Value) []string {
	t, _ := v.(base.Tuple)
	out := make([]string, len(t))
	for i, x := range t {
		out[i] = pyStr(x)
	}
	return out
}

func repLitBool(v base.Value, b bool) bool {
	t, ok := v.(base.Tuple)
	if !ok || len(t) != 2 || t[0] != "lit" {
		return false
	}
	l, ok := t[1].(base.Tuple)
	return ok && len(l) == 2 && l[0] == "bool" && l[1] == b
}

// w – выражение словами.
func (w *repWords) w(e base.Value, ctx repCtx) string {
	n, ok := e.(base.Tuple)
	if !ok {
		return pyStr(e)
	}
	if len(n) == 0 {
		py.Throw("IndexError", "tuple index out of range")
	}
	k, _ := n[0].(string)
	switch k {
	case "lit":
		return w.lit(n[1])
	case "par":
		t, _ := w.param(pyStr(n[1]))
		return t
	case "path":
		return w.path(repPathOf(n[1]), ctx)
	case "neg":
		return "−" + w.w(n[1], ctx)
	case "op":
		op := pyStr(n[1])
		if op == "-" {
			op = "−"
		}
		return "(" + w.w(n[2], ctx) + " " + op + " " + w.w(n[3], ctx) + ")"
	case "cmp":
		a, b := n[2], n[3]
		if bt, ok := b.(base.Tuple); ok && len(bt) > 0 && bt[0] == "lit" && w.lit(bt[1]) == "пусто" &&
			(n[1] == "=" || n[1] == "<>") {
			word := "заполнено"
			if n[1] == "=" {
				word = "пусто"
			}
			return w.w(a, ctx) + " – " + word
		}
		op := pyStr(n[1])
		if o, ok := repOps[op]; ok {
			op = o
		}
		return w.w(a, ctx) + " " + op + " " + w.w(b, ctx)
	case "and", "or":
		if k == "or" {
			// «&П пустой ИЛИ Поле ≥ &П» – условие действует, только когда параметр задан
			for _, ab := range [][2]base.Value{{n[1], n[2]}, {n[2], n[1]}} {
				if par, ok := repEmptyParam(ab[0]); ok {
					pw := w.w(par, ctx)
					for _, pre := range []string{"начало периода ", "конец периода "} {
						if strings.HasPrefix(pw, pre) {
							pw = pw[len(pre):]
							break
						}
					}
					return w.w(ab[1], ctx) + ", если " + pw + " задан"
				}
			}
		}
		word := "или"
		if k == "and" {
			word = "и"
		}
		return w.w(n[1], ctx) + " " + word + " " + w.w(n[2], ctx)
	case "not":
		return "не (" + w.w(n[1], ctx) + ")"
	case "in", "inh":
		items := "\u2026"
		if l, ok := n[2].(base.Tuple); ok {
			parts := make([]string, len(l))
			for i, x := range l {
				parts[i] = w.w(x, ctx)
			}
			items = strings.Join(parts, ", ")
		}
		neg, what := "", "одно из"
		if truthy(n[3]) {
			neg = "не "
		}
		if k == "inh" {
			what = "в группах"
		}
		return w.w(n[1], ctx) + " – " + neg + what + ": " + items
	case "insub":
		return w.insub(n, ctx)
	case "between":
		neg := ""
		if truthy(n[4]) {
			neg = "не "
		}
		if per := w.periodOf(n[2], n[3]); per != "" {
			title := ""
			if p, _ := w.schema.Params.Get(py.Lower(per)); p != nil {
				title = p.Title
			}
			if title == "" {
				title = source.Humanize(per)
			}
			return w.w(n[1], ctx) + " – " + neg + "в периоде «" + title + "»"
		}
		return w.w(n[1], ctx) + " – " + neg + "от " + w.w(n[2], ctx) + " до " + w.w(n[3], ctx)
	case "isnull":
		if truthy(n[2]) {
			return w.w(n[1], ctx) + " – есть"
		}
		return w.w(n[1], ctx) + " – нет"
	case "case":
		if one, ok := repBoolCase(n); ok {
			return w.w(one, ctx)
		}
		if x, pname, ok := repPeriodCase(n); ok {
			t, _ := w.param(pname)
			return w.w(x, ctx) + " – с точностью до " + t
		}
		return querylin.Text(e, nil)
	case "fn":
		if fn, ok := repFn[py.Lower(pyStr(n[1]))]; ok {
			if args, ok := n[2].(base.Tuple); ok && len(args) == 2 {
				if u, ok := args[1].(base.Tuple); ok && len(u) > 0 && u[0] == "unit" {
					un := pyStr(u[1])
					if x, ok := repUnit[py.Lower(un)]; ok {
						un = x
					}
					return fn + " " + un + " " + w.w(args[0], ctx)
				}
			}
		}
	case "agg":
		if a, ok := querylin.AGG[py.Lower(pyStr(n[1]))]; ok && n[3] != nil {
			inner := w.w(n[3], ctx)
			if !strings.HasPrefix(inner, "(") {
				inner = "(" + inner + ")"
			}
			return a + " " + inner
		}
	case "refs":
		return w.w(n[1], ctx) + " – ссылка на " + pyStr(n[2])
	}
	if repEmptyDate(n) {
		return "пустая дата"
	}
	return querylin.Text(e, nil)
}

// repEmptyParam – empty_param: «&П = ДАТАВРЕМЯ(1, 1, 1)» / «&П = ЗНАЧЕНИЕ(....ПустаяСсылка)» / «&П ЕСТЬ NULL» (и то же у
// начала / конца периода параметра) → выражение параметра.
func repEmptyParam(e base.Value) (base.Value, bool) {
	t, ok := e.(base.Tuple)
	if !ok {
		return nil, false
	}
	if len(t) == 0 {
		py.Throw("IndexError", "tuple index out of range")
	}
	if t[0] == "cmp" && t[1] == "=" {
		for _, xy := range [][2]base.Value{{t[2], t[3]}, {t[3], t[2]}} {
			if repOnlyParams(xy[0]) && (repEmptyDate(xy[1]) || repEmptyLit(xy[1])) {
				return xy[0], true
			}
		}
	}
	if t[0] == "isnull" && !truthy(t[2]) && repOnlyParams(t[1]) {
		return t[1], true
	}
	return nil, false
}

// repEmptyLit – литерал NULL, Неопределено или ЗНАЧЕНИЕ(....ПустаяСсылка).
func repEmptyLit(y base.Value) bool {
	t, ok := y.(base.Tuple)
	if !ok || len(t) == 0 || t[0] != "lit" {
		return false
	}
	v, ok := t[1].(base.Tuple)
	if !ok {
		return false
	}
	if v[0] == "null" || v[0] == "undef" {
		return true
	}
	if v[0] != "value" {
		return false
	}
	s := pyStr(v[1])
	return strings.HasSuffix(s, "ПустаяСсылка") || strings.HasSuffix(s, "EmptyRef")
}

// repEmptyDate – _empty_date: ДАТАВРЕМЯ(1, 1, 1[, 0, 0, 0]) – пустая дата.
func repEmptyDate(e base.Value) bool {
	t, ok := e.(base.Tuple)
	if !ok || len(t) == 0 || t[0] != "fn" {
		return false
	}
	if f := py.Lower(pyStr(t[1])); f != "датавремя" && f != "datetime" {
		return false
	}
	args, _ := t[2].(base.Tuple)
	// число литерала (float); не число – None: с 1 и 0 не равно
	nums := make([]*float64, len(args))
	for i, x := range args {
		if a, ok := x.(base.Tuple); ok && len(a) > 0 && a[0] == "lit" {
			if v, ok := a[1].(base.Tuple); ok && len(v) > 0 && v[0] == "num" {
				if f, ok := v[1].(float64); ok {
					nums[i] = &f
				}
			}
		}
	}
	if len(nums) < 3 {
		return false
	}
	for i, n := range nums {
		want := 0.0
		if i < 3 {
			want = 1
		}
		if n == nil || *n != want {
			return false
		}
	}
	return true
}

// repOnlyParams – _only_params: в выражении есть параметр и нет полей таблиц. Как у Python: у кортежа первый элемент –
// метка узла (у кортежа без метки – пропущен), список – все элементы.
func repOnlyParams(e base.Value) bool {
	var found []bool
	var walk func(x base.Value)
	walk = func(x base.Value) {
		switch t := x.(type) {
		case base.Tuple:
			if len(t) == 0 {
				return
			}
			if t[0] == "par" {
				found = append(found, true)
			} else if t[0] == "path" {
				found = append(found, false)
			}
			for _, y := range t[1:] {
				walk(y)
			}
		case base.QCols:
			for _, y := range t {
				walk(y)
			}
		}
	}
	walk(e)
	return len(found) > 0 && !slices.Contains(found, false)
}

// repPeriodCase – period_case: «ВЫБОР &П КОГДА ... ТОГДА Х КОГДА ... ТОГДА НАЧАЛОПЕРИОДА(Х, МЕСЯЦ) ... КОНЕЦ» – одно Х с
// точностью до периода параметра → (Х, имя параметра).
func repPeriodCase(e base.Tuple) (base.Value, string, bool) {
	subj, ok := e[1].(base.Tuple)
	if e[0] != "case" || !ok || len(subj) == 0 || subj[0] != "par" {
		return nil, "", false
	}
	var xs []base.Value
	arms, _ := e[2].(base.Tuple)
	for _, a := range arms {
		then := a.(base.Tuple)[1]
		if t, ok := then.(base.Tuple); ok && len(t) > 0 && t[0] == "fn" {
			if _, isFn := repFn[py.Lower(pyStr(t[1]))]; isFn {
				if args, _ := t[2].(base.Tuple); len(args) == 2 {
					xs = append(xs, args[0])
					continue
				}
			}
		}
		xs = append(xs, then)
	}
	if len(xs) == 0 {
		return nil, "", false
	}
	for _, x := range xs {
		if !reflect.DeepEqual(x, xs[0]) {
			return nil, "", false
		}
	}
	return xs[0], pyStr(subj[1]), true
}

// repBoolCase – bool_case: «ВЫБОР КОГДА У ТОГДА ИСТИНА ИНАЧЕ ЛОЖЬ КОНЕЦ» – само условие У.
func repBoolCase(e base.Tuple) (base.Value, bool) {
	if len(e) == 0 || e[0] != "case" || e[1] != nil {
		return nil, false
	}
	arms, _ := e[2].(base.Tuple)
	if len(arms) != 1 || !repLitBool(e[3], false) {
		return nil, false
	}
	arm := arms[0].(base.Tuple)
	if !repLitBool(arm[1], true) {
		return nil, false
	}
	return arm[0], true
}

// insub – «ИСТИНА [НЕ] В (ВЫБРАТЬ ПЕРВЫЕ 1 ИСТИНА ИЗ Т ГДЕ ...)» – есть (нет) строк «Т», где ...; другое – значение
// среди значений вложенного запроса.
func (w *repWords) insub(e base.Tuple, ctx repCtx) string {
	sub, _ := e[2].(*base.QQuery)
	neg := truthy(e[3])
	var part *base.QPart
	if sub != nil {
		if len(sub.Parts) == 0 {
			py.Throw("IndexError", "list index out of range")
		}
		part = sub.Parts[0]
	}
	var froms []*base.QSrc
	inner := py.NewDict[string, *base.QSrc]()
	if part != nil {
		for _, f := range part.From {
			if f.Kind == "meta" {
				froms = append(froms, f)
			}
		}
		inner = repAliases(part.From)
	}
	table := "вложенный запрос"
	if len(froms) > 0 {
		table = w.titles.Table(froms[0].Meta.Kind, froms[0].Meta.Name)
	}
	outer := repMerge(ctx.outer, ctx.alias)
	exists := repLitBool(e[1], true) && part != nil && len(part.Cols) > 0 && part.Cols[0][0] == "col" &&
		repLitBool(part.Cols[0][2], true)
	var where base.Value
	if part != nil && part.Where != nil {
		where = part.Where
	}
	var same, rest []string
	innerW := &repWords{w.schema, w.titles, w.enum, false}
	if where != nil {
		for _, x := range repAnds(where) {
			if got, ok := w.same(x, repCtx{inner, outer}); ok {
				same = append(same, strings.TrimPrefix(got, "тот же "))
			} else {
				rest = append(rest, innerW.w(x, repCtx{inner, outer}))
			}
		}
	}
	cond := ""
	if len(same) > 0 {
		cond = " с тем же " + repJoinItems(same)
	}
	if len(rest) > 0 {
		cond += ", где " + strings.Join(rest, " и ")
	}
	if exists {
		if neg {
			return "нет строк «" + table + "»" + cond
		}
		return "есть строк «" + table + "»" + cond
	}
	n := ""
	if neg {
		n = "не "
	}
	return w.w(e[1], ctx) + " – " + n + "среди значений «" + table + "»" + cond
}

// same – _same: «Внутр.Поле = Внеш.Поле» одного поля во вложенном запросе – «тот же «Поле»».
func (w *repWords) same(e base.Value, ctx repCtx) (string, bool) {
	n, ok := e.(base.Tuple)
	if !ok || len(n) < 4 || n[0] != "cmp" || n[1] != "=" {
		return "", false
	}
	var ps [2][]string
	for i, x := range n[2:4] {
		t, ok := x.(base.Tuple)
		if !ok || len(t) == 0 || t[0] != "path" {
			return "", false
		}
		p := repPathOf(t[1])
		if len(p) != 2 {
			return "", false
		}
		ps[i] = p
	}
	a, b := ps[0], ps[1]
	if py.Lower(a[1]) == py.Lower(b[1]) && ctx.alias.Has(py.Lower(a[0])) != ctx.alias.Has(py.Lower(b[0])) {
		in := b
		if ctx.alias.Has(py.Lower(a[0])) {
			in = a
		}
		got := w.path(in, repCtx{ctx.alias, nil})
		got, _, _ = strings.Cut(got, " в «")
		return "тот же " + got, true
	}
	return "", false
}

// repJoinItems – _join: «А», «Б» и «В».
func repJoinItems(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " и " + items[len(items)-1]
}

// repAnds – _ands: части «И» по порядку (не «И» – само выражение, None – [None]).
func repAnds(e base.Value) []base.Value {
	if t, ok := e.(base.Tuple); ok && len(t) > 0 && t[0] == "and" {
		return append(repAnds(t[1]), repAnds(t[2])...)
	}
	return []base.Value{e}
}

// repBoolParam – _bool_param: часть «ИЛИ» – булев параметр → (имя, при каком значении часть верна).
func repBoolParam(e base.Value) (string, bool, bool) {
	t, ok := e.(base.Tuple)
	if !ok || len(t) == 0 {
		return "", false, false
	}
	switch t[0] {
	case "par":
		return pyStr(t[1]), true, true
	case "not":
		if x, ok := t[1].(base.Tuple); ok && len(x) > 0 && x[0] == "par" {
			return pyStr(x[1]), false, true
		}
	case "cmp":
		if x, ok := t[2].(base.Tuple); ok && t[1] == "=" && len(x) > 0 && x[0] == "par" &&
			(repLitBool(t[3], true) || repLitBool(t[3], false)) {
			return pyStr(x[1]), repLitBool(t[3], true), true
		}
	}
	return "", false, false
}

// tupleOrNil – выражение части (nil у Tuple – None).
func tupleOrNil(t base.Tuple) base.Value {
	if t == nil {
		return nil
	}
	return t
}

// repQueryRows – query_rows: какие строки попадают в отчёт – по запросу набора ds (итоговый запрос пакета): откуда
// строки (таблица и соединения), затем каждое условие ГДЕ (части «И» по порядку) и ИМЕЮЩИЕ → [{"kind": "from" | "if",
// "text", "no"?, "param"?, "yes"?, "result"?, "objs": [id таблиц]}]. Условие «не &П или У» по булеву параметру –
// развилкой по параметру; result – по значению параметра в варианте (values: {имя: да/нет}). Итоговый запрос читает
// временные таблицы – таблицы базы, из которых их наполнили, и условия запросов, которые наполнили первую из них (у
// таких строк temp).
func repQueryRows(schema *dcs.Schema, ds *dcs.DataSet, titles *dcsfield.Titles, enum EnumTitle,
	values *py.Dict[string, string]) []any {
	out := []any{}
	if ds == nil || ds.Kind != "query" {
		return out
	}
	lin := querylin.New(ds.Query)
	sel := lin.Final
	if sel == nil || len(sel.Parts) == 0 {
		return out
	}
	wd := &repWords{schema, titles, enum, true}
	part := sel.Parts[0]
	raw := base.QFlat(part.From)
	// временная таблица (ПОМЕСТИТЬ) – под своим псевдонимом как таблица базы, из которой её наполнили; условия
	// запросов, которые наполнили первую из них, – тоже строки отчёта (их отмечает temp: воронка ядра – только у
	// итогового запроса)
	flat := make([]*base.QSrc, len(raw))
	for i, f := range raw {
		flat[i] = repAsBase(lin, f)
	}
	alias := repAliases(flat)
	type cond struct {
		e           base.Value
		group, temp bool
		al          repAlias
	}
	var conds []cond
	var f0 *base.QSrc
	if len(raw) > 0 {
		f0 = raw[0]
	}
	for depth := 0; f0 != nil && f0.Kind == "temp" && depth < repDepthTemp; depth++ {
		parts := repTempParts(lin, f0)
		if len(parts) == 0 {
			break
		}
		tsrc := base.QFlat(parts[0].From)
		tflat := make([]*base.QSrc, len(tsrc))
		for i, f := range tsrc {
			tflat[i] = repAsBase(lin, f)
		}
		tal := repAliases(tflat)
		var head []cond
		for _, x := range repAnds(tupleOrNil(parts[0].Where)) {
			head = append(head, cond{x, false, true, tal})
		}
		conds = append(head, conds...)
		f0 = nil
		if len(tsrc) > 0 {
			f0 = tsrc[0]
		}
	}
	for _, x := range repAnds(tupleOrNil(part.Where)) {
		conds = append(conds, cond{x, false, false, alias})
	}
	for _, x := range repAnds(tupleOrNil(part.Having)) {
		conds = append(conds, cond{x, true, false, alias})
	}
	var first *base.QSrc
	for _, f := range flat {
		if f.Kind == "meta" {
			first = f
			break
		}
	}
	if first != nil {
		t0 := titles.Table(first.Meta.Kind, first.Meta.Name)
		txt := "Строки – из «" + t0 + "»"
		objs := []string{first.Meta.Kind + "." + first.Meta.Name}
		// по таблице: id, название, виртуальная таблица («остатки и обороты»), как присоединена и по каким полям
		parts := []any{append(canon.O("id", objs[0], "title", t0), repVirt(first)...)}
		for _, f := range flat[1:] {
			if f.Kind != "meta" {
				continue
			}
			tid := f.Meta.Kind + "." + f.Meta.Name
			objs = append(objs, tid)
			var on []string
			if f.On != nil {
				one := py.NewDict[string, *base.QSrc]()
				one.Set(py.Lower(f.Alias), f)
				for _, x := range repAnds(f.On) {
					if got, ok := wd.same(x, repCtx{one, alias}); ok {
						on = append(on, strings.TrimPrefix(got, "тот же "))
					}
				}
			}
			how, ok := repJoin[f.Join]
			if !ok {
				how = "и строки"
			}
			tt := titles.Table(f.Meta.Kind, f.Meta.Name)
			txt += "; " + how + " «" + tt + "»"
			p := canon.O("id", tid, "title", tt, "how", how)
			if len(on) > 0 {
				txt += " с тем же " + repJoinItems(on)
				p = append(p, canon.KV{K: "on", V: repJoinItems(on)})
			}
			parts = append(parts, append(p, repVirt(f)...))
		}
		out = append(out, canon.O("kind", "from", "text", txt, "objs", strs(repUniq(objs)), "parts", parts))
	}
	for _, cn := range conds {
		cond := cn.e
		if cond == nil {
			continue
		}
		if t, ok := cond.(base.Tuple); ok {
			if one, ok := repBoolCase(t); ok {
				cond = one
			}
		}
		objs := repTables(cond, cn.al)
		cctx := repCtx{cn.al, nil}
		var mark canon.Obj
		if cn.temp {
			mark = canon.O("temp", true)
		}
		// условие об одной таблице – поля без неё (таблица – значком рядом)
		wc := &repWords{schema, titles, enum, len(objs) > 1}
		if t, ok := cond.(base.Tuple); ok && len(t) > 0 && t[0] == "or" {
			pname, whenTrue, other, fork := "", false, base.Value(nil), false
			for _, ab := range [][2]base.Value{{t[1], t[2]}, {t[2], t[1]}} {
				if n, v, ok := repBoolParam(ab[0]); ok {
					pname, whenTrue, other, fork = n, v, ab[1], true
					break
				}
			}
			if fork {
				title, _ := wc.param(pname)
				val, has := values.Get(py.Lower(pname))
				// условие не отсекает строк, когда параметр = when_true; иначе – только строки, где other
				cut := "да"
				if whenTrue {
					cut = "нет"
				}
				row := canon.O("kind", "if", "text", title+" – "+cut, "param", pname,
					"yes", "в отчёте только строки, где "+wc.w(other, cctx), "no", "строк не отсекает")
				if has && (val == "да" || val == "нет") {
					res := "нет"
					if val == cut {
						res = "да"
					}
					row = append(row, canon.KV{K: "result", V: res})
				}
				row = append(row, canon.KV{K: "objs", V: strs(objs)})
				out = append(out, append(row, mark...))
				continue
			}
		}
		no := "строка в отчёт не попадает"
		if cn.group {
			no = "группа строк в отчёт не попадает"
		}
		row := canon.O("kind", "if", "text", wc.w(cond, cctx), "no", no)
		if cn.group {
			row = append(row, canon.KV{K: "group", V: true})
		}
		row = append(row, canon.KV{K: "objs", V: strs(objs)})
		out = append(out, append(row, mark...))
	}
	return out
}

// repDepthTemp – DEPTH_TEMP: временная таблица из временной таблицы – до стольких уровней.
const repDepthTemp = 4

// repTempParts – части запроса, которым наполнили временную таблицу f (нет или не разобран – пусто).
func repTempParts(lin *querylin.Lineage, f *base.QSrc) []*base.QPart {
	if q, _ := lin.Temps.Get(f.Name); q != nil {
		return q.Parts
	}
	return nil
}

// repAsBase – as_base: источник части запроса пакета lin: временная таблица (ПОМЕСТИТЬ) → источник вида meta с таблицей
// базы, из которой её наполнили (первая таблица её запроса, через временные – до repDepthTemp уровней), под тем же
// псевдонимом; таблица базы или не прочитанная временная – как есть.
func repAsBase(lin *querylin.Lineage, f *base.QSrc) *base.QSrc {
	g := f
	for depth := 0; g != nil && g.Kind == "temp" && depth < repDepthTemp; depth++ {
		parts := repTempParts(lin, g)
		g = nil
		if len(parts) > 0 {
			if fl := base.QFlat(parts[0].From); len(fl) > 0 {
				g = fl[0]
			}
		}
	}
	if f.Kind != "temp" || g == nil || g.Kind != "meta" {
		return f
	}
	c := *f
	c.Kind, c.Meta = "meta", g.Meta
	return &c
}

// repVirtWords – VIRT: виртуальная таблица регистра словами.
var repVirtWords = map[string]string{"остатки": "остатки", "обороты": "обороты", "остаткииобороты": "остатки и обороты",
	"срезпоследних": "последние значения", "срезпервых": "первые значения", "balance": "остатки",
	"turnovers": "обороты", "balanceandturnovers": "остатки и обороты", "slicelast": "последние значения",
	"slicefirst": "первые значения", "движениясубконто": "движения с субконто"}

// repVirt – _virt: третья часть имени источника словами: виртуальная таблица («РегистрНакопления.Имя.Остатки») –
// {"virt": «остатки»}, иначе табличная часть («Документ.Имя.Товары») – {"ts": «Товары»}; нет – {}.
func repVirt(f *base.QSrc) canon.Obj {
	if f.Meta.Sub == "" {
		return nil
	}
	v := py.Lower(strings.ReplaceAll(f.Meta.Sub, " ", ""))
	if v == "" {
		return nil
	}
	if w, ok := repVirtWords[v]; ok {
		return canon.O("virt", w)
	}
	return canon.O("ts", source.Humanize(f.Meta.Sub))
}

// repQSet – набор-запрос схемы (query_sets): название, набор, заметка ("" – нет; «объединение «...»»; «object» –
// набор-объект без запроса: строки даёт код отчёта).
type repQSet struct {
	label string
	ds    *dcs.DataSet
	note  string
}

// repQuerySets – query_sets: наборы-запросы схемы по порядку – объединение раскрыто в свои наборы, наборы-объекты – без
// запроса.
func repQuerySets(schema *dcs.Schema) []repQSet {
	var out []repQSet
	for _, ds := range schema.Sets {
		switch ds.Kind {
		case "query":
			out = append(out, repQSet{source.Humanize(ds.Name), ds, ""})
		case "union":
			for _, it := range ds.Items {
				if it.Kind == "query" {
					out = append(out, repQSet{source.Humanize(it.Name), it,
						"объединение «" + source.Humanize(ds.Name) + "»"})
				}
			}
		case "object":
			out = append(out, repQSet{source.Humanize(ds.Name), ds, "object"})
		}
	}
	return out
}

// repSourceTables – source_tables: таблицы базы, из которых строки наборов (у временных – из которых их наполнили), по
// порядку: [id].
func repSourceTables(schema *dcs.Schema, titles *dcsfield.Titles, enum EnumTitle) []string {
	var out []string
	for _, qs := range repQuerySets(schema) {
		if qs.note == "object" {
			continue
		}
		for _, r := range repQueryRows(schema, qs.ds, titles, enum, nil) {
			o := r.(canon.Obj)
			if k, _ := o.Get("kind"); k != "from" {
				continue
			}
			ps, _ := o.Get("parts")
			for _, p := range ps.([]any) {
				po := p.(canon.Obj)
				if t, _ := po.Get("title"); truthy(t) {
					id, _ := po.Get("id")
					out = append(out, id.(string))
				}
			}
			break
		}
	}
	return repUniq(out)
}

func repUniq(xs []string) []string {
	out := []string{}
	for _, x := range xs {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// repTables – _tables: id таблиц конфигурации, поля которых читает условие (и вложенный запрос в нём).
func repTables(e base.Value, alias repAlias) []string {
	var out []string
	var walk func(x base.Value, al repAlias)
	walk = func(x base.Value, al repAlias) {
		var items []base.Value
		switch t := x.(type) {
		case base.Tuple:
			if len(t) > 0 && t[0] == "path" {
				if p := repPathOf(t[1]); len(p) >= 2 {
					if src, ok := al.Get(py.Lower(p[0])); ok && src.Kind == "meta" {
						out = append(out, src.Meta.Kind+"."+src.Meta.Name)
					}
					return
				}
			}
			if len(t) > 0 && t[0] == "insub" {
				if sub, _ := t[2].(*base.QQuery); sub != nil {
					if len(sub.Parts) == 0 {
						py.Throw("IndexError", "list index out of range")
					}
					part := sub.Parts[0]
					inner := repAliases(part.From)
					for _, f := range part.From {
						if f.Kind == "meta" {
							out = append(out, f.Meta.Kind+"."+f.Meta.Name)
						}
					}
					walk(tupleOrNil(part.Where), repMerge(al, inner))
					return
				}
			}
			items = t
		case base.QCols:
			for _, c := range t {
				items = append(items, c)
			}
		default:
			return
		}
		for _, y := range items {
			switch y.(type) {
			case base.Tuple, base.QCols:
				walk(y, al)
			}
		}
	}
	walk(e, alias)
	return repUniq(out)
}

// repFieldWords – field_words: выражение колонки итогового запроса набора словами (поля – без таблиц: таблицы названы
// рядом); колонка из временной таблицы или вложенного запроса – "" (тогда слова core/dcsfield).
func repFieldWords(schema *dcs.Schema, ds *dcs.DataSet, col string, titles *dcsfield.Titles, enum EnumTitle) string {
	if ds == nil || ds.Kind != "query" {
		return ""
	}
	lin := querylin.New(ds.Query)
	cols := querylin.Cols(lin.Final, col)
	if len(cols) == 0 || cols[0].Expr == nil {
		return ""
	}
	flat := base.QFlat(cols[0].Part.From)
	for _, f := range flat {
		if f.Kind != "meta" {
			return ""
		}
	}
	return (&repWords{schema, titles, enum, false}).w(cols[0].Expr, repCtx{repAliases(flat), nil})
}

// repFTitle – ftitle: заголовок поля схемы; через точку – «Номенклатура → Единица измерения».
func repFTitle(schema *dcs.Schema, path string) string {
	if !strings.Contains(path, ".") {
		return dcsfield.CleanTitle(schema.FieldTitle(path))
	}
	parts := strings.Split(path, ".")
	out := []string{dcsfield.CleanTitle(schema.FieldTitle(parts[0]))}
	for _, x := range parts[1:] {
		out = append(out, source.Humanize(x))
	}
	return strings.Join(out, " → ")
}

func repFTitles(schema *dcs.Schema, paths []string) []any {
	out := make([]any, len(paths))
	for i, p := range paths {
		out[i] = repFTitle(schema, p)
	}
	return out
}

// ---------- вариант: где поле в отчёте ----------

// repAxes – variant_axes: поля группировок строк, колонок и выбранные поля по порядку вложенности: группировки вне
// таблиц и строки таблиц – строки, колонки таблиц и точки диаграмм – колонки.
type repAxes struct{ rows, cols, shown []string }

func repXsi(el *etree.Element) string {
	v, _ := el.Get(dcs.XSI)
	if i := strings.LastIndex(v, ":"); i >= 0 {
		return v[i+1:]
	}
	return v
}

func repVariantAxes(settings *etree.Element) repAxes {
	var out repAxes
	var sel func(el *etree.Element)
	sel = func(el *etree.Element) {
		for _, it := range dcs.Kids(dcs.Kid(el, "selection"), "item") {
			t := repXsi(it)
			if dcs.TextS(it, "use") == "false" {
				continue
			}
			if t == "SelectedItemField" && dcs.TextS(it, "field") != "" {
				out.shown = append(out.shown, dcs.TextS(it, "field"))
			} else if t == "SelectedItemFolder" {
				sel(it)
			}
		}
	}
	var walk func(el *etree.Element, axis string)
	walk = func(el *etree.Element, axis string) {
		for _, ch := range el.Children {
			name := dcs.Ln(ch)
			if !slices.Contains([]string{"item", "row", "column", "series", "point"}, name) ||
				dcs.TextS(ch, "use") == "false" {
				continue
			}
			t := repXsi(ch)
			ax := axis
			switch name {
			case "column", "point":
				ax = "cols"
			case "row", "series":
				ax = "rows"
			}
			if t == "StructureItemTable" || t == "StructureItemChart" {
				walk(ch, axis)
				continue
			}
			dst := &out.rows
			if ax == "cols" {
				dst = &out.cols
			}
			var add []string
			for _, g := range dcsresult.GroupFields(ch) {
				if !slices.Contains(*dst, g.Path) {
					add = append(add, g.Path)
				}
			}
			*dst = append(*dst, add...)
			sel(ch)
			walk(ch, ax)
		}
	}
	if settings != nil {
		sel(settings)
		walk(settings, "rows")
	}
	out.shown = repUniq(out.shown)
	return out
}

// repVTitle – vtitle_of: название варианта: его представление; совпадает с названием отчёта (так у основного) – по
// ключу («Основной»).
func (c *ctx) repVTitle(v *base.DcVariant) string {
	if v == nil {
		return ""
	}
	if v.Title == "" {
		return source.Humanize(v.Name)
	}
	own := c.meta.Synonym
	if own == "" {
		own = c.syn(c.t, c.name)
	}
	if v.Title == own {
		return source.Humanize(v.Name)
	}
	return v.Title
}

// repVariantValues – _variant_values: значения параметров данных варианта словами: {имя в нижнем регистре:
// значение}; не задано – «не задано».
func repVariantValues(v *base.DcVariant) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	for _, it := range dcs.Kids(dcs.Kid(v.Settings, "dataParameters"), "item") {
		name := dcs.TextS(it, "parameter")
		val := dcs.Kid(it, "value")
		s := "не задано"
		if val != nil {
			if nl, _ := val.Get(dcs.NIL); nl != "true" {
				s = dcsfield.ValueWords(val)
			}
		}
		if s == "" {
			s = "не задано"
		}
		out.Set(py.Lower(name), s)
	}
	return out
}

// repVariantView – _variant_view: как пользователь видит параметры варианта: {имя в нижнем регистре: в панели | в
// настройках | недоступна}.
func repVariantView(v *base.DcVariant) map[string]string {
	out := map[string]string{}
	for _, it := range dcs.Kids(dcs.Kid(v.Settings, "dataParameters"), "item") {
		if dcs.TextS(it, "userSettingID") == "" {
			continue
		}
		w, ok := repView[dcs.TextS(it, "viewMode")]
		if !ok {
			w = "в панели формы"
		}
		out[py.Lower(dcs.TextS(it, "parameter"))] = w
	}
	return out
}

// ---------- граф ----------

// reportBuild – build: схема отчёта.
func reportBuild(repo *source.Repo, t, name string) (canon.Obj, error) {
	c, err := newCtx(repo, t, name, true)
	if err != nil {
		return nil, err
	}
	s, root, m, extra, syn := c.s, c.root, c.meta, c.extra, c.syn
	xml, _, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	var schema *dcs.Schema
	failed := false
	if e := py.Catch(func() {
		got, err := dcs.Load(repo, t, name, xml)
		if err != nil {
			failed = true
			return
		}
		schema = got
	}); e != nil || failed {
		// схема не прочитана: отчёт без состава схемы
		schema = nil
		c.notes = append(c.notes, "схема компоновки отчёта не прочитана")
	}
	titles := dcsfield.NewTitles(dcs.MetaReader(repo))
	enum := enumTitleOf(repo)
	ms, err := repo.ModuleTexts("object", t, name)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(ms))
	for i, x := range ms {
		texts[i] = x.Text
	}
	module := strings.Join(texts, "\n")
	var variant *base.DcVariant
	if schema != nil {
		variant = schema.Variant(nil)
	}
	values := py.NewDict[string, string]()
	if variant != nil {
		values = repVariantValues(variant)
	}

	rs := rows(row("Вид", typeTitle(t)), row("Имя", name))
	tpl := dcs.SchemaName(xml)
	if tpl != "" {
		rs = append(rs, row("Схема компоновки", source.Humanize(tpl)))
	}
	if schema != nil {
		rs = append(rs, row("Варианты", itoa(len(schema.Variants))))
	}
	if extra.explanation != "" {
		rs = append(rs, row("Пояснение", extra.explanation))
	}
	title := m.Synonym
	if title == "" {
		title = syn(t, name)
	}
	var sub any = typeTitle(t)
	if extra.explanation != "" {
		sub = extra.explanation
	}
	sub, description := c.rootDesc(sub)
	s.Node(root, "report", title, "name", name, "type", t, "root", true, "sub", sub, "expand", "open",
		"info", canon.O("description", description, "rows", rs))

	// --- состав ---
	var read []string
	if schema != nil {
		read = c.repFields(schema, variant, values, titles, enum)
		c.repParams(schema, variant, values, module)
		c.repVariants(schema)
	}
	if err := c.repForm(repo); err != nil {
		return nil, err
	}

	// --- связи: что читает – таблицы запросов схемы (и вложенных запросов условий): к ним провода «from» от полей ---
	reads, err := reportReads(repo, name)
	if err != nil {
		return nil, err
	}
	type table struct {
		kind, name string
		subs       []any
	}
	var tables []table
	have := map[[2]string]bool{}
	for _, tb := range jlist(jget(reads, "tables")) {
		k, n := pyStr(jget(tb, "kind")), pyStr(jget(tb, "name"))
		tables = append(tables, table{k, n, jlist(jget(tb, "subs"))})
		have[[2]string{k, n}] = true
	}
	for _, x := range read {
		k, n, _ := strings.Cut(x, ".")
		if !have[[2]string{k, n}] {
			tables = append(tables, table{k, n, nil})
		}
	}
	// таблицы наборов, которых нет в поиске по запросам (наборы объединения, временные таблицы) – как в ленте
	// «Сформировать» («Откуда строки»): число «Формирования» и «Что читает» сходятся с ней
	if schema != nil {
		have = map[[2]string]bool{}
		for _, tb := range tables {
			have[[2]string{tb.kind, tb.name}] = true
		}
		for _, tid := range repSourceTables(schema, titles, enum) {
			k, n, _ := strings.Cut(tid, ".")
			if !have[[2]string{k, n}] {
				tables = append(tables, table{k, n, nil})
				have[[2]string{k, n}] = true
			}
		}
	}
	if len(tables) > 0 {
		note := "Таблицы, которые читают запросы схемы отчёта"
		if truthy(jget(reads, "handler")) {
			note += "; перед формированием код отчёта («При компоновке результата») может изменить запрос"
		}
		cid := c.cat("reads", len(tables), "", "info", canon.O("description", note+"."))
		for _, tb := range tables {
			var hs []string
			for _, x := range tb.subs {
				hs = append(hs, source.Humanize(pyStr(x)))
			}
			// состав группы – «in» (по нему страница раскрывает группу); откуда значение поля – связь «from» от поля
			s.Member(cid, objectNode(s, syn, tb.kind, tb.name, "links"), strings.Join(hs, ", "), "")
		}
	}

	// --- поведение: код отчёта, который зовёт 1С ---
	tids := make([]string, len(tables))
	for i, tb := range tables {
		tids[i] = tb.kind + "." + tb.name
	}
	if err := c.repBehavior(module, schema, tpl, tids); err != nil {
		return nil, err
	}

	// --- связи: откуда открывают (поиск по выгрузке – запросом) ---
	c.cat("opened", nil, "", "info", canon.O("description", "Откуда пользователь открывает отчёт: команды отчёта в "+
		"формах других объектов, код, который открывает отчёт, разделы меню."))
	if err := c.environment(); err != nil {
		return nil, err
	}
	return c.out("report")
}

// repFields – _fields: «Поля» – все поля схемы на холсте: итоги первыми, затем группировки варианта, остальные – в
// порядке схемы → таблицы, которые читают условия строк (id «Вид.Имя»).
func (c *ctx) repFields(schema *dcs.Schema, variant *base.DcVariant, values *py.Dict[string, string],
	titles *dcsfield.Titles, enum EnumTitle) []string {
	s, root := c.s, c.root
	var axes repAxes
	if variant != nil {
		axes = repVariantAxes(variant.Settings)
	}
	var order []string
	add := func(k string) {
		if !slices.Contains(order, k) {
			order = append(order, k)
		}
	}
	for _, k := range schema.Totals.Keys() {
		if schema.Fields.Has(k) {
			add(k)
		}
	}
	for _, p := range append(slices.Clone(axes.rows), axes.cols...) {
		if schema.Fields.Has(py.Lower(p)) {
			add(py.Lower(p))
		}
	}
	for _, k := range schema.Fields.Keys() {
		add(k)
	}
	if len(order) == 0 {
		return nil
	}
	cid := c.cat("dcs_fields", len(order), c.top("composition"), "info",
		canon.O("description", "Поля схемы компоновки отчёта: из них строки, колонки и числа отчёта."))
	rowsOf := py.NewDict[string, []any]() // набор данных → какие строки попадают (одно на все его поля)
	vtitle := c.repVTitle(variant)
	words := &repWords{schema, titles, enum, true}
	for _, low := range order {
		f, _ := schema.Fields.Get(low)
		path := f.Path
		resource := schema.Totals.Has(low)
		got := dcsfield.Field(schema, path, resource, titles, 0, false)
		title := strOr(jget(got, "title"))
		if title == "" {
			title = source.Humanize(path)
		}
		title = dcsfield.CleanTitle(title)
		fid := root + ".Field." + path
		tables := []any{}
		var tids []string
		for _, sr := range jlist(orList(jget(got, "sources"))) {
			tid := pyStr(jget(sr, "kind")) + "." + pyStr(jget(sr, "name"))
			var fs []any
			for _, pt := range jlist(orList(jget(sr, "fields"))) {
				fs = append(fs, pt.([]any)[1])
			}
			if fs == nil {
				fs = []any{}
			}
			x := canon.O("id", tid, "title", jget(sr, "title"), "fields", fs)
			if sb := jget(sr, "sub"); truthy(sb) {
				x = append(x, canon.KV{K: "sub", V: source.Humanize(pyStr(sb))})
			}
			if v := jget(sr, "via"); truthy(v) {
				x = append(x, canon.KV{K: "via", V: v})
			}
			tables = append(tables, x)
			tids = append(tids, tid)
		}
		set, hasSet := jget(got, "set").(string)
		var ds *dcs.DataSet
		if hasSet {
			for _, x := range schema.Sets {
				if x.Name == set {
					ds = x
					break
				}
			}
		}
		if set != "" && !rowsOf.Has(set) {
			rowsOf.Set(set, repQueryRows(schema, ds, titles, enum, values))
		}
		var place canon.Obj
		switch {
		case slices.Contains(axes.rows, path):
			place = canon.O("how", "rows")
		case slices.Contains(axes.cols, path):
			place = canon.O("how", "cols")
		case resource && (slices.Contains(axes.shown, path) || len(axes.shown) == 0):
			place = canon.O("how", "cells")
		default:
			place = canon.O("how", "none")
		}
		place = append(place, canon.KV{K: "variant", V: vtitle}, canon.KV{K: "rows", V: repFTitles(schema, axes.rows)},
			canon.KV{K: "cols", V: repFTitles(schema, axes.cols)})
		fwords := jget(got, "words")
		if col, _ := jget(got, "column").(string); col != "" && !truthy(jget(got, "attr")) {
			if fw := repFieldWords(schema, ds, col, titles, enum); fw != "" {
				fwords = fw
			}
		}
		info := canon.O("words", strOr(fwords), "expr", strOr(jget(got, "expr")))
		total := ""
		if tot := jget(got, "total"); truthy(tot) {
			total = repTotal(pyStr(tot))
			info = append(info, canon.KV{K: "total", V: total})
		}
		if cl := jget(got, "calc"); truthy(cl) {
			info = append(info, canon.KV{K: "calc", V: cl})
		}
		frows, _ := rowsOf.Get(set)
		if frows == nil {
			frows = []any{}
		}
		params := []any{}
		for _, p := range jlist(orList(jget(got, "params"))) {
			t, _ := words.param(pyStr(p))
			params = append(params, canon.O("name", p, "title", t))
		}
		info = append(info, canon.KV{K: "tables", V: tables}, canon.KV{K: "set", V: set},
			canon.KV{K: "rows", V: frows}, canon.KV{K: "params", V: params}, canon.KV{K: "place", V: place})
		if u := jget(got, "unknown"); truthy(u) {
			info = append(info, canon.KV{K: "unknown", V: u})
		}
		types := repTypesText(f.Types, c.syn)
		tt := types
		if tt == "" {
			tt = "не указан"
		}
		r := rows(row("Тип", tt), row("Имя", path))
		if total != "" {
			r = append(r, row("Итог по группировкам", total))
		}
		if w := strOr(fwords); w != "" && len(tables) > 0 {
			var ts []string
			for _, x := range tables {
				ts = append(ts, "«"+pyStr(jget(x, "title"))+"»")
			}
			r = append(r, row("Откуда", w+" – "+strings.Join(ts, ", ")))
		}
		badges := []any{}
		if total != "" {
			if !strings.HasPrefix(total, "по формуле") {
				badges = append(badges, "итог: "+total)
			} else {
				badges = append(badges, "итог")
			}
		}
		s.Node(fid, "field", title, "name", path, "sub", types, "badges", badges, "group", "composition",
			"info", canon.O("rows", r, "field", info))
		s.Member(cid, fid, "", "")
		for _, tid := range tids {
			s.Edge(fid, tid, "from", "")
		}
		for _, p := range jlist(orList(jget(got, "params"))) {
			if _, ref := words.param(pyStr(p)); ref != "" {
				pn := ref
				if sp, _ := schema.Params.Get(py.Lower(ref)); sp != nil && sp.Name != "" {
					pn = sp.Name
				}
				s.Edge(fid, root+".Parameter."+pn, "from", "")
			}
		}
	}
	var out []string
	for _, rws := range rowsOf.Values() {
		for _, r := range rws {
			for _, o := range jlist(orList(jget(r, "objs"))) {
				if x := pyStr(o); !slices.Contains(out, x) {
					out = append(out, x)
				}
			}
		}
	}
	return out
}

// repParams – _params: «Параметры» – видимые пользователю (без ограничения использования); служебные, которые схема
// считает из них (выражение «&Период.ДатаНачала»), – строкой у своего; остальные служебные – заметкой группы.
func (c *ctx) repParams(schema *dcs.Schema, variant *base.DcVariant, values *py.Dict[string, string], module string) {
	s, root := c.s, c.root
	var shown []*dcs.Param
	for _, p := range schema.Params.Values() {
		if !p.Restricted {
			shown = append(shown, p)
		}
	}
	if len(shown) == 0 {
		return
	}
	view := map[string]string{}
	if variant != nil {
		view = repVariantView(variant)
	}
	derived := py.NewDict[string, []string]()
	var hidden []string
	for _, p := range schema.Params.Values() {
		if !p.Restricted {
			continue
		}
		if m := reRepDerived.FullMatch(p.Expr); m != nil && schema.Params.Has(py.Lower(m.Group(1))) {
			k := py.Lower(m.Group(1))
			got, _ := derived.Get(k)
			derived.Set(k, append(got, p.Title))
		} else {
			hidden = append(hidden, p.Title)
		}
	}
	qs := make([]string, len(schema.Sets))
	for i, ds := range schema.Sets {
		qs[i] = ds.Query
	}
	queries := strings.Join(qs, "\n")
	desc := "Параметры схемы компоновки: их значения задаёт вариант и пользователь в форме отчёта."
	if len(hidden) > 0 {
		var hs []string
		for _, h := range hidden {
			hs = append(hs, "«"+h+"»")
		}
		desc += " Служебные (ставит схема или код отчёта): " + strings.Join(hs, ", ") + "."
	}
	cid := c.cat("params", len(shown), c.top("composition"), "info", canon.O("description", desc))
	vtitle := c.repVTitle(variant)
	for _, p := range shown {
		low := py.Lower(p.Name)
		var uses []string
		der, _ := derived.Get(low)
		if pyre.Cached(`(?i)&`+pyre.Escape(p.Name)+`(?![\wЁё])`, 0).Search(queries) != nil || len(der) > 0 {
			uses = append(uses, "запрос отчёта")
		}
		if pyre.Cached(`"`+pyre.Escape(p.Name)+`"`, 0).Search(module) != nil {
			uses = append(uses, "код отчёта")
		}
		types := repTypesText(p.Types, c.syn)
		tt := types
		if tt == "" {
			tt = "не указан"
		}
		r := rows(row("Тип", tt), row("Имя", p.Name))
		val, hasVal := values.Get(low)
		if hasVal {
			k := "В варианте"
			if vtitle != "" {
				k = "В варианте «" + vtitle + "»"
			}
			r = append(r, row(k, val))
		}
		if v, ok := view[low]; ok {
			r = append(r, row("Пользователю", v))
		}
		if len(der) > 0 {
			r = append(r, row("Из него", strings.Join(der, ", ")))
		}
		if len(uses) > 0 {
			r = append(r, row("Читает", strings.Join(uses, ", ")))
		}
		sub := val
		if sub == "" {
			sub = types
		}
		badges := []any{}
		if val != "" && val != "не задано" {
			badges = append(badges, val)
		}
		nid := root + ".Parameter." + p.Name
		s.Node(nid, "param", p.Title, "name", p.Name, "sub", sub, "group", "composition", "badges", badges,
			"info", canon.O("rows", r))
		s.Member(cid, nid, "", "")
	}
}

// repVariants – _variants: «Варианты» – строки, колонки, показатели, отбор, значения параметров.
func (c *ctx) repVariants(schema *dcs.Schema) {
	s, root := c.s, c.root
	if len(schema.Variants) == 0 {
		return
	}
	cid := c.cat("variants", len(schema.Variants), c.top("composition"), "info",
		canon.O("description", "Варианты отчёта из схемы: что в строках и колонках, какие числа, отбор и "+
			"значения параметров. Первый открывает 1С, когда вариант не выбран."))
	join := func(paths []string, sep string) string {
		var ts []string
		for _, p := range paths {
			ts = append(ts, repFTitle(schema, p))
		}
		return strings.Join(ts, sep)
	}
	for i, v := range schema.Variants {
		axes := repVariantAxes(v.Settings)
		var r []any
		if len(axes.rows) > 0 {
			r = append(r, row("Строки", join(axes.rows, ", ")))
		}
		if len(axes.cols) > 0 {
			r = append(r, row("Колонки", join(axes.cols, ", ")))
		}
		var shown []string
		for _, p := range axes.shown {
			if schema.Totals.Has(py.Lower(p)) {
				shown = append(shown, p)
			}
		}
		if len(shown) > 0 {
			r = append(r, row("Числа", join(shown, ", ")))
		}
		var flt []dcsfield.Filter
		if v.Settings != nil {
			dcsfield.FilterItems(dcs.Kid(v.Settings, "filter"), schema, &flt)
		}
		var on, user []string
		for _, f := range flt {
			if f.Use {
				on = append(on, f.Text)
			}
		}
		for _, f := range flt {
			if f.User && !f.Use {
				user = append(user, f.Title)
			}
		}
		if len(on) > 0 {
			r = append(r, row("Отбор", strings.Join(on, "; ")))
		}
		if len(user) > 0 {
			r = append(r, row("Отбор пользователя", strings.Join(user, ", ")))
		}
		if vals := repVariantValues(v); vals.Len() > 0 {
			var ps []string
			for k, x := range vals.All() {
				t := ""
				if p, _ := schema.Params.Get(k); p != nil {
					t = p.Title
				}
				if t == "" {
					t = source.Humanize(k)
				}
				ps = append(ps, t+" – "+x)
			}
			r = append(r, row("Параметры", strings.Join(ps, "; ")))
		}
		sub := ""
		badges := []any{}
		if i == 0 {
			sub = "основной"
			if len(schema.Variants) > 1 {
				badges = append(badges, "открывается первым")
			}
		}
		nid := root + ".Variant." + v.Name
		s.Node(nid, "variant", c.repVTitle(v), "name", v.Name, "group", "composition", "sub", sub, "badges", badges,
			"info", canon.O("rows", append([]any{row("Ключ", v.Name)}, r...)))
		s.Member(cid, nid, "", "")
	}
}

// repForm – _form: формы отчёта: свои – группой «Формы», как у документа; своей основной нет – основная форма отчётов
// конфигурации узлом «Форма отчёта» прямо в составе (её открывает 1С; вкладка – мастер форм, link).
func (c *ctx) repForm(repo *source.Repo) error {
	def, err := repo.DefaultForm(c.t, c.meta.Defaults)
	if err != nil {
		return err
	}
	if len(c.meta.Forms) > 0 {
		if _, err := c.forms("", "forms", ""); err != nil {
			return err
		}
	}
	if def == "" || !strings.HasPrefix(def, "ОбщаяФорма.") {
		return nil
	}
	fid := c.root + ".Form." + def
	_, cf, _ := strings.Cut(def, ".")
	xml, _, err := repo.Read("CommonForms/"+cf+".xml", "")
	if err != nil {
		return err
	}
	title := mdSynonym(xml)
	if title == "" {
		title = source.Humanize(cf)
	}
	c.s.Node(fid, "form", "Форма отчёта", "name", def, "sub", "общая форма отчётов", "badges", []any{"основная"},
		"group", "composition", "info", canon.O(
			"description", "Своей формы у отчёта нет – 1С открывает основную форму отчётов конфигурации. Что "+
				"в ней своего у этого отчёта – параметры варианта и обработчики формы в модуле отчёта.",
			"rows", rows(row("Форма", title), row("Роль", "основная форма отчётов конфигурации")),
			"link", canon.O("kind", "form", "object", "Отчет."+c.name, "form", def)))
	c.s.Member(c.top("composition"), fid, "", "")
	return nil
}

// repBehavior – _behavior: код отчёта, который зовёт 1С: «При компоновке результата», обработчики формы отчёта и
// «Обработка проверки заполнения» в модуле отчёта; «Формирование» – лента «Сформировать» у отчёта, которого 1С
// компонует по схеме (в основной схеме есть наборы данных), или команда «Сформировать» своей формы – у отчёта, который
// строит код формы (основной схемы нет или в ней нет наборов данных: схема – только носитель настроек). reads –
// таблицы, которые читают запросы схемы («Что читает»): у «Формирования» – его число и члены, как регистры у
// «Проведения».
func (c *ctx) repBehavior(module string, schema *dcs.Schema, tpl string, reads []string) error {
	s, root := c.s, c.root
	declared := map[string]bool{}
	for _, p := range procs(module) {
		declared[py.Lower(p.name)] = true
	}
	exported := map[string]bool{}
	for _, m := range reRepExported.FindIter(module) {
		exported[py.Lower(m.Group(1))] = true
	}
	var got []repEv
	hit := slices.ContainsFunc(repCompose, func(x string) bool { return declared[py.Lower(x)] })
	if hit {
		desc, _ := c.card.Events.Get("OnComposeResult")
		if desc == nil {
			desc = ""
		}
		got = append(got, repEv{root + "#event.OnComposeResult", "При компоновке результата", "перед выводом результата",
			rows(row("Когда", "перед выводом результата: может изменить настройки и запрос"), row("Где", "модуль отчёта")),
			desc, nil})
	}
	for _, fe := range repFormEvents {
		if declared[py.Lower(fe.ev)] && exported[py.Lower(fe.ev)] {
			got = append(got, repEv{root + "#event.form." + fe.ev, source.Humanize(fe.ev), "форма отчёта: " + fe.when,
				rows(row("Когда", "форма отчёта, "+fe.when), row("Где", "модуль отчёта")), "", nil})
		}
	}
	// проверка заполнения отчёта (ПроверитьЗаполнение): платформа зовёт её у объекта отчёта; перед формированием её
	// зовёт форма (своя – кодом, основная форма отчётов – по свойству проверки заполнения)
	if declared["обработкапроверкизаполнения"] {
		desc, _ := c.card.Events.Get("FillCheckProcessing")
		if desc == nil {
			desc = ""
		}
		got = append(got, repEv{root + "#event.FillCheckProcessing", "Обработка проверки заполнения",
			"проверка заполнения отчёта",
			rows(row("Когда", "проверка заполнения отчёта (ПроверитьЗаполнение): форма зовёт её перед формированием"),
				row("Где", "модуль отчёта")), desc, nil})
	}
	cid := ""
	if schema != nil && len(schema.Sets) > 0 {
		// «Формирование» – как «Проведение» у документа: раскрытие – лента «Сформировать» (viz/compose, страница –
		// POST /api/flow/compose); число и члены – таблицы базы, которые читает отчёт (у «Проведения» – регистры,
		// которые пишет документ), «При компоновке результата» – тоже член; таблиц не прочли – число неизвестно
		n := len(reads)
		if hit {
			n++
		}
		var count any
		if n > 0 {
			count = n
		}
		cid = c.catAs("posting", count, "", "Формирование", "", "info", canon.O(
			"description", "Что 1С делает, когда пользователь нажимает «Сформировать»: параметры, код отчёта перед "+
				"выводом, откуда строки, отбор, показатели, группировки, результат. Число – таблицы базы, которые "+
				"читает отчёт.",
			"lane", "compose"))
		for _, tid := range reads {
			s.Member(cid, tid, "читает", "")
		}
	} else if schema != nil || tpl == "" {
		cmd, err := c.repFormCompose(schema != nil)
		if err != nil {
			return err
		}
		if cmd != nil {
			got = append(got, *cmd)
		}
	}
	for _, e := range got {
		info := canon.O("rows", e.rows)
		if truthy(e.desc) {
			info = append(info, canon.KV{K: "description", V: e.desc})
		}
		if e.link != nil {
			info = append(info, canon.KV{K: "link", V: e.link})
		}
		s.Node(e.id, "event", e.title, "name", e.id[strings.LastIndex(e.id, ".")+1:], "sub", e.sub, "group", "behavior",
			"badges", []any{"свой код"}, "info", info)
		parent := c.top("behavior")
		if cid != "" && strings.HasSuffix(e.id, "#event.OnComposeResult") {
			parent = cid
		}
		s.Member(parent, e.id, "", "")
	}
	return nil
}

// repEv – узел поведения отчёта: id, название, подпись, строки, описание, ссылка (nil – нет).
type repEv struct {
	id, title, sub string
	rows           []any
	desc           any
	link           canon.Obj
}

var (
	reRepCall      = pyre.MustCompile(`([^\W\d]\w*)\s*\(`, 0)
	reRepCommon    = pyre.MustCompile(`("?)\b([^\W\d]\w*)\.([^\W\d]\w*)\b(?:\s*\(|")`, 0)
	reRepFillCheck = pyre.MustCompile(`(?i)\bПроверитьЗаполнение\s*\(`, 0)
	reRepProcEnd   = pyre.MustCompile(`(?i)\s*(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)\b`, 0)
)

// repFormCompose – _form_compose: отчёт строит код своей формы: команда «Сформировать» основной формы (своей, не
// общей) → узел поведения (ссылка – на вкладку формы) | nil – своей формы или такой команды нет. Строки – процедура
// команды, проверка заполнения и что она зовёт: процедуры общих модулей в ней и в процедурах формы, которые она зовёт
// (один уровень), – и строкой («Модуль.Метод» – фоновое задание). empty – основная схема есть, но без наборов данных.
func (c *ctx) repFormCompose(empty bool) (*repEv, error) {
	repo, t, name := c.repo, c.t, c.name
	def, err := repo.DefaultForm(t, c.meta.Defaults)
	if err != nil {
		return nil, err
	}
	if def == "" || source.CommonForm(def) != "" { // общая форма или формы нет – не код своей формы
		return nil, nil
	}
	form := def[strings.LastIndex(def, ".")+1:]
	xml, _, _, err := repo.FormXML(t, name, form)
	if err != nil {
		return nil, err
	}
	el, perr := etree.FromText(xml)
	if perr != nil {
		return nil, nil
	}
	action := ""
	for cmd := range el.Iter("") {
		if dcs.Ln(cmd) != "Command" {
			continue
		}
		var ts []string
		act := ""
		for x := range cmd.Iter("") {
			switch dcs.Ln(x) {
			case "content":
				ts = append(ts, x.Text)
			case "Action":
				if act == "" && x.Text != "" {
					act = x.Text
				}
			}
		}
		cname, _ := cmd.Get("name")
		if act != "" && (strings.Contains(strings.Join(ts, " "), "Сформировать") ||
			strings.Contains(py.Lower(cname), "сформировать")) {
			action = py.Strip(act)
			break
		}
	}
	if action == "" {
		return nil, nil
	}
	ms, err := repo.FormModules(t, name, form)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(ms))
	for i, m := range ms {
		texts[i] = m.Text
	}
	bodies := repProcBodies(strings.Join(texts, "\n"))
	key := py.Lower(action)
	body, ok := bodies.Get(key)
	if !ok {
		return nil, nil
	}
	// процедуры формы, которые зовёт команда (один уровень), – их код тоже её
	own := []string{body}
	seen := map[string]bool{}
	for _, m := range reRepCall.FindIter(body) {
		k := py.Lower(m.Group(1))
		if seen[k] {
			continue
		}
		seen[k] = true
		if b, ok := bodies.Get(k); ok && k != key {
			own = append(own, b)
		}
	}
	code := strings.Join(own, "\n")
	cat, err := repo.Catalog()
	if err != nil {
		return nil, err
	}
	// что зовёт: первыми – фоновые задания и процедуры «Сформировать...» (там строится отчёт), затем служебные
	type call struct {
		bg, build bool
		at        int
	}
	found := py.NewDict[string, call]()
	for _, m := range reRepCommon.FindIter(code) {
		mod, ok := cat.Common.Get(py.Lower(m.Group(2)))
		if !ok || mod == "" {
			continue
		}
		k := "«" + source.Humanize(mod) + "» › «" + source.Humanize(m.Group(3)) + "»"
		prev, had := found.Get(k)
		at := found.Len()
		if had {
			at = prev.at
		}
		found.Set(k, call{m.Group(1) != "" || prev.bg, strings.Contains(py.Lower(m.Group(3)), "сформир"), at})
	}
	keys := found.Keys()
	sort.SliceStable(keys, func(i, j int) bool {
		a, _ := found.Get(keys[i])
		b, _ := found.Get(keys[j])
		if a.bg != b.bg {
			return a.bg
		}
		if a.build != b.build {
			return a.build
		}
		return a.at < b.at
	})
	var calls []string
	for _, k := range keys {
		if v, _ := found.Get(k); v.bg {
			k += " (фоновым заданием)"
		}
		calls = append(calls, k)
	}
	md, _, err := repo.FormMd(t, name, form)
	if err != nil {
		return nil, err
	}
	fsyn := mdSynonym(md)
	if fsyn == "" {
		fsyn = source.Humanize(form)
	}
	rs := rows(row("Когда", "пользователь нажимает «Сформировать»"),
		row("Где", "форма «"+fsyn+"», процедура «"+source.Humanize(action)+"»"))
	if reRepFillCheck.Search(code) != nil {
		rs = append(rs, row("Проверяет", "заполнение отчёта – «Обработка проверки заполнения»"))
	}
	if len(calls) > 0 {
		rs = append(rs, row("Зовёт", strings.Join(calls, "; ")))
	}
	why := "основной схемы компоновки нет"
	if empty {
		why = "основная схема компоновки – без наборов данных (только настройки), 1С по ней не компонует"
	}
	return &repEv{c.root + "#event.form.command." + action, "Сформировать", "команда формы «" + fsyn + "»", rs,
		"Отчёт строит код своей формы: " + why + " – ленты «Сформировать» по схеме у него нет.",
		canon.O("kind", "form", "object", "Отчет."+name, "form", form)}, nil
}

// repProcBodies – _proc_bodies: тела процедур модуля: {имя в нижнем регистре: текст от объявления до конца}.
func repProcBodies(text string) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	lines := py.SplitLines(text)
	for _, p := range procs(text) {
		end := len(lines)
		for i := p.line; i < len(lines); i++ {
			if reRepProcEnd.Match(lines[i]) != nil {
				end = i
				break
			}
		}
		k := py.Lower(p.name)
		if !out.Has(k) {
			lo := min(p.line-1, end)
			out.Set(k, strings.Join(lines[lo:end], "\n"))
		}
	}
	return out
}

// ---------- откуда открывают (запросом) ----------

// reportOpened – opened: откуда открывают отчёт → {"items": [{"type", "name", "title"?, "label", "info"}], "notes"}:
// команды отчёта – объекты типа параметра команды (команда в их формах); код, который упоминает отчёт («Отчеты.Имя»,
// «"Отчет.Имя"») – объекты-владельцы модулей (общие модули – заметкой); подсистемы, в составе которых отчёт (раздел
// меню).
func reportOpened(repo *source.Repo, name string) (any, error) {
	return repo.Cached("_viz/opened_v"+itoa(reportOpenedV)+"_Report."+name+".json", func() (any, error) {
		items := []canon.Obj{}
		notes := []any{}
		xml, _, err := repo.ObjectXML("Report", name)
		if err != nil {
			return nil, err
		}
		var obj *etree.Element
		if r, err := etree.FromText(xml); err == nil && len(r.Children) > 0 {
			obj = r.Children[0]
		}
		if obj != nil {
			for cmd := range obj.Iter("") {
				if dcs.Ln(cmd) != "Command" {
					continue
				}
				props := dcs.Kid(cmd, "Properties")
				var types []string
				if props != nil {
					for x := range props.Iter("") {
						if dcs.Ln(x) == "Type" && strings.HasPrefix(x.Text, "cfg:") {
							types = append(types, py.Strip(x.Text))
						}
					}
				}
				ctitle := ""
				if synEl := dcs.Kid(props, "Synonym"); synEl != nil {
					for x := range synEl.Iter("") {
						if dcs.Ln(x) == "content" {
							ctitle = py.Strip(x.Text)
							break
						}
					}
				}
				if ctitle == "" {
					ctitle = source.Humanize(dcs.TextS(props, "Name"))
				}
				for _, tt := range types {
					if m := reRepCmdType.Match(tt); m != nil {
						items = append(items, canon.O("type", m.Group(1), "name", m.Group(2), "label", "команда «"+ctitle+"»",
							"info", canon.O("rows", rows(row("Как", "команда «"+ctitle+"» в его формах")))))
					}
				}
			}
		}
		rx := pyre.Cached(`(?i)(?:Отчеты|Отчет|Reports|Report)\.`+pyre.Escape(name)+`(?![\wЁё])`, 0)
		hits, err := wSearchAll(repo, name, "**/*.bsl")
		if err != nil {
			return nil, err
		}
		places, common := kindPlaces(hits, rx)
		for _, p := range places {
			if isStr(jget(p, "type"), "Report") && isStr(jget(p, "name"), name) {
				continue
			}
			cnt, _ := jget(p, "count").(int)
			items = append(items, canon.O("type", jget(p, "type"), "name", jget(p, "name"),
				"label", Plural(cnt, "место", "места", "мест")+" в коде",
				"info", canon.O("rows", rows(row("Как", "код открывает или подключает отчёт: "+pyStr(jget(p, "where")))))))
		}
		notes = append(notes, commonNote(common, "упоминается")...)
		subs, err := wSearchAll(repo, "Report."+name+"<", "cf/Subsystems/**/*.xml")
		if err != nil {
			return nil, err
		}
		for _, h := range subs {
			m := reRepSubPath.Search(pyStr(jget(h, "file_path")))
			if m == nil {
				continue
			}
			var chain []string
			for _, x := range strings.Split(m.Group(1), "/") {
				if x != "Subsystems" {
					chain = append(chain, x)
				}
			}
			var titles []string
			menu := true
			for i := range chain {
				sx, _, err := repo.Read("Subsystems/"+strings.Join(chain[:i+1], "/Subsystems/")+".xml", "")
				if err != nil {
					return nil, err
				}
				// подсистема вне командного интерфейса (служебная) – не раздел меню
				menu = menu && !strings.Contains(sx, "<IncludeInCommandInterface>false</IncludeInCommandInterface>")
				t := mdSynonym(sx)
				if t == "" {
					t = source.Humanize(chain[i])
				}
				titles = append(titles, t)
			}
			if !menu {
				continue
			}
			items = append(items, canon.O("type", "Subsystem", "name", strings.Join(chain, "."),
				"title", strings.Join(titles, " › "), "label", "раздел меню",
				"info", canon.O("rows", rows(row("Как", "в меню раздела")))))
		}
		seen := map[[2]string]bool{}
		out := []any{}
		for _, it := range items {
			k := [2]string{pyStr(jget(it, "type")), pyStr(jget(it, "name"))}
			if !seen[k] {
				seen[k] = true
				out = append(out, it)
			}
		}
		return canon.O("items", out, "notes", notes), nil
	})
}

// reportExpandOpened – expand_opened: узлы группы «Откуда открывают».
func reportExpandOpened(repo *source.Repo, name, node string, s *Schema, syn synFunc) (any, error) {
	data, err := reportOpened(repo, name)
	if err != nil {
		return nil, err
	}
	for _, it := range jlist(jget(data, "items")) {
		var nid string
		if isStr(jget(it, "type"), "Subsystem") {
			nid = "Subsystem." + pyStr(jget(it, "name"))
			s.Node(nid, "subsystem", pyStr(jget(it, "title")), "name", jget(it, "name"), "sub", "раздел меню",
				"group", "links", "info", jget(it, "info"))
		} else {
			nid = objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
			n, _ := s.Nodes.Get(nid)
			n.Set("info", jget(it, "info"))
		}
		label, _ := jget(it, "label").(string)
		s.Member(node, nid, label, "")
	}
	return data, nil
}
