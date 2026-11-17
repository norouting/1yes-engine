// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/canvas.py
//
// Мастер: сеанс редактора набора – форма владельца, открытая аналитиком. Набор записей с владельцем (структура вида
// бюджета) аналитик правит в форме владельца, как в 1С: форма открывается для записанного набора и живёт, пока
// открыта широкая панель; действия исполняет её код (rt: Session*), после каждого – вид формы, набор в формате ответа
// records: и формы записей.
//
// У Python форма живёт в дочернем процессе, а пробы, которые меняют исполнитель (запись, формы строк, что форма
// примет), – в его дочерних процессах (fork – копия исполнителя в том же месте). У Go копии исполнителя нет: живой
// сеанс записывает вызовы исполнителя по порядку, копия – свежий прогон той же формы, который повторяет их и делает
// пробу (isolated): результат тот же, что у копии в fork.
package forms

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	SessionIdle = 900 * time.Second // без действий – форма закрывается
	SessionMax  = 3                 // открытых форм одновременно – самая давняя закрывается
	SessionWait = 300 * time.Second // на ответ формы
)

// editorCtx – контекст открытия формы владельца из сборки (_EDITOR_CTX[токен]).
type editorCtx struct {
	c            *cform // сборка: конфигурация, Platform, каталог, дата сеанса
	f            D
	t, name, obj string
	values       any
	sources      D
	sets, demand any
	refs         any
	settings     []D
}

var (
	editorMu   sync.Mutex
	editorCtxs = py.NewDict[string, *editorCtx]()
	sessMu     sync.Mutex
	sessions   = py.NewDict[string, *session]()
	// NewSessionID – uuid4().hex[:16]: стенд подменяет.
	NewSessionID = func() string { return strings.ReplaceAll(NewID(), "-", "")[:16] }
)

// ruOf – {v: k for k, v in RU_TYPES.items()}.
func ruOf(t string) string {
	out := t
	for k, v := range source.RuTypes.All() {
		if v == t {
			out = k
		}
	}
	return out
}

// editorRegister – _editor_register: наборы, чей владелец – запись примера, а его основная форма – редактор набора:
// контекст открытия этой формы под токеном → {«Вид.Объект»: {"token", "owner" – представление записи-владельца,
// "form" – «Вид.Объект» владельца}}.
func (c *cform) editorRegister(S D, settings []D) D {
	out := newD()
	for _, x := range items(or(get(S, "sample_sets"), newL())) {
		ownObj, values := get(x, "owner_obj"), get(x, "owner_values")
		if !truthy(ownObj) || !truthy(values) {
			continue
		}
		t, name, _ := strings.Cut(ownObj.(string), ".")
		obj := strOf(idx(x, "obj"))
		if ownerForm(c.repo, t, name, obj) == nil {
			continue
		}
		sum := sha1.Sum([]byte(dumps(newL(c.repo.Name, idx(x, "obj"), without(c.f, "width")),
			jopt{Indent: -1, Sort: true, Default: true})))
		token := hex.EncodeToString(sum[:])[:20]
		var own []D
		for _, s := range settings {
			if pyEq(get(s, "obj"), idx(x, "obj")) {
				own = append(own, s)
			}
		}
		ctx := &editorCtx{c: c, f: c.f, t: t, name: name, obj: obj, values: values,
			sources: dcopy(orDict(get(c.f, "sample_data"))), sets: get(c.f, "sample_records"), demand: get(S, "demand"),
			refs: get(S, "sample_refs"), settings: own}
		editorMu.Lock()
		editorCtxs.Delete(token)
		editorCtxs.Set(token, ctx)
		for editorCtxs.Len() > 32 {
			editorCtxs.Delete(editorCtxs.Keys()[0])
		}
		editorMu.Unlock()
		pres := ""
		if r, ok := get(values, "ссылка").(*base.Ref); ok {
			if s, ok := r.Pres.(string); ok {
				pres = s
			}
		}
		out.Set(obj, newD("token", token, "owner", pres, "form", ruOf(t)+"."+name))
	}
	return out
}

// whole – база сеанса, та же, что у сборки: записи примера её открытия и формирования и таблиц, прочитанных
// целиком; представление записи – первое известное.
func (x *editorCtx) whole() D {
	key := wholeKey(x.c.repo, x.f)
	whole := newD()
	for _, got := range []any{x.refs, refsGet(key), wholeGetKey(key)} {
		for t, names := range orDict(got).All() {
			for n, pres := range orDict(names).All() {
				w, ok := get(whole, t).(D)
				if !ok {
					w = newD()
					whole.Set(t, w)
				}
				if get(w, n) == nil {
					w.Set(n, pres)
				}
			}
		}
	}
	return whole
}

