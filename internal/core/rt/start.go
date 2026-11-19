// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/start.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/mxl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// startState – поля раздела start, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type startState struct {
	startItemGot      *Dict        // item_got: ответ последней вложенной формы (editor_forms); nil – None
	startItemOut      *Dict        // item_out: снимок формы (item_view); nil – None
	startUserComputed *Set[string] // user_computed: реквизиты, которые код формы присвоил в ответ на ввод (input_user)
	// choiceBound – choice_bound: ссылки, реквизиты которых решил выбор пользователя в поле с параметрами выбора
	// (choice_bind): ссылка (по тождеству) → значения отбора и откуда они
	choiceBound map[*base.Ref]*choiceBind
	// MadeOut – made_out: новый объект не «Создать» (make) – значения реквизитов словами (result["made"]); nil – нет
	MadeOut *Dict
	// checking – checking: идёт ПроверитьЗаполнение() объекта формы (object_check): проверка внутри неё – как вызов
	checking int
}

// choiceBind – значение choice_bound: {реквизит в нижнем регистре: значение отбора} и откуда каждое (choiceGot).
type choiceBind struct {
	vals *py.Dict[string, base.Value]
	src  *py.Dict[string, choiceGot]
}

// choiceGot – отбор списка выбора по реквизиту (choice_filters): значение, путь связи (Ok – связь, а не параметр),
// очищать.
type choiceGot struct {
	v     base.Value
	path  OptStr
	clear bool
}

// StartOpenForm – sample["open_form"]: вложенный прогон формы, которую открыл код (имя, параметры, что делает в ней
// аналитик – plan | nil, временное хранилище сеанса) → ответ вложенной формы | nil.
type StartOpenForm func(name string, params base.Value, plan *Dict, temp *py.Dict[string, base.Value]) *Dict

// StartSessionHook – sample["session"]["hook"]: мастер ведёт форму владельца (движок, путь, части формы) → путь | nil.
type StartSessionHook func(e *Engine, st *base.State, parts *base.EditorParts) *base.State

// ReactKey – _react_key: Поле реакции из запроса: имя элемента, реквизита или «Объект.Имя» → ключ в нижнем регистре.
func ReactKey(x any) string {
	k := py.Lower(py.Strip(canon.PyStr(x)))
	for _, p := range []string{"объект.", "object."} {
		k = strings.TrimPrefix(k, p)
	}
	return base.Get(base.StdAlias, k, k)
}

// startInput – _INPUT: колонка строки, которую пользователь вводит сам (ввод пользователя, change_row).
var startInput = &struct{ _ byte }{}

var startFilledRe = pyre.MustCompile(`\s*(заполнено|filled)\b`, pyre.I)

// startFilledWord – _filled_word: Значение данных сценария «заполнено» (в том числе «заполнено: представление»).
func startFilledWord(v any) bool {
	s, ok := v.(string)
	return ok && startFilledRe.Match(s) != nil
}

// startEnteredText – _entered_text: Что ввёл пользователь (ввод пользователя, self.entered) – как данные сценария:
// число, «заполнено», дата «ДД.ММ.ГГГГ», булево, строка.
func startEnteredText(v any) any {
	switch x := v.(type) {
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return ""
		}
		return py.Slice(x.S, 6, 8) + "." + py.Slice(x.S, 4, 6) + "." + py.Slice(x.S, 0, 4)
	case *base.Some:
		return "заполнено"
	}
	return v
}

// ---------- помощники раздела ----------

// startProps – st.items.get(key) or {}: свойства элемента в пути (nil – нет; читать, не менять).
func startProps(st *base.State, key string) *Dict {
	v, _ := st.Items.Get(key)
	d, _ := v.(*Dict)
	return d
}

// startWith – {**props, k1: v1, ...}: новый словарь свойств.
func startWith(props *Dict, kv ...any) *Dict {
	d := props.Copy()
	if d == nil {
		d = NewDict()
	}
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// startListItems – элементы тела списка (b.d массива, списка значений); не список – нет.
func startListItems(b *base.Body) []base.Value {
	if l := b.L(); l != nil {
		return l.V
	}
	return nil
}

// startPropItems – st.r(c).d.items() тела структуры: ключ → свойство.
func startPropItems(b *base.Body) *py.Dict[string, base.Entry] {
	if p := b.P(); p != nil {
		return &p.Dict
	}
	return nil
}

// startOr – x or def.
func startOr(x, def any) any {
	if truthy(x) {
		return x
	}
	return def
}

// startLowerName – meta["name"].lower(): имени нет (None) – AttributeError, как у Python.
func startLowerName(name string) string {
	if name == base.NoName {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
	}
	return py.Lower(name)
}

// startNameText – f"{meta['name']}": имени нет – «None».
func startNameText(name string) string {
	if name == base.NoName {
		return "None"
	}
	return name
}

// startModName – meta["name"] аргументом module: None – "".
func startModName(name string) string {
	if name == base.NoName {
		return ""
	}
	return name
}

// startColl – значение-коллекция или nil.
func startColl(v base.Value) *base.Coll {
	c, _ := v.(*base.Coll)
	return c
}

// startName – getattr(v, "name", ""): имя у значения перечисления, ссылки, особого объекта, типа.
func startName(v base.Value) (string, bool) {
	switch x := v.(type) {
	case *base.SysVal:
		return x.Name, true
	case *base.Ref:
		return x.Name, true
	case *base.Sp:
		return x.Name, true
	case *base.TypeV:
		return x.Name, true
	}
	return "", false
}

// startTypeName – type(v).__name__ для текстов исключений Python.
func startTypeName(v base.Value) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	}
	if v == base.U {
		return "_Unknown"
	}
	return "object"
}

// startLowerOf – (x or "").lower(): не строка – AttributeError, как у Python.
func startLowerOf(x base.Value) string {
	if !truthy(x) {
		return ""
	}
	s, ok := x.(string)
	if !ok {
		py.Throw("AttributeError", "'"+startTypeName(x)+"' object has no attribute 'lower'")
	}
	return py.Lower(s)
}

// startItem – self.form.items[key]: нет – KeyError.
func (e *Engine) startItem(key string) *base.FormItem {
	it, ok := e.Form.Items.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return it
}

// startXML – it["xml"].get(tag) or "".
func startXML(it *base.FormItem, tag string) string {
	if it == nil {
		return ""
	}
	return base.Get(it.XML, tag, "")
}

// startHandler – _, st, _ = self.run_chain(self.form_ctx, key, vals, st, handler=True).
func (e *Engine) startHandler(key string, vals []base.Value, st *base.State) *base.State {
	_, fin, _ := e.RunChain(e.FormCtx, key, vals, st, true)
	return fin
}

// startHas – h.lower() in self.procs.
func (e *Engine) startHas(h string) bool { return e.Procs.Has(py.Lower(h)) }

// startAppend – d[k].append(x) у списка словаря.
func startAppend(d *Dict, k string, x any) {
	l, _ := d.Get(k)
	ls, _ := l.([]any)
	d.Set(k, append(ls, x))
}

// startThrow – ошибка разбора (bsl.Proc.AST) как исключение Python.
func startThrow(err error) {
	if x, ok := err.(*py.Exc); ok {
		panic(x)
	}
	if t := py.TypeOf(err); t != "" {
		panic(&py.Exc{Type: t, Msg: err.Error()})
	}
	panic(err)
}

// startMetaOf – (self.meta_of(t, self.meta_proper(t, name.lower(), name)) or {}) if t else {}: метаданные набора
// «Вид.Объект»; нет – nil.
func (e *Engine) startMetaOf(set string) *meta.Meta {
	kind, name, _ := strings.Cut(set, ".")
	t, ok := base.KindByName.Get(py.Lower(kind))
	if !ok || t == "" {
		return nil
	}
	return e.MetaOf.Of(t, e.MetaProper(t, py.Lower(name), name))
}

// ---------- запуск ----------

// startEvent0 – событие открытия: имя, аргументы, есть ли Отказ.
type startEvent0 struct {
	name   string
	args   []base.Value
	cancel bool
}

