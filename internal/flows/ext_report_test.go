// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtFormMerge – своё (только Go, base.Ext): элементы формы с тем же свойством и теми же значениями – один пункт
// «форма А, Б · видимость»; другое значение или другое свойство – свой пункт. Без Ext – как у порта.
func TestExtFormMerge(t *testing.T) {
	ch := func(item, prop, a, b string) canon.Obj {
		return canon.O("kind", "форма", "key", []any{item, prop}, "a", a, "b", b, "at", "", "service", false)
	}
	d := canon.O("changes", []any{ch("Возраст", "видимость", "неизвестно", "нет"),
		ch("Группа", "видимость", "неизвестно", "нет"), ch("Кнопка", "видимость", "Истина", "нет"),
		ch("Возраст", "доступность", "неизвестно", "нет")})
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		ext  bool
		want []string
	}{
		{true, []string{"## Что правка меняет – 3", "форма Возраст, Группа · видимость: неизвестно → нет",
			"форма Кнопка · видимость: Истина → нет", "форма Возраст · доступность: неизвестно → нет"}},
		{false, []string{"## Что правка меняет – 3", "форма Возраст · видимость, доступность: неизвестно → нет",
			"форма Группа · видимость: неизвестно → нет", "форма Кнопка · видимость: Истина → нет"}},
	} {
		base.Ext = c.ext
		got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("Ext=%v: нет %q\n%s", c.ext, w, got)
			}
		}
	}
}

// TestExtMoveMerge – своё (только Go, base.Ext): операции и поля одного регистра с тем же изменением – один пункт;
// регистр, который перестали писать (… → нет у всех), – один пункт при разных значениях полей (значение – у поля);
// разные значения без знака или другой регистр – свой пункт. Без Ext – как у порта (склейка по последнему элементу).
func TestExtMoveMerge(t *testing.T) {
	ch := func(reg, op, col, a, b string) canon.Obj {
		return canon.O("kind", "движение", "key", []any{reg, op, col}, "a", a, "b", b, "at", "", "service", false)
	}
	d := canon.O("changes", []any{ch("РегистрСведений.Очередь", "Добавить", "", "да?", "нет"),
		ch("РегистрСведений.Очередь", "Записать", "", "да?", "нет"),
		ch("РегистрСведений.Очередь", "поле", "Статус", "Новое?", "нет"),
		ch("РегистрСведений.Очередь", "поле", "Дата", "Истина", "нет"),
		ch("РегистрСведений.Очередь", "поле", "Хеш", "неизвестно?", "нет"),
		ch("РегистрСведений.Другой", "Добавить", "", "да?", "нет"),
		ch("РегистрСведений.Третий", "поле", "А", "1", "2"), ch("РегистрСведений.Третий", "поле", "Б", "3", "4"),
		ch("РегистрСведений.Четвёртый", "Добавить", "", "да", "да?"),
		ch("РегистрСведений.Четвёртый", "Записать", "", "да", "да?")})
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		ext  bool
		want []string
	}{
		{true, []string{"## Что правка меняет – 5",
			"движение РегистрСведений.Очередь · Добавить, Записать · поле · Статус = Новое?, Дата = Истина, Хеш: да? → нет",
			"движение РегистрСведений.Другой · Добавить: да? → нет", "движение РегистрСведений.Третий · поле · А: 1 → 2",
			"движение РегистрСведений.Третий · поле · Б: 3 → 4",
			"движение РегистрСведений.Четвёртый · Добавить, Записать: да → да?"}},
		{false, []string{"## Что правка меняет – 10", "движение РегистрСведений.Очередь · поле · Статус: Новое? → нет",
			"движение РегистрСведений.Очередь · Записать: да? → нет"}},
	} {
		base.Ext = c.ext
		got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("Ext=%v: нет %q\n%s", c.ext, w, got)
			}
		}
	}
}

// TestExtFwriteMerge – своё (только Go, base.Ext): чужая запись, которую правка начала (нет → … у записи и полей) или
// перестала делать, – один пункт с режимом и значениями полей; без знака – как у порта (запись и поле – свои пункты).
func TestExtFwriteMerge(t *testing.T) {
	ch := func(what, col, a, b string) canon.Obj {
		return canon.O("kind", "чужая запись", "key", []any{"Из кода: запись", what, "Записать", col}, "a", a, "b", b,
			"at", "", "service", false)
	}
	d := canon.O("changes", []any{ch("Документ.Акт (новый)", "", "нет", "режим проведение?"),
		ch("Документ.Акт (новый)", "Дата", "нет", "заполнено?"),
		ch("Документ.Акт (новый)", "Сумма", "нет", "неизвестно?"),
		ch("Документ.Договор", "", "режим запись?", "режим решают данные?"),
		ch("Документ.Договор", "Статус", "ВРаботе?", "Утвержден?")})
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		ext  bool
		want []string
	}{
		{true, []string{"## Что правка меняет – 3",
			"чужая запись Документ.Акт (новый) · Записать = режим проведение? · Дата = заполнено?, Сумма (Из кода: запись): нет → да?",
			"чужая запись Документ.Договор · Записать (Из кода: запись): режим запись? → режим решают данные?",
			"чужая запись Документ.Договор · Записать · Статус (Из кода: запись): ВРаботе? → Утвержден?"}},
		{false, []string{"## Что правка меняет – 5",
			"чужая запись Документ.Акт (новый) · Записать · Дата (Из кода: запись): нет → заполнено?"}},
	} {
		base.Ext = c.ext
		got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("Ext=%v: нет %q\n%s", c.ext, w, got)
			}
		}
	}
}

