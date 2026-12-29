// @author Seok Kyun. Choi.
// @since 2026-12-03
package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
)

// staleCLIEnv builds on unattendedEnv: ~/Downloads holds old.bin (32KB,
// 400 days old), mid.bin (32KB, 40 days old) and new.bin; ~/archive holds
// deep.bin (32KB, 400 days old). It returns the home directory.
func staleCLIEnv(t *testing.T) string {
	t.Helper()
	unattendedEnv(t, false)
	home, _ := os.UserHomeDir()
	write := func(rel string, age time.Duration) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 32*1024), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("Downloads/old.bin", 400*24*time.Hour)
	write("Downloads/mid.bin", 40*24*time.Hour)
	write("Downloads/new.bin", 0)
	write("archive/deep.bin", 400*24*time.Hour)
	return home
}

type staleListOut struct {
	Items []struct {
		ID     string   `json:"id"`
		Group  string   `json:"group"`
		Kind   string   `json:"kind"`
		Paths  []string `json:"paths"`
		Newest string   `json:"newest"`
		Size   int64    `json:"size"`
	} `json:"items"`
	Stale *struct {
		OlderThanDays int   `json:"older_than_days"`
		MinSize       int64 `json:"min_size"`
	} `json:"stale"`
}

// staleNames runs clean with args plus --format json and returns the base
// names of the stale items.
func staleNames(t *testing.T, args ...string) ([]string, staleListOut) {
	t.Helper()
	code, out := exitCodeOf(t, append([]string{"clean", "--format", "json"}, args...)...)
	if code != cliutil.ExitOK {
		t.Fatalf("%v: exit code = %d, out %q", args, code, out)
	}
	var data staleListOut
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		t.Fatalf("%v: out %q err %v", args, out, err)
	}
	var names []string
	for _, it := range data.Items {
		if it.Group == "stale" {
			names = append(names, filepath.Base(it.Paths[0]))
		}
	}
	return names, data
}

func TestCleanDryRunJSONHasStale(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	home := staleCLIEnv(t)
	// Stale roots are symlink-resolved, so item paths are real paths.
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	names, data := staleNames(t, "--dry-run", "--stale-min", "8KB")
	if strings.Join(names, ",") != "old.bin" {
		t.Fatalf("stale items = %v, want old.bin (default paths, 180 days)", names)
	}
	if data.Stale == nil || data.Stale.OlderThanDays != 180 || data.Stale.MinSize != 8*1024 {
		t.Errorf("stale summary = %+v", data.Stale)
	}
	var rule bool
	for _, it := range data.Items {
		if it.ID == "t-cache" {
			rule = true
		}
		if it.Group != "stale" {
			continue
		}
		newest, err := time.Parse(time.RFC3339, it.Newest)
		if it.ID != "stale" || it.Kind != "trash" || err != nil || time.Since(newest) < 399*24*time.Hour ||
			it.Paths[0] != filepath.Join(realHome, "Downloads", "old.bin") || it.Size < 32*1024 {
			t.Errorf("stale item = %+v (newest err %v)", it, err)
		}
	}
	if !rule {
		t.Error("rule items are missing from the list")
	}
	if _, err := os.Stat(filepath.Join(home, "Downloads", "old.bin")); err != nil {
		t.Errorf("listing touched the file: %v", err)
	}
}

func TestCleanStaleFlagsOverride(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	home := staleCLIEnv(t)
	if names, _ := staleNames(t, "--stale-min", "8KB", "--stale-days", "30"); strings.Join(names, ",") != "mid.bin,old.bin" &&
		strings.Join(names, ",") != "old.bin,mid.bin" {
		t.Errorf("--stale-days 30: %v", names)
	}
	if names, _ := staleNames(t, "--stale-min", "8KB", "--stale-path", filepath.Join(home, "archive")); strings.Join(names, ",") != "deep.bin" {
		t.Errorf("--stale-path replaces the default paths: %v", names)
	}
	if names, _ := staleNames(t, "--stale-min", "8KB", "--stale-path", "~/archive", "--stale-path", "~/Downloads"); len(names) != 2 {
		t.Errorf("repeated --stale-path: %v", names)
	}
	if names, _ := staleNames(t, "--stale-days", "30"); len(names) != 0 {
		t.Errorf("default min size must hide 32KB files: %v", names)
	}
	if names, data := staleNames(t, "--stale-min", "8KB", "--no-stale"); len(names) != 0 || data.Stale != nil {
		t.Errorf("--no-stale: %v %+v", names, data.Stale)
	}
	// --only narrows the list to chosen rules, so the stale group is left out.
	if names, data := staleNames(t, "--stale-min", "8KB", "--only", "t-cache"); len(names) != 0 || data.Stale != nil {
		t.Errorf("--only: %v %+v", names, data.Stale)
	}
}

