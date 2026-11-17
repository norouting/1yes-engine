// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/movements.py
package rt

import (
	"math/big"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Кто пишет регистр при проведении и при каком условии (mov_when_if): по тексту кода – какие регистры документа
// называют ветки условия и то, что после него, переключатели (ветки присваивают переменной разные постоянные) и куда
// при их исходах доходит код. Всё – функции дерева процедуры и регистров документа: кеши – на прогон (movWhenState).

// «когда пишет» (mov_when_if): на сколько уровней вызовов смотреть, называет ли код регистр; сколько условий на регистр;
// переключателей на процедуру (mov_sel_table) – исходов 2 в этой степени.
const (
	movRefDepth = 2  // MOV_REF_DEPTH
	movWhenMax  = 12 // MOV_WHEN_MAX
	movSelMax   = 4  // MOV_SEL_MAX
)

// mvSet – множество имён регистров (в нижнем регистре) или переменных; порядок не нужен (Python – set, frozenset).
type mvSet = map[string]struct{}

// mvNoVal – _NOVAL: значение выражения статически не известно (mvStatic).
var mvNoVal = &struct{ _ byte }{}

// mvSelTab – переключатели процедуры (mov_sel_table): операторы «Если» и куда доходит код при каждом наборе исходов
// (номер набора – порядок itertools.product((True, False), ...): первый переключатель меняется медленнее всех, «да»
// раньше «нет»).
type mvSelTab struct {
	sels  []*bsl.If
	reach []mvSet
}

// mvLit – (номер переключателя, исход) конъюнкции ДНФ.
type mvLit struct {
	I  int
	On bool
}

// mvHow – ответ mov_select по регистру: skip – исход не решает; bool – только при этом исходе; any – решают несколько
// переключателей (rel – их номера, terms – ДНФ).
type mvHow struct {
	skip, isBool, on bool
	rel              []int
	terms            [][]mvLit
}

// mvRefs – mov_stmt_refs: регистры, которые называет оператор, и переменные, которые он читает.
type mvRefs struct{ names, keys mvSet }

// mvPrefKey – ключ _mov_prefs: (модуль, процедура, уровень).
type mvPrefKey struct {
	ctx   *base.ModuleCtx
	key   string
	depth int
}

// mvRcallKey – ключ _mov_rcall: (процедура, постоянные параметров – repr(sorted(...)), уровень).
type mvRcallKey struct {
	proc  *bsl.Proc
	bind  string
	depth int
}

// movWhenState – ленивые атрибуты «когда пишет» (_mov_names, _mov_ifv, _mov_sels, _mov_rcall, _mov_sets, _mov_cont,
// _mov_srefs, _mov_prefs): кеши на прогон по узлам дерева.
type movWhenState struct {
	movNamesOk bool
	movNames   map[string]string // регистр в нижнем регистре → «Вид.Имя»
	movIfv     map[*bsl.If]bool  // исход условия, которое прошёл код (переключателям)
	movSels    map[*bsl.Proc]*mvSelTab
	movRcall   map[mvRcallKey]mvSet
	movSets    map[ShadowKey]mvSet
	movConts   map[*bsl.If]bsl.Block
	movSrefs   map[bsl.Stmt]mvRefs
	movPrefs   map[mvPrefKey]mvSet
}

// movFrames – mov_frames: Вызовы на стеке сейчас: [[модуль, процедура]] – по ним страница находит механизм записи
// регистра.
func (e *Engine) movFrames() []any {
	out := []any{}
	for _, f := range e.Stack {
		if f.Proc != nil {
			out = append(out, []any{f.Ctx.Name, f.Proc.Name})
		}
	}
	return out
}

// movNamesGet – mov_names: Регистры движений документа: имя в нижнем регистре → «Вид.Имя».
func (e *Engine) movNamesGet() map[string]string {
	if !e.movNamesOk {
		e.movNames = map[string]string{}
		for _, f := range e.MovMetaRegs() {
			_, n, _ := strings.Cut(f, ".")
			e.movNames[py.Lower(n)] = f
		}
		e.movNamesOk = true
	}
	return e.movNames
}

// mvFrameGet – frame.get(k) кадра процедуры (нет кадра – пусто).
func mvFrameGet(frame *base.Vars, k string) (base.Value, bool) {
	if frame == nil {
		return nil, false
	}
	return frame.Get(k)
}

// mvSorted – sorted(a - b).
func mvSorted(a, b mvSet) []string {
	out := make([]string, 0, len(a))
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func mvUnion(dst, src mvSet) {
	for k := range src {
		dst[k] = struct{}{}
	}
}

// mvSrcLine – _src_line: Строка line процедуры proc текстом (до 200 символов) | None.
func mvSrcLine(proc *bsl.Proc, line int) any {
	if proc.Text == "" || line == 0 {
		return nil
	}
	lines := strings.Split(proc.Text, "\n")
	first := proc.Line
	if first == 0 {
		first = 1
	}
	k := line - first
	if k < 0 || k >= len(lines) {
		return nil
	}
	return py.Slice(py.Strip(lines[k]), 0, 200)
}

// mvExits – ветка выходит из процедуры: последний оператор – Возврат или ВызватьИсключение.
func mvExits(b bsl.Block) bool {
	if len(b) == 0 {
		return false
	}
	switch b[len(b)-1].(type) {
	case *bsl.Ret, *bsl.Raise:
		return true
	}
	return false
}

// movCondRefs – mov_cond_refs: Условие → (регистры документа, которые оно называет: строкой или переменной, в значении
// которой имя регистра, – выбор регистра кодом; переменные, в которых сам документ; что из данных документа оно
// читает: [{k: attr | opt, name}] – реквизит через переменную с документом («ДокументОбъект.Статус»), в модуле объекта
// – по имени, функциональная опция). Обход – стеком, как у Python: порядок reads и obj – его.
func (e *Engine) movCondRefs(cond bsl.Expr, frame *base.Vars, ctx *base.ModuleCtx) (mvSet, []string, []*Dict) {
	regs := e.movNamesGet()
	attrs := e.mvAttrsLow()
	ownMod := ctx != nil && ctx.Kind == "object" && e.MovOwn(ctx)
	own, obj, reads := mvSet{}, []string{}, []*Dict{}
	read := func(k, name string) {
		for _, r := range reads {
			if dictGet(r, "k") == k && dictGet(r, "name") == name {
				return
			}
		}
		reads = append(reads, NewDict("k", k, "name", name))
	}
	todo := []bsl.Expr{cond}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if x == nil {
			continue
		}
		var vals []string
		switch y := x.(type) {
		case *bsl.C:
			if s, ok := y.V.(string); ok {
				vals = append(vals, s)
			}
		case *bsl.N:
			v, in := mvFrameGet(frame, y.Key)
			if s, ok := v.(string); ok {
				vals = append(vals, s)
			} else if sp, ok := v.(*base.Sp); ok && sp.Kind == "obj" && !slices.Contains(obj, y.Name) {
				obj = append(obj, y.Name)
			} else if name, ok := attrs[y.Key]; ok && ownMod && !in {
				read("attr", name)
			}
		case *bsl.M:
			if n, ok := y.X.(*bsl.N); ok {
				if name, ok := attrs[y.Key]; ok {
					v, _ := mvFrameGet(frame, n.Key)
					sp, isSp := v.(*base.Sp)
					if isSp && sp.Kind == "obj" || ownMod && (n.Key == "этотобъект" || n.Key == "thisobject") {
						read("attr", name)
					}
				}
			}
		case *bsl.F:
			if n, ok := y.Fn.(*bsl.N); ok && (n.Key == "получитьфункциональнуюопцию" || n.Key == "getfunctionaloption") &&
				len(y.Args) > 0 {
				if c, ok := y.Args[0].(*bsl.C); ok {
					if s, ok := c.V.(string); ok {
						read("opt", s)
					}
				}
			}
		}
		for _, s := range vals {
			low := py.Lower(s)
			for r := range regs {
				if strings.Contains(low, r) {
					own[r] = struct{}{}
				}
			}
		}
		// дети-кортежи по порядку (списки – нет), у вызова – и аргументы
		switch y := x.(type) {
		case *bsl.M:
			todo = append(todo, y.X)
		case *bsl.I:
			todo = append(todo, y.X, y.Index)
		case *bsl.F:
			todo = append(todo, y.Fn)
			for _, a := range y.Args {
				if a != nil {
					todo = append(todo, a)
				}
			}
		case *bsl.Cond:
			todo = append(todo, y.If, y.Then, y.Else)
		case *bsl.And:
			todo = append(todo, y.A, y.B)
		case *bsl.Or:
			todo = append(todo, y.A, y.B)
		case *bsl.Not:
			todo = append(todo, y.X)
		case *bsl.Neg:
			todo = append(todo, y.X)
		case *bsl.Op:
			todo = append(todo, y.A, y.B)
		}
	}
	return own, obj, reads
}

// mvAttrsLow – {n.lower(): n for n in meta["attrs"]}: при одинаковом имени в нижнем регистре – последний.
func (e *Engine) mvAttrsLow() map[string]string {
	out := map[string]string{}
	if e.Meta.Attrs != nil {
		for _, n := range e.Meta.Attrs.Keys() {
			out[py.Lower(n)] = n
		}
	}
	return out
}

// movCont – mov_cont: Операторы процедуры proc после оператора s: остаток его блока и объемлющих блоков до тела
// процедуры.
func (e *Engine) movCont(proc *bsl.Proc, s *bsl.If) bsl.Block {
	if got, ok := e.movConts[s]; ok {
		return got
	}
	var body bsl.Block
	if ast, err := proc.AST(); err == nil {
		body = ast.Body
	}
	out := bsl.Block{}
	path := mvPathTo(body, s)
	for k := len(path) - 1; k >= 0; k-- {
		out = append(out, path[k].stmts[path[k].j+1:]...)
	}
	if e.movConts == nil {
		e.movConts = map[*bsl.If]bsl.Block{}
	}
	e.movConts[s] = out
	return out
}

// mvStep – (блок, номер оператора) пути _path_to.
type mvStep struct {
	stmts bsl.Block
	j     int
}

// mvPathTo – _path_to: Путь к оператору target в блоке stmts: [(блок, номер оператора)] от внешнего к внутреннему |
// None.
func mvPathTo(stmts bsl.Block, target bsl.Stmt) []mvStep {
	for j, s := range stmts {
		if s == target {
			return []mvStep{{stmts, j}}
		}
		var inner []bsl.Block
		switch y := s.(type) {
		case *bsl.If:
			for _, br := range y.Branches {
				inner = append(inner, br.Body)
			}
			inner = append(inner, y.Else)
		case *bsl.Each:
			inner = []bsl.Block{y.Body}
		case *bsl.For:
			inner = []bsl.Block{y.Body}
		case *bsl.While:
			inner = []bsl.Block{y.Body}
		case *bsl.Try:
			inner = []bsl.Block{y.Body, y.Except}
		}
		for _, b := range inner {
			if len(b) == 0 {
				continue
			}
			if got := mvPathTo(b, target); got != nil {
				return append([]mvStep{{stmts, j}}, got...)
			}
		}
	}
	return nil
}

// movRefs – mov_refs: Регистры документа (имена в нижнем регистре), которые называет код блоков модуля ctx:
// статически (movStmtRefs) и переменными, значение которых в кадре frame – имя регистра.
func (e *Engine) movRefs(blocks []bsl.Block, ctx *base.ModuleCtx, frame *base.Vars) mvSet {
	names := e.movNamesGet()
	out := mvSet{}
	for _, b := range blocks {
		for _, s := range b {
			r := e.movStmtRefs(s, ctx)
			mvUnion(out, r.names)
			for k := range r.keys {
				v, _ := mvFrameGet(frame, k)
				if x, ok := v.(string); ok {
					if low := py.Lower(x); hasName(names, low) {
						out[low] = struct{}{}
					}
				}
			}
		}
	}
	return out
}

func hasName(m map[string]string, k string) bool {
	_, ok := m[k]
	return ok
}

// movStmtRefs – mov_stmt_refs: Оператор s модуля ctx → (регистры документа, которые он называет: строка – имя
// регистра, свойство с этим именем – Движения.Имя, РегистрыНакопления.Имя, Метаданные...; в процедурах, которые он
// зовёт, – тоже; переменные, которые он читает). Кеш – по оператору (модуль у оператора один).
func (e *Engine) movStmtRefs(s bsl.Stmt, ctx *base.ModuleCtx) mvRefs {
	if got, ok := e.movSrefs[s]; ok {
		return got
	}
	r := mvRefs{mvSet{}, mvSet{}}
	e.movWalkStmt(s, ctx, r.names, r.keys, 0)
	if e.movSrefs == nil {
		e.movSrefs = map[bsl.Stmt]mvRefs{}
	}
	e.movSrefs[s] = r
	return r
}

// movWalkStmt, movWalkBlock, movWalkExpr – mov_walk: обход дерева кортежей Python – дети оператора по порядку, кроме
// условий веток «Если» (ветка – кортеж (условие, блок, строка): обход берёт только блок). keys nil – переменные не
// нужны.
func (e *Engine) movWalkBlock(b bsl.Block, ctx *base.ModuleCtx, names, keys mvSet, depth int) {
	for _, s := range b {
		e.movWalkStmt(s, ctx, names, keys, depth)
	}
}

func (e *Engine) movWalkStmt(s bsl.Stmt, ctx *base.ModuleCtx, names, keys mvSet, depth int) {
	w := func(x bsl.Expr) {
		if x != nil {
			e.movWalkExpr(x, ctx, names, keys, depth)
		}
	}
	switch y := s.(type) {
	case *bsl.Set:
		w(y.Target)
		w(y.Value)
	case *bsl.Call:
		w(y.X)
	case *bsl.If:
		for _, br := range y.Branches {
			e.movWalkBlock(br.Body, ctx, names, keys, depth)
		}
		e.movWalkBlock(y.Else, ctx, names, keys, depth)
	case *bsl.Each:
		w(y.Coll)
		e.movWalkBlock(y.Body, ctx, names, keys, depth)
	case *bsl.For:
		w(y.From)
		w(y.To)
		e.movWalkBlock(y.Body, ctx, names, keys, depth)
	case *bsl.While:
		w(y.Cond)
		e.movWalkBlock(y.Body, ctx, names, keys, depth)
	case *bsl.Try:
		e.movWalkBlock(y.Body, ctx, names, keys, depth)
		e.movWalkBlock(y.Except, ctx, names, keys, depth)
	case *bsl.Ret:
		w(y.X)
	case *bsl.Raise:
		w(y.X)
	}
}

func (e *Engine) movWalkExpr(x bsl.Expr, ctx *base.ModuleCtx, names, keys mvSet, depth int) {
	regs := e.movNamesGet()
	switch y := x.(type) {
	case *bsl.C:
		if s, ok := y.V.(string); ok {
			if low := py.Lower(s); hasName(regs, low) {
				names[low] = struct{}{}
			}
		}
		return
	case *bsl.N:
		if keys != nil {
			keys[y.Key] = struct{}{}
		}
		return
	case *bsl.M:
		if hasName(regs, y.Key) {
			names[y.Key] = struct{}{}
		}
	case *bsl.F:
		if depth < movRefDepth {
			if to := e.movCallee(ctx, y.Fn); to != nil {
				mvUnion(names, e.movProcRefs(to.Ctx, to.Key, depth+1))
			}
		}
	}
	for _, c := range mvKids(x) {
		e.movWalkExpr(c, ctx, names, keys, depth)
	}
}

// mvKids – дети выражения (кортежи и списки Python по порядку, пропущенные аргументы – нет).
func mvKids(x bsl.Expr) []bsl.Expr {
	var out []bsl.Expr
	add := func(xs ...bsl.Expr) {
		for _, c := range xs {
			if c != nil {
				out = append(out, c)
			}
		}
	}
	switch y := x.(type) {
	case *bsl.M:
		add(y.X)
	case *bsl.I:
		add(y.X, y.Index)
	case *bsl.F:
		add(y.Fn)
		add(y.Args...)
	case *bsl.New:
		add(y.Args...)
	case *bsl.NewD:
		add(y.Args...)
	case *bsl.Cond:
		add(y.If, y.Then, y.Else)
	case *bsl.And:
		add(y.A, y.B)
	case *bsl.Or:
		add(y.A, y.B)
	case *bsl.Not:
		add(y.X)
	case *bsl.Neg:
		add(y.X)
	case *bsl.Op:
		add(y.A, y.B)
	}
	return out
}

// movCallee – _callee под try: куда ведёт вызов по тексту – модуль и процедура; встроенная, неизвестно или исключение
// – nil.
func (e *Engine) movCallee(ctx *base.ModuleCtx, fn bsl.Expr) *procTarget {
	var to *procTarget
	if err := base.CatchAny(func() { to = e.callee(ctx, fn) }); err != nil {
		return nil
	}
	if to == nil || to.Builtin || to.Ctx == nil {
		return nil
	}
	return to
}

// movProcRefs – mov_proc_refs: Регистры документа, которые называет процедура key модуля mctx (и те, что она зовёт,
// до MOV_REF_DEPTH).
func (e *Engine) movProcRefs(mctx *base.ModuleCtx, key string, depth int) mvSet {
	ck := mvPrefKey{mctx, key, depth}
	if got, ok := e.movPrefs[ck]; ok {
		return got
	}
	if e.movPrefs == nil {
		e.movPrefs = map[mvPrefKey]mvSet{}
	}
	e.movPrefs[ck] = mvSet{} // рекурсия – пока ничего
	names := mvSet{}
	if proc, ok := mctx.Procs.Get(key); ok && proc != nil {
		if ast, err := proc.AST(); err == nil {
			e.movWalkBlock(ast.Body, mctx, names, nil, depth)
		}
	}
	e.movPrefs[ck] = names
	return names
}

// movAssigned – mov_assigned: Переменные, которым блоки присваивают значение (на любой глубине), – ключи.
func (e *Engine) movAssigned(blocks []bsl.Block) mvSet {
	out := mvSet{}
	for _, b := range blocks {
		if len(b) == 0 {
			continue
		}
		k := ShadowKey{&b[0], len(b)}
		got, ok := e.movSets[k]
		if !ok {
			got = mvSet{}
			var walk func(b bsl.Block)
			walk = func(b bsl.Block) {
				for _, s := range b {
					switch y := s.(type) {
					case *bsl.Set:
						if n, ok := y.Target.(*bsl.N); ok {
							got[n.Key] = struct{}{}
						}
					case *bsl.If:
						for _, br := range y.Branches {
							walk(br.Body)
						}
						walk(y.Else)
					case *bsl.Each:
						walk(y.Body)
					case *bsl.For:
						walk(y.Body)
					case *bsl.While:
						walk(y.Body)
					case *bsl.Try:
						walk(y.Body)
						walk(y.Except)
					}
				}
			}
			walk(b)
			if e.movSets == nil {
				e.movSets = map[ShadowKey]mvSet{}
			}
			e.movSets[k] = got
		}
		mvUnion(out, got)
	}
	return out
}

// ---------- переключатели: ветки выбирают постоянное, дальше по нему решают, дойти ли до регистра ----------

// movSelect – mov_select: Условие s процедуры proc – переключатель (movSelTable). При каком исходе код доходит до
// регистров regs → {регистр: исход | skip | any}; регистра нет – вывести не удалось.
func (e *Engine) movSelect(proc *bsl.Proc, ctx *base.ModuleCtx, s *bsl.If, regs mvSet) map[string]mvHow {
	tab := e.movSelTable(proc, ctx)
	if tab == nil {
		return nil
	}
	j := slices.Index(tab.sels, s)
	if j < 0 {
		return nil
	}
	n := len(tab.sels)
	out := map[string]mvHow{}
	for low := range regs {
		f := make([]bool, len(tab.reach))
		all, some := true, false
		for c, got := range tab.reach {
			_, f[c] = got[low]
			all = all && f[c]
			some = some || f[c]
		}
		if all {
			out[low] = mvHow{skip: true}
			continue
		}
		if !some {
			continue // не нашли, где назван: зависит, исход неизвестен
		}
		var rel []int
		for i := range n {
			bit := 1 << (n - 1 - i)
			for c := range f {
				if f[c] != f[c^bit] {
					rel = append(rel, i)
					break
				}
			}
		}
		switch {
		case !slices.Contains(rel, j):
			out[low] = mvHow{skip: true}
		case len(rel) == 1:
			for c := range f {
				if f[c] {
					out[low] = mvHow{isBool: true, on: mvBit(c, j, n)}
					break
				}
			}
		default:
			out[low] = mvHow{rel: rel, terms: mvDNF(rel, f, n)}
		}
	}
	return out
}

// mvBit – исход переключателя i в наборе c (номер в порядке product((True, False), repeat=n)).
func mvBit(c, i, n int) bool { return c&(1<<(n-1-i)) == 0 }

// movSelPut – mov_sel_put: Регистр full решают несколько переключателей процедуры: когда решены все – одно условие
// «или» в mov_when {at первого, on: True, v – выполняется ли сейчас, any – ДНФ [[[номер в conds, исход]]], conds –
// условия переключателей}; прежние «в зависимости от» этих мест – убрать. Решены не все – false (пока «зависит»).
func (e *Engine) movSelPut(full string, how mvHow, proc *bsl.Proc, ctx *base.ModuleCtx, frame *base.Vars) bool {
	sels := e.movSelTable(proc, ctx).sels
	for _, i := range how.rel {
		if _, ok := e.movIfv[sels[i]]; !ok {
			return false
		}
	}
	conds, objs, reads := []*Dict{}, []string{}, []*Dict{}
	vs := make([]bool, len(how.rel))
	for n, i := range how.rel {
		x := sels[i]
		br := x.Branches[0]
		_, obj, rd := e.movCondRefs(br.Cond, frame, ctx)
		ot := e.movTypeVars(br.Cond, frame)
		vs[n] = e.movIfv[x]
		c := NewDict("at", ctx.Name+"."+proc.Name+":"+py.Str(int64(br.At)), "line", br.At, "src", mvSrcLine(proc, br.At),
			"v", vs[n])
		if len(obj) > 0 {
			c.Set("obj", mvStrsAny(obj))
		}
		if ot != nil {
			c.Set("otype", ot)
		}
		if len(rd) > 0 {
			c.Set("reads", mvDictsAny(rd))
		}
		conds = append(conds, c)
		for _, o := range obj {
			if !slices.Contains(objs, o) {
				objs = append(objs, o)
			}
		}
		for _, r := range rd {
			if !slices.ContainsFunc(reads, func(y *Dict) bool { return mvEq(y, r) }) {
				reads = append(reads, r)
			}
		}
	}
	if len(reads) == 0 {
		return false
	}
	idx := map[int]int{}
	for n, i := range how.rel {
		idx[i] = n
	}
	holds := false
	for _, t := range how.terms {
		ok := true
		for _, l := range t {
			if vs[idx[l.I]] != l.On {
				ok = false
				break
			}
		}
		if ok {
			holds = true
			break
		}
	}
	ats := map[string]bool{}
	for _, c := range conds {
		ats[dictGet(c, "at").(string)] = true
	}
	got := e.MovWhen[full]
	kept := got[:0:0]
	for _, y := range got {
		if !(dictGet(y, "on") == nil && ats[dictGet(y, "at").(string)]) {
			kept = append(kept, y)
		}
	}
	first := conds[0]
	dup := false
	for _, y := range kept {
		if dictGet(y, "at") == dictGet(first, "at") && truthy(dictGet(y, "any")) {
			dup = true
			break
		}
	}
	if len(kept) < movWhenMax && !dup {
		anyT := make([]any, len(how.terms))
		for k, t := range how.terms {
			lits := make([]any, len(t))
			for m, l := range t {
				lits[m] = []any{idx[l.I], l.On}
			}
			anyT[k] = lits
		}
		x := NewDict("at", dictGet(first, "at"), "module", ctx.Name, "proc", proc.Name, "line", dictGet(first, "line"),
			"src", dictGet(first, "src"), "on", true, "v", holds)
		if len(objs) > 0 {
			x.Set("obj", mvStrsAny(objs))
		}
		x.Set("reads", mvDictsAny(reads))
		x.Set("any", anyT)
		x.Set("conds", mvDictsAny(conds))
		kept = append(kept, x)
	}
	e.MovWhen[full] = kept
	return true
}

// mvStrsAny, mvDictsAny – списком JSON.
func mvStrsAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func mvDictsAny(xs []*Dict) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// movSelTable – mov_sel_table: Переключатели процедуры proc и куда при их исходах доходит код | nil. Переключатель –
// «Если ... Тогда ... Иначе ...» в теле процедуры (не вложенный), обе ветки которого не выходят и присваивают одной
// переменной разные постоянные; не больше MOV_SEL_MAX.
func (e *Engine) movSelTable(proc *bsl.Proc, ctx *base.ModuleCtx) *mvSelTab {
	if got, ok := e.movSels[proc]; ok {
		return got
	}
	if e.movSels == nil {
		e.movSels = map[*bsl.Proc]*mvSelTab{}
	}
	e.movSels[proc] = nil // рекурсия – переключателей нет
	var body bsl.Block
	if ast, err := proc.AST(); err == nil {
		body = ast.Body
	}
	var sels []*bsl.If
	for _, s := range body {
		x, ok := s.(*bsl.If)
		if !ok || len(x.Branches) != 1 || len(x.Else) == 0 {
			continue
		}
		a, b := mvLitSets(x.Branches[0].Body), mvLitSets(x.Else)
		for k, va := range a {
			if vb, ok := b[k]; ok && !mvPyEq(va, vb) {
				sels = append(sels, x)
				break
			}
		}
	}
	if len(sels) > movSelMax {
		sels = sels[:movSelMax]
	}
	var res *mvSelTab
	if len(sels) > 0 {
		n := len(sels)
		reach := make([]mvSet, 1<<n)
		for c := range reach {
			pick := map[*bsl.If]bool{}
			for i, x := range sels {
				pick[x] = mvBit(c, i, n)
			}
			reach[c], _, _ = e.movReach(body, ctx, nil, pick, 0)
		}
		res = &mvSelTab{sels, reach}
	}
	e.movSels[proc] = res
	return res
}

// movReach – mov_reach: Какие регистры документа называет код блока stmts модуля ctx (имена в нижнем регистре), если
// переменные env – эти постоянные, а переключатели pick – эти исходы: ветки, условие которых по env известно, –
// только та, что исполнится; «Возврат» и «ВызватьИсключение» – дальше код не идёт; вызов процедуры – с постоянными
// аргументами в её параметрах (до MOV_REF_DEPTH уровней). Имена в самих условиях не считаются – это выбор, а не
// запись. → (имена, вышел ли блок, env после). env не меняется – новый словарь.
func (e *Engine) movReach(stmts bsl.Block, ctx *base.ModuleCtx, env map[string]any, pick map[*bsl.If]bool,
	depth int) (mvSet, bool, map[string]any) {
	names := mvSet{}
	expr := func(x bsl.Expr) {
		if x != nil {
			mvUnion(names, e.movReachExpr(x, ctx, env, depth))
		}
	}
	for _, s := range stmts {
		switch y := s.(type) {
		case *bsl.Ret:
			expr(y.X)
			return names, true, env
		case *bsl.Raise:
			expr(y.X)
			return names, true, env
		case *bsl.Set:
			expr(y.Value)
			if n, ok := y.Target.(*bsl.N); ok {
				nenv := make(map[string]any, len(env)+1)
				for k, v := range env {
					nenv[k] = v
				}
				if val := mvStatic(y.Value, nenv); val == mvNoVal {
					delete(nenv, n.Key)
				} else {
					nenv[n.Key] = val
				}
				env = nenv
			} else {
				expr(y.Target)
			}
		case *bsl.Call:
			expr(y.X)
		case *bsl.If:
			var sides []bsl.Block
			if on, ok := pick[y]; ok {
				if on {
					sides = []bsl.Block{y.Branches[0].Body}
				} else {
					sides = []bsl.Block{y.Else}
				}
			} else {
				broke := false
				for _, br := range y.Branches {
					t, _ := mvStatic(br.Cond, env).(bool)
					_, isB := mvStatic(br.Cond, env).(bool)
					if !isB || t {
						sides = append(sides, br.Body)
					}
					if isB && t {
						broke = true
						break
					}
				}
				if !broke {
					sides = append(sides, y.Else)
				}
			}
			var live []map[string]any
			for _, b := range sides {
				n, x, en := e.movReach(b, ctx, env, pick, depth)
				mvUnion(names, n)
				if !x {
					live = append(live, en)
				}
			}
			if len(live) == 0 {
				return names, true, env
			}
			nenv := map[string]any{}
			for k, v := range live[0] {
				keep := true
				for _, en := range live[1:] {
					if w, ok := en[k]; !ok || !mvPyEq(w, v) {
						keep = false
						break
					}
				}
				if keep {
					nenv[k] = v
				}
			}
			env = nenv
		case *bsl.Each, *bsl.For, *bsl.While, *bsl.Try:
			var blocks []bsl.Block
			switch z := y.(type) {
			case *bsl.Each:
				expr(z.Coll)
				blocks = []bsl.Block{z.Body}
			case *bsl.For:
				expr(z.From)
				expr(z.To)
				blocks = []bsl.Block{z.Body}
			case *bsl.While:
				expr(z.Cond)
				blocks = []bsl.Block{z.Body}
			case *bsl.Try:
				blocks = []bsl.Block{z.Body, z.Except}
			}
			for _, b := range blocks {
				n, _, _ := e.movReach(b, ctx, env, pick, depth)
				mvUnion(names, n)
			}
			gone := e.movAssigned(blocks)
			nenv := make(map[string]any, len(env))
			for k, v := range env {
				if _, ok := gone[k]; !ok {
					nenv[k] = v
				}
			}
			env = nenv
		}
	}
	return names, false, env
}

// movReachExpr – mov_reach_expr: Регистры, которые называет выражение (строка – имя регистра, Движения.Имя,
// РегистрыНакопления.Имя) и процедуры, которые оно зовёт, – с постоянными аргументами в параметрах (movReach).
func (e *Engine) movReachExpr(x bsl.Expr, ctx *base.ModuleCtx, env map[string]any, depth int) mvSet {
	regs := e.movNamesGet()
	names := mvSet{}
	todo := []bsl.Expr{x}
	for len(todo) > 0 {
		y := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch z := y.(type) {
		case *bsl.C:
			if s, ok := z.V.(string); ok {
				if low := py.Lower(s); hasName(regs, low) {
					names[low] = struct{}{}
				}
			}
			continue
		case *bsl.N:
			continue
		case *bsl.M:
			if hasName(regs, z.Key) {
				names[z.Key] = struct{}{}
			}
		case *bsl.F:
			if depth < movRefDepth {
				mvUnion(names, e.movReachCall(z, ctx, env, depth))
			}
		}
		todo = append(todo, mvKids(y)...)
	}
	return names
}

// movReachCall – mov_reach_call: Вызов процедуры модуля в movReach: её тело с постоянными аргументами (и значениями по
// умолчанию) в параметрах; кеш – по процедуре, постоянным и уровню.
func (e *Engine) movReachCall(x *bsl.F, ctx *base.ModuleCtx, env map[string]any, depth int) mvSet {
	to := e.movCallee(ctx, x.Fn)
	if to == nil {
		return mvSet{}
	}
	proc, ok := to.Ctx.Procs.Get(to.Key)
	if !ok || proc == nil {
		return mvSet{}
	}
	ast, err := proc.AST()
	if err != nil {
		return mvSet{}
	}
	bind := map[string]any{}
	for i, p := range ast.Params {
		var a bsl.Expr
		if i < len(x.Args) {
			a = x.Args[i]
		}
		var val any = mvNoVal
		if a != nil {
			val = mvStatic(a, env)
		} else if p.Default != nil {
			val = mvStatic(p.Default, nil)
		}
		if val != mvNoVal {
			bind[p.Key] = val
		}
	}
	ck := mvRcallKey{proc, mvBindKey(bind), depth}
	if got, ok := e.movRcall[ck]; ok {
		return got
	}
	if e.movRcall == nil {
		e.movRcall = map[mvRcallKey]mvSet{}
	}
	e.movRcall[ck] = mvSet{} // рекурсия – ничего
	got, _, _ := e.movReach(ast.Body, to.Ctx, bind, nil, depth+1)
	e.movRcall[ck] = got
	return got
}

// mvBindKey – repr(sorted(bind.items())): ключи по возрастанию, значения – repr Python (Истина и 1, 1 и 1.0 – разные).
func mvBindKey(bind map[string]any) string {
	keys := make([]string, 0, len(bind))
	for k := range bind {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte(0)
		b.WriteString(mvRepr(bind[k]))
		b.WriteByte(0)
	}
	return b.String()
}

// mvRepr – repr постоянного выражения.
func mvRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return py.ReprStr(x)
	case bool, int64, *big.Int, float64:
		return py.Str(x)
	}
	panic("mvRepr: не постоянное")
}

