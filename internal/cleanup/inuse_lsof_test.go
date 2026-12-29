// @author Seok Kyun. Choi.
// @since 2026-12-03

//go:build !linux && !windows

package cleanup

import (
	"testing"
	"time"
)

// Linux reads /proc instead of running lsof; its deadline is covered by
// TestOpenFilesFromProc in inuse_test.go.
func TestOpenFilesTimeoutIsError(t *testing.T) {
	fakeBin(t, "lsof", "sleep 30\n")
	if _, err := OpenFiles(300 * time.Millisecond); err == nil {
		t.Fatal("want error on lsof timeout")
	}
}