// run – _session_run: форма владельца, открытая для записанного набора, с ходом сеанса hook → состояние прогона.
func (x *editorCtx) run(hook rt.StartSessionHook, whole D) D {
	of := ownerForm(x.c.repo, x.t, x.name, x.obj)
	if of == nil {
		py.Throw("TypeError", "cannot unpack non-iterable NoneType object")
	}
	sub := with(x.f, "existing", true, "data", newD())
	return x.c.sub(of, sub).sampleRun(sampleOpts{sources: x.sources, sets: x.sets, demand: x.demand,
		nested: newD("owner", x.values, "session", rt.NewDict("set", x.obj, "hook", hook)), whole: whole})
}

// ---------- вызовы исполнителя формы владельца: живой сеанс и копия ----------

// sessEnv – исполнитель формы владельца и путь; rows и refs – последние session_rows и editor_ref строк.
type sessEnv struct {
	e     *rt.Engine
	st    *base.State
	parts *base.EditorParts
	rows  []rt.SessionRow
	refs  map[string]*base.Ref
}

// sessOp – вызов исполнителя формы владельца: живой сеанс пишет их по порядку, копия повторяет.
type sessOp struct {
	do   string // rows | view | records | item | act | refs | flip
	path string // строка последнего rows (item, flip)
	act  *rt.Dict
	set  D      // flip: настройка записи
	alt  [2]any // flip: другое значение
}

func rowAt(rows []rt.SessionRow, path string) base.Value {
	var out base.Value
	for _, r := range rows {
		if r.Path == path {
			out = r.Row
		}
	}
	return out
}

// apply – вызов на исполнителе env; исключение Python – дальше.
func (env *sessEnv) apply(op sessOp) any {
	e, parts := env.e, env.parts
	switch op.do {
	case "rows":
		env.rows = e.SessionRows(env.st, parts)
		return env.rows
	case "view":
		return e.SessionView(env.st, parts)
	case "records":
		return e.SessionRecords(env.st, parts)
	case "item":
		_, got := e.SessionItem(env.st.Fork(), parts, rowAt(env.rows, op.path), rt.NewDict("view", true))
		return got
	case "act":
		st, msg := e.SessionAct(env.st, parts, op.act)
		env.st = st
		return msg
	case "refs":
		env.refs = map[string]*base.Ref{}
		for _, r := range env.rows {
			env.refs[r.Path] = e.EditorRef(r.Row, parts, env.st)
		}
		return nil
	case "flip":
		back := e.SettingFlip(env.refs[op.path], op.set, op.alt)
		defer back()
		_, got := e.SessionItem(env.st.Fork(), parts, rowAt(env.rows, op.path), rt.NewDict("view", true))
		return got
	}
	panic("sessOp: " + op.do)
}

// session – открытая форма владельца (_SESSIONS[sid]).
type session struct {
	ctx   *editorCtx
	token string
	whole D
	in    chan any      // команды форме
	out   chan any      // ответы формы
	done  chan struct{} // закрыта: форму закрыли
	fin   chan struct{} // закрыта: прогон формы кончился
	once  sync.Once
	lock  sync.Mutex // s["lock"]: одна команда за раз
	t     time.Time
	state D
	parts D
	can   D
	dirty bool
	// живой сеанс (горутина формы)
	env *sessEnv
	ops []sessOp
}

// live – вызов на живом исполнителе (пишется для копий); исключение Python – дальше.
func (s *session) live(op sessOp) any {
	s.ops = append(s.ops, op)
	return s.env.apply(op)
}

// isolated – копия исполнителя после вызовов ops живого сеанса (дочерний процесс Python от этого места): свежий
// прогон той же формы повторяет их и исполняет fn. → результат fn, false – копия не открылась или fn упала.
func (s *session) isolated(ops []sessOp, fn func(env *sessEnv) any) (out any, ok bool) {
	hook := func(e *rt.Engine, st *base.State, parts *base.EditorParts) *base.State {
		env := &sessEnv{e: e, st: st, parts: parts}
		for _, op := range ops {
			_ = base.CatchAny(func() { env.apply(op) }) // живой сеанс поймал то же
		}
		ok = base.CatchAny(func() { out = fn(env) }) == nil
		return env.st
	}
	if base.CatchAny(func() { s.ctx.run(rt.StartSessionHook(hook), s.whole) }) != nil {
		return nil, false
	}
	return out, ok
}

