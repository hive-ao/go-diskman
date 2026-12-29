// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestDeleteContentsKeepsDir(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, "Library", "Caches", "go-build")
	mkfile(t, filepath.Join(dir, "a", "b"), 8192)
	mkfile(t, filepath.Join(dir, "c"), 4096)
	r := &Rule{ID: "go", Action: ActionContents}

	res := Delete(Item{Rule: r, Paths: []string{dir}}, env, nil)

	if res.Outcome != "ok" || res.Freed <= 0 {
		t.Fatalf("result = %+v, want ok with freed bytes", res)
	}
	entries, _ := os.ReadDir(dir)
	if !exists(dir) || len(entries) != 0 {
		t.Errorf("dir must remain and be empty, entries = %v", entries)
	}
}

func TestDeleteContentsDoesNotFollowSymlink(t *testing.T) {
	needSymlinks(t)
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	target := filepath.Join(env.Home, "Documents", "keep.txt")
	mkfile(t, target, 4096)
	mkfile(t, filepath.Join(dir, "junk"), 4096)
	if err := os.Symlink(filepath.Dir(target), filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	r := &Rule{ID: "tool", Action: ActionContents}

	Delete(Item{Rule: r, Paths: []string{dir}}, env, nil)

	if !exists(target) {
		t.Error("file behind a symlink must survive")
	}
	if exists(filepath.Join(dir, "docs")) {
		t.Error("the symlink itself should be removed")
	}
}

func TestDeleteRemove(t *testing.T) {
	env := testEnv(t)
	a := filepath.Join(env.TmpDir, "stale-a")
	b := filepath.Join(env.TmpDir, "stale-b")
	mkfile(t, filepath.Join(a, "f"), 4096)
	mkfile(t, filepath.Join(b, "f"), 4096)
	r := &Rule{ID: "tmp-old", Action: ActionRemove}

	res := Delete(Item{Rule: r, Paths: []string{a, b}}, env, nil)

	if res.Outcome != "ok" || exists(a) || exists(b) {
		t.Errorf("result = %+v, both paths must be gone", res)
	}
}

func TestDeleteRejectsForbidden(t *testing.T) {
	env := testEnv(t)
	caches := filepath.Join(env.Home, forbiddenSampleRel)
	mkfile(t, filepath.Join(caches, "x"), 4096)
	r := &Rule{ID: "bad", Action: ActionContents}

	res := Delete(Item{Rule: r, Paths: []string{caches}}, env, nil)

	if res.Outcome != "skipped" || res.Freed != 0 || !exists(filepath.Join(caches, "x")) {
		t.Errorf("result = %+v, forbidden path must be skipped untouched", res)
	}
}

func TestDeleteRechecksOlderThan(t *testing.T) {
	env := testEnv(t)
	entry := filepath.Join(env.TmpDir, "became-active")
	mkfile(t, filepath.Join(entry, "new"), 4096) // freshly written: newer than the 7d cutoff
	r := &Rule{ID: "tmp-old", Action: ActionRemove, OlderThan: Duration(7 * 24 * time.Hour)}

	res := Delete(Item{Rule: r, Paths: []string{entry}}, env, nil)

	if !exists(entry) || res.Outcome != "skipped" {
		t.Errorf("result = %+v, an entry written since listing must be skipped", res)
	}
}

func TestCheckPathRejectsMountPoint(t *testing.T) {
	env := testEnv(t)
	mnt := filepath.Join(env.TmpDir, "mnt")
	mkfile(t, filepath.Join(mnt, "f"), 10)
	orig := isMountPoint
	isMountPoint = func(p string) bool { return p == realPath(mnt) }
	defer func() { isMountPoint = orig }()

	if err := checkPath(mnt, env); err == nil {
		t.Error("a mount point must never be a deletion target")
	}
}

func TestDeleteReportsRemovedBytes(t *testing.T) {
	for _, action := range []Action{ActionContents, ActionRemove} {
		t.Run(string(action), func(t *testing.T) {
			env := testEnv(t)
			dir := filepath.Join(env.Home, ".cache", "tool")
			mkfile(t, filepath.Join(dir, "a", "b"), 8192)
			mkfile(t, filepath.Join(dir, "c"), 40960)
			var reported int64
			env.OnRemoved = func(n int64) { reported += n }

			res := Delete(Item{Rule: &Rule{ID: "tool", Action: action}, Paths: []string{dir}}, env, nil)

			if res.Outcome != "ok" || reported <= 0 {
				t.Fatalf("result = %+v, reported = %d, want ok with bytes reported", res, reported)
			}
			if reported != res.Freed {
				t.Errorf("reported %d bytes, want Freed %d", reported, res.Freed)
			}
		})
	}
}
