// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// engine check – проверка правки на исполнителе для режима разработки sdd-агента (только Go).
//
//	engine check serve [--addr 127.0.0.1:8793]
//
// POST /check – черновик модулей (files: путь от корня репо → текст) поверх конфигурации repository_id и сценарий
// документа: исполнение до и после правки и отчёт, как engine flows --patch --impact; без files – сводка сценария на
// конфигурации, как engine flows без --patch. commit – коммит, поверх которого черновик (по умолчанию – коммит графа).
// Токен – ENGINE_CHECK_TOKEN (Authorization: Bearer), без него сервис не стартует. Проверок за раз –
// ENGINE_CHECK_PARALLEL (1): прогон держит память и ядра; очередь – до 5 мин, дальше 503. Кеши процесса (модули,
// контексты, метаданные регистров, поиск) растут с каждой конфигурацией и черновиком: после проверки, если живая куча
// больше ENGINE_CHECK_TRIM_MB (1536), они сбрасываются (26.10 без сброса сервис под тремя агентами дважды за час упал
// по MemoryMax). assume – значения, которых исполнитель не знает (остаток из запроса, константа, результат вызова):
// модуль (путь от корня выгрузки) и выражение, как в коде, → значение; ядро подставляет их там, где код не вычислил
// значение сам (spec["assume"], как у переборов карты), – так сценарий правила становится определённым.
//
// POST /mcp – клиентский MCP исполнителя по токенам graph-builder (check_mcp.go), если задан ENGINE_MCP_VALIDATE_URL.
// Прогоны /check и MCP идут разом (сценарии MCP – своим слотом), поэтому кеши сбрасываются, только когда прогонов нет.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/par"
	"github.com/1yes-pro/engine/internal/py"
)

const (
	checkUsage    = "engine check serve [--addr 127.0.0.1:8793]\nengine check code <конфигурация> <файл кода 1С> [--client]\nengine check steps <конфигурация> <файл.feature>"
	checkMaxBody  = 16 << 20 // байт запроса: модули целиком
	checkMaxFiles = 200
	checkWait     = 5 * time.Minute
)

// checkRequest – тело POST /check: сценарий – поля engine flows, черновик – files.
type checkRequest struct {
	RepositoryID string            `json:"repository_id"`
	Commit       string            `json:"commit"`
	Base         string            `json:"base"`
	Form         *string           `json:"form"`
	Existing     bool              `json:"existing"`
	Data         json.RawMessage   `json:"data"`
	Change       [][2]string       `json:"change"`
	Press        []string          `json:"press"` // команды формы, которые пользователь нажимает после изменений полей
	Write        bool              `json:"write"`
	Post         bool              `json:"post"`
	SessionDate  *string           `json:"session_date"`
	FO           json.RawMessage   `json:"fo"`
	Files        map[string]string `json:"files"`
	Label        string            `json:"label"`
	Impact       *bool             `json:"impact"`
	Full         bool              `json:"full"`
	Flips        int               `json:"flips"`
	Budget       int               `json:"budget"`
	Assume       []checkAssume     `json:"assume"`
	Revert       bool              `json:"revert"` // files – откат правки, уже вошедшей в код графа: «до» – они, «после» – граф
	Before       map[string]string `json:"before"` // «до» – тоже поверх кода графа: модули правки в версии до неё
	// Items – (base.Ext) имена элементов форм, которые меняет правка ветки (её Form.form не применяется): обращение к
	// ним – не «Поле объекта не обнаружено»
	Items []string `json:"items"`
	// FormWords – (base.Ext) слова XML форм, которые меняет правка ветки (события, действия команд): процедура формы,
	// которую назначает форма ветки, – не «Новая процедура без вызова»
	FormWords []string `json:"form_words"`
	// Stale – (base.Ext) объекты («Catalog.Имя»), чьи метаданные правка ветки меняет (её .mdo не применяется): «нет в
	// метаданных» по ним – не «Поле объекта не обнаружено» (flows.CheckOpts.Stale)
	Stale []string `json:"stale"`
	// Gone – (base.Ext) имена, которые правка ветки убрала из метаданных этих объектов («Catalog.Имя» → имена): модули
	// правки и вне её, которые их читают, – «Поле (Значение) не найдено» (draftQueriesGone)
	Gone map[string][]string `json:"gone"`
	// Heavy – (base.Ext) порог тяжёлого отчёта: контекстов прогонов вне формы больше – отчёт не собирается, ответ –
	// {"heavy": {"contexts", "after"}}, и вызывающий шлёт тот же запрос исполнителю с большим числом ядер
	Heavy int `json:"heavy"`
	// Profile – (base.Ext) профиль базы клиента, прочитанный шлюзом к базе: опции базы – поверх значений продукта,
	// константы и параметры сеанса базы – во всех прогонах отчёта (source.Repo.WithBase)
	Profile *checkProfile `json:"profile"`
	// Shard – (base.Ext) запрос помощнику раздачи тяжёлого отчёта (check_shard.go): прогнать долю сценариев волны
	Shard *checkShard `json:"shard"`
	// Offload – (base.Ext) весь запрос сборщика, у которого машина занята (check_offload.go): значения опций и профиль
	// продукта – его графа
	Offload *checkOffload `json:"offload"`
	cfg     bool          // прогон из ручек /cfg/*: конфигурация – клон репо, не граф; из JSON не выставляется
	inputs  *baseInputs   // (base.Ext) с профилем: входы прогонов, которых база ещё не сказала (ответ base_inputs)
	busy    bool          // (base.Ext) машина была занята: волны тяжёлого отчёта – помощникам (check_offload.go)
}

