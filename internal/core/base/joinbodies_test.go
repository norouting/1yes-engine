// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package base

import (
	"testing"

	"github.com/1yes-pro/engine/internal/py"
)

// JoinBodies: uid в журнале пути, а тела нет ни в одном пути (слитый путь получил uid в журнал, но не тело) –
// AttributeError, как y.h.b у None в _join_bodies Python (PYBUGS `_join_bodies`); formcode.run – «код формы не исполнен».
func TestJoinBodiesNoBody(t *testing.T) {
	saved := Ext
	defer func() { Ext = saved }()
	Ext = false
	rt := NewRt()
	root := NewLog(nil, nil, 0)
	a := rt.NewState(nil, nil, nil, nil, nil, map[int64]*Body{}, map[int64]*Body{}, NewLog(root, []int64{7}, 1), 1)
	b := rt.NewState(nil, nil, nil, nil, nil, map[int64]*Body{}, map[int64]*Body{}, NewLog(root, nil, 2), 2)
	err := py.Catch(func() { rt.JoinBodies(a, b, 3, nil) })
	if err == nil || err.Type != "AttributeError" || err.Msg != "'NoneType' object has no attribute 'h'" {
		t.Fatalf("ждали AttributeError, а %v", err)
	}
	// (base.Ext, conform/EXT.md) – сливать нечего: uid в журнале слитого пути, тела в нём нет
	Ext = true
	lay, loc, log := rt.JoinBodies(a, b, 3, nil)
	if len(lay) != 0 || len(loc) != 0 || len(log.UIDs) != 1 || log.UIDs[0] != 7 {
		t.Fatalf("Ext: слой %v, тела %v, журнал %v", lay, loc, log.UIDs)
	}
}
