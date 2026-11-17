// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка в цикле по табличной части объекта под условием на колонку строки: «Для Каждого Строка Из Обременения Цикл
// Если Не Строка.Погасить Тогда Продолжить; ... СообщитьПользователю(Текст, , "Обременения[" + (Строка.НомерСтроки -
// 1) + "].Погасить")» в ОбработкеПроведения, ОбработкеПроверкиЗаполнения. У нового объекта строк нет – цикл не
// исполнялся ни до, ни после правки, а строка «заполнено» (rt/ext_ts_filled.go) – с пустыми колонками: допущение
// перебора «Строка.Погасить = Истина» известного не перекрывает (бенч мутантов 06.11, наборы 23:028 и 24:008 – поле
// сообщения о строке). Здесь у модуля объекта колонка строки цикла по его табличной части («Обременения»,
// «ЭтотОбъект.Обременения») со значением перебора – строкой табличной части в данных сценария «при X»: «Обременения =
// [{Погасить: Истина}]», номер строки – 1. Значение, которого данные сценария не передают (дата), – нет.

// extLoopRow – табличная часть (имя как в коде) и колонка строки цикла loops модуля объекта для имени перебора k
// («строка.колонка», shown – как в коде) со значением данных val. Коллекция – имя, которое процедура присваивает или
// получает параметром (own), – не табличная часть.
func extLoopRow(k, shown string, val any, loops []wLoop, own []string) (ts, col string, ok bool) {
	v, c, ok := strings.Cut(k, ".")
	if !ok || val == wMiss || strings.ContainsAny(c, ".()[") {
		return "", "", false
	}
	var coll bsl.Expr
	for _, l := range loops {
		if l.v == v {
			coll = l.coll // вложенный цикл с той же переменной – ближний
		}
	}
	switch x := coll.(type) {
	case *bsl.N:
		if slices.Contains(own, x.Key) || x.Key == "этотобъект" || x.Key == "thisobject" {
			return "", "", false
		}
		ts = x.Name
	case *bsl.M:
		if r, isN := x.X.(*bsl.N); !isN || r.Key != "этотобъект" && r.Key != "thisobject" || x.Name == "" {
			return "", "", false
		}
		ts = x.Name
	default:
		return "", "", false
	}
	_, col, _ = strings.Cut(shown, ".")
	return ts, col, col != ""
}

// extRowSet – данные d с колонкой col = val первой строки табличной части ts.
func extRowSet(d canon.Obj, ts, col string, val any) canon.Obj {
	row := canon.Obj{}
	if rows, ok := getKV(d, ts).([]canon.Obj); ok && len(rows) > 0 {
		row = rows[0]
	}
	return setKV(d, ts, []canon.Obj{setKV(append(canon.Obj{}, row...), col, val)})
}

// extRowsData – строки перебора ([]canon.Obj) – списком, как их принимают данные сценария (rtValue); прочее – как есть.
func extRowsData(v any) any {
	rows, ok := v.([]canon.Obj)
	if !ok {
		return v
	}
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r
	}
	return out
}
