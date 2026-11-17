// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package etree

// Разбор до ускорения (копия как была) – образец для TestParseAsBefore: новый разбор обязан давать то же дерево и ту
// же ошибку.

import (
	"strings"
	"unicode/utf8"
)

// refFromString – FromString до ускорения.
func refFromString(data []byte) (*Element, error) {
	s, err := refDecode(data)
	if err != nil {
		return nil, err
	}
	p := &refParser{s: s}
	return p.document()
}

func refIsS(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// refDecode – байты документа → текст UTF-8: BOM, кодировка из объявления XML.
func refDecode(data []byte) (string, error) {
	s := string(data)
	s = strings.TrimPrefix(s, "\ufeff")
	enc := refDeclEncoding(s)
	switch strings.ToLower(enc) {
	case "", "utf-8":
		return s, nil
	case "utf-16", "utf-16le", "utf-16be":
		return "", refErrAt(s, strings.Index(s, "?>")+2, "encoding specified in XML declaration is incorrect")
	case "iso-8859-1", "latin-1", "latin1":
		return refSingle(s, nil)
	case "windows-1251", "cp1251":
		return refSingle(s, &cp1251)
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return "", refErrAt(s, i, "not well-formed (invalid token)")
		}
	}
	return s, nil
}

// refDeclEncoding – значение encoding объявления XML в начале (без проверки остального – её делает разбор).
func refDeclEncoding(s string) string {
	if !strings.HasPrefix(s, "<?xml") || len(s) < 6 || !(refIsS(s[5]) || s[5] == '?') {
		return ""
	}
	end := strings.Index(s, "?>")
	if end < 0 {
		return ""
	}
	d := s[:end]
	i := strings.Index(d, "encoding")
	if i < 0 {
		return ""
	}
	d = strings.TrimLeft(d[i+len("encoding"):], " \t\r\n")
	if !strings.HasPrefix(d, "=") {
		return ""
	}
	d = strings.TrimLeft(d[1:], " \t\r\n")
	if d == "" || d[0] != '"' && d[0] != '\'' {
		return ""
	}
	if j := strings.IndexByte(d[1:], d[0]); j >= 0 {
		return d[1 : j+1]
	}
	return ""
}

// refSingle – однобайтовая кодировка → UTF-8 (table nil – ISO-8859-1); байта нет в кодировке – ошибка, как у expat.
func refSingle(s string, table *[128]rune) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case table == nil:
			b.WriteRune(rune(c))
		case table[c-0x80] < 0:
			return "", refErrAt(b.String(), b.Len(), "not well-formed (invalid token)")
		default:
			b.WriteRune(table[c-0x80])
		}
	}
	return b.String(), nil
}

// ---------- разбор ----------

type refBinding struct{ prefix, uri string }

type refOpen struct {
	el   *Element
	raw  string // имя в документе (префикс:имя) – для конечного тега
	mark int    // глубина стека пространств имён до элемента
}

type refParser struct {
	s       string
	i       int
	ents    map[string]string // сущности внутреннего DTD
	ns      []refBinding
	stack   []refOpen
	root    *Element
	last    *Element // TreeBuilder: куда пойдут данные – text последнего открытого или tail последнего закрытого
	tail    bool
	data    strings.Builder
	hasData bool
	doctype bool
}

func refErrAt(s string, i int, msg string) *ParseError {
	if i > len(s) {
		i = len(s)
	}
	if i < 0 {
		i = 0
	}
	line := 1 + strings.Count(s[:i], "\n")
	col := utf8.RuneCountInString(s[strings.LastIndexByte(s[:i], '\n')+1 : i])
	return &ParseError{Msg: msg, Line: line, Column: col}
}

func (p *refParser) fail(i int, msg string) error { return refErrAt(p.s, i, msg) }

func (p *refParser) invalid(i int) error { return p.fail(i, "not well-formed (invalid token)") }

func (p *refParser) has(prefix string) bool { return strings.HasPrefix(p.s[p.i:], prefix) }

