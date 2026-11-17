// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/mxl_runtime.py
package rt

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Макеты и табличный документ (режим примерных данных). Что читает макет (разбор, области, параметры, оформление по
// макету), – mxl_runtime_tpl.go (слой mxl); здесь – объекты примера, цепочка операций документа и временное
// хранилище.

// mxlRuntimeState – поля раздела mxl_runtime, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type mxlRuntimeState struct{}

// MxlTemplate – mxl_template: Макет объекта (kind – вид метаданных, owner – имя объекта) или общий (kind
// "CommonTemplate") → ТабличныйДокумент-макет; не табличный или не найден – неизвестно.
func (e *Engine) MxlTemplate(kind string, owner, name base.Value) base.Value {
	return e.mxrTemplate(kind, owner, name)
}

// MxlValue – mxl_value: Значение параметра области на момент вывода → снимок для отрисовки (mxl): строка, число,
// булево, дата, Неопределено; неизвестное – mxl.UNKNOWN (в ячейке – примерное).
// Значение ячейки для mxl (как mxl.value_text).
func (e *Engine) MxlValue(v base.Value, st *base.State) any {
	return e.mxrValue(v, st)
}

// MxlAreaSet – mxl_area_set: Свойство ОбластиЯчеек: оформление (цвета, шрифт, рамки, выравнивание, текст, высота
// строки) – операция fmt в цепочку документа области; остальное (Имя, Расшифровка, Защита) на вид не влияет.
func (e *Engine) MxlAreaSet(area *base.Coll, key string, v base.Value, st *base.State) {
	e.mxrAreaSet(area, key, v, st)
}

// mxrMethod – mxl_method: методы ТабличногоДокумента.
func (e *Engine) mxrMethod(doc *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := mvArg0(v)
	switch key {
	case "получитьобласть", "getarea":
		return e.mxrGetArea(doc, v, st)
	case "вывести", "put":
		var level base.Value = int64(0)
		if len(v) > 1 && base.IsIntV(v[1]) {
			level = v[1]
		}
		return e.mxrOut(doc, "put", x0, level, st)
	case "присоединить", "join":
		return e.mxrOut(doc, "join", x0, int64(0), st)
	case "вывестигоризонтальныйразделительстраниц", "puthorizontalpagebreak":
		return e.mxrOp(doc, base.Tuple{"break"}, st, base.Missing, base.Missing, base.Missing)
	case "начатьгруппустрок", "startrowgroup":
		return e.mxrOp(doc, base.Tuple{"gstart"}, st, base.Missing, base.Missing, base.Missing)
	case "закончитьгруппустрок", "endrowgroup":
		return e.mxrOp(doc, base.Tuple{"gend"}, st, base.Missing, base.Missing, base.Missing)
	case "очистить", "clear":
		return e.mxrOp(doc, base.Tuple{"clear"}, st, int64(0), int64(0), nil)
	case "проверитьвывод", "checkput", "проверитьприсоединение", "checkattach":
		return true // влезает на страницу: разбивку на страницы лист не рисует
	case "область", "area":
		return e.mxrAreaOf(doc, v, st)
	case "вывестивертикальныйразделительстраниц", "putverticalpagebreak", "начатьавтогруппировкустрок",
		"startrowautogrouping", "закончитьавтогруппировкустрок", "endrowautogrouping", "начатьгруппуколонок",
		"startcolumngroup", "закончитьгруппуколонок", "endcolumngroup", "показать", "show", "записать", "write",
		"напечатать", "print", "установитьразмерстраницы", "свернуть":
		return nil
	case "вставитьобласть", "insertarea", "удалитьобласть", "deletearea", "прочитать", "read":
		st.W(doc).P().Set("\x00ops", base.H(base.U)) // как документ изменится – не моделируется
		return nil
	}
	return base.U
}

// mxrOp – mxl_op: Операция в цепочку документа (копирование при записи); документ неизвестен – не меняется. h, w, top
// – base.Missing: как у последнего звена.
func (e *Engine) mxrOp(doc *base.Coll, op base.Tuple, st *base.State, h, w, top base.Value) base.Value {
	ops, ok := base.Prop(doc, "\x00ops", nil, st).(*base.Ops)
	if !ok {
		return nil
	}
	if h == base.Missing {
		h = ops.H
	}
	if w == base.Missing {
		w = ops.W
	}
	if top == base.Missing {
		top = ops.Top
	}
	st.W(doc).P().Set("\x00ops", base.H(ops.Add(op, h, w, top)))
	return nil
}

// mxrRect – _prop(область, "\x00doc") и "\x00rect" ОбластиЯчеек: документ – коллекция, прямоугольник – не None.
func mxrRect(area *base.Coll, st *base.State) (*base.Coll, base.Value, bool) {
	doc, ok := base.Prop(area, "\x00doc", nil, st).(*base.Coll)
	rect := base.Prop(area, "\x00rect", nil, st)
	return doc, rect, ok && rect != nil
}

// mxrAreaMethod – mxl_area_method: Объединить, Обвести у ОбластиЯчеек – операция fmt в цепочку документа.
func (e *Engine) mxrAreaMethod(area *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	doc, rect, ok := mxrRect(area, st)
	if !ok {
		return nil
	}
	switch key {
	case "объединить", "merge":
		e.mxrOp(doc, base.Tuple{"fmt", rect, "merge", true}, st, base.Missing, base.Missing, base.Missing)
	case "обвести", "outline":
		lines := make(base.Tuple, 4)
		for i := range lines {
			if i < len(v) {
				if l, ok := v[i].(*base.Line); ok {
					lines[i] = base.Tuple{l.Width, l.Style, nil}
				}
			}
		}
		e.mxrOp(doc, base.Tuple{"fmt", rect, "outline", lines}, st, base.Missing, base.Missing, base.Missing)
	}
	return nil
}

// mxrParamsFill – mxl_params_fill: Параметры.Заполнить(Источник): одноимённые свойства структуры, выборки, строки
// таблицы, объекта, формы, примерной ссылки (реквизиты); источник неизвестен – все параметры неизвестны (в ячейке –
// примерные).
func (e *Engine) mxrParamsFill(pc *base.Coll, src base.Value, st *base.State) {
	var names []string
	for k, en := range mvProps(st.R(pc)).All() {
		if !en.Implicit {
			names = append(names, k)
		}
	}
	got := py.NewDict[string, base.Value]()
	sc, isColl := src.(*base.Coll)
	var sp *base.Props
	if isColl {
		sp = st.R(sc).P()
	}
	switch s := src.(type) {
	case *base.Coll:
		if sp == nil || !(s.Kind == "struct" || s.Kind == "fstruct" || strings.HasPrefix(s.Kind, "p:")) {
			mxrAllU(got, names)
			break
		}
		for _, k := range names {
			if en, ok := sp.Get(k); ok && !en.Implicit {
				got.Set(k, en.V)
			}
		}
		if st.R(s).Partial != 0 && s.Kind != "p:qsel" {
			for _, k := range names {
				if !got.Has(k) {
					got.Set(k, base.U)
				}
			}
		}
	case *base.Sp:
		if s.Kind != "obj" && s.Kind != "form" {
			mxrAllU(got, names)
			break
		}
		d := st.Obj
		if s.Kind == "form" {
			d = st.Mod
		}
		for _, k := range names {
			if x, ok := d.Get(k); ok {
				got.Set(k, x)
			}
		}
	case *base.Ref:
		if s.Kind != "sample" {
			mxrAllU(got, names)
			break
		}
		for _, k := range names {
			if x := e.SampleAttr(s, k, k); x != base.U {
				got.Set(k, x)
			}
		}
	default:
		mxrAllU(got, names)
	}
	if got.Len() > 0 {
		b := st.W(pc)
		for k, x := range got.All() {
			en, _ := b.P().Get(k)
			b.P().Set(k, base.Entry{Name: en.Name, V: x})
		}
	}
}

// mxrAllU – {k: U for k in names}.
func mxrAllU(got *py.Dict[string, base.Value], names []string) {
	for _, k := range names {
		got.Set(k, base.U)
	}
}

// MxlSheets – mxl_sheets: Табличные документы в реквизитах формы после исполнения → {реквизит в нижнем регистре:
// (операции, число расхождений путей, фиксация {"top", "left"} – ФиксацияСверху / ФиксацияСлева, если код их поставил)
// | None – документ неизвестен}.
// Кортеж – []any{операции []base.Value, расхождения int64, фиксация *Dict}; макеты и области макетов – не результат.
func (e *Engine) MxlSheets(st *base.State) *py.Dict[string, any] {
	out := py.NewDict[string, any]()
	for k, x := range st.Mod.All() {
		if c, ok := x.(*base.Coll); ok && c.Kind == "p:mxl" {
			ops := base.Prop(c, "\x00ops", nil, st)
			if base.Prop(c, "\x00src", nil, st) != nil {
				continue
			}
			fix := NewDict()
			for _, p := range [][2]string{{"top", "фиксациясверху"}, {"left", "фиксацияслева"}} {
				v := base.Prop(c, p[1], int64(0), st)
				if base.Num(v) && py.Gt(base.Plain(v), int64(0)) {
					fix.Set(p[0], py.ToInt(base.Plain(v)))
				}
			}
			if o, ok := ops.(*base.Ops); ok {
				out.Set(k, []any{o.Items(), int64(o.Forks), fix})
			} else {
				out.Set(k, nil)
			}
		} else if x == base.U {
			if a, ok := e.Form.Attrs.Get(k); ok && slices.Equal(a.Types, []string{"mxl:SpreadsheetDocument"}) {
				out.Set(k, nil)
			}
		}
	}
	return out
}

// SampleMember – sample_member: Свойства объектов режима примерных данных; _MISSING – обычное чтение свойства тела.
// base.Missing – не свойство объекта примера.
func (e *Engine) SampleMember(v base.Value, key, text string, st *base.State) base.Value {
	c := v.(*base.Coll)
	switch {
	case c.Kind == "p:mxl":
		return e.mxrMember(c, key, text, st)
	case c.Kind == "p:mxlareas":
		return e.mxrAreasGet(c, text, st)
	case c.Kind == "p:mxlarea":
		rect := base.Prop(c, "\x00rect", nil, st)
		if key == "имя" || key == "name" {
			return base.Prop(c, "\x00name", "", st)
		}
		i := -1
		switch key {
		case "верх", "top":
			i = 0
		case "лево", "left":
			i = 1
		case "низ", "bottom":
			i = 2
		case "право", "right":
			i = 3
		}
		if i >= 0 && rect != nil {
			t, ok := rect.(base.Tuple)
			if !ok {
				py.Throw("TypeError", "'"+base.PyTypeName(rect)+"' object is not subscriptable")
			}
			if x := t[i]; base.IsIntV(x) {
				return py.Add(base.Plain(x), int64(1))
			}
			return base.U
		}
		return base.U
	case c.Kind == "p:qres" && (key == "колонки" || key == "columns"):
		cols := base.Prop(c, "\x00cols", base.Tuple{}, st)
		t, ok := cols.(base.Tuple)
		if !ok {
			py.Throw("TypeError", "'"+base.PyTypeName(cols)+"' object is not iterable")
		}
		rt := e.Rt()
		items := make([]base.Value, 0, len(t))
		for _, x := range t {
			col := x.(base.Tuple)
			name, _ := col[1].(string)
			var td *base.TypeDesc
			if types, ok := col[2].(base.Tuple); ok && len(types) > 0 {
				names := make([]string, len(types))
				for i, s := range types {
					names[i], _ = s.(string)
				}
				td, _ = base.Td(names).(*base.TypeDesc)
			}
			items = append(items, rt.VtCol(name, td, ""))
		}
		return rt.Plist("vtcol", items, false, false)
	}
	return base.Missing
}

// SampleMethod – sample_method.
func (e *Engine) SampleMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := mvArg0(v)
	switch c.Kind {
	case "p:mxl":
		return e.mxrMethod(c, key, v, st)
	case "p:mxlarea":
		return e.mxrAreaMethod(c, key, v, st)
	case "p:mxlareas":
		if key == "найти" || key == "find" {
			return e.mxrAreasGet(c, x0, st)
		}
		return base.U
	case "p:mxlparams":
		if key == "заполнить" || key == "fill" {
			e.mxrParamsFill(c, x0, st)
			return nil
		}
		return base.U
	case "p:qres", "p:qsel":
		return e.QMethod(c, key, v, st)
	case "p:vstore":
		if key == "получить" || key == "get" {
			// хранилище, которое создал код (пример мастера), – его значение
			if en, ok := mvProps(st.R(c)).Get("\x00value"); ok {
				return e.Deep(en.V, st, nil)
			}
			return nil
		}
		return base.U
	case "p:recmgr":
		if key == "записать" || key == "write" {
			e.RegWrite(c, st)
			return nil
		}
		return base.U
	case "p:recobj":
		return e.RecobjMethod(c, key, v, st)
	case "p:dctplcomposer", "p:dcproc", "p:dcoutvc", "p:dcouttd":
		return e.DcMethod(c, key, v, st)
	}
	return base.U
}