// parIsolated – _par_map(fn, items): iso(i) – в копиях после всех вызовов живого сеанса до этого места, не больше
// procs() разом; меньше двух элементов – live(i) здесь же; копия не ответила – live(i) на живом исполнителе (по
// порядку, после всех; исключение – nil). live nil – local=False: только копии, не ответила – nil.
func (s *session) parIsolated(n int, iso func(env *sessEnv, i int) any, live func(i int) any) []any {
	out := make([]any, n)
	if n < 2 && live != nil {
		for i := range n {
			_ = base.CatchAny(func() { out[i] = live(i) })
		}
		return out
	}
	ops := s.ops[:len(s.ops):len(s.ops)]
	oks := make([]bool, n)
	sem := make(chan struct{}, max(1, min(n, procs())))
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			out[i], oks[i] = s.isolated(ops, func(env *sessEnv) any { return iso(env, i) })
		}()
	}
	wg.Wait()
	for i := range n {
		if !oks[i] {
			out[i] = nil
			if live != nil {
				_ = base.CatchAny(func() { out[i] = live(i) })
			}
		}
	}
	return out
}

// ---------- что видит аналитик ----------

// viewOf – (got or {}).get("view").
func viewOf(got any) any {
	if d, ok := got.(*rt.Dict); ok && d != nil {
		return get(d, "view")
	}
	return nil
}

// sessState – _session_state: вид, набор в формате ответа и формы записей по «Изменить» – снимок каждой (на копиях
// пути, параллельно). write – после действия аналитика форма записывается, как по «Записать», в копии: набор в
// ответе – объекты, которые записал её код; не записалась – набор формы.
func (s *session) sessState(write bool) D {
	s.live(sessOp{do: "rows"})
	rows := s.env.rows
	type wrote struct {
		got *rt.Dict
		ok  bool
	}
	var wch chan wrote
	if write {
		wch = make(chan wrote, 1)
		ops := s.ops[:len(s.ops):len(s.ops)]
		go func() {
			got, ok := s.isolated(ops, func(env *sessEnv) any { return env.e.SessionWrite(env.st.Fork(), env.parts) })
			d, _ := got.(*rt.Dict)
			wch <- wrote{d, ok}
		}()
	}
	item := func(i int) sessOp { return sessOp{do: "item", path: rows[i].Path} }
	views := s.parIsolated(len(rows), func(env *sessEnv, i int) any { return viewOf(env.apply(item(i))) },
		func(i int) any { return viewOf(s.live(item(i))) })
	var records any
	if write {
		w := <-wch
		if w.ok && w.got != nil && get(w.got, "records") != nil {
			records = get(w.got, "records")
		} else {
			why := "не ответил"
			if w.ok {
				why = "None"
				if w.got != nil {
					why = pyStr(get(w.got, "fail"))
				}
			}
			fmt.Fprintf(os.Stderr, "records: форма не записана (%s) – набор строками формы\n", why)
		}
	}
	view := s.live(sessOp{do: "view"})
	if records == nil {
		records = s.live(sessOp{do: "records"})
	}
	its := newD()
	for i, v := range views {
		if truthy(v) {
			its.Set(rows[i].Path, v)
		}
	}
	return newD("view", view, "records", records, "items", its)
}

var reTitleTail = pyre.MustCompile(`\s*\(.*\)\s*$`, 0)

// viewFind – _view_find: строка таблицы вида по подписи – первая вглубь; loose – и подпись без пояснения в скобках.
func viewFind(rows any, title any, loose bool) D {
	for _, r := range items(rows) {
		if pyEq(get(r, "title"), title) {
			return asD(r)
		}
		if hit := viewFind(get(r, "kids"), title, false); hit != nil {
			return hit
		}
	}
	if t, ok := title.(string); ok && loose && strings.Contains(t, "(") {
		return viewFind(rows, reTitleTail.Sub("", t, 0), false)
	}
	return nil
}

