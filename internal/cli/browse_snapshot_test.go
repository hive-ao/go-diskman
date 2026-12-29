// @author Seok Kyun. Choi.
// @since 2026-12-04
package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/tui"
)

// scanFixture is a folder to scan and a browseScan of it that keeps its
// snapshot under a temporary folder.
func scanFixture(t *testing.T) (root string, b browseScan) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/one.bin", "a/sub/two.bin", "b/three.bin"} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 64*1024), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root, newBrowseScan(filepath.Join(t.TempDir(), "cache"), []string{root}, rootOptions{topN: 10})
}

// counted wraps b.all so a test can tell a scan from a snapshot read.
func counted(b browseScan, n *int) func() (*diskusage.Snapshot, error) {
	return func() (*diskusage.Snapshot, error) {
		*n++
		return b.all(nil)
	}
}

func child(t *testing.T, n *diskusage.Node, name string) *diskusage.Node {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s has no child %q", n.Path, name)
	return nil
}

func TestRescanNeedsInteractive(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--rescan", t.TempDir()})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--rescan") || cliutil.ExitCode(err) != cliutil.ExitCode(cliutil.Usage(errors.New("x"))) {
		t.Errorf("err = %v, want the --rescan usage error", err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may be scanned or printed: %q", out.String())
	}
}

// Only -i reads or writes snapshots: the static, JSON and agent runs leave
// the cache folder alone.
func TestStaticRunsLeaveNoSnapshot(t *testing.T) {
	skipOnWindows(t, "폴더 스캔·-i는 Windows에서 아직 지원하지 않는다")
	root, _ := scanFixture(t)
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	dir := snapshotDir()
	if !strings.HasPrefix(dir, home+string(filepath.Separator)) {
		t.Fatalf("snapshot folder %q is outside the test's home", dir)
	}

	for _, args := range [][]string{{root}, {"--format", "json", root}, {"--agent", root}, {"--no-volume", "-n", "3", root}} {
		cmd := NewRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if out.Len() == 0 {
			t.Errorf("%v printed nothing", args)
		}
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Fatalf("%v: the snapshot folder must not be made (err %v)", args, err)
		}
	}
}

