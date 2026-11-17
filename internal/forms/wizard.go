// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/wizard.py
//
// Мастер «Форма из конфигурации» лаборатории форм: найти объект, выбрать форму, собрать её «как есть» и спросить
// параметры, от которых зависит её вид. Параметры – журнал исполнения кода формы при открытии (FormInputs, со
// свойствами связей – links), опции элементов формы и открытая вкладка. Ответы – плоский словарь (как у Python):
// "open", "page:<Группа>", "data:", "param:", "const:", "input:", "fo:", "vis:", "sample:", "records:", "rights",
// "right:", "width", "print_command", "variant", "setting:", "report_result", "press:".
package forms

import (
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// formTypes – FORM_TYPES: виды объектов с формами (без перечислений и общих форм).
var formTypes = func() []string {
	var out []string
	for _, t := range source.TypeDirs.Keys() {
		if t != "Enum" && t != "CommonForm" {
			out = append(out, t)
		}
	}
	return out
}()

// роли основных форм объекта
var formRoles = [][2]string{{"DefaultObjectForm", "основная форма объекта"}, {"DefaultListForm", "основная форма списка"},
	{"DefaultChoiceForm", "основная форма выбора"}, {"DefaultForm", "основная форма"},
	{"DefaultRecordForm", "основная форма записи"}}

// ---------- выбор формы ----------

// WizardFind – find: объекты с формами по словам запроса: [{type, kind, name, ref, synonym}].
func WizardFind(repo *source.Repo, query string, limit int) L {
	InstallLinks() // импорт wizard у Python
	out := newL()
	if py.Strip(query) == "" {
		return out
	}
	hits := must(source.FindObjects(repo, query, formTypes, limit))
	syn := must(repo.Synonyms())
	var missing []source.Object
	for _, h := range hits {
		if s, _ := syn.Get(h); s == "" && len(missing) < 8 {
			missing = append(missing, h)
		}
	}
	got := must(source.Pmap(missing, func(h source.Object) (string, error) {
		var s string
		if e := catchPy(func() { s = objectSynonym(repo, h.Type, h.Name) }); e != nil {
			return "", e
		}
		return s, nil
	}))
	extra := map[source.Object]string{}
	for i, h := range missing {
		extra[h] = got[i]
	}
	for _, h := range hits {
		s, _ := syn.Get(h)
		if s == "" {
			s = extra[h]
		}
		if s == "" {
			s = humanize(h.Name)
		}
		k := ruOf(h.Type)
		out.Append(newD("type", h.Type, "kind", k, "name", h.Name, "ref", k+"."+h.Name, "synonym", s))
	}
	return out
}

func objectSynonym(repo *source.Repo, t, n string) string {
	x, ok := must2(repo.ObjectXML(t, n))
	if !ok || x == "" {
		return ""
	}
	return must(meta.LoadMeta(x)).Synonym
}

// wizMeta – _meta: метаданные объекта с расширениями; нет объекта – SourceError.
func wizMeta(repo *source.Repo, t, name string) *meta.Meta {
	x, ok := must2(repo.ObjectXML(t, name))
	if !ok {
		raise(&source.SourceError{Msg: ruOf(t) + "." + name + " не найден в исходниках"})
	}
	return must(meta.MergeMeta(must(meta.LoadMeta(x)), must(repo.ObjectXMLExt(t, name))))
}

// formKind – _form_kind: вид формы по типу основного реквизита: объект, список, запись регистра, обработка, отчёт.
func formKind(xml string) string {
	root := parseXML(xml)
	attrs := root.Find(F + "Attributes")
	if attrs == nil {
		return "other"
	}
	for _, a := range attrs.Children {
		if fx(a, "MainAttribute") != "true" {
			continue
		}
		types := strings.Join(must(meta.Types(a)), " ")
		switch {
		case strings.Contains(types, "DynamicList"):
			return "list"
		case strings.Contains(types, "DataProcessorObject"):
			return "processor"
		case strings.Contains(types, "ReportObject"):
			return "report"
		case strings.Contains(types, "RecordManager"):
			return "record"
		case strings.Contains(types, "RecordSet"):
			return "records"
		case strings.Contains(types, "Object."):
			return "object"
		}
	}
	return "other"
}

// ObjectForms – object_forms: формы объекта для первого шага: {"object", "forms": [{name, synonym, roles, origin,
// kind, fields, tables, pages, empty}], "print_forms"} – основные формы первыми; empty – в Form.xml нет элементов.
func ObjectForms(repo *source.Repo, ref string) D {
	InstallLinks() // импорт wizard у Python
	t, name, _, err := source.ParseObject(ref)
	if err != nil {
		raise(err)
	}
	m := wizMeta(repo, t, name)
	roles := map[string][]string{}
	for _, r := range formRoles {
		if f, _ := m.Defaults.Get(r[0]); f != "" {
			roles[f] = append(roles[f], r[1])
		}
	}
	// основная форма – общая форма конфигурации: её открывает платформа, в формах объекта её нет
	def := must(repo.DefaultForm(t, m.Defaults))
	own := slices.Clone(m.Forms)
	if source.CommonForm(def) != "" {
		if _, ok := roles[def]; !ok {
			roles[def] = []string{"основная форма"}
		}
		own = append([]string{def}, own...)
	}
	one := func(form string) D {
		xml, origin, ok := must3(repo.FormXML(t, name, form))
		md, _ := must2(repo.FormMd(t, name, form))
		syn := synonymOf(md)
		if syn == "" {
			if cf := source.CommonForm(form); cf != "" {
				syn = humanize(cf)
			} else {
				syn = humanize(form)
			}
		}
		org := origin
		switch {
		case source.CommonForm(form) != "" && ok:
			org = "общая форма конфигурации"
		case !ok || origin == "конфигурация":
			org = ""
		}
		out := newD("name", form, "synonym", syn, "roles", strs(roles[form]), "origin", org)
		if !ok {
			out.Set("managed", false)
			return out
		}
		s := SummarizeForm(xml, m)
		kids := parseXML(xml).Find(F + "ChildItems")
		pages := items(idx(s, "pages"))
		if len(pages) > 10 {
			pages = pages[:10]
		}
		out.Set("managed", true)
		out.Set("kind", formKind(xml))
		out.Set("fields", idx(s, "fields"))
		out.Set("tables", idx(s, "tables"))
		out.Set("pages", newL(pages...))
		out.Set("empty", kids == nil || len(kids.Children) == 0)
		return out
	}
	forms := must(source.Pmap(own, func(f string) (D, error) {
		var d D
		if e := catchPy(func() { d = one(f) }); e != nil {
			return nil, e
		}
		return d, nil
	}))
	var first []D
	for _, r := range formRoles {
		for _, f := range forms {
			if dv, _ := m.Defaults.Get(r[0]); (dv != "" && pyEq(dv, idx(f, "name"))) || pyEq(idx(f, "name"), def) {
				first = append(first, f)
			}
		}
	}
	byName := newD()
	for _, f := range append(first, forms...) {
		byName.Set(pyStr(idx(f, "name")), f)
	}
	formsOut := newL()
	for _, v := range byName.All() {
		formsOut.Append(v)
	}
	// печатные формы объекта – команды печати (соглашение библиотеки, printcmd): форма печати с их параметрами
	prints, printErr := newL(), ""
	if e := catchPy(func() {
		for _, c := range PrintCommands(repo, t, name) {
			x := newD()
			for _, k := range []string{"key", "title", "template", "manager", "form", "note", "usable"} {
				x.Set(k, idx(c, k))
			}
			prints.Append(x)
		}
	}); e != nil {
		prints, printErr = newL(), e.Msg
	}
	syn := m.Synonym
	if syn == "" {
		syn = humanize(name)
	}
	out := newD("object", newD("type", t, "kind", ruOf(t), "name", name, "ref", ruOf(t)+"."+name, "synonym", syn),
		"forms", formsOut, "print_forms", prints)
	if printErr != "" {
		out.Set("print_error", printErr)
	}
	return out
}

// ---------- сборка с ответами ----------

// pyIntOf – int(v) Python: число, булево, строка с целым (пробелы по краям, «_» между цифрами).
func pyIntOf(v any) int {
	switch x := v.(type) {
	case bool:
		if x {
			return 1
		}
		return 0
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case *big.Int:
		return int(x.Int64())
	case string:
		s := strings.ReplaceAll(py.Strip(x), "_", "")
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
		py.Throw("ValueError", "invalid literal for int() with base 10: "+py.ReprStr(x))
	}
	py.Throw("TypeError", "int() argument must be a string, a bytes-like object or a real number, not '"+typeName(v)+"'")
	return 0
}

// AnswersToForm – answers_to_form: ответы мастера → (поля формы холста: data, existing, rights, width,
// sample_data, steps; значения функциональных опций). Открытая вкладка (page:) сюда не входит.
func AnswersToForm(answers D) (D, D) {
	f, fo, data, rights, vis := newD("sample_data", newD()), newD(), newD(), newD(), newD()
	for k, v := range orD(answers).All() {
		if v == nil {
			continue
		}
		kind, name, _ := strings.Cut(k, ":")
		if kind == "page" {
			continue
		}
		switch {
		case k == "variant":
			data.Set("Параметры.КлючВарианта", v) // вариант отчёта: форму открывают с его ключом
		case kind == "setting":
			data.Set("Настройки."+name, v) // быстрая настройка отчёта (идентификатор настройки)
		case k == "open":
			switch {
			case pyEq(v, "existing"):
				f.Set("existing", true)
			case pyEq(v, "basis"):
				data.Set("Параметры.Основание", true)
			case pyEq(v, "copy"):
				data.Set("Параметры.ЗначениеКопирования", true)
			}
		case kind == "data":
			data.Set(name, v)
		case kind == "input":
			setdefaultL(f, "change").Append(newL(name, v)) // поле открытой формы: после открытия, с ПриИзменении
		case kind == "param":
			data.Set("Параметры."+name, v)
		case kind == "const":
			data.Set("Константы."+name, v)
		case kind == "fo":
			fo.Set(name, truthy(v))
		case kind == "vis":
			vis.Set(name, truthy(v))
		case kind == "sample":
			asD(idx(f, "sample_data")).Set(name, v) // данные базы примера: источник → значение
		case kind == "records" && isL(v):
			setdefaultD(f, "sample_records").Set(name, v) // записи объекта примера: «Вид.Объект» → [записи]
		case k == "rights":
			if pyEq(v, "full") || pyEq(v, "readonly") {
				rights.Set("*", v)
			}
		case kind == "right":
			rights.Set(name, truthy(v))
		case k == "width" && truthy(v):
			f.Set("width", pyIntOf(v))
		case k == "report_result":
			f.Set("report_result", v) // результат отчёта: sample – пример данных, none – нет
		case kind == "press" && name != "" && py.IsDigitStr(pyStr(v)) && pyIntOf(v) > 0:
			// форма после нажатий аналитика: команда формы name нажата v раз, строки таблиц перед нажатием отмечены
			f.Set("steps", newD("press", name, "times", pyIntOf(v), "tick", true))
		}
	}
	if data.Len() > 0 {
		f.Set("data", data)
	}
	if rights.Len() > 0 {
		f.Set("rights", rights)
	}
	if vis.Len() > 0 {
		f.Set("visible", vis)
	}
	return f, fo
}

// AutoRounds – AUTO_ROUNDS: пересборок, чтобы подобрать параметры открытия.
const AutoRounds = 3

var (
	// (repo@коммит, base, form, команда печати) → параметры открытия, с которыми форма открылась в прошлый раз
	assumedMemo = map[string]D{}
	assumedMu   sync.Mutex
)

// profileKey – PROFILE_KEYS: ответы, которые хранит профиль конфигурации.
func profileKey(k string) bool {
	return strings.HasPrefix(k, "sample:") || strings.HasPrefix(k, "const:") || strings.HasPrefix(k, "records:")
}

// ResetWizard – кеш подобранных параметров открытия пуст (стенд: вход с нуля).
func ResetWizard() {
	assumedMu.Lock()
	clear(assumedMemo)
	assumedMu.Unlock()
}

// planQuestions – вопросы плана: шаги, «Дополнительно» и other.
func planQuestions(plan D) []D {
	var out []D
	for _, s := range items(idx(plan, "steps")) {
		for _, q := range items(idx(s, "items")) {
			out = append(out, q.(D))
		}
	}
	for _, g := range items(idx(plan, "more")) {
		for _, q := range items(idx(g, "items")) {
			out = append(out, q.(D))
		}
	}
	for _, q := range items(or(get(plan, "other"), newL())) {
		out = append(out, q.(D))
	}
	return out
}

// Build – build: сборка мастера (buildAuto) с профилем конфигурации: profile – данные примера, сохранённые раньше,
// стоят под ответами. У вопроса данных – откуда значение (origin) и сохранённое значение (saved). sessionDate – дата
// сеанса «ДД.ММ.ГГГГ», "" – сегодня.
func Build(repoName, baseRef, form string, answers D, cache *CanvasCache, profile D, sessionDate string) D {
	return BuildCells(repoName, baseRef, form, answers, cache, profile, sessionDate, nil)
}

// BuildCells – Build в режиме ячеек (canvas.CELLS_RUN): cells – коробка, куда сборка кладёт журнал, значения и листы
// (nil – не режим ячеек).
func BuildCells(repoName, baseRef, form string, answers D, cache *CanvasCache, profile D, sessionDate string,
	cells *CellsBox) D {
	return buildCells(repoName, baseRef, form, answers, cache, profile, sessionDate, cells, nil)
}

// buildCells – BuildCells; x – сборка сверх оракула (base.Ext: данные базы клиента, ext_base.go), nil – как у Python.
func buildCells(repoName, baseRef, form string, answers D, cache *CanvasCache, profile D, sessionDate string,
	cells *CellsBox, x *buildExt) D {
	InstallLinks() // импорт wizard у Python: журнал входов – со свойствами (links)
	own := dcopy(answers)
	prof := newD()
	for k, v := range orD(profile).All() {
		if profileKey(k) && v != nil {
			prof.Set(k, v)
		} else if x != nil && extKey(k) && v != nil {
			x.take(k, v, prof) // опция и параметр сеанса тенанта
		}
	}
	res := buildAuto(repoName, baseRef, form, merge(prof, own), cache, sessionDate, cells, x)
	plan := asD(idx(res, "plan"))
	if first := orD(get(plan, "defaults")); first.Len() > 0 {
		// пустые поля-ссылки – первым непустым из списка (предопределённым): сборка заново с ним
		own = merge(own, first)
		res = buildAuto(repoName, baseRef, form, merge(prof, own), cache, sessionDate, cells, x)
		plan = asD(idx(res, "plan"))
		plan.Set("defaults", merge(first, orD(get(plan, "defaults"))))
	}
	for _, q := range planQuestions(plan) {
		k := pyStr(idx(q, "key"))
		if x != nil {
			// сверх оракула: и опции, «из вашей базы» – ключи base_data.keys
			if profileKey(k) || extKey(k) {
				q.Set("origin", x.origin(k, own, prof))
				if v, ok := prof.Get(k); ok {
					q.Set("saved", v)
				} else if v, ok := x.saved.Get(k); ok {
					q.Set("saved", v)
				}
			}
			continue
		}
		if !profileKey(k) {
			continue
		}
		switch {
		case own.Has(k):
			q.Set("origin", "answer")
		case prof.Has(k):
			q.Set("origin", "profile")
		default:
			q.Set("origin", "example")
		}
		if v, ok := prof.Get(k); ok {
			q.Set("saved", v)
		}
	}
	return res
}

func tookSince(t0 time.Time) any { return round1(Fl(CanvasClock().Sub(t0).Seconds())).Any() }

// buildAuto – _build_auto: форма конфигурации с ответами мастера → узлы редактора, план вопросов, места элементов.
// Форму, которую обработчик открытия прерывает без параметров, мастер открывает сам: параметры открытия из условия
// отказа, на которые пользователь не ответил, считает заполненными и пересобирает, пока форма не откроется.
func buildAuto(repoName, baseRef, form string, answers D, cache *CanvasCache, sessionDate string, cells *CellsBox,
	x *buildExt) D {
	answers, t0 := dcopy(answers), CanvasClock()
	key := keyOf(newL(rkey(CanvasRepo(repoName, false)), baseRef, nameOrNone0(form), get(answers, "print_command")))
	assumedMu.Lock()
	known := assumedMemo[key]
	assumedMu.Unlock()
	if known == nil {
		known = newD("params", newD(), "blocker", newD())
	}
	pre := newD()
	for k, v := range asD(idx(known, "params")).All() {
		if !answers.Has(k) {
			pre.Set(k, v)
		}
	}
	first := buildOnce(repoName, baseRef, form, merge(answers, pre), cache, sessionDate, cells, x)
	res := first
	assumed := dcopy(pre)
	blocker := idx(known, "blocker")
	if bl := items(idx(idx(first, "plan"), "blockers")); len(bl) > 0 {
		blocker = bl[0]
	}
	for range AutoRounds {
		plan := asD(idx(res, "plan"))
		if !truthy(idx(plan, "blockers")) {
			break
		}
		var more []string
		for _, s := range items(idx(plan, "steps")) {
			for _, it := range items(idx(s, "items")) {
				k := pyStr(idx(it, "key"))
				if truthy(get(it, "blocks")) && strings.HasPrefix(k, "param:") && !answers.Has(k) && !assumed.Has(k) {
					more = append(more, k)
				}
			}
		}
		if len(more) == 0 {
			break
		}
		for _, k := range more {
			assumed.Set(k, true)
		}
		res = buildOnce(repoName, baseRef, form, merge(answers, assumed), cache, sessionDate, cells, x)
	}
	if assumed.Len() > 0 && !truthy(idx(idx(res, "plan"), "blockers")) {
		assumedMu.Lock()
		assumedMemo[key] = newD("params", assumed, "blocker", blocker)
		assumedMu.Unlock()
		params := newL()
		for _, k := range assumed.Keys() {
			_, n, _ := strings.Cut(k, ":")
			params.Append(newD("key", k, "label", humanize(n)))
		}
		asD(idx(res, "plan")).Set("opened_by", newD("handler", getOr(blocker, "handler", ""),
			"message", getOr(blocker, "message", ""), "params", params))
		res.Set("took", tookSince(t0))
		return res
	}
	if pre.Len() > 0 {
		assumedMu.Lock()
		delete(assumedMemo, key) // подобранное больше не открывает форму – ответ без подбора
		assumedMu.Unlock()
		first = buildOnce(repoName, baseRef, form, answers, cache, sessionDate, cells, x)
	}
	if assumed.Len() > 0 {
		// параметры, с которыми форма открылась бы, мастер не подобрал – вопросы не обязательные, отказ – с пометкой
		plan := asD(idx(first, "plan"))
		for _, b := range items(idx(plan, "blockers")) {
			b.(D).Set("unassumed", true)
		}
		for _, s := range items(idx(plan, "steps")) {
			for _, it := range items(idx(s, "items")) {
				if truthy(get(it, "blocks")) && strings.HasPrefix(pyStr(idx(it, "key")), "param:") {
					it.(D).Set("required", false)
				}
			}
		}
	}
	first.Set("took", tookSince(t0))
	return first
}

// nameOrNone0 – form or None: пустое имя формы – None.
func nameOrNone0(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// buildOnce – _build_once: одна сборка с ответами как есть – без подбора параметров открытия.
func buildOnce(repoName, baseRef, form string, answers D, cache *CanvasCache, sessionDate string, cells *CellsBox,
	x *buildExt) D {
	repo := CanvasRepo(repoName, false)
	t, name, form0p, err := source.ParseObject(baseRef)
	if err != nil {
		raise(err)
	}
	m := wizMeta(repo, t, name)
	if form == "" && form0p != nil {
		form = *form0p
	}
	if form == "" {
		form = must(repo.DefaultForm(t, m.Defaults))
	}
	// печатная форма (ответ print_command): форма печати, открытая командой печати объекта, – с её параметрами
	cmdKey := get(answers, "print_command")
	var cmd D
	if truthy(cmdKey) {
		cmd = PrintFind(repo, t, name, pyStr(cmdKey))
		if cmd == nil {
			py.Throw("ValueError", baseRef+": нет команды печати «"+pyStr(cmdKey)+"» (в конфигурации её больше нет)")
		}
		form = pyStr(idx(cmd, "form"))
	}
	if form == "" {
		py.Throw("ValueError", baseRef+": не указана форма и нет формы по умолчанию")
	}
	fields, fo := AnswersToForm(answers)
	if !fields.Has("report_result") {
		fields.Set("report_result", "sample") // форма отчёта в мастере – сразу с примером результата
	}
	width := pop(fields, "width")
	// форму открывают сегодня: дата сеанса – сегодняшняя; у регрессии – день, когда снят эталон
	sdate := sessionDate
	if sdate == "" {
		sdate = CanvasClock().Format("02.01.2006")
	}
	f := newD("base", ruOf(t)+"."+name, "form", form, "session_date", sdate)
	for k, v := range fields.All() {
		f.Set(k, v)
	}
	if cmd != nil {
		f.Set("params", idx(cmd, "params"))
	}
	if x != nil {
		x.spec(f) // сверх оракула: опции из базы, параметры сеанса тенанта
	}
	cspec := newD("repo", repoName, "forms", newL(f), "functional_options", fo)
	info, t0 := newD(), CanvasClock()
	spec, hints := resolveCached(f, cspec, false, info, cache, cells)
	if truthy(width) {
		spec.Set("width", width)
	}
	ApplyPages(spec, answers)
	defaults := newD()
	xml, origin, hasXML := must3(repo.FormXML(t, name, form))
	if !hasXML {
		xml = ""
	}
	examples := applyFieldExamples(spec, xml, hasXML, m, repo, t, answers, defaults)
	trace := newD()
	nodes := CompileForm(spec, [2]any{0, 0}, trace)
	errs, warns := Validate(nodes, true)
	places := newD()
	for n, v := range asD(getOr(trace, "items", newD())).All() {
		hid := 0
		if truthy(get(v, "hidden")) {
			hid = 1
		}
		places.Set(n, newL(append(slices.Clone(items(idx(v, "rect"))), hid)...))
	}
	var answered []string
	for _, k := range orD(answers).Keys() {
		if strings.HasPrefix(k, "page:") {
			answered = append(answered, strings.TrimPrefix(k, "page:"))
		}
	}
	view := newWizView(xml, spec, get(info, "decided"), get(info, "unknown"), answered, nil, get(info, "fo_lists"))
	// колонки таблиц и кнопки панелей – место для подсветки; не влезшие в ширину таблицы и в панель на холсте не видны
	cols := merge(TableColumns(xml, spec, asD(getOr(trace, "items", newD()))),
		ButtonPlaces(xml, spec, items(getOr(trace, "buttons", newL())), view.tree))
	for n, r := range cols.All() {
		if truthy(r) {
			places.Set(n, r)
		} else if r == nil {
			view.undrawn[n] = true
		}
	}
	modules := must(repo.FormModules(t, name, form))
	bl := blockers(hints, modules)
	// подписи элементов: кнопки панелей – по заголовку Form.xml (в FormSpec у них имени нет)
	titles := newD()
	if xml != "" {
		titles = buttonTitles(parseXML(xml))
	}
	titles = merge(titles, titlesOf(spec))
	fattrs := formAttrTitles(xml, m)
	attrs := map[string]bool{}
	for _, k := range fattrs.Keys() {
		attrs[k] = true
	}
	for _, k := range m.Attrs.Keys() {
		attrs[k] = true
	}
	owners := dataOwners(items(get(info, "data_decided")), modules, repo, attrs)
	for _, o := range owners {
		o.words = callWords(o.call, repo)
	}
	objMods := must(repo.ModuleTexts("object", t, name))
	plan := makePlan(info, m, fattrs, FoSynonyms(repo), titles, places, planArgs{
		blockers: bl, view: view, compared: compared(append(slices.Clone(modules), objMods...)),
		service: serviceParams(modules), choices: fieldChoices(xml), owners: owners, answers: answers,
		constTypes: constTypes(repo, get(info, "consts")), rightTitles: rightTitles(repo, get(info, "rights"))})
	// значение поля без ответа – пример мастера: подсказка у поля ввода
	for _, g := range items(idx(plan, "more")) {
		for _, it := range items(idx(g, "items")) {
			var hit any
			for _, a := range items(or(get(it, "affects"), newL())) {
				if v, ok := examples.Get(pyStr(idx(a, "name"))); ok {
					hit = v
					break
				}
			}
			if truthy(get(it, "field")) && truthy(hit) {
				it.(D).Set("example", hit)
			}
		}
	}
	// значение каждого поля на виду – вопросом: тем, что уже есть, или вводом пользователя в открытую форму (input:)
	inputs, values, stale := fieldInputs(spec, xml, m, repo, places, view, plan, answers, examples)
	if len(inputs) > 0 {
		more := asL(idx(plan, "more"))
		at := more.Len()
		for i, g := range *more {
			if pyEq(idx(g, "id"), "width") {
				at = i
				break
			}
		}
		more.Insert(at, newD("id", "inputs", "title", "Значения полей", "items", lOf(inputs)))
	}
	plan.Set("values", values)
	for _, s := range stale {
		asL(idx(plan, "other")).Append(s)
	}
	// пустое поле-ссылка – первый непустой из списка (предопределённый): ответом, без вопроса аналитику
	dflt := newD()
	for n, v := range defaults.All() {
		k := "input:" + n
		if orD(answers).Has(k) {
			continue
		}
		if slices.ContainsFunc(inputs, func(q D) bool { return pyEq(idx(q, "key"), k) }) {
			dflt.Set(k, v)
		}
	}
	plan.Set("defaults", dflt)
	// шапка элемента в мастере: элементы на холсте и те, на которые влияют вопросы (скрытые тоже)
	affected := map[string]bool{}
	for _, n := range places.Keys() {
		affected[n] = true
	}
	for _, x := range planQuestions(plan) {
		for _, a := range items(or(get(x, "affects"), newL())) {
			affected[pyStr(idx(a, "name"))] = true
		}
	}
	first := asD((*nodes)[0])
	formOrigin := origin
	if !hasXML || origin == "конфигурация" {
		formOrigin = ""
	}
	syn := m.Synonym
	if syn == "" {
		syn = humanize(name)
	}
	var sheet any
	if r, ok := get(info, "report").(D); ok && r != nil {
		sheet = get(r, "sample")
	}
	out := newD("nodes", nodes, "title", getOr(spec, "title", ""), "size", newL(idx(first, "width"), idx(first, "height")),
		"object", newD("ref", idx(f, "base"), "synonym", syn),
		"form", newD("name", form, "origin", formOrigin),
		"commit", repo.Sha[:min(10, len(repo.Sha))], "took", tookSince(t0), "plan", plan, "places", places,
		"elements", elementsOf(view, titles, affected, attrPaths(xml)), "els", ElementNames(trace),
		"hidden", or(get(info, "hidden"), newL()), "report", strs(hints), "errors", strs(errs), "warns", strs(warns),
		// лист результата отчёта: built – построен, unknown – не досчитан, failed – нет, None – у формы листа нет
		"sheet", sheet)
	if x != nil && x.opts.Request {
		x.infos[out] = info // входы этой сборки – для запроса данных базы (сверх оракула)
	}
	return out
}

// ---------- примеры значений полей ----------

var reEndName = pyre.MustCompile(`Конец|Окончани`, 0)
var reRefNum = pyre.MustCompile(`№\d+`, 0)
var reCfgRef = pyre.MustCompile(`cfg:\w+Ref\.`, 0)
var reRefOrScalar = pyre.MustCompile(`(cfg:\w+Ref\.|xs:(string|boolean|dateTime)$)`, 0)

// applyFieldExamples – apply_field_examples: пустое поле на виду показывает пример, который придумал мастер, – у
// отчёта и обработки и у записанного объекта. Текст – по типу реквизита (dcsresult.Samples), дата – начало или конец
// текущего месяца по имени поля. Ссылка – первый непустой из вариантов; его ответ – в defaults. → {имя элемента:
// пример}.
func applyFieldExamples(spec D, xml string, hasXML bool, m *meta.Meta, repo *source.Repo, t string, answers D,
	defaults D) D {
	out := newD()
	if !slices.Contains(exampleKinds, t) && !slices.ContainsFunc(exampleOpen, func(s string) bool {
		return pyEq(get(orD(answers), "open"), s)
	}) {
		return out
	}
	if !hasXML {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'encode'")
	}
	now := CanvasClock()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, -1)
	metaOf := dcs.MetaReader(repo)
	samples := &dcsresult.Samples{
		Meta: func(kind, name string) *meta.Meta { return metaOrNil(metaOf, kind, name) },
		Enum: func(n string) [][2]string { return EnumValuesOf(repo, n) },
		Period: [2]base.PyDT{base.NewPyDT(start.Year(), int(start.Month()), 1, 0, 0, 0),
			base.NewPyDT(end.Year(), int(end.Month()), end.Day(), 0, 0, 0)},
	}
	bound := Bindings(xml)
	paths := map[string]string{}
	for n, b := range bound.All() {
		if n != "" {
			paths[n] = pyStr(idx(b, "path"))
		}
	}
	types := pathTypes(xml, m, repo)
	main := pyStr(or(get(orD(get(bound, "")), "path"), "")) // основной реквизит формы: «Объект», «Отчет»
	fill := func(it D, _ L, _ int) {
		name := get(it, "name")
		tp := pyStr(get(it, "type"))
		if !truthy(get(it, "field")) || !(pyEq(get(it, "value"), "") || pyEq(get(it, "value"), "\u2026")) ||
			!slices.Contains([]string{"date", "datetime", "ref", "string", "number"}, tp) || !isStr(get(it, "type")) {
			return
		}
		path := paths[pyStr(name)]
		if _, ok := name.(string); !ok {
			path = ""
		}
		inMain := main != "" && strings.HasPrefix(path, main+".")
		if truthy(get(it, "readonly")) && !inMain {
			return // «только просмотр» у реквизита формы – его значение считает форма, не данные
		}
		pt := types[path]
		std := ""
		if inMain {
			std = py.Lower(path[len(main)+1:])
		}
		title := pyStr(or(get(it, "field"), ""))
		var text string
		switch {
		case stdExamples[std] != "":
			text = stdExamples[std] // стандартные реквизиты объекта: номер и код – как их нумерует 1С
		case tp == "date" || tp == "datetime":
			d := samples.Period[0]
			if reEndName.Search(pyStr(or(name, ""))) != nil {
				d = samples.Period[1]
			}
			text = dcsresult.FmtDate(d, tp == "datetime")
		case len(pt.ts) > 0 && pt.ts[0] == "xs:decimal":
			f := ""
			if pt.frac != nil && *pt.frac != 0 {
				f = "ЧДЦ=" + strconv.Itoa(*pt.frac)
			}
			text = dcsresult.FmtNumber(dcsresult.Number(pyStr(name), 1, f), f)
		case len(pt.ts) > 0 && reCfgRef.Match(pt.ts[0]) != nil && !strings.HasPrefix(pt.ts[0], "cfg:EnumRef."):
			// первый непустой из списка: предопределённый – он (ответом: данные и выбор от него); иначе это пример №1
			first, ok := firstRefVariant(repo, pt.ts)
			predef := ok && reRefNum.FullMatch(pyStr(first[0])) == nil
			if predef {
				text = pyStr(first[1])
				if defaults != nil {
					defaults.Set(pyStr(name), first[0])
				}
			} else {
				text = samples.Value(pt.ts, 1, pyStr(name), title)
			}
		case len(pt.ts) > 0 && reRefOrScalar.Match(pt.ts[0]) != nil:
			text = samples.Value(pt.ts, 1, pyStr(name), title)
		default:
			return
		}
		it.Set("value", text)
		out.Set(pyStr(name), text)
	}
	Walk(asLOrThrow(or(get(spec, "body"), newL())), fill)
	return out
}

// firstRefVariant – _first_ref_variant: первый непустой вариант значения-ссылки, как в списке выбора мастера →
// (ответ, представление); ok = false – тип не ссылка.
func firstRefVariant(repo *source.Repo, ts []string) ([2]any, bool) {
	t := rt.InputType(ts)
	if !pyEq(get(t, "kind"), "ref") || !truthy(get(t, "ref")) {
		return [2]any{}, false
	}
	vals := items(get(refVariants(t, dcs.MetaReader(repo), variants(repo, []any{t})), "values"))
	for _, v := range vals {
		if n := pyIndex(v, 0); truthy(n) {
			return [2]any{n, pyIndex(v, 1)}, true
		}
	}
	return [2]any{}, false
}

// choiceValue – _choice_value: значение из списка выбора поля – в формате ответа, как у data:: число, булево,
// строка, значение перечисления – именем; другое – nil: ответом не задать.
func choiceValue(xtype, text string) any {
	switch xtype {
	case "decimal":
		return numberOf(text)
	case "boolean":
		return text == "true"
	case "string":
		return text
	}
	parts := strings.Split(text, ".")
	if xtype == "DesignTimeRef" && len(parts) == 4 && (parts[0] == "Enum" || parts[0] == "Перечисление") {
		return parts[3]
	}
	return nil
}

var (
	reTrailColon = pyre.MustCompile(`\s*:\s*$`, 0)
	reAnySpace   = pyre.MustCompile(`\s`, 0)
)

// fieldInputs – field_inputs: значение каждого поля на виду – вопросом мастера, как пользователь меняет его в
// открытой форме 1С. Поле, значение которого уже спрашивает вопрос, – этим вопросом (shown, disabled); у остальных –
// вопрос input:<Элемент>. → (вопросы input:, {элемент: ключ вопроса его значения}, заданные input: полей, которых
// больше нет на виду).
func fieldInputs(spec D, xml string, m *meta.Meta, repo *source.Repo, places D, view *WizView, plan D, answers D,
	examples D) ([]D, D, []D) {
	asked := newD()
	for _, s := range items(idx(plan, "steps")) {
		for _, q := range items(idx(s, "items")) {
			asked.Set(pyStr(idx(q, "key")), q)
		}
	}
	for _, g := range items(idx(plan, "more")) {
		for _, q := range items(idx(g, "items")) {
			asked.Set(pyStr(idx(q, "key")), q)
		}
	}
	values := newD()
	for _, q := range asked.All() {
		if truthy(get(q, "field")) {
			for _, a := range items(or(get(q, "affects"), newL())) {
				if n := pyStr(idx(a, "name")); !values.Has(n) {
					values.Set(n, idx(q, "key"))
				}
			}
		}
	}
	byPath := newD()
	for _, q := range asked.All() {
		if strings.HasPrefix(pyStr(idx(q, "key")), "data:") && truthy(get(q, "tech")) {
			byPath.Set(pyStr(idx(q, "tech")), idx(q, "key"))
		}
	}
	bound, types := newD(), map[string]ptype{}
	if xml != "" {
		bound = Bindings(xml)
		types = pathTypes(xml, m, repo)
	}
	main := pyStr(or(get(orD(get(bound, "")), "path"), ""))
	enums, refs := map[string]L{}, map[string]any{}
	var out []D

	labelOf := func(it D) string {
		t := or(or(or(or(get(it, "field"), get(it, "check")), get(it, "radio")), get(it, "memo")), "")
		s := py.Strip(reTrailColon.Sub("", pyStr(t), 0))
		if s == "" {
			s = humanize(pyStr(idx(it, "name")))
		}
		return s
	}
	one := func(it D, _ L, _ int) {
		nv := get(it, "name")
		if !truthy(nv) || !(it.Has("field") || it.Has("check") || it.Has("radio") || it.Has("memo")) {
			return
		}
		name := pyStr(nv)
		if values.Has(name) {
			// значение поля спрашивает вопрос реквизита – у него то, что сейчас в поле, и недоступно ли поле
			q := asD(get(asked, pyStr(idx(values, name))))
			if q != nil && truthy(get(q, "field")) {
				v := get(it, "value")
				if s, ok := v.(string); ok && !truthy(get(q, "example")) && s != "\u2026" &&
					(s != "" || orD(answers).Has(pyStr(idx(q, "key")))) && !q.Has("shown") {
					q.Set("shown", s)
				}
				if truthy(get(it, "disabled")) {
					q.Set("disabled", true)
				}
			}
			return
		}
		if truthy(get(it, "plain")) || truthy(get(it, "doc")) || truthy(get(it, "readonly")) || truthy(get(it, "disabled")) {
			return // поле надписи, документа; «только просмотр» и недоступное пользователь не меняет
		}
		r := get(places, name)
		b := orD(get(bound, name))
		path := py.Strip(pyStr(or(get(b, "path"), "")))
		if !truthy(r) || truthy(pyIndex(r, 4)) || path == "" {
			return
		}
		if at := view.at(name); at.menu || at.table != "" {
			return
		}
		attr := path
		if main != "" && strings.HasPrefix(path, main+".") {
			attr = path[len(main)+1:]
		}
		if strings.Contains(attr, ".") {
			return // колонка табличной части, поле стандартного периода
		}
		key := or(get(byPath, path), get(byPath, attr))
		if truthy(key) {
			values.Set(name, key)
			return
		}
		t := rt.InputType(types[path].ts)
		kind := pyStr(idx(t, "kind"))
		switch kind {
		case "bool", "num", "str", "date", "enum", "ref":
		default:
			return // составной тип, список значений, коллекция
		}
		type lv struct{ label, value any }
		var listed []lv
		allOK := true
		for _, c := range items(or(get(b, "choices"), newL())) {
			p, x, v := pyStr(pyIndex(c, 0)), pyStr(pyIndex(c, 1)), pyStr(pyIndex(c, 2))
			cv := choiceValue(x, v)
			if cv == nil {
				allOK = false
			}
			lab := p
			if lab == "" {
				lab = v
			}
			listed = append(listed, lv{lab, cv})
		}
		if len(listed) > 0 && allOK {
			l := newL()
			for _, x := range listed {
				l.Append(newD("value", x.value, "label", x.label))
			}
			t.Set("list", l)
		} else if it.Has("radio") {
			return // варианты переключателя неизвестны
		}
		if kind == "enum" && !t.Has("list") {
			en := pyStr(idx(t, "enum"))
			if _, ok := enums[en]; !ok {
				enums[en] = enumList(EnumValuesOf(repo, en))
			}
			t.Set("values", enums[en])
		}
		if kind == "ref" && truthy(get(t, "ref")) && !t.Has("list") {
			// ссылка – варианты, как у данных базы: пусто, примеры №1–3 и предопределённые элементы
			rf := pyStr(idx(t, "ref"))
			if _, ok := refs[rf]; !ok {
				refs[rf] = get(refVariants(t, dcs.MetaReader(repo), variants(repo, []any{t})), "values")
			}
			if truthy(refs[rf]) {
				t.Set("values", refs[rf])
			}
		}
		if kind == "date" && pyEq(get(it, "type"), "datetime") {
			t.Set("time", true)
		}
		text := get(it, "value")
		var v any
		switch {
		case it.Has("check"):
			v = text == true
			if text == true {
				text = "Да"
			} else {
				text = "Нет"
			}
		case it.Has("radio"):
			// выбранный вариант – номер среди вариантов с представлением (не задан – первый, None – ни один)
			var nmd []any
			chs := items(idx(b, "choices"))
			for i, x := range items(idx(t, "list")) {
				if i < len(chs) && truthy(pyIndex(chs[i], 0)) {
					nmd = append(nmd, x)
				}
			}
			ix := getOr(it, "value", 0)
			var hit any
			if isInt(ix) {
				if i := jint(ix); i >= 0 && i < len(nmd) {
					hit = nmd[i]
				}
			}
			if hit != nil {
				v, text = idx(hit, "value"), idx(hit, "label")
			} else {
				v, text = nil, ""
			}
		default:
			s, ok := text.(string)
			if !ok || s == "\u2026" {
				s = ""
			}
			text, v = s, s
			switch {
			case kind == "num" && s != "":
				v = numberOf(strings.ReplaceAll(reAnySpace.Sub("", s, 0), ",", "."))
			case kind == "enum" && !t.Has("list"):
				for _, x := range items(idx(t, "values")) {
					if pyEq(s, pyIndex(x, 0)) || pyEq(s, pyIndex(x, 1)) {
						v = pyIndex(x, 0)
						break
					}
				}
			case kind == "enum":
				for _, x := range items(idx(t, "list")) {
					if pyEq(idx(x, "label"), s) {
						v = idx(x, "value")
						break
					}
				}
			case kind == "ref" && truthy(get(t, "values")):
				for _, x := range items(idx(t, "values")) {
					if s != "" && (pyEq(s, pyIndex(x, 0)) || pyEq(s, pyIndex(x, 1))) {
						v = pyIndex(x, 0) // «№1» у примера 1
						break
					}
				}
			}
		}
		label := labelOf(it)
		values.Set(name, "input:"+name)
		q := newD("key", "input:"+name, "label", label, "tech", path, "type", t, "value", newD("text", text, "v", v),
			"known", true, "required", false, "impact", 0,
			"affects", newL(newD("name", name, "title", label, "shown", true)), "cond", false, "reads", 0,
			"set_by_code", false, "field", true, "input", true)
		if ex, ok := orD(examples).Get(name); ok {
			q.Set("example", ex)
		}
		out = append(out, q)
	}
	Walk(asLOrThrow(or(get(spec, "body"), newL())), one)
	Walk(asLOrThrow(or(get(spec, "footer"), newL())), one)
	have := map[string]bool{}
	for _, x := range out {
		have[pyStr(idx(x, "key"))] = true
	}
	var stale []D
	for k, v := range orD(answers).All() {
		if !strings.HasPrefix(k, "input:") || have[k] {
			continue
		}
		n := strings.TrimPrefix(k, "input:")
		stale = append(stale, newD("key", k, "label", humanize(n), "tech", n, "type", newD("kind", "any"),
			"value", newD("text", pyStr(v), "v", v), "known", true, "required", false, "impact", 0, "affects", newL(),
			"cond", false, "reads", 0, "set_by_code", false, "field", true, "input", true))
	}
	return out, values, stale
}
