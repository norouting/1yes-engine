// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/records.py
package rt

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// recordsState – поля раздела records, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type recordsState struct{}

// Словари примера мастера (общие с queries, sample, start): запись набора – rec_info[(тип, имя)] *Dict ("path"
// string, "k" int, "owner" nil | *base.Ref, "parent" *base.Ref, "data" *Dict, "obj" string, "rs" *Dict, "dem" *Dict,
// "dem_ts" *Dict (ТЧ → []any из *Dict), флаги – bool); набор – *Dict ("order" []*base.Ref, "kids"
// *py.Dict[string, []*base.Ref], "used" *py.Dict[string, int], "obj", "kind", "name", "suffix", "ref_type" – string,
// "owner" nil | *base.Ref, "demand", "read_all" – bool).

// recAs – x как T (другой тип или nil – нулевое значение).
func recAs[T any](x any) T {
	v, _ := x.(T)
	return v
}

// recOrder – rs["order"].
func recOrder(rs *Dict) []*base.Ref { return recAs[[]*base.Ref](dictGet(rs, "order")) }

// recKids – rs["kids"].
func recKids(rs *Dict) *py.Dict[string, []*base.Ref] {
	return recAs[*py.Dict[string, []*base.Ref]](dictGet(rs, "kids"))
}

// recKeyError – KeyError Python по ключу-кортежу (тип, имя).
func recKeyError(k Key2) {
	py.Throw("KeyError", "("+py.ReprStr(k[0])+", "+py.ReprStr(k[1])+")")
}

// recInfoOf – self.rec_info[(r.type, r.name)]: нет записи – KeyError.
func (e *Engine) recInfoOf(r *base.Ref) *Dict {
	k := Key2{r.Type, r.Name}
	info, ok := e.RecInfo.Get(k)
	if !ok {
		recKeyError(k)
	}
	return info
}

// recInfoGet – self.rec_info.get((r.type, r.name)) (nil – None).
func (e *Engine) recInfoGet(r *base.Ref) *Dict {
	if r == nil {
		return nil
	}
	info, _ := e.RecInfo.Get(Key2{r.Type, r.Name})
	return info
}

// recIn – x in xs (сравнение Python: тождество, затем ==).
func recIn(xs []*base.Ref, x *base.Ref) bool {
	for _, y := range xs {
		if base.Eq(y, x) {
			return true
		}
	}
	return false
}

// recWithout – [y for y in xs if y not in drop].
func recWithout(xs []*base.Ref, drop []*base.Ref) []*base.Ref {
	out := []*base.Ref{}
	for _, y := range xs {
		if !recIn(drop, y) {
			out = append(out, y)
		}
	}
	return out
}

// recEntryV – (d.get(key) or ("", None, False))[1].
func recEntryV(d *base.Props, key string) base.Value {
	e, _ := d.Get(key)
	return e.V
}

// recItem – info[key] записи или набора: нет ключа – KeyError (запись, которую завёл пользователь, и фактура
// перебора – без "rs").
func recItem(d *Dict, key string) any {
	v, ok := d.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return v
}

// recHidden – d[key][1]: нет ключа – KeyError.
func recHidden(d *base.Props, key string) base.Value {
	e, ok := d.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return e.V
}

// recSet – d["\x00set"][1]: (вид, имя объекта, тип ссылки).
func recSet(d *base.Props) (kind, proper, refType string) {
	t := recHidden(d, "\x00set").(base.Tuple)
	return recAs[string](t[0]), recAs[string](t[1]), recAs[string](t[2])
}

// recMetaFlags – meta.get("code", True), meta.get("description", True), meta.get("code_type"), meta.get("hierarchical")
// у метаданных или {} (нет метаданных).
func recMetaFlags(m *meta.Meta) (code, descr bool, codeType string, hier bool) {
	if m == nil {
		return true, true, "", false
	}
	return m.Code, m.Description, m.CodeType, m.Hierarchical
}

// recMetaName – meta.get("name") or def.
func recMetaName(m *meta.Meta, def string) string {
	if m == nil || m.Name == meta.NoName || m.Name == "" {
		return def
	}
	return m.Name
}

// recTS – (n, x) табличной части meta с именем name (без регистра); ok = false – нет.
func recTS(m *meta.Meta, name string) (string, *meta.TS, bool) {
	if m == nil {
		return "", nil, false
	}
	low := py.Lower(name)
	for n, x := range m.TS.All() {
		if py.Lower(n) == low {
			return n, x, true
		}
	}
	return "", nil, false
}

// recCols – tm.get("cols") or {}.
func recCols(tm *meta.TS) *py.Dict[string, *meta.Attr] {
	if tm == nil || tm.Cols == nil {
		return py.NewDict[string, *meta.Attr]()
	}
	return tm.Cols
}

// recTup – элемент кортежа строкой (None – "").
func recTup(t base.Tuple, i int) string {
	if i >= len(t) {
		return ""
	}
	return recAs[string](t[i])
}

// recTypesTuple – tuple(types) if types else None.
func recTypesTuple(types []string) base.Value {
	if len(types) == 0 {
		return nil
	}
	out := make(base.Tuple, len(types))
	for i, t := range types {
		out[i] = t
	}
	return out
}

// recTypes – list(types) колонки результата запроса (кортеж строк | None).
func recTypes(x base.Value) []string {
	t, _ := x.(base.Tuple)
	var out []string
	for _, s := range t {
		out = append(out, recAs[string](s))
	}
	return out
}

// recSetStruct – _SET_STRUCT: поля объекта записи набора, которые лежат в самом наборе (не в данных записи).
var recSetStruct = map[string]bool{"ссылка": true, "родитель": true, "владелец": true, "предопределенный": true,
	"имяпредопределенныхданных": true, "дополнительныесвойства": true, "обменданными": true}

// ---------- объекты записей наборов примера: код их получает, создаёт, записывает и удаляет ----------

// SetObject – set_object: Объект записи справочника в примере мастера, как у платформы: Ссылка.ПолучитьОбъект() у
// записи набора примера (ref – её данные: реквизиты и стандартные – как их читает любой код, служебно; табличные части
// – её строки) или Справочники.Имя.СоздатьЭлемент() / СоздатьГруппу() (ref – None: новый, ...
// ref nil – None (СоздатьЭлемент, СоздатьГруппу).
func (e *Engine) SetObject(refType string, ref *base.Ref, st *base.State, folder bool) *base.Coll {
	rt := e.Rt()
	pref, low, _ := strings.Cut(refType, ".")
	kind := base.Get(base.RefKind, pref, "")
	proper := low
	var m *meta.Meta
	if kind != "" {
		proper = e.MetaProper(kind, low, low)
		m = e.metaRtOf(kind, proper)
	}
	var info *Dict
	if ref != nil {
		info = e.AlwaysInfo(ref)
	}
	if kind == "" {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
	}
	var sref base.Value = ref
	if ref == nil {
		sref = &base.Ref{Kind: "empty", Type: refType}
	}
	d := base.NewProps()
	d.Set("\x00set", base.H(base.Tuple{kind, proper, refType}))
	d.Set("\x00new", base.H(ref == nil))
	d.Set("\x00type", base.H(py.Lower(base.Get(base.RuKinds, kind, kind))+"объект."+py.Lower(proper)))
	d.Set("ссылка", base.Entry{Name: "Ссылка", V: sref, Implicit: true})
	d.Set("предопределенный", base.Entry{Name: "Предопределенный", V: false, Implicit: true})
	d.Set("имяпредопределенныхданных", base.Entry{Name: "ИмяПредопределенныхДанных", V: "", Implicit: true})
	d.Set("дополнительныесвойства", base.Entry{Name: "ДополнительныеСвойства", V: rt.Empty("struct"), Implicit: true})
	recips := rt.Pobj("recipients", []base.NV{{N: "АвтоЗаполнение", V: true}}, false)
	exch := rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: false}, {N: "Получатели", V: recips}}, false)
	d.Set("обменданными", base.Entry{Name: "ОбменДанными", V: exch, Implicit: true})
	var owners []string
	if m != nil {
		for _, o := range m.Owners {
			if strings.Contains(o, ".") {
				owners = append(owners, o)
			}
		}
	}
	code, descr, codeType, hier := recMetaFlags(m)
	type stdF struct {
		n     string
		on    bool
		empty func() base.Value
	}
	numType := ""
	if m != nil {
		numType = m.NumberType
	}
	std := []stdF{
		{"Номер", true, func() base.Value {
			if numType != "Number" {
				return ""
			}
			return int64(0)
		}},
		{"Дата", true, func() base.Value { return &base.Date{S: "00010101000000"} }},
		{"Проведен", true, func() base.Value { return false }},
		{"ПометкаУдаления", true, func() base.Value { return false }},
	}
	if kind != "Document" {
		std = []stdF{
			{"Код", code, func() base.Value {
				if codeType != "Number" {
					return ""
				}
				return int64(0)
			}},
			{"Наименование", descr, func() base.Value { return "" }},
			{"Родитель", hier, func() base.Value { return &base.Ref{Kind: "empty", Type: refType} }},
			{"Владелец", len(owners) > 0, func() base.Value {
				if len(owners) != 1 {
					return nil
				}
				okind, oname, _ := strings.Cut(owners[0], ".")
				x, ok := base.XmlRef.Get(okind + "Ref")
				if !ok {
					py.Throw("KeyError", py.ReprStr(okind+"Ref"))
				}
				return &base.Ref{Kind: "empty", Type: x + "." + py.Lower(oname)}
			}},
			{"ЭтоГруппа", hier, func() base.Value { return folder }},
			{"ПометкаУдаления", true, func() base.Value { return false }},
		}
	}
	func() {
		mark := e.QuietMark()
		defer e.QuietBack(mark)
		for _, s := range std {
			if !s.on {
				continue
			}
			var v base.Value
			if ref == nil {
				v = s.empty()
			} else {
				v = e.SampleAttr(ref, py.Lower(s.n), s.n)
			}
			d.Set(py.Lower(s.n), base.E(s.n, v))
		}
		if m != nil {
			for n, a := range m.Attrs.All() {
				var v base.Value
				if ref == nil {
					v = base.EmptyValue(a.Types)
				} else {
					v = e.SampleAttr(ref, py.Lower(n), n)
				}
				d.Set(py.Lower(n), base.E(n, v))
			}
		}
	}()
	if m != nil {
		for n, tm := range m.TS.All() {
			cols := recCols(tm)
			vcols := []base.Value{rt.VtCol("НомерСтроки", smpTd([]string{"xs:decimal"}), "")}
			for c, x := range cols.All() {
				vcols = append(vcols, rt.VtCol(c, smpTd(x.Types), ""))
			}
			vt := rt.Vt(vcols)
			vt.B.P().Set("\x00ts", base.H(n))
			rows := base.VtRows(vt, nil).B.L()
			var tsRows []*Dict
			if info != nil {
				tsRows = e.RecTsRows(info, n, cols)
			}
			for i, vals := range tsRows {
				r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt),
					"номерстроки", base.E("НомерСтроки", int64(i+1))), 0, false)
				for _, col := range cols.Keys() {
					r.B.P().Set(py.Lower(col), base.E(col, dictGet(vals, py.Lower(col))))
				}
				rows.Append(r)
			}
			d.Set(py.Lower(n), base.Entry{Name: n, V: vt, Implicit: true})
		}
	}
	return rt.NewColl("p:recobj", d, 0, false)
}

// SetobjMethod – setobj_method: Методы объекта записи набора примера (set_object).
func (e *Engine) SetobjMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	d := st.R(c).P()
	kind, proper, refType := recSet(d)
	switch key {
	case "записать", "write":
		// Записать(РежимЗаписиДокумента.Проведение / ОтменаПроведения) – как у 1С, документ проведён / не
		// проведён (setobj_write); проведение – ОбработкаПроведения с движениями в базу примера (setobj_post)
		var mode, pmode base.Value
		if len(v) > 0 {
			mode = v[0]
		}
		if len(v) > 1 {
			pmode = v[1]
		}
		if kind != "Document" {
			mode = nil
		}
		e.setobjWrite(c, st, mode, pmode)
		e.setobjMade(c, st, "записан")
		return nil
	case "заполнить", "fill":
		// как у платформы: ОбработкаЗаполнения модуля объекта (ДанныеЗаполнения, ТекстЗаполнения = "",
		// СтандартнаяОбработка = Истина); что стало в объекте – в created
		var x base.Value
		if len(v) > 0 {
			x = v[0]
		}
		e.setobjEvent(c, st, []string{"обработказаполнения", "fillingprocessing"}, []base.Value{x, "", true}, nil, nil)
		e.setobjMade(c, st, "заполнен")
		return nil
	case "удалить", "delete":
		r, _ := recHidden(d, "ссылка").(*base.Ref)
		e.setDelete(r)
		return nil
	case "этоновый", "isnew":
		return recHidden(d, "\x00new")
	case "установитьссылкунового", "setnewobjectref":
		if len(v) > 0 {
			if r, ok := v[0].(*base.Ref); ok && r.Type == refType {
				st.W(c).P().Set("\x00newref", base.H(r))
			}
		}
		return nil
	case "получитьссылкунового", "getnewobjectref":
		if x, ok := d.Get("\x00newref"); ok {
			return x.V
		}
		return &base.Ref{Kind: "empty", Type: refType}
	case "установитьпометкуудаления", "setdeletionmark":
		var x base.Value = base.U
		if len(v) > 0 {
			x = v[0]
		}
		st.W(c).P().Set("пометкаудаления", base.E("ПометкаУдаления", x))
		e.setobjWrite(c, st, nil, nil)
		return nil
	case "метаданные", "metadata":
		return &base.Sp{Kind: "meta", Name: kind + "." + proper}
	case "заблокировать", "lock", "прочитать", "read":
		return nil
	case "проверитьзаполнение", "checkfilling":
		return e.setobjCheck(c, st)
	}
	return base.U
}

// setobjCheck – setobj_check: ПроверитьЗаполнение() объекта набора примера, как у платформы:
// ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты) модуля объекта – в массиве то, что проверит платформа
// (fill_names), обработчик убирает из него проверенное сам; затем платформа проверяет оставшееся: пустое значение,
// табличная часть без строк, пустая колонка в строке – не заполнено. → Ложь – Отказ или не заполнено; неизвестно –
// Отказ неизвестен; иначе Истина (значение неизвестно – не «не заполнено»).
func (e *Engine) setobjCheck(c *base.Coll, st *base.State) base.Value {
	rt := e.Rt()
	kind, proper, _ := recSet(st.R(c).P())
	m := e.metaRtOf(kind, proper)
	var names []base.Value
	for _, n := range e.FillNames(m, nil) {
		names = append(names, n)
	}
	own := rt.Arr("array", names...)
	var left []base.Value
	got := false
	cancel := e.setobjEvent(c, st, []string{"обработкапроверкизаполнения", "fillcheckprocessing"},
		[]base.Value{false, own}, nil, func(work *base.State) {
			left = slices.Clone(work.R(own).L().V)
			got = true
		})
	e.Unfilled = "" // что не заполнено – в причину отказа (historyDoc)
	if cancel == true {
		e.Unfilled = "ОбработкаПроверкиЗаполнения – Отказ"
		return false
	}
	if cancel != false {
		return base.U
	}
	d := st.R(c).P()
	ts := map[string]bool{}
	if m != nil {
		for _, n := range m.TS.Keys() {
			ts[py.Lower(n)] = true
		}
	}
	if !got {
		left = st.R(own).L().V
	}
	for _, x := range left {
		n, ok := x.(string)
		if !ok {
			continue
		}
		head, col, _ := strings.Cut(n, ".")
		if ts[py.Lower(head)] {
			var tv base.Value = base.U
			if en, ok := d.Get(py.Lower(head)); ok {
				tv = en.V
			}
			rows, unsure := e.Iterate(tv, st)
			if col == "" && len(rows) == 0 && !unsure {
				e.Unfilled = "нет строк «" + n + "»"
				return false
			}
			if col != "" {
				for _, r := range rows {
					if rt.Filled(e.Member(r, py.Lower(col), col, st), st) == false {
						e.Unfilled = "не заполнено «" + n + "»"
						return false
					}
				}
			}
			continue
		}
		low := py.Lower(n)
		if en, ok := d.Get(base.Get(base.StdAlias, low, low)); ok && rt.Filled(en.V, st) == false {
			e.Unfilled = "не заполнено «" + n + "»"
			return false
		}
	}
	return true
}