func (p *refParser) skipS() bool {
	start := p.i
	for p.i < len(p.s) && refIsS(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

// flush – TreeBuilder._flush: накопленные данные – в text последнего открытого или tail последнего закрытого.
func (p *refParser) flush() {
	if !p.hasData {
		return
	}
	if p.last != nil {
		if p.tail {
			p.last.Tail = p.data.String()
		} else {
			p.last.Text = p.data.String()
		}
	}
	p.data.Reset()
	p.hasData = false
}

func (p *refParser) addData(s string) {
	if s == "" {
		return
	}
	p.data.WriteString(s)
	p.hasData = true
}

func (p *refParser) document() (*Element, error) {
	s := p.s
	if strings.HasPrefix(s, "<?xml") && len(s) > 5 && (refIsS(s[5]) || s[5] == '?') {
		if err := p.xmlDecl(); err != nil {
			return nil, err
		}
	}
	// пролог: пробелы, комментарии, инструкции, DOCTYPE
	for p.root == nil {
		p.skipS()
		switch {
		case p.i >= len(s):
			return nil, p.fail(p.i, "no element found")
		case p.has("<!--"):
			if err := p.comment(); err != nil {
				return nil, err
			}
		case p.has("<?"):
			if err := p.pi(); err != nil {
				return nil, err
			}
		case p.has("<!DOCTYPE"):
			if p.doctype {
				return nil, p.fail(p.i, "syntax error")
			}
			p.doctype = true
			if err := p.doctypeDecl(); err != nil {
				return nil, err
			}
		case s[p.i] == '<':
			if err := p.content(); err != nil {
				return nil, err
			}
		default:
			return nil, p.invalid(p.i)
		}
	}
	// после корня: только пробелы, комментарии и инструкции
	for {
		p.skipS()
		switch {
		case p.i >= len(s):
			return p.root, nil
		case p.has("<!--"):
			if err := p.comment(); err != nil {
				return nil, err
			}
		case p.has("<?"):
			if err := p.pi(); err != nil {
				return nil, err
			}
		default:
			return nil, p.fail(p.i, "junk after document element")
		}
	}
}

// xmlDecl – <?xml version=... encoding=... standalone=... ?> в самом начале.
func (p *refParser) xmlDecl() error {
	start := p.i
	p.i += 5
	end := strings.Index(p.s[p.i:], "?>")
	if end < 0 {
		return p.fail(start, "unclosed token")
	}
	end += p.i
	bad := func() error { return p.fail(start+5, "XML declaration not well-formed") }
	seen := 0
	for _, want := range []string{"version", "encoding", "standalone"} {
		at := p.i
		if !p.skipS() {
			break
		}
		if !p.has(want) {
			p.i = at
			if want == "version" {
				return bad()
			}
			continue
		}
		p.i += len(want)
		p.skipS()
		if !p.has("=") {
			return bad()
		}
		p.i++
		p.skipS()
		if p.i >= end || p.s[p.i] != '"' && p.s[p.i] != '\'' {
			return bad()
		}
		q := p.s[p.i]
		j := strings.IndexByte(p.s[p.i+1:end], q)
		if j < 0 {
			return bad()
		}
		v := p.s[p.i+1 : p.i+1+j]
		p.i += j + 2
		switch want {
		case "version":
			if v == "" || strings.Trim(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:-") != "" {
				return bad()
			}
		case "encoding":
			if v == "" || !refIsASCIILetter(v[0]) ||
				strings.Trim(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") != "" {
				return bad()
			}
		case "standalone":
			if v != "yes" && v != "no" {
				return bad()
			}
		}
		seen++
	}
	if seen == 0 {
		return bad()
	}
	p.skipS()
	if p.i != end {
		return bad()
	}
	p.i = end + 2
	return nil
}

func refIsASCIILetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// ncname – имя без двоеточия с позиции p.i; "" – не имя.
func (p *refParser) ncname() string {
	start := p.i
	for p.i < len(p.s) {
		r, n := rune(p.s[p.i]), 1
		if r >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(p.s[p.i:])
		}
		if p.i == start && !isNameStart(r) || p.i > start && !isNameChar(r) {
			break
		}
		p.i += n
	}
	return p.s[start:p.i]
}

// qname – имя элемента или атрибута: [префикс:]имя.
func (p *refParser) qname() (string, error) {
	start := p.i
	if p.ncname() == "" {
		return "", p.invalid(p.i)
	}
	if p.i < len(p.s) && p.s[p.i] == ':' {
		p.i++
		if p.ncname() == "" {
			return "", p.invalid(p.i)
		}
		if p.i < len(p.s) && p.s[p.i] == ':' {
			return "", p.invalid(p.i)
		}
	}
	return p.s[start:p.i], nil
}

func (p *refParser) comment() error {
	start := p.i
	p.i += 4
	for {
		j := strings.Index(p.s[p.i:], "--")
		if j < 0 {
			return p.fail(start, "unclosed token")
		}
		if err := p.checkChars(p.i, p.i+j); err != nil {
			return err
		}
		p.i += j
		if !p.has("-->") {
			return p.invalid(p.i)
		}
		p.i += 3
		return nil
	}
}

func (p *refParser) pi() error {
	start := p.i
	p.i += 2
	at := p.i
	target := p.ncname()
	if target == "" {
		return p.invalid(p.i)
	}
	if strings.EqualFold(target, "xml") {
		if target == "xml" {
			return p.fail(start, "XML or text declaration not at start of entity")
		}
		return p.invalid(at + len(target))
	}
	if p.has("?>") {
		p.i += 2
		return nil
	}
	if !p.skipS() {
		return p.invalid(p.i)
	}
	j := strings.Index(p.s[p.i:], "?>")
	if j < 0 {
		return p.fail(start, "unclosed token")
	}
	if err := p.checkChars(p.i, p.i+j); err != nil {
		return err
	}
	p.i += j + 2
	return nil
}

// checkChars – все символы s[a:b] – Char XML.
func (p *refParser) checkChars(a, b int) error {
	for i := a; i < b; {
		c := p.s[i]
		if c < utf8.RuneSelf {
			if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
				return p.invalid(i)
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(p.s[i:])
		if r == utf8.RuneError && n == 1 || !isChar(r) {
			return p.invalid(i)
		}
		i += n
	}
	return nil
}

// doctypeDecl – <!DOCTYPE имя [внешний id] [внутреннее подмножество]>: из подмножества берутся только сущности.
func (p *refParser) doctypeDecl() error {
	start := p.i
	p.i += len("<!DOCTYPE")
	if !p.skipS() {
		return p.invalid(p.i)
	}
	if _, err := p.qname(); err != nil {
		return err
	}
	p.skipS()
	for p.i < len(p.s) && p.s[p.i] != '[' && p.s[p.i] != '>' {
		if q := p.s[p.i]; q == '"' || q == '\'' {
			j := strings.IndexByte(p.s[p.i+1:], q)
			if j < 0 {
				return p.fail(start, "unclosed token")
			}
			p.i += j + 2
			continue
		}
		p.i++
	}
	if p.i < len(p.s) && p.s[p.i] == '[' {
		p.i++
		for {
			p.skipS()
			switch {
			case p.i >= len(p.s):
				return p.fail(start, "unclosed token")
			case p.s[p.i] == ']':
				p.i++
				p.skipS()
				goto end
			case p.has("<!--"):
				if err := p.comment(); err != nil {
					return err
				}
			case p.has("<?"):
				if err := p.pi(); err != nil {
					return err
				}
			case p.has("<!ENTITY"):
				if err := p.entityDecl(); err != nil {
					return err
				}
			case p.has("<!"):
				if err := p.skipDecl(); err != nil {
					return err
				}
			case p.s[p.i] == '%':
				j := strings.IndexByte(p.s[p.i:], ';')
				if j < 0 {
					return p.invalid(p.i)
				}
				p.i += j + 1
			default:
				return p.fail(p.i, "syntax error")
			}
		}
	}
end:
	if p.i >= len(p.s) || p.s[p.i] != '>' {
		return p.fail(p.i, "syntax error")
	}
	p.i++
	return nil
}

func (p *refParser) skipDecl() error {
	start := p.i
	for p.i < len(p.s) {
		switch c := p.s[p.i]; c {
		case '"', '\'':
			j := strings.IndexByte(p.s[p.i+1:], c)
			if j < 0 {
				return p.fail(start, "unclosed token")
			}
			p.i += j + 2
		case '>':
			p.i++
			return nil
		default:
			p.i++
		}
	}
	return p.fail(start, "unclosed token")
}

func (p *refParser) entityDecl() error {
	start := p.i
	p.i += len("<!ENTITY")
	p.skipS()
	if p.has("%") { // параметрическая сущность – не нужна
		p.i = start
		return p.skipDecl()
	}
	name := p.ncname()
	p.skipS()
	if name == "" || p.i >= len(p.s) || p.s[p.i] != '"' && p.s[p.i] != '\'' {
		p.i = start
		return p.skipDecl()
	}
	q := p.s[p.i]
	j := strings.IndexByte(p.s[p.i+1:], q)
	if j < 0 {
		return p.fail(start, "unclosed token")
	}
	raw := p.s[p.i+1 : p.i+1+j]
	p.i += j + 2
	val, err := p.charRefs(raw, p.i)
	if err != nil {
		return err
	}
	if p.ents == nil {
		p.ents = map[string]string{}
	}
	if _, ok := p.ents[name]; !ok { // первое объявление действует
		p.ents[name] = val
	}
	p.skipS()
	if !p.has(">") {
		return p.fail(p.i, "syntax error")
	}
	p.i++
	return nil
}

// charRefs – символьные ссылки в значении сущности DTD (раскрываются при объявлении).
func (p *refParser) charRefs(raw string, at int) (string, error) {
	if !strings.Contains(raw, "&#") {
		return raw, nil
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		if strings.HasPrefix(raw[i:], "&#") {
			j := strings.IndexByte(raw[i:], ';')
			if j < 0 {
				return "", p.invalid(at)
			}
			r, ok := refCharRef(raw[i+2 : i+j])
			if !ok {
				return "", p.fail(at, "reference to invalid character number")
			}
			b.WriteRune(r)
			i += j + 1
			continue
		}
		b.WriteByte(raw[i])
		i++
	}
	return b.String(), nil
}

// refCharRef – «123» или «x7B» (только строчная x, как у expat) → символ; ok=false – не Char.
func refCharRef(body string) (rune, bool) {
	var v int64
	if strings.HasPrefix(body, "x") {
		if len(body) == 1 {
			return 0, false
		}
		for _, c := range body[1:] {
			var d int64
			switch {
			case '0' <= c && c <= '9':
				d = int64(c - '0')
			case 'a' <= c && c <= 'f':
				d = int64(c-'a') + 10
			case 'A' <= c && c <= 'F':
				d = int64(c-'A') + 10
			default:
				return -1, false
			}
			if v = v*16 + d; v > 0x10FFFF {
				v = 0x110000
			}
		}
	} else {
		if body == "" {
			return -1, false
		}
		for _, c := range body {
			if c < '0' || c > '9' {
				return -1, false
			}
			if v = v*10 + int64(c-'0'); v > 0x10FFFF {
				v = 0x110000
			}
		}
	}
	r := rune(v)
	return r, isChar(r)
}

// reference – ссылка с позиции p.i («&»): раскрытый текст.
func (p *refParser) reference() (string, error) {
	start := p.i
	p.i++
	if p.has("#") {
		p.i++
		j := p.i
		for j < len(p.s) && (p.s[j] >= '0' && p.s[j] <= '9' || p.s[j] == 'x' && j == p.i ||
			p.s[p.i] == 'x' && (p.s[j] >= 'a' && p.s[j] <= 'f' || p.s[j] >= 'A' && p.s[j] <= 'F')) {
			j++
		}
		if j >= len(p.s) || p.s[j] != ';' || j == p.i || p.s[p.i] == 'x' && j == p.i+1 {
			return "", p.invalid(j)
		}
		r, ok := refCharRef(p.s[p.i:j])
		if !ok {
			return "", p.fail(start, "reference to invalid character number")
		}
		p.i = j + 1
		return string(r), nil
	}
	name := p.ncname()
	if name == "" || p.i >= len(p.s) || p.s[p.i] != ';' {
		return "", p.invalid(p.i)
	}
	p.i++
	switch name {
	case "lt":
		return "<", nil
	case "gt":
		return ">", nil
	case "amp":
		return "&", nil
	case "apos":
		return "'", nil
	case "quot":
		return "\"", nil
	}
	if v, ok := p.ents[name]; ok {
		if strings.ContainsAny(v, "<&") {
			return "", p.fail(start, "сущность DTD с разметкой не поддержана")
		}
		return v, nil
	}
	return "", p.fail(start, "undefined entity")
}

// text – символьные данные с позиции p.i до «<» (ссылки раскрываются, \r\n и \r – \n).
func (p *refParser) text() error {
	s := p.s
	for p.i < len(s) {
		start := p.i
		for p.i < len(s) {
			c := s[p.i]
			if c == '<' || c == '&' || c == '\r' || c == ']' || c >= utf8.RuneSelf || c < 0x20 && c != '\t' && c != '\n' {
				break
			}
			p.i++
		}
		p.addData(s[start:p.i])
		if p.i >= len(s) {
			return nil
		}
		switch c := s[p.i]; {
		case c == '<':
			return nil
		case c == '&':
			v, err := p.reference()
			if err != nil {
				return err
			}
			p.addData(v)
		case c == '\r':
			p.addData("\n")
			p.i++
			if p.i < len(s) && s[p.i] == '\n' {
				p.i++
			}
		case c == ']':
			if p.has("]]>") {
				return p.invalid(p.i)
			}
			p.addData("]")
			p.i++
		case c < 0x20:
			return p.invalid(p.i)
		default:
			r, n := utf8.DecodeRuneInString(s[p.i:])
			if r == utf8.RuneError && n == 1 || !isChar(r) {
				return p.invalid(p.i)
			}
			p.addData(s[p.i : p.i+n])
			p.i += n
		}
	}
	return nil
}

func (p *refParser) cdata() error {
	start := p.i
	p.i += len("<![CDATA[")
	j := strings.Index(p.s[p.i:], "]]>")
	if j < 0 {
		return p.fail(start, "unclosed CDATA section")
	}
	if err := p.checkChars(p.i, p.i+j); err != nil {
		return err
	}
	body := p.s[p.i : p.i+j]
	if strings.IndexByte(body, '\r') >= 0 {
		body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	}
	p.addData(body)
	p.i += j + 3
	return nil
}

// attrValue – значение атрибута в кавычках: ссылки раскрыты, \t \n \r (и \r\n) – пробел.
func (p *refParser) attrValue() (string, error) {
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return "", p.fail(p.i, "unclosed token")
		}
		c := p.s[p.i]
		switch {
		case c == q:
			p.i++
			return b.String(), nil
		case c == '<':
			return "", p.invalid(p.i)
		case c == '&':
			v, err := p.reference()
			if err != nil {
				return "", err
			}
			b.WriteString(v)
		case c == '\r':
			b.WriteByte(' ')
			p.i++
			if p.i < len(p.s) && p.s[p.i] == '\n' {
				p.i++
			}
		case c == '\n' || c == '\t':
			b.WriteByte(' ')
			p.i++
		case c < 0x20:
			return "", p.invalid(p.i)
		case c < utf8.RuneSelf:
			b.WriteByte(c)
			p.i++
		default:
			r, n := utf8.DecodeRuneInString(p.s[p.i:])
			if r == utf8.RuneError && n == 1 || !isChar(r) {
				return "", p.invalid(p.i)
			}
			b.WriteString(p.s[p.i : p.i+n])
			p.i += n
		}
	}
}

