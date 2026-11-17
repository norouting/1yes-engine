// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/wizard.py (код формы: сравнения, отказы открытия, служебные параметры, владельцы видимости)
package forms

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const cmpLit = `-?\d+(?:\.\d+)?|"(?:[^"\n]|"")*"`

var (
	reCmp = pyre.MustCompile(`(?<![\w.])(Параметры\.|(?:Объект|ЭтотОбъект|ЭтаФорма)\.)?([А-Яа-яЁёA-Za-z_][\wЁё]*)\s*(?:=|<>)\s*(`+
		cmpLit+`)|(`+cmpLit+`)\s*(?:=|<>)\s*(Параметры\.|(?:Объект|ЭтотОбъект|ЭтаФорма)\.)?([А-Яа-яЁёA-Za-z_][\wЁё]*)(?![\wЁё.(])`, 0)
	reStmt = pyre.MustCompile(`(?:^|;|\bТогда|\bИначе|\bЦикл|\bThen|\bElse|\bDo)\s*$`, pyre.I)
)

// cmpKey – ("data" | "param", имя в нижнем регистре).
type cmpKey [2]string

// pyIntLit – int(s) у строки цифр со знаком: не влезает в int64 – *big.Int.
func pyIntLit(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return int(n)
	}
	b, _ := new(big.Int).SetString(s, 10)
	return b
}

// compared – _compared: {("data" | "param", имя в нижнем регистре): [значение]} – числа и строки, с которыми код
// модулей формы и объекта сравнивает реквизит или параметр открытия. Присваивание – не сравнение; пустая строка не в
// счёт.
func compared(modules []source.Module) map[cmpKey][]any {
	out := map[cmpKey][]any{}
	for _, md := range modules {
		for _, line := range py.SplitLines(md.Text) {
			code, _, _ := strings.Cut(line, "//")
			for _, m := range reCmp.FindIter(code) {
				var pref, name, lit string
				_, alt1 := m.GroupOK(2)
				if alt1 {
					pref, name, lit = m.Group(1), m.Group(2), m.Group(3)
				} else {
					pref, name, lit = m.Group(5), m.Group(6), m.Group(4)
				}
				if alt1 && reStmt.Search(code[:m.Start(0)]) != nil {
					continue // «Имя = 2;» – присваивание
				}
				var v any
				if strings.HasPrefix(lit, `"`) {
					s := strings.ReplaceAll(lit[1:len(lit)-1], `""`, `"`)
					if s == "" {
						continue
					}
					v = s
				} else if strings.Contains(lit, ".") {
					f, _ := strconv.ParseFloat(lit, 64)
					v = f
				} else {
					v = pyIntLit(lit)
				}
				kind := "data"
				if pref == "Параметры." {
					kind = "param"
				}
				key := cmpKey{kind, py.Lower(name)}
				if !slices.ContainsFunc(out[key], func(x any) bool { return pyEq(x, v) }) {
					out[key] = append(out[key], v)
				}
			}
		}
	}
	for k, v := range out {
		if len(v) > 12 {
			delete(out, k)
			continue
		}
		slices.SortStableFunc(v, func(a, b any) int {
			sa, aStr := a.(string)
			sb, bStr := b.(string)
			switch {
			case aStr != bStr:
				if aStr {
					return 1
				}
				return -1
			case aStr:
				return strings.Compare(sa, sb)
			}
			na, nb := num(a), num(b)
			switch {
			case na.V < nb.V:
				return -1
			case na.V > nb.V:
				return 1
			}
			return 0
		})
	}
	return out
}

var reRefused = pyre.MustCompile(`форма не открывается при этих опциях и данных: (\S+) – (.+?)`+
	`(?: \(условие на опции: ([^)]*)\))? на всех путях`, 0)

