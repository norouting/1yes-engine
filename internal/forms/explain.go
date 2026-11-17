// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/explain.py
//
// Объяснение значения поля для аналитика – по журналу этапов и коду конфигурации, без LLM. Поле формы – реквизит
// объекта или формы, к которому привязан элемент. Объяснение идёт от результата назад: какое значение у поля после
// сценария, когда и при каком условии 1С его ставит и откуда берёт; что в базе решает значение. Журнал – словарь JSON
// (docs/journal.md Python), дерево разбора – в виде Python (ast.go).
package forms

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// этап журнала → когда это для аналитика
var explainWhen = map[[2]string]string{
	{"ОбработкаЗаполнения", "объект"}:                 "При создании",
	{"ПриЧтенииНаСервере", "форма"}:                   "При открытии формы",
	{"ПриСозданииНаСервере", "форма"}:                 "При открытии формы",
	{"ПриОткрытии", "форма"}:                          "При открытии формы",
	{"ПередЗаписью", "форма"}:                         "Перед записью",
	{"ОбработкаПроверкиЗаполненияНаСервере", "форма"}: "При проверке заполнения",
	{"ОбработкаПроверкиЗаполнения", "объект"}:         "При проверке заполнения",
	{"ПередЗаписьюНаСервере", "форма"}:                "Перед записью",
	{"ПередЗаписью", "объект"}:                        "Перед записью",
	{"ПриЗаписи", "объект"}:                           "При записи",
	{"ПриЗаписиНаСервере", "форма"}:                   "При записи",
	{"ПослеЗаписиНаСервере", "форма"}:                 "После записи",
	{"ПослеЗаписи", "форма"}:                          "После записи",
}

var writeStage = [2]string{"Запись", "платформа"} // родительский этап записи

var stdAttrs = map[string]string{"номер": "Номер", "дата": "Дата", "ссылка": "Ссылка", "проведен": "Проведён",
	"пометкаудаления": "Пометка удаления", "код": "Код", "наименование": "Наименование",
	"родитель": "Родитель", "владелец": "Владелец"}

var stdEN = map[string]string{"number": "номер", "date": "дата", "ref": "ссылка", "posted": "проведен",
	"deletionmark": "пометкаудаления", "code": "код", "description": "наименование", "parent": "родитель",
	"owner": "владелец"}

// функции платформы, значение которых понятно словами
var platformValues = map[string]string{"текущаядатасеанса": "текущая дата", "currentsessiondate": "текущая дата",
	"текущаядата": "текущая дата", "currentdate": "текущая дата",
	"текущаяуниверсальнаядата": "текущая дата", "currentuniversaldate": "текущая дата"}

var kindWords = map[string]string{"Справочник": "справочник", "Документ": "документ",
	"РегистрСведений": "регистр сведений", "РегистрНакопления": "регистр накопления",
	"РегистрБухгалтерии": "регистр бухгалтерии", "ПланВидовХарактеристик": "план видов характеристик",
	"ПланСчетов": "план счетов", "ЖурналДокументов": "журнал документов"}

var (
	docStop  = []string{"параметры", "возвращаемое значение", "пример", "варианты вызова", "см.", "устарела"}
	docMore  = []string{"если", "иначе", "при "} // фразы комментария после первой – только условия
	docOnly  = pyre.MustCompile(`\bтолько\s+(?:если|при|когда|в случае)\b`, pyre.I)
	docEmpty = []string{"вызывается", "обработчик", "процедура вызывается", "служебн"}
)

const (
	maxDoc    = 260 // символов комментария в объяснении
	maxTables = 5
	inputsMax = 4 // входов решений поддерева вызова, которые объяснение называет у шага («Учитывает: ...»)
)

// ---------- код: путь к строке, комментарий ----------

// lineOf – _line: строка оператора (последнее поле кортежа – целое); ok=false – None.
func lineOf(s any) (int, bool) {
	t, ok := s.(Tuple)
	if !ok || len(t) == 0 {
		return 0, false
	}
	switch x := t[len(t)-1].(type) {
	case int:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// lineAny – _line как значение Python (None – nil).
func lineAny(s any) any {
	if n, ok := lineOf(s); ok {
		return n
	}
	return nil
}

// loopBody – тело цикла: each – s[3], for – s[4], while – s[2].
func loopBody(s any) any {
	switch tk(s) {
	case "each":
		return tt(s, 3)
	case "for":
		return tt(s, 4)
	}
	return tt(s, 2)
}

// FindPath – find_path: путь от тела процедуры к оператору строки line: ("if", оператор, номер ветки или -1 – Иначе),
// ("loop", оператор) и сам оператор последним; nil – такой строки нет.
func FindPath(block any, line int) []any {
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		k := tk(s)
		switch k {
		case "if":
			for i, br := range items(tt(s, 1)) {
				if p := FindPath(tt(br, 1), line); p != nil {
					return append([]any{Tuple{"if", s, i}}, p...)
				}
			}
			if p := FindPath(tt(s, 2), line); p != nil {
				return append([]any{Tuple{"if", s, -1}}, p...)
			}
		case "each", "for", "while":
			if p := FindPath(loopBody(s), line); p != nil {
				return append([]any{Tuple{"loop", s}}, p...)
			}
		case "try":
			for _, b := range []any{tt(s, 1), tt(s, 2)} {
				if p := FindPath(b, line); p != nil {
					return p
				}
			}
		}
		if l, ok := lineOf(s); ok && l == line && (k == "set" || k == "call" || k == "ret" || k == "raise") {
			return []any{s}
		}
	}
	return nil
}

// commentBlock – строки // над объявлением процедуры (аннотации &... между ними пропускаются), снизу вверх.
func commentBlock(text string, decl int) []string {
	lines := py.SplitLines(text)
	i := decl - 2
	for 0 <= i && i < len(lines) && strings.HasPrefix(py.Strip(lines[i]), "&") {
		i--
	}
	var out []string
	for 0 <= i && i < len(lines) && strings.HasPrefix(py.Strip(lines[i]), "//") {
		out = append(out, py.Strip(py.Strip(lines[i])[2:]))
		i--
	}
	return out
}

// onlyChars – set(s) <= set(chars).
func onlyChars(s, chars string) bool {
	for _, r := range s {
		if !strings.ContainsRune(chars, r) {
			return false
		}
	}
	return true
}

// DocComment – doc_comment: комментарий над объявлением процедуры до «Параметры:» и «Возвращаемое значение:», одной
// строкой; строка без знака в конце перед строкой с заглавной – конец фразы.
func DocComment(text string, decl int) string {
	out := commentBlock(text, decl)
	var keep []string
	for i := len(out) - 1; i >= 0; i-- {
		s := out[i]
		if hasPrefixAny(py.Lower(s), docStop...) {
			break
		}
		if s != "" && !onlyChars(s, "-=/* ") {
			if len(keep) > 0 && !hasSuffixAny(keep[len(keep)-1], ".", ",", ";", ":", "!", "?", "-", "–") &&
				isUpperStr(first(s)) {
				keep[len(keep)-1] += "."
			}
			keep = append(keep, s)
		}
	}
	return py.Strip(strings.Join(keep, " "))
}

var (
	reParamHead = pyre.MustCompile(`^\*?\s*([A-ZА-ЯЁ_][\wА-Яа-яЁё]*)\s+[-–]\s+`, 0)
	reTypeDash  = pyre.MustCompile(`\s+[-–]\s+`, 0)
	reTypeOnly  = pyre.MustCompile(`[\w.,\s]+`, 0)
)

// ParamDoc – param_doc: описание параметра name в комментарии над процедурой (раздел «Параметры:»: «Имя – Тип –
// описание», продолжение – следующими строками) одной строкой; нет – "".
func ParamDoc(text string, decl int, name string) string {
	block := commentBlock(text, decl)
	slices.Reverse(block)
	var out []string
	on := false
	for _, s := range block {
		if m := reParamHead.Match(s); m != nil {
			if on {
				break
			}
			if py.Lower(m.Group(1)) == py.Lower(name) {
				on = true
				rest := s[m.End(0):]
				parts := reTypeDash.Split(rest, 1)
				switch {
				case len(parts) > 1:
					out = append(out, parts[1])
				case reTypeOnly.FullMatch(rest) != nil && len(splitWS(rest)) <= 3:
					out = append(out, "")
				default:
					out = append(out, rest)
				}
				continue
			}
		} else if on {
			if s == "" || hasPrefixAny(py.Lower(s), docStop...) {
				break
			}
			out = append(out, s)
		}
	}
	return py.Strip(strings.Join(out, " "))
}

type docFix struct {
	re   *pyre.Regexp
	repl string
	fn   func(*pyre.Match) string
}

var docFixes = []docFix{
	{re: pyre.MustCompile(`\bинформационной базе\b`, 0), repl: "базе"},
	{re: pyre.MustCompile(`\bИБ\b`, 0), repl: "базе"},
	{re: pyre.MustCompile(`не передан(а|о|ы)? в качестве параметра или передан(?:а|о|ы)? пуст(?:ой|ая|ое|ые)`, 0),
		fn: func(m *pyre.Match) string {
			g, _ := m.GroupOK(1)
			return "пуст" + map[string]string{"а": "а", "о": "о", "ы": "ы"}[g]
		}},
	{re: pyre.MustCompile(`\s+переданн(?:ый|ая|ое|ые) в качестве параметра`, 0), repl: ""},
	{re: pyre.MustCompile(`\s+-\s+`, 0), repl: " – "},
	{re: pyre.MustCompile(`\s{2,}`, 0), repl: " "},
}

var reSentence = pyre.MustCompile(`(?<=[.!?])\s+(?=[А-ЯЁA-Z])`, 0)

// DocText – doc_text: комментарий процедуры для аналитика – первая фраза и условия «Если ...» за ней, не длиннее
// maxDoc, и ограничения «только если / только при» из любого места.
func DocText(doc string) string {
	s := doc
	for _, f := range docFixes {
		if f.fn != nil {
			s, _ = f.re.SubFunc(s, f.fn, 0)
		} else {
			s = f.re.Sub(f.repl, s, 0)
		}
	}
	s = strings.TrimRight(py.Strip(s), ".")
	if s == "" {
		return ""
	}
	var sentences []string
	for _, x := range reSentence.Split(s+".", 0) {
		if x = py.Strip(x); x != "" {
			sentences = append(sentences, x)
		}
	}
	out, n := sentences[0], 1
	for _, x := range sentences[1:] {
		if !hasPrefixAny(py.Lower(x), docMore...) || py.Len(out)+py.Len(x) > maxDoc {
			break
		}
		out += " " + x
		n++
	}
	for _, x := range sentences[n:] {
		if docOnly.Search(x) != nil {
			out += " " + x
		}
	}
	if !hasSuffixAny(out, ".", "!", "?") {
		out += "."
	}
	if hasPrefixAny(py.Lower(out), docEmpty...) {
		return ""
	}
	return upFirst(out)
}

// ---------- выражения кода словами аналитика ----------

// Code – code(e): выражение разбора → текст кода (как в модуле, без переносов).
func CodeText(e any) string {
	if e == nil {
		return ""
	}
	switch tk(e) {
	case "n":
		return ts(e, 2)
	case "m":
		return CodeText(tt(e, 1)) + "." + ts(e, 3)
	case "i":
		return CodeText(tt(e, 1)) + "[" + CodeText(tt(e, 2)) + "]"
	case "f":
		return CodeText(tt(e, 1)) + "(" + joinCode(tt(e, 2), CodeText) + ")"
	case "c":
		switch v := tt(e, 1).(type) {
		case bool:
			if v {
				return "Истина"
			}
			return "Ложь"
		case nil:
			return "Неопределено"
		case string:
			return "\"" + v + "\""
		default:
			return pyStr(v)
		}
	case "d":
		return "'" + ts(e, 1) + "'"
	case "op":
		return CodeText(tt(e, 2)) + " " + ts(e, 1) + " " + CodeText(tt(e, 3))
	case "and", "or":
		w := "ИЛИ"
		if tk(e) == "and" {
			w = "И"
		}
		return CodeText(tt(e, 1)) + " " + w + " " + CodeText(tt(e, 2))
	case "not":
		return "Не " + CodeText(tt(e, 1))
	case "neg":
		return "-" + CodeText(tt(e, 1))
	case "?":
		return "?(" + CodeText(tt(e, 1)) + ", " + CodeText(tt(e, 2)) + ", " + CodeText(tt(e, 3)) + ")"
	case "new":
		s := "Новый " + ts(e, 1)
		if truthy(tt(e, 2)) {
			s += "(" + joinCode(tt(e, 2), CodeText) + ")"
		}
		return s
	case "null":
		return "NULL"
	}
	tt(e, 0)
	return "\u2026"
}

// joinCode – ", ".join(f(a) for a in args).
func joinCode(args any, f func(any) string) string {
	xs := items(args)
	out := make([]string, len(xs))
	for i, a := range xs {
		out[i] = f(a)
	}
	return strings.Join(out, ", ")
}

var sayOps = map[string]string{"=": "=", "<>": "≠", "<": "меньше", ">": "больше", "<=": "не больше",
	">=": "не меньше"}
var sayNegOps = map[string]string{"=": "<>", "<>": "=", "<": ">=", ">": "<=", "<=": ">", ">=": "<"}

// EnumValuesFn – значения перечисления: [(имя, синоним)]; имя meta.NoName – None.
type EnumValuesFn func(enum string) [][2]string

// Say – выражения модуля словами аналитика: реквизиты – синонимами, опции – «опция «...» включена», значения
// перечислений – синонимами, функции платформы – словами. Чего не назвать – текстом кода в «». hits – сколько данных
// названо: по нему условие – про данные или служебное.
type Say struct {
	kind       string
	derived    map[string]bool
	attrs      map[string]*meta.Attr
	form       *base.FormModel
	foSyn      map[string]any
	foValues   map[string]any
	enumValues EnumValuesFn
	what       string
	hits       int
}

// NewSay – Say(kind, meta, form, fo_syn, enum_values, fo_values, derived).
func NewSay(kind string, m *meta.Meta, form *base.FormModel, foSyn D, enumValues EnumValuesFn, foValues D,
	derived map[string]bool) *Say {
	s := &Say{kind: kind, derived: derived, attrs: map[string]*meta.Attr{}, form: form, foSyn: map[string]any{},
		foValues: map[string]any{}, enumValues: enumValues, what: "объект"}
	if s.derived == nil {
		s.derived = map[string]bool{}
	}
	if m != nil && m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			s.attrs[py.Lower(n)] = a
		}
	}
	if foSyn != nil {
		for k, v := range foSyn.All() {
			s.foSyn[py.Lower(k)] = v
		}
	}
	if foValues != nil {
		for k, v := range foValues.All() {
			s.foValues[py.Lower(k)] = v
		}
	}
	if s.enumValues == nil {
		s.enumValues = func(string) [][2]string { return nil }
	}
	if m != nil {
		switch m.Kind {
		case "Document":
			s.what = "документ"
		case "Catalog":
			s.what = "элемент"
		}
	}
	return s
}

// objAttr – obj_attr: синоним реквизита объекта (стандартного – его имя словами); ok=false – None.
func (s *Say) objAttr(key string) (string, bool) {
	if a, ok := s.attrs[key]; ok {
		if a.Synonym != "" {
			return a.Synonym, true
		}
		return humanize(key), true
	}
	v, ok := stdAttrs[key]
	return v, ok
}

// formAttr – form_attr: заголовок реквизита формы (не основного); ok=false – None.
func (s *Say) formAttr(key string) (string, bool) {
	if s.form == nil {
		return "", false
	}
	a, ok := s.form.Attrs.Get(key)
	if !ok || a == nil || a.Main {
		return "", false
	}
	if a.Title != "" {
		return a.Title, true
	}
	n := a.Name
	if n == "" || n == base.NoName {
		n = key
	}
	return humanize(n), true
}

// enumValue – enum_value: значение перечисления синонимом (нет – имя словами).
func (s *Say) enumValue(enum, value string) string {
	for _, p := range s.enumValues(enum) {
		if p[0] == meta.NoName {
			py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
		}
		if py.Lower(p[0]) == py.Lower(value) {
			if p[1] != "" {
				return p[1]
			}
			break
		}
	}
	return humanize(value)
}

