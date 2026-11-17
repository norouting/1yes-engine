// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Сценарий формы «при X»: правка модуля формы, процедуры которого исполнил сценарий, часто стоит в ветке, до которой
// данные сценария не доводят (параметр формы, реквизит записанного объекта, результат вызова), или решает иначе только
// при некоторых значениях – прогон говорил «без изменений»: при неизвестном условии исполнитель проходит обе ветки и
// сливает их, и разница до и после правки теряется. Перебор значений правки (witness.go) знает такие значения, но
// контекстами вне формы берёт их только у модулей объектов; здесь тот же сценарий формы исполняется с ними –
// допущениями модуля формы (и для условий пути к правке: ExtAssume) там, где исполнитель значения не знает, а
// реквизиты объекта («Объект.Реквизит») – и данными сценария, до и после правки. Процедуру, которую исполнило только
// нажатие формы, до которой правка не дошла иначе (команда, событие элемента, изменение поля – ext_reach.go), – тот же
// сценарий с нажатием «при X»: обработчик выбора строки, ПриИзменении, команда тоже ветвятся по данным
// (ТекущиеДанные, реквизит, параметр).

// extFormWitMax – сценариев «при X» на отчёт.
const extFormWitMax = 3

// Правка модуля объекта или общего модуля, которую исполнил сценарий формы (ОбработкаЗаполнения при вводе на
// основании, ПередЗаписью при записи из формы), – тоже «при X» этого сценария: допущениями того модуля. У порта перебор
// уходит только в контексты кода (места вызова), а у события платформы их нет – ветка «Если
// ДанныеЗаполнения.Свойство("Имя")» с неизвестным основанием проходилась обеими сторонами одинаково. Такой прогон
// берётся в отчёт, только если правка в нём что-то изменила, и не больше extFormWitTries прогонов на отчёт.
const extFormWitTries = 6

// extFormModule – ключ модуля формы в допущениях (rt.Assumptions: вид, тип, имя контекста формы).
var extFormModule = []any{"form", "", "модуль формы"}

// ExtFormWitNote – пояснение места «сценарий формы при X».
const ExtFormWitNote = "«сценарий формы при X» – тот же сценарий формы, X – значения, при которых правка модуля " +
	"формы исполняется или решает иначе (перебор значений правки): исполнитель подставил их там, где значения не знал."

// extWitBase – сценарий формы, на котором исполняется «при X»: spec, подпись места и процедуры, которые он исполнил.
type extWitBase struct {
	spec  Spec
	label string
	ran   map[Proc]bool
}

// extRanBase – сценарий spec с подписью label для «при X»: процедуры, которые исполнил его прогон x (extRunPair).
func extRanBase(spec Spec, label string, x canon.Obj) extWitBase {
	b := extWitBase{spec: spec, label: label, ran: map[Proc]bool{}}
	for _, r := range list(mustGet(x, "ran")) {
		b.ran[Proc{pstr(list(r)[0]), pstr(list(r)[1])}] = true
	}
	return b
}

