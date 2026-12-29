// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"os"
	"path/filepath"
)

// mountPoints returns nil on Windows. A folder a volume is mounted on is a
// reparse point, which the walks never enter, so no mount table is needed.
func mountPoints() map[string]bool {
	return nil
}

// isMountRoot reports whether path is the root of a drive or a network share.
func isMountRoot(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	return filepath.Dir(path) == path
}