// madeRows – MADE_ROWS: строк табличной части созданного объекта в created – не больше.
const madeRows = 20

// setobjMade – setobj_made: Объект, который создал код (СоздатьДокумент() в примере), – в created: тип, что с ним
// сделали последним (заполнен, записан), значения реквизитов шапки словами и строки табличных частей (ts: {Имя: {rows –
// число известных строк, partial – есть неизвестные, cols: {колонка: [значения словами первых madeRows строк]}}} –
// лента колонки 1Yes.Flow: значение по строкам); тот же объект – та же запись (обновляется).
func (e *Engine) setobjMade(c *base.Coll, st *base.State, step string) {
	d := st.R(c).P()
	kind, proper, _ := recSet(d)
	if kind != "Document" {
		return
	}
	vals, ts := NewDict(), NewDict()
	var tmeta *py.Dict[string, *meta.TS]
	if m := e.metaRtOf(kind, proper); m != nil {
		tmeta = m.TS
	}
	for k, en := range d.All() {
		if strings.HasPrefix(k, "\x00") || en.V == base.U {
			continue
		}
		if vc, isColl := en.V.(*base.Coll); isColl {
			tn, ok := tsProper(tmeta, k)
			if vc.Kind != "p:vt" || !ok {
				continue
			}
			rows, unsure := e.Iterate(vc, st)
			if len(rows) == 0 {
				continue
			}
			var names []string
			if tm, _ := tmeta.Get(tn); tm != nil && tm.Cols != nil {
				names = tm.Cols.Keys()
			}
			cols := NewDict()
			for _, n := range names {
				vs := []any{}
				for _, r := range rows[:min(len(rows), madeRows)] {
					vs = append(vs, e.ValueText(e.Member(r, py.Lower(n), n, st), nil))
				}
				cols.Set(n, vs)
			}
			t := NewDict("rows", len(rows))
			if unsure {
				t.Set("partial", true)
			}
			t.Set("cols", cols)
			ts.Set(tn, t)
			continue
		}
		vals.Set(en.Name, e.ValueText(en.V, nil))
	}
	if at, ok := d.Get("\x00made"); ok {
		if i := recAs[int](at.V); i < len(e.Created) {
			e.Created[i].Set("step", step)
			e.Created[i].Set("values", vals)
			if ts.Len() > 0 {
				e.Created[i].Set("ts", ts)
			}
			return
		}
	}
	st.W(c).P().Set("\x00made", base.H(len(e.Created)))
	made := NewDict("type", base.Get(base.RuKinds, kind, kind)+"."+proper, "step", step, "values", vals)
	if ts.Len() > 0 {
		made.Set("ts", ts)
	}
	e.Created = append(e.Created, made)
}

// setobjEvent – setobj_event: Обработчик модуля объекта набора (ПередЗаписью, ПриЗаписи, ОбработкаПроведения; Отказ –
// первый параметр) над объектом c: ЭтотОбъект и реквизиты в модуле – его данные (табличные части – те же коллекции
// пути), что поставил обработчик, – обратно в объект (коллекции – копиями, которые видит любой путь). extra –
// служебные свойства объекта на время обработчика (Движения проведения), after(путь) – что делает платформа сразу
// после обработчика на его пути (запись наборов движений). → Отказ (Истина / Ложь / неизвестно).
func (e *Engine) setobjEvent(c *base.Coll, st *base.State, keys []string, vals []base.Value, extra []base.NV,
	after func(work *base.State)) base.Value {
	d := st.R(c).P()
	kind, proper, _ := recSet(d)
	ctx := e.Module("object", kind, proper)
	key, found := "", false
	for _, k := range keys {
		if ctx != nil && ctx.Has(k, false) {
			key, found = k, true
			break
		}
	}
	if !found {
		return vals[0]
	}
	rt := e.Rt()
	work := st.Fork()
	work.SetFrames([]*base.Vars{rt.NewVars(nil)})
	work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
	obj := rt.NewVars(nil)
	for k, en := range d.All() {
		if !strings.HasPrefix(k, "\x00") {
			obj.Set(k, en.V)
		}
	}
	obj.Set("\x00type", recHidden(d, "\x00type"))
	obj.Set("\x00new", recHidden(d, "\x00new"))
	obj.Set("\x00set", recHidden(d, "\x00set")) // этот объект – объект набора (calls: методы ЭтотОбъект)
	for _, x := range extra {
		obj.Set(x.N, x.V)
	}
	work.Obj = obj
	fr := &base.Vars{}
	fr.Set("\x00отказ", vals[0])
	work.Push(fr)
	a := make([]bsl.Expr, len(vals))
	a[0] = &bsl.N{Key: "\x00отказ", Name: "\x00отказ"}
	e.Foreign(ctx, key, a, work, slices.Clone(vals), 0)
	cancel, ok := work.FrameAt(work.NFrames() - 1).Get("\x00отказ")
	if !ok {
		cancel = base.U
	}
	if after != nil && cancel != true {
		after(work)
	}
	saved := rt.Tok
	rt.Tok = rt.NextTok()
	func() {
		defer func() { rt.Tok = saved }()
		w := st.W(c).P()
		for k, x := range work.Obj.All() {
			cur, has := w.Get(k)
			if !has || strings.HasPrefix(k, "\x00") {
				continue
			}
			// коллекции – всегда копией из пути обработчика: он мог менять строки табличной части на месте
			if xc, isColl := x.(*base.Coll); isColl || !base.Is(x, cur.V) {
				nv := x
				if isColl {
					nv = e.Deep(xc, work, nil)
				}
				w.Set(k, base.Entry{Name: cur.Name, V: nv, Implicit: cur.Implicit})
			}
		}
	}()
	return cancel
}

// setobjWrite – setobj_write: Записать() объекта записи набора примера, как у платформы: при ОбменДанными.Загрузка –
// без обработчиков; иначе у проводимого документа – проверка заполнения (setobj_check: не прошла – исключение «не
// удалось провести»), ПередЗаписью модуля объекта (у документа – ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения):
// wmode – режим записи, по умолчанию «Запись», pmode – режим проведения, по умолчанию «Неоперативный»; Отказ –
// исключение, как у 1С: «не удалось записать»), запись в базу – у нового ссылка (своя или УстановитьСсылкуНового),
// данные – в набор примера (set_store: в транзакции записи ПриЗаписи и проведение читают записанное), ПриЗаписи(Отказ),
// у проводимого документа – проведение (setobj_post), затем запись – в набор примера ещё раз: следующие запросы и
// чтения кода видят записанное. wmode, pmode nil – None.
func (e *Engine) setobjWrite(c *base.Coll, st *base.State, wmode, pmode base.Value) {
	d := st.R(c).P()
	load := false
	if ex, ok := recHidden(d, "обменданными").(*base.Coll); ok {
		load = base.Prop(ex, "загрузка", false, st) == true
	}
	kind, proper, refType := recSet(d)
	before := []base.Value{false}
	var wm, post *base.SysVal
	if kind == "Document" {
		wm = &base.SysVal{Enum: "режимзаписидокумента", Name: "запись"}
		if x, ok := wmode.(*base.SysVal); ok && x.Enum == "режимзаписидокумента" {
			wm = x
		}
		if m := e.metaRtOf(kind, proper); wm.Name == "проведение" && m != nil && m.Posting {
			post = &base.SysVal{Enum: "режимпроведениядокумента", Name: "неоперативный"}
			if x, ok := pmode.(*base.SysVal); ok && x.Enum == "режимпроведениядокумента" {
				post = x
			}
		}
		var p base.Value = base.U
		if post != nil {
			p = post
		}
		before = []base.Value{false, wm, p}
	}
	if post != nil && !load && e.setobjCheck(c, st) == false {
		// проведение, как у платформы, сначала проверяет заполнение (ПроверитьЗаполнение): не прошло – исключение
		// «не удалось провести»; неизвестно – проводится, как раньше
		e.Note("документ не проведён: проверка заполнения не пройдена")
		why := e.Unfilled
		if why == "" {
			why = "не пройдена"
		}
		e.Refusal = "не проведён: проверка заполнения – " + why
		panic(&base.Raise{What: "записать"})
	}
	if !load && e.setobjEvent(c, st, []string{"передзаписью", "beforewrite"}, before, nil, nil) == true {
		e.Note("запись не записана: ПередЗаписью – Отказ")
		e.Refusal = "запись не записана: ПередЗаписью – Отказ"
		panic(&base.Raise{What: "записать"})
	}
	if kind == "Document" && (wm.Name == "проведение" || wm.Name == "отменапроведения") {
		// после ПередЗаписью (в нём – прежнее значение) платформа записывает документ проведённым / не проведённым
		st.W(c).P().Set("проведен", base.E("Проведен", wm.Name == "проведение"))
	}
	d = st.R(c).P()
	isNew := recHidden(d, "\x00new")
	ref := recHidden(d, "ссылка")
	if truthy(isNew) {
		var pre base.Value
		if x, ok := d.Get("\x00newref"); ok {
			pre = x.V
		}
		r := e.setNewRef(kind, proper, refType, d, pre)
		ref = r
		w := st.W(c).P()
		w.Set("ссылка", base.Entry{Name: "Ссылка", V: r, Implicit: true})
		w.Set("\x00new", base.H(false))
	}
	if post != nil {
		e.setStore(ref, st.R(c).P(), st) // проводимый: в транзакции записи проведение читает записанное
	}
	if !load && e.setobjEvent(c, st, []string{"призаписи", "onwrite"}, []base.Value{false}, nil, nil) == true {
		e.Note("запись не записана: ПриЗаписи – Отказ")
		e.Refusal = "запись не записана: ПриЗаписи – Отказ"
		panic(&base.Raise{What: "записать"})
	}
	if post != nil && !load {
		e.setobjPost(c, st, post)
	}
	e.setStore(ref, st.R(c).P(), st)
}

// setobjPost – setobj_post: Проведение объекта записи набора примера (Записать(РежимЗаписиДокумента.Проведение)), как
// у платформы: ОбработкаПроведения(Отказ, РежимПроведения) модуля объекта; Движения – наборы записей регистров
// документа (RegisterRecords; у документа, которого в базе ещё не было, – пустые; отбор – Регистратор = ссылка
// документа); после обработчика платформа записывает наборы, у которых Записывать = Истина и которые код не записал
// сам. Записанное – в базу примера (rt/sample_regs.py). Отказ – исключение, как у 1С («не удалось провести»).
func (e *Engine) setobjPost(c *base.Coll, st *base.State, pmode *base.SysVal) {
	d := st.R(c).P()
	kind, proper, _ := recSet(d)
	m := e.metaRtOf(kind, proper)
	movs := e.setMovColl(m, recHidden(d, "ссылка"), st)
	e.BasePosted = true // код провёл документ базы примера: записи регистров базы видны (base_live)
	finish := func(work *base.State) {
		for _, x := range e.MovSets(movs, work) {
			rs := x.(*base.Coll)
			b := work.R(rs).P()
			_, wrote := b.Get("\x00wrote")
			flag := base.Prop(rs, "записывать", base.U, work)
			if flag == true && !wrote {
				e.RecsetMethod(rs, "записать", []base.Value{}, work)
			} else if flag != false && !wrote {
				// запишет ли платформа набор – неизвестно
				e.BaseRegUnknown(recAs[Key2](recHidden(b, "\x00reg")), "Записывать набора движений неизвестно")
			}
		}
	}
	e.FullDepth++ // проведение 1С исполняет до конца: вложенным – остаток бюджета (foreign)
	var cancel base.Value
	func() {
		defer func() { e.FullDepth-- }()
		cancel = e.setobjEvent(c, st, []string{"обработкапроведения", "posting"}, []base.Value{false, pmode},
			[]base.NV{{N: "\x00movements", V: movs}}, finish)
	}()
	if cancel == true {
		e.Note("документ не проведён: ОбработкаПроведения – Отказ")
		e.Refusal = "документ не проведён: ОбработкаПроведения – Отказ"
		panic(&base.Raise{What: "записать"})
	}
}

// setMovColl – set_mov_coll: Движения объекта записи набора примера (setobj_post): наборы записей регистров документа
// по RegisterRecords – пустые, с отбором по регистратору (ссылка документа), Записывать – Ложь.
func (e *Engine) setMovColl(m *meta.Meta, ref base.Value, st *base.State) *base.Coll {
	rt := e.Rt()
	rt.Tok = st.Tok
	props := base.NewProps()
	if m != nil {
		for _, x := range m.RegisterRecords {
			k, n, _ := strings.Cut(x, ".")
			if !strings.HasSuffix(k, "Register") || n == "" {
				continue
			}
			proper := e.MetaProper(k, py.Lower(n), n)
			fixed := py.NewDict[string, base.NV]()
			fixed.Set("регистратор", base.NV{N: "Регистратор", V: ref})
			rs := rt.Pobj("recset", append([]base.NV{{N: "Записывать", V: false}}, e.RecsetProps(fixed)...), false)
			p := rs.B.P()
			p.Set("\x00reg", base.H(Key2{k, py.Lower(proper)}))
			p.Set("\x00rows", base.H(base.Tuple{}))
			p.Set("\x00mov", base.H(k+"."+proper))
			props.Set(py.Lower(proper), base.E(proper, rs))
		}
	}
	return rt.NewColl("p:regrecs", props, 0, false)
}

// setRsOf – set_rs_of: Набор примера, в который ляжет объект справочника (по владельцу записи; без владельца – набор
// объекта).
func (e *Engine) setRsOf(kind, proper string, d *base.Props) *Dict {
	var owner base.Value
	if own, ok := recEntryV(d, "владелец").(*base.Ref); ok && own.Kind == "sample" {
		owner = own
	}
	return e.RecSet(kind, proper, owner)
}

// setNewRef – set_new_ref: Ссылка новой записи набора: место под записью-родителем набора (иначе верхний уровень) –
// путь, как у записей по требованию; запись по умолчанию в наборе по требованию уступает место (rec_demand). pre –
// ссылка, которую поставил код (УстановитьСсылкуНового), если это не запись набора.
func (e *Engine) setNewRef(kind, proper, refType string, d *base.Props, pre base.Value) *base.Ref {
	rs := e.setRsOf(kind, proper, d)
	kidsD := recKids(rs)
	if truthy(dictGet(rs, "demand")) {
		var dflt []*base.Ref
		for _, x := range recOrder(rs) {
			if truthy(dictGet(e.recInfoOf(x), "default")) {
				dflt = append(dflt, x)
			}
		}
		if len(dflt) > 0 {
			rs.Set("order", recWithout(recOrder(rs), dflt))
			for _, k := range kidsD.Keys() {
				lst, _ := kidsD.Get(k)
				kidsD.Set(k, recWithout(lst, dflt))
			}
		}
	}
	par := recEntryV(d, "родитель")
	var pinfo *Dict
	if p, ok := par.(*base.Ref); ok && p.Kind == "sample" {
		pinfo = e.recInfoGet(p)
	}
	if pinfo != nil && recAs[*Dict](dictGet(pinfo, "rs")) != rs {
		pinfo = nil
	}
	ppath := ""
	if pinfo != nil {
		ppath = recAs[string](dictGet(pinfo, "path"))
	}
	kids, ok := kidsD.Get(ppath)
	if !ok {
		kids = []*base.Ref{}
		kidsD.Set(ppath, kids)
	}
	used, _ := dictGet(rs, "used").(*py.Dict[string, int])
	if _, ok := rs.Get("used"); !ok {
		used = py.NewDict[string, int]()
		rs.Set("used", used)
	}
	u, _ := used.Get(ppath)
	n := max(len(kids), u) + 1
	used.Set(ppath, n)
	p := strconv.Itoa(n)
	if ppath != "" {
		p = ppath + "." + p
	}
	pres := ""
	if name, ok := recEntryV(d, "наименование").(string); ok && py.Strip(name) != "" {
		pres = name
	} else {
		pres = source.Humanize(recAs[string](dictGet(rs, "name"))) + " " + p
	}
	name := p + recAs[string](dictGet(rs, "suffix"))
	if pr, ok := pre.(*base.Ref); ok && pr.Kind == "sample" && !e.RecInfo.Has(Key2{pr.Type, pr.Name}) {
		name = pr.Name
	}
	r := &base.Ref{Kind: "sample", Type: refType, Name: name, Pres: pres}
	rs.Set("order", append(slices.Clip(recOrder(rs)), r))
	kidsD.Set(ppath, append(slices.Clip(kids), r))
	kidsD.Set(p, []*base.Ref{})
	var parent base.Value = &base.Ref{Kind: "empty", Type: refType}
	if pinfo != nil {
		parent = par
	}
	e.RecInfo.Set(Key2{r.Type, r.Name}, NewDict("path", p, "k", len(recOrder(rs)), "owner", dictGet(rs, "owner"),
		"parent", parent, "data", NewDict(), "obj", dictGet(rs, "obj"), "dem", NewDict(), "rs", rs, "obj_written", true))
	return r
}

