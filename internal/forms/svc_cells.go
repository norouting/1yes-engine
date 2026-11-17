// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/cells_explain.py (prepare, part_captions, _read_parts; вызов модели и кеш ответа –
// internal/service)
package forms

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// bodyStr – body.get(k) or "" (строкой).
func bodyStr(body D, k string) string {
	if v := get(body, k); truthy(v) {
		return pyStr(v)
	}
	return ""
}

// bodyD – body.get(k) or {} | None (none=true): словарь запроса.
func bodyD(body D, k string, none bool) D {
	if d, ok := get(body, k).(D); ok && d != nil && d.Len() > 0 {
		return d
	}
	if none {
		return nil
	}
	return newD()
}

// CellsArgs – аргументы cells.run из тела запроса сервиса: repo, base, form, answers, element, cell, profile.
func CellsArgs(body D) (repo, base, form string, answers D, element, cell string, profile D) {
	cell = "0:0"
	if v := get(body, "cell"); truthy(v) {
		cell = pyStr(v)
	}
	return bodyStr(body, "repo"), bodyStr(body, "base"), bodyStr(body, "form"), bodyD(body, "answers", false),
		bodyStr(body, "element"), cell, bodyD(body, "profile", true)
}

// CellsPrepare – prepare: сборка в режиме ячеек и вход модели (под замком сборки сервиса) → (repo, out, system,
// user, chk); ошибка, текст макета или лист СКД – repo nil.
func CellsPrepare(body D) (*source.Repo, D, string, string, D) {
	repoName, base, form, answers, element, cell, profile := CellsArgs(body)
	out := CellsRun(repoName, base, form, answers, element, cell, profile, "")
	if truthy(get(out, "error")) || truthy(get(out, "static")) || truthy(get(out, "dcs")) {
		return nil, out, "", "", nil
	}
	out = with(out, "row", or(get(body, "row"), ""), "col", or(get(body, "col"), ""))
	box, ctx := CellsBuild(repoName, base, form, answers, profile, "")
	repo := CanvasRepo(repoName, false)
	system, user, chk := BriefInput(out, box, ctx, bodyStr(body, "title"), partCaptions(repo, box))
	return repo, out, system, user, chk
}

// partCaptions – part_captions: подписи настроек записей наборов, которые прочитал код формирования, как их
// показывает форма записи: {PartGeneric(ключ): {"title", "choices"}}. Считает сама форма владельца набора – раз на
// набор и коммит конфигурации, в кеше на диске (_cells/parts_<подпись>.json); форма не открылась – без подписей.
func partCaptions(repo *source.Repo, box *CellsBox) D {
	out := newD()
	wanted := py.NewDict[string, *orderedSet]()
	for _, x := range items(get(box.D, "settings")) {
		k := "records:" + pyStr(get(x, "obj"))
		need, ok := wanted.Get(k)
		if !ok {
			need = &orderedSet{in: map[string]bool{}}
			wanted.Set(k, need)
		}
		need.add(PartGeneric(idx(x, "key")))
	}
	for key, need := range wanted.All() {
		h := sha1.Sum([]byte(key))
		name := "_cells/parts_" + hex.EncodeToString(h[:])[:16] + ".json"
		p := filepath.Join(repo.Cache, filepath.FromSlash(name))
		got := newD()
		if b, err := os.ReadFile(p); err == nil {
			if v, err := canon.ParsePy(string(b)); err == nil {
				if d, ok := fromCanon(v).(D); ok {
					got = d
				}
			}
		}
		all := true
		for _, k := range need.xs {
			if !got.Has(k) {
				all = false
				break
			}
		}
		if !all {
			var tok any
			if box.Editors != nil {
				tok = get(box.Editors, key)
			}
			if fresh := readParts(tok); fresh.Len() > 0 {
				// чего форма записи не показывает – без подписи (null), чтобы не открывать её на каждое «кратко»
				upd := newD()
				for _, k := range need.xs {
					if !got.Has(k) {
						upd.Set(k, nil)
					}
				}
				for k, v := range fresh.All() {
					upd.Set(k, v)
				}
				for k, v := range upd.All() {
					got.Set(k, v)
				}
				if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
					_ = os.WriteFile(p, canon.PyDumps(toCanon(got), false), 0o644)
				}
			}
		}
		for k, v := range got.All() {
			if need.in[k] && truthy(v) {
				out.Set(k, v)
			}
		}
	}
	return out
}

type orderedSet struct {
	xs []string
	in map[string]bool
}

func (s *orderedSet) add(x string) {
	if !s.in[x] {
		s.in[x] = true
		s.xs = append(s.xs, x)
	}
}

// readParts – _read_parts: подписи частей набора у формы владельца (открыта здесь – здесь и закрыта) → {общий
// ключ: подпись}.
func readParts(token any) D {
	if !truthy(token) {
		return newD()
	}
	tok := pyStr(token)
	// та же форма уже открыта у аналитика – RecordsOpen отдаст её же: читать, но не закрывать
	mine := !SessionLive(tok)
	o := RecordsOpen(tok)
	if truthy(get(o, "error")) || !truthy(get(o, "sid")) {
		return newD()
	}
	sid := pyStr(idx(o, "sid"))
	var parts any
	func() {
		defer func() {
			if mine {
				RecordsClose(sid)
			}
		}()
		parts = or(get(RecordsParts(sid), "parts"), newD())
	}()
	out := newD()
	for _, k := range items(parts) {
		v := get(parts, pyStr(k))
		if !isD(v) {
			continue
		}
		out.Set(PartGeneric(k), newD("title", or(get(v, "title"), ""), "choices", or(get(v, "choices"), newL())))
	}
	return out
}
