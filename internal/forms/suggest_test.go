// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/suggest.py: эталоны testdata/forms/suggest.json (conform/py/gen_forms_suggest.py).
package forms

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

func sgCall(fn string, a []any, proper func(string) string) any {
	switch fn {
	case "questions":
		return SuggestQuestions(asD(a[0]))
	case "register_fields":
		return SuggestRegisterFields(asD(a[0]))
	case "target":
		return SuggestTarget(asD(a[0]), asD(a[1]))
	case "catalog_groups":
		return SuggestCatalogGroups(asD(a[0]), asD(a[1]), proper)
	case "can_titles":
		return SuggestCanTitles(asD(a[0]), asD(a[1]))
	case "label":
		return SuggestLabel(a[0])
	case "model_input":
		_, user, ctx := SuggestModelInput(a[0], asD(a[1]), a[2], asD(a[3]), asD(a[4]))
		return []any{user, ctx}
	case "check":
		return SuggestCheck(asD(a[0]), asD(a[1]))
	case "amount_answers":
		return SuggestAmountAnswers(asD(a[0]), a[1])
	}
	panic("нет функции " + fn)
}

func TestSuggest(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "forms", "suggest.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		t.Fatal(err)
	}
	doc := v.(canon.Obj)
	field := func(o canon.Obj, k string) any { x, _ := o.Get(k); return x }
	if got := pyStr(FromJSON(field(doc, "version"))); got != pyStr(SuggestVersion) {
		t.Errorf("version: python %s, go %d", got, SuggestVersion)
	}
	if field(doc, "system") != SuggestSystem {
		t.Errorf("system: расходится с Python")
	}
	if p, g := canon.PyDumps(field(doc, "schema"), false), canon.PyDumps(Canon(SuggestSchema()), false); string(p) != string(g) {
		t.Errorf("schema:\npython %s\ngo     %s", p, g)
	}
	proper := asD(FromJSON(field(doc, "proper")))
	pf := func(s string) string { x, _ := proper.Get(s); r, _ := x.(string); return r }
	cases := field(doc, "cases").([]any)
	bad := 0
	for i, c := range cases {
		co := c.(canon.Obj)
		fn := field(co, "fn").(string)
		var args []any
		for _, a := range field(co, "args").([]any) {
			args = append(args, FromJSON(a))
		}
		var got any
		if exc := catchPy(func() { got = Canon(sgCall(fn, args, pf)) }); exc != nil {
			got = canon.O("exc", []any{exc.Type, exc.Msg})
		}
		want, ok := co.Get("exc")
		if ok {
			want = canon.O("exc", want)
		} else {
			want = field(co, "out")
		}
		if p, g := canon.PyDumps(want, false), canon.PyDumps(got, false); string(p) != string(g) {
			if bad++; bad <= 10 {
				t.Errorf("случай %d %s:\npython %s\ngo     %s", i, fn, p, g)
			}
		}
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}
