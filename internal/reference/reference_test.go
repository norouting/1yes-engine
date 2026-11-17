// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/sheetcmp.py, engine/reference/shotmerge.py (эталоны – conform/py/gen_reference.py)
package reference

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

func fixture(t *testing.T, name string) []any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "reference", name))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func field(o any, k string) any {
	for _, kv := range o.(canon.Obj) {
		if kv.K == k {
			return kv.V
		}
	}
	return nil
}

func excOf(err error) any {
	if err == nil {
		return nil
	}
	e, ok := err.(*py.Exc)
	if !ok {
		return []any{"go", err.Error()}
	}
	return []any{e.Type, e.Msg}
}

// result – ответ сверки в виде эталона: res, summary, exc.
func result(rows []Row, err error) canon.Obj {
	if err != nil {
		return canon.O("res", nil, "summary", nil, "exc", excOf(err))
	}
	res := make([]any, len(rows))
	for i, r := range rows {
		res[i] = []any{r.Kind, r.Text, r.Good}
	}
	sum := []any{}
	for _, s := range Summary(rows) {
		sum = append(sum, []any{s[0], int64(s[1].(int)), int64(s[2].(int))})
	}
	return canon.O("res", res, "summary", sum, "exc", nil)
}

func same(a, b any) bool { return string(canon.Append(nil, a)) == string(canon.Append(nil, b)) }

func checkResult(t *testing.T, name string, c any, got canon.Obj, bad *int) {
	t.Helper()
	for _, k := range []string{"res", "summary", "exc"} {
		if !same(field(got, k), field(c, k)) {
			*bad++
			if *bad <= 5 {
				t.Errorf("%s: %s\n go %s\n py %s", name, k, canon.Append(nil, field(got, k)), canon.Append(nil, field(c, k)))
			}
			return
		}
	}
}

func TestCompareAsPython(t *testing.T) {
	cases := fixture(t, "sheet.json")
	dir := t.TempDir()
	bad := 0
	for _, c := range cases {
		p := filepath.Join(dir, "s.sheet.html")
		if err := os.WriteFile(p, []byte(field(c, "html").(string)), 0o644); err != nil {
			t.Fatal(err)
		}
		rows, err := Compare(p, FromJSON(field(c, "data")))
		checkResult(t, field(c, "name").(string), c, result(rows, err), &bad)
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}

func TestCompareTemplateAsPython(t *testing.T) {
	cases := fixture(t, "template.json")
	dir := t.TempDir()
	bad := 0
	for _, c := range cases {
		x, err := base64.StdEncoding.DecodeString(field(c, "xlsx").(string))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "s.sheet.xlsx")
		if err := os.WriteFile(p, x, 0o644); err != nil {
			t.Fatal(err)
		}
		rows, err := CompareTemplate(p, FromJSON(field(c, "data")), FromJSON(field(c, "values")))
		checkResult(t, field(c, "name").(string), c, result(rows, err), &bad)
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}

func TestMergeAsPython(t *testing.T) {
	cases := fixture(t, "shot.json")
	bad := 0
	for _, c := range cases {
		name, mode := field(c, "name").(string), field(c, "mode").(string)
		dir := t.TempDir()
		for _, kv := range field(c, "files").(canon.Obj) {
			if err := os.WriteFile(filepath.Join(dir, kv.K), []byte(kv.V.(string)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for n, run := range field(c, "runs").([]any) {
			lines, err := Merge(dir, mode)
			var gl any
			if err == nil {
				l := make([]any, len(lines))
				for i, s := range lines {
					l[i] = s
				}
				gl = l
			}
			var el any
			if b, e := os.ReadFile(filepath.Join(dir, mode+".elements.json")); e == nil {
				el = string(b)
			}
			got := canon.O("lines", gl, "exc", excOf(err), "elements", el)
			for _, k := range []string{"lines", "exc", "elements"} {
				if same(field(got, k), field(run, k)) {
					continue
				}
				bad++
				if bad <= 5 {
					g, w := canon.Append(nil, field(got, k)), canon.Append(nil, field(run, k))
					i := 0
					for i < len(g) && i < len(w) && g[i] == w[i] {
						i++
					}
					lo := max(0, i-200)
					t.Errorf("%s, прогон %d: %s с байта %d\n go ...%s\n py ...%s", name, n+1, k, i,
						g[lo:min(len(g), i+200)], w[lo:min(len(w), i+200)])
				}
				break
			}
		}
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}