// palRow – _pal_row: строка палитры по пути подписей | nil; группу палитры модель пишет и подписью из входа.
func palRow(view D, titles any) D {
	rows := items(or(get(orDict(get(view, "palette")), "rows"), newL()))
	var hit D
	for _, t := range items(titles) {
		hit = nil
		for _, r := range rows {
			if pyEq(get(r, "title"), t) {
				hit = asD(r)
				break
			}
		}
		if hit == nil {
			for _, r := range rows {
				if SuggestLabel(get(r, "title")) == SuggestLabel(t) {
					hit = asD(r)
					break
				}
			}
		}
		if hit == nil {
			return nil
		}
		rows = items(or(get(hit, "kids"), newL()))
	}
	return hit
}

// titleField – _title_field: поле ввода карточки элемента, которое показывает подпись строки.
func titleField(its any, title any) any {
	for _, x := range items(its) {
		if truthy(get(x, "input")) && pyEq(get(x, "kind"), "InputField") && truthy(title) &&
			(pyEq(get(x, "value"), title) || pyEq(get(x, "text"), title)) {
			return get(x, "name")
		}
		if got := titleField(get(x, "items"), title); truthy(got) {
			return got
		}
	}
	return nil
}

// viewRows – _view_rows: строки вида вглубь.
func viewRows(rows any, out *[]any) {
	for _, r := range items(rows) {
		*out = append(*out, r)
		viewRows(get(r, "kids"), out)
	}
}

// fieldsOf – _fields: поля ввода формы {имя: поле}.
func fieldsOf(its any, out D) D {
	for _, x := range items(its) {
		if truthy(get(x, "input")) {
			out.Set(strOf(idx(x, "name")), x)
		}
		fieldsOf(get(x, "items"), out)
	}
	return out
}

// excLine – f"{type(e).__name__}: {e}".
func excLine(e base.PyErr) string { return e.PyType() + ": " + excText(e) }

// sessPlan – _session_plan: план действий аналитика в форме владельца одним пакетом: шаги – по подписям ("delete" –
// строка target; "add" – под строкой under строка палитры item с подписью name и меткой label). Каждый шаг – действие
// формы, как у аналитика. → журнал [(шаг, что вышло)].
func (s *session) sessPlan(steps any) [][2]any {
	labels := map[string]any{}
	var log [][2]any
	for _, step := range items(steps) {
		var res any
		exc := base.CatchAny(func() {
			view := asD(s.live(sessOp{do: "view"}))
			rows := or(get(orDict(get(view, "struct")), "rows"), newL())
			do := get(step, "do")
			if pyEq(do, "delete") {
				row := viewFind(rows, get(step, "target"), true)
				if row == nil || !truthy(get(row, "path")) {
					res = "нет такой строки"
					return
				}
				msg := s.live(sessOp{do: "act", act: rt.NewDict("do", "delete", "path", idx(row, "path"))})
				res = or(msg, "ok")
				return
			}
			if !pyEq(do, "add") {
				res = "не знаю такого шага"
				return
			}
			under := labels[keyOf(get(step, "under"))]
			if !truthy(under) {
				if r := viewFind(rows, get(step, "under"), true); r != nil {
					under = get(r, "path")
				}
			}
			pal := palRow(view, or(get(step, "item"), newL()))
			if pal == nil {
				res = "нет в палитре"
				return
			}
			msg := s.live(sessOp{do: "act", act: rt.NewDict("do", "add", "path", or(under, ""), "pal", idx(pal, "id"))})
			if truthy(msg) {
				res = msg
				return
			}
			path := get(asD(s.live(sessOp{do: "view"})), "current")
			name := py.Strip(strOf(or(get(step, "name"), "")))
			if truthy(path) && name != "" {
				s.live(sessOp{do: "rows"})
				var all []any
				viewRows(get(orDict(get(asD(s.live(sessOp{do: "view"})), "struct")), "rows"), &all)
				var cur any
				for _, r := range all {
					if pyEq(get(r, "path"), path) {
						cur = r
						break
					}
				}
				got := s.live(sessOp{do: "item", path: pyStr(path)})
				field := titleField(get(orDict(viewOf(got)), "items"), get(orDict(cur), "title"))
				if truthy(field) {
					s.live(sessOp{do: "act", act: rt.NewDict("do", "edit", "path", path,
						"set", []any{[]any{field, name}})})
					if p := get(asD(s.live(sessOp{do: "view"})), "current"); truthy(p) {
						path = p
					}
				}
			}
			if truthy(get(step, "label")) && truthy(path) {
				labels[keyOf(idx(step, "label"))] = path
			}
			res = "ok"
		})
		if exc != nil {
			res = excLine(exc)
		}
		log = append(log, [2]any{step, res})
	}
	return log
}

