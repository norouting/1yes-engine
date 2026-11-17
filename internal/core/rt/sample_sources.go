// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/sample_sources.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// sampleSourcesState – поля раздела sample_sources, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type sampleSourcesState struct {
	// srcCanon – _src_canon: ключ без порядка условий отбора → ключ ответа; srcCanonN – ответов, когда построен
	srcCanon  map[string]string
	srcCanonN int
	// RecCtx – rec_ctx: запись, чьи поля и строки читаются (recOwned: «№N» подчинённого ей справочника); nil – None
	RecCtx *base.Ref
}

// SrcRead – src_read: Чтение из базы в примере мастера: src – (вид, объект, подтаблица | None, поле, уточнение) по
// метаданным, как в конфигурации; rec – запись (ссылка или номер записи запроса).
// src – (вид, объект, подтаблица | None, поле[, уточнение]); rec nil – None; def – base.Missing, если не передано.
// Уточнение – [][2]string (или кортеж пар); запись – Key2: ссылка {тип, имя}, запись запроса – {"#", номер строкой}.
func (e *Engine) SrcRead(src base.Tuple, types []string, k int, title string, rec any, def base.Value) base.Value {
	qual := smpQual(src)
	key := base.SrcKey(recTup(src, 0), recTup(src, 1), recTup(src, 2), recTup(src, 3), qual)
	low := py.Lower(key)
	ent, ok := e.Src.Get(low)
	if !ok {
		t := title
		if t == "" {
			t = recTup(src, 3)
		}
		ent = NewDict("key", key, "src", slices.Clone(src), "types", append([]string{}, types...), "title", t,
			"reads", int64(0), "vals", py.NewDict[Key2, base.Value](), "ex", py.NewDict[Key2, base.Value](),
			"direct", false)
		e.Src.Set(low, ent)
	}
	ent.Set("reads", recAs[int64](dictGet(ent, "reads"))+1)
	e.SrcLog = append(e.SrcLog, SrcLogEntry{Tag: low})
	if !truthy(dictGet(ent, "direct")) && !e.inSession() {
		ent.Set("direct", true)
	}
	r, isRec := rec.(Key2)
	if !isRec {
		r = Key2{"#", strconv.Itoa(k)}
	}
	rk := SrcValKey{Src: low, Rec: r}
	var info *Dict
	if isRec {
		info, _ = e.RecInfo.Get(r)
	}
	sub := truthy(src[2])
	attr := recTup(src, 3)
	if info != nil && !sub {
		// поле записи набора примера: мастер показывает его в разделе записей объекта
		t := title
		if t == "" {
			t = attr
		}
		fields := recAs[*Dict](dictGet(e.recSetReads(recAs[string](dictGet(info, "obj"))), "fields"))
		if !fields.Has(attr) {
			fields.Set(attr, base.Tuple{append([]string{}, types...), t})
		}
	}
	store := len(types) == 1 && types[0] == "v8:ValueStorage"
	if info != nil && !sub && store && dictGet(info, "fix") == nil {
		// хранилище записи 1С заполняет при записи (rec_written): его решают настройки, которые прочитал код
		// записи, – они кандидаты решений вслед за самим хранилищем
		e.recWritten(r)
		for _, x := range anyList(dictGet(info, "w_inputs")) {
			e.SrcLog = append(e.SrcLog, SrcLogEntry{Tag: "\x00set", Key: recAs[string](x)})
		}
	}
	if v, ok := e.SrcVals.Get(rk); ok {
		return v
	}
	// значение одной записи: «источник#путь» у записи набора, «источник#номер» у примера и записи запроса
	at := r[1]
	if info != nil {
		at = metaRtStr(dictGet(info, "path"))
	}
	own := low + "#" + at
	hit, found := "", false
	if e.SrcAnswers.Has(own) {
		hit, found = own, true
	} else if e.SrcAnswers.Has(low) {
		hit, found = low, true
	} else {
		hit, found = e.srcAnswerAny(own, low)
	}
	var v base.Value
	vals := recAs[*py.Dict[Key2, base.Value]](dictGet(ent, "vals"))
	if found {
		a, _ := e.SrcAnswers.Get(hit)
		saved := e.RecCtx
		e.RecCtx = nil
		if info != nil && isRec {
			e.RecCtx = &base.Ref{Kind: "sample", Type: r[0], Name: r[1]}
		}
		func() {
			defer func() { e.RecCtx = saved }()
			v = e.AnswerValue(a, types, key)
		}()
		if x, ok := v.(*base.Ref); ok && x.Kind == "filled" {
			// ссылка, заданная представлением: пример с этим представлением (запросы по нему – как по записи)
			var pres base.Value
			if s, ok := x.Pres.(string); ok {
				pres = s
			}
			v = &base.Ref{Kind: "sample", Type: x.Type, Name: strconv.Itoa(k), Pres: pres}
		}
		ex := def
		if ex == base.Missing {
			ex = e.SampleValue(append([]string{}, types...), k, low, title)
		}
		recAs[*py.Dict[Key2, base.Value]](dictGet(ent, "ex")).Set(r, ex)
	} else {
		v = def
		if v == base.Missing {
			v = e.SampleValue(append([]string{}, types...), k, low, title)
		}
		dem, _ := dictGet(info, "dem").(*Dict)
		if info != nil && !sub && dem.Has(py.Lower(attr)) {
			v = dictGet(dem, py.Lower(attr)) // запись по требованию кода – то, что код искал, как ни читай
		} else if info != nil && store && !sub && dictGet(info, "fix") == nil {
			// хранилище записи набора примера – то, что в него кладёт 1С при записи (ПередЗаписью); у фактуры –
			// из записи её формой (rec_form)
			if x, ok := e.recWritten(r).Get(py.Lower(attr)); ok {
				v = x
			}
		}
	}
	if base.Num(v) && e.Trace != nil && e.Trace.Cells != nil {
		// журнал ячеек: число помнит, из какого поля какой записи оно (ответ мастера «источник#запись»)
		v = base.Traced(v, base.NewSrcs(key+"#"+at))
	}
	e.SrcVals.Set(rk, v)
	if !vals.Has(r) {
		vals.Set(r, v)
	}
	if x, ok := v.(*base.Ref); ok && info != nil && x.Kind == "sample" {
		e.RecVals.Add(Key2{x.Type, x.Name}) // поле записи набора примера: запрос с ним – про пример
	}
	return v
}