// blockers – _blockers: обработчик открытия ставит Отказ (или вызывает исключение) на всех путях – форма при этих
// параметрах не открывается. Опции из условия отказа мастер спрашивает первыми; message – текст исключения.
func blockers(hints []string, modules []source.Module) []D {
	var out []D
	for _, h := range hints {
		m := reRefused.Search(h)
		if m == nil {
			continue
		}
		opts := newL()
		for _, x := range strings.Split(m.Group(3), ",") {
			if py.Strip(x) != "" {
				opts.Append(py.Strip(x))
			}
		}
		out = append(out, newD("handler", m.Group(1), "exits", m.Group(2),
			"message", refusalMessage(modules, m.Group(1)), "options", opts))
	}
	return out
}

// handlerBody – _handler_body: текст процедуры модуля формы от параметров до конца, иначе ok = false.
func handlerBody(modules []source.Module, handler string) (string, bool) {
	re := pyre.Cached(`(?:Процедура|Procedure)\s+`+pyre.Escape(handler)+`\s*\((.*?)(?:КонецПроцедуры|EndProcedure)`,
		pyre.S|pyre.I)
	for _, md := range modules {
		if m := re.Search(md.Text); m != nil {
			return m.Group(1), true
		}
	}
	return "", false
}

const refusalText = `((?:НСтр|NStr)\(\s*)?"((?:[^"]|"")*)"`

var (
	reRaiseText = pyre.MustCompile(`(?:ВызватьИсключение|Raise)\s*\(?\s*`+refusalText, pyre.I)
	reRaiseVar  = pyre.MustCompile(`(?:ВызватьИсключение|Raise)\s*\(?\s*([А-Яа-яЁёA-Za-z_][\wЁё]*)\s*\)?\s*;`, pyre.I)
	reNStrRu    = pyre.MustCompile(`(?:^|;)\s*ru\s*=\s*'([^']*)`, 0)
	reSpaces    = pyre.MustCompile(`\s+`, 0)
)

// refusalMessage – _refusal_message: текст ВызватьИсключение в самом обработчике: строка или НСтр (русский
// вариант), в том числе через переменную, которой он присвоен выше; иначе пусто.
func refusalMessage(modules []source.Module, handler string) string {
	body, _ := handlerBody(modules, handler)
	e := reRaiseText.Search(body)
	if e == nil {
		v := reRaiseVar.Search(body)
		if v == nil {
			return ""
		}
		found := pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(v.Group(1))+`\s*=\s*`+refusalText, pyre.I).
			FindIter(body[:v.Start(0)])
		if len(found) == 0 {
			return ""
		}
		e = found[len(found)-1]
	}
	text := strings.ReplaceAll(e.Group(2), `""`, `"`)
	if _, ok := e.GroupOK(1); ok && e.Group(1) != "" {
		if ru := reNStrRu.Search(text); ru != nil {
			text = ru.Group(1)
		} else {
			text = ""
		}
	}
	var lines []string
	for _, ln := range strings.Split(text, "\n") {
		ln = py.Strip(reSpaces.Sub(" ", strings.TrimPrefix(py.Strip(ln), "|"), 0))
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	return strings.Join(lines, "\n")
}

// служебный параметр: всё, что он делает, – выход из обработчика создания формы
var reServiceExit = pyre.MustCompile(`(?:Если|If)\s+(?:Параметры|Parameters)\.(?:Свойство|Property)\(\s*"(\w+)"\s*\)\s+`+
	`(?:Тогда|Then)\s*(?://[^\n]*\s*)*(?:Возврат|Return)\s*;\s*(?://[^\n]*\s*)*`+
	`(?:КонецЕсли|EndIf)`, pyre.I)

// serviceParams – _service_params: параметры открытия, с которыми ПриСозданииНаСервере только выходит: {имя в
// нижнем регистре}.
func serviceParams(modules []source.Module) map[string]bool {
	body, ok := handlerBody(modules, "ПриСозданииНаСервере")
	if !ok || body == "" {
		body, _ = handlerBody(modules, "OnCreateAtServer")
	}
	out := map[string]bool{}
	for _, m := range reServiceExit.FindIter(body) {
		out[py.Lower(m.Group(1))] = true
	}
	return out
}

