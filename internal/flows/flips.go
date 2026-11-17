// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/flips.py
//
// Карта влияния: что меняет каждый вход сценария. Базовый прогон и перевороты – прогоны, которые отличаются от него
// одним входом (опция, значение реквизита, роли и права, новый или записанный объект, записать или провести, поле,
// которое меняет пользователь, команда формы); у каждого – разница с базовым (diff.go). Второй шаг «при X: Y» –
// перевороты входов, которые код начал читать только после X.
//
// Прогоны – горутинами (par.Map), а не процессами: результат – по порядку входов, как у Python. Исход прогона
// (факты, прочитанные входы, исполненные процедуры – без самого прогона) – в кеше Runner по сценарию с порядком
// ключей: тот же сценарий в другой карте того же Runner (карты до и после правки, второй шаг поверх переворота,
// режимы поверх – check.go) не исполняется заново. Ответ – тот же: прогон детерминирован, кроме времени и памяти.
package flows

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/par"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	EnumMax    = 8   // значений перечисления на реквизит, если код объекта их не называет
	SaidMax    = 20  // значений перечисления, которые называет код объекта
	FlipsMax   = 40  // переворотов на карту
	NextPer    = 4   // второго шага на переворот
	NextMax    = 90  // второго шага на карту (порядок – nextOrder)
	NextValues = 3   // значений входа во втором шаге и у «изменить поле»
	RightsMax  = 4   // переворотов прав (ПравоДоступа) на карту
	ModesOver  = 8   // разница карт: переворотов, у которых правка поменяла поведение, – с режимами поверх
	RolesShown = 4   // ролей в подписи переворота ролей
	RestNames  = 8   // имён одного вида в строке «ещё N» раздела переворота
	PathShown  = 4   // процедур в строке переворота без изменений поведения
	ValueMax   = 80  // знаков значения в строке карты
	KeyMax     = 160 // знаков части ключа: текст сообщения, исключения
	PerFlip16  = 16  // изменений на переворот в карте текстом (markdown per_flip)
)

const (
	boolType = "xs:boolean"
	Filled   = "заполнено" // данные сценария: ссылка заполнена неизвестным значением
)

var (
	refType = pyre.MustCompile(`cfg:(?:Catalog|Document|ChartOfCharacteristicTypes|ChartOfAccounts|BusinessProcess|Task)Ref\.`, 0)
	refName = pyre.MustCompile(`cfg:(\w+)Ref\.(\w+)`, 0)
	decimal = pyre.MustCompile(`-?\d+(\.\d+)?`, 0)
	word    = pyre.MustCompile(`\w+`, 0)
)

// predef – ссылки с предопределёнными элементами: вид ссылки → (менеджер в коде, вид в ПредопределенноеЗначение и
// данных); predefData – вид в данных сценария.
var (
	predef = map[string][2]string{"Catalog": {"Справочники|Catalogs", "Справочник|Catalog"},
		"ChartOfCharacteristicTypes": {"ПланыВидовХарактеристик|ChartsOfCharacteristicTypes",
			"ПланВидовХарактеристик|ChartOfCharacteristicTypes"},
		"ChartOfAccounts": {"ПланыСчетов|ChartsOfAccounts", "ПланСчетов|ChartOfAccounts"},
		"ChartOfCalculationTypes": {"ПланыВидовРасчета|ChartsOfCalculationTypes",
			"ПланВидовРасчета|ChartOfCalculationTypes"}}
	predefData = map[string]string{"Catalog": "Справочник", "ChartOfCharacteristicTypes": "ПланВидовХарактеристик",
		"ChartOfAccounts": "ПланСчетов", "ChartOfCalculationTypes": "ПланВидовРасчета"}
)

// Flip – переворот: подпись, вход и что он меняет в сценарии – поля сценария поверх (Spec: режим; у extra – весь
// сценарий), опции, данные, права, изменения полей, нажатия.
type Flip struct {
	Label            string
	Input            []any
	Spec             canon.Obj
	Fo, Data, Rights canon.Obj
	Change, Press    []any
}

// FlipsOf – перевороты из словарей {"label", "input", "spec"} (extra: patch.First, check).
func FlipsOf(xs []any) []Flip {
	out := make([]Flip, 0, len(xs))
	for _, x := range xs {
		s, _ := get(x, "spec").(canon.Obj)
		out = append(out, Flip{Label: pstr(mustGet(x, "label")), Input: list(mustGet(x, "input")), Spec: s})
	}
	return out
}

func inputIs(in []any, a, b string) bool {
	return len(in) == 2 && pyEq(in[0], a) && pyEq(in[1], b)
}

// merge – {**a, **b}.
func merge(a, b canon.Obj) canon.Obj {
	out := slices.Clone(a)
	for _, kv := range b {
		out = set(out, kv.K, kv.V)
	}
	return out
}

func objOf(v any) canon.Obj {
	o, _ := v.(canon.Obj)
	return o
}

// lowerData – {k.lower(): v for k, v in (spec.get("data") or {}).items()}.
func lowerData(spec canon.Obj) map[string]any {
	out := map[string]any{}
	for _, kv := range objOf(get(spec, "data")) {
		out[py.Lower(kv.K)] = kv.V
	}
	return out
}

// specOf – _spec(base, flip): сценарий переворота.
func specOf(b canon.Obj, f Flip) canon.Obj {
	s := merge(b, f.Spec)
	if len(f.Rights) > 0 {
		s = set(s, "rights", merge(objOf(get(b, "rights")), f.Rights))
	}
	if len(f.Change) > 0 {
		s = set(s, "change", append(slices.Clone(list(get(b, "change"))), f.Change...))
	}
	if len(f.Press) > 0 {
		s = set(s, "press", append(slices.Clone(list(get(b, "press"))), f.Press...))
	}
	if len(f.Fo) > 0 {
		s = set(s, "fo", merge(objOf(get(b, "fo")), f.Fo))
	}
	if len(f.Data) > 0 {
		s = set(s, "data", merge(objOf(get(b, "data")), f.Data))
	}
	return s
}

// EnumValues – enum_values: имена значений перечисления (конфигурация и расширения).
type EnumValues func(name string) ([]string, error)

func repoEnumValues(r *Runner) EnumValues {
	return func(name string) ([]string, error) {
		xs, err := r.Repo.EnumXMLs(name)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, x := range xs {
			m, err := meta.LoadMeta(x)
			if err != nil {
				return nil, err
			}
			for _, v := range m.ValueNames {
				out = append(out, v[0])
			}
		}
		return out, nil
	}
}

func isStrs(tt []any, s ...string) bool {
	if len(tt) != len(s) {
		return false
	}
	for i := range tt {
		if !pyEq(tt[i], s[i]) {
			return false
		}
	}
	return true
}

// allRef – tt and all(REF.match(x) for x in tt).
func allRef(tt []any) bool {
	for _, x := range tt {
		if refType.Match(pstr(x)) == nil {
			return false
		}
	}
	return len(tt) > 0
}

func empty(v any) bool {
	s, ok := v.(string)
	return v == nil || ok && s == ""
}

func orEmpty(v string) string {
	if v == "" {
		return "пусто"
	}
	return v
}

func attrFlip(proper, label, v string) Flip {
	return Flip{Label: proper + " = " + label, Input: []any{"attr", proper}, Data: canon.O(proper, v)}
}

