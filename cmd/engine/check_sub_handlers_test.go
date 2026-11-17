// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Обработчик подписки и метод регламентного задания, процедуры которых нет или она без Экспорт
// (check_sub_handlers.go).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func subXML(name, event, handler string) string {
	return "<MetaDataObject>\n\t<EventSubscription uuid=\"1\">\n\t\t<Properties>\n\t\t\t<Name>" + name + "</Name>\n" +
		"\t\t\t<Event>" + event + "</Event>\n\t\t\t<Handler>" + handler + "</Handler>\n\t\t</Properties>\n" +
		"\t</EventSubscription>\n</MetaDataObject>"
}

func jobXML(name, method string) string {
	return "<MetaDataObject>\n\t<ScheduledJob uuid=\"1\">\n\t\t<Properties>\n\t\t\t<Name>" + name + "</Name>\n" +
		"\t\t\t<MethodName>" + method + "</MethodName>\n\t\t</Properties>\n\t</ScheduledJob>\n</MetaDataObject>"
}

const subModule = "Процедура ПередЗаписьюДокумента(Источник, Отказ) Экспорт\nКонецПроцедуры\n" +
	"Процедура ПриЗаписиБезЭкспорта(Источник, Отказ)\nКонецПроцедуры\n" +
	"Процедура ОдинПараметр(Источник) Экспорт\nКонецПроцедуры\n" +
	"Функция Функция(Источник, Отказ) Экспорт\n\tВозврат 1;\nКонецФункции\n" +
	"Процедура Задание()\n\tА = 1;\nКонецПроцедуры\n" +
	"Процедура ЗаданиеЭкспорт(\n\tПараметр = Неопределено) Экспорт\nКонецПроцедуры\n"

// Судим: процедуры нет, она без Экспорт – у подписки и у задания. Не судим: экспортная процедура (и с одним параметром,
// и функция – запись проходит), модуль, которого нет, обработчик не общего модуля, модуль с Перейти.
func TestHandlerErrs(t *testing.T) {
	m := base.NewModuleCtx("common", "Права", []base.ModuleText{{Origin: "конфигурация", Text: subModule}}, "", false)
	mixed := base.NewModuleCtx("common", "Запутанный", []base.ModuleText{{Origin: "конфигурация",
		Text: "функция a(a) ~1: Перейти ~2; ~2: Возврат 1; конецфункции\n"}}, "", false)
	cmod := func(mod string) *base.ModuleCtx {
		switch mod {
		case py.Lower("Права"):
			return m
		case py.Lower("Запутанный"):
			return mixed
		}
		return nil
	}
	cases := []struct{ x, want string }{
		{subXML("Подп", "BeforeWrite", "CommonModule.Права.передзаписьюдокумента"), ""},
		{subXML("Подп", "BeforeWrite", "CommonModule.Права.ОдинПараметр"), ""},
		{subXML("Подп", "OnWrite", "CommonModule.Права.Функция"), ""},
		{subXML("Подп", "OnWrite", "CommonModule.НетМодуля.Процедура"), ""},
		{subXML("Подп", "OnWrite", "Права.Процедура"), ""},
		{subXML("Подп", "OnWrite", "CommonModule.Запутанный.ПриЗаписи"), ""},
		{subXML("Подп", "BeforeWrite", "CommonModule.Права.ПередЗаписьюДокументов"), "6: При подписке Подп на событие " +
			"ПередЗаписью произошла ошибка. Метод обработчика события ПередЗаписьюДокументов не найден – процедуры " +
			"«ПередЗаписьюДокументов» нет в общем модуле «Права»: запись каждого объекта-источника подписки падает"},
		{subXML("Подп", "Posting", "CommonModule.Права.ПриЗаписиБезЭкспорта"), "6: При подписке Подп на событие " +
			"ОбработкаПроведения произошла ошибка. Метод обработчика события ПриЗаписиБезЭкспорта не найден – процедура " +
			"«ПриЗаписиБезЭкспорта» общего модуля «Права» без Экспорт: проведение каждого объекта-источника подписки падает"},
		{jobXML("Зад", "CommonModule.Права.ЗаданиеЭкспорт"), ""},
		{jobXML("Зад", "CommonModule.Права.Задание"), "5: Метод задания не найден: Права:Задание – процедура «Задание» " +
			"общего модуля «Права» без Экспорт: регламентное задание падает при каждом запуске"},
		{jobXML("Зад", "CommonModule.Права.НетТакой"), "5: Метод задания не найден: Права:НетТакой – процедуры " +
			"«НетТакой» нет в общем модуле «Права»: регламентное задание падает при каждом запуске"},
	}
	for i, c := range cases {
		var got []string
		for _, e := range handlerErrs(c.x, cmod) {
			got = append(got, fmt.Sprintf("%d: %s", e.line, e.text))
		}
		if strings.Join(got, "\n") != c.want {
			t.Errorf("%d: %q\nнужно %q", i, strings.Join(got, "\n"), c.want)
		}
	}
}

