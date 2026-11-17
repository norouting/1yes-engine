// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/foreign.py
//
// Чужой объект – только под exact с фактами о регистрах (RecordsOn) и вне примера: формы лаборатории и эталоны
// регрессии не меняются. Чужой объект – объект, который код получил по ссылке (Ссылка.ПолучитьОбъект()) или создал
// менеджером (Документы.Имя.СоздатьДокумент(), Справочники.Имя.СоздатьЭлемент() ...), – Coll «p:fobj»: поля, которые
// код ему поставил, читаются обратно, остальные – неизвестны. Записать, УстановитьПометкуУдаления, Удалить – событие
// журнала fwrite: объект, операция, режим записи, новый ли, поля, которые код поставил до операции. Модуль чужого
// объекта не исполняется.
//
// Порядок перехватов – MRO Python (Engine(ForeignMixin, PostingMixin, ..., StatementsMixin, ..., CallsMixin)): Method,
// PMethod, SetPprop – сначала чужой объект, затем набор записей (posting.go), затем тело раздела (method0, pMethod0,
// setPprop0).
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// foreignCreate – CREATE: методы менеджера, которые создают объект.
var foreignCreate = procWords(`создатьдокумент createdocument создатьэлемент createitem создатьгруппу creategroup
	createfolder создатьсчет createaccount создатьвидрасчета createcalculationtype создатьбизнеспроцесс
	createbusinessprocess создатьзадачу createtask создатьузел createnode`)

// foreignOps – OPS.
var foreignOps = map[string]string{"записать": "Записать", "write": "Записать", "установитьпометкуудаления": "пометка на удаление",
	"setdeletionmark": "пометка на удаление", "удалить": "Удалить", "delete": "Удалить"}

// foreignKinds – OBJECT_KINDS: виды объектов с записью.
var foreignKinds = map[string]bool{"Document": true, "Catalog": true, "ChartOfCharacteristicTypes": true,
	"ChartOfAccounts": true, "ChartOfCalculationTypes": true, "BusinessProcess": true, "Task": true, "ExchangePlan": true}

// Method – method: ForeignMixin.method (Ссылка.ПолучитьОбъект() и создание объекта менеджером – чужой объект, fobj)
// поверх CallsMixin.method (method0).
func (e *Engine) Method(obj base.Value, key string, a []bsl.Expr, st *base.State) base.Value {
	if base.Ext && key == "установитьобязательноеиспользование" {
		e.extDlUse(a) // поля Данные динамического списка (ext_dynlist.go)
	}
	if e.Exact && e.RecordsOn() && !e.Track {
		switch o := obj.(type) {
		case *base.Ref:
			if (key == "получитьобъект" || key == "getobject") && o.Kind != "empty" {
				if got := e.fobj(o.Type, o, st); got != nil {
					e.Args(a, st)
					return got
				}
			}
		case *base.Sp:
			if o.Kind == "mgr" && foreignCreate[key] {
				if got := e.fobj(o.Name, nil, st); got != nil {
					e.Args(a, st)
					return got
				}
			}
		}
	}
	return e.method0(obj, key, a, st)
}

