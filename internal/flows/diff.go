// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/diff.py
//
// Разница двух прогонов сценария – что изменилось в поведении (переворот входа, правка кода): форма, реквизиты,
// которые код ставит объекту и форме, действия со строками, сообщения и исключения, итог записи и проверка заполнения,
// движения регистров, свои и прикладные процедуры. Сопоставление – по сути (этап, реквизит, элемент, текст, регистр и
// поле), а не по строке. Значение «при некоторых данных» – с «?». Вызов, который в одном прогоне не уложился в бюджет
// исполнителя, – не изменение поведения (noise).
package flows

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

// свойство формы в итоге исполнения → (подпись, свойство в событии журнала prop)
var formProps = []struct{ prop, title, p string }{{"visible", "видимость", "видимость"},
	{"enabled", "доступность", "доступность"}, {"readonly", "только просмотр", "толькопросмотр"},
	{"title", "заголовок", "заголовок"}, {"required", "обязательность", "автоотметканезаполненного"}}

// что можно выбрать в поле
var choice = map[string]string{"параметрывыбора": "параметры выбора", "связипараметроввыбора": "связи параметров выбора",
	"ограничениетипа": "ограничение типа", "списоквыбора": "список выбора"}

// BudgetStatus – статусы вызова от бюджета исполнителя, не от кода.
var BudgetStatus = map[string]bool{"cut": true, "over": true, "rollback": true, "depth": true}

var quiet = map[string]bool{"ЗаписьЖурналаРегистрации": true} // сообщение, которого пользователь не видит

// Kinds – виды фактов в порядке разницы; «действие» – только base.Ext (rt/ext_actions.go).
var Kinds = []string{"запись", "отказ", "сообщение", "действие", "исключение", "форма", "реквизит", "строки",
	"движение", "чужая запись", "процедура"}

var seenProps = map[string]string{"ТолькоПросмотр": "только просмотр", "Заголовок": "заголовок"}

// (base.Ext) свойство формы, которое поставил код, сверх seenProps (все свойства формы журнала – rt.FormProps): итога
// открытия у него нет – где и что поставил
var extSeenProps = map[string]string{"Модифицированность": "модифицированность", "АвтоЗаголовок": "автозаголовок",
	"КлючТекущегоВарианта": "ключ текущего варианта", "КлючНазначенияИспользования": "ключ назначения использования"}

// Staged – STAGED: виды фактов, у которых второй элемент ключа – этап
var Staged = map[string]bool{"запись": true, "отказ": true, "сообщение": true, "исключение": true, "реквизит": true,
	"строки": true, "чужая запись": true, "процедура": true, "действие": true}

// Fact – факт прогона: значение текстом, точно ли (не «при некоторых данных»), адрес в своём или прикладном коде,
// служебный ли, из событий формы или проверки заполнения (form), чем код считает невычисленное значение (src).
type Fact struct {
	V       any // строка; у полей чужой записи – значение журнала как есть
	Sure    bool
	At      string
	Service bool
	Form    bool
	Src     any // nil – ключа нет

	extSrc  *extRaiseSrc // (base.Ext) модуль, где поднято исключение, – ext_raise_rename.go
	extWhen []string     // (base.Ext) условия веток «при некоторых данных» – ext_when.go
}

// Canon – словарь факта Python: v, sure, at, service[, form][, src].
func (f *Fact) Canon() canon.Obj {
	o := canon.O("v", f.V, "sure", f.Sure, "at", f.At, "service", f.Service)
	if f.Form {
		o = append(o, canon.KV{K: "form", V: true})
	}
	if f.Src != nil {
		o = append(o, canon.KV{K: "src", V: f.Src})
	}
	return o
}

// Facts – {ключ: факт} в порядке вставки; ключ – кортеж (вид из Kinds, ...), элементы – строки или nil (None).
type Facts struct {
	keys [][]any
	vals []*Fact
	idx  map[string]int

	ext extFactsSide // (base.Ext) сторона прогона – ext_raise_rename.go
}

func NewFacts() *Facts { return &Facts{idx: map[string]int{}} }

func fkey(k []any) string { return string(canon.AppendList(nil, k)) }

