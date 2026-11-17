// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/printcmd.py
//
// Команды печати объекта: какие печатные формы есть у объекта и с какими параметрами открывается форма печати – для
// шага «Форма» мастера «Форма из конфигурации». Не механизм платформы, а соглашение библиотеки стандартных подсистем
// (PrintConvention): экспортная процедура модуля менеджера заполняет коллекцию команд печати; её исполняет rt, как
// любой код конфигурации, – с опциями продукта, ветки по неизвестному объединяются (режим примерных данных).
package forms

import (
	"math/big"
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// PrintConvention – CONVENTION: процедура модуля менеджера, конструктор коллекции (общий модуль и функция) и общая
// форма печати, которую открывает команда.
var PrintConvention = struct {
	Procedure         string
	CollLib, CollCtor string
	Form              string
}{"ДобавитьКомандыПечати", "УправлениеПечатью", "СоздатьКоллекциюКомандПечати", "ОбщаяФорма.ПечатьДокументов"}

// printNotSheet – _NOT_SHEET: поля команды, при которых форма печати листа не покажет.
var printNotSheet = [][2]string{
	{"сразунапринтер", "печатает сразу на принтер, без формы печати"},
	{"форматсохранения", "сохраняет в файл, без формы печати"},
	{"обработчик", "свой обработчик команды – форму печати открывает не библиотека"},
	{"требуетсярасширениеработысфайлами", "офисный документ – лист табличного документа не строится"},
}

const printEmptyForm = `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"/>`

var printManagers = map[string]bool{"Document": true, "Catalog": true, "DataProcessor": true, "Report": true,
	"ChartOfCharacteristicTypes": true, "ChartOfAccounts": true, "ChartOfCalculationTypes": true,
	"BusinessProcess": true, "Task": true, "ExchangePlan": true, "InformationRegister": true,
	"AccumulationRegister": true}

var (
	printMu    sync.Mutex
	printCache = map[[4]string][]D{} // (repo, коммит, тип, имя) → команды
)

// kindRu – _KIND_RU: английское имя типа → русское.
var kindRu = func() map[string]string {
	out := map[string]string{}
	for k, v := range source.RuTypes.All() {
		out[v] = k
	}
	return out
}()

// FullName – full_name: полное имя объекта по-русски: «Документ.Имя».
func FullName(t, name string) string {
	k, ok := kindRu[t]
	if !ok {
		k = t
	}
	return k + "." + name
}

// PrintCommands – commands: команды печати объекта в порядке библиотеки (порядок команды, затем представление),
// запоминаются на коммит графа. Команда – {"template", "title", "manager", "form", "params", "note", "usable",
// "order", "key"}.
func PrintCommands(repo *source.Repo, t, name string) []D {
	key := [4]string{repo.Name, repo.Sha, t, py.Lower(name)}
	printMu.Lock()
	got, ok := printCache[key]
	printMu.Unlock()
	if ok {
		return got
	}
	got = printCollect(repo, t, name)
	printMu.Lock()
	printCache[key] = got
	printMu.Unlock()
	return got
}

// PrintFind – find: команда по ключу ответа print_command или nil.
func PrintFind(repo *source.Repo, t, name, cmdKey string) D {
	for _, c := range PrintCommands(repo, t, name) {
		if pyEq(idx(c, "key"), cmdKey) {
			return c
		}
	}
	return nil
}

func printTexts(ms []source.Module) []base.ModuleText {
	out := make([]base.ModuleText, len(ms))
	for i, x := range ms {
		out[i] = base.ModuleText{Origin: x.From, Text: x.Text}
	}
	return out
}

func printCollect(repo *source.Repo, t, name string) []D {
	var texts []base.ModuleText
	if printManagers[t] {
		texts = printTexts(must(repo.ModuleTexts("manager", t, name)))
	}
	proc := py.Lower(PrintConvention.Procedure)
	if len(texts) == 0 || !base.NewModuleCtx("manager", name, texts, t, false).Has(proc, true) {
		return []D{}
	}
	objXML, ok := must2(repo.ObjectXML(t, name))
	if !ok {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'encode'")
	}
	m := must(meta.MergeMeta(must(meta.LoadMeta(objXML)), must(repo.ObjectXMLExt(t, name))))
	fov := must(repo.FOValues())
	values := py.NewDict[string, any]()
	for k, v := range fov.Values.All() {
		values.Set(k, v)
	}
	p := NewPlatform(PlatformOpts{FoIndex: must(repo.FunctionalOptions()), FoValues: values,
		FetchDefined: repo.DefinedType})
	loader := func(kind, typ, mod string) []base.ModuleText {
		ms, err := repo.ModuleTexts(kind, typ, mod)
		if err != nil {
			formcode.Throw(err)
		}
		return printTexts(ms)
	}
	cat := must(repo.Catalog())
	session := must(repo.SessionAssumptions())
	sh := rt.NewShared()
	e := rt.NewEngine(rt.Opts{Shared: sh, Form: sh.Rt.NewFormModel(printEmptyForm, "", formcode.Fixer(p.Fix)),
		Meta: &rt.Meta{Meta: m}, FoOn: p.foOn, EnumValues: func(string) [][2]string { return nil }, Loader: loader,
		Catalog: cat, Session: session})
	st := e.Initial()
	var coll *base.Coll
	if !func() bool {
		sh.Rt.Optimistic = true // ветки по неизвестному – объединение: команды всех веток
		defer func() { sh.Rt.Optimistic = false }()
		lib, mgr := e.Module("common", "", PrintConvention.CollLib), e.Module("manager", t, name)
		if lib == nil || mgr == nil {
			return false
		}
		c, ok := e.Foreign(lib, py.Lower(PrintConvention.CollCtor), []bsl.Expr{}, st, []base.Value{}, 0).(*base.Coll)
		if !ok || c.Kind != "p:vt" {
			return false
		}
		coll = c
		e.Foreign(mgr, proc, make([]bsl.Expr, 1), st, []base.Value{c}, 0)
		return true
	}() {
		return []D{}
	}
	obj := FullName(t, name)
	var out []D
	seen := map[string]bool{}
	for _, r := range base.Bd(base.VtRows(coll, st), st).L().V {
		d := base.Bd(r.(*base.Coll), st).P()
		get := func(k string) base.Value {
			if x, ok := d.Get(k); ok {
				return x.V
			}
			return nil
		}
		template, ok := get("идентификатор").(string)
		if !ok || template == "" {
			continue
		}
		var opts []string
		if s, ok := get("функциональныеопции").(string); ok {
			for _, o := range strings.Split(s, ",") {
				if o = py.Strip(o); o != "" {
					opts = append(opts, o)
				}
			}
		}
		if get("скрытафункциональнымиопциями") == true || len(opts) > 0 && !slices.ContainsFunc(opts, p.foOn) {
			continue
		}
		title, ok := get("представление").(string)
		if !ok {
			title = template
		}
		manager, ok := get("менеджерпечати").(string)
		if !ok || manager == "" {
			manager = obj
		}
		params, ok := printPy(get("дополнительныепараметры"), st).(D)
		if !ok {
			params = newD()
		}
		sig := strings.Join([]string{template, manager, title, dumps(params, jopt{Indent: -1, Sort: true})}, "\x00")
		if seen[sig] {
			continue // та же команда в нескольких ветках
		}
		seen[sig] = true
		note := ""
		for _, nw := range printNotSheet {
			if !printFalsy(get(nw[0])) {
				note = nw[1]
				break
			}
		}
		var order any = 50
		if n, ok := printNum(get("порядок")); ok && truthy(n) {
			order = n
		}
		out = append(out, newD("template", template, "title", title, "manager", manager, "form",
			PrintConvention.Form, "params", newD("ИмяМенеджераПечати", manager, "ИменаМакетов", template,
				"ПараметрКоманды", newL("ref:"+obj), "ПараметрыПечати", params),
			"note", note, "usable", note == "", "order", order))
	}
	slices.SortStableFunc(out, func(a, b D) int {
		if x, y := num(idx(a, "order")).V, num(idx(b, "order")).V; x != y {
			if x < y {
				return -1
			}
			return 1
		}
		return strings.Compare(strOf(idx(a, "title")), strOf(idx(b, "title")))
	})
	count := map[string]int{}
	for _, c := range out {
		count[strOf(idx(c, "template"))]++
	}
	n := map[string]int{}
	for _, c := range out {
		tpl := strOf(idx(c, "template"))
		n[tpl]++
		if count[tpl] == 1 {
			c.Set("key", tpl)
		} else {
			c.Set("key", tpl+"~"+itoa(n[tpl]))
		}
	}
	if out == nil {
		out = []D{}
	}
	return out
}

// printFalsy – значение поля в (None, False, "", 0) Python (равенство: 0.0 и False – тоже).
func printFalsy(v base.Value) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	}
	if n, ok := printNum(v); ok {
		return !truthy(n)
	}
	return false
}