// SampleCall – sample_call: Функции глобального контекста и платформенные методы модуля в режиме примерных данных;
// _MISSING – как без режима.
func (e *Engine) SampleCall(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State) base.Value {
	switch {
	case e.Track && (key == "открытьформу" || key == "openform") && truthy(dictGet(e.Sample, "open_form")):
		// пример мастера: форма, которую открыл код (выбор типа, свойства измерения), – вложенный прогон после
		// обработчика: как у платформы, ОткрытьФорму не ждёт закрытия, оповещение о закрытии – потом
		v := e.Args(a, st)
		if len(v) > 0 {
			if s, ok := v[0].(string); ok {
				var params, notify base.Value
				if len(v) > 1 {
					params = v[1]
				}
				name := e.FormObtained(s, params, st)
				if len(v) > 6 {
					notify = v[6]
				}
				e.PendingForms = append(e.PendingForms, PendingForm{Name: name, Params: base.PlainOut(params, st),
					Notify: notify})
			}
		}
		return base.U
	case e.Track && (key == "закрыть" || key == "close") && ctx.Kind == "form":
		v := e.Args(a, st)
		var x base.Value
		if len(v) > 0 {
			x = base.PlainOut(v[0], st)
		}
		e.Closed = &base.Tuple{x} // результат закрытия вложенной формы
		return nil
	case e.Track && (key == "записать" || key == "write") && ctx.Kind == "form":
		return e.FormMethod(key, e.Args(a, st), st) // Записать() формы – запись из формы
	case (key == "получитьмакет" || key == "gettemplate") && (ctx.Kind == "object" || ctx.Kind == "manager") &&
		ctx.Obj != "":
		v := e.Args(a, st)
		return e.MxlTemplate(ctx.Type, ctx.Obj, mvArg0(v))
	case key == "получитьобщиймакет" || key == "getcommontemplate":
		v := e.Args(a, st)
		name := mvArg0(v)
		if sp, ok := name.(*base.Sp); ok && sp.Kind == "meta" {
			name = sp.Name[strings.LastIndex(sp.Name, ".")+1:]
		}
		return e.MxlTemplate("CommonTemplate", nil, name)
	case key == "подключитьобработчикожидания" || key == "attachidlehandler":
		v := e.Args(a, st)
		if len(v) > 2 && v[2] == true {
			if s, ok := v[0].(string); ok {
				e.IdleProcs = append(e.IdleProcs, py.Lower(s))
			}
		}
		return nil
	case key == "проверитьзаполнение" || key == "checkfilling":
		e.Args(a, st)
		return true
	case e.Track && base.TempStorage.Has(key):
		op, _ := base.TempStorage.Get(key)
		return e.TempStorage(op, e.Args(a, st), st)
	case e.Track && (key == "строкасоединенияинформационнойбазы" || key == "infobaseconnectionstring"):
		// пример исполняется одним процессом, как файловая база: длительные операции – сразу, без фонового задания
		e.Args(a, st)
		return `File="C:\Base";`
	case key == "формат" || key == "format":
		v := e.Args(a, st)
		var x, f base.Value
		if len(v) > 0 {
			x = v[0]
		}
		if len(v) > 1 {
			f = v[1]
		}
		fs, _ := f.(string)
		_, isBool := x.(bool)
		if base.Num(x) && !isBool && fs != "" && fmtFdRe.Search(fs) == nil && !py.IsInteger(py.ToFloat(base.Plain(x))) {
			// без ЧДЦ дробная часть – сколько есть, как у платформы (до 6 знаков, как число без формата), а не
			// два знака ячейки отчёта: ERP подставляет коэффициент в текст запроса Формат(..., "ЧРД=.; ЧГ=0")
			fx := math.Abs(py.ToFloat(base.Plain(x)))
			if math.IsInf(fx, 0) || math.IsNaN(fx) {
				py.Throw("IndexError", "list index out of range") // f"{inf:.6f}" – «inf», дробной части нет
			}
			_, frac, _ := strings.Cut(strings.TrimRight(strconv.FormatFloat(fx, 'f', 6, 64), "0"), ".")
			fs += "; ЧДЦ=" + strconv.Itoa(len(frac))
		}
		if d, ok := x.(*base.Date); isBool || base.Num(x) || ok && d.S != base.EmptyDate.S {
			return e.mxrFormat(x, fs, st)
		}
		return base.U
	}
	return base.Missing
}

