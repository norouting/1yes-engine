// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт xml.etree.ElementTree Python (разбор – expat): ET.fromstring, Element (tag, attrib, text, tail, дети), find,
// findall, findtext, iter.
//
// Дерево – как у ElementTree: тег «{uri}имя» (без пространства имён – «имя»), атрибуты xmlns не попадают в attrib,
// атрибут с префиксом – «{uri}имя»; text и tail – склейка всех символьных данных (CDATA, ссылки, текст по обе
// стороны комментариев и инструкций – комментарии и инструкции в дерево не входят); переводы строк \r\n и \r –
// «\n», в значениях атрибутов \t \n \r – пробел (нормализация XML), символьные ссылки – как есть. Пустого text не
// бывает: нет данных – None, здесь – "".
//
// Ошибки разбора – те же случаи, что у expat (ParseError): несовпадающий тег, неизвестный префикс, повтор атрибута,
// недопустимый символ, «]]>» в тексте, «--» в комментарии, объявление XML не в начале, мусор после корня и т.п.
// Имена – по таблицам expat (names.go, XML 1.0 Appendix B). Не повторено (в выгрузке 1С этого нет): значения
// атрибутов по умолчанию из ATTLIST внутреннего DTD и сущности DTD с разметкой; кодировки, кроме UTF-8, ISO-8859-1,
// US-ASCII и windows-1251, – только ASCII-текст.
package etree

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	xmlURI   = "http://www.w3.org/XML/1998/namespace"
	xmlnsURI = "http://www.w3.org/2000/xmlns/"
)

// Attr – атрибут элемента (порядок – как в документе, attrib Python – dict в порядке вставки).
type Attr struct{ Name, Value string }

// Element – элемент ElementTree.
type Element struct {
	Tag      string
	Attrib   []Attr
	Text     string // "" – None
	Tail     string // "" – None
	Children []*Element
}

// Get – element.get(имя): значение и есть ли атрибут.
func (e *Element) Get(name string) (string, bool) {
	for _, a := range e.Attrib {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

// DeepCopy – copy.deepcopy(element): элемент и всё поддерево – новые.
func (e *Element) DeepCopy() *Element {
	c := &Element{Tag: e.Tag, Attrib: append([]Attr{}, e.Attrib...), Text: e.Text, Tail: e.Tail}
	if e.Children != nil {
		c.Children = make([]*Element, len(e.Children))
		for i, x := range e.Children {
			c.Children[i] = x.DeepCopy()
		}
	}
	return c
}

// Local – tag.split("}")[1] Python: часть после первой «}»; ok=false – в теге нет «}» (IndexError).
func Local(tag string) (string, bool) {
	i := strings.IndexByte(tag, '}')
	if i < 0 {
		return "", false
	}
	rest := tag[i+1:]
	if j := strings.IndexByte(rest, '}'); j >= 0 {
		rest = rest[:j]
	}
	return rest, true
}

// ParseError – xml.etree.ElementTree.ParseError (текст – как у expat: «что: line N, column M»).
type ParseError struct {
	Msg          string
	Line, Column int
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s: line %d, column %d", e.Msg, e.Line, e.Column)
}

// PyType – имя класса исключения Python.
func (e *ParseError) PyType() string { return "ParseError" }

// FromString – ET.fromstring(байты): корневой элемент или *ParseError.
func FromString(data []byte) (*Element, error) { return FromText(string(data)) }

// FromText – ET.fromstring(text.encode("utf-8")) без копии текста: строки дерева – части text.
func FromText(text string) (*Element, error) {
	s, err := decode(text)
	if err != nil {
		return nil, err
	}
	p := &parser{s: s}
	return p.document()
}

// ---------- кодировка ----------

func isS(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// decode – байты документа → текст UTF-8: BOM, кодировка из объявления XML.
func decode(s string) (string, error) {
	s = strings.TrimPrefix(s, "\ufeff")
	enc := declEncoding(s)
	switch strings.ToLower(enc) {
	case "", "utf-8":
		return s, nil
	case "utf-16", "utf-16le", "utf-16be":
		return "", errAt(s, strings.Index(s, "?>")+2, "encoding specified in XML declaration is incorrect")
	case "iso-8859-1", "latin-1", "latin1":
		return single(s, nil)
	case "windows-1251", "cp1251":
		return single(s, &cp1251)
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return "", errAt(s, i, "not well-formed (invalid token)")
		}
	}
	return s, nil
}

// declEncoding – значение encoding объявления XML в начале (без проверки остального – её делает разбор).
func declEncoding(s string) string {
	if !strings.HasPrefix(s, "<?xml") || len(s) < 6 || !(isS(s[5]) || s[5] == '?') {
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

// single – однобайтовая кодировка → UTF-8 (table nil – ISO-8859-1); байта нет в кодировке – ошибка, как у expat.
func single(s string, table *[128]rune) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case table == nil:
			b.WriteRune(rune(c))
		case table[c-0x80] < 0:
			return "", errAt(b.String(), b.Len(), "not well-formed (invalid token)")
		default:
			b.WriteRune(table[c-0x80])
		}
	}
	return b.String(), nil
}

// ---------- символы и имена ----------

// isChar – Char XML 1.0 (expat отвергает и U+FFFE, U+FFFF).
func isChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD ||
		r >= 0x10000 && r <= 0x10FFFF
}

