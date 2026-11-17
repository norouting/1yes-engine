// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// «Сформировать» сверх оракула (только Go, base.Ext; список – conform/EXT.md): отчёт, строки которого собирает код
// (внешние наборы данных, временные таблицы общих модулей), – как отчёт по схеме: запросы кода – по строкам базы
// примера, таблицы, которые они читают, – в итог (code_tables): по ним «чего не хватает» и поля «Заполнить примером».
package rt

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// extCodeKinds – таблицы фактов, которые читает код отчёта: их записи придумывает «Заполнить примером»; справочники –
// нет (их элементы модель придумывает по ссылкам полей, а код читает и служебные – пользователей, настройки).
var extCodeKinds = map[string]bool{"AccumulationRegister": true, "InformationRegister": true, "Document": true}

// reExtChain – слово или цепочка через точку («Т.АналитикаУчетаНоменклатуры.Номенклатура»): по словам – поля таблицы,
// которые читает отчёт, по цепочкам – реквизиты справочников по ссылке.
var reExtChain = pyre.MustCompile(`[^\W\d][\wЁё]*(?:\.[^\W\d][\wЁё]*)*`, 0)

// reExtRecorder – регистратор нужного вида: «X.Регистратор ССЫЛКА Документ.Имя», «ВЫРАЗИТЬ(X.Регистратор КАК
// Документ.Имя)» – документ тоже таблица, которую читает отчёт (viz ext_compose.go – то же для запросов схемы).
var reExtRecorder = pyre.MustCompile(
	`(?i)\.(?:Регистратор|Recorder)\s+(?:ССЫЛКА|REFS|КАК|AS)\s+(?:Документ|Document)\.([^\W\d][\wЁё]*)`, 0)

// extLinksMax – символов всех запросов связей в итоге.
const extLinksMax = 12000

// extDepth – вложенных запросов в источниках – не глубже.
const extDepth = 8

// extCodeQuery – пакет text, который исполняет «Сформировать» (composeOut): таблицы фактов в источниках его запросов
// (части объединения, вложенные запросы) – в e.extCode с цепочками слов запроса, который их читает.
func (e *Engine) extCodeQuery(text string) {
	if e.composeOut == nil {
		return
	}
	if e.extCode == nil {
		e.extCode = py.NewDict[string, map[string]bool]()
	}
	for _, s := range dcs.Statements(text) {
		if s.Drop {
			continue
		}
		sel := dcs.Select(s.Text, s.Strings)
		if sel == nil {
			continue
		}
		var chains []string
		hit := false
		add := func(kind, name string) {
			name = e.MetaProper(kind, py.Lower(name), name)
			if e.metaRtOf(kind, name) == nil {
				return
			}
			hit = true
			id := kind + "." + name
			got, ok := e.extCode.Get(id)
			if !ok {
				got = map[string]bool{}
				e.extCode.Set(id, got)
			}
			if chains == nil {
				for _, m := range reExtChain.FindIter(s.Text) {
					chains = append(chains, py.Lower(m.Group(0)))
				}
			}
			for _, c := range chains {
				got[c] = true
			}
		}
		var walk func(q *base.QQuery, depth int)
		walk = func(q *base.QQuery, depth int) {
			if q == nil || depth > extDepth {
				return
			}
			for _, p := range q.Parts {
				for _, src := range base.QFlat(p.From) {
					switch src.Kind {
					case "sub":
						walk(src.Query, depth+1)
					case "meta":
						if extCodeKinds[src.Meta.Kind] {
							add(src.Meta.Kind, src.Meta.Name)
						}
					}
				}
			}
		}
		walk(sel, 0)
		for _, m := range reExtRecorder.FindIter(s.Text) {
			add("Document", m.Group(1))
		}
		if hit {
			if l := dcs.ExtLinkText(s.Text, sel); l != "" && !slices.Contains(e.extLinks, l) {
				e.extLinks = append(e.extLinks, l)
			}
			e.extRawAdd("", s.Text)
		}
	}
}

// extCodeCall – вызов процедуры общего модуля callee при «Сформировать»: из модуля отчёта – модуль, запросы которого
// viz показывает модели «Заполнить примером» (на этих данных часть из них не исполняется: узлов дерева себестоимости
// на пустой базе нет); модули, которые вызывает уже он (общие помощники – выполнить с замером), – нет: их запросы о
// другом.
func (e *Engine) extCodeCall(callee *base.ModuleCtx) {
	if e.composeOut == nil || callee == nil || callee.Kind != "common" {
		return
	}
	cur := e.Ctx()
	if cur == nil || cur.Kind != "object" || cur.Type != "Report" {
		return
	}
	if len(e.extMods) == 0 {
		e.extMods = append(e.extMods, [3]string{"object", "Report", cur.Obj})
	}
	if m := [3]string{"common", "", callee.Name}; !slices.Contains(e.extMods, m) {
		e.extMods = append(e.extMods, m)
	}
}

