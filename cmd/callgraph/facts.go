// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Факты процедур, цели и библиотеки для сводки по замыканию графа вызовов (обход – graph.go; не порт Python: замена
// анализа регистров флота bsl-ls, function-registers-analysis). Флот строил трейс точки входа и собирал по всем его узлам чтения и записи регистров,
// создание документов и обработки на пути бизнес-логики; граф пишет из этого рёбра Procedure READS_FROM | WRITES_TO
// регистр, CREATES_DOCUMENT документ, USES_REFERENCE обработка. Здесь то же без трейса: факты каждой процедуры –
// разбором исполнителя, сводка – обходом графа вызовов с теми же границами, что у трейса: глубина и предел узлов
// (MAX_NODES = min(10000, глубина·100)), остановка у модулей STOP и пар CONDITIONAL_STOP, «бизнес-логика» по спискам
// библиотек (ответ jsontree /api/subsystems/libs) – только для обработок и остановок.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// regKind – вид регистра: каталог выгрузки, метка графа, коллекция менеджеров и таблица запроса (по-русски и
// по-английски, в нижнем регистре).
type regKind struct {
	dir, label        string
	managers, queries [2]string
}

var regKinds = []regKind{
	{"AccumulationRegisters", "AccumulationRegister", [2]string{"регистрынакопления", "accumulationregisters"},
		[2]string{"регистрнакопления", "accumulationregister"}},
	{"InformationRegisters", "InformationRegister", [2]string{"регистрысведений", "informationregisters"},
		[2]string{"регистрсведений", "informationregister"}},
	{"AccountingRegisters", "AccountingRegister", [2]string{"регистрыбухгалтерии", "accountingregisters"},
		[2]string{"регистрбухгалтерии", "accountingregister"}},
	{"CalculationRegisters", "CalculationRegister", [2]string{"регистрырасчета", "calculationregisters"},
		[2]string{"регистррасчета", "calculationregister"}},
}

// Методы менеджера регистра, которые читают данные; методы набора и менеджера записи: пишут и читают.
var (
	managerReads = set("выбрать", "select", "выбратьпорегистратору", "selectbyrecorder", "получить", "get",
		"получитьпоследнее", "getlast", "получитьпервое", "getfirst", "срезпоследних", "slicelast", "срезпервых",
		"slicefirst", "остатки", "balance", "обороты", "turnovers", "остаткииобороты", "balanceandturnovers",
		"движенияссубконто", "recordswithextdimensions")
	recordCreate = set("создатьнаборзаписей", "createrecordset", "создатьменеджерзаписи", "createrecordmanager")
	recordWrites = set("записать", "write", "добавить", "add", "удалить", "delete", "загрузить", "load")
	recordReads  = set("прочитать", "read")
	// ОбновлениеИнформационнойБазы.ЗаписатьДанные(Набор) и т.п. – запись набора, переданного аргументом
	writeHelpers = set("записатьданные", "записатьнаборзаписей", "записатьобъект")
)

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// metaNames – имена объектов выгрузки (src/cf и расширения src/cfe/*) по видам: имя в нижнем регистре → как в
// метаданных.
type metaNames struct {
	reg     []map[string]string // по regKinds
	docs    map[string]string
	reports map[string]string
}

func loadMetaNames(root string) *metaNames {
	md := &metaNames{docs: map[string]string{}, reports: map[string]string{}}
	tops := []string{filepath.Join(root, "src", "cf")}
	if exts, err := os.ReadDir(filepath.Join(root, "src", "cfe")); err == nil {
		for _, e := range exts {
			if e.IsDir() {
				tops = append(tops, filepath.Join(root, "src", "cfe", e.Name()))
			}
		}
	}
	names := func(dir string, into map[string]string) {
		for _, top := range tops {
			es, err := os.ReadDir(filepath.Join(top, dir))
			if err != nil {
				continue
			}
			for _, e := range es {
				n := strings.TrimSuffix(e.Name(), ".xml")
				if _, ok := into[py.Lower(n)]; !ok {
					into[py.Lower(n)] = n
				}
			}
		}
	}
	for _, k := range regKinds {
		m := map[string]string{}
		names(k.dir, m)
		md.reg = append(md.reg, m)
	}
	names("Documents", md.docs)
	names("Reports", md.reports)
	return md
}

// fact – ребро от процедуры: тип связи, метка и имя узла назначения.
func fact(rel, label, name string) string { return rel + "\t" + label + "\t" + name }

