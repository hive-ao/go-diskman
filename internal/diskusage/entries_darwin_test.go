// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// cloneFile makes dst an APFS clone of src, creating its directory. The test
// is skipped where the volume cannot clone.
func cloneFile(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := unix.Clonefile(src, dst, 0); err != nil {
		t.Skipf("clonefile is not available here: %v", err)
	}
}

// The bulk listing must say the same as readdir plus lstat about everything
// the walk relies on.
func TestListDirMatchesLstat(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "plain.bin"), 12345)
	writeFile(t, filepath.Join(dir, "sub", "x.bin"), 100)
	link(t, filepath.Join(dir, "plain.bin"), filepath.Join(dir, "hard.bin"))
	if err := os.Symlink("plain.bin", filepath.Join(dir, "sym")); err != nil {
		t.Fatal(err)
	}

	got, err := listDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := listDirStat(dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := func(es []entryInfo) []entryInfo {
		slices.SortFunc(es, func(a, b entryInfo) int {
			if a.name < b.name {
				return -1
			}
			return 1
		})
		return es
	}
	got, want = byName(got), byName(want)
	if len(got) != len(want) {
		t.Fatalf("bulk listed %d entries, lstat %d", len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.name != w.name || g.mode != w.mode || g.dev != w.dev || g.ino != w.ino {
			t.Errorf("%s: bulk %+v, lstat %+v", w.name, g, w)
		}
		if g.isRegular() && (g.size != w.size || g.multi != w.multi) {
			t.Errorf("%s: bulk size=%d multi=%v, lstat size=%d multi=%v", w.name, g.size, g.multi, w.size, w.multi)
		}
	}
}

func TestCloneSharedAcrossFolders(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 200000)
	cloneFile(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "b", "f.bin"))
	own := writeFile(t, filepath.Join(dir, "b", "own.bin"), 5000)

	entries, err := listDir(filepath.Join(dir, "b"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e entryInfo) bool { _, _, ok := e.cloneShared(); return ok }) {
		t.Skip("this volume does not report clone attributes")
	}

	trees, totals := scan(t, allNodes, dir)
	root := trees[0]
	a, b := child(t, root, "a"), child(t, root, "b")

	// Both clones count their blocks, so each folder is "size" big but a
	// fully shared clone holds nothing of its own.
	if a.Size != size || b.Size != size+own {
		t.Fatalf("sizes a=%d b=%d, want %d and %d", a.Size, b.Size, size, size+own)
	}
	if a.SharedClone != size || b.SharedClone != size || a.Shared != size || b.Shared != size {
		t.Errorf("clone shared a=%d b=%d, want %d each", a.SharedClone, b.SharedClone, size)
	}
	if a.SharedHardlink != 0 || root.Shared != 0 {
		t.Errorf("hardlink share a=%d, root.Shared=%d, want 0 (both clones are inside the root)", a.SharedHardlink, root.Shared)
	}
	if want := size + own; totals.Total != want || totals.Unique[0] != want {
		t.Errorf("Total=%d Unique=%v, want %d (the shared blocks are counted once)", totals.Total, totals.Unique, want)
	}
	if root.Size != 2*size+own {
		t.Errorf("root.Size = %d, want %d (every file still counts its own allocation)", root.Size, 2*size+own)
	}
}

func TestCloneInOneFolderIsNotShared(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 200000)
	cloneFile(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "a", "g.bin"))

	trees, totals := scan(t, allNodes, dir)
	a := child(t, trees[0], "a")
	if a.Shared != 0 {
		t.Errorf("a.Shared = %d, want 0 (both clones live in a)", a.Shared)
	}
	if totals.Total != size {
		t.Errorf("Total = %d, want %d", totals.Total, size)
	}
}

func TestCloneSharedAcrossScanPaths(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 200000)
	cloneFile(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "b", "f.bin"))

	trees, totals := scan(t, allNodes, filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	for _, tree := range trees {
		if tree.Shared != size || tree.SharedClone != size {
			t.Errorf("%s: Shared=%d SharedClone=%d, want %d", tree.Path, tree.Shared, tree.SharedClone, size)
		}
	}
	if totals.Total != size {
		t.Errorf("Total = %d, want %d (one set of blocks)", totals.Total, size)
	}
}
