// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package canon

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
)

// ParsePy – json.loads(s) Python для текста s: NaN, Infinity, -Infinity; число вне double – ±inf; повтор ключа –
// последнее значение на месте первого (dict); BOM в начале и управляющие символы в строке – ошибка; пробелы – только
// « \t\n\r». Ошибка – py.Exc JSONDecodeError. Одиночный суррогат \ud800 в строке Go не хранит – U+FFFD.
func ParsePy(s string) (any, error) {
	if !utf8.ValidString(s) { // текст из байтов: декодер (read_text, decode) падает раньше json.loads
		return nil, py.UTF8Error([]byte(s))
	}
	if strings.HasPrefix(s, "\xef\xbb\xbf") {
		return nil, py.Raise("JSONDecodeError", "Unexpected UTF-8 BOM (decode using utf-8-sig): line 1 column 1 (char 0)")
	}
	p := &loads{s: s}
	p.ws()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i != len(s) {
		return nil, p.fail("Extra data")
	}
	return v, nil
}

type loads struct {
	s string
	i int
}

func (p *loads) fail(msg string) error { return p.failAt(msg, p.i) }

// failAt – JSONDecodeError «msg: line L column C (char N)» в байте at: позиции – в символах, строка и колонка – от 1.
func (p *loads) failAt(msg string, at int) error {
	pos := utf8.RuneCountInString(p.s[:at])
	nl := strings.LastIndexByte(p.s[:at], '\n')
	line, col := strings.Count(p.s[:at], "\n")+1, pos+1
	if nl >= 0 {
		col = pos - utf8.RuneCountInString(p.s[:nl])
	}
	return py.Raise("JSONDecodeError", "%s: line %d column %d (char %d)", msg, line, col, pos)
}

