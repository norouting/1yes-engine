// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_lineage.py
//
// Откуда значение колонки таблицы формы обработки – строками «Логики» шага ленты (случай «Обработкой»): журнал нажатий
// ядра (запись cols: присваивание «Строка.Колонка = ДругаяСтрока.Колонка» и путь той колонки через запросы, временные
// таблицы и таблицы-параметры до таблицы базы) → по порядку исполнения: откуда значение сначала, что с ним делает
// каждый запрос (ВЫБОР – словами, с подставленными значениями параметров; ветки, которые на этих параметрах не
// выполняются, – без них; агрегат – «самая ранняя ...»), затем – присваивание колонке. Словами не прочесть – кодом.
package service

import (
	"math"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

var flEmpty = []string{"пустая дата", "пустая ссылка", "", "0", "Неопределено"}

var flGen = map[string]string{"InformationRegister": "регистра сведений", "AccumulationRegister": "регистра накопления",
	"AccountingRegister": "регистра бухгалтерии", "Document": "документа", "Catalog": "справочника"}

var flSub = map[string]string{"InformationRegister": "Регистр сведений", "AccumulationRegister": "Регистр накопления",
	"AccountingRegister": "Регистр бухгалтерии", "Document": "Документ", "Catalog": "Справочник"}

var flNumOps = map[string]string{"<": "меньше", "<=": "не больше", ">": "больше", ">=": "не меньше", "=": "равно",
	"<>": "не равно"}

var flOps = map[string]string{"<": "раньше, чем", "<=": "не позже, чем", ">": "позже, чем", ">=": "не раньше, чем",
	"=": "равна", "<>": "не равна"}

var (
	reFlField = pyre.MustCompile(`«[^»]+»(?: \(«[^»]+»\))? `, 0)
	reFlDated = pyre.MustCompile(`\d\d\.\d\d\.\d{4}.*`, 0)
	reFlRow   = pyre.MustCompile(`^(?:Строка|Стр|Row)(?=[A-ZА-ЯЁ])`, 0)
	reFlInto  = pyre.MustCompile(`^(?:Вт|Tt)(?=[A-ZА-ЯЁ])`, 0)
	reFlNum   = pyre.MustCompile(`-?\d+(?:[.,]\d+)?`, 0)
)

// tri – истинность условия по параметрам: да, нет, зависит от строк (None).
type tri int8

const (
	triNone tri = iota
	triFalse
	triTrue
)

// tup – выражение из JSON (списки) → кортежи, как у dcs.select.
func tup(e any) any {
	l, ok := e.([]any)
	if !ok {
		return e
	}
	out := make(base.Tuple, len(l))
	for i, x := range l {
		out[i] = tup(x)
	}
	return out
}

// tupOf – выражение кортежем (не кортеж – ok=false).
func tupOf(e any) (base.Tuple, bool) {
	t, ok := e.(base.Tuple)
	return t, ok
}

// head – e[0] кортежа строкой ("" – не строка).
func head(t base.Tuple) string {
	if len(t) == 0 {
		py.Throw("IndexError", "tuple index out of range")
	}
	s, _ := t[0].(string)
	return s
}

func tget(t base.Tuple, i int) any {
	if i >= len(t) {
		py.Throw("IndexError", "tuple index out of range")
	}
	return t[i]
}

// tstrs – части пути (кортеж строк).
func tstrs(v any) []string {
	t, _ := v.(base.Tuple)
	out := make([]string, len(t))
	for i, x := range t {
		out[i] = viz.PyStr(x)
	}
	return out
}

func lastOf(xs []string) string {
	if len(xs) == 0 {
		py.Throw("IndexError", "tuple index out of range")
	}
	return xs[len(xs)-1]
}

// flTitle – _title: имя колонки словами в кавычках.
func flTitle(name string) string { return "«" + source.Humanize(name) + "»" }

// flPron – _pron: местоимение для значения колонки в ветке ВЫБОР.
func flPron(name string) string {
	w := py.Lower(strings.Split(source.Humanize(name), " ")[0])
	switch {
	case strings.HasSuffix(w, "а") || strings.HasSuffix(w, "я") || strings.HasSuffix(w, "ь"):
		return "она"
	case strings.HasSuffix(w, "о") || strings.HasSuffix(w, "е"):
		return "оно"
	}
	return "он"
}

func inStrs(v any, xs []string) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	for _, x := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// flShown – _shown: значения колонки на этих данных – словами для пояснения строки ("" – None).
func flShown(values, rows any) string {
	vs := viz.Items(values)
	var vals []string
	for _, v := range vs {
		if inStrs(v, flEmpty) {
			vals = append(vals, "пусто")
		} else {
			vals = append(vals, viz.PyStr(v))
		}
	}
	if len(vals) == 0 {
		return ""
	}
	var uniq []string
	seen := map[string]bool{}
	for _, v := range vals {
		if !seen[v] {
			seen[v] = true
			uniq = append(uniq, v)
		}
	}
	n := int64(0)
	if r, ok := rows.(int64); ok {
		n = r
	}
	out := "на этих данных – " + strings.Join(uniq, ", ")
	if n > 0 && int64(len(uniq)) < n && len(vs) >= 3 {
		out += " и др."
	}
	return out
}

// flWords – _Words: выражение запроса узла пути → слова.
type flWords struct {
	keys   map[string]string // имя в нижнем регистре → как в узле
	params map[string]any
	own    string
	deps   any // путь поля → откуда (таблица базы, колонка временной таблицы)
	titles *dcsfield.Titles
}

func newFlWords(node any, own string, titles *dcsfield.Titles) *flWords {
	w := &flWords{keys: map[string]string{}, params: map[string]any{}, own: py.Lower(own), titles: titles}
	p := orD(viz.Get(node, "params"))
	for _, k := range viz.Items(p) {
		ks := viz.PyStr(k)
		w.keys[py.Lower(ks)] = ks
		w.params[py.Lower(ks)] = viz.Get(p, ks)
	}
	w.deps = orD(viz.Get(node, "from"))
	return w
}

// dep – self.deps.get(".".join(path)) or {}.
func (w *flWords) dep(path []string) any {
	return orD(viz.Get(w.deps, strings.Join(path, ".")))
}

// same – значение – своя колонка основной таблицы запроса (не присоединённой): значение не меняется.
func (w *flWords) same(e any) bool {
	t, ok := tupOf(e)
	if !ok || head(t) != "path" {
		return false
	}
	parts := tstrs(tget(t, 1))
	return py.Lower(lastOf(parts)) == w.own && !viz.Truthy(viz.Get(w.dep(parts), "join"))
}

// field – поле пути словами: колонка и чья она – таблица базы, временная таблица запроса – по её имени; source –
// значение ветки, и поле – та же колонка: «из «таблица»».
func (w *flWords) field(path []string, src bool) string {
	d := w.dep(path)
	own := flTitle(lastOf(path))
	table := ""
	if viz.Truthy(viz.Get(d, "kind")) && w.titles != nil {
		// подписи нет (имя не строка) – имя словами
		if name, ok := viz.Get(d, "name").(string); ok {
			kind := viz.PyStr(viz.Get(d, "kind"))
			fp := tstrs(tup(viz.Get(d, "field")))
			if !viz.Truthy(viz.Get(d, "field")) {
				fp = []string{lastOf(path)}
			}
			table, own = w.titles.Table(kind, name), w.titles.Field(kind, name, fp)
		}
	} else if into := viz.Get(d, "into"); viz.Truthy(into) {
		table = py.Lower(source.Humanize(reFlInto.Sub("", viz.PyStr(into), 0)))
	}
	if table == "" {
		return own
	}
	if src && py.Lower(lastOf(path)) == w.own {
		return "из «" + table + "»"
	}
	return own + " («" + table + "»)"
}

// param – self.params.get(name.lower(), (dflt, None)).
func (w *flWords) param(name, dflt string) (string, any) {
	k, ok := w.keys[py.Lower(name)]
	if !ok {
		return dflt, nil
	}
	return k, w.params[py.Lower(name)]
}

func (w *flWords) par(name string) string {
	k, v := w.param(name, name)
	t := py.Lower(source.Humanize(k))
	if v != nil && !viz.PyEq(v, "неизвестно") && !viz.PyEq(v, "таблица") {
		return t + " (" + viz.PyStr(v) + ")"
	}
	return t
}

func (w *flWords) truth(e any) tri {
	t, ok := tupOf(e)
	if !ok {
		return triNone
	}
	switch head(t) {
	case "par":
		_, v := w.param(viz.PyStr(tget(t, 1)), "")
		if viz.PyEq(v, "Истина") {
			return triTrue
		}
		if viz.PyEq(v, "Ложь") {
			return triFalse
		}
		return triNone
	case "lit":
		if x, ok := tupOf(tget(t, 1)); ok && head(x) == "bool" {
			if viz.Truthy(tget(x, 1)) {
				return triTrue
			}
			return triFalse
		}
	case "not":
		switch w.truth(tget(t, 1)) {
		case triTrue:
			return triFalse
		case triFalse:
			return triTrue
		}
		return triNone
	case "and", "or":
		var xs []tri
		for _, x := range t[1:] {
			xs = append(xs, w.truth(x))
		}
		has := func(v tri) bool {
			for _, x := range xs {
				if x == v {
					return true
				}
			}
			return false
		}
		all := func(v tri) bool {
			for _, x := range xs {
				if x != v {
					return false
				}
			}
			return true
		}
		if head(t) == "and" {
			if has(triFalse) {
				return triFalse
			}
			if all(triTrue) {
				return triTrue
			}
			return triNone
		}
		if has(triTrue) {
			return triTrue
		}
		if all(triFalse) {
			return triFalse
		}
	}
	return triNone
}

func (w *flWords) prune(e any) any {
	t, ok := tupOf(e)
	if !ok || len(t) == 0 || (head(t) != "and" && head(t) != "or") {
		return e
	}
	var keep []any
	for _, x := range t[1:] {
		if w.truth(x) == triNone {
			keep = append(keep, w.prune(x))
		}
	}
	if len(keep) == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	if len(keep) == 1 {
		return keep[0]
	}
	out := keep[0]
	for _, x := range keep[1:] {
		out = base.Tuple{t[0], out, x}
	}
	return out
}

// pad – f"{n:0w}".
func pad(n int64, w int) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
		w--
	}
	for len(s) < w {
		s = "0" + s
	}
	if neg {
		s = "-" + s
	}
	return s
}

