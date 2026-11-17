// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы клиента v1 (только Go, base.Ext; список – conform/EXT.md): общий вид запроса мастера (forms,
// target.kind form) и 1Yes.Flow (viz, target.kind flow) – строка, id, конфигурация. В запросе нет значений базы – только
// что прочитать; now – чем подменено сейчас.
package meta

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var reCfgName = pyre.MustCompile(`<Properties>\s*<Name>([^<]*)</Name>`, 0)

// RequestRow – строка запроса: key – ключ профиля, под которым значение вернётся; read nil – персональные данные (не
// читать, только подпись); kind – вид значения (bool, enum, num, str, date, ref, records, rows); where – где значение
// влияет; now – чем подменено сейчас (value) и откуда (source).
func RequestRow(key string, read any, section, label, kind string, where, value any, now string) *py.Dict[string, any] {
	r := py.NewDict[string, any]()
	r.Set("key", key)
	if read != nil {
		r.Set("read", read)
	}
	r.Set("section", section)
	r.Set("label", label)
	r.Set("type", kind)
	r.Set("where", where)
	n := py.NewDict[string, any]()
	n.Set("value", value)
	n.Set("source", now)
	r.Set("now", n)
	return r
}

// RequestID – id запроса: sha256 канонического JSON строк без now (строки – по ключу, ключи словарей – по алфавиту):
// одинаковый запрос – одинаковый id, чем бы ни было подменено сейчас и в каком бы порядке ни шли строки.
func RequestID(rows []canon.Obj) string {
	bare := make([]any, 0, len(rows))
	for _, r := range rows {
		o := make(canon.Obj, 0, len(r))
		for _, kv := range r {
			if kv.K != "now" {
				o = append(o, kv)
			}
		}
		bare = append(bare, o)
	}
	slices.SortStableFunc(bare, func(a, b any) int {
		ka, _ := a.(canon.Obj).Get("key")
		kb, _ := b.(canon.Obj).Get("key")
		return strings.Compare(canon.PyStr(ka), canon.PyStr(kb))
	})
	h := sha256.Sum256(canon.PyDumps(bare, true))
	return hex.EncodeToString(h[:])
}

// ReqOpts – запрос данных сверх строк объекта (тело запроса): AllOptions – all_options: true, в профиле компании нет ни
// одной опции – строки всех функциональных опций конфигурации (О6); Keys – base_data.keys, ключи профиля компании,
// значения которых уже прочитаны из базы: строка опции с таким ключом – обновление (refresh, О7).
type ReqOpts struct {
	AllOptions bool
	Keys       map[string]bool
}

// ReqOptsOf – all_options и base_data.keys тела запроса (значения JSON: true, список строк); ключей нет – пусто.
func ReqOptsOf(allOptions, keys any) ReqOpts {
	o := ReqOpts{Keys: map[string]bool{}}
	o.AllOptions, _ = allOptions.(bool)
	if l, ok := keys.([]any); ok {
		for _, k := range l {
			if s, ok := k.(string); ok {
				o.Keys[s] = true
			}
		}
	}
	return o
}

// OptionNames – все функциональные опции конфигурации и расширений по порядку Configuration.xml (как
// Метаданные.ФункциональныеОпции у коннектора 1Yes), без повторов; выгрузка не прочитана – пусто.
func OptionNames(repo *source.Repo) []string {
	xml, ok, err := repo.Read("Configuration.xml", "")
	if err != nil || !ok {
		return nil
	}
	texts := []string{xml}
	if ext, err := repo.InExt("Configuration.xml"); err == nil {
		for _, e := range ext {
			texts = append(texts, e.Text)
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range texts {
		for _, m := range reCfgFO.FindAllGroups(t) {
			if n := py.Strip(m[0]); n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

var reCfgFO = pyre.MustCompile(`<FunctionalOption>([^<]+)</FunctionalOption>`, 0)

// OptionRow – строка запроса функциональной опции name («fo:<Опция>», раздел «Функциональные опции», да/нет): where –
// где опция меняет объект (пусто – не меняет), value и now – чем подменено сейчас; refresh – значение из базы у профиля
// компании уже есть (ключ в base_data.keys): строка – обновление прочитанного раньше.
func OptionRow(name, label string, where, value any, now string, refresh bool) *py.Dict[string, any] {
	r := RequestRow("fo:"+name, readFo(name), SectionOptions, label, "bool", where, value, now)
	if refresh {
		r.Set("refresh", true)
	}
	return r
}

func readFo(name string) *py.Dict[string, any] {
	d := py.NewDict[string, any]()
	d.Set("kind", "fo")
	d.Set("name", name)
	return d
}

// AllOptionRows – строки всех функциональных опций конфигурации (О6), ключей которых в запросе нет (has): where пусто
// (на объект не влияет), now – значение профиля конфигурации (templatize), иначе «не задана»; label – подпись опции по
// имени, refresh – как у OptionRow.
func AllOptionRows(repo *source.Repo, has func(key string) bool, label func(name string) string,
	refresh func(key string) bool) []*py.Dict[string, any] {
	vals := foValues(repo)
	var out []*py.Dict[string, any]
	for _, n := range OptionNames(repo) {
		k := "fo:" + n
		if has(k) {
			continue
		}
		value, now := optionNow(vals, n)
		out = append(out, OptionRow(n, label(n), []any{}, value, now, refresh(k)))
	}
	return out
}

// OptionNow – чем подменена опция name сейчас: значение профиля конфигурации (templatize) – «profile», нет –
// «не задана».
func OptionNow(repo *source.Repo, name string) (any, string) { return optionNow(foValues(repo), name) }

// foValues – значения опций профиля конфигурации; templatize не ответил – nil.
func foValues(repo *source.Repo) *py.Dict[string, any] {
	if v, err := repo.FOValues(); err == nil && v != nil {
		return v.Values
	}
	return nil
}

func optionNow(vals *py.Dict[string, any], name string) (any, string) {
	if vals != nil {
		if x, ok := vals.Get(name); ok {
			if b, isB := x.(bool); isB {
				return b, "profile"
			}
		}
	}
	return nil, "не задана"
}

// Request – запрос данных v1 {v, id, repo, config: {name, version}, target, rows}: rows – строки в виде слоя,
// canonRows – они же в каноническом виде (для id); имя и версия конфигурации – из выгрузки repo ("" – не прочитаны).
func Request(repo *source.Repo, repoName string, target, rows any, canonRows []canon.Obj) *py.Dict[string, any] {
	name := ""
	if xml, ok, err := repo.Read("Configuration.xml", ""); err == nil && ok {
		if m := reCfgName.Search(xml); m != nil {
			name = m.Group(1)
		}
	}
	version, err := repo.ConfigVersion()
	if err != nil {
		version = ""
	}
	cfg := py.NewDict[string, any]()
	cfg.Set("name", name)
	cfg.Set("version", version)
	out := py.NewDict[string, any]()
	out.Set("v", int64(1))
	out.Set("id", RequestID(canonRows))
	out.Set("repo", repoName)
	out.Set("config", cfg)
	out.Set("target", target)
	out.Set("rows", rows)
	return out
}
