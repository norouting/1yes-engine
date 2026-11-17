// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// Свойство или метод у реквизита простого типа: «Объект.Фамилия.Пустая()», где Фамилия – реквизит типа Строка (Число,
// Дата, Булево и составной только из них), у 1С – исключение платформы «Значение не является значением объектного типа
// (Пустая)»: у простого значения нет ни свойств, ни методов, а что лежит в реквизите, решает его тип в метаданных, не
// данные. Модуль компилируется (позднее связывание). У Python результат – неизвестное значение, путь шёл дальше:
// правка, взявшая не тот реквизит, была «без изменений» (бенч мутантов 17:022). Реквизит (и стандартный простого
// типа: Наименование, Код, Номер, Дата, Проведен, ПометкаУдаления – extPrimStd) – «Объект.Имя» основного
// реквизита формы объекта, реквизит формы по имени, «ЭтотОбъект.Имя» и «Имя» в модуле объекта, поле строки цикла по
// табличной части с неизвестными строками (TsLoops); имя – не переменная и не параметр процедуры. Значение реквизита на
// пути – коллекция, ссылка или объект – метаданные расходятся с прогоном: без проверки. Внутри Попытка – ничего.
//
// Модуль объекта, «Имя» без «ЭтотОбъект.»: реквизит, что бы ни лежало в переменной прогона, – закрывают его только
// параметр и Перем процедуры и переменная модуля. Присваивание имени и переменная цикла пишут в реквизит с приведением к
// его типу (Булево ← Структура – Ложь, Строка ← Массив – «Массив»), общий модуль с тем же именем реквизит закрывает
// (проба 1С 8.3.27, 05.11: «Флаг = Новый Структура; Флаг.Вставить(...)», «Для Каждого Флаг Из ...», вызов
// «ИмяОбщегоМодуля.Функция()» при булевом реквизите с этим именем – исключение; Перем Флаг и параметр Флаг – нет). У
// порта присвоенное, которого нет в данных объекта прогона, – переменная процедуры, имя общего модуля – модуль.
//
// Метод коллекции или объекта у реквизита ссылочного типа (все типы – ссылки или простые; и стандартный реквизит
// Ссылка): «Объект.Ответственный.НайтиСтроки(...)» – исключение платформы «Метод объекта не обнаружен (НайтиСтроки)»
// (бенч мутантов 19:059 – не тот реквизит в вызове метода табличной части). Только методы extNotRefMethods: полного
// списка методов ссылки нет (у справочника – и ПолноеНаименование, ПолныйКод, ПолучитьФорму), свойства ссылки –
// реквизиты её объекта, без проверки. Ссылки бизнес-процесса и задачи – без проверки (их не пробовали).

// extPrimTypes – простые типы: ни свойств, ни методов.
var extPrimTypes = map[string]bool{"строка": true, "число": true, "дата": true, "булево": true}

// Классы реквизита (extAttrClass): простой – ни свойств, ни методов; ссылочный (ссылки и простые) – без методов
// коллекций и объекта (extNotRefMethods).
const (
	extAttrPrim uint8 = 1
	extAttrRef  uint8 = 2
)

// extRefKinds – виды ссылок ОписанияТипов («справочникссылка»...), кроме бизнес-процесса и задачи.
var extRefKinds = func() map[string]bool {
	out := map[string]bool{}
	for _, v := range base.XmlRef.All() {
		out[v] = v != "бизнеспроцессссылка" && v != "задачассылка"
	}
	return out
}()

