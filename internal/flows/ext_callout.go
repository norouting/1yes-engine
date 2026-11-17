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
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Итог вызова процедуры правки (rt/ext_callout.go): прогоны отчёта пишут в журнал, что процедуры правки вернули
// вызывающему (результат функции, параметры по ссылке) и с какими аргументами они зовут процедуры вне правки. Это
// пункт отчёта, только когда прогон больше ничего не меняет: иначе правку видно и так, а итог вызова – промежуточный
// шаг к тому же.

// extWatchOf – процедуры правки edited ключами rt.ExtWatchKey (модули форм, общие, объектов, менеджеров, наборов
// записей).
func extWatchOf(repo *source.Repo, edited *py.Dict[string, []string]) map[rt.ExtWatchKey]bool {
	out := map[rt.ExtWatchKey]bool{}
	for path, ns := range edited.All() {
		k, ok := extWatchMod(repo, path)
		if !ok {
			continue
		}
		for _, n := range ns {
			k.Proc = py.Lower(n)
			out[k] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// extWatchMod – ключ процедуры правки модуля path без имени процедуры; ok=false – модуль вида, которого Watch не знает.
func extWatchMod(repo *source.Repo, path string) (rt.ExtWatchKey, bool) {
	switch md := impModule(repo, path); md.mk {
	case "form":
		return rt.ExtWatchKey{Kind: "form"}, true
	case "common":
		return rt.ExtWatchKey{Kind: "common", Obj: py.Lower(md.name)}, true
	case "object", "manager", "recordset":
		return rt.ExtWatchKey{Kind: md.mk, Type: md.kind, Obj: py.Lower(md.name)}, true
	}
	return rt.ExtWatchKey{}, false
}

// extCallOutOnly – изменения прогона без «итог вызова» и запросов (extBehind) и различий только в условиях веток
// (ext_when.go), если есть другие (не служебные и не «в библиотеке при некоторых данных» – как у extObsCallOut): это
// пункт, только когда больше ничего не видно.
func extCallOutOnly(changes []any) []any {
	keys := make([][2]any, len(changes))
	for i, c := range changes {
		if k := list(mustGet(c, "key")); pyEq(mustGet(c, "kind"), "реквизит") && len(k) > 2 {
			keys[i] = [2]any{k[1], k[2]}
		}
	}
	drop := extBareDrop(keys) // сам вызов процедуры, о которой есть другой итог
	var kept []any
	for i, c := range changes {
		if !drop[i] {
			kept = append(kept, c)
		}
	}
	changes = kept
	var other []any
	shown := false
	for _, c := range changes {
		if k := list(mustGet(c, "key")); pyEq(mustGet(c, "kind"), "реквизит") && len(k) > 1 && extBehind(k[1]) ||
			truthy(get(c, extWhenItem)) {
			continue
		}
		other = append(other, c)
		o := obsOf(c, "", where{})
		shown = shown || !truthy(mustGet(c, "service")) && (!repLibOf(o) || extLibObjAttr(o))
	}
	if !shown {
		return changes
	}
	return other
}

// extObsCallOut – (base.Ext) пункты отчёта без «итог вызова» и запросов, если есть другие: то же правило на весь отчёт
// (итог вызова в одном прогоне, видимое изменение – в другом). Другие – те, что идут в «Что правка меняет»: пункт
// «в библиотеке при некоторых данных» (исключение библиотеки на допущениях «при X») правку не показывает.
func extObsCallOut(xs []*obs, touched *Touched) []*obs {
	if !base.Ext {
		return xs
	}
	keys := make([][2]any, len(xs))
	for i, x := range xs {
		if x.kind == "реквизит" && len(x.key) > 2 {
			keys[i] = [2]any{x.key[1], x.key[2]}
		}
	}
	drop := extBareDrop(keys) // сам вызов процедуры, о которой есть другой итог
	var kept []*obs
	for i, x := range xs {
		if !drop[i] {
			kept = append(kept, x)
		}
	}
	xs = kept
	var other []*obs
	shown := false
	for _, x := range xs {
		if !(x.kind == "реквизит" && len(x.key) > 1 && extBehind(x.key[1])) && !x.extWhen {
			other = append(other, x)
			shown = shown || !repLibOf(x) || extLibOwn(x, touched) || extLibObjAttr(x)
		}
	}
	if !shown {
		return xs
	}
	return other
}

// extBareSuffix – имя «сам вызов» итога вызова процедуры правки: «Процедура · вызов» (rt/ext_callout.go).
const extBareSuffix = " · вызов"

// extBareDrop – пункты «итог вызова · Процедура · вызов», о процедуре которых есть другой итог вызова или
// присваивание правки («Процедура · результат», «Процедура · Форма.Итого»): сам вызов – запасной пункт, когда
// процедура ничего другого не показывает. keys – (of, имя) ключа пунктов «реквизит» (нет – nil).
func extBareDrop(keys [][2]any) []bool {
	str := func(x any) string {
		if x == nil {
			return ""
		}
		return pstr(x)
	}
	named := map[string]bool{}
	for _, k := range keys {
		name := str(k[1])
		if (pyEq(k[0], rt.ExtCallOutOf) || pyEq(k[0], rt.ExtSetOf)) && !strings.HasSuffix(name, extBareSuffix) {
			if p, _, ok := strings.Cut(name, " · "); ok {
				named[p] = true
			}
		}
	}
	drop := make([]bool, len(keys))
	for i, k := range keys {
		name := str(k[1])
		drop[i] = pyEq(k[0], rt.ExtCallOutOf) && strings.HasSuffix(name, extBareSuffix) &&
			named[strings.TrimSuffix(name, extBareSuffix)]
	}
	return drop
}