// attrRef – attr_ref: реквизит объекта или формы словами («Склад»); ok=false – не реквизит.
func (s *Say) attrRef(e any) (string, bool) {
	switch tk(e) {
	case "n":
		k := ts(e, 1)
		if s.kind == "object" {
			if t, ok := s.objAttr(k); ok {
				return "«" + t + "»", true
			}
		}
		if s.kind == "form" {
			if t, ok := s.formAttr(k); ok {
				return "«" + t + "»", true
			}
		}
		if s.derived[k] {
			h := humanize(ts(e, 2))
			return "«" + upFirst(h) + "»", true
		}
	case "m":
		b := tt(e, 1)
		k := ts(e, 2)
		if tk(b) == "n" && slices.Contains([]string{"объект", "object", "этотобъект", "thisobject"}, ts(b, 1)) {
			if t, ok := s.objAttr(k); ok {
				return "«" + t + "»", true
			}
		}
		if tk(b) == "m" && (ts(b, 2) == "объект" || ts(b, 2) == "object") {
			if t, ok := s.objAttr(k); ok {
				return "«" + t + "»", true
			}
		}
		if tk(b) == "n" && slices.Contains([]string{"форма", "этаформа", "thisform", "form"}, ts(b, 1)) {
			if t, ok := s.formAttr(k); ok {
				return "«" + t + "»", true
			}
		}
	default:
		tt(e, 0)
	}
	return "", false
}

// enumRef – enum_ref: значение перечисления синонимом – Перечисления.Имя.Значение и ПредопределенноеЗначение(
// "Перечисление.Имя.Значение").
func (s *Say) enumRef(e any) (string, bool) {
	k := tk(e)
	if k == "" {
		tt(e, 0)
	}
	if k == "m" && tk(tt(e, 1)) == "m" && tk(tt(tt(e, 1), 1)) == "n" &&
		(ts(tt(tt(e, 1), 1), 1) == "перечисления" || ts(tt(tt(e, 1), 1), 1) == "enums") {
		return "«" + s.enumValue(ts(tt(e, 1), 3), ts(e, 3)) + "»", true
	}
	if k == "f" && tk(tt(e, 1)) == "n" &&
		(ts(tt(e, 1), 1) == "предопределенноезначение" || ts(tt(e, 1), 1) == "predefinedvalue") {
		if a0, ok := firstStrArg(e); ok {
			parts := strings.Split(a0, ".")
			if len(parts) == 3 && (py.Lower(parts[0]) == "перечисление" || py.Lower(parts[0]) == "enum") {
				return "«" + s.enumValue(parts[1], parts[2]) + "»", true
			}
		}
	}
	return "", false
}

// firstStrArg – e[2] and e[2][0] and e[2][0][0] == "c" and isinstance(e[2][0][1], str): строка первого аргумента.
func firstStrArg(e any) (string, bool) {
	as := items(tt(e, 2))
	if len(as) == 0 || !truthy(as[0]) || tk(as[0]) != "c" {
		return "", false
	}
	v, ok := tt(as[0], 1).(string)
	return v, ok
}

// ref – данные словами: «Реквизит», «Значение перечисления», элемент «...»; ok=false – не данные.
func (s *Say) ref(e any) (string, bool) {
	r, ok := s.attrRef(e)
	if !ok {
		r, ok = s.enumRef(e)
	}
	if !ok && tk(e) == "m" && tk(tt(e, 1)) == "n" && (ts(tt(e, 1), 1) == "элементы" || ts(tt(e, 1), 1) == "items") &&
		s.form != nil {
		t := ""
		if it, has := s.form.Items.Get(ts(e, 2)); has && it != nil {
			t = it.Title
		}
		if t == "" {
			t = humanize(ts(e, 3))
		}
		r, ok = "элемент «"+t+"»", true
	}
	if ok {
		s.hits++
	}
	return r, ok
}

// platform – функция платформы словами («текущая дата»); ok=false – не она.
func (s *Say) platform(e any) (string, bool) {
	if truthy(e) && tk(e) == "f" && tk(tt(e, 1)) == "n" {
		if v, ok := platformValues[ts(tt(e, 1), 1)]; ok {
			s.hits++
			return v, true
		}
	}
	return "", false
}

// isValue – выражение – само значение (константа или значение перечисления).
func (s *Say) isValue(e any) bool {
	if e == nil {
		return false
	}
	if tk(e) == "c" {
		return true
	}
	_, ok := s.enumRef(e)
	return ok
}

// value – значение выражения словами; чего не назвать – код в «».
func (s *Say) value(e any) string {
	if e == nil {
		return "пусто"
	}
	if tk(e) == "f" && tk(tt(e, 1)) == "m" && (ts(tt(e, 1), 2) == "пустаяссылка" || ts(tt(e, 1), 2) == "emptyref") &&
		!truthy(tt(e, 2)) {
		s.hits++
		return "пусто"
	}
	if tk(e) == "c" {
		switch v := tt(e, 1).(type) {
		case bool:
			if v {
				return "да"
			}
			return "нет"
		case nil:
			return "пусто"
		case string:
			return "«" + v + "»"
		default:
			return pyStr(v)
		}
	}
	if r, ok := s.ref(e); ok {
		return r
	}
	if r, ok := s.platform(e); ok {
		return r
	}
	if fo, ok := s.fo(e); ok {
		a0, _ := firstStrArg(e)
		v := s.foValues[py.Lower(a0)]
		tail := ""
		if vs, isS := v.(string); isS {
			tail = map[string]string{"Истина": " (включена)", "Ложь": " (выключена)"}[vs]
		}
		return "опция «" + fo + "»" + tail
	}
	return "«" + CodeText(e) + "»"
}

// fo – ПолучитьФункциональнуюОпцию("Имя") → синоним опции; ok=false – не она.
func (s *Say) fo(e any) (string, bool) {
	if truthy(e) && tk(e) == "f" && tk(tt(e, 1)) == "n" &&
		(ts(tt(e, 1), 1) == "получитьфункциональнуюопцию" || ts(tt(e, 1), 1) == "getfunctionaloption") {
		if name, ok := firstStrArg(e); ok {
			s.hits++
			if v, has := s.foSyn[py.Lower(name)]; has && truthy(v) {
				return pyStr(v), true
			}
			return humanize(name), true
		}
	}
	return "", false
}

// cond – условие словами; neg – его отрицание (невзятая ветка).
func (s *Say) cond(e any, neg bool) string {
	k := tk(e)
	if k == "" {
		tt(e, 0)
	}
	if k == "not" {
		return s.cond(tt(e, 1), !neg)
	}
	if k == "and" || k == "or" {
		word := "или"
		if (k == "and") != neg {
			word = "и"
		}
		var parts []string
		for _, x := range []any{tt(e, 1), tt(e, 2)} {
			t := s.cond(x, neg)
			if xk := tk(x); (xk == "and" || xk == "or") && xk != k {
				t = "(" + t + ")"
			}
			parts = append(parts, t)
		}
		return strings.Join(parts, " "+word+" ")
	}
	if fo, ok := s.fo(e); ok {
		if neg {
			return "опция «" + fo + "» выключена"
		}
		return "опция «" + fo + "» включена"
	}
	if k == "f" && tk(tt(e, 1)) == "n" && (ts(tt(e, 1), 1) == "значениезаполнено" || ts(tt(e, 1), 1) == "valueisfilled") &&
		truthy(tt(e, 2)) {
		a0 := items(tt(e, 2))[0]
		if truthy(a0) {
			if r, ok := s.attrRef(a0); ok && r == "«"+stdAttrs["ссылка"]+"»" {
				s.hits++
				if neg {
					return s.what + " ещё не записан"
				}
				return s.what + " записан"
			}
		}
		if neg {
			return s.value(a0) + " не заполнено"
		}
		return s.value(a0) + " заполнено"
	}
	if k == "op" {
		op := ts(e, 1)
		if neg {
			n, ok := sayNegOps[op]
			if !ok {
				py.Throw("KeyError", py.ReprStr(op))
			}
			op = n
		}
		a, b := s.value(tt(e, 2)), s.value(tt(e, 3))
		if (b == "да" || b == "нет") && (op == "=" || op == "<>") {
			if (b == "да") == (op == "=") {
				return a + " – да"
			}
			return a + " – нет"
		}
		w, ok := sayOps[op]
		if !ok {
			py.Throw("KeyError", py.ReprStr(op))
		}
		return a + " " + w + " " + b
	}
	if r, ok := s.ref(e); ok {
		if neg {
			return r + " – нет"
		}
		return r + " – да"
	}
	if neg {
		return "не «" + CodeText(e) + "»"
	}
	return "«" + CodeText(e) + "»"
}

// saidPart – часть условия словами: текст и про данные ли.
type saidPart struct {
	text string
	data bool
}

// conds – условие по частям «и»: [(текст, про данные ли)].
func (s *Say) conds(e any, neg bool) []saidPart {
	k := tk(e)
	if k == "" {
		tt(e, 0)
	}
	if k == "not" {
		return s.conds(tt(e, 1), !neg)
	}
	if (k == "and" && !neg) || (k == "or" && neg) {
		return append(s.conds(tt(e, 1), neg), s.conds(tt(e, 2), neg)...)
	}
	t, d := s.said(func() string { return s.cond(e, neg) })
	return []saidPart{{t, d}}
}

// said – (текст, про данные ли): выражение словами и назвало ли оно хоть одни данные.
func (s *Say) said(f func() string) (string, bool) {
	before := s.hits
	text := f()
	return text, s.hits > before
}

// assignedNames – assigned_names: переменные, которые процедура присваивает, – в нижнем регистре.
func assignedNames(body any) map[string]bool {
	out := map[string]bool{}
	walkStmts(body, nil, func(st any, _ []any) {
		if tk(st) == "set" && tk(tt(st, 1)) == "n" {
			out[ts(tt(st, 1), 1)] = true
		}
	})
	return out
}

// derivedNames – derived_names: переменные процедуры, которым присвоен результат вызова функции.
func derivedNames(body any) map[string]bool {
	out := map[string]bool{}
	var walk func(block any)
	walk = func(block any) {
		for _, st := range items(block) {
			if !truthy(st) {
				continue
			}
			switch tk(st) {
			case "set":
				if tk(tt(st, 1)) == "n" && tt(st, 2) != nil && tk(tt(st, 2)) == "f" {
					out[ts(tt(st, 1), 1)] = true
				}
			case "if":
				for _, br := range items(tt(st, 1)) {
					walk(tt(br, 1))
				}
				walk(tt(st, 2))
			case "each", "for", "while":
				walk(loopBody(st))
			case "try":
				walk(tt(st, 1))
				walk(tt(st, 2))
			}
		}
	}
	walk(body)
	return out
}

// pathCond – условие пути словами: {"text", "data"}.
func pathCond(t string, d bool) D { return newD("text", t, "data", d) }

// PathConditions – path_conditions: условия пути к оператору (внешние – первыми); у ветки ИначеЕсли и Иначе – и
// невзятые ветки цепочки.
func PathConditions(path []any, say *Say) []D {
	var out []D
	for _, step := range path[:max(len(path)-1, 0)] {
		if tk(step) == "if" {
			s, i := tt(step, 1), jint(tt(step, 2))
			brs := items(tt(s, 1))
			upto := brs
			if i >= 0 {
				upto = brs[:min(i, len(brs))]
			}
			for _, br := range upto {
				for _, p := range say.conds(tt(br, 0), true) {
					out = append(out, pathCond(p.text, p.data))
				}
			}
			if i >= 0 {
				for _, p := range say.conds(tt(brs[i], 0), false) {
					out = append(out, pathCond(p.text, p.data))
				}
			}
			continue
		}
		s := tt(step, 1)
		switch tk(s) {
		case "each":
			t, d := say.said(func() string { return say.value(tt(s, 2)) })
			out = append(out, pathCond("для каждого элемента "+t, d))
		case "while":
			t, d := say.said(func() string { return say.cond(tt(s, 1), false) })
			out = append(out, pathCond("пока "+t, d))
		}
	}
	return out
}

// alternatives – что то же поле получает в соседних ветках ближайшего «Если» над строкой: [{"when", "value",
// "data"}].
func alternatives(path []any, target any, say *Say) L {
	var ifs []any
	for _, st := range path[:max(len(path)-1, 0)] {
		if tk(st) == "if" {
			ifs = append(ifs, st)
		}
	}
	out := newL()
	if len(ifs) == 0 {
		return out
	}
	last := ifs[len(ifs)-1]
	s, i := tt(last, 1), jint(tt(last, 2))
	tcode := py.Lower(CodeText(target))
	brs := items(tt(s, 1))
	js := make([]int, 0, len(brs)+1)
	for j := range brs {
		js = append(js, j)
	}
	if truthy(tt(s, 2)) {
		js = append(js, -1)
	}
	for _, j := range js {
		if j == i {
			continue
		}
		var blk any
		if j >= 0 {
			blk = tt(brs[j], 1)
		} else {
			blk = tt(s, 2)
		}
		for _, st := range items(blk) {
			if truthy(st) && tk(st) == "set" && py.Lower(CodeText(tt(st, 1))) == tcode {
				v, d := say.said(func() string { return say.value(tt(st, 2)) })
				w, wd := "иначе", true
				if j >= 0 {
					w, wd = say.said(func() string { return say.cond(tt(brs[j], 0), false) })
				}
				data := d && wd
				if data && !say.isValue(tt(st, 2)) {
					_, data = say.attrRef(tt(st, 2))
				}
				out.Append(newD("when", w, "value", v, "data", data))
				break
			}
		}
	}
	return out
}

// ---------- журнал ----------

// Journal – журнал этапов с индексами: события и чтения по вызову, дети, возвраты потока, откаченные вызовы.
type Journal struct {
	J                                 D
	Proc, Parent, Line, Maybe, Status []int
	StageOf                           []int
	Events                            []any
	ByCall, Kids                      map[int][]int
	Reads                             map[int][]any
	Ret                               map[int]any
	FoValues                          D
	Rolled                            map[int]bool
	foreign                           map[int]bool
}

// NotRun – сценарий не исполнен: журнала этапов нет (logic.NotRun).
const NotRun = "NotRun"

func ints(v any) []int {
	xs := items(v)
	out := make([]int, len(xs))
	for i, x := range xs {
		out[i] = jint(x)
	}
	return out
}

// NewJournal – Journal(j): журнала нет – исключение NotRun «журнала этапов нет».
func NewJournal(j D) *Journal {
	if j == nil || !truthy(get(j, "calls")) {
		py.Throw(NotRun, "журнала этапов нет")
	}
	c := idx(j, "calls").(D)
	jr := &Journal{J: j, Proc: ints(idx(c, "proc")), Parent: ints(idx(c, "parent")), Line: ints(idx(c, "line")),
		Maybe: ints(idx(c, "maybe")), Status: ints(idx(c, "status")), Events: items(idx(j, "events")),
		ByCall: map[int][]int{}, Kids: map[int][]int{}, Reads: map[int][]any{}, Ret: map[int]any{},
		FoValues: newD(), Rolled: map[int]bool{}, foreign: map[int]bool{}}
	if st := get(c, "stage"); truthy(st) {
		jr.StageOf = ints(st)
	} else {
		jr.StageOf = make([]int, len(jr.Proc))
		for i := range jr.StageOf {
			jr.StageOf[i] = -1
		}
	}
	for n, e := range jr.Events {
		c := jint(at(e, 0))
		jr.ByCall[c] = append(jr.ByCall[c], n)
	}
	for i, p := range jr.Parent {
		jr.Kids[p] = append(jr.Kids[p], i)
	}
	for _, r := range items(get(j, "reads")) {
		c := jint(at(r, 0))
		jr.Reads[c] = append(jr.Reads[c], r)
	}
	for _, x := range items(get(orD(get(j, "flow")), "ret")) {
		jr.Ret[jint(at(x, 0))] = at(x, 1)
	}
	for _, r := range items(get(j, "reads")) {
		if pyEq(at(r, 1), "fo") {
			jr.FoValues.Set(strOf(at(r, 3)), at(r, 5))
		}
	}
	rb := -1
	for i, s := range items(idx(j, "status")) {
		if pyEq(s, "rollback") {
			rb = i
			break
		}
	}
	for i := range jr.Proc {
		p := jr.Parent[i]
		if jr.Status[i] == rb || (p >= 0 && jr.Rolled[p]) {
			jr.Rolled[i] = true
		}
	}
	return jr
}

// event – поля события журнала: [вызов, этап, вид, строка, под неизвестным условием, данные].
func evCall(e any) int    { return jint(at(e, 0)) }
func evStage(e any) int   { return jint(at(e, 1)) }
func evKind(e any) string { s, _ := at(e, 2).(string); return s }
func evLine(e any) int    { return jint(at(e, 3)) }
func evMaybe(e any) bool  { return truthy(at(e, 4)) }
func evData(e any) D      { d, _ := at(e, 5).(D); return d }

