// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/forms/canvas.py
//
// Сборка холста «Формы» из нескольких форм: новые (FormSpec) и доработанные (как есть + патч). Форма «как есть»
// собирается с тем, что платформа делает сама (Platform): опции, скрытое у пользователя, код при открытии (formcode:
// форма нового объекта, поверх – data формы), подписи, ширины. Значения опций – из продукта (снимок инфобазы, профиль
// конфигурации), поверх них – functional_options холста. Входы формы (что код прочитал) – FormInputs.
//
// Дочерние процессы Python (fork: _child, _background, _par_map) – горутины: результат тот же, изменения состояния
// процесса в дочернем Python теряет, в Go – кеши процесса (у них ключ – всё, от чего зависит значение).
package forms

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// FormWidth – FORM_WIDTH: ширина формы на холсте по умолчанию (CompileForm).
const FormWidth = 1160

const canvasGap = 80

// ResultWindowH – RESULT_WINDOW_H: высота окна формы отчёта с результатом, px (у сверки – высота кадра).
const ResultWindowH = 800

// лист, который код не вычислил (данные базы, вызов вне бюджета): поле – в состоянии «не сформирован», как у 1С до
// формирования; почему примера нет – говорит мастер (report.sample = "failed"), не надпись на форме
const (
	NotComputed      = "Отчет не сформирован."
	NotComputedPress = `Отчет не сформирован. Нажмите "%s" для получения отчета.`
	NotComputedPrint = "Печатная форма не сформирована."
	// SheetUnknown – лист, который код вывел по неизвестному результату компоновки: не досчитан
	SheetUnknown = "Данные мастер ещё не разобрал"
)

// ---------- конфигурации процесса ----------

type canvasRepoKey struct {
	name    string
	refresh bool
}

var (
	canvasMu    sync.Mutex
	canvasRepos = map[canvasRepoKey]*source.Repo{}
	// OpenRepo – Repo(name, refresh=...): сервис и стенд подменяют (стенд – корпус без сети).
	OpenRepo = source.New
)

// CanvasRepo – _repo: одна конфигурация на процесс: коммит графа и значения опций запрашиваются один раз на холст.
// Сервис переходит на новый коммит графа сам, между сборками, – поэтому в ключах кешей процесса коммит (rkey).
func CanvasRepo(name string, refresh bool) *source.Repo {
	canvasMu.Lock()
	defer canvasMu.Unlock()
	k := canvasRepoKey{name, refresh}
	if r, ok := canvasRepos[k]; ok {
		return r
	}
	r := must(OpenRepo(name, refresh))
	canvasRepos[k] = r
	return r
}

// SetCanvasRepo – canvas._REPOS[(name, refresh)] = r (сервис: новый коммит графа; стенд: корпус).
func SetCanvasRepo(name string, refresh bool, r *source.Repo) {
	canvasMu.Lock()
	defer canvasMu.Unlock()
	if r == nil {
		delete(canvasRepos, canvasRepoKey{name, refresh})
		return
	}
	canvasRepos[canvasRepoKey{name, refresh}] = r
}

// CanvasRepoGet – canvas._REPOS.get((name, refresh)) | nil.
func CanvasRepoGet(name string, refresh bool) *source.Repo {
	canvasMu.Lock()
	defer canvasMu.Unlock()
	return canvasRepos[canvasRepoKey{name, refresh}]
}

// CanvasRepoNames – конфигурации процесса без refresh: {имя: коммит}.
func CanvasRepoNames() map[string]string {
	canvasMu.Lock()
	defer canvasMu.Unlock()
	out := map[string]string{}
	for k, r := range canvasRepos {
		if !k.refresh {
			out[k.name] = r.Sha
		}
	}
	return out
}

// rkey – _rkey: конфигурация и коммит графа – в ключе кеша процесса.
func rkey(repo *source.Repo) string { return repo.Name + "@" + repo.Sha }

