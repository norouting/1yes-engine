// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: лексер (tokenize), препроцессор #Если/#Удаление, литералы строки, числа, даты.
package bsl

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
)

// Error – BslError Python: ошибка разбора; текст – как в Python, байт в байт.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// PyError – исключение Python, которое разбор не ловит (уходит к вызывающему, как в Python): TypeError из eval
// условия #Если («#Если Сервер() Тогда» – вызов bool), ValueError int() длиннее 4300 цифр.
type PyError struct{ Type, Msg string }

func (e *PyError) Error() string { return e.Type + ": " + e.Msg }

func errorf(format string, a ...any) *Error { return &Error{fmt.Sprintf(format, a...)} }

// Kind – вид токена.
type Kind uint8

const (
	KID   Kind = iota // имя
	KKw               // ключевое слово
	KNum              // число
	KStr              // строка
	KDate             // дата
	KOp               // знак
	KAnn              // аннотация &Имя("аргумент")
	KEOF              // конец
)

var kindNames = [...]string{"id", "kw", "num", "str", "date", "op", "ann", "eof"}

func (k Kind) String() string { return kindNames[k] }

// Token – токен tokenize: (вид, текст, ключ, строка) Python.
type Token struct {
	// Text: id, kw, op – текст; num – запись числа (значение – Num); str – значение; date – цифры; ann – аргумент
	// (если HasArg).
	Text string
	// Key: id – имя в нижнем регистре; kw – английское имя; op – знак; ann – имя в нижнем регистре; иначе "" (None).
	Key    string
	Line   int
	Kind   Kind
	HasArg bool // ann: аргумент есть (в Python – не None)
}

// Num – значение числа (num): float() с точкой, иначе int() – int64 или *big.Int.
func (t *Token) Num() any {
	if strings.IndexByte(t.Text, '.') >= 0 {
		f, _ := strconv.ParseFloat(t.Text, 64) // вне double – ±inf, как float() Python
		return f
	}
	if len(t.Text) <= 18 {
		v, _ := strconv.ParseInt(t.Text, 10, 64)
		return v
	}
	b, _ := new(big.Int).SetString(t.Text, 10)
	if b.IsInt64() {
		return b.Int64()
	}
	return b
}

var eofTok = Token{Kind: KEOF, Key: "eof"}

// Canon – кортеж Python (вид, текст, ключ, строка).
func (t Token) Canon() any {
	switch t.Kind {
	case KNum:
		return []any{"num", t.Num(), nil, t.Line}
	case KStr, KDate:
		return []any{t.Kind.String(), t.Text, nil, t.Line}
	case KAnn:
		var a any
		if t.HasArg {
			a = t.Text
		}
		return []any{"ann", a, t.Key, t.Line}
	}
	return []any{t.Kind.String(), t.Text, t.Key, t.Line}
}

// repr – {t[1]!r} в сообщении об ошибке.
func (t *Token) repr() string {
	switch t.Kind {
	case KNum:
		switch v := t.Num().(type) {
		case int64:
			return strconv.FormatInt(v, 10)
		case *big.Int:
			return v.String()
		case float64:
			return py.FloatRepr(v)
		}
	case KAnn:
		if !t.HasArg {
			return "None"
		}
	}
	return py.ReprStr(t.Text)
}

// keywords – имя в нижнем регистре → ключ (английское имя), как _KW.
var keywords = func() map[string]string {
	m := map[string]string{}
	for key, names := range map[string]string{
		"if": "если if", "then": "тогда then", "elsif": "иначеесли elsif", "else": "иначе else",
		"endif": "конецесли endif", "for": "для for", "each": "каждого each", "in": "из in", "to": "по to",
		"do": "цикл do", "enddo": "конеццикла enddo", "while": "пока while", "procedure": "процедура procedure",
		"function": "функция function", "endprocedure": "конецпроцедуры endprocedure",
		"endfunction": "конецфункции endfunction", "return": "возврат return", "continue": "продолжить continue",
		"break": "прервать break", "and": "и and", "or": "или or", "not": "не not", "true": "истина true",
		"false": "ложь false", "undefined": "неопределено undefined", "null": "null", "new": "новый new",
		"try": "попытка try", "except": "исключение except", "endtry": "конецпопытки endtry",
		"raise": "вызватьисключение raise", "var": "перем var", "export": "экспорт export", "val": "знач val",
		"goto": "перейти goto", "async": "асинх async", "await": "ждать await",
		"addhandler": "добавитьобработчик addhandler", "removehandler": "удалитьобработчик removehandler",
	} {
		for _, n := range strings.Fields(names) {
			m[n] = key
		}
	}
	return m
}()