func inTable(t [][2]rune, r rune) bool {
	i := sort.Search(len(t), func(i int) bool { return t[i][1] >= r })
	return i < len(t) && t[i][0] <= r
}

// nameASCII – имена ASCII: 1 – начало имени, 2 – символ имени.
var nameASCII = func() (t [utf8.RuneSelf]uint8) {
	for c := range utf8.RuneSelf {
		if isNameStart(rune(c)) {
			t[c] |= 1
		}
		if isNameChar(rune(c)) {
			t[c] |= 2
		}
	}
	return
}()

func isNameStart(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	}
	return inTable(nameStart, r)
}

func isNameChar(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || r == '-' || r == '.' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	}
	return inTable(nameChar, r)
}

// ---------- разбор ----------

type binding struct{ prefix, uri string }

type open struct {
	el   *Element
	raw  string // имя в документе (префикс:имя) – для конечного тега
	mark int    // глубина стека пространств имён до элемента
	kids int    // начало его детей в parser.kids
}

type rawAttr struct {
	name, value string
	at          int
}

type tagKey struct{ uri, local string }

type parser struct {
	s       string
	i       int
	ents    map[string]string // сущности внутреннего DTD
	ns      []binding
	stack   []open
	root    *Element
	last    *Element // TreeBuilder: куда пойдут данные – text последнего открытого или tail последнего закрытого
	tail    bool
	data1   string // данные одним куском – часть s без копии; со второго куска – склейка в data
	data    []byte
	multi   bool
	short   map[string]string // короткие склейки (отступы при \r\n) – одна строка на документ
	hasData bool
	doctype bool
	// выделения на весь документ: элементы, атрибуты и дети – из общих блоков (срезы с ёмкостью по длине: append
	// снаружи не заденет соседа), теги «{uri}имя» – один раз на пару
	attrs []rawAttr
	kids  []*Element // дети открытых элементов, до конечного тега
	els   []Element
	ptrs  []*Element
	attrb []Attr
	tags  map[tagKey]string
}

