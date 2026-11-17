// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package par

import (
	"bufio"
	"os"
	"path"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
)

// GCPercent – GOGC по умолчанию: прогоны выделяют много короткоживущего, и при куче до 3× живой сборок вдвое меньше
// (formcode client2 и uh33, 1 поток и 8 горутин: CPU от −11 до −14%, пик RSS +50% против GOGC=100).
const GCPercent = 200

// MemShare – мягкий предел памяти по умолчанию – такая доля памяти машины (или cgroup, если там меньше: на сервере
// стенда user.slice – 10 ГБ на всех): у предела сборщик работает чаще, а не отдаёт процесс OOM-киллеру (GOGC 400 и 800
// без предела – OOM).
const MemShare = 0.5

// GC – сборщик мусора процесса с параллельными прогонами, если окружение не задало своё: GOGC – GCPercent,
// GOMEMLIMIT – MemShare памяти (объём не узнать – без предела). → поставленный предел, байт (0 – не ставился). Выборка
// выделений для профиля памяти – выключена: у исполнителя стек глубокий, и снимок стека на каждые 512 КБ выделений –
// 3% CPU formcode (профиль выделений включает conform --memprof).
func GC() int64 {
	runtime.MemProfileRate = 0
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(GCPercent)
	}
	if os.Getenv("GOMEMLIMIT") != "" {
		return 0
	}
	total := memTotal()
	if total <= 0 {
		return 0
	}
	limit := int64(float64(total) * MemShare)
	debug.SetMemoryLimit(limit)
	return limit
}

// memTotal – память, доступная процессу, байт: MemTotal из /proc/meminfo или предел cgroup (v2 – memory.max по
// цепочке от своей группы к корню, v1 – memory.limit_in_bytes), что меньше; 0 – не Linux или не прочитать.
func memTotal() int64 {
	var total int64
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
				kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
				if err == nil {
					total = kb << 10
				}
				break
			}
		}
		f.Close()
	}
	if total <= 0 {
		return 0
	}
	lower := func(p string) {
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && v > 0 && v < total {
			total = v
		}
	}
	if b, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if g, ok := strings.CutPrefix(line, "0::"); ok {
				for d := path.Clean("/" + g); ; d = path.Dir(d) {
					lower(path.Join("/sys/fs/cgroup", d, "memory.max"))
					if d == "/" {
						break
					}
				}
			}
		}
	}
	lower("/sys/fs/cgroup/memory/memory.limit_in_bytes")
	return total
}