// setStore – set_store: Записанный объект набора – в базу примера: поля записи – реквизиты и стандартные (кроме
// ссылки, родителя и владельца – они в самом наборе), строки табличных частей – значения исполнителя; у записи,
// которую задал мастер, записанное заменяет заданное (ответы и прочитанное по ней забываются); представление –
// наименование.
func (e *Engine) setStore(refV base.Value, d *base.Props, st *base.State) {
	ref, _ := refV.(*base.Ref)
	info := e.recInfoGet(ref)
	if info == nil {
		return
	}
	kind, proper, _ := recSet(d)
	m := e.metaRtOf(kind, proper)
	attrs := map[string]*meta.Attr{}
	if m != nil {
		for n, a := range m.Attrs.All() {
			attrs[py.Lower(n)] = a
		}
	}
	dem := NewDict()
	for k, en := range d.All() {
		if c, ok := en.V.(*base.Coll); strings.HasPrefix(k, "\x00") || recSetStruct[k] || en.V == base.U ||
			ok && c.Kind == "p:vt" {
			continue // неизвестное не записано; табличные части – строками ниже
		}
		var types []string
		if a := attrs[k]; a != nil {
			types = a.Types
		}
		if len(types) == 1 && types[0] == "v8:ValueStorage" {
			continue // хранилище 1С считает при записи из данных записи (rec_written) – и при перевороте
		}
		if en.V == nil && len(types) == 1 {
			dem.Set(k, base.EmptyValue(types)) // Неопределено при записи платформа приводит к типу реквизита
			continue
		}
		dem.Set(k, en.V)
	}
	ts := NewDict()
	if m != nil {
		for n, tm := range m.TS.All() {
			vt, ok := recEntryV(d, py.Lower(n)).(*base.Coll)
			if !ok || vt.Kind != "p:vt" {
				continue
			}
			sure, _ := e.Iterate(vt, st)
			var cols []string
			for _, c := range recCols(tm).Keys() {
				cols = append(cols, py.Lower(c))
			}
			rows := []any{}
			for _, r := range sure {
				row := NewDict()
				for _, col := range cols {
					row.Set(col, e.Member(r, col, col, st))
				}
				rows = append(rows, row)
			}
			ts.Set(py.Lower(n), rows)
		}
	}
	info.Set("dem", dem)
	info.Set("dem_ts", ts)
	info.Set("obj_written", true)
	info.Delete("default")
	rs := recAs[*Dict](dictGet(info, "rs")) // у фактуры (запись по привязке, q_fact) и у минимальной записи набора нет
	path := recAs[string](dictGet(info, "path"))
	pref := py.Lower(recAs[string](recItem(info, "obj"))) + "."
	for _, k := range slices.Clone(e.SrcAnswers.Keys()) {
		if strings.HasPrefix(k, pref) && strings.HasSuffix(k, "#"+path) {
			e.SrcAnswers.Delete(k)
		}
	}
	rk := Key2{ref.Type, ref.Name}
	for _, k := range slices.Clone(e.SrcVals.Keys()) {
		if k.Rec == any(rk) {
			e.SrcVals.Delete(k)
		}
	}
	info.Delete("written")
	if name, ok := dictGet(dem, "наименование").(string); ok && py.Strip(name) != "" && !base.Eq(name, ref.Pres) {
		nr := &base.Ref{Kind: "sample", Type: ref.Type, Name: ref.Name, Pres: name}
		swap := func(xs []*base.Ref) []*base.Ref {
			out := make([]*base.Ref, len(xs))
			for i, x := range xs {
				if base.Eq(x, ref) {
					out[i] = nr
				} else {
					out[i] = x
				}
			}
			return out
		}
		if rs != nil {
			rs.Set("order", swap(recOrder(rs)))
			kids := recKids(rs)
			for _, k := range kids.Keys() {
				lst, _ := kids.Get(k)
				kids.Set(k, swap(lst))
			}
		}
		e.RecPres.Set(rk, name)
	}
}

// setDelete – set_delete: Удалить() объекта записи набора: запись и подчинённые уходят из набора примера.
func (e *Engine) setDelete(ref *base.Ref) {
	info := e.recInfoGet(ref)
	if info == nil || truthy(dictGet(info, "deleted")) {
		return
	}
	rs := recAs[*Dict](recItem(info, "rs"))
	var drop func(r *base.Ref)
	drop = func(r *base.Ref) {
		i := e.recInfoGet(r)
		if i == nil {
			return
		}
		kids := recKids(rs)
		sub, _ := kids.Get(recAs[string](dictGet(i, "path")))
		for _, x := range slices.Clone(sub) {
			drop(x)
		}
		i.Set("deleted", true)
		rs.Set("order", recWithout(recOrder(rs), []*base.Ref{r}))
		for _, k := range kids.Keys() {
			lst, _ := kids.Get(k)
			kids.Set(k, recWithout(lst, []*base.Ref{r}))
		}
	}
	drop(ref)
}

// setReorder – set_reorder: Порядок записей набора после записи формы – по коду (код – порядок, который ставит код
// записи), у кого он числом; остальные – как были.
func (e *Engine) setReorder(rs *Dict) {
	code := func(r *base.Ref) base.Value {
		dem, _ := dictGet(e.recInfoOf(r), "dem").(*Dict)
		x := dictGet(dem, "код")
		if _, isBool := x.(bool); base.Num(x) && !isBool {
			return x
		}
		return nil
	}
	kids := recKids(rs)
	for _, k := range kids.Keys() {
		lst, _ := kids.Get(k)
		all := len(lst) > 0
		for _, r := range lst {
			if code(r) == nil {
				all = false
				break
			}
		}
		if all {
			s := slices.Clone(lst)
			slices.SortStableFunc(s, func(a, b *base.Ref) int {
				ca, cb := code(a), code(b)
				if base.Lt(ca, cb) {
					return -1
				}
				if base.Lt(cb, ca) {
					return 1
				}
				return 0
			})
			kids.Set(k, s)
		}
	}
	order := []*base.Ref{}
	var walk func(path string)
	walk = func(path string) {
		lst, _ := kids.Get(path)
		for _, r := range lst {
			order = append(order, r)
			walk(recAs[string](dictGet(e.recInfoOf(r), "path")))
		}
	}
	walk("")
	rest := []*base.Ref{}
	for _, r := range recOrder(rs) {
		if !recIn(order, r) {
			rest = append(rest, r)
		}
	}
	rs.Set("order", append(order, rest...))
}

// setAnswer – set_answer: Набор примера в формате ответа records: по порядку записей набора: у записи, которую записал
// код, – поля и строки табличных частей, как она записана (хранилище 1С считает при записи – в ответе его нет), у
// остальных – как были (record_answer).
func (e *Engine) setAnswer(rs *Dict) []any {
	kids := recKids(rs)
	var one func(r *base.Ref) *Dict
	one = func(r *base.Ref) *Dict {
		info := e.recInfoOf(r)
		mine := truthy(dictGet(info, "obj_written"))
		var dem, demTs *Dict
		if mine {
			dem = NewDict()
			src, _ := dictGet(info, "dem").(*Dict)
			for k, v := range src.All() {
				if _, isColl := v.(*base.Coll); !isColl && v != nil {
					dem.Set(k, v)
				}
			}
			demTs = NewDict()
			srcTs, _ := dictGet(info, "dem_ts").(*Dict)
			for k, rows := range srcTs.All() {
				if truthy(rows) {
					demTs.Set(k, rows)
				}
			}
		}
		rec := e.RecordAnswer(r, rs, nil, dem, demTs)
		if mine {
			ts := NewDict()
			old, _ := dictGet(rec, "ts").(*Dict)
			for k, v := range old.All() {
				if truthy(v) {
					ts.Set(k, v)
				}
			}
			rec.Set("ts", ts)
			if ts.Len() == 0 {
				rec.Delete("ts")
			}
		}
		sub, _ := kids.Get(recAs[string](dictGet(info, "path")))
		out := []any{}
		for _, x := range sub {
			out = append(out, one(x))
		}
		res := rec.Copy()
		if len(out) > 0 {
			res.Set("kids", out)
		}
		return res
	}
	top, _ := kids.Get("")
	out := []any{}
	for _, r := range top {
		out = append(out, one(r))
	}
	return out
}

// FormWrite – form_write: Аналитик нажимает «Записать» формы (пример мастера): запись в порядке платформы целиком
// (write_object с ПриЗаписи, ПриЗаписиНаСервере, ПослеЗаписиНаСервере, ПослеЗаписи) – что код формы при этом записал
// (объекты наборов), лежит в базе примера.
func (e *Engine) FormWrite(st *base.State) *base.State {
	budgets, w0 := e.Budgets, e.Work()
	nb := make([]int, len(budgets))
	for i, b := range budgets {
		nb[i] = b * base.BaseBudgetX
	}
	e.Budgets = nb
	func() {
		defer func() {
			e.Budgets = budgets
			e.Steps -= max(0, e.Work()-w0)
		}()
		st = e.WriteObject(st, true, nil, "")
	}()
	for _, rs := range e.RecSets.Values() {
		for _, r := range recOrder(rs) {
			if truthy(dictGet(e.recInfoOf(r), "obj_written")) {
				e.setReorder(rs)
				break
			}
		}
	}
	return st
}

// EditorRs – editor_rs: Набор, который правит форма владельца (план editor/session: «Вид.Объект»), – записи владельца
// формы.
// nil – None.
func (e *Engine) EditorRs(plan *Dict) *Dict {
	set, ok := plan.Get("set")
	if !ok {
		py.Throw("KeyError", py.ReprStr("set"))
	}
	kind, name, _ := strings.Cut(recAs[string](set), ".")
	t, ok := base.KindByName.Get(py.Lower(kind))
	if !ok {
		return nil
	}
	owner, _ := dictGet(e.Sample, "owner").(*Dict)
	return e.RecSet(t, e.MetaProper(t, py.Lower(name), name), dictGet(owner, "ссылка"))
}

// SessionWrite – session_write: Аналитик записывает открытую форму владельца («Записать», form_write): набор – объекты,
// которые записал её код, в формате ответа records:. → {"records": [...] | None – не записана, "fail": почему}.
func (e *Engine) SessionWrite(st *base.State, parts *base.EditorParts) *Dict {
	e.FormWrite(st)
	plan, ok := e.Sample.Get("session")
	if !ok {
		py.Throw("KeyError", py.ReprStr("session"))
	}
	rs := e.EditorRs(recAs[*Dict](plan))
	if !truthy(dictGet(e.WriteState, "written")) || rs == nil {
		fail := dictGet(e.WriteState, "fail")
		if !truthy(fail) {
			fail = "форма не записана"
		}
		return NewDict("records", nil, "fail", fail)
	}
	return NewDict("records", e.setAnswer(rs), "fail", "")
}

// WrittenCapture – written_capture: Записи, которые записал код формы владельца (form_write) и которых в наборе не было
// (before – имена ссылок до записи), – в формате снимка записей по требованию (editor_capture): поля и строки табличных
// частей, как они записаны, представление – наименование; почему – форма владельца и что это за ...
func (e *Engine) WrittenCapture(rs *Dict, before *Set[string]) []any {
	form := base.Get(base.RuKinds, e.Meta.Kind, e.Meta.Kind) + "." + metaRtName(e.Meta)
	kids := recKids(rs)
	var snap func(r *base.Ref, under *base.Ref) *Dict
	snap = func(r *base.Ref, under *base.Ref) *Dict {
		info := e.recInfoOf(r)
		dem := NewDict()
		src, _ := dictGet(info, "dem").(*Dict)
		for k, v := range src.All() {
			if v != nil {
				dem.Set(k, v)
			}
		}
		demTs := NewDict()
		srcTs, _ := dictGet(info, "dem_ts").(*Dict)
		for k, rows := range srcTs.All() {
			if truthy(rows) {
				demTs.Set(k, rows)
			}
		}
		sub, _ := kids.Get(recAs[string](dictGet(info, "path")))
		ks := []any{}
		for _, x := range sub {
			ks = append(ks, snap(x, nil))
		}
		u := ""
		if under != nil {
			if s, ok := under.Pres.(string); ok {
				u = s
			}
		}
		out := NewDict("dem", dem, "pres", r.Pres,
			"why", []any{NewDict("code", form, "need", e.DemandNeed(dem, r.Pres), "under", u)})
		if demTs.Len() > 0 {
			out.Set("dem_ts", demTs)
		}
		if len(ks) > 0 {
			out.Set("kids", ks)
		}
		return out
	}
	out := []any{}
	var walk func(path string, under *base.Ref)
	walk = func(path string, under *base.Ref) {
		lst, _ := kids.Get(path)
		for _, r := range lst {
			if before.Has(r.Name) {
				walk(recAs[string](dictGet(e.recInfoOf(r), "path")), r)
				continue
			}
			var parent any
			if under != nil {
				parent = under.Name
			}
			out = append(out, NewDict("parent", parent, "rec", snap(r, under)))
		}
	}
	walk("", nil)
	return out
}

// ---------- запросы примера: записи наборов, табличные части, регистры ----------

// recPair – (запись, родитель) записи запроса к набору примера (q_idents).
type recPair struct {
	r   *base.Ref
	par base.Value
}

// recAttr – attr(expr) у q_idents: поле записи из выражения отбора (стандартное – по-русски); "" – None.
func recAttr(expr, alias string) string {
	bits := strings.Split(py.Lower(expr), ".")
	if len(bits) == 1 || len(bits) == 2 && bits[0] == alias {
		last := bits[len(bits)-1]
		return base.Get(base.StdAlias, last, last)
	}
	return ""
}

// recParam – params.get(name.lower(), def).
func recParam(params *py.Dict[string, base.Value], name string, def base.Value) base.Value {
	if v, ok := params.Get(py.Lower(name)); ok {
		return v
	}
	return def
}

// recEqTrue – eq(a, b) is True (равенство 1С).
func (e *Engine) recEqTrue(a, b base.Value) bool { return e.Rt().Eq1C(a, b) == true }

// recEqAny – any(eq(x, v) is True for v in xs).
func (e *Engine) recEqAny(x base.Value, xs []base.Value) bool {
	for _, v := range xs {
		if e.recEqTrue(x, v) {
			return true
		}
	}
	return false
}

// recShape – stmt["shape"] or {"items": [], "eq": [], "in": [], "totals": [], "src": None}.
func recShape(s DcsShape) DcsShape {
	if s == nil {
		return &dcs.Shape{}
	}
	return s
}

// recEqIn – shape["eq"] + shape["in"].
func recEqIn(shape DcsShape) [][2]string {
	return append(slices.Clip(shape.Eq), shape.In...)
}

// recIdx0 – vals[0]: пустой список – IndexError Python.
func recIdx0(vals []base.Value) base.Value {
	if len(vals) == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	return vals[0]
}