// checkProfile – профиль базы клиента в запросе: функциональные опции, константы и параметры сеанса {имя: значение} (как
// их отдаёт обработка «Подключение 1Yes»), когда прочитаны (ISO) и из какой базы.
type checkProfile struct {
	FO                  json.RawMessage `json:"fo"`
	Const               json.RawMessage `json:"const,omitempty"`
	Session             json.RawMessage `json:"session,omitempty"`
	At                  string          `json:"at"`
	Infobase            string          `json:"infobase"`
	fo, consts, session canon.Obj       // разобранные (checkSpec)
}

// parse – опции, константы и параметры сеанса профиля в разобранные поля; "" – разобрано, иначе отказ.
func (p *checkProfile) parse() string {
	v, err := canon.Parse(p.FO)
	o, ok := v.(canon.Obj)
	if err != nil || !ok {
		return "profile.fo: ожидается объект JSON {опция: значение}"
	}
	p.fo = o
	for _, x := range []struct {
		raw  json.RawMessage
		to   *canon.Obj
		name string
	}{{p.Const, &p.consts, "profile.const"}, {p.Session, &p.session, "profile.session"}} {
		if len(x.raw) == 0 || string(x.raw) == "null" {
			continue
		}
		v, err := canon.Parse(x.raw)
		o, ok := v.(canon.Obj)
		if err != nil || !ok {
			return x.name + ": ожидается объект JSON {имя: значение}"
		}
		*x.to = o
	}
	return ""
}

// checkHeavy – отчёт тяжелее порога запроса (checkRequest.Heavy): контекстов и секунд от начала отчёта до их подсчёта.
type checkHeavy struct {
	contexts int
	after    float64
}

func (h checkHeavy) Error() string {
	return "тяжёлый отчёт: контекстов " + strconv.Itoa(h.contexts)
}

// checkSites – (base.Ext) число контекстов прогонов вне формы (flows.CheckOpts.ExtSites): в журнал; больше порога heavy
// (0 – без порога) – отчёт тяжёлый, секунды – от начала отчёта start.
func checkSites(heavy int, start time.Time) func(int) error {
	return func(n int) error {
		at := time.Since(start).Seconds()
		log.Printf("check: контекстов %d через %.1f с", n, at)
		if heavy > 0 && n > heavy {
			return checkHeavy{n, at}
		}
		return nil
	}
}

// checkAssume – допущение сценария: модуль – путь от корня выгрузки (модуль расширения – тот же модуль объекта),
// values – {выражение как в коде: значение как в данных сценария}.
type checkAssume struct {
	Module string          `json:"module"`
	Values json.RawMessage `json:"values"`
}

type checkServer struct {
	token    string
	parallel chan struct{} // проверок за раз
	procs    int           // горутин карты переворотов
	trimAt   uint64        // живая куча после проверки, выше которой кеши процесса сбрасываются
	mcp      *mcpServer    // клиентский MCP; nil – ручки нет
	cfg      *cfgRepos     // конфигурации из GitLab 1Yes (check_cfg.go); nil – ручек нет
	snap     *snapshotAPI  // снимки конфигураций по ссылкам вызывающего (engine sls, snapshot_api.go); nil – нет
	sls      *slsPacks     // engine sls (sls.go): конфигурации – пакеты рядом, не граф; nil – check serve
	shard    *shardConf    // помощники раздачи тяжёлого отчёта (check_shard.go); nil – всё здесь
	off      *offloadConf  // запросы в engine sls, когда машина занята (check_offload.go); nil – всё здесь
	running  sync.RWMutex  // прогоны держат чтение, сброс кешей – запись: кеши не сбрасываются под чужим прогоном
}

