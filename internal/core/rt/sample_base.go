// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/sample_base.py
package rt

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// sampleBaseState – поля раздела sample_base, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type sampleBaseState struct {
	// initDone – _init_procs заведён; initList – его значение (nil при initDone – None: обработчики не получены)
	initDone bool
	initList []smpInit
	// baseNamed – _base_named: (вид, имя в нижнем регистре) → base_named
	baseNamed map[Key2]bool
}

// smpInit – (модуль, процедура) обработчика создания базы (init_procs).
type smpInit struct {
	ctx  *base.ModuleCtx
	proc *bsl.Proc
}

// smpHandler – (модуль, процедура, план) base_handlers: whole – целиком (план None), иначе только операторы keep.
type smpHandler struct {
	ctx   *base.ModuleCtx
	proc  *bsl.Proc
	keep  bsl.Block
	whole bool
}

// smpMemo – sample["memo"] (forms.canvas._Memo): производный кеш исполнения – снимок базы примера (base.BaseDump) по
// ключу; нет – nil.
type smpMemo interface {
	Get(key string) any
	Put(key string, v any)
}

// smpBaseShared – _BASE_SHARED: поля исполнителя, которые код создания базы не меняет: разбор и кеши кода, входы
// сборки, сама база (Bases), стек вызовов (на выходе – как был); остальное изменяемое на время создания базы – копия
// (base_isolate). sh – общее для повторов run (в Python – переменные модуля); extConds – (base.Ext) текст условий
// кода (ext_when.go).
var smpBaseShared = []string{"sh", "Bases", "Mods", "Procs", "Catalog", "Globals", "Meta", "Sample", "Stack", "enums",
	"parsed", "BoolVars", "Ops", "Pretty", "Chain", "FormNames", "AttrNames", "ModVars", "Params", "Data", "Rights",
	"Session", "Changes", "SrcAnswers", "RecData", "Demand", "Derived", "WholeKnown", "Over", "SettingData", "Budgets",
	"initConstsGot", "predefMemo", "subKids", "argSlab", "extConds"}

// smpSelectArgs – _SELECT_ARGS: параметры Выбрать() менеджера по видам объекта базы примера (синтакс-помощник) –
// отборы и порядок выборки.
var smpSelectArgs = map[string][]string{
	"Catalog":                    {"родитель", "владелец", "отбор", "порядок"},
	"ChartOfCharacteristicTypes": {"родитель", "отбор", "порядок"},
	"ChartOfAccounts":            {"родитель", "отбор", "порядок"},
	"ChartOfCalculationTypes":    {"отбор", "порядок"},
}

// smpFill – INITIAL_FILL[k].
func smpFill(k string) string { return base.Get(base.InitialFill, k, "") }

// smpRecs – base["recs"].
func smpRecs(b *Dict) *Dict { return recAs[*Dict](dictGet(b, "recs")) }

// smpOrder – base["order"]: имена записей по порядку.
func smpOrder(b *Dict) []string {
	var out []string
	for _, x := range anyList(dictGet(b, "order")) {
		out = append(out, recAs[string](x))
	}
	return out
}

// smpOrderAdd – base["order"].append(name).
func smpOrderAdd(b *Dict, name string) {
	b.Set("order", append(recAs[[]any](dictGet(b, "order")), name))
}

// smpRef – rec["ref"].
func smpRef(rec *Dict) *base.Ref { return recAs[*base.Ref](dictGet(rec, "ref")) }

// smpRecAttrs – rec["attrs"].
func smpRecAttrs(rec *Dict) *Dict { return recAs[*Dict](dictGet(rec, "attrs")) }

// smpRecTs – rec["ts"].
func smpRecTs(rec *Dict) *Dict { return recAs[*Dict](dictGet(rec, "ts")) }

// smpRowDict – {c: x[1] for c, x in st.r(r).d.items() if not c.startswith("\x00")}: строка таблицы значений.
func smpRowDict(r base.Value, st *base.State) *Dict {
	d := NewDict()
	c, ok := r.(*base.Coll)
	if !ok {
		return d
	}
	for k, en := range st.R(c).P().All() {
		if !strings.HasPrefix(k, "\x00") {
			d.Set(k, en.V)
		}
	}
	return d
}

// ---------- база примера сразу после создания (пример мастера) ----------

// BaseOf – base_of: Пример мастера: записи объекта с предопределёнными данными в базе примера сразу после её создания –
// как их создаёт 1С: предопределённые элементы (Predefined.xml), начальное заполнение (соглашение БСП INITIAL_FILL,
// base_fill), затем обработчики обновления, которые 1С исполняет при создании базы и ...
// nil – None.
func (e *Engine) BaseOf(kind, name string) *Dict {
	if !e.Track || !slices.Contains(base.BaseKinds, kind) {
		return nil
	}
	m := e.metaRtOf(kind, name)
	if m == nil {
		return nil
	}
	if e.Bases == nil {
		e.Bases = py.NewDict[Key2, *Dict]()
	}
	key := Key2{kind, py.Lower(m.Name)}
	if got, ok := e.Bases.Get(key); ok {
		return got
	}
	memo, _ := dictGet(e.Sample, "memo").(smpMemo)
	lang := ""
	if l := e.metaRtLang(); l != nil {
		lang = metaRtStr(l[1])
	}
	mkey := "base:" + kind + "." + m.Name + ":" + lang
	if memo != nil {
		if got, ok := memo.Get(mkey).(*Dict); ok && got != nil {
			b := base.BaseLoad(got)
			e.Bases.Set(key, b)
			return b
		}
	}
	tree := e.PredefTree(kind, m.Name)
	mgr := e.Module("manager", kind, m.Name)
	fill := mgr != nil && mgr.Procs.Has(py.Lower(smpFill("proc")))
	if len(tree) == 0 && !fill {
		e.Bases.Set(key, nil)
		return nil
	}
	refType := base.Get(base.KindRef, kind, "") + "." + py.Lower(m.Name)
	recs := NewDict()
	b := NewDict("kind", kind, "name", m.Name, "ref_type", refType, "recs", recs, "order", []any{}, "sure", true,
		"state", "building")
	e.Bases.Set(key, b)
	for _, x := range tree {
		xn := recAs[string](dictGet(x, "name"))
		r := &base.Ref{Kind: "predef", Type: refType, Name: py.Lower(xn), Pres: dictGet(x, "title")}
		var par base.Value = &base.Ref{Kind: "empty", Type: refType}
		if p := dictGet(x, "parent"); truthy(p) {
			par = &base.Ref{Kind: "predef", Type: refType, Name: py.Lower(recAs[string](p))}
		}
		recs.Set(r.Name, NewDict("ref", r, "pname", xn, "ts", NewDict(),
			"attrs", NewDict("наименование", dictGet(x, "title"), "родитель", par, "этогруппа",
				truthy(dictGet(x, "folder")))))
		smpOrderAdd(b, r.Name)
	}
	rt := e.Rt()
	tok := rt.NextTok()
	work := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil,
		map[int64]*base.Body{}, map[int64]*base.Body{}, base.NewLog(nil, []int64{}, tok), tok)
	back := e.BaseIsolate()
	saved, w0, mark, budgets := rt.Tok, e.Work(), e.QuietMark(), e.Budgets
	// код создания базы – не формирование отчёта: база одна, при открытии формы её прочитали или при формировании
	pressing, chain, full := e.Pressing, e.PressChain, e.FullDepth
	func() {
		defer func() {
			rt.Tok, e.Budgets = saved, budgets
			e.Pressing, e.PressChain, e.FullDepth = pressing, chain, full
			e.Steps -= max(0, e.Work()-w0)
			e.QuietBack(mark)
			back()
		}()
		rt.Tok = tok
		// бюджеты – от обычных (база создана до сценария – и до истории базы с её увеличенными бюджетами)
		bs := make([]int, len(base.Budgets))
		for i, x := range base.Budgets {
			bs[i] = x * base.BaseBudgetX
		}
		e.Budgets, e.FullDepth = bs, 0
		e.Pressing, e.PressChain = false, false
		// создание базы – в новой базе после первого запуска, как в 1С, кто бы её ни прочитал первым (мастер,
		// история): в регистрах – только записанное кодом создания и параметры работы программы, которые первый
		// запуск пишет сам (FirstStart). Иначе база зависела от контекста первого чтения, а кеш на диске отдавал её
		// всем: «Организации» ERP из мастера – неполная (без параметра «идентификаторы обновлены» обработчик
		// создания тратил бюджет на полное обновление справочника идентификаторов), из истории ленты – полная
		e.BaseNew, e.BaseRegs = true, py.NewDict[Key2, baseRows]()
		e.baseFirstStart()
		if fill {
			e.baseFill(b, m, mgr, work)
		}
		for _, h := range e.baseHandlers(b) {
			e.baseHandlerRun(b, h, work)
		}
	}()
	b.Set("state", "done")
	if memo != nil {
		memo.Put(mkey, base.BaseDump(b))
	}
	return b
}

