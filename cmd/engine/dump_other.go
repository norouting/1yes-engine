// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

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
