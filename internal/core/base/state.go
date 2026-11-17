// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"github.com/1yes-pro/engine/internal/py"
)

// Vars – словарь пути (кадр процедуры, реквизиты формы, данные объекта, свойства элементов). Gen – версия
// содержимого: у словарей двух путей одна версия – ни один не менялся после ветвления. Own – метка пути, который может
// менять словарь на месте (State.Put): ветвление словари не копирует – пути делят их, пока один не запишет.
type Vars struct {
	py.Dict[string, Value]
	Gen, Own int64
}

// NewVars – Vars(d): копия d (nil – пустой) с новой версией, ничей.
func (rt *Rt) NewVars(d *Vars) *Vars {
	if d == nil || d.Len() == 0 {
		return &Vars{Gen: rt.NextGen()}
	}
	v, buf := varsBuf(d.Len())
	v.Gen = rt.NextGen()
	d.Dict.CopyKeysBuf(&v.Dict, buf)
	return v
}

// varsBuf – словарь пути и место под n значений в том же объекте (по классам размера выделений): копия кадра или
// словаря пути при записи после ветвления и слияние словарей – на каждом ветвлении, два объекта на каждую – заметная
// доля выделений. buf – длины n.
func varsBuf(n int) (*Vars, []Value) {
	switch {
	case n <= 2:
		x := new(struct {
			v Vars
			a [2]Value
		})
		return &x.v, x.a[:n]
	case n <= 4:
		x := new(struct {
			v Vars
			a [4]Value
		})
		return &x.v, x.a[:n]
	case n <= 8:
		x := new(struct {
			v Vars
			a [8]Value
		})
		return &x.v, x.a[:n]
	case n <= 13:
		x := new(struct {
			v Vars
			a [13]Value
		})
		return &x.v, x.a[:n]
	case n <= 17:
		x := new(struct {
			v Vars
			a [17]Value
		})
		return &x.v, x.a[:n]
	case n <= 23:
		x := new(struct {
			v Vars
			a [23]Value
		})
		return &x.v, x.a[:n]
	case n <= 31:
		x := new(struct {
			v Vars
			a [31]Value
		})
		return &x.v, x.a[:n]
	}
	return new(Vars), make([]Value, n)
}

// FrameOf – новый словарь с ключами tpl по порядку (набор ключей общий с tpl, как у CopyKeys) и своими значениями –
// пустыми (nil), место под них – в том же объекте: кадр процедуры по ключам прежнего вызова (ключи кадра и карта
// индексов большого кадра – на каждом вызове). → словарь и его значения (len = tpl.Len()).
func FrameOf(tpl *Vars) (*Vars, []Value) {
	n := tpl.Len()
	if n == 0 {
		return &Vars{}, nil
	}
	v, buf := varsBuf(n)
	v.Dict.WithKeysOf(&tpl.Dict, buf)
	return v, buf
}

// VarsOf – Vars({ключ: значение}) из пар.
func (rt *Rt) VarsOf(kv ...any) *Vars {
	v := rt.NewVars(nil)
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i].(string), kv[i+1])
	}
	return v
}

// Log – журнал записей пути (_Log): uid коллекций, чьи тела путь скопировал при записи или получил слиянием. У путей
// после ветвления начало цепочки общее. N – номер звена в цепочке.
type Log struct {
	Prev *Log
	UIDs []int64
	N    int
	Tok  int64
}

// NewLog – _Log(prev, uids, tok).
func NewLog(prev *Log, uids []int64, tok int64) *Log {
	l := &Log{Prev: prev, UIDs: uids, Tok: tok}
	if prev != nil {
		l.N = prev.N + 1
	}
	return l
}

// State – состояние одного пути исполнения: кадры процедур, реквизиты формы и переменные модуля (Mod), свойства
// элементов (Items), данные объекта (Obj), тела коллекций, которые путь менял, – слой (Lay: общий с другими путями,
// не меняется) и свои тела после заморозки слоя (Loc), журнал записей – Log. Tok – метка пути.
type State struct {
	// кадры: frames – под верхним, top – верхний (nil – кадров нет): запись в словарь своей процедуры на ветке
	// заменяет только top, без копии списка (так – почти каждая замена кадра)
	frames          []*Vars
	top             *Vars
	Mod, Items, Obj *Vars
	Ret             Value
	lay             *bodies // nil – пустой; не меняется (общий с другими путями)
	loc             *bodies // один на путях, которые делят словарь (become, как в Python)
	Log             *Log
	Tok             int64
	Rt              *Rt
	// shf – массив frames общий с другим путём (Fork, Become): замена кадра под верхним и Push – сначала своя копия
	// списка (у Python ветвление копирует список кадров, а большинство веток кадров не меняет – копия на каждое
	// ветвление была заметной долей выделений)
	shf bool
}

// Locs – слой и свои тела слитого пути: JoinLocs → NewStateLocs.
type Locs struct {
	lay *bodies
	l   bodies
}