// Правка общего модуля сняла Экспорт с обработчика подписки и убрала метод задания – подписка и задание вне правки –
// новые ошибки с пометкой; новая подписка правки с процедурой, которой нет, – ошибка без пометки.
func TestDraftSubHandlers(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		conf = "src/cf/Configuration.xml"
		mod  = "src/cf/CommonModules/Права/Ext/Module.bsl"
		sub  = "src/cf/EventSubscriptions/Подп.xml"
		job  = "src/cf/ScheduledJobs/Зад.xml"
		sub2 = "src/cf/EventSubscriptions/Новая.xml"
	)
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		all := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"права": "Права"}, "global": {}, "objects": {}}`}
		for rel, text := range files {
			all["files/"+rel] = text
		}
		for rel, text := range all {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	cfg := "<Configuration><Properties><Name>Конф</Name></Properties><ChildObjects>\n" +
		"\t<CommonModule>Права</CommonModule>\n\t<EventSubscription>Подп</EventSubscription>\n" +
		"\t<ScheduledJob>Зад</ScheduledJob>\n</ChildObjects></Configuration>"
	was := map[string]string{conf: cfg, mod: subModule,
		sub: subXML("Подп", "BeforeWrite", "CommonModule.Права.ПередЗаписьюДокумента"),
		job: jobXML("Зад", "CommonModule.Права.ЗаданиеЭкспорт")}
	now := map[string]string{}
	for k, v := range was {
		now[k] = v
	}
	text := strings.Replace(subModule, "(Источник, Отказ) Экспорт", "(Источник, Отказ)", 1)
	text = strings.Replace(text, "ЗаданиеЭкспорт(", "ЗаданиеДругое(", 1)
	now[mod] = text
	now[sub2] = subXML("Новая", "OnWrite", "CommonModule.Права.НетТакой")
	got, err := draftQueriesGone(open(was), open(now), map[string]string{mod: text, sub2: now[sub2]}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		sub2 + ":6: При подписке Новая на событие ПриЗаписи произошла ошибка. Метод обработчика события НетТакой не " +
			"найден – процедуры «НетТакой» нет в общем модуле «Права»: запись каждого объекта-источника подписки падает",
		sub + ":6: При подписке Подп на событие ПередЗаписью произошла ошибка. Метод обработчика события " +
			"ПередЗаписьюДокумента не найден – процедура «ПередЗаписьюДокумента» общего модуля «Права» без Экспорт: " +
			"запись каждого объекта-источника подписки падает" + qOthersMark,
		job + ":5: Метод задания не найден: Права:ЗаданиеЭкспорт – процедуры «ЗаданиеЭкспорт» нет в общем модуле " +
			"«Права»: регламентное задание падает при каждом запуске" + qOthersMark,
	}
	var hs []string
	for _, g := range got {
		if strings.Contains(g, "При подписке") || strings.Contains(g, "Метод задания") {
			hs = append(hs, g)
		}
	}
	if !slices.Equal(hs, want) {
		t.Errorf("%s\nнужно:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestExtHandlerScan – кеши корпусов ENGINE_HANDLER_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): подписки и регламентные задания из состава конфигурации и расширений – «НАЙДЕНО путь:строка: ошибка».
func TestExtHandlerScan(t *testing.T) {
	roots := os.Getenv("ENGINE_HANDLER_SCAN")
	if roots == "" {
		t.Skip("ENGINE_HANDLER_SCAN не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	for _, dir := range strings.Split(roots, ",") {
		r := source.Open("scan", filepath.Base(dir), "src/cf", dir)
		r.Absent = func(string) bool { return true }
		if _, err := r.Catalog(); err != nil {
			t.Fatal(err)
		}
		tg, err := newCallTargets(r)
		if err != nil {
			t.Fatal(err)
		}
		files := filepath.Join(dir, "files", "src")
		bases := []string{filepath.Join(files, "cf")}
		exts, _ := filepath.Glob(filepath.Join(files, "cfe", "*"))
		bases = append(bases, exts...)
		n, found := 0, 0
		for _, b := range bases {
			c, err := os.ReadFile(filepath.Join(b, "Configuration.xml"))
			if err != nil {
				continue
			}
			for _, kind := range [][2]string{{"EventSubscription", "EventSubscriptions"}, {"ScheduledJob", "ScheduledJobs"}} {
				for _, name := range subTagTexts(string(c), kind[0]) {
					p := filepath.Join(b, kind[1], name+".xml")
					x, err := os.ReadFile(p)
					if err != nil {
						continue
					}
					n++
					rel, _ := filepath.Rel(files, p)
					for _, e := range handlerErrs(strings.TrimPrefix(string(x), "\ufeff"), tg.cmod) {
						found++
						fmt.Printf("НАЙДЕНО %s:%d: %s\n", filepath.ToSlash(rel), e.line, e.text)
					}
				}
			}
		}
		fmt.Printf("КОРПУС %s: подписок и заданий %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), n, found)
	}
}

// subTagTexts – тексты <tag>...</tag> в ChildObjects
func subTagTexts(x, tag string) []string {
	var out []string
	for _, part := range strings.Split(x, "<"+tag+">")[1:] {
		if v, _, ok := strings.Cut(part, "</"+tag+">"); ok {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
