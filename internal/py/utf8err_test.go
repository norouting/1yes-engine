// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

package py

import (
	"encoding/hex"
	"testing"
)

// Эталоны – conform/py/gen_pyutf8.py → testdata/py/utf8err.json: [байты в hex, str(UnicodeDecodeError) | null].
func TestUTF8ErrorAsPython(t *testing.T) {
	var cases [][2]*string
	load(t, "utf8err.json", &cases)
	for _, c := range cases {
		b, _ := hex.DecodeString(*c[0])
		err := UTF8Error(b)
		switch {
		case c[1] == nil:
			if err != nil {
				t.Errorf("% x: Go – %v, Python – верно", b, err)
			}
		case err == nil:
			t.Errorf("% x: Go – верно, Python – %s", b, *c[1])
		case err.(*Exc).Type != "UnicodeDecodeError" || err.(*Exc).Msg != *c[1]:
			t.Errorf("% x:\n go %v\n py %s", b, err, *c[1])
		}
	}
}