// Run – run: Обработчики открытия в порядке платформы: у записанного объекта – ПриЧтенииНаСервере(ТекущийОбъект),
// затем у любого – ПриСозданииНаСервере(Отказ, СтандартнаяОбработка) и ПриОткрытии(Отказ); у формы отчёта с основной
// схемой между ними – загрузка варианта и события загрузки настроек (load_variant).
func (e *Engine) Run() *Dict {
	st := e.Initial()
	rt := e.Rt()
	if e.Track {
		nested := false
		for _, k := range []string{"record", "editor", "default", "capture", "item", "session", "owner"} {
			if truthy(dictGet(e.Sample, k)) {
				nested = true
				break
			}
		}
		if !nested {
			// история базы примера: документы мастера до сценария ввёл и провёл код 1С (rt/sample_regs.go); вложенные
			// прогоны мастера её не повторяют
			e.BaseHistory()
		}
	}
	for _, p := range anyList(dictGet(e.Sample, "params")) {
		kv := startPair(p)
		e.Params.Set(py.Lower(kv[0].(string)), rt.PlainIn(kv[1])) // параметры, с которыми код открыл форму (ОткрытьФорму)
	}
	if tmp, ok := dictGet(e.Sample, "temp").(*Dict); ok {
		for addr, x := range tmp.All() {
			// временное хранилище – на сеанс: записи формы, которая открыла эту, – копией
			e.TempStorage("put", []base.Value{rt.PlainIn(x), addr}, st)
		}
	}
	e.TmpPut = NewSet[string]()
	opened := e.StageBegin("Открытие формы", "платформа")
	object := e.Form.MainKind == "object"
	if object {
		if e.Movements && rt.Mech.Platform && !e.Existing {
			e.TsKnown(st)
		}
		if !e.Existing {
			e.extFolderFirst(st) // (base.Ext) группа – группой до заполнения: ext_folder_first.go
		}
		if e.Make != nil && !e.Existing {
			e.MakeNew(st)
		} else if !(e.Exact && e.Existing) && !(e.MovOwnDoc && e.Existing) && (e.Code == nil || e.Code.Fill != "") {
			// записанный объект платформа не заполняет: ОбработкаЗаполнения – у нового; созданный кодом – только по
			// Заполнить() (code "fill"); (base.Ext) документ базы целиком в данных (Movements.Own, engine repost) –
			// перепроведение записанного, заполнения нет
			if base.Ext && e.Code != nil && e.Code.Prefill {
				e.extPrefill(st) // (base.Ext) данные сценария – и до Заполнить(): ext_prefill.go
			}
			e.FillNew(st, nil)
		}
		if e.Existing {
			e.MarkWritten(st)
		}
		if rec, ok := dictGet(e.Sample, "record").(*Dict); ok {
			for k, v := range rec.All() {
				if st.Obj.Has(k) { // пример мастера: запись, созданная в своей форме (rec_form) – её значения
					st.Put(st.Obj, k, v)
				}
			}
		}
		own, _ := dictGet(e.Sample, "owner").(*Dict)
		for k, v := range own.All() {
			if st.Obj.Has(k) { // пример мастера: форма записанного владельца набора (owner_editor) – его значения
				st.Put(st.Obj, k, v)
			}
		}
		if r, ok := dictGet(own, "ссылка").(*base.Ref); ok {
			// форма открыта для этой записи (Ключ): запросы по ней – про объекты примера
			e.Params.Set("ключ", r)
			if e.Scenario == nil {
				e.Scenario = NewSet[Key2]()
			}
			e.Scenario.Add(Key2{r.Type, r.Name})
		}
	}
	for k, v := range e.Data.All() {
		e.ApplyData(st, k, v)
	}
	if (e.UnknownRest || e.Exact) && e.Existing && object {
		e.ForgetRest(st) // exact: реквизиты записанного объекта вне данных сценария – неизвестны
	}
	// входы – то, что код читает с этого момента: данные сценария поставлены, их можно поменять в лаборатории
	e.journalStart = &journalStart0{Obj: st.Obj.Dict.Copy(), Mod: st.Mod.Dict.Copy(), Params: e.Params.Copy()}
	e.Journal, e.Assigned, e.UserOver = JournalOn, NewSet[Key2](), NewSet[Key2]()
	var events []startEvent0
	if e.Existing && object {
		events = append(events, startEvent0{"OnReadAtServer", []base.Value{&base.Sp{Kind: "obj"}}, false})
	}
	events = append(events, startEvent0{"OnCreateAtServer", []base.Value{false, true}, true},
		startEvent0{"OnOpen", []base.Value{false}, true})
	if e.Code != nil {
		events = nil // объект пишет код: форма не открывается (code_scenario)
	}
	for _, ev := range events {
		if ev.name == "OnOpen" && e.Form.Report && e.Schema != nil {
			st = e.LoadVariant(st) // форма отчёта: загрузка варианта в компоновщик (до ПриОткрытии)
		}
		e.HasCancel = ev.cancel // первый параметр – Отказ (у ПриЧтенииНаСервере его нет)
		func() {
			_, end := e.Stage(Stages[ev.name], "форма")
			defer end()
			vals := slices.Clone(ev.args) // параметры события – общие у «перед», основного и «после» (Отказ по ссылке)
			for _, h := range e.Form.Handlers(ev.name, e.Procs.Has) {
				if !e.startHas(h) {
					e.Note("нет процедуры обработчика " + h)
					continue
				}
				var out []base.Value
				_, st, out = e.RunChain(e.FormCtx, py.Lower(h), vals, st, true)
				if out != nil && len(out) == len(vals) {
					vals = slices.Clone(out)
				}
			}
		}()
	}
	e.StageEnd(opened)
	if base.Ext {
		st = e.extListData(st) // строки динамических списков: ПриПолученииДанныхНаСервере (ext_dynlist.go)
	}
	user := e.MovInput != "" && object
	if len(e.Changes) > 0 || user {
		// сценарий: пользователь меняет поля – значение и ПриИзменении элемента, как при вводе в форме; режим
		// движений с вводом (movements["input"]) – вводит всё, что в форму можно ввести (input_user)
		func() {
			_, end := e.Stage("Изменение полей", "платформа")
			defer end()
			e.MovChanging = e.Movements
			defer func() { e.MovChanging = false }()
			if user {
				st = e.InputUser(st)
			} else {
				for _, c := range e.Changes {
					e.Action0 = e.Work() // каждое изменение – своё действие пользователя (MAX_STEPS)
					st = e.ChangeField(st, c.Key, c.Value)
				}
			}
		}()
	}
	for _, name := range e.Presses {
		// сценарий: пользователь нажимает команду формы – действие команды, как кнопкой; своё действие (MAX_STEPS)
		e.Action0 = e.Work()
		if s, ok := e.extPressEvent(st, name); ok { // (base.Ext) событие элемента или формы: ext_events.go
			st = s
			continue
		}
		func() {
			_, end := e.Stage("Команда: "+name, "форма")
			defer end()
			st = e.PressButton(st, name)
		}()
	}
	if e.Code != nil && object {
		op := e.Code.Op
		if op == "" {
			op = "write"
		}
		label, ok := startCodeOps[op]
		if !ok {
			label = "запись"
		}
		e.Action0 = e.Work()
		func() {
			_, end := e.Stage("Из кода: "+label, "платформа")
			defer end()
			st = e.CodeScenario(st)
		}()
	} else if e.WriteAfter != "" && object {
		// сценарий «открыть и записать»: пользователь нажимает «Записать» (write="post" – у проводимого документа
		// «Провести») – запись в порядке платформы до конца
		post := e.WriteAfter == "post" && e.Meta.Kind == "Document" && e.Meta.Posting
		if e.WriteAfter == "post" && !post {
			e.Note("проведение: объект не проводится – «Записать»")
		}
		e.Action0 = e.Work()
		name, mode := "Запись", ""
		if post {
			name, mode = "Проведение", "post"
		}
		func() {
			_, end := e.Stage(name, "платформа")
			defer end()
			st = e.WriteScenario(st, mode)
		}()
		if truthy(e.React) {
			st = e.ReactFields(st)
		}
	}
	if truthy(e.Sample) {
		st = e.Idle(st)
	}
	if e.Track && !slices.ContainsFunc([]string{"record", "editor", "default", "capture", "item", "session"},
		func(k string) bool { return truthy(dictGet(e.Sample, k)) }) {
		st = e.VisitPages(st) // вложенные прогоны мастера вкладок не открывают
	}
	if truthy(dictGet(e.Sample, "default")) {
		st = e.PressDefault(st)
	}
	if truthy(dictGet(e.Sample, "item")) {
		st = e.ItemSession(st)
	}
	if truthy(dictGet(e.Sample, "editor")) {
		st = e.EditorSession(st)
	}
	if truthy(dictGet(e.Sample, "session")) {
		st = e.SessionOpen(st)
	}
	if truthy(dictGet(e.Sample, "capture")) && object {
		st = e.WriteRecord(st)
	}
	if plan, ok := dictGet(e.Sample, "press").(*Dict); ok && truthy(e.Sample) {
		st = e.AnalystSteps(st, plan) // форма обработки: «Далее» до результата
	} else if truthy(e.Sample) && truthy(dictGet(e.Sample, "press")) {
		cmd, _ := dictGet(e.Sample, "press").(string)
		st = e.Press(st, cmd)
	}
	if truthy(e.Sample) && truthy(dictGet(e.Sample, "compose")) && e.Form.Report && e.Schema != nil {
		// «Сформировать» отчёта по базе примера (dcs_compose): своё действие пользователя (MaxSteps)
		e.Action0 = e.Work()
		st = e.ComposeReport(st)
	}
	return e.Result(st)
}

// startPair – пара (ключ, значение) из списка или кортежа (sample["params"], plan["set"]).
func startPair(x any) [2]any {
	switch p := x.(type) {
	case []any:
		if len(p) == 2 {
			return [2]any{p[0], p[1]}
		}
	case base.Tuple:
		if len(p) == 2 {
			return [2]any{p[0], p[1]}
		}
	case [2]any:
		return p
	}
	py.Throw("ValueError", "not enough values to unpack (expected 2)")
	return [2]any{}
}

// PressDefault – press_default: Пример мастера: в форме, которую открыл код (ОткрытьФорму), аналитик нажимает кнопку по
// умолчанию – действие её команды; форма выбора так закрывается (Закрыть(Результат) – self.closed).
func (e *Engine) PressDefault(st *base.State) *base.State {
	btn := e.DefaultButton(st)
	cmd := ""
	if btn != nil {
		c := startXML(btn, "CommandName")
		cmd = c[strings.LastIndex(c, ".")+1:]
	}
	var actions []string
	if cmd != "" {
		actions = e.CommandHandlers(cmd)
	}
	if len(actions) == 0 {
		e.Note("кнопка по умолчанию не найдена или без действия – не нажата")
		return st
	}
	for _, action := range actions { // «перед» расширений, действие команды, «после»
		e.HasCancel = false
		st = e.startHandler(action, []base.Value{base.U}, st)
	}
	return st
}

// DefaultButton – default_button: Кнопка по умолчанию формы: та, которой код поставил КнопкаПоУмолчанию = Истина (и не
// скрыл), иначе из Form.xml (DefaultButton), если код её не снял; → элемент Form.xml | nil.
func (e *Engine) DefaultButton(st *base.State) *base.FormItem {
	for key, it := range e.Form.Items.All() {
		props := startProps(st, key)
		if dictGet(props, "p:кнопкапоумолчанию") == true && dictGet(props, "видимость") != false {
			return it
		}
	}
	for key, it := range e.Form.Items.All() {
		if startXML(it, "DefaultButton") == "true" && dictGet(startProps(st, key), "p:кнопкапоумолчанию") != false {
			return it
		}
	}
	return nil
}

// EditorParts – editor_parts.
func (e *Engine) EditorParts(setObj string) *base.EditorParts {
	return base.EditorPartsOf(e.Form, setObj)
}

// FormObtained – form_obtained: ОткрытьФорму стандартной формы объекта («Справочник.Имя.ФормаОбъекта»): какую форму
// откроет 1С, решает ОбработкаПолученияФормы(ВидФормы, Параметры, ВыбраннаяФорма, ДополнительнаяИнформация,
// СтандартнаяОбработка) модуля менеджера – исполняется здесь, с параметрами открытия, как у платформы при получении
// формы. Выбрал форму (СтандартнаяОбработка = Ложь) – её полное имя; иначе имя как было (форма по умолчанию – у
// вложенного прогона).
func (e *Engine) FormObtained(name string, params base.Value, st *base.State) string {
	bits := strings.Split(name, ".")
	kind := ""
	if len(bits) == 3 {
		kind, _ = base.StdForms.Get(py.Lower(bits[2]))
	}
	t := ""
	if kind != "" {
		t, _ = base.KindByName.Get(py.Lower(bits[0]))
	}
	var m *base.ModuleCtx
	if t != "" {
		m = e.Module("manager", t, bits[1])
	}
	if m == nil || !m.Procs.Has("обработкаполученияформы") {
		return name
	}
	rt := e.Rt()
	pv := params
	if _, ok := pv.(*base.Coll); !ok {
		pv = rt.Empty("struct")
	}
	args := []base.Value{kind, pv, nil, rt.Empty("struct"), true}
	saved := e.HasCancel
	e.HasCancel = false
	var fin *base.State
	var out []base.Value
	raised := false
	func() {
		defer func() {
			e.HasCancel = saved
			if r := recover(); r != nil {
				if _, ok := r.(*base.Raise); ok {
					raised = true
					return
				}
				panic(r)
			}
		}()
		_, fin, out = e.RunChain(m, "обработкаполученияформы", args, st, true)
	}()
	if raised {
		return name
	}
	if fin != st {
		st.Become(fin)
	}
	var chosen, std base.Value = nil, true
	if len(out) > 4 {
		chosen, std = out[2], out[4]
	}
	cs, ok := chosen.(string)
	if std != false || !ok || py.Strip(cs) == "" {
		return name
	}
	cs = py.Strip(cs)
	if len(strings.Split(cs, ".")) >= 4 {
		return cs
	}
	if !strings.Contains(cs, ".") {
		cs = "Форма." + cs
	}
	return bits[0] + "." + bits[1] + "." + cs
}

// EditorSession – editor_session: Пример мастера (решения пользователя 01.10: «ближе к 1С»): структура владельца,
// которой нет в базе, – как её строит аналитик в форме владельца после открытия (editor_parts). План –
// sample["editor"]: {"set": «Вид.Объект» набора, "wanted": {поле: [значения]}} – код искал запись набора с такими
// значениями и не нашёл: в структуре выделен корень – двойной щелчок по строкам палитры, пока редактор не добавит
// строку; заготовки – по одной; затем «Записать» (form_write) – записи набора, которые записал её код (written_capture);
// не записалась – снимок новых строк структуры (editor_capture). → путь после действий; self.editor_out – снимок.
func (e *Engine) EditorSession(st *base.State) *base.State {
	plan, _ := dictGet(e.Sample, "editor").(*Dict)
	set, _ := dictGet(plan, "set").(string)
	parts := e.EditorParts(set)
	e.EditorOut = NewDict("records", []any{}, "notes", []any{})
	if parts == nil {
		startAppend(e.EditorOut, "notes", "форма не редактор набора")
		return st
	}
	tree, _ := st.Mod.Get(parts.Tree)
	pal, _ := st.Mod.Get(parts.Palette)
	tc, pc := startColl(tree), startColl(pal)
	if !(tc != nil && base.InTree(tc, st) == tc && pc != nil && base.InTree(pc, st) == pc) {
		startAppend(e.EditorOut, "notes", "структура или палитра не построены при открытии")
		return st
	}
	prows, _ := e.TreeRows(pc, st, true)
	top := slices.Clone(startListItems(st.R(base.VtRows(tc, st))))
	var root *base.Coll
	if len(top) == 1 && e.EditorRef(top[0], parts, st) == nil {
		root = startColl(top[0])
	}
	wanted, _ := dictGet(plan, "wanted").(*Dict)
	rt := e.Rt()
	var added []*base.Coll
	for _, prow := range prows {
		if wanted.Len() > 0 {
			ok := true
			for f, vals := range wanted.All() {
				hit := false
				for _, x := range anyList(vals) {
					if rt.Eq1C(e.Member(prow, f, f, st), x) == true {
						hit = true
						break
					}
				}
				if !hit {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		st, added = e.EditorPick(st, parts, root, prow)
		if len(added) > 0 {
			break
		}
	}
	if len(added) == 0 {
		startAppend(e.EditorOut, "notes", "редактор не добавил искомое")
		return st
	}
	// заготовки: пустые строки, которые редактор добавил вместе с выбранной
	var blanks []*base.Coll
	for _, r := range added[1:] {
		if len(startListItems(st.R(base.VtRows(e.TreeKids(r, st), st)))) == 0 {
			blanks = append(blanks, r)
		}
	}
	for _, ph := range blanks {
		for _, prow := range prows {
			var got []*base.Coll
			st, got = e.EditorPick(st, parts, ph, prow)
			if len(got) > 0 {
				break
			}
		}
	}
	// аналитик записывает форму («Записать»): записи набора – объекты, которые записал её код (раунд 163); не
	// записалась – снимок строк структуры, как раньше
	rs := e.EditorRs(plan)
	before := NewSet[string]()
	if rs != nil {
		for _, r := range qOrder(rs) {
			before.Add(r.Name)
		}
	}
	var written *base.State
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*base.Raise); ok {
					written, e.WriteState = nil, NewDict("written", false, "fail", "исключение при записи")
					return
				}
				panic(r)
			}
		}()
		written = e.FormWrite(st.Fork())
	}()
	if written != nil && truthy(dictGet(e.WriteState, "written")) && rs != nil {
		e.EditorOut.Set("records", e.WrittenCapture(rs, before))
		return written
	}
	why := startOr(dictGet(e.WriteState, "fail"), "неизвестно")
	startAppend(e.EditorOut, "notes", "форма не записана ("+canon.PyStr(why)+") – структура снимком строк")
	e.EditorOut.Set("records", e.EditorCapture(st, parts))
	return st
}

