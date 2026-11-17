// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Чтение кода по адресам журнала: журнал исполнителя говорит, что произошло и где (обработчик, процедура, строка
// решения), а условие и тексты запросов движений – в коде. Адреса – как в журнале: МО, ММ, ФМ – модули объекта
// страницы (объекта, менеджера, основной формы), Лок – модуль его локализации, Имя – общий модуль, «Вид.Имя.МО|ММ» –
// модуль другого объекта.

const (
	codeMax        = 16000 // знаков процедуры в ответе read_code; длиннее – страницами (from_line)
	findMax        = 60    // совпадений find_code
	codeWindow     = 80    // строк вокруг адреса, если процедура по имени не нашлась
	callsMax       = 40    // адресов в «Вызывает»
	findObjectsMax = 40    // объектов в ответе find_object
)

var procHead = pyre.MustCompile(`^\s*(?:&\S+\s+)*(?:асинх\s+|async\s+)?(процедура|функция|procedure|function)\s+(\w+)\s*\(`, pyre.I)
var procEnd = pyre.MustCompile(`^\s*(конецпроцедуры|конецфункции|endprocedure|endfunction)\b`, pyre.I)
var callRe = pyre.MustCompile(`(?<![\w.])((?:\w+\.){0,2}\w+)\s*\(`, 0)
var quoted = pyre.MustCompile(`"[^"]*"?`, 0)

// managers – коллекции менеджеров в коде («Документы.X.Процедура()») → вид объекта для адреса «Вид.X.ММ».
var managers = map[string]string{"Документы": "Документ", "Справочники": "Справочник",
	"РегистрыСведений": "РегистрСведений", "РегистрыНакопления": "РегистрНакопления",
	"РегистрыБухгалтерии": "РегистрБухгалтерии", "ПланыВидовХарактеристик": "ПланВидовХарактеристик",
	"ПланыСчетов": "ПланСчетов", "ПланыОбмена": "ПланОбмена", "Обработки": "Обработка", "Отчеты": "Отчет",
	"БизнесПроцессы": "БизнесПроцесс", "Задачи": "Задача"}

// codeModule – модуль по адресу: что это (для ответа) и тексты (основная конфигурация, затем расширения). МО, ММ, ФМ
// [:Форма], Лок – модули объекта страницы; «Вид.Имя.МО|ММ|МН|ФМ[:Форма]|Лок» – модули любого объекта; иначе – общий
// модуль.
func (e *Env) codeModule(mod string) (string, []source.Module, error) {
	m, form, _ := strings.Cut(mod, ":")
	ref, kind := e.Object, m
	if parts := strings.Split(m, "."); len(parts) == 3 {
		ref, kind = parts[0]+"."+parts[1], parts[2]
	} else if !slices.Contains([]string{"МО", "ММ", "ФМ", "Лок"}, m) {
		ms, err := e.Repo.ModuleTexts("common", "", mod)
		return "общий модуль " + mod, ms, err
	} else if ref == "" {
		return "", nil, fmt.Errorf("объект страницы не задан: адрес с объектом, «Вид.Имя.%s.Процедура»", m)
	}
	t, name, _, err := source.ParseObject(ref)
	if err != nil {
		return "", nil, err
	}
	switch kind {
	case "МО", "ММ", "МН":
		ms, err := e.Repo.ModuleTexts(map[string]string{"МО": "object", "ММ": "manager", "МН": "recordset"}[kind], t, name)
		what := map[string]string{"МО": "модуль объекта ", "ММ": "модуль менеджера ", "МН": "модуль набора записей "}
		return what[kind] + ref, ms, err
	case "ФМ":
		if form == "" {
			if form, err = e.mainForm(ref, t, name); err != nil {
				return "", nil, err
			}
		}
		ms, err := e.Repo.FormModules(t, name, form)
		return "модуль формы " + form + " " + ref, ms, err
	case "Лок":
		ms, err := e.Repo.ModuleTexts("common", "", name+"Локализация")
		return "общий модуль " + name + "Локализация", ms, err
	}
	return "", nil, fmt.Errorf("модуль %s: ожидается МО, ММ, МН, ФМ или Лок", kind)
}

