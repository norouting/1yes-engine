// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Шаги автотеста Vanessa Automation против форм конфигурации: POST /steps сервиса проверок
// и `engine check steps <конфигурация> <файл.feature>`. Сервер чата «Аналитик» сверяет строки шагов с библиотекой
// Vanessa и код шагов (POST /code), а здесь – элементы, к которым шаг обращается по имени («с именем 'Имя'»), с формой,
// которую открыл шаг «открылась форма с именем ...». Скрытый элемент шаг не найдёт и упадёт (стенд 17.11: «Статус»
// реализации по заказу прячет модуль формы). Видимость, которую задаёт модуль формы («Элементы.Имя.Видимость = ...»,
// «УстановитьСвойствоЭлементаФормы(Элементы, "Имя", "Видимость", ...)»), зависит от данных, и сама проверка её не
// решает: отдаёт условие из модуля, а решает автор теста по данным сценария – условие «Если элемент "Имя" присутствует
// на форме Тогда» вокруг шага или комментарий выше в той же форме «# Видимость «Имя»: ...» снимают ошибку. Комментарий
// засчитывается, только если называет каждый реквизит и переменную условия модуля («РеализацияПоЗаказам = Истина»):
// без этого модель писала «виден» не глядя в условие (стенд 17.11, «обычная реализация по заказу» – а модуль прячет
// «Статус» именно у реализации по заказу).
// Скрытый в Form.xml элемент (сам или группой), которому модуль видимость не задаёт, – то же. Элемента, которого в форме
// нет (стандартная команда, окно, открытое кнопкой без шага «открылась форма»), проверка не судит.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const stepsCodeMax = 400 // знаков оператора видимости в сообщении: условие целиком, а не процедура

var (
	stepsOpenRe  = pyre.MustCompile(`открылась форма с именем\s+['"]([^'"]+)['"]`, pyre.I)
	stepsNameRe  = pyre.MustCompile(`с именем\s+['"]([^'"]+)['"]`, pyre.I)
	stepsQuoteRe = pyre.MustCompile(`['"«]([^'"»]+)['"»]`, 0)
	// комментарий автора о видимости: «# Видимость «Имя»: ...» – имя первое после слова
	stepsNoteRe = pyre.MustCompile(`видимост\w*\s+(?:элемента\s+|группы\s+)?['"«]([^'"»]+)['"»]`, pyre.I)
	// условие видимости – после «Видимость =» или «"Видимость",»
	stepsRHSRe   = pyre.MustCompile(`Видимость["']?\s*[=,]\s*(.*)$`, pyre.I)
	stepsFORe    = pyre.MustCompile(`ПолучитьФункциональнуюОпцию\(\s*"(\w+)"`, pyre.I)
	stepsStrRe   = pyre.MustCompile(`"[^"]*"`, 0)
	stepsChainRe = pyre.MustCompile(`[^\W\d]\w*(?:\.[^\W\d]\w*)*`, 0)
	// видимость элемента задаёт код: присваивание в начале оператора или общий помощник БСП по имени элемента
	stepsVisRe = pyre.MustCompile(`^[ \t]*(?:\w+\.)?Элементы\.(\w+)\.Видимость\s*=|`+
		`["'](\w+)["']\s*,\s*["']Видимость["']`, pyre.I|pyre.M)
)

// stepItem – элемент формы: родитель (ключ в нижнем регистре, "" – форма) и Visible=false в Form.xml.
type stepItem struct {
	name, parent string
	hidden       bool
}

// stepVis – где модуль формы задаёт видимость элемента: строка модуля, оператор целиком и имена его условия.
type stepVis struct {
	line  int
	code  string
	terms []string
}

// stepsSkipRoots – начала цепочек в условии, которые не данные теста: значения перечислений и ссылки по имени.
var stepsSkipRoots = map[string]bool{"перечисления": true, "справочники": true, "документы": true,
	"планывидовхарактеристик": true, "планысчетов": true, "метаданные": true, "предопределенноезначение": true,
	"и": true, "или": true, "не": true, "истина": true, "ложь": true, "неопределено": true, "null": true,
	"and": true, "or": true, "not": true, "true": true, "false": true, "undefined": true}