// qIdents – q_idents: Пример мастера: записи запроса к таблице ссылочного объекта (не табличной части и не
// перечисления) – сами объекты с идентичностью (rec_set): отбор ГДЕ «Родитель = / В (&П)» – подчинённые записи каждого
// родителя (пустая ссылка – верхний уровень), «Родитель / Ссылка В ИЕРАРХИИ (&П)» – подчинённые на всех уровнях (со
// ссылкой – и сама), «Владелец = &П» – записи владельца, без отборов – записи набора без владельца; отборы по другим
// реквизитам (=, <>, В, НЕ В – параметр или литерал) – по значению реквизита записи, как его читает любой код (одна
// запись – одно значение); не решить – запись остаётся. → [(ссылка, родитель)] | None (ok = false) – без
// идентичности: отбор по Ссылка (это сами ссылки параметра), родитель не из набора, не таблица объекта.
func (e *Engine) qIdents(shape DcsShape, params *py.Dict[string, base.Value], st *base.State) ([]recPair, bool) {
	main := shape.Src
	if !(len(main) > 0 && main[0] == "meta" && base.KindRef.Has(recTup(main, 1)) && recTup(main, 1) != "Enum" &&
		main[3] == nil) {
		return nil, false
	}
	mkind, mname := recTup(main, 1), recTup(main, 2)
	alias := py.Lower(shape.Alias)
	type test struct {
		a    string
		vals []base.Value
		neg  bool
	}
	type hierT struct {
		a    string
		vals []base.Value
	}
	conds := py.NewDict[string, []base.Value]()
	var tests []test
	var hier []hierT
	for _, x := range recEqIn(shape) {
		a := recAttr(x[0], alias)
		if a == "ссылка" || a == "родитель" || a == "владелец" {
			conds.Set(a, e.qValues(recParam(params, x[1], base.U), st))
		} else if a != "" {
			tests = append(tests, test{a, e.qValues(recParam(params, x[1], base.U), st), false})
		}
	}
	for _, lst := range [][][2]string{shape.Ne, shape.Nin} {
		for _, x := range lst {
			if a := recAttr(x[0], alias); a != "" {
				tests = append(tests, test{a, e.qValues(recParam(params, x[1], base.U), st), true})
			}
		}
	}
	for _, x := range shape.LitsIn {
		if a := recAttr(x.Expr, alias); a != "" {
			var vals []base.Value
			for _, l := range x.Lits {
				vals = append(vals, e.QLiteral(l))
			}
			tests = append(tests, test{a, vals, x.Not})
		}
	}
	for _, x := range shape.Inh {
		if a := recAttr(x[0], alias); a == "ссылка" || a == "родитель" {
			hier = append(hier, hierT{a, e.qValues(recParam(params, x[1], base.U), st)})
		}
	}
	if conds.Has("ссылка") {
		return nil, false
	}
	var owner base.Value
	if v, _ := conds.Get("владелец"); len(v) > 0 {
		owner = v[0]
	}
	if owner == nil {
		// без отбора по владельцу – записи набора, к которому относится запись из отбора по иерархии или родителю
		var ps []base.Value
		for _, h := range hier {
			ps = append(ps, h.vals...)
		}
		pv, _ := conds.Get("родитель")
		ps = append(ps, pv...)
		for _, p := range ps {
			if r, ok := p.(*base.Ref); ok {
				if info := e.recInfoGet(r); info != nil {
					owner = dictGet(info, "owner")
					break
				}
			}
		}
	}
	rs := e.RecSet(mkind, mname, owner)
	kids := recKids(rs)
	// pathOf – путь записи-родителя в этом наборе: "" – пустая ссылка; ok = false – не из набора
	pathOf := func(p base.Value) (string, bool) {
		r, isRef := p.(*base.Ref)
		if isRef && r.Kind == "empty" {
			return "", true
		}
		var info *Dict
		if isRef {
			info = e.recInfoGet(r)
		}
		if info == nil || e.RecSet(mkind, mname, dictGet(info, "owner")) != rs {
			return "", false
		}
		return recAs[string](dictGet(info, "path")), true
	}
	var out []recPair
	if pv, ok := conds.Get("родитель"); ok {
		out = []recPair{}
		for _, p := range pv {
			path, ok := pathOf(p)
			if !ok {
				return nil, false
			}
			lst, _ := kids.Get(path)
			for _, r := range lst {
				out = append(out, recPair{r, p})
			}
		}
	} else {
		out = []recPair{}
		for _, r := range recOrder(rs) {
			out = append(out, recPair{r, dictGet(e.recInfoOf(r), "parent")})
		}
	}
	for _, h := range hier {
		keep := []recPair{}
		for _, p := range h.vals {
			path, ok := pathOf(p)
			if !ok {
				return nil, false
			}
			for _, x := range out {
				own := recAs[string](dictGet(e.recInfoOf(x.r), "path"))
				if !(path == "" || strings.HasPrefix(own, path+".") || h.a == "ссылка" && own == path) {
					continue
				}
				dup := false
				for _, y := range keep {
					if base.Eq(y.r, x.r) && base.Eq(y.par, x.par) {
						dup = true
						break
					}
				}
				if !dup {
					keep = append(keep, x)
				}
			}
		}
		out = keep
	}
	passes := func(r *base.Ref) bool {
		for _, t := range tests {
			x := e.SampleAttr(r, t.a, t.a)
			anyTrue, allFalse := false, len(t.vals) > 0
			for _, v := range t.vals {
				res := e.Rt().Eq1C(x, v)
				if res == true {
					anyTrue = true
				}
				if res != false {
					allFalse = false
				}
			}
			if anyTrue {
				if !t.neg {
					continue
				}
				return false
			}
			if allFalse && t.neg == false {
				return false
			}
		}
		return true
	}
	got := []recPair{}
	for _, x := range out {
		if passes(x.r) {
			got = append(got, x)
		}
	}
	if len(tests) == 0 {
		rs.Set("read_all", true) // перебор записей набора: появится запись позже – прочитанное устареет
		for _, x := range got {
			e.recInfoOf(x.r).Set("seen", true) // запись по умолчанию код получил перебором
		}
	}
	if len(got) == 0 && truthy(dictGet(rs, "demand")) && e.QRel && len(hier) == 0 && !conds.Has("родитель") {
		// набор по требованию: запрос ищет записи по значению поля и не находит – запись верхнего уровня с первым
		// значением каждого такого условия (rec_demand)
		type attrT struct {
			n string
			a *meta.Attr
		}
		attrs := map[string]attrT{}
		if m := e.metaRtOf(mkind, mname); m != nil {
			for n, a := range m.Attrs.All() {
				attrs[py.Lower(n)] = attrT{n, a}
			}
		}
		want := py.NewDict[string, base.Value]()
		distinct := map[string]bool{}
		for _, t := range tests {
			distinct[t.a] = true
			_, isAttr := attrs[t.a]
			if !t.neg && isAttr && len(t.vals) > 0 {
				if _, isColl := t.vals[0].(*base.Coll); !isColl && t.vals[0] != base.U && !want.Has(t.a) {
					want.Set(t.a, t.vals[0])
				}
			}
		}
		if want.Len() > 0 && want.Len() == len(distinct) {
			a0 := want.Keys()[0]
			at := attrs[a0]
			field := at.a.Synonym
			if field == "" {
				field = source.Humanize(at.n)
			}
			w0, _ := want.Get(a0)
			why := e.DemandWhy(field, w0, owner)
			wanted := py.NewDict[string, []base.Value]()
			for _, t := range tests {
				if t.neg || !want.Has(t.a) {
					continue
				}
				xs := []base.Value{}
				for _, x := range t.vals {
					if _, isColl := x.(*base.Coll); !isColl && x != base.U {
						xs = append(xs, x)
					}
				}
				wanted.Set(t.a, xs)
			}
			got = []recPair{}
			for _, r := range e.DemandTop(rs, want, wanted, why) {
				got = append(got, recPair{r, dictGet(e.recInfoOf(r), "parent")})
			}
		}
	}
	return got, true
}

// qValues – q_values: Значение параметра запроса как список значений (массив, список значений – его элементы).
func (e *Engine) qValues(v base.Value, st *base.State) []base.Value {
	if c, ok := v.(*base.Coll); ok {
		switch c.Kind {
		case "array", "farray":
			return slices.Clone(st.R(c).L().V)
		case "p:list:vl":
			var out []base.Value
			for _, x := range st.R(c).L().V {
				out = append(out, base.Prop(x, "значение", base.U, st))
			}
			return out
		}
	}
	return []base.Value{v}
}

// recTsRow – (запись, номер строки, {колонка: значение}) запроса к табличной части набора (q_ts_rows).
type recTsRow struct {
	r    *base.Ref
	i    int
	vals *Dict
}

// recColsTest – (колонка, значения) отбора по колонке строки.
type recColsTest struct {
	c  string
	xs []base.Value
}

// qTsRows – q_ts_rows: Пример мастера: строки запроса к табличной части объекта с записями набора (rec_set).
// Записи-владельцы строк – по отбору ГДЕ: соединённый тот же объект «Объект.Владелец = &П» или путь
// «ТЧ.Ссылка.Владелец = &П» – записи набора владельца, «ТЧ.Ссылка = / В (&П)» – эти записи; строки – из данных
// записей (заданных мастером, по умолчанию строк нет); отборы по колонкам строки (= &П, = литерал) – по их значениям.
// → [(запись, номер строки, {колонка: значение})] | None (ok = false) – не табличная часть набора.
func (e *Engine) qTsRows(shape DcsShape, params *py.Dict[string, base.Value], st *base.State) ([]recTsRow, bool) {
	main := shape.Src
	if !(len(main) > 0 && main[0] == "meta" && base.KindRef.Has(recTup(main, 1)) && recTup(main, 1) != "Enum" &&
		recTup(main, 3) != "") {
		return nil, false
	}
	alias := py.Lower(shape.Alias)
	kind, name, ts := recTup(main, 1), recTup(main, 2), recTup(main, 3)
	var owner base.Value = base.Missing
	var refs []base.Value
	hasRefs := false
	var tests []recColsTest
	is := func(bits []string, xs ...string) bool { return slices.Equal(bits, xs) }
	for _, x := range recEqIn(shape) {
		bits := strings.Split(py.Lower(x[0]), ".")
		var src base.Tuple
		hasSrc := false
		if len(bits) >= 2 {
			src, hasSrc = shape.Sources.Get(bits[0])
		}
		vals := e.qValues(recParam(params, x[1], base.U), st)
		same := hasSrc && src != nil && src[0] == "meta" && recTup(src, 1) == kind &&
			py.Lower(recTup(src, 2)) == py.Lower(name)
		rest := bits[1:]
		switch {
		case same && src[3] == nil && (is(rest, "владелец") || is(rest, "owner")):
			owner = recIdx0(vals)
		case bits[0] == alias && (is(rest, "ссылка", "владелец") || is(rest, "ref", "owner")):
			owner = recIdx0(vals)
		case bits[0] == alias && (is(rest, "ссылка") || is(rest, "ref")):
			refs, hasRefs = vals, true
		case bits[0] == alias && len(bits) == 2:
			tests = append(tests, recColsTest{bits[1], vals})
		}
	}
	for _, x := range shape.LitsIn {
		bits := strings.Split(py.Lower(x.Expr), ".")
		if bits[0] == alias && len(bits) == 2 && !x.Not {
			var vals []base.Value
			for _, l := range x.Lits {
				vals = append(vals, e.QLiteral(l))
			}
			tests = append(tests, recColsTest{bits[1], vals})
		}
	}
	if owner == base.Missing && !hasRefs {
		return nil, false
	}
	var recs []*base.Ref
	if !hasRefs {
		recs = recOrder(e.RecSet(kind, name, owner))
	} else {
		for _, r := range refs {
			if x, ok := r.(*base.Ref); ok && e.RecInfo.Has(Key2{x.Type, x.Name}) {
				recs = append(recs, x)
			}
		}
		if len(recs) != len(refs) {
			return nil, false
		}
	}
	m := e.metaRtOf(kind, name)
	tsName, tm, ok := recTS(m, ts)
	if !ok {
		tsName = ts
	}
	cols := recCols(tm)
	obj := base.Get(base.RuKinds, kind, kind) + "." + recMetaName(e.metaRtOf(kind, name), name)
	recReadsTs(e.recSetReads(obj), tsName, cols)
	out := []recTsRow{}
	for _, r := range recs {
		for i, vals := range e.RecTsRows(e.recInfoOf(r), ts, cols) {
			pass := true
			for _, t := range tests {
				if !e.recEqAny(dictGet(vals, t.c), t.xs) {
					pass = false
					break
				}
			}
			if pass {
				out = append(out, recTsRow{r, i + 1, vals})
			}
		}
	}
	return out, true
}

// recSetReads – self.set_reads.setdefault(obj, {"fields": {}, "ts": {}}).
func (e *Engine) recSetReads(obj string) *Dict {
	d, ok := e.SetReads.Get(obj)
	if !ok {
		d = NewDict("fields", NewDict(), "ts", NewDict())
		e.SetReads.Set(obj, d)
	}
	return d
}

// recReadsTs – reads["ts"].setdefault(ts, cols).
func recReadsTs(reads *Dict, ts string, cols *py.Dict[string, *meta.Attr]) {
	d, _ := dictGet(reads, "ts").(*Dict)
	if !d.Has(ts) {
		d.Set(ts, cols)
	}
}

// RecTsRows – rec_ts_rows: Строки табличной части ts записи набора примера → [{колонка в нижнем регистре: значение}]: у
// записи по требованию – строки, которые искал код или положила форма владельца (dem_ts, значения как есть), у заданной
// – из её данных (ts_row_values).
func (e *Engine) RecTsRows(info *Dict, ts string, cols *py.Dict[string, *meta.Attr]) []*Dict {
	low := py.Lower(ts)
	if x, ok := info.Get("dem_ts"); ok && x != nil {
		out := []*Dict{}
		rows, _ := x.(*Dict).Get(low)
		for _, row := range anyList(rows) {
			rd, _ := row.(*Dict)
			d := NewDict()
			for _, c := range cols.Keys() {
				d.Set(py.Lower(c), dictGet(rd, py.Lower(c)))
			}
			out = append(out, d)
		}
		return out
	}
	data, ok := info.Get("data")
	if !ok {
		py.Throw("KeyError", py.ReprStr("data"))
	}
	var rows any
	tsd, _ := dictGet(recAs[*Dict](data), "ts").(*Dict)
	for n, x := range tsd.All() {
		if py.Lower(n) == low {
			rows = x
			break
		}
	}
	rs, _ := dictGet(info, "rs").(*Dict)
	var owner *base.Ref
	if rt, _ := dictGet(rs, "ref_type").(string); rt != "" {
		suffix, _ := dictGet(rs, "suffix").(string)
		owner = &base.Ref{Kind: "sample", Type: rt, Name: recAs[string](recItem(info, "path")) + suffix}
	}
	out := []*Dict{}
	for i, row := range anyList(rows) {
		rd, _ := row.(*Dict)
		if rd == nil {
			rd = NewDict()
		}
		out = append(out, e.TsRowValues(rd, cols, owner, low+"#"+strconv.Itoa(i+1)))
	}
	return out
}

// recCharRe – колонка значения характеристики: тип «cfg:Characteristic.<вид>».
var recCharRe = pyre.MustCompile(`cfg:Characteristic\.(\w+)`, 0)

// TsRowValues – ts_row_values: Строка табличной части из данных мастера → {колонка в нижнем регистре: значение} по
// типам колонок; колонка характеристики (значение вида характеристик) – по типам предопределённого вида в колонке-виде
// той же строки. owner – запись, чья это строка: «№N» подчинённого ей справочника – её N-я запись (rec_owned); at –
// место строки («ТЧ#номер»): незаданная колонка УникальныйИдентификатор – свой ключ строки (как его ставит форма при
// добавлении строки), стабильный от прогона к прогону. owner nil – None (at тогда не нужен).
func (e *Engine) TsRowValues(row *Dict, cols *py.Dict[string, *meta.Attr], owner *base.Ref, at string) *Dict {
	saved := e.RecCtx
	e.RecCtx = owner
	defer func() { e.RecCtx = saved }()
	return e.tsRowValues(row, cols, owner, at)
}

