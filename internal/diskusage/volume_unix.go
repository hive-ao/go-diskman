// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package diskusage

import "golang.org/x/sys/unix"

// Volume reports total/used/available bytes for the filesystem containing path.
func Volume(path string) (VolumeInfo, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return VolumeInfo{}, err
	}

	blockSize := int64(stat.Bsize)
	total := int64(stat.Blocks) * blockSize
	avail := int64(stat.Bavail) * blockSize
	free := int64(stat.Bfree) * blockSize
	used := total - free

	mount := mountOf(path, &stat)
	info := VolumeInfo{Path: path, Total: total, Used: used, Avail: avail, Mount: mount}
	if own, ok := volumeOwnUsed(mount); ok && own != used {
		info.VolumeUsed = own
	}
	return info, nil
}