// BaseIsolate – base_isolate: Код создания базы примера – как в другом сеансе до сценария (base_of): на копии
// изменяемых данных прогона (наборы и записи примера, записи регистров, кеш функций с повторным использованием,
// временные таблицы запросов, прочитанное, журнал входов, счётчики), без журнала этапов и потока данных ...
// Поток данных выключается так: e.Trace = nil (крючки Flow – только при e.Trace.Flow != nil).
//
// Копия – как copy.deepcopy Python у словарей, списков и множеств вне smpBaseShared (smpCopier); возврат – всё поле
// исполнителя как было, кроме общих (их значения – те, что стали). Данные раздела queries копирует и возвращает он сам
// (qIsolate: счётчик ключей qUniq не откатывается – ключи, выданные в изоляции, не повторяются).
func (e *Engine) BaseIsolate() func() {
	saved := *e
	qBack := e.qIsolate()
	cp := &smpCopier{memo: map[smpCopyKey]reflect.Value{}}
	ev := reflect.ValueOf(e).Elem()
	skip := map[string]bool{"queriesState": true}
	for _, n := range smpBaseShared {
		skip[n] = true
	}
	for i := range ev.NumField() {
		if f := ev.Type().Field(i); !skip[f.Name] {
			fv := smpField(ev, i)
			fv.Set(cp.copy(fv))
		}
	}
	e.Trace = nil
	return func() {
		cur := *e
		*e = saved
		cv := reflect.ValueOf(&cur).Elem()
		for _, n := range smpBaseShared {
			f, _ := ev.Type().FieldByName(n)
			smpFieldAt(ev, f.Index).Set(smpFieldAt(cv, f.Index))
		}
		e.queriesState = cur.queriesState // qBack берёт счётчик из текущего
		qBack()
	}
}

// smpField – поле i структуры s для записи (неэкспортируемое – тоже).
func smpField(s reflect.Value, i int) reflect.Value {
	f := s.Field(i)
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

// smpFieldAt – поле по пути индексов (поле встроенной структуры).
func smpFieldAt(s reflect.Value, idx []int) reflect.Value {
	for _, i := range idx {
		s = smpField(s, i)
	}
	return s
}

// smpCopier – copy.deepcopy Python для изменяемых данных прогона (base_isolate): словари, списки, множества и записи
// пакета rt – новые, вложенные – тоже (общее внутри – одна копия: memo). Ключи словарей – те же (по ним индекс).
// Коллекции 1С, ссылки, разбор кода, модули и прочие объекты – те же: тело коллекции путь создания базы пишет в свои
// тела (State.W, своя метка пути), ссылки и разбор не меняются.
type smpCopier struct{ memo map[smpCopyKey]reflect.Value }

type smpCopyKey struct {
	p uintptr
	t reflect.Type
	n int
}

var (
	smpPyPkg = reflect.TypeOf(py.Dict[string, any]{}).PkgPath()
	smpRtPkg = reflect.TypeOf(Engine{}).PkgPath()
	// smpKeep – записи пакета rt, которые не копируются: исполнитель, общее для повторов, журнал этапов, метаданные
	// формы
	smpKeep = map[reflect.Type]bool{reflect.TypeOf(Engine{}): true, reflect.TypeOf(Shared{}): true,
		reflect.TypeOf(Trace{}): true, reflect.TypeOf(Meta{}): true}
)

// smpPyDict – тип – py.Dict[...].
func smpPyDict(t reflect.Type) bool {
	return t.PkgPath() == smpPyPkg && strings.HasPrefix(t.Name(), "Dict[")
}

func (c *smpCopier) copy(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		k := smpCopyKey{v.Pointer(), v.Type(), -1}
		if x, ok := c.memo[k]; ok {
			return x
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		c.memo[k] = out
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), c.copy(it.Value()))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		k := smpCopyKey{v.Pointer(), v.Type(), v.Len()}
		if x, ok := c.memo[k]; ok {
			return x
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		c.memo[k] = out
		for i := range v.Len() {
			out.Index(i).Set(c.copy(v.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			out.Index(i).Set(c.copy(v.Index(i)))
		}
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		switch v.Elem().Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Struct, reflect.Array:
			out := reflect.New(v.Type()).Elem()
			out.Set(c.copy(v.Elem()))
			return out
		}
		return v
	case reflect.Pointer:
		t := v.Type().Elem()
		if v.IsNil() || t.Kind() != reflect.Struct || !(smpPyDict(t) || t.PkgPath() == smpRtPkg && !smpKeep[t]) {
			return v
		}
		k := smpCopyKey{v.Pointer(), v.Type(), -1}
		if x, ok := c.memo[k]; ok {
			return x
		}
		out := reflect.New(t)
		c.memo[k] = out
		out.Elem().Set(v.Elem())
		c.fields(out.Elem())
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		c.fields(out)
		return out
	}
	return v
}

// fields – поля записи s (своя копия) – копиями; у py.Dict ключи и индекс – те же значения в новых срезе и словаре.
func (c *smpCopier) fields(s reflect.Value) {
	t := s.Type()
	dict := smpPyDict(t)
	for i := range s.NumField() {
		f := smpField(s, i)
		if dict && t.Field(i).Name != "vals" {
			switch f.Kind() {
			case reflect.Slice:
				if !f.IsNil() {
					x := reflect.MakeSlice(f.Type(), f.Len(), f.Len())
					reflect.Copy(x, f)
					f.Set(x)
				}
			case reflect.Map:
				if !f.IsNil() {
					x := reflect.MakeMapWithSize(f.Type(), f.Len())
					for it := f.MapRange(); it.Next(); {
						x.SetMapIndex(it.Key(), it.Value())
					}
					f.Set(x)
				}
			}
			continue
		}
		f.Set(c.copy(f))
	}
}

// baseCall – base_call: База примера: вызов кода создания базы на её пути (work) со своим бюджетом. Не исполнен до
// конца (откат, исключение, вызовы вне бюджета) – база не полная (незаданное в ней – неизвестно).
func (e *Engine) baseCall(b *Dict, ctx *base.ModuleCtx, key string, vals []base.Value, work *base.State) {
	n0, cut0 := len(e.Skipped), e.Cut.Copy()
	pn := key
	if p, ok := ctx.Procs.Get(key); ok && p != nil {
		pn = p.Name
	}
	name := ctx.Name + "." + pn
	failed := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				switch r.(type) {
				case *base.Restart, *base.Raise:
					failed = true
				default:
					panic(r)
				}
			}
		}()
		e.Foreign(ctx, key, make([]bsl.Expr, len(vals)), work, slices.Clone(vals), 0)
	}()
	if failed {
		e.baseUnsure(b, name+" – исключение или откат")
		return
	}
	if len(e.Skipped) > n0 || e.Cut.Len() > cut0.Len() {
		var what []string
		for _, k := range e.Cut.Items() {
			if !cut0.Has(k) {
				what = append(what, k)
			}
		}
		slices.Sort(what)
		if len(what) > 3 {
			what = what[:3]
		}
		if len(what) == 0 {
			what = e.Skipped[n0:min(n0+3, len(e.Skipped))]
		}
		e.baseUnsure(b, name+" – вызовы вне бюджета: "+strings.Join(what, ", "))
	}
}

