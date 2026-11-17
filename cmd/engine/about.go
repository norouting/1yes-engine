// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт – нет: engine version и engine license одного файла исполнителя (лицензия – внутри файла).
package main

import (
	_ "embed"
	"fmt"
	"os"
)

//go:embed LICENSE.txt
var aboutLicense string

//go:embed RIDER.md
var aboutRider string

func init() {
	if len(os.Args) != 2 {
		return
	}
	switch os.Args[1] {
	case "version", "--version":
		fmt.Println("engine 0.3.0 (039b634a3db2)")
	case "license", "--license":
		fmt.Print(aboutLicense, "\n\n", aboutRider)
	default:
		return
	}
	os.Exit(0)
}
