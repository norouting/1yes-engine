// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
package dcs

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- текст запроса: без комментариев и строк, маски, части ----------

const fI = pyre.I | pyre.S // _I

var (
	reComment = pyre.MustCompile(`//[^\n]*`, 0)
	reString  = pyre.MustCompile(`"(?:[^"]|"")*"`, 0)
	reMark    = pyre.MustCompile("\"S([-])\"", 0)
)

// sl – s[a:b] Python для неотрицательных индексов (байтовых): выход за границы – обрезка, b < a – "".
func sl(s string, a, b int) string {
	a, b = min(max(a, 0), len(s)), min(max(b, 0), len(s))
	if b < a {
		return ""
	}
	return s[a:b]
}

// spaces – n пробелов.
func spaces(n int) string { return strings.Repeat(" ", n) }

// Clean – _clean(q): текст запроса без комментариев и расширений СКД в фигурных скобках; строки – «"S"».
func Clean(q string) string { return clean(q, nil) }

// CleanStrings – _clean(q, strings): то же, в *strings по порядку – тексты оставшихся в запросе строк (для литералов
// колонок примерных записей).
func CleanStrings(q string, strs *[]string) string { return clean(q, strs) }

func clean(q string, strs *[]string) string {
	q = reComment.Sub(" ", q, 0)
	var found []string
	q, _ = reString.SubFunc(q, func(m *pyre.Match) string {
		g := m.Group(0)
		found = append(found, strings.ReplaceAll(g[1:len(g)-1], `""`, `"`))
		// метка с номером строки (знак из области частного использования) – чтобы после вырезания {...} знать, какие
		// строки остались
		if strs != nil && len(found) <= 6000 {
			return `"S` + string(rune(0xE000+len(found)-1)) + `"`
		}
		return `"S"`
	}, 0)
	var b strings.Builder
	b.Grow(len(q))
	depth := 0
	for i := 0; i < len(q); i++ {
		switch c := q[i]; {
		case c == '{':
			depth++
		case c == '}':
			depth = max(0, depth-1)
		case depth == 0:
			b.WriteByte(c)
		}
	}
	text := b.String()
	if strs != nil {
		text, _ = reMark.SubFunc(text, func(m *pyre.Match) string {
			r, _ := utf8.DecodeRuneInString(m.Group(1))
			k := int(r) - 0xE000
			if k >= len(found) {
				py.Throw("IndexError", "list index out of range")
			}
			*strs = append(*strs, found[k])
			return `"S"`
		}, 0)
	}
	return text
}

// Mask – _mask: та же строка, внутри скобок – пробелы (скобки верхнего уровня остаются): ключевые слова и запятые
// верхнего уровня ищутся по ней. Длина в байтах – как у s.
func Mask(s string) string {
	b := make([]byte, 0, len(s))
	depth := 0
	for i := 0; i < len(s); {
		_, n := utf8.DecodeRuneInString(s[i:])
		switch c := s[i]; c {
		case '(':
			if depth == 0 {
				b = append(b, '(')
			} else {
				b = append(b, ' ')
			}
			depth++
		case ')':
			depth = max(0, depth-1)
			if depth == 0 {
				b = append(b, ')')
			} else {
				b = append(b, ' ')
			}
		default:
			if depth == 0 {
				b = append(b, s[i:i+n]...)
			} else {
				b = append(b, spaces(n)...)
			}
		}
		i += n
	}
	return string(b)
}

// SplitTop – _split_top: части строки между совпадениями rx (флаги re.I | re.S) на верхнем уровне скобок.
func SplitTop(s, rx string) []string { return splitTop(s, pyre.Cached(rx, fI)) }

func splitTop(s string, rx *pyre.Regexp) []string {
	var parts []string
	last := 0
	for _, x := range rx.FindIter(Mask(s)) {
		parts = append(parts, s[last:x.Start(0)])
		last = x.End(0)
	}
	return append(parts, s[last:])
}

// blankCommentsStrings – комментарии и строки – пробелами той же длины (строка – с кавычками по краям).
func blankCommentsStrings(s string) string {
	s, _ = reComment.SubFunc(s, func(m *pyre.Match) string { return spaces(len(m.Group(0))) }, 0)
	s, _ = reString.SubFunc(s, func(m *pyre.Match) string { return `"` + spaces(len(m.Group(0))-2) + `"` }, 0)
	return s
}

