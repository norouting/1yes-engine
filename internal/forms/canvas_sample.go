// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/canvas.py
//
// Мастер: прогоны примера (режим примерных данных formcode) – при открытии, по параметрам, с нажатиями, формы записей
// и владельцев наборов, формы, открытые кодом; выученное прогонами (кеши процесса) и перевороты источников.
package forms

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// CanvasClock – time.time() / date.today() мастера (дата сеанса по умолчанию, перевороты дат, «took»): стенд
// подменяет постоянным временем.
var CanvasClock = time.Now

// today – formcode.Date(date.today() + "000000").
func today() *base.Date {
	return &base.Date{S: CanvasClock().Format("20060102") + "000000"}
}

// ---------- прогон примера ----------

// sampleOpts – необязательные аргументы _sample_run.
type sampleOpts struct {
	press      any  // нажать после открытия: nil, команда (строка) или план нажатий (словарь)
	noRecords  bool // records=False
	sources    D    // nil – None
	sets       any
	record     D // nil – None
	demand     any
	nested     D // nil или пустой – нет
	derivedSet []any
	whole      D
	trace      bool
	flow       bool
	write      rt.Mode
	minimal    bool
	changes    any
	movements  *rt.Movements
	strict     bool
	cells      bool
	pressFull  bool
	// report – основная схема отчёта: после открытия – «Сформировать» по базе примера (f["compose"],
	// rt/dcs_compose.go); nil – нет
	report rt.DcsSchema
	// parent – счётчик работы прогона, из кода которого открыта эта форма (запись в своей форме, форма владельца,
	// форма, открытая кодом): что скопировал вложенный прогон, идёт и в его работу – у Python счётчик скопированного
	// (_copied) один на процесс, а вложенный прогон исполняется внутри вызывающего
	parent *base.Rt
}

// sampleRun – _sample_run: код формы ещё раз – в режиме примерных данных (formcode): запросы дают примерные записи,
// макеты – из выгрузки; sources – пример мастера (чтения из базы помечаются источником), sets – записи объектов,
// заданные мастером; record – форма открыта для новой записи с этими значениями; demand – записи наборов по
// требованию кода; nested – вложенный прогон мастера; derived_set – записи кеша, уже лежащие в базе; whole – записи
// таблиц, которые код читает целиком. → состояние прогона.
func (c *cform) sampleRun(o sampleOpts) D {
	repo := c.repo
	enum := enumMemo(repo)
	session := c.sdate
	if session == nil {
		session = today()
	}
	tpl := func(kind string, owner base.Value, name string) base.Value {
		var text base.Value
		_ = base.CatchAny(func() {
			o, _ := owner.(string) // None – общий макет
			if x, ok := must2(repo.Template(kind, o, name)); ok {
				text = x
			}
		})
		return text
	}
	var lang any // safe(repo.language)(): сбой – None
	if name, code, err := repo.Language(); err == nil {
		lang = []any{name, code}
	}
	subsystem := func(names []string) *rt.Dict {
		info, err := repo.Subsystem(names)
		if err != nil || info == nil {
			return nil
		}
		var cmd any
		if info.Cmd != nil {
			cmd = *info.Cmd
		}
		kids := make([]any, len(info.Kids))
		for i, k := range info.Kids {
			kids[i] = k
		}
		return rt.NewDict("cmd", cmd, "kids", kids)
	}
	reuse := func(name string) bool {
		ok, err := repo.ModuleReuse(name)
		return err == nil && ok
	}
	sample := rt.NewDict("meta_of", dcs.MetaReader(repo), "template", tpl, "press", rtIn(o.press), "language", lang,
		"subsystem", subsystem, "reuse", reuse, "records", !o.noRecords)
	if o.minimal {
		sample.Set("minimal", true)
	}
	if o.strict {
		sample.Set("strict", true)
		sample.Set("assume", true)
		sample.Set("assumptions", rtIn(dcopy(orD(get(c.f, "assumptions")))))
	}
	if o.cells {
		sample.Set("cells", true)
	}
	if o.pressFull {
		sample.Set("press_full", true)
	}
	if o.report != nil {
		sample.Set("compose", true)
	}
	if !o.noRecords {
		sample.Set("const_types", safeTypes(repo))
	}
	if o.sources != nil {
		sample.Set("sources", rtIn(dcopy(o.sources)))
		sample.Set("sets", rtIn(dcopy(orDict(o.sets))))
		sample.Set("demand", rtIn(dcopy(orDict(o.demand))))
		sample.Set("predefined", predefinedOf(repo))
		sample.Set("defined_type", func(name string) string {
			x, ok, err := repo.DefinedType(name)
			if err != nil || !ok {
				return ""
			}
			return x
		})
		sample.Set("predef_tree", func(kind, name string) []*rt.Dict {
			out := []*rt.Dict{}
			if e := base.CatchAny(func() { out = predefTree(repo, kind, name) }); e != nil {
				return []*rt.Dict{}
			}
			return out
		})
		sample.Set("init_handlers", func() []*rt.Dict { return initHandlers(repo) })
		sample.Set("memo", newCanvasMemo(repo, c.f))
		// опции, значение которых задано (профиль, сценарий), и где хранятся все: в базе с историей опция вне
		// профиля – значение своей константы (Engine.fo_value)
		set := map[string]bool{}
		for _, k := range c.platform.FoValues.Keys() {
			set[py.Lower(k)] = true
		}
		foSet := make([]string, 0, len(set))
		for k := range set {
			foSet = append(foSet, k)
		}
		slices.Sort(foSet)
		sample.Set("fo_set", foSet)
		sample.Set("fo_store", func() *rt.Dict {
			out := rt.NewDict()
			if locs, err := repo.FunctionalOptionLocations(); err == nil {
				for k, v := range locs.All() {
					out.Set(k, v)
				}
			}
			return out
		})
		// Метаданные.Версия: БСП сверяет с ней параметры работы программы (FIRST_START)
		sample.Set("config_version", func() string {
			v, err := repo.ConfigVersion()
			if err != nil {
				return ""
			}
			return v
		})
		// РасширенияКонфигурации.Получить(): расширения базы примера (Engine.config_extensions); не прочитаны –
		// неизвестны (None)
		if xs, err := repo.Extensions(); err == nil {
			sample.Set("extensions", xs)
		} else {
			sample.Set("extensions", nil)
		}
		// регламентные задания истории базы (записи «РегламентноеЗадание.Имя»): метод задания
		sample.Set("job", func(name string) *rt.Dict {
			j, ok, err := repo.ScheduledJob(name)
			if err != nil || !ok {
				return nil
			}
			return rt.NewDict("name", j.Name, "title", j.Title, "method", j.Method)
		})
		sample.Set("whole", rtIn(dcopy(o.whole)))
		der := []any{}
		for _, k := range derivedOf(repo) {
			der = append(der, k)
		}
		sample.Set("derived", der)
		if len(o.derivedSet) > 0 {
			sample.Set("derived_set", rtIn(o.derivedSet))
		}
	}
	nested := o.nested != nil && o.nested.Len() > 0
	sources, sets := o.sources, o.sets
	sh := rt.NewShared()
	if o.parent != nil {
		defer func() { o.parent.Copied += sh.Rt.Copied }()
	}
	switch {
	case o.record != nil:
		sample.Set("record", rtIn(dcopy(o.record)))
		sample.Set("capture", true)
	case nested:
		for k, v := range o.nested.All() {
			sample.Set(k, v)
		}
	case o.sources != nil:
		sample.Set("record_form", func(t, n string, values *rt.Dict) *rt.Dict {
			return c.recordForm(t, n, values, sources, sets, sh.Rt)
		})
		sample.Set("edit_owner", func(t, n string, valuesFn func() *rt.Dict, plan *rt.Dict, obj string,
			current []any) *rt.Dict {
			return c.ownerEditor(t, n, valuesFn, plan, obj, current, sources, sets, sh.Rt)
		})
	}
	if nested && (truthy(get(o.nested, "editor")) || truthy(get(o.nested, "session"))) {
		sample.Set("open_form", rt.StartOpenForm(func(name string, params base.Value, plan *rt.Dict,
			temp *py.Dict[string, base.Value]) *rt.Dict {
			return c.openForm(name, params, sources, sets, plan, temp, sh.Rt)
		}))
	}
	return formcode.Run(formcode.Args{Modules: moduleTexts(c.modules), XML: c.xml, BaseXML: c.baseXMLArg(),
		Meta: c.meta, FoOn: c.platform.foOn, Data: rtDictIn(get(c.f, "data")), EnumValues: enum,
		Fix: formcode.Fixer(c.platform.Fix), Existing: truthy(get(c.f, "existing")), Loader: repoLoader(repo),
		Catalog: c.catalog, Rights: rtDictIn(get(c.f, "rights")), UnknownRest: c.ref != nil, Report: o.report,
		Session: sessionOf(repo, c.f), SessionDate: session, Sample: sample, Trace: o.trace,
		Flow: o.flow, Write: o.write, Changes: changesOf(o.changes), Movements: o.movements, Shared: sh})
}

