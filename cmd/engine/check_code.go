// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Код 1С вне модулей конфигурации – против её метаданных: POST /code сервиса проверок и
// `engine check code <конфигурация> <файл>`. Код такого вида пишет чат «Аналитик» в автотесте Vanessa Automation (шаг
// «я выполняю код встроенного языка на сервере»: подбор данных запросом, проверка движений); сервер чата сверяет
// строки шагов с библиотекой Vanessa, а запросы и обращения к метаданным в коде – здесь, до выдачи файла аналитику.
// Проверки – те же, что у раздела отчёта «Что 1С не выполнит в запросах и коде» (moduleErrs): поле, таблица и
// ЗНАЧЕНИЕ() запроса, которых нет в метаданных, имя типа и формы строкой, предопределённое значение, ключ структуры, и
// обращения через менеджер («Справочники.Имя», refErrs) к объекту и значению, которых нет; и компиляция кода, как у
// модулей черновика (codeCompileErrs).
package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
)

const codeMax = 1 << 20 // байт кода в запросе: файл автотеста целиком – десятки КБ

// codeConfs – метаданные конфигурации для проверки кода: repository_id → последний коммит и его qConf. Разбор состава
// – секунды и память: автотест – десяток блоков кода подряд, чаты – параллельно; прежний коммит забывается. Кеши
// внутри qConf – обычные map: проверки кода идут по одной (codeMu), разбор кода – миллисекунды.
var (
	codeMu    sync.Mutex
	codeConfs = map[string]codeConf{}
)

type codeConf struct {
	sha string
	c   qConf
	in  rt.CompileIn // что видно коду у проверки компиляции (compileScope)
}

// codeConfOf – qConf конфигурации r для кода (qConf.code) и что видно коду, из кеша или разобранные; под codeMu.
func codeConfOf(r *source.Repo) (codeConf, error) {
	if v, ok := codeConfs[r.Name]; ok && v.sha == r.Sha {
		return v, nil
	}
	in, _, err := compileScope(r)
	if err != nil {
		return codeConf{}, err
	}
	c := queryConf(r)
	c.code = true
	v := codeConf{r.Sha, c, in}
	codeConfs[r.Name] = v
	return v, nil
}

