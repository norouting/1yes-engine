// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package base

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// refState – образец своих тел пути, как в Python: ветвление копирует словарь loc сразу, become делит его (указатель
// на карту – тождество dict).
type refState struct {
	lay map[int64]*Body
	loc *map[int64]*Body
	log *Log
	tok int64
	rt  *Rt
}

func (s *refState) fork() *refState {
	if len(*s.loc) > LocMax {
		lay := maps.Clone(s.lay)
		maps.Copy(lay, *s.loc)
		m := map[int64]*Body{}
		s.lay, s.loc = lay, &m
	}
	m := maps.Clone(*s.loc)
	st := &refState{s.lay, &m, s.log, s.rt.NextTok(), s.rt}
	s.tok = s.rt.NextTok()
	return st
}

func (s *refState) r(c *Coll) *Body {
	if c.B.Tok == s.tok {
		return c.B
	}
	if x := (*s.loc)[c.UID]; x != nil {
		return x
	}
	if x := s.lay[c.UID]; x != nil {
		return x
	}
	return c.B
}

func (s *refState) w(c *Coll) *Body {
	if c.B.Tok == s.tok {
		return c.B
	}
	u := c.UID
	x := s.r(c)
	if x.Tok != s.tok {
		x = x.Clone(s.rt, s.tok)
		(*s.loc)[u] = x
		if lg := s.log; lg.Tok == s.tok {
			lg.UIDs = append(lg.UIDs, u)
		} else {
			s.log = NewLog(lg, []int64{u}, s.tok)
		}
	}
	return x
}

func (s *refState) become(o *refState) { s.lay, s.loc, s.log, s.tok = o.lay, o.loc, o.log, o.tok }

func refJoin(rt *Rt, a, b *refState) *refState {
	tok := rt.NextTok()
	keys, lca := Changed(a.log, b.log)
	loc := maps.Clone(*a.loc)
	if len(keys) == 0 {
		return &refState{a.lay, &loc, lca, tok, rt}
	}
	uids := slices.Sorted(maps.Keys(keys))
	for _, u := range uids {
		x, y := (*a.loc)[u], (*b.loc)[u]
		if x == nil {
			x = a.lay[u]
		}
		if y == nil {
			y = b.lay[u]
		}
		if x == nil {
			x = y.H.B
		} else if y == nil {
			y = x.H.B
		}
		if x != y {
			b := rt.Jb(x, y, tok, nil)
			if b.sd { // как у Python: у слитого тела – свой словарь сразу (без общего с x до записи)
				b.ownD()
			}
			loc[u] = b
		}
	}
	return &refState{a.lay, &loc, NewLog(lca, uids, tok), tok, rt}
}

func sameBody(t *testing.T, where string, x, y *Body) {
	t.Helper()
	if x.Tok != y.Tok || x.Partial != y.Partial || x.H.UID != y.H.UID {
		t.Fatalf("%s: тело tok %d/%d partial %d/%d", where, x.Tok, y.Tok, x.Partial, y.Partial)
	}
	px, py := x.P(), y.P()
	if !slices.Equal(px.Keys(), py.Keys()) {
		t.Fatalf("%s: ключи %v / %v", where, px.Keys(), py.Keys())
	}
	for k, e := range px.All() {
		f, _ := py.Get(k)
		if e.Name != f.Name || !Is(e.V, f.V) || e.Implicit != f.Implicit {
			t.Fatalf("%s: %s = %v / %v", where, k, e.V, f.V)
		}
	}
}

func sameLog(t *testing.T, where string, x, y *Log) {
	t.Helper()
	for ; x != nil || y != nil; x, y = x.Prev, y.Prev {
		if x == nil || y == nil || x.N != y.N || x.Tok != y.Tok || !slices.Equal(x.UIDs, y.UIDs) {
			t.Fatalf("%s: журнал записей разошёлся", where)
		}
	}
}

