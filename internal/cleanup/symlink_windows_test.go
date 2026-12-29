// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// needSymlinks skips the calling test when this Windows session cannot make a
// symlink: it takes Developer Mode or an elevated process. A junction needs
// neither, and mkJunction is what the Windows tests of the link guards use.
func needSymlinks(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		t.Skipf("이 Windows 세션은 심볼릭 링크를 만들 수 없다(개발자 모드나 관리자 권한 필요): %v", err)
	}
}

// mkJunction makes link a directory junction to target (mklink /J, which needs
// no privilege).
func mkJunction(t *testing.T, target, link string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J %s %s: %v: %s", link, target, err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) }) // a junction is removed without touching its target
}

// forbiddenSampleRel is a folder under Home that no rule may take whole.
const forbiddenSampleRel = `AppData\Local`