// smpQual – уточнение источника src[4]: [][2]string или кортеж пар; нет – nil.
func smpQual(src base.Tuple) [][2]string {
	if len(src) <= 4 {
		return nil
	}
	switch q := src[4].(type) {
	case [][2]string:
		return q
	case base.Tuple:
		out := make([][2]string, 0, len(q))
		for _, x := range q {
			p, _ := x.(base.Tuple)
			out = append(out, [2]string{recTup(p, 0), recTup(p, 1)})
		}
		return out
	}
	return nil
}

// srcAnswerAny – src_answer_any: Ответ мастера по ключу источника без порядка условий отбора (_src_canon) – та же
// запись регистра, отобранная в другом порядке → ключ ответа | None (ok = false). Указатель строится заново, когда
// ответов стало больше или меньше.
func (e *Engine) srcAnswerAny(keys ...string) (string, bool) {
	anyQ := false
	for _, k := range keys {
		if strings.Contains(k, "[") {
			anyQ = true
		}
	}
	if !anyQ {
		return "", false
	}
	if e.srcCanon == nil || e.srcCanonN != e.SrcAnswers.Len() {
		idx := map[string]string{}
		for _, k := range e.SrcAnswers.Keys() {
			if strings.Contains(k, "[") {
				idx[base.SrcCanon(k)] = k
			}
		}
		e.srcCanon, e.srcCanonN = idx, e.SrcAnswers.Len()
	}
	for _, k := range keys {
		if hit, ok := e.srcCanon[base.SrcCanon(k)]; ok && e.SrcAnswers.Has(hit) {
			return hit, true
		}
	}
	return "", false
}

// recWritten – rec_written: Пример мастера: запись набора примера (rec_info) – записанный объект: перед записью 1С
// исполнила ПередЗаписью модуля объекта над данными записи. Исполняется один раз на запись, на отдельном пути:
// ЭтотОбъект – объект типа «<Вид>Объект.<Имя>», его реквизиты – те, что упоминает модуль (как при любом чтении
// записи), табличные части – строки из данных записи. Работа не идёт в бюджет вызывающего: запись была сделана до
// этого прогона. → {реквизит-хранилище в нижнем регистре: значение после ПередЗаписью} – только хранилища значений (их
// 1С заполняет при записи); остальное, что поставил обработчик, запись не меняет: её задал мастер.
func (e *Engine) recWritten(rec Key2) *Dict {
	info, _ := e.RecInfo.Get(rec)
	if info == nil {
		return NewDict()
	}
	if got, ok := dictGet(info, "written").(*Dict); ok && got != nil {
		return got
	}
	got := NewDict()
	info.Set("written", got)
	pref, low, _ := strings.Cut(rec[0], ".")
	kind := base.Get(base.RefKind, pref, "")
	var m *meta.Meta
	if kind != "" {
		m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
	}
	var ctx *base.ModuleCtx
	if m != nil {
		ctx = e.Module("object", kind, m.Name)
	}
	key := ""
	for _, k := range []string{"передзаписью", "beforewrite"} {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	if key == "" {
		return got
	}
	words := map[string]bool{}
	if e.Loader == nil {
		return got // модуль не прочитан: обработчик не исполняется
	}
	if err := base.CatchAny(func() {
		for _, t := range e.Loader("object", kind, m.Name) {
			for _, w := range smpWordRe.FindAll(t.Text) {
				words[py.Lower(w)] = true
			}
		}
	}); err != nil {
		return got // модуль не прочитан: обработчик не исполняется
	}
	rt := e.Rt()
	ref := &base.Ref{Kind: "sample", Type: rec[0], Name: rec[1]}
	obj := rt.NewVars(nil)
	obj.Set("ссылка", ref)
	obj.Set("\x00type", strings.Replace(rec[0], "ссылка.", "объект.", 1))
	var stores []string
	for n, a := range m.Attrs.All() {
		nl := py.Lower(n)
		if !words[nl] {
			continue
		}
		if len(a.Types) == 1 && a.Types[0] == "v8:ValueStorage" {
			obj.Set(nl, rt.Empty("p:vstore"))
			stores = append(stores, nl)
		} else {
			obj.Set(nl, e.SampleAttr(ref, nl, n))
		}
	}
	for _, n := range []string{"владелец", "родитель", "наименование", "код", "пометкаудаления", "этогруппа"} {
		if words[n] {
			obj.Set(n, e.SampleAttr(ref, n, n))
		}
	}
	for n, tm := range m.TS.All() {
		obj.Set(py.Lower(n), e.recTsTable(info, n, recCols(tm), &rec))
	}
	tok := rt.NextTok()
	work := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, obj, nil, map[int64]*base.Body{},
		map[int64]*base.Body{}, base.NewLog(nil, []int64{}, tok), tok)
	saved, w0 := rt.Tok, e.Work()
	func() {
		defer func() {
			rt.Tok = saved
			e.Steps -= max(0, e.Work()-w0)
			if r := recover(); r != nil {
				switch r.(type) {
				case *base.Restart, *base.Raise:
				default:
					panic(r)
				}
			}
		}()
		rt.Tok = tok
		e.Foreign(ctx, key, []bsl.Expr{nil}, work, []base.Value{false}, 0)
		// значения – копии с телами, которые видит любой путь (тела пути обработчика – в его слоях)
		rt.Tok = rt.NextTok()
		// хранилища – по порядку реквизитов (в Python – обход множества; порядок на итог не влияет: значения
		// ложатся в словарь по имени)
		for _, n := range stores {
			v, _ := work.Obj.Get(n)
			was, _ := obj.Get(n)
			if c, ok := v.(*base.Coll); ok && v != was {
				got.Set(n, e.Deep(c, work, nil))
			}
		}
	}()
	return got
}