// orDict – dict(x or {}): словарь (свой или исполнителя) или пустой.
func orDict(x any) D {
	if d, ok := x.(D); ok && d != nil {
		return d
	}
	if !truthy(x) {
		return newD()
	}
	py.Throw("TypeError", "cannot convert '"+typeName(x)+"' object to dict")
	return nil
}

// initHandlers – safe(lambda: repo.initial_handlers(INITIAL_HANDLERS), []).
func initHandlers(repo *source.Repo) []*rt.Dict {
	ih := base.InitialHandlers
	conv := canon.O("flag", ih.Flag, "proc", ih.Proc, "add", ih.Add,
		"integration", []any{ih.Integration[0], ih.Integration[1]},
		"write", []any{ih.Write[0], ih.Write[1], ih.Write[2]})
	hs, err := repo.InitialHandlers(conv)
	if err != nil {
		return []*rt.Dict{}
	}
	out := make([]*rt.Dict, len(hs))
	for i, h := range hs {
		var rank any
		if h.Rank != nil {
			rank = int64(*h.Rank)
		}
		out[i] = rt.NewDict("proc", h.Proc, "file", h.File, "line", int64(h.Line), "rank", rank)
	}
	return out
}

// predefTree – _predef_tree: предопределённые элементы объекта по порядку Predefined.xml – с группами (IsFolder) и
// родителем (ChildItems): [{"name", "title", "parent", "folder"}]; нет – [].
func predefTree(repo *source.Repo, kind, name string) []*rt.Dict {
	out := []*rt.Dict{}
	d, ok := source.TypeDirs.Get(kind)
	if !ok {
		return out
	}
	text, _ := must2(repo.Read(d+"/"+name+"/Ext/Predefined.xml", ""))
	if py.Strip(text) == "" {
		return out
	}
	root := parseXML(text)
	tag := func(e *etree.Element) string { return e.Tag[strings.LastIndexByte(e.Tag, '}')+1:] }
	var walk func(node *etree.Element, parent string)
	walk = func(node *etree.Element, parent string) {
		for _, item := range node.Children {
			if tag(item) != "Item" {
				continue
			}
			kids := map[string]*etree.Element{}
			for _, x := range item.Children {
				kids[tag(x)] = x
			}
			n := ""
			if x, ok := kids["Name"]; ok {
				n = py.Strip(x.Text)
			}
			if n == "" {
				continue
			}
			title := ""
			if x, ok := kids["Description"]; ok {
				title = py.Strip(x.Text)
			}
			if title == "" {
				title = humanize(n)
			}
			folder := false
			if x, ok := kids["IsFolder"]; ok {
				folder = py.Strip(x.Text) == "true"
			}
			out = append(out, rt.NewDict("name", n, "title", title, "parent", parent, "folder", folder))
			if x, ok := kids["ChildItems"]; ok {
				walk(x, n)
			}
		}
	}
	walk(root, "")
	return out
}

// ---------- формы других объектов во вложенных прогонах ----------

// objForm – форма объекта t.name для вложенного прогона: Form.xml, XML основной конфигурации у формы из расширения,
// метаданные, модули.
type objForm struct {
	xml, baseXML string
	hasBase      bool
	meta         *rt.Meta
	modules      []source.Module
}

// sub – та же сборка с формой другого объекта: сценарий sub, без эталона.
func (c *cform) sub(of *objForm, f D) *cform {
	x := *c
	x.xml, x.baseXML, x.hasBase, x.meta, x.modules, x.f, x.ref = of.xml, of.baseXML, of.hasBase, of.meta,
		of.modules, f, nil
	return &x
}

// objFormLoad – общее у _record_form_run и _owner_form_load: основная форма объекта (не общая) → форма без XML
// основной конфигурации, модулей и раскрытия определяемых типов, метаданные, откуда форма | nil.
func objFormLoad(repo *source.Repo, t, name string) (*objForm, *meta.Meta, string) {
	objXML, ok := must2(repo.ObjectXML(t, name))
	if !ok || objXML == "" {
		return nil, nil, ""
	}
	m := must(meta.MergeMeta(must(meta.LoadMeta(objXML)), must(repo.ObjectXMLExt(t, name))))
	form := must(repo.DefaultForm(t, m.Defaults))
	if form == "" || source.CommonForm(form) != "" {
		return nil, nil, ""
	}
	xml, origin, ok := must3(repo.FormXML(t, name, form))
	if !ok || xml == "" {
		return nil, nil, ""
	}
	return &objForm{xml: xml, meta: &rt.Meta{Meta: m, Form: form}}, m, origin
}

var (
	recordMu    sync.Mutex
	recordForms = map[string]*rt.Dict{} // мастер: снимки записей, созданных в своей форме (recordForm), – на процесс
)

// ckey – ключ кеша процесса из значений (json.dumps(..., sort_keys=True, default=str) / repr): то же значение – та же
// строка.
func ckey(vs ...any) string {
	var b strings.Builder
	var w func(v any)
	w = func(v any) {
		switch x := v.(type) {
		case nil:
			b.WriteString("N")
		case D:
			if x == nil {
				b.WriteString("N")
				return
			}
			ks := slices.Clone(x.Keys())
			slices.Sort(ks)
			b.WriteString("{")
			for _, k := range ks {
				b.WriteString(strconv.Quote(k))
				b.WriteString(":")
				e, _ := x.Get(k)
				w(e)
				b.WriteString(",")
			}
			b.WriteString("}")
		case L, []any, Tuple, []string:
			b.WriteString("[")
			for _, e := range items(x) {
				w(e)
				b.WriteString(",")
			}
			b.WriteString("]")
		case string:
			b.WriteString(strconv.Quote(x))
		case bool, int, int64, float64:
			fmt.Fprintf(&b, "%T:%v", x, x)
		default:
			rv := reflect.ValueOf(v)
			if rv.Kind() == reflect.Pointer && !rv.IsNil() {
				rv = rv.Elem()
			}
			fmt.Fprintf(&b, "%T%+v", v, rv.Interface())
		}
	}
	for _, v := range vs {
		w(v)
		b.WriteString("|")
	}
	return b.String()
}

// sdateKey – repr(sdate).
func sdateKey(d *base.Date) any {
	if d == nil {
		return nil
	}
	return d.S
}

// recordForm – _record_form: мастер: запись, созданная в своей форме объекта (Engine.rec_form – фактура): основная
// форма объекта открывается для новой записи с этими значениями в режиме примера мастера – с теми же данными примера
// и записями наборов. → снимок записи после открытия | nil – своей формы у объекта нет. Те же значения и данные –
// снимок из памяти процесса.
func (c *cform) recordForm(t, name string, values *rt.Dict, sources D, sets any, parent *base.Rt) *rt.Dict {
	key := ckey(rkey(c.repo), t, name, values, sources, sets, sdateKey(c.sdate), get(c.f, "rights"),
		c.platform.FoValues)
	recordMu.Lock()
	got, ok := recordForms[key]
	recordMu.Unlock()
	if ok {
		return got
	}
	got = c.recordFormRun(t, name, values, sources, sets, parent)
	recordMu.Lock()
	if len(recordForms) > 256 {
		clear(recordForms)
	}
	recordForms[key] = got
	recordMu.Unlock()
	return got
}

