// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package source

import "github.com/1yes-pro/engine/internal/py"

// ExtPredefinedNames – имена всех предопределённых элементов объекта (Ext/Predefined.xml), и вложенных в группы
// (ChildItems): у Predefined (как у Python, conform/PYBUGS.md) первый элемент каждой группы теряется – элемент группы
// до первого «</Item>» захватывает и его. Нужны проверке компиляции модуля менеджера: имя предопределённого в нём –
// свойство менеджера.
func (r *Repo) ExtPredefinedNames(t, name string) ([]string, error) {
	d, ok := TypeDirs.Get(t)
	if !ok {
		return nil, nil
	}
	text, _, err := r.Read(d+"/"+name+"/Ext/Predefined.xml", "")
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, n := range tagTexts(text, "<Name>", "</Name>", true, false) {
		out = append(out, py.Strip(n))
	}
	return out, nil
}