// numVal – число (int или float, у Python bool – тоже int) → float и есть ли.
func numVal(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// isLitNull – x == ("lit", ("null",)).
func isLitNull(x any) bool {
	t, ok := tupOf(x)
	if !ok || len(t) != 2 || t[0] != "lit" {
		return false
	}
	v, ok := tupOf(t[1])
	return ok && len(v) == 1 && v[0] == "null"
}

// isTup1 – v == (s,).
func isTup1(v any, s string) bool {
	t, ok := tupOf(v)
	return ok && len(t) == 1 && t[0] == s
}

// value – value: значение выражения словами ("", false – None); src – значение ветки ВЫБОР (своя колонка
// присоединённой таблицы – «из ...»).
func (w *flWords) value(e any, name string, src bool) (string, bool) {
	t, ok := tupOf(e)
	if !ok {
		return "", false
	}
	switch head(t) {
	case "path":
		parts := tstrs(tget(t, 1))
		joined := viz.Truthy(viz.Get(w.dep(parts), "join"))
		if name != "" && py.Lower(lastOf(parts)) == py.Lower(name) && !joined {
			return flPron(lastOf(parts)), true
		}
		// поле присоединённой таблицы – с её названием (склад настройки, схемы); основной – именем
		if len(parts) >= 2 && joined {
			return w.field(parts, src), true
		}
		return flTitle(lastOf(parts)), true
	case "par":
		return w.par(viz.PyStr(tget(t, 1))), true
	case "attr":
		// поле значения: «ВЫРАЗИТЬ(Т.Номенклатура КАК Справочник.Номенклатура).ТипНоменклатуры» – «Тип номенклатуры»
		bt, ok := tupOf(tget(t, 1))
		if !ok || !viz.Truthy(tget(t, 2)) {
			return "", false
		}
		flds := tstrs(tget(t, 2))
		var ref base.Tuple
		if head(bt) == "cast" {
			if r, ok := tupOf(tget(bt, 2)); ok && head(r) == "ref" {
				ref = r
			}
		}
		if len(ref) >= 3 && w.titles != nil { // ref без вида и имени – имя словами
			return w.titles.Field(viz.PyStr(ref[1]), viz.PyStr(ref[2]), flds), true
		}
		return flTitle(lastOf(flds)), true
	case "fn":
		fn := py.Lower(viz.PyStr(tget(t, 1)))
		if fn == "естьnull" || fn == "isnull" {
			if args, _ := tupOf(tget(t, 2)); len(args) > 0 {
				// ЕСТЬNULL(А, Б): второе – что, когда первого нет (нет строки соединения); NULL вторым – просто А
				a, aok := w.value(args[0], name, src)
				if !aok || len(args) < 2 || args[1] == nil || isLitNull(args[1]) {
					return a, aok
				}
				b, bok := w.value(args[1], name, src)
				if !bok {
					return "", false
				}
				// одно и то же поле из разных таблиц соединения подряд – один раз
				var uniq []string
				seen := map[string]bool{}
				for _, x := range append([]string{a}, strings.Split(b, ", нет – ")...) {
					if !seen[x] {
						seen[x] = true
						uniq = append(uniq, x)
					}
				}
				return strings.Join(uniq, ", нет – "), true
			}
		}
		if fn == "датавремя" || fn == "datetime" {
			args, _ := tupOf(tget(t, 2))
			var nums []any
			for _, x := range args {
				if xt, ok := tupOf(x); ok && len(xt) > 0 && head(xt) == "lit" {
					if lt, ok := tupOf(tget(xt, 1)); ok {
						nums = append(nums, tget(lt, 1))
					}
				}
			}
			if len(nums) < 3 {
				return "", false
			}
			var ymd [3]int64
			for i, x := range nums {
				f, ok := numVal(x)
				if !ok {
					return "", false
				}
				if i < 3 {
					if n, ok := x.(int64); ok {
						ymd[i] = n
					} else {
						ymd[i] = int64(math.Trunc(f))
					}
				}
			}
			if ymd == [3]int64{1, 1, 1} {
				return "пустая дата", true
			}
			return pad(ymd[2], 2) + "." + pad(ymd[1], 2) + "." + pad(ymd[0], 4), true
		}
	case "lit":
		lv := tget(t, 1)
		if isTup1(lv, "null") {
			return "пусто", true
		}
		if isTup1(lv, "undef") {
			return "неопределено", true
		}
		v, _ := tupOf(lv)
		if len(v) > 0 && head(v) == "value" {
			parts := strings.Split(viz.PyStr(tget(v, 1)), ".")
			last := parts[len(parts)-1]
			if l := py.Lower(last); l == "пустаяссылка" || l == "emptyref" {
				return "пустое значение", true
			}
			if len(parts) == 3 && (parts[0] == "Перечисление" || parts[0] == "Enum") && w.titles != nil {
				// значение перечисления – синонимом, как в поле
				got := ""
				if m := w.titles.Meta("Enum", parts[1]); m != nil {
					for _, p := range m.ValueNames { // dict(value_names): последнее одноимённое
						if p[0] != "" && p[0] == parts[2] {
							got = p[1]
						}
					}
				}
				if got != "" {
					return "«" + got + "»", true
				}
			}
			return "«" + source.Humanize(last) + "»", true
		}
		if len(v) > 0 && (head(v) == "num" || head(v) == "str") {
			x := tget(v, 1)
			if head(v) == "str" {
				return viz.PyStr(x), true
			}
			if f, ok := numVal(x); ok && f == math.Trunc(f) && !math.IsInf(f, 0) {
				if n, ok := x.(int64); ok {
					return strconv.FormatInt(n, 10), true
				}
				return strconv.FormatFloat(f, 'f', 0, 64), true
			}
			return viz.PyStr(x), true
		}
		return "", false
	case "cast":
		return w.value(tget(t, 1), name, false)
	}
	return "", false
}

func (w *flWords) cond(e any) (string, bool) {
	t, ok := tupOf(e)
	if !ok {
		return "", false
	}
	switch k := head(t); k {
	case "and", "or":
		var parts []string
		for _, x := range t[1:] {
			s, ok := w.cond(x)
			if !ok {
				return "", false
			}
			parts = append(parts, s)
		}
		// одно поле подряд – один раз
		for i := len(parts) - 1; i > 0; i-- {
			if m := reFlField.Match(parts[i]); m != nil && strings.HasPrefix(parts[i-1], m.Group(0)) {
				parts[i] = parts[i][m.End(0):]
			}
		}
		sep := " или "
		if k == "and" {
			sep = " и "
		}
		return strings.Join(parts, sep), true
	case "not":
		if x, ok := tupOf(tget(t, 1)); ok && head(x) == "isnull" {
			a, ok := w.value(tget(x, 1), "", false) // НЕ (А ЕСТЬ NULL) – «А есть»
			if !ok {
				return "", false
			}
			if viz.Truthy(tget(x, 2)) {
				return a + " нет", true
			}
			return a + " есть", true
		}
		x, ok := w.cond(tget(t, 1))
		if !ok {
			return "", false
		}
		return "не (" + x + ")", true
	case "cmp":
		a, ok1 := w.value(tget(t, 2), "", false)
		b, ok2 := w.value(tget(t, 3), "", false)
		if !ok1 || !ok2 {
			return "", false
		}
		op := viz.PyStr(tget(t, 1))
		eq := op == "<>" || op == "="
		switch {
		case b == "пустая дата" && eq:
			if op == "<>" {
				return a + " заполнена", true
			}
			return a + " не заполнена", true
		case b == "неопределено" && eq:
			if op == "<>" {
				return a + " задан", true
			}
			return a + " не задан", true
		case b == "пустое значение" && eq:
			if op == "<>" {
				return a + " заполнено", true
			}
			return a + " не заполнено", true
		case reFlNum.FullMatch(b) != nil:
			// с числом – «больше», а не «позже»
			if o, ok := flNumOps[op]; ok {
				op = o
			}
			return a + " " + op + " " + b, true
		}
		if o, ok := flOps[op]; ok {
			op = o
		}
		return a + " " + op + " " + b, true
	case "isnull":
		a, ok := w.value(tget(t, 1), "", false)
		if !ok {
			return "", false
		}
		if viz.Truthy(tget(t, 2)) {
			return a + " есть", true
		}
		return a + " нет", true
	case "in":
		items, ok := tupOf(tget(t, 2))
		if !ok {
			return "", false
		}
		a, aok := w.value(tget(t, 1), "", false)
		vals := make([]string, 0, len(items))
		all := true
		for _, x := range items {
			s, ok := w.value(x, "", false)
			all = all && ok
			vals = append(vals, s)
		}
		if !aok || len(vals) == 0 || !all {
			return "", false
		}
		neg := ""
		if len(t) > 3 && viz.Truthy(t[3]) {
			neg = "не "
		}
		return a + " " + neg + "– " + strings.Join(vals, " или "), true
	}
	return "", false
}

func (w *flWords) reason(e any) (string, bool) {
	t, ok := tupOf(e)
	if !ok {
		return "", false
	}
	switch head(t) {
	case "par":
		p := viz.PyStr(tget(t, 1))
		k, _ := w.param(p, p)
		return "включено «" + source.Humanize(k) + "»", true
	case "not":
		if x, ok := tupOf(tget(t, 1)); ok && head(x) == "par" {
			p := viz.PyStr(tget(x, 1))
			k, _ := w.param(p, p)
			return "выключено «" + source.Humanize(k) + "»", true
		}
	case "or":
		for _, x := range t[1:] {
			if w.truth(x) == triTrue {
				return w.reason(x)
			}
		}
	case "and":
		var parts []string
		for _, x := range t[1:] {
			s, ok := w.reason(x)
			if !ok {
				return "", false
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " и "), true
	}
	return "", false
}

// whens – e[2] ВЫБОР: пары (условие, значение).
func whens(e base.Tuple) [][2]any {
	ws, _ := tupOf(tget(e, 2))
	out := make([][2]any, len(ws))
	for i, x := range ws {
		p, _ := tupOf(x)
		if len(p) != 2 {
			py.Throw("ValueError", "not enough values to unpack (expected 2, got "+itoa(len(p))+")")
		}
		out[i] = [2]any{p[0], p[1]}
	}
	return out
}

func (w *flWords) caseWords(e base.Tuple) (string, bool) {
	var out []string
	for _, cv := range whens(e) {
		t := w.truth(cv[0])
		if t == triFalse {
			continue
		}
		val, vok := w.value(cv[1], w.own, false)
		if t == triTrue {
			why, wok := w.reason(cv[0])
			if !vok {
				return "", false
			}
			if len(out) > 0 {
				return strings.Join(append(out, "иначе – "+val), "; "), true
			}
			s := "– " + val
			if wok && why != "" {
				s += ": " + why
			}
			return s, true
		}
		c, cok := w.cond(w.prune(cv[0]))
		if !cok || !vok {
			return "", false
		}
		out = append(out, c+" – "+val)
	}
	if els := tget(e, 3); els != nil {
		val, ok := w.value(els, w.own, false)
		if !ok {
			return "", false
		}
		out = append(out, "иначе – "+val)
	}
	s := strings.Join(out, "; ")
	return s, s != ""
}

// flPick – узел главного пути: путь «Т.Поле» и узел.
type flPick struct {
	key  string
	node any
}

// flCaseNodes – provenance._case_nodes: ВЫБОР в выражении – по порядку обхода (сначала сам, затем вложенные).
func flCaseNodes(e any, out []base.Tuple) []base.Tuple {
	t, ok := tupOf(e)
	if !ok {
		return out
	}
	if len(t) > 0 && t[0] == "case" {
		out = append(out, t)
	}
	for _, x := range t {
		if _, ok := tupOf(x); ok {
			out = flCaseNodes(x, out)
		}
	}
	return out
}

// flHits – ВЫБОР выражения узла (по его первому элементу – как id в Python) → сколько строк ушло в каждую ветвь.
type flHits map[*any][]any

func (h flHits) of(x base.Tuple) []any {
	if len(x) == 0 {
		return nil
	}
	return h[&x[0]]
}

// flHitsOf – _hits_of: e – выражение узла кортежами (id – его узлов).
func flHitsOf(node, e any) flHits {
	out := flHits{}
	cs := flCaseNodes(e, nil)
	hs := viz.Items(vOrList(viz.Get(node, "hits")))
	for i := 0; i < len(cs) && i < len(hs); i++ {
		if viz.Truthy(hs[i]) {
			out[&cs[i][0]] = viz.Items(hs[i])
		}
	}
	return out
}

// flMain – _main: следующий узел главного пути (ok=false – None); byRows=false – ветки только по параметрам.
func flMain(node any, byRows bool) (flPick, bool) {
	e := tup(viz.Get(node, "expr"))
	hits := flHits{}
	if byRows {
		hits = flHitsOf(node, e)
	}
	deps := orD(viz.Get(node, "from"))
	var pick func(x any, prefer string) (flPick, bool)
	best := func(vals []any, prefer string) (flPick, bool) {
		var got []flPick
		for _, v := range vals {
			if g, ok := pick(v, prefer); ok {
				got = append(got, g)
			}
		}
		for _, g := range got {
			parts := strings.Split(g.key, ".")
			if py.Lower(parts[len(parts)-1]) == py.Lower(prefer) {
				return g, true
			}
		}
		if len(got) > 0 {
			return got[0], true
		}
		return flPick{}, false
	}
	pick = func(x any, prefer string) (flPick, bool) {
		t, ok := tupOf(x)
		if !ok {
			return flPick{}, false
		}
		switch head(t) {
		case "path":
			key := strings.Join(tstrs(tget(t, 1)), ".")
			for _, k := range viz.Items(deps) {
				if viz.PyStr(k) == key {
					return flPick{key, viz.Get(deps, key)}, true
				}
			}
			return flPick{}, false
		case "cast":
			return pick(tget(t, 1), prefer)
		case "agg":
			if a := tget(t, 3); a != nil {
				return pick(a, prefer)
			}
		case "fn":
			fn := py.Lower(viz.PyStr(tget(t, 1)))
			if args, _ := tupOf(tget(t, 2)); (fn == "естьnull" || fn == "isnull") && len(args) > 0 {
				first, ok := pick(args[0], prefer)
				if ok && viz.PyEq(viz.Get(first.node, "rows"), int64(0)) && len(args) > 1 {
					if second, ok2 := pick(args[1], prefer); ok2 {
						return second, true
					}
					return first, true
				}
				return first, ok
			}
		case "case":
			ws, _ := tupOf(tget(t, 2))
			if h := hits.of(t); len(h) > 0 && len(h) == len(ws)+2 {
				// строки запроса: ветки, куда они ушли (ИНАЧЕ – предпоследнее)
				var vals []any
				for i, cv := range whens(t) {
					if viz.Truthy(h[i]) {
						vals = append(vals, cv[1])
					}
				}
				if els := tget(t, 3); els != nil && viz.Truthy(h[len(h)-2]) {
					vals = append(vals, els)
				}
				return best(vals, prefer)
			}
			// ветки, которые на значениях параметров выполняются (как в словах _Words.case)
			w := newFlWords(node, viz.PyStr(vOrStr(viz.Get(node, "col"))), nil)
			var vals []any
			broke := false
			for _, cv := range whens(t) {
				tr := w.truth(cv[0])
				if tr == triFalse {
					continue
				}
				vals = append(vals, cv[1])
				if tr == triTrue {
					broke = true
					break
				}
			}
			if !broke {
				if els := tget(t, 3); els != nil {
					vals = append(vals, els)
				}
			}
			return best(vals, prefer)
		}
		return flPick{}, false
	}
	col := viz.Get(node, "col")
	prefer := ""
	if col != nil {
		prefer = viz.PyStr(col)
	}
	return pick(e, prefer)
}

// flFallback – _fallback: путь ушёл в таблицу базы по полю key через ЕСТЬNULL(поле, &Параметр), и значения колонки
// на этих данных – все равны значению параметра: строки соединения, видимо, не было – «, нет – <параметр словами>».
func flFallback(node any, key string, titles *dcsfield.Titles) string {
	w := newFlWords(node, viz.PyStr(vOrStr(viz.Get(node, "col"))), titles)
	var vals []any
	for _, v := range viz.Items(vOrList(viz.Get(node, "values"))) {
		if v != nil {
			vals = append(vals, v)
		}
	}
	var walk func(e any) (string, bool)
	walk = func(e any) (string, bool) {
		t, ok := tupOf(e)
		if !ok {
			return "", false
		}
		if len(t) > 0 && t[0] == "fn" {
			fn := py.Lower(viz.PyStr(tget(t, 1)))
			args, _ := tupOf(tget(t, 2))
			if (fn == "естьnull" || fn == "isnull") && len(args) > 1 {
				a0, ok0 := tupOf(args[0])
				a1, ok1 := tupOf(args[1])
				if ok0 && len(a0) > 0 && a0[0] == "path" && strings.Join(tstrs(tget(a0, 1)), ".") == key &&
					ok1 && len(a1) > 0 && a1[0] == "par" {
					pn := viz.PyStr(tget(a1, 1))
					_, par := w.param(pn, "")
					same := len(vals) > 0 && par != nil
					for _, v := range vals {
						same = same && viz.PyEq(v, par)
					}
					if same {
						return ", нет – " + w.par(pn), true
					}
					return "", true
				}
			}
		}
		for _, x := range t {
			if r, ok := walk(x); ok {
				return r, true
			}
		}
		return "", false
	}
	r, _ := walk(tup(viz.Get(node, "expr")))
	return r
}

// vOrStr – v or "".
func vOrStr(v any) any {
	if !viz.Truthy(v) {
		return ""
	}
	return v
}

// flDecisive – _decisive: параметр-флаг, который решил условие ветки ВЫБОР → имя в нижнем регистре, значение.
func flDecisive(w *flWords, c any) (string, bool, bool) {
	t, ok := tupOf(c)
	if !ok {
		return "", false, false
	}
	switch head(t) {
	case "par":
		if w.truth(t) == triTrue {
			return py.Lower(viz.PyStr(tget(t, 1))), true, true
		}
	case "not":
		if x, ok := tupOf(tget(t, 1)); ok && head(x) == "par" && w.truth(t) == triTrue {
			return py.Lower(viz.PyStr(tget(x, 1))), false, true
		}
	case "or":
		for _, x := range t[1:] {
			if w.truth(x) != triTrue {
				continue
			}
			if n, on, ok := flDecisive(w, x); ok {
				return n, on, true
			}
		}
	}
	return "", false, false
}

// flSetting – setting(параметр, узел): флаг-параметр запроса как настройка пользователя ({title, value, form}) | nil.
type flSetting func(par string, node any) viz.D

// flObjs – _objs: объекты, о которых строка, – значками узлов.
func flObjs(d viz.D, obj any) viz.D {
	if viz.Truthy(obj) {
		d.Set("objs", []any{obj})
	}
	return d
}

func flCol(n any) string { return viz.PyStr(mustGet(n, "col")) }

// flFork – _fork: ВЫБОР, ветку которого решил флаг-параметр, → развилка «Логики» | nil.
func flFork(n any, w *flWords, e base.Tuple, titles *dcsfield.Titles, obj any, setting flSetting) viz.D {
	for _, cv := range whens(e) {
		t := w.truth(cv[0])
		if t == triFalse {
			continue
		}
		if t != triTrue {
			return nil
		}
		name, on, dok := flDecisive(w, cv[0])
		val, vok := w.value(cv[1], w.own, false)
		if !dok || !vok {
			return nil
		}
		orig, _ := w.param(name, name)
		flipped := vd()
		p := orD(viz.Get(n, "params"))
		for _, k := range viz.Items(p) {
			ks := viz.PyStr(k)
			x := viz.Get(p, ks)
			if py.Lower(ks) == name {
				if on {
					x = "Ложь"
				} else {
					x = "Истина"
				}
			}
			flipped.Set(ks, x)
		}
		alt := flChain(with(n, "params", flipped, "values", nil, "hits", nil), titles, obj, setting, false)
		note := flShown(viz.Get(n, "values"), viz.Get(n, "rows"))
		td := vd("text", flTitle(flCol(n))+" – "+val)
		if note != "" {
			td.Set("note", note)
		}
		taken := []any{flObjs(td, obj)}
		var got viz.D
		if setting != nil {
			got = setting(orig, n)
		}
		text := source.Humanize(orig)
		if got != nil {
			if v := viz.Get(got, "value"); viz.Truthy(v) {
				text = "«" + viz.PyStr(mustGet(got, "title")) + "» – «" + viz.PyStr(mustGet(got, "value")) + "»"
			} else {
				text = "«" + viz.PyStr(mustGet(got, "title")) + "»"
			}
		}
		formOn := got != nil && viz.Truthy(viz.Get(got, "form"))
		var objs []any
		if formOn {
			ch := viz.Items(vOrList(viz.Get(got, "choices")))
			hint := "Форма «" + viz.PyStr(mustGet(got, "form")) + "»"
			if viz.Truthy(obj) {
				hint += " обработки «" + viz.PyStr(mustGet(obj, "title")) + "»"
			}
			hint += ": в ней пользователь выбирает «" + viz.PyStr(mustGet(got, "title")) + "»"
			if len(ch) > 1 {
				var cs []string
				for _, c := range ch {
					cs = append(cs, "«"+viz.PyStr(c)+"»")
				}
				hint += " – " + strings.Join(cs, " или ")
			}
			if v := viz.Get(got, "value"); viz.Truthy(v) {
				hint += "; сейчас – «" + viz.PyStr(v) + "»"
			}
			objs = append(objs, vd("kind", "form", "title", mustGet(got, "form"), "hint", hint))
		}
		if viz.Truthy(obj) {
			objs = append(objs, obj)
		}
		res := "нет"
		if on {
			res = "да"
		}
		out := vd("kind", "fork", "text", text, "result", res)
		if formOn {
			out.Set("fact", "настройка обработки в форме «"+viz.PyStr(mustGet(got, "form"))+"»")
		}
		if on {
			out.Set("yes", taken)
			out.Set("no", alt)
		} else {
			out.Set("yes", alt)
			out.Set("no", taken)
		}
		if len(objs) > 0 {
			out.Set("objs", objs)
		}
		return out
	}
	return nil
}

// flCountRows – _count: «N строк | строка | строки».
func flCountRows(n int64) string {
	s := strconv.FormatInt(n, 10) + " строк"
	m10, m100 := pyMod(n, 10), pyMod(n, 100)
	switch {
	case m10 == 1 && m100 != 11:
		s += "а"
	case 2 <= m10 && m10 <= 4 && !(12 <= m100 && m100 <= 14):
		s += "и"
	}
	return s
}

// pyMod – a % b Python (знак – у делителя).
func pyMod(a, b int64) int64 {
	m := a % b
	if m != 0 && (m < 0) != (b < 0) {
		m += b
	}
	return m
}

func intVal(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case bool:
		if x {
			return 1
		}
	case float64:
		return int64(x)
	}
	return 0
}

// flCaseForks – _case_forks: ВЫБОР, который не решил флаг, → цепочка развилок по ветвям; значение ветви – тоже ВЫБОР
// (вложенный в ИНАЧЕ) – своей цепочкой развилок | nil.
func flCaseForks(n any, w *flWords, e base.Tuple, obj any) viz.D {
	hitsOf := flHitsOf(n, e)
	title := flTitle(flCol(n))
	var chain func(x base.Tuple) viz.D
	valLine := func(v any) viz.D {
		if vt, ok := tupOf(v); ok && len(vt) > 0 && vt[0] == "case" {
			if got := chain(vt); got != nil && got.Len() > 0 {
				return got
			}
		}
		x, ok := w.value(v, w.own, true)
		if !ok {
			return flObjs(vd("text", title+" –", "code", querylin.Text(v, nil)), obj)
		}
		if w.same(v) {
			x = "без изменений"
		}
		return flObjs(vd("text", title+" – "+x), obj)
	}
	type when struct {
		i    int
		c, v any
	}
	chain = func(x base.Tuple) viz.D {
		hits := hitsOf.of(x)
		all := whens(x)
		var ws []when
		for i, cv := range all {
			if w.truth(cv[0]) != triFalse {
				ws = append(ws, when{i, cv[0], cv[1]})
			}
		}
		for _, y := range ws {
			if w.truth(y.c) == triTrue {
				return nil
			}
		}
		var rest []any
		if els := tget(x, 3); els != nil {
			rest = []any{valLine(els)}
		} else {
			rest = []any{flObjs(vd("text", title+" – пусто (NULL)"), obj)}
		}
		for k := len(ws) - 1; k >= 0; k-- {
			y := ws[k]
			words, ok := w.cond(w.prune(y.c))
			if !ok {
				return nil
			}
			fork := flObjs(vd("kind", "fork", "text", words, "yes", []any{valLine(y.v)}, "no", rest), obj)
			if len(hits) > 0 && len(hits) == len(all)+2 {
				yes, unk := intVal(hits[y.i]), intVal(hits[len(hits)-1])
				no := int64(0)
				for _, h := range hits[y.i+1 : len(hits)-1] {
					no += intVal(h)
				}
				res := "?"
				switch {
				case unk != 0 || yes != 0 && no != 0:
				case yes != 0:
					res = "да"
				case no != 0:
					res = "нет"
				}
				fork.Set("result", res)
				if yes != 0 && no != 0 && unk == 0 {
					fork.Set("fact", "на этих данных: да – "+flCountRows(yes)+", нет – "+flCountRows(no))
				}
			} else {
				fork.Set("result", "?")
			}
			rest = []any{fork}
		}
		if len(rest) > 0 && viz.PyEq(viz.Get(rest[0], "kind"), "fork") {
			return rest[0].(viz.D)
		}
		return nil
	}
	return chain(e)
}

// flChain – _chain: путь колонки от узла node – строками по порядку исполнения.
func flChain(node any, titles *dcsfield.Titles, obj any, setting flSetting, byRows bool) []any {
	out := []any{}
	var chain []any
	key := "" // поле, по которому путь ушёл из последнего узла
	hasExpr := func(n any) bool {
		for _, k := range viz.Items(n) {
			if viz.PyStr(k) == "expr" {
				return true
			}
		}
		return false
	}
	for viz.Truthy(node) && hasExpr(node) && len(chain) < 12 {
		chain = append(chain, node)
		if nxt, ok := flMain(node, byRows); ok {
			key, node = nxt.key, nxt.node
		} else {
			key, node = "", nil
		}
	}
	var leaf any
	if viz.Truthy(node) && !hasExpr(node) {
		leaf = node
	}
	// откуда значение сначала: таблица базы, таблица, которую собрал код, – или не прочесть
	var first any
	if len(chain) > 0 {
		first = chain[len(chain)-1]
	}
	switch {
	case leaf != nil && viz.Truthy(viz.Get(leaf, "kind")):
		kind, name := viz.PyStr(mustGet(leaf, "kind")), viz.PyStr(mustGet(leaf, "name"))
		if titles == nil { // titles=None: titles.table – AttributeError, как у Python
			py.Throw("AttributeError", "'NoneType' object has no attribute 'table'")
		}
		t := titles.Table(kind, name)
		lid := kind + "." + name
		var fp []string
		for _, x := range viz.Items(vOrList(viz.Get(leaf, "field"))) {
			fp = append(fp, viz.PyStr(x))
		}
		gen := flGen[kind]
		tail := ""
		if key != "" {
			tail = flFallback(first, key, titles)
		}
		fld := titles.Field(kind, name, fp)
		// поле таблицы называется так же, как колонка («Склад» – «Склад» регистра ...) – «из регистра ...»
		what := fld + " " + gen
		if fld == flTitle(flCol(first)) && gen != "" {
			what = "из " + gen
		}
		d := vd("text", strings.ReplaceAll(flTitle(flCol(first))+" – "+what+" «"+t+"»", "  ", " ")+tail)
		if viz.Truthy(viz.Get(first, "values")) {
			var note any
			if s := flShown(viz.Get(first, "values"), viz.Get(first, "rows")); s != "" {
				note = s
			}
			d.Set("note", note)
		}
		d.Set("from", lid)
		d.Set("from_title", t)
		d.Set("from_kind", kind)
		if s, ok := flSub[kind]; ok {
			d.Set("from_sub", s)
		}
		ok := "catalog"
		if strings.HasSuffix(kind, "Register") {
			ok = "register"
		} else if kind == "Document" {
			ok = "document"
		}
		sub, has := flSub[kind]
		if !has {
			sub = "Таблица"
		}
		d.Set("objs", []any{vd("id", lid, "kind", ok, "title", t,
			"hint", sub+" «"+t+"» – таблица базы, из которой запрос берёт "+flTitle(flCol(first)))})
		out = append(out, d)
	case leaf != nil && viz.Truthy(viz.Get(leaf, "code")):
		out = append(out, flObjs(vd("text", flTitle(flCol(first))+" – из таблицы, которую собрал код"), obj))
	case viz.Truthy(first) && (node != nil || flHead(tup(viz.Get(first, "expr"))) == "path"):
		// откуда – словами не прочесть: выражение колонки кодом (страница показывает его по щелчку)
		d := vd("text", flTitle(flCol(first))+" –")
		if ex := viz.Get(first, "expr"); viz.Truthy(ex) {
			d.Set("code", flRawText(ex))
		}
		out = append(out, flObjs(d, obj))
	}
	// иначе значение даёт сам последний запрос (параметр, постоянное) – его строка ниже
	for i := 0; i < len(chain); i++ {
		n := chain[len(chain)-1-i]
		e := tup(viz.Get(n, "expr"))
		et, isT := tupOf(e)
		k := ""
		if isT {
			k = head(et)
		}
		note := flShown(viz.Get(n, "values"), viz.Get(n, "rows"))
		withNote := func(d viz.D) viz.D {
			if note != "" {
				d.Set("note", note)
			}
			return d
		}
		if i == 0 && leaf != nil && (k == "path" || k == "cast") || k == "path" {
			continue
		}
		if k == "fn" {
			if fn := py.Lower(viz.PyStr(tget(et, 1))); fn == "естьnull" || fn == "isnull" {
				continue // ЕСТЬNULL(колонка, ...) – значение колонки
			}
		}
		w := newFlWords(n, flCol(n), titles)
		if k == "agg" {
			if fn := py.Lower(viz.PyStr(tget(et, 1))); fn == "минимум" || fn == "min" || fn == "максимум" || fn == "max" {
				least := fn == "минимум" || fn == "min"
				dated := true
				for _, v := range viz.Items(vOrList(viz.Get(n, "values"))) {
					if reFlDated.FullMatch(viz.PyStr(vOrStr(v))) == nil && !inStrs(v, flEmpty) {
						dated = false
						break
					}
				}
				what := "наибольшая"
				switch {
				case dated && least:
					what = "самая ранняя"
				case dated:
					what = "самая поздняя"
				case least:
					what = "наименьшая"
				}
				var by []string
				for _, g := range viz.Items(vOrList(viz.Get(n, "group"))) {
					parts := strings.Split(viz.PyStr(g), ".")
					by = append(by, flTitle(parts[len(parts)-1]))
				}
				text := flTitle(flCol(n)) + " – " + what + " из строк"
				if len(by) > 0 {
					text += " с одинаковыми " + strings.Join(by, ", ")
				}
				out = append(out, flObjs(withNote(vd("text", text)), obj))
				continue
			}
		}
		if k == "case" {
			fork := flFork(n, w, et, titles, obj, setting)
			if fork == nil {
				fork = flCaseForks(n, w, et, obj)
			}
			if fork != nil {
				if note != "" && !viz.Truthy(viz.Get(fork, "fact")) && !fork.Has("note") {
					fork.Set("note", note)
				}
				out = append(out, fork)
				continue
			}
			if said, ok := w.caseWords(et); ok {
				sep := ": "
				if strings.HasPrefix(said, "– ") {
					sep = " "
				}
				out = append(out, flObjs(withNote(vd("text", flTitle(flCol(n))+sep+said)), obj))
			} else {
				out = append(out, flObjs(withNote(vd("text", flTitle(flCol(n))+" –", "code", querylin.Text(et, nil))), obj))
			}
			continue
		}
		out = append(out, flObjs(withNote(vd("text", flTitle(flCol(n))+" –", "code", querylin.Text(e, nil))), obj))
	}
	return out
}

// flRawText – querylin.text(first["expr"]): выражение узла журнала – списки JSON, не кортежи, и Python печатает его
// как str(список) (PYBUGS: код невыразимого словами – repr списка).
func flRawText(e any) string {
	if t, ok := e.(base.Tuple); ok {
		return querylin.Text(t, nil)
	}
	return canon.PyStr(viz.ToObj(e))
}

// flHead – tup(e)[0]: не кортеж – TypeError.
func flHead(e any) string {
	t, ok := tupOf(e)
	if !ok {
		if e == nil {
			py.Throw("TypeError", "'NoneType' object is not subscriptable")
		}
		py.Throw("TypeError", "'"+canonType(e)+"' object is not subscriptable")
	}
	return head(t)
}

func canonType(v any) string {
	switch v.(type) {
	case string:
		return "str"
	case int64:
		return "int"
	case float64:
		return "float"
	case bool:
		return "bool"
	case canon.Obj, viz.D:
		return "dict"
	}
	return "object"
}

// flowLines – lines: запись журнала cols (присваивание колонке таблицы формы) → строки «Логики» по порядку исполнения.
func flowLines(cell any, colTitle string, titles *dcsfield.Titles, obj any, setting flSetting) []any {
	rhs := orD(viz.Get(cell, "rhs"))
	v, rcol := viz.PyStr(vOrStr(viz.Get(rhs, "var"))), viz.PyStr(vOrStr(viz.Get(rhs, "col")))
	// «СтрокаИзделия» – «изделия»: строка таблицы называется по тому, что в ней
	owner := reFlRow.Sub("", v, 1)
	whose := ""
	if owner != "" && owner != v {
		whose = py.Lower(source.Humanize(owner))
	}
	out := flChain(viz.Get(cell, "src"), titles, obj, setting, true)
	said := "колонка " + flTitle(rcol)
	if whose != "" {
		said = flTitle(rcol) + " " + whose
	}
	return append(out, flObjs(vd("text", "«"+colTitle+"» строки – "+said), obj))
}

// vOrList – v or [].
func vOrList(v any) any {
	if !viz.Truthy(v) {
		return []any{}
	}
	return v
}
