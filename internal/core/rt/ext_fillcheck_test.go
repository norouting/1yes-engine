// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): список проверяемых реквизитов после обработчиков проверки заполнения – в
// журнал этапов.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extFillCheckRun – запись из формы документа Тест: Вид и Код обязательны, модуль объекта – object.
func extFillCheckRun(t *testing.T, object string) string {
	t.Helper()
	xml := strings.NewReplacer(
		`<Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type>`,
		`<Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type><FillChecking>ShowError</FillChecking>`,
		`</ChildObjects>`,
		`<Attribute uuid=\"2\"><Properties><Name>Код</Name><Type><v8:Type>xs:string</v8:Type></Type>`+
			`<FillChecking>ShowError</FillChecking></Properties></Attribute>\n    </ChildObjects>`,
	).Replace(extItemsArgs)
	v, err := canon.Parse([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		if args[i].K == "write" {
			args[i].V = true
		}
	}
	a := startRunArgs(rt.NewShared(), args)
	a.Loader = func(kind, typ, n string) []base.ModuleText {
		if kind == "object" && n == "Тест" {
			return []base.ModuleText{{Origin: "конфигурация", Text: object}}
		}
		return []base.ModuleText{}
	}
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtFillCheck(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const obj = "Процедура ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты)\n" +
		"\tИндекс = ПроверяемыеРеквизиты.Найти(\"Код\");\n\tЕсли Индекс <> Неопределено Тогда\n" +
		"\t\tПроверяемыеРеквизиты.Удалить(Индекс);\n\tКонецЕсли;\nКонецПроцедуры\n"
	base.Ext = true
	got := extFillCheckRun(t, obj)
	if !strings.Contains(got, `"of":"итог проверки заполнения","name":"ПроверяемыеРеквизиты","v":"«Вид»"`) {
		t.Errorf("нет итога проверки заполнения без Код\n%.3000s", got)
	}
	if !strings.Contains(got, `"checked":{`) {
		t.Errorf("нет списка проверки у записи\n%.3000s", got)
	}
	if got := extFillCheckRun(t, ""); !strings.Contains(got, `"name":"ПроверяемыеРеквизиты","v":"«Вид, Код»"`) {
		t.Errorf("без обработчика – оба обязательных\n%.3000s", got)
	}
	// обработчик завершился исключением: запись обрывается, проверки по списку нет – ни итога, ни «проверит при записи»
	raise := "Процедура ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты)\n\tВызватьИсключение \"сбой\";\n" +
		"КонецПроцедуры\n"
	if got := extFillCheckRun(t, raise); strings.Contains(got, `"name":"ПроверяемыеРеквизиты"`) ||
		strings.Contains(got, `"checked":{`) || !strings.Contains(got, "сбой") {
		t.Errorf("исключение в обработчике проверки – итог или список проверки остался\n%.3000s", got)
	}
	base.Ext = false
	if got := extFillCheckRun(t, obj); strings.Contains(got, "итог проверки заполнения") {
		t.Errorf("без Ext итога нет\n%.1500s", got)
	}
}
