// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/explain.py
//
// Краткий режим диаграммы проведения 1Yes.Flow: суть шагов этапами для аналитика. Этапы – фазы платформы (шаги подряд
// одной фазы); тексты этапов пишет модель по логике шагов из слоя логики. Здесь – вход модели и проверка её ответа,
// без сети: логика шага деревом, поля со значениями документа, сообщения, регистры; короткие id (f1, e1) – ссылки
// модели, проверка переводит их в id схемы и выбрасывает чужое. Вызов модели и кеш – сервис.

package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// PromptVersion – PROMPT_VERSION: правка промпта, входа или схемы ответа – новая версия (старые ответы кеша не берутся).
const PromptVersion = 7

// Phases – PHASES: фаза платформы → словами.
var Phases = map[string]string{"prepare": "в форме до записи", "check": "проверка заполнения", "write": "запись",
	"post": "проведение", "after": "после записи"}

// StageTitles – TITLES: название этапа по умолчанию.
var StageTitles = map[string]string{"prepare": "Подготовка в форме", "check": "Проверка заполнения",
	"write": "Запись документа", "post": "Движения по регистрам", "after": "После записи"}

var (
	explainWrite = []string{"BeforeWriteAtServer", "BeforeWrite", "OnWrite"}
	explainAfter = []string{"OnWriteAtServer", "AfterWriteAtServer", "AfterWrite"}
	explainKind  = map[string]string{"attribute": "реквизит", "tabular": "табличная часть", "column": "колонка",
		"option": "функциональная опция"}
	explainEnd = map[string]string{"проведён": "документ проведён", "не проведён": "документ не проведён",
		"записан": "документ записан", "не записан": "документ не записан",
		"при некоторых данных": "документ проведётся, если ни на одном этапе ниже 1С не отменит проведение"}
)

const (
	explainMsgs   = 8 // сообщений шага во входе – не больше (у проверки заполнения их бывает за полсотни)
	explainPoints = 3
)

var ExplainSystem = "" +
	"Ты пишешь для аналитика 1С краткое описание того, что происходит, когда пользователь проводит документ: суть по этапам. Тебе дают поля документа со значениями, с которыми его проводят, и этапы проведения. У этапа – шаги и их логика деревом: развилка (какое значение у документа и выполняется ли условие при нём), под ней – что 1С делает при этом значении; «Если \u2026» – что 1С делает при других значениях; в конце шага – какие поля он проверяет и заполняет, его сообщения.\n" +
	"\n" +
	"Для каждого этапа (id и порядок – как во входе):\n" +
	"- title – по смыслу того, что этот этап делает с этим документом: предмет и действие, 2–4 слова, без слова «этап» и без общих названий вроде «Запись документа»;\n" +
	"- essence – суть одной-двумя короткими фразами: что 1С делает с таким документом;\n" +
	"- points – до 3 главных пунктов, каждый – одна фраза до 20 слов: что важно знать аналитику – что заполняется и чем, что не проверяется и почему, от чего зависит;\n" +
	"- stops – до 3 условий, при которых документ не проведётся (отказы и обязательные поля этапа), каждое – одна фраза; нет таких – пусто;\n" +
	"- quiet – true, если аналитику здесь сказать нечего: тогда essence – коротко, points и stops – пусто.\n" +
	"В конце overall – суть проведения этого документа одним абзацем, 2–3 короткие фразы.\n" +
	"У каждого пункта refs – id полей (f\u2026), о которых пункт, и src – id элементов логики (e\u2026) этого этапа, из которых он следует.\n" +
	"\n" +
	"Правила:\n" +
	"- Только то, что есть во входе. Не связывай то, что во входе не связано: соседние строки – не причина и следствие; поле в «Проверяет заполнение» проверяется всегда, а не при развилке над ним. «Поэтому», «так как», «из-за» – только когда следствие стоит во входе под этой развилкой.\n" +
	"- Не пиши «сейчас», «текущий», «в этом документе» – аналитик не поймёт, что это. Называй значение, при котором 1С так делает: «при «Операция» – «Закупка у поставщика» 1С не проверяет «Договор»», «если «Дата поступления» пустая, 1С рассчитает её по календарю». Что выполняется при значениях документа, а что нет, – как сказано во входе; другие значения – тоже через «если \u2026». Пометка «1С доходит сюда не всегда» – 1С может сюда и не дойти: про такое – только через его условие, саму пометку не пересказывай («если 1С дойдёт до \u2026» – нельзя).\n" +
	"- У условия с «\u2026» есть строка «целиком в 1С» – прочти её и скажи словами, что должно быть в документе («если «Дата отгрузки» раньше даты документа»): поля – названиями из списка, остальное – по смыслу («если не все строки отменены»); имён и функций из 1С не пиши. Не можешь сказать, от чего зависит, – скажи естественно: «может \u2026», «бывает, что \u2026». Не пиши расплывчато: «при некоторых данных (значениях)», «некоторые проверки», «в некоторых случаях», «при определённых (соответствующих) условиях», «отдельные проверки», «зависит от данных».\n" +
	"- Развилка, под которой ничего нет, сама по себе не пункт.\n" +
	"- Поля называй как во входе, в «».\n" +
	"- Не пиши слов «ветка», «ветвь», «развилка», «логика», «ход», «условие выполняется», «шаг», «код», «процедура», «модуль», «исполнение», «вход», «id» – пиши о документе и полях.\n" +
	"- Без общих пояснений и легенд – только про этот документ.\n" +
	"- Пиши по-русски, просто и коротко, как объяснял бы коллеге: без «осуществляется», «производится», «формируются», «в указанных случаях»."

