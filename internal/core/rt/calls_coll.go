// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/calls.py
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Методы коллекций и объектов платформы (coll_method, p_method и их помощники).

// callsPyStr – str(x) Python значения, которое сравнивают как имя (str(_prop(...) or "")).
func callsPyStr(x base.Value) string {
	switch y := x.(type) {
	case string:
		return y
	case nil:
		return "None"
	}
	if x == base.U {
		return "?"
	}
	return base.Repr(x)
}

// callsOrEmpty – x or "": ложное значение – пустая строка.
func callsOrEmpty(x base.Value) base.Value {
	if !truthy(x) {
		return ""
	}
	return x
}

// callsVtOf – st.r(row).d["\x00vt"][1]: таблица строки (нет – KeyError, как у Python).
func callsVtOf(row *base.Coll, st *base.State) base.Value {
	en, ok := st.R(row).P().Get("\x00vt")
	if !ok {
		py.Throw("KeyError", py.ReprStr("\x00vt"))
	}
	return en.V
}

// callsName – x0 if str else x0.path if DcsField else None.
func callsName(x base.Value) (string, bool) {
	switch y := x.(type) {
	case string:
		return y, true
	case *base.DcsField:
		return y.Path, true
	}
	return "", false
}

// callsPropName – _prop(e, "имя", st=st).lower(), если строка.
func callsPropName(x base.Value, st *base.State) (string, bool) {
	s, ok := base.Prop(x, "имя", base.U, st).(string)
	return py.Lower(s), ok
}

// callsInsert – d.insert(i, x) при 0 <= i <= len(d).
func callsInsert(l *base.List, i int, x base.Value) {
	l.V = append(l.V[:i], append([]base.Value{x}, l.V[i:]...)...)
}

// callsPop – d.pop(i) при 0 <= i < len(d).
func callsPop(l *base.List, i int) base.Value {
	x := l.V[i]
	l.V = append(l.V[:i:i], l.V[i+1:]...)
	return x
}

// collMethod0 – coll_method без потока данных (тело метода Python).
func (e *Engine) collMethod0(c *base.Coll, key string, a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	e.Rt().Tok = st.Tok
	kind := c.Kind
	isMsg := key == "сообщить" || key == "message"
	isExec := key == "выполнить" || key == "execute"
	query := func() bool { return kind == "?" && callsHas(st.R(c), "\x00query") }
	if kind == "?" && isMsg && callsHas(st.R(c), "\x00msg") {
		e.Messages++ // СообщениеПользователю.Сообщить() (ПолучитьСообщенияПользователю)
	}
	if kind == "?" && base.QueryRun[key] && callsHas(st.R(c), "\x00query") && e.Journal != JournalOff {
		e.QuerySeen(c, st)
	}
	if e.Trace != nil {
		if kind == "?" {
			d := st.R(c)
			if base.QueryRun[key] && callsHas(d, "\x00query") {
				e.Trace.Query(callsEntry(d, "текст", nil), e.QParams(c, st), e.CurLine)
			} else if isMsg && callsHas(d, "\x00msg") {
				var field OptStr
				if s, ok := callsEntry(d, "поле", nil).(string); ok {
					field = OptStr{s, true}
				}
				e.Trace.Message("СообщениеПользователю", callsEntry(d, "текст", nil), field, 0, "")
			}
		} else if _, ok := e.Trace.Lists[c.UID]; kind == "p:list:vl" && ok {
			e.Trace.ChoiceList(c.UID, key, v) // список выбора элемента меняет код
		}
	}
	if kind == "p:ibsession" {
		// клиентский сеанс сценария формы (ПолучитьТекущийСеансИнформационнойБазы): фонового задания у него нет;
		// внутри задания примера (bgRun) – это задание
		if key == "получитьфоновоезадание" || key == "getbackgroundjob" {
			return e.bgNow
		}
		return base.U
	}
	if kind == "p:constset" {
		return e.constsetMethod(c, key, st)
	}
	if kind == "p:bgjob" {
		return e.bgjobMethod(c, key, v, st)
	}
	if base.Ext && base.QueryRun[key] && query() {
		e.extQuerySyntax(c, st) // сверх оракула: текст, который платформа не разберёт (ext_query_syntax.go)
		e.extQueryParams(c, st) // и параметр текста без значения (ext_query_params.go)
	}
	if isExec && query() {
		if got := e.QUnwritten(c, st); got != nil { // отбор по ссылке незаписанного объекта: записей нет
			return got
		}
	}
	if truthy(e.Sample) && base.QueryRun[key] && query() {
		if got := e.QExec(c, key, st); got != nil { // примерные записи по тексту запроса
			return got
		}
	}
	if base.QueryRun[key] && query() {
		if got := e.QByRows(c, key, st); got != nil { // пакет только по известным строкам (таблицы-параметры)
			return got
		}
		e.MovTempsLost(c, st) // режим движений: таблицы, которые пакет поместил, неизвестны
	}
	if base.QueryRun[key] && !isExec && query() {
		if got := e.QBatch(c, key, st); got != nil { // ВыполнитьПакет: результатов – по числу запросов в тексте
			return got
		}
	}
	if kind == "?" && (isExec || key == "выбрать" || key == "select") && len(v) == 0 {
		// результат запроса и его выборка: строки неизвестны, колонки – из текста запроса (QueryColumns)
		d := st.R(c)
		hasQ, hasC := callsHas(d, "\x00query"), callsHas(d, "\x00cols")
		var cols base.Value
		if !hasQ {
			cols = callsEntry(d, "\x00cols", nil)
		} else if isExec {
			if qc := base.QueryColumns(callsEntry(d, "текст", nil)); qc != nil {
				t := make(base.Tuple, len(qc))
				for i, s := range qc {
					t[i] = s
				}
				cols = t
			}
		}
		if hasQ || hasC {
			res := e.Rt().Empty("?")
			if t, ok := cols.(base.Tuple); ok && len(t) > 0 {
				res.B.P().Set("\x00cols", base.H(t))
			}
			if en, ok := d.P().Get("\x00lin"); ok {
				res.B.P().Set("\x00lin", en)
			}
			return res
		}
	}
	if strings.HasPrefix(kind, "p:") {
		return e.PMethod(c, key, v, st)
	}
	switch kind {
	case "struct", "fstruct", "?":
		return e.callsStructMethod(c, key, a, v, st)
	case "array", "farray":
		return e.callsArrayMethod(c, key, v, st)
	case "map", "fmap":
		return e.callsMapMethod(c, key, v, st)
	}
	return base.U
}