var ruDirs = map[string]string{"справочники": "Catalog", "документы": "Document", "отчеты": "Report",
	"обработки": "DataProcessor", "регистрысведений": "InformationRegister", "регистрынакопления": "AccumulationRegister",
	"планывидовхарактеристик": "ChartOfCharacteristicTypes", "планысчетов": "ChartOfAccounts",
	"бизнеспроцессы": "BusinessProcess", "задачи": "Task", "планыобмена": "ExchangePlan"}

var formSelf = map[string]bool{"элементы": true, "этотобъект": true, "этаформа": true, "форма": true, "истина": true,
	"ложь": true, "неопределено": true, "не": true, "и": true, "или": true}

var (
	reModCall   = pyre.MustCompile(`(?<![\w.])((\w+)\.(\w+)(?:\.(\w+))?)\s*\(([^()]*(?:\([^()]*\)[^()]*)*)\)`, 0)
	reLineCmt   = pyre.MustCompile(`//[^\n]*`, 0)
	reWizIdent  = pyre.MustCompile(`(?<![\w.])([A-Za-zА-Яа-яЁё_]\w*)`, 0)
	reSelfPref  = pyre.MustCompile(`^(?:ЭтотОбъект|ЭтаФорма|Форма|Объект)\.`, 0)
	reIdentFull = pyre.MustCompile(`[A-Za-zА-Яа-яЁё_]\w*`, 0)
	reParamsOf  = pyre.MustCompile(`Параметры\.(\w+)`, pyre.I)
	reVisQuoted = pyre.MustCompile(`"Видимость"`, pyre.I)
)

// codeOf – _code: текст модулей формы без комментариев.
func codeOf(texts []source.Module) string {
	parts := make([]string, len(texts))
	for i, t := range texts {
		parts[i] = reLineCmt.Sub("", t.Text, 0)
	}
	return strings.Join(parts, "\n")
}

// procBody – _proc_body: тело процедуры или функции модуля (первое по имени), ok = false – нет.
func procBody(texts []source.Module, proc string) (string, bool) {
	re := pyre.Cached(`(?:Процедура|Функция|Procedure|Function)\s+`+pyre.Escape(proc)+`\s*\((.*?)`+
		`(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)`, pyre.S|pyre.I)
	for _, t := range texts {
		if m := re.Search(t.Text); m != nil {
			return m.Group(1), true
		}
	}
	return "", false
}

// aliasesOf – переменные, которым присвоен элемент: П = Элементы.Имя; (prefix – «(?:\w+\.)?» перед Элементы).
func aliasesOf(body, el, prefix string) []string {
	return pyre.Cached(`(?m)^[ \t]*(\w+)[ \t]*=[ \t]*`+prefix+`Элементы\.`+el+`[ \t]*;`, pyre.I).FindAll(body)
}

func targetOf(el string, aliases []string) string {
	parts := []string{`Элементы\.` + el}
	for _, a := range aliases {
		parts = append(parts, pyre.Escape(a))
	}
	return strings.Join(parts, "|")
}

// setsVisibility – _sets_visibility: тело процедуры ставит видимость элементу name: Элементы.Имя.Видимость = ...,
// через переменную или свойство по имени строкой («Имя» и «Видимость» в одном операторе).
func setsVisibility(body, name string) bool {
	el := pyre.Escape(name)
	target := targetOf(el, aliasesOf(body, el, `(?:\w+\.)?`))
	if pyre.Cached(`(?:`+target+`)\.Видимость[ \t]*=`, pyre.I).Search(body) != nil {
		return true
	}
	quoted := pyre.Cached(`"`+el+`"`, 0)
	for _, s := range strings.Split(body, ";") {
		if quoted.Search(s) != nil && reVisQuoted.Search(s) != nil {
			return true
		}
	}
	return false
}