// extNotRefMethods – методы коллекций и объекта, которых нет у ссылки ни одного вида (в нижнем регистре; проба 1С
// 8.3.27, 05.11: справочник, документ, перечисление, планы счетов, видов расчёта, видов характеристик и обмена – «Метод
// объекта не обнаружен»).
var extNotRefMethods = map[string]bool{"найтистроки": true, "очистить": true, "количество": true, "добавить": true,
	"вставить": true, "удалить": true, "найти": true, "получить": true, "выгрузить": true, "загрузить": true,
	"свойство": true, "итог": true, "вграница": true, "сортировать": true, "выгрузитьколонку": true,
	"заполнитьзначения": true, "свернуть": true, "установить": true, "индекс": true, "найтипозначению": true,
	"заполнить": true, "записать": true, "findrows": true, "clear": true, "count": true, "add": true, "insert": true,
	"delete": true, "find": true, "get": true, "unload": true, "load": true, "property": true, "total": true,
	"ubound": true, "sort": true, "unloadcolumn": true, "fillvalues": true, "groupby": true, "set": true,
	"indexof": true, "findbyvalue": true, "fill": true, "write": true}

// extAttrClass – класс реквизита с типами types (XML метаданных); 0 – иное (объект, коллекция, неизвестный тип).
func extAttrClass(types []string) uint8 {
	td, ok := base.Td(types).(*base.TypeDesc)
	if !ok {
		return 0
	}
	cls := extAttrPrim
	for _, n := range td.Names {
		head, _, dot := strings.Cut(n, ".")
		switch {
		case extPrimTypes[n]:
		case dot && extRefKinds[head]:
			cls = extAttrRef
		default:
			return 0
		}
	}
	return cls
}

// extPrimMember – свойство или метод (call) name (как в коде) выражения x со значением v: x – реквизит простого типа
// или метод коллекции у реквизита ссылочного – исключение платформы; поле, которого нет у объекта ссылки, –
// ext_ref_field.go.
func (e *Engine) extPrimMember(x bsl.Expr, v base.Value, name string, call bool, st *base.State) {
	if !e.extMissingOn(name) || st.NFrames() == 0 {
		return
	}
	e.extNoRowField(x, v, name, call) // поле, которого у строки табличной части нет: ext_row_field.go
	fr := e.Stack[len(e.Stack)-1]
	ctx := fr.Ctx
	if ctx == nil {
		return
	}
	if n, ok := x.(*bsl.N); ok && ctx.Kind == "object" {
		if _, mod := ctx.Var(n.Key); !mod && !extProcOwn(fr.Proc)[n.Key] {
			e.extAttrMember(e.extPrims0(ctx)[n.Key], name, call)
		}
		return
	}
	if ctx.Kind == "form" && fr.Proc != nil && extFormDir(fr.Proc) == "noctx" {
		return // без контекста формы её реквизитов не видно: имя – переменная процедуры
	}
	top := stmtTop(st)
	local := func(k string) bool {
		_, ok := top.Get(k)
		_, mod := ctx.Var(k)
		return ok || mod
	}
	if n, ok := x.(*bsl.N); ok && !call && ctx.Kind == "form" && ctx == e.FormCtx && e.Form != nil &&
		n.Key == e.Form.Main && !local(n.Key) && !extProcOwn(fr.Proc)[n.Key] {
		e.extNoMainField(name) // поле основного реквизита формы объекта: ext_ref_field.go
		return
	}
	ref := false
	switch v := v.(type) {
	case *base.Ref:
		ref = true
	case *base.Coll, *base.Item, *base.TypeDesc:
		return
	case *base.Sp:
		if v.Kind != "module" { // имя без значения на пути ядро читает как имя модуля
			return
		}
	}
	a := e.extAttrOf(x, &fr, local)
	if ref && a.cls != extAttrRef {
		return // значение – ссылка, реквизит – простой: метаданные расходятся с прогоном
	}
	e.extAttrMember(a, name, call)
}

