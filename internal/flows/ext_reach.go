// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Правка, до которой не дошли ни сценарий формы, ни контексты вне формы, чаще всего вызывается из форм: модуль формы
// другого объекта, печать и обработки, которые зовут только формы. Отчёт сам открывает такие формы: путь вызовов вверх
// от неисполненной процедуры правки до процедур модулей форм; по описанию формы (Form.xml) – команды, которые их
// вызывают (нажать), события формы (открыть; чтение и запись – записанный объект и запись), остальные события формы и
// элементов (начало выбора, выбор строки, оповещение – вызвать). Каждая форма – прогон до и после правки, его разница –
// пункты отчёта с местом «форма Вид.Имя.Форма».

const (
	extReachForms   = 4   // форм вне сценария на отчёт
	extReachChanges = 6   // изменений полей на форму
	extReachEvents  = 6   // событий элементов и формы на форму
	extReachDepth   = 6   // уровней вызовов вверх от правки
	extReachProcs   = 300 // процедур в обходе на одну правку
)

// ExtReachNote – пояснение места «форма ...» в отчёте.
const ExtReachNote = "«форма Вид.Имя.Форма» – правку не исполнили ни сценарий, ни места записи вне формы, а вызывает " +
	"её эта форма: исполнитель открыл её сам (изменить – поля, чьё ПриИзменении на пути к правке, дважды – обработчик " +
	"помнит прошлый ввод; нажать – команды; событие – начало выбора, выбор строки, оповещение формы; записанный – " +
	"с чтением объекта)."

// extFormWrite – события формы, которые исполняет запись; extFormRead – чтение записанного объекта.
var (
	extFormWrite = map[string]bool{"BeforeWrite": true, "BeforeWriteAtServer": true, "OnWriteAtServer": true,
		"AfterWriteAtServer": true, "AfterWrite": true, "FillCheckProcessingAtServer": true}
	extFormRead = map[string]bool{"OnReadAtServer": true}
	// extFormOpen – события формы, которые исполняет открытие (остальные – событием: rt/ext_events.go)
	extFormOpen = map[string]bool{"OnCreateAtServer": true, "OnOpen": true, "BeforeLoadDataFromSettingsAtServer": true,
		"OnLoadDataFromSettingsAtServer": true}
)

// extFormEntry – форма, из которой вызывается неисполненная правка: модуль формы, процедуры формы на пути к правке,
// сколько таких правок; depth – процедура формы (нижний регистр) → вызовов от неё до правки (0 – сама правка).
type extFormEntry struct {
	file  string
	procs []string
	edits int
	depth map[string]int
}

// extRuOf – вид метаданных по-русски (Document → Документ) для base сценария.
var extRuOf = func() map[string]string {
	m := map[string]string{}
	for ru, en := range source.RuTypes.All() {
		m[en] = ru
	}
	return m
}()

// extFormEntries – формы, из которых путь вызовов ведёт к неисполненным процедурам правки: обход вызывающих вверх
// (процедуры общих модулей и менеджеров – по имени, экспортные методы модуля объекта – вызовом через точку в модулях,
// где есть имя объекта); формы, до которых доходит больше правок, – первыми.
func (ix *impIx) extFormEntries(unreached []Proc) []extFormEntry {
	by := py.NewDict[string, *extFormEntry]()
	for _, u := range unreached {
		type node struct {
			file, proc string
			depth      int
		}
		queue := []node{{u.Path, u.Name, 0}}
		seen := map[[2]string]bool{{u.Path, py.Lower(u.Name)}: true}
		reached := map[string]bool{}
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			md := impModule(ix.before, n.file)
			if md.mk == "form" {
				e, ok := by.Get(n.file)
				if !ok {
					e = &extFormEntry{file: n.file, depth: map[string]int{}}
					by.Set(n.file, e)
				}
				if d, ok := e.depth[py.Lower(n.proc)]; !ok || n.depth < d {
					e.depth[py.Lower(n.proc)] = n.depth
				}
				if !slices.ContainsFunc(e.procs, func(p string) bool { return py.Lower(p) == py.Lower(n.proc) }) {
					e.procs = append(e.procs, n.proc)
				}
				if !reached[n.file] {
					reached[n.file] = true
					e.edits++
				}
			}
			if n.depth >= extReachDepth {
				continue
			}
			ups := ix.callers(n.file, n.proc)
			if md.mk == "object" {
				ups = append(ups, ix.extObjCallers(n.file, n.proc, md.name)...)
			}
			for _, c := range ups {
				k := [2]string{c.File, py.Lower(c.Proc)}
				if seen[k] || len(seen) >= extReachProcs {
					continue
				}
				seen[k] = true
				queue = append(queue, node{c.File, c.Proc, n.depth + 1})
			}
		}
	}
	out := []extFormEntry{}
	for _, e := range by.Values() {
		out = append(out, *e)
	}
	slices.SortStableFunc(out, func(a, b extFormEntry) int {
		return cmp.Or(b.edits-a.edits, cmp.Compare(a.file, b.file))
	})
	return out
}

