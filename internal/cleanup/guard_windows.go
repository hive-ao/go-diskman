// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

// forbiddenRel are paths under Home that no rule may target as a whole. A rule
// may reach below them (AppData\Local\go-build) but never take the folder.
var forbiddenRel = []string{
	"",
	"AppData",
	`AppData\Local`,
	`AppData\LocalLow`,
	`AppData\Roaming`,
	"Documents",
	"Desktop",
	"Downloads",
	"OneDrive",
	"Pictures",
	"Videos",
	"Music",
}

var (
	meOnce sync.Once
	meSID  *windows.SID
)

// currentSID returns the SID of the user this process runs as, or nil.
func currentSID() *windows.SID {
	meOnce.Do(func() {
		if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
			meSID = u.User.Sid
		}
	})
	return meSID
}

// ownedByMe reports whether the current user owns p. Something created by an
// elevated process is owned by the Administrators group and counts as not
// mine: it is left alone.
func ownedByMe(p string) bool {
	me := currentSID()
	if me == nil {
		return false
	}
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	return windows.EqualSid(owner, me)
}

// foldPath puts a path into the form Windows compares paths in: "\" for "/"
// (both separate components) and lower case (Windows paths are case
// insensitive).
func foldPath(p string) string {
	return strings.ToLower(strings.ReplaceAll(p, "/", `\`))
}

// samePath reports whether a and b name the same path.
func samePath(a, b string) bool { return foldPath(a) == foldPath(b) }

// hasPathPrefix reports whether p starts with prefix.
func hasPathPrefix(p, prefix string) bool {
	return strings.HasPrefix(foldPath(p), foldPath(prefix))
}

// isLink reports whether info is a link that must not be followed: a symlink,
// or a junction or any other reparse point. Go reports a junction as
// ModeIrregular (older versions as ModeSymlink), and whether it also sets
// ModeDir has changed between versions, so the file attribute is read too.
func isLink(info fs.FileInfo) bool {
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return true
	}
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && d != nil && d.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// checkAncestors refuses a path with a junction or symlink between it and
// the root it lies under. EvalSymlinks does not resolve a junction, so a path
// can look like it lies below Home while a link above it sends it elsewhere.
// The root is Home when the path is below it — also for a path in Temp, so a
// junction at AppData or AppData\Local is seen too — and TmpDir only for a
// Temp folder that lies outside Home.
func checkAncestors(path string, env Env) error {
	if env.Home == "" {
		return errors.New("홈 폴더를 알 수 없음")
	}
	p, home, tmp := filepath.Clean(path), filepath.Clean(env.Home), ""
	if env.TmpDir != "" {
		tmp = filepath.Clean(env.TmpDir)
	}
	stop, ok := rootOf(p, home, tmp)
	if !ok {
		// Not below a root as spelled. The same folder can be spelled two ways —
		// C:\Users\LONGUS~1 in one environment variable, C:\Users\LongUser in
		// another — and since EvalSymlinks does not resolve a junction, calling
		// the path outside here would skip the walk for a path that a junction
		// sends elsewhere. So compare the long forms before deciding. (Only here:
		// a path below its root as spelled, the usual case, costs nothing extra.)
		p, home = longPath(p), longPath(home)
		if tmp != "" {
			tmp = longPath(tmp)
		}
		if stop, ok = rootOf(p, home, tmp); !ok {
			return nil // below neither root: the range check in checkPath refuses it
		}
	}
	for cur := filepath.Dir(p); !samePath(cur, stop); {
		info, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if isLink(info) {
			return fmt.Errorf("상위 경로에 junction·심볼릭 링크가 있음: %s", cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil // the top of the drive without meeting the root: cannot happen below it
		}
		cur = parent
	}
	return nil
}

// rootOf returns the root p lies under: Home, or a TmpDir that lies outside Home.
func rootOf(p, home, tmp string) (string, bool) {
	switch {
	case within(p, home):
		return home, true
	case tmp != "" && within(p, tmp):
		return tmp, true
	}
	return "", false
}

// longPath expands the 8.3 short names in p ("C:\Users\LONGUS~1" becomes
// "C:\Users\LongUser"). A path that does not exist, or any error, gives p back.
func longPath(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 {
			return p
		}
		if int(n) >= len(buf) {
			buf = make([]uint16, n+1)
			continue
		}
		return windows.UTF16ToString(buf[:n])
	}
}

// removeFailed turns the error of a failed os.Remove into what removeTree
// reports: whether the entry was kept, and the error that still counts. A
// sharing or lock violation (another process has the file open) and access
// denied mean the entry cannot be removed now: it stays, its parents stay, and
// the rest of the folder is still deleted. A missing entry is skipped and
// anything else is an error.
func removeFailed(err error) (kept bool, rest error) {
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return true, nil
	}
	return false, ignoreGone(err)
}
