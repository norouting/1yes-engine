// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// ApplyErr – ошибка перехвата, с которой 1С не применит расширение: Origin – текст модуля с методом расширения
// (base.ModuleText.Origin), строка – его заголовка.
type ApplyErr struct {
	CompileErr
	Origin string
}

// ApplyErrors – перехваты методов модуля, с которыми платформа не применит расширение (проверка применимости
// /CheckCanApplyConfigurationExtensions 8.3.27, 31.10, пробы cprobe33–38; CheckConfig их не судит): метода нет в модуле
// основной конфигурации (имя из аннотации – с учётом регистра); вид (процедура, функция) не тот – у любого перехвата,
// и &Перед над функцией; список параметров – другое число или Знач (имена и значения по умолчанию – можно); текст
// &ИзменениеИКонтроль без #Вставка и строк #Удаление – не тот, что у метода: строки сравниваются без пробелов по краям,
// пустые не в счёт, регистр, пробелы внутри строки и комментарии – в счёт, заголовок и строка конца – нет. Одна ошибка
// на метод (первая по этому порядку). Перехват обработчика события модуля (extEvents) метода в основной конфигурации не
// требует, вид и параметры не сверяются – только текст &ИзменениеИКонтроль. kind и typ – вид модуля и тип объекта (как
// у engine check: object, manager, recordset, form, common...; Catalog, Document...). texts – как у base.NewModuleCtx,
// тексты расширений – до снятия #Вставка и #Удаление; без текста основной конфигурации первым («конфигурация») не
// судим: не знаем, есть ли метод (и 1С без модуля его не ищет). Метод с заголовком под #Если и одноимённые методы по
// веткам #Если – не судим.
func ApplyErrors(kind, typ string, texts []base.ModuleText) []ApplyErr {
	if len(texts) < 2 || texts[0].Origin != "конфигурация" {
		return nil
	}
	main := map[string][]*bsl.Proc{}
	for _, p := range bsl.NewModule(texts[0].Text, texts[0].Origin, false).Procs {
		main[p.Name] = append(main[p.Name], p)
	}
	events, known := extEvents(kind, typ)
	var out []ApplyErr
	for _, t := range texts[1:] {
		if !strings.HasPrefix(t.Origin, "расширение ") {
			continue
		}
		for _, p := range bsl.NewModule(t.Text, t.Origin, false).Procs {
			hook, arg := "", ""
			for _, a := range p.Annots {
				if h, ok := base.Hooks.Get(a.Key); ok && a.HasArg && a.Arg != "" && !a.Cut {
					hook, arg = h, a.Arg
					break
				}
			}
			if hook == "" || p.InPP {
				continue
			}
			if text := extApplyErr(p, main[arg], hook, arg, events[arg] || !known); text != "" {
				out = append(out, ApplyErr{CompileErr{Text: text, Proc: p.Name, Line: p.Line}, t.Origin})
			}
		}
	}
	return out
}

// extApplyErr – текст ошибки применения перехвата p (вид hook, аннотация с именем arg) над методами основной
// конфигурации base с этим именем; event – перехват события модуля (или вид модуля без списка событий): ни метода, ни
// вида и параметров не требует; "" – применится или не судим.
func extApplyErr(p *bsl.Proc, base []*bsl.Proc, hook, arg string, event bool) string {
	switch {
	case len(base) == 0 && !event:
		return `Не найден метод "` + arg + `", указанный в аннотации метода "` + p.Name + `".`
	case len(base) != 1 || base[0].InPP:
		return ""
	}
	b := base[0]
	if f := extIsFunc(p); f != extIsFunc(b) && !event {
		kind := map[bool]string{true: "функцией", false: "процедурой"}
		return `Метод "` + p.Name + `" является ` + kind[f] + `, а метод расширяемой конфигурации является ` + kind[!f] + "."
	}
	pe, be := extHeadEnd(p.Text), extHeadEnd(b.Text)
	if pe < 0 || be < 0 {
		return ""
	}
	if pp, bp := extHeadParams(p, pe), extHeadParams(b, be); !event && pp != nil && bp != nil &&
		!slices.EqualFunc(*pp, *bp, func(x, y bsl.Param) bool { return x.ByVal == y.ByVal }) {
		return `Список параметров метода "` + p.Name + `" не соответствует методу "` + b.Name + `".`
	}
	if hook != "change" {
		return ""
	}
	pl, okp := extBodyLines(p.Text, pe, true)
	bl, okb := extBodyLines(b.Text, be, false)
	if okp && okb && !slices.Equal(pl, bl) {
		return `Текст метода "` + p.Name + `" не соответствует методу "` + b.Name + `".`
	}
	return ""
}

