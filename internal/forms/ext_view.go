// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт – нет (только Go): форма объекта и «откуда значение поля» для engine local form|explain и ручек /cfg/form,
// /cfg/explain. Форма «как есть» (ResolveBase) → холст редактора «Формы» 1Yes, картинка и текст агенту; с той же формой
// до правки – элементы, которые правка добавила или поменяла, подсвечены, убранные и скрытые правкой – списком.
package forms

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// FormView – форма для вызывающего: Nodes – узлы холста (JSON редактора «Формы» 1Yes), PNG – картинка, Text – дерево формы,
// правка, скрытое и заметки сборки, Title – заголовок формы.
type FormView struct {
	Nodes string
	PNG   []byte
	Text  string
	Title string
}

// ViewArgs – сценарий формы из запроса: объект («Документ.Имя»), форма, записанный объект, записать или провести после
// открытия (объяснение), данные полей (JSON-объект), опции (JSON {опция: bool}) → f и fo сборки.
func ViewArgs(object string, form *string, existing, write, post bool, data, fo json.RawMessage) (D, D, error) {
	f := newD("base", object)
	if form != nil && *form != "" {
		f.Set("form", *form)
	}
	if existing {
		f.Set("existing", true)
	}
	if post {
		f.Set("write", "post")
	} else if write {
		f.Set("write", true)
	}
	if len(data) > 0 && string(data) != "null" {
		d, err := loads(string(data))
		if err != nil || !isD(d) {
			return nil, nil, fmt.Errorf("data – объект JSON {поле: значение}")
		}
		if asD(d).Len() > 0 {
			f.Set("data", d)
		}
	}
	opts := newD()
	if len(fo) > 0 && string(fo) != "null" {
		d, err := loads(string(fo))
		if err != nil || !isD(d) {
			return nil, nil, fmt.Errorf("fo – объект JSON {опция: true | false}")
		}
		opts = asD(d)
	}
	return f, opts, nil
}

// viewErr – исключение порта при сборке → ошибка с его текстом; остальные panic идут дальше.
func viewErr(fn func()) error {
	if e := py.Catch(fn); e != nil {
		if e.Type == NotRun {
			return fmt.Errorf("прогон не дошёл: %s", e.Msg)
		}
		return fmt.Errorf("%s", e.Msg)
	}
	return nil
}

// BuildFormView – форма f конфигурации repoName с опциями fo; beforeRepo – та же конфигурация до правки ("" – правки нет),
// label – подпись правки в тексте.
func BuildFormView(f D, repoName, beforeRepo, label string, fo D) (*FormView, error) {
	inputs := newD()
	var spec D
	var hints []string
	if err := viewErr(func() { spec, hints = ResolveBase(f, repoName, false, fo, inputs, nil) }); err != nil {
		return nil, err
	}
	var diff []string
	if beforeRepo != "" {
		var before D
		if err := viewErr(func() { before, _ = ResolveBase(dcopy(f), beforeRepo, false, fo, nil, nil) }); err != nil {
			return nil, fmt.Errorf("форма до правки: %w", err)
		}
		diff = viewMark(before, spec, label)
	}
	if fonts.Get(12, "Arial", false) == nil || fonts.Get(12, "Arial", true) == nil {
		return nil, fmt.Errorf("для картинки формы нужны шрифты «Arial.ttf» и «Arial Bold.ttf»: укажите каталог с " +
			"ними в ENGINE_FONT_DIR (в macOS они есть в системе)")
	}
	v := &FormView{Title: pyStr(getOr(spec, "title", ""))}
	if err := viewErr(func() {
		trace := newD()
		part := CompileForm(spec, [2]any{I(0).Any(), 0}, trace)
		names := viewNames(trace)
		choices := safe0(func() map[string]D { return viewChoices(f, repoName) }, nil)
		nodes := newL()
		for _, p := range *part {
			if name := names[pyStr(idx(p, "id"))]; name != "" && viewNamed[pyStr(idx(p, "type"))] {
				data := asD(idx(p, "data"))
				data.Set("name", name)
				if c, ok := choices[name]; ok && pyEq(idx(p, "type"), "input") {
					data.Set("choices", c)
				}
			}
			nodes.Append(p)
		}
		v.Nodes = dumpsU(nodes)
		v.PNG = PicturePNG(Render(nodes, 20, nil))
	}); err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(Outline(spec) + "\n")
	b.WriteString("\nФорма – по коду конфигурации, без базы: данные полей – из сценария, остальное – умолчания " +
		"исполнителя.\n")
	if len(diff) > 0 {
		b.WriteString("\n" + strings.Join(diff, "\n") + "\n")
	}
	if hidden := viewHidden(spec, 40); hidden != "" {
		b.WriteString("\n" + hidden)
	}
	if len(hints) > 0 {
		b.WriteString("\n## Сборка и код формы\n")
		for _, h := range hints {
			b.WriteString("- " + h + "\n")
		}
	}
	if lines := Listing(inputs, 8); len(lines) > 0 {
		b.WriteString("\n## От чего зависит форма: " + Summary(inputs) + "\n")
		for _, l := range lines {
			b.WriteString("- " + strings.TrimSpace(l) + "\n")
		}
	}
	v.Text = strings.TrimRight(b.String(), "\n")
	return v, nil
}

