// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Клиентский код черновика, которого нет в тонком клиенте (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// draftThin – вызовы, «Новый» и чтения глобальных имён модулей формы, общих, команд и управляемого приложения
// черновика, которых нет в тонком клиенте (rt.ThinErrors, rt.ThinVarErrors; реквизиты формы – Form.xml черновика или
// выгрузки, у расширения – и конфигурации), – новые против модуля до правки (та же процедура и ошибка – не новая).
// Путь их не обрывает: в толстом клиенте такой код работает, и в базах клиентов он бывает. Модуль расширения – с
// модулем конфигурации (его процедуры).
func draftThin(repo *source.Repo, drafts map[string]string) ([]string, error) {
	cat, err := repo.Catalog()
	if err != nil {
		return nil, err
	}
	fetch := func(p string) (string, bool, error) {
		b, ok, err := repo.Fetch(p)
		return strings.TrimPrefix(string(b), "\ufeff"), ok, err
	}
	scope := &rt.VarScope{Common: cat.Common, Sides: draftSides(repo, drafts), Global: cat.Global}
	var out []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		var rel string // путь от корня выгрузки; ext – модуль расширения
		ext := false
		switch {
		case repo.ExtRoot != repo.Root && strings.HasPrefix(p, repo.ExtRoot+"/"):
			_, r, ok := strings.Cut(strings.TrimPrefix(p, repo.ExtRoot+"/"), "/")
			if !ok {
				continue
			}
			rel, ext = r, true
		case strings.HasPrefix(p, repo.Root+"/"):
			rel = strings.TrimPrefix(p, repo.Root+"/")
		default:
			continue
		}
		kind := ""
		switch {
		case strings.HasSuffix(rel, "/Ext/Form/Module.bsl"):
			kind = "form"
		case strings.HasPrefix(rel, "CommonModules/") && strings.HasSuffix(rel, "/Ext/Module.bsl"):
			kind = "common"
		case strings.HasSuffix(rel, "/Ext/CommandModule.bsl"): // &НаКлиенте – тонкий клиент (cprobe61d)
			kind = "command"
		case rel == "Ext/ManagedApplicationModule.bsl":
			kind = "application"
		default:
			continue
		}
		var sides *rt.CommonSides
		if kind == "common" { // флаги: XML конфигурации (заимствованный модуль), черновика, кода графа
			xml := strings.TrimSuffix(p, "/Ext/Module.bsl") + ".xml"
			for _, x := range []string{repo.Root + "/" + strings.TrimSuffix(rel, "/Ext/Module.bsl") + ".xml", xml} {
				if t, ok := drafts[x]; ok {
					sides = rt.CommonSidesOf(t)
					break
				}
				t, ok, err := fetch(x)
				if err != nil {
					return nil, err
				}
				if ok {
					sides = rt.CommonSidesOf(t)
					break
				}
			}
		}
		var own rt.Names // реквизиты формы: неизвестны – чтения глобальных имён не судим
		if kind == "form" {
			attrs := py.NewDict[string, *base.FormAttr]()
			found := false
			xmls := []string{repo.Root + "/" + strings.TrimSuffix(rel, "/Form/Module.bsl") + "/Form.xml",
				strings.TrimSuffix(p, "/Form/Module.bsl") + "/Form.xml"}
			for _, x := range slices.Compact(xmls) {
				t, ok := drafts[x]
				if !ok {
					if t, ok, err = fetch(x); err != nil {
						return nil, err
					}
				}
				if ok {
					found = true
					for _, g := range draftAttrRe.FindIter(t) {
						attrs.Set(py.Lower(g.Group(1)), &base.FormAttr{Name: g.Group(1)})
					}
				}
			}
			if found {
				own = attrs
			}
		}
		var before, after []base.ModuleText
		if ext { // процедуры модуля конфигурации – видны модулю расширения
			t, ok, err := fetch(repo.Root + "/" + rel)
			if err != nil {
				return nil, err
			}
			if ok {
				before = append(before, base.ModuleText{Origin: "конфигурация", Text: t})
				after = append(after, base.ModuleText{Origin: "конфигурация", Text: t})
			}
		}
		t, ok, err := fetch(p)
		if err != nil {
			return nil, err
		}
		draft := drafts[p]
		if ext {
			t, draft = checkExtPrep(t), checkExtPrep(draft)
		}
		if ok {
			before = append(before, base.ModuleText{Origin: p, Text: t})
		}
		after = append(after, base.ModuleText{Origin: p, Text: draft})
		errs := func(texts []base.ModuleText) []rt.CompileErr {
			if len(texts) == 0 {
				return nil
			}
			ctx := base.NewModuleCtx(kind, p, texts, "", false)
			out := slices.Concat(rt.ThinErrors(ctx, cat.Global, sides), rt.ThinVarErrors(ctx, texts, scope, own, sides))
			slices.SortStableFunc(out, func(a, b rt.CompileErr) int { return a.Line - b.Line })
			return out
		}
		was := map[[2]string]int{}
		for _, e := range errs(before) {
			was[[2]string{e.Proc, e.Text}]++
		}
		for _, e := range errs(after) {
			if k := [2]string{e.Proc, e.Text}; was[k] > 0 {
				was[k]--
				continue
			}
			out = append(out, p+":"+strconv.Itoa(e.Line)+" "+e.Proc+": "+e.Text)
		}
	}
	return out, nil
}

// withThin – раздел о клиентском коде черновика, которого нет в тонком клиенте (draftThin), – перед первым разделом
// отчёта.
func withThin(text string, items []string) string {
	if len(items) == 0 {
		return text
	}
	section := "## Что 1С не скомпилирует в тонком клиенте – " + strconv.Itoa(len(items)) + "\n" +
		"Клиентский код черновика читает свойство глобального контекста, зовёт функцию или создаёт тип, которых в " +
		"тонком клиенте нет (CheckConfig 1С " +
		"8.3.27): в тонком и веб-клиенте модуль не скомпилируется, в толстом – сработает. Перенеси это на сервер " +
		"(&НаСервере, серверный общий модуль).\n- " + strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
