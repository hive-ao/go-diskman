// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"os"
	"time"
)

// chtimes makes name look last changed at mtime.
func chtimes(name string, atime, mtime time.Time) error {
	return os.Chtimes(name, atime, mtime)
}