// callsStructMethod – Структура (и объект неизвестного вида «?»): Вставить, Свойство, Удалить, Количество, Очистить;
// у запроса – УстановитьПараметр.
func (e *Engine) callsStructMethod(c *base.Coll, key string, a []bsl.Expr, v []base.Value, st *base.State) base.Value {
	kind, x0 := c.Kind, callsArg(v, 0, base.U)
	s, isStr := x0.(string)
	low := e.Rt().LowerKey(s)
	if (key == "вставить" || key == "insert") && kind != "fstruct" {
		if isStr {
			b := st.W(c)
			b.P().Set(low, base.E(s, callsArg(v, 1, nil)))
			b.SL = b.SL || kind == "?"
			base.KnownKeySet(b, low)
			if e.PressLogging() {
				en, _ := b.P().Get(low)
				e.pressLog("inserts", NewDict("uid", c.UID, "key", s, "v", e.ValueText(en.V, st)))
			}
		} else if callsHas(st.R(c), base.Absent) {
			// ключ неизвестен, но в этой ветке его в структуре нет (Engine.refine по Свойство): новый ключ, известные –
			// как были
			b := st.W(c)
			b.P().Delete(base.Absent)
			base.UnknownKeys(b)
		} else {
			e.HavocColl(c, NewSet[int64](), st)
		}
		return nil
	}
	if key == "свойство" || key == "property" {
		b := st.R(c)
		var en base.Entry
		ok := false
		if isStr {
			en, ok = b.P().Get(low)
		}
		var res, val base.Value
		switch {
		case ok && !en.Implicit:
			res, val = true, en.V
		case !isStr || base.MayHave(b, low):
			res, val = base.U, base.U
		default:
			res, val = false, nil
		}
		if len(a) > 1 && a[1] != nil {
			e.Assign(a[1], val, st, 0)
		}
		return res
	}
	if (key == "удалить" || key == "delete") && kind != "fstruct" {
		if isStr {
			b := st.R(c)
			if callsHas(b, low) || b.Mk.Len() > 0 && b.Mk.Has(low) {
				b = st.W(c)
				b.P().Delete(low)
				base.KnownKeySet(b, low)
			}
		} else {
			e.HavocColl(c, NewSet[int64](), st)
		}
		return nil
	}
	if key == "количество" || key == "count" {
		b := st.R(c)
		n := 0
		for _, en := range b.P().Values() {
			if !en.Implicit {
				n++
			}
		}
		return base.Count(n, b.Partial != 0)
	}
	if (key == "очистить" || key == "clear") && kind != "fstruct" {
		b := st.W(c)
		b.D, b.Partial, b.Mk, b.Mv = base.NewProps(), 0, nil, nil
		return nil
	}
	if kind == "?" && (key == "установитьпараметр" || key == "setparameter") && callsHas(st.R(c), "\x00query") {
		v1 := callsArg(v, 1, nil)
		if isStr {
			// и вне примера мастера: запрос по известным строкам (таблица-параметр) исполняется (q_by_rows)
			st.W(c).P().Set("\x00p:"+low, base.Entry{Name: s, V: v1, Implicit: true})
			e.QParamsPut(c, s, v1, st)
		}
		if base.Ext {
			e.extQParamSet(c, isStr, low) // параметр поставлен: ext_query_params.go
		}
		if r, ok := v1.(*base.Ref); ok && !truthy(e.Sample) && isStr && len(v) > 1 && (r.New || r.Born) {
			// ссылка незаписанного или созданного в прогоне объекта: q_unwritten
			st.W(c).P().Set("\x00new:"+low, base.H(r))
		}
		if e.Movements && e.MovPosting {
			e.MovLinParam(c, a, v, st) // откуда значение параметра (режим движений)
		}
		return nil // параметр запроса: переданное не меняется
	}
	if kind == "?" && (key == "выгрузить" || key == "unload") &&
		(callsHas(st.R(c), "\x00lin") || callsHas(st.R(c), "\x00qsrc")) {
		res := e.Rt().Empty("?") // таблица из неизвестного результата: строки неизвестны, откуда колонки – известно
		for _, k := range []string{"\x00lin", "\x00qsrc"} {
			if en, ok := st.R(c).P().Get(k); ok {
				res.B.P().Set(k, en)
			}
		}
		return res
	}
	if kind == "?" {
		for i, x := range a {
			if i < len(v) && x != nil {
				e.Havoc(x, v[i], st)
			}
		}
		return e.Rt().Empty("?")
	}
	return base.U
}

