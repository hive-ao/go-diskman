// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"io/fs"
	"os"
	"strings"
	"syscall"
)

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

// ownedByMe reports whether the current user owns p.
func ownedByMe(p string) bool {
	info, err := os.Lstat(p)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// samePath reports whether a and b name the same path; Unix paths are case
// sensitive.
func samePath(a, b string) bool { return a == b }

// hasPathPrefix reports whether p starts with prefix.
func hasPathPrefix(p, prefix string) bool { return strings.HasPrefix(p, prefix) }

// isLink reports whether info is a link that must not be followed.
func isLink(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

// checkAncestors has nothing to check on Unix: realPath resolves every
// symlink above a path, so checkPath already judges where it really lives.
func checkAncestors(string, Env) error { return nil }

// removeFailed turns the error of a failed os.Remove into what removeTree
// reports: whether the entry was kept, and the error that still counts. Unix
// deletes open files without complaint, so nothing is ever kept for being
// busy: a missing or permission-denied entry is skipped, anything else is an
// error.
func removeFailed(err error) (kept bool, rest error) {
	return false, ignoreGone(err)
}