func TestBrowseOpenReusesSnapshot(t *testing.T) {
	root, b := scanFixture(t)
	var warn bytes.Buffer
	scans := 0

	first, saved, err := b.open(false, counted(b, &scans), &warn)
	if err != nil || saved || scans != 1 {
		t.Fatalf("first open: saved %v, scans %d, err %v", saved, scans, err)
	}
	if _, err := os.Stat(b.file); err != nil {
		t.Fatalf("the first scan must be saved: %v", err)
	}

	// The disk changes; the saved scan is shown as it was.
	if err := os.WriteFile(filepath.Join(root, "b", "later.bin"), make([]byte, 256*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	second, saved, err := b.open(false, counted(b, &scans), &warn)
	if err != nil || !saved || scans != 1 {
		t.Fatalf("second open: saved %v, scans %d, err %v", saved, scans, err)
	}
	if second.Trees[0].Size != first.Trees[0].Size || second.Total != first.Total || !second.ScannedAt.Equal(first.ScannedAt) {
		t.Errorf("snapshot: size %d total %d, scanned: size %d total %d", second.Trees[0].Size, second.Total, first.Trees[0].Size, first.Total)
	}
	if got := child(t, child(t, second.Trees[0], "a"), "sub"); got.Path != filepath.Join(root, "a", "sub") {
		t.Errorf("Path = %q", got.Path)
	}

	// --rescan skips the snapshot and replaces it.
	third, saved, err := b.open(true, counted(b, &scans), &warn)
	if err != nil || saved || scans != 2 || third.Trees[0].Size <= first.Trees[0].Size {
		t.Fatalf("--rescan: saved %v, scans %d, size %d, err %v", saved, scans, third.Trees[0].Size, err)
	}
	fourth, saved, err := b.open(false, counted(b, &scans), &warn)
	if err != nil || !saved || scans != 2 || fourth.Trees[0].Size != third.Trees[0].Size {
		t.Fatalf("after --rescan: saved %v, scans %d, err %v", saved, scans, err)
	}
	if warn.Len() != 0 {
		t.Errorf("warnings: %s", warn.String())
	}
}

func TestBrowseOpenKeysByPathsAndTop(t *testing.T) {
	root, b := scanFixture(t)
	dir := filepath.Dir(b.file)
	var warn bytes.Buffer
	scans := 0
	if _, _, err := b.open(false, counted(b, &scans), &warn); err != nil {
		t.Fatal(err)
	}

	sub := filepath.Join(root, "a")
	for name, other := range map[string]browseScan{
		"another --top": newBrowseScan(dir, []string{root}, rootOptions{topN: 3}),
		"another path":  newBrowseScan(dir, []string{sub}, rootOptions{topN: 10}),
		"more paths":    newBrowseScan(dir, []string{root, sub}, rootOptions{topN: 10}),
		"other order":   newBrowseScan(dir, []string{sub, root}, rootOptions{topN: 10}),
	} {
		if other.file == b.file {
			t.Errorf("%s: shares the snapshot file", name)
		}
		n := 0
		if _, saved, err := other.open(false, counted(other, &n), &warn); err != nil || saved || n != 1 {
			t.Errorf("%s: saved %v, scans %d, err %v — must scan", name, saved, n, err)
		}
	}
	// --concurrency does not change the tree, so it shares the snapshot.
	same := newBrowseScan(dir, []string{root}, rootOptions{topN: 10, concurrency: 2})
	if _, saved, err := same.open(false, counted(same, &scans), &warn); err != nil || !saved || scans != 1 {
		t.Errorf("another --concurrency: saved %v, scans %d, err %v", saved, scans, err)
	}
}

func TestBrowseOpenScansWhenSnapshotIsUnusable(t *testing.T) {
	_, b := scanFixture(t)
	var warn bytes.Buffer
	scans := 0

	// A broken file is scanned over, silently, and replaced by a good one.
	if err := os.MkdirAll(filepath.Dir(b.file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.file, []byte("not a snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, saved, err := b.open(false, counted(b, &scans), &warn); err != nil || saved || scans != 1 || warn.Len() != 0 {
		t.Fatalf("broken file: saved %v, scans %d, err %v, warn %q", saved, scans, err, warn.String())
	}
	if _, saved, _ := b.open(false, counted(b, &scans), &warn); !saved || scans != 1 {
		t.Errorf("the broken file must have been replaced: saved %v, scans %d", saved, scans)
	}

	// A snapshot that cannot be written is reported and nothing more.
	blocked := b
	blocked.file = filepath.Join(b.file, "under-a-file", "s.gob")
	snap, saved, err := blocked.open(false, counted(blocked, &scans), &warn)
	if err != nil || saved || snap == nil || !strings.Contains(warn.String(), "저장하지 못했습니다") {
		t.Errorf("unwritable: saved %v, err %v, warn %q", saved, err, warn.String())
	}

	// Without a cache folder nothing is read or saved.
	none := newBrowseScan("", b.roots, rootOptions{topN: 10})
	warn.Reset()
	n := 0
	for range 2 {
		if _, saved, err := none.open(false, counted(none, &n), &warn); err != nil || saved {
			t.Errorf("no cache folder: saved %v, err %v", saved, err)
		}
	}
	if n != 2 || warn.Len() != 0 {
		t.Errorf("no cache folder: scans %d, warn %q", n, warn.String())
	}

	// A scan that fails is the error; nothing is saved for it.
	gone := newBrowseScan(filepath.Dir(b.file), []string{filepath.Join(b.roots[0], "missing")}, rootOptions{topN: 10})
	if _, _, err := gone.open(false, counted(gone, &n), &warn); err == nil {
		t.Error("a path that cannot be scanned must fail")
	}
	if _, err := os.Stat(gone.file); !os.IsNotExist(err) {
		t.Errorf("no snapshot for a failed scan (err %v)", err)
	}
}

// r scans one folder: its sizes are the disk's, and a hard link is shared
// only when both ends lie inside the folder.
func TestBrowseScanDir(t *testing.T) {
	skipOnWindows(t, "폴더 스캔·-i는 Windows에서 아직 지원하지 않는다")
	root, b := scanFixture(t)
	if err := os.Link(filepath.Join(root, "a", "one.bin"), filepath.Join(root, "b", "one-link.bin")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, "a", "one.bin"), filepath.Join(root, "a", "sub", "one-link.bin")); err != nil {
		t.Fatal(err)
	}
	full, err := b.all(nil)
	if err != nil {
		t.Fatal(err)
	}
	wantA := child(t, full.Trees[0], "a")
	if wantA.Shared == 0 {
		t.Fatal("the full scan sees a's link into b")
	}

	a, err := b.dir(filepath.Join(root, "a"), false)
	if err != nil {
		t.Fatal(err)
	}
	if a.Path != wantA.Path || a.Size != wantA.Size || len(a.Children) != len(wantA.Children) {
		t.Errorf("rescanned a = %+v, want size %d", a, wantA.Size)
	}
	if a.Shared != 0 {
		t.Errorf("a.Shared = %d: the link into b is outside the rescan", a.Shared)
	}
	if sub := child(t, a, "sub"); sub.Shared == 0 || sub.Shared != child(t, wantA, "sub").Shared {
		t.Errorf("sub.Shared = %d: the link within a must still count", sub.Shared)
	}
	if _, err := b.dir(filepath.Join(root, "missing"), false); err == nil {
		t.Error("a folder that is gone must fail")
	}
}

// What the screen changed — here an entry moved to the trash — is in the
// snapshot the next -i opens.
func TestBrowseSaveClosed(t *testing.T) {
	root, b := scanFixture(t)
	var warn bytes.Buffer
	scans := 0
	snap, _, err := b.open(false, counted(b, &scans), &warn)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(b.file)
	if err != nil {
		t.Fatal(err)
	}

	tree := snap.Trees[0]
	gone := child(t, tree, "b")
	var kept []*diskusage.Node
	for _, c := range tree.Children {
		if c != gone {
			kept = append(kept, c)
		}
	}
	tree.Children = kept
	tree.Size -= gone.Size
	at := time.Now().Truncate(time.Second)
	res := tui.BrowseResult{
		Trees: snap.Trees, Total: snap.Total - gone.Size, ScannedAt: snap.ScannedAt,
		Rescans: map[string]time.Time{filepath.Join(root, "a"): at}, SharedPartial: true,
	}

	b.saveClosed(res, &warn)
	if after, _ := os.ReadFile(b.file); !bytes.Equal(before, after) {
		t.Fatal("an unchanged screen must not rewrite the snapshot")
	}

	res.Changed = true
	b.saveClosed(res, &warn)
	next, saved, err := b.open(false, counted(b, &scans), &warn)
	if err != nil || !saved || scans != 1 {
		t.Fatalf("reopen: saved %v, scans %d, err %v", saved, scans, err)
	}
	got := next.Trees[0]
	if len(got.Children) != 1 || got.Children[0].Name != "a" || got.Size != tree.Size || next.Total != res.Total {
		t.Errorf("reopened tree: %d children, size %d, total %d", len(got.Children), got.Size, next.Total)
	}
	if !next.SharedPartial || !next.Rescans[filepath.Join(root, "a")].Equal(at) || !next.ScannedAt.Equal(snap.ScannedAt) {
		t.Errorf("reopened header: %+v", next)
	}
	if warn.Len() != 0 {
		t.Errorf("warnings: %s", warn.String())
	}
}