// TempPlain – temp_plain: Временное хранилище сеанса копией (_plain_out) – для формы, которую открывает эта: {адрес:
// значение}.
func (e *Engine) TempPlain(st *base.State) *py.Dict[string, base.Value] {
	out := py.NewDict[string, base.Value]()
	box, ok := mvVar(st.Mod, "\x00tmp", nil).(*base.Coll)
	if !ok {
		return out
	}
	m := st.R(box).M()
	for i, a := range m.Keys() {
		s, _ := a.(string)
		out.Set(s, base.PlainOut(m.Values()[i], st))
	}
	return out
}

// TempStorage – temp_storage: Временное хранилище в режиме примерных данных: Поместить – значение по адресу (адрес
// передан – в него, иначе новый «e1cib/tempstorage/N»), Получить – значение (нет – Неопределено), Это адрес – по виду
// строки, Удалить.
func (e *Engine) TempStorage(op string, v []base.Value, st *base.State) base.Value {
	box, ok := mvVar(st.Mod, "\x00tmp", nil).(*base.Coll)
	if !ok {
		box = e.Rt().Empty("map")
		st.Put(st.Mod, "\x00tmp", box)
	}
	x0 := mvArg0(v)
	var addr base.Value
	if len(v) > 1 {
		addr = v[1]
	}
	if op == "put" {
		s, isStr := addr.(string)
		if !isStr || !strings.HasPrefix(s, base.TmpPrefix) {
			s = base.TmpPrefix + py.Str(e.Rt().NextUID())
		}
		st.W(box).M().Set(s, x0)
		e.TmpPut.Add(s) // вложенная форма отдаёт записанное открывшей её (хранилище – на сеанс)
		return s
	}
	if op == "is" {
		if x0 == base.U {
			return base.U
		}
		s, isStr := x0.(string)
		return isStr && strings.HasPrefix(s, base.TmpPrefix)
	}
	s, isStr := x0.(string)
	if !isStr {
		return base.U
	}
	if op == "del" {
		st.W(box).M().Delete(s)
		return nil
	}
	if x, ok := st.R(box).M().Get(s); ok {
		return x
	}
	if strings.HasPrefix(s, base.TmpPrefix) {
		return nil
	}
	return base.U
}

var fmtFdRe = pyre.MustCompile(`(?:ЧДЦ|NFD)\s*=`, pyre.I)
