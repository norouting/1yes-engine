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

// DcsInit – вызов «Процессор.Инициализировать(Макет, ...)» процессора компоновки данных без разрешения внешних функций
// (4-й параметр не передан или Ложь), макет которого собрал компоновщик («Компоновщик.Выполнить(Схема, ...)») из схемы,
// известной по тексту процедуры: макет Name объекта Type.Obj (общий – Type "CommonTemplate") или основная схема отчёта
// Obj (Main).
type DcsInit struct {
	Proc            string
	Line            int
	Type, Obj, Name string
	Main            bool
}

var (
	extDcsProc     = map[string]bool{"процессоркомпоновкиданных": true, "datacompositionprocessor": true}
	extDcsComposer = map[string]bool{"компоновщикмакетакомпоновкиданных": true, "datacompositiontemplatecomposer": true}
	extDcsSchema   = map[string]bool{"схемакомпоновкиданных": true, "datacompositionschema": true}
	extDcsGetTmpl  = map[string]bool{"получитьмакет": true, "gettemplate": true}
	extDcsThis     = map[string]bool{"этотобъект": true, "thisobject": true}
)

// DcsInits – вызовы Инициализировать без разрешения внешних функций в процедурах модуля ctx (DcsInit). 1С: функция
// общего модуля в выражении параметра схемы – исключение уже на Инициализировать, в вычисляемом поле и ресурсе – на
// Вывести (проба 8.3.27, 09.11); функции языка СКД можно. Переменные процессора, макета и компоновщика – с одним
// присваиванием в процедуре (не параметры); схема – ПолучитьМакет("Имя") своего объекта (модуль объекта и менеджера),
// Вид.Объект.ПолучитьМакет("Имя"), ПолучитьОбщийМакет("Имя"), основная схема отчёта (Отчеты.Имя.Создать() и
// СхемаКомпоновкиДанных модуля отчёта); иначе – не знаем, вызов не берём. 4-й параметр выражением – тоже.
func DcsInits(ctx *base.ModuleCtx) []DcsInit {
	var out []DcsInit
	for _, p := range ctx.Procs.Values() {
		if low := py.Lower(p.Text); p.InPP || !strings.Contains(low, "инициализировать") && !strings.Contains(low, "initialize") {
			continue // без вызова – не разбираем
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		d := extDcsProcState{ctx: ctx, sets: map[string][]bsl.Expr{}, params: map[string]bool{}}
		for _, a := range ast.Params {
			d.params[a.Key] = true
		}
		d.collect(ast.Body)
		extWalkBlock(ast.Body, func(e bsl.Expr, line int) {
			f, ok := e.(*bsl.F)
			if !ok || len(f.Args) == 0 {
				return
			}
			m, ok := f.Fn.(*bsl.M)
			if !ok || m.Key != "инициализировать" && m.Key != "initialize" || !d.isNew(m.X, extDcsProc) {
				return
			}
			if len(f.Args) >= 4 && f.Args[3] != nil {
				if c, ok := f.Args[3].(*bsl.C); !ok || c.V != false {
					return // Истина или выражение
				}
			}
			if s, ok := d.schema(d.composed(f.Args[0]), 0); ok {
				s.Proc, s.Line = p.Name, line
				out = append(out, s)
			}
		})
	}
	return out
}

// extDcsProcState – присваивания переменным процедуры (Имя = Значение) для DcsInits.
type extDcsProcState struct {
	ctx    *base.ModuleCtx
	sets   map[string][]bsl.Expr
	params map[string]bool
}

func (d *extDcsProcState) collect(b bsl.Block) {
	for _, s := range b {
		switch t := s.(type) {
		case *bsl.Set:
			if n, ok := t.Target.(*bsl.N); ok {
				d.sets[n.Key] = append(d.sets[n.Key], t.Value)
			}
		case *bsl.If:
			for _, br := range t.Branches {
				d.collect(br.Body)
			}
			d.collect(t.Else)
		case *bsl.Each:
			d.collect(t.Body)
		case *bsl.For:
			d.collect(t.Body)
		case *bsl.While:
			d.collect(t.Body)
		case *bsl.Try:
			d.collect(t.Body)
			d.collect(t.Except)
		}
	}
}

// one – значение переменной e с единственным присваиванием в процедуре (не параметр, не переменная модуля); иначе nil.
func (d *extDcsProcState) one(e bsl.Expr) bsl.Expr {
	n, ok := e.(*bsl.N)
	if !ok || d.params[n.Key] || d.ctx.Vars.Has(n.Key) || len(d.sets[n.Key]) != 1 {
		return nil
	}
	return d.sets[n.Key][0]
}

func (d *extDcsProcState) isNew(e bsl.Expr, types map[string]bool) bool {
	n, ok := d.one(e).(*bsl.New)
	return ok && types[n.Type]
}

// composed – схема (первый аргумент) у «Компоновщик.Выполнить(Схема, ...)», чьим результатом присвоен макет e.
func (d *extDcsProcState) composed(e bsl.Expr) bsl.Expr {
	f, ok := d.one(e).(*bsl.F)
	if !ok || len(f.Args) == 0 || f.Args[0] == nil {
		return nil
	}
	if m, ok := f.Fn.(*bsl.M); ok && (m.Key == "выполнить" || m.Key == "execute") && d.isNew(m.X, extDcsComposer) {
		return f.Args[0]
	}
	return nil
}

// schema – откуда схема e (DcsInit без процедуры и строки); depth – глубина переменных.
func (d *extDcsProcState) schema(e bsl.Expr, depth int) (DcsInit, bool) {
	if e == nil || depth > 3 {
		return DcsInit{}, false
	}
	report := d.ctx.Kind == "object" && d.ctx.Type == "Report" && d.ctx.Obj != ""
	switch t := e.(type) {
	case *bsl.N:
		if extDcsSchema[t.Key] && report && len(d.sets[t.Key]) == 0 && !d.params[t.Key] {
			return DcsInit{Type: "Report", Obj: d.ctx.Obj, Main: true}, true
		}
		return d.schema(d.one(t), depth+1)
	case *bsl.M:
		if !extDcsSchema[t.Key] {
			return DcsInit{}, false
		}
		if n, ok := t.X.(*bsl.N); ok && extDcsThis[n.Key] && report {
			return DcsInit{Type: "Report", Obj: d.ctx.Obj, Main: true}, true
		}
		if obj := d.created(t.X); obj != "" {
			return DcsInit{Type: "Report", Obj: obj, Main: true}, true
		}
	case *bsl.F:
		if len(t.Args) == 0 {
			return DcsInit{}, false
		}
		c, ok := t.Args[0].(*bsl.C)
		if !ok {
			return DcsInit{}, false
		}
		name, _ := c.V.(string)
		if name == "" {
			return DcsInit{}, false
		}
		switch fn := t.Fn.(type) {
		case *bsl.N:
			if fn.Key == "получитьобщиймакет" || fn.Key == "getcommontemplate" {
				return DcsInit{Type: "CommonTemplate", Name: name}, true
			}
			if extDcsGetTmpl[fn.Key] && (d.ctx.Kind == "object" || d.ctx.Kind == "manager") && d.ctx.Obj != "" {
				return DcsInit{Type: d.ctx.Type, Obj: d.ctx.Obj, Name: name}, true
			}
		case *bsl.M:
			if !extDcsGetTmpl[fn.Key] {
				return DcsInit{}, false
			}
			if n, ok := fn.X.(*bsl.N); ok && extDcsThis[n.Key] && d.ctx.Kind == "object" && d.ctx.Obj != "" {
				return DcsInit{Type: d.ctx.Type, Obj: d.ctx.Obj, Name: name}, true
			}
			if mm, ok := fn.X.(*bsl.M); ok {
				if n, ok := mm.X.(*bsl.N); ok && extManagerKinds[n.Key] != "" {
					return DcsInit{Type: extManagerKinds[n.Key], Obj: mm.Name, Name: name}, true
				}
			}
			if obj := d.created(fn.X); obj != "" {
				return DcsInit{Type: "Report", Obj: obj, Name: name}, true
			}
		}
	}
	return DcsInit{}, false
}

// created – имя отчёта, объект которого e: переменная с единственным присваиванием «Отчеты.Имя.Создать()»; иначе "".
func (d *extDcsProcState) created(e bsl.Expr) string {
	f, ok := d.one(e).(*bsl.F)
	if !ok {
		return ""
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok || m.Key != "создать" && m.Key != "create" {
		return ""
	}
	if mm, ok := m.X.(*bsl.M); ok {
		if n, ok := mm.X.(*bsl.N); ok && extManagerKinds[n.Key] == "Report" {
			return mm.Name
		}
	}
	return ""
}
