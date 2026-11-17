// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/records.py
//
// Записи регистров «Провести» для 1Yes.Flow – блок «Движения» диаграммы проведения: кто пишет регистр (механизм
// проведения), когда, на что запись, откуда значения полей, что из профиля они читают, кто пишет регистр не при
// проведении. Из итога ядра (movements) и кода конфигурации; имён конфигурации здесь нет – только механизмы платформы.
package viz

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	// окончания имён модулей по стандартам 1С – в названии механизма не нужны
	reRecSuffix = pyre.MustCompile(`(?:\s*\([^)]*\)|\s+(?:сервер|клиент|клиент сервер|вызов сервера|повт исп|повторное `+
		`использование|переопределяемый|глобальный|полные права))+$`, pyre.I)
	reRecSyn     = pyre.MustCompile(`<Synonym>\s*<v8:item>\s*<v8:lang>ru</v8:lang>\s*<v8:content>([^<]+)</v8:content>`, 0)
	reRecNum     = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	reRecComment = pyre.MustCompile(`//.*$`, 0)
	reRecIf      = pyre.MustCompile(`^\s*(?:ИначеЕсли|Если|ElsIf|If)\s+`, pyre.I)
	reRecThen    = pyre.MustCompile(`\s+(?:Тогда|Then)\s*$`, pyre.I)
	reTypeLit    = pyre.MustCompile(`Тип\(\s*"([^"]+)"\s*\)`, pyre.I)
	reRecMod     = pyre.MustCompile(`(?:^|/)(?P<dir>[A-Za-z]+)/(?P<name>[^/]+)/(?:Forms/[^/]+/)?Ext/(?:Form/)?(?P<file>\w+)\.bsl$`, 0)
	reRecProc    = pyre.MustCompile(`\s*(?:Процедура|Функция|Procedure|Function)\s+([\wЁё]+)`, pyre.I)

	recKind  = map[string]string{"AccumulationRegister": "acc", "InformationRegister": "info", "AccountingRegister": "acc", "CalculationRegister": "acc"}
	recEmpty = map[string]bool{"Неопределено": true, "NULL": true, "ПустаяСсылка": true, "пустая ссылка": true, "": true}
	recCmp   = map[string]string{"=": "=", "<>": "≠", "<": "<", ">": ">", "<=": "≤", ">=": "≥"}
	recSwap  = map[string]string{"<": ">", ">": "<", "<=": ">=", ">=": "<="}
	recUnit  = map[string]string{"секунда": "секунды", "минута": "минуты", "час": "часа", "день": "дня", "неделя": "недели",
		"декада": "декады", "месяц": "месяца", "квартал": "квартала", "полугодие": "полугодия", "год": "года"}
	recSign = map[string]string{"+": "+", "-": "−", "−": "−", "*": "×", "/": "÷"}
	recAgg  = map[string]string{"сумма": "сумма", "sum": "сумма", "максимум": "наибольшее", "max": "наибольшее",
		"минимум": "наименьшее", "min": "наименьшее", "количество": "число", "count": "число", "среднее": "среднее",
		"avg": "среднее"}
	recFile = map[string]string{"Module": "", "ObjectModule": "МодульОбъекта", "ManagerModule": "МодульМенеджера",
		"RecordSetModule": "МодульНабораЗаписей"}
	recColl = map[string]string{"AccumulationRegister": "РегистрыНакопления", "InformationRegister": "РегистрыСведений",
		"AccountingRegister": "РегистрыБухгалтерии", "CalculationRegister": "РегистрыРасчета"}
)

// enRu – _EN_RU: английский тип → русский.
func enRu(t string) string {
	for ru, en := range source.RuTypes.All() {
		if en == t {
			return ru
		}
	}
	return t
}

// dirType – _DIR_TYPE: папка выгрузки → тип ("" – нет).
func dirType(dir string) string {
	for t, d := range source.TypeDirs.All() {
		if d == dir {
			return t
		}
	}
	return ""
}

func ruType(t string) string {
	if v, ok := source.RuTypes.Get(t); ok {
		return v
	}
	return t
}

// Titles – названия условий и источников записей (_titles, titles_for): реквизит, «ТЧ», «ТЧ.Колонка» → синоним,
// таблица базы («Вид.Имя») – отдельным ключом; ET – синонимы значений перечислений (ENUM_TITLE).
type Titles struct {
	d  *py.Dict[string, string]
	ET EnumTitle
}

func tabKey(k string) string { return "\x00tab\x00" + k }

// get – titles.get(k, dflt): ключ – строка, иначе его в словаре нет.
func (t *Titles) get(k any, dflt string) string {
	if s, ok := k.(string); ok {
		if v, ok := t.d.Get(s); ok {
			return v
		}
	}
	return dflt
}

// humanizeAny – humanize(x or ""): значение JSON строкой.
func humanizeAny(v any) string { return source.Humanize(strOr(v)) }

func lastPart(s, sep string) string {
	i := strings.LastIndex(s, sep)
	return s[i+len(sep):]
}

// RecordsBuild – build: movements ядра → записи регистров для диаграммы и механизмы. m – метаданные документа (nil –
// не прочитаны), info – поля условий (имя → название, вид, id), reader(where, line, src) – разбор модуля места или nil.
func RecordsBuild(movements any, repo *source.Repo, m *meta.Meta, info *py.Dict[string, Name],
	reader func(where string, line, src any) *Reader, root string, et EnumTitle) ([]any, []any) {
	mvs := jlist(orList(movements))
	var stacks [][]any
	for _, mv := range mvs {
		if by := jget(mv, "by"); truthy(by) {
			stacks = append(stacks, jlist(by))
		}
	}
	var common map[string]bool
	for i, s := range stacks {
		mods := map[string]bool{}
		for _, f := range s {
			mods[pyStr(jlist(f)[0])] = true
		}
		if i == 0 {
			common = mods
			continue
		}
		for k := range common {
			if !mods[k] {
				delete(common, k)
			}
		}
	}
	head, rest, _ := strings.Cut(root, ".")
	if !strings.Contains(root, ".") {
		rest = root
	}
	own := enRu(head) + "." + rest + "."
	titles := TitlesFor(m, mvs, repo, et)
	var out []any
	mechs := py.NewDict[string, D]()
	for _, mv := range mvs {
		full := strOr(jget(mv, "register"))
		k, _, _ := strings.Cut(full, ".")
		kind, ok := recKind[k]
		if !ok {
			kind = "acc"
		}
		r := newD("register", full, "written", jget(mv, "written"), "rows", jget(mv, "rows"))
		for _, k := range []string{"partial", "maybe"} {
			if truthy(jget(mv, k)) {
				r.Set(k, true)
			}
		}
		r.Set("kind", kind)
		by := jget(mv, "by")
		if !truthy(by) {
			by = []any{}
		}
		if mod := mechOf(jlist(by), common, own); mod != "" {
			mid := "mech:" + mod
			if !mechs.Has(mid) {
				mechs.Set(mid, newD("id", mid, "title", moduleTitle(repo, mod), "module", mod, "regs", []any{}))
			}
			mc, _ := mechs.Get(mid)
			mc.Set("regs", append(jlist(must(mc, "regs")), full))
			r.Set("mech", mid)
		}
		if move := recMove(mv); move != "" {
			r.Set("move", move)
		}
		per, fields, hasFields := recPer(jlist(orList(jget(mv, "parts"))), titles)
		if len(per) > 0 {
			r.Set("per", per)
		}
		if hasFields {
			r.Set("fields", fields)
		}
		when := emptyWhen(mv, titles)
		path := recWhen(mv, info, reader, et)
		if when != nil && path != nil && truthy(jget(path, "expr")) && truthy(jget(path, "holds")) {
			items := andItems([]any{must(path, "expr"), must(when, "expr")})
			var e any = newD("op", "and", "items", items)
			if len(items) == 1 {
				e = items[0]
			}
			when = withKV(when, "expr", e, "miss", must(when, "expr"))
		}
		if when == nil {
			when = path
		}
		if when != nil {
			r.Set("when", when)
		} else if truthy(jget(mv, "written")) {
			r.Set("always", true) // условий над данными документа на пути к регистру нет
		}
		if w, ok := jget(mv, "written").(bool); ok && !w && !truthy(jget(mv, "by")) && !truthy(jget(mv, "when")) &&
			!truthy(jget(mv, "assumed")) {
			r.Set("np", recWriters(repo, full))
		}
		out = append(out, r)
	}
	return out, dList(mechs.Values())
}