var (
	reSessDot = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4})`, 0)
	reSessISO = pyre.MustCompile(`(\d{4})-(\d\d)-(\d\d)`, 0)
)

// SessionDateOf – session_date: дата сеанса сценария «ДД.ММ.ГГГГ» или «ГГГГ-ММ-ДД[Tчч:мм:сс]» → Date (начало дня);
// иначе nil.
func SessionDateOf(text any) *base.Date {
	t := ""
	if truthy(text) {
		t = pyStr(text)
	}
	t = py.Strip(t)
	m := reSessDot.FullMatch(t)
	if m == nil {
		m = reSessISO.Match(t)
	}
	if m == nil {
		return nil
	}
	y, mo, d := m.Group(1), m.Group(2), m.Group(3)
	if strings.Contains(t, ".") {
		y, mo, d = m.Group(3), m.Group(2), m.Group(1)
	}
	return &base.Date{S: y + mo + d + "000000"}
}

// ---------- форма холста ----------

// canvasRef – эталон form-shot (shot.load_reference): документ, режим, каталог базы кадров.
type canvasRef struct {
	doc       D
	mode, dir string
}

// cform – аргументы формы, которые canvas.py передаёт из функции в функцию: конфигурация, Form.xml (base_xml – XML
// основной конфигурации у формы из расширения, hasBase=false – None), метаданные, модули, Platform, форма холста f,
// эталон, каталог модулей, дата сеанса.
type cform struct {
	repo     *source.Repo
	xml      string
	baseXML  string
	hasBase  bool
	meta     *rt.Meta
	modules  []source.Module
	platform *Platform
	f        D
	ref      *canvasRef
	catalog  *source.Catalog
	sdate    *base.Date
	cells    *CellsBox // CELLS_RUN: nil – не режим ячеек
}

// withF – та же форма с другим f.
func (c *cform) withF(f D) *cform {
	x := *c
	x.f = f
	return &x
}

func (c *cform) baseXMLArg() string {
	if c.hasBase {
		return c.baseXML
	}
	return ""
}

func moduleTexts(ms []source.Module) []base.ModuleText {
	out := make([]base.ModuleText, len(ms))
	for i, x := range ms {
		out[i] = base.ModuleText{Origin: x.From, Text: x.Text}
	}
	return out
}

// repoLoader – repo.module_texts для formcode: сбой чтения – исключение.
func repoLoader(repo *source.Repo) rt.Loader {
	return func(kind, typ, name string) []base.ModuleText {
		ms, err := repo.ModuleTexts(kind, typ, name)
		if err != nil {
			formcode.Throw(err)
		}
		return moduleTexts(ms)
	}
}

// EnumValuesOf – _enum_values: [(имя, синоним)] значений перечисления – конфигурация и расширения.
func EnumValuesOf(repo *source.Repo, name string) [][2]string {
	return must(meta.EnumValueNames(must(repo.EnumXMLs(name))))
}

// enumMemo – lru_cache(None)(lambda n: _enum_values(repo, n)): исключение не запоминается.
func enumMemo(repo *source.Repo) func(string) [][2]string {
	var mu sync.Mutex
	got := map[string][][2]string{}
	return func(n string) [][2]string {
		mu.Lock()
		v, ok := got[n]
		mu.Unlock()
		if ok {
			return v
		}
		v = EnumValuesOf(repo, n)
		mu.Lock()
		got[n] = v
		mu.Unlock()
		return v
	}
}

// excText – str(e) исключения Python.
func excText(err base.PyErr) string {
	if x, ok := err.(*py.Exc); ok {
		return x.Msg
	}
	if x, ok := err.(*source.SourceError); ok {
		return x.Msg
	}
	return err.Error()
}

// safe0 – _safe(fn, default): исключение Python – default.
func safe0[T any](fn func() T, dflt T) (out T) {
	if err := base.CatchAny(func() { out = fn() }); err != nil {
		return dflt
	}
	return out
}

// ---------- значения холста → исполнитель ----------

// rtIn – значение JSON холста (D, L, int) → значение исполнителя (rt.Dict, []any, int64); значения исполнителя –
// как есть (новые словари и списки – копии).
func rtIn(v any) any {
	switch x := v.(type) {
	case D:
		if x == nil {
			return nil
		}
		out := rt.NewDict()
		for k, e := range x.All() {
			out.Set(k, rtIn(e))
		}
		return out
	case L:
		if x == nil {
			return nil
		}
		out := make([]any, len(*x))
		for i, e := range *x {
			out[i] = rtIn(e)
		}
		return out
	case Tuple:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rtIn(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rtIn(e)
		}
		return out
	case int:
		return int64(x)
	}
	return v
}

// rtDictIn – rtIn словаря; не словарь – nil (None).
func rtDictIn(v any) *rt.Dict {
	d, _ := rtIn(v).(*rt.Dict)
	return d
}

// changesOf – changes формы холста ([[поле, значение]]) → rt.Change; nil – None.
func changesOf(v any) []rt.Change {
	if v == nil {
		return nil
	}
	out := []rt.Change{}
	for _, x := range items(v) {
		p := items(x)
		out = append(out, rt.Change{Key: pyStr(p[0]), Value: rtIn(p[1])})
	}
	return out
}

// composeReport – schema if f["compose"] and schema is not None else None: прогон мастера после открытия формирует
// отчёт по базе примера.
func composeReport(f D, schema *dcs.Schema) rt.DcsSchema {
	if truthy(get(f, "compose")) && schema != nil {
		return schema
	}
	return nil
}

// writeOf – _write_of: запись после открытия: "write": true – «Записать», "post" – у документа «Провести».
func writeOf(f D) rt.Mode {
	if pyEq(get(f, "write"), "post") {
		return "post"
	}
	if truthy(get(f, "write")) {
		return "true"
	}
	return ""
}

// reactOf – _react_of: реакции полей после записи: true – все поля, список – только эти.
func reactOf(f D) any {
	r := get(f, "react")
	switch x := r.(type) {
	case L, Tuple, []any:
		return rtIn(x)
	case D:
		return rtIn(x)
	}
	return truthy(r)
}

// reuseOf – _reuse_of: общий модуль → повторное использование возвращаемых значений; не прочитали – нет.
func reuseOf(repo *source.Repo) func(string) bool {
	var mu sync.Mutex
	got := map[string]bool{}
	return func(name string) bool {
		mu.Lock()
		v, ok := got[name]
		mu.Unlock()
		if ok {
			return v
		}
		v, err := repo.ModuleReuse(name)
		if err != nil {
			v = false
		}
		mu.Lock()
		got[name] = v
		mu.Unlock()
		return v
	}
}

// predefinedOf – _predefined_of: предопределённые элементы для обычного прогона: выгрузка не ответила – нет.
func predefinedOf(repo *source.Repo) rt.PredefinedFn {
	return func(kind, name string) []source.Predef {
		ps, err := repo.Predefined(kind, name)
		if err != nil {
			return []source.Predef{}
		}
		return ps
	}
}

// safeTypes – _safe_types: типы константы из выгрузки; сервис не ответил – типов нет.
func safeTypes(repo *source.Repo) func(string) []string {
	return func(name string) []string {
		ts, err := repo.ConstantTypes(name)
		if err != nil {
			return []string{}
		}
		return ts
	}
}

// need – _need: текста нет – ValueError.
func need(text string, ok bool, what string) string {
	if !ok {
		py.Throw("ValueError", "не найдено в исходниках: "+what)
	}
	return text
}

// ---------- сборка формы «как есть» ----------

// ResolveBase – resolve_base: {"base": "Документ.X", "form": "Y", "data", "existing", "rights", ...} → FormSpec «как
// есть» с тем, что платформа делает сама, + подсказки. fo – значения функциональных опций сценария поверх продукта;
// inputs – в него кладутся входы формы (FormInputs); state – итог исполнения кода формы (formcode.run).
func ResolveBase(f D, repoName string, refresh bool, fo D, inputs D, state D) (D, []string) {
	return resolveBase(f, repoName, refresh, fo, inputs, state, nil)
}

// resolveBase – resolve_base; cells – коробка режима ячеек (CELLS_RUN), nil – не режим ячеек.
func resolveBase(f D, repoName string, refresh bool, fo D, inputs D, state D, cells *CellsBox) (D, []string) {
	if repoName == "" {
		py.Throw("ValueError", "для формы с base нужен repo (repository_id) в спецификации холста")
	}
	repo := CanvasRepo(repoName, refresh)
	t, name, formp, err := source.ParseObject(strOf(idx(f, "base")))
	if err != nil {
		raise(err)
	}
	form := ""
	if formp != nil {
		form = *formp
	}
	var ref *canvasRef
	if truthy(get(f, "shot")) {
		doc, mode, dir := LoadReference(strOf(get(f, "shot")))
		ref = &canvasRef{doc, mode, dir}
	}
	if ref != nil && FormOf(ref.doc) != "" {
		parts := strings.Split(BaseOf(ref.doc), ".")
		if len(parts) < 2 {
			py.Throw("IndexError", "list index out of range")
		}
		if parts[1] != name {
			py.Throw("ValueError", "эталон "+pyStr(idx(f, "shot"))+" снят с формы "+pyStr(idx(ref.doc, "form"))+
				", а не "+pyStr(idx(f, "base")))
		}
		form = strOf(or(get(f, "form"), FormOf(ref.doc)))
	}
	if truthy(get(f, "form")) {
		form = strOf(get(f, "form"))
	}
	objXML, ok := must2(repo.ObjectXML(t, name))
	objXML = need(objXML, ok, t+"."+name)
	extXML := must(repo.ObjectXMLExt(t, name))
	m := must(meta.MergeMeta(must(meta.LoadMeta(objXML)), extXML))
	var code *rt.Code
	if base.Ext {
		code = extCodeOf(get(f, "code"))
	}
	var xml, origin string
	var hasXML bool
	if code != nil {
		form = ""
		xml, origin, hasXML = formcode.CodeForm(t, metaName(m)), "платформа", true
	} else {
		if form == "" {
			form = must(repo.DefaultForm(t, m.Defaults))
		}
		if form == "" {
			fs := make([]string, len(m.Forms))
			for i, x := range m.Forms {
				fs[i] = x
			}
			py.Throw("ValueError", t+"."+name+": не указана форма и нет формы по умолчанию; формы: "+strings.Join(fs, ", "))
		}
		xml, origin, hasXML = must3(repo.FormXML(t, name, form))
	}
	rm := &rt.Meta{Meta: m, Form: form}
	texts := []string{objXML, xml}
	for _, x := range extXML {
		texts = append(texts, x.Text)
	}
	if err := repo.PrefetchDefinedTypes(texts...); err != nil {
		raise(err)
	}
	must(meta.ExpandDefinedTypes(m, repo.DefinedType))
	var modules []source.Module
	baseXML, hasBase := "", false
	if code == nil {
		modules = must(repo.FormModules(t, name, form))
		if origin != "конфигурация" {
			baseXML, hasBase = must2(repo.FormXMLBase(t, name, form))
		}
	}
	var foIndex *source.FOIndex
	foError := ""
	if e := base.CatchAny(func() { foIndex = must(repo.FunctionalOptions()) }); e != nil {
		foIndex, foError = nil, excText(e)
	} else {
		// опции состава реквизитов объекта: реквизит, у которого выключены все опции, платформа не проверяет на
		// заполнение (Engine.write_object); табличная часть – «имя», её колонка – «имя.колонка»
		by := foIndex.ByObject
		if by == nil {
			by = py.NewDict[string, []string]()
		}
		pref := t + "." + metaName(m)
		af := py.NewDict[string, []string]()
		for n := range m.Attrs.All() {
			if lst, _ := by.Get(pref + ".Attribute." + n); len(lst) > 0 {
				af.Set(py.Lower(n), lst)
			}
		}
		if m.TS != nil {
			for tn, tm := range m.TS.All() {
				if lst, _ := by.Get(pref + ".TabularSection." + tn); len(lst) > 0 {
					af.Set(py.Lower(tn), lst)
				}
				if tm.Cols != nil {
					for c := range tm.Cols.All() {
						if lst, _ := by.Get(pref + ".TabularSection." + tn + ".Attribute." + c); len(lst) > 0 {
							af.Set(py.Lower(tn+"."+c), lst)
						}
					}
				}
			}
		}
		rm.AttrFo = af
	}
	fov := must(repo.FOValues())
	values, sources := dictAny(fov.Values), dictAny(fov.Sources)
	values, sources = extBaseFo(f, values, sources) // сверх оракула: опции из базы клиента
	foNotes := slices.Clone(fov.Notes)
	xml = need(xml, hasXML, t+"."+name+".Form."+form)
	if source.CommonForm(form) != "" {
		xml = BindCommonForm(xml, t, name)
	}
	var hintsShot []string
	var si D
	if ref != nil {
		// входы эталона form-shot – под явными входами холста и формы: опции базы, права, режим, данные, ширина
		si = ScenarioInputs(ref.doc, ref.mode, ref.dir, xml, m)
		ownRights := f.Has("rights")
		ownData := orD(get(f, "data"))
		head := newD()
		for _, k := range []string{"existing", "rights"} {
			if si.Has(k) {
				head.Set(k, idx(si, k))
			}
		}
		f = merge(head, f, newD("data", merge(asD(idx(si, "data")), ownData)))
		values = merge(values, asD(idx(si, "fo")))
		fs := getOr(si, "fo_source", "эталон")
		for _, k := range asD(idx(si, "fo")).Keys() {
			sources.Set(k, fs)
		}
		sources = dcopy(sources)
		run := filepath.Dir(resolvePath(strOf(idx(f, "shot"))))
		pf := filepath.Join(run, ref.mode+".params.json")
		fromFile := !f.Has("params") && exists(pf)
		if fromFile {
			// параметры открытия формы кадра (форма печати: менеджер печати, имена макетов, ссылки) – рядом с кадром
			f = with(f, "params", jsonFile(pf))
		}
		df := filepath.Join(run, ref.mode+".data.json")
		dfOK := exists(df)
		if dfOK {
			// данные базы кадра, которые решают вывод (константы: «Константы.X»), – под явными данными холста
			f = with(f, "data", merge(asD(idx(si, "data")), asD(jsonFile(df)), ownData))
		}
		h := "входы из эталона " + ref.mode + " (" + pyStr(idx(f, "shot")) + "): опций базы " +
			itoa(asD(idx(si, "fo")).Len()) + ", данных " + itoa(asD(idx(si, "data")).Len())
		if truthy(get(f, "existing")) {
			h += ", записанный объект"
		}
		if !ownRights {
			h += ", права – полные"
		}
		hintsShot = append([]string{h}, strsOf(idx(si, "notes"))...)
		if fromFile {
			hintsShot = append(hintsShot, "параметры открытия формы – из "+filepath.Base(pf))
		}
		if dfOK {
			hintsShot = append(hintsShot, "данные базы кадра – из "+filepath.Base(df))
		}
	}
	if fo != nil {
		sources = dcopy(sources)
		for _, k := range fo.Keys() {
			sources.Set(k, "задана в холсте")
		}
	}
	descLen := newD()
	if e := base.CatchAny(func() {
		for k, v := range must(repo.DescriptionLengths()).All() {
			descLen.Set(k, v)
		}
	}); e != nil {
		descLen = newD() // без длин наименований поля ссылок – ширины 40 символов
	}
	picture := pictureMemo(repo)
	var iconMu sync.Mutex
	iconMemo := map[string]any{}
	platform := NewPlatform(PlatformOpts{FoIndex: foIndex, FoValues: merge(values, fo), FetchDefined: repo.DefinedType,
		FoSources: sources, DescLen: descLen, PicturePNG: picture,
		PictureIcon: func(n string) any {
			iconMu.Lock()
			v, ok := iconMemo[n]
			iconMu.Unlock()
			if ok {
				return v
			}
			var got any
			if i, ok := Nearest(picture(n)); ok {
				got = i
			}
			iconMu.Lock()
			iconMemo[n] = got
			iconMu.Unlock()
			return got
		}})
	var catalog *source.Catalog
	var hintsCatalog []string
	if e := base.CatchAny(func() { catalog = must(repo.Catalog()) }); e != nil {
		catalog = nil
		hintsCatalog = []string{"другие модули не исполнены: каталог модулей не получен (" + excText(e) + ")"}
	}
	var schema *dcs.Schema
	if t == "Report" {
		if e := base.CatchAny(func() { schema = must(dcs.Load(repo, t, name, objXML)) }); e != nil {
			schema = nil
			hintsCatalog = append(hintsCatalog, "основная схема отчёта не прочитана: "+excText(e))
		}
	}
	if truthy(get(f, "params")) {
		// параметры открытия формы холста (форма печати: менеджер печати, имена макетов, ссылки на объекты, параметры
		// печати): как данные сценария «Параметры.X»; «ref:Тип.Имя» – ссылка на объект (в примере – пример №1)
		pd := newD()
		for k, v := range asD(idx(f, "params")).All() {
			pd.Set("Параметры."+k, v)
		}
		f = with(f, "data", merge(orD(get(f, "data")), pd))
	}
	sdateText := get(f, "session_date")
	if !truthy(sdateText) && ref != nil {
		sdateText = get(si, "session_date")
	}
	sdate := SessionDateOf(sdateText)
	if truthy(sdateText) && sdate == nil {
		hintsCatalog = append(hintsCatalog, "дата сеанса не разобрана: "+pyRepr(sdateText)+" (ДД.ММ.ГГГГ или ГГГГ-ММ-ДД)")
	}
	c := &cform{repo: repo, xml: xml, baseXML: baseXML, hasBase: hasBase, meta: rm, modules: modules,
		platform: platform, f: f, ref: ref, catalog: catalog, sdate: sdate, cells: cells}
	// мастер: прогон примера с источниками (wizardSample) – в фоне, пока идёт обычный прогон
	var sampleOpen func() D
	if get(f, "sample_data") != nil {
		sampleOpen = background(func() D { return c.sampleOpen(nil, nil, nil) })
	}
	runOnce := func(mv *rt.Movements) D {
		var report rt.DcsSchema
		if schema != nil {
			report = schema
		}
		res := formcode.Run(formcode.Args{Modules: moduleTexts(modules), XML: xml, BaseXML: c.baseXMLArg(), Meta: rm,
			FoOn: platform.foOn, Data: rtDictIn(get(f, "data")), EnumValues: func(n string) [][2]string {
				return EnumValuesOf(repo, n)
			}, Fix: formcode.Fixer(platform.Fix), Existing: truthy(get(f, "existing")), Loader: repoLoader(repo),
			Catalog: catalog, Rights: rtDictIn(get(f, "rights")), UnknownRest: ref != nil, Report: report,
			Session: sessionOf(repo, f), SessionDate: sdate, Trace: truthy(get(f, "trace")),
			Write: writeOf(f), Flow: truthy(get(f, "flow")), Changes: changesOf(get(f, "change")),
			Reuse: reuseOf(repo), React: reactOf(f), Movements: mv, Predefined: predefinedOf(repo),
			Make: rtDictIn(get(f, "make")), Code: code})
		return res
	}
	// движения при проведении (f["movements"]): кеши, которые 1С считает сама, – выученные прошлыми прогонами; новый
	// кеш, прочитанный до записи, – прогон заново (код читал кеш базы, а не считал его)
	var mv *rt.Movements
	if truthy(get(f, "movements")) {
		mv = &rt.Movements{MetaOf: dcs.MetaReader(repo), Derived: movDerivedOf(repo)}
		if a, ok := get(f, "assume").(D); ok && a != nil {
			mv.Assume = rtDictIn(a)
			mv.ConstTypes = safeTypes(repo)
		}
		if base.Ext && truthy(get(f, "own_doc")) {
			mv.Own = true // перепроведение документа базы (engine repost): rt.Movements.Own
		}
		switch b := get(f, "base_rows").(type) {
		case *rt.BaseData: // данные базы прогона (engine repost --base): rt/ext_base_rows.go
			if base.Ext {
				mv.Base = b
			}
		case D:
			if base.Ext && b != nil {
				mv.Base = rt.NewBaseData(rtDictIn(b))
			}
		}
		if base.Ext && mv.Base != nil {
			mv.FoStore = foStoreOf(repo)    // опции с параметрами по данным базы: rt/ext_fo_params.go
			mv.RegRecs = regRecordsOf(repo) // Метаданные.Документы и Движения документов: rt/ext_meta_coll.go
		}
		if in := get(f, "input"); truthy(in) {
			if s, ok := in.(string); ok {
				mv.Input = rt.Mode(s)
			} else {
				mv.Input = "true"
			}
		}
	}
	platform.State = runOnce(mv)
	if mv != nil && learnMovDerived(repo, platform.State) {
		mv2 := *mv
		mv2.Derived = movDerivedOf(repo)
		platform.State = runOnce(&mv2)
	}
	c.paramsSample(t)
	if truthy(get(f, "sample_trace")) && state != nil {
		// сводка и объяснение полей по базе мастера: прогон примера (данные базы предлагает мастер) с журналом этапов
		state.Set("sample_run", c.sampleRun(sampleOpts{press: get(f, "steps"),
			sources: dcopy(orDict(get(f, "sources"))), sets: get(f, "sample_records"), trace: true,
			flow: truthy(get(f, "flow")), write: writeOf(f), minimal: true, changes: get(f, "change"),
			movements: mv, strict: pyEq(get(f, "sample"), "strict"), report: composeReport(f, schema)}))
	}
	// видимость, которую решают неизвестные данные (вызовы других модулей, данные базы), – задана явно (мастер:
	// ответы vis:): ставится как решение кода; список до ответов – data_decided, чтобы вопрос остался в мастере
	st := platform.State
	st.Set("data_decided", lOf(items(or(get(st, "unknown"), newL()))))
	if sampleOpen != nil {
		S := sampleOpen()
		learnDemand(repo, f, S)
		if learnDerived(repo, S) {
			// код прочитал кеш, который пишет сам, до того как записал: в примере кеш пуст – прогон примера заново
			S = c.sampleOpen(nil, nil, nil)
		}
		refused := false
		for _, n := range items(or(get(st, "notes"), newL())) {
			if s, ok := n.(string); ok && strings.HasPrefix(s, "форма не открывается") {
				refused = true
				break
			}
		}
		if !refused {
			// мастер: чего код не вычислил без базы, решают данные примера – заданные и придуманные; форма, которая
			// так не открывается, – без них: мастер подберёт параметры открытия и соберёт заново
			c.wizardSample(S)
			if truthy(get(f, "steps")) {
				hintsCatalog = append(hintsCatalog, c.pressSample(S)...)
			}
		}
	}
	decided := items(idx(st, "data_decided"))
	vis := newD()
	for k, v := range orD(get(f, "visible")).All() {
		if slices.ContainsFunc(decided, func(x any) bool { return pyEq(x, k) }) {
			vis.Set(k, truthy(v))
		}
	}
	if vis.Len() > 0 {
		st.Set("visible", merge(orD(get(st, "visible")), vis))
		why := merge(orD(get(st, "why")))
		for _, k := range vis.Keys() {
			why.Set(k, "решают данные базы – задано в мастере")
		}
		st.Set("why", why)
		st.Set("unknown", keepNot(items(or(get(st, "unknown"), newL())), vis))
	}
	tree := orD(get(platform.State, "tree"))
	spec := FormToSpec(ApplyTree(xml, tree), m, platform)
	if get(st, "press_tables") != nil {
		hintsCatalog = append(hintsCatalog, pressRows(spec, platform, dynamicLists(xml))...)
	}
	if ref != nil && !f.Has("width") && truthy(get(si, "width")) {
		spec.Set("width", idx(si, "width")) // ширина кадра эталона – для сверки раскладки
	}
	if ref != nil && truthy(get(si, "height")) {
		spec.Set("height", idx(si, "height")) // высота окна кадра: поле документа тянется до неё (CompileForm)
	}
	if schema != nil {
		hintsCatalog = append(hintsCatalog, c.reportResult(spec, schema, orD(platform.State), [2]string{t, name})...)
		if rep, ok := get(platform.State, "report").(D); ok && rep != nil {
			rep.Set("result_field", resultFieldOrNil(xml))
		}
	} else {
		hintsCatalog = append(hintsCatalog, c.templateResult(t, ApplyTree(xml, tree), spec)...)
	}
	if sdate != nil {
		h := "дата сеанса: " + sdate.S[6:8] + "." + sdate.S[4:6] + "." + sdate.S[:4]
		if !truthy(get(f, "session_date")) {
			h += " (день прогона эталона)"
		}
		hintsShot = append(hintsShot, h)
	}
	hints := slices.Clone(hintsShot)
	if code == nil && origin != "конфигурация" {
		hints = append(hints, "форма конфигурации с изменениями: "+origin)
	}
	hints = append(hints, platform.Report()...)
	if foError != "" {
		hints = append(hints, "индекс опций не получен: "+foError)
	}
	hints = append(hints, foNotes...)
	hints = append(hints, hintsCatalog...)
	hints = append(hints, treeHints(tree)...)
	var added []string
	for _, r := range items(get(tree, "add")) {
		added = append(added, py.Lower(strOf(idx(r, "name"))))
	}
	var all []string
	for _, x := range modules {
		all = append(all, x.Text)
	}
	for _, h := range DynamicHints(strings.Join(all, "\n")) {
		_, rest, ok := strings.Cut(h, "«")
		if !ok {
			py.Throw("IndexError", "list index out of range")
		}
		key := py.Lower(strings.TrimRight(rest, "»"))
		if !slices.ContainsFunc(added, func(a string) bool { return strings.HasPrefix(a, key) }) {
			hints = append(hints, h)
		}
	}
	if inputs != nil {
		for k, v := range FormInputs(repo, platform, f, spec).All() {
			inputs.Set(k, v)
		}
	}
	if state != nil {
		for k, v := range orD(platform.State).All() {
			state.Set(k, v)
		}
	}
	return spec, hints
}

// metaName – meta["name"] в f-строке: None – «None».
func metaName(m *meta.Meta) string {
	if m.Name == meta.NoName {
		return "None"
	}
	return m.Name
}

// dictAny – словарь значений опций → D (копия).
func dictAny(d *py.Dict[string, any]) D {
	out := newD()
	if d != nil {
		for k, v := range d.All() {
			out.Set(k, v)
		}
	}
	return out
}

// keepNot – [n for n in xs if n not in d].
func keepNot(xs []any, d D) L {
	out := newL()
	for _, n := range xs {
		if s, ok := n.(string); ok && d.Has(s) {
			continue
		}
		out.Append(n)
	}
	return out
}

// exists – Path(p).exists().
func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// jsonFile – json.loads(Path(p).read_text(encoding="utf-8")).
func jsonFile(p string) any {
	b, err := os.ReadFile(p)
	if err != nil {
		py.Throw("FileNotFoundError", err.Error())
	}
	v, err := loads(string(b))
	if err != nil {
		py.Throw("JSONDecodeError", err.Error())
	}
	return v
}

// pictureMemo – lru_cache(None)(repo.picture): сбой – исключение (не запоминается).
func pictureMemo(repo *source.Repo) func(string) []byte {
	var mu sync.Mutex
	got := map[string][]byte{}
	return func(n string) []byte {
		mu.Lock()
		b, ok := got[n]
		mu.Unlock()
		if ok {
			return b
		}
		b = must(repo.Picture(n))
		mu.Lock()
		got[n] = b
		mu.Unlock()
		return b
	}
}

var (
	reReportResult = pyre.MustCompile(`<ReportResult>([^<]+)</ReportResult>`, 0)
)

// resultField – _result_field: поле результата отчёта: реквизит результата – свойство формы ReportResult, поле
// табличного документа с этим путём к данным → имя поля ("" – None).
func resultField(xml string) string {
	m := reReportResult.Search(xml)
	if m == nil {
		return ""
	}
	rx := pyre.Cached(`<SpreadSheetDocumentField name="([^"]+)"[^>]*>\s*<DataPath>`+pyre.Escape(m.Group(1))+
		`</DataPath>`, 0)
	f := rx.Search(xml)
	if f == nil {
		return ""
	}
	return f.Group(1)
}