// flipsOf – _flips(kind, name, seen, data, types, enum_values, own_text): перевороты одного входа.
func flipsOf(kind, name string, seen any, data map[string]any, types canon.Obj, enumValues EnumValues,
	ownText string) ([]Flip, error) {
	if kind == "fo" {
		on := !pyEq(seen, "Ложь")
		label := "вкл"
		if on {
			label = "выкл"
		}
		return []Flip{{Label: "ФО " + name + " = " + label, Input: []any{"fo", name}, Fo: canon.O(name, !on)}}, nil
	}
	proper, found := "", false
	for _, kv := range types {
		if py.Lower(kv.K) == py.Lower(name) {
			proper, found = kv.K, true
			break
		}
	}
	if !found {
		return nil, nil
	}
	tv, _ := types.Get(proper)
	tt := list(tv)
	cur := data[py.Lower(proper)]
	var vals []string
	switch {
	case isStrs(tt, boolType):
		vals = []string{"Истина"}
		if pstr(cur) == "Истина" {
			vals = []string{"Ложь"}
		}
	case len(tt) == 1 && strings.HasPrefix(pstr(tt[0]), "cfg:EnumRef."):
		_, enum, _ := strings.Cut(pstr(tt[0]), ".")
		all, err := enumValues(enum)
		if err != nil {
			return nil, err
		}
		var rest []string
		for _, v := range all {
			if !pyEq(v, cur) {
				rest = append(rest, v)
			}
		}
		said := map[string]int{}
		re := pyre.MustCompile(`(?:Перечисления|Enums)\.`+pyre.Escape(enum)+`\.(\w+)`, pyre.I)
		for _, m := range re.FindAll(ownText) {
			said[py.Lower(m)]++
		}
		ranked := slices.Clone(rest)
		slices.SortStableFunc(ranked, func(a, b string) int { return said[py.Lower(b)] - said[py.Lower(a)] })
		var named []string
		for _, v := range ranked {
			if said[py.Lower(v)] > 0 {
				named = append(named, v)
			}
		}
		switch {
		case len(ranked) <= EnumMax:
			vals = ranked
		case len(named) > 0:
			vals = head(named, SaidMax)
		default:
			vals = head(ranked, EnumMax)
		}
	case allRef(tt) || isStrs(tt, "xs:dateTime"):
		v := ""
		if empty(cur) {
			v = Filled
		}
		out := []Flip{attrFlip(proper, orEmpty(v), v)}
		for _, x := range saidPredef(tt, ownText) {
			if py.Lower(pstr(cur)) != py.Lower(x[1]) {
				out = append(out, attrFlip(proper, x[0], x[1]))
			}
		}
		return out, nil
	case isStrs(tt, "xs:decimal"):
		re := pyre.MustCompile(`\b`+pyre.Escape(proper)+`\s*(?:=|<>)\s*(\d+(?:\.\d+)?)\b`, pyre.I)
		for _, v := range uniq(re.FindAll(ownText)) {
			if v != pstr(cur) {
				vals = append(vals, v)
			}
		}
		vals = head(vals, EnumMax)
		if len(vals) == 0 {
			vals = []string{"0"}
			if c := pstr(cur); c == "0" || c == "None" || c == "" {
				vals = []string{"1"}
			}
		}
	default:
		return nil, nil
	}
	out := make([]Flip, 0, len(vals))
	for _, v := range vals {
		out = append(out, attrFlip(proper, orEmpty(v), v))
	}
	return out, nil
}

// saidPredef – _said_predef(types, own_text): предопределённые элементы ссылки одного типа, которые называет код
// объекта, по числу упоминаний → [(элемент, значение данных «Справочник.Имя.Элемент»)] до SaidMax.
func saidPredef(tt []any, ownText string) [][2]string {
	if len(tt) != 1 {
		return nil
	}
	m := refName.FullMatch(pstr(tt[0]))
	if m == nil {
		return nil
	}
	p, ok := predef[m.Group(1)]
	if !ok {
		return nil
	}
	name := pyre.Escape(m.Group(2))
	got := pyre.MustCompile(`\b(?:`+p[0]+`)\.`+name+`\.(\w+)\b(?!\s*\()`, pyre.I).FindAll(ownText)
	got = append(got, pyre.MustCompile(`["'](?:`+p[1]+`)\.`+name+`\.(\w+)["']`, pyre.I).FindAll(ownText)...)
	proper := map[string]string{}
	said := newCounter[string]()
	for _, x := range got {
		lx := py.Lower(x)
		if _, ok := proper[lx]; !ok {
			proper[lx] = x
		}
		said.add(lx, 1)
	}
	var out [][2]string
	for _, x := range said.mostCommon() {
		if x == "пустаяссылка" || x == "emptyref" {
			continue
		}
		if len(out) == SaidMax {
			break
		}
		out = append(out, [2]string{proper[x], predefData[m.Group(1)] + "." + m.Group(2) + "." + proper[x]})
	}
	return out
}

// decisionIn – e[5]["in"] события.
func decisionIn(e TEvent) []any {
	return list(get(e.D, "in"))
}

// Candidates – candidates(brief, enum_values, own_text, limit, changeable, commands): входы базового прогона →
// перевороты. Порядок: сценарий (modeFlips), по одному перевороту на вход решения (по числу решений), роли и права,
// строки, изменения полей, команды, остальные значения перечислений, затем опции не из решений; до limit.
// Опции видимости элементов (fo_lists) – в порядке первого появления: у Python – обход множества (PYBUGS.md).
func Candidates(b *Brief, enumValues EnumValues, ownText string, limit int, changeable, commands []string) ([]Flip,
	error) {
	run := b.Run
	spec, types := run.Spec, run.AttrTypes
	data := lowerData(spec)
	inputs := newCounter[inputKey]()
	value := map[inputKey]any{}
	for _, e := range b.T.Events {
		if e.Kind != "decision" || e.Call < 0 || b.Layer[e.Call] == LIB {
			continue
		}
		for _, x := range decisionIn(e) {
			it := list(x)
			if k := pstr(it[0]); k == "fo" || k == "attr" {
				key := inputKey{k, pstr(it[2])}
				inputs.add(key, 1000)
				if _, ok := value[key]; !ok {
					value[key] = it[3]
				}
			}
		}
	}
	for _, kv := range objOf(get(run.Result, "fo")) {
		for _, name := range list(kv.V) {
			inputs.add(inputKey{"fo", pstr(name)}, 10)
		}
	}
	for _, kv := range run.FoLists { // видимость элемента опциями – платформой
		var names []string
		for _, x := range list(kv.V) {
			for _, n := range list(x) {
				names = append(names, pstr(n))
			}
		}
		for _, n := range uniq(names) {
			inputs.add(inputKey{"fo", n}, 10)
		}
	}
	for _, r := range list(get(b.T.Raw, "reads")) {
		x := list(r)
		call := toInt(x[0])
		if pstr(x[1]) == "fo" && call >= 0 && b.Layer[call] != LIB {
			key := inputKey{"fo", pstr(x[3])}
			inputs.add(key, 1)
			if _, ok := value[key]; !ok {
				value[key] = x[5]
			}
		}
	}
	var first, rest, late []Flip
	for _, k := range inputs.mostCommon() {
		fs, err := flipsOf(k.kind, k.name, value[k], data, types, enumValues, ownText)
		if err != nil {
			return nil, err
		}
		if k.kind == "fo" {
			if inputs.get(k) >= 1000 {
				first = append(first, fs...)
			} else {
				late = append(late, fs...)
			}
			continue
		}
		if len(fs) > 0 {
			first = append(first, fs[0])
			rest = append(rest, fs[1:]...)
		}
	}
	out := modeFlips(spec, run.Type, readsLoad(b))
	out = append(out, first...)
	out = append(out, rightFlips(b)...)
	out = append(out, rowFlips(spec, run.TsTypes)...)
	ch, err := changeFlips(spec, changeable, types, enumValues, ownText)
	if err != nil {
		return nil, err
	}
	out = append(out, ch...)
	out = append(out, pressFlips(spec, commands)...)
	out = append(out, rest...)
	out = append(out, late...)
	return head(out, limit), nil
}

