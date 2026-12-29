// @author Seok Kyun. Choi.
// @since 2026-12-03
package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// staleEnv returns an Env whose home is a temp dir.
func staleEnv(t *testing.T) Env {
	t.Helper()
	home := realPath(t.TempDir())
	return Env{Home: home, TmpDir: filepath.Join(home, "tmp")}
}

func old(t *testing.T, root string) {
	t.Helper()
	touchTree(t, root, time.Now().Add(-400*24*time.Hour))
}

func stalePaths(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Paths...)
	}
	slices.Sort(out)
	return out
}

func staleOpts(roots ...string) StaleOptions {
	return StaleOptions{Roots: roots, OlderThan: 180 * 24 * time.Hour, MinSize: 8 * 1024}
}

func TestStalePathForbidden(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env := staleEnv(t)
	home := env.Home
	orig := isMountPoint
	isMountPoint = func(p string) bool { return p == "/Volumes/Develop" || p == "/mnt/c" }
	t.Cleanup(func() { isMountPoint = orig })

	cases := []struct {
		goos, path string
		forbidden  bool
	}{
		{"darwin", "/", true},
		{"darwin", home, true},
		{"darwin", filepath.Dir(home), true},
		{"darwin", filepath.Join(home, "Library"), true},
		{"darwin", filepath.Join(home, "Library", "x"), true},
		{"darwin", "/System/Library", true},
		{"darwin", "/Applications", true},
		{"darwin", "/private/tmp/x", true},
		{"darwin", "/Users", true},
		{"darwin", "/Volumes", true},
		{"darwin", "/Volumes/Develop", true},
		{"darwin", "/Volumes/Unmounted", true},
		{"darwin", "/Volumes/Develop/archive", false},
		{"darwin", "/Users/Shared/old", false},
		{"darwin", filepath.Join(home, "Downloads"), false},
		{"darwin", filepath.Join(home, ".config", "x"), false},
		{"linux", "/", true},
		{"linux", home, true},
		{"linux", "/home", true},
		{"linux", "/etc/x", true},
		{"linux", "/lib64", true},
		{"linux", "/usr/local/share", true},
		{"linux", "/var/lib/x", true},
		{"linux", "/mnt", true},
		{"linux", "/mnt/c", true},
		{"linux", "/mnt/c/Users/me/Downloads", false},
		{"linux", filepath.Join(home, ".config"), true},
		{"linux", filepath.Join(home, ".local", "share", "x"), true},
		{"linux", filepath.Join(home, ".cache"), true},
		{"linux", filepath.Join(home, "Library", "x"), false},
		{"linux", filepath.Join(home, "work"), false},
		{"linux", "/data/archive", false},
	}
	for _, c := range cases {
		why := staleForbidden(c.path, env, c.goos)
		if (why != "") != c.forbidden {
			t.Errorf("%s %s: forbidden = %q, want forbidden %v", c.goos, c.path, why, c.forbidden)
		}
	}

	if _, err := staleRoots([]string{"~/Downloads", "~"}, env, "linux"); err == nil {
		t.Error("staleRoots accepted the home directory")
	}
	// A symlink is judged by where it really points.
	link := filepath.Join(home, "link")
	if err := os.MkdirAll(filepath.Join(home, ".cache", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".cache", "deep"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := staleRoots([]string{link}, env, "linux"); err == nil {
		t.Error("staleRoots accepted a link into a forbidden folder")
	}
}

func TestStalePathsDedupeNested(t *testing.T) {
	env := staleEnv(t)
	got, err := staleRoots([]string{"~/work/a/b", "~/work/a", "~/Downloads", "~/work/ab", "~/work/a"}, env, "linux")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(env.Home, "Downloads"), filepath.Join(env.Home, "work", "a"), filepath.Join(env.Home, "work", "ab")}
	if !slices.Equal(got, want) {
		t.Errorf("roots = %v, want %v", got, want)
	}
}

func TestCollectStaleStopsAtOldItem(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Downloads")
	mkfile(t, filepath.Join(root, "old-project", "src", "big.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "old-project", "small.txt"), 10)
	mkfile(t, filepath.Join(root, "old.iso"), 32*1024)
	mkfile(t, filepath.Join(root, "old-small.txt"), 10)
	mkfile(t, filepath.Join(root, "active", "old-inner", "data.bin"), 32*1024)
	mkfile(t, filepath.Join(root, "active", "old-tiny", "x"), 10)
	old(t, root)
	mkfile(t, filepath.Join(root, "active", "new.bin"), 32*1024)
	mkfile(t, filepath.Join(root, "new.bin"), 32*1024)
	if err := os.Symlink(filepath.Join(root, "old.iso"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	items, warnings := CollectStale(staleOpts(root), nil, env)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
	want := []string{
		filepath.Join(root, "active", "old-inner"),
		filepath.Join(root, "old-project"),
		filepath.Join(root, "old.iso"),
	}
	if got := stalePaths(items); !slices.Equal(got, want) {
		t.Fatalf("stale paths = %v, want %v", got, want)
	}
	if items[0].Paths[0] != filepath.Join(root, "old-project") {
		t.Errorf("largest first: got %s", items[0].Paths[0])
	}
	for _, it := range items {
		if it.Rule.ID != StaleID || it.Rule.Group != GroupStale || it.Status != StatusReady {
			t.Errorf("item %s: rule %+v status %s", it.Paths[0], it.Rule, it.Status)
		}
		if want := measurePaths(it.Paths); it.Size != want {
			t.Errorf("item %s: size %d, want %d", it.Paths[0], it.Size, want)
		}
		if age := time.Since(it.Newest); age < 399*24*time.Hour || age > 401*24*time.Hour {
			t.Errorf("item %s: newest %s", it.Paths[0], it.Newest)
		}
	}
}

func TestCollectStaleSkipsRuleMatchedPath(t *testing.T) {
	env := staleEnv(t)
	root := filepath.Join(env.Home, "go")
	mod := filepath.Join(root, "pkg", "mod")
	mkfile(t, filepath.Join(mod, "cache.bin"), 256*1024)
	mkfile(t, filepath.Join(root, "pkg", "sumdb", "db.bin"), 32*1024)
	old(t, root)
	covered := []Item{{Rule: &Rule{ID: "go-mod-cache", Group: GroupReview, Action: ActionCommand}, Paths: []string{mod}}}

	items, _ := CollectStale(staleOpts(root), covered, env)
	if got, want := stalePaths(items), []string{filepath.Join(root, "pkg")}; !slices.Equal(got, want) {
		t.Fatalf("stale paths = %v, want %v", got, want)
	}
	if want := measurePaths([]string{filepath.Join(root, "pkg", "sumdb")}); items[0].Size != want {
		t.Errorf("size %d includes the rule-matched path, want %d", items[0].Size, want)
	}
	if !strings.Contains(items[0].Note, "1곳") {
		t.Errorf("note = %q, want it to mention the left-out path", items[0].Note)
	}

	// A fresh file inside the rule-matched path does not make the rest young.
	mkfile(t, filepath.Join(mod, "fresh.bin"), 10)
	touchTree(t, filepath.Join(root, "pkg", "sumdb"), time.Now().Add(-400*24*time.Hour))
	if err := chtimes(filepath.Join(root, "pkg"), time.Now().Add(-400*24*time.Hour), time.Now().Add(-400*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	items, _ = CollectStale(staleOpts(root), covered, env)
	if len(items) != 1 {
		t.Errorf("after a write inside the rule path: %v", stalePaths(items))
	}

	// A root that lies inside a rule item is not scanned at all.
	if err := os.MkdirAll(filepath.Join(mod, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	items, warnings := CollectStale(staleOpts(filepath.Join(mod, "sub")), covered, env)
	if len(items) != 0 || len(warnings) != 1 {
		t.Errorf("root inside a rule item: items %v warnings %v", stalePaths(items), warnings)
	}
}

func TestCollectStaleRespectsExclude(t *testing.T) {
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Documents")
	mkfile(t, filepath.Join(root, "keep", "a.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "archive", "b.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "archive", "private", "c.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "thesis.keep"), 64*1024)
	old(t, root)

	var err error
	if env.Exclude, err = NewExcluder([]string{"~/Documents/keep"}, env.Home); err != nil {
		t.Fatal(err)
	}
	opts := staleOpts(root)
	if opts.Exclude, err = NewExcluder([]string{"private", "*.keep"}, env.Home); err != nil {
		t.Fatal(err)
	}
	items, _ := CollectStale(opts, nil, env)
	if got, want := stalePaths(items), []string{filepath.Join(root, "archive")}; !slices.Equal(got, want) {
		t.Fatalf("stale paths = %v, want %v", got, want)
	}
	if want := measurePaths([]string{filepath.Join(root, "archive", "b.bin")}); items[0].Size != want {
		t.Errorf("size %d, want %d (excluded folder left out)", items[0].Size, want)
	}
}

func TestCollectStaleUnreadableDirIsNotOld(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Downloads")
	locked := filepath.Join(root, "bundle", "locked")
	mkfile(t, filepath.Join(locked, "x.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "bundle", "open", "y.bin"), 64*1024)
	old(t, root)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	items, _ := CollectStale(staleOpts(root), nil, env)
	if got, want := stalePaths(items), []string{filepath.Join(root, "bundle", "open")}; !slices.Equal(got, want) {
		t.Errorf("stale paths = %v, want %v", got, want)
	}
}

func TestCollectStaleSkipsMissingAndUnreadableRoot(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	env := staleEnv(t)
	denied := filepath.Join(env.Home, "Desktop")
	if err := os.MkdirAll(denied, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(denied, 0o755) })
	items, warnings := CollectStale(staleOpts(filepath.Join(env.Home, "Nope"), denied), nil, env)
	if len(items) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "권한") {
		t.Errorf("items %v warnings %v", items, warnings)
	}
}

func TestCollectStaleInUseWhenProbeFails(t *testing.T) {
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Downloads")
	mkfile(t, filepath.Join(root, "a.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "b", "c.bin"), 64*1024)
	old(t, root)

	items, _ := CollectStale(staleOpts(root), nil, env)
	if len(items) != 2 {
		t.Fatalf("items = %v", stalePaths(items))
	}
	busy := slices.Clone(items)
	MarkStaleInUse(busy, []string{filepath.Join(root, "b", "c.bin")}, nil)
	for _, it := range busy {
		want := StatusReady
		if it.Paths[0] == filepath.Join(root, "b") {
			want = StatusInUse
		}
		if it.Status != want {
			t.Errorf("%s: status %s, want %s", it.Paths[0], it.Status, want)
		}
	}
	MarkStaleInUse(items, nil, errors.New("lsof 없음"))
	for _, it := range items {
		if it.Status != StatusInUse {
			t.Errorf("%s: status %s, want in-use when the lookup failed", it.Paths[0], it.Status)
		}
	}
}

func TestDeleteRefusesStaleItem(t *testing.T) {
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Downloads")
	file := filepath.Join(root, "a.bin")
	mkfile(t, file, 64*1024)
	old(t, root)
	items, _ := CollectStale(staleOpts(root), nil, env)
	if len(items) != 1 {
		t.Fatalf("items = %v", stalePaths(items))
	}
	res := Delete(items[0], env, nil)
	if res.Outcome != "skipped" || res.Freed != 0 || res.Reason != StaleSkipReason {
		t.Errorf("result = %+v", res)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("stale item was deleted: %v", err)
	}
}

func TestStaleICloudWarning(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env := staleEnv(t)
	home := env.Home
	docs := filepath.Join(home, "Documents")
	downloads := filepath.Join(home, "Downloads")
	drive := filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")

	if got := staleICloudWarning([]string{docs}, env, "linux"); got != "" {
		t.Errorf("linux: %q", got)
	}
	if got := staleICloudWarning([]string{docs, downloads}, env, "darwin"); got != "" {
		t.Errorf("no iCloud Drive folder: %q", got)
	}
	if err := os.MkdirAll(drive, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := staleICloudWarning([]string{docs}, env, "darwin"); got != "" {
		t.Errorf("iCloud Drive without Desktop & Documents: %q", got)
	}
	if err := os.Symlink(docs, filepath.Join(drive, "Documents")); err != nil {
		t.Fatal(err)
	}
	if got := staleICloudWarning([]string{filepath.Join(home, "Desktop", "old")}, env, "darwin"); got != ICloudSynced {
		t.Errorf("Desktop & Documents on: %q", got)
	}
	if got := staleICloudWarning([]string{downloads}, env, "darwin"); got != "" {
		t.Errorf("Downloads is never synced: %q", got)
	}
	if os.Getuid() != 0 {
		mobile := filepath.Dir(drive)
		if err := os.Chmod(mobile, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(mobile, 0o755) })
		if got := staleICloudWarning([]string{docs}, env, "darwin"); got != ICloudUnknown {
			t.Errorf("unreadable iCloud folder: %q, want the unknown warning", got)
		}
	}
}
