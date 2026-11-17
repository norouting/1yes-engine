// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Ошибки компиляции 1С в модулях черновика (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// draftCompile – ошибки компиляции 1С (rt.ModuleCompileErrs) в модулях черновика: формы, общие, объекта, набора
// записей, менеджера, команды, сеанса, управляемого приложения, HTTP- и веб-сервиса, внешнего соединения – с модулями
// расширений; новые против кода до правки (та же процедура и ошибка – не новая).
// Сценарий проверяет модули только на своём пути: ошибка в модуле, до которого он не дошёл, молчала бы, а 1С такой
// модуль не скомпилирует целиком. before – конфигурация до правки, after – с черновиком.
func draftCompile(before, after *source.Repo, drafts map[string]string) ([]string, error) {
	var out []string
	applied := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		if !strings.HasSuffix(p, ".bsl") {
			continue
		}
		var rel string // путь от корня выгрузки
		switch {
		case after.ExtRoot != after.Root && strings.HasPrefix(p, after.ExtRoot+"/"):
			_, r, ok := strings.Cut(strings.TrimPrefix(p, after.ExtRoot+"/"), "/")
			if !ok {
				continue
			}
			rel = r
		case strings.HasPrefix(p, after.Root+"/"):
			rel = strings.TrimPrefix(p, after.Root+"/")
		default:
			continue
		}
		m, ok := draftModuleOf(rel)
		if !ok {
			continue
		}
		was, err := m.errs(before)
		if err != nil {
			return nil, err
		}
		raw := draftRaw(after, rel, drafts)
		seen := map[[2]string]int{}
		for _, e := range was {
			seen[[2]string{e.Proc, e.Text}]++
		}
		now, err := m.errsRaw(after, raw, draftObjXML(after, rel, drafts))
		if err != nil {
			return nil, err
		}
		for _, e := range now {
			if k := [2]string{e.Proc, e.Text}; seen[k] > 0 {
				seen[k]--
				continue
			}
			where := p + ":" + strconv.Itoa(e.Line) + " " + e.Proc + ": "
			if e.Proc == "" { // объявление модуля (Перем)
				where = p + ":" + strconv.Itoa(e.Line) + ": "
			}
			out = append(out, where+e.Text)
		}
		// перехваты, с которыми 1С не применит расширение (и правка метода основной конфигурации, который перехватывает
		// &ИзменениеИКонтроль), – в файле расширения; модуль из нескольких файлов черновика – один раз
		wasA, err := m.apply(before)
		if err != nil {
			return nil, err
		}
		seenA := map[[3]string]int{}
		for _, e := range wasA {
			seenA[[3]string{e.Origin, e.Proc, e.Text}]++
		}
		nowA, err := m.applyRaw(after, raw)
		if err != nil {
			return nil, err
		}
		for _, e := range nowA {
			if k := [3]string{e.Origin, e.Proc, e.Text}; seenA[k] > 0 {
				seenA[k]--
				continue
			}
			file := after.Root + "/" + rel
			if ext, ok := strings.CutPrefix(e.Origin, "расширение "); ok {
				file = after.ExtRoot + "/" + ext + "/" + rel
			}
			if item := file + ":" + strconv.Itoa(e.Line) + " " + e.Proc + ": " + e.Text +
				" – 1С не применит расширение"; !applied[item] {
				applied[item] = true
				out = append(out, item)
			}
		}
	}
	return out, nil
}

// compileWas – ошибки компиляции модуля в конфигурации до правки (draftModule.errs before) для прогонов проверки: ошибка,
// которая была и до правки, путь не обрывает (rt.Facts.CompileWas). Модуль – один раз на проверку; не прочитали –
// ok=false.
func compileWas(before *source.Repo) flows.CompileWas {
	type out struct {
		errs []rt.CompileErr
		ok   bool
	}
	var mu sync.Mutex
	memo := map[draftModule]out{}
	return func(kind, typ, name, form string) ([]rt.CompileErr, bool) {
		switch kind {
		case "form", "manager", "recordset":
		case "common":
			typ = ""
		case "object":
			if typ == "Constant" { // модуль менеджера значения константы – модуль объекта прогона
				kind = "valuemanager"
			}
		case "session":
			typ, name = "", ""
		default: // модули приложения
			return nil, false
		}
		m := draftModule{kind, typ, name, form}
		mu.Lock()
		got, seen := memo[m]
		mu.Unlock()
		if !seen {
			errs, err := m.errs(before)
			got = out{errs, err == nil}
			mu.Lock()
			memo[m] = got
			mu.Unlock()
		}
		return got.errs, got.ok
	}
}

