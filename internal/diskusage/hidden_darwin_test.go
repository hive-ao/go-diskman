// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import "testing"

func TestCountSnapshotLines(t *testing.T) {
	out := "Snapshots for disk /System/Volumes/Data:\n" +
		"com.apple.TimeMachine.2026-12-01-101010.local\n" +
		"com.apple.TimeMachine.2026-12-02-090000.local\n\n"
	if got := countSnapshotLines([]byte(out)); got != 2 {
		t.Errorf("countSnapshotLines = %d, want 2", got)
	}
	if got := countSnapshotLines([]byte("Snapshots for disk /:\n")); got != 0 {
		t.Errorf("countSnapshotLines(no snapshots) = %d, want 0", got)
	}
}

// statfs reports the whole APFS container, so the per-volume figure must be
// positive and no larger than it.
func TestVolumeSpaceUsedIsPerVolume(t *testing.T) {
	used, ok := volumeSpaceUsed("/")
	if !ok {
		t.Skip("getattrlist(ATTR_VOL_SPACEUSED) is not available here")
	}
	container, err := Volume("/")
	if err != nil {
		t.Fatal(err)
	}
	if used <= 0 || used > container.Used {
		t.Errorf("volumeSpaceUsed(/) = %d, want within (0, %d]", used, container.Used)
	}
}
