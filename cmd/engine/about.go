// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт – нет: engine version и engine license одного файла исполнителя (лицензия – внутри файла).
package main

import (
	_ "embed"
	"fmt"
	"os"
)

//go:embed LICENSE.txt
var aboutLicense string

func init() {
	if len(os.Args) != 2 {
		return
	}
	switch os.Args[1] {
	case "version", "--version":
		rev := buildCommit // коммит 1yes-engine, из которого собран файл (-ldflags -X main.buildCommit)
		if rev == "" {
			rev = "без метки сборки"
		}
		fmt.Printf("engine 0.3.1 (%.12s)\n", rev)
	case "license", "--license":
		fmt.Print(aboutLicense)
	default:
		return
	}
	os.Exit(0)
}
