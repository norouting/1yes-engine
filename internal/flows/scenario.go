// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/scenario.py
//
// Сценарий над объектом конфигурации на ядре – исполнение для сводки sdd-агенту (summary.go): открыть основную форму
// объекта (нового или записанного), изменить поля, записать. formcode.Run с журналом этапов, механизмами платформы под
// exact и фактами конфигурации (язык, подсистемы, повторное использование, подписки на события, регистры движений).
// Значения функциональных опций и допущения о сеансе – из продукта, как у форм.
//
// Глобального состояния нет: реестр Repo Python (_REPOS, repo_of, register – по имени, чтобы процессы карты получили
// сценарий с правкой при fork) не нужен – вызывающий передаёт *source.Repo (с правкой – Overlay, AtCommit). Кеш
// результатов – Runner (ключ – SpecKey), результаты в нём только для чтения.
package flows

import (
	"crypto/sha1"
	"encoding/hex"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const logform = "{http://v8.1c.ru/8.3/xcf/logform}"

var (
	dateRu  = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4})`, 0)
	dateISO = pyre.MustCompile(`(\d{4})-(\d\d)-(\d\d)`, 0)
)

// SessionDate – session_date: дата сеанса «ДД.ММ.ГГГГ» или «ГГГГ-ММ-ДД» → дата (начало дня); nil – неизвестна.
func SessionDate(text any) *base.Date {
	s := ""
	if truthy(text) {
		s = pstr(text)
	}
	t := py.Strip(s)
	m := dateRu.FullMatch(t)
	if m == nil {
		m = dateISO.Match(t)
	}
	if m == nil {
		return nil
	}
	y, mo, d := m.Group(1), m.Group(2), m.Group(3)
	if strings.Contains(t, ".") {
		y, d = m.Group(3), m.Group(1)
	}
	return &base.Date{S: y + mo + d + "000000"}
}

// foOf – опции элемента формы (FunctionalOptions/Item): последняя часть имени.
func foOf(el *etree.Element) []string {
	var out []string
	for _, i := range el.FindAll(logform + "FunctionalOptions/{*}Item") {
		if i.Text != "" {
			parts := strings.Split(py.Strip(i.Text), ".")
			out = append(out, parts[len(parts)-1])
		}
	}
	return out
}

// FoLists – fo_lists: функциональные опции, которыми платформа решает видимость элементов формы (опции элемента,
// реквизита объекта или ТЧ, реквизита формы, команды кнопки) → {элемент: [[опции списка]]}.
func FoLists(xml string, m *meta.Meta, base string, byObject *py.Dict[string, []string]) (*py.Dict[string, [][]string],
	error) {
	root, err := etree.FromText(xml)
	if err != nil {
		return nil, err
	}
	// без имени – ключ None: по части пути или имени команды его не найти
	attrs := py.NewDict[string, []string]()
	for _, a := range root.FindAll(logform + "Attributes/" + logform + "Attribute") {
		if n, ok := a.Get("name"); ok {
			attrs.Set(n, foOf(a))
		}
	}
	cmds := py.NewDict[string, []string]()
	for _, c := range root.FindAll(logform + "Commands/" + logform + "Command") {
		if n, ok := c.Get("name"); ok {
			cmds.Set(n, foOf(c))
		}
	}
	by := func(k string) []string {
		if byObject == nil {
			return nil
		}
		v, _ := byObject.Get(k)
		return v
	}
	out := py.NewDict[string, [][]string]()
	for el := range root.Iter("") {
		name, _ := el.Get("name")
		if name == "" || el.Tag == logform+"Attribute" || el.Tag == logform+"Command" ||
			el.Find(logform+"DataPath") == nil && el.Find(logform+"CommandName") == nil &&
				el.Find(logform+"FunctionalOptions") == nil {
			continue
		}
		lists := [][]string{foOf(el)}
		dp, _ := el.FindText(logform + "DataPath")
		parts := strings.Split(dp, ".")
		switch {
		case len(parts) >= 2 && (parts[0] == "Объект" || parts[0] == "Запись"):
			if m.TS.Has(parts[1]) {
				lists = append(lists, by(base+".TabularSection."+parts[1]))
				if len(parts) >= 3 {
					lists = append(lists, by(base+".TabularSection."+parts[1]+".Attribute."+parts[2]))
				}
			} else {
				lists = append(lists, by(base+".Attribute."+parts[1]))
			}
		case attrs.Has(parts[0]):
			a, _ := attrs.Get(parts[0])
			lists = append(lists, a)
		}
		cmd, _ := el.FindText(logform + "CommandName")
		if strings.HasPrefix(cmd, "Form.Command.") {
			ps := strings.Split(cmd, ".")
			c, _ := cmds.Get(ps[len(ps)-1])
			lists = append(lists, c)
		}
		var keep [][]string
		for _, x := range lists {
			if len(x) > 0 {
				keep = append(keep, x)
			}
		}
		if len(keep) > 0 {
			out.Set(name, keep)
		}
	}
	return out, nil
}

// FoHidden – fo_hidden: {элемент: [[опции]]} → {элемент: [опции списка, где все выключены]} – скрыты платформой.
func FoHidden(lists *py.Dict[string, [][]string], foOn func(string) bool) *py.Dict[string, []string] {
	out := py.NewDict[string, []string]()
	for el, ls := range lists.All() {
		for _, x := range ls {
			on := false
			for _, o := range x {
				if foOn(o) {
					on = true
					break
				}
			}
			if !on {
				if len(x) > 0 {
					out.Set(el, x)
				}
				break
			}
		}
	}
	return out
}

// AttrFo – attr_fo: опции состава реквизитов объекта (реквизит, у которого выключены все опции, платформа не
// проверяет на заполнение) → {реквизит: [опции]}; ТЧ – «имя», её колонка – «имя.колонка».
func AttrFo(m *meta.Meta, byObject *py.Dict[string, []string], base string) *py.Dict[string, []string] {
	out := py.NewDict[string, []string]()
	by := func(k string) []string {
		if byObject == nil {
			return nil
		}
		v, _ := byObject.Get(k)
		return v
	}
	for n := range m.Attrs.All() {
		if lst := by(base + ".Attribute." + n); len(lst) > 0 {
			out.Set(py.Lower(n), lst)
		}
	}
	if m.TS != nil {
		for tn, tm := range m.TS.All() {
			if lst := by(base + ".TabularSection." + tn); len(lst) > 0 {
				out.Set(py.Lower(tn), lst)
			}
			if tm.Cols == nil {
				continue
			}
			for c := range tm.Cols.All() {
				if lst := by(base + ".TabularSection." + tn + ".Attribute." + c); len(lst) > 0 {
					out.Set(py.Lower(tn+"."+c), lst)
				}
			}
		}
	}
	return out
}

// CodeForm – code_form: форма прогона «из кода» объекта без основной формы – только основной реквизит.
func CodeForm(t, name string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><Form xmlns="http://v8.1c.ru/8.3/xcf/logform" ` +
		`xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
		`<Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:` + t + `Object.` + name +
		`</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute></Attributes></Form>`
}

// rtValue – значение сценария (канонического вида) как его получает исполнитель Python: словарь – rt.Dict, список –
// []any, int – int64.
func rtValue(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := rt.NewDict()
		for _, kv := range x {
			d.Set(kv.K, rtValue(kv.V))
		}
		return d
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rtValue(e)
		}
		return out
	case int:
		return int64(x)
	}
	return v
}

func rtDict(v any) *rt.Dict {
	d, _ := rtValue(v).(*rt.Dict)
	return d
}

// mode – write Python: False | True | "post" | "load".
func mode(v any) rt.Mode {
	switch x := v.(type) {
	case string:
		return rt.Mode(x)
	case nil:
		return ""
	}
	if truthy(v) {
		return "true"
	}
	return ""
}

// codeOf – spec["code"] → rt.Code (nil – None).
func codeOf(v any) *rt.Code {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil
	}
	c := &rt.Code{Op: gstr(get(o, "op")), Load: truthy(get(o, "load")), Props: rtDict(get(o, "props")),
		Fill: mode(get(o, "fill")), Rest: gstr(get(o, "rest")), Posted: truthy(get(o, "posted"))}
	for _, x := range list(get(o, "calls")) {
		c.Calls = append(c.Calls, pstr(x))
	}
	if base.Ext {
		c.Prefill = truthy(get(o, "prefill")) // (base.Ext) данные – и до Заполнить(): ext_witness_prefill.go
	}
	return c
}

// assumeOf – spec["assume"] → допущения (facts["assume"]).
func assumeOf(v any) []rt.Assumption {
	var out []rt.Assumption
	for _, x := range list(v) {
		var a rt.Assumption
		for i, p := range list(get(x, "module")) {
			if i < 3 {
				a.Module[i] = gstr(p)
			}
		}
		a.Values = rtDict(get(x, "values"))
		if a.Values == nil {
			a.Values = rt.NewDict()
		}
		out = append(out, a)
	}
	return out
}

// memo – lru_cache(None) функции одного прогона: ответ по ключу (исключение не запоминается).
// regMetas – метаданные регистров по тексту XML объекта: load_meta – функция текста, наборы записей (facts["register"],
// recordSet) их только читают, а Python разбирает XML регистров заново в каждом сценарии (прогоны отчёта impact –
// сотни сценариев над одними регистрами) – разбор один раз на процесс.
var regMetas memo[string, *meta.Meta]

type memo[K comparable, V any] struct {
	mu sync.Mutex
	m  map[K]V
}

func (c *memo[K, V]) get(k K, f func() V) V {
	c.mu.Lock()
	if v, ok := c.m[k]; ok {
		c.mu.Unlock()
		return v
	}
	c.mu.Unlock()
	v := f()
	c.mu.Lock()
	if c.m == nil {
		c.m = map[K]V{}
	}
	c.m[k] = v
	c.mu.Unlock()
	return v
}

func (c *memo[K, V]) reset() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

// DropCaches – забыть метаданные регистров и ответы поиска процесса (с bsl.DropCaches и base.DropCaches – всё, что
// копится по конфигурациям и коммитам). Для долгого процесса между прогонами.
func DropCaches() {
	regMetas.reset()
	Searches.reset()
}

// Scenario – run(repo, spec): spec – {"base": "Документ.Имя", "form", "existing", "data", "change", "press", "write",
// "post", "load", "session_date", "fo", "fo_consts", "rights", "code", "assume", "flow"} (docstring Python) → итог
// прогона. Сбой исполнения ядра (итог без журнала) – RuntimeError с причиной из notes; нет объекта, формы или
// исходников – SourceError / ValueError (*py.Exc или source.SourceError).
func Scenario(repo *source.Repo, spec Spec) (run *Run, err error) {
	return scenarioWatch(repo, spec, nil, nil, nil, nil, nil, nil, nil)
}

// scenarioWatch – Scenario с процедурами правки watch (base.Ext: итог их вызовов – в журнал, rt/ext_callout.go, их
// исполненные строки – в lines, rt/ext_lines.go), ошибками компиляции до правки was (base.Ext: путь не обрывают, rt/ext_compile.go), итогом допущений seen (base.Ext:
// подставлено ли допущение сценария, rt/ext_assume_seen.go), итогами проверки компиляции repo, которые переживают
// прогон, disk (base.Ext, rt/ext_compile_disk.go), итогами ПовтИсп отчёта shared (base.Ext, rt/ext_reuse.go), объектами
// с неприменёнными метаданными ветки stale (base.Ext, rt.Facts.Stale); nil – нет.
func scenarioWatch(repo *source.Repo, spec Spec, watch map[rt.ExtWatchKey]bool, lines *rt.ExtLines, was CompileWas,
	seen *rt.AssumeSeen, disk *rt.CompileDisk, shared *rt.ReuseShared, stale map[string]bool) (run *Run, err error) {
	defer func() {
		if p := recover(); p != nil {
			e, ok := p.(*py.Exc)
			if !ok {
				panic(p)
			}
			run, err = nil, e
		}
	}()
	base0, ok := spec.Get("base")
	if !ok {
		return nil, &py.Exc{Type: "KeyError", Msg: "'base'"}
	}
	t, name, form0, err := source.ParseObject(pstr(base0))
	if err != nil {
		return nil, err
	}
	form := ""
	if f := get(spec, "form"); truthy(f) {
		form = pstr(f)
	} else if form0 != nil {
		form = *form0
	}
	// индекс и значения опций – сетевые вызовы, не зависящие от формы: параллельно с чтением файлов
	var (
		wg       sync.WaitGroup
		foIndex  *source.FOIndex
		foIdxErr error
		foVals   *source.FOValues
		foValErr error
	)
	wg.Add(2)
	go func() { defer wg.Done(); foIndex, foIdxErr = repo.FunctionalOptions() }()
	go func() { defer wg.Done(); foVals, foValErr = repo.FOValues() }()
	defer wg.Wait()
	objXML, ok, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &source.SourceError{Msg: repo.Name + ": нет объекта " + t + "." + name}
	}
	ext, err := repo.ObjectXMLExt(t, name)
	if err != nil {
		return nil, err
	}
	m, err := meta.LoadMeta(objXML)
	if err != nil {
		return nil, err
	}
	if m, err = meta.MergeMeta(m, ext); err != nil {
		return nil, err
	}
	if form == "" {
		if form, err = repo.DefaultForm(t, m.Defaults); err != nil {
			return nil, err
		}
	}
	if form == "" && !truthy(get(spec, "code")) {
		op, ok := extNoFormOp(spec) // (base.Ext) объект без основной формы – сценарий кода: ext_noform.go
		if !ok {
			return nil, &py.Exc{Type: "ValueError", Msg: t + "." + name + ": нет основной формы; формы: " +
				strings.Join(m.Forms, ", ")}
		}
		spec = with(spec, "code", canon.O("op", op))
	}
	mt := &rt.Meta{Meta: m, Form: form} // Форма.ИмяФормы: по нему диспетчеры выбирают ветку своей формы
	var (
		xml, origin, baseXML string
		modules              []source.Module
	)
	if form != "" {
		if xml, origin, ok, err = repo.FormXML(t, name, form); err != nil {
			return nil, err
		}
		if !ok {
			return nil, &source.SourceError{Msg: repo.Name + ": нет формы " + t + "." + name + ".Form." + form}
		}
		if modules, err = repo.FormModules(t, name, form); err != nil {
			return nil, err
		}
		if origin != "конфигурация" {
			if baseXML, _, err = repo.FormXMLBase(t, name, form); err != nil {
				return nil, err
			}
		}
	} else {
		xml, origin = CodeForm(t, metaName(m)), "платформа"
	}
	ownT := t
	if mk, mn, ok := extFormMainObject(xml, t, name); ok && base.Ext && form != "" {
		// (base.Ext) форма задачи в бизнес-процессе – объект основного реквизита: ext_form_owner.go
		if x, found, err := repo.ObjectXML(mk, mn); err != nil {
			return nil, err
		} else if found {
			if ext, err = repo.ObjectXMLExt(mk, mn); err != nil {
				return nil, err
			}
			if m, err = meta.LoadMeta(x); err != nil {
				return nil, err
			}
			if m, err = meta.MergeMeta(m, ext); err != nil {
				return nil, err
			}
			objXML, ownT = x, mk
		}
	}
	texts := []string{objXML, xml}
	for _, x := range ext {
		texts = append(texts, x.Text)
	}
	if err := repo.PrefetchDefinedTypes(texts...); err != nil {
		return nil, err
	}
	if m, err = meta.ExpandDefinedTypes(m, repo.DefinedType); err != nil {
		return nil, err
	}
	mt.Meta = m
	wg.Wait()
	var byObject *py.Dict[string, []string]
	if foIdxErr != nil {
		if _, ok := foIdxErr.(*source.SourceError); !ok {
			return nil, foIdxErr
		}
	} else if foIndex != nil {
		byObject = foIndex.ByObject
	}
	if foValErr != nil {
		return nil, foValErr
	}
	ownBase := ownT + "." + metaName(m)
	mt.AttrFo = AttrFo(m, byObject, ownBase)

	var enums memo[string, [][2]string]
	enumValues := func(n string) [][2]string {
		return enums.get(n, func() [][2]string {
			xs, err := repo.EnumXMLs(n)
			if err != nil {
				formcode.Throw(err)
			}
			out := [][2]string{}
			for _, x := range xs {
				em, err := meta.LoadMeta(x)
				if err != nil {
					formcode.Throw(err)
				}
				out = append(out, em.ValueNames...)
			}
			return out
		})
	}
	langName, langCode, err := repo.Language()
	if err != nil {
		return nil, err
	}
	var subs memo[string, *rt.Dict]
	var subscr memo[string, []source.Subscription]
	var regs memo[[2]string, *meta.Meta]
	lib, err := Library(repo, ownBase)
	if err != nil {
		return nil, err
	}
	facts := &rt.Facts{
		Language: &[2]string{langName, langCode},
		Subsystem: func(names []string) *rt.Dict {
			return subs.get(strings.Join(names, "\x00"), func() *rt.Dict {
				info, err := repo.Subsystem(names)
				if err != nil {
					formcode.Throw(err)
				}
				if info == nil {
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
			})
		},
		Register: func(kind, n string) *meta.Meta {
			return regs.get([2]string{kind, n}, func() *meta.Meta {
				x, ok, err := repo.ObjectXML(kind, n)
				if err != nil {
					formcode.Throw(err)
				}
				if !ok || x == "" {
					return nil
				}
				return regMetas.get(x, func() *meta.Meta {
					rm, err := meta.LoadMeta(x)
					if err != nil {
						formcode.Throw(err)
					}
					return rm
				})
			})
		},
		// события наборов служебных регистров библиотек – не исполняются: их подписки съедали бюджет обработчиков
		SetEvents: func(kind, n string) bool { return !lib(kind + "." + n) },
	}
	var objs memo[[2]string, *meta.Meta]
	facts.Object = func(kind, n string) *meta.Meta { // (только Go, base.Ext) проверка компиляции модуля объекта
		return objs.get([2]string{kind, n}, func() *meta.Meta {
			x, ok, err := repo.ObjectXML(kind, n)
			if err != nil {
				formcode.Throw(err)
			}
			ext, err := repo.ObjectXMLExt(kind, n)
			if err != nil {
				formcode.Throw(err)
			}
			if !ok || x == "" { // свой объект расширения
				if len(ext) == 0 {
					return nil
				}
				x, ext = ext[0].Text, ext[1:]
			}
			om, err := meta.LoadMeta(x)
			if err == nil {
				om, err = meta.MergeMeta(om, ext)
			}
			if err != nil {
				formcode.Throw(err)
			}
			return om
		})
	}
	var predefs memo[[2]string, []string]
	facts.Predef = func(kind, n string) []string {
		return predefs.get([2]string{kind, n}, func() []string {
			out, err := repo.ExtPredefinedNames(kind, n) // и вложенные в группы: ext_predef.go
			if err != nil {
				formcode.Throw(err)
			}
			return out
		})
	}
	var commons memo[string, *rt.CommonSides]
	facts.Common = func(n string) *rt.CommonSides { // (только Go, base.Ext) проверка компиляции общего модуля
		return commons.get(n, func() *rt.CommonSides {
			// не ObjectXML: общих модулей в TypeDirs нет (KeyError – флаги не читались, проверка молчала)
			x, ok, err := repo.Read("CommonModules/"+n+".xml", "")
			if err != nil {
				formcode.Throw(err)
			}
			if !ok || x == "" { // свой модуль расширения
				ext, err := repo.InExt("CommonModules/" + n + ".xml")
				if err != nil {
					formcode.Throw(err)
				}
				if len(ext) == 0 {
					return nil
				}
				x = ext[0].Text
			}
			return rt.CommonSidesOf(x)
		})
	}
	facts.Subscriptions = func(typeName string) []source.Subscription {
		return subscr.get(typeName, func() []source.Subscription {
			out, err := repo.Subscriptions(typeName)
			if err != nil {
				formcode.Throw(err)
			}
			return out
		})
	}
	if a := get(spec, "assume"); truthy(a) {
		facts.Assume = assumeOf(a) // значения перебора правки там, где исполнитель их не знает (impact)
		if seen != nil && seen.Of == assumeKey(spec) {
			facts.AssumeSeen = seen
		}
	}
	facts.Watch, facts.Lines = watch, lines
	facts.CompileDisk, facts.Reuse, facts.Stale = disk, shared, stale
	if was != nil {
		facts.CompileWas = func(kind, typ, n string) ([]rt.CompileErr, bool) {
			if kind == "form" { // модуль формы прогона – форма сценария
				return was(kind, t, name, form)
			}
			return was(kind, typ, n, "")
		}
	}
	// опции сценария поверх продукта (переворот входа): источник продукта у них уже не тот
	givenFo := map[string]bool{}
	if fo, ok := get(spec, "fo").(canon.Obj); ok {
		for _, kv := range fo {
			givenFo[py.Lower(kv.K)] = truthy(kv.V)
		}
	}
	sources := map[string]string{}
	if foVals.Sources != nil {
		for k, v := range foVals.Sources.All() {
			if _, ok := givenFo[py.Lower(k)]; !ok {
				sources[k] = pstr(v)
			}
		}
	}
	foOn := func(n string) bool {
		if v, ok := givenFo[py.Lower(n)]; ok {
			return v
		}
		if foVals.Values != nil {
			if v, ok := foVals.Values.Get(n); ok {
				return truthy(v)
			}
		}
		return true
	}
	data := rtDict(get(spec, "data"))
	if truthy(get(spec, "fo_consts")) {
		// опция хранится в константе: значение константы – значение опции, как в 1С (продукт или опция сценария)
		known := map[string]bool{}
		if foVals.Values != nil {
			for k, v := range foVals.Values.All() {
				known[py.Lower(k)] = truthy(v)
			}
		}
		for k, v := range givenFo {
			known[k] = v
		}
		locs, err := repo.FunctionalOptionLocations()
		if err != nil {
			return nil, err
		}
		d := rt.NewDict()
		for n, loc := range locs.All() {
			if v, ok := known[py.Lower(n)]; ok && strings.HasPrefix(loc, "Constant.") {
				_, rest, _ := strings.Cut(loc, ".")
				d.Set("Константы."+rest, v)
			}
		}
		if data != nil {
			for k, v := range data.All() {
				d.Set(k, v)
			}
		}
		data = d
	}
	cat, err := repo.Catalog()
	if err != nil {
		return nil, err
	}
	session, err := repo.SessionAssumptions()
	if err != nil {
		return nil, err
	}
	var extBase map[string]bool
	if base.Ext { // константы и параметры сеанса из базы клиента
		if data, session, extBase, err = extBaseData(repo, data, session); err != nil {
			return nil, err
		}
	}
	mods := make([]base.ModuleText, len(modules))
	for i, x := range modules {
		mods[i] = base.ModuleText{Origin: x.From, Text: x.Text}
	}
	loader := func(kind, typ, n string) []base.ModuleText {
		ms, err := repo.ModuleTexts(kind, typ, n)
		if err != nil {
			formcode.Throw(err)
		}
		out := make([]base.ModuleText, len(ms))
		for i, x := range ms {
			out[i] = base.ModuleText{Origin: x.From, Text: x.Text}
		}
		return out
	}
	var reuseMemo memo[string, bool]
	reuse := func(n string) bool {
		return reuseMemo.get(n, func() bool {
			ok, err := repo.ModuleReuse(n)
			if err != nil {
				formcode.Throw(err)
			}
			return ok
		})
	}
	var write rt.Mode
	switch {
	case truthy(get(spec, "load")):
		write = "load"
	case truthy(get(spec, "post")):
		write = "post"
	case truthy(get(spec, "write")):
		write = "true"
	default:
		write = ""
	}
	var changes []rt.Change
	if ch := get(spec, "change"); ch != nil {
		changes = []rt.Change{}
		for _, x := range list(ch) {
			p := list(x)
			changes = append(changes, rt.Change{Key: pstr(p[0]), Value: rtValue(p[1])})
		}
	}
	var press []string
	for _, x := range list(get(spec, "press")) {
		press = append(press, pstr(x))
	}
	t0 := time.Now()
	res := formcode.Run(formcode.Args{Modules: mods, XML: xml, BaseXML: baseXML, Meta: mt, FoOn: foOn, Data: data,
		EnumValues: enumValues, Fix: formcode.Fixer(meta.DefinedTypeFixer(repo.DefinedType)),
		Existing: truthy(get(spec, "existing")), Loader: loader, Catalog: cat, Session: session,
		SessionDate: SessionDate(get(spec, "session_date")), Trace: true, Write: write, Changes: changes,
		Press: press, Reuse: reuse, Exact: true, FoSources: sources, Facts: facts, Flow: truthy(get(spec, "flow")),
		Rights: rtDict(get(spec, "rights")), Code: codeOf(get(spec, "code")), ExtItems: specItems(spec),
		Make: extMake(spec), ExtBase: extBase})
	took := math.RoundToEven(time.Since(t0).Seconds()*10) / 10
	if res == nil {
		return nil, &py.Exc{Type: "TypeError", Msg: "argument of type 'NoneType' is not iterable"}
	}
	result := Plain(res).(canon.Obj)
	if _, ok := result.Get("trace"); !ok { // сбой исполнения: итог без журнала, причина – в notes
		var notes []string
		for _, n := range list(get(result, "notes")) {
			notes = append(notes, pstr(n))
		}
		msg := strings.Join(notes, "; ")
		if msg == "" {
			msg = "исполнение не удалось"
		}
		return nil, &py.Exc{Type: "RuntimeError", Msg: msg}
	}
	lists, err := FoLists(xml, m, ownBase, byObject)
	if err != nil {
		return nil, err
	}
	var formV any
	if form != "" {
		formV = form
	}
	run = &Run{Result: result, Spec: spec, Repo: repo, Type: t, Name: name, Form: formV, FormOrigin: origin,
		FoNotes: foVals.Notes, Registers: m.RegisterRecords, AttrTypes: canon.Obj{}, TsTypes: canon.Obj{},
		FoLists: canon.Obj{}, FoHidden: canon.Obj{}, Took: took}
	for n, a := range m.Attrs.All() {
		run.Attrs = append(run.Attrs, n)
		run.AttrTypes = append(run.AttrTypes, canon.KV{K: n, V: strs(a.Types)})
	}
	if m.TS != nil {
		for n, tm := range m.TS.All() {
			cols := canon.Obj{}
			if tm.Cols != nil {
				for c, x := range tm.Cols.All() {
					cols = append(cols, canon.KV{K: c, V: strs(x.Types)})
				}
			}
			run.TsTypes = append(run.TsTypes, canon.KV{K: n, V: cols})
		}
	}
	for el, ls := range lists.All() {
		xs := make([]any, len(ls))
		for i, l := range ls {
			xs[i] = strs(l)
		}
		run.FoLists = append(run.FoLists, canon.KV{K: el, V: xs})
	}
	for el, off := range FoHidden(lists, foOn).All() {
		run.FoHidden = append(run.FoHidden, canon.KV{K: el, V: strs(off)})
	}
	return run, nil
}

// metaName – meta["name"] строкой (None – «None», как f-строка Python).
func metaName(m *meta.Meta) string {
	if m.Name == meta.NoName {
		return "None"
	}
	return m.Name
}

// Plain – итог formcode.Run как его видят flows (канонического вида): словари и списки – как есть, числа – числами
// (float – float64), прочие значения ядра – кодеком стенда.
func Plain(v any) any {
	return plain(v, base.NewDumper(nil))
}

func plain(v any, x *base.Dumper) any {
	switch y := v.(type) {
	case *rt.Dict:
		out := make(canon.Obj, 0, y.Len())
		for k, e := range y.All() {
			out = append(out, canon.KV{K: k, V: plain(e, x)})
		}
		return out
	case []any:
		if plainSame(y) { // числа, строки и списки из них – как есть: итог ядра после Plain не нужен (столбцы журнала)
			return v
		}
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = plain(e, x)
		}
		return out
	case []*rt.Dict:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = plain(e, x)
		}
		return out
	case []string:
		return strs(y)
	case []int:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = int64(e)
		}
		return out
	case int:
		return int64(y)
	case nil, bool, string, int64, float64:
		return v
	}
	return x.Value(v)
}

// plainSame – plain каждого элемента xs – он сам (nil, bool, строка, int64, float64 и списки из них), и места в
// срезах сверх длины нет (append к списку итога, как к копии, – всегда новый массив); nil – не он сам (plain – пустой
// список).
func plainSame(xs []any) bool {
	if xs == nil || cap(xs) != len(xs) {
		return false
	}
	for _, e := range xs {
		switch y := e.(type) {
		case nil, bool, string, int64, float64:
		case []any:
			if !plainSame(y) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// SpecKey – канонический ключ сценария для кеша результатов: sha1 json.dumps(spec, sort_keys=True).
func SpecKey(spec Spec) string {
	h := sha1.Sum(canon.PyDumps(spec, true))
	return hex.EncodeToString(h[:])
}

// Runner – прогоны сценариев над одним Repo с кешем результатов по SpecKey (одинаковый сценарий исполняется один раз,
// параллельные запросы ждут первый; ошибка не запоминается). Результаты общие – только для чтения. Post – обработка
// итога после исполнения (стенд: порядок множеств formcode.run); outs – исходы прогонов карты (flips.go).
type Runner struct {
	Repo *source.Repo
	Post func(*Run)
	// extWatch – (base.Ext) процедуры правки: итог их вызовов – в журнал прогонов (ext_callout.go); nil – нет
	extWatch map[rt.ExtWatchKey]bool
	// extLines – (base.Ext) исполненные строки процедур правки (rt/ext_lines.go); nil – не отмечать
	extLines *rt.ExtLines
	// compileWas – (base.Ext) ошибки компиляции модулей до правки (CheckOpts.CompileWas); nil – нет
	compileWas CompileWas
	// AssumeSeen – (только Go, base.Ext) итог допущений сценария (NewAssumeSeen); nil – не собирать
	AssumeSeen *rt.AssumeSeen
	// CompileDisk – (только Go, base.Ext) итоги проверки компиляции модулей Repo, которые переживают прогон: из прошлых
	// процессов (engine sls, Repo – конфигурация на коммит) или на отчёт (Check); nil – нет
	CompileDisk *rt.CompileDisk
	// extReuse – (base.Ext) итоги ПовтИсп Repo на отчёт (Check, rt/ext_reuse.go); nil – нет
	extReuse *rt.ReuseShared
	// extStale – (base.Ext) объекты с неприменёнными метаданными ветки (CheckOpts.Stale, rt.Facts.Stale); nil – нет
	extStale map[string]bool
	mu       sync.Mutex
	runs     map[string]*runEntry
	outs     map[string]*outEntry
}

type runEntry struct {
	done chan struct{}
	run  *Run
	err  error
}

// NewRunner – Runner над repo.
func NewRunner(repo *source.Repo) *Runner { return &Runner{Repo: repo, runs: map[string]*runEntry{}} }

// Run – Scenario(r.Repo, spec) из кеша.
func (r *Runner) Run(spec Spec) (*Run, error) {
	k := SpecKey(spec)
	r.mu.Lock()
	if e, ok := r.runs[k]; ok {
		r.mu.Unlock()
		<-e.done
		if e.err == nil {
			return e.run, nil
		}
		return r.Run(spec)
	}
	e := &runEntry{done: make(chan struct{})}
	r.runs[k] = e
	r.mu.Unlock()
	e.run, e.err = scenarioWatch(r.Repo, spec, r.extWatch, r.extLines, r.compileWas, r.AssumeSeen, r.CompileDisk,
		r.extReuse, r.extStale)
	if e.err == nil && r.Post != nil {
		r.Post(e.run)
	}
	if e.err != nil {
		r.mu.Lock()
		delete(r.runs, k)
		r.mu.Unlock()
	}
	close(e.done)
	return e.run, e.err
}

// specItems – spec["items"] (base.Ext): имена элементов форм правки, которых нет в Form.xml графа.
func specItems(spec canon.Obj) []string {
	var out []string
	for _, x := range list(get(spec, "items")) {
		out = append(out, pstr(x))
	}
	return out
}
