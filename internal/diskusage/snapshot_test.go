// @author Seok Kyun. Choi.
// @since 2026-12-04
package diskusage

import (
	"encoding/gob"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// snapshotFixture scans a small tree with a hard link across two folders and
// more files than --top keeps, and returns it as a snapshot.
func snapshotFixture(t *testing.T) *Snapshot {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows는 하드링크 공유 몫을 세지 않는다(스캔은 아직 미지원)")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "a", "deep", "er", "x.bin"), 64*1024)
	writeFile(t, filepath.Join(dir, "a", "one.bin"), 32*1024)
	writeFile(t, filepath.Join(dir, "a", "two.bin"), 16*1024)
	writeFile(t, filepath.Join(dir, "a", "three.bin"), 8*1024)
	writeFile(t, filepath.Join(dir, "b", "y.bin"), 128*1024)
	if err := os.Link(filepath.Join(dir, "b", "y.bin"), filepath.Join(dir, "a", "y-link.bin")); err != nil {
		t.Fatal(err)
	}

	links := NewLinks()
	tree, err := BuildTree(dir, TreeOptions{TopN: 2, Browse: true, Links: links})
	if err != nil {
		t.Fatal(err)
	}
	totals := Resolve([]*Node{tree}, links)
	// Values a mount root would carry: they must survive the round trip too.
	tree.PermissionDenied, tree.VolumeUsed, tree.Hidden = 3, 1<<30, 1<<20
	tree.HiddenCauses = &HiddenCauses{PermissionDenied: 3, LocalSnapshots: 2, Purgeable: 4096}

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	return &Snapshot{
		ScannedAt: now, Rescans: map[string]time.Time{filepath.Join(dir, "a"): now.Add(time.Minute)},
		SharedPartial: true, Roots: []string{dir}, TopN: 2, Total: totals.Total, Trees: []*Node{tree},
	}
}

// checkPaths fails unless every node's Path is its parent's joined with its
// name — the rule a snapshot relies on to leave Path out of the file.
func checkPaths(t *testing.T, n *Node) {
	t.Helper()
	for _, c := range n.Children {
		if want := filepath.Join(n.Path, c.Name); c.Path != want {
			t.Fatalf("Path = %q, want %q (parent joined with name)", c.Path, want)
		}
		checkPaths(t, c)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	want := snapshotFixture(t)
	tree := want.Trees[0]
	if tree.Name != tree.Path {
		t.Fatalf("root Name %q != Path %q", tree.Name, tree.Path)
	}
	checkPaths(t, tree)
	a := childNamed(t, tree, "a")
	if a.Shared == 0 || a.TruncatedN == 0 {
		t.Fatalf("fixture must have a shared and a folded folder: %+v", a)
	}

	file := filepath.Join(t.TempDir(), "cache", SnapshotName(want.Roots, want.TopN))
	if err := SaveSnapshot(file, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSnapshot(file, want.Roots, want.TopN)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("loaded snapshot differs from the saved one:\n got %+v\nwant %+v", got, want)
	}
	if !got.ScannedAt.Equal(want.ScannedAt) || !got.Rescans[a.Path].Equal(want.Rescans[a.Path]) {
		t.Errorf("times: %v %v", got.ScannedAt, got.Rescans)
	}

	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("snapshot file mode = %v (%v), want 0600", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(filepath.Dir(file)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("snapshot folder mode = %v (%v), want 0700", info.Mode().Perm(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestSnapshotNameDependsOnPathsOrderAndTop(t *testing.T) {
	base := SnapshotName([]string{"/a", "/b"}, 10)
	if base != SnapshotName([]string{"/a", "/b"}, 10) {
		t.Error("the same paths and --top must give the same file")
	}
	for name, other := range map[string]string{
		"other path":   SnapshotName([]string{"/a", "/c"}, 10),
		"other order":  SnapshotName([]string{"/b", "/a"}, 10),
		"fewer paths":  SnapshotName([]string{"/a"}, 10),
		"other --top":  SnapshotName([]string{"/a", "/b"}, 0),
		"joined paths": SnapshotName([]string{"/a\n/b"}, 10),
	} {
		if name != "joined paths" && other == base {
			t.Errorf("%s: same file name %s", name, other)
		}
	}
	if len(base) != len("browse-")+16+len(".gob") {
		t.Errorf("name = %q", base)
	}
}

func TestLoadSnapshotRefusesWhatItCannotTrust(t *testing.T) {
	snap := snapshotFixture(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "s.gob")
	if err := SaveSnapshot(file, snap); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadSnapshot(filepath.Join(dir, "missing.gob"), snap.Roots, snap.TopN); !os.IsNotExist(err) {
		t.Errorf("missing file: err = %v, want not-exist", err)
	}
	if _, err := LoadSnapshot(file, snap.Roots, snap.TopN+1); err == nil {
		t.Error("another --top must be refused")
	}
	if _, err := LoadSnapshot(file, []string{"/elsewhere"}, snap.TopN); err == nil {
		t.Error("other paths must be refused")
	}

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"empty":     nil,
		"garbage":   []byte("this is not a snapshot at all"),
		"truncated": raw[:len(raw)/2],
	} {
		broken := filepath.Join(dir, name+".gob")
		if err := os.WriteFile(broken, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSnapshot(broken, snap.Roots, snap.TopN); err == nil {
			t.Errorf("%s file must be refused", name)
		}
	}

	// A header of another version (or another program) stops the read before
	// the tree, whatever follows it.
	for name, head := range map[string]snapshotHeader{
		"version": {Magic: snapshotMagic, Version: SnapshotVersion + 1, Roots: snap.Roots, TopN: snap.TopN},
		"magic":   {Magic: "something-else", Version: SnapshotVersion, Roots: snap.Roots, TopN: snap.TopN},
	} {
		other := filepath.Join(dir, name+".gob")
		f, err := os.Create(other)
		if err != nil {
			t.Fatal(err)
		}
		if err := gob.NewEncoder(f).Encode(head); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if _, err := LoadSnapshot(other, snap.Roots, snap.TopN); err == nil {
			t.Errorf("another %s must be refused", name)
		}
	}
}