func (e *Engine) tsRowValues(row *Dict, cols *py.Dict[string, *meta.Attr], owner *base.Ref, at string) *Dict {
	raw := NewDict()
	for k, v := range row.All() {
		raw.Set(py.Lower(k), v)
	}
	out := NewDict()
	for n, a := range cols.All() {
		types := a.Types
		low := py.Lower(n)
		rv, in := raw.Get(low)
		if !in && len(types) == 1 && types[0] == "v8:UUID" && owner != nil && e.Track {
			out.Set(low, &base.Uid{V: callsUUID5(owner.Type + "/" + owner.Name + "/" + at + "/" + low)})
			continue
		}
		if !in {
			if len(types) > 0 && !strings.HasPrefix(types[0], "cfg:Characteristic.") {
				out.Set(low, base.EmptyValue(types))
			} else {
				out.Set(low, nil)
			}
			continue
		}
		if len(types) > 0 && recCharRe.FullMatch(types[0]) != nil {
			continue // после колонок-видов: её тип – от вида характеристики строки
		}
		out.Set(low, e.RecValue(rv, types, n, true))
	}
	for n, a := range cols.All() {
		types := a.Types
		var mm *pyre.Match
		if len(types) > 0 {
			mm = recCharRe.FullMatch(types[0])
		}
		rv, in := raw.Get(py.Lower(n))
		if mm == nil || !in {
			continue
		}
		want := "cfg:ChartOfCharacteristicTypesRef." + mm.Group(1)
		var kindRef base.Value
		for c, b := range cols.All() {
			t0 := ""
			if len(b.Types) > 0 {
				t0 = b.Types[0]
			}
			if t0 == want {
				kindRef = dictGet(out, py.Lower(c))
				break
			}
		}
		var itemTypes []string
		kr, isRef := kindRef.(*base.Ref)
		for _, x := range e.PredefItems("ChartOfCharacteristicTypes", mm.Group(1)) {
			if isRef && py.Lower(x.Name) == kr.Name {
				itemTypes = x.Types
				break
			}
		}
		if itemTypes == nil {
			itemTypes = []string{}
		}
		out.Set(py.Lower(n), e.RecValue(rv, itemTypes, n, true))
	}
	return out
}

// qCount – q_count: Записей в примерном результате: запрос к таблице объекта с отбором по Ссылка (= &П или В (&П)) –
// по значению параметра (документ печатают один раз); к временной таблице – сколько в ней; к параметру-таблице – её
// строки; иначе 5, с итогами – 3. shape nil – None.
func (e *Engine) qCount(shape DcsShape, params *py.Dict[string, base.Value], st *base.State) base.Value {
	def := int64(5)
	if shape != nil && len(shape.Totals) > 0 {
		def = 3
	}
	if shape == nil || len(shape.Src) == 0 {
		return def
	}
	src := shape.Src
	if e.QCounts == nil {
		e.QCounts = map[string]base.Value{}
	}
	switch src[0] {
	case "temp":
		low := py.Lower(recTup(src, 1))
		if known, ok := e.QRows.Get(low); ok && known != nil {
			return int64(len(known.Recs))
		}
		if n, ok := e.QCounts[low]; ok {
			return n
		}
		return def
	case "param":
		v, _ := params.Get(py.Lower(recTup(src, 1)))
		if c, ok := v.(*base.Coll); ok && c.Kind == "p:vt" {
			rows := st.R(base.VtRows(c, st))
			if rows.Partial == 0 {
				return int64(max(1, rows.D.Len()))
			}
			return def
		}
		if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
			return int64(max(1, st.R(c).D.Len()))
		}
		return def
	}
	joined := false
	for _, x := range shape.Sources.Values() {
		if len(x) > 0 && x[0] == "meta" && recTup(x, 3) != "" {
			joined = true
			break
		}
	}
	if src[0] == "meta" && src[3] == nil && base.KindRef.Has(recTup(src, 1)) && !joined {
		for _, x := range append(slices.Clip(shape.In), shape.Eq...) {
			if last := metaRtLast(x[0], "."); py.Lower(last) == "ссылка" || py.Lower(last) == "ref" {
				v, _ := params.Get(py.Lower(x[1]))
				if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray" || c.Kind == "p:list:vl") {
					return int64(max(1, st.R(c).D.Len()))
				}
				return int64(1)
			}
		}
	}
	return def
}

// recDropRe – УНИЧТОЖИТЬ временной таблицы пакета.
var recDropRe = pyre.MustCompile(`(?:УНИЧТОЖИТЬ|DROP)\s+([\w.]+)`, pyre.I)

// QResult – q_result: Результат одного запроса пакета: колонки (имя, типы) и примерные записи (значения по типам
// колонок; колонка с отбором «= &Параметр» или «В (&Параметр)» – значение параметра); known – (колонки, записи)
// запроса, исполненного по известным строкам (пример мастера): они – результат, у ПОМЕСТИТЬ – ...
// known nil – None.
func (e *Engine) QResult(stmt DcsBatchStmt, params *py.Dict[string, base.Value], st *base.State, known *QKnown, relevant bool) *base.Coll {
	rows := e.QRows
	var cols, recs base.Tuple
	switch {
	case stmt.Drop:
		cols, recs = base.Tuple{}, base.Tuple{}
		if rows.Len() > 0 {
			if m := recDropRe.Search(stmt.Text); m != nil {
				rows.Delete(py.Lower(m.Group(1)))
			}
		}
	case stmt.Into != "":
		into := py.Lower(stmt.Into)
		if known != nil && stmt.Append {
			// ДОБАВИТЬ ВременнаяТаблица – строки к уже помещённым (колонки – её, по именам); её строк нет – неизвестно
			prev, _ := rows.Get(into)
			if prev == nil {
				known = nil
			} else {
				idx := map[any]int{}
				for i, c := range known.Cols {
					idx[c.(base.Tuple)[0]] = i
				}
				recs := slices.Clone(prev.Recs)
				for _, r := range known.Recs {
					vals := r.(base.Tuple)[0].(base.Tuple)
					row := make(base.Tuple, len(prev.Cols))
					for i, c := range prev.Cols {
						if j, ok := idx[c.(base.Tuple)[0]]; ok {
							row[i] = vals[j]
						}
					}
					recs = append(recs, base.Tuple{row, nil})
				}
				known = &QKnown{Cols: prev.Cols, Recs: recs, Partial: prev.Partial || known.Partial}
			}
		}
		var n base.Value
		if known != nil {
			switch {
			case !known.Partial:
				n = int64(len(known.Recs))
			case len(known.Recs) > 0:
				n = &base.AtLeast{N: len(known.Recs)}
			default:
				n = base.U
			}
			if e.QRows == nil {
				e.QRows = py.NewDict[string, *QKnown]()
			}
			e.QRows.Set(into, known)
		} else {
			n = e.qCount(stmt.Shape, params, st)
			if rows.Len() > 0 {
				rows.Delete(into) // строки временной таблицы – примерные записи
			}
		}
		if known == nil || relevant {
			if e.QCounts == nil {
				e.QCounts = map[string]base.Value{}
			}
			e.QCounts[into] = n
		}
		cols = base.Tuple{base.Tuple{"количество", "Количество", base.Tuple{"xs:decimal"}}}
		recs = base.Tuple{base.Tuple{base.Tuple{n}, nil}}
	case known != nil:
		cols, recs = known.Cols, known.Recs
	default:
		cols = base.Tuple{}
		for k, c := range stmt.Cols.All() {
			cols = append(cols, base.Tuple{k, c.Name, recTypesTuple(c.Types)})
		}
		recs = e.qRecords(stmt, cols, params, st)
	}
	totals := base.Tuple{}
	if stmt.Shape != nil {
		for _, t := range stmt.Shape.Totals {
			totals = append(totals, t)
		}
	}
	res := e.Rt().NewColl("p:qres", base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(recs),
		"\x00totals", base.H(totals)), 0, false)
	if base.Ext && stmt.Into != "" && !stmt.Drop {
		res.B.P().Set(qTempResultProp, base.H(true))
	}
	if known != nil && known.Partial && stmt.Into == "" {
		res.B.P().Set("\x00partial", base.H(true)) // известные записи и, может быть, ещё
	}
	return res
}

// recRefRe – тип-ссылка «[cfg:]ВидRef.Имя» в начале.
var recRefRe = pyre.MustCompile(`(?:cfg:)?\w+Ref\.`, 0)

// recRange – range(n) Python: n не целое (AtLeast, неизвестно) – TypeError.
func recRange(n base.Value) int {
	switch x := n.(type) {
	case int64:
		return int(x)
	case int:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case base.TInt:
		return recRange(x.V)
	}
	py.Throw("TypeError", "'"+recPyType(n)+"' object cannot be interpreted as an integer")
	return 0
}

// recPyType – type(v).__name__ значения, которое не число (AtLeast, неизвестно ...).
func recPyType(v base.Value) string {
	switch v.(type) {
	case *base.AtLeast:
		return "AtLeast"
	case nil:
		return "NoneType"
	case string:
		return "str"
	case bool:
		return "bool"
	case int64, *big.Int:
		return "int"
	case base.TInt:
		return "TInt"
	case float64:
		return "float"
	case base.TFloat:
		return "TFloat"
	}
	if v == base.U {
		return "_Unknown"
	}
	return fmt.Sprintf("%T", v)
}

// recMinTop – min(n, top) Python.
func recMinTop(n, top base.Value) base.Value {
	if !base.Num(n) || !base.Num(top) {
		py.Throw("TypeError", "'<' not supported between instances of '"+recPyType(top)+"' and '"+recPyType(n)+"'")
	}
	if base.Lt(top, n) {
		return top
	}
	return n
}

// qRecords – q_records: примерные записи запроса пакета (колонки cols).
func (e *Engine) qRecords(stmt DcsBatchStmt, cols base.Tuple, params *py.Dict[string, base.Value], st *base.State) base.Tuple {
	shape := recShape(stmt.Shape)
	if e.Track {
		got, gotOk := e.qWritten(shape, cols, params, st)
		main := shape.Src
		isInfo := len(main) > 0 && main[0] == "meta" && recTup(main, 1) == "InformationRegister"
		if isInfo && e.Derived.Has(py.Lower(recTup(main, 2))) {
			e.derNote(recTup(main, 2), shape, cols, params, got, st)
		}
		if gotOk {
			return got
		}
		if isInfo {
			reg := py.Lower(recTup(main, 2))
			if !e.RegRows.Has(reg) {
				e.RegFirst.Add(reg)
			}
			if e.Derived.Has(reg) {
				// кеш, который код пишет сам: пуст, как после правки данных, – код посчитает его по данным
				return base.Tuple{}
			}
		}
	}
	var ids []recPair
	idsOk := false
	if e.Track {
		ids, idsOk = e.qIdents(shape, params, st)
	}
	if e.Track && !idsOk {
		if tsr, ok := e.qTsRows(shape, params, st); ok {
			return e.qTsRecords(shape, cols, tsr, st)
		}
	}
	var n base.Value
	if idsOk {
		n = int64(len(ids))
	} else {
		n = e.qCount(shape, params, st)
	}
	if e.Track && truthy(shape.Top) {
		n = recMinTop(n, shape.Top) // ПЕРВЫЕ N
	}
	fixed := map[string][]base.Value{}
	exprs := py.NewDict[string, string]()
	for _, it := range shape.Items {
		exprs.Set(py.Lower(it[0]), py.Lower(it[1]))
	}
	main := py.Lower(shape.Alias)
	for _, x := range recEqIn(shape) {
		vals := e.qValues(recParam(params, x[1], base.U), st)
		le := py.Lower(x[0])
		for alias, ex := range exprs.All() {
			// поле из отбора – значения параметра: с псевдонимом источника или без («Ссылка» при отборе
			// «Т.Ссылка В (&Ссылки)» – сами ссылки, по ним код раскладывает результат)
			if ex == le || metaRtLast(ex, ".") == metaRtLast(le, ".") && !strings.Contains(x[0], ".") ||
				main != "" && !strings.Contains(ex, ".") && le == main+"."+ex {
				fixed[alias] = vals
			}
		}
	}
	for alias, ex := range exprs.All() {
		if strings.HasPrefix(ex, "&") {
			if v, ok := params.Get(ex[1:]); ok {
				fixed[alias] = []base.Value{v}
			}
		}
	}
	src := shape.Src
	csrc := py.NewDict[string, base.Tuple]()
	var recOf func(i int) any
	if e.Track {
		csrc, recOf = e.qSources(shape, params, fixed, exprs, st)
	}
	own := map[string]string{}
	if idsOk {
		// записи – объекты набора примера: ссылка, родитель и владелец – их, реквизиты – записи этого объекта
		alias := py.Lower(shape.Alias)
		for a, ex := range exprs.All() {
			bits := strings.Split(ex, ".")
			if bits[0] == alias && len(bits) == 2 || !strings.Contains(ex, ".") {
				last := bits[len(bits)-1]
				own[a] = base.Get(base.StdAlias, last, last)
			}
		}
		for a, std := range own {
			if std == "ссылка" || std == "родитель" || std == "владелец" {
				delete(fixed, a)
			}
		}
		recOf = func(i int) any { return Key2{ids[i].r.Type, ids[i].r.Name} }
	}
	// пример мастера: ссылки записей (отбор по Ссылка, записи набора) – путь через реквизит-ссылку по цепочке
	var deep []base.Value
	if e.Track {
		if idsOk {
			for _, x := range ids {
				deep = append(deep, x.r)
			}
		} else {
			deep, _ = e.qRefs(shape, params, fixed, exprs, st)
		}
	}
	recs := base.Tuple{}
	cnt := recRange(n)
	for i := 0; i < cnt; i++ {
		k := i + 1
		var vals base.Tuple
		var info *Dict
		if idsOk {
			info = e.recInfoOf(ids[i].r)
			k = recAs[int](dictGet(info, "k"))
		} else if recOf != nil {
			if rk, ok := recOf(i).(Key2); ok {
				if ri, ok := e.RecInfo.Get(rk); ok {
					k = recAs[int](dictGet(ri, "k")) // запись набора по ссылке – её номер, как при любом чтении
				}
			}
		}
		for _, cx := range cols {
			col := cx.(base.Tuple)
			low, name, types := recAs[string](col[0]), recAs[string](col[1]), recTypes(col[2])
			fv := fixed[low]
			ex, _ := exprs.Get(low)
			std := metaRtLast(ex, ".")
			if o := own[low]; idsOk && (o == "ссылка" || o == "родитель" || o == "владелец") {
				switch o {
				case "ссылка":
					vals = append(vals, ids[i].r)
				case "родитель":
					vals = append(vals, ids[i].par)
				default:
					vals = append(vals, dictGet(info, "owner"))
				}
				continue
			}
			if idsOk {
				got := e.qJoinedTs(shape, ex, ids[i].r, params, st)
				if got == base.Missing {
					fe := ex
					if fe == "" {
						fe = low
					}
					got = e.qTsField(shape, fe, ids[i].r, info)
				}
				if got != base.Missing {
					vals = append(vals, got)
					continue
				}
			}
			if len(deep) > 0 && len(fv) == 0 {
				if got := e.qDeep(shape, ex, deep[i%len(deep)]); got != base.Missing {
					vals = append(vals, got)
					continue
				}
			}
			opt := e.qOptional(shape, ex)
			lit, hasLit := shape.Lits.Get(low)
			data := false // значение поля источника (не литерал, не отбор, не номер строки)
			var x base.Value
			c5, inCsrc := csrc.Get(low)
			one := func(t string) bool { return len(types) == 1 && types[0] == t }
			switch {
			case hasLit && lit != nil:
				x = e.QLiteral(lit) // колонка-литерал: НЕОПРЕДЕЛЕНО КАК Поле, "" КАК Поле, ...
			case len(fv) > 0:
				x = fv[i%len(fv)]
			case idsOk && inCsrc:
				// поле записи набора примера: не задано мастером – первое значение из списка вариантов
				t := types
				if len(t) == 0 {
					t = recAs[[]string](c5[5])
				}
				x, data = e.RecDefault(slices.Clone(t), k, low, name, OptBool{}), true
			case opt == "null":
				x = base.NULL // реквизит пустой необязательной ссылки: в запросе – NULL
			case std == "номерстроки" || std == "linenumber":
				x = int64(k)
			case opt != "" && len(types) == 1:
				// необязательный реквизит источника (не проверяется заполнение): в обычном документе чаще пуст –
				// ссылка пустая, строка пустая (печатная форма не выводит необычных строк: «исправление», вид цены)
				if recRefRe.Match(types[0]) != nil || types[0] == "xs:string" {
					x = base.EmptyValue(slices.Clone(types))
				} else {
					x = e.SampleValue(slices.Clone(types), k, low, name)
				}
				data = true
			case one("xs:boolean"):
				x, data = false, true // булево записи – пустое значение типа: без необычных вариантов вывода
			case one("xs:string") && (std == "номер" || std == "number"):
				x = fmt.Sprintf("0000-%06d", k)
			case one("xs:string") && (std == "код" || std == "code"):
				x = fmt.Sprintf("%09d", k)
			case one("xs:string") && (std == "наименование" || std == "description") && len(src) > 0 && src[0] == "meta":
				m := e.metaRtOf(recTup(src, 1), recTup(src, 2))
				t := ""
				if m != nil {
					t = m.ObjectPres
					if t == "" {
						t = m.Synonym
					}
				}
				if t == "" {
					t = source.Humanize(recTup(src, 2))
				}
				x = t + " " + strconv.Itoa(k)
			case len(types) > 0:
				x, data = e.SampleValue(slices.Clone(types), k, low, name), true
			case truthy(e.recSampleGet("strict")):
				// допущения 1Yes.Flow: тип колонки-выражения – по языку запросов (арифметика, ВЫРАЗИТЬ, агрегаты,
				// литералы); не вывели – неизвестно, а не строка «Название k» (её сравнивают с числами)
				if t := recExprType(ex); t != "" {
					x = e.SampleValue([]string{t}, k, low, name)
				} else {
					x = base.U
				}
			default:
				x = source.Humanize(name) + " " + strconv.Itoa(k)
			}
			if data && inCsrc {
				// пример мастера: поле источника – значение из данных примера (задано или пример), в журнал
				t := types
				if len(t) == 0 {
					t = recAs[[]string](c5[5])
				}
				x = e.SrcRead(c5[:5], t, k, recAs[string](c5[6]), recOf(i), x)
			}
			vals = append(vals, x)
		}
		if vals == nil {
			vals = base.Tuple{}
		}
		recs = append(recs, base.Tuple{vals, nil})
	}
	return recs
}