func checkMain(argv []string) int {
	addr := "127.0.0.1:8793"
	switch {
	case len(argv) == 1 && argv[0] == "serve":
	case len(argv) == 3 && argv[0] == "serve" && argv[1] == "--addr":
		addr = argv[2]
	case argv[0] == "code" && (len(argv) == 3 || len(argv) == 4 && argv[3] == "--client"): // код вне модулей (автотест) против метаданных – check_code.go
		return checkCodeCLI(argv[1], argv[2], len(argv) == 4)
	case argv[0] == "steps" && len(argv) == 3: // шаги автотеста против форм – check_steps.go
		return checkStepsCLI(argv[1], argv[2])
	default:
		return flowsFail(2, checkUsage)
	}
	token := os.Getenv("ENGINE_CHECK_TOKEN")
	if token == "" {
		return flowsFail(1, "нет ENGINE_CHECK_TOKEN")
	}
	base.Ext = true // сервис – продукт: с поведением сверх оракула (base/ext.go)
	par.GC()
	s := &checkServer{token: token, parallel: make(chan struct{}, max(envInt("ENGINE_CHECK_PARALLEL", 1), 1)),
		procs: flowsProcs(), trimAt: uint64(max(envInt("ENGINE_CHECK_TRIM_MB", 1536), 1)) << 20}
	mcp, err := newMCP()
	if err != nil {
		return flowsFail(1, "клиентский MCP: "+err.Error())
	}
	s.mcp = mcp
	if s.cfg, err = newCfg(mcp); err != nil {
		return flowsFail(1, "конфигурации из GitLab 1Yes: "+err.Error())
	}
	if s.shard = newShardConf(); s.shard != nil {
		log.Printf("engine check: раздача отчётов, где контекстов больше %d, – %d долями: %v", s.shard.min, s.shard.of,
			s.shard.urls)
	}
	if s.off = newOffloadConf(s.shard); s.off != nil {
		log.Printf("engine check: машина занята (проверка, сценарий или свободных ядер меньше %.1f) – запросы "+
			"конфигураций с пакетом (%s, сейчас %v) в engine sls %s, волны тяжёлых – помощникам", s.off.free,
			s.off.packs.path, slices.Sorted(maps.Keys(s.off.packs.get())), s.off.url)
	}
	log.Printf("engine check: %s, проверок за раз %d", addr, cap(s.parallel))
	if mcp != nil {
		log.Printf("engine check: клиентский MCP /mcp, конфигурации %v, отчёты %s", mcp.repos, mcp.dir)
	}
	srv := &http.Server{Addr: addr, Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		return flowsFail(1, err.Error())
	}
	return 0
}

func (s *checkServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /check", s.check)
	mux.HandleFunc("POST /code", s.code)
	mux.HandleFunc("POST /steps", s.steps)
	if s.mcp != nil {
		mux.HandleFunc("POST /mcp", s.mcpHTTP)
		if s.mcp.admin != "" {
			mux.HandleFunc("GET /mcp/admin", s.mcpAdmin)
			mux.HandleFunc("PUT /mcp/admin/limits", s.mcpAdminLimits)
		}
	}
	if s.cfg != nil {
		mux.HandleFunc("POST /cfg/check", s.cfgCheck)
		mux.HandleFunc("POST /cfg/scenario", s.cfgScenario)
		mux.HandleFunc("POST /cfg/report", s.cfgReport)
		mux.HandleFunc("POST /cfg/form", s.cfgForm)
		mux.HandleFunc("POST /cfg/explain", s.cfgExplain)
		mux.HandleFunc("GET /cfg/report", s.cfgReportGet)
		mux.HandleFunc("POST /cfg/warm", s.cfgWarm)
		mux.HandleFunc("DELETE /cfg/repo", s.cfgForget)
	}
	return mux
}

func checkReply(w http.ResponseWriter, code int, v canon.Obj) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(canon.PyDumps(v, false))
}

func (s *checkServer) check(w http.ResponseWriter, r *http.Request) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		checkReply(w, http.StatusUnauthorized, canon.O("error", "нужен токен"))
		return
	}
	s.checkBody(w, r, nil)
}

// checkBody – POST /check после проверки доступа; prep – (engine sls) своё до прогона: false – ответ уже дан.
func (s *checkServer) checkBody(w http.ResponseWriter, r *http.Request, prep func(*checkRequest) bool) {
	var q checkRequest
	var body io.Reader = http.MaxBytesReader(w, r.Body, checkMaxBody)
	if r.Header.Get("Content-Encoding") == "gzip" { // помощник раздачи (check_shard.go): тело сжато
		z, err := gzip.NewReader(body)
		if err != nil {
			checkReply(w, http.StatusBadRequest, canon.O("error", "запрос не разобран: "+err.Error()))
			return
		}
		body = io.LimitReader(z, checkMaxBody*4)
	}
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		checkReply(w, http.StatusBadRequest, canon.O("error", "запрос не разобран: "+err.Error()))
		return
	}
	spec, msg := checkSpec(&q)
	if msg != "" {
		checkReply(w, http.StatusBadRequest, canon.O("error", msg))
		return
	}
	if prep != nil && !prep(&q) {
		return
	}
	// (base.Ext) машина занята – запрос в engine sls; тяжёлый – здесь в очереди, волны – помощникам (check_offload.go)
	if o := s.offload(&q); o != nil && !o.here {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(o.raw)
		return
	}
	select {
	case s.parallel <- struct{}{}:
	case <-r.Context().Done():
		return
	case <-time.After(checkWait):
		checkReply(w, http.StatusServiceUnavailable, canon.O("error", "исполнитель занят другими проверками, повтори позже"))
		return
	}
	defer func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush() // ответ – агенту сразу, сброс кешей – после
		}
		s.trim()
		<-s.parallel
	}()
	t0 := time.Now()
	text, d, what, err := s.run(&q, spec)
	took := time.Since(t0).Seconds()
	errText := ""
	if err != nil {
		errText = err.Error()
		if t, ok := flows.PyExcText(err); ok {
			errText = t
		}
	}
	var done *checkShardDone
	if errors.As(err, &done) {
		log.Printf("check %s %s: доля %d/%d волны %d – %d сценариев, %.1f с", q.RepositoryID, q.Base, q.Shard.Part,
			q.Shard.Of, q.Shard.Wave, len(done.got), took)
		shardReply(w, r, done, q.inputs, took)
		return
	}
	log.Printf("check %s %s файлов=%d %.1f с ошибка=%q", q.RepositoryID, q.Base, len(q.Files), took, errText)
	var heavy checkHeavy
	if errors.As(err, &heavy) {
		checkReply(w, http.StatusOK, canon.O("heavy", canon.O("contexts", heavy.contexts, "after", heavy.after),
			"took", took))
		return
	}
	if err != nil {
		checkReply(w, http.StatusUnprocessableEntity, canon.O("error", errText, "took", took))
		return
	}
	out := canon.O("what", what, "markdown", text, "result", d, "took", took)
	if q.inputs != nil {
		if b := q.inputs.reply(); b != nil {
			out = append(out, canon.KV{K: "base_inputs", V: b})
		}
	}
	if q.Offload != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") { // engine sls: ответ – до 3,5 МБ
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		z := gzip.NewWriter(w)
		_, _ = z.Write(canon.PyDumps(out, false))
		_ = z.Close()
		return
	}
	checkReply(w, http.StatusOK, out)
}

