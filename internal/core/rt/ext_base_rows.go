// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Данные базы в прогоне движений (engine repost --base): объекты базы
// по идентификатору 1С и записи таблиц, прочитанные в базе клиента, – вместо «пустой базы» режима допущений.
// Ссылка с идентификатором (значение данных {"ref": ид, "pres": представление, "type": «Справочник.Имя»}) – заполненная
// ссылка, которая равна ссылке с тем же идентификатором и только ей (base.Ref.Name – ид). Реквизиты переданного
// объекта, строки переданной таблицы и значения констант – эти данные; чего не передали – допущение, как без базы, и
// запрос (Asked) – что дочитать в базе.
package rt

import (
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// BaseData – данные базы прогона (Movements.Base, у Engine – extRows): объекты по ссылке, таблицы целиком и
// константы. Табличная часть документа – массив строк рядом с реквизитами. Asked – чего не хватило прогону.
type BaseData struct {
	objs   map[string]map[string]*Dict // тип ссылки («справочникссылка.имя») → ид → {реквизит в нижнем регистре: значение}
	tables map[string][]*Dict          // «справочник.имя», «регистрсведений.имя» (нижний регистр) → записи
	consts map[string]any              // имя константы (нижний регистр) → значение
	predef map[Key2]string             // (тип ссылки, имя предопределённых данных) → ид
	own    string                      // ид проводимого документа
	mu     sync.Mutex
	names  map[string]string          // тип ссылки → «Справочник.Имя» (как в данных)
	askObj map[string]map[string]bool // «Справочник.Имя» → ид
	askTab map[string]bool            // «РегистрСведений.Имя»
	askCon map[string]string          // константа: нижний регистр → имя
	rows   map[string]*qRows          // переведённые записи таблиц прогона: таблицу запросы читают много раз
}

// NewBaseData – данные базы из {"objects": {«Справочник.Имя»: {ид: {реквизит: значение}}}, "tables": {«Вид.Имя»:
// [записи]}, "constants": {имя: значение}, "own": ид проводимого документа}; nil – нет данных.
func NewBaseData(d *Dict) *BaseData {
	if d == nil {
		return nil
	}
	b := &BaseData{objs: map[string]map[string]*Dict{}, tables: map[string][]*Dict{}, consts: map[string]any{},
		askObj: map[string]map[string]bool{}, askTab: map[string]bool{}, askCon: map[string]string{},
		names: map[string]string{}, rows: map[string]*qRows{}, predef: map[Key2]string{}}
	own, _ := dictGet(d, "own").(string)
	b.own = py.Lower(own)
	if objs, ok := dictGet(d, "objects").(*Dict); ok {
		for typ, x := range objs.All() {
			rt := extBaseRefType(typ)
			byID, ok := x.(*Dict)
			if rt == "" || !ok {
				continue
			}
			b.names[rt] = py.Strip(typ)
			m := map[string]*Dict{}
			for id, a := range byID.All() {
				if attrs, ok := a.(*Dict); ok {
					low := NewDict()
					for k, v := range attrs.All() {
						low.Set(py.Lower(k), v)
					}
					m[py.Lower(id)] = low
					b.addPredef(rt, id, low)
				}
			}
			b.objs[rt] = m
		}
	}
	if tabs, ok := dictGet(d, "tables").(*Dict); ok {
		for name, x := range tabs.All() {
			refType := extBaseRefType(name)
			var rows []*Dict
			for _, r := range anyList(x) {
				if row, ok := r.(*Dict); ok {
					low := NewDict()
					for k, v := range row.All() {
						low.Set(py.Lower(k), v)
					}
					rows = append(rows, low)
					if refType != "" {
						ref, _ := dictGet(low, "ссылка").(*Dict)
						id, _ := dictGet(ref, "ref").(string)
						b.addPredef(refType, id, low)
					}
				}
			}
			b.tables[py.Lower(name)] = rows
		}
	}
	if cs, ok := dictGet(d, "constants").(*Dict); ok {
		for name, v := range cs.All() {
			b.consts[py.Lower(name)] = v
		}
	}
	return b
}

func (b *BaseData) addPredef(typ, id string, attrs *Dict) {
	name, _ := dictGet(attrs, "имяпредопределенныхданных").(string)
	if name == "" || id == "" || dictGet(attrs, "предопределенный") != true {
		return
	}
	key := Key2{typ, py.Lower(name)}
	id = py.Lower(id)
	if old, ok := b.predef[key]; ok && old != id {
		id = "" // неоднозначное соответствие в снимке
	}
	b.predef[key] = id
}

// For – те же данные базы для прогона документа own: свой учёт того, чего в данных нет (данные – общие, только
// чтение: прогоны документов идут параллельно).
func (b *BaseData) For(own string) *BaseData {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := make(map[string]string, len(b.names))
	for k, v := range b.names {
		names[k] = v
	}
	return &BaseData{objs: b.objs, tables: b.tables, consts: b.consts, predef: b.predef, own: py.Lower(own), names: names,
		askObj: map[string]map[string]bool{}, askTab: map[string]bool{}, askCon: map[string]string{},
		rows: map[string]*qRows{}}
}

// predefEqual – сравнение ссылки по идентификатору и предопределённой ссылки одного типа на данных снимка.
func (b *BaseData) predefEqual(a, c *base.Ref) (bool, bool) {
	if a.Kind == "filled" {
		a, c = c, a
	}
	if a.Kind != "predef" || c.Kind != "filled" || c.Name == "" || a.Type != c.Type {
		return false, false
	}
	id := b.predef[Key2{a.Type, a.Name}]
	return id == c.Name, id != ""
}

// Asked – что прогон читал из базы, а в данных этого нет: {"objects": {«Справочник.Имя»: [ид]}, "tables": [«Вид.Имя»],
// "constants": [имя]} по порядку имён.
func (b *BaseData) Asked() *Dict {
	b.mu.Lock()
	defer b.mu.Unlock()
	objs := NewDict()
	types := make([]string, 0, len(b.askObj))
	for t := range b.askObj {
		types = append(types, t)
	}
	slices.Sort(types)
	for _, t := range types {
		ids := []any{}
		keys := make([]string, 0, len(b.askObj[t]))
		for id := range b.askObj[t] {
			keys = append(keys, id)
		}
		slices.Sort(keys)
		for _, id := range keys {
			ids = append(ids, id)
		}
		objs.Set(t, ids)
	}
	tabs := make([]string, 0, len(b.askTab))
	for t := range b.askTab {
		tabs = append(tabs, t)
	}
	slices.Sort(tabs)
	l := make([]any, len(tabs))
	for i, t := range tabs {
		l[i] = t
	}
	cons := make([]string, 0, len(b.askCon))
	for _, n := range b.askCon {
		cons = append(cons, n)
	}
	slices.Sort(cons)
	cl := make([]any, len(cons))
	for i, n := range cons {
		cl[i] = n
	}
	return NewDict("objects", objs, "tables", l, "constants", cl)
}

// extRuKind – «справочник» → Catalog (вид по-русски в нижнем регистре → вид метаданных).
var extRuKind = func() map[string]string {
	m := map[string]string{}
	for k, v := range base.RuKinds.All() {
		m[py.Lower(v)] = k
	}
	return m
}()

// extBaseRefType – «Справочник.Номенклатура» → тип ссылки ядра «справочникссылка.номенклатура»; не ссылочный – "".
func extBaseRefType(typ string) string {
	ru, name, ok := strings.Cut(py.Strip(typ), ".")
	if !ok || name == "" {
		return ""
	}
	kind, ok := extRuKind[py.Lower(ru)]
	if !ok || !base.ObjKinds[kind] && kind != "Enum" {
		return ""
	}
	p, ok := base.KindRef.Get(kind)
	if !ok {
		return ""
	}
	return p + "." + py.Lower(name)
}

// extBaseRef – значение данных {"ref", "pres", "type"} → заполненная ссылка с идентификатором (Name); тип – "type",
// иначе единственный ссылочный тип поля. {"type", "empty": true} – пустая ссылка этого типа: у поля составного типа
// она не Неопределено (ERP 2.6, резервы по сомнительным долгам: Договор = ДоговорыКонтрагентов.ПустаяСсылка в ключе
// аналитики и в строке документа – соединение по договору находит строку только при типизированной пустой ссылке).
// Не такое значение – nil.
func (e *Engine) extBaseRef(d *Dict, types []string) *base.Ref {
	id, _ := dictGet(d, "ref").(string)
	empty := id == "" && dictGet(d, "empty") == true
	if id == "" && !empty {
		return nil
	}
	rt := ""
	if t, ok := dictGet(d, "type").(string); ok {
		if rt = extBaseRefType(t); rt != "" && e.extRows != nil {
			e.extRows.mu.Lock()
			e.extRows.names[rt] = py.Strip(t)
			e.extRows.mu.Unlock()
		}
	}
	if rt == "" && len(types) == 1 {
		if m := journalRefRe.Match(types[0]); m != nil {
			if p, ok := base.XmlRef.Get(m.Group(1)); ok {
				rt = p + "." + py.Lower(m.Group(2))
			}
		}
	}
	if rt == "" {
		return nil
	}
	if empty {
		return &base.Ref{Kind: "empty", Type: rt}
	}
	var pres base.Value
	if s, ok := dictGet(d, "pres").(string); ok {
		pres = s
	}
	return &base.Ref{Kind: "filled", Type: rt, Name: py.Lower(id), Pres: pres}
}

// extBaseValue – значение из данных базы в типах поля: ссылка с идентификатором – она, прочее – Convert.
func (e *Engine) extBaseValue(raw any, types []string, key string) base.Value {
	if d, ok := raw.(*Dict); ok {
		if r := e.extBaseRef(d, types); r != nil {
			return r
		}
		return base.U
	}
	if s, ok := raw.(string); ok && len(types) == 1 &&
		strings.HasPrefix(strings.TrimPrefix(types[0], "cfg:"), "EnumRef.") {
		cacheKey := Key2{types[0], s}
		if ref, found := e.extBaseEnums[cacheKey]; found {
			return &ref // как при Convert: отдельная ссылка на то же перечисление
		}
		value := e.Convert(raw, types, key)
		if ref, ok := value.(*base.Ref); ok && ref.Kind == "enum" {
			if e.extBaseEnums == nil {
				e.extBaseEnums = make(map[Key2]base.Ref)
			}
			e.extBaseEnums[cacheKey] = *ref
		}
		return value
	}
	return e.Convert(raw, types, key)
}

// extBaseStdTypes – типы стандартных реквизитов объекта (ссылки – значением с типом).
var extBaseStdTypes = map[string][]string{"пометкаудаления": {"xs:boolean"}, "предопределенный": {"xs:boolean"},
	"этогруппа": {"xs:boolean"}, "проведен": {"xs:boolean"}, "дата": {"xs:dateTime"}, "период": {"xs:dateTime"},
	"активность": {"xs:boolean"}}

// extBaseObjName – тип ссылки ядра → («Справочник.Имя», вид, метаданные): имя – как в данных базы, иначе по
// каталогу конфигурации.
func (e *Engine) extBaseObjName(rt string) (string, string, *meta.Meta) {
	pref, low, _ := strings.Cut(rt, ".")
	kind, _ := base.RefKind.Get(pref)
	proper := e.MetaProper(kind, low, low)
	if b := e.extRows; b != nil {
		b.mu.Lock()
		if n, ok := b.names[rt]; ok {
			_, proper, _ = strings.Cut(n, ".")
		}
		b.mu.Unlock()
	}
	m := e.extMetaOf(kind, proper)
	return qObjName(kind, qMetaName(m, proper)), kind, m
}

// extMetaOf – метаданные объекта (вид, имя) режима движений (как assumedObjMeta); нет – nil.
func (e *Engine) extMetaOf(kind, name string) *meta.Meta {
	mo := e.MovMetaOf
	if mo == nil {
		mo = e.MetaOf
	}
	if mo == nil || mo.Of == nil {
		return nil
	}
	return mo.Of(kind, name)
}

// extOwnBaseRef – ссылка r из данных базы указывает на проводимый документ own (тот же идентификатор: MarkWritten):
// его реквизиты в запросе – из данных прогона, как у самой ссылки own, а не «объект есть, реквизиты пустые». ERP
// соединяет таблицу регистра с таблицей документов (РасчетСебестоимостиПовтИсп.ЕстьРасчетныеДвиженияДокумента:
// Т.Регистратор = Отбор.Ссылка И Т.Период = Отбор.Дата), и дата самого документа была пустой – расчётные записи,
// которые 1С сохраняет, пропадали.
func extOwnBaseRef(own, r *base.Ref) bool {
	return base.Ext && own.Born && own.Name != "" && base.Eq(own, r)
}

// extBaseObj – реквизиты объекта по ссылке r из данных базы; нет (ссылка без идентификатора, объект не передан) –
// nil, непереданный объект – в Asked.
func (e *Engine) extBaseObj(r *base.Ref) *Dict {
	b := e.extRows
	if b == nil || r == nil || r.Kind != "filled" || r.Name == "" {
		return nil
	}
	if got := b.objs[r.Type][r.Name]; got != nil {
		return got
	}
	if r.Name == b.own {
		return nil // проводимый документ – в данных прогона
	}
	e.extBaseAskObj(r)
	return nil
}

// extBaseAskObj – запрос объекта целиком, включая его табличные части.
func (e *Engine) extBaseAskObj(r *base.Ref) {
	b := e.extRows
	name, _, _ := e.extBaseObjName(r.Type)
	b.mu.Lock()
	if b.askObj[name] == nil {
		b.askObj[name] = map[string]bool{}
	}
	b.askObj[name][r.Name] = true
	b.mu.Unlock()
}

// extBaseAttrTypes – типы реквизита attr (нижний регистр, без синонимов) объекта метаданных m; стандартный – свои.
func extBaseAttrTypes(m *meta.Meta, attr string) []string {
	if t, ok := extBaseStdTypes[attr]; ok {
		return t
	}
	if m != nil {
		for n, a := range m.Attrs.All() {
			if py.Lower(n) == attr && a != nil {
				return a.Types
			}
		}
	}
	return nil
}

// extBaseAttr – реквизит attr объекта по ссылке r из данных базы (ok); объекта или реквизита в данных нет – !ok.
func (e *Engine) extBaseAttr(r *base.Ref, attr string) (base.Value, bool) {
	obj := e.extBaseObj(r)
	if obj == nil {
		return nil, false
	}
	low := base.Get(base.StdAlias, py.Lower(attr), py.Lower(attr))
	if low == "ссылка" {
		return r, true
	}
	raw, ok := obj.Get(low)
	if !ok {
		return nil, false
	}
	name, _, m := e.extBaseObjName(r.Type)
	return e.extBaseValue(raw, extBaseAttrTypes(m, low), name+"."+attr), true
}

// extBaseObjRow – строка таблицы объекта по ссылке r (колонки cols) из данных базы; объекта нет – nil.
func (e *Engine) extBaseObjRow(r *base.Ref, cols [][2]string) *py.Dict[string, base.Value] {
	obj := e.extBaseObj(r)
	if obj == nil {
		return nil
	}
	name, _, m := e.extBaseObjName(r.Type)
	return e.extBaseRow(obj, extBaseCols(cols, m, name), r)
}

// extBaseCol – колонка строки из данных базы: имя (нижний регистр), типы по метаданным, ключ перевода значения.
type extBaseCol struct {
	low   string
	types []string
	key   string
}

// extBaseCols – колонки cols таблицы name с типами по метаданным m: один раз на таблицу, не на запись.
func extBaseCols(cols [][2]string, m *meta.Meta, name string) []extBaseCol {
	out := make([]extBaseCol, len(cols))
	for i, c := range cols {
		out[i] = extBaseCol{c[0], extBaseAttrTypes(m, c[0]), name + "." + c[1]}
	}
	return out
}

// extBaseRow – строка таблицы из записи данных базы rec по колонкам cols; чего в записи нет – пустое значение типа
// (булево – Ложь); own – Ссылка строки (nil – из записи).
func (e *Engine) extBaseRow(rec *Dict, cols []extBaseCol, own *base.Ref) *py.Dict[string, base.Value] {
	row := py.NewDict[string, base.Value]()
	for _, c := range cols {
		if raw, ok := rec.Get(c.low); ok {
			row.Set(c.low, e.extBaseValue(raw, c.types, c.key))
		} else if c.low == "ссылка" || c.low == "регистратор" {
			row.Set(c.low, base.U)
		} else {
			row.Set(c.low, base.EmptyValue(c.types))
		}
	}
	if own != nil {
		row.Set("ссылка", own)
	}
	return row
}

// extBaseSrc – основная таблица объекта или регистра, записи которой переданы целиком (tables), – эти записи
// (переводятся один раз на прогон: строки запрос не меняет); регистр, которого нет, – в Asked (nil: как без базы).
func (e *Engine) extBaseSrc(s QSrc) *qRows {
	b := e.extRows
	sm := s.Meta
	if b == nil || sm.Args {
		return nil
	}
	if sm.Sub != "" {
		if base.ObjKinds[sm.Kind] {
			return e.extBaseTsSrc(s)
		}
		return nil
	}
	kind := sm.Kind
	reg := kind == "InformationRegister" || kind == "AccumulationRegister"
	if !reg && !base.ObjKinds[kind] {
		return nil
	}
	proper := e.MetaProper(kind, py.Lower(sm.Name), sm.Name)
	m := e.extMetaOf(kind, proper)
	name := qObjName(kind, qMetaName(m, proper))
	low := py.Lower(name)
	rows, given := b.tables[low]
	if !given {
		if reg {
			e.extBaseAskTable(name)
		}
		return nil
	}
	b.mu.Lock()
	done := b.rows[low]
	b.mu.Unlock()
	if done != nil {
		return &qRows{Cols: done.Cols, Rows: done.Rows}
	}
	var cols [][2]string
	switch {
	case m != nil && kind == "InformationRegister":
		cols = qInfoCols(m)
	case reg:
		for _, c := range e.regUnloadCols(Key2{kind, py.Lower(qMetaName(m, proper))}) {
			if c.name != "МоментВремени" {
				cols = append(cols, [2]string{py.Lower(c.name), c.name})
			}
		}
	default:
		for _, n := range base.ObjStd {
			cols = append(cols, [2]string{py.Lower(n), n})
		}
		if m != nil {
			for n := range m.Attrs.All() {
				cols = append(cols, [2]string{py.Lower(n), n})
			}
		}
	}
	ec := extBaseCols(cols, m, name)
	out := &qRows{Cols: cols, Rows: make([]any, 0, len(rows))}
	for _, r := range rows {
		row := e.extBaseRow(r, ec, nil)
		if kind == "AccumulationRegister" {
			if v, ok := row.Get("виддвижения"); ok {
				row.Set("виддвижения", e.extBaseMoveKind(v))
			}
		}
		out.Rows = append(out.Rows, row)
	}
	b.mu.Lock()
	b.rows[low] = out
	b.mu.Unlock()
	return &qRows{Cols: out.Cols, Rows: out.Rows}
}

// extBaseTsSrc – табличная часть объекта («Документ.Имя.ТЧ»), записи которой переданы целиком таблицей (tables:
// строки всех объектов – Ссылка, НомерСтроки, реквизиты табличной части). ERP 2.6: АмортизацияОС2_4 читает ОС
// документов принятия к учёту и модернизации. Таблицы нет – в Asked и nil (у порта табличная часть чужого объекта –
// допущение «пустой базы»).
func (e *Engine) extBaseTsSrc(s QSrc) *qRows {
	b := e.extRows
	sm := s.Meta
	proper := e.MetaProper(sm.Kind, py.Lower(sm.Name), sm.Name)
	m := e.extMetaOf(sm.Kind, proper)
	if m == nil {
		return nil
	}
	var tn string
	var ts *meta.TS
	for n, t := range m.TS.All() {
		if py.Lower(n) == py.Lower(sm.Sub) {
			tn, ts = n, t
			break
		}
	}
	if ts == nil {
		return nil
	}
	name := qObjName(sm.Kind, qMetaName(m, proper)) + "." + tn
	low := py.Lower(name)
	rows, given := b.tables[low]
	if !given {
		e.extBaseAskTable(name)
		return nil
	}
	b.mu.Lock()
	done := b.rows[low]
	b.mu.Unlock()
	if done != nil {
		return &qRows{Cols: done.Cols, Rows: done.Rows}
	}
	cols := [][2]string{{"ссылка", "Ссылка"}, {"номерстроки", "НомерСтроки"}}
	ec := []extBaseCol{{"ссылка", nil, name + ".Ссылка"}, {"номерстроки", []string{"xs:decimal"}, name + ".НомерСтроки"}}
	for n, a := range ts.Cols.All() {
		cols = append(cols, [2]string{py.Lower(n), n})
		var types []string
		if a != nil {
			types = a.Types
		}
		ec = append(ec, extBaseCol{py.Lower(n), types, name + "." + n})
	}
	out := &qRows{Cols: cols, Rows: make([]any, 0, len(rows))}
	for _, r := range rows {
		out.Rows = append(out.Rows, e.extBaseRow(r, ec, nil))
	}
	b.mu.Lock()
	b.rows[low] = out
	b.mu.Unlock()
	return &qRows{Cols: out.Cols, Rows: out.Rows}
}

// extBaseMoveKind – ВидДвижения записи регистра накопления из данных базы (строка «Приход» или «Расход») – значение
// системного перечисления, как ЗНАЧЕНИЕ(ВидДвиженияНакопления.Приход): по нему остатки и обороты (baseRegVtRows)
// различают приход и расход; другое – как есть.
func (e *Engine) extBaseMoveKind(v base.Value) base.Value {
	s, ok := v.(string)
	if !ok {
		return v
	}
	low := py.Lower(s)
	if low != "приход" && low != "расход" && low != "receipt" && low != "expense" {
		return v
	}
	g, ok := e.Globals["виддвижениянакопления"].(*base.Sp)
	if !ok || g.Kind != "sysenum" {
		return v
	}
	return e.Member(g, low, s, nil)
}

// extBaseConst – значение константы name из данных базы (ok) в типах константы; нет в данных – !ok и в Asked.
func (e *Engine) extBaseConst(name string) (base.Value, bool) {
	b := e.extRows
	low := py.Lower(name)
	raw, ok := b.consts[low]
	if !ok {
		b.mu.Lock()
		b.askCon[low] = name
		b.mu.Unlock()
		return nil, false
	}
	var types []string
	if e.MovConstTypes != nil {
		types = e.MovConstTypes(name)
	} else if ct := e.journalConstTypes(); ct != nil {
		types = ct(name)
	}
	return e.extBaseValue(raw, types, "Константы."+name), true
}

// extBaseAskTable – таблицу name прогон читал, а в данных её нет.
func (e *Engine) extBaseAskTable(name string) {
	b := e.extRows
	if b == nil {
		return
	}
	b.mu.Lock()
	b.askTab[name] = true
	b.mu.Unlock()
}

// extBaseSlice – виртуальная таблица переданного регистра по его основной таблице: срез регистра сведений, остатки и
// обороты регистра накопления (ERP 2.6, расчёт амортизации ОС: остатки СтоимостьОС и АмортизацияОС на начало
// месяца). Отбор и дата применяются общим расчётом; непереданная таблица попадает в Asked, как при прямом запросе
// к регистру.
func (e *Engine) extBaseSlice(s QSrc, params *py.Dict[string, base.Value], st *base.State) *qRows {
	what := baseVt[Key2{s.Meta.Kind, py.Lower(s.Meta.Sub)}]
	switch {
	case s.Meta.Kind == "InformationRegister" && (what == "last" || what == "first"):
	case s.Meta.Kind == "AccumulationRegister" && what != "":
	default:
		return nil
	}
	main := *s
	main.Meta.Sub = ""
	main.Meta.Args = false
	main.Params = nil
	src := e.extBaseSrc(&main)
	if src == nil {
		return nil
	}
	reg := Key2{s.Meta.Kind, py.Lower(e.MetaProper(s.Meta.Kind, py.Lower(s.Meta.Name), s.Meta.Name))}
	return e.baseRegVtRows(s, reg, params, st, src)
}