// sessParts – _session_parts: какое поле формы записи показывает настройку записи набора: в открытой форме настройка
// на время перевёрнута в данных записи, форма записи по «Изменить» на копии пути – поле, значение которого
// поменялось, – её; настройки – параллельно. base – формы записей сеанса {путь: снимок}. → {ключ настройки: {"src",
// "path", "field", "title", "kind", "value"[, "choices"]}}.
func (s *session) sessParts(baseItems D) D {
	enum := enumMemo(s.ctx.c.repo)
	s.live(sessOp{do: "rows"})
	s.live(sessOp{do: "refs"})
	type hit struct {
		path string
		ref  *base.Ref
	}
	rows := map[string]hit{} // путь записи в наборе, с которым форму открыли, → путь в форме, запись
	for _, r := range s.env.rows {
		ref := s.env.refs[r.Path]
		if ref == nil {
			continue
		}
		if info, ok := s.env.e.RecInfo.Get(rt.Key2{ref.Type, ref.Name}); ok && info != nil {
			rows[pyStr(idx(info, "path"))] = hit{r.Path, ref}
		}
	}
	settings := s.ctx.settings
	type plan struct {
		alt [2]any
		h   hit
		ok  bool
	}
	// варианты настройки и строка – до переворота (у Python – в том же дочернем процессе: сбой – настройки нет)
	plans := make([]plan, len(settings))
	for i, st := range settings {
		_ = base.CatchAny(func() {
			alts := settingAlts(st, enum)
			h, ok := rows[pyStr(idx(st, "path"))]
			if len(alts) > 0 && ok {
				plans[i] = plan{alts[0], h, true}
			}
		})
	}
	flip := func(i int) sessOp {
		return sessOp{do: "flip", path: plans[i].h.path, set: settings[i], alt: plans[i].alt}
	}
	got := s.parIsolated(len(settings), func(env *sessEnv, i int) any {
		if !plans[i].ok {
			return nil
		}
		return env.apply(flip(i))
	}, func(i int) any {
		if !plans[i].ok {
			return nil
		}
		return s.live(flip(i))
	})
	out := newD()
	for i, item := range got {
		p := plans[i]
		if !p.ok {
			continue
		}
		was := fieldsOf(get(orDict(get(baseItems, p.h.path)), "items"), newD())
		now := fieldsOf(get(orDict(viewOf(item)), "items"), newD())
		hitName := ""
		for n, x := range was.All() {
			if nx, ok := now.Get(n); ok && !pyEq(get(nx, "value"), get(x, "value")) {
				hitName = n
				break
			}
		}
		if hitName == "" {
			continue
		}
		x := idx(was, hitName)
		d := newD("src", pyStr(idx(settings[i], "path")), "path", p.h.path, "field", hitName,
			"title", or(get(x, "title"), ""), "kind", get(x, "kind"), "value", get(x, "value"))
		if truthy(get(x, "choices")) {
			d.Set("choices", idx(x, "choices"))
		}
		out.Set(pyStr(idx(settings[i], "key")), d)
	}
	return out
}

// sessCan – _session_can: что форма примет в каждую строку структуры – по строке в копии: пробы не трогают открытую
// форму. → {путь строки | "" – ничего не выделено: [идентификаторы строк палитры]}; проба не ответила – строки нет.
func (s *session) sessCan() D {
	s.live(sessOp{do: "rows"})
	targets := []string{""}
	for _, r := range s.env.rows {
		targets = append(targets, r.Path)
	}
	got := s.parIsolated(len(targets), func(env *sessEnv, i int) any {
		ids := env.e.SessionCan(env.st, env.parts, targets[i])
		if ids == nil {
			return nil
		}
		return lOf(ids)
	}, nil)
	out := newD()
	for i, ids := range got {
		if ids != nil {
			out.Set(targets[i], ids)
		}
	}
	return out
}

// ---------- значки строк вида ----------

var (
	iconsMu   sync.Mutex
	iconsMemo = map[string][2]*py.Dict[int, any]{}
)

