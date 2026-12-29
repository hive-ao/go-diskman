// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package diskusage

import (
	"os"
	"syscall"
	"time"
)

// diskUsage returns the actual disk blocks a file occupies, matching `du`.
// info.Size() reports the logical (apparent) size, which is misleading for
// sparse files — Docker Desktop's VM disk image is a common example where
// the logical size can be many times the real usage.
func diskUsage(info os.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}
	return info.Size()
}

// device returns the filesystem device ID backing info, mirroring `du
// --one-file-system`. On macOS, `/System`, `/Users`, `/Library` etc. are
// firmlinks that transparently cross into a separate data volume — walking
// through them without checking the device would recount the same files
// under multiple paths.
func device(info os.FileInfo) (uint64, bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), true
	}
	return 0, false
}

// statIdentity returns the device and inode of info and whether the file has
// more than one link; all zero/false when the platform data is unavailable.
func statIdentity(info os.FileInfo) (dev, ino uint64, multi bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino), uint64(st.Nlink) > 1
	}
	return 0, 0, false
}

// timeOf is the time info counts as last changed when judging its age: the
// modification time.
func timeOf(info os.FileInfo) time.Time { return info.ModTime() }
