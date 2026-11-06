// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"time"
)

// OpenFiles returns the paths of every file the current user's processes
// have open, via `lsof -u <uid> -Fn -w`. A timeout of zero or less means
// DefaultCommandTimeout; lsof running longer is killed and reported as an
// error, which MarkInUse treats like any other lsof failure.
func OpenFiles(timeout time.Duration) ([]string, error) {
	out, err := runLimited(timeoutOrDefault(timeout), "lsof", "-u", strconv.Itoa(os.Getuid()), "-Fn", "-w")
	// lsof exits 1 when some processes could not be inspected but still
	// prints what it found; only treat it as failure when nothing came back.
	if err != nil && len(out) == 0 {
		return nil, err
	}
	return parseLsof(out), nil
}

// parseLsof extracts the names from lsof's -F field output ("n" lines).
func parseLsof(out []byte) []string {
	var names []string
	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(line) > 1 && line[0] == 'n' {
			names = append(names, string(line[1:]))
		}
	}
	return names
}

// MarkInUse marks ready items as StatusInUse when any open file lies under
// one of their paths. If lsof failed (lsofErr != nil), items tied to an app
// are marked in use, so the failure skips deletions rather than risking a
// running app's cache.
func MarkInUse(items []Item, openFiles []string, lsofErr error) {
	for i := range items {
		it := &items[i]
		// Command and provider items are cleaned by their own tool
		// (go clean, docker prune), which handles concurrent use itself.
		if it.Status != StatusReady || it.Rule.Action == ActionCommand || len(it.Paths) == 0 {
			continue
		}
		if lsofErr != nil {
			if it.App != "" {
				it.Status = StatusInUse
				it.Note = "사용 여부를 확인할 수 없어 건너뜀"
			}
			continue
		}
		if it.Rule.Action == ActionFiles {
			dropBusyFiles(it, openFiles)
			continue
		}
		if it.Rule.OlderThan > 0 {
			dropBusyEntries(it, openFiles)
			continue
		}
		if pathsInUse(it.Paths, openFiles) {
			it.Status = StatusInUse
			it.Note = "실행 중인 프로세스가 사용 중"
		}
	}
}

func pathsInUse(paths, openFiles []string) bool {
	for _, p := range paths {
		for _, root := range []string{p, realPath(p)} {
			for _, f := range openFiles {
				if f == root || within(f, root) {
					return true
				}
			}
		}
	}
	return false
}

// dropBusyEntries removes in-use entries from an older_than item instead of
// blocking the whole group; the item is in use only if every entry is.
func dropBusyEntries(it *Item, openFiles []string) {
	var idle []string
	for _, p := range it.Paths {
		if !pathsInUse([]string{p}, openFiles) {
			idle = append(idle, p)
		}
	}
	if len(idle) == len(it.Paths) {
		return
	}
	if len(idle) == 0 {
		it.Status = StatusInUse
		it.Note = "실행 중인 프로세스가 사용 중"
		return
	}
	it.Note = fmt.Sprintf("사용 중인 %d개 제외", len(it.Paths)-len(idle))
	it.Paths = idle
	it.Size = measurePaths(idle)
}

// dropBusyFiles removes files that a process has open from a files item:
// only those files are kept, the rest are still deleted. The item is in use
// only if every file is.
func dropBusyFiles(it *Item, openFiles []string) {
	open := make(map[string]bool, len(openFiles))
	for _, f := range openFiles {
		open[f] = true
	}
	var idle []string
	for _, p := range it.Paths {
		if !open[p] && !open[realPath(p)] {
			idle = append(idle, p)
		}
	}
	switch {
	case len(idle) == len(it.Paths):
	case len(idle) == 0:
		it.Status = StatusInUse
		it.Note = "실행 중인 프로세스가 사용 중"
	default:
		it.Note = fmt.Sprintf("사용 중인 %d개 제외", len(it.Paths)-len(idle))
		it.Paths = idle
		it.Size = measurePaths(idle)
	}
}