func explainPoint() any {
	return newD("type", "object", "additionalProperties", false, "required", []any{"text", "refs", "src"},
		"properties", newD("text", newD("type", "string"), "refs", newD("type", "array", "items", newD("type", "string")),
			"src", newD("type", "array", "items", newD("type", "string"))))
}

// ExplainSchema – SCHEMA: схема ответа модели.
func ExplainSchema() D {
	return newD("type", "object", "additionalProperties", false, "required", []any{"overall", "stages"},
		"properties", newD("overall", newD("type", "string"), "stages", newD("type", "array", "items", newD(
			"type", "object", "additionalProperties", false,
			"required", []any{"id", "title", "essence", "points", "stops", "quiet"},
			"properties", newD("id", newD("type", "string"), "title", newD("type", "string"),
				"essence", newD("type", "string"), "points", newD("type", "array", "items", explainPoint()),
				"stops", newD("type", "array", "items", explainPoint()), "quiet", newD("type", "boolean"))))))
}

// PhaseOf – phase_of: фаза платформы по событию шага: prepare | check | write | post | after (иное – имя события).
func PhaseOf(step any) string {
	id := pyStr(must(step, "id"))
	ev := id
	if i := strings.LastIndex(id, "#event."); i >= 0 {
		ev = id[i+len("#event."):]
	}
	switch {
	case ev == "BeforeWrite" && isStr(jget(step, "of"), "форма"):
		return "prepare"
	case strings.HasPrefix(ev, "FillCheckProcessing"):
		return "check"
	case slices.Contains(explainWrite, ev):
		return "write"
	case ev == "Posting":
		return "post"
	case slices.Contains(explainAfter, ev):
		return "after"
	}
	return ev
}

type stage struct {
	id, phase string
	steps     []any
}

// StagesOf – stages_of: шаги подряд одной фазы → этапы; повтор фазы – id с номером.
func stagesOf(steps []any) []*stage {
	var out []*stage
	for _, s := range steps {
		ph := PhaseOf(s)
		if len(out) > 0 && out[len(out)-1].phase == ph {
			out[len(out)-1].steps = append(out[len(out)-1].steps, s)
			continue
		}
		id := ph
		if slices.ContainsFunc(out, func(x *stage) bool { return x.phase == ph }) {
			id = ph + "." + itoa(len(out))
		}
		out = append(out, &stage{id, ph, []any{s}})
	}
	return out
}

// tnode – узел дерева логики шага (stepTree страницы).
type tnode struct {
	id, k            string
	eff, fork, phase any
	faint, maybe     bool
	ch               []*tnode
	text, group      string
	nodes            []string
}

type tItem struct {
	at   int
	noAt bool
	i    int
	n    *tnode
}