// callsArrayMethod – Массив и ФиксированныйМассив.
func (e *Engine) callsArrayMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	mutable, x0 := c.Kind == "array", callsArg(v, 0, base.U)
	switch {
	case (key == "добавить" || key == "add") && mutable:
		st.W(c).L().Append(callsArg(v, 0, nil))
		return nil
	case key == "количество" || key == "count":
		b := st.R(c)
		if b.Partial == base.MB && b.Mk.Len() > 0 {
			return base.Count(len(callsList(b))-b.Mk.Len(), true) // элементы «может быть» – не наверняка
		}
		return base.Count(len(callsList(b)), b.Partial != 0)
	case key == "вграница" || key == "ubound":
		b := st.R(c)
		if b.Partial != 0 {
			return base.U
		}
		return int64(len(callsList(b)) - 1)
	case key == "найти" || key == "find":
		b := st.R(c)
		mb := e.Rt().Mech.Maybe && b.Partial == base.MB && b.Mk.Len() > 0
		for i, x := range callsList(b) {
			r := e.Rt().Eq1C(x, x0)
			if r != false {
				// у массива с элементами «может быть»: найден на месте после них – номер неизвестен
				if r == true && !(mb && i >= b.Mk.MinInt()) {
					return int64(i)
				}
				return base.U
			}
		}
		if b.Partial != 0 && !mb {
			return base.U
		}
		return nil // «может быть» перечислены все: нет среди них – нет
	case key == "получить" || key == "get":
		return e.Index(c, x0, st)
	case mutable && (key == "вставить" || key == "insert" || key == "установить" || key == "set" ||
		key == "удалить" || key == "delete"):
		b := st.R(c)
		n := len(callsList(b))
		if i, ok := callsInt(x0); ok && 0 <= i && i <= n && b.Partial == 0 {
			if key == "вставить" || key == "insert" {
				callsInsert(st.W(c).L(), i, callsArg(v, 1, nil))
			} else if i < n {
				if key == "установить" || key == "set" {
					st.W(c).L().V[i] = callsArg(v, 1, nil)
				} else {
					callsPop(st.W(c).L(), i)
				}
			}
		} else {
			e.HavocColl(c, NewSet[int64](), st)
		}
		return nil
	case (key == "очистить" || key == "clear") && mutable:
		if e.ClearWatch != nil {
			if _, ok := e.ClearWatch[c.UID]; ok {
				// проверка «как при проведении» (posting_check): список проверяемых, который код проверил сам и
				// очищает, чтобы платформа не проверяла второй раз, – то, что проверено
				b := st.R(c)
				e.ClearWatch[c.UID] = append(e.ClearWatch[c.UID],
					ClearSnap{append([]base.Value(nil), callsList(b)...), b.Partial != 0})
			}
		}
		b := st.W(c)
		b.D, b.Partial, b.Mk = &base.List{}, 0, nil
	}
	return base.U
}

// callsMapMethod – Соответствие и ФиксированноеСоответствие.
func (e *Engine) callsMapMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	mutable, x0 := c.Kind == "map", callsArg(v, 0, base.U)
	switch {
	case (key == "вставить" || key == "insert") && mutable:
		if extMapKey(x0) { // (base.Ext) и Неопределено – ext_map_undef_key.go
			b := st.W(c)
			b.M().Set(x0, callsArg(v, 1, nil))
			base.KnownKeySet(b, x0)
		} else {
			e.HavocColl(c, NewSet[int64](), st)
		}
		return nil
	case key == "получить" || key == "get":
		return e.Index(c, x0, st)
	case key == "количество" || key == "count":
		b := st.R(c)
		return base.Count(b.D.Len(), b.Partial != 0)
	}
	if (key == "удалить" || key == "delete") && mutable {
		if extMapKey(x0) {
			b := st.R(c)
			if b.M().Has(x0) || b.Mk.Len() > 0 && b.Mk.Has(x0) {
				b = st.W(c)
				b.M().Delete(x0)
				base.KnownKeySet(b, x0)
			}
		} else {
			e.HavocColl(c, NewSet[int64](), st)
		}
	}
	if (key == "очистить" || key == "clear") && mutable {
		b := st.W(c)
		b.D, b.Partial, b.Mk, b.Mv = base.NewVMap(), 0, nil, nil
	}
	if mutable {
		return nil
	}
	return base.U
}

