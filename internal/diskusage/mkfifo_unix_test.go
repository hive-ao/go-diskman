// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package diskusage

import (
	"syscall"
	"testing"
)

// mkfifo makes a FIFO at path: open(O_RDONLY) on it blocks until a writer
// shows up, which stands in for a macOS privacy folder whose open() hangs.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}
