// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/forms/logic.py
//
// Сводка сработавшей логики для аналитика – по журналу этапов исполнителя (docs/journal.md Python), без LLM: этапы с
// решениями, результатами, сообщениями, чтениями; итог записи; неисполненное; служебный код. Слой модуля – свой
// (модули формы и объекта сценария), прикладной, библиотека (по составу подсистем конфигурации, без её имён).
// Здесь – всё, что работает на готовом журнале: сводка и её текст, допущения, перевороты «как пользователь»; сценарий
// с исполнением кода формы (run, post_as_user) – вместе с canvas.
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// слои модуля журнала
const (
	LayerOwn = "own"
	LayerApp = "app"
	LayerLib = "lib"
)

// LayerTitle – слой словами.
var LayerTitle = map[string]string{LayerOwn: "свой", LayerApp: "прикладной", LayerLib: "библиотека"}

// этапы журнала словами аналитика: (имя, кто исполняет) → заголовок
var stageTitles = map[[2]string]string{
	{"Значения заполнения", "платформа"}:              "Значения заполнения из метаданных",
	{"ОбработкаЗаполнения", "объект"}:                 "Заполнение нового объекта",
	{"ПриЧтенииНаСервере", "форма"}:                   "Чтение объекта в форму",
	{"ПриСозданииНаСервере", "форма"}:                 "Создание формы",
	{"ПриОткрытии", "форма"}:                          "Открытие окна формы",
	{"ПередЗаписью", "форма"}:                         "Перед записью: форма",
	{"ОбработкаПроверкиЗаполненияНаСервере", "форма"}: "Проверка заполнения: форма",
	{"ОбработкаПроверкиЗаполнения", "объект"}:         "Проверка заполнения: объект",
	{"ПроверкаЗаполнения", "платформа"}:               "Проверка заполнения: обязательные реквизиты",
	{"ПередЗаписьюНаСервере", "форма"}:                "Перед записью: форма на сервере",
	{"ПередЗаписью", "объект"}:                        "Перед записью: объект",
	{"ПриЗаписи", "объект"}:                           "При записи: объект",
	{"ПриЗаписиНаСервере", "форма"}:                   "При записи: форма на сервере",
	{"ПослеЗаписиНаСервере", "форма"}:                 "После записи: форма на сервере",
	{"ПослеЗаписи", "форма"}:                          "После записи: форма",
	{"Изменение полей", "платформа"}:                  "Изменение полей",
}

// входы-данные (не права, сеанс, хранилища)
var business = map[string]bool{"attr": true, "fattr": true, "param": true, "fo": true, "const": true, "mode": true}

// что видит пользователь
var shownHow = map[string]bool{"Сообщить": true, "СообщениеПользователю": true, "ПоказатьПредупреждение": true,
	"Предупреждение": true, "ПоказатьВопрос": true, "ПоказатьОповещениеПользователя": true,
	"проверка заполнения": true}

var propWords = map[string][2]string{"видимость": {"показан", "скрыт"}, "доступность": {"доступен", "недоступен"},
	"толькопросмотр": {"только просмотр", "редактируется"}}

// что можно выбрать в поле – свойства элемента, которые сводка показывает своей строкой
var choiceWhat = map[string]string{"параметрывыбора": "параметры выбора",
	"связипараметроввыбора": "связи параметров выбора", "ограничениетипа": "типы значения"}

var logicEmpty = []any{"Неопределено", "пустая ссылка", "«»", "пустая дата"}

const logicLimit = 12 // сколько имён в строке списка; дальше – «и ещё N»

// ---------- слой модуля ----------

// LayerFn – слой модуля журнала [имя, вид] → own | app | lib.
type LayerFn func(module any) string

// LibrariesFn – корни подсистем модуля (подпись служебного кода).
type LibrariesFn func(module any) []string

// SectionFn – модуль в разделе объекта сценария.
type SectionFn func(module any) bool

func modName(m any) string { return strOf(at(m, 0)) }
func modKind(m any) string { return strOf(at(m, 1)) }

// ModuleKey – module_key: [имя модуля журнала, вид] → «Вид.Имя» объекта метаданных, как в составе подсистем.
func ModuleKey(module any) string {
	name, kind := modName(module), modKind(module)
	if kind == "common" {
		return "CommonModule." + name
	}
	parts := strings.Split(name, ".")
	if len(parts) > 1 {
		t := parts[0]
		if v, ok := source.RuTypes.Get(parts[0]); ok {
			t = v
		}
		return t + "." + parts[1]
	}
	return name
}

func rootOf(s string) string { r, _, _ := strings.Cut(s, "/"); return r }

// rootCmd – roots.get(r, True): корень в командном интерфейсе (нет в списке – да).
func rootCmd(roots map[string]bool, r string) bool {
	v, ok := roots[r]
	return !ok || v
}

func membersOf(members *py.Dict[string, []string], k string) []string {
	if members == nil {
		return nil
	}
	v, _ := members.Get(k)
	return v
}

// LayerRule – layer_rule: слой модуля по составу подсистем (members – Repo.subsystem_members, roots – корни: в
// командном интерфейсе ли; ownKey – «Document.Имя» объекта сценария).
func LayerRule(members *py.Dict[string, []string], roots map[string]bool, ownKey string) LayerFn {
	ownRoots := map[string]bool{}
	for _, s := range membersOf(members, ownKey) {
		ownRoots[rootOf(s)] = true
	}
	return func(module any) string {
		kind := modKind(module)
		if kind == "form" {
			return LayerOwn
		}
		k := ModuleKey(module)
		if (kind == "object" || kind == "manager") && k == ownKey {
			return LayerOwn
		}
		for _, s := range membersOf(members, k) {
			r := rootOf(s)
			if !rootCmd(roots, r) && !ownRoots[r] {
				return LayerLib
			}
		}
		return LayerApp
	}
}

// SectionRule – section_rule: модуль – в той же подсистеме командного интерфейса, что объект сценария.
func SectionRule(members *py.Dict[string, []string], roots map[string]bool, ownKey string) SectionFn {
	own := map[string]bool{}
	for _, s := range membersOf(members, ownKey) {
		if rootCmd(roots, rootOf(s)) {
			own[s] = true
		}
	}
	return func(module any) bool {
		for _, s := range membersOf(members, ModuleKey(module)) {
			if own[s] {
				return true
			}
		}
		return false
	}
}

// LibraryOf – library_of: корни подсистем модуля по имени, без повторов; вне подсистем – ["вне подсистем"].
func LibraryOf(members *py.Dict[string, []string], module any) []string {
	set := map[string]bool{}
	for _, s := range membersOf(members, ModuleKey(module)) {
		set[rootOf(s)] = true
	}
	out := sortedSet(set)
	if len(out) == 0 {
		return []string{"вне подсистем"}
	}
	return out
}

// stepFacts – факты шага (процедуры): виды входов решений, что он ставит и сообщает, слой и почему важен.
type stepFacts struct {
	kinds                                           map[string]bool
	objAssign, formAssign, props, userMsg, attrRead bool
	layer                                           string
	section, reuse, lib, flow, sub                  bool
}

func (f *stepFacts) set(k string) {
	switch k {
	case "obj_assign":
		f.objAssign = true
	case "form_assign":
		f.formAssign = true
	case "props":
		f.props = true
	case "user_msg":
		f.userMsg = true
	}
}

func (f *stepFacts) get(k string) bool {
	switch k {
	case "flow":
		return f.flow
	case "sub":
		return f.sub
	case "lib":
		return f.lib
	case "section":
		return f.section
	}
	return false
}

func (f *stepFacts) dataKinds() bool { return f.kinds["attr"] || f.kinds["fattr"] || f.kinds["param"] }

// stepImportant – step_important: шаг – в сводку? Свой код – всегда, библиотека – нет, прикладной – по фактам.
func stepImportant(f *stepFacts) bool {
	if f.layer != LayerApp {
		return f.layer == LayerOwn
	}
	return f.dataKinds() || f.objAssign || f.formAssign || f.props || f.userMsg || f.attrRead ||
		(f.section && !f.reuse) || f.sub || f.flow
}

// stepMain – step_main: шаг – в основное сводки (факты самого шага).
func stepMain(f *stepFacts) bool {
	return f.layer != LayerLib && (f.dataKinds() || f.objAssign || f.formAssign || f.props || f.userMsg || f.attrRead)
}

// eventFact – _fact: событие журнала → факт шага (результат, который видно), "" – нет.
func eventFact(kind string, d D) string {
	switch kind {
	case "attr":
		switch of := idx(d, "of"); {
		case pyEq(of, "объект"):
			return "obj_assign"
		case pyEq(of, "форма"):
			return "form_assign"
		}
		return ""
	case "row":
		return "obj_assign" // строки табличной части – данные объекта
	case "prop":
		return "props"
	case "message":
		if s, ok := idx(d, "how").(string); ok && shownHow[s] {
			return "user_msg"
		}
	case "raise":
		if truthy(idx(d, "text")) {
			return "user_msg"
		}
	}
	return ""
}

// почему важный шаг – в «подробнее»: по фактам шага (step_facts)
var moreWhy = [][2]string{{"flow", "его результат доходит до формы или объекта"}, {"sub", "вход механизма"},
	{"lib", "библиотека по его просьбе меняет форму или объект"}, {"section", "модуль раздела объекта"}}

// pyI – индекс списка Python: отрицательный – с конца, за пределами – IndexError.
func pyI(i, n int) int {
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		py.Throw("IndexError", "list index out of range")
	}
	return i
}

// ---------- журнал с указателями ----------

// View – журнал с указателями: дети вызова, события по вызову, слой, ближайший свой или прикладной вызов.
type View struct {
	J                   D
	proc, parent, stage []int
	status              []int
	line, maybe         []any
	n                   int
	procs, modules      []any
	modLayer            []string
	dropped             []bool
	imp, main           []bool // nil – None: шаги не размечены
	facts               []*stepFacts
}

