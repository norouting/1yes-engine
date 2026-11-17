// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/source.py
//
// Package source – исходники конфигурации через инструменты продукта 1Yes: конфигурация адресуется repository_id.
//
// repository_id – идентификатор репозитория в repo-config продукта (контур TEST). Версия исходников – коммит, на
// котором собран граф метаданных: файлы читаются на нём, поэтому прототип совпадает с тем, что видят чат и SDD.
//   - templatize /template/code-search – коммит графа, список расширений, индекс функциональных опций;
//   - bsl-code-distributor /api/v1/git/file – файл выгрузки на коммите графа (в том числе из расширений);
//   - templatize /template/functional-option-values – значения функциональных опций; профиль конфигурации –
//     bsl-code-distributor /api/v1/profiles/<repository_id>;
//   - templatize /template/synonyms – синонимы объектов из графа для поиска.
//
// Кеш: $ENGINE_HOME/src/<repository_id>/<коммит>/... – формат общий с Python-исполнителем: файл на коммите не
// меняется, «нет файла» – маркер <путь>.404, производные данные коммита – _<имя>.json (json.dumps Python).
package source

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/py"
)

// Адреса и кеш – из config (ENGINE_TEMPLATIZE_URL, ENGINE_DISTRIBUTOR_URL, ENGINE_SRC_CACHE).
var (
	CacheDir    = config.SrcCache
	Templatize  = config.TemplatizeURL
	Distributor = config.DistributorURL
)

const (
	Page    = 500 // строк за страницу поиска по коду – потолок ручки
	Workers = 8   // параллельных запросов к сервисам
)

// pair – элемент упорядоченной таблицы.
type pair struct{ k, v string }

func dictOf(ps ...pair) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for _, p := range ps {
		d.Set(p.k, p.v)
	}
	return d
}

// TypeDirs – тип метаданных → папка выгрузки.
var TypeDirs = dictOf(
	pair{"Document", "Documents"}, pair{"Catalog", "Catalogs"}, pair{"DataProcessor", "DataProcessors"},
	pair{"Report", "Reports"}, pair{"InformationRegister", "InformationRegisters"},
	pair{"AccumulationRegister", "AccumulationRegisters"}, pair{"AccountingRegister", "AccountingRegisters"},
	pair{"CalculationRegister", "CalculationRegisters"}, pair{"ChartOfCharacteristicTypes", "ChartsOfCharacteristicTypes"},
	pair{"ChartOfAccounts", "ChartsOfAccounts"}, pair{"ChartOfCalculationTypes", "ChartsOfCalculationTypes"},
	pair{"BusinessProcess", "BusinessProcesses"}, pair{"Task", "Tasks"}, pair{"ExchangePlan", "ExchangePlans"},
	pair{"Enum", "Enums"}, pair{"DocumentJournal", "DocumentJournals"}, pair{"CommonForm", "CommonForms"},
)

// RuTypes – русские имена типов → английские.
var RuTypes = dictOf(
	pair{"Документ", "Document"}, pair{"Справочник", "Catalog"}, pair{"Обработка", "DataProcessor"},
	pair{"Отчет", "Report"}, pair{"РегистрСведений", "InformationRegister"},
	pair{"РегистрНакопления", "AccumulationRegister"}, pair{"РегистрБухгалтерии", "AccountingRegister"},
	pair{"РегистрРасчета", "CalculationRegister"}, pair{"ПланВидовХарактеристик", "ChartOfCharacteristicTypes"},
	pair{"ПланСчетов", "ChartOfAccounts"}, pair{"ПланВидовРасчета", "ChartOfCalculationTypes"},
	pair{"БизнесПроцесс", "BusinessProcess"}, pair{"Задача", "Task"}, pair{"ПланОбмена", "ExchangePlan"},
	pair{"Перечисление", "Enum"}, pair{"ЖурналДокументов", "DocumentJournal"}, pair{"ОбщаяФорма", "CommonForm"},
)

// FOSources – источник значения функциональной опции → как его назвать в отчёте.
var FOSources = dictOf(pair{"infobase", "снимок инфобазы"}, pair{"profile", "профиль конфигурации"})

