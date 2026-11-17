// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/graph.py
//
// Граф метаданных продукта (templatize) для схем Flow: описания объектов, события объекта с описаниями, формы с
// описаниями, права ролей и РЛС – то, чего нет в файлах выгрузки или что граф уже посчитал. Граф – не источник
// структуры: не ответил – схема без его частей (fail-open). Запросы – через Repo.Caller (стенд без сети отвечает
// SourceError, как адаптер Python).
package viz

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// GraphTTL – описания граф переписывает обогащением без смены коммита – держим недолго.
const GraphTTL = 600 * time.Second

type memoHit struct {
	v  any
	at time.Time
}

var (
	memoMu sync.Mutex
	memo   = map[string]memoHit{}
)

// graphPost – _post: ответ ручки графа словарём; HTTP не 200, не словарь или error в ответе – SourceError.
func graphPost(call source.CallFunc, path string, body any) (canon.Obj, error) {
	status, payload, err := call("POST", source.Templatize+path, body, 60*time.Second, source.DefaultRetries)
	if err != nil {
		return nil, err
	}
	data := source.PyJSON(payload)
	d, ok := data.(canon.Obj)
	if status != 200 || !ok || truthy(jget(d, "error")) {
		if !ok {
			return nil, &source.SourceError{Msg: "граф метаданных " + path + ": HTTP " + itoa(status)}
		}
		e := jget(d, "error")
		if !truthy(e) {
			e = jget(d, "detail")
		}
		return nil, &source.SourceError{Msg: "граф метаданных " + path + ": HTTP " + itoa(status) + " " +
			py.Slice(strOr(e), 0, 200)}
	}
	return d, nil
}