func TestCleanStaleConfig(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	home := staleCLIEnv(t)
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "diskman", "config.yaml")
	set := func(stale string) {
		if err := os.WriteFile(conf, []byte("agent:\n  delete_requires_tty: false\n"+stale), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("stale:\n  paths: [~/archive, ~/Downloads]\n  older_than: 30d\n  min_size: 8KB\n  exclude: [mid.bin]\n")
	if names, _ := staleNames(t); len(names) != 2 || strings.Contains(strings.Join(names, ","), "mid.bin") {
		t.Errorf("config: %v, want deep.bin and old.bin", names)
	}
	set("stale:\n  enabled: false\n  min_size: 8KB\n")
	if names, data := staleNames(t); len(names) != 0 || data.Stale != nil {
		t.Errorf("enabled: false: %v", names)
	}
	// A config error locks the stale group only: the rule list still comes out.
	for _, bad := range []string{
		"stale:\n  min_size: 8KB\n  pathz: []\n",
		"stale:\n  min_size: 8KB\n  paths: [\"~\"]\n",
		"stale:\n  min_size: 8KB\n  exclude: [\"a/b\"]\n",
	} {
		set(bad)
		names, data := staleNames(t, "--stale-path", filepath.Join(home, "archive"))
		if len(names) != 0 || data.Stale != nil || len(data.Items) == 0 {
			t.Errorf("%q: stale %v, items %d", bad, names, len(data.Items))
		}
	}
	// clean.exclude applies to the stale group as well.
	set("clean:\n  exclude: [~/Downloads/old.bin]\nstale:\n  min_size: 8KB\n")
	if names, _ := staleNames(t); len(names) != 0 {
		t.Errorf("clean.exclude ignored: %v", names)
	}
}

func TestCleanStaleForbiddenFlagFails(t *testing.T) {
	home := staleCLIEnv(t)
	for _, args := range [][]string{
		{"clean", "--dry-run", "--stale-path", "/"},
		{"clean", "--dry-run", "--stale-path", "~"},
		{"clean", "--dry-run", "--stale-path", home},
		{"clean", "--dry-run", "--stale-path", "/usr/share"},
		{"clean", "--dry-run", "--stale-days", "-1"},
		{"clean", "--dry-run", "--stale-min", "lots"},
		{"clean", "--dry-run", "--no-stale", "--stale-path", "/"},
		{"clean", "--dry-run", "--only", "stale"},
		{"clean", "--yes", "--only", "stale"},
		{"clean", "--yes", "--only", "t-cache,stale"},
	} {
		code, out := exitCodeOf(t, args...)
		if code != cliutil.ExitUsage {
			t.Errorf("%v: exit code = %d, want usage (%d); out %q", args, code, cliutil.ExitUsage, out)
		}
		if strings.Contains(out, "후보") {
			t.Errorf("%v: the list was printed before the error: %q", args, out)
		}
	}
}

func TestCleanYesNeverTouchesStale(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	home := staleCLIEnv(t)
	code, out := exitCodeOf(t, "clean", "--yes", "--only", "t-cache", "--format", "json", "--stale-min", "8KB", "--stale-days", "0")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	e := decodeOne(t, out)
	if len(e.Data.Results) != 1 || e.Data.Results[0].ID != "t-cache" {
		t.Errorf("results = %+v", e.Data.Results)
	}
	for _, rel := range []string{"Downloads/old.bin", "Downloads/mid.bin", "archive/deep.bin"} {
		if _, err := os.Stat(filepath.Join(home, rel)); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

func TestAgentCleanListsStaleWithoutDeleteCommand(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	staleCLIEnv(t)
	code, out := exitCodeOf(t, "clean", "--agent", "--stale-min", "8KB")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	var env struct {
		Data struct {
			staleListOut
			HumanCommand string `json:"human_command"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("out %q err %v", out, err)
	}
	var stale int
	for _, it := range env.Data.Items {
		if it.Group == string(cleanup.GroupStale) {
			stale++
		}
	}
	if stale != 1 || strings.Contains(env.Data.HumanCommand, "stale") {
		t.Errorf("stale items %d, human_command %q", stale, env.Data.HumanCommand)
	}
}
