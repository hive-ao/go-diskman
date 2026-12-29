// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Volume reports total/used/available bytes for the volume containing path.
// Avail is what the calling user may still use (disk quotas applied), so it
// can be smaller than total minus used.
func Volume(path string) (VolumeInfo, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return VolumeInfo{}, err
	}
	mount := mountOf(abs)
	root, err := windows.UTF16PtrFromString(mount)
	if err != nil {
		return VolumeInfo{}, err
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(root, &avail, &total, &free); err != nil {
		return VolumeInfo{}, err
	}
	return VolumeInfo{
		Path:  path,
		Total: int64(total),
		Used:  int64(total - free),
		Avail: int64(avail),
		Mount: mount,
	}, nil
}

// mountOf returns the mount point of the volume holding abs: the drive root,
// or the folder a volume is mounted on. The drive root is the fallback when
// Windows cannot say.
func mountOf(abs string) string {
	p, err := windows.UTF16PtrFromString(abs)
	if err == nil {
		buf := make([]uint16, windows.MAX_PATH+1)
		if windows.GetVolumePathName(p, &buf[0], uint32(len(buf))) == nil {
			if s := windows.UTF16ToString(buf); s != "" {
				return s
			}
		}
	}
	return filepath.VolumeName(abs) + `\`
}
