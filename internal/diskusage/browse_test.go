// @author Seok Kyun. Choi.
// @since 2026-12-04
package diskusage

import (
	"fmt"
	"path/filepath"
	"testing"
)

func childNamed(t *testing.T, n *Node, name string) *Node {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s has no child %q", n.Path, name)
	return nil
}

// A browse tree keeps every directory however deep and small, where the
// default options would stop at MaxDepth and Threshold.
func TestBuildTreeBrowseKeepsEveryDirectory(t *testing.T) {
	dir := t.TempDir()
	deep := writeFile(t, filepath.Join(dir, "a", "b", "c", "d", "e", "f.txt"), 10)
	big := writeFile(t, filepath.Join(dir, "big", "g.bin"), 4*1024*1024)

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 1, Threshold: 0.5, TopN: 10, Browse: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := deep + big; tree.Size != want {
		t.Errorf("Size = %d, want %d", tree.Size, want)
	}
	if tree.Children[0].Name != "big" {
		t.Errorf("first child = %q, want the largest (big)", tree.Children[0].Name)
	}
	n := tree
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		n = childNamed(t, n, name)
		if !n.IsDir || n.Size != deep {
			t.Errorf("%s: IsDir=%v Size=%d, want a directory of %d", n.Path, n.IsDir, n.Size, deep)
		}
	}
	f := childNamed(t, n, "f.txt")
	if f.IsDir || f.Size != deep || f.Path != filepath.Join(dir, "a", "b", "c", "d", "e", "f.txt") {
		t.Errorf("file node = %+v", f)
	}
}

// Of a directory's files only the TopN largest get a node; the others are
// folded into TruncatedN/TruncatedSize, at the root and below it alike.
// Directories are never folded.
func TestBuildTreeBrowseFoldsSmallFiles(t *testing.T) {
	for _, sub := range []string{"", "inner"} {
		t.Run("sub="+sub, func(t *testing.T) {
			dir := t.TempDir()
			base := filepath.Join(dir, sub)
			sizes := map[string]int64{}
			var total int64
			for i := 1; i <= 5; i++ {
				name := fmt.Sprintf("f%d", i)
				sizes[name] = writeFile(t, filepath.Join(base, name), i*64*1024)
				total += sizes[name]
			}
			for i := 1; i <= 3; i++ {
				total += writeFile(t, filepath.Join(base, fmt.Sprintf("d%d", i), "x"), 1)
			}

			tree, err := BuildTree(dir, TreeOptions{TopN: 2, Browse: true})
			if err != nil {
				t.Fatal(err)
			}
			n := tree
			if sub != "" {
				n = childNamed(t, tree, sub)
			}
			if n.Size != total {
				t.Errorf("Size = %d, want %d (folded files still count)", n.Size, total)
			}
			var dirs, files []string
			for _, c := range n.Children {
				if c.IsDir {
					dirs = append(dirs, c.Name)
				} else {
					files = append(files, c.Name)
				}
			}
			if len(dirs) != 3 {
				t.Errorf("directories = %v, want all 3", dirs)
			}
			if len(files) != 2 || files[0] != "f5" || files[1] != "f4" {
				t.Errorf("files = %v, want the two largest [f5 f4]", files)
			}
			if want := sizes["f1"] + sizes["f2"] + sizes["f3"]; n.TruncatedN != 3 || n.TruncatedSize != want {
				t.Errorf("Truncated = %d files / %d bytes, want 3 / %d", n.TruncatedN, n.TruncatedSize, want)
			}
		})
	}
}

// Each file is counted once in a browse walk too.
func TestBuildTreeBrowseVisitsEachFileOnce(t *testing.T) {
	dir := t.TempDir()
	for i := range 7 {
		writeFile(t, filepath.Join(dir, "a", "b", fmt.Sprintf("f%d", i)), 100)
	}
	writeFile(t, filepath.Join(dir, "top"), 100)

	prog := &Progress{}
	if _, err := BuildTree(dir, TreeOptions{TopN: 2, Browse: true, Progress: prog}); err != nil {
		t.Fatal(err)
	}
	if prog.Files() != 8 {
		t.Errorf("files visited = %d, want 8", prog.Files())
	}
}

func TestBuildTreeBrowseTopZeroKeepsEveryFile(t *testing.T) {
	dir := t.TempDir()
	for i := range 15 {
		writeFile(t, filepath.Join(dir, "a", fmt.Sprintf("f%02d", i)), 100)
	}
	tree, err := BuildTree(dir, TreeOptions{TopN: 0, Browse: true})
	if err != nil {
		t.Fatal(err)
	}
	if a := childNamed(t, tree, "a"); len(a.Children) != 15 || a.TruncatedN != 0 {
		t.Errorf("children = %d, truncated = %d, want 15 and 0", len(a.Children), a.TruncatedN)
	}
}