// modInfo – модуль вызова: имя, вид, процедура, строка объявления (nil – None), расширение.
type modInfo struct {
	mod, kind, name string
	decl            any
	ext             string
}

// module – (имя модуля, вид, процедура, строка объявления, расширение).
func (jr *Journal) module(call int) modInfo {
	p := at(idx(jr.J, "procs"), jr.Proc[pyI(call, len(jr.Proc))]) // вызов -1 – последний, как индекс Python
	m := at(idx(jr.J, "modules"), jint(at(p, 0)))
	return modInfo{mod: strOf(at(m, 0)), kind: strOf(at(m, 1)), name: strOf(at(p, 1)), decl: at(p, 2),
		ext: strOf(at(p, 3))}
}

// declInt – строка объявления числом (None – TypeError, как decl - 2 у Python).
func declInt(v any) int {
	if v == nil {
		py.Throw("TypeError", "unsupported operand type(s) for -: 'NoneType' and 'int'")
	}
	return jint(v)
}

// foreignObject – foreign_object: вызов исполняется в модуле объекта чужого объекта (сам или выше по цепочке).
func (jr *Journal) foreignObject(call int, own string) bool {
	var path []int
	for call >= 0 {
		if _, ok := jr.foreign[call]; ok {
			break
		}
		path = append(path, call)
		call = jr.Parent[call]
	}
	hit := jr.foreign[call]
	for i := len(path) - 1; i >= 0; i-- {
		c := path[i]
		mi := jr.module(c)
		hit = hit || (mi.kind == "object" && own != "" && !strings.HasPrefix(mi.mod, own))
		jr.foreign[c] = hit
	}
	return hit
}

// where – «Модуль формы, Процедура» / «Модуль.Процедура» и строка.
func (jr *Journal) where(call int, line any) string {
	mi := jr.module(call)
	s := mi.mod + "." + mi.name
	if mi.kind == "form" {
		s = "Модуль формы, " + mi.name
	}
	if truthy(line) {
		s += ", стр. " + pyStr(line)
	}
	return s
}

// stage – этап журнала по номеру (nil – нет).
func (jr *Journal) stage(si int) D {
	if si < 0 {
		return nil
	}
	return asD(at(idx(jr.J, "stages"), si))
}

// underWrite – этап внутри записи (родитель «Запись» платформы).
func (jr *Journal) underWrite(si any) bool {
	for si != nil && jint(si) >= 0 {
		s := asD(at(idx(jr.J, "stages"), jint(si)))
		if pyEq(idx(s, "name"), writeStage[0]) && pyEq(idx(s, "kind"), writeStage[1]) {
			return true
		}
		si = get(s, "parent")
	}
	return false
}

// decisionInputs – decision_inputs: входы решений в поддереве вызова (вид, ключ, имя, значение) без повторов, в
// порядке обхода; fn=false – хватит.
func (jr *Journal) decisionInputs(call, limit int, fn func(x []any) bool) {
	seen := map[string]bool{}
	stack, n := []int{call}, 0
	for len(stack) > 0 && n < limit {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n++
		if jr.Rolled[c] {
			continue
		}
		for _, k := range jr.ByCall[c] {
			e := jr.Events[k]
			if evKind(e) != "decision" {
				continue
			}
			for _, x := range items(get(evData(e), "in")) {
				xs := items(x)
				if len(xs) != 4 {
					py.Throw("ValueError", "too many values to unpack (expected 4)")
				}
				key := keyOf(Tuple{xs[0], xs[1]})
				if !seen[key] {
					seen[key] = true
					if !fn(xs) {
						return
					}
				}
			}
		}
		kids := jr.Kids[c]
		for i := len(kids) - 1; i >= 0; i-- {
			stack = append(stack, kids[i])
		}
	}
}

// subtree – таблицы запросов и опции, прочитанные в поддереве вызова.
func (jr *Journal) subtree(call, limit int) ([]string, []string) {
	var tables, fos []string
	stack, n := []int{call}, 0
	for len(stack) > 0 && n < limit {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n++
		if jr.Rolled[c] {
			continue
		}
		for _, k := range jr.ByCall[c] {
			e := jr.Events[k]
			if evKind(e) == "query" {
				for _, t := range items(get(evData(e), "tables")) {
					if s := strOf(t); !slices.Contains(tables, s) {
						tables = append(tables, s)
					}
				}
			}
		}
		for _, r := range jr.Reads[c] {
			if pyEq(at(r, 1), "fo") {
				if s := strOf(at(r, 3)); !slices.Contains(fos, s) {
					fos = append(fos, s)
				}
			}
		}
		stack = append(stack, jr.Kids[c]...)
	}
	return tables, fos
}

// namedInputs – named_inputs: входы решений поддерева вызова, которые объяснение называет: реквизиты объекта и опции,
// первые limit – [(вид, ключ, имя, значение)].
func namedInputs(jr *Journal, call int, attrs map[string]*meta.Attr, limit int) [][]any {
	var out [][]any
	jr.decisionInputs(call, 3000, func(x []any) bool {
		if len(out) >= limit {
			return false
		}
		kind, _ := x[0].(string)
		key, _ := x[1].(string)
		_, isAttr := attrs[key]
		_, isStd := stdAttrs[key]
		if kind == "fo" || (kind == "attr" && (isAttr || isStd)) {
			out = append(out, x)
		}
		return true
	})
	return out
}

var (
	reNumText  = pyre.MustCompile(`-?\d+(?:[.,]\d+)?`, 0)
	reEnumType = pyre.MustCompile(`(?:cfg:)?EnumRef\.(.+)$`, 0)
	reWord     = pyre.MustCompile(`\w+`, 0)
	reIdent    = pyre.MustCompile(`[A-Za-zА-Яа-яЁё_]\w*`, 0)
)

// valueText – _value_text: значение журнала словами; ok=false – неизвестно (None).
func valueText(v any, attr *meta.Attr, say *Say) (string, bool) {
	if v == nil || pyEq(v, "неизвестно") {
		return "", false
	}
	s, isS := v.(string)
	if !isS { // не строка: сравнения со строками ложны, re.fullmatch – TypeError
		py.Throw("TypeError", "expected string or bytes-like object, got '"+typeName(v)+"'")
	}
	switch s {
	case "пустая ссылка", "пустая дата", "«»", "", "Неопределено":
		return "пусто", true
	case "заполнено":
		return "заполнено", true
	case "Истина":
		return "да", true
	case "Ложь":
		return "нет", true
	}
	if reNumText.FullMatch(s) != nil {
		return s, true
	}
	t := ""
	if attr != nil && len(attr.Types) > 0 {
		t = attr.Types[0]
	}
	if m := reEnumType.Match(t); m != nil && reWord.FullMatch(s) != nil {
		return "«" + say.enumValue(m.Group(1), s) + "»", true
	}
	if reIdent.FullMatch(s) != nil {
		return "«" + humanize(s) + "»", true
	}
	if strings.HasPrefix(s, "«") {
		return s, true
	}
	return "«" + s + "»", true
}

var reEnumFill = pyre.MustCompile(`Enum\.(\w+)\.EnumValue\.(\w+)$`, 0)

// fillText – _fill_text: значение заполнения метаданных словами; ok=false – нет.
func fillText(f *meta.Fill, say *Say) (string, bool) {
	if f == nil {
		return "", false
	}
	switch f.Type {
	case "boolean":
		if f.Text == "true" {
			return "да", true
		}
		return "нет", true
	case "DesignTimeRef":
		if m := reEnumFill.Match(f.Text); m != nil {
			return "«" + say.enumValue(m.Group(1), m.Group(2)) + "»", true
		}
		return "«" + humanize(f.Text[strings.LastIndexByte(f.Text, '.')+1:]) + "»", true
	}
	return "«" + f.Text + "»", true
}

// Synonyms – синонимы объектов конфигурации: (Type, Name) → синоним.
type Synonyms = *py.Dict[source.Object, string]

// tableText – _table_text: «Справочник.Склады» → «справочник «Склады»»; ok=false – не таблица объекта.
func tableText(t string, syn Synonyms) (string, bool) {
	parts := strings.Split(t, ".")
	if len(parts) < 2 {
		return "", false
	}
	w, ok := kindWords[parts[0]]
	if !ok {
		return "", false
	}
	tp, has := source.RuTypes.Get(parts[0])
	if !has {
		tp = parts[0]
	}
	s := ""
	if syn != nil {
		s, _ = syn.Get(source.Object{Type: tp, Name: parts[1]})
	}
	if s == "" {
		s = humanize(parts[1])
	}
	return w + " «" + s + "»", true
}

func tablesText(tables []string, syn Synonyms) L {
	out := newL()
	for _, t := range tables {
		if x, ok := tableText(t, syn); ok {
			out.Append(x)
		}
	}
	if out.Len() > maxTables {
		*out = (*out)[:maxTables]
	}
	return out
}

// formField – поле формы с данными: элемент ("" – нет на форме), «объект» | «форма», реквизит, заголовок элемента.
type formField struct {
	element    string
	hasElement bool
	of, name   string
	title      string
}

// formFields – form_fields: поля формы с данными по порядку Form.xml, по одному на реквизит.
func formFields(form *base.FormModel, m *meta.Meta) []formField {
	var out []formField
	seen := map[[2]string]bool{}
	tsKeys := map[string]bool{}
	if m != nil && m.TS != nil {
		for n := range m.TS.All() {
			tsKeys[py.Lower(n)] = true
		}
	}
	if form == nil {
		return out
	}
	for _, it := range form.Items.Values() {
		dp, _ := it.XML.Get("DataPath")
		dp = py.Strip(dp)
		head, rest, dot := strings.Cut(dp, ".")
		var of, name string
		switch {
		case dot && (py.Lower(head) == "объект" || py.Lower(head) == "object") && rest != "" &&
			!strings.Contains(rest, ".") && !tsKeys[py.Lower(rest)]:
			of, name = "объект", rest
			if v, ok := stdEN[py.Lower(rest)]; ok {
				name = v
			}
		case dp != "" && !dot:
			fa, ok := form.Attrs.Get(py.Lower(dp))
			if !ok || fa.Main || len(fa.Cols) > 0 {
				continue
			}
			of, name = "форма", dp
		default:
			continue
		}
		k := [2]string{of, py.Lower(name)}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, formField{element: it.Name, hasElement: true, of: of, name: name, title: it.Title})
	}
	return out
}

// SrcFn – текст модуля журнала: вид (form, common, object, manager), имя модуля журнала, расширение; ok=false – None.
type SrcFn func(kind, mod, ext string) (string, bool)

// codeMod – разбор модуля: текст (hasText=false – None) и модуль (nil – None).
type codeMod struct {
	text    string
	hasText bool
	m       *fmodule
}

// Code – код конфигурации к журналу: разбор процедуры вызова, её параметры, свой модуль или чужой, смысл источника,
// откуда чужую процедуру вызвал свой модуль.
type Code struct {
	jr         *Journal
	src        SrcFn
	meta       *meta.Meta
	form       *base.FormModel
	foSyn      D
	enumValues EnumValuesFn
	own        string // "" – None
	parsed     map[[3]string]codeMod
}

// NewCode – Code(jr, src, meta, form, fo_syn, enum_values, own).
func NewCode(jr *Journal, src SrcFn, m *meta.Meta, form *base.FormModel, foSyn D, enumValues EnumValuesFn,
	own string) *Code {
	return &Code{jr: jr, src: src, meta: m, form: form, foSyn: foSyn, enumValues: enumValues, own: own,
		parsed: map[[3]string]codeMod{}}
}

// moduleAST – (текст, разбор модуля | nil) – раз на модуль.
func (cd *Code) moduleAST(mod, kind, ext string) codeMod {
	key := [3]string{mod, kind, ext}
	got, ok := cd.parsed[key]
	if !ok {
		text, has := cd.src(kind, mod, ext)
		got = codeMod{text: text, hasText: has}
		if has && text != "" {
			got.m = newFModule(text, mod)
		}
		cd.parsed[key] = got
	}
	return got
}

// procAST – (текст модуля, тело процедуры вызова | nil).
func (cd *Code) procAST(call int) (string, L) {
	mi := cd.jr.module(call)
	cm := cd.moduleAST(mi.mod, mi.kind, mi.ext)
	p := cm.m.proc(py.Lower(mi.name))
	if p == nil {
		return cm.text, nil
	}
	_, body, ok := p.ast()
	if !ok {
		return cm.text, nil
	}
	return cm.text, body
}

var (
	reParams = pyre.MustCompile(`\(([^)]*)\)`, 0)
	reByVal  = pyre.MustCompile(`^(?:Знач|Val)\s+`, pyre.I)
)

// procParams – параметры процедуры вызова, как написаны в заголовке: [(имя, по значению, по умолчанию)]; nil – None.
func (cd *Code) procParams(call int) []Tuple {
	mi := cd.jr.module(call)
	cm := cd.moduleAST(mi.mod, mi.kind, mi.ext)
	p := cm.m.proc(py.Lower(mi.name))
	if p == nil {
		return nil
	}
	var names []string
	if h := reParams.Search(p.Text); h != nil && py.Strip(h.Group(1)) != "" {
		for _, x := range strings.Split(h.Group(1), ",") {
			n, _, _ := strings.Cut(x, "=")
			names = append(names, reByVal.Sub("", py.Strip(n), 1))
		}
	}
	params, _, ok := p.ast()
	if !ok {
		return nil
	}
	out := []Tuple{}
	for i, prm := range items(params) {
		n := ""
		if i < len(names) {
			n = names[i]
		} else if i >= len(names)+99 {
			break
		}
		if n == "" {
			n = ts(prm, 0)
		}
		out = append(out, Tuple{n, tt(prm, 1), tt(prm, 2)})
	}
	return out
}

// isOwn – свой модуль: модуль формы или модуль объекта и менеджера объекта сценария.
func (cd *Code) isOwn(call int) bool {
	mi := cd.jr.module(call)
	return mi.kind == "form" || (cd.own != "" && (mi.kind == "object" || mi.kind == "manager") &&
		strings.HasPrefix(mi.mod, cd.own))
}

// sourceDoc – смысл источника: комментарий его процедуры; у обёртки без комментария – того, чей результат она вернула.
func (cd *Code) sourceDoc(call, depth int) string {
	text, _ := cd.procAST(call)
	doc := DocText(DocComment(text, declInt(cd.jr.module(call).decl)))
	if doc != "" || depth >= 2 {
		return doc
	}
	for _, c := range items(cd.jr.Ret[call]) {
		if d := cd.sourceDoc(jint(c), depth+1); d != "" {
			return d
		}
	}
	return ""
}

// ownCall – ближайший свой вызов над чужим: (свой вызов, его ребёнок на пути вниз); ok=false – выше только чужое.
func (cd *Code) ownCall(call int) (int, int, bool) {
	child, a := call, cd.jr.Parent[pyI(call, len(cd.jr.Parent))]
	for a >= 0 && !cd.isOwn(a) {
		child, a = a, cd.jr.Parent[a]
	}
	return a, child, a >= 0
}

// entry – чужая процедура: откуда её вызвал свой модуль – {"where", "conditions"}; nil – свой или не найдено.
func (cd *Code) entry(call int) D {
	a, child, ok := cd.ownCall(call)
	if !ok {
		return nil
	}
	mi := cd.jr.module(a)
	say := NewSay(mi.kind, cd.meta, cd.form, cd.foSyn, cd.enumValues, nil, nil)
	_, body := cd.procAST(a)
	var path []any
	if body != nil {
		path = FindPath(body, cd.jr.Line[child])
	}
	conds := newL()
	if path != nil {
		for _, c := range PathConditions(path, say) {
			if truthy(get(c, "data")) {
				conds.Append(c)
			}
		}
	}
	return newD("where", cd.jr.where(a, cd.jr.Line[child]), "conditions", conds)
}

// ---------- объяснение ----------

// ExplainOpts – входы explain: журнал этапов (с потоком данных), код, метаданные объекта, форма, синонимы опций,
// значения перечислений, синонимы объектов, поля (nil – все), префикс своих модулей, видимость после сценария,
// автонумерация, изменённые пользователем поля, «Авто время» формы нового документа (nil – не новый документ).
type ExplainOpts struct {
	J          D
	Src        SrcFn
	Meta       *meta.Meta
	Form       *base.FormModel
	FoSyn      D
	EnumValues EnumValuesFn
	Synonyms   Synonyms
	Fields     []string
	Own        string
	Visible    D
	Autonumber bool
	Changes    any
	NewDoc     any
}