func refSplitQ(raw string) (prefix, local string) {
	if i := strings.IndexByte(raw, ':'); i >= 0 {
		return raw[:i], raw[i+1:]
	}
	return "", raw
}

func (p *refParser) lookup(prefix string) (string, bool) {
	if prefix == "xml" {
		return xmlURI, true
	}
	for k := len(p.ns) - 1; k >= 0; k-- {
		if p.ns[k].prefix == prefix {
			return p.ns[k].uri, true
		}
	}
	return "", prefix == ""
}

// startTag – <имя атрибуты> или <имя/>: элемент в дерево, пространства имён.
func (p *refParser) startTag() error {
	tagAt := p.i
	p.i++
	raw, err := p.qname()
	if err != nil {
		return err
	}
	type rawAttr struct {
		name, value string
		at          int
	}
	var attrs []rawAttr
	empty := false
	for {
		ws := p.skipS()
		if p.i >= len(p.s) {
			return p.fail(tagAt, "unclosed token")
		}
		if p.has("/>") {
			p.i += 2
			empty = true
			break
		}
		if p.s[p.i] == '>' {
			p.i++
			break
		}
		if !ws {
			return p.invalid(p.i)
		}
		at := p.i
		name, err := p.qname()
		if err != nil {
			return err
		}
		p.skipS()
		if !p.has("=") {
			return p.invalid(p.i)
		}
		p.i++
		p.skipS()
		if p.i >= len(p.s) || p.s[p.i] != '"' && p.s[p.i] != '\'' {
			return p.invalid(p.i)
		}
		v, err := p.attrValue()
		if err != nil {
			return err
		}
		for _, a := range attrs {
			if a.name == name {
				return p.fail(at, "duplicate attribute")
			}
		}
		attrs = append(attrs, rawAttr{name, v, at})
	}
	mark := len(p.ns)
	for _, a := range attrs {
		prefix, local := refSplitQ(a.name)
		switch {
		case a.name == "xmlns":
			if a.value == xmlURI || a.value == xmlnsURI {
				return p.fail(tagAt, "prefix must not be bound to one of the reserved namespace names")
			}
			p.ns = append(p.ns, refBinding{"", a.value})
		case prefix == "xmlns":
			switch {
			case local == "xmlns":
				return p.fail(tagAt, "reserved prefix (xmlns) must not be declared or undeclared")
			case local == "xml" && a.value != xmlURI:
				return p.fail(tagAt, "reserved prefix (xml) must not be undeclared or bound to another namespace name")
			case local != "xml" && (a.value == xmlURI || a.value == xmlnsURI):
				return p.fail(tagAt, "prefix must not be bound to one of the reserved namespace names")
			case a.value == "":
				return p.fail(tagAt, "must not undeclare prefix")
			}
			p.ns = append(p.ns, refBinding{local, a.value})
		}
	}
	prefix, local := refSplitQ(raw)
	uri, ok := p.lookup(prefix)
	if !ok {
		return p.fail(tagAt, "unbound prefix")
	}
	el := &Element{Tag: local}
	if uri != "" {
		el.Tag = "{" + uri + "}" + local
	}
	for _, a := range attrs {
		if a.name == "xmlns" || strings.HasPrefix(a.name, "xmlns:") {
			continue
		}
		name := a.name
		if ap, al := refSplitQ(a.name); ap != "" {
			au, ok := p.lookup(ap)
			if !ok {
				return p.fail(tagAt, "unbound prefix")
			}
			name = "{" + au + "}" + al
		}
		for _, x := range el.Attrib {
			if x.Name == name {
				return p.fail(tagAt, "duplicate attribute")
			}
		}
		el.Attrib = append(el.Attrib, Attr{name, a.value})
	}
	// TreeBuilder.start
	p.flush()
	if n := len(p.stack); n > 0 {
		parent := p.stack[n-1].el
		parent.Children = append(parent.Children, el)
	} else {
		p.root = el
	}
	p.last, p.tail = el, false
	if empty {
		p.ns = p.ns[:mark]
		p.flush()
		p.tail = true
		return nil
	}
	p.stack = append(p.stack, refOpen{el, raw, mark})
	return nil
}