// NewView – View(j, layer).
func NewView(j D, layer LayerFn) *View {
	c := idx(j, "calls")
	v := &View{J: j, proc: ints(idx(c, "proc")), parent: ints(idx(c, "parent")), line: items(idx(c, "line")),
		stage: ints(idx(c, "stage")), maybe: items(idx(c, "maybe")), status: ints(idx(c, "status"))}
	v.n = len(v.proc)
	v.procs, v.modules = items(idx(j, "procs")), items(idx(j, "modules"))
	for _, m := range v.modules {
		v.modLayer = append(v.modLayer, layer(m))
	}
	rollback := -1
	for i, s := range items(idx(j, "status")) {
		if pyEq(s, "rollback") {
			rollback = i
			break
		}
	}
	v.dropped = make([]bool, v.n) // поддерево откачено: его результатов нет
	for i := 0; i < v.n; i++ {
		p := v.parent[i]
		v.dropped[i] = v.status[i] == rollback || (p >= 0 && v.dropped[pyI(p, v.n)])
	}
	return v
}

func (v *View) procOf(i int) int { return v.proc[pyI(i, v.n)] }

func (v *View) procRow(i int) any { return v.procs[pyI(v.procOf(i), len(v.procs))] }

// Module – [имя модуля, вид] вызова.
func (v *View) Module(i int) any {
	return v.modules[pyI(jint(at(v.procRow(i), 0)), len(v.modules))]
}

// Layer – слой вызова (вне вызова – свой).
func (v *View) Layer(i int) string {
	if i < 0 {
		return LayerOwn
	}
	return v.modLayer[pyI(jint(at(v.procRow(i), 0)), len(v.modLayer))]
}

// Name – имя процедуры вызова: «Процедура» модуля формы или «Модуль.Процедура».
func (v *View) Name(i int) string {
	p := v.procRow(i)
	m := modName(v.modules[pyI(jint(at(p, 0)), len(v.modules))])
	if m == "модуль формы" {
		return strOf(at(p, 1))
	}
	return m + "." + pyStr(at(p, 1))
}

// Frame – frame: ближайший вызов своего или прикладного кода (сам или предок) и строка вызова следующего.
func (v *View) Frame(i int) (int, any) {
	var line any = 0
	for i >= 0 && v.Layer(i) == LayerLib {
		line, i = v.line[pyI(i, len(v.line))], v.parent[pyI(i, v.n)]
	}
	return i, line
}

// StepFacts – step_facts: факты шага по процедурам журнала, важность и уровень в сводке (parts – что учитывать
// кроме фактов самого шага: lib, flow, sub).
func (v *View) StepFacts(section SectionFn, parts map[string]bool) []*stepFacts {
	if parts == nil {
		parts = map[string]bool{"lib": true, "sub": true, "flow": true}
	}
	facts := make([]*stepFacts, len(v.procs))
	for i := range facts {
		facts[i] = &stepFacts{kinds: map[string]bool{}}
	}
	lib := map[int]map[string]bool{} // процедура → что библиотека сделала по её просьбе
	var libOrder []int
	for _, e := range items(get(v.J, "events")) {
		c := jint(at(e, 0))
		if c < 0 || v.dropped[pyI(c, v.n)] {
			continue
		}
		d := asD(at(e, 5))
		kind := strOf(at(e, 2))
		if kind == "decision" {
			f := facts[v.procOf(c)]
			for _, x := range items(idx(d, "in")) {
				f.kinds[pyStr(at(x, 0))] = true
			}
			continue
		}
		k := eventFact(kind, d)
		if k == "" {
			continue
		}
		facts[v.procOf(c)].set(k)
		if parts["lib"] && kind != "raise" && v.Layer(c) == LayerLib {
			// исключение библиотеки – чаще проверка её параметров, а не логика шага: только у неё
			if fr, _ := v.Frame(c); fr >= 0 {
				p := v.procOf(fr)
				if lib[p] == nil {
					lib[p] = map[string]bool{}
					libOrder = append(libOrder, p)
				}
				lib[p][k] = true
			}
		}
	}
	for _, r := range items(get(v.J, "reads")) {
		c := jint(at(r, 0))
		if c >= 0 && !v.dropped[pyI(c, v.n)] {
			if k := strOf(at(r, 1)); k == "attr" || k == "fattr" || k == "param" {
				facts[v.procOf(c)].attrRead = true
			}
		}
	}
	for pi, p := range v.procs {
		mi := jint(at(p, 0))
		mod := v.modules[pyI(mi, len(v.modules))]
		facts[pi].layer = v.modLayer[pyI(mi, len(v.modLayer))]
		facts[pi].section = section != nil && section(mod)
		facts[pi].reuse = strings.Contains(modName(mod), "ПовтИсп")
	}
	v.main = make([]bool, len(facts))
	for i, f := range facts {
		v.main[i] = stepMain(f)
	}
	for _, pi := range libOrder {
		for k := range lib[pi] {
			facts[pi].set(k)
		}
		facts[pi].lib = true
	}
	if parts["flow"] {
		for i := range v.FlowCalls() {
			facts[v.procOf(i)].flow = true
		}
	}
	if parts["sub"] {
		baseImp := make([]bool, len(facts))
		for i, f := range facts {
			baseImp[i] = stepImportant(f)
		}
		for pi := range v.entryPoints(baseImp) {
			facts[pi].sub = true
		}
	}
	v.imp = make([]bool, len(facts))
	for i, f := range facts {
		v.imp[i] = stepImportant(f)
	}
	v.facts = facts
	return facts
}

// why – почему шаг «подробнее» важен – словами: свой код – первым, затем moreWhy.
func (v *View) why(i int) []string {
	f := v.facts[v.procOf(i)]
	var out []string
	for _, kw := range moreWhy {
		if f.get(kw[0]) && (kw[0] != "section" || !f.reuse) {
			out = append(out, kw[1])
		}
	}
	if f.layer == LayerOwn {
		return append([]string{"свой код"}, out...)
	}
	return out
}

// FlowCalls – flow_calls: вызовы, чей результат дошёл до результата, который видно (поток данных журнала): прямо,
// через возвращаемые значения других вызовов или как предок вызова, который писал в коллекцию.
func (v *View) FlowCalls() map[int]bool {
	flow := get(v.J, "flow")
	if !truthy(flow) {
		return map[int]bool{}
	}
	ret := map[int]any{}
	for _, x := range items(getOr(flow, "ret", newL())) {
		ret[jint(at(x, 0))] = at(x, 1)
	}
	type seed struct{ r, c int }
	var seeds []seed
	for _, e := range items(get(v.J, "events")) {
		c, d := jint(at(e, 0)), asD(at(e, 5))
		if !truthy(get(d, "from")) || c < 0 || v.dropped[pyI(c, v.n)] {
			continue
		}
		kind := strOf(at(e, 2))
		if kind == "prop" || kind == "row" ||
			(kind == "attr" && (pyEq(idx(d, "of"), "объект") || pyEq(idx(d, "of"), "форма"))) ||
			(kind == "message" && isShown(idx(d, "how"))) || (kind == "raise" && truthy(idx(d, "text"))) {
			for _, r := range items(idx(d, "from")) {
				seeds = append(seeds, seed{jint(r), c})
			}
		}
	}
	for _, x := range items(getOr(flow, "sinks", newL())) {
		c := jint(at(x, 0))
		if c >= 0 && c < v.n && !v.dropped[c] {
			for _, r := range items(at(x, 1)) {
				seeds = append(seeds, seed{jint(r), c})
			}
		}
	}
	done, hit := map[int]bool{}, map[int]bool{}
	for len(seeds) > 0 {
		s := seeds[len(seeds)-1]
		seeds = seeds[:len(seeds)-1]
		r, c := s.r, s.c
		if done[r] || r >= v.n || v.dropped[pyI(r, v.n)] {
			continue
		}
		done[r] = true
		hit[r] = true
		anc := map[int]bool{}
		for x := c; x >= 0; x = v.parent[pyI(x, v.n)] {
			anc[x] = true
		}
		for x := v.parent[pyI(r, v.n)]; x >= 0 && !anc[x]; x = v.parent[pyI(x, v.n)] {
			hit[x] = true
		}
		for _, sv := range items(ret[r]) {
			seeds = append(seeds, seed{jint(sv), r})
		}
	}
	return hit
}

func isShown(how any) bool { s, ok := how.(string); return ok && shownHow[s] }

// IsShown – сообщение вида how видит пользователь (запись журнала регистрации – нет).
func IsShown(how any) bool { return isShown(how) }

// entryPoints – entry_points: прикладные шаги, под которыми через прикладные вызовы есть важный прикладной шаг.
func (v *View) entryPoints(imp []bool) map[int]bool {
	up, out := make([]bool, v.n), map[int]bool{}
	for i := v.n - 1; i >= 0; i-- {
		if v.dropped[i] || v.Layer(i) != LayerApp {
			continue
		}
		if up[i] {
			out[v.proc[i]] = true
		}
		p := v.parent[i]
		if p >= 0 && (imp[v.proc[i]] || up[i]) && v.Layer(p) == LayerApp {
			up[pyI(p, v.n)] = true
		}
	}
	return out
}

func (v *View) important(i int) bool {
	if i < 0 {
		return true
	}
	return v.imp == nil || v.imp[v.procOf(i)]
}

// level – уровень шага вызова в сводке: "main" – основное, "more" – подробнее, "" – не в сводке.
func (v *View) level(i int) string {
	if i < 0 || v.imp == nil {
		return "main"
	}
	p := v.procOf(i)
	switch {
	case v.main[p]:
		return "main"
	case v.imp[p]:
		return "more"
	}
	return ""
}

// ---------- сводка ----------

func attrTitle(m *meta.Meta, name string) string {
	if m != nil && m.Attrs != nil {
		if a, ok := m.Attrs.Get(name); ok && a != nil && a.Synonym != "" {
			return a.Synonym
		}
	}
	return humanize(name)
}

var reValueWord = pyre.MustCompile(`[A-Za-zА-Яа-яЁё0-9_]+`, 0)

// logicValue – _value: значение журнала словами (имя значения перечисления – как синоним).
func logicValue(v any) any {
	if s, ok := v.(string); ok && reValueWord.FullMatch(s) != nil && s != "Истина" && s != "Ложь" &&
		s != "Неопределено" {
		return humanize(s)
	}
	return v
}

// pyJoin – sep.join(xs): элемент не str – TypeError, как у Python.
func pyJoin(sep string, xs []any) string {
	ss := make([]string, len(xs))
	for i, x := range xs {
		s, ok := x.(string)
		if !ok {
			py.Throw("TypeError", "sequence item "+pyStr(i)+": expected str instance, "+typeName(x)+" found")
		}
		ss[i] = s
	}
	return strings.Join(ss, sep)
}

func strsAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, s := range xs {
		out[i] = s
	}
	return out
}

func head[T any](xs []T, n int) []T { return xs[:min(len(xs), n)] }

// logicNames – _names: имена через запятую, дальше limit – «и ещё N».
func logicNames(xs []any, limit int) string {
	s := pyJoin(", ", head(xs, limit))
	if len(xs) > limit {
		s += " и ещё " + pyStr(len(xs)-limit)
	}
	return s
}

// appendNew – if x not in xs: xs.append(x).
func appendNew(l L, x any) {
	for _, y := range *l {
		if pyEq(y, x) {
			return
		}
	}
	l.Append(x)
}

// odict – OrderedDict с ключом-кортежем (repr ключа).
type odict struct{ *py.Dict[string, D] }

func newOdict() odict { return odict{py.NewDict[string, D]()} }

func (o odict) get(k any, mk func() D) D {
	key := keyOf(k)
	if r, ok := o.Get(key); ok {
		return r
	}
	r := mk()
	o.Set(key, r)
	return r
}

func (o odict) list() L {
	out := newL()
	for _, r := range o.Values() {
		out.Append(r)
	}
	return out
}

func whereOf(v *View, f int) string {
	if f >= 0 {
		return v.Name(f)
	}
	return "платформа"
}

// counter – collections.Counter со счётом по порядку первого появления; mostCommon – most_common(n) (n < 0 – все).
type counter struct {
	keys []string
	n    map[string]int
}