// fkeyBufs – буферы ключей (fkeyB).
var fkeyBufs = sync.Pool{New: func() any { b := make([]byte, 0, 512); return &b }}

// fkeyB – fkey в буфер из пула (вернуть – fkeyBufs.Put): поиск по карте ключом string(*b) строки не выделяет (поиск
// – на каждом факте прогона, а ключ – JSON кортежа).
func fkeyB(k []any) *[]byte {
	b := fkeyBufs.Get().(*[]byte)
	*b = canon.AppendList((*b)[:0], k)
	return b
}

func (fs *Facts) Len() int { return len(fs.keys) }

// Get – facts.get(key).
func (fs *Facts) Get(k []any) *Fact {
	b := fkeyB(k)
	i, ok := fs.idx[string(*b)]
	fkeyBufs.Put(b)
	if ok {
		return fs.vals[i]
	}
	return nil
}

// Set – facts[key] = f (ключ, который уже есть, остаётся на своём месте).
func (fs *Facts) Set(k []any, f *Fact) {
	b := fkeyB(k)
	i, ok := fs.idx[string(*b)]
	if !ok {
		fs.idx[string(*b)] = len(fs.keys)
	}
	fkeyBufs.Put(b)
	if ok {
		fs.vals[i] = f
		return
	}
	fs.keys = append(fs.keys, k)
	fs.vals = append(fs.vals, f)
}

// intern – те же факты, строки – через str и val (одна копия на значение, см. impIntern); ключи и факты – новые,
// прежние не меняются (их могут держать другие).
func (fs *Facts) intern(str func(string) string, val func(any) any) {
	idx := make(map[string]int, len(fs.idx))
	for k, i := range fs.idx {
		idx[str(k)] = i
	}
	fs.idx = idx
	for i, k := range fs.keys {
		fs.keys[i] = val(k).([]any)
	}
	for i, f := range fs.vals {
		c := *f
		c.V, c.At, c.Src = val(c.V), str(c.At), val(c.Src)
		fs.vals[i] = &c
	}
}

// Keys – ключи в порядке вставки (только чтение).
func (fs *Facts) Keys() [][]any { return fs.keys }

// At – i-й факт в порядке вставки.
func (fs *Facts) At(i int) ([]any, *Fact) { return fs.keys[i], fs.vals[i] }

// Canon – [[ключ, факт]] в порядке вставки.
func (fs *Facts) Canon() []any {
	out := make([]any, len(fs.keys))
	for i, k := range fs.keys {
		out[i] = []any{slices.Clone(k), fs.vals[i].Canon()}
	}
	return out
}

func parentOf(st canon.Obj) (int, bool) {
	p := get(st, "parent")
	if !isInt(p) {
		return 0, false
	}
	n := toInt(p)
	return n, n >= 0
}

// rootNames – этап → имя этапа верхнего уровня; в «Изменение полей» – поле («ПриИзменении: Элемент»).
func rootNames(stages []canon.Obj) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		r, kid := s, canon.Obj(nil)
		for {
			p, ok := parentOf(r)
			if !ok {
				break
			}
			r, kid = stages[p], r
		}
		if kid != nil && pyEq(mustGet(r, "name"), "Изменение полей") {
			out[i] = pstr(mustGet(kid, "name"))
		} else {
			out[i] = pstr(mustGet(r, "name"))
		}
	}
	return out
}

// formStages – этап → его исполняет форма или проверка заполнения (сам этап или объемлющий).
func formStages(stages []canon.Obj) []bool {
	out := make([]bool, len(stages))
	for i, s := range stages {
		r, form := s, false
		for {
			form = form || pyEq(get(r, "kind"), "форма") || pyEq(get(r, "name"), "ПроверкаЗаполнения")
			p, ok := parentOf(r)
			if !ok {
				break
			}
			r = stages[p]
		}
		out[i] = form
	}
	return out
}

// text – _text: Истина / Ложь / неизвестно (None) / str.
func text(v any) string {
	switch v {
	case true:
		return "Истина"
	case false:
		return "Ложь"
	case nil:
		return "неизвестно"
	}
	return pstr(v)
}

