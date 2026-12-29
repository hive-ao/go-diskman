// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// Result records what deleting one item did.
type Result struct {
	ID      string   `json:"id"`
	Paths   []string `json:"paths"`
	Freed   int64    `json:"freed"`
	Outcome string   `json:"outcome"` // ok | trashed | skipped | error
	Reason  string   `json:"reason,omitempty"`
	// Trashed is the size moved to the trash (outcome trashed). It is not
	// part of Freed: the space comes back only when the trash is emptied.
	Trashed int64 `json:"trashed,omitempty"`
}

// ManualSkipReason is why Delete leaves action: manual items alone.
const ManualSkipReason = "사람 명령 항목은 실행하지 않는다"

// Delete deletes one item according to its rule. Each path is re-checked
// with checkPath right before deletion. Freed is measured as the size
// before minus the size after, except for provider items, where the
// provider reports it. A stale item is never deleted: with env.Stale set it
// is moved to the trash by TrashStale, otherwise it is skipped.
func Delete(item Item, env Env, providers map[string]Provider) Result {
	r := item.Rule
	res := Result{ID: r.ID, Paths: item.Paths}

	if r.Action == ActionManual || item.Status == StatusManual {
		res.Outcome, res.Reason = "skipped", ManualSkipReason
		return res
	}

	// Stale items are the user's own files: there is no permanent deletion
	// for them, whatever path leads here. They go to the trash or stay.
	if r.Group == GroupStale || r.Action == ActionTrash {
		if env.Stale == nil {
			res.Outcome, res.Reason = "skipped", StaleSkipReason
			return res
		}
		return TrashStale(item, env.Stale.Options, env.Stale.Covered, env)
	}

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
		if env.Exclude.Match(p) {
			problems = append(problems, fmt.Sprintf("%s: 제외 설정에 해당", p))
			continue
		}
		if r.Action == ActionFiles {
			if err := fileStillEligible(r, p, cutoff, env); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", p, err))
				continue
			}
			paths = append(paths, p)
			continue
		}
		// older_than entries may have been written to since they were listed.
		if r.OlderThan > 0 && (!ownedByMe(p) || !stale(r, p, cutoff)) {
			problems = append(problems, fmt.Sprintf("%s: 목록을 만든 뒤 변경됨", p))
			continue
		}
		// keep_latest: the newest entries may have changed since the listing.
		if r.KeepLatest > 0 && isNewestEntry(p, r.KeepLatest) {
			problems = append(problems, fmt.Sprintf("%s: 지금은 최신 %d개에 해당해 남김", p, r.KeepLatest))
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
		// The command cleans its whole directory and cannot skip excluded entries.
		if _, skipped := measureExcluding(paths, env.Exclude); skipped > 0 {
			res.Outcome, res.Reason = "skipped", "제외 설정과 겹쳐 명령으로는 지울 수 없음"
			return res
		}
		if out, err := exec.Command(r.Command[0], r.Command[1:]...).CombinedOutput(); err != nil {
			problems = append(problems, fmt.Sprintf("%v: %s", err, strings.TrimSpace(string(out))))
		}
	} else {
		for _, p := range paths {
			var err error
			switch {
			case r.Action == ActionFiles:
				err = removeFile(p, env)
			case r.Action == ActionContents && !r.perEntry():
				err = removeContents(p, env)
			default:
				_, err = removeTree(p, deviceOf(p), env)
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

// isNewestEntry reports whether p is among the n newest direct entries of its
// parent directory; an unreadable parent counts as newest (keep it).
func isNewestEntry(p string, n int) bool {
	dir := filepath.Dir(p)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	return newestEntries(dir, entries, n)[p]
}

func deviceOf(p string) uint64 {
	info, err := os.Lstat(p)
	if err != nil {
		return 0
	}
	if dev, ok := statDev(info); ok {
		return dev
	}
	return 0
}

// removeContents deletes everything inside dir but keeps dir itself and
// the entries env excludes.
func removeContents(dir string, env Env) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dev := deviceOf(dir)
	var firstErr error
	for _, e := range entries {
		if _, err := removeTree(filepath.Join(dir, e.Name()), dev, env); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// removeTree deletes p without following symlinks (a link is removed, its
// target is not; on Windows that holds for junctions too) and without
// descending into another filesystem. Entries that vanish or cannot be
// removed for permission reasons are skipped, and so is everything env
// excludes: kept reports that p still exists because something inside it was
// left, so its parents must stay too. On Windows an entry another process
// holds open is left the same way, and the rest of its folder is still deleted.
func removeTree(p string, dev uint64, env Env) (kept bool, err error) {
	if env.Exclude.Match(p) {
		return true, nil
	}
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if isLink(info) || !info.IsDir() {
		return removeEntry(p, info, env)
	}
	if d, ok := statDev(info); ok && dev != 0 && d != dev {
		return true, nil // a mount point; never delete across filesystems
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return false, ignoreGone(err)
	}
	for _, e := range entries {
		k, err := removeTree(filepath.Join(p, e.Name()), dev, env)
		if err != nil {
			return true, err
		}
		kept = kept || k
	}
	if kept {
		return true, nil
	}
	if err := os.Remove(p); err != nil {
		return removeFailed(err)
	}
	return false, nil
}

// removeFile removes the single file or link p and reports its size to
// env.OnRemoved.
func removeFile(p string, env Env) error {
	info, err := os.Lstat(p)
	if err != nil {
		return ignoreGone(err)
	}
	_, err = removeEntry(p, info, env)
	return err
}

// removeEntry removes the non-directory p, whose Lstat is info, and
// reports its disk usage to env.OnRemoved once it is gone. kept reports that
// p is still there because another process holds it (Windows only).
func removeEntry(p string, info os.FileInfo, env Env) (kept bool, err error) {
	if err := os.Remove(p); err != nil {
		return removeFailed(err)
	}
	if env.OnRemoved != nil {
		env.OnRemoved(diskusage.FileDiskUsage(info))
	}
	return false, nil
}

func ignoreGone(err error) error {
	if err == nil || os.IsNotExist(err) || os.IsPermission(err) {
		return nil
	}
	return err
}
