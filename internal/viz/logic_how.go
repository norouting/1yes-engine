// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/logic.py (how_at, how_of, _expr_how – чем место в коде ставит реквизит: лента реквизита)
package viz

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reHowCall  = pyre.MustCompile(`(?:[\wЁё]+\.)*([\wЁё]+)\s*\(`, 0)
	reHowStrip = pyre.MustCompile(`[\s«»]`, 0)
)

// howInfo – _name_info(schema, пустая схема, {})[2]: имена реквизитов схемы.
func howInfo(schema any) *Info {
	_, _, info := nameInfo(schema, NewSchema(""), py.NewDict[source.Object, string]())
	return info
}

// HowAt – how_at: чем место в коде ставит реквизит name – словами, как у хода «Заполняет» (Reader.FillHow): place –
// {module, proc, line, code} модуля объекта или менеджера → (слова | nil, выражение кодом | nil): не прочесть
// словами – выражение показывают кодом.
func HowAt(repo *source.Repo, schema, place any, name, run string) (how, expr any, err error) {
	err = catchAll(func() { how, expr = howAt(repo, schema, place, name, run) })
	return how, expr, err
}

func howAt(repo *source.Repo, schema, place any, name, run string) (any, any) {
	module, proc, line := strOr(jget(place, "module")), strOr(jget(place, "proc")), lineOf(jget(place, "line"))
	if strings.Count(module, ".") != 2 {
		return nil, nil
	}
	c := &lctx{repo: repo, run: run, cache: map[modKey][][]string{}, readers: map[rdKey]*Reader{}}
	texts, _, ok := c.moduleLines(module+"."+proc, "")
	if !ok || line == 0 {
		return nil, nil
	}
	src := py.Strip(strOr(jget(place, "code")))
	k := -1
	for i, ls := range texts {
		if 0 < line && line <= len(ls) && py.Strip(ls[line-1]) == src {
			k = i
			break
		}
	}
	if k < 0 {
		return nil, nil
	}
	c.info = howInfo(schema)
	rd := c.newReader(texts[k], false)
	head := pyre.Cached(`(?i)^\s*(?:ЭтотОбъект\.|ThisObject\.)?`+pyre.Escape(name)+`\s*=(?!=)`, 0)
	if head.Match(rd.Code[line-1]) == nil {
		return nil, nil
	}
	end := line
	for end < len(rd.Code) && !strings.Contains(rd.Code[end-1], ";") {
		end++
	}
	parts := make([]string, 0, end-line+1)
	for i := line; i <= end; i++ {
		parts = append(parts, py.Strip(rd.Text[i-1]))
	}
	expr := strings.Join(parts, " ")
	eq := strings.Index(expr, "=")
	if eq < 0 {
		py.Throw("ValueError", "substring not found")
	}
	expr = expr[eq+1:]
	if i := strings.LastIndex(expr, ";"); i >= 0 {
		expr = expr[:i]
	}
	expr = py.Strip(expr)
	return exprHow(rd, name, expr, line), expr
}

// exprHow – _expr_how: вызов функции, прочитанный только пересказом её имени, – не прочитан.
func exprHow(rd *Reader, name, expr string, line int) any {
	how := rd.FillHow(name, expr, line)
	if how == nil {
		return nil
	}
	if call := reHowCall.Match(expr); call != nil && *how != "" &&
		strings.HasPrefix(py.Lower(reHowStrip.Sub("", *how, 0)), py.Lower(call.Group(1))) {
		return nil
	}
	return *how
}

// HowOf – how_of: чем выражение expr в строке line модуля (lines – строки его текста; модуль – любой) ставит
// реквизит name – словами, как HowAt, | nil.
func HowOf(schema any, lines []string, line int, name, expr, run string) (how any, err error) {
	err = catchAll(func() {
		c := &lctx{run: run, info: howInfo(schema)}
		how = exprHow(c.newReader(lines, false), name, expr, line)
	})
	return how, err
}
