// @author Seok Kyun. Choi.
// @since 2026-10-26
package cleanup

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// onThisSystem puts a rooted Unix-style test path on a drive where the system
// has drives: Windows paths always carry one, and a rooted pattern without
// one could never match (checkPattern refuses it). Elsewhere it is the path.
func onThisSystem(p string) string {
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") {
		return "C:" + p
	}
	return p
}

func TestExcluderMatch(t *testing.T) {
	home := onThisSystem("/Users/u")
	tests := []struct {
		name     string
		patterns []string
		path     string
		want     bool
	}{
		{"bare name matches any component", []string{".git"}, home + "/work/app/.git/objects/x", true},
		{"bare name does not match a longer name", []string{".git"}, home + "/work/.github/a", false},
		{"bare name glob", []string{"*.keep"}, home + "/a/b/notes.keep", true},
		{"names are matched below home only", []string{"Users"}, home + "/a", false},
		{"names outside home use the full path", []string{"scratch"}, "/private/tmp/scratch/x", true},
		{"absolute path excludes itself", []string{"/Users/u/Library/Caches/Google"}, home + "/Library/Caches/Google", true},
		{"absolute path excludes beneath", []string{"/Users/u/Library/Caches/Google"}, home + "/Library/Caches/Google/Chrome/x", true},
		{"absolute path does not exclude siblings", []string{"/Users/u/Library/Caches/Google"}, home + "/Library/Caches/Googled", false},
		{"tilde expands", []string{"~/Library/Caches/Google"}, home + "/Library/Caches/Google/a", true},
		{"star stays inside one component", []string{"~/Library/*/Google"}, home + "/Library/Caches/x/Google", false},
		{"star matches one component", []string{"~/Library/*/Google"}, home + "/Library/Caches/Google", true},
		{"double star spans components", []string{"~/**/node_modules"}, home + "/a/b/c/node_modules/x", true},
		{"double star spans zero components", []string{"~/**/node_modules"}, home + "/node_modules", true},
		{"leading **/ means anywhere", []string{"**/build/out"}, home + "/p/q/build/out/a.o", true},
		{"character class", []string{"~/logs/app-[0-9]"}, home + "/logs/app-7/x", true},
		{"unrelated path", []string{".git", "~/x"}, home + "/Library/Logs/a.log", false},
	}
	for _, tt := range tests {
		patterns := make([]string, len(tt.patterns))
		for i, p := range tt.patterns {
			patterns[i] = onThisSystem(p)
		}
		ex, err := NewExcluder(patterns, home)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if got := ex.Match(onThisSystem(tt.path)); got != tt.want {
			t.Errorf("%s: Match(%q) = %v, want %v", tt.name, tt.path, got, tt.want)
		}
	}
}

func TestExcluderInvalidPatterns(t *testing.T) {
	for _, p := range []string{"", "  ", "relative/path", "a/b", "[", "/ok/[bad", "~/x/[bad"} {
		if _, err := NewExcluder([]string{p}, "/h"); err == nil {
			t.Errorf("pattern %q must be rejected", p)
		}
	}
}

func TestExcluderNilAndEmpty(t *testing.T) {
	var nilEx *Excluder
	if nilEx.Match("/a") || !nilEx.Empty() {
		t.Error("nil excluder excludes nothing")
	}
	ex, _ := NewExcluder(nil, "/h")
	if ex.Match("/h/a") || !ex.Empty() {
		t.Error("empty excluder excludes nothing")
	}
}