// TestExtRowsMerge – своё (только Go, base.Ext): действия со строками одной таблицы с тем же изменением – один пункт;
// другое изменение (было «да») – свой пункт. Без Ext – как у порта (по пункту на действие).
func TestExtRowsMerge(t *testing.T) {
	ch := func(tab, how, a, b string) canon.Obj {
		return canon.O("kind", "строки", "key", []any{"Открытие формы", tab, how, ""}, "a", a, "b", b, "at", "",
			"service", false)
	}
	d := canon.O("changes", []any{ch("График", "Очистить", "нет", "да?"), ch("График", "Добавить", "нет", "да?"),
		ch("Счета", "Добавить", "нет", "да?"), ch("Счета", "Очистить", "да", "да?")})
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	saved := base.Ext
	defer func() { base.Ext = saved }()
	for _, c := range []struct {
		ext  bool
		want []string
	}{
		{true, []string{"## Что правка меняет – 3", "строки График · Очистить, Добавить (Открытие формы): нет → да?",
			"строки Счета · Добавить (Открытие формы): нет → да?", "строки Счета · Очистить (Открытие формы): да → да?"}},
		{false, []string{"## Что правка меняет – 4", "строки График · Очистить (Открытие формы): нет → да?"}},
	} {
		base.Ext = c.ext
		got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("Ext=%v: нет %q\n%s", c.ext, w, got)
			}
		}
	}
}

// TestExtLibOwn – своё (только Go, base.Ext): сообщение через библиотеку при неизвестных данных, которое вызывает сама
// процедура правки, – в «Что правка меняет»; вызов из другой процедуры и исключение библиотеки – «В библиотеке», как у
// порта.
func TestExtLibOwn(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	ch := func(kind, at string) canon.Obj {
		key := []any{"Вызов напрямую: ЗавершитьПоток", "Ошибка потока"}
		if kind == "исключение" {
			key = append(key, "")
		}
		return canon.O("kind", kind, "key", key, "a", "да?", "b", "нет", "at", at, "service", false)
	}
	edited := py.NewDict[string, []string]()
	edited.Set("src/cf/Catalogs/Тест/Forms/ФормаЭлемента/Ext/Form/Module.bsl", []string{"завершитьпоток"})
	touched := &Touched{Edited: edited, Ran: map[Proc]bool{}}
	for _, c := range []struct {
		ext      bool
		kind, at string
		main     bool
	}{
		{true, "сообщение", "ФМ.ЗавершитьПоток:442 → библ.", true},
		{true, "сообщение", "ФМ.ДругаяПроцедура:12 → библ.", false},
		{true, "исключение", "ФМ.ЗавершитьПоток:442 → библ.", false},
		{false, "сообщение", "ФМ.ЗавершитьПоток:442 → библ.", false},
	} {
		base.Ext = c.ext
		got := ReportMarkdown("т", "Справочник.Тест", canon.O("changes", []any{ch(c.kind, c.at)}), touched, nil)
		if main := strings.Contains(got, "## Что правка меняет – 1"); main != c.main ||
			strings.Contains(got, "## В библиотеке") == c.main {
			t.Errorf("Ext=%v %s %s: в «Что правка меняет» – %v, ждали %v\n%s", c.ext, c.kind, c.at, main, c.main, got)
		}
	}
}

// TestExtLibObjAttr – своё (только Go, base.Ext): реквизит записываемого объекта, который при неизвестных данных ставит
// библиотека (подписка), – в «Что правка меняет»; реквизит другого объекта – «В библиотеке», как у порта.
func TestExtLibObjAttr(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	for _, c := range []struct {
		ext  bool
		obj  string
		main bool
	}{
		{true, "объект", true},
		{true, "Справочник.Другой", false},
		{false, "объект", false},
	} {
		base.Ext = c.ext
		ch := canon.O("kind", "реквизит", "key", []any{"Из кода: запись", c.obj, "ДатаИзменения"}, "a", "нет",
			"b", "неизвестно?", "at", "библиотека", "service", false)
		got := ReportMarkdown("т", "Справочник.Тест", canon.O("changes", []any{ch}), touched, nil)
		if main := strings.Contains(got, "## Что правка меняет – 1"); main != c.main ||
			strings.Contains(got, "## В библиотеке") == c.main {
			t.Errorf("Ext=%v %s: в «Что правка меняет» – %v, ждали %v\n%s", c.ext, c.obj, main, c.main, got)
		}
	}
}

// TestExtTail – своё (только Go, base.Ext): изменения сверх repItems – пунктами со строкой пункта (номер и текст – как
// у полного пункта), а не одним числом; без Ext – как у порта.
func TestExtTail(t *testing.T) {
	var changes []any
	for i := 0; i < repItems+3; i++ {
		changes = append(changes, canon.O("kind", "реквизит", "key", []any{"объект", "Поле" + strconv.Itoa(i)},
			"a", "нет", "b", strconv.Itoa(i), "at", "", "service", false))
	}
	changes = append(changes, canon.O("kind", "сообщение", "key", []any{"Запись", "Нельзя"}, "a", "нет", "b", "да",
		"at", "", "service", false))
	d := canon.O("changes", changes)
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
	for _, w := range []string{"## Что правка меняет – 44", "\nЕщё изменений 4 – строкой пункта, где видно – в данных проверки:\n",
		"\n44. Документ.Тест: сообщение Нельзя"} {
		if !strings.Contains(got, w) {
			t.Errorf("Ext: нет %q\n%s", w, got)
		}
	}
	base.Ext = false
	got = ReportMarkdown("т", "Документ.Тест", d, touched, nil)
	if !strings.Contains(got, "Ещё изменений 4 – в данных проверки.") || strings.Contains(got, "\n41. ") {
		t.Errorf("без Ext хвост – числом, как у порта:\n%s", got)
	}
}
