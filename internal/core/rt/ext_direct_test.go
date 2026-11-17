// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): вызов процедуры общего модуля напрямую из сценария кода – параметры
// неизвестны, результат функции (поля структуры) – присваиваниями «результат» журнала этапов.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

const extDirectModule = "Функция ДанныеДляСайта(Объект) Экспорт\nРезультат = Новый Структура;\n" +
	"Результат.Вставить(\"Площадь\", 5);\nРезультат.Вставить(\"Имя\", \"дом\");\nВозврат Результат;\nКонецФункции\n"

func extDirectRun(t *testing.T, call string) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "common" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: "сайт", V: "Сайт"})
				}
			}
		case "existing":
			args[i].V = true
		}
	}
	args = append(args, canon.KV{K: "code", V: canon.O("op", "call", "calls", []any{call})})
	sh := rt.NewShared()
	a := startRunArgs(sh, args)
	a.Loader = func(kind, t, n string) []base.ModuleText {
		if kind == "common" && n == "Сайт" {
			return []base.ModuleText{{Origin: "конфигурация", Text: extDirectModule}}
		}
		if kind == "service" && t == "HTTPService" && n == "Апи" {
			return []base.ModuleText{{Origin: "конфигурация", Text: "Функция Количество(Запрос) Экспорт\n" +
				"Результат = Новый Структура(\"Всего\", 3);\nВозврат Результат;\nКонецФункции\n"}}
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

func TestExtDirect(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	on := extDirectRun(t, "common:Сайт.ДанныеДляСайта")
	for _, w := range []string{`"Вызов напрямую: Сайт.ДанныеДляСайта"`, `"of":"результат","name":"Площадь","v":"5"`,
		`"of":"результат","name":"Имя","v":"«дом»"`} {
		if !strings.Contains(on, w) {
			t.Errorf("нет %s\n%s", w, on)
		}
	}
	if missing := extDirectRun(t, "common:Сайт.Нет"); !strings.Contains(missing, "вызов напрямую Сайт.Нет: процедуры нет") {
		t.Errorf("нет пометки о процедуре, которой нет\n%s", missing)
	}
	// процедура модуля HTTP-сервиса: в каталоге сервисов нет, модуль – по имени
	svc := extDirectRun(t, "service:HTTPService.Апи.Количество")
	for _, w := range []string{`"Вызов напрямую: HTTPService.Апи.Количество"`, `"of":"результат","name":"Всего","v":"3"`} {
		if !strings.Contains(svc, w) {
			t.Errorf("нет %s\n%s", w, svc)
		}
	}
	base.Ext = false
	if off := extDirectRun(t, "common:Сайт.ДанныеДляСайта"); strings.Contains(off, "результат") {
		t.Errorf("без Ext вызова напрямую нет\n%s", off)
	}
}

// TestExtDirectDataProcessor – метод модуля объекта обработки вызовом напрямую: у обработки нет ссылки, тип объекта –
// ОбработкаОбъект.Имя (у порта – KeyError, процедура не исполнялась).
func TestExtDirectDataProcessor(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	run := func() (string, error) {
		v, err := canon.Parse([]byte(extItemsArgs))
		if err != nil {
			t.Fatal(err)
		}
		args := v.(canon.Obj)
		for i := range args {
			switch args[i].K {
			case "meta":
				args[i].V = canon.O("object", "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<MetaDataObject "+
					"xmlns=\"http://v8.1c.ru/8.3/MDClasses\" xmlns:v8=\"http://v8.1c.ru/8.1/data/core\" "+
					"xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n  <DataProcessor uuid=\"1\">\n    <Properties>"+
					"<Name>Тест</Name></Properties>\n    <ChildObjects>\n      <Attribute uuid=\"2\"><Properties><Name>Вид"+
					"</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>\n    </ChildObjects>\n  "+
					"</DataProcessor>\n</MetaDataObject>")
			case "catalog":
				args[i].V = canon.O("common", canon.Obj{}, "global", canon.Obj{}, "objects",
					canon.O("DataProcessor.тест", "Тест"))
			}
		}
		args = append(args, canon.KV{K: "code", V: canon.O("op", "call", "calls", []any{"Выполнить"})})
		a := startRunArgs(rt.NewShared(), args)
		a.Loader = func(kind, typ, n string) []base.ModuleText {
			if kind == "object" && typ == "DataProcessor" && n == "Тест" {
				return []base.ModuleText{{Origin: "конфигурация",
					Text: "Процедура Выполнить() Экспорт\n\tСообщить(\"исполнено\");\nКонецПроцедуры\n"}}
			}
			return []base.ModuleText{}
		}
		var out string
		err = base.CatchAny(func() {
			out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
		})
		return out, err
	}
	base.Ext = true
	out, err := run()
	if err != nil || !strings.Contains(out, "исполнено") {
		t.Errorf("метод обработки не исполнен: %v\n%.800s", err, out)
	}
	base.Ext = false
	if out, err := run(); err == nil && strings.Contains(out, "исполнено") {
		t.Errorf("без Ext – как у порта (KeyError)\n%.400s", out)
	}
}