// ExtDirs – состав конфигурации и расширения (ChildObjects Configuration.xml, Repo.InComposition): тег объекта →
// папка выгрузки.
var ExtDirs = func() *py.Dict[string, string] {
	d := TypeDirs.Copy()
	for _, p := range []pair{{"CommonModule", "CommonModules"}, {"CommonPicture", "CommonPictures"},
		{"CommonTemplate", "CommonTemplates"}, {"DefinedType", "DefinedTypes"}, {"Constant", "Constants"},
		{"Subsystem", "Subsystems"}, {"StyleItem", "StyleItems"}, {"SessionParameter", "SessionParameters"},
		{"FunctionalOption", "FunctionalOptions"}, {"Role", "Roles"}, {"Language", "Languages"}} {
		d.Set(p.k, p.v)
	}
	return d
}()

// CheckDirs – только Go (engine check): виды с модулем объекта, которых нет в TypeDirs и ExtDirs (порт их модулей не
// читает), – тип → папка и вид единственного модуля: критерий отбора и хранилище настроек – менеджер (и формы),
// последовательность – набор записей.
var CheckDirs = map[string][2]string{"FilterCriterion": {"FilterCriteria", "manager"},
	"SettingsStorage": {"SettingsStorages", "manager"}, "Sequence": {"Sequences", "recordset"}}

var extKnown = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range ExtDirs.Values() {
		m[py.Lower(d)] = true
	}
	return m
}()

// SourceError – ошибка исходников (RuntimeError Python): текст – как в Python.
type SourceError struct{ Msg string }

func (e *SourceError) Error() string { return e.Msg }

// PyType – имя класса исключения Python.
func (e *SourceError) PyType() string { return "SourceError" }

func srcErr(format string, args ...any) error { return &SourceError{Msg: fmt.Sprintf(format, args...)} }

// ответ bsl-code-distributor «файла на коммите нет» (400, текст git): «does not exist in» – пути нет; «exists on disk,
// but not in» – файл есть в рабочей копии сервиса, но не на коммите графа; «git exit 128; fatal: path '» – текст git,
// обрезанный сервисом до 200 знаков на длинном пути
var noFile = [][]byte{[]byte("does not exist"), []byte("exists on disk, but not in"),
	[]byte("git exit 128; fatal: path '")}

// Failures – сбои связи с сервисами исходников в процессе (нет соединения, ответ 5xx): производные кеши исполнения,
// собранные после сбоя, не сохраняются.
var Failures atomic.Int64

var tmpSeq atomic.Int64

// WriteAtomic – файл кеша целиком или никак: запись во временный файл рядом и переименование (права – от umask, как
// у остального кеша).
func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return osErr(err)
	}
	tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.%d.%d.tmp", filepath.Base(path), os.Getpid(),
		tmpSeq.Add(1)))
	defer os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return osErr(err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return osErr(err)
	}
	if err := f.Close(); err != nil {
		return osErr(err)
	}
	return osErr(os.Rename(tmp, path))
}

// CommonForm – имя общей формы, если форма объекта – общая форма конфигурации («ОбщаяФорма.Имя» / «CommonForm.Имя»):
// её открывает объект, у которого она основная; "" – нет (None). Однозначно: имя общей формы Python не бывает пустым, а
// форма None и "" на входе для него одно и то же (form or "").
func CommonForm(form string) string {
	head, rest, _ := strings.Cut(form, ".")
	if (head == "ОбщаяФорма" || head == "CommonForm") && rest != "" {
		return rest
	}
	return ""
}

// ParseObject – «Документ.Имя» | «Document.Имя» | «Document.Имя.Form.Форма» → тип, имя, форма: nil – формы нет (None),
// указатель на "" – пустое имя («Документ.Имя.», «Документ.Имя.Форма.»). Методы Repo принимают форму строкой, где ""
// – None: вызывающие в Python сводят оба случая через «or» и «not form».
func ParseObject(ref string) (t, name string, form *string, err error) {
	parts := strings.Split(ref, ".")
	if len(parts) < 2 {
		return "", "", nil, srcErr("ожидается Тип.Имя, получено: %s", ref)
	}
	t = parts[0]
	if en, ok := RuTypes.Get(t); ok {
		t = en
	}
	if !TypeDirs.Has(t) {
		return "", "", nil, srcErr("неизвестный тип метаданных: %s", parts[0])
	}
	switch {
	case len(parts) >= 4 && (parts[2] == "Form" || parts[2] == "Форма"):
		form = &parts[3]
	case len(parts) == 3:
		form = &parts[2]
	}
	return t, parts[1], form, nil
}

