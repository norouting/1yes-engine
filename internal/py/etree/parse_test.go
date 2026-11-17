// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package etree

import (
	"encoding/hex"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// sameParse – разбор (FromString и FromText) против разбора до ускорения: то же дерево или та же ошибка.
func sameParse(t *testing.T, name string, data []byte) {
	t.Helper()
	want, werr := refFromString(data)
	for _, f := range []func() (*Element, error){
		func() (*Element, error) { return FromString(data) },
		func() (*Element, error) { return FromText(string(data)) },
	} {
		got, err := f()
		if fmt.Sprintf("%T %v", err, err) != fmt.Sprintf("%T %v", werr, werr) {
			t.Fatalf("%s: ошибка %v, до ускорения %v\n%q", name, err, werr, data)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: дерево разошлось с разбором до ускорения\n%q", name, data)
		}
		if got != nil {
			for e := range got.Iter("") { // общие блоки: append к срезу элемента не должен задеть соседа
				if cap(e.Children) != len(e.Children) || cap(e.Attrib) != len(e.Attrib) {
					t.Fatalf("%s: ёмкость среза детей или атрибутов больше длины\n%q", name, data)
				}
			}
		}
	}
}

func TestParseAsBefore(t *testing.T) {
	f := load(t)
	for _, c := range f.Parse {
		data, _ := hex.DecodeString(c.Hex)
		sameParse(t, c.Name, data)
	}
	for i, h := range f.XMLs {
		data, _ := hex.DecodeString(h)
		sameParse(t, fmt.Sprint("xmls ", i), data)
	}
	rnd := rand.New(rand.NewPCG(3, 11))
	pick := func(xs []string) string { return xs[rnd.IntN(len(xs))] }
	// good – верные куски, bad – ломающие (редко: иначе почти все случаи – ошибки и до деревьев не доходит)
	mix := func(good, bad []string) string {
		if rnd.IntN(60) == 0 {
			return pick(bad)
		}
		return pick(good)
	}
	texts := []string{"abc", " ", "\n", "\r\n", "\r", "\t", "&amp;", "&lt;", "&quot;", "&#1055;", "&#x41;", "]", "]]",
		"] ]>", "Привет", "ё", "\u00a0", "😀", "<![CDATA[x\r\ny]]>", "<![CDATA[]]>", "<!-- c -->", "<?pi x?>", "'",
		"\"", ">", "&apos;&gt;"}
	badTexts := []string{"&#xZ;", "&e1;", "&e2;", "&nope;", "&#0;", "]]>", "\ufffe", "\x01", "\xff", "\xd0",
		"<!-- a--b -->", "<?xml x?>", "&"}
	names := []string{"a", "b", "x:a", "y:b", "_n", "Имя", "a.b", "a-b", "z1"}
	badNames := []string{"1bad", "a:b:c", "z:q", ":a", "-a"}
	attrNames := []string{"x:at", "y:at", "at", "Имя", "xml:lang", "b", "x:b", "c", "d", "e", "f"}
	badAttrNames := []string{"xmlns:xml", "xmlns:xmlns", "1a", "a:b:c"}
	values := append([]string{"urn:x", "urn:y", "a\tb", "a\nb", "a\r\nb"}, texts[:20]...)
	badValues := []string{"<", "&nope;", "\x01", "\xff", "http://www.w3.org/XML/1998/namespace"}
	var elem func(b *strings.Builder, depth int)
	elem = func(b *strings.Builder, depth int) {
		name := mix(names, badNames)
		b.WriteString("<" + name)
		var decl []string
		if depth == 0 && rnd.IntN(10) > 0 || rnd.IntN(4) == 0 {
			decl = append(decl, "xmlns:x=\"urn:x\"")
		}
		if depth == 0 && rnd.IntN(10) > 0 || rnd.IntN(4) == 0 {
			decl = append(decl, "xmlns:y='urn:y'")
		}
		if rnd.IntN(4) == 0 {
			decl = append(decl, pick([]string{"xmlns=\"urn:d\"", "xmlns=''"}))
		}
		for _, d := range decl {
			b.WriteString(" " + d)
		}
		for range rnd.IntN(4) {
			q := `"`
			if rnd.IntN(4) == 0 {
				q = "'"
			}
			b.WriteString(mix([]string{" ", "\n", "\t", "  "}, []string{""}) + mix(attrNames, badAttrNames) +
				mix([]string{"=", " = "}, []string{""}) + q)
			for range rnd.IntN(3) {
				v := mix(values, badValues)
				if v == q {
					v = "q"
				}
				b.WriteString(v)
			}
			b.WriteString(q)
		}
		if depth > 3 || rnd.IntN(4) == 0 {
			b.WriteString(mix([]string{"/>", " />"}, []string{"/ >"}))
			return
		}
		b.WriteString(mix([]string{">", " >"}, []string{"/"}))
		for range rnd.IntN(5) {
			if rnd.IntN(3) == 0 {
				elem(b, depth+1)
			} else {
				b.WriteString(mix(texts, badTexts))
			}
		}
		if rnd.IntN(60) == 0 {
			name = pick(names)
		}
		b.WriteString("</" + name + mix([]string{">", " >"}, []string{""}))
	}
	for i := range 30000 {
		var b strings.Builder
		if rnd.IntN(10) == 0 {
			b.WriteString("\ufeff")
		}
		if rnd.IntN(3) == 0 {
			b.WriteString(pick([]string{`<?xml version="1.0" encoding="UTF-8"?>`, `<?xml version="1.0"?>`,
				`<?xml version="1.0" encoding="windows-1251"?>`, `<?xml version="1.0" encoding="ascii"?>`,
				`<?xml version="1.0" encoding="latin1" standalone="yes"?>`}))
		}
		if rnd.IntN(4) == 0 {
			b.WriteString(`<!DOCTYPE r [<!ENTITY e1 "v&#65;"><!-- d --><!ENTITY e2 "a<b">]>`)
		}
		b.WriteString(pick([]string{"", "\n", "<!-- p -->"}))
		elem(&b, 0)
		b.WriteString(mix([]string{"", "\n", "<!-- t -->"}, []string{" x", "<a/>"}))
		data := []byte(b.String())
		sameParse(t, fmt.Sprint("случай ", i), data)
		for range 3 { // порча байтов – пути ошибок
			m := []byte(string(data))
			for range 1 + rnd.IntN(3) {
				k := rnd.IntN(len(m))
				switch rnd.IntN(3) {
				case 0:
					const bytes = "<>&;:\"'/]\r\n\x00\xd0\xff a"
					m[k] = bytes[rnd.IntN(len(bytes))]
				case 1:
					m = append(m[:k], m[k+1:]...)
				default:
					m = append(m[:k], append([]byte(pick(texts)), m[k:]...)...)
				}
				if len(m) == 0 {
					break
				}
			}
			sameParse(t, fmt.Sprint("порча ", i), m)
		}
	}
}

// TestParseCorpusAsBefore – все .xml каталога ETREE_CORPUS (выгрузка конфигурации) против разбора до ускорения.
func TestParseCorpusAsBefore(t *testing.T) {
	dir := os.Getenv("ETREE_CORPUS")
	if dir == "" {
		t.Skip("ETREE_CORPUS не задан")
	}
	n := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".xml") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sameParse(t, path, data)
		n++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("файлов %d", n)
}