// stepTerms – реквизиты и переменные условия видимости оператора code («Объект.РеализацияПоЗаказам» –
// «РеализацияПоЗаказам», переменная формы, функциональная опция, константа), по порядку, не больше 6: их значения на
// данных теста решают, виден ли элемент. Вызовы функций и значения перечислений – не они.
func stepTerms(code string) []string {
	m := stepsRHSRe.Search(code)
	if m == nil {
		return nil
	}
	rhs := m.Group(1)
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		if k := py.Lower(t); t != "" && !seen[k] && len(out) < 6 {
			seen[k] = true
			out = append(out, t)
		}
	}
	for _, f := range stepsFORe.FindIter(rhs) {
		add(f.Group(1))
	}
	rhs = stepsStrRe.Sub(`""`, rhs, 0)
	for _, c := range stepsChainRe.FindIter(rhs) {
		segs := strings.Split(c.Group(0), ".")
		first := py.Lower(segs[0])
		call := strings.HasPrefix(strings.TrimLeft(rhs[c.Start(0)+len(c.Group(0)):], " \t"), "(")
		switch {
		case stepsSkipRoots[first]:
		case first == "константы" && len(segs) > 1:
			add(segs[1])
		case call:
		case len(segs) == 1:
			add(segs[0])
		default:
			t := segs[len(segs)-1]
			for j := 0; j+1 < len(segs); j++ {
				if l := py.Lower(segs[j]); l == "объект" || l == "элементы" {
					t = segs[j+1]
					break
				}
			}
			add(t)
		}
	}
	return out
}

// stepForm – элементы формы (ключ – имя в нижнем регистре) и где модуль формы задаёт их видимость (первое место).
type stepForm struct {
	items map[string]stepItem
	vis   map[string]stepVis
}

// stepFormKey – тип (английский), объект и форма по полному имени формы шага «Документ.Имя.Форма.Форма» или
// «ОбщаяФорма.Имя»; ok=false – имя не формы.
func stepFormKey(full string) (t, name, form string, ok bool) {
	p := strings.Split(full, ".")
	if len(p) == 2 && (p[0] == "ОбщаяФорма" || p[0] == "CommonForm") {
		return "CommonForm", p[1], "", true
	}
	if len(p) != 4 || p[2] != "Форма" && p[2] != "Form" {
		return "", "", "", false
	}
	t = p[0]
	if en, ok := source.RuTypes.Get(t); ok {
		t = en
	}
	if !source.TypeDirs.Has(t) {
		return "", "", "", false
	}
	return t, p[1], p[3], true
}

// loadStepForm – элементы и видимость формы full конфигурации r такой, какой её видит пользователь (с расширениями);
// nil – формы нет или её XML не разбирается.
func loadStepForm(r *source.Repo, full string) *stepForm {
	t, name, form, ok := stepFormKey(full)
	if !ok {
		return nil
	}
	xml, _, ok, err := r.FormXML(t, name, form)
	if err != nil || !ok {
		return nil
	}
	root, err := etree.FromText(xml)
	if err != nil {
		return nil
	}
	f := &stepForm{items: map[string]stepItem{}, vis: map[string]stepVis{}}
	var walk func(el *etree.Element, parent string)
	walk = func(el *etree.Element, parent string) {
		for _, c := range el.Children {
			if stepLocal(c.Tag) != "ChildItems" {
				continue
			}
			for _, it := range c.Children {
				n, _ := it.Get("name")
				if n == "" {
					continue
				}
				key := py.Lower(n)
				v, has := it.FindText(base.F + "Visible")
				f.items[key] = stepItem{name: n, parent: parent, hidden: has && v == "false"}
				walk(it, key)
			}
		}
	}
	walk(root, "")
	mods, err := r.FormModules(t, name, form)
	if err != nil {
		return f
	}
	for _, mod := range mods {
		for _, m := range stepsVisRe.FindIter(mod.Text) {
			n := m.Group(1)
			if n == "" {
				n = m.Group(2)
			}
			key := py.Lower(n)
			if _, seen := f.vis[key]; seen {
				continue
			}
			at := stepStmtStart(mod.Text, m.Start(0))
			code := mod.Text[at:]
			if end := strings.IndexByte(mod.Text[m.Start(0):], ';'); end >= 0 {
				code = mod.Text[at : m.Start(0)+end+1]
			}
			code = strings.Join(strings.Fields(code), " ")
			terms := stepTerms(code) // по условию целиком: у обрезанного последнее имя – обрывок
			if py.Len(code) > stepsCodeMax {
				code = py.Slice(code, 0, stepsCodeMax) + "..."
			}
			f.vis[key] = stepVis{strings.Count(mod.Text[:at], "\n") + 1, code, terms}
		}
	}
	return f
}

var stepsStmtEndRe = pyre.MustCompile(`(?:;|\bТогда|\bИначе|\bЦикл|\bПопытка|\bИсключение)\s*(?://.*)?$|^\s*(?:&|Процедура\b|Функция\b|$)`, pyre.I)