// Qmask – _qmask: текст запроса для поиска слов верхнего уровня: комментарии и строки – пробелами той же длины,
// внутри скобок и блоков компоновки {...} – пробелы (скобки верхнего уровня остаются).
func Qmask(s string) string { return braceMask(blankCommentsStrings(s), false) }

// Qbmask – _qbmask: то же для поиска частей и блоков компоновки: сами фигурные скобки верхнего уровня остаются.
func Qbmask(s string) string { return braceMask(blankCommentsStrings(s), true) }

func braceMask(s string, keep bool) string {
	m := Mask(s)
	b := make([]byte, 0, len(m))
	depth := 0
	for i := 0; i < len(m); {
		_, n := utf8.DecodeRuneInString(m[i:])
		switch c := m[i]; c {
		case '{':
			if keep && depth == 0 {
				b = append(b, '{')
			} else {
				b = append(b, ' ')
			}
			depth++
		case '}':
			depth = max(0, depth-1)
			if keep && depth == 0 {
				b = append(b, '}')
			} else {
				b = append(b, ' ')
			}
		default:
			if depth != 0 {
				b = append(b, spaces(n)...)
			} else {
				b = append(b, m[i:i+n]...)
			}
		}
		i += n
	}
	return string(b)
}

// BatchTexts – batch_texts: пакет запросов → тексты запросов по порядку (разделитель «;» вне строк, комментариев и
// скобок); пустые и из одних комментариев – без.
func BatchTexts(text string) []string {
	m := Qmask(text)
	var out []string
	last := 0
	for i := 0; i < len(m); i++ {
		if m[i] == ';' {
			out = append(out, text[last:i])
			last = i + 1
		}
	}
	out = append(out, text[last:])
	var keep []string
	for _, t := range out {
		if py.Strip(Qmask(t)) != "" {
			keep = append(keep, t)
		}
	}
	return keep
}

// Span – позиции (начало, конец) в тексте, байтовые.
type Span struct{ A, B int }

// QsPart – часть объединения запроса выбора (qs_parts): Span – часть, SelectEnd – где кончается список выбора
// (после его последнего символа), Items – поля выбора, SelectBlock / WhereBlock – позиции «{» и «}» блока компоновки
// {ВЫБРАТЬ ...} / {ГДЕ ...} части (nil – нет), WhereEnd – где кончается раздел ИЗ / ГДЕ.
type QsPart struct {
	Span                    Span
	SelectEnd               int
	Items                   []Span
	SelectBlock, WhereBlock *Span
	WhereEnd                int
}