// recSampleGet – self.sample.get(k): примера нет – AttributeError Python.
func (e *Engine) recSampleGet(k string) any {
	if e.Sample == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'get'")
	}
	return dictGet(e.Sample, k)
}

// RegKey – reg_key: Имя менеджера регистра («регистрсведений.имя») → (вид, имя в нижнем регистре) – ключ reg_writes; не
// регистр – None.
// staticmethod Python; false – None.
func (e *Engine) RegKey(name string) (Key2, bool) {
	pref, low, _ := strings.Cut(name, ".")
	kind := base.Get(base.RefKind, pref, "")
	if low != "" && kind != "" && strings.HasSuffix(kind, "Register") {
		return Key2{kind, low}, true
	}
	return Key2{}, false
}

// RecsetMethod – recset_method: Набор записей регистра (СоздатьНаборЗаписей), как у платформы: новый набор пуст, пока
// его не прочитали; Добавить – запись, поля которой ставит код; Очистить, Количество – по добавленным; Прочитать –
// записи базы по отбору неизвестны; Записать – записи набора в reg_writes: их видят запросы по ...
func (e *Engine) RecsetMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	d := st.R(c).P()
	rows, ok := recHidden(d, "\x00rows").(base.Tuple)
	if !ok { // пути с разными записями набора слились: записи неизвестны
		rows = base.Tuple{}
		st.W(c).P().Set("\x00read", base.H(true))
		d = st.R(c).P()
	}
	mov := d.Has("\x00mov")
	if mov {
		switch key {
		case "загрузить", "load", "добавить", "add", "записать", "write":
			full, _ := mvItem(d, "\x00mov").(string)
			e.MovByNote(full) // кто пишет регистр – стек первой записи (rt/movements.py)
		}
	}
	unload := key == "выгрузить" || key == "unload" || key == "выгрузитьколонки" || key == "unloadcolumns"
	full := key == "выгрузить" || key == "unload"
	switch {
	case (mov || e.BaseLive()) && (key == "загрузить" || key == "load"):
		// набор движений документа и (пример мастера) любой набор: записи из строк таблицы (rt/movements.py)
		var x base.Value = base.U
		if len(v) > 0 {
			x = v[0]
		}
		e.MovLoad(c, x, st)
		return nil
	case mov && unload:
		return e.MovUnload(c, st, full)
	case base.Ext && mov && (key == "метаданные" || key == "metadata"):
		// (base.Ext) объект метаданных регистра набора движений, как у платформы. Был неизвестен, и обработчик набора
		// (ext_set_rows.go) шёл допущениями: цикл по Метаданные().Ресурсы – без элементов, свёртка набора ERP
		// (СвернутьНаборЗаписей) удаляла все записи как «с пустыми ресурсами»
		reg, _ := mvItem(d, "\x00mov").(string)
		return metaRtSp(reg)
	case unload && (e.Rt().Mech.Platform || e.Track):
		return e.RecUnload(c, st, full) // колонки – по метаданным регистра
	}
	switch key {
	case "добавить", "add":
		// пример мастера: запись – все поля регистра пустыми значениями, как у платформы (sample_regs.recrow_new)
		var row *base.Coll
		if e.BaseLive() {
			row = e.RecrowNew(recHidden(d, "\x00reg").(Key2), nil)
		} else if base.Ext && mov && e.MovOwnDoc && e.extRows != nil {
			// (base.Ext) перепроведение: запись – со всеми полями регистра, как у платформы и как после Загрузить
			// (MovLoad); иначе ЗаполнитьЗначенияСвойств(Добавить(), Выборка) не переносил ни одного поля
			row = e.recrowNew(recHidden(d, "\x00reg").(Key2), nil, true)
		} else {
			row = e.Rt().Pobj("recrow", nil, false)
		}
		st.W(c).P().Set("\x00rows", base.H(append(slices.Clone(rows), row)))
		return row
	case "очистить", "clear":
		b := st.W(c).P()
		b.Set("\x00rows", base.H(base.Tuple{}))
		b.Delete("\x00read")
		return nil
	case "количество", "count":
		if d.Has("\x00read") {
			return base.U
		}
		return int64(len(rows))
	case "прочитать", "read":
		var got []*py.Dict[string, base.Value]
		known := false
		if e.Track {
			var flt base.Value
			if en, ok := d.Get("отбор"); ok {
				flt = en.V
			}
			got, known = e.BaseRegRead(recHidden(d, "\x00reg").(Key2), e.RecfilterValues(flt, st))
		}
		b := st.W(c).P()
		if !known {
			b.Set("\x00read", base.H(true))
			return nil
		}
		// пример мастера: записи регистра в базе примера, которые отбирает отбор набора (rt/sample_regs.py)
		e.Rt().Tok = st.Tok
		out := make(base.Tuple, 0, len(got))
		for _, r := range got {
			var nv []base.NV
			for k, x := range r.All() {
				nv = append(nv, base.NV{N: k, V: x})
			}
			out = append(out, e.RecrowNew(recHidden(d, "\x00reg").(Key2), nv))
		}
		b.Set("\x00rows", base.H(out))
		b.Delete("\x00read")
		return nil
	case "записать", "write":
		if base.Ext && mov && e.Movements && !e.BaseLive() {
			var replace base.Value = true
			if len(v) > 0 {
				replace = v[0]
			}
			// ПередЗаписью модуля набора: записи, которые он оставил, – в записи (ext_set_rows.go)
			if e.extMovBeforeWrite(c, st, replace) {
				d = st.R(c).P()
				if rows, ok = recHidden(d, "\x00rows").(base.Tuple); !ok {
					rows = base.Tuple{}
					st.W(c).P().Set("\x00read", base.H(true))
					d = st.R(c).P()
				}
			}
		}
		reg := recHidden(d, "\x00reg").(Key2)
		var recs []*py.Dict[string, base.Value]
		for _, r := range rows {
			rec := py.NewDict[string, base.Value]()
			for k, en := range st.R(r.(*base.Coll)).P().All() {
				if !strings.HasPrefix(k, "\x00") {
					rec.Set(k, en.V)
				}
			}
			recs = append(recs, rec)
		}
		sure := !d.Has("\x00read") && e.Uncertain == 0
		for _, rec := range recs {
			for _, x := range rec.Values() {
				_, isSome := x.(*base.Some)
				_, isMaybe := x.(*base.Maybe)
				xc, isColl := x.(*base.Coll)
				if x == base.U || isSome || isMaybe || isColl && xc.Kind == "?" {
					sure = false
				}
			}
		}
		got, has := e.RegWrites.Get(reg)
		if !has {
			got = py.NewDict[int64, []*py.Dict[string, base.Value]]()
		}
		// тот же набор, записанный ещё раз, замещает свои записи
		if sure && got != nil {
			nw := got.Copy()
			if recs == nil {
				recs = []*py.Dict[string, base.Value]{}
			}
			nw.Set(c.UID, recs)
			e.RegWrites.Set(reg, nw)
		} else {
			e.RegWrites.Set(reg, nil)
		}
		e.Eff++
		if e.BaseLive() {
			// база примера с историей или проведением: записи набора – в базу примера, с замещением по отбору, и
			// обработчики записи модуля набора записей регистра (rt/sample_regs.py)
			partial := d.Has("\x00partial")
			why := ""
			if !(sure && !partial) {
				switch {
				case d.Has("\x00read"):
					why = " (набор прочитан неизвестным)"
				case e.Uncertain != 0:
					why = " (запись под неизвестным условием)"
				case partial:
					why = " (строки неполные)"
				}
			}
			var replace base.Value = true
			if len(v) > 0 {
				replace = v[0]
			}
			e.RecsetWrite(c, st, recs, replace, sure && !partial, why)
		}
		if mov {
			if e.Track {
				st.W(c).P().Set("\x00wrote", base.H(true)) // проведение объекта набора: записан кодом
			}
			if e.Movements {
				e.MovWritten(c, st, false) // набор движений документа: записи – в итог (rt/movements.py)
			}
		}
		return nil
	}
	return base.U
}

// RegWrite – reg_write: МенеджерЗаписи.Записать() регистра сведений (пример мастера): запись с заданными кодом
// свойствами запоминается – следующие запросы к регистру её видят (q_written, последняя запись важнее).
func (e *Engine) RegWrite(rm *base.Coll, st *base.State) {
	regV := base.Prop(rm, "\x00reg", "", st)
	if !truthy(regV) {
		regV = ""
	}
	reg := py.Lower(regV.(string))
	rec := py.NewDict[string, base.Value]()
	for k, en := range st.R(rm).P().All() {
		if !strings.HasPrefix(k, "\x00") && !en.Implicit {
			rec.Set(k, en.V)
		}
	}
	lst, _ := e.RegRows.Get(reg)
	e.RegRows.Set(reg, append(slices.Clip(lst), rec))
}

// derNote – der_note: Пример мастера: запрос к кешу, который 1С считает сама (derived), – чтение его записи: измерения
// – из отбора запроса «Поле = &П» (одно значение), ресурс – колонка запроса из ресурса регистра, значение – прочитанное
// (записанное этим прогоном, нет записи – None). В журнал – кандидат решений («\x00der», ключ): решение по кешу
// проверяет переворот этой записи (canvas._wizard_sample). Служебные чтения журнал потом забывает (quiet_back).
func (e *Engine) derNote(reg string, shape DcsShape, cols base.Tuple, params *py.Dict[string, base.Value], got base.Tuple, st *base.State) {
	m := e.metaRtOf("InformationRegister", e.MetaProper("InformationRegister", py.Lower(reg), reg))
	type role struct {
		n string
		a *meta.Attr
	}
	roles := map[string]role{}
	if m != nil {
		for n, a := range m.Attrs.All() {
			roles[py.Lower(n)] = role{n, a}
		}
	}
	alias := py.Lower(shape.Alias)
	field := func(expr string) string {
		bits := strings.Split(py.Lower(expr), ".")
		if len(bits) == 1 || len(bits) == 2 && bits[0] == alias {
			return bits[len(bits)-1]
		}
		return ""
	}
	dims := NewDict()
	var qual [][2]string
	for _, x := range shape.Eq {
		f := field(x[0])
		ro, ok := roles[f]
		if !ok || ro.a.Role != "Dimension" {
			continue
		}
		v := recParam(params, x[1], base.U)
		_, isColl := v.(*base.Coll)
		_, isSp := v.(*base.Sp)
		if v == base.U || isColl || isSp {
			return
		}
		dims.Set(f, v)
		qual = append(qual, [2]string{ro.n, e.ValueText(v, nil)})
	}
	if dims.Len() == 0 {
		return
	}
	exprs := py.NewDict[string, string]()
	for _, it := range shape.Items {
		exprs.Set(py.Lower(it[0]), py.Lower(it[1]))
	}
	rname := recMetaName(m, reg)
	for i, cx := range cols {
		low := recAs[string](cx.(base.Tuple)[0])
		ex, _ := exprs.Get(low)
		if ex == "" {
			ex = low
		}
		f := field(ex)
		ro, ok := roles[f]
		if !ok || ro.a.Role != "Resource" {
			continue
		}
		key := base.SrcKey("InformationRegister", rname, "", ro.n, qual)
		d, ok := e.DerReads.Get(py.Lower(key))
		if !ok {
			d = NewDict("key", key, "reg", py.Lower(rname), "dims", dims, "res", f, "types", slices.Clone(ro.a.Types))
			e.DerReads.Set(py.Lower(key), d)
		}
		if len(got) > 0 {
			d.Set("value", got[0].(base.Tuple)[0].(base.Tuple)[i])
		} else {
			d.Set("value", nil)
		}
		e.SrcLog = append(e.SrcLog, SrcLogEntry{Tag: "\x00der", Key: py.Lower(key)})
	}
}

// DerReport – der_report: Записи кеша, которые прочитал код (der_note), → [{"key", "reg", "dims" – значения
// исполнителя, "res", "types", "type", "v" – последнее прочитанное значение исполнителя (булево, число, строка; другое
// – None)}].
func (e *Engine) DerReport() []any {
	out := []any{}
	for _, d := range e.DerReads.Values() {
		x := NewDict()
		for _, k := range []string{"key", "reg", "dims", "res", "types"} {
			v, ok := d.Get(k)
			if !ok {
				py.Throw("KeyError", py.ReprStr(k))
			}
			x.Set(k, v)
		}
		x.Set("type", e.InputType(recAs[[]string](dictGet(d, "types"))))
		var v any
		switch y := dictGet(d, "value").(type) {
		case bool, int64, float64, string, base.TInt, base.TFloat:
			v = y
		default:
			if base.Num(y) {
				v = y
			}
		}
		x.Set("v", v)
		out = append(out, x)
	}
	return out
}

// qWritten – q_written: Пример мастера: запрос к регистру сведений, в который код уже записал (reg_write), –
// записанные записи с отбором ГДЕ «Поле = &П»; нет подходящих – None (ok = false: записи примера, как обычно).
func (e *Engine) qWritten(shape DcsShape, cols base.Tuple, params *py.Dict[string, base.Value], st *base.State) (base.Tuple, bool) {
	main := shape.Src
	if !(len(main) > 0 && main[0] == "meta" && recTup(main, 1) == "InformationRegister" && e.RegRows.Len() > 0) {
		return nil, false
	}
	rows, _ := e.RegRows.Get(py.Lower(recTup(main, 2)))
	if len(rows) == 0 {
		return nil, false
	}
	alias := py.Lower(shape.Alias)
	var conds []recColsTest
	for _, x := range recEqIn(shape) {
		bits := strings.Split(py.Lower(x[0]), ".")
		if len(bits) == 2 && bits[0] == alias {
			conds = append(conds, recColsTest{bits[1], e.qValues(recParam(params, x[1], base.U), st)})
		}
	}
	var hits []*py.Dict[string, base.Value]
	for i := len(rows) - 1; i >= 0; i-- {
		r, pass := rows[i], true
		for _, c := range conds {
			v, _ := r.Get(c.c)
			if !e.recEqAny(v, c.xs) {
				pass = false
				break
			}
		}
		if pass {
			hits = append(hits, r)
		}
	}
	if len(hits) == 0 {
		return nil, false
	}
	exprs := py.NewDict[string, string]()
	for _, it := range shape.Items {
		exprs.Set(py.Lower(it[0]), py.Lower(it[1]))
	}
	top := len(hits)
	if truthy(shape.Top) {
		if t, ok := shape.Top.(int64); ok && int(t) < top {
			top = max(0, int(t))
		}
	}
	out := base.Tuple{}
	for _, r := range hits[:top] {
		vals := base.Tuple{}
		for _, cx := range cols {
			low := recAs[string](cx.(base.Tuple)[0])
			ex, _ := exprs.Get(low)
			if ex == "" {
				ex = low
			}
			bits := strings.Split(ex, ".")
			if len(bits) == 2 && bits[0] == alias {
				x, ok := r.Get(bits[1])
				if !ok {
					x = base.NULL
				}
				vals = append(vals, x)
			} else {
				vals = append(vals, base.U)
			}
		}
		out = append(out, base.Tuple{vals, nil})
	}
	return out, true
}