// extFormWitness – сценарии «при X» по перебору значений правки модулей форм, объектов и общих модулей, процедуры
// которых исполнил сценарий bases (первый – сценарий формы отчёта, затем нажатия и вызовы напрямую ext_reach.go).
func extFormWitness(before, after *source.Repo, edited *py.Dict[string, []string], bases []extWitBase,
	ra, rb *Runner) []any {
	out := []any{}
	seen := map[string]bool{}
	cache := map[string]*extWitModule{} // перебор значений модуля – один на все сценарии
	done := extExistingRan(bases)       // процедуры, которые исполнил записанный объект, – ext_witness_derived.go
	tries := 0                          // прогоны правок модулей не форм
	for _, b := range bases {
		attrs := extChangeAttrs(before, after, b.spec) // поля, которые меняет сценарий, – ext_witness_change.go
		for path, ns := range edited.All() {
			mod := extFormModule
			switch md := impModule(before, path); md.mk {
			case "form":
			case "object":
				mod = []any{md.mk, md.kind, md.name}
			case "common":
				mod = []any{md.mk, "", md.name}
			default:
				continue
			}
			hit := false
			for _, n := range ns {
				hit = hit || b.ran[Proc{path, n}]
			}
			if !hit {
				continue
			}
			got, ok := cache[path]
			if !ok {
				textA, okA := extReadText(before, path)
				textB, okB := extReadText(after, path)
				got = &extWitModule{path: path, textA: textA, textB: textB, inputs: extFormInputs(after, path)}
				mb := wModule(textB)
				if okA && okB {
					var xt map[string][]string
					if mod[0] == "form" {
						xt = extFormTypes(after, path) // типы реквизитов формы – ext_witness_typed.go
					}
					// и заменённые операторы под условием – ext_witness_replaced.go
					got.fs, _ = witnessFindingsT(textA, textB, nil, true, xt)
					got.fos = extModuleFos(mb) // имена со значением опции – ext_witness_fo.go
				}
				if mod[0] == "form" {
					got.attrs, got.sets, got.toggles = extFormAttrs(after, path, got.inputs), extModuleSets(mb),
						extModuleToggles(mb)
					got.args = extCallArgs(mb) // аргументы вызовов процедур – ext_witness_args.go
					got.lits = extCallLits(mb) // и литералом – ext_witness_caller.go
					got.onChange, got.create = extFormOnChange(after, path)
					got.derived = extModuleDerived(mb) // флаги из данных объекта – ext_witness_derived.go
					got.params = extModuleParams(mb)   // флаги из параметров открытия – ext_witness_param.go
					// команды по обработчику – ext_witness_setter.go
					got.cmds = extFormCommands(after, path)
				}
				cache[path] = got
			}
			out = append(out, extFormWitRuns(got, b, mod, seen, len(out), &tries, ra, rb, edited, attrs, done)...)
		}
	}
	return out
}

// extWitModule – перебор значений модуля правки для «при X»: тексты до и после, находки; у модуля формы – реквизиты с
// полем ввода (ext_witness_input.go), реквизиты без поля и литералы, которые им присваивает модуль (extFormState), и
// имена, которые модуль переключает (ext_witness_again.go), аргументы вызовов процедур (ext_witness_args.go); у всех –
// имена со значением опции (ext_witness_fo.go).
type extWitModule struct {
	path         string
	textA, textB string
	fs           []WitnessFinding
	inputs       map[string]string
	attrs        map[string]string
	sets         map[string]map[string][]any
	toggles      map[string][]string
	args         map[string]map[string][]extArg
	lits         map[string]map[string]map[string][]any // (ext_witness_caller.go) литеральные аргументы вызовов
	fos          map[string]string
	onChange     map[string]string     // (ext_witness_onchange.go) обработчик изменения поля → поле
	create       map[string]bool       // и обработчики открытия формы
	derived      map[string]bool       // (ext_witness_derived.go) имена, которые модуль вычисляет из данных объекта
	params       map[string][]bsl.Expr // (ext_witness_param.go) и из параметров формы
	cmds         map[string][]string   // (ext_witness_setter.go) обработчик команды → команды
}