func (c *counter) add(k string) {
	if c.n == nil {
		c.n = map[string]int{}
	}
	if _, ok := c.n[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.n[k]++
}

func (c *counter) mostCommon(n int) L {
	ks := slices.Clone(c.keys)
	slices.SortStableFunc(ks, func(a, b string) int { return c.n[b] - c.n[a] })
	if n >= 0 {
		ks = head(ks, n)
	}
	out := newL()
	for _, k := range ks {
		out.Append(Tuple{k, c.n[k]})
	}
	return out
}

// Summarize – summarize: журнал этапов → сводка: этапы с решениями, результатами, сообщениями, чтениями; итог записи;
// неисполненное; служебный код. layer – LayerRule; m – метаданные объекта; titles – {элемент: заголовок} из Form.xml;
// libraries – корни подсистем модуля; section – SectionRule. Решения, запросы, чтения, исключения и неисполненное –
// только важных шагов; реквизиты объекта, свойства элементов, сообщения и вопросы – любых.
func Summarize(j D, layer LayerFn, m *meta.Meta, titles D, scenario D, libraries LibrariesFn,
	section SectionFn) D {
	v := NewView(j, layer)
	v.StepFacts(section, nil)
	if titles == nil {
		titles = newD()
	}
	stages := items(idx(j, "stages"))
	byStage := map[int][]int{}
	for i := 0; i < v.n; i++ {
		if !v.dropped[i] {
			byStage[v.stage[i]] = append(byStage[v.stage[i]], i)
		}
	}
	evStage := map[int][]any{}
	for _, e := range items(idx(j, "events")) {
		c := jint(at(e, 0))
		if c < 0 || !v.dropped[pyI(c, v.n)] {
			s := jint(at(e, 1))
			evStage[s] = append(evStage[s], e)
		}
	}
	reads := map[int][]any{}
	for _, r := range items(idx(j, "reads")) {
		c := jint(at(r, 0))
		if c >= 0 && !v.dropped[pyI(c, v.n)] {
			s := v.stage[pyI(c, v.n)]
			reads[s] = append(reads[s], r)
		}
	}
	out := newL()
	pos := map[int]int{}
	for si, s := range stages {
		if sec := summaryStage(v, s.(D), byStage[si], evStage[si], reads[si], m, titles, libraries); sec != nil {
			pos[si] = out.Len()
			out.Append(sec)
		}
	}
	reparent(out, stages, pos)
	var write any
	for _, e := range items(idx(j, "events")) {
		if pyEq(at(e, 2), "write") {
			write = at(e, 5)
		}
	}
	if scenario == nil {
		scenario = newD()
	}
	return newD("scenario", scenario, "stages", out, "write", write, "background", summaryBackground(v, libraries),
		"not_run", notRunList(v))
}

// reparent – _reparent: родитель этапа сводки – его номер в сводке (выпавший – ближайший предок, который в сводке
// есть; такого нет – этап верхний).
func reparent(out L, stages []any, pos map[int]int) {
	for _, x := range *out {
		sec := x.(D)
		p := get(sec, "parent")
		seen := map[int]bool{}
		for p != nil {
			pi := jint(p)
			if _, ok := pos[pi]; ok || seen[pi] {
				break
			}
			seen[pi] = true
			p = get(stages[pyI(pi, len(stages))], "parent")
		}
		if p == nil {
			sec.Set("parent", nil)
			continue
		}
		if q, ok := pos[jint(p)]; ok {
			sec.Set("parent", q)
		} else {
			sec.Set("parent", nil)
		}
	}
}

var reChanged = pyre.MustCompile(`ПриИзменении: (.+)$`, 0)

func titleOrHuman(titles D, k any) string {
	if t := get(titles, pyStr(k)); truthy(t) {
		return strOf(t)
	}
	return humanize(strOf(k))
}

// summaryStage – _stage: этап журнала → раздел сводки (пустой – nil).
func summaryStage(v *View, s D, calls []int, events []any, reads []any, m *meta.Meta, titles D,
	libraries LibrariesFn) D {
	name, kind := strOf(idx(s, "name")), strOf(idx(s, "kind"))
	title, ok := stageTitles[[2]string{name, kind}]
	if !ok || title == "" {
		if ch := reChanged.Match(name); ch != nil {
			title = "Изменение поля «" + titleOrHuman(titles, ch.Group(1)) + "»"
		} else if kind != "обработчик" {
			title = name
		} else {
			title = "Обработчик " + name
		}
	}
	libCalls := 0
	for _, i := range calls {
		if v.Layer(i) == LayerLib {
			libCalls++
		}
	}
	sec := newD("stage", idx(s, "name"), "kind", idx(s, "kind"), "title", title, "parent", get(s, "parent"),
		"handlers", or(get(s, "handlers"), newL()), "outcome", get(s, "outcome"), "calls", len(calls),
		"lib_calls", libCalls)
	// решения, запросы, чтения и исключения важных шагов – по уровню шага: основное и «подробнее»
	sec.Set("decisions", summaryDecisions(v, events, "main"))
	more := newD("decisions", summaryDecisions(v, events, "more"))

	// реквизиты объекта и свойства формы: последнее значение, где поставлено
	filled := newOdict()
	for _, e := range events {
		if !pyEq(at(e, 2), "attr") {
			continue
		}
		d := asD(at(e, 5))
		of := idx(d, "of")
		if !pyEq(of, "объект") && !pyEq(of, "форма") {
			continue
		}
		an := idx(d, "name")
		if pyEq(of, "форма") && !pyEq(an, "Заголовок") && !pyEq(an, "ТолькоПросмотр") && !pyEq(an, "АвтоЗаголовок") {
			continue
		}
		f, _ := v.Frame(jint(at(e, 0)))
		r := filled.get(Tuple{of, an}, func() D {
			t := pyStr(an) + " формы"
			if pyEq(of, "объект") {
				t = attrTitle(m, strOf(an))
			}
			return newD("of", of, "name", an, "title", t, "values", newL(), "where", newL(), "maybe", true)
		})
		appendNew(getL(r, "values"), idx(d, "v"))
		appendNew(getL(r, "where"), whereOf(v, f))
		r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
	}
	sec.Set("filled", filled.list())
	// свойства элементов: итог по элементу и свойству (последнее событие), где поставлено, от каких данных
	props := newOdict()
	for _, e := range events {
		if !pyEq(at(e, 2), "prop") {
			continue
		}
		d := asD(at(e, 5))
		f, _ := v.Frame(jint(at(e, 0)))
		el, p := idx(d, "el"), idx(d, "p")
		r := props.get(Tuple{el, p}, func() D {
			return newD("element", el, "title", titleOrHuman(titles, el), "prop", p, "value", nil, "maybe", true,
				"where", newL(), "inputs", newL())
		})
		r.Set("value", idx(d, "v"))
		r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
		appendNew(getL(r, "where"), whereOf(v, f))
		for _, x := range items(idx(d, "in")) {
			k, key, _ := strings.Cut(strOf(x), ":")
			if business[k] {
				appendNew(getL(r, "inputs"), key)
			}
		}
	}
	pl, cl := newL(), newL()
	for _, p := range props.Values() {
		prop := strOf(idx(p, "prop"))
		if w, ok := choiceWhat[prop]; ok {
			cl.Append(newD("element", idx(p, "element"), "title", idx(p, "title"), "what", w, "value", idx(p, "value"),
				"maybe", idx(p, "maybe"), "where", idx(p, "where")))
		} else if prop != "списоквыбора" {
			pl.Append(p)
		}
	}
	sec.Set("props", pl)
	// что можно выбрать в поле: параметры и связи параметров выбора, типы – итог по элементу; список выбора – что
	// код в него добавил и что сделал со списком
	sec.Set("choice", cl)
	lists := newOdict()
	for _, e := range events {
		if !pyEq(at(e, 2), "prop") || !pyEq(idx(asD(at(e, 5)), "p"), "списоквыбора") {
			continue
		}
		d := asD(at(e, 5))
		f, _ := v.Frame(jint(at(e, 0)))
		el := idx(d, "el")
		r := lists.get(el, func() D {
			return newD("element", el, "title", titleOrHuman(titles, el), "added", newL(), "how", newL(), "maybe", true,
				"where", newL())
		})
		if x := get(d, "v"); truthy(x) {
			appendNew(getL(r, "added"), x)
		}
		if x := get(d, "how"); truthy(x) {
			appendNew(getL(r, "how"), x)
		}
		r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
		appendNew(getL(r, "where"), whereOf(v, f))
	}
	sec.Set("lists", lists.list())
	// строки табличных частей объекта: поля – последнее значение по колонке, действия со строками
	rows := newOdict()
	rowFields := map[string]odict{}
	for _, e := range events {
		if !pyEq(at(e, 2), "row") {
			continue
		}
		d := asD(at(e, 5))
		f, _ := v.Frame(jint(at(e, 0)))
		tab := idx(d, "tab")
		var ts *meta.TS
		if m != nil && m.TS != nil {
			ts, _ = m.TS.Get(strOf(tab))
		}
		rk := keyOf(tab)
		r := rows.get(tab, func() D {
			t := humanize(strOf(tab))
			if ts != nil && ts.Synonym != "" {
				t = ts.Synonym
			}
			rowFields[rk] = newOdict()
			return newD("tab", tab, "title", t, "fields", nil, "ops", newL(), "maybe", true, "where", newL())
		})
		how := idx(d, "how")
		var field any
		if pyEq(how, "=") || pyEq(how, "ЗаполнитьЗначения") {
			field = idx(d, "field")
		}
		if truthy(field) {
			x := rowFields[rk].get(field, func() D {
				t := humanize(strOf(field))
				if ts != nil && ts.Cols != nil {
					if col, ok := ts.Cols.Get(strOf(field)); ok && col != nil && col.Synonym != "" {
						t = col.Synonym
					}
				}
				return newD("name", field, "title", t, "values", newL(), "maybe", true)
			})
			if val := idx(d, "v"); val != nil {
				appendNew(getL(x, "values"), val)
			}
			x.Set("maybe", truthy(idx(x, "maybe")) && truthy(at(e, 4)))
		} else {
			appendNew(getL(r, "ops"), how)
		}
		r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
		appendNew(getL(r, "where"), whereOf(v, f))
	}
	rl := newL()
	for _, k := range rows.Keys() {
		r, _ := rows.Get(k)
		x := dcopy(r)
		x.Set("fields", rowFields[k].list())
		rl.Append(x)
	}
	sec.Set("rows", rl)
	// реквизиты и элементы, которые форма добавляет кодом: свой и прикладной код (библиотеки добавляют команды)
	added := newOdict()
	for _, e := range events {
		// реквизит верхнего уровня и элемент; колонки табличных реквизитов (путь) – подробности их механизма
		if !pyEq(at(e, 2), "add") {
			continue
		}
		c, d := jint(at(e, 0)), asD(at(e, 5))
		if v.Layer(c) != LayerLib && !truthy(get(d, "path")) {
			w, n := idx(d, "what"), idx(d, "name")
			added.get(Tuple{w, n}, func() D {
				return newD("what", w, "name", n, "title", get(d, "title"), "where", v.Name(c))
			})
		}
	}
	sec.Set("added", added.list())
	// сообщения и вопросы пользователю – любой слой; журнал регистрации – только свой и прикладной код
	msgs := newOdict()
	for _, e := range events {
		if !pyEq(at(e, 2), "message") {
			continue
		}
		c, d := jint(at(e, 0)), asD(at(e, 5))
		how := idx(d, "how")
		if !isShown(how) && v.Layer(c) == LayerLib {
			continue
		}
		f, line := v.Frame(c)
		text := idx(d, "text")
		r := msgs.get(Tuple{how, text, get(d, "field"), get(d, "tpl"), get(d, "note")}, func() D {
			if !truthy(line) {
				line = at(e, 3)
			}
			r := newD("how", how, "text", text, "field", get(d, "field"), "maybe", true, "where", whereOf(v, f),
				"line", line)
			if tpl := get(d, "tpl"); truthy(tpl) {
				r.Set("tpl", tpl)
				r.Set("args", or(get(d, "args"), newD()))
			}
			if note := get(d, "note"); truthy(note) {
				r.Set("note", note)
			}
			return r
		})
		r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
	}
	sec.Set("messages", msgs.list())
	for _, lv := range [2]struct {
		lvl string
		out D
	}{{"main", sec}, {"more", more}} {
		// исключения прикладного кода: с текстом или на пути сценария
		raises := newOdict()
		for _, e := range events {
			c := jint(at(e, 0))
			if !pyEq(at(e, 2), "raise") || v.Layer(c) == LayerLib || v.level(c) != lv.lvl {
				continue
			}
			d := asD(at(e, 5))
			text := idx(d, "text")
			if !truthy(text) && truthy(at(e, 4)) {
				continue
			}
			r := raises.get(text, func() D {
				return newD("how", "ВызватьИсключение", "text", text, "field", nil, "maybe", true, "where", v.Name(c),
					"line", at(e, 3))
			})
			r.Set("maybe", truthy(idx(r, "maybe")) && truthy(at(e, 4)))
		}
		ml := newL()
		if x := get(lv.out, "messages"); x != nil {
			ml.Append(items(x)...)
		}
		ml.Append(items(raises.list())...)
		lv.out.Set("messages", ml)
		// чтение из базы: таблицы запросов своего и прикладного кода; данные, которые код прочитал
		tables := py.NewDict[string, any]()
		var tkeys []any
		for _, e := range events {
			c := jint(at(e, 0))
			if !pyEq(at(e, 2), "query") || v.Layer(c) == LayerLib || v.level(c) != lv.lvl {
				continue
			}
			ts := items(idx(asD(at(e, 5)), "tables"))
			if len(ts) == 0 {
				ts = []any{"(текст запроса неизвестен)"}
			}
			for _, t := range ts {
				if k := keyOf(t); !tables.Has(k) {
					tables.Set(k, v.Name(c))
					tkeys = append(tkeys, t)
				}
			}
		}
		ql := newL()
		for _, t := range tkeys {
			w, _ := tables.Get(keyOf(t))
			ql.Append(newD("table", t, "where", w))
		}
		lv.out.Set("queries", ql)
		data := newOdict()
		for _, r := range reads {
			c := jint(at(r, 0))
			if k := strOf(at(r, 1)); !business[k] || v.Layer(c) == LayerLib || v.level(c) != lv.lvl {
				continue
			}
			x := data.get(Tuple{at(r, 1), at(r, 3)}, func() D {
				return newD("kind", at(r, 1), "name", at(r, 3), "value", at(r, 5), "reads", 0)
			})
			x.Set("reads", num(idx(x, "reads")).Add(num(at(r, 4))).Any())
		}
		lv.out.Set("reads", data.list())
	}
	// шаги «подробнее»: почему каждый важен
	steps := py.NewDict[string, []string]()
	for _, i := range calls {
		if v.level(i) == "more" && v.Layer(i) != LayerLib {
			if n := v.Name(i); !steps.Has(n) {
				steps.Set(n, v.why(i))
			}
		}
	}
	sl := newL()
	for k, w := range steps.All() {
		sl.Append(newD("proc", k, "why", strs(w)))
	}
	more.Set("steps", sl)
	anyMore := false
	for _, x := range more.Values() {
		anyMore = anyMore || truthy(x)
	}
	if anyMore {
		sec.Set("more", more)
	} else {
		sec.Set("more", nil)
	}
	front, forms := map[string]bool{}, map[string]bool{}
	for _, e := range events {
		switch d := asD(at(e, 5)); strOf(at(e, 2)) {
		case "frontier":
			front[strOf(idx(d, "why"))] = true
		case "open_form":
			if f := idx(d, "form"); truthy(f) {
				forms[strOf(f)] = true
			}
		}
	}
	sec.Set("frontier", strs(sortedSet(front)))
	sec.Set("forms", strs(sortedSet(forms)))
	if libraries != nil {
		var libs counter
		for _, i := range calls {
			if v.Layer(i) == LayerLib {
				for _, n := range head(libraries(v.Module(i)), 1) {
					libs.add(n)
				}
			}
		}
		sec.Set("libraries", libs.mostCommon(-1))
	}
	for _, k := range []string{"decisions", "filled", "props", "choice", "lists", "rows", "added", "messages",
		"queries", "frontier", "forms", "more"} {
		if truthy(idx(sec, k)) {
			return sec
		}
	}
	if truthy(idx(sec, "outcome")) || kind == "платформа" {
		return sec
	}
	return nil
}

// summaryDecisions – _decisions: решения своего и прикладного кода по данным шагов уровня lvl: по входу – значения и
// места кода; сначала реквизиты и параметры, которые решают в своём коде, опции и константы – в конце.
func summaryDecisions(v *View, events []any, lvl string) L {
	dec := newOdict()
	places := map[string]odict{}
	for _, e := range events {
		c := jint(at(e, 0))
		if !pyEq(at(e, 2), "decision") || v.Layer(c) == LayerLib || v.level(c) != lvl {
			continue
		}
		d := asD(at(e, 5))
		for _, x := range items(idx(d, "in")) {
			if !business[strOf(at(x, 0))] {
				continue
			}
			name := or(at(x, 2), at(x, 1))
			k := keyOf(Tuple{at(x, 0), name})
			r := dec.get(Tuple{at(x, 0), name}, func() D {
				places[k] = newOdict()
				return newD("kind", at(x, 0), "name", name, "values", newL(), "places", nil, "own", false)
			})
			appendNew(getL(r, "values"), at(x, 3))
			w, line := v.Name(c), at(e, 3)
			p := places[k].get(Tuple{w, line}, func() D {
				return newD("where", w, "line", line, "src", get(d, "src"), "results", newL(), "maybe", true)
			})
			appendNew(getL(p, "results"), idx(d, "v"))
			p.Set("maybe", truthy(idx(p, "maybe")) && truthy(at(e, 4)))
			r.Set("own", truthy(idx(r, "own")) || v.Layer(c) == LayerOwn)
		}
	}
	var out []D
	for _, k := range dec.Keys() {
		r, _ := dec.Get(k)
		x := dcopy(r)
		x.Set("places", places[k].list())
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b D) int {
		ka, kb := isOptKind(idx(a, "kind")), isOptKind(idx(b, "kind"))
		if ka != kb {
			return b2i(ka) - b2i(kb)
		}
		oa, ob := !truthy(idx(a, "own")), !truthy(idx(b, "own"))
		if oa != ob {
			return b2i(oa) - b2i(ob)
		}
		return pyLen(idx(b, "places")) - pyLen(idx(a, "places"))
	})
	return lOf(out)
}

