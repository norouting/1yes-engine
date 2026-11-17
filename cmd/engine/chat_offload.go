// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine chat serve и engine sls) run_scenario чата – в engine sls, когда машина занята. engine chat serve
// (ENGINE_OFFLOAD_PACKS – файл {конфигурация: коммит её пакета}, как у check serve; ENGINE_CHAT_OFFLOAD_URL – /brief
// engine sls с тем же base.Ext, что у чата; токен – ENGINE_SHARD_TOKEN_FILE) перед прогоном смотрит свободные ядра
// машины: меньше ENGINE_OFFLOAD_FREE (2; /proc/stat за 10 с) – прогон уходит в engine sls (POST /brief: объект страницы,
// аргументы инструмента, значения опций и профиль графа чата) на коммите графа. Пакета нет, он на другом коммите, ответ
// не 200 – прогон здесь, как прежде. Ответ – тот же журнал этапов (chat.Scenario на пакете со значениями графа).
package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/chat"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// slsBriefRequest – run_scenario чата для engine sls: пакет – на коммите графа чата, значения опций и профиль – его
// графа; ext – base.Ext чата (у экземпляра другой – отказ: журнал разошёлся бы с прогоном в чате).
type slsBriefRequest struct {
	RepositoryID string        `json:"repository_id"`
	Commit       string        `json:"commit"`
	Offload      *checkOffload `json:"offload"`
	Object       string        `json:"object"`
	Args         string        `json:"args"`
	Ext          bool          `json:"ext"`
}

// slsBrief – POST /brief engine sls: run_scenario чата на пакете.
func (s *checkServer) slsBrief(w http.ResponseWriter, r *http.Request) {
	if !s.slsSameBuild(w, r) {
		return
	}
	var q slsBriefRequest
	var body io.Reader = http.MaxBytesReader(w, r.Body, checkMaxBody)
	if r.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(body)
		if err != nil {
			s.cfgFail(w, http.StatusBadRequest, "запрос не разобран: "+err.Error())
			return
		}
		body = io.LimitReader(z, checkMaxBody*4)
	}
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		s.cfgFail(w, http.StatusBadRequest, "запрос не разобран: "+err.Error())
		return
	}
	if !slsID(q.RepositoryID) || q.Offload == nil {
		s.cfgFail(w, http.StatusBadRequest, "нужны repository_id из repo-config и offload {graph}")
		return
	}
	var msg string
	if q.Offload.fo, q.Offload.prof, msg = graphAnswers(q.Offload.Graph, "offload.graph"); msg != "" {
		s.cfgFail(w, http.StatusBadRequest, msg)
		return
	}
	if q.Ext != base.Ext {
		s.cfgFail(w, http.StatusConflict, fmt.Sprintf("engine sls: base.Ext экземпляра %v, у чата %v", base.Ext, q.Ext))
		return
	}
	sha, _, _, ok := s.slsEnsure(w, q.RepositoryID)
	if !ok {
		return
	}
	if q.Commit != sha {
		s.cfgFail(w, http.StatusConflict, fmt.Sprintf("пакет %s – на коммите %.12s, а не %.12s", q.RepositoryID, sha,
			q.Commit))
		return
	}
	select {
	case s.parallel <- struct{}{}:
	case <-r.Context().Done():
		return
	case <-time.After(checkWait):
		s.cfgFail(w, http.StatusServiceUnavailable, "исполнитель занят, повтори позже")
		return
	}
	defer func() {
		s.trim()
		<-s.parallel
	}()
	t0 := time.Now()
	out, err := s.slsBriefRun(&q)
	took := time.Since(t0).Seconds()
	log.Printf("brief %s %s %.1f с ошибка=%v", q.RepositoryID, q.Object, took, err)
	if err != nil {
		s.cfgFail(w, http.StatusUnprocessableEntity, checkErr(err))
		return
	}
	reply := canon.O("markdown", out, "took", took)
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		checkReply(w, http.StatusOK, reply)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(http.StatusOK)
	z := gzip.NewWriter(w)
	_, _ = z.Write(canon.PyDumps(reply, false))
	_ = z.Close()
}

