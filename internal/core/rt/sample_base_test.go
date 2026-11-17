// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/sample_base.py: механика base_isolate в Go (копия полей исполнителя через reflect).
package rt

import (
	"reflect"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Общие поля (_BASE_SHARED) – поля Engine: иначе back() их не вернёт.
func TestSmpBaseSharedFields(t *testing.T) {
	tp := reflect.TypeOf(Engine{})
	for _, n := range smpBaseShared {
		if _, ok := tp.FieldByName(n); !ok {
			t.Errorf("smpBaseShared: у Engine нет поля %s", n)
		}
	}
}

// Код создания базы правит копию изменяемого (словари, списки, множества, записи раздела – и вложенные), общее
// остаётся тем, что стало; после back() – всё как было, кроме общего.
func TestBaseIsolate(t *testing.T) {
	sh := stmtTestShared(nil, false)
	e := stmtTestEngine(t, sh, "", nil, nil)
	rs := NewDict("order", []*base.Ref{})
	e.RecInfo = py.NewDict[Key2, *Dict]()
	e.RecInfo.Set(Key2{"a", "1"}, NewDict("rs", rs))
	e.RecSets = py.NewDict[Key2, *Dict]()
	e.RecSets.Set(Key2{"a", ""}, rs)
	e.SrcAnswers = py.NewDict[string, any]()
	e.Steps = 5
	e.Trace = &Trace{}
	e.qLost, e.qUniq = NewSet[string](), 3
	cut, notes, lost := e.Cut, e.Notes, e.qLost
	back := e.BaseIsolate()
	if e.Trace != nil {
		t.Fatal("trace не выключен")
	}
	if e.Cut == cut {
		t.Fatal("cut не скопирован")
	}
	info, _ := e.RecInfo.Get(Key2{"a", "1"})
	set, _ := e.RecSets.Get(Key2{"a", ""})
	if dictGet(info, "rs") != set || set == rs {
		t.Fatal("общий объект внутри копии – не одна копия")
	}
	set.Set("x", true)
	e.Cut.Add("вне")
	e.Notes = append(e.Notes, "заметка")
	e.Steps = 9
	e.SrcAnswers.Set("k", 1)
	e.Bases = py.NewDict[Key2, *Dict]()
	e.qLost.Add("т")
	e.qUniq = 7
	back()
	if e.qLost != lost || lost.Has("т") || e.qUniq != 7 {
		t.Fatal("queries: временные таблицы не вернулись или счётчик ключей откатился (qIsolate)")
	}
	if rs.Has("x") || e.Cut != cut || e.Cut.Has("вне") || len(e.Notes) != len(notes) || e.Steps != 5 || e.Trace == nil {
		t.Fatal("изменяемое не вернулось")
	}
	if !e.SrcAnswers.Has("k") || e.Bases == nil {
		t.Fatal("общее не осталось тем, что стало")
	}
}
