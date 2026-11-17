// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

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