// OnChange – on_change(form_xml, attrs): поля шапки формы с обработчиком ПриИзменении → [реквизит объекта] в порядке
// формы.
func OnChange(formXML string, attrs []string) ([]string, error) {
	proper := map[string]string{}
	for _, a := range attrs {
		proper[py.Lower(a)] = a
	}
	root, err := etree.FromText(formXML)
	if err != nil {
		return nil, err
	}
	var out []string
	for el := range root.Iter("") {
		dp, _ := el.FindText(logform + "DataPath")
		path := strings.Split(dp, ".")
		if len(path) != 2 || path[0] != "Объект" && path[0] != "Object" {
			continue
		}
		p, ok := proper[py.Lower(path[1])]
		if !ok {
			continue
		}
		has := false
		for _, e := range el.FindAll(logform + "Events/" + logform + "Event") {
			if n, _ := e.Get("name"); n == "OnChange" {
				has = true
				break
			}
		}
		if has && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// changeFlips – _change_flips: пользователь после открытия меняет поле шапки с ПриИзменении – до NextValues значений
// на поле; поле, которое меняет сам сценарий, – нет.
func changeFlips(spec canon.Obj, changeable []string, types canon.Obj, enumValues EnumValues, ownText string) ([]Flip,
	error) {
	done := map[string]bool{}
	for _, x := range list(get(spec, "change")) {
		done[py.Lower(pstr(list(x)[0]))] = true
	}
	data := lowerData(spec)
	var out []Flip
	for _, name := range changeable {
		if done[py.Lower(name)] {
			continue
		}
		var tt []any
		for _, kv := range types {
			if py.Lower(kv.K) == py.Lower(name) {
				tt = list(kv.V)
				break
			}
		}
		d := data
		if allRef(tt) || isStrs(tt, "xs:dateTime") {
			d = map[string]any{}
			for k, v := range data {
				d[k] = v
			}
			d[py.Lower(name)] = ""
		}
		fs, err := flipsOf("attr", name, nil, d, types, enumValues, ownText)
		if err != nil {
			return nil, err
		}
		for _, f := range head(fs, NextValues) {
			kv := f.Data[0]
			out = append(out, Flip{Label: "изменить " + f.Label, Input: []any{"change", kv.K},
				Change: []any{[]any{kv.K, kv.V}}})
		}
	}
	return out, nil
}

// FormCommands – form_commands(form_xml, form_text): команды формы с действием в модуле формы → [имя] в порядке формы.
func FormCommands(formXML, formText string) ([]string, error) {
	root, err := etree.FromText(formXML)
	if err != nil {
		return nil, err
	}
	var out []string
	for c := range root.Iter(logform + "Command") {
		a, _ := c.FindText(logform + "Action")
		action := py.Strip(a)
		name, _ := c.Get("name")
		if name == "" || action == "" {
			continue
		}
		re := pyre.MustCompile(`^[ \t]*(?:асинх[ \t]+|async[ \t]+)?(?:процедура|функция|procedure|function)[ \t]+`+
			pyre.Escape(action)+`[ \t]*\(`, pyre.I|pyre.M)
		if re.Search(formText) != nil {
			out = append(out, name)
		}
	}
	return out, nil
}

// pressFlips – _press_flips: нажать команду формы; команду, которую нажимает сам сценарий, – нет.
func pressFlips(spec canon.Obj, commands []string) []Flip {
	done := map[string]bool{}
	for _, x := range list(get(spec, "press")) {
		done[py.Lower(pstr(x))] = true
	}
	var out []Flip
	for _, c := range commands {
		if !done[py.Lower(c)] {
			out = append(out, Flip{Label: "нажать " + c, Input: []any{"press", c}, Press: []any{c}})
		}
	}
	return out
}

// modeFlips – _mode_flips(spec, kind, load): новый ↔ записанный, у документа с записью – записать ↔ провести, запись,
// где код читает ОбменДанными.Загрузка, – записать обменом.
func modeFlips(spec canon.Obj, kind string, load bool) []Flip {
	existing := truthy(get(spec, "existing"))
	label := "записанный"
	if existing {
		label = "новый"
	}
	out := []Flip{{Label: "Объект = " + label, Input: []any{"mode", "Объект"}, Spec: canon.O("existing", !existing)}}
	if kind == "Document" && (truthy(get(spec, "write")) || truthy(get(spec, "post"))) {
		post := !truthy(get(spec, "post"))
		label = "записать"
		if post {
			label = "провести"
		}
		out = append(out, Flip{Label: "Действие = " + label, Input: []any{"mode", "Действие"},
			Spec: canon.O("post", post, "write", true)})
	}
	if load && truthy(get(spec, "write")) && !truthy(get(spec, "post")) && !truthy(get(spec, "load")) {
		out = append(out, Flip{Label: "ОбменДанными.Загрузка = Истина (запись обменом)",
			Input: []any{"mode", "Загрузка"}, Spec: canon.O("load", true)})
	}
	return out
}

// readsLoad – _reads_load: код записи читает ОбменДанными.Загрузка (решение – и в библиотеке).
func readsLoad(b *Brief) bool {
	for _, e := range b.T.Events {
		if e.Kind != "decision" {
			continue
		}
		for _, x := range decisionIn(e) {
			it := list(x)
			if pyEq(it[0], "mode") && pyEq(it[1], "загрузка") {
				return true
			}
		}
	}
	return false
}

// rightFlips – _right_flips: роли – двумя переворотами всех сразу («нет» и «есть»), право – «нет», до RightsMax по
// числу решений.
func rightFlips(b *Brief) []Flip {
	roles := canon.Obj{}
	rights := newCounter[[2]string]()
	for _, e := range b.T.Events {
		if e.Kind != "decision" || e.Call < 0 || b.Layer[e.Call] == LIB {
			continue
		}
		for _, x := range decisionIn(e) {
			it := list(x)
			if !pyEq(it[0], "right") {
				continue
			}
			key, name := pstr(it[1]), pstr(it[2])
			switch {
			case strings.HasPrefix(key, "роль:") && key != "роль:?": // имя роли из переменной – не вход
				if _, ok := roles.Get(key); !ok {
					roles = append(roles, canon.KV{K: key,
						V: strings.TrimSuffix(strings.TrimPrefix(name, "РольДоступна("), ")")})
				}
			case strings.HasPrefix(key, "право:"):
				rights.add([2]string{key, name}, 1)
			}
		}
	}
	var out []Flip
	if len(roles) > 0 {
		var names []string
		for _, kv := range roles {
			names = append(names, pstr(kv.V))
		}
		shown := joinMore(names, RolesShown)
		for _, on := range []bool{false, true} {
			r := canon.Obj{}
			for _, kv := range roles {
				r = append(r, canon.KV{K: kv.K, V: on})
			}
			label := "нет"
			if on {
				label = "есть"
			}
			out = append(out, Flip{Label: "Роли " + shown + " = " + label, Input: []any{"right", "роли"}, Rights: r})
		}
	}
	for _, k := range head(rights.mostCommon(), RightsMax) {
		out = append(out, Flip{Label: k[1] + " = нет", Input: []any{"right", k[0]}, Rights: canon.O(k[0], false)})
	}
	return out
}

// reachKey – (адрес, вид, имя) входа решения; reachVal – (значение, точно).
type (
	reachKey struct{ at, k, name string }
	reachVal struct {
		v    any
		sure bool
	}
	Reach = py.Dict[reachKey, reachVal]
)

// Reached – reached(brief): входы решений и свойств формы своего и прикладного кода → {(адрес, вид, имя): (значение,
// точно)}; точно – хоть раз на пути, который исполнен при любых данных.
func Reached(b *Brief) *Reach {
	type nk struct{ k, key string }
	names := map[nk][2]any{}
	for _, r := range list(get(b.T.Raw, "reads")) {
		x := list(r)
		names[nk{pstr(x[1]), pstr(x[2])}] = [2]any{x[3], x[5]}
	}
	out := py.NewDict[reachKey, reachVal]()
	for _, e := range b.T.Events {
		if e.Kind != "decision" && e.Kind != "prop" || e.Call < 0 || b.Layer[e.Call] == LIB {
			continue
		}
		_, at := b.Site(e.Call, e.Line)
		for _, x := range decisionIn(e) {
			var k, key string
			it, isList := x.([]any)
			if isList {
				k, key = pstr(it[0]), pstr(it[1])
			} else {
				var ok bool
				if k, key, ok = strings.Cut(pstr(x), ":"); !ok {
					panic(&py.Exc{Type: "ValueError", Msg: "not enough values to unpack (expected 2, got 1)"})
				}
			}
			if k != "fo" && k != "attr" {
				continue
			}
			var name, v any
			if isList {
				name, v = it[2], it[3]
			} else if nv, ok := names[nk{k, key}]; ok {
				name, v = nv[0], nv[1]
			} else {
				name, v = key, ""
			}
			n := key
			if truthy(name) {
				n = pstr(name)
			}
			rk := reachKey{at, k, n}
			old, ok := out.Get(rk)
			if !ok {
				old = reachVal{v, false}
			}
			out.Set(rk, reachVal{old.v, old.sure || e.Maybe == 0})
		}
	}
	return out
}

// nextInput – вход второго шага: (вид, имя, значение).
type nextInput struct {
	kind, name string
	v          any
}

// nextInputs – next_inputs(base_reach, reach, changes, done): входы, прочитанные там, где базовый прогон их не читал
// или читал только «при некоторых данных», – сначала в местах изменений поведения, затем по числу мест; до NextPer.
func nextInputs(baseReach, reach *Reach, changes []any, done map[inputKey]bool) []nextInput {
	hot := hotOf(changes)
	score := newCounter[inputKey]()
	value := map[inputKey]any{}
	for rk, rv := range reach.All() {
		was, ok := baseReach.Get(rk)
		if ok && (was.sure || !rv.sure) || done[inputKey{rk.k, py.Lower(rk.name)}] {
			continue
		}
		key := inputKey{rk.k, rk.name}
		if hot[rk.at] {
			score.add(key, 1000)
		} else {
			score.add(key, 1)
		}
		if _, ok := value[key]; !ok {
			value[key] = rv.v
		}
	}
	var out []nextInput
	for _, k := range head(score.mostCommon(), NextPer) {
		out = append(out, nextInput{k.kind, k.name, value[k]})
	}
	return out
}

// hotOf – {c["at"] for c in changes if c["at"] and not c["service"]}.
func hotOf(changes []any) map[string]bool {
	hot := map[string]bool{}
	for _, c := range changes {
		if at := pstr(mustGet(c, "at")); at != "" && !truthy(mustGet(c, "service")) {
			hot[at] = true
		}
	}
	return hot
}

// rowFlips – _row_flips(spec, ts_types): колонки первой строки табличной части из данных сценария: булево наоборот,
// ссылка и дата «заполнено ↔ пусто».
func rowFlips(spec canon.Obj, tsTypes canon.Obj) []Flip {
	var out []Flip
	for _, kv := range objOf(get(spec, "data")) {
		ts := kv.K
		var cols canon.Obj
		for _, c := range tsTypes {
			if py.Lower(c.K) == py.Lower(ts) {
				cols = objOf(c.V)
				break
			}
		}
		rows, ok := kv.V.([]any)
		if !ok || len(rows) == 0 || len(cols) == 0 {
			continue
		}
		row0 := objOf(rows[0])
		row := map[string]any{}
		for _, x := range row0 {
			row[py.Lower(x.K)] = x.V
		}
		for _, c := range cols {
			col, tt := c.K, list(c.V)
			cur := row[py.Lower(col)]
			var v string
			switch {
			case isStrs(tt, boolType):
				v = "Истина"
				if pstr(cur) == "Истина" {
					v = "Ложь"
				}
			case allRef(tt) || isStrs(tt, "xs:dateTime"):
				if empty(cur) {
					v = Filled
				}
			default:
				continue
			}
			nw := canon.Obj{}
			for _, x := range row0 {
				if py.Lower(x.K) != py.Lower(col) {
					nw = append(nw, x)
				}
			}
			nw = set(nw, col, v)
			out = append(out, Flip{Label: ts + "[1]." + col + " = " + orEmpty(v), Input: []any{"row", ts, col},
				Data: canon.O(ts, append([]any{nw}, rows[1:]...))})
		}
	}
	return out
}

// attrRead – чтение реквизита объекта в вызове: процедура, имя, значение словами (_read до отбора по watch).
type attrRead struct {
	where Proc
	name  string
	v     any
}

// attrReads – чтения реквизитов объекта (kind "attr") своим кодом с известным значением, по порядку журнала.
func attrReads(b *Brief) []attrRead {
	var out []attrRead
	for _, r := range list(get(b.T.Raw, "reads")) {
		x := list(r)
		call := toInt(x[0])
		if pstr(x[1]) != "attr" || call < 0 || pyEq(x[5], "неизвестно") {
			continue
		}
		p := b.T.Calls.Proc[call]
		path, ok := b.Path(p)
		if !ok {
			continue // модуль вида, которого нет в путях журнала
		}
		out = append(out, attrRead{Proc{path, py.Lower(b.T.Procs[p].Name)}, pstr(x[3]), x[5]})
	}
	return out
}

// readOf – _read(brief, watch): реквизиты объекта, которые прочитали процедуры правки, → {имя: значение словами} –
// первое прочитанное.
func readOf(reads []attrRead, watch map[Proc]bool) canon.Obj {
	out := canon.Obj{}
	if len(watch) == 0 {
		return out
	}
	for _, r := range reads {
		if watch[r.where] {
			if _, ok := out.Get(r.name); !ok {
				out = append(out, canon.KV{K: r.name, V: r.v})
			}
		}
	}
	return out
}

// AsData – as_data(read, types): значения словами → данные сценария, где перевод точен: булево, перечисление, число,
// ссылка заполнена или пустая.
func AsData(read canon.Obj, types canon.Obj) canon.Obj {
	proper := map[string]string{}
	for _, kv := range types {
		proper[py.Lower(kv.K)] = kv.K
	}
	out := canon.Obj{}
	for _, kv := range read {
		n, ok := proper[py.Lower(kv.K)]
		var tt []any
		if ok {
			tv, _ := types.Get(n)
			tt = list(tv)
		}
		v, _ := kv.V.(string)
		switch {
		case isStrs(tt, boolType) && (v == "Истина" || v == "Ложь") ||
			isStrs(tt, "xs:decimal") && decimal.FullMatch(v) != nil:
			out = set(out, n, v)
		case len(tt) == 1 && strings.HasPrefix(pstr(tt[0]), "cfg:EnumRef.") && word.FullMatch(v) != nil:
			out = set(out, n, v)
		case len(tt) > 0 && allRefOrEnum(tt) && (v == Filled || v == "пустая ссылка"):
			if v == "пустая ссылка" {
				v = ""
			}
			out = set(out, n, v)
		}
	}
	return out
}

func allRefOrEnum(tt []any) bool {
	for _, x := range tt {
		if s := pstr(x); refType.Match(s) == nil && !strings.HasPrefix(s, "cfg:EnumRef.") {
			return false
		}
	}
	return true
}

// ---------- исход прогона и кеш Runner ----------

// flipOut – исход прогона для карты (_facts): факты, время, сбой, прочитанные входы, память, исполненные процедуры,
// чтения реквизитов; у базового – и что карта берёт из итога прогона.
type flipOut struct {
	facts *Facts // nil – прогон не исполнился
	took  float64
	err   string // «Тип: сообщение» – except Exception у Python
	pyErr error  // само исключение: базовый прогон его не ловит
	reach *Reach
	rss   any
	ran   map[Proc]bool
	reads []attrRead

	typ, name string
	form      any
	attrs     []string
	attrTypes canon.Obj
	runTook   float64
}

type outEntry struct {
	done chan struct{}
	out  *flipOut
	err  error
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// rssMB – _rss: VmRSS процесса, МБ (Linux); nil – не узнать.
func rssMB() any {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return nil
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(ln, "VmRSS:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				if n, err := strconv.ParseInt(f[0], 10, 64); err == nil {
					return n / 1024
				}
			}
		}
	}
	return nil
}

