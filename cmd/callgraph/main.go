// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// callgraph – статический граф вызовов процедур всей конфигурации разбором BSL исполнителя (замена трейсов bsl-ls:
// точки входа наката, код регламентных заданий, рёбра регистров графа). Порта Python нет: в engine такого нет.
//
//	callgraph --root КАТАЛОГ [--out ГРАФ.tsv]                        – разбор: граф
//	callgraph --graph ГРАФ.tsv --targets ЦЕЛИ.tsv [--libs LIBS.json] [--facts ФАКТЫ.tsv [--print]] [--nodes УЗЛЫ.tsv]
//	callgraph --graph ГРАФ.tsv --callers ПРОЦЕДУРЫ.tsv [--depth N] [--out ВЫЗЫВАЮЩИЕ.tsv]
//
// (--root с --out и --targets – разбор и сразу обход.) КАТАЛОГ – выгрузка коммита, где src/cf (и src/cfe):
// ~/engine-go/src/<репо>/<коммит>/files. Вызовы – как у
// witness.calls: по имени в своём модуле, ЭтотОбъект.Имя, Модуль.Имя общего модуля, Документы.Имя.Метод модуля
// менеджера, имя без модуля – экспортная процедура глобального общего модуля; и то, что разрешает BSL LS: метод
// переменной, которой присвоен ОбщийМодуль("Имя") (byname); процедура строкой – аргумент "Имя", за которым идёт
// модуль, где она есть: Новый ОписаниеОповещения("Имя", ЭтотОбъект | Модуль), помощники БСП (..., "Имя", ЭтотОбъект),
// и ПодключитьОбработчикОжидания("Имя") (notify); метод результата функции, которая возвращает ОбщийМодуль("Имя") –
// сама или через другую такую функцию: МодульКонтракта().Метод(), М = МодульКонтракта(); М.Метод() (byfunc; так БЗК
// зовёт печать и проведение кадровых документов). Ветки #Если – все (variants); «...;КонецПроцедуры» в одной строке –
// конец процедуры, одиночный CR – перевод строки, как у платформы (splitEnds). Граф – строки через TAB:
//
//	P модуль процедура экспортная(0|1) разобрана(0|1) строка-заголовка строка-конца
//	E модуль ключ-вызывающей модуль ключ-вызываемой как(local|module|global|byname|byfunc|notify) строка
//	U модуль ключ-вызывающей метод получатель строка – «Получатель.Метод(» с методом, экспортным у какого-то
//	  модуля объекта, менеджера или формы: чей он, статика не знает
//	X модуль ключ связь(READS_FROM|WRITES_TO|CREATES_DOCUMENT) метка имя – факт тела процедуры (facts.go);
//	  команды печати: связь PRINT_MANAGER|PRINT_ID|PRINT_OPTION|PRINT_HANDLER, метка «-», имя – значение свойства
//	R модуль метка имя – объект, к которому обращается код модуля (отчёт: Отчеты.Имя), по одному на модуль
//
// Модули – по возрастанию пути, процедуры – по порядку модуля; рёбра byfunc – после всех модулей (что вернёт функция,
// известно, только когда разобраны все). Горутин – ENGINE_PROCS (нет – все ядра).
//
// --targets – точки входа (ключ узла графа, модуль, процедура, глубина, все узлы 0|1 через TAB), --libs – ответ jsontree
// /api/subsystems/libs; обход каждой цели – как у трейса (graph.go):
//
//	T ключ узлов-обхода (-1 – процедуры нет)                    – и в --facts, и в --nodes
//	F ключ связь(READS_FROM|WRITES_TO|CREATES_DOCUMENT|USES_REFERENCE) метка имя – --facts: сводка фактов замыкания
//	  (с --print – только PRINT_*: команды печати от ДобавитьКомандыПечати, без него их нет)
//	N ключ модуль процедура глубина строка-заголовка строка-конца – --nodes: узлы замыкания по порядку обхода
//
// --callers – процедуры (ключ, модуль, процедура через TAB); обратный обход до --depth:
//
//	T ключ найдено (-1 – процедуры нет)
//	C ключ модуль процедура глубина – вызывающие, ближние раньше
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
)

// managers – каталог выгрузки → имя коллекции менеджеров в коде (по-русски и по-английски).
var managers = map[string][2]string{
	"Catalogs": {"Справочники", "Catalogs"}, "Documents": {"Документы", "Documents"},
	"DocumentJournals": {"ЖурналыДокументов", "DocumentJournals"}, "Enums": {"Перечисления", "Enums"},
	"Reports": {"Отчеты", "Reports"}, "DataProcessors": {"Обработки", "DataProcessors"},
	"ChartsOfCharacteristicTypes": {"ПланыВидовХарактеристик", "ChartsOfCharacteristicTypes"},
	"ChartsOfAccounts":            {"ПланыСчетов", "ChartsOfAccounts"},
	"ChartsOfCalculationTypes":    {"ПланыВидовРасчета", "ChartsOfCalculationTypes"},
	"InformationRegisters":        {"РегистрыСведений", "InformationRegisters"},
	"AccumulationRegisters":       {"РегистрыНакопления", "AccumulationRegisters"},
	"AccountingRegisters":         {"РегистрыБухгалтерии", "AccountingRegisters"},
	"CalculationRegisters":        {"РегистрыРасчета", "CalculationRegisters"},
	"BusinessProcesses":           {"БизнесПроцессы", "BusinessProcesses"}, "Tasks": {"Задачи", "Tasks"},
	"ExchangePlans": {"ПланыОбмена", "ExchangePlans"}, "Constants": {"Константы", "Constants"},
	"SettingsStorages": {"ХранилищаНастроек", "SettingsStorages"}, "FilterCriteria": {"КритерииОтбора", "FilterCriteria"},
}