// draftModule – модуль по пути от корня выгрузки: вид (form, common, object, manager, recordset, valuemanager, command,
// session, application, service, external), тип метаданных (у общей команды – CommonCommand, у сервиса – HTTPService,
// WebService, IntegrationService, Bot), имя объекта (общего модуля, общей команды, сервиса), форма (команда объекта).
type draftModule struct{ kind, typ, name, form string }

var draftObjFiles = map[string]string{"ObjectModule.bsl": "object", "ManagerModule.bsl": "manager",
	"RecordSetModule.bsl": "recordset", "ValueManagerModule.bsl": "valuemanager"}

func draftModuleOf(rel string) (draftModule, bool) {
	p := strings.Split(rel, "/")
	typeOf := func(dir string) string {
		for t, d := range source.TypeDirs.All() {
			if d == dir {
				return t
			}
		}
		if dir == "Constants" { // модули менеджера значения и менеджера константы (cprobe63)
			return "Constant"
		}
		return ""
	}
	checkOf := func(dir, kind string) string { // source.CheckDirs: менеджер и формы критерия отбора и хранилища
		for t, c := range source.CheckDirs { // настроек, набор записей последовательности (cprobe74–76)
			if c[0] == dir && c[1] == kind {
				return t
			}
		}
		return ""
	}
	switch {
	case len(p) == 5 && p[0] == "CommonForms" && p[2] == "Ext" && p[3] == "Form" && p[4] == "Module.bsl":
		return draftModule{"form", "CommonForm", p[1], ""}, true
	case len(p) == 7 && p[2] == "Forms" && p[4] == "Ext" && p[5] == "Form" && p[6] == "Module.bsl" && typeOf(p[0]) != "":
		return draftModule{"form", typeOf(p[0]), p[1], p[3]}, true
	case len(p) == 7 && p[2] == "Forms" && p[4] == "Ext" && p[5] == "Form" && p[6] == "Module.bsl" &&
		checkOf(p[0], "manager") != "":
		return draftModule{"form", checkOf(p[0], "manager"), p[1], p[3]}, true
	case len(p) == 4 && p[0] == "CommonModules" && p[2] == "Ext" && p[3] == "Module.bsl":
		return draftModule{"common", "", p[1], ""}, true
	case len(p) == 4 && p[2] == "Ext" && draftObjFiles[p[3]] != "" && typeOf(p[0]) != "":
		return draftModule{draftObjFiles[p[3]], typeOf(p[0]), p[1], ""}, true
	case len(p) == 4 && p[2] == "Ext" && draftObjFiles[p[3]] != "" && checkOf(p[0], draftObjFiles[p[3]]) != "":
		return draftModule{draftObjFiles[p[3]], checkOf(p[0], draftObjFiles[p[3]]), p[1], ""}, true
	case len(p) == 4 && p[0] == "CommonCommands" && p[2] == "Ext" && p[3] == "CommandModule.bsl":
		return draftModule{"command", "CommonCommand", p[1], ""}, true
	case len(p) == 6 && p[2] == "Commands" && p[4] == "Ext" && p[5] == "CommandModule.bsl" && typeOf(p[0]) != "":
		return draftModule{"command", typeOf(p[0]), p[1], p[3]}, true
	case rel == "Ext/SessionModule.bsl":
		return draftModule{kind: "session"}, true
	case rel == "Ext/ManagedApplicationModule.bsl":
		return draftModule{kind: "application"}, true
	case len(p) == 4 && (p[0] == "HTTPServices" || p[0] == "WebServices" || p[0] == "IntegrationServices" ||
		p[0] == "Bots") && p[2] == "Ext" && p[3] == "Module.bsl": // сервис интеграции и бот – как сервис (cprobe77)
		return draftModule{"service", strings.TrimSuffix(p[0], "s"), p[1], ""}, true
	case rel == "Ext/ExternalConnectionModule.bsl":
		return draftModule{kind: "external"}, true
	}
	return draftModule{}, false
}