// PyExcText – f"{type(e).__name__}: {e}" исключения Python; ok=false – ошибка не из Python (ошибка порта).
func PyExcText(err error) (string, bool) {
	t := py.TypeOf(err)
	if t == "" {
		return "", false
	}
	msg := err.Error()
	if e, ok := err.(*py.Exc); ok {
		msg = e.Msg
	}
	return t + ": " + msg, true
}

// scenario – Scenario(r.Repo, spec) и r.Post; исключение ядра (паника *py.Exc, base.PyErr) – ошибкой.
func (r *Runner) scenario(spec Spec) (run *Run, err error) {
	if e := base.CatchAny(func() {
		run, err = scenarioWatch(r.Repo, spec, r.extWatch, r.extLines, r.compileWas, r.AssumeSeen, r.CompileDisk,
			r.extReuse, r.extStale)
	}); e != nil {
		return nil, e
	}
	if err == nil && r.Post != nil {
		r.Post(run)
	}
	return run, err
}

// outcomeOf – исход из прогона и его сводки (под except Exception вызывающего).
func outcomeOf(run *Run, b *Brief) *flipOut {
	return &flipOut{facts: FactsOf(b), reach: Reached(b), ran: Ran(b), reads: attrReads(b), typ: run.Type,
		name: run.Name, form: run.Form, attrs: run.Attrs, attrTypes: run.AttrTypes, runTook: run.Took}
}