// RecordReads – reads_of: какие значения документа читает запись регистра и где: [[id узла, место]]; части условий и
// источники полей, которые читают значение, получают его id (pid).
func RecordReads(rec D, prof []any, info *py.Dict[string, Name]) []any {
	by := py.NewDict[string, any]()
	node := py.NewDict[string, any]()
	for _, r := range prof {
		if nm, ok := must(r, "name").(string); ok {
			by.SetDefault(nm, must(r, "id"))
		} else {
			must(r, "id")
		}
	}
	if info != nil {
		for nm, v := range info.All() {
			if (v.Kind == "attribute" || v.Kind == "tabular" || v.Kind == "option") && v.ID != "" {
				node.SetDefault(nm, v.ID)
			}
		}
	}
	lookup := func(d *py.Dict[string, any], n any) (any, bool) {
		if s, ok := n.(string); ok {
			return d.Get(s)
		}
		return nil, false
	}
	idOf := func(col bool, names ...any) any {
		for _, n := range names {
			if v, ok := lookup(by, n); ok {
				if truthy(v) {
					return v
				}
				break
			}
		}
		ns := names
		if col {
			ns = names[1:]
		}
		for _, n := range ns {
			if v, ok := lookup(node, n); ok {
				return v
			}
		}
		return nil
	}
	got := []any{}
	add := func(pid any, field string) {
		if truthy(pid) && !inEq([]any{pid, field}, got) && !(field != "*" && inEq([]any{pid, "*"}, got)) {
			got = append(got, []any{pid, field})
		}
	}
	var walk func(o any, field string)
	walk = func(o any, field string) {
		if xs, ok := o.([]any); ok {
			for _, x := range xs {
				walk(x, field)
			}
			return
		}
		if !isDict(o) {
			return
		}
		k := jget(o, "k")
		var pid any
		switch {
		case isStr(k, "attr"):
			var ns []any
			for _, n := range []any{jget(o, "name"), jget(o, "n")} {
				if truthy(n) {
					ns = append(ns, n)
				}
			}
			pid = idOf(false, ns...)
		case isStr(k, "col"):
			pid = idOf(true, pyStr(jget(o, "ts"))+"."+pyStr(jget(o, "name")), jget(o, "ts"))
		case isStr(k, "row"):
			n := pyStr(jget(o, "n"))
			first, _, _ := strings.Cut(strOr(jget(o, "n")), ".")
			pid = idOf(true, n, first)
		case isStr(k, "opt"):
			pid = idOf(false, jget(o, "n"))
		case isStr(k, "base") && truthy(jget(o, "path")):
			p := jlist(must(o, "path"))
			tail := "." + pyStr(at1(p, -1))
			for n, v := range by.All() {
				if strings.Count(n, ".") == 2 && strings.HasSuffix(n, tail) {
					pid = v
					break
				}
			}
		case isStr(k, "base") && truthy(jget(o, "tab")) && truthy(jget(o, "fld")):
			// поле таблицы базы – строка «Нет в базе» того же объекта и реквизита
			obj := py.Lower(lastPart(pyStr(must(o, "tab")), "."))
			fld := py.Lower(pyStr(must(o, "fld")))
			for n, v := range by.All() {
				if ps := strings.Split(n, "."); len(ps) == 3 && py.Lower(ps[1]) == obj && py.Lower(ps[2]) == fld {
					pid = v
					break
				}
			}
		}
		if truthy(pid) {
			add(pid, field)
			setKey(o, "pid", pid) // часть условия или источник поля – какую строку профиля читает
		}
		for _, key := range []string{"of", "then", "else", "cases", "if", "items"} {
			if pyIn(key, o) {
				walk(jget(o, key), field)
			}
		}
	}
	when := orDict(jget(rec, "when"))
	walk(jget(when, "expr"), "@when")
	walk(jget(when, "dep"), "@when")
	for _, n := range jlist(orList(jget(when, "n"))) {
		add(idOf(false, n), "@when")
	}
	for i, p := range jlist(orList(jget(rec, "per"))) {
		if truthy(jget(p, "ts")) {
			add(idOf(false, must(p, "ts")), "@per:"+itoa(i))
		}
		if truthy(jget(p, "if")) {
			walk(must(p, "if"), "@per:"+itoa(i))
		}
		for _, kv := range dictItems(orDict(jget(p, "fields"))) {
			walk(kv.V, kv.K)
		}
	}
	for _, kv := range dictItems(orDict(jget(rec, "fields"))) {
		walk(kv.V, kv.K)
	}
	for _, x := range jlist(orList(jget(rec, "missing"))) {
		add(jget(x, "id"), "*")
	}
	return got
}

// at1 – xs[i] Python для списка JSON.
func at1(xs []any, i int) any {
	if i < 0 {
		i += len(xs)
	}
	if i < 0 || i >= len(xs) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[i]
}

// CondAttrs – cond_attrs: реквизиты шапки, которые читают условия записи регистра, – имена по порядку.
func CondAttrs(rec any) []string {
	var out []string
	var walk func(o any, cond bool)
	walk = func(o any, cond bool) {
		if xs, ok := o.([]any); ok {
			for _, x := range xs {
				walk(x, cond)
			}
			return
		}
		if !isDict(o) {
			return
		}
		if n := jget(o, "n"); cond && isStr(jget(o, "k"), "attr") && truthy(n) && !pyIn(".", n) && !pyIn(pyStr(n), strs(out)) {
			out = append(out, pyStr(n))
		}
		if pyIn("items", o) {
			walk(jget(o, "items"), cond)
		}
		if isStr(jget(o, "k"), "case") {
			for _, c := range jlist(orList(jget(o, "cases"))) {
				walk(jget(c, "if"), true)
				walk(jget(c, "then"), false)
			}
			walk(jget(o, "else"), false)
		}
		if pyIn("of", o) {
			walk(jget(o, "of"), cond)
		}
	}
	when := orDict(jget(rec, "when"))
	walk(jget(when, "expr"), true)
	walk(jget(when, "dep"), true)
	for _, p := range jlist(orList(jget(rec, "per"))) {
		walk(jget(p, "if"), true)
		for _, kv := range dictItems(orDict(jget(p, "fields"))) {
			walk(kv.V, false)
		}
	}
	for _, kv := range dictItems(orDict(jget(rec, "fields"))) {
		walk(kv.V, false)
	}
	return out
}

