// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extFormMerge – пункт «форма Элемент · свойство» склеивается по элементам: одно свойство с теми же значениями в тех
// же прогонах у многих элементов – один пункт «форма А, Б, В · свойство». Следствие обрыва пути (отказ записи,
// исключение) – десятки элементов «видимость: неизвестно → нет», которые иначе заслоняют саму причину.
func extFormMerge(k itemKey) bool { return base.Ext && k.kind == "форма" && len(k.key) == 2 }

// extFormSig – подпись склейки: без имени элемента.
func extFormSig(k itemKey, stages, vs []string) string {
	return "f" + string(canon.Encode([]any{k.obj, k.kind, k.key[1], strs(stages), strs(vs)}))
}

// extFormKey – ключ склеенного пункта: элементы через запятую, затем свойство.
func extFormKey(ks []itemKey) []string {
	var names []string
	for _, k := range ks {
		names = append(names, k.key[0])
	}
	return []string{strings.Join(names, ", "), ks[0].key[1]}
}

// extMoveMerge – пункты «движение Регистр · операция» и «движение Регистр · поле · Имя» одного регистра склеиваются,
// если изменение то же в тех же прогонах: «движение Регистр · Добавить, Записать · поле · А, Б». Регистр, который
// правка перестала (было → нет у всех операций и полей) или начала (нет → стало) писать в тех же прогонах, – один
// пункт при любых значениях полей: так же группирует движения перебор (flipGroups, знак + и −). Иначе – пункт на каждую
// операцию и поле: у обрыва пути (исключение, отказ) – десятки пунктов про очереди обмена, за которыми не видно причины.
// Так же – «чужая запись Объект · Записать» и её поля: запись чужого объекта, которую правка начала или перестала
// делать, – один пункт «· Записать = режим проведение? · А = заполнено?, Б»; и «строки Таблица · Очистить» – действия
// со строками одной таблицы с тем же изменением: «строки Таблица · Очистить, Добавить».
func extMoveMerge(k itemKey) bool {
	return base.Ext && (k.kind == "движение" || k.kind == "чужая запись" || k.kind == "строки") && len(k.key) == 3
}

// extMoveSign – "+" (у всех прогонов «нет → ...»: регистр начали писать), "-" («... → нет»: перестали), "" – иначе.
func extMoveSign(xs []*obs) string {
	plus, minus := len(xs) > 0, len(xs) > 0
	for _, x := range xs {
		plus = plus && pyEq(x.a, "нет")
		minus = minus && pyEq(x.b, "нет")
	}
	switch {
	case plus && !minus:
		return "+"
	case minus && !plus:
		return "-"
	}
	return ""
}

// extMoveSig – подпись склейки: регистр без операции и поля; у регистра, который начали или перестали писать, – знак и
// прогоны вместо значений.
func extMoveSig(k itemKey, stages, vs []string, xs []*obs) string {
	if sign := extMoveSign(xs); sign != "" {
		var ws []string
		for _, x := range xs {
			ws = append(ws, x.where.key())
		}
		slices.Sort(ws)
		return "m" + string(canon.Encode([]any{k.obj, k.kind, k.key[0], sign, strs(stages), strs(slices.Compact(ws))}))
	}
	return "m" + string(canon.Encode([]any{k.obj, k.kind, k.key[0], strs(stages), strs(vs)}))
}

// extMoveKey – ключ склеенного пункта: регистр, операции через запятую, затем поля по операции («поле · А, Б»); при
// разных значениях (регистр начали или перестали писать) у поля – его значение с той стороны, где оно есть
// («поле · Статус = Новое?»; «неизвестно» – без значения).
func extMoveKey(ks []itemKey, items *repItemsT) []string {
	_, mixed := extMoveValue(ks, items)
	fw := ks[0].kind == "чужая запись"
	// value – значение с той стороны, где оно есть; "" – без сведений
	value := func(k itemKey) string {
		xs := items.of(k)
		if !mixed || len(xs) == 0 {
			return ""
		}
		v := xs[0].b
		if pyEq(v, "нет") {
			v = xs[0].a
		}
		if s := pstr(v); !strings.HasPrefix(s, "неизвестно") {
			return s
		}
		return ""
	}
	var ops, colOps []string
	opOf := map[string]bool{}
	cols := map[string][]string{}
	for _, k := range ks {
		if k.key[2] == "" {
			op := k.key[1]
			opOf[op] = true
			// у чужой записи – режим («режим проведение?»); «да» – без значения
			if v := value(k); fw && v != "" && v != "да" && v != "да?" {
				op += " = " + v
			}
			ops = append(ops, op)
			continue
		}
		if _, ok := cols[k.key[1]]; !ok {
			colOps = append(colOps, k.key[1])
		}
		col := k.key[2]
		if v := value(k); v != "" { // значение без сведений – только имя поля
			col += " = " + v
		}
		cols[k.key[1]] = append(cols[k.key[1]], col)
	}
	key := []string{ks[0].key[0], strings.Join(ops, ", ")}
	for _, op := range colOps {
		if fw && opOf[op] { // поля той же операции чужой записи – без повтора операции
			key = append(key, strings.Join(cols[op], ", "))
			continue
		}
		key = append(key, op+" · "+strings.Join(cols[op], ", "))
	}
	return key
}

