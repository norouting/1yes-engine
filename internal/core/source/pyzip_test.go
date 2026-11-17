// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package source

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – zipfile Python так, как его зовёт Repo.picture: conform/py/gen_source.py → testdata/source/zip.json
// (синтетические архивы и их мутации – правками архива): байты [длина, sha1[:16]], null – нужного имени нет,
// {"$err": тип}.
func TestZipAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/source/zip.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Archives map[string]string `json:"archives"`
		Cases    []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	for _, raw := range fx.Cases {
		v, err := canon.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		c := v.([]any)
		data, _ := hex.DecodeString(fx.Archives[c[1].(string)])
		for _, p := range c[3].([]any) {
			p := p.([]any)
			data[p[0].(int64)] = byte(p[1].(int64))
		}
		if cut, ok := c[2].(int64); ok {
			data = data[:cut]
		}
		var got any
		switch out, ok, err := zipPick(data, "100.png", "Picture.png"); {
		case err != nil:
			if py.TypeOf(err) == "" {
				t.Fatalf("%s: ошибка не из Python: %v", c[0], err)
			}
			got = canon.O("$err", py.TypeOf(err))
		case ok:
			h := sha1.Sum(out)
			got = []any{len(out), hex.EncodeToString(h[:])[:16]}
		}
		sameCanon(t, c[0].(string), got, c[4])
	}
}