// outcome – _facts: исход прогона сценария из кеша Runner (ключ – сценарий с порядком ключей: порядок данных – порядок
// присваиваний); исключение Python – в исходе (err), ошибка не из Python – ошибкой (не запоминается).
func (r *Runner) outcome(spec Spec) (*flipOut, error) {
	return r.cachedOut(spec, func() (*flipOut, error) {
		t0 := time.Now()
		var o *flipOut
		var err error
		if e := base.CatchAny(func() {
			var run *Run
			if run, err = r.scenario(spec); err != nil {
				return
			}
			var b *Brief
			if b, err = NewBrief(run, nil); err != nil {
				return
			}
			o = outcomeOf(run, b)
		}); e != nil {
			err = e
		}
		if err != nil {
			text, ok := PyExcText(err)
			if !ok {
				return nil, err
			}
			o = &flipOut{err: text, pyErr: err}
		}
		o.took, o.rss = round1(time.Since(t0).Seconds()), rssMB()
		return o, nil
	})
}

func (r *Runner) cachedOut(spec Spec, f func() (*flipOut, error)) (*flipOut, error) {
	k := string(canon.Encode(spec))
	r.mu.Lock()
	if r.outs == nil {
		r.outs = map[string]*outEntry{}
	}
	if e, ok := r.outs[k]; ok {
		r.mu.Unlock()
		<-e.done
		if e.err == nil {
			return e.out, nil
		}
		return r.cachedOut(spec, f)
	}
	e := &outEntry{done: make(chan struct{})}
	r.outs[k] = e
	r.mu.Unlock()
	e.out, e.err = f()
	if e.err != nil {
		r.mu.Lock()
		delete(r.outs, k)
		r.mu.Unlock()
	}
	close(e.done)
	return e.out, e.err
}

