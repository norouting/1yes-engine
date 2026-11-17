// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/sample.py
package rt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// sampleState – поля раздела sample, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type sampleState struct {
	smp smpCache // _samples (sample_smp.go)
}

// smpRecForm – info["form"] записи-фактуры (rec_form): подпись типов ВЫРАЗИТЬ, при которой форма открывалась, и что
// она решила.
type smpRecForm struct {
	sig string
	got *Dict
}

// smpWrittenStd – _WRITTEN_STD: стандартные реквизиты, которые объект, записанный кодом, хранит сам (sampleAttr:
// записанное – раньше правила примера).
var smpWrittenStd = map[string]bool{"наименование": true, "код": true, "номер": true, "дата": true,
	"пометкаудаления": true, "проведен": true}

// smpRefRe – тип ссылки: «(cfg:)Вид Ref.Имя».
var smpRefRe = pyre.MustCompile(`(?:cfg:)?(\w+)Ref\.(\w+)`, 0)

// smpRefPrefRe – re.match(r"(?:cfg:)?\w+Ref\.", t): тип – ссылка.
var smpRefPrefRe = pyre.MustCompile(`(?:cfg:)?\w+Ref\.`, 0)

// smpInt – int(s) у строки из цифр (isdigit): цифры Unicode – как у Python.
func smpInt(s string) int {
	b, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	return int(b.Int64())
}

// Samples – samples: Примерные значения по типам – как у результата отчёта на СКД (dcsresult.Samples); даты – неделя от
// даты сеанса (не задана – от сегодня).
func (e *Engine) Samples() Samples {
	return e.smpSamples()
}

// SampleValue – sample_value: Примерное значение k-й записи по типам (первый тип): ссылка – пример №k (Ref «sample»:
// равен ссылке с тем же номером, представление «<Объект> k», документ – «<Представление> 0000-0000k от <дата>»),
// перечисление – его значения по порядку, число, дата, строка, булево – как у результата отчёта, ...
func (e *Engine) SampleValue(types []string, k int, key, title string) base.Value {
	t, none := "", true
	if len(types) > 0 {
		t, none = types[0], false
	}
	e.smpSamples()
	m := smpRefRe.FullMatch(t)
	if m != nil && m.Group(1) == "Enum" {
		vals := e.EnumList(m.Group(2))
		if len(vals) == 0 {
			return base.U
		}
		i := (k - 1) % len(vals)
		if i < 0 {
			i += len(vals)
		}
		name, syn := vals[i][0], vals[i][1]
		if syn == "" {
			syn = source.Humanize(name)
		}
		return &base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(m.Group(2)), Name: py.Lower(name), Pres: syn}
	}
	if m != nil && base.XmlRef.Has(m.Group(1)+"Ref") {
		r := &base.Ref{Kind: "sample", Type: base.Get(base.XmlRef, m.Group(1)+"Ref", "") + "." + py.Lower(m.Group(2)),
			Name: strconv.Itoa(k), Pres: e.smpValue([]string{"cfg:" + m.Group(1) + "Ref." + m.Group(2)}, k, key, title)}
		if e.Track {
			k2 := Key2{r.Type, r.Name}
			e.RecPres.SetDefault(k2, r.Pres.(string)) // подпись записи в мастере
		}
		return r
	}
	switch {
	case none:
	case t == "xs:boolean":
		return false // пустое значение типа: без необычных вариантов вывода
	case t == "xs:decimal":
		return base.Norm(e.smpNumber(key, k, ""))
	case t == "xs:dateTime":
		return &base.Date{S: e.smpDate(k) + "000000"}
	case t == "xs:string":
		return e.smpValue([]string{t}, k, key, title)
	case t == "v8:ValueStorage":
		return e.Rt().Empty("p:vstore")
	}
	if title == "" {
		title = source.Humanize(metaRtLast(key, "."))
	}
	return title + " " + strconv.Itoa(k)
}

// PredefName – predef_name: ИмяПредопределенныхДанных: у предопределённого элемента – его имя, как в конфигурации; у
// пустой ссылки – пустая строка.
func (e *Engine) PredefName(ref *base.Ref) string {
	if ref.Kind != "predef" {
		return ""
	}
	pref, low, _ := strings.Cut(ref.Type, ".")
	if kind := base.Get(base.RefKind, pref, ""); kind != "" {
		for _, x := range e.PredefItems(kind, e.MetaProper(kind, low, low)) {
			if py.Lower(x.Name) == ref.Name {
				if x.Name != "" {
					return x.Name
				}
				break
			}
		}
	}
	if p, ok := e.Pretty[Key2{ref.Type, ref.Name}]; ok {
		return p
	}
	return ref.Name
}