// EditorRef – editor_ref: Запись набора, которую показывает строка структуры (колонка-ссылка), | None – строка новая
// (или корень).
// nil – None.
func (e *Engine) EditorRef(row base.Value, parts *base.EditorParts, st *base.State) *base.Ref {
	if r, ok := e.Member(row, parts.Ref, parts.Ref, st).(*base.Ref); ok && r.Kind != "empty" {
		return r
	}
	return nil
}

// startUIDs – {r.uid for r in rows}.
func startUIDs(rows []*base.Coll) map[int64]bool {
	out := map[int64]bool{}
	for _, r := range rows {
		out[r.UID] = true
	}
	return out
}

// startTreeID – self.tree_id(row, st) if row is not None else None.
func (e *Engine) startTreeID(row *base.Coll, st *base.State) base.Value {
	if row == nil {
		return nil
	}
	return e.TreeId(row, st)
}

// EditorPick – editor_pick: Аналитик выделяет строку структуры target (nil – ничего не выделено) и дважды щёлкает
// строку палитры prow; формы, которые при этом открыл редактор, закрываются кнопкой по умолчанию (editor_forms). →
// (путь, строки структуры, которых до этого не было, – в прямом обходе).
func (e *Engine) EditorPick(st *base.State, parts *base.EditorParts, target, prow *base.Coll) (*base.State,
	[]*base.Coll) {
	tree, _ := st.Mod.Get(parts.Tree)
	rows0, _ := e.TreeRows(startColl(tree), st, true)
	before := startUIDs(rows0)
	// текущая строка таблицы структуры: дерево на экране построено кодом в том же порядке, что и данные, –
	// идентификаторы совпадают (tree_ids)
	st.Put(st.Items, parts.View, startWith(startProps(st, parts.View), "p:текущаястрока", e.startTreeID(target, st)))
	e.HasCancel = false
	st, _ = e.RunItemEvent(parts.PalItem, "Selection",
		[]base.Value{&base.Item{Key: parts.PalItem}, e.TreeId(prow, st), base.U, true}, st)
	st = e.EditorForms(st, nil)
	tree, _ = st.Mod.Get(parts.Tree)
	var rows []*base.Coll
	if tc := startColl(tree); tc != nil && base.InTree(tc, st) == tc {
		rows, _ = e.TreeRows(tc, st, true)
	}
	var out []*base.Coll
	for _, r := range rows {
		if !before[r.UID] {
			out = append(out, r)
		}
	}
	return st, out
}

// EditorForms – editor_forms: Формы, которые открыл код (ОткрытьФорму) во время действия: вложенный прогон
// (sample["open_form"]: имя, параметры, что делает в форме аналитик – plan, нет – кнопка по умолчанию →
// Закрыть(Результат); временное хранилище сеанса – копией туда, записанное там – обратно), затем обработчик
// оповещения о закрытии – как у платформы, после обработчика, который форму открыл. self.item_got – ответ последней
// вложенной формы (снимок формы для карточки). Работа вложенного прогона – не в бюджет этого.
func (e *Engine) EditorForms(st *base.State, plan *Dict) *base.State {
	var fn StartOpenForm
	switch f := dictGet(e.Sample, "open_form").(type) {
	case StartOpenForm:
		fn = f
	case func(string, base.Value, *Dict, *py.Dict[string, base.Value]) *Dict:
		fn = f
	}
	rt := e.Rt()
	n := 0
	e.startItemGot = nil
	for len(e.PendingForms) > 0 && n < 8 {
		pf := e.PendingForms[0]
		e.PendingForms = e.PendingForms[1:]
		n++
		var got *Dict
		if fn != nil {
			tok, opt, w0 := rt.Tok, rt.Optimistic, e.Work()
			err := func() base.PyErr {
				defer func() {
					rt.Tok, rt.Optimistic = tok, opt
					e.Steps -= max(0, e.Work()-w0)
				}()
				return base.CatchAny(func() { got = fn(pf.Name, pf.Params, plan, e.TempPlain(st)) })
			}()
			if err != nil {
				e.Note("форма " + pf.Name + " не открыта: " + err.PyType() + ": " + err.Error())
			}
		}
		e.startItemGot = got
		if tmp, ok := dictGet(got, "temp_out").(*Dict); ok {
			for addr, x := range tmp.All() {
				e.TempStorage("put", []base.Value{rt.PlainIn(x), addr}, st)
			}
		}
		closed := dictGet(got, "closed")
		if !truthy(closed) {
			if plan == nil {
				e.Note("форма " + pf.Name + " не закрыта кнопкой по умолчанию – оповещения нет")
			}
			continue
		}
		var proc, mod base.Value
		if c, ok := pf.Notify.(*base.Coll); ok && c.Kind == "p:notify" {
			proc = base.Prop(c, "имяпроцедуры", nil, st)
		}
		ps, isStr := proc.(string)
		if isStr {
			mod = base.Prop(pf.Notify, "модуль", nil, st)
		}
		if sp, ok := mod.(*base.Sp); isStr && e.startHas(ps) && ok && sp.Kind == "form" {
			e.HasCancel = false
			var c0 base.Value
			switch t := closed.(type) {
			case base.Tuple:
				c0 = t[0]
			case []any:
				c0 = t[0]
			}
			st = e.startHandler(py.Lower(ps), []base.Value{rt.PlainIn(c0),
				base.Prop(pf.Notify, "дополнительныепараметры", nil, st)}, st)
		}
	}
	e.PendingForms = []PendingForm{}
	return st
}

// startTmpStruct – строка структуры с колонкой-адресом временного хранилища: данные, которые положила форма
// (структура), – они; иначе – сама строка (fields_of, row_struct). → (источник, из хранилища ли).
func (e *Engine) startTmpStruct(row *base.Coll, st *base.State) (*base.Coll, bool) {
	for k, x := range startPropItems(st.R(row)).All() {
		s, ok := x.V.(string)
		if strings.HasPrefix(k, "\x00") || !ok || !strings.HasPrefix(s, base.TmpPrefix) {
			continue
		}
		if got, ok := e.TempStorage("get", []base.Value{s}, st).(*base.Coll); ok &&
			(got.Kind == "struct" || got.Kind == "fstruct") {
			return got, true
		}
	}
	return row, false
}

// startColsOf – [(_prop(c, "имя", "", st) or "").lower() for c in st.r(_prop(vt, "колонки", st=st)).d].
func startColsOf(vt *base.Coll, st *base.State) []string {
	var out []string
	cols, ok := base.Prop(vt, "колонки", base.U, st).(*base.Coll)
	if !ok {
		py.Throw("AttributeError", "'_Unknown' object has no attribute 'uid'")
	}
	for _, c := range startListItems(st.R(cols)) {
		out = append(out, startLowerOf(base.Prop(c, "имя", "", st)))
	}
	return out
}

// EditorCapture – editor_capture: Снимок новых строк структуры – записи набора в формате снимка записей по требованию
// (demand_snapshot): поля и табличные части – из данных, которые редактор положил во временное хранилище
// (колонка-адрес; так их пишет запись формы), иначе – колонки строки; только то, что есть в метаданных набора.
// Наименование записи 1С вычисляет при записи (ПередЗаписью объекта) – здесь его нет: представление записи –
// наименование для печати. → [{"parent": имя ссылки записи-родителя | None (верхний уровень), "rec": снимок}].
func (e *Engine) EditorCapture(st *base.State, parts *base.EditorParts) []any {
	plan, _ := dictGet(e.Sample, "editor").(*Dict)
	set, _ := dictGet(plan, "set").(string)
	m := e.startMetaOf(set)
	attrs, tss := map[string]bool{}, map[string]bool{}
	if m != nil {
		for _, n := range m.Attrs.Keys() {
			attrs[py.Lower(n)] = true
		}
		for _, n := range m.TS.Keys() {
			tss[py.Lower(n)] = true
		}
	}
	form := base.Get(base.RuKinds, e.Meta.Kind, e.Meta.Kind) + "." + startNameText(e.Meta.Name)
	fieldsOf := func(row *base.Coll) (*Dict, *Dict) {
		src, _ := e.startTmpStruct(row, st)
		dem, ts := NewDict(), NewDict()
		for k, x := range startPropItems(st.R(src)).All() {
			if strings.HasPrefix(k, "\x00") || x.Implicit {
				continue
			}
			// Неопределено при записи платформа приводит к типу реквизита (пустое значение, пустое хранилище) – так у
			// записи и остаётся: поле как у новой
			c, isColl := x.V.(*base.Coll)
			if attrs[k] && !isColl && x.V != base.U && x.V != nil {
				dem.Set(k, x.V)
			} else if tss[k] && isColl && c.Kind == "p:vt" {
				rows, unsure := e.Iterate(c, st)
				cols := startColsOf(c, st)
				if !unsure && len(rows) > 0 {
					l := []any{}
					for _, r := range rows {
						d := NewDict()
						for _, cn := range cols {
							if cn != "" {
								d.Set(cn, e.Member(r, cn, cn, st))
							}
						}
						l = append(l, d)
					}
					ts.Set(k, l)
				}
			}
		}
		return dem, ts
	}
	var walk func(coll *base.Coll, under *base.Ref) []any
	walk = func(coll *base.Coll, under *base.Ref) []any {
		out := []any{}
		for _, rv := range startListItems(st.R(base.VtRows(coll, st))) {
			r := rv.(*base.Coll)
			if ref := e.EditorRef(r, parts, st); ref != nil {
				out = append(out, walk(e.TreeKids(r, st), ref)...)
				continue
			}
			dem, ts := fieldsOf(r)
			var pres base.Value
			for k, v := range dem.All() {
				if s, ok := v.(string); ok && strings.HasPrefix(k, "наименование") && s != "" {
					pres = s
					break
				}
			}
			uPres := ""
			if under != nil {
				uPres, _ = under.Pres.(string)
			}
			rec := NewDict("dem", dem, "pres", pres,
				"why", []any{NewDict("code", form, "need", e.DemandNeed(dem, pres), "under", uPres)})
			if ts.Len() > 0 {
				rec.Set("dem_ts", ts)
			}
			if kids := walk(e.TreeKids(r, st), nil); len(kids) > 0 {
				l := make([]any, len(kids))
				for i, k := range kids {
					l[i] = dictGet(k.(*Dict), "rec")
				}
				rec.Set("kids", l)
			}
			var parent any
			if under != nil {
				parent = under.Name
			}
			out = append(out, NewDict("parent", parent, "rec", rec))
		}
		return out
	}
	tree, _ := st.Mod.Get(parts.Tree)
	tc := startColl(tree)
	top := startListItems(st.R(base.VtRows(tc, st)))
	if len(top) == 1 && e.EditorRef(top[0], parts, st) == nil {
		return walk(e.TreeKids(top[0].(*base.Coll), st), nil) // корень структуры – не запись
	}
	return walk(tc, nil)
}