func resultFieldOrNil(xml string) any {
	if f := resultField(xml); f != "" {
		return f
	}
	return nil
}

// reportResult – _report_result: результат отчёта на СКД в поле документа: поле табличного документа с путём
// реквизита результата получает лист dcsresult по варианту, который загрузил исполнитель, и пользовательским
// настройкам его панели. Когда: у формы холста "report_result": "sample" (мастер), у сверки – эталон снят в режиме
// result. → строки отчёта.
func (c *cform) reportResult(spec D, schema *dcs.Schema, state D, obj [2]string) []string {
	want := get(c.f, "report_result")
	if want == nil && c.ref != nil {
		if c.ref.mode == "result" {
			want = "sample"
		}
	}
	if !pyEq(want, "sample") {
		return nil
	}
	field := resultField(c.xml)
	if field == "" {
		return []string{"результат отчёта не нарисован: у формы нет поля табличного документа с реквизитом результата " +
			"(ReportResult)"}
	}
	rep := orNew(get(state, "report"))
	rep.Set("sample", "failed") // мастер: пример не построен – поле как до формирования, мастер говорит почему
	var key *string
	if s, ok := get(rep, "variant").(string); ok {
		key = &s
	}
	variant := schema.Variant(key)
	if variant == nil {
		return []string{"результат отчёта не нарисован: вариант отчёта не вычислен"}
	}
	var memo D
	Walk(asL(or(get(spec, "body"), newL())), func(it D, _ L, _ int) {
		if memo == nil && pyEq(get(it, "name"), field) {
			memo = it
		}
	})
	if memo == nil {
		return []string{"результат отчёта не нарисован: поле " + field + " не на форме"}
	}
	rep.Set("sample", "built")
	users := map[string]*dcsresult.User{}
	for _, s := range items(get(rep, "settings")) {
		id := get(s, "id")
		if !truthy(id) {
			continue
		}
		users[pyStr(id)] = userOf(asD(s))
	}
	enum := enumMemo(c.repo)
	session := c.sdate
	if session == nil {
		session = today()
	}
	box := c.cells
	day := base.NewPyDT(atoi(session.S[:4]), atoi(session.S[4:6]), atoi(session.S[6:8]), 0, 0, 0)
	node, notes, fields := dcsresult.BuildFields(schema, variant, users, schema.MetaOf, enum, nil,
		dcsresult.ParamTextFn(session, enum), &day, nil)
	if box != nil {
		// режим ячеек (cells.build): лист СКД объясняется по схеме – поле ячейки, колонка запроса, источники
		o := ""
		if obj[0] != "" {
			o = obj[0] + "." + obj[1]
		}
		box.setDcs(field, &DcsBox{Schema: schema, Cells: fields, Variant: variant.Title, Object: o})
	}
	nd := nodeD(node)
	memo.Set("sheet", nd)
	memo.Delete("status") // сформированный отчёт – без надписи состояния
	// окно формы: отчёт заполняет его, как у 1С (поле результата тянется по высоте); у сверки – высота кадра
	spec.SetDefault("height", ResultWindowH)
	h := "результат отчёта – пример данных (вариант «" + variant.Title + "»): строк " + itoa(seqLen(idx(nd, "rows"))) +
		", колонок " + itoa(seqLen(idx(nd, "columns")))
	if c.sdate == nil {
		h += "; дата сеанса – сегодня"
	}
	out := []string{h}
	for _, n := range notes {
		out = append(out, "результат отчёта: "+n)
	}
	return out
}

