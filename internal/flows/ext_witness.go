// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// extWitnessBoth – допущение перебора годится входом контекста: не задаёт параметр, который есть только в одной версии
// процедуры, когда у другой есть свой параметр, которого нет у этой (параметр переименован, значение обеим даёт
// вызывающий). Иначе значение достаётся одной стороне, и прогоны «при X» расходятся из-за входа, а не из-за правки.
// Параметр, который правка только добавила или только убрала, – законный вход: его ветку и надо исполнить.
func extWitnessBoth(textA, textB, proc string, names canon.Obj) bool {
	key := py.Lower(proc)
	pa, pb := extParams(textA, key), extParams(textB, key)
	if pa == nil || pb == nil {
		return true
	}
	onlyA, onlyB := map[string]bool{}, map[string]bool{}
	for k := range pa {
		if !pb[k] {
			onlyA[k] = true
		}
	}
	for k := range pb {
		if !pa[k] {
			onlyB[k] = true
		}
	}
	if len(onlyA) == 0 || len(onlyB) == 0 {
		return true
	}
	for _, kv := range names {
		if r := extNameRoot(pstr(kv.V)); onlyA[r] || onlyB[r] {
			return false
		}
	}
	return true
}

// extParams – ключи параметров процедуры модуля; nil – процедуры нет или она не разбирается.
func extParams(text, key string) map[string]bool {
	p := bsl.ModuleOf(text, "", false).Proc(key)
	if p == nil {
		return nil
	}
	ast, err := p.AST()
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, x := range ast.Params {
		out[x.Key] = true
	}
	return out
}

// extNameRoot – первое имя выражения («Объект.Поле» → «объект»), без регистра.
func extNameRoot(s string) string {
	for i, r := range s {
		if !py.IsWord(r) {
			return py.Lower(s[:i])
		}
	}
	return py.Lower(s)
}

