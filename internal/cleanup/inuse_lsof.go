// @author Seok Kyun. Choi.
// @since 2026-11-08

//go:build !linux && !windows

package cleanup

import (
	"os"
	"strconv"
	"time"
)

// OpenFiles returns the paths of every file the current user's processes
// have open, via `lsof -u <uid> -Fn -w`. A timeout of zero or less means
// DefaultCommandTimeout; lsof running longer is killed and reported as an
// error, which MarkInUse treats like any other lookup failure.
func OpenFiles(timeout time.Duration) ([]string, error) {
	out, err := runLimited(timeoutOrDefault(timeout), "lsof", "-u", strconv.Itoa(os.Getuid()), "-Fn", "-w")
	// lsof exits 1 when some processes could not be inspected but still
	// prints what it found; only treat it as failure when nothing came back.
	if err != nil && len(out) == 0 {
		return nil, err
	}
	return parseLsof(out), nil
}
