// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/formcode.py
package rt

// Pending – заглушка ещё не перенесённого метода: panic(Pending{"раздел.метод"}) (имена Python). Не PyErr: её не
// ловят ни base.CatchAny, ни formcode.Run – недописанный код не становится тихим «неизвестно». Стенд считает
// падения по What.
type Pending struct{ What string }

// PendingText – начало текста Pending: по нему стенд узнаёт заглушку в тексте падения.
const PendingText = "ждёт порта: "

func (p Pending) Error() string { return PendingText + p.What }

// Cancelled – прогон остановлен по времени (ctx.Done() в stmt): как убитый процесс _collect в Python, ловит
// вызывающий в forms (итог «не ответил»).
type Cancelled struct{}

func (Cancelled) Error() string { return "прогон остановлен по времени" }
