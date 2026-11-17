// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка в теле цикла по табличной части объекта формы: «Для Каждого Строка Из Объект.Обременения Цикл
// Строка.Погасить = Флаг». Данные сценария – новый объект, табличная часть пуста: тело цикла не исполнялось ни в одном
// прогоне, и отчёт был «без изменений», что бы правка в нём ни меняла (бенч мутантов 7:053). Здесь цикл над правкой –
// условие пути «ЗначениеЗаполнено(Объект.Обременения)» (wCond.ext): перебор «при X» даёт части значение «заполнено» –
// одна строка с пустыми колонками (ext_ts_filled.go), как у объекта, которому пользователь ввёл строку.

// extEachPath – путь path к телу цикла по коллекции coll: и условие «коллекция заполнена», если это табличная часть
// объекта формы («Объект.Имя»).
func extEachPath(path []wCond, coll bsl.Expr) []wCond {
	if !base.Ext {
		return path
	}
	m, ok := coll.(*bsl.M)
	if !ok {
		return path
	}
	if n, ok := m.X.(*bsl.N); !ok || n.Key != "объект" && n.Key != "object" {
		return path
	}
	filled := &bsl.F{Fn: &bsl.N{Key: "значениезаполнено", Name: "ЗначениеЗаполнено"}, Args: []bsl.Expr{coll}}
	return wAppendCond(path, wCond{filled, true, true})
}

// То же условием: «Если Объект.Условия.Количество() > 0 Тогда ... <правка>» – перебор давал Количество() значение
// допущением, а допущение ядру известного не перекрывает: у нового объекта строк нет, ветка правки не исполнялась (бенч
// мутантов 7:035). Число строк больше нуля – данные сценария «Условия = заполнено». Больше одной («Если Не Режим И
// Объект.Статьи.Количество() > 1 Тогда Сообщить(...); Возврат», бенч мутантов 15:035 – граница «> 1» → «> 2») –
// столько пустых строк: «заполнено» – одна строка, и «при Количество() = 2» исполнялся с одной.

// extCountMax – больше строк перебор не вводит: число выше – «заполнено», одна строка.
const extCountMax = 10

// extCountFilled – табличная часть (имя как в коде) для имени перебора k («объект.имя.количество()», текст shown) со
// значением v больше нуля и её данные сценария: «заполнено» или v пустых строк.
func extCountFilled(k, shown string, v any) (string, any, bool) {
	bits := strings.Split(k, ".")
	if !base.Ext || len(bits) != 3 || bits[0] != "объект" && bits[0] != "object" ||
		bits[2] != "количество()" && bits[2] != "count()" || isBool(v) || !py.IsNum(v) || !py.Ge(v, int64(1)) {
		return "", nil, false
	}
	parts := strings.Split(shown, ".")
	if len(parts) != 3 {
		return "", nil, false
	}
	if n, ok := v.(int64); ok && n > 1 && n <= extCountMax {
		rows := make([]canon.Obj, n)
		for i := range rows {
			rows[i] = canon.Obj{}
		}
		return parts[1], rows, true
	}
	return parts[1], "заполнено", true
}

// Так же таблице формы: «Если Договоры.Количество() > 0 Тогда ... <правка>» в команде формы – у только что открытой
// формы таблица пуста, допущение известного не перекрывает (бенч мутантов 18:035). Допущение «Имя.Количество() = N»
// реквизиту формы – данные сценария «ЭтаФорма.Имя»: столько пустых строк (rt/ext_form_rows.go).

// extFormRowsCount – данные сценария data и строки таблиц формы attrs (имя в нижнем регистре → имя) по допущениям vals.
func extFormRowsCount(data, vals canon.Obj, attrs map[string]string) canon.Obj {
	for _, kv := range vals {
		n, ok := strings.CutSuffix(kv.K, ".количество()")
		if !ok {
			n, ok = strings.CutSuffix(kv.K, ".count()")
		}
		name, attr := attrs[n]
		if !ok || !attr || isBool(kv.V) || !py.IsNum(kv.V) || !py.Ge(kv.V, int64(1)) {
			continue
		}
		var rows any = "заполнено"
		if c, ok := kv.V.(int64); ok && c > 1 && c <= extCountMax {
			r := make([]canon.Obj, c)
			for i := range r {
				r[i] = canon.Obj{}
			}
			rows = r
		}
		data = set(data, "ЭтаФорма."+name, rows)
	}
	return data
}

// Так же циклу по таблице формы: «Для Каждого Элем Из ТаблицаПодписантов Цикл Если Элем.Вид = ... Тогда <правка>»
// (бенч мутантов 44:020) – у только что открытой формы таблица пуста, тело цикла не исполнялось ни в одном прогоне.
// Цикл над изменением по имени, которого процедура не присваивает и которое не её параметр и не переменная цикла
// (реквизит формы или переменная модуля), – условие пути «Имя.Количество() > 0»: у реквизита формы – строки данными
// сценария (extFormRowsCount), у прочих имён данных нет.

// extTableLoops – изменениям got процедуры (стороны a и b) – условие числа строк у циклов по чужому имени.
func extTableLoops(a, b *bsl.ProcAST, got []*wChange) {
	if !base.Ext {
		return
	}
	own := extProcNames(a)
	for k := range extProcNames(b) {
		own[k] = true
	}
	for _, ch := range got {
		for _, l := range ch.loops {
			n, ok := l.coll.(*bsl.N)
			if !ok || own[n.Key] {
				continue
			}
			cnt := &bsl.F{Fn: &bsl.M{X: n, Key: "количество", Name: "Количество"}}
			ch.path = wAppendCond(ch.path, wCond{&bsl.Op{Sign: ">", A: cnt, B: &bsl.C{V: int64(0)}}, true, true})
		}
	}
}

// extProcNames – имена процедуры: параметры, Перем, цели присваиваний, переменные циклов (ключи).
func extProcNames(p *bsl.ProcAST) map[string]bool {
	out := map[string]bool{}
	for _, x := range p.Params {
		out[x.Key] = true
	}
	var walk func(block bsl.Block)
	walk = func(block bsl.Block) {
		for _, s := range block {
			switch x := s.(type) {
			case *bsl.Set:
				if n, ok := x.Target.(*bsl.N); ok {
					out[n.Key] = true
				}
			case *bsl.Var:
				for _, v := range x.Names {
					out[v] = true
				}
			case *bsl.Each:
				out[py.Lower(x.Var)] = true
			case *bsl.For:
				out[py.Lower(x.Var)] = true
			}
			for _, sub := range extSubBlocks(s) {
				walk(sub)
			}
		}
	}
	walk(p.Body)
	return out
}
