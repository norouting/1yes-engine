// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Дифф клиента для отчёта об изменениях (build_report клиентского MCP): git diff ветки клиента (check_git.go)
// накладывается на код коммита графа. Пути – выгрузки конфигуратора (src/cf/..., src/cfe/<расширение>/... или от папки объектов) или
// проекта EDT (src/Documents/Имя/ObjectModule.bsl): модули EDT переводятся в пути выгрузки (…/Ext/…, модуль формы –
// …/Ext/Form/Module.bsl); метаданные EDT (.mdo, .form) не принимаются – их переводит только конвертер на боксе 1С.
// Фрагмент ищется на своём месте и со сдвигом (ветка клиента и граф разошлись выше по файлу); не нашёлся – отказ с
// коммитом графа: отчёт по чужой базе хуже, чем никакого.
package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/pyre"
)

type diffHunk struct {
	oldStart, oldLen, newStart, newLen int
	lines                              []string // с первым знаком: ' ', '-', '+'
	noEOLOld, noEOLNew                 bool
	header                             string
}

type diffFile struct {
	oldPath, newPath                     string
	isNew, deleted, binary, renamed, got bool // got – заголовок ---/+++ прочитан
	hunks                                []*diffHunk
}

func (f *diffFile) path() string {
	if f.newPath == "" || f.newPath == "/dev/null" {
		return f.oldPath
	}
	return f.newPath
}

var (
	hunkRe = pyre.MustCompile(`@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`, 0)
	// аннотация перехвата расширения в добавленных строках: такой модуль – расширения, а не основной конфигурации
	diffHookRe = pyre.MustCompile(`^[ \t]*&[ \t]*(?:Перед|После|Вместо|ИзменениеИКонтроль|Before|After|Around|`+
		`ChangeAndValidate)[ \t]*\(`, pyre.I|pyre.M)
	// mdDirs – папки объектов выгрузки, у которых бывают модули
	mdDirs = func() map[string]bool {
		m := map[string]bool{"CommonModules": true, "Constants": true, "CommonCommands": true, "WebServices": true,
			"HTTPServices": true, "SettingsStorages": true, "Sequences": true, "IntegrationServices": true,
			"FilterCriteria": true, "Bots": true}
		for _, d := range source.TypeDirs.All() {
			m[d] = true
		}
		return m
	}()
)

