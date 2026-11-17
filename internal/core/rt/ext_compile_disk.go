// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext): итоги проверки компиляции модулей, которые переживают процесс.
package rt

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/1yes-pro/engine/internal/core/base"
)

// CompileDisk – итоги ModuleCompileErrs модулей конфигурации на одном коммите без правки, которые переживают процесс
// (engine sls: пакет конфигурации копит их при прогреве, холодный экземпляр берёт готовые – проверка ~500 модулей
// была ~60% CPU первого сценария ERP, 08.11). Ключ – модуль и что видно проверке (compileDiskKey); остальное, что
// она читает, – от конфигурации на коммит. Итоги годятся только сборке исполнителя, которая их посчитала: хозяин
// хранит их вместе с её номером.
type CompileDisk struct {
	mu           sync.Mutex
	errs         map[string][]CompileErr
	added        bool
	hits, misses int
	sums         map[*byte]textSum // текст модуля (строки общие у прогонов) → его sha256
}

// textSum – sha256 текста; text держит строку, чтобы её память не досталась другой.
type textSum struct {
	text string
	sum  string
}

// NewCompileDisk – итоги errs (ключ – compileDiskKey; nil – пусто).
func NewCompileDisk(errs map[string][]CompileErr) *CompileDisk {
	if errs == nil {
		errs = map[string][]CompileErr{}
	}
	return &CompileDisk{errs: errs}
}

// Len – сколько модулей в итогах.
func (d *CompileDisk) Len() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.errs)
}

// Added – все итоги, если с прошлого вызова прибавились (их записывают); иначе nil.
func (d *CompileDisk) Added() map[string][]CompileErr {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.added {
		return nil
	}
	d.added = false
	out := make(map[string][]CompileErr, len(d.errs))
	for k, v := range d.errs {
		out[k] = v
	}
	return out
}

// Stats – сколько модулей проверка взяла готовыми и сколько посчитала с прошлого вызова.
func (d *CompileDisk) Stats() (hits, misses int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	hits, misses, d.hits, d.misses = d.hits, d.misses, 0, 0
	return hits, misses
}

// moduleErrs – ModuleCompileErrs(ctx, in) из итогов или посчитанные и запомненные.
func (d *CompileDisk) moduleErrs(ctx *base.ModuleCtx, in CompileIn) []CompileErr {
	k, ok := compileDiskKeyBy(ctx, in, d.textSum)
	if !ok {
		return ModuleCompileErrs(ctx, in)
	}
	d.mu.Lock()
	out, hit := d.errs[k]
	if hit {
		d.hits++
	}
	d.mu.Unlock()
	if hit {
		return out
	}
	out = ModuleCompileErrs(ctx, in)
	d.mu.Lock()
	d.errs[k], d.added = out, true
	d.misses++
	d.mu.Unlock()
	return out
}

// compileDiskKey – вид и имена модуля, флаг «Выполнить» его процедур, какие входы in заданы и sha256 текстов с
// происхождением (у форм разных объектов одно имя). Текстов нет – ключа нет.
func compileDiskKey(ctx *base.ModuleCtx, in CompileIn) (string, bool) {
	return compileDiskKeyBy(ctx, in, textSumOf)
}

// textSumOf – sha256 текста модуля.
func textSumOf(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// textSum – textSumOf один раз на строку: тексты модулей прогонов – из кеша Repo, проверка каждого модуля в каждом
// прогоне отчёта хешировала бы мегабайты заново (4% CPU отчёта по слиянию).
func (d *CompileDisk) textSum(text string) string {
	if text == "" {
		return textSumOf(text)
	}
	p := unsafe.StringData(text)
	d.mu.Lock()
	if d.sums == nil {
		d.sums = map[*byte]textSum{}
	}
	x, ok := d.sums[p]
	d.mu.Unlock()
	if ok && len(x.text) == len(text) {
		return x.sum
	}
	sum := textSumOf(text)
	d.mu.Lock()
	d.sums[p] = textSum{text, sum}
	d.mu.Unlock()
	return sum
}

func compileDiskKeyBy(ctx *base.ModuleCtx, in CompileIn, sumOf func(string) string) (string, bool) {
	if len(ctx.Texts) == 0 {
		return "", false
	}
	h := sha256.New()
	for _, t := range ctx.Texts {
		_, _ = io.WriteString(h, strconv.Itoa(len(t.Origin))+":"+t.Origin+sumOf(t.Text))
	}
	exec := "-"
	if ps := ctx.Procs.Values(); len(ps) > 0 {
		exec = strconv.FormatBool(ps[0].Exec)
	}
	set := strconv.FormatBool(in.Scope != nil) + "," + strconv.FormatBool(in.Own != nil) + "," +
		strconv.FormatBool(in.Texts != nil) + "," + strconv.FormatBool(in.Sides != nil)
	return strings.Join([]string{ctx.Kind, ctx.Type, ctx.Obj, ctx.Name, exec, set, hex.EncodeToString(h.Sum(nil))},
		"|"), true
}
