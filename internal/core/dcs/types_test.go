// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package dcs

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/1yes-pro/engine/internal/pyre"
)

// xOps – то же, что регулярка Python, которую он заменяет (pyre повторяет re).
func TestXOpsAsRegexp(t *testing.T) {
	rx := pyre.MustCompile(`(?<=[\w)\s"])\s*([-+*/])`, 0)
	alpha := []string{"а", "Z", "_", "1", "٣", " ", "\t", "\n", " ", "　", "-", "+", "*", "/", "(", ")", "\"",
		".", ",", "&", "²"}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		s := ""
		for range r.Intn(12) {
			s += alpha[r.Intn(len(alpha))]
		}
		want := rx.FindAll(s)
		if got := xOps(s); !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Fatalf("%q: xOps %q, регулярка %q", s, got, want)
		}
	}
}