// ---------- сеанс редактора набора: форма владельца открыта аналитиком (пример мастера, sample["session"]) ----------

// SessionOpen – session_open: Форма владельца – редактор набора (editor_parts) открыта для записанного набора: дальше
// её ведёт мастер – sample["session"]["hook"](движок, путь, части формы) исполняет действия аналитика по одному
// (session_act), снимает вид (session_view) и набор (session_records), пока форму не закроют. → путь.
func (e *Engine) SessionOpen(st *base.State) *base.State {
	plan, _ := dictGet(e.Sample, "session").(*Dict)
	set, _ := dictGet(plan, "set").(string)
	parts := e.EditorParts(set)
	if parts == nil {
		e.Note("форма не редактор набора")
		return st
	}
	var hook StartSessionHook
	switch f := dictGet(plan, "hook").(type) {
	case StartSessionHook:
		hook = f
	case func(*Engine, *base.State, *base.EditorParts) *base.State:
		hook = f
	default:
		py.Throw("TypeError", "'"+startTypeName(f)+"' object is not callable")
	}
	if got := hook(e, st, parts); got != nil {
		return got
	}
	return st
}

// startStart – строки, с которых начинается структура: корень – строка без записи над всеми – не запись.
func (e *Engine) startStart(tree *base.Coll, parts *base.EditorParts, st *base.State) *base.Coll {
	top := startListItems(st.R(base.VtRows(tree, st)))
	if len(top) == 1 && e.EditorRef(top[0], parts, st) == nil {
		return e.TreeKids(top[0].(*base.Coll), st)
	}
	return tree
}

// SessionRows – session_rows: Строки структуры (дерево данных parts["tree"]) по порядку с путём записи «1.2.1»; корень
// – строка без записи над всеми – не запись. → [(путь, строка)].
func (e *Engine) SessionRows(st *base.State, parts *base.EditorParts) []SessionRow {
	tree, _ := st.Mod.Get(parts.Tree)
	tc := startColl(tree)
	if tc == nil || base.InTree(tc, st) != tc {
		return []SessionRow{}
	}
	out := []SessionRow{}
	var walk func(coll *base.Coll, prefix string)
	walk = func(coll *base.Coll, prefix string) {
		for i, r := range startListItems(st.R(base.VtRows(coll, st))) {
			p := prefix + strconv.Itoa(i+1)
			out = append(out, SessionRow{Path: p, Row: r})
			walk(e.TreeKids(r.(*base.Coll), st), p+".")
		}
	}
	walk(e.startStart(tc, parts, st), "")
	return out
}

// SessionSet – session_set: Набор записей, который правит форма (rec_sets по «Вид.Объект»).
func (e *Engine) SessionSet() *Dict {
	plan, _ := dictGet(e.Sample, "session").(*Dict)
	obj, _ := dictGet(plan, "set").(string)
	for _, x := range e.RecSets.Values() {
		if s, _ := dictGet(x, "obj").(string); py.Lower(s) == py.Lower(obj) {
			return x
		}
	}
	return nil
}

// SessionRecords – session_records: Набор, как его держит форма сейчас, – в формате ответа records: по порядку строк
// структуры: запись, которая уже есть (колонка-ссылка), – её данные из набора, поверх – что форма положила для неё во
// временное хранилище (её правили по «Изменить»); новая строка – из хранилища или колонок строки (row_struct).
func (e *Engine) SessionRecords(st *base.State, parts *base.EditorParts) []any {
	rs := e.SessionSet()
	if rs == nil {
		return []any{}
	}
	plan, _ := dictGet(e.Sample, "session").(*Dict)
	set, _ := dictGet(plan, "set").(string)
	m := e.startMetaOf(set)
	attrs, tss := map[string]bool{}, map[string]map[string]bool{}
	if m != nil {
		for _, n := range m.Attrs.Keys() {
			attrs[py.Lower(n)] = true
		}
		for n, x := range m.TS.All() {
			cols := map[string]bool{}
			for _, c := range x.Cols.Keys() {
				cols[py.Lower(c)] = true
			}
			tss[py.Lower(n)] = cols
		}
	}
	var one func(row *base.Coll) *Dict
	one = func(row *base.Coll) *Dict {
		ref := e.EditorRef(row, parts, st)
		if ref != nil && !e.RecInfo.Has(Key2{ref.Type, ref.Name}) {
			ref = nil
		}
		dem, ts, stored := e.RowStruct(row, st, attrs, tss)
		if ref != nil && !stored {
			dem, ts = NewDict(), NewDict()
		}
		rec := e.RecordAnswer(ref, rs, nil, dem, ts)
		kids := []any{}
		for _, k := range startListItems(st.R(base.VtRows(e.TreeKids(row, st), st))) {
			kids = append(kids, one(k.(*base.Coll)))
		}
		out := rec.Copy()
		if len(kids) > 0 {
			out.Set("kids", kids)
		}
		return out
	}
	tree, _ := st.Mod.Get(parts.Tree)
	start := e.startStart(startColl(tree), parts, st)
	out := []any{}
	for _, r := range startListItems(st.R(base.VtRows(start, st))) {
		out = append(out, one(r.(*base.Coll)))
	}
	return out
}

// RowStruct – row_struct: Данные строки структуры для записи: из временного хранилища (колонка-адрес – так их кладёт
// форма), иначе – колонки строки; только реквизиты (attrs) и табличные части с их колонками (tss: {ТЧ: колонки})
// объекта набора. → (поля, строки табличных частей, из хранилища ли).
func (e *Engine) RowStruct(row *base.Coll, st *base.State, attrs map[string]bool,
	tss map[string]map[string]bool) (*Dict, *Dict, bool) {
	src, stored := e.startTmpStruct(row, st)
	dem, ts := NewDict(), NewDict()
	for k, x := range startPropItems(st.R(src)).All() {
		if strings.HasPrefix(k, "\x00") || x.Implicit {
			continue
		}
		c, isColl := x.V.(*base.Coll)
		cols, isTS := tss[k]
		if attrs[k] && !isColl && x.V != base.U && x.V != nil {
			dem.Set(k, x.V)
		} else if isTS && isColl && c.Kind == "p:vt" {
			rows, unsure := e.Iterate(c, st)
			names := startColsOf(c, st)
			if !unsure {
				l := []any{}
				for _, r := range rows {
					d := NewDict()
					for _, cn := range names {
						if cn != "" && cols[cn] {
							d.Set(cn, e.Member(r, cn, cn, st))
						}
					}
					l = append(l, d)
				}
				ts.Set(k, l)
			}
		}
	}
	return dem, ts, stored
}

// SessionSelect – session_select: Аналитик выделяет строку структуры: текущая и выделенные строки таблицы на экране
// (идентификатор строки данных – тот же, деревья построены в одном порядке, tree_ids).
func (e *Engine) SessionSelect(st *base.State, parts *base.EditorParts, row base.Value) {
	var rid base.Value
	if row != nil {
		rid = e.TreeId(row.(*base.Coll), st)
	}
	var sel []base.Value
	if rid != nil {
		sel = []base.Value{rid}
	}
	st.Put(st.Items, parts.View, startWith(startProps(st, parts.View), "p:текущаястрока", rid,
		"p:выделенныестроки", e.Rt().Arr("array", sel...)))
}

// SessionItem – session_item: Двойной щелчок по строке структуры (событие Выбор таблицы на экране – «Изменить»): форма,
// которую при этом открыл код (форма элемента), – вложенный прогон с тем, что в ней делает аналитик (plan: снимок,
// ввод, кнопка), затем оповещение о закрытии. → (путь, ответ вложенной формы | None – формы нет).
// ответ nil – None (формы нет).
func (e *Engine) SessionItem(st *base.State, parts *base.EditorParts, row base.Value, plan *Dict) (*base.State, *Dict) {
	hs, unk := e.ItemHandlers(parts.View, "Selection", st)
	e.SessionSelect(st, parts, row)
	if len(hs) == 0 || unk {
		return st, nil
	}
	e.HasCancel = false
	var rid base.Value
	if r, ok := row.(*base.Coll); ok {
		rid = e.TreeId(r, st)
	} else {
		rid = e.TreeId(nil, st)
	}
	st, _ = e.RunItemEvent(parts.View, "Selection", []base.Value{&base.Item{Key: parts.View}, rid, base.U, true}, st)
	st = e.EditorForms(st, plan)
	return st, e.startItemGot
}

// SessionCommand – session_command: Команда формы в командной панели таблицы на экране с этой картинкой
// («StdPicture.MoveUp») – действие команды | "" (None).
func (e *Engine) SessionCommand(parts *base.EditorParts, pic string) string {
	bar, hasBar := "", false
	for k, it := range e.Form.Items.All() {
		if it.Parent == parts.View && it.Tag == "AutoCommandBar" {
			bar, hasBar = k, true
			break
		}
	}
	under := func(k string) bool {
		for k != "" {
			if hasBar && k == bar {
				return true
			}
			it, ok := e.Form.Items.Get(k)
			if !ok {
				return false
			}
			k = it.Parent
		}
		return false
	}
	for k, it := range e.Form.Items.All() {
		if it.Tag != "Button" || !hasBar || bar == "" || !under(k) {
			continue
		}
		cmd := startXML(it, "CommandName")
		name := ""
		if strings.HasPrefix(cmd, "Form.Command.") {
			name = py.Lower(cmd[strings.LastIndex(cmd, ".")+1:])
		}
		if name == "" {
			continue
		}
		cp, hasPic := e.Form.CommandPics.Get(name)
		if pic == it.Pic || hasPic && pic == cp {
			if a, _ := e.Form.Commands.Get(name); a != "" {
				return a
			}
		}
	}
	return ""
}

// SessionAct – session_act: Действие аналитика в форме владельца (act["do"]): "edit" – «Изменить» на строке
// act["path"], ввод в поля формы элемента act["set"] [(поле, значение)] и кнопка по умолчанию (её действие –
// «Завершить редактирование»); "add" – выделена строка act["path"] (нет – ничего), двойной щелчок по строке палитры
// act["pal"] (идентификатор); "up" / "down" – команда с картинкой «вверх» / «вниз»; "delete" – удаление выделенной
// строки (Перед удалением, затем строка уходит из таблицы на экране). → (путь, сообщение | "" – сделано).
func (e *Engine) SessionAct(st *base.State, parts *base.EditorParts, act *Dict) (*base.State, string) {
	rows := map[string]base.Value{}
	for _, r := range e.SessionRows(st, parts) {
		rows[r.Path] = r.Row
	}
	row, has := rows[canon.PyStr(startOr(dictGet(act, "path"), ""))]
	do := dictGet(act, "do")
	switch do {
	case "edit", "up", "down", "delete":
		if !has || row == nil {
			return st, "Этой строки в структуре уже нет"
		}
	}
	switch do {
	case "edit":
		set := []any{}
		for _, x := range anyList(dictGet(act, "set")) {
			set = append(set, slices.Clone(anyList(x)))
		}
		st, got := e.SessionItem(st, parts, row, NewDict("set", set, "press_default", true))
		if got == nil {
			return st, "1С не открыла форму этой строки"
		}
		if truthy(dictGet(got, "closed")) {
			return st, ""
		}
		return st, "1С не приняла изменение"
	case "add":
		pal, _ := st.Mod.Get(parts.Palette)
		var prow base.Value
		if pc := startColl(pal); pc != nil {
			prow = e.TreeFindId(base.InTree(pc, st), dictGet(act, "pal"), st)
		}
		pr, ok := prow.(*base.Coll)
		if !ok {
			return st, "Такого элемента в списке нет"
		}
		st, added := e.EditorPick(st, parts, startColl(row), pr)
		if len(added) > 0 {
			return st, ""
		}
		return st, "Сюда 1С это не добавит"
	case "up", "down":
		pic := "StdPicture.MoveUp"
		if do == "down" {
			pic = "StdPicture.MoveDown"
		}
		action := e.SessionCommand(parts, pic)
		if action == "" || !e.startHas(action) {
			return st, "В этой форме строки не двигаются"
		}
		e.SessionSelect(st, parts, row)
		before := e.SessionOrder(st, parts)
		e.HasCancel = false
		st = e.startHandler(py.Lower(action), []base.Value{base.U}, st)
		if !slices.Equal(e.SessionOrder(st, parts), before) {
			return st, ""
		}
		return st, "1С эту строку не двигает"
	case "delete":
		hs, unk := e.ItemHandlers(parts.View, "BeforeDeleteRow", st)
		dispID := e.TreeId(row.(*base.Coll), st)
		e.SessionSelect(st, parts, row)
		var cancel base.Value = false
		if unk {
			cancel = base.U
		} else if len(hs) > 0 {
			e.HasCancel = false
			var out []base.Value
			st, out = e.RunItemEvent(parts.View, "BeforeDeleteRow", []base.Value{&base.Item{Key: parts.View}, false}, st)
			cancel = base.U
			if len(out) > 1 {
				cancel = out[1]
			}
		}
		if cancel != false {
			return st, "1С эту строку не удаляет"
		}
		view := e.startItem(parts.View)
		// платформа удаляет выделенную строку таблицы на экране; данные набора удалил обработчик
		vt, _ := st.Mod.Get(py.Lower(startXML(view, "DataPath")))
		var disp base.Value
		if vc := startColl(vt); vc != nil {
			disp = e.TreeFindId(base.InTree(vc, st), dispID, st)
		}
		if dc, ok := disp.(*base.Coll); ok {
			cv, ok := base.Bd(dc, st).P().Get1("\x00vt")
			if !ok {
				py.Throw("KeyError", py.ReprStr("\x00vt"))
			}
			lst := st.W(base.VtRows(cv.(*base.Coll), st))
			var keep []base.Value
			for _, x := range startListItems(lst) {
				if x != base.Value(dc) {
					keep = append(keep, x)
				}
			}
			lst.D = &base.List{V: keep}
		}
		return st, ""
	}
	return st, "неизвестное действие"
}