func atItem(v any, i int, n *tnode) tItem {
	switch x := v.(type) {
	case nil:
		return tItem{0, true, i, n}
	case int64:
		return tItem{int(x), false, i, n}
	case int:
		return tItem{x, false, i, n}
	case bool:
		if x {
			return tItem{1, false, i, n}
		}
	}
	return tItem{0, false, i, n}
}

func ordered(items []tItem) []*tnode {
	slices.SortStableFunc(items, func(a, b tItem) int {
		switch {
		case a.noAt != b.noAt:
			if a.noAt {
				return 1
			}
			return -1
		case a.at != b.at:
			return a.at - b.at
		}
		return a.i - b.i
	})
	out := make([]*tnode, len(items))
	for i, x := range items {
		out[i] = x.n
	}
	return out
}

// treeOf – tree_of: логика шага деревом; faint – в ветке, которая у документа не выполняется; checks / fills – поля
// групп шага «Проверяет» и «Заполняет».
func treeOf(step any, checks, fills []string) []*tnode {
	forks := jlist(orList(jget(step, "forks")))
	phases := jlist(orList(jget(step, "defer")))
	ids := map[string]bool{}
	for _, f := range forks {
		ids[jtextOf(must(f, "id"))] = true
	}
	seen := map[string]bool{}
	under := func(p any) bool { return truthy(p) && ids[jtextOf(jget(p, "fork"))] }
	eff := func(nid string, e any, faint bool) *tnode { return &tnode{id: nid, k: "eff", eff: e, faint: faint} }
	var forkNode func(f any, faint bool) *tnode
	var phaseNode func(ph any, faint bool) *tnode
	branchKids := func(f any, b string, faint bool) []*tnode {
		var items []tItem
		fid := must(f, "id")
		for _, q := range forks {
			p := orDict(jget(q, "parent"))
			if pyEq(jget(p, "fork"), fid) && isStr(jget(p, "branch"), b) && !seen[pyStr(must(q, "id"))] {
				items = append(items, atItem(jget(q, "at"), len(items), forkNode(q, faint)))
			}
		}
		for _, ph := range phases {
			p := orDict(jget(ph, "parent"))
			if pyEq(jget(p, "fork"), fid) && isStr(jget(p, "branch"), b) {
				items = append(items, atItem(jget(ph, "at"), len(items), phaseNode(ph, faint)))
			}
		}
		for k, e := range jlist(orList(jget(orDict(jget(f, b)), "effects"))) {
			if !truthy(jget(e, "in")) {
				items = append(items, atItem(jget(e, "at"), len(items), eff(pyStr(fid)+"#"+b+"."+itoa(k), e, faint)))
			}
		}
		return ordered(items)
	}
	forkNode = func(f any, faint bool) *tnode {
		fid := pyStr(must(f, "id"))
		seen[fid] = true
		n := &tnode{id: fid, k: "fork", fork: f, faint: faint}
		taken := map[string]string{"да": "yes", "нет": "no"}[strOr(jget(f, "result"))]
		if r, ok := jget(f, "result").(string); !ok || (r != "да" && r != "нет") {
			taken = ""
		}
		if taken != "" {
			n.ch = branchKids(f, taken, faint)
			other := "yes"
			if taken == "yes" {
				other = "no"
			}
			if oc := branchKids(f, other, true); len(oc) > 0 {
				t := "выполняется"
				if taken == "yes" {
					t = "не выполняется"
				}
				if o := jget(f, "other"); truthy(o) {
					t = pyStr(o)
				}
				n.ch = append(n.ch, &tnode{id: fid + "#case." + other, k: "case", fork: f, faint: true, ch: oc,
					text: "Если " + t})
			}
		} else {
			for _, b := range []string{"yes", "no"} {
				if c := branchKids(f, b, faint); len(c) > 0 {
					t := "Если не выполняется"
					if b == "yes" {
						t = "Если выполняется"
					}
					n.ch = append(n.ch, &tnode{id: fid + "#case." + b, k: "case", fork: f, faint: faint, ch: c,
						maybe: true, text: t})
				}
			}
		}
		return n
	}
	phaseNode = func(ph any, faint bool) *tnode {
		var items []tItem
		for _, fid := range jlist(orList(jget(ph, "forks"))) {
			var q any
			for _, x := range forks {
				if pyEq(must(x, "id"), fid) {
					q = x
					break
				}
			}
			if truthy(q) && !under(jget(q, "parent")) && !seen[pyStr(must(q, "id"))] {
				items = append(items, atItem(jget(q, "at"), len(items), forkNode(q, faint)))
			}
		}
		for k, e := range jlist(orList(jget(ph, "effects"))) {
			if !truthy(jget(e, "in")) {
				items = append(items, atItem(jget(e, "at"), len(items), eff(pyStr(must(ph, "id"))+"#e."+itoa(k), e, faint)))
			}
		}
		return &tnode{id: pyStr(must(ph, "id")), k: "phase", phase: ph, faint: faint, ch: ordered(items)}
	}
	var top []*tnode
	inPhase := map[string]bool{}
	for _, ph := range phases {
		for _, fid := range jlist(orList(jget(ph, "forks"))) {
			inPhase[jtextOf(fid)] = true
		}
	}
	for _, f := range forks {
		if !under(jget(f, "parent")) && !inPhase[jtextOf(must(f, "id"))] && !seen[pyStr(must(f, "id"))] {
			top = append(top, forkNode(f, false))
		}
	}
	for _, ph := range phases {
		if !under(jget(ph, "parent")) {
			top = append(top, phaseNode(ph, false))
		}
	}
	for _, f := range forks {
		if !seen[pyStr(must(f, "id"))] {
			top = append(top, forkNode(f, false))
		}
	}
	covered := map[string]bool{}
	for _, n := range walkTree(top) {
		if n.k == "eff" && truthy(jget(n.eff, "node")) && (isStr(must(n.eff, "kind"), "fill") || isStr(must(n.eff, "kind"), "rows")) {
			covered[jtextOf(must(n.eff, "node"))] = true
		}
	}
	var rest []string
	for _, x := range fills {
		if !covered[jtextOf(x)] {
			rest = append(rest, x)
		}
	}
	sid := pyStr(must(step, "id"))
	if len(rest) > 0 {
		top = append(top, &tnode{id: sid + "#g.fills", k: "group", group: "fills", nodes: rest})
	}
	if len(checks) > 0 {
		top = append(top, &tnode{id: sid + "#g.checks", k: "group", group: "checks", nodes: slices.Clone(checks)})
	}
	return top
}