// extObjCallers – кто вызывает экспортный метод модуля объекта через переменную объекта: «.Метод(» в модулях, где
// встречается имя объекта (Обработки.Имя.Создать(), ДанныеФормыВЗначение ...).
func (ix *impIx) extObjCallers(file, proc, name string) []impCaller {
	var p *impProc
	for _, x := range ix.procs(file, "before") {
		if py.Lower(x.Name) == py.Lower(proc) {
			p = x
		}
	}
	if p == nil || !p.Export {
		return nil
	}
	var out []impCaller
	low := py.Lower(name)
	for _, h := range ix.find("."+proc+"(", BSL) {
		if h.File == file || !strings.Contains(py.Lower(ix.text(h.File, "before")), low) {
			continue
		}
		if c := impEnclosing(ix.procs(h.File, "before"), h.Line); c != nil {
			out = append(out, impCaller{h.File, c.Name, h.Line})
		}
	}
	return out
}

// extObjTable – элемент el формы – таблица с табличной частью объекта («Объект.Товары»).
func extObjTable(el *etree.Element) bool {
	p, _ := el.FindText("{*}DataPath")
	head, ts, ok := strings.Cut(py.Strip(p), ".")
	head = py.Lower(head)
	return extLocal(el.Tag) == "Table" && ok && (head == "объект" || head == "object") && ts != "" &&
		!strings.Contains(ts, ".")
}

// extListForm – форма root – форма списка или выбора: основной реквизит – динамический список.
func extListForm(root *etree.Element) bool {
	for _, a := range root.FindAll("{*}Attributes/{*}Attribute") {
		if m, _ := a.FindText("{*}MainAttribute"); py.Strip(m) == "true" {
			t, _ := a.FindText("{*}Type/{*}Type")
			return strings.Contains(t, "DynamicList")
		}
	}
	return false
}

// extReadsObjRow – процедура on модуля формы file берёт строку табличной части объекта: текущие данные таблицы формы с
// ней (root – описание формы), строку по индексу «Объект.ТЧ[...]» или обходит её строки «Для Каждого ... Из
// Объект.ТЧ Цикл» – у нового объекта строк нет, тело цикла не исполнялось ни до, ни после правки (бенч мутантов
// 66:039: обход не той табличной части).
func (ix *impIx) extReadsObjRow(file string, on map[string]bool, root *etree.Element) bool {
	var pats []string
	if items := root.Find("{*}ChildItems"); items != nil {
		for el := range items.Iter("") {
			if name, _ := el.Get("name"); name != "" && extObjTable(el) {
				p, _ := el.FindText("{*}DataPath")
				_, ts, _ := strings.Cut(py.Strip(p), ".")
				pats = append(pats, py.Lower("элементы."+name+".текущиеданные"), py.Lower("items."+name+".currentdata"),
					py.Lower("объект."+ts+"["), py.Lower("object."+ts+"["))
			}
		}
	}
	for _, p := range ix.procs(file, "after") {
		if text := py.Lower(p.Text); on[py.Lower(p.Name)] && (slices.ContainsFunc(pats, func(x string) bool {
			return strings.Contains(text, x)
		}) || extEachObjTs(text)) {
			return true
		}
	}
	return false
}