// procFacts – факты одной процедуры: чтение регистра (менеджер: Выбрать, СрезПоследних...; таблица запроса в
// строке: РегистрСведений.Имя; набор или менеджер записи: Прочитать), запись (набор или менеджер записи: Записать,
// Добавить, ЗаписатьДанные(Набор); Движения.Имя), создание документа (Документы.Имя.СоздатьДокумент()).
func procFacts(ast *bsl.ProcAST, md *metaNames, add func(string)) {
	type reg struct{ kind, name string }
	vars := map[string][]reg{} // переменная, которой присвоен набор или менеджер записи, движения
	// managerReg – Регистры*.Имя → вид и имя регистра
	managerReg := func(e bsl.Expr) (reg, bool) {
		m, ok := e.(*bsl.M)
		if !ok {
			return reg{}, false
		}
		n, ok := m.X.(*bsl.N)
		if !ok {
			return reg{}, false
		}
		for i, k := range regKinds {
			if n.Key == k.managers[0] || n.Key == k.managers[1] {
				if name, ok := md.reg[i][m.Key]; ok {
					return reg{k.label, name}, true
				}
			}
		}
		return reg{}, false
	}
	// movements – [Объект.]Движения.Имя → регистр любого вида с этим именем
	movements := func(e bsl.Expr) (reg, bool) {
		m, ok := e.(*bsl.M)
		if !ok {
			return reg{}, false
		}
		switch x := m.X.(type) {
		case *bsl.N:
			ok = x.Key == "движения" || x.Key == "registerrecords"
		case *bsl.M:
			ok = x.Key == "движения" || x.Key == "registerrecords"
		default:
			ok = false
		}
		if !ok {
			return reg{}, false
		}
		for i, k := range regKinds {
			if name, ok := md.reg[i][m.Key]; ok {
				return reg{k.label, name}, true
			}
		}
		return reg{}, false
	}
	// records – выражение-набор: создание набора или менеджера записи, Движения.Имя, переменная с ними
	records := func(e bsl.Expr) []reg {
		switch x := e.(type) {
		case *bsl.N:
			return vars[x.Key]
		case *bsl.F:
			if m, ok := x.Fn.(*bsl.M); ok && recordCreate[m.Key] {
				if r, ok := managerReg(m.X); ok {
					return []reg{r}
				}
			}
		case *bsl.M:
			if r, ok := movements(x); ok {
				return []reg{r}
			}
			// Набор.Записи.Добавить()
			if x.Key == "записи" || x.Key == "records" {
				if n, ok := x.X.(*bsl.N); ok {
					return vars[n.Key]
				}
			}
		}
		return nil
	}
	// проход 1: переменные-наборы
	walk(ast.Body, func(e bsl.Expr, _ int, s *bsl.Set) {
		if s == nil || e != s.Value {
			return
		}
		if v, ok := s.Target.(*bsl.N); ok {
			if rs := records(e); len(rs) > 0 {
				vars[v.Key] = append(vars[v.Key], rs...)
			}
		}
	})
	// проход 2: факты
	walk(ast.Body, func(e bsl.Expr, _ int, _ *bsl.Set) {
		switch x := e.(type) {
		case *bsl.C:
			if text, ok := x.V.(string); ok {
				queryTables(text, md, add)
			}
		case *bsl.M:
			if r, ok := movements(x); ok {
				add(fact("WRITES_TO", r.kind, r.name))
			}
		case *bsl.F:
			m, ok := x.Fn.(*bsl.M)
			if !ok {
				return
			}
			if r, ok := managerReg(m.X); ok && managerReads[m.Key] {
				add(fact("READS_FROM", r.kind, r.name))
			}
			if recordWrites[m.Key] || recordReads[m.Key] {
				rel := "WRITES_TO"
				if recordReads[m.Key] {
					rel = "READS_FROM"
				}
				for _, r := range records(m.X) {
					add(fact(rel, r.kind, r.name))
				}
			}
			if writeHelpers[m.Key] {
				for _, a := range x.Args {
					if a == nil {
						continue
					}
					for _, r := range records(a) {
						add(fact("WRITES_TO", r.kind, r.name))
					}
				}
			}
			if (m.Key == "создатьдокумент" || m.Key == "createdocument") && len(x.Args) == 0 {
				if d, ok := m.X.(*bsl.M); ok {
					if n, ok := d.X.(*bsl.N); ok && (n.Key == "документы" || n.Key == "documents") {
						if name, ok := md.docs[d.Key]; ok {
							add(fact("CREATES_DOCUMENT", "Document", name))
						}
					}
				}
			}
		}
	})
}

