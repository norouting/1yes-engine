// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package meta

// ExtOn – включено ли поведение сверх оракула (base.Ext): base импортирует meta, поэтому флаг читается через функцию,
// которую ставит base.
var ExtOn func() bool