// extEachObjTs – текст процедуры (в нижнем регистре) обходит табличную часть объекта формы: «из объект.<имя> цикл»
// («in object.<имя> do»), имя – одно, без точек и индекса.
func extEachObjTs(text string) bool {
	words := strings.Fields(text)
	for i := 0; i+2 < len(words); i++ {
		if words[i] != "из" && words[i] != "in" || words[i+2] != "цикл" && words[i+2] != "do" {
			continue
		}
		for _, p := range []string{"объект.", "object."} {
			if name, ok := strings.CutPrefix(words[i+1], p); ok && name != "" && !strings.ContainsAny(name, ".[(") {
				return true
			}
		}
	}
	return false
}

// extLocal – имя тега без пространства имён.
func extLocal(tag string) string {
	if i := strings.LastIndexByte(tag, '}'); i >= 0 {
		return tag[i+1:]
	}
	return tag
}

// extFormSpec – сценарий формы entry: base и форма по пути модуля; нажать – команды, чьё действие на пути к правке;
// события формы на пути – записанный объект (чтение) и запись. label – как место в отчёте; ok=false – форма не
// разбирается (нет описания или вида).
func (ix *impIx) extFormSpec(e extFormEntry) (Spec, string, bool) {
	_, rel := Split(ix.before, e.file)
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return nil, "", false
	}
	ru, ok := extRuOf[impKindOfDir[parts[0]]]
	if !ok {
		return nil, "", false
	}
	base, form := ru+"."+parts[1], ""
	if i := slices.Index(parts, "Forms"); i >= 0 && i+1 < len(parts) {
		form = parts[i+1]
	} else if parts[0] != "CommonForms" {
		return nil, "", false
	}
	xmlPath := strings.TrimSuffix(e.file, "/Module.bsl") + ".xml"
	text := ix.text(xmlPath, "after")
	if text == "" {
		text = ix.text(xmlPath, "before")
	}
	root, err := etree.FromText(text)
	if text == "" || err != nil {
		return nil, "", false
	}
	on := map[string]bool{}
	for _, p := range e.procs {
		on[py.Lower(p)] = true
	}
	var press []string
	existing, write := false, false
	for _, c := range root.FindAll("{*}Commands/{*}Command") {
		name, _ := c.Get("name")
		if a, ok := c.FindText("{*}Action"); ok && on[py.Lower(py.Strip(a))] && name != "" {
			press = append(press, name)
		}
	}
	// события элементов (кроме ПриИзменении – это изменение поля) и формы (кроме открытия, чтения и записи) на пути:
	// пользователь вызывает их сам – нажатие «Элемент:Событие»; ближние к правке – первыми. Событие таблицы с
	// табличной частью объекта (строки: удаление, выбор, активизация, изменение) – на записанном объекте: событие
	// строки бывает, когда строки есть, а у нового объекта табличные части пусты – связанные строки («НайтиСтроки» по
	// полю текущей, затем «Удалить») не находились ни до, ни после правки
	type event struct {
		press string
		depth int
		rows  bool
	}
	var events []event
	addEvent := func(item, name, h string, rows bool) {
		x := item + rt.ExtEventSep + name
		if !slices.ContainsFunc(events, func(v event) bool { return v.press == x }) {
			events = append(events, event{x, e.depth[h], rows})
		}
	}
	for _, ev := range root.FindAll("{*}Events/{*}Event") {
		name, _ := ev.Get("name")
		if h := py.Lower(py.Strip(ev.Text)); on[h] {
			existing = existing || extFormRead[name] || extFormWrite[name]
			write = write || extFormWrite[name]
			if !extFormRead[name] && !extFormWrite[name] && !extFormOpen[name] && name != "" {
				addEvent("", name, h, false)
			}
		}
	}
	// поля, чьё ПриИзменении на пути к правке: пользователь меняет поле; ближние к правке – первыми (поле, чей
	// обработчик правка изменила сама, не вытесняют поля, которые зовут её через цепочку вызовов)
	type field struct {
		name, h string
		depth   int
	}
	var fields []field
	if items := root.Find("{*}ChildItems"); items != nil {
		for el := range items.Iter("") {
			name, _ := el.Get("name")
			for _, ev := range el.FindAll("{*}Events/{*}Event") {
				h := py.Lower(py.Strip(ev.Text))
				n, _ := ev.Get("name")
				if n == "OnChange" && name != "" && on[h] &&
					!slices.ContainsFunc(fields, func(f field) bool { return f.name == name }) {
					fields = append(fields, field{name, h, e.depth[h]})
				} else if n != "OnChange" && n != "" && name != "" && on[h] {
					addEvent(name, n, h, extObjKinds[impKindOfDir[parts[0]]] && extObjTable(el))
				}
			}
		}
	}
	slices.SortStableFunc(fields, func(a, b field) int { return cmp.Compare(a.depth, b.depth) })
	var change []string
	again := map[string]bool{} // обработчик помнит прошлый ввод – поле меняется дважды: ext_change_twice.go
	for _, f := range fields[:min(len(fields), extReachChanges)] {
		change = append(change, f.name)
		again[f.name] = ix.extKeepsInput(e.file, f.h)
	}
	// строка табличной части объекта на пути к правке – тоже на записанном объекте: команда или продолжение диалога,
	// которые берут текущую строку таблицы («Элементы.Участники.ТекущиеДанные», «Объект.Участники[Позиция]»), у нового
	// объекта обрывались на ней (строки нет – Неопределено или индекс за границей) до и после правки (бенч мутантов 7:022)
	if !existing && extObjKinds[impKindOfDir[parts[0]]] && ix.extReadsObjRow(e.file, on, root) {
		existing = true
	}
	spec := canon.O("base", base, "form", nil, "existing", existing, "data", canon.Obj{}, "change", []any{},
		"write", write, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	label := "форма " + base
	if form != "" {
		spec = with(spec, "form", form)
		label += "." + form
	}
	if len(change) > 0 {
		var ch []any
		names := slices.Clone(change)
		for i, x := range change {
			ch = append(ch, []any{x, Filled})
			if again[x] {
				ch, names[i] = append(ch, []any{x, extChangeAgain}), x+" дважды"
			}
		}
		spec = with(spec, "change", ch)
		label += " (изменить: " + strings.Join(names, ", ") + ")"
	}
	slices.SortStableFunc(events, func(a, b event) int { return cmp.Compare(a.depth, b.depth) })
	var call []string
	choice := false
	for _, v := range events[:min(len(events), extReachEvents)] {
		if v.rows && !existing {
			spec, existing = with(spec, "existing", true), true
		}
		press = append(press, v.press)
		item, name, _ := strings.Cut(v.press, rt.ExtEventSep)
		call = append(call, strings.TrimPrefix(item+"."+name, "."))
		choice = choice || item != "" && name == "ValueChoice"
	}
	// ВыборЗначения таблицы платформа вызывает только в режиме выбора: форму списка или выбора открыли для выбора
	// (Параметры.РежимВыбора = Истина), её код ставит режим таблице («Элементы.Список.РежимВыбора =
	// Параметры.РежимВыбора») и по нему решает ветки обработчика. Открытая просто списком, она шла мимо правки в
	// обработчике до и после неё (бенч мутантов 31:038)
	choice = choice && extListForm(root)
	if choice {
		spec = with(spec, "data", canon.Obj{{K: "Параметры.РежимВыбора", V: true}})
	}
	if len(press) > 0 {
		pa := make([]any, len(press))
		for i, x := range press {
			pa[i] = x
		}
		spec = append(spec, canon.KV{K: "press", V: pa})
		if n := len(press) - len(call); n > 0 {
			label += " (нажать: " + strings.Join(press[:n], ", ") + ")"
		}
		if len(call) > 0 {
			label += " (событие: " + strings.Join(call, ", ") + ")"
		}
	}
	if choice {
		label += " (открыта для выбора)"
	}
	if write {
		label += " (запись)"
	} else if existing {
		label += " (записанный)"
	}
	return spec, label, true
}