// Explain – explain: журнал этапов → объяснения полей: [{field, title, data, of, on_form, hidden, value, default,
// platform, chosen, steps, text}].
func Explain(o ExplainOpts) L {
	jr := NewJournal(o.J)
	cd := NewCode(jr, o.Src, o.Meta, o.Form, o.FoSyn, o.EnumValues, o.Own)
	foreign := func(e any) bool {
		return pyEq(get(evData(e), "of"), "объект") && evCall(e) >= 0 && jr.foreignObject(evCall(e), o.Own)
	}
	fields := formFields(o.Form, o.Meta)
	seen := map[[2]string]bool{}
	for _, f := range fields {
		seen[[2]string{f.of, py.Lower(f.name)}] = true
	}
	attrsLower := map[string]bool{}
	if o.Meta != nil && o.Meta.Attrs != nil {
		for n := range o.Meta.Attrs.All() {
			attrsLower[py.Lower(n)] = true
		}
	}
	for k := range stdAttrs {
		attrsLower[k] = true
	}
	for _, e := range jr.Events {
		n := ""
		if evKind(e) == "attr" {
			n = py.Lower(strOf(getOr(evData(e), "name", "")))
		}
		if n != "" && pyEq(idx(evData(e), "of"), "объект") && attrsLower[n] && !seen[[2]string{"объект", n}] &&
			!foreign(e) {
			seen[[2]string{"объект", n}] = true
			fields = append(fields, formField{of: "объект", name: strOf(idx(evData(e), "name"))})
		}
	}
	var want map[string]bool
	if len(o.Fields) > 0 {
		want = map[string]bool{}
		for _, x := range o.Fields {
			want[py.Lower(x)] = true
		}
	}
	sayObj := NewSay("object", o.Meta, o.Form, o.FoSyn, o.EnumValues, nil, nil)
	out := newL()
	for _, fl := range fields {
		element, of, name, elTitle := fl.element, fl.of, fl.name, fl.title
		if want != nil && !want[py.Lower(name)] && !want[py.Lower(element)] {
			continue
		}
		var attr *meta.Attr
		if of == "объект" {
			attr = sayObj.attrs[py.Lower(name)]
		}
		var ownTitle string
		if of == "объект" {
			if attr != nil && attr.Synonym != "" {
				ownTitle = attr.Synonym
			} else {
				ownTitle = stdAttrs[py.Lower(name)]
			}
		} else {
			ownTitle, _ = sayObj.formAttr(py.Lower(name))
		}
		short := elTitle == "" || py.Len(stripChars(elTitle, " .:")) <= 3 || isLowerStr(first(py.Strip(elTitle)))
		title := elTitle
		if short {
			title = ownTitle
		}
		if title == "" {
			title = elTitle
		}
		if title == "" {
			title = humanize(name)
		}
		steps := newL()
		keys := map[string]D{}
		for n, e := range jr.Events {
			d := evData(e)
			if evKind(e) != "attr" || !pyEq(idx(d, "of"), of) || py.Lower(strOf(idx(d, "name"))) != py.Lower(name) {
				continue
			}
			call := evCall(e)
			if call < 0 || jr.Rolled[call] || foreign(e) {
				continue
			}
			mi := jr.module(call)
			text, body := cd.procAST(call)
			say := NewSay(mi.kind, o.Meta, o.Form, o.FoSyn, o.EnumValues, jr.FoValues, derivedNames(body))
			var path []any
			if truthy(body) {
				path = FindPath(body, evLine(e))
			}
			var stmt any
			if len(path) > 0 {
				stmt = path[len(path)-1]
			}
			var valueExpr, callExpr any
			if stmt != nil && tk(stmt) == "set" {
				valueExpr = tt(stmt, 2)
			}
			if valueExpr != nil && tk(valueExpr) == "f" {
				callExpr = valueExpr
			} else if stmt != nil && tk(stmt) == "call" {
				callExpr = tt(stmt, 1)
			}
			var direct []int
			for _, c := range jr.Kids[call] {
				if jr.Line[c] == evLine(e) {
					direct = append(direct, c)
				}
			}
			var cs []int
			for _, c := range append(ints(get(d, "from")), direct...) {
				if !slices.Contains(cs, c) {
					cs = append(cs, c)
				}
			}
			sort.SliceStable(cs, func(a, b int) bool {
				da, db := slices.Contains(direct, cs[a]), slices.Contains(direct, cs[b])
				if da != db {
					return da
				}
				return cs[a] < cs[b]
			})
			sources := newL()
			for _, c := range cs {
				if jr.Rolled[c] {
					continue
				}
				tables, fos := jr.subtree(c, 3000)
				opts := newL()
				for _, f := range fos {
					if v := get(o.FoSyn, f); truthy(v) {
						opts.Append(v)
					} else {
						opts.Append(humanize(f))
					}
				}
				sources.Append(newD("where", jr.where(c, nil), "doc", cd.sourceDoc(c, 0),
					"direct", slices.Contains(direct, c), "maybe", jr.Maybe[c] != 0,
					"tables", tablesText(tables, o.Synonyms), "options", opts))
			}
			mine := cd.isOwn(call)
			args := newL()
			if callExpr != nil && len(direct) > 0 {
				params := cd.procParams(direct[0])
				c0 := direct[0]
				describe := func(pname string) string {
					for _, c := range append([]int{c0}, ints(jr.Ret[c0])...) {
						t, _ := cd.procAST(c)
						if d := ParamDoc(t, declInt(jr.module(c).decl), pname); d != "" {
							return d
						}
					}
					return ""
				}
				if len(params) > 0 {
					skip := ""
					if stmt != nil && tk(stmt) == "set" {
						skip = py.Lower(CodeText(tt(stmt, 1)))
					}
					args = callArgs(callExpr, params, say, skip, describe)
				}
			}
			var setText any
			if valueExpr != nil {
				_, plat := "", false
				isV := say.isValue(valueExpr)
				if !isV {
					_, plat = say.platform(valueExpr)
				}
				if isV || plat {
					setText = say.value(valueExpr)
				} else if r, ok := say.attrRef(valueExpr); ok {
					setText = "как " + r
				}
			}
			when := whenOf(jr.stage(evStage(e)), o.Form, sayObj)
			// поля шага – в порядке словаря Python (исключение – от первого, кто его поднял)
			write := jr.underWrite(evStage(e))
			vt, vok := valueText(get(d, "v"), attr, sayObj)
			conditions := newL()
			if len(path) > 0 {
				conditions = lOf(PathConditions(path, say))
			}
			alts := newL()
			if valueExpr != nil {
				alts = alternatives(path, tt(stmt, 1), say)
			}
			procDoc := DocText(DocComment(text, declInt(mi.decl)))
			var entry any
			if !mine {
				if en := cd.entry(call); en != nil {
					entry = en
				}
			}
			step := newD("event", n, "when", when, "write", write, "maybe", evMaybe(e),
				"value", optStr(vt, vok), "set", setText, "own", mine, "conditions", conditions,
				"alternatives", alts, "proc_doc", procDoc, "entry", entry,
				"args", args, "sources", sources, "where", jr.where(call, evLine(e)), "code", srcLine(text, evLine(e)))
			what, sentence := whatOf(step)
			var cts []any
			for _, c := range *conditions {
				if truthy(get(c, "data")) {
					cts = append(cts, get(c, "text"))
				}
			}
			key := keyOf(Tuple{when, Tuple{what, sentence}, get(step, "value"), Tuple(cts)})
			if same, ok := keys[key]; ok {
				if w := strOf(get(same, "where")); !strings.Contains(w, strOf(get(step, "where"))) {
					same.Set("where", w+"; "+strOf(get(step, "where")))
				}
				continue
			}
			keys[key] = step
			steps.Append(step)
		}
		var opened, written []D
		for _, s := range *steps {
			if truthy(get(s, "write")) {
				written = append(written, s.(D))
			} else {
				opened = append(opened, s.(D))
			}
		}
		var chosen any
		hasChosen := false
		for _, kv := range items(o.Changes) {
			k := strings.TrimPrefix(py.Lower(strOf(at(kv, 0))), "объект.")
			if k == py.Lower(name) || k == py.Lower(element) {
				chosen, hasChosen = at(kv, 1), true
				break
			}
		}
		var openV, writeV any
		if len(opened) > 0 {
			openV = get(opened[len(opened)-1], "value")
		}
		if len(written) > 0 {
			writeV = get(written[len(written)-1], "value")
		}
		var dflt any
		if attr != nil {
			if t, ok := fillText(attr.Fill, sayObj); ok {
				dflt = t
			}
		}
		var chosenV any
		if hasChosen && chosen != nil {
			if py.Lower(pyStr(chosen)) == "заполнено" {
				chosenV = ""
			} else {
				chosenV = "«" + pyStr(chosen) + "»"
			}
		}
		hidden := false
		if fl.hasElement && element != "" && o.Visible != nil {
			if v, ok := o.Visible.Get(element); ok && v == false {
				hidden = true
			}
		}
		field := any(name)
		if fl.hasElement && element != "" {
			field = element
		}
		x := newD("field", field, "title", joinWS(title), "data", name, "of", of, "on_form", fl.hasElement,
			"hidden", hidden, "value", newD("open", openV, "write", writeV), "default", dflt,
			"platform", platformText(name, of, steps.Len() > 0, o.Autonumber, o.NewDoc), "chosen", chosenV,
			"steps", steps)
		x.Set("text", RenderField(x))
		out.Append(x)
	}
	return out
}

// optStr – строка или None.
func optStr(s string, ok bool) any {
	if ok {
		return s
	}
	return nil
}

// platformText – _platform_text: что ставит сама 1С, когда код поле не трогал.
func platformText(name, of string, hasSteps, autonumber bool, newDoc any) any {
	key := ""
	if of == "объект" && !hasSteps {
		key = py.Lower(name)
	}
	if key == "номер" && autonumber {
		return "Присваивает 1С при записи, если номер пуст."
	}
	if key == "дата" && newDoc != nil {
		nd := strOf(newDoc)
		switch {
		case nd == "DontUse":
			return "Ставит 1С при открытии формы: текущие дата и время."
		case nd != "":
			return "Ставит 1С при открытии формы: текущая дата; время – при записи."
		}
		return "Ставит 1С при открытии формы: текущая дата."
	}
	return nil
}

// callArgs – call_args: аргументы вызова словами – только про данные: [(параметр словами, значение, описание)].
func callArgs(expr any, params []Tuple, say *Say, skip string, describe func(string) string) L {
	out := newL()
	if !truthy(expr) || tk(expr) != "f" {
		return out
	}
	as := items(tt(expr, 2))
	for i, prm := range params {
		if i >= len(as) {
			break
		}
		arg := as[i]
		if arg == nil || (skip != "" && py.Lower(CodeText(arg)) == skip) {
			continue
		}
		v, data := say.said(func() string { return say.value(arg) })
		if _, ar := say.attrRef(arg); data && !ar {
			pkey := strOf(prm[0])
			d := ""
			if describe != nil {
				d = DocText(describe(pkey))
			}
			out.Append(Tuple{capitalize(humanize(pkey)), v, d})
		}
	}
	return out
}

// srcLine – _src_line: строка модуля без пробелов по краям.
func srcLine(text string, line int) string {
	lines := py.SplitLines(text)
	if 0 < line && line <= len(lines) {
		return py.Strip(lines[line-1])
	}
	return ""
}

var reChange = pyre.MustCompile(`ПриИзменении: (.+)$`, 0)

// changeWhen – _change_when: «ПриИзменении: Элемент» → «При изменении поля «...»»; ok=false – не он.
func changeWhen(stageName string, form *base.FormModel, say *Say) (string, bool) {
	m := reChange.Match(stageName)
	if m == nil {
		return "", false
	}
	var t string
	if form != nil {
		if it, ok := form.Items.Get(py.Lower(m.Group(1))); ok && it != nil {
			dp, _ := it.XML.Get("DataPath")
			t = it.Title
			if t == "" && strings.HasPrefix(py.Lower(dp), "объект.") {
				_, rest, _ := strings.Cut(dp, ".")
				t, _ = say.objAttr(py.Lower(rest))
			}
		}
	}
	if t == "" {
		t = humanize(m.Group(1))
	}
	return "При изменении поля «" + joinWS(t) + "»", true
}

// ---------- текст ----------

// whatOf – _what: что 1С ставит на шаге: (текст, фраза ли – комментарий, а не значение).
func whatOf(s D) (string, bool) {
	var docs []string
	srcs := items(get(s, "sources"))
	for _, d := range srcs {
		if doc := strOf(get(d, "doc")); doc != "" && truthy(get(d, "direct")) {
			docs = append(docs, doc)
		}
	}
	own := truthy(get(s, "own"))
	if len(docs) == 0 && !own {
		for _, d := range srcs {
			if doc := strOf(get(d, "doc")); doc != "" {
				docs = append(docs, doc)
			}
		}
	}
	if set := get(s, "set"); truthy(set) {
		return strOf(set), false
	}
	if pd := strOf(get(s, "proc_doc")); !own && pd != "" {
		return pd, true
	}
	if len(docs) > 0 && own {
		fn := ""
		for _, d := range srcs {
			if strOf(get(d, "doc")) == docs[0] {
				fn = strOf(get(d, "where"))
				break
			}
		}
		return "ставит то, что вернула функция " + fn + " (по описанию она умеет: " + strings.TrimRight(docs[0], ".") +
			")", true
	}
	if len(docs) > 0 {
		return docs[0], true
	}
	if v := get(s, "value"); truthy(v) {
		return strOf(v), false
	}
	return "значение из вашей базы", false
}

// RenderField – render_field: объяснение поля – строки для аналитика; сказать нечего – "".
func RenderField(x D) string {
	val := idx(x, "value").(D)
	known := or(get(val, "write"), get(val, "open"))
	if ch := get(x, "chosen"); ch != nil {
		var parts []string
		for _, v := range []any{or(ch, known), "указываете вы"} {
			if truthy(v) {
				parts = append(parts, strOf(v))
			}
		}
		known = strings.Join(parts, ", ")
	}
	head := strOf(idx(x, "title"))
	if truthy(known) {
		head += " – " + strOf(known)
	}
	if truthy(idx(x, "hidden")) {
		head += " (скрыто)"
	}
	if !truthy(idx(x, "on_form")) {
		head += " (на форме нет)"
	}
	lines := []string{head}
	for _, sv := range items(idx(x, "steps")) {
		s := sv.(D)
		what, sentence := whatOf(s)
		line := "– " + strOf(idx(s, "when")) + ": " + strings.TrimRight(what, ".")
		own := truthy(idx(s, "own"))
		var conds []string
		if own {
			for _, c := range items(idx(s, "conditions")) {
				if truthy(get(c, "data")) {
					conds = append(conds, strOf(get(c, "text")))
				}
			}
		}
		if len(conds) > 0 {
			cond := strings.Join(conds, "; ")
			if sentence {
				line += ". Когда: " + cond
			} else {
				line += ", если " + cond
			}
		}
		if own {
			for _, a := range items(idx(s, "alternatives")) {
				if !truthy(get(a, "data")) {
					continue
				}
				if pyEq(get(a, "when"), "иначе") {
					line += "; иначе – " + strOf(get(a, "value"))
				} else {
					line += "; если " + strOf(get(a, "when")) + " – " + strOf(get(a, "value"))
				}
			}
		}
		if truthy(idx(s, "maybe")) {
			line += " (зависит от данных)"
		}
		lines = append(lines, line+".")
		for _, a := range items(get(s, "args")) {
			p, v, d := strOf(at(a, 0)), strOf(at(a, 1)), strOf(at(a, 2))
			l := "  Учитывает: " + p + " – " + v
			if d != "" {
				l += ". " + strings.TrimRight(d, ".")
			}
			lines = append(lines, l+".")
		}
		if en := asD(idx(s, "entry")); en != nil {
			var ec []string
			for _, c := range items(idx(en, "conditions")) {
				ec = append(ec, strOf(get(c, "text")))
			}
			l := "  Вызывает: " + strOf(idx(en, "where"))
			if j := strings.Join(ec, "; "); j != "" {
				l += ", если " + j
			}
			lines = append(lines, l+".")
		}
		var tables []string
		for _, d := range items(idx(s, "sources")) {
			for _, t := range items(get(d, "tables")) {
				tables = append(tables, strOf(t))
			}
		}
		tables = uniq(tables)
		if !truthy(idx(s, "value")) && !truthy(idx(s, "set")) && len(tables) > 0 {
			lines = append(lines, "  Решают данные: "+strings.Join(tables, ", ")+".")
		}
		lines = append(lines, "  В конфигурации: "+strOf(idx(s, "where"))+".")
	}
	if dflt := get(x, "default"); truthy(dflt) {
		same := false
		for _, s := range items(idx(x, "steps")) {
			if pyEq(get(s, "set"), dflt) {
				same = true
				break
			}
		}
		if !same {
			lines = append(lines, "– По умолчанию: "+strOf(dflt)+".")
		}
	}
	if p := get(x, "platform"); truthy(p) {
		lines = append(lines, "– "+strOf(p))
	}
	if len(lines) > 1 || get(x, "chosen") != nil {
		return strings.Join(lines, "\n")
	}
	return ""
}

