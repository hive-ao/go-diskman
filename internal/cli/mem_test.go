// @author Seok Kyun. Choi.
// @since 2026-10-26
package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/allow"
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
	skipOnWindows(t, "mem은 Windows에서 지원하지 않는다")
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
	skipOnWindows(t, "mem은 Windows에서 지원하지 않는다")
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
	skipOnWindows(t, "mem은 Windows에서 지원하지 않는다")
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
	skipOnWindows(t, "mem은 Windows에서 지원하지 않는다")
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

func startSleep(t *testing.T) *exec.Cmd {
	t.Helper()
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	return child
}

func useAllowFile(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "allow.yaml")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(allow.SetPathForTest(p))
}

// Agent-mode kill is closed unless the allow file lists "mem kill"; the
// test's own sleep child must survive the refusal.
func TestMemKillAgentNotAllowedByDefault(t *testing.T) {
	skipOnWindows(t, "mem은 Windows에서 지원하지 않는다")
	isolate(t)
	if os.Geteuid() == 0 {
		t.Skip("root kill is refused before the allow list")
	}
	useAllowFile(t, "")
	child := startSleep(t)
	pid := strconv.Itoa(child.Process.Pid)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"--agent", "mem", "kill", pid})
	err := cmd.Execute()
	e, ok := errors.AsType[*cliutil.Error](err)
	if !ok || e.Code != cliutil.CodeNotAllowed || cliutil.ExitCode(err) != cliutil.ExitRefused {
		t.Fatalf("err = %v, want not_allowed", err)
	}
	if want := "diskman mem kill " + pid; e.HumanCommand != want {
		t.Errorf("human command = %q, want %q", e.HumanCommand, want)
	}
	if !strings.Contains(e.Message, "mem kill") || !strings.Contains(e.Message, "allow.yaml") {
		t.Errorf("message must say how to allow: %s", e.Message)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	sys, _ := memusage.NewSystem()
	if p, err := sys.Process(child.Process.Pid); err != nil || p.Zombie {
		t.Error("child must be untouched")
	}
}

func TestMemKillAgentAllowed(t *testing.T) {
	isolate(t)
	if os.Geteuid() == 0 {
		t.Skip("root kill is refused before the allow list")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("mem is macOS only")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	useAllowFile(t, "diskman:\n  - mem kill\n")
	child := startSleep(t)
	code, out := exitCodeOf(t, "--agent", "mem", "kill", strconv.Itoa(child.Process.Pid))
	if code != cliutil.ExitOK {
		t.Fatalf("exit %d\n%s", code, out)
	}
}
