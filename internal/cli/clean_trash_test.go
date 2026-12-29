// @author Seok Kyun. Choi.
// @since 2026-12-03
package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
)

// dirTrasher stands in for the system trash: it moves items into dir.
type dirTrasher struct {
	dir   string
	moved []string
}

func (d *dirTrasher) Trash(path string) error {
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return err
	}
	d.moved = append(d.moved, path)
	return os.Rename(path, filepath.Join(d.dir, filepath.Base(path)))
}

// trashFixture builds a temp home with one rule item (~/cache/blob) and one
// stale item (~/Downloads/old.bin, 400 days old) and returns them with the
// search the stale item was collected with.
func trashFixture(t *testing.T) (cleanup.Env, *dirTrasher, cleanup.Item, cleanup.Item, cleanup.StaleOptions) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	trasher := &dirTrasher{dir: filepath.Join(home, "fake-trash")}
	env := cleanup.Env{Home: home, TmpDir: filepath.Join(home, "tmp"), ConfigDir: filepath.Join(home, "c"),
		StateDir: filepath.Join(home, "s"), Trasher: trasher}
	write := func(rel string, age time.Duration) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 64*1024), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		for _, q := range []string{p, filepath.Dir(p)} {
			if err := os.Chtimes(q, at, at); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	blob := write("cache/blob", 0)
	write("Downloads/old.bin", 400*24*time.Hour)

	rule := cleanup.Item{
		Rule:  &cleanup.Rule{ID: "t-cache", Name: "테스트 캐시", Group: cleanup.GroupSafe, Action: cleanup.ActionRemove},
		Paths: []string{blob}, Size: 64 * 1024, Status: cleanup.StatusReady,
	}
	opts := cleanup.StaleOptions{Roots: []string{filepath.Join(home, "Downloads")}, OlderThan: 180 * 24 * time.Hour, MinSize: 8 * 1024}
	found, _ := cleanup.CollectStale(opts, []cleanup.Item{rule}, env)
	if len(found) != 1 {
		t.Fatalf("stale items = %+v", found)
	}
	return env, trasher, rule, found[0], opts
}

func TestDeleteItemsTrashesStale(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env, trasher, rule, stale, opts := trashFixture(t)
	trash := &staleTrash{opts: opts, covered: []cleanup.Item{rule}, gate: func() error { return nil }}

	var buf bytes.Buffer
	run, err := deleteItems(&buf, []cleanup.Item{rule, stale}, env, nil, false, false, trash)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Results) != 2 {
		t.Fatalf("results = %+v", run.Results)
	}
	deleted, moved := run.Results[0], run.Results[1]
	if deleted.Outcome != "ok" || deleted.Freed <= 0 || deleted.Trashed != 0 {
		t.Errorf("rule result = %+v, want a permanent deletion", deleted)
	}
	if moved.ID != cleanup.StaleID || moved.Outcome != cleanup.OutcomeTrashed || moved.Trashed != stale.Size || moved.Freed != 0 {
		t.Errorf("stale result = %+v, want trashed %d", moved, stale.Size)
	}
	if run.Total != deleted.Freed || run.Trashed != stale.Size {
		t.Errorf("run total %d trashed %d, want %d and %d", run.Total, run.Trashed, deleted.Freed, stale.Size)
	}
	if len(trasher.moved) != 1 || trasher.moved[0] != stale.Paths[0] {
		t.Errorf("trashed %v, want only the stale item", trasher.moved)
	}
	if _, err := os.Stat(filepath.Join(trasher.dir, "old.bin")); err != nil {
		t.Errorf("the stale item is not in the trash: %v", err)
	}
	if _, err := os.Stat(rule.Paths[0]); !os.IsNotExist(err) {
		t.Errorf("the rule item was not deleted: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"휴지통으로 옮기는 중: old.bin", "trashed old.bin", "회수", "휴지통으로 " + "64.0KB 옮김"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	history, err := os.ReadFile(filepath.Join(env.StateDir, "clean-history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":"stale"`, `"outcome":"trashed"`} {
		if !strings.Contains(string(history), want) {
			t.Errorf("history %s lacks %s", history, want)
		}
	}
}

func TestDeleteItemsWithoutTrashSkipsStale(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env, trasher, _, stale, _ := trashFixture(t)
	run, err := deleteItems(&bytes.Buffer{}, []cleanup.Item{stale}, env, nil, false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res := run.Results[0]; res.Outcome != "skipped" || res.Reason != cleanup.StaleSkipReason {
		t.Errorf("result = %+v", res)
	}
	if len(trasher.moved) != 0 {
		t.Errorf("trashed %v", trasher.moved)
	}
	if _, err := os.Stat(stale.Paths[0]); err != nil {
		t.Errorf("the stale item is gone: %v", err)
	}
}

func TestAgentModeBlocksStaleTrash(t *testing.T) {
	gates := map[string]func() error{
		"agent mode":                      func() error { return gateDelete(true, config.Agent{}, true, nil) },
		"delete_requires_tty without TTY": func() error { return gateDelete(false, config.Agent{DeleteRequiresTTY: true}, false, nil) },
	}
	for name, gate := range gates {
		t.Run(name, func(t *testing.T) {
			env, trasher, rule, stale, opts := trashFixture(t)
			trash := &staleTrash{opts: opts, covered: []cleanup.Item{rule}, gate: gate}
			run, err := deleteItems(&bytes.Buffer{}, []cleanup.Item{stale}, env, nil, false, true, trash)
			if err != nil {
				t.Fatal(err)
			}
			res := run.Results[0]
			if res.Outcome != "skipped" || res.Trashed != 0 || run.Trashed != 0 || res.Reason == "" || res.Reason == cleanup.StaleSkipReason {
				t.Errorf("result = %+v, want the gate's refusal", res)
			}
			if len(trasher.moved) != 0 {
				t.Errorf("trashed %v although the gate refused", trasher.moved)
			}
			if _, err := os.Stat(stale.Paths[0]); err != nil {
				t.Errorf("the stale item is gone: %v", err)
			}
		})
	}
}

func TestAgentCleanLeavesStaleInPlace(t *testing.T) {
	home := staleCLIEnv(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg-data"))
	code, out := exitCodeOf(t, "clean", "--agent", "--stale-min", "8KB", "--stale-days", "0")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	for _, rel := range []string{"Downloads/old.bin", "Downloads/mid.bin", "archive/deep.bin"} {
		if _, err := os.Stat(filepath.Join(home, rel)); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "xdg-data", "Trash")); !os.IsNotExist(err) {
		t.Errorf("a trash directory appeared in agent mode: %v", err)
	}
}
