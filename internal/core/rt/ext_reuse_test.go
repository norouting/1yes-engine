// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): итоги ПовтИсп с неизвестным аргументом и общие у прогонов отчёта.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extReuseRun – открытие формы (extItemsArgs), ПриСозданииНаСервере – body; общий модуль ПовтИсп Подписки – cmod;
// facts – факты прогона (nil – нет). → сколько раз исполнилось «Сообщить("тело")» общего модуля.
func extReuseRun(t *testing.T, body, cmod string, facts *rt.Facts) int {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	text := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" + body + "КонецПроцедуры\n"
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", text}}
		case "has":
			args[i].V = []any{"loader", "reuse"}
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "common" {
					cat[j].V = canon.O("подписки", "Подписки")
				}
			}
		case "asked":
			asked := args[i].V.(canon.Obj)
			for j := range asked {
				switch asked[j].K {
				case "loader":
					asked[j].V = []any{[]any{"common", nil, "Подписки", []any{[]any{"конфигурация", cmod}}}}
				case "reuse":
					asked[j].V = []any{[]any{"Подписки", true}}
				}
			}
		}
	}
	a := startRunArgs(rt.NewShared(), args)
	a.Facts = facts
	var out string
	if err := base.CatchAny(func() { out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil)))) }); err != nil {
		t.Fatal(err)
	}
	return strings.Count(out, "тело")
}

const extReuseCmod = "Функция Ф(Параметр) Экспорт\nСообщить(\"тело\");\nВозврат 1;\nКонецФункции\n\n" +
	"Функция Г(Параметр) Экспорт\nСообщить(\"тело\");\nВозврат Параметр;\nКонецФункции\n"

func TestExtReuseUnknownArg(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	cases := []struct {
		name, body string
		half       bool // с Ext повтор – из кеша: тело исполняется вдвое реже
	}{
		{"известный аргумент", "А = Подписки.Ф(1);\nБ = Подписки.Ф(1);\n", false},
		{"неизвестный аргумент", "А = Подписки.Ф(ПараметрыСеанса.Х);\nБ = Подписки.Ф(ПараметрыСеанса.Х);\n", true},
		{"неизвестный итог", "А = Подписки.Г(ПараметрыСеанса.Х);\nБ = Подписки.Г(ПараметрыСеанса.Х);\n", false},
	}
	for _, c := range cases {
		base.Ext = false
		off := extReuseRun(t, c.body, extReuseCmod, nil)
		base.Ext = true
		on := extReuseRun(t, c.body, extReuseCmod, nil)
		if on == 0 || c.half && on*2 != off || !c.half && on != off {
			t.Errorf("%s: тело исполнилось с Ext %d раз, без – %d", c.name, on, off)
		}
	}
}

func TestExtReuseShared(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const body = "А = Подписки.Ф(ПараметрыСеанса.Х);\n"
	other := strings.Replace(extReuseCmod, "Возврат 1;", "Возврат 2;", 1)
	// сценарий до и после правки записывает, прогоны после ReuseJoin читают
	scen := func(cmodA, cmodB string, watch map[rt.ExtWatchKey]bool) (*rt.ReuseShared, *rt.ReuseShared) {
		a, b := rt.NewReuseShared(), rt.NewReuseShared()
		if n := extReuseRun(t, body, cmodA, &rt.Facts{Reuse: a, Watch: watch, Lines: rt.NewExtLines()}); n == 0 {
			t.Fatal("сценарий до правки: тело не исполнилось")
		}
		if n := extReuseRun(t, body, cmodB, &rt.Facts{Reuse: b, Watch: watch, Lines: rt.NewExtLines()}); n == 0 {
			t.Fatal("сценарий после правки: тело не исполнилось")
		}
		rt.ReuseJoin(a, b)
		return a, b
	}
	once := extReuseRun(t, body, extReuseCmod, nil)
	a, b := scen(extReuseCmod, extReuseCmod, nil)
	for side, s := range map[string]*rt.ReuseShared{"до": a, "после": b} {
		if n := extReuseRun(t, body, extReuseCmod, &rt.Facts{Reuse: s}); n != 0 {
			t.Errorf("прогон %s правки: итог сценария не взят, тело исполнилось %d раз", side, n)
		}
	}
	a, b = scen(extReuseCmod, other, nil)
	if n := extReuseRun(t, body, other, &rt.Facts{Reuse: b}); n != once {
		t.Errorf("итог после правки другой – прогон считает сам: тело %d раз, ждали %d", n, once)
	}
	watch := map[rt.ExtWatchKey]bool{{Kind: "common", Obj: "подписки", Proc: "ф"}: true}
	a, _ = scen(extReuseCmod, extReuseCmod, watch)
	onceW := extReuseRun(t, body, extReuseCmod, &rt.Facts{Watch: watch, Lines: rt.NewExtLines()})
	if n := extReuseRun(t, body, extReuseCmod, &rt.Facts{Reuse: a, Watch: watch, Lines: rt.NewExtLines()}); n != onceW {
		t.Errorf("в вызове – процедура правки: прогон считает сам: тело %d раз, ждали %d", n, onceW)
	}
	base.Ext = false
	a, _ = scen(extReuseCmod, extReuseCmod, nil)
	if n := extReuseRun(t, body, extReuseCmod, &rt.Facts{Reuse: a}); n != once {
		t.Errorf("без Ext общих итогов нет: тело %d раз, ждали %d", n, once)
	}
}
