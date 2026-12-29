// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"path/filepath"
	"testing"
)

func TestIsMountRootIsTheDriveRoot(t *testing.T) {
	dir := t.TempDir()
	root := filepath.VolumeName(dir) + `\`
	if !isMountRoot(root) {
		t.Errorf("isMountRoot(%q) = false, want true", root)
	}
	if isMountRoot(dir) {
		t.Errorf("isMountRoot(%q) = true, want false", dir)
	}
	if isMountRoot(filepath.Join(dir, "missing")) {
		t.Error("a path that does not exist is not a mount root")
	}
}
