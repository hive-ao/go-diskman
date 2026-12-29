// @author Seok Kyun. Choi.
// @since 2026-10-23
package diskusage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Usage is the result of Measure.
type Usage struct {
	Size   int64     // actual disk usage in bytes
	Newest time.Time // most recent mtime of path or anything under it
	// Skipped counts entries (with their subtrees) that MeasureSkipping left out.
	Skipped int
}

// FileDiskUsage is the disk space info occupies, in blocks (see diskUsage).
func FileDiskUsage(info os.FileInfo) int64 { return diskUsage(info) }

// TimeOf is the time info counts as last changed when its age is judged: the
// modification time, and on Windows the later of the write and the creation time.
func TimeOf(info os.FileInfo) time.Time { return timeOf(info) }

var (
	mountsOnce   sync.Once
	cachedMounts map[string]bool
)

func cachedMountPoints() map[string]bool {
	mountsOnce.Do(func() { cachedMounts = mountPoints() })
	return cachedMounts
}

// Measure walks path once and returns its total disk usage and the newest
// mtime found anywhere under it. It follows the same rules as BuildTree:
// symlinks are not followed, filesystem boundaries are not crossed, and
// entries that are unreadable or vanish mid-walk are skipped. A missing
// path yields a zero Usage and no error.
func Measure(path string) (Usage, error) {
	return MeasureSkipping(path, nil)
}

// MeasureSkipping is Measure that leaves out every entry for which skip
// returns true, together with everything beneath it, and counts them in
// Usage.Skipped. A nil skip skips nothing; path itself is never skipped.
func MeasureSkipping(path string, skip func(path string) bool) (Usage, error) {
	var u Usage
	err := walkSkipping(path, skip, &u.Skipped, func(fi fs.FileInfo) bool {
		if !fi.IsDir() {
			u.Size += diskUsage(fi)
		}
		if t := timeOf(fi); t.After(u.Newest) {
			u.Newest = t
		}
		return false
	})
	return u, err
}

// NewerThan reports whether path or anything under it was modified after
// cutoff. It stops at the first such entry, so an active directory is
// rejected without walking all of it.
func NewerThan(path string, cutoff time.Time) bool {
	found := false
	_ = walk(path, func(fi fs.FileInfo) bool {
		found = timeOf(fi).After(cutoff)
		return found
	})
	return found
}

// ActiveShallow reports whether path, or anything at most depth levels below
// it, was modified after cutoff or is a unix socket. Unlike NewerThan it never
// descends further, so its cost does not grow with the size of the tree.
// Symlinks are not followed and unreadable directories count as quiet.
func ActiveShallow(path string, cutoff time.Time, depth int) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if timeOf(info).After(cutoff) || info.Mode()&fs.ModeSocket != 0 {
		return true
	}
	if depth <= 0 || !info.IsDir() || IsBlocked(path) {
		return false
	}
	entries, err := ReadDirLimited(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if ActiveShallow(filepath.Join(path, e.Name()), cutoff, depth-1) {
			return true
		}
	}
	return false
}

var errStop = errors.New("stop")

// walk calls visit for path and every entry beneath it (without following
// symlinks or crossing filesystems) until visit returns true.
func walk(path string, visit func(fs.FileInfo) bool) error {
	return walkSkipping(path, nil, nil, visit)
}

// walkSkipping is walk that does not visit (or descend into) entries
// matched by skip, adding one to *skipped for each.
func walkSkipping(path string, skip func(string) bool, skipped *int, visit func(fs.FileInfo) bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) || os.IsPermission(err) {
			return nil
		}
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 || visit(info) || !info.IsDir() {
		return nil
	}

	rootDev, haveRootDev := device(info)
	mounts := cachedMountPoints()

	err = WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsPermission(err) || os.IsNotExist(err) || errors.Is(err, ErrBlocked) {
				return nil
			}
			return err
		}
		if p == path || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if skip != nil && skip(p) {
			if skipped != nil {
				*skipped++
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if mounts[p] {
				return filepath.SkipDir
			}
			if haveRootDev {
				if dev, ok := device(fi); ok && dev != rootDev {
					return filepath.SkipDir
				}
			}
		}
		if visit(fi) {
			return errStop
		}
		return nil
	})
	if errors.Is(err, errStop) {
		return nil
	}
	return err
}

// InMountTable reports whether path is in the system mount table. It is a
// cheap map lookup; IsMountPoint also compares device IDs with a stat.
func InMountTable(path string) bool { return cachedMountPoints()[path] }

// IsMountPoint reports whether path is the root of a mounted filesystem:
// it appears in the mount table, or its device differs from its parent's.
// The mount table check is what catches macOS APFS firmlinks, which share
// a device ID with their parent (see mounts_darwin.go).
func IsMountPoint(path string) bool {
	if cachedMountPoints()[path] {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if filepath.Dir(path) == path {
		// The filesystem root has no parent to differ from, yet is always a mount.
		return info.IsDir()
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return false
	}
	d1, ok1 := device(info)
	d2, ok2 := device(parent)
	return ok1 && ok2 && d1 != d2
}

// ContainsSocket reports whether path is, or contains, a unix socket —
// a sign that some process (ssh-agent, tmux, ...) is serving from it.
func ContainsSocket(path string) bool {
	found := false
	_ = walk(path, func(fi fs.FileInfo) bool {
		found = fi.Mode()&fs.ModeSocket != 0
		return found
	})
	return found
}