// extCodeOut – таблицы, которые прочитал код при «Сформировать», – в итог: "code_tables": [[id, [цепочки слов]]] по
// порядку первого чтения.
func (e *Engine) extCodeOut(out *Dict) {
	if len(e.extRaw) > 0 {
		raw := []any{}
		for _, r := range e.extRaw {
			raw = append(raw, []any{r[0], r[1]})
		}
		out.Set("code_raw", raw)
		e.extRaw = nil
	}
	if len(e.extMods) > 0 {
		mods := []any{}
		for _, m := range e.extMods {
			mods = append(mods, []any{m[0], m[1], m[2]})
		}
		out.Set("code_modules", mods)
		e.extMods = nil
	}
	if len(e.extLinks) > 0 {
		links, n := []any{}, 0
		for _, l := range e.extLinks {
			if n += py.Len(l); n > extLinksMax {
				break
			}
			links = append(links, l)
		}
		out.Set("code_links", links)
		e.extLinks = nil
	}
	if e.extCode == nil || e.extCode.Len() == 0 {
		return
	}
	tabs := []any{}
	for id, got := range e.extCode.All() {
		ws := make([]string, 0, len(got))
		for w := range got {
			ws = append(ws, w)
		}
		sort.Strings(ws)
		l := make([]any, len(ws))
		for i, w := range ws {
			l[i] = w
		}
		tabs = append(tabs, []any{id, l})
	}
	out.Set("code_tables", tabs)
	e.extCode = nil
}

// extComposeObjs – источник запроса «Сформировать» по базе примера (composeOut; история базы – BaseNew; запросы по
// строкам – HistoryRun) – таблица ссылочного объекта, записей которого данные примера не задали: её строки – объекты,
// на которые ссылаются строки и параметры запроса, и предопределённые (qAssumedObjs), а не «неизвестно» – в базе, где
// есть записи, есть и объекты, на которые они ссылаются (отчёт из кода читает организации и настройки учёта).
func (e *Engine) extComposeObjs(s QSrc) bool {
	return base.Ext && e.composeOut != nil && e.BaseNew && e.HistoryRun && s.Kind == "meta" &&
		base.ObjKinds[s.Meta.Kind] && s.Meta.Sub == "" && !s.Meta.Args
}

// extComposeRun – ПриКомпоновкеРезультата при «Сформировать»: запросы – по строкам базы примера (HistoryRun) →
// восстановить после. Бюджеты – прежние: ×BaseBudgetX вдесятеро удлинял тяжёлые отчёты (минуты на «Сформировать» при
// обрыве ответа балансировщиком через 50 с), а дереву себестоимости ERP бюджета хватает и так.
func (e *Engine) extComposeRun() func() {
	history := e.HistoryRun
	e.HistoryRun = true
	return func() { e.HistoryRun = history }
}

// extSchemaLinks – схема, которую код компонует при «Сформировать» (КомпоновщикМакета.Выполнить: дерево
// себестоимости – схема «Дерево себестоимости продукции»): запросы её наборов, которые читают таблицы фактов, – в
// связи для модели «Заполнить примером» (откуда поля временной таблицы, которую код потом соединяет с движениями).
func (e *Engine) extSchemaLinks(sets []*dcs.DataSet) {
	if e.composeOut == nil {
		return
	}
	todo := slices.Clone(sets)
	for len(todo) > 0 {
		ds := todo[0]
		todo = append(todo[1:], ds.Items...)
		if ds.Kind != "query" || ds.Query == "" {
			continue
		}
		low := py.Lower(ds.Query)
		if !strings.Contains(low, "регистрнакопления.") && !strings.Contains(low, "регистрсведений.") &&
			!strings.Contains(low, "документ.") {
			continue
		}
		e.extRawAdd(ds.Name, ds.Query)
		for _, l := range dcs.ExtLinkTexts(ds.Query) {
			l = "набор схемы «" + ds.Name + "» (так же называется его временная таблица): " + l
			if !slices.Contains(e.extLinks, l) {
				e.extLinks = append(e.extLinks, l)
			}
		}
	}
}

// extRawMax – запросов «Сформировать» в итоге для правил связей (viz) – не больше.
const extRawMax = 300

// extRawAdd – запрос «Сформировать» по таблицам фактов (name – набор схемы, его строки – временная таблица name) – в
// итог для правил связей модели «Заполнить примером» (dcs.ExtJoinRules в viz).
func (e *Engine) extRawAdd(name, text string) {
	r := [2]string{name, text}
	if len(e.extRaw) < extRawMax && !slices.Contains(e.extRaw, r) {
		e.extRaw = append(e.extRaw, r)
	}
}

// extParamPres – представление значения параметра name из доступных значений схемы листа (availableValue): в блоке
// «Параметры:» 1С выводит его («Данные по себестоимости: В валюте упр. учета с НДС»), а не значение («1»).
func extParamPres(sheet *dcs.Schema, name string, v base.Value) (string, bool) {
	if sheet == nil {
		return "", false
	}
	p, _ := sheet.Params.Get(name)
	if p == nil {
		return "", false
	}
	for _, a := range p.Avail {
		if a.V == nil {
			continue
		}
		t, match := py.Strip(a.V.Text), false
		switch x := base.Plain(v).(type) {
		case string:
			match = t == x
		case bool:
			match = t == "true" && x || t == "false" && !x
		default:
			match = base.IsNumber(x) && t != "" && py.ParseFloat(t) == py.ToFloat(x)
		}
		if s, ok := a.Pres.(string); match && ok {
			return s, true
		}
	}
	return "", false
}