// codeErrs – ошибки 1С при выполнении кода code на конфигурации r: «строка N: текст», N – строка code от 1. Код –
// тело процедуры (так его исполняет Vanessa Automation и Выполнить()): оборачиваем в процедуру, чтобы разбор знал её
// границы; client – код исполняет клиент (шаг Vanessa без «на сервере»), иначе сервер. Менеджер временных таблиц код создаёт сам – запрос с ним судим целиком, если все его таблицы известны
// (qConf.code).
func codeErrs(r *source.Repo, code string, client bool) ([]string, error) {
	codeMu.Lock()
	defer codeMu.Unlock()
	v, err := codeConfOf(r)
	if err != nil {
		return nil, err
	}
	text := "Процедура Код()\n" + strings.TrimPrefix(code, "\ufeff") + "\nКонецПроцедуры\n"
	var out []string
	seen := map[string]bool{}
	errs := codeCompileErrs(text, v.in, client)
	errs = append(append(errs, moduleErrs(text, v.c)...), refErrs(rt.CodeManagerRefs(text), v.c)...)
	sort.SliceStable(errs, func(i, j int) bool { return errs[i].line < errs[j].line })
	n := strings.Count(code, "\n") + 1
	for _, e := range errs {
		s := "строка " + strconv.Itoa(min(max(e.line-1, 1), n)) + ": " + e.text
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

// codeCompileErrs – ошибки компиляции кода в обёртке text (строки – её). Vanessa исполняет код Выполнить() в модуле
// своей формы: на сервере видно глобальный контекст конфигурации и реквизит формы «Объект», на клиенте (client) – ещё
// «Ванесса», «Контекст» и «КонтекстСохраняемый». Так же видно модулю внешнего соединения (сервер) и управляемого
// приложения (тонкий клиент) – своих имён у них нет – с этими именами переменными модуля; ими и проверяем, как модули
// черновика (rt.ModuleCompileErrs):
// вызов, переменная и тип, которых нет, объявления, «Новый Запрос(Текст).Выполнить()» (подготовка стенда 16.11 –
// «Неопознанный оператор»). С ошибкой компиляции 1С не исполняет ни строки кода; код, который не разбирается, – одна
// синтаксическая ошибка (конец обёртки – конец кода).
func codeCompileErrs(text string, in rt.CompileIn, client bool) []qErr {
	if _, err := bsl.ParseProc(text, 1, false); err != nil {
		line, msg := 1, err.Error()
		if n, rest, ok := strings.Cut(strings.TrimPrefix(msg, "строка "), ": "); ok && n != msg {
			if v, e := strconv.Atoi(n); e == nil {
				line, msg = v, rest
			}
		}
		return []qErr{{line: line, text: "Синтаксическая ошибка: " + strings.Replace(msg, "а не 'КонецПроцедуры'",
			"а код кончился", 1)}}
	}
	kind, vars := "external", "Перем Объект;\n"
	if client {
		kind, vars = "application", "Перем Объект, Ванесса, Контекст, КонтекстСохраняемый;\n"
	}
	texts := []base.ModuleText{{Text: vars + text}}
	ctx := base.NewModuleCtx(kind, "", texts, "", false)
	in.Texts = texts
	var out []qErr
	for _, e := range rt.ModuleCompileErrs(ctx, in) {
		out = append(out, qErr{line: e.Line - 1, text: e.Text})
	}
	return out
}

type codeRequest struct {
	RepositoryID string `json:"repository_id"`
	Code         string `json:"code"`
	Client       bool   `json:"client"` // код исполняет клиент (шаг Vanessa без «на сервере»)
}

// code – POST /code {repository_id, code, client}: {"errors": [...]} – пусто, если 1С выполнит код без ошибок метаданных.
// Без слота проверок: разбор кода – доли секунды, прогонов нет.
func (s *checkServer) code(w http.ResponseWriter, r *http.Request) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		checkReply(w, http.StatusUnauthorized, canon.O("error", "нужен токен"))
		return
	}
	var q codeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, codeMax))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || q.RepositoryID == "" {
		checkReply(w, http.StatusBadRequest, canon.O("error", "ожидается {repository_id, code}"))
		return
	}
	t0 := time.Now()
	rp, err := source.New(q.RepositoryID, false)
	if err != nil {
		checkReply(w, http.StatusBadGateway, canon.O("error", "конфигурация "+q.RepositoryID+": "+err.Error()))
		return
	}
	errs, err := safeCodeErrs(rp, q.Code, q.Client)
	if err != nil {
		checkReply(w, http.StatusInternalServerError, canon.O("error", err.Error()))
		return
	}
	list := make([]any, len(errs))
	for i, e := range errs {
		list[i] = e
	}
	fmt.Fprintf(os.Stderr, "engine check: /code %s, %d строк, ошибок %d, %.1f с\n", q.RepositoryID,
		strings.Count(q.Code, "\n")+1, len(errs), time.Since(t0).Seconds())
	checkReply(w, http.StatusOK, canon.O("errors", list, "commit", rp.Sha))
}

// safeCodeErrs – codeErrs без паники процесса: сбой разбора – ошибка запроса, сервис живёт.
func safeCodeErrs(rp *source.Repo, code string, client bool) (out []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("проверка кода прервана: %v", p)
		}
	}()
	return codeErrs(rp, code, client)
}

// checkCodeCLI – engine check code <конфигурация> <файл> [--client]: ошибки кода файла построчно, без них – «ошибок нет».
func checkCodeCLI(repo, path string, client bool) int {
	base.Ext = true
	data, err := os.ReadFile(path)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	rp, err := source.New(repo, false)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	errs, err := codeErrs(rp, string(data), client)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	if len(errs) == 0 {
		fmt.Println("ошибок нет")
		return 0
	}
	fmt.Println(strings.Join(errs, "\n"))
	return 1
}