var draftAttrRe = pyre.MustCompile(`<Attribute\s+name="([^"]+)"`, 0)

// commonXML – XML общего модуля name: конфигурации или своего модуля расширения.
func commonXML(r *source.Repo, name string) (string, bool, error) {
	x, ok, err := r.Read("CommonModules/"+name+".xml", "") // не ObjectXML: общих модулей в TypeDirs нет
	if err != nil || ok && x != "" {
		return x, ok, err
	}
	ext, err := r.InExt("CommonModules/" + name + ".xml") // свой модуль расширения
	if err != nil || len(ext) == 0 {
		return "", false, err
	}
	return ext[0].Text, true, nil
}

// draftSides – флаги общего модуля по имени (rt.VarScope.Sides): XML черновика (drafts – если r их не содержит),
// конфигурации или своего модуля расширения; нет XML или ошибка чтения – nil (сторону модуля не судим).
func draftSides(r *source.Repo, drafts map[string]string) func(string) *rt.CommonSides {
	memo := map[string]*rt.CommonSides{}
	return func(name string) *rt.CommonSides {
		if s, ok := memo[name]; ok {
			return s
		}
		x, ok := drafts[r.Root+"/CommonModules/"+name+".xml"]
		if !ok {
			var err error
			if x, ok, err = commonXML(r, name); err != nil {
				ok = false
			}
		}
		var s *rt.CommonSides
		if ok {
			s = rt.CommonSidesOf(strings.TrimPrefix(x, "\ufeff"))
		}
		memo[name] = s
		return s
	}
}

// errs – ошибки компиляции модуля в конфигурации r (тексты конфигурации и расширений; у расширений #Вставка и
// #Удаление сняты, как их снимает платформа): что видно модулю – по каталогу, модулям приложения, метаданным объекта и
// Form.xml, как у прогона (rt.extCompileErrs, flows: Facts.Object, Facts.Predef, Facts.Common).
func (m draftModule) errs(r *source.Repo) ([]rt.CompileErr, error) {
	return m.errsRaw(r, nil, nil)
}

// errsRaw – errs с текстами черновика как есть (draftRaw) вместо файлов r: #Вставка без пары и строки вставок
// (rt.ExtInserts) видно только до снятия; xmls – расширения, у которых XML объекта модуля – из черновика (draftObjXML).
func (m draftModule) errsRaw(r *source.Repo, raw map[string]string, xmls map[string]bool) ([]rt.CompileErr, error) {
	ctx, in, prep, err := m.compileIn(r, raw, xmls)
	if err != nil || ctx == nil {
		return nil, err
	}
	out := append(rt.ModuleCompileErrs(ctx, in), prep...)
	slices.SortStableFunc(out, func(a, b rt.CompileErr) int { return a.Line - b.Line })
	return out, nil
}

// refs – обращения модуля к объектам через менеджеры (rt.ManagerRefs) в r с текстами черновика raw.
func (m draftModule) refs(r *source.Repo, raw map[string]string) ([]rt.ManagerRef, error) {
	ctx, in, _, err := m.compileIn(r, raw, nil)
	if err != nil || ctx == nil {
		return nil, err
	}
	return rt.ManagerRefs(ctx, in), nil
}

