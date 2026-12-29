// @author Seok Kyun. Choi.
// @since 2026-10-23
package diskusage

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMeasureSizeAndNewest(t *testing.T) {
	dir := t.TempDir()
	shallow := filepath.Join(dir, "a.txt")
	deep := filepath.Join(dir, "x", "y", "b.txt")
	want := writeFile(t, shallow, 5000) + writeFile(t, deep, 9000)

	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	recent := time.Now().Add(-1 * time.Hour).Truncate(time.Second)
	for _, p := range []string{dir, shallow, filepath.Join(dir, "x"), filepath.Join(dir, "x", "y")} {
		if err := setTimes(p, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := setTimes(deep, recent); err != nil {
		t.Fatal(err)
	}

	u, err := Measure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if u.Size != want {
		t.Errorf("Size = %d, want %d", u.Size, want)
	}
	if !u.Newest.Equal(recent) {
		t.Errorf("Newest = %v, want %v (deepest file's mtime)", u.Newest, recent)
	}
}

func TestMeasureMissingPath(t *testing.T) {
	u, err := Measure(filepath.Join(t.TempDir(), "gone"))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if u.Size != 0 {
		t.Errorf("Size = %d, want 0", u.Size)
	}
}

func TestNewerThanStopsAtRecentFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "old", "a"), 10)
	writeFile(t, filepath.Join(dir, "x", "y", "recent"), 10)
	old := time.Now().Add(-30 * 24 * time.Hour)
	_ = filepath.Walk(dir, func(p string, _ os.FileInfo, _ error) error { return setTimes(p, old) })
	now := time.Now()
	if err := setTimes(filepath.Join(dir, "x", "y", "recent"), now); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)

	if !NewerThan(dir, cutoff) {
		t.Error("dir with a recent deep file must be newer than cutoff")
	}
	if NewerThan(filepath.Join(dir, "old"), cutoff) {
		t.Error("dir with only old files must not be newer than cutoff")
	}
}

func TestIsMountPoint(t *testing.T) {
	root := "/"
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(t.TempDir()) + `\`
	}
	if !IsMountPoint(root) {
		t.Errorf("%s must be a mount point", root)
	}
	if IsMountPoint(t.TempDir()) {
		t.Error("a temp dir must not be a mount point")
	}
}

func TestContainsSocket(t *testing.T) {
	base := "/tmp" // short on purpose: a unix socket path is limited to ~104 bytes
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "sk")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	writeFile(t, filepath.Join(dir, "plain", "f"), 10)
	if err := os.MkdirAll(filepath.Join(dir, "agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "agent", "s"))
	if err != nil {
		if runtime.GOOS == "windows" {
			// A unix socket path is limited to about 108 bytes: a deep %TEMP% is
			// the machine's, not a fault of the code under test.
			t.Skipf("이 Windows의 임시 폴더 경로가 AF_UNIX 경로 길이 제한을 넘을 수 있다: %v", err)
		}
		t.Fatal(err)
	}
	defer l.Close()

	if !ContainsSocket(filepath.Join(dir, "agent")) {
		t.Error("dir holding a unix socket must be reported")
	}
	if ContainsSocket(filepath.Join(dir, "plain")) {
		t.Error("dir without sockets must not be reported")
	}
}

func TestActiveShallowStopsAtDepth(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a", "b", "c", "d", "deep.txt"), 100)
	writeFile(t, filepath.Join(dir, "a", "near.txt"), 100)
	old := time.Now().Add(-48 * time.Hour)
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, p := range []string{dir, filepath.Join(dir, "a"), filepath.Join(dir, "a", "b"), filepath.Join(dir, "a", "b", "c"),
		filepath.Join(dir, "a", "b", "c", "d"), filepath.Join(dir, "a", "near.txt")} {
		if err := setTimes(p, old); err != nil {
			t.Fatal(err)
		}
	}
	// deep.txt keeps its fresh mtime; it sits four levels below dir.
	if ActiveShallow(dir, cutoff, 2) {
		t.Error("a change below the depth limit must not be seen")
	}
	if !ActiveShallow(dir, cutoff, 5) {
		t.Error("a change within the depth limit must be seen")
	}
	if err := setTimes(filepath.Join(dir, "a", "near.txt"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if !ActiveShallow(dir, cutoff, 2) {
		t.Error("a change at depth 2 must be seen")
	}
}