var (
	reUnionAll   = pyre.MustCompile(`\b(?:ОБЪЕДИНИТЬ|UNION)(?:\s+(?:ВСЕ|ALL))?\b`, fI)
	reUnion      = pyre.MustCompile(`\b(?:ОБЪЕДИНИТЬ|UNION)\b`, fI)
	reQsHead     = pyre.MustCompile(`\b(?:ВЫБРАТЬ|SELECT)\b(?:\s+(?:РАЗРЕШЕННЫЕ|ALLOWED|РАЗЛИЧНЫЕ|DISTINCT|(?:ПЕРВЫЕ|TOP)\s+\d+))*`, fI)
	reQsSelEnd   = pyre.MustCompile(`\{|\b(?:ПОМЕСТИТЬ|INTO|ИЗ|FROM|ГДЕ|WHERE|СГРУППИРОВАТЬ|GROUP|ИМЕЮЩИЕ|HAVING|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|ИНДЕКСИРОВАТЬ|INDEX|ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE)\b`, fI)
	reComma      = pyre.MustCompile(`,`, fI)
	reBrace      = pyre.MustCompile(`\{`, fI)
	reBlockWord  = pyre.MustCompile(`\s*(ВЫБРАТЬ|SELECT|ГДЕ|WHERE)\b`, fI)
	reFrom       = pyre.MustCompile(`\b(?:ИЗ|FROM)\b`, fI)
	reWhereEnd   = pyre.MustCompile(`\b(?:СГРУППИРОВАТЬ|GROUP|ИМЕЮЩИЕ|HAVING|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|ИНДЕКСИРОВАТЬ|INDEX|ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE|АВТОУПОРЯДОЧИВАНИЕ|AUTOORDER)\b`, fI)
	reInto       = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\s+([\w.]+)`, fI)
	reAdd        = pyre.MustCompile(`\bДОБАВИТЬ\s+([\w.]+)`, fI)
	reIntoWhole  = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\s+[\w.]+`, fI)
	reSelect     = pyre.MustCompile(`\b(?:ВЫБРАТЬ|SELECT)\b`, fI)
	reAllowed    = pyre.MustCompile(`\s+(?:РАЗРЕШЕННЫЕ|ALLOWED)\b`, fI)
	reIntoOrFrom = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO|ИЗ|FROM)\b`, fI)
)

// QsParts – qs_parts: части объединения запроса выбора (для вывода СхемыЗапроса).
func QsParts(text string) []QsPart {
	m := Qmask(text)
	bm := Qbmask(text)
	cuts := reUnionAll.FindIter(m)
	var spans []Span
	a := 0
	for _, x := range cuts {
		spans = append(spans, Span{a, x.Start(0)})
		a = x.End(0)
	}
	spans = append(spans, Span{a, len(text)})
	out := make([]QsPart, 0, len(spans))
	for _, sp := range spans {
		a, b := sp.A, sp.B
		part, bpart := sl(m, a, b), sl(bm, a, b)
		start := 0
		if head := reQsHead.Search(part); head != nil {
			start = head.End(0)
		}
		end := start + len(bpart)
		if e := reQsSelEnd.Search(sl(bpart, start, len(bpart))); e != nil {
			end = start + e.Start(0)
		}
		end = len(py.RStrip(sl(part, 0, end)))
		var items []Span
		last := start
		var cs []int
		for _, x := range reComma.FindIter(sl(bpart, start, end)) {
			cs = append(cs, x.Start(0))
		}
		cs = append(cs, end-start)
		for _, c := range cs {
			seg := sl(text, a+last, a+start+c)
			lead := len(seg) - len(py.LStrip(seg))
			items = append(items, Span{a + last + lead, a + last + len(py.RStrip(seg))})
			last = start + c + 1
		}
		var selBlk, whereBlk *Span
		for _, x := range reBrace.FindIter(bpart) {
			close := strings.IndexByte(bpart[x.End(0):], '}')
			if close >= 0 {
				close += x.End(0)
			}
			word := reBlockWord.Match(sl(text, a+x.End(0), len(text)))
			if close >= 0 && word != nil {
				blk := &Span{a + x.Start(0), a + close}
				if w := py.Upper(word.Group(1)); w == "ВЫБРАТЬ" || w == "SELECT" {
					if selBlk == nil {
						selBlk = blk
					}
				} else if whereBlk == nil {
					whereBlk = blk
				}
			}
		}
		whereEnd := a + len(py.RStrip(part))
		if f := reFrom.Search(part); f != nil {
			if w := reWhereEnd.Search(part[f.End(0):]); w != nil {
				whereEnd = a + f.End(0) + w.Start(0)
			}
		}
		out = append(out, QsPart{Span: Span{a, b}, SelectEnd: a + end, Items: items, SelectBlock: selBlk,
			WhereBlock: whereBlk, WhereEnd: whereEnd})
	}
	return out
}

// qsFirst – _qs_first: первая часть объединения запроса выбора по тексту-маске (Qmask) → (начало, конец).
func qsFirst(m string) (int, int) {
	if cut := reUnion.Search(m); cut != nil {
		return 0, cut.Start(0)
	}
	return 0, len(m)
}

// QsHead – qs_head: запрос выбора СхемыЗапроса: таблица для помещения (ПОМЕСТИТЬ первой части объединения; нет –
// "") и выбор разрешённых записей (ВЫБРАТЬ РАЗРЕШЕННЫЕ первой части).
func QsHead(text string) (string, bool) {
	m := Qmask(text)
	a, b := qsFirst(m)
	into := reInto.Search(sl(m, a, b))
	sel := reSelect.Search(sl(m, a, b))
	allowed := sel != nil && reAllowed.Match(sl(m, a+sel.End(0), b)) != nil
	if into != nil {
		return text[a+into.Start(1) : a+into.End(1)], allowed
	}
	return "", allowed
}

// QsSetHead – qs_set_head: запрос выбора с другой таблицей для помещения (пустое имя – без ПОМЕСТИТЬ) и выбором
// разрешённых → текст, как его пишет платформа: ПОМЕСТИТЬ – в первой части объединения сразу после списка выбора
// (перед блоком {ВЫБРАТЬ ...} и ИЗ), РАЗРЕШЕННЫЕ – сразу после её ВЫБРАТЬ.
func QsSetHead(text, into string, allowed bool) string {
	wasInto, wasAllowed := QsHead(text)
	if into != wasInto {
		m := Qmask(text)
		a, b := qsFirst(m)
		if old := reIntoWhole.Search(sl(m, a, b)); old != nil {
			put := ""
			if into != "" {
				put = "ПОМЕСТИТЬ " + into
			}
			text = text[:a+old.Start(0)] + put + text[a+old.End(0):]
		} else if into != "" {
			end := QsParts(text)[0].SelectEnd
			text = sl(text, 0, end) + "\nПОМЕСТИТЬ " + into + sl(text, end, len(text))
		}
	}
	if allowed != wasAllowed {
		m := Qmask(text)
		a, b := qsFirst(m)
		sel := reSelect.Search(sl(m, a, b))
		if sel != nil && allowed {
			text = text[:a+sel.End(0)] + " РАЗРЕШЕННЫЕ" + text[a+sel.End(0):]
		} else if sel != nil {
			if word := reAllowed.Match(sl(m, a+sel.End(0), b)); word != nil {
				text = text[:a+sel.End(0)] + text[a+sel.End(0)+word.End(0):]
			}
		}
	}
	return text
}

// QsSelectEdit – правка списка выбора части (qs_render selects): номера удалённых полей и новые (выражение,
// псевдоним; "" – без псевдонима).
type QsSelectEdit struct {
	Dels []int
	New  [][2]string
}

// QsRender – qs_render: запрос выбора СхемыЗапроса с полями и отборами компоновки → текст: удалённые поля выбора
// частей вырезаются, новые – в конец списка выбора; новые поля компоновки – в блок {ВЫБРАТЬ ...} первой части (нет его –
// новым блоком перед ПОМЕСТИТЬ или ИЗ), новые отборы компоновки – в блок {ГДЕ ...} своей части (нет – новым блоком в
// конце раздела ИЗ / ГДЕ; wheres – по частям). selects nil – None.
func QsRender(text string, fields []string, wheres [][]string, selects []QsSelectEdit) string {
	parts := QsParts(text)
	m := Qmask(text)
	type edit struct {
		x, y int
		s    string
	}
	var ins, cuts []edit
	for i, pt := range parts {
		a, b := pt.Span.A, pt.Span.B
		var dels []int
		var nw [][2]string
		if selects != nil && i < len(selects) {
			dels, nw = selects[i].Dels, selects[i].New
		}
		items := pt.Items
		ds := slices.Clone(dels)
		slices.Sort(ds)
		ds = slices.Compact(ds)
		for _, k := range ds {
			if k < 0 {
				// отрицательный номер у Python – с конца; номера полей не отрицательны
				panic("dcs.QsRender: отрицательный номер поля")
			}
			if k < len(items) {
				// поле с разделителем: у первого – запятая после него, у остальных – запятая перед ним
				if k != 0 {
					cuts = append(cuts, edit{items[k-1].B, items[k].B, ""})
				} else if k+1 < len(items) {
					cuts = append(cuts, edit{items[k].A, items[k+1].A, ""})
				} else {
					cuts = append(cuts, edit{items[k].A, items[k].B, ""})
				}
			}
		}
		if len(nw) > 0 {
			var sb strings.Builder
			for _, x := range nw {
				if x[1] != "" {
					sb.WriteString(",\n\t" + x[0] + " КАК " + x[1])
				} else {
					sb.WriteString(",\n\t" + x[0])
				}
			}
			ins = append(ins, edit{pt.SelectEnd, pt.SelectEnd, sb.String()})
		}
		if i == 0 && len(fields) > 0 {
			if blk := pt.SelectBlock; blk != nil {
				p := len(py.RStrip(text[:blk.B]))
				ins = append(ins, edit{p, p, ",\n\t" + strings.Join(fields, ",\n\t")})
			} else {
				mp := sl(m, a, b)
				p := len(mp)
				if x := reIntoOrFrom.Search(mp); x != nil {
					p = x.Start(0)
				}
				ins = append(ins, edit{a + p, a + p, "{ВЫБРАТЬ\n\t" + strings.Join(fields, ",\n\t") + "}\n"})
			}
		}
		if i < len(wheres) && len(wheres[i]) > 0 {
			if blk := pt.WhereBlock; blk != nil {
				p := len(py.RStrip(text[:blk.B]))
				ins = append(ins, edit{p, p, ",\n\t" + strings.Join(wheres[i], ",\n\t")})
			} else {
				ins = append(ins, edit{pt.WhereEnd, pt.WhereEnd, "\n{ГДЕ\n\t" + strings.Join(wheres[i], ",\n\t") + "}\n"})
			}
		}
	}
	edits := append(ins, cuts...)
	// sorted(..., key=(x, y), reverse=True): устойчиво, равные – в исходном порядке
	slices.SortStableFunc(edits, func(p, q edit) int {
		if p.x != q.x {
			return q.x - p.x
		}
		return q.y - p.y
	})
	for _, e := range edits {
		text = sl(text, 0, e.x) + e.s + sl(text, e.y, len(text))
	}
	return text
}

var (
	reBlock     = pyre.MustCompile(`\{([^{}]*)\}`, 0)
	reBlockHead = pyre.MustCompile(`^\s*(?:ВЫБРАТЬ|SELECT|ГДЕ|WHERE)\b`, fI)
	reAs        = pyre.MustCompile(`\b(?:КАК|AS)\b`, fI)
	reStarTail  = pyre.MustCompile(`\.\s*\*\s*$`, 0)
	reWord      = pyre.MustCompile(`\w+`, 0)
	rePathChars = pyre.MustCompile(`[\w.]+`, 0)
)

// _col_alias: колонка без КАК – «Т.Поле Имя»; слово перед ним, после которого псевдонима не бывает
var (
	reColAlias    = pyre.MustCompile(`(.*?[\w)\]"])\s+([^\W\d]\w*)`, pyre.S)
	reColAliasEnd = pyre.MustCompile(`\b(?:И|ИЛИ|НЕ|AND|OR|NOT|ТОГДА|THEN|ИНАЧЕ|ELSE|КОГДА|WHEN|ВЫБОР|CASE)\s*$`, fI)
)