// SampleAttr – sample_attr: Реквизит примерной ссылки – пример того же номера по типу реквизита (метаданные объекта);
// стандартные – номер, дата, код, наименование, пометка удаления, проведён; запись примера не предопределённая.
func (e *Engine) SampleAttr(ref *base.Ref, key, text string) base.Value {
	pref, low, _ := strings.Cut(ref.Type, ".")
	kind := base.Get(base.RefKind, pref, "")
	k := 1
	if py.IsDigitStr(ref.Name) {
		k = smpInt(ref.Name)
	}
	proper := low
	if kind != "" {
		proper = e.MetaProper(kind, low, low)
	}
	key = base.Get(base.StdAlias, key, key)
	switch key {
	case "ссылка":
		return ref
	case "имяпредопределенныхданных", "predefineddataname":
		return ""
	}
	var info *Dict
	if e.Track {
		info = e.AlwaysInfo(ref)
	}
	if info != nil {
		// запись набора примера (иерархия, владелец): родитель и владелец – по набору, номер – место в наборе
		k = recAs[int](dictGet(info, "k"))
		switch key {
		case "родитель", "parent":
			return dictGet(info, "parent")
		case "владелец", "owner":
			if o := dictGet(info, "owner"); o != nil {
				return o
			}
			return base.U
		}
		dem, _ := dictGet(info, "dem").(*Dict)
		if truthy(dictGet(info, "obj_written")) && smpWrittenStd[key] && dem.Has(key) {
			v := dictGet(dem, key)
			d, isDate := v.(*base.Date)
			if !((key == "номер" || key == "код") && v == "") && !(key == "дата" && isDate && d.S == base.EmptyDate.S) {
				// объект, который записал код (set_store): стандартный реквизит – записанный; пустые номер, код и
				// дату 1С ставит при записи сама – они по правилу примера ниже
				return v
			}
		}
	}
	switch key {
	case "наименование", "представление", "presentation":
		if p, ok := ref.Pres.(string); ok {
			return p
		}
		return source.Humanize(proper) + " " + strconv.Itoa(k)
	case "код":
		return fmt.Sprintf("%09d", k)
	case "номер":
		return fmt.Sprintf("0000-%06d", k)
	case "дата":
		return &base.Date{S: e.smpDate(k) + "120000"}
	case "пометкаудаления", "этогруппа", "предопределенный":
		return false
	case "проведен":
		return true
	}
	var m *meta.Meta
	if kind != "" {
		m = e.metaRtOf(kind, proper)
	}
	if key == "владелец" && e.Track && m != nil {
		// пример мастера: владелец записи примера – пример №1 владельца (у справочника с одним видом владельца)
		var owners []string
		for _, o := range m.Owners {
			if strings.Contains(o, ".") {
				owners = append(owners, o)
			}
		}
		if len(owners) != 1 {
			return base.U
		}
		okind, oname, _ := strings.Cut(owners[0], ".")
		types := []string{"cfg:" + okind + "Ref." + oname}
		def := e.SampleValue(types, 1, proper+".владелец", "Владелец")
		return e.SrcRead(base.Tuple{kind, m.Name, nil, "Владелец"}, types, k, "Владелец", Key2{ref.Type, ref.Name}, def)
	}
	if m == nil {
		return base.U
	}
	for n, a := range m.Attrs.All() {
		if py.Lower(n) != key {
			continue
		}
		syn := a.Synonym
		if syn == "" {
			syn = n
		}
		if !e.Track {
			if a.Synonym == "" {
				syn = text
			}
			return e.SampleValue(a.Types, k, proper+"."+key, syn)
		}
		// пример мастера: реквизит записи – источник (его значение можно задать, решения его помнят); у записи
		// набора примера по умолчанию – первое значение из списка вариантов; у фактуры – значения привязки
		// (q_fact), остальное – по умолчанию фактуры
		var def base.Value
		dem, _ := dictGet(info, "dem").(*Dict)
		hints, _ := e.QHints.Get(Key2{ref.Type, key})
		if len(hints) == 0 {
			hints = a.Types
		}
		switch {
		case info != nil && dictGet(info, "fix") != nil:
			// фактура: запись, созданная в своей форме объекта – что форма поставила, иначе значение до формы
			fix, _ := dictGet(info, "fix").(*Dict)
			form := NewDict()
			if !fix.Has(key) {
				form = e.recForm(Key2{ref.Type, ref.Name})
			}
			if x, ok := form.Get(key); ok {
				def = x
			} else {
				def = e.factValue(ref, info, n, a, proper, k)
			}
		case info != nil && dem.Has(key):
			def = dictGet(dem, key) // запись по требованию кода – то, что код искал
		case info != nil && dem != nil:
			// остальные поля записи по требованию – как у новой записи (строка, число, дата пусты)
			def = e.RecDefault(hints, k, proper+"."+key, syn, OptBool{V: a.Required, Ok: true})
		case info != nil:
			// база с историей: поле записи, которое мастер не задал, – как у новой записи (пусто; обязательная
			// ссылка – первый предопределённый), а не пример: из него код посчитал бы количества
			fact := OptBool{}
			if e.BaseNew {
				fact = OptBool{V: a.Required, Ok: true}
			}
			def = e.RecDefault(hints, k, proper+"."+key, syn, fact)
		case !a.Required && len(a.Types) == 1 && smpRefPrefRe.Match(a.Types[0]) != nil &&
			!strings.Contains(a.Types[0], "EnumRef."):
			def = base.EmptyValue(a.Types) // необязательная ссылка – пуста, как у той же записи в запросе
		default:
			def = base.Missing
		}
		return e.SrcRead(base.Tuple{kind, m.Name, nil, n}, a.Types, k, syn, Key2{ref.Type, ref.Name}, def)
	}
	return base.U
}