// extReach – прогоны форм, из которых вызывается правка, которую не исполнил ни сценарий формы, ни контекст вне формы
// (hit): [{"label", "base", "changes", "error": [до, после], "ran": [[модуль, процедура]]}].
func extReach(before, after *source.Repo, edited *py.Dict[string, []string], hit map[Proc]bool, ra, rb *Runner,
	mainBase, mainForm string) ([]any, []extWitBase) {
	var unreached []Proc
	for p, ns := range edited.All() {
		for _, n := range ns {
			if !hit[Proc{p, n}] {
				unreached = append(unreached, Proc{p, n})
			}
		}
	}
	if len(unreached) == 0 {
		return nil, nil
	}
	ix := newImpIx(before, after, edited, nil)
	out := []any{}
	var bases []extWitBase // сценарии форм для «при X» (ext_formwit.go): что исполнили
	for _, e := range ix.extFormEntries(unreached) {
		if len(out) >= extReachForms {
			break
		}
		spec, label, ok := ix.extFormSpec(e)
		if !ok || pyEq(get(spec, "base"), mainBase) && pyEq(get(spec, "form"), mainForm) &&
			len(list(get(spec, "press"))) == 0 && len(list(get(spec, "change"))) == 0 {
			continue // та же форма, что у сценария, без нажатий и изменений – её уже исполнили
		}
		x := extRunPair(spec, label, "form", ra, rb, edited)
		out, bases = append(out, x), append(bases, extRanBase(spec, label, x))
	}
	return out, bases
}