// SessionCan – session_can: Что аналитик может добавить в строку структуры path ("" – ничего не выделено): строки
// палитры, двойной щелчок по которым при этой выделенной строке форма принимает, – пробой на копии состояния:
// обработчик выбора палитры добавил строку структуры или открыл форму (свойства нового элемента – их выбирает
// аналитик); открытые формы не исполняются; проба не исполнилась – строка тоже в ответе (неизвестно – пусть решит сама
// форма). Состояние формы не меняется, поля исполнителя – меняются: звать в дочернем процессе (canvas._session_can). →
// идентификаторы строк палитры в прямом обходе.
func (e *Engine) SessionCan(st *base.State, parts *base.EditorParts, path string) []any {
	var target *base.Coll
	if path != "" {
		found := false
		for _, r := range e.SessionRows(st, parts) {
			if r.Path == path {
				target, found = startColl(r.Row), true
			}
		}
		if !found {
			return []any{}
		}
	}
	pal, _ := st.Mod.Get(parts.Palette)
	pc := startColl(pal)
	if pc == nil || base.InTree(pc, st) != pc {
		return []any{}
	}
	out := []any{}
	prows, _ := e.TreeRows(pc, st, true)
	for _, prow := range prows {
		try := st.Fork()
		e.PendingForms = []PendingForm{}
		took := false
		if err := base.CatchAny(func() {
			tree, _ := try.Mod.Get(parts.Tree)
			rows0, _ := e.TreeRows(startColl(tree), try, true)
			before := startUIDs(rows0)
			try.Put(try.Items, parts.View, startWith(startProps(try, parts.View), "p:текущаястрока",
				e.startTreeID(target, try)))
			e.HasCancel = false
			try, _ = e.RunItemEvent(parts.PalItem, "Selection",
				[]base.Value{&base.Item{Key: parts.PalItem}, e.TreeId(prow, try), base.U, true}, try)
			tree, _ = try.Mod.Get(parts.Tree)
			took = len(e.PendingForms) > 0
			if tc := startColl(tree); !took && tc != nil && base.InTree(tc, try) == tc {
				rows, _ := e.TreeRows(tc, try, true)
				took = slices.ContainsFunc(rows, func(r *base.Coll) bool { return !before[r.UID] })
			}
		}); err != nil {
			took = true // проба не исполнилась: неизвестно
		}
		if took {
			out = append(out, e.TreeId(prow, st))
		}
		e.PendingForms = []PendingForm{}
	}
	return out
}

// startPaths – {идентификатор строки: (путь записи, путь в исходном наборе)} (session_view → table_rows); ключ –
// base.KeyOf идентификатора.
type startPaths map[any][2]any

// SessionView – session_view: Что видит аналитик в форме владельца: заголовок формы; структура и палитра – заголовок
// ближайшей группы над таблицей, общая картинка строк (RowsPicture) и строки, как их показывает таблица (table_rows); у
// строки структуры – путь записи набора (строка данных с тем же идентификатором) и, у записи, которая уже есть, – её
// путь в наборе, с которым форму открыли ("src"); "current" – путь текущей строки структуры (её ставит и код формы:
// новая строка, сдвинутая).
func (e *Engine) SessionView(st *base.State, parts *base.EditorParts) *Dict {
	data := startPaths{}
	for _, r := range e.SessionRows(st, parts) {
		ref := e.EditorRef(r.Row, parts, st)
		var src any
		if ref != nil {
			if info, ok := e.RecInfo.Get(Key2{ref.Type, ref.Name}); ok && info.Len() > 0 {
				src = dictGet(info, "path")
			}
		}
		data[base.KeyOf(e.TreeId(r.Row.(*base.Coll), st))] = [2]any{r.Path, src}
	}
	groupTitle := func(key string) string {
		it0, _ := e.Form.Items.Get(key)
		k := ""
		if it0 != nil {
			k = it0.Parent
		}
		for k != "" {
			it := e.startItem(k)
			t, ok := dictGet(startProps(st, k), "заголовок").(string)
			if !ok || t == "" {
				t = it.Title
			}
			if (it.Tag == "UsualGroup" || it.Tag == "Page") && t != "" {
				return t
			}
			k = it.Parent
		}
		return ""
	}
	table := func(key, attr string, paths startPaths) *Dict {
		coll, _ := st.Mod.Get(attr)
		rows := []any{}
		if c := startColl(coll); c != nil && c.Kind == "p:vt" {
			rows = e.TableRows(key, c, st, paths)
		}
		return NewDict("title", groupTitle(key), "pic", e.startItem(key).RowsPic, "rows", rows)
	}
	vpath := py.Lower(startXML(e.startItem(parts.View), "DataPath"))
	title, _ := st.Mod.Get("заголовок")
	cur, hasCur := data[base.KeyOf(dictGet(startProps(st, parts.View), "p:текущаястрока"))]
	ts, ok := title.(string)
	if !ok {
		ts = ""
	}
	out := NewDict("title", ts, "struct", table(parts.View, vpath, data), "palette", table(parts.PalItem, parts.Palette,
		nil))
	if hasCur {
		out.Set("current", cur[0])
	}
	return out
}

// TableRows – table_rows: Строки таблицы формы key (дерево данных coll), как их показывает 1С: наименование – значение
// первой видимой колонки (поля в группах колонок – по порядку Form.xml, видимость – после кода), доп. информация –
// непустые значения остальных видимых колонок через запятую (булево – нет), картинка строки – индекс в общей картинке
// строк из колонки RowPictureDataPath; paths – {идентификатор строки: (путь записи, путь в исходном наборе)}.
func (e *Engine) TableRows(key string, coll *base.Coll, st *base.State, paths startPaths) []any {
	it := e.startItem(key)
	pp := startXML(it, "RowPictureDataPath")
	picCol := py.Lower(pp[strings.LastIndex(pp, ".")+1:])
	var cols []string
	var walk func(keys []string)
	walk = func(keys []string) {
		for _, k := range keys {
			x, ok := e.Form.Items.Get(k)
			if !ok {
				continue
			}
			vis, isBool := dictGet(startProps(st, k), "видимость").(bool)
			if !isBool {
				vis = x.Visible
			}
			if !vis {
				continue
			}
			if x.Tag == "ColumnGroup" {
				walk(x.Kids)
			} else if x.Tag == "InputField" || x.Tag == "LabelField" {
				dp := startXML(x, "DataPath")
				if dp = py.Lower(dp[strings.LastIndex(dp, ".")+1:]); dp != "" {
					cols = append(cols, dp)
				}
			}
		}
	}
	walk(it.Kids)
	var rows func(c *base.Coll) []any
	rows = func(c *base.Coll) []any {
		out := []any{}
		for _, rv := range startListItems(st.R(base.VtRows(c, st))) {
			r := rv.(*base.Coll)
			d := startPropItems(st.R(r))
			var texts []string
			for _, col := range cols {
				var v base.Value = base.U
				if x, ok := d.Get(col); ok {
					v = x.V
				}
				if _, b := v.(bool); b || v == nil {
					texts = append(texts, "")
				} else {
					texts = append(texts, e.TextOf(v, st))
				}
			}
			var pic base.Value
			if picCol != "" {
				if x, ok := d.Get(picCol); ok {
					pic = x.V
				}
			}
			rid := e.TreeId(r, st)
			title := ""
			if len(texts) > 0 {
				title = texts[0]
			}
			var info []string
			for _, x := range texts[min(1, len(texts)):] {
				if x != "" {
					info = append(info, x)
				}
			}
			node := NewDict("id", rid, "title", title, "info", strings.Join(info, ", "))
			if base.Num(pic) {
				node.Set("pic", py.ToInt(base.Plain(pic)))
			}
			if paths != nil {
				if p, ok := paths[base.KeyOf(rid)]; ok {
					node.Set("path", p[0])
					if truthy(p[1]) {
						node.Set("src", p[1])
					}
				}
			}
			if kids := rows(e.TreeKids(r, st)); len(kids) > 0 {
				node.Set("kids", kids)
			}
			out = append(out, node)
		}
		return out
	}
	return rows(coll)
}

// SessionOrder – session_order: Порядок записей набора в форме (имена ссылок записей по строкам структуры) – что
// сдвинулось.
func (e *Engine) SessionOrder(st *base.State, parts *base.EditorParts) []string {
	var out []string
	for _, r := range e.SessionRows(st, parts) {
		name := ""
		if ref := e.EditorRef(r.Row, parts, st); ref != nil {
			name = ref.Name
		}
		out = append(out, name)
	}
	return out
}

// ItemSession – item_session: Пример мастера: форма, которую открыл редактор набора (форма элемента по «Изменить»), –
// что в ней делает аналитик (sample["item"]): {"view" – снимок формы после открытия (item_view), "set": [(поле,
// значение)] – ввод в поля по одному (analyst_input), "press": кнопка – нажатие (press_button)}. → путь.
func (e *Engine) ItemSession(st *base.State) *base.State {
	plan, _ := dictGet(e.Sample, "item").(*Dict)
	if truthy(dictGet(plan, "view")) {
		e.startItemOut = e.ItemView(st)
	}
	for _, x := range anyList(dictGet(plan, "set")) {
		kv := startPair(x)
		st = e.AnalystInput(st, kv[0], base.Unwire(kv[1]))
	}
	if p := dictGet(plan, "press"); truthy(p) {
		st = e.PressButton(st, p)
	} else if truthy(dictGet(plan, "press_default")) {
		st = e.PressDefault(st)
	}
	return st
}

// AnalystInput – analyst_input: Аналитик вводит значение в поле name: значение – в данные по пути поля (реквизит формы
// – приведённое к его типу, как у платформы; «Объект.Реквизит» – в данные объекта), форма модифицирована, затем
// обработчик «При изменении» элемента (Элемент – само поле). Поля нет или путь не к реквизиту – ничего, заметка. → путь.
func (e *Engine) AnalystInput(st *base.State, name any, value base.Value) *base.State {
	it, _ := e.Form.Items.Get(py.Lower(canon.PyStr(name)))
	path := startXML(it, "DataPath")
	var bits []string
	if path != "" {
		for _, b := range strings.Split(path, ".") {
			bits = append(bits, py.Lower(b))
		}
	}
	if len(bits) == 2 && bits[0] == e.Form.Main && e.Form.MainKind == "object" {
		st.Put(st.Obj, base.Get(base.StdAlias, bits[1], bits[1]), value)
	} else if len(bits) == 1 && e.Form.Attrs.Has(bits[0]) {
		st.Put(st.Mod, bits[0], e.AttrCast(bits[0], value, st))
	} else {
		e.Note("поле " + canon.PyStr(name) + ": ввод не поставлен (путь к данным «" + path + "»)")
		return st
	}
	st.Put(st.Mod, "модифицированность", true)
	e.HasCancel = false
	st, _ = e.RunItemEvent(py.Lower(it.Name), "OnChange", []base.Value{&base.Item{Key: py.Lower(it.Name)}}, st)
	return st
}

