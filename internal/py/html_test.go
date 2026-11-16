// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

package py

import "testing"

// Эталоны – conform/py/gen_html.py → testdata/py/html.json: [вход, html.unescape(вход) | null, исключение | null].
func TestHTMLUnescapeAsPython(t *testing.T) {
	var cases [][3]*string
	load(t, "html.json", &cases)
	for _, c := range cases {
		var got string
		err := Catch(func() { got = HTMLUnescape(*c[0]) })
		switch {
		case c[2] != nil:
			if err == nil || err.Type != *c[2] {
				t.Errorf("unescape %q: Python – %s, Go – %v", *c[0], *c[2], err)
			}
		case err != nil:
			t.Errorf("unescape %q: Go – %v", *c[0], err)
		case got != *c[1]:
			t.Errorf("unescape %q:\n go %q\n py %q", *c[0], got, *c[1])
		}
	}
}