// dataOwner – владелец видимости элемента (_data_owners): owner – ("param" | "data", имя), nil – не найден; call –
// решающий вызов; words – он словами (_call_words).
type dataOwner struct {
	owner *[2]string
	call  string
	words D
}

// modCall – вызов другого модуля в выражении: полное имя и аргументы.
type modCall struct {
	full string
	args []string
}

// dataOwners – _data_owners: элементы, видимость которых решают данные базы, → владелец и вызов по коду формы.
func dataOwners(names []any, modules []source.Module, repo *source.Repo, attrs map[string]bool) map[string]*dataOwner {
	out := map[string]*dataOwner{}
	if len(names) == 0 {
		return out
	}
	code := codeOf(modules)
	var sts []string
	for _, s := range strings.Split(code, ";") {
		if py.Strip(s) != "" {
			sts = append(sts, s)
		}
	}
	common := map[string]bool{}
	catchPy(func() { // без каталога общие модули не смотрим
		cat, err := repo.Catalog()
		if err != nil {
			raise(err)
		}
		if cat != nil && cat.Common != nil {
			for _, v := range cat.Common.All() {
				common[v] = true
			}
		}
	})
	bodies := map[string]*string{}
	known := map[string]bool{}
	for a := range attrs {
		known[py.Lower(a)] = true
	}
	calleeText := func(full string) *string {
		if b, ok := bodies[full]; ok {
			return b
		}
		parts := strings.Split(full, ".")
		var texts []source.Module
		if t, ok := ruDirs[py.Lower(parts[0])]; len(parts) == 3 && ok {
			texts = must(repo.ModuleTexts("manager", t, parts[1]))
		} else if len(parts) == 2 && common[parts[0]] {
			texts = must(repo.ModuleTexts("common", "", parts[0]))
		}
		var res *string
		if len(texts) > 0 {
			if b, ok := procBody(texts, parts[len(parts)-1]); ok {
				res = &b
			}
		}
		bodies[full] = res
		return res
	}
	moduleCall := func(expr string) *modCall {
		for _, m := range reModCall.FindIter(expr) {
			head := py.Lower(m.Group(2))
			_, isDir := ruDirs[head]
			g4 := m.Group(4)
			if (isDir && g4 != "") || (common[m.Group(2)] && g4 == "") {
				var args []string
				for _, a := range strings.Split(m.Group(5), ",") {
					args = append(args, py.Strip(a))
				}
				return &modCall{m.Group(1), args}
			}
		}
		return nil
	}
	assigned := func(ident string) (string, bool) {
		found := pyre.Cached(`(?m)^[ \t]*(?:ЭтотОбъект\.|ЭтаФорма\.|Форма\.)?`+pyre.Escape(ident)+
			`[ \t]*=[ \t]*([^;]+);`, pyre.I).FindAll(code)
		if len(found) == 0 {
			return "", false
		}
		return py.Strip(found[len(found)-1]), true
	}
	var trace func(expr string, depth int) *modCall
	trace = func(expr string, depth int) *modCall {
		call := moduleCall(expr)
		if call != nil || depth > 5 {
			return call
		}
		seen := map[string]bool{}
		for _, m := range reWizIdent.FindIter(expr) {
			ident := m.Group(1)
			if seen[ident] {
				continue
			}
			seen[ident] = true
			if formSelf[py.Lower(ident)] {
				continue
			}
			rhs, ok := assigned(ident)
			if ok && rhs != "" && !strings.HasPrefix(py.Lower(rhs), "параметры.") {
				if got := trace(rhs, depth+1); got != nil {
					return got
				}
			}
		}
		return nil
	}
	owner := func(args []string) *[2]string {
		for _, a := range args {
			ident := reSelfPref.Sub("", a, 0)
			if reIdentFull.FullMatch(ident) == nil || formSelf[py.Lower(ident)] || py.Lower(ident) == "объект" {
				continue
			}
			rhs, _ := assigned(ident)
			if m := reParamsOf.FullMatch(py.Strip(rhs)); m != nil {
				return &[2]string{"param", m.Group(1)}
			}
			if known[py.Lower(ident)] {
				return &[2]string{"data", ident}
			}
		}
		return nil
	}
	for _, nv := range names {
		n := pyStr(nv)
		el := pyre.Escape(n)
		target := targetOf(el, aliasesOf(code, el, ""))
		var call *modCall
		for _, rhs := range pyre.Cached(`(?m)^[ \t]*(?:`+target+`)\.Видимость[ \t]*=[ \t]*([^;]+);`, pyre.I).FindAll(code) {
			if call = trace(rhs, 0); call != nil {
				break
			}
		}
		if call == nil {
			// свойство элемента по имени строкой (УстановитьСвойствоЭлементаФормы(Элементы, "Имя", "Видимость", ...)):
			// решает значение после «Видимость»
			for _, s := range sts {
				c := moduleCall(s)
				if c == nil {
					continue
				}
				low := make([]string, len(c.args))
				quoted := false
				for i, a := range c.args {
					low[i] = py.Lower(strings.Trim(a, `"`))
					if py.Lower(a) == py.Lower(`"`+n+`"`) {
						quoted = true
					}
				}
				if i := slices.Index(low, "видимость"); quoted && i >= 0 {
					rest := c.args[i+1:]
					call = nil
					if len(rest) > 0 {
						call = trace(rest[0], 0)
					}
					if call != nil {
						break
					}
				}
			}
		}
		if call == nil {
			// вызов другого модуля с Элементы или самой формой: элемент называет тело вызванной процедуры
			for _, s := range sts {
				c := moduleCall(s)
				if c == nil || !slices.ContainsFunc(c.args, func(a string) bool {
					switch py.Lower(a) {
					case "элементы", "этотобъект", "этаформа", "форма":
						return true
					}
					return false
				}) {
					continue
				}
				if body := calleeText(c.full); body != nil && *body != "" && setsVisibility(*body, n) {
					call = c
					break
				}
			}
		}
		if call != nil {
			out[n] = &dataOwner{owner: owner(call.args), call: call.full}
		}
	}
	return out
}

