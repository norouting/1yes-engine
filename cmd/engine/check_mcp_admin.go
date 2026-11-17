// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Пределы и расход клиентского MCP исполнителя – для панели graph-builder (экран «Исполнитель MCP»):
// GET /mcp/admin – пределы, расход за сегодня и по дням, задания отчётов по конфигурациям; PUT /mcp/admin/limits –
// свои пределы конфигурации или возврат к общим. Ручки – под своим токеном ENGINE_MCP_ADMIN_TOKEN (пусто – ручек нет):
// MCP-токены клиентов и токен /check sdd-агента их не открывают; снаружи их нет – ingress пускает только /engine/mcp.
// Свои пределы и расход – <ENGINE_HOME>/check/mcp-limits.json и mcp-usage.json: перезапуск сервиса их не обнуляет.
// Сутки – по UTC (с 03:00 МСК), расход хранится mcpUsageDays дней.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	mcpUsageDays  = 90 // дней расхода в mcp-usage.json
	mcpAdminDays  = 30 // дней расхода в ответе панели
	mcpAdminJobs  = 30 // последних отчётов конфигурации в ответе панели
	mcpMaxDaily   = 100000
	mcpMaxOpen    = 20
	mcpLimitsFile = "mcp-limits.json"
	mcpUsageFile  = "mcp-usage.json"
)

// mcpLimits – пределы конфигурации: в сутки 0 – без предела; отчётов в работе – от 1.
type mcpLimits struct {
	Scenarios int `json:"scenarios"`
	Reports   int `json:"reports"`
	Open      int `json:"open"`
}

// mcpUsage – расход конфигурации за сутки.
type mcpUsage struct {
	Scenarios      int `json:"scenarios"`       // сценариев принято
	ScenarioErrors int `json:"scenario_errors"` // из них с ошибкой (нет объекта, сбой исполнения)
	Reports        int `json:"reports"`         // отчётов поставлено в очередь
	ReportsFailed  int `json:"reports_failed"`  // из них не собрано
	Refused        int `json:"refused"`         // отказов по пределу (в сутки или в работе)
}

// lim – пределы конфигурации: свои или общие; m.mu взят.
func (m *mcpServer) lim(repo string) mcpLimits {
	if l, ok := m.limits[repo]; ok {
		return l
	}
	return m.defaults
}

func (m *mcpServer) limitsOf(repo string) mcpLimits {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lim(repo)
}

func mcpDay(t time.Time) string { return t.UTC().Format("2006-01-02") }

// today – расход конфигурации за текущие сутки (заводит запись); m.mu взят. Новые сутки – старше mcpUsageDays долой.
func (m *mcpServer) today(repo string) *mcpUsage {
	d := mcpDay(time.Now())
	day := m.usage[d]
	if day == nil {
		day = map[string]*mcpUsage{}
		m.usage[d] = day
		old := mcpDay(time.Now().AddDate(0, 0, -mcpUsageDays))
		for k := range m.usage {
			if k < old {
				delete(m.usage, k)
			}
		}
	}
	u := day[repo]
	if u == nil {
		u = &mcpUsage{}
		day[repo] = u
	}
	return u
}

// count – правка расхода конфигурации за сегодня.
func (m *mcpServer) count(repo string, f func(*mcpUsage)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(m.today(repo))
	m.saveUsage()
}

// writeState – файл состояния целиком через переименование; m.mu взят.
func (m *mcpServer) writeState(name string, v any) {
	if m.state == "" {
		return
	}
	b, _ := json.Marshal(v)
	p := filepath.Join(m.state, name)
	err := os.WriteFile(p+".tmp", b, 0o640)
	if err == nil {
		err = os.Rename(p+".tmp", p)
	}
	if err != nil {
		log.Printf("mcp: %s не записан: %v", name, err)
	}
}

func (m *mcpServer) saveUsage()  { m.writeState(mcpUsageFile, m.usage) }
func (m *mcpServer) saveLimits() { m.writeState(mcpLimitsFile, m.limits) }

// loadState – свои пределы и расход с диска; нет файла – пусто, битый – в журнал и пусто (пределы – общие).
func (m *mcpServer) loadState() {
	if m.state == "" {
		return
	}
	for name, v := range map[string]any{mcpLimitsFile: &m.limits, mcpUsageFile: &m.usage} {
		b, err := os.ReadFile(filepath.Join(m.state, name))
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil && !os.IsNotExist(err) {
			log.Printf("mcp: %s не прочитан: %v", name, err)
		}
	}
	if m.limits == nil {
		m.limits = map[string]mcpLimits{}
	}
	if m.usage == nil {
		m.usage = map[string]map[string]*mcpUsage{}
	}
}