// extParamSources – (перебор «при X» модуля формы) имена, которые модуль читает из параметров формы: «Имя =
// Параметры.П» и «Параметры.Свойство("П", Имя)» (ПриСозданииНаСервере переносит параметры в реквизиты формы) – ключ
// имени → «Параметры.П». Значение такого имени в «при X» – данными параметра формы: допущение имени не действует, когда
// ядро знает его значение (параметр, который не передали, – пусто, реквизит формы – пустой), а параметр сценария
// доходит до него тем же путём, что у 1С. Имя из разных параметров – по первому присваиванию в модуле: остальные обычно
// под условием, что передали свой («Параметры.Свойство("Партнер", Партнер); Если Параметры.Свойство("Контакт") Тогда
// Партнер = Параметры.Контакт»), а сценарий его не передаёт; не в счёт оно оставляло путь «Если
// ЗначениеЗаполнено(Партнер)» закрытым (бенч мутантов 31:038). Так же копия реквизита объекта
// формы: «Родитель = Объект.Родитель», «Родитель = ФормаОбъект.Объект.Родитель» (процедура без контекста получает
// форму параметром) – ключ имени → «Объект.Родитель»: у нового объекта реквизит пуст и известен, допущение копии его не
// перекрывает, и путь «Если ЗначениеЗаполнено(Родитель)» оставался закрытым (бенч мутантов 20:034). И свойство
// элемента формы из параметра: «Элементы.Список.РежимВыбора = Параметры.РежимВыбора» – ключ «элементы.список.
// режимвыбора» → «Параметры.РежимВыбора»: обработчик выбора значения «Если Элементы.Список.РежимВыбора Тогда <правка>»
// с открытия без параметра знает свойство ложным, и правка не исполнялась (бенч мутантов 27:018). И параметр через БСП:
// «ИмяМетода = ОбщегоНазначенияКлиентСервер.СвойствоСтруктуры(Параметры, "ИмяМетода")» – команда с «Если
// ПустаяСтрока(ИмяМетода) Тогда Возврат» до правки не доходила (бенч мутантов 27:032, 28:022). И реквизит объекта формы
// из параметра: «Если Параметры.Свойство("ЭтоПроект") Тогда Объект.ЭтоПроект = Параметры.ЭтоПроект; Иначе
// Объект.ЭтоПроект = Истина» у нового объекта – данные реквизита код перекрывает, ветка «Если Не Объект.ЭтоПроект» к
// правке открывается только переданным параметром (бенч мутантов 57:016).
func extParamSources(m *bsl.Module) map[string]string {
	out := map[string]string{}
	add := func(name, p string) {
		if _, ok := out[name]; !ok {
			out[name] = p
		}
	}
	param := func(e bsl.Expr) (*bsl.M, bool) {
		x, ok := e.(*bsl.M)
		if !ok {
			return nil, false
		}
		n, ok := x.X.(*bsl.N)
		return x, ok && (n.Key == "параметры" || n.Key == "parameters")
	}
	var walk func(b bsl.Block)
	walk = func(b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.Set:
				if n, ok := x.Target.(*bsl.N); ok {
					if p, ok := param(x.Value); ok && p.Name != "" {
						add(n.Key, "Параметры."+p.Name)
					} else if p := extStructProp(x.Value); p != "" {
						add(n.Key, "Параметры."+p)
					} else if a := extObjAttrOf(x.Value); a != "" {
						add(n.Key, extObjPrefix+a)
					}
				} else if p, ok := param(x.Value); ok && p.Name != "" &&
					(extItemProp(x.Target) || extObjAttrOf(x.Target) != "") {
					add(bsl.ExprKey(x.Target), "Параметры."+p.Name)
				}
			case *bsl.Call:
				f, ok := x.X.(*bsl.F)
				if !ok || len(f.Args) != 2 {
					break
				}
				if p, ok := param(f.Fn); ok && (p.Key == "свойство" || p.Key == "property") {
					s, ok := strConst(f.Args[0])
					if n, isN := f.Args[1].(*bsl.N); ok && isN && s != "" {
						add(n.Key, "Параметры."+s)
					}
				}
			case *bsl.If:
				for _, br := range x.Branches {
					walk(br.Body)
				}
				walk(x.Else)
			case *bsl.Each:
				walk(x.Body)
			case *bsl.For:
				walk(x.Body)
			case *bsl.While:
				walk(x.Body)
			case *bsl.Try:
				walk(x.Body)
				walk(x.Except)
			}
		}
	}
	for _, p := range m.Procs {
		if ast, err := p.AST(); err == nil {
			walk(ast.Body)
		}
	}
	extFillParamSources(m, add) // и копированием свойств: ext_witness_fillparams.go
	extProcParamSources(m, add) // и параметром процедуры из вызова: ext_witness_procparam.go
	return out
}

