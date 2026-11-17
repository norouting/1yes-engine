// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/cli.py
package main

import (
	"os"

	"github.com/1yes-pro/engine/internal/forms"
)

const formsUsage = "engine forms <команда> ... – мастер форм 1С, как python -m engine.forms.cli (engine forms без команды – список)"

// formsMain – engine forms: ядро команды – forms.CLI.
func formsMain(argv []string) int { return forms.CLI(argv, os.Stdin, os.Stdout, os.Stderr) }
