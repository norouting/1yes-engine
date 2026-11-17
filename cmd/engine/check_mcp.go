// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Клиентский MCP исполнителя: POST /mcp?repository_id=<конфигурация> (снаружи – <адрес облака>/engine/mcp)
// по MCP-токенам graph-builder, как у templatize (ENGINE_MCP_VALIDATE_URL, ENGINE_MCP_ENV); исполнитель включается
// конфигурации явно – ENGINE_MCP_REPOS (через запятую, «*» – все), остальным – 403: токен клиента открывает граф во всех
// сервисах, а прогон тратит память и ядра общего сервера.
//
// Инструменты: run_scenario – сводка сценария на коммите графа (секунды, свой слот, отчётов не ждёт); build_report –
// отчёт об изменениях по ветке, которую клиент запушил в свой GitLab (check_git.go; адрес, токен и проекты – файл
// ENGINE_MCP_GIT), фоновым заданием в общей очереди проверок – по одному за раз вместе с /check sdd-агента;
// get_report – готовность и отчёт частями. Отчёты – <ENGINE_MCP_DIR>/<id>.md и .json,
// хранятся ENGINE_MCP_KEEP_DAYS (7); задание, которое оборвал перезапуск сервиса, – ошибкой «поставьте снова». Пределы
// на конфигурацию: в сутки (UTC) – ENGINE_MCP_SCENARIOS (300) и ENGINE_MCP_REPORTS (30), отчётов в работе –
// ENGINE_MCP_OPEN (3); свои пределы конфигурации и расход по дням – check_mcp_admin.go (панель graph-builder).
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/mcpauth"
)

const (
	mcpMaxBody  = 1 << 20 // байт запроса JSON-RPC
	mcpPart     = 30000   // знаков в части отчёта: вывод MCP у Claude Code – до 25 тыс. токенов
	mcpScenWait = 2 * time.Minute
)

type mcpServer struct {
	auth     *mcpauth.Auth
	repos    map[string]bool // конфигурации, которым включён исполнитель; «*» – все
	dir      string          // отчёты: <id>.json – задание, <id>.md – текст
	keep     time.Duration
	scen     chan struct{}      // сценариев за раз
	defaults mcpLimits          // пределы конфигурации без своих
	state    string             // каталог mcp-limits.json и mcp-usage.json; "" – не записывать
	admin    string             // токен ручек панели (/mcp/admin); "" – ручек нет
	git      map[string]*mcpGit // GitLab клиента по конфигурации
	gitDir   string             // клоны: <gitDir>/<конфигурация>.git
	gitMu    sync.Mutex         // git одного клона – по одному

	mu     sync.Mutex
	jobs   map[string]*mcpJob
	limits map[string]mcpLimits            // свои пределы конфигураций
	usage  map[string]map[string]*mcpUsage // день UTC → конфигурация → расход
}