// printNum – isinstance(v, (int, float)) значения исполнителя (bool – тоже int): число JSON (TInt, TFloat – без
// источника).
func printNum(v base.Value) (any, bool) {
	switch x := v.(type) {
	case bool, int64, float64, *big.Int:
		return x, true
	case base.TInt:
		return printNum(x.V)
	case base.TFloat:
		return x.V, true
	}
	return nil, false
}

// printPy – _py: значение исполнителя → JSON для параметров открытия формы печати: строка, число, булево, структура,
// массив. Ссылка, дата и неизвестное – nil (ключ структуры с ним опускается).
func printPy(v base.Value, st *base.State) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return x
	}
	if n, ok := printNum(v); ok {
		return n
	}
	c, ok := v.(*base.Coll)
	if !ok {
		return nil
	}
	b := base.Bd(c, st)
	if l := b.L(); l != nil {
		out := newL()
		for _, i := range l.V {
			if y := printPy(i, st); y != nil {
				out.Append(y)
			}
		}
		return out
	}
	out := newD()
	switch {
	case b.P() != nil:
		for k, item := range b.P().All() {
			if strings.HasPrefix(k, "\x00") {
				continue
			}
			if y := printPy(item.V, st); y != nil {
				out.Set(item.Name, y)
			}
		}
	case b.M() != nil:
		m := b.M()
		for i, k := range m.Keys() {
			ks, ok := k.(string)
			if !ok || strings.HasPrefix(ks, "\x00") {
				continue
			}
			if y := printPy(m.Values()[i], st); y != nil {
				out.Set(ks, y)
			}
		}
	default:
		py.Throw("AttributeError", "object has no attribute 'items'")
	}
	return out
}
