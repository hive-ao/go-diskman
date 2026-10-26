// @author Seok Kyun. Choi.
// @since 2026-10-26

//go:build darwin

package memusage

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDarwinStatsAreSane(t *testing.T) {
	sys, err := NewSystem()
	if err != nil {
		t.Fatal(err)
	}
	st, err := sys.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Total == 0 || st.Used == 0 || st.Used > st.Total*2 || st.Wired == 0 {
		t.Errorf("implausible stats: %+v", st)
	}
}

func TestDarwinSeesItselfAndItsParent(t *testing.T) {
	sys, _ := NewSystem()
	procs, err := sys.Processes()
	if err != nil {
		t.Fatal(err)
	}
	self, err := sys.Process(os.Getpid())
	if err != nil || self.Footprint == nil || *self.Footprint == 0 || self.Path == "" || self.StartTime.IsZero() {
		t.Fatalf("self = %+v err %v", self, err)
	}
	wd, _ := os.Getwd()
	if want, _ := filepath.EvalSymlinks(wd); self.Cwd != want && self.Cwd != wd {
		t.Errorf("cwd = %q, want %q", self.Cwd, want)
	}
	if !Ancestors(procs, os.Getpid())[os.Getppid()] {
		t.Error("parent must be an ancestor")
	}
}

// The only process this test terminates is a sleep it started itself.
func TestDarwinKillsOnlyItsOwnChild(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = cmd.Wait(); close(reaped) }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	sys, _ := NewSystem()
	child, err := sys.Process(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	got := Kill(sys, []Process{child}, Options{Wait: 3 * time.Second})
	if got[0].Result != ResultTerminated {
		t.Errorf("got %+v", got[0])
	}
	select {
	case <-reaped:
	case <-time.After(3 * time.Second):
		t.Error("child still running")
	}
}