// extRunPair – сценарий spec до и после правки: {"label", "kind", "base", "changes", "error": [до, после], "ran",
// "took"} (took – секунд на оба прогона: цена отчёта в журнале engine check).
func extRunPair(spec Spec, label, kind string, ra, rb *Runner, edited *py.Dict[string, []string]) canon.Obj {
	return extRunSides(spec, spec, label, kind, ra, rb, edited)
}

// extRunPairA – extRunPair и прогон до правки (nil – упал): ext_unfilled.go.
func extRunPairA(spec Spec, label, kind string, ra, rb *Runner, edited *py.Dict[string, []string]) (canon.Obj, *Run) {
	t0 := time.Now()
	runA, errA := caught(ra, spec)
	if errA != nil {
		runA = nil
	}
	return extRunRuns(t0, spec, spec, label, kind, runA, errA, rb, edited), runA
}

// extRunSides – extRunPair со своим сценарием на каждой стороне (вызов процедуры, которую правка переименовала, –
// старым именем до правки и новым после, ext_rename.go).
func extRunSides(spec, specB Spec, label, kind string, ra, rb *Runner, edited *py.Dict[string, []string]) canon.Obj {
	t0 := time.Now()
	runA, errA := caught(ra, spec)
	return extRunRuns(t0, spec, specB, label, kind, runA, errA, rb, edited)
}

// extRunRuns – extRunSides с готовым прогоном до правки runA (errA – его ошибка; t0 – его начало).
func extRunRuns(t0 time.Time, spec, specB Spec, label, kind string, runA *Run, errA error, rb *Runner,
	edited *py.Dict[string, []string]) canon.Obj {
	runB, errB := caught(rb, specB)
	x := canon.O("label", label, "kind", kind, "base", pstr(mustGet(spec, "base")), "changes", []any{},
		"error", []any{nil, nil}, "ran", []any{}, "took", math.Round(time.Since(t0).Seconds()*10)/10)
	msg := func(err error) any {
		if err == nil {
			return nil
		}
		if m, ok := PyExcText(err); ok {
			return m
		}
		return err.Error()
	}
	if errA != nil || errB != nil {
		return with(x, "error", []any{msg(errA), msg(errB)})
	}
	d, err := Compare(runA, runB, slices.Clone(edited.Keys()))
	if err != nil {
		return x
	}
	var ran []any
	for _, r := range []*Run{runA, runB} {
		if b, err := NewBrief(r, nil); err == nil {
			for _, p := range SortedProcs(Ran(b)) { // порядок – не обхода map: данные отчёта одни на одних входах
				ran = append(ran, []any{p.Path, p.Name})
			}
		}
	}
	return with(x, "changes", list(mustGet(d, "changes")), "ran", ran)
}

// extObjKinds – виды объектов, у которых форма открывает новый или записанный объект.
var extObjKinds = map[string]bool{"Document": true, "Catalog": true, "BusinessProcess": true, "Task": true,
	"ChartOfCharacteristicTypes": true, "ChartOfAccounts": true, "ExchangePlan": true}

// ExtVariantNote – пояснение места «сценарий формы, новый (записанный) объект».
const ExtVariantNote = "«сценарий формы, новый объект» («записанный объект») – тот же сценарий на другом объекте: " +
	"правка часто ведёт себя по-разному на новом и на записанном."