// collectionIcons – _collection_icons: (значки спрайта, значки UI-кита) глифов картинки-коллекции.
func collectionIcons(repo *source.Repo, name string) (*py.Dict[int, any], *py.Dict[int, any]) {
	key := rkey(repo) + "|" + name
	iconsMu.Lock()
	got, ok := iconsMemo[key]
	iconsMu.Unlock()
	if ok {
		return got[0], got[1]
	}
	got = [2]*py.Dict[int, any]{py.NewDict[int, any](), py.NewDict[int, any]()}
	var icons, kit *py.Dict[int, any]
	if base.CatchAny(func() {
		png := must(repo.Picture(name))
		icons, kit = CollectionIcons(png), CollectionKit(png)
	}) == nil {
		got = [2]*py.Dict[int, any]{icons, kit}
	}
	iconsMu.Lock()
	iconsMemo[key] = got
	iconsMu.Unlock()
	return got[0], got[1]
}

// viewIcons – _view_icons: значки строк вида формы (структура и палитра): глиф с векторным значком UI-кита – "kit",
// есть в спрайте редактора – "icon".
func viewIcons(ctx *editorCtx, state D) D {
	for _, part := range []string{"struct", "palette"} {
		t := orDict(get(orDict(get(state, "view")), part))
		name := strings.TrimPrefix(strOf(or(get(t, "pic"), "")), "CommonPicture.")
		got, kit := py.NewDict[int, any](), py.NewDict[int, any]()
		if name != "" {
			got, kit = collectionIcons(ctx.c.repo, name)
		}
		var walk func(rows any)
		walk = func(rows any) {
			for _, r := range items(rows) {
				rd := asD(r)
				pic := get(rd, "pic")
				if isInt(pic) {
					k := int(num(pic).V)
					if v, ok := kit.Get(k); ok {
						rd.Set("kit", v)
					}
					if v, ok := got.Get(k); ok {
						rd.Set("icon", v)
					}
				}
				walk(or(get(rd, "kids"), newL()))
			}
		}
		walk(or(get(t, "rows"), newL()))
	}
	return state
}

// ---------- форма сеанса ----------

// send – ответ форме-родителю (pickle – копия).
func (s *session) send(x any) {
	select {
	case s.out <- deepcopy(x):
	case <-s.done:
	}
}

// recv – команда от родителя; форма закрыта – nil.
func (s *session) recv() any {
	select {
	case x := <-s.in:
		return x
	case <-s.done:
		return nil
	}
}

// child – _session_child: форма владельца открыта – вид, набор и формы записей – родителю; дальше команды по одной,
// после каждой – то же, пока не "close"; "parts" – подписи частей набора; "can" – что форма примет в каждую строку.
func (s *session) child() {
	defer close(s.fin)
	opened := false
	hook := func(e *rt.Engine, st *base.State, parts *base.EditorParts) *base.State {
		opened = true
		s.env = &sessEnv{e: e, st: st, parts: parts}
		last := s.sessState(false)
		s.send(last)
		for {
			cmd, ok := s.recv().(D)
			if !ok || cmd == nil || pyEq(get(cmd, "do"), "close") {
				return s.env.st
			}
			switch {
			case pyEq(get(cmd, "do"), "parts"):
				its := orNew(get(last, "items"))
				var p any = newD()
				_ = base.CatchAny(func() { p = s.sessParts(its) })
				s.send(newD("parts", p))
				continue
			case pyEq(get(cmd, "do"), "can"):
				var p any = newD()
				_ = base.CatchAny(func() { p = s.sessCan() })
				s.send(newD("can", p))
				continue
			case pyEq(get(cmd, "do"), "plan"):
				log := s.sessPlan(get(cmd, "steps"))
				last = s.sessState(true)
				lg := newL()
				for _, x := range log {
					lg.Append(newL(dumpsU(x[0]), x[1]))
				}
				s.send(with(last, "log", lg))
				continue
			}
			var out D
			if exc := base.CatchAny(func() {
				msg := s.live(sessOp{do: "act", act: rtDictIn(cmd)})
				last = s.sessState(!truthy(msg))
				out = with(last, "msg", msg)
			}); exc != nil {
				fmt.Fprintf(os.Stderr, "records: действие %s: %s\n", pyStr(get(cmd, "do")), excLine(exc))
				out = newD("error", "1С не выполнила действие")
			}
			s.send(out)
		}
	}
	var state D
	exc := base.CatchAny(func() { state = s.ctx.run(rt.StartSessionHook(hook), s.whole) })
	if exc != nil {
		if !opened {
			fmt.Fprintf(os.Stderr, "records: форма %s.%s: %s\n", s.ctx.t, s.ctx.name, excLine(exc))
			s.send(newD("error", "Структура не открылась"))
		}
		return
	}
	if !opened {
		var notes []string
		for _, n := range items(or(get(state, "notes"), newL())) {
			if x := pyStr(n); strings.Contains(x, "редактор") || strings.Contains(x, "не откр") {
				notes = append(notes, x)
			}
		}
		fmt.Fprintf(os.Stderr, "records: форма %s.%s не открылась: %s\n", s.ctx.t, s.ctx.name,
			pyRepr(strs(notes[:min(3, len(notes))])))
		s.send(newD("error", "Структура не открылась"))
	}
}