func isOptKind(k any) bool { return pyEq(k, "fo") || pyEq(k, "const") }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// notRunList – _not_run: что исполнитель не исполнил: важные шаги – по именам, остальные свои и прикладные – числом.
func notRunList(v *View) L {
	out := py.NewDict[string, any]()
	rest := map[string]bool{}
	status := items(idx(v.J, "status"))
	for i := 0; i < v.n; i++ {
		st := status[pyI(v.status[i], len(status))]
		if !truthy(st) || pyEq(st, "rollback") || v.Layer(i) == LayerLib || v.dropped[i] {
			continue
		}
		if v.important(i) {
			if n := v.Name(i); !out.Has(n) {
				out.Set(n, st)
			}
		} else {
			rest[v.Name(i)] = true
		}
	}
	res := newL()
	for k, st := range out.All() {
		res.Append(newD("proc", k, "why", getOr(idx(v.J, "not_run"), pyStr(st), st)))
	}
	if len(rest) > 0 {
		res.Append(newD("proc", "ещё прикладных шагов: "+pyStr(len(rest)), "why", "не исполнены, в сводку не идут"))
	}
	return res
}

func summaryBackground(v *View, libraries LibrariesFn) D {
	var lib []int
	for i := 0; i < v.n; i++ {
		if v.Layer(i) == LayerLib {
			lib = append(lib, i)
		}
	}
	var mc pysum
	for _, x := range v.maybe {
		mc.add(num(x))
	}
	out := newD("calls", v.n, "lib_calls", len(lib), "maybe_calls", mc.val().Any())
	if libraries != nil {
		var c counter
		for _, i := range lib {
			for _, n := range head(libraries(v.Module(i)), 1) {
				c.add(n)
			}
		}
		out.Set("libraries", c.mostCommon(8))
	}
	return out
}

// ---------- текст для аналитика ----------

// RenderSummary – render: сводка → Markdown для аналитика.
func RenderSummary(s D, m *meta.Meta) string {
	sc := orD(get(s, "scenario"))
	t := "Сценарий"
	if x := or(get(sc, "title"), get(sc, "object")); truthy(x) {
		t = pyStr(x)
	}
	lines := []string{"# " + t + ": что срабатывает", ""}
	var bits []string
	if ex := get(sc, "existing"); ex != nil {
		if truthy(ex) {
			bits = append(bits, "записанный объект")
		} else {
			bits = append(bits, "новый объект")
		}
	}
	if data := get(sc, "data"); truthy(data) {
		var parts []string
		for k, x := range asD(data).All() {
			parts = append(parts, attrTitle(m, k)+" = "+pyStr(logicValue(x)))
		}
		bits = append(bits, "данные: "+strings.Join(parts, ", "))
	}
	if w := get(sc, "write"); truthy(w) {
		if pyEq(w, "post") {
			bits = append(bits, "после открытия – проведение («Провести»)")
		} else {
			bits = append(bits, "после открытия – запись")
		}
	}
	if len(bits) > 0 {
		lines = append(lines, "Сценарий: "+strings.Join(bits, "; ")+".", "")
	}
	lines = append(lines, "«При некоторых данных» – значение исполнителю неизвестно, он прошёл обе ветки; без пометки – так "+
		"в этом сценарии. Служебный код библиотек свёрнут.", "")
	for _, sec := range items(idx(s, "stages")) {
		lines = append(lines, renderStage(sec.(D))...)
	}
	if w := get(s, "write"); truthy(w) {
		post := pyEq(get(sc, "write"), "post")
		var res string
		switch x := idx(w, "written"); {
		case x == nil:
			res = "зависит от данных"
		case pyEq(x, true):
			res = pick(post, "проведён", "записан")
		case pyEq(x, false):
			res = pick(post, "не проведён", "не записан")
		default:
			py.Throw("KeyError", pyRepr(x))
		}
		ln := "- " + pyStr(idx(w, "what")) + ": " + res
		if why := get(w, "why"); truthy(why) {
			ln += " – " + pyStr(why)
		}
		lines = append(lines, pick(post, "## Итог проведения", "## Итог записи"), "", ln, "")
	}
	if nr := get(s, "not_run"); truthy(nr) {
		lines = append(lines, "## Куда исполнитель не дошёл", "")
		by := py.NewDict[string, []any]()
		var whys []any
		for _, x := range items(nr) {
			why := idx(x, "why")
			k := keyOf(why)
			ps, ok := by.Get(k)
			if !ok {
				whys = append(whys, why)
			}
			by.Set(k, append(ps, idx(x, "proc")))
		}
		for _, why := range whys {
			ps, _ := by.Get(keyOf(why))
			lines = append(lines, "- "+pyStr(why)+": "+logicNames(ps, 15))
		}
		lines = append(lines, "")
	}
	if b := orD(get(s, "background")); truthy(b) {
		var ls []string
		for _, x := range items(get(b, "libraries")) {
			ls = append(ls, pyStr(at(x, 0))+" "+pyStr(at(x, 1)))
		}
		libs := strings.Join(ls, ", ")
		ln := "- Вызовов процедур " + pyStr(idx(b, "calls")) + ", из них библиотечных " + pyStr(idx(b, "lib_calls"))
		if libs != "" {
			ln += " (" + libs + ")"
		}
		ln += "; под неизвестным условием – " + pyStr(idx(b, "maybe_calls")) + "."
		lines = append(lines, "## Служебный код", "", ln, "")
	}
	return strings.Join(lines, "\n")
}