// extHeadEnd – конец заголовка в тексте метода (bsl.Proc.Text): за «)» списка параметров и словом Экспорт; строки и
// комментарии внутри списка (значение по умолчанию – строка со скобкой) пропускаются; -1 – не нашли.
func extHeadEnd(text string) int {
	i := strings.IndexByte(text, '(')
	if i < 0 {
		return -1
	}
	for depth := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '"':
			j := strings.IndexByte(text[i+1:], '"')
			if j < 0 {
				return -1
			}
			i += j + 1
		case c == '/' && strings.HasPrefix(text[i:], "//"):
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				return -1
			}
			i += j
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth > 0 {
				continue
			}
			rest := strings.TrimLeftFunc(text[i+1:], py.IsSpace)
			for _, w := range []string{"Экспорт", "Export"} {
				if len(rest) >= len(w) && strings.EqualFold(rest[:len(w)], w) {
					if r, _ := utf8.DecodeRuneInString(rest[len(w):]); len(rest) == len(w) || !py.IsWord(r) {
						return len(text) - len(rest) + len(w)
					}
				}
			}
			return i + 1
		}
	}
	return -1
}

// extHeadParams – параметры заголовка метода p (текст до конца заголовка end); nil – не разобрался.
func extHeadParams(p *bsl.Proc, end int) *[]bsl.Param {
	kw := map[bool]string{true: "КонецФункции", false: "КонецПроцедуры"}[extIsFunc(p)]
	ast, err := bsl.ParseProc(p.Text[:end]+"\n"+kw, p.Line, false)
	if err != nil || ast == nil {
		return nil
	}
	return &ast.Params
}

// extBodyLines – строки тела метода для сверки текста &ИзменениеИКонтроль: за строкой заголовка (end – конец заголовка;
// хвост его строки – только комментарий) и до строки конца (с неё начинается КонецПроцедуры или КонецФункции), без
// пробелов по краям, пустые – нет; ext – у метода расширения: строк #Вставка ... #КонецВставки нет, строк #Удаление и
// #КонецУдаления – тоже (их содержимое – в счёт). false – тело не выделить: не судим.
func extBodyLines(text string, end int, ext bool) ([]string, bool) {
	nl := strings.IndexByte(text[end:], '\n')
	if nl < 0 {
		return nil, false
	}
	if tail := py.Strip(text[end : end+nl]); tail != "" && !strings.HasPrefix(tail, "//") {
		return nil, false
	}
	body := strings.TrimRight(text[end+nl+1:], "\r\n")
	k := strings.LastIndexByte(body, '\n')
	last := py.Lower(strings.TrimLeftFunc(body[k+1:], py.IsSpace))
	if !strings.HasPrefix(last, "конецпроцедуры") && !strings.HasPrefix(last, "конецфункции") &&
		!strings.HasPrefix(last, "endprocedure") && !strings.HasPrefix(last, "endfunction") {
		return nil, false
	}
	var out []string
	insert := false
	for _, ln := range strings.Split(body[:max(k, 0)], "\n") {
		if kind, open, ok := extPPOf(ln); ext && ok {
			if kind == "insert" {
				insert = open
			}
			continue
		}
		if s := py.Strip(ln); s != "" && !insert {
			out = append(out, s)
		}
	}
	return out, true
}