// extVariant – сценарий формы на другом объекте: записанный ↔ новый, те же данные, нажатия и запись (и он же – для
// «при X», ext_formwit.go); ok=false – не нужен (on: с картой это её переворот) или у вида объекта нет записанного и
// нового (обработка, отчёт, регистр).
func extVariant(spec Spec, ra, rb *Runner, edited *py.Dict[string, []string], on bool) (canon.Obj, extWitBase, bool) {
	if !on {
		return nil, extWitBase{}, false
	}
	kind, _, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if !extObjKinds[kind] {
		return nil, extWitBase{}, false
	}
	existing := truthy(get(spec, "existing"))
	label := "сценарий формы, новый объект"
	if !existing {
		label = "сценарий формы, записанный объект"
	}
	s := with(spec, "existing", !existing)
	x := extRunPair(s, label, "variant", ra, rb, edited)
	return x, extRanBase(s, label, x), true
}

// extDirectMax – процедур, вызванных напрямую, на отчёт.
const extDirectMax = 25

// ExtDirectNote – пояснение места «вызов Модуль.Процедура».
const ExtDirectNote = "«вызов Модуль.Процедура» – правку не исполнили ни сценарий, ни места записи, ни формы: " +
	"исполнитель вызвал её сам, параметры неизвестны; «реквизит результат» – что возвращает функция (поля структуры); " +
	"процедура модуля формы – в открытой форме."

