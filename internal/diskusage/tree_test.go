// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import (
	"path/filepath"
	"testing"
)

// TestBuildTreeExactSizeRegardlessOfDepth guards against the original bug:
// expanding depth by re-walking each level from scratch under-counted
// nothing here, but it did mean a file far below MaxDepth could be visited
// up to MaxDepth times. This asserts sizes stay correct with MaxDepth=1,
// where the file sits four levels past what gets materialized as nodes.
func TestBuildTreeExactSizeRegardlessOfDepth(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, filepath.Join(dir, "a", "b", "c", "d", "e", "f.txt"), 12345)
	b := writeFile(t, filepath.Join(dir, "top.txt"), 999)

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 1, Threshold: 0, TopN: 0})
	if err != nil {
		t.Fatal(err)
	}

	if want := a + b; tree.Size != want {
		t.Errorf("Size = %d, want %d (files deeper than MaxDepth must still be counted)", tree.Size, want)
	}
}

func TestBuildTreeMaxDepthLimitsNodesNotSize(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a", "b", "c.txt"), 100)

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 1, Threshold: 0, TopN: 10})
	if err != nil {
		t.Fatal(err)
	}

	if len(tree.Children) != 1 {
		t.Fatalf("len(Children) = %d, want 1", len(tree.Children))
	}
	a := tree.Children[0]
	if a.Name != "a" {
		t.Fatalf("Children[0].Name = %q, want \"a\"", a.Name)
	}
	if len(a.Children) != 0 {
		t.Error("expected depth-1 child not to have materialized grandchildren when MaxDepth=1")
	}
	if a.Size == 0 {
		t.Error("expected \"a\"'s size to include the file nested inside it beyond MaxDepth")
	}
}

func TestBuildTreeThresholdHidesSmallChildrenButKeepsSize(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "big", "nested", "f.txt"), 2*1024*1024)
	writeFile(t, filepath.Join(dir, "small", "nested", "g.txt"), 1)

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 4, Threshold: 0.5, TopN: 10})
	if err != nil {
		t.Fatal(err)
	}

	var big, small *Node
	for _, c := range tree.Children {
		switch c.Name {
		case "big":
			big = c
		case "small":
			small = c
		}
	}
	if big == nil || small == nil {
		t.Fatal("expected both \"big\" and \"small\" children")
	}
	if len(big.Children) == 0 {
		t.Error("expected \"big\" (dominant share) to have visible children")
	}
	if small.Size == 0 {
		t.Error("expected \"small\"'s size to still be reported even though it's below threshold")
	}
	if len(small.Children) != 0 {
		t.Error("expected \"small\" (below threshold) to have its children hidden")
	}
}

func TestBuildTreeTopNTruncates(t *testing.T) {
	dir := t.TempDir()
	var total int64
	for i := range 5 {
		total += writeFile(t, filepath.Join(dir, string(rune('a'+i))+".txt"), 10)
	}

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 1, Threshold: 1, TopN: 2})
	if err != nil {
		t.Fatal(err)
	}

	if len(tree.Children) != 2 {
		t.Fatalf("len(Children) = %d, want 2", len(tree.Children))
	}
	if tree.TruncatedN != 3 {
		t.Errorf("TruncatedN = %d, want 3", tree.TruncatedN)
	}

	var kept int64
	for _, c := range tree.Children {
		kept += c.Size
	}
	if kept+tree.TruncatedSize != total {
		t.Errorf("kept(%d) + TruncatedSize(%d) = %d, want total %d", kept, tree.TruncatedSize, kept+tree.TruncatedSize, total)
	}
}

// TestBuildSubtreeSkipsVanishedPath covers entries deleted between being
// listed and being walked (common under /tmp). The walk must not fail,
// otherwise scanEntry used to report the whole parent directory as 0B.
func TestBuildSubtreeSkipsVanishedPath(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")

	if _, err := buildSubtree(gone, "gone", 1, &walkState{}); err != nil {
		t.Errorf("buildSubtree on a vanished path returned %v, want nil", err)
	}
}