// baseUnsure – base_unsure: База примера не полная (незаданное в ней – неизвестно); первая причина – в базе (why): её
// показывает пробел платформы, когда неполнота делает неизвестным прочитанное (q_whole, base_value).
func (e *Engine) baseUnsure(b *Dict, why string) {
	b.Set("sure", false)
	if !b.Has("why") {
		b.Set("why", why)
	}
}

// BaseGap – base_gap: Неполная база примера сделала неизвестным прочитанное – пробел платформы: объект и первая
// причина.
func (e *Engine) BaseGap(b *Dict) {
	kind := recAs[string](dictGet(b, "kind"))
	why := recAs[string](dictGet(b, "why"))
	if why == "" {
		why = "код создания исполнен не до конца"
	}
	e.Gap("база примера не полная", base.Get(base.RuKinds, kind, kind)+"."+recAs[string](dictGet(b, "name"))+": "+why)
}

// BaseBuilding – base_building: База примера объекта ссылочного типа ref_type, которая сейчас создаётся (base_of:
// «building»), | None.
// nil – None.
func (e *Engine) BaseBuilding(refType string) *Dict {
	for _, b := range e.Bases.Values() {
		if b != nil && dictGet(b, "state") == "building" && dictGet(b, "ref_type") == refType {
			return b
		}
	}
	return nil
}

// BaseSelect – base_select: Менеджер.Выбрать(...), пока база примера создаётся: записи этой базы (других в новой базе
// 1С нет) с отбором по родителю, владельцу и реквизитам (Отбор – структура «реквизит – значение») и порядком
// («Наименование Убыв, Код»), как у платформы → ключи записей по порядку | None – параметр или ...
// nil – None.
func (e *Engine) BaseSelect(b *Dict, vals []base.Value, st *base.State) []string {
	names := smpSelectArgs[recAs[string](dictGet(b, "kind"))]
	if len(vals) > len(names) {
		return nil
	}
	got := map[string]base.Value{}
	for i, v := range vals {
		got[names[i]] = v
	}
	type cond struct {
		f    string
		want base.Value
	}
	var conds []cond
	for _, k := range []string{"родитель", "владелец"} {
		if got[k] != nil {
			conds = append(conds, cond{k, got[k]})
		}
	}
	flt, order := got["отбор"], got["порядок"]
	if flt != nil {
		var body *base.Body
		if c, ok := flt.(*base.Coll); ok && (c.Kind == "struct" || c.Kind == "fstruct") {
			body = st.R(c)
		}
		if body == nil || body.Partial != 0 {
			return nil
		}
		for k, en := range body.P().All() {
			if !strings.HasPrefix(k, "\x00") {
				conds = append(conds, cond{base.Get(base.StdAlias, k, k), en.V})
			}
		}
	}
	ord, isStr := order.(string)
	if order != nil && !isStr {
		return nil
	}
	rt := e.Rt()
	recs := smpRecs(b)
	keys := []string{}
	for _, k := range smpOrder(b) {
		hit := true
		for _, c := range conds {
			r := rt.Eq1C(e.baseValue(b, recAs[*Dict](dictGet(recs, k)), c.f), c.want)
			if r == base.U {
				return nil
			}
			if !truthy(r) {
				hit = false
				break
			}
		}
		if hit {
			keys = append(keys, k)
		}
	}
	var items [][]string
	for _, x := range strings.Split(ord, ",") {
		if py.Strip(x) != "" {
			items = append(items, strings.FieldsFunc(x, py.IsSpace))
		}
	}
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		f := py.Lower(item[0])
		f = base.Get(base.StdAlias, f, f)
		by := map[string]base.QSortKey{}
		for _, k := range keys {
			x := e.baseValue(b, recAs[*Dict](dictGet(recs, k)), f)
			switch x.(type) {
			case nil, string, bool, *base.Date:
			default:
				if x != base.NULL && !base.Num(x) {
					return nil
				}
			}
			by[k] = base.QSortKeyOf(x)
		}
		desc := len(item) > 1 && (py.Lower(item[1]) == "убыв" || py.Lower(item[1]) == "desc")
		slices.SortStableFunc(keys, func(a, b string) int {
			x, y := by[a], by[b]
			if desc {
				x, y = y, x
			}
			if x.Less(y) {
				return -1
			}
			if y.Less(x) {
				return 1
			}
			return 0
		})
	}
	return keys
}