// ComposedText – composed_text: текст запроса набора в макете компоновки (МакетКомпоновкиДанных.НаборыДанных[...].Запрос),
// когда в настройках нет отбора: блоков расширения {...} компоновщик в текст не кладёт – их нет (у «&П {(&П)}»
// остаётся «&П»). Строки и комментарии – как были.
func ComposedText(query string) string {
	s, _ := reComment.SubFunc(query, func(m *pyre.Match) string { return strings.Repeat(" ", py.Len(m.Group(0))) }, 0)
	s, _ = reString.SubFunc(s, func(m *pyre.Match) string {
		return `"` + strings.Repeat(" ", max(0, py.Len(m.Group(0))-2)) + `"`
	}, 0)
	type cut struct{ a, b int }
	var cuts []cut
	depth, start := 0, 0
	for i, ch := range []rune(s) {
		if ch == '{' {
			if depth == 0 {
				start = i
			}
			depth++
		} else if ch == '}' && depth > 0 {
			depth--
			if depth == 0 {
				cuts = append(cuts, cut{start, i + 1})
			}
		}
	}
	text := []rune(query)
	for i := len(cuts) - 1; i >= 0; i-- {
		text = append(text[:cuts[i].a:cuts[i].a], text[cuts[i].b:]...)
	}
	return string(text)
}