// wait – _session_recv(timeout): ответ формы | nil – форма закрыта или не ответила.
func (s *session) wait(timeout time.Duration) any {
	select {
	case x := <-s.out:
		return x
	case <-s.done:
		return nil
	case <-s.fin:
		select {
		case x := <-s.out:
			return x
		default:
			return nil
		}
	case <-time.After(timeout):
		return nil
	}
}

// ask – _session_send + _session_recv: команда и ответ.
func (s *session) ask(cmd D, timeout time.Duration) any {
	select {
	case s.in <- cmd:
	case <-s.done:
		return nil
	case <-s.fin:
		return nil
	case <-time.After(timeout):
		return nil
	}
	return s.wait(timeout)
}

// kill – _session_kill: форма закрывается (горутина выходит на следующей команде).
func sessionKill(sid string) {
	sessMu.Lock()
	s, ok := sessions.Get(sid)
	sessions.Delete(sid)
	sessMu.Unlock()
	if ok {
		s.once.Do(func() { close(s.done) })
	}
}

// sessionsGC – _sessions_gc: закрыть формы без действий дольше SessionIdle и самые давние сверх SessionMax - 1.
func sessionsGC() {
	now := CanvasClock()
	sessMu.Lock()
	var idle []string
	for k, s := range sessions.All() {
		if now.Sub(s.t) > SessionIdle {
			idle = append(idle, k)
		}
	}
	sessMu.Unlock()
	for _, k := range idle {
		sessionKill(k)
	}
	for {
		sessMu.Lock()
		if sessions.Len() < SessionMax {
			sessMu.Unlock()
			return
		}
		old, oldT := "", time.Time{}
		for k, s := range sessions.All() {
			if old == "" || s.t.Before(oldT) {
				old, oldT = k, s.t
			}
		}
		sessMu.Unlock()
		sessionKill(old)
	}
}

// touch – s["t"] = time.time() (и правка состояния f) под замком реестра.
func (s *session) touch(f func()) {
	sessMu.Lock()
	defer sessMu.Unlock()
	if f != nil {
		f()
	}
	s.t = CanvasClock()
}

func sessionGet(sid string) *session {
	sessMu.Lock()
	defer sessMu.Unlock()
	s, _ := sessions.Get(sid)
	return s
}

// RecordsOpen – records_open: открыть форму владельца набора из сборки (токен – editorRegister) для аналитика (форма
// с тем же токеном уже открыта и в ней ничего не меняли – она же) → {"sid", "view", "records", "items"} | {"error"}.
func RecordsOpen(token string) D {
	sessMu.Lock()
	for k, s := range sessions.All() {
		if s.token == token && s.state != nil && !s.dirty {
			s.t = CanvasClock()
			st := s.state
			sessMu.Unlock()
			return merge(newD("sid", k), st)
		}
	}
	sessMu.Unlock()
	editorMu.Lock()
	ctx, ok := editorCtxs.Get(token)
	editorMu.Unlock()
	if !ok {
		return newD("error", "Сборка устарела – соберите форму заново")
	}
	sessionsGC()
	s := &session{ctx: ctx, token: token, in: make(chan any), out: make(chan any, 1), done: make(chan struct{}),
		fin: make(chan struct{}),
		t:   CanvasClock()}
	s.whole = ctx.whole()
	go s.child()
	sid := NewSessionID()
	sessMu.Lock()
	sessions.Set(sid, s)
	sessMu.Unlock()
	s.lock.Lock()
	got := s.wait(SessionWait)
	s.lock.Unlock()
	gd, isD := got.(D)
	if !isD || gd == nil || truthy(get(gd, "error")) {
		sessionKill(sid)
		if isD && gd != nil {
			return newD("error", idx(gd, "error"))
		}
		return newD("error", "1С не ответила – откройте структуру заново")
	}
	sessMu.Lock()
	s.state = viewIcons(ctx, gd)
	sessMu.Unlock()
	return merge(newD("sid", sid), gd)
}