// why – причина итога записи без перечня обработчиков, в которых Отказ решают неизвестные данные (их число).
func why(w string) string {
	h, rest, ok := strings.Cut(w, ": ")
	if ok && strings.HasPrefix(h, "Отказ решают") {
		return h + " (обработчиков " + strconv.Itoa(len(strings.Split(rest, ", "))) + ")"
	}
	return w
}

func rank(state string) int {
	switch state {
	case "исполнена":
		return 3
	case "может быть":
		return 2
	case "бюджет":
		return 1
	}
	return 0
}

// joinVals – " / ".join(sorted(набор значений)).
func joinVals(vals []any) string {
	ss := make([]string, len(vals))
	for i, v := range vals {
		s, ok := v.(string)
		if !ok {
			panic(&py.Exc{Type: "TypeError", Msg: "sequence item " + strconv.Itoa(i) + ": expected str instance"})
		}
		ss[i] = s
	}
	slices.Sort(ss)
	return strings.Join(ss, " / ")
}

type factsRun struct {
	b     *Brief
	out   *Facts
	many  map[string][]any // ключ → набор значений (у одного значения – одна запись)
	now   int
	formy []bool
	extMv *extMoves // (base.Ext) записи наборов движений – ext_moves.go
	// extWhen – (base.Ext) условия веток события, факты которого пишутся (ext_when.go)
	extWhen string
}

type putOpt struct {
	call, line    int
	service, form bool
	many          bool
}

func (r *factsRun) put(key []any, v any, sure bool, o putOpt) {
	if o.many {
		if f := r.out.Get(key); f != nil {
			k := fkey(key)
			seen, ok := r.many[k]
			if !ok {
				seen = []any{f.V}
			}
			if !slices.ContainsFunc(seen, func(x any) bool { return hkey(x) == hkey(v) }) {
				seen = append(seen, v)
			}
			r.many[k] = seen
			f.V, f.Sure = joinVals(seen), f.Sure && sure
			r.extWhenAdd(f)
			return
		}
	}
	f := &Fact{V: v, Sure: sure, Service: o.service, extWhen: extWhenOf(r.extWhen)}
	if o.call >= 0 {
		_, f.At = r.b.Site(o.call, o.line)
	}
	if o.form || 0 <= r.now && r.now < len(r.formy) && r.formy[r.now] {
		f.Form = true
	}
	r.out.Set(key, f)
}

// tup – кортеж Python (ключ факта).
func tup(xs ...any) []any { return xs }