// extDirect – прогоны процедур правки, которые не исполнил ни один прогон (hit), вызовом напрямую из сценария кода:
// общих модулей, модулей менеджеров и модулей HTTP- и веб-сервисов (их процедуры зовёт внешняя система, сценарий до
// них не доходит) – на объекте сценария (rt/ext_direct.go; у сценария без объекта – нет), модуля
// объекта – на самом объекте (метод объекта сценария кода, как у порта); модуля формы – в открытой форме
// (extFormDirect). Прогоны вызова – и сценарии для «при X» (ext_formwit.go), кроме переименованных процедур: у них
// сценарии до и после разные.
// Предел extDirectMax – сначала процедуры, которых не зовёт другая процедура правки того же модуля (вызов той дойдёт и
// до них: обработчик HTTP-сервиса – до служебных), среди них – с большей правкой (иначе предел выбирают первые по
// пути модули, а до остальных очередь не доходит; форма – одним прогоном, размер – её процедур), при равной – в
// порядке модулей правки и текста после неё; процедура, до которой дошёл прежний вызов и до, и после правки, –
// исполнена.
func extDirect(before, after *source.Repo, edited *py.Dict[string, []string], hit map[Proc]bool, ra, rb *Runner,
	mainBase string) ([]any, []extWitBase) {
	kind, _, _ := strings.Cut(mainBase, ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	host := extObjKinds[kind]
	ix := newImpIx(before, after, edited, nil)
	hit = maps.Clone(hit)
	out := []any{}
	var bases []extWitBase
	reached := func(x canon.Obj) { // прогоны до и после правки дают каждый свой набор: в обоих – дважды
		n := map[Proc]int{}
		for _, r := range list(mustGet(x, "ran")) {
			y := list(r)
			n[Proc{pstr(y[0]), pstr(y[1])}]++
		}
		for p, c := range n {
			if c > 1 {
				hit[p] = true
			}
		}
	}
	type item struct {
		p, svc, n string
		md        impMod
		form      []string // процедуры правки формы
		renamed   map[string]string
		size      int
		called    bool // зовёт другая процедура правки модуля
	}
	var items []item
	for p, ns := range edited.All() {
		md := impModule(before, p)
		if md.mk == "form" {
			items = append(items, item{p: p, md: md, form: ns, size: ix.extEditSize(p, ns, hit)})
			continue
		}
		svc := extServiceOf(before, p) // модуль HTTP- или веб-сервиса: HTTPService, WebService; "" – нет
		if !(host && (md.mk == "common" || md.mk == "manager" || svc != "")) &&
			!(md.mk == "object" && extRuOf[md.kind] != "") {
			continue
		}
		renamed := ix.extRenames(p, ns) // переименованные процедуры: старое имя → новое (ext_rename.go)
		news := map[string]bool{}
		for _, n := range renamed {
			news[py.Lower(n)] = true
		}
		pos := map[string]int{}
		for i, pr := range ix.procs(p, "after") {
			if _, ok := pos[py.Lower(pr.Name)]; !ok {
				pos[py.Lower(pr.Name)] = i
			}
		}
		at := func(n string) int { // удалённая правкой – после всех
			if i, ok := pos[n]; ok {
				return i
			}
			return len(pos)
		}
		ns = slices.Clone(ns)
		slices.SortStableFunc(ns, func(a, b string) int { return at(a) - at(b) })
		called := ix.extCalledIn(p, ns)
		for _, n := range ns {
			if !news[n] {
				items = append(items, item{p, svc, n, md, nil, renamed, ix.extEditSize(p, []string{n}, hit), called[n]})
			}
		}
	}
	slices.SortStableFunc(items, func(a, b item) int {
		if a.called != b.called {
			if a.called {
				return 1
			}
			return -1
		}
		return b.size - a.size
	})
	for _, it := range items {
		if len(out) >= extDirectMax {
			break
		}
		if it.form != nil {
			if x, b, ok := ix.extFormDirect(it.p, it.form, hit, extDirectMax-len(out), ra, rb); ok {
				out, bases = append(out, x), append(bases, b)
				reached(x)
			}
			continue
		}
		nameB := it.renamed[it.n] // новое имя переименованной – тем же прогоном, что старое
		if hit[Proc{it.p, it.n}] && (nameB == "" || hit[Proc{it.p, py.Lower(nameB)}]) {
			continue
		}
		x, b := extDirectRun(ix, it.p, it.svc, it.md, it.n, nameB, mainBase, ra, rb, edited)
		if out = append(out, x); b != nil {
			bases = append(bases, *b)
		}
		reached(x)
	}
	return out, bases
}

// extCalledIn – процедуры ns модуля p, которые по имени зовёт другая процедура ns (текст после правки; вызов
// «Модуль.Имя(» – чужой).
func (ix *impIx) extCalledIn(p string, ns []string) map[string]bool {
	in := map[string]bool{}
	for _, n := range ns {
		in[n] = true
	}
	out := map[string]bool{}
	for _, pr := range ix.procs(p, "after") {
		caller := py.Lower(pr.Name)
		if !in[caller] {
			continue
		}
		text := py.Lower(pr.Text)
		for _, n := range ns {
			for i := 0; n != caller && !out[n]; {
				j := strings.Index(text[i:], n+"(")
				if j < 0 {
					break
				}
				j += i
				if r, _ := utf8.DecodeLastRuneInString(text[:j]); j == 0 || !py.IsWord(r) && r != '.' {
					out[n] = true
				}
				i = j + len(n)
			}
		}
	}
	return out
}

// extEditSize – строк правки в неисполненных (hit) процедурах ns модуля p: строки процедуры до и после правки
// (без отступов), которых нет в другом варианте; новая или убранная процедура – все её строки.
func (ix *impIx) extEditSize(p string, ns []string, hit map[Proc]bool) int {
	lines := func(side string) map[string][]string {
		out := map[string][]string{}
		for _, pr := range ix.procs(p, side) {
			out[py.Lower(pr.Name)] = strings.Split(pr.Text, "\n")
		}
		return out
	}
	a, b := lines("before"), lines("after")
	size := 0
	for _, n := range ns {
		if hit[Proc{p, n}] {
			continue
		}
		cnt := map[string]int{}
		for _, l := range a[n] {
			cnt[py.Strip(l)]++
		}
		for _, l := range b[n] {
			cnt[py.Strip(l)]--
		}
		for _, c := range cnt {
			size += max(c, -c)
		}
	}
	return size
}

// extDirectRun – прогон вызова напрямую процедуры n модуля p (nameB – новое имя переименованной, иначе ""); база «при
// X» – только у непереименованной.
func extDirectRun(ix *impIx, p, svc string, md impMod, n, nameB, mainBase string, ra, rb *Runner,
	edited *py.Dict[string, []string]) (canon.Obj, *extWitBase) {
	name := ix.extProcName(p, "after", n)
	if nameB != "" {
		name = ix.extProcName(p, "before", n)
	}
	calls := func(name string) (string, string, string, bool) {
		call, label, on, existing := "common:"+md.name+"."+name, "вызов "+md.name+"."+name, mainBase, true
		switch {
		case svc != "":
			call = "service:" + svc + "." + md.name + "." + name
			label = "вызов " + impServiceOf[svc+"s"] + " " + md.name + "." + name
		case md.mk == "manager":
			call = "manager:" + md.kind + "." + md.name + "." + name
			label = "вызов " + extRuOf[md.kind] + "." + md.name + "." + name
		case md.mk == "object": // метод объекта: записанный – у видов со ссылкой, обработка – новая
			on = extRuOf[md.kind] + "." + md.name
			call, label, existing = name, "вызов "+on+"."+name, extObjKinds[md.kind]
		}
		return call, label, on, existing
	}
	call, label, on, existing := calls(name)
	spec := canon.O("base", on, "form", nil, "existing", existing, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "call", "calls", []any{call}))
	specB := spec
	if nameB != "" {
		callB, labelB, _, _ := calls(nameB)
		specB = with(spec, "code", canon.O("op", "call", "calls", []any{callB}))
		label = labelB + " (до правки – " + name + ")"
	}
	x := extRunSides(spec, specB, label, "direct", ra, rb, edited)
	if nameB != "" {
		return x, nil
	}
	b := extRanBase(spec, label, x)
	return x, &b
}

