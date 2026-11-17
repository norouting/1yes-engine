// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): флаги общего модуля (Facts.Common) на пути сценария.
package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Серверный общий модуль с клиентской функцией 1С не компилирует: вызов из формы обрывает путь. Флаги – XML модуля
// (до 30.10 читались через ObjectXML, а общих модулей в TypeDirs нет – проверка на пути молчала).
func TestExtCommonSides(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tМ.П();\nКонецПроцедуры\n"
	mk := func(cmod string) *Runner {
		r := extFormWitRepo(t, head)
		for rel, text := range map[string]string{
			"_catalog.json": `{"common": {"м": "М"}, "global": {}, "objects": {"Document.тест": "Тест"}}`,
			"files/src/cf/CommonModules/М.xml": "<Properties><Server>true</Server>" +
				"<ClientManagedApplication>false</ClientManagedApplication></Properties>",
			"files/src/cf/CommonModules/М/Ext/Module.bsl": cmod,
		} {
			p := filepath.Join(r.Cache, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return NewRunner(r)
	}
	run := func() string {
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"присозданиинасервере"})
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
			"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
		x := extRunPair(spec, "сценарий формы", "variant",
			mk("Процедура П() Экспорт\n\tПоказатьПредупреждение(, \"x\");\nКонецПроцедуры\n"),
			mk("Процедура П() Экспорт\nКонецПроцедуры\n"), edited)
		return string(canon.Encode(mustGet(x, "changes")))
	}
	const want = "не определена (ПоказатьПредупреждение)"
	if got := run(); !strings.Contains(got, want) {
		t.Errorf("клиентская функция в серверном общем модуле – не ошибка:\n%s", got)
	}
	base.Ext = false
	if got := run(); strings.Contains(got, want) {
		t.Errorf("без Ext – как у порта:\n%s", got)
	}
}