// walkTree – walk: узлы дерева по порядку (сначала узел, затем его ветви).
func walkTree(nodes []*tnode) []*tnode {
	var out []*tnode
	for _, n := range nodes {
		out = append(out, n)
		out = append(out, walkTree(n.ch)...)
	}
	return out
}

func ifText(c string) string {
	if strings.HasPrefix(c, "при ") {
		return c
	}
	return "если " + c
}

var (
	reExComment = pyre.MustCompile(`//.*$`, 0)
	reExIfThen  = pyre.MustCompile(`^\s*(ИначеЕсли|Если|ElsIf|If)\s+|\s+(Тогда|Then)\s*$`, pyre.I)
	reExObj     = pyre.MustCompile(`\b(?:Форма\.)?(?:Объект|ЭтотОбъект|ThisObject)\.`, 0)
	reExSpaces  = pyre.MustCompile(`\s+`, 0)
	reExSpaces2 = pyre.MustCompile(`\s{2,}`, 0)
	reIdsInText = pyre.MustCompile(`\s*\[(?:\s*[ef]\d+\s*,?)+\]|\b[ef]\d+\b`, 0)
	reExMech    = pyre.MustCompile(`\b(?:во входе|входе|входа|вход|описанн\w*|логик\w*|ветк\w*|ветв\w*|развилк\w*|процедур\w*|`+
		`модул\w*|код\w*|шаг\w*)\b`, pyre.I)
	reExSentence = pyre.MustCompile(`(?<=[.;!?])\s+`, 0)
	reExQuoted   = pyre.MustCompile(`«[^»]*»`, 0)
	reExSemi     = pyre.MustCompile(`;$`, 0)
)

