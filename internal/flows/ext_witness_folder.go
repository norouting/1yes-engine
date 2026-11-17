// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

// Ветка «Если ЭтоГруппа Тогда» модуля справочника или плана видов характеристик: ЭтоГруппа – стандартный реквизит, у
// нового элемента сценария ядро его знает (Ложь), и допущение перебора «при ЭтоГруппа = Истина» этого не перекрывает –
// правка в ветке групп не исполнялась ни в одном контексте («без изменений»). Здесь ЭтоГруппа (и
// «ЭтотОбъект.ЭтоГруппа») объекта с группами – реквизит перебора: значение уходит данными сценария (apply_data ставит
// стандартный реквизит), как у реквизита из метаданных.

// extFolderKinds – виды объектов метаданных с группами.
var extFolderKinds = map[string]bool{"Catalog": true, "ChartOfCharacteristicTypes": true}

// extFolderWhere – имя перебора bits – ЭтоГруппа объекта с группами (folders; local – имя присваивает процедура) | nil.
func extFolderWhere(bits []string, folders, local bool) *wWhere {
	if n := bits[len(bits)-1]; !folders || n != "этогруппа" && n != "isfolder" {
		return nil
	}
	if len(bits) == 1 && !local || len(bits) == 2 && (bits[0] == "этотобъект" || bits[0] == "thisobject") {
		return &wWhere{kind: "attr", name: "ЭтоГруппа", types: []string{"xs:boolean"}}
	}
	return nil
}
