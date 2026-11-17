// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md) Ссылка объекта по ссылке в процедуру (ext_byref_ref.go) и отбор
// наборов движений (ext_mov_filter.go).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

// extArgsModule – случай extBaseArgs с модулем объекта module.
func extArgsModule(t *testing.T, module string) canon.Obj {
	args := extBaseArgs(t)
	for _, kv := range args {
		if kv.K != "asked" {
			continue
		}
		for j, x := range kv.V.(canon.Obj) {
			if x.K != "loader" {
				continue
			}
			var l []any
			for _, it := range x.V.([]any) {
				s := it.([]any)
				if s[0] == "object" {
					s = []any{s[0], s[1], s[2], []any{[]any{"конфигурация", module}}}
				}
				l = append(l, s)
			}
			kv.V.(canon.Obj)[j].V = l
		}
	}
	return args
}

const extByrefRefModule = `
Процедура Очистить(СсылкаНаДокумент)
    Н = РегистрыСведений.Ключи.СоздатьНаборЗаписей();
    Н.Отбор.Номенклатура.Установить(СсылкаНаДокумент);
    Н.Прочитать();
КонецПроцедуры

Процедура ПриЗаписиДокумента(ДокументОбъект, Отказ)
    Очистить(ДокументОбъект.Ссылка);
КонецПроцедуры

Процедура ПриЗаписи(Отказ)
    ПриЗаписиДокумента(ЭтотОбъект, Отказ);
    Очистить(Ссылка);
КонецПроцедуры

Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(ТипЗнч(Ссылка) = Тип("ДокументСсылка.Тест"));
    З.Ключ = Строка(ТипЗнч(Движения.Остатки.Отбор.Регистратор.Значение) = Тип("ДокументСсылка.Тест"));
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`

// Записанный документ передаёт свою ссылку в процедуру (ДокументОбъект.Ссылка и Ссылка модуля объекта), где метод
// неизвестного объекта делает аргумент неизвестным: ссылка – только для чтения, в ОбработкаПроведения тип документа
// известен; регистратор в отборе набора движений – ссылка документа.
func TestExtByrefOwnRef(t *testing.T) {
	got, _ := extBaseRun(extArgsModule(t, extByrefRefModule), extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«Да»"`) {
		t.Errorf("ссылка документа после ПриЗаписи – не ссылка документа: %s", got)
	}
	if !strings.Contains(got, `"Ключ":"«Да»"`) {
		t.Errorf("Движения.Остатки.Отбор.Регистратор.Значение – не ссылка документа: %s", got)
	}
}