// parseDiff – файлы и фрагменты вывода git diff / diff -u; строки фрагментов – без \r и BOM.
func parseDiff(text string) ([]*diffFile, error) {
	var files []*diffFile
	var cur *diffFile
	var h *diffHunk
	oldLeft, newLeft := 0, 0
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if h != nil && (oldLeft > 0 || newLeft > 0) {
			if ln == "" {
				ln = " " // пустая строка контекста, у которой срезан пробел
			}
			switch ln[0] {
			case ' ':
				oldLeft--
				newLeft--
			case '-':
				oldLeft--
			case '+':
				newLeft--
			case '\\':
				diffNoEOL(h)
				continue
			default:
				return nil, fmt.Errorf("%s: фрагмент %s оборвался на строке %d диффа", cur.path(), h.header, i+1)
			}
			if oldLeft < 0 || newLeft < 0 {
				return nil, fmt.Errorf("%s: во фрагменте %s строк больше, чем в заголовке", cur.path(), h.header)
			}
			h.lines = append(h.lines, ln[:1]+strings.TrimPrefix(ln[1:], "\ufeff"))
			continue
		}
		switch {
		case strings.HasPrefix(ln, `\`) && h != nil: // «\ No newline at end of file» после последней строки фрагмента
			diffNoEOL(h)
		case strings.HasPrefix(ln, "diff --git "):
			cur, h = &diffFile{}, nil
			files = append(files, cur)
		case strings.HasPrefix(ln, "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ "):
			if cur == nil || cur.got {
				cur = &diffFile{}
				files = append(files, cur)
			}
			cur.oldPath, cur.newPath, cur.got, h = diffPath(ln[4:]), diffPath(lines[i+1][4:]), true, nil
			cur.isNew = cur.isNew || cur.oldPath == "/dev/null"
			cur.deleted = cur.deleted || cur.newPath == "/dev/null"
			i++
		case cur != nil && strings.HasPrefix(ln, "new file mode"):
			cur.isNew = true
		case cur != nil && strings.HasPrefix(ln, "deleted file mode"):
			cur.deleted = true
		case cur != nil && (strings.HasPrefix(ln, "rename from ") || strings.HasPrefix(ln, "copy from ")):
			cur.renamed, cur.oldPath = true, diffPath(ln[strings.Index(ln, "from ")+5:])
		case cur != nil && (strings.HasPrefix(ln, "Binary files ") || ln == "GIT binary patch"):
			cur.binary = true
		case strings.HasPrefix(ln, "@@"):
			m := hunkRe.Match(ln)
			if m == nil || cur == nil || !cur.got {
				return nil, fmt.Errorf("строка %d диффа: фрагмент без заголовка файла (--- / +++) или не разобран: %.80s",
					i+1, ln)
			}
			num := func(s string) int {
				if s == "" {
					return 1
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			h = &diffHunk{oldStart: num(m.Group(1)), oldLen: num(m.Group(2)), newStart: num(m.Group(3)),
				newLen: num(m.Group(4)), header: m.Group(0)}
			cur.hunks = append(cur.hunks, h)
			oldLeft, newLeft = h.oldLen, h.newLen
		}
	}
	if h != nil && (oldLeft > 0 || newLeft > 0) {
		return nil, fmt.Errorf("%s: фрагмент %s оборван – дифф неполный", cur.path(), h.header)
	}
	return files, nil
}

// diffNoEOL – «\ No newline at end of file»: у стороны последней строки фрагмента нет перевода строки в конце файла.
func diffNoEOL(h *diffHunk) {
	if len(h.lines) == 0 {
		return
	}
	switch h.lines[len(h.lines)-1][0] {
	case '-':
		h.noEOLOld = true
	case '+':
		h.noEOLNew = true
	default:
		h.noEOLOld, h.noEOLNew = true, true
	}
}

// diffPath – путь заголовка ---/+++: без даты diff -u, кавычек git (не-ASCII – восьмеричными кодами) и префикса a/ b/.
func diffPath(s string) string {
	if strings.HasPrefix(s, `"`) {
		s = cUnquote(s)
	} else if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	if s == "/dev/null" {
		return s
	}
	for _, p := range []string{"a/", "b/"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			return rest
		}
	}
	return s
}

// cUnquote – путь в кавычках git: \ooo – байт, \n \t \" \\ – знак.
func cUnquote(s string) string {
	var b []byte
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			break
		}
		if c != '\\' || i+1 >= len(s) {
			b = append(b, c)
			continue
		}
		i++
		e := s[i]
		if e >= '0' && e <= '7' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i:i+3], 8, 8); err == nil {
				b = append(b, byte(n))
				i += 2
				continue
			}
		}
		b = append(b, map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v'}[e])
		if b[len(b)-1] == 0 {
			b[len(b)-1] = e
		}
	}
	return string(b)
}

