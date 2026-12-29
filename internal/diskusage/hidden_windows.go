// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

// volumeUsed returns the bytes in use on the volume mounted at mount.
// GetDiskFreeSpaceEx describes that one volume, so Volume is enough.
func volumeUsed(mount string) (int64, bool) {
	v, err := Volume(mount)
	return v.Used, err == nil
}

// hiddenCauses has nothing to add on Windows: there are no local snapshots or
// purgeable space to report.
func hiddenCauses(string) HiddenCauses {
	return HiddenCauses{}
}

// volumeOwnUsed has no per-volume figure on Windows: the volume is the unit.
func volumeOwnUsed(mount string) (int64, bool) {
	return 0, false
}
