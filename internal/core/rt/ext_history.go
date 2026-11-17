// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// История базы примера сверх оракула (только Go, base.Ext; список – conform/EXT.md): ссылки записей регистров на
// документы данных примера (регистратор, партия – документ выпуска).
package rt

import (
	"strconv"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extRecorder – поле записи регистра, значение которого – документ данных примера: «Документ.Имя №N» – N-я запись
// «Документ.Имя» данных примера; ссылку даёт история базы, когда запишет документ (extRecorders).
type extRecorder struct {
	reg   Key2
	row   int
	field string // поле записи в нижнем регистре: «регистратор», «партия»...
	doc   string // ключ данных примера в нижнем регистре: «документ.имя»
	n     int
	text  string
	name  string // регистр – для заметки
}

// extRecorderOf – поле k записи регистра со значением v – регистратор «Документ.Имя №N» → (документ, N) | ok = false –
// не регистратор или не документ данных примера.
func extRecorderOf(k string, v any) (doc string, n int, ok bool) {
	if l := py.Lower(py.Strip(k)); l != "регистратор" && l != "recorder" {
		return "", 0, false
	}
	return extDocValue(v)
}

// extDocValue – значение поля записи «Документ.Имя №N» → (ключ данных примера «документ.имя», N) | ok = false.
func extDocValue(v any) (doc string, n int, ok bool) {
	s, _ := v.(string)
	m := qReTypedNo.FullMatch(py.Strip(s))
	if m == nil {
		return "", 0, false
	}
	if l := py.Lower(m.Group(1)); l != "документ" && l != "document" {
		return "", 0, false
	}
	n, err := strconv.Atoi(m.Group(3))
	if err != nil || n < 1 {
		return "", 0, false
	}
	return "документ." + py.Lower(m.Group(2)), n, true
}

// extDocRef – ссылка документа истории (BaseHistory) по номеру его записи it в данных примера recs: refs[ключ][N-1].
func extDocRef(refs map[string][]base.Value, obj string, recs []any, it any, ref base.Value) {
	if refs[obj] == nil {
		refs[obj] = make([]base.Value, len(recs))
	}
	want, _ := it.(*Dict)
	for i, x := range recs {
		if xd, _ := x.(*Dict); xd != nil && xd == want {
			refs[obj][i] = ref
			return
		}
	}
}

// extRecorders – регистратор записей регистров (extRecorder) – ссылка записанного историей документа → заметки:
// документа нет или он не записан – регистратор пуст. Строки – e.BaseRegs того состояния, в котором история записала
// документы (BaseIsolate копирует их); заметки – после истории (её состояние снимается).
func (e *Engine) extRecorders(pend []extRecorder, refs map[string][]base.Value) []string {
	var notes []string
	for _, p := range pend {
		var ref base.Value
		if got := refs[p.doc]; p.n <= len(got) {
			ref = got[p.n-1]
		}
		rows, _ := e.BaseRegs.Get(p.reg)
		if ref == nil || p.row >= len(rows) {
			if p.field == "регистратор" {
				notes = append(notes, "история базы: регистратора «"+p.text+"» у записи регистра «"+p.name+
					"» среди записанных документов нет – регистратор пуст")
			} else {
				notes = append(notes, "история базы: документа «"+p.text+"» (поле «"+p.field+"» записи регистра «"+
					p.name+"») среди записанных документов нет")
			}
			continue
		}
		rows[p.row].Set(p.field, ref)
	}
	return notes
}
