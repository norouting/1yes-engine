// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/links.py
//
// Какое свойство элемента решает параметр формы – для мастера «Форма из конфигурации»: записи журнала входов
// исполнителя помечаются свойством (видимость, заголовок, текущая страница... у условного оформления – его параметрами
// с пометкой «ca:»), запись входа получает props – {элемент: [свойства]}. Python оборачивает методы formcode.Engine
// при импорте wizard; в Go пометка – в журнале исполнителя (internal/core/rt/links.go, куда ей место по docstring
// links.py), здесь – только включение.
package forms

import "github.com/1yes-pro/engine/internal/core/rt"

// InstallLinks – links.install: включить пометку журнала на весь процесс. Python включает её импортом wizard (сервис,
// cli, ячейки, explain.prepare) – Go зовёт там же, где Python впервые импортирует wizard.
func InstallLinks() { rt.Links.Store(true) }
