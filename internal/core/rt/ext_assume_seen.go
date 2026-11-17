// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Что стало с допущениями сценария: ядро подставляет допущение только там, где код не вычислил значение сам, и молча –
// в отчёте раздел «Допущения сценария» перечислял его, а агент и судья читали его действующим («ДополнительныеСвойства.
// Свойство(...) = Истина» у сценария формы – свойство известно пустым; «ТекущийСеанс.ИмяПриложения» – известно, D5 T4,
// M3). Здесь прогоны проверки отмечают по каждому допущению: подставлено, вычислено кодом (каким значением) или
// выражение в исполненном коде модуля не встретилось.

// AssumeAt – допущение: модуль (вид, тип, имя в нижнем регистре – как у AssumeValues) и ключ выражения (bsl.ExprKey).
type AssumeAt struct {
	Mod ModKey
	Key string
}

// AssumeSeen – (base.Ext) итог допущений сценария по всем прогонам проверки (горутины карты – под замком). Of –
// допущения, прогоны с которыми отмечают (ключ spec["assume"] у flows): прогон с другими допущениями (перебор «при X»)
// не отмечает.
type AssumeSeen struct {
	Of    string
	mu    sync.Mutex
	used  map[AssumeAt]bool
	known map[AssumeAt]string
}

// NewAssumeSeen – пустой итог прогонов с допущениями of.
func NewAssumeSeen(of string) *AssumeSeen {
	return &AssumeSeen{Of: of, used: map[AssumeAt]bool{}, known: map[AssumeAt]string{}}
}

// State – подставлено ли допущение хоть в одном прогоне; если нет – значение, которое код вычислил сам (первое), и
// встретилось ли выражение вовсе.
func (s *AssumeSeen) State(at AssumeAt) (used bool, known string, met bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.used[at] {
		return true, "", true
	}
	known, met = s.known[at]
	return false, known, met
}

func (s *AssumeSeen) use(at AssumeAt) {
	s.mu.Lock()
	s.used[at] = true
	s.mu.Unlock()
}

func (s *AssumeSeen) know(at AssumeAt, v string) {
	s.mu.Lock()
	if _, ok := s.known[at]; !ok {
		s.known[at] = v
	}
	s.mu.Unlock()
}

// assumesHere – допущения модуля на верху стека (кеш assumeOf – общий с assumedValue).
func (e *Engine) assumesHere() map[string]base.Value {
	if len(e.Stack) == 0 {
		return nil
	}
	ctx := e.Stack[len(e.Stack)-1].Ctx
	got, ok := e.assumeOf[ctx]
	if !ok {
		got = e.AssumeValues[e.assumeMod()]
		if e.assumeOf == nil {
			e.assumeOf = map[*base.ModuleCtx]map[string]base.Value{}
		}
		e.assumeOf[ctx] = got
	}
	return got
}

// assumeMod – ключ модуля на верху стека, как у AssumeValues.
func (e *Engine) assumeMod() ModKey {
	ctx := e.Stack[len(e.Stack)-1].Ctx
	name := ctx.Obj
	if name == "" {
		name = ctx.Name
	}
	return ModKey{ctx.Kind, ctx.Type, py.Lower(name)}
}

// assumeKnown – значение v выражения x код вычислил сам: допущение этого выражения не подставлено – отметить. Значение,
// которое код знает только как одно из нескольких (имя клиентского приложения сеанса формы), допущение сужает до
// одного, если оно среди них (M3 D5: «ТекущийСеанс.ИмяПриложения = "1CV8C"» не действовало). Ключ выражения строится,
// только если корень выражения (имя до точки, скобки или индекса) – корень одного из допущений модуля.
func (e *Engine) assumeKnown(x bsl.Expr, v base.Value) base.Value {
	got := e.assumesHere()
	if len(got) == 0 {
		return v
	}
	root := exprRoot(x)
	if root == "" {
		return v
	}
	key := ""
	for k, a := range got {
		if k != root && !strings.HasPrefix(k, root+".") && !strings.HasPrefix(k, root+"(") &&
			!strings.HasPrefix(k, root+"[") {
			continue
		}
		if key == "" {
			key = bsl.ExprKey(x)
		}
		if k != key {
			continue
		}
		if one, ok := v.(*base.OneOf); ok && slices.ContainsFunc(one.Vals, func(o base.Value) bool { return base.Eq(o, a) }) {
			if e.assumeSeen != nil {
				e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
			}
			return a
		}
		if e.assumeSeen != nil {
			e.assumeSeen.know(AssumeAt{e.assumeMod(), k}, assumeText(e, v))
		}
		return v
	}
	return v
}

// assumeText – значение, которое код вычислил сам, для отчёта: «одно из» – вариантами.
func assumeText(e *Engine, v base.Value) string {
	one, ok := v.(*base.OneOf)
	if !ok {
		return ValueText(e, v)
	}
	parts := make([]string, len(one.Vals))
	for i, o := range one.Vals {
		parts[i] = ValueText(e, o)
	}
	return "одно из: " + strings.Join(parts, ", ")
}

// exprRoot – ключ имени в корне выражения (переменная, свойство, вызов, индекс); "" – не имя.
func exprRoot(x bsl.Expr) string {
	for {
		switch y := x.(type) {
		case *bsl.N:
			return y.Key
		case *bsl.M:
			x = y.X
		case *bsl.F:
			x = y.Fn
		case *bsl.I:
			x = y.X
		default:
			return ""
		}
	}
}