// AttrCast – attr_cast: Значение, присвоенное реквизиту формы одного простого типа (число, строка, булево), –
// приведённое к нему, как у платформы (Булево в число – 1/0 у переключателя 0/1); составной и ссылочный тип – как есть.
func (e *Engine) AttrCast(key string, v base.Value, st *base.State) base.Value {
	var types []string
	if a, ok := e.Form.Attrs.Get(key); ok {
		types = a.Types
	}
	if td, ok := base.Td(types).(*base.TypeDesc); ok && len(td.Names) == 1 &&
		(td.Names[0] == "число" || td.Names[0] == "строка" || td.Names[0] == "булево") {
		if x := e.Adjust(td, v, st); x != base.U {
			return x
		}
	}
	return v
}

// PressButton – press_button: Аналитик нажимает кнопку формы name (имя кнопки или команды): действие её команды
// формы. → путь.
func (e *Engine) PressButton(st *base.State, name any) *base.State {
	low := py.Lower(canon.PyStr(name))
	it, _ := e.Form.Items.Get(low)
	cmd := startXML(it, "CommandName")
	if cmd != "" {
		cmd = py.Lower(cmd[strings.LastIndex(cmd, ".")+1:])
	} else {
		cmd = low
	}
	actions := e.CommandHandlers(cmd)
	if len(actions) == 0 {
		e.Note("кнопка " + canon.PyStr(name) + ": команда без действия – не нажата")
		return st
	}
	var arg base.Value = base.U
	if base.Ext {
		arg = e.extCommandArg(cmd) // (base.Ext) параметр «Команда» – команда формы с именем: ext_press_cmd.go
	}
	for _, action := range actions { // «перед» расширений, действие команды, «после»
		e.HasCancel = false
		st = e.startHandler(action, []base.Value{arg}, st)
	}
	return st
}

var startEnumRe = pyre.MustCompile(`(?:cfg:)?EnumRef\.(\w+)`, 0)

// ItemView – item_view: Снимок формы, как её видит аналитик (пример мастера: карточка записи в редакторе набора):
// заголовок формы и элементы по порядку Form.xml – группы с заголовком и подчинёнными, поля с подписью (заголовок
// элемента, иначе реквизита или реквизита объекта), значением (_wire и представлением) и списком выбора (Form.xml и
// добавленное кодом), надписи и гиперссылки, таблицы; видимость, доступность и «только просмотр» – после кода.
// Скрытое кодом или в Form.xml – не входит. Кнопки и картинки – нет.
func (e *Engine) ItemView(st *base.State) *Dict {
	metaAttrs := map[string]*meta.Attr{}
	for n, a := range e.Meta.Attrs.All() {
		metaAttrs[py.Lower(n)] = a
	}
	prop := func(key, p string, def bool) bool {
		if v, ok := dictGet(startProps(st, key), p).(bool); ok {
			return v
		}
		return def
	}
	splitLow := func(path string) []string {
		var bits []string
		if path != "" {
			for _, b := range strings.Split(path, ".") {
				bits = append(bits, py.Lower(b))
			}
		}
		return bits
	}
	valueOf := func(path string) base.Value {
		bits := splitLow(path)
		if len(bits) == 2 && bits[0] == e.Form.Main && e.Form.MainKind == "object" {
			if v, ok := st.Obj.Get(base.Get(base.StdAlias, bits[1], bits[1])); ok {
				return v
			}
			return base.U
		}
		if len(bits) == 1 {
			if v, ok := st.Mod.Get(bits[0]); ok {
				return v
			}
		}
		return base.U
	}
	label := func(key string, it *base.FormItem, path string) string {
		if t, ok := dictGet(startProps(st, key), "заголовок").(string); ok && t != "" {
			return t
		}
		if it.Title != "" {
			return it.Title
		}
		var bits []string
		if path != "" {
			bits = strings.Split(path, ".")
		}
		if len(bits) == 1 {
			if a, ok := e.Form.Attrs.Get(py.Lower(bits[0])); ok {
				if a.Title != "" {
					return a.Title
				}
				return source.Humanize(bits[0])
			}
		}
		if len(bits) == 2 && py.Lower(bits[0]) == e.Form.Main {
			if a := metaAttrs[py.Lower(bits[1])]; a != nil && a.Synonym != "" {
				return a.Synonym
			}
			return source.Humanize(bits[1])
		}
		return ""
	}
	typesOf := func(path string) []string {
		bits := splitLow(path)
		if len(bits) == 2 && bits[0] == e.Form.Main {
			if a := metaAttrs[bits[1]]; a != nil {
				return slices.Clone(a.Types)
			}
			return nil
		}
		if len(bits) == 1 {
			if a, ok := e.Form.Attrs.Get(bits[0]); ok {
				return slices.Clone(a.Types)
			}
		}
		return nil
	}
	choices := func(key string, it *base.FormItem) any {
		if pc, ok := dictGet(startProps(st, key), "p:списоквыбора").(*base.Coll); ok {
			out := []any{}
			for _, x := range startListItems(st.R(pc)) {
				val, pres := base.Prop(x, "значение", base.U, st), base.Prop(x, "представление", "", st)
				text, ok := pres.(string)
				if !ok || text == "" {
					text = e.TextOf(val, st)
				}
				out = append(out, []any{base.Wire(val), text})
			}
			return out
		}
		if it.HasChoices {
			out := []any{}
			for _, c := range it.Choices {
				p := c.Pres
				if p == "" {
					p = e.TextOf(c.V, st)
				}
				out = append(out, []any{base.Wire(c.V), p})
			}
			return out
		}
		// поле ввода перечисления без списка выбора – как в 1С: значения перечисления («Периодичность» измерения)
		if ts := typesOf(startXML(it, "DataPath")); it.Tag == "InputField" && len(ts) == 1 {
			if m := startEnumRe.FullMatch(ts[0]); m != nil {
				out := []any{}
				for _, x := range e.EnumList(m.Group(1)) {
					syn := x[1]
					if syn == "" {
						syn = source.Humanize(x[0])
					}
					out = append(out, []any{base.Wire(&base.Ref{Kind: "enum",
						Type: "перечислениессылка." + py.Lower(m.Group(1)), Name: py.Lower(x[0]), Pres: syn}), syn})
				}
				if len(out) > 0 {
					return out
				}
			}
		}
		return nil
	}
	skip := map[string]bool{"Button": true, "ButtonGroup": true, "CommandBar": true, "Popup": true,
		"PictureDecoration": true, "ContextMenu": true, "AutoCommandBar": true}
	var walk func(keys []string) []any
	walk = func(keys []string) []any {
		out := []any{}
		for _, key := range keys {
			it, ok := e.Form.Items.Get(key)
			if !ok || skip[it.Tag] {
				continue
			}
			if !prop(key, "видимость", it.Visible) {
				continue
			}
			path := startXML(it, "DataPath")
			b := NewDict("name", it.Name, "kind", it.Tag, "title", label(key, it, path))
			if prop(key, "толькопросмотр", it.ReadOnly) {
				b.Set("readonly", true)
			}
			if !prop(key, "доступность", it.Enabled) {
				b.Set("disabled", true)
			}
			switch {
			case it.Tag == "UsualGroup" || it.Tag == "Page" || it.Tag == "Pages" || it.Tag == "ColumnGroup":
				if kids := walk(it.Kids); len(kids) > 0 {
					g := startXML(it, "Group")
					b.Set("show_title", startXML(it, "ShowTitle") != "false")
					b.Set("horizontal", g == "Horizontal" || g == "AlwaysHorizontal")
					b.Set("items", kids)
					out = append(out, b)
				}
			case it.Tag == "LabelDecoration":
				b.Set("link", startXML(it, "Hyperlink") == "true" || it.Events.Has("Click"))
				out = append(out, b)
			case it.Tag == "Table":
				var n any
				if c, ok := valueOf(path).(*base.Coll); ok && c.Kind == "p:vt" {
					n = int64(len(startListItems(st.R(base.VtRows(c, st)))))
				}
				b.Set("rows", n)
				out = append(out, b)
			case path != "":
				v := valueOf(path)
				ch := choices(key, it)
				b.Set("path", path)
				b.Set("value", base.Wire(v))
				b.Set("text", e.TextOf(v, st))
				b.Set("title_loc", startXML(it, "TitleLocation"))
				if ch != nil {
					b.Set("choices", ch)
				}
				if it.Tag == "InputField" || it.Tag == "CheckBoxField" || it.Tag == "RadioButtonField" {
					b.Set("input", true)
				}
				out = append(out, b)
			}
		}
		return out
	}
	title, _ := dictGetV(st.Mod, "заголовок").(string)
	return NewDict("title", title, "items", walk(e.Form.Roots))
}

// TextOf – text_of: Значение словами, как его показывает поле формы: число и дата – формат по умолчанию (Формат),
// остальное – Строка() (пустая ссылка – пусто, перечисление – синоним); неизвестное – пусто.
func (e *Engine) TextOf(v base.Value, st *base.State) string {
	if v == base.U || v == base.Missing {
		return ""
	}
	switch x := v.(type) {
	case *base.Coll, *base.Sp, *base.Item:
		return ""
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return ""
		}
	}
	_, isDate := v.(*base.Date)
	if base.Num(v) || isDate {
		var t string
		if err := base.CatchAny(func() { t = mxl.ValueText(e.MxlValue(v, st), "") }); err != nil {
			return "" // без формата – пусто
		}
		return t
	}
	t, _ := e.ToStr(v, st).(string)
	return t
}

// DemandNeed – demand_need: Что за запись (для почему): первое значение-перечисление (вид) и представление словами.
func (e *Engine) DemandNeed(dem *Dict, pres base.Value) string {
	var bits []string
	for _, v := range dem.Values() {
		if r, ok := v.(*base.Ref); ok && r.Kind == "enum" {
			bits = append(bits, e.DemandTitle(v))
		}
	}
	bits = bits[:min(1, len(bits))]
	if s, ok := pres.(string); ok && s != "" && !slices.Contains(bits, s) {
		bits = append(bits, s)
	}
	return strings.Join(bits, ", ")
}

// WriteRecord – write_record: Пример мастера: запись, созданная в своей форме (rec_form), записывается, как её
// записывает аналитик. Сначала он выбирает то, что предлагает форма: значение поля не из его списка выбора – первое
// значение списка, затем ПриИзменении поля. Потом запись из формы в порядке платформы (write_object). Отказ или
// незаполненный обязательный реквизит – запись не записана (self.write_state["fail"]). → путь после записи.
func (e *Engine) WriteRecord(st *base.State) *base.State {
	rec, _ := dictGet(e.Sample, "record").(*Dict)
	fixed := NewSet[string]()
	for _, x := range anyList(dictGet(rec, "\x00fix")) {
		if s, ok := x.(string); ok {
			fixed.Add(s)
		}
	}
	st = e.PickChoices(st, rec, fixed)
	return e.WriteObject(st, false, nil, "")
}