// pMethod0 – CallsMixin.p_method: Методы объектов платформы: таблица значений, коллекции элементов оформления, полей, отбора,
// списка значений; оформление; табличный документ и результат запроса (режим примерных данных).
func (e *Engine) pMethod0(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := callsArg(v, 0, base.U)
	k := c.Kind
	switch {
	case base.SampleKinds[k]:
		return e.SampleMethod(c, key, v, st)
	case k == "p:vt":
		return e.VtMethod(c, key, v, st)
	case k == "p:rxresult" && (key == "получитьгруппы" || key == "getgroups"):
		out := []base.Value{}
		if en, ok := st.R(c).P().Get("\x00groups"); ok {
			out = append(out, en.V.(base.Tuple)...)
		}
		return e.Rt().NewColl("array", &base.List{V: out}, 0, false)
	case k == "p:vtrow" && (e.Track || base.Ext && base.FormTree(c, st)) && base.InTree(callsVtOf(c, st), st) != nil:
		return e.TreeRowMethod(c, key, v, st) // (base.Ext) и строка дерева формы – ext_form_rows.go
	case k == "p:vtrow" && (key == "владелец" || key == "owner"):
		return callsVtOf(c, st) // СтрокаТаблицыЗначений.Владелец() – сама таблица
	case k == "p:vtrow" && (key == "получитьидентификатор" || key == "getid") &&
		callsHas(st.R(callsVtOf(c, st).(*base.Coll)), "\x00ts"):
		return e.TsRowId(c, st) // строка табличной части в данных формы
	case k == "p:composer":
		return e.ComposerMethod(c, key, v, st)
	case base.ItemsKinds[k]:
		return e.ItemsCollMethod(c, key, v, st)
	case k == "p:dcavailfields" || k == "p:dcavailparams" || k == "p:dcavailoutparams":
		return e.AvailMethod(c, key, v, st)
	case k == "p:recset":
		return e.RecsetMethod(c, key, v, st)
	case k == "p:recfilter" || k == "p:recfilteritem":
		return e.RecfilterMethod(c, key, v, st)
	case k == "p:regrecs":
		return e.RegrecsMethod(c, key, v, st)
	case k == "p:tempmgr" || k == "p:temptables":
		return e.TempmgrMethod(c, key, v, st)
	case k == "p:list:param" && (key == "найти" || key == "find"):
		return e.FindParam(c, x0, st)
	case k == "p:usersettings" && (key == "получитьосновныенастройкипоидентификаторупользовательскойнастройки" ||
		key == "getmainsettingsbyusersettingid"):
		return e.MainSettings(c, x0, st)
	case k == "p:formcmds":
		return e.FormCmdsMethod(c, key, v, st)
	case k == "p:hash":
		return e.callsHashMethod(c, key, x0, st)
	case k == "p:xmlw" || k == "p:xmlr":
		// ЗаписьXML: строка – после записи значения сериализатором (XmlText); другие записи – текст неизвестен.
		// ЧтениеXML: строка, из которой читает сериализатор
		d := st.W(c).P()
		if k == "p:xmlw" && (key == "закрыть" || key == "close") {
			if en, ok := d.Get("\x00val"); ok && en.V != base.U {
				return base.NewXmlText(en.V)
			}
			return base.U
		}
		if key == "установитьстроку" || key == "setstring" {
			if k == "p:xmlr" {
				d.Set("\x00text", base.H(x0))
			}
			return nil
		}
		d.Set("\x00val", base.H(base.U))
		return base.U
	case k == "p:dataparams" || k == "p:outparams":
		return e.ParamsMethod(c, key, v, st)
	case base.QsKinds[k]:
		return e.QsMethod(c, key, v, st)
	case k == "p:list:usersetting" && (key == "индекс" || key == "indexof"):
		b := st.R(c)
		i := callsIndexIs(callsList(b), x0)
		if xc, ok := x0.(*base.Coll); ok && i >= 0 && callsHas(base.Bd(xc, st), "\x00noindex") {
			return base.U // настройка, чьё место в порядке платформы не проверено
		}
		if i >= 0 {
			return int64(i)
		}
		if b.Partial != 0 {
			return base.U
		}
		return int64(-1)
	case k == "p:list:usersetting" && (key == "найти" || key == "find"):
		b := st.R(c) // элемент пользовательских настроек по идентификатору
		s, isStr := x0.(string)
		for _, x := range callsList(b) {
			if _, ok := x.(*base.Coll); !ok {
				continue
			}
			id, ok := base.Prop(x, "идентификаторпользовательскойнастройки", nil, st).(string)
			if ok && isStr && py.Lower(id) == py.Lower(s) {
				return x
			}
		}
		if b.Partial != 0 || !isStr {
			return base.U
		}
		return nil
	}
	if k == "p:list:vtcol" {
		if s, ok := x0.(string); ok && (key == "добавить" || key == "add") {
			td, _ := callsArg(v, 1, nil).(*base.TypeDesc)
			col := e.Rt().VtCol(s, td, callsArg(v, 2, ""))
			st.W(c).L().Append(col)
			return col
		}
		if s, ok := callsArg(v, 1, nil).(string); base.Ext && ok && (key == "вставить" || key == "insert") {
			// (base.Ext) Вставить(Индекс, Имя, Тип, Заголовок) – колонка на место Индекс, как Добавить; иначе
			// коллекция колонок становилась неизвестной, и цикл по ней допущением терял колонку (служебная колонка вида
			// движения в описании регистра у расчёта себестоимости ERP)
			if i, ok := callsIntNB(x0); ok && 0 <= i && i <= len(callsList(st.R(c))) {
				td, _ := callsArg(v, 2, nil).(*base.TypeDesc)
				col := e.Rt().VtCol(s, td, callsArg(v, 3, ""))
				callsInsert(st.W(c).L(), i, col)
				return col
			}
		}
		if s, ok := x0.(string); ok && (key == "найти" || key == "find") {
			b := st.R(c)
			low := py.Lower(s)
			for i, x := range callsList(b) {
				if n, ok := callsPropName(x, st); ok && n == low {
					if e.Rt().Mech.Maybe && b.Partial == base.MB && b.Mk.Len() > 0 && b.Mk.Has(int64(i)) {
						return base.U // колонка «может быть» – может быть (нет среди перечисленных – нет)
					}
					return x
				}
			}
			return nil
		}
	}
	if strings.HasPrefix(k, "p:list:") {
		return e.callsListMethod(c, key, v, st)
	}
	if k == "p:appearance" {
		return e.callsAppearanceMethod(c, key, v, st)
	}
	return base.U
}