// viewNamed – узлы холста, которые рисуют сам элемент формы, а не подпись, группу или кнопку командной панели: им – имя
// элемента в Form.xml (data.name), по нему вызывающий спрашивает explain и scenario.
var viewNamed = map[string]bool{"input": true, "checkbox": true, "radio": true, "segmentTabs": true, "comment": true,
	"sheet": true, "table": true, "link": true, "image": true}

// viewNames – id узла холста → имя элемента Form.xml, внутри которого узел положен (последнее имя пути в trace сборки).
func viewNames(trace D) map[string]string {
	out := map[string]string{}
	for _, x := range items(idx(trace, "nodes")) {
		path := items(idx(asD(x), "path"))
		if len(path) > 0 {
			out[pyStr(idx(asD(x), "id"))] = pyStr(path[len(path)-1])
		}
	}
	return out
}

// viewChoices – что пользователь увидит, раскрыв поле формы f, без базы: список выбора Form.xml ("list"), значения
// перечисления ("enum") или предопределённые элементы и вид объекта ссылки ("ref" – остальное – из базы клиента).
// changed – код формы меняет список выбора элемента (СписокВыбора): в базе он может быть другим.
func viewChoices(f D, repoName string) map[string]D {
	repo := CanvasRepo(repoName, false)
	t, name, formp, err := source.ParseObject(strOf(idx(f, "base")))
	if err != nil {
		return nil
	}
	objXML, ok := must2(repo.ObjectXML(t, name))
	if !ok {
		return nil
	}
	m := must(meta.MergeMeta(must(meta.LoadMeta(objXML)), must(repo.ObjectXMLExt(t, name))))
	form := strOf(get(f, "form"))
	if form == "" && formp != nil {
		form = *formp
	}
	if form == "" {
		form = must(repo.DefaultForm(t, m.Defaults))
	}
	xml, _, ok := must3(repo.FormXML(t, name, form))
	if !ok {
		return nil
	}
	var code strings.Builder
	for _, mod := range must(repo.FormModules(t, name, form)) {
		code.WriteString(strings.ToLower(mod.Text))
	}
	bound := Bindings(xml)
	main := ""
	if b, ok := bound.Get(""); ok {
		main = pyStr(idx(b, "path")) + "."
	}
	ru := map[string]string{}
	for k, v := range source.RuTypes.All() {
		ru[v] = k
	}
	out := map[string]D{}
	for el, b := range bound.All() {
		if el == "" {
			continue
		}
		changed := strings.Contains(code.String(), strings.ToLower(el)+".списоквыбора")
		var values []any
		for _, c := range items(idx(b, "choices")) {
			values = append(values, viewChoiceText(repo, pyStr(pyIndex(c, 0)), pyStr(pyIndex(c, 2))))
		}
		if len(values) > 0 {
			out[el] = newD("kind", "list", "values", lOf(values), "changed", changed)
			continue
		}
		dp := pyStr(idx(b, "path"))
		if main == "" || !strings.HasPrefix(dp, main) || strings.Contains(dp[len(main):], ".") {
			continue
		}
		types := attrTypes(m, dp[len(main):])
		if enum := enumOf(types); enum != "" {
			for _, v := range EnumValuesOf(repo, enum) {
				values = append(values, or(v[1], v[0]))
			}
			out[el] = newD("kind", "enum", "values", lOf(values), "changed", changed)
			continue
		}
		if len(types) != 1 || !strings.HasPrefix(types[0], "cfg:") || !strings.Contains(types[0], "Ref.") {
			continue
		}
		kind, of, _ := strings.Cut(strings.TrimPrefix(types[0], "cfg:"), "Ref.")
		for _, p := range safe0(func() []source.Predef { return must(repo.Predefined(kind, of)) }, nil) {
			values = append(values, or(p.Description, p.Name))
		}
		if r, ok := ru[kind]; ok {
			kind = r
		}
		out[el] = newD("kind", "ref", "of", kind+"."+of, "values", lOf(values), "changed", changed)
	}
	return out
}

