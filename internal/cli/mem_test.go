// @author Seok Kyun. Choi.
// @since 2026-10-26
package cli

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"testing"

	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/memusage"
)

func TestRefuseRootKill(t *testing.T) {
	err := refuseRootKill(0)
	if err == nil || cliutil.ExitCode(err) != cliutil.ExitRefused {
		t.Errorf("root must be refused with the refused exit code, got %v", err)
	}
	if refuseRootKill(501) != nil {
		t.Error("normal user must be allowed")
	}
}

func TestKillFailure(t *testing.T) {
	res := func(rs ...string) []memusage.Result {
		var out []memusage.Result
		for _, r := range rs {
			out = append(out, memusage.Result{Result: r})
		}
		return out
	}
	tests := []struct {
		name string
		in   []memusage.Result
		want cliutil.Code // empty: success
	}{
		{"all terminated", res("terminated", "killed", "already_gone"), ""},
		{"some denied", res("terminated", "permission_denied"), cliutil.CodePartial},
		{"none succeeded", res("permission_denied", "error"), cliutil.CodeFailed},
	}
	for _, tt := range tests {
		got := killFailure(tt.in)
		switch {
		case tt.want == "" && got != nil:
			t.Errorf("%s: got %v, want success", tt.name, got)
		case tt.want != "" && (got == nil || got.Code != tt.want):
			t.Errorf("%s: got %v, want %s", tt.name, got, tt.want)
		}
	}
}

func TestMemKillRejectsBadRequestsAsUsage(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{
		{"mem", "kill"},
		{"mem", "kill", "abc"},
		{"mem", "kill", "1", "--dry-run"},
		{"mem", "kill", "0", "--yes"},
		{"mem", "kill", "-1"},
		{"mem", "kill", "5", "--app", "x"},
		{"mem", "extra"},
	} {
		if code, _ := exitCodeOf(t, args...); code != cliutil.ExitUsage {
			t.Errorf("%v: exit code %d, want %d", args, code, cliutil.ExitUsage)
		}
	}
}

func TestMemKillUnknownAppIsFailedNotUsage(t *testing.T) {
	isolate(t)
	if code, _ := exitCodeOf(t, "--agent", "mem", "kill", "--app", "no-such-app-xyz", "--dry-run"); code != cliutil.ExitFailed {
		t.Errorf("exit code %d, want %d", code, cliutil.ExitFailed)
	}
}

func TestMemAgentOverview(t *testing.T) {
	isolate(t)
	code, out := exitCodeOf(t, "--agent", "mem", "--top", "3")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code %d\n%s", code, out)
	}
	var got struct {
		OK   bool `json:"ok"`
		Data struct {
			Stats struct{ Total uint64 }
			Apps  []struct{ Name string }
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.OK || got.Data.Stats.Total == 0 || len(got.Data.Apps) != 3 {
		t.Errorf("unexpected envelope (err %v): %s", err, out)
	}
}

// The only process this test targets is a sleep it started itself, and the
// dry run must leave it running.
func TestMemKillDryRunLeavesProcessAlone(t *testing.T) {
	isolate(t)
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	code, out := exitCodeOf(t, "--agent", "mem", "kill", strconv.Itoa(child.Process.Pid), "--dry-run")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code %d\n%s", code, out)
	}
	var got struct {
		Data struct {
			DryRun  bool `json:"dry_run"`
			Targets []struct{ PID int }
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.Data.DryRun || len(got.Data.Targets) != 1 || got.Data.Targets[0].PID != child.Process.Pid {
		t.Errorf("unexpected plan (err %v): %s", err, out)
	}
	sys, _ := memusage.NewSystem()
	if p, err := sys.Process(child.Process.Pid); err != nil || p.Zombie {
		t.Errorf("child must still be running after a dry run: %v", err)
	}
}

func TestMemKillWithoutTerminalNeedsYes(t *testing.T) {
	isolate(t)
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	// not agent mode (env cleared), no --yes, stdin is not a terminal under go test
	if code, _ := exitCodeOf(t, "mem", "kill", strconv.Itoa(child.Process.Pid)); code != cliutil.ExitUsage {
		t.Errorf("exit code %d, want %d", code, cliutil.ExitUsage)
	}
	sys, _ := memusage.NewSystem()
	if p, err := sys.Process(child.Process.Pid); err != nil || p.Zombie {
		t.Error("child must be untouched")
	}
}
