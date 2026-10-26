// @author Seok Kyun. Choi.
// @since 2026-10-26
package memusage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// FileRecorder appends one JSON line per event to a history file. Agent
// marks calls made on behalf of an AI.
type FileRecorder struct {
	Path  string
	Agent bool
	Now   func() time.Time
}

type historyLine struct {
	Time      time.Time  `json:"ts"`
	Event     string     `json:"event"`
	Agent     bool       `json:"agent"`
	PID       int        `json:"pid"`
	Name      string     `json:"name"`
	ProcPath  string     `json:"path,omitempty"`
	StartTime *time.Time `json:"start_time,omitempty"`
	Signal    string     `json:"signal,omitempty"`
	Result    string     `json:"result,omitempty"`
}

// Attempt records that a signal is about to be sent to p.
func (f FileRecorder) Attempt(p Process) error {
	return f.append(historyLine{Event: "attempt", PID: p.PID, Name: p.Name, ProcPath: p.Path, StartTime: &p.StartTime})
}

// Result records how a termination ended. Targets that were already gone
// are recorded by their result only.
func (f FileRecorder) Result(r Result) error {
	return f.append(historyLine{Event: "result", PID: r.PID, Name: r.Name, ProcPath: r.Path, Signal: r.Signal, Result: r.Result})
}

func (f FileRecorder) append(l historyLine) error {
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	l.Time, l.Agent = now(), f.Agent
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(f.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	return json.NewEncoder(file).Encode(l)
}
