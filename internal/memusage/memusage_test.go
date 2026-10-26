// @author Seok Kyun. Choi.
// @since 2026-10-26
package memusage

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

func fp(n uint64) *uint64 { return &n }

func TestAppName(t *testing.T) {
	tests := []struct {
		name string
		p    Process
		want string
	}{
		{"outermost bundle wins over nested helper", Process{Path: "/Applications/Google Chrome.app/Contents/Frameworks/X.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/h"}, "Google Chrome"},
		{"no bundle uses the process name, not the path tail", Process{Name: "claude", Path: "/Users/u/.local/share/claude/versions/2.1.310"}, "claude"},
		{"no name falls back to pid", Process{PID: 7}, "pid 7"},
	}
	for _, tt := range tests {
		if got := AppName(tt.p); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestGroupApps(t *testing.T) {
	procs := []Process{
		{PID: 2, Name: "claude", Footprint: fp(300)},
		{PID: 3, Name: "claude", Footprint: fp(200)},
		{PID: 4, Name: "java", Footprint: fp(400)},
		{PID: 5, Name: "claude"}, // unreadable
	}
	apps := GroupApps(procs)
	if len(apps) != 2 || apps[0].Name != "claude" || apps[0].Footprint != 500 || apps[0].Count != 3 || apps[0].Unreadable != 1 {
		t.Fatalf("got %+v", apps)
	}
	if apps[0].Processes[0].PID != 2 {
		t.Error("processes should be largest first")
	}
}

func TestAncestors(t *testing.T) {
	procs := []Process{{PID: 100, PPID: 50}, {PID: 50, PPID: 10}, {PID: 10, PPID: 1}, {PID: 1, PPID: 0}}
	got := Ancestors(procs, 100)
	if !got[50] || !got[10] || got[1] || got[100] || len(got) != 2 {
		t.Errorf("got %v", got)
	}
}

func TestResolveTargets(t *testing.T) {
	procs := []Process{
		{PID: 10, Name: "Chrome", Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 11, Name: "Helper", Path: "/Applications/Google Chrome.app/Contents/Frameworks/H.app/Contents/MacOS/H"},
		{PID: 20, Name: "java"},
		{PID: 99, Name: "diskman"},
	}
	t.Run("pids", func(t *testing.T) {
		got, err := ResolveTargets(procs, []int{20, 20}, "", 99)
		if err != nil || len(got) != 1 || got[0].PID != 20 {
			t.Errorf("got %v err %v", got, err)
		}
	})
	t.Run("app is exact and case-insensitive", func(t *testing.T) {
		got, err := ResolveTargets(procs, nil, "google chrome", 99)
		if err != nil || len(got) != 2 {
			t.Errorf("got %v err %v", got, err)
		}
		if _, err := ResolveTargets(procs, nil, "chrome", 99); err == nil {
			t.Error("a partial name must not match")
		}
	})
	for name, pids := range map[string][]int{"zero": {0}, "negative": {-1}, "init": {1}, "self": {99}, "missing": {12345}} {
		t.Run("rejects "+name, func(t *testing.T) {
			if _, err := ResolveTargets(procs, pids, "", 99); err == nil {
				t.Errorf("pids %v must be rejected", pids)
			}
		})
	}
	t.Run("pids and app together", func(t *testing.T) {
		if _, err := ResolveTargets(procs, []int{20}, "java", 99); err == nil {
			t.Error("want error")
		}
	})
	t.Run("neither", func(t *testing.T) {
		if _, err := ResolveTargets(procs, nil, "", 99); err == nil {
			t.Error("want error")
		}
	})
}

// fakeSystem simulates processes that exit on SIGTERM, only on SIGKILL, or
// never; and PID reuse.
type fakeSystem struct {
	procs   map[int]Process
	sigs    []syscall.Signal
	exitOn  map[int]syscall.Signal // signal that makes the process exit; absent: never
	sendErr map[int]error
}

func (f *fakeSystem) Stats() (Stats, error)         { return Stats{}, nil }
func (f *fakeSystem) Processes() ([]Process, error) { return nil, nil }
func (f *fakeSystem) Process(pid int) (Process, error) {
	if p, ok := f.procs[pid]; ok {
		return p, nil
	}
	return Process{}, ErrNotFound
}
func (f *fakeSystem) Signal(pid int, sig syscall.Signal) error {
	f.sigs = append(f.sigs, sig)
	if err := f.sendErr[pid]; err != nil {
		return err
	}
	if want, ok := f.exitOn[pid]; ok && want == sig {
		delete(f.procs, pid)
	}
	return nil
}

type fakeRecorder struct {
	events  []string
	failOn  string
	results []Result
}

func (r *fakeRecorder) Attempt(p Process) error {
	if r.failOn == "attempt" {
		return errors.New("disk full")
	}
	r.events = append(r.events, "attempt")
	return nil
}
func (r *fakeRecorder) Result(res Result) error {
	r.events = append(r.events, "result")
	r.results = append(r.results, res)
	return nil
}

var started = time.Unix(1000, 0)

func target(pid int) Process { return Process{PID: pid, Name: "p", StartTime: started} }

func fast() Options { return Options{Wait: 30 * time.Millisecond, Poll: time.Millisecond} }

func TestKillTerminatedBySIGTERM(t *testing.T) {
	sys := &fakeSystem{procs: map[int]Process{10: target(10)}, exitOn: map[int]syscall.Signal{10: syscall.SIGTERM}}
	rec := &fakeRecorder{}
	opts := fast()
	opts.Recorder = rec
	got := Kill(sys, []Process{target(10)}, opts)
	if got[0].Result != ResultTerminated || got[0].Signal != "TERM" || len(sys.sigs) != 1 {
		t.Errorf("got %+v sigs %v", got[0], sys.sigs)
	}
	if len(rec.events) != 2 || rec.events[0] != "attempt" || rec.events[1] != "result" {
		t.Errorf("events = %v, want attempt then result", rec.events)
	}
}

func TestKillEscalatesToSIGKILL(t *testing.T) {
	sys := &fakeSystem{procs: map[int]Process{10: target(10)}, exitOn: map[int]syscall.Signal{10: syscall.SIGKILL}}
	got := Kill(sys, []Process{target(10)}, fast())
	if got[0].Result != ResultKilled || got[0].Signal != "KILL" || len(sys.sigs) != 2 {
		t.Errorf("got %+v sigs %v", got[0], sys.sigs)
	}
}

func TestKillAlreadyGoneAndReusedPID(t *testing.T) {
	reused := target(11)
	reused.StartTime = started.Add(time.Hour)
	sys := &fakeSystem{procs: map[int]Process{11: reused}}
	rec := &fakeRecorder{}
	opts := fast()
	opts.Recorder = rec
	got := Kill(sys, []Process{target(10), target(11)}, opts)
	for i, r := range got {
		if r.Result != ResultAlreadyGone {
			t.Errorf("target %d: %+v, want already_gone", i, r)
		}
	}
	if len(sys.sigs) != 0 {
		t.Errorf("no signal may be sent, got %v", sys.sigs)
	}
	for _, e := range rec.events {
		if e == "attempt" {
			t.Error("already_gone must record the result only")
		}
	}
}

func TestKillPermissionDenied(t *testing.T) {
	sys := &fakeSystem{procs: map[int]Process{10: target(10)}, sendErr: map[int]error{10: syscall.EPERM}}
	got := Kill(sys, []Process{target(10)}, fast())
	if got[0].Result != ResultPermissionDenied {
		t.Errorf("got %+v", got[0])
	}
}

func TestKillStopsWhenAttemptCannotBeRecorded(t *testing.T) {
	sys := &fakeSystem{procs: map[int]Process{10: target(10)}}
	opts := fast()
	opts.Recorder = &fakeRecorder{failOn: "attempt"}
	got := Kill(sys, []Process{target(10)}, opts)
	if got[0].Result != ResultError || len(sys.sigs) != 0 {
		t.Errorf("got %+v sigs %v: an unrecorded kill must not happen", got[0], sys.sigs)
	}
}

func TestKillMarksCallerAncestor(t *testing.T) {
	sys := &fakeSystem{procs: map[int]Process{10: target(10)}, exitOn: map[int]syscall.Signal{10: syscall.SIGTERM}}
	opts := fast()
	opts.CallerAncestors = map[int]bool{10: true}
	if got := Kill(sys, []Process{target(10)}, opts); !got[0].AncestorOfCaller {
		t.Errorf("got %+v", got[0])
	}
}

func TestSample(t *testing.T) {
	cpu := func(n float64) *float64 { return &n }
	first := []Process{
		{PID: 1000, Name: "idle", StartTime: started, CPUSeconds: cpu(10)},
		{PID: 1001, Name: "busy", StartTime: started, CPUSeconds: cpu(10)},
		{PID: 1002, Name: "exited", StartTime: started, CPUSeconds: cpu(10)},
		{PID: 1003, Name: "reused", StartTime: started, CPUSeconds: cpu(10)},
		{PID: 1004, Name: "unreadable", StartTime: started},
	}
	sys := &fakeSystem{procs: map[int]Process{
		1000: {PID: 1000, StartTime: started, CPUSeconds: cpu(10.01)},
		1001: {PID: 1001, StartTime: started, CPUSeconds: cpu(12.5)},
		1003: {PID: 1003, StartTime: started.Add(time.Hour), CPUSeconds: cpu(99)},
		1004: {PID: 1004, StartTime: started, CPUSeconds: cpu(5)},
	}}
	var slept time.Duration
	got := Sample(sys, first, 5*time.Second, func(d time.Duration) { slept = d })
	if slept != 5*time.Second {
		t.Errorf("slept %v", slept)
	}
	for _, c := range []struct {
		i    int
		want *float64
	}{{0, cpu(0.01)}, {1, cpu(2.5)}, {2, nil}, {3, nil}, {4, nil}} {
		g := got[c.i].CPUDeltaSeconds
		switch {
		case c.want == nil && g != nil:
			t.Errorf("%s: want no delta, got %v", got[c.i].Name, *g)
		case c.want != nil && (g == nil || *g < *c.want-1e-9 || *g > *c.want+1e-9):
			t.Errorf("%s: delta %v, want %v", got[c.i].Name, g, *c.want)
		}
	}
	if first[0].CPUDeltaSeconds != nil {
		t.Error("input must not be modified")
	}
	apps := GroupApps(got)
	if len(apps) != 5 {
		t.Fatalf("apps = %d", len(apps))
	}
}
