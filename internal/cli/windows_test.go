// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
)

// Only `diskman clean` is written for Windows; the folder scan says so and
// names the command that works, instead of printing sizes that would be wrong.
func TestFolderScanIsRefusedOnWindowsWithAGuide(t *testing.T) {
	isolate(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{t.TempDir()})

	err := cmd.Execute()

	if err == nil || !strings.Contains(err.Error(), "diskman clean") {
		t.Errorf("err = %v, want a refusal that names `diskman clean`", err)
	}
	if code := cliutil.ExitCode(err); code != cliutil.ExitFailed {
		t.Errorf("exit code = %d, want %d", code, cliutil.ExitFailed)
	}
}

// A wrong flag is reported as a wrong flag on every system, before the
// refusal that only Windows has.
func TestAWrongFlagIsReportedBeforeTheWindowsRefusal(t *testing.T) {
	isolate(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"--rescan", t.TempDir()})

	err := cmd.Execute()

	if code := cliutil.ExitCode(err); code != cliutil.ExitUsage {
		t.Errorf("--rescan without -i: exit code = %d (%v), want the usage error %d", code, err, cliutil.ExitUsage)
	}
}

func TestMemSaysItIsNotSupportedOnWindows(t *testing.T) {
	isolate(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"mem"})

	err := cmd.Execute()

	if err == nil || !strings.Contains(err.Error(), "macOS와 Linux") {
		t.Errorf("err = %v, want the macOS-and-Linux-only message", err)
	}
}

// The stale group is not available on Windows. That is a state, not a fault of
// the settings, so a plain `clean --dry-run` must not warn about it on every run.
func TestCleanDryRunDoesNotWarnAboutStaleOnWindows(t *testing.T) {
	unattendedEnv(t, false)
	cmd := NewRootCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"clean", "--dry-run"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("clean --dry-run: %v", err)
	}
	if strings.Contains(errOut.String(), "stale") || strings.Contains(errOut.String(), "오래되고") {
		t.Errorf("stderr mentions the stale group:\n%s", errOut.String())
	}
	if !strings.Contains(out.String(), "테스트 캐시") {
		t.Errorf("the list lacks the test rule's candidate:\n%s", out.String())
	}
}

// A stale section that cannot be used is no concern of a system with no stale
// search: warning about it on every run would be a message nobody can act on.
func TestResolveStaleDoesNotReadTheSettingsOnWindows(t *testing.T) {
	for name, conf := range map[string]string{
		// a double-quoted "~\temp" is a tab in YAML, which Windows refuses as an exclude pattern
		"exclude pattern that cannot match": "stale:\n  exclude:\n    - \"~\\temp\"\n",
		"unknown key":                       "stale:\n  bogus_key: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(conf), 0o644); err != nil {
				t.Fatal(err)
			}

			opts, warn := resolveStale(staleFlags{}, cleanup.Env{ConfigDir: dir, Home: t.TempDir()})

			if opts != nil || warn != "" {
				t.Errorf("resolveStale = (%v, %q), want (nil, \"\") where there is no stale search", opts, warn)
			}
		})
	}
}

// --stale-path asks for the stale search by name: say it is not there rather
// than ignore the request.
func TestStalePathIsRefusedOnWindows(t *testing.T) {
	unattendedEnv(t, false)
	if code, _ := exitCodeOf(t, "clean", "--dry-run", "--stale-path", "~/Downloads"); code == cliutil.ExitOK {
		t.Error("--stale-path must be refused on Windows")
	}
}
