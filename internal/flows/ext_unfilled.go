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
	"github.com/1yes-pro/engine/internal/py"
)

// Сценарий формы нового объекта не записал его: обязательный реквизит пуст (rt/ext_unfilled.go), и обработчики записи
// после проверки заполнения у нового объекта не исполнил никто – сценарий записанного объекта ветку «Если ЭтоНовый()»
// не проходит, «при ЭтоНовый() = Истина» известного не перекрывает (бенч мутантов 3:054: убранное
// «УстановитьСсылкуНового» в ПередЗаписью справочника – «без изменений»). Здесь, если сценарий исполнил не все
// процедуры правки, – тот же сценарий нового объекта с «заполнено» у незаполненных обязательных: прогон и его разница –
// место «сценарий формы, новый объект, заполнено «Имя»»; он же – сценарий для «при X» (ext_formwit.go).
//
// То же, если процедуры правки сценарий исполнил, но разницы не показал: правка до проверки заполнения
// (ОбработкаЗаполнения нового объекта) ставит реквизит, которого нет на форме, – он виден только в записи, а запись
// оборвал пустой обязательный, и прогон показывал «без изменений» (разрыв найден разбором бенча мутантов 62:046).

// extUnfilledVariant – сценарий spec нового объекта с «заполнено» у обязательных, которые не дали записать прогону run
// (до правки); ok=false – не нужен (on – как у extVariant): объект записанный, запись прошла, имена уже в данных или
// сценарий исполнил все процедуры правки (ran) и показал разницу (changed).
func extUnfilledVariant(spec Spec, run *Run, ran map[Proc]bool, changed bool, ra, rb *Runner,
	edited *py.Dict[string, []string], on bool) (canon.Obj, extWitBase, bool) {
	if !base.Ext || !on || run == nil || truthy(get(spec, "existing")) {
		return nil, extWitBase{}, false
	}
	all := true
	for path, ns := range edited.All() {
		for _, n := range ns {
			all = all && ran[Proc{path, n}]
		}
	}
	if all && changed {
		return nil, extWitBase{}, false
	}
	data, _ := get(spec, "data").(canon.Obj)
	data = append(canon.Obj{}, data...)
	var shown []string
	for _, x := range list(get(run.Result, "ext_unfilled")) {
		n := pstr(x)
		if n == "" || get(data, n) != nil {
			continue
		}
		data = set(data, n, "заполнено")
		shown = append(shown, "«"+n+"»")
	}
	if len(shown) == 0 {
		return nil, extWitBase{}, false
	}
	label := "сценарий формы, новый объект, заполнено " + strings.Join(shown, ", ")
	s := with(spec, "data", data)
	x := extRunPair(s, label, "variant", ra, rb, edited)
	return x, extRanBase(s, label, x), true
}

// Прогон «при X» (ext_formwit.go): X меняет и проверку заполнения – обработчик проверки снимает обязательные только при
// одних значениях («Если Не ЭтоГруппа Тогда Если Не Использовать Тогда <все проверяемые – в непроверяемые>»), и при X
// запись обрывается на пустом обязательном: процедуру правки после проверки (ПередЗаписью) прогон не исполнил, «без
// изменений» (бенч мутантов 50:035: «ПометкаУдаления И Использовать» → «ИЛИ» в ветке групп справочника). Здесь такой
// прогон повторяется с «заполнено» у этих обязательных, как вариант нового объекта выше; в метке – «заполнено «Имя»».

// extWitUnfilled – данные data прогона «при X» с «заполнено» у обязательных, которые не дали записать его прогону run
// (до правки), и их подписи; nil – повтор не нужен: прогон x (extRunPair) исполнил процедуру правки proc модуля path,
// прогон до правки упал или незаполненных, которых нет в данных, нет.
func extWitUnfilled(x canon.Obj, run *Run, data canon.Obj, path, proc string) (canon.Obj, []string) {
	if run == nil {
		return nil, nil
	}
	for _, r := range list(get(x, "ran")) {
		if p := list(r); pstr(p[0]) == path && py.Lower(pstr(p[1])) == py.Lower(proc) {
			return nil, nil
		}
	}
	data = append(canon.Obj{}, data...)
	var shown []string
	for _, n := range list(get(run.Result, "ext_unfilled")) {
		if s := pstr(n); s != "" && get(data, s) == nil {
			data = set(data, s, "заполнено")
			shown = append(shown, "«"+s+"»")
		}
	}
	if len(shown) == 0 {
		return nil, nil
	}
	return data, shown
}

// extFilledLabel – подпись сценария head с «заполнено» у обязательных shown (к списку, если он в конце подписи).
func extFilledLabel(head string, shown []string) string {
	if strings.HasSuffix(head, "»") && strings.Contains(head, ", заполнено «") {
		return head + ", " + strings.Join(shown, ", ")
	}
	return head + ", заполнено " + strings.Join(shown, ", ")
}