// extStructProp – имя параметра формы в «ОбщегоНазначенияКлиентСервер.СвойствоСтруктуры(Параметры, "П"[, ...])» (БСП)
// или "".
func extStructProp(e bsl.Expr) string {
	f, ok := e.(*bsl.F)
	if !ok || len(f.Args) < 2 {
		return ""
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok || m.Key != "свойствоструктуры" && m.Key != "structureproperty" {
		return ""
	}
	if n, ok := m.X.(*bsl.N); !ok || n.Key != "общегоназначенияклиентсервер" && n.Key != "commonclientserver" {
		return ""
	}
	if n, ok := f.Args[0].(*bsl.N); !ok || n.Key != "параметры" && n.Key != "parameters" {
		return ""
	}
	s, _ := strConst(f.Args[1])
	return s
}

// extItemProp – x – свойство элемента формы «Элементы.Имя.Свойство».
func extItemProp(x bsl.Expr) bool {
	m, ok := x.(*bsl.M)
	if !ok {
		return false
	}
	it, ok := m.X.(*bsl.M)
	if !ok {
		return false
	}
	n, ok := it.X.(*bsl.N)
	return ok && (n.Key == "элементы" || n.Key == "items")
}

// extObjPrefix – начало источника копии реквизита объекта в extParamSources.
const extObjPrefix = "Объект."

// extObjAttrOf – имя реквизита в «Объект.А» и «Форма.Объект.А» или "".
func extObjAttrOf(e bsl.Expr) string {
	x, ok := e.(*bsl.M)
	if !ok || x.Name == "" {
		return ""
	}
	switch r := x.X.(type) {
	case *bsl.N:
		if r.Key == "объект" || r.Key == "object" {
			return x.Name
		}
	case *bsl.M:
		if _, ok := r.X.(*bsl.N); ok && (r.Key == "объект" || r.Key == "object") {
			return x.Name
		}
	}
	return ""
}

// extParamData – ключ данных параметра формы для имени k перебора («Параметры.П» по extParamSources) или "": простое
// имя, значение – данные (val) или строка, которую ядро прочтёт той же строкой; копия реквизита объекта – «Объект.А».
func extParamData(k string, v, val any, psrc map[string]string) string {
	p, ok := psrc[k]
	if !ok || strings.ContainsAny(k, "()[") || extParamValue(v, val) == wMiss {
		return ""
	}
	return p
}

// extParamValue – значение данных параметра: данные перебора, а строка – как допущение (extAssumeStr), значение
// перечисления – полной записью (extEnumItemData).
func extParamValue(v, val any) any {
	if s, ok := v.(string); ok && val == wMiss {
		return extAssumeStr(s)
	}
	if t := extEnumItemData(v); t != "" {
		return t
	}
	return val
}

// extEnumItemData – v – значение перечисления: данными параметра формы – «Перечисление.Тип.Имя», иначе "". Имя значения
// без типа ядро у параметра, которого форма не объявляет, держит строкой, а полную запись – значением перечисления
// (rt/ext_param_enum.go).
func extEnumItemData(v any) string {
	it, ok := v.(*wItem)
	if !ok {
		return ""
	}
	if bits := strings.Split(it.key, "."); len(bits) == 3 && (bits[0] == "перечисления" || bits[0] == "enums") &&
		len(strings.Split(it.text, ".")) == 3 {
		return wManagerText("Перечисление", it.text)
	}
	return ""
}

// extModuleSets – (перебор «при X» модуля формы) состояние формы, которое ставит сам модуль: простое имя → процедура →
// литералы, которые она ему присваивает («ФормаОткрытаИзОтветов = Истина» в одном обработчике, «Если
// ФормаОткрытаИзОтветов Тогда» – в другом). Реквизит формы ядро знает пустым с открытия, допущение его не перекрывает,
// а значение, которое модуль ставит ему сам, достижимо: пользователь доходит до того обработчика.
func extModuleSets(m *bsl.Module) map[string]map[string][]any {
	out := map[string]map[string][]any{}
	var walk func(proc string, b bsl.Block)
	walk = func(proc string, b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.Set:
				n, ok := x.Target.(*bsl.N)
				c, isC := x.Value.(*bsl.C)
				if !ok || !isC {
					break
				}
				switch v := c.V.(type) {
				case bool, int64:
				case string:
					if strings.Contains(v, "\n") {
						continue
					}
				default:
					continue
				}
				if out[n.Key] == nil {
					out[n.Key] = map[string][]any{}
				}
				out[n.Key][proc] = append(out[n.Key][proc], c.V)
			case *bsl.If:
				for _, br := range x.Branches {
					walk(proc, br.Body)
				}
				walk(proc, x.Else)
			case *bsl.Each:
				walk(proc, x.Body)
			case *bsl.For:
				walk(proc, x.Body)
			case *bsl.While:
				walk(proc, x.Body)
			case *bsl.Try:
				walk(proc, x.Body)
				walk(proc, x.Except)
			}
		}
	}
	for _, p := range m.Procs {
		if ast, err := p.AST(); err == nil {
			walk(p.Key, ast.Body)
		}
	}
	return out
}

// extStateData – значение данных сценария для имени k перебора со значением v в процедуре proc (её имена locals) или
// wMiss: процедура k не присваивает (иначе – её переменная или значение и так известно ядру), а другая процедура модуля
// присваивает ему тот же литерал.
func extStateData(k string, v any, proc string, locals []string, sets map[string]map[string][]any) any {
	if strings.ContainsAny(k, ".()[") || slices.Contains(locals, k) {
		return wMiss
	}
	for p, vs := range sets[k] {
		if p == proc {
			continue
		}
		for _, x := range vs {
			if x == v {
				if s, ok := v.(string); ok {
					return extAssumeStr(s)
				}
				return v
			}
		}
	}
	return wMiss
}