// WriteParams – write_params: ПараметрыЗаписи формы: переданные кодом (Записать(ПараметрыЗаписи)) – как есть; у
// документа – РежимЗаписи «Запись», как у кнопки «Записать» (у документа платформа всегда передаёт режим), у «Провести»
// (mode="post") – «Проведение» и РежимПроведения (post_mode), у отмены проведения (mode="unpost") – «ОтменаПроведения»;
// у других объектов – пустая структура.
// given nil – None; mode "" – None; st nil – None.
func (e *Engine) WriteParams(given base.Value, mode string, st *base.State) (out base.Value) {
	if c, ok := given.(*base.Coll); ok {
		return c
	}
	if base.Ext && e.extWrite != nil { // (base.Ext) и свойства из данных сценария – ext_write_params.go
		defer func() { out = e.extWriteParams(out) }()
	}
	rt := e.Rt()
	if e.Meta.Kind != "Document" {
		return rt.Empty("struct")
	}
	if mode == "post" {
		pm := e.PostMode(st)
		return rt.NewColl("struct", base.PropsOf(
			"режимзаписи", base.E("РежимЗаписи", &base.SysVal{Enum: "режимзаписидокумента", Name: "проведение"}),
			"режимпроведения", base.E("РежимПроведения", pm)), 0, false)
	}
	if mode == "unpost" {
		return rt.NewColl("struct", base.PropsOf(
			"режимзаписи", base.E("РежимЗаписи", &base.SysVal{Enum: "режимзаписидокумента", Name: "отменапроведения"})), 0,
			false)
	}
	return rt.NewColl("struct", base.PropsOf(
		"режимзаписи", base.E("РежимЗаписи", &base.SysVal{Enum: "режимзаписидокумента", Name: "запись"})), 0, false)
}

// TopLevel – top_level: fn() – как действие платформы, а не часть вызова, внутри которого его начал код (Записать()
// формы из обработчика ожидания, процедура оповещения из библиотеки): бюджеты вызовов – верхнего уровня, работа – не на
// счёт вызывающего (его бюджет сдвигается на потраченное). → результат fn().
// Результат fn() Python – через замыкание.
func (e *Engine) TopLevel(fn func()) {
	end, hard, base0, w0 := e.BudgetEnd, e.BudgetHard, e.BudgetBase, e.Work()
	e.BudgetEnd, e.BudgetHard, e.BudgetBase = OptInt{}, OptInt{}, OptInt{}
	defer func() {
		spent := e.Work() - w0
		e.BudgetEnd, e.BudgetHard = OptInt{}, OptInt{}
		if end.Ok {
			e.BudgetEnd = SomeInt(end.V + spent)
		}
		if hard.Ok {
			e.BudgetHard = SomeInt(hard.V + spent)
		}
		e.BudgetBase = base0
	}()
	fn()
}

// WriteFromCode – write_from_code: Записать() формы из кода во время записи сценария (обработчик ожидания, которым код
// формы отложил запись): запись в порядке платформы до конца, как у кнопки (top_level). → путь после записи.
func (e *Engine) WriteFromCode(st *base.State, params base.Value) *base.State {
	var out *base.State
	e.TopLevel(func() { out = e.WriteObject(st, true, params, "") })
	return out
}

// WriteObject – write_object: Запись объекта из формы в порядке платформы (write_record, Записать() формы из кода –
// form_method): ПередЗаписью формы, проверка заполнения, ПередЗаписьюНаСервере, ПередЗаписью модуля объекта; full – и
// дальше, как у платформы: ПриЗаписи модуля объекта, у проводимого (РежимЗаписи = Проведение) – ОбработкаПроведения,
// ПриЗаписиНаСервере формы (Отказ – не записан), ПослеЗаписиНаСервере, ПослеЗаписи (данные объекта уже не меняются, а
// код пишет другие: у формы владельца набора – его записи); mode="post" – «Провести» документа (write_params);
// self.write_state – записан ли и почему нет; отложил ли запись код формы (deferred – однократные обработчики
// ожидания, подключённые в ПередЗаписью формы с Отказом, write_scenario). → путь после записи.
// params nil – None; mode "" – None.
func (e *Engine) WriteObject(st *base.State, full bool, params base.Value, mode string) *base.State {
	if base.Ext {
		e.extInWrite++ // (base.Ext) Записать() обработчиков этой записи – без новой: ext_form_write.go
		defer func() { e.extInWrite-- }()
	}
	e.WriteState = NewDict("written", false, "fail", "")
	wparams := e.WriteParams(params, mode, st)
	if e.loading() {
		// запись обменом: объект пишет код с ОбменДанными.Загрузка = Истина – без формы и проверки заполнения;
		// обработчики объекта и подписки платформа зовёт (выйти по Загрузка – дело их кода)
		return e.WriteRest(e.WriteObj(st, e.Meta), wparams, full)
	}
	if e.IdleProcs == nil {
		e.IdleProcs = []string{}
	}
	if e.QuestionProcs == nil {
		e.QuestionProcs = []questionProc{}
	}
	n0, q0 := len(e.IdleProcs), len(e.QuestionProcs)
	st, cancel := e.FormEvent(st, "BeforeWrite", []base.Value{false, wparams})
	if cancel == true {
		var attached []string
		for _, x := range e.IdleProcs[n0:] {
			if e.Procs.Has(x) {
				attached = append(attached, x)
			}
		}
		questions := slices.Clone(e.QuestionProcs[q0:])
		if (len(attached) > 0 || len(questions) > 0) && e.Writing != "" && full {
			// код формы отложил запись: Отказ и однократный обработчик ожидания, который запишет сам, или вопрос
			// пользователю, процедура ответа на который запишет (ERP: «Перезаполнить расхождения?»)
			e.IdleProcs, e.QuestionProcs = e.IdleProcs[:n0], e.QuestionProcs[:q0]
			e.WriteState.Set("fail", "ПередЗаписью формы: Отказ")
			later := journalStrs(attached)
			names := make([]string, 0, len(attached)+len(questions))
			for _, x := range attached {
				p, _ := e.Procs.Get(x)
				names = append(names, "обработчик ожидания "+p.Name)
			}
			for _, q := range questions {
				later = append(later, q)
				names = append(names, "вопрос (ответ – "+e.ValueText(q.answer, nil)+")")
			}
			e.WriteState.Set("deferred", later)
			e.Note("ПередЗаписью формы отложила запись: Отказ и " + strings.Join(names, ", "))
			return st
		}
		return e.WriteFail(st, "ПередЗаписью формы: Отказ")
	}
	m := e.Meta
	if e.Code != nil {
		// объект пишет код: проверку заполнения платформа при записи из кода не делает, и при проведении тоже – только
		// явный ПроверитьЗаполнение() (code_scenario, op "check")
		return e.WriteRest(e.WriteObj(st, m), wparams, full)
	}
	if mn, _ := startName(e.WriteMode(st, wparams)); m.Kind == "Document" && m.Posting && mn != "проведение" {
		// проводимый документ платформа проверяет на заполнение при проведении; «Записать» (РежимЗаписи = Запись) и
		// отмена проведения – без проверки (новый пустой «Заказ поставщику» в 1С записывается)
		if e.Trace != nil {
			// журналу – что 1С проверит при проведении: исключения из проверки делает и код библиотеки («Адрес
			// доставки» снимает процедура доставки, когда доставка 2.0 не используется)
			e.WriteState.Set("posting", journalOrNil(e.PostingCheck(st, m)))
		}
		return e.WriteRest(e.WriteObj(st, m), wparams, full)
	}
	st = e.WriteCheck(st, m)
	if truthy(dictGet(e.WriteState, "fail")) {
		return st
	}
	return e.WriteRest(st, wparams, full)
}

