// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/queries.py: исполнение пакета (q_exec, q_batch, q_by_rows, q_run ... q_temp_rows)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	qReFrom     = pyre.MustCompile(`\b(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)\s+(&?[\w.]+)`, pyre.I) // _Q_FROM
	qReIntoName = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\s+([\w.]+)`, pyre.I)
	qReDropName = pyre.MustCompile(`(?:УНИЧТОЖИТЬ|DROP)\s+([\w.]+)`, pyre.I)
	qReTotals   = pyre.MustCompile(`\b(?:ИТОГИ|TOTALS)\b`, pyre.I)
	qReOverall  = pyre.MustCompile(`\b(?:ОБЩИЕ|OVERALL)\b`, pyre.I)
)

// qReadsRows – _q_reads_rows: запрос пакета читает строки в памяти: таблицу-параметр или временную таблицу с
// известными строками (names).
func qReadsRows(stmt string, names *Set[string]) bool {
	for _, m := range qReFrom.FindIter(dcs.Mask(stmt)) {
		if g := m.Group(1); strings.HasPrefix(g, "&") || names.Has(py.Lower(g)) {
			return true
		}
	}
	return false
}

// qHead – _q_head: начало текста запроса одной строкой – для отчёта о пробелах платформы.
func qHead(text string) string {
	s := strings.Join(strings.FieldsFunc(text, py.IsSpace), " ")
	if py.Len(s) <= 70 {
		return s
	}
	return py.Slice(s, 0, 70) + "…" // многоточие Python – символом, текст байт в байт
}

// qText – (st.r(c).d.get("текст") or ("", None))[1]: текст запроса, если строка.
func qText(c *base.Coll, st *base.State) (string, bool) {
	en, _ := st.R(c).P().Get("текст")
	s, ok := en.V.(string)
	return s, ok
}

// qMidKey – ВыполнитьПакетСПромежуточнымиДанными.
func qMidKey(key string) bool {
	return key == "выполнитьпакетспромежуточнымиданными" || key == "executebatchwithintermediatedata"
}

// qExecKey – Выполнить.
func qExecKey(key string) bool { return key == "выполнить" || key == "execute" }

const qTempResultProp = "\x00qtempresult"

// qUnknownResult – q_unknown_result: результат запроса пакета, который не исполнен по строкам (режим движений, пакет
// по запросам), – объект РезультатЗапроса, а не Неопределено: колонки – из текста, записи неизвестны (неполный без
// известных записей: Пустой, Выгрузить, Выбрать – неизвестно, сколько строк); у ПОМЕСТИТЬ – одна запись «Количество».
// x nil – не запрос пакета ({}).
func (e *Engine) qUnknownResult(x *dcs.BatchStmt) *base.Coll {
	var cols, recs base.Tuple
	partial := false
	switch {
	case x != nil && x.Drop:
		cols, recs = base.Tuple{}, base.Tuple{}
	case x != nil && x.Into != "":
		cols = base.Tuple{base.Tuple{"количество", "Количество", base.Tuple{"xs:decimal"}}}
		recs = base.Tuple{base.Tuple{base.Tuple{base.U}, nil}}
	default:
		cols, recs, partial = base.Tuple{}, base.Tuple{}, true
		if x != nil {
			cols = qColsTuple(x.Cols)
		}
	}
	res := e.Rt().NewColl("p:qres", base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(recs),
		"\x00totals", base.H(base.Tuple{})), 0, false)
	if base.Ext && x != nil && x.Into != "" && !x.Drop {
		res.B.P().Set(qTempResultProp, base.H(true))
	}
	if partial {
		res.B.P().Set("\x00partial", base.H(true))
	}
	return res
}

// qPlanStep – шаг плана q_by_rows: (None, False) – уничтожение; (sel, cut) – по строкам; ("?", stmt, sel) – запрос
// не по строкам (unk).
type qPlanStep struct {
	sel QQuery
	cut any // false | true | *Dict (_q_totals_spec)
	unk bool
}

// qByRows – тело QByRows (q_by_rows).
func (e *Engine) qByRows(c *base.Coll, key string, st *base.State) base.Value {
	mid := extQueryMid(key) // (base.Ext) с промежуточными данными – тоже по строкам: ext_query_mid.go
	if e.Track || qMidKey(key) && !mid {
		return nil
	}
	text, isStr := qText(c, st)
	tail := false
	if !isStr && e.Movements && e.MovPosting && !qExecKey(key) {
		// режим движений: пакет склеен из текстов, часть которых неизвестна, – известное начало, результаты
		// дальше неизвестны (их число тоже)
		text, isStr = e.MovTextKnown(c, st)
		tail = true
	}
	if !isStr {
		return nil
	}
	params := e.QParams(c, st)
	temps := e.MovTempsIn(c, st) // режим движений: временные таблицы менеджера от прошлых пакетов
	// режим движений, проведение: пакет – по запросам (ERP склеивает тексты движений всех регистров в один пакет):
	// запрос, который не по известным строкам, – свой результат неизвестен и его временная таблица неизвестна,
	// остальные исполняются; без режима – пакет целиком или ничего
	per := e.Movements && e.MovPosting
	names, lost := NewSet(temps.Keys()...), NewSet[string]()
	var plan []qPlanStep
	unknown := func(stmt string, sel QQuery) {
		into := ""
		if sel != nil {
			into = sel.Into
		} else if m := qReIntoName.Search(dcs.Mask(stmt)); m != nil {
			into = m.Group(1)
		}
		if into != "" {
			names.Discard(py.Lower(into))
			lost.Add(py.Lower(into))
		}
		plan = append(plan, qPlanStep{sel: sel, unk: true})
	}
	for _, s := range dcs.Statements(text) {
		stmt, own := s.Text, s.Strings
		if s.Drop {
			if mid {
				return nil // (base.Ext) результат УНИЧТОЖИТЬ с промежуточными данными не сверен с 1С – как прежде
			}
			m := qReDropName.Search(stmt)
			if m != nil {
				names.Discard(py.Lower(m.Group(1)))
			} else {
				names.Discard("")
			}
			plan = append(plan, qPlanStep{cut: false})
			continue
		}
		sel, cut := dcs.Select(stmt, own), any(false)
		if sel == nil {
			mk := dcs.Mask(stmt)
			t := qReTotals.Search(mk)
			// ИТОГИ по строкам – группировки и итоги, как у платформы (MECH platform, _q_totals_spec); без
			// механизма – запрос известен, только если детальных записей нет
			var spec *Dict
			if t != nil && e.Rt().Mech.Platform {
				spec = qTotalsSpec(stmt, nil)
			}
			if t == nil || spec == nil && qReOverall.Search(mk[t.Start(0):]) != nil {
				if !per {
					return nil
				}
				unknown(stmt, nil)
				continue
			}
			head := stmt[:t.Start(0)]
			sel = dcs.Select(head, own[:strings.Count(head, `"S"`)])
			if spec != nil {
				cut = spec
			} else {
				cut = true
			}
		}
		if sel == nil || !e.qRowsKnown(sel, params, names, st) {
			if !per {
				return nil
			}
			unknown(stmt, sel)
			continue
		}
		if sel.Into != "" {
			names.Add(py.Lower(sel.Into))
			if base.Ext {
				e.extTempNamed(sel.Into) // (base.Ext) ПолноеИмя у обхода Таблицы – как в запросе (ext_query.go)
			}
		}
		plan = append(plan, qPlanStep{sel: sel, cut: cut})
	}
	if per && len(plan) > 0 {
		all := true
		for _, p := range plan {
			if !p.unk {
				all = false
				break
			}
		}
		if all {
			return nil
		}
	}
	plin, tlin := py.NewDict[string, *Dict](), py.NewDict[string, []*Dict]()
	if per {
		plin, tlin = e.MovLinIn(c, st) // откуда значения (LineageMixin)
	}
	qt := dcs.NewQueryTypes(e.qMetaOf(), nil)
	got := qt.Batch(text, nil)
	if len(plan) == 0 || len(got) != len(plan) {
		return nil
	}
	saved := e.QRows // временные таблицы пакета
	e.QRows = temps.Copy()
	defer func() { e.QRows = saved }()
	var out []base.Value
	for i := range got {
		x, step := &got[i], plan[i]
		sel := step.sel
		var lin []*Dict
		if per && sel != nil {
			lin = e.LinSelect(sel, plin, tlin)
			if sel.Into != "" {
				tlin.Set(py.Lower(sel.Into), lin)
			}
		}
		if step.unk {
			out = append(out, e.MovLinPut(e.qUnknownBatchResult(x, mid), lin))
			continue
		}
		var known *QKnown
		if sel != nil {
			n0 := len(e.AssumeLog)
			nk := qTry(func() {
				known = e.qRowsExec(sel, x.Cols, params, st)
				if step.cut == true && (len(known.Recs) > 0 || e.QLastExecPartial) {
					panic(&base.NotKnown{}) // группы ИТОГИ по неполным строкам (без механизма – по любым) не считаем
				}
				if _, isSpec := step.cut.(*Dict); isSpec && e.QLastExecPartial {
					panic(&base.NotKnown{})
				}
			})
			if nk != nil {
				if !per {
					return nil
				}
				if sel.Into != "" {
					e.QRows.Delete(py.Lower(sel.Into))
					lost.Add(py.Lower(sel.Into))
				}
				out = append(out, e.MovLinPut(e.qUnknownBatchResult(x, mid), lin))
				continue
			}
			if e.QLastExecPartial {
				known.Partial = true // известные строки и, может быть, ещё
			}
			taint := qUniq(e.AssumeLog[n0:])
			if len(lin) > 0 && len(known.Recs) == 0 && !e.QLastExecPartial {
				// пустой результат: части, все строки которых отсекло ГДЕ, – в lineage (cut); решили данные
				// документа – допущения, на которых посчитаны источники, исхода не решали
				cuts := *e.qLastExecCut
				for k := 0; k < len(lin) && k < len(cuts); k++ {
					if cuts[k] != nil && cuts[k].Where {
						lin[k].Set("cut", true)
					}
				}
				if len(taint) > 0 && e.movEmptyByData(sel, lin, cuts, st) {
					taint = nil
				}
			}
			if len(taint) > 0 {
				known.Taint = taint // посчитан на допущениях
			}
		}
		res := e.QResult(x, params, st, known, false)
		if mid && x.Into != "" {
			res = e.extMidResult(x, params, st) // (base.Ext) ПОМЕСТИТЬ – строки временной таблицы
		}
		if known != nil && len(known.Taint) > 0 && extMidStmt(x, mid).Into == "" {
			res.B.P().Set("\x00assumed", base.H(known.Taint))
		}
		if spec, ok := step.cut.(*Dict); ok {
			// группировки ИТОГИ – при выборке (q_totals_tree); порядок групп – по УПОРЯДОЧИТЬ ПО
			tot := spec.Copy()
			tot.Set("order", sel.Order)
			res.B.P().Set("\x00totals", base.H(tot))
		}
		out = append(out, e.MovLinPut(res, lin))
	}
	if per {
		all := true
		for _, r := range out {
			if rc, ok := r.(*base.Coll); !ok || rc.Kind != "?" {
				all = false
				break
			}
		}
		if all {
			return nil
		}
	}
	e.MovTempsOut(c, e.QRows, st, lost, tail)
	if per {
		e.MovLinOut(c, tlin, st)
	}
	if qExecKey(key) {
		return out[extExecLast(len(out), func(i int) bool { return got[i].Drop })] // (base.Ext) без УНИЧТОЖИТЬ
	}
	return e.Rt().NewColl("array", &base.List{V: out}, base.Bool8(tail), false)
}

// qUniq – tuple(dict.fromkeys(xs)): без повторов, порядок первого появления; пусто – nil.
func qUniq(xs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// qExec – тело QExec (q_exec).
func (e *Engine) qExec(c *base.Coll, key string, st *base.State) base.Value {
	if qIsBool(dictGet(e.Sample, "records"), false) {
		return nil
	}
	text, ok := qText(c, st)
	tail := false
	if !ok && e.BaseLive() && !qExecKey(key) {
		// пример мастера: пакет склеен из текстов (СтрСоединить), часть которых неизвестна, – известное начало,
		// результаты дальше неизвестны (их число тоже), как в режиме движений (mov_text_known)
		text, ok = e.MovTextKnown(c, st)
		tail = true
	}
	if !ok {
		return nil
	}
	results := e.QRun(text, e.QParams(c, st), st)
	if results == nil {
		return nil
	}
	if qExecKey(key) {
		if len(results) > 0 {
			return results[extExecLastText(text, len(results))] // (base.Ext) без УНИЧТОЖИТЬ: ext_exec_last.go
		}
		return base.U
	}
	arr := e.Rt().Arr("array", results...)
	if tail {
		arr.B.Partial = 1
	}
	return arr
}

// qBatch – тело QBatch (q_batch).
func (e *Engine) qBatch(c *base.Coll, key string, st *base.State) base.Value {
	text, ok := qText(c, st)
	if !ok {
		return nil
	}
	mid := qMidKey(key)
	stmts := dcs.Statements(text)
	if e.Rt().Mech.Platform && !mid {
		// результат каждого запроса – РезультатЗапроса с неизвестными записями (как у запроса проведения, не
		// исполненного по строкам), а не объект неизвестного вида: Неопределено среди результатов пакета не бывает
		got := dcs.NewQueryTypes(e.qMetaOf(), nil).Batch(text, nil)
		if len(got) == len(stmts) {
			out := make([]base.Value, len(got))
			for i := range got {
				out[i] = e.qUnknownResult(&got[i])
			}
			return e.Rt().Arr("array", out...)
		}
	}
	var out []base.Value
	for _, s := range stmts {
		res := e.Rt().Empty("?")
		into := !s.Drop && qReInto.Search(dcs.Mask(s.Text)) != nil
		var cols base.Tuple
		switch {
		case s.Drop || into && mid:
		case into:
			cols = base.Tuple{"количество"}
		default:
			cols = qStrTuple(base.QueryColumns(s.Text))
		}
		if len(cols) > 0 {
			res.B.P().Set("\x00cols", base.H(cols))
		}
		out = append(out, res)
	}
	return e.Rt().Arr("array", out...)
}

// qRun – тело QRun (q_run).
func (e *Engine) qRun(text string, params *py.Dict[string, base.Value], st *base.State) []base.Value {
	if base.Ext {
		e.extCodeQuery(text) // сверх оракула: таблицы, которые читает «Сформировать» (ext_compose.go)
	}
	ctx := e.Ctx()
	own := (ctx.Kind == "object" || ctx.Kind == "manager") && ctx.Type == e.Meta.Kind && ctx.Obj == e.Meta.Name
	if e.QCounts == nil {
		e.QCounts = map[string]base.Value{}
	}
	fromTemp := false
	for t := range e.QCounts {
		if pyre.Cached(`(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)\s+`+pyre.Escape(t)+`\b`, pyre.I).Search(text) != nil {
			fromTemp = true
			break
		}
	}
	// про пример – и запрос схемы компоновки из макета с отбором по полям расширения по данным примера
	// форма владельца как редактор набора (editor_session, сеанс session_open): аналитик видит в ней записи базы – её
	// запросы про пример
	relevant := own || fromTemp || e.DcRel || truthy(dictGet(e.Sample, "editor")) ||
		truthy(dictGet(e.Sample, "session"))
	if !relevant {
		for _, v := range params.Values() {
			if e.Tainted(v, st, 0) {
				relevant = true
				break
			}
		}
	}
	if !relevant {
		for _, x := range e.QExtTpl.Values() {
			if e.Tainted(x.(base.Tuple)[1], st, 0) {
				relevant = true
				break
			}
		}
	}
	if e.HistoryRun {
		// история базы примера: код базы исполняется по-настоящему – любой запрос по строкам или неизвестен с
		// причиной, примерных записей нет (q_run_plan)
		relevant = true
	}
	if !relevant && e.Track && e.Pressing {
		// формирование отчёта мастера (press): обороты и остатки регистров накопления – данные отчёта, про пример
		// (записи – по отборам запроса, без отбора – пример №1: q_reg_rows), и когда запрос не задаёт объекты
		// примера (все статьи вида бюджета)
		e.Rt().QMaybeRows(text, e.QRows.Has, dcs.Clean)
		for _, x := range e.Rt().QSources(text) {
			if k, _, _ := strings.Cut(x, "."); k == "регистрнакопления" || k == "accumulationregister" {
				relevant = true
				break
			}
		}
	}
	if !(relevant || e.Track) {
		// запрос не про объекты примера (служебные данные программы): как без режима – результат неизвестен
		return nil
	}
	qt := dcs.NewQueryTypes(e.MetaOf, nil)
	if e.qTemps == nil {
		e.qTemps = py.NewDict[string, dcs.Cols]()
	}
	if e.Track {
		return e.qRunRows(qt, text, params, st, relevant)
	}
	stmts := qt.Batch(text, e.qTemps)
	out := make([]base.Value, len(stmts))
	for i := range stmts {
		out[i] = e.QResult(&stmts[i], params, st, nil, true)
	}
	return out
}

// qRunRows – q_run_rows: пример мастера: пакет, в котором запрос по известным строкам – все источники в частях
// объединения – таблица-параметр или временная таблица с известными строками, или источников нет (одна строка) –
// исполняется по строкам (q_rows_exec), остальные – примерными записями, если пакет про объекты примера (relevant);
// иначе (служебный пакет не целиком по строкам) – None, результат неизвестен, как без режима.
func (e *Engine) qRunRows(qt *dcs.QueryTypes, text string, params *py.Dict[string, base.Value], st *base.State,
	relevant bool) []base.Value {
	if e.QRows == nil {
		e.QRows = py.NewDict[string, *QKnown]()
	}
	rows := e.QRows
	known := false
	if !relevant {
		if e.qKnownBatch(text, rows) {
			// таблицы объектов – только по записям с известными данными (q_obj_planned), временные таблицы с
			// известными строками – по строкам
			known = true
		} else if !e.Rt().QMaybeRows(text, rows.Has, dcs.Clean) {
			return nil
		}
	}
	prev, prevKnown := e.QRel, e.QKnownOnly
	e.QRel, e.QKnownOnly = relevant, known // примерные записи регистров – только у запроса про пример
	defer func() { e.QRel, e.QKnownOnly = prev, prevKnown }()
	return e.qRunPlan(qt, text, params, st, relevant, rows)
}

// qKnownBatch – q_known_batch: служебный пакет, который может читать только записи с известными данными: его
// источники – временные таблицы и параметры с известными строками, таблицы ссылочных объектов (привязку их записей к
// известным – по ссылке на предопределённые и записи примера, по значению среди записей примера – проверяет
// q_obj_planned) и при формировании отчёта – регистры сведений, пустые в базе примера (q_info_new).
func (e *Engine) qKnownBatch(text string, rows *py.Dict[string, *QKnown]) bool {
	rt := e.Rt()
	rt.QMaybeRows(text, rows.Has, dcs.Clean)
	var srcs []string
	for _, x := range rt.QSources(text) {
		if !rows.Has(x) {
			srcs = append(srcs, x)
		}
	}
	if len(srcs) == 0 {
		return false
	}
	for _, x := range srcs {
		k, rest, _ := strings.Cut(x, ".")
		if !(base.ObjTables[k] || base.InfoTables[k] && e.qInfoNew(rest) != nil || e.BaseRegKnown(x)) {
			return false
		}
	}
	return true
}

// qInfoNew – q_info_new: пример мастера, формирование отчёта (раунд 169): регистр сведений в служебном пакете – как
// в новой базе 1С, пуст, пока его записи не появились: код его не писал (reg_rows), запрос про пример его не читал
// (q_info_rows, reg_first), обработчики создания базы его не называют (base_named – при создании базы 1С его не
// заполняет). → метаданные регистра | nil – записи могут быть (неизвестны, как раньше).
func (e *Engine) qInfoNew(name string) *meta.Meta {
	if !(e.Track && e.Pressing) {
		return nil
	}
	m := e.MetaOf.Of("InformationRegister", e.MetaProper("InformationRegister", py.Lower(name), name))
	if m == nil {
		return nil
	}
	reg := py.Lower(m.Name)
	if e.RegRows.Has(reg) || e.RegFirst.Has(reg) || e.BaseNamed("InformationRegister", m.Name) ||
		e.BaseRegs.Has(Key2{"InformationRegister", reg}) {
		return nil
	}
	return m
}

// qInfoEmpty – q_info_empty: источник части служебного пакета (q_known_only) – основная таблица регистра сведений,
// пустого в базе примера при формировании (q_info_new).
func (e *Engine) qInfoEmpty(s QSrc) bool {
	return s.Kind == "meta" && s.Meta.Kind == "InformationRegister" && e.QKnownOnly && s.Meta.Sub == "" &&
		!s.Meta.Args && e.qInfoNew(s.Meta.Name) != nil
}

// qInfoCols – q_info_cols: колонки основной таблицы регистра сведений: период (у периодического), регистратор, номер
// строки и активность (у подчинённого регистратору), измерения, ресурсы, реквизиты → [(колонка, имя)].
func qInfoCols(m *meta.Meta) [][2]string {
	var out [][2]string
	if _, ok := base.IrUnits.Get(py.Lower(m.Periodicity)); ok {
		out = append(out, [2]string{"период", "Период"})
	}
	if py.Lower(m.WriteMode) == "recordersubordinate" {
		out = append(out, [2]string{"регистратор", "Регистратор"}, [2]string{"номерстроки", "НомерСтроки"},
			[2]string{"активность", "Активность"})
	}
	for n, a := range m.Attrs.All() {
		if a.Role == "Dimension" {
			out = append(out, [2]string{py.Lower(n), n})
		}
	}
	for n, a := range m.Attrs.All() {
		if a.Role == "Resource" || a.Role == "Attribute" {
			out = append(out, [2]string{py.Lower(n), n})
		}
	}
	return out
}

// qRunPlan – q_run_plan: q_run_rows: какие запросы пакета – по строкам (q_rows_known), исполнение по порядку. Отбор
// компоновки схемы из макета по полям расширения {...} – в условие частей запроса, как его кладёт платформа
// (q_ext_where).
func (e *Engine) qRunPlan(qt *dcs.QueryTypes, text string, params *py.Dict[string, base.Value], st *base.State,
	relevant bool, rows *py.Dict[string, *QKnown]) []base.Value {
	names := NewSet(rows.Keys()...)
	var plan []QQuery
	var why []string
	tots := map[int]*Dict{}
	if e.qLost == nil {
		e.qLost = NewSet[string]() // временные таблицы, строки которых неизвестны (M2)
	}
	lost := e.qLost
	// поля, по которым отбор компоновки кладётся в запрос: поля расширения {...} или (динамический список – поля
	// списка, dynlist_rows) заданные q_ext_decl
	var exts [][]*py.Dict[string, string]
	if e.QExtTpl.Len() > 0 {
		if e.QExtDecl != nil {
			exts = *e.QExtDecl
		} else {
			exts = dcs.StatementExts(text)
		}
	}
	logging := e.PressLogging()
	var parsed []qParsed // нажатия аналитика: разбор каждого запроса пакета – откуда значения (q_src_batch)
	for i, s := range dcs.Statements(text) {
		stmt, own := s.Text, s.Strings
		var sel QQuery
		bad := ""
		if s.Drop {
			low, dropped := "", ""
			if m := qReDropName.Search(stmt); m != nil {
				low, dropped = py.Lower(m.Group(1)), m.Group(1)
			}
			names.Discard(low)
			lost.Discard(low)
			if logging {
				parsed = append(parsed, qParsed{dropped: dropped, text: stmt})
			}
		} else {
			sel = dcs.Select(stmt, own)
			if logging {
				into := ""
				if sel != nil {
					into = sel.Into
				}
				if into == "" {
					if m := qReIntoName.Search(dcs.Mask(stmt)); m != nil {
						into = m.Group(1)
					}
				}
				parsed = append(parsed, qParsed{sel: sel, into: into, text: stmt})
			}
			var t *pyre.Match
			if sel == nil && e.BaseLive() {
				t = qReTotals.Search(dcs.Mask(stmt))
			}
			if t != nil {
				// ИТОГИ ПО в базе примера: запрос до ИТОГИ по строкам, группировки – при обходе (q_totals_tree)
				head := stmt[:t.Start(0)]
				hsel := dcs.Select(head, own[:min(len(own), strings.Count(head, `"S"`))])
				var tot *Dict
				if hsel != nil {
					tot = qTotalsSpec(stmt, hsel)
				}
				if tot != nil {
					spec := tot.Copy()
					order := hsel.Order
					if order == nil {
						order = []QOrder{}
					}
					spec.Set("order", order)
					sel, tots[i] = hsel, spec
				}
			}
			if sel == nil && relevant && (qReadsRows(stmt, names) || e.HistoryRun) {
				// запрос по строкам в памяти, который разбор не взял, – пробел платформы (слова, где он встал);
				// результат неизвестен, а не примерные записи по типам колонок
				f, _ := dcs.SelectFailure(stmt, own)
				if f == "" {
					f = qHead(stmt)
				}
				bad = "«" + f + "»"
				e.Gap("запрос не разобран", bad)
				bad = "запрос не разобран: " + bad
			}
			if bad == "" && relevant && lost.Len() > 0 {
				for _, m := range qReFrom.FindIter(dcs.Mask(stmt)) {
					if lost.Has(py.Lower(m.Group(1))) {
						bad = "строки временной таблицы неизвестны" // её запрос не исполнился (M2)
						sel = nil
						break
					}
				}
			}
			if sel != nil && i < len(exts) {
				sel = e.qExtWhere(sel, exts[i])
			}
			if sel != nil && !e.qRowsKnown(sel, params, names, st) {
				if relevant && bad == "" && (e.HistoryRun || e.BaseNew && qReadsRows(stmt, names)) {
					// история базы примера: примерных записей нет – запрос не по строкам неизвестен; в базе с
					// историей так же запрос по строкам в памяти, соединённым с таблицей, записи которой неизвестны
					// (M2): примерные записи по типам колонок рядом с известными строками неверны
					bad = "не по строкам: " + e.qUnknownSrc(sel, params, names, st)
				}
				sel = nil
			}
			into := ""
			if sel != nil {
				into = sel.Into
			} else if m := qReIntoName.Search(dcs.Mask(stmt)); m != nil {
				into = m.Group(1)
			}
			if into != "" {
				if base.Ext {
					e.extTempNamed(into) // сверх оракула: имя таблицы, как в запросе (ext_query.go)
				}
				if sel != nil {
					names.Add(py.Lower(into))
				} else {
					names.Discard(py.Lower(into))
				}
				if bad != "" {
					lost.Add(py.Lower(into))
				} else {
					lost.Discard(py.Lower(into))
				}
			}
			if sel == nil && !relevant {
				return nil // служебный пакет не целиком по строкам: результат неизвестен (типы не нужны)
			}
		}
		plan = append(plan, sel)
		why = append(why, bad)
	}
	stmts := qt.Batch(text, e.qTemps)
	if len(stmts) != len(plan) {
		return nil
	}
	pr := make([]bool, len(plan)) // какие запросы пакета – по известным строкам
	for i, sel := range plan {
		pr[i] = sel != nil
	}
	e.QPlanRows = pr
	var srcs []*QSrcInfo
	if logging && len(parsed) == len(plan) {
		srcs = e.qSrcBatch(parsed, params)
	}
	out := []base.Value{}
	for i := range stmts {
		x, sel, bad := &stmts[i], plan[i], why[i]
		var known *QKnown
		if sel != nil {
			if len(srcs) > 0 {
				srcs[i].Cases = map[*base.Value][]int{} // ветви ВЫБОР по строкам этого запроса
				e.qCaseLog = srcs[i].Cases
			}
			nk := qTry(func() { known = e.qRowsExec(sel, x.Cols, params, st) })
			if len(srcs) > 0 {
				e.qCaseLog = nil
			}
			if nk != nil {
				if !relevant {
					return nil
				}
				bad = "«" + qHead(x.Text) + "»"
				if nk.What != "" {
					bad += ": " + nk.What
				}
				e.Gap("запрос по строкам не исполнен", bad)
				bad = "запрос по строкам не исполнен: " + bad
			}
		}
		if bad != "" {
			res := e.qRowsUnknown(x, bad)
			out = append(out, res)
			if len(srcs) > 0 {
				qSrcPut(res, srcs[i], nil)
			}
			continue
		}
		res := e.QResult(x, params, st, known, relevant)
		if tot, ok := tots[i]; ok && res != nil && res.B.P() != nil && res.B.P().Has("\x00totals") {
			res.B.P().Set("\x00totals", base.H(tot))
		}
		if len(srcs) > 0 {
			qSrcPut(res, srcs[i], known)
		}
		out = append(out, res)
	}
	return out
}

// qUnknownSrc – q_unknown_src: Источник запроса, из-за которого он не по строкам (q_rows_known), – словами для
// причины.
func (e *Engine) qUnknownSrc(sel QQuery, params *py.Dict[string, base.Value], names *Set[string], st *base.State) string {
	for _, part := range sel.Parts {
		for j, s := range base.QFlat(part.From) {
			cp := *s
			if j == 0 {
				cp.Join = ""
			}
			if e.qFromKnown([]QSrc{&cp}, part, params, names, st) {
				continue
			}
			switch s.Kind {
			case "sub":
				return "вложенный запрос: " + e.qUnknownSrc(s.Query, params, names, st)
			case "temp":
				return "временная таблица " + s.Name + " – строки неизвестны"
			}
			if s.Name != "" {
				return s.Name
			}
			var ps []string
			for _, x := range []string{s.Meta.Kind, s.Meta.Name, s.Meta.Sub} {
				if x != "" {
					ps = append(ps, x)
				}
			}
			if len(ps) > 0 {
				return strings.Join(ps, ".")
			}
			return s.Kind
		}
	}
	return "соединение"
}

// qRowsUnknown – q_rows_unknown: M2: результат запроса по строкам в памяти, который не исполнился (не разобран,
// условие или источник неизвестны), – неизвестен, а не примерные записи по типам колонок: по ним лист выглядит
// построенным, но неверен. Его временная таблица – тоже неизвестна (q_lost: запросы по ней – так же). Прогон, который
// строит лист (у отчёта с кнопкой – формирование), запоминает почему (q_unknown): такой лист не досчитан
// (canvas._template_result).
func (e *Engine) qRowsUnknown(x *dcs.BatchStmt, why string) *base.Coll {
	if into := py.Lower(x.Into); into != "" {
		if e.qLost == nil {
			e.qLost = NewSet[string]()
		}
		e.qLost.Add(into)
		if e.QRows.Len() > 0 {
			e.QRows.Delete(into)
		}
		delete(e.QCounts, into)
	}
	if e.Sample.Len() > 0 && !(truthy(dictGet(e.Sample, "press")) && !e.Pressing) {
		if !qContains(e.QUnknown, why) {
			e.QUnknown = append(e.QUnknown, why)
		}
	}
	return e.qUnknownResult(x) // колонки – из текста, записи неизвестны
}

// qContains – x in xs.
func qContains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// qExtWhere – q_ext_where: отбор компоновки схемы из макета (q_ext_tpl) по полю расширения {...} – в условие ГДЕ той
// части запроса, где это поле объявлено (decls – поля расширения по частям, dcs.statement_exts): так его кладёт
// платформа. Узел условия – ("dcx", выражение, вид сравнения, значение): сравнение – как у отбора компоновки
// (dcx_cmp). Разбор select общий – части копируются.
func (e *Engine) qExtWhere(sel QQuery, decls []*py.Dict[string, string]) QQuery {
	if len(decls) != len(sel.Parts) {
		all := py.NewDict[string, string]()
		for _, d := range decls {
			for k, v := range d.All() {
				all.Set(k, v)
			}
		}
		decls = make([]*py.Dict[string, string], len(sel.Parts))
		for i := range decls {
			decls[i] = all
		}
	}
	parts, hit := make([]*base.QPart, len(sel.Parts)), false
	for i, p := range sel.Parts {
		w := p.Where
		for a, x := range e.QExtTpl.All() {
			t := x.(base.Tuple) // (вид сравнения, значение)
			var ex base.Tuple
			if d, ok := decls[i].Get(a); ok {
				ex = dcs.Expression(d)
			}
			if ex != nil {
				c := base.Tuple{"dcx", ex, t[0], t[1]}
				if w == nil {
					w = c
				} else {
					w = base.Tuple{"and", w, c}
				}
				hit = true
				if e.QExtUsed == nil {
					e.QExtUsed = NewSet[string]()
				}
				e.QExtUsed.Add(a) // отбор в запросе (у схемы из кода – dc_set его проверяет)
			}
		}
		np := *p
		np.Where = w
		parts[i] = &np
	}
	if !hit {
		return sel
	}
	ns := *sel
	ns.Parts = parts
	return &ns
}

// qRowsKnown – q_rows_known: все источники запроса (dcs.select) – таблица-параметр с известными строками, временная
// таблица из names (известные строки на этот запрос пакета), вложенный запрос и вложенное соединение из таких же,
// регистр накопления в запросе про пример (примерные записи, q_reg_rows), таблица ссылочного объекта с привязкой
// записей (q_obj_planned) или таблица базы, соединённая с известными строками (ЛЕВОЕ, ВНУТРЕННЕЕ, через запятую): её
// записи нужны, только если известная сторона не пуста (q_part); в режиме допущений таблица базы – пустая.
func (e *Engine) qRowsKnown(sel QQuery, params *py.Dict[string, base.Value], names *Set[string], st *base.State) bool {
	for _, part := range sel.Parts {
		if !e.qStaticFalse(part, params, st) && !e.qFromKnown(part.From, part, params, names, st) {
			return false
		}
	}
	return true
}

// qStaticFalse – q_static_false: пример мастера: часть ГДЕ без полей источников (параметры, литералы) – Ложь или NULL:
// строк в части нет при любых записях её источников («... И НЕ &ЭтоНовый» у нового объекта), их записи не нужны
// (q_part_rows).
func (e *Engine) qStaticFalse(part QPart, params *py.Dict[string, base.Value], st *base.State) bool {
	if !e.BaseLive() || part.Where == nil {
		return false
	}
	for _, c := range base.QConj(part.Where) {
		if refs, ok := base.QRefs(c, nil); ok && len(refs) == 0 {
			v := e.qEval(c, py.NewDict[string, any](), nil, params, st, nil)
			if qIsBool(v, false) || v == base.NULL {
				return true
			}
		}
	}
	return false
}

// qFromKnown – q_from_known: q_rows_known: источники части запроса (или вложенного соединения) по порядку.
func (e *Engine) qFromKnown(srcs []*base.QSrc, part QPart, params *py.Dict[string, base.Value], names *Set[string],
	st *base.State) bool {
	for j, s := range srcs {
		switch {
		case s.Kind == "temp":
			if !names.Has(s.Name) {
				return false
			}
		case s.Kind == "sub":
			if !e.qRowsKnown(s.Query, params, names, st) {
				return false
			}
		case s.Kind == "nest":
			if !e.qFromKnown(s.From, part, params, names, st) {
				return false
			}
		case s.Kind == "meta" && (s.Meta.Kind == "Constant" || s.Meta.Kind == "Constants"):
			// таблица константы (констант) – одна запись: значения констант (q_src)
		case s.Kind == "meta":
			if e.MovOwnSrc(s, part, params, st) {
				continue // таблица самого документа по его ссылке – записанное прогоном
			}
			if e.BaseRegOf(s) != nil || e.BaseRegVtOf(s) != nil || e.BaseDocsOf(s) != nil {
				continue // регистр или документы базы примера, которые записал код (rt/sample_regs.py)
			}
			if e.BaseNew && (s.Meta.Kind == "InformationRegister" || s.Meta.Kind == "AccumulationRegister") {
				if e.qLeftOne(s) != nil {
					continue // ЛЕВОЕ соединение не больше чем с одной записью: строки те же, поля неизвестны
				}
				return false // база с историей: записи регистра неизвестны – не примерные записи
			}
			if e.extComposeObjs(s) {
				continue // сверх оракула: объекты, на которые ссылаются строки (ext_compose.go)
			}
			if e.MovCacheSrc(s) != nil {
				continue // кеш, который 1С считает сама, – как при промахе: пуст
			}
			if e.Assume {
				continue // допущения («пустая база»): таблица базы – без записей (q_src)
			}
			k := s.Meta.Kind
			if !(e.QRel && k == "AccumulationRegister") &&
				!(j > 0 && (s.Join == "left" || s.Join == "inner" || s.Join == "cross")) &&
				!(k == "Enum" && s.Meta.Sub == "" && (e.QRel || e.QKnownOnly)) &&
				!e.qInfoEmpty(s) && !e.qObjPlanned(s, part, params, st) {
				return false
			}
		default:
			v, _ := params.Get(s.Name)
			if s.Kind != "param" || e.qParamRows(v, st) == nil {
				return false
			}
		}
	}
	return true
}

// qLeftOne – q_left_one: ЛЕВОЕ соединение с регистром сведений, у которого на строку не больше одной записи: срез
// (СрезПоследних, СрезПервых) или основная таблица непериодического независимого регистра – одна запись на набор
// измерений, – и каждое измерение задано одним значением: «Измерение = значение» в условии среза (параметр, литерал)
// или «Псевдоним.Измерение = выражение» других источников в условии ПО. Строки такого соединения – строки слева, по
// одной, при любых записях регистра (как у платформы); его поля – из записей, неизвестных – неизвестны. → метаданные
// регистра | nil.
func (e *Engine) qLeftOne(s QSrc) *meta.Meta {
	if s.Kind != "meta" || s.Join != "left" || s.Meta.Kind != "InformationRegister" {
		return nil
	}
	name := s.Meta.Name
	m := e.metaRtOf("InformationRegister", e.MetaProper("InformationRegister", py.Lower(name), name))
	if m == nil {
		return nil
	}
	vt := py.Lower(s.Meta.Sub)
	if vt != "" {
		if vt != "срезпоследних" && vt != "срезпервых" && vt != "slicelast" && vt != "slicefirst" {
			return nil
		}
	} else {
		per := m.Periodicity
		if per == "" {
			per = "Nonperiodical"
		}
		if py.Lower(per) != "nonperiodical" || py.Lower(m.WriteMode) == "recordersubordinate" {
			return nil
		}
	}
	dims := map[string]bool{}
	for n, a := range m.Attrs.All() {
		if a.Role == "Dimension" {
			dims[py.Lower(n)] = true
		}
	}
	bound := map[string]bool{}
	var cond base.Tuple
	if vt != "" && len(s.Params) > 1 {
		cond, _ = s.Params[1].(base.Tuple)
	}
	for _, c := range base.QConj(cond) {
		f, other := base.QOwn(c, "", true) // условие среза – над полями регистра, без псевдонима
		if dims[f] && len(base.QPaths(other)) == 0 {
			bound[f] = true
		}
	}
	for _, c := range base.QConj(s.On) {
		f, other := base.QOwn(c, s.Alias, false)
		if dims[f] && !base.QHasBare(other) {
			bound[f] = true
		}
	}
	for d := range dims {
		if !bound[d] {
			return nil
		}
	}
	return m
}

// qSrc – q_src: строки источника части запроса по строкам → ([(колонка, имя)], [строка {колонка: значение}]) | nil
// – неизвестны: таблица-параметр, временная таблица, вложенный запрос, примерные записи регистра накопления и
// регистра сведений (q_info_rows), записи ссылочного объекта по привязке (q_obj_rows; views – уже соединённые строки,
// из них – значения привязки).
func (e *Engine) qSrc(s QSrc, params *py.Dict[string, base.Value], st *base.State, part QPart, views [][]qEnv) *qRows {
	k := s.Meta.Kind
	meta := s.Kind == "meta"
	switch {
	case s.Kind == "param":
		v, _ := params.Get(s.Name)
		return e.qParamRows(v, st)
	case s.Kind == "temp":
		return e.qTempRows(s.Name)
	case s.Kind == "sub":
		got := e.qRowsExec(s.Query, nil, params, st)
		e.QSrcPartial = e.QLastExecPartial
		return qKnownRows(got)
	case meta && k == "Constant":
		// таблица константы – одна запись, поле «Значение»: значение константы, как Константы.Имя.Получить()
		if s.Meta.Sub != "" || s.Meta.Args {
			return nil
		}
		row := py.NewDict[string, base.Value]()
		row.Set("значение", e.Const(s.Meta.Name))
		return &qRows{[][2]string{{"значение", "Значение"}}, []any{row}}
	case meta && k == "Constants":
		// таблица констант – одна запись, поле на каждую константу (значение – как Константы.Имя.Получить()): поля,
		// которые читает запрос
		names := e.qConstFields(part, s.Alias)
		out := &qRows{}
		row := py.NewDict[string, base.Value]()
		for _, n := range names {
			out.Cols = append(out.Cols, [2]string{py.Lower(n), n})
		}
		for _, n := range names {
			row.Set(py.Lower(n), e.Const(n))
		}
		out.Rows = []any{row}
		return out
	case meta && e.MovOwnSrc(s, part, params, st):
		t := e.MovOwnRows(s, st)
		if t == nil {
			return nil
		}
		out := &qRows{Cols: t.Cols}
		for _, r := range t.Rows {
			out.Rows = append(out.Rows, r)
		}
		return out
	}
	if meta && base.Ext && e.extRows != nil {
		if got := e.extBaseLinkedRows(s, part, params, st); got != nil {
			return got
		}
		if got := e.extBaseSlice(s, params, st); got != nil {
			return got
		}
		if got := e.extBaseSrc(s); got != nil {
			return got // (base.Ext) таблица из данных базы: ext_base_rows.go
		}
	}
	if meta {
		if reg := e.BaseRegOf(s); reg != nil {
			return e.BaseRegSrc(*reg) // записи регистра в базе примера, которые записал код
		}
		if reg := e.BaseRegVtOf(s); reg != nil {
			return e.BaseRegVt(s, *reg, params, st) // его виртуальная таблица – по этим записям
		}
		if docs := e.BaseDocsOf(s); docs != nil {
			return e.BaseDocsSrc(s, docs) // база с историей: документы – только те, что в ней есть
		}
		if e.BaseNew && (k == "InformationRegister" || k == "AccumulationRegister") {
			return nil // база с историей: записи регистра (его таблицы) неизвестны – не примерные записи
		}
		if e.extComposeObjs(s) {
			return e.qAssumedObjs(s, params, st, views, part) // сверх оракула (ext_compose.go)
		}
	}
	if meta && e.Movements {
		if m := e.MovCacheSrc(s); m != nil {
			return &qRows{qInfoCols(m), []any{}}
		}
	}
	switch {
	case meta && k == "Enum" && s.Meta.Sub == "" && (e.QRel || e.QKnownOnly || e.Assume):
		return e.qEnumRows(s)
	case meta && base.ObjKinds[k] && (e.QRel || e.QKnownOnly):
		return e.qObjRows(s, params, st, part, views)
	case e.qInfoEmpty(s):
		return &qRows{qInfoCols(e.qInfoNew(s.Meta.Name)), []any{}}
	case meta && e.QRel && k == "InformationRegister":
		return e.qInfoRows(s, params, st, part, views)
	case meta && e.QRel:
		return e.qRegRows(s, params, st, part)
	case meta && e.Assume && base.ObjKinds[k] && s.Meta.Sub == "":
		return e.qAssumedObjs(s, params, st, views, part)
	}
	if meta && e.Assume && base.ObjKinds[k] && s.Meta.Sub != "" && !s.Meta.Args {
		if got := e.qAssumedTs(s, params, st, part, views); got != nil {
			return got
		}
	}
	if meta && e.Assume && k != "Constant" && k != "Constants" {
		// допущения («пустая база»): таблица базы – без записей (виртуальная тоже); соединение с ней – NULL у её
		// полей, выборка из неё – без строк. Колонки не нужны: строк нет. Данные из неё – на допущении
		e.AssumeLog = append(e.AssumeLog, e.qAssumedTable(s))
		return &qRows{[][2]string{}, []any{}}
	}
	return nil
}

// qKnownRows – строки запроса, исполненного по строкам, как источник: ([(колонка, имя)], [dict(zip(колонки,
// значения))]).
func qKnownRows(k *QKnown) *qRows {
	out := &qRows{Cols: [][2]string{}, Rows: []any{}}
	lows := make([]string, len(k.Cols))
	for i, c := range k.Cols {
		t := c.(base.Tuple)
		lows[i] = t[0].(string)
		out.Cols = append(out.Cols, [2]string{lows[i], t[1].(string)})
	}
	for _, r := range k.Recs {
		vals := r.(base.Tuple)[0].(base.Tuple)
		row := py.NewDict[string, base.Value]()
		for i := 0; i < len(lows) && i < len(vals); i++ {
			row.Set(lows[i], vals[i])
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// qConstFields – q_const_fields: таблица констант в части запроса: константы конфигурации, поля которых читает
// часть – «Псевдоним.Имя» и «Имя» без псевдонима → имена, как в конфигурации.
func (e *Engine) qConstFields(part QPart, alias string) []string {
	var objs *py.Dict[string, string]
	if e.Catalog != nil {
		objs = e.Catalog.Objects
	}
	var out []string
	var walk func(y any)
	walkQuery := func(q QQuery) {
		for _, p := range q.Parts {
			walk(p)
		}
		for _, o := range q.Order {
			walk(o.E)
		}
	}
	walk = func(y any) {
		switch x := y.(type) {
		case *base.QPart:
			walk(x.Top)
			for _, c := range x.Cols {
				walk(c)
			}
			for _, s := range x.From {
				walk(s)
			}
			walk(x.Where)
			for _, g := range x.Group {
				walk(g)
			}
			walk(x.Having)
		case *base.QSrc:
			for _, p := range x.Params {
				walk(p)
			}
			if x.Query != nil {
				walkQuery(x.Query)
			}
			for _, s := range x.From {
				walk(s)
			}
			walk(x.On)
		case *base.QQuery:
			walkQuery(x)
		case base.QCols:
			for _, z := range x {
				walk(z)
			}
		case base.Tuple:
			if len(x) == 2 && x[0] == "path" {
				if p, ok := x[1].(base.Tuple); ok && len(p) > 0 && qAllStr(p) {
					name := ""
					if len(p) == 2 && py.Lower(p[0].(string)) == alias {
						name = p[1].(string)
					} else if len(p) == 1 {
						name = p[0].(string)
					}
					if name != "" {
						if proper, _ := objs.Get("Constant." + py.Lower(name)); proper != "" && !qContains(out, proper) {
							out = append(out, proper)
						}
					}
					return
				}
			}
			for _, z := range x {
				walk(z)
			}
		}
	}
	walk(part)
	return out
}

// qEnumRows – q_enum_rows: таблица перечисления в запросе по строкам: записи – все его значения из метаданных
// (Ссылка, Порядок).
func (e *Engine) qEnumRows(s QSrc) *qRows {
	mo := e.MetaOf
	if mo == nil {
		mo = e.MovMetaOf // режим движений – метаданные из movements
	}
	var m *meta.Meta
	if mo != nil {
		m = mo.Of("Enum", s.Meta.Name)
	}
	if m == nil {
		return nil
	}
	refType := "перечислениессылка." + py.Lower(m.Name)
	out := &qRows{Cols: [][2]string{{"ссылка", "Ссылка"}, {"порядок", "Порядок"}}, Rows: []any{}}
	for i, vn := range m.ValueNames {
		row := py.NewDict[string, base.Value]()
		row.Set("ссылка", &base.Ref{Kind: "enum", Type: refType, Name: py.Lower(vn[0])})
		row.Set("порядок", int64(i))
		out.Rows = append(out.Rows, row)
	}
	return out
}

// qParamRows – q_param_rows: таблица значений – источник запроса → ([(колонка в нижнем регистре, имя)], [{колонка:
// значение}]) | nil – не таблица значений (дерево источником не бывает) или известны не все строки. Табличная часть
// нового объекта, строк которой код не менял, – пуста, как её выгрузка (ts_unload): запрос по ней строк не даёт.
func (e *Engine) qParamRows(v base.Value, st *base.State) *qRows {
	if sp, ok := v.(*base.Sp); ok && sp.Kind == "table" && !e.Written {
		v = e.TsUnload(sp.Name)
	}
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "p:vt" || base.InTree(c, st) != nil {
		return nil
	}
	sure, unsure := e.Iterate(c, st)
	if unsure {
		return nil
	}
	if e.Assume {
		if en, ok := st.R(c).P().Get("\x00assumed"); ok {
			e.AssumeLog = append(e.AssumeLog, en.V.([]string)...) // таблица, посчитанная на допущениях
		}
	}
	type col struct {
		low, name string
		td        base.Value
	}
	var cols []col
	if cc, ok := base.Prop(c, "колонки", nil, st).(*base.Coll); ok {
		for _, x := range st.R(cc).L().V {
			if n, ok := base.Prop(x, "имя", nil, st).(string); ok {
				cols = append(cols, col{py.Lower(n), n, base.Prop(x, "типзначения", nil, st)})
			}
		}
	}
	out := &qRows{Cols: [][2]string{}, Rows: []any{}}
	for _, x := range cols {
		out.Cols = append(out.Cols, [2]string{x.low, x.name})
	}
	for _, r := range sure {
		d := st.R(dcvColl(r)).P() // строка – не коллекция (неизвестное): st.r – AttributeError, как у Python
		row := py.NewDict[string, base.Value]()
		for _, x := range cols {
			if en, ok := d.Get(x.low); ok {
				row.Set(x.low, en.V)
			} else {
				row.Set(x.low, e.Rt().Default(x.td))
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// qTempRows – q_temp_rows: временная таблица с известными строками (q_rows) → ([(колонка, имя)], [{колонка:
// значение}]) | nil.
func (e *Engine) qTempRows(name string) *qRows {
	got, _ := e.QRows.Get(name)
	if got == nil {
		return nil
	}
	if got.Partial {
		e.QSrcPartial = true // временная таблица из неполного источника
	}
	if len(got.Taint) > 0 {
		e.AssumeLog = append(e.AssumeLog, got.Taint...) // временная таблица, посчитанная на допущениях
	}
	return qKnownRows(got)
}
