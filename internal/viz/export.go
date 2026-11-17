// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/logic.py (BASE_TS, _need_value), engine/viz/document.py (RU_OF, _load) – имена для
// internal/service (service/flow_logic.py, flow_attr.py) и значения узлов как у Python
package viz

import (
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
)

// BaseTS – BASE_TS: строка профиля табличной части объекта базы («нет строк», «есть строка»).
var BaseTS = baseTS

// NeedValue – _need_value: значение строки профиля r, при котором часть условия a выполняется; nil – не выбрать.
func NeedValue(a, r any) any { return needValue(a, r) }

// RuOf – RU_OF.get(t, t): тип метаданных по-русски.
func RuOf(t string) string {
	if v, ok := ruOfDoc[t]; ok {
		return v
	}
	return t
}

// Get – d.get(k) у словаря JSON или узла; не словарь – AttributeError.
func Get(d any, k string) any { return jget(d, k) }

// Items – for x in (v or ()): элементы списка.
func Items(v any) []any { return jlist(orList(v)) }

// Truthy – bool(v).
func Truthy(v any) bool { return truthy(v) }

// PyEq – v1 == v2 у значений Python.
func PyEq(a, b any) bool { return pyEq(a, b) }

// PyStr – str(v).
func PyStr(v any) string { return pyStr(v) }

// CopyD – dict(d).
func CopyD(v any) D { return copyD(v) }

// LoadMeta – _load(repo, t, name)[0]: метаданные объекта (реквизиты расширений, раскрытые определяемые типы);
// объекта нет или XML не прочитан – ошибка.
func LoadMeta(repo *source.Repo, t, name string) (m *meta.Meta, err error) {
	err = catchAll(func() {
		l, e := load(repo, t, name)
		throwErr(e)
		m = l.meta
	})
	return m, err
}
