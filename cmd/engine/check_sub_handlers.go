// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Обработчик подписки на событие и метод регламентного задания, процедуры которых нет в общем
// модуле или она без Экспорт. 1С такую конфигурацию загружает и CheckConfig молчит (проба 90), а процедуру ищет при
// событии (проба 113, 8.3.27, 12.11): запись каждого объекта-источника подписки падает – «При подписке Имя на событие
// ПередЗаписью произошла ошибка. Метод обработчика события Процедура не найден.», задание – «Метод задания не найден:
// Модуль:Процедура» при каждом запуске (и «Выполнить сейчас»). Процедуру переименовали или сняли с неё Экспорт, подписку
// скопировали из другой конфигурации – объект перестаёт записываться. Число параметров не судим: процедура с одним
// параметром вместо двух и функция вместо процедуры – запись проходит (проба 113).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

var (
	qSubHandler = pyre.MustCompile(`<(Handler|MethodName)>\s*CommonModule\.(\w+)\.(\w+)\s*</\1>`, 0)
	qSubName    = pyre.MustCompile(`<Name>\s*(\w+)\s*</Name>`, 0)
	qSubEvent   = pyre.MustCompile(`<Event>\s*(\w+)\s*</Event>`, 0)
	qSubJob     = pyre.MustCompile(`<ScheduledJob>\s*(\w+)\s*</ScheduledJob>`, 0)
	qSubMethod  = pyre.MustCompile(`<MethodName>([^<]*)</MethodName>`, 0)
	// qSubEventRu – событие подписки по-русски, как его пишет 1С в ошибке («ПередЗаписью»)
	qSubEventRu = func() map[string]string {
		out := map[string]string{}
		for _, e := range viz.Events {
			out[e.Name] = e.Proc
		}
		return out
	}()
)

// handlerErrs – обработчик подписки (EventSubscription) или метод регламентного задания (ScheduledJob) в XML x, процедуры
// которого нет в общем модуле или она без Экспорт; cmod – общий модуль по имени в нижнем регистре (callTargets.cmod).
// Модуля (текста) нет – не судим: общего модуля нет в составе – «Link to unknown method» раздела загрузки. Процедура
// внутри #Если между процедурами и модуль с Перейти (обфусцированный) – не судим.
func handlerErrs(x string, cmod func(mod string) *base.ModuleCtx) []qErr {
	tag := ""
	switch {
	case strings.Contains(x, "<EventSubscription "):
		tag = "Handler"
	case strings.Contains(x, "<ScheduledJob "):
		tag = "MethodName"
	default:
		return nil
	}
	var out []qErr
	for _, g := range qSubHandler.FindIter(x) {
		if g.Group(1) != tag {
			continue
		}
		mod, proc := g.Group(2), g.Group(3)
		m := cmod(py.Lower(mod))
		if m == nil || m.Procs == nil || slices.ContainsFunc(m.Texts, func(t base.ModuleText) bool {
			return qGoto.Search(t.Text) != nil // запутанный модуль: процедуры переименованы
		}) {
			continue
		}
		why := "процедуры «" + proc + "» нет в общем модуле «" + mod + "»"
		if p, _ := m.Procs.Get(py.Lower(proc)); p != nil {
			if p.Export() || p.InPP {
				continue
			}
			why = "процедура «" + p.Name + "» общего модуля «" + mod + "» без Экспорт"
		}
		line := 1 + strings.Count(x[:g.Start(0)], "\n")
		if tag == "MethodName" {
			out = append(out, qErr{line, "Метод задания не найден: " + mod + ":" + proc + " – " + why +
				": регламентное задание падает при каждом запуске"})
			continue
		}
		name, ev, what := "", "", "событие у каждого объекта-источника подписки падает"
		if n := qSubName.Search(x); n != nil {
			name = n.Group(1)
		}
		if e := qSubEvent.Search(x); e != nil {
			ev = e.Group(1)
			if w := qSubEventWhat[ev]; w != "" {
				what = w + " каждого объекта-источника подписки падает"
			}
			if ru := qSubEventRu[ev]; ru != "" {
				ev = ru
			}
		}
		out = append(out, qErr{line, "При подписке " + name + " на событие " + ev + " произошла ошибка. Метод " +
			"обработчика события " + proc + " не найден – " + why + ": " + what})
	}
	return out
}

