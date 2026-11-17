// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/sample_suggest.py (подбор данных примера отчёта мастера: сборки, форма владельца набора, кеш;
// вызов модели – llm сервиса)
package forms

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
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
)

// SuggestLLM – вызов модели сервиса (openrouter.call): (system, user, schema, model, effort, title) → {answer, model,
// provider, usage, took}; ошибка – исключение (LlmError).
type SuggestLLM func(system, user string, schema any, model, effort, title string) (canon.Obj, error)

var (
	sgGuard sync.Mutex
	sgLocks = map[string]*sync.Mutex{}
)

func sgLock(key string) *sync.Mutex {
	sgGuard.Lock()
	defer sgGuard.Unlock()
	m := sgLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		sgLocks[key] = m
	}
	return m
}

// sgProper – _proper: тип ссылки («справочникссылка.статьибюджетов») → «Справочник.СтатьиБюджетов» | "".
func sgProper(repo *source.Repo) func(string) string {
	kinds := map[string][2]string{"справочникссылка": {"Catalog", "Справочник"},
		"планвидовхарактеристикссылка": {"ChartOfCharacteristicTypes", "ПланВидовХарактеристик"}}
	return func(t string) string {
		k, name, _ := strings.Cut(t, ".")
		en, ok := kinds[k]
		if !ok {
			return ""
		}
		return en[1] + "." + must(repo.ProperName(en[0], name))
	}
}

// sgSig – _sig: подпись входа (версия, модель, уровень и части).
func sgSig(parts ...any) string {
	all := append([]any{int64(SuggestVersion), config.CellModel, config.SuggestEffort}, parts...)
	h := sha1.Sum(canon.PyDumps(toCanon(newL(all...)), true))
	return hex.EncodeToString(h[:])[:16]
}

// sgLoad – _load: файл кеша коммита → значение | nil (нет или не дописан).
func sgLoad(repo *source.Repo, name string) D {
	b, err := os.ReadFile(filepath.Join(repo.Cache, filepath.FromSlash(name)))
	if err != nil {
		return nil
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		return nil
	}
	d, _ := fromCanon(v).(D)
	return d
}

// sgSave – _save: запись через временный файл.
func sgSave(repo *source.Repo, name string, data any) {
	p := filepath.Join(repo.Cache, filepath.FromSlash(name))
	must0(os.MkdirAll(filepath.Dir(p), 0o755))
	tmp := p + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	must0(os.WriteFile(tmp, canon.PyDumps(toCanon(data), false), 0o644))
	must0(os.Rename(tmp, p))
}

func must0(err error) {
	if err != nil {
		panic(err)
	}
}

// sgLLM – _llm: план модели, прошедший проверку (SuggestCheck), – из кеша или от модели; в кеш – только с записями
// справочников. → (сырой ответ, план). disk false – без кеша на диске (сверх оракула: данные базы клиента).
func sgLLM(repo *source.Repo, system, user string, ctx D, llm SuggestLLM, disk bool) (D, D) {
	name := "_suggest/plan_" + sgSig(system, user) + ".json"
	var raw D
	if disk {
		raw = sgLoad(repo, name)
	}
	if raw == nil {
		got, err := llm(system, user, toCanon(SuggestSchema()), config.CellModel, config.SuggestEffort,
			"1Yes forms sample")
		if err != nil {
			panic(err)
		}
		raw = fromCanon(got).(D)
		plan := SuggestCheck(asD(idx(raw, "answer")), ctx)
		if truthy(idx(plan, "catalogs")) && disk {
			sgSave(repo, name, raw)
		}
		return raw, plan
	}
	return raw, SuggestCheck(asD(idx(raw, "answer")), ctx)
}

func sgResultName(base, form string, answers D) string {
	return "_suggest/result_" + sgSig(base, form, dcopy(answers)) + ".json"
}

// SuggestCached – cached: готовый подбор из кеша без счёта → результат с "cached": true | {"answers": {}, "miss": true}.
func SuggestCached(repoName, base, form string, answers D) D {
	got := sgLoad(CanvasRepo(repoName, false), sgResultName(base, form, answers))
	if got == nil {
		return newD("answers", newD(), "miss", true)
	}
	return with(got, "took", 0, "cached", true)
}

func sgTook(t0 time.Time) float64 { return math.Round(time.Since(t0).Seconds()*10) / 10 }

// SuggestRun – run: подбор данных примера (из кеша коммита, если вход тот же) → {"answers", "task", "log", "took",
// "cached"}.
func SuggestRun(repoName, base, form string, answers D, cache *CanvasCache, llm SuggestLLM) D {
	t0 := time.Now()
	answers = dcopy(answers)
	repo := CanvasRepo(repoName, false)
	name := sgResultName(base, form, answers)
	m := sgLock(name)
	m.Lock()
	var out D
	func() {
		defer m.Unlock()
		if got := sgLoad(repo, name); got != nil {
			out = with(got, "took", sgTook(t0), "cached", true)
			return
		}
		res, ok := sgRun(repo, answers, llm, func(a D) D { return Build(repoName, base, form, a, cache, nil, "") }, true)
		if ok {
			sgSave(repo, name, res)
		}
		out = with(res, "took", sgTook(t0), "cached", false)
	}()
	return out
}