// codeLine – _code: строки условия модуля → одной строкой без «Если ... Тогда», комментариев и «Объект.».
func codeLine(ls []any) string {
	var parts []string
	for _, x := range ls {
		parts = append(parts, py.Strip(reExComment.Sub("", pyStr(x), 0)))
	}
	t := strings.Join(parts, " ")
	t = reExIfThen.Sub("", t, 0)
	t = reExObj.Sub("", t, 0)
	return py.Strip(reExSpaces.Sub(" ", t, 0))
}

// shortIds – _Ids: короткие id входа: поля – f1, f2..., элементы логики – e1, e2... (по первому упоминанию) и обратно.
type shortIds struct {
	f, e, backF, backE, stageOf *py.Dict[string, string]
}

func newShortIds() *shortIds {
	return &shortIds{py.NewDict[string, string](), py.NewDict[string, string](), py.NewDict[string, string](),
		py.NewDict[string, string](), py.NewDict[string, string]()}
}

func (s *shortIds) field(nid any) string {
	k := pyStr(nid)
	if v, ok := s.f.Get(k); ok {
		return v
	}
	v := "f" + itoa(s.f.Len()+1)
	s.f.Set(k, v)
	s.backF.Set(v, k)
	return v
}

func (s *shortIds) elem(nid, stage string) string {
	if v, ok := s.e.Get(nid); ok {
		return v
	}
	v := "e" + itoa(s.e.Len()+1)
	s.e.Set(nid, v)
	s.backE.Set(v, nid)
	s.stageOf.Set(v, stage)
	return v
}

// labels – {checks, fills}: поле → подпись связи группы шага.
type labels struct{ checks, fills *py.Dict[string, any] }

// treeLines – _lines: дерево логики строками для модели.
func treeLines(nodes []*tnode, ids *shortIds, stage string, lab labels, depth int) []string {
	var out []string
	for _, n := range nodes {
		var t string
		switch n.k {
		case "phase":
			ph := n.phase
			t = pyStr(must(ph, "title"))
			if truthy(jget(ph, "text")) && !isStr(jget(ph, "kind"), "after") {
				t += " · " + pyStr(must(ph, "text"))
			}
			if truthy(jget(ph, "if")) {
				t += " (" + ifText(pyStr(must(ph, "if"))) + ")"
			}
		case "fork":
			f := n.fork
			if truthy(jget(f, "fact")) {
				t = "Развилка: у документа " + pyStr(must(f, "fact"))
			} else {
				w := jget(f, "full")
				if !truthy(w) {
					w = must(f, "text")
				}
				res := " – выполнится ли, не известно"
				switch {
				case isStr(jget(f, "result"), "да"):
					res = " – у документа выполняется"
				case isStr(jget(f, "result"), "нет"):
					res = " – у документа не выполняется"
				}
				t = "Развилка: " + pyStr(w) + res
			}
			if truthy(jget(f, "maybe")) {
				t += " (1С доходит сюда не всегда)"
			}
			var reads []string
			for _, x := range jlist(orList(jget(f, "reads"))) {
				reads = append(reads, ids.field(x))
			}
			if len(reads) > 0 {
				t += " [читает " + strings.Join(reads, ", ") + "]"
			}
			if !truthy(jget(f, "full")) && truthy(jget(f, "cond")) {
				t += "; целиком в 1С: " + codeLine(jlist(must(f, "cond")))
			}
		case "eff":
			e := n.eff
			t = pyStr(must(e, "text"))
			if truthy(jget(e, "if")) {
				t += " (" + ifText(pyStr(must(e, "if"))) + ")"
			}
			// одно поле – по-разному: чем каждое со своим условием
			if truthy(jget(e, "ways")) {
				var ws []string
				for _, w := range jlist(must(e, "ways")) {
					var pre string
					switch {
					case truthy(jget(w, "else")):
						pre = "иначе – "
					case truthy(jget(w, "if")):
						pre = ifText(pyStr(must(w, "if"))) + " – "
					}
					how := "чем – в коде"
					if h := jget(w, "how"); truthy(h) {
						how = pyStr(h)
					}
					ws = append(ws, pre+how)
				}
				t += ": " + strings.Join(ws, "; ")
			}
			var refs []string
			if truthy(jget(e, "node")) {
				refs = append(refs, "меняет "+ids.field(must(e, "node")))
			}
			if truthy(jget(e, "from")) {
				var fs []string
				for _, x := range jlist(must(e, "from")) {
					fs = append(fs, ids.field(x))
				}
				refs = append(refs, "из "+strings.Join(fs, ", "))
			}
			if len(refs) > 0 {
				t += " [" + strings.Join(refs, "; ") + "]"
			}
		case "case":
			t = n.text
			if n.faint {
				t += " – у документа не так"
			}
			t += ":"
		case "group":
			if n.group == "checks" {
				var bad, rest []string
				for _, x := range n.nodes {
					if v, _ := lab.checks.Get(x); strings.Contains(strOr(v), "не проведёт") {
						bad = append(bad, ids.field(x))
					}
				}
				for _, x := range n.nodes {
					if v, _ := lab.checks.Get(x); !strings.Contains(strOr(v), "не проведёт") {
						rest = append(rest, ids.field(x))
					}
				}
				t = "Проверяет заполнение (всегда, после логики выше): "
				if len(bad) > 0 {
					t += "без них не проведёт (их пришлось заполнить, чтобы провести) – " + strings.Join(bad, ", ")
				}
				if len(rest) > 0 {
					t += "; ещё проверяет – " + strings.Join(rest, ", ")
				}
			} else {
				var fs []string
				for _, x := range n.nodes {
					s := ids.field(x)
					if v, _ := lab.fills.Get(x); truthy(v) {
						s += " – " + pyStr(v)
					}
					fs = append(fs, s)
				}
				t = "Заполняет (всегда): " + strings.Join(fs, ", ")
			}
		}
		out = append(out, strings.Repeat("  ", depth)+"- ["+ids.elem(n.id, stage)+"] "+t)
		out = append(out, treeLines(n.ch, ids, stage, lab, depth+1)...)
	}
	return out
}