// baseFill – base_fill: База примера: начальное заполнение (соглашение БСП INITIAL_FILL), как его исполняет 1С при
// создании базы. Настройки заполнения (процедура менеджера и общего переопределяемого модуля) – ключевой реквизит
// строки и заполнение элемента. Таблицу «Элементы» заполняют процедура менеджера целиком и та же процедура общего
// переопределяемого модуля (первый параметр – полное имя объекта). Строка с именем предопределённого – этот элемент,
// иначе – элемент с тем же значением ключевого реквизита (созданный раньше), иначе новый элемент. Элементу – значения
// строки, которые 1С переносит (заполненные; булево – любое; составной тип – не Неопределено), Родитель строкой –
// элемент с этим ключом, табличные части – строки строки; затем заполнение элемента (если включено). Строки
// неизвестны – база не полная.
func (e *Engine) baseFill(b *Dict, m *meta.Meta, mgr *base.ModuleCtx, work *base.State) {
	rt := e.Rt()
	kind, name := recAs[string](dictGet(b, "kind")), m.Name
	full := base.Get(base.RuKinds, kind, "") + "." + name
	over := e.Module("common", "", smpFill("overridable"))
	extra0 := rt.Empty("struct")
	sets := rt.NewColl("struct", base.PropsOf(
		py.Lower(smpFill("item_setting")), base.E(smpFill("item_setting"), false),
		py.Lower(smpFill("key_setting")), base.E(smpFill("key_setting"), smpFill("key")),
		py.Lower(smpFill("extra_setting")), base.E(smpFill("extra_setting"), extra0)), 0, false)
	type call struct {
		ctx  *base.ModuleCtx
		args []base.Value
	}
	for _, c := range []call{{mgr, []base.Value{sets}}, {over, []base.Value{full, sets}}} {
		if c.ctx != nil && c.ctx.Procs.Has(py.Lower(smpFill("settings"))) {
			e.baseCall(b, c.ctx, py.Lower(smpFill("settings")), c.args, work)
		}
	}
	sd := work.R(sets).P()
	setting := func(k string, def base.Value) base.Value {
		if en, ok := sd.Get(py.Lower(smpFill(k))); ok {
			return en.V
		}
		return def
	}
	keyV := setting("key_setting", smpFill("key"))
	itemOn := setting("item_setting", false)
	extra := setting("extra_setting", nil)
	keyAttr, keyOk := keyV.(string)
	_, itemBool := itemOn.(bool)
	if !keyOk || keyAttr == "" || !itemBool {
		e.baseUnsure(b, "настройки начального заполнения неизвестны")
		if !keyOk || keyAttr == "" {
			keyAttr = smpFill("key")
		}
	}
	elems, tables := e.fillTables(kind, m)
	var lang1 base.Value = ""
	if l := anyList(dictGet(e.Sample, "language")); len(l) > 0 {
		lang1 = l[1]
	}
	var codes *base.Coll
	if truthy(lang1) {
		codes = rt.NewColl("array", &base.List{V: []base.Value{lang1}}, 0, false)
	} else {
		codes = rt.NewColl("array", nil, 1, false)
	}
	if x, ok := extra.(*base.Coll); ok && x.Kind == "struct" {
		work.W(x).P().Set("предопределенныеданные", base.E("ПредопределенныеДанные", elems))
	}
	for _, c := range []call{{mgr, []base.Value{codes, elems, tables}}, {over, []base.Value{full, codes, elems, tables}}} {
		if c.ctx != nil && c.ctx.Procs.Has(py.Lower(smpFill("proc"))) {
			e.baseCall(b, c.ctx, py.Lower(smpFill("proc")), c.args, work)
		}
	}
	body := work.R(base.VtRows(elems, work))
	if body.Partial != 0 {
		e.baseUnsure(b, "строки начального заполнения неизвестны")
	}
	attrs := map[string]*meta.Attr{}
	for n, a := range m.Attrs.All() {
		attrs[py.Lower(n)] = a
	}
	var tsNames []string
	tsSet := map[string]bool{}
	for n := range m.TS.All() {
		if !tsSet[py.Lower(n)] {
			tsSet[py.Lower(n)] = true
			tsNames = append(tsNames, py.Lower(n))
		}
	}
	recs := smpRecs(b)
	refType := recAs[string](dictGet(b, "ref_type"))
	keyLow, fkeyLow := py.Lower(keyAttr), py.Lower(smpFill("key"))
	keys := map[string]string{}
	type doneRec struct {
		rec *Dict
		row base.Value
	}
	var done []doneRec
	for i, row := range body.L().V {
		d := smpRowDict(row, work)
		pname, kval := dictGet(d, fkeyLow), dictGet(d, keyLow)
		if pname == base.U || kval == base.U {
			e.baseUnsure(b, "у строки начального заполнения неизвестен ключ")
			continue
		}
		var rec *Dict
		ps, pok := pname.(string)
		ks, kok := kval.(string)
		if pok && recs.Has(py.Lower(ps)) && smpRef(recAs[*Dict](dictGet(recs, py.Lower(ps)))).Kind == "predef" {
			rec = recAs[*Dict](dictGet(recs, py.Lower(ps)))
		} else if kok {
			if rn, ok := keys[py.Lower(ks)]; ok {
				rec = recAs[*Dict](dictGet(recs, rn))
			}
		}
		if rec == nil {
			rname := "#" + strconv.Itoa(i+1)
			if kok && ks != "" && keyLow != fkeyLow {
				rname = py.Lower(ks)
			}
			var pres base.Value
			if s, ok := dictGet(d, "наименование").(string); ok {
				pres = s
			}
			isFolder, _ := dictGet(d, "этогруппа").(bool)
			rec = NewDict("ref", &base.Ref{Kind: "base", Type: refType, Name: rname, Pres: pres}, "pname", "",
				"ts", NewDict(), "attrs", NewDict("этогруппа", isFolder, "родитель",
					&base.Ref{Kind: "empty", Type: refType}))
			recs.Set(rname, rec)
			smpOrderAdd(b, rname)
		}
		if kok && ks != "" {
			keys[py.Lower(ks)] = smpRef(rec).Name
		}
		ra := smpRecAttrs(rec)
		for k, v := range d.All() {
			switch k {
			case "ссылка", "родитель", "предопределенный", "имяпредопределенныхданных", "этогруппа":
				continue
			}
			if tsSet[k] {
				continue
			}
			var types []string
			if a := attrs[k]; a != nil {
				types = a.Types
			}
			if v == base.U {
				ra.Set(k, base.U)
			} else if len(types) > 1 {
				if v != nil {
					ra.Set(k, v)
				}
			} else if _, isB := v.(bool); isB || rt.Filled(v, work) == true {
				ra.Set(k, v)
			}
		}
		par := dictGet(d, "родитель")
		if s, ok := par.(string); ok && s != "" {
			pk := keys[py.Lower(s)]
			if pk == "" && recs.Has(py.Lower(s)) {
				pk = py.Lower(s)
			}
			if pk != "" {
				ra.Set("родитель", smpRef(recAs[*Dict](dictGet(recs, pk))))
			} else {
				ra.Set("родитель", base.U)
			}
		} else if r, ok := par.(*base.Ref); ok && r.Kind != "empty" || par == base.U {
			ra.Set("родитель", par)
		}
		// табличные части – по порядку метаданных (в Python – обход множества имён; порядок на итог не влияет:
		// строки ложатся в словарь записи по имени)
		for _, t := range tsNames {
			vt, ok := dictGet(d, t).(*base.Coll)
			if !ok || vt.Kind != "p:vt" {
				continue
			}
			sure, unsure := e.Iterate(vt, work)
			if unsure {
				e.baseUnsure(b, "строки табличной части неизвестны")
			}
			if len(sure) > 0 {
				rows := make([]any, len(sure))
				for j, r := range sure {
					rows[j] = smpRowDict(r, work)
				}
				smpRecTs(rec).Set(t, rows)
			}
		}
		done = append(done, doneRec{rec, row})
	}
	if itemOn == true {
		for _, x := range done {
			obj := e.BaseObject(b, x.rec)
			for _, c := range []call{{mgr, []base.Value{obj, x.row, extra}},
				{over, []base.Value{full, obj, x.row, extra}}} {
				if c.ctx != nil && c.ctx.Procs.Has(py.Lower(smpFill("item"))) {
					e.baseCall(b, c.ctx, py.Lower(smpFill("item")), c.args, work)
				}
			}
			e.baseWrite(b, x.rec, obj, work)
		}
	}
}