var kindWordsObj = map[string]string{"Catalog": "справочник", "Document": "документ", "Report": "отчёт",
	"DataProcessor": "обработка", "InformationRegister": "регистр сведений", "AccumulationRegister": "регистр накопления",
	"ChartOfCharacteristicTypes": "план видов характеристик", "BusinessProcess": "бизнес-процесс", "Task": "задача",
	"Enum": "перечисление"}

var (
	reTechWords = pyre.MustCompile(`\s*\((?:[^)]*(?:сервер|клиент|переопредел|глобальн|вызов)[^)]*)\)|`+
		`(?:\s+(?:клиент|сервер|вызов|сервера|переопределяемый|локализация|повт|исп|УТ|БЗК|ЛокализацияУТ))+$`, pyre.I)
	reSynRu     = pyre.MustCompile(`<Synonym>\s*<v8:item>\s*<v8:lang>ru</v8:lang>\s*<v8:content>([^<]*)</v8:content>`, 0)
	reCommonSys = pyre.MustCompile(`(?i)общего назначения|общие|стандартные подсистемы`, 0)
)

// callWords – _call_words: решающий вызов словами – для причины переключателя «Показано / Скрыто»: {"system":
// подсистема или объект – синоним модуля без технических слов, у модуля менеджера – «отчёт «...»»; у общих модулей
// вроде «Общего назначения» – пусто, "rule": имя процедуры словами}.
func callWords(call string, repo *source.Repo) D {
	parts := strings.Split(call, ".")
	if len(parts) < 2 {
		return newD()
	}
	rule := humanize(parts[len(parts)-1])
	synonym := func(rel string) string {
		x, _ := must2(repo.Read(rel, ""))
		if m := reSynRu.Search(x); m != nil {
			return py.Strip(m.Group(1))
		}
		return ""
	}
	if t, ok := ruDirs[py.Lower(parts[0])]; len(parts) == 3 && ok {
		d, _ := source.TypeDirs.Get(t)
		syn := synonym(d + "/" + parts[1] + ".xml")
		if syn == "" {
			syn = humanize(parts[1])
		}
		kind := kindWordsObj[t]
		if kind == "" {
			kind = py.Lower(ruOf(t))
		}
		return newD("system", kind+" «"+syn+"»", "rule", rule)
	}
	syn := synonym("CommonModules/" + parts[0] + ".xml")
	if syn == "" {
		syn = humanize(parts[0])
	}
	system := py.Strip(reTechWords.Sub("", syn, 0))
	if reCommonSys.Match(system) != nil {
		system = ""
	}
	return newD("system", system, "rule", rule)
}