// extAttrOf – реквизит, который читает выражение x в кадре fr (local – имя закрыто переменной): реквизит формы по
// имени, «Объект.Имя» основного реквизита формы объекта, «ЭтотОбъект.Имя» и «Имя» в модуле объекта, поле строки цикла
// по табличной части (TsLoops), реквизит объекта по ссылке («Объект.Договор.Контрагент» – тип из метаданных объекта
// единственного типа реквизита Договор, extRefAttr). Иное – нулевой.
func (e *Engine) extAttrOf(x bsl.Expr, fr *Frame, local func(string) bool) extAttr {
	ctx := fr.Ctx
	switch x := x.(type) {
	case *bsl.N:
		if ctx.Kind == "object" {
			if _, mod := ctx.Var(x.Key); !mod && !extProcOwn(fr.Proc)[x.Key] {
				return e.extPrims0(ctx)[x.Key]
			}
			return extAttr{}
		}
		if !local(x.Key) && ctx.Kind == "form" && ctx == e.FormCtx && e.Form != nil && e.Form.Attrs != nil {
			if a, ok := e.Form.Attrs.Get(x.Key); ok && a != nil {
				return extAttr{extAttrClass(a.Types), a.Types}
			}
		}
	case *bsl.M:
		if n, ok := x.X.(*bsl.N); ok {
			if ts, ok := e.TsLoops[TsLoopKey{e.Depth, n.Key}]; ok {
				return e.extPrims0(ctx)[py.Lower(ts)+"."+x.Key]
			}
			if !local(n.Key) && (ctx.Kind == "object" && (n.Key == "этотобъект" || n.Key == "thisobject") ||
				ctx.Kind == "form" && e.Form != nil && n.Key == e.Form.Main) {
				return e.extPrims0(ctx)[x.Key]
			}
		}
		if in := e.extAttrOf(x.X, fr, local); in.cls == extAttrRef {
			return e.extRefAttr(in.types, x.Key)
		}
	}
	return extAttr{}
}

// extAttrMember – свойство или метод (call) name реквизита a: у простого – исключение «Значение не является значением
// объектного типа», у ссылочного – метод коллекции или объекта – «Метод объекта не обнаружен», свойство, которого нет
// у объекта ни одного его типа, – «Поле объекта не обнаружено» (extNoRefField).
func (e *Engine) extAttrMember(a extAttr, name string, call bool) {
	switch {
	case a.cls == extAttrPrim:
		e.extRaise(ExtNotObject + " (" + name + ")")
	case a.cls == extAttrRef && call && extNotRefMethods[py.Lower(name)]:
		e.extRaise(NoMethod + " (" + name + ")")
	case a.cls == extAttrRef && !call:
		e.extNoRefField(a.types, name)
	}
}

// extProcOwns – свои имена процедуры (extProcOwn) по разобранной процедуре.
var extProcOwns sync.Map // *bsl.ProcAST → map[string]bool

// extProcOwn – параметры процедуры p и имена её Перем (в нижнем регистре); p nil или не разбирается – пусто.
func extProcOwn(p *bsl.Proc) map[string]bool {
	if p == nil {
		return nil
	}
	ast, err := p.AST()
	if err != nil || ast == nil {
		return nil
	}
	if got, ok := extProcOwns.Load(ast); ok {
		return got.(map[string]bool)
	}
	out := map[string]bool{}
	for _, q := range ast.Params {
		out[q.Key] = true
	}
	for _, s := range ast.Body {
		if d, ok := s.(*bsl.Var); ok {
			for _, n := range d.Names {
				out[n] = true
			}
		}
	}
	extProcOwns.Store(ast, out)
	return out
}

// extAttr – реквизит по метаданным: класс (extAttrClass) и типы XML (у ссылочного – для полей через ссылку; у
// стандартного простого – nil).
type extAttr struct {
	cls   uint8
	types []string
}