// mvLitSets – _lit_sets: Переменные, которым блок (ветка) присваивает постоянное на верхнем уровне, → {ключ:
// значение} (последнее присваивание; ветка, которая выходит из процедуры, – ничего).
func mvLitSets(block bsl.Block) map[string]any {
	out := map[string]any{}
	if len(block) == 0 || mvExits(block) {
		return out
	}
	for _, s := range block {
		y, ok := s.(*bsl.Set)
		if !ok {
			continue
		}
		n, ok := y.Target.(*bsl.N)
		if !ok {
			continue
		}
		if c, ok := y.Value.(*bsl.C); ok && mvConst(c.V) {
			out[n.Key] = c.V
		} else {
			delete(out, n.Key)
		}
	}
	return out
}

// mvConst – None, str, int, float, bool.
func mvConst(v any) bool {
	switch v.(type) {
	case nil, string, bool, int64, *big.Int, float64:
		return true
	}
	return false
}

// mvNum – число Python (bool – как int); иначе ok = false.
func mvNum(v any) (any, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return int64(1), true
		}
		return int64(0), true
	case int64, *big.Int, float64:
		return x, true
	}
	return nil, false
}

// mvPyEq – «==» Python постоянных: 1 == True == 1.0, строка – только строке, None – только None.
func mvPyEq(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if sa, ok := a.(string); ok {
		sb, ok := b.(string)
		return ok && sa == sb
	}
	na, oka := mvNum(a)
	nb, okb := mvNum(b)
	return oka && okb && py.Eq(na, nb)
}

