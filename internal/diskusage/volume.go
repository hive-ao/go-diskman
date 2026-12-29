// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

// VolumeInfo summarizes the filesystem a path lives on, mirroring `df`.
type VolumeInfo struct {
	Path  string `json:"path"`
	Total int64  `json:"total"`
	Used  int64  `json:"used"`
	Avail int64  `json:"avail"`
	// VolumeUsed is the bytes this volume alone occupies. On APFS Used is the
	// whole container, so it differs; 0 (omitted) when the platform has no
	// per-volume figure or it equals Used.
	VolumeUsed int64 `json:"volumeUsed,omitempty"`
	// Mount is the mount point the path lives on; the key for telling
	// volumes apart (APFS volumes of one container share Total).
	Mount string `json:"-"`
}

// UsedFraction returns the fraction (0-1) of the volume currently in use.
func (v VolumeInfo) UsedFraction() float64 {
	if v.Total == 0 {
		return 0
	}
	return float64(v.Used) / float64(v.Total)
}
