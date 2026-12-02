// @author Seok Kyun. Choi.
// @since 2026-12-02

//go:build !darwin

package diskusage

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