// callsHashMethod – ХешированиеДанных: Добавить(Строка | ДвоичныеДанные) – по известным данным, иначе неизвестно.
func (e *Engine) callsHashMethod(c *base.Coll, key string, x0 base.Value, st *base.State) base.Value {
	d := st.W(c).P()
	sum, _ := d.Get("хешсумма")
	if key == "добавить" || key == "append" {
		de, _ := d.Get("\x00data")
		piece, ok := base.HashBytes(e.Rt(), x0)
		var data base.Value = base.U
		if de.V != base.U && ok {
			data = append(append([]byte{}, de.V.([]byte)...), piece...)
		}
		d.Set("\x00data", base.H(data))
		if data == base.U {
			d.Set("хешсумма", base.E(sum.Name, base.U))
		} else {
			fn, _ := d.Get("хешфункция")
			d.Set("хешсумма", base.E(sum.Name, base.HashSum(fn.V, data.([]byte), true)))
		}
		return nil
	}
	d.Set("\x00data", base.H(base.U)) // ДобавитьФайл и прочее: данные неизвестны
	d.Set("хешсумма", base.E(sum.Name, base.U))
	return base.U
}

// callsListMethod – списки элементов объектов платформы (p:list:*): Добавить, Вставить, Найти, Очистить, Количество,
// Получить, Индекс, Удалить; у списка значений – Скопировать, ЗагрузитьЗначения, ВыгрузитьЗначения,
// НайтиПоЗначению.
func (e *Engine) callsListMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	elem, x0 := c.Kind[len("p:list:"):], callsArg(v, 0, base.U)
	switch key {
	case "добавить", "add", "вставить", "insert":
		var pos base.Value
		if key == "вставить" || key == "insert" {
			pos, v = x0, v[min(1, len(v)):]
			x0 = callsArg(v, 0, base.U)
		}
		t := ""
		if tv, ok := x0.(*base.TypeV); ok {
			t = tv.Name
		}
		var nw *base.Coll
		switch {
		case elem == "caitem":
			nw = e.Rt().CaItem(true)
		case elem == "cafield":
			nw = e.Rt().CaField("", true, true)
		case elem == "filter" && t == "группаэлементовотборакомпоновкиданных":
			nw = e.Rt().FilterGroup(true, "and", false, "элементы")
		case elem == "filter" && t == "элементотборакомпоновкиданных":
			nw = e.Rt().FilterItem(true, nil, "equal", nil, false, "элементы")
		case elem == "vl":
			var val base.Value
			if len(v) > 0 {
				val = x0
			}
			var pres base.Value = ""
			if s, ok := callsArg(v, 1, nil).(string); ok {
				pres = s
			}
			nw = e.Rt().VlItem(val, pres)
			if m, ok := callsArg(v, 2, nil).(bool); base.Ext && ok && m {
				// (base.Ext) Добавить(Значение, Представление, Пометка): отметка – из аргумента (флажок списка видит
				// пользователь; итог вызова – ext_callout.go)
				nw.B.P().Set(e.Rt().LowerKey("Пометка"), base.E("Пометка", true))
			}
		}
		if nw == nil && e.Track {
			nw = e.Rt().DcxNew(elem, t) // схема компоновки и настройки, которые собирает код
		}
		if nw == nil { // вид элемента не известен
			st.W(c).Partial = 1
			return base.U
		}
		if c.G { // в общем объекте (оформление формы) – тоже общий
			base.Share(nw, st)
			if e.Uncertain != 0 {
				nw.B.P().Set("\x00maybe", base.H(true))
			}
		}
		b := st.W(c)
		if pos != nil && b.Partial == base.MB {
			b.Partial = 1 // вставка сдвигает номера элементов «может быть»: просто неполный
		}
		l := b.L()
		if pos == nil {
			l.Append(nw)
		} else if i, ok := callsIntNB(pos); ok && 0 <= i && i <= len(l.V) {
			callsInsert(l, i, nw)
		} else {
			l.Append(nw)
			b.Partial = 1
		}
		return nw
	case "найти", "find":
		f, ok := base.DcxFind.Get(elem)
		if base.Ext && elem == "tempcol" {
			f, ok = "имя", true
		}
		if ok {
			b := st.R(c) // схема, которую собирает код: набор, параметр по имени, поле по пути
			s, isStr := x0.(string)
			for _, x := range callsList(b) {
				if _, ok := x.(*base.Coll); ok && isStr &&
					py.Lower(callsPyStr(callsOrEmpty(base.Prop(x, f, "", st)))) == py.Lower(s) {
					return x
				}
			}
			if b.Partial != 0 || !isStr {
				return base.U
			}
			return nil
		}
	case "очистить", "clear":
		if c.G && e.Uncertain != 0 { // может быть, очистили: элементы – «может быть»
			for _, x := range callsList(st.R(c)) {
				if xc, ok := x.(*base.Coll); ok {
					st.W(xc).P().Set("\x00maybe", base.H(true))
				}
			}
		} else {
			b := st.W(c)
			b.D, b.Partial = &base.List{}, 0
			if base.Ext && elem == "vtcol" {
				e.extVtColumnRemoved(c, nil, st)
			}
		}
		return nil
	case "количество", "count":
		b := st.R(c)
		if b.Partial == base.MB && b.Mk.Len() > 0 {
			return base.Count(len(callsList(b))-b.Mk.Len(), true)
		}
		return base.Count(len(callsList(b)), b.Partial != 0)
	case "получить", "get":
		b := st.R(c)
		d := callsList(b)
		if i, ok := callsInt(x0); ok && b.Partial == base.MB && b.Mk.Len() > 0 && b.Mk.MinInt() <= i {
			return base.U
		}
		if i, ok := callsIntNB(x0); ok && 0 <= i && i < len(d) {
			return d[i]
		}
		return base.U
	case "индекс", "indexof":
		b := st.R(c)
		i := callsIndexIs(callsList(b), x0)
		if i >= 0 && b.Partial == base.MB && b.Mk.Len() > 0 && b.Mk.MinInt() <= i {
			return base.U
		}
		if i >= 0 {
			return int64(i)
		}
		if b.Partial != 0 {
			return base.U
		}
		return int64(-1)
	case "удалить", "delete":
		e.callsListDelete(c, x0, st)
		return nil
	}
	if elem == "vl" {
		switch {
		case truthy(e.Sample) && (key == "скопировать" || key == "copy"):
			return e.Deep(c, st, nil)
		case key == "загрузитьзначения" || key == "loadvalues":
			b := st.W(c)
			if xc, ok := x0.(*base.Coll); ok && (xc.Kind == "array" || xc.Kind == "farray") {
				src := st.R(xc)
				items := []base.Value{}
				for _, x := range callsList(src) {
					items = append(items, e.Rt().VlItem(x, ""))
				}
				b.D, b.Partial = &base.List{V: items}, src.Partial
			} else {
				b.D, b.Partial = &base.List{}, 1
			}
			return nil
		case key == "выгрузитьзначения" || key == "unloadvalues":
			d, partial := base.MbHead(st.R(c))
			out := make([]base.Value, len(d))
			for i, x := range d {
				out[i] = base.Prop(x, "значение", base.U, st)
			}
			return e.Rt().NewColl("array", &base.List{V: out}, base.Bool8(partial), false)
		case key == "найтипозначению" || key == "findbyvalue":
			d, partial := base.MbHead(st.R(c))
			for _, x := range d {
				r := e.Rt().Eq1C(base.Prop(x, "значение", base.U, st), x0)
				if r != false {
					if r == true {
						return x
					}
					return base.U
				}
			}
			if partial {
				return base.U
			}
			return nil
		}
	}
	return base.U
}