// factValue – fact_value: Значение поля фактуры до её формы: привязка (fix); у новой записи – значение заполнения
// реквизита из метаданных (FillValue), иначе по умолчанию фактуры (rec_default: обязательная ссылка – первый
// предопределённый элемент, перечисление – первое значение, строка, число, дата пусты).
func (e *Engine) factValue(ref *base.Ref, info *Dict, n string, a *meta.Attr, proper string, k int) base.Value {
	key := py.Lower(n)
	fix, _ := dictGet(info, "fix").(*Dict)
	if x, ok := fix.Get(key); ok {
		if x != base.Blank {
			return x
		}
		if len(a.Types) == 1 {
			return base.EmptyValue(a.Types)
		}
		return nil
	}
	if a.Fill != nil {
		if fill := e.FillValue(a); fill != base.U {
			return fill
		}
	}
	hints, _ := e.QHints.Get(Key2{ref.Type, key})
	if len(hints) == 0 {
		hints = a.Types
	}
	syn := a.Synonym
	if syn == "" {
		syn = n
	}
	return e.RecDefault(hints, k, proper+"."+key, syn, OptBool{V: a.Required, Ok: true})
}

// recForm – rec_form: Пример мастера: фактура – запись, созданная и записанная в своей форме объекта. Основная форма
// объекта открывается для новой записи с её значениями (привязка, заданное мастером, значения заполнения, по умолчанию
// фактуры), аналитик выбирает то, что форма предлагает, и записывает её из формы (Engine.write_record). Раз на запись,
// работа – не в бюджет вызывающего. → {реквизит в нижнем регистре: значение} – то, что решили форма и запись; поля
// привязки форма не меняет. Тип поля составного типа фактура берёт из ВЫРАЗИТЬ запросов (q_hints): появился новый –
// форма открывается заново. sample["record_form"] – func(вид, имя string, значения *Dict) *Dict ({"values", "written",
// "fail"}; nil – {}).
func (e *Engine) recForm(rec Key2) *Dict {
	info, _ := e.RecInfo.Get(rec)
	if info == nil || dictGet(info, "fix") == nil {
		return NewDict()
	}
	type hint struct {
		f     string
		types []string
	}
	var hs []hint
	for k, v := range e.QHints.All() {
		if k[0] == rec[0] {
			hs = append(hs, hint{k[1], v})
		}
	}
	slices.SortFunc(hs, func(a, b hint) int { return strings.Compare(a.f, b.f) })
	var sig strings.Builder
	for _, h := range hs {
		sig.WriteString(h.f + "\x00" + strings.Join(h.types, "\x01") + "\x02")
	}
	if f, ok := dictGet(info, "form").(*smpRecForm); ok && f.sig == sig.String() {
		return f.got
	}
	got := NewDict()
	info.Set("form", &smpRecForm{sig.String(), got})
	fn, _ := dictGet(e.Sample, "record_form").(func(kind, name string, values *Dict) *Dict)
	pref, low, _ := strings.Cut(rec[0], ".")
	kind := base.Get(base.RefKind, pref, "")
	var m *meta.Meta
	if kind != "" {
		m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
	}
	if fn == nil || m == nil {
		return got
	}
	ref, values := &base.Ref{Kind: "sample", Type: rec[0], Name: rec[1]}, NewDict()
	path := metaRtStr(dictGet(info, "path"))
	for n, a := range m.Attrs.All() {
		if len(a.Types) == 1 && a.Types[0] == "v8:ValueStorage" {
			continue
		}
		src := base.SrcKey(kind, m.Name, "", n, nil)
		own := py.Lower(src) + "#" + path
		hit := ""
		if e.SrcAnswers.Has(own) {
			hit = own
		} else if e.SrcAnswers.Has(py.Lower(src)) {
			hit = py.Lower(src)
		}
		var v base.Value
		if hit != "" {
			x, _ := e.SrcAnswers.Get(hit)
			v = e.AnswerValue(x, a.Types, src)
		} else {
			v = e.factValue(ref, info, n, a, m.Name, recAs[int](dictGet(info, "k")))
		}
		switch v.(type) {
		case *base.Coll, *base.Sp:
			continue
		}
		if v != base.U {
			values.Set(py.Lower(n), v)
		}
	}
	rt := e.Rt()
	fix, _ := dictGet(info, "fix").(*Dict)
	keys := slices.Clone(fix.Keys())
	slices.Sort(keys)
	fixT := make(base.Tuple, len(keys))
	for i, k := range keys {
		fixT[i] = k
	}
	arg := values.Copy()
	arg.Set("\x00fix", fixT)
	tok, opt, w0 := rt.Tok, rt.Optimistic, e.Work()
	var res *Dict
	func() {
		defer func() {
			rt.Tok, rt.Optimistic = tok, opt
			e.Steps -= max(0, e.Work()-w0)
		}()
		if err := base.CatchAny(func() { res = fn(kind, m.Name, arg) }); err != nil {
			// форма не открылась: значения – до формы
			e.Note("форма записи " + m.Name + " не открыта: " + err.PyType() + ": " + err.Error())
			res = nil
		}
	}()
	after, _ := dictGet(res, "values").(*Dict)
	stores := map[string]bool{}
	for n, a := range m.Attrs.All() {
		if len(a.Types) == 1 && a.Types[0] == "v8:ValueStorage" {
			stores[py.Lower(n)] = true
		}
	}
	written := truthy(dictGet(res, "written"))
	for k, v := range after.All() {
		if fix.Has(k) {
			continue
		}
		x, had := values.Get(k)
		if had && rt.Eq1C(x, v) == false ||
			written && (stores[k] || k == "наименование" && rt.Filled(v, nil) == true) {
			got.Set(k, v)
		}
	}
	if f := dictGet(res, "fail"); truthy(f) {
		e.Note("запись " + source.Humanize(m.Name) + " в своей форме не записана: " + metaRtStr(f))
	}
	if got.Len() > 0 {
		keys := slices.Clone(got.Keys())
		slices.Sort(keys)
		var parts []string
		for _, k := range keys {
			v, _ := got.Get(k)
			if _, ok := v.(*base.Coll); !ok {
				parts = append(parts, k+" = "+e.ValueText(v, nil))
			}
		}
		e.Note("запись " + source.Humanize(m.Name) + " в своей форме: " + strings.Join(parts, ", "))
	}
	return got
}