// diffTarget – путь файла диффа → путь от корня репо графа (root – src/cf, extRoot – src/cfe); exts – расширения графа:
// папка с их именем в пути (проект EDT расширения) – файл расширения. msg – почему файл не принят.
func diffTarget(p string, exts []string, root, extRoot string) (string, string) {
	if !checkPath(p) {
		return "", "путь – от корня репо, без «..»: " + p
	}
	parts := strings.Split(p, "/")
	n := len(parts)
	file := parts[n-1]
	if !strings.HasSuffix(file, ".bsl") && !strings.HasSuffix(file, ".xml") {
		return "", "принимаются модули .bsl (выгрузка конфигуратора или проект EDT) и метаданные .xml выгрузки " +
			"конфигуратора; метаданные EDT (.mdo, .form и др.) – нет: " + p
	}
	if strings.HasPrefix(p, root+"/") || strings.HasPrefix(p, extRoot+"/") {
		return p, ""
	}
	j := -1
	for k, s := range parts {
		if mdDirs[s] && (n-k >= 3 || n-k == 2 && strings.HasSuffix(file, ".xml")) {
			j = k
			break
		}
	}
	switch {
	case j >= 0:
	case n >= 2 && (parts[n-2] == "Ext" || parts[n-2] == "Configuration" && strings.HasSuffix(file, ".bsl")):
		j = n - 2 // модуль приложения, сеанса, внешнего соединения
	case file == "Configuration.xml":
		j = n - 1
	default:
		return "", "не понял, файл какого объекта конфигурации: " + p
	}
	ext := ""
	for k, s := range parts[:j] {
		switch {
		case s == "cfe" && k+1 < j:
			ext = parts[k+1]
		case ext == "" && slices.Contains(exts, s):
			ext = s
		}
	}
	tail := slices.Clone(parts[j:])
	if strings.HasSuffix(file, ".bsl") && !slices.Contains(tail, "Ext") { // модуль EDT → путь выгрузки
		t := len(tail)
		switch {
		case tail[0] == "Configuration":
			tail = []string{"Ext", file}
		case file == "Module.bsl" && (t >= 4 && tail[t-3] == "Forms" || t == 3 && tail[0] == "CommonForms"):
			tail = slices.Concat(tail[:t-1], []string{"Ext", "Form", file})
		default:
			tail = slices.Concat(tail[:t-1], []string{"Ext", file})
		}
	}
	base := root
	if ext != "" {
		base = extRoot + "/" + ext
	}
	return base + "/" + strings.Join(tail, "/"), ""
}