// callsListDelete – Удалить(Индекс | Элемент) списка элементов: номера «может быть» сдвигаются.
func (e *Engine) callsListDelete(c *base.Coll, x0 base.Value, st *base.State) {
	maybe := e.Rt().Mech.Maybe
	b := st.R(c)
	d := callsList(b)
	i, found := callsIntNB(x0)
	if !found {
		i = callsIndexIs(d, x0)
		found = i >= 0
	}
	if s, ok := x0.(string); ok && !found && c.Kind == "p:list:vtcol" && maybe {
		low := py.Lower(s)
		for j, x := range d { // Колонки.Удалить(Имя)
			if n, ok := callsPropName(x, st); ok && n == low {
				i, found = j, true
				break
			}
		}
	}
	xq, isQ := x0.(*base.Coll)
	if !found && maybe && (b.Partial == 0 || b.Partial == base.MB) && len(d) > 0 &&
		(x0 == base.U || isQ && xq.Kind == "?") {
		// какой элемент удалён, неизвестно, все известны: каждый – «может быть», других нет
		w := st.W(c)
		mk := make([]base.Value, len(d))
		for j := range d {
			mk[j] = int64(j)
		}
		w.Partial, w.Mk = base.MB, base.NewKeySet(mk...)
		return
	}
	_, x0Int := callsInt(x0)
	if b.Partial == base.MB && !(maybe && found && 0 <= i && i < len(d) &&
		(!x0Int || b.Mk.Len() == 0 || i < b.Mk.MinInt())) {
		st.W(c).Partial = 1 // номера элементов «может быть» сдвигаются: просто неполный
	}
	if found && 0 <= i && i < len(d) {
		w := st.W(c)
		removed := d[i]
		callsPop(w.L(), i)
		if w.Partial == base.MB && w.Mk.Len() > 0 {
			// удалён элемент по ссылке (или до первого «может быть»): номера «может быть» после него – на один
			// меньше, удалённый «может быть» – больше не «может быть»
			var mk []base.Value
			for _, j := range w.Mk.Values() {
				n := base.IntIdx(j)
				if n == i {
					continue
				}
				if n > i {
					n--
				}
				mk = append(mk, int64(n))
			}
			if len(mk) > 0 {
				w.Mk, w.Partial = base.NewKeySet(mk...), base.MB
			} else {
				w.Mk, w.Partial = nil, 0
			}
		}
		if base.Ext && c.Kind == "p:list:vtcol" {
			e.extVtColumnRemoved(c, removed, st)
		}
	} else {
		st.W(c).Partial = 1
	}
}

