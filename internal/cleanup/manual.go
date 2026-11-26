// @author Seok Kyun. Choi.
// @since 2026-11-27
package cleanup

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// collectManual builds the item of an action: manual rule from the paths its
// patterns matched. It measures what the user can read — the whole path, or
// only the files matching name_glob below it — and never checks the delete
// guard, because nothing here is ever deleted. An unreadable entry makes the
// size a lower bound (SizeMin); when nothing could be read at all the item
// keeps no size (SizeUnknown) and only hands over the command. A readable
// path of zero bytes, or no path at all, yields no item.
func collectManual(r *Rule, paths []string) (Item, bool) {
	it := Item{Rule: r, Status: StatusManual, Command: r.ManualCommand}
	denied := false
	for _, p := range paths {
		it.Paths = append(it.Paths, p)
		size, d := measureManual(p, r.NameGlob)
		it.Size += size
		denied = denied || d
	}
	if len(it.Paths) == 0 {
		return Item{}, false
	}
	switch {
	case it.Size > 0:
		it.SizeMin = denied
	case denied:
		it.SizeUnknown = true
	default:
		return Item{}, false
	}
	return it, true
}

// measureManual sums the disk usage of root (only files whose name matches
// globs when given) without following links or crossing filesystems, and
// reports whether something could not be read for lack of permission.
func measureManual(root string, globs []string) (size int64, denied bool) {
	info, err := os.Lstat(root)
	if err != nil {
		return 0, os.IsPermission(err)
	}
	if !info.IsDir() {
		if len(globs) == 0 || nameMatches(globs, info.Name()) {
			size = diskusage.FileDiskUsage(info)
		}
		return size, false
	}
	rootDev := deviceOf(root)
	_ = diskusage.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsPermission(err) {
				denied = true
			}
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if deviceOf(p) != rootDev {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil || (len(globs) > 0 && !nameMatches(globs, d.Name())) {
			return nil
		}
		size += diskusage.FileDiskUsage(fi)
		return nil
	})
	return size, denied
}