// smpWordRe – слово модуля ([^\W\d]\w*): реквизиты, которые упоминает модуль объекта.
var smpWordRe = pyre.MustCompile(`[^\W\d]\w*`, 0)

// recTsTable – rec_ts_table: Табличная часть записи набора примера в модуле её объекта: таблица строк записи
// (rec_ts_rows: заданные мастером или по требованию – которые искал код и положила форма владельца; колонки – по
// метаданным); помечена как табличная часть («\x00ts»: Выгрузить – копия) и запись («\x00rec»: поиск строки по ключу –
// настройка записи, setting_read). rec nil – None; «\x00rec» – кортеж (тип, имя).
func (e *Engine) recTsTable(info *Dict, name string, cols *py.Dict[string, *meta.Attr], rec *Key2) *base.Coll {
	rt := e.Rt()
	var vcols []base.Value
	for c, a := range cols.All() {
		vcols = append(vcols, rt.VtCol(c, smpTd(a.Types), ""))
	}
	vt := rt.Vt(vcols)
	vt.B.P().Set("\x00ts", base.H(name))
	if rec != nil {
		vt.B.P().Set("\x00rec", base.H(base.Tuple{rec[0], rec[1]}))
	}
	body := base.VtRows(vt, nil).B.L()
	for _, vals := range e.RecTsRows(info, name, cols) {
		r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt)), 0, false)
		for _, c := range cols.Keys() {
			r.B.P().Set(py.Lower(c), base.E(c, dictGet(vals, py.Lower(c))))
		}
		body.V = append(body.V, r)
	}
	return vt
}

// FormCmds – form_cmds: Пример мастера: Команды формы – команды, которые добавил код (Добавить – объект команды со
// свойствами платформы: заголовок, подсказка, картинка, отображение, действие); команды Form.xml в коллекции есть, их
// свойства берёт сборка из Form.xml (здесь – неизвестны).
func (e *Engine) FormCmds(st *base.State) *base.Coll {
	x, _ := st.Mod.Get("\x00команды")
	c, ok := x.(*base.Coll)
	if !ok {
		c = e.Rt().NewColl("p:formcmds", base.NewProps(), base.Bool8(e.Form.Commands.Len() > 0), false)
		st.Put(st.Mod, "\x00команды", c)
	}
	return c
}

// FormCmdsMethod – form_cmds_method: Команды формы (form_cmds): Добавить, Найти, Удалить.
func (e *Engine) FormCmdsMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(v) > 0 {
		x0 = v[0]
	}
	switch key {
	case "добавить", "add":
		name, ok := x0.(string)
		if !ok || name == "" {
			return base.U
		}
		cmd := e.Rt().Pobj("formcmd", []base.NV{{N: "Имя", V: name}, {N: "Заголовок", V: ""}, {N: "Подсказка", V: ""},
			{N: "Картинка", V: nil}, {N: "Отображение", V: &base.SysVal{Enum: "отображениекнопки", Name: "авто"}},
			{N: "Действие", V: ""}, {N: "ИзменяетСохраняемыеДанные", V: false}, {N: "Доступность", V: true}}, false)
		st.W(c).P().Set(py.Lower(name), base.Entry{Name: name, V: cmd, Implicit: true})
		return cmd
	case "найти", "find":
		name, ok := x0.(string)
		if !ok {
			return base.U
		}
		if en, ok := st.R(c).P().Get(py.Lower(name)); ok {
			return en.V
		}
		if e.Form.Commands.Has(py.Lower(name)) {
			return base.U
		}
		return nil
	case "удалить", "delete":
		d := st.W(c).P()
		for _, k := range slices.Clone(d.Keys()) {
			if en, _ := d.Get(k); base.Is(en.V, x0) {
				d.Delete(k)
			}
		}
		return nil
	}
	return base.U
}

// CmdProps – cmd_props: Свойства кнопки от её команды, которую добавил код (form_cmds): у кнопки 1С без своих –
// заголовок, подсказка, картинка, отображение команды. → ({свойство для Form.xml: значение}, заголовок | None).
// title "" – None.
func (e *Engine) CmdProps(name base.Value, st *base.State) (props *Dict, title string) {
	x, _ := st.Mod.Get("\x00команды")
	c, ok := x.(*base.Coll)
	s, isStr := name.(string)
	if !ok || !isStr {
		return NewDict(), ""
	}
	en, ok := st.R(c).P().Get(py.Lower(s))
	cmd, isColl := en.V.(*base.Coll)
	if !ok || !isColl {
		return NewDict(), ""
	}
	d := st.R(cmd).P()
	out := NewDict()
	for _, p := range []string{"картинка", "отображение", "подсказка"} {
		x := base.PlainProp(recEntryV(d, p))
		if x != nil && x != "" {
			out.Set(p, x)
		}
	}
	t, _ := recEntryV(d, "заголовок").(string)
	return out, t
}

