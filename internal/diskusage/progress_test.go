// @author Seok Kyun. Choi.
// @since 2026-11-03
package diskusage

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildTreeProgressMatchesResult(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "top.txt"), 999)
	writeFile(t, filepath.Join(dir, "a", "one.bin"), 12345)
	writeFile(t, filepath.Join(dir, "a", "b", "c", "deep.bin"), 70000)
	prog := &Progress{}

	tree, err := BuildTree(dir, TreeOptions{MaxDepth: 1, Progress: prog})
	if err != nil {
		t.Fatal(err)
	}

	if got := prog.Files(); got != 3 {
		t.Errorf("Files() = %d, want 3", got)
	}
	if got := prog.Bytes(); got != tree.Size {
		t.Errorf("Bytes() = %d, want tree size %d", got, tree.Size)
	}
	if d := prog.Dir(); !strings.HasPrefix(d, filepath.Join(dir, "a")) {
		t.Errorf("Dir() = %q, want a directory under %s", d, filepath.Join(dir, "a"))
	}
}

func TestNilProgressIsSafe(t *testing.T) {
	var p *Progress
	p.addFile(10)
	p.enter("/x")
	if p.Files() != 0 || p.Bytes() != 0 || p.Dir() != "" {
		t.Error("a nil Progress must count nothing")
	}
}
