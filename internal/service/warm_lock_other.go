// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

//go:build !unix

// Порт engine/service/warm.py (блокировка прогрева): прогрев – служба Linux, на прочих системах без блокировки –
// только чтобы исполнитель одним файлом собирался под Windows
package service

import "os"

func warmLock(*os.File) error { return nil }