// userOf – пользовательская настройка панели отчёта (report.settings) → dcsresult.User.
func userOf(s D) *dcsresult.User {
	u := &dcsresult.User{}
	if b, ok := get(s, "use").(bool); ok {
		u.Use = &b
	}
	if t, ok := get(orD(get(s, "value")), "text").(string); ok {
		u.Text = &t
	}
	return u
}

// nodeD – узел листа (dcsresult, mxl) → словарь, как у Python: через канонический JSON – в Canon узла срезы Go
// ([]int строк и колонок) и ячейки со своим Canon, а компилятор листа ждёт списки и словари.
func nodeD(node interface{ Canon() any }) D {
	return asD(FromJSON(must(canon.Parse(canon.Encode(node.Canon())))))
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// paramsSample – _params_sample: форма, открытая с параметрами (форма печати, отчёт из карточки объекта): её вид
// решает код открытия по параметрам. Прогон без примерных данных (records=False) сразу после обычного: видимость,
// которую обычный прогон не вычислил, а этот вычислил, – решение кода по параметрам, берётся из него.
func (c *cform) paramsSample(t string) {
	if t == "Report" || !truthy(get(c.f, "params")) || pyEq(get(c.f, "report_result"), "none") ||
		!hasSheetFields(c.xml) {
		return
	}
	state := c.sampleRun(sampleOpts{noRecords: true, changes: get(c.f, "change")})
	st := orNew(c.platform.State)
	unknown := map[string]bool{}
	for _, n := range items(get(state, "unknown")) {
		unknown[pyStr(n)] = true
	}
	known := newD()
	for n, v := range orD(get(state, "visible")).All() {
		if _, ok := v.(bool); ok && !unknown[n] {
			known.Set(n, v)
		}
	}
	var took []string
	for _, n := range items(get(st, "unknown")) {
		if s, ok := n.(string); ok && known.Has(s) {
			took = append(took, s)
		}
	}
	if len(took) == 0 {
		return
	}
	where := orD(get(state, "why"))
	vis := merge(orD(get(st, "visible")))
	why := merge(orD(get(st, "why")))
	for _, n := range took {
		vis.Set(n, idx(known, n))
		w := get(where, n)
		if !truthy(w) {
			w = "код открытия"
		}
		why.Set(n, "по параметрам открытия: "+pyStr(w))
	}
	st.Set("visible", vis)
	st.Set("why", why)
	tk := newD()
	for _, n := range took {
		tk.Set(n, true)
	}
	st.Set("unknown", keepNot(items(idx(st, "unknown")), tk))
}

// pressed – _PRESSED: что нажатие команды формы меняет у элементов, которые знает и прогон примера при открытии.
var pressedProps = []string{"visible", "title", "page", "switch", "collapsed"}

// pressSample – _press_sample: форма после нажатий аналитика (f["steps"]): прогон примера на тех же данных, что и
// открытие (S), где аналитик после открытия отмечает строки таблиц и нажимает команду. Что нажатия поменяли против
// открытия – решение кода нажатия: ставится поверх. → строки отчёта сборки.
func (c *cform) pressSample(S D) []string {
	steps := asD(idx(c.f, "steps"))
	P := c.sampleRun(sampleOpts{press: steps, sources: dcopy(orDict(get(c.f, "sample_data"))),
		sets: get(c.f, "sample_records"), changes: get(c.f, "change")})
	pressed := items(get(P, "pressed"))
	what := "«" + pyStr(idx(steps, "press")) + "»"
	if len(pressed) == 0 {
		ns := strsOf(get(P, "sample_notes"))
		if len(ns) == 0 {
			ns = []string{"кнопки нет на форме"}
		}
		return []string{"после нажатий: " + what + " не нажата – " + strings.Join(ns, "; ")}
	}
	st := c.platform.State
	why := newD()
	var movedVis []string
	for _, prop := range pressedProps {
		before, after := orD(get(S, prop)), orD(get(P, prop))
		moved := newD()
		for n, v := range after.All() {
			if v != nil && !pyEq(get(before, n), v) {
				moved.Set(n, v)
			}
		}
		if moved.Len() > 0 {
			st.Set(prop, merge(orD(get(st, prop)), moved))
			for _, n := range moved.Keys() {
				why.Set(n, "после нажатия "+what)
			}
			if prop == "visible" {
				movedVis = moved.Keys()
			}
		}
	}
	if len(movedVis) > 0 {
		w := merge(orD(get(st, "why")))
		mv := newD()
		for _, n := range movedVis {
			w.Set(n, idx(why, n))
			mv.Set(n, true)
		}
		st.Set("why", w)
		st.Set("unknown", keepNot(items(or(get(st, "unknown"), newL())), mv))
	}
	last := pressed[len(pressed)-1]
	st.Set("press_tables", or(get(last, "tables"), newL()))
	pl := newL()
	for _, r := range pressed {
		x := newD()
		for _, k := range []string{"press", "n", "created", "pages"} {
			x.Set(k, get(r, k))
		}
		pl.Append(x)
	}
	st.Set("pressed", pl)
	times := len(pressed)
	h := "после нажатий: " + what + " – " + itoa(times) + " раз(а) на данных примера"
	if want := num(idx(steps, "times")); float64(times) < want.V {
		h += " (просили " + pyStr(idx(steps, "times")) + ": дальше форма не менялась)"
	}
	h += "; поменялось у элементов: " + itoa(why.Len())
	out := []string{h}
	ns := strsOf(get(P, "sample_notes"))
	if len(ns) > 5 {
		ns = ns[:5]
	}
	for _, n := range ns {
		out = append(out, "после нажатий: "+n)
	}
	return out
}

var reDynList = pyre.MustCompile(`<Attribute name="([^"]+)"[^>]*>(?:(?!</Attribute>).)*?<v8:Type>cfg:DynamicList</v8:Type>`,
	pyre.S)

// dynamicLists – _dynamic_lists: реквизиты формы – динамические списки (имена в нижнем регистре).
func dynamicLists(xml string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reDynList.FindIter(xml) {
		out[py.Lower(m.Group(1))] = true
	}
	return out
}

// pressRows – _press_rows: строки таблиц формы после нажатий мастера (st["press_tables"]) → в таблицы FormSpec:
// таблица – по пути к данным, колонки – по своим путям (Platform.TablePaths); динамический список – строки, которые
// прочитал запрос списка; строки не вычислены – строка неизвестных значений («...»). → строки отчёта сборки.
func pressRows(spec D, platform *Platform, dynamic map[string]bool) []string {
	tables := newD()
	for _, t := range items(get(platform.State, "press_tables")) {
		tables.Set(py.Lower(strOf(or(get(t, "path"), ""))), t)
	}
	var out []string
	const unk = "\u2026"
	fill := func(it D, _ L, _ int) {
		if it == nil || !it.Has("table") {
			return
		}
		dp, paths := "", []any{}
		if tp := get(platform.TablePaths, pyStr(idx(it, "table"))); truthy(tp) {
			p := items(tp)
			dp, paths = strOf(p[0]), items(p[1])
		}
		var got D
		if dp != "" {
			got, _ = get(tables, py.Lower(dp)).(D)
		}
		dyn := dynamic[py.Lower(dp)]
		if dyn && len(paths) > 0 && !truthy(get(it, "rows")) && !truthy(got) {
			row := newL()
			for range paths {
				row.Append(unk)
			}
			it.Set("rows", newL(row))
			it.Set("visible_rows", 1)
			out = append(out, "после нажатий: строки динамического списка "+pyStr(idx(it, "table"))+" не вычислены")
			return
		}
		if !truthy(got) || len(paths) == 0 {
			return
		}
		// стандартные реквизиты Form.xml пишет английскими именами («Список.Number»), запрос и код – русскими
		std := func(k string) string {
			return base.Get(base.StdAlias, k, k)
		}
		cells := newD()
		for col, v := range orD(get(got, "cells")).All() {
			cells.Set(std(py.Lower(col)), v)
		}
		pre := py.Lower(dp) + "."
		vals := make([]any, len(paths))
		for i, p := range paths {
			cp := py.Lower(strOf(items(p)[0]))
			if strings.HasPrefix(cp, pre) {
				vals[i] = get(cells, std(cp[len(pre):]))
			}
		}
		n := 0
		for _, v := range vals {
			if truthy(v) {
				n = max(n, len(items(v)))
			}
		}
		cell := func(v any, flag bool) any {
			// как 1С: булево в колонке-флажке – флажок (отмечен – галочка), в поле – «Да» / «Нет»; неизвестное – «...»
			if b, ok := v.(bool); ok {
				if flag {
					if b {
						return "✓"
					}
					return ""
				}
				if b {
					return "Да"
				}
				return "Нет"
			}
			if v == nil {
				return unk
			}
			return v
		}
		rows := newL()
		for i := 0; i < n; i++ {
			row := newL()
			for j, v := range vals {
				flag := truthy(items(paths[j])[1])
				switch {
				case truthy(v) && i < len(items(v)):
					row.Append(cell(items(v)[i], flag))
				case dyn:
					row.Append(unk)
				default:
					row.Append("")
				}
			}
			rows.Append(row)
		}
		it.Set("rows", rows)
		it.Set("visible_rows", max(n, 1))
		if r := getOr(got, "rows", 0); num(r).V > float64(n) {
			out = append(out, "после нажатий: таблица "+pyStr(idx(it, "table"))+" – показаны "+itoa(n)+" строк из "+
				pyStr(idx(got, "rows")))
		}
	}
	Walk(asL(or(get(spec, "body"), newL())), fill)
	Walk(asL(or(get(spec, "footer"), newL())), fill)
	return out
}

// ---------- входы формы ----------

// FormInputs – form_inputs: входы формы для панели лаборатории: журнал исполнения кода (реквизиты, параметры, опции,
// права, константы, параметры сеанса, настройки, запросы) и опции элементов формы (Platform) с текущими значениями и
// источниками, значения перечислений, что сейчас скрыто и чья видимость не вычислена.
func FormInputs(repo *source.Repo, platform *Platform, f, spec D) D {
	state := orD(platform.State)
	inp := asD(deepcopy(orNew(get(state, "inputs"))))
	codeFo := newD()
	for _, r := range items(get(inp, "fo")) {
		codeFo.Set(pyStr(idx(r, "key")), r)
	}
	fos := []any{}
	for name, n := range platform.FoUsed.All() {
		r, _ := pop(codeFo, py.Lower(name)).(D)
		if !truthy(r) {
			r = newD("key", py.Lower(name), "name", name, "reads", 0, "cond", false, "forked", false, "places", newL(),
				"affects", newL())
		}
		r.Set("elements", n)
		names := strsOf(get(platform.FoItems, name))
		slices.Sort(names)
		r.Set("element_names", strs(slices.Compact(names)))
		fos = append(fos, r)
	}
	all := append(slices.Clone(fos), codeFo.Values()...)
	for _, r := range all {
		nm := pyStr(idx(r, "name"))
		src := get(platform.FoSources, nm)
		if !truthy(src) {
			src = "не задана"
		}
		asD(r).Set("value", platform.foOn(nm))
		asD(r).Set("source", src)
	}
	inp.Set("fo", lOf(all))
	if rep := get(state, "report"); truthy(rep) {
		// форма отчёта: вариант (вопрос мастера) и быстрые настройки варианта (значения – в «Значения полей»)
		r := newD()
		for _, k := range []string{"variant", "variants", "title_from_schema", "panel", "result_field", "template", "sample"} {
			r.Set(k, get(rep, k))
		}
		inp.Set("report", r)
		inp.Set("settings", deepcopy(or(get(rep, "settings"), newL())))
	}
	var typed []D
	for _, k := range []string{"attrs", "params", "settings"} {
		for _, r := range items(get(inp, k)) {
			if pyEq(get(orD(get(r, "type")), "kind"), "enum") {
				typed = append(typed, asD(r))
			}
		}
	}
	var names []string
	for _, r := range typed {
		names = append(names, pyStr(idx(idx(r, "type"), "enum")))
	}
	slices.Sort(names)
	names = slices.Compact(names)
	values := map[string][][2]string{}
	parN(len(names), func(i int) {
		v := safe0(func() [][2]string { return EnumValuesOf(repo, names[i]) }, [][2]string{})
		valuesMu.Lock()
		values[names[i]] = v
		valuesMu.Unlock()
	})
	for _, r := range typed {
		vals := values[pyStr(idx(idx(r, "type"), "enum"))]
		vl := newL()
		for _, x := range vals {
			vl.Append(newL(nameOrNone(x[0]), x[1]))
		}
		asD(idx(r, "type")).Set("values", vl)
		cur := get(orD(get(r, "value")), "v")
		if cs, ok := cur.(string); ok {
			for _, x := range vals {
				if lowerName(x[0]) == cs {
					text := x[1]
					if text == "" {
						text = x[0]
					}
					r.Set("value", newD("text", text, "v", x[0]))
					break
				}
			}
		}
	}
	mode := items(or(pop(inp, "mode"), newL()))
	props := newD()
	for _, r := range mode {
		for n, ps := range orD(get(r, "props")).All() {
			s := orD(props.SetDefault(n, newD()))
			for _, p := range items(ps) {
				s.Set(pyStr(p), true)
			}
		}
	}
	reads, forked := 0, false
	aff := map[string]bool{}
	for _, r := range mode {
		reads += int(num(idx(r, "reads")).V)
		forked = forked || truthy(idx(r, "forked"))
		for _, a := range items(idx(r, "affects")) {
			aff[pyStr(a)] = true
		}
	}
	affects := make([]string, 0, len(aff))
	for a := range aff {
		affects = append(affects, a)
	}
	slices.Sort(affects)
	md := newD("applicable", truthy(pop(inp, "object_form")), "existing", truthy(pop(inp, "existing")), "reads", reads,
		"forked", forked, "affects", strs(affects))
	if props.Len() > 0 {
		pd := newD()
		for n, ps := range props.All() {
			k := asD(ps).Keys()
			slices.Sort(k)
			pd.Set(n, strs(k))
		}
		md.Set("props", pd)
	}
	inp.Set("mode", md)
	inp.Set("width", newD("value", get(f, "width"), "default", FormWidth))
	var hidden []string
	for _, h := range items(getOr(spec, "auto_hidden", newL())) {
		hidden = append(hidden, pyStr(idx(h, "name")))
	}
	slices.Sort(hidden)
	inp.Set("hidden", strs(hidden))
	inp.Set("unknown", lOf(items(or(get(state, "unknown"), newL()))))
	dd := get(state, "data_decided")
	if !truthy(dd) {
		dd = idx(inp, "unknown")
	}
	inp.Set("data_decided", lOf(items(dd))) // и те, что задал ответ (vis:)
	// что код и условное оформление решили у элементов из того, что рисует редактор
	dec := newD()
	for _, k := range []string{"visible", "title", "page", "switch", "collapsed", "text"} {
		ks := orD(get(state, k)).Keys()
		slices.Sort(ks)
		dec.Set(k, strs(ks))
	}
	inp.Set("decided", dec)
	// списки опций элементов со значениями (Platform.FoLists): элемент скрыт, если в каком-то списке выключены все
	fl := newD()
	for n, lists := range platform.FoLists.All() {
		if !truthy(lists) {
			continue
		}
		ll := newL()
		for _, lst := range items(lists) {
			one := newL()
			for _, o := range items(lst) {
				one.Append(newL(o, platform.foOn(pyStr(o))))
			}
			ll.Append(one)
		}
		fl.Set(n, ll)
	}
	inp.Set("fo_lists", fl)
	sc := newD()
	for _, k := range []string{"data", "existing", "rights", "width", "session_date"} {
		if f.Has(k) {
			sc.Set(k, idx(f, k))
		}
	}
	inp.Set("scenario", sc)
	if get(state, "sample_data") != nil {
		// мастер: данные примера – источники, решения по ним и проверенные переворотом связи (wizardSample)
		inp.Set("sample_data", deepcopy(idx(state, "sample_data")))
	}
	return inp
}

var valuesMu sync.Mutex

// nameOrNone – имя значения перечисления (NoName – None).
func nameOrNone(n string) any {
	if n == meta.NoName {
		return nil
	}
	return n
}

// pop – d.pop(k, None).
func pop(d D, k string) any {
	v, ok := d.Get(k)
	if ok {
		d.Delete(k)
	}
	return v
}

// parN – fn(0..n-1) параллельно (ThreadPoolExecutor(8)): порядок результата задаёт вызывающий.
func parN(n int, fn func(i int)) {
	if n <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	panics := make([]any, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() {
				panics[i] = recover()
				<-sem
				wg.Done()
			}()
			fn(i)
		}(i)
	}
	wg.Wait()
	for _, p := range panics {
		if p != nil {
			panic(p)
		}
	}
}

