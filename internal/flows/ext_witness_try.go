// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Правка в обработчике «Исключение» Попытки: ядро обработчик не исполняет, и правка («Возврат Ложь» после
// ОтменитьТранзакцию() убран – функция при ошибке записи возвращает Истина) не исполнялась ни в одном прогоне, отчёт
// писал «Поведение не изменилось» (бенч мутантов 27:047). Здесь путь к правке в обработчике – с условием «исключение
// в Попытке» (wCond.ext: только допущениям «при X»): имя с ключом допущения ядра rt.ExtTryKey, при котором ядро
// исполняет обработчик (rt/ext_try.go). Сценарий – «при исключении в Попытке (строка N)».

// extTryPath – путь к обработчику Исключение Попыток a (до) и b (после): path и условие «исключение в Попытке»; тело
// до и после разное – условие на каждый ключ.
func extTryPath(path []wCond, a, b *bsl.Try) []wCond {
	if !base.Ext {
		return path
	}
	name := "исключении в Попытке (строка " + strconv.Itoa(b.At) + ")"
	ka, kb := rt.ExtTryKey(a), rt.ExtTryKey(b)
	path = wAppendCond(path, wCond{&bsl.N{Key: kb, Name: name}, true, true})
	if ka != kb {
		path = wAppendCond(path, wCond{&bsl.N{Key: ka, Name: name}, true, true})
	}
	return path
}

// extTryLabel – часть подписи «при X» допущения k с именем n: исключение – одним именем | ok = false – не оно.
func extTryLabel(k, n string) (string, bool) {
	if !strings.HasPrefix(k, rt.ExtTryPrefix) {
		return "", false
	}
	return n, true
}
