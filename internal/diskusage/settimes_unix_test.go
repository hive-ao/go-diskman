// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package diskusage

import (
	"os"
	"time"
)

// setTimes makes path look last changed at when.
func setTimes(path string, when time.Time) error {
	return os.Chtimes(path, when, when)
}