// extEvents – обработчики событий модуля вида kind объекта типа typ, по-русски и по-английски (пробы cprobe36–38:
// событие другого типа объекта или модуля, имя в другом регистре – «Не найден метод»); known – список для этого вида
// модуля проверен: у формы и общего модуля событий-исключений нет; вид без проверенного списка (бизнес-процесс,
// задача, менеджер обработки и константы...) – не судим, есть ли метод, вид и параметры.
func extEvents(kind, typ string) (map[string]bool, bool) {
	switch kind {
	case "form", "common":
		return nil, true
	}
	set, ok := extEventSets[kind+" "+typ]
	return set, ok
}

// extEventEn – английские имена обработчиков событий.
var extEventEn = map[string]string{
	"ОбработкаЗаполнения":                  "Filling",
	"ПриКопировании":                       "OnCopy",
	"ОбработкаПроверкиЗаполнения":          "FillCheckProcessing",
	"ПередЗаписью":                         "BeforeWrite",
	"ПриЗаписи":                            "OnWrite",
	"ПередУдалением":                       "BeforeDelete",
	"ПриУстановкеНовогоКода":               "OnSetNewCode",
	"ПриУстановкеНовогоНомера":             "OnSetNewNumber",
	"ОбработкаПроведения":                  "Posting",
	"ОбработкаУдаленияПроведения":          "UndoPosting",
	"ПриКомпоновкеРезультата":              "OnComposeResult",
	"ОбработкаПолученияФормы":              "FormGetProcessing",
	"ОбработкаПолученияДанныхВыбора":       "ChoiceDataGetProcessing",
	"ОбработкаПолученияПредставления":      "PresentationGetProcessing",
	"ОбработкаПолученияПолейПредставления": "PresentationFieldsGetProcessing",
}

// extEventSets – «вид модуля тип объекта» → имена обработчиков событий.
var extEventSets = func() map[string]map[string]bool {
	set := func(names ...string) map[string]bool {
		out := map[string]bool{}
		for _, n := range names {
			out[n], out[extEventEn[n]] = true, true
		}
		return out
	}
	obj := []string{"ОбработкаЗаполнения", "ПриКопировании", "ОбработкаПроверкиЗаполнения", "ПередЗаписью", "ПриЗаписи",
		"ПередУдалением"}
	out := map[string]map[string]bool{
		"object Document": set(append(slices.Clone(obj), "ПриУстановкеНовогоНомера", "ОбработкаПроведения",
			"ОбработкаУдаленияПроведения")...),
		"object DataProcessor": set("ОбработкаПроверкиЗаполнения"),
		"object Report":        set("ОбработкаПроверкиЗаполнения", "ПриКомпоновкеРезультата"),
	}
	for _, t := range []string{"Catalog", "ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes",
		"ExchangePlan"} {
		out["object "+t] = set(append(slices.Clone(obj), "ПриУстановкеНовогоКода")...)
	}
	for _, t := range []string{"InformationRegister", "AccumulationRegister", "AccountingRegister", "CalculationRegister"} {
		out["recordset "+t] = set("ПередЗаписью", "ПриЗаписи", "ОбработкаПроверкиЗаполнения")
		out["manager "+t] = set("ОбработкаПолученияФормы")
	}
	for _, t := range []string{"Catalog", "Document", "ChartOfCharacteristicTypes", "ChartOfAccounts",
		"ChartOfCalculationTypes", "ExchangePlan", "BusinessProcess", "Task", "Enum"} {
		out["manager "+t] = set("ОбработкаПолученияФормы", "ОбработкаПолученияДанныхВыбора",
			"ОбработкаПолученияПредставления", "ОбработкаПолученияПолейПредставления")
	}
	return out
}()