// ModelInput – model_input: вход модели (system, user, ctx); ctx – этапы и короткие id для проверки ответа (Check).
func ModelInput(layer, schema any) (string, string, D) {
	d := must(layer, "diagram")
	edges := jlist(orList(jget(layer, "edges")))
	names := py.NewDict[string, any]()
	for _, n := range append(slices.Clone(jlist(orList(jget(schema, "nodes")))), jlist(orList(jget(layer, "nodes")))...) {
		names.Set(pyStr(must(n, "id")), n)
	}
	nodeOf := func(id any) any {
		if s, ok := id.(string); ok {
			if n, ok := names.Get(s); ok {
				return n
			}
		}
		return nil
	}
	var root any
	if n := nodeOf(jget(schema, "root")); n != nil {
		root = jget(n, "title")
	}
	if !truthy(root) {
		root = jgetOr(schema, "root", "")
	}
	ids := newShortIds()
	group := func(sid any, k string) *py.Dict[string, any] {
		out := py.NewDict[string, any]()
		for _, e := range edges {
			if isStr(must(e, "from"), pyStr(sid)+"#"+k) && isStr(must(e, "kind"), k) {
				out.Set(pyStr(must(e, "to")), jget(e, "label"))
			}
		}
		return out
	}
	steps := jlist(must(d, "steps"))
	values := py.NewDict[string, any]()
	for _, s := range steps {
		for x, v := range group(must(s, "id"), "if").All() {
			if truthy(v) && !values.Has(x) {
				values.Set(x, v)
			}
		}
	}
	stages := stagesOf(steps)
	var blocks []string
	for _, sg := range stages {
		ph, ok := Phases[sg.phase]
		if !ok {
			ph = sg.phase
		}
		rows := []string{"Этап " + sg.id + " – " + ph}
		for _, s := range sg.steps {
			sid := must(s, "id")
			checks, fills := group(sid, "checks"), group(sid, "fills")
			of := "документа"
			if isStr(jget(s, "of"), "форма") {
				of = "формы"
			}
			head := "Шаг «" + pyStr(must(s, "title")) + "» – событие " + of
			if truthy(jget(s, "mark")) {
				head += "; " + pyStr(must(s, "mark"))
			}
			if isStr(jget(s, "state"), "maybe") {
				head += "; срабатывает не всегда"
			}
			tree := treeOf(s, checks.Keys(), fills.Keys())
			if len(tree) > 0 {
				rows = append(rows, head+":")
			} else {
				rows = append(rows, head+"; развилок нет")
			}
			rows = append(rows, treeLines(tree, ids, sg.id, labels{checks, fills}, 1)...)
			// от чего ещё зависит шаг – поля, которые читают его условия, а дерево их не называет
			told := map[string]bool{}
			for _, n := range walkTree(tree) {
				if n.k == "fork" {
					for _, x := range jlist(orList(jget(n.fork, "reads"))) {
						told[jtextOf(x)] = true
					}
				}
			}
			var more []string
			for x, v := range group(sid, "if").All() {
				if told[jtextOf(x)] {
					continue
				}
				m := ids.field(x)
				if truthy(v) {
					m += " – " + pyStr(v)
				}
				more = append(more, m)
			}
			if len(more) > 0 {
				rows = append(rows, "  Зависит от: "+strings.Join(more, ", "))
			}
			var msgs []any
			for _, e := range edges {
				if isStr(must(e, "from"), pyStr(sid)+"#says") && isStr(must(e, "kind"), "in") {
					msgs = append(msgs, must(e, "to"))
				}
			}
			if len(msgs) > 0 {
				var said []string
				for _, m := range msgs[:min(explainMsgs, len(msgs))] {
					n := nodeOf(m)
					if !truthy(n) {
						n = canon0
					}
					how := "сообщение"
					for _, b := range jlist(orList(jget(n, "badges"))) {
						if isStr(b, "вопрос") || isStr(b, "ошибка") {
							how = b.(string)
							break
						}
					}
					when := "появляется"
					if isStr(jget(orDict(jget(layer, "states")), pyStr(m)), "maybe") {
						when = "может появиться"
					}
					title := strings.Join(strings.FieldsFunc(pyStr(jgetOr(n, "title", "")), py.IsSpace), " ")
					said = append(said, "«"+title+"» ("+how+", "+when+")")
				}
				tail := ""
				if len(msgs) > explainMsgs {
					tail = " и ещё " + itoa(len(msgs)-explainMsgs)
				}
				rows = append(rows, "  Сообщения шага: "+strings.Join(said, "; ")+tail)
			}
		}
		if sg.phase == "post" && truthy(jget(d, "registers")) {
			var rs []string
			for _, r := range jlist(must(d, "registers")) {
				n := nodeOf(r)
				if n == nil {
					n = canon0
				}
				rs = append(rs, "«"+pyStr(jgetOr(n, "title", r))+"»")
			}
			rows = append(rows, "Регистры движений: "+strings.Join(rs, ", "))
		}
		blocks = append(blocks, strings.Join(rows, "\n"))
	}
	var fields []string
	for nid, short := range ids.f.All() {
		n, _ := names.Get(nid)
		if !truthy(n) {
			n = canon0
		}
		kind := ""
		if k, ok := jget(n, "kind").(string); ok {
			kind = explainKind[k]
		}
		title := jget(n, "title")
		if !truthy(title) {
			title = lastPart(nid, ".")
		}
		s := short + " – «" + pyStr(title) + "»"
		if kind != "" {
			s += ", " + kind
		}
		if v, _ := values.Get(nid); truthy(v) {
			s += " – у документа: " + pyStr(v)
		}
		fields = append(fields, s)
	}
	first := orDict(jget(layer, "first"))
	var filled []string
	for _, x := range jlist(orList(jget(first, "not_filled"))) {
		filled = append(filled, "«"+pyStr(x)+"»")
	}
	for _, x := range jlist(orList(jget(first, "no_rows"))) {
		filled = append(filled, "строку «"+pyStr(x)+"»")
	}
	end := pyStr(must(d, "end"))
	if v, ok := explainEnd[end]; ok {
		end = v
	}
	user := []string{"Документ: «" + pyStr(root) + "». Сценарий: новый документ, пользователь нажимает «" +
		pyStr(must(d, "start")) + "»."}
	if len(filled) > 0 {
		user = append(user, "Чтобы провести, пришлось заполнить: "+strings.Join(filled, ", ")+".")
	}
	user = append(user, "Итог сценария: "+end+".", "", "Поля документа (id – название – значение у документа):")
	user = append(user, fields...)
	user = append(user, "", "Этапы:", "", strings.Join(blocks, "\n\n"))
	var sts []any
	for _, sg := range stages {
		var ss []any
		for _, s := range sg.steps {
			ss = append(ss, must(s, "id"))
		}
		sts = append(sts, newD("id", sg.id, "phase", sg.phase, "steps", ss))
	}
	if sts == nil {
		sts = []any{}
	}
	toD := func(x *py.Dict[string, string]) D {
		out := newD()
		for k, v := range x.All() {
			out.Set(k, v)
		}
		return out
	}
	ctx := newD("stages", sts, "fields", toD(ids.backF), "elems", toD(ids.backE), "stage_of", toD(ids.stageOf))
	return ExplainSystem, strings.Join(user, "\n"), ctx
}