type proc struct {
	name, key      string
	export, parsed bool
	start, end     int
	facts          map[string]bool // связь\tметка\tимя
}

type module struct {
	path  string // от src/: cf/...
	procs []proc
}

// read – текст модуля; неразрывный пробел (U+00A0) – пробел: так его читают платформа и BSL LS, а разбор исполнителя
// ([ \t]*) – нет, и процедура с ним в отступе «КонецПроцедуры» поглощала следующую (ERP 2.6: 13 процедур форм).
func read(root, path string) string {
	b, err := os.ReadFile(filepath.Join(root, "src", path))
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(strings.TrimPrefix(string(b), "\uFEFF"), "\u00a0", " ")
}

// source – текст модуля для разбора (dropLabels, splitEnds, closeOpen) и вставленные в него строки.
func source(root, path string) (string, []int) {
	return closeOpen(splitEnds(dropLabels(read(root, path))))
}

// label – метка перехода «~Имя:» в начале строки или после «;» (в строке-литерале строка начинается с «|», в
// комментарии – с «//»).
var label = regexp.MustCompile(`(?m)(^|;)([ \t]*)~[\p{L}\p{N}_]+[ \t]*:`)

// dropLabels – после метки «~Имя:» разбор исполнителя ждёт «;» (conform/PYBUGS.md, метка), а платформа – сразу оператор,
// и процедура с меткой перед оператором выпадала из графа целиком вместе с вызовами (client3: 35 процедур в 18
// модулях, mfg-acc: 12 в 8). Для графа вызовов метка не нужна: она вырезается, «Перейти ~Имя» разбор пропускает сам;
// переводы строк и номера строк – исходные.
func dropLabels(text string) string {
	if !strings.Contains(text, "~") {
		return text
	}
	return label.ReplaceAllString(text, "${1}${2}")
}

// endWords – слова конца процедуры, как у разбора исполнителя.
var endWords = map[string]bool{"конецпроцедуры": true, "конецфункции": true, "endprocedure": true, "endfunction": true}

// splitEnds – «...;КонецПроцедуры» в одной строке: платформа такой конец принимает, а разбор исполнителя ищет его только
// в начале строки (conform/PYBUGS.md, _END), и процедура поглощала следующую (ЗУП КОРП 3.1.39: 2 процедуры). Перед
// словом конца после кода той же строки (не в строке-литерале и не в комментарии) – перевод строки. Одиночный CR (без
// LF следом) платформа тоже считает переводом строки, а разбор – нет: объявление после него в строке комментария
// пропадало (Розница 3.0.14: функция ПризнакиМаркировки) – CR заменяется переводом строки. ins – номера вставленных
// строк нового текста (с 1, по возрастанию); строка исходного текста (по LF) – orig.
func splitEnds(text string) (string, []int) {
	var b strings.Builder
	var ins []int
	line, inStr, last := 1, false, 0 // last – начало ещё не записанной части текста
	for p := 0; p < len(text); {
		e := len(text)
		if j := strings.IndexByte(text[p:], '\n'); j >= 0 {
			e = p + j + 1
		}
		cr := false // строка кончается одиночным CR
		if j := loneCR(text[p:e]); j >= 0 {
			e, cr = p+j+1, true
		}
		ln := text[p:e]
		if inStr && !strings.HasPrefix(strings.TrimLeft(ln, " \t"), "|") {
			inStr = false // строка-литерал продолжается только строкой «|...»
		}
		code := byte(0) // последний значащий символ строки до позиции
		for i := 0; i < len(ln); {
			c := ln[i]
			switch {
			case inStr:
				if c == '"' && i+1 < len(ln) && ln[i+1] == '"' {
					i++
				} else {
					inStr = c != '"'
				}
			case c == '"':
				inStr, code = true, c
			case c == '/' && i+1 < len(ln) && ln[i+1] == '/':
				i = len(ln)
				continue
			case wordByte(c):
				j := i + 1
				for j < len(ln) && wordByte(ln[j]) {
					j++
				}
				// длина в байтах – как у слов конца (кириллица – 2 байта в любом регистре): без Lower на каждом слове
				if w := j - i; code != 0 && code != '.' && (w == 11 || w == 12 || w == 24 || w == 28) &&
					endWords[py.Lower(ln[i:j])] {
					b.WriteString(text[last : p+i])
					b.WriteByte('\n')
					last = p + i
					line++
					ins = append(ins, line)
				}
				code, i = 'a', j
				continue
			case c != ' ' && c != '\t' && c != '\r' && c != '\n':
				code = c
			}
			i++
		}
		switch {
		case cr:
			b.WriteString(text[last : e-1])
			b.WriteByte('\n')
			last = e
			line++
			ins = append(ins, line)
		case ln[len(ln)-1] == '\n':
			line++
		}
		p = e
	}
	if ins == nil {
		return text, nil
	}
	b.WriteString(text[last:])
	return b.String(), ins
}