func merged(a, b D) D {
	out := dcopy(a)
	for k, v := range b.All() {
		out.Set(k, v)
	}
	return out
}

// sgRun – _run: подбор с начала → (результат без времени, удачен ли). build – сборка мастера с ответами; disk –
// кеш плана модели на диске.
func sgRun(repo *source.Repo, answers D, llm SuggestLLM, build func(answers D) D, disk bool) (D, bool) {
	log := newL()
	res := build(answers)
	sheet0 := get(res, "sheet")
	q := SuggestTarget(asD(idx(res, "plan")), answers)
	if q == nil {
		return newD("answers", newD(), "task", "", "log", newL("нет набора записей, который строит лист")), false
	}
	s := RecordsOpen(pyStr(idx(idx(q, "editor"), "token")))
	if truthy(get(s, "error")) {
		return newD("answers", newD(), "task", "", "log", newL(idx(s, "error"))), false
	}
	view := asD(idx(s, "view"))
	sid := pyStr(idx(s, "sid"))
	var can D
	if c := RecordsCan(sid); c != nil {
		can, _ = get(c, "can").(D)
	}
	can = SuggestCanTitles(view, can)
	RecordsClose(sid)
	groups := SuggestCatalogGroups(asD(idx(res, "plan")), view, sgProper(repo))
	regs := SuggestRegisterFields(asD(idx(res, "plan")))
	title := "«" + pyStr(idx(idx(res, "object"), "synonym")) + "» – «" + pyStr(or(get(res, "title"), "")) + "»"
	system, user, ctx := SuggestModelInput(title, view, groups, regs, can)
	raw, plan := sgLLM(repo, system, user, ctx, llm, disk)
	cost := 0.0
	if c, ok := numOf(or(get(or(get(raw, "usage"), newD()), "cost"), 0)); ok {
		cost = c.V
	}
	log.Append(fmt.Sprintf("модель: %s, %s с, $%.4f", pyStr(get(raw, "model")), pyStr(get(raw, "took")), cost))
	if !truthy(idx(plan, "catalogs")) {
		// без записей справочников шаги структуры добавлять нечего, а удаления остаются: такая структура гасит лист
		log.Append("в плане модели нет записей справочников")
		return newD("answers", newD(), "task", idx(plan, "task"), "log", log), false
	}
	nw := newD()
	for _, c := range items(idx(plan, "catalogs")) {
		recs := newL()
		for _, x := range items(idx(c, "items")) {
			recs.Append(newD("fields", newD("Наименование", x)))
		}
		nw.Set("records:"+pyStr(idx(groups, pyStr(idx(c, "group")))), recs)
	}
	// справочники – в базу примера, затем структура в форме владельца (палитра видит новые записи)
	res = build(merged(answers, nw))
	if q2 := SuggestTarget(asD(idx(res, "plan")), merged(answers, nw)); truthy(q2) {
		q = q2
	}
	s = RecordsOpen(pyStr(idx(idx(q, "editor"), "token")))
	if !truthy(get(s, "error")) {
		sid := pyStr(idx(s, "sid"))
		got := RecordsPlan(sid, idx(plan, "steps"))
		RecordsClose(sid)
		for _, ab := range items(get(got, "log")) {
			if b := at(ab, 1); !pyEq(b, "ok") {
				log.Append(pyStr(b) + ": " + pyStr(at(ab, 0)))
			}
		}
		if truthy(get(got, "records")) {
			nw.Set(pyStr(idx(q, "key")), idx(got, "records"))
		}
	} else {
		log.Append(idx(s, "error"))
	}
	// суммы – в записи регистров, которые 1С прочитала при формировании с новой структурой
	sums := newD()
	if truthy(idx(plan, "amounts")) && nw.Has(pyStr(idx(q, "key"))) {
		res = build(merged(answers, nw))
		sums = SuggestAmountAnswers(asD(idx(res, "plan")), idx(plan, "amounts"))
		for k, v := range sums.All() {
			nw.Set(k, v)
		}
	}
	ok := truthy(idx(plan, "catalogs")) && nw.Has(pyStr(idx(q, "key"))) && (sums.Len() > 0 || !truthy(idx(plan, "amounts")))
	if ok && pyEq(sheet0, "built") {
		// страховка: подбор не должен гасить лист – с исходными ответами он построен, а с подобранными нет
		fin := build(merged(answers, nw))
		if !pyEq(get(fin, "sheet"), "built") {
			why := "лист не построен"
			for _, x := range items(get(fin, "report")) {
				if xs, isS := x.(string); isS && strings.HasPrefix(xs, "лист ") {
					why = xs
					break
				}
			}
			log.Append("с подобранными данными лист не строится (без них строится) – подбор не даём: " + why)
			return newD("answers", newD(), "task", idx(plan, "task"), "log", log), false
		}
	}
	return newD("answers", nw, "task", idx(plan, "task"), "log", log), ok
}