// FactsOf – facts(brief): прогон → факты. Ключ – кортеж, первый элемент – вид из Kinds.
func FactsOf(b *Brief) *Facts {
	t, res := b.T, b.Run.Result
	c, stages := t.Calls, t.Stages
	root, formy := rootNames(stages), formStages(stages)
	r := &factsRun{b: b, out: NewFacts(), many: map[string][]any{}, now: -1, formy: formy}
	if base.Ext {
		r.out.ext.repo = b.Repo
	}
	at := func(call, line int) putOpt { return putOpt{call: call, line: line} }
	none := putOpt{call: -1}

	stageOf := func(e TEvent) string {
		s := e.Stage
		if s < 0 {
			s = -1
			if e.Call >= 0 {
				s = c.Stage[e.Call]
			}
		}
		r.now = s
		if 0 <= s && s < len(root) {
			return root[s]
		}
		return ""
	}

	// (base.Ext) этапы, у записи которых есть «проверит при записи», – итог списка ПроверяемыеРеквизиты там повтор
	var extWriteChecked map[string]bool
	if base.Ext {
		extWriteChecked = map[string]bool{}
		for _, e := range t.Events {
			if e.Kind == "write" && len(list(get(get(e.D, "checked"), "checked"))) > 0 {
				s := e.Stage
				if s < 0 && e.Call >= 0 {
					s = c.Stage[e.Call]
				}
				if 0 <= s && s < len(root) {
					extWriteChecked[root[s]] = true
				}
			}
		}
	}

	// форма после открытия: свойства элементов, которые поставил код (адрес – последнее присваивание в журнале)
	var unknown []any
	unknownSet := map[string]bool{}
	for _, x := range list(get(res, "unknown")) {
		if !unknownSet[hkey(x)] {
			unknownSet[hkey(x)] = true
			unknown = append(unknown, x)
		}
	}
	type where struct{ call, line int }
	wh := map[string]where{}
	for _, e := range t.Events {
		if e.Kind == "prop" {
			wh[fkey(tup(get(e.D, "el"), get(e.D, "p")))] = where{e.Call, e.Line}
		}
	}
	for _, fp := range formProps {
		props, _ := get(res, fp.prop).(canon.Obj)
		for _, kv := range props {
			v := text(kv.V)
			if fp.prop == "visible" && unknownSet[hkey(kv.K)] {
				v = "неизвестно"
			}
			w, ok := wh[fkey(tup(kv.K, fp.p))]
			if !ok {
				w = where{-1, 0}
			}
			r.put(tup("форма", kv.K, fp.title), v, true, at(w.call, w.line))
		}
	}
	if base.Ext { // (base.Ext) остальные свойства элементов, которые поставил код (rt/ext_item_props.go)
		els, _ := get(res, rt.ExtPropsPart).(canon.Obj)
		for _, el := range els {
			props, _ := el.V.(canon.Obj)
			for _, kv := range props {
				r.put(tup("форма", el.K, kv.K), text(kv.V), true, none)
			}
		}
		r.extCa(res) // (base.Ext) условное оформление вне свойств полей (ext_ca.go)
	}
	visible := map[string]bool{}
	if vs, ok := get(res, "visible").(canon.Obj); ok {
		for _, kv := range vs {
			visible[hkey(kv.K)] = true
		}
	}
	// порядок обхода set Python (unknown - visible) зависит от хешей строк: здесь – порядок итога; на сами факты и
	// разницу (diff сортирует ключи) он не влияет
	for _, el := range unknown {
		if !visible[hkey(el)] {
			r.put(tup("форма", el, "видимость"), "неизвестно", true, none)
		}
	}
	for _, kv := range b.Run.FoHidden {
		var opts []string
		for _, x := range list(kv.V) {
			opts = append(opts, pstr(x))
		}
		r.put(tup("форма", kv.K, "скрыт опцией"), strings.Join(opts, ", "), true, none)
	}
	if fr := get(res, "form_readonly"); fr != nil {
		r.put(tup("форма", "(форма)", "только просмотр"), text(fr), true, none)
	}

	lists := map[string][]string{}
	var extTexts []any // (base.Ext) тексты журнала – для запросов (ext_query.go)
	texts := func() []any {
		if extTexts == nil {
			extTexts = list(t.Texts)
		}
		return extTexts
	}
	for _, e := range t.Events {
		call, kind, line, d := e.Call, e.Kind, e.Line, e.D
		sure := e.Maybe == 0
		if base.Ext {
			r.extWhen = gets(d, rt.ExtWhenKey) // есть только у «при некоторых данных»
		}
		stage := stageOf(e)
		p, _ := get(d, "p").(string)
		of := get(d, "of")
		switch {
		case kind == "prop" && choice[p] != "":
			v := text(get(d, "v"))
			if p == "списоквыбора" { // действия со списком выбора – по порядку, итог – значения списка
				el := fkey(tup(get(d, "el")))
				got := lists[el]
				how := get(d, "how")
				switch {
				case pyEq(how, "Очистить"):
					got = nil
				case pyEq(how, "ЗагрузитьЗначения"):
					got = []string{"(значения кодом)"}
				}
				if pyEq(how, "Добавить") || pyEq(how, "Вставить") {
					got = append(got, v)
				}
				lists[el] = got
				v = strings.Join(got, ", ")
				if v == "" {
					v = "пусто"
				}
			}
			r.put(tup("форма", get(d, "el"), choice[p]), v, sure, at(call, line))
		case kind == "attr" && pyEq(of, "форма") && (seenProps[gets(d, "name")] != "" ||
			base.Ext && extSeenProps[gets(d, "name")] != ""):
			// Форма.ТолькоПросмотр и из общего модуля – свойство формы, не реквизит: итог открытия уже есть
			// (form_readonly) – здесь только где его поставил код, после открытия – по этапу
			title := seenProps[gets(d, "name")]
			if title == "" {
				title = extSeenProps[gets(d, "name")]
			}
			key := tup("форма", "(форма)", title)
			if f := r.out.Get(key); stage == "Открытие формы" && f != nil {
				_, f.At = b.Site(call, line)
			} else {
				r.put(tup("форма", "(форма)", title+" · "+stage), text(get(d, "v")), sure, at(call, line))
			}
		case base.Ext && kind == "attr" && (pyEq(of, rt.ExtReturnOf) || pyEq(of, rt.ExtEventOf) || pyEq(of, rt.ExtCheckOf)):
			// (base.Ext) результат функции, вызванной напрямую; Отказ и СтандартнаяОбработка события пользователя;
			// проверяемые реквизиты после обработчиков проверки заполнения (объекта – если у записи этапа нет
			// «проверит при записи» по реквизитам: тот же список)
			if pyEq(of, rt.ExtCheckOf) && pyEq(get(d, "name"), "ПроверяемыеРеквизиты") && extWriteChecked[stage] {
				break
			}
			r.put(tup("реквизит", stage, of, get(d, "name")), text(get(d, "v")), sure, at(call, line))
		case base.Ext && kind == "attr" && (pyEq(of, rt.ExtCallOutOf) || pyEq(of, rt.ExtCallInOf) ||
			pyEq(of, rt.ExtSetOf) || pyEq(of, rt.ExtCalledOf)):
			// (base.Ext) итог вызова процедуры правки, аргументы её вызовов вне правки (ext_callout.go), её
			// присваивания (ext_set.go) и вызовы методов платформы (ext_called.go): вызовов на этапе несколько –
			// значения через « / »
			o := at(call, line)
			o.many = true
			r.put(tup("реквизит", stage, of, get(d, "name")), text(get(d, "v")), sure, o)
		case base.Ext && kind == "query": // (base.Ext) текст и параметры запроса своего кода (ext_query.go)
			r.extQuery(e, stage, sure, texts)
		case kind == "attr" && (pyEq(of, "объект") || pyEq(of, "форма")):
			key := tup("реквизит", stage, mustGet(d, "of"), get(d, "name"))
			o := at(call, line)
			// (base.Ext) реквизит в поле формы – видит пользователь (rt/ext_form_shown.go)
			o.service = pyEq(of, "форма") && !(base.Ext && truthy(get(d, "shown")))
			r.put(key, text(get(d, "v")), sure, o)
			if src := get(d, "src"); truthy(src) {
				r.out.Get(key).Src = src // значение не вычислено – чем его считает код
			}
		case kind == "row": // поле строки – значение, которое поставил код; действие со строками – «да»
			fld := get(d, "field")
			if !truthy(fld) {
				fld = ""
			}
			v := "да"
			if pyEq(get(d, "how"), "=") {
				v = text(get(d, "v"))
			}
			o := at(call, line)
			o.many = true
			r.put(tup("строки", stage, get(d, "tab"), get(d, "how"), fld), v, sure, o)
		case base.Ext && (kind == "open_form" || kind == rt.ExtActionEvent):
			// (base.Ext) действие платформы, которое видит пользователь: открытие формы, оповещение, выбор
			if (pyEq(get(d, "how"), "УстановитьПривилегированныйРежим") || pyEq(get(d, "how"), "Заблокировать")) &&
				!b.extOwnCall(call) {
				break // режим сеанса и блокировка – только своего кода и модулей правки (ext_query.go, extOwnCall)
			}
			what := "ОткрытьФорму"
			if kind == rt.ExtActionEvent {
				what = gets(d, "how")
			}
			if n := get(d, "form"); n != nil {
				what += " " + pstr(n)
				if p := get(d, "params"); p != nil {
					what += " (" + pstr(p) + ")" // параметры формы – ext_actions.go (extOpenParams)
				}
			} else if n := get(d, "what"); n != nil {
				what += " «" + pstr(n) + "»"
			}
			if v := get(d, "arg"); v != nil {
				what += " (передаёт " + pstr(v) + ")" // значение, которое получит другая форма, – ext_actions.go
			}
			r.put(tup("действие", stage, what), "да", sure, at(call, line))
		case kind == "message" && !quiet[gets(d, "how")]:
			txt := get(d, "text")
			if !truthy(txt) {
				txt = get(d, "tpl")
			}
			if !truthy(txt) {
				txt = "(текст неизвестен)"
			}
			key := tup("сообщение", stage, txt)
			if f := get(d, "field"); truthy(f) {
				key = append(key, "поле "+pstr(f))
			}
			if dl := get(d, "dialog"); base.Ext && dl != nil {
				key = append(key, pstr(dl)) // (base.Ext) кнопки, таймаут, заголовок диалога – rt/ext_actions.go
			}
			r.put(key, "да", sure, at(call, line))
		case kind == "raise" && truthy(get(d, "text")):
			// где – процедура своего или прикладного кода: ошибка платформы (индекс за строками) у всех мест одна
			a, _ := b.Site(call, line)
			w := ""
			if a >= 0 {
				pr := t.Procs[c.Proc[a]]
				w = b.Short(pr.Mod) + "." + pr.Name
			}
			key := tup("исключение", stage, mustGet(d, "text"), w)
			r.put(key, "да", sure, at(call, line))
			if base.Ext && a >= 0 {
				r.extRaiseAt(key, c.Proc[a]) // (base.Ext) модуль места – ext_raise_rename.go
			}
		case kind == "cancel":
			r.put(tup("отказ", stage, "открытие"), "да", sure, at(call, line))
		case kind == "write":
			what := get(d, "what")
			if !truthy(what) {
				what = ""
			}
			v := "решают данные"
			switch w := get(d, "written"); {
			case pyEq(w, true):
				v = "записан"
			case pyEq(w, false):
				v = "не записан"
			}
			if y := get(d, "why"); truthy(y) {
				v += ": " + why(pstr(mustGet(d, "why")))
			}
			r.put(tup("запись", stage, what), v, true, at(call, line))
			for _, a := range list(get(get(d, "posting"), "checked")) {
				r.put(tup("запись", stage, "проверит при проведении", a), "да", true, putOpt{call: -1, form: true})
			}
			for _, a := range list(get(get(d, "checked"), "checked")) {
				r.put(tup("запись", stage, "проверит при записи", a), "да", true, putOpt{call: -1, form: true})
			}
		case kind == "move":
			if base.Ext { // (base.Ext) записи наборов – ext_moves.go
				r.extMove(d, sure, truthy(get(d, "indep")) && (call < 0 || b.Layer[call] == LIB))
			}
			// независимый набор (СоздатьНаборЗаписей) библиотеки – служебное; своего и прикладного кода – поведение
			v, ok := d.Get("v")
			if !ok {
				v = "да"
				if truthy(get(d, "replace")) {
					v = "замещение " + pstr(mustGet(d, "replace")) // Записать(Замещение)
				}
			}
			if op := get(d, "op"); (pyEq(op, "Записать") || pyEq(op, "запись")) && pyEq(get(d, "rows"), 0) {
				// пустой набор с замещением стирает записи по отбору (прежние движения документа)
				if pyEq(v, "да") {
					v = "пустой набор"
				} else {
					v = pstr(v) + ", пустой набор"
				}
			}
			col := get(d, "col")
			if !truthy(col) {
				col = ""
			}
			o := at(call, line)
			o.service = truthy(get(d, "indep")) && (call < 0 || b.Layer[call] == LIB)
			o.many = true
			r.put(tup("движение", get(d, "reg"), get(d, "op"), col), text(v), sure, o)
			if f := get(d, rt.ExtFilterData); base.Ext && f != nil { // (base.Ext) отбор набора – rt/ext_set_filter.go
				r.put(tup("движение", get(d, "reg"), get(d, "op"), "отбор"), text(f), sure, o)
			}
		case kind == "fwrite":
			// код пишет другой объект (по ссылке или новый): операция и поля, которые он поставил до неё
			o := at(call, line)
			o.service = call >= 0 && b.Layer[call] == LIB
			o.many = true
			what := pstr(mustGet(d, "what"))
			if truthy(get(d, "new")) {
				what += " (новый)"
			}
			op := mustGet(d, "op")
			v := "да"
			if m := get(d, "mode"); truthy(m) {
				v = "режим " + pstr(mustGet(d, "mode"))
			}
			r.put(tup("чужая запись", stage, what, op, ""), v, sure, o)
			fields, _ := get(d, "fields").(canon.Obj)
			for _, kv := range fields {
				r.put(tup("чужая запись", stage, what, op, kv.K), kv.V, sure, o)
			}
		}
	}
	r.extWhen = ""
	if base.Ext {
		r.extMovesPut()
	}
	r.now = -1
	for s, st := range stages {
		// Отказ обработчика: известный; «неизвестно» – уже в итоге записи («решают данные»)
		x := get(get(st, "outcome"), "Отказ")
		if x != nil && !pyEq(x, false) && !pyEq(x, "неизвестно") {
			r.put(tup("отказ", root[s], mustGet(st, "name")), text(x), true, putOpt{call: -1, form: formy[s]})
		}
	}

	// свои и прикладные процедуры: исполнена, при некоторых данных, не уложилась в бюджет
	seen := NewFacts() // ключ → состояние (V)
	formp := map[string]bool{}
	for i := 0; i < b.N; i++ {
		if b.Layer[i] == LIB {
			continue
		}
		pr := t.Procs[c.Proc[i]]
		s := c.Stage[i]
		rn := ""
		if s >= 0 {
			if s >= len(root) {
				indexErr()
			}
			rn = root[s]
		}
		name := pr.Name
		if pr.Ext != "" {
			name += " [" + pr.Ext + "]"
		}
		key := tup("процедура", rn, b.Short(pr.Mod), name)
		fk := fkeyB(key)
		prev, ok := formp[string(*fk)]
		if !ok {
			prev = true
		}
		if v := prev && 0 <= s && s < len(formy) && formy[s]; !ok || v != prev { // только из событий формы
			formp[string(*fk)] = v
		}
		fkeyBufs.Put(fk)
		st := b.Status[i]
		state := st
		switch {
		case BudgetStatus[st]:
			state = "бюджет"
		case st == "" && c.Maybe[i] != 0:
			state = "может быть"
		case st == "":
			state = "исполнена"
		}
		// одна процедура этапа вызывается много раз: исполнена хоть раз точно > может быть > не исполнена
		if f := seen.Get(key); f == nil || rank(state) > rank(f.V.(string)) {
			seen.Set(key, &Fact{V: state})
		}
	}
	for i, key := range seen.Keys() {
		state := seen.vals[i].V.(string)
		fk := fkeyB(key)
		form := formp[string(*fk)]
		fkeyBufs.Put(fk)
		r.put(key, state, state != "может быть", putOpt{call: -1, service: true, form: form})
	}
	return r.out
}