// stateLoc – путь вместе с его своими телами одним выделением (ветвление и слияние путей – на каждом условии).
type stateLoc struct {
	s State
	l bodies
}

// NewState – State(frames, mod, items, obj, ret, lay, loc, log, tok).
func (rt *Rt) NewState(frames []*Vars, mod, items, obj *Vars, ret Value, lay, loc map[int64]*Body, log *Log,
	tok int64) *State {
	return rt.NewStateLocs(frames, mod, items, obj, ret, Locs{bodiesOf(lay), *bodiesOf(loc)}, log, tok)
}

func bodiesOf(m map[int64]*Body) *bodies {
	t := &bodies{}
	for u, x := range m {
		t.set(u, x)
	}
	t.ed = 0
	return t
}

// NewStateLocs – NewState со слоем и своими телами слияния (JoinLocs).
func (rt *Rt) NewStateLocs(frames []*Vars, mod, items, obj *Vars, ret Value, loc Locs, log *Log, tok int64) *State {
	if items == nil {
		items = rt.NewVars(nil)
	}
	x := new(stateLoc)
	x.l = loc.l
	x.s = State{nil, nil, mod, items, obj, ret, loc.lay, &x.l, log, tok, rt, false}
	x.s.setFrames(frames)
	return &x.s
}

// NewStateJoin – NewStateLocs слияния путей (join_paths): n кадров – under и верхний top; under nil – первые n-1
// кадров a, массив – общий с a (ShareFrames).
func (rt *Rt) NewStateJoin(a *State, n int, under []*Vars, top *Vars, mod, items, obj *Vars, ret Value, loc Locs,
	log *Log, tok int64) *State {
	out := rt.NewStateLocs(nil, mod, items, obj, ret, loc, log, tok)
	if n == 0 {
		return out
	}
	if under == nil {
		under = a.frames[: n-1 : n-1]
		out.ShareFrames(a)
	}
	out.frames, out.top = under, top
	return out
}

// setFrames – кадры из списка (снизу вверх): массив – общий с fs.
func (s *State) setFrames(fs []*Vars) {
	if n := len(fs); n > 0 {
		s.frames, s.top = fs[:n-1], fs[n-1]
	} else {
		s.frames, s.top = fs, nil
	}
}

// SetFrames – self.frames = fs (свой список вызывающего).
func (s *State) SetFrames(fs []*Vars) { s.setFrames(fs) }

// Frame – верхний кадр (frames[-1]); кадров нет – nil.
func (s *State) Frame() *Vars { return s.top }

// NFrames – len(frames).
func (s *State) NFrames() int {
	if s.top == nil {
		return 0
	}
	return len(s.frames) + 1
}

// FrameAt – frames[i], снизу.
func (s *State) FrameAt(i int) *Vars {
	if i == len(s.frames) {
		return s.top
	}
	return s.frames[i]
}

func (s *State) locs() *bodies {
	if s.loc == nil {
		s.loc = &bodies{}
	}
	return s.loc
}

// Loc – свои тела пути (копия словарём).
func (s *State) Loc() map[int64]*Body { return s.locs().dict() }

// Lay – слой пути (копия словарём).
func (s *State) Lay() map[int64]*Body { return s.lay.dict() }

// Fork – ветвление: копия списка кадров и своих тел; словари пути и коллекции – общие (копия при записи). Обоим
// путям – новые метки (сначала новому, потом этому).
func (s *State) Fork() *State {
	l := s.locs()
	if l.n > LocMax { // свои тела – в новый общий слой (у Python – чтобы ветвлению копировать меньше)
		var lay bodies
		if s.lay != nil {
			lay = *s.lay
		}
		for u, x := range l.all {
			lay.set(u, x)
		}
		lay.ed = 0
		l = &bodies{}
		s.lay, s.loc = &lay, l
	}
	x := new(stateLoc)
	x.l = l.share() // dict(self.loc): те же узлы у обоих путей до первой записи
	// list(self.frames): список кадров – общий до первой замены кадра или Push на любом из путей (ownFrames)
	x.s = State{s.frames, s.top, s.Mod, s.Items, s.Obj, s.Ret, s.lay, &x.l, s.Log, s.Rt.NextTok(), s.Rt, true}
	st := &x.s
	s.shf = true
	s.Tok = s.Rt.NextTok()
	return st
}

// ShareFrames – frames у s – общий массив с o (слияние путей взяло список кадров o): замена кадра под верхним и Push
// у обоих – с копией.
func (s *State) ShareFrames(o *State) { s.shf, o.shf = true, true }

// ownFrames – свой массив frames перед заменой кадра под верхним или Push (shf), с местом под ещё один кадр.
func (s *State) ownFrames() {
	if s.shf {
		s.frames = append(make([]*Vars, 0, len(s.frames)+1), s.frames...)
		s.shf = false
	}
}