// fillTables – fill_tables: Таблица «Элементы» начального заполнения (колонки – стандартные реквизиты, реквизиты,
// табличные части) и структура пустых таблиц табличных частей – как их готовит БСП.
func (e *Engine) fillTables(kind string, m *meta.Meta) (elems, tables *base.Coll) {
	rt := e.Rt()
	std := []string{"Ссылка", "ПометкаУдаления", "Предопределенный", "ИмяПредопределенныхДанных"}
	if m.Code {
		std = append(std, "Код")
	}
	if m.Description {
		std = append(std, "Наименование")
	}
	if m.Hierarchical {
		std = append(std, "Родитель", "ЭтоГруппа")
	}
	if len(m.Owners) > 0 {
		std = append(std, "Владелец")
	}
	if kind == "ChartOfCharacteristicTypes" {
		std = append(std, "ТипЗначения")
	}
	var cols []base.Value
	for _, n := range std {
		cols = append(cols, rt.VtCol(n, nil, ""))
	}
	for n, a := range m.Attrs.All() {
		cols = append(cols, rt.VtCol(n, smpTd(a.Types), ""))
	}
	for n := range m.TS.All() {
		cols = append(cols, rt.VtCol(n, &base.TypeDesc{Names: []string{"таблицазначений"}}, ""))
	}
	elems = rt.Vt(cols)
	props := base.NewProps()
	for n, tm := range m.TS.All() {
		tcols := []base.Value{rt.VtCol("НомерСтроки", nil, "")}
		for c, a := range recCols(tm).All() {
			tcols = append(tcols, rt.VtCol(c, smpTd(a.Types), ""))
		}
		props.Set(py.Lower(n), base.E(n, rt.Vt(tcols)))
	}
	return elems, rt.NewColl("struct", props, 0, false)
}

// initProcs – init_procs: База примера: процедуры обработчиков, которые 1С исполняет при создании базы
// (INITIAL_HANDLERS, порядок – source.initial_handlers), → [(модуль, процедура)] | None (ok = false) – обработчики не
// получены. Раз на прогон. sample["init_handlers"] – func() []any или func() []*Dict ({"proc": "Модуль.Процедура" |
// «Вид.Объект.Процедура»}).
func (e *Engine) initProcs() ([]smpInit, bool) {
	if !e.initDone {
		var handlers []*Dict
		got := true
		switch fn := dictGet(e.Sample, "init_handlers").(type) {
		case func() []any:
			if err := base.CatchAny(func() {
				for _, h := range fn() {
					handlers = append(handlers, recAs[*Dict](h))
				}
			}); err != nil {
				got = false
			}
		case func() []*Dict:
			if err := base.CatchAny(func() { handlers = fn() }); err != nil {
				got = false
			}
		}
		var out []smpInit
		if got {
			out = []smpInit{}
		}
		for _, h := range handlers {
			p := dictGet(h, "proc")
			s := ""
			if truthy(p) {
				s = metaRtStr(p)
			}
			bits := strings.Split(s, ".")
			var ctx *base.ModuleCtx
			if len(bits) == 2 {
				ctx = e.Module("common", "", bits[0])
			} else if t := base.Get(base.MetaColl, py.Lower(bits[0]), ""); len(bits) == 3 && t != "" {
				ctx = e.Module("manager", t, bits[1])
			} else {
				continue
			}
			if ctx == nil {
				continue
			}
			if proc, ok := ctx.Procs.Get(py.Lower(bits[len(bits)-1])); ok && proc != nil {
				out = append(out, smpInit{ctx, proc})
			}
		}
		e.initDone, e.initList = true, out
	}
	return e.initList, e.initList != nil
}

// BaseNamed – base_named: База примера: обработчик создания базы (init_procs) называет объект – сам или процедурой
// своего модуля, – при создании базы 1С может его заполнить; обработчики не получены – тоже может.
func (e *Engine) BaseNamed(kind, name string) bool {
	if e.baseNamed == nil {
		e.baseNamed = map[Key2]bool{}
	}
	key := Key2{kind, py.Lower(name)}
	if v, ok := e.baseNamed[key]; ok {
		return v
	}
	procs, ok := e.initProcs()
	pat := base.MentionRe(kind, name)
	hit := !ok
	for _, x := range procs {
		if hit {
			break
		}
		hit = smpNames(pat, x.ctx, x.proc)
	}
	e.baseNamed[key] = hit
	return hit
}

// smpNames – pat.search(proc.text) or any(pat.search(ctx.procs[c].text) for c in _local_calls(proc.text) if c in
// ctx.procs): процедура называет объект сама или процедурой своего модуля.
func smpNames(pat *pyre.Regexp, ctx *base.ModuleCtx, proc *bsl.Proc) bool {
	if pat.Search(proc.Text) != nil {
		return true
	}
	for c := range base.LocalCalls(proc.Text) {
		if p, ok := ctx.Procs.Get(c); ok && pat.Search(p.Text) != nil {
			return true
		}
	}
	return false
}

// baseHandlers – base_handlers: База примера: обработчики обновления, которые 1С исполняет при создании базы
// (INITIAL_HANDLERS, порядок – source.initial_handlers) и которые касаются объекта базы, → [(модуль, процедура, план)]:
// обработчик, где объект назван не только в вызовах (текст запроса, тип, менеджер в выражении), – целиком; где объект
// достижим только вызовами его менеджера или процедур того же модуля, которые его называют, – только эти операторы
// (как блок элемента в predef_fill: пропущенное объекта не касается).
func (e *Engine) baseHandlers(b *Dict) []smpHandler {
	kind, name := recAs[string](dictGet(b, "kind")), recAs[string](dictGet(b, "name"))
	pat := base.MentionRe(kind, name)
	colls := map[string]bool{}
	for n, t := range base.MetaColl.All() {
		if t == kind {
			colls[n] = true
		}
	}
	var out []smpHandler
	procs, _ := e.initProcs()
	for _, x := range procs {
		if !smpNames(pat, x.ctx, x.proc) {
			continue
		}
		ast, err := procAST(x.proc)
		if err != nil {
			continue
		}
		var keep bsl.Block
		whole := false
		for _, s := range ast.Body {
			calls, other := base.ObjStmt(s, pat, colls, py.Lower(name), x.ctx)
			if other {
				whole = true
			} else if calls {
				keep = append(keep, s)
			}
		}
		if whole {
			out = append(out, smpHandler{ctx: x.ctx, proc: x.proc, whole: true})
		} else if len(keep) > 0 {
			out = append(out, smpHandler{ctx: x.ctx, proc: x.proc, keep: keep})
		}
	}
	return out
}

// baseHandlerRun – base_handler_run: База примера: обработчик создания базы (base_handlers) – целиком или только
// операторы, которые касаются объекта (локальная переменная до присваивания в срезе – неизвестна).
func (e *Engine) baseHandlerRun(b *Dict, h smpHandler, work *base.State) {
	if h.whole {
		ast, err := procAST(h.proc)
		if err != nil {
			startThrow(err)
		}
		e.baseCall(b, h.ctx, py.Lower(h.proc.Name), make([]base.Value, len(ast.Params)), work)
		return
	}
	ast, err := procAST(h.proc)
	if err != nil {
		startThrow(err)
	}
	p := h.proc
	part := bsl.NewProcAST(p.Name, p.Annots, p.Text, p.Line, p.Origin, p.Exec,
		&bsl.ProcAST{Params: ast.Params, Body: slices.Clone(h.keep)})
	sl := base.NewModuleCtx(h.ctx.Kind, h.ctx.Name, nil, h.ctx.Type, e.Rt().Mech.Exec)
	sl.Obj, sl.Vars, sl.Procs = h.ctx.Obj, h.ctx.Vars, h.ctx.Procs.Copy()
	sl.Procs.Set("\x00срез", part)
	e.baseCall(b, sl, "\x00срез", make([]base.Value, len(ast.Params)), work)
}

