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
)

// Условия веток у фактов «при некоторых данных» (rt/ext_when.go): одно и то же «да?» под разными условиями – изменение
// (правка перевернула или поменяла условие, и сообщение, запись или вызов теперь идут при других данных); значения
// пункта – с условиями: «при «Не (А)»: да?». Совпало значение и условия – как было, «без изменений». Различие только в
// условиях – шаг к видимому, как итог вызова: пункт, только когда больше ничего не видно (extCallOutOnly,
// extObsCallOut).

// extWhenItem – ключ изменения: различие только в условиях веток.
const extWhenItem = "ext_when"

// extWhenMax – условий веток стороны пункта текстом, остальные – числом: в цикле с ветками у каждого прохода условие
// своё (условия веток выше плюс ветка прохода), и пункт «различие только в условиях» перечислял их десятками – строка
// отчёта в десятки килобайт, где одинаковое у «было» и «стало» прятало различие.
const extWhenMax = 3

// extWhenAdd – условия ещё одного события факта со многими значениями (вызов на этапе несколько раз): разные – списком.
func (r *factsRun) extWhenAdd(f *Fact) {
	if r.extWhen != "" && !slices.Contains(f.extWhen, r.extWhen) {
		f.extWhen = append(f.extWhen, r.extWhen)
	}
}

// extWhenOf – условия веток события факта (нет – пусто).
func extWhenOf(w string) []string {
	if w == "" {
		return nil
	}
	return []string{w}
}

// extWhenDiffer – оба факта «при некоторых данных», а наборы условий веток разные (порядок событий – не различие).
func extWhenDiffer(a, b *Fact) bool {
	return a != nil && b != nil && !a.Sure && !b.Sure && (len(a.extWhen) != len(b.extWhen) ||
		slices.ContainsFunc(a.extWhen, func(w string) bool { return !slices.Contains(b.extWhen, w) }))
}

// extWhenPair – значения va и vb пункта с условиями веток: «при «условия»: значение». У стороны – её условия, которых
// нет у другой (до extWhenMax текстом, остальные – числом), общие – числом.
func extWhenPair(fa, fb *Fact, va, vb string) (string, string) {
	return extWhenSide(fa.extWhen, fb.extWhen, va), extWhenSide(fb.extWhen, fa.extWhen, vb)
}

// extWhenSide – значение v стороны с условиями own (other – условия другой стороны).
func extWhenSide(own, other []string, v string) string {
	if len(own) == 0 {
		return v
	}
	var only []string
	for _, w := range own {
		if !slices.Contains(other, w) {
			only = append(only, w)
		}
	}
	common := len(own) - len(only)
	if len(only) == 0 {
		return "только при общих условиях (" + strconv.Itoa(common) + "): " + v
	}
	s := "при «" + strings.Join(head(only, extWhenMax), " / ") + "»"
	if n := len(only) - extWhenMax; n > 0 {
		s += " и ещё " + strconv.Itoa(n) + " своих"
	}
	if common > 0 {
		s += " (общих с другой стороной – " + strconv.Itoa(common) + ")"
	}
	return s + ": " + v
}