// extServiceOf – вид сервиса (HTTPService, WebService) модуля path; "" – модуль не сервиса.
func extServiceOf(repo *source.Repo, path string) string {
	_, rel := Split(repo, path)
	dir, rest, _ := strings.Cut(rel, "/")
	if _, ok := impServiceOf[dir]; !ok || !strings.HasSuffix(rest, "/Ext/Module.bsl") {
		return ""
	}
	return strings.TrimSuffix(dir, "s")
}

// Процедура модуля формы, которую не вызывает ни команда, ни событие из описания формы, – обработчик, который ставит
// код («Подключаемый_...» БСП, ДобавитьОбработчик), продолжение диалога (ОписаниеОповещения), процедура, до которой
// ведёт только ветка на неизвестных данных, – правка в ней была «не исполнена». Здесь такие процедуры правки
// исполнитель вызывает сам в открытой форме (нажатие «()Процедура», rt/ext_events.go), параметры неизвестны.

// extFormDirect – прогон формы модуля file с вызовом напрямую процедур правки ns, которые не исполнил ни один прогон
// (hit), не больше limit, и он же – сценарий для «при X»; ok=false – таких нет или форма не разбирается.
func (ix *impIx) extFormDirect(file string, ns []string, hit map[Proc]bool, limit int, ra, rb *Runner) (canon.Obj,
	extWitBase, bool) {
	var names []string
	for _, n := range ns {
		if hit[Proc{file, n}] || len(names) >= min(limit, extReachEvents) {
			continue
		}
		name := n
		for _, x := range ix.procs(file, "after") {
			if py.Lower(x.Name) == py.Lower(n) {
				name = x.Name
			}
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, extWitBase{}, false
	}
	spec, label, ok := ix.extFormSpec(extFormEntry{file: file, depth: map[string]int{}})
	if !ok {
		return nil, extWitBase{}, false
	}
	// объект с записанным и новым – записанный, как у метода объекта: продолжение диалога и обработчик, который ставит
	// код, пользователь вызывает на любом объекте, а у нового табличные части и реквизиты пусты – путь, которому нужны
	// данные (строки таблицы формы из табличной части), обрывался на первой проверке
	kind, _, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if extObjKinds[kind] && !truthy(get(spec, "existing")) {
		spec, label = with(spec, "existing", true), label+" (записанный)"
	}
	press := make([]any, len(names))
	for i, n := range names {
		press[i] = rt.ExtCallPrefix + n
	}
	spec = append(spec, canon.KV{K: "press", V: press})
	label = "вызов " + strings.TrimPrefix(label, "форма ") + ": " + strings.Join(names, ", ")
	x := extRunPair(spec, label, "direct", ra, rb, ix.edited)
	b := extWitBase{spec: spec, label: label, ran: map[Proc]bool{}}
	for _, r := range list(mustGet(x, "ran")) {
		b.ran[Proc{pstr(list(r)[0]), pstr(list(r)[1])}] = true
	}
	return x, b, true
}
