// @author Seok Kyun. Choi.
// @since 2026-11-23
package cleanup

import (
	"path/filepath"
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
