// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/values.py: процедура для вывода (_Proc) – операторы по порядку с определениями переменных на входе
// в каждый, проверки типа веток; разбор выражений без вывода значений (_own, _calls, _root, _carriers, ...).
package flows

import (
	"reflect"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// venv – определения переменных: имя (или «х.поле») → номера операторов-присваиваний по возрастанию; valInit –
// значение на входе процедуры, меньше – проверка типа ветки. Порядок ключей – как у dict Python; словарь после
// публикации не меняется (каждая перемена – новый словарь).
type venv = py.Dict[string, []int]

func envGet(e *venv, k string) []int {
	if v, ok := e.Get(k); ok {
		return v
	}
	return valAtInit
}

// envAssign – _assign: определения после присваивания переменной; её поля («х.поле») – уже другого значения.
func envAssign(env *venv, v string, defs []int) *venv {
	pre := v + "."
	has := false
	for _, k := range env.Keys() {
		if strings.HasPrefix(k, pre) {
			has = true
			break
		}
	}
	if !has {
		out := env.CopyKeys()
		out.Set(v, defs)
		return out
	}
	out := py.NewDict[string, []int]()
	for k, d := range env.All() {
		if !strings.HasPrefix(k, pre) {
			out.Append(k, d)
		}
	}
	out.Set(v, defs)
	return out
}

// envWith – {**env, k: defs}.
func envWith(env *venv, k string, defs []int) *venv {
	out := env.CopyKeys()
	out.Set(k, defs)
	return out
}

// envJoin – _join: определения после слияния путей; переменной нет на одном из путей – на нём значение на входе.
// Ключи нового словаря – по возрастанию (порядок set Python – стенд ставит его тем же).
func envJoin(envs []*venv) *venv {
	n := 0
	for _, e := range envs {
		if e != nil {
			envs[n] = e
			n++
		}
	}
	envs = envs[:n]
	if n == 0 {
		return nil
	}
	first, same := envs[0], true
	for _, e := range envs[1:] {
		if e != first {
			same = false
			break
		}
	}
	if same {
		return first
	}
	seen := map[string]bool{}
	var keys []string
	for _, e := range envs {
		for _, k := range e.Keys() {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	slices.Sort(keys)
	out := py.NewDict[string, []int]()
	out.Grow(len(keys))
	for _, k := range keys {
		var acc []int
		for _, e := range envs {
			acc = intsUnion(acc, envGet(e, k))
		}
		out.Append(k, acc)
	}
	return out
}

// envEq – dict == dict.
func envEq(a, b *venv) bool {
	if a == b {
		return true
	}
	if a.Len() != b.Len() {
		return false
	}
	for k, v := range a.All() {
		w, ok := b.Get(k)
		if !ok || !slices.Equal(v, w) {
			return false
		}
	}
	return true
}

// intsUnion – объединение возрастающих наборов.
func intsUnion(a, b []int) []int {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 || slices.Equal(a, b) {
		return a
	}
	out := make([]int, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			out = append(out, a[i])
			i++
		case a[i] > b[j]:
			out = append(out, b[j])
			j++
		default:
			out = append(out, a[i])
			i++
			j++
		}
	}
	return append(append(out, a[i:]...), b[j:]...)
}

func intsHas(a []int, x int) bool {
	_, ok := slices.BinarySearch(a, x)
	return ok
}

func intsMeet(a, b []int) bool {
	for _, x := range a {
		if intsHas(b, x) {
			return true
		}
	}
	return false
}

// ---------- проверки типа ----------

// valGVar – переменная проверки: имя («х», «х.поле») или ("tv", Т) – Т хранит ТипЗнч(Х).
type valGVar struct {
	name string
	tv   bool
}

// valSpec – тип проверки: имя из Тип("...") или ("e", выражение) – тип, который вычисляют.
type valSpec struct {
	name string
	e    bsl.Expr
}

type valGuard struct {
	v     valGVar
	typ   []valSpec
	sense bool
}

// valGuardRec – проверка ветки (_Proc.guards): что доходит до неё, типы, верно ли, переменная, определения на ней.
type valGuardRec struct {
	base  []int
	typ   []valSpec
	sense bool
	key   string
	env   *venv
}

func valIsTypeOf(e bsl.Expr) (bsl.Expr, bool) {
	f, ok := e.(*bsl.F)
	if !ok || len(f.Args) != 1 || f.Args[0] == nil {
		return nil, false
	}
	if n, ok := f.Fn.(*bsl.N); ok && (n.Key == "типзнч" || n.Key == "typeof") {
		return f.Args[0], true
	}
	return nil, false
}

// valTypeLit – Тип("...") → имя.
func valTypeLit(e bsl.Expr) (string, bool) {
	f, ok := e.(*bsl.F)
	if !ok || len(f.Args) != 1 || f.Args[0] == nil {
		return "", false
	}
	n, ok := f.Fn.(*bsl.N)
	if !ok || n.Key != "тип" && n.Key != "type" {
		return "", false
	}
	c, ok := f.Args[0].(*bsl.C)
	if !ok {
		return "", false
	}
	s, ok := c.V.(string)
	return s, ok
}

// valGuards – _guards: проверки типа в условии (ТипЗнч(Х) = Т, <>, НЕ, И, ИЛИ) → (когда истинно, когда ложно).
func valGuards(c bsl.Expr) ([]valGuard, []valGuard) {
	switch x := c.(type) {
	case *bsl.Not:
		yes, no := valGuards(x.X)
		return no, yes
	case *bsl.And:
		ya, _ := valGuards(x.A)
		yb, _ := valGuards(x.B)
		return append(slices.Clip(ya), yb...), nil
	case *bsl.Or:
		ya, na := valGuards(x.A)
		yb, nb := valGuards(x.B)
		no := append(slices.Clip(na), nb...)
		if len(ya) == 1 && len(yb) == 1 && ya[0].v == yb[0].v && ya[0].sense && yb[0].sense {
			typ := append(slices.Clip(ya[0].typ), yb[0].typ...)
			return []valGuard{{ya[0].v, typ, true}}, no
		}
		return nil, no
	case *bsl.Op:
		if x.Sign != "=" && x.Sign != "<>" {
			return nil, nil
		}
		eq := x.Sign == "="
		sides := [2]bsl.Expr{x.A, x.B}
		of := -1
		for j, s := range sides {
			if _, ok := valIsTypeOf(s); ok {
				of = j
				break
			}
		}
		if of < 0 { // Т = Тип("...") – Т может хранить ТипЗнч(Х) (_checked)
			lit := -1
			for j, s := range sides {
				if _, ok := valTypeLit(s); ok {
					lit = j
					break
				}
			}
			if lit < 0 {
				return nil, nil
			}
			n, ok := sides[1-lit].(*bsl.N)
			if !ok {
				return nil, nil
			}
			typ, _ := valTypeLit(sides[lit])
			v := valGVar{n.Key, true}
			return []valGuard{{v, []valSpec{{name: typ}}, eq}}, []valGuard{{v, []valSpec{{name: typ}}, !eq}}
		}
		arg, _ := valIsTypeOf(sides[of])
		other := sides[1-of]
		name := ""
		switch a := arg.(type) {
		case *bsl.N:
			name = a.Key
		case *bsl.M:
			if n, ok := a.X.(*bsl.N); ok {
				name = n.Key + "." + a.Key
			}
		}
		spec := valSpec{e: other}
		if s, ok := valTypeLit(other); ok {
			spec = valSpec{name: s}
		}
		if name != "" {
			v := valGVar{name: name}
			return []valGuard{{v, []valSpec{spec}, eq}}, []valGuard{{v, []valSpec{spec}, !eq}}
		}
	}
	return nil, nil
}

// ---------- процедура ----------

// ValStmt – оператор процедуры и определения переменных на входе в него.
type ValStmt struct {
	S   bsl.Stmt
	Env *venv
}

type valRet struct {
	x   bsl.Expr
	env *venv
}

type valSite struct {
	cond bsl.Expr
	yes  bool
	n    int
	key  string
}

// ValProc – процедура для вывода (_Proc): операторы по порядку (Stmts) с определениями на входе в каждый, Возврат
// функции, параметры, чей модуль.
type ValProc struct {
	Path, Side, Key, Name string
	Params                []string
	Defaults              []bsl.Expr
	Module                *bsl.Module
	Stmts                 []ValStmt
	locals, mvars         map[string]bool
	own                   Typ
	hasOwn, form          bool
	rets                  []valRet
	calls                 []ValCall
	callsOK               bool
	guards                map[int]*valGuardRec
	// place – номер узла Новый и вызова по порядку операторов, выражений и обхода (место коллекции ("e"|"call",
	// узел)); placeAt – оператор, где узел встречается первым (_alloc_at)
	place, placeAt map[bsl.Expr]int
	// стройка
	at    map[bsl.Stmt]int
	tries []*[2]*venv
	loops []*[2][]*venv
	sites map[valSite]int
}

func newValProc(path, side string, proc *bsl.Proc, mod *bsl.Module) (*ValProc, error) {
	ast, err := proc.AST()
	if err != nil {
		return nil, err
	}
	locals, err := proc.Locals()
	if err != nil {
		return nil, err
	}
	p := &ValProc{Path: path, Side: side, Key: proc.Key, Name: proc.Name, Module: mod,
		locals: map[string]bool{}, mvars: map[string]bool{}, guards: map[int]*valGuardRec{}}
	for _, x := range ast.Params {
		p.Params = append(p.Params, x.Key)
		p.Defaults = append(p.Defaults, x.Default)
	}
	for _, x := range locals {
		p.locals[x] = true
	}
	for _, x := range mod.Vars {
		p.mvars[x] = true
	}
	if m := valObjModule.Search(path); m != nil {
		kind := valDirKind[m.Group(1)]
		if ObjNames.Has(kind) || valDataKinds[kind] {
			p.own, p.hasOwn = Typ{kind, py.Lower(m.Group(2))}, true
		}
	}
	p.form = strings.HasSuffix(path, "/Ext/Form/Module.bsl")
	p.at, p.sites = map[bsl.Stmt]int{}, map[valSite]int{}
	p.walk(ast.Body, py.NewDict[string, []int]())
	p.at, p.tries, p.loops, p.sites = nil, nil, nil, nil
	p.number()
	return p, nil
}

// number – номера узлов Новый и вызова (place) и оператор их первого вхождения (placeAt).
func (p *ValProc) number() {
	p.place, p.placeAt = map[bsl.Expr]int{}, map[bsl.Expr]int{}
	for i, st := range p.Stmts {
		for _, o := range valOwn(st.S) {
			valWalk(o.e, func(e bsl.Expr) {
				switch e.(type) {
				case *bsl.New, *bsl.F:
					if _, ok := p.place[e]; !ok {
						p.place[e] = len(p.place)
						p.placeAt[e] = i
					}
				}
			})
		}
	}
}

func (p *ValProc) placeOf(e bsl.Expr) int {
	if n, ok := p.place[e]; ok {
		return n
	}
	return -1
}

func (p *ValProc) walk(b bsl.Block, env *venv) *venv {
	for _, s := range b {
		if env == nil {
			p.stmt(s, py.NewDict[string, []int]()) // после Возврат: недостижимо, значения – на входе
			continue
		}
		env = p.stmt(s, env)
	}
	return env
}

func (p *ValProc) record(s bsl.Stmt, env *venv) int {
	i, ok := p.at[s]
	if !ok {
		i = len(p.Stmts)
		p.at[s] = i
		p.Stmts = append(p.Stmts, ValStmt{s, env})
	} else {
		p.Stmts[i].Env = env // проход цикла: определений только больше
	}
	for _, acc := range p.tries { // [слитые определения точек Попытки, последние слитые]
		if acc[1] != env {
			acc[0], acc[1] = envJoin([]*venv{acc[0], env}), env
		}
	}
	return i
}

func (p *ValProc) stmt(s bsl.Stmt, env *venv) *venv {
	i := p.record(s, env)
	switch x := s.(type) {
	case *bsl.Set:
		switch t := x.Target.(type) {
		case *bsl.N:
			return envAssign(env, t.Key, []int{i})
		case *bsl.M:
			if n, ok := t.X.(*bsl.N); ok { // Х.Поле = ...: поле переменной – как переменная «х.поле»
				return envWith(env, n.Key+"."+t.Key, []int{i})
			}
		}
		return env
	case *bsl.Var:
		out := env.CopyKeys()
		for _, n := range x.Names {
			out.Set(n, []int{})
		}
		return out
	case *bsl.If: // ветка – при истинном условии, следующие – при ложных прежних: проверки типа сужают
		var outs []*venv
		for bi := range x.Branches {
			br := &x.Branches[bi]
			yes, no := valGuards(br.Cond)
			outs = append(outs, p.walk(br.Body, p.refine(env, yes, br.Cond, true)))
			env = p.refine(env, no, br.Cond, false)
		}
		last := env
		if x.HasElse {
			last = p.walk(x.Else, env)
		}
		return envJoin(append(outs, last))
	case *bsl.Each:
		return p.loop(i, x.Var, x.Body, env)
	case *bsl.For:
		return p.loop(i, x.Var, x.Body, env)
	case *bsl.While:
		return p.loop(i, "", x.Body, env)
	case *bsl.Try:
		acc := &[2]*venv{env, env}
		p.tries = append(p.tries, acc)
		out := p.walk(x.Body, env)
		p.tries = p.tries[:len(p.tries)-1]
		return envJoin([]*venv{out, p.walk(x.Except, envJoin([]*venv{acc[0], out}))})
	case *bsl.Ret:
		p.rets = append(p.rets, valRet{x.X, env})
		return nil
	case *bsl.Raise:
		return nil
	case *bsl.Brk:
		if len(p.loops) > 0 {
			top := p.loops[len(p.loops)-1]
			top[0] = append(top[0], env)
		}
		return nil
	case *bsl.Cont:
		if len(p.loops) > 0 {
			top := p.loops[len(p.loops)-1]
			top[1] = append(top[1], env)
		}
		return nil
	}
	return env
}

// refine – определения в ветке после проверок типа условия: у проверки места – один номер на все проходы цикла (что
// доходит до неё – сливается), иначе цикл с проверкой не сходится.
func (p *ValProc) refine(env *venv, guards []valGuard, cond bsl.Expr, yes bool) *venv {
	for n, g := range guards {
		for _, key := range p.checked(env, g.v) {
			at, base := valSite{cond, yes, n, key}, envGet(env, key)
			id, ok := p.sites[at]
			if !ok {
				id = valInit - 1 - len(p.guards)
				p.sites[at] = id
				p.guards[id] = &valGuardRec{base, g.typ, g.sense, key, env}
			} else { // проход цикла: к ней доходит и она сама с прошлого – проверять снова незачем
				old := p.guards[id]
				var rest []int
				for _, x := range base {
					if x != id {
						rest = append(rest, x)
					}
				}
				p.guards[id] = &valGuardRec{intsUnion(old.base, rest), g.typ, g.sense, key,
					envJoin([]*venv{old.env, env})}
			}
			env = envWith(env, key, []int{id})
		}
	}
	return env
}

// checked – переменные и поля, значение которых сужает проверка типа: сама переменная; ("tv", Т) – Т = ТипЗнч(Х): Х;
// копия Х = У, Х = У.Поле – и источник. Только если с присваивания их не меняли.
func (p *ValProc) checked(env *venv, v valGVar) []string {
	var out []string
	name := v.name
	if v.tv {
		e, d, ok := p.sole(env, v.name)
		if !ok {
			return out
		}
		arg, ok := valIsTypeOf(e)
		if !ok {
			return out
		}
		k, ok := valKey(arg)
		if !ok || k == "" || !p.same(env, arg, d) {
			return out
		}
		name = k
	}
	out = append(out, name)
	for !strings.Contains(name, ".") && len(out) < 3 {
		e, d, ok := p.sole(env, name)
		if !ok {
			break
		}
		k, ok := valKey(e)
		if !ok || k == "" || !p.same(env, e, d) || slices.Contains(out, k) {
			break
		}
		name = k
		out = append(out, name)
	}
	return out
}

// sole – единственное присваивание переменной, которое доходит (через проверки типа): (правая часть, номер).
func (p *ValProc) sole(env *venv, v string) (bsl.Expr, int, bool) {
	defs := valBases(p.guards, envGet(env, v))
	if len(defs) != 1 || defs[0] <= valInit {
		return nil, 0, false
	}
	d := defs[0]
	s, ok := p.Stmts[d].S.(*bsl.Set)
	if !ok {
		return nil, 0, false
	}
	if n, ok := s.Target.(*bsl.N); ok && n.Key == v {
		return s.Value, d, true
	}
	return nil, 0, false
}

// same – переменная (и поле) выражения e с оператора d не менялись.
func (p *ValProc) same(env *venv, e bsl.Expr, d int) bool {
	was := p.Stmts[d].Env
	key, _ := valKey(e)
	root, _ := valRoot(e)
	for _, k := range []string{root, key} {
		if !slices.Equal(valBases(p.guards, envGet(env, k)), valBases(p.guards, envGet(was, k))) {
			return false
		}
	}
	return true
}

func (p *ValProc) loop(i int, v string, body bsl.Block, env *venv) *venv {
	head := env
	var brk []*venv
	for range valLoops {
		p.loops = append(p.loops, &[2][]*venv{})
		start := head
		if v != "" {
			start = envAssign(head, v, []int{i})
		}
		out := p.walk(body, start)
		top := p.loops[len(p.loops)-1]
		p.loops = p.loops[:len(p.loops)-1]
		var cont []*venv
		brk, cont = top[0], top[1]
		nw := envJoin(append([]*venv{head, out}, cont...))
		if envEq(nw, head) {
			break
		}
		head = nw
	}
	return envJoin(append([]*venv{head}, brk...))
}

// valBases – _bases: присваивания (и valInit), которые доходят через проверки типа, по возрастанию.
func valBases(guards map[int]*valGuardRec, defs []int) []int {
	if len(defs) == 1 && defs[0] >= valInit {
		return defs
	}
	seen := map[int]bool{}
	todo := slices.Clone(defs)
	var out []int
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[x] {
			continue
		}
		seen[x] = true
		if x >= valInit {
			out = append(out, x)
		} else {
			todo = append(todo, guards[x].base...)
		}
	}
	slices.Sort(out)
	return out
}

// ---------- выражения без вывода ----------

type valOwnExpr struct {
	line int
	e    bsl.Expr
}

// valOwn – _own: выражения самого оператора (без вложенных блоков); условие ИначеЕсли – со своей строкой.
func valOwn(s bsl.Stmt) []valOwnExpr {
	switch x := s.(type) {
	case *bsl.Set:
		return []valOwnExpr{{x.At, x.Target}, {x.At, x.Value}}
	case *bsl.Call:
		return []valOwnExpr{{x.At, x.X}}
	case *bsl.If:
		out := make([]valOwnExpr, len(x.Branches))
		for i, b := range x.Branches {
			out[i] = valOwnExpr{b.At, b.Cond}
		}
		return out
	case *bsl.Each:
		return []valOwnExpr{{x.At, x.Coll}}
	case *bsl.For:
		return []valOwnExpr{{x.At, x.From}, {x.At, x.To}}
	case *bsl.While:
		return []valOwnExpr{{x.At, x.Cond}}
	case *bsl.Ret:
		if x.X != nil {
			return []valOwnExpr{{x.At, x.X}}
		}
	case *bsl.Raise:
		if x.X != nil {
			return []valOwnExpr{{x.At, x.X}}
		}
	}
	return nil
}

// valWalk – узлы выражения в прямом порядке (порядок элементов кортежа Python).
func valWalk(e bsl.Expr, f func(bsl.Expr)) {
	if e == nil {
		return
	}
	f(e)
	switch x := e.(type) {
	case *bsl.M:
		valWalk(x.X, f)
	case *bsl.I:
		valWalk(x.X, f)
		valWalk(x.Index, f)
	case *bsl.F:
		valWalk(x.Fn, f)
		for _, a := range x.Args {
			valWalk(a, f)
		}
	case *bsl.New:
		for _, a := range x.Args {
			valWalk(a, f)
		}
	case *bsl.NewD:
		for _, a := range x.Args {
			valWalk(a, f)
		}
	case *bsl.Cond:
		valWalk(x.If, f)
		valWalk(x.Then, f)
		valWalk(x.Else, f)
	case *bsl.And:
		valWalk(x.A, f)
		valWalk(x.B, f)
	case *bsl.Or:
		valWalk(x.A, f)
		valWalk(x.B, f)
	case *bsl.Not:
		valWalk(x.X, f)
	case *bsl.Neg:
		valWalk(x.X, f)
	case *bsl.Op:
		valWalk(x.A, f)
		valWalk(x.B, f)
	}
}

// valHas – _has: узел x (тот же узел разбора) – часть выражения e.
func valHas(e, x bsl.Expr) bool {
	found := false
	valWalk(e, func(y bsl.Expr) {
		if y == x {
			found = true
		}
	})
	return found
}

// valMembersOf – _members: свойства и методы переменной key в выражении (Х.Поле, Х.Метод()) → (ключ, имя).
func valMembersOf(e bsl.Expr, key string, out map[[2]string]bool) {
	valWalk(e, func(y bsl.Expr) {
		if m, ok := y.(*bsl.M); ok {
			if n, ok := m.X.(*bsl.N); ok && n.Key == key {
				out[[2]string{m.Key, m.Name}] = true
			}
		}
	})
}

// valRoot – _root: переменная в начале выражения (Х, Х.Поле, Х[0], Х.Метод()).
func valRoot(e bsl.Expr) (string, bool) {
	for e != nil {
		switch x := e.(type) {
		case *bsl.N:
			return x.Key, true
		case *bsl.M:
			e = x.X
		case *bsl.I:
			e = x.X
		case *bsl.F:
			m, ok := x.Fn.(*bsl.M)
			if !ok {
				return "", false
			}
			e = m.X
		default:
			return "", false
		}
	}
	return "", false
}

// valCarries – _carriers(e) & names: переменная из names, чьё значение или его часть может стать значением выражения
// (Х, Х.Поле, Х[0], Х.Метод(А), Ф(А), ?(у, А, Б), Новый Структура("К", А)); не арифметика и не сравнения.
func valCarries(e bsl.Expr, names map[string]bool) bool {
	switch x := e.(type) {
	case *bsl.N:
		return names[x.Key]
	case *bsl.M:
		return valCarries(x.X, names)
	case *bsl.I:
		return valCarries(x.X, names)
	case *bsl.Cond:
		return valCarries(x.Then, names) || valCarries(x.Else, names)
	case *bsl.F:
		if m, ok := x.Fn.(*bsl.M); ok && valCarries(m.X, names) {
			return true
		}
		return valCarriesArgs(x.Args, names)
	case *bsl.New:
		return valCarriesArgs(x.Args, names)
	case *bsl.NewD:
		return valCarriesArgs(x.Args, names)
	}
	return false
}

func valCarriesArgs(args []bsl.Expr, names map[string]bool) bool {
	for _, a := range args {
		if a != nil && valCarries(a, names) {
			return true
		}
	}
	return false
}

// valKey – _key: переменная или её поле в env (Х → "х", Х.Поле → "х.поле").
func valKey(e bsl.Expr) (string, bool) {
	switch x := e.(type) {
	case *bsl.N:
		return x.Key, true
	case *bsl.M:
		if n, ok := x.X.(*bsl.N); ok {
			return n.Key + "." + x.Key, true
		}
	}
	return "", false
}

// valFillCall – оператор-вызов Х.Добавить(...) / Х.Вставить(...): (вызов, метод).
func valFillCall(s bsl.Stmt) (*bsl.F, *bsl.M, bool) {
	c, ok := s.(*bsl.Call)
	if !ok {
		return nil, nil, false
	}
	f, ok := c.X.(*bsl.F)
	if !ok {
		return nil, nil, false
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok || !valFills[m.Key] {
		return f, nil, false
	}
	return f, m, true
}

// valCopyCall – оператор-вызов ЗаполнитьЗначенияСвойств(...).
func valCopyCall(s bsl.Stmt) (*bsl.F, bool) {
	c, ok := s.(*bsl.Call)
	if !ok {
		return nil, false
	}
	f, ok := c.X.(*bsl.F)
	if !ok {
		return nil, false
	}
	n, ok := f.Fn.(*bsl.N)
	return f, ok && valCopyProps[n.Key]
}

// valHolder – _holder: переменная, куда оператор кладёт значение (Х = ..., Х.Поле = ..., Для Каждого Х,
// Х.Добавить(...)).
func valHolder(s bsl.Stmt) (string, bool) {
	switch x := s.(type) {
	case *bsl.Set:
		return valRoot(x.Target)
	case *bsl.Each:
		return x.Var, true
	}
	if _, m, ok := valFillCall(s); ok {
		return valRoot(m.X)
	}
	return "", false
}

// valMutates – _mutates: оператор может поменять коллекцию из переменных mine.
func valMutates(s bsl.Stmt, mine map[string]bool) bool {
	if x, ok := s.(*bsl.Set); ok {
		switch t := x.Target.(type) {
		case *bsl.M:
			r, ok := valRoot(t.X)
			return ok && mine[r]
		case *bsl.I:
			r, ok := valRoot(t.X)
			return ok && mine[r]
		}
		return false
	}
	if _, m, ok := valFillCall(s); ok {
		r, ok := valRoot(m.X)
		return ok && mine[r]
	}
	if f, ok := valCopyCall(s); ok && len(f.Args) > 0 {
		r, ok := valRoot(f.Args[0])
		return ok && mine[r]
	}
	return false
}

// valCallsIn – _calls: вызовы в выражении, внешний – раньше вложенных.
func valCallsIn(e bsl.Expr, out []*bsl.F) []*bsl.F {
	switch x := e.(type) {
	case *bsl.F:
		out = append(out, x)
		out = valCallsIn(x.Fn, out)
		for _, a := range x.Args {
			out = valCallsIn(a, out)
		}
	case *bsl.M:
		out = valCallsIn(x.X, out)
	case *bsl.I:
		out = valCallsIn(x.X, out)
		out = valCallsIn(x.Index, out)
	case *bsl.New:
		for _, a := range x.Args {
			out = valCallsIn(a, out)
		}
	case *bsl.NewD:
		for _, a := range x.Args {
			out = valCallsIn(a, out)
		}
	case *bsl.Cond:
		out = valCallsIn(x.If, out)
		out = valCallsIn(x.Then, out)
		out = valCallsIn(x.Else, out)
	case *bsl.And:
		out = valCallsIn(x.A, out)
		out = valCallsIn(x.B, out)
	case *bsl.Or:
		out = valCallsIn(x.A, out)
		out = valCallsIn(x.B, out)
	case *bsl.Not:
		out = valCallsIn(x.X, out)
	case *bsl.Neg:
		out = valCallsIn(x.X, out)
	case *bsl.Op:
		out = valCallsIn(x.A, out)
		out = valCallsIn(x.B, out)
	}
	return out
}

// valExprEq – равенство выражений, как у кортежей Python (другой узел с тем же разбором – равен).
func valExprEq(a, b bsl.Expr) bool {
	return a == b || reflect.DeepEqual(a, b)
}

// ---------- для стенда и impact ----------

// OwnType – тип объекта модуля объекта (ЭтотОбъект); ok=false – не модуль объекта.
func (p *ValProc) OwnType() (Typ, bool) { return p.own, p.hasOwn }

// IsForm – модуль формы.
func (p *ValProc) IsForm() bool { return p.form }

// RetCount – операторов Возврат.
func (p *ValProc) RetCount() int { return len(p.rets) }

// GuardCount – проверок типа веток.
func (p *ValProc) GuardCount() int { return len(p.guards) }

// Canon – разбор деревом, как кортежи Python: [[вид оператора, строка, [[переменная, [определения]], ...]], ...] и
// проверки веток по возрастанию номера [[номер, [что доходит], [тип | ["e", выражение]], верно ли, переменная], ...].
func (p *ValProc) Canon() any {
	stmts := make([]any, len(p.Stmts))
	for i, st := range p.Stmts {
		env := []any{}
		for k, d := range st.Env.All() {
			env = append(env, []any{k, valInts(d)})
		}
		stmts[i] = []any{valStmtKind(st.S), st.S.Line(), env}
	}
	ids := make([]int, 0, len(p.guards))
	for g := range p.guards {
		ids = append(ids, g)
	}
	slices.Sort(ids)
	guards := make([]any, len(ids))
	for i, g := range ids {
		r := p.guards[g]
		specs := make([]any, len(r.typ))
		for j, s := range r.typ {
			if s.e == nil {
				specs[j] = s.name
			} else {
				specs[j] = []any{"e", s.e.Canon()}
			}
		}
		guards[i] = []any{g, valInts(r.base), specs, r.sense, r.key}
	}
	return []any{stmts, guards}
}

func valInts(xs []int) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// valStmtKind – вид оператора (первый элемент кортежа Python).
func valStmtKind(s bsl.Stmt) string {
	switch s.(type) {
	case *bsl.Set:
		return "set"
	case *bsl.Call:
		return "call"
	case *bsl.If:
		return "if"
	case *bsl.Each:
		return "each"
	case *bsl.For:
		return "for"
	case *bsl.While:
		return "while"
	case *bsl.Try:
		return "try"
	case *bsl.Ret:
		return "ret"
	case *bsl.Cont:
		return "cont"
	case *bsl.Brk:
		return "brk"
	case *bsl.Raise:
		return "raise"
	case *bsl.Var:
		return "var"
	}
	panic("valStmtKind")
}
