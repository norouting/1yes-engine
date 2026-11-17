// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md) Перепроведение записанного документа: Movements.Own (engine repost).
package rt_test

import (
	"os"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Записанный документ, данные которого прогон знает целиком (Own), проводится как новый: запрос проведения по его
// табличной части (временные таблицы, Загрузить в набор – случай как в ERP) читает данные прогона, записи те же, что у
// нового с той же строкой, ОбработкаЗаполнения не исполняется. Без Own и с выключенным base.Ext ссылка записанного
// документа – объект базы, записанный – «новый после заполнения», как у Python.
func TestExtMovementsOwnDoc(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/movements_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	var args canon.Obj
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		if n, _ := row.Get("name"); strings.HasPrefix(n.(string), "test_movements.test_records_like_erp_through_temp_tables_and_load") {
			a, _ := row.Get("args")
			args = a.(canon.Obj)
			break
		}
	}
	if args == nil {
		t.Fatal("нет случая test_records_like_erp_through_temp_tables_and_load")
	}
	// записанный документ: строка табличной части – в данных (у нового её добавляет пользователь)
	row := canon.O("$dict", []any{[]any{"Номенклатура", "заполнено"}, []any{"Количество", int64(3)}})
	existing := make(canon.Obj, 0, len(args))
	for _, kv := range args {
		switch kv.K {
		case "existing":
			kv.V = true
		case "changes":
			kv.V = []any{}
		case "data":
			kv.V = canon.O("$dict", []any{[]any{"Склад", "Основной"}, []any{"Статус", "Подтвержден"},
				[]any{"Товары", canon.O("$list", []any{row})}})
		}
		existing = append(existing, kv)
	}
	records := func(args canon.Obj, ext, own bool) string {
		saved := base.Ext
		base.Ext = ext
		defer func() { base.Ext = saved }()
		a := startRunArgs(rt.NewShared(), args)
		a.Movements.Own = own
		res := startRunPlain(formcode.Run(a), base.NewDumper(nil)).(canon.Obj)
		mv, _ := res.Get("movements")
		var out []any
		for _, m := range mv.([]any) {
			o := m.(canon.Obj)
			reg, _ := o.Get("register")
			written, _ := o.Get("written")
			rows, _ := o.Get("rows")
			out = append(out, []any{reg, written, rows})
		}
		return string(canon.Encode(out))
	}
	fresh := records(args, true, false)
	if !strings.Contains(fresh, `"AccumulationRegister.Остатки",true,[{`) {
		t.Fatalf("новый документ: нет записей Остатки: %s", fresh)
	}
	if got := records(existing, true, true); got != fresh {
		t.Errorf("записанный с Own:\n  %s\nновый:\n  %s", got, fresh)
	}
	before := records(existing, false, false)
	if before == fresh {
		t.Errorf("записанный без Own – как новый (ссылка не объект базы): %s", before)
	}
	if got := records(existing, true, false); got != before {
		t.Errorf("base.Ext без Own:\n  %s\nкак у Python:\n  %s", got, before)
	}
	if got := records(existing, false, true); got != before {
		t.Errorf("Own без base.Ext:\n  %s\nкак у Python:\n  %s", got, before)
	}
	// ОбработкаЗаполнения: записанный без Own – «новый после заполнения» (как у Python), с Own – перепроведение, 1С
	// заполнение не зовёт
	filled := withFilling(t, existing)
	notes := func(ext, own bool) string {
		saved := base.Ext
		base.Ext = ext
		defer func() { base.Ext = saved }()
		a := startRunArgs(rt.NewShared(), filled)
		a.Movements.Own = own
		res := startRunPlain(formcode.Run(a), base.NewDumper(nil)).(canon.Obj)
		n, _ := res.Get("notes")
		return string(canon.Encode(n))
	}
	const fillNote = "заполнение нового объекта (ОбработкаЗаполнения)"
	if n := notes(true, false); !strings.Contains(n, fillNote) {
		t.Errorf("без Own заполнения нет: %s", n)
	}
	if n := notes(false, true); !strings.Contains(n, fillNote) {
		t.Errorf("Own без base.Ext – заполнения нет: %s", n)
	}
	if n := notes(true, true); strings.Contains(n, fillNote) {
		t.Errorf("с Own – заполнение: %s", n)
	}
}

// withFilling – args с ОбработкаЗаполнения в модуле объекта (ставит реквизит, которого нет в данных).
func withFilling(t *testing.T, args canon.Obj) canon.Obj {
	const fill = "\nПроцедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
		"    Статус = \"Черновик\";\nКонецПроцедуры\n"
	out := make(canon.Obj, 0, len(args))
	patched := false
	for _, kv := range args {
		if kv.K == "asked" {
			asked := make(canon.Obj, 0)
			for _, x := range kv.V.(canon.Obj) {
				if x.K == "loader" {
					var l []any
					for _, it := range x.V.([]any) {
						s := it.([]any)
						if s[0] == "object" {
							src := s[3].([]any)[0].([]any)
							s = []any{s[0], s[1], s[2], []any{[]any{src[0], src[1].(string) + fill}}}
							patched = true
						}
						l = append(l, s)
					}
					x.V = l
				}
				asked = append(asked, x)
			}
			kv.V = asked
		}
		out = append(out, kv)
	}
	if !patched {
		t.Fatal("нет модуля объекта в ответах загрузчика")
	}
	return out
}