// isWS – [ \t\r\f\v\ufeff\u00a0] лексера.
func isWS(r rune) bool {
	return r == ' ' || r == '\t' || r == '\r' || r == '\f' || r == '\v' || r == 0xfeff || r == 0xa0
}

func isSpTabCR(c byte) bool { return c == ' ' || c == '\t' || c == '\r' }

// lineEnd – позиция ближайшего \n с i (или конец текста).
func lineEnd(s string, i int) int {
	if j := strings.IndexByte(s[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(s)
}

// identEnd – конец имени [^\W\d]\w* с позиции i; i – если имени там нет.
func identEnd(s string, i int) int {
	if i >= len(s) {
		return i
	}
	r, n := decodeAt(s, i)
	if !isIdentStart(r) {
		return i
	}
	j := i + n
	for j < len(s) {
		r, n = decodeAt(s, j)
		if !isWord(r) {
			break
		}
		j += n
	}
	return j
}

// continuation – продолжение многострочной строки с \n в позиции j: \n, пустые строки и строки-комментарии, затем
// [ \t\r]*| (то же, что \n(?:[ \t\r]*(?://[^\n]*)?\n)*[ \t\r]*\| регулярки). → позиция за «|».
func continuation(s string, j int) (int, bool) {
	k := j + 1
	for {
		m := k
		for m < len(s) && isSpTabCR(s[m]) {
			m++
		}
		if m+1 < len(s) && s[m] == '/' && s[m+1] == '/' {
			m = lineEnd(s, m)
		}
		if m < len(s) && s[m] == '\n' {
			k = m + 1
			continue
		}
		break
	}
	for k < len(s) && isSpTabCR(s[k]) {
		k++
	}
	if k < len(s) && s[k] == '|' {
		return k + 1, true
	}
	return 0, false
}

// scanStr – строковый литерал с кавычки в позиции i (группа str _LEX). Регулярка с возвратами: если строка не
// закрылась, она кончается на первой кавычке последней пары «""» (если пара была). → конец (за кавычкой).
func scanStr(s string, i int) (int, bool) {
	j, pair := i+1, -1
	for j < len(s) {
		switch s[j] {
		case '"':
			if j+1 < len(s) && s[j+1] == '"' {
				pair = j
				j += 2
				continue
			}
			return j + 1, true
		case '\n':
			k, ok := continuation(s, j)
			if !ok {
				goto fail
			}
			j = k
		default:
			j++
		}
	}
fail:
	if pair >= 0 {
		return pair + 1, true
	}
	return 0, false
}

// strval – значение строкового литерала: продолжения «|» → \n, «""» → «"», без \r.
func strval(s string) string {
	body := s[1 : len(s)-1]
	if strings.IndexByte(body, '\n') >= 0 {
		var b strings.Builder
		b.Grow(len(body))
		for i := 0; i < len(body); {
			if body[i] == '\n' {
				if k, ok := continuation(body, i); ok {
					b.WriteByte('\n')
					i = k
					continue
				}
			}
			b.WriteByte(body[i])
			i++
		}
		body = b.String()
	}
	if strings.Contains(body, `""`) {
		body = strings.ReplaceAll(body, `""`, `"`)
	}
	if strings.IndexByte(body, '\r') >= 0 {
		body = strings.ReplaceAll(body, "\r", "")
	}
	return body
}

// intMaxStrDigits – sys.int_info.default_max_str_digits: int() длиннее – ValueError.
const intMaxStrDigits = 4300

// dateDigits – литерал даты 'ГГГГММДД[ччммсс]': разделители платформа пропускает ('2020-06-01', '0001.01.01'),
// буквы – ошибка.
func dateDigits(inner string) (string, bool) {
	var b strings.Builder
	for _, r := range inner {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r != '_' && isWord(r) && !py.IsDigit(r):
			return "", false
		}
	}
	d := b.String()
	return d, len(d) >= 8 && len(d) <= 14
}

// annot – _ANN.match: &Имя[ \t]*("аргумент")? → (имя в нижнем регистре, аргумент, есть ли аргумент).
func annot(s string) (key, arg string, hasArg, ok bool) {
	if len(s) == 0 || s[0] != '&' {
		return "", "", false, false
	}
	e := identEnd(s, 1)
	if e == 1 {
		return "", "", false, false
	}
	key = lower(s[1:e])
	i := e
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && s[i] == '(' {
		j := i + 1
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j < len(s) && s[j] == '"' {
			if q := strings.IndexByte(s[j+1:], '"'); q >= 0 {
				a := s[j+1 : j+1+q]
				k := j + 1 + q + 1
				for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
					k++
				}
				if k < len(s) && s[k] == ')' {
					return key, a, true, true
				}
			}
		}
	}
	return key, "", false, true
}

