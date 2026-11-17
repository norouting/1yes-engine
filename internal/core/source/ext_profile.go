// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package source

import "github.com/1yes-pro/engine/internal/canon"

// WithBase – копия Repo (Overlay без правки: файлы и кеши – исходного) с профилем базы клиента: его прочитал в самой
// базе шлюз («Подключение 1Yes»). Функциональные опции fo – поверх значений продукта, источник «снимок инфобазы» (в
// отчёте «снимок базы»); опции, которых в fo нет, – из продукта (снимок, профиль конфигурации или не заданы –
// включены). Константы consts и параметры сеанса session ({имя: значение, как его отдаёт обработка}) – прогонам
// (flows: ext_base_data.go). Исходный Repo не меняется: он общий у запросов. Копии копии (правка, коммит) наследуют
// профиль. note – откуда опции базы, первой заметкой.
func (r *Repo) WithBase(fo, consts, session canon.Obj, note string) (*Repo, error) {
	prod, err := r.FOValues()
	if err != nil {
		return nil, err
	}
	res := &FOValues{Values: prod.Values.Copy(), Sources: prod.Sources.Copy(),
		Notes: append([]string{note}, prod.Notes...)}
	label, _ := FOSources.Get("infobase")
	for _, kv := range dedup(fo) {
		if kv.V != nil { // как значения продукта: пусто – не задана
			res.Values.Set(kv.K, kv.V)
			res.Sources.Set(kv.K, label)
		}
	}
	c := r.Overlay(func(string, string) ([]byte, bool, bool, error) { return nil, false, false, nil })
	c.mu.Lock()
	c.foValues = res
	c.extConsts, c.extSession = dedup(consts), dedup(session)
	c.mu.Unlock()
	return c, nil
}

// ExtBaseData – константы и параметры сеанса базы клиента (WithBase); nil – профиля базы нет.
func (r *Repo) ExtBaseData() (consts, session canon.Obj) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.extConsts, r.extSession
}

// WithAnswers – копия Repo (Overlay без правки) со значениями функциональных опций fo и профилем конфигурации profile
// продукта, какие у Repo другого экземпляра: помощник раздачи отчёта прогоняет при тех же, что у сборщика
// (cmd/engine/check_shard.go).
func (r *Repo) WithAnswers(fo *FOValues, profile any) *Repo {
	c := r.Overlay(func(string, string) ([]byte, bool, bool, error) { return nil, false, false, nil })
	c.mu.Lock()
	c.foValues, c.profile, c.profileOK = fo, profile, true
	c.mu.Unlock()
	return c
}
