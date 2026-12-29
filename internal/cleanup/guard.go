// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// isMountPoint is a variable so tests can simulate a mount.
var isMountPoint = diskusage.IsMountPoint

// realPath resolves symlinks in p; a path that does not exist is returned
// cleaned so comparisons still work.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// isTopPath reports whether p has no parent left to walk up to: the root of a
// filesystem ("/", "C:\" or a network share) or the "." of a relative path.
// A loop that climbs with filepath.Dir must stop here; testing for "/" alone
// never ends on Windows, where the parent of "C:\" is "C:\".
func isTopPath(p string) bool {
	return p == "/" || p == "." || filepath.Dir(p) == p
}

// within reports whether p lies strictly below root.
func within(p, root string) bool {
	return !samePath(p, root) && hasPathPrefix(p, root+string(filepath.Separator))
}

// checkPath rejects anything a rule must never delete: a symlink itself
// (on Windows also a junction or any other reparse point, and a path with
// one above it), a mount point (deleting it would empty the mounted volume),
// a path whose real location is outside Home, TmpDir and UserXDir, or one of
// the forbidden roots (Home, ~/Library, ~/Library/Caches, ..., TmpDir).
func checkPath(path string, env Env) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if isLink(info) {
		return errors.New("심볼릭 링크는 대상이 아님")
	}
	if err := checkAncestors(path, env); err != nil {
		return err
	}

	real := realPath(path)
	if isMountPoint(real) {
		return errors.New("마운트 지점은 대상이 아님")
	}
	home := realPath(env.Home)
	tmp := realPath(env.TmpDir)

	if samePath(real, tmp) {
		return errors.New("금지 경로")
	}
	for _, rel := range forbiddenRel {
		if samePath(real, filepath.Join(home, rel)) {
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
