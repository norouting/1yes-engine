// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Сценарий формы, в котором правка не поменяла ни одного факта поведения, у порта – «без изменений», даже если после
// правки своя процедура вне правки перестала исполняться или стала (убрали вызов ИзменитьЗаголовок(), вызов общего
// модуля формы, заполнение по условию): её действие исполнитель не видит (заголовок формы, неизвестный объект, запись
// не своего объекта), а для пользователя форма изменилась. Вне формы такое отчёт показывает («Путь кода изменился вне
// формы», impPathChanges) – здесь то же для сценариев формы (основного и ext_forms): процедура исполнена (и «может
// быть» – на ветке неизвестного условия) ↔ не исполнена, кроме процедур самой правки, – к прочтению руками.

// extRan – процедура исполнена в прогоне: точно или на ветке неизвестного условия («может быть?»).
func extRan(v any) bool { return pyEq(v, "исполнена") || pyEq(v, "может быть?") }

// ExtFormPathNote – пояснение раздела.
const ExtFormPathNote = "Своя процедура вне правки в сценарии формы перестала исполняться или стала, а её действие " +
	"исполнитель не видит (свойство формы, неизвестный объект) – прочитать руками."

// extFormPaths – раздел «Путь кода формы изменился»: процедура → сценарии.
func extFormPaths(d canon.Obj, touched *Touched) []string {
	if !base.Ext {
		return nil
	}
	// процедуры правки: общего модуля – по имени модуля (одноимённая процедура формы, ПриСозданииНаСервере, и общего
	// модуля, который она зовёт, – разные), остальные – по имени процедуры (модуль формы в журнале – «ФМ»)
	own := map[string]bool{}
	if touched != nil && touched.Edited != nil {
		for path, ps := range touched.Edited.All() {
			mod := ""
			if _, rest, ok := strings.Cut(path, "CommonModules/"); ok {
				mod, _, _ = strings.Cut(rest, "/")
			}
			for _, p := range ps {
				own[py.Lower(mod)+"\x00"+py.Lower(p)] = true
			}
		}
	}
	isOwn := func(mod, name string) bool {
		if strings.Contains(mod, ".") || mod == "ФМ" || slices.Contains(slices.Collect(maps.Values(modShort)), mod) {
			mod = "" // не общий модуль
		}
		return own[py.Lower(mod)+"\x00"+py.Lower(name)]
	}
	got := py.NewDict[string, []string]()
	add := func(changes []any, label string) {
		var hits []string
		for _, c := range changes {
			if !truthy(mustGet(c, "service")) {
				return // поведение видно – пункты в «Что правка меняет»
			}
			a, b := mustGet(c, "a"), mustGet(c, "b")
			if !pyEq(mustGet(c, "kind"), "процедура") || !(pyEq(a, "нет") && extRan(b) || extRan(a) && pyEq(b, "нет")) {
				continue
			}
			key := list(mustGet(c, "key"))
			if len(key) < 3 { // этап, модуль, процедура
				continue
			}
			last := pstr(key[len(key)-1])
			if nm, _, _ := strings.Cut(last, " ["); isOwn(pstr(key[len(key)-2]), nm) {
				continue
			}
			t := pstr(key[len(key)-2]) + "." + last
			if s := pstr(key[len(key)-3]); s != "" {
				t += " (" + s + ")"
			}
			hits = append(hits, t+": "+pstr(a)+" → "+pstr(b))
		}
		for _, t := range hits {
			ls, _ := got.Get(t)
			got.Set(t, append(ls, label))
		}
	}
	add(list(get(d, "changes")), "сценарий формы")
	for _, f := range list(get(d, "ext_forms")) {
		add(list(mustGet(f, "changes")), pstr(mustGet(f, "label")))
	}
	if got.Len() == 0 {
		return nil
	}
	out := []string{"", "## Путь кода формы изменился – " + strconv.Itoa(got.Len()), ExtFormPathNote}
	i := 0
	for text, labels := range got.All() {
		if i == repItems {
			out = append(out, "- ещё "+strconv.Itoa(got.Len()-repItems))
			break
		}
		i++
		line := "- " + text + " – " + labels[0]
		if len(labels) > 1 {
			line += "; ещё сценариев " + strconv.Itoa(len(labels)-1)
		}
		out = append(out, line)
	}
	return out
}
