// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Граница цикла «Для Индекс = 0 По Строки.Количество() - 1» изменилась («- 1» → «- 2», «По N» → «По N - 1»): обход
// порта сравнивает у цикла только тела, и правка границы изменением не была – ни перебора, ни «при X», отчёт «без
// изменений» (бенч мутантов 15:023 – последняя строка табличной части в ОбработкеПроверкиЗаполнения не проверялась).
// Здесь граница – условием «начало <= конец» (тело исполняется хоть раз): перебор находит значения, при которых до и
// после правки цикл решает иначе. Число строк табличной части модуля объекта («Строки.Количество()») – данными
// сценария, как у модуля формы «Объект.Строки.Количество()» (ext_witness_each.go).

// extForBound – изменение границы цикла a → b: условие «начало <= конец» | nil.
func extForBound(a, b *bsl.For, path []wCond, loops []wLoop, gates []Gate) *wChange {
	if !base.Ext || wKey(a.From) == wKey(b.From) && wKey(a.To) == wKey(b.To) {
		return nil
	}
	return &wChange{kind: "условие", a: &bsl.Op{Sign: "<=", A: a.From, B: a.To},
		b: &bsl.Op{Sign: "<=", A: b.From, B: b.To}, path: path, loops: loops, lineA: a.At, lineB: b.At, gates: gates}
}

// extObjCount – extCountFilled у модуля объекта: «Имя.Количество()» или «ЭтотОбъект.Имя.Количество()» (имя не
// табличной части данные сценария не используют).
func extObjCount(k, shown string, v any) (string, any, bool) {
	if root, rest, ok := strings.Cut(k, "."); ok && (root == "этотобъект" || root == "thisobject") {
		k = rest
		_, shown, _ = strings.Cut(shown, ".")
	}
	return extCountFilled("объект."+k, "Объект."+shown, v)
}
