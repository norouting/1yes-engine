// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): поле строки таблицы формы (реквизит – таблица значений).
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// таблица формы заполняется при создании: правка поля новой строки
	mod := func(v string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tСтр = Список.Добавить();\n\tСтр.Имя = \"А\";\n\tСтр.Синоним = " + v + ";\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Имя" id="1"><Type><v8:Type>xs:string</v8:Type></Type></Column>` +
		`<Column name="Синоним" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Column></Columns></Attribute>`
	const table = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(extra ...string) string {
		ra := NewRunner(extFormWitRepoFiles(t, mod(`"Б"`), extra...))
		rb := NewRunner(extFormWitRepoFiles(t, mod(`"В"`), extra...))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	if got := run(attr, table); !strings.Contains(got, `"Список (форма)"`) || !strings.Contains(got, `"Синоним"`) {
		t.Errorf("нет поля строки таблицы формы\n%s", got)
	}
	if got := run(attr); !strings.Contains(got, `"Список (форма)"`) || !strings.Contains(got, `"Синоним"`) {
		t.Errorf("служебный реквизит без таблицы формы: строки читает код формы\n%s", got)
	}
	// дерево формы: поле строки второго уровня
	tree := map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tСтр = Дерево.ПолучитьЭлементы().Добавить();\n\tСтр.Имя = \"А\";\n" +
		"\tПод = Стр.ПолучитьЭлементы().Добавить();\n\tПод.Синоним = \"Б\";\nКонецПроцедуры\n"}
	treeB := map[string]string{extFormWitPath: strings.Replace(tree[extFormWitPath], `"Б"`, `"В"`, 1)}
	treeAttr := strings.Replace(strings.Replace(attr, "Список", "Дерево", 1), "ValueTable", "ValueTree", 1)
	treeTable := strings.ReplaceAll(table, "Список", "Дерево")
	ra := NewRunner(extFormWitRepoFiles(t, tree, treeAttr, treeTable))
	rb := NewRunner(extFormWitRepoFiles(t, treeB, treeAttr, treeTable))
	got := string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	if !strings.Contains(got, `"Дерево (форма)"`) || !strings.Contains(got, `"Синоним"`) {
		t.Errorf("нет поля строки дерева формы\n%s", got)
	}
	// действие со строками таблицы формы: правка убрала очистку таблицы при ответе «Нет»
	clear := func(c string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tСписок.Добавить();\n\tЕсли " + c + " Тогда\n\t\tСписок.Очистить();\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	ops := func() string {
		ra := NewRunner(extFormWitRepoFiles(t, clear("Истина"), attr, table))
		rb := NewRunner(extFormWitRepoFiles(t, clear("Ложь"), attr, table))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	if got := ops(); !strings.Contains(got, `"Список (форма)"`) || !strings.Contains(got, `"Очистить"`) ||
		strings.Contains(got, `"Добавить"`) {
		t.Errorf("нет очистки таблицы формы (или добавление – изменение)\n%s", got)
	}
	base.Ext = false
	if got := run(attr, table); strings.Contains(got, "Синоним") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
	if got := ops(); strings.Contains(got, "Очистить") {
		t.Errorf("без Ext очистка таблицы формы – как у порта\n%s", got)
	}
}