func (c *cform) recordFormRun(t, name string, values *rt.Dict, sources D, sets any, parent *base.Rt) *rt.Dict {
	of, m, origin := objFormLoad(c.repo, t, name)
	if of == nil {
		return nil
	}
	must(meta.ExpandDefinedTypes(m, c.repo.DefinedType))
	of.modules = must(c.repo.FormModules(t, name, of.meta.Form))
	if origin != "конфигурация" {
		of.baseXML, of.hasBase = must2(c.repo.FormXMLBase(t, name, of.meta.Form))
	}
	sub := with(c.f, "existing", false, "data", newD())
	state := c.sub(of, sub).sampleRun(sampleOpts{sources: sources, sets: sets, record: values, parent: parent})
	d, _ := get(state, "record_form").(*rt.Dict)
	return d
}

var (
	editorsMu sync.Mutex
	editors   = map[string]*rt.Dict{} // мастер: снимки структур, созданных в форме владельца (ownerEditor), – на процесс
	// основная форма владельца – редактор набора или нет (ownerForm), – на процесс
	ownerForms = map[string]*objForm{}
)

// ownerEditor – _owner_editor: мастер: записи набора obj («Вид.Объект»), которых нет в базе, – как их создаёт
// аналитик в основной форме владельца (Engine.owner_editor → editor_session). Форма владельца – не редактор этого
// набора – nil (форма не исполняется, значения владельца не читаются); иначе форма открывается для записанного
// владельца t.name с его значениями и записями набора, которые уже есть (current); plan – что искал код. Снимок – в
// памяти процесса. → {"records": снимок, "notes"} | nil.
func (c *cform) ownerEditor(t, name string, valuesFn func() *rt.Dict, plan *rt.Dict, obj string, current []any,
	sources D, sets any, parent *base.Rt) *rt.Dict {
	of := ownerForm(c.repo, t, name, obj)
	if of == nil {
		return nil
	}
	values := valuesFn()
	key := ckey(rkey(c.repo), t, name, values, plan, obj, current, sources, sets, sdateKey(c.sdate),
		get(c.f, "rights"), c.platform.FoValues, must(c.repo.ProfileSig())+extRunSig(c.f))
	editorsMu.Lock()
	got, ok := editors[key]
	editorsMu.Unlock()
	if ok {
		return asD(deepcopy(got))
	}
	sub := with(c.f, "existing", true, "data", newD())
	// записи набора, которые уже есть, – снимок по требованию (пустой – записей нет, не запись по умолчанию)
	cur := []any{}
	cur = append(cur, current...)
	state := c.sub(of, sub).sampleRun(sampleOpts{sources: sources, sets: sets,
		demand: newD(obj, cur), nested: newD("owner", values, "editor", plan), parent: parent})
	got, _ = get(state, "editor").(*rt.Dict)
	editorsMu.Lock()
	if len(editors) > 64 {
		clear(editors)
	}
	editors[key] = got
	editorsMu.Unlock()
	return asD(deepcopy(got))
}

// ownerForm – _owner_form: основная форма объекта t.name, если она – редактор записей набора obj (editor_parts), |
// nil.
func ownerForm(repo *source.Repo, t, name, obj string) *objForm {
	key := ckey(repo.Name, repo.Sha, t, name, obj)
	editorsMu.Lock()
	of, ok := ownerForms[key]
	editorsMu.Unlock()
	if ok {
		return of
	}
	of = ownerFormLoad(repo, t, name, obj)
	editorsMu.Lock()
	ownerForms[key] = of
	editorsMu.Unlock()
	return of
}

func ownerFormLoad(repo *source.Repo, t, name, obj string) *objForm {
	of, m, origin := objFormLoad(repo, t, name)
	if of == nil {
		return nil
	}
	if origin != "конфигурация" {
		of.baseXML, of.hasBase = must2(repo.FormXMLBase(t, name, of.meta.Form))
	}
	var parts *base.EditorParts
	if e := base.CatchAny(func() {
		parts = base.EditorPartsOf(base.NewRt().NewFormModel(of.xml, of.baseXMLArg(), nil), obj)
	}); e != nil || parts == nil {
		return nil // Form.xml не разобран: не редактор
	}
	must(meta.ExpandDefinedTypes(m, repo.DefinedType))
	of.modules = must(repo.FormModules(t, name, of.meta.Form))
	return of
}

func (of *objForm) baseXMLArg() string {
	if of.hasBase {
		return of.baseXML
	}
	return ""
}

// openForm – _open_form: мастер: форма, которую открыл код в форме владельца (ОткрытьФорму), – вложенный прогон с
// параметрами открытия и временным хранилищем сеанса; аналитик нажимает кнопку по умолчанию или делает то, что в
// plan. Стандартная форма объекта, которую не выбрал обработчик менеджера, – основная форма объекта. → {"closed",
// "temp_out", "view"} | nil – формы нет.
func (c *cform) openForm(full string, params base.Value, sources D, sets any, plan *rt.Dict,
	temp *py.Dict[string, base.Value], parent *base.Rt) *rt.Dict {
	repo := c.repo
	t, name, formp, err := source.ParseObject(full)
	if err != nil {
		return nil // не форма объекта: не открывается
	}
	form := ""
	if formp != nil {
		form = *formp
	}
	if form == "" {
		return nil
	}
	objXML, ok := must2(repo.ObjectXML(t, name))
	if !ok || objXML == "" {
		return nil
	}
	m := must(meta.MergeMeta(must(meta.LoadMeta(objXML)), must(repo.ObjectXMLExt(t, name))))
	if std, ok := base.StdForms.Get(py.Lower(form)); ok {
		form = ""
		if std == "ФормаОбъекта" {
			form = must(repo.DefaultForm(t, m.Defaults))
		}
		if form == "" || source.CommonForm(form) != "" {
			return nil
		}
	}
	xml, origin, ok := must3(repo.FormXML(t, name, form))
	if !ok || xml == "" {
		return nil
	}
	must(meta.ExpandDefinedTypes(m, repo.DefinedType))
	of := &objForm{xml: xml, meta: &rt.Meta{Meta: m, Form: form}, modules: must(repo.FormModules(t, name, form))}
	if origin != "конфигурация" {
		of.baseXML, of.hasBase = must2(repo.FormXMLBase(t, name, form))
	}
	pairs := []any{}
	if ps, ok := params.(*base.PlainStruct); ok {
		for _, kv := range ps.Items {
			pairs = append(pairs, []any{kv.Name, kv.V})
		}
	}
	nested := newD("params", pairs)
	if plan != nil && plan.Len() > 0 {
		nested.Set("item", plan)
	} else {
		nested.Set("default", true)
	}
	if temp != nil && temp.Len() > 0 {
		nested.Set("temp", temp)
	}
	state := c.sub(of, with(c.f, "existing", false, "data", newD())).sampleRun(sampleOpts{sources: sources,
		sets: sets, nested: nested, parent: parent})
	tempOut := get(state, "temp_out")
	if !truthy(tempOut) {
		tempOut = rt.NewDict()
	}
	return rt.NewDict("closed", get(state, "closed"), "temp_out", tempOut, "view", get(state, "item_view"))
}

// canvasMemo – _Memo: производный кеш исполнения (formcode: база примера после создания, Engine.base_of) – на
// процесс, с отпечатком профиля конфигурации в ключе. Был сбой связи с исходниками за этот прогон – не сохраняется.
type canvasMemo struct {
	tag   string
	fail0 int64
}

var (
	memoMu  sync.Mutex
	memoMem = map[string]any{}
)

func newCanvasMemo(repo *source.Repo, f D) *canvasMemo {
	// сверх оракула: и отпечаток опций из базы и параметров сеанса тенанта (extRunSig; нет их – "")
	return &canvasMemo{tag: repo.Name + "|" + must(repo.ProfileSig()) + extRunSig(f), fail0: source.Failures.Load()}
}

// Get – снимок по ключу (копия) | nil.
func (m *canvasMemo) Get(key string) any {
	memoMu.Lock()
	got, ok := memoMem[m.tag+"|"+key]
	memoMu.Unlock()
	if !ok {
		return nil
	}
	return deepcopy(got)
}

// Put – запомнить снимок (копию).
func (m *canvasMemo) Put(key string, v any) {
	if source.Failures.Load() != m.fail0 {
		return
	}
	memoMu.Lock()
	memoMem[m.tag+"|"+key] = deepcopy(v)
	memoMu.Unlock()
}

// ---------- выученное прогонами примера (кеши процесса) ----------

// DemandPasses – DEMAND_PASSES: прогонов за сборку: разведка и сборка.
const DemandPasses = 3

// budgetGap – BUDGET_GAP: пробел платформы: бюджет обрезал цепочку формирования листа.
const budgetGap = "вызов вне бюджета"