// RenderExplain – render: объяснения полей (список или итог run: поля, элементы, запись).
func RenderExplain(out any) string {
	fields := out
	od, isD := out.(D)
	if isD {
		fields = idx(od, "fields")
	}
	var said, quietObj, quietForm []string
	for _, x := range items(fields) {
		t := strOf(get(x, "text"))
		if t != "" {
			said = append(said, t)
			continue
		}
		if !truthy(get(x, "on_form")) {
			continue
		}
		switch strOf(get(x, "of")) {
		case "объект":
			quietObj = append(quietObj, strOf(get(x, "title")))
		case "форма":
			quietForm = append(quietForm, strOf(get(x, "title")))
		}
	}
	var tail []string
	if len(quietObj) > 0 {
		tail = append(tail, "При создании и записи 1С не заполняет: "+strings.Join(uniq(quietObj), ", ")+".")
	}
	if len(quietForm) > 0 {
		tail = append(tail, "Откуда значение – неизвестно: "+strings.Join(uniq(quietForm), ", ")+".")
	}
	parts := said
	if len(tail) > 0 {
		parts = append(parts, strings.Join(tail, "\n"))
	}
	if isD {
		if el := RenderElements(get(od, "elements"), asD(get(od, "xml_only"))); el != "" {
			parts = append(parts, el)
		}
		if w := get(od, "write"); truthy(w) {
			parts = append(parts, strOf(idx(w.(D), "text")))
		}
	}
	return strings.Join(parts, "\n\n")
}

// ---------- элементы формы: почему скрыт, недоступен, только для просмотра ----------

// elProp – свойство элемента: ключ итога исполнения и Form.xml, «плохое» значение, как его сказать, как сказать обратное.
type elProp struct {
	prop, rk  string
	badV      bool
	bad, good string
}

var elProps = []elProp{
	{"видимость", "visible", false, "скрыто", "видно"},
	{"доступность", "enabled", false, "недоступно", "доступно"},
	{"толькопросмотр", "readonly", true, "только просмотр", "можно менять"},
}

func elPropOf(prop string) elProp {
	for _, p := range elProps {
		if p.prop == prop {
			return p
		}
	}
	py.Throw("KeyError", py.ReprStr(prop))
	return elProp{}
}

var propNames = map[string]string{"видимость": "видимость", "visible": "видимость", "доступность": "доступность",
	"enabled": "доступность", "толькопросмотр": "толькопросмотр", "readonly": "толькопросмотр"}

var fieldTags = []string{"InputField", "CheckBoxField", "LabelField", "RadioButtonField", "Table", "TextDocumentField",
	"SpreadSheetDocumentField", "PictureField", "CalendarField", "PeriodField", "TrackBarField",
	"ProgressBarField", "HTMLDocumentField", "FormattedDocumentField", "PlannerField", "ChartField"}
var groupTags = []string{"UsualGroup", "Page", "Pages", "ColumnGroup"}

const maxRules = 3 // правил кода на элемент, которые сценарий не исполнил

// isItems – _is_items: выражение – коллекция элементов формы.
func isItems(e any) bool {
	if !truthy(e) {
		return false
	}
	return (tk(e) == "n" && (ts(e, 1) == "элементы" || ts(e, 1) == "items")) ||
		(tk(e) == "m" && (ts(e, 2) == "элементы" || ts(e, 2) == "items"))
}

// propTarget – prop_target: Элементы.Имя.Свойство (и Элементы["Имя"].Свойство) → (ключ элемента, свойство).
func propTarget(e any, form *base.FormModel) (string, string, bool) {
	if !truthy(e) || tk(e) != "m" {
		return "", "", false
	}
	p, ok := propNames[ts(e, 2)]
	if !ok || !truthy(tt(e, 1)) {
		return "", "", false
	}
	b := tt(e, 1)
	if tk(b) == "m" && isItems(tt(b, 1)) && form.Items.Has(ts(b, 2)) {
		return ts(b, 2), p, true
	}
	if tk(b) == "i" && isItems(tt(b, 1)) && truthy(tt(b, 2)) && tk(tt(b, 2)) == "c" {
		if s, isS := tt(tt(b, 2), 1).(string); isS && form.Items.Has(py.Lower(s)) {
			return py.Lower(s), p, true
		}
	}
	return "", "", false
}

// walkStmts – walk_stmts: операторы блока со вложенными: (оператор, путь к нему – как у find_path, без самого
// оператора).
func walkStmts(block any, path []any, fn func(s any, path []any)) {
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		fn(s, slices.Clone(path))
		switch tk(s) {
		case "if":
			for i, br := range items(tt(s, 1)) {
				walkStmts(tt(br, 1), append(slices.Clone(path), Tuple{"if", s, i}), fn)
			}
			walkStmts(tt(s, 2), append(slices.Clone(path), Tuple{"if", s, -1}), fn)
		case "each", "for", "while":
			walkStmts(loopBody(s), append(slices.Clone(path), Tuple{"loop", s}), fn)
		case "try":
			walkStmts(tt(s, 1), path, fn)
			walkStmts(tt(s, 2), path, fn)
		}
	}
}

// stmtPath – оператор и путь к нему.
type stmtPath struct {
	s    any
	path []any
}

func listStmts(body any) []stmtPath {
	var out []stmtPath
	walkStmts(body, nil, func(s any, p []any) { out = append(out, stmtPath{s, p}) })
	return out
}

// callOf – _call_of: вызов оператора: Процедура(...) или X = Функция(...) → выражение вызова | nil.
func callOf(s any) any {
	switch tk(s) {
	case "call":
		if x := tt(s, 1); truthy(x) && tk(x) == "f" {
			return x
		}
	case "set":
		if x := tt(s, 2); x != nil && tk(x) == "f" {
			return x
		}
	default:
		tt(s, 0)
	}
	return nil
}

// elRule – правило модуля формы: свойство элемента, строка, процедура, выражение значения (nil – решает вызванная
// процедура), как задано (""/«имя»/«массив»/«ссылка»), номер аргумента по ссылке (-1 – нет), путь, тело.
type elRule struct {
	el, prop string
	line     any
	proc     string
	value    any
	via      string
	arg      int
	path     []any
	body     L
}

// elementRules – element_rules: где процедура модуля формы задаёт свойства элементов.
func elementRules(proc string, body L, form *base.FormModel) []*elRule {
	stmts := listStmts(body)
	arrays := map[string][]string{}
	for _, sp := range stmts {
		s := sp.s
		var f any
		if tk(s) == "call" {
			f = callOf(s)
		}
		if f != nil && tk(tt(f, 1)) == "m" && (ts(tt(f, 1), 2) == "добавить" || ts(tt(f, 1), 2) == "add") &&
			tk(tt(tt(f, 1), 1)) == "n" && len(items(tt(f, 2))) == 1 {
			if a0, ok := firstStrArg(f); ok {
				k := ts(tt(tt(f, 1), 1), 1)
				arrays[k] = append(arrays[k], py.Lower(a0))
			}
		}
	}
	var out []*elRule
	for _, sp := range stmts {
		s, path := sp.s, sp.path
		line := lineAny(s)
		if tk(s) == "set" {
			if el, p, ok := propTarget(tt(s, 1), form); ok {
				out = append(out, &elRule{el: el, prop: p, line: line, proc: proc, value: tt(s, 2), arg: -1,
					path: append(slices.Clone(path), s), body: body})
				continue
			}
		}
		f := callOf(s)
		if f == nil {
			continue
		}
		args := items(tt(f, 2))
		for i, a := range args {
			if el, p, ok := propTarget(a, form); ok {
				out = append(out, &elRule{el: el, prop: p, line: line, proc: proc, via: "ссылка", arg: i,
					path: append(slices.Clone(path), s), body: body})
			}
		}
		k := -1
		for i, a := range args {
			if truthy(a) && tk(a) == "c" {
				if v, isS := tt(a, 1).(string); isS {
					if _, ok := propNames[py.Lower(v)]; ok {
						k = i
						break
					}
				}
			}
		}
		if k < 0 {
			continue
		}
		var names []string
		via := "имя"
		for _, a := range args[:k] {
			if truthy(a) && tk(a) == "c" {
				if v, isS := tt(a, 1).(string); isS && form.Items.Has(py.Lower(v)) {
					names = append(names, py.Lower(v))
					continue
				}
			}
			if truthy(a) && tk(a) == "n" {
				if arr, ok := arrays[ts(a, 1)]; ok {
					for _, n := range arr {
						if form.Items.Has(n) {
							names = append(names, n)
						}
					}
					via = "массив"
				}
			}
		}
		var value any
		if k+1 < len(args) {
			value = args[k+1]
		}
		prop := propNames[py.Lower(tt(args[k], 1).(string))]
		for _, n := range uniq(names) {
			out = append(out, &elRule{el: n, prop: prop, line: line, proc: proc, value: value, via: via, arg: -1,
				path: append(slices.Clone(path), s), body: body})
		}
	}
	return out
}

// formItem – form.items[key]: нет – KeyError.
func formItem(form *base.FormModel, key string) *base.FormItem {
	it, ok := form.Items.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return it
}

func itemProp(it *base.FormItem, rk string) bool {
	switch rk {
	case "visible":
		return it.Visible
	case "enabled":
		return it.Enabled
	}
	return it.ReadOnly
}

// tsByName – ТЧ метаданных по имени без учёта регистра (первая).
func tsByName(m *meta.Meta, name string) *meta.TS {
	if m == nil || m.TS == nil {
		return nil
	}
	for n, x := range m.TS.All() {
		if py.Lower(n) == py.Lower(name) {
			return x
		}
	}
	return nil
}

// attrByName – реквизит метаданных (или колонка) по имени без учёта регистра (первый).
func attrByName(attrs *py.Dict[string, *meta.Attr], name string) *meta.Attr {
	if attrs == nil {
		return nil
	}
	for n, a := range attrs.All() {
		if py.Lower(n) == py.Lower(name) {
			return a
		}
	}
	return nil
}

func metaAttrs(m *meta.Meta) *py.Dict[string, *meta.Attr] {
	if m == nil {
		return nil
	}
	return m.Attrs
}

// elementTitle – element_title: заголовок элемента для аналитика; колонка таблицы – с таблицей: «Дата (Товары)».
func elementTitle(key string, form *base.FormModel, m *meta.Meta) string {
	it := formItem(form, key)
	own := joinWS(it.Title)
	dpS, _ := it.XML.Get("DataPath")
	dp := strings.Split(dpS, ".")
	title := ""
	if own != "" && py.Len(stripChars(own, " .:")) > 3 && !isLowerStr(first(own)) {
		title = own
	}
	table := ""
	d0 := py.Lower(dp[0])
	switch {
	case (d0 == "объект" || d0 == "object") && len(dp) == 2:
		if title == "" {
			if a := attrByName(metaAttrs(m), dp[1]); a != nil && a.Synonym != "" {
				title = a.Synonym
			} else {
				k := py.Lower(dp[1])
				if v, ok := stdEN[k]; ok {
					k = v
				}
				title = stdAttrs[k]
			}
		}
	case (d0 == "объект" || d0 == "object") && len(dp) == 3:
		if x := tsByName(m, dp[1]); x != nil {
			if title == "" {
				if c := attrByName(x.Cols, dp[2]); c != nil && c.Synonym != "" {
					title = c.Synonym
				} else {
					title = humanize(dp[2])
				}
			}
			table = x.Synonym
		}
	case len(dp) == 1 && dp[0] != "":
		if fa, ok := form.Attrs.Get(py.Lower(dp[0])); ok && fa != nil && title == "" {
			title = fa.Title
		}
	}
	if table == "" {
		p := it.Parent
		for p != "" && formItem(form, p).Tag != "Table" {
			p = formItem(form, p).Parent
		}
		if p != "" {
			pi := formItem(form, p)
			tdpS, _ := pi.XML.Get("DataPath")
			tdp := strings.Split(tdpS, ".")
			var x *meta.TS
			if len(tdp) == 2 {
				x = tsByName(m, tdp[1])
			}
			table = joinWS(pi.Title)
			if table == "" && x != nil {
				table = x.Synonym
			}
		}
	}
	if title == "" {
		title = own
	}
	if title == "" {
		title = humanize(it.Name)
	}
	if table != "" {
		return title + " (" + table + ")"
	}
	return title
}

// hasCall – _has_call: в выражении есть вызов функции или метода.
func hasCall(e any) bool {
	if l, ok := e.(L); ok {
		return slices.ContainsFunc(*l, hasCall)
	}
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return false
	}
	if t[0] == "f" {
		return true
	}
	for _, x := range t[1:] {
		if (isTuple(x) || isL(x)) && hasCall(x) {
			return true
		}
	}
	return false
}

// substLocals – subst_locals: переменные процедуры, присвоенные в ней один раз до строки line и не результатом
// вызова, – их выражением. keep – не подставлять.
func substLocals(e any, body any, line any, keep map[string]bool) any {
	type one struct {
		n int
		v any
		l int
	}
	sets := map[string]*one{}
	for _, sp := range listStmts(body) {
		st := sp.s
		if tk(st) == "set" && tk(tt(st, 1)) == "n" && tt(st, 2) != nil {
			k := ts(tt(st, 1), 1)
			if x, ok := sets[k]; ok {
				x.n++
			} else {
				l, _ := lineOf(st)
				sets[k] = &one{1, tt(st, 2), l}
			}
		}
	}
	ln := 0
	if line != nil {
		ln = jint(line)
	}
	once := map[string]any{}
	for k, v := range sets {
		if v.n == 1 && !keep[k] && !hasCall(v.v) && v.l < ln {
			once[k] = v.v
		}
	}
	var gofn func(x any, depth int) any
	gofn = func(x any, depth int) any {
		if l, ok := x.(L); ok {
			out := make(List, l.Len())
			for i, y := range *l {
				out[i] = gofn(y, depth)
			}
			return &out
		}
		t, ok := x.(Tuple)
		if !ok || len(t) == 0 {
			return x
		}
		if t[0] == "n" && depth < 3 {
			if v, ok := once[ts(t, 1)]; ok {
				return gofn(v, depth+1)
			}
		}
		out := make(Tuple, len(t))
		for i, y := range t {
			if isTuple(y) || isL(y) {
				out[i] = gofn(y, depth)
			} else {
				out[i] = y
			}
		}
		return out
	}
	return gofn(e, 0)
}

// attrKeys – _attr_keys: реквизиты объекта в выражении (Объект.Имя, Форма.Объект.Имя) – ключи в нижнем регистре.
func attrKeys(e any, out []string) []string {
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return out
	}
	if t[0] == "m" {
		b := tt(t, 1)
		if (tk(b) == "n" && (ts(b, 1) == "объект" || ts(b, 1) == "object")) ||
			(tk(b) == "m" && (ts(b, 2) == "объект" || ts(b, 2) == "object")) {
			if k := ts(t, 2); !slices.Contains(out, k) {
				out = append(out, k)
			}
			return out
		}
	}
	for _, x := range t[1:] {
		if isTuple(x) {
			out = attrKeys(x, out)
		} else if l, isList := x.(L); isList {
			for _, y := range *l {
				out = attrKeys(y, out)
			}
		}
	}
	return out
}

// whenOf – _when_of: этап журнала → когда это для аналитика.
func whenOf(st D, form *base.FormModel, say *Say) string {
	if !truthy(st) {
		return ""
	}
	name, kind := strOf(idx(st, "name")), strOf(idx(st, "kind"))
	if w := explainWhen[[2]string{name, kind}]; w != "" {
		return w
	}
	if w, ok := changeWhen(name, form, say); ok {
		return w
	}
	return name
}

