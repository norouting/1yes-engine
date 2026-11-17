// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/logic.py
//
// Схема объекта для 1Yes.Flow, сценарий «Документ», слой логики: что делают события при открытии нового документа и
// «Записать» или «Провести» – из сводки сработавшей логики (сценарий исполняет сервис: service/flow_logic.py, сводка –
// forms.logic; viz forms не берёт – сводка приходит словарём). Слой ложится на схему метаданных (document.build) по тем
// же id: события объекта – её узлы, события формы – новые узлы под основной формой, «Значения заполнения» платформы –
// узлом в «Событиях».
package viz

import (
	"crypto/sha1"
	"encoding/hex"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// LogicVersion – формат слоя логики; меняется – кеш слоя на диске сбрасывается.
const LogicVersion = 19

// stageEvent – STAGE_EVENT: «ОбработкаЗаполнения» → Filling.
var stageEvent = func() map[string]string {
	out := map[string]string{}
	for _, e := range Events {
		out[e.Proc] = e.Name
	}
	return out
}()

// formEvents – FORM_EVENTS: имя обработчика в сводке → имя события платформы (часть id узла).
var formEvents = map[string]string{"ПриСозданииНаСервере": "OnCreateAtServer", "ПриЧтенииНаСервере": "OnReadAtServer",
	"ПриОткрытии": "OnOpen", "ПередЗаписью": "BeforeWrite", "ПередЗаписьюНаСервере": "BeforeWriteAtServer",
	"ОбработкаПроверкиЗаполненияНаСервере": "FillCheckProcessingAtServer", "ПриЗаписиНаСервере": "OnWriteAtServer",
	"ПослеЗаписиНаСервере": "AfterWriteAtServer", "ПослеЗаписи": "AfterWrite"}

// standard – STANDARD: стандартные реквизиты документа: у схемы метаданных их узлов нет.
var standard = map[string]string{"Номер": "Номер", "Дата": "Дата", "Проведен": "Проведен",
	"ПометкаУдаления": "Пометка удаления", "Ссылка": "Ссылка"}

// notCalled – NOT_CALLED: новый документ не копируют, не удаляют, проведение не отменяют.
var notCalled = []string{"OnCopy", "UndoPosting", "BeforeDelete"}

// howOf – HOW.
var howOf = map[string]string{"СообщениеПользователю": "сообщение", "Сообщить": "сообщение", "ВызватьИсключение": "ошибка",
	"ПоказатьВопрос": "вопрос", "ПоказатьПредупреждение": "предупреждение",
	"ПоказатьОповещениеПользователя": "оповещение", "проверка заполнения": "проверка заполнения",
	"ЗаписьЖурналаРегистрации": "запись журнала регистрации"}

// skipUnder – SKIP_UNDER: этапы-контейнеры, их дети – шаги пользователя, а не события объекта.
var skipUnder = []string{"Изменение полей"}

var (
	reValIdent    = pyre.MustCompile(`[A-Za-zА-Яа-яЁё_][\wЁё]*`, 0)
	reTplVar      = pyre.MustCompile(`%\w+%|%\d`, 0)
	reSpaces      = pyre.MustCompile(`\s+`, 0)
	reCtHead      = pyre.MustCompile(`^\s*(ИначеЕсли|Если|Пока|ElsIf|If|While)\s+`, pyre.I)
	reCtThen      = pyre.MustCompile(`\s(Тогда|Then)\s*(//.*)?$`, pyre.I)
	reCtTailOp    = pyre.MustCompile(`\s+(И|ИЛИ|AND|OR)\s*$`, pyre.I)
	reCtObj       = pyre.MustCompile(`\b(?:Форма\.)?(?:Объект|ЭтотОбъект|ThisObject)\.`, 0)
	reCtSplit     = pyre.MustCompile("(\x00[^\x01]*\x01)", 0)
	reCtNum       = pyre.MustCompile(`\d+\.\d+`, 0)
	reCtNe        = pyre.MustCompile(`\bне\(`, 0)
	reCnComment   = pyre.MustCompile(`//.*$`, 0)
	reCnEnum      = pyre.MustCompile(`Перечисления\.\w+\.\w+`, 0)
	reCnWord      = pyre.MustCompile(`\w+(?:\.\w+)*`, 0)
	reMsgField    = pyre.MustCompile(`^(?:объект|object)\.`, pyre.I)
	reMsgFieldOK  = pyre.MustCompile(`[\wЁё]+(\.[\wЁё]+)?`, 0)
	reNotWord     = pyre.MustCompile(`[^\wЁё]`, 0)
	reEnumRef     = pyre.MustCompile(`(?:cfg:)?EnumRef\.(.+)$`, 0)
	reWord1C      = pyre.MustCompile(`[\wЁё]+`, 0)
	reMentionQ    = pyre.MustCompile(`«([^»]+)»`, 0)
	reMentionEnum = pyre.MustCompile(`Перечисления\.\w+\.(\w+)`, 0)
)

// answers1C – _ANSWER: ответ на вопрос – значение платформы КодВозвратаДиалога (английское имя – русским, как на кнопке).
var answers1C = map[string]string{"yes": "Да", "no": "Нет", "ok": "ОК", "cancel": "Отмена", "abort": "Прервать",
	"retry": "Повторить", "ignore": "Пропустить", "timeout": "Таймаут"}

// ctWords – _WORDS.
var ctWords = map[string]string{"И": "и", "ИЛИ": "или", "НЕ": "не", "ИСТИНА": "да", "ЛОЖЬ": "нет", "AND": "и", "OR": "или",
	"NOT": "не"}

// ValueText – value_text: значение из сводки словами аналитика.
func ValueText(v any) string {
	s := pyStr(v)
	switch s {
	case "пустая ссылка", "пустая дата", "«»", "Неопределено":
		return "не заполнено"
	case "Истина":
		return "да"
	case "Ложь":
		return "нет"
	}
	if s == "неизвестно" || s == "заполнено" || reValIdent.FullMatch(s) == nil {
		return s
	}
	return source.Humanize(s)
}

// values – _values: значения словами через « / » без повторов; "" – None.
func values(vals any) string {
	var known []string
	seen := map[string]bool{}
	for _, v := range jlist(orList(vals)) {
		if isStr(v, "неизвестно") {
			continue
		}
		t := ValueText(v)
		if !seen[t] {
			seen[t] = true
			known = append(known, t)
		}
	}
	return strings.Join(known, " / ")
}

// messageTitle – _message_title: текст сообщения; шаблон – с пропусками вместо параметров; "" – без текста.
func messageTitle(m any) string {
	var t string
	switch {
	case truthy(jget(m, "text")):
		t = py.Strip(pyStr(must(m, "text")))
	case truthy(jget(m, "tpl")):
		t = py.Strip(reSpaces.Sub(" ", reTplVar.Sub("\u2026", pyStr(must(m, "tpl")), 0), 0))
	default:
		return ""
	}
	note := py.Strip(strOr(jget(m, "note")))
	switch {
	case note != "" && strings.HasSuffix(t, ":"):
		return t + " " + note
	case note != "":
		return t + " – " + note
	}
	return t
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return py.Upper(py.Slice(s, 0, 1)) + py.Lower(py.Slice(s, 1, py.Len(s)))
}

func howWord(m any) string {
	if h, ok := jget(m, "how").(string); ok {
		if w, ok := howOf[h]; ok {
			return w
		}
	}
	return "сообщение"
}

// sayText – _say_text: ход «сообщение» словами.
func sayText(m any, title string) string {
	if title == "" {
		return "Сообщение пользователю"
	}
	return capitalize(howWord(m)) + " «" + title + "»"
}

// condition – условие словами: текст и обратная ветвь.
type condition struct {
	text   string
	invert bool
}

type ctPat struct {
	re *pyre.Regexp
	fn func(m *pyre.Match) (string, bool)
}

// ConditionText – condition_text: условие строки кода словами аналитика → (текст, обратная ветвь); ok=false – не
// прочесть. names – имя реквизита или опции (переменной процедуры) → название; loose – что прочлось словами,
// остальное – кодом.
func ConditionText(src any, names *py.Dict[string, string], loose bool, et EnumTitle) (condition, bool) {
	var s string
	if truthy(src) {
		s = pyStr(src)
	}
	t := py.Strip(reCtHead.Sub("", s, 0))
	tail := ""
	if reCtThen.Search(t) != nil {
		t = reCtThen.Sub("", t, 0)
	} else {
		t = reCtTailOp.Sub("", t, 0)
		tail = " \u2026"
	}
	t = reCtObj.Sub("", t, 0)
	// колонка строки табличной части – одним именем
	var dotted []string
	for _, k := range names.Keys() {
		if strings.Contains(k, ".") {
			dotted = append(dotted, k)
		}
	}
	slices.SortStableFunc(dotted, func(a, b string) int { return py.Len(b) - py.Len(a) })
	if len(dotted) > 0 {
		names = names.Copy()
		for _, k := range dotted {
			alias := strings.ReplaceAll(k, ".", "__")
			t = pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(k)+`(?![\wЁё])`, 0).Sub(alias, t, 0)
			v, _ := names.Get(k)
			names.Set(alias, v)
		}
	}
	name := func(k string) (string, bool) { return names.Get(k) }
	pats := []ctPat{
		{pyre.Cached(`\w+\s*(?:=|<>)\s*(?:КодВозвратаДиалога|DialogReturnCode)\.(\w+)`, 0), func(m *pyre.Match) (string, bool) {
			ne := ""
			if strings.Contains(m.Group(0), "<>") {
				ne = "не "
			}
			a, ok := answers1C[py.Lower(m.Group(1))]
			if !ok {
				a = m.Group(1)
			}
			return "ответ " + ne + "«" + a + "»", true
		}},
		{pyre.Cached(`Перечисления\.(\w+)\.(\w+)`, 0), func(m *pyre.Match) (string, bool) {
			return "«" + EnumValue(et, m.Group(1), m.Group(2)) + "»", true
		}},
		// функции платформы над датой
		{pyre.Cached(`(НачалоДня|КонецДня|BegOfDay|EndOfDay)\(\s*(\w+)\s*\)`, 0), func(m *pyre.Match) (string, bool) {
			v, ok := name(m.Group(2))
			if !ok {
				return "", false
			}
			w := "конец"
			if g := m.Group(1); g == "НачалоДня" || g == "BegOfDay" {
				w = "начало"
			}
			return w + " дня " + v, true
		}},
		{pyre.Cached(`(?:ТекущаяДатаСеанса|ТекущаяДата|CurrentSessionDate|CurrentDate)\(\s*\)`, 0),
			func(*pyre.Match) (string, bool) { return "текущая дата", true }},
		{pyre.Cached(`ПолучитьФункциональнуюОпцию\(\s*"(\w+)"\s*\)`, 0), func(m *pyre.Match) (string, bool) {
			if v, ok := name(m.Group(1)); ok {
				return "опция «" + v + "»", true
			}
			return "", false
		}},
		{pyre.Cached(`Не\s+ЗначениеЗаполнено\(\s*(\w+)\s*\)`, 0), func(m *pyre.Match) (string, bool) {
			if v, ok := name(m.Group(1)); ok {
				return v + " – пусто", true
			}
			return "", false
		}},
		{pyre.Cached(`ЗначениеЗаполнено\(\s*(\w+)\s*\)`, 0), func(m *pyre.Match) (string, bool) {
			if v, ok := name(m.Group(1)); ok {
				return v + " – заполнено", true
			}
			return "", false
		}},
	}
	var alts []string
	for _, p := range pats {
		alts = append(alts, "(?:"+p.re.Pattern()+")")
	}
	rx := pyre.Cached(strings.Join(alts, "|"), 0)
	var out strings.Builder
	pos := 0
	for _, m := range rx.FindIter(t) {
		out.WriteString(t[pos:m.Start(0)])
		rep, got := "", false
		for _, p := range pats {
			if mm := p.re.FullMatch(m.Group(0)); mm != nil {
				rep, got = p.fn(mm)
				break
			}
		}
		if !got && !loose {
			return condition{}, false
		}
		if got {
			out.WriteString("\x00" + rep + "\x01")
		} else {
			out.WriteString(m.Group(0))
		}
		pos = m.End(0)
	}
	out.WriteString(t[pos:])
	t = out.String()
	var words strings.Builder
	for _, part := range reCtSplit.Split(t, 0) {
		if strings.HasPrefix(part, "\x00") {
			words.WriteString(part[1 : len(part)-1])
			continue
		}
		if strings.Contains(reCtNum.Sub("", part, 0), ".") && !loose {
			return condition{}, false // обращение через точку – не реквизит самого документа
		}
		bad := false
		w, _ := reValIdent.SubFunc(part, func(m *pyre.Match) string {
			if bad {
				return m.Group(0)
			}
			w := m.Group(0)
			if v, ok := ctWords[py.Upper(w)]; ok {
				return v
			}
			// кодом как есть: имя через точку (чужой объект, модуль), неизвестное
			if loose && (m.Start(0) > 0 && part[m.Start(0)-1] == '.' || m.End(0) < len(part) && part[m.End(0)] == '.') {
				return w
			}
			if v, ok := names.Get(w); ok {
				return v
			}
			if loose {
				return w
			}
			bad = true
			return w
		}, 0)
		if bad {
			return condition{}, false
		}
		words.WriteString(w)
	}
	text := py.Strip(reSpaces.Sub(" ", strings.ReplaceAll(words.String(), "<>", "≠"), 0))
	if strings.HasPrefix(text, "(") && strings.Count(text, "(") > strings.Count(text, ")") {
		text = py.Strip(text[1:]) // скобка закроется на следующей строке условия
	}
	text = reCtNe.Sub("не (", text, 0)
	var vals []string
	seen := map[string]bool{}
	for _, v := range names.Values() {
		if !seen[v] {
			seen[v] = true
			vals = append(vals, v)
		}
	}
	slices.SortStableFunc(vals, func(a, b string) int { return py.Len(b) - py.Len(a) })
	var esc []string
	for _, v := range vals {
		esc = append(esc, pyre.Escape(v))
	}
	titles := strings.Join(esc, "|")
	if titles != "" && tail == "" {
		// только целое условие: «не Операция = «X»» → «Операция ≠ «X»»
		text = pyre.Cached(`^не (`+titles+`) = ([^ ]+(?: [^ ]+)*?)$`, 0).Sub(`\1 ≠ \2`, text, 0)
		// булев реквизит или опция сами по себе – вопрос; «не X» – тот же вопрос, ветвь обратная
		if m := pyre.Cached(`(не )?((?:опция «)?(?:`+titles+`)»?)`, 0).FullMatch(text); m != nil {
			g1, _ := m.GroupOK(1)
			return condition{m.Group(2) + "?" + tail, g1 != ""}, true
		}
	}
	if strings.HasPrefix(text, "ответ ") {
		text = "О" + text[len("о"):]
	}
	if text == "" {
		return condition{}, false
	}
	return condition{text + tail, false}, true
}