func pick(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

// действия со строками и списком выбора словами
var opsWords = map[string]string{"Добавить": "добавляет", "Вставить": "вставляет", "Очистить": "очищает",
	"Загрузить": "загружает", "ЗагрузитьКолонку": "загружает колонку", "Удалить": "удаляет",
	"Свернуть": "сворачивает", "Сдвинуть": "сдвигает", "Сортировать": "сортирует",
	"ЗагрузитьЗначения": "загружает значения"}

func opWord(x any) any {
	if s, ok := x.(string); ok {
		if w, ok := opsWords[s]; ok {
			return w
		}
	}
	return x
}

var reCondWords = pyre.MustCompile(`^\s*(?:Если|ИначеЕсли|Пока|If|ElsIf|While)\s+|\s+(?:Тогда|Цикл|Then|Do)\s*(?://.*)?$`,
	pyre.I)

// condText – _cond: текст условия без «Если ... Тогда».
func condText(src any) string {
	s := ""
	if truthy(src) {
		var ok bool
		if s, ok = src.(string); !ok {
			py.Throw("TypeError", "expected string or bytes-like object, got '"+typeName(src)+"'")
		}
	}
	if r := reCondWords.Sub("", s, 0); r != "" {
		return r
	}
	return "\u2026"
}

func markOf(maybe any) string {
	if truthy(maybe) {
		return " (при некоторых данных)"
	}
	return ""
}

// messageText – _message_text: текст сообщения в кавычках; неизвестен – шаблон и что подставляет код.
func messageText(m D) string {
	if t := idx(m, "text"); truthy(t) {
		return "«" + pyStr(t) + "»"
	}
	if tpl := get(m, "tpl"); truthy(tpl) {
		var subs []string
		for k, x := range orD(get(m, "args")).All() {
			if truthy(x) {
				subs = append(subs, k+" – "+pyStr(x))
			}
		}
		s := "«" + pyStr(tpl) + "»"
		if len(subs) > 0 {
			s += " (подставляет код: " + strings.Join(subs, "; ") + ")"
		}
		return s
	}
	return "«текст собирает код»"
}

func isEmptyVal(x any) bool {
	for _, e := range logicEmpty {
		if pyEq(x, e) {
			return true
		}
	}
	return false
}

func onlyEmpty(values L) bool { return values.Len() == 1 && isEmptyVal(values.At(0)) }

func valuesOr(values L, n int) string {
	xs := head(items(values), n)
	ys := make([]any, len(xs))
	for i, x := range xs {
		ys[i] = logicValue(x)
	}
	return pyJoin(" или ", ys)
}

func renderStage(sec D) []string {
	kind := strOf(idx(sec, "kind"))
	level := "###"
	if kind == "платформа" || get(sec, "parent") == nil {
		level = "##"
	}
	head0 := pyStr(idx(sec, "title"))
	if !pyEq(idx(sec, "title"), idx(sec, "stage")) && kind != "платформа" {
		head0 += " (" + pyStr(idx(sec, "stage")) + ")"
	}
	lines := []string{level + " " + head0, ""}
	if out := orD(get(sec, "outcome")); truthy(get(out, "Отказ")) {
		lines = append(lines, "- Отказ: "+pyStr(get(out, "Отказ")))
	}
	if filled := items(idx(sec, "filled")); len(filled) > 0 {
		type grp struct {
			val, maybe any
			names      []any
		}
		var same []*grp
		var rest []D
		for _, x := range filled {
			f := x.(D)
			vals := getL(f, "values")
			if !onlyEmpty(vals) {
				rest = append(rest, f)
				continue
			}
			k := keyOf(Tuple{vals.At(0), idx(f, "maybe")})
			var g *grp
			for _, y := range same {
				if keyOf(Tuple{y.val, y.maybe}) == k {
					g = y
				}
			}
			if g == nil {
				g = &grp{val: vals.At(0), maybe: idx(f, "maybe")}
				same = append(same, g)
			}
			g.names = append(g.names, idx(f, "title"))
		}
		if len(rest) > 0 {
			var parts []string
			for _, f := range head(rest, logicLimit) {
				parts = append(parts, pyStr(idx(f, "title"))+" = "+valuesOr(getL(f, "values"), 3)+markOf(idx(f, "maybe")))
			}
			ln := "- Заполняет: " + strings.Join(parts, "; ")
			if len(rest) > logicLimit {
				ln += " и ещё " + pyStr(len(rest)-logicLimit)
			}
			lines = append(lines, ln)
		}
		for _, g := range same {
			lines = append(lines, "- Очищает ("+pyStr(g.val)+")"+markOf(g.maybe)+": "+logicNames(g.names, logicLimit))
		}
	}
	lines = append(lines, decisionLines(items(idx(sec, "decisions")))...)
	if props := items(idx(sec, "props")); len(props) > 0 {
		type grp struct {
			what  string
			maybe any
			names []any
		}
		var groups []*grp
		for _, x := range props {
			p := x.(D)
			prop, val := strOf(idx(p, "prop")), idx(p, "value")
			var what string
			words, ok := propWords[prop]
			switch {
			case ok && (pyEq(val, "Истина") || pyEq(val, "Ложь")):
				what = pick(pyEq(val, "Истина"), words[0], words[1])
			case prop == "заголовок":
				what = "заголовок"
			case pyEq(val, "неизвестно"):
				what = prop + " решают данные"
			default:
				what = prop
			}
			k := keyOf(Tuple{what, idx(p, "maybe")})
			var g *grp
			for _, y := range groups {
				if keyOf(Tuple{y.what, y.maybe}) == k {
					g = y
				}
			}
			if g == nil {
				g = &grp{what: what, maybe: idx(p, "maybe")}
				groups = append(groups, g)
			}
			n := pyStr(idx(p, "title"))
			if what == "заголовок" {
				n += " = " + pyStr(val)
			}
			g.names = append(g.names, n)
		}
		for _, g := range groups {
			lines = append(lines, "- Элементы – "+g.what+markOf(g.maybe)+": "+logicNames(g.names, 8))
		}
	}
	for _, x := range items(get(sec, "rows")) {
		r := x.(D)
		var vals []D
		var empty []any
		for _, y := range items(idx(r, "fields")) {
			f := y.(D)
			if onlyEmpty(getL(f, "values")) {
				empty = append(empty, idx(f, "title"))
			} else {
				vals = append(vals, f)
			}
		}
		title := pyStr(idx(r, "title"))
		if len(vals) > 0 {
			var parts []string
			for _, f := range head(vals, logicLimit) {
				s := pyStr(idx(f, "title"))
				if fv := getL(f, "values"); fv.Len() > 0 {
					s += " = " + valuesOr(fv, 3)
				}
				parts = append(parts, s+markOf(idx(f, "maybe")))
			}
			ln := "- Заполняет в строках «" + title + "»: " + strings.Join(parts, "; ")
			if len(vals) > logicLimit {
				ln += " и ещё " + pyStr(len(vals)-logicLimit)
			}
			lines = append(lines, ln)
		}
		if len(empty) > 0 {
			lines = append(lines, "- Очищает в строках «"+title+"»: "+logicNames(empty, logicLimit))
		}
		if ops := items(idx(r, "ops")); len(ops) > 0 {
			ws := make([]any, len(ops))
			for i, o := range ops {
				ws[i] = opWord(o)
			}
			lines = append(lines, "- Строки «"+title+"»: "+pyJoin(", ", ws)+markOf(idx(r, "maybe")))
		}
	}
	for _, x := range items(get(sec, "choice")) {
		c := x.(D)
		lines = append(lines, "- Выбор в поле «"+pyStr(idx(c, "title"))+"» – "+pyStr(idx(c, "what"))+": "+
			pyStr(idx(c, "value"))+markOf(idx(c, "maybe")))
	}
	for _, x := range items(get(sec, "lists")) {
		c := x.(D)
		var ws []any
		for _, h := range items(idx(c, "how")) {
			if !pyEq(h, "Добавить") && !pyEq(h, "Вставить") {
				ws = append(ws, opWord(h))
			}
		}
		what := pyJoin(", ", ws)
		var known []any
		unknown := ""
		for _, a := range items(idx(c, "added")) {
			if pyEq(a, "неизвестно") {
				unknown = "добавляет значения, которые вычисляет код"
				continue
			}
			s, ok := a.(string)
			if !ok {
				py.Throw("AttributeError", "'"+typeName(a)+"' object has no attribute 'startswith'")
			}
			if !strings.HasPrefix(s, "«") {
				s = "«" + s + "»"
			}
			known = append(known, s)
		}
		var parts []string
		for _, p := range []string{what, logicNames(known, 6), unknown} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		lines = append(lines, "- Список выбора «"+pyStr(idx(c, "title"))+"»: "+strings.Join(parts, "; ")+
			markOf(idx(c, "maybe")))
	}
	if added := items(get(sec, "added")); len(added) > 0 {
		by := py.NewDict[string, []any]()
		var whats []any
		for _, x := range added {
			a := x.(D)
			k := keyOf(idx(a, "what"))
			ns, ok := by.Get(k)
			if !ok {
				whats = append(whats, idx(a, "what"))
			}
			by.Set(k, append(ns, or(get(a, "title"), idx(a, "name"))))
		}
		var parts []string
		for _, w := range whats {
			ns, _ := by.Get(keyOf(w))
			parts = append(parts, pick(pyEq(w, "реквизит"), "реквизиты", "элементы")+" "+logicNames(ns, 8))
		}
		lines = append(lines, "- Добавляет на форму: "+strings.Join(parts, "; "))
	}
	msgs := items(idx(sec, "messages"))
	for _, x := range head(msgs, logicLimit) {
		m := x.(D)
		kind := "Сообщает"
		switch strOf(idx(m, "how")) {
		case "ПоказатьВопрос":
			kind = "Спрашивает"
		case "ВызватьИсключение":
			kind = "Ошибка"
		case "ЗаписьЖурналаРегистрации":
			kind = "Журнал регистрации"
		}
		ln := "- " + kind + ": " + messageText(m)
		if f := get(m, "field"); truthy(f) {
			ln += " (поле " + pyStr(f) + ")"
		}
		lines = append(lines, ln+markOf(idx(m, "maybe"))+" – "+pyStr(idx(m, "where")))
	}
	if len(msgs) > logicLimit {
		lines = append(lines, "- \u2026 ещё сообщений: "+pyStr(len(msgs)-logicLimit))
	}
	if qs := items(idx(sec, "queries")); len(qs) > 0 {
		lines = append(lines, "- Читает из базы: "+logicNames(pluck(qs, "table"), logicLimit))
	}
	if fs := items(idx(sec, "forms")); len(fs) > 0 {
		lines = append(lines, "- Открывает формы: "+logicNames(fs, logicLimit))
	}
	if fr := items(idx(sec, "frontier")); len(fr) > 0 {
		lines = append(lines, "- Не исполнено: "+pyJoin("; ", head(fr, 5)))
	}
	if lc := get(sec, "lib_calls"); truthy(lc) {
		var ls []string
		for _, x := range head(items(get(sec, "libraries")), 3) {
			ls = append(ls, pyStr(at(x, 0))+" "+pyStr(at(x, 1)))
		}
		ln := "- Служебный код: " + pyStr(lc) + " вызовов"
		if len(ls) > 0 {
			ln += " (" + strings.Join(ls, ", ") + ")"
		}
		lines = append(lines, ln)
	}
	if more := get(sec, "more"); truthy(more) {
		// подробнее – свёрнуто: решения, ошибки и чтение шагов, важных не своими фактами, и сами эти шаги
		inner := decisionLines(items(idx(more, "decisions")))
		for _, x := range head(items(idx(more, "messages")), logicLimit) {
			m := x.(D)
			inner = append(inner, "- Ошибка: "+messageText(m)+markOf(idx(m, "maybe"))+" – "+pyStr(idx(m, "where")))
		}
		if qs := items(idx(more, "queries")); len(qs) > 0 {
			inner = append(inner, "- Читает из базы: "+logicNames(pluck(qs, "table"), logicLimit))
		}
		by := py.NewDict[string, []any]()
		var whys []string
		for _, x := range items(idx(more, "steps")) {
			w := items(idx(x, "why"))
			k := "важен"
			if len(w) > 0 {
				k = pyStr(w[0])
			}
			ps, ok := by.Get(k)
			if !ok {
				whys = append(whys, k)
			}
			by.Set(k, append(ps, idx(x, "proc")))
		}
		for _, w := range whys {
			ps, _ := by.Get(w)
			inner = append(inner, "- Шаги – "+w+": "+logicNames(ps, 10))
		}
		lines = append(lines, "", "<details>", "<summary>Подробнее</summary>", "")
		lines = append(lines, inner...)
		lines = append(lines, "", "</details>")
	}
	lines = append(lines, "")
	if len(lines) > 3 || level == "##" {
		return lines
	}
	return nil
}

func pluck(xs []any, k string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = idx(x, k)
	}
	return out
}

// decisionLines – _decision_lines: решения по данным строками: первые восемь входов с местами кода, остальные
// именами; опции и константы – одной строкой.
func decisionLines(decisions []any) []string {
	var lines []string
	var data, opts []D
	for _, x := range decisions {
		d := x.(D)
		if isOptKind(idx(d, "kind")) {
			opts = append(opts, d)
		} else {
			data = append(data, d)
		}
	}
	for _, d := range head(data, 8) {
		var vs []any
		for _, x := range head(items(idx(d, "values")), 3) {
			vs = append(vs, logicValue(x))
		}
		vals := pyJoin(" / ", vs)
		places := items(idx(d, "places"))
		var shown []string
		for _, x := range head(places, 3) {
			p := x.(D)
			shown = append(shown, "«"+condText(idx(p, "src"))+"» – "+pyJoin(" / ", items(idx(p, "results")))+
				markOf(idx(p, "maybe"))+" ("+pyStr(idx(p, "where"))+", стр. "+pyStr(idx(p, "line"))+")")
		}
		more := ""
		if len(places) > 3 {
			more = "; ещё мест: " + pyStr(len(places)-3)
		}
		lines = append(lines, "- Решает по «"+humanize(strOf(idx(d, "name")))+"» = "+vals+": "+
			strings.Join(shown, "; ")+more)
	}
	if len(data) > 8 {
		var ns []any
		for _, d := range data[8:] {
			ns = append(ns, humanize(strOf(idx(d, "name"))))
		}
		lines = append(lines, "- Решает ещё по данным: "+logicNames(ns, logicLimit))
	}
	if len(opts) > 0 {
		var ns []any
		for _, d := range opts {
			ns = append(ns, humanize(strOf(idx(d, "name")))+" ("+pyJoin(" / ", head(items(idx(d, "values")), 2))+")")
		}
		lines = append(lines, "- Учитывает опции и константы: "+logicNames(ns, logicLimit))
	}
	return lines
}

// ---------- сценарий: допущения ----------

// NotRunWhy – not_run_why: почему прогон не дошёл – заметки прогона о сбое кода формы и непрочитанных модулях.
func NotRunWhy(state D) string {
	var notes []string
	for _, n := range items(get(state, "notes")) {
		if s := strOf(n); strings.HasPrefix(s, "код формы не исполнен") || strings.HasPrefix(s, "модуль ") {
			notes = append(notes, s)
		}
	}
	if s := strings.Join(head(notes, 3), "; "); s != "" {
		return s
	}
	return "журнала этапов нет"
}