// ---------- константы базы после первого запуска ----------

// smpConstNamed – _CONST_NAMED: запись константы с именем в тексте модуля: Константы.Имя.Установить(...) (initConsts:
// недосчитанный обработчик).
var smpConstNamed = pyre.MustCompile(`(?<![\w.])(?:Константы|Constants)\s*\.\s*(\w+)\s*\.\s*(?:Установить|Set)\s*\(`,
	pyre.I)

// initConstsRes – _init_consts: константы, которые записал первый запуск базы: consts – {имя в нижнем регистре:
// значение}, sure – исполнено до конца, why – первая причина неполноты; done = false – идёт само начальное заполнение
// ({} Python).
type initConstsRes struct {
	consts *py.Dict[string, base.Value]
	sure   bool
	why    string
	done   bool
}

// initConst – init_const: База с историей – база после первого запуска: значение константы low (имя в нижнем
// регистре), которое записало начальное заполнение (initConsts), → значение | U – записало неизвестным или могло
// записать недосчитанным обработчиком | Missing – не записало (не база с историей; идёт само начальное заполнение).
func (e *Engine) initConst(low string) base.Value {
	got := e.initConsts()
	if got == nil {
		return base.Missing
	}
	if v, ok := got.consts.Get(low); ok {
		return v
	}
	return base.Missing
}

// initConsts – init_consts: База с историей – база после первого запуска: константы, которые записал первый запуск, –
// как у 1С: из обработчиков обновления, которые 1С исполняет при создании базы (INITIAL_HANDLERS, порядок –
// source.initial_handlers), только операторы, которые пишут константы (Константы.Имя.Установить,
// Константы[Имя].Установить – сами или процедурой того же модуля; имя константы бывает вычисленным – срез по
// упоминанию имени, как у baseHandlers, не годится); затем константы данных сценария – записью поверх (базу после
// первого запуска настроили: обработчики менеджера значения ставят зависящие от неё константы). Исполнение – как
// создание базы (BaseOf): BaseIsolate, новая база после первого запуска (константы в ней не заданы), бюджеты
// ×BaseBudgetX, не в бюджет сценария; раз на сборку, снимок – производным кешем (sample["memo"]). nil – не база с
// историей или идёт само начальное заполнение.
func (e *Engine) initConsts() *initConstsRes {
	if !(e.Track && e.BaseNew) {
		return nil
	}
	if got := e.initConstsGot; got != nil {
		if !got.done {
			return nil // идёт само начальное заполнение: константы ещё не записаны
		}
		return got
	}
	data := py.NewDict[string, any]()
	for k, v := range e.Data.All() {
		if l := py.Lower(py.Strip(k)); strings.HasPrefix(l, "константы.") || strings.HasPrefix(l, "constants.") {
			_, rest, _ := strings.Cut(k, ".")
			data.Set(py.Strip(rest), v)
		}
	}
	memo, _ := dictGet(e.Sample, "memo").(smpMemo)
	lang := ""
	if l := e.metaRtLang(); l != nil {
		lang = metaRtStr(l[1])
	}
	items := make([]any, 0, data.Len())
	for _, k := range slices.Sorted(slices.Values(data.Keys())) {
		v, _ := data.Get(k)
		items = append(items, []any{k, v})
	}
	// ключ – только в памяти процесса (Go, canvasMemo): текст значений Go, а не json.dumps Python
	sum := sha1.Sum([]byte(fmt.Sprintf("%#v", []any{lang, items})))
	mkey := "base:Константы:" + hex.EncodeToString(sum[:])[:16]
	if memo != nil {
		if hit, ok := memo.Get(mkey).(*Dict); ok && hit != nil {
			consts := py.NewDict[string, base.Value]()
			if src, ok := dictGet(hit, "consts").(*Dict); ok {
				for k, v := range src.All() {
					consts.Set(k, base.BaseUnval(v))
				}
			}
			why, _ := dictGet(hit, "why").(string)
			e.initConstsGot = &initConstsRes{consts: consts, sure: dictGet(hit, "sure") == true, why: why, done: true}
			return e.initConstsGot
		}
	}
	e.initConstsGot = &initConstsRes{}
	res := NewDict("consts", nil, "sure", true)
	procs, ok := e.initProcs()
	if !ok {
		res.Set("sure", false)
		res.Set("why", "обработчики создания базы не получены")
	}
	var plan []smpHandler
	for _, x := range procs {
		ast, err := procAST(x.proc)
		if err != nil {
			continue
		}
		writers := base.ConstWriters(x.ctx)
		var keep bsl.Block
		for _, s := range ast.Body {
			if base.ConstStmt(s, writers) {
				keep = append(keep, s)
			}
		}
		if len(keep) > 0 {
			plan = append(plan, smpHandler{ctx: x.ctx, proc: x.proc, keep: keep})
		}
	}
	rt := e.Rt()
	tok := rt.NextTok()
	work := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil,
		map[int64]*base.Body{}, map[int64]*base.Body{}, base.NewLog(nil, []int64{}, tok), tok)
	back := e.BaseIsolate()
	saved, w0, mark, budgets := rt.Tok, e.Work(), e.QuietMark(), e.Budgets
	pressing, chain, full := e.Pressing, e.PressChain, e.FullDepth
	over, recData := e.Over, e.RecData
	var consts *py.Dict[string, base.Value]
	func() {
		defer func() {
			rt.Tok, e.Budgets = saved, budgets
			e.Pressing, e.PressChain, e.FullDepth = pressing, chain, full
			e.Over, e.RecData = over, recData
			e.Steps -= max(0, e.Work()-w0)
			e.QuietBack(mark)
			back()
		}()
		rt.Tok = tok
		bs := make([]int, len(base.Budgets))
		for i, x := range base.Budgets {
			bs[i] = x * base.BaseBudgetX
		}
		e.Budgets, e.FullDepth = bs, 0
		e.Pressing, e.PressChain = false, false
		// первый запуск – до сценария, кто бы ни прочитал константу первым: без его допущений, неизвестных ветвлений,
		// бюджетов и памяти о вызовах; вызов вне бюджета вдвое – откат вызова (а не повтор исполнения формы); код базы
		// исполняется по-настоящему (история: запрос не по строкам – неизвестен)
		e.Uncertain, e.Assume, e.NestedFork, e.HistoryRun = 0, false, true, true
		e.BudgetEnd, e.BudgetHard, e.BudgetBase = OptInt{}, OptInt{}, OptInt{}
		e.MovPosting, e.MovChanging = false, false
		e.Over, e.spent, e.ReuseCache, e.Action0 = py.NewDict[string, int](), nil, py.NewDict[ReuseKey, base.Value](), w0
		// новая база после первого запуска (BaseOf): константы в ней не заданы – ни кодом, ни данными сценария,
		// записей примера ещё нет
		e.BaseNew, e.BaseRegs, e.BaseConsts, e.Consts = true, py.NewDict[Key2, baseRows](),
			py.NewDict[string, base.Value](), map[string]base.Value{}
		e.RecData = py.NewDict[string, []any]()
		e.baseFirstStart()
		maybe := map[string]bool{}
		for _, h := range plan {
			e.Action0 = e.Work() // обработчик – своё действие (MaxSteps)
			one := NewDict("sure", true)
			e.baseHandlerRun(one, h, work)
			if dictGet(one, "sure") != true {
				// обработчик исполнен не до конца: константы, которые его модуль называет, могли быть записаны
				// пропущенным кодом – неизвестны (вычисленное имя пропущенной записи не узнать – пробел в why)
				why, _ := dictGet(one, "why").(string)
				if why == "" {
					why = h.ctx.Name + "." + h.proc.Name + " – не до конца"
				}
				e.baseUnsure(res, why)
				texts := make([]string, 0, h.ctx.Procs.Len())
				for _, p := range h.ctx.Procs.Values() {
					texts = append(texts, p.Text)
				}
				for _, m := range smpConstNamed.FindIter(strings.Join(texts, "\n")) {
					maybe[py.Lower(m.Group(1))] = true
				}
			}
		}
		ct := e.journalConstTypes()
		for name, v := range data.All() {
			var types []string
			if ct != nil {
				types = ct(name)
			}
			x := base.Value(v)
			if s, ok := v.(string); ok && len(types) > 0 {
				x = e.Convert(s, types, "Константы."+name)
			}
			if !smpWriteOk(func() { e.constWrite(name, x, work) }) {
				e.baseUnsure(res, "Константы."+name+" – данные сценария не записаны")
			}
		}
		consts = py.NewDict[string, base.Value]()
		for _, k := range slices.Sorted(maps.Keys(maybe)) {
			consts.Set(k, base.U)
		}
		for k, v := range e.BaseConsts.All() {
			consts.Set(k, v)
		}
	}()
	why, _ := dictGet(res, "why").(string)
	got := &initConstsRes{consts: consts, sure: dictGet(res, "sure") == true, why: why, done: true}
	e.initConstsGot = got
	if memo != nil {
		dump := NewDict()
		for k, v := range consts.All() {
			dump.Set(k, base.BaseVal(v))
		}
		memo.Put(mkey, NewDict("consts", dump, "sure", got.sure, "why", got.why))
	}
	return got
}

