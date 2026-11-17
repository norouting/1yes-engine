// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py_test

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"strconv"
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_flows_witness.py → testdata/py (difflib, random, round): помощники flows/witness.

func loadJSON(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/py/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestOpcodesAsPython(t *testing.T) {
	var cases []struct {
		A, B []string
		Want [][]any
	}
	loadJSON(t, "difflib.json", &cases)
	for _, c := range cases {
		got := py.Opcodes(c.A, c.B)
		ok := len(got) == len(c.Want)
		for i := 0; ok && i < len(got); i++ {
			w, o := c.Want[i], got[i]
			ok = w[0] == o.Tag && int(w[1].(float64)) == o.I1 && int(w[2].(float64)) == o.I2 &&
				int(w[3].(float64)) == o.J1 && int(w[4].(float64)) == o.J2
		}
		if !ok {
			t.Errorf("%v → %v: go %v, python %v", c.A, c.B, got, c.Want)
		}
	}
}

func TestRandomChoiceAsPython(t *testing.T) {
	var cases []struct {
		Seed  uint64
		Calls [][2]int
	}
	loadJSON(t, "random.json", &cases)
	for _, c := range cases {
		r := py.NewRandom(c.Seed)
		for i, x := range c.Calls {
			if got := r.Choice(x[0]); got != x[1] {
				t.Fatalf("seed %d, вызов %d: choice(range(%d)) = %d, python %d", c.Seed, i, x[0], got, x[1])
			}
		}
	}
}

func TestRoundNAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/py/round.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var cases []struct {
		X    any
		Kind string
		N    int64
		Want struct {
			Ok    json.Number
			Error []string
		}
	}
	if err := d.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var x any
		switch c.Kind {
		case "bool":
			x = c.X.(bool)
		case "int":
			i, _ := new(big.Int).SetString(string(c.X.(json.Number)), 10)
			x = py.NormBig(i)
		default:
			f, err := strconv.ParseFloat(string(c.X.(json.Number)), 64)
			if err != nil {
				t.Fatal(err)
			}
			x = f
		}
		got := ""
		if e := py.Catch(func() {
			switch r := py.RoundN(x, c.N).(type) {
			case float64:
				got = py.FloatRepr(r)
			default:
				got = py.Str(r)
			}
		}); e != nil {
			got = e.Type + ": " + e.Msg
		}
		want := string(c.Want.Ok)
		if c.Want.Error != nil {
			want = c.Want.Error[0] + ": " + c.Want.Error[1]
		}
		if got != want {
			t.Errorf("round(%v %s, %d): go %s, python %s", c.X, c.Kind, c.N, got, want)
		}
	}
}
