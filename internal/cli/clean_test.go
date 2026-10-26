// @author Seok Kyun. Choi.
// @since 2026-10-23
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
)

// isolate points the config dir at an empty temp dir and clears the agent
// detection variables so a test does not depend on the caller's environment.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CLAUDECODE", "")
	t.Setenv("DISKMAN_AGENT", "")
}

func exitCodeOf(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	return cliutil.ExitCode(cmd.Execute()), out.String()
}

func TestCleanYesRequiresOnly(t *testing.T) {
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"clean", "--yes"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--only") {
		t.Errorf("err = %v, want an error mentioning --only", err)
	}
}

func TestCleanYesRejectsPreviewFlags(t *testing.T) {
	for _, args := range [][]string{
		{"clean", "--yes", "--only", "trash", "--dry-run"},
		{"clean", "--yes", "--only", "trash", "--format", "json"},
	} {
		cmd := NewRootCmd()
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("%v: err = %v, want --yes to be rejected with preview flags", args, err)
		}
	}
}

func TestRefuseRoot(t *testing.T) {
	if refuseRoot(0) == nil {
		t.Error("euid 0 must be refused")
	}
	if refuseRoot(501) != nil {
		t.Error("normal user must be allowed")
	}
}

func TestGateDelete(t *testing.T) {
	guarded := config.DefaultAgent()
	open := config.Agent{DeleteRequiresTTY: false}
	tests := []struct {
		name    string
		agent   bool
		cfg     config.Agent
		tty     bool
		refused bool
	}{
		{"agent never deletes, even with a terminal", true, open, true, true},
		{"no terminal is refused when guarded", false, guarded, false, true},
		{"terminal is allowed", false, guarded, true, false},
		{"scripts may delete once the guard is off", false, open, false, false},
	}
	for _, tt := range tests {
		err := gateDelete(tt.agent, tt.cfg, tt.tty, []string{"trash"})
		if (err != nil) != tt.refused {
			t.Errorf("%s: err = %v, refused want %v", tt.name, err, tt.refused)
		}
		if err != nil && cliutil.ExitCode(err) != cliutil.ExitRefused {
			t.Errorf("%s: exit code %d, want %d", tt.name, cliutil.ExitCode(err), cliutil.ExitRefused)
		}
	}
}

func TestAgentCleanYesIsRefusedWithHumanCommand(t *testing.T) {
	isolate(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"--agent", "clean", "--yes", "--only", "go-build-cache,npm-cache"})
	err := cmd.Execute()
	e, ok := errors.AsType[*cliutil.Error](err)
	if !ok || e.Code != cliutil.CodeRefused {
		t.Fatalf("err = %v, want a refused error", err)
	}
	if want := "diskman clean --yes --only go-build-cache,npm-cache"; e.HumanCommand != want {
		t.Errorf("human command = %q, want %q", e.HumanCommand, want)
	}
}

func TestDetectEnvTurnsAgentModeOn(t *testing.T) {
	isolate(t)
	t.Setenv("CLAUDECODE", "1")
	code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash")
	if code != cliutil.ExitRefused {
		t.Errorf("exit code = %d, want %d without --agent when CLAUDECODE is set", code, cliutil.ExitRefused)
	}
}

func TestCleanYesWithoutTerminalIsRefused(t *testing.T) {
	isolate(t)
	code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash")
	if code != cliutil.ExitRefused {
		t.Errorf("exit code = %d, want %d (no TTY under go test)", code, cliutil.ExitRefused)
	}
}

func TestAgentParseErrorIsUsage(t *testing.T) {
	isolate(t)
	code, _ := exitCodeOf(t, "--agent", "--no-such-flag")
	if code != cliutil.ExitUsage {
		t.Errorf("exit code = %d, want %d", code, cliutil.ExitUsage)
	}
	code, _ = exitCodeOf(t, "clean", "extra-arg")
	if code != cliutil.ExitUsage {
		t.Errorf("extra arg: exit code = %d, want %d", code, cliutil.ExitUsage)
	}
}

func TestAgentRootWritesEnvelope(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exitCodeOf(t, "--agent", "--no-volume", "--format", "human", dir)
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	var got struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.OK || len(got.Data) == 0 {
		t.Errorf("want one ok envelope even with --format human, got %q (err %v)", out, err)
	}
}

func TestHumanDeleteCommandQuotesWhatNeedsIt(t *testing.T) {
	if got := humanDeleteCommand(nil); got != "diskman clean" {
		t.Errorf("no ids: %q", got)
	}
	if got := humanDeleteCommand([]string{"a b", "c"}); got != "diskman clean --yes --only 'a b,c'" {
		t.Errorf("got %q", got)
	}
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("got %q", got)
	}
}

func TestHasAgentFlag(t *testing.T) {
	for args, want := range map[string]bool{"--agent": true, "--agent=true": true, "--agent=false": false, "clean": false} {
		if got := hasAgentFlag([]string{"x", args}); got != want {
			t.Errorf("%q: got %v want %v", args, got, want)
		}
	}
	if hasAgentFlag([]string{"--", "--agent"}) {
		t.Error("flags after -- are not flags")
	}
}

func writeCleanConfig(t *testing.T, content string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "diskman"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "diskman", "config.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadExclude(t *testing.T) {
	isolate(t)
	env := cleanup.DefaultEnv()
	if err := loadExclude(&env); err != nil || !env.Exclude.Empty() {
		t.Errorf("no config: err %v exclude %v", err, env.Exclude)
	}

	writeCleanConfig(t, "clean:\n  exclude: [\".git\", \"~/keep/**\"]\n")
	env = cleanup.DefaultEnv()
	if err := loadExclude(&env); err != nil || env.Exclude.Empty() || !env.Exclude.Match(env.Home+"/p/.git/x") {
		t.Errorf("valid config: err %v", err)
	}

	for name, content := range map[string]string{
		"bad pattern": "clean:\n  exclude: [\"relative/path\"]\n",
		"unknown key": "clean:\n  exclud: [a]\n",
	} {
		writeCleanConfig(t, content)
		env = cleanup.DefaultEnv()
		if err := loadExclude(&env); err == nil {
			t.Errorf("%s: want an error so deletion is blocked", name)
		}
	}
}

func TestBrokenExcludeConfigBlocksDeletion(t *testing.T) {
	isolate(t)
	writeCleanConfig(t, "clean:\n  exclude: [\"relative/path\"]\n")
	if code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash"); code == cliutil.ExitOK {
		t.Error("a config error must stop --yes from deleting")
	}
}
