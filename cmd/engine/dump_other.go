// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// Порт – нет: стенд сверки с Python (engine dump) в эту копию не входит.
package main

import (
	"fmt"
	"os"
)

func dumpMain(string, []string) int {
	fmt.Fprintln(os.Stderr, "engine dump – только в репо разработки исполнителя")
	return 2
}
