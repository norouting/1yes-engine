// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package par

import (
	"runtime"
	"testing"
)

// На Linux объём памяти известен (сервер стенда – с cgroup v2): предел ставится от него.
func TestMemTotal(t *testing.T) {
	n := memTotal()
	if runtime.GOOS == "linux" && n < 1<<28 {
		t.Fatalf("памяти %d байт", n)
	}
	t.Logf("памяти %d МБ", n>>20)
}