// ---------- механизм ----------

// mechOf – _mech_of: стек записи [[модуль, процедура]] → модуль механизма | "" (свой код документа).
func mechOf(by []any, common map[string]bool, own string) string {
	for _, f := range by {
		pair := jlist(f)
		if len(pair) != 2 {
			py.Throw("ValueError", unpackMsg(len(pair), 2))
		}
		mod := pyStr(pair[0])
		if !common[mod] {
			if strings.HasPrefix(mod, own) || mod == "модуль формы" {
				return ""
			}
			return mod
		}
	}
	if len(by) > 0 {
		last := pyStr(jlist(by[len(by)-1])[0])
		if !strings.HasPrefix(last, own) && last != "модуль формы" {
			return last
		}
	}
	return ""
}

func unpackMsg(got, want int) string {
	if got > want {
		return "too many values to unpack (expected " + itoa(want) + ")"
	}
	return "not enough values to unpack (expected " + itoa(want) + ", got " + itoa(got) + ")"
}

// isOSError – исключение Python – OSError или его наследник.
func isOSError(typ string) bool {
	switch typ {
	case "OSError", "FileNotFoundError", "PermissionError", "IsADirectoryError", "NotADirectoryError",
		"FileExistsError", "TimeoutError", "ConnectionError", "BrokenPipeError", "InterruptedError":
		return true
	}
	return false
}

// readQuiet – repo.read(rel) с except (SourceError, OSError): текст или "" (нет файла или ошибка источника).
func readQuiet(repo *source.Repo, rel string) string {
	var text string
	var ok bool
	var err error
	if e := py.Catch(func() { text, ok, err = repo.Read(rel, "") }); e != nil {
		if e.Type == "SourceError" || isOSError(e.Type) {
			return ""
		}
		panic(e)
	}
	if err != nil {
		if t := py.TypeOf(err); t == "SourceError" || isOSError(t) {
			return ""
		}
		throwErr(err)
	}
	if !ok {
		return ""
	}
	return text
}

// moduleTitle – _module_title: модуль → название механизма.
func moduleTitle(repo *source.Repo, mod string) string {
	parts := strings.Split(mod, ".")
	if len(parts) >= 3 {
		return ObjectTitle(repo, ruType(parts[0]), parts[1])
	}
	text := ""
	if m := reRecSyn.Search(readQuiet(repo, "CommonModules/"+mod+".xml")); m != nil {
		text = py.Strip(m.Group(1))
	}
	if text == "" {
		text = source.Humanize(mod)
	}
	text = py.Strip(reRecSuffix.Sub("", text, 0))
	if text == "" {
		text = source.Humanize(mod)
	}
	if text == "" {
		py.Throw("IndexError", "string index out of range")
	}
	return upperFirst(text)
}

// ---------- вид движения, на что запись ----------

// recMove – _move: вид движения записей словами; "" – None.
func recMove(m any) string {
	kind, _, _ := strings.Cut(strOr(jget(m, "register")), ".")
	if kind == "InformationRegister" {
		return "запись"
	}
	var vals []string
	for _, row := range jlist(orList(jget(m, "rows"))) {
		v := py.Lower(strOr(jget(row, "ВидДвижения")))
		if (v == "приход" || v == "расход" || v == "receipt" || v == "expense") && !inEq(v, strs(vals)) {
			switch v {
			case "receipt":
				v = "приход"
			case "expense":
				v = "расход"
			}
			vals = append(vals, v)
		}
	}
	return strings.Join(vals, " и ")
}

// recTitles – _titles: реквизит → синоним, «ТЧ» → синоним табличной части, «ТЧ.Колонка» → синоним колонки.
func recTitles(m *meta.Meta) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	if m != nil {
		for n, a := range m.Attrs.All() {
			out.Set(n, orStr(a.Synonym, source.Humanize(n)))
		}
		for t, ts := range m.TS.All() {
			out.Set(t, orStr(ts.Synonym, source.Humanize(t)))
			for c, col := range ts.Cols.All() {
				out.Set(t+"."+c, orStr(col.Synonym, source.Humanize(c)))
			}
		}
	}
	for _, n := range []string{"Дата", "Номер", "Ссылка", "Проведен"} {
		out.SetDefault(n, n)
	}
	return out
}