// baseRun – базовый прогон карты (не под except: исключение – ошибкой Build) с его сводкой; исход – и в кеш.
func (r *Runner) baseRun(spec Spec) (*Run, *Brief, error) {
	var run *Run
	var b *Brief
	var err error
	if e := base.CatchAny(func() {
		if run, err = r.scenario(spec); err != nil {
			return
		}
		b, err = NewBrief(run, nil)
	}); e != nil {
		return nil, nil, e
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err := r.cachedOut(spec, func() (o *flipOut, err error) {
		if e := base.CatchAny(func() { o = outcomeOf(run, b) }); e != nil {
			return nil, e
		}
		o.took, o.rss = run.Took, rssMB()
		return o, nil
	}); err != nil {
		return nil, nil, err
	}
	return run, b, nil
}

// ---------- карта ----------

// BuildOpts – параметры build: limit (предел своих переворотов), Procs (горутин; <= 0 – все ядра), Second (второй
// шаг), Watch (процедуры правки: hit – какие из них исполнил прогон, read – что они прочитали), Extra (перевороты сверх
// своих и предела), ModesOnly (только перевороты режима сценария).
type BuildOpts struct {
	Limit     int
	Procs     int
	Second    bool
	Watch     map[Proc]bool
	Extra     []Flip
	ModesOnly bool
}

// hitOf – sorted(ran & watch) списками [путь, имя].
func hitOf(ran, watch map[Proc]bool) []any {
	both := map[Proc]bool{}
	for p := range watch {
		if ran[p] {
			both[p] = true
		}
	}
	out := []any{}
	for _, p := range SortedProcs(both) {
		out = append(out, []any{p.Path, p.Name})
	}
	return out
}

// noDiff – разница переворота, который не исполнился.
func noDiff() canon.Obj {
	return canon.O("changes", []any{}, "noise", []any{}, "cascade", []any{})
}

// flipEntry – переворот карты: {"label", "input"[, "after"], "spec", "took", "error", "rss_mb", "hit", "read", **d}.
func flipEntry(label string, input []any, after any, spec canon.Obj, o *flipOut, watch map[Proc]bool,
	types canon.Obj, d canon.Obj) canon.Obj {
	e := canon.O("label", label, "input", input)
	if after != nil {
		e = append(e, canon.KV{K: "after", V: after})
	}
	var errText any
	if o.err != "" {
		errText = o.err
	}
	hit := []any{}
	read := canon.Obj{}
	if len(watch) > 0 && o.facts != nil {
		hit, read = hitOf(o.ran, watch), readOf(o.reads, watch)
	}
	e = append(e, canon.O("spec", spec, "took", o.took, "error", errText, "rss_mb", o.rss, "hit", hit,
		"read", AsData(read, types))...)
	return append(e, d...)
}

type nextJob struct {
	order  [4]int // (j > 0, not warm, i, j)
	f      Flip
	fFacts *Facts
	spec   canon.Obj
	g      Flip
}

// Build – build(repo, spec, limit, procs, second, watch, extra, modes_only): базовый прогон, перевороты его входов,
// разницы → {"base", "base_took", "took", "flips": [{"label", "input", "spec", "took", "error", "rss_mb", "hit", "read",
// "changes", "noise", "cascade"[, "unformed"]}], "base_hit"}. Второй шаг: у переворота, который меняет поведение, –
// перевороты входов, которые код начал читать только после него, поверх него и с разницей с ним («при X: Y», after –
// X). Сбой базового прогона – ошибкой; сбой переворота – в карте.
func Build(r *Runner, spec Spec, o BuildOpts) (canon.Obj, error) {
	t0 := time.Now()
	spec = merge(spec, canon.O("fo_consts", true)) // переворот опции – и её константы
	full := !o.ModesOnly && o.Limit > 0            // кандидатам нужна сводка базового прогона
	var (
		bo   *flipOut
		b    *Brief
		err  error
		took float64
	)
	if full {
		var run *Run
		if run, b, err = r.baseRun(spec); err != nil {
			return nil, err
		}
		took = run.Took
	}
	if bo, err = r.outcome(spec); err != nil {
		return nil, err
	}
	if bo.pyErr != nil {
		return nil, bo.pyErr
	}
	if !full {
		took = bo.runTook
	}
	// тексты модулей и формы – и без кандидатов, как у Python: их ошибка – ошибка карты
	x, err := ownTextsOf(r, bo)
	if err != nil {
		return nil, err
	}
	enumValues := repoEnumValues(r)
	var flips []Flip
	switch {
	case o.ModesOnly:
		flips = modeFlips(spec, bo.typ, true)
	case o.Limit > 0:
		var changeable, commands []string
		if x.xml != "" {
			if changeable, err = OnChange(x.xml, bo.attrs); err != nil {
				return nil, err
			}
			if commands, err = FormCommands(x.xml, x.form); err != nil {
				return nil, err
			}
		}
		if flips, err = Candidates(b, enumValues, x.own, o.Limit, changeable, commands); err != nil {
			return nil, err
		}
	}
	have := map[string]bool{}
	for _, f := range flips {
		have[f.Label] = true
	}
	for _, f := range o.Extra {
		if !have[f.Label] {
			flips = append(flips, f)
		}
	}
	specs := make([]canon.Obj, len(flips))
	for i, f := range flips {
		specs[i] = specOf(spec, f)
	}
	outs, err := runAll(r, specs, o.Procs)
	if err != nil {
		return nil, err
	}
	var baseAsPosting *Facts
	out := []any{}
	var nxt []nextJob
	for i, f := range flips {
		fo := outs[i]
		d := noDiff()
		if fo.facts != nil {
			if inputIs(f.Input, "mode", "Действие") { // записать ↔ провести: этап «Запись» и «Проведение» – один
				if baseAsPosting == nil {
					baseAsPosting = AsPosting(bo.facts)
				}
				d = DiffFacts(baseAsPosting, AsPosting(fo.facts))
			} else {
				d = DiffFacts(bo.facts, fo.facts)
			}
		}
		if inputIs(f.Input, "mode", "Загрузка") {
			d = Unformed(d) // обменом форма и проверка заполнения не участвуют – одной строкой
		}
		out = append(out, flipEntry(f.Label, f.Input, nil, specs[i], fo, o.Watch, bo.attrTypes, d))
		changes := list(mustGet(d, "changes"))
		if !o.Second || fo.facts == nil || !anyBehavior(changes) {
			continue
		}
		data := lowerData(specs[i])
		done := map[inputKey]bool{{pstr(f.Input[0]), py.Lower(pstr(f.Input[len(f.Input)-1]))}: true}
		for _, kv := range objOf(get(spec, "fo")) {
			done[inputKey{"fo", py.Lower(kv.K)}] = true
		}
		if pyEq(f.Input[0], "change") {
			done[inputKey{"attr", py.Lower(pstr(f.Input[1]))}] = true // поле ввёл пользователь – его данные не вход
		}
		hot := hotOf(changes)
		for _, ni := range nextInputs(bo.reach, fo.reach, changes, done) {
			warm := false
			for rk := range fo.reach.All() {
				if rk.k == ni.kind && rk.name == ni.name && hot[rk.at] {
					warm = true
					break
				}
			}
			gs, err := flipsOf(ni.kind, ni.name, ni.v, data, bo.attrTypes, enumValues, x.own)
			if err != nil {
				return nil, err
			}
			for j, g := range head(gs, NextValues) {
				nxt = append(nxt, nextJob{order: [4]int{b2i(j > 0), b2i(!warm), i, j}, f: f, fFacts: fo.facts,
					spec: specOf(specs[i], g), g: g})
			}
		}
	}
	nxt = nextOrder(nxt)
	specs2 := make([]canon.Obj, len(nxt))
	for i, x := range nxt {
		specs2[i] = x.spec
	}
	outs2, err := runAll(r, specs2, o.Procs)
	if err != nil {
		return nil, err
	}
	for i, x := range nxt {
		fo := outs2[i]
		d := noDiff()
		if fo.facts != nil {
			d = DiffFacts(x.fFacts, fo.facts)
		}
		out = append(out, flipEntry("при "+x.f.Label+": "+x.g.Label, x.g.Input, x.f.Label, x.spec, fo, o.Watch,
			bo.attrTypes, d))
	}
	baseHit := []any{}
	if len(o.Watch) > 0 {
		baseHit = hitOf(bo.ran, o.Watch)
	}
	return canon.O("base", spec, "base_took", took, "took", round1(time.Since(t0).Seconds()), "flips", out,
		"base_hit", baseHit), nil
}

// nextOrder – второй шаг при пределе NextMax: сначала первое значение входа, затем остальные; среди них – входы,
// прочитанные там, где переворот изменил поведение (warm); затем по порядку переворотов; исполняются и выдаются – по
// порядку переворотов (i, j).
func nextOrder(nxt []nextJob) []nextJob {
	slices.SortStableFunc(nxt, func(a, b nextJob) int { return slices.Compare(a.order[:], b.order[:]) })
	nxt = head(nxt, NextMax)
	slices.SortStableFunc(nxt, func(a, b nextJob) int { return slices.Compare(a.order[2:], b.order[2:]) })
	return nxt
}

func anyBehavior(changes []any) bool {
	for _, c := range changes {
		if !truthy(mustGet(c, "service")) {
			return true
		}
	}
	return false
}

// runAll – исходы сценариев горутинами (par.Map), по порядку входов.
func runAll(r *Runner, specs []canon.Obj, procs int) ([]*flipOut, error) {
	out := make([]*flipOut, len(specs))
	errs := make([]error, len(specs))
	err := par.Map(par.Pool{Procs: procs}, len(specs), func(i int) (*flipOut, int) {
		// сбой Go в прогоне (не исключение Python – его Scenario отдаёт ошибкой) – ошибка карты, а не падение
		// процесса: горутина par – не та, где recover вызывающего
		o, err := func() (o *flipOut, err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("сбой исполнителя в прогоне: %v", p)
				}
			}()
			return r.outcome(specs[i])
		}()
		errs[i] = err
		return o, 0
	}, func(i int, o *flipOut) error {
		if errs[i] != nil {
			return errs[i]
		}
		out[i] = o
		return nil
	})
	return out, err
}