// mvRealNum – isinstance(x, (int, float)) and not isinstance(x, bool).
func mvRealNum(v any) bool {
	switch v.(type) {
	case int64, *big.Int, float64:
		return true
	}
	return false
}

// mvSameType – type(a) is type(b) (int64 и *big.Int – оба int Python).
func mvSameType(a, b any) bool {
	switch a.(type) {
	case nil:
		return b == nil
	case string:
		_, ok := b.(string)
		return ok
	case bool:
		_, ok := b.(bool)
		return ok
	case int64, *big.Int:
		return py.IsInt(b)
	case float64:
		_, ok := b.(float64)
		return ok
	}
	return false
}

// mvStatic – _static: Значение выражения встроенного языка по постоянным env (переменная → значение) без исполнения:
// постоянное, переменная из env, «=» / «<>» / «<» / «>» над известными, И / ИЛИ / НЕ (трёхзначно), ЗначениеЗаполнено,
// ПустаяСтрока, «?(...)» → значение | mvNoVal.
func mvStatic(x bsl.Expr, env map[string]any) any {
	switch y := x.(type) {
	case *bsl.C:
		return y.V
	case *bsl.N:
		if v, ok := env[y.Key]; ok {
			return v
		}
		return mvNoVal
	case *bsl.Not:
		if b, ok := mvStatic(y.X, env).(bool); ok {
			return !b
		}
		return mvNoVal
	case *bsl.And:
		return mvStatic3(mvStatic(y.A, env), mvStatic(y.B, env), false)
	case *bsl.Or:
		return mvStatic3(mvStatic(y.A, env), mvStatic(y.B, env), true)
	case *bsl.Op:
		switch y.Sign {
		case "=", "<>", "<", ">", "<=", ">=":
		default:
			return mvNoVal
		}
		a, b := mvStatic(y.A, env), mvStatic(y.B, env)
		if a == mvNoVal || b == mvNoVal {
			return mvNoVal
		}
		if y.Sign == "=" || y.Sign == "<>" {
			same := mvSameType(a, b) || mvRealNum(a) && mvRealNum(b)
			eq := same && mvPyEq(a, b)
			if y.Sign == "=" {
				return eq
			}
			return !eq
		}
		var c int
		sa, aStr := a.(string)
		sb, bStr := b.(string)
		switch {
		case mvRealNum(a) && mvRealNum(b):
			c, _ = py.Compare(a, b)
		case aStr && bStr:
			c = strings.Compare(sa, sb)
		default:
			return mvNoVal
		}
		switch y.Sign {
		case "<":
			return c < 0
		case ">":
			return c > 0
		case "<=":
			return c <= 0
		}
		return c >= 0
	case *bsl.F:
		n, ok := y.Fn.(*bsl.N)
		if !ok || len(y.Args) != 1 || y.Args[0] == nil {
			return mvNoVal
		}
		a := mvStatic(y.Args[0], env)
		switch n.Key {
		case "значениезаполнено", "valueisfilled":
			if a == nil {
				return false
			}
			if s, ok := a.(string); ok {
				return py.Strip(s) != ""
			}
			if mvRealNum(a) {
				return !py.IsZero(a)
			}
			return mvNoVal
		case "пустаястрока", "isblankstring":
			if s, ok := a.(string); ok {
				return py.Strip(s) == ""
			}
		}
		return mvNoVal
	case *bsl.Cond:
		c, ok := mvStatic(y.If, env).(bool)
		if !ok {
			return mvNoVal
		}
		if c {
			return mvStatic(y.Then, env)
		}
		return mvStatic(y.Else, env)
	}
	return mvNoVal
}

