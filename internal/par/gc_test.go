// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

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