// recPer – _per: части запроса движений → части по строкам и поля записи (ok=false – None: часть одна).
func recPer(parts []any, titles *Titles) ([]any, any, bool) {
	var out []D
	var seen [][2]string
	for _, p := range parts {
		src := orDict(jget(p, "rows"))
		k := jget(src, "k")
		text := ""
		if isStr(k, "ts") {
			ts := jget(src, "ts")
			text = "по строкам «" + titles.get(ts, humanizeAny(ts)) + "»"
		} else if isStr(k, "doc") {
			text = "на документ"
		}
		x := newD()
		if text != "" {
			x.Set("text", text)
		}
		if isStr(k, "ts") {
			x.Set("ts", must(src, "ts"))
		}
		if w := jget(p, "where"); truthy(w) {
			c := LinCond(w, titles)
			if b, ok := c.(bool); ok && !b {
				continue
			}
			if isDict(c) {
				x.Set("if", c)
			}
		}
		key := [2]string{pyRepr(x), pyRepr(jget(p, "fields"))}
		dup := false
		for _, s := range seen {
			if s == key {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen = append(seen, key)
		x.Set("_fields", orDict(jget(p, "fields")))
		out = append(out, x)
	}
	if len(out) < 2 {
		var fields any
		has := false
		if len(out) > 0 && len(parts) > 1 {
			fields, has = must(out[0], "_fields"), true
		}
		var shown []any
		for _, x := range out {
			x.Delete("_fields")
			if truthy(jget(x, "text")) {
				shown = append(shown, x)
			}
		}
		return shown, fields, has
	}
	base := must(out[0], "_fields")
	fields := copyD(base)
	for _, x := range out[1:] {
		diff := newD()
		for _, kv := range dictItems(must(x, "_fields")) {
			if !pyEq(jget(base, kv.K), kv.V) {
				diff.Set(kv.K, kv.V)
			}
		}
		if diff.Len() > 0 {
			x.Set("fields", diff)
		}
		for _, kv := range dictItems(must(x, "_fields")) {
			fields.SetDefault(kv.K, kv.V)
		}
	}
	for _, x := range out {
		x.Delete("_fields")
	}
	return dList(out), fields, true
}

// ---------- условия словами (формат condexpr) ----------

var codeCond = func() D { return newD("k", "code", "f", "условие запроса") }

// LinCond – lin_cond: условие lineage ядра → разбором, как у развилки: условие (D) | true / false | nil.
func LinCond(o any, titles *Titles) any {
	if !isDict(o) {
		return nil
	}
	return linC(o, titles, false)
}

func flipOf(rel string) string {
	v, ok := flip[rel]
	if !ok {
		py.Throw("KeyError", py.ReprStr(rel))
	}
	return v
}

func relOf(rel string, neg bool) string {
	if neg {
		return flipOf(rel)
	}
	return rel
}

func linC(o any, titles *Titles, neg bool) any {
	var k any
	if isDict(o) {
		k = jget(o, "k")
	}
	switch {
	case isStr(k, "and") || isStr(k, "or"):
		op := k.(string)
		if neg {
			op = map[string]string{"and": "or", "or": "and"}[op]
		}
		var items []any
		for _, x := range jlist(orList(jget(o, "of"))) {
			c := linC(x, titles, neg)
			if b, ok := c.(bool); ok {
				if b == (op == "or") {
					return b // «или» с истиной – истина, «и» с ложью – ложь
				}
				continue
			}
			if c != nil {
				if isStr(jget(c, "op"), op) {
					items = append(items, jlist(must(c, "items"))...)
				} else {
					items = append(items, c)
				}
			}
		}
		if len(items) == 0 {
			return op == "and"
		}
		// то же поле, одно отношение – одной частью («Статус – «А» или «Б»»)
		rel := "≠"
		if op == "or" {
			rel = "="
		}
		var merged []any
		for _, a := range items {
			if inEq(a, merged) {
				continue
			}
			var prev any
			for _, m := range merged {
				if !pyIn("op", m) && !pyIn("op", a) && isStr(jget(m, "rel"), rel) && isStr(jget(a, "rel"), rel) &&
					pyEq(must(m, "k"), must(a, "k")) && pyEq(must(m, "f"), must(a, "f")) && pyEq(jget(m, "n"), jget(a, "n")) {
					prev = m
					break
				}
			}
			if prev != nil && truthy(prev) {
				pv := jlist(must(prev, "v"))
				nv := slicesClone(pv)
				for _, v := range jlist(orList(jget(a, "v"))) {
					if !inEq(v, pv) {
						nv = append(nv, v)
					}
				}
				setKey(prev, "v", nv)
			} else {
				merged = append(merged, copyD(a))
			}
		}
		if len(merged) == 1 {
			return merged[0]
		}
		return newD("op", op, "items", merged)
	case isStr(k, "not"):
		of := jlist(orList(jget(o, "of")))
		if len(of) == 0 {
			of = []any{nil}
		}
		return linC(of[0], titles, !neg)
	case isStr(k, "case"):
		// ВЫБОР как условие: ветка выполняется, если её условие и значение (и не выполнены условия выше)
		return linC(caseSplit(o, func(v any) any { return v }), titles, neg)
	case isStr(k, "cmp"):
		of := jlist(orList(jget(o, "of")))
		if len(of) == 0 {
			of = []any{nil, nil}
		}
		if len(of) < 2 {
			py.Throw("ValueError", unpackMsg(len(of), 2))
		}
		a, b := of[0], of[1]
		op := jget(o, "op")
		for i, side := range []any{a, b} {
			if isDict(side) && isStr(jget(side, "k"), "case") {
				i := i
				return linC(caseSplit(side, func(v any) any {
					if i == 0 {
						return newD("k", "cmp", "op", op, "of", []any{v, b})
					}
					return newD("k", "cmp", "op", op, "of", []any{a, v})
				}), titles, neg)
			}
		}
		ca, aok := constOf(a)
		cb, bok := constOf(b)
		if aok && bok {
			eq := ca == cb
			switch {
			case isStr(op, "="):
				return eq != neg
			case isStr(op, "<>"):
				return !eq != neg
			}
		}
		f, v := linF(a, titles), b
		if _, ok := constOf(a); f == nil || ok {
			f, v = linF(b, titles), a
			if s, ok := op.(string); ok {
				if w, ok := recSwap[s]; ok {
					op = w
				}
			}
		}
		rel := "="
		if s, ok := op.(string); ok {
			if w, ok := recCmp[s]; ok {
				rel = w
			}
		}
		if f == nil {
			return codeCond()
		}
		val, vok := linV(v, titles)
		if !vok && (rel == "=" || rel == "≠") {
			rel = map[string]string{"=": "пусто", "≠": "заполнено"}[rel]
			return withKV(f, "rel", relOf(rel, neg))
		}
		if vok && (val == "да" || val == "нет") && (rel == "=" || rel == "≠") {
			if rel == "=" {
				rel = val
			} else {
				rel = flipOf(val)
			}
			return withKV(f, "rel", relOf(rel, neg))
		}
		var vv any
		if vok {
			vv = val
		}
		return withKV(f, "rel", relOf(rel, neg), "v", []any{vv})
	case isStr(k, "in"):
		args := jlist(orList(jget(o, "of")))
		notIn := truthy(jget(o, "not")) != neg
		if len(args) > 0 {
			if subj, ok := constOf(args[0]); ok {
				all := true
				var cs []string
				for _, x := range args[1:] {
					c, ok := constOf(x)
					if !ok {
						all = false
						break
					}
					cs = append(cs, c)
				}
				if all {
					in := false
					for _, c := range cs {
						if c == subj {
							in = true
						}
					}
					return in != notIn
				}
			}
		}
		var f D
		if len(args) > 0 {
			f = linF(args[0], titles)
		}
		if f == nil {
			return codeCond()
		}
		vals := []any{}
		for _, x := range args[1:] {
			v, ok := linV(x, titles)
			if !ok || v == "" {
				v = "пусто"
			}
			vals = append(vals, v)
		}
		rel := "="
		if notIn {
			rel = "≠"
		}
		return withKV(f, "rel", rel, "v", vals)
	case isStr(k, "refs"):
		of := jlist(orList(jget(o, "of")))
		if len(of) == 0 {
			of = []any{nil}
		}
		f := linF(of[0], titles)
		if f == nil {
			return codeCond()
		}
		rel := "="
		if neg {
			rel = "≠"
		}
		return withKV(f, "rel", rel, "v", []any{"«" + tabTitle(jget(o, "text"), titles) + "»"})
	}
	if c, ok := constOf(o); ok && (c == "Истина" || c == "Ложь") {
		return (c == "Истина") != neg
	}
	if f := linF(o, titles); f != nil {
		rel := "да"
		if neg {
			rel = "нет"
		}
		return withKV(f, "rel", rel)
	}
	return codeCond()
}

// caseSplit – _case_split: ВЫБОР (lineage) → «или» по ветвям.
func caseSplit(o any, leaf func(any) any) D {
	var ors, before []any
	for _, c := range jlist(orList(jget(o, "cases"))) {
		ors = append(ors, newD("k", "and", "of", append(slicesClone(before), jget(c, "if"), leaf(jget(c, "then")))))
		before = append(slicesClone(before), newD("k", "not", "of", []any{jget(c, "if")}))
	}
	els := jget(o, "else")
	if !truthy(els) {
		els = newD("k", "const", "text", "NULL")
	}
	ors = append(ors, newD("k", "and", "of", append(slicesClone(before), leaf(els))))
	return newD("k", "or", "of", ors)
}

// constOf – _const: постоянное lineage → его текст; не постоянное – ok=false.
func constOf(o any) (string, bool) {
	if isDict(o) && isStr(jget(o, "k"), "const") {
		return strOr(jget(o, "text")), true
	}
	return "", false
}

// linF – _lf: источник значения → поле части условия | nil.
func linF(o any, titles *Titles) D {
	if !isDict(o) {
		return nil
	}
	k := jget(o, "k")
	switch {
	case isStr(k, "attr"):
		name := jget(o, "name")
		return newD("k", "attr", "f", titles.get(name, humanizeAny(name)), "n", name)
	case isStr(k, "col"):
		n := pyStr(jget(o, "ts")) + "." + pyStr(jget(o, "name"))
		return newD("k", "row", "f", titles.get(n, humanizeAny(jget(o, "name"))), "n", n,
			"of", titles.get(jget(o, "ts"), humanizeAny(jget(o, "ts"))))
	case isStr(k, "self"):
		return newD("k", "calc", "f", "этот документ")
	case isStr(k, "base") && truthy(jget(o, "path")):
		inner := linF(jget(o, "of"), titles)
		path := jlist(must(o, "path"))
		var ps []string
		for _, p := range path {
			ps = append(ps, source.Humanize(pyStr(p)))
		}
		var f string
		if inner != nil {
			f = pyStr(must(inner, "f")) + ": " + strings.Join(ps, ": ")
		} else {
			f = source.Humanize(pyStr(at1(path, -1)))
		}
		out := newD("k", "base", "f", f)
		if inner != nil && truthy(jget(inner, "n")) {
			out.Set("n", jget(inner, "n"))
		}
		if inner != nil && truthy(jget(inner, "of")) {
			out.Set("of", must(inner, "of"))
		}
		out.Set("path", slicesClone(path))
		return out
	case isStr(k, "const") || isStr(k, "expr") || !truthy(k):
		return nil
	}
	t := LinText(o, titles)
	if isStr(k, "base") && t != "" && truthy(jget(o, "tab")) && truthy(jget(o, "text")) {
		// поле таблицы базы: таблица и поле – по ним строка профиля «Нет в базе» (reads_of)
		return newD("k", "base", "f", t, "tab", pyStr(must(o, "tab")), "fld", lastPart(pyStr(must(o, "text")), "."))
	}
	if t == "" {
		return nil
	}
	if isStr(k, "base") {
		return newD("k", "base", "f", t)
	}
	return newD("k", "calc", "f", t)
}

// linV – _lv: источник значения справа → значение словами; ok=false – None (пустое).
func linV(o any, titles *Titles) (string, bool) {
	if !isDict(o) {
		return "", false
	}
	if !isStr(jget(o, "k"), "const") {
		if t := LinText(o, titles); t != "" {
			return t, true
		}
		return "?", true
	}
	t := strOr(jget(o, "text"))
	if recEmpty[t] {
		return "", false
	}
	if e := jget(o, "enum"); truthy(e) {
		// значение перечисления – синонимом
		return "«" + EnumValue(titles.ET, pyStr(e), t) + "»", true
	}
	if t == "Истина" {
		return "да", true
	}
	if t == "Ложь" {
		return "нет", true
	}
	if reRecNum.FullMatch(t) != nil {
		return strings.ReplaceAll(t, ".", ","), true
	}
	if strings.HasPrefix(t, "«") {
		return t, true
	}
	return "«" + source.Humanize(t) + "»", true
}

func allStr(xs []string) bool {
	for _, x := range xs {
		if x == "" {
			return false
		}
	}
	return true
}

// LinText – lin_text: источник значения lineage → словами; не разобрано ядром – "".
func LinText(o any, titles *Titles) string {
	if !isDict(o) {
		return ""
	}
	k := jget(o, "k")
	switch {
	case isStr(k, "attr") || isStr(k, "col") || isStr(k, "self") || isStr(k, "base") && truthy(jget(o, "path")):
		return pyStr(must(linF(o, titles), "f"))
	case isStr(k, "const"):
		if v, ok := linV(o, titles); ok && v != "" {
			return v
		}
		return "пусто"
	case isStr(k, "base") && truthy(jget(o, "text")):
		f := source.Humanize(lastPart(pyStr(must(o, "text")), "."))
		if !truthy(jget(o, "tab")) {
			return f
		}
		// ссылка таблицы – сам объект: названием таблицы
		if l := py.Lower(f); l == "ссылка" || l == "ref" {
			return tabTitle(must(o, "tab"), titles)
		}
		return tabTitle(must(o, "tab"), titles) + ": " + f
	case isStr(k, "code") && truthy(jget(o, "text")):
		return source.Humanize(lastPart(pyStr(must(o, "text")), "."))
	case isStr(k, "param"):
		return source.Humanize(strOr(jget(o, "name")))
	case isStr(k, "unit"):
		return strOr(jget(o, "text"))
	}
	of := jlist(orList(jget(o, "of")))
	switch {
	case isStr(k, "calc"):
		op := strOr(jget(o, "op"))
		sign, ok := recSign[op]
		if !ok {
			sign = op
		}
		var parts []string
		for _, x := range of {
			parts = append(parts, LinText(x, titles))
		}
		if !allStr(parts) {
			return ""
		}
		if len(parts) == 1 {
			return sign + parts[0]
		}
		return strings.Join(parts, " "+sign+" ")
	case isStr(k, "agg"):
		inner := "строк"
		if len(of) > 0 {
			inner = LinText(of[0], titles)
		}
		fn := strOr(jget(o, "fn"))
		w, ok := recAgg[py.Lower(fn)]
		if !ok {
			w = source.Humanize(fn)
		}
		return py.Strip(w + " " + inner)
	case isStr(k, "fn"):
		fn := py.Lower(strOr(jget(o, "fn")))
		var args []string
		for _, x := range of {
			args = append(args, LinText(x, titles))
		}
		if (fn == "началопериода" || fn == "конецпериода") && len(args) > 0 {
			unit := "периода"
			if len(args) > 1 {
				if u, ok := recUnit[py.Lower(args[1])]; ok {
					unit = u
				}
			}
			if args[0] == "" {
				return ""
			}
			w := "конец"
			if fn == "началопериода" {
				w = "начало"
			}
			return w + " " + unit + " " + args[0]
		}
		if fn == "датавремя" {
			a3 := args[:min(3, len(args))]
			all1 := true
			for _, a := range a3 {
				if a != "1" {
					all1 = false
				}
			}
			if all1 {
				return "пустая дата"
			}
			rev := make([]string, len(a3))
			for i, a := range a3 {
				rev[len(a3)-1-i] = a
			}
			return strings.Join(rev, ".")
		}
		if fn == "добавитькдате" && len(args) == 3 && allStr(args) {
			return args[0] + " + " + args[2] + " (" + args[1] + ")"
		}
		if fn == "разностьдат" && len(args) == 3 && allStr(args) {
			return args[1] + " − " + args[0] + " (" + args[2] + ")"
		}
		if !allStr(args) {
			return ""
		}
		if len(args) > 0 {
			return py.Lower(source.Humanize(fn)) + " " + strings.Join(args, ", ")
		}
		return py.Lower(source.Humanize(fn))
	}
	return ""
}

// tabTitle – _tab_title: таблица базы («Catalog.Имя») → название.
func tabTitle(tab any, titles *Titles) string {
	parts := strings.Split(strOr(tab), ".")
	key := strings.Join(parts[:min(2, len(parts))], ".")
	if v, ok := titles.d.Get(tabKey(key)); ok && v != "" {
		return v
	}
	if len(parts) > 1 {
		return source.Humanize(parts[1])
	}
	return source.Humanize(parts[0])
}

// LinOrigin – lin_origin: источник значения поля записи → для страницы: условия ВЫБОР – разбором, ветки с условием,
// которое не выполняется никогда, – убраны, выполняется всегда – значение этой ветки; у поля таблицы базы – название
// таблицы (tt).
func LinOrigin(o any, titles *Titles) any {
	if xs, ok := o.([]any); ok {
		out := make([]any, len(xs))
		for i, x := range xs {
			out[i] = LinOrigin(x, titles)
		}
		return out
	}
	if !isDict(o) {
		return o
	}
	k := jget(o, "k")
	if isStr(k, "case") {
		var cases []any
		for _, c := range jlist(orList(jget(o, "cases"))) {
			// уже разобрано (часть – с f, группа – с items) или lineage ядра
			ci := jget(c, "if")
			raw := isDict(ci) && !pyIn("f", ci) && !pyIn("items", ci)
			var cond any
			if raw {
				cond = LinCond(must(c, "if"), titles)
			} else {
				cond = ci
			}
			if b, ok := cond.(bool); ok && !b {
				continue
			}
			if b, ok := cond.(bool); ok && b || cond == nil {
				then := LinOrigin(jget(c, "then"), titles)
				if len(cases) == 0 {
					return then
				}
				return withKV(copyD(o), "cases", cases, "else", then)
			}
			cases = append(cases, withKV(copyD(c), "if", cond, "then", LinOrigin(jget(c, "then"), titles)))
		}
		if len(cases) == 0 {
			return LinOrigin(jget(o, "else"), titles)
		}
		return withKV(copyD(o), "cases", cases, "else", LinOrigin(jget(o, "else"), titles))
	}
	switch kk, _ := k.(string); kk {
	case "and", "or", "not", "cmp", "in", "refs":
		// значение – условие: «да», если оно выполняется, иначе «нет»
		cond := LinCond(o, titles)
		if b, ok := cond.(bool); ok {
			t := "Ложь"
			if b {
				t = "Истина"
			}
			return newD("k", "const", "text", t)
		}
		return newD("k", "case", "cases", []any{newD("if", cond, "then", newD("k", "const", "text", "Истина"))},
			"else", newD("k", "const", "text", "Ложь"))
	}
	out := newD()
	for _, kv := range dictItems(o) {
		if kv.K == "of" || kv.K == "then" || kv.K == "else" {
			out.Set(kv.K, LinOrigin(kv.V, titles))
		} else {
			out.Set(kv.K, kv.V)
		}
	}
	if isStr(k, "base") && truthy(jget(o, "tab")) {
		out.Set("tt", tabTitle(must(o, "tab"), titles))
	}
	if isStr(k, "param") && truthy(jget(o, "name")) {
		out.Set("t", source.Humanize(pyStr(must(o, "name"))))
	}
	if isStr(k, "const") && truthy(jget(o, "enum")) && !recEmpty[strOr(jget(o, "text"))] {
		out.Set("t", EnumValue(titles.ET, pyStr(must(o, "enum")), pyStr(must(o, "text")))) // значение перечисления – синонимом
	}
	if isStr(k, "parts") {
		// в частях объединения – одно и то же (словами): одно значение, не «0 / 0»
		var of []any
		for _, x := range jlist(orList(jget(out, "of"))) {
			if !inEq(x, of) {
				of = append(of, x)
			}
		}
		if len(of) == 1 {
			return of[0]
		}
		if of == nil {
			of = []any{}
		}
		out.Set("of", of)
	}
	return out
}

// TitlesFor – titles_for: названия для условий и источников записей: реквизиты и колонки документа и таблицы базы,
// из которых запросы движений берут поля.
func TitlesFor(m *meta.Meta, movements []any, repo *source.Repo, et EnumTitle) *Titles {
	out := recTitles(m)
	var tabs []string
	seen := map[string]bool{}
	var walk func(o any)
	walk = func(o any) {
		if xs, ok := o.([]any); ok {
			for _, x := range xs {
				walk(x)
			}
			return
		}
		if !isDict(o) {
			return
		}
		if isStr(jget(o, "k"), "base") && truthy(jget(o, "tab")) || isStr(jget(o, "k"), "refs") && truthy(jget(o, "text")) {
			v := jget(o, "tab")
			if !truthy(v) {
				v = jget(o, "text")
			}
			ps := strings.Split(pyStr(v), ".")
			t := strings.Join(ps[:min(2, len(ps))], ".")
			if !seen[t] {
				seen[t] = true
				tabs = append(tabs, t)
			}
		}
		for _, kv := range dictItems(o) {
			walk(kv.V)
		}
	}
	for _, mv := range movements {
		walk(jget(mv, "parts"))
		walk(jget(orDict(jget(mv, "empty")), "parts"))
	}
	for _, tab := range tabs {
		t, name, _ := strings.Cut(tab, ".")
		if repo != nil && name != "" {
			out.Set(tabKey(tab), ObjectTitle(repo, ruType(t), name))
		} else {
			out.Set(tabKey(tab), source.Humanize(orStr(name, t)))
		}
	}
	return &Titles{d: out, ET: et}
}

// ---------- когда пишет ----------

// recWhen – _when: условие «когда пишет» → {expr?, dep?, deps?, n?, at, holds} | nil.
func recWhen(m any, info *py.Dict[string, Name], reader func(where string, line, src any) *Reader, et EnumTitle) D {
	type gotW struct{ w, expr any }
	var got []gotW
	var dep any
	var deps, names []any
	var at any
	var ws []any
	for _, w := range jlist(orList(jget(m, "when"))) {
		if truthy(jget(w, "reads")) {
			ws = append(ws, w)
		}
	}
	// записан – или не записан, хотя код до регистра дошёл: условия, при исходе которых дошёл; иначе – условие, из-за
	// которого не дошёл
	written := truthy(jget(m, "written"))
	if !written && len(ws) > 0 {
		written = true
		for _, w := range ws {
			if on := must(w, "on"); on == nil || !pyEq(on, must(w, "v")) {
				written = false
				break
			}
		}
	}
	for _, w := range ws {
		on := must(w, "on")
		if on != nil && pyEq(on, must(w, "v")) != written {
			continue // записан – условие пройдено; не записан – из-за него не дошёл
		}
		var expr any
		if truthy(jget(w, "any")) {
			if e := anyExpr(w, info, reader, et); e != nil {
				expr = e
			}
		} else {
			ww := w
			if on == nil {
				ww = withKV(copyD(w), "on", true)
			}
			if e := whenExpr(ww, info, reader, et); e != nil {
				expr = e
			}
		}
		mine := map[string]bool{}
		for _, r := range jlist(must(w, "reads")) {
			mine[pyStr(must(r, "name"))] = true
		}
		ok := false
		if expr != nil {
			for _, n := range atomNames(expr) {
				if mine[n] {
					ok = true
				}
			}
		}
		if ok && on != nil {
			got = append(got, gotW{w, expr})
		} else {
			if ok && dep == nil {
				dep = expr
			}
			if !truthy(at) {
				at = must(w, "at")
			}
			for _, r := range jlist(must(w, "reads")) {
				nm := must(r, "name")
				if !inEq(nm, names) {
					names = append(names, nm)
					t := source.Humanize(pyStr(nm))
					if s, isS := nm.(string); isS {
						if v, ok := info.Get(s); ok {
							t = v.Title
						}
					}
					deps = append(deps, t)
				}
			}
		}
		if !written {
			break
		}
	}
	if len(got) == 0 && len(deps) == 0 {
		return nil
	}
	out := newD("holds", written)
	if len(got) > 0 {
		var es []any
		for _, g := range got {
			es = append(es, g.expr)
		}
		items := andItems(es)
		if len(items) == 1 {
			out.Set("expr", items[0])
		} else {
			out.Set("expr", newD("op", "and", "items", items))
		}
		out.Set("at", must(got[0].w, "at"))
	}
	if dep != nil {
		out.Set("dep", dep)
	}
	if len(deps) > 0 {
		out.Set("deps", deps)
		out.Set("n", names)
		out.SetDefault("at", at)
	}
	return out
}

// emptyWhen – _empty_when: не записан, потому что таблицу движений оставило пустой условие запроса над строками, –
// оно и есть «когда пишет» → {expr, at, holds: false} | nil.
func emptyWhen(m any, titles *Titles) D {
	var emp any
	if w, ok := jget(m, "written").(bool); ok && !w {
		emp = jget(m, "empty")
	}
	var items []any
	for _, p := range jlist(orList(jget(orDict(emp), "parts"))) {
		c := LinCond(jget(p, "where"), titles)
		if !isDict(c) {
			continue
		}
		xs := []any{c}
		if isStr(jget(c, "op"), "or") {
			xs = jlist(must(c, "items"))
		}
		var add []any
		for _, x := range xs {
			if !inEq(x, items) {
				add = append(add, x)
			}
		}
		items = append(items, add...)
	}
	if len(items) == 0 {
		return nil
	}
	var e any = newD("op", "or", "items", items)
	if len(items) == 1 {
		e = items[0]
	}
	return newD("expr", e, "at", must(emp, "at"), "holds", false)
}

// anyExpr – _any_expr: условие «или» нескольких мест → разбором | nil.
func anyExpr(w any, info *py.Dict[string, Name], reader func(where string, line, src any) *Reader, et EnumTitle) any {
	var terms []any
	for _, term := range jlist(must(w, "any")) {
		var parts []any
		for _, x := range jlist(term) {
			pair := jlist(x)
			if len(pair) != 2 {
				py.Throw("ValueError", unpackMsg(len(pair), 2))
			}
			ci, on := pair[0], pair[1]
			i, ok := ci.(int64)
			if !ok {
				py.Throw("TypeError", "list indices must be integers or slices, not "+typeName(ci))
			}
			ww := copyD(w)
			for _, kv := range dictItems(at1(jlist(must(w, "conds")), int(i))) {
				ww.Set(kv.K, kv.V)
			}
			ww.Set("on", on)
			e := whenExpr(ww, info, reader, et)
			if e == nil {
				return nil
			}
			if isStr(jget(e, "op"), "and") {
				parts = append(parts, jlist(must(e, "items"))...)
			} else {
				parts = append(parts, e)
			}
		}
		if len(parts) == 1 {
			terms = append(terms, parts[0])
		} else if len(parts) > 1 {
			terms = append(terms, newD("op", "and", "items", parts))
		}
	}
	if len(terms) == 0 {
		return nil
	}
	var items []any
	for _, e := range terms {
		if isStr(jget(e, "op"), "or") {
			items = append(items, jlist(must(e, "items"))...)
		} else {
			items = append(items, e)
		}
	}
	if len(items) == 1 {
		return items[0]
	}
	return newD("op", "or", "items", items)
}

func atomNames(c any) []string {
	if pyIn("op", c) {
		var out []string
		for _, x := range jlist(must(c, "items")) {
			out = append(out, atomNames(x)...)
		}
		return out
	}
	if n := jget(c, "n"); truthy(n) {
		return []string{pyStr(n)}
	}
	return nil
}

// infoFields – поля разбора условия (condexpr) из info: реквизиты, табличные части, опции.
func infoFields(info *py.Dict[string, Name]) Fields {
	out := py.NewDict[string, D]()
	for nm, v := range info.All() {
		k := map[string]string{"attribute": "attr", "tabular": "tab", "option": "opt"}[v.Kind]
		if k == "" {
			k = "attr"
		}
		var id any
		if v.ID != "" {
			id = v.ID
		}
		f := newD("t", v.Title, "k", k, "id", id)
		if v.Kind != "tabular" {
			f.Set("n", nm)
		}
		out.Set(nm, f)
	}
	return out
}

// whenExpr – _when_expr: условие места when → разбором: при исходе on регистр пишется | nil.
func whenExpr(w any, info *py.Dict[string, Name], reader func(where string, line, src any) *Reader, et EnumTitle) D {
	rd := reader(pyStr(must(w, "module"))+"."+pyStr(must(w, "proc")), must(w, "line"), jget(w, "src"))
	if rd == nil {
		return nil
	}
	line, ok := must(w, "line").(int64)
	if !ok {
		return nil
	}
	blk := IfBlock(rd.Lines, int(line), rd.Code)
	if blk == nil {
		return nil
	}
	var ps []string
	for _, x := range lines(rd.Lines, blk.Cond[0]-1, blk.Cond[1]) {
		ps = append(ps, py.Strip(reRecComment.Sub("", x, 0)))
	}
	src := strings.Join(ps, " ")
	src = reRecIf.Sub("", src, 0)
	src = reRecThen.Sub("", py.Strip(src), 0)
	objs := jlist(orList(jget(w, "obj")))
	for _, o := range objs {
		src = pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(pyStr(o))+`\.`, 0).Sub("", src, 0)
	}
	q := src
	if !truthy(must(w, "on")) {
		q = "НЕ (" + src + ")"
	}
	expr, _ := CondParseN(q, infoFields(info), et)
	if expr == nil {
		return nil
	}
	known := map[string]bool{}
	for _, o := range objs {
		known[py.Lower(pyStr(o))] = true
	}
	// переменная с типом самого документа – сравнение с типом известно
	otype := map[string]string{}
	for _, kv := range dictItems(orDict(jget(w, "otype"))) {
		otype[py.Lower(kv.K)] = py.Lower(pyStr(kv.V))
	}
	typ := func(x any) any {
		f := py.Lower(strOr(jget(x, "f")))
		_, isT := otype[f]
		rel := jget(x, "rel")
		if !isStr(jget(x, "k"), "code") || !isT || !(isStr(rel, "=") || isStr(rel, "≠")) {
			return nil
		}
		vs := jlist(orList(jget(x, "v")))
		var names []string
		for _, v := range vs {
			if m := reTypeLit.Search(pyStr(v)); m != nil {
				names = append(names, py.Lower(m.Group(1)))
			}
		}
		if len(names) != len(vs) {
			return nil
		}
		in := false
		for _, n := range names {
			if n == otype[py.Lower(pyStr(must(x, "f")))] {
				in = true
			}
		}
		return in == isStr(must(x, "rel"), "=")
	}
	res := recFold(expr, func(x any) any {
		if isStr(jget(x, "k"), "code") && known[py.Lower(strOr(jget(x, "f")))] &&
			(isStr(jget(x, "rel"), "пусто") || isStr(jget(x, "rel"), "заполнено")) {
			return isStr(jget(x, "rel"), "заполнено")
		}
		return typ(x)
	})
	if d, ok := res.(D); ok {
		return d
	}
	return nil
}

// andItems – _and_items: условия «и» одним списком частей.
func andItems(exprs []any) []any {
	var out []any
	for _, e := range exprs {
		xs := []any{e}
		if isStr(jget(e, "op"), "and") {
			xs = jlist(must(e, "items"))
		}
		for _, x := range xs {
			if !inEq(x, out) {
				out = append(out, x)
			}
		}
	}
	return out
}

// recFold – _fold: части с известным исходом (value(часть) → bool | nil) – убрать; группа сворачивается.
func recFold(c any, value func(any) any) any {
	if !pyIn("op", c) {
		if v := value(c); v != nil {
			return v
		}
		return c
	}
	var items []any
	op := must(c, "op")
	for _, x := range jlist(must(c, "items")) {
		f := recFold(x, value)
		if b, ok := f.(bool); ok {
			if b == isStr(op, "or") {
				return b // «или» с истинной частью – истина, «и» с ложной – ложь
			}
			continue
		}
		if !inEq(f, items) {
			items = append(items, f)
		}
	}
	if len(items) == 0 {
		return isStr(op, "and")
	}
	if len(items) == 1 {
		return items[0]
	}
	return newD("op", op, "items", items)
}

// ---------- не при проведении ----------

type recPlace struct {
	mod, path string
	proc      any // nil – None
	line      any
}

// recWriters – _writers: кто пишет регистр вне проведения документа → {who: [...]} | {} – поиска нет.
func recWriters(repo *source.Repo, full string) D {
	kind, name, _ := strings.Cut(full, ".")
	if _, ok := recColl[kind]; !ok {
		return newD()
	}
	build := func() (any, error) {
		var places []recPlace
		for _, qr := range [][2]string{
			{name + ".СоздатьНаборЗаписей", `\.` + name + `\.СоздатьНаборЗаписей\(\s*\)(?!\s*\.)`},
			{name + ".СоздатьМенеджерЗаписи", `\.` + name + `\.СоздатьМенеджерЗаписи\(\s*\)(?!\s*\.)`},
			{"Движения." + name, `\bДвижения\.` + name + `(?![\wЁё])`}} {
			hits, err := repo.SearchAll(qr[0], "**/*.bsl")
			if err != nil {
				return nil, err
			}
			rx := pyre.Cached(qr[1], 0)
			for _, hit := range hits {
				if rx.Search(strOr(jget(hit, "text"))) == nil {
					continue
				}
				p, ok := recPlaceOf(repo, pyStr(must(hit, "file_path")), orZero(jget(hit, "line")))
				if !ok {
					continue
				}
				dup := false
				for _, x := range places {
					if x.mod == p.mod && pyEq(x.proc, p.proc) && pyEq(x.line, p.line) && x.path == p.path {
						dup = true
					}
				}
				if !dup {
					places = append(places, p)
				}
			}
		}
		out := []any{}
		for _, p := range places[:min(6, len(places))] {
			callers := []any{}
			if truthy(p.proc) && !strings.Contains(p.mod, ".") { // общий модуль: кто зовёт его процедуру
				hits, err := repo.SearchAll(p.mod+"."+pyStr(p.proc)+"(", "**/*.bsl")
				if err != nil {
					return nil, err
				}
				for _, hit := range hits {
					c, ok := recPlaceOf(repo, pyStr(must(hit, "file_path")), orZero(jget(hit, "line")))
					if ok && c.mod != p.mod && !inEq(c.mod, callers) {
						callers = append(callers, c.mod)
					}
				}
			}
			out = append(out, canon.O("module", p.mod, "proc", p.proc, "at", p.mod+"."+pyStr(p.proc)+":"+pyStr(p.line),
				"callers", callers[:min(6, len(callers))]))
		}
		return out, nil
	}
	got, err := repo.Cached("_writers_"+kind+"."+name+".json", build)
	if err != nil {
		if py.TypeOf(err) == "SourceError" {
			return newD()
		}
		throwErr(err)
	}
	who := []any{}
	for _, w := range jlist(got) {
		x := copyD(w)
		x.Set("module", moduleTitle(repo, pyStr(must(w, "module"))))
		x.Set("proc", source.Humanize(strOr(must(w, "proc"))))
		var cs []any
		for _, c := range jlist(must(w, "callers")) {
			cs = append(cs, moduleTitle(repo, pyStr(c)))
		}
		if cs == nil {
			cs = []any{}
		}
		x.Set("callers", cs)
		who = append(who, x)
	}
	return newD("who", who)
}

func orZero(v any) any {
	if !truthy(v) {
		return int64(0)
	}
	return v
}

// recPlaceOf – _place: файл модуля из поиска и строка → (модуль, процедура, строка, путь); ok=false – None.
func recPlaceOf(repo *source.Repo, path string, line any) (recPlace, bool) {
	m := reRecMod.Search(path)
	if m == nil {
		return recPlace{}, false
	}
	dir := m.Group(groupAt(reRecMod, "dir"))
	name := m.Group(groupAt(reRecMod, "name"))
	file := m.Group(groupAt(reRecMod, "file"))
	var mod string
	if dir == "CommonModules" {
		mod = name
	} else if t := dirType(dir); t != "" {
		mod = enRu(t) + "." + name
		if f := recFile[file]; f != "" {
			mod += "." + f
		}
	} else {
		return recPlace{}, false
	}
	rel := path
	if _, after, ok := strings.Cut(path, repo.Root+"/"); ok {
		rel = after
	}
	text := readQuiet(repo, rel)
	n, ok := line.(int64)
	if !ok {
		py.Throw("TypeError", "'>' not supported between instances of 'int' and '"+typeName(line)+"'")
	}
	var proc any
	ls := strings.Split(text, "\n")
	for _, ln := range ls[:min(int(max(n, 0)), len(ls))] {
		if hit := reRecProc.Match(ln); hit != nil {
			proc = hit.Group(1)
		}
	}
	return recPlace{mod: mod, proc: proc, line: line, path: path}, true
}

// groupAt – номер именованной группы регулярки.
func groupAt(re *pyre.Regexp, name string) int {
	i, _ := re.GroupIndex(name)
	return i
}