// ownTexts – тексты, по которым карта ищет значения, которые называет код объекта: модули формы, объекта и менеджера
// (own), модули формы (form), Form.xml (xml; "" – нет).
type ownTexts struct{ own, form, xml string }

func ownTextsOf(r *Runner, bo *flipOut) (*ownTexts, error) {
	form := ""
	if bo.form != nil {
		form = pstr(bo.form)
	}
	fm, err := r.Repo.FormModules(bo.typ, bo.name, form)
	if err != nil {
		return nil, err
	}
	var own, formText []string
	for _, m := range fm {
		if m.Text != "" {
			own = append(own, m.Text)
			formText = append(formText, m.Text)
		}
	}
	for _, kind := range []string{"object", "manager"} {
		ms, err := r.Repo.ModuleTexts(kind, bo.typ, bo.name)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if m.Text != "" {
				own = append(own, m.Text)
			}
		}
	}
	xml, _, _, err := r.Repo.FormXML(bo.typ, bo.name, form)
	if err != nil {
		return nil, err
	}
	return &ownTexts{own: strings.Join(own, "\n"), form: strings.Join(formText, "\n"), xml: xml}, nil
}

// ---------- карта текстом ----------

var flipEvents = map[string]bool{"запись": true, "отказ": true, "сообщение": true, "исключение": true, "движение": true,
	"чужая запись": true, "строки": true}

// Vague – vague(c): насколько изменение расплывчато – порядок строк переворота: известное на известное – 0, «нет» с
// одной стороны – 1 за сторону, «неизвестно» (и «?» у свойства) – 2.
func Vague(c any) int {
	kind := pstr(mustGet(c, "kind"))
	side := func(v any) int {
		x := pstr(v)
		if strings.Contains(x, "неизвестн") || strings.HasSuffix(x, "?") && !flipEvents[kind] {
			return 2
		}
		if x == "нет" {
			return 1
		}
		return 0
	}
	return side(mustGet(c, "a")) + side(mustGet(c, "b"))
}

// flipGroup – строка переворота: первое изменение и все одинаковые (grouped).
type flipGroup struct {
	c    any
	same []any
}

// Grouped – grouped(main): одинаковые изменения разных элементов формы – одной строкой, движения одного регистра –
// одной строкой.
func Grouped(main []any) []*flipGroup {
	var out []*flipGroup
	seen := map[string]*flipGroup{}
	for _, c := range main {
		kind := pstr(mustGet(c, "kind"))
		key := list(mustGet(c, "key"))
		var g []any
		switch {
		case kind == "движение":
			sign := "~"
			if pyEq(mustGet(c, "a"), "нет") {
				sign = "+"
			} else if pyEq(mustGet(c, "b"), "нет") {
				sign = "-"
			}
			g = []any{"движение", key[0], sign}
		case kind != "форма" || len(key) != 2:
			out = append(out, &flipGroup{c, []any{c}})
			continue
		default:
			g = []any{key[1], pstr(mustGet(c, "a")), pstr(mustGet(c, "b")), mustGet(c, "at")}
		}
		k := string(canon.Encode(g))
		if x, ok := seen[k]; ok {
			x.same = append(x.same, c)
		} else {
			x = &flipGroup{c, []any{c}}
			seen[k] = x
			out = append(out, x)
		}
	}
	return out
}

// shortVal – _short(x, limit): значение или часть ключа в одну строку, длинное – обрезано (у «...» – с закрывающей
// кавычкой).
func shortVal(x any, limit int) string {
	s := strings.Join(strings.FieldsFunc(pstr(x), py.IsSpace), " ")
	if py.Len(s) <= limit {
		return s
	}
	tail := ""
	if strings.HasPrefix(s, "«") && strings.Contains(s, "»") {
		tail = "»" + s[strings.LastIndex(s, "»")+len("»"):]
	}
	return py.Slice(s, 0, limit) + "..." + tail
}

// flipMoves – _moves(same): движения одного регистра одной строкой.
func flipMoves(same []any) string {
	name := func(c any) string {
		k := list(mustGet(c, "key"))
		if len(k) > 2 && truthy(k[2]) {
			return pstr(k[2])
		}
		return pstr(k[1])
	}
	val := func(v any) string {
		switch x := pstr(v); x {
		case "да?":
			return "?"
		case "да":
			return ""
		default:
			return " = " + x
		}
	}
	c0 := same[0]
	var parts []string
	var what string
	switch {
	case pyEq(mustGet(c0, "a"), "нет"):
		for _, c := range same {
			parts = append(parts, name(c)+val(mustGet(c, "b")))
		}
		what = "нет → " + strings.Join(parts, ", ")
	case pyEq(mustGet(c0, "b"), "нет"):
		for _, c := range same {
			parts = append(parts, name(c)+val(mustGet(c, "a")))
		}
		what = strings.Join(parts, ", ") + " → нет"
	default:
		for _, c := range same {
			parts = append(parts, name(c)+": "+pstr(mustGet(c, "a"))+" → "+pstr(mustGet(c, "b")))
		}
		what = strings.Join(parts, ", ")
	}
	at := ""
	for _, c := range same {
		if a := pstr(mustGet(c, "at")); a != "" {
			at = a
			break
		}
	}
	out := "- движение " + pstr(list(mustGet(c0, "key"))[0]) + ": " + what
	if at != "" {
		out += " (" + at + ")"
	}
	return out
}

// flipRest – _rest(lines): что не вошло в раздел переворота – именами по видам, без значений.
func flipRest(lines []*flipGroup) string {
	by := py.NewDict[string, *py.Dict[string, bool]]()
	for _, g := range lines {
		for _, c := range g.same {
			k := list(mustGet(c, "key"))
			kind := pstr(mustGet(c, "kind"))
			var n string
			switch kind {
			case "форма", "движение":
				n = pstr(k[0])
			case "реквизит":
				n = pstr(k[len(k)-1])
			default:
				var xs []string
				for _, x := range k[1:] {
					if truthy(x) {
						xs = append(xs, pstr(x))
					}
				}
				n = strings.Join(xs, " ")
			}
			names, ok := by.Get(kind)
			if !ok {
				names = py.NewDict[string, bool]()
				by.Set(kind, names)
			}
			if n = py.Slice(strings.ReplaceAll(n, "\n", " "), 0, 60); !names.Has(n) {
				names.Set(n, true)
			}
		}
	}
	var parts []string
	for kind, names := range by.All() {
		parts = append(parts, kind+" "+joinMore(names.Keys(), RestNames))
	}
	return strings.Join(parts, "; ")
}