// qTsRecords – q_ts_records: Записи запроса к табличной части набора примера (q_ts_rows): ссылка – запись-владелец,
// номер строки, колонки строки; поле соединённого по ссылке объекта – реквизит записи-владельца.
func (e *Engine) qTsRecords(shape DcsShape, cols base.Tuple, rows []recTsRow, st *base.State) base.Tuple {
	alias := py.Lower(shape.Alias)
	exprs := py.NewDict[string, string]()
	for _, it := range shape.Items {
		exprs.Set(py.Lower(it[0]), py.Lower(it[1]))
	}
	out := base.Tuple{}
	for _, row := range rows {
		rec := base.Tuple{}
		for _, cx := range cols {
			low := recAs[string](cx.(base.Tuple)[0])
			ex, _ := exprs.Get(low)
			if ex == "" {
				ex = low
			}
			bits := strings.Split(ex, ".")
			lit, hasLit := shape.Lits.Get(low)
			var x base.Value
			switch {
			case hasLit && lit != nil:
				x = e.QLiteral(lit)
			case bits[0] == alias && len(bits) == 2 && (bits[1] == "ссылка" || bits[1] == "ref"):
				x = row.r
			case bits[0] == alias && len(bits) == 2 && (bits[1] == "номерстроки" || bits[1] == "linenumber"):
				x = int64(row.i)
			case bits[0] == alias && len(bits) == 2:
				var ok bool
				if x, ok = row.vals.Get(bits[1]); !ok {
					x = base.NULL
				}
			case len(bits) == 2 && shape.Sources.Has(bits[0]):
				x = e.SampleAttr(row.r, base.Get(base.StdAlias, bits[1], bits[1]), bits[1]) // соединённый объект
			default:
				x = base.U
			}
			rec = append(rec, x)
		}
		out = append(out, base.Tuple{rec, nil})
	}
	return out
}

// qTsField – q_ts_field: Поле запроса – табличная часть записи набора примера («Т.РеквизитыВидаЭлемента» в списке
// полей, так читает реквизиты объекта БСП): значение – вложенный результат запроса со строками табличной части этой
// записи (rec_ts_rows), колонки – Ссылка, НомерСтроки и колонки табличной части, как у платформы; _MISSING – поле не
// табличная часть источника.
func (e *Engine) qTsField(shape DcsShape, expr string, ref *base.Ref, info *Dict) base.Value {
	bits := strings.Split(py.Lower(expr), ".")
	alias := py.Lower(shape.Alias)
	name := ""
	if len(bits) == 2 && bits[0] == alias {
		name = bits[1]
	} else if len(bits) == 1 {
		name = bits[0]
	}
	src := shape.Src
	if name == "" || !(len(src) > 0 && src[0] == "meta" && src[3] == nil) {
		return base.Missing
	}
	m := e.metaRtOf(recTup(src, 1), recTup(src, 2))
	if m == nil {
		m = &meta.Meta{}
	}
	return e.QTsValue(ref, name, info, m)
}

// QTsValue – q_ts_value: Табличная часть name записи набора примера ref как значение поля запроса: вложенный результат
// запроса – строки (rec_ts_rows) с колонками Ссылка, НомерСтроки и колонками табличной части; _MISSING – не табличная
// часть или не запись набора.
// info, m nil – None; base.Missing – не табличная часть или не запись набора.
func (e *Engine) QTsValue(ref *base.Ref, name string, info *Dict, m *meta.Meta) base.Value {
	if info == nil {
		info = e.recInfoGet(ref)
	}
	if m == nil {
		pref, low, _ := strings.Cut(ref.Type, ".")
		if kind := base.Get(base.RefKind, pref, ""); kind != "" {
			m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
		}
	}
	tsName, tm, ok := recTS(m, name)
	if !ok || info == nil {
		return base.Missing
	}
	cmeta := recCols(tm)
	rows := e.RecTsRows(info, tsName, cmeta)
	cols := base.Tuple{base.Tuple{"ссылка", "Ссылка", nil}, base.Tuple{"номерстроки", "НомерСтроки", base.Tuple{"xs:decimal"}}}
	for n, a := range cmeta.All() {
		cols = append(cols, base.Tuple{py.Lower(n), n, recTypesTuple(a.Types)})
	}
	recs := base.Tuple{}
	for i, r := range rows {
		vals := base.Tuple{ref, int64(i + 1)}
		for _, n := range cmeta.Keys() {
			vals = append(vals, dictGet(r, py.Lower(n)))
		}
		recs = append(recs, base.Tuple{vals, nil})
	}
	return e.Rt().NewColl("p:qres", base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(recs),
		"\x00totals", base.H(base.Tuple{})), 0, false)
}

// qJoinedTs – q_joined_ts: Колонка соединённой табличной части записи набора («ТЧ.Колонка», ТЧ соединена по ссылке с
// условием «ТЧ.Колонка = &П» в ПО): значение из первой строки записи, у которой условия выполнены, нет такой – NULL;
// _MISSING – не такая колонка.
func (e *Engine) qJoinedTs(shape DcsShape, expr string, ref *base.Ref, params *py.Dict[string, base.Value], st *base.State) base.Value {
	bits := strings.Split(expr, ".")
	var src base.Tuple
	if len(bits) == 2 {
		src, _ = shape.Sources.Get(bits[0])
	}
	info := e.recInfoGet(ref)
	if !(len(src) > 0 && src[0] == "meta" && recTup(src, 3) != "" && info.Len() > 0) {
		return base.Missing
	}
	kind, name, sub := recTup(src, 1), recTup(src, 2), recTup(src, 3)
	obj := recAs[string](dictGet(info, "obj"))
	if py.Lower(obj) != py.Lower(base.Get(base.RuKinds, kind, kind)+"."+name) {
		return base.Missing
	}
	tsName, tm, ok := recTS(e.metaRtOf(kind, name), sub)
	if !ok {
		tsName = sub
	}
	cols := recCols(tm)
	recReadsTs(e.recSetReads(obj), tsName, cols)
	var conds []recColsTest
	on, _ := shape.On.Get(bits[0])
	for _, x := range on {
		conds = append(conds, recColsTest{py.Lower(x[0]), e.qValues(recParam(params, x[1], base.U), st)})
	}
	for _, vals := range e.RecTsRows(info, sub, cols) {
		pass := true
		for _, c := range conds {
			if !e.recEqAny(dictGet(vals, c.c), c.xs) {
				pass = false
				break
			}
		}
		if pass {
			if x, ok := vals.Get(bits[1]); ok {
				return x
			}
			return base.NULL
		}
	}
	return base.NULL
}

// qSources – q_sources: Пример мастера: колонки запроса – поля источников (col_source; у регистра – с уточнением
// значениями перечислений из отбора ГДЕ Измерение = &Параметр) → ({колонка: источник}, rec_of(i) – запись i-й строки:
// ссылка из отбора по Ссылка (= &П или В (&П): «Псевдоним.Ссылка В (&Ссылки)» без колонки с тем же выражением –
// ЗначенияРеквизитовОбъектов), иначе None – запись по номеру).
func (e *Engine) qSources(shape DcsShape, params *py.Dict[string, base.Value], fixed map[string][]base.Value, exprs *py.Dict[string, string], st *base.State) (*py.Dict[string, base.Tuple], func(i int) any) {
	orig := py.NewDict[string, string]()
	for _, it := range shape.Items {
		orig.Set(py.Lower(it[0]), it[1])
	}
	main := shape.Src
	qual := [][2]string{}
	if len(main) > 0 && main[0] == "meta" && strings.HasSuffix(recTup(main, 1), "Register") {
		m := e.metaRtOf(recTup(main, 1), recTup(main, 2))
		var q [][2]string
		for _, x := range shape.Eq {
			v, _ := params.Get(py.Lower(x[1]))
			dim := ""
			if m != nil {
				last := py.Lower(metaRtLast(x[0], "."))
				for _, n := range m.Attrs.Keys() {
					if py.Lower(n) == last {
						dim = n
						break
					}
				}
			}
			if r, ok := v.(*base.Ref); ok && dim != "" && r.Kind == "enum" {
				q = append(q, [2]string{dim, e.EnumProper(r)})
			}
		}
		slices.SortStableFunc(q, func(a, b [2]string) int {
			if c := strings.Compare(a[0], b[0]); c != 0 {
				return c
			}
			return strings.Compare(a[1], b[1])
		})
		if q != nil {
			qual = q
		}
	}
	csrc := py.NewDict[string, base.Tuple]()
	for low, expr := range orig.All() {
		c := e.ColSource(shape, expr)
		if c == nil {
			continue
		}
		own := len(main) > 0 && main[0] == "meta" && recTup(c, 0) == recTup(main, 1) &&
			py.Lower(recTup(c, 1)) == py.Lower(recTup(main, 2))
		q := [][2]string{}
		if own {
			q = qual
		}
		t := base.Tuple{c[0], c[1], c[2], c[3], q}
		csrc.Set(low, append(t, c[5:]...))
	}
	refs, _ := e.qRefs(shape, params, fixed, exprs, st)
	allSample := len(refs) > 0
	for _, r := range refs {
		if x, ok := r.(*base.Ref); !ok || x.Kind != "sample" {
			allSample = false
			break
		}
	}
	if allSample {
		return csrc, func(i int) any {
			r := refs[i%len(refs)].(*base.Ref)
			return Key2{r.Type, r.Name}
		}
	}
	// запись регистра по данным сценария (ГДЕ Измерение = &Ссылка примера) – относится к ним
	for _, x := range shape.Eq {
		v, _ := params.Get(py.Lower(x[1]))
		if r, ok := v.(*base.Ref); ok && e.Scenario.Has(Key2{r.Type, r.Name}) {
			return csrc, func(int) any { return Key2{r.Type, r.Name} }
		}
	}
	return csrc, func(int) any { return nil }
}

// qRefs – q_refs: Ссылки записей запроса с отбором по Ссылка (= &П или В (&П)): колонка поля Ссылка из отбора или
// значения параметра отбора, по порядку записей; отбора нет – None (ok = false).
func (e *Engine) qRefs(shape DcsShape, params *py.Dict[string, base.Value], fixed map[string][]base.Value, exprs *py.Dict[string, string], st *base.State) ([]base.Value, bool) {
	for a, ex := range exprs.All() {
		if last := metaRtLast(ex, "."); (last == "ссылка" || last == "ref") && len(fixed[a]) > 0 {
			return fixed[a], true
		}
	}
	for _, x := range recEqIn(shape) {
		if last := py.Lower(metaRtLast(x[0], ".")); last == "ссылка" || last == "ref" {
			v, _ := params.Get(py.Lower(x[1]))
			if st != nil {
				return e.qValues(v, st), true
			}
			return []base.Value{v}, true
		}
	}
	return nil, false
}

// recWordRe – \w+ целиком.
var recWordRe = pyre.MustCompile(`\w+`, 0)

// qDeep – q_deep: Пример мастера: колонка записи с известной ссылкой – путь через реквизит-ссылку («Владелец.Валюта»,
// «Т.Статья.Вид») или стандартный «Владелец»: реквизит реквизита по цепочке (sample_attr; одна запись – одно значение,
// как её ни читай); _MISSING – не такая колонка.
func (e *Engine) qDeep(shape DcsShape, expr string, ref base.Value) base.Value {
	var bits []string
	for _, b := range strings.Split(py.Lower(expr), ".") {
		if b != "" {
			bits = append(bits, b)
		}
	}
	alias := py.Lower(shape.Alias)
	if len(bits) > 0 && bits[0] == alias {
		bits = bits[1:]
	} else if len(bits) > 0 && shape.Sources.Has(bits[0]) {
		return base.Missing // поле другого источника
	}
	r, ok := ref.(*base.Ref)
	if !ok || r.Kind != "sample" || len(bits) == 0 {
		return base.Missing
	}
	for _, b := range bits {
		if recWordRe.FullMatch(b) == nil {
			return base.Missing
		}
	}
	if len(bits) < 2 && base.Get(base.StdAlias, bits[0], bits[0]) != "владелец" {
		return base.Missing
	}
	var v base.Value = r
	for _, b := range bits {
		v = e.QAttr(v, b, false)
		if v == base.NULL || v == base.U {
			break
		}
	}
	return v
}

// EnumProper – enum_proper: Имя значения перечисления, как в конфигурации (Ref enum хранит его в нижнем регистре).
func (e *Engine) EnumProper(v *base.Ref) string {
	_, low, _ := strings.Cut(v.Type, ".")
	for _, x := range e.EnumList(e.MetaProper("Enum", low, low)) {
		if py.Lower(x[0]) == v.Name {
			return x[0]
		}
	}
	if p, ok := e.Pretty[Key2{v.Type, v.Name}]; ok {
		return p
	}
	return v.Name
}

// QLiteral – q_literal: Значение колонки-литерала запроса (dcs.shape "lits").
func (e *Engine) QLiteral(lit base.Tuple) base.Value {
	switch lit[0] {
	case "undef":
		return nil
	case "null":
		return base.NULL
	case "bool", "str":
		return lit[1]
	case "num":
		return base.Norm(lit[1])
	case "date":
		return &base.Date{S: recAs[string](lit[1])}
	case "empty":
		return base.EmptyValue([]string{"cfg:" + recTup(lit, 1) + "Ref." + recTup(lit, 2)})
	case "enum":
		pres := ""
		for _, v := range e.EnumList(recTup(lit, 1)) {
			if py.Lower(v[0]) == py.Lower(recTup(lit, 2)) {
				pres = v[1]
				break
			}
		}
		if pres == "" {
			pres = source.Humanize(recTup(lit, 2))
		}
		return &base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(recTup(lit, 1)), Name: py.Lower(recTup(lit, 2)),
			Pres: pres}
	}
	return base.U
}

// qOptional – q_optional: Колонка – необязательный реквизит источника запроса («Псевдоним.Реквизит» – реквизит объекта,
// его табличной части или регистра без проверки заполнения) → "true" (True); путь через пустую необязательную ссылку
// – "null"; иначе (обязательный, стандартный, выражение) – "" (None).
func (e *Engine) qOptional(shape DcsShape, expr string) string {
	bits := strings.Split(expr, ".")
	if len(bits) < 2 {
		return ""
	}
	if len(bits) > 2 {
		// путь через реквизит-ссылку: необязательная ссылка пуста – значение пути NULL
		if e.qOptional(shape, bits[0]+"."+bits[1]) == "true" {
			return "null"
		}
		return ""
	}
	src, _ := shape.Sources.Get(py.Lower(bits[0]))
	if len(src) == 0 || src[0] != "meta" {
		return ""
	}
	m := e.metaRtOf(recTup(src, 1), recTup(src, 2))
	if m == nil {
		return ""
	}
	attrs := m.Attrs
	if sub := recTup(src, 3); sub != "" {
		_, tm, _ := recTS(m, sub)
		attrs = recCols(tm)
	}
	var a *meta.Attr
	for n, x := range attrs.All() {
		if py.Lower(n) == py.Lower(bits[1]) {
			a = x
			break
		}
	}
	if a == nil || a.Role != "" && a.Role != "Attribute" {
		return ""
	}
	// ссылка объекта на объект того же вида (исправляемый документ, основание) в обычном документе пуста, даже
	// если проверка заполнения у реквизита есть (её решает код)
	own := "cfg:" + recTup(src, 1) + "Ref." + recTup(src, 2)
	if !a.Required || len(a.Types) == 1 && a.Types[0] == own {
		return "true"
	}
	return ""
}