// ObjectEvent – object_event: Обработчик события модуля объекта (Отказ – первый параметр) на этом пути, затем – с
// фактами конфигурации (facts["subscriptions"], вне примера) – подписки на это событие → (путь, Отказ).
func (e *Engine) ObjectEvent(st *base.State, keys []string, vals []base.Value) (*base.State, base.Value) {
	checkRaise := e.Exact || e.extCodePosting() && keys[0] == "передзаписью"
	ctx := e.Module("object", e.Meta.Kind, startModName(e.Meta.Name))
	key := ""
	for _, k := range keys {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	cancel := vals[0]
	n0 := 0
	if e.Trace != nil {
		n0 = len(e.Trace.Events)
	}
	if key != "" {
		fr := &base.Vars{}
		fr.Set("\x00отказ", vals[0])
		st.Push(fr)
		func() {
			stg, end := e.Stage(startStage(keys[0]), "объект")
			defer end()
			refused := false
			if e.Exact && startRefuseCut[keys[0]] {
				refused = e.cutRefused(ctx, key, st, vals)
			} else {
				e.Foreign(ctx, key, startCancelArgs(len(vals)), st, append([]base.Value{}, vals...), 0)
			}
			cancel = startFrameCancel(st)
			if refused {
				cancel = e.Rt().Jv(true, cancel) // путь с отказом оборван: отказ – «при некоторых данных»
			}
			if stg != nil && cancel != false {
				stg.Set("outcome", NewDict("Отказ", e.Trace.Value(cancel)))
			}
		}()
		st.Pop()
		if checkRaise && e.raised(n0) {
			cancel = true
		}
	}
	if !truthy(e.Sample) && truthy(dictGet(e.Facts, "subscriptions")) && cancel != true {
		st, cancel = e.subscriptionsEvent(st, keys, append([]base.Value{cancel}, vals[1:]...), true)
		if checkRaise && e.raised(n0) {
			cancel = true
		}
	}
	return st, cancel
}

// MovementsTouched – movements_touched: Код тронул Движения объекта (или платформа проводит документ): их ядро не ведёт
// – записи регистров движений объекта неизвестны (у документа – RegisterRecords метаданных), по ссылке созданного в
// прогоне объекта – тоже (q_unwritten); остальные регистры – как были. Модуль чужого объекта или регистры движений не
// известны – все.
// ctx nil – None.
func (e *Engine) MovementsTouched(ctx *base.ModuleCtx) {
	regs := e.Meta.RegisterRecords
	own := ctx == nil || ctx.Obj == "" ||
		ctx.Type == e.Meta.Kind && py.Lower(ctx.Obj) == py.Lower(startModName(e.Meta.Name))
	e.Eff++
	if regs == nil || !own {
		e.RegWrites.Set(Key2{"*", "*"}, nil)
		return
	}
	for _, r := range regs {
		kind, name, _ := strings.Cut(r, ".")
		if strings.HasSuffix(kind, "Register") && name != "" {
			e.RegWrites.Set(Key2{kind, py.Lower(name)}, nil)
		}
	}
}

// RunSample – run_sample: Исполнение в режиме примерных данных – с оптимистичным слиянием путей (_OPTIMISTIC); строгий
// пример (sample["strict"], сценарий 1Yes.Flow) – без него: данные базы – примера (допущения, их видно), остальное
// неизвестное – честно.
func (e *Engine) RunSample() *Dict {
	rt := e.Rt()
	rt.Optimistic = !truthy(dictGet(e.Sample, "strict"))
	defer func() { rt.Optimistic = false }()
	return e.Run()
}

// MakeNew – make_new: Новый объект, как его создаёт платформа не командой «Создать» (e.Make):
//   - copy – копированием: значения исходного объекта (values – заданные, как данные сценария; остальные реквизиты –
//     как у записанного: обязательные заполнены, какими – неизвестно, прочие неизвестны), затем
//     ПриКопировании(ОбъектКопирования) модуля объекта; ОбработкаЗаполнения при копировании платформа не вызывает.
//     ОбъектКопирования – сам новый объект; форма – с Параметры.ЗначениеКопирования;
//   - basis – вводом на основании: ОбработкаЗаполнения с ДанныеЗаполнения – ссылкой на объект type («Документ.Имя»),
//     у key – структурой {key: ссылка}; форма – с Параметры.Основание.
func (e *Engine) MakeNew(st *base.State) {
	m := e.Make
	if base.Ext && m.Has(ExtBasis) {
		// (base.Ext) ввод на основании в отчёте об изменениях: основание неизвестно (flows/ext_basis.go)
		e.FillNew(st, base.U)
		e.Params.Set("основание", base.U)
		return
	}
	if m.Has("basis") {
		b, _ := dictGet(m, "basis").(*Dict)
		typ, _ := dictGet(b, "type").(string)
		ref := e.SampleParam("ref:" + typ)
		data := ref
		if k := dictGet(b, "key"); truthy(k) {
			if !b.Has("type") {
				py.Throw("KeyError", "'type'")
			}
			data = e.SampleParam(NewDict(canon.PyStr(k), "ref:"+canon.PyStr(dictGet(b, "type"))))
		}
		e.FillNew(st, data)
		e.Params.Set("основание", ref)
		return
	}
	type kv struct {
		k string
		v any
	}
	given := py.NewDict[string, kv]()
	cp, _ := dictGet(m, "copy").(*Dict)
	vals, _ := dictGet(cp, "values").(*Dict)
	for k, v := range vals.All() {
		given.Set(py.Lower(k), kv{k, v})
	}
	for n, a := range e.Meta.Attrs.All() {
		if !given.Has(py.Lower(n)) {
			var v base.Value = base.U
			if a.Required {
				v = e.Scen(base.FilledValue(a.Types), "data:"+n)
			}
			st.Put(st.Obj, py.Lower(n), v)
		}
	}
	for _, x := range given.Values() {
		e.ApplyData(st, x.k, x.v)
	}
	own := dictGetV(st.Obj, "ссылка")
	ctx := e.Module("object", e.Meta.Kind, startModName(e.Meta.Name))
	key := ""
	for _, k := range []string{"прикопировании", "oncopy"} {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	if key != "" {
		saved := e.Journal
		if e.Trace != nil {
			e.Journal = JournalTraceOnly
		}
		func() {
			defer func() { e.Journal, e.Assigned, e.UserOver = saved, NewSet[Key2](), NewSet[Key2]() }()
			_, end := e.Stage("ПриКопировании", "объект")
			defer end()
			e.Foreign(ctx, key, make([]bsl.Expr, 1), st, []base.Value{&base.Sp{Kind: "obj"}}, 0)
		}()
	}
	if r, ok := own.(*base.Ref); ok {
		e.Params.Set("значениекопирования", &base.Ref{Kind: "filled", Type: r.Type})
	}
	e.MadeValues(st)
	var bits []string
	for _, x := range given.Values() {
		bits = append(bits, x.k+" = "+canon.PyStr(x.v))
	}
	text := strings.Join(bits, ", ")
	if text == "" {
		text = "обязательные заполнены"
	}
	if key != "" {
		text += ", ПриКопировании"
	}
	e.Note("копирование: значения исходного – " + text)
}

// MadeValues – made_values: Новый объект не «Создать» (make): значения реквизитов после заполнения или копирования –
// словами (result["made"]): журнал этапов присваивания ЗаполнитьЗначенияСвойств(ЭтотОбъект, ...) не пишет, а лента
// реквизита показывает, что стало в поле.
func (e *Engine) MadeValues(st *base.State) {
	out := NewDict()
	for k, v := range st.Obj.All() {
		switch v.(type) {
		case *base.Sp, *base.Coll:
			continue
		}
		if v != base.U {
			out.Set(e.AttrName(k), e.ValueText(v, nil))
		}
	}
	e.MadeOut = out
}

// FillNew – fill_new: Новый объект, как при создании командой: значения заполнения реквизитов из метаданных (initial),
// затем ОбработкаЗаполнения модуля объекта с ДанныеЗаполнения = Неопределено (вводом на основании – data: ссылка на
// основание или структура, MakeNew), с фактами конфигурации – и подписки на неё (subscriptionsEvent). Что они
// поставили – в отчёт. Журнал этапов: значения заполнения – этап «Значения заполнения», события attr с how «значение
// заполнения».
func (e *Engine) FillNew(st *base.State, data base.Value) {
	rt := e.Rt()
	if e.Trace != nil {
		func() {
			_, end := e.Stage("Значения заполнения", "платформа")
			defer end()
			for n, a := range e.Meta.Attrs.All() {
				v, _ := st.Obj.Get(py.Lower(n))
				if a.Fill != nil && rt.Filled(v, st) == true {
					k := len(e.Trace.Events)
					e.Trace.Assign("объект", n, v)
					if len(e.Trace.Events) > k {
						e.Trace.Events[len(e.Trace.Events)-1].Data.Set("how", "значение заполнения")
					}
				}
			}
		}()
	}
	// что поставило заполнение, поле формы показывает, как 1С (новый объект открывается с этими значениями): значения
	// заполнения из метаданных, затем то, что поменяла ОбработкаЗаполнения
	e.FilledKeys = NewSet[string]()
	for n, a := range e.Meta.Attrs.All() {
		v, _ := st.Obj.Get(py.Lower(n))
		if a.Fill != nil && rt.Filled(v, st) == true {
			e.FilledKeys.Add(py.Lower(n))
		}
	}
	ctx := e.Module("object", e.Meta.Kind, startModName(e.Meta.Name))
	key := ""
	for _, k := range []string{"обработказаполнения", "fillingprocessing"} {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	subs := !truthy(e.Sample) && truthy(dictGet(e.Facts, "subscriptions"))
	if key == "" && !subs {
		return
	}
	var params []bsl.Param
	if key != "" { // без модуля объекта (ctx – None) – только подписки
		if p, ok := ctx.Procs.Get(key); ok {
			ast, err := p.AST()
			if err != nil {
				startThrow(err)
			}
			params = ast.Params
		}
	}
	// ДанныеЗаполнения: Неопределено, вводом на основании – data (MakeNew); Заполнить(Данные) из кода (code "fill":
	// "data") – неизвестны
	vals := []base.Value{data}
	if e.Code != nil && e.Code.Fill == "data" {
		vals = []base.Value{base.U}
	}
	if len(params) > 1 {
		for _, p := range params[1:] {
			if p.Key == "текстзаполнения" || p.Key == "fillingtext" {
				vals = append(vals, "")
			} else {
				vals = append(vals, true)
			}
		}
	}
	before := st.Obj.Dict.Copy()
	// с журналом этапов – решения и чтения заполнения в нём; журнал входов – с открытия формы
	saved := e.Journal
	if e.Trace != nil {
		e.Journal = JournalTraceOnly
	}
	func() {
		defer func() { e.Journal, e.Assigned, e.UserOver = saved, NewSet[Key2](), NewSet[Key2]() }()
		if key != "" {
			func() {
				_, end := e.Stage("ОбработкаЗаполнения", "объект")
				defer end()
				e.Foreign(ctx, key, make([]bsl.Expr, len(vals)), st, vals, 0)
			}()
		}
		if subs {
			// подписки ОбработкаЗаполнения(Источник, ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)
			e.subscriptionsEvent(st, []string{"обработказаполнения", "filling"}, []base.Value{nil, "", true}, false)
		}
	}()
	// по имени: порядок ключей после слияния путей зависит от хеширования строк
	var known, unknown []string
	for k, v := range st.Obj.All() {
		switch v.(type) {
		case *base.Sp, *base.Coll:
			continue
		}
		b, ok := before.Get(k)
		if !ok {
			b = base.U
		}
		if v != base.U && rt.Jv(v, b) == base.U {
			e.FilledKeys.Add(k)
			known = append(known, e.AttrName(k)+" = "+e.ValueText(v, nil))
		}
	}
	if e.Make != nil {
		e.MadeValues(st)
	}
	for k, v := range st.Obj.All() {
		if b, _ := before.Get(k); v == base.U && b != base.U {
			unknown = append(unknown, e.AttrName(k))
		}
	}
	slices.Sort(known)
	slices.Sort(unknown)
	if len(known) > 0 || len(unknown) > 0 {
		s := strings.Join(known[:min(12, len(known))], ", ")
		if s == "" {
			s = "–"
		}
		if len(unknown) > 0 {
			s += "; неизвестно: " + strings.Join(unknown[:min(12, len(unknown))], ", ")
			if len(unknown) > 12 {
				s += " и ещё " + strconv.Itoa(len(unknown)-12)
			}
		}
		e.Note("заполнение нового объекта (ОбработкаЗаполнения): " + s)
	}
}

// MarkWritten – mark_written: Записанный объект – новый после заполнения, который записали: ссылка, номер, дата, код,
// наименование и обязательные реквизиты заполнены (какими – неизвестно, если заполнение не дало значения).
func (e *Engine) MarkWritten(st *base.State) {
	rt, m := e.Rt(), e.Meta
	if own, ok := dictGetV(st.Obj, "ссылка").(*base.Ref); ok {
		r := &base.Ref{Kind: "filled", Type: own.Type}
		// (base.Ext) перепроведение документа базы (Movements.Own): запросы о нём – из данных прогона
		r.Born = e.MovOwnDoc
		if e.MovOwnDoc && e.extRows != nil && e.extRows.own != "" {
			r.Name = e.extRows.own // (base.Ext) ссылки на документ в данных базы – на него: ext_base_rows.go
		}
		st.Put(st.Obj, "ссылка", r)
		e.Params.Set("ключ", r)
	}
	kind := func(t string) string {
		if t == "Number" {
			return "num"
		}
		return "str"
	}
	var code, desc base.Value = "", ""
	if m.Code {
		code = &base.Some{Kind: kind(m.CodeType)}
	}
	if m.Description {
		desc = &base.Some{Kind: "str"}
	}
	for _, kv := range []struct {
		k string
		v base.Value
	}{{"номер", &base.Some{Kind: kind(m.NumberType)}}, {"дата", &base.Some{Kind: "Date"}}, {"код", code},
		{"наименование", desc}} {
		if v, ok := st.Obj.Get(kv.k); ok && rt.Filled(v, st) != true {
			st.Put(st.Obj, kv.k, kv.v)
		}
	}
	for n, a := range m.Attrs.All() {
		if a.Required && rt.Filled(dictGetV(st.Obj, py.Lower(n)), st) != true {
			st.Put(st.Obj, py.Lower(n), e.Scen(base.FilledValue(a.Types), "data:"+n))
		}
	}
	e.Written = true
}

// dictGetV – d.get(k) словаря пути (нет – None).
func dictGetV(d *base.Vars, k string) base.Value {
	v, _ := d.Get(k)
	return v
}

// ForgetRest – forget_rest: Записанный объект, данные которого сняты с его формы (эталон form-shot): реквизит объекта,
// которого на форме нет, хранит неизвестное значение, а не пустое значение нового объекта; заполненные неизвестным
// (обязательные) остаются заполненными. Стандартные реквизиты (Проведен, ПометкаУдаления, Родитель ...) – как у нового
// объекта: форма их обычно не показывает, а неизвестный Проведен решает сотни условий настроек полей, и они не
// укладываются в бюджет – поля остаются как в Form.xml.
func (e *Engine) ForgetRest(st *base.State) {
	n := 0
	for _, name := range e.Meta.Attrs.Keys() {
		k := py.Lower(name)
		v, ok := st.Obj.Get(k)
		if !ok || e.Given.Has(k) || v == base.U {
			continue
		}
		switch x := v.(type) {
		case *base.Sp, *base.Coll, *base.Some:
			continue
		case *base.Ref:
			if x.Kind == "filled" {
				continue
			}
		}
		st.Put(st.Obj, k, base.U)
		n++
	}
	if n > 0 {
		e.Note("записанный объект: реквизитов вне данных эталона – " + strconv.Itoa(n) + ", их значения неизвестны")
	}
}

// AttrName – attr_name.
func (e *Engine) AttrName(key string) string {
	rt := e.Rt()
	for _, n := range e.Meta.Attrs.Keys() {
		if rt.LowerKey(n) == key {
			return n
		}
	}
	if n := extStdName(key); base.Ext && n != "" { // (base.Ext) стандартный реквизит – как у платформы, ext_attr_names.go
		return n
	}
	return key
}

// Note – note.
func (e *Engine) Note(text string) {
	if !slices.Contains(e.Notes, text) {
		e.Notes = append(e.Notes, text)
		if e.Trace != nil {
			e.Trace.Note(text)
		}
	}
}

// Gap – gap: Прогон примера (лист): пробел платформы, из-за которого результат неизвестен, – вид (GAP_KINDS) и что
// именно (процедура, место запроса, функция, объект базы). У отчёта с кнопкой – только при формировании: лист строит
// оно. Сводка – одной строкой отчёта сборки (gaps_report → canvas).
func (e *Engine) Gap(kind, what string) {
	if !truthy(e.Sample) || truthy(dictGet(e.Sample, "press")) && !e.Pressing {
		return
	}
	if !slices.Contains(e.Gaps[kind], what) {
		e.Gaps[kind] = append(e.Gaps[kind], what)
	}
}

// GapsReport – gaps_report: Пробелы платформы прогона → [(вид, [что, ...])] в порядке GAP_KINDS.
func (e *Engine) GapsReport() []any {
	out := []any{}
	for _, k := range base.GapKinds {
		if l := e.Gaps[k]; len(l) > 0 {
			out = append(out, []any{k, journalStrs(l)})
		}
	}
	return out
}

// SessionRow – строка структуры формы владельца (session_rows): путь записи «1.2.1» и строка дерева.
type SessionRow struct {
	Path string
	Row  base.Value
}