// TsUnload – ts_unload: Выгрузить() пустой табличной части нового объекта формы – таблица значений без строк с колонкой
// НомерСтроки и колонками табличной части по метаданным (так её выгружает платформа).
func (e *Engine) TsUnload(name string) base.Value { return e.TsUnloadForm(name, false) }

// TsUnloadForm – ts_unload(name, form): form – коллекция данных формы (ДанныеФормыКоллекция): и её дополнительные
// колонки (Form.xml, AdditionalColumns «Объект.Имя») – у объекта в модуле объекта их нет.
func (e *Engine) TsUnloadForm(name string, form bool) base.Value {
	var tm *meta.TS
	if e.Meta != nil && e.Meta.Meta != nil {
		for n, x := range e.Meta.TS.All() {
			if py.Lower(n) == py.Lower(name) {
				tm = x
				break
			}
		}
	}
	if tm == nil {
		return base.U
	}
	rt := e.Rt()
	cols := []base.Value{rt.VtCol("НомерСтроки", smpTd([]string{"xs:decimal"}), "")}
	have := map[string]bool{}
	for c, a := range tm.Cols.All() {
		cols = append(cols, rt.VtCol(c, smpTd(a.Types), ""))
		have[py.Lower(c)] = true
	}
	if form && e.Form != nil {
		more, _ := e.Form.MoreCols.Get(e.Form.Main + "." + py.Lower(name))
		for _, c := range more {
			if !have[py.Lower(c.Name)] {
				cols = append(cols, rt.VtCol(c.Name, smpTd(c.Types), c.Title))
			}
		}
	}
	return rt.Vt(cols)
}

// SettingRead – setting_read: Пример мастера: настройка записи набора – строка табличной части записи, которую код её
// объекта ищет по одной колонке (НайтиСтроки(Новый Структура("Реквизит", ...)), Найти(Значение, "Колонка")): «реквизит
// вида элемента», параметр, свойство.
func (e *Engine) SettingRead(vt *base.Coll, cond ColCond, found []base.Value, unsure bool, st *base.State) {
	b := st.R(vt).P()
	rt := recHidden(b, "\x00rec").(base.Tuple)
	rec := Key2{recTup(rt, 0), recTup(rt, 1)}
	var ts base.Value = ""
	if en, ok := b.Get("\x00ts"); ok {
		ts = en.V
	}
	info, _ := e.RecInfo.Get(rec)
	col, val := cond.Col, cond.V
	ref, isRef := val.(*base.Ref)
	_, isStr := val.(string)
	if info == nil || unsure || !(isRef || isStr || base.IsNumber(val)) ||
		isRef && ref.Kind != "predef" && ref.Kind != "enum" && ref.Kind != "sample" {
		return
	}
	pref, low, _ := strings.Cut(rec[0], ".")
	kind := base.Get(base.RefKind, pref, "")
	var m *meta.Meta
	if kind != "" {
		m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
	}
	tsStr := metaRtStr(ts)
	tname := tsStr
	var tmeta *meta.TS
	if n, x, ok := recTS(m, tsStr); ok {
		tname, tmeta = n, x
	}
	cols := recCols(tmeta)
	cname := col
	for _, c := range cols.Keys() {
		if py.Lower(c) == col {
			cname = c
			break
		}
	}
	var rest []string
	for _, c := range cols.Keys() {
		if l := py.Lower(c); l != col && l != "номерстроки" {
			rest = append(rest, c)
		}
	}
	if len(rest) != 1 {
		return
	}
	vcol := rest[0]
	var types []string
	if a, _ := cols.Get(vcol); a != nil {
		types = slices.Clone(a.Types)
	}
	var title any
	if !isRef {
		title = e.RecAnswer(val)
	}
	if isRef && ref.Kind == "predef" {
		vpref, vlow, _ := strings.Cut(ref.Type, ".")
		if vkind := base.Get(base.RefKind, vpref, ""); vkind != "" {
			for _, x := range e.PredefItems(vkind, e.MetaProper(vkind, vlow, vlow)) {
				if py.Lower(x.Name) == ref.Name {
					title = x.Description
					if x.Description == "" {
						title = source.Humanize(x.Name)
					}
					if len(types) > 0 && strings.HasPrefix(types[0], "cfg:Characteristic.") {
						types = slices.Clone(x.Types)
					}
					break
				}
			}
		}
	}
	if len(types) > 0 && strings.HasPrefix(types[0], "cfg:Characteristic.") {
		return // тип значения неизвестен – переворачивать нечем
	}
	keyA := e.RecAnswer(val)
	key := py.Lower(recAs[string](dictGet(info, "obj"))) + "#" + metaRtStr(dictGet(info, "path")) + ":" +
		py.Lower(tname) + "[" + col + "=" + py.Lower(metaRtStr(keyA)) + "]"
	var cur base.Value
	if len(found) > 0 {
		cur = e.Member(found[0], py.Lower(vcol), vcol, st)
	}
	if !e.Settings.Has(key) {
		var sref *base.Ref
	look:
		for _, rs := range e.RecSets.Values() {
			for _, x := range recOrder(rs) {
				if x.Type == rec[0] && x.Name == rec[1] {
					sref = x
					break look
				}
			}
		}
		var recName any = dictGet(info, "path")
		if sref != nil {
			if p, ok := sref.Pres.(string); ok {
				recName = p
			}
		}
		if !truthy(title) {
			title = metaRtStr(keyA)
		}
		var curA any
		if len(found) > 0 {
			curA = e.RecAnswer(cur)
		}
		if types == nil {
			types = []string{}
		}
		e.Settings.Set(key, NewDict("key", key, "obj", dictGet(info, "obj"), "path", dictGet(info, "path"),
			"rec", recName, "ts", tname, "col", cname, "keyv", val, "key_a", keyA, "vcol", vcol, "title", title,
			"types", types, "type", e.InputType(types), "cur", curA, "curv", cur, "absent", len(found) == 0))
	}
	e.SrcLog = append(e.SrcLog, SrcLogEntry{Tag: "\x00set", Key: key})
	inputs := anyList(dictGet(info, "w_inputs"))
	if !info.Has("w_inputs") {
		inputs = []any{}
		info.Set("w_inputs", inputs)
	}
	if !slices.Contains(inputs, any(key)) {
		info.Set("w_inputs", append(inputs, key))
	}
}