// ExplainElements – explain_elements: элементы формы, которые после сценария скрыты, недоступны или только для
// просмотра, – почему; и {свойство: [заголовки – так только в самой форме]}.
func ExplainElements(jr *Journal, cd *Code, form *base.FormModel, m *meta.Meta, result D, foSyn D,
	enumValues EnumValuesFn, synonyms Synonyms) (L, D) {
	if result == nil {
		result = newD()
	}
	fm := cd.moduleAST("модуль формы", "form", "").m
	var rules []*elRule
	if fm != nil {
		for _, p := range fm.procs.Values() {
			_, body, ok := p.ast()
			if !ok {
				continue
			}
			rules = append(rules, elementRules(p.Name, body, form)...)
		}
	}
	sayObj := NewSay("object", m, form, foSyn, enumValues, nil, nil)
	type pl struct {
		proc string
		line int
	}
	executed := map[pl][]string{}
	for i, pi := range jr.Proc {
		if jr.Rolled[i] {
			continue
		}
		p := at(idx(jr.J, "procs"), pi)
		if !pyEq(at(at(idx(jr.J, "modules"), jint(at(p, 0))), 1), "form") {
			continue
		}
		name := strOf(at(p, 1))
		for _, kid := range jr.Kids[i] {
			w := whenOf(jr.stage(jr.StageOf[kid]), form, sayObj)
			k := pl{py.Lower(name), jr.Line[kid]}
			got := executed[k]
			if got == nil {
				got = []string{}
			}
			if w != "" && !slices.Contains(got, w) {
				got = append(got, w)
			}
			executed[k] = got
		}
	}
	var final func(key, prop string) bool
	final = func(key, prop string) bool {
		rk := elPropOf(prop).rk
		it := formItem(form, key)
		if got, ok := get(orD(get(result, rk)), it.Name).(bool); ok {
			return got
		}
		return itemProp(it, rk)
	}
	hiddenAbove := func(key string) bool {
		p := formItem(form, key).Parent
		for p != "" {
			if !final(p, "видимость") {
				return true
			}
			p = formItem(form, p).Parent
		}
		return false
	}
	type ck struct {
		key    string
		labels bool
	}
	content := map[ck]bool{}
	var hasContent func(key string, labels bool) bool
	hasContent = func(key string, labels bool) bool {
		k := ck{key, labels}
		if v, ok := content[k]; ok {
			return v
		}
		it := formItem(form, key)
		v := slices.Contains(fieldTags, it.Tag) || (labels && it.Tag == "LabelDecoration" && it.Title != "")
		if !v {
			for _, kid := range it.Kids {
				if hasContent(kid, labels) {
					v = true
					break
				}
			}
		}
		content[k] = v
		return v
	}
	sayIn := func(call int, body L, kind string) *Say {
		if call >= 0 {
			kind = jr.module(call).kind
			_, body = cd.procAST(call)
		}
		return NewSay(kind, m, form, foSyn, enumValues, jr.FoValues, assignedNames(body))
	}
	now := func(call int, keys []string) L {
		var out []string
		for _, r := range jr.Reads[call] {
			k := strOf(at(r, 2))
			if !pyEq(at(r, 1), "attr") || !slices.Contains(keys, k) {
				continue
			}
			if t, ok := sayObj.objAttr(k); ok {
				if v, vok := valueText(at(r, 5), sayObj.attrs[k], sayObj); vok {
					out = append(out, "«"+t+"» – "+v)
				}
			}
		}
		return strs(uniq(out))
	}
	inputs := func(call int) L {
		out := newL()
		for _, x := range namedInputs(jr, call, sayObj.attrs, inputsMax) {
			kind, key, name, v := strOf(x[0]), strOf(x[1]), strOf(x[2]), x[3]
			if kind == "attr" {
				t, _ := sayObj.objAttr(key)
				s := "«" + t + "»"
				if vt, ok := valueText(v, sayObj.attrs[key], sayObj); ok {
					s += " – " + vt
				}
				out.Append(s)
			} else {
				syn := humanize(name)
				if sv := get(foSyn, name); truthy(sv) {
					syn = strOf(sv)
				}
				tail := ""
				if vs, ok := v.(string); ok {
					tail = map[string]string{"Истина": " (включена)", "Ложь": " (выключена)"}[vs]
				}
				out.Append("опция «" + syn + "»" + tail)
			}
		}
		return out
	}
	stateOf := func(prop string, value bool) string {
		p := elPropOf(prop)
		if value == p.badV {
			return p.bad
		}
		return p.good
	}
	phrase := func(r *elRule, say *Say, prop string, value any) any {
		p := elPropOf(prop)
		path := r.path
		if r.body != nil {
			ln := lineAny(path[len(path)-1])
			np := make([]any, 0, len(path))
			for _, st := range path[:len(path)-1] {
				if tk(st) == "if" {
					s := tt(st, 1)
					brs := newL()
					for _, br := range items(tt(s, 1)) {
						brs.Append(Tuple{substLocals(tt(br, 0), r.body, ln, nil), tt(br, 1), tt(br, 2)})
					}
					ns := append(Tuple{tt(s, 0), brs}, s.(Tuple)[2:]...)
					np = append(np, Tuple{tt(st, 0), ns, tt(st, 2)})
				} else {
					np = append(np, st)
				}
			}
			path = append(np, path[len(path)-1])
		}
		var conds []string
		for _, c := range PathConditions(path, say) {
			if truthy(get(c, "data")) {
				conds = append(conds, strOf(get(c, "text")))
			}
		}
		val := r.value
		var head string
		switch {
		case value != nil:
			conds = append(conds, strOf(value))
			head = p.bad
			if !p.badV {
				head = p.good
			}
		case val == nil:
			return nil
		case tk(val) == "c" && isBool(tt(val, 1)):
			head = stateOf(prop, tt(val, 1).(bool))
		default:
			if r.body != nil {
				val = substLocals(val, r.body, lineAny(r.path[len(r.path)-1]), nil)
			}
			t, data := say.said(func() string { return say.cond(val, false) })
			if !data {
				return nil
			}
			conds = append(conds, t)
			head = p.bad
			if !p.badV {
				head = p.good
			}
		}
		if len(conds) == 0 {
			return head
		}
		cs := make([]string, len(conds))
		for i, c := range conds {
			if strings.Contains(c, " или ") && len(conds) > 1 {
				c = "(" + c + ")"
			}
			cs[i] = c
		}
		return head + ", если " + strings.Join(cs, " и ")
	}
	byref := func(kid, arg int) any {
		params := cd.procParams(kid)
		_, body := cd.procAST(kid)
		if len(params) == 0 || arg >= len(params) || !truthy(body) {
			return nil
		}
		var sets []any
		for _, sp := range listStmts(body) {
			st := sp.s
			if tk(st) == "set" && tk(tt(st, 1)) == "n" && tt(st, 2) != nil {
				sets = append(sets, st)
			}
		}
		pk := py.Lower(strOf(params[arg][0]))
		var mine []any
		for _, st := range sets {
			if ts(tt(st, 1), 1) == pk {
				mine = append(mine, tt(st, 2))
			}
		}
		if len(mine) == 0 {
			return nil
		}
		once := map[string][]any{}
		pnames := map[string]bool{}
		for _, x := range params {
			pnames[py.Lower(strOf(x[0]))] = true
		}
		for _, st := range sets {
			k := ts(tt(st, 1), 1)
			once[k] = append(once[k], tt(st, 2))
		}
		var subst func(e any, depth int) any
		subst = func(e any, depth int) any {
			if l, ok := e.(L); ok {
				out := make(List, l.Len())
				for i, x := range *l {
					out[i] = subst(x, depth)
				}
				return &out
			}
			t, ok := e.(Tuple)
			if !ok || len(t) == 0 {
				return e
			}
			if t[0] == "n" && !pnames[ts(t, 1)] && len(once[ts(t, 1)]) == 1 && depth < 3 {
				return subst(once[ts(t, 1)][0], depth+1)
			}
			out := make(Tuple, len(t))
			for i, x := range t {
				if isTuple(x) || isL(x) {
					out[i] = subst(x, depth)
				} else {
					out[i] = x
				}
			}
			return out
		}
		say := sayIn(kid, nil, "")
		t, data := say.said(func() string { return say.cond(subst(mine[len(mine)-1], 0), false) })
		if data {
			return t
		}
		return nil
	}
	type bl struct {
		proc     string
		line     string
		el, prop string
	}
	byLine := map[bl]*elRule{}
	for _, r := range rules {
		byLine[bl{py.Lower(r.proc), keyOf(r.line), r.el, r.prop}] = r
	}
	eventStep := func(n int, e any, key, prop string) D {
		call, st := evCall(e), jr.stage(evStage(e))
		step := newD("event", n, "when", whenOf(st, form, sayObj), "maybe", evMaybe(e), "text", nil,
			"inputs", newL(), "now", newL(), "doc", "", "entry", nil, "where", "", "line", nil, "proc", nil)
		v := get(evData(e), "v")
		var state any
		if pyEq(v, "Истина") || pyEq(v, "Ложь") {
			state = stateOf(prop, pyEq(v, "Истина"))
		}
		if call < 0 {
			step.Set("text", or(state, "неизвестно"))
			return step
		}
		own, line := -1, any(nil)
		if cd.isOwn(call) {
			own, line = call, evLine(e)
		} else if a, child, ok := cd.ownCall(call); ok {
			own, line = a, jr.Line[child]
		}
		var rule *elRule
		if own >= 0 && jr.module(own).kind == "form" {
			rule = byLine[bl{py.Lower(jr.module(own).name), keyOf(line), key, prop}]
		}
		if rule != nil {
			kid := -1
			if rule.via == "ссылка" {
				for _, c := range jr.Kids[own] {
					if pyEq(jr.Line[c], line) {
						kid = c
						break
					}
				}
			}
			var value any
			if kid >= 0 {
				value = byref(kid, rule.arg)
			}
			keys := attrKeys(rule.value, nil)
			for _, c := range rule.path[:len(rule.path)-1] {
				if tk(c) == "if" {
					for _, b := range items(tt(tt(c, 1), 1)) {
						keys = append(keys, attrKeys(tt(b, 0), nil)...)
					}
				}
			}
			step.Set("text", or(phrase(rule, sayIn(own, nil, ""), prop, value), state))
			step.Set("line", line)
			step.Set("proc", rule.proc)
			step.Set("where", jr.where(own, line))
			step.Set("now", now(own, keys))
			if kid >= 0 {
				step.Set("where", jr.where(kid, nil)+"; "+strOf(get(step, "where")))
				if truthy(value) {
					step.Set("inputs", newL())
					step.Set("doc", "")
				} else {
					step.Set("inputs", inputs(kid))
					step.Set("doc", cd.sourceDoc(kid, 0))
				}
			}
			return step
		}
		text, body := cd.procAST(call)
		var path []any
		if truthy(body) {
			path = FindPath(body, evLine(e))
		}
		if len(path) > 0 && cd.isOwn(call) && tk(path[len(path)-1]) == "set" {
			step.Set("text", phrase(&elRule{path: path, value: tt(path[len(path)-1], 2)}, sayIn(call, nil, ""), prop,
				nil))
		}
		tables, _ := jr.subtree(call, 3000)
		step.Set("text", or(get(step, "text"), state))
		step.Set("where", jr.where(call, evLine(e)))
		var en any
		if x := cd.entry(call); x != nil {
			en = x
		}
		step.Set("entry", en)
		if cd.isOwn(call) {
			step.Set("doc", "")
		} else {
			step.Set("doc", DocText(DocComment(text, declInt(jr.module(call).decl))))
		}
		step.Set("inputs", inputs(call))
		step.Set("tables", tablesText(tables, synonyms))
		return step
	}
	out := newL()
	xmlOnly := map[string][]string{}
	unknownL := get(result, "unknown")
	for _, key := range form.Items.Keys() {
		it := formItem(form, key)
		name := it.Name
		for _, p := range elProps {
			prop, rk, badV, bad := p.prop, p.rk, p.badV, p.bad
			unknown := prop == "видимость" && slices.ContainsFunc(items(unknownL), func(x any) bool { return pyEq(x, name) })
			if !unknown && final(key, prop) != badV {
				continue
			}
			if hiddenAbove(key) || (prop != "видимость" && !final(key, "видимость")) {
				continue
			}
			if !(slices.Contains(fieldTags, it.Tag) || (slices.Contains(groupTags, it.Tag) && hasContent(key, true))) {
				continue
			}
			type ne struct {
				n int
				e any
			}
			last := map[int]ne{}
			var order []int
			for n, e := range jr.Events {
				d := evData(e)
				if evKind(e) == "prop" && pyEq(get(d, "p"), prop) && py.Lower(strOf(or(get(d, "el"), ""))) == key &&
					!(evCall(e) >= 0 && jr.Rolled[evCall(e)]) {
					si := evStage(e)
					if _, ok := last[si]; !ok {
						order = append(order, si)
					}
					last[si] = ne{n, e}
				}
			}
			sort.SliceStable(order, func(a, b int) bool { return last[order[a]].n < last[order[b]].n })
			steps := newL()
			seen := map[string]bool{}
			for _, si := range order {
				st := eventStep(last[si].n, last[si].e, key, prop)
				k := keyOf(Tuple{get(st, "when"), get(st, "text"), get(st, "where")})
				if !seen[k] {
					seen[k] = true
					steps.Append(st)
				}
			}
			covered := map[string]bool{}
			for _, x := range *steps {
				if pr := get(x, "proc"); truthy(pr) {
					covered[keyOf(Tuple{py.Lower(strOf(pr)), get(x, "line")})] = true
				}
			}
			why := strOf(or(get(orD(get(result, "why")), name), ""))
			if prop == "видимость" && strings.HasPrefix(why, "условное оформление") {
				steps.Append(newD("when", "Условное оформление",
					"text", bad+py.Slice(why, py.Len("условное оформление скрывает"), py.Len(why))))
			}
			var fos any
			if prop == "видимость" {
				fos = get(orD(get(result, "fo")), name)
			}
			if truthy(fos) && steps.Len() == 0 && !final(key, prop) {
				var fs []string
				for _, f := range items(fos) {
					s := humanize(strOf(f))
					if v := get(foSyn, strOf(f)); truthy(v) {
						s = strOf(v)
					}
					fs = append(fs, "«"+s+"»")
				}
				steps.Append(newD("when", "Функциональная опция", "text", "выключена "+strings.Join(fs, ", ")))
			}
			var rest []*elRule
			for _, r := range rules {
				if r.el == key && r.prop == prop && !covered[keyOf(Tuple{py.Lower(r.proc), r.line})] {
					rest = append(rest, r)
				}
			}
			if steps.Len() == 0 && len(rest) == 0 && !unknown {
				t := elementTitle(key, form, m)
				if itemProp(it, rk) == badV && hasContent(key, false) && !slices.Contains(xmlOnly[prop], t) {
					xmlOnly[prop] = append(xmlOnly[prop], t)
				}
				continue
			}
			shown := 0
			for _, r := range rest {
				text := phrase(r, sayIn(-1, r.body, "form"), prop, nil)
				if text == nil || shown >= maxRules {
					continue
				}
				shown++
				var when []string
				if ln, isInt := r.line.(int); r.via != "" && isInt { // строка None – ключа нет
					when = executed[pl{py.Lower(r.proc), ln}]
				}
				w := "Иначе"
				if len(when) > 0 {
					ws := make([]string, len(when))
					for i, x := range when {
						if i > 0 {
							x = lowFirst(x)
						}
						ws[i] = x
					}
					w = strings.Join(ws, " и ")
				}
				steps.Append(newD("when", w, "text", text,
					"where", "Модуль формы, "+r.proc+", стр. "+pyStr(r.line)))
			}
			x := newD("element", name, "title", elementTitle(key, form, m), "prop", prop, "state", bad,
				"unknown", unknown, "base", itemProp(it, rk) == badV, "steps", steps)
			x.Set("text", RenderElement(x))
			out.Append(x)
		}
	}
	xo := newD()
	for _, p := range elProps {
		if v := xmlOnly[p.prop]; len(v) > 0 {
			xo.Set(p.prop, strs(v))
		}
	}
	return out, xo
}

func isBool(v any) bool { _, ok := v.(bool); return ok }