// ---------- имена и поиск ----------

func isUp(r rune) bool  { return r >= 'А' && r <= 'Я' || r == 'Ё' || r >= 'A' && r <= 'Z' }
func isLow(r rune) bool { return r >= 'а' && r <= 'я' || r == 'ё' || r >= 'a' && r <= 'z' }

// Humanize – имя 1С → синоним так, как его строит платформа: «СуммаВключаяНДС» → «Сумма включая НДС». Префикс
// доработок (строчные буквы и «_») отбрасывается; слова – заглавные подряд (кроме последней перед строчной), заглавная
// со строчными, строчные, цифры.
func Humanize(name string) string {
	rs := []rune(name)
	i := 0
	for i < len(rs) && isLow(rs[i]) {
		i++
	}
	if i > 0 && i < len(rs) && rs[i] == '_' {
		rs = rs[i+1:]
	}
	var words []string
	allUp := []bool{}
	for i := 0; i < len(rs); {
		run := func(f func(rune) bool, from int) int {
			j := from
			for j < len(rs) && f(rs[j]) {
				j++
			}
			return j
		}
		var end int
		up := false
		switch r := rs[i]; {
		case isUp(r):
			k := run(isUp, i)
			switch {
			case k >= len(rs) || !isLow(rs[k]):
				end, up = k, true
			case k-i >= 2:
				end, up = k-1, true
			default:
				end = run(isLow, i+1)
			}
		case isLow(r):
			end = run(isLow, i)
		case py.IsDigit(r):
			end = run(py.IsDigit, i)
		default:
			i++
			continue
		}
		words = append(words, string(rs[i:end]))
		allUp = append(allUp, up)
		i = end
	}
	if len(words) == 0 {
		return string(rs)
	}
	for i, w := range words {
		if i > 0 && !(allUp[i] && py.Len(w) > 1) {
			words[i] = py.Lower(w)
		}
	}
	return strings.Join(words, " ")
}

// Norm – _norm снаружи (viz: поиск регламентных заданий по словам).
func Norm(s string) string { return norm(s) }

// norm – _norm: нижний регистр, ё → е, всё, кроме [а-яёa-z0-9 ], – пробел.
func norm(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	put := func(r rune) {
		switch {
		case r == 'ё':
			b.WriteRune('е')
		case isLow(r) || r >= '0' && r <= '9' || r == ' ':
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	// lower() по символу: латиница и кириллица – сразу, прочее – py.Lower (контекст важен только у Σ, а она и в
	// «σ», и в «ς» даёт пробел)
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z' || r >= 'А' && r <= 'Я':
			put(r + 32)
		case r == 'Ё':
			put('ё')
		case r < utf8.RuneSelf || r >= 'а' && r <= 'я' || r == 'ё':
			put(r)
		default:
			for _, x := range py.Lower(string(r)) {
				put(x)
			}
		}
	}
	return b.String()
}

// Object – объект метаданных: тип и имя.
type Object struct{ Type, Name string }