// AsPosting – факты прогона «Записать» с этапом «Проведение» вместо «Запись» (переворот записать ↔ провести).
func AsPosting(fs *Facts) *Facts {
	out := NewFacts()
	out.ext = fs.ext
	for i, key := range fs.keys {
		if Staged[pstr(key[0])] && len(key) > 1 && pyEq(key[1], "Запись") {
			key = append(tup(key[0], "Проведение"), key[2:]...)
		}
		out.Set(key, fs.vals[i])
	}
	return out
}

func show(f *Fact) string {
	if f == nil {
		return "нет"
	}
	s, ok := f.V.(string)
	if !ok {
		panic(&py.Exc{Type: "TypeError", Msg: "unsupported operand type(s) for +"})
	}
	if !f.Sure {
		s += "?"
	}
	return s
}

// refused – этапы, запись которых отменена: {«Запись» | «Проведение»}.
func refused(fs *Facts) map[string]bool {
	out := map[string]bool{}
	for i, key := range fs.keys {
		if pyEq(key[0], "запись") && len(key) == 3 {
			if s, _ := fs.vals[i].V.(string); strings.HasPrefix(s, "не записан") {
				out[pstr(key[1])] = true
			}
		}
	}
	return out
}

func minus(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for x := range a {
		if !b[x] {
			out[x] = true
		}
	}
	return out
}