// closeOpen – объявление процедуры до конца предыдущей. Вложенных процедур в BSL нет: у предыдущей конец пропущен или с
// опечаткой, а разбор исполнителя ищет конец от заголовка и поглощал следующую процедуру целиком (client1-ku, форма
// участника заявки на ипотеку: после «КонецФункцииы» функция ПолучитьСвязанныхКлиентов пропала из графа). Перед таким
// объявлением и его аннотациями «&...» – строка «КонецПроцедуры»: следующая процедура – в графе, тело предыдущей
// кончается перед ней. Заголовки по разные стороны #Иначе или #КонецЕсли блока, открытого до первого из них, – одна
// процедура под разные контексты, их не трогаем. ins – вставленные строки splitEnds; ответ – все вставленные.
func closeOpen(text string, ins []int) (string, []int) {
	lines := strings.SplitAfter(text, "\n")
	var at []int                        // строки (с 0), перед которыми вставляется конец
	open, alt, depth := false, false, 0 // alt – после заголовка ветка или конец #Если, открытого до него
	for n, ln := range lines {
		t := strings.TrimLeft(ln, " \t")
		if strings.HasPrefix(t, "#") {
			switch w, _ := word(strings.TrimLeft(t[1:], " \t")); w {
			case "если", "if":
				depth++
			case "иначеесли", "elsif", "иначе", "else":
				alt = alt || depth == 0
			case "конецесли", "endif":
				alt = alt || depth == 0
				depth = max(depth-1, 0)
			}
			continue
		}
		switch w, rest := word(t); {
		case endWords[w]:
			open = false
		case head(w, rest):
			if open && !alt {
				at = append(at, annotTop(lines, n))
			}
			open, alt, depth = true, false, 0
		}
	}
	if at == nil {
		return text, ins
	}
	var b strings.Builder
	all := make([]int, 0, len(ins)+len(at))
	k, j := 0, 0 // вставлено строк перед текущей; следующая строка splitEnds
	for i, ln := range lines {
		if k < len(at) && at[k] == i {
			b.WriteString("КонецПроцедуры\n")
			k++
			all = append(all, i+k)
		}
		for ; j < len(ins) && ins[j] == i+1; j++ {
			all = append(all, i+1+k)
		}
		b.WriteString(ln)
	}
	return b.String(), all
}

// headWords – слова заголовка процедуры, как у разбора исполнителя (_HEAD).
var headWords = map[string]bool{"процедура": true, "функция": true, "procedure": true, "function": true}

// head – строка начинается объявлением процедуры: [Асинх] Процедура|Функция Имя (w – первое слово, rest – после него).
func head(w, rest string) bool {
	if w == "асинх" || w == "async" {
		r := strings.TrimLeft(rest, " \t")
		if len(r) == len(rest) {
			return false
		}
		w, rest = word(r)
	}
	r := strings.TrimLeft(rest, " \t")
	return headWords[w] && len(r) < len(rest) && r != "" && wordByte(r[0])
}

// word – первое слово строки в нижнем регистре и остаток строки.
func word(s string) (string, string) {
	i := 0
	for i < len(s) && wordByte(s[i]) {
		i++
	}
	return py.Lower(s[:i]), s[i:]
}

// annotTop – строка, перед которой вставить конец: верхняя аннотация «&...» над заголовком n (пустые строки и
// комментарии между ними платформа пропускает), иначе сам заголовок.
func annotTop(lines []string, n int) int {
	top := n
	for i := n - 1; i >= 0; i-- {
		switch s := strings.TrimSpace(lines[i]); {
		case s == "" || strings.HasPrefix(s, "//"):
		case s[0] == '&':
			top = i
		default:
			return top
		}
	}
	return top
}

// loneCR – позиция первого CR без LF следом (-1 – нет).
func loneCR(s string) int {
	for i := 0; ; i++ {
		j := strings.IndexByte(s[i:], '\r')
		if j < 0 {
			return -1
		}
		if i += j; i+1 == len(s) || s[i+1] != '\n' {
			return i
		}
	}
}

// wordByte – байт слова: буква, цифра, «_» или байт не-ASCII символа (в коде вне литералов – буквы).
func wordByte(c byte) bool {
	return c >= utf8.RuneSelf || c == '_' || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
}

// orig – строка исходного текста по строке n текста splitEnds.
func orig(ins []int, n int) int {
	k, _ := slices.BinarySearch(ins, n+1)
	return n - k
}

