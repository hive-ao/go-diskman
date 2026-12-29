// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"syscall"
	"testing"
)

// skipWithoutFifo does nothing: Unix has FIFOs.
func skipWithoutFifo(*testing.T) {}

// mkfifo makes a FIFO at path: open(O_RDONLY) on it blocks until a writer
// shows up, which stands in for a macOS privacy folder whose open() hangs.
func mkfifo(path string) error { return syscall.Mkfifo(path, 0o600) }
