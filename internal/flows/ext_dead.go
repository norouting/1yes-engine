// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
)

// extDeadMax – новых процедур без вызова проверяется не больше (поиск по конфигурации – запрос к сервису на каждую).
const extDeadMax = 10

// extDeadGlobs – где ещё зовут процедуру общего модуля по имени: код и метаданные (регламентные задания, подписки,
// HTTP- и веб-сервисы).
var extDeadGlobs = []string{"cf/**/*.bsl", "cfe/**/*.bsl", "cf/**/*.xml", "cfe/**/*.xml"}

// ExtDeadNote – пояснение раздела отчёта о новых процедурах без вызова.
const ExtDeadNote = "Новая процедура общего модуля или модуля формы, которую ничто не зовёт: ни вызова в коде после " +
	"правки, ни её имени строкой («Модуль.Процедура» – регистрация обработчика обновления, ВыполнитьМетодКонфигурации; " +
	"имя в ОписаниеОповещения, УстановитьДействие), ни в метаданных (регламентное задание, подписка; у формы – " +
	"обработчик события или действие команды), – платформа её не исполнит: правка не доделана (обработчик не " +
	"зарегистрирован или не назначен, вызов не добавлен) или процедура лишняя."

// extDeadSample – прежних экспортных процедур модуля проверяется не больше (extByData).
const extDeadSample = 4

// extDead – новые процедуры общих модулей правки, которые прогон не исполнил (unreached) и которых ничто не зовёт;
// модули, которые зовут по именам из данных (extByData), – без проверки. У модуля формы – неэкспортные (extFormUsed).
func (ix *impIx) extDead(unreached []Proc) []any {
	out := []any{}
	n := 0
	byData := map[string]bool{}
	for _, p := range unreached {
		md := impModule(ix.before, p.Path)
		if md.mk != "common" && md.mk != "form" || n >= extDeadMax {
			continue
		}
		var self *impProc
		for _, q := range ix.procs(p.Path, "after") {
			if py.Lower(q.Name) == py.Lower(p.Name) {
				self = q
				break
			}
		}
		if self == nil || extDeadHas(ix.procs(p.Path, "before"), self.Name) {
			continue // процедура была и до правки
		}
		n++
		if md.mk == "form" {
			if !self.Export && !ix.extFormUsed(p.Path, self) {
				out = append(out, ImpShort(p.Path, nil)+"."+self.Name)
			}
			continue
		}
		if ix.extMentioned(p.Path, self) {
			continue
		}
		data, ok := byData[p.Path]
		if !ok {
			data = ix.extByData(p.Path) || ix.extByText(p.Path)
			byData[p.Path] = data
		}
		if !data {
			out = append(out, ImpShort(p.Path, nil)+"."+self.Name)
		}
	}
	return out
}

// extByData – общий модуль зовут по именам из данных базы (пользовательские функции, настройки обработчиков): из его
// прежних экспортных процедур (первые extDeadSample, их не меньше двух) нигде не названо больше половины – у такого
// модуля новая процедура без вызова не находка.
func (ix *impIx) extByData(path string) bool {
	before := ix.procs(path, "before")
	var sample []*impProc
	for _, q := range ix.procs(path, "after") {
		if q.Export && extDeadHas(before, q.Name) && len(sample) < extDeadSample {
			sample = append(sample, q)
		}
	}
	if len(sample) < 2 {
		return false
	}
	silent := 0
	for _, q := range sample {
		if !ix.extMentioned(path, q) {
			silent++
		}
	}
	return 2*silent > len(sample)
}

// extByText – общий модуль чужой код по имени не называет или называет только текстом алгоритма в строке
// («Результат = Модуль.Функция(» – для Выполнить/Вычислить): его процедуры зовут по данным (состав подсистемы,
// алгоритмы в справочнике) – новая процедура без вызова не находка. Строка «Модуль» или «Модуль.Процедура» без
// скобки (регистрация обработчика обновления) и вызов в коде – обычное обращение. Поиск обрезан – обращение есть.
func (ix *impIx) extByText(path string) bool {
	name := impModule(ix.before, path).name
	mod := py.Lower(name)
	cut := ix.cut.Load()
	hits := ix.find(name, []string{"cf/**/*.bsl", "cfe/**/*.bsl"})
	if ix.cut.Load() != cut {
		return false
	}
	own := strings.TrimSuffix(path, "/Ext/Module.bsl")
	for _, h := range hits {
		if strings.HasPrefix(h.File, own+"/") {
			continue
		}
		l := extCode(py.Lower(h.Text))
		if strings.HasPrefix(py.LStrip(l), "//") || !extWord(l, mod) {
			continue
		}
		if !extOnlyText(l, mod) {
			return false
		}
	}
	return true
}