// SettingFlip – setting_flip: Пример мастера: настройка записи набора s (setting_read) на время – другое значение alt
// (значение исполнителя, в формате ответа) в данных записи ref, как их прочитает код: строка табличной части с ключом
// (нет – добавлена) – в строках записи по требованию (dem_ts) или в заданных мастером данных ...
// ref nil – None; alt – (значение исполнителя, в формате ответа).
func (e *Engine) SettingFlip(ref *base.Ref, s *Dict, alt [2]any) func() {
	var info *Dict
	if ref != nil {
		info, _ = e.RecInfo.Get(Key2{ref.Type, ref.Name})
	}
	if info == nil {
		return func() {}
	}
	altv, altA := alt[0], alt[1]
	old := NewDict()
	for _, k := range []string{"dem_ts", "data"} {
		if v, ok := info.Get(k); ok {
			old.Set(k, v)
		}
	}
	cache := e.ReuseCache.Copy()
	sts, scol, svcol := recAs[string](dictGet(s, "ts")), recAs[string](dictGet(s, "col")), recAs[string](dictGet(s, "vcol"))
	if info.Has("dem") {
		demTs := NewDict()
		if src, ok := dictGet(info, "dem_ts").(*Dict); ok {
			for k, v := range src.All() {
				rows := []any{}
				for _, r := range anyList(v) {
					rows = append(rows, recAs[*Dict](r).Copy())
				}
				demTs.Set(k, rows)
			}
		}
		tk := py.Lower(sts)
		if !demTs.Has(tk) {
			demTs.Set(tk, []any{})
		}
		rows := anyList(dictGet(demTs, tk))
		col, vcol := py.Lower(scol), py.Lower(svcol)
		var row *Dict
		for _, r := range rows {
			rd := recAs[*Dict](r)
			if e.Rt().Eq1C(dictGet(rd, col), dictGet(s, "keyv")) == true {
				row = rd
				break
			}
		}
		if row == nil {
			demTs.Set(tk, append(rows, NewDict(col, dictGet(s, "keyv"), vcol, altv)))
		} else {
			row.Set(vcol, altv)
		}
		info.Set("dem_ts", demTs)
	} else {
		data := NewDict()
		if d, ok := dictGet(info, "data").(*Dict); ok {
			data = d.Copy()
		}
		tsd := NewDict()
		if src, ok := dictGet(data, "ts").(*Dict); ok {
			for k, v := range src.All() {
				rows := []any{}
				for _, r := range anyList(v) {
					if rd, ok := r.(*Dict); ok {
						rows = append(rows, rd.Copy())
					} else {
						rows = append(rows, r)
					}
				}
				tsd.Set(k, rows)
			}
		}
		data.Set("ts", tsd)
		tk := sts
		for _, k := range tsd.Keys() {
			if py.Lower(k) == py.Lower(sts) {
				tk = k
				break
			}
		}
		if !tsd.Has(tk) {
			tsd.Set(tk, []any{})
		}
		rows := anyList(dictGet(tsd, tk))
		ka := py.Lower(metaRtStr(dictGet(s, "key_a")))
		var row *Dict
		for _, r := range rows {
			rd, ok := r.(*Dict)
			if !ok {
				continue
			}
			var x any = ""
			if v, ok := rd.Get(scol); ok {
				x = v
			}
			if py.Lower(metaRtStr(x)) == ka {
				row = rd
				break
			}
		}
		if row == nil {
			tsd.Set(tk, append(rows, NewDict(scol, dictGet(s, "key_a"), svcol, altA)))
		} else {
			row.Set(svcol, altA)
		}
		info.Set("data", data)
	}
	return func() {
		for _, k := range []string{"dem_ts", "data"} {
			if v, ok := old.Get(k); ok {
				info.Set(k, v)
			} else {
				info.Delete(k)
			}
		}
		if e.ReuseCache != nil {
			e.ReuseCache = cache
		}
	}
}

// AnswerValue – answer_value: Ответ мастера → значение по типам: у ссылки варианты мастера – «№N» (пример N), имя
// предопределённого элемента или «Вид.Объект.Имя»; «Вид.Объект №N» – запись N этого объекта и у составного типа
// (RecValue); остальное – как данные сценария (convert).
// a – ответ мастера (JSON).
func (e *Engine) AnswerValue(a any, types []string, key string) base.Value {
	if s, ok := a.(string); ok && smpAnsTypedRe.FullMatch(py.Strip(s)) != nil {
		return e.RecValue(a, append([]string{}, types...), key, false)
	}
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	m := smpAnsRefRe.FullMatch(t)
	if s, ok := a.(string); ok && m != nil && m.Group(1) != "Enum" && py.Strip(s) != "" {
		st := py.Strip(s)
		hit := smpAnsRe.FullMatch(st) != nil
		if !hit {
			for _, x := range e.PredefItems(m.Group(1), m.Group(2)) {
				if py.Lower(x.Name) == py.Lower(st) {
					hit = true
					break
				}
			}
		}
		if hit {
			return e.RecValue(a, append([]string{}, types...), key, false)
		}
	}
	return e.Convert(a, append([]string{}, types...), key)
}