// fobj – чужой объект по типу ссылки («документссылка.имя»); ref – ссылка (nil – новый) → Coll | nil – не объект с
// записью (перечисление, отчёт).
func (e *Engine) fobj(refType string, ref *base.Ref, st *base.State) *base.Coll {
	pref, low, _ := strings.Cut(refType, ".")
	t, _ := base.RefKind.Get(pref)
	if !foreignKinds[t] || low == "" {
		return nil
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	c := rt.NewColl("p:fobj", base.NewProps(), 0, false)
	ru, ok := base.RuKinds.Get(t)
	if !ok {
		py.Throw("KeyError", py.ReprStr(t))
	}
	proper := e.MetaProper(t, low, low)
	c.B.P().Set("\x00fobj", base.H(foreignWhat{ru + "." + proper, ref == nil, t, proper}))
	if ref != nil {
		c.B.P().Set("ссылка", base.E("Ссылка", ref))
	}
	return c
}

// foreignWhat – d["\x00fobj"][1]: (что – «Документ.Имя», новый ли); вид и имя объекта – для ext_foreign.go.
type foreignWhat struct {
	What         string
	New          bool
	Kind, Proper string
}

// PMethod – p_method: ForeignMixin.p_method, затем PostingMixin.p_method (posting.go), затем CallsMixin.p_method
// (pMethod0).
func (e *Engine) PMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	if base.Ext {
		if got, ok := e.extDlMethod(c, key, v, st); ok { // поля Данные динамического списка (ext_dynlist.go)
			return got
		}
		if got, ok := e.extLockMethod(c, key, v, st); ok { // блокировка данных (ext_lock.go)
			return got
		}
	}
	if c.Kind == "p:fobj" {
		if base.Ext && (key == "заполнить" || key == "fill") && e.extForeignFill(c, v, st) {
			return nil
		}
		if op, ok := foreignOps[key]; ok {
			var mode base.Value = base.U
			if len(v) > 0 && op == "Записать" && !extRecMgrOf(c, st) {
				mode = v[0]
			}
			// (base.Ext) режим передан, но не вычислен (ветка по неизвестному условию): «решают данные», а не «да»
			e.fwrite(c, op, mode, base.Ext && len(v) > 0 && op == "Записать" && mode == base.U && !extRecMgrOf(c, st), st)
			return nil
		}
		return base.U
	}
	if got := e.postPMethod(c, key, v, st); got != base.Missing {
		return got
	}
	return e.pMethod0(c, key, v, st)
}

// SetPprop – set_pprop: ForeignMixin.set_pprop (поле чужого объекта – любое: метаданных чужого объекта исполнитель не
// грузит), затем PostingMixin.set_pprop (posting.go), затем StatementsMixin.set_pprop (setPprop0).
func (e *Engine) SetPprop(obj *base.Coll, key, text string, v base.Value, st *base.State) {
	if obj.Kind == "p:fobj" {
		st.W(obj).P().Set(key, base.E(text, v))
		return
	}
	if base.Ext && obj.Kind == "p:dldata" { // поле Данные динамического списка (ext_dynlist.go)
		e.extDlField(obj, key, st)
		st.W(obj).P().Set(key, base.E(text, v))
		return
	}
	if e.postSetPprop(obj, key, text, v, st) {
		return
	}
	e.setPprop0(obj, key, text, v, st)
	if base.Ext && obj.Kind == "p:vtrow" {
		e.extFtsSet(obj, key, st) // строка табличной части чужого объекта (ext_foreign_ts.go)
	}
}

// fwrite – событие журнала fwrite: объект, операция, режим записи (у документа), новый ли, поля, которые поставил
// код.
func (e *Engine) fwrite(c *base.Coll, op string, mode base.Value, modeData bool, st *base.State) {
	if e.Trace == nil {
		return
	}
	d := st.R(c).P()
	w, _ := postEntry(d, "\x00fobj").(foreignWhat)
	fields := NewDict()
	var names *py.Dict[string, string]
	if base.Ext && w.Kind != "" { // (base.Ext) имя поля – как в метаданных, а не как написал код (ext_attr_names.go)
		names = e.extForeignNames(w)
	}
	for k, en := range d.All() {
		if base.Ext && e.extFtsFields(fields, en.Name, en.V, st) { // табличная часть (ext_foreign_ts.go)
			continue
		}
		if !strings.HasPrefix(k, "\x00") && k != "ссылка" {
			name := en.Name
			if n, ok := names.Get(k); ok {
				name = n
			} else if n := extStdName(k); names != nil && n != "" {
				name = n
			}
			fields.Set(name, e.Trace.Value(en.V))
		}
	}
	ev := NewDict("what", w.What, "op", op, "new", w.New, "fields", fields)
	if mode != base.U {
		ev.Set("mode", e.Trace.Value(mode))
	} else if modeData {
		ev.Set("mode", "решают данные")
	}
	if src := e.Trace.stmt(e.CurLine, traceStmtLines); src != nil {
		ev.Set("src", src)
	}
	e.Trace.event("fwrite", e.CurLine, ev, nil)
}