// compileScope – что видно любому модулю конфигурации r у проверки компиляции: экспортные процедуры глобальных общих
// модулей, общие модули, переменные модулей приложения; и каталог r.
func compileScope(r *source.Repo) (rt.CompileIn, *source.Catalog, error) {
	cat, err := r.Catalog()
	if err != nil {
		return rt.CompileIn{}, nil, err
	}
	var app []base.ModuleText
	for _, k := range []string{"application", "ordinaryapplication"} {
		got, err := r.ModuleTexts(k, "", "")
		if err != nil {
			return rt.CompileIn{}, nil, err
		}
		for _, x := range got {
			app = append(app, base.ModuleText{Origin: x.From, Text: x.Text})
		}
	}
	return rt.CompileIn{Global: cat.Global, Scope: &rt.VarScope{Common: cat.Common, App: rt.AppVars(app),
		Sides: draftSides(r, nil), Global: cat.Global}}, cat, nil
}

// compileIn – контекст модуля и что нужно проверке его компиляции (errsRaw) и ошибки #Вставка расширений; ctx nil –
// модуля нет.
func (m draftModule) compileIn(r *source.Repo, raw map[string]string, xmls map[string]bool) (*base.ModuleCtx,
	rt.CompileIn, []rt.CompileErr, error) {
	ms, err := m.modules(r)
	ms = withRaw(ms, raw)
	if err != nil || len(ms) == 0 {
		return nil, rt.CompileIn{}, nil, err
	}
	texts := make([]base.ModuleText, len(ms))
	var prep []rt.CompileErr // #Вставка и #Удаление без пары у расширения: их видно только до снятия
	for i, x := range ms {
		t := x.Text
		if strings.HasPrefix(x.From, "расширение ") {
			prep = append(prep, rt.InsertErrors(t, true)...)
			t = checkExtPrep(t)
		}
		texts[i] = base.ModuleText{Origin: x.From, Text: t}
	}
	in, cat, err := compileScope(r)
	if err != nil {
		return nil, rt.CompileIn{}, nil, err
	}
	kind := m.kind
	if kind == "valuemanager" {
		kind = "object"
	}
	typ := m.typ // у формы, общего модуля, модуля команды и сервиса тип не нужен (как у прогона)
	if m.kind == "form" || m.kind == "common" || m.kind == "command" || m.kind == "service" {
		typ = ""
	}
	ctx := base.NewModuleCtx(kind, m.name, texts, typ, false)
	switch m.kind {
	case "form":
		x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
		if err != nil {
			return nil, rt.CompileIn{}, nil, err
		}
		if ok { // реквизиты формы неизвестны – переменные не проверяются
			attrs := py.NewDict[string, *base.FormAttr]()
			for _, g := range draftAttrRe.FindIter(x) {
				attrs.Set(py.Lower(g.Group(1)), &base.FormAttr{Name: g.Group(1)})
			}
			in.Own, in.Texts = attrs, texts
		}
	case "common":
		x, ok, err := commonXML(r, m.name)
		if err != nil {
			return nil, rt.CompileIn{}, nil, err
		}
		if ok {
			in.Sides = rt.CommonSidesOf(x)
		}
	case "command", "session", "application", "service", "external": // своих имён нет – только переменные модуля
		in.Texts = texts
	default:
		ctx.Obj = m.name
		md, err := draftMeta(r, m.typ, m.name)
		if err != nil {
			return nil, rt.CompileIn{}, nil, err
		}
		var predef []string
		if kind == "manager" {
			if predef, err = r.ExtPredefinedNames(m.typ, m.name); err != nil {
				return nil, rt.CompileIn{}, nil, err
			}
		}
		if own := rt.ObjNames(ctx, md, cat.Attrs, predef); own != nil {
			in.Own, in.Texts = own, texts
			if m.kind == "object" {
				hidden, err := draftHidden(r, m.typ, m.name, ms, xmls)
				if err != nil {
					return nil, rt.CompileIn{}, nil, err
				}
				if hidden != nil {
					asis := make([]base.ModuleText, len(ms)) // тексты до снятия #Вставка
					for i, x := range ms {
						asis[i] = base.ModuleText{Origin: x.From, Text: x.Text}
					}
					in.Own = &rt.ExtNames{Names: own, Hidden: hidden, Inserts: rt.ExtInserts(asis)}
				}
			}
		}
	}
	return ctx, in, prep, nil
}

