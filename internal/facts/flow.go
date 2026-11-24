// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package facts

import (
	"maps"
	"slices"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

type bindingKind uint8

const (
	unknown bindingKind = iota
	objectValue
	formValue
	referenceValue
	cancellation
	movements
	movementSet
)

type binding struct {
	kind bindingKind
	name string
}

type bindings map[string]binding

type walk struct {
	collector *collector
	module    *module
	proc      *bsl.Proc
	depth     int
}

func (c *collector) run(m *module, proc *bsl.Proc, args []binding, conditions []string, depth int) ([]bool, bool) {
	if c.runs == maxRuns {
		c.warn("Достигнут предел количества разборов процедур для одной карточки.")
		return nil, false
	}
	c.runs++
	ast, err := proc.AST()
	if err != nil {
		c.warn("Не удалось разобрать процедуру " + proc.Name + " в " + m.path)
		return nil, false
	}
	env := bindings{}
	if m.formObject != "" {
		env[m.formObject] = binding{kind: objectValue}
	}
	for _, key := range m.parsed.Vars {
		env[key] = binding{}
	}
	for i, param := range ast.Params {
		value := binding{}
		if i < len(args) {
			value = args[i]
		} else if depth == 0 && m.objectReceiver && cancellationParam(proc.Key, param.Key) {
			value.kind = cancellation
		}
		if value.kind == cancellation && param.ByVal {
			value = binding{}
		}
		env[param.Key] = value
	}
	w := walk{collector: c, module: m, proc: proc, depth: depth}
	w.block(ast.Body, env, conditions)
	if len(args) == 0 {
		return nil, true
	}
	locals := bsl.Locals(ast.Body)
	assigned := make([]bool, min(len(args), len(ast.Params)))
	for i := range assigned {
		p := ast.Params[i]
		assigned[i] = !p.ByVal && (env[p.Key] != args[i] || slices.Contains(locals, p.Key))
	}
	return assigned, true
}

func cancellationParam(proc, param string) bool {
	if param != "отказ" && param != "cancel" {
		return false
	}
	switch proc {
	case "передзаписью", "beforewrite", "призаписи", "onwrite", "передудалением", "beforedelete",
		"обработкапроведения", "posting", "обработкапроверкизаполнения", "fillcheckprocessing",
		"обработкаудаленияпроведения", "undoposting":
		return true
	}
	return false
}

func (w walk) add(kind, field, value string, line int, conditions []string) {
	w.collector.add(Fact{Kind: kind, Field: field, Value: value, Path: w.module.path, Line: line,
		Procedure: w.proc.Name, Conditions: conditions})
}

func (w walk) block(block bsl.Block, env bindings, conditions []string) bool {
	for _, stmt := range block {
		line := stmt.Line()
		read := func(expr bsl.Expr) { w.expression(expr, line, env, conditions) }
		switch s := stmt.(type) {
		case *bsl.Set:
			w.assign(s, env, conditions)
		case *bsl.Call:
			read(s.X)
		case *bsl.If:
			alternatives := w.branch(s, env, conditions)
			if len(alternatives) == 0 {
				return false
			}
			if len(alternatives) == 1 {
				conditions = alternatives[0].conditions
			}
			states := make([]bindings, 0, len(alternatives))
			for _, alternative := range alternatives {
				states = append(states, alternative.env)
			}
			merge(env, states...)
		case *bsl.Each:
			read(s.Coll)
			w.loop(s.Body, env, s.Var, conditions)
		case *bsl.For:
			read(s.From)
			read(s.To)
			w.loop(s.Body, env, s.Var, conditions)
		case *bsl.While:
			read(s.Cond)
			w.loop(s.Body, env, "", append(slices.Clone(conditions), display(s.Cond)))
		case *bsl.Try:
			exitTry := maps.Clone(env)
			continues := w.block(s.Body, exitTry, conditions)
			exception := bindings{}
			merge(exception, env, exitTry)
			catchContinues := w.block(s.Except, exception, append(slices.Clone(conditions), "Исключение"))
			switch {
			case continues && catchContinues:
				merge(env, exitTry, exception)
			case continues:
				merge(env, exitTry)
			case catchContinues:
				merge(env, exception)
			default:
				return false
			}
		case *bsl.Ret:
			read(s.X)
			return false
		case *bsl.Raise:
			read(s.X)
			return false
		case *bsl.Var:
			for _, name := range s.Names {
				env[name] = binding{}
			}
		}
	}
	return true
}

func (w walk) assign(s *bsl.Set, env bindings, conditions []string) {
	w.expression(s.Value, s.At, env, conditions)
	if field := w.field(s.Target, env); field != "" {
		w.add("write", field, display(s.Value), s.At, conditions)
		return
	}
	if target, ok := s.Target.(*bsl.N); ok {
		if env[target.Key].kind == cancellation {
			if value, ok := s.Value.(*bsl.C); ok && value.V == true {
				w.add("validation", target.Name, "Истина", s.At, conditions)
			}
			return
		}
		env[target.Key] = w.value(s.Value, env)
	} else if target, ok := s.Target.(*bsl.M); ok && (target.Key == "записывать" || target.Key == "write") {
		if set := w.value(target.X, env); set.kind == movementSet {
			w.add("movement", set.name, display(s.Target)+" = "+display(s.Value), s.At, conditions)
		}
	}
}

type alternative struct {
	env        bindings
	conditions []string
}

func (w walk) branch(stmt *bsl.If, env bindings, conditions []string) []alternative {
	var states []alternative
	remaining := slices.Clone(conditions)
	for _, branch := range stmt.Branches {
		w.expression(branch.Cond, branch.At, env, remaining)
		expr := display(branch.Cond)
		bodyConditions := append(slices.Clone(remaining), expr)
		body := maps.Clone(env)
		if w.block(branch.Body, body, bodyConditions) {
			states = append(states, alternative{body, bodyConditions})
		}
		remaining = append(remaining, "НЕ ("+expr+")")
	}
	otherwise := maps.Clone(env)
	if w.block(stmt.Else, otherwise, remaining) {
		states = append(states, alternative{otherwise, remaining})
	}
	return states
}

func (w walk) loop(block bsl.Block, env bindings, variable string, conditions []string) {
	iteration := maps.Clone(env)
	if variable != "" {
		iteration[variable] = binding{}
	}
	// An alias reassigned during an iteration may name a different object on the next one.
	forgetLoopAssignments(iteration, block)
	w.block(block, iteration, conditions)
	merge(env, env, iteration)
}

func forgetLoopAssignments(env bindings, block bsl.Block) {
	for _, name := range bsl.Locals(block) {
		if old, exists := env[name]; exists && old.kind != cancellation {
			env[name] = binding{}
		}
	}
}

func merge(env bindings, states ...bindings) {
	merged := bindings{}
	for _, state := range states {
		for name, value := range state {
			merged[name] = value
		}
	}
	for name, value := range merged {
		for _, state := range states {
			if state[name] != value {
				merged[name] = binding{}
				break
			}
		}
	}
	clear(env)
	maps.Copy(env, merged)
}

func (w walk) implicitObject(env bindings, name string) bool {
	_, shadowed := env[name]
	return w.module.objectReceiver && !shadowed
}

func (w walk) field(e bsl.Expr, env bindings) string {
	switch x := e.(type) {
	case *bsl.N:
		if w.implicitObject(env, x.Key) && w.collector.fields[x.Key] {
			return x.Name
		}
	case *bsl.M:
		if w.value(x.X, env).kind == objectValue && w.collector.fields[x.Key] {
			return x.Name
		}
	}
	return ""
}

func (w walk) value(e bsl.Expr, env bindings) binding {
	switch x := e.(type) {
	case *bsl.N:
		if _, shadowed := env[x.Key]; w.module.formObject != "" && !shadowed && (x.Key == "этотобъект" || x.Key == "thisobject") {
			return binding{kind: formValue, name: w.module.formObject}
		}
		if w.implicitObject(env, x.Key) {
			switch x.Key {
			case "этотобъект", "thisobject":
				return binding{kind: objectValue}
			case "ссылка", "ref":
				return binding{kind: referenceValue}
			case "движения", "movements", "registerrecords":
				if w.collector.objectKind == "Document" {
					return binding{kind: movements}
				}
			}
		}
		return env[x.Key]
	case *bsl.M:
		base := w.value(x.X, env)
		if base.kind == formValue && x.Key == base.name {
			return binding{kind: objectValue}
		}
		if base.kind == movements {
			return binding{kind: movementSet, name: x.Name}
		}
		if base.kind == objectValue {
			switch x.Key {
			case "ссылка", "ref":
				return binding{kind: referenceValue}
			case "движения", "movements", "registerrecords":
				if w.collector.objectKind == "Document" {
					return binding{kind: movements}
				}
			}
		}
	case *bsl.F:
		if member, ok := x.Fn.(*bsl.M); ok {
			if (member.Key == "получитьобъект" || member.Key == "getobject") && w.value(member.X, env).kind == referenceValue {
				return binding{kind: objectValue}
			}
			if name, ok := member.X.(*bsl.M); ok && name.Key == w.collector.objectName {
				if root, ok := name.X.(*bsl.N); ok {
					if _, shadowed := env[root.Key]; !shadowed && managerKind(root.Key) == w.collector.objectKind {
						return managerResult(member.Key)
					}
				}
			}
		}
	}
	return binding{}
}

func managerKind(name string) string {
	switch name {
	case "документы", "documents":
		return "Document"
	case "справочники", "catalogs":
		return "Catalog"
	case "планысчетов", "chartsofaccounts":
		return "ChartOfAccounts"
	case "планывидовхарактеристик", "chartsofcharacteristictypes":
		return "ChartOfCharacteristicTypes"
	case "бизнеспроцессы", "businessprocesses":
		return "BusinessProcess"
	case "задачи", "tasks":
		return "Task"
	case "планыобмена", "exchangeplans":
		return "ExchangePlan"
	}
	return ""
}

func managerResult(method string) binding {
	switch method {
	case "создатьдокумент", "createdocument", "создатьэлемент", "createitem", "создатьгруппу", "createfolder",
		"создатьсчет", "createaccount", "создатьбизнеспроцесс", "createbusinessprocess", "создатьзадачу", "createtask",
		"создатьузел", "createnode":
		return binding{kind: objectValue}
	case "найтипокоду", "findbycode", "найтипономеру", "findbynumber", "найтипонаименованию", "findbydescription",
		"найтипореквизиту", "findbyattribute", "получитьссылку", "getref":
		return binding{kind: referenceValue}
	}
	return binding{}
}

func (w walk) call(call *bsl.F, line int, env bindings, conditions []string) {
	c := w.collector
	args := make([]binding, 0, len(call.Args))
	for _, arg := range call.Args {
		args = append(args, w.value(arg, env))
	}
	forget := func(i int) {
		if name, ok := call.Args[i].(*bsl.N); ok && env[name.Key].kind != cancellation && env[name.Key].kind != unknown {
			env[name.Key] = binding{}
		}
	}
	forgetUnresolved := func() {
		for i := range args {
			forget(i)
		}
	}
	run := func(m *module, proc *bsl.Proc) {
		if w.depth == maxCallDepth {
			c.warn("Достигнут предел глубины обхода вызовов.")
			forgetUnresolved()
			return
		}
		assigned, ok := c.run(m, proc, args, conditions, w.depth+1)
		if !ok {
			forgetUnresolved()
			return
		}
		for i, changed := range assigned {
			if changed {
				forget(i)
			}
		}
	}
	switch x := call.Fn.(type) {
	case *bsl.N:
		if proc := w.module.parsed.Proc(x.Key); proc != nil {
			run(w.module, proc)
		} else {
			forgetUnresolved()
		}
	case *bsl.M:
		if set := w.value(x.X, env); set.kind == movementSet {
			switch x.Key {
			case "добавить", "add", "записать", "write", "добавитьприход", "addreceipt", "добавитьрасход", "addexpense":
				w.add("movement", set.name, display(call), line, conditions)
			}
		}
		name, ok := x.X.(*bsl.N)
		if !ok {
			forgetUnresolved()
			return
		}
		if _, shadowed := env[name.Key]; shadowed {
			forgetUnresolved()
			return
		}
		if !slices.ContainsFunc(args, func(a binding) bool { return a.kind != unknown }) {
			return
		}
		found := false
		for _, m := range c.common[name.Key] {
			if parsed := c.load(m); parsed != nil {
				if proc := parsed.Proc(x.Key); proc != nil && proc.Export() {
					found = true
					run(m, proc)
				}
			}
		}
		if !found {
			forgetUnresolved()
		}
	}
}