// cleanText – _clean: текст модели без коротких id и фраз со служебным (названия полей в «» не в счёт).
func cleanText(text any) string {
	s := ""
	if truthy(text) {
		s = pyStr(text)
	}
	t := py.Strip(reExSpaces2.Sub(" ", reIdsInText.Sub("", s, 0), 0))
	var parts []string
	for _, x := range reExSentence.Split(t, 0) {
		if reExMech.Search(reExQuoted.Sub("", x, 0)) == nil {
			parts = append(parts, x)
		}
	}
	t = reExSemi.Sub(".", py.Strip(strings.Join(parts, " ")), 0)
	return upperFirst(t)
}

// Check – check: ответ модели → ответ страницы: этапы – наши, тексты – модели; refs – только поля входа, src – только
// элементы своего этапа (в id схемы), пунктов – не больше трёх; этапа нет в ответе – пустой.
func Check(answer any, ctx any) D {
	got := py.NewDict[string, any]()
	for _, s := range jlist(orList(jget(orDict(answer), "stages"))) {
		if isDict(s) {
			got.Set(pyStr(jget(s, "id")), s)
		}
	}
	fieldsBack, elems, stageOf := must(ctx, "fields"), must(ctx, "elems"), must(ctx, "stage_of")
	in := func(r any, d any) (string, bool) {
		k, ok := r.(string)
		if !ok {
			dictKey(r)
			return "", false
		}
		return k, pyIn(k, d)
	}
	points := func(xs any, stage any) []any {
		out := []any{}
		for _, p := range jlist(orList(xs)) {
			var text string
			if isDict(p) {
				text = cleanText(jget(p, "text"))
			} else {
				text = cleanText(p)
			}
			if text == "" {
				continue
			}
			var refs, src []any
			for _, r := range jlist(orList(jget(p, "refs"))) {
				if k, ok := in(r, fieldsBack); ok {
					refs = append(refs, must(fieldsBack, k))
				}
			}
			for _, r := range jlist(orList(jget(p, "src"))) {
				if k, ok := in(r, elems); ok && pyEq(jget(stageOf, k), stage) {
					src = append(src, must(elems, k))
				}
			}
			out = append(out, newD("text", text, "refs", uniq(refs), "src", uniq(src)))
		}
		return out[:min(explainPoints, len(out))]
	}
	stages := []any{}
	for _, sg := range jlist(must(ctx, "stages")) {
		id := must(sg, "id")
		var a any = canon0
		if x, ok := got.Get(pyStr(id)); ok && truthy(x) {
			a = x
		}
		pts, stops := points(jget(a, "points"), id), points(jget(a, "stops"), id)
		r := copyD(sg)
		title := cleanText(jget(a, "title"))
		if title == "" {
			ph := pyStr(must(sg, "phase"))
			if v, ok := StageTitles[ph]; ok {
				title = v
			} else {
				title = ph
			}
		}
		r.Set("title", title)
		r.Set("essence", cleanText(jget(a, "essence")))
		r.Set("points", pts)
		r.Set("stops", stops)
		r.Set("quiet", truthy(jget(a, "quiet")) && len(pts) == 0 && len(stops) == 0)
		stages = append(stages, r)
	}
	return newD("overall", cleanText(jget(orDict(answer), "overall")), "stages", stages)
}