// memoize – _memo: значение на GraphTTL по ключу (процесс один на все запросы сервиса).
func memoize(key string, build func() (any, error)) (any, error) {
	memoMu.Lock()
	hit, ok := memo[key]
	memoMu.Unlock()
	if ok && time.Since(hit.at) < GraphTTL {
		return hit.v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	memoMu.Lock()
	memo[key] = memoHit{v, time.Now()}
	memoMu.Unlock()
	return v, nil
}

// ResetGraphMemo – сброс памяти ответов графа (стенд: состояние с нуля на вход).
func ResetGraphMemo() {
	memoMu.Lock()
	memo = map[string]memoHit{}
	memoMu.Unlock()
}

// Card – карточка объекта из графа: описание, события с описаниями и обработчиками, формы с описаниями и ключами
// узлов, права ролей, РЛС.
type Card struct {
	Description any
	Events      *py.Dict[string, any]
	Handlers    *py.Dict[string, []any]
	Forms       *py.Dict[string, any]
	FormKeys    *py.Dict[string, any]
	Roles       []*Rights
	RLS         string
}

// Rights – строка прав роли: «Роль; granted: ...; denied: ...; restricted: ... (Правило 1)».
type Rights struct {
	Role       string
	Granted    []Right
	Denied     []string
	Restricted []string
	Rules      []string
	Denylist   bool
}

// Right – право и «в т.ч. интерактивно».
type Right struct {
	Name        string
	Interactive bool
}

func emptyCard() *Card {
	return &Card{Description: "", Events: py.NewDict[string, any](), Handlers: py.NewDict[string, []any](),
		Forms: py.NewDict[string, any](), FormKeys: py.NewDict[string, any]()}
}

// ObjectCard – object_card: карточка объекта (`/template/wiki/object-template`); nil – граф не ответил.
func ObjectCard(repo *source.Repo, t, name string) (*Card, error) {
	v, err := memoize("card\x00"+repo.Name+"\x00"+t+"\x00"+name, func() (any, error) {
		data, err := graphPost(repo.Caller(), "/wiki/object-template",
			canon.O("repository_id", repo.Name, "object_type", t, "name", name))
		if err != nil {
			if isSourceError(err) {
				return (*Card)(nil), nil
			}
			return nil, err
		}
		var c *Card
		e := py.Catch(func() { c = ParseCard(orDict(jget(orDict(jget(data, "data")), "tree"))) })
		if e != nil {
			return nil, e
		}
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*Card), nil
}

// Desc – описание объекта из графа: краткое и полное.
type Desc struct{ Short, Description any }

// Descriptions – descriptions: {(Тип, Имя): описание} (`/template/descriptions`); граф не ответил – пусто.
func Descriptions(repo *source.Repo, refs []source.Object) (*py.Dict[source.Object, Desc], error) {
	set := map[source.Object]bool{}
	var uniq []source.Object
	for _, r := range refs {
		if !set[r] {
			set[r] = true
			uniq = append(uniq, r)
		}
	}
	sort.Slice(uniq, func(i, j int) bool {
		if uniq[i].Type != uniq[j].Type {
			return uniq[i].Type < uniq[j].Type
		}
		return uniq[i].Name < uniq[j].Name
	})
	out := py.NewDict[source.Object, Desc]()
	if len(uniq) == 0 {
		return out, nil
	}
	var key strings.Builder
	key.WriteString("desc\x00" + repo.Name)
	nodes := make([]any, len(uniq))
	for i, r := range uniq {
		key.WriteString("\x00" + r.Type + "\x00" + r.Name)
		nodes[i] = canon.O("name", r.Name, "type", r.Type)
	}
	v, err := memoize(key.String(), func() (any, error) {
		data, err := graphPost(repo.Caller(), "/descriptions", canon.O("repository_id", repo.Name, "nodes", nodes))
		if err != nil {
			if isSourceError(err) {
				return py.NewDict[source.Object, Desc](), nil
			}
			return nil, err
		}
		res := py.NewDict[source.Object, Desc]()
		e := py.Catch(func() {
			for _, d := range jlist(orList(jget(data, "data"))) {
				if !truthy(jget(d, "name")) {
					continue
				}
				// ключ – (type, name) ответа: не строки (чего граф не отдаёт) в словарь строк не попадут
				ty, _ := jget(d, "type").(string)
				nm, _ := jget(d, "name").(string)
				res.Set(source.Object{Type: ty, Name: nm}, Desc{orEmpty(jget(d, "short_description")),
					orEmpty(jget(d, "description"))})
			}
		})
		if e != nil {
			return nil, e
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*py.Dict[source.Object, Desc]), nil
}

// FormDescription – form_description: полное описание формы (`/template/wiki/form-template`) по ключу узла формы;
// граф не ответил – пусто (nil).
func FormDescription(repo *source.Repo, key string) (canon.Obj, error) {
	v, err := memoize("form\x00"+repo.Name+"\x00"+key, func() (any, error) {
		data, err := graphPost(repo.Caller(), "/wiki/form-template", canon.O("repository_id", repo.Name, "key", key))
		if err != nil {
			if isSourceError(err) {
				return canon.Obj{}, nil
			}
			return nil, err
		}
		var out canon.Obj
		e := py.Catch(func() {
			summary := orDict(section(orDict(jget(orDict(jget(data, "data")), "tree")), "SUMMARY"))
			var desc any = ""
			for _, c := range jlist(orList(jget(summary, "children"))) {
				if isStr(jget(c, "type_label"), "Description") {
					desc = orEmpty(jget(c, "value"))
					break
				}
			}
			out = canon.O("description", desc)
		})
		if e != nil {
			return nil, e
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(canon.Obj), nil
}

func isSourceError(err error) bool { return py.TypeOf(err) == "SourceError" }

// section – _section: раздел дерева карточки по type_label; нет – nil.
func section(tree any, label string) any {
	for _, c := range jlist(orList(jget(tree, "children"))) {
		if isStr(jget(c, "type_label"), label) {
			return c
		}
	}
	return nil
}

// ParseCard – parse_card: дерево вики-карточки → то, что нужно схеме.
func ParseCard(tree any) *Card {
	out := emptyCard()
	summary := orDict(section(tree, "SUMMARY"))
	for _, c := range jlist(orList(jget(summary, "children"))) {
		if isStr(jget(c, "type_label"), "Description") {
			out.Description = orEmpty(jget(c, "value"))
			break
		}
	}
	for _, ev := range jlist(orList(jget(orDict(section(tree, "OBJECT_EVENTS")), "children"))) {
		name := jget(ev, "name")
		if !truthy(name) {
			continue
		}
		key := dictKey(name)
		out.Events.Set(key, orEmpty(jget(ev, "value")))
		var hs []any
		for _, grp := range jlist(orList(jget(ev, "children"))) {
			if !isStr(jget(grp, "type_label"), "EventHandlers") {
				continue
			}
			for _, h := range jlist(orList(jget(grp, "children"))) {
				if p := jget(jgetOr(h, "properties", canon.Obj{}), "procedure"); truthy(p) {
					hs = append(hs, p)
				}
			}
		}
		out.Handlers.Set(key, hs)
	}
	for _, f := range jlist(orList(jget(orDict(section(tree, "FORMS")), "children"))) {
		// у формы описание лежит в type_label (так отдаёт вики-карточка); имя типа описанием не считаем
		text := orEmpty(jget(f, "type_label"))
		name := jget(f, "name")
		if truthy(name) && pyIn(" ", text) {
			out.Forms.Set(dictKey(name), text)
		}
		if truthy(name) && truthy(jget(orDict(jget(f, "reference")), "key")) {
			out.FormKeys.Set(dictKey(name), jget(jget(f, "reference"), "key"))
		}
	}
	rights := strOr(jget(orDict(section(tree, "AccessRights")), "value"))
	for _, x := range py.SplitLines(rights) {
		if r := ParseRightsLine(x); r != nil {
			out.Roles = append(out.Roles, r)
		}
	}
	rls := strOr(jget(orDict(section(tree, "RecordLevelSecurity")), "value"))
	out.RLS, _ = reRightsWord.SubFunc(rls, func(m *pyre.Match) string { return RightsRu[m.Group(1)] }, 0)
	return out
}

// RightsRu – права словами.
var RightsRu = map[string]string{
	"Read": "чтение", "Insert": "добавление", "Update": "изменение", "Delete": "удаление", "Posting": "проведение",
	"UndoPosting": "отмена проведения", "View": "просмотр", "Edit": "редактирование", "InputByString": "ввод по строке",
	"InteractiveInsert": "интерактивное добавление", "InteractiveDelete": "интерактивное удаление",
	"InteractiveSetDeletionMark": "пометка удаления", "InteractiveClearDeletionMark": "снятие пометки удаления",
	"InteractiveDeleteMarked": "удаление помеченных", "InteractivePosting": "интерактивное проведение",
	"InteractivePostingRegular": "интерактивное неоперативное проведение",
	"InteractiveUndoPosting":    "интерактивная отмена проведения",
	"InteractiveChangeOfPosted": "изменение проведённых", "ReadDataHistory": "чтение истории данных",
}

// rightsOrder – sorted(RIGHTS_RU, key=len, reverse=True): длинные имена первыми, при равной длине – порядок словаря.
var rightsOrder = []string{"Read", "Insert", "Update", "Delete", "Posting", "UndoPosting", "View", "Edit",
	"InputByString", "InteractiveInsert", "InteractiveDelete", "InteractiveSetDeletionMark",
	"InteractiveClearDeletionMark", "InteractiveDeleteMarked", "InteractivePosting", "InteractivePostingRegular",
	"InteractiveUndoPosting", "InteractiveChangeOfPosted", "ReadDataHistory"}

var reRightsWord = func() *pyre.Regexp {
	names := append([]string(nil), rightsOrder...)
	sort.SliceStable(names, func(i, j int) bool { return py.Len(names[i]) > py.Len(names[j]) })
	return pyre.MustCompile(`\b(`+strings.Join(names, "|")+`)\b`, 0)
}()

var (
	reRightsSplit = pyre.MustCompile(`,\s*(?![^()]*\))`, 0)
	reRight       = pyre.MustCompile(`\s*(\w+)(\s*\(в т\.ч\. интерактивно\))?`, 0)
	reRuleParen   = pyre.MustCompile(`\(Правило[^)]*\)`, 0)
	reRule        = pyre.MustCompile(`Правило \d+`, 0)
)

// rights – _rights: «Insert (в т.ч. интерактивно), Read» → [(Insert, да), (Read, нет)].
func rights(text string) []Right {
	var out []Right
	for _, part := range reRightsSplit.Split(text, 0) {
		if m := reRight.Match(part); m != nil {
			_, inter := m.GroupOK(2)
			out = append(out, Right{m.Group(1), inter})
		}
	}
	return out
}

// ParseRightsLine – parse_rights_line: строка прав роли; не строка роли (пояснение карточки) – nil.
func ParseRightsLine(line string) *Rights {
	if !strings.Contains(line, "; granted:") {
		return nil
	}
	role, rest, _ := strings.Cut(line, "; granted:")
	keys := []string{"granted"}
	parts := map[string]string{"granted": rest}
	for _, key := range []string{"denied", "restricted"} {
		for _, k := range slicesClone(keys) {
			if a, b, ok := strings.Cut(parts[k], "; "+key+":"); ok {
				parts[k] = a
				if _, had := parts[key]; !had {
					keys = append(keys, key)
				}
				parts[key] = b
			}
		}
	}
	granted := py.Strip(parts["granted"])
	denylist := strings.HasPrefix(granted, "нет явных прав")
	restricted := parts["restricted"]
	out := &Rights{Role: py.Strip(role), Denylist: denylist, Denied: []string{}, Restricted: []string{},
		Rules: reRule.FindAll(restricted), Granted: []Right{}}
	if !denylist {
		if g := rights(granted); g != nil {
			out.Granted = g
		}
	}
	for _, r := range rights(parts["denied"]) {
		out.Denied = append(out.Denied, r.Name)
	}
	for _, r := range rights(reRuleParen.Sub("", restricted, 0)) {
		out.Restricted = append(out.Restricted, r.Name)
	}
	if out.Rules == nil {
		out.Rules = []string{}
	}
	return out
}

// Canon – права роли словарём, как parse_rights_line Python (для эталонов).
func (r *Rights) Canon() canon.Obj {
	g := make([]any, len(r.Granted))
	for i, x := range r.Granted {
		g[i] = []any{x.Name, x.Interactive}
	}
	return canon.O("role", r.Role, "granted", g, "denied", r.Denied, "restricted", r.Restricted, "rules", r.Rules,
		"denylist", r.Denylist)
}

// Canon – карточка словарём, как object_card Python (для эталонов).
func (c *Card) Canon() canon.Obj {
	ev, hs, fs, fk := canon.Obj{}, canon.Obj{}, canon.Obj{}, canon.Obj{}
	for k, v := range c.Events.All() {
		ev = append(ev, canon.KV{K: k, V: v})
	}
	for k, v := range c.Handlers.All() {
		if v == nil {
			v = []any{}
		}
		hs = append(hs, canon.KV{K: k, V: v})
	}
	for k, v := range c.Forms.All() {
		fs = append(fs, canon.KV{K: k, V: v})
	}
	for k, v := range c.FormKeys.All() {
		fk = append(fk, canon.KV{K: k, V: v})
	}
	roles := make([]any, len(c.Roles))
	for i, r := range c.Roles {
		roles[i] = r.Canon()
	}
	return canon.O("description", c.Description, "events", ev, "handlers", hs, "forms", fs, "form_keys", fk,
		"roles", roles, "rls", c.RLS)
}