// RenderElement – render_element: объяснение элемента – строки для аналитика.
func RenderElement(x D) string {
	head := strOf(idx(x, "title"))
	if truthy(idx(x, "unknown")) {
		head += " – неизвестно, " + strOf(idx(x, "state")) + " ли"
	} else {
		head += " – " + strOf(idx(x, "state"))
	}
	lines := []string{head}
	if truthy(idx(x, "base")) {
		lines = append(lines, "– В форме: "+strOf(idx(x, "state"))+".")
	}
	for _, sv := range items(idx(x, "steps")) {
		s := sv.(D)
		text := get(s, "text")
		if !truthy(text) {
			text = "неизвестно"
		}
		line := "– " + strOf(idx(s, "when")) + ": " + strOf(text)
		if nw := get(s, "now"); truthy(nw) {
			line += "; сейчас " + strings.Join(strsOf(nw), ", ")
		}
		if truthy(get(s, "maybe")) {
			line += " (зависит от данных)"
		}
		lines = append(lines, line+".")
		if d := get(s, "doc"); truthy(d) {
			lines = append(lines, "  "+strOf(d))
		}
		if in := get(s, "inputs"); truthy(in) {
			lines = append(lines, "  Учитывает: "+strings.Join(strsOf(in), "; ")+".")
		}
		if t := get(s, "tables"); truthy(t) {
			lines = append(lines, "  Читает данные: "+strings.Join(strsOf(t), ", ")+".")
		}
		if en := get(s, "entry"); truthy(en) {
			var ec []string
			for _, c := range items(idx(en.(D), "conditions")) {
				ec = append(ec, strOf(get(c, "text")))
			}
			l := "  Вызывает: " + strOf(idx(en.(D), "where"))
			if j := strings.Join(ec, "; "); j != "" {
				l += ", если " + j
			}
			lines = append(lines, l+".")
		}
		if w := get(s, "where"); truthy(w) {
			lines = append(lines, "  В конфигурации: "+strOf(w)+".")
		}
	}
	return strings.Join(lines, "\n")
}

var elementHeads = [][2]string{{"видимость", "Скрыто на форме"}, {"доступность", "Недоступно"},
	{"толькопросмотр", "Только просмотр"}}
var xmlOnlyHeads = map[string]string{"видимость": "Скрыто в самой форме", "доступность": "Недоступно в самой форме",
	"толькопросмотр": "Только просмотр в самой форме"}

// RenderElements – render_elements: элементы по виду: скрыто, недоступно, только просмотр.
func RenderElements(elements any, xmlOnly D) string {
	var out []string
	for _, h := range elementHeads {
		var xs []string
		for _, x := range items(elements) {
			if pyEq(get(x, "prop"), h[0]) {
				xs = append(xs, strOf(get(x, "text")))
			}
		}
		tail := strsOf(get(xmlOnly, h[0]))
		if len(xs) > 0 || len(tail) > 0 {
			out = append(out, h[1]+":")
			out = append(out, xs...)
			if len(tail) > 0 {
				out = append(out, xmlOnlyHeads[h[0]]+": "+strings.Join(uniq(tail), ", ")+".")
			}
		}
	}
	return strings.Join(out, "\n\n")
}

// ---------- запись: что проверяется, какие сообщения, записан ли ----------

var stdRU = map[string]string{"description": "Наименование", "code": "Код", "owner": "Владелец", "parent": "Родитель"}

// checkRule – правка списка проверяемых: имя, добавляет ли, путь.
type checkRule struct {
	name string
	add  bool
	path []any
}

func isAddCall(f any) bool {
	return f != nil && tk(tt(f, 1)) == "m" && (ts(tt(f, 1), 2) == "добавить" || ts(tt(f, 1), 2) == "add") &&
		tk(tt(tt(f, 1), 1)) == "n"
}

// nameArgs – имена-аргументы вызова: [a[1] for a in f[2] if a and a[0] == "n"].
func nameArgs(f any) []string {
	var out []string
	if f == nil {
		return out
	}
	for _, a := range items(tt(f, 2)) {
		if truthy(a) && tk(a) == "n" {
			out = append(out, ts(a, 1))
		}
	}
	return out
}

// checkRules – check_rules: правка списка проверяемых реквизитов в ОбработкаПроверкиЗаполнения.
func checkRules(body L, checked string) []checkRule {
	stmts := listStmts(body)
	type add struct {
		name string
		path []any
	}
	adds := map[string][]add{}
	var out []checkRule
	for _, sp := range stmts {
		var f any
		if tk(sp.s) == "call" {
			f = callOf(sp.s)
		}
		if isAddCall(f) {
			if a0, ok := firstStrArg(f); ok {
				p := append(slices.Clone(sp.path), sp.s)
				if v := ts(tt(tt(f, 1), 1), 1); v == checked {
					out = append(out, checkRule{a0, true, p})
				} else {
					adds[v] = append(adds[v], add{a0, p})
				}
			}
		}
	}
	for _, sp := range stmts {
		names := nameArgs(callOf(sp.s))
		if slices.Contains(names, checked) {
			for _, v := range names {
				if v == checked {
					continue
				}
				for _, a := range adds[v] {
					out = append(out, checkRule{a.name, false, a.path})
				}
				delete(adds, v)
			}
		}
	}
	return out
}

// libExcluded – lib_excluded: вызовы обработчика проверки заполнения, которым он передал свой массив непроверяемых, и
// которые сами добавляют в него имена реквизитов: {имя в нижнем регистре: {"call", "at", "line"}}.
func libExcluded(cd *Code, body L, checked string) *py.Dict[string, D] {
	stmts := listStmts(body)
	made := map[string]bool{}
	for _, sp := range stmts {
		s := sp.s
		if tk(s) == "set" && truthy(tt(s, 1)) && tk(tt(s, 1)) == "n" && truthy(tt(s, 2)) && tk(tt(s, 2)) == "new" &&
			(ts(tt(s, 2), 1) == "массив" || ts(tt(s, 2), 1) == "array") {
			made[ts(tt(s, 1), 1)] = true
		}
		var f any
		if tk(s) == "call" {
			f = callOf(s)
		}
		if isAddCall(f) {
			made[ts(tt(tt(f, 1), 1), 1)] = true
		}
	}
	arrays := map[string]bool{}
	for _, sp := range stmts {
		names := nameArgs(callOf(sp.s))
		if slices.Contains(names, checked) {
			for _, v := range names {
				if v != checked && made[v] {
					arrays[v] = true
				}
			}
		}
	}
	out := py.NewDict[string, D]()
	for _, sp := range stmts {
		s := sp.s
		f := callOf(s)
		if f == nil || tk(tt(f, 1)) != "m" || tk(tt(tt(f, 1), 1)) != "n" || ts(tt(f, 1), 2) == "добавить" ||
			ts(tt(f, 1), 2) == "add" {
			continue
		}
		var pos []int
		for i, a := range items(tt(f, 2)) {
			if truthy(a) && tk(a) == "n" && arrays[ts(a, 1)] {
				pos = append(pos, i)
			}
		}
		if len(pos) == 0 {
			continue
		}
		cm := cd.moduleAST(ts(tt(tt(f, 1), 1), 1), "common", "")
		pr := cm.m.proc(ts(tt(f, 1), 2))
		if pr == nil {
			continue
		}
		params, cbody, ok := pr.ast()
		if !ok {
			continue
		}
		mn := tt(tt(f, 1), 1).(Tuple)
		call := strOf(mn[len(mn)-1]) + "." + pr.Name
		for _, i := range pos {
			if i >= params.Len() {
				continue
			}
			pn := py.Lower(ts(params.At(i), 0))
			for _, sp2 := range listStmts(cbody) {
				s2 := sp2.s
				var g any
				if tk(s2) == "call" {
					g = callOf(s2)
				}
				if isAddCall(g) && ts(tt(tt(g, 1), 1), 1) == pn {
					if a0, ok := firstStrArg(g); ok {
						k := py.Lower(a0)
						if !out.Has(k) {
							out.Set(k, newD("call", call, "at", lineAny(s), "line", lineAny(s2)))
						}
					}
				}
			}
		}
	}
	return out
}

// ExplainWrite – explain_write: запись («Записать»): записан ли и почему нет, что проверяется, сообщения и отказы;
// nil – записи в сценарии не было. foOff – реквизиты, у которых выключены все опции состава.
func ExplainWrite(jr *Journal, cd *Code, form *base.FormModel, m *meta.Meta, foSyn D, enumValues EnumValuesFn,
	foOff map[string]bool) D {
	var writes []any
	for _, e := range jr.Events {
		if evKind(e) == "write" {
			writes = append(writes, e)
		}
	}
	if len(writes) == 0 {
		return nil
	}
	w := evData(writes[len(writes)-1])
	sayObj := NewSay("object", m, form, foSyn, enumValues, nil, nil)
	attrsLow := map[string]bool{}
	if a := metaAttrs(m); a != nil {
		for n := range a.All() {
			attrsLow[py.Lower(n)] = true
		}
	}
	title := func(name string) string {
		bits := strings.Split(name, ".")
		var x *meta.TS
		if len(bits) <= 2 {
			x = tsByName(m, bits[0])
		}
		if x != nil && len(bits) == 2 {
			c := attrByName(x.Cols, bits[1])
			s := humanize(bits[1])
			if c != nil && c.Synonym != "" {
				s = c.Synonym
			}
			return s + " (" + x.Synonym + ")"
		}
		if x != nil && !attrsLow[py.Lower(name)] {
			return "строки «" + x.Synonym + "»"
		}
		if t, ok := sayObj.objAttr(py.Lower(name)); ok && t != "" {
			return t
		}
		return humanize(name)
	}
	var required []string
	if a := metaAttrs(m); a != nil {
		for n, at := range a.All() {
			if at.Required && !foOff[py.Lower(n)] {
				if at.Synonym != "" {
					required = append(required, at.Synonym)
				} else {
					required = append(required, humanize(n))
				}
			}
		}
	}
	if m != nil {
		for _, x := range m.StdRequired {
			if v, ok := stdRU[py.Lower(x)]; ok {
				required = append(required, v)
			}
		}
	}
	type rawRule struct {
		name, raw string
		add       bool
		when      string
		where     string
	}
	var rules []rawRule
	lib := py.NewDict[string, D]()
	handler := ""
	type src struct{ mod, kind, key string }
	var srcs []src
	if cd.own != "" {
		srcs = append(srcs, src{cd.own + "МодульОбъекта", "object", "обработкапроверкизаполнения"})
	}
	if form != nil {
		hs := form.Handlers("FillCheckProcessingAtServer", nil)
		if len(hs) > 0 {
			srcs = append(srcs, src{"модуль формы", "form", py.Lower(hs[0])})
		}
	}
	for _, sr := range srcs {
		pr := cd.moduleAST(sr.mod, sr.kind, "").m.proc(sr.key)
		if pr == nil {
			continue
		}
		params, body, ok := pr.ast()
		if !ok || params.Len() < 2 {
			continue
		}
		if sr.kind == "object" {
			handler = sr.mod + "." + pr.Name
			ex := libExcluded(cd, body, py.Lower(ts(params.At(1), 0)))
			for k, v := range ex.All() {
				if !lib.Has(k) {
					nv := dcopy(v)
					nv.Set("where", handler+", стр. "+pyStr(get(v, "at")))
					lib.Set(k, nv)
				}
			}
		}
		say := NewSay(sr.kind, m, form, foSyn, enumValues, jr.FoValues, assignedNames(body))
		for _, r := range checkRules(body, ts(params.At(1), 0)) {
			var conds []string
			for _, c := range PathConditions(r.path, say) {
				if truthy(get(c, "data")) {
					conds = append(conds, strOf(get(c, "text")))
				}
			}
			cs := make([]string, len(conds))
			for i, c := range conds {
				if strings.Contains(c, " или ") && len(conds) > 1 {
					c = "(" + c + ")"
				}
				cs[i] = c
			}
			where := sr.mod + "."
			if sr.kind == "form" {
				where = "Модуль формы, "
			}
			where += pr.Name + ", стр. " + pyStr(lineAny(r.path[len(r.path)-1]))
			rules = append(rules, rawRule{title(r.name), r.name, r.add, strings.Join(cs, " и "), where})
		}
	}
	told := map[string]bool{}
	for _, r := range rules {
		if !r.add {
			told[py.Lower(r.raw)] = true
		}
	}
	type mk struct {
		add  bool
		when string
	}
	var mkeys []mk
	merged := map[mk][]rawRule{}
	for _, r := range rules {
		k := mk{r.add, r.when}
		if _, ok := merged[k]; !ok {
			mkeys = append(mkeys, k)
		}
		merged[k] = append(merged[k], r)
	}
	var paths *Paths
	for _, r := range rules {
		if !r.add {
			paths = NewPaths(jr, cd, m, form, foSyn, enumValues)
			break
		}
	}
	seen := map[string]bool{}
	outRules := newL()
	for _, k := range mkeys {
		xs := merged[k]
		var names []string
		for _, x := range xs {
			names = append(names, x.name)
		}
		r := newD("names", strs(uniq(names)), "add", k.add, "when", k.when, "where", xs[0].where)
		var by L
		if paths != nil {
			by = newL()
			for _, x := range xs {
				if x.add || seen[py.Lower(x.raw)] {
					continue
				}
				seen[py.Lower(x.raw)] = true
				for _, c := range paths.ChecksFor(x.raw) {
					rec := newD("name", x.name, "where", get(c, "where"))
					for _, kk := range []string{"text", "when", "call"} {
						if v := get(c, kk); truthy(v) {
							rec.Set(kk, v)
						}
					}
					by.Append(rec)
				}
			}
		}
		if truthy(by) {
			r.Set("by_code", by)
		}
		outRules.Append(r)
	}
	site := func(call, line int) (int, int) {
		c, ln := call, line
		for c >= 0 {
			_, body := cd.procAST(c)
			var path []any
			if truthy(body) {
				path = FindPath(body, ln)
			}
			var f any
			if len(path) > 0 {
				f = callOf(path[len(path)-1])
			}
			var firstA any
			if f != nil {
				if as := items(tt(f, 2)); len(as) > 0 {
					firstA = as[0]
				}
			}
			params := map[string]bool{}
			for _, x := range cd.procParams(c) {
				params[py.Lower(strOf(x[0]))] = true
			}
			if firstA != nil && !(tk(firstA) == "n" && params[ts(firstA, 1)]) {
				return c, ln
			}
			if jr.Parent[c] < 0 {
				return c, ln
			}
			c, ln = jr.Parent[c], jr.Line[c]
		}
		return call, line
	}
	messages := newL()
	mkeysSeen := map[string]bool{}
	for _, e := range jr.Events {
		k := evKind(e)
		if (k != "message" && k != "raise") || !jr.underWrite(evStage(e)) || (evCall(e) >= 0 && jr.Rolled[evCall(e)]) {
			continue
		}
		d := evData(e)
		if k == "message" && pyEq(get(d, "how"), "ЗаписьЖурналаРегистрации") {
			continue
		}
		if k == "raise" && !truthy(get(d, "text")) {
			continue
		}
		st := jr.stage(evStage(e))
		call := evCall(e)
		where := ""
		if call >= 0 {
			c, ln := site(call, evLine(e))
			where = jr.where(c, ln)
		}
		var entry any
		if call >= 0 && !cd.isOwn(call) {
			if x := cd.entry(call); x != nil {
				entry = x
			}
		}
		msg := newD("when", whenOf(st, form, sayObj), "text", get(d, "text"), "maybe", evMaybe(e),
			"error", k == "raise", "field", get(d, "field"), "where", where, "entry", entry)
		key := keyOf(Tuple{get(msg, "when"), get(msg, "text"), where})
		if !mkeysSeen[key] {
			mkeysSeen[key] = true
			messages.Append(msg)
		}
	}
	cancel := newL()
	stages := items(idx(jr.J, "stages"))
	for _, st := range stages {
		if !truthy(get(st, "outcome")) {
			continue
		}
		si := slices.IndexFunc(stages, func(x any) bool { return pyEq(x, st) })
		if !jr.underWrite(si) {
			continue
		}
		cancel.Append(Tuple{whenOf(st.(D), form, sayObj), get(orD(get(st, "outcome")), "Отказ")})
	}
	maybe := messages.Len() > 0 && !truthy(get(w, "written"))
	if maybe {
		for _, mm := range *messages {
			if !truthy(get(mm, "maybe")) {
				maybe = false
				break
			}
		}
	}
	var post D
	posting := asD(get(w, "posting"))
	reqL := strs(required)
	if posting != nil && truthy(get(posting, "sure")) && m != nil && m.Kind == "Document" && m.Posting {
		nowS := map[string]bool{}
		for _, n := range items(idx(posting, "checked")) {
			nowS[py.Lower(strOf(n))] = true
		}
		var names []string
		if a := metaAttrs(m); a != nil {
			for n, at := range a.All() {
				if at.Required && !foOff[py.Lower(n)] {
					names = append(names, n)
				}
			}
		}
		reqL = newL()
		for _, n := range items(idx(posting, "checked")) {
			reqL.Append(title(strOf(n)))
		}
		for _, n := range items(get(posting, "form")) {
			reqL.Append(n)
		}
		for _, n := range names {
			ln := py.Lower(n)
			if nowS[ln] || told[ln] {
				continue
			}
			got, has := lib.Get(ln)
			where, byLib := handler, "код проверки заполнения"
			if has {
				where = strOf(get(got, "where"))
				byLib = strOf(get(got, "call")) + ", стр. " + pyStr(get(got, "line"))
			}
			outRules.Append(newD("names", strs([]string{title(n)}), "add", false, "when", "", "where", where,
				"by_lib", byLib))
		}
		post = newD("empty", lOf(items(get(posting, "empty"))), "cancel", get(posting, "cancel"))
		if nr := get(posting, "no_rows"); truthy(nr) {
			post.Set("no_rows", lOf(items(nr)))
		}
	}
	x := newD("written", get(w, "written"), "why", get(w, "why"), "maybe", maybe, "cancel", cancel,
		"required", reqL, "rules", outRules, "messages", messages)
	if post != nil {
		x.Set("posting", post)
	}
	if m != nil && m.Kind == "Document" && m.Posting {
		x.Set("check_at", "проведение")
	}
	x.Set("text", RenderWrite(x))
	return x
}

