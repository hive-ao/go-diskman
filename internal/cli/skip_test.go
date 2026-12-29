// @author Seok Kyun. Choi.
// @since 2026-12-29
package cli

import (
	"path/filepath"
	"runtime"
	"testing"
)

// skipOnWindows skips the calling test on Windows, for what only Unix has or
// what Windows does not support yet (the folder scan, mem, the stale group).
func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(why)
	}
}

// setHome makes home the home directory of this process for the test. Unix
// reads HOME; Windows reads USERPROFILE for os.UserHomeDir and LOCALAPPDATA
// for os.UserCacheDir. Without them a Windows test would work in the real
// profile.
func setHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}