// extFormWitRuns – прогоны «при X» сценария b по перебору m модуля mod (ключ допущений); have – уже на отчёте, tries –
// прогоны модулей не форм; attrs – поля сценария b, привязанные к реквизитам объекта (extChangeAttrs).
func extFormWitRuns(m *extWitModule, b extWitBase, mod []any, seen map[string]bool, have int, tries *int,
	ra, rb *Runner, edited *py.Dict[string, []string], attrs map[string]string, done map[Proc]bool) []any {
	var out []any
	form := mod[0] == "form"
	for _, f := range m.fs {
		for _, a := range f.ExtAssume {
			change := extInputChange(a.Input, m.inputs)
			data, _ := get(b.spec, "data").(canon.Obj)
			data = append(canon.Obj{}, data...)
			var argParts []string
			// (base.Ext) изменения полей перед изменениями сценария – ext_witness_onchange.go
			var pre []any
			if form { // параметр процедуры – аргументом вызова: ext_witness_args.go
				data, change, argParts = extArgData(data, change, a.Values, f.Proc, m.args, m.inputs, m.attrs, m.sets)
			}
			if have+len(out) >= extFormWitMax || len(a.Values) == 0 && len(change) == 0 ||
				!form && *tries >= extFormWitTries || !extWitnessBoth(m.textA, m.textB, f.Proc, a.Names) {
				continue
			}
			key := string(canon.Encode([]any{b.label, mod, a.Values, a.Data, change}))
			if seen[key] {
				continue
			}
			seen[key] = true
			// метка – значения имён, как их пишет код (реквизит объекта – и данными), и аргументов вызова
			vparts := append(extLabelParts(&a), argParts...)
			// ввод в поле, и с тем же именем в допущениях – один раз, с пометкой ввода: реквизит формы ядро знает с
			// открытия, допущение его не перекрывает – значение ставит ввод
			for _, c := range change {
				n := pstr(list(c)[0])
				part := n + " = " + WitnessAssumeText(list(c)[1]) + " (ввод)"
				if i := slices.IndexFunc(vparts, func(p string) bool {
					return py.Lower(strings.SplitN(p, " = ", 2)[0]) == py.Lower(n)
				}); i >= 0 {
					vparts[i] = part
				} else {
					vparts = append(vparts, part)
				}
			}
			for _, kv := range a.Data {
				if _, rows := kv.V.([]any); !rows {
					data = set(data, kv.K, kv.V)
				}
			}
			if form {
				data = extParamPassed(data, a.Values)
				// свойства ПараметрыЗаписи, которые передаёт код, – ext_witness_writeparams.go
				data = extWriteParamsPassed(data, a.Values)
				var opened map[string]string // флаг из параметра открытия – форма с параметром: ext_witness_param.go
				data, opened = extParamDerived(data, a.Values, m.params)
				for i, p := range vparts {
					if n, ok := opened[py.Lower(strings.SplitN(p, " = ", 2)[0])]; ok {
						vparts[i] = p + " (форма открыта с параметром " + n + ")"
					}
				}
				data = extFormState(data, a.Values, m.attrs, m.sets, f.Proc)
				data = extFormRowsCount(data, a.Values, m.attrs) // строки таблицы формы – ext_witness_each.go
				// и строки, которые находит поиск процедуры правки, – ext_witness_found.go
				data = extFoundRowsCount(data, a.Values, m.attrs, m.textB, f.Proc)
				// состояние, которое ставит изменение другого поля, – вводом в него: ext_witness_onchange.go
				var fields map[string]string
				pre, fields = extStateChange(a.Values, m.attrs, m.sets, m.onChange, m.create, f.Proc, change)
				// параметр – значением вызова из обработчика изменения поля: ext_witness_caller.go
				byCall, callFields := extCallerChange(a.Values, f.Proc, m.lits, m.onChange, append(slices.Clone(change),
					pre...))
				pre = append(pre, byCall...)
				maps.Copy(fields, callFields)
				for i, p := range vparts {
					if fl, ok := fields[py.Lower(strings.SplitN(p, " = ", 2)[0])]; ok {
						vparts[i] = p + " (после ввода в " + fl + ")"
					}
				}
			} else if extObjOwn(mod, b.spec) {
				// реквизит модуля объекта – данными: ext_witness_obj.go, строки – ext_witness_rows.go
				for _, kv := range a.Obj {
					data = set(data, kv.K, extRowsData(kv.V))
				}
			}
			s := with(b.spec, "data", data, "assume", []any{canon.O("module", mod, "values", a.Values)})
			// поле, которое меняет сценарий, – значением перебора реквизита, а не «заполнено» (ext_witness_change.go)
			typedIn, typed := extChangeData(list(get(b.spec, "change")), a.Data, attrs)
			for i, p := range vparts {
				n := py.Lower(strings.SplitN(p, " = ", 2)[0])
				if n = strings.TrimPrefix(strings.TrimPrefix(n, "объект."), "object."); typed[n] {
					vparts[i] = p + " (ввод)"
				}
			}
			if len(change) > 0 || len(typed) > 0 || len(pre) > 0 {
				s = with(s, "change", append(append(slices.Clone(pre), typedIn...), change...))
			}
			if fo := extWitFo(a.Values, m.fos); len(fo) > 0 { // опция «при X» – опцией сценария: ext_witness_fo.go
				s = with(s, "fo", merge(objOf(get(b.spec, "fo")), fo))
			}
			label := b.label
			if form && !extWantsNew(a.Values, a.Names) && (extWitExisting(b.spec, a.Values, m.derived, done, m.path,
				f.Proc) || extWitOldRef(b.spec, a.Values, a.Names, done, m.path, f.Proc)) {
				// флаг из данных объекта (ext_witness_derived.go), ветка записанного объекта (ext_witness_newref.go)
				s, label = with(s, "existing", true), label+" (записанный)"
			} else if form && extWitNewRef(b.spec, a.Values, a.Names) {
				s, label = with(s, "existing", false), extNewRefLabel(label) // ветка нового объекта: ext_witness_newref.go
			}
			head := label
			label += " при " + strings.Join(vparts, ", ")
			if press, ok := extPressAgain(b.spec, b.ran, m.path, a.Values, m.sets, m.toggles); form && ok {
				s, label = with(s, "press", press), label+" (нажатия дважды)" // ext_witness_again.go
			}
			if form { // реквизит, который ставит команда формы, – её нажатием: ext_witness_setter.go
				if press, c, ok := extSetterPress(list(get(s, "press")), a.Values, m.attrs, m.sets, m.toggles, m.cmds,
					f.Proc); ok {
					s, label = with(s, "press", press), label+" (после нажатия "+c+")"
				}
			}
			x, run := extRunPairA(s, label, "witness", ra, rb, edited)
			// запись при X оборвала проверка заполнения до процедуры правки – с «заполнено» у обязательных:
			// ext_unfilled.go
			if fill, shown := extWitUnfilled(x, run, objOf(get(s, "data")), m.path, f.Proc); fill != nil {
				s, label = with(s, "data", fill), extFilledLabel(head, shown)+strings.TrimPrefix(label, head)
				t, _ := get(x, "took").(float64)
				x = extRunPair(s, label, "witness", ra, rb, edited)
				x = with(x, "took", math.Round((t+get(x, "took").(float64))*10)/10) // цена – оба повтора
			}
			if !form {
				if *tries++; len(list(get(x, "changes"))) == 0 {
					continue
				}
			}
			out = append(out, x)
		}
	}
	return out
}

