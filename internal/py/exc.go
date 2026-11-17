// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"errors"
	"fmt"
)

// Exc – исключение Python как ошибка Go: Type – type(e).__name__ (ValueError, IndexError...), Msg – str(e). Падение
// входа на стенде – {"$crash": Type}, поэтому тип должен совпасть с тем, что бросил бы Python.
type Exc struct{ Type, Msg string }

func (e *Exc) Error() string {
	if e.Msg == "" {
		return e.Type
	}
	return e.Type + ": " + e.Msg
}

// PyType – имя класса исключения Python.
func (e *Exc) PyType() string { return e.Type }

// Raise – исключение типа typ с текстом по формату.
func Raise(typ, format string, args ...any) error {
	return &Exc{Type: typ, Msg: fmt.Sprintf(format, args...)}
}

// TypeOf – имя класса исключения Python у ошибки (PyType() у неё или в цепочке Unwrap); "" – ошибка не из Python.
func TypeOf(err error) string {
	var t interface{ PyType() string }
	if errors.As(err, &t) {
		return t.PyType()
	}
	return ""
}