// qSubEventWhat – что делает с объектом код, на котором падает событие подписки
var qSubEventWhat = map[string]string{"BeforeWrite": "запись", "OnWrite": "запись", "OnSetNewNumber": "запись",
	"OnSetNewCode": "запись", "Posting": "проведение", "UndoPosting": "отмена проведения", "BeforeDelete": "удаление",
	"OnCopy": "копирование", "Filling": "заполнение", "FillCheckProcessing": "проверка заполнения",
	"FormGetProcessing": "открытие формы", "ChoiceDataGetProcessing": "выбор из списка",
	"PresentationGetProcessing": "представление", "PresentationFieldsGetProcessing": "представление"}

// qSubDirs – папки выгрузки подписок и регламентных заданий
var qSubDirs = map[string]bool{"EventSubscriptions": true, "ScheduledJobs": true}

// draftSubHandlers – обработчики подписок и методы заданий, которые 1С не найдёт после правки: XML подписки или задания
// правки – новые ошибки против XML до правки; правка общего модуля убрала процедуру или сняла с неё Экспорт – подписки
// и задания конфигурации вне правки, которые её зовут, с пометкой «модуль вне правки».
func draftSubHandlers(before, after *source.Repo, drafts map[string]string, tb, ta *callTargets) []string {
	var out []string
	files := map[string]bool{}   // XML подписок и заданий вне правки, которые перепроверить
	changed := map[string]bool{} // «модуль.процедура» (нижний регистр), которую правка убрала или сняла с неё Экспорт
	newErrs := func(p, rel, root, x, mark string) {
		was := map[string]int{}
		if old, has, err := before.Read(rel, root); err == nil && has {
			for _, e := range handlerErrs(old, tb.cmod) {
				was[e.text]++
			}
		}
		for _, e := range handlerErrs(x, ta.cmod) {
			if was[e.text] > 0 {
				was[e.text]--
				continue
			}
			out = append(out, p+":"+strconv.Itoa(e.line)+": "+e.text+mark)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, ok := strings.CutPrefix(p, after.Root+"/")
		root := ""
		if !ok && after.ExtRoot != after.Root {
			if r, in := strings.CutPrefix(p, after.ExtRoot+"/"); in {
				ext, r2, cut := strings.Cut(r, "/")
				rel, root, ok = r2, after.ExtRoot+"/"+ext, cut
			}
		}
		if !ok {
			continue
		}
		if strings.HasSuffix(rel, ".xml") && qSubDirs[pathDirName("/"+rel)] {
			newErrs(p, rel, root, drafts[p], "")
			continue
		}
		m, isMod := draftModuleOf(rel)
		if !isMod || m.kind != "common" {
			continue
		}
		was, now := tb.cmod(py.Lower(m.name)), ta.cmod(py.Lower(m.name))
		if was == nil || now == nil || was.Procs == nil || now.Procs == nil {
			continue
		}
		for _, pr := range was.Procs.Values() {
			if !pr.Export() || pr.InPP {
				continue
			}
			if q, _ := now.Procs.Get(pr.Key); q == nil || !q.Export() && !q.InPP {
				changed[py.Lower(m.name+"."+pr.Name)] = true
			}
		}
	}
	if len(changed) == 0 {
		return out
	}
	of := func(h string) bool { // «CommonModule.Модуль.Процедура» – процедура, которую правка убрала
		s := strings.Split(strings.TrimSpace(h), ".")
		return len(s) == 3 && s[0] == "CommonModule" && changed[py.Lower(s[1]+"."+s[2])]
	}
	if subs, err := before.EventSubscriptions(); err == nil {
		for _, s := range subs {
			if of(s.Handler) {
				files["EventSubscriptions/"+s.Name+".xml"] = true
			}
		}
	}
	if conf, has, err := before.Read("Configuration.xml", ""); err == nil && has {
		for _, n := range qSubJob.FindAll(conf) {
			rel := "ScheduledJobs/" + n + ".xml"
			if x, has, err := before.Read(rel, ""); err == nil && has {
				if m := qSubMethod.Search(x); m != nil && of(m.Group(1)) {
					files[rel] = true
				}
			}
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		if _, own := drafts[after.Root+"/"+rel]; own {
			continue
		}
		if x, has, err := after.Read(rel, ""); err == nil && has {
			newErrs(after.Root+"/"+rel, rel, "", x, qOthersMark)
		}
	}
	return out
}
