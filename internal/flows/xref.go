// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/xref.py
//
// Кто ещё пишет и читает то, что трогает сценарий, – статика по исходникам конфигурации на коммите графа, не прогон
// (буквальный поиск по коду, code_search продукта): регистры движений документа и наборы своего кода, реквизиты из
// данных сценария и те, что ставит код, кто ещё вызывает прикладные процедуры, кто создаёт объект, права ролей.
// Поиск – параллельно (пул WORKERS), результат – в порядке Python; ответы поиска – в каталоге коммита
// (ENGINE_SRC_CACHE/<repo>/<sha>/xref) и в памяти процесса (Searcher).
package flows

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	Fetch   = 2 * source.Page // мест на запрос не больше: дальше – только число (имя частое)
	Workers = 8
	xAttrs  = 10 // ATTRS: реквизитов объекта на сценарий
	xFuncs  = 8  // FUNCS: прикладных процедур, которые свой код вызвал напрямую
)

// BSL – глобы модулей конфигурации и расширений.
var BSL = []string{"cf/**/*.bsl", "cfe/**/*.bsl"}

func pairs(kv ...string) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for i := 0; i < len(kv); i += 2 {
		d.Set(kv[i], kv[i+1])
	}
	return d
}

// ManagersRu – вид объекта по-русски → менеджер (MANAGERS_RU).
var ManagersRu = pairs("Документ", "Документы", "Справочник", "Справочники", "Обработка", "Обработки",
	"Отчет", "Отчеты", "РегистрСведений", "РегистрыСведений", "РегистрНакопления", "РегистрыНакопления",
	"РегистрБухгалтерии", "РегистрыБухгалтерии", "РегистрРасчета", "РегистрыРасчета",
	"ПланВидовХарактеристик", "ПланыВидовХарактеристик", "ПланСчетов", "ПланыСчетов",
	"ПланВидовРасчета", "ПланыВидовРасчета", "БизнесПроцесс", "БизнесПроцессы", "Задача", "Задачи",
	"ПланОбмена", "ПланыОбмена", "Перечисление", "Перечисления")

// RegNames – вид регистра → (в запросе, менеджер) (REG_NAMES).
var RegNames = func() *py.Dict[string, [2]string] {
	d := py.NewDict[string, [2]string]()
	d.Set("AccumulationRegister", [2]string{"РегистрНакопления", "РегистрыНакопления"})
	d.Set("InformationRegister", [2]string{"РегистрСведений", "РегистрыСведений"})
	d.Set("AccountingRegister", [2]string{"РегистрБухгалтерии", "РегистрыБухгалтерии"})
	d.Set("CalculationRegister", [2]string{"РегистрРасчета", "РегистрыРасчета"})
	return d
}()

// RegEn – вид регистра в запросе → вид метаданных (REG_EN).
var RegEn = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, v := range RegNames.All() {
		d.Set(v[0], k)
	}
	return d
}()

// ObjNames – вид объекта → (менеджер, метод создания) (OBJ_NAMES).
var ObjNames = func() *py.Dict[string, [2]string] {
	d := py.NewDict[string, [2]string]()
	for _, x := range [][3]string{{"Document", "Документы", "СоздатьДокумент"},
		{"Catalog", "Справочники", "СоздатьЭлемент"},
		{"ChartOfCharacteristicTypes", "ПланыВидовХарактеристик", "СоздатьЭлемент"},
		{"ChartOfAccounts", "ПланыСчетов", "СоздатьСчет"},
		{"ChartOfCalculationTypes", "ПланыВидовРасчета", "СоздатьВидРасчета"},
		{"BusinessProcess", "БизнесПроцессы", "СоздатьБизнесПроцесс"}, {"Task", "Задачи", "СоздатьЗадачу"},
		{"ExchangePlan", "ПланыОбмена", "СоздатьУзел"}} {
		d.Set(x[0], [2]string{x[1], x[2]})
	}
	return d
}()

