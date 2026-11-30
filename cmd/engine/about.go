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

const engineRelease = "0.4.2"

func engineVersion() string {
	rev := buildCommit // коммит 1yes-engine, из которого собран файл (-ldflags -X main.buildCommit)
	if rev == "" {
		rev = "без метки сборки"
	}
	return fmt.Sprintf("engine %s (%.12s)", engineRelease, rev)
}

func init() {
	if len(os.Args) != 2 {
		return
	}
	switch os.Args[1] {
	case "version", "--version":
		fmt.Println(engineVersion())
	case "license", "--license":
		fmt.Print(aboutLicense)
	default:
		return
	}
	os.Exit(0)
}