// mainForm – основная форма объекта: ФормаДокумента / ФормаЭлемента / ФормаЗаписи, иначе первая.
func (e *Env) mainForm(ref, t, name string) (string, error) {
	m, err := e.meta(ref, t, name)
	if err != nil {
		return "", err
	}
	for _, want := range []string{"ФормаДокумента", "ФормаЭлемента", "ФормаЗаписи", "ФормаОбъекта"} {
		for _, f := range m.Forms {
			if f == want {
				return f, nil
			}
		}
	}
	if len(m.Forms) == 0 {
		return "", fmt.Errorf("у %s нет форм", ref)
	}
	return m.Forms[0], nil
}

// splitAddress – «МО.ОбработкаПроверкиЗаполнения:781» → модуль, процедура, строка (0 – нет).
func splitAddress(addr string) (mod, proc string, line int) {
	addr = strings.TrimSpace(strings.TrimSuffix(strings.Fields(addr + " ")[0], "?"))
	if i := strings.LastIndexByte(addr, ':'); i > 0 {
		if n, err := strconv.Atoi(addr[i+1:]); err == nil {
			line, addr = n, addr[:i]
		}
	}
	if i := strings.LastIndexByte(addr, '.'); i > 0 {
		return addr[:i], addr[i+1:], line
	}
	return addr, "", line
}

func numbered(lines []string, from int) string {
	var b strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&b, "%d: %s\n", from+i, l)
	}
	return b.String()
}

// readCode – read_code: процедура по адресу целиком (страницами с from_line), с номерами строк.
func (e *Env) readCode(args string) (string, error) {
	var a struct {
		Address  string
		FromLine int `json:"from_line"`
	}
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	mod, proc, line := splitAddress(a.Address)
	what, ms, err := e.codeModule(mod)
	if err != nil {
		return "", err
	}
	if len(ms) == 0 {
		return "", fmt.Errorf("модуля %s нет", mod)
	}
	for _, m := range ms {
		lines := strings.Split(m.Text, "\n")
		start, end := -1, -1
		for i, l := range lines {
			if start < 0 {
				if g := procHead.Match(l); g != nil && strings.EqualFold(g.Group(2), proc) {
					start = i
				}
				continue
			}
			if procEnd.MatchString(l) {
				end = i
				break
			}
		}
		if start < 0 {
			continue
		}
		if end < 0 {
			end = len(lines) - 1
		}
		for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "//") { // комментарий над процедурой
			start--
		}
		from := start
		if a.FromLine > start+1 && a.FromLine <= end+1 {
			from = a.FromLine - 1
		}
		text := numbered(lines[from:end+1], from+1)
		more := ""
		if r := []rune(text); len(r) > codeMax {
			cutAt := strings.LastIndexByte(string(r[:codeMax]), '\n')
			text = text[:cutAt+1]
			next := from + 1 + strings.Count(text, "\n")
			more = fmt.Sprintf("... продолжение – read_code с from_line=%d (процедура до строки %d)\n", next, end+1)
		}
		src := ""
		if m.From != "" {
			src = " (" + m.From + ")"
		}
		if cs := e.callees(lines[start:end+1], mod, procNames(lines), proc); len(cs) > 0 {
			more += "Вызывает: " + strings.Join(cs, ", ") + "\n"
		}
		return fmt.Sprintf("%s, %s%s:\n%s%s", what, proc, src, text, more), nil
	}
	if line > 0 { // имени нет (обработчик формы, вложенный вызов) – окно вокруг строки основной конфигурации
		lines := strings.Split(ms[0].Text, "\n")
		lo, hi := max(0, line-1-codeWindow/2), min(len(lines), line-1+codeWindow/2)
		return fmt.Sprintf("%s: процедуры %s нет, строки %d–%d:\n%s", what, proc, lo+1, hi,
			numbered(lines[lo:hi], lo+1)), nil
	}
	return "", fmt.Errorf("в %s нет процедуры %s", what, proc)
}

