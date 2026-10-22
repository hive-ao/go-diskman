// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"testing"
	"time"
)

func TestHistoryAppendAndLast(t *testing.T) {
	env := testEnv(t)
	if last, err := LastRun(env); err != nil || last != nil {
		t.Fatalf("LastRun on empty history = %v, %v; want nil, nil", last, err)
	}
	first := Run{Time: time.Now().Add(-time.Hour).Truncate(time.Second), Total: 1,
		Results: []Result{{ID: "a", Freed: 1, Outcome: "ok"}}}
	second := Run{Time: time.Now().Truncate(time.Second), Total: 2,
		Results: []Result{{ID: "b", Freed: 2, Outcome: "ok"}}}
	for _, r := range []Run{first, second} {
		if err := AppendHistory(env, r); err != nil {
			t.Fatal(err)
		}
	}

	last, err := LastRun(env)
	if err != nil {
		t.Fatal(err)
	}
	if last == nil || !last.Time.Equal(second.Time) || last.Results[0].ID != "b" {
		t.Errorf("LastRun = %+v, want the second run", last)
	}
}

func TestRefilled(t *testing.T) {
	last := &Run{Results: []Result{
		{ID: "go-build-cache", Outcome: "ok"},
		{ID: "npm-cache", Outcome: "error"},
	}}
	items := []Item{
		{Rule: &Rule{ID: "go-build-cache"}, Size: 100},
		{Rule: &Rule{ID: "go-build-cache"}, Size: 20},
		{Rule: &Rule{ID: "npm-cache"}, Size: 50},
		{Rule: &Rule{ID: "other"}, Size: 7},
	}
	if got := Refilled(last, items); got != 120 {
		t.Errorf("Refilled = %d, want 120 (only ids deleted ok last time)", got)
	}
	if got := Refilled(nil, items); got != 0 {
		t.Errorf("Refilled(nil) = %d, want 0", got)
	}
}