// smpWriteOk – try: f() except (_Restart, _Raise): False.
func smpWriteOk(f func()) (ok bool) {
	ok = true
	defer func() {
		if r := recover(); r != nil {
			switch r.(type) {
			case *base.Restart, *base.Raise:
				ok = false
			default:
				panic(r)
			}
		}
	}()
	f()
	return
}

// constWrite – const_write: Константы.Имя.Установить(Значение) в базе примера, как у платформы: запись менеджером
// значения константы – ПередЗаписью(Отказ) его модуля (ЭтотОбъект.Значение; записывается значение после обработчика),
// запись, ПриЗаписи(Отказ); Отказ – исключение «не удалось записать», константа – как была. Значение неизвестно или
// запись под неизвестным условием – константа неизвестна; записанное читает Const.
func (e *Engine) constWrite(name string, x base.Value, st *base.State) {
	rt := e.Rt()
	ctx := e.Module("valuemanager", "Constant", name)
	var events []string
	for _, k := range []string{"передзаписью", "призаписи"} {
		if ctx != nil && ctx.Has(k, false) {
			events = append(events, k)
		}
	}
	var work *base.State
	if len(events) > 0 {
		work = st.Fork()
		work.SetFrames([]*base.Vars{rt.NewVars(nil)})
		work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
		obj := rt.NewVars(nil)
		obj.Set("значение", x)
		obj.Set("обменданными", rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: false}}, false))
		obj.Set("дополнительныесвойства", rt.Empty("struct"))
		work.Obj = obj
	}
	if slices.Contains(events, "передзаписью") {
		if e.constEvent(ctx, "передзаписью", work) == true {
			e.Note("константа " + name + " не записана: ПередЗаписью – Отказ")
			panic(&base.Raise{What: "записать"})
		}
		if v, ok := work.Obj.Get("значение"); ok {
			x = v
		} else {
			x = base.U
		}
	}
	if e.BaseConsts == nil {
		e.BaseConsts = py.NewDict[string, base.Value]()
	}
	low := py.Lower(name)
	was, had := e.BaseConsts.Get(low)
	known := !(x == base.U || e.Uncertain != 0)
	switch x.(type) {
	case *base.Some, *base.Maybe, *base.Coll:
		known = false
	}
	if known {
		e.BaseConsts.Set(low, x)
	} else {
		e.BaseConsts.Set(low, base.U)
	}
	e.Eff++
	if slices.Contains(events, "призаписи") && e.constEvent(ctx, "призаписи", work) == true {
		if !had {
			e.BaseConsts.Delete(low)
		} else {
			e.BaseConsts.Set(low, was)
		}
		e.Note("константа " + name + " не записана: ПриЗаписи – Отказ")
		panic(&base.Raise{What: "записать"})
	}
}

// constEvent – const_event: Обработчик модуля менеджера значения константы (ПередЗаписью, ПриЗаписи) на пути work →
// Отказ. Запись константы – действие платформы, которое 1С исполняет до конца: обработчик – со своим бюджетом
// верхнего уровня, его работа – не в счёт вызывающего (как фоновое задание, bg_run): иначе цикл записи констант
// первого запуска (ERP – 118 констант, «ПриЗаписи» опций производства настраивают наборы свойств – сотни тысяч шагов)
// обрывался на первых тяжёлых обработчиках.
func (e *Engine) constEvent(ctx *base.ModuleCtx, key string, work *base.State) base.Value {
	fr := &base.Vars{}
	fr.Set("\x00отказ", false)
	work.Push(fr)
	w0 := e.Work()
	defer func() {
		work.Pop()
		if e.BudgetEnd.Ok {
			spent := e.Work() - w0
			e.BudgetEnd, e.BudgetHard = SomeInt(e.BudgetEnd.V+spent), SomeInt(e.BudgetHard.V+spent)
		}
	}()
	e.Foreign(ctx, key, []bsl.Expr{&bsl.N{Key: "\x00отказ", Name: "\x00отказ"}}, work, []base.Value{false}, 0)
	got, ok := work.FrameAt(work.NFrames() - 1).Get("\x00отказ")
	if !ok {
		return base.U
	}
	return got
}

// baseValue – base_value: Реквизит записи базы примера: заданный при создании базы, иначе пустое значение типа (база
// полная) или неизвестно; стандартные – по записи.
func (e *Engine) baseValue(b, rec *Dict, key string) base.Value {
	a := smpRecAttrs(rec)
	if v, ok := a.Get(key); ok {
		return v
	}
	ref := smpRef(rec)
	switch key {
	case "ссылка":
		return ref
	case "предопределенный":
		return ref.Kind == "predef"
	case "имяпредопределенныхданных", "predefineddataname":
		if s, ok := dictGet(rec, "pname").(string); ok && s != "" {
			return s
		}
		return ""
	}
	if !truthy(dictGet(b, "sure")) {
		e.BaseGap(b)
		return base.U
	}
	switch key {
	case "пометкаудаления", "этогруппа":
		return false
	case "код", "наименование":
		return ""
	}
	m := e.metaRtOf(recAs[string](dictGet(b, "kind")), recAs[string](dictGet(b, "name")))
	if m != nil {
		for n, x := range m.Attrs.All() {
			if py.Lower(n) == key {
				return base.EmptyValue(x.Types)
			}
		}
	}
	return base.U
}