// mcpJob – задание build_report.
type mcpJob struct {
	ID       string    `json:"id"`
	Repo     string    `json:"repository_id"`
	Object   string    `json:"object"`
	Branch   string    `json:"branch,omitempty"` // подпись правки: ветка, её коммит и точка ответвления
	Files    []string  `json:"files"`
	Who      string    `json:"token"` // первые 8 знаков sha256 токена – для журнала
	State    string    `json:"state"` // queued, running, done, failed
	What     string    `json:"what,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
}

// mcpArgs – аргументы инструментов (у каждого – свои из этих).
type mcpArgs struct {
	Object      string          `json:"object"`
	Form        *string         `json:"form"`
	Existing    bool            `json:"existing"`
	Write       bool            `json:"write"`
	Post        bool            `json:"post"`
	Data        json.RawMessage `json:"data"`
	Change      [][2]string     `json:"change"`
	Press       []string        `json:"press"`
	SessionDate *string         `json:"session_date"`
	FO          json.RawMessage `json:"fo"`
	Assume      []checkAssume   `json:"assume"`
	Branch      string          `json:"branch"`
	ID          string          `json:"id"`
	Part        int             `json:"part"`
}

// newMCP – клиентский MCP по окружению; nil – ENGINE_MCP_VALIDATE_URL не задан, ручки нет.
func newMCP() (*mcpServer, error) {
	u := os.Getenv("ENGINE_MCP_VALIDATE_URL")
	if u == "" {
		return nil, nil
	}
	repos := map[string]bool{}
	for _, r := range strings.Split(os.Getenv("ENGINE_MCP_REPOS"), ",") {
		if r = strings.TrimSpace(r); r != "" {
			repos[r] = true
		}
	}
	m := &mcpServer{
		auth: &mcpauth.Auth{ValidateURL: u, Env: envOr("ENGINE_MCP_ENV", "dev"), TTL: 10 * time.Minute,
			Client: &http.Client{Timeout: 15 * time.Second}},
		repos: repos,
		dir:   envOr("ENGINE_MCP_DIR", filepath.Join(envOr("ENGINE_HOME", "."), "check", "reports")),
		keep:  time.Duration(max(envInt("ENGINE_MCP_KEEP_DAYS", 7), 1)) * 24 * time.Hour,
		scen:  make(chan struct{}, 1),
		defaults: mcpLimits{Scenarios: envInt("ENGINE_MCP_SCENARIOS", 300), Reports: envInt("ENGINE_MCP_REPORTS", 30),
			Open: max(envInt("ENGINE_MCP_OPEN", 3), 1)},
		admin:  os.Getenv("ENGINE_MCP_ADMIN_TOKEN"),
		jobs:   map[string]*mcpJob{},
		limits: map[string]mcpLimits{},
		usage:  map[string]map[string]*mcpUsage{},
	}
	m.state = filepath.Dir(m.dir)
	m.loadState()
	m.gitDir = filepath.Join(m.state, "git")
	if p := os.Getenv("ENGINE_MCP_GIT"); p != "" {
		g, err := loadGit(p)
		if err != nil {
			return nil, err
		}
		m.git = g
	}
	return m, m.load()
}

var mcpScenarioProps = map[string]any{
	"object": map[string]any{"type": "string",
		"description": "Объект сценария: «Документ.Имя», «Справочник.Имя» (вид и имя, как в метаданных)"},
	"form":     map[string]any{"type": "string", "description": "Имя формы; по умолчанию – основная форма объекта"},
	"existing": map[string]any{"type": "boolean", "description": "Открыть записанный объект, а не новый"},
	"write":    map[string]any{"type": "boolean", "description": "Записать объект из формы"},
	"post":     map[string]any{"type": "boolean", "description": "Провести документ (включает запись)"},
	"data": map[string]any{"type": "object", "description": "Данные объекта до открытия: {\"Реквизит\": значение}; " +
		"«заполнено» – любое непустое, ссылка на предопределённый – \"Справочник.Имя.Элемент\", табличная часть – " +
		"список строк [{\"Колонка\": значение}]"},
	"change": map[string]any{"type": "array",
		"items":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 2},
		"description": "Пользователь меняет поля формы после открытия (срабатывает ПриИзменении), по порядку: [[\"Поле\", \"Значение\"]]"},
	"press": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
		"description": "Пользователь нажимает команды формы после изменения полей, по порядку: [\"ИмяКоманды\"] – " +
			"имя команды формы (Command name в Form.xml), её действие исполняется с серверными вызовами; запись и " +
			"проведение (write, post) – после нажатий"},
	"session_date": map[string]any{"type": "string", "description": "Дата сеанса ДД.ММ.ГГГГ"},
	"fo": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "boolean"},
		"description": "Функциональные опции: {\"Опция\": false}; не заданы – значения профиля конфигурации"},
	"assume": map[string]any{"type": "array", "description": "Данные базы, которых исполнитель не знает (остаток, " +
		"константа, ответ запроса, результат вызова): исполнитель берёт их только там, где код не вычислил значение сам",
		"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"module", "values"},
			"properties": map[string]any{
				"module": map[string]any{"type": "string", "description": "Модуль, где код читает значение: путь " +
					"выгрузки (src/cf/Documents/Имя/Ext/ObjectModule.bsl) или проекта EDT; модуль формы – только формы сценария"},
				"values": map[string]any{"type": "object", "description": "{\"выражение как в коде\": значение как в " +
					"data}, например {\"Выборка.Свободно\": 6, \"Константы.Имя.Получить()\": true}"}}}},
}

// mcpInstructions – инструкция сервера (initialize): агент клиента получает её вместе с инструментами, поэтому здесь –
// когда что звать и порядок работы над задачей, а не устройство исполнителя.
func mcpInstructions(repo string) string {
	return "Исполнитель 1С по конфигурации " + repo + ": исполняет её код, как платформа, когда пользователь работает с " +
		"формой объекта, но без базы данных. Отвечает фактом исполнения: какой код реально выполняется при этих " +
		"данных – обработчики, подписки на события и перехваты расширений, в каком порядке, какие ветки выбраны, что " +
		"код ставит в реквизиты, какие движения пишет, что отменяет запись или проведение.\n" +
		"Чтение кода (templatize) находит все места, где что-то может случиться; что из этого срабатывает и с какими " +
		"значениями, показывает только прогон. Поэтому вывод о поведении объекта, сделанный по чтению кода, – " +
		"гипотеза, пока его не подтвердил run_scenario с данными, при которых он должен быть верен. Прогон – секунды, " +
		"звать можно часто.\n" +
		"Когда звать:\n" +
		"- Вопрос о поведении объекта – как и чем заполняется при создании, откуда берётся значение реквизита, почему " +
		"не записывается или не проводится, какие движения пишет, что будет при другом значении поля: как только " +
		"найден объект – run_scenario, затем код мест, которые показал прогон, – в templatize (read, grep); каждую " +
		"гипотезу – повтором с её данными (data, change, assume).\n" +
		"- Доработка: 1) run_scenario до правки – что происходит сейчас и где место правки; 2) правка – коммит и пуш " +
		"в ветку GitLab; 3) build_report: эта ветка и тот же сценарий; 4) пока собирается – другая работа, get_report " +
		"раз в 1–2 минуты; 5) каждый пункт «Что правка меняет» – то, что требует задача, или побочное: побочное " +
		"исправьте, запушьте и поставьте отчёт снова или объясните, почему так и надо.\n" +
		"- Ревью чужой правки, MR или релиза: build_report по его ветке или коммиту слияния.\n" +
		"- Не для исполнителя: права и роли, тексты запросов и отчёты СКД, поиск объектов – templatize, entrypoints, " +
		"query-validator.\n" +
		"Границы: базы нет – остатки, константы, ответы запросов исполнитель не знает и ставит «?»; если от них " +
		"зависит ответ – задайте их в data или assume. Код – коммит графа (последний накат, тот же, что у " +
		"templatize, – graph_commit): на нём сценарий, на него накладывается правка ветки. Разделы «Не исполнено», " +
		"«Не проверено», «сверь по коду» – там ответ только по чтению кода."
}

func (m *mcpServer) tools(repo string) []any {
	lim := m.limitsOf(repo)
	daily := ""
	if lim.Reports > 0 {
		daily = fmt.Sprintf("%d отчётов в сутки и ", lim.Reports)
	}
	report := map[string]any{"branch": map[string]any{"type": "string", "description": "Ветка с правкой, запушенная " +
		"в GitLab клиента, или коммит. В отчёт идёт только своя правка ветки – от её точки ответвления от основной " +
		"(и у ветки, уже влитой слиянием); коммит основной ветки (слияние MR) – правка от его первого родителя. " +
		"Исполняются модули .bsl проектов конфигурации; метаданные (.mdo, формы), удалённые модули и прочие файлы – " +
		"в разделе «Не учтено из ветки». Правка, уже вошедшая в код графа (задача влита и накачена), – отчёт о том, " +
		"что она поменяла: граф против её отката; если её модули в графе с тех пор меняли – модули правки целиком " +
		"до и после неё поверх остального кода графа. " +
		"Незапушенную правку исполнитель не видит"}}
	for k, v := range mcpScenarioProps {
		report[k] = v
	}
	return []any{
		map[string]any{"name": "run_scenario",
			"description": "Как объект ведёт себя на самом деле – по факту исполнения кода конфигурации: чем и откуда " +
				"заполняются реквизиты при создании, почему запись или проведение отменяется, какие движения пишутся " +
				"и от чего зависят, что меняется при другом значении поля, какие обработчики, подписки на события и " +
				"перехваты расширений срабатывают и в каком порядке. Сценарий – как у пользователя с формой: открыть " +
				"новый или записанный объект, заполнить, поменять поля, записать, провести; базы данных нет. Секунды.\n" +
				"Вывод о поведении, сделанный по чтению кода, – гипотеза: подтвердите его прогоном с данными, при " +
				"которых он должен быть верен. Звать, как только найден объект вопроса, и снова – на каждую гипотезу.\n" +
				"Как: object и, по вопросу, write или post; данные из вопроса или жалобы – data (без data – новый пустой " +
				"объект); «а если иначе» – повтор с другими data, change, fo, assume. До правки – найти её место; при " +
				"разборе ошибки – с данными из жалобы.\n" +
				"Ответ: первая строка – объект и коммит графа; разделы: 1 ход (этапы → обработчики → процедуры), 2 от " +
				"чего зависят решения, 3 что отменяет запись, 4 что код ставит в объект, 5 движения, 6 кто ещё пишет и " +
				"читает (по исходникам, не этот прогон), 7 что читается из базы, 8 не исполнено. «?» у значения – " +
				"данные базы исполнитель не знает: задайте их в data или assume и прогоните снова.\n" +
				"Код – коммит графа без вашей правки; что поменяет правка – build_report.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"object"},
				"properties": mcpScenarioProps}},
		map[string]any{"name": "build_report",
			"description": "Отчёт об изменениях: что правка из ветки GitLab поменяет в поведении конфигурации – до MR " +
				"и выката в базу. Сервер забирает ветку, накладывает её правку модулей на код коммита графа и " +
				"сравнивает до и после: сценарий " +
				"объекта, тот же сценарий при других значениях входов и все места, где исполняется изменённый код " +
				"(запись из других объектов, обмены, регламентные задания, обработки). В отчёт идёт только то, что " +
				"правка поменяла.\n" +
				"Когда: правка запушена в ветку и нужно убедиться, что она делает то, что требует задача, и не ломает " +
				"другое; ревью чужого MR – по его ветке (уже влитого – по коммиту слияния). Понять текущее поведение – " +
				"run_scenario, не этот инструмент.\n" +
				"object – объект, поведение которого меняет задача (правка общего модуля – объект, через который " +
				"задача заходит в этот код); сценарий – тот же, что прогоняли до правки. Один отчёт – один сценарий: " +
				"другие значения входов и все места, где исполняется изменённый код, он проверяет сам – отчёт на " +
				"каждый объект, который зовёт правленый код, не нужен.\n" +
				fmt.Sprintf("Фоном: от минут до получаса (общие модули – дольше), очередь общая, на конфигурацию – %s"+
					"не больше %d в работе: ставьте по готовой правке, а не на каждый шаг. Ответ – id и наложенные "+
					"файлы; текст – get_report.\n", daily, lim.Open) +
				"Как читать: «Что правка меняет» – каждый пункт либо то, что требует задача, либо побочное (исправить, " +
				"запушить и поставить снова или объяснить); «при X» – тот же сценарий с другим входом X; «вне формы» – " +
				"код пишет объект без формы; «Не учтено из ветки» – файлы правки, которых прогон не видел; «Не " +
				"изменилось на данных прогона – сверь по коду» и «Не проверено» – там ответ только по чтению кода.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"object", "branch"},
				"properties": report}},
		map[string]any{"name": "get_report",
			"description": "Готовность и текст отчёта build_report по id. В очереди или собирается – ответ скажет, " +
				"сколько ждёт: спрашивайте раз в 1–2 минуты, между вопросами делайте другую работу. Готов – текст " +
				fmt.Sprintf("частями до %d тыс. знаков: part с 1, следующую часть называет конец ответа; читайте все ", mcpPart/1000) +
				"части. Не собран – причина; «сервис перезапущен» – поставьте build_report снова. " +
				fmt.Sprintf("Отчёты хранятся %d дн.", int(m.keep.Hours()/24)),
			"inputSchema": map[string]any{"type": "object", "required": []string{"id"},
				"properties": map[string]any{"id": map[string]any{"type": "string"},
					"part": map[string]any{"type": "integer", "minimum": 1}}}},
	}
}

// mcpHTTP – HTTP-MCP без сессий: один запрос JSON-RPC в теле – один ответ JSON.
func (s *checkServer) mcpHTTP(w http.ResponseWriter, r *http.Request) {
	m := s.mcp
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	repo := r.URL.Query().Get("repository_id")
	if !ok || token == "" {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return
	}
	if repo == "" {
		http.Error(w, "repository_id обязателен: .../engine/mcp?repository_id=<конфигурация>", http.StatusBadRequest)
		return
	}
	allowed, err := m.auth.Allowed(token, repo)
	if err != nil {
		log.Printf("mcp: проверка токена: %v", err)
		http.Error(w, "проверка токена недоступна", http.StatusServiceUnavailable)
		return
	}
	if !allowed {
		http.Error(w, "invalid token or no access to repository", http.StatusUnauthorized)
		return
	}
	if !m.repos["*"] && !m.repos[repo] {
		http.Error(w, "исполнитель для конфигурации "+repo+" не включён", http.StatusForbidden)
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxBody)).Decode(&req); err != nil || req.Method == "" {
		http.Error(w, "ожидается запрос JSON-RPC", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 { // уведомление
		w.WriteHeader(http.StatusAccepted)
		return
	}
	res, code, msg := s.mcpCall(repo, mcpauth.Key(token)[:8], req.Method, req.Params)
	out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if code != 0 {
		out["error"] = map[string]any{"code": code, "message": msg}
	} else {
		out["result"] = res
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *checkServer) mcpCall(repo, who, method string, params json.RawMessage) (any, int, string) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-03-26"
		}
		return map[string]any{"protocolVersion": p.ProtocolVersion,
			"capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo":   map[string]any{"name": "engine-executor", "version": "1"},
			"instructions": mcpInstructions(repo)}, 0, ""
	case "ping":
		return map[string]any{}, 0, ""
	case "tools/list":
		return map[string]any{"tools": s.mcp.tools(repo)}, 0, ""
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, -32602, "параметры не разобраны: " + err.Error()
		}
		t0 := time.Now()
		text, isErr := s.mcpTool(repo, who, p.Name, p.Arguments)
		log.Printf("mcp %s %s %s %.1f с ошибка=%v", repo, who, p.Name, time.Since(t0).Seconds(), isErr)
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isErr}, 0, ""
	}
	return nil, -32601, "нет метода " + method
}

func (s *checkServer) mcpTool(repo, who, name string, raw json.RawMessage) (text string, isErr bool) {
	defer func() {
		if e := recover(); e != nil {
			text, isErr = fmt.Sprintf("исполнитель упал: %v", e), true
		}
	}()
	var a mcpArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return "аргументы не разобраны: " + err.Error(), true
		}
	}
	for i, x := range a.Assume { // путь проекта EDT – в путь выгрузки, как у модулей диффа
		if t, msg := diffTarget(x.Module, nil, "src/cf", "src/cfe"); msg == "" {
			a.Assume[i].Module = t
		}
	}
	switch name {
	case "run_scenario":
		return s.mcpScenario(repo, &a)
	case "build_report":
		return s.mcpBuild(repo, who, &a)
	case "get_report":
		return s.mcpGet(repo, &a)
	}
	return "нет инструмента " + name, true
}

func (a *mcpArgs) request(repo string) checkRequest {
	return checkRequest{RepositoryID: repo, Base: a.Object, Form: a.Form, Existing: a.Existing, Data: a.Data,
		Change: a.Change, Press: a.Press, Write: a.Write, Post: a.Post, SessionDate: a.SessionDate, FO: a.FO, Assume: a.Assume}
}

func checkErr(err error) string {
	if t, ok := flows.PyExcText(err); ok {
		return t
	}
	return err.Error()
}

func (s *checkServer) mcpScenario(repo string, a *mcpArgs) (string, bool) {
	if a.Object == "" {
		return "нужен object – объект сценария: «Документ.Имя»", true
	}
	q := a.request(repo)
	spec, msg := checkSpec(&q)
	if msg != "" {
		return msg, true
	}
	if !s.mcp.take(repo, 0) {
		return fmt.Sprintf("на сегодня сценарии по конфигурации %s закончились (%d в сутки)", repo,
			s.mcp.limitsOf(repo).Scenarios), true
	}
	if o := s.offload(&q); o != nil && !o.here { // (base.Ext) машина занята – сценарий в engine sls (check_offload.go)
		return o.what + "\n\n" + o.markdown, false
	}
	select {
	case s.mcp.scen <- struct{}{}:
	case <-time.After(mcpScenWait):
		return "исполнитель занят другими сценариями – повторите через минуту", true
	}
	defer func() {
		s.trim()
		<-s.mcp.scen
	}()
	text, _, what, err := s.run(&q, spec)
	if err != nil {
		s.mcp.count(repo, func(u *mcpUsage) { u.ScenarioErrors++ })
		msg := checkErr(err)
		if strings.Contains(msg, ": нет объекта ") {
			msg += mcpFindHint
		}
		return msg, true
	}
	return what + "\n\n" + text, false
}

// mcpFindHint – к отказу «нет объекта»: агент клиента угадывает имя по заголовку задачи, точное – в templatize.
const mcpFindHint = " – точное имя (вид и имя, как в метаданных) – search_object в templatize"

// mcpNoObject – отказ, если объекта сценария нет на коммите графа; "" – есть. Отчёт проверяет это до очереди: иначе
// он занял бы место в очереди и суточный предел и упал бы через минуты.
func mcpNoObject(rp *source.Repo, object string) (string, error) {
	t, name, _, err := source.ParseObject(object)
	if err != nil {
		return err.Error(), nil
	}
	if _, ok, err := rp.ObjectXML(t, name); err != nil || ok {
		return "", err
	}
	return rp.Name + ": нет объекта " + t + "." + name + mcpFindHint, nil
}

func (s *checkServer) mcpBuild(repo, who string, a *mcpArgs) (string, bool) {
	m := s.mcp
	if a.Object == "" || strings.TrimSpace(a.Branch) == "" {
		return "нужны object – объект сценария («Документ.Имя») и branch – ветка с правкой, запушенная в GitLab", true
	}
	g := m.git[repo]
	if g == nil {
		return "для конфигурации " + repo + " не подключён GitLab клиента – отчёт по ветке собрать не из чего", true
	}
	q := a.request(repo)
	if _, msg := checkSpec(&q); msg != "" {
		return msg, true
	}
	if n, full := m.busy(repo); full {
		return fmt.Sprintf("у конфигурации %s уже %d отчёта в работе – дождитесь их (get_report)", repo, n), true
	}
	rp, err := source.New(repo, false)
	if err != nil {
		return checkErr(err), true
	}
	switch msg, err := mcpNoObject(rp, a.Object); {
	case err != nil:
		return checkErr(err), true
	case msg != "":
		return msg, true
	}
	clone := filepath.Join(m.gitDir, repo+".git")
	m.gitMu.Lock()
	diffs, skipped, label, err := g.branchDiff(clone, strings.TrimSpace(a.Branch))
	if err == nil && base.Ext {
		q.Items, q.FormWords = g.formItems(clone, diffs, skipped)
		q.Stale = staleObjects(skipped)
		q.Gone = g.goneNames(clone, diffs, skipped)
	}
	m.gitMu.Unlock()
	if err != nil {
		return err.Error(), true
	}
	files, done, msg := applyDiffs(rp, diffs, false)
	if msg != "" {
		switch back, bdone, bmsg := applyDiffs(rp, diffs, true); {
		case bmsg == "" && len(back) > 0: // правка уже в коде графа (задача влита и накачена) – «до» строится её откатом
			files, done, q.Revert = back, bdone, true
			for i, d := range done {
				done[i] = flipCounts(d)
			}
			for _, d := range diffs {
				for _, p := range d.added {
					skipped = append(skipped, p+" (новый модуль правки – есть и «до»)")
				}
			}
		case diffs[0].merged: // влитая правка, а строки её модулей в графе уже другие – модули целиком до и после неё
			m.gitMu.Lock()
			before, after, wdone, wskip, wmsg := g.wholeFiles(clone, rp, diffs)
			m.gitMu.Unlock()
			if wmsg != "" {
				return label + ": " + msg, true
			}
			files, done, q.Before = after, wdone, before
			skipped = append(skipped, wskip...)
		default:
			return label + ": " + msg, true
		}
	}
	q.Files, q.Label, q.Commit = files, "ветки "+a.Branch, rp.Sha // граф обновится до сборки – отчёт всё равно поверх этого коммита
	spec, msg := checkSpec(&q)
	if msg != "" {
		return msg, true
	}
	if !m.take(repo, 1) {
		return fmt.Sprintf("на сегодня отчёты по конфигурации %s закончились (%d в сутки)", repo,
			m.limitsOf(repo).Reports), true
	}
	j, ahead := m.add(repo, who, a.Object, label, done)
	busy := ""
	if len(s.parallel) == cap(s.parallel) {
		busy = ", исполнитель сейчас занят проверкой"
	}
	skip := ""
	if len(skipped) > 0 {
		skip = fmt.Sprintf("Не учтено (метаданные, удалённые модули, файлы вне проектов конфигурации): %d – "+
			"список в отчёте.\n", len(skipped))
	}
	go s.mcpJobRun(j.ID, q, spec, skipped)
	how := "наложена на код коммита графа %s"
	switch {
	case q.Revert:
		how = "уже в коде коммита графа %s – отчёт сравнивает его с откатом правки (что она поменяла)"
	case len(q.Before) > 0:
		how = "уже влита, а её модули в коде коммита графа %s с тех пор меняли – отчёт сравнивает модули правки " +
			"целиком до и после неё поверх остального кода графа"
	}
	return fmt.Sprintf("Отчёт поставлен в очередь: id %s.\nПравка – %s; "+how+":\n- %s\n%s"+
		"Впереди отчётов: %d%s. Сборка – от минут до получаса (правка общих модулей – дольше); готовность и текст – "+
		"get_report(id=%q).", j.ID, label, rp.Sha[:min(12, len(rp.Sha))], strings.Join(done, "\n- "), skip, ahead,
		busy, j.ID), false
}

// applyDiffs – правка проектов (или её откат, back) на код графа: файлы прогона и строки «модуль (+N −M)».
func applyDiffs(rp *source.Repo, diffs []gitDiff, back bool) (map[string]string, []string, string) {
	files := map[string]string{}
	var done []string
	for _, d := range diffs {
		text := d.text
		if back {
			if text = d.back; text == "" { // в проекте у правки только новые модули
				continue
			}
		}
		fs, dn, msg := diffFiles(rp, text, d.root)
		if msg != "" {
			return nil, nil, msg
		}
		for p, t := range fs {
			files[p] = t
		}
		done = append(done, dn...)
	}
	return files, done, ""
}

// flipCounts – «модуль (+N −M)» отката в счёт строк самой правки: «модуль (+M −N)».
func flipCounts(s string) string {
	k := strings.LastIndex(s, " (+")
	if k < 0 || !strings.HasSuffix(s, ")") {
		return s
	}
	pm := strings.SplitN(s[k+3:len(s)-1], " −", 2)
	if len(pm) != 2 {
		return s
	}
	return s[:k] + " (+" + pm[1] + " −" + pm[0] + ")"
}

// withSkipped – раздел о файлах ветки, которых прогон не видел, – перед первым разделом отчёта; revert – правка уже
// в коде графа, её метаданные и новые модули есть с обеих сторон; whole – модули правки целиком, метаданные – графа.
func withSkipped(text string, skipped []string, revert, whole, cfg bool) string {
	if len(skipped) == 0 {
		return text
	}
	list := skipped[:min(len(skipped), 50)]
	more := ""
	if len(skipped) > len(list) {
		more = fmt.Sprintf("\n- ... ещё %d", len(skipped)-len(list))
	}
	why := "Исполнитель применяет только модули .bsl проектов конфигурации: метаданные (реквизиты, формы, макеты), " +
		"удаление модулей и файлы вне проектов в прогон не попали, код, который на них опирается, исполнялся без них – " +
		"такие места сверь по коду."
	switch {
	case cfg: // репо конфигурации: метаданные ветки – в прогоне, мимо – только удалённое и файлы вне конфигурации
		why = "Удалённые файлы и файлы вне конфигурации в прогон не попали: удалённое исполнитель видит таким, как оно в " +
			"main, – код, который на него опирается, сверь по коду."
	case revert:
		why = "Правка уже в коде графа, «до» – откат её изменений в модулях .bsl: метаданные (реквизиты, формы, " +
			"макеты) и новые модули правки остались и «до», удалённые ею модули «до» не вернулись – разница по ним в " +
			"отчёт не попала, такие места сверь по коду."
	case whole:
		why = "Модули правки взяты целиком (до и после неё), остальное – код и метаданные графа с обеих сторон: " +
			"разница в метаданных, удалённых модулях и модулях, которых нет в графе, в отчёт не попала, такие места " +
			"сверь по коду."
	}
	section := fmt.Sprintf("## Не учтено из ветки – %d\n", len(skipped)) + why + "\n- " +
		strings.Join(list, "\n- ") + more + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}

// mcpJobRun – сборка отчёта в общей очереди проверок (s.parallel): по одному за раз вместе с /check sdd-агента.
func (s *checkServer) mcpJobRun(id string, q checkRequest, spec flows.Spec, skipped []string) {
	m := s.mcp
	// (base.Ext) машина занята – отчёт в engine sls без очереди; тяжёлый – здесь в очереди, волны – помощникам
	// (check_offload.go)
	why, off := s.offloadable(&q)
	slot := !off
	if slot {
		s.parallel <- struct{}{}
	}
	defer func() {
		s.trim()
		if slot {
			<-s.parallel
		}
	}()
	m.set(id, func(j *mcpJob) { j.State, j.Started = "running", time.Now() })
	t0 := time.Now()
	var text, what string
	err := func() (err error) {
		defer func() {
			if e := recover(); e != nil {
				err = fmt.Errorf("исполнитель упал: %v", e)
			}
		}()
		var o *offloadReply
		if off {
			if o = s.offloadRun(&q, why); o == nil || o.here { // здесь, в очереди
				m.set(id, func(j *mcpJob) { j.State = "queued" })
				s.parallel <- struct{}{}
				slot, t0 = true, time.Now()
				m.set(id, func(j *mcpJob) { j.State, j.Started = "running", t0 })
			}
		}
		if o != nil && !o.here {
			text, what = o.markdown, o.what
		} else {
			text, _, what, err = s.run(&q, spec)
		}
		if err == nil {
			text = withSkipped(text, skipped, q.Revert, len(q.Before) > 0, q.cfg)
			if q.cfg {
				text = cfgWords(text)
			}
			if j, _ := m.get(id); j != nil {
				err = os.WriteFile(filepath.Join(m.dir, id+".md"), []byte(text), 0o640)
			}
		}
		return err
	}()
	m.set(id, func(j *mcpJob) {
		j.Finished, j.What, j.State = time.Now(), what, "done"
		if err != nil {
			j.State, j.Error = "failed", checkErr(err)
		}
	})
	if err != nil {
		m.count(q.RepositoryID, func(u *mcpUsage) { u.ReportsFailed++ })
	}
	log.Printf("mcp отчёт %s %s %s файлов=%d %.1f с ошибка=%v", id, q.RepositoryID, q.Base, len(q.Files),
		time.Since(t0).Seconds(), err)
}

func (s *checkServer) mcpGet(repo string, a *mcpArgs) (string, bool) {
	m := s.mcp
	j, ahead := m.get(a.ID)
	if j == nil || j.Repo != repo {
		return fmt.Sprintf("нет отчёта %q по конфигурации %s (отчёты хранятся %d дн.)", a.ID, repo,
			int(m.keep.Hours()/24)), true
	}
	switch j.State {
	case "queued":
		return fmt.Sprintf("Отчёт %s в очереди: впереди %d, ждёт %s. Спросите снова через пару минут.", j.ID, ahead,
			mcpDur(time.Since(j.Created))), false
	case "running":
		return fmt.Sprintf("Отчёт %s собирается %s. Спросите снова через пару минут.", j.ID,
			mcpDur(time.Since(j.Started))), false
	case "failed":
		return "Отчёт " + j.ID + " не собран: " + j.Error, true
	}
	b, err := os.ReadFile(filepath.Join(m.dir, j.ID+".md"))
	if err != nil {
		return "текст отчёта " + j.ID + " не прочитан: " + err.Error(), true
	}
	parts := splitReport(string(b), mcpPart)
	part := max(a.Part, 1)
	if part > len(parts) {
		return fmt.Sprintf("у отчёта %s частей %d", j.ID, len(parts)), true
	}
	head := j.ID + " · " + j.Object
	if j.Branch != "" {
		head += " · " + j.Branch
	}
	text := fmt.Sprintf("Отчёт %s · собран за %s · часть %d из %d\n\n%s", head, mcpDur(j.Finished.Sub(j.Started)),
		part, len(parts), parts[part-1])
	if part < len(parts) {
		text += fmt.Sprintf("\n\n(дальше – get_report(id=%q, part=%d))", j.ID, part+1)
	}
	return text, false
}

// splitReport – текст частями не длиннее size знаков: рез – перед разделом «## », иначе по строке.
func splitReport(text string, size int) []string {
	var out []string
	for {
		cut, n := 0, 0
		for i := range text {
			if n == size {
				cut = i
				break
			}
			n++
		}
		if cut == 0 {
			return append(out, text)
		}
		i := strings.LastIndex(text[:cut], "\n## ")
		if i < cut/2 {
			i = strings.LastIndex(text[:cut], "\n")
		}
		if i <= 0 {
			i = cut
		}
		out = append(out, text[:i])
		text = strings.TrimLeft(text[i:], "\n")
	}
}

func mcpDur(d time.Duration) string {
	if d < 90*time.Second {
		return fmt.Sprintf("%.0f с", d.Seconds())
	}
	return fmt.Sprintf("%.0f мин", d.Minutes())
}

// take – ещё один вызов в суточный предел конфигурации: kind 0 – сценарий, 1 – отчёт; отказ – в расход.
func (m *mcpServer) take(repo string, kind int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, lim := m.today(repo), m.lim(repo)
	n, most := &u.Scenarios, lim.Scenarios
	if kind == 1 {
		n, most = &u.Reports, lim.Reports
	}
	ok := most <= 0 || *n < most
	if ok {
		*n++
	} else {
		u.Refused++
	}
	m.saveUsage()
	return ok
}

// busy – отчётов конфигурации в очереди и в работе и достигнут ли предел (тогда отказ – в расход).
func (m *mcpServer) busy(repo string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.openN(repo)
	if n < m.lim(repo).Open {
		return n, false
	}
	m.today(repo).Refused++
	m.saveUsage()
	return n, true
}

// openN – отчётов конфигурации в очереди и в работе; m.mu взят.
func (m *mcpServer) openN(repo string) int {
	n := 0
	for _, j := range m.jobs {
		if j.Repo == repo && (j.State == "queued" || j.State == "running") {
			n++
		}
	}
	return n
}

// add – новое задание в очереди; ahead – заданий в очереди перед ним (и в работе).
func (m *mcpServer) add(repo, who, object, branch string, files []string) (*mcpJob, int) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	j := &mcpJob{ID: hex.EncodeToString(b), Repo: repo, Object: object, Branch: branch, Files: files, Who: who,
		State: "queued", Created: time.Now()}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	ahead := m.ahead(j)
	m.jobs[j.ID] = j
	m.save(j)
	return j, ahead
}

// get – копия задания и сколько заданий перед ним.
func (m *mcpServer) get(id string) (*mcpJob, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, 0
	}
	c := *j
	return &c, m.ahead(j)
}

func (m *mcpServer) set(id string, f func(*mcpJob)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		f(j)
		m.save(j)
	}
}

func (m *mcpServer) ahead(j *mcpJob) int {
	n := 0
	for _, x := range m.jobs {
		if x.ID != j.ID && (x.State == "running" || x.State == "queued" && x.Created.Before(j.Created)) {
			n++
		}
	}
	return n
}

func (m *mcpServer) save(j *mcpJob) {
	b, _ := json.Marshal(j)
	p := filepath.Join(m.dir, j.ID+".json")
	err := os.WriteFile(p+".tmp", b, 0o640)
	if err == nil {
		err = os.Rename(p+".tmp", p)
	}
	if err != nil {
		log.Printf("mcp: задание %s не записано: %v", j.ID, err)
	}
}

// forget – задания удалённого репо – из памяти и с диска; текст идущего уже не запишется.
func (m *mcpServer) forget(repo string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, j := range m.jobs {
		if j.Repo == repo {
			delete(m.jobs, id)
			_ = os.Remove(filepath.Join(m.dir, id+".json"))
			_ = os.Remove(filepath.Join(m.dir, id+".md"))
		}
	}
}

// prune – законченные задания старше keep – из памяти и с диска.
func (m *mcpServer) prune() {
	for id, j := range m.jobs {
		if (j.State == "done" || j.State == "failed") && time.Since(j.Created) > m.keep {
			delete(m.jobs, id)
			_ = os.Remove(filepath.Join(m.dir, id+".json"))
			_ = os.Remove(filepath.Join(m.dir, id+".md"))
		}
	}
}

// load – задания с диска; оборванные перезапуском – ошибкой.
func (m *mcpServer) load() error {
	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(m.dir, "*.json"))
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		b, err := os.ReadFile(p)
		var j mcpJob
		if err != nil || json.Unmarshal(b, &j) != nil || j.ID == "" {
			continue
		}
		if j.State == "queued" || j.State == "running" {
			j.State, j.Error, j.Finished = "failed", "сервис перезапущен во время сборки – поставьте отчёт снова "+
				"(build_report)", time.Now()
			m.save(&j)
		}
		m.jobs[j.ID] = &j
	}
	m.prune()
	return nil
}
