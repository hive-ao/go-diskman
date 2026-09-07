// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFile creates a file of size bytes, returning its actual on-disk
// usage (as diskUsage would report it) so tests don't hardcode filesystem
// block-size assumptions.
func writeFile(t *testing.T, path string, size int) int64 {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return diskUsage(info)
}
