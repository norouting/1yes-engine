// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"sort"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// ManagerRef – обращение кода к объекту метаданных через менеджер глобального контекста: «Справочники.Имя»,
// «Метаданные.Справочники.Имя» (Value "") и «Перечисления.Имя.Значение» – менеджер и имена как в тексте, вид
// метаданных, процедура и строка.
type ManagerRef struct {
	Coll, Kind, Name, Value, Proc string
	Line                          int
}

// extManagerKinds – менеджер глобального контекста (и коллекция Метаданные с тем же именем) → вид метаданных.
var extManagerKinds = map[string]string{"справочники": "Catalog", "catalogs": "Catalog", "документы": "Document",
	"documents": "Document", "перечисления": "Enum", "enums": "Enum",
	"планывидовхарактеристик": "ChartOfCharacteristicTypes", "chartsofcharacteristictypes": "ChartOfCharacteristicTypes",
	"планысчетов": "ChartOfAccounts", "chartsofaccounts": "ChartOfAccounts", "планывидоврасчета": "ChartOfCalculationTypes",
	"chartsofcalculationtypes": "ChartOfCalculationTypes", "бизнеспроцессы": "BusinessProcess",
	"businessprocesses": "BusinessProcess", "задачи": "Task", "tasks": "Task", "планыобмена": "ExchangePlan",
	"exchangeplans": "ExchangePlan", "обработки": "DataProcessor", "dataprocessors": "DataProcessor", "отчеты": "Report",
	"reports": "Report", "регистрысведений": "InformationRegister", "informationregisters": "InformationRegister",
	"регистрынакопления": "AccumulationRegister", "accumulationregisters": "AccumulationRegister",
	"регистрыбухгалтерии": "AccountingRegister", "accountingregisters": "AccountingRegister",
	"регистрырасчета": "CalculationRegister", "calculationregisters": "CalculationRegister",
	"журналыдокументов": "DocumentJournal", "documentjournals": "DocumentJournal"}

// extValueKinds – виды, у менеджера которых третье звено – значение (перечисление, предопределённый элемент).
var extValueKinds = map[string]bool{"Enum": true, "Catalog": true, "ChartOfCharacteristicTypes": true,
	"ChartOfAccounts": true, "ChartOfCalculationTypes": true}

// ManagerRefs – обращения модуля ctx к объектам метаданных через менеджер глобального контекста: «Менеджер.Имя»,
// «Метаданные.Менеджер.Имя» и у перечисления, справочника, планов видов характеристик, счетов и расчёта –
// «Менеджер.Имя.Значение», если звено за объектом (значением) – не вызов метода менеджера (коллекции). 1С такой код компилирует, а объекта или значения, которых
// нет, не находит при выполнении. Имя менеджера, которое в процедуре – параметр или переменная («Документы = Новый
// Массив»), переменная модуля, реквизит формы и имя объекта (in.Own), – не менеджер. Код внутри #Если – тоже: объекта
// нет ни в одном контексте компиляции, где ветка исполнится, – там и исключение. Процедуры, которые разбор не берёт, –
// без проверки; у формы и модуля объекта без своих имён (in.Own nil) – тоже.
func ManagerRefs(ctx *base.ModuleCtx, in CompileIn) []ManagerRef {
	if ctx == nil || !extPlainModule(ctx) && in.Own == nil {
		return nil
	}
	if ctx.Kind != "form" && !extPlainModule(ctx) {
		if _, ok := extObjSpecOf(ctx); !ok {
			return nil
		}
	}
	defer extModUse(ctx)()
	mvars := extModuleVars(in.Texts, false)
	var out []ManagerRef
	for _, p := range ctx.Procs.Values() {
		if extSkipProc(ctx, p) {
			continue
		}
		ast, err := extParse(ctx, p)
		if err != nil || ast == nil {
			continue
		}
		local := map[string]int{}
		extFirstDecl(ast.Body, local)
		for _, a := range ast.Params {
			local[a.Key] = 0
		}
		global := func(key string) bool { // имя перед точкой – глобальное, а не своё
			_, own := local[key]
			return !own && !mvars[key] && (in.Own == nil || !in.Own.Has(key)) &&
				(ctx.Kind != "form" || !extFormProps[key])
		}
		out = append(out, extRefsOf(ast.Body, global, p.Name)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// CodeManagerRefs – ManagerRefs процедуры proc вне модулей конфигурации (текст от заголовка до КонецПроцедуры,
// заголовок – строка 1): так проверяют код шага автотеста. Имя, которое процедура объявляет сама, – не менеджер;
// процедура не разобралась – nil (синтаксис судит своя проверка).
func CodeManagerRefs(proc string) []ManagerRef {
	ast, err := bsl.ParseProc(proc, 1, false)
	if err != nil || ast == nil {
		return nil
	}
	local := map[string]int{}
	extFirstDecl(ast.Body, local)
	for _, a := range ast.Params {
		local[a.Key] = 0
	}
	out := extRefsOf(ast.Body, func(key string) bool {
		_, own := local[key]
		return !own
	}, "")
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// extRefsOf – обращения через менеджер в теле процедуры proc; global – имя перед точкой глобальное, а не своё.
func extRefsOf(body bsl.Block, global func(string) bool, proc string) []ManagerRef {
	var out []ManagerRef
	called := map[*bsl.M]bool{}
	extWalkBlock(body, func(e bsl.Expr, line int) {
		switch t := e.(type) {
		case *bsl.F:
			if m, ok := t.Fn.(*bsl.M); ok {
				called[m] = true
			}
		case *bsl.M:
			switch x := t.X.(type) {
			case *bsl.N: // Менеджер.Имя; «Документы.ТипВсеСсылки()» – метод менеджера
				if k := extManagerKinds[x.Key]; k != "" && !called[t] && global(x.Key) {
					out = append(out, ManagerRef{Coll: extName(x), Kind: k, Name: t.Name, Proc: proc, Line: line})
				}
			case *bsl.M:
				n, ok := x.X.(*bsl.N)
				if !ok || !global(n.Key) {
					break
				}
				// Метаданные.Менеджер.Имя; «Метаданные.Документы.Найти(...)» – метод коллекции
				meta := n.Key == "метаданные" || n.Key == "metadata"
				if k := extManagerKinds[x.Key]; k != "" && meta && !called[t] {
					out = append(out, ManagerRef{Coll: extName(n) + "." + x.Name, Kind: k, Name: t.Name, Proc: proc,
						Line: line})
				} else if k := extManagerKinds[n.Key]; extValueKinds[k] && !called[t] { // Менеджер.Имя.Значение
					out = append(out, ManagerRef{Coll: extName(n), Kind: k, Name: x.Name, Value: t.Name, Proc: proc,
						Line: line})
				}
			}
		}
	})
	return out
}

// extName – имя как в тексте (у разбора без него – нижний регистр).
func extName(n *bsl.N) string {
	if n.Name != "" {
		return n.Name
	}
	return n.Key
}