// Параметр, которого форма не объявляет, доходит только до ПриСозданииНаСервере и только если его передали («Если
// Параметры.Свойство("ВидАктивности") Тогда Объект.ВидАктивности = Параметры.ВидАктивности»). Сценарий формы
// открывает её без параметров – ядро знает Свойство ложным, и допущение перебора «Свойство = Истина» его не
// перекрывает: ветка правки не исполнялась ни в одном прогоне. Здесь такое допущение – ещё и параметр в данных
// сценария со значением «заполнено»: Свойство истинно, значение – переданное, как у 1С.
//
// То же у стандартного параметра-структуры: «Если Параметры.Отбор.Свойство(ИмяОтбора) Тогда Реквизит =
// Параметры.Отбор[ИмяОтбора]» в форме списка, «Параметры.ЗначенияЗаполнения.Свойство("Вид")» в форме объекта. Не
// переданный, он – пустая структура, ядро знает Свойство ложным, и допущение «Свойство = Истина» ветку не открывало
// (бенч мутантов 7:040). Здесь параметр, у значения которого допущение спрашивает Свойство, – в данных «заполнено».

// extParamPassed – данные сценария формы data с параметрами, которые допущения vals считают переданными.
func extParamPassed(data, vals canon.Obj) canon.Obj {
	for _, kv := range vals {
		if kv.V != true {
			continue
		}
		name, ok := extParamOfProp(kv.K)
		if !ok {
			rest, ok := strings.CutPrefix(kv.K, "параметры.свойство('")
			if !ok {
				if rest, ok = strings.CutPrefix(kv.K, "parameters.property('"); !ok {
					continue
				}
			}
			var tail string
			if name, tail, _ = strings.Cut(rest, "'"); name == "" || strings.ContainsAny(name, ".()[ ") ||
				tail != ")" && !strings.HasPrefix(tail, ",") {
				continue
			}
		}
		key := "Параметры." + name
		if !slices.ContainsFunc(data, func(x canon.KV) bool { return py.Lower(x.K) == py.Lower(key) }) {
			data = append(data, canon.KV{K: key, V: "заполнено"})
		}
	}
	return data
}

