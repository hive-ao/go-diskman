// @author Seok Kyun. Choi.
// @since 2026-10-26
package cleanup

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// nameMatches reports whether a file name matches any of the globs.
func nameMatches(globs []string, name string) bool {
	for _, g := range globs {
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}

// collectFiles walks dir once and groups the regular files that match the
// rule's name_glob and are older than older_than into one item. Symlinks
// are not followed, other filesystems and excluded entries are not entered.
func collectFiles(r *Rule, dir string, env Env, skipped *[]string) (Item, bool) {
	root, err := os.Lstat(dir)
	if err != nil || !root.IsDir() {
		return Item{}, false
	}
	if err := checkPath(dir, env); err != nil {
		*skipped = append(*skipped, fmt.Sprintf("%s: %s (%v)", r.ID, dir, err))
		return Item{}, false
	}

	cutoff := time.Now().Add(-time.Duration(r.OlderThan))
	rootDev := deviceOf(dir)
	it := Item{Rule: r, Status: StatusReady}
	_ = diskusage.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == dir {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || env.Exclude.Match(p) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if deviceOf(p) != rootDev || isMountPoint(p) {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || !nameMatches(r.NameGlob, d.Name()) ||
			!diskusage.TimeOf(info).Before(cutoff) || !ownedByMe(p) {
			return nil
		}
		it.Paths = append(it.Paths, p)
		it.Size += diskusage.FileDiskUsage(info)
		return nil
	})
	return it, len(it.Paths) > 0
}

// fileStillEligible re-checks a listed file right before deletion: still a
// regular file with a matching name and an old enough mtime, owned by the
// user, and not excluded.
func fileStillEligible(r *Rule, path string, cutoff time.Time, env Env) error {
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return err
	case env.Exclude.Match(path):
		return fmt.Errorf("제외 설정에 해당")
	case !info.Mode().IsRegular() || !nameMatches(r.NameGlob, info.Name()):
		return fmt.Errorf("목록을 만든 뒤 변경됨")
	case !diskusage.TimeOf(info).Before(cutoff):
		return fmt.Errorf("목록을 만든 뒤 수정됨")
	case !ownedByMe(path):
		return fmt.Errorf("내 소유가 아님")
	}
	return nil
}