// extPrims0 – реквизиты простого и ссылочного типа объекта модуля ctx (имя в нижнем регистре; поле табличной части –
// «тч.поле»): модуль объекта – его метаданные, форма – метаданные объекта её основного реквизита. nil – объекта не
// знаем.
func (e *Engine) extPrims0(ctx *base.ModuleCtx) map[string]extAttr {
	if got, ok := e.extPrims[ctx]; ok {
		return got
	}
	var m *meta.Meta
	switch {
	case ctx.Kind == "object" && ctx.Obj != "" && !e.extStale(ctx.Type, ctx.Obj):
		m, _ = e.extObjMeta(ctx)
	case ctx.Kind == "form" && ctx == e.FormCtx && e.extFormObj() && !e.extStale(e.Meta.Meta.Kind, e.Meta.Meta.Name):
		m = e.Meta.Meta
	}
	var out map[string]extAttr
	if m != nil {
		out = extMetaAttrs(m)
	}
	if e.extPrims == nil {
		e.extPrims = map[*base.ModuleCtx]map[string]extAttr{}
	}
	e.extPrims[ctx] = out
	return out
}

// extMetaAttrs – реквизиты простого и ссылочного типа объекта m (extPrims0): свои, стандартные простого типа, Ссылка
// (тип – ссылка самого объекта) и поля табличных частей «тч.поле».
func extMetaAttrs(m *meta.Meta) map[string]extAttr {
	out := map[string]extAttr{}
	for n, a := range m.Attrs.All() {
		if c := extAttrClass(a.Types); c != 0 {
			out[py.Lower(n)] = extAttr{c, a.Types}
		}
	}
	if std := extPrimStd(m); std != nil {
		for _, n := range std {
			out[py.Lower(n)] = extAttr{cls: extAttrPrim}
		}
		if m.Kind != "BusinessProcess" && m.Kind != "Task" {
			own := extAttr{cls: extAttrRef}
			if m.Name != meta.NoName {
				own.types = []string{"cfg:" + m.Kind + "Ref." + m.Name}
			}
			out["ссылка"] = own
		}
	}
	for t, ts := range m.TS.All() {
		if ts == nil || ts.Cols == nil {
			continue
		}
		for c, a := range ts.Cols.All() {
			if cls := extAttrClass(a.Types); cls != 0 {
				out[py.Lower(t)+"."+py.Lower(c)] = extAttr{cls, a.Types}
			}
		}
	}
	return out
}

// extPrimStd – стандартные реквизиты объекта m простого типа при любых его свойствах (Код – строка или число):
// код и наименование – если у объекта они есть (длина не 0), номер – с длиной, Проведен – у проводимого документа
// (бенч мутантов 18:049 – «Объект.Наименование.Очистить()»).
func extPrimStd(m *meta.Meta) []string {
	var out []string
	num := func() {
		if m.StdLen == nil {
			return
		}
		if n, ok := m.StdLen.Get("Number"); ok && n > 0 {
			out = append(out, "Номер")
		}
	}
	switch m.Kind {
	case "Catalog", "ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes", "ExchangePlan":
		if m.Code {
			out = append(out, "Код")
		}
		if m.Description {
			out = append(out, "Наименование")
		}
	case "Document":
		num()
		out = append(out, "Дата")
		if m.Posting {
			out = append(out, "Проведен")
		}
	case "BusinessProcess":
		num()
		out = append(out, "Дата", "Стартован", "Завершен")
	case "Task":
		num()
		out = append(out, "Дата", "Выполнена")
		if m.Description {
			out = append(out, "Наименование")
		}
	default:
		return nil
	}
	return append(out, "ПометкаУдаления")
}

// extFormObj – основной реквизит формы – объект e.Meta («cfg:DocumentObject.Имя»).
func (e *Engine) extFormObj() bool {
	if e.Form == nil || e.Form.MainKind != "object" || e.Form.Attrs == nil || e.Meta == nil || e.Meta.Meta == nil {
		return false
	}
	a, ok := e.Form.Attrs.Get(e.Form.Main)
	if !ok || a == nil || len(a.Types) != 1 {
		return false
	}
	t := a.Types[0]
	return py.Lower(t[strings.LastIndex(t, ".")+1:]) == py.Lower(e.Meta.Name)
}