func (s *checkServer) mcpAdminAuth(w http.ResponseWriter, r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.mcp.admin)) != 1 {
		mcpAdminReply(w, http.StatusUnauthorized, map[string]any{"error": "нужен токен панели"})
		return false
	}
	return true
}

func mcpAdminReply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// enabled – исполнитель включён конфигурации.
func (m *mcpServer) enabled(repo string) bool { return m.repos["*"] || m.repos[repo] }

// mcpAdmin – GET /mcp/admin: по конфигурациям (включённым и тем, у кого есть расход, свои пределы или отчёты) –
// пределы, расход за сегодня и за mcpAdminDays дней, отчётов в работе и последние отчёты.
func (s *checkServer) mcpAdmin(w http.ResponseWriter, r *http.Request) {
	if !s.mcpAdminAuth(w, r) {
		return
	}
	m := s.mcp
	m.mu.Lock()
	defer m.mu.Unlock()
	names := map[string]bool{}
	for name := range m.repos {
		if name != "*" {
			names[name] = true
		}
	}
	for name := range m.limits {
		names[name] = true
	}
	for _, day := range m.usage {
		for name := range day {
			names[name] = true
		}
	}
	for _, j := range m.jobs {
		names[j.Repo] = true
	}
	days := make([]string, 0, len(m.usage))
	for d := range m.usage {
		days = append(days, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	if len(days) > mcpAdminDays {
		days = days[:mcpAdminDays]
	}
	today := mcpDay(time.Now())
	var repos []map[string]any
	for _, name := range sortedKeys(names) {
		cur := mcpUsage{}
		if u := m.usage[today][name]; u != nil {
			cur = *u
		}
		hist := []map[string]any{}
		for _, d := range days {
			if u := m.usage[d][name]; u != nil {
				hist = append(hist, map[string]any{"day": d, "usage": u})
			}
		}
		var jobs []*mcpJob
		for _, j := range m.jobs {
			if j.Repo == name {
				jobs = append(jobs, j)
			}
		}
		sort.Slice(jobs, func(a, b int) bool { return jobs[a].Created.After(jobs[b].Created) })
		jobs = jobs[:min(len(jobs), mcpAdminJobs)]
		reports := []map[string]any{}
		for _, j := range jobs {
			reports = append(reports, map[string]any{"id": j.ID, "object": j.Object, "branch": j.Branch,
				"files": len(j.Files), "token": j.Who, "state": j.State, "error": j.Error, "created": j.Created,
				"started": mcpTime(j.Started), "finished": mcpTime(j.Finished)})
		}
		_, own := m.limits[name]
		repos = append(repos, map[string]any{"repository_id": name, "enabled": m.enabled(name),
			"limits": m.lim(name), "custom": own, "today": cur, "open": m.openN(name), "days": hist,
			"reports": reports})
	}
	mcpAdminReply(w, http.StatusOK, map[string]any{"defaults": m.defaults, "day": today, "repos": repos})
}

// mcpAdminLimits – PUT /mcp/admin/limits {repository_id, limits}: свои пределы конфигурации; limits null – общие.
func (s *checkServer) mcpAdminLimits(w http.ResponseWriter, r *http.Request) {
	if !s.mcpAdminAuth(w, r) {
		return
	}
	var q struct {
		Repo   string     `json:"repository_id"`
		Limits *mcpLimits `json:"limits"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		mcpAdminReply(w, http.StatusBadRequest, map[string]any{"error": "запрос не разобран: " + err.Error()})
		return
	}
	m := s.mcp
	if !m.enabled(q.Repo) {
		mcpAdminReply(w, http.StatusBadRequest, map[string]any{"error": "исполнитель для конфигурации " + q.Repo +
			" не включён"})
		return
	}
	if l := q.Limits; l != nil && (l.Scenarios < 0 || l.Scenarios > mcpMaxDaily || l.Reports < 0 ||
		l.Reports > mcpMaxDaily || l.Open < 1 || l.Open > mcpMaxOpen) {
		mcpAdminReply(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("пределы: в сутки – от 0 (без "+
			"предела) до %d, отчётов в работе – от 1 до %d", mcpMaxDaily, mcpMaxOpen)})
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if q.Limits == nil {
		delete(m.limits, q.Repo)
	} else {
		m.limits[q.Repo] = *q.Limits
	}
	m.saveLimits()
	_, own := m.limits[q.Repo]
	log.Printf("mcp: пределы %s – %+v (свои: %v)", q.Repo, m.lim(q.Repo), own)
	mcpAdminReply(w, http.StatusOK, map[string]any{"repository_id": q.Repo, "limits": m.lim(q.Repo), "custom": own})
}

// mcpTime – время для ответа панели: нулевое (ещё не было) – null.
func mcpTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
