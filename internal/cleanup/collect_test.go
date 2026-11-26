// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// mkfile creates path (and parents) with size bytes.
func mkfile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func touchTree(t *testing.T, root string, at time.Time) {
	t.Helper()
	err := filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, at, at)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func itemByPath(items []Item, path string) *Item {
	for i := range items {
		for _, p := range items[i].Paths {
			if p == path {
				return &items[i]
			}
		}
	}
	return nil
}

func TestCollectGlobAndCapture(t *testing.T) {
	env := testEnv(t)
	support := filepath.Join(env.Home, "Library", "Application Support")
	mkfile(t, filepath.Join(support, "Notion", "Cache", "a"), 4096)
	mkfile(t, filepath.Join(support, "Code", "Cache", "b"), 4096)
	rules := []Rule{{ID: "electron", Group: GroupSafe, Action: ActionContents, App: "{1}",
		Paths: []string{"~/Library/Application Support/*/Cache"}}}

	items, _ := Collect(rules, env, nil)

	notion := itemByPath(items, filepath.Join(support, "Notion", "Cache"))
	if notion == nil || notion.App != "Notion" || notion.Size == 0 {
		t.Fatalf("Notion item = %+v, want App Notion with size", notion)
	}
	if itemByPath(items, filepath.Join(support, "Code", "Cache")) == nil {
		t.Error("Code/Cache must be a separate item")
	}
}

func TestCollectMarkerRequired(t *testing.T) {
	env := testEnv(t)
	support := filepath.Join(env.Home, "Library", "Application Support")
	mkfile(t, filepath.Join(support, "Electron", "Cache", "a"), 4096)
	mkfile(t, filepath.Join(support, "Electron", "Code Cache", "b"), 4096)
	mkfile(t, filepath.Join(support, "Other", "Cache", "c"), 4096)
	rules := []Rule{{ID: "electron", Group: GroupSafe, Action: ActionContents, Marker: []string{"Code Cache"},
		Paths: []string{"~/Library/Application Support/*/Cache"}}}

	items, _ := Collect(rules, env, nil)

	if itemByPath(items, filepath.Join(support, "Electron", "Cache")) == nil {
		t.Error("app root with the marker must match")
	}
	if itemByPath(items, filepath.Join(support, "Other", "Cache")) != nil {
		t.Error("app root without the marker must not match")
	}
}

func TestCollectOlderThanUsesNewestMtime(t *testing.T) {
	env := testEnv(t)
	old := time.Now().Add(-30 * 24 * time.Hour)
	mkfile(t, filepath.Join(env.TmpDir, "stale", "f"), 4096)
	mkfile(t, filepath.Join(env.TmpDir, "active", "deep", "f"), 4096)
	touchTree(t, env.TmpDir, old)
	recent := time.Now()
	if err := os.Chtimes(filepath.Join(env.TmpDir, "active", "deep", "f"), recent, recent); err != nil {
		t.Fatal(err)
	}
	rules := []Rule{{ID: "tmp-old", Group: GroupReview, Action: ActionRemove,
		OlderThan: Duration(7 * 24 * time.Hour), Paths: []string{env.TmpDir}}}

	items, _ := Collect(rules, env, nil)

	if len(items) != 1 {
		t.Fatalf("items = %+v, want 1 grouped item", items)
	}
	if got := items[0].Paths; len(got) != 1 || got[0] != filepath.Join(env.TmpDir, "stale") {
		t.Errorf("Paths = %v, want only stale (active has a recent deep file)", got)
	}
}

func TestCollectDedupesNestedItems(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, ".cache", "uv", "x"), 4096)
	mkfile(t, filepath.Join(env.Home, ".cache", "other"), 4096)
	rules := []Rule{
		{ID: "uv", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/.cache/uv"}},
		{ID: "all-cache", Group: GroupReview, Action: ActionContents, Paths: []string{"~/.cache"}},
	}

	items, _ := Collect(rules, env, nil)

	if len(items) != 1 || items[0].Rule.ID != "all-cache" {
		t.Errorf("items = %+v, want only the outer all-cache item", items)
	}
}

