// @author Seok Kyun. Choi.
// @since 2026-11-23
package cleanup

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// blockingProvider never returns until released, like a rule stuck in a
// protected folder or a hung command.
type blockingProvider struct{ release chan struct{} }

func (p blockingProvider) Collect(*Rule, Env) ([]Item, error) {
	<-p.release
	return nil, nil
}
func (blockingProvider) Delete(Item, Env) (int64, error) { return 0, nil }

// A rule that never finishes must not stall Collect: it returns the other
// rules' items at the budget and names the skipped rule.
func TestCollectBudgetSkipsStuckRule(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, "Library", "Caches", "okapp")
	mkfile(t, filepath.Join(dir, "f"), 4096)
	env.CollectBudget = 200 * time.Millisecond

	var mu sync.Mutex
	timed := map[string]bool{}
	env.OnRule = func(id string, _ time.Duration, timedOut bool) {
		mu.Lock()
		timed[id] = timedOut
		mu.Unlock()
	}

	rules := []Rule{
		{ID: "stuck", Group: GroupSafe, Provider: "block"},
		{ID: "ok", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/Library/Caches/okapp"}},
	}
	release := make(chan struct{})
	defer close(release)

	done := make(chan struct{})
	var items []Item
	var skipped []string
	go func() {
		items, skipped = Collect(rules, env, map[string]Provider{"block": blockingProvider{release}})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Collect did not return after the budget")
	}

	if len(items) != 1 || items[0].Rule.ID != "ok" {
		t.Fatalf("items = %+v skipped = %v, want only rule ok", items, skipped)
	}
	found := false
	for _, s := range skipped {
		if strings.HasPrefix(s, "stuck:") && strings.Contains(s, "시간 제한") {
			found = true
		}
	}
	if !found {
		t.Errorf("skipped = %v, want a stuck: 시간 제한 entry", skipped)
	}
	mu.Lock()
	defer mu.Unlock()
	if !timed["stuck"] || timed["ok"] {
		t.Errorf("OnRule timedOut = %v, want stuck=true ok=false", timed)
	}
}

// Many stale clones (the Chrome code-sign case: thousands of copies, each a
// large tree) must all come out as candidates and be sized within the budget;
// recent and open ones stay out.
func TestCollectManyStaleClonesAllMeasured(t *testing.T) {
	env := testEnv(t)
	env.UserXDir = realPath(t.TempDir())
	base := filepath.Join(env.UserXDir, "com.google.Chrome.code_sign_clone")
	old := time.Now().Add(-3 * 24 * time.Hour)
	const stale = 80
	for i := 0; i < stale; i++ {
		d := filepath.Join(base, fmt.Sprintf("code_sign_clone.s%03d", i))
		mkfile(t, filepath.Join(d, "Google Chrome.app", "Contents", "f"), 4096)
		touchTree(t, d, old)
	}
	recent := filepath.Join(base, "code_sign_clone.recent")
	mkfile(t, filepath.Join(recent, "Google Chrome.app", "f"), 4096)
	rules := []Rule{{ID: "clone", Group: GroupSafe, Action: ActionContents, AgeDepth: 2,
		OlderThan: Duration(24 * time.Hour), Paths: []string{"$USER_X_DIR/com.google.Chrome.code_sign_clone"}}}

	start := time.Now()
	items, skipped := Collect(rules, env, nil)
	if time.Since(start) > 20*time.Second {
		t.Fatalf("Collect took %s", time.Since(start))
	}
	if len(items) != 1 || len(items[0].Paths) != stale || items[0].Size <= 0 || items[0].Note != "" || len(skipped) != 0 {
		t.Fatalf("items = %+v skipped = %v, want one item with %d sized paths", items, skipped, stale)
	}
	if itemByPath(items, recent) != nil {
		t.Error("a clone newer than one day must not be a candidate")
	}
}