// Assumptions – assumptions: допущения исполнителя (режим допущений) → {"data": значения реквизитов и колонок
// документа, "logic": условия своего и прикладного кода, "service": сколько условий служебного кода}.
func Assumptions(j D, found any, layer LayerFn, m *meta.Meta) D {
	kinds := map[string]any{}
	for _, x := range items(get(j, "modules")) {
		kinds[pyStr(at(x, 0))] = at(x, 1)
	}
	stages := items(get(j, "stages"))
	where := py.NewDict[string, L]()
	for _, e := range items(get(j, "events")) {
		si := jint(at(e, 1))
		if !pyEq(at(e, 2), "assume") || si < 0 {
			continue
		}
		top := si
		for p := get(stages[pyI(top, len(stages))], "parent"); p != nil; p = get(stages[pyI(top, len(stages))], "parent") {
			top = jint(p)
		}
		k := keyOf(idx(asD(at(e, 5)), "key"))
		l, ok := where.Get(k)
		if !ok {
			l = newL()
			where.Set(k, l)
		}
		for _, st := range []any{idx(stages[pyI(si, len(stages))], "name"), idx(stages[pyI(top, len(stages))], "name")} {
			appendNew(l, st)
		}
	}
	data, logic := newL(), newL()
	service := 0
	for _, x := range items(found) {
		a := x.(D)
		st, ok := where.Get(keyOf(idx(a, "key")))
		if !ok {
			st = newL()
		}
		item := newD("key", idx(a, "key"), "kind", idx(a, "kind"), "value", atext(idx(a, "value")),
			"set", getOr(a, "set", false), "n", idx(a, "n"), "stages", st)
		if a.Has("on_form") {
			item.Set("on_form", idx(a, "on_form"))
		}
		if strings.HasPrefix(strOf(idx(a, "kind")), "значение") {
			key := strOf(idx(a, "key"))
			n := key
			if i := strings.Index(key, "."); i >= 0 {
				n = key[i+1:]
			}
			// объект «пустой базы» и его реквизит – заголовок от ядра (синоним объекта: реквизит)
			t := get(a, "title")
			if !truthy(t) {
				t = humanize(n)
				if m != nil && m.Attrs != nil {
					if at, ok := m.Attrs.Get(n); ok && at != nil && at.Synonym != "" {
						t = at.Synonym
					}
				}
			}
			item.Set("title", t)
			data.Append(item)
			continue
		}
		mod := idx(a, "module")
		kind, ok := kinds[pyStr(mod)]
		if !ok {
			kind = "common"
		}
		lay := layer(Tuple{mod, kind})
		if lay == LayerLib {
			service++
			continue
		}
		x := dcopy(item)
		x.Set("where", pyStr(mod)+"."+pyStr(idx(a, "proc")))
		x.Set("line", idx(a, "line"))
		x.Set("src", get(a, "src"))
		x.Set("in", or(get(a, "in"), newL()))
		if lay == LayerOwn {
			x.Set("own", true)
		}
		logic.Append(x)
	}
	return newD("data", data, "logic", logic, "service", service)
}

// atext – _atext: значение допущения словами.
func atext(v any) any {
	switch x := v.(type) {
	case bool:
		return pick(x, "Истина", "Ложь")
	case nil:
		return "Неопределено"
	case string:
		if x == "" {
			return "пустая строка"
		}
		return x
	case int, int64, float64:
		return pyStr(v)
	case *base.Ref:
		if x.Kind == "empty" {
			return "пустая ссылка"
		}
	case *base.Date:
		if x.S == "00010101000000" {
			return "пустая дата"
		}
	}
	return pyStr(v)
}

// ---------- перевороты «как пользователь» ----------

var (
	reNotWord = pyre.MustCompile(`[^\wЁё]`, 0)
	reWordRun = pyre.MustCompile(`[\wЁё]+`, 0)
	reQuoted  = pyre.MustCompile(`["«„]([^"»“]+)["»“]`, 0)
	reRefType = pyre.MustCompile(`(?:cfg:)?(\w+Ref)\.(.+)$`, 0)
)

func normWord(s string) string { return py.Lower(reNotWord.Sub("", s, 0)) }

// postingOf – look._posting у журнала j.
func postingOf(j D) map[int]bool { return Posting(NewJournal(j)) }

func isEmptyRef(v any) (*base.Ref, bool) {
	r, ok := v.(*base.Ref)
	return r, ok && r != nil && r.Kind == "empty"
}

func inHave(have map[string]bool, k any) bool { return have[keyOf(k)] }

// RefusalAssumption – refusal_assumption: допущение, из-за которого 1С отказала в проведении (режим допущений,
// post_as_user) → (ключ, обратный исход) | nil. have – ключи заданных (repr ключа).
func RefusalAssumption(j D, have map[string]bool, enumValues EnumValuesFn, m *meta.Meta) Tuple {
	ev := items(get(j, "events"))
	parent := ints(get(orD(get(j, "calls")), "parent"))
	post := postingOf(j)
	for i := len(ev) - 1; i >= 0; i-- {
		mv := ev[i]
		c0 := jint(at(mv, 0))
		if !pyEq(at(mv, 2), "message") || !post[jint(at(mv, 1))] || !(0 <= c0 && c0 < len(parent)) {
			continue
		}
		up := map[int]bool{}
		for c := parent[c0]; 0 <= c && c < len(parent) && !up[c]; c = parent[c] {
			up[c] = true
		}
		md := asD(at(mv, 5))
		text := get(md, "text")
		ts := ""
		if truthy(text) {
			ts = pyStr(text)
		}
		// реквизит базы, имя которого в тексте отказа, – первым
		said := normWord(ts)
		words := saidWords(text)
		var hit Tuple
		if m != nil {
			hit = docLikeFlip(ev[:i], post, said, have, m, text)
		}
		if hit == nil && enumValues != nil {
			hit = enumFlip(ev[:i], post, words, have, enumValues, true)
		}
		if hit != nil {
			return hit
		}
		var cond, baseFlip Tuple
		for k := i - 1; k >= 0; k-- {
			e := ev[k]
			d := asD(at(e, 5))
			bv, isB := get(d, "v").(bool)
			if !pyEq(at(e, 2), "assume") || !isB || inHave(have, get(d, "key")) {
				continue
			}
			kind := get(d, "kind")
			if up[jint(at(e, 0))] && (pyEq(kind, "если") || pyEq(kind, "?()")) {
				if cond == nil {
					cond = Tuple{idx(d, "key"), !bv}
				}
			} else if post[jint(at(e, 1))] && pyEq(kind, "значение реквизита объекта базы") {
				flip := Tuple{idx(d, "key"), pick(bv, "нет", "да")}
				ks := strings.Split(pyStr(idx(d, "key")), ".")
				if strings.Contains(said, py.Lower(ks[len(ks)-1])) {
					return flip
				}
				if baseFlip == nil {
					baseFlip = flip
				}
			}
		}
		if baseFlip == nil && enumValues != nil {
			baseFlip = enumFlip(ev[:i], post, words, have, enumValues, false)
		}
		if cond != nil {
			return cond
		}
		if baseFlip != nil {
			return baseFlip
		}
	}
	return nil
}

// docLikeFlip – _doc_like_flip: пустой реквизит объекта «пустой базы», прочитанный при проведении перед отказом,
// имя которого называет текст отказа, а у документа есть реквизит того же типа → (ключ, «как в документе: Р»).
func docLikeFlip(ev []any, post map[int]bool, said string, have map[string]bool, m *meta.Meta, text any) Tuple {
	for k := len(ev) - 1; k >= 0; k-- {
		e := ev[k]
		d := asD(at(e, 5))
		if !pyEq(at(e, 2), "assume") || !post[jint(at(e, 1))] || !pyEq(get(d, "kind"), "значение реквизита объекта базы") ||
			inHave(have, get(d, "key")) {
			continue
		}
		r, ok := isEmptyRef(get(d, "v"))
		if !ok {
			continue
		}
		ks := strings.Split(pyStr(get(d, "key")), ".")
		if !strings.Contains(said, py.Lower(ks[len(ks)-1])) {
			continue
		}
		if doc := docAttrLike(m, r.Type, text); doc != "" {
			return Tuple{idx(d, "key"), "как в документе: " + doc}
		}
	}
	return nil
}

// saidWords – _said_words: что называет текст отказа – значения в кавычках и слова (без знаков, в нижнем регистре).
func saidWords(text any) map[string]bool {
	s := ""
	if truthy(text) {
		s = pyStr(text)
	}
	out := map[string]bool{}
	for _, x := range append(reQuoted.FindAll(s), reWordRun.FindAll(s)...) {
		if w := normWord(x); w != "" {
			out[w] = true
		}
	}
	return out
}

