// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import (
	"os"
	"syscall"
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

// fileID identifies one file on disk regardless of how many paths name it.
type fileID struct{ dev, ino uint64 }

// hardLinkID returns info's identity when it is a regular file with more
// than one link — the only files whose size can be counted under several
// paths at once.
func hardLinkID(info os.FileInfo) (fileID, bool) {
	if !info.Mode().IsRegular() {
		return fileID{}, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || uint64(st.Nlink) < 2 {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true
}
