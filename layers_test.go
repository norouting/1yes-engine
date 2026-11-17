// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package enginego

// Правило слоёв (как tests/unit/test_layers.py engine): core не импортирует инструменты; reference – только core;
// forms, flows и viz – core и reference, друг друга – нет; bi – только core; service – всех, его – никто; chat (только
// Go) – core, reference и flows, его – никто. Помощники py, pyre, canon, par – ниже всех слоёв; mcpauth (только Go:
// проверка MCP-токена graph-builder) – ничего изнутри; стенд conform и cmd – над всеми. Нарушение – ошибка архитектуры: поднимите механизм в ядро.

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const module = "github.com/1yes-pro/engine/"

var helpers = []string{"py", "pyre", "canon", "par"}

// allowed – слой → какие слои он может импортировать (кроме себя).
var allowed = map[string][]string{
	"py":        {},
	"pyre":      {},
	"par":       {},
	"mcpauth":   {},
	"canon":     {"py"},
	"config":    helpers,
	"core":      append([]string{"config"}, helpers...),
	"reference": append([]string{"config", "core"}, helpers...),
	"forms":     append([]string{"config", "core", "reference"}, helpers...),
	"flows":     append([]string{"config", "core", "reference"}, helpers...),
	"viz":       append([]string{"config", "core", "reference"}, helpers...),
	"bi":        append([]string{"config", "core"}, helpers...),
	"service":   append([]string{"config", "core", "reference", "forms", "flows", "viz", "bi"}, helpers...),
	"chat":      append([]string{"config", "core", "reference", "flows"}, helpers...),
	"conform":   {"*"},
}

// layerOf – слой пакета по пути внутри модуля: internal/core/bsl → core, cmd/... → cmd.
func layerOf(rel string) string {
	parts := strings.Split(rel, "/")
	if parts[0] == "internal" && len(parts) > 1 {
		return parts[1]
	}
	return parts[0]
}

func TestLayers(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir("internal", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		from := layerOf(filepath.ToSlash(p))
		rules, ok := allowed[from]
		if !ok {
			t.Errorf("%s: слой %q не описан в layers_test.go", p, from)
			return nil
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(path, module) {
				continue
			}
			to := layerOf(strings.TrimPrefix(path, module))
			if to == from || len(rules) == 1 && rules[0] == "*" {
				continue
			}
			ok := false
			for _, r := range rules {
				ok = ok || r == to
			}
			if !ok {
				t.Errorf("%s:%d: %s → %s нарушает правило слоёв", p, fset.Position(imp.Pos()).Line, from, to)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