// extMoveValue – «было → стало» склеенного пункта движений: одно у всех – оно; разные (регистр начали или перестали
// писать) – «нет → да» или «да → нет» («?» – если где-то при некоторых данных), mixed = true.
func extMoveValue(ks []itemKey, items *repItemsT) (string, bool) {
	var xs []*obs
	for _, k := range ks {
		xs = append(xs, items.of(k)...)
	}
	values := map[string]bool{}
	maybe := false
	for _, x := range xs {
		values[string(canon.Encode([]any{x.a, x.b}))] = true
		maybe = maybe || strings.HasSuffix(pstr(x.a), "?") || strings.HasSuffix(pstr(x.b), "?")
	}
	if len(values) <= 1 {
		return "", false
	}
	yes := "да"
	if maybe {
		yes = "да?"
	}
	if extMoveSign(xs) == "+" {
		return "нет → " + yes, true
	}
	return yes + " → нет", true
}

// Сообщение пользователю и действие платформы через библиотеку (ОбщегоНазначенияКлиент.СообщитьПользователю БСП,
// открытие формы общим модулем) при неизвестных данных – «да?» и место «Модуль.Процедура:строка → библ.» – порт относит
// к «В библиотеке при некоторых данных» (скорее путь исполнителя), даже когда библиотеку вызывает сама процедура
// правки: правку, которая убрала или добавила сообщение, отчёт показывал «Поведение своего кода не изменилось». Здесь
// такой пункт – в «Что правка меняет»; исключения библиотеки – как у порта.

// Реквизит записываемого объекта, который при неизвестных данных ставит библиотека (подписка ПередЗаписью из скрытой
// подсистемы: «Если Источник.ДополнительныеСвойства.Свойство("НеОбновлятьДатуИзменения") Тогда Возврат; ...
// Источник.ДатаИзменения = ТекущаяДата()»), порт тоже относит к «В библиотеке при некоторых данных», а это поле
// объекта, которое уйдёт в базу: правка, которая убрала флаг для подписки, давала «Поведение своего кода не
// изменилось» (бенч мутантов 4:006). Здесь такой пункт – в «Что правка меняет».

// extLibObjAttr – (base.Ext) реквизит записываемого объекта, который ставит библиотека.
func extLibObjAttr(x *obs) bool {
	return base.Ext && x.kind == "реквизит" && len(x.key) > 2 && pyEq(x.key[1], "объект")
}

// extLibOwn – (base.Ext) сообщение или действие библиотеки, которое вызывает процедура правки (touched.Edited).
func extLibOwn(x *obs, touched *Touched) bool {
	if !base.Ext || touched == nil || touched.Edited == nil || x.kind != "сообщение" && x.kind != "действие" {
		return false
	}
	site, ok := strings.CutSuffix(x.at, " → библ.")
	if !ok {
		return false
	}
	if i := strings.LastIndexByte(site, ':'); i >= 0 {
		site = site[:i]
	}
	proc := py.Lower(site[strings.LastIndexByte(site, '.')+1:])
	for _, ns := range touched.Edited.All() {
		if slices.Contains(ns, proc) {
			return true
		}
	}
	return false
}

// repTail – пунктов хвоста «Что правка меняет» строкой пункта; дальше – числом.
const repTail = 400

// extTail – пункты сверх repItems строкой пункта, с тем же номером и текстом, что у полного пункта: агент видит каждое
// изменение правки, а не первые 40 (R1 бенча SDD 04.11: 78 изменений, 38 – только числом; среди хвоста – сообщения и
// форма, они в порядке пунктов последние). Где видно – в данных проверки. nil – хвоста нет или без Ext.
func extTail(main [][]itemKey, items *repItemsT) []string {
	if !base.Ext || len(main) <= repItems {
		return nil
	}
	rest := main[repItems:]
	out := []string{"Ещё изменений " + strconv.Itoa(len(rest)) + " – строкой пункта, где видно – в данных проверки:"}
	for i, ks := range head(rest, repTail) {
		out = append(out, strconv.Itoa(repItems+i+1)+". "+repHead(ks, items))
	}
	if len(rest) > repTail {
		out = append(out, "Ещё изменений "+strconv.Itoa(len(rest)-repTail)+" – в данных проверки.")
	}
	return out
}