var (
	// smpAnsRefRe – тип ссылки поля ответа: «(cfg:)Вид Ref.Имя».
	smpAnsRefRe = pyre.MustCompile(`(?:cfg:)?(\w+)Ref\.(\w+)`, 0)
	// smpAnsTypedRe – ответ мастера «Вид.Объект №N» (запись N объекта).
	smpAnsTypedRe = pyre.MustCompile(`\w+\.\w+\s*№\s*\d+`, 0)
	// smpAnsRe – ответ мастера по ссылке: «№N» или «Вид.Объект.Имя».
	smpAnsRe = pyre.MustCompile(`№\s*\d+|\w+\.\w+\.\w+`, 0)
	// smpColRefRe – тип реквизита-ссылки в пути колонки запроса.
	smpColRefRe = pyre.MustCompile(`cfg:(\w+)Ref\.(\w+)`, 0)
)

// inSession – in_session: Чтение идёт внутри общего модуля с повторным использованием возвращаемых значений (на время
// вызова или сеанса): программа читает значение один раз на сеанс – это её настройка, а не данные формы.
func (e *Engine) inSession() bool {
	fn, _ := dictGet(e.Sample, "reuse").(func(string) bool)
	if fn == nil {
		return false
	}
	for _, f := range e.Stack {
		if f.Ctx.Kind == "common" && f.Ctx.Obj != "" && fn(f.Ctx.Obj) {
			return true
		}
	}
	return false
}

// ColSource – col_source: Колонка запроса – поле источника: «Псевдоним.Поле[.Реквизит...]» (у запроса с одной таблицей
// – и без псевдонима) → (вид, объект, табличная часть | None, поле, (), типы, синоним) по метаданным; путь через
// реквизит-ссылку – поле объекта по её типу.
// (вид, объект, табличная часть | None, поле, (), типы, синоним); nil – None. () – [][2]string{}.
func (e *Engine) ColSource(shape DcsShape, expr string) base.Tuple {
	var bits []string
	for _, b := range strings.Split(expr, ".") {
		if b != "" {
			bits = append(bits, b)
		}
	}
	srcs := shape.Sources
	var src base.Tuple
	var rest []string
	if x, ok := srcs.Get(py.Lower(firstOr(bits))); len(bits) >= 2 && ok {
		src, rest = x, bits[1:]
	} else if srcs.Len() == 1 && len(bits) > 0 && !strings.HasPrefix(bits[0], "&") {
		src, rest = srcs.Values()[0], bits
	} else {
		return nil
	}
	if len(src) == 0 || src[0] != "meta" || len(rest) == 0 || !smpWord(rest[len(rest)-1]) {
		return nil
	}
	kind, name, sub := recTup(src, 1), recTup(src, 2), recTup(src, 3)
	for i, fld := range rest {
		m := e.metaRtOf(kind, name)
		if m == nil {
			return nil
		}
		attrs, tsname := m.Attrs, any(nil)
		if sub != "" {
			if n, ts, ok := recTS(m, sub); ok {
				tsname, attrs = n, recCols(ts)
			}
		}
		var hn string
		var ha *meta.Attr
		for n, a := range attrs.All() {
			if py.Lower(n) == py.Lower(fld) {
				hn, ha = n, a
				break
			}
		}
		if ha == nil {
			return nil
		}
		if i == len(rest)-1 {
			syn := ha.Synonym
			if syn == "" {
				syn = source.Humanize(hn)
			}
			return base.Tuple{kind, m.Name, tsname, hn, [][2]string{}, append([]string{}, ha.Types...), syn}
		}
		var mm *pyre.Match
		if len(ha.Types) == 1 {
			mm = smpColRefRe.FullMatch(ha.Types[0])
		}
		if mm == nil || mm.Group(1) == "Enum" {
			return nil
		}
		kind, name, sub = mm.Group(1), mm.Group(2), ""
	}
	return nil
}

// firstOr – xs[0] или "".
func firstOr(xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return xs[0]
}

// smpWord – re.fullmatch(r"\w+", s).
func smpWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !py.IsWord(r) {
			return false
		}
	}
	return true
}

// SrcStart – src_start: Начало вызова решения в src_log – обработчик события формы, в котором исполняется решение, со
// всеми вложенными вызовами (реквизит, прочитанный в одной процедуре формы, решает в другой через реквизит формы);
// ближних к решению кандидатов отбирает src_report.
func (e *Engine) SrcStart() int {
	if len(e.SrcPos) > 0 {
		return e.SrcPos[0]
	}
	return 0
}