// retFn – функция, которая возвращает общий модуль: ОбщийМодуль("Имя") (mods) или результат других функций (calls).
type retFn struct {
	fn    [2]string // модуль, ключ функции
	mods  []string  // общие модули в нижнем регистре
	calls [][2]string
}

// fnSite – вызов метода у результата функции: Ф().Метод() или М.Метод() при М = Ф().
type fnSite struct {
	caller, method string // модуль\tключ вызывающей; ключ метода
	line           int
	fns            [][2]string
}

// parts – cf/<вид>/<имя>/Ext/<файл> и cfe/<расширение>/<вид>/<имя>/Ext/<файл> → вид, имя, файл ("" – не модуль
// объекта метаданных верхнего уровня). Общий модуль и менеджер объекта расширения зовут так же, как свои
// (ОбщийМодуль.Метод, РегистрыНакопления.Имя.Метод): без них вызовы в модули расширения терялись.
func parts(path string) (kind, name, file string) {
	s := strings.Split(path, "/")
	if len(s) == 6 && s[0] == "cfe" {
		s = s[1:]
	}
	if len(s) == 5 && s[3] == "Ext" {
		return s[1], s[2], s[4]
	}
	return "", "", ""
}

func main() {
	root := flag.String("root", "", "выгрузка коммита: каталог, где src/cf")
	graphPath := flag.String("graph", "", "готовый граф (вывод --root) вместо разбора")
	out := flag.String("out", "", "файл графа или вызывающих (нет – stdout)")
	targetsPath := flag.String("targets", "", "точки входа: сводка фактов и узлы замыкания")
	libsPath := flag.String("libs", "", "ответ jsontree /api/subsystems/libs")
	factsPath := flag.String("facts", "", "файл сводки фактов")
	printOnly := flag.Bool("print", false, "сводка – только команды печати (PRINT_*)")
	nodesPath := flag.String("nodes", "", "файл узлов замыкания")
	callersPath := flag.String("callers", "", "процедуры, чьих вызывающих искать")
	depth := flag.Int("depth", 20, "глубина обратного обхода --callers")
	flag.Parse()
	if (*root == "") == (*graphPath == "") || (*targetsPath != "") != (*factsPath != "" || *nodesPath != "") ||
		(*callersPath != "" && (*graphPath == "" || *targetsPath != "")) ||
		(*root != "" && *targetsPath != "" && *out == "") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	procs := runtime.GOMAXPROCS(0)
	if n, err := strconv.Atoi(os.Getenv("ENGINE_PROCS")); err == nil && n > 0 {
		procs = n
	}
	t0 := time.Now()
	gp := *graphPath
	if *root != "" {
		if err := parse(*root, *out, procs); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *targetsPath == "" {
			return
		}
		gp = *out
	}
	g, err := loadGraph(gp)
	if err == nil {
		fmt.Fprintf(os.Stderr, "граф: процедур %d – %.1f с\n", len(g.nodes), time.Since(t0).Seconds())
		if *callersPath != "" {
			err = callers(g, *callersPath, *out, *depth)
		} else {
			err = closure(g, *targetsPath, *libsPath, *factsPath, *nodesPath, *printOnly, procs)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "обход – %.1f с\n", time.Since(t0).Seconds())
}

const usage = "callgraph --root КАТАЛОГ [--out ГРАФ.tsv [--targets ЦЕЛИ.tsv [--libs LIBS.json] [--facts ФАКТЫ.tsv " +
	"[--print]] [--nodes УЗЛЫ.tsv]]]\n" +
	"callgraph --graph ГРАФ.tsv --targets ЦЕЛИ.tsv [--libs LIBS.json] [--facts ФАКТЫ.tsv [--print]] [--nodes УЗЛЫ.tsv]\n" +
	"callgraph --graph ГРАФ.tsv --callers ПРОЦЕДУРЫ.tsv [--depth N] [--out ВЫЗЫВАЮЩИЕ.tsv]"

// parse – граф вызовов выгрузки в out: модули по порядку путей, каждый – сразу, как готов он и все до него.
func parse(root, out string, procs int) error {
	md := loadMetaNames(root)
	t0 := time.Now()
	var paths []string
	for _, top := range []string{"cf", "cfe"} {
		_ = filepath.WalkDir(filepath.Join(root, "src", top), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".bsl") {
				rel, _ := filepath.Rel(filepath.Join(root, "src"), p)
				paths = append(paths, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	slices.Sort(paths)
	each := func(f func(i int)) {
		ordered(len(paths), procs, func(_, i int) struct{} { f(i); return struct{}{} }, func(int, struct{}) {})
	}
	// проход 1: процедуры модулей (заголовки, без разбора тел)
	mods := make([]module, len(paths))
	each(func(i int) {
		var ps []proc
		at := map[string]int{}
		src, ins := source(root, paths[i])
		for _, text := range variants(src) {
			for _, p := range bsl.NewModule(text, paths[i], false).Procs {
				if j, ok := at[p.Key]; ok {
					ps[j].export = ps[j].export || p.Export()
					continue
				}
				at[p.Key] = len(ps)
				ps = append(ps, proc{name: p.Name, key: p.Key, export: p.Export(), start: orig(ins, p.Line),
					end: orig(ins, p.Line+strings.Count(strings.TrimRight(p.Text, "\n"), "\n"))})
			}
		}
		mods[i] = module{paths[i], ps}
	})

	// кого можно позвать из другого модуля: Модуль.Имя (общий модуль, менеджер) и имя без модуля (глобальный)
	foreign := map[[2]string][][2]string{}
	globals := map[string]string{}    // процедура → глобальный общий модуль
	globalPath := map[string]string{} // общий модуль в нижнем регистре → путь модуля
	methods := map[string]bool{}      // экспортные процедуры модулей объектов, менеджеров, форм
	cmExport := map[string]bool{}     // экспортные процедуры общих модулей
	for _, m := range mods {
		kind, name, file := parts(m.path)
		var quals []string
		global := false
		switch {
		case kind == "CommonModules" && file == "Module.bsl":
			quals = []string{py.Lower(name)}
			globalPath[py.Lower(name)] = m.path
			global = strings.Contains(read(root, strings.TrimSuffix(m.path, "/Ext/Module.bsl")+".xml"), "<Global>true</Global>")
		case file == "ManagerModule.bsl":
			if c, ok := managers[kind]; ok {
				quals = []string{py.Lower(c[0] + "." + name), py.Lower(c[1] + "." + name)}
			}
		}
		for _, p := range m.procs {
			if !p.export {
				continue
			}
			for _, q := range quals {
				foreign[[2]string{q, p.key}] = append(foreign[[2]string{q, p.key}], [2]string{m.path, p.key})
			}
			if global {
				if _, dup := globals[p.key]; !dup {
					globals[p.key] = name
				}
			}
			if kind != "CommonModules" {
				methods[p.key] = true
			} else if file == "Module.bsl" {
				cmExport[p.key] = true
			}
		}
	}
	opts := flows.WitnessCallsOpts{Foreign: foreign, Globals: globals, AllMethods: true}

	f := os.Stdout
	if out != "" {
		var err error
		if f, err = os.Create(out); err != nil {
			return err
		}
		defer f.Close()
	}
	w := bufio.NewWriterSize(f, 1<<20)
	np := 0

	// проход 2: вызовы и факты в телах процедур
	var mu sync.Mutex
	stat := map[string]int{}
	fnRets := make([][]retFn, len(paths))
	fnSites := make([][]fnSite, len(paths))
	ordered(len(paths), procs, func(_, i int) []string {
		var ls []string
		cnt := map[string]int{}
		seen := map[string]bool{}
		parsed := map[string]bool{}
		facts := map[string]map[string]bool{}
		refs := map[string]bool{} // метка\tимя
		src, ins := source(root, paths[i])
		for _, text := range variants(src) {
			m := bsl.NewModule(text, paths[i], false)
			own := map[string]bool{}
			for _, p := range m.Procs {
				own[p.Key] = true
			}
			// fnOf – функция, которую зовёт выражение: Ф(), ЭтотОбъект.Ф(), Модуль.Ф(), Документы.Имя.Ф(),
			// ОбщийМодуль("Имя").Ф() → модуль и ключ
			fnOf := func(fn bsl.Expr) [][2]string {
				switch x := fn.(type) {
				case *bsl.N:
					if own[x.Key] {
						return [][2]string{{paths[i], x.Key}}
					}
					if g := globals[x.Key]; g != "" {
						return [][2]string{{globalPath[py.Lower(g)], x.Key}}
					}
				case *bsl.M:
					if name, ok := byName(x.X); ok {
						return foreign[[2]string{py.Lower(name), x.Key}]
					}
					if q, ok := qual(x.X); ok {
						if q == "этотобъект" || q == "thisobject" {
							if own[x.Key] {
								return [][2]string{{paths[i], x.Key}}
							}
							return nil
						}
						return foreign[[2]string{q, x.Key}]
					}
				}
				return nil
			}
			// переменные модуля, которым присвоен ОбщийМодуль("Имя"): БСП так зовёт необязательные подсистемы;
			// fvars – которым присвоен результат функции (М = МодульКонтракта())
			vars := map[string][]string{}
			fvars := map[string][][2]string{}
			for _, p := range m.Procs {
				if ast, err := astOf(p); err == nil {
					reportRefs(ast, md, func(name string) { refs["Report\t"+name] = true })
					walk(ast.Body, func(e bsl.Expr, _ int, set *bsl.Set) {
						if set == nil || e != set.Value {
							return
						}
						v, ok := set.Target.(*bsl.N)
						name, isMod := byName(e)
						if ok && isMod && globalPath[py.Lower(name)] != "" && !slices.Contains(vars[v.Key], py.Lower(name)) {
							vars[v.Key] = append(vars[v.Key], py.Lower(name))
						}
						if f, isF := e.(*bsl.F); ok && isF && !isMod {
							for _, t := range fnOf(f.Fn) {
								if !slices.Contains(fvars[v.Key], t) {
									fvars[v.Key] = append(fvars[v.Key], t)
								}
							}
						}
					})
				}
			}
			for _, p := range m.Procs {
				cs, ok, err := callsOf(m, p.Key, opts)
				if !ok || err != nil {
					continue
				}
				parsed[p.Key] = true
				if ast, err := astOf(p); err == nil {
					if facts[p.Key] == nil {
						facts[p.Key] = map[string]bool{}
					}
					procFacts(ast, md, func(f string) { facts[p.Key][f] = true })
					printFacts(ast, func(f string) { facts[p.Key][f] = true })
					// что возвращает функция: ОбщийМодуль("Имя"), переменную с ним или результат другой функции
					r := retFn{fn: [2]string{paths[i], p.Key}}
					var ret func(x bsl.Expr)
					ret = func(x bsl.Expr) {
						if name, isMod := byName(x); isMod {
							if globalPath[py.Lower(name)] != "" {
								r.mods = append(r.mods, py.Lower(name))
							}
							return
						}
						switch y := x.(type) {
						case *bsl.N:
							r.mods = append(r.mods, vars[y.Key]...)
							r.calls = append(r.calls, fvars[y.Key]...)
						case *bsl.F:
							r.calls = append(r.calls, fnOf(y.Fn)...)
						case *bsl.Cond:
							ret(y.Then)
							ret(y.Else)
						}
					}
					rets(ast.Body, ret)
					if len(r.mods) > 0 || len(r.calls) > 0 {
						fnRets[i] = append(fnRets[i], r)
					}
				}
				edge := func(callee, how string, line int) {
					e := "E\t" + paths[i] + "\t" + p.Key + "\t" + callee + "\t" + how
					if !seen[e] {
						seen[e] = true
						ls = append(ls, e+"\t"+strconv.Itoa(orig(ins, line)))
						cnt[how]++
					}
				}
				// процедура строкой: аргумент "Имя" и следом модуль, где она есть, – Новый ОписаниеОповещения("Имя",
				// ЭтотОбъект | Модуль) и помощники БСП, которые строят его сами (..., "Имя", ЭтотОбъект); ПодключитьОбработчикОжидания
				if ast, err := astOf(p); err == nil {
					walk(ast.Body, func(e bsl.Expr, line int, _ *bsl.Set) {
						var args []bsl.Expr
						switch x := e.(type) {
						case *bsl.New:
							args = x.Args
						case *bsl.NewD:
							args = x.Args
						case *bsl.F:
							args = x.Args
							// ОбщийМодуль("Имя").Процедура() – без переменной
							if mm, ok := x.Fn.(*bsl.M); ok {
								if name, isMod := byName(mm.X); isMod {
									for _, t := range foreign[[2]string{py.Lower(name), mm.Key}] {
										edge(t[0]+"\t"+t[1], "byname", line)
									}
								} else if cmExport[mm.Key] {
									// Ф().Процедура(), М.Процедура() при М = Ф(): чей метод – скажет то, что вернёт Ф
									var fs [][2]string
									switch y := mm.X.(type) {
									case *bsl.F:
										fs = fnOf(y.Fn)
									case *bsl.N:
										fs = fvars[y.Key]
									}
									if len(fs) > 0 {
										fnSites[i] = append(fnSites[i], fnSite{paths[i] + "\t" + p.Key, mm.Key, orig(ins, line), fs})
									}
								}
							}
							if n, ok := x.Fn.(*bsl.N); ok && (n.Key == "подключитьобработчикожидания" ||
								n.Key == "attachidlehandler") && len(x.Args) > 0 {
								args = []bsl.Expr{x.Args[0], &bsl.N{Key: "этотобъект"}}
							}
						}
						for a := 0; a+1 < len(args); a++ {
							name, ok := str(args[a])
							recv, isN := args[a+1].(*bsl.N)
							if !ok || !isN {
								continue
							}
							key := py.Lower(name)
							switch recv.Key {
							case "этотобъект", "thisobject", "этаформа", "thisform":
								if own[key] {
									edge(paths[i]+"\t"+key, "notify", line)
								}
								continue
							}
							for _, q := range append([]string{recv.Key}, vars[recv.Key]...) {
								for _, t := range foreign[[2]string{q, key}] {
									edge(t[0]+"\t"+t[1], "notify", line)
								}
							}
						}
					})
				}
				for _, c := range cs {
					var l, how string
					switch {
					case c.HasMethod:
						continue // обработчик метода платформы (implied) – не вызов в коде
					case c.Callee.Foreign:
						how, l = "module", c.Callee.Path+"\t"+c.Callee.Key
					case c.Callee.Unknown && c.Callee.HasRecv && globals[c.Callee.Key] != "" &&
						py.Lower(globals[c.Callee.Key]) == c.Callee.Recv:
						how, l = "global", globalPath[c.Callee.Recv]+"\t"+c.Callee.Key
					case c.Callee.Unknown && c.Callee.HasRecv && len(vars[c.Callee.Recv]) > 0:
						for _, q := range vars[c.Callee.Recv] {
							for _, t := range foreign[[2]string{q, c.Callee.Key}] {
								edge(t[0]+"\t"+t[1], "byname", c.Line)
							}
						}
						continue
					case c.Callee.Unknown:
						if methods[c.Callee.Key] {
							u := "U\t" + paths[i] + "\t" + p.Key + "\t" + c.Callee.Key + "\t" + c.Callee.Recv + "\t" +
								strconv.Itoa(orig(ins, c.Line))
							if !seen[u] {
								seen[u] = true
								ls = append(ls, u)
								cnt["U"]++
							}
						}
						continue
					default:
						how, l = "local", paths[i]+"\t"+c.Callee.Key
					}
					edge(l, how, c.Line)
				}
			}
		}
		for _, r := range slices.Sorted(maps.Keys(refs)) {
			ls = append(ls, "R\t"+paths[i]+"\t"+r)
		}
		for j, p := range mods[i].procs {
			mods[i].procs[j].parsed = parsed[p.key]
			mods[i].procs[j].facts = facts[p.key]
			if !parsed[p.key] {
				cnt["не разобрана"]++
			}
		}
		mu.Lock()
		for k, v := range cnt {
			stat[k] += v
		}
		mu.Unlock()
		return ls
	}, func(i int, ls []string) {
		m := mods[i]
		for _, p := range m.procs {
			fmt.Fprintf(w, "P\t%s\t%s\t%d\t%d\t%d\t%d\n", m.path, p.name, b2i(p.export), b2i(p.parsed), p.start, p.end)
			np++
		}
		for _, l := range ls {
			w.WriteString(l)
			w.WriteByte('\n')
		}
		for j, p := range m.procs {
			for _, x := range slices.Sorted(maps.Keys(p.facts)) {
				fmt.Fprintf(w, "X\t%s\t%s\t%s\n", m.path, p.key, x)
			}
			mods[i].procs[j].facts = nil
		}
	})
	// byfunc: общие модули, которые возвращают функции, – до неподвижной точки (функция возвращает результат другой)
	retMods := map[[2]string]map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, rs := range fnRets {
			for _, r := range rs {
				set := retMods[r.fn]
				if set == nil {
					set = map[string]bool{}
					retMods[r.fn] = set
				}
				n := len(set)
				for _, m := range r.mods {
					set[m] = true
				}
				for _, c := range r.calls {
					for m := range retMods[c] {
						set[m] = true
					}
				}
				changed = changed || len(set) != n
			}
		}
	}
	byfunc := map[string]bool{}
	for _, ss := range fnSites {
		for _, s := range ss {
			for _, fn := range s.fns {
				for _, m := range slices.Sorted(maps.Keys(retMods[fn])) {
					for _, t := range foreign[[2]string{m, s.method}] {
						e := "E\t" + s.caller + "\t" + t[0] + "\t" + t[1] + "\tbyfunc"
						if !byfunc[e] {
							byfunc[e] = true
							fmt.Fprintf(w, "%s\t%d\n", e, s.line)
						}
					}
				}
			}
		}
	}
	stat["byfunc"] = len(byfunc)
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "модулей %d, процедур %d, глобальных процедур %d, %v – %.1f с\n", len(mods), np, len(globals),
		stat, time.Since(t0).Seconds())
	return nil
}

// variants – текст модуля и, если в нём есть #Если, его варианты, где в каждом блоке #Если включена k-я ветка (k = 0, 1,
// ...), а остальные выключены: разбор исполнителя берёт ветки контекста «сервер и тонкий клиент», а вызовы клиента,
// внешнего соединения и прочих контекстов тоже доходят до процедур (BSL LS видит все ветки). Меняются только строки
// директив – номера строк те же.
func variants(text string) []string {
	lines := strings.Split(text, "\n")
	type dir struct {
		line   int
		word   string // если | иначеесли | иначе | конецесли
		branch int    // номер ветки в своём блоке
	}
	var dirs []dir
	var stack []int // число веток открытых блоков
	most := 0
	for n, ln := range lines {
		t := strings.TrimLeft(ln, " \t")
		if !strings.HasPrefix(t, "#") {
			continue
		}
		w := py.Lower(strings.TrimLeft(t[1:], " \t"))
		w = w[:len(w)-len(strings.TrimLeftFunc(w, func(r rune) bool { return py.IsWord(r) }))]
		switch w {
		case "если", "if":
			stack = append(stack, 1)
			dirs = append(dirs, dir{n, "если", 0})
		case "иначеесли", "elsif", "иначе", "else":
			if len(stack) == 0 {
				continue
			}
			b := stack[len(stack)-1]
			stack[len(stack)-1]++
			most = max(most, b+1)
			word := "иначеесли"
			if w == "иначе" || w == "else" {
				word = "иначе"
			}
			dirs = append(dirs, dir{n, word, b})
		case "конецесли", "endif":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(dirs) == 0 {
		return []string{text}
	}
	out := []string{text}
	for k := 0; k < max(most, 1); k++ {
		v := slices.Clone(lines)
		for _, d := range dirs {
			on := d.branch == k
			switch {
			case d.word == "если" && on:
				v[d.line] = "#Если Истина Тогда"
			case d.word == "если":
				v[d.line] = "#Если ВебКлиент Тогда" // ложь в контексте разбора
			case d.word == "иначе" && on:
				v[d.line] = "#Иначе"
			case on:
				v[d.line] = "#ИначеЕсли Истина Тогда"
			default:
				v[d.line] = "#ИначеЕсли ВебКлиент Тогда"
			}
		}
		out = append(out, strings.Join(v, "\n"))
	}
	return out
}

// astOf – разбор процедуры; паника разбора – ошибка.
func astOf(p *bsl.Proc) (ast *bsl.ProcAST, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return p.AST()
}

// str – строковая константа.
func str(e bsl.Expr) (string, bool) {
	if c, ok := e.(*bsl.C); ok {
		s, ok := c.V.(string)
		return s, ok
	}
	return "", false
}

// byName – [Модуль.]ОбщийМодуль("Имя") → Имя.
func byName(e bsl.Expr) (string, bool) {
	f, ok := e.(*bsl.F)
	if !ok || len(f.Args) != 1 {
		return "", false
	}
	switch fn := f.Fn.(type) {
	case *bsl.N:
		ok = fn.Key == "общиймодуль" || fn.Key == "commonmodule"
	case *bsl.M:
		ok = fn.Key == "общиймодуль" || fn.Key == "commonmodule"
	default:
		ok = false
	}
	if !ok {
		return "", false
	}
	return str(f.Args[0])
}

// qual – получатель как ключ foreign: Модуль (общий модуль), Документы.Имя (менеджер).
func qual(e bsl.Expr) (string, bool) {
	switch x := e.(type) {
	case *bsl.N:
		return x.Key, true
	case *bsl.M:
		if n, ok := x.X.(*bsl.N); ok {
			return n.Key + "." + x.Key, true
		}
	}
	return "", false
}

// rets – f(выражение) для каждого «Возврат выражение» блока, вложенные – тоже.
func rets(b bsl.Block, f func(bsl.Expr)) {
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.Ret:
			if x.X != nil {
				f(x.X)
			}
		case *bsl.If:
			for _, br := range x.Branches {
				rets(br.Body, f)
			}
			rets(x.Else, f)
		case *bsl.Each:
			rets(x.Body, f)
		case *bsl.For:
			rets(x.Body, f)
		case *bsl.While:
			rets(x.Body, f)
		case *bsl.Try:
			rets(x.Body, f)
			rets(x.Except, f)
		}
	}
}

// walk – f(выражение, строка оператора, присваивание, если выражение – его часть) для всех выражений блока, вложенные
// – тоже.
func walk(b bsl.Block, f func(e bsl.Expr, line int, set *bsl.Set)) {
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.Set:
			expr(x.Target, x.At, x, f)
			expr(x.Value, x.At, x, f)
		case *bsl.Call:
			expr(x.X, x.At, nil, f)
		case *bsl.Ret:
			expr(x.X, x.At, nil, f)
		case *bsl.Raise:
			expr(x.X, x.At, nil, f)
		case *bsl.If:
			for _, br := range x.Branches {
				expr(br.Cond, br.At, nil, f)
				walk(br.Body, f)
			}
			walk(x.Else, f)
		case *bsl.Each:
			expr(x.Coll, x.At, nil, f)
			walk(x.Body, f)
		case *bsl.For:
			expr(x.From, x.At, nil, f)
			expr(x.To, x.At, nil, f)
			walk(x.Body, f)
		case *bsl.While:
			expr(x.Cond, x.At, nil, f)
			walk(x.Body, f)
		case *bsl.Try:
			walk(x.Body, f)
			walk(x.Except, f)
		}
	}
}

