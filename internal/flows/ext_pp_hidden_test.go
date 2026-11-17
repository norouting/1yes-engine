// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка только в строках, которые вырезает препроцессор, – в «Не проверено».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtPPHidden(t *testing.T) {
	mod := func(web, thin string) string {
		return "&НаКлиенте\nПроцедура Позвонить(Команда)\n\t#Если ВебКлиент Тогда\n\t\tЕсли Не Облако() Тогда\n" +
			"\t\t\t" + web + "\n\t\tКонецЕсли;\n\t#КонецЕсли\n\t" + thin + "\nКонецПроцедуры\n"
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"позвонить"})
	run := func(a, b string) []any {
		return extPPHidden(extFormWitRepo(t, a), extFormWitRepo(t, b), edited)
	}
	got := run(mod("Возврат;", "Набрать();"), mod("// Возврат;", "Набрать();"))
	if len(got) != 1 || pstr(mustGet(got[0], "dir")) != "#Если ВебКлиент Тогда" {
		t.Fatalf("правка под #Если ВебКлиент – не в списке: %s", canon.Encode(got))
	}
	text := strings.Join(repUnchecked(canon.O("ext_pp", got), &Touched{Edited: py.NewDict[string, []string]()},
		nil, nil), "\n")
	if !strings.Contains(text, "под «#Если ВебКлиент Тогда», а исполняется код сервера и тонкого клиента") {
		t.Errorf("нет пункта «Не проверено»:\n%s", text)
	}
	// правка и в исполняемых строках – исполнитель её видит
	if got := run(mod("Возврат;", "Набрать();"), mod("// Возврат;", "Набрать(1);")); len(got) != 0 {
		t.Errorf("правка и вне #Если – в списке: %s", canon.Encode(got))
	}
	// правка только вне #Если – тоже нет
	if got := run(mod("Возврат;", "Набрать();"), mod("Возврат;", "Набрать(1);")); len(got) != 0 {
		t.Errorf("правка вне #Если – в списке: %s", canon.Encode(got))
	}
}