// extOnlyText – каждое имя модуля mod в строке l – в строковом литерале перед «.Процедура(».
func extOnlyText(l, mod string) bool {
	for i := 0; ; {
		j := strings.Index(l[i:], mod)
		if j < 0 {
			return true
		}
		a, b := i+j, i+j+len(mod)
		i = b
		before, _ := utf8.DecodeLastRuneInString(l[:a])
		after, _ := utf8.DecodeRuneInString(l[b:])
		if a > 0 && py.IsWord(before) || b < len(l) && py.IsWord(after) {
			continue
		}
		if strings.Count(l[:a], "\"")%2 == 0 || !strings.HasPrefix(l[b:], ".") {
			return false
		}
		k := b + 1
		for k < len(l) {
			r, n := utf8.DecodeRuneInString(l[k:])
			if !py.IsWord(r) {
				break
			}
			k += n
		}
		if k == b+1 || !strings.HasPrefix(strings.TrimLeftFunc(l[k:], py.IsSpace), "(") {
			return false
		}
	}
}

func extDeadHas(procs []*impProc, name string) bool {
	low := py.Lower(name)
	for _, q := range procs {
		if py.Lower(q.Name) == low {
			return true
		}
	}
	return false
}

// extMentioned – процедуру self модуля path зовут вне её самой: в модулях правки после неё (не комментарий и не
// препроцессор) или в остальной конфигурации – в коде и метаданных (поиск по коду графа; модули правки – только после
// неё). В своём модуле и у глобального – имя словом; в чужом – так, как платформа зовёт процедуру общего модуля
// (extCalled).
func (ix *impIx) extMentioned(path string, self *impProc) bool {
	low := py.Lower(self.Name)
	mod := py.Lower(impModule(ix.before, path).name)
	commons := py.NewDict[string, string]()
	global := false
	if c, err := ValCatalog(ix); err == nil && c != nil { // без каталога – любой «X.Процедура» зовёт её
		if c.Common != nil {
			commons = c.Common
		}
		if c.Global != nil {
			for _, m := range c.Global.Values() {
				global = global || py.Lower(m) == mod
			}
		}
	}
	called := func(f, l string) bool {
		l = extCode(l)
		if f == path || global {
			return extWord(l, low)
		}
		return extCalled(l, low, mod, commons)
	}
	edited := map[string]bool{}
	for _, f := range ix.edited.Keys() {
		edited[f] = true
		for i, ln := range strings.Split(ix.text(f, "after"), "\n") {
			if f == path && self.Line <= i+1 && i+1 <= self.End {
				continue
			}
			// комментарий и препроцессор («#Область ПерейтиНаВерсию_...») – не вызов
			if l := py.LStrip(py.Lower(ln)); !strings.HasPrefix(l, "//") && !strings.HasPrefix(l, "#") && called(f, l) {
				return true
			}
		}
	}
	for _, h := range ix.find(self.Name, extDeadGlobs) {
		if l := py.LStrip(py.Lower(h.Text)); !edited[h.File] && !strings.HasPrefix(l, "//") && called(h.File, l) {
			return true
		}
	}
	return false
}

// extCode – строка без комментария в конце («//» вне строкового литерала).
func extCode(l string) string {
	in := false
	for i := 0; i+1 < len(l); i++ {
		switch {
		case l[i] == '"':
			in = !in
		case !in && l[i] == '/' && l[i+1] == '/':
			return l[:i]
		}
	}
	return l
}

