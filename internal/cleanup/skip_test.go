// @author Seok Kyun. Choi.
// @since 2026-12-29
package cleanup

import (
	"runtime"
	"testing"
)

// skipOnWindows skips the calling test on Windows, for what only Unix has
// (chmod 000, shell-script fakes) or what Windows does not support yet.
func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(why)
	}
}