// flipProcs – _procs(changes, shown): процедуры, которые перестали («−») или начали («+») исполняться, сначала точные.
func flipProcs(changes []any, shown int) string {
	var got []any
	for _, c := range changes {
		if pyEq(mustGet(c, "kind"), "процедура") {
			got = append(got, c)
		}
	}
	vague := func(c any) bool {
		s := pstr(mustGet(c, "a")) + pstr(mustGet(c, "b"))
		return strings.Contains(s, "?") || strings.Contains(s, "может")
	}
	slices.SortStableFunc(got, func(a, b any) int { return b2i(vague(a)) - b2i(vague(b)) })
	var names []string
	for _, c := range got {
		pre := ""
		if pyEq(mustGet(c, "b"), "нет") {
			pre = "−"
		} else if pyEq(mustGet(c, "a"), "нет") {
			pre = "+"
		}
		k := list(mustGet(c, "key"))
		names = append(names, pre+pstr(k[len(k)-1]))
	}
	return joinMore(uniq(names), shown)
}

// flipPath – _path(changes): переворот без изменений поведения – что он меняет в пути кода, иначе число служебных.
func flipPath(changes []any) string {
	if p := flipProcs(changes, PathShown); p != "" {
		return " (путь кода: " + p + ")"
	}
	if len(changes) > 0 {
		return " (служебное " + strconv.Itoa(len(changes)) + ")"
	}
	return ""
}

// FlipsMarkdown – markdown(m, per_flip): карта влияния текстом – перевороты, что меняют поведение, по числу изменений,
// в перевороте – сначала определённые, одинаковое – одной строкой; служебное – числом; затем перевороты без изменений
// поведения одной строкой и неисполненные.
func FlipsMarkdown(m canon.Obj, perFlip int) string {
	spec := mustGet(m, "base")
	acts := []string{"открыть"}
	if ch := get(spec, "change"); truthy(ch) {
		var xs []string
		for _, x := range list(ch) {
			kv := list(x)
			xs = append(xs, pstr(kv[0])+" = "+pstr(kv[1]))
		}
		acts = append(acts, "изменить "+strings.Join(xs, ", "))
	}
	if pr := get(spec, "press"); truthy(pr) {
		var xs []string
		for _, x := range list(pr) {
			xs = append(xs, pstr(x))
		}
		acts = append(acts, "нажать "+strings.Join(xs, ", "))
	}
	if truthy(get(spec, "post")) {
		acts = append(acts, "провести")
	} else if truthy(get(spec, "write")) {
		acts = append(acts, "записать")
	}
	var ds []string
	for _, kv := range objOf(get(spec, "data")) {
		ds = append(ds, kv.K+" = "+pstr(kv.V))
	}
	data := strings.Join(ds, "; ")
	if data == "" {
		data = "нет"
	}
	state := "новый"
	if truthy(get(spec, "existing")) {
		state = "записанный"
	}
	flips := list(mustGet(m, "flips"))
	out := []string{"# Что на что влияет: " + pstr(mustGet(spec, "base")) + " – " + state + ", " +
		strings.Join(acts, ", "),
		"Данные базового прогона: " + data + ". Переворотов " + strconv.Itoa(len(flips)) + ", всего " +
			pstr(mustGet(m, "took")) + " с. Строка: что – было → стало (адрес кода, где это делает код). «?» – при " +
			"некоторых данных, «нет» – факта нет, «неизвестно» – решают данные базы. «при X: Y» – переворот Y поверх " +
			"X, разница с прогоном X."}
	type row struct {
		n    int
		f    any
		main []any
	}
	rows := make([]row, 0, len(flips))
	for _, f := range flips {
		var main []any
		for _, c := range list(mustGet(f, "changes")) {
			if !truthy(mustGet(c, "service")) {
				main = append(main, c)
			}
		}
		slices.SortStableFunc(main, func(a, b any) int { return Vague(a) - Vague(b) })
		rows = append(rows, row{len(main), f, main})
	}
	var changed []row
	for _, r := range rows {
		if r.n > 0 {
			changed = append(changed, r)
		}
	}
	slices.SortStableFunc(changed, func(a, b row) int { return b.n - a.n })
	for _, r := range changed {
		f := r.f
		svc := newCounter[string]()
		var service []any
		for _, c := range list(mustGet(f, "changes")) {
			if truthy(mustGet(c, "service")) {
				svc.add(pstr(mustGet(c, "kind")), 1)
				service = append(service, c)
			}
		}
		out = append(out, "", "## "+pstr(mustGet(f, "label"))+" – изменений поведения "+strconv.Itoa(r.n))
		lines := Grouped(r.main)
		for _, g := range head(lines, perFlip) {
			c := g.c
			if pyEq(mustGet(c, "kind"), "движение") && len(g.same) > 1 {
				out = append(out, flipMoves(g.same))
				continue
			}
			key := list(mustGet(c, "key"))
			if len(g.same) > 1 {
				var firsts []string
				for _, x := range g.same {
					k0, ok := list(mustGet(x, "key"))[0].(string)
					if !ok {
						panic(&py.Exc{Type: "TypeError", Msg: "sequence item 0: expected str instance"})
					}
					firsts = append(firsts, k0)
				}
				key = append([]any{strings.Join(firsts, ", ")}, key[1:]...)
			}
			var ks []string
			for _, x := range key {
				ks = append(ks, shortVal(x, KeyMax))
			}
			var at []string
			if a := pstr(mustGet(c, "at")); a != "" {
				at = append(at, a)
			}
			if src := get(c, "src"); truthy(src) {
				at = append(at, "`"+shortVal(src, KeyMax)+"`")
			}
			line := "- " + pstr(mustGet(c, "kind")) + " " + strings.Join(ks, " · ") + ": " +
				shortVal(mustGet(c, "a"), ValueMax) + " → " + shortVal(mustGet(c, "b"), ValueMax)
			if len(at) > 0 {
				line += " (" + strings.Join(at, " ") + ")"
			}
			out = append(out, line)
		}
		if len(lines) > perFlip {
			n := 0
			for _, g := range lines[perFlip:] {
				n += len(g.same)
			}
			out = append(out, "- ещё "+strconv.Itoa(n)+": "+flipRest(lines[perFlip:]))
		}
		if c := list(get(f, "cascade")); len(c) > 0 {
			out = append(out, "- следствие отмены записи: ушло фактов "+strconv.Itoa(len(c)))
		}
		if u := list(get(f, "unformed")); len(u) > 0 {
			out = append(out, "- без формы и проверки заполнения: ушло фактов "+strconv.Itoa(len(u)))
		}
		p := flipProcs(service, PathShown)
		var parts []string
		for _, k := range svc.keys {
			if k != "процедура" {
				parts = append(parts, k+" "+strconv.Itoa(svc.get(k)))
			}
		}
		if p != "" {
			parts = append(parts, "путь кода: "+p)
		}
		if len(parts) > 0 {
			out = append(out, "- служебное: "+strings.Join(parts, ", "))
		}
	}
	var quiet, errs []string
	for _, r := range rows {
		if r.n == 0 && !truthy(mustGet(r.f, "error")) {
			quiet = append(quiet, pstr(mustGet(r.f, "label"))+flipPath(list(mustGet(r.f, "changes"))))
		}
	}
	if len(quiet) > 0 {
		out = append(out, "", "## Поведение не меняют", strings.Join(quiet, "; "))
	}
	for _, f := range flips {
		if e := mustGet(f, "error"); truthy(e) {
			errs = append(errs, "- "+pstr(mustGet(f, "label"))+": "+pstr(e))
		}
	}
	if len(errs) > 0 {
		out = append(out, "", "## Не исполнено")
		out = append(out, errs...)
	}
	return strings.Join(out, "\n") + "\n"
}
