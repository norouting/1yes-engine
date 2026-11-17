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
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Перебор «при X» по реквизиту формы, который пользователь вводит сам (переключатель, флажок, поле ввода): «Если
// Переключатель = "0" Тогда Элементы.Значение.Видимость = ...». Допущение ядру известного не перекрывает, а реквизит
// формы ядро знает с открытия: пустым или тем, что поставил при создании сам модуль («Переключатель = "2"» по данным
// нового объекта), – данные сценария тоже ставятся до открытия, и модуль их перезаписывает; строку «0» допущением и не
// передать (ядро читает её числом). Пользователь же меняет такой реквизит полем после открытия: значение перебора –
// ввод в поле, привязанное к реквизиту (ПриИзменении поля исполняется, как у ввода сценария).

// extInputTags – поля формы, в которые пользователь вводит значение реквизита.
var extInputTags = map[string]bool{logform + "InputField": true, logform + "RadioButtonField": true,
	logform + "CheckBoxField": true}

// extInputValue – значение v перебора простого имени k – вводом в поле формы: литерал (строка в одну строку, булево,
// целое) или «заполнено» (Если НЕ ЗначениеЗаполнено(Комментарий) Тогда Сообщить(...); Возврат – ввод значения своего
// типа, как у ввода сценария; бенч многострочных мутантов 201:009), имя не присваивает процедура правки (locals).
func extInputValue(k string, v any, locals []string) (any, bool) {
	if strings.ContainsAny(k, ".()[") || slices.Contains(locals, k) {
		return nil, false
	}
	switch x := v.(type) {
	case bool, int64:
		return v, true
	case string:
		return x, !strings.Contains(x, "\n")
	}
	if v == wFilled {
		return "заполнено", true
	}
	return nil, false
}

// extFormInputs – реквизиты формы модуля path (имя в нижнем регистре → имя), к которым привязано поле ввода,
// переключатель или флажок формы.
func extFormInputs(r *source.Repo, path string) map[string]string {
	out := map[string]string{}
	text, ok := extReadText(r, strings.TrimSuffix(path, "/Module.bsl")+".xml")
	if !ok || text == "" {
		return out
	}
	root, err := etree.FromText(text)
	if err != nil {
		return out
	}
	for el := range root.Iter("") {
		if !extInputTags[el.Tag] {
			continue
		}
		if dp, _ := el.FindText(logform + "DataPath"); dp != "" && !strings.Contains(dp, ".") {
			out[py.Lower(dp)] = dp
		}
	}
	return out
}

// extAssumeN – допущений «при X» xs с допущениями ядра (vals) или только с вводом в поле: у каждого вида свой предел,
// ввод не вытесняет допущения.
func extAssumeN(xs []WitnessAssume, vals bool) int {
	n := 0
	for _, a := range xs {
		if (len(a.Values) > 0) == vals {
			n++
		}
	}
	return n
}

// extInputChange – ввод сценария [[реквизит, значение]] из ввода перебора in: только реквизиты, к которым привязано
// поле формы (inputs – extFormInputs).
func extInputChange(in canon.Obj, inputs map[string]string) []any {
	var out []any
	for _, kv := range in {
		if name, ok := inputs[py.Lower(kv.K)]; ok {
			out = append(out, []any{name, kv.V})
		}
	}
	return out
}
