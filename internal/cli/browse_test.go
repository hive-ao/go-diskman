// @author Seok Kyun. Choi.
// @since 2026-12-04
package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/output"
)

func TestCheckInteractive(t *testing.T) {
	cases := []struct {
		name   string
		agent  bool
		format string
		tty    bool
		ok     bool
	}{
		{"terminal", false, "human", true, true},
		{"agent", true, "human", true, false},
		{"json", false, "json", true, false},
		{"no tty", false, "human", false, false},
	}
	for _, c := range cases {
		err := checkInteractive(c.agent, c.format, c.tty)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", c.name, err, c.ok)
		}
		if err != nil && cliutil.ExitCode(err) != cliutil.ExitCode(cliutil.Usage(errors.New("x"))) {
			t.Errorf("%s: %v must be a usage error", c.name, err)
		}
	}
}

// -i is refused before anything is scanned when it cannot show its screen:
// the tests run without a terminal.
func TestInteractiveFlagNeedsTerminal(t *testing.T) {
	for _, args := range [][]string{{"-i"}, {"-i", "--agent"}, {"--interactive", "--format", "json"}} {
		cmd := NewRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append(args, filepath.Join(t.TempDir(), "missing")))
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "-i(대화형 탐색)") {
			t.Errorf("%v: err = %v, want the -i usage error", args, err)
		}
	}
}

func browseFixture(t *testing.T) (cleanup.Env, *dirTrasher) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	trasher := &dirTrasher{dir: filepath.Join(home, "fake-trash")}
	env := cleanup.Env{Home: home, TmpDir: filepath.Join(home, "tmp"), ConfigDir: filepath.Join(home, "c"),
		StateDir: filepath.Join(home, "s"), Trasher: trasher}
	for _, rel := range []string{"work/a.bin", "work/proj/data.bin", "work/keep/k.bin"} {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 64*1024), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return env, trasher
}

func TestTrashPickedMovesAndRecords(t *testing.T) {
	env, trasher := browseFixture(t)
	ex, err := cleanup.NewExcluder([]string{"~/work/keep"}, env.Home)
	if err != nil {
		t.Fatal(err)
	}
	env.Exclude = ex
	file := filepath.Join(env.Home, "work", "a.bin")
	dir := filepath.Join(env.Home, "work", "proj")
	keep := filepath.Join(env.Home, "work", "keep")

	run, err := trashPicked([]string{file, dir, keep}, nil, env, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Results) != 3 || run.Total != 0 || run.Trashed <= 0 {
		t.Fatalf("run = %+v", run)
	}
	for i, want := range []string{cleanup.OutcomeTrashed, cleanup.OutcomeTrashed, "skipped"} {
		if r := run.Results[i]; r.Outcome != want || r.ID != cleanup.BrowseID || r.Freed != 0 {
			t.Errorf("result %d = %+v, want %s", i, r, want)
		}
	}
	if len(trasher.moved) != 2 {
		t.Errorf("moved %v, want the file and the folder only", trasher.moved)
	}
	if _, err := os.Lstat(keep); err != nil {
		t.Errorf("the excluded folder must stay: %v", err)
	}
	for _, p := range []string{file, dir} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s must be gone from its place (err %v)", p, err)
		}
	}

	last, err := cleanup.LastRun(env)
	if err != nil || last == nil {
		t.Fatalf("history: %v, %v", last, err)
	}
	if len(last.Results) != 3 || last.Results[0].ID != cleanup.BrowseID || last.Results[0].Outcome != cleanup.OutcomeTrashed || last.Trashed != run.Trashed {
		t.Errorf("history run = %+v", last)
	}

	var out bytes.Buffer
	output.WriteCleanResults(&out, run.Results)
	if s := out.String(); !strings.Contains(s, "a.bin") || !strings.Contains(s, "휴지통으로") || !strings.Contains(s, "비워야 공간이 생김") || strings.Contains(s, "회수") {
		t.Errorf("summary:\n%s", s)
	}
}

// When the invocation may not delete, nothing is moved and nothing recorded.
func TestTrashPickedRefusedByGate(t *testing.T) {
	env, trasher := browseFixture(t)
	file := filepath.Join(env.Home, "work", "a.bin")
	for name, gate := range map[string]func() error{
		"agent":  func() error { return gateDelete(true, config.Agent{}, true, nil) },
		"no tty": func() error { return gateDelete(false, config.Agent{DeleteRequiresTTY: true}, false, nil) },
	} {
		run, err := trashPicked([]string{file}, nil, env, gate)
		if err == nil || len(run.Results) != 0 {
			t.Errorf("%s: run = %+v, err = %v — must be refused", name, run, err)
		}
	}
	if len(trasher.moved) != 0 {
		t.Errorf("moved %v", trasher.moved)
	}
	if last, _ := cleanup.LastRun(env); last != nil {
		t.Errorf("history must stay empty, got %+v", last)
	}
}
