// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

var (
	extItemsColl = map[string]bool{"элементы": true, "items": true}
	// extItemsMethods – методы коллекции Элементы: «Элементы.Найти(...)» – не элемент «Найти».
	extItemsMethods = map[string]bool{"добавить": true, "add": true, "вставить": true, "insert": true, "найти": true,
		"find": true, "удалить": true, "delete": true, "переместить": true, "move": true, "количество": true,
		"count": true, "получить": true, "get": true, "очистить": true, "clear": true}
)

// FormItemRefs – обращения модуля формы ctx к элементу «Элементы.Имя» (свойство, метод, элемент параметром), которого
// у формы нет: known(имя в нижнем регистре) ложь, и имени нет строкой в модуле (элемент мог добавить код –
// Элементы.Добавить("Имя", ...), Элементы.Найти("Имя")). Компиляция имя элемента не проверяет, исключение «Поле объекта
// не обнаружено» – когда строка выполнится (то же на пути – extNoItem). Элементы.Добавить с именем выражением: «"Префикс"
// + ...» (и через переменную, которой процедура присваивает литерал или такое выражение) – имена с префиксом не судим;
// имя из данных (параметр, функция, поле) – не судим ещё и wide(имя) (реквизит формы: поля по реквизитам строит код). Не
// судим: Элементы – параметр или переменная, методы коллекции (Найти, Добавить, ...), обращение внутри Попытка
// (исключение ловит код), строки внутри #Если, процедуры препроцессора. Одно имя – одна строка (первая). Name – имя как
// в коде; для проверки правки (cmd/engine/check_calls.go).
func FormItemRefs(ctx *base.ModuleCtx, known, wide func(key string) bool) []UndefCall {
	if ctx.Kind != "form" || ctx.Vars.Has("элементы") || ctx.Vars.Has("items") {
		return nil
	}
	_, cond := extProcLines(ctx)
	type proc struct {
		p   *bsl.Proc
		ast *bsl.ProcAST
	}
	var procs []proc
	lits := map[string]bool{}
	var prefixes []string
	dyn := false
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		procs = append(procs, proc{p, ast})
		sets := map[string][]bsl.Expr{}
		qpSets(ast.Body, func(st *bsl.Set) {
			if n, ok := st.Target.(*bsl.N); ok {
				sets[n.Key] = append(sets[n.Key], st.Value)
			}
		})
		// имя добавленного элемента: литерал – в lits и так, «"Префикс" + ...» – префикс, прочее – из данных
		name := func(e bsl.Expr) {
			if pre, ok := extItemPrefix(e); ok {
				if pre != "" {
					prefixes = append(prefixes, pre)
				}
				return
			}
			n, ok := e.(*bsl.N)
			if !ok || len(sets[n.Key]) == 0 {
				dyn = true
				return
			}
			for _, v := range sets[n.Key] {
				if pre, ok := extItemPrefix(v); !ok {
					dyn = true
				} else if pre != "" {
					prefixes = append(prefixes, pre)
				}
			}
		}
		extWalkBlock(ast.Body, func(x bsl.Expr, _ int) {
			switch t := x.(type) {
			case *bsl.C:
				if s, ok := t.V.(string); ok {
					lits[py.Lower(s)] = true
				}
			case *bsl.F:
				if m, ok := t.Fn.(*bsl.M); ok && (m.Key == "добавить" || m.Key == "add" || m.Key == "вставить" ||
					m.Key == "insert") && extItemsOf(m.X) && len(t.Args) > 0 {
					name(t.Args[0])
				}
			}
		})
	}
	prefixed := func(k string) bool {
		for _, pre := range prefixes {
			if len(k) > len(pre) && strings.HasPrefix(k, pre) {
				return true
			}
		}
		return false
	}
	var out []UndefCall
	seen := map[string]bool{}
	for _, x := range procs {
		local := map[string]bool{}
		for _, a := range x.ast.Params {
			local[a.Key] = true
		}
		for _, n := range bsl.Locals(x.ast.Body) {
			local[n] = true
		}
		if local["элементы"] || local["items"] {
			continue
		}
		tries := map[int]bool{}
		extTryLines(x.ast.Body, false, tries)
		extWalkBlock(x.ast.Body, func(e bsl.Expr, line int) {
			m, ok := e.(*bsl.M)
			if !ok || cond[line] || tries[line] || !extItemsOf(m.X) || extItemsMethods[m.Key] || seen[m.Key] ||
				lits[m.Key] || prefixed(m.Key) || dyn && wide(m.Key) || known(m.Key) {
				return
			}
			seen[m.Key] = true
			out = append(out, UndefCall{Name: m.Name, Proc: x.p.Name, Line: line})
		})
	}
	return out
}

// extItemPrefix – имя элемента e – строковый литерал (префикс "") или «"Префикс" + ...» (префикс в нижнем регистре); ok
// ложь – имя из данных.
func extItemPrefix(e bsl.Expr) (string, bool) {
	if c, ok := e.(*bsl.C); ok {
		_, isStr := c.V.(string)
		return "", isStr
	}
	op, ok := e.(*bsl.Op)
	for ok && op.Sign == "+" {
		if c, isC := op.A.(*bsl.C); isC {
			s, isStr := c.V.(string)
			return py.Lower(s), isStr && s != ""
		}
		op, ok = op.A.(*bsl.Op)
	}
	return "", false
}

// extItemsOf – x – коллекция элементов формы: «Элементы» без объекта.
func extItemsOf(x bsl.Expr) bool {
	n, ok := x.(*bsl.N)
	return ok && extItemsColl[n.Key]
}

// extTryLines – строки операторов блока b внутри Попытка (в том числе вложенных блоков) – в out.
func extTryLines(b bsl.Block, in bool, out map[int]bool) {
	for _, s := range b {
		if in {
			out[s.Line()] = true
		}
		switch t := s.(type) {
		case *bsl.If:
			for _, br := range t.Branches {
				extTryLines(br.Body, in, out)
			}
			extTryLines(t.Else, in, out)
		case *bsl.Each:
			extTryLines(t.Body, in, out)
		case *bsl.For:
			extTryLines(t.Body, in, out)
		case *bsl.While:
			extTryLines(t.Body, in, out)
		case *bsl.Try:
			extTryLines(t.Body, true, out)
			extTryLines(t.Except, in, out)
		}
	}
}