// ---------- холст ----------

// ApplyValues – apply_values: данные примера по подписям полей/флажков/ссылок-статусов и по именам таблиц → ключи,
// которые не к чему применить (по порядку).
func ApplyValues(spec, values, rows D) []string {
	vals, rs := newD(), newD()
	for k, v := range orD(values).All() {
		vals.Set(normS(k), v)
	}
	for k, v := range orD(rows).All() {
		rs.Set(normS(k), v)
	}
	used := map[string]bool{}
	fn := func(it D, _ L, _ int) {
		k := KindOf(it)
		key := normS(TitleOf(it))
		if vals.Has(normS(get(it, "name"))) {
			key = normS(get(it, "name"))
		}
		switch {
		case (k == "field" || k == "memo") && vals.Has(key):
			it.Set("value", idx(vals, key))
			used[key] = true
		case k == "check" && vals.Has(key):
			it.Set("value", truthy(idx(vals, key)))
			used[key] = true
		case k == "row" && len(items(idx(it, "row"))) == 2 && has(items(idx(it, "row"))[0], "label") &&
			has(items(idx(it, "row"))[1], "link"):
			row := items(idx(it, "row"))
			lk := normS(idx(row[0], "label"))
			if vals.Has(lk) {
				asD(row[1]).Set("link", pyStr(idx(vals, lk)))
				used[lk] = true
			}
		case k == "link" && vals.Has(normS(get(it, "name"))):
			n := normS(idx(it, "name"))
			it.Set("link", pyStr(idx(vals, n)))
			used[n] = true
		case k == "label":
			// надпись-шаблон («ИТОГО ...: %1») заполняется по началу текста
			for vk, vv := range vals.All() {
				if vk != "" && strings.HasPrefix(key, vk) {
					it.Set("label", pyStr(vv))
					used[vk] = true
					break
				}
			}
		case k == "table":
			for _, name := range []any{get(it, "table"), get(it, "title")} {
				if rs.Has(normS(name)) {
					it.Set("rows", idx(rs, normS(name)))
					it.Set("visible_rows", max(len(items(idx(it, "rows"))), 1))
					used[normS(name)] = true
					break
				}
			}
		}
	}
	Walk(asL(getOr(spec, "body", newL())), fn)
	Walk(asL(getOr(spec, "footer", newL())), fn)
	set := map[string]bool{}
	for _, k := range vals.Keys() {
		set[k] = true
	}
	for _, k := range rs.Keys() {
		set[k] = true
	}
	var out []string
	for k := range set {
		if !used[k] {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// label – _label: подпись элемента для легенды.
func canvasLabel(it D) string {
	if t := TitleOf(it); truthy(t) {
		return pyStr(t)
	}
	for _, k := range []string{"row", "col", "items"} {
		for _, sub := range items(getOr(it, k, newL())) {
			if t := canvasLabel(asD(sub)); t != "" {
				return t
			}
		}
	}
	for _, b := range items(getOr(it, "buttons", newL())) {
		if truthy(get(b, "button")) {
			return "кнопки «" + pyStr(idx(b, "button")) + "»"
		}
	}
	return "элементы формы"
}

// CollectNotes – collect_notes: пояснения в легенду: у изменённых элементов и у любых с note.
func CollectNotes(spec D) []string {
	var notes []string
	fn := func(it D, _ L, _ int) {
		if truthy(get(it, "note")) {
			notes = append(notes, canvasLabel(it)+": "+pyStr(idx(it, "note")))
		}
		for _, b := range items(getOr(it, "buttons", newL())) {
			if truthy(get(b, "change")) && truthy(get(b, "note")) {
				notes = append(notes, "кнопка «"+pyStr(get(b, "button"))+"»: "+pyStr(idx(b, "note")))
			}
		}
	}
	Walk(asL(getOr(spec, "body", newL())), fn)
	Walk(asL(getOr(spec, "footer", newL())), fn)
	for _, b := range items(getOr(spec, "commands", newL())) {
		if truthy(get(b, "change")) && truthy(get(b, "note")) {
			notes = append(notes, "кнопка «"+pyStr(get(b, "button"))+"»: "+pyStr(idx(b, "note")))
		}
	}
	out := []string{}
	for _, n := range notes {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// canvasEntry – запись кеша лаборатории: (spec, hints, info).
type canvasEntry struct {
	spec  D
	hints []string
	info  D
}

// CanvasCache – кеш лаборатории для повторных сборок с теми же входами (build_canvas cache).
type CanvasCache struct {
	mu    sync.Mutex
	m     map[string]canvasEntry
	max   int      // > 0 – последние max сочетаний (_Lru сервиса)
	order []string // ключи от давнего к недавнему (max > 0)
}

// NewCanvasCache – пустой кеш лаборатории.
func NewCanvasCache() *CanvasCache { return &CanvasCache{m: map[string]canvasEntry{}} }

// NewCanvasCacheLRU – _Lru сервиса: последние max сочетаний «форма + параметры».
func NewCanvasCacheLRU(max int) *CanvasCache {
	return &CanvasCache{m: map[string]canvasEntry{}, max: max}
}

func (c *CanvasCache) touch(key string) {
	if c.max <= 0 {
		return
	}
	if i := slices.Index(c.order, key); i >= 0 {
		c.order = slices.Delete(c.order, i, i+1)
	}
	c.order = append(c.order, key)
	for len(c.order) > c.max {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}

// ResolveCached – _resolve: ResolveBase с кешем лаборатории: форма с теми же входами не исполняется повторно.
func ResolveCached(f, cspec D, refresh bool, inputs D, cache *CanvasCache) (D, []string) {
	return resolveCached(f, cspec, refresh, inputs, cache, nil)
}

// resolveCached – _resolve: resolveBase с кешем лаборатории: форма с теми же входами не исполняется повторно.
func resolveCached(f, cspec D, refresh bool, inputs D, cache *CanvasCache, cells *CellsBox) (D, []string) {
	repoName := strOf(or(get(cspec, "repo"), ""))
	fo := asD(get(cspec, "functional_options"))
	if cache == nil {
		return resolveBase(f, repoName, refresh, fo, inputs, nil, cells)
	}
	var sha any
	if truthy(get(cspec, "repo")) {
		sha = CanvasRepo(pyStr(idx(cspec, "repo")), refresh).Sha // сервис переходит на новый коммит
	}
	sub := newD()
	for _, k := range []string{"base", "form", "data", "existing", "rights", "shot", "visible", "report_result",
		"sample_data", "sample_records", "params", "change", "steps"} {
		sub.Set(k, get(f, k))
	}
	extCacheKeys(f, sub) // сверх оракула: опции из базы, параметры сеанса тенанта
	key := dumps(newL(get(cspec, "repo"), sha, refresh, or(get(cspec, "functional_options"), newD()), sub),
		jopt{Indent: -1, Sort: true, Default: true})
	cache.mu.Lock()
	e, ok := cache.m[key]
	if ok {
		cache.touch(key)
	}
	cache.mu.Unlock()
	if !ok {
		info := newD()
		spec, hints := resolveBase(f, repoName, refresh, fo, info, nil, cells)
		e = canvasEntry{spec, hints, info}
		cache.mu.Lock()
		cache.m[key] = e
		cache.touch(key)
		cache.mu.Unlock()
	}
	spec, hints, info := asD(deepcopy(e.spec)), slices.Clone(e.hints), asD(deepcopy(e.info))
	if inputs != nil {
		for k, v := range info.All() {
			inputs.Set(k, v)
		}
	}
	return spec, hints
}

// BuildCanvas – build_canvas: → (nodes, report): report – подсказки и неиспользованные данные для агента. collect –
// в него кладутся входы каждой формы «как есть» ({"index", "label", "base", "form", "title", "inputs"}); cache –
// кеш лаборатории для повторных сборок с теми же входами.
func BuildCanvas(cspec D, refresh bool, collect *[]D, cache *CanvasCache) (L, []string) {
	nodes, report := newL(), []string{}
	x, bottom := I(0), I(0)
	type leg struct {
		title string
		notes []string
	}
	var legend []leg
	for n, fv := range items(idx(cspec, "forms")) {
		n++
		f := asD(fv)
		var spec D
		var label string
		if f.Has("spec") {
			spec = dcopy(asD(idx(f, "spec")))
			label = "форма " + itoa(n) + " (новая)"
		} else {
			var info D
			if collect != nil {
				info = newD()
			}
			var hints []string
			spec, hints = resolveCached(f, cspec, refresh, info, cache, nil)
			label = "форма " + itoa(n) + " (" + pyStr(idx(f, "base")) + ")"
			if collect != nil {
				if info.Has("width") { // ширина – не вход исполнения: в кеше может быть от другой сборки
					asD(idx(info, "width")).Set("value", get(f, "width"))
					sc := orD(info.SetDefault("scenario", newD()))
					sc.Delete("width")
					if f.Has("width") {
						sc.Set("width", idx(f, "width"))
					}
				}
				title := get(f, "title")
				if !truthy(title) {
					title = getOr(spec, "title", "")
				}
				*collect = append(*collect, newD("index", n-1, "label", label, "base", idx(f, "base"),
					"form", or(get(f, "form"), ""), "title", title, "inputs", info))
			}
			for _, h := range hints {
				report = append(report, label+": "+h)
			}
			spec = ApplyPatch(spec, asL(getOr(f, "patch", newL())))
			for _, key := range []string{"title", "navigation", "width", "note", "footer", "commands"} {
				if f.Has(key) {
					spec.Set(key, idx(f, key))
				}
			}
		}
		for _, u := range ApplyValues(spec, asD(get(f, "values")), asD(get(f, "rows"))) {
			report = append(report, label+": данные примера «"+u+"» не к чему применить")
		}
		// note формы – строка или список строк: в легенде каждая строка отдельным пунктом
		var formNote any
		if f.Has("spec") {
			formNote = get(idx(f, "spec"), "note")
		} else {
			formNote = get(f, "note")
		}
		var formNotes []string
		switch {
		case isList(formNote):
			for _, s := range items(formNote) {
				formNotes = append(formNotes, pyStr(s))
			}
		case truthy(formNote):
			formNotes = []string{pyStr(formNote)}
		}
		if len(formNotes) > 0 {
			spec.Set("note", strings.Join(formNotes, "\n"))
		}
		part := CompileForm(spec, [2]any{x.Any(), 0}, nil)
		for _, p := range *part {
			nodes.Append(p)
		}
		first := asD((*part)[0])
		x = x.Add(num(idx(first, "width"))).AddI(canvasGap)
		bottom = nmax(bottom, num(idx(first, "height")))
		fnotes := append(slices.Clone(formNotes), CollectNotes(spec)...)
		if len(fnotes) > 0 || f.Has("spec") {
			t := pyStr(getOr(spec, "title", label))
			if f.Has("spec") {
				t += " – новая форма"
			}
			legend = append(legend, leg{t, fnotes})
		}
	}
	if truthy(get(cspec, "legend_extra")) {
		legend = append(legend, leg{"Без интерфейса / не нарисовано", strsOf(lOf(items(idx(cspec, "legend_extra"))))})
	}
	if truthy(getOr(cspec, "legend", true)) && len(legend) > 0 {
		head := "Изменения по требованию"
		if truthy(get(cspec, "title")) {
			head += ": " + pyStr(idx(cspec, "title"))
		}
		lines := []string{head}
		for _, l := range legend {
			lines = append(lines, l.title)
			for _, t := range l.notes {
				lines = append(lines, "    • "+t)
			}
		}
		text := strings.Join(lines, "\n")
		wmax := 0
		for _, line := range lines {
			wmax = max(wmax, textW(line))
		}
		w := nmin(I(wmax+24), nmax(x.SubI(canvasGap), I(600)))
		nodes.Append(newD("id", NewID(), "type", "text", "position", newD("x", 0, "y", bottom.AddI(40).Any()),
			"width", w.Any(), "height", 16*len(lines)+16,
			"data", newD("type", "text", "text", text, "textAlign", "left", "textValign", "top",
				"description", getOr(cspec, "requirement", ""))))
	}
	return nodes, report
}

func isList(v any) bool {
	switch v.(type) {
	case L, []any, Tuple:
		return true
	}
	return false
}