// applyHunks – фрагменты по порядку поверх text (LF, без BOM). Фрагмент ищется там, где ждёт заголовок с учётом сдвига
// прежних, иначе ближайшее совпадение ниже предыдущего; строки контекста остаются как в коде графа.
func applyHunks(text string, hs []*diffHunk) (string, error) {
	finalNL := text == "" || strings.HasSuffix(text, "\n")
	lines := []string{}
	if text != "" {
		lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	offset, floor := 0, 0
	noEOLOld, noEOLNew := false, false
	for _, h := range hs {
		var old []string
		for _, l := range h.lines {
			if l[0] != '+' {
				old = append(old, l[1:])
			}
		}
		base := h.oldStart - 1
		if len(old) == 0 {
			base = h.oldStart // вставка после строки oldStart
		}
		pos := findLines(lines, old, base+offset, floor)
		if pos < 0 {
			return "", fmt.Errorf("фрагмент %s не совпал с кодом графа", h.header)
		}
		var repl []string
		k := pos
		for _, l := range h.lines {
			switch l[0] {
			case ' ':
				repl = append(repl, lines[k])
				k++
			case '-':
				k++
			case '+':
				repl = append(repl, l[1:])
			}
		}
		lines = slices.Concat(lines[:pos], repl, lines[pos+len(old):])
		offset = pos - base + len(repl) - len(old)
		floor = pos + len(repl)
		noEOLOld, noEOLNew = noEOLOld || h.noEOLOld, noEOLNew || h.noEOLNew
	}
	switch {
	case noEOLNew:
		finalNL = false
	case noEOLOld:
		finalNL = true
	}
	out := strings.Join(lines, "\n")
	if finalNL && len(lines) > 0 {
		out += "\n"
	}
	return out, nil
}

// findLines – позиция old в lines не выше floor, ближайшая к want; пусто – want в пределах файла; -1 – нет.
func findLines(lines, old []string, want, floor int) int {
	last := len(lines) - len(old)
	if len(old) == 0 {
		return min(max(want, floor), len(lines))
	}
	at := func(p int) bool {
		if p < floor || p > last {
			return false
		}
		for k, s := range old {
			if strings.TrimRight(lines[p+k], " \t") != strings.TrimRight(s, " \t") {
				return false
			}
		}
		return true
	}
	for d := 0; want-d >= floor || want+d <= last; d++ {
		if at(want + d) {
			return want + d
		}
		if d > 0 && at(want-d) {
			return want - d
		}
	}
	return -1
}

// diffFiles – дифф → файлы правки {путь от корня репо: текст} поверх коммита графа repo и строки «что наложено»; msg –
// почему дифф не принят. root – папка выгрузки, куда ложатся пути проекта EDT (src/cf или src/cfe/<Имя>).
func diffFiles(repo *source.Repo, diff, root string) (map[string]string, []string, string) {
	fs, err := parseDiff(diff)
	if err != nil {
		return nil, nil, "дифф не разобран: " + err.Error()
	}
	if len(fs) == 0 {
		return nil, nil, "в диффе нет файлов: ожидается вывод git diff"
	}
	if len(fs) > checkMaxFiles {
		return nil, nil, "файлов в диффе больше " + strconv.Itoa(checkMaxFiles)
	}
	exts, err := repo.Extensions()
	if err != nil {
		return nil, nil, "расширения конфигурации: " + err.Error()
	}
	at := "коммит графа " + repo.Sha[:min(12, len(repo.Sha))]
	out := map[string]string{}
	var done []string
	for _, f := range fs {
		p := f.path()
		switch {
		case f.binary:
			return nil, nil, "двоичный файл в диффе не принимается: " + p
		case f.renamed:
			return nil, nil, "переименование файла не принимается (только правки и новые файлы): " + p
		case f.deleted:
			return nil, nil, "удаление файла не принимается (только правки и новые файлы): " + p
		case len(f.hunks) == 0:
			return nil, nil, "в диффе нет изменённых строк файла: " + p
		}
		target, msg := diffTarget(p, exts, root, repo.ExtRoot)
		if msg != "" {
			return nil, nil, msg
		}
		if _, dup := out[target]; dup {
			return nil, nil, "файл в диффе дважды: " + target
		}
		orig, ok, err := repo.Fetch(target)
		switch {
		case err != nil:
			return nil, nil, target + ": " + err.Error()
		case ok && f.isNew:
			return nil, nil, "новый файл диффа уже есть в конфигурации (" + at + "): " + target +
				" – дифф не от того состояния, что граф"
		case !ok && !f.isNew:
			return nil, nil, "файла нет в конфигурации (" + at + "): " + target + " (из " + p + ")"
		}
		text, err := applyHunks(strings.ReplaceAll(strings.TrimPrefix(string(orig), "\ufeff"), "\r\n", "\n"), f.hunks)
		if err != nil {
			return nil, nil, target + ": " + err.Error() + " (" + at + "). Код графа и ветки здесь разошлись: граф " +
				"собран по другой версии основной ветки – подтяните её в свою ветку или дождитесь обновления графа; " +
				"отчёт по другой базе не собираю"
		}
		var added []string
		plus, minus := 0, 0
		for _, h := range f.hunks {
			for _, l := range h.lines {
				switch l[0] {
				case '+':
					plus++
					added = append(added, l[1:])
				case '-':
					minus++
				}
			}
		}
		if !strings.HasPrefix(target, repo.ExtRoot+"/") && diffHookRe.MatchString(strings.Join(added, "\n")) {
			return nil, nil, "в модуле основной конфигурации – аннотации перехвата расширения (&Перед, &После, " +
				"&Вместо, &ИзменениеИКонтроль): это модуль расширения? Путь расширения – src/cfe/<Имя>/... или папка " +
				"проекта EDT с именем расширения; " + p + " → " + target
		}
		out[target] = string(checkStyle(orig, []byte(text)))
		done = append(done, target+" (+"+strconv.Itoa(plus)+" −"+strconv.Itoa(minus)+")")
	}
	return out, done, ""
}