// mvStatic3 – И / ИЛИ трёхзначно: «или» с истиной – истина, «и» с ложью – ложь; оба известны – другое; иначе
// неизвестно.
func mvStatic3(a, b any, stop bool) any {
	x, aok := a.(bool)
	y, bok := b.(bool)
	if aok && x == stop || bok && y == stop {
		return stop
	}
	if aok && bok {
		return !stop
	}
	return mvNoVal
}

// mvDNF – _dnf: Где код доходит до регистра (f: исходы всех n переключателей → bool; зависит только от переключателей
// rel) → кратчайшая ДНФ над rel: простые импликанты, наименьшее покрытие (первое в порядке перебора Python).
func mvDNF(rel []int, f []bool, n int) [][]mvLit {
	k := len(rel)
	// ones – наборы исходов rel, где доходит (номер – как у product((True, False), repeat=k))
	ones := map[int]bool{}
	for c, hit := range f {
		if hit {
			m := 0
			for t, i := range rel {
				if !mvBit(c, i, n) {
					m |= 1 << (k - 1 - t)
				}
			}
			ones[m] = true
		}
	}
	type imp struct {
		pat   []int8 // 1 – да, 0 – нет, -1 – любой
		cover []bool // по номерам наборов k
	}
	var imps []imp
	pat := make([]int8, k)
	total := 1
	for range k {
		total *= 3
	}
	for p := range total {
		// product((True, False, None), repeat=k): первый – медленнее всех
		q := p
		for t := k - 1; t >= 0; t-- {
			pat[t] = [3]int8{1, 0, -1}[q%3]
			q /= 3
		}
		cover := make([]bool, 1<<k)
		ok := true
		for m := range cover {
			match := true
			for t := range k {
				on := m&(1<<(k-1-t)) == 0
				if pat[t] >= 0 && (pat[t] == 1) != on {
					match = false
					break
				}
			}
			cover[m] = match
			if match && !ones[m] {
				ok = false
			}
		}
		if ok {
			imps = append(imps, imp{slices.Clone(pat), cover})
		}
	}
	subset := func(a, b []bool) bool { // a < b – строгое подмножество
		strict := false
		for m := range a {
			if a[m] && !b[m] {
				return false
			}
			if b[m] && !a[m] {
				strict = true
			}
		}
		return strict
	}
	var primes []imp
	for _, x := range imps {
		prime := true
		for _, y := range imps {
			if subset(x.cover, y.cover) {
				prime = false
				break
			}
		}
		if prime {
			primes = append(primes, x)
		}
	}
	var best []imp
	bestLits := -1
	sub := make([]int, 0, len(primes))
	var comb func(start, left int)
	comb = func(start, left int) {
		if left == 0 {
			union := map[int]bool{}
			lits := 0
			for _, i := range sub {
				for m, c := range primes[i].cover {
					if c {
						union[m] = true
					}
				}
				for _, x := range primes[i].pat {
					if x >= 0 {
						lits++
					}
				}
			}
			if len(union) != len(ones) {
				return
			}
			for m := range union {
				if !ones[m] {
					return
				}
			}
			if bestLits < 0 || lits < bestLits {
				bestLits = lits
				best = best[:0]
				for _, i := range sub {
					best = append(best, primes[i])
				}
			}
			return
		}
		for i := start; i <= len(primes)-left; i++ {
			sub = append(sub, i)
			comb(i+1, left-1)
			sub = sub[:len(sub)-1]
		}
	}
	for size := 1; size <= len(primes); size++ {
		comb(0, size)
		if bestLits >= 0 {
			break
		}
	}
	out := [][]mvLit{}
	for _, p := range best {
		t := []mvLit{}
		for i, x := range p.pat {
			if x >= 0 {
				t = append(t, mvLit{rel[i], x == 1})
			}
		}
		out = append(out, t)
	}
	return out
}
