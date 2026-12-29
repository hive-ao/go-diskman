// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// link makes newPath a hard link to oldPath, creating its directory.
func link(t *testing.T, oldPath, newPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows는 하드링크 공유 몫을 세지 않는다(스캔은 아직 미지원)")
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(oldPath, newPath); err != nil {
		t.Skipf("hard links are not available here: %v", err)
	}
}

// scan builds one tree per path with a shared recorder and resolves them.
func scan(t *testing.T, opts TreeOptions, paths ...string) ([]*Node, Totals) {
	t.Helper()
	opts.Links = NewLinks()
	var trees []*Node
	for _, p := range paths {
		tree, err := BuildTree(p, opts)
		if err != nil {
			t.Fatal(err)
		}
		trees = append(trees, tree)
	}
	return trees, Resolve(trees, opts.Links)
}

func child(t *testing.T, n *Node, name string) *Node {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s has no child %q", n.Path, name)
	return nil
}

var allNodes = TreeOptions{MaxDepth: 4, Threshold: 0, TopN: 0}

func TestResolveSharedAcrossFolders(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 20000)
	link(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "b", "f.bin"))
	own := writeFile(t, filepath.Join(dir, "b", "own.bin"), 5000)

	trees, totals := scan(t, allNodes, dir)
	root := trees[0]
	a, b := child(t, root, "a"), child(t, root, "b")

	if a.Size != size || b.Size != size+own {
		t.Errorf("sizes a=%d b=%d, want %d and %d (each folder still counts the file)", a.Size, b.Size, size, size+own)
	}
	if a.Shared != size || b.Shared != size {
		t.Errorf("shared a=%d b=%d, want %d each", a.Shared, b.Shared, size)
	}
	if root.Shared != 0 {
		t.Errorf("root.Shared = %d, want 0 (both links are inside it)", root.Shared)
	}
	if want := size + own; totals.Total != want || totals.Unique[0] != want {
		t.Errorf("Total=%d Unique=%d, want %d (the linked file once)", totals.Total, totals.Unique[0], want)
	}
}

func TestResolveLinksInsideOneFolderAreNotShared(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 20000)
	link(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "a", "g.bin"))

	trees, totals := scan(t, allNodes, dir)
	a := child(t, trees[0], "a")

	if a.Shared != 0 {
		t.Errorf("a.Shared = %d, want 0", a.Shared)
	}
	if a.Size != 2*size {
		t.Errorf("a.Size = %d, want %d", a.Size, 2*size)
	}
	if totals.Total != size {
		t.Errorf("Total = %d, want %d", totals.Total, size)
	}
}

// Files directly under the scanned path are nodes themselves, so a link
// next to its twin is shared from the file's point of view.
func TestResolveSharedOnFileNodes(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "f.bin"), 20000)
	link(t, filepath.Join(dir, "f.bin"), filepath.Join(dir, "g.bin"))

	trees, totals := scan(t, allNodes, dir)

	if f := child(t, trees[0], "f.bin"); f.Shared != size {
		t.Errorf("file node Shared = %d, want %d", f.Shared, size)
	}
	if trees[0].Shared != 0 || totals.Total != size {
		t.Errorf("root Shared=%d Total=%d, want 0 and %d", trees[0].Shared, totals.Total, size)
	}
}

func TestResolveSharedAcrossPaths(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 20000)
	link(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "b", "sub", "f.bin"))

	trees, totals := scan(t, allNodes, filepath.Join(dir, "a"), filepath.Join(dir, "b"))

	for _, tree := range trees {
		if tree.Size != size || tree.Shared != size {
			t.Errorf("%s: Size=%d Shared=%d, want %d and %d", tree.Path, tree.Size, tree.Shared, size, size)
		}
	}
	if totals.Total != size {
		t.Errorf("Total = %d, want %d (one file given through two paths)", totals.Total, size)
	}
	if totals.Unique[0] != size || totals.Unique[1] != size {
		t.Errorf("Unique = %v, want %d each", totals.Unique, size)
	}
}

