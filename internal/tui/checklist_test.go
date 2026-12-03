// @author Seok Kyun. Choi.
// @since 2026-10-23
package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/output"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(m model, keys ...string) model {
	for _, k := range keys {
		next, _ := m.Update(key(k))
		m = next.(model)
	}
	return m
}

func testModel() model {
	items := []cleanup.Item{
		{Rule: &cleanup.Rule{ID: "safe", Group: cleanup.GroupSafe}, Size: 10, Status: cleanup.StatusReady},
		{Rule: &cleanup.Rule{ID: "busy", Group: cleanup.GroupSafe}, Size: 20, Status: cleanup.StatusInUse},
		{Rule: &cleanup.Rule{ID: "review", Group: cleanup.GroupReview}, Size: 30, Status: cleanup.StatusReady},
	}
	m := newModel(items, nil, 0, "", "")
	m.height = 30
	return m
}

func chosenIDs(m model) []string {
	var ids []string
	for _, it := range m.chosen() {
		ids = append(ids, it.Rule.ID)
	}
	return ids
}

func TestChecklistInitialSelection(t *testing.T) {
	if got := chosenIDs(testModel()); len(got) != 1 || got[0] != "safe" {
		t.Errorf("initial selection = %v, want only the ready safe item", got)
	}
}

func TestChecklistBusyItemNotSelectable(t *testing.T) {
	m := press(testModel(), "down", " ")
	if m.selected[1] {
		t.Error("an in-use item must not be selectable")
	}
}

func TestChecklistConfirmFlow(t *testing.T) {
	m := press(testModel(), "down", "down", " ", "enter")
	if !m.confirming || m.done {
		t.Fatal("enter must open the confirmation, not delete")
	}
	if back := press(m, "n"); back.confirming || back.done {
		t.Error("any key other than y must go back to the list")
	}
	m = press(m, "y")
	if !m.done {
		t.Error("y must confirm")
	}
	if got := chosenIDs(m); len(got) != 2 {
		t.Errorf("chosen = %v, want safe and review", got)
	}
}

func TestChecklistQuitCancels(t *testing.T) {
	if m := press(testModel(), "q"); m.done {
		t.Error("q must cancel without confirming")
	}
}

func TestChecklistShowsNote(t *testing.T) {
	m := testModel()
	if strings.Contains(m.View(), "종료하면 목록을") {
		t.Error("no note must print no note line")
	}
	m.note = "규칙에 없는 로그·임시 파일 2개 · 3.0MB (참고용, 삭제 대상 아님)"
	if !strings.Contains(m.View(), m.note) {
		t.Errorf("view must show the note:\n%s", m.View())
	}
}

func staleModel() model {
	rules := []cleanup.Item{
		{Rule: &cleanup.Rule{ID: "safe", Name: "safe", Group: cleanup.GroupSafe}, Size: 10, Status: cleanup.StatusReady},
		{Rule: &cleanup.Rule{ID: "review", Name: "review", Group: cleanup.GroupReview}, Size: 30, Status: cleanup.StatusReady},
	}
	newest := time.Now().Add(-219 * 24 * time.Hour)
	staleItem := func(name string, size int64, status cleanup.ItemStatus) cleanup.Item {
		return cleanup.Item{
			Rule:  &cleanup.Rule{ID: cleanup.StaleID, Name: name, Group: cleanup.GroupStale, Action: cleanup.ActionTrash},
			Paths: []string{"/h/Downloads/" + name}, Size: size, Newest: newest, Status: status,
		}
	}
	stale := &output.StaleSection{
		OlderThan: 180 * 24 * time.Hour, MinSize: 500 << 20, ICloud: cleanup.ICloudSynced,
		Items: []cleanup.Item{
			staleItem("big.iso", 4<<30, cleanup.StatusReady),
			staleItem("old-project", 1<<30, cleanup.StatusReady),
			staleItem("busy.img", 600<<20, cleanup.StatusInUse),
		},
	}
	m := newModel(rules, stale, 0, "/h", "")
	m.height = 40
	return m
}

func TestChecklistStaleStartsUnselected(t *testing.T) {
	m := staleModel()
	if got := chosenIDs(m); len(got) != 1 || got[0] != "safe" {
		t.Errorf("initial selection = %v, want only the safe item", got)
	}
	view := m.View()
	for _, want := range []string{
		"후보 2개", // the header counts rule items only
		"오래되고 큰 항목 — 규칙 없음, 직접 판단 (180일 이상 · 500.0MB 이상)",
		cleanup.ICloudSynced,
		"big.iso", m.items[2].Newest.Format("2006-01-02"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}

	// On a stale item the detail shows its age and where it goes.
	m = press(m, "down", "down")
	view = m.View()
	for _, want := range []string{"(219일 전)", "오래 안 바뀐 것", "휴지통으로 옮김(영구 삭제 아님)"} {
		if !strings.Contains(view, want) {
			t.Errorf("stale detail lacks %q:\n%s", want, view)
		}
	}
}

func TestChecklistStaleSelectAllDisabled(t *testing.T) {
	m := press(staleModel(), "down", "down", "a")
	if got := chosenIDs(m); len(got) != 1 || got[0] != "safe" {
		t.Errorf("a in the stale group selected %v", got)
	}
	// One by one works; an in-use item does not.
	m = press(m, " ", "down", "down", " ")
	_, trashed := m.chosenSplit()
	if len(trashed) != 1 || trashed[0].Rule.Name != "big.iso" {
		t.Errorf("trashed selection = %v", trashed)
	}
	// a in a rule group leaves the stale selection alone.
	m = press(m, "up", "up", "up", "a")
	if _, trashed := m.chosenSplit(); len(trashed) != 1 {
		t.Errorf("a in the review group changed the stale selection: %v", trashed)
	}
}

func TestChecklistStaleConfirmSaysTrash(t *testing.T) {
	m := press(staleModel(), "down", "down", " ", "enter")
	if !m.confirming {
		t.Fatal("enter must open the confirmation")
	}
	view := m.View()
	for _, want := range []string{"다음 1개 항목을 영구 삭제합니다", "다음 1개 항목을 휴지통으로 옮깁니다", "y 삭제하고 휴지통으로 옮김"} {
		if !strings.Contains(view, want) {
			t.Errorf("confirmation lacks %q:\n%s", want, view)
		}
	}

	// Only stale items chosen: nothing is said to be deleted.
	m = press(staleModel(), " ", "down", "down", " ", "enter")
	view = m.View()
	if strings.Contains(view, "영구 삭제합니다") || !strings.Contains(view, "y 휴지통으로 옮김") {
		t.Errorf("stale-only confirmation:\n%s", view)
	}
	if m = press(m, "y"); !m.done || len(m.chosen()) != 1 || m.chosen()[0].Rule.Group != cleanup.GroupStale {
		t.Errorf("confirmed selection = %v", chosenIDs(m))
	}
}