// slsBriefRun – chat.Scenario на пакете со значениями опций и профилем графа чата.
func (s *checkServer) slsBriefRun(q *slsBriefRequest) (out string, err error) {
	s.running.RLock()
	defer s.running.RUnlock()
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("исполнитель упал: %v", e)
		}
	}()
	repo, err := s.open(q.RepositoryID, q.Commit, false)
	if err != nil {
		return "", err
	}
	return chat.Scenario(repo.WithAnswers(q.Offload.fo, q.Offload.prof), q.Object, q.Args)
}

// newChatOffload – chat.Env.Offload из окружения (ENGINE_OFFLOAD_PACKS, ENGINE_CHAT_OFFLOAD_URL,
// ENGINE_SHARD_TOKEN_FILE, ENGINE_OFFLOAD_FREE); без файла пакетов или адреса – nil (всё здесь).
func newChatOffload() func(rp *source.Repo, object, args string) (string, bool) {
	path, url := os.Getenv("ENGINE_OFFLOAD_PACKS"), os.Getenv("ENGINE_CHAT_OFFLOAD_URL")
	if path == "" || url == "" {
		return nil
	}
	c := &shardConf{token: os.Getenv("ENGINE_SHARD_TOKEN_FILE"), client: &http.Client{Timeout: 3 * time.Minute}}
	packs := &offloadPacks{path: path}
	cpu := newCPUFree("/proc/stat", 2*time.Second, 5)
	free := 2.0
	if f, err := strconv.ParseFloat(os.Getenv("ENGINE_OFFLOAD_FREE"), 64); err == nil {
		free = f
	}
	log.Printf("engine chat: свободных ядер меньше %.1f – run_scenario конфигураций с пакетом (%s) в engine sls %s",
		free, path, url)
	return func(rp *source.Repo, object, args string) (string, bool) {
		f := cpu.free()
		if f >= free || packs.get()[rp.Name] != rp.Sha {
			return "", false
		}
		t0 := time.Now()
		out, err := chatOffloadSend(c, url, rp, object, args)
		if err != nil {
			log.Printf("chat: свободных ядер %.1f, %s run_scenario в engine sls не вышел – здесь: %v", f, rp.Name, err)
			return "", false
		}
		log.Printf("chat: свободных ядер %.1f, %s run_scenario – в engine sls за %.1f с", f, rp.Name,
			time.Since(t0).Seconds())
		return out, true
	}
}

// chatOffloadSend – run_scenario чата на конфигурации rp – engine sls по адресу url: журнал этапов.
func chatOffloadSend(c *shardConf, url string, rp *source.Repo, object, args string) (string, error) {
	g, err := graphJSON(rp)
	if err != nil {
		return "", err
	}
	return chatBriefPost(c, url, rp.Name, rp.Sha, g, object, args)
}

// chatBriefPost – POST /brief engine sls: конфигурация id на коммите sha, значения опций и профиль графа graph.
func chatBriefPost(c *shardConf, url, id, sha string, graph json.RawMessage, object, args string) (string, error) {
	m := map[string]json.RawMessage{}
	var err error
	if m["offload"], err = json.Marshal(map[string]json.RawMessage{"graph": graph}); err != nil {
		return "", err
	}
	for k, v := range map[string]any{"repository_id": id, "commit": sha, "object": object, "args": args,
		"ext": base.Ext} {
		if m[k], err = json.Marshal(v); err != nil {
			return "", err
		}
	}
	code, b, _, err := c.send(url, m)
	if err != nil {
		return "", err
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %.300s", code, b)
	}
	var r struct {
		Markdown *string `json:"markdown"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Markdown == nil {
		return "", errors.New("ответ без markdown: " + string(b[:min(len(b), 300)]))
	}
	return *r.Markdown, nil
}