// viewChoiceText – как пункт списка выбора видит пользователь: представление, у значения перечисления без него –
// синоним значения («Enum.Вид.EnumValue.Имя»), иначе – само значение.
func viewChoiceText(repo *source.Repo, pres, value string) string {
	if pres != "" {
		return pres
	}
	enum, item, ok := strings.Cut(strings.TrimPrefix(value, "Enum."), ".EnumValue.")
	if !ok || !strings.HasPrefix(value, "Enum.") {
		return value
	}
	for _, v := range safe0(func() [][2]string { return EnumValuesOf(repo, enum) }, nil) {
		if v[0] == item {
			return pyStr(or(v[1], v[0]))
		}
	}
	return item
}

// ExplainFields – почему у полей fields формы f такие значения: шаги кода, из каких реквизитов, констант, опций и регистров.
func ExplainFields(f D, repoName string, fo D, fields []string) (string, error) {
	var out D
	if err := viewErr(func() { out, _ = ExplainScenario(repoName, f, fo, fields, nil) }); err != nil {
		return "", err
	}
	if text := RenderExplain(out); strings.TrimSpace(text) != "" {
		return text, nil
	}
	return "Шагов кода для «" + strings.Join(fields, "», «") + "» в этом сценарии нет: код открытия и записи " +
		"не задаёт ни значение, ни видимость, ни доступность. Имя – как в описании формы, в скобках; у декорации " +
		"или группы заголовок и видимость может менять код при изменении других полей – это покажет сценарий с " +
		"change.", nil
}

// viewKids – ключи узла FormSpec со вложенными элементами (списки словарей) – не его свойства.
func viewKids(d D) map[string]bool {
	kids := map[string]bool{}
	for _, k := range d.Keys() {
		v, _ := d.Get(k)
		for _, x := range items(asL(v)) {
			if isD(x) {
				kids[k] = true
				break
			}
		}
		if isD(v) {
			kids[k] = true
		}
	}
	return kids
}

// viewSig – свойства элемента без вложенных: по ним «поменялся ли элемент».
func viewSig(d D) string {
	kids := viewKids(d)
	own := newD()
	for _, k := range d.Keys() {
		if !kids[k] && k != "change" {
			v, _ := d.Get(k)
			own.Set(k, v)
		}
	}
	return dumpsU(own)
}