// withHooks – раздел о перехватах черновика, которые не применятся (draftHooks), – перед первым разделом отчёта.
func withHooks(text string, hooks []string) string {
	if len(hooks) == 0 {
		return text
	}
	section := "## Перехваты черновика не применяются – " + strconv.Itoa(len(hooks)) + "\n" +
		"Перехват расширения исполняется (и принимается платформой), только если аннотация – &Перед, &После, &Вместо " +
		"или &ИзменениеИКонтроль, а объект – в составе расширения. " +
		"До кода этих процедур прогон не дойдёт – исправь черновик.\n- " + strings.Join(hooks, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}

// open – конфигурация прогона: репо конфигурации (check_cfg.go, только из его ручек) – на коммите commit, иначе по графу.
func (s *checkServer) open(id, commit string, cfg bool) (*source.Repo, error) {
	if s.sls != nil {
		return s.sls.open(id, commit)
	}
	if cfg {
		if s.cfg == nil || !cfgID(id) {
			return nil, errors.New("репо конфигураций не включены")
		}
		return s.cfg.open(id, commit)
	}
	return source.New(id, false)
}

// trim – сброс кешей процесса, если после проверки живая куча больше trimAt и других прогонов нет; следующая проверка
// разберёт модули заново.
func (s *checkServer) trim() {
	if !s.running.TryLock() {
		return
	}
	defer s.running.Unlock()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.HeapAlloc <= s.trimAt {
		return
	}
	was := m.HeapAlloc
	bsl.DropCaches()
	base.DropCaches()
	flows.DropCaches()
	rt.DropCompileCaches()
	if s.sls != nil {
		s.sls.drop()
	}
	debug.FreeOSMemory()
	runtime.ReadMemStats(&m)
	log.Printf("кеши процесса сброшены: куча %d → %d МБ", was>>20, m.HeapAlloc>>20)
}

// checkSpec – сценарий engine flows из запроса (как flowsMain) и проверка черновика; msg – что не так.
func checkSpec(q *checkRequest) (flows.Spec, string) {
	if q.RepositoryID == "" || q.Base == "" {
		return nil, "нужны repository_id и base (Документ.Имя)"
	}
	if _, _, _, err := source.ParseObject(q.Base); err != nil {
		return nil, err.Error()
	}
	if strings.Contains(q.Commit, "..") {
		return nil, "commit – один коммит, а не A..B"
	}
	if q.Shard != nil {
		if msg := shardSpec(q); msg != "" {
			return nil, msg
		}
	}
	if q.Offload != nil {
		var msg string
		if q.Offload.fo, q.Offload.prof, msg = graphAnswers(q.Offload.Graph, "offload.graph"); msg != "" {
			return nil, msg
		}
	}
	if len(q.Files) > checkMaxFiles || len(q.Before) > checkMaxFiles {
		return nil, "файлов черновика больше " + strconv.Itoa(checkMaxFiles)
	}
	for _, fs := range []map[string]string{q.Files, q.Before} {
		for p := range fs {
			if !checkPath(p) {
				return nil, "путь файла черновика – от корня репо, без «..»: " + py.ReprStr(p)
			}
		}
	}
	if len(q.Before) > 0 && (len(q.Files) == 0 || q.Revert) {
		return nil, "before – вместе с files и без revert"
	}
	data, fo := canon.Obj{}, canon.Obj{}
	for _, x := range []struct {
		raw  json.RawMessage
		to   *canon.Obj
		name string
	}{{q.Data, &data, "data"}, {q.FO, &fo, "fo"}} {
		if len(x.raw) == 0 || string(x.raw) == "null" {
			continue
		}
		v, err := canon.Parse(x.raw)
		o, ok := v.(canon.Obj)
		if err != nil || !ok {
			return nil, x.name + ": ожидается объект JSON"
		}
		*x.to = o
	}
	for _, kv := range fo {
		if _, ok := kv.V.(bool); !ok {
			return nil, "fo: значения – true или false"
		}
	}
	if q.Profile != nil {
		if msg := q.Profile.parse(); msg != "" {
			return nil, msg
		}
	}
	change := []any{}
	for _, kv := range q.Change {
		change = append(change, []any{kv[0], kv[1]})
	}
	var form, session any
	if q.Form != nil {
		form = *q.Form
	}
	if q.SessionDate != nil {
		session = *q.SessionDate
	}
	spec := canon.O("base", q.Base, "form", form, "existing", q.Existing, "data", data, "change", change,
		"write", q.Write || q.Post, "post", q.Post, "session_date", session, "fo", fo, "flow", false)
	if len(q.Press) > 0 { // без нажатий ключа нет: SpecKey и кеши прогонов – прежние
		press := []any{}
		for _, c := range q.Press {
			press = append(press, c)
		}
		spec = append(spec, canon.KV{K: "press", V: press})
	}
	if base.Ext && len(q.Items) > 0 { // без элементов ключа нет: SpecKey и кеши прогонов – прежние
		items := []any{}
		for _, n := range q.Items {
			items = append(items, n)
		}
		spec = append(spec, canon.KV{K: "items", V: items})
	}
	if len(q.Assume) > 0 {
		assume, msg := checkAssumes(q.Assume)
		if msg != "" {
			return nil, msg
		}
		spec = append(spec, canon.KV{K: "assume", V: assume})
	}
	return spec, ""
}

// checkAssumes – допущения запроса → spec["assume"]: [{"module": [вид, тип, имя], "values": {bsl.ExprKey: значение}}].
func checkAssumes(xs []checkAssume) ([]any, string) {
	var out []any
	for _, a := range xs {
		mod, ok := assumeModule(a.Module)
		if !ok {
			return nil, "assume: module – путь модуля от корня выгрузки: .../Documents/Имя/Ext/ObjectModule.bsl " +
				"(ManagerModule.bsl, RecordSetModule.bsl), .../CommonModules/Имя/Ext/Module.bsl, модуль формы сценария – " +
				".../Forms/Форма/Ext/Form/Module.bsl; не " + py.ReprStr(a.Module)
		}
		v, err := canon.Parse(a.Values)
		vals, isObj := v.(canon.Obj)
		if err != nil || !isObj || len(vals) == 0 {
			return nil, "assume: values – объект {выражение как в коде: значение}"
		}
		keyed := canon.Obj{}
		for _, kv := range vals {
			x, err := bsl.Expression(kv.K)
			if err != nil {
				return nil, "assume: выражение " + py.ReprStr(kv.K) + " не разобрано: " + err.Error()
			}
			// ядро подставляет значение только переменной, свойству и вызову (rt.assumedValue): сравнение или индекс
			// иначе молча не сработают, а в отчёте будут стоять как принятые (26.10: «СтранаРегистрации = ...»)
			switch x.(type) {
			case *bsl.N, *bsl.M, *bsl.F:
			default:
				return nil, "assume: " + py.ReprStr(kv.K) + " – не переменная, свойство или вызов: значение подставляется " +
					"только им; условие задают значения его частей"
			}
			keyed = append(keyed, canon.KV{K: bsl.ExprKey(x), V: kv.V})
		}
		out = append(out, canon.O("module", mod, "values", keyed))
	}
	return out, ""
}

// assumeModule – путь модуля → ключ модуля ядра (вид, тип, имя): модуль объекта, менеджера, набора записей, общий
// модуль; модуль формы – форма сценария (у ядра она одна – «модуль формы»).
func assumeModule(p string) ([]any, bool) {
	parts := strings.Split(p, "/")
	n := len(parts)
	switch {
	case n >= 6 && parts[n-1] == "Module.bsl" && parts[n-2] == "Form" && parts[n-3] == "Ext" && parts[n-5] == "Forms":
		return []any{"form", "", "модуль формы"}, true
	case n >= 4 && parts[n-1] == "Module.bsl" && parts[n-2] == "Ext" && parts[n-4] == "CommonModules":
		return []any{"common", "", parts[n-3]}, true
	case n >= 4 && parts[n-2] == "Ext":
		kind := map[string]string{"ObjectModule.bsl": "object", "ManagerModule.bsl": "manager",
			"RecordSetModule.bsl": "recordset"}[parts[n-1]]
		for t, dir := range source.TypeDirs.All() {
			if dir == parts[n-4] && kind != "" {
				return []any{kind, t, parts[n-3]}, true
			}
		}
	}
	return nil, false
}

// withAssume – раздел о допущениях сценария – перед первым разделом отчёта: итог проверки верен только при них; draft –
// проверка черновика (допущения – до и после правки); seen – что стало с каждым в прогонах (nil – не собирали).
func withAssume(text string, xs []checkAssume, draft bool, seen *rt.AssumeSeen) string {
	if len(xs) == 0 {
		return text
	}
	var lines []string
	for _, a := range xs {
		v, _ := canon.Parse(a.Values)
		vals, _ := v.(canon.Obj)
		for _, kv := range vals {
			lines = append(lines, a.Module+" · "+kv.K+" = "+string(canon.Encode(kv.V))+assumeState(seen, a.Module, kv.K))
		}
	}
	both := ""
	if draft {
		both = " (до и после правки одинаково)"
	}
	used := ""
	if seen != nil {
		used = " Не подставленное на итог не влияло: прогон шёл со значением, которое вычислил код."
	}
	section := "## Допущения сценария – " + strconv.Itoa(len(lines)) + "\n" +
		"Значения, которых исполнитель не знает, задал сценарий" + both + "; ядро берёт их только там, где код не " +
		"вычислил значение сам. Итог верен при этих данных." + used + "\n- " + strings.Join(lines, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}

// profileFrom – откуда опции базы клиента: база, дата чтения, сколько опций.
func profileFrom(p *checkProfile) string {
	s := "из базы клиента"
	if p.Infobase != "" {
		s += " «" + p.Infobase + "»"
	}
	if p.At != "" {
		s += " от " + py.Slice(p.At, 0, 10)
	}
	return s + " (" + strconv.Itoa(len(p.fo)) + ")"
}

// withProfile – строка отчёта по черновику о профиле базы клиента, перед первым разделом. Опции и константы у базы
// общие, параметры сеанса – сеанса того, кто подключил базу (его права и настройки): это строка и говорит.
func withProfile(text string, p *checkProfile) string {
	if !base.Ext || p == nil {
		return text
	}
	line := "Функциональные опции " + profileFrom(p) + ": в прогонах – «снимок базы», остальные – значения продукта."
	if len(p.consts) > 0 || len(p.session) > 0 {
		line += " Константы (" + strconv.Itoa(len(p.consts)) + ") и параметры сеанса (" + strconv.Itoa(len(p.session)) +
			") из базы: булевы, числа, строки, перечисления и ссылки – в прогонах, основание «снимок»."
	}
	if len(p.session) > 0 { // опции и константы – общие у базы, параметры сеанса – того, кто открыл подключение
		line += " Параметры сеанса – из сеанса пользователя, который подключил базу: у пользователя с другими правами и " +
			"настройками прогон может пойти иначе."
	}
	line += "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + line + text[i+1:]
	}
	return text + "\n\n" + line
}

// assumeState – что стало с допущением expr модуля module в прогонах проверки: ядро подставляет его молча и только там,
// где код не вычислил значение сам (rt/ext_assume_seen.go); "" – не собирали.
func assumeState(seen *rt.AssumeSeen, module, expr string) string {
	if seen == nil {
		return ""
	}
	mod, ok := assumeModule(module)
	x, err := bsl.Expression(expr)
	if !ok || err != nil {
		return ""
	}
	at := rt.AssumeAt{Mod: rt.ModKey{mod[0].(string), mod[1].(string), py.Lower(mod[2].(string))}, Key: bsl.ExprKey(x)}
	used, known, met := seen.State(at)
	switch {
	case used:
		return " – подставлено"
	case met:
		return " – не подставлено: код вычислил значение сам – " + known
	}
	return " – не подставлено: в исполненном коде модуля выражение не встретилось (другой модуль, выражение записано " +
		"иначе или код не исполнялся)"
}

// checkPath – путь файла черновика: относительный, без пустых частей, «.» и «..».
func checkPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

// checkStyle – концы строк и BOM черновика – как у файла конфигурации: агент пишет LF без BOM, выгрузка 1С – CRLF с
// BOM, и без подгонки каждая процедура модуля вышла бы изменённой. Смешанные концы (часть строк правки – CRLF в модуле
// EDT с LF) – тоже к стилю файла: иначе «до» подгонялось, а «после» нет, и изменёнными выходили все процедуры модуля.
func checkStyle(orig, text []byte) []byte {
	bom := []byte("\ufeff")
	if bytes.HasPrefix(orig, bom) && !bytes.HasPrefix(text, bom) {
		text = append(bom, text...)
	}
	crlf, lf := []byte("\r\n"), []byte("\n")
	switch n := bytes.Count(text, crlf); {
	case bytes.Contains(orig, crlf) && n != bytes.Count(text, lf):
		text = bytes.ReplaceAll(bytes.ReplaceAll(text, crlf, lf), lf, crlf)
	case !bytes.Contains(orig, crlf) && n > 0:
		text = bytes.ReplaceAll(text, crlf, lf)
	}
	return text
}

// checkExtPrep – строки #Вставка, #КонецВставки и блоки #Удаление ... #КонецУдаления модуля расширения черновика –
// пустыми (номера строк те же), как их снимает платформа, в том числе внутри многострочного литерала (вставка в текст
// запроса у &ИзменениеИКонтроль). Разбор ядра, как и Python, обрывает литерал на строке «#» – модуль не разбирался, и
// ни один его перехват не исполнялся (conform/PYBUGS.md); вне литерала ядро вырезает #Удаление так же.
func checkExtPrep(text string) string {
	lines := strings.SplitAfter(text, "\n")
	deleting := 0
	for i, l := range lines {
		body := strings.TrimRight(l, "\r\n")
		d, ok := strings.CutPrefix(py.Strip(strings.TrimPrefix(body, "\ufeff")), "#")
		w := ""
		if f := strings.FieldsFunc(py.Lower(d), func(r rune) bool { return !py.IsWord(r) }); ok && len(f) > 0 {
			w = f[0]
		}
		switch {
		case w == "вставка" || w == "insert" || w == "конецвставки" || w == "endinsert":
		case w == "удаление" || w == "delete":
			deleting++
		case w == "конецудаления" || w == "enddelete":
			deleting = max(0, deleting-1)
		case deleting == 0:
			continue
		}
		lines[i] = l[len(body):]
		if i == 0 && strings.HasPrefix(body, "\ufeff") {
			lines[i] = "\ufeff" + lines[i]
		}
	}
	return strings.Join(lines, "")
}

// run – с черновиком: flows.Sides + flows.Check (engine flows --patch); без – сводка сценария (engine flows).
func (s *checkServer) run(q *checkRequest, spec flows.Spec) (string, any, string, error) {
	start := time.Now()
	s.running.RLock()
	defer s.running.RUnlock()
	repo, err := s.open(q.RepositoryID, q.Commit, q.cfg)
	if err != nil {
		return "", nil, "", err
	}
	graph := repo // до профиля базы: значения опций и профиль продукта – помощникам раздачи (check_shard.go)
	if base.Ext && (q.Shard != nil || q.Offload != nil) {
		if q.Commit != repo.Sha {
			return "", nil, "", fmt.Errorf("помощник раздачи: коммит %.12s, а у сборщика %.12s", repo.Sha, q.Commit)
		}
		if q.Shard != nil {
			repo = repo.WithAnswers(q.Shard.fo, q.Shard.prof)
		} else {
			repo = repo.WithAnswers(q.Offload.fo, q.Offload.prof)
		}
	}
	if base.Ext && q.Profile != nil {
		if repo, err = repo.WithBase(q.Profile.fo, q.Profile.consts, q.Profile.session,
			"функциональные опции "+profileFrom(q.Profile)); err != nil {
			return "", nil, "", err
		}
		data, _ := spec.Get("data")
		dataObj, _ := data.(canon.Obj)
		q.inputs = newBaseInputs(q.Profile, dataObj)
	}
	var post func(*flows.Run)
	if q.inputs != nil {
		post = q.inputs.Post
	}
	var seen *rt.AssumeSeen // подставлено ли допущение – в раздел допущений (withAssume)
	if len(q.Assume) > 0 {
		seen = flows.NewAssumeSeen(spec)
	}
	commit := q.Commit
	if commit != "" && strings.HasPrefix(repo.Sha, commit) {
		commit = "" // коммит графа – без запроса разницы
	}
	if len(q.Files) == 0 {
		if commit != "" {
			if repo, _, err = flows.AtCommit(repo, commit, nil); err != nil {
				return "", nil, "", err
			}
		}
		runner := flows.NewRunner(repo)
		runner.AssumeSeen = seen
		runner.Post = post
		if s.sls != nil && commit == "" { // коммит пакета: итоги проверки компиляции из прошлых процессов
			runner.CompileDisk = s.sls.disk(q.RepositoryID, repo.Sha)
		}
		run, err := runner.Run(spec)
		if err != nil {
			return "", nil, "", err
		}
		b, err := flows.NewBrief(run, nil)
		if err != nil {
			return "", nil, "", err
		}
		if err := b.Cross(); err != nil {
			return "", nil, "", err
		}
		budget := q.Budget
		if budget <= 0 {
			budget = flows.Budget
		}
		at := commit
		if at == "" {
			at = repo.Sha
		}
		return withAssume(b.Markdown(budget), q.Assume, false, seen), b.Machine(), "сценарий " + q.Base + " поверх " +
			py.Slice(at, 0, 12), nil
	}
	overlay := func(fs map[string]string) (*py.Dict[string, []byte], map[string]string, error) {
		return draftOverlay(repo, fs)
	}
	files, drafts, err := overlay(q.Files)
	if err != nil {
		return "", nil, "", err
	}
	label := q.Label
	if label == "" {
		label = "sdd"
	}
	before, after, moved, what, err := flows.Sides(repo, commit, files, "черновик "+label)
	if err != nil {
		return "", nil, "", err
	}
	if q.Revert {
		before, after = after, before
		what = "что поменяла правка " + label + " (файлов " + strconv.Itoa(len(q.Files)) + ", уже в коде графа " +
			py.Slice(repo.Sha, 0, 12) + ")"
	}
	if len(q.Before) > 0 {
		bfiles, _, err := overlay(q.Before)
		if err != nil {
			return "", nil, "", err
		}
		_, b, bmoved, _, err := flows.Sides(repo, commit, bfiles, "до "+label)
		if err != nil {
			return "", nil, "", err
		}
		seen := map[any]bool{}
		for _, m := range moved {
			p, _ := m.Get("new_path")
			seen[p] = true
		}
		for _, m := range bmoved { // модуль, которого правка не оставила, – тоже её файл
			if p, _ := m.Get("new_path"); !seen[p] {
				moved = append(moved, m)
			}
		}
		before = b
		what = "что поменяла правка " + label + " (файлов " + strconv.Itoa(len(q.Files)) + ": модули правки целиком – " +
			"до и после неё, поверх кода графа " + py.Slice(repo.Sha, 0, 12) + ")"
	}
	var unread []string
	var skip map[string]bool
	if !q.Revert && len(q.Before) == 0 { // файлы, которые 1С не прочитает, – не правка: только в своём разделе
		if unread, skip, err = draftUnread(before, after, drafts); err != nil {
			return "", nil, "", err
		}
		moved = slices.DeleteFunc(moved, func(m canon.Obj) bool {
			p, _ := m.Get("new_path")
			s, _ := p.(string)
			return skip[s]
		})
	}
	impact := q.Impact == nil || *q.Impact
	t1 := time.Now()
	text, d, err := flows.Check(before, after, moved, spec, q.Base+": "+what,
		flows.CheckOpts{Limit: q.Flips, Impact: impact, Full: q.Full, Procs: s.procs, FormWords: q.FormWords,
			CompileWas: compileWas(before), AssumeSeen: seen, Stale: q.Stale, ExtSites: checkSites(q.Heavy, start),
			Post: post, ExtShard: s.extShard(q, graph)})
	if err != nil {
		return "", nil, "", err
	}
	log.Printf("check: сценарии и отчёт %.1f с%s", time.Since(t1).Seconds(), checkExtTook(d))
	if q.Revert || len(q.Before) > 0 { // перехваты черновика расширения – не про влитую правку
		if base.Ext { // компиляция и запросы модулей правки вне пути сценария – check_merged.go
			if text, err = mergedSections(text, before, after, drafts, q.Revert, q.Stale); err != nil {
				return "", nil, "", err
			}
		}
		return withAssume(withProfile(text, q.Profile), q.Assume, true, seen), d, what, nil
	}
	hooks, err := draftHooks(after, drafts)
	if err != nil {
		return "", nil, "", err
	}
	if len(skip) > 0 {
		drafts = maps.Clone(drafts)
		maps.DeleteFunc(drafts, func(p, _ string) bool { return skip[p] })
	}
	broken, err := draftSyntax(repo, drafts)
	if err != nil {
		return "", nil, "", err
	}
	thin, err := draftThin(repo, drafts)
	if err != nil {
		return "", nil, "", err
	}
	t0 := time.Now()
	compiled, err := draftCompile(before, after, drafts)
	if err != nil {
		return "", nil, "", err
	}
	log.Printf("check: компиляция черновика %.1f с, ошибок %d", time.Since(t0).Seconds(), len(compiled))
	handlers, err := draftHandlers(before, after, drafts)
	if err != nil {
		return "", nil, "", err
	}
	loaded, err := draftXML(before, after, drafts)
	if err != nil {
		return "", nil, "", err
	}
	queries, err := draftQueriesGone(before, after, drafts, q.Gone, q.Items)
	if err != nil {
		return "", nil, "", err
	}
	// метаданные ветки клиента (Stale) прогон не применяет: её новый реквизит в модулях правки – не ошибка, а убранный –
	// ошибка (q.Gone)
	compiled, queries = notStale(compiled, q.Stale), notStaleGone(queries, q.Stale, q.Gone)
	text = withProfile(text, q.Profile)
	return withAssume(withUnread(withXML(withHooks(withQueries(withCompile(withHandlers(withThin(withSyntax(text, broken),
		thin), handlers), compiled), queries), hooks), loaded), unread), q.Assume, true, seen), d, what, nil
}

// draftOverlay – файлы поверх кода графа (стиль строк – как у графа), drafts – их тексты.
func draftOverlay(repo *source.Repo, fs map[string]string) (*py.Dict[string, []byte], map[string]string, error) {
	dir, err := os.MkdirTemp("", "engine-check-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	drafts := make(map[string]string, len(fs))
	for p, text := range fs {
		orig, _, err := repo.Fetch(p)
		if err != nil {
			return nil, nil, err
		}
		drafts[p] = string(checkStyle(orig, []byte(text)))
		run := drafts[p]
		if strings.HasPrefix(p, repo.ExtRoot+"/") && repo.ExtRoot != repo.Root && strings.HasSuffix(p, ".bsl") {
			run = checkExtPrep(run)
		}
		if err := flowsWrite(filepath.Join(dir, filepath.FromSlash(p)), run); err != nil {
			return nil, nil, err
		}
	}
	files, err := flows.ReadDir(dir, []string{repo.Root, repo.ExtRoot})
	return files, drafts, err
}

// checkExtTook – прогоны отчёта сверх основного сценария (ext_forms: другой объект, формы, вызовы напрямую, «при X»)
// для журнала: вид – сколько и секунд на них; "" – таких нет.
func checkExtTook(d canon.Obj) string {
	fs, _ := d.Get("ext_forms")
	list, _ := fs.([]any)
	var kinds []string
	n, sec := map[string]int{}, map[string]float64{}
	for _, f := range list {
		o, ok := f.(canon.Obj)
		if !ok {
			continue
		}
		k, _ := o.Get("kind")
		t, _ := o.Get("took")
		kind, _ := k.(string)
		took, _ := t.(float64)
		if n[kind] == 0 {
			kinds = append(kinds, kind)
		}
		n[kind]++
		sec[kind] += took
	}
	if len(kinds) == 0 {
		return ""
	}
	parts := make([]string, len(kinds))
	for i, k := range kinds {
		parts[i] = k + " " + strconv.Itoa(n[k]) + " – " + strconv.FormatFloat(sec[k], 'f', 1, 64) + " с"
	}
	return " (прогоны сверх сценария: " + strings.Join(parts, ", ") + ")"
}