// draftHidden – rt.HiddenNames модуля объекта t.name: тексты модуля (ms) из расширений, у которых XML объекта нет или
// он из черновика (xmls – происхождения «расширение Имя»: видны реквизиты и ТЧ, которые этот XML заимствует или
// добавляет). Своего объекта расширения (в основной конфигурации его нет) это не касается – nil.
func draftHidden(r *source.Repo, t, name string, ms []source.Module, xmls map[string]bool) (map[string]map[string]bool, error) {
	x, ok, err := r.ObjectXML(t, name)
	if err != nil || !ok || x == "" {
		return nil, err
	}
	bm, err := meta.LoadMeta(x)
	if err != nil {
		return nil, nil
	}
	exts, err := r.ObjectXMLExt(t, name)
	if err != nil {
		return nil, err
	}
	described := map[string]bool{}
	listed := map[string]map[string]bool{}
	for _, e := range exts {
		o := "расширение " + e.Ext
		em, err := meta.LoadMeta(e.Text)
		if !xmls[o] || err != nil {
			described[o] = true
			continue
		}
		names := map[string]bool{}
		for n := range em.Attrs.All() {
			names[py.Lower(n)] = true
		}
		for n := range em.TS.All() {
			names[py.Lower(n)] = true
		}
		listed[o] = names
	}
	var origins []string
	for _, m := range ms {
		if strings.HasPrefix(m.From, "расширение ") && !described[m.From] {
			origins = append(origins, m.From)
		}
	}
	return rt.HiddenNames(bm, origins, listed), nil
}

// draftObjXML – расширения черновика (происхождение «расширение Имя»), в которых есть XML объекта модуля rel (путь от
// корня выгрузки: Вид/Имя/Ext/Файл.bsl → Вид/Имя.xml).
func draftObjXML(r *source.Repo, rel string, drafts map[string]string) map[string]bool {
	parts := strings.Split(rel, "/")
	if r.ExtRoot == r.Root || len(parts) < 2 {
		return nil
	}
	obj := "/" + parts[0] + "/" + parts[1] + ".xml"
	out := map[string]bool{}
	for p := range drafts {
		rest, in := strings.CutPrefix(p, r.ExtRoot+"/")
		if ext, ok := strings.CutSuffix(rest, obj); in && ok && !strings.Contains(ext, "/") {
			out["расширение "+ext] = true
		}
	}
	return out
}

// draftRaw – тексты черновика как есть (drafts) модуля rel (путь от корня выгрузки) по происхождению модуля
// (source.Module.From): «конфигурация» и «расширение Имя». BOM снят, как при чтении файла (checkStyle ставит его по
// файлу графа: иначе «#Если» первой строки – не оператор, и на последнем #КонецЕсли – «Пропущен оператор
// препроцессора Если»; черновик D1, 03.11).
func draftRaw(r *source.Repo, rel string, drafts map[string]string) map[string]string {
	out := map[string]string{}
	if t, ok := drafts[r.Root+"/"+rel]; ok {
		out["конфигурация"] = strings.TrimPrefix(t, "\ufeff")
	}
	if r.ExtRoot == r.Root {
		return out
	}
	for p, t := range drafts {
		rest, in := strings.CutPrefix(p, r.ExtRoot+"/")
		if ext, ok := strings.CutSuffix(rest, "/"+rel); in && ok && !strings.Contains(ext, "/") {
			out["расширение "+ext] = strings.TrimPrefix(t, "\ufeff")
		}
	}
	return out
}

// withRaw – тексты ms, где у происхождения есть текст черновика как есть (draftRaw), – он; ms не меняется.
func withRaw(ms []source.Module, raw map[string]string) []source.Module {
	if len(raw) == 0 {
		return ms
	}
	out := slices.Clone(ms)
	for i, x := range out {
		if t, ok := raw[x.From]; ok {
			out[i].Text = t
		}
	}
	return out
}

