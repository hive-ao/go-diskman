// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"errors"
	"testing"
)

// skipWithoutFifo skips the calling test: Windows has no FIFO to stand in for
// a directory whose open() hangs.
func skipWithoutFifo(t *testing.T) {
	t.Helper()
	t.Skip("FIFO는 유닉스에만 있다")
}

// mkfifo is never reached: the tests that call it skip first.
func mkfifo(string) error { return errors.ErrUnsupported }
