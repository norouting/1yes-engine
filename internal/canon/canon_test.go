// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package canon

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/big"
	"os"
	"testing"
)

func load(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/py/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestFloatsAndStringsAsPython(t *testing.T) {
	var fl [][3]string
	load(t, "float.json", &fl)
	for _, r := range fl {
		raw, _ := hex.DecodeString(r[0])
		f := math.Float64frombits(binary.LittleEndian.Uint64(raw))
		if got := string(Encode(f)); got != r[2] {
			t.Errorf("Encode(%v) = %s, Python %s", f, got, r[2])
		}
	}
	var st [][5]string
	load(t, "str.json", &st)
	for _, r := range st {
		if got := string(Encode(r[0])); got != r[2] {
			t.Errorf("Encode(%q) = %s, Python %s", r[0], got, r[2])
		}
	}
}

func TestStructures(t *testing.T) {
	big1, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	v := O("b", []any{1, 1.0, true, nil, "x"}, "a", Set{"б", "а", 2, []any{1}}, "n", big1, "e", Obj{})
	want := `{"b":[1,1.0,true,null,"x"],"a":["а","б",2,[1]],"n":123456789012345678901234567890,"e":{}}`
	if got := string(Encode(v)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestDiffPath(t *testing.T) {
	a, _ := Parse([]byte(`{"procs":[{"name":"А","ast":[1,[2,3]]}],"vars":[]}`))
	b, _ := Parse([]byte(`{"procs":[{"name":"А","ast":[1,[2,4]]}],"vars":[]}`))
	if p, x, y := Diff(a, b); p != `$["procs"][0]["ast"][1][1]` || x != "3" || y != "4" {
		t.Errorf("Diff = %s %s %s", p, x, y)
	}
	if p, _, _ := Diff(a, a); p != "" {
		t.Errorf("равные: %s", p)
	}
	c, _ := Parse([]byte(`[1.0, 1]`))
	if p, _, _ := Diff(c, []any{int64(1), int64(1)}); p != "$[0]" {
		t.Errorf("1.0 и 1 должны различаться: %q", p)
	}
}