// Scen – scen: Пример мастера: ссылка из данных сценария «заполнено» (параметр открытия, реквизит) – пример №N своего
// типа (данные сценария: запросы по нему дают примерные записи, реквизиты – источники); origin – откуда она, как ответ
// мастера («param:Имя», «data:Реквизит»).
func (e *Engine) Scen(v base.Value, origin string) base.Value {
	r, ok := v.(*base.Ref)
	if !(e.Track && ok && r.Kind == "filled" && !strings.HasPrefix(r.Type, "перечисление")) {
		return v
	}
	pref, low, _ := strings.Cut(r.Type, ".")
	kind := base.Get(base.RefKind, pref, "")
	if kind == "" {
		return v
	}
	n := e.ScenN[r.Type] + 1
	e.ScenN[r.Type] = n
	proper := e.MetaProper(kind, low, low)
	pres, ok := r.Pres.(string)
	if !ok {
		pres = e.smpValue([]string{"cfg:" + kind + "Ref." + proper}, n, proper, proper)
	}
	out := &base.Ref{Kind: "sample", Type: r.Type, Name: strconv.Itoa(n), Pres: pres}
	if e.Scenario == nil {
		e.Scenario = NewSet[Key2]()
	}
	k := Key2{out.Type, out.Name}
	e.Scenario.Add(k)
	e.ScenLabel[k] = origin
	e.RecPres.Set(k, pres)
	return out
}

// SrcReport – src_report: Источники примера мастера → (источники: [{key, title, types, type, value, reads, of}],
// решения: {элемент: {свойство: [источники-кандидаты]}}); of – данные сценария, к записи которых относится значение
// («param:Имя», «data:Реквизит»; не из сценария – ""); кандидаты – не больше SRC_CANDIDATES ...
func (e *Engine) SrcReport() (out []any, dec, sdec, ddec *Dict) {
	out = []any{}
	for _, en := range e.Src.Values() {
		vals := recAs[*py.Dict[Key2, base.Value]](dictGet(en, "vals"))
		var scen Key2
		hasScen := false
		for _, r := range vals.Keys() {
			if _, ok := e.ScenLabel[r]; ok {
				scen, hasScen = r, true
				break
			}
		}
		var v base.Value = base.U
		if hasScen {
			v, _ = vals.Get(scen)
		} else if vals.Len() > 0 {
			v = vals.Values()[0]
		}
		of := ""
		if hasScen {
			of = e.ScenLabel[scen]
		}
		types := recAs[[]string](dictGet(en, "types"))
		out = append(out, NewDict("key", dictGet(en, "key"), "title", dictGet(en, "title"), "types", types,
			"type", e.InputType(types), "value", e.InputValue(v), "reads", dictGet(en, "reads"), "of", of))
	}
	dec, sdec, ddec = NewDict(), NewDict(), NewDict()
	for kp, spans := range e.SrcDec.All() {
		it, _ := e.Form.Items.Get(kp[0])
		if it == nil {
			continue
		}
		var got, sets, ders []string // последние прочитанные до решения – первыми (ближе к решению – вероятнее решают)
	spans:
		for j := len(spans) - 1; j >= 0; j-- {
			a, b := spans[j][0], spans[j][1]
			for i := b - 1; i >= a; i-- {
				x := e.SrcLog[i]
				switch x.Tag {
				case "\x00der": // записи кеша, который 1С считает сама (der_note), – своим списком
					if !slices.Contains(ders, x.Key) && len(ders) < base.SrcCandidates {
						ders = append(ders, x.Key)
					}
					continue
				case "\x00set": // настройки записей наборов (setting_read) – в тех же отрезках, своим списком
					if !slices.Contains(sets, x.Key) {
						sets = append(sets, x.Key)
					}
					continue
				}
				if !slices.Contains(got, x.Tag) {
					got = append(got, x.Tag)
					if len(got) >= base.SrcCandidates {
						break
					}
				}
			}
			if len(got) >= base.SrcCandidates {
				break spans
			}
		}
		prop, ok := base.SrcProps.Get(kp[1])
		if !ok && (len(got) > 0 || len(sets) > 0 || len(ders) > 0) {
			py.Throw("KeyError", py.ReprStr(kp[1]))
		}
		if len(got) > 0 {
			l := make([]any, len(got))
			for i, x := range got {
				en, _ := e.Src.Get(x)
				l[i] = dictGet(en, "key")
			}
			smpSub(dec, it.Name).Set(prop, l)
		}
		if len(sets) > 0 {
			l := make([]any, len(sets))
			for i, x := range sets {
				l[i] = x
			}
			smpSub(sdec, it.Name).Set(prop, l)
		}
		if len(ders) > 0 {
			l := make([]any, len(ders))
			for i, x := range ders {
				d, _ := e.DerReads.Get(x)
				l[i] = dictGet(d, "key")
			}
			smpSub(ddec, it.Name).Set(prop, l)
		}
	}
	return out, dec, sdec, ddec
}

// smpSub – d.setdefault(k, {}).
func smpSub(d *Dict, k string) *Dict {
	x, ok := dictGet(d, k).(*Dict)
	if !ok {
		x = NewDict()
		d.Set(k, x)
	}
	return x
}

