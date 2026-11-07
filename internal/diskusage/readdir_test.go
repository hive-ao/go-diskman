// @author Seok Kyun. Choi.
// @since 2026-11-07
package diskusage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"testing"
	"time"
)

// mkfifo makes a FIFO at path: open(O_RDONLY) on it blocks until a writer
// shows up, which stands in for a macOS privacy folder whose open() hangs.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadDirLimitedBlocksAndRemembers(t *testing.T) {
	dir := t.TempDir()
	hang := filepath.Join(dir, "hang")
	mkfifo(t, hang)

	start := time.Now()
	if _, err := ReadDirLimited(hang); !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
	if d := time.Since(start); d > OpenTimeout+time.Second {
		t.Errorf("took %v, want about %v", d, OpenTimeout)
	}
	if !slices.Contains(Blocked(), hang) {
		t.Errorf("Blocked() = %v, want %s", Blocked(), hang)
	}

	start = time.Now()
	if _, err := ReadDirLimited(hang); !errors.Is(err, ErrBlocked) || time.Since(start) > time.Second/2 {
		t.Errorf("second read should fail at once, err=%v after %v", err, time.Since(start))
	}
	if !IsBlocked(filepath.Join(hang, "child")) || IsBlocked(filepath.Join(dir, "other")) {
		t.Error("IsBlocked should cover descendants only")
	}
}

func TestWalkDirVisitsOnceAndHonorsSkipDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), 10)
	writeFile(t, filepath.Join(dir, "skip", "b.txt"), 10)
	writeFile(t, filepath.Join(dir, "keep", "c.txt"), 10)

	var got []string
	err := WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		got = append(got, rel)
		if d.IsDir() && d.Name() == "skip" {
			return filepath.SkipDir
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".", "a.txt", "keep", "keep/c.txt", "skip"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("visited %v, want %v", got, want)
	}
}

func TestWalkDirReportsBlockedDirAndContinues(t *testing.T) {
	dir := t.TempDir()
	locked := filepath.Join(dir, "a-locked")
	writeFile(t, filepath.Join(locked, "x.txt"), 10)
	writeFile(t, filepath.Join(dir, "b.txt"), 10)
	blockedMu.Lock()
	blocked[locked] = true
	blockedMu.Unlock()

	var sawBlocked bool
	var files []string
	_ = WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, ErrBlocked) {
			sawBlocked = true
			return nil
		}
		if !d.IsDir() {
			files = append(files, d.Name())
		}
		return nil
	})
	if !sawBlocked || !reflect.DeepEqual(files, []string{"b.txt"}) {
		t.Errorf("sawBlocked=%v files=%v", sawBlocked, files)
	}

	u, err := Measure(dir)
	if err != nil || u.Size == 0 {
		t.Errorf("Measure should skip the blocked dir and still count b.txt: %+v, %v", u, err)
	}
}

func TestGlobSkipsBlockedAndSorts(t *testing.T) {
	dir := t.TempDir()
	mkfifo(t, filepath.Join(dir, "hang"))
	writeFile(t, filepath.Join(dir, "b", "Cache", "f"), 10)
	writeFile(t, filepath.Join(dir, "a", "Cache", "f"), 10)
	writeFile(t, filepath.Join(dir, "c", "Other", "f"), 10)

	got := Glob(filepath.Join(dir, "*", "Cache"))
	want := []string{filepath.Join(dir, "a", "Cache"), filepath.Join(dir, "b", "Cache")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Glob = %v, want %v", got, want)
	}

	// The wildcard after "hang" has to list it, which blocks.
	start := time.Now()
	got = Glob(filepath.Join(dir, "*", "*"))
	if time.Since(start) > OpenTimeout+time.Second {
		t.Errorf("Glob took %v", time.Since(start))
	}
	if len(got) != 3 || !slices.Contains(Blocked(), filepath.Join(dir, "hang")) {
		t.Errorf("Glob = %v, blocked = %v", got, Blocked())
	}
	if _, err := os.Lstat(filepath.Join(dir, "hang")); err != nil {
		t.Fatal(err)
	}
}