// Out of time while measuring, an item is either dropped and named, or kept
// with the paths measured so far and a note — never silently wrong.
func TestMeasureStoppedKeepsPartialOrNamesSkip(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 20; i++ {
		p := filepath.Join(dir, fmt.Sprintf("p%02d", i))
		mkfile(t, filepath.Join(p, "f"), 4096)
		paths = append(paths, p)
	}
	stop := make(chan struct{})
	close(stop)
	it := Item{Rule: &Rule{ID: "r"}, Paths: paths, Status: StatusReady}
	kept, skipped := measure([]Item{it}, testEnv(t), stop)
	switch {
	case len(kept) == 0 && len(skipped) == 1 && strings.Contains(skipped[0], "건너뜀"):
	case len(kept) == 1 && kept[0].Size > 0 && strings.Contains(kept[0].Note, "개만 잼") && len(skipped) == 1:
	default:
		t.Fatalf("kept = %+v skipped = %v", kept, skipped)
	}
}

// One huge item must not push small items behind it: the work order is
// round-robin across items, so every small item is reached within the first
// round no matter how long the big queue is.
func TestInterleaveKeepsSmallQueuesInFirstRound(t *testing.T) {
	big := make([]string, 400)
	for i := range big {
		big[i] = fmt.Sprintf("big%03d", i)
	}
	queues := [][]string{big, {"s0"}, {"s1"}, {"s2"}}
	got := interleave(queues)
	if len(got) != 403 {
		t.Fatalf("len = %d, want 403", len(got))
	}
	if want := []string{"big000", "s0", "s1", "s2", "big001"}; !slices.Equal(got[:5], want) {
		t.Fatalf("head = %v, want %v", got[:5], want)
	}
}

// Clones of one another share blocks: the shown size is one clone's, not the
// sum of all, and the note says so.
func TestMeasureCloneSharedShowsOneCloneSize(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("c%d", i))
		mkfile(t, filepath.Join(p, "f"), 4096)
		paths = append(paths, p)
	}
	one := measurePaths(paths[:1])
	it := Item{Rule: &Rule{ID: "r", CloneShared: true}, Paths: paths, Status: StatusReady}
	kept, skipped := measure([]Item{it}, testEnv(t), make(chan struct{}))
	if len(skipped) != 0 || len(kept) != 1 || kept[0].Size != one || len(kept[0].Paths) != 5 || !strings.Contains(kept[0].Note, "복제") {
		t.Fatalf("kept = %+v skipped = %v, want size %d over 5 paths with a clone note", kept, skipped, one)
	}
}

// An in-use clone dropped after sizing must not make the item re-walk every
// remaining clone: a clone_shared item keeps showing one clone's size.
func TestDropBusyEntriesCloneSharedKeepsOneCloneSize(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 6; i++ {
		p := filepath.Join(dir, fmt.Sprintf("c%d", i))
		mkfile(t, filepath.Join(p, "f"), 4096)
		paths = append(paths, p)
	}
	one := measurePaths(paths[:1])
	it := Item{Rule: &Rule{ID: "r", CloneShared: true}, Paths: paths, Size: one, Status: StatusReady}
	dropBusyEntries(&it, []string{filepath.Join(paths[0], "f")})
	if len(it.Paths) != 5 || it.Size != one || !strings.Contains(it.Note, "사용 중인 1개 제외") || !strings.Contains(it.Note, "복제") {
		t.Fatalf("item = %+v, want 5 paths, size %d, in-use and clone notes", it, one)
	}
}

// Re-sizing after the path list shrinks is time-bounded: out of time the item
// still gets a size (partial or scaled from the old one) and a note, never a
// silent full walk.
func TestRemeasureIsTimeBounded(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 300; i++ {
		p := filepath.Join(dir, fmt.Sprintf("p%03d", i))
		mkfile(t, filepath.Join(p, "f"), 4096)
		paths = append(paths, p)
	}
	old := remeasureBudget
	remeasureBudget = time.Nanosecond
	t.Cleanup(func() { remeasureBudget = old })
	it := Item{Rule: &Rule{ID: "r"}, Paths: paths, Size: 3000, Status: StatusReady}
	remeasure(&it, paths[:150], nil, "")
	if len(it.Paths) != 150 || it.Size <= 0 || it.Note == "" {
		t.Fatalf("item = %+v, want 150 paths with a size and a time-limit note", it)
	}
}