// Удаление колонки удаляет её значения. Таблица значений без колонок теряет строки.
func (e *Engine) extVtColumnRemoved(cols *base.Coll, removed base.Value, st *base.State) {
	owner, ok := e.vtCols.Get(cols.UID)
	if !ok || base.InTree(owner[1], st) != nil {
		return
	}
	rows := base.VtRows(owner[1], st)
	b := st.R(cols)
	if b.Partial == 0 && len(callsList(b)) == 0 {
		r := st.W(rows)
		r.D, r.Partial, r.Mk = &base.List{}, 0, nil
		return
	}
	if name, ok := callsPropName(removed, st); ok {
		for _, row := range callsList(st.R(rows)) {
			if r, ok := row.(*base.Coll); ok {
				st.W(r).P().Delete(name)
			}
		}
	}
}

// callsAppearanceMethod – ОформлениеКомпоновкиДанных: УстановитьЗначениеПараметра, НайтиЗначениеПараметра.
func (e *Engine) callsAppearanceMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	name, ok := callsName(callsArg(v, 0, base.U))
	if key == "установитьзначениепараметра" || key == "setparametervalue" {
		if !ok || name == "" {
			base.UnknownKeys(st.W(c))
			return nil
		}
		low := py.Lower(name)
		old, hasOld := st.R(c).P().Get(base.Get(base.Aparam, low, low))
		val := callsArg(v, 1, nil)
		shared := c.G && e.Uncertain != 0
		if shared {
			var pv base.Value
			if hasOld {
				pv = old.V
			}
			if truthy(pv) {
				val = e.Rt().Jv(base.Prop(pv, "значение", nil, st), val)
			} else {
				val = base.U
			}
		}
		var use base.Value = base.U
		if !shared || hasOld && base.Truth(base.Prop(old.V, "использование", base.U, st)) == true {
			use = true
		}
		e.Rt().SetParamU(st.W(c), name, val, use)
		return nil
	}
	if (key == "найтизначениепараметра" || key == "findparametervalue") && ok && name != "" {
		low := py.Lower(name)
		k := base.Get(base.Aparam, low, low)
		if !callsHas(st.R(c), k) {
			// значение параметра – часть оформления: у общего оформления тоже общее
			st.W(c).P().Set(k, base.E(name, e.Rt().ParamValue(name, nil, false, c.G)))
		}
		en, _ := st.R(c).P().Get(k)
		return en.V
	}
	return base.U
}

// ItemsCollMethod – items_coll_method: Коллекция элементов структуры (Структура, Строки, Колонки, Серии, Точки):
// Добавить и Вставить создают элемент по типу (в коллекции настроек – группировку, таблицу, диаграмму, вложенный
// объект; в коллекции таблицы и диаграммы – их группировку), остальное – как у списка элементов.
func (e *Engine) ItemsCollMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	lst := base.ItemsList(c, st)
	if key != "добавить" && key != "add" && key != "вставить" && key != "insert" {
		return e.PMethod(lst, key, v, st)
	}
	var pos base.Value
	rest := v
	if key == "вставить" || key == "insert" {
		pos, rest = callsArg(v, 0, base.U), v[min(1, len(v)):]
	}
	t := callsArg(rest, 0, nil)
	kind := ""
	switch c.Kind {
	case "p:dctitems":
		kind = "dctgroup"
	case "p:dccitems":
		kind = "dccgroup"
	default:
		if tv, ok := t.(*base.TypeV); ok {
			kind = base.Get(base.NewStruct, tv.Name, "")
		} else if t == nil {
			kind = "dcgroup"
		}
	}
	if kind == "" {
		st.W(lst).Partial = 1
		return base.U
	}
	nw := e.Rt().NewStructItem(kind)
	b := st.W(lst)
	l := b.L()
	if pos == nil {
		l.Append(nw)
	} else if i, ok := callsIntNB(pos); ok && 0 <= i && i <= len(l.V) {
		callsInsert(l, i, nw)
	} else {
		l.Append(nw)
		b.Partial = 1
	}
	return nw
}