// FindObjects – поиск объектов по словам запроса в имени и синониме из графа (с разбивкой имени на слова); types –
// только эти типы (пусто – все), limit – сколько вернуть.
func FindObjects(r *Repo, query string, types []string, limit int) ([]Object, error) {
	var q []string
	for _, w := range strings.Fields(norm(query)) {
		if py.Len(w) > 1 {
			q = append(q, w)
		}
	}
	synonyms, err := r.Synonyms()
	if err != nil {
		return nil, err
	}
	objs, err := r.Objects()
	if err != nil {
		return nil, err
	}
	type scored struct {
		score float64
		o     Object
	}
	var out []scored
	for _, o := range objs {
		if len(types) > 0 && !slices.Contains(types, o.Type) {
			continue
		}
		syn, _ := synonyms.Get(o)
		hay := norm(Humanize(o.Name) + " " + o.Name + " " + syn)
		hits, stems := 0, 0
		for _, w := range q {
			if strings.Contains(hay, w) {
				hits++
			}
			if py.Len(w) > 4 && strings.Contains(hay, py.Slice(w, 0, 5)) {
				stems++
			}
		}
		if hits > 0 || stems > 0 {
			out = append(out, scored{float64(hits*2+stems) - float64(py.Len(hay))/400, o})
		}
	}
	// sort(reverse=True) по (оценка, тип, имя)
	slices.SortStableFunc(out, func(a, b scored) int {
		switch {
		case a.score != b.score:
			if a.score > b.score {
				return -1
			}
			return 1
		case a.o.Type != b.o.Type:
			return -strings.Compare(a.o.Type, b.o.Type)
		}
		return -strings.Compare(a.o.Name, b.o.Name)
	})
	n := limit // scored[:limit]: отрицательный – без последних
	if n < 0 {
		n = max(0, len(out)+n)
	}
	res := []Object{}
	for _, s := range out[:min(n, len(out))] {
		res = append(res, s.o)
	}
	return res, nil
}

// ---------- разбор текста (регулярки модуля – честным разбором) ----------

// tagPairs – re.findall(r"<(\w+)>([^<]+)</\1>", text).
func tagPairs(text string) [][2]string {
	var out [][2]string
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '<')
		if j < 0 {
			break
		}
		at := i + j
		k := at + 1
		for k < len(text) {
			r, n := rune(text[k]), 1
			if r >= 0x80 {
				r, n = decodeRune(text[k:])
			}
			if !py.IsWord(r) {
				break
			}
			k += n
		}
		name := text[at+1 : k]
		if name != "" && k < len(text) && text[k] == '>' {
			v := k + 1
			e := v
			for e < len(text) && text[e] != '<' {
				e++
			}
			closing := "</" + name + ">"
			if e > v && strings.HasPrefix(text[e:], closing) {
				out = append(out, [2]string{name, text[v:e]})
				i = e + len(closing)
				continue
			}
		}
		i = at + 1
	}
	return out
}

// tagTexts – re.findall(open + "([^<]+)" + close, text) (plus=false – «[^<]*»); first – только первое (re.search).
func tagTexts(text, open, close string, plus, first bool) []string {
	var out []string
	for i := 0; i <= len(text); {
		j := strings.Index(text[i:], open)
		if j < 0 {
			break
		}
		v := i + j + len(open)
		e := v
		for e < len(text) && text[e] != '<' {
			e++
		}
		if (!plus || e > v) && strings.HasPrefix(text[e:], close) {
			out = append(out, text[v:e])
			if first {
				return out
			}
			i = e + len(close)
			continue
		}
		i += j + 1
	}
	return out
}

// tagText – первое совпадение tagTexts: значение и было ли.
func tagText(text, open, close string, plus bool) (string, bool) {
	if v := tagTexts(text, open, close, plus, true); len(v) > 0 {
		return v[0], true
	}
	return "", false
}

// v8Types – re.findall(r"<v8:Type[^>]*>([^<]+)</v8:Type>", text): с атрибутами у открывающего тега.
func v8Types(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], "<v8:Type")
		if j < 0 {
			break
		}
		at := i + j
		k := at + len("<v8:Type")
		for k < len(text) && text[k] != '>' {
			k++
		}
		if k < len(text) {
			v := k + 1
			e := v
			for e < len(text) && text[e] != '<' {
				e++
			}
			if e > v && strings.HasPrefix(text[e:], "</v8:Type>") {
				out = append(out, text[v:e])
				i = e + len("</v8:Type>")
				continue
			}
		}
		i = at + 1
	}
	return out
}

// isWordName – re.fullmatch(r"\w+", name).
func isWordName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !py.IsWord(r) {
			return false
		}
	}
	return true
}

// afterChildObjects – text.split("<ChildObjects>", 1)[-1].
func afterChildObjects(text string) string {
	if _, rest, ok := strings.Cut(text, "<ChildObjects>"); ok {
		return rest
	}
	return text
}

// rsplitLast – s.rsplit("/", 1)[-1].
func rsplitLast(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }
