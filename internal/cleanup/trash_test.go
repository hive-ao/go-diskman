// @author Seok Kyun. Choi.
// @since 2026-12-03
package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeTrasher records what it was asked to trash and moves nothing.
type fakeTrasher struct {
	calls []string
	err   error
}

func (f *fakeTrasher) Trash(path string) error {
	f.calls = append(f.calls, path)
	return f.err
}

// staleFixture puts one old 64KB file and one old folder under
// ~/Downloads and returns the collected items by base name.
func staleFixture(t *testing.T) (Env, StaleOptions, map[string]Item, *fakeTrasher) {
	t.Helper()
	env := staleEnv(t)
	trasher := &fakeTrasher{}
	env.Trasher = trasher
	root := filepath.Join(env.Home, "Downloads")
	mkfile(t, filepath.Join(root, "a.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "proj", "data.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "proj", "sub", "more.bin"), 64*1024)
	old(t, root)
	opts := staleOpts(root)
	items, _ := CollectStale(opts, nil, env)
	byName := map[string]Item{}
	for _, it := range items {
		byName[filepath.Base(it.Paths[0])] = it
	}
	if len(byName) != 2 {
		t.Fatalf("items = %v", stalePaths(items))
	}
	return env, opts, byName, trasher
}

func wantSkipped(t *testing.T, res Result, trasher *fakeTrasher, reason string) {
	t.Helper()
	if res.Outcome != "skipped" || res.Trashed != 0 || res.Freed != 0 || !strings.Contains(res.Reason, reason) {
		t.Errorf("result = %+v, want skipped with %q", res, reason)
	}
	if len(trasher.calls) != 0 {
		t.Errorf("trasher was called: %v", trasher.calls)
	}
}

func TestDeleteStaleUsesTrasher(t *testing.T) {
	env, opts, items, trasher := staleFixture(t)
	for _, name := range []string{"a.bin", "proj"} {
		it := items[name]
		res := TrashStale(it, opts, nil, env)
		if res.Outcome != OutcomeTrashed || res.Trashed != it.Size || res.Freed != 0 || res.ID != StaleID || res.Reason != "" {
			t.Errorf("%s: result = %+v, want trashed %d", name, res, it.Size)
		}
	}
	want := []string{items["a.bin"].Paths[0], items["proj"].Paths[0]}
	if strings.Join(trasher.calls, "|") != strings.Join(want, "|") {
		t.Errorf("trashed %v, want %v", trasher.calls, want)
	}
	// The permanent deletion path still refuses the same item.
	if res := Delete(items["a.bin"], env, nil); res.Outcome != "skipped" || res.Reason != StaleSkipReason {
		t.Errorf("Delete = %+v", res)
	}
}

func TestDeleteTrashesStaleWithScope(t *testing.T) {
	env, opts, items, trasher := staleFixture(t)
	env.Stale = &StaleScope{Options: opts}
	res := Delete(items["proj"], env, nil)
	if res.Outcome != OutcomeTrashed || res.Trashed != items["proj"].Size || res.Freed != 0 {
		t.Errorf("Delete = %+v, want trashed", res)
	}
	if len(trasher.calls) != 1 || trasher.calls[0] != items["proj"].Paths[0] {
		t.Errorf("trashed %v", trasher.calls)
	}
	// Delete itself removes nothing of a stale item.
	if !exists(filepath.Join(items["proj"].Paths[0], "data.bin")) {
		t.Error("Delete removed files of a stale item")
	}
}

