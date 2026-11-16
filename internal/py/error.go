// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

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