func expr(e bsl.Expr, line int, set *bsl.Set, f func(bsl.Expr, int, *bsl.Set)) {
	if e == nil {
		return
	}
	f(e, line, set)
	sub := func(xs ...bsl.Expr) {
		for _, x := range xs {
			expr(x, line, set, f)
		}
	}
	switch x := e.(type) {
	case *bsl.F:
		sub(x.Fn)
		sub(x.Args...)
	case *bsl.M:
		sub(x.X)
	case *bsl.I:
		sub(x.X, x.Index)
	case *bsl.New:
		sub(x.Args...)
	case *bsl.NewD:
		sub(x.Args...)
	case *bsl.Cond:
		sub(x.If, x.Then, x.Else)
	case *bsl.And:
		sub(x.A, x.B)
	case *bsl.Or:
		sub(x.A, x.B)
	case *bsl.Not:
		sub(x.X)
	case *bsl.Neg:
		sub(x.X)
	case *bsl.Op:
		sub(x.A, x.B)
	}
}

// callsOf – вызовы процедуры; паника разбора, которую не ловит witness, – ошибка, а не падение всего графа.
func callsOf(m *bsl.Module, key string, o flows.WitnessCallsOpts) (cs []flows.WitnessCall, ok bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return flows.WitnessProcCallsOf(m, key, o)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
