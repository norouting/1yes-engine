// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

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