var (
	learnMu sync.Mutex
	// мастер: регистры сведений, которые код конфигурации пишет сам (кеш), – по конфигурации
	learnedDerived = map[string]map[string]bool{}
	// мастер: записи наборов по требованию кода, которые нашла сборка формы, – {ключ формы: {«Вид.Объект»: [записи]}}
	learnedDemand = py.NewDict[string, any]()
	// мастер: записи примера таблиц, прочитанных целиком, – {ключ: {тип ссылки: {имя: представление}}}
	learnedWhole = py.NewDict[string, any]()
	// мастер: все записи примера, которые придумала сборка формы, – {ключ: {тип ссылки: {имя: представление}}}
	learnedRefs = py.NewDict[string, any]()
	// конфигурация → регистры сведений-кеши, которые 1С считает сама (движения при проведении)
	learnedMovDerived = map[string]map[string]bool{}
	// мастер: вердикты переворотов по форме – {ключ формы: {источник: {элемент: [свойства]}}}
	verdictsOf = py.NewDict[string, D]()
)

// notExecuted – _NOT_EXECUTED: поля формы холста, которые код формы не исполняет.
var notExecuted = []string{"sample_data", "width", "visible", "report_result"}

// fKey – json.dumps([_rkey(repo), {k: v for k, v in f.items() if k not in skip}], sort_keys=True, default=str).
func fKey(repo *source.Repo, f D, skip ...string) string {
	return ckey(rkey(repo), without(f, skip...))
}

func demandKey(repo *source.Repo, f D) string { return fKey(repo, f, notExecuted...) }

func wholeKey(repo *source.Repo, f D) string {
	return fKey(repo, f, "width", "visible", "report_result")
}

// lruPut – store.pop(key); store[key] = v; старые сверх n вытесняются.
func lruPut[V any](store *py.Dict[string, V], key string, v V, n int) {
	store.Delete(key)
	store.Set(key, v)
	for store.Len() > n {
		store.Delete(store.Keys()[0])
	}
}

func demandGet(repo *source.Repo, f D) any {
	learnMu.Lock()
	defer learnMu.Unlock()
	v, _ := learnedDemand.Get(demandKey(repo, f))
	return v
}

func wholeGet(repo *source.Repo, f D) any {
	learnMu.Lock()
	defer learnMu.Unlock()
	v, _ := learnedWhole.Get(wholeKey(repo, f))
	return v
}

func refsGet(key string) any {
	learnMu.Lock()
	defer learnMu.Unlock()
	v, _ := learnedRefs.Get(key)
	return v
}

func wholeGetKey(key string) any {
	learnMu.Lock()
	defer learnMu.Unlock()
	v, _ := learnedWhole.Get(key)
	return v
}

// learnDemand – _learn_demand: записи по требованию кода из прогона S – в кеш процесса.
func learnDemand(repo *source.Repo, f D, S D) {
	if get(f, "sample_data") == nil || S == nil || !truthy(get(S, "demand")) {
		return
	}
	key := demandKey(repo, f)
	learnMu.Lock()
	defer learnMu.Unlock()
	lruPut(learnedDemand, key, idx(S, "demand"), 64)
}

// wholeMerge – _whole_merge: записи примера таблиц, прочитанных целиком: известные a и увиденные прогоном b.
func wholeMerge(a, b any) D {
	out := newD()
	for t, v := range orDict(a).All() {
		out.Set(t, dcopy(asD(v)))
	}
	for t, names := range orDict(b).All() {
		d := asD(out.SetDefault(t, newD()))
		for n, p := range orDict(names).All() {
			d.Set(n, p)
		}
	}
	return out
}

// learnWhole – _learn_whole: записи примера таблиц, прочитанных целиком, из прогона S (вместе с известными раньше);
// все записи примера прогона – в learnedRefs (база, которую видит сеанс формы владельца).
func learnWhole(repo *source.Repo, f D, S D) {
	if get(f, "sample_data") == nil || S == nil {
		return
	}
	key := wholeKey(repo, f)
	learnMu.Lock()
	defer learnMu.Unlock()
	for _, x := range []struct {
		store *py.Dict[string, any]
		got   any
	}{{learnedWhole, get(S, "whole")}, {learnedRefs, get(S, "sample_refs")}} {
		if !truthy(x.got) {
			continue
		}
		old, _ := x.store.Get(key)
		x.store.Delete(key)
		lruPut(x.store, key, any(wholeMerge(old, x.got)), 64)
	}
}

// learnMovDerived – _learn_mov_derived: регистр, который код в прогоне с движениями писал менеджером записи и читал
// до записи, – кеш; есть новый – прогон надо повторить.
func learnMovDerived(repo *source.Repo, state D) bool {
	learn := orD(get(state, "movements_learn"))
	learnMu.Lock()
	defer learnMu.Unlock()
	k := rkey(repo)
	known := learnedMovDerived[k]
	if known == nil {
		known = map[string]bool{}
		learnedMovDerived[k] = known
	}
	read := map[string]bool{}
	for _, x := range items(get(learn, "read_first")) {
		read[pyStr(x)] = true
	}
	added := false
	for _, x := range items(get(learn, "written")) {
		s := pyStr(x)
		if read[s] && !known[s] {
			known[s] = true
			added = true
		}
	}
	return added
}