func TestCollectRejectsForbiddenAndOutsideRoots(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, "Library", "Caches", "x"), 4096)
	outside := filepath.Join(filepath.Dir(env.Home), "outside")
	mkfile(t, filepath.Join(outside, "y"), 4096)
	if err := os.Symlink(outside, filepath.Join(env.Home, "link")); err != nil {
		t.Fatal(err)
	}
	rules := []Rule{
		{ID: "caches-root", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/Library/Caches"}},
		{ID: "via-link", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/link"}},
		{ID: "abs-outside", Group: GroupSafe, Action: ActionContents, Paths: []string{outside}},
	}

	items, skipped := Collect(rules, env, nil)

	if len(items) != 0 {
		t.Errorf("items = %+v, want none", items)
	}
	if len(skipped) != 3 {
		t.Errorf("skipped = %v, want 3 reasons", skipped)
	}
}

func TestCollectMergesSameAppPaths(t *testing.T) {
	env := testEnv(t)
	support := filepath.Join(env.Home, "Library", "Application Support")
	mkfile(t, filepath.Join(support, "Windsurf", "Cache", "a"), 4096)
	mkfile(t, filepath.Join(support, "Windsurf", "GPUCache", "b"), 4096)
	rules := []Rule{{ID: "electron", Group: GroupSafe, Action: ActionContents, App: "{1}",
		Paths: []string{"~/Library/Application Support/*/Cache", "~/Library/Application Support/*/GPUCache"}}}

	items, _ := Collect(rules, env, nil)

	if len(items) != 1 || len(items[0].Paths) != 2 || items[0].App != "Windsurf" {
		t.Errorf("items = %+v, want one Windsurf item with both cache dirs", items)
	}
}

// A directory whose open() hangs (a FIFO stands in) must not stop the
// listing: its siblings are still found and the path is remembered.
func TestCollectSurvivesHangingDirectory(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, "Library", "Application Support")
	if err := syscall.Mkfifo(filepath.Join(base, "Hang"), 0o600); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	mkfile(t, filepath.Join(base, "Good", "Cache", "f"), 8192)
	if err := syscall.Mkfifo(filepath.Join(base, "Hang"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := Env{Home: home, TmpDir: filepath.Join(home, "tmp")}

	done := make(chan []match, 1)
	go func() { done <- expand("~/Library/Application Support/*/*", env) }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].path != filepath.Join(base, "Good", "Cache") {
			t.Errorf("matches = %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("expand did not finish")
	}
	if !slices.Contains(diskusage.Blocked(), filepath.Join(base, "Hang")) {
		t.Errorf("Blocked() = %v", diskusage.Blocked())
	}
}

// Past discoverBudget the log and temp file walk stops descending and says
// so, instead of walking the whole tree.
func TestDiscoverLogsTempStopsAtBudget(t *testing.T) {
	home := t.TempDir()
	mkfile(t, filepath.Join(home, "a", "b", "big.log"), 60<<20)
	env := Env{Home: home, TmpDir: filepath.Join(home, "tmp")}

	old := discoverBudget
	t.Cleanup(func() { discoverBudget = old })

	discoverBudget = time.Hour
	if got := DiscoverLogsTemp(env, nil); len(got) != 1 || DiscoverTruncated() {
		t.Fatalf("within budget: got %v truncated=%v", got, DiscoverTruncated())
	}
	discoverBudget = -time.Second
	if got := DiscoverLogsTemp(env, nil); len(got) != 0 || !DiscoverTruncated() {
		t.Fatalf("past budget: got %v truncated=%v", got, DiscoverTruncated())
	}
}

func TestCollectUserXDirRuleSkipsOpenAndRecentClones(t *testing.T) {
	env := testEnv(t)
	env.UserXDir = realPath(t.TempDir())
	base := filepath.Join(env.UserXDir, "com.google.Chrome.code_sign_clone")
	stale := filepath.Join(base, "code_sign_clone.stale")
	running := filepath.Join(base, "code_sign_clone.running")
	recent := filepath.Join(base, "code_sign_clone.recent")
	for _, d := range []string{stale, running, recent} {
		mkfile(t, filepath.Join(d, "Google Chrome.app.bundle"), 4096)
	}
	old := time.Now().Add(-3 * 24 * time.Hour)
	touchTree(t, stale, old)
	touchTree(t, running, old)
	rules := []Rule{{ID: "clone", Group: GroupSafe, Action: ActionContents,
		OlderThan: Duration(24 * time.Hour), Paths: []string{"$USER_X_DIR/com.google.Chrome.code_sign_clone"}}}

	items, skipped := Collect(rules, env, nil)
	if len(items) != 1 || len(items[0].Paths) != 2 {
		t.Fatalf("items = %+v skipped = %v, want stale+running (recent excluded by age)", items, skipped)
	}
	MarkInUse(items, []string{filepath.Join(running, "Google Chrome.app.bundle")}, nil)
	if got := items[0].Paths; len(got) != 1 || got[0] != stale {
		t.Fatalf("Paths = %v, want only the stale clone", got)
	}

	res := Delete(items[0], env, nil)
	if res.Outcome != "ok" || exists(stale) || !exists(running) || !exists(recent) {
		t.Errorf("result = %+v, want only stale removed", res)
	}
	if err := checkPath(env.UserXDir, env); err == nil {
		t.Error("the X folder itself must stay forbidden")
	}
}

func TestCollectAgeDepthDoesNotWalkDeep(t *testing.T) {
	env := testEnv(t)
	env.UserXDir = realPath(t.TempDir())
	base := filepath.Join(env.UserXDir, "com.google.Chrome.code_sign_clone")
	clone := filepath.Join(base, "code_sign_clone.deep")
	fresh := filepath.Join(base, "code_sign_clone.fresh")
	for i := 0; i < 200; i++ {
		mkfile(t, filepath.Join(clone, "Google Chrome.app", "Contents", "Frameworks", "x", fmt.Sprintf("f%d", i)), 1)
	}
	mkfile(t, filepath.Join(fresh, "Google Chrome.app", "f"), 1)
	old := time.Now().Add(-3 * 24 * time.Hour)
	touchTree(t, clone, old)
	touchTree(t, fresh, old)
	// A recent write far below the clone is not looked at...
	if err := os.Chtimes(filepath.Join(clone, "Google Chrome.app", "Contents", "Frameworks", "x", "f7"), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	// ...but a recent entry near the top still keeps a clone out.
	if err := os.Chtimes(filepath.Join(fresh, "Google Chrome.app", "f"), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	rules := []Rule{{ID: "clone", Group: GroupSafe, Action: ActionContents, AgeDepth: 2,
		OlderThan: Duration(24 * time.Hour), Paths: []string{"$USER_X_DIR/com.google.Chrome.code_sign_clone"}}}
	items, skipped := Collect(rules, env, nil)
	if len(items) != 1 || len(items[0].Paths) != 1 || items[0].Paths[0] != clone {
		t.Fatalf("items = %+v skipped = %v, want only the deep clone", items, skipped)
	}
}

func TestCollectKeepNestedKeepsPartialRuleNextToWhole(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "Library", "Caches", "go-build")
	old := time.Now().Add(-10 * time.Hour)
	mkfile(t, filepath.Join(root, "ab", "x-a"), 4096)
	_ = os.Chtimes(filepath.Join(root, "ab", "x-a"), old, old)
	mkfile(t, filepath.Join(env.Home, ".cache", "uv", "y"), 4096)
	mkfile(t, filepath.Join(env.Home, ".cache", "other"), 4096)
	rules := []Rule{
		{ID: "whole", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/Library/Caches/go-build"}},
		{ID: "stale", Group: GroupSafe, Action: ActionFiles, Paths: []string{"~/Library/Caches/go-build"},
			NameGlob: []string{"*-a"}, OlderThan: Duration(time.Hour), KeepNested: true},
		{ID: "uv", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/.cache/uv"}},
		{ID: "all-cache", Group: GroupReview, Action: ActionContents, Paths: []string{"~/.cache"}},
	}

	items, _ := Collect(rules, env, nil)

	got := map[string]Item{}
	for _, it := range items {
		got[it.Rule.ID] = it
	}
	if _, ok := got["whole"]; !ok {
		t.Errorf("whole missing: %+v", items)
	}
	if s, ok := got["stale"]; !ok || !s.Overlaps {
		t.Errorf("stale must be listed and marked Overlaps: %+v", items)
	}
	if _, ok := got["uv"]; ok {
		t.Errorf("uv nested in all-cache must still be dropped: %+v", items)
	}
	if _, ok := got["all-cache"]; !ok {
		t.Errorf("all-cache missing: %+v", items)
	}
}

func TestCollectKeepLatestDropsNewestOnly(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".vscode-server", "bin")
	now := time.Now()
	for name, age := range map[string]time.Duration{"c1": 30 * 24 * time.Hour, "c2": 10 * 24 * time.Hour, "c3": time.Hour} {
		mkfile(t, filepath.Join(dir, name, "f"), 4096)
		touchTree(t, filepath.Join(dir, name), now.Add(-age))
	}
	r := Rule{ID: "old", Group: GroupSafe, Action: ActionRemove, KeepLatest: 1, Reason: "x",
		Paths: []string{"~/.vscode-server/bin"}}

	items, _ := Collect([]Rule{r}, env, nil)
	if len(items) != 1 || len(items[0].Paths) != 2 {
		t.Fatalf("items = %+v, want c1 and c2", items)
	}
	if itemByPath(items, filepath.Join(dir, "c3")) != nil {
		t.Error("newest entry c3 must not be a candidate")
	}

	res := Delete(items[0], env, nil)
	if res.Outcome != "ok" || exists(filepath.Join(dir, "c1")) || exists(filepath.Join(dir, "c2")) || !exists(filepath.Join(dir, "c3")) {
		t.Errorf("delete result %+v: want c1,c2 gone and c3 kept", res)
	}
}

func TestCollectKeepLatestSingleEntryHasNoCandidate(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, ".gradle", "wrapper", "dists", "gradle-8.11.1", "f"), 4096)
	// A stray file newer than the only version must not take its place.
	mkfile(t, filepath.Join(env.Home, ".gradle", "wrapper", "dists", "CACHEDIR.TAG"), 100)
	r := Rule{ID: "gw", Group: GroupReview, Action: ActionRemove, KeepLatest: 1, Reason: "x",
		Paths: []string{"~/.gradle/wrapper/dists"}}
	if items, _ := Collect([]Rule{r}, env, nil); len(items) != 0 {
		t.Fatalf("items = %+v, want none", items)
	}
}

func TestDeleteKeepLatestRechecksNewest(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".vscode-server", "bin")
	mkfile(t, filepath.Join(dir, "c1", "f"), 4096)
	mkfile(t, filepath.Join(dir, "c2", "f"), 4096)
	touchTree(t, filepath.Join(dir, "c1"), time.Now().Add(-48*time.Hour))
	touchTree(t, filepath.Join(dir, "c2"), time.Now().Add(-24*time.Hour))
	r := Rule{ID: "old", Group: GroupSafe, Action: ActionRemove, KeepLatest: 1, Reason: "x",
		Paths: []string{"~/.vscode-server/bin"}}
	items, _ := Collect([]Rule{r}, env, nil)
	if len(items) != 1 || len(items[0].Paths) != 1 {
		t.Fatalf("items = %+v", items)
	}
	// c1 becomes the newest after listing (a client reconnected).
	touchTree(t, filepath.Join(dir, "c1"), time.Now())
	if res := Delete(items[0], env, nil); res.Outcome == "ok" || !exists(filepath.Join(dir, "c1")) {
		t.Errorf("res = %+v, c1 must survive", res)
	}
}

func TestValidateKeepLatest(t *testing.T) {
	if _, err := decodeRules([]byte("- {id: a, group: safe, reason: r, paths: [/x], action: contents, keep_latest: 1}")); err == nil {
		t.Error("keep_latest with contents must be rejected")
	}
	if _, err := decodeRules([]byte("- {id: a, group: safe, reason: r, paths: [/x], action: remove, keep_latest: -1}")); err == nil {
		t.Error("negative keep_latest must be rejected")
	}
}
