// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/branches.py
//
// Ветки развилки диаграммы 1Yes.Flow по коду: что 1С делает, когда ответ условия «да» и когда «нет». Развилка – строка
// «Если» / «ИначеЕсли» своего кода; по тексту модуля – условие целиком, ветки «Тогда» и другая, ходы ветки словами
// (частые приёмы кода проверки и записи), вызов процедуры того же модуля – её ходы (до двух уровней). Что не прочесть
// – не додумываем. Текст модуля исполнитель не меняет; разбор – без исполнения, на любой ветке (и невыполненной).
package viz

import (
	"slices"
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reKW = pyre.MustCompile(`(?i)(?<![\wЁё.])(ИначеЕсли|ElsIf|КонецЕсли|EndIf|Иначе|Else|Если|If|Тогда|Then|`+
		`КонецПроцедуры|EndProcedure|КонецФункции|EndFunction)(?![\wЁё])`, 0)
	reBFO   = pyre.MustCompile(`(?i)(?:ПолучитьФункциональнуюОпцию|GetFunctionalOption)\(\s*"([\wЁё]+)"\s*\)`, 0)
	reBHead = pyre.MustCompile(`(?is)^\s*(?:(?:ИначеЕсли|Если|Пока|ElsIf|If|While)\b.*?\b(?:Тогда|Then)\b|`+
		`(?:Для|For)\b.*?\b(?:Цикл|Do)\b|(?:Иначе|Else|КонецЕсли|EndIf|КонецЦикла|EndDo)\b)`, 0)
	reNStr = pyre.MustCompile(`(?is)НСтр\s*\(\s*"[^"]*?ru\s*=\s*'([^']*)'`, 0)
	reLit  = pyre.MustCompile(`^"((?:[^"]|"")*)"$`, pyre.S)
	// начало и конец периода функциями платформы: «НачалоДня(ТекущаяДатаСеанса())» – «начало текущего дня», от
	// реквизита – «начало дня «Дата»»
	rePeriod = pyre.MustCompile(`(?i)(Начало|Конец|BegOf|EndOf)(Дня|Часа|Минуты|Недели|Месяца|Квартала|Года|Day|Hour|`+
		`Minute|Week|Month|Quarter|Year)\s*\((.*)\)`, 0)
	reMinMax     = pyre.MustCompile(`(?i)(Макс|Мин|Max|Min)\s*\(|\?\s*\(`, 0)
	reBStrJoin   = pyre.MustCompile(`\s*\n\s*\|`, 0)
	reBWord      = pyre.MustCompile(`[\wЁё]+`, 0)
	reBProcDecl  = pyre.MustCompile(`(?i)\s*(?:Процедура|Функция|Procedure|Function)\s+([\wЁё]+)\s*\(`, 0)
	reBProcEnd   = pyre.MustCompile(`(?i)\s*(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)\b`, 0)
	reBAssign    = pyre.MustCompile(`\s*([\wЁё]+)\s*=(?!=)`, 0)
	reBMethod    = pyre.MustCompile(`\s*([\wЁё]+)\.([\wЁё]+)\s*\(`, 0)
	reBStruct    = pyre.MustCompile(`(?is)Новый\s+(?:Структура|Structure)\s*(?:\((.*)\))?`, 0)
	reBRowsCall  = pyre.MustCompile(`(?s)((?:[\wЁё]+\.)?[\wЁё]+)\.(Выгрузить|Unload|НайтиСтроки|FindRows|Скопировать|Copy)\s*\((.*)\)`, 0)
	reBFind      = pyre.MustCompile(`(?s)((?:[\wЁё]+\.)?[\wЁё]+)\.(?:Найти|Find)\s*\((.*)\)`, 0)
	reBFirst     = pyre.MustCompile(`((?:[\wЁё]+\.)?[\wЁё]+)\s*\[\s*0\s*\]`, 0)
	reBRowsHead  = pyre.MustCompile(`(?is)^\s*(?:ИначеЕсли|Если|ElsIf|If)\s+|\s+(?:Тогда|Then)\s*$`, 0)
	reBNoRow     = pyre.MustCompile(`(?i)(Не\s+|Not\s+)?([\wЁё]+)\s*(=|<>)\s*(?:Неопределено|Undefined)`, 0)
	reBCount     = pyre.MustCompile(`(?i)((?:[\wЁё]+\.)?[\wЁё]+)\.(?:Количество|Count)\(\)\s*(>|<>|=|>=)\s*(0|1)`, 0)
	reBTermCol   = pyre.MustCompile(`(.+?)\.([\wЁё]+)`, 0)
	reBCall      = pyre.MustCompile(`(?:[\wЁё]+\.)*([\wЁё]+)\s*\(`, 0)
	reBQuoted    = pyre.MustCompile(`"([\wЁё.]+)"`, 0)
	reBLoopOpen  = pyre.MustCompile(`(?i)(?<![\wЁё])(?:Цикл|Do)(?![\wЁё])`, 0)
	reBLoopClose = pyre.MustCompile(`(?i)(?<![\wЁё])(?:КонецЦикла|EndDo)(?![\wЁё])`, 0)
	reBStrLit    = pyre.MustCompile(`"[^"]*"`, 0)
	reBEnumLit   = pyre.MustCompile(`Перечисления\.[\wЁё]+\.[\wЁё]+`, 0)
	reBFormObj   = pyre.MustCompile(`(?<![\wЁё.])Объект\.([\wЁё]+)(?![\wЁё])`, 0)
	reBThisObj   = pyre.MustCompile(`(?<![\wЁё.])(?:ЭтотОбъект|ThisObject)\.`, 0)
	reBName      = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)(?![\wЁё])`, 0)
	reBPath      = pyre.MustCompile(`"([\wЁё]+(?:\.[\wЁё]+)*)"`, 0)
	reBTitleObj  = pyre.MustCompile(`^(?:Объект|ЭтотОбъект)\.`, 0)
	reBSpaces    = pyre.MustCompile(`\s+`, 0)
	reBValEnum   = pyre.MustCompile(`Перечисления\.([\wЁё]+)\.([\wЁё]+)`, 0)
	reBTrue      = pyre.MustCompile(`(?i)истина|true`, 0)
	reBFalse     = pyre.MustCompile(`(?i)ложь|false`, 0)
	reBEmpty     = pyre.MustCompile(`(?i)неопределено|undefined|""|'00010101'|[\wЁё.]+\.ПустаяСсылка\(\)`, 0)
	reBEmptyDate = pyre.MustCompile(`(?i)(?:Дата|Date)\(\s*1\s*,\s*1\s*,\s*1\s*(?:,\s*0\s*){0,3}\)`, 0)
	reBNum       = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	reBNow       = pyre.MustCompile(`(?i)(?:ТекущаяДатаСеанса|ТекущаяДата|CurrentSessionDate|CurrentDate)\(\)`, 0)
	reBSetText   = pyre.MustCompile(`(?is)([\wЁё]+)\s*=\s*(.*)$`, 0)
	reBTpl       = pyre.MustCompile(`(?i)(?:СтрШаблон|StrTemplate)\s*\(\s*([\wЁё]+)\s*[,)]`, 0)
	reBUncheck   = pyre.MustCompile(`(?i)([\wЁё]*Непроверяем[\wЁё]*)\.(?:Добавить|Add)\(\s*"([^"]+)"`, 0)
	reBCheck     = pyre.MustCompile(`(?i)\bПроверяемыеРеквизиты\.(?:Добавить|Add)\(\s*"([^"]+)"`, 0)
	reBRefuse    = pyre.MustCompile(`(?i)\bОтказ\s*=\s*Истина\b|\bCancel\s*=\s*True\b`, 0)
	reBMessage   = pyre.MustCompile(`(?i)(?:^|[^\wЁё])(СообщитьПользователю|Сообщить|Message)\s*\(`, 0)
	reBCancel    = pyre.MustCompile(`(?i)отказ|cancel`, 0)
	reBReturn    = pyre.MustCompile(`(?i)(?:Возврат|Return)\b`, 0)
	reBRaise     = pyre.MustCompile(`(?is)(?:ВызватьИсключение|Raise)\b\s*(.*)$`, 0)
	reBFill      = pyre.MustCompile(`(?is)((?:[\wЁё]+\.)?[\wЁё]+)\s*=\s*(.+)$`, 0)
	reBRowsOp    = pyre.MustCompile(`(?i)((?:[\wЁё]+\.)?[\wЁё]+)\.(Очистить|Добавить|Загрузить|Удалить|Clear|Add|Load|Delete)\s*\(`, 0)
	reBNumber    = pyre.MustCompile(`(?i)(?:ЭтотОбъект\.)?(УстановитьНовыйНомер|SetNewNumber)\s*\(`, 0)
	reBLocalCall = pyre.MustCompile(`(?i)(?:ЭтотОбъект\.)?([\wЁё]+)\s*\(`, 0)
	reBAnyCall   = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)\s*\(`, 0)
	reBProcName  = pyre.MustCompile(`(?i)\s*(?:Процедура|Функция|Procedure|Function)\s+([\wЁё]+)`, 0)
	reBExit      = pyre.MustCompile(`(?i)(?:Возврат|Return|ВызватьИсключение|Raise)\b`, 0)
	reBDepthOpen = pyre.MustCompile(`(?i)(?<![\wЁё])(?:Если|If|Цикл|Do)(?![\wЁё])`, 0)
	reBDepthEnd  = pyre.MustCompile(`(?i)(?<![\wЁё])(?:КонецЕсли|EndIf|КонецЦикла|EndDo)(?![\wЁё])`, 0)
	reBNotify    = pyre.MustCompile(`(?i)Новый\s+(?:ОписаниеОповещения|NotifyDescription)\s*\(\s*"([\wЁё]+)"`, 0)
	reBCallHead  = pyre.MustCompile(`((?:[\wЁё]+\.)*[\wЁё]+)\s*\(`, 0)
	reBVarSet    = pyre.MustCompile(`([\wЁё]+)\s*=`, 0)
	reBCallArgs  = pyre.MustCompile(`((?:[\wЁё]+\.)*[\wЁё]+)\s*\((.*)$`, pyre.S)
	reBCancelSet = pyre.MustCompile(`(?i)(?:Отказ\s*=\s*Истина|Cancel\s*=\s*True)\b`, 0)
	reBIfLine    = pyre.MustCompile(`(?i)\s*(?:Если|ИначеЕсли|If|ElsIf)(?![\wЁё])`, 0)
	reBParen     = pyre.MustCompile(`\((.*?)\)`, 0)
	reBVal       = pyre.MustCompile(`(?i)^\s*(?:Знач|Val)\s+`, 0)
	reBRestSet   = pyre.MustCompile(`(?is)([\wЁё]+)\s*=(?!=)\s*(.+)$`, 0)
	reBNew       = pyre.MustCompile(`(?i)Новый\b|New\b`, 0)
	reBAddLit    = pyre.MustCompile(`(?is)([\wЁё]+)\.(?:Добавить|Add)\s*\(\s*"([\wЁё.]+)"`, 0)
	reBRestCall  = pyre.MustCompile(`(?is)(?:([\wЁё]+)\.)?([\wЁё]+)\s*\((.*)$`, 0)
	reBOwnObj    = pyre.MustCompile(`(?i)ЭтотОбъект|ThisObject|Объект|Элементы|Items|ЭтаФорма|ThisForm|Форма|Параметры|Parameters`, 0)
	reBElement   = pyre.MustCompile(`(?is)(?:Форма\.)?(?:Элементы|Items)\.([\wЁё]+)\.([\wЁё]+)\s*=\s*(.+)$`, 0)
	reBElemCall  = pyre.MustCompile(`(?is)(?:[\wЁё]+\.)?[\wЁё]+\s*\((.*)$`, 0)
	reBItems     = pyre.MustCompile(`(?i)(?:Форма\.)?(?:Элементы|Items)`, 0)
	reBEffectKey = pyre.MustCompile(`:| значением | из `, 0)
	reBClears    = pyre.MustCompile(`^Очищает `, 0)
)

var kwNorm = map[string]string{"elsif": "иначеесли", "endif": "конецесли", "else": "иначе", "if": "если", "then": "тогда",
	"endprocedure": "конецпроцедуры", "endfunction": "конецфункции"}

const (
	codeLines = 40 // код ветки для показа – не длиннее
	restMax   = 3  // ходов «в остальном» у ветки – не больше
)

// collection – _COLLECTION: методы коллекций платформы – не вызов модуля.
var collection = map[string]bool{"добавить": true, "add": true, "вставить": true, "insert": true, "удалить": true,
	"delete": true, "очистить": true, "clear": true, "загрузить": true, "load": true, "выгрузить": true, "unload": true,
	"свернуть": true, "groupby": true, "сортировать": true, "sort": true, "установить": true, "set": true,
	"заполнитьзначения": true, "fillvalues": true, "сдвинуть": true, "move": true, "загрузитьколонку": true,
	"loadcolumn": true}

func sp(s string) *string { return &s }

func kwWord(m *pyre.Match) string {
	w := py.Lower(m.Group(1))
	if v, ok := kwNorm[w]; ok {
		return v
	}
	return w
}

// at – xs[i] Python: отрицательный – от конца, вне списка – IndexError.
func at(xs []string, i int) string {
	if i < 0 {
		i += len(xs)
	}
	if i < 0 || i >= len(xs) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[i]
}

// lines – xs[a:b] Python (неотрицательные границы, выход за список – обрезка).
func lines(xs []string, a, b int) []string {
	a, b = max(a, 0), min(b, len(xs))
	if a >= b {
		return nil
	}
	return xs[a:b]
}

// Scan – scan: строки модуля → код без строковых литералов и комментариев и текст без комментариев (с литералами).
// Строка 1С, продолженная на следующих («|...»), – литерал.
func Scan(src []string) (code, text []string) {
	inStr := false
	for _, raw := range src {
		var c, t strings.Builder
		for i, n := 0, len(raw); i < n; {
			ch := raw[i]
			if inStr {
				t.WriteByte(ch)
				if ch == '"' {
					if i+1 < n && raw[i+1] == '"' {
						t.WriteByte('"')
						i += 2
						continue
					}
					inStr = false
					c.WriteString(`""`)
				}
				i++
				continue
			}
			if ch == '"' {
				inStr = true
				t.WriteByte(ch)
				i++
				continue
			}
			if strings.HasPrefix(raw[i:], "//") {
				break
			}
			c.WriteByte(ch)
			t.WriteByte(ch)
			i++
		}
		code = append(code, c.String())
		text = append(text, t.String())
	}
	return code, text
}

// CodeOnly – code_only.
func CodeOnly(src []string) []string { c, _ := Scan(src); return c }

// kwTokens – _tokens: ключевые слова условий с номера строки start (1-based), по одному.
type kwTokens struct {
	code []string
	k    int
	ms   []*pyre.Match
}

func newTokens(code []string, start int) *kwTokens { return &kwTokens{code: code, k: start - 2} }

func (t *kwTokens) next() (int, string, bool) {
	for len(t.ms) == 0 {
		t.k++
		if t.k >= len(t.code) {
			return 0, "", false
		}
		if t.k >= 0 {
			t.ms = reKW.FindIter(t.code[t.k])
		}
	}
	m := t.ms[0]
	t.ms = t.ms[1:]
	return t.k + 1, kwWord(m), true
}

// Block – развилка: строки условия, ветки «Тогда» и другой (nil – нет), chain – другая – цепочка «ИначеЕсли».
type Block struct {
	Cond, Then [2]int
	Other      *[2]int
	Chain      bool
}

// IfBlock – if_block: развилка в строке line («Если» или «ИначеЕсли»); не развилка или блок не закрыт – nil.
func IfBlock(src []string, line int, code []string) *Block {
	if len(code) == 0 {
		code = CodeOnly(src)
	}
	toks := newTokens(code, line)
	ln, w, ok := toks.next()
	if !ok || ln != line || (w != "если" && w != "иначеесли") {
		return nil
	}
	thenAt := 0
	for ln, w, ok := toks.next(); ok; ln, w, ok = toks.next() {
		if w == "тогда" {
			thenAt = ln
			break
		}
		if w == "конецпроцедуры" || w == "конецфункции" {
			return nil
		}
	}
	if thenAt == 0 {
		return nil
	}
	depth, cut, kind := 0, 0, ""
	for ln, w, ok := toks.next(); ok; ln, w, ok = toks.next() {
		switch {
		case w == "конецпроцедуры" || w == "конецфункции":
			return nil
		case w == "если":
			depth++
		case w == "конецесли":
			if depth == 0 {
				if cut == 0 {
					return &Block{Cond: [2]int{line, thenAt}, Then: [2]int{thenAt + 1, ln - 1}}
				}
				o := cut
				if kind == "иначе" {
					o++
				}
				return &Block{Cond: [2]int{line, thenAt}, Then: [2]int{thenAt + 1, cut - 1}, Other: &[2]int{o, ln - 1},
					Chain: kind == "иначеесли"}
			}
			depth--
		case (w == "иначе" || w == "иначеесли") && depth == 0 && cut == 0:
			cut, kind = ln, w
		}
	}
	return nil
}

// ConditionSource – condition_source: текст условия целиком – строки от «Если» до «Тогда» одной строкой.
func ConditionSource(src []string, b *Block) string {
	var out []string
	for _, x := range lines(src, b.Cond[0]-1, b.Cond[1]) {
		out = append(out, py.Strip(x))
	}
	return strings.Join(out, " ")
}

// statements – _statements: операторы через «;» – вне строк и скобок.
func statements(text string) []string {
	var out []string
	var buf strings.Builder
	depth, inStr := 0, false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inStr {
			buf.WriteByte(ch)
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case ch == '"':
			inStr = true
		case ch == '(':
			depth++
		case ch == ')':
			depth = max(0, depth-1)
		case ch == ';' && depth == 0:
			out = append(out, buf.String())
			buf.Reset()
			continue
		}
		buf.WriteByte(ch)
	}
	if py.Strip(buf.String()) != "" {
		out = append(out, buf.String())
	}
	return out
}

// args – _args: аргументы вызова (текст после открывающей скобки) – через запятую вне строк и скобок.
func args(s string) []string {
	var out []string
	var buf strings.Builder
	depth, inStr := 0, false
loop:
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			buf.WriteByte(ch)
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case ch == '"':
			inStr = true
		case ch == '(':
			depth++
		case ch == ')':
			if depth == 0 {
				break loop
			}
			depth--
		case ch == ',' && depth == 0:
			out = append(out, py.Strip(buf.String()))
			buf.Reset()
			continue
		}
		buf.WriteByte(ch)
	}
	return append(out, py.Strip(buf.String()))
}

// closeAt – _close: позиция скобки, которая закрывает открытую перед i (вне строк), или -1.
func closeAt(s string, i int) int {
	depth, inStr := 0, false
	for k := i; k < len(s); k++ {
		ch := s[k]
		switch {
		case inStr:
			inStr = ch != '"'
		case ch == '"':
			inStr = true
		case ch == '(':
			depth++
		case ch == ')':
			if depth == 0 {
				return k
			}
			depth--
		}
	}
	return -1
}

var periodEdge = map[string]string{"начало": "начало", "конец": "конец", "beg": "начало", "end": "конец"}

var periodUnit = map[string][2]string{"дня": {"дня", "текущего"}, "day": {"дня", "текущего"},
	"часа": {"часа", "текущего"}, "hour": {"часа", "текущего"}, "минуты": {"минуты", "текущей"},
	"minute": {"минуты", "текущей"}, "недели": {"недели", "текущей"}, "week": {"недели", "текущей"},
	"месяца": {"месяца", "текущего"}, "month": {"месяца", "текущего"}, "квартала": {"квартала", "текущего"},
	"quarter": {"квартала", "текущего"}, "года": {"года", "текущего"}, "year": {"года", "текущего"}}

// str1c – _str: текст строки 1С словами: «""» – одна кавычка, продолжение на следующей строке («|») – через пробел.
func str1c(raw string) string {
	return py.Strip(strings.ReplaceAll(reBStrJoin.Sub(" ", raw, 0), `""`, `"`))
}

// names – _names: колонки строкой («"А, Б"») → имена; не строка – nil, ok=false; пустая – пусто.
func litNames(arg string) ([]string, bool) {
	m := reLit.FullMatch(py.Strip(arg))
	if m == nil {
		if py.Strip(arg) != "" {
			return nil, false
		}
		return []string{}, true
	}
	out := []string{}
	for _, x := range strings.Split(m.Group(1), ",") {
		if py.Strip(x) != "" {
			out = append(out, py.Strip(x))
		}
	}
	for _, x := range out {
		if reBWord.FullMatch(x) == nil {
			return nil, false
		}
	}
	return out, true
}

type sortKey struct {
	col  string
	desc bool
}

// order – _order: порядок сортировки строкой → [(колонка, по убыванию)]; не прочесть – ok=false.
func order(arg string) ([]sortKey, bool) {
	m := reLit.FullMatch(py.Strip(arg))
	if m == nil {
		return nil, false
	}
	out := []sortKey{}
	for _, part := range strings.Split(m.Group(1), ",") {
		w := strings.FieldsFunc(part, func(r rune) bool { return py.IsSpace(r) })
		if len(w) == 0 || len(w) > 2 || reBWord.FullMatch(w[0]) == nil {
			return nil, false
		}
		l := ""
		if len(w) == 2 {
			l = py.Lower(w[1])
		}
		out = append(out, sortKey{w[0], len(w) == 2 && (l == "убыв" || l == "desc")})
	}
	return out, true
}

// terms – _terms: слагаемые выражения – вне строк и скобок; другие действия – nil.
func terms(expr string) []string {
	var out []string
	var buf strings.Builder
	depth, inStr := 0, false
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		switch {
		case inStr:
			inStr = ch != '"'
		case ch == '"':
			inStr = true
		case ch == '(' || ch == '[':
			depth++
		case ch == ')' || ch == ']':
			depth--
		case depth == 0 && ch == '+':
			out = append(out, py.Strip(buf.String()))
			buf.Reset()
			continue
		case depth == 0 && (ch == '-' || ch == '*' || ch == '/'):
			return nil
		}
		buf.WriteByte(ch)
	}
	out = append(out, py.Strip(buf.String()))
	for _, x := range out {
		if x == "" {
			return nil
		}
	}
	return out
}

var negPairs = [][2]string{{"нет строк ", "есть строки "}, {" – пусто", " – заполнено"}, {" – да", " – нет"}}

var reAndOr = pyre.MustCompile(` (?:и|или) `, 0)

// Negate – negate: обратное условие словами («нет строк ...» – «есть строки ...», «X – пусто» – «X – заполнено»,
// «X – да» – «X – нет»; одно условие); остальное – «не (...)». nil и "" – nil.
func Negate(text *string) *string {
	if text == nil || *text == "" {
		return nil
	}
	t := *text
	for _, ab := range negPairs {
		for _, xy := range [][2]string{{ab[0], ab[1]}, {ab[1], ab[0]}} {
			x, y := xy[0], xy[1]
			if strings.HasPrefix(x, " ") && strings.HasSuffix(t, x) && reAndOr.Search(t) == nil {
				return sp(t[:len(t)-len(x)] + y)
			}
			if !strings.HasPrefix(x, " ") && strings.HasPrefix(t, x) {
				return sp(y + t[len(x):])
			}
		}
	}
	return sp("не (" + t + ")")
}

// procSpan – процедура модуля: строки объявления и конца (1-based).
type procSpan struct{ a, b int }

// Procedures – procedures: процедуры и функции модуля – имя в нижнем регистре → строки объявления и конца.
func Procedures(src []string, code []string) *py.Dict[string, procSpan] {
	if len(code) == 0 {
		code = CodeOnly(src)
	}
	out := py.NewDict[string, procSpan]()
	cur, start := "", 0
	for k, c := range code {
		if m := reBProcDecl.Match(c); m != nil {
			cur, start = py.Lower(m.Group(1)), k+1
		} else if cur != "" && reBProcEnd.Match(c) != nil {
			out.Set(cur, procSpan{start, k + 1})
			cur = ""
		}
	}
	return out
}

// Name – поле документа для веток: название, вид узла (attribute | tabular | option | ...), id узла ("" – нет).
type Name struct{ Title, Kind, ID string }

// Words – словами условие «Если ... Тогда» (local – переменные процедуры, которые прочли: имя → название); nil – не
// прочесть.
type Words func(src string, local *py.Dict[string, string]) *string

type setAt struct {
	line int
	name string
	rhs  string
}

type opAt struct {
	line int
	meth string
	args []string
}

type walkItem struct {
	cond *string
	s    string
	ln   int
}

type local struct{ title, expr string }

type def struct {
	title string
	ways  []any
}

// Reader – ходы веток одного модуля словами: names – реквизит, табличная часть или опция → название, вид, id; run –
// write | post; words – условие словами; form – модуль формы (реквизит документа – только «Объект.Имя»); cols –
// колонки табличных частей «ТЧ.Колонка» → (название, id); types – тип-ссылка реквизита или колонки (имя или
// «ТЧ.Колонка» → «справочник «Пользователи»»).
type Reader struct {
	Lines, Code, Text []string
	Names             *py.Dict[string, Name]
	Run               string
	Form              bool
	Cols              map[string][2]string
	Types             map[string]string
	Words             Words
	ET                EnumTitle // синонимы значений перечислений (ENUM_TITLE Python); nil – нет
	Procs             *py.Dict[string, procSpan]

	calls   map[string]map[string]bool
	sets    map[string]*py.Dict[string, []setAt]
	ops     map[string]map[string][]opAt
	walks   map[string]map[int]*string
	partial map[int]bool // строки, где словами прочли не все условия над оператором
}

// NewReader – Reader модуля.
func NewReader(src []string, names *py.Dict[string, Name], run string, words Words, form bool,
	cols map[string][2]string, types map[string]string) *Reader {
	if run == "" {
		run = "post"
	}
	if cols == nil {
		cols = map[string][2]string{}
	}
	if types == nil {
		types = map[string]string{}
	}
	if words == nil {
		words = func(string, *py.Dict[string, string]) *string { return nil }
	}
	r := &Reader{Lines: src, Names: names, Run: run, Form: form, Cols: cols, Types: types, Words: words,
		calls: map[string]map[string]bool{}, sets: map[string]*py.Dict[string, []setAt]{},
		ops: map[string]map[string][]opAt{}, walks: map[string]map[int]*string{}, partial: map[int]bool{}}
	r.Code, r.Text = Scan(src)
	r.Procs = Procedures(src, r.Code)
	return r
}

func (r *Reader) name(n string) Name {
	v, ok := r.Names.Get(n)
	if !ok {
		py.Throw("KeyError", py.ReprStr(n))
	}
	return v
}

func (r *Reader) proc(p string) procSpan {
	v, ok := r.Procs.Get(p)
	if !ok {
		py.Throw("KeyError", py.ReprStr(p))
	}
	return v
}

// condAt – _cond_at: условие «Если» / «ИначеЕсли» в строке k словами; не прочесть – nil.
func (r *Reader) condAt(k int) *string {
	blk := IfBlock(r.Lines, k, r.Code)
	if blk == nil {
		return nil
	}
	src := ConditionSource(r.Lines, blk)
	if c, ok := r.rowsCond(src, k); ok && c != "" {
		return &c
	}
	loc := py.NewDict[string, string]()
	for n, l := range r.Locals(k).All() {
		loc.Set(n, l.title)
	}
	return r.Words(src, loc)
}

// setsOf – _sets_of: присваивания переменным процедуры (не реквизитам документа).
func (r *Reader) setsOf(p string) *py.Dict[string, []setAt] {
	if v, ok := r.sets[p]; ok {
		return v
	}
	sp := r.proc(p)
	sets := py.NewDict[string, []setAt]()
	for k := sp.a + 1; k < sp.b; k++ {
		m := reBAssign.Match(at(r.Code, k-1))
		if m == nil || r.Names.Has(m.Group(1)) || reKW.FullMatch(m.Group(1)) != nil {
			continue
		}
		st := statements(strings.Join(lines(r.Text, k-1, sp.b), "\n"))
		rhs := ""
		if len(st) > 0 && strings.Contains(st[0], "=") {
			_, after, _ := strings.Cut(st[0], "=")
			rhs = py.Strip(after)
		}
		key := py.Lower(m.Group(1))
		cur, _ := sets.Get(key)
		sets.Set(key, append(cur, setAt{k, m.Group(1), rhs}))
	}
	r.sets[p] = sets
	return sets
}

// opsOf – _ops_of: вызовы методов переменных процедуры оператором.
func (r *Reader) opsOf(p string) map[string][]opAt {
	if v, ok := r.ops[p]; ok {
		return v
	}
	sp := r.proc(p)
	out := map[string][]opAt{}
	for k := sp.a + 1; k < sp.b; k++ {
		m := reBMethod.Match(at(r.Code, k-1))
		if m == nil {
			continue
		}
		st := statements(strings.Join(lines(r.Text, k-1, min(sp.b, k+30)), "\n"))
		s := ""
		if len(st) > 0 {
			s = st[0]
		}
		key := py.Lower(m.Group(1))
		out[key] = append(out[key], opAt{k, py.Lower(m.Group(2)), args(s[strings.Index(s, "(")+1:])})
	}
	r.ops[p] = out
	return out
}

// assign – _assign: значение переменной процедуры в строке line, когда его прочесть.
func (r *Reader) assign(name string, line int) (setAt, bool) {
	p := r.ProcAt(line)
	if p == "" {
		return setAt{}, false
	}
	got, _ := r.setsOf(p).Get(py.Lower(name))
	if len(got) != 1 || got[0].line >= line {
		return setAt{}, false
	}
	return got[0], true
}

// Col – col: колонка табличной части словами – синоним, нет его – по имени.
func (r *Reader) Col(ts, c string) string {
	if got, ok := r.Cols[ts+"."+c]; ok {
		return "«" + got[0] + "»"
	}
	return "«" + source.Humanize(c) + "»"
}

func (r *Reader) word(expr string) *string {
	if v := r.value(expr); v != nil && *v != "" {
		return v
	}
	if nm := r.target(expr); nm != "" {
		t, _ := r.title(nm)
		return &t
	}
	return nil
}

type kv2 struct{ k, v string }

// filter – _filter: отбор строк структурой → [(колонка, значение словами)]; не прочесть – ok=false.
func (r *Reader) filter(expr string, line int) ([]kv2, bool) {
	e := py.Strip(expr)
	if m := reBStruct.FullMatch(e); m != nil {
		var as []string
		if g, ok := m.GroupOK(1); ok && py.Strip(g) != "" {
			as = args(g)
		}
		keys := []string{}
		if len(as) > 0 {
			var ok bool
			if keys, ok = litNames(as[0]); !ok {
				return nil, false
			}
		}
		if len(as)-1 > len(keys) {
			return nil, false
		}
		var vals []string
		for _, v := range as[min(1, len(as)):] {
			w := r.word(v)
			if w == nil {
				return nil, false
			}
			vals = append(vals, *w)
		}
		if len(as) > 0 {
			for i := 0; i < len(keys)-len(as)+1; i++ {
				vals = append(vals, "пусто")
			}
		}
		out := []kv2{}
		for i := 0; i < len(keys) && i < len(vals); i++ {
			out = append(out, kv2{keys[i], vals[i]})
		}
		return out, true
	}
	if reBWord.FullMatch(e) == nil {
		return nil, false
	}
	got, ok := r.assign(e, line)
	if !ok {
		return nil, false
	}
	base, ok := r.filter(got.rhs, got.line)
	if !ok {
		return nil, false
	}
	for _, op := range r.opsOf(r.ProcAt(line))[py.Lower(e)] {
		if !(got.line < op.line && op.line < line) {
			continue
		}
		if (op.meth != "вставить" && op.meth != "insert") || len(op.args) == 0 || reLit.FullMatch(op.args[0]) == nil {
			return nil, false
		}
		v := sp("пусто")
		if len(op.args) > 1 {
			v = r.word(op.args[1])
		}
		if v == nil {
			return nil, false
		}
		base = append(base, kv2{reLit.FullMatch(op.args[0]).Group(1), *v})
	}
	return base, true
}

// rows – строки табличной части: ts, отбор, свёртка, сортировка.
type tsRows struct {
	ts       string
	where    []kv2
	group    []string
	sums     []string
	hasGroup bool
	sort     []sortKey
	hasSort  bool
}

func (x tsRows) withWhere(w []kv2) *tsRows {
	x.where = w
	return &x
}

// rowsOf – _rows: выражение – строки табличной части документа; таблицу меняют иначе или не прочесть – nil.
func (r *Reader) rowsOf(expr string, line, depth int) *tsRows {
	e := py.Strip(expr)
	if depth > 5 {
		return nil
	}
	if nm := r.target(e); nm != "" {
		if r.name(nm).Kind == "tabular" {
			return &tsRows{ts: nm, where: []kv2{}}
		}
		return nil
	}
	if m := reBRowsCall.FullMatch(e); m != nil {
		base := r.rowsOf(m.Group(1), line, depth+1)
		if base == nil {
			return nil
		}
		as := args(m.Group(3))
		first := ""
		if len(as) > 0 {
			first = as[0]
		}
		if l := py.Lower(m.Group(2)); l == "найтистроки" || l == "findrows" {
			w, ok := r.filter(first, line)
			if !ok {
				return nil
			}
			return base.withWhere(append(slices.Clone(base.where), w...))
		}
		if first == "" {
			return base.withWhere(base.where)
		}
		if sub := r.rowsOf(first, line, depth+1); sub != nil && sub.ts == base.ts {
			return base.withWhere(sub.where)
		}
		w, ok := r.filter(first, line)
		if !ok {
			return nil
		}
		return base.withWhere(append(slices.Clone(base.where), w...))
	}
	if reBWord.FullMatch(e) == nil {
		return nil
	}
	got, ok := r.assign(e, line)
	if !ok {
		return nil
	}
	base := r.rowsOf(got.rhs, got.line, depth+1)
	if base == nil {
		return nil
	}
	p := r.ProcAt(line)
	for _, op := range r.opsOf(p)[py.Lower(e)] {
		if !(got.line < op.line && op.line < line) {
			continue
		}
		switch op.meth {
		case "свернуть", "groupby":
			a0, a1 := "", ""
			if len(op.args) > 0 {
				a0 = op.args[0]
			}
			if len(op.args) > 1 {
				a1 = op.args[1]
			}
			g, gok := litNames(a0)
			s, sok := litNames(a1)
			if !gok || len(g) == 0 || !sok {
				return nil
			}
			b := *base
			b.group, b.sums, b.hasGroup = g, s, true
			base = &b
		case "сортировать", "sort":
			a0 := ""
			if len(op.args) > 0 {
				a0 = op.args[0]
			}
			srt, ok := order(a0)
			if !ok || len(srt) == 0 {
				return nil
			}
			b := *base
			b.sort, b.hasSort = srt, true
			base = &b
		case "найти", "find", "найтистроки", "findrows", "количество", "count", "итог", "total", "выгрузитьколонку",
			"unloadcolumn":
		default:
			return nil
		}
	}
	// строки таблицы меняют в цикле – что в ней, не прочесть
	body := strings.Join(lines(r.Code, got.line, line-1), "\n")
	loop := pyre.Cached(`(?i)(?:Для\s+Каждого|For\s+Each)\s+([\wЁё]+)\s+(?:Из|In)\s+`+pyre.Escape(e)+`\b`, 0)
	for _, v := range loop.FindAll(body) {
		if pyre.Cached(`(?im)^\s*`+pyre.Escape(v)+`\.[\wЁё]+\s*=(?!=)`, 0).Search(body) != nil {
			return nil
		}
	}
	return base
}

// row – одна строка таблицы: строки с отбором, find – колонка поиска, first – первая строка.
type tsRow struct {
	rows  *tsRows
	find  string
	first bool
}

// rowOf – _row: выражение – одна строка таблицы; не прочесть – nil.
func (r *Reader) rowOf(expr string, line, depth int) *tsRow {
	e := py.Strip(expr)
	if depth > 5 {
		return nil
	}
	if m := reBFind.FullMatch(e); m != nil {
		rs := r.rowsOf(m.Group(1), line, depth+1)
		as := args(m.Group(2))
		var c []string
		cok := false
		if len(as) > 1 {
			c, cok = litNames(as[1])
		}
		var v *string
		if len(as) > 0 {
			v = r.word(as[0])
		}
		if rs == nil || !cok || len(c) != 1 || v == nil {
			return nil
		}
		return &tsRow{rows: rs.withWhere(append(slices.Clone(rs.where), kv2{c[0], *v})), find: c[0]}
	}
	if m := reBFirst.FullMatch(e); m != nil {
		if rs := r.rowsOf(m.Group(1), line, depth+1); rs != nil {
			return &tsRow{rows: rs, first: true}
		}
		return nil
	}
	if reBWord.FullMatch(e) == nil {
		return nil
	}
	got, ok := r.assign(e, line)
	if !ok {
		return nil
	}
	return r.rowOf(got.rhs, got.line, depth+1)
}

// rowsTail – _rows_tail: строки словами после «строк» / «по строкам».
func (r *Reader) rowsTail(rs *tsRows) string {
	var w []string
	for _, cv := range rs.where {
		if cv.v == "да" || cv.v == "нет" || cv.v == "пусто" {
			w = append(w, r.Col(rs.ts, cv.k)+" – "+cv.v)
		} else {
			w = append(w, r.Col(rs.ts, cv.k)+" = "+cv.v)
		}
	}
	t, _ := r.title(rs.ts)
	if len(w) > 0 {
		t += ", где " + strings.Join(w, " и ")
	}
	return t
}

// rowsCond – _rows_cond: условие о строках словами; другое – ok=false.
func (r *Reader) rowsCond(src string, line int) (string, bool) {
	t := py.Strip(reBRowsHead.Sub("", src, 0))
	if m := reBNoRow.FullMatch(t); m != nil {
		rw := r.rowOf(m.Group(2), line, 0)
		if rw == nil || rw.find == "" {
			return "", false
		}
		g1, _ := m.GroupOK(1)
		have := (m.Group(3) == "<>") != (g1 != "")
		w := "нет строк"
		if have {
			w = "есть строки"
		}
		return w + " " + r.rowsTail(rw.rows), true
	}
	if m := reBCount.FullMatch(t); m != nil {
		var have, known bool
		switch [2]string{m.Group(2), m.Group(3)} {
		case [2]string{">", "0"}, [2]string{"<>", "0"}, [2]string{">=", "1"}:
			have, known = true, true
		case [2]string{"=", "0"}:
			have, known = false, true
		}
		if known {
			if rs := r.rowsOf(m.Group(1), line, 0); rs != nil {
				w := "нет строк"
				if have {
					w = "есть строки"
				}
				return w + " " + r.rowsTail(rs), true
			}
		}
	}
	return "", false
}

func lowAll(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = py.Lower(x)
	}
	return out
}

// calc – _calc: значение из строк табличной части словами → (текст, id узла табличной части); не прочесть – ok=false.
func (r *Reader) calc(expr string, line int) (string, string, bool) {
	ts := terms(py.Strip(expr))
	if len(ts) == 0 {
		return "", "", false
	}
	type rc struct{ r, c string }
	var got []rc
	for _, t := range ts {
		m := reBTermCol.FullMatch(t)
		if m == nil {
			return "", "", false
		}
		got = append(got, rc{py.Strip(m.Group(1)), m.Group(2)})
	}
	set := map[string]bool{}
	for _, g := range got {
		set[py.Lower(g.r)] = true
	}
	if len(set) != 1 {
		return "", "", false
	}
	rw := r.rowOf(got[0].r, line, 0)
	if rw == nil {
		return "", "", false
	}
	rs := rw.rows
	var cs []string
	for _, g := range got {
		cs = append(cs, g.c)
	}
	tail := r.rowsTail(rs)
	var parts []string
	for _, c := range cs {
		parts = append(parts, r.Col(rs.ts, c))
	}
	names := strings.Join(parts, " + ")
	node := r.name(rs.ts).ID
	if rw.find != "" && slices.Equal(lowAll(rs.group), []string{py.Lower(rw.find)}) {
		all := true
		sums := lowAll(rs.sums)
		for _, c := range cs {
			if !slices.Contains(sums, py.Lower(c)) {
				all = false
				break
			}
		}
		if all {
			return "итог " + names + " по строкам " + tail, node, true
		}
	}
	if srt := rs.sort; rw.first && len(srt) > 0 && len(cs) == 1 && py.Lower(srt[0].col) == py.Lower(cs[0]) &&
		len(rs.group) == 0 {
		w := "наименьшая"
		if srt[0].desc {
			w = "наибольшая"
		}
		return w + " " + names + " среди строк " + tail, node, true
	}
	return names + " первой строки " + tail, node, true
}

func upperFirst(t string) string { return py.Upper(py.Slice(t, 0, 1)) + py.Slice(t, 1, py.Len(t)) }

// Locals – locals: переменные процедуры, значение которых в строке line прочесть → имя → (название, выражение).
func (r *Reader) Locals(line int) *py.Dict[string, local] {
	out := py.NewDict[string, local]()
	p := r.ProcAt(line)
	if p == "" {
		return out
	}
	for k, v := range r.rowsOfProc(p).All() {
		out.Set(k, v)
	}
	for _, got := range r.setsOf(p).Values() {
		if len(got) != 1 || got[0].line >= line {
			continue
		}
		k, nm, rhs := got[0].line, got[0].name, got[0].rhs
		if r.rowOf(rhs, k, 0) != nil || r.rowsOf(rhs, k, 0) != nil {
			continue
		}
		f := reBCall.Match(rhs)
		// вызов – всё выражение: его скобка закрывается в конце («Ф(А) + Г(Б)» – не читаем)
		if f == nil || closeAt(rhs, f.End(0)) != len(rhs)-1 {
			continue
		}
		if fo := reBFO.FullMatch(rhs); fo != nil { // значение функциональной опции – опцией, как в условии
			o := fo.Group(1)
			t := source.Humanize(o)
			if n, ok := r.Names.Get(o); ok {
				t = n.Title
			}
			out.Set(nm, local{"опция «" + t + "»", rhs})
			continue
		}
		lit := false
		for _, path := range reBQuoted.FindAll(rhs) {
			for _, x := range strings.Split(path, ".") {
				if py.Len(x) > 3 && strings.Contains(py.Lower(nm), py.Lower(x)) {
					lit = true
				}
			}
		}
		t := source.Humanize(f.Group(1))
		if lit {
			t = source.Humanize(nm)
		}
		var owner []string
		if lit {
			for _, x := range args(rhs[f.End(0):]) {
				if o := r.target(x); o != "" && r.name(o).Kind == "attribute" {
					owner = append(owner, o)
				}
			}
		}
		t = upperFirst(t)
		if len(owner) == 1 {
			t += " в «" + r.name(owner[0]).Title + "»"
		}
		out.Set(nm, local{t, rhs})
	}
	return out
}

type wayItem struct {
	cond *string
	rhs  string
	ln   int
}

// Defs – defs: переменные процедуры, которые раньше строки line присвоили несколько раз – значение по умолчанию и
// уточнение под условием: имя → (название, ways).
func (r *Reader) Defs(line int) *py.Dict[string, def] {
	out := py.NewDict[string, def]()
	p := r.ProcAt(line)
	if p == "" {
		return out
	}
	var many [][]setAt
	for _, v := range r.setsOf(p).Values() {
		if len(v) > 1 && v[len(v)-1].line < line {
			many = append(many, v)
		}
	}
	if len(many) == 0 {
		return out
	}
	if _, ok := r.walks[p]; !ok {
		sp := r.proc(p)
		w := map[int]*string{}
		for _, x := range r.walk(sp.a+1, sp.b-1) {
			w[x.ln] = x.cond
		}
		r.walks[p] = w
	}
	atl := r.walks[p]
	a := r.proc(p).a
	for _, got := range many {
		var items []wayItem
		ok := true
		for _, g := range got {
			loops := strings.Join(lines(r.Code, a, g.line-1), "\n")
			c, has := atl[g.line]
			if !has || c != nil && *c == "" || r.partial[g.line] ||
				len(reBLoopOpen.FindAll(loops)) != len(reBLoopClose.FindAll(loops)) {
				ok = false
				break
			}
			items = append(items, wayItem{c, g.rhs, g.line})
		}
		if !ok {
			items = nil
		}
		// последнее присваивание без условия перекрывает прежние
		last := -1
		for i, it := range items {
			if it.cond == nil {
				last = i
			}
		}
		if last < 0 || len(items)-last < 2 {
			continue
		}
		var ways []any
		for _, it := range append(slices.Clone(items[last+1:]), items[last]) {
			how, frm := r.how(it.rhs, it.ln, "", true)
			way := newD()
			if how != nil && *how != "" {
				way.Set("how", *how)
			} else {
				way.Set("code", bCode(it.rhs))
			}
			if it.cond != nil && *it.cond != "" {
				way.Set("if", *it.cond)
			} else {
				way.Set("else", true)
			}
			if len(frm) > 0 {
				way.Set("from", strs(frm))
			}
			ways = append(ways, way)
		}
		nm := got[0].name
		out.Set(nm, def{upperFirst(source.Humanize(nm)), ways})
	}
	return out
}

// rowsOfProc – _rows_of: колонки строк табличных частей в процедуре: «Строка.Колонка» → (название, табличная часть).
func (r *Reader) rowsOfProc(p string) *py.Dict[string, local] {
	sp := r.proc(p)
	code := strings.Join(lines(r.Code, sp.a, sp.b-1), "\n")
	own := `(?:Объект\.|ЭтотОбъект\.|ThisObject\.)?`
	bound := py.NewDict[string, map[string]bool]()
	add := func(v, ts string) {
		s, ok := bound.Get(v)
		if !ok {
			s = map[string]bool{}
			bound.Set(v, s)
		}
		s[ts] = true
	}
	for _, m := range pyre.Cached(`(?i)(?:Для\s+Каждого|For\s+Each)\s+([\wЁё]+)\s+(?:Из|In)\s+`+own+`([\wЁё]+)\s+(?:Цикл|Do)\b`, 0).FindIter(code) {
		add(m.Group(1), m.Group(2))
	}
	for _, m := range pyre.Cached(`(?m)^\s*([\wЁё]+)\s*=\s*`+own+`([\wЁё]+)\s*\[`, 0).FindIter(code) {
		add(m.Group(1), m.Group(2))
	}
	out := py.NewDict[string, local]()
	for v, tss := range bound.All() {
		if len(tss) != 1 {
			continue
		}
		var ts string
		for k := range tss {
			ts = k
		}
		if n, ok := r.Names.Get(ts); !ok || n.Kind != "tabular" {
			continue
		}
		seen := map[string]bool{}
		for _, c := range pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(v)+`\.([\wЁё]+)`, 0).FindAll(code) {
			if seen[c] {
				continue
			}
			seen[c] = true
			col := r.Col(ts, c)
			pre := ""
			if r.Form {
				pre = "Объект."
			}
			out.Set(v+"."+c, local{r.name(ts).Title + "." + py.Slice(col, 1, py.Len(col)-1), pre + ts})
		}
	}
	return out
}

// LocalReads – local_reads: реквизиты документа, из которых заполнены переменные names процедуры в строке line.
func (r *Reader) LocalReads(line int, names []string) []string {
	loc := r.Locals(line)
	var out []string
	seen := map[string]bool{}
	for _, nm := range names {
		l, ok := loc.Get(nm)
		if !ok {
			continue
		}
		var found []string
		if fo := reBFO.FullMatch(l.expr); fo != nil {
			found = []string{fo.Group(1)}
		} else {
			found = r.attrsIn(l.expr)
		}
		for _, x := range found {
			if n, ok := r.Names.Get(x); ok && n.ID != "" && !seen[n.ID] {
				seen[n.ID] = true
				out = append(out, n.ID)
			}
		}
	}
	return out
}

// attrsIn – _attrs_in: реквизиты, табличные части и опции документа в тексте кода – по порядку.
func (r *Reader) attrsIn(text string) []string {
	t := reBStrLit.Sub("", text, 0)
	t = reBEnumLit.Sub("", t, 0)
	var ms []*pyre.Match
	if r.Form {
		ms = reBFormObj.FindIter(t)
	} else {
		t = reBThisObj.Sub("", t, 0)
		ms = reBName.FindIter(t)
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range ms {
		if nm := m.Group(1); r.Names.Has(nm) && !seen[nm] {
			seen[nm] = true
			out = append(out, nm)
		}
	}
	return out
}

// target – _target: левая часть присваивания или владелец метода – реквизит документа (имя) или "".
func (r *Reader) target(nameExpr string) string {
	own := `(?:ЭтотОбъект\.|ThisObject\.)?`
	if r.Form {
		own = `Объект\.`
	}
	m := pyre.Cached(own+`([\wЁё]+)`, 0).FullMatch(py.Strip(nameExpr))
	if m != nil && r.Names.Has(m.Group(1)) {
		return m.Group(1)
	}
	return ""
}

// fill – _fill: заполнение реквизита словами → текст, id узла реквизита, id узлов, из которых значение, чем.
func (r *Reader) fill(nm, expr string, ln int) (string, string, []string, *string) {
	t, node := r.title(nm)
	how, frm := r.how(expr, ln, nm, false)
	if how != nil && *how == "пусто" {
		return "Очищает " + t, node, frm, how
	}
	if how != nil && strings.HasPrefix(*how, "значение ") {
		return "Заполняет " + t + " " + strings.Replace(*how, "значение ", "значением ", 1), node, frm,
			sp(strings.TrimPrefix(*how, "значение "))
	}
	if how != nil && *how != "" {
		return "Заполняет " + t + ": " + *how, node, frm, how
	}
	var srcs []string
	for _, x := range r.attrsIn(expr) {
		if x != nm {
			s, _ := r.title(x)
			srcs = append(srcs, s)
		}
	}
	text := "Заполняет " + t
	if len(srcs) > 0 {
		text += " из " + strings.Join(srcs, ", ")
	}
	return text, node, frm, nil
}

// FillHow – fill_how: чем заполняют реквизит nm выражением expr (строка ln) – словами, как у хода «Заполняет»; не
// прочесть – nil.
func (r *Reader) FillHow(nm, expr string, ln int) *string {
	_, _, _, how := r.fill(nm, expr, ln)
	return how
}

// how – _how: чем заполняют – словами (nil – не прочесть) и id узлов, из которых значение.
func (r *Reader) how(expr string, ln int, skip string, lits bool) (*string, []string) {
	if ln != 0 {
		if l, ok := r.Locals(ln).Get(py.Strip(expr)); ok {
			expr = l.expr
		}
	}
	if v := r.value(expr); v != nil && *v != "" {
		return v, []string{}
	}
	e := py.Strip(expr)
	if per := rePeriod.FullMatch(e); per != nil && closeAt(e, strings.Index(e, "(")+1) == len(e)-1 {
		edge := periodEdge[strings.TrimSuffix(py.Lower(per.Group(1)), "of")]
		unit := periodUnit[py.Lower(per.Group(2))]
		arg := py.Strip(per.Group(3))
		if v := r.value(arg); v != nil && *v == "текущая дата" {
			return sp(edge + " " + unit[1] + " " + unit[0]), []string{}
		}
		if src := r.target(arg); src != "" {
			t, node := r.title(src)
			frm := []string{}
			if node != "" {
				frm = []string{node}
			}
			return sp(edge + " " + unit[0] + " " + t), frm
		}
	}
	// «Макс(А, Б)» / «Мин(А, Б)» – наибольшее / наименьшее из значений словами; «?(Условие, А, Б)» – А или Б
	if mm := reMinMax.Match(e); mm != nil && closeAt(e, mm.End(0)) == len(e)-1 {
		parts := args(e[mm.End(0):])
		fn, isFn := mm.GroupOK(1)
		var words, frm []string
		todo := parts
		if !isFn {
			todo = parts[1:]
		}
		for _, a := range todo {
			w, f := r.how(a, ln, skip, lits)
			if w == nil || *w == "" {
				words = nil
				break
			}
			words = append(words, strings.TrimPrefix(*w, "значение "))
			for _, x := range f {
				if !slices.Contains(frm, x) {
					frm = append(frm, x)
				}
			}
		}
		if frm == nil {
			frm = []string{}
		}
		if len(words) > 0 && !isFn && len(parts) == 3 {
			return sp(strings.Join(words, " или ")), frm
		}
		if len(words) > 0 && isFn {
			big := py.Lower(fn) == "макс" || py.Lower(fn) == "max"
			w := "наименьшее"
			if big {
				w = "наибольшее"
			}
			return sp(w + " из: " + strings.Join(words, ", ")), frm
		}
	}
	if src := r.target(e); src != "" {
		t, node := r.title(src)
		var frm []string
		if node != "" {
			frm = []string{node}
		}
		return sp("значение " + t), frm
	}
	if ln != 0 {
		if text, node, ok := r.calc(e, ln); ok {
			var frm []string
			if node != "" {
				frm = []string{node}
			}
			return &text, frm
		}
	}
	var found []string
	for _, x := range r.attrsIn(e) {
		if x != skip {
			found = append(found, x)
		}
	}
	var srcs, frm []string
	for _, x := range found {
		srcs = append(srcs, r.source(x))
	}
	for _, x := range found {
		if _, id := r.title(x); id != "" {
			frm = append(frm, id)
		}
	}
	m := reBCall.Match(e)
	var as []string
	if m != nil && closeAt(e, m.End(0)) == len(e)-1 {
		as = args(e[m.End(0):])
	}
	owner := ""
	if len(as) == 2 {
		owner = r.target(as[0])
	}
	var path *pyre.Match
	if owner != "" {
		path = reBPath.FullMatch(py.Strip(as[1]))
	}
	if path != nil && r.name(owner).Kind == "attribute" {
		t, node := r.title(owner)
		ps := strings.Split(path.Group(1), ".")
		var words []string
		for i := len(ps) - 1; i >= 0; i-- {
			words = append(words, "«"+source.Humanize(ps[i])+"»")
		}
		var nodes []string
		if node != "" {
			nodes = []string{node}
		}
		return sp(strings.Join(append(words, t), " в ")), nodes
	}
	how := ""
	if m != nil {
		how = source.Humanize(m.Group(1))
	}
	if rs := []rune(how); len(rs) > 1 && isLowerRune(rs[1]) {
		how = py.Lower(string(rs[0])) + string(rs[1:])
	}
	if how == "" {
		return nil, frm
	}
	if lits && m != nil {
		var ns []string
		for _, x := range reBQuoted.FindAll(e) {
			p := strings.Split(x, ".")
			ns = append(ns, "«"+source.Humanize(p[len(p)-1])+"»")
		}
		if len(ns) > 0 {
			how += " " + strings.Join(ns, ", ")
		}
	}
	if len(srcs) > 0 {
		how += " от " + strings.Join(srcs, ", ")
	}
	return &how, frm
}

// bCode – _code: выражение 1С одной строкой – «чем» кодом, когда словами не прочесть (страница показывает его по
// щелчку).
func bCode(expr string) string {
	return py.Strip(strings.TrimRight(py.Strip(reBSpaces.Sub(" ", expr, 0)), ";"))
}

// source – _source: из чего вычисляют («... от ...») – название и тип-ссылка: иначе не понять, что это («от
// «Ответственный»» → «от «Ответственный» (справочник «Пользователи»)»); у даты, числа, строки – только название.
func (r *Reader) source(nm string) string {
	t, _ := r.title(nm)
	if ty := r.Types[reBTitleObj.Sub("", nm, 0)]; ty != "" {
		return t + " (" + ty + ")"
	}
	return t
}

// title – _title: поле «Реквизит» или «ТЧ.Колонка» → название словами и id узла ("" – нет).
func (r *Reader) title(nm string) (string, string) {
	nm = reBTitleObj.Sub("", nm, 0)
	if ts, col, ok := strings.Cut(nm, "."); ok {
		t := source.Humanize(ts)
		if n, ok := r.Names.Get(ts); ok {
			t = n.Title
		}
		return "«" + source.Humanize(col) + "» в «" + t + "»", ""
	}
	if n, ok := r.Names.Get(nm); ok {
		return "«" + n.Title + "»", n.ID
	}
	return "«" + source.Humanize(nm) + "»", ""
}

// value – _value: присвоенное значение словами, когда его можно прочесть; иначе nil.
func (r *Reader) value(expr string) *string {
	e := py.Strip(expr)
	if m := reBValEnum.FullMatch(e); m != nil {
		return sp("«" + EnumValue(r.ET, m.Group(1), m.Group(2)) + "»")
	}
	if reBTrue.FullMatch(e) != nil {
		return sp("да")
	}
	if reBFalse.FullMatch(e) != nil {
		return sp("нет")
	}
	if reBEmpty.FullMatch(e) != nil || reBEmptyDate.FullMatch(e) != nil {
		return sp("пусто") // пустая ссылка, строка, дата (Дата(1,1,1) – пустая дата платформы)
	}
	if m := reLit.FullMatch(e); m != nil {
		return sp("«" + m.Group(1) + "»")
	}
	if reBNum.FullMatch(e) != nil {
		return sp(e)
	}
	if reBNow.FullMatch(e) != nil {
		return sp("текущая дата")
	}
	return nil
}

func joinConds(ctx []*string) string {
	var parts []string
	for _, c := range ctx {
		if c != nil && *c != "" {
			parts = append(parts, *c)
		}
	}
	return strings.Join(parts, " и ")
}

// walk – _walk: операторы строк a..b без заголовков условий и циклов: условие над оператором словами (все уровни через
// «и», "" – не прочесть, nil – без условия), оператор, номер строки.
func (r *Reader) walk(a, b int) []walkItem {
	if a > b {
		return nil
	}
	var out []walkItem
	var stack []*string
	before, after := map[int][]*string{}, map[int][]*string{}
	for k := a; k <= b; k++ {
		before[k] = slices.Clone(stack)
		for _, m := range reKW.FindIter(at(r.Code, k-1)) {
			switch w := kwWord(m); {
			case w == "если":
				stack = append(stack, r.condAt(k))
			case w == "иначеесли":
				c := r.condAt(k)
				if len(stack) > 0 {
					stack[len(stack)-1] = c
				} else { // ветка – цепочка «ИначеЕсли» развилки: её условия
					stack = append(stack, c)
				}
			case w == "иначе" && len(stack) > 0:
				stack[len(stack)-1] = Negate(stack[len(stack)-1])
			case w == "конецесли" && len(stack) > 0:
				stack = stack[:len(stack)-1]
			}
		}
		after[k] = slices.Clone(stack)
	}
	// операторы с номером первой строки: строки копятся до «;» или пустой строки кода
	type chunk struct {
		start int
		text  string
	}
	var chunks []chunk
	var cur []string
	start := a
	for k := a; k <= b; k++ {
		if len(cur) == 0 {
			start = k
		}
		cur = append(cur, at(r.Text, k-1))
		if c := at(r.Code, k-1); strings.Contains(c, ";") || py.Strip(c) == "" {
			chunks = append(chunks, chunk{start, strings.Join(cur, "\n")})
			cur = nil
		}
	}
	if len(cur) > 0 {
		chunks = append(chunks, chunk{start, strings.Join(cur, "\n")})
	}
	for _, ch := range chunks {
		for _, st := range statements(ch.text) {
			s := py.Strip(st)
			for {
				m := reBHead.Match(s)
				if m == nil || py.Strip(m.Group(0)) == "" {
					break
				}
				s = py.Strip(s[m.End(0):])
			}
			if s == "" {
				continue
			}
			// условие над оператором: стек на строке, где он начинается (после заголовков в той же строке)
			atl := ch.start + strings.Count(st[:strings.Index(st, s)], "\n")
			head := a <= atl && atl <= b && reKW.Search(at(r.Code, atl-1)) != nil
			ctx := before[atl]
			if head {
				ctx = after[atl]
			}
			if len(ctx) > 0 && slices.Contains(ctx, nil) {
				r.partial[atl] = true
			}
			var cond *string
			if len(ctx) > 0 {
				cond = sp(joinConds(ctx))
			}
			out = append(out, walkItem{cond, s, atl})
		}
	}
	return out
}

func effectKey(e D) string {
	text := pyStr(must(e, "text"))
	key := reBEffectKey.Split(text, 0)[0]
	kind := pyStr(must(e, "kind"))
	if kind == "fill" {
		if n := jget(e, "node"); truthy(n) {
			return kind + "\x00" + pyStr(n)
		}
		return kind + "\x00" + key
	}
	return kind + "\x00" + text
}

// Effects – effects: ходы строк a..b: [{kind, text, node?, from?, how?, under?, if?, via?, lines, ways?}].
func (r *Reader) Effects(a, b, depth int, seen map[string]bool, deep int) []any {
	if seen == nil {
		seen = map[string]bool{}
	}
	var out []D
	texts := map[string]string{}
	for _, w := range r.walk(a, b) {
		out = append(out, r.statement(w.s, w.cond, texts, depth, seen, deep, w.ln)...)
	}
	// один ход – один раз: заполнение одного реквизита в разных местах ветки – чем, если везде одно; под условием –
	// если так везде
	uniq := py.NewDict[string, D]()
	allOf := map[string][]D{}
	for _, e := range out {
		k := effectKey(e)
		allOf[k] = append(allOf[k], e)
		u, ok := uniq.Get(k)
		if !ok {
			uniq.Set(k, e.Copy())
			continue
		}
		if pyStr(must(u, "text")) != pyStr(must(e, "text")) {
			u.Set("text", reBClears.Sub("Заполняет ", reBEffectKey.Split(pyStr(must(u, "text")), 0)[0], 0))
			u.Delete("how")
			u.Delete("code")
		}
		if !truthy(jget(e, "under")) {
			u.Delete("under")
			u.Delete("if")
		} else if jtextOf(jget(u, "if")) != jtextOf(jget(e, "if")) {
			u.Delete("if")
		}
	}
	for k, u := range uniq.All() {
		ws := allOf[k]
		hows := map[string]bool{}
		for _, w := range ws {
			hows[jtextOf(jget(w, "how"))] = true
		}
		if !isStr(jget(u, "kind"), "fill") || len(hows) < 2 {
			continue
		}
		var ways []D
		for _, w := range ws {
			way := newD()
			if h := jget(w, "how"); truthy(h) {
				way.Set("how", h)
			} else if c := jget(w, "code"); truthy(c) {
				way.Set("code", c)
			}
			if c := jget(w, "if"); truthy(c) {
				way.Set("if", c)
			}
			if f := jget(w, "from"); truthy(f) {
				way.Set("from", f)
			}
			dup := false
			for _, x := range ways {
				if jtextOf(x) == jtextOf(way) {
					dup = true
					break
				}
			}
			if !dup {
				ways = append(ways, way)
			}
		}
		for i := 1; i < len(ways); i++ {
			way := ways[i]
			var prev *string
			if p, ok := jget(ways[i-1], "if").(string); ok {
				prev = &p
			}
			if c := jget(way, "if"); truthy(c) {
				if n := Negate(prev); n != nil && isStr(c, *n) {
					way.Delete("if")
					way.Set("else", true)
				}
			}
		}
		u.Set("ways", dList(ways))
		var frm []any
		seenF := map[string]bool{}
		for _, w := range ws {
			for _, x := range jlist(orList(jget(w, "from"))) {
				if k := jtextOf(x); !seenF[k] {
					seenF[k] = true
					frm = append(frm, x)
				}
			}
		}
		if len(frm) > 0 {
			u.Set("from", frm)
		}
	}
	return dList(uniq.Values())
}

func jtextOf(v any) string { return string(canon.Append(nil, ToObj(v))) }

// isLowerRune – str.islower() одного символа: свойство Lowercase Unicode.
func isLowerRune(r rune) bool { return unicode.IsLower(r) || unicode.Is(unicode.Other_Lowercase, r) }

// statement – _statement: ходы оператора s в строке ln; cond – условие над ним словами ("" – не прочесть, nil – без
// условия).
func (r *Reader) statement(s string, cond *string, texts map[string]string, depth int, seen map[string]bool, deep,
	ln int) []D {
	var out []D
	add := func(kind, text, node string, frm []string, how *string, code ...string) {
		e := newD("kind", kind, "text", text)
		if node != "" {
			e.Set("node", node)
		}
		if len(frm) > 0 {
			e.Set("from", strs(frm))
		}
		if how != nil && *how != "" {
			e.Set("how", *how)
		} else if len(code) > 0 && code[0] != "" {
			e.Set("code", code[0])
		}
		if cond != nil {
			e.Set("under", true)
		}
		if cond != nil && *cond != "" {
			e.Set("if", *cond)
		}
		e.Set("lines", []any{int64(ln)})
		out = append(out, e)
	}
	stop := "запись"
	if r.Run == "post" {
		stop = "проведение"
	}
	// переменная = НСтр("ru = '...'") – текст будущего сообщения; переменная = СтрШаблон(шаблон, ...) – текст шаблона
	if m := reBSetText.Match(s); m != nil && reNStr.Search(m.Group(2)) != nil {
		texts[py.Lower(m.Group(1))] = str1c(reNStr.Search(m.Group(2)).Group(1))
	} else if m != nil {
		if tpl := reBTpl.Match(py.Strip(m.Group(2))); tpl != nil {
			if t, ok := texts[py.Lower(tpl.Group(1))]; ok {
				texts[py.Lower(m.Group(1))] = t
			}
		}
	}
	for _, m := range reBUncheck.FindIter(s) {
		t, node := r.title(m.Group(2))
		add("uncheck", t+" не проверяется на заполненность", node, nil, nil)
	}
	for _, m := range reBCheck.FindIter(s) {
		t, node := r.title(m.Group(1))
		add("check", t+" проверяется на заполненность", node, nil, nil)
	}
	if reBRefuse.Search(s) != nil {
		add("refuse", "Отменяет "+stop, "", nil, nil)
	}
	if m := reBMessage.Search(s); m != nil {
		as := args(s[m.End(0):])
		var text *string
		if len(as) > 0 && reNStr.Search(as[0]) != nil {
			text = sp(str1c(reNStr.Search(as[0]).Group(1)))
		} else if t, ok := texts[py.Lower(as[0])]; len(as) > 0 && ok {
			text = &t
		} else if len(as) > 0 && reLit.FullMatch(as[0]) != nil {
			text = sp(str1c(reLit.FullMatch(as[0]).Group(1)))
		}
		ftitle, fnode := "", ""
		if len(as) > 2 && reLit.FullMatch(as[2]) != nil {
			ftitle, fnode = r.title(reLit.FullMatch(as[2]).Group(1))
		}
		msg := "Сообщение пользователю"
		if text != nil && *text != "" {
			msg = "Сообщение «" + *text + "»"
		}
		if ftitle != "" {
			msg += " у поля " + ftitle
		}
		add("message", msg, fnode, nil, nil)
		for _, x := range as[min(1, len(as)):] {
			if reBCancel.FullMatch(x) != nil {
				add("refuse", "Отменяет "+stop, "", nil, nil)
				break
			}
		}
	}
	// выход из процедуры – остальное в ней не выполняется
	if reBReturn.Match(s) != nil {
		if p := r.ProcAt(ln); p != "" {
			add("return", "Выходит из «"+source.Humanize(r.ProcTitle(p))+"»", "", nil, nil)
		} else {
			add("return", "Выходит из процедуры", "", nil, nil)
		}
	}
	if m := reBRaise.Match(s); m != nil {
		arg := strings.TrimRight(py.Strip(m.Group(1)), ";")
		text := ""
		if n := reNStr.Search(arg); n != nil {
			text = str1c(n.Group(1))
		} else if t := texts[py.Lower(arg)]; t != "" {
			text = t
		} else if l := reLit.FullMatch(arg); l != nil {
			text = str1c(l.Group(1))
		}
		msg := "Прерывает " + stop + " ошибкой"
		if text != "" {
			msg += " «" + text + "»"
		}
		add("raise", msg, "", nil, nil)
	}
	if m := reBFill.Match(s); m != nil {
		if nm := r.target(m.Group(1)); nm != "" && r.name(nm).Kind == "attribute" {
			text, node, frm, how := r.fill(nm, m.Group(2), ln)
			add("fill", text, node, frm, how, bCode(m.Group(2)))
		}
	}
	if m := reBRowsOp.Match(s); m != nil {
		if nm := r.target(m.Group(1)); nm != "" && r.name(nm).Kind == "tabular" {
			t, node := r.title(nm)
			what := map[string]string{"очистить": "очищает строки", "clear": "очищает строки",
				"добавить": "добавляет строку", "add": "добавляет строку", "загрузить": "загружает строки",
				"load": "загружает строки"}[py.Lower(m.Group(2))]
			if what == "" {
				what = "удаляет строку"
			}
			add("rows", t+": "+what, node, nil, nil)
		}
	}
	// метод объекта платформы
	if reBNumber.Match(s) != nil {
		add("number", "Присваивает документу новый номер", "", nil, nil)
		return out
	}
	// процедура того же модуля – её ходы
	if m := reBLocalCall.Match(s); m != nil && depth < deep && r.Procs.Has(py.Lower(m.Group(1))) &&
		!seen[py.Lower(m.Group(1))] {
		p := r.proc(py.Lower(m.Group(1)))
		sub := map[string]bool{py.Lower(m.Group(1)): true}
		for k := range seen {
			sub[k] = true
		}
		for _, x := range r.Effects(p.a+1, p.b-1, depth+1, sub, deep) {
			e := x.(D)
			// условие вызова – и над ходами процедуры, если своего у хода нет
			var parts []string
			if cond != nil && *cond != "" {
				parts = append(parts, *cond)
			}
			if c, ok := jget(e, "if").(string); ok && c != "" {
				parts = append(parts, c)
			}
			both := strings.Join(parts, " и ")
			n := e.Copy()
			via := jget(e, "via")
			if !truthy(via) {
				via = m.Group(1)
			}
			n.Set("via", via)
			if cond != nil {
				n.Set("under", true)
			}
			if both != "" {
				n.Set("if", both)
			}
			n.Set("lines", append([]any{int64(ln)}, jlist(must(e, "lines"))...))
			out = append(out, n)
		}
	}
	return out
}

// Body – body: строки тела процедуры модуля; нет – ok=false.
func (r *Reader) Body(p string) (int, int, bool) {
	if s, ok := r.Procs.Get(py.Lower(p)); ok {
		return s.a + 1, s.b - 1, true
	}
	return 0, 0, false
}

// Calls – calls: процедуры модуля, которые процедура вызывает прямо или через другие – имена в нижнем регистре, с ней.
func (r *Reader) Calls(p string) map[string]bool {
	if v, ok := r.calls[py.Lower(p)]; ok {
		return v
	}
	out := map[string]bool{}
	todo := []string{py.Lower(p)}
	for len(todo) > 0 {
		q := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if out[q] || !r.Procs.Has(q) {
			continue
		}
		out[q] = true
		a, b, _ := r.Body(q)
		for _, m := range reBAnyCall.FindIter(strings.Join(lines(r.Code, a-1, b), "\n")) {
			if l := py.Lower(m.Group(1)); r.Procs.Has(l) {
				todo = append(todo, l)
			}
		}
	}
	r.calls[py.Lower(p)] = out
	return out
}

// ProcTitle – proc_title: имя процедуры, как в объявлении.
func (r *Reader) ProcTitle(p string) string {
	a := r.proc(p).a
	if m := reBProcName.Match(at(r.Code, a-1)); m != nil {
		return m.Group(1)
	}
	return p
}

// Ends – ends: ветка кончается выходом – «Возврат» или «ВызватьИсключение» последним оператором, не под условием.
func (r *Reader) Ends(rng *[2]int) bool {
	var w []walkItem
	if rng != nil {
		w = r.walk(rng[0], rng[1])
	}
	return len(w) > 0 && w[len(w)-1].cond == nil && reBExit.Match(w[len(w)-1].s) != nil
}

// Depth – depth: сколько блоков («Если», циклы) открыто в процедуре до строки line.
func (r *Reader) Depth(line int) int {
	p := r.ProcAt(line)
	if p == "" {
		return 0
	}
	d := 0
	for k := r.proc(p).a + 1; k < line; k++ {
		c := at(r.Code, k-1)
		d += len(reBDepthOpen.FindAll(c))
		d -= len(reBDepthEnd.FindAll(c))
	}
	return d
}

// ProcAt – proc_at: процедура модуля, в которой строка line, – имя в нижнем регистре или "".
func (r *Reader) ProcAt(line int) string {
	for p, s := range r.Procs.All() {
		if s.a <= line && line <= s.b {
			return p
		}
	}
	return ""
}

// Reach – reach: строка line достижима из строк rng: лежит в них – она сама; в процедуре, которую они вызывают, –
// строка первого такого вызова; нет – 0.
func (r *Reader) Reach(rng *[2]int, line int) int {
	if rng == nil || rng[0] > rng[1] {
		return 0
	}
	a, b := rng[0], rng[1]
	if a <= line && line <= b {
		return line
	}
	p := r.ProcAt(line)
	if p == "" {
		return 0
	}
	for k := a; k <= b; k++ {
		for _, m := range reBAnyCall.FindIter(at(r.Code, k-1)) {
			if r.Procs.Has(py.Lower(m.Group(1))) && r.Calls(m.Group(1))[p] {
				return k
			}
		}
	}
	return 0
}

// Waits – waits: продолжения процедуры после диалога: [{at, call, then, if, cancel}] по строке.
func (r *Reader) Waits(p string) []D {
	a, b, ok := r.Body(p)
	if !ok {
		return nil
	}
	walk := r.walk(a, b)
	vars := py.NewDict[string, string]()
	var out []D
	condOf := func(c *string) any {
		if c == nil {
			return nil
		}
		return *c
	}
	for _, w := range walk {
		m := reBNotify.Search(w.s)
		if m == nil {
			continue
		}
		then := m.Group(1)
		call := reBCallHead.Match(w.s)
		mv := reBVarSet.Match(w.s)
		if mv != nil && call == nil {
			vars.Set(py.Lower(mv.Group(1)), then)
			continue
		}
		c := ""
		if call != nil {
			c = call.Group(1)
		}
		out = append(out, newD("at", int64(w.ln), "call", c, "then", then, "if", condOf(w.cond)))
	}
	// оповещение в переменной – вызов, который получает её аргументом
	for _, w := range walk {
		call := reBCallArgs.Match(w.s)
		if call == nil {
			continue
		}
		for _, x := range args(call.Group(2)) {
			if t, ok := vars.Get(py.Lower(x)); ok {
				vars.Delete(py.Lower(x))
				out = append(out, newD("at", int64(w.ln), "call", call.Group(1), "then", t, "if", condOf(w.cond)))
			}
		}
	}
	// «Отказ = Истина» в том же блоке (то же условие) – запись отменена до ответа
	cancels := map[string]bool{}
	for _, w := range walk {
		if reBCancelSet.Match(w.s) != nil {
			cancels[jtextOf(condOf(w.cond))] = true
		}
	}
	for _, w := range out {
		w.Set("cancel", cancels[jtextOf(jget(w, "if"))])
	}
	slices.SortStableFunc(out, func(x, y D) int { return int(jget(x, "at").(int64) - jget(y, "at").(int64)) })
	return out
}

// Touched – touched: id узлов реквизитов, табличных частей и опций документа в коде строк a..b – по порядку.
func (r *Reader) Touched(a, b int) []string {
	var out []string
	for _, nm := range r.attrsIn(strings.Join(lines(r.Code, a-1, b), "\n")) {
		if id := r.name(nm).ID; id != "" {
			out = append(out, id)
		}
	}
	return out
}

// Rest – rest: что делают строки a..b, когда частых приёмов в них нет (ход с rest: true, не больше restMax).
func (r *Reader) Rest(a, b int) []D {
	p := r.ProcAt(a)
	if p == "" {
		return nil
	}
	end := r.proc(p).b
	after := r.walk(b+1, end-1)
	type cond struct {
		k   int
		src string
	}
	var conds []cond
	for k := b + 1; k < end; k++ {
		if reBIfLine.Match(at(r.Code, k-1)) == nil {
			continue
		}
		if blk := IfBlock(r.Lines, k, r.Code); blk != nil {
			conds = append(conds, cond{k, ConditionSource(r.Lines, blk)})
		}
	}
	stop := "запись"
	if r.Run == "post" {
		stop = "проведение"
	}
	params := map[string]bool{}
	if head := reBParen.Search(at(r.Code, r.proc(p).a-1)); head != nil {
		for _, x := range strings.Split(head.Group(1), ",") {
			n, _, _ := strings.Cut(reBVal.Sub("", x, 0), "=")
			params[py.Lower(py.Strip(n))] = true
		}
	}
	var out []D
	add := func(kind, text string, c *string, ln int, node string, frm []string, how *string, code ...string) {
		e := newD("kind", kind, "text", text)
		if node != "" {
			e.Set("node", node)
		}
		if len(frm) > 0 {
			e.Set("from", strs(frm))
		}
		if how != nil && *how != "" {
			e.Set("how", *how)
		} else if len(code) > 0 && code[0] != "" {
			e.Set("code", code[0])
		}
		e.Set("rest", true)
		if c != nil {
			e.Set("under", true)
		}
		if c != nil && *c != "" {
			e.Set("if", *c)
		}
		e.Set("lines", []any{int64(ln)})
		out = append(out, e)
	}
	used := func(v, text string) bool {
		return pyre.Cached(`(?i)(?<![\wЁё.])`+pyre.Escape(v)+`(?![\wЁё])`, 0).Search(reBStrLit.Sub("", text, 0)) != nil
	}
	for _, w := range r.walk(a, b) {
		if len(out) >= restMax {
			break
		}
		s := w.s
		if m := reBRestSet.Match(s); m != nil && !r.Names.Has(m.Group(1)) && reBNew.Match(py.Strip(m.Group(2))) == nil {
			v, rhs := m.Group(1), m.Group(2)
			// дальше значением переменной заполняют реквизит – заполнение; читает условие ниже – вычисление
			fill := ""
			re := pyre.Cached(`(?is)((?:[\wЁё]+\.)?[\wЁё]+)\s*=\s*`+pyre.Escape(v)+`$`, 0)
			for _, x := range after {
				if mm := re.Match(x.s); mm != nil {
					if t := r.target(mm.Group(1)); t != "" && r.name(t).Kind == "attribute" {
						fill = t
						break
					}
				}
			}
			how, frm := r.how(rhs, w.ln, "", true)
			if fill != "" {
				t, node := r.title(fill)
				text := "Заполняет " + t
				if how != nil && *how != "" {
					text += ": " + *how
				}
				add("fill", text, w.cond, w.ln, node, frm, how, bCode(rhs))
			} else {
				use := 0
				for _, c := range conds {
					if used(v, c.src) {
						use = c.k
						break
					}
				}
				if use != 0 {
					text := "Вычисляет «" + source.Humanize(v) + "»"
					if how != nil && *how != "" {
						text += ": " + *how
					}
					add("calc", text, w.cond, w.ln, "", frm, how, bCode(rhs))
					out[len(out)-1].Set("use", int64(use))
				}
			}
			continue
		}
		if m := reBAddLit.Match(s); m != nil && r.setsOf(p).Has(py.Lower(m.Group(1))) {
			any := false
			for _, x := range after {
				if used(m.Group(1), x.s) {
					any = true
					break
				}
			}
			if any {
				add("calc", "Добавляет «"+source.Humanize(m.Group(2))+"» в «"+source.Humanize(m.Group(1))+"»", w.cond,
					w.ln, "", nil, nil)
				continue
			}
		}
		if el := r.element(s); el != "" {
			add("form", el, w.cond, w.ln, "", nil, nil)
			continue
		}
		m := reBRestCall.Match(s)
		if m == nil {
			continue
		}
		owner, _ := m.GroupOK(1)
		if owner != "" && (r.setsOf(p).Has(py.Lower(owner)) || r.Names.Has(owner) || params[py.Lower(owner)] ||
			reBOwnObj.FullMatch(owner) != nil) {
			continue
		}
		if (owner == "" && !r.Procs.Has(py.Lower(m.Group(2)))) || (owner != "" && collection[py.Lower(m.Group(2))]) {
			continue // функция платформы, метод коллекции
		}
		refuse := false
		for _, x := range args(m.Group(3)) {
			if reBCancel.FullMatch(x) != nil {
				refuse = true
				break
			}
		}
		text := "Вызывает «" + source.Humanize(m.Group(2)) + "»"
		if owner != "" {
			text += " модуля «" + source.Humanize(owner) + "»"
		}
		if refuse {
			text += " – может отменить " + stop
		}
		add("call", text, w.cond, w.ln, "", nil, nil)
	}
	return out
}

var elementWords = map[string][2]string{
	"доступность":    {"Делает элемент {} доступным", "Делает элемент {} недоступным"},
	"enabled":        {"Делает элемент {} доступным", "Делает элемент {} недоступным"},
	"видимость":      {"Показывает элемент {}", "Прячет элемент {}"},
	"visible":        {"Показывает элемент {}", "Прячет элемент {}"},
	"толькопросмотр": {"Запрещает менять {}", "Разрешает менять {}"},
	"readonly":       {"Запрещает менять {}", "Разрешает менять {}"}}

// element – _element: свойство элемента формы оператором словами; другое – "".
func (r *Reader) element(s string) string {
	var el, prop, val string
	if m := reBElement.Match(s); m != nil {
		el, prop, val = m.Group(1), m.Group(2), m.Group(3)
	} else {
		var as []string
		if m := reBElemCall.Match(s); m != nil {
			as = args(m.Group(1))
		}
		if len(as) < 4 || reBItems.FullMatch(as[0]) == nil || reLit.FullMatch(as[1]) == nil || reLit.FullMatch(as[2]) == nil {
			return ""
		}
		el, prop, val = reLit.FullMatch(as[1]).Group(1), reLit.FullMatch(as[2]).Group(1), as[3]
	}
	v := r.value(val)
	name := "«" + source.Humanize(el) + "»"
	if words, ok := elementWords[py.Lower(prop)]; ok && v != nil && (*v == "да" || *v == "нет") {
		w := words[1]
		if *v == "да" {
			w = words[0]
		}
		return strings.Replace(w, "{}", name, 1)
	}
	return "Меняет «" + source.Humanize(prop) + "» элемента " + name
}

// Branch – branch: ветка (строки с, по) → {effects, code, empty, nodes}.
func (r *Reader) Branch(rng *[2]int, chain bool) D {
	if rng == nil || rng[0] > rng[1] {
		return newD("effects", []any{}, "code", []any{}, "empty", true, "nodes", []any{})
	}
	a, b := rng[0], rng[1]
	var code []string
	for k := a; k <= b; k++ {
		if py.Strip(at(r.Code, k-1)) != "" {
			code = append(code, py.RStrip(at(r.Lines, k-1)))
		}
	}
	eff := r.Effects(a, b, 0, nil, 2)
	if len(eff) == 0 {
		eff = []any{}
		if len(code) > 0 {
			eff = dList(r.Rest(a, b))
		}
	}
	if chain {
		for i, e := range eff {
			eff[i] = withKV(e.(D), "under", true)
		}
	}
	pad := -1
	for _, x := range code {
		n := len(x) - len(strings.TrimLeft(x, "\t "))
		if pad < 0 || n < pad {
			pad = n
		}
	}
	pad = max(pad, 0)
	var nodes []any
	seen := map[string]bool{}
	addNode := func(n any) {
		k := jtextOf(n)
		if !seen[k] {
			seen[k] = true
			nodes = append(nodes, n)
		}
	}
	// узлы: сначала безусловных ходов, потом вложенных, потом из кода
	for _, e := range eff {
		if n := jget(e, "node"); truthy(n) && !truthy(jget(e, "under")) {
			addNode(n)
		}
	}
	for _, e := range eff {
		if n := jget(e, "node"); truthy(n) {
			addNode(n)
		}
	}
	for _, n := range r.Touched(a, b) {
		addNode(n)
	}
	if nodes == nil {
		nodes = []any{}
	}
	shown := []any{}
	for i, x := range code {
		if i >= codeLines {
			break
		}
		shown = append(shown, x[pad:])
	}
	if len(code) > codeLines {
		shown = append(shown, "\u2026")
	}
	return newD("effects", eff, "code", shown, "empty", len(code) == 0, "nodes", nodes)
}