// BaseRec – base_rec: (база, запись) ссылки на запись базы примера (предопределённую или созданную при создании базы) |
// None.
// nil, nil – None.
func (e *Engine) BaseRec(ref *base.Ref) (b, rec *Dict) {
	pref, low, _ := strings.Cut(ref.Type, ".")
	kind := base.Get(base.RefKind, pref, "")
	if !slices.Contains(base.BaseKinds, kind) {
		return nil, nil
	}
	b = e.BaseOf(kind, e.MetaProper(kind, low, low))
	if b == nil {
		return nil, nil
	}
	rec = recAs[*Dict](dictGet(smpRecs(b), ref.Name))
	if rec == nil {
		return nil, nil
	}
	return b, rec
}

// BaseAttr – base_attr: Пример мастера: реквизит записи базы примера служебно (мастер его не показывает, решения по
// нему не проверяет – это данные, которые 1С создала сама при создании базы).
// base.Missing – не служебно.
func (e *Engine) BaseAttr(ref *base.Ref, key string, allRecs bool) base.Value {
	key = base.Get(base.StdAlias, key, key)
	if key == "представление" || key == "presentation" {
		key = "наименование"
	}
	if ref.Kind == "predef" && !allRecs {
		pref, low, _ := strings.Cut(ref.Type, ".")
		kind := base.Get(base.RefKind, pref, "")
		if !slices.Contains(base.BaseKinds, kind) || e.PredefFill(kind, e.MetaProper(kind, low, low), ref.Name) != nil {
			return base.Missing
		}
	}
	b, rec := e.BaseRec(ref)
	if b == nil {
		return base.Missing
	}
	switch key {
	case "ссылка", "предопределенный", "имяпредопределенныхданных", "пометкаудаления", "этогруппа", "код",
		"наименование", "родитель":
	default:
		m := e.metaRtOf(recAs[string](dictGet(b, "kind")), recAs[string](dictGet(b, "name")))
		found := false
		if m != nil {
			for n := range m.Attrs.All() {
				if py.Lower(n) == key {
					found = true
					break
				}
			}
		}
		if !found {
			return base.Missing
		}
	}
	return e.baseValue(b, rec, key)
}

// BaseObject – base_object: Объект записи базы примера (ПолучитьОбъект, заполнение элемента): реквизиты и стандартные
// реквизиты записи сейчас, табличные части – её строки; Записать() (recobj_method) кладёт их обратно, пока база
// создаётся.
func (e *Engine) BaseObject(b, rec *Dict) *base.Coll {
	rt := e.Rt()
	kind, name := recAs[string](dictGet(b, "kind")), recAs[string](dictGet(b, "name"))
	m := e.metaRtOf(kind, name)
	ref := smpRef(rec)
	pname, _ := dictGet(rec, "pname").(string)
	d := base.NewProps()
	d.Set("\x00base", base.H(base.Tuple{kind, py.Lower(name)}))
	d.Set("\x00rec", base.H(ref.Name))
	d.Set("\x00type", base.H(py.Lower(base.Get(base.RuKinds, kind, ""))+"объект."+py.Lower(name)))
	d.Set("ссылка", base.Entry{Name: "Ссылка", V: ref, Implicit: true})
	d.Set("предопределенный", base.Entry{Name: "Предопределенный", V: ref.Kind == "predef", Implicit: true})
	d.Set("имяпредопределенныхданных", base.Entry{Name: "ИмяПредопределенныхДанных", V: pname, Implicit: true})
	d.Set("дополнительныесвойства", base.Entry{Name: "ДополнительныеСвойства", V: rt.Empty("struct"), Implicit: true})
	recips := rt.Pobj("recipients", []base.NV{{N: "АвтоЗаполнение", V: true}}, false)
	exch := rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: false}, {N: "Получатели", V: recips}}, false)
	d.Set("обменданными", base.Entry{Name: "ОбменДанными", V: exch, Implicit: true})
	for _, n := range []string{"Код", "Наименование", "Родитель", "ЭтоГруппа", "ПометкаУдаления"} {
		d.Set(py.Lower(n), base.E(n, e.baseValue(b, rec, py.Lower(n))))
	}
	if m != nil {
		for n := range m.Attrs.All() {
			d.Set(py.Lower(n), base.E(n, e.baseValue(b, rec, py.Lower(n))))
		}
		ts := smpRecTs(rec)
		for n, tm := range m.TS.All() {
			cols := recCols(tm)
			vcols := []base.Value{rt.VtCol("НомерСтроки", nil, "")}
			for c, x := range cols.All() {
				vcols = append(vcols, rt.VtCol(c, smpTd(x.Types), ""))
			}
			vt := rt.Vt(vcols)
			vt.B.P().Set("\x00ts", base.H(n))
			rows := base.VtRows(vt, nil).B.L()
			for i, x := range anyList(dictGet(ts, py.Lower(n))) {
				vals := recAs[*Dict](x)
				r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt),
					"номерстроки", base.E("НомерСтроки", int64(i+1))), 0, false)
				for _, c := range cols.Keys() {
					r.B.P().Set(py.Lower(c), base.E(c, dictGet(vals, py.Lower(c))))
				}
				rows.V = append(rows.V, r)
			}
			d.Set(py.Lower(n), base.Entry{Name: n, V: vt, Implicit: true})
		}
	}
	return rt.NewColl("p:recobj", d, 0, false)
}

// baseWrite – base_write: Записать() объекта записи базы, пока она создаётся: реквизиты и табличные части – в запись
// базы.
func (e *Engine) baseWrite(b, rec *Dict, obj *base.Coll, st *base.State) {
	m := e.metaRtOf(recAs[string](dictGet(b, "kind")), recAs[string](dictGet(b, "name")))
	d := st.R(obj).P()
	ra := smpRecAttrs(rec)
	for k, en := range d.All() {
		if !strings.HasPrefix(k, "\x00") && !en.Implicit {
			ra.Set(k, en.V)
		}
	}
	if m == nil {
		return
	}
	for n := range m.TS.All() {
		vt, ok := recEntryV(d, py.Lower(n)).(*base.Coll)
		if !ok || vt.Kind != "p:vt" {
			continue
		}
		sure, unsure := e.Iterate(vt, st)
		if unsure {
			e.baseUnsure(b, "строки табличной части неизвестны")
		}
		rows := make([]any, len(sure))
		for j, r := range sure {
			rows[j] = smpRowDict(r, st)
		}
		smpRecTs(rec).Set(py.Lower(n), rows)
	}
}

// RecobjMethod – recobj_method: Методы объекта записи базы примера (base_object) и объекта записи набора примера
// (set_object).
func (e *Engine) RecobjMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	d := st.R(c).P()
	if d.Has("\x00set") {
		return e.SetobjMethod(c, key, v, st)
	}
	bk := recHidden(d, "\x00base").(base.Tuple)
	bkind, bname := recAs[string](bk[0]), recAs[string](bk[1])
	switch key {
	case "записать", "write":
		b, _ := e.Bases.Get(Key2{bkind, bname})
		var rec *Dict
		if b != nil && dictGet(b, "state") == "building" {
			rec = recAs[*Dict](dictGet(smpRecs(b), recAs[string](recHidden(d, "\x00rec"))))
		}
		if rec != nil {
			e.baseWrite(b, rec, c, st)
		}
		return nil
	case "этоновый", "isnew":
		return false
	case "метаданные", "metadata":
		if m := e.metaRtOf(bkind, bname); m != nil {
			return &base.Sp{Kind: "meta", Name: bkind + "." + m.Name}
		}
		return base.U
	case "заблокировать", "lock", "прочитать", "read":
		return nil
	case "проверитьзаполнение", "checkfilling":
		return true
	}
	return base.U
}
