// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import "golang.org/x/sys/unix"

// mountPoints returns the set of paths where a filesystem is currently
// mounted, mirroring `mount`.
//
// This exists because macOS APFS volume groups report the *same* device ID
// for the sealed System volume and its paired Data volume — `stat -f "%d"`
// returns the identical number for /, /System, and /System/Volumes/Data.
// Comparing st_dev (see device() in scan.go) therefore cannot detect the
// firmlink boundary between them, so walking /System would silently
// recurse into the entire Data volume. The real mount table has no such
// ambiguity: /System/Volumes/Data is listed as its own mount.
func mountPoints() map[string]bool {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil || n <= 0 {
		return nil
	}

	buf := make([]unix.Statfs_t, n)
	n, err = unix.Getfsstat(buf, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}

	mounts := make(map[string]bool, n)
	for _, st := range buf[:n] {
		mounts[unix.ByteSliceToString(st.Mntonname[:])] = true
	}
	return mounts
}

// isMountRoot reports whether path is where a filesystem is mounted. It
// reads the mount table for the same reason mountPoints exists: the device
// ID of / and /System/Volumes/Data is the same.
func isMountRoot(path string) bool {
	return mountPoints()[path]
}
