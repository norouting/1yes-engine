// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"slices"
	"testing"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

func procFactsOf(t *testing.T, text string, f func(*bsl.ProcAST, func(string))) []string {
	t.Helper()
	m := bsl.NewModule(text, "cf/Documents/Д/Ext/ManagerModule.bsl", false)
	var out []string
	for _, p := range m.Procs {
		ast, err := astOf(p)
		if err != nil {
			t.Fatal(err)
		}
		f(ast, func(s string) {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		})
	}
	slices.Sort(out)
	return out
}

func TestPrintFacts(t *testing.T) {
	got := procFactsOf(t, `Процедура ДобавитьКомандыПечати(КомандыПечати) Экспорт
	КомандаПечати = КомандыПечати.Добавить();
	КомандаПечати.МенеджерПечати = "Обработка.ПечатьСчетов";
	КомандаПечати.Идентификатор = "СчетНаОплату";
	КомандаПечати.Представление = НСтр("ru = 'Счет на оплату ''с факсимиле''';
	|en = 'Invoice'");
	КомандаПечати.Обработчик = "УправлениеПечатьюКлиент.Печать";
	Команда = Команды.Добавить();
	Команда.Представление = НСтр("ru = 'Создать на основании'");
	Команда.Обработчик = "СозданиеНаОснованииКлиент.Создать";
	ДобавитьКоманду(КомандаПечати);
	Найденная = КомандыПечати.Найти("Акт", "Идентификатор");
	Найденная.Обработчик = "РеглУчетКлиент.Печать";
	Для Каждого Строка Из КоллекцияКомандПечати Цикл
		Строка.Представление = "Из цикла";
	КонецЦикла;
КонецПроцедуры

Процедура ДобавитьКоманду(Команда)
	Команда.МенеджерПечати = "Обработка.ПечатьАктов";
	Команда.Представление = "Акт";
	Элемент.Представление = "Не команда";
КонецПроцедуры
`, printFacts)
	want := []string{
		"PRINT_HANDLER\t-\tРеглУчетКлиент.Печать",
		"PRINT_HANDLER\t-\tУправлениеПечатьюКлиент.Печать",
		"PRINT_ID\t-\tСчетНаОплату",
		"PRINT_MANAGER\t-\tОбработка.ПечатьАктов",
		"PRINT_MANAGER\t-\tОбработка.ПечатьСчетов",
		"PRINT_OPTION\t-\tАкт",
		"PRINT_OPTION\t-\tИз цикла",
		"PRINT_OPTION\t-\tСчет на оплату 'с факсимиле'",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("факты:\n%q\nждали:\n%q", got, want)
	}
}

func TestNstrRu(t *testing.T) {
	for _, c := range []struct{ code, want string }{
		{`НСтр("en = 'Order'; ru = 'Заказ'")`, "Заказ"},
		{`НСтр("en = 'Order'")`, "Order"},
		{`NStr("ru = ""Заказ"" ")`, "Заказ"},
	} {
		m := bsl.NewModule("Процедура П()\n\tХ = "+c.code+";\nКонецПроцедуры\n", "cf/x.bsl", false)
		ast, err := astOf(m.Procs[0])
		if err != nil {
			t.Fatal(err)
		}
		got, ok := nstrRu(ast.Body[0].(*bsl.Set).Value)
		if !ok || got != c.want {
			t.Errorf("%s: %q %v, ждали %q", c.code, got, ok, c.want)
		}
	}
}

func TestReportRefs(t *testing.T) {
	md := &metaNames{reports: map[string]string{"анализпродаж": "АнализПродаж", "остатки": "Остатки"}}
	got := procFactsOf(t, `Процедура Открыть() Экспорт
	// Отчеты.ВКомментарии.Создать() – не обращение
	Отчет = Отчеты.АнализПродаж.Создать();
	Если Метаданные.Отчеты.Остатки.Макеты.Количество() > 0 Тогда
		Строка = "Отчеты.ВСтроке.Форма";
	КонецЕсли;
	Отчеты.НетТакого.Создать();
	Обработки.АнализПродаж.Создать();
КонецПроцедуры
`, func(ast *bsl.ProcAST, add func(string)) { reportRefs(ast, md, add) })
	if want := []string{"АнализПродаж", "Остатки"}; !slices.Equal(got, want) {
		t.Fatalf("отчёты %q, ждали %q", got, want)
	}
}
