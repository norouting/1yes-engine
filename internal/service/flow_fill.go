// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_fill.py
//
// «Заполнить примером» ленты «Сформировать» отчёта: модель придумывает записи таблиц, из которых отчёт берёт строки
// (вход, схема и проверка – viz/compose_fill.go), страница пересчитывает ленту с ними (POST /api/flow/compose).
// Открытый экземпляр зовёт модель не больше fillHourly раз в час и по одному: готовый ответ из кеша – без счёта.
package service

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

const fillHourly = 30 // вызовов модели в час на открытом экземпляре

var (
	fillGuard sync.Mutex
	fillCalls []time.Time
	fillOne   sync.Mutex // подбор моделью – по одному: второй ждёт первого (а тот же отчёт возьмёт его из кеша)
)

// fillPrepare – prepare: вход модели по ленте отчёта ref на данных страницы (исполнение – под замком сборки у
// вызывающего) → ctx, system, user | ValueError – заполнять нечего.
func (s *Server) fillPrepare(repo *source.Repo, ref string, records, date, settings,
	opened any) (*viz.FillCtx, string, string) {
	_, name, _ := strings.Cut(ref, ".")
	layer := s.composeLayer(repo, ref, records, date, settings, opened)
	d := orD(viz.Get(layer, "diagram"))
	if !truthy(viz.Get(d, "need")) {
		py.Throw("ValueError", "строки у отчёта на этих данных есть – заполнять нечего")
	}
	if truthy(viz.Get(d, "own")) {
		py.Throw("ValueError", "результат этого отчёта выводит его код, ядро его не формирует – пример ленту не пересчитает")
	}
	sdate := pyDate(date)
	if sdate == "" {
		sdate = s.sessionDate()
	}
	ctx, err := viz.FillContext(repo, name, d, sdate)
	throw(err)
	if !ctx.HasTables() {
		py.Throw("ValueError", "отчёт берёт строки не из регистров, справочников и документов ("+
			strings.Join(ctx.Skipped, ", ")+") – их записи модель не придумывает")
	}
	return ctx, viz.FillSys(), viz.FillPrompt(ctx)
}

// fill – fill: ответ модели (из кеша или от модели) → {"records": данные страницы + придуманные, "task", "notes",
// "rows", "took", "cached", "model"}. openOnly – открытый экземпляр: не больше fillHourly вызовов модели в час.
func (s *Server) fill(repo *source.Repo, ctx *viz.FillCtx, system, user string, records any, openOnly bool) viz.D {
	t0 := time.Now()
	sig := pySig([]any{int64(viz.FillVersion), config.CellModel, config.SuggestEffort, system, user}, false, 16)
	p := filepath.Join(repo.Cache, "_viz", "fill_"+sig+".json")
	fillOne.Lock()
	defer fillOne.Unlock()
	raw := fillLoad(p)
	cached := raw != nil
	if raw == nil {
		if openOnly {
			s.fillCount()
		}
		o, err := s.llm().Call(system, user, viz.FillSchema, config.CellModel, config.SuggestEffort,
			"1Yes Flow report sample")
		throw(err)
		raw = o
	}
	got, err := viz.FillCheck(viz.FromJSON(get(raw, "answer")), ctx)
	throw(err)
	if !truthy(viz.Get(got, "records")) {
		msg := "модель не придумала ни одной подходящей записи"
		if notes := viz.Items(viz.Get(got, "notes")); len(notes) > 0 {
			xs := make([]string, len(notes))
			for i, n := range notes {
				xs[i] = viz.PyStr(n)
			}
			msg += ": " + strings.Join(xs, "; ")
		}
		py.Throw("ValueError", msg)
	}
	if !cached {
		fillSave(repo, p, raw)
	}
	out := fillMerge(ctx, got, records)
	out.Set("took", math.Round(time.Since(t0).Seconds()*10)/10)
	out.Set("cached", cached)
	out.Set("model", get(raw, "model"))
	return out
}

// fillMerge – merge: проверенный ответ модели (viz.FillCheck) и данные страницы → {"records": данные страницы и
// придуманные записи (таблица, которую придумали, – целиком из ответа), "task", "notes", "rows"}.
func fillMerge(ctx *viz.FillCtx, got viz.D, records any) viz.D {
	gr := viz.Get(got, "records").(viz.D)
	recs := vd()
	for _, kv := range pyItems(records) {
		if !gr.Has(kv.K) {
			recs.Set(kv.K, viz.FromJSON(kv.V))
		}
	}
	for _, k := range gr.Keys() {
		v, _ := gr.Get(k)
		recs.Set(k, v)
	}
	notes := append([]any{}, viz.Items(viz.Get(got, "notes"))...)
	for _, x := range ctx.Skipped {
		notes = append(notes, x+" – не заполнены: такие таблицы модель не заполняет")
	}
	return vd("records", recs, "task", mustGet(got, "task"), "notes", notes, "rows", mustGet(got, "rows"))
}

// pyItems – (x or {}).items() у значения JSON запроса: не объект – AttributeError Python.
func pyItems(v any) canon.Obj {
	if o, ok := v.(canon.Obj); ok {
		return o
	}
	if !truthy(v) {
		return canon.Obj{}
	}
	py.Throw("AttributeError", "'"+pyTypeName(v)+"' object has no attribute 'items'")
	return nil
}

// fillCount – _count: открытый экземпляр: ещё один вызов модели – не больше fillHourly за последний час.
func (s *Server) fillCount() {
	now := s.now()
	fillGuard.Lock()
	defer fillGuard.Unlock()
	for len(fillCalls) > 0 && now.Sub(fillCalls[0]) > time.Hour {
		fillCalls = fillCalls[1:]
	}
	if len(fillCalls) >= fillHourly {
		py.Throw("ValueError", "примеры на открытой странице – не больше "+strconv.Itoa(fillHourly)+
			" в час, попробуйте позже")
	}
	fillCalls = append(fillCalls, now)
}

// fillLoad – _load: ответ модели с диска; нет файла или не дописан – nil.
func fillLoad(p string) canon.Obj {
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		throw(err)
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		return nil
	}
	o, _ := v.(canon.Obj)
	return o
}

// fillSave – _save: запись через временный файл (читатель не видит недописанного).
func fillSave(repo *source.Repo, p string, data canon.Obj) {
	throw(repo.WriteCache(p, canon.PyDumps(data, false)))
}