// findCode – find_code: буквальный поиск. scope object – модули объекта страницы (МО, ММ, ФМ, Лок) с процедурой у
// каждого совпадения; all – вся конфигурация (поиск продукта, первые findMax).
func (e *Env) findCode(args string) (string, error) {
	var a struct{ Text, Scope, Object string }
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	if strings.TrimSpace(a.Text) == "" {
		return "", fmt.Errorf("пустой текст поиска")
	}
	var b strings.Builder
	n := 0
	if a.Scope == "all" {
		res, err := e.Repo.CodeSearch(a.Text, "", 0, findMax)
		if err != nil {
			return "", err
		}
		total, _ := res.Get("total")
		ms, _ := res.Get("matches")
		fmt.Fprintf(&b, "Совпадений всего: %v\n", total)
		for _, m := range listOf(ms) {
			fmt.Fprintf(&b, "%v:%v: %s\n", field(m, "path"), field(m, "line"),
				strings.TrimSpace(str(field(m, "text"))))
		}
		return b.String(), nil
	}
	prefix := "" // модули объекта страницы – короткими адресами, другого объекта – «Вид.Имя.»
	if ref := strings.TrimSpace(a.Object); ref != "" && ref != e.Object {
		prefix = ref + "."
	} else if e.Object == "" {
		return "", fmt.Errorf("объект страницы не задан: укажи object или scope=all")
	}
	for _, kind := range []string{"МО", "ММ", "ФМ", "Лок"} {
		mod := prefix + kind
		_, ms, err := e.codeModule(mod)
		if err != nil || len(ms) == 0 {
			continue
		}
		lines := strings.Split(ms[0].Text, "\n")
		proc := ""
		for i, l := range lines {
			if g := procHead.Match(l); g != nil {
				proc = g.Group(2)
			}
			if !strings.Contains(strings.ToLower(l), strings.ToLower(a.Text)) {
				continue
			}
			n++
			if n <= findMax {
				fmt.Fprintf(&b, "%s.%s:%d: %s\n", mod, proc, i+1, cut(strings.TrimSpace(l), 200))
			}
		}
	}
	if n == 0 {
		return "В модулях объекта не найдено; вся конфигурация – scope=all.", nil
	}
	if n > findMax {
		fmt.Fprintf(&b, "... всего %d, показаны первые %d – уточни текст\n", n, findMax)
	}
	return b.String(), nil
}

// procNames – процедуры и функции модуля.
func procNames(lines []string) map[string]bool {
	out := map[string]bool{}
	for _, l := range lines {
		if g := procHead.Match(l); g != nil {
			out[g.Group(2)] = true
		}
	}
	return out
}

// commonModules – имена общих модулей конфигурации и расширений из Configuration.xml (один раз на вопрос).
func (e *Env) commonModules() map[string]bool {
	e.commonOnce.Do(func() {
		e.common = map[string]bool{}
		texts := []string{}
		if x, ok, err := e.Repo.Read("Configuration.xml", ""); err == nil && ok {
			texts = append(texts, x)
		}
		if ext, err := e.Repo.InExt("Configuration.xml"); err == nil {
			for _, x := range ext {
				texts = append(texts, x.Text)
			}
		}
		for _, x := range texts {
			for _, part := range strings.Split(x, "<CommonModule>")[1:] {
				if name, _, ok := strings.Cut(part, "</CommonModule>"); ok {
					e.common[strings.TrimSpace(name)] = true
				}
			}
		}
	})
	return e.common
}

// callees – адреса для read_code процедур, которые вызывает текст: свои процедуры модуля, общих модулей и модулей
// менеджеров. Комментарии и строки (тексты запросов) пропускаются.
func (e *Env) callees(body []string, mod string, local map[string]bool, self string) []string {
	common := e.commonModules()
	_, own, _, _ := source.ParseObject(e.Object)
	ownKind, _, _ := strings.Cut(e.Object, ".")
	seen := map[string]bool{}
	var out []string
	for _, l := range body {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "|") {
			continue
		}
		t = quoted.Sub("\"\"", t, 0)
		if i := strings.Index(t, "//"); i >= 0 {
			t = t[:i]
		}
		for _, m := range callRe.FindIter(t) {
			parts := strings.Split(m.Group(1), ".")
			addr := ""
			switch {
			case len(parts) == 1 && local[parts[0]] && !strings.EqualFold(parts[0], self):
				addr = mod + "." + parts[0]
			case len(parts) == 2 && common[parts[0]]:
				addr = parts[0] + "." + parts[1]
			case len(parts) == 3 && managers[parts[0]] != "":
				if managers[parts[0]] == ownKind && parts[1] == own {
					addr = "ММ." + parts[2]
				} else {
					addr = managers[parts[0]] + "." + parts[1] + ".ММ." + parts[2]
				}
			}
			if addr != "" && !seen[addr] {
				seen[addr] = true
				out = append(out, addr)
			}
		}
	}
	if len(out) > callsMax {
		out = append(out[:callsMax], "...")
	}
	return out
}

