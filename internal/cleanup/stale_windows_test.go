// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"path/filepath"
	"testing"
)

// The forbidden lists of the stale search are Unix paths, so Windows refuses
// to register a stale path at all rather than judge one by them.
func TestStaleRootsAreRefusedOnWindows(t *testing.T) {
	env := testEnv(t)
	if _, err := StaleRoots([]string{"~/Downloads"}, env); err == nil {
		t.Error("stale roots must be refused on Windows until the Recycle Bin move is written")
	}
}

func TestTheWindowsTrasherMovesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := defaultTrasher(Env{}).Trash(p); err == nil {
		t.Error("the Windows trasher must report that it cannot move anything")
	}
	if !exists(p) {
		t.Error("a stale item must stay where it is")
	}
}
