// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

// Порт там, где Python бросает исключение, делает panic(*Exc) с тем же типом и текстом: исполнитель ловит их там же,
// где Python (formcode.run пишет в notes «код формы не исполнен: Тип: текст»).

// Throw – бросить исключение Python (panic(*Exc)).
func Throw(typ, msg string) { panic(&Exc{typ, msg}) }

// Catch – f(); исключение Python (*Exc) – результат, остальные panic идут дальше.
func Catch(f func()) (err *Exc) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*Exc)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	f()
	return nil
}
