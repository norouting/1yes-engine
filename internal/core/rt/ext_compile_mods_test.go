// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): модули команды, сеанса, управляемого приложения, HTTP-сервиса, внешнего
// соединения, константы – случаи проб CheckConfig 8.3.27 cprobe61, 61d, 62, 64–66 (01.11).
package rt_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCompileMods(t *testing.T) {
	bodies := []string{"А = Справочники;", "А = Метаданные.Имя;", "А = ПараметрЗапуска;", "А = КодВозвратаДиалога.Да;",
		"А = НетТакойПеременной;", "А = НетТакогоМодуля.Х;", "А = Объект.Ссылка;", "А = ЭтотОбъект;", "А = Элементы;",
		"НетТакойПроцедуры();", "ОткрытьФорму(\"ОбщаяФорма.Отчет\");", "А = СтрНайти(\"а\", \"б\");",
		"А = ПараметрыСеанса.ТекущийПользователь;", "А = БиблиотекаКартинок;", "А = РабочаяДата;"}
	// номера тел, где 1С говорит об ошибке: srv – проверка модуля (ModuleCompileErrs), thin – раздел тонкого клиента
	server := []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 15}
	cases := []struct {
		name, kind, dir string
		srv, thin       []int
	}{
		{"команда &НаСервере", "command", "&НаСервере\n", server, nil},
		{"команда без директивы – сервер", "command", "", server, nil},
		{"команда &НаКлиенте", "command", "&НаКлиенте\n", []int{5, 6, 7, 9, 10}, []int{1, 2, 13, 15}},
		{"команда &НаСервереБезКонтекста – не проверяется", "command", "&НаСервереБезКонтекста\n", nil, nil},
		{"модуль сеанса – сервер", "session", "", server, nil},
		{"модуль HTTP-сервиса – сервер", "service", "", server, nil}, // cprobe62
		{"модуль внешнего соединения – сервер", "external", "", server, nil},
		{"модуль приложения – клиент", "application", "", []int{5, 6, 7, 8, 9, 10}, []int{1, 2, 13, 15}},
	}
	scope := &rt.VarScope{Common: py.NewDict[string, string]()}
	for _, c := range cases {
		var b strings.Builder
		for i, s := range bodies {
			b.WriteString(c.dir + "Процедура П" + strconv.Itoa(i+1) + "()\n\t" + s + "\nКонецПроцедуры\n\n")
		}
		ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: b.String()}}, "", false)
		nums := func(errs []rt.CompileErr) []int {
			var out []int
			for _, e := range errs {
				n, _ := strconv.Atoi(strings.TrimPrefix(e.Proc, "П"))
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
			slices.Sort(out)
			return out
		}
		srv := nums(rt.ModuleCompileErrs(ctx, rt.CompileIn{Scope: scope, Texts: ctx.Texts}))
		thin := nums(slices.Concat(rt.ThinErrors(ctx, nil, nil), rt.ThinVarErrors(ctx, ctx.Texts, scope, nil, nil)))
		if !slices.Equal(srv, c.srv) || !slices.Equal(thin, c.thin) {
			t.Errorf("%s: модуль %v, тонкий %v; ждали %v, %v", c.name, srv, thin, c.srv, c.thin)
		}
	}
}

// Объявления в модулях команды, сеанса, сервиса, внешнего соединения, приложения, менеджеров (cprobe64): Перем и
// оператор тела модуля, Асинх у процедуры, которую платформа компилирует на сервере.
func TestExtDeclMods(t *testing.T) {
	async := func(dir, name string) string {
		return dir + "Асинх Процедура " + name + "()\nКонецПроцедуры\n\n"
	}
	texts := map[string]string{
		"var":  "Перем А1;\nПерем А2 Экспорт;\n\nПроцедура П()\nКонецПроцедуры\n",
		"body": "Процедура П()\nКонецПроцедуры\n\nА = 1;\n",
		"async": async("", "А0") + async("&НаСервере\n", "А1") + async("&НаКлиенте\n", "А2") +
			async("&НаСервереБезКонтекста\n", "А3"),
	}
	cases := []struct {
		kind, typ, name string
		bodyless        bool   // Перем – «только определения процедур», оператор тела – логическое завершение
		async           string // процедуры с ошибкой Асинх
	}{
		{"command", "", "модуль команды", true, "А0 А1"},
		{"session", "", "модуль сеанса", true, "А0 А1 А3"},
		{"service", "", "модуль HTTP-сервиса", true, "А0 А1 А3"},
		{"external", "", "модуль внешнего соединения", false, "А0 А1 А3"},
		{"application", "", "модуль приложения", false, ""},
		{"manager", "Catalog", "менеджер справочника", true, "А0 А1 А3"},
		{"manager", "Constant", "менеджер константы", false, "А0 А1 А3"},
		{"object", "Constant", "менеджер значения константы", false, "А0 А1 А3"},
	}
	for _, c := range cases {
		for _, v := range []string{"var", "body", "async"} {
			ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: texts[v]}}, c.typ, false)
			var got []string
			for _, e := range rt.DeclErrors(ctx, nil) {
				got = append(got, strconv.Itoa(e.Line)+" "+e.Proc+" "+e.Text)
			}
			var want []string
			switch {
			case v == "var" && c.bodyless:
				want = []string{"1  " + rt.ProcOnly}
			case v == "body" && c.bodyless:
				want = []string{"2  " + rt.LogicalEnd}
			case v == "async" && c.async != "":
				lines := map[string]string{"А0": "1", "А1": "5", "А2": "9", "А3": "13"}
				for _, n := range strings.Fields(c.async) {
					want = append(want, lines[n]+" "+n+" "+rt.AsyncDecl)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s, %s:\n got %q\nwant %q", c.name, v, got, want)
			}
		}
	}
}

// Методы формы вне модуля формы – «Процедура или функция с указанным именем не определена» (cprobe65–66).
func TestExtCompileFormMethods(t *testing.T) {
	text := "Процедура П1()\n\tА = РеквизитФормыВЗначение(\"Объект\");\nКонецПроцедуры\n\n" +
		"Процедура П2()\n\tChangeAttributes();\nКонецПроцедуры\n\nПроцедура П3()\n\tА = Форма.РеквизитФормыВЗначение(\"О\");\n" +
		"КонецПроцедуры\n"
	scope := &rt.VarScope{Common: py.NewDict[string, string]()}
	for _, c := range []struct{ kind, typ, want string }{{"common", "", "П1 П2"}, {"object", "Catalog", "П1 П2"},
		{"manager", "Catalog", "П1 П2"}, {"command", "", "П1 П2"}, {"session", "", "П1 П2"}, {"service", "", "П1 П2"},
		{"external", "", "П1 П2"}, {"application", "", "П1 П2"}, {"form", "", ""}} {
		ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, c.typ, false)
		var got []string
		for _, e := range rt.ModuleCompileErrs(ctx, rt.CompileIn{Scope: scope, Texts: ctx.Texts}) {
			if strings.HasPrefix(e.Text, rt.NotDefined) {
				got = append(got, e.Proc)
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: %q, ждали %q", c.kind, g, c.want)
		}
	}
	global := py.NewDict[string, string]()
	global.Set("реквизитформывзначение", "ГлобальныйМодуль") // экспортная процедура глобального модуля – видна
	ctx := base.NewModuleCtx("common", "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
	if got := rt.UndefinedCalls(ctx, global); len(got) != 1 || got[0].Proc != "П2" {
		t.Errorf("глобальный модуль: %v", got)
	}
}