// modules – тексты модуля в конфигурации r: основной конфигурации и расширений (как есть, с #Вставка и #Удаление).
func (m draftModule) modules(r *source.Repo) ([]source.Module, error) {
	switch m.kind {
	case "form":
		return r.FormModules(m.typ, m.name, m.form)
	case "common":
		return r.ModuleTexts("common", "", m.name)
	case "command":
		return r.CommandModules(m.typ, m.name, m.form)
	case "session", "application", "external":
		return r.ModuleTexts(m.kind, "", "")
	}
	return r.ModuleTexts(m.kind, m.typ, m.name)
}

// apply – перехваты модуля в конфигурации r, с которыми 1С не применит расширение (rt.ApplyErrors).
func (m draftModule) apply(r *source.Repo) ([]rt.ApplyErr, error) {
	return m.applyRaw(r, nil)
}

// applyRaw – apply с текстами черновика как есть (draftRaw): текст &ИзменениеИКонтроль сверяется без #Вставка, а в
// файлах r они уже сняты (checkExtPrep: вставленный код остался) – иначе каждый метод со вставкой «не соответствует»
// (черновики SDD C1–C5 на ERP 2.6, 03.11: по 11 ложных; 1С /CheckCanApplyConfigurationExtensions – без замечаний).
func (m draftModule) applyRaw(r *source.Repo, raw map[string]string) ([]rt.ApplyErr, error) {
	ms, err := m.modules(r)
	ms = withRaw(ms, raw)
	if err != nil {
		return nil, err
	}
	texts := make([]base.ModuleText, len(ms))
	for i, x := range ms {
		texts[i] = base.ModuleText{Origin: x.From, Text: x.Text}
	}
	return rt.ApplyErrors(m.kind, m.typ, texts), nil
}

// draftMeta – метаданные объекта с расширениями (как Facts.Object прогона); нет или не разобрались – nil.
func draftMeta(r *source.Repo, t, name string) (*meta.Meta, error) {
	var x string
	var ok bool
	var ext []source.ExtText
	var err error
	c, plain := source.CheckDirs[t]
	dir := c[0]
	if t == "Constant" {
		dir, plain = "Constants", true
	}
	if plain { // констант и видов source.CheckDirs в TypeDirs нет (ObjectXML)
		if x, ok, err = r.Read(dir+"/"+name+".xml", ""); err == nil {
			ext, err = r.InExt(dir + "/" + name + ".xml")
		}
	} else if x, ok, err = r.ObjectXML(t, name); err == nil {
		ext, err = r.ObjectXMLExt(t, name)
	}
	if err != nil {
		return nil, err
	}
	if !ok || x == "" { // свой объект расширения
		if len(ext) == 0 {
			return nil, nil
		}
		x, ext = ext[0].Text, ext[1:]
	}
	md, err := meta.LoadMeta(x)
	if err == nil {
		md, err = meta.MergeMeta(md, ext)
	}
	if err != nil {
		return nil, nil
	}
	return md, nil
}

// withCompile – раздел об ошибках компиляции 1С в модулях черновика (draftCompile) – перед первым разделом отчёта.
func withCompile(text string, items []string) string {
	return withCompileIntro(text, items, "В модулях черновика ошибки компиляции (так их находит CheckConfig 1С 8.3.27): "+
		"модуль с такой ошибкой 1С не компилирует целиком – не работает ни одна его процедура, в том числе вне сценария "+
		"этой проверки. Исправь. Реквизиты формы компилятор берёт из Form.xml (с расширениями): реквизит из «Работы "+
		"вручную» добавь в Form.xml формы в черновике, созданный ИзменитьРеквизиты читай как ЭтаФорма[\"Имя\"].")
}

// withCompileIntro – withCompile с вступлением intro (у влитой правки – своё, check_merged.go).
func withCompileIntro(text string, items []string, intro string) string {
	if len(items) == 0 {
		return text
	}
	section := "## Что 1С не скомпилирует – " + strconv.Itoa(len(items)) + "\n" + intro + "\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
