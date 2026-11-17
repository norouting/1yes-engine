// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): свойство элемента формы, переданное по ссылке, – и неопределённым значением.
package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// Общий модуль ставит видимость по опции и реквизиту объекта (как ПродажиСервер.УстановитьДоступностьДоговора):
// у записанного объекта реквизит неизвестен – видимость тоже, а не прежняя «Истина» элемента.
func TestExtByrefItems(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const cmod = "Процедура Установить(Объект, Доступность, Видимость) Экспорт\n" +
		"\tИсп = ПолучитьФункциональнуюОпцию(\"Х\") И ЗначениеЗаполнено(Объект.Вид);\n" +
		"\tДоступность = Исп;\n\tВидимость = Исп;\nКонецПроцедуры\n"
	mk := func(form string) *source.Repo { return extByrefRepo(t, form, cmod) }
	head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tМ.Установить(Объект, Элементы.Вид.Доступность, Элементы.Вид.Видимость);\n"
	before, after := mk(head+"КонецПроцедуры\n"), mk(head+"\tЭлементы.Вид2.Видимость = Элементы.Вид.Видимость;\nКонецПроцедуры\n")
	for _, c := range []struct {
		ext      bool
		existing bool
		want     string
	}{
		{true, false, "нет → Ложь: сценарий формы\n"},
		{true, true, "нет → неизвестно: сценарий формы\n"},
		{false, true, "нет → Истина (ФМ.ПриСозданииНаСервере:4)\n"}, // порт: прежнее значение элемента
	} {
		base.Ext = c.ext
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", c.existing, "data", canon.Obj{}, "change",
			[]any{}, "write", false, "post", false, "session_date", nil, "fo", canon.O("Х", true), "flow", false)
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, c.want) {
			t.Errorf("Ext=%v, записанный=%v: ждали «%s»:\n%s", c.ext, c.existing, c.want, text)
		}
	}
}

// extByrefRepo – extFormWitRepo с полем Вид2 и общим модулем М (cmod).
func extByrefRepo(t *testing.T, form, cmod string) *source.Repo {
	t.Helper()
	r := extFormWitRepo(t, form, `<InputField name="Вид2" id="5"><DataPath>Объект.Вид</DataPath></InputField>`)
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
	return r
}

// Объект.Свойство у данных формы в общем модуле (ПродажиСервер.УстановитьДоступностьДоговора): реквизит – Истина и
// значение, иначе – неизвестно, как у порта.
func TestExtObjProperty(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
		"\tМ.Установить(Объект, Элементы.Вид.Видимость);\n"
	for _, c := range []struct{ name, want string }{
		{"Вид", "Вид2 · видимость: нет → Ложь"},             // реквизит: есть, значение – из данных
		{"НетТакого", "Вид2 · видимость: нет → неизвестно"}, // не реквизит: как у порта
	} {
		cmod := "Процедура Установить(Объект, Видимость) Экспорт\n\tЗначение = Неопределено;\n" +
			"\tВидимость = Объект.Свойство(\"" + c.name + "\", Значение) И Значение = \"Б\";\nКонецПроцедуры\n"
		before := extByrefRepo(t, head+"КонецПроцедуры\n", cmod)
		after := extByrefRepo(t, head+"\tЭлементы.Вид2.Видимость = Элементы.Вид.Видимость;\nКонецПроцедуры\n", cmod)
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.O("Вид", "А"), "change",
			[]any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, c.want) {
			t.Errorf("%s: ждали «%s»:\n%s", c.name, c.want, text)
		}
	}
}