// enumFlip – _enum_flip: пустой реквизит-перечисление объекта «пустой базы», прочитанный при проведении перед
// отказом → (ключ, первое значение перечисления, которого отказ не называет); named – только реквизит, значения
// которого отказ называет.
func enumFlip(ev []any, post map[int]bool, said map[string]bool, have map[string]bool, enumValues EnumValuesFn,
	named bool) Tuple {
	for k := len(ev) - 1; k >= 0; k-- {
		e := ev[k]
		d := asD(at(e, 5))
		if !pyEq(at(e, 2), "assume") || !post[jint(at(e, 1))] || !pyEq(get(d, "kind"), "значение реквизита объекта базы") ||
			inHave(have, get(d, "key")) {
			continue
		}
		r, ok := isEmptyRef(get(d, "v"))
		if !ok || !strings.HasPrefix(r.Type, "перечислениессылка.") {
			continue
		}
		_, en, _ := strings.Cut(r.Type, ".")
		vals := enumValues(en)
		if named {
			hit := false
			for _, nv := range vals {
				if w := normName(nv[1]); w != "" && said[w] {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		// первое значение, которого отказ не называет; имя пусто (None) – как у Python: не переворот
		for _, nv := range vals {
			if !said[normName(nv[0])] && !said[normName(nv[1])] {
				if nv[0] != "" && nv[0] != meta.NoName {
					return Tuple{idx(d, "key"), nv[0]}
				}
				break
			}
		}
	}
	return nil
}

// normName – norm(x) значения перечисления: имя None (NoName) – str(None).
func normName(s string) string {
	if s == meta.NoName {
		s = "None"
	}
	return normWord(s)
}

// stems – _stems: слова текста основами (первые 5 букв, в нижнем регистре).
func stems(text any) map[string]bool {
	s := ""
	if truthy(text) {
		s = pyStr(text)
	}
	out := map[string]bool{}
	for _, w := range reWordRun.FindAll(py.Lower(s)) {
		if py.Len(w) > 2 {
			out[py.Slice(w, 0, 5)] = true
		}
	}
	return out
}

// docAttrLike – _doc_attr_like: реквизит шапки документа того же ссылочного типа rtype: один – он; несколько – тот,
// все слова синонима которого называет текст отказа (основами) → имя | "".
func docAttrLike(m *meta.Meta, rtype string, text any) string {
	type cand struct{ n, syn string }
	var cands []cand
	if m != nil && m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			var ts []string
			for _, t := range a.Types {
				if t != "" {
					ts = append(ts, t)
				}
			}
			if len(ts) != 1 {
				continue
			}
			mm := reRefType.Match(ts[0])
			if mm == nil {
				continue
			}
			if xr, ok := base.XmlRef.Get(mm.Group(1)); ok && xr+"."+py.Lower(mm.Group(2)) == rtype {
				syn := a.Synonym
				if syn == "" {
					syn = humanize(n)
				}
				cands = append(cands, cand{n, syn})
			}
		}
	}
	if len(cands) > 1 {
		said := stems(text)
		var keep []cand
		for _, c := range cands {
			all := true
			for w := range stems(c.syn) {
				all = all && said[w]
			}
			if all {
				keep = append(keep, c)
			}
		}
		cands = keep
	}
	if len(cands) == 1 {
		return cands[0].n
	}
	return ""
}

// BaseRefFlips – base_ref_flips: «как пользователь» для отказа, перед которым проведение прочитало пустую ссылку –
// реквизит объекта «пустой базы» → [(ключ, «как в документе: Р»), (ключ, «заполнено»)]; nil – нечего.
func BaseRefFlips(j D, m *meta.Meta, have map[string]bool) []Tuple {
	ev := items(get(j, "events"))
	post := postingOf(j)
	for i := len(ev) - 1; i >= 0; i-- {
		mv := ev[i]
		if !pyEq(at(mv, 2), "message") || !post[jint(at(mv, 1))] {
			continue
		}
		for k := i - 1; k >= 0; k-- {
			e := ev[k]
			d := asD(at(e, 5))
			if !pyEq(at(e, 2), "assume") || !post[jint(at(e, 1))] || !pyEq(get(d, "kind"), "значение реквизита объекта базы") {
				continue
			}
			if inHave(have, get(d, "key")) {
				break // ближайший к отказу уже задан – глубже по этому отказу не идти
			}
			r, ok := isEmptyRef(get(d, "v"))
			if !ok || strings.HasPrefix(r.Type, "перечислениессылка.") {
				break
			}
			var out []Tuple
			if doc := docAttrLike(m, r.Type, get(asD(at(mv, 5)), "text")); doc != "" {
				out = append(out, Tuple{idx(d, "key"), "как в документе: " + doc})
			}
			return append(out, Tuple{idx(d, "key"), "заполнено"})
		}
	}
	return nil
}

// BaseRead – _base_read: ключи реквизитов объектов «пустой базы», прочитанных при проведении (по первому появлению).
func BaseRead(j D) []any {
	post := postingOf(j)
	seen := map[string]bool{}
	var out []any
	for _, e := range items(get(j, "events")) {
		d := asD(at(e, 5))
		if pyEq(at(e, 2), "assume") && post[jint(at(e, 1))] && pyEq(get(d, "kind"), "значение реквизита объекта базы") {
			k := get(d, "key")
			if !seen[keyOf(k)] {
				seen[keyOf(k)] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// TypeTries – type_tries: «как пользователь» для поля составного ссылочного типа, которое называет отказ проведения,
// а введено «заполнено» без типа → (реквизит, [имя типа...] по представлению) | nil; done – уже перебранные.
func TypeTries(j D, m *meta.Meta, change any, done map[string]bool) Tuple {
	post := postingOf(j)
	given := map[string]any{}
	for _, c := range items(change) {
		if _, isD := at(c, 1).(D); !isD {
			given[py.Lower(pyStr(at(c, 0)))] = at(c, 1)
		}
	}
	type na struct {
		n string
		a *meta.Attr
	}
	attrs := map[string]na{}
	if m != nil && m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			attrs[py.Lower(n)] = na{n, a}
		}
	}
	ev := items(get(j, "events"))
	for i := len(ev) - 1; i >= 0; i-- {
		e := ev[i]
		if !pyEq(at(e, 2), "message") || !post[jint(at(e, 1))] {
			continue
		}
		fv := get(asD(at(e, 5)), "field")
		fld := ""
		if truthy(fv) {
			fld = pyStr(fv)
		}
		fld = py.Lower(reObjPrefix.Sub("", py.Strip(fld), 0))
		hit, ok := attrs[fld]
		if !ok || done[hit.n] {
			continue
		}
		if g, ok := given[fld]; ok && !pyEq(g, "заполнено") {
			continue
		}
		var names []string
		all := true
		n := 0
		for _, t := range hit.a.Types {
			if t == "" {
				continue
			}
			n++
			mm := reRefType.Match(t)
			if mm == nil {
				all = false
				continue
			}
			if _, ok := base.XmlRef.Get(mm.Group(1)); !ok || mm.Group(1) == "EnumRef" {
				all = false
			}
			names = append(names, mm.Group(2))
		}
		if n > 1 && all {
			// как в окне выбора типа платформы – по представлению («Кассы» раньше «Кассы ККМ»)
			slices.SortStableFunc(names, func(a, b string) int {
				return strings.Compare(py.Lower(humanize(a)), py.Lower(humanize(b)))
			})
			return Tuple{hit.n, strs(names)}
		}
	}
	return nil
}

// Refusals – _refusals: тексты сообщений этапов проведения (без повторов, по первому появлению).
func Refusals(j D) []string {
	post := postingOf(j)
	seen := map[string]bool{}
	var out []string
	for _, e := range items(get(j, "events")) {
		if pyEq(at(e, 2), "message") && post[jint(at(e, 1))] {
			d := asD(at(e, 5))
			s := ""
			if x := or(get(d, "text"), get(d, "tpl")); truthy(x) {
				s = pyStr(x)
			}
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// ---------- сценарий: сводка после исполнения ----------

// Scenario – описание сценария в сводке (как в logic.run): объект, заголовок, форма, записанный ли, данные, запись.
func Scenario(f D, m *meta.Meta, name string) D {
	title := humanize(name)
	if m != nil && m.Synonym != "" {
		title = m.Synonym
	}
	var w any = truthy(get(f, "write"))
	if pyEq(get(f, "write"), "post") {
		w = "post"
	}
	s := newD("object", idx(f, "base"), "title", title, "form", get(f, "form"), "existing", truthy(get(f, "existing")),
		"data", or(get(f, "data"), newD()), "write", w)
	if x := get(f, "change"); truthy(x) {
		s.Set("change", x)
	}
	if x := get(f, "react"); truthy(x) {
		if isL(x) || isD(x) {
			s.Set("react", x)
		} else {
			s.Set("react", true)
		}
	}
	if truthy(get(f, "sample")) {
		s.Set("sample", true)
	}
	return s
}

// RunSummary – часть run после исполнения сценария: метаданные объекта (без расширений), слой и раздел по составу
// подсистем, сводка журнала j и допущения итога state; titles – заголовки элементов спецификации.
func RunSummary(repo *source.Repo, f, j, state, titles D) (D, *meta.Meta) {
	t, name, _ := parseBase(strOf(idx(f, "base")))
	objXML, _ := must2(repo.ObjectXML(t, name))
	m := must(meta.LoadMeta(objXML))
	members := must(repo.SubsystemMembers())
	roots := map[string]bool{}
	for k, n := range must(repo.Subsystems()).All() {
		roots[k] = n.Cmd
	}
	own := t + "." + name
	lay := LayerRule(members, roots, own)
	s := Summarize(j, lay, m, titles, Scenario(f, m, name),
		func(mod any) []string { return LibraryOf(members, mod) }, SectionRule(members, roots, own))
	if a := get(state, "assumptions"); a != nil {
		s.Set("assumptions", Assumptions(j, a, lay, m))
	}
	return s, m
}

// logicResultKeys – итог исполнения кода формы, который run отдаёт вместе со сводкой и журналом.
var logicResultKeys = []string{"visible", "enabled", "readonly", "title", "notes", "unknown", "why", "fo", "page",
	"form_readonly", "movements", "assumptions", "sources", "src_decided", "entered", "made", "created",
	"sample_notes", "pressed", "list_choices", "compose"}

// LogicRun – run: сценарий формы с журналом этапов: f – как у ResolveBase (base, form, data, existing, rights) и
// "write": true – после открытия записать объект; fo – опции сценария поверх продукта. → (сводка, журнал, итог
// исполнения кода формы). Журнала нет – исключение NotRun.
func LogicRun(repoName string, f, fo D) (D, D, D) {
	s, j, res, _ := logicRun(repoName, f, fo)
	return s, j, res
}

// logicRun – LogicRun и состояние прогона (входы формы – state["inputs"]; сверх оракула – ext_logic_fo.go).
func logicRun(repoName string, f, fo D) (D, D, D, D) {
	ff := dcopy(f)
	ff.Set("trace", true)
	ff.Set("flow", true)
	if truthy(get(f, "sample")) {
		ff.Set("sample_trace", true)
	}
	state := newD()
	spec, _ := ResolveBase(ff, repoName, false, fo, nil, state)
	if truthy(get(f, "sample")) {
		// база мастера: данные, которых нет, – как их предложил бы мастер (одна организация, один склад ...)
		state = orD(get(state, "sample_run"))
	}
	repo := CanvasRepo(repoName, false)
	titles := newD()
	Walk(orL(get(spec, "items")), func(it D, _ L, _ int) {
		if truthy(get(it, "name")) && truthy(TitleOf(it)) {
			titles.Set(pyStr(idx(it, "name")), TitleOf(it))
		}
	})
	j := orD(get(state, "trace"))
	if !truthy(get(j, "calls")) {
		py.Throw(NotRun, NotRunWhy(state))
	}
	s, _ := RunSummary(repo, f, j, state, titles)
	res := newD()
	for _, k := range logicResultKeys {
		res.Set(k, get(state, k))
	}
	if a := get(state, "base_asked"); base.Ext && a != nil {
		res.Set("base_asked", a) // (base.Ext) чего нет в данных базы прогона: core/rt/ext_base_rows.go
	}
	return s, j, res, state
}
