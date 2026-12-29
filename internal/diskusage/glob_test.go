// @author Seok Kyun. Choi.
// @since 2026-12-29
package diskusage

import (
	"path/filepath"
	"reflect"
	"testing"
)

// Glob must work on an absolute path whatever its root looks like: "/" on
// Unix, "C:\" on Windows. A wildcard component lists a directory; a plain one
// is only looked up.
func TestGlobWildcardMatchesSorted(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "b", "Cache", "f"), 10)
	writeFile(t, filepath.Join(dir, "a", "Cache", "f"), 10)
	writeFile(t, filepath.Join(dir, "c", "Other", "f"), 10)

	got := Glob(filepath.Join(dir, "*", "Cache"))
	want := []string{filepath.Join(dir, "a", "Cache"), filepath.Join(dir, "b", "Cache")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Glob = %v, want %v", got, want)
	}
}

func TestGlobPlainPathIsLookedUpNotListed(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a", "Cache", "f"), 10)

	exists := filepath.Join(dir, "a", "Cache")
	if got := Glob(exists); !reflect.DeepEqual(got, []string{exists}) {
		t.Errorf("Glob(existing) = %v, want [%s]", got, exists)
	}
	if got := Glob(filepath.Join(dir, "a", "Missing")); got != nil {
		t.Errorf("Glob(missing) = %v, want nil", got)
	}
	if got := Glob(filepath.Join(dir, "none", "*", "Cache")); got != nil {
		t.Errorf("Glob under a missing directory = %v, want nil", got)
	}
}