// dropRunes – s[n:] Python (n символов).
func dropRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[i:]
		}
		n--
	}
	return ""
}

// ppFrame – уровень #Если: активен ли родитель, взята ли уже ветка.
type ppFrame struct{ parent, taken bool }

// Tokenize – tokenize(text, line) Python: токены (вид, текст, ключ, строка); препроцессор – по контексту «сервер и
// тонкий клиент», содержимое #Удаление вырезается. Ошибка – *Error (BslError) или *PyError.
func Tokenize(text string, line int) ([]Token, error) {
	return tokenize(make([]Token, 0, len(text)/12+4), text, line)
}

// tokPool – буферы токенов разбора: дерево токены не держит (строки в узлах – свои заголовки).
var tokPool = sync.Pool{New: func() any { return new([]Token) }}

// withTokens – f на токенах текста во взятом из tokPool буфере.
func withTokens(text string, line int, f func([]Token) error) error {
	bp := tokPool.Get().(*[]Token)
	toks, err := tokenize((*bp)[:0], text, line)
	if err == nil {
		err = f(toks)
	}
	clear(toks)
	*bp = toks[:0]
	tokPool.Put(bp)
	return err
}

func tokenize(toks []Token, text string, line int) ([]Token, error) {
	var stack []ppFrame
	active, deleting := true, 0
	for i := 0; i < len(text); {
		c := text[i]
		r, n := rune(c), 1
		if c >= utf8.RuneSelf {
			r, n = decodeAt(text, i)
		}
		switch {
		case c == '\n':
			line++
			i++
			continue
		case isWS(r):
			i += n
			for i < len(text) {
				r, n = rune(text[i]), 1
				if text[i] >= utf8.RuneSelf {
					r, n = decodeAt(text, i)
				}
				if !isWS(r) {
					break
				}
				i += n
			}
			continue
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			i = lineEnd(text, i)
			continue
		case c == '#':
			e := lineEnd(text, i)
			d := py.Strip(text[i+1 : e])
			i = e
			low := lower(d)
			w := low[:identEnd(low, 0)]
			switch {
			case w == "если" || w == "if":
				cond := active
				if cond {
					v, err := ppTrue(dropRunes(d, py.Len(w)))
					if err != nil {
						return nil, err
					}
					cond = v
				}
				stack = append(stack, ppFrame{active, cond})
				active = cond
			case (w == "иначеесли" || w == "elsif") && len(stack) > 0:
				f := &stack[len(stack)-1]
				active = f.parent && !f.taken
				if active {
					v, err := ppTrue(dropRunes(d, py.Len(w)))
					if err != nil {
						return nil, err
					}
					active = v
				}
				f.taken = f.taken || active
			case (w == "иначе" || w == "else") && len(stack) > 0:
				f := &stack[len(stack)-1]
				active = f.parent && !f.taken
				f.taken = true
			case (w == "конецесли" || w == "endif") && len(stack) > 0:
				active = stack[len(stack)-1].parent
				stack = stack[:len(stack)-1]
			case w == "удаление" || w == "delete":
				deleting++
			case w == "конецудаления" || w == "enddelete":
				deleting = max(0, deleting-1)
			}
			continue
		case c == '&':
			e := lineEnd(text, i)
			s := text[i:e]
			i = e
			if !active || deleting > 0 {
				continue
			}
			if key, arg, has, ok := annot(s); ok {
				toks = append(toks, Token{Kind: KAnn, Text: arg, Key: key, HasArg: has, Line: line})
			}
			continue
		case c == '"':
			if e, ok := scanStr(text, i); ok {
				s := text[i:e]
				i = e
				if active && deleting == 0 {
					toks = append(toks, Token{Kind: KStr, Text: strval(s), Line: line})
				}
				line += strings.Count(s, "\n")
				continue
			}
		case c == '\'':
			if q := strings.IndexAny(text[i+1:], "'\n"); q >= 0 && text[i+1+q] == '\'' {
				s := text[i : i+q+2]
				i += q + 2
				if !active || deleting > 0 {
					continue
				}
				d, ok := dateDigits(s[1 : len(s)-1])
				if !ok {
					return nil, errorf("строка %d: непонятный символ \"'\"", line)
				}
				toks = append(toks, Token{Kind: KDate, Text: d, Line: line})
				continue
			}
		case c >= '0' && c <= '9':
			j := i + 1
			for j < len(text) && text[j] >= '0' && text[j] <= '9' {
				j++
			}
			if j+1 < len(text) && text[j] == '.' && text[j+1] >= '0' && text[j+1] <= '9' {
				j += 2
				for j < len(text) && text[j] >= '0' && text[j] <= '9' {
					j++
				}
			}
			s := text[i:j]
			i = j
			if !active || deleting > 0 {
				continue
			}
			if len(s) > intMaxStrDigits && strings.IndexByte(s, '.') < 0 {
				return nil, &PyError{"ValueError", fmt.Sprintf("Exceeds the limit (%d digits) for integer string "+
					"conversion: value has %d digits; use sys.set_int_max_str_digits() to increase the limit",
					intMaxStrDigits, len(s))}
			}
			toks = append(toks, Token{Kind: KNum, Text: s, Line: line})
			continue
		case isIdentStart(r):
			j := identEnd(text, i)
			s := text[i:j]
			i = j
			if !active || deleting > 0 {
				continue
			}
			low := lower(s)
			if kw, ok := keywords[low]; ok {
				toks = append(toks, Token{Kind: KKw, Text: s, Key: kw, Line: line})
			} else {
				toks = append(toks, Token{Kind: KID, Text: s, Key: low, Line: line})
			}
			continue
		}
		// знак или непонятный символ
		k := 0
		if i+1 < len(text) && (c == '<' && (text[i+1] == '>' || text[i+1] == '=') || c == '>' && text[i+1] == '=') {
			k = 2
		} else if strings.IndexByte("-=<>+*/%()[],;.?~:", c) >= 0 {
			k = 1
		}
		if k > 0 {
			s := text[i : i+k]
			i += k
			if active && deleting == 0 {
				toks = append(toks, Token{Kind: KOp, Text: s, Key: s, Line: line})
			}
			continue
		}
		s := text[i : i+n]
		i += n
		if active && deleting == 0 {
			return nil, errorf("строка %d: непонятный символ %s", line, py.ReprStr(s))
		}
	}
	return toks, nil
}