// stepStmtStart – начало оператора, в котором стоит позиция pos модуля: строка, над которой оператор закончился
// («;», «Тогда», «Цикл», ...), – многострочный вызов УстановитьСвойствоЭлементаФормы показывается целиком; не выше 8
// строк.
func stepStmtStart(text string, pos int) int {
	at := strings.LastIndexByte(text[:pos], '\n') + 1
	for range 8 {
		if at == 0 {
			return 0
		}
		prev := strings.LastIndexByte(text[:at-1], '\n') + 1
		if stepsStmtEndRe.Search(text[prev:at-1]) != nil {
			return at
		}
		at = prev
	}
	return at
}

func stepLocal(tag string) string {
	if _, l, ok := strings.Cut(tag, "}"); ok {
		return l
	}
	return tag
}

// stepIndent – отступ строки шага: табуляция – 4 пробела (вложенность «Если ... Тогда» Vanessa – по отступу).
func stepIndent(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// stepsErrs – ошибки шагов файла .feature text на конфигурации r: «строка N: ...», N – строка файла от 1.
func stepsErrs(r *source.Repo, text string) []string {
	type guard struct {
		indent int
		names  map[string]bool
	}
	forms := map[string]*stepForm{}
	var cur *stepForm
	curName := ""
	var guards []guard
	notes := map[string]string{} // форма|элемент → комментарии автора о его видимости (нижний регистр)
	var noting []string          // ключи, к которым относятся идущие подряд строки комментария
	told := map[string]int{}     // форма|элемент → строка, где условие видимости уже показано
	var out []string
	doc := false
	for i, raw := range strings.Split(text, "\n") {
		t := py.Strip(raw)
		if strings.HasPrefix(t, `"""`) {
			doc = !doc
			continue
		}
		if doc || t == "" || t[0] == '|' || t[0] == '@' {
			continue
		}
		low := py.Lower(t)
		if t[0] == '#' {
			if m := stepsNoteRe.Search(t); m != nil && cur != nil {
				noting = []string{curName + "|" + py.Lower(m.Group(1))}
			}
			for _, k := range noting {
				notes[k] += low + "\n"
			}
			continue
		}
		noting = nil
		if strings.HasPrefix(low, "сценарий:") || strings.HasPrefix(low, "контекст:") ||
			strings.HasPrefix(low, "структура сценария:") {
			cur, curName, guards = nil, "", nil
			continue
		}
		ind := stepIndent(raw)
		for len(guards) > 0 && guards[len(guards)-1].indent >= ind {
			guards = guards[:len(guards)-1]
		}
		if m := stepsOpenRe.Search(t); m != nil {
			curName = m.Group(1)
			f, ok := forms[curName]
			if !ok {
				f = loadStepForm(r, curName)
				forms[curName] = f
			}
			cur = f
			continue
		}
		if strings.HasPrefix(low, "если ") {
			g := guard{ind, map[string]bool{}}
			for _, m := range stepsQuoteRe.FindIter(t) {
				g.names[py.Lower(m.Group(1))] = true
			}
			guards = append(guards, g)
			continue
		}
		if cur == nil {
			continue
		}
		for _, m := range stepsNameRe.FindIter(t) {
			name := m.Group(1)
			key := py.Lower(name)
			if strings.Contains(name, "*") {
				continue
			}
			if _, ok := cur.items[key]; !ok {
				continue
			}
			// Vanessa считает элемент невидимым и тогда, когда скрыта его группа: условие «Если» – по самому элементу или
			// по любой группе над ним; комментарий – у каждого уровня, видимость которого задана
			guarded := false
			for k := key; k != "" && !guarded; k = cur.items[k].parent {
				for _, g := range guards {
					guarded = guarded || g.names[k]
				}
			}
			if guarded {
				continue
			}
			for k := key; k != ""; k = cur.items[k].parent {
				it := cur.items[k]
				v, byModule := cur.vis[k]
				if !byModule && !it.hidden {
					continue
				}
				at := "строка " + strconv.Itoa(i+1) + ": "
				what := "«" + it.name + "»"
				if k != key {
					what = "группы «" + it.name + "», в которой лежит «" + name + "»,"
				}
				why := "<почему видно на данных теста>"
				if len(v.terms) > 0 {
					why = strings.Join(v.terms, " = ..., ") + " = ... – виден"
				}
				decide := "скрыт – убери шаг или сначала выполни условие; не знаешь – оберни шаг в «Если элемент \"" +
					it.name + "\" присутствует на форме Тогда»"
				fix := "Реши по данным сценария: виден – напиши выше комментарий «# Видимость «" + it.name + "»: " + why +
					"»; " + decide
				if note, ok := notes[curName+"|"+k]; ok {
					var miss []string
					for _, term := range v.terms {
						if !strings.Contains(note, py.Lower(term)) {
							miss = append(miss, term)
						}
					}
					if len(miss) == 0 {
						continue
					}
					if seen, again := told["#"+curName+"|"+k]; again {
						out = append(out, at+"комментарий о видимости «"+it.name+"» – как в строке "+strconv.Itoa(seen)+
							": не называет "+strings.Join(miss, ", "))
						break
					}
					told["#"+curName+"|"+k] = i + 1
					out = append(out, at+"комментарий о видимости «"+it.name+"» не называет, чему на данных теста "+
						"равны "+strings.Join(miss, ", ")+" – а от них видимость задаёт модуль формы "+curName+
						" (строка "+strconv.Itoa(v.line)+"): `"+v.code+"`. Допиши их значения в комментарий и реши "+
						"по ним: виден – оставь шаг; "+decide)
					break
				}
				seen, again := told[curName+"|"+k]
				switch {
				case again:
					out = append(out, at+"видимость "+what+" – как в строке "+strconv.Itoa(seen)+". "+fix)
				case byModule:
					out = append(out, at+"видимость "+what+" формы "+curName+" задаёт её модуль (строка "+
						strconv.Itoa(v.line)+"): `"+v.code+"` – где условие ложно, элемента на форме нет и шаг "+
						"упадёт. "+fix)
				case k == key:
					out = append(out, at+"элемент «"+name+"» скрыт в форме "+curName+" (Visible = false в Form.xml), "+
						"модуль формы его не показывает: шаг упадёт. "+fix)
				default:
					out = append(out, at+"группа «"+it.name+"», в которой лежит «"+name+"», скрыта в форме "+curName+
						" (Visible = false в Form.xml), модуль формы её не показывает: шаг упадёт. "+fix)
				}
				if !again {
					told[curName+"|"+k] = i + 1
				}
				break
			}
		}
		// окно сменилось (или открылось чужое – выбор, вопрос): какая форма перед шагами, скажет следующий «открылась
		// форма»
		if strings.Contains(low, "навигационную ссылку") || strings.Contains(low, "закрываю") ||
			strings.Contains(low, "открылось окно") ||
			strings.Contains(low, "с именем 'закрыть'") || strings.Contains(low, "с именем \"закрыть\"") {
			cur, curName = nil, ""
		}
	}
	return out
}

// steps – POST /steps {repository_id, feature}: {"errors": [...]} – пусто, если шаги обращаются только к элементам,
// которые форма покажет. Без слота проверок: разбор форм – доли секунды.
func (s *checkServer) steps(w http.ResponseWriter, r *http.Request) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		checkReply(w, http.StatusUnauthorized, canon.O("error", "нужен токен"))
		return
	}
	var q struct {
		RepositoryID string `json:"repository_id"`
		Feature      string `json:"feature"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, codeMax))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || q.RepositoryID == "" {
		checkReply(w, http.StatusBadRequest, canon.O("error", "ожидается {repository_id, feature}"))
		return
	}
	t0 := time.Now()
	rp, err := source.New(q.RepositoryID, false)
	if err != nil {
		checkReply(w, http.StatusBadGateway, canon.O("error", "конфигурация "+q.RepositoryID+": "+err.Error()))
		return
	}
	errs, err := safeStepsErrs(rp, q.Feature)
	if err != nil {
		checkReply(w, http.StatusInternalServerError, canon.O("error", err.Error()))
		return
	}
	list := make([]any, len(errs))
	for i, e := range errs {
		list[i] = e
	}
	fmt.Fprintf(os.Stderr, "engine check: /steps %s, %d строк, ошибок %d, %.1f с\n", q.RepositoryID,
		strings.Count(q.Feature, "\n")+1, len(errs), time.Since(t0).Seconds())
	checkReply(w, http.StatusOK, canon.O("errors", list, "commit", rp.Sha))
}

// safeStepsErrs – stepsErrs без паники процесса: сбой разбора – ошибка запроса, сервис живёт.
func safeStepsErrs(rp *source.Repo, text string) (out []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("проверка шагов прервана: %v", p)
		}
	}()
	return stepsErrs(rp, text), nil
}

// checkStepsCLI – engine check steps <конфигурация> <файл.feature>: ошибки шагов построчно, без них – «ошибок нет».
func checkStepsCLI(repo, path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	rp, err := source.New(repo, false)
	if err != nil {
		return flowsFail(1, err.Error())
	}
	errs := stepsErrs(rp, string(data))
	if len(errs) == 0 {
		fmt.Println("ошибок нет")
		return 0
	}
	fmt.Println(strings.Join(errs, "\n"))
	return 1
}
