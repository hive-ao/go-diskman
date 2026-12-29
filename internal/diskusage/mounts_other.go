// @author Seok Kyun. Choi.
// @since 2026-09-07

//go:build !darwin && !windows

package diskusage

import (
	"os"
	"path/filepath"
)

// mountPoints returns nil on non-Darwin platforms. Linux does not alias a
// volume's device ID across mount points the way macOS APFS volume groups
// do, so the plain device() comparison in buildSubtree is sufficient there.
func mountPoints() map[string]bool {
	return nil
}

// isMountRoot reports whether path is where a filesystem is mounted: it is
// "/" or sits on a different device than its parent directory.
func isMountRoot(path string) bool {
	if path == "/" {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return false
	}
	dev, ok := device(info)
	parentDev, parentOK := device(parent)
	return ok && parentOK && dev != parentDev
}