// методы менеджера регистра: создать набор или менеджер записи – пишет (или читает набором), остальные – читают
var (
	regWrite = []string{"создатьнаборзаписей", "создатьменеджерзаписи"}
	regRead  = []string{"получить", "получитьпоследнее", "получитьпервое", "срезпоследних", "срезпервых", "выбрать",
		"выбратьпорегистратору", "остатки", "обороты", "остаткииобороты", "движенияссубконто"}
)

// Rights – права роли, которые решают, кто может записать и провести объект (RIGHTS): право → подпись.
var Rights = pairs("Insert", "добавление", "Update", "изменение", "Posting", "проведение")

// Roles – глобы прав ролей (ROLES).
var Roles = []string{"cf/Roles/*/Ext/Rights.xml", "cfe/*/Roles/*/Ext/Rights.xml"}

var dirShort = map[string]string{"Documents": "Док", "Catalogs": "Спр", "CommonModules": "ОМ", "DataProcessors": "Обр",
	"Reports": "Отч", "InformationRegisters": "РС", "AccumulationRegisters": "РН", "AccountingRegisters": "РБ",
	"CalculationRegisters": "РР", "BusinessProcesses": "БП", "Tasks": "Зад", "ExchangePlans": "ПО",
	"ChartsOfCharacteristicTypes": "ПВХ", "ChartsOfAccounts": "ПС", "ChartsOfCalculationTypes": "ПВР",
	"CommonForms": "ОФ", "CommonCommands": "ОК", "Constants": "Конст", "DocumentJournals": "ЖД", "Enums": "Пер",
	"WebServices": "ВебС", "HTTPServices": "HTTP", "SettingsStorages": "ХН", "FilterCriteria": "КО"}

var dirKind = func() map[string]string {
	m := map[string]string{}
	for k, v := range source.TypeDirs.All() {
		m[v] = k
	}
	m["CommonModules"], m["CommonCommands"], m["Constants"] = "CommonModule", "CommonCommand", "Constant"
	m["WebServices"], m["HTTPServices"] = "WebService", "HTTPService"
	return m
}()

var tail = map[string]string{"Ext/ObjectModule.bsl": "МО", "Ext/ManagerModule.bsl": "ММ",
	"Ext/RecordSetModule.bsl": "МН", "Ext/ValueManagerModule.bsl": "МЗ", "Ext/Module.bsl": "",
	"Ext/Form/Module.bsl": "", "Ext/CommandModule.bsl": ""}