func TestCollectStaleHoldingExcludedIsNotSelectable(t *testing.T) {
	env := staleEnv(t)
	root := filepath.Join(env.Home, "Downloads")
	mkfile(t, filepath.Join(root, "proj", "data.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "proj", "keep", "mine.bin"), 64*1024)
	mkfile(t, filepath.Join(root, "plain", "data.bin"), 64*1024)
	old(t, root)
	ex, err := NewExcluder([]string{"keep"}, env.Home)
	if err != nil {
		t.Fatal(err)
	}
	env.Exclude = ex
	items, _ := CollectStale(staleOpts(root), nil, env)
	if len(items) != 2 {
		t.Fatalf("items = %v", stalePaths(items))
	}
	for _, it := range items {
		holds := filepath.Base(it.Paths[0]) == "proj"
		if holds != (it.Status == StatusUnavailable) || holds != strings.Contains(it.Note, StaleHoldsExcluded) {
			t.Errorf("%s: status %s note %q", it.Paths[0], it.Status, it.Note)
		}
	}
}

func TestDeleteStaleRejudgesNewest(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	t.Run("written to since the listing", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		mkfile(t, filepath.Join(items["proj"].Paths[0], "sub", "fresh.txt"), 10)
		wantSkipped(t, TrashStale(items["proj"], opts, nil, env), trasher, "목록을 만든 뒤 변경됨")
	})
	t.Run("touched but still old", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		at := time.Now().Add(-300 * 24 * time.Hour)
		if err := chtimes(items["a.bin"].Paths[0], at, at); err != nil {
			t.Fatal(err)
		}
		wantSkipped(t, TrashStale(items["a.bin"], opts, nil, env), trasher, "목록을 만든 뒤 변경됨")
	})
	t.Run("no longer old enough", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		opts.OlderThan = 500 * 24 * time.Hour
		wantSkipped(t, TrashStale(items["a.bin"], opts, nil, env), trasher, "목록을 만든 뒤 변경됨")
	})
	t.Run("gone", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		if err := os.Remove(items["a.bin"].Paths[0]); err != nil {
			t.Fatal(err)
		}
		wantSkipped(t, TrashStale(items["a.bin"], opts, nil, env), trasher, "no such file")
	})
}

func TestDeleteStaleOutsideRegisteredRootRejected(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env, opts, items, trasher := staleFixture(t)

	// Under $HOME, but not under a registered path.
	other := filepath.Join(env.Home, "archive")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	wantSkipped(t, TrashStale(items["a.bin"], staleOpts(other), nil, env), trasher, "등록 경로 밖")
	wantSkipped(t, TrashStale(items["a.bin"], staleOpts(), nil, env), trasher, "등록 경로 밖")

	// The registered path itself is not an item.
	root := items["a.bin"]
	root.Paths = []string{opts.Roots[0]}
	wantSkipped(t, TrashStale(root, opts, nil, env), trasher, "등록 경로 밖")

	// A link below the root that points outside it.
	outside := filepath.Join(env.Home, "outside.bin")
	mkfile(t, outside, 64*1024)
	link := filepath.Join(opts.Roots[0], "link.bin")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	linked := items["a.bin"]
	linked.Paths = []string{link}
	wantSkipped(t, TrashStale(linked, opts, nil, env), trasher, "심볼릭 링크")

	// Reached through a linked folder: the real location decides.
	away := filepath.Join(env.Home, "away")
	mkfile(t, filepath.Join(away, "b.bin"), 64*1024)
	if err := os.Symlink(away, filepath.Join(opts.Roots[0], "door")); err != nil {
		t.Fatal(err)
	}
	through := items["a.bin"]
	through.Paths = []string{filepath.Join(opts.Roots[0], "door", "b.bin")}
	wantSkipped(t, TrashStale(through, opts, nil, env), trasher, "등록 경로 밖")
}

