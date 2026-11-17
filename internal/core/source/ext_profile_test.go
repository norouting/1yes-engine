// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): опции базы клиента поверх значений продукта – у копии и её копий, исходный
// Repo не меняется.
package source_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

// Продукт: ВестиПартии – профиль (Ложь), ВестиСклады – снимок (Истина). База: ВестиПартии Истина, ВестиСерии Ложь,
// ВестиМаркировку пусто (не задана). У копии – значения базы со «снимком инфобазы», заметка базы первой; у правки поверх
// копии – те же; у исходного – значения продукта.
func TestExtWithBase(t *testing.T) {
	r := source.Open("bf-repo", "bf01", "src/cf", filepath.Join(t.TempDir(), "bf-repo", "bf01"))
	calls := 0
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url != source.Templatize+"/functional-option-values" {
			return 0, nil, &source.SourceError{Msg: "без сети: " + url}
		}
		calls++
		return 200, []byte(`{"options": {"ВестиПартии": {"value": false, "source": "profile"}, ` +
			`"ВестиСклады": {"value": true, "source": "infobase"}}, "snapshot_date": "2026-10-01"}`), nil
	}
	r.Absent = func(string) bool { return true }
	fo := canon.Obj{{K: "ВестиПартии", V: true}, {K: "ВестиСерии", V: false}, {K: "ВестиМаркировку", V: nil}}
	c, err := r.WithBase(fo, canon.Obj{{K: "ВалютаУчета", V: nil}}, nil,
		"функциональные опции из базы клиента «Склад» от 2026-11-10 (3)")
	if err != nil {
		t.Fatal(err)
	}
	child := c.Overlay(func(string, string) ([]byte, bool, bool, error) { return nil, false, false, nil })
	for name, x := range map[string]*source.Repo{"копия": c, "правка поверх копии": child} {
		v, err := x.FOValues()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]any{}
		for k, val := range v.Values.All() {
			src, _ := v.Sources.Get(k)
			got[k] = [2]any{val, src}
		}
		want := map[string]any{"ВестиПартии": [2]any{true, "снимок инфобазы"},
			"ВестиСклады": [2]any{true, "снимок инфобазы"}, "ВестиСерии": [2]any{false, "снимок инфобазы"}}
		if len(got) != len(want) {
			t.Errorf("%s: %v, ждали %v", name, got, want)
		}
		for k, w := range want {
			if got[k] != w {
				t.Errorf("%s: %s = %v, ждали %v", name, k, got[k], w)
			}
		}
		if len(v.Notes) != 2 || v.Notes[0] != "функциональные опции из базы клиента «Склад» от 2026-11-10 (3)" ||
			v.Notes[1] != "значения функциональных опций: снимок инфобазы от 2026-10-01" {
			t.Errorf("%s: заметки %q", name, v.Notes)
		}
	}
	if consts, _ := child.ExtBaseData(); len(consts) != 1 || consts[0].K != "ВалютаУчета" {
		t.Errorf("константы базы у правки поверх копии: %v", consts)
	}
	if consts, session := r.ExtBaseData(); consts != nil || session != nil {
		t.Errorf("у исходного – профиль базы: %v %v", consts, session)
	}
	v, err := r.FOValues()
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := v.Values.Get("ВестиПартии"); p != false || v.Values.Has("ВестиСерии") ||
		!slices.Equal(v.Notes, []string{"значения функциональных опций: снимок инфобазы от 2026-10-01"}) {
		t.Errorf("исходный Repo изменён: %v %q", v.Values.All(), v.Notes)
	}
	if calls != 1 {
		t.Errorf("значения продукта запрошены %d раз, ждали 1", calls)
	}
}