// ConditionNames – condition_names: имена реквизитов и опций документа, которые читает условие строки кода, – по
// порядку, без повторов.
func ConditionNames(src any, names func(string) bool) []string {
	var s string
	if truthy(src) {
		s = pyStr(src)
	}
	t := reCnComment.Sub("", s, 0)
	t = reCtObj.Sub("", t, 0)
	t = reCnEnum.Sub("", t, 0)
	var out []string
	seen := map[string]bool{}
	for _, w := range reCnWord.FindAll(t) {
		if !names(w) {
			w, _, _ = strings.Cut(w, ".")
		}
		if names(w) && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// key8 – _key: первые 8 знаков sha1 частей через «|».
func key8(parts ...any) string {
	var ss []string
	for _, p := range parts {
		ss = append(ss, pyStr(p))
	}
	h := sha1.Sum([]byte(strings.Join(ss, "|")))
	return hex.EncodeToString(h[:])[:8]
}

func intOf(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// under – _under: имя верхнего этапа, под которым этап i (сам – если верхний).
func under(stages []any, i int) any {
	for {
		p := jget(stages[i], "parent")
		if p == nil {
			break
		}
		n, ok := intOf(p)
		if !ok {
			py.Throw("TypeError", "'<=' not supported between instances of 'int' and '"+typeName(p)+"'")
		}
		if !(0 <= n && n < int64(i)) {
			break
		}
		i = int(n)
	}
	return must(stages[i], "stage")
}

// deferred – _deferred: после этапа i под тем же этапом платформы – обработчик ожидания формы, а в нём – запись.
func deferred(stages []any, i int) bool {
	parent := jget(stages[i], "parent")
	for j := i + 1; j < len(stages); j++ {
		st := stages[j]
		if !pyEq(jget(st, "parent"), parent) || !strings.HasPrefix(pyStr(must(st, "stage")), "Обработчик ожидания") {
			continue
		}
		for _, x := range stages[j+1:] {
			if pyEq(jget(x, "parent"), int64(j)) {
				return true
			}
		}
	}
	return false
}

// ---------- перечисления ----------

var (
	enumMu    sync.Mutex
	enumCache = map[[3]string][][2]string{}
)

// enumChoices – _enum_choices: значения перечисления → [(имя, представление)] (на коммит конфигурации – в памяти).
func enumChoices(repo *source.Repo, name string) [][2]string {
	key := [3]string{repo.Name, repo.Sha, name}
	enumMu.Lock()
	got, ok := enumCache[key]
	enumMu.Unlock()
	if ok {
		return slices.Clone(got)
	}
	xmls, err := repo.EnumXMLs(name)
	throwErr(err)
	out, err := meta.EnumValueNames(xmls)
	throwErr(err)
	enumMu.Lock()
	enumCache[key] = out
	enumMu.Unlock()
	return slices.Clone(out)
}

// lowerName – n.lower() имени значения перечисления: имени нет (None) – AttributeError.
func lowerName(n string) string {
	if n == meta.NoName {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
	}
	return py.Lower(n)
}

// enumTitleOf – _enum_title: (перечисление, имя значения) → синоним | ""; значения читаются раз за сборку.
func enumTitleOf(repo *source.Repo) EnumTitle {
	cache := map[string]map[string]string{}
	return func(enum, name string) string {
		c, ok := cache[enum]
		if !ok {
			c = map[string]string{}
			if err := catchAll(func() {
				for _, vn := range enumChoices(repo, enum) {
					if vn[1] != "" {
						c[lowerName(vn[0])] = vn[1]
					}
				}
			}); err != nil {
				c = map[string]string{} // перечисления нет в исходниках: по имени
			}
			cache[enum] = c
		}
		return c[py.Lower(name)]
	}
}

// ---------- сборка слоя ----------

// docMeta – метаданные документа для профиля: типы реквизитов (attrs) и колонки табличных частей (cols).
type docMeta struct {
	m *meta.Meta // nil – не прочитаны
}

// attr – attrs.get(nm): типы реквизита; ok=false – реквизита нет.
func (d docMeta) attr(nm string) ([]string, bool) {
	if d.m == nil {
		return nil, false
	}
	a, ok := d.m.Attrs.Get(nm)
	if !ok {
		return nil, false
	}
	return a.Types, true
}

// col – (cols.get(ts) or {}).get(c): колонка табличной части | nil.
func (d docMeta) col(ts, c string) *meta.Attr {
	if d.m == nil {
		return nil
	}
	t, ok := d.m.TS.Get(ts)
	if !ok {
		return nil
	}
	a, _ := t.Cols.Get(c)
	return a
}

// hasTS – ts in cols.
func (d docMeta) hasTS(ts string) bool {
	if d.m == nil {
		return false
	}
	return d.m.TS.Has(ts)
}

type step struct {
	eid string
	st  any
}

// LogicBuild – build: слой логики: schema – схема метаданных объекта (Build), scenario – {run, summary, first?,
// checked?, ...} сервиса (словари D) → {version, run, key, nodes, edges, states, marks, notes, diagram, profile, ...}.
// opening – ещё и шаги открытия формы (заполнение нового, копирование, обработчики открытия) развилками, как шаги
// диаграммы: «open» – {steps} (лента реквизита). Значения перечислений в текстах условий – синонимами конфигурации.
func LogicBuild(repo *source.Repo, schema any, scenario D, opening bool) (out D, err error) {
	et := enumTitleOf(repo)
	err = catchAll(func() { out = logicBuild(repo, schema, scenario, et, opening) })
	return out, err
}

func logicBuild(repo *source.Repo, schema any, scenario D, et EnumTitle, opening bool) D {
	root := pyStr(must(schema, "root"))
	have := py.NewDict[string, any]()
	for _, n := range jlist(must(schema, "nodes")) {
		have.Set(pyStr(must(n, "id")), n)
	}
	syn, err := repo.Synonyms()
	throwErr(err)
	s := NewSchema(root)
	states, marks := newD(), newD()
	run := pyStr(must(scenario, "run"))
	summary := must(scenario, "summary")
	stages := jlist(orList(jget(summary, "stages")))
	enumOf := func(e string) [][2]string { return enumChoices(repo, e) }

	mainForm := ""
	for _, n := range jlist(must(schema, "nodes")) {
		if !isStr(must(n, "kind"), "form") || !pyIn("основная", orList(jget(n, "badges"))) {
			continue
		}
		for _, r := range jlist(orList(jget(orDict(jget(n, "info")), "rows"))) {
			if pyEq(r, []any{"Роль", "основная форма объекта"}) {
				mainForm = pyStr(must(n, "id"))
				break
			}
		}
		if mainForm != "" {
			break
		}
	}

	// field – реквизит (колонка – «ТЧ.Колонка») → id узла; нет в схеме – новый узел реквизита.
	field := func(nm string, title any) string {
		var fid string
		if ts, col, ok := strings.Cut(nm, "."); ok {
			fid = root + ".TabularSection." + ts + ".Attribute." + col
		} else if have.Has(root + ".TabularSection." + nm) {
			fid = root + ".TabularSection." + nm
		} else {
			fid = root + ".Attribute." + nm
		}
		if !have.Has(fid) {
			std, isStd := standard[nm]
			t := title
			if !truthy(t) {
				if isStd && std != "" {
					t = std
				} else {
					t = source.Humanize(lastPart(nm, "."))
				}
			}
			var sub any
			if isStd {
				sub = "стандартный реквизит"
			}
			s.Node(fid, "attribute", pyStr(t), "name", nm, "group", "composition", "sub", sub)
		}
		return fid
	}
	option := func(nm string) string {
		oid := "FunctionalOption." + nm
		if !have.Has(oid) {
			t, _ := syn.Get(source.Object{Type: "FunctionalOption", Name: nm})
			s.Node(oid, "option", orStr(t, source.Humanize(nm)), "name", nm, "group", "environment",
				"ref", newD("type", "FunctionalOption", "name", nm))
		}
		return oid
	}
	group := func(eid, key, title string, n int) string {
		cid := eid + "#" + key
		s.Node(cid, "category", title, "group", "behavior", "count", int64(n), "expand", "closed")
		s.Member(eid, cid, "", "")
		states.Set(cid, "on")
		return cid
	}
	edge := func(src, dst, kind, label string, maybe bool) D {
		st := "on"
		if maybe {
			st = "maybe"
		}
		e := s.Edge(src, dst, kind, label)
		e.Set("state", st)
		return e
	}
	type acc struct {
		labels []string
		maybe  bool
	}
	gather := func(a *py.Dict[string, *acc], fid string, vals any, maybe bool) {
		x, ok := a.Get(fid)
		if !ok {
			x = &acc{maybe: true}
			a.Set(fid, x)
		}
		if l := values(vals); l != "" {
			x.labels = append(x.labels, l)
		}
		x.maybe = x.maybe && maybe
	}
	labelOf := func(a *acc) string {
		var ls []string
		seen := map[string]bool{}
		for _, l := range a.labels {
			if !seen[l] {
				seen[l] = true
				ls = append(ls, l)
			}
		}
		return strings.Join(ls, " / ")
	}
	// eventNode – узел события этапа st; этап не событие объекта или формы – "".
	eventNode := func(st any) string {
		stage, kind := pyStr(must(st, "stage")), must(st, "kind")
		switch {
		case isStr(kind, "платформа"):
			if stage != "Значения заполнения" {
				return ""
			}
			eid := root + "#event.FillValues"
			s.Node(eid, "event", "Значения заполнения", "name", "ЗначенияЗаполнения", "group", "behavior",
				"badges", []any{"платформа"}, "expand", "closed",
				"info", newD("rows", []any{[]any{"Что это", "платформа заполняет новый объект значениями из свойств реквизитов"}}))
			if have.Has(root + "#events") {
				s.Member(root+"#events", eid, "", "")
			}
			return eid
		case isStr(kind, "объект"):
			ev := stageEvent[stage]
			if ev == "" {
				return ""
			}
			eid := root + "#event." + ev
			if !have.Has(eid) {
				s.Node(eid, "event", source.Humanize(stage), "name", stage, "group", "behavior", "expand", "closed")
				if have.Has(root + "#events") {
					s.Member(root+"#events", eid, "", "")
				}
			}
			if have.Has(eid + ".own") {
				states.Set(eid+".own", "on")
			}
			for _, h := range have.Keys() {
				if strings.HasPrefix(h, eid+".ext.") {
					states.Set(h, "on")
				}
			}
			return eid
		case isStr(kind, "форма") && mainForm != "" && !strings.HasPrefix(stage, "Обработчик ожидания"):
			ev, ok := formEvents[stage]
			if !ok {
				ev = stage
			}
			eid := mainForm + "#event." + ev
			s.Node(eid, "event", source.Humanize(stage), "name", stage, "group", "behavior", "expand", "closed",
				"badges", []any{"форма"})
			s.Member(mainForm, eid, "", "")
			return eid
		}
		return ""
	}

	type fillEdge struct {
		e      D
		eid    string
		name   string
		wheres []string
	}
	var fillEdges []fillEdge // (связь «Заполняет», событие, реквизит, места в коде) – «чем» после всех этапов
	var steps []step         // этапы записи или проведения по порядку – диаграмма проведения
	var opened []step        // этапы открытия формы – только по запросу (opening)
	for i, st := range stages {
		if slices.Contains(skipUnder, pyStr(under(stages, i))) && !opening {
			continue
		}
		eid := eventNode(st)
		if eid == "" {
			continue
		}
		if u := pyStr(under(stages, i)); u == "Запись" || u == "Проведение" {
			steps = append(steps, step{eid, st})
		} else if opening && (u == "Открытие формы" || u == "Изменение полей") {
			opened = append(opened, step{eid, st})
		}
		states.Set(eid, "on")
		refuse := jget(orDict(jget(st, "outcome")), "Отказ")
		switch {
		case isStr(refuse, "Истина") && deferred(stages, i):
			// форма отказала в записи и записывает сама – обработчиком ожидания: запись не остановлена, а отложена
			marks.Set(eid, []any{"откладывает запись"})
		case isStr(refuse, "Истина"):
			marks.Set(eid, []any{"отказ"})
		case isStr(refuse, "неизвестно"):
			marks.Set(eid, []any{"может отказать"})
		}

		type fillSrc struct {
			name   string
			wheres []string
		}
		fills, srcs := py.NewDict[string, *acc](), py.NewDict[string, *fillSrc]()
		for _, x := range jlist(orList(jget(st, "filled"))) {
			if isStr(jget(x, "of"), "объект") {
				nm := pyStr(must(x, "name"))
				fid := field(nm, jget(x, "title"))
				gather(fills, fid, jget(x, "values"), truthy(jget(x, "maybe")))
				src := srcs.SetDefault(fid, &fillSrc{name: nm})
				for _, w := range jlist(orList(jget(x, "where"))) {
					src.wheres = append(src.wheres, pyStr(w))
				}
			}
		}
		if fills.Len() > 0 {
			cid := group(eid, "fills", "Заполняет", fills.Len())
			for fid, a := range fills.All() {
				src, _ := srcs.Get(fid)
				fillEdges = append(fillEdges, fillEdge{edge(cid, fid, "fills", labelOf(a), a.maybe), eid, src.name, src.wheres})
			}
		}

		inputs := py.NewDict[string, *acc]()
		for _, d := range jlist(orList(jget(st, "decisions"))) {
			k := jget(d, "kind")
			if !isStr(k, "attr") && !isStr(k, "fo") {
				continue
			}
			var iid string
			if isStr(must(d, "kind"), "attr") {
				iid = field(pyStr(must(d, "name")), nil)
			} else {
				iid = option(pyStr(must(d, "name")))
			}
			places := jlist(orList(jget(d, "places")))
			all := len(places) > 0
			for _, p := range places {
				if !truthy(jget(p, "maybe")) {
					all = false
					break
				}
			}
			gather(inputs, iid, jget(d, "values"), all)
		}
		if inputs.Len() > 0 {
			cid := group(eid, "if", "Зависит от", inputs.Len())
			for iid, a := range inputs.All() {
				edge(cid, iid, "if", labelOf(a), a.maybe)
			}
		}

		type msg struct {
			title, how string
			rows       []any
			maybe      bool
		}
		msgs := py.NewDict[string, *msg]()
		silent := 0
		for _, m := range jlist(orList(jget(st, "messages"))) {
			title := messageTitle(m)
			if title == "" {
				silent++
				continue
			}
			mid := eid + "#say." + key8(title)
			if x, ok := msgs.Get(mid); ok {
				x.maybe = x.maybe && truthy(jget(m, "maybe"))
				continue
			}
			how := howWord(m)
			rows := []any{[]any{"Как", how}}
			fname := reMsgField.Sub("", strOr(jget(m, "field")), 0)
			if fname != "" && reMsgFieldOK.FullMatch(fname) != nil {
				fid := field(fname, nil)
				var n any = canon.Obj{}
				if h, ok := have.Get(fid); ok && truthy(h) {
					n = h
				} else if sn, ok := s.Nodes.Get(fid); ok && truthy(sn) {
					n = sn
				}
				t := jget(n, "title")
				if !truthy(t) {
					t = source.Humanize(fname)
				}
				rows = append(rows, []any{"Поле", t})
			}
			msgs.Set(mid, &msg{title, how, rows, truthy(jget(m, "maybe"))})
		}
		if msgs.Len() > 0 { // без текста – только числом у группы; одних таких группа не нужна
			cid := group(eid, "says", "Сообщения", msgs.Len())
			if silent > 0 {
				n, _ := s.Nodes.Get(cid)
				n.Set("info", newD("rows", []any{[]any{"Ещё без текста", itoa(silent)}}))
			}
			for mid, m := range msgs.All() {
				var badges any
				if m.how == "ошибка" || m.how == "вопрос" {
					badges = []any{m.how}
				}
				s.Node(mid, "message", m.title, "group", "behavior", "badges", badges, "info", newD("rows", m.rows))
				s.Member(cid, mid, "", "")
				if m.maybe {
					states.Set(mid, "maybe")
				} else {
					states.Set(mid, "on")
				}
			}
		}

		if isStr(must(st, "stage"), "ОбработкаПроверкиЗаполнения") && truthy(jget(scenario, "checked")) {
			checked := jlist(must(scenario, "checked"))
			cid := group(eid, "checks", "Проверяет", len(checked))
			blank := map[string]bool{}
			for _, x := range jlist(orList(jget(orDict(jget(scenario, "first")), "change_names"))) {
				blank[pyStr(x)] = true
			}
			for _, x := range checked {
				nm := pyStr(x)
				fid := field(nm, nil)
				// подпись – только у того, без чего первая попытка не провела
				label := ""
				if first, _, _ := strings.Cut(nm, "."); blank[first] {
					label = "пусто – не проведёт"
				}
				edge(cid, fid, "checks", label, false)
			}
		}
	}

	// не вызывается в этом сценарии: новый документ не копируют и не удаляют; «Записать» проводимого – без проверки
	// заполнения и проведения
	kids := map[string][]string{}
	for _, e := range jlist(must(schema, "edges")) {
		if isStr(must(e, "kind"), "in") {
			f := pyStr(must(e, "from"))
			kids[f] = append(kids[f], pyStr(must(e, "to")))
		}
	}
	evs := slices.Clone(notCalled)
	if run == "write" {
		evs = append(evs, "FillCheckProcessing", "Posting")
	}
	for _, ev := range evs {
		eid := root + "#event." + ev
		if have.Has(eid) && !states.Has(eid) {
			// событие не вызывается – и всё, что внутри: свой обработчик, расширения, подписки (и их группа)
			todo := []string{eid}
			for len(todo) > 0 {
				nid := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				if !states.Has(nid) {
					states.Set(nid, "off")
					todo = append(todo, kids[nid]...)
				}
			}
		}
	}

	// чем события заполнили реквизиты – словами по присваиванию в их коде (у связи «Заполняет» – how)
	if len(fillEdges) > 0 {
		_, _, info := nameInfo(schema, s, syn)
		c := &lctx{repo: repo, info: info, run: run, et: et, cache: map[modKey][][]string{}, readers: map[rdKey]*Reader{}}
		for _, fe := range fillEdges {
			var wheres []string
			for _, w := range fe.wheres {
				if !slices.Contains(wheres, w) {
					wheres = append(wheres, w)
				}
			}
			if how := c.fillHow(fe.eid, fe.name, wheres); how != "" {
				fe.e.Set("how", how)
			}
		}
	}

	notes := []any{"Что делают подписки на события, пока не показываем"}
	dg := diagram(repo, schema, steps, s, states, marks, summary, run, syn, et)
	var openSteps any
	if opening {
		openSteps = must(diagram(repo, schema, opened, s, states, marks, summary, run, syn, et).out, "steps")
	}
	first := jget(scenario, "first")
	var dm docMeta
	if e := catchAll(func() {
		obj := pyStr(must(must(schema, "key"), "object"))
		t, name, ok := strings.Cut(obj, ".")
		if !ok {
			py.Throw("ValueError", unpackMsg(1, 2))
		}
		l, err := load(repo, t, name)
		throwErr(err)
		dm = docMeta{l.meta}
	}); e != nil {
		dm = docMeta{} // метаданные не прочитаны: у профиля переключатель «пусто / заполнено»
	}
	// что пришлось заполнить, чтобы провести, – в начале профиля; ввод в форме, «нет в базе», предположения (узлы – до
	// s.out(): новые попадут в слой)
	var filled [][2]string
	filledNames := map[string]bool{}
	for _, x := range jlist(orList(jget(orDict(first), "change_names"))) {
		nm := pyStr(x)
		filled = append(filled, [2]string{nm, field(nm, nil)})
		filledNames[nm] = true
	}
	logic, counts := dg.assume, dg.counts
	info, reader := dg.info, dg.reader
	given := py.NewDict[string, any]()
	for _, kv := range pairsOf(jget(orDict(jget(scenario, "set")), "values")) {
		given.Set(kv.K, kv.V)
	}
	var base []any
	if run == "post" {
		base = baseRows(repo, scenario, summary, s, nil)
	}
	extra := append(dataRows(scenario, summary, dm, field, given, filledNames), base...)
	extra = append(extra, logic...)
	if run == "post" {
		haveRows := map[string]bool{}
		for _, r := range extra {
			haveRows[pyStr(must(r, "name"))] = true
		}
		for nm := range filledNames {
			haveRows[nm] = true
		}
		extra = append(extra, emptyRows(jget(scenario, "movements"), dm, field, given, haveRows, enumOf)...)
	}
	nodes := dList(s.Nodes.Values())
	edges := dList(s.Edges.Values())
	for _, e := range edges {
		st, ok := states.Get(pyStr(must(e, "to")))
		if !ok {
			st = "on"
		}
		e.(D).SetDefault("state", st)
	}
	// профиль – что читают шаги диаграммы (открытие формы – не процесс записи или проведения)
	own := map[string]bool{}
	for _, st := range dg.steps {
		own[pyStr(must(st, "id"))+"#if"] = true
	}
	var ownEdges []any
	for _, e := range edges {
		if own[pyStr(must(e, "from"))] {
			ownEdges = append(ownEdges, e)
		}
	}
	byID := py.NewDict[string, any]()
	for _, n := range append(slices.Clone(jlist(must(schema, "nodes"))), nodes...) {
		byID.Set(pyStr(must(n, "id")), n)
	}
	entered := py.NewDict[string, any]()
	for _, x := range jlist(orList(jget(scenario, "entered"))) {
		t := jlist(x)
		if len(t) != 3 {
			py.Throw("ValueError", unpackMsg(len(t), 3))
		}
		entered.Set(pyStr(t[0]), t[1])
	}
	prof := profile(ownEdges, byID, dm, enumOf, filled, mentions(dg.steps), given, extra, entered)
	mvs := jget(scenario, "movements")
	if run == "post" && mvs != nil {
		baseBy := map[string]any{}
		for _, r := range base {
			baseBy[pyStr(must(r, "name"))] = r
		}
		recs := records(mvs, baseBy, repo, et)
		more, mechs := RecordsBuild(mvs, repo, dm.m, info.Dict, reader, root, et)
		titles := TitlesFor(dm.m, jlist(orList(mvs)), repo, et)
		for i := 0; i < len(recs) && i < len(more); i++ {
			r, x := recs[i].(D), more[i].(D)
			x.Delete("rows") // записи – из records: значения перечислений там уже синонимами
			for k, v := range x.All() {
				r.Set(k, v)
			}
			if fs := jget(r, "fields"); truthy(fs) {
				r.Set("fields", originOf(fs, titles))
			}
			for _, p := range jlist(orList(jget(r, "per"))) {
				if fs := jget(p, "fields"); truthy(fs) {
					setKey(p, "fields", originOf(fs, titles))
				}
			}
		}
		// реквизиты, которые читают условия записей, а логика шагов – нет: в профиль со значением прогона
		prof = sortedProfile(append(prof, recordRows(recs, mvs, prof, dm, info.Dict, enumOf, given)...))
		// поля таблиц базы из условий записей, которых в «Нет в базе» нет, – строки (задать значение составного типа)
		names := map[string]bool{}
		for _, r := range prof {
			names[pyStr(jget(r, "name"))] = true
		}
		var keys []string
		for _, k := range condBaseKeys(recs) {
			if !names[k] {
				keys = append(keys, k)
			}
		}
		fresh := map[string]bool{} // строки, которых не было: часть над ними – «сначала поле» (needVia)
		if len(keys) > 0 {
			got := baseRows(repo, scenario, summary, nil, keys) // слой уже собран
			for _, r := range got {
				fresh[pyStr(must(r, "id"))] = true
			}
			prof = sortedProfile(append(prof, got...))
		}
		postedVals := postFills(summary)
		posted(prof, mvs, dm, enumOf, dg.steps, edges, postedVals)
		for _, x := range recs {
			r := x.(D)
			if got := RecordReads(r, prof, info.Dict); len(got) > 0 {
				r.Set("reads", got)
			}
			w := jget(r, "when")
			if !truthy(w) {
				continue
			}
			if h, ok := jget(w, "holds").(bool); ok && !h && truthy(jget(w, "expr")) {
				var m any = newD()
				for _, y := range jlist(orList(mvs)) {
					if pyEq(jget(y, "register"), jget(r, "register")) {
						m = y
						break
					}
				}
				doc := newD("Проведен", "Истина") // _POSTING_SETS
				for k, v := range postedVals.All() {
					doc.Set(k, v)
				}
				for _, kv := range dictItems(orDict(jget(m, "doc"))) {
					doc.Set(kv.K, kv.V)
				}
				for _, kv := range dictItems(orDict(jget(orDict(jget(m, "empty")), "doc"))) {
					doc.Set(kv.K, kv.V)
				}
				words := func(nm, raw any) string { return valueWords(nm, raw, dm, enumOf) }
				// строки каких табличных частей читает запись (ERP ПКО: активация подарочных сертификатов – по объекту
				// расчетов строк расшифровки, а не реквизиту шапки того же типа)
				var tabs []string
				for _, p := range jlist(orList(jget(orDict(jget(m, "empty")), "parts"))) {
					rows := orDict(jget(p, "rows"))
					if isStr(jget(rows, "k"), "ts") && truthy(jget(rows, "ts")) {
						tabs = append(tabs, pyStr(must(rows, "ts")))
					}
				}
				need := needVia(Need(must(w, "expr"), prof, doc, words), &prof, doc, dm, field, words, fresh, tabs)
				var reads any
				for _, y := range jlist(orList(jget(m, "when"))) {
					if pyEq(jget(y, "at"), jget(w, "at")) {
						reads = jget(y, "reads")
						break
					}
				}
				need = needFlow(need, &prof, reads, dm, field)
				if len(need) > 0 {
					setKey(w, "need", need)
				}
			}
		}
		dg.out.Set("records", recs)
		if len(mechs) > 0 {
			dg.out.Set("mechs", mechs)
		}
	}
	key := copyD(must(schema, "key"))
	key.Set("run", run)
	out := newD("version", int64(LogicVersion), "run", run, "key", key, "nodes", nodes, "edges", edges,
		"states", states, "marks", marks, "notes", notes, "diagram", dg.out, "profile", prof)
	if set := jget(scenario, "set"); truthy(set) {
		out.Set("set", set)
	}
	if opening {
		out.Set("open", newD("steps", openSteps))
	}
	if made := jget(scenario, "made"); truthy(made) {
		out.Set("made", made)
	}
	if truthy(must(counts, "logic")) || truthy(must(counts, "service")) {
		out.Set("assumed", counts)
	}
	if truthy(first) {
		f := newD()
		for _, k := range []string{"not_filled", "no_rows"} {
			if v := jget(first, k); truthy(v) {
				f.Set(k, must(first, k))
			}
		}
		out.Set("first", f)
	}
	return out
}

// originOf – {f: lin_origin(o, titles) for f, o in fields.items()}.
func originOf(fields any, titles *Titles) D {
	out := newD()
	for _, kv := range dictItems(fields) {
		out.Set(kv.K, LinOrigin(kv.V, titles))
	}
	return out
}

// pairsOf – dict(x): пары [[ключ, значение]] или словарь → ключ, значение по порядку.
func pairsOf(v any) []canon.KV {
	if !truthy(v) {
		return nil
	}
	if isDict(v) {
		return dictItems(v)
	}
	var out []canon.KV
	for _, x := range jlist(v) {
		p := jlist(x)
		if len(p) != 2 {
			py.Throw("ValueError", "dictionary update sequence element #"+itoa(len(out))+" has length "+itoa(len(p))+
				"; 2 is required")
		}
		out = append(out, canon.KV{K: pyStr(p[0]), V: p[1]})
	}
	return out
}

// profileText – _profile_text: значение строки профиля «ввод» и «нет в базе» словами аналитика.
func profileText(v any) string {
	if b, ok := v.(bool); ok {
		if b {
			return "да"
		}
		return "нет"
	}
	switch {
	case isStr(v, "Истина"):
		return "да"
	case isStr(v, "Ложь"):
		return "нет"
	case v == nil:
		return "не заполнено"
	}
	if s, ok := v.(string); ok {
		switch s {
		case "пустая ссылка", "пустая дата", "пустая строка", "Неопределено", "":
			return "не заполнено"
		}
	}
	return pyStr(v)
}

// stdKind – _STD_KIND: стандартные реквизиты документа – их типов нет в метаданных объекта.
var stdKind = map[string]string{"Номер": "filled", "Дата": "date", "Проведен": "bool", "ПометкаУдаления": "bool"}

// kindOf2 – _kind_of: типы реквизита → переключатель профиля и имя перечисления ("" – None).
func kindOf2(types []string) (string, string) {
	if len(types) == 1 {
		switch t := types[0]; t {
		case "xs:boolean":
			return "bool", ""
		case "xs:decimal":
			return "number", ""
		case "xs:dateTime":
			return "date", ""
		default:
			if m := reEnumRef.Match(t); m != nil {
				return "enum", m.Group(1)
			}
		}
	}
	return "filled", ""
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func choicesOf(names [][2]string) []any {
	out := []any{}
	seen := map[string]bool{}
	for _, n := range names {
		if !seen[n[1]] {
			seen[n[1]] = true
			out = append(out, n[1])
		}
	}
	return out
}

// dataRows – _data_rows: строки профиля «Провести»: ввод пользователя (input) и значения, которые исполнитель счёл
// пустыми (data).
func dataRows(scenario D, summary any, dm docMeta, field func(string, any) string, given *py.Dict[string, any],
	filled map[string]bool) []any {
	var rows []any
	seen := map[string]bool{}
	for nm := range filled {
		seen[nm] = true
	}
	kind := func(nm string) (string, string) {
		t, c, _ := strings.Cut(nm, ".")
		if c != "" {
			if a := dm.col(t, c); a != nil {
				return kindOf2(a.Types)
			}
			return kindOf2(nil)
		}
		types, _ := dm.attr(nm)
		return kindOf2(types)
	}
	row := func(nm string, value any, section string) {
		if seen[nm] || (!strings.Contains(nm, ".") && filled[nm]) {
			return
		}
		seen[nm] = true
		var typ, enum string
		if k, ok := stdKind[nm]; ok {
			typ = k
		} else {
			typ, enum = kind(nm)
		}
		if typ == "filled" {
			switch value.(type) {
			case int64, float64, int, *big.Int:
				typ = "number" // тип не прочитан, а ввели число
			}
		}
		nid := field(nm, nil)
		kindName := "attribute"
		if strings.Contains(nm, ".") {
			kindName = "column"
		}
		r := newD("id", nid, "name", nm, "kind", kindName, "title", source.Humanize(lastPart(nm, ".")),
			"value", profileText(value), "type", typ, "section", section, "_enum", orNil(enum))
		switch typ {
		case "bool":
			r.Set("choices", []any{"да", "нет"})
		case "filled":
			r.Set("choices", []any{"пусто", "заполнено"})
		}
		rows = append(rows, r)
	}
	for _, x := range jlist(orList(jget(scenario, "entered"))) {
		t := jlist(x)
		if len(t) != 3 {
			py.Throw("ValueError", unpackMsg(len(t), 3))
		}
		nm := pyStr(t[0])
		if isStr(t[2], "input") || given.Has(nm) {
			v := t[1]
			if g, ok := given.Get(nm); ok {
				v = g
			}
			row(nm, v, "input")
		}
	}
	for _, a := range jlist(orList(jget(orDict(jget(summary, "assumptions")), "data"))) {
		key := pyStr(must(a, "key"))
		nm := ""
		if strings.HasPrefix(key, "Объект.") {
			_, nm, _ = strings.Cut(key, ".")
		} else if first, _, _ := strings.Cut(key, "."); dm.hasTS(first) {
			nm = key
		}
		// служебное – поля на форме нет: пользователь его не видит, аналитику не нужно
		of, isB := jget(a, "on_form").(bool)
		if nm != "" && (!(isB && !of) || given.Has(nm)) {
			v := jget(a, "value")
			if g, ok := given.Get(nm); ok {
				v = g
			}
			row(nm, v, "data")
		}
	}
	return rows
}

// valueWords – _value_words: значение реквизита или колонки, как его прочитало проведение, → словами профиля.
func valueWords(nm, raw any, dm docMeta, enumOf func(string) [][2]string) string {
	s := pyStr(nm)
	ts, col := "", s
	if i := strings.LastIndex(s, "."); i >= 0 {
		ts, col = s[:i], s[i+1:]
	}
	var types []string
	if ts != "" {
		if a := dm.col(ts, col); a != nil {
			types = a.Types
		}
	} else {
		types, _ = dm.attr(s)
	}
	// стандартный реквизит («Проведен», «Пометка удаления») – вид по платформе
	var kind, enum string
	if k, ok := stdKind[s]; ok && ts == "" && len(types) == 0 {
		kind = k
	} else {
		kind, enum = kindOf2(types)
	}
	var names [][2]string
	if enum != "" {
		names = enumOf(enum)
	}
	return docText(raw, kind, names)
}

// docText – _doc_text: значение реквизита, как его прочитало проведение, → словами профиля по переключателю.
func docText(raw any, kind any, names [][2]string) string {
	value := "не заполнено"
	if !isStr(raw, "«»") {
		value = profileText(raw)
	}
	if value == "не заполнено" {
		return value
	}
	if len(names) > 0 {
		r := pyStr(raw)
		for _, n := range names {
			if lowerName(n[0]) == py.Lower(r) {
				if n[1] != "" {
					return n[1]
				}
				break
			}
		}
		return source.Humanize(r)
	}
	if isStr(kind, "filled") {
		return "заполнено"
	}
	return value
}

// pyFloat – float(s) Python для строки: пробелы по краям, знак, «_» между цифрами, inf / nan; не число – ok=false.
func pyFloat(s string) (float64, bool) {
	t := py.Strip(s)
	if reFloatPy.FullMatch(t) == nil {
		return 0, false
	}
	t = strings.ReplaceAll(t, "_", "")
	l := strings.ToLower(strings.TrimLeft(t, "+-"))
	neg := strings.HasPrefix(t, "-")
	switch l {
	case "inf", "infinity":
		if neg {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	case "nan":
		return math.NaN(), true
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

var reFloatPy = pyre.MustCompile(`[+-]?(?:(?:[0-9](?:_?[0-9])*)?\.[0-9](?:_?[0-9])*(?:[eE][+-]?[0-9](?:_?[0-9])*)?|`+
	`[0-9](?:_?[0-9])*\.?(?:[eE][+-]?[0-9](?:_?[0-9])*)?|(?i:inf|infinity|nan))`, 0)

// tri – bool | None Python: -1 – None, 0 – False, 1 – True.
type tri int8

func triOf(b bool) tri {
	if b {
		return 1
	}
	return 0
}

// Need – _need: условие «когда пишет» не выполняется – что задать, чтобы выполнилось: ветка «или», где задать меньше
// всего, – её невыполненные части; [] – выполняется или не понять.
func Need(expr any, prof []any, doc D, words func(nm, raw any) string) []any {
	rows := py.NewDict[string, any]()
	for _, p := range prof {
		rows.Set(pyStr(must(p, "id")), p)
	}
	norm := func(x any) string { return py.Lower(reNotWord.Sub("", pyStr(x), 0)) }
	value := func(a any) (string, bool) {
		n := jget(a, "n")
		if doc != nil && doc.Len() > 0 {
			if ns, ok := n.(string); ok && doc.Has(ns) && (isStr(jget(a, "k"), "attr") || isStr(jget(a, "k"), "row")) {
				raw, _ := doc.Get(ns)
				if l, ok := raw.([]any); ok && len(l) > 0 {
					raw = l[0]
				}
				if raw != nil && !isStr(raw, "неизвестно") {
					if words != nil {
						return words(n, raw), true
					}
					return pyStr(raw), true
				}
			}
		}
		var r any
		if pid, ok := jget(a, "pid").(string); ok {
			r, _ = rows.Get(pid)
		}
		k := jget(a, "k")
		ks, _ := k.(string)
		if r == nil {
			return "", false
		}
		if v := pyStr(jget(r, "value")); v == "неизвестно" || v == "None" {
			return "", false
		}
		if ks != "row" && ks != "attr" && ks != "base" && ks != "opt" {
			return "", false
		}
		if (ks == "row" || ks == "attr") && !pyEq(jget(r, "name"), jget(a, "n")) || ks == "base" && !isStr(jget(r, "kind"), "base") {
			return "", false
		}
		return pyStr(must(r, "value")), true
	}
	atom := func(a any) tri {
		t, ok := value(a)
		if !ok {
			return -1
		}
		rel := jget(a, "rel")
		var vs []string
		for _, x := range jlist(orList(jget(a, "v"))) {
			vs = append(vs, py.Lower(strings.Trim(pyStr(x), "«»")))
		}
		empty := t == "не заполнено" || t == "пусто" || t == "нет" || t == "0" || t == ""
		switch {
		case isStr(rel, "да") || isStr(rel, "нет"):
			return triOf(t == rel.(string))
		case isStr(rel, "заполнено") || isStr(rel, "пусто"):
			return triOf(empty == isStr(rel, "пусто"))
		case isStr(rel, "=") || isStr(rel, "≠"):
			hit := false
			for _, v := range vs {
				if norm(v) == norm(t) {
					hit = true
				}
			}
			hit = hit || empty && slices.Contains(vs, "пусто")
			return triOf(hit == isStr(rel, "="))
		}
		x, ok := pyFloat(strings.ReplaceAll(t, ",", "."))
		if !ok || len(vs) == 0 {
			return -1
		}
		y, ok := pyFloat(strings.ReplaceAll(vs[0], ",", "."))
		if !ok {
			return -1
		}
		switch {
		case isStr(rel, "<"):
			return triOf(x < y)
		case isStr(rel, ">"):
			return triOf(x > y)
		case isStr(rel, "≤"):
			return triOf(x <= y)
		case isStr(rel, "≥"):
			return triOf(x >= y)
		}
		return -1
	}
	var holds func(c any) tri
	holds = func(c any) tri {
		if !pyIn("op", c) {
			return atom(c)
		}
		var got []tri
		for _, x := range jlist(must(c, "items")) {
			got = append(got, holds(x))
		}
		hit, miss := tri(1), tri(0)
		if isStr(must(c, "op"), "and") {
			hit, miss = 0, 1
		}
		switch {
		case slices.Contains(got, hit):
			return hit
		case slices.Contains(got, -1):
			return -1
		}
		return miss
	}
	var failing func(c any) []any
	failing = func(c any) []any {
		if !pyIn("op", c) {
			if holds(c) == 0 {
				return []any{c}
			}
			return nil
		}
		if isStr(must(c, "op"), "and") {
			var out []any
			for _, x := range jlist(must(c, "items")) {
				out = append(out, failing(x)...)
			}
			return out
		}
		if holds(c) != 0 {
			return nil
		}
		// «или» не выполняется – хватит одной его ветки: где задать меньше всего (а не все сразу: «Тип номенклатуры» –
		// «Товар», «Работа» и «Тара» подряд)
		var best []any
		found := false
		for _, x := range jlist(must(c, "items")) {
			if holds(x) == 0 {
				if o := failing(x); !found || len(o) < len(best) {
					best, found = o, true
				}
			}
		}
		return best
	}
	var unknown func(c any) []any
	unknown = func(c any) []any {
		if !pyIn("op", c) {
			if holds(c) == -1 {
				return []any{c}
			}
			return nil
		}
		var out []any
		for _, x := range jlist(must(c, "items")) {
			if holds(x) == -1 {
				out = append(out, unknown(x)...)
			}
		}
		return out
	}
	var best []any
	var bestKey [2]int
	found := false
	branches := []any{expr}
	if isStr(jget(expr, "op"), "or") {
		branches = jlist(must(expr, "items"))
	}
	for _, b := range branches {
		parts := []any{b}
		if isStr(jget(b, "op"), "and") {
			parts = jlist(must(b, "items"))
		}
		var got []tri
		for _, x := range parts {
			got = append(got, holds(x))
		}
		all := true
		nones := 0
		for _, g := range got {
			if g != 1 {
				all = false
			}
			if g == -1 {
				nones++
			}
		}
		if all {
			return []any{} // ветка выполняется – задавать нечего
		}
		var miss []any
		for i, x := range parts {
			if got[i] == 0 {
				miss = append(miss, failing(x)...)
			}
		}
		key := [2]int{len(miss) + nones, nones}
		if len(miss) == 0 {
			for i, x := range parts {
				if got[i] == -1 {
					miss = append(miss, unknown(x)...)
				}
			}
		}
		if len(miss) > 0 && (!found || key[0] < bestKey[0] || key[0] == bestKey[0] && key[1] < bestKey[1]) {
			best, bestKey, found = miss, key, true
		}
	}
	out := []any{}
	for _, a := range best {
		out = append(out, copyD(a))
	}
	return out
}

// needVia – _need_via: часть «что мешает» над реквизитом объекта базы, строки профиля которой не было (fresh – id
// строк, которые слой добавил из условий записей, condBaseKeys), – объекта нет: поле документа, которое на него
// ссылается (n части; нет – реквизит или колонка документа с типом ссылки на таблицу части; tabs – табличные части,
// строки которых читает запись: их колонки первыми), пусто. Как пользователь: сначала заполнить поле – часть «поле –
// заполнено» (строка профиля поля; нет – добавляется в prof: «Ввод в форме»), пересчёт – реквизит объекта уже строка
// «Нет в базе». Поле заполнено или не найдено – часть как была.
func needVia(need []any, prof *[]any, doc D, dm docMeta, field func(string, any) string, words func(nm, raw any) string,
	fresh map[string]bool, tabs []string) []any {
	ids := map[string]bool{}
	by := py.NewDict[string, any]()
	for _, r := range *prof {
		ids[pyStr(must(r, "id"))] = true
		by.Set(pyStr(must(r, "name")), r)
	}
	out := []any{}
	for _, a := range need {
		pid, isPid := jget(a, "pid").(string)
		if !isStr(jget(a, "k"), "base") || isPid && ids[pid] && !fresh[pid] {
			out = append(out, a)
			continue
		}
		var nm string
		if n := jget(a, "n"); truthy(n) {
			nm = pyStr(n)
		} else {
			nm = fieldOf(jget(a, "tab"), dm, doc, tabs)
		}
		var raw any
		if nm != "" && doc != nil {
			raw, _ = doc.Get(nm)
		}
		if l, ok := raw.([]any); ok && len(l) > 0 {
			raw = l[0]
		}
		var now any
		if nm != "" && raw != nil && !isStr(raw, "неизвестно") {
			now = words(nm, raw)
		} else if r, ok := by.Get(nm); ok && truthy(r) {
			now = jget(r, "value")
		}
		if nm == "" || !(now == nil || isStr(now, "не заполнено") || isStr(now, "пусто") || isStr(now, "")) {
			out = append(out, a)
			continue
		}
		r, ok := by.Get(nm)
		if !ok || r == nil {
			ts, col := "", nm
			if j := strings.LastIndex(nm, "."); j >= 0 {
				ts, col = nm[:j], nm[j+1:]
			}
			title := ""
			if ts != "" {
				if c := dm.col(ts, col); c != nil {
					title = c.Synonym
				}
			}
			if title == "" {
				title = source.Humanize(lastPart(nm, "."))
			}
			kind := "attribute"
			if ts != "" {
				kind = "column"
			}
			row := newD("id", field(nm, title), "name", nm, "kind", kind, "title", title, "value", "не заполнено",
				"type", "filled", "section", "input", "choices", []any{"пусто", "заполнено"})
			by.Set(nm, row)
			*prof = append(*prof, row)
			ids[pyStr(must(row, "id"))] = true
			r = row
		}
		k := "attr"
		if strings.Contains(nm, ".") {
			k = "row"
		}
		out = append(out, newD("k", k, "f", must(r, "title"), "n", nm, "rel", "заполнено", "pid", must(r, "id"),
			"via", jget(a, "f")))
	}
	return out
}

// needFlow – _need_flow: часть «что мешает» – вызов кода, который строкой профиля не задать, а условие, где он стоит,
// прочло данными ровно один булев реквизит документа (reads ядра: flow; ERP – «Исправление»): как пользователь – этот
// реквизит обратным значением (строка профиля; нет – добавляется), пересчёт проверит, выполнится ли.
func needFlow(need []any, prof *[]any, reads any, dm docMeta, field func(string, any) string) []any {
	var flow []string
	for _, r := range jlist(orList(reads)) {
		if isStr(jget(r, "k"), "attr") && truthy(jget(r, "flow")) {
			flow = append(flow, pyStr(must(r, "name")))
		}
	}
	if len(flow) != 1 {
		return need
	}
	if types, ok := dm.attr(flow[0]); !ok || !slices.Equal(types, []string{"xs:boolean"}) {
		return need
	}
	nm := flow[0]
	by := py.NewDict[string, any]()
	for _, r := range *prof {
		by.Set(pyStr(must(r, "name")), r)
	}
	out := []any{}
	for _, a := range need {
		if !isStr(jget(a, "k"), "code") || truthy(jget(a, "pid")) || !strings.Contains(strOr(jget(a, "f")), "(") {
			out = append(out, a)
			continue
		}
		r, ok := by.Get(nm)
		if !ok || r == nil {
			row := newD("id", field(nm, nil), "name", nm, "kind", "attribute", "title", source.Humanize(nm),
				"value", "нет", "type", "bool", "section", "input", "choices", []any{"да", "нет"})
			by.Set(nm, row)
			*prof = append(*prof, row)
			r = row
		}
		rel := "да"
		if isStr(jget(r, "value"), "да") {
			rel = "нет"
		}
		out = append(out, newD("k", "attr", "f", must(r, "title"), "n", nm, "rel", rel, "pid", must(r, "id"),
			"via", jget(a, "f")))
	}
	return out
}

// fieldOf – _field_of: поле документа, которое ссылается на таблицу базы tab («Catalog.Имя»): реквизит или колонка с
// этим типом ссылки (сначала те, что прочитало проведение – doc; колонки табличных частей tabs, строки которых читает
// запись, – раньше реквизитов шапки) → имя («ТЧ.Колонка») | "".
func fieldOf(tab any, dm docMeta, doc D, tabs []string) string {
	kind, name, _ := strings.Cut(strOr(tab), ".")
	want := "cfg:" + kind + "Ref." + name
	var got []string
	if dm.m != nil {
		for n, a := range dm.m.Attrs.All() {
			if slices.Contains(a.Types, want) {
				got = append(got, n)
			}
		}
		for ts, x := range dm.m.TS.All() {
			for c, a := range x.Cols.All() {
				if slices.Contains(a.Types, want) {
					got = append(got, ts+"."+c)
				}
			}
		}
	}
	if name == "" {
		return ""
	}
	for _, n := range got {
		if doc != nil && doc.Has(n) {
			return n
		}
	}
	for _, n := range got {
		if ts, _, ok := strings.Cut(n, "."); ok && slices.Contains(tabs, ts) {
			return n
		}
	}
	if len(got) > 0 {
		return got[0]
	}
	return ""
}

// BaseTables – base_tables: таблицы базы из ключей допущений, которых в профиле не задать
// («таблица:РегистрНакопления.Имя» – записей регистра в «пустой базе» нет) → [{id – «Вид.Имя» метаданных, title –
// синоним}] по порядку ключей.
func BaseTables(repo *source.Repo, keys []string) []any {
	ru := map[string]string{}
	for k, v := range queryTable {
		ru[v] = k
	}
	for k, v := range ruObj {
		ru[k] = v
	}
	var syn synFunc
	out := []any{}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		bits := strings.Split(strings.TrimPrefix(k, "таблица:"), ".")
		if len(bits) != 2 {
			continue
		}
		t, ok := ru[bits[0]]
		if !ok || slices.ContainsFunc(out, func(x any) bool { return isStr(must(x, "id"), t+"."+bits[1]) }) {
			continue
		}
		if syn == nil {
			if repo != nil {
				var err error
				syn, err = synOf(repo)
				throwErr(err)
			} else {
				syn = func(_, n string) string { return source.Humanize(n) }
			}
		}
		out = append(out, newD("id", t+"."+bits[1], "title", syn(t, bits[1])))
	}
	return out
}

// condBaseKeys – _cond_base_keys: поля таблиц базы, которые читает «когда пишет» незаписанного регистра (часть k base
// с tab и fld), → ключи «Справочник.Имя.Реквизит»: строки «Нет в базе», чтобы часть было чем задать (значение
// составного типа – типом).
func condBaseKeys(recs []any) []string {
	ru := map[string]string{}
	for k, v := range ruObj {
		ru[v] = k
	}
	var out []string
	var walk func(o any)
	walk = func(o any) {
		if l, ok := o.([]any); ok {
			for _, x := range l {
				walk(x)
			}
			return
		}
		switch o.(type) {
		case D, canon.Obj:
		default:
			return
		}
		if isStr(jget(o, "k"), "base") && truthy(jget(o, "tab")) && truthy(jget(o, "fld")) {
			t, obj, _ := strings.Cut(pyStr(jget(o, "tab")), ".")
			if r, ok := ru[t]; ok && obj != "" && !strings.Contains(obj, ".") {
				if k := r + "." + obj + "." + pyStr(jget(o, "fld")); !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
		}
		for _, key := range []string{"of", "then", "else", "cases", "if", "items"} {
			if pyIn(key, o) {
				walk(jget(o, key))
			}
		}
	}
	for _, r := range recs {
		if w, ok := jget(r, "written").(bool); ok && !w {
			walk(jget(orDict(jget(r, "when")), "expr"))
		}
	}
	return out
}

// NeedSet – need_set: что мешает записи регистра → профиль, при котором эти части выполняются ({values, fo, assume}),
// и выбранные значения [(часть, значение)]; ok=false – часть не задать или задавать нечего.
func NeedSet(need []any, prof []any, cur any) (D, []any, bool) {
	rows := py.NewDict[string, any]()
	for _, r := range prof {
		rows.Set(pyStr(must(r, "id")), r)
	}
	vals := py.NewDict[string, any]()
	for _, kv := range pairsOf(jget(cur, "values")) {
		vals.Set(kv.K, kv.V)
	}
	fo, assume := copyD(orDict(jget(cur, "fo"))), copyD(orDict(jget(cur, "assume")))
	var picked []any
	for _, a := range need {
		var r any
		if pid, ok := jget(a, "pid").(string); ok {
			r, _ = rows.Get(pid)
		}
		var v any
		if truthy(r) {
			v = needValue(a, r)
		}
		if v == nil {
			return nil, nil, false
		}
		nm, kind := pyStr(must(r, "name")), jget(r, "kind")
		switch {
		case isStr(kind, "option"):
			fo.Set(nm, isStr(v, "да"))
		case isStr(kind, "assume"):
			assume.Set(nm, isStr(v, "да") == truthy(jget(r, "on")))
		case isStr(kind, "base"):
			if isStr(v, "пусто") {
				v = ""
			}
			assume.Set(nm, v)
		default:
			if isStr(v, "пусто") {
				v = ""
			}
			vals.Set(nm, v)
		}
		picked = append(picked, []any{a, v})
	}
	var vs []any
	for n, v := range vals.All() {
		vs = append(vs, []any{n, v})
	}
	if vs == nil {
		vs = []any{}
	}
	out := newD("values", vs, "fo", fo, "assume", assume)
	var curVals []any
	for _, x := range jlist(orList(jget(cur, "values"))) {
		curVals = append(curVals, slicesClone(jlist(x)))
	}
	if curVals == nil {
		curVals = []any{}
	}
	was := newD("values", curVals, "fo", copyD(orDict(jget(cur, "fo"))), "assume", copyD(orDict(jget(cur, "assume"))))
	if len(picked) > 0 && !pyEq(out, was) {
		return out, picked, true
	}
	return nil, nil, false
}

// needValue – _need_value: значение строки профиля r, при котором часть условия a выполняется; nil – не выбрать.
func needValue(a, r any) any {
	rel := jget(a, "rel")
	var vs []string
	for _, x := range jlist(orList(jget(a, "v"))) {
		vs = append(vs, strings.Trim(pyStr(x), "«»"))
	}
	var choices []any
	for _, c := range jlist(orList(jget(r, "choices"))) {
		if !isStr(c, "пусто") {
			choices = append(choices, c)
		}
	}
	norm := func(x any) string { return py.Lower(reNotWord.Sub("", pyStr(x), 0)) }
	switch {
	case isStr(rel, "да") || isStr(rel, "нет") || isStr(rel, "пусто"):
		return rel
	case isStr(rel, "заполнено"):
		if isStr(jget(r, "type"), "filled") || len(choices) == 0 {
			return "заполнено"
		}
		return choices[0]
	case isStr(rel, "="):
		if slices.Contains(vs, "пусто") {
			return "пусто"
		}
		if t := jget(r, "type"); isStr(t, "enum") || isStr(t, "bool") {
			for _, x := range vs {
				for _, c := range choices {
					if norm(c) == norm(x) {
						return c
					}
				}
			}
			return nil
		}
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	case isStr(rel, "≠") && len(choices) > 0:
		not := map[string]bool{}
		for _, x := range vs {
			not[norm(x)] = true
		}
		for _, c := range choices {
			if !not[norm(c)] {
				return c
			}
		}
		return nil
	}
	if len(vs) == 0 {
		return nil
	}
	y, ok := pyFloat(strings.ReplaceAll(vs[0], ",", "."))
	if !ok {
		return nil
	}
	var x float64
	switch {
	case isStr(rel, "≠"), isStr(rel, ">"):
		x = y + 1
	case isStr(rel, "≥"), isStr(rel, "≤"):
		x = y
	case isStr(rel, "<"):
		x = y - 1
	default:
		return nil
	}
	if math.IsInf(x, 0) {
		py.Throw("OverflowError", "cannot convert float infinity to integer")
	}
	if math.IsNaN(x) {
		py.Throw("ValueError", "cannot convert float NaN to integer")
	}
	if x == math.Trunc(x) {
		b, _ := new(big.Float).SetFloat64(x).Int(nil)
		return b.String()
	}
	return py.FloatRepr(x)
}

// emptyRows – _empty_rows: колонки строк, которые читает условие запроса, отсекшее все строки таблицы движений
// незаписанного регистра, а в профиле их нет, → строки профиля «Ввод в форме».
func emptyRows(movements any, dm docMeta, field func(string, any) string, given *py.Dict[string, any],
	have map[string]bool, enumOf func(string) [][2]string) []any {
	var rows []any
	for _, m := range jlist(orList(movements)) {
		var emp any
		if w, ok := jget(m, "written").(bool); ok && !w {
			emp = jget(m, "empty")
		}
		for _, kv := range dictItems(orDict(jget(orDict(emp), "doc"))) {
			nm, vals := kv.K, kv.V
			if !strings.Contains(nm, ".") || have[nm] {
				continue
			}
			have[nm] = true
			ts, col, _ := strings.Cut(nm, ".")
			a := dm.col(ts, col)
			var types []string
			syn := ""
			if a != nil {
				types, syn = a.Types, a.Synonym
			}
			typ, enum := kindOf2(types)
			var names [][2]string
			if enum != "" {
				names = enumOf(enum)
			}
			var value string
			if g, ok := given.Get(nm); ok {
				value = profileText(g)
			} else if truthy(vals) {
				value = docText(at1(jlist(vals), 0), typ, names)
			} else {
				value = "неизвестно"
			}
			title := orStr(syn, source.Humanize(col))
			r := newD("id", field(nm, title), "name", nm, "kind", "column", "title", title, "value", value, "type", typ,
				"section", "input")
			switch {
			case typ == "bool":
				r.Set("choices", []any{"да", "нет"})
			case typ == "filled":
				r.Set("choices", []any{"пусто", "заполнено"})
			case len(names) > 0:
				r.Set("choices", choicesOf(names))
			}
			rows = append(rows, r)
		}
	}
	return rows
}

var roleOf = map[string]string{"Dimension": "dim", "Resource": "res", "Attribute": "att"}

// records – _records: записи регистров движений сценария «Провести» → блок регистров на диаграмме.
func records(movements any, base map[string]any, repo *source.Repo, et EnumTitle) []any {
	var out []any
	for _, m := range jlist(orList(movements)) {
		var attrs *py.Dict[string, *meta.Attr]
		if repo != nil {
			attrs = regAttrs(repo, jget(m, "register"))
		}
		r := newD("register", jget(m, "register"), "written", jget(m, "written"), "rows", enumRows(jget(m, "rows"), attrs, et))
		for _, k := range []string{"partial", "maybe"} {
			if truthy(jget(m, k)) {
				r.Set(k, true)
			}
		}
		fields := py.NewDict[string, []any]()
		for _, p := range jlist(orList(jget(m, "parts"))) {
			for _, kv := range dictItems(orDict(jget(p, "fields"))) {
				got := fields.SetDefault(kv.K, nil)
				if !inEq(kv.V, got) {
					fields.Set(kv.K, append(got, kv.V))
				}
			}
		}
		if fields.Len() > 0 {
			fs := newD()
			for f, os := range fields.All() {
				if len(os) == 1 {
					fs.Set(f, os[0])
				} else {
					fs.Set(f, newD("k", "parts", "of", os))
				}
			}
			r.Set("fields", fs)
		}
		if attrs != nil && attrs.Len() > 0 {
			roles := newD()
			for n, a := range attrs.All() {
				role, ok := roleOf[a.Role]
				if !ok {
					role = "att"
				}
				roles.Set(n, role)
			}
			r.Set("roles", roles)
		}
		if w, ok := jget(m, "written").(bool); jget(m, "assumed") != nil && ok && !w {
			// заданное аналитиком в профиле – уже не «нет в базе»
			missing := []any{}
			for _, k := range jlist(must(m, "assumed")) {
				ks, isS := k.(string)
				if !isS {
					continue
				}
				x, ok := base[strings.TrimPrefix(ks, "таблица:")]
				if !ok || truthy(jget(x, "set")) {
					continue
				}
				missing = append(missing, newD("id", must(x, "id"), "title", must(x, "title")))
			}
			r.Set("missing", missing)
		}
		out = append(out, r)
	}
	return out
}

// regAttrs – _reg_attrs: регистр «Вид.Имя» → поля по метаданным; не прочитаны – nil.
func regAttrs(repo *source.Repo, full any) *py.Dict[string, *meta.Attr] {
	kind, name, _ := strings.Cut(strOr(full), ".")
	var out *py.Dict[string, *meta.Attr]
	if catchAll(func() {
		l, err := load(repo, kind, name)
		throwErr(err)
		out = l.meta.Attrs
	}) != nil {
		return nil
	}
	return out
}

// enumRows – _enum_rows: записи регистра: значение поля-перечисления – синонимом, как его показывает 1С.
func enumRows(rows any, attrs *py.Dict[string, *meta.Attr], et EnumTitle) any {
	enums := map[string][]string{}
	anyEnum := false
	if attrs != nil {
		for f, a := range attrs.All() {
			var es []string
			for _, t := range a.Types {
				if m := reEnumRef.Match(t); m != nil {
					es = append(es, m.Group(1))
				}
			}
			enums[f] = es
			anyEnum = anyEnum || len(es) > 0
		}
	}
	if !truthy(rows) || et == nil || !anyEnum {
		return rows
	}
	var out []any
	for _, row := range jlist(rows) {
		r := copyD(row)
		for _, kv := range dictItems(row) {
			v, ok := kv.V.(string)
			if len(enums[kv.K]) == 0 || !ok || reWord1C.FullMatch(v) == nil || v == "Неопределено" || v == "неизвестно" {
				continue
			}
			got := map[string]bool{}
			var one string
			for _, e := range enums[kv.K] {
				if s := et(e, v); s != "" {
					got[s] = true
					one = s
				}
			}
			if len(got) == 1 {
				r.Set(kv.K, one)
			}
		}
		out = append(out, r)
	}
	if out == nil {
		out = []any{}
	}
	return out
}

// ruObj – _RU_OBJ.
var ruObj = map[string]string{"Справочник": "Catalog", "Документ": "Document", "ПланВидовХарактеристик": "ChartOfCharacteristicTypes",
	"ПланСчетов": "ChartOfAccounts", "ПланВидовРасчета": "ChartOfCalculationTypes", "ПланОбмена": "ExchangePlan",
	"БизнесПроцесс": "BusinessProcess", "Задача": "Task"}

// baseRows – _base_rows: строки профиля «Нет в базе» – реквизиты объектов базы, на которые ссылается документ.
func baseRows(repo *source.Repo, scenario D, summary any, s *Schema, only []string) []any {
	want, reset := map[string]bool{}, map[string]bool{}
	for _, m := range jlist(orList(jget(scenario, "movements"))) {
		if w, ok := jget(m, "written").(bool); ok && !w {
			for _, k := range jlist(orList(jget(m, "assumed"))) {
				want[pyStr(k)] = true
			}
		}
		for _, who := range dictItems(orDict(jget(m, "set_by"))) {
			for _, k := range jlist(orList(jget(who.V, "assumed"))) {
				reset[pyStr(k)] = true
			}
		}
	}
	given := py.NewDict[string, any]()
	for _, kv := range dictItems(orDict(jget(orDict(jget(scenario, "set")), "assume"))) {
		if _, ok := kv.V.(string); ok {
			given.Set(kv.K, kv.V)
		}
	}
	if only != nil {
		// только эти ключи (поля таблиц базы из условий записей: condBaseKeys)
		want, reset = map[string]bool{}, map[string]bool{}
		for _, k := range only {
			want[k], reset[k] = true, true
		}
		g := py.NewDict[string, any]()
		for k, v := range given.All() {
			if slices.Contains(only, k) {
				g.Set(k, v)
			}
		}
		given = g
	}
	var rows []any
	seen := map[string]bool{}
	data := slices.Clone(jlist(orList(jget(orDict(jget(summary, "assumptions")), "data"))))
	have := map[string]bool{}
	for _, a := range data {
		have[pyStr(must(a, "key"))] = true
	}
	// чего нет в сводке: ключи сброса, заданное и табличные части без строк
	extra := map[string]bool{}
	for k := range reset {
		extra[k] = true
	}
	for _, k := range given.Keys() {
		extra[k] = true
	}
	for k := range want {
		if strings.HasPrefix(k, "таблица:") {
			extra[k] = true
		}
	}
	for _, k := range sortedKeysOf(extra) {
		if !have[k] {
			data = append(data, newD("key", k))
		}
	}
	for k := range reset {
		want[k] = true
	}
	for _, a := range data {
		full := pyStr(must(a, "key"))
		key := strings.TrimPrefix(full, "таблица:")
		bits := strings.Split(key, ".")
		if len(bits) != 3 || ruObj[bits[0]] == "" || seen[key] || (!want[full] && !want[key] && !given.Has(key)) {
			continue
		}
		seen[key] = true
		t, obj, name := ruObj[bits[0]], bits[1], bits[2]
		var whole *meta.Meta
		if catchAll(func() {
			l, err := load(repo, t, obj)
			throwErr(err)
			whole = l.meta
		}) != nil {
			whole = nil // метаданные не прочитаны: переключатель «пусто / заполнено»
		}
		if whole != nil && whole.TS != nil {
			if ts, ok := whole.TS.Get(name); ok && ts != nil {
				rows = append(rows, baseTSRow(t, obj, name, key, whole, ts, given, s))
				continue
			}
		}
		if strings.HasPrefix(full, "таблица:") {
			continue
		}
		var at *meta.Attr
		if whole != nil && whole.Attrs != nil {
			at, _ = whole.Attrs.Get(name)
		}
		if at == nil {
			at = &meta.Attr{}
		}
		typ, enum := kindOf2(at.Types)
		nid := t + "." + obj + ".Attribute." + name
		if s != nil {
			kindText := ""
			if catchAll(func() {
				syn, err := synOf(repo)
				throwErr(err)
				kindText = typeText(at, syn)
			}) != nil {
				kindText = "" // синонимы не прочитаны: тип не подписываем
			}
			var info []any
			for _, x := range [][2]string{{"Тип", kindText}, {"Имя", obj + "." + name}} {
				if x[1] != "" {
					info = append(info, []any{x[0], x[1]})
				}
			}
			if info == nil {
				info = []any{}
			}
			s.Node(nid, "attribute", orStr(at.Synonym, source.Humanize(name)), "name", name, "sub", kindText, "group", "links",
				"of", t+"."+obj, "info", newD("rows", info))
		}
		title := jget(a, "title")
		if !truthy(title) {
			objT := source.Humanize(obj)
			if whole != nil && whole.Synonym != "" {
				objT = whole.Synonym
			}
			title = objT + ": " + orStr(at.Synonym, source.Humanize(name))
		}
		v := jget(a, "value")
		if g, ok := given.Get(key); ok {
			v = g
		}
		r := newD("id", nid, "name", key, "kind", "base", "title", title, "value", profileText(v), "type", typ,
			"section", "data", "_enum", orNil(enum))
		if given.Has(key) {
			r.Set("set", true)
		}
		switch typ {
		case "bool":
			r.Set("choices", []any{"да", "нет"})
		case "filled":
			r.Set("choices", []any{"пусто", "заполнено"})
		}
		rows = append(rows, r)
	}
	return rows
}

// sortedKeysOf – sorted(set).
func sortedKeysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// baseTS – BASE_TS: строка профиля табличной части объекта базы.
var baseTS = []any{"нет строк", "есть строка"}

// baseTSRow – _base_ts_row: строка профиля «Нет в базе» табличной части объекта базы (key – «Справочник.Имя.ТЧ»): есть
// ли у объекта строка (ядро: q_assumed_ts – строка для того, с чем её сравнивает запрос); узел слоя – табличная часть
// под своим объектом.
func baseTSRow(t, obj, name, key string, whole *meta.Meta, ts *meta.TS, given *py.Dict[string, any], s *Schema) D {
	nid := t + "." + obj + ".TabularSection." + name
	objT := orStr(whole.Synonym, source.Humanize(obj))
	tsT := orStr(ts.Synonym, source.Humanize(name))
	if s != nil {
		n := 0
		if ts.Cols != nil {
			n = ts.Cols.Len()
		}
		s.Node(nid, "tabular", tsT, "name", name, "count", int64(n), "group", "links", "of", t+"."+obj,
			"info", newD("rows", []any{[]any{"Имя", obj + "." + name}}))
	}
	value := baseTS[0]
	if g, ok := given.Get(key); ok && (isStr(g, "нет строк") || isStr(g, "есть строка")) {
		value = g
	}
	r := newD("id", nid, "name", key, "kind", "base", "title", objT+": "+tsT, "value", value, "type", "rows",
		"section", "data", "choices", slices.Clone(baseTS))
	if given.Has(key) {
		r.Set("set", true)
	}
	return r
}

// mentions – _mentions: что упоминают условия развилок диаграммы: представления в «» и имена из строк кода.
func mentions(steps []any) map[string]bool {
	out := map[string]bool{}
	for _, st := range steps {
		for _, f := range jlist(orList(jget(st, "forks"))) {
			for _, k := range []string{"text", "full", "fact", "other"} {
				for _, x := range reMentionQ.FindAll(strOr(jget(f, k))) {
					out[x] = true
				}
			}
			for _, ln := range jlist(orList(jget(f, "cond"))) {
				for _, x := range reMentionEnum.FindAll(pyStr(ln)) {
					out[x] = true
				}
			}
		}
	}
	return out
}

// profile – profile: профиль сценария – значения документа, от которых зависит логика.
func profile(edges []any, nodes *py.Dict[string, any], dm docMeta, enumOf func(string) [][2]string, filled [][2]string,
	ment map[string]bool, given *py.Dict[string, any], extra []any, entered *py.Dict[string, any]) []any {
	var out []any
	at := py.NewDict[string, D]()
	node := func(id string) any {
		if n, ok := nodes.Get(id); ok && truthy(n) {
			return n
		}
		return canon.Obj{}
	}
	for _, f := range filled {
		nm, nid := f[0], f[1]
		n := node(nid)
		title := jget(n, "title")
		if !truthy(title) {
			title = source.Humanize(lastPart(nm, "."))
		}
		var r D
		types, _ := dm.attr(nm)
		if k, _ := kindOf2(types); isStr(jget(n, "kind"), "tabular") {
			v := "есть строка"
			if g, _ := given.Get(nm); isStr(g, "нет строк") {
				v = "нет строк"
			}
			r = newD("id", nid, "name", nm, "kind", "tabular", "title", title, "type", "rows", "value", v,
				"choices", []any{"есть строка", "нет строк"})
		} else if k == "enum" {
			// перечисление: заполнили значением, от него зависят условия – какое
			_, enum := kindOf2(types)
			names := enumOf(enum)
			var rv any = ""
			if e, ok := entered.Get(nm); ok {
				rv = e
			}
			if g, ok := given.Get(nm); ok {
				rv = g
			}
			raw := pyStr(rv)
			var value any
			for _, x := range names {
				if l := py.Lower(raw); l == lowerName(x[0]) || l == py.Lower(x[1]) {
					value = x[1]
					break
				}
			}
			if !truthy(value) {
				if raw == "" {
					value = "не заполнено"
				} else {
					value = "заполнено"
				}
			}
			r = newD("id", nid, "name", nm, "kind", "attribute", "title", title, "type", "enum", "value", value,
				"choices", choicesOf(names))
		} else {
			// заполнить или нет – чем заполнено, не важно: без него 1С не проводит
			v := "заполнено"
			if g, ok := given.Get(nm); ok && isStr(g, "") {
				v = "не заполнено"
			}
			r = newD("id", nid, "name", nm, "kind", "attribute", "title", title, "type", "filled", "value", v,
				"choices", []any{"пусто", "заполнено"})
		}
		r.Set("filled", true)
		at.Set(nid, r)
		out = append(out, r)
	}
	// ввод пользователя, «нет в базе», предположения: у значения перечисления – выбор
	for _, x := range extra {
		r := x.(D)
		id := pyStr(must(r, "id"))
		if at.Has(id) {
			continue
		}
		enum, _ := r.Get("_enum")
		r.Delete("_enum")
		// предположение и реквизит объекта базы – своим названием, не узла
		if k := jget(r, "kind"); !isStr(k, "assume") && !isStr(k, "base") {
			if t := jget(node(id), "title"); truthy(t) {
				r.Set("title", t)
			} else {
				r.Set("title", must(r, "title"))
			}
		} else {
			r.Set("title", must(r, "title"))
		}
		if truthy(enum) {
			r.Set("choices", choicesOf(enumOf(pyStr(enum))))
		}
		at.Set(id, r)
		out = append(out, r)
	}
	for _, e := range edges {
		to := pyStr(must(e, "to"))
		n := node(to)
		nm := jget(n, "name")
		nk := jget(n, "kind")
		if !isStr(must(e, "kind"), "if") || !(isStr(nk, "attribute") || isStr(nk, "option")) || !truthy(nm) || pyIn(".", nm) {
			continue
		}
		name := pyStr(nm)
		var kind, enum string
		switch {
		case isStr(must(n, "kind"), "option"):
			kind = "bool"
		default:
			if types, ok := dm.attr(name); ok {
				kind, enum = kindOf2(types)
			} else if k, ok := stdKind[name]; ok {
				kind = k
			} else {
				kind = "filled"
			}
		}
		var vals [][2]string
		if enum != "" {
			vals = enumOf(enum)
		}
		// значение перечисления в журнале – имя, в профиле – синоним
		label := jget(e, "label")
		if truthy(label) && len(vals) > 0 {
			var parts []string
			for _, x := range strings.Split(pyStr(must(e, "label")), " / ") {
				w := x
				for _, v := range vals {
					if l := py.Lower(x); l == lowerName(v[0]) || l == py.Lower(v[1]) {
						w = v[1]
						break
					}
				}
				parts = append(parts, w)
			}
			label = strings.Join(parts, " / ")
		}
		if r, ok := at.Get(to); ok {
			if truthy(jget(r, "filled")) || truthy(jget(r, "section")) {
				continue
			}
			if l, isS := label.(string); truthy(label) && !(isS && slices.Contains(strings.Split(strOr(must(r, "value")), " / "), l)) {
				if v := must(r, "value"); truthy(v) {
					r.Set("value", pyStr(v)+" / "+pyStr(label))
				} else {
					r.Set("value", label)
				}
			}
			continue
		}
		title := jget(n, "title")
		if !truthy(title) {
			title = source.Humanize(name)
		}
		r := newD("id", to, "name", nm, "kind", must(n, "kind"), "title", title, "value", label, "type", kind)
		switch {
		case kind == "bool":
			r.Set("choices", []any{"да", "нет"})
		case kind == "filled":
			r.Set("choices", []any{"пусто", "заполнено"})
		case enum != "":
			var hot []any
			seen := map[string]bool{}
			for _, v := range vals {
				if (ment[v[1]] || ment[v[0]]) && !seen[v[1]] {
					seen[v[1]] = true
					hot = append(hot, v[1])
				}
			}
			ch := slicesClone(hot)
			for _, v := range vals {
				if !seen[v[1]] {
					seen[v[1]] = true
					ch = append(ch, v[1])
				}
			}
			if ch == nil {
				ch = []any{}
			}
			r.Set("choices", ch) // одно представление – раз
			if len(hot) > 0 {
				r.Set("hot", int64(len(hot)))
			}
		}
		at.Set(to, r)
		out = append(out, r)
	}
	return sortedProfile(out)
}

// sortedProfile – _sorted_profile: разделами (внутри – по первому чтению).
func sortedProfile(rows []any) []any {
	order := map[string]int{"input": 1, "data": 4, "logic": 5}
	key := func(r any) int {
		if truthy(jget(r, "filled")) {
			return 0
		}
		dflt := 2
		if isStr(must(r, "kind"), "option") {
			dflt = 3
		}
		if s, ok := jget(r, "section").(string); ok {
			if v, ok := order[s]; ok {
				return v
			}
		}
		return dflt
	}
	type kr struct {
		k int
		r any
	}
	ks := make([]kr, len(rows))
	for i, r := range rows {
		ks[i] = kr{key(r), r}
	}
	slices.SortStableFunc(ks, func(a, b kr) int { return a.k - b.k })
	out := make([]any, len(ks))
	for i, x := range ks {
		out[i] = x.r
	}
	return out
}

// recordRows – _record_rows: реквизиты шапки, которые читают условия записей регистров, а в профиле их нет, →
// строки профиля «Реквизиты».
func recordRows(recs []any, movements any, prof []any, dm docMeta, info *py.Dict[string, Name],
	enumOf func(string) [][2]string, given *py.Dict[string, any]) []any {
	have := map[string]bool{}
	for _, r := range prof {
		have[pyStr(must(r, "name"))] = true
	}
	vals := py.NewDict[string, any]()
	for _, m := range jlist(orList(movements)) {
		for _, kv := range dictItems(orDict(jget(m, "doc"))) {
			vals.SetDefault(kv.K, kv.V)
		}
	}
	var out []any
	for _, rec := range recs {
		for _, nm := range CondAttrs(rec) {
			v, ok := info.Get(nm)
			if have[nm] || !ok || v.Kind != "attribute" || v.ID == "" {
				continue
			}
			have[nm] = true
			var kind, enum string
			if types, ok := dm.attr(nm); ok {
				kind, enum = kindOf2(types)
			} else if k, ok := stdKind[nm]; ok {
				kind = k
			} else {
				kind = "filled"
			}
			var names [][2]string
			if enum != "" {
				names = enumOf(enum)
			}
			// что прочитало проведение: заданное аналитиком 1С может сбросить; не прочитано – заданное
			var value any
			if x, _ := vals.Get(nm); x == nil || isStr(x, "неизвестно") {
				if g, ok := given.Get(nm); ok {
					if isStr(g, "") {
						value = "не заполнено"
					} else {
						value = g
					}
				} else {
					value = "неизвестно"
				}
			} else {
				value = docText(x, kind, names)
			}
			r := newD("id", v.ID, "name", nm, "kind", "attribute", "title", orStr(v.Title, source.Humanize(nm)),
				"value", value, "type", kind)
			switch {
			case kind == "bool":
				r.Set("choices", []any{"да", "нет"})
			case kind == "filled":
				r.Set("choices", []any{"пусто", "заполнено"})
			case len(names) > 0:
				r.Set("choices", choicesOf(names))
			}
			out = append(out, r)
		}
	}
	return out
}

// postFills – _post_fills: что код присвоил реквизитам объекта при «Провести» до обработки проведения (этапы под
// «Проведение»: «Перед записью» ERP очищает реквизиты, которые хозяйственная операция не использует, – «Статус»
// реализации) – последнее присвоенное, если оно одно и наверняка (иначе – неизвестно, реквизита нет) → {реквизит:
// значение журнала}.
func postFills(summary any) D {
	stages := jlist(orList(jget(summary, "stages")))
	out := newD()
	for i, st := range stages {
		if !isStr(under(stages, i), "Проведение") || !truthy(jget(st, "parent")) {
			continue
		}
		if isStr(must(st, "stage"), "ОбработкаПроведения") {
			break
		}
		for _, x := range jlist(orList(jget(st, "filled"))) {
			vs := jlist(orList(jget(x, "values")))
			if !isStr(jget(x, "of"), "объект") {
				continue
			}
			nm := pyStr(must(x, "name"))
			if len(vs) == 1 && !truthy(jget(x, "maybe")) {
				out.Set(nm, vs[0])
			} else {
				out.Delete(nm)
			}
		}
	}
	return out
}

// posted – _posted: реквизит, который проведение прочитало (doc ядра) не таким, как в строке профиля: ввод код 1С
// сбросил (ERP: «Требуется залог за тару» без «Вернуть многооборотную тару» – «Перед записью» заполняет «нет»). У
// строки – posted (что прочитало проведение, словами профиля) и by – кто заполнил реквизит этим значением (filledBy);
// строку меняет на месте. «Проведен» – «да» и без doc (_POSTING_SETS). Чего запросы движений не читали – что присвоил
// код при проведении до них (fills – postFills). Колонка строк («ТЧ.Колонка») – так же, если все строки прочитаны одним
// значением; кто присвоил – этап, в котором код последним присвоил колонку до проведения (set_by ядра); у реквизита,
// кого лента не называет, – так же. От каких реквизитов документа это зависело (set_by ядра: data) – by.data: [{id,
// name, title}] строк профиля; под условием над таблицей объектов базы, на которую ссылается пустое поле документа, –
// by.fields: эти поля (строки профиля).
func posted(prof []any, movements any, dm docMeta, enumOf func(string) [][2]string, steps []any, edges []any, fills D) {
	vals, setBy := py.NewDict[string, any](), py.NewDict[string, any]()
	for _, m := range jlist(orList(movements)) {
		merged := py.NewDict[string, any]()
		for _, kv := range dictItems(orDict(jget(m, "doc"))) {
			merged.Set(kv.K, kv.V)
		}
		for _, kv := range dictItems(orDict(jget(orDict(jget(m, "empty")), "doc"))) {
			merged.Set(kv.K, kv.V)
		}
		for k, v := range merged.All() {
			vals.SetDefault(k, v)
		}
		for _, kv := range dictItems(orDict(jget(m, "set_by"))) {
			setBy.SetDefault(kv.K, kv.V)
		}
	}
	merged := py.NewDict[string, any]()
	if fills != nil {
		for k, v := range fills.All() {
			merged.Set(k, v)
		}
	}
	merged.Set("Проведен", "Истина") // _POSTING_SETS
	for k, v := range merged.All() {
		vals.SetDefault(k, v)
	}
	rows, named := map[string]any{}, map[string]any{}
	for _, r := range prof {
		if isStr(jget(r, "kind"), "attribute") {
			rows[pyStr(must(r, "name"))] = r
		}
		if isStr(jget(r, "kind"), "attribute") || isStr(jget(r, "kind"), "column") {
			named[pyStr(must(r, "name"))] = r
		}
	}
	for _, x := range prof {
		r := x.(D)
		nm, value, kind := jget(r, "name"), jget(r, "value"), jget(r, "kind")
		var raw any
		if s, ok := nm.(string); ok {
			raw, _ = vals.Get(s)
		}
		if l, ok := raw.([]any); ok && isStr(kind, "column") {
			raw = nil
			if len(l) > 0 && !slices.ContainsFunc(l, func(y any) bool { return !pyEq(y, l[0]) }) {
				raw = l[0]
			}
		}
		_, isList := raw.([]any)
		if !isStr(kind, "attribute") && !isStr(kind, "column") || raw == nil || isStr(raw, "неизвестно") || isList ||
			value == nil || isStr(value, "") || isStr(value, "неизвестно") {
			continue
		}
		var types []string
		if isStr(kind, "column") {
			ts, col, _ := strings.Cut(pyStr(nm), ".")
			if a := dm.col(ts, col); a != nil {
				types = a.Types
			}
		} else {
			types, _ = dm.attr(pyStr(nm))
		}
		_, enum := kindOf2(types)
		var names [][2]string
		if enum != "" {
			names = enumOf(enum)
		}
		got := docText(raw, jget(r, "type"), names)
		if slices.Contains(strings.Split(pyStr(value), " / "), got) ||
			isStr(jget(r, "type"), "filled") && got == "заполнено" && !isStr(value, "не заполнено") && !isStr(value, "пусто") {
			continue // заполнено чем-то (составной тип, заданный типом: «Статьи доходов») – это и прочитано
		}
		r.Set("posted", got)
		var who any
		if s, ok := nm.(string); ok {
			who, _ = setBy.Get(s)
		}
		var by D
		if isStr(kind, "attribute") {
			by = filledBy(pyStr(must(r, "id")), got, steps, edges)
		}
		if by == nil || by.Len() == 0 {
			by = stageStep(who, steps)
		}
		if by != nil && by.Len() > 0 && who != nil && truthy(jget(orDict(who), "assumed")) {
			// сбросил под условием над данными на допущениях (колонка) или присвоил значение из них (реквизит шапки:
			// «Потребление по заказам» – есть ли строки по остаткам заказов)
			assumed := slices.Clone(jlist(must(who, "assumed")))
			by.Set("assumed", assumed)
			// таблица объектов базы («таблица:Справочник.Склады»), а поле документа, которое на неё ссылается, пусто
			// (ERP «Приобретение»: статусы серий – запросом по складу, склад форма оставила пустым) – причина в поле
			fields := []any{}
			for _, k := range assumed {
				ks := pyStr(k)
				bits := strings.Split(strings.TrimPrefix(ks, "таблица:"), ".")
				f := ""
				if strings.HasPrefix(ks, "таблица:") && len(bits) == 2 && ruObj[bits[0]] != "" {
					f = fieldOf(ruObj[bits[0]]+"."+bits[1], dm, vals, nil)
				}
				x, ok := named[f]
				if f == "" || !ok {
					continue
				}
				v := jget(x, "value")
				if !pyEq(must(x, "name"), nm) && (isStr(v, "не заполнено") || isStr(v, "пусто") || isStr(v, "")) &&
					!slices.ContainsFunc(fields, func(y any) bool { return pyEq(must(y, "id"), must(x, "id")) }) {
					fields = append(fields, profRef(x))
				}
			}
			if len(fields) > 0 {
				by.Set("fields", fields)
			}
		}
		var data []any
		if who != nil {
			for _, n := range jlist(orList(jget(orDict(who), "data"))) {
				if x, ok := rows[pyStr(n)]; ok && !pyEq(n, nm) {
					data = append(data, x)
				}
			}
		}
		if by != nil && by.Len() > 0 && len(data) > 0 {
			refs := make([]any, len(data))
			for i, x := range data {
				refs[i] = profRef(x)
			}
			by.Set("data", refs)
		}
		if by != nil && by.Len() > 0 {
			r.Set("by", by)
		}
	}
}

// profRef – {"id", "name", "title"} строки профиля (by.data, by.fields).
func profRef(x any) D {
	title := jget(x, "title")
	if !truthy(title) {
		title = must(x, "name")
	}
	return newD("id", must(x, "id"), "name", must(x, "name"), "title", title)
}

// stageStep – _stage_step: кто присвоил колонку (set_by ядра: этап журнала, его вид) → шаг ленты этого этапа {step,
// title}; этап не шаг ленты – его название словами; не известно – nil.
func stageStep(who any, steps []any) D {
	if !truthy(who) || !truthy(jget(who, "stage")) {
		return nil
	}
	stage, kind := pyStr(must(who, "stage")), jget(who, "kind")
	ev := ""
	switch {
	case isStr(kind, "объект"):
		ev = stageEvent[stage]
	case isStr(kind, "форма"):
		ev = stage
		if e, ok := formEvents[stage]; ok {
			ev = e
		}
	}
	of := "объект"
	if isStr(kind, "форма") {
		of = "форма"
	}
	for _, x := range steps {
		if ev != "" && strings.HasSuffix(pyStr(must(x, "id")), "#event."+ev) && isStr(jget(x, "of"), of) {
			return newD("step", must(x, "id"), "title", must(x, "title"))
		}
	}
	return newD("title", source.Humanize(stage))
}

// filledBy – _filled_by: кто заполнил реквизит nid значением value до проведения | nil.
func filledBy(nid, value string, steps []any, edges []any) D {
	fills := map[string]bool{}
	for _, e := range edges {
		l := jget(e, "label")
		if isStr(must(e, "kind"), "fills") && isStr(must(e, "to"), nid) && isStr(jgetOr(e, "state", "on"), "on") &&
			(l == nil || isStr(l, value)) {
			fills[pyStr(must(e, "from"))] = true
		}
	}
	var by D
	for _, st := range steps {
		if !fills[pyStr(must(st, "id"))+"#fills"] {
			continue
		}
		by = newD("step", must(st, "id"), "title", must(st, "title"))
		for _, f := range jlist(orList(jget(st, "forks"))) {
			side := map[string]string{"да": "yes", "нет": "no"}[strOr(jget(f, "result"))]
			if side == "" {
				continue
			}
			for _, e := range jlist(orList(jget(orDict(jget(f, side)), "effects"))) {
				if isStr(jget(e, "kind"), "fill") && isStr(jget(e, "node"), nid) {
					in := jget(e, "in")
					if !truthy(in) {
						in = must(f, "id")
					}
					by.Set("at", in)
				}
			}
		}
	}
	return by
}

// resultOf – RESULT.
var resultOf = map[string]string{"Истина": "да", "Ложь": "нет"}

var (
	reNegComplex = pyre.MustCompile("\u2026|\\(| и | или |^не ", 0)
	reNegEmpty   = pyre.MustCompile(`(.+) – (пусто|заполнено)`, 0)
	reNegEq      = pyre.MustCompile(`(.+?) (=|≠) (.+)`, 0)
	reFactQ      = pyre.MustCompile(`(.+)\?`, 0)
	reWriteMode  = pyre.MustCompile(`РежимЗаписи\s*=\s*РежимЗаписиДокумента\.([\wЁё]+)`, 0)
)

// negateText – _negate: простое условие словами → обратное; составное – "".
func negateText(text string) string {
	if reNegComplex.Search(text) != nil {
		return ""
	}
	if m := reNegEmpty.FullMatch(text); m != nil {
		w := "пусто"
		if m.Group(2) == "пусто" {
			w = "заполнено"
		}
		return m.Group(1) + " – " + w
	}
	if m := reNegEq.FullMatch(text); m != nil {
		op := "="
		if m.Group(2) == "=" {
			op = "≠"
		}
		return m.Group(1) + " " + op + " " + m.Group(3)
	}
	return ""
}

// facts – _facts: условие и ответ → (что в документе сейчас, что было бы в другой ветке); ok=false – (None, None).
func facts(text, result string) (string, string, bool) {
	if result != "да" && result != "нет" {
		return "", "", false
	}
	var yes, no string
	if m := reFactQ.FullMatch(text); m != nil {
		yes, no = m.Group(1)+" – да", m.Group(1)+" – нет"
	} else {
		yes, no = text, negateText(text)
		if no == "" {
			return "", "", false
		}
	}
	if result == "да" {
		return yes, no, true
	}
	return no, yes, true
}

// writeMode – _WRITE_MODE: режим записи документа – перечисление платформы в параметрах записи формы.
var writeMode = map[string]string{"Проведение": "при «Провести»", "Posting": "при «Провести»", "Запись": "при «Записать»",
	"Write": "при «Записать»", "ОтменаПроведения": "при отмене проведения", "UndoPosting": "при отмене проведения"}

// condWords – _cond_words: условие вложенного хода словами – утверждением; не прочесть – nil.
func condWords(src any, names, local *py.Dict[string, string], et EnumTitle) *string {
	var s string
	if truthy(src) {
		s = pyStr(src)
	}
	if m := reWriteMode.Search(s); m != nil {
		if w, ok := writeMode[m.Group(1)]; ok {
			return &w
		}
	}
	all := names
	if local != nil && local.Len() > 0 {
		all = names.Copy()
		for k, v := range local.All() {
			all.Set(k, v)
		}
	}
	c, ok := ConditionText(src, all, false, et)
	if !ok {
		return nil
	}
	if strings.HasSuffix(c.text, "?") {
		w := "да"
		if c.invert {
			w = "нет"
		}
		return sp(c.text[:len(c.text)-1] + " – " + w)
	}
	if c.invert {
		return sp("не " + c.text)
	}
	return &c.text
}
