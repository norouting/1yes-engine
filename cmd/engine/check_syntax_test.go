// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Процедуры черновика, которые разбор не берёт: сломанная правкой и новая – в разделе; не разбиравшаяся и до правки и
// целая – нет.
func TestDraftSyntax(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_extensions_ordered.json", `[]`)
	const mod = "src/cf/Documents/Заказ/Ext/ObjectModule.bsl"
	write("files/"+mod, "\ufeffПроцедура ПередЗаписью(Отказ)\r\n\tЕсли Отказ Тогда\r\n\t\tВозврат;\r\n\tКонецЕсли;\r\n"+
		"КонецПроцедуры\r\n\r\nПроцедура Старая()\r\n\tА = (1 + ;\r\nКонецПроцедуры\r\n\r\nПроцедура Целая()\r\nКонецПроцедуры\r\n")
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	draft := map[string]string{mod: "Процедура ПередЗаписью(Отказ)\r\n\tЕсли Отказ Тогда\r\n\t\tВозврат;\r\n" +
		"КонецПроцедуры\r\n\r\nПроцедура Старая()\r\n\tА = (1 + ;\r\nКонецПроцедуры\r\n\r\nПроцедура Целая()\r\nКонецПроцедуры\r\n\r\n" +
		"Процедура Новая()\r\n\tА = (1 + ;\r\nКонецПроцедуры\r\n"}
	got, err := draftSyntax(repo, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[0], mod+":1 ПередЗаписью: строка 4: ожидается КонецЕсли") ||
		!strings.Contains(got[1], mod+":13 Новая: строка 14: ожидается выражение") {
		t.Fatalf("раздел:\n%s", strings.Join(got, "\n"))
	}
	if s := withSyntax("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Процедуры, которые исполнитель не разобрал – 2\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}