// TestStateCopyOnWrite – свои тела пути с копией при записи против образца Python (копия при ветвлении и слиянии):
// случайные ветвления, записи, become, слияния и заморозка слоя (LocMax) – тела, метки, журнал, состав lay и loc те же.
func TestStateCopyOnWrite(t *testing.T) {
	const ncoll = LocMax + 40
	rnd := rand.New(rand.NewPCG(7, 11))
	for round := range 30 {
		rt, rr := NewRt(), NewRt()
		tok, _ := rt.NextTok(), rr.NextTok()
		rt.Tok, rr.Tok = tok, tok
		news := []*State{rt.NewState(nil, nil, rt.NewVars(nil), nil, nil, map[int64]*Body{}, map[int64]*Body{},
			NewLog(nil, nil, tok), tok)}
		m := map[int64]*Body{}
		refs := []*refState{{map[int64]*Body{}, &m, NewLog(nil, nil, tok), tok, rr}}
		var cn, cr []*Coll
		for range ncoll {
			cn, cr = append(cn, rt.NewColl("struct", nil, 0, false)), append(cr, rr.NewColl("struct", nil, 0, false))
		}
		for step := range 400 {
			i := rnd.IntN(len(news))
			switch op := rnd.IntN(20); {
			case op < 9: // запись в коллекцию
				k := rnd.IntN(ncoll)
				if round%3 == 0 {
					k %= 12 // мало коллекций: записи чаще в одни и те же тела
				}
				key := string(rune('a' + rnd.IntN(4)))
				rt.Tok, rr.Tok = news[i].Tok, refs[i].tok
				news[i].W(cn[k]).P().Set(key, E(key, int64(step)))
				refs[i].w(cr[k]).P().Set(key, E(key, int64(step)))
			case op == 9: // много записей одним путём: заморозка своих тел в слой при ветвлении
				for k := range ncoll {
					if rnd.IntN(3) > 0 {
						news[i].W(cn[k]).P().Set("z", E("z", int64(step)))
						refs[i].w(cr[k]).P().Set("z", E("z", int64(step)))
					}
				}
			case op < 14:
				news, refs = append(news, news[i].Fork()), append(refs, refs[i].fork())
			case op < 16:
				j := rnd.IntN(len(news))
				news[i].Become(news[j])
				refs[i].become(refs[j])
			default:
				// become между живыми путями даёт журнал, где записано тело, которого у пути нет: слияние падает у
				// Python (None.h) – должно падать и здесь, у обоих одинаково
				j := rnd.IntN(len(news))
				var n *State
				var r *refState
				pn := panics(func() {
					ntok := rt.NextTok()
					if op%2 == 0 { // JoinBodies (свой словарь) и JoinLocs (без копии) – одно и то же
						lay, loc, log := rt.JoinBodies(news[i], news[j], ntok, nil)
						n = rt.NewState(nil, nil, rt.NewVars(nil), nil, nil, lay, loc, log, ntok)
					} else {
						loc, log := rt.JoinLocs(news[i], news[j], ntok, nil)
						n = rt.NewStateLocs(nil, nil, rt.NewVars(nil), nil, nil, loc, log, ntok)
					}
				})
				pr := panics(func() { r = refJoin(rr, refs[i], refs[j]) })
				if pn != pr {
					t.Fatalf("раунд %d шаг %d: слияние упало %v / %v", round, step, pn, pr)
				}
				if pn {
					continue
				}
				news, refs = append(news, n), append(refs, r)
			}
			if len(news) > 16 { // старые пути – прочь (кроме случайно оставленных)
				d := rnd.IntN(len(news) - 4)
				news, refs = slices.Delete(news, d, d+1), slices.Delete(refs, d, d+1)
			}
			if rt.Copied != rr.Copied {
				t.Fatalf("раунд %d шаг %d: копий тел %d / %d", round, step, rt.Copied, rr.Copied)
			}
			for s := range news {
				n, r := news[s], refs[s]
				if n.Tok != r.tok {
					t.Fatalf("раунд %d шаг %d путь %d: метка %d / %d", round, step, s, n.Tok, r.tok)
				}
				uids := func(m map[int64]*Body) []int64 { return slices.Sorted(maps.Keys(m)) }
				if step%5 == 0 && (!slices.Equal(uids(n.Loc()), uids(*r.loc)) || !slices.Equal(uids(n.Lay()), uids(r.lay))) {
					t.Fatalf("раунд %d шаг %d путь %d: состав lay или loc", round, step, s)
				}
				sameLog(t, "журнал", n.Log, r.log)
				for k := range cn {
					if step%25 == 0 || k < 12 || rnd.IntN(16) == 0 { // все тела – изредка: проверка дорогая
						sameBody(t, "тело", n.R(cn[k]), r.r(cr[k]))
					}
				}
			}
		}
	}
}

func panics(f func()) (p bool) {
	defer func() { p = recover() != nil }()
	f()
	return false
}
