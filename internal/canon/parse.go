// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package canon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Parse – JSON → значение canon с порядком ключей (Obj), как json.loads Python: число с «.»/«e» – float64, иначе
// int64 или *big.Int.
func Parse(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := parseValue(d)
	if err != nil {
		return nil, err
	}
	if d.More() {
		return nil, fmt.Errorf("canon: лишнее после значения")
	}
	return v, nil
}

func parseValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '[':
			out := []any{}
			for d.More() {
				v, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
			_, err := d.Token()
			return out, err
		case '{':
			out := Obj{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return nil, err
				}
				v, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				out = append(out, KV{k.(string), v})
			}
			_, err := d.Token()
			return out, err
		}
	case json.Number:
		s := string(x)
		if strings.ContainsAny(s, ".eE") {
			return strconv.ParseFloat(s, 64)
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, nil
		}
		b, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, fmt.Errorf("canon: число %s", s)
		}
		return b, nil
	case string, bool, nil:
		return x, nil
	}
	return nil, fmt.Errorf("canon: неожиданный токен %v", t)
}

// Diff – первое расхождение двух значений (из Parse): путь ($[3]["procs"]...) и оба значения кратко; "" – равны.
func Diff(a, b any) (path, av, bv string) {
	if p, x, y, ok := diff(a, b, "$"); !ok {
		return p, x, y
	}
	return "", "", ""
}

func diff(a, b any, at string) (string, string, string, bool) {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok {
			return at, short(a), short(b), false
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			if p, s, t, ok := diff(x[i], y[i], fmt.Sprintf("%s[%d]", at, i)); !ok {
				return p, s, t, false
			}
		}
		if len(x) != len(y) {
			return at + ".len", strconv.Itoa(len(x)), strconv.Itoa(len(y)), false
		}
		return "", "", "", true
	case Obj:
		y, ok := b.(Obj)
		if !ok {
			return at, short(a), short(b), false
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			if x[i].K != y[i].K {
				return fmt.Sprintf("%s{#%d}", at, i), strconv.Quote(x[i].K), strconv.Quote(y[i].K), false
			}
			if p, s, t, ok := diff(x[i].V, y[i].V, fmt.Sprintf("%s[%q]", at, x[i].K)); !ok {
				return p, s, t, false
			}
		}
		if len(x) != len(y) {
			return at + ".len", strconv.Itoa(len(x)), strconv.Itoa(len(y)), false
		}
		return "", "", "", true
	}
	if ea, eb := Encode(a), Encode(b); !bytes.Equal(ea, eb) {
		return at, short(a), short(b), false
	}
	return "", "", "", true
}

const shortMax = 300

func short(v any) string {
	s := string(Encode(v))
	if len(s) > shortMax {
		cut := shortMax
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut--
		}
		s = s[:cut] + "..."
	}
	return s
}
