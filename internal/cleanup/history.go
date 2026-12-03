// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Run is one `diskman clean` deletion, stored as a line of
// clean-history.jsonl in env.StateDir.
type Run struct {
	Time    time.Time `json:"time"`
	Results []Result  `json:"results"`
	Total   int64     `json:"total"`
	// Trashed is the total size moved to the trash, which Total leaves out.
	Trashed int64 `json:"trashed,omitempty"`
}

func historyPath(env Env) string {
	return filepath.Join(env.StateDir, "clean-history.jsonl")
}

// AppendHistory adds run to the history file, creating it if needed.
func AppendHistory(env Env, run Run) error {
	if err := os.MkdirAll(env.StateDir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(historyPath(env), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	line, err := json.Marshal(run)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return err
}

// LastRun returns the most recent run, or nil when there is no history.
// Lines that fail to parse are ignored.
func LastRun(env Env) (*Run, error) {
	f, err := os.Open(historyPath(env))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var last *Run
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var r Run
		if json.Unmarshal(sc.Bytes(), &r) == nil {
			last = &r
		}
	}
	return last, sc.Err()
}

// Refilled is how much space has come back since the last run: the
// current size of items whose rule was deleted successfully last time.
// Stale items never count: what went to the trash does not fill up again.
func Refilled(last *Run, items []Item) int64 {
	if last == nil {
		return 0
	}
	deleted := map[string]bool{}
	for _, r := range last.Results {
		if r.Outcome == "ok" && r.ID != StaleID {
			deleted[r.ID] = true
		}
	}
	var total int64
	for _, it := range items {
		if deleted[it.Rule.ID] {
			total += it.Size
		}
	}
	return total
}