// RecordsParts – records_parts: подписи частей набора открытой формы (один раз на форму) → {"parts"} | {"error"}.
func RecordsParts(sid string) D {
	s := sessionGet(sid)
	if s == nil {
		return newD("error", "Структура закрыта – откройте её заново")
	}
	s.lock.Lock()
	if s.parts == nil {
		got, ok := s.ask(newD("do", "parts"), SessionWait).(D)
		if !ok || got == nil {
			s.lock.Unlock()
			sessionKill(sid)
			return newD("error", "1С не ответила – откройте структуру заново")
		}
		s.parts = orNew(get(got, "parts"))
	}
	s.lock.Unlock()
	s.touch(nil)
	return newD("parts", s.parts)
}

// RecordsAct – records_act: действие аналитика в открытой форме владельца → {"view", "records", "items", "msg"} |
// {"error"}.
func RecordsAct(sid string, action D) D {
	s := sessionGet(sid)
	if s == nil {
		return newD("error", "Структура закрыта – откройте её заново")
	}
	s.lock.Lock()
	got, ok := s.ask(dcopy(action), SessionWait).(D)
	s.can = nil
	s.lock.Unlock()
	s.touch(nil)
	if !ok || got == nil {
		sessionKill(sid)
		return newD("error", "1С не ответила – откройте структуру заново")
	}
	if !truthy(get(got, "error")) {
		editorMu.Lock()
		ctx, ok := editorCtxs.Get(s.token)
		editorMu.Unlock()
		if ok {
			viewIcons(ctx, got)
		}
		s.touch(func() {
			s.state = without(got, "msg")
			if !truthy(get(got, "msg")) {
				s.dirty = true // набор уже не тот, с которым форму открыли: по токену она больше не отдаётся
			}
		})
	}
	return got
}

// RecordsPlan – records_plan: пакет шагов в открытой форме владельца → {"view", "records", "items", "log"} |
// {"error"}.
func RecordsPlan(sid string, steps any) D {
	s := sessionGet(sid)
	if s == nil {
		return newD("error", "Структура закрыта – откройте её заново")
	}
	s.lock.Lock()
	got, ok := s.ask(newD("do", "plan", "steps", lOf(items(or(steps, newL())))), SessionWait*4).(D)
	s.lock.Unlock()
	s.touch(nil)
	if !ok || got == nil {
		sessionKill(sid)
		return newD("error", "1С не ответила – откройте структуру заново")
	}
	s.touch(func() {
		s.state = without(got, "msg", "log")
		s.dirty = true
	})
	return got
}

// RecordsCan – records_can: что открытая форма примет в каждую строку структуры (один раз на её состояние) →
// {"can"} | {"error"}.
func RecordsCan(sid string) D {
	s := sessionGet(sid)
	if s == nil {
		return newD("error", "Структура закрыта – откройте её заново")
	}
	s.lock.Lock()
	if s.can == nil {
		got, ok := s.ask(newD("do", "can"), SessionWait).(D)
		if !ok || got == nil {
			s.lock.Unlock()
			sessionKill(sid)
			return newD("error", "1С не ответила – откройте структуру заново")
		}
		s.can = orNew(get(got, "can"))
	}
	s.lock.Unlock()
	s.touch(nil)
	return newD("can", s.can)
}

// RecordsClose – records_close.
func RecordsClose(sid string) D {
	if s := sessionGet(sid); s != nil {
		s.lock.Lock()
		select {
		case s.in <- newD("do", "close"):
		case <-time.After(time.Second):
		}
		s.lock.Unlock()
		sessionKill(sid)
	}
	return newD("ok", true)
}

// SessionLive – та же форма уже открыта у аналитика: any(x["token"] == token and x["state"] and not x["dirty"] для
// сеансов _SESSIONS) – cells_explain._read_parts её не закрывает.
func SessionLive(token string) bool {
	sessMu.Lock()
	defer sessMu.Unlock()
	for _, s := range sessions.All() {
		if s.token == token && truthy(s.state) && !s.dirty {
			return true
		}
	}
	return false
}