// Become – состояние пути o – этого пути.
func (s *State) Become(o *State) {
	s.frames, s.top, s.Mod, s.Items, s.Obj, s.Ret = o.frames, o.top, o.Mod, o.Items, o.Obj, o.Ret
	s.lay, s.loc, s.Log, s.Tok = o.lay, o.loc, o.Log, o.Tok
	s.shf, o.shf = true, true // массив кадров теперь у обоих
}

// R – тело коллекции для чтения.
func (s *State) R(c *Coll) *Body {
	b := c.B
	if c.G || b.Tok == s.Tok {
		if b.sd { // своё тело путь может менять и после чтения – словарь свой сразу (Body.sd)
			b.ownD()
		}
		return b
	}
	if x := s.locs().get(c.UID); x != nil {
		if x.sd && x.Tok == s.Tok {
			x.ownD()
		}
		return x
	}
	if x := s.lay.get(c.UID); x != nil {
		if x.sd && x.Tok == s.Tok {
			x.ownD()
		}
		return x
	}
	return b
}

// W – тело коллекции для записи: чужое копируется (только оно) – в свои тела пути и в журнал записей.
func (s *State) W(c *Coll) *Body {
	rt := s.Rt
	if c.UID <= rt.WM[0] {
		rt.WM[1]++
	}
	b := c.B
	if c.G || b.Tok == s.Tok {
		if b.sd {
			b.ownD()
		}
		return b
	}
	u := c.UID
	l := s.locs()
	x := l.get(u)
	if x == nil {
		x = s.lay.get(u)
	}
	if x == nil {
		x = b
	}
	if x.sd && x.Tok == s.Tok {
		x.ownD()
	}
	if x.Tok != s.Tok {
		x = x.Clone(rt, s.Tok)
		l.set(u, x)
		if lg := s.Log; lg != nil && lg.Tok == s.Tok {
			lg.UIDs = append(lg.UIDs, u)
		} else {
			s.Log = NewLog(lg, []int64{u}, s.Tok)
		}
	}
	return x
}

// Put – запись в словарь пути d; общий с другим путём – сначала копия на его место. → словарь, в который записано
// (держать d после записи нельзя – он мог смениться копией).
func (s *State) Put(d *Vars, key string, v Value) *Vars {
	if d.Own != s.Tok {
		d = s.Mine(d)
	}
	d.Set(key, v)
	d.Gen = s.Rt.NextGen()
	return d
}

// Drop – удаление ключа из словаря пути d – как запись (del d[key]: ключа нет – KeyError).
func (s *State) Drop(d *Vars, key string) *Vars {
	if d.Own != s.Tok {
		d = s.Mine(d)
	}
	if !d.Has(key) {
		py.Throw("KeyError", py.ReprStr(key))
	}
	d.Delete(key)
	d.Gen = s.Rt.NextGen()
	return d
}

// Mine – свой словарь пути вместо общего d: копия на место d в кадрах, Mod, Obj или Items.
func (s *State) Mine(d *Vars) *Vars {
	c := s.Rt.NewVars(d)
	c.Own = s.Tok
	switch {
	case d == s.Mod:
		s.Mod = c
	case d == s.Obj:
		s.Obj = c
	case d == s.Items:
		s.Items = c
	case d == s.top && d != nil:
		s.top = c // верхний кадр – свой у пути и так: список под ним не меняется
	default:
		i := len(s.frames) - 1
		for i >= 0 && s.frames[i] != d {
			i--
		}
		if i < 0 {
			py.Throw("RuntimeError", "запись в словарь, которого у пути нет")
		}
		s.ownFrames()
		s.frames[i] = c
	}
	return c
}

// Push – новый кадр процедуры (копия frame, свой – пути).
func (s *State) Push(frame *Vars) {
	f := s.Rt.NewVars(frame)
	f.Own = s.Tok
	s.push(f)
}

func (s *State) push(f *Vars) {
	if s.top != nil {
		s.ownFrames()
		s.frames = append(s.frames, s.top)
	}
	s.top = f
}

// PushOwn – Push без копии: frame – новый словарь, которого вызывающий больше не держит (копия была бы лишней).
func (s *State) PushOwn(frame *Vars) {
	frame.Gen = s.Rt.NextGen()
	frame.Own = s.Tok
	s.push(frame)
}

// Pop – снять кадр.
func (s *State) Pop() *Vars {
	f := s.top
	if f == nil {
		return s.frames[len(s.frames)-1] // кадров нет: паника индекса, как у среза кадров
	}
	if n := len(s.frames); n > 0 {
		s.frames, s.top = s.frames[:n-1], s.frames[n-1]
	} else {
		s.top = nil
	}
	return f
}

// Out – исходы блока: N – дошли до конца, R – Возврат, B – Прервать, C – Продолжить (каждый – слитое состояние).
type Out struct{ N, R, B, C *State }
