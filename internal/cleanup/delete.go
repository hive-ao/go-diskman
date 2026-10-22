// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Result records what deleting one item did.
type Result struct {
	ID      string   `json:"id"`
	Paths   []string `json:"paths"`
	Freed   int64    `json:"freed"`
	Outcome string   `json:"outcome"` // ok | skipped | error
	Reason  string   `json:"reason,omitempty"`
}

// Delete deletes one item according to its rule. Each path is re-checked
// with checkPath right before deletion. Freed is measured as the size
// before minus the size after, except for provider items, where the
// provider reports it.
func Delete(item Item, env Env, providers map[string]Provider) Result {
	r := item.Rule
	res := Result{ID: r.ID, Paths: item.Paths}

	if r.Provider != "" {
		p, ok := providers[r.Provider]
		if !ok {
			res.Outcome, res.Reason = "skipped", "알 수 없는 provider"
			return res
		}
		freed, err := p.Delete(item, env)
		res.Freed = freed
		if err != nil {
			res.Outcome, res.Reason = "error", err.Error()
		} else {
			res.Outcome = "ok"
		}
		return res
	}

	var paths, problems []string
	cutoff := time.Now().Add(-time.Duration(r.OlderThan))
	for _, p := range item.Paths {
		if err := checkPath(p, env); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		// older_than entries may have been written to since they were listed.
		if r.OlderThan > 0 && (!ownedByMe(p) || !stale(p, cutoff)) {
			problems = append(problems, fmt.Sprintf("%s: 목록을 만든 뒤 변경됨", p))
			continue
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		res.Outcome, res.Reason = "skipped", strings.Join(problems, "; ")
		return res
	}

	before := measurePaths(paths)
	if r.Action == ActionCommand {
		if len(r.Command) == 0 {
			res.Outcome, res.Reason = "skipped", "command가 비어 있음"
			return res
		}
		if out, err := exec.Command(r.Command[0], r.Command[1:]...).CombinedOutput(); err != nil {
			problems = append(problems, fmt.Sprintf("%v: %s", err, strings.TrimSpace(string(out))))
		}
	} else {
		for _, p := range paths {
			var err error
			if r.Action == ActionContents && r.OlderThan == 0 {
				err = removeContents(p)
			} else {
				err = removeTree(p, deviceOf(p))
			}
			if err != nil {
				problems = append(problems, err.Error())
			}
		}
	}
	res.Freed = max(before-measurePaths(paths), 0)

	res.Outcome = "ok"
	if len(problems) > 0 {
		res.Outcome, res.Reason = "error", strings.Join(problems, "; ")
	}
	return res
}

func deviceOf(p string) uint64 {
	info, err := os.Lstat(p)
	if err != nil {
		return 0
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}

// removeContents deletes everything inside dir but keeps dir itself.
func removeContents(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dev := deviceOf(dir)
	var firstErr error
	for _, e := range entries {
		if err := removeTree(filepath.Join(dir, e.Name()), dev); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// removeTree deletes p without following symlinks (a link is removed, its
// target is not) and without descending into another filesystem. Entries
// that vanish or cannot be removed for permission reasons are skipped.
func removeTree(p string, dev uint64) error {
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
		return ignoreGone(os.Remove(p))
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && dev != 0 && uint64(st.Dev) != dev {
		return nil // a mount point; never delete across filesystems
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return ignoreGone(err)
	}
	for _, e := range entries {
		if err := removeTree(filepath.Join(p, e.Name()), dev); err != nil {
			return err
		}
	}
	return ignoreGone(os.Remove(p))
}

func ignoreGone(err error) error {
	if err == nil || os.IsNotExist(err) || os.IsPermission(err) {
		return nil
	}
	return err
}