// RenderWrite – render_write: запись – строки для аналитика.
func RenderWrite(x D) string {
	var head string
	switch wr := get(x, "written"); {
	case wr == true:
		head = "Записать: записывается."
	case wr == false:
		why := ""
		for _, c := range items(idx(x, "cancel")) {
			if pyEq(at(c, 1), "Истина") {
				why = strOf(at(c, 0))
				break
			}
		}
		if why == "" {
			why = strOf(or(get(x, "why"), ""))
		}
		head = "Записать: не записывается"
		if why != "" {
			head += " – отказ: " + lowFirst(why)
		}
		head += "."
		if truthy(idx(x, "maybe")) {
			head += " Какие из сообщений ниже увидит пользователь, зависит от данных."
		}
	default:
		head = "Записать: записан ли – зависит от данных."
	}
	lines := []string{head}
	posting := pyEq(get(x, "check_at"), "проведение")
	if posting {
		lines = append(lines, "Заполнение 1С проверяет при проведении; при «Записать» (без проведения) – не проверяет.")
	}
	if req := items(idx(x, "required")); len(req) > 0 {
		h := "Проверяет"
		if posting {
			h = "При проведении проверяет"
		}
		lines = append(lines, h+" заполнение: "+strings.Join(uniq(strsOf(req)), ", ")+".")
	}
	post := orD(get(x, "posting"))
	empty, noRows := items(get(post, "empty")), items(get(post, "no_rows"))
	switch {
	case len(empty) > 0 || len(noRows) > 0:
		s := "Сейчас не заполнены: "
		var es []string
		for _, n := range empty {
			es = append(es, "«"+strOf(n)+"»")
		}
		s += strings.Join(es, ", ")
		if len(empty) > 0 && len(noRows) > 0 {
			s += "; "
		}
		if len(noRows) > 0 {
			var ns []string
			for _, n := range noRows {
				ns = append(ns, "«"+strOf(n)+"»")
			}
			s += "нет строк: " + strings.Join(ns, ", ")
			s += " – при проведении 1С сообщит об этом и не проведёт документ."
		} else {
			s += " – при проведении 1С сообщит «Поле \u2026 не заполнено» и не проведёт документ."
		}
		lines = append(lines, s)
	case pyEq(get(post, "cancel"), "Истина"):
		lines = append(lines, "Код проверки заполнения при проведении откажет (Отказ).")
	case pyEq(get(post, "cancel"), "неизвестно"):
		lines = append(lines, "Откажет ли код проверки заполнения при проведении, зависит от данных.")
	}
	for _, rv := range items(idx(x, "rules")) {
		r := rv.(D)
		var ns []string
		for _, n := range items(idx(r, "names")) {
			ns = append(ns, "«"+strOf(n)+"»")
		}
		h := "Платформа не проверяет"
		if truthy(idx(r, "add")) {
			h = "Проверяет и"
			if posting {
				h = "При проведении проверяет и"
			}
		}
		l := "– " + h + " " + strings.Join(ns, ", ")
		if wh := strOf(idx(r, "when")); wh != "" {
			l += ", если " + wh
		}
		if bl := get(r, "by_lib"); truthy(bl) {
			l += ": снимает " + strOf(bl)
		}
		lines = append(lines, l+".")
		lines = append(lines, "  В конфигурации: "+strOf(idx(r, "where"))+".")
		where := strOf(idx(r, "where"))
		proc := where
		if i := strings.LastIndex(where, ", стр. "); i >= 0 {
			proc = where[:i]
		}
		for _, cv := range items(get(r, "by_code")) {
			c := cv.(D)
			what := "проверка"
			if t := get(c, "text"); truthy(t) {
				what = "«" + strOf(t) + "»"
			} else if cl := get(c, "call"); truthy(cl) {
				what = "проверка в " + strOf(cl)
			}
			when := ""
			if wh := get(c, "when"); truthy(wh) {
				when = ", если " + strings.Join(strsOf(wh), "; ")
			}
			cw := strOf(idx(c, "where"))
			if strings.HasPrefix(cw, proc+", ") {
				cw = cw[len(proc)+2:]
			}
			lines = append(lines, "  Код проверяет сам «"+strOf(idx(c, "name"))+"»: "+what+when+" ("+cw+").")
		}
	}
	msgs := items(idx(x, "messages"))
	if len(msgs) > 0 {
		lines = append(lines, "Сообщения при записи:")
	}
	for _, mv := range msgs {
		m := mv.(D)
		what := "сообщение"
		if truthy(idx(m, "error")) {
			what = "ошибка"
		}
		if t := get(m, "text"); truthy(t) {
			what += " «" + strOf(t) + "»"
		}
		line := "– " + strOf(idx(m, "when")) + ": " + what
		en := asD(idx(m, "entry"))
		if en != nil && truthy(get(en, "conditions")) {
			var ec []string
			for _, c := range items(get(en, "conditions")) {
				ec = append(ec, strOf(get(c, "text")))
			}
			line += ", если " + strings.Join(ec, "; ")
		}
		if truthy(idx(m, "maybe")) {
			line += " (зависит от данных)"
		}
		lines = append(lines, line+".")
		if w := get(m, "where"); truthy(w) && !truthy(get(m, "text")) {
			lines = append(lines, "  Текст собирает: "+strOf(w)+".")
		}
		if en != nil {
			lines = append(lines, "  Вызывает: "+strOf(idx(en, "where"))+".")
		}
	}
	return strings.Join(lines, "\n")
}

// ---------- сценарий ----------

// ExplainCtx – контекст объяснения (prepare): метаданные объекта, форма, журнал и итог сценария, код конфигурации, синонимы
// опций и значения перечислений.
type ExplainCtx struct {
	Repo       *source.Repo
	T, Name    string
	FormName   string
	Meta       *meta.Meta
	Form       *base.FormModel
	Journal    D
	Result     D
	Src        SrcFn
	EnumValues EnumValuesFn
	FoSyn      D
	Own        string
	Auto       bool
	NewDoc     any
	F          D
}

var (
	reAutonum  = pyre.MustCompile(`<Autonumbering>true</Autonumbering>`, 0)
	reAutoTime = pyre.MustCompile(`<AutoTime>(\w+)</AutoTime>`, 0)
)

// PrepareWith – prepare с готовым журналом и итогом сценария (journal, result – как logic.run): f – base, form,
// existing. Ошибки исходников – исключения Python (SourceError).
func PrepareWith(repo *source.Repo, f D, journal, result D) *ExplainCtx {
	return prepare(repo, f, journal, result, nil)
}

// Prepare – prepare: контекст объяснения; журнала нет (nil) – сценарий формы с журналом (LogicRun с опциями fo).
func Prepare(repoName string, f, fo, journal D) *ExplainCtx {
	return prepare(CanvasRepo(repoName, false), f, journal, nil, func() (D, D) {
		_, j, res := LogicRun(repoName, f, fo)
		return j, res
	})
}

// ExplainScenario – run: сценарий формы с журналом (как LogicRun) или готовый журнал (journal) → (объяснения, журнал).
// fields – только эти поля (nil – все, с элементами и записью).
func ExplainScenario(repoName string, f, fo D, fields []string, journal D) (D, D) {
	c := Prepare(repoName, f, fo, journal)
	return ExplainRun(c, fields, fo), c.Journal
}

// prepare – PrepareWith; run – прогон сценария, если журнала нет (после чтения объекта и формы, как у Python).
func prepare(repo *source.Repo, f D, journal, result D, run func() (D, D)) *ExplainCtx {
	InstallLinks() // prepare импортирует wizard: links.install на весь процесс
	t, name, formName := parseBase(strOf(idx(f, "base")))
	objXML, _ := must2(repo.ObjectXML(t, name))
	m := must(meta.LoadMeta(objXML))
	m = must(meta.MergeMeta(m, must(repo.ObjectXMLExt(t, name))))
	// определяемые типы – раскрыты, как у сборки (canvas): ввод «как пользователь» (look.row_input) по типу колонки –
	// «Цена» (ОпределяемыйТип.Цена – число) получает число, а не «заполнено»
	m = must(meta.ExpandDefinedTypes(m, repo.DefinedType))
	if fn := strOf(get(f, "form")); fn != "" {
		formName = fn
	}
	if formName == "" {
		formName = must(repo.DefaultForm(t, m.Defaults))
	}
	xml, _, _ := must3(repo.FormXML(t, name, formName))
	baseXML, _ := must2(repo.FormXMLBase(t, name, formName))
	bx := ""
	if baseXML != xml {
		bx = baseXML
	}
	form := base.NewRt().NewFormModel(xml, bx, nil)
	if journal == nil && run != nil {
		journal, result = run()
	}
	if result == nil {
		result = newD()
	}
	enums := map[string][][2]string{}
	enumValues := func(n string) [][2]string {
		if v, ok := enums[n]; ok {
			return v
		}
		vals := must(meta.EnumValueNames(must(repo.EnumXMLs(n))))
		enums[n] = vals
		return vals
	}
	src := func(kind, mod, ext string) (string, bool) {
		var texts []source.Module
		switch kind {
		case "form":
			texts = must(repo.FormModules(t, name, formName))
		case "common":
			cat := must(repo.Catalog())
			n := mod
			if cat != nil && cat.Common != nil {
				if v, ok := cat.Common.Get(py.Lower(mod)); ok {
					n = v
				}
			}
			texts = must(repo.ModuleTexts("common", "", n))
		default:
			parts := strings.Split(mod, ".")
			if len(parts) < 3 {
				return "", false
			}
			tt, ok := source.RuTypes.Get(parts[0])
			if !ok {
				return "", false
			}
			k := "object"
			if kind == "manager" {
				k = "manager"
			}
			texts = must(repo.ModuleTexts(k, tt, must(repo.ProperName(tt, parts[1]))))
		}
		want := "конфигурация"
		if ext != "" {
			want = "расширение " + ext
		}
		for _, x := range texts {
			if x.From == want {
				return x.Text, true
			}
		}
		if len(texts) > 0 {
			return texts[0].Text, true
		}
		return "", false
	}
	ru := t
	for k, v := range source.RuTypes.All() {
		if v == t {
			ru = k
			break
		}
	}
	auto := reAutonum.Search(objXML) != nil
	var newDoc any
	if t == "Document" && !truthy(get(f, "existing")) {
		newDoc = ""
		if mm := reAutoTime.Search(xml); mm != nil {
			newDoc = mm.Group(1)
		}
	}
	mn := m.Name
	if mn == "" || mn == meta.NoName {
		mn = name
	}
	return &ExplainCtx{Repo: repo, T: t, Name: name, FormName: formName, Meta: m, Form: form, Journal: journal,
		Result: result, Src: src, EnumValues: enumValues, FoSyn: FoSynonyms(repo), Own: ru + "." + mn + ".",
		Auto: auto, NewDoc: newDoc, F: f}
}

// parseBase – parse_object: «Тип.Имя[.Форма]» → (Type, Имя, форма).
func parseBase(b string) (string, string, string) {
	t, name, form, err := source.ParseObject(b)
	if err != nil {
		raise(err)
	}
	if form == nil {
		return t, name, ""
	}
	return t, name, *form
}

func must2[A, B any](a A, b B, err error) (A, B) {
	if err != nil {
		raise(err)
	}
	return a, b
}

func must3[A, B, C any](a A, b B, c C, err error) (A, B, C) {
	if err != nil {
		raise(err)
	}
	return a, b, c
}

// ExplainRun – run с готовым контекстом: ({"fields", "elements", "xml_only", "write"}, журнал). fields – только эти
// поля, без элементов и записи.
func ExplainRun(c *ExplainCtx, fields []string, fo D) D {
	repo, t, name, m, form := c.Repo, c.T, c.Name, c.Meta, c.Form
	syn := must(repo.Synonyms())
	var visible D
	if v, ok := get(c.Result, "visible").(D); ok {
		visible = v
	}
	out := Explain(ExplainOpts{J: c.Journal, Src: c.Src, Meta: m, Form: form, FoSyn: c.FoSyn,
		EnumValues: c.EnumValues, Synonyms: syn, Fields: fields, Own: c.Own, Visible: visible, Autonumber: c.Auto,
		Changes: get(c.F, "change"), NewDoc: c.NewDoc})
	jr := NewJournal(c.Journal)
	cd := NewCode(jr, c.Src, m, form, c.FoSyn, c.EnumValues, c.Own)
	elements, xmlOnly := newL(), newD()
	if len(fields) == 0 {
		elements, xmlOnly = ExplainElements(jr, cd, form, m, c.Result, c.FoSyn, c.EnumValues, syn)
	}
	byObject := py.NewDict[string, []string]()
	foVals := newD()
	if exc := catchPy(func() {
		foIdx, err := repo.FunctionalOptions()
		if err != nil {
			raise(err)
		}
		if foIdx != nil && foIdx.ByObject != nil {
			byObject = foIdx.ByObject
		}
		vals, err := repo.FOValues()
		if err != nil {
			raise(err)
		}
		foVals = newD()
		if vals != nil && vals.Values != nil {
			for k, v := range vals.Values.All() {
				foVals.Set(k, v)
			}
		}
		if fo != nil {
			for k, v := range fo.All() {
				foVals.Set(k, v)
			}
		}
	}); exc != nil {
		byObject, foVals = py.NewDict[string, []string](), newD()
	}
	foOff := map[string]bool{}
	mn := m.Name
	if mn == "" || mn == meta.NoName {
		mn = name
	}
	if a := metaAttrs(m); a != nil {
		for n := range a.All() {
			lst, _ := byObject.Get(t + "." + mn + ".Attribute." + n)
			if len(lst) == 0 {
				continue
			}
			on := false
			for _, x := range lst {
				if truthy(getOr(foVals, x, true)) {
					on = true
					break
				}
			}
			if !on {
				foOff[py.Lower(n)] = true
			}
		}
	}
	var write any
	if len(fields) == 0 {
		if w := ExplainWrite(jr, cd, form, m, c.FoSyn, c.EnumValues, foOff); w != nil {
			write = w
		}
	}
	return newD("fields", out, "elements", elements, "xml_only", xmlOnly, "write", write)
}

// ---------- синонимы опций (wizard._fo_synonyms) ----------

var (
	reContentTag = pyre.MustCompile(`</?v8:content>`, 0)
	reCyr        = pyre.MustCompile(`[А-Яа-яЁё]`, 0)
)

// FoSynonyms – wizard._fo_synonyms: {опция: синоним} основной конфигурации и расширений – один раз на коммит графа.
func FoSynonyms(repo *source.Repo) D {
	build := func() (any, error) {
		out := newD()
		for _, glob := range []string{"cf/FunctionalOptions/*.xml", "cfe/*/FunctionalOptions/*.xml"} {
			matches, err := repo.SearchAll("<v8:content>", glob)
			if err != nil {
				if py.TypeOf(err) == "SourceError" {
					continue
				}
				return nil, err
			}
			for _, m := range matches {
				fp, _ := m.Get("file_path")
				p := strOf(fp)
				n := strings.TrimSuffix(p[strings.LastIndexByte(p, '/')+1:], ".xml")
				tx, _ := m.Get("text")
				text := py.Strip(reContentTag.Sub("", strOf(or(tx, "")), 0))
				ru := reCyr.Search(text) != nil
				prev, has := out.Get(n)
				if text != "" && (!has || (ru && reCyr.Search(strOf(prev)) == nil)) {
					out.Set(n, text)
				}
			}
		}
		return out, nil
	}
	got, err := repo.Cached("_fo_synonyms.json", func() (any, error) {
		v, err := build()
		if err != nil {
			return nil, err
		}
		return Canon(v), nil
	})
	if err != nil {
		if py.TypeOf(err) == "SourceError" {
			return newD()
		}
		raise(err)
	}
	d, _ := FromJSON(got).(D)
	if d == nil {
		d = newD()
	}
	return d
}
