// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import "io/fs"

// statDev has no Windows equivalent: file info carries no volume id. What
// keeps a deletion on one volume is that it never descends into a reparse
// point (a junction, a symlink or a volume mount point).
func statDev(fs.FileInfo) (uint64, bool) { return 0, false }