func (p *refParser) endTag() error {
	at := p.i
	p.i += 2
	raw, err := p.qname()
	if err != nil {
		return err
	}
	p.skipS()
	if !p.has(">") {
		return p.invalid(p.i)
	}
	p.i++
	top := p.stack[len(p.stack)-1]
	if raw != top.raw {
		return p.fail(at+2, "mismatched tag")
	}
	p.stack = p.stack[:len(p.stack)-1]
	p.ns = p.ns[:top.mark]
	p.flush()
	p.last, p.tail = top.el, true
	return nil
}

// content – корневой элемент целиком (с позиции его «<»).
func (p *refParser) content() error {
	if err := p.startTag(); err != nil {
		return err
	}
	for len(p.stack) > 0 {
		if err := p.text(); err != nil {
			return err
		}
		switch {
		case p.i >= len(p.s):
			return p.fail(p.i, "no element found")
		case p.has("</"):
			if err := p.endTag(); err != nil {
				return err
			}
		case p.has("<!--"):
			if err := p.comment(); err != nil {
				return err
			}
		case p.has("<![CDATA["):
			if err := p.cdata(); err != nil {
				return err
			}
		case p.has("<?"):
			if err := p.pi(); err != nil {
				return err
			}
		default:
			if err := p.startTag(); err != nil {
				return err
			}
		}
	}
	return nil
}