// SampleParam – sample_param: Параметр открытия из данных сценария (JSON): «ref:Тип.Имя» – примерная ссылка №1 (как у
// записанного объекта, который печатают), объект – структура, массив – массив, остальное – как обычно (_loose).
// v – данные сценария (JSON).
func (e *Engine) SampleParam(v any) base.Value {
	rt := e.Rt()
	switch x := v.(type) {
	case *Dict:
		d := base.NewProps()
		for k, y := range x.All() {
			d.Set(py.Lower(k), base.E(k, e.SampleParam(y)))
		}
		return rt.NewColl("struct", d, 0, false)
	case []any:
		items := make([]base.Value, len(x))
		for i, y := range x {
			items[i] = e.SampleParam(y)
		}
		return rt.NewColl("array", &base.List{V: items}, 0, false)
	case string:
		if !strings.HasPrefix(py.Lower(x), "ref:") {
			break
		}
		parts := strings.Split(py.Strip(py.Slice(x, 4, py.Len(x))), ".")
		t := base.Get(base.KindByName, py.Lower(parts[0]), "")
		if base.KindRef.Has(t) && len(parts) >= 2 {
			refType := base.Get(base.KindRef, t, "") + "." + py.Lower(parts[1])
			records := true
			if r, ok := e.Sample.Get("records"); ok {
				records = truthy(r)
			}
			if truthy(e.Sample) && records {
				k := 1
				if len(parts) > 2 && py.IsDigitStr(parts[2]) {
					k = smpInt(parts[2])
				}
				r := e.SampleValue([]string{"cfg:" + t + "Ref." + parts[1]}, k, parts[1], parts[1])
				if ref, ok := r.(*base.Ref); ok {
					if e.Scenario == nil {
						e.Scenario = NewSet[Key2]()
					}
					e.Scenario.Add(Key2{ref.Type, ref.Name})
				}
				return r
			}
			return &base.Ref{Kind: "filled", Type: refType}
		}
		return base.U
	}
	return base.Loose(v)
}
