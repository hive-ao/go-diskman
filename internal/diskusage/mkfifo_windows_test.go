// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import "testing"

// mkfifo skips the calling test: Windows has no FIFO to stand in for a
// directory whose open() hangs.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	t.Skip("FIFO는 유닉스에만 있다")
}