// movDerivedOf – set(_MOV_DERIVED.get(_rkey(repo)) or ()).
func movDerivedOf(repo *source.Repo) []string {
	learnMu.Lock()
	defer learnMu.Unlock()
	out := []string{}
	for k := range learnedMovDerived[rkey(repo)] {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// derivedOf – sorted(_DERIVED.get(_rkey(repo)) or ()).
func derivedOf(repo *source.Repo) []string {
	learnMu.Lock()
	defer learnMu.Unlock()
	out := []string{}
	for k := range learnedDerived[rkey(repo)] {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// derivedHas – obj.lower() in _DERIVED.get(_rkey(repo)).
func derivedHas(repo *source.Repo, name string) bool {
	learnMu.Lock()
	defer learnMu.Unlock()
	return learnedDerived[rkey(repo)][name]
}

// learnDerived – _learn_derived: кеш, который код записал в прогоне примера S, – в кеш процесса → есть новый,
// прочитанный до записи (прогон примера с ним надо повторить).
func learnDerived(repo *source.Repo, S D) bool {
	learnMu.Lock()
	defer learnMu.Unlock()
	k := rkey(repo)
	known := learnedDerived[k]
	if known == nil {
		known = map[string]bool{}
		learnedDerived[k] = known
	}
	added := false
	for _, x := range items(get(S, "read_first")) {
		if !known[pyStr(x)] {
			added = true
		}
	}
	for _, x := range items(get(S, "written")) {
		known[pyStr(x)] = true
	}
	return added
}

// flips – FLIPS: переворотов источников за сборку в каждой группе.
const flips = 7

func flipMax() int {
	if config.Workers != nil && *config.Workers != 0 {
		return *config.Workers
	}
	return flips
}

var decidedProps = []string{"visible", "title", "page", "switch", "collapsed"}

// slimKeys – _SLIM: что из прогона примера при открытии нужно мастеру.
var slimKeys = []string{"visible", "title", "page", "switch", "collapsed", "why", "shown", "form_title", "sources",
	"src_decided", "notes", "sample_sets", "sample_values", "derived", "written", "read_first", "demand",
	"demand_stale", "settings", "set_decided", "tree", "der_reads", "der_decided", "sample_refs"}

// sampleOpen – _sample_open: прогон примера мастера при открытии (без нажатия кнопок) с источниками → то, что нужно
// мастеру (slimKeys). sources – данные примера вместо f["sample_data"] (nil – None); demand – свой снимок записей по
// требованию (nil – выученный); derivedSet – переворот записи кеша, который 1С считает сама.
func (c *cform) sampleOpen(sources D, demand any, derivedSet []any) D {
	main := sources == nil
	if demand == nil {
		demand = demandGet(c.repo, c.f)
	}
	passes := 1
	if main {
		passes = DemandPasses
	}
	var S D
	for range passes {
		src := sources
		if src == nil {
			src = dcopy(orD(get(c.f, "sample_data")))
		}
		S = c.sampleRun(sampleOpts{sources: src, sets: get(c.f, "sample_records"), demand: demand,
			derivedSet: derivedSet, changes: get(c.f, "change")})
		if !truthy(get(S, "demand_stale")) {
			break
		}
		demand = get(S, "demand") // код искал записи и не нашёл – прогон заново с ними (разведка + сборка)
	}
	if main {
		// найденное – сразу: перевороты источников и формирование начинают с него
		learnDemand(c.repo, c.f, S)
	}
	out := newD()
	for _, k := range slimKeys {
		out.Set(k, get(S, k))
	}
	return out
}

// derKey, grpKey – _DER, _GRP: вердикты переворотов записей кеша и настройки группой – свои ключи рядом с источниками.
const (
	derKey = "\x00der:"
	grpKey = "\x00grp:"
)

// settingOut – _SETTING_OUT: описание настройки записи набора для мастера – без значений исполнителя.
var settingOut = []string{"key", "obj", "path", "rec", "ts", "col", "key_a", "vcol", "title", "type", "cur", "absent"}

// flipTrial – переворот: ключ источника (настройки, записи кеша, группы) и другое значение.
type flipTrial struct {
	key string
	alt any
}

// scoreOf – score: кандидаты решений по рангу (ближе к большему числу решений – важнее) → по убыванию очков, затем
// по ключу.
func scoreOf(decided D, dec D, keep func(string) bool) (map[string]int, []string) {
	score := map[string]int{}
	for _, n := range decided.Keys() {
		for _, p := range asD(idx(decided, n)).Keys() {
			var ks []string
			for _, k := range items(getOr(orD(get(dec, n)), p, Tuple{})) {
				if s := pyStr(k); keep == nil || keep(s) {
					ks = append(ks, s)
				}
			}
			for rank, k := range ks {
				score[k] += len(ks) - rank
			}
		}
	}
	which := make([]string, 0, len(score))
	for k := range score {
		which = append(which, k)
	}
	sort.Slice(which, func(i, j int) bool {
		a, b := which[i], which[j]
		if score[a] != score[b] {
			return score[a] > score[b]
		}
		return a < b
	})
	return score, which
}

// flipGot – {p: {n: got[p].get(n) for n in decided} for p in _DECIDED}.
func flipGot(got D, decided D) D {
	out := newD()
	for _, p := range decidedProps {
		m := newD()
		for _, n := range decided.Keys() {
			m.Set(n, get(orD(get(got, p)), n))
		}
		out.Set(p, m)
	}
	return out
}

// verdictAdd – вердикт переворота: решения, которые он поменял.
func verdictAdd(verdicts D, k string, got D, decided D) {
	v := asD(verdicts.SetDefault(k, newD()))
	for _, n := range decided.Keys() {
		for p, val := range asD(idx(decided, n)).All() {
			if !pyEq(get(asD(idx(got, p)), n), val) {
				l := asL(v.SetDefault(n, newL()))
				if !containsEq(*l, p) {
					l.Append(p)
				}
			}
		}
	}
}

// wizardSample – _wizard_sample: мастер: форма по данным примера. Прогон примера с источниками S: видимость,
// которую обычный прогон не вычислил, заголовки, текущие страницы, свёрнутость, которые вычислил только он, – решения
// по данным примера; проверка – переворот источника. На форму идут только проверенные решения и значения полей,
// заголовок формы. → platform.State["sample_data"].
func (c *cform) wizardSample(S D) {
	repo, f, st := c.repo, c.f, c.platform.State
	sources := dcopy(orD(get(f, "sample_data")))
	t0 := CanvasClock()
	unknown := map[string]bool{}
	for _, n := range items(or(get(st, "unknown"), newL())) {
		unknown[pyStr(n)] = true
	}
	menu := menuItems(c.xml)
	decided := newD()
	for _, prop := range decidedProps {
		known := orD(get(st, prop))
		for n, v := range orD(get(S, prop)).All() {
			skip := menu[n]
			if !skip {
				if prop == "visible" {
					skip = !unknown[n]
				} else {
					skip = known.Has(n)
				}
			}
			if skip {
				continue // обычный прогон это решил сам – данные примера не нужны; меню на форме не видно
			}
			asD(decided.SetDefault(n, newD())).Set(prop, v)
		}
	}
	srcDec := orD(get(S, "src_decided"))
	score, which := scoreOf(decided, srcDec, nil)
	srcs := newD()
	for _, s := range items(or(get(S, "sources"), newL())) {
		srcs.Set(pyStr(idx(s, "key")), s)
	}
	enum := enumMemo(repo)
	fkey := fKey(repo, f, notExecuted...)
	learnMu.Lock()
	verdicts, _ := verdictsOf.Get(fkey)
	if verdicts == nil {
		verdicts = newD()
	}
	lruPut(verdictsOf, fkey, verdicts, 32) // последняя – в конец; старые формы вытесняются
	learnMu.Unlock()
	var todoSrc []string
	for _, k := range which {
		if !verdicts.Has(k) {
			todoSrc = append(todoSrc, k)
		}
	}
	alts := map[string][]any{}
	for _, k := range todoSrc {
		alts[k] = flipValues(asD(get(srcs, k)), enum)
	}
	// сначала – по одному другому значению у каждого источника (по порядку важности), потом – вторые
	var trials []flipTrial
	for j := range 2 {
		for _, k := range todoSrc {
			if len(alts[k]) > j {
				trials = append(trials, flipTrial{k, alts[k][j]})
			}
		}
	}
	trials = trials[:min(len(trials), flipMax())]

	// настройки записей наборов: переворот в одной записи – другое значение строки в снимке записей по требованию
	// или в заданном наборе
	settings := newD()
	for _, s := range items(or(get(S, "settings"), newL())) {
		settings.Set(pyStr(idx(s, "key")), s)
	}
	setDec := orD(get(S, "set_decided"))
	_, swhich := scoreOf(decided, setDec, settings.Has)
	var todoSet []string
	for _, k := range swhich {
		if !verdicts.Has(k) {
			todoSet = append(todoSet, k)
		}
	}
	var strials []flipTrial
	for _, k := range todoSet {
		if a := settingAlts(asD(idx(settings, k)), enum); len(a) > 0 {
			strials = append(strials, flipTrial{k, a[0]})
		}
	}
	strials = strials[:min(len(strials), flipMax())]

	// кеш, который 1С считает сама по данным: запись, прочитанная перед решением, – тоже кандидат; переворот –
	// прогон, в котором эта запись уже есть с другим значением
	ders := newD()
	for _, d := range items(or(get(S, "der_reads"), newL())) {
		ders.Set(pyStr(idx(d, "key")), d)
	}
	derDec := orD(get(S, "der_decided"))
	_, dwhich := scoreOf(decided, derDec, ders.Has)
	var todoDer []string
	for _, k := range dwhich {
		if !verdicts.Has(derKey + k) {
			todoDer = append(todoDer, k)
		}
	}
	var dtrials []flipTrial
	for _, k := range todoDer {
		if a := derivedAlts(asD(idx(ders, k))); len(a) > 0 {
			dtrials = append(dtrials, flipTrial{k, a[0]})
		}
	}
	dtrials = dtrials[:min(len(dtrials), flipMax())]

	flip := func(tr flipTrial) D {
		// другое значение источника во всех его записях: заданное по записи (sample:<источник>#<запись>) не мешает
		own := newD()
		for x, v := range sources.All() {
			if head, _, _ := strings.Cut(py.Lower(x), "#"); head != py.Lower(tr.key) {
				own.Set(x, v)
			}
		}
		own.Set(tr.key, tr.alt)
		return flipGot(c.sampleOpen(own, nil, nil), decided)
	}
	flipSet := func(tr flipTrial) D {
		dem, recs := withSetting(get(S, "demand"), get(f, "sample_records"), asD(idx(settings, tr.key)),
			tr.alt.([2]any))
		if dem == nil {
			return nil
		}
		ff := f
		if recs != nil {
			ff = with(f, "sample_records", recs)
		}
		return flipGot(c.withF(ff).sampleOpen(dcopy(sources), dem, nil), decided)
	}
	flipDer := func(tr flipTrial) D {
		d := asD(idx(ders, tr.key[len(derKey):]))
		got := c.sampleOpen(dcopy(sources), nil, []any{[]any{idx(d, "reg"), idx(d, "dims"),
			newD(pyStr(idx(d, "res")), tr.alt)}})
		return flipGot(got, decided)
	}
	// вердикт у всех кандидатов этой сборки: проверенные – по переворотам, не вошедшие в волну – «не влияет»;
	// дочерний не ответил – проверим в следующий раз
	type job struct {
		fn func(flipTrial) D
		tr flipTrial
	}
	var jobs []job
	for _, tr := range trials {
		jobs = append(jobs, job{flip, tr})
	}
	for _, tr := range strials {
		jobs = append(jobs, job{flipSet, tr})
	}
	for _, tr := range dtrials {
		jobs = append(jobs, job{flipDer, flipTrial{derKey + tr.key, tr.alt}})
	}
	failed := map[string]bool{}
	res := parMap(len(jobs), func(i int) D { return jobs[i].fn(jobs[i].tr) })
	learnMu.Lock()
	for i, got := range res {
		k := jobs[i].tr.key
		if got == nil {
			failed[k] = true
			continue
		}
		verdictAdd(verdicts, k, got, decided)
	}
	var all []string
	all = append(all, todoSrc...)
	all = append(all, todoSet...)
	for _, k := range todoDer {
		all = append(all, derKey+k)
	}
	for _, k := range all {
		if !failed[k] {
			verdicts.SetDefault(k, newD())
		}
	}
	learnMu.Unlock()

	// переворот настройки группой: решение, которое не объяснил ни один переворот, держит одна и та же настройка в
	// нескольких записях набора – вторая волна: эта настройка во всех записях, где её читал код до решения, одним
	// значением
	type np struct{ n, p string }
	done := map[np]bool{}
	var every []string
	every = append(every, which...)
	every = append(every, swhich...)
	for _, k := range dwhich {
		every = append(every, derKey+k)
	}
	learnMu.Lock()
	for _, k := range every {
		for n, ps := range orD(get(verdicts, k)).All() {
			for _, p := range items(ps) {
				if orD(get(decided, n)).Has(pyStr(p)) {
					done[np{n, pyStr(p)}] = true
				}
			}
		}
	}
	learnMu.Unlock()
	gscore, gmembers, gfor := map[string]int{}, map[string][]string{}, map[string]map[np]bool{}
	for _, n := range decided.Keys() {
		for _, p := range asD(idx(decided, n)).Keys() {
			if done[np{n, p}] {
				continue
			}
			var ks []string
			for _, k := range items(getOr(orD(get(setDec, n)), p, Tuple{})) {
				if settings.Has(pyStr(k)) {
					ks = append(ks, pyStr(k))
				}
			}
			type rk struct {
				rank int
				k    string
			}
			by := py.NewDict[string, []rk]()
			for rank, k := range ks {
				g := setGroup(asD(idx(settings, k)))
				l, _ := by.Get(g)
				by.Set(g, append(l, rk{rank, k}))
			}
			for _, grp := range by.Values() {
				var keys []string
				seen := map[string]bool{}
				for _, x := range grp {
					if !seen[x.k] {
						seen[x.k] = true
						keys = append(keys, x.k)
					}
				}
				sort.SliceStable(keys, func(i, j int) bool {
					return tupleIntLess(pathKey(idx(asD(idx(settings, keys[i])), "path")),
						pathKey(idx(asD(idx(settings, keys[j])), "path")))
				})
				paths := map[string]bool{}
				for _, k := range keys {
					paths[pyStr(idx(asD(idx(settings, k)), "path"))] = true
				}
				if len(paths) < 2 {
					continue
				}
				sorted := slices.Clone(keys)
				slices.Sort(sorted)
				g := grpKey + strings.Join(sorted, "|")
				gmembers[g] = keys
				if gfor[g] == nil {
					gfor[g] = map[np]bool{}
				}
				gfor[g][np{n, p}] = true
				low := grp[0].rank
				for _, x := range grp {
					low = min(low, x.rank)
				}
				gscore[g] += len(ks) - low
			}
		}
	}
	gwhich := make([]string, 0, len(gscore))
	for g := range gscore {
		gwhich = append(gwhich, g)
	}
	sort.Slice(gwhich, func(i, j int) bool {
		a, b := gwhich[i], gwhich[j]
		if gscore[a] != gscore[b] {
			return gscore[a] > gscore[b]
		}
		return a < b
	})
	galts := map[string]*[2]any{}
	for _, g := range gwhich {
		var members []D
		for _, k := range gmembers[g] {
			members = append(members, asD(idx(settings, k)))
		}
		galts[g] = groupAlt(members, enum)
	}
	var gtrials []flipTrial
	learnMu.Lock()
	for _, g := range gwhich {
		if !verdicts.Has(g) && galts[g] != nil {
			gtrials = append(gtrials, flipTrial{g, *galts[g]})
		}
	}
	learnMu.Unlock()
	gtrials = gtrials[:min(len(gtrials), flipMax())]
	flipGroup := func(tr flipTrial) D {
		dem, recs := get(S, "demand"), get(f, "sample_records")
		for _, k := range gmembers[tr.key] {
			d, r := withSetting(dem, recs, asD(idx(settings, k)), tr.alt.([2]any))
			if d == nil {
				return nil
			}
			dem, recs = d, r
		}
		ff := f
		if recs != nil {
			ff = with(f, "sample_records", recs)
		}
		return flipGot(c.withF(ff).sampleOpen(dcopy(sources), dem, nil), decided)
	}
	gfailed := map[string]bool{}
	gres := parMap(len(gtrials), func(i int) D { return flipGroup(gtrials[i]) })
	learnMu.Lock()
	for i, got := range gres {
		g := gtrials[i].key
		if got == nil {
			gfailed[g] = true
			continue
		}
		verdictAdd(verdicts, g, got, decided)
	}
	for _, g := range gwhich {
		if !gfailed[g] {
			verdicts.SetDefault(g, newD())
		}
	}
	// verdicts.get(k) or {}: связи – те же словари, что в вердиктах (дополнение группой меняет и их, как у Python)
	verdictOf := func(k string) D { return orD(get(verdicts, k)) }
	links := newD()
	for _, k := range which {
		if v := verdictOf(k); v.Len() > 0 {
			links.Set(k, v)
		}
	}
	setLinks := newD()
	for _, k := range swhich {
		if v := verdictOf(k); v.Len() > 0 {
			setLinks.Set(k, v)
		}
	}
	// подтверждённое группой – связь у каждой её записи, чьё значение переворот поменял, по решениям, которые
	// одиночные не объяснили (части набора – по записи)
	for _, g := range gwhich {
		for n, ps := range verdictOf(g).All() {
			for _, p := range items(ps) {
				ps := pyStr(p)
				if !gfor[g][np{n, ps}] {
					continue
				}
				for _, k := range gmembers[g] {
					if galts[g] != nil && groupChanges(asD(idx(settings, k)), *galts[g]) &&
						containsEq(items(getOr(orD(get(setDec, n)), ps, newL())), k) {
						l := asL(asD(setLinks.SetDefault(k, newD())).SetDefault(n, newL()))
						if !containsEq(*l, ps) {
							l.Append(ps)
						}
					}
				}
			}
		}
	}
	derLinks := newD()
	for _, k := range dwhich {
		if v := verdictOf(derKey + k); v.Len() > 0 {
			derLinks.Set(k, v)
		}
	}
	learnMu.Unlock()
	// связанные решения – порядок множества Python (хеши строк) повторить нельзя: по порядку решений (PYBUGS)
	linked := map[np]bool{}
	for _, links := range []D{links, setLinks, derLinks} {
		for _, v := range links.Values() {
			for n, ps := range asD(v).All() {
				for _, p := range items(ps) {
					if orD(get(decided, n)).Has(pyStr(p)) {
						linked[np{n, pyStr(p)}] = true
					}
				}
			}
		}
	}
	var linkedOrd []np
	for _, n := range decided.Keys() {
		for _, p := range asD(idx(decided, n)).Keys() {
			if linked[np{n, p}] {
				linkedOrd = append(linkedOrd, np{n, p})
			}
		}
	}
	for _, x := range linkedOrd {
		asD(st.SetDefault(x.p, newD())).Set(x.n, idx(asD(idx(decided, x.n)), x.p))
		if x.p == "visible" {
			w := get(orD(get(S, "why")), x.n)
			if !truthy(w) {
				w = "код формы"
			}
			asD(st.SetDefault("why", newD())).Set(x.n, "по данным примера: "+pyStr(w))
		}
	}
	keep := newL()
	for _, n := range items(or(get(st, "unknown"), newL())) {
		if !linked[np{pyStr(n), "visible"}] {
			keep.Append(n)
		}
	}
	st.Set("unknown", keep)
	// значения полей и заголовок формы, которые код вычислил по данным примера
	shown := asD(st.SetDefault("shown", newD()))
	for k, v := range orD(get(S, "shown")).All() {
		shown.SetDefault(k, v)
	}
	if ft, ok := get(S, "form_title").(string); !truthy(get(st, "form_title")) && ok && ft != "" {
		st.Set("form_title", ft)
	}
	sampleTree(st, S)
	metaOf := dcs.MetaReader(repo)
	values := items(or(get(S, "sample_values"), newL()))
	var types []any
	for _, v := range values {
		types = append(types, get(v, "type"))
	}
	vr := variants(repo, types)
	sdSources := newL()
	for _, s := range srcs.Values() {
		if _, ok := score[pyStr(idx(s, "key"))]; ok {
			sdSources.Append(describeSource(asD(s), metaOf, enum))
		}
	}
	sdValues := newL()
	for _, v := range values {
		_, cand := score[pyStr(idx(v, "key"))]
		sdValues.Append(describeValue(asD(v), repo, c.meta.Meta, metaOf, enum, vr, cand))
	}
	sdDerived := newL()
	for _, x := range items(or(get(S, "derived"), newL())) {
		if d := describeDerived(asD(x), metaOf, enum); truthy(idx(d, "fields")) {
			sdDerived.Append(d)
		}
	}
	dec := newD()
	for _, x := range linkedOrd {
		dec.Set(x.n, newD(x.p, idx(asD(idx(decided, x.n)), x.p)))
	}
	sets := newL()
	for _, k := range setLinks.Keys() {
		s := orD(get(settings, k))
		o := newD()
		for _, x := range settingOut {
			if s.Has(x) {
				o.Set(x, idx(s, x))
			}
		}
		sets.Append(o)
	}
	var notes []any
	for _, n := range items(or(get(S, "notes"), newL())) {
		s := pyStr(n)
		if strings.HasPrefix(s, "код формы исполнен не полностью") || strings.HasPrefix(s, "форма не открывается") {
			notes = append(notes, n)
		}
	}
	descSets := newL()
	for _, x := range items(or(get(S, "sample_sets"), newL())) {
		descSets.Append(describeSet(asD(x), repo))
	}
	took := CanvasClock().Sub(t0).Seconds()
	sd := newD("sources", sdSources, "values", sdValues, "derived", sdDerived, "decided", dec, "links", links,
		// проверенные настройки записей наборов и их описание для мастера (без значений исполнителя)
		"set_links", setLinks, "settings", sets,
		// проверенные записи кеша, который 1С считает сама – значение только для чтения
		"der_links", derLinks,
		"candidates", len(which)+len(swhich)+len(dwhich)+len(gwhich),
		"flips", len(trials)+len(strials)+len(dtrials)+len(gtrials),
		"took", py.RoundN(took, 2), "notes", lOf(notes), "sets", descSets)
	st.Set("sample_data", sd)
	// наборы, которые аналитик правит в форме владельца – контекст её открытия; части набора, проверенные
	// переворотом, – для подписей из формы записи
	var checked []D
	for _, k := range setLinks.Keys() {
		if settings.Has(k) {
			checked = append(checked, asD(idx(settings, k)))
		}
	}
	sd.Set("editors", c.editorRegister(S, checked))
}

// tupleIntLess – кортежи целых: лексикографически.
func tupleIntLess(a, b []int) bool {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// ---------- перевороты ----------

// flipValues – _flip_values: другие значения источника для проверки переворотом: булево – противоположное,
// перечисление – следующее значение и ещё одно из середины списка, число – 0 или 1, строка, дата, ссылка – пусто или
// заполнено.
func flipValues(s D, enum func(string) [][2]string) []any {
	if s == nil || s.Len() == 0 {
		return nil
	}
	t := orD(get(s, "type"))
	v := get(orD(get(s, "value")), "v")
	kind := get(t, "kind")
	switch {
	case pyEq(kind, "bool"):
		if b, ok := v.(bool); ok {
			return []any{!b}
		}
		return []any{true}
	case pyEq(kind, "enum"):
		var names []any
		for _, x := range enum(strOf(or(get(t, "enum"), ""))) {
			names = append(names, nameOrNone(x[0]))
		}
		cur := -1
		if vs, ok := v.(string); ok {
			for i, n := range names {
				if n == nil {
					py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
				}
				if py.Lower(n.(string)) == py.Lower(vs) {
					cur = i
					break
				}
			}
		}
		if len(names) == 0 {
			return nil
		}
		if cur < 0 {
			return names[:1]
		}
		alts := []any{names[(cur+1)%len(names)]}
		if len(names) > 2 {
			alts = append(alts, names[(cur+len(names)/2)%len(names)])
		}
		var out []any
		for _, a := range alts {
			if !containsEq(out, a) && !pyEq(a, names[cur]) {
				out = append(out, a)
			}
		}
		return out
	case pyEq(kind, "num"):
		if v != nil && !pyEq(v, 0) {
			return []any{0}
		}
		return []any{1}
	case pyEq(kind, "str"), pyEq(kind, "date"), pyEq(kind, "ref"):
		if v != nil && !pyEq(v, "") {
			return []any{""}
		}
		switch {
		case pyEq(kind, "ref"):
			return []any{true}
		case pyEq(kind, "date"):
			return []any{CanvasClock().Format("02.01.2006")}
		}
		return []any{"Пример"}
	}
	return nil
}

// settingAlts – _setting_alts: другое значение настройки записи набора для проверки переворотом → [(значение
// исполнителя, в формате ответа)]: булево – противоположное (строки нет – Истина), перечисление – следующее значение.
func settingAlts(s D, enum func(string) [][2]string) [][2]any {
	t, cur := orD(get(s, "type")), get(s, "cur")
	if pyEq(get(t, "kind"), "bool") {
		x := true
		if b, ok := cur.(bool); ok {
			x = !b
		}
		return [][2]any{{x, x}}
	}
	if pyEq(get(t, "kind"), "enum") && truthy(get(t, "enum")) {
		en := pyStr(idx(t, "enum"))
		var names []any
		for _, x := range enum(en) {
			names = append(names, nameOrNone(x[0]))
		}
		i := -1
		if cs, ok := cur.(string); ok {
			for j, n := range names {
				if n == nil {
					py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
				}
				if py.Lower(n.(string)) == py.Lower(cs) {
					i = j
					break
				}
			}
		}
		if len(names) == 0 || i >= 0 && len(names) < 2 {
			return nil
		}
		n := names[0]
		if i >= 0 {
			n = names[(i+1)%len(names)]
		}
		if n == nil {
			py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
		}
		return [][2]any{{&base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(en), Name: py.Lower(n.(string))}, n}}
	}
	return nil
}

// derivedAlts – _derived_alts: другое значение записи кеша, который 1С считает сама, для переворота: булево –
// противоположное (записи не было – Истина).
func derivedAlts(d D) []any {
	if pyEq(get(orD(get(d, "type")), "kind"), "bool") {
		if b, ok := get(d, "v").(bool); ok {
			return []any{!b}
		}
		return []any{true}
	}
	return nil
}

// pathKey – _path_key: путь записи набора «1.2.10» → (1, 2, 10).
func pathKey(path any) []int {
	var out []int
	for _, x := range strings.Split(pyStr(path), ".") {
		if py.IsDigitStr(x) {
			n, _ := strconv.Atoi(x)
			out = append(out, n)
		}
	}
	return out
}

// listOf – список Python (свой или исполнителя): ok – это список.
func listOf(v any) ([]any, bool) {
	switch x := v.(type) {
	case L:
		if x == nil {
			return nil, false
		}
		return *x, true
	case []any:
		return x, true
	}
	return nil, false
}

// withSetting – _with_setting: записи наборов с другим значением настройки s в её записи → (снимок записей по
// требованию, заданные наборы) для прогона: запись – в снимке (строки табличной части – значениями исполнителя) или
// в заданном мастеру наборе; строки нет – добавляется. Записи нет – (nil, nil).
func withSetting(demand, recs any, s D, alt [2]any) (any, any) {
	altv, altA := alt[0], alt[1]
	path := pyStr(idx(s, "path"))
	var ix []int
	for _, x := range strings.Split(path, ".") {
		if py.IsDigitStr(x) {
			n, _ := strconv.Atoi(x)
			ix = append(ix, n-1)
		}
	}
	at := func(lst any) D {
		for _, i := range ix[:max(len(ix)-1, 0)] {
			l, ok := listOf(lst)
			if !ok || i < 0 || i >= len(l) {
				return nil
			}
			lst = or(get(l[i], "kids"), newL())
		}
		if len(ix) == 0 {
			return nil
		}
		l, ok := listOf(lst)
		last := ix[len(ix)-1]
		if !ok || last < 0 || last >= len(l) {
			return nil
		}
		d, _ := l[last].(D)
		if d == nil {
			py.Throw("AttributeError", "'"+typeName(l[last])+"' object has no attribute 'setdefault'")
		}
		return d
	}
	// строки: список в словаре d по ключу k (setdefault(k, [])) → добавление строки
	appendRow := func(d D, k string, row D) {
		l, ok := listOf(d.SetDefault(k, newL()))
		if !ok {
			py.Throw("AttributeError", "object has no attribute 'append'")
		}
		if x, isL := d.SetDefault(k, nil).(L); isL {
			x.Append(row)
			return
		}
		d.Set(k, append(l, row))
	}
	dem := asD(deepcopy(orDict(demand)))
	if rec := at(get(dem, pyStr(idx(s, "obj")))); rec != nil {
		dts := asD(rec.SetDefault("dem_ts", newD()))
		tsk := py.Lower(pyStr(idx(s, "ts")))
		col, vcol := py.Lower(pyStr(idx(s, "col"))), py.Lower(pyStr(idx(s, "vcol")))
		rows, _ := listOf(dts.SetDefault(tsk, newL()))
		var row D
		for _, r := range rows {
			if pyEq(get(r, col), idx(s, "keyv")) {
				row = asD(r)
				break
			}
		}
		if row == nil {
			appendRow(dts, tsk, newD(col, idx(s, "keyv"), vcol, altv))
		} else {
			row.Set(vcol, altv)
		}
		return dem, recs
	}
	sets := asD(deepcopy(orDict(recs)))
	key := ""
	found := false
	for _, k := range sets.Keys() {
		if py.Lower(k) == py.Lower(pyStr(idx(s, "obj"))) {
			key, found = k, true
			break
		}
	}
	var rec D
	if found {
		rec = at(get(sets, key))
	}
	if rec == nil {
		return nil, nil
	}
	tsd := asD(rec.SetDefault("ts", newD()))
	tsName := pyStr(idx(s, "ts"))
	for _, k := range tsd.Keys() {
		if py.Lower(k) == py.Lower(tsName) {
			tsName = k
			break
		}
	}
	rows, _ := listOf(tsd.SetDefault(tsName, newL()))
	colName := pyStr(idx(s, "col"))
	var row D
	for _, r := range rows {
		if py.Lower(pyStr(getOr(r, colName, ""))) == py.Lower(pyStr(idx(s, "key_a"))) {
			row = asD(r)
			break
		}
	}
	if row == nil {
		appendRow(tsd, tsName, newD(colName, idx(s, "key_a"), pyStr(idx(s, "vcol")), altA))
	} else {
		row.Set(pyStr(idx(s, "vcol")), altA)
	}
	return orDict(demand), sets
}

// setGroup – _set_group: группа настройки записи набора: тот же набор, табличная часть, колонка и значение ключа.
func setGroup(s D) string {
	return ckey(py.Lower(pyStr(idx(s, "obj"))), py.Lower(pyStr(idx(s, "ts"))), py.Lower(pyStr(idx(s, "col"))),
		py.Lower(pyStr(idx(s, "key_a"))))
}

// groupAlt – _group_alt: одно значение настройки для всех записей группы → (значение исполнителя, в формате ответа)
// | nil: булево – Истина, если хоть в одной записи не Истина, иначе Ложь; перечисление (одно у всех записей) –
// следующее после значения первой записи.
func groupAlt(members []D, enum func(string) [][2]string) *[2]any {
	kinds := map[string]bool{}
	var kindNone bool
	for _, m := range members {
		k := get(orD(get(m, "type")), "kind")
		if k == nil {
			kindNone = true
			continue
		}
		kinds[pyStr(k)] = true
	}
	only := func(k string) bool { return !kindNone && len(kinds) == 1 && kinds[k] }
	if only("bool") {
		all := true
		for _, m := range members {
			if get(m, "cur") != true {
				all = false
				break
			}
		}
		x := !all
		return &[2]any{x, x}
	}
	if only("enum") {
		ens := map[string]bool{}
		for _, m := range members {
			ens[py.Lower(pyStr(or(get(orD(get(m, "type")), "enum"), "")))] = true
		}
		if len(ens) == 1 {
			if a := settingAlts(members[0], enum); len(a) > 0 {
				return &a[0]
			}
			return nil
		}
	}
	return nil
}

// groupChanges – _group_changes: переворот группой значением alt меняет настройку записи s.
func groupChanges(s D, alt [2]any) bool {
	if a, ok := alt[1].(bool); ok {
		return (get(s, "cur") == true) != a
	}
	return py.Lower(pyStr(or(get(s, "cur"), ""))) != py.Lower(pyStr(alt[1]))
}

// ---------- параллельные прогоны ----------

// procs – config.PROCS or (ядер - 1).
func procs() int {
	if config.Procs != nil && *config.Procs != 0 {
		return *config.Procs
	}
	return max(runtime.NumCPU()-1, 1)
}

// parMap – _par_map: fn по номерам 0..n-1 параллельно (не больше procs) → результаты по порядку; исключение Python –
// nil (у дочернего процесса Python – тоже: дочерний упал, повтор здесь – тоже упал).
func parMap(n int, fn func(i int) D) []D {
	out := make([]D, n)
	if n == 0 {
		return out
	}
	one := func(i int) {
		if e := base.CatchAny(func() { out[i] = fn(i) }); e != nil {
			out[i] = nil
		}
	}
	if n < 2 {
		one(0)
		return out
	}
	jobs := max(1, min(n, procs()))
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			one(i)
		}()
	}
	wg.Wait()
	return out
}

// background – _background: fn() в фоне, пока вызывающий делает своё → wait(): результат; исключение – им же.
func background(fn func() D) func() D {
	var got D
	var err base.PyErr
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = base.CatchAny(func() { got = fn() })
	}()
	return func() D {
		<-done
		if err != nil {
			base.Rethrow(err)
		}
		return got
	}
}

// ---------- меню формы ----------

// menuItems – _menu_items: элементы в контекстных меню и подменю Form.xml: на форме их не видно.
func menuItems(xml string) map[string]bool {
	out := map[string]bool{}
	root, err := etree.FromText(xml)
	if err != nil {
		if py.TypeOf(err) == "ParseError" {
			return out
		}
		raise(err)
	}
	for el := range root.Iter("") {
		tag := el.Tag[strings.LastIndexByte(el.Tag, '}')+1:]
		if tag == "ContextMenu" || tag == "Popup" {
			for x := range el.Iter("") {
				if n, ok := x.Get("name"); ok && n != "" && x != el {
					out[n] = true
				}
			}
		}
	}
	return out
}

// ResetCanvas – кеши процесса мастера пустые (стенд: вход не зависит от того, что собиралось до него): выученное
// прогонами, вердикты переворотов, снимки форм записей и владельцев, производный кеш исполнения, контексты
// редакторов наборов, значки коллекций.
func ResetCanvas() {
	learnMu.Lock()
	learnedDerived, learnedMovDerived = map[string]map[string]bool{}, map[string]map[string]bool{}
	learnedDemand, learnedWhole, learnedRefs = py.NewDict[string, any](), py.NewDict[string, any](),
		py.NewDict[string, any]()
	verdictsOf = py.NewDict[string, D]()
	learnMu.Unlock()
	recordMu.Lock()
	clear(recordForms)
	recordMu.Unlock()
	editorsMu.Lock()
	clear(editors)
	clear(ownerForms)
	editorsMu.Unlock()
	memoMu.Lock()
	clear(memoMem)
	memoMu.Unlock()
	editorMu.Lock()
	editorCtxs = py.NewDict[string, *editorCtx]()
	editorMu.Unlock()
	iconsMu.Lock()
	clear(iconsMemo)
	iconsMu.Unlock()
}
