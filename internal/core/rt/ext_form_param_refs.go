// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// FormStdParams – стандартные параметры форм (расширения формы объекта, списка и выбора, записи регистра, отчёта и его
// настроек), русские и английские имена в нижнем регистре: их форма не объявляет, а на клиенте они есть. Набор –
// верхняя граница по всем видам форм: имя из него не судим ни у какой формы.
var FormStdParams = map[string]bool{
	"ключ": true, "key": true, "значениекопирования": true, "copyingvalue": true, "значениязаполнения": true,
	"fillingvalues": true, "основание": true, "basis": true, "текстзаполнения": true, "fillingtext": true,
	"отбор": true, "filter": true, "текущаястрока": true, "currentrow": true, "режимвыбора": true, "choicemode": true,
	"закрыватьпривыборе": true, "closeonchoice": true, "множественныйвыбор": true, "multiplechoice": true,
	"выборгруппиэлементов": true, "choicefoldersanditems": true, "текущийродитель": true, "currentparent": true,
	"этогруппа": true, "isfolder": true, "родитель": true, "parent": true,
	"ключназначенияиспользования": true, "purposeusekey": true, "ключназначенияформы": true,
	"ключварианта": true, "variantkey": true, "вариант": true, "variant": true, "пользовательскиенастройки": true,
	"usersettings": true, "ключпользовательскихнастроек": true, "usersettingskey": true,
	"фиксированныенастройки": true, "fixedsettings": true, "сформироватьприоткрытии": true, "generateonopen": true,
	"расшифровка": true, "details": true, "видимостькомандвариантовотчетов": true,
	"reportvariantscommandsvisibility": true, "вариантмодифицирован": true, "variantmodified": true,
	"пользовательскиенастройкимодифицированы": true, "usersettingsmodified": true, "текущийэлементнастроек": true,
	"currentsettingsitemid": true, "ключтекущихнастроек": true, "currentsettingskey": true, "ключобъекта": true,
	"objectkey": true, "ключнастроек": true, "settingskey": true,
}

// FormParamRefs – обращения клиентских процедур модуля формы ctx к параметру формы «Параметры.Имя» (чтение,
// присваивание, метод параметра, параметр аргументом), которого у формы нет: known(имя в нижнем регистре) ложь, имени
// нет в FormStdParams и модуль нигде не спрашивает «Параметры.Свойство("Имя")» (при необъявленном параметре – Ложь,
// ветка с ним не выполнится; та же строка в другом месте – ключ другой структуры, не параметр). Параметр, который форма
// не объявила, платформа отдаёт только ПриСозданииНаСервере; на клиенте у формы – объявленные (Form.xml) и стандартные,
// «Параметры.Имя» – «Поле объекта не обнаружено», модуль компилируется: параметр передали в ОткрытьФорму и прочли
// ПриСозданииНаСервере, а в форме объявить забыли. Не судим: серверные процедуры (их зовёт и ПриСозданииНаСервере),
// метод самих Параметры («Параметры.Свойство(...)»), Параметры – переменная модуля, параметр или локальная переменная
// процедуры, обращение внутри Попытка, строки внутри #Если, процедуры препроцессора. Одно имя – одна строка (первая).
// Name – имя как в коде; для проверки правки (cmd/engine/check_calls.go).
func FormParamRefs(ctx *base.ModuleCtx, known func(key string) bool) []UndefCall {
	if ctx.Kind != "form" || ctx.Vars.Has("параметры") || ctx.Vars.Has("parameters") {
		return nil
	}
	_, cond := extProcLines(ctx)
	type proc struct {
		p   *bsl.Proc
		ast *bsl.ProcAST
	}
	var procs []proc
	lits := map[string]bool{}
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		extWalkBlock(ast.Body, func(x bsl.Expr, _ int) {
			f, ok := x.(*bsl.F)
			if !ok || len(f.Args) == 0 {
				return
			}
			m, ok := f.Fn.(*bsl.M)
			if !ok || m.Key != "свойство" && m.Key != "property" {
				return
			}
			if n, ok := m.X.(*bsl.N); !ok || n.Key != "параметры" && n.Key != "parameters" {
				return
			}
			if c, ok := f.Args[0].(*bsl.C); ok {
				if s, ok := c.V.(string); ok {
					lits[py.Lower(py.Strip(s))] = true
				}
			}
		})
		if extFormDir(p) == "client" {
			procs = append(procs, proc{p, ast})
		}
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
		if local["параметры"] || local["parameters"] {
			continue
		}
		tries := map[int]bool{}
		extTryLines(x.ast.Body, false, tries)
		called := map[*bsl.M]bool{}
		extWalkBlock(x.ast.Body, func(e bsl.Expr, _ int) {
			if f, ok := e.(*bsl.F); ok {
				if m, ok := f.Fn.(*bsl.M); ok {
					called[m] = true
				}
			}
		})
		extWalkBlock(x.ast.Body, func(e bsl.Expr, line int) {
			m, ok := e.(*bsl.M)
			if !ok || called[m] || cond[line] || tries[line] || seen[m.Key] || lits[m.Key] || FormStdParams[m.Key] ||
				known(m.Key) {
				return
			}
			if n, ok := m.X.(*bsl.N); ok && (n.Key == "параметры" || n.Key == "parameters") {
				seen[m.Key] = true
				out = append(out, UndefCall{Name: m.Name, Proc: x.p.Name, Line: line})
			}
		})
	}
	return out
}