// extCalled – строка l чужого модуля (или метаданных) зовёт процедуру w общего модуля mod: «Модуль.Процедура» (в коде,
// строке «Модуль.Процедура» обработчика обновления, метаданных «CommonModule.Модуль.Процедура»), вызов через переменную
// с модулем «Переменная.Процедура(» (ОбщийМодуль("Имя")) или имя строкой в ОписаниеОповещения. Не вызов: имя без модуля
// (своя процедура вызывающего), «ДругойОбщийМодуль.Процедура», «Справочники.Имя.Процедура», поле «Структура.Имя» и
// ключ структуры строкой – имена пользовательских функций часты (ЭтоФизическоеЛицо).
func extCalled(l, w, mod string, commons *py.Dict[string, string]) bool {
	for i := 0; ; {
		j := strings.Index(l[i:], w)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(w)
		i = b
		before, _ := utf8.DecodeLastRuneInString(l[:a])
		after, _ := utf8.DecodeRuneInString(l[b:])
		if a > 0 && py.IsWord(before) || b < len(l) && py.IsWord(after) {
			continue
		}
		inStr := strings.Count(l[:a], "\"")%2 == 1
		q := strings.TrimRightFunc(l[:a], py.IsSpace)
		if !strings.HasSuffix(q, ".") {
			// имя строкой – обработчик оповещения: Новый ОписаниеОповещения("Процедура", Модуль)
			if inStr && strings.HasSuffix(q, "\"") && strings.HasPrefix(l[b:], "\"") &&
				(strings.Contains(l, "описаниеоповещения") || strings.Contains(l, "notifydescription")) {
				return true
			}
			continue // без модуля – своя процедура вызывающего
		}
		q = strings.TrimRightFunc(q[:len(q)-1], py.IsSpace)
		k := len(q)
		for k > 0 {
			r, n := utf8.DecodeLastRuneInString(q[:k])
			if !py.IsWord(r) {
				break
			}
			k -= n
		}
		x := q[k:]
		if x == mod {
			return true
		}
		chain := strings.HasSuffix(strings.TrimRightFunc(q[:k], py.IsSpace), ".")
		if x != "" && !chain && !commons.Has(x) && strings.HasPrefix(strings.TrimLeftFunc(l[b:], py.IsSpace), "(") {
			return true // модуль в переменной
		}
	}
}

// extWord – w в s словом: по краям – не буква, не цифра и не «_».
func extWord(s, w string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(w)
		before, _ := utf8.DecodeLastRuneInString(s[:a])
		after, _ := utf8.DecodeRuneInString(s[b:])
		if (a == 0 || !py.IsWord(before)) && (b == len(s) || !py.IsWord(after)) {
			return true
		}
		_, n := utf8.DecodeRuneInString(s[a:])
		i = a + n
	}
}

// extFormUsed – неэкспортную процедуру self модуля формы path кто-то исполнит: её имя словом в модуле после правки (вызов,
// ОписаниеОповещения, ПодключитьОбработчикОжидания), аннотация расширения над ней, имя в XML формы (обработчик события,
// действие команды – граф и форма ветки, ix.formWords), имя строкой в модулях правки и в коде конфигурации (действие,
// которое ставит код: «Подключаемый_...» БСП). Формы в графе нет, поиск обрезан – неизвестно, считается вызванной.
func (ix *impIx) extFormUsed(path string, self *impProc) bool {
	low := py.Lower(self.Name)
	lines := strings.Split(ix.text(path, "after"), "\n")
	for i, ln := range lines {
		l := py.LStrip(py.Lower(ln))
		if self.Line <= i+1 && i+1 <= self.End || strings.HasPrefix(l, "//") || strings.HasPrefix(l, "#") {
			continue
		}
		if extWord(extCode(l), low) {
			return true
		}
	}
	for i := self.Line - 2; i >= 0 && i < len(lines); i-- { // аннотации и директивы над процедурой
		l := py.Strip(lines[i])
		if !strings.HasPrefix(l, "&") {
			break
		}
		if strings.Contains(l, "(") { // &Перед("..."), &После, &Вместо, &ИзменениеИКонтроль
			return true
		}
	}
	if ix.formWords[low] {
		return true
	}
	xml := ix.text(strings.TrimSuffix(path, "/Module.bsl")+".xml", "after")
	if xml == "" || extWord(py.Lower(xml), low) {
		return true
	}
	quoted := "\"" + low + "\""
	for _, f := range ix.edited.Keys() {
		if f != path && strings.Contains(py.Lower(ix.text(f, "after")), quoted) {
			return true
		}
	}
	cut := ix.cut.Load()
	hits := ix.find(self.Name, []string{"cf/**/*.bsl", "cfe/**/*.bsl"})
	if ix.cut.Load() != cut {
		return true
	}
	for _, h := range hits {
		if strings.Contains(py.Lower(h.Text), quoted) {
			return true
		}
	}
	return false
}