// stripComments – комментарии – пробелом, строки – «""» (ext_fields, statement_exts).
func stripComments(q string) string {
	return reString.Sub(`""`, reComment.Sub(" ", q, 0), 0)
}

// ExtFields – ext_fields: поля расширения запроса для компоновки – блоки {...} (кроме параметров «{&П}»):
// «(Выражение).* КАК Имя», «Выражение.* КАК Имя», «Выражение КАК Имя», «Путь[.*]» → {имя в нижнем регистре:
// выражение}. Отбор компоновки по такому полю платформа кладёт в сам запрос (параметры виртуальной таблицы, ГДЕ), а
// не на его результат.
func ExtFields(query string) *py.Dict[string, string] {
	q := stripComments(query)
	out := py.NewDict[string, string]()
	for _, m := range reBlock.FindIter(q) {
		body := py.Strip(reBlockHead.Sub("", m.Group(1), 0))
		if body == "" || strings.HasPrefix(body, "&") {
			continue
		}
		for _, item := range splitTop(body, reComma) {
			bits := splitTop(item, reAs)
			expr := py.Strip(bits[0])
			expr = py.Strip(reStarTail.Sub("", expr, 0))
			if strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")") && strings.Count(Mask(expr), "(") == 1 {
				expr = py.Strip(expr[1 : len(expr)-1])
			}
			var alias string
			if len(bits) == 2 {
				alias = py.Strip(bits[1])
			} else {
				alias = lastSplit(expr, ".")
			}
			if reWord.FullMatch(alias) != nil && (len(bits) == 2 || rePathChars.FullMatch(expr) != nil) {
				out.Set(py.Lower(alias), expr)
			}
		}
	}
	return out
}