func TestExcluderFollowsSymlinks(t *testing.T) {
	needSymlinks(t)
	env := testEnv(t)
	real := filepath.Join(env.Home, "real")
	mkfile(t, filepath.Join(real, "f"), 10)
	link := filepath.Join(env.Home, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	ex, _ := NewExcluder([]string{filepath.Join(realPath(env.Home), "real")}, env.Home)
	if !ex.Match(filepath.Join(link, "f")) {
		t.Error("a path reached through a symlink to an excluded folder is excluded")
	}
}

func TestCollectSkipsExcludedMatchesAndSizes(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, ".cache", "keep-me", "a"), 8192)
	mkfile(t, filepath.Join(env.Home, ".cache", "junk", "b"), 8192)
	mkfile(t, filepath.Join(env.Home, ".cache", "mixed", "drop", "c"), 8192)
	mkfile(t, filepath.Join(env.Home, ".cache", "mixed", "precious", "d"), 1<<20)
	env.Exclude, _ = NewExcluder([]string{"keep-me", "precious"}, env.Home)
	rules := []Rule{{ID: "cache", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/.cache/*"}}}

	items, _ := Collect(rules, env, nil)

	if itemByPath(items, filepath.Join(env.Home, ".cache", "keep-me")) != nil {
		t.Error("an excluded match must not be a candidate")
	}
	if itemByPath(items, filepath.Join(env.Home, ".cache", "junk")) == nil {
		t.Error("the other match must remain")
	}
	mixed := itemByPath(items, filepath.Join(env.Home, ".cache", "mixed"))
	if mixed == nil || mixed.Size >= 1<<20 {
		t.Errorf("mixed = %+v: the excluded subfolder must not be counted in the size", mixed)
	}
}

func TestDeleteContentsKeepsExcludedEntries(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	mkfile(t, filepath.Join(dir, "junk", "a"), 4096)
	mkfile(t, filepath.Join(dir, "sub", "keep.keep"), 4096)
	mkfile(t, filepath.Join(dir, "sub", "drop"), 4096)
	mkfile(t, filepath.Join(dir, "protected", "deep", "x"), 4096)
	env.Exclude, _ = NewExcluder([]string{"*.keep", "~/.cache/tool/protected"}, env.Home)

	res := Delete(Item{Rule: &Rule{ID: "tool", Action: ActionContents}, Paths: []string{dir}}, env, nil)

	if res.Outcome != "ok" {
		t.Fatalf("result = %+v", res)
	}
	for _, p := range []string{"sub/keep.keep", "protected/deep/x"} {
		if !exists(filepath.Join(dir, p)) {
			t.Errorf("%s is excluded and must survive", p)
		}
	}
	for _, p := range []string{"junk", "sub/drop"} {
		if exists(filepath.Join(dir, p)) {
			t.Errorf("%s must be deleted", p)
		}
	}
}

func TestDeleteRefusesExcludedItemPath(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	mkfile(t, filepath.Join(dir, "a"), 4096)
	env.Exclude, _ = NewExcluder([]string{"tool"}, env.Home)

	res := Delete(Item{Rule: &Rule{ID: "tool", Action: ActionRemove}, Paths: []string{dir}}, env, nil)

	if res.Outcome != "skipped" || !exists(filepath.Join(dir, "a")) {
		t.Errorf("result = %+v: an excluded item must be skipped and left alone", res)
	}
}

func TestCommandItemOverlappingExcludeIsUnavailable(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, "Library", "Caches", "go-build")
	mkfile(t, filepath.Join(dir, "ab", "x"), 8192)
	mkfile(t, filepath.Join(dir, "keep", "y"), 8192)
	env.Exclude, _ = NewExcluder([]string{"keep"}, env.Home)
	rules := []Rule{{ID: "go", Group: GroupSafe, Action: ActionCommand, Command: []string{"true"}, Paths: []string{"~/Library/Caches/go-build"}}}

	items, _ := Collect(rules, env, nil)

	if len(items) != 1 || items[0].Status != StatusUnavailable {
		t.Fatalf("items = %+v, want one unavailable item", items)
	}
	res := Delete(items[0], env, nil)
	if res.Outcome != "skipped" {
		t.Errorf("result = %+v: the command must not run over excluded entries", res)
	}
}

func filesRule() *Rule {
	return &Rule{ID: "logs", Group: GroupSafe, Action: ActionFiles, NameGlob: []string{"*.log", "daemon-*.out.log"},
		OlderThan: Duration(7 * 24 * time.Hour), Paths: []string{"~/logs"}}
}

func TestCollectFiles(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "logs")
	old := time.Now().Add(-30 * 24 * time.Hour)
	mkfile(t, filepath.Join(root, "ver1", "old.log"), 8192)
	mkfile(t, filepath.Join(root, "ver1", "new.log"), 8192)
	mkfile(t, filepath.Join(root, "ver1", "data.txt"), 8192)
	mkfile(t, filepath.Join(root, "ver2", "deep", "old2.log"), 8192)
	mkfile(t, filepath.Join(root, "skip", "gone.log"), 8192)
	for _, p := range []string{"ver1/old.log", "ver1/data.txt", "ver2/deep/old2.log", "skip/gone.log"} {
		if err := chtimes(filepath.Join(root, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	env.Exclude, _ = NewExcluder([]string{"skip"}, env.Home)

	items, _ := Collect([]Rule{*filesRule()}, env, nil)

	if len(items) != 1 {
		t.Fatalf("items = %+v, want one grouped item", items)
	}
	got := map[string]bool{}
	for _, p := range items[0].Paths {
		got[p] = true
	}
	for _, p := range []string{"ver1/old.log", "ver2/deep/old2.log"} {
		if !got[filepath.Join(root, p)] {
			t.Errorf("%s must be a candidate", p)
		}
	}
	for _, p := range []string{"ver1/new.log", "ver1/data.txt", "skip/gone.log"} {
		if got[filepath.Join(root, p)] {
			t.Errorf("%s must not be a candidate (new, wrong name, or excluded)", p)
		}
	}
	if items[0].Size <= 0 {
		t.Error("size must be the sum of the files")
	}
}

func TestCollectFilesIgnoresSymlinks(t *testing.T) {
	needSymlinks(t)
	env := testEnv(t)
	root := filepath.Join(env.Home, "logs")
	outside := filepath.Join(env.Home, "Documents", "precious.log")
	mkfile(t, outside, 8192)
	old := time.Now().Add(-30 * 24 * time.Hour)
	_ = chtimes(outside, old, old)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.log")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "dirlink")); err != nil {
		t.Fatal(err)
	}

	items, _ := Collect([]Rule{*filesRule()}, env, nil)

	if len(items) != 0 {
		t.Errorf("items = %+v: symlinks must not be followed or listed", items)
	}
}

func TestDeleteFilesRechecksEachFile(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "logs")
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, f := range []string{"a.log", "b.log", "c.log", "d.log"} {
		mkfile(t, filepath.Join(root, f), 8192)
		_ = chtimes(filepath.Join(root, f), old, old)
	}
	items, _ := Collect([]Rule{*filesRule()}, env, nil)
	if len(items) != 1 || len(items[0].Paths) != 4 {
		t.Fatalf("items = %+v", items)
	}
	now := time.Now()
	_ = chtimes(filepath.Join(root, "b.log"), now, now) // written to after listing
	env.Exclude, _ = NewExcluder([]string{"c.log"}, env.Home)
	_ = os.Remove(filepath.Join(root, "d.log")) // vanished

	res := Delete(items[0], env, nil)

	if exists(filepath.Join(root, "a.log")) {
		t.Error("a.log must be deleted")
	}
	for _, f := range []string{"b.log", "c.log"} {
		if !exists(filepath.Join(root, f)) {
			t.Errorf("%s must survive (modified since listing / excluded)", f)
		}
	}
	if !exists(root) {
		t.Error("directories are never deleted by a files rule")
	}
	if res.Freed <= 0 {
		t.Errorf("result = %+v, want freed bytes", res)
	}
}

func TestInUseFilesAreKeptOthersDeleted(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "logs")
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, f := range []string{"open.log", "idle.log"} {
		mkfile(t, filepath.Join(root, f), 8192)
		_ = chtimes(filepath.Join(root, f), old, old)
	}
	items, _ := Collect([]Rule{*filesRule()}, env, nil)

	MarkInUse(items, []string{filepath.Join(root, "open.log")}, nil)

	if items[0].Status != StatusReady || len(items[0].Paths) != 1 || filepath.Base(items[0].Paths[0]) != "idle.log" {
		t.Errorf("item = %+v: only the open file must be left out", items[0])
	}
	MarkInUse(items, []string{filepath.Join(root, "idle.log")}, nil)
	if items[0].Status != StatusInUse {
		t.Errorf("status = %s, want in-use when every file is open", items[0].Status)
	}
}

func TestDedupeFilesItemLosesOnlyCoveredFiles(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "logs")
	old := time.Now().Add(-30 * 24 * time.Hour)
	mkfile(t, filepath.Join(root, "dirA", "a.log"), 8192)
	mkfile(t, filepath.Join(root, "dirB", "b.log"), 8192)
	for _, p := range []string{"dirA/a.log", "dirB/b.log"} {
		_ = chtimes(filepath.Join(root, p), old, old)
	}
	rules := []Rule{
		{ID: "dir", Group: GroupSafe, Action: ActionRemove, Paths: []string{"~/logs/dirA"}},
		*filesRule(),
	}

	items, _ := Collect(rules, env, nil)

	var files *Item
	for i := range items {
		if items[i].Rule.ID == "logs" {
			files = &items[i]
		}
	}
	if files == nil || len(files.Paths) != 1 || filepath.Base(files.Paths[0]) != "b.log" {
		t.Errorf("items = %+v: the files item must keep b.log and drop a.log (inside dirA)", items)
	}
}

func TestValidateFilesRule(t *testing.T) {
	base := Rule{ID: "x", Group: GroupSafe, Reason: "r", Action: ActionFiles, Paths: []string{"~/x"},
		NameGlob: []string{"*.log"}, OlderThan: Duration(time.Hour)}
	if err := validateRule(base); err != nil {
		t.Fatalf("valid files rule rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Rule){
		"no name_glob":      func(r *Rule) { r.NameGlob = nil },
		"bad name_glob":     func(r *Rule) { r.NameGlob = []string{"["} },
		"no older_than":     func(r *Rule) { r.OlderThan = 0 },
		"with command":      func(r *Rule) { r.Command = []string{"x"} },
		"name_glob on else": func(r *Rule) { r.Action = ActionRemove },
	} {
		r := base
		mutate(&r)
		if validateRule(r) == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

func TestDiscoverFindsLogsAndTempFiles(t *testing.T) {
	env := testEnv(t)
	big := discoverMinFile + 4096
	mkfile(t, filepath.Join(env.Home, "proj", "server.log"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "app.log.3"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "hs_err_pid123.log"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "download.crdownload"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "small.log"), 4096)
	mkfile(t, filepath.Join(env.Home, "proj", "notes.txt"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "node_modules", "dep", "x.log"), big)
	mkfile(t, filepath.Join(env.Home, "proj", ".git", "y.log"), big)
	mkfile(t, filepath.Join(env.Home, "proj", "skipme", "z.log"), big)
	mkfile(t, filepath.Join(env.Home, "work", "logs", "a"), discoverMinSize+4096)
	env.Exclude, _ = NewExcluder([]string{"skipme"}, env.Home)

	got := map[string]string{}
	for _, d := range Discover(env, nil) {
		got[d.Path] = d.Kind
	}

	want := map[string]string{
		filepath.Join(env.Home, "proj", "server.log"):          KindLog,
		filepath.Join(env.Home, "proj", "app.log.3"):           KindLog,
		filepath.Join(env.Home, "proj", "hs_err_pid123.log"):   KindLog,
		filepath.Join(env.Home, "proj", "download.crdownload"): KindTemp,
		filepath.Join(env.Home, "work", "logs"):                KindDir,
	}
	for p, k := range want {
		if got[p] != k {
			t.Errorf("%s: kind %q, want %q", p, got[p], k)
		}
	}
	for _, p := range []string{"proj/small.log", "proj/notes.txt", "proj/node_modules/dep/x.log", "proj/.git/y.log", "proj/skipme/z.log"} {
		if _, ok := got[filepath.Join(env.Home, p)]; ok {
			t.Errorf("%s must not be reported", p)
		}
	}
}

func TestDiscoverSkipsCoveredAndCapsPerKind(t *testing.T) {
	env := testEnv(t)
	big := discoverMinFile + 4096
	mkfile(t, filepath.Join(env.Home, "covered", "a.log"), big)
	for i := 0; i < discoverPerKind+5; i++ {
		mkfile(t, filepath.Join(env.Home, "many", "f"+string(rune('a'+i))+".log"), big)
	}
	covering := []Item{{Rule: &Rule{ID: "r"}, Paths: []string{filepath.Join(env.Home, "covered")}}}

	found := Discover(env, covering)

	logs := 0
	for _, d := range found {
		if d.Kind == KindLog {
			logs++
		}
		if filepath.Dir(d.Path) == filepath.Join(env.Home, "covered") {
			t.Errorf("%s is covered by a rule and must not be reported", d.Path)
		}
	}
	if logs != discoverPerKind {
		t.Errorf("reported %d logs, want the cap %d", logs, discoverPerKind)
	}
}

func TestDiscoverLogsTempLeavesOutCaches(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, "Library", "Caches", "someapp", "blob"), discoverMinSize+4096)
	mkfile(t, filepath.Join(env.Home, "proj", "server.log"), discoverMinFile+4096)

	found := DiscoverLogsTemp(env, nil)

	var log bool
	for _, d := range found {
		if d.Kind == KindCache {
			t.Errorf("%s: cache directories are not part of DiscoverLogsTemp", d.Path)
		}
		if d.Path == filepath.Join(env.Home, "proj", "server.log") {
			log = true
		}
	}
	if !log {
		t.Errorf("found = %+v, want proj/server.log", found)
	}
}

// A home reached through a symlink (macOS t.TempDir() lives under /var →
// /private/var): "~/…" in clean.exclude must still hit the resolved candidate
// paths that stale collection and the pre-trash re-check work with.
func TestExcludeTildeWithSymlinkedHome(t *testing.T) {
	needSymlinks(t)
	base := realPath(t.TempDir())
	realHome := filepath.Join(base, "real")
	if err := os.MkdirAll(realHome, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realHome, link); err != nil {
		t.Fatal(err)
	}
	env := Env{Home: link, TmpDir: filepath.Join(realHome, "tmp")}
	env.Trasher = &fakeTrasher{}
	root := filepath.Join(realHome, "Downloads")
	mkfile(t, filepath.Join(root, "old.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "other.bin"), 64*1024)
	old(t, root)

	ex, err := NewExcluder([]string{"~/Downloads/old.bin"}, env.Home)
	if err != nil {
		t.Fatal(err)
	}
	env.Exclude = ex
	for _, p := range []string{
		filepath.Join(link, "Downloads", "old.bin"),
		filepath.Join(realHome, "Downloads", "old.bin"),
	} {
		if !ex.Match(p) {
			t.Errorf("Match(%s) = false", p)
		}
	}
	if ex.Match(filepath.Join(realHome, "Downloads", "other.bin")) {
		t.Error("sibling matched")
	}

	// Collection leaves the excluded file out.
	opts := staleOpts(root)
	items, _ := CollectStale(opts, nil, env)
	if got, want := stalePaths(items), []string{filepath.Join(root, "other.bin")}; !slices.Equal(got, want) {
		t.Fatalf("stale paths = %v, want %v", got, want)
	}

	// The re-check right before the trash move refuses it as well, even
	// when the item was listed before the exclude existed.
	env.Exclude = nil
	items, _ = CollectStale(opts, nil, env)
	if len(items) != 2 {
		t.Fatalf("items without exclude = %v", stalePaths(items))
	}
	env.Exclude = ex
	trasher := &fakeTrasher{}
	env.Trasher = trasher
	for _, it := range items {
		res := TrashStale(it, opts, nil, env)
		if filepath.Base(it.Paths[0]) == "old.bin" {
			wantSkipped(t, res, trasher, "제외")
		}
	}
	if len(trasher.calls) != 1 || filepath.Base(trasher.calls[0]) != "other.bin" {
		t.Errorf("trashed %v, want only other.bin", trasher.calls)
	}
}
