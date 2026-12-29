// @author Seok Kyun. Choi.
// @since 2026-11-07
package diskusage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// OpenTimeout bounds how long ReadDirLimited waits for a directory to open
// and list. A normal local read takes milliseconds; a directory that takes
// longer is one macOS privacy (TCC) protection is holding in open().
const OpenTimeout = 2 * time.Second

// ErrBlocked reports that a directory did not open within OpenTimeout, or
// lies under one that did not. Callers skip it and carry on.
var ErrBlocked = errors.New("디렉토리가 제한 시간 안에 열리지 않음")

var (
	blockedMu sync.Mutex
	blocked   = map[string]bool{}
)

// IsBlocked reports whether path, or a directory above it, is remembered as
// blocked in this process.
func IsBlocked(path string) bool {
	blockedMu.Lock()
	defer blockedMu.Unlock()
	if len(blocked) == 0 {
		return false
	}
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if blocked[p] {
			return true
		}
		if parent := filepath.Dir(p); parent == p {
			return false
		}
	}
}

// Blocked lists the directories that timed out in this process, sorted.
// A blocked open() cannot be cancelled, so its goroutine stays until exit;
// remembering the path is what keeps it from being opened again.
func Blocked() []string {
	blockedMu.Lock()
	defer blockedMu.Unlock()
	out := make([]string, 0, len(blocked))
	for p := range blocked {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ReadDirLimited is os.ReadDir that gives up after OpenTimeout. A directory
// that times out is remembered and returns ErrBlocked immediately from then
// on, as does anything beneath it.
func ReadDirLimited(path string) ([]os.DirEntry, error) {
	path = filepath.Clean(path)
	if IsBlocked(path) {
		return nil, ErrBlocked
	}
	type result struct {
		entries []os.DirEntry
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		e, err := readDir(path)
		ch <- result{e, err}
	}()
	timer := time.NewTimer(OpenTimeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.entries, r.err
	case <-timer.C:
		blockedMu.Lock()
		blocked[path] = true
		blockedMu.Unlock()
		return nil, ErrBlocked
	}
}

// readDir is os.ReadDir through a plain open(2). Go's own os.ReadDir passes
// O_DIRECTORY, which makes a FIFO fail at once instead of blocking, so tests
// could not stand one in for a directory whose open() hangs.
func readDir(path string) ([]os.DirEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, err
}

// WalkDir is filepath.WalkDir with every directory read going through
// ReadDirLimited. fn receives the same calls and may return SkipDir or
// SkipAll as usual; a blocked directory reaches fn a second time with
// ErrBlocked, the way WalkDir reports a failed read. Symlinks are not
// followed and each entry is visited once.
func WalkDir(root string, fn fs.WalkDirFunc) error {
	info, err := os.Lstat(root)
	if err != nil {
		err = fn(root, nil, err)
	} else {
		err = walkDir(root, fs.FileInfoToDirEntry(info), fn)
	}
	if err == filepath.SkipDir || err == filepath.SkipAll {
		return nil
	}
	return err
}

func walkDir(path string, d fs.DirEntry, fn fs.WalkDirFunc) error {
	if err := fn(path, d, nil); err != nil || !d.IsDir() {
		if err == filepath.SkipDir && d.IsDir() {
			err = nil
		}
		return err
	}
	entries, err := ReadDirLimited(path)
	if err != nil {
		err = fn(path, d, err)
		if err != nil {
			if err == filepath.SkipDir && d.IsDir() {
				err = nil
			}
			return err
		}
	}
	for _, e := range entries {
		if err := walkDir(filepath.Join(path, e.Name()), e, fn); err != nil {
			if err == filepath.SkipDir {
				break
			}
			return err
		}
	}
	return nil
}

// Glob is filepath.Glob for an absolute pattern whose directory reads are
// time limited: components without wildcards are checked with Lstat and only
// wildcard components list a directory. Results are sorted. Directories that
// cannot be listed contribute no matches.
//
// On Windows the volume ("C:", `\\server\share`) is split off first and kept
// as the root: without it "C:" would be read as a path relative to the
// current directory of drive C. Elsewhere the volume name is empty and
// nothing changes.
func Glob(pattern string) []string {
	vol := filepath.VolumeName(pattern)
	parts := strings.Split(pattern[len(vol):], string(filepath.Separator))
	cur := []string{""}
	if parts[0] != "" {
		cur = []string{vol + "."}
	}
	for i, part := range parts {
		if part == "" && i == 0 {
			cur = []string{vol + string(filepath.Separator)}
			continue
		}
		if part == "" {
			continue
		}
		var next []string
		if !strings.ContainsAny(part, "*?[") {
			for _, c := range cur {
				p := filepath.Join(c, part)
				if _, err := os.Lstat(p); err == nil {
					next = append(next, p)
				}
			}
		} else {
			for _, c := range cur {
				entries, err := ReadDirLimited(c)
				if err != nil {
					continue
				}
				for _, e := range entries {
					if ok, err := filepath.Match(part, e.Name()); err == nil && ok {
						next = append(next, filepath.Join(c, e.Name()))
					}
				}
			}
		}
		cur = next
		if len(cur) == 0 {
			return nil
		}
	}
	sort.Strings(cur)
	return cur
}
