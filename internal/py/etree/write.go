// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт xml.etree.ElementTree Python 3.13: register_namespace, tostring(encoding="unicode") (_namespaces,
// _serialize_xml, _escape_cdata, _escape_attrib), Element.remove, SubElement
package etree

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
)

// nsMap – _namespace_map: uri → префикс, общий на процесс (register_namespace правит его, как у Python).
var nsMap = struct {
	sync.Mutex
	keys []string
	m    map[string]string
}{m: map[string]string{}}

func init() {
	for _, kv := range [][2]string{
		{"http://www.w3.org/XML/1998/namespace", "xml"},
		{"http://www.w3.org/1999/xhtml", "html"},
		{"http://www.w3.org/1999/02/22-rdf-syntax-ns#", "rdf"},
		{"http://schemas.xmlsoap.org/wsdl/", "wsdl"},
		{"http://www.w3.org/2001/XMLSchema", "xs"},
		{"http://www.w3.org/2001/XMLSchema-instance", "xsi"},
		{"http://purl.org/dc/elements/1.1/", "dc"},
	} {
		nsMap.keys = append(nsMap.keys, kv[0])
		nsMap.m[kv[0]] = kv[1]
	}
}

// reserved – re.match(r"ns\d+$", prefix): «ns», цифры (Unicode), конец или «\n» в конце.
func reserved(prefix string) bool {
	rest, ok := strings.CutPrefix(prefix, "ns")
	if !ok {
		return false
	}
	rest = strings.TrimSuffix(rest, "\n")
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if !py.IsDigit(r) {
			return false
		}
	}
	return true
}

// RegisterNamespace – ET.register_namespace(prefix, uri): префикс вида nsN – ValueError (ok=false).
func RegisterNamespace(prefix, uri string) bool {
	if reserved(prefix) {
		return false
	}
	nsMap.Lock()
	defer nsMap.Unlock()
	keep := nsMap.keys[:0]
	for _, k := range nsMap.keys {
		if k == uri || nsMap.m[k] == prefix {
			delete(nsMap.m, k)
			continue
		}
		keep = append(keep, k)
	}
	nsMap.keys = append(keep, uri)
	nsMap.m[uri] = prefix
	return true
}

// Set – element.set(имя, значение): атрибут на месте или в конец.
func (e *Element) Set(name, value string) {
	for i := range e.Attrib {
		if e.Attrib[i].Name == name {
			e.Attrib[i].Value = value
			return
		}
	}
	e.Attrib = append(e.Attrib, Attr{name, value})
}

// Remove – element.remove(child): по тождеству; нет – false (ValueError у Python).
func (e *Element) Remove(c *Element) bool {
	for i, x := range e.Children {
		if x == c {
			e.Children = slices.Delete(e.Children, i, i+1)
			return true
		}
	}
	return false
}

// Insert – element.insert(i, child) (индекс – как list.insert).
func (e *Element) Insert(i int, c *Element) {
	n := len(e.Children)
	if i < 0 {
		i = max(0, i+n)
	}
	i = min(i, n)
	e.Children = slices.Insert(e.Children, i, c)
}

// SubElement – ET.SubElement(parent, tag, attrib).
func SubElement(parent *Element, tag string, attrib ...Attr) *Element {
	c := &Element{Tag: tag, Attrib: append([]Attr{}, attrib...)}
	parent.Children = append(parent.Children, c)
	return c
}

// ToString – ET.tostring(root, encoding="unicode"): префиксы – из _namespace_map, иначе ns0, ns1...
func ToString(root *Element) string {
	nsMap.Lock()
	known := make(map[string]string, len(nsMap.m))
	for k, v := range nsMap.m {
		known[k] = v
	}
	nsMap.Unlock()
	qnames := map[string]string{}
	namespaces := map[string]string{}
	var order []string // uri в порядке добавления (len(namespaces) – номер nsN)
	addQName := func(q string) {
		if strings.HasPrefix(q, "{") {
			i := strings.LastIndexByte(q, '}')
			uri, tag := q[1:i], q[i+1:]
			prefix, ok := namespaces[uri]
			if !ok {
				p, ok2 := known[uri]
				if !ok2 {
					p = "ns" + strconv.Itoa(len(namespaces))
				}
				prefix = p
				if prefix != "xml" {
					namespaces[uri] = prefix
					order = append(order, uri)
				}
			}
			if prefix != "" {
				qnames[q] = prefix + ":" + tag
			} else {
				qnames[q] = tag
			}
			return
		}
		qnames[q] = q
	}
	for el := range root.Iter("") {
		if _, ok := qnames[el.Tag]; !ok {
			addQName(el.Tag)
		}
		for _, a := range el.Attrib {
			if _, ok := qnames[a.Name]; !ok {
				addQName(a.Name)
			}
		}
	}
	var ns []nsDecl
	for _, u := range order {
		ns = append(ns, nsDecl{u, namespaces[u]})
	}
	sort.SliceStable(ns, func(i, j int) bool { return ns[i].prefix < ns[j].prefix })
	var b strings.Builder
	serialize(&b, root, qnames, ns, true)
	return b.String()
}

// nsDecl – объявление пространства имён у корня.
type nsDecl struct{ uri, prefix string }

func serialize(b *strings.Builder, e *Element, qnames map[string]string, ns []nsDecl, top bool) {
	tag := qnames[e.Tag]
	b.WriteString("<" + tag)
	if top {
		for _, n := range ns {
			k := ""
			if n.prefix != "" {
				k = ":" + n.prefix
			}
			b.WriteString(" xmlns" + k + "=\"" + escapeAttrib(n.uri) + "\"")
		}
	}
	for _, a := range e.Attrib {
		b.WriteString(" " + qnames[a.Name] + "=\"" + escapeAttrib(a.Value) + "\"")
	}
	if e.Text != "" || len(e.Children) > 0 {
		b.WriteString(">")
		if e.Text != "" {
			b.WriteString(escapeCData(e.Text))
		}
		for _, c := range e.Children {
			serialize(b, c, qnames, nil, false)
		}
		b.WriteString("</" + tag + ">")
	} else {
		b.WriteString(" />")
	}
	if e.Tail != "" {
		b.WriteString(escapeCData(e.Tail))
	}
}

func escapeCData(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}

func escapeAttrib(s string) string {
	s = escapeCData(s)
	s = strings.ReplaceAll(s, "\"", "&quot;")
	s = strings.ReplaceAll(s, "\r", "&#13;")
	s = strings.ReplaceAll(s, "\n", "&#10;")
	return strings.ReplaceAll(s, "\t", "&#09;")
}