// fieldChoices – _field_choices: {путь данных: [[значение, представление]]} – список выбора поля формы.
func fieldChoices(xml string) map[string]L {
	out := map[string]L{}
	if xml == "" {
		return out
	}
	for _, b := range Bindings(xml).All() {
		path := pyStr(idx(b, "path"))
		if !truthy(idx(b, "choices")) {
			continue
		}
		if _, ok := out[path]; ok {
			continue
		}
		l := newL()
		for _, c := range items(idx(b, "choices")) {
			p, v := pyIndex(c, 0), pyIndex(c, 2)
			l.Append(newL(v, or(p, v)))
		}
		out[path] = l
	}
	return out
}

// numberOf – _number: число из строки (целое – int), не число – сама строка.
func numberOf(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	f, ok := parseFloat(s)
	if !ok {
		return v
	}
	if math.IsInf(f, 0) || math.IsNaN(f) || f != math.Trunc(f) {
		return f
	}
	if math.Abs(f) < 1<<62 {
		return int(f)
	}
	b, _ := new(big.Float).SetFloat64(f).Int(nil)
	return b
}

// formAttrTitles – _form_attr_titles: {реквизит формы: заголовок}.
func formAttrTitles(xml string, m *meta.Meta) D {
	out := newD()
	if xml == "" {
		return out
	}
	r := newResolver(m, parseXML(xml), nil)
	for n, a := range r.formAttrs.All() {
		out.Set(n, a.Synonym)
	}
	return out
}

// titlesOf – _titles: {имя элемента Form.xml: подпись} – для списка элементов, которые решает параметр.
func titlesOf(spec D) D {
	out := newD()
	var walk func(its any)
	walk = func(its any) {
		for _, it := range items(its) {
			if truthy(get(it, "name")) {
				out.Set(pyStr(idx(it, "name")), or(or(TitleOf(it.(D)), get(it, "button")), ""))
			}
			for _, k := range []string{"row", "col", "items"} {
				walk(get(it, k))
			}
			for _, p := range items(or(get(it, "pages"), newL())) {
				if truthy(get(p, "name")) {
					out.Set(pyStr(idx(p, "name")), or(get(p, "title"), ""))
				}
				walk(get(p, "items"))
			}
			walk(get(it, "buttons"))
		}
	}
	walk(get(spec, "body"))
	walk(get(spec, "footer"))
	walk(get(spec, "commands"))
	for _, h := range items(or(get(spec, "auto_hidden"), newL())) {
		k := pyStr(idx(h, "name"))
		if !out.Has(k) {
			out.Set(k, or(get(h, "title"), ""))
		}
	}
	res := newD()
	for k, v := range out.All() {
		if truthy(v) {
			res.Set(k, v)
		}
	}
	return res
}