// qGroups – q_groups: Записи по группировкам: первое поле ИТОГИ ПО – группы по значению (порядок первого появления), у
// группы – детальные записи.
func (e *Engine) qGroups(recs, cols base.Tuple, totals base.Tuple) base.Tuple {
	want := py.Lower(metaRtLast(recAs[string](totals[0]), "."))
	idx := -1
	for i, cx := range cols {
		if recAs[string](cx.(base.Tuple)[0]) == want {
			idx = i
			break
		}
	}
	if idx < 0 {
		return recs
	}
	type grp struct {
		vals base.Tuple
		kids base.Tuple
	}
	var order []base.Value
	var groups []*grp
	for _, rx := range recs {
		vals := rx.(base.Tuple)[0].(base.Tuple)
		key := vals[idx]
		// hit is None – и не нашли, и нашли группу со значением None (Python: такая запись – новая группа)
		var hit base.Value
		for _, g := range order {
			if e.recEqTrue(g, key) {
				hit = g
				break
			}
		}
		if hit == nil {
			order = append(order, key)
			groups = append(groups, &grp{vals, base.Tuple{}})
			hit = key
		}
		gi := 0
		for j, g := range order {
			if base.Is(g, hit) || e.recEqTrue(g, hit) {
				gi = j
				break
			}
		}
		groups[gi].kids = append(groups[gi].kids, base.Tuple{vals, nil})
	}
	out := base.Tuple{}
	for _, g := range groups {
		out = append(out, base.Tuple{g.vals, g.kids})
	}
	return out
}

// QSelect – q_select: Выборка: колонки, записи, позиция до первой; свойства – значения текущей записи.
func (e *Engine) QSelect(cols, recs base.Tuple) *base.Coll {
	d := base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(recs), "\x00pos", base.H(int64(-1)))
	for _, cx := range cols {
		c := cx.(base.Tuple)
		d.Set(recAs[string](c[0]), base.E(recAs[string](c[1]), nil))
	}
	return e.Rt().NewColl("p:qsel", d, 0, false)
}

// recColTd – описание типа выгруженной колонки результата. Обычная выборка допускает Null.
// Результат ПОМЕСТИТЬ сохраняет состав типов служебного счётчика или колонок временной таблицы.
func recColTd(types base.Value, nullable bool) *base.TypeDesc {
	td := smpTd(recTypes(types))
	if nullable && td != nil && !slices.Contains(td.Names, "null") {
		i := slices.IndexFunc(td.Names, func(name string) bool {
			return name != "булево" && name != "строка" && name != "дата"
		})
		if i < 0 {
			i = len(td.Names)
		}
		td.Names = slices.Insert(td.Names, i, "null")
	}
	return td
}

// qTree – q_tree: Выгрузить(ПоГруппировкам[СИерархией]) в примере мастера – ДеревоЗначений: записи верхнего уровня –
// строки дерева, записи группировки ИТОГИ ПО – её подчинённые строки; без ИТОГИ – все записи на верхнем уровне.
func (e *Engine) qTree(cols, recs base.Tuple) *base.Coll {
	rt := e.Rt()
	var vcols []base.Value
	for _, cx := range cols {
		c := cx.(base.Tuple)
		vcols = append(vcols, rt.VtCol(recAs[string](c[1]), recColTd(c[2], base.Ext), ""))
	}
	t := rt.Vtree(vcols)
	var put func(cont *base.Coll, items base.Tuple)
	put = func(cont *base.Coll, items base.Tuple) {
		rows := recHidden(cont.B.P(), "\x00rows").(*base.Coll)
		for _, it := range items {
			p := it.(base.Tuple)
			vals, _ := p[0].(base.Tuple)
			kids, _ := p[1].(base.Tuple)
			r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(cont)), 0, false)
			for j, cx := range cols {
				if j >= len(vals) {
					break
				}
				c := cx.(base.Tuple)
				r.B.P().Set(recAs[string](c[0]), base.E(recAs[string](c[1]), vals[j]))
			}
			rows.B.L().Append(r)
			if len(kids) > 0 {
				tp := t.B.P()
				colsE, _ := tp.Get("колонки")
				treeE, _ := tp.Get("\x00tree")
				pl := rt.Plist("vtrow", nil, false, false)
				sub := rt.NewColl("p:vt", base.PropsOf("колонки", colsE, "\x00rows", base.H(pl), "\x00tree", treeE,
					"\x00parent", base.H(r)), 0, false)
				r.B.P().Set("\x00kids", base.H(sub))
				put(sub, kids)
			}
		}
	}
	put(t, recs)
	return t
}

// qTable – q_table: Выгрузить: таблица значений (дерево – та же таблица, её Строки – она сама) с колонками запроса.
func (e *Engine) qTable(cols, recs base.Tuple, tree, nullable bool) *base.Coll {
	rt := e.Rt()
	var vcols []base.Value
	for _, cx := range cols {
		c := cx.(base.Tuple)
		vcols = append(vcols, rt.VtCol(recAs[string](c[1]), recColTd(c[2], nullable), ""))
	}
	vt := rt.Vt(vcols)
	rows := recHidden(vt.B.P(), "\x00rows").(*base.Coll)
	for _, it := range recs {
		vals, _ := it.(base.Tuple)[0].(base.Tuple)
		r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt)), 0, false)
		for j, cx := range cols {
			if j >= len(vals) {
				break
			}
			c := cx.(base.Tuple)
			r.B.P().Set(recAs[string](c[0]), base.E(recAs[string](c[1]), vals[j]))
		}
		rows.B.L().Append(r)
	}
	if tree {
		vt.B.P().Set("строки", base.E("Строки", vt))
	}
	return vt
}

// QMethod – q_method: РезультатЗапроса и ВыборкаИзРезультатаЗапроса в режиме примерных данных; выборка и выгрузка
// результата, посчитанного на допущениях (\x00assumed), – с той же отметкой.
func (e *Engine) QMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	got := e.qMethod_(c, key, v, st)
	if en, ok := st.R(c).P().Get("\x00assumed"); ok {
		if g, ok := got.(*base.Coll); ok && (g.Kind == "p:qsel" || g.Kind == "p:vt") {
			g.B.P().Set("\x00assumed", en)
		}
	}
	return got
}

// recPos – позиция выборки (\x00pos).
func recPos(x base.Value) int {
	switch p := x.(type) {
	case int64:
		return int(p)
	case int:
		return p
	}
	return -1
}

// qMethod_ – q_method_: тело q_method.
func (e *Engine) qMethod_(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	b := st.R(c)
	d := b.P()
	cols, _ := recHidden(d, "\x00cols").(base.Tuple)
	recs, _ := recHidden(d, "\x00recs").(base.Tuple)
	var x0 base.Value
	if len(v) > 0 {
		x0 = v[0]
	}
	sv, isSys := x0.(*base.SysVal)
	bygroups := isSys && (sv.Name == "погруппировкам" || sv.Name == "bygroups" || sv.Name == "погруппировкамсиерархией" ||
		sv.Name == "bygroupswithhierarchy")
	partial := d.Has("\x00partial") // известные записи и, может быть, ещё (q_part_rows)
	copyLin := func(sel *base.Coll) {
		for _, k := range []string{"\x00lin", "\x00qsrc"} {
			if en, ok := d.Get(k); ok {
				sel.B.P().Set(k, en)
			}
		}
	}
	isUnload := key == "выгрузить" || key == "unload"
	isSelect := key == "выбрать" || key == "select"
	if c.Kind == "p:qres" {
		nullable := base.Ext && !d.Has(qTempResultProp)
		totalsV := recHidden(d, "\x00totals")
		if spec, ok := totalsV.(*Dict); ok {
			// ИТОГИ по строкам (MECH platform): группировки – как у платформы (q_totals_tree)
			if !isSelect && !isUnload {
				if key == "пустой" || key == "isempty" {
					return len(recs) == 0
				}
				return base.U
			}
			// Выгрузить(ПоГруппировкам) – дерево значений группировок (в базе примера, q_tree)
			treeOk := bygroups && e.Track && e.BaseLive()
			if partial || bygroups && isUnload && !treeOk || len(v) > 0 && !isSys {
				return base.U // обход неизвестен – и записи выборки
			}
			var tree base.Tuple
			unknown := false
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(*base.NotKnown); ok {
							unknown = true
							return
						}
						panic(r)
					}
				}()
				order, _ := dictGet(spec, "order").([]QOrder)
				tree = e.QTotalsTree(spec, cols, recs, order)
			}()
			if unknown {
				return base.U
			}
			if bygroups {
				recs = tree
			} else {
				recs = qDirect(tree)
			}
			if isUnload {
				if bygroups {
					return e.qTree(cols, recs)
				}
				return e.qTable(cols, recs, false, nullable)
			}
			sel := e.QSelect(cols, recs)
			sel.B.P().Set("\x00tree", base.H(true))
			copyLin(sel)
			if e.Movements || e.Track {
				sel.B.P().Set("\x00owner", base.H(c)) // Выборка.Владелец()
			}
			return sel
		}
		totals, _ := totalsV.(base.Tuple)
		if isSelect {
			if partial && bygroups && len(totals) > 0 {
				return base.U
			}
			r := recs
			if bygroups && len(totals) > 0 {
				r = e.qGroups(recs, cols, totals)
			}
			sel := e.QSelect(cols, r)
			if partial {
				sel.B.P().Set("\x00partial", base.H(true))
			}
			copyLin(sel) // откуда значения колонок (режим движений)
			if e.Movements || e.Track {
				sel.B.P().Set("\x00owner", base.H(c)) // Выборка.Владелец()
			}
			return sel
		}
		if isUnload {
			if partial && bygroups {
				return base.U
			}
			if bygroups && e.Track {
				r := recs
				if len(totals) > 0 {
					r = e.qGroups(recs, cols, totals)
				}
				return e.qTree(cols, r)
			}
			vt := e.qTable(cols, recs, bygroups, nullable)
			if partial {
				base.VtRows(vt, nil).B.Partial = 1
			}
			copyLin(vt)
			return vt
		}
		if key == "пустой" || key == "isempty" {
			if len(recs) > 0 {
				return false
			}
			if partial {
				return base.U
			}
			return true
		}
		return base.U
	}
	pos := recPos(recHidden(d, "\x00pos"))
	switch key {
	case "получитьобъект", "getobject":
		if d.Has("\x00base") {
			// выборка менеджера, пока база примера создаётся: объект текущей записи базы (base_object)
			if 0 <= pos && pos < len(recs) {
				ref, _ := recs[pos].(base.Tuple)[0].(base.Tuple)[0].(*base.Ref)
				if bb, rec := e.BaseRec(ref); bb != nil || rec != nil {
					return e.BaseObject(bb, rec)
				}
			}
			return base.U
		}
	case "владелец", "owner":
		if en, ok := d.Get("\x00owner"); ok {
			return en.V
		}
	case "следующий", "next":
		if pos+1 >= len(recs) {
			if partial {
				if base.Ext {
					e.extSelUnknownRow(c, st) // поля – неизвестны: ext_sel_unknown_row.go
				}
				return base.U
			}
			if pos < len(recs) {
				st.W(c).P().Set("\x00pos", base.H(int64(len(recs))))
			}
			return false
		}
		e.qMove(c, pos+1, st)
		return true
	case "количество", "count":
		if partial {
			if len(recs) > 0 {
				return &base.AtLeast{N: len(recs)}
			}
			return base.U
		}
		return int64(len(recs))
	case "сбросить", "reset":
		e.qMove(c, -1, st)
		return nil
	case "выбрать", "select":
		var kids base.Tuple
		if 0 <= pos && pos < len(recs) {
			kids, _ = recs[pos].(base.Tuple)[1].(base.Tuple)
		}
		if !d.Has("\x00tree") {
			if kids == nil {
				kids = base.Tuple{}
			}
			return e.QSelect(cols, kids)
		}
		if len(v) > 0 && !isSys {
			return base.U
		}
		// подчинённые записи группировки результата с ИТОГИ: по группировкам – следующий уровень, обход Прямой –
		// и записи группировок ниже, и детальные, по порядку
		r := base.Tuple{}
		if len(kids) > 0 {
			if bygroups {
				r = kids
			} else {
				r = qDirect(kids)
			}
		}
		sel := e.QSelect(cols, r)
		sel.B.P().Set("\x00tree", base.H(true))
		copyLin(sel)
		return sel
	case "найтиследующий", "findnext":
		type cond struct {
			k string
			v base.Value
		}
		var conds []cond
		if xc, ok := x0.(*base.Coll); ok && (xc.Kind == "struct" || xc.Kind == "fstruct") {
			for k, en := range st.R(xc).P().All() {
				if !en.Implicit {
					conds = append(conds, cond{k, en.V})
				}
			}
		} else if len(v) > 1 {
			if s, ok := v[1].(string); ok {
				conds = []cond{{py.Lower(py.Strip(s)), x0}}
			}
		}
		var names []string
		for _, cx := range cols {
			names = append(names, recAs[string](cx.(base.Tuple)[0]))
		}
		for j := pos + 1; j < len(recs); j++ {
			row := recs[j].(base.Tuple)[0].(base.Tuple)
			all, unk := true, false
			for _, cd := range conds {
				var r base.Value = base.U
				if i := slices.Index(names, cd.k); i >= 0 {
					r = e.Rt().Eq1C(row[i], cd.v)
				}
				if r != true {
					all = false
				}
				if r != true && r != false {
					unk = true
				}
			}
			if all {
				e.qMove(c, j, st)
				return true
			}
			if unk {
				return base.U
			}
		}
		return false
	case "уровень", "level":
		return int64(0)
	}
	return base.U
}

// qMove – q_move: позиция выборки и значения текущей записи.
func (e *Engine) qMove(c *base.Coll, pos int, st *base.State) {
	b := st.W(c).P()
	cols, _ := recHidden(b, "\x00cols").(base.Tuple)
	recs, _ := recHidden(b, "\x00recs").(base.Tuple)
	b.Set("\x00pos", base.H(int64(pos)))
	var vals base.Tuple
	if 0 <= pos && pos < len(recs) {
		vals, _ = recs[pos].(base.Tuple)[0].(base.Tuple)
	} else {
		vals = make(base.Tuple, len(cols))
	}
	for j, cx := range cols {
		if j >= len(vals) {
			break
		}
		cc := cx.(base.Tuple)
		b.Set(recAs[string](cc[0]), base.E(recAs[string](cc[1]), vals[j]))
	}
}

// recExprCast – _EXPR_CAST.
var recExprCast = [][2]string{{"как число", "xs:decimal"}, {"as number", "xs:decimal"}, {"как дата", "xs:dateTime"},
	{"as date", "xs:dateTime"}, {"как строка", "xs:string"}, {"as string", "xs:string"},
	{"как булево", "xs:boolean"}, {"as boolean", "xs:boolean"}}

var (
	recAggRe   = pyre.MustCompile(`^(?:сумма|sum|количество|count|среднее|avg)\s*\(`, 0)
	recLitsRe  = pyre.MustCompile(`(?:тогда|then|иначе|else|,)\s*(\S+)`, 0)
	recNumRe   = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	recArithRe = pyre.MustCompile(`[*/]|\s[-+]\s`, 0)
)

// recExprType – _expr_type: Тип значения выражения колонки запроса (текст в нижнем регистре) по языку запросов:
// ВЫРАЗИТЬ(... КАК Тип), агрегаты СУММА / КОЛИЧЕСТВО, арифметика, литерал (в ЕСТЬNULL и ВЫБОР – второй аргумент и ветки)
// → «xs:...» | "" (None).
func recExprType(ex string) string {
	ex = py.Strip(ex)
	for _, x := range recExprCast {
		if strings.Contains(ex, x[0]) {
			return x[1]
		}
	}
	if recAggRe.Match(ex) != nil {
		return "xs:decimal"
	}
	for _, lit := range append(recLitsRe.FindAll(ex), ex) {
		lit = py.Strip(strings.TrimRight(lit, ")"))
		if recNumRe.FullMatch(lit) != nil {
			return "xs:decimal"
		}
		switch lit {
		case "истина", "ложь", "true", "false":
			return "xs:boolean"
		}
		if strings.HasPrefix(lit, "датавремя(") || strings.HasPrefix(lit, "datetime(") {
			return "xs:dateTime"
		}
	}
	if !strings.Contains(ex, `"`) && recArithRe.Search(ex) != nil {
		return "xs:decimal"
	}
	return ""
}
