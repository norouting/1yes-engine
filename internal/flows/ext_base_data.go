// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"math/big"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// extBaseData – константы и параметры сеанса базы клиента (source.Repo.WithBase: их прочитал шлюз к базе) в прогон:
// значение – по типу константы или параметра, основание – «снимок» (входы – в ExtBase ядра). Данные сценария
// перекрывают базу. Чего исполнитель не представит точно (составной тип, дата, строка вместо ссылки), не подставляется:
// вход остаётся неизвестным, как без базы.
func extBaseData(repo *source.Repo, data *rt.Dict, session *py.Dict[string, any]) (*rt.Dict, *py.Dict[string, any],
	map[string]bool, error) {
	consts, sess := repo.ExtBaseData()
	if len(consts) == 0 && len(sess) == 0 {
		return data, session, nil, nil
	}
	given := map[string]bool{} // константы из данных сценария
	if data != nil {
		for k := range data.All() {
			low := py.Lower(k)
			for _, p := range []string{"константы.", "constants."} {
				if n, ok := strings.CutPrefix(low, p); ok {
					given[n] = true
				}
			}
		}
	}
	from := map[string]bool{}
	d := rt.NewDict()
	for _, kv := range consts {
		if given[py.Lower(kv.K)] {
			continue
		}
		types, err := repo.ConstantTypes(kv.K)
		if err != nil {
			return nil, nil, nil, err
		}
		if v, ok := extBaseValue(types, kv.V); ok {
			d.Set("Константы."+kv.K, v)
			from["const:"+py.Lower(kv.K)] = true
		}
	}
	if data != nil {
		for k, v := range data.All() {
			d.Set(k, v)
		}
	}
	out := session.Copy()
	for _, kv := range sess {
		types, err := repo.SessionParameterTypes(kv.K)
		if err != nil {
			return nil, nil, nil, err
		}
		if v, ok := extBaseValue(types, kv.V); ok {
			out.Set(kv.K, v)
			from["session:"+py.Lower(kv.K)] = true
		}
	}
	return d, out, from, nil
}

// ExtBaseAsk – вход с типами types стоит спрашивать у базы клиента: значение исполнитель возьмёт точно (extBaseValue),
// и это не текст – в строковых константах и параметрах сеанса базы пароли, ключи и адреса сервисов, а ход кода от их
// значения почти не зависит. Хранилище значения, фиксированные коллекции, дата, составной тип – не спрашиваются.
func ExtBaseAsk(types []string) bool {
	if len(types) != 1 {
		return false
	}
	switch types[0] {
	case "xs:boolean", "xs:decimal":
		return true
	}
	_, ok := base.EmptyValue(types).(*base.Ref)
	return ok
}

// extBaseValue – значение базы, как его отдаёт обработка «Подключение 1Yes» (булево, число, строка как есть; пустое –
// null; перечисление – имя значения; ссылка – {"title", "ref", "type"}), → значение исполнителя по типу types;
// ok=false – точно не представить.
func extBaseValue(types []string, v any) (base.Value, bool) {
	if len(types) != 1 {
		return nil, false // составной тип: какого типа значение базы – не сказано
	}
	switch types[0] {
	case "xs:boolean":
		if b, ok := v.(bool); ok {
			return b, true
		}
		return nil, false
	case "xs:decimal":
		switch v.(type) {
		case int64, *big.Int, float64:
			return base.Norm(v), true
		}
		return nil, false
	case "xs:string":
		if s, ok := v.(string); ok {
			return s, true
		}
		return nil, false
	}
	r, ok := base.EmptyValue(types).(*base.Ref)
	if !ok {
		return nil, false // дата, уникальный идентификатор и прочее
	}
	switch x := v.(type) {
	case nil:
		return r, true // пустая ссылка: обработка отдаёт её null
	case string:
		if strings.HasPrefix(r.Type, "перечислениессылка.") && py.Strip(x) != "" {
			return &base.Ref{Kind: "enum", Type: r.Type, Name: py.Lower(py.Strip(x))}, true
		}
	case canon.Obj:
		if h, _ := x.Get("hidden"); h == true {
			return nil, false // персональное: обработка значение скрыла
		}
		return &base.Ref{Kind: "filled", Type: r.Type}, true // какая именно ссылка – исполнителю не известно
	}
	return nil, false
}