// extParamOfProp – параметр, у значения которого допущение k спрашивает Свойство: «параметры.отбор.свойство(...)».
func extParamOfProp(k string) (string, bool) {
	for _, p := range [][2]string{{"параметры.", ".свойство("}, {"parameters.", ".property("}} {
		if rest, ok := strings.CutPrefix(k, p[0]); ok {
			if name, _, ok := strings.Cut(rest, p[1]); ok && name != "" && !strings.ContainsAny(name, ".()[ '") {
				return name, true
			}
		}
	}
	return "", false
}

// Реквизит формы без поля – состояние формы: флаг, который ставит обработчик создания по переданному параметру («Если
// Параметры.Свойство("ИзТелемаркетинга") Тогда ИзТелемаркетинга = Истина») или команда, а читает другой обработчик
// («Если ИзТелемаркетинга Тогда Отказ = Истина; ИзТелемаркетинга = Ложь» перед закрытием). Ядро знает его с открытия,
// допущение «при X» известного не перекрывает; перебор берёт такое состояние данными сценария (extStateData), только
// если процедура правки имени не присваивает, а присваивание после чтения делало реквизит её «переменной» – ветка
// правки не исполнялась ни до, ни после правки. Здесь реквизит из описания формы, которому допущение даёт значение, а
// другая процедура модуля присваивает тот же литерал, – данные сценария: ставятся до открытия, и модуль, который
// присваивает реквизиту при создании безусловно, их перезапишет, как у 1С.

// extFormState – данные сценария формы data с реквизитами формы attrs, которым допущения vals дают значение, которое
// присваивает им процедура модуля, кроме proc (sets – extModuleSets).
func extFormState(data, vals canon.Obj, attrs map[string]string, sets map[string]map[string][]any,
	proc string) canon.Obj {
	for _, kv := range vals {
		name, ok := attrs[kv.K]
		if !ok || slices.ContainsFunc(data, func(x canon.KV) bool { return py.Lower(x.K) == kv.K }) {
			continue
		}
		if v := extStateData(kv.K, kv.V, py.Lower(proc), nil, sets); v != wMiss {
			data = append(data, canon.KV{K: name, V: v})
		}
	}
	return data
}

// extFormAttrs – реквизиты формы модуля path (имя в нижнем регистре → имя), кроме основного и реквизитов с полем ввода
// (inputs – их значение ставит ввод в поле).
func extFormAttrs(r *source.Repo, path string, inputs map[string]string) map[string]string {
	out := map[string]string{}
	text, ok := extReadText(r, strings.TrimSuffix(path, "/Module.bsl")+".xml")
	if !ok || text == "" {
		return out
	}
	root, err := etree.FromText(text)
	if err != nil {
		return out
	}
	for _, el := range root.FindAll(logform + "Attributes/" + logform + "Attribute") {
		name, _ := el.Get("name")
		if main, _ := el.FindText(logform + "MainAttribute"); name == "" || main == "true" {
			continue
		}
		if _, in := inputs[py.Lower(name)]; !in {
			out[py.Lower(name)] = name
		}
	}
	return out
}

// extReadText – текст модуля на стороне правки; ok=false – файла нет или не прочитан.
func extReadText(r *source.Repo, path string) (text string, ok bool) {
	defer func() {
		if recover() != nil {
			text, ok = "", false
		}
	}()
	return impRead(r, path), true
}
