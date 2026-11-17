// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Синтаксис текстов запросов в коде: что 1С не разберёт при выполнении.
package main

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Текст запроса 1С разбирает только при выполнении (Запрос.Выполнить): незакрытая строка в кавычках, скобка без пары,
// запятая перед ИЗ (ПОМЕСТИТЬ, ГДЕ ..., «)», концом текста), две запятые подряд и пустой запрос между «;» – исключение
// «{(строка, столбец)}: Синтаксическая ошибка ...» («Line does not end with quotation mark», «Syntax error "ИЗ"»,
// «Expression expected ")"» – проба 1С 8.3.27, 10.11, внешнее соединение); модуль при этом компилируется. Кавычка и
// скобка в комментарии «//», «//» внутри строки и всё внутри «{...}» (расширение языка для компоновки – Запрос его не
// разбирает) – не ошибка (та же проба).

var (
	// qSyntaxHead – литерал – текст запроса: с ВЫБРАТЬ или УНИЧТОЖИТЬ в начале (после пробелов и комментариев – qSkipSpace;
	// слово – группа 1)
	qSyntaxHead = pyre.MustCompile(`^(ВЫБРАТЬ|SELECT|УНИЧТОЖИТЬ|DROP)(?![\w])`, pyre.I)
	// qSyntaxAfterComma – то, что не может идти за запятой: слово-раздел запроса, «)», «,», «;» или конец текста
	// (у слов, которые бывают и именами полей – «Group», – только с продолжением раздела: «GROUP BY», «UNION ALL»; «Итоги.Поле» –
	// псевдоним)
	qSyntaxAfterComma = pyre.MustCompile(`^(?:(ИЗ|FROM|ПОМЕСТИТЬ|INTO|ГДЕ|WHERE|ИМЕЮЩИЕ|HAVING|ИТОГИ|TOTALS|`+
		`(?:СГРУППИРОВАТЬ|GROUP|УПОРЯДОЧИТЬ|ORDER)(?=\s+(?:ПО|BY)(?![\w]))|`+
		`(?:ОБЪЕДИНИТЬ|UNION)(?=\s+(?:ВСЕ|ALL|ВЫБРАТЬ|SELECT)(?![\w])))(?![\w.])|[),;]|$)`, pyre.I)
	// qSyntaxTarget – то, чему присваивают литерал: «ТекстЗапроса =», «Запрос.Текст =» в конце кода перед ним
	qSyntaxTarget = pyre.MustCompile(`([\w.]+)\s*=\s*$`, 0)
	// qProcHead, qProcEnd – строка кода – начало и конец процедуры
	qProcHead = pyre.MustCompile(`^\s*(?:Асинх\s+|Async\s+)?(?:Процедура|Функция|Procedure|Function)\s`, pyre.I)
	qProcEnd  = pyre.MustCompile(`^\s*(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)(?![\w])`, pyre.I)
	// qTempManager – процедура работает с менеджером временных таблиц: таблицы запроса – и из других запросов
	qTempManager = pyre.MustCompile(`МенеджерВременныхТаблиц|TempTablesManager`, pyre.I)
	// qNewQuery – справа от «=» новый запрос; qNewAny – новый запрос где угодно (имя типа – не чтение переменной)
	qNewQuery = pyre.MustCompile(`^\s*(?:Новый|New)\s+(?:Запрос|Query)(?![\w])`, pyre.I)
	qNewAny   = pyre.MustCompile(`(?<![\w.])(?:Новый|New)\s+(?:Запрос|Query)(?![\w])`, pyre.I)
	// qSyntaxNew – код перед литералом-аргументом Новый Запрос (переменная запроса – группа 1)
	qSyntaxNew = pyre.MustCompile(`(?:(?<![\w.])([\w.]+)\s*=\s*)?(?<![\w.])(?:Новый|New)\s+(?:Запрос|Query)\s*\(\s*$`, pyre.I)
)

// moduleSyntaxErrs – тексты запросов модуля text, которые 1С не разберёт (querySyntax) или не выполнит (queryShape:
// число полей объединения, повтор псевдонима, временная таблица дважды). Судим только литерал, который и есть весь
// текст запроса (qFullText); литерал с заглушкой, которую код заменяет (СтрЗаменить), – нет; строка находки – начала
// литерала.
func moduleSyntaxErrs(text string) []qErr {
	var stubs []string // заглушки-имена («&Условие», «%Поля%»), а не знаки («СтрЗаменить(Ч, ",", ".")»)
	for _, m := range qReplaced.FindIter(text) {
		if strings.IndexFunc(m.Group(1), py.IsWord) >= 0 {
			stubs = append(stubs, py.Lower(m.Group(1)))
		}
	}
	var out []qErr
	lits, code := moduleScan(text)
	for _, l := range lits {
		// строка интерфейса «Выбрать файл (...)» – не запрос: у запроса слово заглавными или текст в несколько строк
		head, _ := qSkipSpace(l.text)
		m := qSyntaxHead.Search(head)
		if m == nil || m.Group(1) != py.Upper(m.Group(1)) && !strings.Contains(l.text, "\n") {
			continue
		}
		own, full, _ := qFullText(l, code)
		if !full {
			continue
		}
		low := py.Lower(l.text)
		if slices.ContainsFunc(stubs, func(s string) bool { return strings.Contains(low, s) }) {
			continue // шаблон: код заменяет его часть перед выполнением
		}
		if e := querySyntax(l.text); e != "" {
			out = append(out, qErr{l.line, "Синтаксическая ошибка запроса: " + e})
		} else if e := queryShape(l.text, !own); e != "" {
			out = append(out, qErr{l.line, "Ошибка запроса: " + e})
		}
	}
	return out
}

