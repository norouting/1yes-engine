// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Package mcpauth – проверка MCP-токена тем же graph-builder, что у templatize и прочих MCP-серверов
// (POST <ValidateURL>?env=<Env> {"token"}): действует ли токен и какие репозитории открывает. Ответ – в кеше на TTL по
// sha256 токена: проверка не ходит в graph-builder на каждый вызов инструмента.
package mcpauth

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Auth struct {
	ValidateURL, Env string
	TTL              time.Duration
	Client           *http.Client

	mu    sync.Mutex
	cache map[string]access
}

type access struct {
	all     bool
	repos   map[string]bool
	expires time.Time
}

// Key – sha256 токена (hex): им токен называют в журнале и кеше, сам токен нигде не хранится.
func Key(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Allowed – токен действует и открывает репозиторий repo; ошибка – graph-builder недоступен или ответил не по делу.
func (a *Auth) Allowed(token, repo string) (bool, error) {
	key := Key(token)
	a.mu.Lock()
	acc, ok := a.cache[key]
	a.mu.Unlock()
	if !ok || time.Now().After(acc.expires) {
		body, _ := json.Marshal(map[string]string{"token": token})
		resp, err := a.Client.Post(a.ValidateURL+"?env="+a.Env, "application/json", bytes.NewReader(body))
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			return false, nil
		}
		if resp.StatusCode != http.StatusOK {
			return false, fmt.Errorf("проверка токена: %d", resp.StatusCode)
		}
		var v struct {
			Access struct {
				AllGraphs bool     `json:"all_graphs"`
				Repos     []string `json:"repository_ids"`
				Vendor    []string `json:"vendor_repository_ids"`
				Custom    []string `json:"custom_repository_ids"`
			} `json:"access"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
			return false, err
		}
		acc = access{all: v.Access.AllGraphs, repos: map[string]bool{}, expires: time.Now().Add(a.TTL)}
		for _, l := range [][]string{v.Access.Repos, v.Access.Vendor, v.Access.Custom} {
			for _, r := range l {
				acc.repos[r] = true
			}
		}
		a.mu.Lock()
		if a.cache == nil {
			a.cache = map[string]access{}
		}
		a.cache[key] = acc
		a.mu.Unlock()
	}
	return acc.all || acc.repos["*"] || acc.repos[repo], nil
}