// Stmt – запрос пакета (statements): текст после Clean, тексты его строк по порядку, уничтожение.
type Stmt struct {
	Text    string
	Strings []string
	Drop    bool
}

var (
	reSemi   = pyre.MustCompile(`;`, fI)
	reDrop   = pyre.MustCompile(`\b(?:УНИЧТОЖИТЬ|DROP)\b`, fI)
	reSelDrp = pyre.MustCompile(`\b(?:ВЫБРАТЬ|SELECT|УНИЧТОЖИТЬ|DROP)\b`, fI)
	reUnionW = pyre.MustCompile(`\b(?:ОБЪЕДИНИТЬ|UNION)\b(?:\s+(?:ВСЕ|ALL)\b)?`, fI)
)

// кеши процесса (_STMTS, _SEXT): значение – чистая функция текста; вызывающие его не меняют
var (
	stmtsMu sync.Mutex
	stmts   = map[string][]Stmt{}
	sextMu  sync.Mutex
	sexts   = map[string][][]*py.Dict[string, string]{}
)

// Statements – statements: пакет → [запрос: текст после Clean, его строки, уничтожение] – как batch, без типов
// колонок (быстро, один раз на текст): для решения, исполнять ли пакет по строкам. Результат общий – не менять.
func Statements(query string) []Stmt {
	stmtsMu.Lock()
	got, ok := stmts[query]
	stmtsMu.Unlock()
	if ok {
		return got
	}
	got = []Stmt{}
	var strs []string
	pos := 0
	for _, stmt := range splitTop(CleanStrings(query, &strs), reSemi) {
		k := strings.Count(stmt, `"S"`)
		own := strs[min(pos, len(strs)):min(pos+k, len(strs))]
		pos += k
		if reSelect.Search(stmt) != nil {
			got = append(got, Stmt{stmt, own, false})
		} else if reDrop.Search(stmt) != nil {
			got = append(got, Stmt{stmt, own, true})
		}
	}
	stmtsMu.Lock()
	if len(stmts) > 4000 {
		clear(stmts)
	}
	stmts[query] = got
	stmtsMu.Unlock()
	return got
}

// StatementExts – statement_exts: пакет → поля расширения {...} каждого запроса – по порядку, как Statements, и в
// запросе – по частям объединения: [[{поле: выражение} части (ExtFields)]]; одно имя поля в разных запросах и частях –
// разные выражения (блок {ГДЕ ...} части платформа кладёт в условие этой части). Результат общий – не менять.
func StatementExts(query string) [][]*py.Dict[string, string] {
	sextMu.Lock()
	got, ok := sexts[query]
	sextMu.Unlock()
	if ok {
		return got
	}
	got = [][]*py.Dict[string, string]{}
	q := stripComments(query)
	for _, chunk := range splitTop(q, reSemi) {
		body := Clean(chunk)
		if reSelDrp.Search(body) == nil {
			continue
		}
		m := Qmask(chunk)
		var parts []string
		last := 0
		for _, x := range reUnionW.FindIter(m) {
			parts = append(parts, chunk[last:x.Start(0)])
			last = x.End(0)
		}
		parts = append(parts, chunk[last:])
		ex := make([]*py.Dict[string, string], len(parts))
		for i, p := range parts {
			ex[i] = ExtFields(p)
		}
		got = append(got, ex)
	}
	sextMu.Lock()
	if len(sexts) > 4000 {
		clear(sexts)
	}
	sexts[query] = got
	sextMu.Unlock()
	return got
}