// keyLess – сортировка ключей разницы: (KINDS.index(вид), [str(x) for x in ключ[1:]]).
func keyCmp(a, b []any) int {
	ia, ib := slices.Index(Kinds, pstr(a[0])), slices.Index(Kinds, pstr(b[0]))
	if ia < 0 || ib < 0 {
		panic(&py.Exc{Type: "ValueError", Msg: "tuple.index(x): x not in tuple"})
	}
	if ia != ib {
		return ia - ib
	}
	for i := 1; i < min(len(a), len(b)); i++ {
		if c := strings.Compare(pstr(a[i]), pstr(b[i])); c != 0 {
			return c
		}
	}
	return len(a) - len(b)
}

// DiffFacts – diff(a, b): {"changes": [{"kind", "key", "a", "b", "at", "service"[, "src"][, "form"]}], "noise",
// "cascade"} – значение «было» и «стало» с «?» при некоторых данных, «нет» – факта нет. Различие процедуры, у которой
// в одном из прогонов бюджет, – в noise. Запись в одном прогоне отменена, в другом нет: факты этапа записи и движения,
// которых нет в прогоне с отменой, – cascade.
func DiffFacts(a, b *Facts) canon.Obj {
	changes, noise, cascade := []any{}, []any{}, []any{}
	offA, offB := refused(a), refused(b)
	var keys [][]any
	seen := map[string]bool{}
	for _, fs := range []*Facts{a, b} {
		for _, key := range fs.keys {
			if s := fkey(key); !seen[s] {
				seen[s] = true
				keys = append(keys, key)
			}
		}
	}
	slices.SortStableFunc(keys, keyCmp)
	for _, key := range keys {
		fa, fb := a.Get(key), b.Get(key)
		va, vb := show(fa), show(fb)
		when := false
		if va == vb {
			if !base.Ext || !extWhenDiffer(fa, fb) {
				continue
			}
			va, vb = extWhenPair(fa, fb, va, vb) // (base.Ext) условия веток – ext_when.go
			when = true
		}
		f := fb
		if f == nil {
			f = fa
		}
		item := canon.O("kind", key[0], "key", slices.Clone(key[1:]), "a", va, "b", vb, "at", f.At,
			"service", f.Service)
		var src any
		if fb != nil && truthy(fb.Src) {
			src = fb.Src
		} else if fa != nil && truthy(fa.Src) {
			src = fa.Src
		}
		if src != nil {
			item = append(item, canon.KV{K: "src", V: src})
		}
		if f.Form {
			item = append(item, canon.KV{K: "form", V: true})
		}
		if when {
			item = append(item, canon.KV{K: extWhenItem, V: true})
		}
		var stages map[string]bool
		switch {
		case vb == "нет":
			stages = minus(offB, offA)
		case va == "нет":
			stages = minus(offA, offB)
		}
		switch {
		case pyEq(key[0], "процедура") && (va == "бюджет" || vb == "бюджет"):
			noise = append(noise, item)
		case len(stages) > 0 && (!pyEq(key[0], "движение") && stages[pstr(key[1])] || pyEq(key[0], "движение")):
			cascade = append(cascade, item)
		default:
			changes = append(changes, item)
		}
	}
	if base.Ext {
		// исключение в переименованной процедуре – не изменение (ext_raise_rename.go)
		changes = extRenamedRaise(changes, a, b)
		changes = extCallOutOnly(changes) // итог вызова процедуры правки, запрос – когда больше ничего не видно
		changes, cascade = extMovesOnly(changes, cascade) // записи регистра – когда у него не видно другого (ext_moves.go)
		extQueryShort(changes)
	}
	return canon.O("changes", changes, "noise", noise, "cascade", cascade)
}

// Unformed – запись обменом против записи из формы: что ушло вместе с событиями формы и проверкой заполнения, –
// отдельно (unformed), а не изменения.
func Unformed(d canon.Obj) canon.Obj {
	gone, keep := []any{}, []any{}
	for _, c := range list(mustGet(d, "changes")) {
		if truthy(get(c, "form")) && pyEq(mustGet(c, "b"), "нет") {
			gone = append(gone, c)
		} else {
			keep = append(keep, c)
		}
	}
	return with(d, "changes", keep, "unformed", gone)
}

// Compare – compare(run_a, run_b, edited): два прогона → diff их фактов.
func Compare(runA, runB *Run, edited []string) (canon.Obj, error) {
	a, err := NewBrief(runA, edited)
	if err != nil {
		return nil, err
	}
	b, err := NewBrief(runB, edited)
	if err != nil {
		return nil, err
	}
	return DiffFacts(FactsOf(a), FactsOf(b)), nil
}