// AvailMethod – avail_method: ДоступныеПоляОтбора.НайтиПоле(Поле), ДоступныеПараметры.НайтиПараметр(Параметр) – по
// основной схеме отчёта: поле или параметр схемы – описание (заголовок, тип значения, доступные значения, доступен ли
// список); поля нет среди полей схемы – неизвестно (поле ресурса, характеристики, вложенного объекта). Доступные
// параметры вывода – параметры платформы: не моделируются.
func (e *Engine) AvailMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	name, ok := callsName(callsArg(v, 0, base.U))
	if e.Schema == nil || !ok || c.Kind == "p:dcavailoutparams" {
		return base.U
	}
	rt := e.Rt()
	if c.Kind == "p:dcavailfields" && (key == "найтиполе" || key == "findfield") {
		f := e.Schema.FindField(name)
		if f == nil {
			return base.U
		}
		return rt.Pobj("dcavailfield", []base.NV{
			{N: "Поле", V: &base.DcsField{Path: f.Path}}, {N: "Заголовок", V: f.Title}, {N: "ТипЗначения", V: base.Td(f.Types)},
			{N: "ДоступныеЗначения", V: rt.AvailValues(f.Avail)}, {N: "ФормаВыбора", V: ""}, {N: "Папка", V: false},
			{N: "Таблица", V: false}, {N: "Ресурс", V: base.U}, {N: "Родитель", V: base.U},
			{N: "Элементы", V: rt.Empty("?")}, {N: "Маска", V: ""}, {N: "ФорматРедактирования", V: ""},
			{N: "БыстрыйВыбор", V: base.U}, {N: "ВыборГруппИЭлементов", V: base.U}, {N: "СвязьПоТипу", V: base.U},
			{N: "ДоступныеВидыСравнения", V: base.U}}, false)
	}
	if c.Kind == "p:dcavailparams" && (key == "найтипараметр" || key == "findparameter") {
		p, ok := e.Schema.Params.Get(py.Lower(name))
		if !ok || p == nil || p.Restricted {
			return nil // параметра нет или он недоступен (ограничение использования)
		}
		return rt.Pobj("dcavailparam", []base.NV{
			{N: "Параметр", V: p.Name}, {N: "Заголовок", V: p.Title}, {N: "ТипЗначения", V: base.Td(p.Types)},
			{N: "ДоступныеЗначения", V: rt.AvailValues(p.Avail)}, {N: "ФормаВыбора", V: ""},
			{N: "ДоступенСписокЗначений", V: p.List}, {N: "Видимость", V: !p.Restricted}, {N: "Использование", V: base.U},
			{N: "ЗапрещатьНезаполненныеЗначения", V: base.U}, {N: "Маска", V: ""}, {N: "ФорматРедактирования", V: ""},
			{N: "БыстрыйВыбор", V: base.U}, {N: "ВыборГруппИЭлементов", V: base.U}, {N: "СвязьПоТипу", V: base.U}}, false)
	}
	return base.U
}

// callsWalkKeys – части настроек, в которых ищется идентификатор пользовательской настройки (кроме _DC_PARTS).
var callsWalkKeys = map[string]bool{"элементы": true, "строки": true, "колонки": true, "серии": true, "точки": true}

// MainSettings – main_settings: ПользовательскиеНастройки.ПолучитьОсновныеНастройкиПоИдентификаторуПользовательской
// Настройки(Ид): элементы настроек компоновщика отчёта (чьи это пользовательские настройки) с этим идентификатором →
// массив; настройки неизвестны целиком или частью – неизвестно.
func (e *Engine) MainSettings(users *base.Coll, uid base.Value, st *base.State) base.Value {
	comp, _ := appearVar(st.Obj, "компоновщикнастроек")
	id, isStr := uid.(string)
	cc, ok := comp.(*base.Coll)
	if !isStr || !(ok && cc.Kind == "p:composer" &&
		base.Is(base.Prop(cc, "пользовательскиенастройки", nil, st), users)) {
		return base.U
	}
	low := py.Lower(id)
	var found []base.Value
	sure := true
	var walk func(x base.Value, depth int)
	walk = func(x base.Value, depth int) {
		xc, ok := x.(*base.Coll)
		if !ok || xc.Kind == "?" || depth > 40 {
			sure = false
			return
		}
		b := base.Bd(xc, st)
		if l := b.L(); l != nil {
			for _, y := range l.V {
				walk(y, depth+1)
			}
			sure = sure && b.Partial == 0
			return
		}
		p := b.P()
		if en, ok := p.Get("идентификаторпользовательскойнастройки"); ok {
			if s, ok := en.V.(string); !ok {
				sure = false
			} else if py.Lower(s) == low {
				found = append(found, x)
			}
		}
		for k, en := range p.All() {
			_, isC := en.V.(*base.Coll)
			if k == "\x00items" || !en.Implicit && isC && k != "дополнительныесвойства" &&
				(base.DcParts[k] || callsWalkKeys[k]) {
				walk(en.V, depth+1)
			}
		}
	}
	walk(base.Prop(cc, "настройки", nil, st), 0)
	// идентификатор пользовательской настройки в настройках один (его выдаёт конструктор схемы)
	if len(found) > 0 {
		return e.Rt().Arr("array", found[0])
	}
	if sure {
		return e.Rt().Empty("array")
	}
	return base.U
}

// FindParam – find_param: ЗначенияПараметров....Элементы.Найти(Параметр): значение параметра по имени (регистр не
// важен; параметр вывода – по имени XML или русскому, «Заголовок» = Title); нет среди известных – Неопределено, если
// коллекция полная.
func (e *Engine) FindParam(c *base.Coll, x0 base.Value, st *base.State) base.Value {
	name, ok := callsName(x0)
	b := st.R(c)
	if !ok {
		return base.U
	}
	low := py.Lower(name)
	want := map[string]bool{low: true, base.Get(base.OutParams, low, low): true}
	for _, x := range callsList(b) {
		var n base.Value
		if _, isC := x.(*base.Coll); isC {
			n = base.Prop(x, "параметр", nil, st)
		}
		s, isStr := n.(string)
		if !isStr {
			return base.U
		}
		nl := py.Lower(s)
		if want[nl] {
			return x
		}
		if o, ok := base.OutParams.Get(nl); ok && want[o] {
			return x
		}
	}
	if b.Partial != 0 {
		return base.U
	}
	return nil
}
