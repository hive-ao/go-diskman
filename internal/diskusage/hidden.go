// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

// HiddenCauses lists what is known to hold space a scan cannot see. Each
// field is left zero when it does not apply or could not be read.
type HiddenCauses struct {
	// PermissionDenied is the number of entries the walk could not read.
	PermissionDenied int `json:"permissionDenied,omitempty"`
	// LocalSnapshots is the number of local snapshots kept on the volume
	// (macOS only).
	LocalSnapshots int `json:"localSnapshots,omitempty"`
	// Purgeable is space the system counts as used but will free on demand
	// (macOS only).
	Purgeable int64 `json:"purgeable,omitempty"`
}

// MeasureHidden sets tree.VolumeUsed and, from it, tree.Hidden: the part of
// the volume's used space the scan did not account for, along with the
// likely causes. unique is the tree's size with hard links counted once
// (Totals.Unique).
//
// It does nothing unless tree's path is a mount point: a volume's used space
// covers the whole volume, so comparing it with a subdirectory would call
// everything outside that directory hidden.
//
// Hidden is left zero when the scan adds up to more than the volume uses.
// That happens with copy-on-write clones, which report their full size per
// file while sharing blocks on disk; callers can tell from VolumeUsed being
// smaller than unique.
func MeasureHidden(tree *Node, unique int64) {
	if !isMountRoot(tree.Path) {
		return
	}
	used, ok := volumeUsed(tree.Path)
	if !ok {
		return
	}
	tree.VolumeUsed = used
	if used <= unique {
		return
	}
	tree.Hidden = used - unique

	causes := hiddenCauses(tree.Path)
	causes.PermissionDenied = tree.PermissionDenied
	if causes != (HiddenCauses{}) {
		tree.HiddenCauses = &causes
	}
}