// Brief – объект страницы для системного промпта: состав (как object_info) и процедуры его модулей по адресам
// read_code – чтобы модель с первого хода читала нужные обработчики, а не искала их.
func (e *Env) Brief() string {
	var b strings.Builder
	if e.Object == "" { // общий чат: объекты модель находит сама (find_object, object_info)
		return ""
	}
	if info, err := e.objectInfo("{}"); err == nil {
		b.WriteString(info)
	}
	b.WriteString(e.procIndex(""))
	return b.String()
}

// procIndex – процедуры модулей объекта (МО, ММ, Лок) по адресам read_code; prefix "" – объект страницы, иначе
// «Вид.Имя.».
func (e *Env) procIndex(prefix string) string {
	var b strings.Builder
	if e.Code != "" {
		b.WriteString("\nПроцедуры модулей объекта (МО – модуль объекта, ММ – менеджера, Лок – общий модуль локализации):\n")
	} else {
		b.WriteString("\nПроцедуры модулей объекта (адрес для read_code – «" + prefix + "Модуль.Процедура»; модуль основной " +
			"формы – " + prefix + "ФМ, его обработчики по именам: ПриСозданииНаСервере, <Поле>ПриИзменении, " +
			"<ТабличнаяЧасть><Колонка>ПриИзменении):\n")
	}
	for _, kind := range []string{"МО", "ММ", "Лок"} {
		what, ms, err := e.codeModule(prefix + kind)
		if err != nil || len(ms) == 0 {
			continue
		}
		var names []string
		for _, l := range strings.Split(ms[0].Text, "\n") {
			if g := procHead.Match(l); g != nil {
				names = append(names, g.Group(2))
			}
		}
		fmt.Fprintf(&b, "%s%s (%s): %s\n", prefix, kind, what, strings.Join(names, ", "))
	}
	return b.String()
}

// findObject – find_object: объекты конфигурации по словам в имени и синониме (поиск исполнителя по каталогу).
func (e *Env) findObject(args string) (string, error) {
	var a struct {
		Query, Kind string
		Limit       int
	}
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	if strings.TrimSpace(a.Query) == "" {
		return "", fmt.Errorf("пустой запрос")
	}
	var types []string
	if k := strings.TrimSpace(a.Kind); k != "" {
		en, ok := source.RuTypes.Get(k)
		if !ok {
			return "", fmt.Errorf("вид %s: ожидается Документ, Справочник, РегистрНакопления, РегистрСведений, Обработка, "+
				"Отчет, Перечисление и т.п.", k)
		}
		types = []string{en}
	}
	limit := a.Limit
	if limit <= 0 || limit > findObjectsMax {
		limit = 15
	}
	objs, err := source.FindObjects(e.Repo, a.Query, types, limit)
	if err != nil {
		return "", err
	}
	if len(objs) == 0 {
		return "Не найдено: попробуй другие слова (синонимы, части слов) или find_code со scope=all.", nil
	}
	var b strings.Builder
	for _, o := range objs {
		fmt.Fprintf(&b, "- %s.%s «%s»\n", enKinds[o.Type], o.Name, e.synonym(o.Type, o.Name))
	}
	return b.String(), nil
}

// readFile – read: файл выгрузки по пути от корня (Documents/Имя.xml, Documents/Имя/Forms/Форма/Ext/Form.xml, ...)
// строками с номерами, кусками.
func (e *Env) readFile(args string) (string, error) {
	var a struct {
		Path     string
		FromLine int `json:"from_line"`
	}
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	path := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(a.Path), "/"), "src/cf/")
	if path == "" {
		return "", fmt.Errorf("пустой путь")
	}
	text, ok, err := e.Repo.Read(path, "")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("файла %s нет (путь – от корня выгрузки, например Documents/Имя.xml)", path)
	}
	lines := strings.Split(text, "\n")
	from := max(a.FromLine, 1)
	if from > len(lines) {
		return "", fmt.Errorf("в файле %d строк", len(lines))
	}
	var b strings.Builder
	end := from - 1
	for ; end < len(lines) && b.Len() < codeMax*2; end++ { // байты: кириллица – два на знак
		fmt.Fprintf(&b, "%d: %s\n", end+1, lines[end])
	}
	if end < len(lines) {
		fmt.Fprintf(&b, "... продолжение – read с from_line=%d (всего строк %d)\n", end+1, len(lines))
	}
	return b.String(), nil
}