// ---------- символы: быстрый путь для ASCII и кириллицы (то же, что py; сверено в тестах на всём Unicode) ----------

// decodeAt – символ в позиции i: ASCII и двухбайтовые (кириллица) – без вызова utf8.
func decodeAt(s string, i int) (rune, int) {
	c := s[i]
	if c < utf8.RuneSelf {
		return rune(c), 1
	}
	if c >= 0xC2 && c <= 0xDF && i+1 < len(s) && s[i+1]&0xC0 == 0x80 {
		return rune(c&0x1F)<<6 | rune(s[i+1]&0x3F), 2
	}
	return utf8.DecodeRuneInString(s[i:])
}

// isWord – \w (py.IsWord).
func isWord(r rune) bool {
	switch {
	case r < utf8.RuneSelf:
		return r == '_' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	case r >= 0x400 && r <= 0x481: // буквы кириллицы
		return true
	}
	return py.IsWord(r)
}

// isIdentStart – [^\W\d] (py.IsIdentStart).
func isIdentStart(r rune) bool {
	switch {
	case r < utf8.RuneSelf:
		return r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	case r >= 0x400 && r <= 0x481:
		return true
	}
	return py.IsIdentStart(r)
}

// lower – str.lower() (py.Lower): ASCII и кириллица U+0400–U+045F – по байтам UTF-8 (длина та же; уже в нижнем
// регистре – без копии), прочее – py.Lower.
func lower(s string) string {
	i := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				break
			}
			continue
		}
		if i+1 >= len(s) {
			return py.Lower(s)
		}
		d := s[i+1]
		switch {
		case c == 0xD0 && d >= 0x80 && d <= 0xAF: // Ѐ–Џ, А–Я
		case c == 0xD0 && d >= 0xB0 && d <= 0xBF, c == 0xD1 && d >= 0x80 && d <= 0x9F: // а–я, ѐ–џ
			i++
			continue
		default:
			return py.Lower(s)
		}
		break
	}
	if i == len(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	for ; i < len(s); i++ {
		c := s[i]
		if c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			return py.Lower(s)
		}
		d := s[i+1]
		switch {
		case c == 0xD0 && d >= 0x80 && d <= 0x8F: // Ѐ–Џ → ѐ–џ
			c, d = 0xD1, d+0x10
		case c == 0xD0 && d >= 0x90 && d <= 0x9F: // А–П → а–п
			d += 0x20
		case c == 0xD0 && d >= 0xA0 && d <= 0xAF: // Р–Я → р–я
			c, d = 0xD1, d-0x20
		case c == 0xD0 && d >= 0xB0 && d <= 0xBF, c == 0xD1 && d >= 0x80 && d <= 0x9F:
		default:
			return py.Lower(s)
		}
		b.WriteByte(c)
		b.WriteByte(d)
		i++
	}
	return b.String()
}
