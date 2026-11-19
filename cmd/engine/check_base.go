// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go: engine check, base.Ext) Входы прогонов, которые может сказать база клиента: константы и параметры сеанса,
// которые прочитали прогоны отчёта, а ни данные сценария, ни профиль базы их не дали, – в ответ base_inputs; вызывающий
// спрашивает их у базы через шлюз и шлёт в профиле следующих проверок (profile.const, profile.session). Только те, чьё
// значение исполнитель возьмёт и что не текст (flows.ExtBaseAsk): пароли и ключи из базы не просим.
package main

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
)

// baseInputs – константы и параметры сеанса, прочитанные прогонами (имя – как в коде, ключ – в нижнем регистре);
// Post зовут прогоны параллельно.
type baseInputs struct {
	mu           sync.Mutex
	consts, sess map[string]string
	known        map[string]bool // «const:имя», «session:имя» – уже в профиле или данных сценария
	skip         map[string]bool // «const:имя», «session:имя» – не спрашивать (тип – flows.ExtBaseAsk)
}

// newBaseInputs – сборщик для запроса q: известное – профиль базы и константы данных сценария data.
func newBaseInputs(p *checkProfile, data canon.Obj) *baseInputs {
	b := &baseInputs{consts: map[string]string{}, sess: map[string]string{}, known: map[string]bool{},
		skip: map[string]bool{}}
	for _, kv := range p.consts {
		b.known["const:"+py.Lower(kv.K)] = true
	}
	for _, kv := range p.session {
		b.known["session:"+py.Lower(kv.K)] = true
	}
	for _, kv := range data {
		low := py.Lower(kv.K)
		for _, pre := range []string{"константы.", "constants."} {
			if n, ok := strings.CutPrefix(low, pre); ok {
				b.known["const:"+n] = true
			}
		}
	}
	return b
}

// Post – входы итога прогона (Run.Result["inputs"]): что поставил код, – не вход базы; тип – по метаданным Repo прогона.
func (b *baseInputs) Post(run *flows.Run) {
	in, _ := run.Result.Get("inputs")
	o, _ := in.(canon.Obj)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range []struct {
		list, kind string
		to         map[string]string
		types      func(*source.Repo, string) ([]string, error)
	}{{"consts", "const", b.consts, (*source.Repo).ConstantTypes},
		{"session", "session", b.sess, (*source.Repo).SessionParameterTypes}} {
		l, _ := o.Get(x.list)
		recs, _ := l.([]any)
		for _, r := range recs {
			rec, _ := r.(canon.Obj)
			key, _ := rec.Get("key")
			name, _ := rec.Get("name")
			k, _ := key.(string)
			n, _ := name.(string)
			id := x.kind + ":" + k
			if set, _ := rec.Get("set_by_code"); set == true || k == "" || n == "" || b.known[id] || b.skip[id] {
				continue
			}
			if _, ok := x.to[k]; ok {
				continue
			}
			if types, err := x.types(run.Repo, n); err != nil || !flows.ExtBaseAsk(types) {
				b.skip[id] = true
				continue
			}
			x.to[k] = n
		}
	}
}

// add – входы, которые прочитали прогоны помощника раздачи отчёта (его reply), – в свои.
func (b *baseInputs) add(o canon.Obj) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range []struct {
		list, kind string
		to         map[string]string
	}{{"const", "const", b.consts}, {"session", "session", b.sess}} {
		l, _ := o.Get(x.list)
		names, _ := l.([]any)
		for _, v := range names {
			n, _ := v.(string)
			k := py.Lower(n)
			if _, ok := x.to[k]; ok || n == "" || b.known[x.kind+":"+k] {
				continue
			}
			x.to[k] = n
		}
	}
}

// reply – {"const": [имена], "session": [имена]} по алфавиту ключа; nil – спрашивать нечего.
func (b *baseInputs) reply() canon.Obj {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.consts) == 0 && len(b.sess) == 0 {
		return nil
	}
	names := func(m map[string]string) []any {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		out := make([]any, len(keys))
		for i, k := range keys {
			out[i] = m[k]
		}
		return out
	}
	return canon.O("const", names(b.consts), "session", names(b.sess))
}

// withBaseInputs – (ручки /cfg/*, engine local) раздел в конце текста: константы и параметры сеанса, которые прогоны
// прочитали, а профиль базы их не дал, – их дочитывают в профиль; b == nil (профиля нет) или спрашивать нечего – как есть.
func withBaseInputs(text string, b *baseInputs) string {
	if b == nil {
		return text
	}
	r := b.reply()
	if r == nil {
		return text
	}
	var parts []string
	for _, x := range []struct{ key, what string }{{"const", "константы"}, {"session", "параметры сеанса"}} {
		v, _ := r.Get(x.key)
		names, _ := v.([]any)
		if len(names) == 0 {
			continue
		}
		s := make([]string, len(names))
		for i, n := range names {
			s[i], _ = n.(string)
		}
		parts = append(parts, x.what+" ("+strconv.Itoa(len(s))+"): "+strings.Join(s, ", "))
	}
	return strings.TrimRight(text, "\n") + "\n\n## Значения базы, которых не хватило\n" +
		"Прогоны их прочитали, а профиль базы их не дал – исполнитель шёл по обеим ветвям. Дочитайте их в профиль " +
		"(обработка «Подключение 1Yes»), и следующий прогон пойдёт на значениях базы.\n- " + strings.Join(parts, "\n- ") + "\n"
}