// Links deeper than MaxDepth have no node of their own; they must still be
// attributed to the nearest node that was kept.
func TestResolveUsesPathsNotNodes(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "x", "y", "f.bin"), 20000)
	link(t, filepath.Join(dir, "a", "x", "y", "f.bin"), filepath.Join(dir, "b", "p", "q", "f.bin"))

	trees, totals := scan(t, TreeOptions{MaxDepth: 1, Threshold: 0, TopN: 0}, dir)
	a, b := child(t, trees[0], "a"), child(t, trees[0], "b")

	if a.Shared != size || b.Shared != size {
		t.Errorf("shared a=%d b=%d, want %d each", a.Shared, b.Shared, size)
	}
	if totals.Total != size {
		t.Errorf("Total = %d, want %d", totals.Total, size)
	}
}

func TestResolveOverlappingPathsCountOnce(t *testing.T) {
	dir := t.TempDir()
	size := writeFile(t, filepath.Join(dir, "a", "f.bin"), 20000)
	link(t, filepath.Join(dir, "a", "f.bin"), filepath.Join(dir, "b", "f.bin"))
	plain := writeFile(t, filepath.Join(dir, "a", "plain.bin"), 7000)

	_, totals := scan(t, allNodes, dir, filepath.Join(dir, "a"), dir)

	if want := size + plain; totals.Total != want {
		t.Errorf("Total = %d, want %d (the nested and repeated paths add nothing)", totals.Total, want)
	}
	if want := []int64{size + plain, size + plain, size + plain}; fmt.Sprint(totals.Unique) != fmt.Sprint(want) {
		t.Errorf("Unique = %v, want %v", totals.Unique, want)
	}
}

// The walk is parallel, so links are recorded in a different order each
// run; the outcome must not depend on it.
func TestResolveIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	for i := range 40 {
		src := filepath.Join(dir, fmt.Sprintf("d%02d", i%8), fmt.Sprintf("f%02d.bin", i))
		writeFile(t, src, 1000+i*4096)
		link(t, src, filepath.Join(dir, fmt.Sprintf("d%02d", (i+3)%8), "in", fmt.Sprintf("l%02d.bin", i)))
	}

	snapshot := func() string {
		trees, totals := scan(t, allNodes, dir)
		out := fmt.Sprint(totals.Total, totals.Unique)
		for _, c := range trees[0].Children {
			out += fmt.Sprintf(" %s=%d/%d", c.Name, c.Size, c.Shared)
		}
		return out
	}
	first := snapshot()
	for range 5 {
		if got := snapshot(); got != first {
			t.Fatalf("results differ between runs:\n%s\n%s", first, got)
		}
	}
}

func TestBuildTreeCountsPermissionDenied(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything; nothing is denied")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows에는 chmod 000이 없다")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "open", "f.bin"), 100)
	locked := filepath.Join(dir, "top", "locked")
	writeFile(t, filepath.Join(locked, "secret.bin"), 100)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	tree, err := BuildTree(dir, allNodes)
	if err != nil {
		t.Fatal(err)
	}
	if tree.PermissionDenied != 1 {
		t.Errorf("PermissionDenied = %d, want 1", tree.PermissionDenied)
	}
	if top := child(t, tree, "top"); top.PermissionDenied != 0 {
		t.Errorf("only the scanned root carries the count, got %d on a child", top.PermissionDenied)
	}
}

func TestParentPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("parentPath는 유닉스 경로용(스캔은 아직 미지원)")
	}
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a", "/", true},
		{"/", "", false},
		{"rel", "", false},
	}
	for _, c := range cases {
		got, ok := parentPath(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parentPath(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestIsMountRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows의 마운트 루트는 mounts_windows_test.go가 본다")
	}
	if !isMountRoot("/") {
		t.Error(`isMountRoot("/") = false, want true`)
	}
	if dir := filepath.Join(t.TempDir(), "sub"); isMountRoot(dir) {
		t.Errorf("isMountRoot(%q) = true, want false", dir)
	}
}

// A directory that is not a mount point must never get a hidden figure: the
// volume's used space would dwarf it.
func TestMeasureHiddenOnlyOnMountRoot(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "f.bin"), 100)
	tree, err := BuildTree(dir, allNodes)
	if err != nil {
		t.Fatal(err)
	}
	MeasureHidden(tree, tree.Size)
	if tree.Hidden != 0 || tree.HiddenCauses != nil {
		t.Errorf("Hidden = %d, causes = %v; want none", tree.Hidden, tree.HiddenCauses)
	}
}