func TestDeleteStaleGuards(t *testing.T) {
	t.Run("not a stale item", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		it := items["a.bin"]
		it.Rule = &Rule{ID: "x", Group: GroupSafe, Action: ActionRemove}
		wantSkipped(t, TrashStale(it, opts, nil, env), trasher, "오래되고 큰 항목이 아님")
	})
	t.Run("clean.exclude", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		ex, err := NewExcluder([]string{"a.bin"}, env.Home)
		if err != nil {
			t.Fatal(err)
		}
		env.Exclude = ex
		wantSkipped(t, TrashStale(items["a.bin"], opts, nil, env), trasher, "제외 설정")
	})
	t.Run("stale.exclude inside the folder", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		ex, err := NewExcluder([]string{"sub"}, env.Home)
		if err != nil {
			t.Fatal(err)
		}
		opts.Exclude = ex
		wantSkipped(t, TrashStale(items["proj"], opts, nil, env), trasher, "제외·규칙 경로를 품어 휴지통으로 옮길 수 없음")
	})
	t.Run("rule item inside the folder", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		covered := []Item{{Rule: &Rule{ID: "r"}, Paths: []string{filepath.Join(items["proj"].Paths[0], "sub")}}}
		wantSkipped(t, TrashStale(items["proj"], opts, covered, env), trasher, "제외·규칙 경로를 품어 휴지통으로 옮길 수 없음")
	})
	t.Run("inside a rule item", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		covered := []Item{{Rule: &Rule{ID: "r"}, Paths: []string{items["proj"].Paths[0]}}}
		sub := items["proj"]
		sub.Paths = []string{filepath.Join(items["proj"].Paths[0], "sub")}
		wantSkipped(t, TrashStale(sub, opts, covered, env), trasher, "규칙 항목 안에 있음")
	})
	t.Run("mount point", func(t *testing.T) {
		env, opts, items, trasher := staleFixture(t)
		target := items["proj"].Paths[0]
		orig := isMountPoint
		isMountPoint = func(p string) bool { return p == target }
		t.Cleanup(func() { isMountPoint = orig })
		wantSkipped(t, TrashStale(items["proj"], opts, nil, env), trasher, "마운트 지점")
	})
}

func TestDeleteStaleTrashFailureNoFallback(t *testing.T) {
	env, opts, items, trasher := staleFixture(t)

	trasher.err = errors.New("휴지통 없음")
	res := TrashStale(items["proj"], opts, nil, env)
	if res.Outcome != "error" || res.Trashed != 0 || res.Freed != 0 || !strings.Contains(res.Reason, "휴지통 없음") {
		t.Errorf("result = %+v, want error", res)
	}

	trasher.err = ErrTrashOtherDevice
	res = TrashStale(items["a.bin"], opts, nil, env)
	if res.Outcome != "skipped" || res.Trashed != 0 || !strings.Contains(res.Reason, "다른 장치") {
		t.Errorf("result = %+v, want skipped (other device)", res)
	}

	for _, p := range []string{items["a.bin"].Paths[0], filepath.Join(items["proj"].Paths[0], "sub", "more.bin")} {
		if !exists(p) {
			t.Errorf("%s was removed although the trash move failed", p)
		}
	}
}

func TestHistoryStaleExcludedFromSince(t *testing.T) {
	env := staleEnv(t)
	env.StateDir = filepath.Join(env.Home, "state")
	run := Run{Time: time.Now(), Trashed: 70, Results: []Result{
		{ID: "go-build-cache", Outcome: "ok", Freed: 5},
		{ID: StaleID, Paths: []string{"/h/Downloads/a.bin"}, Outcome: OutcomeTrashed, Trashed: 70},
		{ID: StaleID, Outcome: "ok"}, // never written, but must not count either
	}, Total: 5}
	if err := AppendHistory(env, run); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(historyPath(env))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":"stale"`, `"outcome":"trashed"`, `"trashed":70`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("history %s lacks %s", raw, want)
		}
	}
	last, err := LastRun(env)
	if err != nil || last == nil {
		t.Fatalf("LastRun = %v, %v", last, err)
	}
	items := []Item{
		{Rule: &Rule{ID: "go-build-cache"}, Size: 100},
		{Rule: &Rule{ID: StaleID, Group: GroupStale}, Size: 4000},
	}
	if got := Refilled(last, items); got != 100 {
		t.Errorf("Refilled = %d, want 100 (stale items are left out)", got)
	}
}
