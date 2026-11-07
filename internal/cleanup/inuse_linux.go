// @author Seok Kyun. Choi.
// @since 2026-11-08

package cleanup

import (
	"os"
	"time"
)

// OpenFiles returns the paths of every file the current user's processes
// have open, read from the /proc/<pid>/fd links (lsof is often missing on
// WSL distributions). A timeout of zero or less means DefaultCommandTimeout;
// running longer is reported as an error, which MarkInUse treats like any
// other lookup failure.
func OpenFiles(timeout time.Duration) ([]string, error) {
	return openFilesFromProc("/proc", os.Getuid(), time.Now().Add(timeoutOrDefault(timeout)))
}