// qFullText – литерал l – весь текст запроса: аргумент Новый Запрос("...") или присвоен («... = "...";») тексту
// запроса («Запрос.Текст =») или переменной, которую процедура кладёт в текст запроса целиком («.Текст = Имя;», «Новый
// Запрос(Имя)»), и процедура больше не читает ни переменную, ни текст запроса (склейка «+», СтрЗаменить, СтрШаблон –
// текст меняют) и не отдаёт запрос в вызов (там текст могут переписать); code – код модуля без литералов. Часть
// текста – аргумент СтрШаблон, Добавить, возвращаемое значение, начало текста, который дописывают, – не судим. own –
// каждый запрос с этим текстом процедура создаёт сама (Новый Запрос), не отдаёт (Возврат, присваивание, аргумент) и о
// менеджере временных таблиц не пишет: временных таблиц, которых пакет не помещает, у запроса нет; запрос из функции,
// параметра или тот, что процедура возвращает, – с менеджером вызывающего. objs – запросы, которым процедура ставит
// этот текст (у Новый Запрос("...") без присваивания – "").
func qFullText(l qLit, code []string) (own, full bool, objs []string) {
	prev := qPrev(l, code)
	next := strings.TrimLeft(code[l.end][l.col:], " \t")
	for i := l.end + 1; next == "" && i < len(code); i++ {
		next = strings.TrimLeft(code[i], " \t")
	}
	a, b := qProcOf(l, code)
	all := strings.Join(code[a:b+1], "\n")
	// reads – сколько раз процедура читает t (не присваивает): склейка, СтрЗаменить, СтрШаблон, аргумент
	reads := func(t string) int {
		return len(pyre.MustCompile(`(?<![\w.])`+t+`(?![\w.])(?!\s*=)`, pyre.I).FindIter(all))
	}
	// passed – запрос o уходит аргументом в вызов: там текст могут переписать
	passed := func(o string) bool {
		return pyre.MustCompile(`[(,]\s*`+pyre.Escape(o)+`\s*[,)]`, pyre.I).Search(all) != nil
	}
	// created – каждое присваивание запросу o в процедуре – Новый Запрос, и сам запрос процедура не читает (только его
	// свойства и методы): не возвращает, не кладёт в другую переменную или коллекцию
	created := func(o string) bool {
		as := pyre.MustCompile(`(?<![\w.])`+pyre.Escape(o)+`\s*=(?!=)`, pyre.I).FindIter(all)
		for _, a := range as {
			if qNewQuery.Search(all[a.End(0):]) == nil {
				return false
			}
		}
		bare := qNewAny.Sub("Новый _", all, 0)
		return len(as) > 0 && len(pyre.MustCompile(`(?<![\w.])`+pyre.Escape(o)+`(?![\w.])(?!\s*=)`, pyre.I).FindIter(bare)) == 0
	}
	own = qTempManager.Search(all) == nil
	const text = `\.(?:Текст|Text)`
	if n := qSyntaxNew.Search(prev); n != nil {
		o := n.Group(1)
		return own && o != "" && created(o), strings.HasPrefix(next, ")") && o != "" && reads(pyre.Escape(o)+text) == 0 &&
			!passed(o), []string{o}
	}
	m := qSyntaxTarget.Search(prev)
	if m == nil || !strings.HasPrefix(next, ";") {
		return false, false, nil
	}
	target := m.Group(1)
	t := pyre.Escape(target)
	if low := py.Lower(target); strings.HasSuffix(low, ".текст") || strings.HasSuffix(low, ".text") {
		o := target[:strings.LastIndexByte(target, '.')]
		return own && created(o), reads(t) == 0 && !passed(o), []string{o}
	}
	uses := pyre.MustCompile(`([\w.]+)`+text+`\s*=\s*`+t+`\s*;|(?:([\w.]+)\s*=\s*)?(?<![\w.])(?:Новый|New)\s+`+
		`(?:Запрос|Query)\s*\(\s*`+t+`\s*\)`, pyre.I).FindIter(all)
	if len(uses) == 0 || reads(t) > len(uses) {
		return false, false, nil
	}
	for _, u := range uses {
		o := u.Group(1)
		if o == "" {
			o = u.Group(2)
		}
		if o == "" || reads(pyre.Escape(o)+text) > 0 || passed(o) {
			return false, false, nil
		}
		own = own && created(o)
		objs = append(objs, o)
	}
	return own, true, objs
}