func errAt(s string, i int, msg string) *ParseError {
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

func (p *parser) fail(i int, msg string) error { return errAt(p.s, i, msg) }

func (p *parser) invalid(i int) error { return p.fail(i, "not well-formed (invalid token)") }

func (p *parser) has(prefix string) bool { return strings.HasPrefix(p.s[p.i:], prefix) }

func (p *parser) skipS() bool {
	start := p.i
	for p.i < len(p.s) && isS(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

// flush – TreeBuilder._flush: накопленные данные – в text последнего открытого или tail последнего закрытого.
func (p *parser) flush() {
	if !p.hasData {
		return
	}
	if p.last != nil {
		v := p.data1
		if p.multi {
			v = p.joined()
		}
		if p.tail {
			p.last.Tail = v
		} else {
			p.last.Text = v
		}
	}
	p.data1, p.multi, p.hasData = "", false, false
}

func (p *parser) joined() string {
	if len(p.data) > 64 {
		return string(p.data)
	}
	if v, ok := p.short[string(p.data)]; ok {
		return v
	}
	if p.short == nil {
		p.short = map[string]string{}
	}
	v := string(p.data)
	p.short[v] = v
	return v
}

func (p *parser) addData(s string) {
	switch {
	case s == "":
		return
	case !p.hasData:
		p.data1, p.hasData = s, true
		return
	case !p.multi:
		p.data = append(p.data[:0], p.data1...)
		p.multi = true
	}
	p.data = append(p.data, s...)
}

func (p *parser) document() (*Element, error) {
	s := p.s
	if strings.HasPrefix(s, "<?xml") && len(s) > 5 && (isS(s[5]) || s[5] == '?') {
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
func (p *parser) xmlDecl() error {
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
			if v == "" || !isASCIILetter(v[0]) ||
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

func isASCIILetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// ncname – имя без двоеточия с позиции p.i; "" – не имя.
func (p *parser) ncname() string {
	start := p.i
	for p.i < len(p.s) {
		if c := p.s[p.i]; c < utf8.RuneSelf {
			if nameASCII[c]&2 == 0 || p.i == start && nameASCII[c]&1 == 0 {
				break
			}
			p.i++
			continue
		}
		r, n := utf8.DecodeRuneInString(p.s[p.i:])
		if p.i == start && !isNameStart(r) || p.i > start && !isNameChar(r) {
			break
		}
		p.i += n
	}
	return p.s[start:p.i]
}

// qname – имя элемента или атрибута: [префикс:]имя.
func (p *parser) qname() (string, error) {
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

func (p *parser) comment() error {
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

func (p *parser) pi() error {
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
func (p *parser) checkChars(a, b int) error {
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
func (p *parser) doctypeDecl() error {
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

func (p *parser) skipDecl() error {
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

func (p *parser) entityDecl() error {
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
func (p *parser) charRefs(raw string, at int) (string, error) {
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
			r, ok := charRef(raw[i+2 : i+j])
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

// charRef – «123» или «x7B» (только строчная x, как у expat) → символ; ok=false – не Char.
func charRef(body string) (rune, bool) {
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
func (p *parser) reference() (string, error) {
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
		r, ok := charRef(p.s[p.i:j])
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
func (p *parser) text() error {
	s := p.s
	for p.i < len(s) {
		start := p.i
		for p.i < len(s) {
			c := s[p.i]
			if 0xC2 <= c && c <= 0xDF && p.i+1 < len(s) && s[p.i+1]&0xC0 == 0x80 { // U+0080..U+07FF (кириллица) – Char
				p.i += 2
				continue
			}
			if c >= utf8.RuneSelf {
				r, n := utf8.DecodeRuneInString(s[p.i:])
				if r == utf8.RuneError && n == 1 || !isChar(r) {
					break
				}
				p.i += n
				continue
			}
			if c == ']' && !p.has("]]>") {
				p.i++
				continue
			}
			if c == '<' || c == '&' || c == '\r' || c == ']' || c < 0x20 && c != '\t' && c != '\n' {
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

func (p *parser) cdata() error {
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
func (p *parser) attrValue() (string, error) {
	q := p.s[p.i]
	p.i++
	// без ссылок и пробельных символов значение – часть документа как есть
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == q {
			p.i++
			return p.s[start : p.i-1], nil
		}
		if 0xC2 <= c && c <= 0xDF && p.i+1 < len(p.s) && p.s[p.i+1]&0xC0 == 0x80 {
			p.i += 2
			continue
		}
		if c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(p.s[p.i:])
			if r == utf8.RuneError && n == 1 || !isChar(r) {
				break
			}
			p.i += n
			continue
		}
		if c < 0x20 || c == '<' || c == '&' {
			break
		}
		p.i++
	}
	var b strings.Builder
	b.WriteString(p.s[start:p.i])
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

func splitQ(raw string) (prefix, local string) {
	if i := strings.IndexByte(raw, ':'); i >= 0 {
		return raw[:i], raw[i+1:]
	}
	return "", raw
}

func (p *parser) lookup(prefix string) (string, bool) {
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
func (p *parser) startTag() error {
	tagAt := p.i
	p.i++
	raw, err := p.qname()
	if err != nil {
		return err
	}
	attrs := p.attrs[:0]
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
	p.attrs = attrs
	mark := len(p.ns)
	for _, a := range attrs {
		prefix, local := splitQ(a.name)
		switch {
		case a.name == "xmlns":
			if a.value == xmlURI || a.value == xmlnsURI {
				return p.fail(tagAt, "prefix must not be bound to one of the reserved namespace names")
			}
			p.ns = append(p.ns, binding{"", a.value})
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
			p.ns = append(p.ns, binding{local, a.value})
		}
	}
	prefix, local := splitQ(raw)
	uri, ok := p.lookup(prefix)
	if !ok {
		return p.fail(tagAt, "unbound prefix")
	}
	if len(p.els) == cap(p.els) {
		p.els = make([]Element, 0, 128)
	}
	p.els = p.els[:len(p.els)+1]
	el := &p.els[len(p.els)-1]
	el.Tag = p.tag(uri, local)
	n := 0
	for _, a := range attrs {
		if !(a.name == "xmlns" || strings.HasPrefix(a.name, "xmlns:")) {
			n++
		}
	}
	if n > 0 {
		if cap(p.attrb)-len(p.attrb) < n {
			p.attrb = make([]Attr, 0, max(256, n))
		}
		k := len(p.attrb)
		el.Attrib = p.attrb[k : k : k+n]
		p.attrb = p.attrb[:k+n]
	}
	for _, a := range attrs {
		if a.name == "xmlns" || strings.HasPrefix(a.name, "xmlns:") {
			continue
		}
		name := a.name
		if ap, al := splitQ(a.name); ap != "" {
			au, ok := p.lookup(ap)
			if !ok {
				return p.fail(tagAt, "unbound prefix")
			}
			name = p.tag(au, al)
		}
		for _, x := range el.Attrib {
			if x.Name == name {
				return p.fail(tagAt, "duplicate attribute")
			}
		}
		el.Attrib = append(el.Attrib, Attr{name, a.value})
	}
	// TreeBuilder.start (ребёнок – в kids, родителю – у его конечного тега)
	p.flush()
	if len(p.stack) > 0 {
		p.kids = append(p.kids, el)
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
	p.stack = append(p.stack, open{el, raw, mark, len(p.kids)})
	return nil
}

// tag – «{uri}имя» (без uri – имя): одна строка на пару в документе.
func (p *parser) tag(uri, local string) string {
	if uri == "" {
		return local
	}
	k := tagKey{uri, local}
	if t, ok := p.tags[k]; ok {
		return t
	}
	if p.tags == nil {
		p.tags = map[tagKey]string{}
	}
	t := "{" + uri + "}" + local
	p.tags[k] = t
	return t
}

// children – дети закрываемого элемента из kids: срез общего блока с ёмкостью по длине.
func (p *parser) children(from int) []*Element {
	xs := p.kids[from:]
	n := len(xs)
	if n == 0 {
		return nil
	}
	if cap(p.ptrs)-len(p.ptrs) < n {
		p.ptrs = make([]*Element, 0, max(512, n))
	}
	k := len(p.ptrs)
	out := p.ptrs[k : k+n : k+n]
	copy(out, xs)
	p.ptrs = p.ptrs[:k+n]
	clear(xs)
	p.kids = p.kids[:from]
	return out
}

func (p *parser) endTag() error {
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
	top.el.Children = p.children(top.kids)
	p.flush()
	p.last, p.tail = top.el, true
	return nil
}

// content – корневой элемент целиком (с позиции его «<»).
func (p *parser) content() error {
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