func or(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

// Place – место совпадения поиска: obj – «Вид.Имя» объекта метаданных (как в составе подсистем), label – коротко
// «Док Имя.МО:N» (расширение – «[Имя] ...»), meta – файл описания объекта, не его содержимое.
type Place struct {
	File  string
	Line  any // как в ответе поиска
	Text  string
	Obj   string
	Label string
	Kind  string
	Meta  bool
}

// Canon – словарь place() в порядке ключей Python.
func (p Place) Canon() any {
	return canon.O("file", p.File, "line", p.Line, "text", p.Text, "obj", p.Obj, "label", p.Label, "kind", p.Kind,
		"meta", p.Meta)
}

// MakePlace – place(m, root, ext_root): совпадение поиска → место.
func MakePlace(m canon.Obj, root, extRoot string) Place {
	path := gets(m, "file_path")
	pref, rest := "", ""
	if strings.HasPrefix(path, extRoot+"/") {
		ext, r, _ := strings.Cut(path[len(extRoot)+1:], "/")
		pref, rest = "["+ext+"] ", r
	} else if strings.HasPrefix(path, root+"/") {
		rest = path[len(root)+1:]
	} else {
		rest = path
	}
	parts := strings.Split(rest, "/")
	d, name, inner := parts[0], "", strings.Join(parts[min(2, len(parts)):], "/")
	if len(parts) > 1 {
		name = strings.TrimSuffix(parts[1], ".xml")
	}
	var mod string
	switch {
	case strings.HasPrefix(inner, "Forms/"):
		f := strings.Split(inner, "/")
		mod = "Ф." + f[1]
		if strings.HasSuffix(inner, "Form.xml") {
			mod += ".xml"
		}
	case strings.HasPrefix(inner, "Commands/"):
		mod = "К." + strings.Split(inner, "/")[1]
	default:
		mod = or(tail, inner)
	}
	label := pref + or(dirShort, d) + " " + name
	if mod != "" {
		label += "." + mod
	}
	line, _ := m.Get("line")
	label += ":" + pstr(line)
	text := py.Slice(py.Strip(gets(m, "text")), 0, 160)
	return Place{File: path, Line: line, Text: text, Obj: or(dirKind, d) + "." + name, Label: label, Meta: inner == ""}
}

// ---------- поиск ----------

type searchKey struct{ repo, sha, query, glob, cache string }

type searchEntry struct {
	done  chan struct{}
	ms    []canon.Obj
	total int
	err   error
}

// Searcher – search Python (lru_cache на процесс): ответы поиска по ключу (репо, коммит, запрос, глоб, каталог кеша)
// – в памяти, потокобезопасно; одинаковые запросы из разных горутин – один запрос к сервису. Ошибка не запоминается
// (lru_cache кеширует только ответ).
type Searcher struct {
	mu   sync.Mutex
	memo map[searchKey]*searchEntry
}

// NewSearcher – пустой кеш поиска.
func NewSearcher() *Searcher { return &Searcher{memo: map[searchKey]*searchEntry{}} }

// Searches – кеш поиска процесса (lru_cache у search Python): ответы детерминированы на коммите, кеш общий.
var Searches = NewSearcher()

func (s *Searcher) reset() {
	s.mu.Lock()
	s.memo = map[searchKey]*searchEntry{}
	s.mu.Unlock()
}

// Search – совпадения буквального поиска на коммите графа → (не больше Fetch, всего); кеш – Searches.
func Search(r *source.Repo, query, glob string) ([]canon.Obj, int, error) {
	return Searches.Search(r, query, glob)
}

// Search – search(repo_name, sha, query, glob, cache): совпадений больше Fetch (или поиск упёрся в свой потолок –
// coverage partial) – только первая страница; граф сменился – SourceError. Ответ хранится в каталоге коммита
// (r.Cache/xref): поиск в большой конфигурации – секунды на запрос. Запросы – через r (Repo.Call: стенд без сети).
func (s *Searcher) Search(r *source.Repo, query, glob string) ([]canon.Obj, int, error) {
	k := searchKey{r.Name, r.Sha, query, glob, r.Cache}
	s.mu.Lock()
	if e, ok := s.memo[k]; ok {
		s.mu.Unlock()
		<-e.done
		if e.err == nil {
			return e.ms, e.total, nil
		}
		return s.Search(r, query, glob)
	}
	e := &searchEntry{done: make(chan struct{})}
	s.memo[k] = e
	s.mu.Unlock()
	e.ms, e.total, e.err = search(r, query, glob)
	if e.err != nil {
		s.mu.Lock()
		delete(s.memo, k)
		s.mu.Unlock()
	}
	close(e.done)
	return e.ms, e.total, e.err
}

func search(r *source.Repo, query, glob string) ([]canon.Obj, int, error) {
	path := ""
	if r.Cache != "" {
		h := sha1.Sum([]byte(query + "\x00" + glob))
		path = filepath.Join(r.Cache, "xref", hex.EncodeToString(h[:])+".json")
		if b, err := os.ReadFile(path); err == nil {
			got, err := canon.ParsePy(string(b))
			if err != nil {
				return nil, 0, err
			}
			var ms []canon.Obj
			for _, m := range list(get(got, "matches")) {
				o, _ := m.(canon.Obj)
				ms = append(ms, o)
			}
			return ms, toInt(get(got, "total")), nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, 0, err
		}
	}
	first, err := r.CodeSearch(query, glob, 0, source.Page)
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if t := get(first, "total"); truthy(t) {
		total = toInt(t)
	}
	if get(first, "coverage") == "partial" {
		total = max(total, Fetch+1)
	}
	pages := []canon.Obj{first}
	if total <= Fetch {
		for off := source.Page; off < total; off += source.Page {
			p, err := r.CodeSearch(query, glob, off, source.Page)
			if err != nil {
				return nil, 0, err
			}
			pages = append(pages, p)
		}
	}
	out := []canon.Obj{}
	for _, p := range pages {
		if sha := get(p, "commit_sha"); !pyEq(sha, r.Sha) {
			return nil, 0, &source.SourceError{Msg: r.Name + ": граф сменился во время поиска (" + pstr(sha) +
				" вместо " + r.Sha + ") – повторите с --refresh"}
		}
		for _, m := range list(get(p, "matches")) {
			o, _ := m.(canon.Obj)
			out = append(out, o)
		}
	}
	out = head(out, Fetch)
	if path != "" {
		ms := make([]any, len(out))
		for i, m := range out {
			ms[i] = m
		}
		if err := source.WriteAtomic(path, canon.PyDumps(canon.O("matches", ms, "total", total), false)); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

// ---------- справочник ----------

// XReg – регистр справочника: у каких документов ещё в движениях, кто пишет, читает, зовёт модуль менеджера.
type XReg struct {
	Reg                string
	Moves              []string
	Write, Read, Calls []Place
	Capped             bool
	Why                string // «движения» | «набор»
}

// XAttr – реквизит: где ставят, читают, в запросах, в формах; сколько мест своего объекта.
type XAttr struct {
	Name                    string
	Set, Read, Query, Forms []Place
	Own, Total              int
	Capped                  bool
}

// XCall – кто ещё вызывает прикладную процедуру.
type XCall struct {
	Proc   string
	Places []Place
	Capped bool
}

// XRole – права роли на объект: право → [есть, с ограничением записей].
type XRole struct {
	Role   string
	Line   any
	Rights *py.Dict[string, [2]bool]
}

// XRights – права ролей, роли со всеми правами на новые объекты, привилегированный режим.
type XRights struct {
	Roles      []XRole
	NewObjects []string
	Privileged []string
}

// XrefResult – Xref.collect() или {"error": текст} (Err).
type XrefResult struct {
	Err       *string
	Registers []XReg
	Attrs     []XAttr
	Calls     []XCall
	Create    []Place
	Rights    XRights
}

func places(ps []Place) []any {
	out := make([]any, len(ps))
	for i, p := range ps {
		out[i] = p.Canon()
	}
	return out
}

func strs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// Canon – словарь collect() в порядке ключей Python.
func (x *XrefResult) Canon() any {
	if x.Err != nil {
		return canon.O("error", *x.Err)
	}
	regs := make([]any, len(x.Registers))
	for i, r := range x.Registers {
		regs[i] = canon.O("reg", r.Reg, "moves", strs(r.Moves), "write", places(r.Write), "read", places(r.Read),
			"calls", places(r.Calls), "capped", r.Capped, "why", r.Why)
	}
	attrs := make([]any, len(x.Attrs))
	for i, a := range x.Attrs {
		attrs[i] = canon.O("name", a.Name, "set", places(a.Set), "read", places(a.Read), "query", places(a.Query),
			"forms", places(a.Forms), "own", a.Own, "total", a.Total, "capped", a.Capped)
	}
	calls := make([]any, len(x.Calls))
	for i, c := range x.Calls {
		calls[i] = canon.O("proc", c.Proc, "places", places(c.Places), "capped", c.Capped)
	}
	roles := make([]any, len(x.Rights.Roles))
	for i, r := range x.Rights.Roles {
		rights := canon.Obj{}
		for k, v := range r.Rights.All() {
			rights = append(rights, canon.KV{K: k, V: []any{v[0], v[1]}})
		}
		roles[i] = canon.O("role", r.Role, "line", r.Line, "rights", rights)
	}
	return canon.O("registers", regs, "attrs", attrs, "calls", calls, "create", places(x.Create),
		"rights", canon.O("roles", roles, "new_objects", strs(x.Rights.NewObjects),
			"privileged", strs(x.Rights.Privileged)))
}

// Xref – справочник для сценария (summary.Brief): субъекты – регистры и реквизиты, места – из поиска по коду.
type Xref struct {
	b      *Brief
	repo   *source.Repo
	ownObj string
	s      *Searcher
}

// NewXref – справочник сводки b; поиск – b.Search или Searches.
func NewXref(b *Brief) *Xref {
	s := b.Search
	if s == nil {
		s = Searches
	}
	return &Xref{b: b, repo: b.Repo, ownObj: b.Run.Type + "." + b.Run.Name, s: s}
}

// find – места по всем глобам: (места, всего); word – регулярка, которой место должно соответствовать (граница
// имени), иначе – всё совпадение.
func (x *Xref) find(query string, globs []string, word *pyre.Regexp) ([]Place, int, error) {
	var got []Place
	total := 0
	for _, g := range globs {
		ms, n, err := x.s.Search(x.repo, query, g)
		if err != nil {
			return nil, 0, err
		}
		total += n
		for _, m := range ms {
			if word == nil || word.Search(gets(m, "text")) != nil {
				got = append(got, MakePlace(m, x.repo.Root, x.repo.ExtRoot))
			}
		}
	}
	return got, total, nil
}

func (x *Xref) own(p Place) bool { return p.Obj == x.ownObj }

func (x *Xref) notOwn(ps []Place) []Place {
	var out []Place
	for _, p := range ps {
		if !x.own(p) {
			out = append(out, p)
		}
	}
	return out
}

// regKey – (вид регистра, имя).
type regKey struct{ kind, name string }

// registers – регистры: движения документа (метаданные) и независимые наборы, которые пишет свой код сценария.
func (x *Xref) registers() *py.Dict[regKey, string] {
	regs := py.NewDict[regKey, string]()
	for _, r := range x.b.Run.Registers {
		kind, name, _ := strings.Cut(r, ".")
		if RegNames.Has(kind) {
			regs.Set(regKey{kind, name}, "движения")
		}
	}
	for _, e := range x.b.T.Events { // независимый набор – только свой: прикладные пишут очереди и обмен
		if e.Kind == "move" && gets(e.D, "op") == "Записать" && e.Call >= 0 && x.b.Layer[e.Call] == OWN {
			ru, name, _ := strings.Cut(gets(e.D, "reg"), ".")
			if k, ok := RegEn.Get(ru); ok {
				regs.SetDefault(regKey{k, name}, "набор")
			}
		}
	}
	return regs
}

func (x *Xref) register(kind, name string) (XReg, error) {
	rn, _ := RegNames.Get(kind)
	ru, mgr := rn[0], rn[1]
	docs, _, err := x.find(kind+"."+name+"<", []string{"cf/Documents/*.xml", "cfe/*/Documents/*.xml"}, nil)
	if err != nil {
		return XReg{}, err
	}
	var moves []string // «*» поиска захватывает и Form.xml
	for _, p := range docs {
		if p.Meta && !x.own(p) {
			moves = append(moves, p.Obj)
		}
	}
	// обращения к регистру в коде – одним поиском «.Имя» (Движения.Имя, менеджер, запрос), разбор по тексту строки;
	// имя частое – тремя поисками, по каждому виду обращения
	code, nCode, err := x.find("."+name, BSL, nil)
	if err != nil {
		return XReg{}, err
	}
	codeW, byMgr, byQuery, nMgr, nQuery := code, code, code, 0, 0
	if nCode > Fetch {
		if codeW, _, err = x.find("Движения."+name, BSL, nil); err != nil {
			return XReg{}, err
		}
		if byMgr, nMgr, err = x.find(mgr+"."+name+".", BSL, nil); err != nil {
			return XReg{}, err
		}
		if byQuery, nQuery, err = x.find(ru+"."+name, BSL, nil); err != nil {
			return XReg{}, err
		}
	}
	esc := pyre.Escape(name)
	reW := pyre.MustCompile(`Движения\.`+esc+`(?!\w)`, 0)
	reM := pyre.MustCompile(pyre.Escape(mgr)+`\.`+esc+`\.`, pyre.I)
	reQ := pyre.MustCompile(pyre.Escape(ru)+`\.`+esc+`(?!\w)`, pyre.I)
	reMeth := pyre.MustCompile(pyre.Escape(mgr)+`\.`+esc+`\.(\w+)`, pyre.I)
	filter := func(ps []Place, re *pyre.Regexp) []Place {
		var out []Place
		for _, p := range ps {
			if re.Search(p.Text) != nil {
				out = append(out, p)
			}
		}
		return out
	}
	codeW, byMgr, byQuery = filter(codeW, reW), filter(byMgr, reM), filter(byQuery, reQ)
	out := XReg{Reg: ru + "." + name, Moves: moves, Write: x.notOwn(codeW)}
	for _, p := range byMgr {
		if x.own(p) {
			continue
		}
		m := reMeth.Search(p.Text)
		meth := ""
		if m != nil {
			meth = m.Group(1)
		}
		p.Kind = meth
		switch low := py.Lower(meth); {
		case slices.Contains(regWrite, low):
			out.Write = append(out.Write, p)
		case slices.Contains(regRead, low):
			out.Read = append(out.Read, p)
		default:
			out.Calls = append(out.Calls, p)
		}
	}
	for _, p := range byQuery {
		if !x.own(p) {
			p.Kind = "запрос"
			out.Read = append(out.Read, p)
		}
	}
	out.Capped = max(nMgr, nQuery) > Fetch
	return out, nil
}

// attributes – реквизиты объекта: из данных и изменений сценария, затем те, что ставит свой и прикладной код.
func (x *Xref) attributes() []string {
	attrs := py.NewDict[string, string]()
	for _, a := range x.b.Run.Attrs {
		attrs.Set(py.Lower(a), a)
	}
	var names []string
	if d, ok := get(x.b.Run.Spec, "data").(canon.Obj); ok {
		for _, kv := range d {
			names = append(names, kv.K)
		}
	}
	for _, c := range list(get(x.b.Run.Spec, "change")) {
		names = append(names, pstr(list(c)[0]))
	}
	for _, e := range x.b.T.Events {
		if e.Kind == "attr" && gets(e.D, "of") == "объект" && e.Call >= 0 && x.b.Layer[e.Call] != LIB {
			names = append(names, gets(e.D, "name"))
		}
	}
	var out []string
	for _, n := range names {
		a, ok := attrs.Get(py.Lower(n))
		if ok && a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return head(out, xAttrs)
}

func (x *Xref) attribute(name string) (XAttr, error) {
	esc := pyre.Escape(name)
	word := pyre.MustCompile(`\.`+esc+`(?!\w)`, pyre.I)
	sets := pyre.MustCompile(`^\s*[\w.\[\]\"()]*\.`+esc+`\s*=`, pyre.I)
	code, nCode, err := x.find("."+name, BSL, word)
	if err != nil {
		return XAttr{}, err
	}
	forms, _, err := x.find("."+name+"</DataPath>", []string{"cf/**/Form.xml", "cfe/**/Form.xml"}, nil)
	if err != nil {
		return XAttr{}, err
	}
	out := XAttr{Name: name, Forms: x.notOwn(forms), Total: nCode, Capped: nCode > Fetch}
	for _, p := range code {
		switch {
		case x.own(p):
			out.Own++
		case strings.HasPrefix(p.Text, "|"):
			out.Query = append(out.Query, p)
		case sets.Match(p.Text) != nil:
			out.Set = append(out.Set, p)
		default:
			out.Read = append(out.Read, p)
		}
	}
	return out, nil
}

// fn – прикладная процедура: (модуль журнала, вид, процедура).
type fn struct{ mname, kind, proc string }

// functions – прикладные процедуры общих модулей и модулей менеджеров, которые свой код сценария вызвал напрямую,
// в порядке первого вызова.
func (x *Xref) functions() []fn {
	t, c := x.b.T, x.b.T.Calls
	var out []fn
	for i := 0; i < x.b.N; i++ {
		par := c.Parent[i]
		if x.b.Layer[i] != APP || par < 0 || x.b.Layer[par] != OWN {
			continue
		}
		p := t.Procs[c.Proc[i]]
		m := t.Modules[p.Mod]
		f := fn{m[0], m[1], p.Name}
		kind, _, _ := strings.Cut(m[0], ".")
		if (f.kind == "common" || f.kind == "manager") && !slices.Contains(out, f) &&
			(f.kind == "common" || ManagersRu.Has(kind)) {
			out = append(out, f)
		}
	}
	return head(out, xFuncs)
}

// callers – кто ещё вызывает процедуру по полному имени (Модуль.Процедура(, Документы.Имя.Процедура(); вызов через
// переменную с модулем не находится.
func (x *Xref) callers(f fn) (XCall, error) {
	var q string
	if f.kind == "common" {
		q = f.mname + "." + f.proc + "("
	} else {
		parts := strings.Split(f.mname, ".")
		mgr, _ := ManagersRu.Get(parts[0])
		q = mgr + "." + parts[1] + "." + f.proc + "("
	}
	got, total, err := x.find(q, BSL, nil)
	if err != nil {
		return XCall{}, err
	}
	return XCall{Proc: q[:len(q)-1], Places: x.notOwn(got), Capped: total > Fetch}, nil
}

func (x *Xref) creators() ([]Place, error) {
	kind := x.b.Run.Type
	on, ok := ObjNames.Get(kind)
	if !ok {
		return nil, nil
	}
	mgr, how := on[0], on[1]
	name := x.b.Run.Name
	got, _, err := x.find(mgr+"."+name+"."+how, BSL, pyre.MustCompile(`\.`+pyre.Escape(name)+`\.`+how+`\b`, pyre.I))
	if err != nil {
		return nil, err
	}
	return x.notOwn(got), nil
}

var rightRe = pyre.MustCompile(`<right>\s*<name>(\w+)</name>\s*<value>(true|false)</value>(\s*<restrictionByCondition>)?`, 0)

// rights – права на объект сценария по ролям: у каких ролей добавление, изменение, проведение (Rights), у каких
// ограничение записей (RLS) и на какие права; роли со всеми правами на новые объекты (setForNewObjects);
// проведение и отмена в привилегированном режиме (свойства объекта).
func (x *Xref) rights() (XRights, error) {
	t, name := x.b.Run.Type, x.b.Run.Name
	key := "<name>" + t + "." + name + "</name>"
	hits, _, err := x.find(key, Roles, nil)
	if err != nil {
		return XRights{}, err
	}
	type roleKey struct{ base, rest string }
	byRole := py.NewDict[roleKey, any]()
	for _, p := range hits {
		parts := strings.SplitN(p.File, "/Roles/", 3)
		if len(parts) < 2 {
			panic(&py.Exc{Type: "ValueError", Msg: "not enough values to unpack (expected 2, got 1)"})
		}
		byRole.Set(roleKey{parts[0], parts[1]}, p.Line)
	}
	keys := slices.Clone(byRole.Keys())
	slices.SortFunc(keys, func(a, b roleKey) int {
		if c := strings.Compare(a.base, b.base); c != 0 {
			return c
		}
		return strings.Compare(a.rest, b.rest)
	})
	per, err := pmap(keys, func(k roleKey) (XRole, error) {
		line, _ := byRole.Get(k)
		role, _, _ := strings.Cut(k.rest, "/")
		ext := k.base
		if ext == x.repo.Root {
			ext = ""
		}
		text, _, err := x.repo.Read("Roles/"+role+"/Ext/Rights.xml", ext)
		if err != nil {
			return XRole{}, err
		}
		block := ""
		if i := strings.Index(text, key); i >= 0 {
			j := strings.Index(text[i:], "</object>")
			if j < 0 { // text[i:-1]
				_, w := utf8.DecodeLastRuneInString(text)
				j = max(len(text)-w-i, 0)
			}
			block = text[i : i+j]
		}
		got := py.NewDict[string, [2]bool]()
		for _, m := range rightRe.FindIter(block) {
			_, rls := m.GroupOK(3)
			got.Set(m.Group(1), [2]bool{m.Group(2) == "true", rls})
		}
		r := XRole{Role: role, Line: line, Rights: got}
		if ext != "" {
			i := strings.LastIndexByte(k.base, '/')
			if i < 0 {
				panic(&py.Exc{Type: "IndexError", Msg: "list index out of range"})
			}
			r.Role = "[" + k.base[i+1:] + "] " + role
		}
		return r, nil
	})
	if err != nil {
		return XRights{}, err
	}
	nw, _, err := x.find("<setForNewObjects>true</setForNewObjects>", Roles, nil)
	if err != nil {
		return XRights{}, err
	}
	xml, _, err := x.repo.ObjectXML(t, name)
	if err != nil {
		return XRights{}, err
	}
	seen := map[string]bool{}
	var newObjs []string
	for _, p := range nw {
		parts := strings.SplitN(p.File, "/Roles/", 3)
		if len(parts) < 2 {
			panic(&py.Exc{Type: "IndexError", Msg: "list index out of range"})
		}
		r, _, _ := strings.Cut(parts[1], "/")
		if !seen[r] {
			seen[r] = true
			newObjs = append(newObjs, r)
		}
	}
	slices.Sort(newObjs)
	var priv []string
	for _, v := range []string{"Post", "Unpost"} {
		if strings.Contains(xml, "<"+v+"InPrivilegedMode>true<") {
			priv = append(priv, v)
		}
	}
	return XRights{Roles: per, NewObjects: newObjs, Privileged: priv}, nil
}

// Collect – collect(): все поиски параллельно (пул Workers), результат и первая ошибка – в порядке Python
// (регистры, реквизиты, вызовы, создатели, права).
func (x *Xref) Collect() (*XrefResult, error) {
	regs := x.registers()
	attrs := x.attributes()
	funcs := x.functions()
	out := &XrefResult{Registers: make([]XReg, regs.Len()), Attrs: make([]XAttr, len(attrs)),
		Calls: make([]XCall, len(funcs))}
	var jobs []func() error
	for i, k := range regs.Keys() {
		why, _ := regs.Get(k)
		jobs = append(jobs, func() (err error) {
			out.Registers[i], err = x.register(k.kind, k.name)
			out.Registers[i].Why = why
			return err
		})
	}
	for i, a := range attrs {
		jobs = append(jobs, func() (err error) { out.Attrs[i], err = x.attribute(a); return err })
	}
	for i, f := range funcs {
		jobs = append(jobs, func() (err error) { out.Calls[i], err = x.callers(f); return err })
	}
	jobs = append(jobs, func() (err error) { out.Create, err = x.creators(); return err },
		func() (err error) { out.Rights, err = x.rights(); return err })
	if _, err := pmap(jobs, func(f func() error) (struct{}, error) { return struct{}{}, f() }); err != nil {
		return nil, err
	}
	return out, nil
}

// pmap – ThreadPoolExecutor(Workers).map: fn на всех входах параллельно, результаты в порядке входов, ошибка (и
// паника) – первая по порядку; остальные входы всё равно исполнены, как у пула Python.
func pmap[T, R any](items []T, fn func(T) (R, error)) ([]R, error) {
	out := make([]R, len(items))
	errs := make([]error, len(items))
	panics := make([]any, len(items))
	sem := make(chan struct{}, Workers)
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() {
				if p := recover(); p != nil {
					panics[i] = p
				}
				<-sem
				wg.Done()
			}()
			out[i], errs[i] = fn(it)
		}()
	}
	wg.Wait()
	for i := range items {
		if panics[i] != nil {
			panic(panics[i])
		}
		if errs[i] != nil {
			return nil, errs[i]
		}
	}
	return out, nil
}