// reportRefs – отчёты, к которым обращается процедура: Отчеты.Имя и Метаданные.Отчеты.Имя, имя – отчёт выгрузки
// (замена поиска флота report-search: регулярка «Отчеты.Имя.» по целому файлу, вместе с комментариями).
func reportRefs(ast *bsl.ProcAST, md *metaNames, add func(string)) {
	walk(ast.Body, func(e bsl.Expr, _ int, _ *bsl.Set) {
		m, ok := e.(*bsl.M)
		if !ok {
			return
		}
		var coll string
		switch x := m.X.(type) {
		case *bsl.N:
			coll = x.Key
		case *bsl.M:
			coll = x.Key
		}
		if coll != "отчеты" && coll != "reports" {
			return
		}
		if name, ok := md.reports[m.Key]; ok {
			add(name)
		}
	})
}

// Свойства команды печати БСП, которые идут в факты: связь факта.
var printProps = map[string]string{
	"менеджерпечати": "PRINT_MANAGER", "printmanager": "PRINT_MANAGER",
	"идентификатор": "PRINT_ID", "id": "PRINT_ID",
	"представление": "PRINT_OPTION", "presentation": "PRINT_OPTION",
	"обработчик": "PRINT_HANDLER", "handler": "PRINT_HANDLER",
}

// printColl – имя коллекции команд печати: КомандыПечати, КоллекцияКомандПечати...
func printColl(e bsl.Expr) bool {
	n, ok := e.(*bsl.N)
	return ok && (strings.Contains(n.Key, "командыпечати") || strings.Contains(n.Key, "командпечати") ||
		strings.Contains(n.Key, "printcommands"))
}

// eachLoops – f для каждого цикла Для Каждого блока, вложенные – тоже.
func eachLoops(b bsl.Block, f func(*bsl.Each)) {
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.If:
			for _, br := range x.Branches {
				eachLoops(br.Body, f)
			}
			eachLoops(x.Else, f)
		case *bsl.Each:
			f(x)
			eachLoops(x.Body, f)
		case *bsl.For:
			eachLoops(x.Body, f)
		case *bsl.While:
			eachLoops(x.Body, f)
		case *bsl.Try:
			eachLoops(x.Body, f)
			eachLoops(x.Except, f)
		}
	}
}

// printFacts – команды печати процедуры (замена анализа флота print-commands-analysis: тот строил дерево вызовов от
// ДобавитьКомандыПечати и искал регулярками по целым файлам дерева, отчего у объекта оказывались команды
// создания на основании, заметок и представления БСП). Команда – переменная, которой присвоено
// <коллекция команд печати>.Добавить() или .Найти(...), переменная цикла по такой коллекции, или та, у которой в
// процедуре задан МенеджерПечати (помощник получил команду параметром); факты – её свойства строкой:
// МенеджерПечати, Идентификатор, Представление (у НСтр – часть ru), Обработчик. Метка факта – «-»: это не узел
// графа, а значение.
func printFacts(ast *bsl.ProcAST, add func(string)) {
	cmds := map[string]bool{}
	eachLoops(ast.Body, func(x *bsl.Each) {
		if printColl(x.Coll) {
			cmds[py.Lower(x.Var)] = true
		}
	})
	walk(ast.Body, func(e bsl.Expr, _ int, s *bsl.Set) {
		if s == nil || e != s.Value {
			return
		}
		switch t := s.Target.(type) {
		case *bsl.N:
			if f, ok := e.(*bsl.F); ok {
				if m, ok := f.Fn.(*bsl.M); ok && printColl(m.X) && (len(f.Args) == 0 && (m.Key == "добавить" ||
					m.Key == "add") || m.Key == "найти" || m.Key == "find") {
					cmds[t.Key] = true
				}
			}
		case *bsl.M:
			if n, ok := t.X.(*bsl.N); ok && printProps[t.Key] == "PRINT_MANAGER" {
				cmds[n.Key] = true
			}
		}
	})
	if len(cmds) == 0 {
		return
	}
	walk(ast.Body, func(e bsl.Expr, _ int, s *bsl.Set) {
		if s == nil || e != s.Value {
			return
		}
		m, ok := s.Target.(*bsl.M)
		if !ok || printProps[m.Key] == "" {
			return
		}
		if n, ok := m.X.(*bsl.N); !ok || !cmds[n.Key] {
			return
		}
		v, ok := str(e)
		if !ok && printProps[m.Key] == "PRINT_OPTION" {
			v, ok = nstrRu(e)
		}
		if v = strings.Join(strings.Fields(v), " "); ok && v != "" {
			add(fact(printProps[m.Key], "-", v))
		}
	})
}

