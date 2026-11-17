// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Исключение в фактах – текст и процедура, где оно поднято («Модуль.Процедура»): правка, которая переименовала
// процедуру (опечатка в имени, «ОбработатьЗадачу» → «ВыполнитьЗадачу» вместе с вызовами), давала два изменения на одно
// и то же исключение – «в Модуль.Старое: да → нет» и «в Модуль.Новое: нет → да», хотя пользователь видит ту же ошибку
// на том же шаге. Здесь такая пара – не изменение: этап, текст и значение те же, модуль тот же, старого имени нет в
// модуле после правки, нового – до неё. Перенос проверки в другую процедуру, которая была и до правки, – по-прежнему
// два изменения. Пара бывает и в разных прогонах (вызов напрямую старой процедуры – до правки, новой – после): такое
// изменение помечено «процедура только на своей стороне» (extOnlyKey), и отчёт склеивает пару по всем прогонам.

// extFactsSide – сторона прогона у фактов: репо, где читать модуль места исключения.
type extFactsSide struct {
	repo *source.Repo
}

// extOnlyKey – ключ изменения: исключение поднято в процедуре, которой нет в том же модуле на другой стороне.
const extOnlyKey = "ext_only"

// extRaiseSrc – модуль, где поднято исключение, на стороне прогона.
type extRaiseSrc struct {
	repo *source.Repo
	path string
}

// extRaiseAt – факт исключения key поднят в процедуре p журнала: запомнить её модуль.
func (r *factsRun) extRaiseAt(key []any, p int) {
	if f := r.out.Get(key); f != nil {
		if path, ok := r.b.Path(p); ok {
			f.extSrc = &extRaiseSrc{r.b.Repo, path}
		}
	}
}

// extRenamedRaise – изменения без пар «исключение в переименованной процедуре» (a, b – факты до и после).
func extRenamedRaise(changes []any, a, b *Facts) []any {
	type side struct {
		i          int
		mod, proc  string
		stage, txt string
		v          string
		src        *extRaiseSrc
	}
	var gone, came []side
	for i, c := range changes {
		if !pyEq(mustGet(c, "kind"), "исключение") {
			continue
		}
		key := list(mustGet(c, "key")) // этап, текст, место
		w := pstr(key[2])
		dot := strings.LastIndexByte(w, '.')
		if dot < 0 {
			continue
		}
		s := side{i: i, mod: w[:dot], proc: py.Lower(w[dot+1:]), stage: pstr(key[0]), txt: pstr(key[1])}
		full := append([]any{"исключение"}, key...)
		switch va, vb := pstr(mustGet(c, "a")), pstr(mustGet(c, "b")); {
		case vb == "нет" && va != "нет":
			if f := a.Get(full); f != nil && f.extSrc != nil {
				s.v, s.src = va, f.extSrc
				gone = append(gone, s)
			}
		case va == "нет" && vb != "нет":
			if f := b.Get(full); f != nil && f.extSrc != nil {
				s.v, s.src = vb, f.extSrc
				came = append(came, s)
			}
		}
	}
	if len(gone) == 0 && len(came) == 0 {
		return changes
	}
	procs := map[extRaiseSrc]map[string]bool{} // процедуры модуля на стороне
	has := func(src extRaiseSrc, proc string) bool {
		m, ok := procs[src]
		if !ok {
			m = map[string]bool{}
			if text, ok := extReadText(src.repo, src.path); ok {
				for _, p := range wModule(text).Procs {
					m[p.Key] = true
				}
			}
			procs[src] = m
		}
		return m[proc]
	}
	drop := map[int]bool{}
	for _, g := range gone {
		for _, c := range came {
			if drop[c.i] || g.mod != c.mod || g.proc == c.proc || g.stage != c.stage || g.txt != c.txt ||
				g.v != c.v || g.src.path != c.src.path {
				continue
			}
			before, after := *g.src, extRaiseSrc{c.src.repo, g.src.path}
			if has(before, g.proc) && !has(before, c.proc) && has(after, c.proc) && !has(after, g.proc) {
				drop[g.i], drop[c.i] = true, true
				break
			}
		}
	}
	// оставшиеся: процедура места только на своей стороне – пометка для склейки пары по прогонам (extRenamedObs)
	for _, xs := range []struct {
		sides []side
		other *Facts
	}{{gone, b}, {came, a}} {
		for _, s := range xs.sides {
			if drop[s.i] || xs.other.ext.repo == nil {
				continue
			}
			if has(*s.src, s.proc) && !has(extRaiseSrc{xs.other.ext.repo, s.src.path}, s.proc) {
				changes[s.i] = append(slices.Clone(changes[s.i].(canon.Obj)), canon.KV{K: extOnlyKey, V: true})
			}
		}
	}
	if len(drop) == 0 {
		return changes
	}
	out := make([]any, 0, len(changes)-len(drop))
	for i, c := range changes {
		if !drop[i] {
			out = append(out, c)
		}
	}
	return out
}

// extRenamedObs – наблюдения отчёта без пар «исключение в переименованной процедуре» из разных прогонов: тот же
// объект, этап, текст, модуль и значение, «было» у процедуры только до правки, «стало» – у процедуры только после.
func extRenamedObs(xs []*obs) []*obs {
	if !base.Ext {
		return xs
	}
	type one struct{ obj, stage, txt, mod, proc, v, full string }
	var gone, came []one
	for _, x := range xs {
		if !x.extOnly || x.kind != "исключение" || len(x.key) != 3 {
			continue
		}
		w := pstr(x.key[2])
		dot := strings.LastIndexByte(w, '.')
		if dot < 0 {
			continue
		}
		o := one{obj: py.Lower(x.obj), stage: pstr(x.key[0]), txt: pstr(x.key[1]), mod: w[:dot],
			proc: py.Lower(w[dot+1:]), full: x.obj + "\x00" + fullKey(x.kind, x.key)}
		switch {
		case pyEq(x.b, "нет") && !pyEq(x.a, "нет"):
			o.v = pstr(x.a)
			gone = append(gone, o)
		case pyEq(x.a, "нет") && !pyEq(x.b, "нет"):
			o.v = pstr(x.b)
			came = append(came, o)
		}
	}
	drop := map[string]bool{}
	for _, g := range gone {
		for _, c := range came {
			if g.obj == c.obj && g.stage == c.stage && g.txt == c.txt && g.mod == c.mod && g.proc != c.proc &&
				g.v == c.v {
				drop[g.full], drop[c.full] = true, true
			}
		}
	}
	if len(drop) == 0 {
		return xs
	}
	var out []*obs
	for _, x := range xs {
		if !drop[x.obj+"\x00"+fullKey(x.kind, x.key)] {
			out = append(out, x)
		}
	}
	return out
}
