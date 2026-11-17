// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/witness.py (calls, proc_calls): вызовы процедур модуля с условиями пути.
package flows

import (
	"slices"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// CallGate – условие пути к вызову: строка условия и ветка (ранний выход выше – ложь).
type CallGate struct {
	Line   int
	Branch bool
}

// Canon – (строка, ветка), как кортеж Python.
func (g CallGate) Canon() any { return []any{g.Line, g.Branch} }

// WitnessCallee – вызываемая: ключ процедуры модуля (Key); процедура другого модуля из foreign (Path, Key); или
// ("?", Key, Recv) – чей метод, решает вызывающий (Recv – получатель через точку в нижнем регистре или модуль
// глобальной процедуры; HasRecv = false – None).
type WitnessCallee struct {
	Key     string
	Path    string
	Foreign bool
	Unknown bool
	Recv    string
	HasRecv bool
}

// Canon – строка | (путь, ключ) | ("?", ключ, получатель | None), как у Python.
func (c WitnessCallee) Canon() any {
	switch {
	case c.Unknown:
		var recv any
		if c.HasRecv {
			recv = c.Recv
		}
		return []any{"?", c.Key, recv}
	case c.Foreign:
		return []any{c.Path, c.Key}
	}
	return c.Key
}

// WitnessCall – вызов: вызываемая, строка, условия пути, метод платформы (HasMethod = false – None): вызов его
// обработчика (implied).
type WitnessCall struct {
	Callee    WitnessCallee
	Line      int
	Gates     []CallGate
	Method    string
	HasMethod bool
}

// Canon – (вызываемая, строка, [условия пути], метод | None).
func (c WitnessCall) Canon() any {
	gates := make([]any, len(c.Gates))
	for i, g := range c.Gates {
		gates[i] = g
	}
	var m any
	if c.HasMethod {
		m = c.Method
	}
	return []any{c.Callee, c.Line, gates, m}
}

// WitnessProcCalls – вызовы процедуры (ключ): имя, экспортная, вызовы (Parsed = false – процедура не разбирается:
// None).
type WitnessProcCalls struct {
	Key    string
	Name   string
	Export bool
	Calls  []WitnessCall
	Parsed bool
}

// WitnessCallsOpts – что ещё считать вызовом (calls, proc_calls). Implied – метод платформы (ключ) → процедуры
// модуля, которые он вызывает (ПроверитьЗаполнение() модуля объекта – обработчик проверки заполнения); Foreign –
// (получатель в нижнем регистре через точку, ключ процедуры) → вызываемые других модулей (путь, ключ) как есть;
// Methods – ключи методов объекта (AllMethods – любые): вызов «Получатель.Метод(» с другим получателем – ("?", ключ,
// получатель); Globals – процедура → глобальный модуль: вызов без имени модуля – ("?", ключ, модуль в нижнем
// регистре).
type WitnessCallsOpts struct {
	Implied    map[string][]string
	Foreign    map[[2]string][][2]string
	Methods    map[string]bool
	AllMethods bool
	Globals    map[string]string
}

// WitnessCallsCanon – ответ witness.calls в виде Python: {ключ: (имя, экспортная, [вызовы] | None)}.
func WitnessCallsCanon(ps []WitnessProcCalls) canon.Obj {
	out := make(canon.Obj, 0, len(ps))
	for _, p := range ps {
		out = append(out, canon.KV{K: p.Key, V: []any{p.Name, p.Export, WitnessCallsList(p.Calls, p.Parsed)}})
	}
	return out
}

// WitnessCallsList – вызовы в виде Python: [вызов] | None (не разбирается).
func WitnessCallsList(cs []WitnessCall, parsed bool) any {
	if !parsed {
		return nil
	}
	out := make([]any, len(cs))
	for i, c := range cs {
		out[i] = c
	}
	return out
}

// WitnessModuleCalls – witness.calls: вызовы процедур модуля в его процедурах (по порядку процедур модуля): вызов по
// имени и через ЭтотОбъект в любом выражении, с условиями пути – ветки и ранние выходы над ним, как у edits.
// Исключение Python не BslError – ошибка *WitnessError.
func WitnessModuleCalls(text string, o WitnessCallsOpts) (out []WitnessProcCalls, err error) {
	defer catchWitness(&err)
	m := wModule(text)
	for _, p := range m.Procs {
		cs, ok := wProcCalls(m, p.Key, o)
		out = append(out, WitnessProcCalls{p.Key, p.Name, p.Export(), cs, ok})
	}
	return out, nil
}

// WitnessProcCallsOf – witness.proc_calls: вызовы процедуры key модуля m (ok = false – не разбирается: None).
// Исключение Python не BslError – ошибка *WitnessError.
func WitnessProcCallsOf(m *bsl.Module, key string, o WitnessCallsOpts) (cs []WitnessCall, ok bool, err error) {
	defer catchWitness(&err)
	cs, ok = wProcCalls(m, key, o)
	return cs, ok, nil
}

type wCallCtx struct {
	procs   map[string]bool
	implied map[string][]string
	o       WitnessCallsOpts
}

func wProcCalls(m *bsl.Module, key string, o WitnessCallsOpts) ([]WitnessCall, bool) {
	procs := make(map[string]bool, len(m.Procs))
	for _, p := range m.Procs {
		procs[p.Key] = true
	}
	implied := map[string][]string{}
	for k, v := range o.Implied {
		if procs[k] {
			continue
		}
		var xs []string
		for _, x := range v {
			if procs[x] {
				xs = append(xs, x)
			}
		}
		implied[k] = xs
	}
	ast, ok := wAST(m.Proc(key))
	if !ok {
		return nil, false
	}
	out := []WitnessCall{}
	wCallsIn(ast.Body, &wCallCtx{procs, implied, o}, &out, nil)
	return out, true
}

func appendCallGates(g []CallGate, x ...CallGate) []CallGate { return append(slices.Clip(g), x...) }

// wCallsIn – вызовы процедур в блоке с условиями пути → out.
func wCallsIn(block bsl.Block, c *wCallCtx, out *[]WitnessCall, gates []CallGate) {
	pre := wPrefix(block, 1)
	for i, s := range block {
		g := gates
		for _, x := range pre[i] {
			g = appendCallGates(g, CallGate{x.B, x.Branch})
		}
		switch x := s.(type) {
		case *bsl.If:
			for _, br := range x.Branches {
				wCallees(br.Cond, br.At, g, c, out)
				wCallsIn(br.Body, c, out, appendCallGates(g, CallGate{br.At, true}))
				g = appendCallGates(g, CallGate{br.At, false})
			}
			wCallsIn(x.Else, c, out, g)
		case *bsl.While:
			wCallees(x.Cond, x.At, g, c, out)
			wCallsIn(x.Body, c, out, appendCallGates(g, CallGate{x.At, true}))
		case *bsl.Each:
			wCallees(x.Coll, x.At, g, c, out)
			wCallsIn(x.Body, c, out, g)
		case *bsl.For:
			wCallees(x.From, x.At, g, c, out)
			wCallees(x.To, x.At, g, c, out)
			wCallsIn(x.Body, c, out, g)
		case *bsl.Try:
			wCallsIn(x.Body, c, out, g)
			wCallsIn(x.Except, c, out, g)
		case *bsl.Set:
			wCallees(x.Target, x.At, g, c, out)
			wCallees(x.Value, x.At, g, c, out)
		case *bsl.Call:
			wCallees(x.X, x.At, g, c, out)
		case *bsl.Ret:
			wCallees(x.X, x.At, g, c, out)
		case *bsl.Raise:
			wCallees(x.X, x.At, g, c, out)
		}
	}
}

// wCallees – вызовы процедур в выражении (по имени, ЭтотОбъект.Имя, других модулей, методов объекта), внешний –
// раньше вложенных → out.
func wCallees(e bsl.Expr, line int, gates []CallGate, c *wCallCtx, out *[]WitnessCall) {
	add := func(callee WitnessCallee, method string, has bool) {
		*out = append(*out, WitnessCall{callee, line, slices.Clone(gates), method, has})
	}
	switch x := e.(type) {
	case nil:
		return
	case *bsl.F:
		key, name, ok := "", "", false
		switch fn := x.Fn.(type) {
		case *bsl.N:
			key, name, ok = fn.Key, fn.Name, true
		case *bsl.M:
			if n, isN := fn.X.(*bsl.N); isN && n.Key == "этотобъект" {
				key, name, ok = fn.Key, fn.Name, true
			}
		}
		_, isName := x.Fn.(*bsl.N)
		_, isImplied := c.implied[key]
		switch {
		case ok && c.procs[key]:
			add(WitnessCallee{Key: key}, "", false)
		case isName && ok:
			if mod, glob := c.o.Globals[key]; glob && !isImplied {
				add(WitnessCallee{Unknown: true, Key: key, Recv: py.Lower(mod), HasRecv: true}, "", false)
			}
		}
		if ok {
			for _, p := range c.implied[key] {
				add(WitnessCallee{Key: p}, name, true)
			}
		}
		if fn, isM := x.Fn.(*bsl.M); isM {
			if n, isN := fn.X.(*bsl.N); !isN || n.Key != "этотобъект" {
				q, hasQ := wQual(fn.X)
				if xs := c.o.Foreign[[2]string{q, fn.Key}]; hasQ && len(xs) > 0 {
					for _, t := range xs {
						add(WitnessCallee{Foreign: true, Path: t[0], Key: t[1]}, "", false)
					}
				} else if c.o.AllMethods || c.o.Methods[fn.Key] {
					add(WitnessCallee{Unknown: true, Key: fn.Key, Recv: q, HasRecv: hasQ}, "", false)
				}
			}
		}
		wCallees(x.Fn, line, gates, c, out)
		for _, a := range x.Args {
			wCallees(a, line, gates, c, out)
		}
	case *bsl.M:
		wCallees(x.X, line, gates, c, out)
	case *bsl.I:
		wCallees(x.X, line, gates, c, out)
		wCallees(x.Index, line, gates, c, out)
	case *bsl.New:
		for _, a := range x.Args {
			wCallees(a, line, gates, c, out)
		}
	case *bsl.NewD:
		for _, a := range x.Args {
			wCallees(a, line, gates, c, out)
		}
	case *bsl.Cond:
		wCallees(x.If, line, gates, c, out)
		wCallees(x.Then, line, gates, c, out)
		wCallees(x.Else, line, gates, c, out)
	case *bsl.And:
		wCallees(x.A, line, gates, c, out)
		wCallees(x.B, line, gates, c, out)
	case *bsl.Or:
		wCallees(x.A, line, gates, c, out)
		wCallees(x.B, line, gates, c, out)
	case *bsl.Not:
		wCallees(x.X, line, gates, c, out)
	case *bsl.Neg:
		wCallees(x.X, line, gates, c, out)
	case *bsl.Op:
		wCallees(x.A, line, gates, c, out)
		wCallees(x.B, line, gates, c, out)
	}
}

// wQual – получатель вызова – имя через точку в нижнем регистре («документы.заказ») | ok = false – не имя.
func wQual(e bsl.Expr) (string, bool) {
	switch x := e.(type) {
	case *bsl.N:
		return x.Key, true
	case *bsl.M:
		if q, ok := wQual(x.X); ok && q != "" {
			return q + "." + x.Key, true
		}
	}
	return "", false
}
