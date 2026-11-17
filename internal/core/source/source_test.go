// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package source

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

// Эталоны – от engine/core/source.py: conform/py/gen_source.py → testdata/source/funcs.json.

func loadFuncs(t *testing.T) canon.Obj {
	b, err := os.ReadFile("../../../testdata/source/funcs.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.ParsePy(string(b)) // в эталонах _json – NaN и Infinity
	if err != nil {
		t.Fatal(err)
	}
	return v.(canon.Obj)
}

// rows – пары эталона по ключу.
func rows(f canon.Obj, k string) [][]any {
	v, _ := f.Get(k)
	var out [][]any
	for _, x := range v.([]any) {
		out = append(out, x.([]any))
	}
	return out
}

func sameCanon(t *testing.T, name string, got, want any) {
	t.Helper()
	if !bytes.Equal(canon.Encode(got), canon.Encode(want)) {
		t.Errorf("%s:\n go %s\n py %s", name, canon.Encode(got), canon.Encode(want))
	}
}

func optStr(v any) string {
	if v == nil {
		return ""
	}
	return v.(string)
}

func TestFuncsAsPython(t *testing.T) {
	f := loadFuncs(t)
	for _, c := range rows(f, "humanize") {
		if got := Humanize(c[0].(string)); got != c[1] {
			t.Errorf("Humanize(%q) = %q, Python %q", c[0], got, c[1])
		}
	}
	for _, c := range rows(f, "norm") {
		if got := norm(c[0].(string)); got != c[1] {
			t.Errorf("norm(%q) = %q, Python %q", c[0], got, c[1])
		}
	}
	for _, c := range rows(f, "norm_blocks") {
		a, b := rune(c[0].(int64)), rune(c[1].(int64))
		var s strings.Builder
		for r := a; r < b; r++ {
			if r < 0xD800 || r > 0xDFFF {
				s.WriteRune(r)
			}
		}
		h := sha1.Sum([]byte(norm(s.String())))
		if hex.EncodeToString(h[:]) != c[2] {
			t.Errorf("norm на U+%04X..U+%04X расходится с Python", a, b-1)
		}
	}
	for _, c := range rows(f, "common_form") {
		if c[1] == "" { // "" в Go – None: так можно, только пока Python не отдаёт пустое имя
			t.Errorf("common_form(%v) у Python – пустая строка: в Go она неотличима от None", c[0])
		}
		if got := CommonForm(optStr(c[0])); got != optStr(c[1]) {
			t.Errorf("CommonForm(%v) = %q, Python %v", c[0], got, c[1])
		}
	}
	for _, c := range rows(f, "parse_object") {
		ref := c[0].(string)
		var got any
		tp, n, form, err := ParseObject(ref)
		if err != nil {
			got = canon.O("$err", "SourceError", "msg", err.Error())
		} else {
			var fm any
			if form != nil {
				fm = *form
			}
			got = []any{tp, n, fm}
		}
		sameCanon(t, "ParseObject("+ref+")", got, c[1])
	}
	for _, c := range rows(f, "json") {
		p, _ := hex.DecodeString(c[0].(string))
		sameCanon(t, "_json("+c[0].(string)+")", pyJSON(p), c[1])
	}
	for _, c := range rows(f, "quote") {
		if got := quote(c[0].(string)); got != c[1] {
			t.Errorf("quote(%q) = %q, Python %q", c[0], got, c[1])
		}
	}
}

func TestWriteAtomic(t *testing.T) {
	// test_write_atomic: файл появляется целиком, временного рядом не остаётся, права – как у обычного файла
	dir := t.TempDir()
	p := dir + "/a/b.xml"
	if err := WriteAtomic(p, []byte("<x/>")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, []byte("<y/>")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	es, _ := os.ReadDir(dir + "/a")
	if string(b) != "<y/>" || len(es) != 1 || es[0].Name() != "b.xml" {
		t.Fatalf("%q %v", b, es)
	}
	plain := dir + "/plain"
	os.WriteFile(plain, nil, 0o666)
	s1, _ := os.Stat(p)
	s2, _ := os.Stat(plain)
	if s1.Mode().Perm() != s2.Mode().Perm() {
		t.Fatalf("права %v, у обычного файла %v", s1.Mode().Perm(), s2.Mode().Perm())
	}
}
