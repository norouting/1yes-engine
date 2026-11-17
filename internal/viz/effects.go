// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/effects.py
//
// Что делает процедура – по коду конфигурации вниз от неё (обратный ход к writers.go, который идёт вверх от места
// записи): какие регистры пишет (набор или менеджер записи, у которого в той же процедуре есть «Записать»), какие
// документы и элементы справочников создаёт, какие константы устанавливает. Вниз – вызовы «Модуль.Процедура(» общих
// модулей, «Менеджер.Имя.Процедура(» модулей менеджера, процедуры того же модуля и запуск по имени строкой
// «"Модуль.Процедура"» (фоновое задание, очередь) – дальше «в фоне». Не прослеживаются (заметка, а не догадка): вызов
// через переменную, имя строкой не вида «Модуль.Процедура», перехваты расширений.
//
// Для регламентного задания (kinds.go): метод задания – процедура общего модуля, его «Что делает» – отсюда.
package viz

import (
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// effManagers – порядок MANAGERS Python (альтернативы _MGR_CALL – в нём).
var effManagers = []string{"InformationRegister", "AccumulationRegister", "AccountingRegister", "CalculationRegister",
	"Document", "Catalog", "DataProcessor", "Report", "ChartOfCharacteristicTypes", "ChartOfAccounts",
	"ChartOfCalculationTypes", "BusinessProcess", "Task", "ExchangePlan"}

// effMgrType – MGR_TYPE: менеджер в коде → вид метаданных.
var effMgrType = func() map[string]string {
	out := map[string]string{}
	for k, v := range wManagers {
		out[v] = k
	}
	return out
}()

const (
	effDepth  = 6   // DEPTH: вызовов вниз от метода – не глубже
	effBudget = 300 // BUDGET: процедур – не больше (дальше – заметка «не до конца»)
	effRegMgr = "РегистрыСведений|РегистрыНакопления|РегистрыБухгалтерии|РегистрыРасчета"
)

var (
	reEffCall    = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)\.([\wЁё]+)\s*\(`, 0)
	reEffMgrCall = func() *pyre.Regexp {
		var alt []string
		for _, t := range effManagers {
			alt = append(alt, wManagers[t])
		}
		return pyre.MustCompile(`(?<![\wЁё.])(`+strings.Join(alt, "|")+`)\.([\wЁё]+)\.([\wЁё]+)\s*\(`, 0)
	}()
	reEffLocal = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)\s*\(`, 0)
	reEffNamed = pyre.MustCompile(`"([\wЁё]+)\.([\wЁё]+)"`, 0)
	reEffWrite = pyre.MustCompile(`(?i)\.\s*(?:Записать|Write)\s*\(`, 0)
	reEffOwn   = pyre.MustCompile(`(?<![\wЁё.])(?:СоздатьНаборЗаписей|СоздатьМенеджерЗаписи)\s*\(`, 0)
)

// effect – EFFECTS: регулярное выражение, вид метаданных ("" – вид по группе менеджера), что делает.
type effect struct {
	re          *pyre.Regexp
	kind, label string
}

var effects = []effect{
	{pyre.MustCompile(`(?<![\wЁё.])(`+effRegMgr+`)\.([\wЁё]+)\.(?:СоздатьНаборЗаписей|СоздатьМенеджерЗаписи)\s*\(`, 0), "", "пишет"},
	{pyre.MustCompile(`(?<![\wЁё.])Документы\.([\wЁё]+)\.СоздатьДокумент\s*\(`, 0), "Document", "создает"},
	{pyre.MustCompile(`(?<![\wЁё.])Справочники\.([\wЁё]+)\.Создать(?:Элемент|Группу)\s*\(`, 0), "Catalog", "создает"},
	{pyre.MustCompile(`(?<![\wЁё.])Константы\.([\wЁё]+)\.Установить\s*\(`, 0), "Constant", "устанавливает"},
}

// effMod – модуль обхода: ("common", Модуль) | ("manager", Тип, Имя).
type effMod struct{ k, a, b string }

type effKey struct {
	mod  effMod
	proc string
}

type effFound struct{ kind, name string }

type effItem struct {
	label  string
	chains []string
	bg     bool
}

// effWalk – Walk: обход вниз от процедуры: тексты модулей – один раз, процедуры – не больше effBudget.
type effWalk struct {
	repo   *source.Repo
	texts  map[effMod]string
	procs  map[effMod]map[string]string
	seen   map[effKey]bool
	cut    bool
	common *py.Dict[string, string]
	found  map[effFound]*effItem
}

func newEffWalk(repo *source.Repo) (*effWalk, error) {
	cat, err := repo.Catalog()
	if err != nil {
		return nil, err
	}
	common := cat.Common
	if common == nil {
		common = py.NewDict[string, string]()
	}
	return &effWalk{repo: repo, texts: map[effMod]string{}, procs: map[effMod]map[string]string{},
		seen: map[effKey]bool{}, common: common, found: map[effFound]*effItem{}}, nil
}

// text – текст модуля основной конфигурации ("" – нет модуля или его не прочитать).
func (w *effWalk) text(mod effMod) (string, error) {
	if x, ok := w.texts[mod]; ok {
		return x, nil
	}
	var got []source.Module
	var err error
	quiet := func(t string) bool { return t == "SourceError" || t == "KeyError" || isOSError(t) }
	if e := py.Catch(func() {
		if mod.k == "manager" {
			got, err = w.repo.ModuleTexts(mod.k, mod.a, mod.b)
		} else {
			got, err = w.repo.ModuleTexts(mod.k, "", mod.a)
		}
	}); e != nil {
		if !quiet(e.Type) {
			panic(e)
		}
		got, err = nil, nil
	}
	if err != nil {
		if !quiet(py.TypeOf(err)) {
			return "", err
		}
		got = nil
	}
	text := ""
	for _, m := range got {
		if m.From == "конфигурация" {
			text = m.Text
			break
		}
	}
	w.texts[mod] = text
	return text, nil
}

// body – тело процедуры proc модуля без комментариев; ok=false – такой процедуры нет.
func (w *effWalk) body(mod effMod, proc string) (string, bool, error) {
	if _, ok := w.procs[mod]; !ok {
		text, err := w.text(mod)
		if err != nil {
			return "", false, err
		}
		lines := strings.Split(text, "\n")
		bodies := map[string]string{}
		for _, p := range wProcedures(text) {
			b := p.b
			if b == 0 {
				b = p.a
			}
			part := make([]string, 0, b-p.a+1)
			for _, x := range lines[min(p.a-1, len(lines)):min(b, len(lines))] {
				part = append(part, reWComment.Sub("", x, 0))
			}
			bodies[py.Lower(p.name)] = strings.Join(part, "\n")
		}
		w.procs[mod] = bodies
	}
	b, ok := w.procs[mod][py.Lower(proc)]
	return b, ok, nil
}

func (w *effWalk) title(mod effMod, proc string) string {
	if mod.k == "common" {
		return mod.a + "." + proc
	}
	return mapOr(wManagers, mod.a) + "." + mod.b + "." + proc
}

func (w *effWalk) add(kind, name, label string, chain []string, bg bool) {
	k := effFound{kind, name}
	it, ok := w.found[k]
	if !ok {
		it = &effItem{label: label, chains: []string{}, bg: bg}
		w.found[k] = it
	}
	it.bg = it.bg && bg
	ch := strings.Join(chain, " → ")
	if len(it.chains) < 3 && !containsStr(it.chains, ch) {
		it.chains = append(it.chains, ch)
	}
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (w *effWalk) run(mod effMod, proc string, chain []string, depth int, bg bool) error {
	key := effKey{mod, py.Lower(proc)}
	if w.seen[key] {
		return nil
	}
	if len(w.seen) >= effBudget || depth > effDepth {
		w.cut = true
		return nil
	}
	w.seen[key] = true
	body, ok, err := w.body(mod, proc)
	if err != nil || !ok {
		return err
	}
	chain = append(append([]string{}, chain...), w.title(mod, proc))
	writes := reEffWrite.Search(body) != nil
	for _, ef := range effects {
		for _, m := range ef.re.FindIter(body) {
			if ef.kind == "" {
				if writes {
					w.add(effMgrType[m.Group(1)], m.Group(2), ef.label, chain, bg)
				}
			} else {
				w.add(ef.kind, m.Group(1), ef.label, chain, bg)
			}
		}
	}
	// модуль менеджера регистра: свой набор записей – без префикса
	if mod.k == "manager" && strings.HasSuffix(mod.a, "Register") && writes && reEffOwn.Search(body) != nil {
		w.add(mod.a, mod.b, "пишет", chain, bg)
	}
	for _, m := range reEffMgrCall.FindIter(body) {
		if err := w.run(effMod{"manager", effMgrType[m.Group(1)], m.Group(2)}, m.Group(3), chain, depth+1, bg); err != nil {
			return err
		}
	}
	for _, m := range reEffCall.FindIter(body) {
		if name, ok := w.common.Get(py.Lower(m.Group(1))); ok && name != "" {
			if err := w.run(effMod{k: "common", a: name}, m.Group(2), chain, depth+1, bg); err != nil {
				return err
			}
		}
	}
	for _, m := range reEffNamed.FindIter(body) {
		if name, ok := w.common.Get(py.Lower(m.Group(1))); ok && name != "" {
			if err := w.run(effMod{k: "common", a: name}, m.Group(2), chain, depth+1, true); err != nil {
				return err
			}
		}
	}
	own := w.procs[mod]
	for _, m := range reEffLocal.FindIter(body) {
		if _, ok := own[py.Lower(m.Group(1))]; ok && py.Lower(m.Group(1)) != py.Lower(proc) {
			if err := w.run(mod, m.Group(1), chain, depth+1, bg); err != nil {
				return err
			}
		}
	}
	return nil
}

// effOrder – ORDER: порядок «что делает» в списке.
var effOrder = map[string]int{"пишет": 0, "создает": 1, "устанавливает": 2}

// effectsOf – of_method: что делает процедура общего модуля → {items: [{type, name, label, info: {rows}}], notes}:
// пишет регистры, создаёт документы и элементы справочников, устанавливает константы; найденное только через запуск
// по имени – с меткой «в фоне».
func effectsOf(repo *source.Repo, module, proc string) (any, error) {
	w, err := newEffWalk(repo)
	if err != nil {
		return nil, err
	}
	start := effMod{k: "common", a: module}
	if name, ok := w.common.Get(py.Lower(module)); ok {
		start.a = name
	}
	if err := w.run(start, proc, nil, 0, false); err != nil {
		return nil, err
	}
	keys := make([]effFound, 0, len(w.found))
	for k := range w.found {
		keys = append(keys, k)
	}
	rank := func(k effFound) int {
		if v, ok := effOrder[w.found[k].label]; ok {
			return v
		}
		return 9
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := rank(keys[i]), rank(keys[j])
		if ri != rj {
			return ri < rj
		}
		if keys[i].kind != keys[j].kind {
			return keys[i].kind < keys[j].kind
		}
		return keys[i].name < keys[j].name
	})
	items := []any{}
	for _, k := range keys {
		it := w.found[k]
		label := it.label
		if it.bg {
			label += " · в фоне"
		}
		rs := []any{}
		for _, ch := range it.chains {
			rs = append(rs, []any{"Как", ch})
		}
		items = append(items, canon.O("type", k.kind, "name", k.name, "label", label, "info", canon.O("rows", rs)))
	}
	notes := []any{"по коду конфигурации вниз от метода: вызов через переменную, имя строкой не вида «Модуль.Процедура» и " +
		"перехваты расширений не прослеживаются"}
	if w.cut {
		notes = append(notes, "обход ограничен по глубине и числу процедур – сделанного может быть больше")
	}
	if b, _, err := w.body(start, proc); err != nil {
		return nil, err
	} else if b == "" {
		notes = append(notes, "метод «"+module+"."+proc+"» в коде не найден")
	}
	return canon.O("items", items, "notes", notes), nil
}