// ValuesReport – values_report: Пример мастера: все значения, которые код прочитал из базы, – по записям, в которых они
// лежат (записи наборов – в sets_report) → [{"key": источник, "rec": запись (ответ sample:<источник>#<запись>),
// "title": поле, "types", "type", "value", "example": пример мастера, когда задано другое значение, ...
func (e *Engine) ValuesReport() []any {
	out := []any{}
	for _, en := range e.Src.Values() {
		src := recAs[base.Tuple](dictGet(en, "src"))
		kind, obj, sub := recTup(src, 0), recTup(src, 1), recTup(src, 2)
		qual := []any{}
		for _, q := range smpQual(src) {
			qual = append(qual, []any{q[0], q[1]})
		}
		var m *meta.Meta
		if kind != "Constant" {
			m = e.metaRtOf(kind, obj)
		}
		var title any
		if base.KindRef.Has(kind) {
			if t, ok := e.smpObjectTitle("cfg:" + kind + "Ref." + obj); ok {
				title = t
			}
		} else if m != nil {
			title = m.Synonym
		}
		ts := ""
		if sub != "" {
			if _, x, ok := recTS(m, sub); ok {
				ts = x.Synonym
			}
			if ts == "" {
				ts = source.Humanize(sub)
			}
		}
		if !truthy(title) {
			title = source.Humanize(obj)
		}
		types := recAs[[]string](dictGet(en, "types"))
		ex := recAs[*py.Dict[Key2, base.Value]](dictGet(en, "ex"))
		for r, v := range recAs[*py.Dict[Key2, base.Value]](dictGet(en, "vals")).All() {
			if e.RecInfo.Has(r) {
				continue // поле записи набора – в разделе записей объекта (sets_report)
			}
			ref := r[0] != "#"
			pres, via := "", ""
			if ref {
				// запись справочника, заданная мастером набором (records:), – её наименованием, как в 1С
				pres = e.SetName(r[0], r[1])
				if pres == "" {
					pres, _ = e.RecPres.Get(r)
				}
				via = e.ScenLabel[r]
			}
			objName := base.Get(base.RuKinds, kind, kind) + "." + obj
			rec := NewDict("obj", objName, "title", title, "pres", pres, "via", via, "qual", qual)
			switch {
			case kind == "Constant":
				rec.Set("id", "const:"+obj)
				rec.Set("kind", "const")
			case strings.HasSuffix(kind, "Register"):
				q := make([]string, 0, len(qual))
				for _, x := range smpQual(src) {
					q = append(q, x[0]+"="+x[1])
				}
				rec.Set("id", "reg:"+objName+"["+strings.Join(q, ",")+"]:"+r[1])
				rec.Set("kind", "reg")
			case ref:
				rec.Set("id", "ref:"+r[0]+":"+r[1])
				rec.Set("kind", "ref")
			default:
				rec.Set("id", "row:"+objName+":"+r[1])
				rec.Set("kind", "row")
			}
			ans := e.valueAnswer(v) // значение в формате ответа – для профиля: «№N», имя перечисления, дата
			value := e.InputValue(v).Copy()
			if ans != nil {
				value.Set("a", ans)
			}
			row := NewDict("key", dictGet(en, "key"), "rec", r[1], "title", dictGet(en, "title"), "types", types,
				"type", e.InputType(types), "value", value)
			if x, ok := ex.Get(r); ok {
				row.Set("example", e.InputValue(x))
			}
			row.Set("reads", dictGet(en, "reads"))
			row.Set("ts", ts)
			row.Set("session", !truthy(dictGet(en, "direct")))
			row.Set("record", rec)
			out = append(out, row)
		}
	}
	return out
}

// valueAnswer – value_answer: Значение данных примера в формате ответа мастера (профиль): пример ссылки – «№N», а с
// представлением не как у примера №N (задано) – само представление; остальное – как у записей набора (rec_answer).
func (e *Engine) valueAnswer(v base.Value) any {
	if r, ok := v.(*base.Ref); ok && r.Kind == "sample" && py.IsDigitStr(r.Name) {
		if p, ok := r.Pres.(string); ok {
			pref, low, _ := strings.Cut(r.Type, ".")
			if kind := base.Get(base.RefKind, pref, ""); kind != "" {
				proper := e.MetaProper(kind, low, low)
				n, err := strconv.Atoi(r.Name)
				if err != nil {
					panic(err)
				}
				if p != e.smpValue([]string{"cfg:" + kind + "Ref." + proper}, n, proper, proper) {
					return p
				}
			}
		}
	}
	return e.RecAnswer(v)
}

// DerivedReport – derived_report: Записи регистров сведений, которые код записал сам, – кеш: в примере он пуст, 1С
// считает его по данным → [{"reg": имя регистра, "fields": {поле: значение для панели}}]; повторная запись той же
// записи – последняя.
func (e *Engine) DerivedReport() []any {
	out := py.NewDict[string, *Dict]()
	for reg, rows := range e.RegRows.All() {
		m := e.metaRtOf("InformationRegister", e.MetaProper("InformationRegister", reg, reg))
		names := map[string]string{}
		dims := map[string]bool{}
		if m != nil {
			for n, a := range m.Attrs.All() {
				names[py.Lower(n)] = n
				if a.Role == "Dimension" {
					dims[py.Lower(n)] = true
				}
			}
		}
		name := func(k string) string {
			if n, ok := names[k]; ok {
				return n
			}
			return k
		}
		for _, row := range rows {
			fields := NewDict()
			for k, x := range row.All() {
				fields.Set(name(k), e.InputValue(x))
			}
			// запись – (регистр, измерения по порядку имён и их тексты)
			var ks []string
			for _, k := range row.Keys() {
				if dims[k] {
					ks = append(ks, k)
				}
			}
			slices.Sort(ks)
			ident := reg
			for _, k := range ks {
				ident += "\x00" + k + "\x01"
				if t, ok := dictGet(recAs[*Dict](dictGet(fields, name(k))), "text").(string); ok {
					ident += "s" + t
				} else {
					ident += "n"
				}
			}
			out.Set(ident, NewDict("reg", recMetaName(m, reg), "fields", fields))
		}
	}
	res := []any{}
	for _, x := range out.Values() {
		res = append(res, x)
	}
	return res
}

// smpTd – _td(types) как ОписаниеТипов колонки: неизвестно – nil (колонка любого типа).
func smpTd(types []string) *base.TypeDesc {
	td, _ := base.Td(types).(*base.TypeDesc)
	return td
}
