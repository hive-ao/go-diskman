// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// isMountPoint is a variable so tests can simulate a mount.
var isMountPoint = diskusage.IsMountPoint

// forbiddenRel are paths under Home that no rule may target as a whole.
var forbiddenRel = []string{
	"",
	"Library",
	"Library/Caches",
	"Library/Application Support",
	"Library/Containers",
	"Documents",
	"Desktop",
	"Downloads",
}

// realPath resolves symlinks in p; a path that does not exist is returned
// cleaned so comparisons still work.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// ownedByMe reports whether the current user owns p.
func ownedByMe(p string) bool {
	info, err := os.Lstat(p)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

func within(p, root string) bool {
	return p != root && strings.HasPrefix(p, root+string(filepath.Separator))
}

// checkPath rejects anything a rule must never delete: a symlink itself,
// a mount point (deleting it would empty the mounted volume), a path whose
// real location is outside Home, TmpDir and UserXDir, or one of the forbidden roots
// (Home, ~/Library, ~/Library/Caches, ..., TmpDir).
func checkPath(path string, env Env) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return errors.New("심볼릭 링크는 대상이 아님")
	}

	real := realPath(path)
	if isMountPoint(real) {
		return errors.New("마운트 지점은 대상이 아님")
	}
	home := realPath(env.Home)
	tmp := realPath(env.TmpDir)

	if real == tmp {
		return errors.New("금지 경로")
	}
	for _, rel := range forbiddenRel {
		if real == filepath.Join(home, rel) {
			return errors.New("금지 경로")
		}
	}
	if env.UserXDir != "" && within(real, realPath(env.UserXDir)) {
		return nil
	}
	if !within(real, home) && !within(real, tmp) {
		return fmt.Errorf("허용 범위 밖: %s", real)
	}
	return nil
}
