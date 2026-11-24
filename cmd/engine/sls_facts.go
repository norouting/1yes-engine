// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// POST /facts сервиса engine sls – карточка статических фактов объекта 1С (кто заполняет поле, проверки, движения)
// по снимкам X-Engine-Config / engine_config или по упакованному пакету repository_id.
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/facts"
	"github.com/1yes-pro/engine/internal/py"
)

type slsFactsRequest struct {
	RepositoryID string      `json:"repository_id"`
	Object       string      `json:"object"`
	Query        string      `json:"query"`
	Kind         string      `json:"kind"`
	Offset       int         `json:"offset"`
	Limit        int         `json:"limit"`
	EngineConfig *snapConfig `json:"engine_config"`
}

func (s *checkServer) slsFacts(w http.ResponseWriter, r *http.Request) {
	t0 := time.Now()
	var q slsFactsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxBody)).Decode(&q); err != nil {
		s.cfgFail(w, http.StatusBadRequest, "тело – JSON: "+err.Error())
		return
	}
	object, err := facts.CanonicalObject(q.Object)
	if err != nil {
		s.cfgFail(w, http.StatusBadRequest, err.Error())
		return
	}

	header := r.Header.Get(snapConfigHeader)
	if (header != "" || q.EngineConfig != nil) && s.snap != nil {
		s.snap.serveFacts(w, header, &q, object, t0)
		return
	}
	if !slsID(q.RepositoryID) {
		s.cfgFail(w, http.StatusBadRequest, "repository_id – id конфигурации из repo-config")
		return
	}
	sha, down, unpack, ok := s.slsEnsure(w, q.RepositoryID)
	if !ok {
		return
	}
	st, err := s.sls.store(q.RepositoryID)
	if err != nil {
		s.cfgFail(w, http.StatusServiceUnavailable, "хранилище не открыто: "+err.Error())
		return
	}
	paths := slices.Sorted(maps.Keys(st.byPath))
	card, err := facts.Collect(object, paths, func(path string) ([]byte, error) {
		b, exists, err := st.file(path)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("нет файла %s", path)
		}
		return b, nil
	})
	if err != nil {
		s.cfgFail(w, http.StatusBadGateway, "факты: "+err.Error())
		return
	}
	replyFacts(w, card, sha, q, t0, down, unpack)
}

func (a *snapshotAPI) serveFacts(w http.ResponseWriter, header string, q *slsFactsRequest, object string, t0 time.Time) {
	var cfg snapConfig
	switch {
	case header != "" && q.EngineConfig != nil:
		http.Error(w, snapConfigHeader+" и engine_config – что-то одно", 400)
		return
	case q.EngineConfig != nil:
		cfg = *q.EngineConfig
	default:
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(header, "="))
		if err == nil {
			err = json.Unmarshal(b, &cfg)
		}
		if err != nil {
			http.Error(w, snapConfigHeader+" – JSON в base64url: "+fmt.Sprint(err), 400)
			return
		}
	}
	switch {
	case !slsID(cfg.ID):
		http.Error(w, "id снимков – строчные латиница, цифры и «-»", 400)
		return
	case q.RepositoryID != "" && q.RepositoryID != cfg.ID:
		http.Error(w, "repository_id тела и id снимков различаются", 400)
		return
	}
	if t, err := time.Parse(time.RFC3339, cfg.Expires); cfg.Expires != "" && (err != nil || time.Now().After(t)) {
		http.Error(w, "ссылки снимков истекли (expires)", 400)
		return
	}
	layers := cfg.Layers
	version := cfg.Version
	if len(cfg.Snapshots) > 0 {
		for _, sn := range cfg.Snapshots {
			if sn.Role == "version" {
				layers, version = sn.Layers, sn.Version
				break
			}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.views) > 3 {
		a.clear()
	}
	top, err := a.register(cfg.ID, layers)
	if err == nil && version != "" && version != top.Version {
		err = fmt.Errorf("version %.12s – не верхний слой цепочки %.12s", version, top.Version)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	lv, err := a.load(top, map[snapshotRef]bool{}, false)
	if err != nil {
		a.fail(w, cfg.ID, err)
		return
	}
	paths := make([]string, 0, len(lv.tree))
	for p, entry := range lv.tree {
		mode, _, _ := snapSplitEntry(entry)
		if mode != snapModeLink {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	card, err := facts.Collect(object, paths, func(path string) ([]byte, error) {
		b, exists, err := lv.store.file(path)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("нет файла %s", path)
		}
		return b, nil
	})
	if err != nil {
		a.fail(w, cfg.ID, err)
		return
	}
	replyFacts(w, card, top.Version, *q, t0, 0, 0)
}

func replyFacts(w http.ResponseWriter, card facts.Card, snapshot string, q slsFactsRequest, t0 time.Time, down, unpack time.Duration) {
	items := card.Facts
	if kind := strings.TrimSpace(q.Kind); kind != "" {
		filtered := make([]facts.Fact, 0, len(items))
		for _, f := range items {
			if strings.EqualFold(f.Kind, kind) {
				filtered = append(filtered, f)
			}
		}
		items = filtered
	}
	if query := py.Lower(strings.TrimSpace(q.Query)); query != "" {
		filtered := make([]facts.Fact, 0, len(items))
		for _, f := range items {
			hay := py.Lower(strings.Join([]string{f.Field, f.Procedure, f.Value, f.Path, strings.Join(f.Conditions, " ")}, " "))
			if strings.Contains(hay, query) {
				filtered = append(filtered, f)
			}
		}
		items = filtered
	}
	total := len(items)
	offset := max(q.Offset, 0)
	if offset > total {
		offset = total
	}
	limit := q.Limit
	if limit <= 0 {
		limit = total
	}
	end := min(offset+limit, total)
	page := items[offset:end]
	var nextOffset any
	if end < total {
		nextOffset = end
	}
	if page == nil {
		page = []facts.Fact{}
	}
	payload := map[string]any{
		"object":       card.Object,
		"snapshot":     snapshot,
		"facts":        page,
		"total":        total,
		"offset":       offset,
		"next_offset":  nextOffset,
		"warnings":     card.Warnings,
		"seconds":      slsSec(time.Since(t0)),
		"download_sec": slsSec(down),
		"unpack_sec":   slsSec(unpack),
	}
	b, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "json: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}
