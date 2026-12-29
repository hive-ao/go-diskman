// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An archive keeps its files' old write times when it is unpacked, so a
// folder created a minute ago can look weeks old. timeOf takes the later of
// write and creation time to keep such a folder from being called stale.
func TestTimeOfIsTheLaterOfWriteAndCreationTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	writeFile(t, path, 10)
	old := time.Now().Add(-72 * time.Hour)

	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := timeOf(info); time.Since(got) > time.Hour {
		t.Errorf("only the write time is old: timeOf = %v, want the recent creation time", got)
	}

	if err := setTimes(path, old); err != nil {
		t.Fatal(err)
	}
	if info, err = os.Lstat(path); err != nil {
		t.Fatal(err)
	}
	if got := timeOf(info); got.Sub(old).Abs() > time.Second {
		t.Errorf("both times are old: timeOf = %v, want %v", got, old)
	}
}

func TestDiskUsageIsTheLogicalSizeOnWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if got := writeFile(t, path, 12345); got != 12345 {
		t.Errorf("diskUsage = %d, want 12345", got)
	}
}

func TestVolumeReportsTheDriveOfAPath(t *testing.T) {
	dir := t.TempDir()
	v, err := Volume(dir)
	if err != nil {
		t.Fatal(err)
	}
	if v.Total <= 0 || v.Used <= 0 || v.Used > v.Total || v.Avail < 0 || v.Avail > v.Total {
		t.Errorf("implausible volume figures: %+v", v)
	}
	if want := filepath.VolumeName(dir); v.Mount[:len(want)] != want {
		t.Errorf("Mount = %q, want it on drive %q", v.Mount, want)
	}
}
