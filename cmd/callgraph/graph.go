// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Обход готового графа (не порт Python): сводка фактов и узлы замыкания целей – как трейс bsl-ls, вызывающие процедур.
package main

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
)

// graph – процедуры, рёбра вызовов и факты из вывода разбора.
type graph struct {
	nodes     []node
	ids       map[[2]string]int32 // модуль, ключ процедуры
	adj       [][]int32
	factNames []string
	printFact []bool // факт команды печати (PRINT_*): в сводку – только с --print, и только они
}

// loadGraph – граф из файла разбора: проход по P и X, затем по E (вызываемая может быть в модуле дальше по файлу).
func loadGraph(path string) (*graph, error) {
	g := &graph{ids: map[[2]string]int32{}}
	factIDs := map[string]int32{}
	factID := func(f string) int32 {
		id, ok := factIDs[f]
		if !ok {
			id = int32(len(g.factNames))
			factIDs[f] = id
			g.factNames = append(g.factNames, f)
			g.printFact = append(g.printFact, strings.HasPrefix(f, "PRINT_"))
		}
		return id
	}
	scan := func(each func(x []string)) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			each(strings.Split(sc.Text(), "\t"))
		}
		return sc.Err()
	}
	paths := map[string]string{} // одна строка пути на модуль
	err := scan(func(x []string) {
		switch {
		case x[0] == "P" && len(x) >= 7:
			path, ok := paths[x[1]]
			if !ok {
				path = strings.Clone(x[1])
				paths[path] = path
			}
			start, _ := strconv.Atoi(x[5])
			end, _ := strconv.Atoi(x[6])
			seg := strings.Split(path, "/")
			dp := int32(-1)
			if len(seg) > 2 && seg[0] == "cf" && seg[1] == "DataProcessors" {
				dp = factID(fact("USES_REFERENCE", "DataProcessor", seg[2]))
			} else if len(seg) > 3 && seg[0] == "cfe" && seg[2] == "DataProcessors" {
				dp = factID(fact("USES_REFERENCE", "DataProcessor", seg[3]))
			}
			g.ids[[2]string{path, py.Lower(x[2])}] = int32(len(g.nodes))
			g.nodes = append(g.nodes, node{path: path, name: strings.Clone(x[2]), start: start, end: end, dp: dp,
				cfe: seg[0] == "cfe"})
		case x[0] == "X" && len(x) >= 6:
			if id, ok := g.ids[[2]string{x[1], x[2]}]; ok {
				g.nodes[id].facts = append(g.nodes[id].facts, factID(fact(x[3], x[4], x[5])))
			}
		}
	})
	if err != nil {
		return nil, err
	}
	g.adj = make([][]int32, len(g.nodes))
	err = scan(func(x []string) {
		if x[0] != "E" || len(x) < 5 {
			return
		}
		from, ok1 := g.ids[[2]string{x[1], x[2]}]
		to, ok2 := g.ids[[2]string{x[3], x[4]}]
		if ok1 && ok2 && !slices.Contains(g.adj[from], to) {
			g.adj[from] = append(g.adj[from], to)
		}
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

// closure – обход каждой цели с границами трейса: глубина, предел узлов, остановки; --facts – сводка фактов
// замыкания (print – только команды печати, иначе – все, кроме них), --nodes – его узлы по порядку обхода.
func closure(g *graph, targetsPath, libsPath, factsPath, nodesPath string, print bool, procs int) error {
	ts, err := loadTargets(targetsPath)
	if err != nil {
		return err
	}
	lb, err := loadLibs(libsPath)
	if err != nil {
		return err
	}
	condMods := mapKeys(lb.cond)
	for i := range g.nodes {
		n := &g.nodes[i]
		n.lib = segments(n.path, lb.lib) != ""
		n.stop = segments(n.path, lb.stop) != ""
		if s := segments(n.path, condMods); s != "" {
			n.condStop = lb.cond[s]
		}
	}
	open := func(path string) (*os.File, *bufio.Writer, error) {
		if path == "" {
			return nil, nil, nil
		}
		f, err := os.Create(path)
		if err != nil {
			return nil, nil, err
		}
		return f, bufio.NewWriterSize(f, 1<<20), nil
	}
	ff, fw, err := open(factsPath)
	if err != nil {
		return err
	}
	if ff != nil {
		defer ff.Close()
	}
	nf, nw, err := open(nodesPath)
	if err != nil {
		return err
	}
	if nf != nil {
		defer nf.Close()
	}
	type state struct {
		seen, got []int32
		stamp     int32
	}
	states := make([]*state, procs)
	type result struct{ facts, nodes []string }
	ordered(len(ts), procs, func(w, i int) result {
		st := states[w]
		if st == nil {
			st = &state{seen: make([]int32, len(g.nodes)), got: make([]int32, len(g.factNames))}
			states[w] = st
		}
		t := ts[i]
		st.stamp++
		root, ok := g.ids[[2]string{t.path, py.Lower(t.name)}]
		if !ok {
			miss := []string{"T\t" + t.key + "\t-1"}
			return result{miss, miss}
		}
		rootCfe := strings.HasPrefix(t.path, "cfe/")
		skip := func(n *node) bool { return t.all || (rootCfe && n.cfe) }
		rootBusiness := skip(&g.nodes[root]) || !g.nodes[root].lib
		limit := min(10000, t.depth*100)
		var r result
		emit := func(f int32) {
			if fw != nil && g.printFact[f] == print && st.got[f] != st.stamp {
				st.got[f] = st.stamp
				r.facts = append(r.facts, "F\t"+t.key+"\t"+g.factNames[f])
			}
		}
		type item struct {
			id, depth int32
			business  bool
		}
		queue := []item{{root, 0, rootBusiness}}
		st.seen[root] = st.stamp
		count := 0
		for q := 0; q < len(queue) && count < limit; q++ {
			it := queue[q]
			n := &g.nodes[it.id]
			count++
			if nw != nil {
				r.nodes = append(r.nodes, fmt.Sprintf("N\t%s\t%s\t%s\t%d\t%d\t%d", t.key, n.path, n.name, it.depth,
					n.start, n.end))
			}
			for _, f := range n.facts {
				emit(f)
			}
			if n.dp >= 0 && (it.business || n.cfe || t.all || !rootBusiness) {
				emit(n.dp)
			}
			if !t.all && (!rootCfe || !n.cfe) && (n.stop || n.condStop[py.Lower(n.name)]) {
				continue
			}
			if int(it.depth)+1 >= t.depth {
				continue
			}
			for _, c := range g.adj[it.id] {
				if st.seen[c] == st.stamp {
					continue
				}
				st.seen[c] = st.stamp
				queue = append(queue, item{c, it.depth + 1, skip(&g.nodes[c]) || (it.business && !g.nodes[c].lib)})
			}
		}
		head := "T\t" + t.key + "\t" + strconv.Itoa(count)
		r.facts = append([]string{head}, r.facts...)
		r.nodes = append([]string{head}, r.nodes...)
		return r
	}, func(_ int, r result) {
		if fw != nil {
			writeLines(fw, r.facts)
		}
		if nw != nil {
			writeLines(nw, r.nodes)
		}
	})
	for _, w := range []*bufio.Writer{fw, nw} {
		if w != nil {
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

// callers – обратный обход от каждой процедуры до глубины depth (не дальше 10000 узлов): кто её вызывает.
func callers(g *graph, queriesPath, out string, depth int) error {
	qs, err := os.ReadFile(queriesPath)
	if err != nil {
		return err
	}
	radj := make([][]int32, len(g.nodes))
	for from, cs := range g.adj {
		for _, to := range cs {
			radj[to] = append(radj[to], int32(from))
		}
	}
	f := os.Stdout
	if out != "" {
		if f, err = os.Create(out); err != nil {
			return err
		}
		defer f.Close()
	}
	w := bufio.NewWriterSize(f, 1<<20)
	seen := make([]int32, len(g.nodes))
	stamp := int32(0)
	for _, ln := range strings.Split(strings.TrimRight(string(qs), "\n"), "\n") {
		x := strings.Split(ln, "\t")
		if len(x) < 3 {
			continue
		}
		root, ok := g.ids[[2]string{x[1], py.Lower(x[2])}]
		if !ok {
			fmt.Fprintf(w, "T\t%s\t-1\n", x[0])
			continue
		}
		stamp++
		seen[root] = stamp
		type item struct{ id, depth int32 }
		queue := []item{{root, 0}}
		var ls []string
		for q := 0; q < len(queue) && len(ls) < 10000; q++ {
			it := queue[q]
			if int(it.depth) >= depth {
				continue
			}
			for _, c := range radj[it.id] {
				if seen[c] == stamp {
					continue
				}
				seen[c] = stamp
				queue = append(queue, item{c, it.depth + 1})
				ls = append(ls, fmt.Sprintf("C\t%s\t%s\t%s\t%d", x[0], g.nodes[c].path, g.nodes[c].name, it.depth+1))
			}
		}
		fmt.Fprintf(w, "T\t%s\t%d\n", x[0], len(ls))
		writeLines(w, ls)
	}
	return w.Flush()
}

func writeLines(w *bufio.Writer, ls []string) {
	for _, l := range ls {
		w.WriteString(l)
		w.WriteByte('\n')
	}
}

// ordered – f(w, i) для i из [0, n) на procs горутинах (w – номер горутины), out(i, результат) – по возрастанию i;
// готовых, но не выданных результатов – не больше окна.
func ordered[T any](n, procs int, f func(w, i int) T, out func(i int, r T)) {
	type res struct {
		i int
		r T
	}
	next := make(chan int)
	done := make(chan res, procs)
	window := make(chan struct{}, 64*procs)
	var wg sync.WaitGroup
	for w := range procs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				done <- res{i, f(w, i)}
			}
		}()
	}
	go func() {
		for i := range n {
			window <- struct{}{}
			next <- i
		}
		close(next)
		wg.Wait()
		close(done)
	}()
	pending := map[int]T{}
	at := 0
	for r := range done {
		pending[r.i] = r.r
		for {
			v, ok := pending[at]
			if !ok {
				break
			}
			delete(pending, at)
			out(at, v)
			<-window
			at++
		}
	}
}

func mapKeys[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