// qPrev – код перед литералом l (на его строке или последней непустой выше).
func qPrev(l qLit, code []string) string {
	prev := strings.TrimRight(l.pre, " \t")
	for i := l.line - 2; prev == "" && i >= 0; i-- {
		prev = strings.TrimRight(code[i], " \t")
	}
	return prev
}

// qTextVar – переменная, которой присвоен литерал l («Текст = "...";»), если это не текст запроса и не Новый Запрос:
// "" – нет.
func qTextVar(l qLit, code []string) string {
	prev := qPrev(l, code)
	if qSyntaxNew.Search(prev) != nil {
		return ""
	}
	m := qSyntaxTarget.Search(prev)
	if m == nil {
		return ""
	}
	if low := py.Lower(m.Group(1)); strings.HasSuffix(low, ".текст") || strings.HasSuffix(low, ".text") {
		return ""
	}
	return m.Group(1)
}

// qProcOf – строки code процедуры, в которой литерал l: от заголовка до конца (индексы с 0).
func qProcOf(l qLit, code []string) (a, b int) {
	a, b = l.line-1, l.end
	for a > 0 && qProcHead.Search(code[a]) == nil {
		a--
	}
	for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
		b++
	}
	return a, b
}

// querySyntax – что в тексте запроса q 1С не разберёт ("" – разберёт): незакрытая строка, скобка без пары, запятая
// перед разделом, «;» или концом текста (и вне скобок – перед «,»), пустой запрос между «;». Комментарий между
// запятой (точкой с запятой) и тем, что за ней, – шаблон, код его раскомментирует: не судим. В скобках «...» –
// строка запроса.
func querySyntax(q string) string {
	var opens []int // места открытых круглых скобок
	for i := 0; i < len(q); i++ {
		switch c := q[i]; {
		case c == '/' && i+1 < len(q) && q[i+1] == '/':
			for i < len(q) && q[i] != '\n' {
				i++
			}
		case c == '{':
			for n := 0; i < len(q); i++ { // расширение языка компоновки – Запрос его не разбирает
				if q[i] == '"' {
					if k := qStringEnd(q, i); k < 0 {
						return "строка в кавычках не закрыта («" + qLineAt(q, i) + "»)"
					} else {
						i = k
					}
					continue
				}
				if q[i] == '{' {
					n++
				} else if q[i] == '}' {
					if n--; n == 0 {
						break
					}
				}
			}
		case c == '"':
			k := qStringEnd(q, i)
			if k < 0 {
				return "строка в кавычках не закрыта («" + qLineAt(q, i) + "»)"
			}
			i = k
		case c == '(':
			opens = append(opens, i)
		case c == ')':
			if len(opens) == 0 {
				return "лишняя «)» («" + qLineAt(q, i) + "»)"
			}
			opens = opens[:len(opens)-1]
		case c == ',' || c == ';':
			rest, comment := qSkipSpace(q[i+1:])
			if comment {
				continue
			}
			if c == ',' {
				// в скобках пустая позиция – параметр виртуальной таблицы («Остатки(, Склад = &С)», «Обороты(, , Месяц)»)
				if m := qSyntaxAfterComma.Search(rest); m != nil && (m.Group(1) != "" || len(opens) == 0 || rest == "" ||
					rest[0] == ';') {
					what := "концом текста"
					switch {
					case m.Group(1) != "":
						what = "«" + m.Group(1) + "»"
					case rest != "":
						what = "«" + rest[:1] + "»"
					}
					return "запятая перед " + what + " («" + qLineAt(q, i) + "»)"
				}
			} else if strings.HasPrefix(rest, ";") {
				return "пустой запрос между «;» («" + qLineAt(q, i) + "»)"
			}
		}
	}
	if len(opens) > 0 {
		return "не закрыта «(» («" + qLineAt(q, opens[len(opens)-1]) + "»)"
	}
	return ""
}

// qStringEnd – место закрывающей кавычки строки запроса q, открытой в i («""» внутри – кавычка); -1 – не закрыта.
func qStringEnd(q string, i int) int {
	for k := i + 1; k < len(q); k++ {
		if q[k] == '"' {
			if k+1 < len(q) && q[k+1] == '"' {
				k++
				continue
			}
			return k
		}
	}
	return -1
}

// qSkipSpace – s без пробелов и переносов в начале; comment – среди них был комментарий «//».
func qSkipSpace(s string) (string, bool) {
	comment := false
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if !strings.HasPrefix(s, "//") {
			return s, comment
		}
		comment = true
		if k := strings.IndexByte(s, '\n'); k >= 0 {
			s = s[k:]
		} else {
			s = ""
		}
	}
}

// qLineAt – строка текста q с местом i, без пробелов по краям, не длиннее 80 символов.
func qLineAt(q string, i int) string {
	a := strings.LastIndexByte(q[:i], '\n') + 1
	b := strings.IndexByte(q[i:], '\n')
	if b < 0 {
		b = len(q)
	} else {
		b += i
	}
	s := py.Strip(q[a:b])
	if py.Len(s) > 80 {
		s = py.Slice(s, 0, 80) + "..."
	}
	return s
}