// nstrRu – НСтр("ru = 'Текст'; en = '...'") → Текст: часть ru, нет её – первая.
func nstrRu(e bsl.Expr) (string, bool) {
	f, ok := e.(*bsl.F)
	if !ok || len(f.Args) == 0 {
		return "", false
	}
	if n, ok := f.Fn.(*bsl.N); !ok || (n.Key != "нстр" && n.Key != "nstr") {
		return "", false
	}
	text, ok := str(f.Args[0])
	if !ok {
		return "", false
	}
	first, found := "", false
	rs := []rune(text)
	for i := 0; i < len(rs); {
		eq := i
		for eq < len(rs) && rs[eq] != '=' {
			eq++
		}
		if eq == len(rs) {
			break
		}
		lang := py.Lower(strings.Trim(string(rs[i:eq]), " \t\r\n;"))
		j := eq + 1
		for j < len(rs) && py.IsSpace(rs[j]) {
			j++
		}
		if j == len(rs) || (rs[j] != '\'' && rs[j] != '"') {
			break
		}
		q := rs[j]
		var b strings.Builder
		for j++; j < len(rs); j++ {
			if rs[j] == q {
				if j+1 < len(rs) && rs[j+1] == q {
					b.WriteRune(q)
					j++
					continue
				}
				break
			}
			b.WriteRune(rs[j])
		}
		if lang == "ru" {
			return b.String(), true
		}
		if !found {
			first, found = b.String(), true
		}
		i = j + 1
	}
	return first, found
}

// queryTables – таблицы регистров в тексте запроса: РегистрСведений.Имя[.Срез...] → чтение.
func queryTables(text string, md *metaNames, add func(string)) {
	low := py.Lower(text)
	for i, k := range regKinds {
		for _, q := range k.queries {
			for at := 0; ; {
				j := strings.Index(low[at:], q+".")
				if j < 0 {
					break
				}
				j += at
				at = j + len(q) + 1
				if r, _ := utf8.DecodeLastRuneInString(low[:j]); j > 0 && py.IsWord(r) {
					continue
				}
				end := at
				for end < len(low) {
					r, n := utf8.DecodeRuneInString(low[end:])
					if !py.IsWord(r) {
						break
					}
					end += n
				}
				if name, ok := md.reg[i][low[at:end]]; ok {
					add(fact("READS_FROM", k.label, name))
				}
			}
		}
	}
}

// libs – ответ jsontree /api/subsystems/libs: модули библиотек по наборам (ForceExclude, STOP и прочие – не
// бизнес-логика; STOP – ещё и без обхода вызываемых), CONDITIONAL_STOP – пары модуль → процедуры без обхода.
type libs struct {
	lib, stop map[string]bool
	cond      map[string]map[string]bool
}

func loadLibs(path string) (*libs, error) {
	l := &libs{lib: map[string]bool{}, stop: map[string]bool{}, cond: map[string]map[string]bool{}}
	if path == "" {
		return l, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Libraries []struct {
			Name          string   `json:"name"`
			CommonModules []string `json:"commonModules"`
			Pairs         []struct {
				CommonModule string   `json:"commonModule"`
				Procedures   []string `json:"procedures"`
			} `json:"pairs"`
		} `json:"libraries"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	for _, lib := range raw.Libraries {
		if lib.Name == "CONDITIONAL_STOP" {
			for _, p := range lib.Pairs {
				if l.cond[p.CommonModule] == nil {
					l.cond[p.CommonModule] = map[string]bool{}
				}
				for _, proc := range p.Procedures {
					l.cond[p.CommonModule][py.Lower(proc)] = true
				}
			}
			continue
		}
		for _, m := range lib.CommonModules {
			l.lib[m] = true
			if lib.Name == "STOP" {
				l.stop[m] = true
			}
		}
	}
	return l, nil
}

// node – процедура графа.
type node struct {
	path, name string
	start, end int
	facts      []int32
	dp         int32 // обработка, в модуле которой процедура (-1 – нет)
	lib, cfe   bool  // lib, stop, condStop – по --libs
	stop       bool
	condStop   map[string]bool
}

// target – точка входа: ключ узла графа, модуль, процедура, глубина, все узлы (include_all_nodes трейса: без
// остановок, глубина 5 у заданий, общих модулей и URLProcessing).
type target struct {
	key, path, name string
	depth           int
	all             bool
}

func loadTargets(path string) ([]target, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var ts []target
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		x := strings.Split(sc.Text(), "\t")
		if len(x) < 5 {
			continue
		}
		d, err := strconv.Atoi(x[3])
		if err != nil {
			return nil, fmt.Errorf("цель %q: глубина %q", x[0], x[3])
		}
		ts = append(ts, target{x[0], x[1], x[2], d, x[4] == "1"})
	}
	return ts, sc.Err()
}

// segments – есть ли сегмент пути в множестве («/Имя/» в пути у флота).
func segments(path string, in map[string]bool) string {
	for _, s := range strings.Split(path, "/") {
		if in[s] {
			return s
		}
	}
	return ""
}
