// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

//go:build unix

// Порт engine/service/warm.py (блокировка прогрева: второй прогрев на машине выходит сразу)
package service

import (
	"os"
	"syscall"
)

func warmLock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
