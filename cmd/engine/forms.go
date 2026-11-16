// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// Порт engine/forms/cli.py
package main

import (
	"os"

	"github.com/1yes-pro/engine/internal/forms"
)

const formsUsage = "engine forms <команда> ... – мастер форм 1С, как python -m engine.forms.cli (engine forms без команды – список)"

// formsMain – engine forms: ядро команды – forms.CLI.
func formsMain(argv []string) int { return forms.CLI(argv, os.Stdin, os.Stdout, os.Stderr) }