func (p *loads) ws() {
	for p.i < len(p.s) && strings.IndexByte(" \t\n\r", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *loads) lit(w string) bool {
	if strings.HasPrefix(p.s[p.i:], w) {
		p.i += len(w)
		return true
	}
	return false
}

func (p *loads) value() (any, error) {
	if p.i >= len(p.s) {
		return nil, p.fail("Expecting value")
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		p.i++
		return p.str()
	case p.lit("null"):
		return nil, nil
	case p.lit("true"):
		return true, nil
	case p.lit("false"):
		return false, nil
	case p.lit("NaN"):
		return math.NaN(), nil
	case p.lit("Infinity"):
		return math.Inf(1), nil
	case p.lit("-Infinity"):
		return math.Inf(-1), nil
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	return nil, p.fail("Expecting value")
}

func digits(s string, i int) int {
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

// number – (-?(?:0|[1-9][0-9]*))(\.[0-9]+)?([eE][-+]?[0-9]+)? json.scanner: целое – int, иначе float.
func (p *loads) number() (any, error) {
	st, i := p.i, p.i
	if p.s[i] == '-' {
		i++
	}
	switch {
	case i < len(p.s) && p.s[i] == '0':
		i++
	case i < len(p.s) && p.s[i] >= '1' && p.s[i] <= '9':
		i = digits(p.s, i)
	default:
		return nil, p.fail("Expecting value")
	}
	isFloat := false
	if i+1 < len(p.s) && p.s[i] == '.' && p.s[i+1] >= '0' && p.s[i+1] <= '9' {
		i, isFloat = digits(p.s, i+1), true
	}
	if i < len(p.s) && (p.s[i] == 'e' || p.s[i] == 'E') {
		j := i + 1
		if j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		if k := digits(p.s, j); k > j {
			i, isFloat = k, true
		}
	}
	p.i = i
	text := p.s[st:i]
	if isFloat {
		f, err := strconv.ParseFloat(text, 64) // вне double – ±inf или 0, как float() Python
		if ne, ok := err.(*strconv.NumError); err != nil && (!ok || ne.Err != strconv.ErrRange) {
			return nil, p.fail("Expecting value")
		}
		return f, nil
	}
	if n := len(strings.TrimPrefix(text, "-")); n > 4300 { // int(): предел длины – ValueError мимо JSONDecodeError
		return nil, py.Raise("ValueError", "Exceeds the limit (4300 digits) for integer string conversion: value has "+
			"%d digits; use sys.set_int_max_str_digits() to increase the limit", n)
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return n, nil
	}
	b, _ := new(big.Int).SetString(text, 10)
	return b, nil
}

func hex4(s string) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	n, err := strconv.ParseUint(s[:4], 16, 32)
	return rune(n), err == nil
}

func (p *loads) str() (string, error) {
	begin := p.i - 1 // открывающая кавычка: позиция «Unterminated string starting at»
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return "", p.failAt("Unterminated string starting at", begin)
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return b.String(), nil
		case c < 0x20:
			return "", p.fail("Invalid control character at")
		case c != '\\':
			j := p.i
			for j < len(p.s) && p.s[j] != '"' && p.s[j] != '\\' && p.s[j] >= 0x20 {
				j++
			}
			b.WriteString(p.s[p.i:j])
			p.i = j
			continue
		}
		if p.i+1 >= len(p.s) {
			return "", p.failAt("Unterminated string starting at", begin)
		}
		esc, e := p.i, p.s[p.i+1]
		p.i += 2
		switch e {
		case '"', '\\', '/':
			b.WriteByte(e)
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			r, ok := hex4(p.s[p.i:])
			if !ok || p.i+4 >= len(p.s) { // после 4 цифр нужен ещё символ: иначе – ошибка у «u», как _json.c
				return "", p.failAt("Invalid \\uXXXX escape", esc+1)
			}
			p.i += 4
			if utf16.IsSurrogate(r) && r < 0xDC00 && p.i+6 < len(p.s) && strings.HasPrefix(p.s[p.i:], "\\u") {
				if r2, ok := hex4(p.s[p.i+2:]); ok && r2 >= 0xDC00 && r2 <= 0xDFFF {
					r = utf16.DecodeRune(r, r2)
					p.i += 6
				}
			}
			b.WriteRune(r) // одиночный суррогат – U+FFFD
		default:
			return "", p.failAt("Invalid \\escape", esc)
		}
	}
}

func (p *loads) array() (any, error) {
	p.i++
	out := []any{}
	p.ws()
	if p.lit("]") {
		return out, nil
	}
	for {
		p.ws()
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		p.ws()
		switch {
		case p.lit("]"):
			return out, nil
		case p.lit(","):
			comma := p.i - 1
			if p.ws(); strings.HasPrefix(p.s[p.i:], "]") {
				return nil, p.failAt("Illegal trailing comma before end of array", comma)
			}
		default:
			return nil, p.fail("Expecting ',' delimiter")
		}
	}
}

func (p *loads) object() (any, error) {
	p.i++
	out := Obj{}
	idx := map[string]int{}
	p.ws()
	if p.lit("}") {
		return out, nil
	}
	for {
		p.ws()
		if !p.lit(`"`) {
			return nil, p.fail("Expecting property name enclosed in double quotes")
		}
		k, err := p.str()
		if err != nil {
			return nil, err
		}
		p.ws()
		if !p.lit(":") {
			return nil, p.fail("Expecting ':' delimiter")
		}
		p.ws()
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		if i, ok := idx[k]; ok {
			out[i].V = v
		} else {
			idx[k] = len(out)
			out = append(out, KV{k, v})
		}
		p.ws()
		switch {
		case p.lit("}"):
			return out, nil
		case p.lit(","):
			comma := p.i - 1
			if p.ws(); strings.HasPrefix(p.s[p.i:], "}") {
				return nil, p.failAt("Illegal trailing comma before end of object", comma)
			}
		default:
			return nil, p.fail("Expecting ',' delimiter")
		}
	}
}