// viewWalk – элементы с именем в порядке формы; fn → false – не спускаться внутрь.
func viewWalk(x any, fn func(D) bool) {
	switch v := x.(type) {
	case D:
		if v == nil {
			return
		}
		if _, ok := v.Get("name"); ok && !fn(v) {
			return
		}
		kids := viewKids(v)
		for _, k := range v.Keys() {
			if kids[k] {
				w, _ := v.Get(k)
				viewWalk(w, fn)
			}
		}
	case L:
		for _, y := range items(v) {
			viewWalk(y, fn)
		}
	}
}

// viewIndex – имя элемента → свойства (видимые в форме, без commands и auto_hidden).
func viewIndex(spec D) map[string]string {
	out := map[string]string{}
	viewWalk(getOr(spec, "body", newL()), func(d D) bool {
		out[pyStr(idx(d, "name"))] = viewSig(d)
		return true
	})
	return out
}

// viewMark – разница формы до и после правки: новые и изменённые элементы after – change new|changed (подсветка
// редактора, внутрь нового не спускаемся), текст – что добавлено, поменялось, скрыто и убрано.
func viewMark(before, after D, label string) []string {
	was := viewIndex(before)
	var added, changed []string
	viewWalk(getOr(after, "body", newL()), func(d D) bool {
		name := pyStr(idx(d, "name"))
		sig, ok := was[name]
		switch {
		case !ok:
			d.Set("change", "new")
			added = append(added, name)
			return false
		case sig != viewSig(d):
			d.Set("change", "changed")
			changed = append(changed, name)
		}
		return true
	})
	now := viewIndex(after)
	hiddenNow := map[string]string{}
	for _, h := range items(getOr(after, "auto_hidden", newL())) {
		hiddenNow[pyStr(get(h, "name"))] = pyStr(getOr(h, "why", ""))
	}
	var hidden, gone []string
	viewWalk(getOr(before, "body", newL()), func(d D) bool {
		name := pyStr(idx(d, "name"))
		if _, ok := now[name]; ok {
			return true
		}
		if why, ok := hiddenNow[name]; ok {
			hidden = append(hidden, name+" – "+why)
		} else {
			gone = append(gone, name)
		}
		return false
	})
	if pyStr(getOr(before, "title", "")) != pyStr(getOr(after, "title", "")) {
		changed = append([]string{"заголовок формы: «" + pyStr(getOr(before, "title", "")) + "» → «" +
			pyStr(getOr(after, "title", "")) + "»"}, changed...)
	}
	if dumpsU(getOr(before, "commands", newL())) != dumpsU(getOr(after, "commands", newL())) {
		changed = append(changed, "командная панель формы")
	}
	if len(added)+len(changed)+len(hidden)+len(gone) == 0 {
		return []string{"## Правка " + label + ": на форме ничего не поменялось"}
	}
	out := []string{"## Правка " + label + " на форме (подсвечено на картинке)"}
	for _, x := range []struct {
		what  string
		names []string
	}{{"добавлено", added}, {"поменялось", changed}, {"скрыто правкой", hidden}, {"убрано", gone}} {
		if len(x.names) > 0 {
			out = append(out, fmt.Sprintf("- %s (%d): %s", x.what, len(x.names), strings.Join(x.names, "; ")))
		}
	}
	return out
}

// viewHidden – элементы, которые скрыли платформа или код при открытии: имя – почему (до top штук).
func viewHidden(spec D, top int) string {
	hs := items(getOr(spec, "auto_hidden", newL()))
	if len(hs) == 0 {
		return ""
	}
	lines := []string{fmt.Sprintf("## Скрыто при открытии – %d", len(hs))}
	for i, h := range hs {
		if i == top {
			lines = append(lines, fmt.Sprintf("- ещё %d", len(hs)-top))
			break
		}
		lines = append(lines, "- "+pyStr(get(h, "name"))+" – "+pyStr(getOr(h, "why", "")))
	}
	return strings.Join(lines, "\n") + "\n"
}
