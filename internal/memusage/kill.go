// @author Seok Kyun. Choi.
// @since 2026-10-26
package memusage

import (
	"errors"
	"fmt"
	"syscall"
	"time"
)

// Outcomes of one termination.
const (
	ResultTerminated       = "terminated" // exited after SIGTERM
	ResultKilled           = "killed"     // needed SIGKILL
	ResultAlreadyGone      = "already_gone"
	ResultPermissionDenied = "permission_denied"
	ResultError            = "error"
)

// Result is what happened to one target.
type Result struct {
	PID       int     `json:"pid"`
	Name      string  `json:"name"`
	Path      string  `json:"path,omitempty"`
	Footprint *uint64 `json:"footprint"`
	Result    string  `json:"result"`
	Signal    string  `json:"signal,omitempty"`
	// AncestorOfCaller is true when the target is a parent of this program,
	// for example the AI session that ran it. Killing it ends that session.
	AncestorOfCaller bool   `json:"ancestor_of_caller,omitempty"`
	Error            string `json:"error,omitempty"`
}

// Recorder keeps the audit trail of terminations. Attempt is called before
// any signal is sent; when it fails the target is left alone.
type Recorder interface {
	Attempt(p Process) error
	Result(r Result) error
}

// Options tune Kill.
type Options struct {
	// Wait is how long to let a process exit after SIGTERM before SIGKILL.
	Wait time.Duration
	// Poll is how often to check whether the process is gone.
	Poll time.Duration
	// CallerAncestors marks targets that are parents of this program.
	CallerAncestors map[int]bool
	Recorder        Recorder
}

// killWait is how long to wait after SIGKILL before giving up.
const killWait = 2 * time.Second

// Kill terminates targets one by one: SIGTERM, wait, then SIGKILL. Right
// before signalling, the process is read again; if its name or start time
// no longer matches the target the PID was reused and nothing is sent.
func Kill(sys System, targets []Process, opts Options) []Result {
	if opts.Wait <= 0 {
		opts.Wait = 5 * time.Second
	}
	if opts.Poll <= 0 {
		opts.Poll = 100 * time.Millisecond
	}
	out := make([]Result, 0, len(targets))
	for _, t := range targets {
		r := Result{
			PID: t.PID, Name: t.Name, Path: t.Path, Footprint: t.Footprint,
			AncestorOfCaller: opts.CallerAncestors[t.PID],
		}
		r = killOne(sys, t, r, opts)
		if opts.Recorder != nil {
			if err := opts.Recorder.Result(r); err != nil && r.Error == "" {
				r.Error = "기록 실패: " + err.Error()
			}
		}
		out = append(out, r)
	}
	return out
}

func killOne(sys System, t Process, r Result, opts Options) Result {
	if gone(sys, t) {
		r.Result = ResultAlreadyGone
		return r
	}
	if opts.Recorder != nil {
		if err := opts.Recorder.Attempt(t); err != nil {
			r.Result, r.Error = ResultError, "기록하지 못해 종료하지 않았습니다: "+err.Error()
			return r
		}
	}

	r.Signal = "TERM"
	if res, done := signal(sys, t, syscall.SIGTERM, r); done {
		return res
	}
	if waitGone(sys, t, opts.Wait, opts.Poll) {
		r.Result = ResultTerminated
		return r
	}

	r.Signal = "KILL"
	if res, done := signal(sys, t, syscall.SIGKILL, r); done {
		return res
	}
	if waitGone(sys, t, killWait, opts.Poll) {
		r.Result = ResultKilled
		return r
	}
	r.Result, r.Error = ResultError, "SIGKILL 후에도 프로세스가 남아 있습니다"
	return r
}

// signal sends sig and reports whether the target's fate is already decided
// (an error outcome) so the caller stops.
func signal(sys System, t Process, sig syscall.Signal, r Result) (Result, bool) {
	err := sys.Signal(t.PID, sig)
	switch {
	case err == nil:
		return r, false
	case errors.Is(err, syscall.ESRCH):
		r.Result = ResultAlreadyGone
	case errors.Is(err, syscall.EPERM):
		r.Result = ResultPermissionDenied
	default:
		r.Result, r.Error = ResultError, fmt.Sprintf("SIG%s 전송 실패: %v", r.Signal, err)
	}
	return r, true
}

// gone reports whether t no longer exists: missing, a zombie, or replaced
// by another process that reused its PID.
func gone(sys System, t Process) bool {
	cur, err := sys.Process(t.PID)
	if err != nil || cur.Zombie {
		return true
	}
	return cur.Name != t.Name || !cur.StartTime.Equal(t.StartTime)
}

func waitGone(sys System, t Process, wait, poll time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if gone(sys, t) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(poll)
	}
}
