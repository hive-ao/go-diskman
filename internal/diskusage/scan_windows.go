// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"os"
	"syscall"
	"time"
)

// diskUsage is the logical size on Windows: os.FileInfo carries no allocated
// size there, so sparse and NTFS-compressed files count at their full length.
func diskUsage(info os.FileInfo) int64 { return info.Size() }

// device has no Windows equivalent: file info carries no volume id. Mount
// boundaries are kept by never descending into reparse points (junctions,
// symlinks, volume mount points), which the walks skip.
func device(os.FileInfo) (uint64, bool) { return 0, false }

// statIdentity is empty on Windows: file info carries no file index or link
// count, so hard links are not recognised and every path counts its own size.
func statIdentity(os.FileInfo) (dev, ino uint64, multi bool) { return 0, 0, false }

// timeOf is the later of the last-write and the creation time. Unpacking an
// archive keeps the old modification times of its files, so a folder that was
// created a minute ago would otherwise look weeks old.
func timeOf(info os.FileInfo) time.Time {
	t := info.ModTime()
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && d != nil {
		if c := time.Unix(0, d.CreationTime.Nanoseconds()); c.After(t) {
			return c
		}
	}
	return t
}
