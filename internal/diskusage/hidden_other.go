// @author Seok Kyun. Choi.
// @since 2026-12-02

//go:build !darwin && !windows

package diskusage

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// mountOf walks up from path to the directory where its filesystem is
// mounted; Linux statfs does not name it.
func mountOf(path string, _ *unix.Statfs_t) string {
	for p := path; ; p = filepath.Dir(p) {
		if isMountRoot(p) || filepath.Dir(p) == p {
			return p
		}
	}
}

// volumeUsed returns the bytes in use on the filesystem mounted at mount.
// Outside macOS statfs describes that one filesystem, so Volume is enough.
func volumeUsed(mount string) (int64, bool) {
	v, err := Volume(mount)
	return v.Used, err == nil
}

// hiddenCauses has nothing to add outside macOS: there are no local
// snapshots or purgeable space to report.
func hiddenCauses(string) HiddenCauses {
	return HiddenCauses{}
}

// volumeOwnUsed has no per-volume figure outside macOS: statfs already
// describes the one filesystem.
func volumeOwnUsed(mount string) (int64, bool) {
	return 0, false
}
